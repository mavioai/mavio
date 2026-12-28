package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

const (
	defaultGoogleOAuthBase = "https://oauth2.googleapis.com"
	youtubeOAuthScope      = "https://www.googleapis.com/auth/youtube"
)

type youtubeCredential struct {
	Kind         string `json:"kind"` // "oauth" or "cookies"
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	CookiesTxt   string `json:"cookies_txt,omitempty"`
	AccountName  string `json:"account_name,omitempty"`
}

type ytDeviceState struct {
	DeviceCode string `json:"device_code"`
	Interval   int32  `json:"interval"`
}

func (p *plugin) oauthBase() string {
	if p.oauthEP != "" {
		return p.oauthEP
	}
	return defaultGoogleOAuthBase
}

func (p *plugin) oauthClientCreds() (clientID, clientSecret string) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()
	return strings.TrimSpace(cfg.OAuthClientID), strings.TrimSpace(cfg.OAuthClientSecret)
}

func (p *plugin) resolvedCred(ctx context.Context) youtubeCredential {
	var cred youtubeCredential
	if guest.DecodeAccountCredential(ctx, "youtube", &cred) && (cred.AccessToken != "" || cred.CookiesTxt != "") {
		return cred
	}
	p.mu.RLock()
	cookiesTxt := p.cfg.CookiesTxt
	p.mu.RUnlock()
	if strings.TrimSpace(cookiesTxt) != "" {
		return youtubeCredential{Kind: "cookies", CookiesTxt: cookiesTxt}
	}
	return youtubeCredential{}
}

func (p *plugin) bgutilURL(ctx context.Context) string {
	if p.bgutilOverride != "" {
		return p.bgutilOverride
	}
	client := pluginv1connect.NewHostServiceClient(guest.HostConnectClient())
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	resp, err := client.ListContainers(callCtx, &pluginv1.ListContainersRequest{})
	if err != nil {
		return ""
	}
	for _, c := range resp.GetContainers() {
		if c.GetName() == "bgutil-pot" && c.GetAddress() != "" {
			return strings.TrimSuffix(c.GetAddress(), "/")
		}
	}
	return ""
}

// applyInnertubeAuth adds Bearer OAuth or Netscape/header SAPISIDHASH cookie headers.
func applyInnertubeAuth(req *http.Request, cred youtubeCredential) {
	applyInnertubeAuthOrigin(req, cred, "https://music.youtube.com")
}

func applyInnertubeAuthOrigin(req *http.Request, cred youtubeCredential, origin string) {
	if cred.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
		return
	}
	if cred.CookiesTxt != "" {
		cookieHeader, sapisid := parseNetscapeCookies(cred.CookiesTxt)
		if cookieHeader != "" {
			req.Header.Set("Cookie", cookieHeader)
		}
		if sapisid != "" {
			ts := time.Now().Unix()
			h := sha1.Sum([]byte(fmt.Sprintf("%d %s %s", ts, sapisid, origin)))
			req.Header.Set("Authorization", fmt.Sprintf("SAPISIDHASH %d_%s", ts, hex.EncodeToString(h[:])))
			req.Header.Set("X-Goog-AuthUser", "0")
		}
	}
}

func (p *plugin) resolveYtDlpBin() (string, bool) {
	p.mu.RLock()
	bin := strings.TrimSpace(p.cfg.YtDlpPath)
	p.mu.RUnlock()
	if bin == "" {
		bin = "yt-dlp"
	}
	if path, err := exec.LookPath(bin); err == nil {
		return path, true
	}
	if bin == "yt-dlp" {
		for _, candidate := range []string{"/opt/homebrew/bin/yt-dlp", "/usr/local/bin/yt-dlp", "/usr/bin/yt-dlp"} {
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
				return candidate, true
			}
		}
	}
	return bin, false
}

var (
	curlHeaderCookieRE = regexp.MustCompile(`(?i)(?:^|\s)(?:-H|--header)\s+\$?(?:'\s*cookie\s*:\s*([^']+)'|"\s*cookie\s*:\s*([^"]+)")`)
	curlFlagCookieRE   = regexp.MustCompile(`(?i)(?:^|\s)(?:-b|--cookie)\s+\$?(?:'([^']+)'|"([^"]+)")`)
	quotedPathRE       = regexp.MustCompile(`["'](/[^"']+)["']`)
	browserSpecRE      = regexp.MustCompile(`^(?i)(chrome|safari|edge|brave|firefox|chromium|vivaldi|opera|whale)(:[A-Za-z0-9 ._/-]{1,80})?$`)
)

// extractCookiesFromCURL extracts the raw "k=v; ..." cookie value from a
// Chrome/Firefox/Safari "Copy as cURL" command (-b / --cookie / -H 'cookie: ...').
func extractCookiesFromCURL(raw string) string {
	// Collapse shell line continuations ("\" followed by newline).
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\\\n", " ")
	if m := curlFlagCookieRE.FindStringSubmatch(normalized); len(m) == 3 {
		if m[1] != "" {
			return strings.TrimSpace(m[1])
		}
		if m[2] != "" {
			return strings.TrimSpace(m[2])
		}
	}
	if m := curlHeaderCookieRE.FindStringSubmatch(normalized); len(m) == 3 {
		if m[1] != "" {
			return strings.TrimSpace(m[1])
		}
		if m[2] != "" {
			return strings.TrimSpace(m[2])
		}
	}
	return ""
}

// filterYouTubeNetscapeCookies keeps only .youtube.com / .google.com entries
// from a Netscape cookies.txt dump and returns the filtered file + SAPISID.
func filterYouTubeNetscapeCookies(txt string) (filtered string, sapisid string) {
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.Split(trimmed, "\t")
		if len(parts) < 7 {
			continue
		}
		domain, name, val := parts[0], parts[5], parts[6]
		if !strings.Contains(domain, "youtube.com") && !strings.Contains(domain, "google.com") {
			continue
		}
		lines = append(lines, trimmed)
		if name == "__Secure-3PAPISID" || (sapisid == "" && name == "SAPISID") {
			sapisid = val
		}
	}
	if len(lines) == 0 {
		return "", ""
	}
	return "# Netscape HTTP Cookie File\n" + strings.Join(lines, "\n") + "\n", sapisid
}

// normalizeYouTubeCookies accepts Netscape cookies.txt, a browser "Copy as cURL"
// command, or a raw Cookie header, returning a clean Netscape cookies.txt string
// scoped to YouTube/Google domains along with the extracted SAPISID value.
func normalizeYouTubeCookies(txt string) (netscape string, sapisid string) {
	if filtered, sap := filterYouTubeNetscapeCookies(txt); filtered != "" {
		return filtered, sap
	}
	raw := strings.TrimSpace(txt)
	if extracted := extractCookiesFromCURL(raw); extracted != "" {
		raw = extracted
	} else {
		raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(raw, "Cookie:"), "cookie:"))
	}
	if !strings.Contains(raw, "=") {
		return "", ""
	}
	var lines []string
	for _, seg := range strings.Split(raw, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(seg), "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || v == "" || strings.ContainsAny(k+v, "\t\r\n") {
			continue
		}
		lines = append(lines, fmt.Sprintf(".youtube.com\tTRUE\t/\tTRUE\t2147483647\t%s\t%s", k, v))
		if k == "__Secure-3PAPISID" || (sapisid == "" && k == "SAPISID") {
			sapisid = v
		}
	}
	if len(lines) == 0 {
		return "", ""
	}
	return "# Netscape HTTP Cookie File\n" + strings.Join(lines, "\n") + "\n", sapisid
}

func parseNetscapeCookies(txt string) (header string, sapisid string) {
	var pairs []string
	for _, line := range strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 7 {
			continue
		}
		domain, name, val := parts[0], parts[5], parts[6]
		if !strings.Contains(domain, "youtube.com") && !strings.Contains(domain, "google.com") {
			continue
		}
		pairs = append(pairs, name+"="+val)
		if name == "__Secure-3PAPISID" || (sapisid == "" && name == "SAPISID") {
			sapisid = val
		}
	}
	if len(pairs) > 0 {
		return strings.Join(pairs, "; "), sapisid
	}
	// Also accept Copy-as-cURL or raw "Cookie: k=v; ..." header format.
	raw := strings.TrimSpace(txt)
	if extracted := extractCookiesFromCURL(raw); extracted != "" {
		raw = extracted
	} else {
		raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(raw, "Cookie:"), "cookie:"))
	}
	if strings.Contains(raw, "=") {
		for _, seg := range strings.Split(raw, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(seg), "=")
			if !ok {
				continue
			}
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if k == "" || v == "" {
				continue
			}
			pairs = append(pairs, k+"="+v)
			if k == "__Secure-3PAPISID" || (sapisid == "" && k == "SAPISID") {
				sapisid = v
			}
		}
		return strings.Join(pairs, "; "), sapisid
	}
	return "", ""
}

func (p *plugin) fetchYouTubeProfile(ctx context.Context, cred youtubeCredential) (*pluginv1.AccountProfile, bool) {
	body, _ := json.Marshal(map[string]any{
		"context": map[string]any{
			"client": map[string]any{
				"clientName":    "WEB_REMIX",
				"clientVersion": "1.20250101.01.00",
			},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.innertubeEP+"/account/account_menu?prettyPrint=false", bytes.NewReader(body))
	if err != nil {
		return nil, false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://music.youtube.com")
	applyInnertubeAuth(req, cred)
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, false
	}
	name, handle, avatar := extractAccountMenuProfile(raw)
	if name == "" {
		return nil, false
	}
	tier := "Connected"
	if strings.Contains(string(raw), "Premium") {
		tier = "Premium"
	}
	return pluginv1.AccountProfile_builder{
		DisplayName: proto.String(name),
		AvatarUrl:   proto.String(avatar),
		Tier:        proto.String(tier),
		Subtitle:    proto.String(handle),
	}.Build(), true
}

func extractAccountMenuProfile(raw []byte) (name, handle, avatar string) {
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", "", ""
	}
	var walk func(v any)
	walk = func(v any) {
		switch m := v.(type) {
		case map[string]any:
			if hdr, ok := m["activeAccountHeaderRenderer"].(map[string]any); ok {
				name = extractRunsText(hdr["accountName"])
				handle = extractRunsText(hdr["channelHandle"])
				if photo, ok := hdr["accountPhoto"].(map[string]any); ok {
					if thumbs, ok := photo["thumbnails"].([]any); ok && len(thumbs) > 0 {
						if t, ok := thumbs[len(thumbs)-1].(map[string]any); ok {
							avatar, _ = t["url"].(string)
						}
					}
				}
				return
			}
			for _, c := range m {
				if name != "" {
					return
				}
				walk(c)
			}
		case []any:
			for _, c := range m {
				if name != "" {
					return
				}
				walk(c)
			}
		}
	}
	walk(parsed)
	return name, handle, avatar
}

func extractRunsText(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	if s, ok := m["simpleText"].(string); ok {
		return s
	}
	if runs, ok := m["runs"].([]any); ok {
		var sb strings.Builder
		for _, r := range runs {
			if rm, ok := r.(map[string]any); ok {
				if t, ok := rm["text"].(string); ok {
					sb.WriteString(t)
				}
			}
		}
		return sb.String()
	}
	return ""
}

// ============================================================================
// AccountLinkService
// ============================================================================

func (p *plugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
	clientID, clientSecret := p.oauthClientCreds()
	hasOAuth := clientID != "" && clientSecret != ""
	_, hasYtDlp := p.resolveYtDlpBin()

	browserMethod := pluginv1.AccountLoginMethod_builder{
		Id:          proto.String("browser_import"),
		Name:        proto.String("One-Click Browser Import"),
		Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_COOKIE.Enum(),
		Description: proto.String("Import your existing music.youtube.com session directly from a local browser (Chrome, Safari, Edge, Brave, Firefox)"),
		Advanced:    proto.Bool(!hasYtDlp),
	}.Build()
	pasteMethod := pluginv1.AccountLoginMethod_builder{
		Id:          proto.String("cookies_txt"),
		Name:        proto.String("Paste cURL / Cookie"),
		Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_COOKIES_FILE.Enum(),
		Description: proto.String("Paste Copy as cURL from music.youtube.com DevTools, a Cookie header, or upload Netscape cookies.txt"),
	}.Build()
	oauthMethod := pluginv1.AccountLoginMethod_builder{
		Id:          proto.String("device_code"),
		Name:        proto.String("YouTube TV Code (OAuth)"),
		Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_DEVICE_CODE.Enum(),
		Description: proto.String("Sign in at google.com/device with automatic token refresh (requires OAuth Client ID/Secret in plugin settings)"),
		Advanced:    proto.Bool(!hasOAuth),
	}.Build()

	var methods []*pluginv1.AccountLoginMethod
	switch {
	case hasOAuth:
		methods = []*pluginv1.AccountLoginMethod{oauthMethod, browserMethod, pasteMethod}
	case hasYtDlp:
		methods = []*pluginv1.AccountLoginMethod{browserMethod, pasteMethod, oauthMethod}
	default:
		methods = []*pluginv1.AccountLoginMethod{pasteMethod, browserMethod, oauthMethod}
	}
	return pluginv1.ListAccountProvidersResponse_builder{
		Providers: []*pluginv1.AccountProviderInfo{
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("youtube"),
				Name:           proto.String("YouTube Music"),
				Description:    proto.String("One-click import from your local browser, or paste Copy as cURL / cookies.txt from music.youtube.com."),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(true),
				Methods:        methods,
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) StartAccountLogin(ctx context.Context, req *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	if req.GetProvider() != "youtube" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	switch req.GetMethod() {
	case "device_code":
		clientID, clientSecret := p.oauthClientCreds()
		if clientID == "" || clientSecret == "" {
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("YouTube TV Device Code login requires a Google Cloud OAuth Client ID & Secret (type: TVs and Limited Input devices) in the YouTube Music plugin settings. Use Browser cookies.txt for instant setup without Google Cloud."),
				}.Build(),
			}.Build(), nil
		}
		form := url.Values{}
		form.Set("client_id", clientID)
		form.Set("scope", youtubeOAuthScope)
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.oauthBase()+"/device/code", strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := p.httpClient.Do(httpReq)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "request YouTube device code: %v", err).WithCause(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		var payload struct {
			DeviceCode      string `json:"device_code"`
			UserCode        string `json:"user_code"`
			VerificationURL string `json:"verification_url"`
			Interval        int32  `json:"interval"`
			Error           string `json:"error"`
			ErrorDesc       string `json:"error_description"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil || payload.DeviceCode == "" || payload.UserCode == "" {
			msg := payload.ErrorDesc
			if msg == "" {
				msg = payload.Error
			}
			if msg == "" {
				msg = "Google OAuth did not return a device code (configure custom OAuth Client ID/Secret in plugin settings or use cookies.txt)"
			}
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String(msg),
				}.Build(),
			}.Build(), nil
		}
		interval := payload.Interval
		if interval < 5 {
			interval = 5
		}
		verURL := payload.VerificationURL
		if verURL == "" {
			verURL = "https://www.google.com/device"
		}
		stRaw, _ := json.Marshal(ytDeviceState{DeviceCode: payload.DeviceCode, Interval: interval})
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(string(stRaw)),
				PollAfterMs: proto.Int32(interval * 1000),
				DeviceCode: pluginv1.AccountLoginDeviceCode_builder{
					VerificationUrl: proto.String(verURL),
					UserCode:        proto.String(payload.UserCode),
					QrContent:       proto.String(verURL),
				}.Build(),
				Message: proto.String("Open the link or scan the QR code and enter the code above."),
			}.Build(),
		}.Build(), nil

	case "browser_import":
		if _, ok := p.resolveYtDlpBin(); !ok {
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("One-click browser import requires yt-dlp on the server host. Use Paste cURL / Cookie instead."),
				}.Build(),
			}.Build(), nil
		}
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("browser"),
					Message:     proto.String("Choose a browser already signed in to YouTube Music"),
					Placeholder: proto.String("chrome (or chrome:Profile 1)"),
					Help:        proto.String("Reads only YouTube/Google cookies from the selected browser on this server host and stores them encrypted. On macOS, Chrome/Edge/Brave may ask Keychain permission once; Safari requires Full Disk Access."),
				}.Build(),
			}.Build(),
		}.Build(), nil

	case "cookies_txt":
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("cookies_txt"),
					Message:     proto.String("Paste Copy as cURL, Cookie header, or cookies.txt"),
					Placeholder: proto.String("curl 'https://music.youtube.com/...' -b 'SAPISID=...'  OR  # Netscape HTTP Cookie File"),
					Secret:      proto.Bool(true),
					Multiline:   proto.Bool(true),
					AcceptFile:  proto.String(".txt"),
					Help:        proto.String("Open music.youtube.com → open DevTools (macOS: Option+Cmd+I, Windows/Linux: F12 or Ctrl+Shift+I) → Network → right-click any request → Copy as cURL → paste here (or upload a Netscape cookies.txt file). Only YouTube/Google login cookies are stored, encrypted at rest."),
				}.Build(),
			}.Build(),
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported login method %q", req.GetMethod())
	}
}

func (p *plugin) PollAccountLogin(ctx context.Context, req *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	if req.GetProvider() != "youtube" || req.GetMethod() != "device_code" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "polling is only supported for device_code login")
	}
	var st ytDeviceState
	if err := json.Unmarshal([]byte(req.GetState()), &st); err != nil || st.DeviceCode == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid device code state")
	}
	clientID, clientSecret := p.oauthClientCreds()
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("device_code", st.DeviceCode)
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.oauthBase()+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "poll Google token: %v", err).WithCause(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	var payload struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		Error        string `json:"error"`
		ErrorDesc    string `json:"error_description"`
	}
	_ = json.Unmarshal(raw, &payload)

	switch payload.Error {
	case "authorization_pending":
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(req.GetState()),
				PollAfterMs: proto.Int32(max(st.Interval, 5) * 1000),
				Message:     proto.String("Waiting for authorization..."),
			}.Build(),
		}.Build(), nil
	case "slow_down":
		st.Interval += 5
		nextState, _ := json.Marshal(st)
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(string(nextState)),
				PollAfterMs: proto.Int32(st.Interval * 1000),
				Message:     proto.String("Waiting for authorization..."),
			}.Build(),
		}.Build(), nil
	case "expired_token":
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_EXPIRED.Enum(),
				Message: proto.String("Device code expired. Start again for a fresh code."),
			}.Build(),
		}.Build(), nil
	case "":
		if payload.AccessToken == "" {
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Google returned an empty access token"),
				}.Build(),
			}.Build(), nil
		}
		cred := youtubeCredential{
			Kind:         "oauth",
			AccessToken:  payload.AccessToken,
			RefreshToken: payload.RefreshToken,
		}
		prof, ok := p.fetchYouTubeProfile(ctx, cred)
		if !ok {
			prof = pluginv1.AccountProfile_builder{DisplayName: proto.String("YouTube Music Account"), Tier: proto.String("OAuth")}.Build()
		}
		cred.AccountName = prof.GetDisplayName()
		credRaw, _ := json.Marshal(cred)
		expSec := payload.ExpiresIn
		if expSec <= 0 {
			expSec = 3600
		}
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
				Message: proto.String("Connected to YouTube Music"),
				Result: pluginv1.AccountCredentialResult_builder{
					CredentialJson: proto.String(string(credRaw)),
					Profile:        prof,
					Renewable:      proto.Bool(payload.RefreshToken != ""),
					ExpiresAt:      timestamppb.New(time.Now().Add(time.Duration(expSec) * time.Second)),
				}.Build(),
			}.Build(),
		}.Build(), nil
	default:
		msg := payload.ErrorDesc
		if msg == "" {
			msg = payload.Error
		}
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String(msg),
			}.Build(),
		}.Build(), nil
	}
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	if req.GetProvider() != "youtube" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "unsupported prompt method")
	}
	switch req.GetMethod() {
	case "browser_import":
		return p.answerBrowserImport(ctx, req.GetValue())
	case "cookies_txt":
		txt := strings.TrimSpace(req.GetValue())
		normalized, sapisid := normalizeYouTubeCookies(txt)
		if normalized == "" || sapisid == "" {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("No YouTube login cookies found (missing SAPISID / __Secure-3PAPISID). Make sure you are signed in to music.youtube.com and paste either 'Copy as cURL', the Cookie header, or a Netscape cookies.txt file."),
				}.Build(),
			}.Build(), nil
		}
		return p.finishYouTubeCookieLogin(ctx, normalized, "YouTube Music (Cookies)", "YouTube Music cookies saved")
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "unsupported prompt method")
	}
}

func (p *plugin) answerBrowserImport(ctx context.Context, rawSpec string) (*pluginv1.AnswerAccountLoginResponse, error) {
	spec := strings.TrimSpace(rawSpec)
	m := browserSpecRE.FindStringSubmatch(spec)
	if len(m) == 0 {
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String("Unsupported browser. Choose one of: chrome, safari, edge, brave, firefox, vivaldi, opera, chromium (optionally followed by :ProfileName)."),
			}.Build(),
		}.Build(), nil
	}
	browserName := strings.ToLower(m[1])
	normalizedSpec := browserName + m[2]

	ytBin, ok := p.resolveYtDlpBin()
	if !ok {
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String("yt-dlp was not found on the server host. Install yt-dlp or use Paste cURL / Cookie instead."),
			}.Build(),
		}.Build(), nil
	}

	tmpFile, err := os.CreateTemp("", "mavio-yt-browser-*.txt")
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "create temp cookie file: %v", err).WithCause(err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Chmod(0o600)
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tmpPath) }()

	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// Passing --cookies-from-browser alongside --cookies without a URL dumps the
	// browser cookie jar into tmpPath during yt-dlp's close() without network I/O.
	cmd := exec.CommandContext(runCtx, ytBin, "--cookies-from-browser", normalizedSpec, "--cookies", tmpPath, "--no-warnings")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()

	rawDump, readErr := os.ReadFile(tmpPath)
	filtered, sapisid := "", ""
	if readErr == nil && len(rawDump) > 0 {
		filtered, sapisid = filterYouTubeNetscapeCookies(string(rawDump))
	}
	if filtered == "" || sapisid == "" {
		errText := strings.TrimSpace(stderr.String())
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String(friendlyBrowserImportError(browserName, errText)),
			}.Build(),
		}.Build(), nil
	}

	label := strings.ToUpper(browserName[:1]) + browserName[1:]
	return p.finishYouTubeCookieLogin(ctx, filtered, "YouTube Music ("+label+")", "Imported YouTube Music session from "+label)
}

func friendlyBrowserImportError(browser, stderr string) string {
	lower := strings.ToLower(stderr)
	switch {
	case strings.Contains(lower, "operation not permitted"):
		return fmt.Sprintf("Permission denied reading %s cookies. On macOS, grant Full Disk Access / App Data access to the process running Mavio, or use Paste cURL / Cookie instead.", browser)
	case strings.Contains(lower, "could not find"):
		// On macOS Sequoia+, yt-dlp reports "could not find ... in '<dir>'" even when the
		// browser is installed if TCC denies reading its Application Support directory.
		if m := quotedPathRE.FindStringSubmatch(stderr); len(m) == 2 {
			if _, err := os.ReadDir(m[1]); err != nil && errors.Is(err, os.ErrPermission) {
				return fmt.Sprintf("macOS privacy permissions blocked reading %s data (%s). Grant Full Disk Access / App Data access to the terminal or app running Mavio (then restart Mavio), or use Paste cURL / Cookie instead.", browser, m[1])
			}
		}
		return fmt.Sprintf("Could not find a %s profile on this server host. Make sure %s is installed here, or use Paste cURL / Cookie.", browser, browser)
	case strings.Contains(lower, "keychain") || strings.Contains(lower, "decrypt") || strings.Contains(lower, "keyring"):
		return fmt.Sprintf("Could not decrypt %s cookies (Keychain/keyring access denied). Allow Keychain access on this host or use Paste cURL / Cookie.", browser)
	case strings.Contains(lower, "database is locked"):
		return fmt.Sprintf("%s cookie database is currently locked. Retry in a moment or use Paste cURL / Cookie.", browser)
	default:
		return fmt.Sprintf("No signed-in YouTube Music session found in %s. Open https://music.youtube.com in %s, sign in, and try again.", browser, browser)
	}
}

func (p *plugin) finishYouTubeCookieLogin(ctx context.Context, cookiesTxt, fallbackName, successMsg string) (*pluginv1.AnswerAccountLoginResponse, error) {
	cred := youtubeCredential{Kind: "cookies", CookiesTxt: cookiesTxt}
	prof, ok := p.fetchYouTubeProfile(ctx, cred)
	if !ok {
		prof = pluginv1.AccountProfile_builder{
			DisplayName: proto.String(fallbackName),
			Tier:        proto.String("Cookies"),
		}.Build()
	}
	cred.AccountName = prof.GetDisplayName()
	raw, _ := json.Marshal(cred)
	return pluginv1.AnswerAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
			Message: proto.String(successMsg),
			Result: pluginv1.AccountCredentialResult_builder{
				CredentialJson: proto.String(string(raw)),
				Profile:        prof,
				ExpiresAt:      timestamppb.New(time.Now().Add(30 * 24 * time.Hour)),
			}.Build(),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) buildDiagnostics(ctx context.Context, cred youtubeCredential) []*pluginv1.AccountDiagnostic {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	var diags []*pluginv1.AccountDiagnostic
	// yt-dlp version check
	ytBin, _ := p.resolveYtDlpBin()
	ytOut, ytErr := exec.CommandContext(ctx, ytBin, "--version").Output()
	if ytErr == nil {
		diags = append(diags, pluginv1.AccountDiagnostic_builder{
			Key: proto.String("yt_dlp"), Label: proto.String("yt-dlp"), Value: proto.String(strings.TrimSpace(string(ytOut))), Ok: proto.Bool(true),
		}.Build())
	} else {
		diags = append(diags, pluginv1.AccountDiagnostic_builder{
			Key: proto.String("yt_dlp"), Label: proto.String("yt-dlp"), Value: proto.String("Not found in PATH"), Ok: proto.Bool(false),
		}.Build())
	}
	// PO Token provider status
	if bg := p.bgutilURL(ctx); bg != "" {
		diags = append(diags, pluginv1.AccountDiagnostic_builder{
			Key: proto.String("po_token"), Label: proto.String("PO Token"), Value: proto.String("Automatic (bgutil-pot container)"), Ok: proto.Bool(true),
		}.Build())
	} else if cfg.POToken != "" {
		diags = append(diags, pluginv1.AccountDiagnostic_builder{
			Key: proto.String("po_token"), Label: proto.String("PO Token"), Value: proto.String("Configured manually"), Ok: proto.Bool(true),
		}.Build())
	} else {
		diags = append(diags, pluginv1.AccountDiagnostic_builder{
			Key: proto.String("po_token"), Label: proto.String("PO Token"), Value: proto.String("Not configured (optional bgutil-pot container recommended)"), Ok: proto.Bool(false),
		}.Build())
	}
	// Proxy status
	proxyVal := "Direct"
	if cfg.Proxy != "" {
		proxyVal = "Configured"
	}
	diags = append(diags, pluginv1.AccountDiagnostic_builder{
		Key: proto.String("proxy"), Label: proto.String("Proxy"), Value: proto.String(proxyVal), Ok: proto.Bool(true),
	}.Build())
	// Auth mode
	authVal := "Anonymous"
	if cred.Kind == "oauth" && cred.AccessToken != "" {
		authVal = "YouTube TV OAuth"
	} else if cred.CookiesTxt != "" {
		authVal = "Browser cookies.txt"
	}
	diags = append(diags, pluginv1.AccountDiagnostic_builder{
		Key: proto.String("auth"), Label: proto.String("Authentication"), Value: proto.String(authVal), Ok: proto.Bool(authVal != "Anonymous"),
	}.Build())
	return diags
}

func (p *plugin) VerifyAccount(ctx context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	if req.GetProvider() != "youtube" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred youtubeCredential
	_ = json.Unmarshal([]byte(req.GetCredentialJson()), &cred)
	diags := p.buildDiagnostics(ctx, cred)
	if cred.AccessToken == "" && cred.CookiesTxt == "" {
		return pluginv1.VerifyAccountResponse_builder{
			Status:      pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED.Enum(),
			Message:     proto.String("Anonymous InnerTube active; link an account for personal playlists or cookies.txt playback."),
			Diagnostics: diags,
		}.Build(), nil
	}
	if prof, ok := p.fetchYouTubeProfile(ctx, cred); ok {
		return pluginv1.VerifyAccountResponse_builder{
			Status:      pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
			Profile:     prof,
			Message:     proto.String("YouTube Music account verified"),
			Diagnostics: diags,
		}.Build(), nil
	}
	// If OAuth failed but has refresh_token, try refreshing transparently.
	if cred.Kind == "oauth" && cred.RefreshToken != "" {
		if ref, err := p.RefreshAccount(ctx, pluginv1.RefreshAccountRequest_builder{
			Provider:       proto.String("youtube"),
			CredentialJson: proto.String(req.GetCredentialJson()),
		}.Build()); err == nil {
			return pluginv1.VerifyAccountResponse_builder{
				Status:                  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
				Profile:                 ref.GetProfile(),
				RefreshedCredentialJson: proto.String(ref.GetCredentialJson()),
				ExpiresAt:               ref.GetExpiresAt(),
				Message:                 proto.String("Refreshed OAuth token and verified"),
				Diagnostics:             diags,
			}.Build(), nil
		}
	}
	return pluginv1.VerifyAccountResponse_builder{
		Status:      pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED.Enum(),
		Message:     proto.String("Stored credentials could not authenticate with YouTube Music; please reconnect."),
		Diagnostics: diags,
	}.Build(), nil
}

func (p *plugin) RefreshAccount(ctx context.Context, req *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	var cred youtubeCredential
	if err := json.Unmarshal([]byte(req.GetCredentialJson()), &cred); err != nil || cred.RefreshToken == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "no OAuth refresh token stored")
	}
	clientID, clientSecret := p.oauthClientCreds()
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("refresh_token", cred.RefreshToken)
	form.Set("grant_type", "refresh_token")
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.oauthBase()+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "refresh Google OAuth token: %v", err).WithCause(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
		Error       string `json:"error"`
	}
	_ = json.Unmarshal(raw, &payload)
	if payload.AccessToken == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "Google OAuth refresh token revoked or expired")
	}
	cred.AccessToken = payload.AccessToken
	prof, ok := p.fetchYouTubeProfile(ctx, cred)
	if !ok && cred.AccountName != "" {
		prof = pluginv1.AccountProfile_builder{DisplayName: proto.String(cred.AccountName), Tier: proto.String("OAuth")}.Build()
	}
	credJSON, _ := json.Marshal(cred)
	expSec := payload.ExpiresIn
	if expSec <= 0 {
		expSec = 3600
	}
	return pluginv1.RefreshAccountResponse_builder{
		CredentialJson: proto.String(string(credJSON)),
		Profile:        prof,
		ExpiresAt:      timestamppb.New(time.Now().Add(time.Duration(expSec) * time.Second)),
	}.Build(), nil
}

// writeTempCookies writes cookiesTxt to a 0600 temp file and returns its path + cleanup func.
func writeTempCookies(cookiesTxt string) (string, func(), error) {
	f, err := os.CreateTemp("", "mavio-yt-cookies-*.txt")
	if err != nil {
		return "", nil, err
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }
	if err := os.Chmod(path, 0o600); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, err
	}
	if _, err := f.WriteString(cookiesTxt); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

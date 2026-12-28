package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// NetEase weapi standard encryption constants (publicly documented web client protocol).
const (
	weapiPresetKey = "0CoJUm6Qyw8W8jud"
	weapiIV        = "0102030405060708"
	weapiPubModHex = "00e0b509f6259df8642dbc35662901477df22677ec152b5ff68ace615bb7b725152b3ab17a876aea8a5aa76d2e417629ec4ee341f56135fccf695280104e0312ecbda92557c93870114af6c9d05c4f7f0c3685b7a46bee255932575cce10b424d813cfe4875d3e82047b97ddef52741d546b8e289dc6935b3ece0462db0a22b8e7"
	weapiPubExpHex = "010001"
	weapiBase62    = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

type neteaseCredential struct {
	Cookie string `json:"cookie"`
	UserID string `json:"user_id,omitempty"`
}

type neteaseLoginState struct {
	Unikey  string `json:"unikey,omitempty"`
	UseEAPI bool   `json:"use_eapi,omitempty"`
	Phone   string `json:"phone,omitempty"`
	CTCode  string `json:"ctcode,omitempty"`
}

func weapiEncrypt(payload any) (params, encSecKey string, err error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}
	var sec [16]byte
	if _, err := rand.Read(sec[:]); err != nil {
		return "", "", err
	}
	secretKey := make([]byte, 16)
	for i, b := range sec {
		secretKey[i] = weapiBase62[int(b)%len(weapiBase62)]
	}
	first, err := aesCBCEncrypt(raw, []byte(weapiPresetKey), []byte(weapiIV))
	if err != nil {
		return "", "", err
	}
	second, err := aesCBCEncrypt([]byte(first), secretKey, []byte(weapiIV))
	if err != nil {
		return "", "", err
	}
	rev := make([]byte, len(secretKey))
	for i := range secretKey {
		rev[i] = secretKey[len(secretKey)-1-i]
	}
	encSecKey, err = rsaNoPaddingHex(rev)
	if err != nil {
		return "", "", err
	}
	return second, encSecKey, nil
}

func aesCBCEncrypt(plain, key, iv []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	padded := append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(out), nil
}

func rsaNoPaddingHex(msg []byte) (string, error) {
	modBytes, err := hex.DecodeString(weapiPubModHex)
	if err != nil {
		return "", err
	}
	expBytes, err := hex.DecodeString(weapiPubExpHex)
	if err != nil {
		return "", err
	}
	n := new(big.Int).SetBytes(modBytes)
	e := new(big.Int).SetBytes(expBytes)
	m := new(big.Int).SetBytes(msg)
	c := new(big.Int).Exp(m, e, n)
	h := hex.EncodeToString(c.Bytes())
	if len(h) < 256 {
		h = strings.Repeat("0", 256-len(h)) + h
	}
	return h, nil
}

func (p *plugin) postAPIForm(ctx context.Context, path string, form url.Values, cookie string) ([]byte, []*http.Cookie, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, p.apiBase()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", "https://music.163.com/")
	req.Header.Set("Origin", "https://music.163.com")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	ck := "os=pc; appver=2.9.7"
	if cookie != "" {
		ck = cookie + "; " + ck
	}
	req.Header.Set("Cookie", ck)
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, nil, err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	cookies := resp.Cookies()
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, nil, readErr
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("netease status %d", resp.StatusCode)
	}
	return body, cookies, nil
}

func (p *plugin) postWeapi(ctx context.Context, path string, payload any, cookie string) ([]byte, []*http.Cookie, error) {
	params, encSecKey, err := weapiEncrypt(payload)
	if err != nil {
		return nil, nil, err
	}
	form := url.Values{}
	form.Set("params", params)
	form.Set("encSecKey", encSecKey)
	return p.postAPIForm(ctx, path, form, cookie)
}

func (p *plugin) resolvedCookie(ctx context.Context) string {
	var cred neteaseCredential
	if guest.DecodeAccountCredential(ctx, "netease", &cred) && cred.Cookie != "" {
		return cred.Cookie
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.cfg.Cookie
}

func extractNeteaseCookie(cookies []*http.Cookie, bodyCookie string) string {
	parts := map[string]string{}
	for _, c := range cookies {
		if c.Value != "" && (c.Name == "MUSIC_U" || c.Name == "__csrf" || c.Name == "NMTID") {
			parts[c.Name] = c.Value
		}
	}
	if bodyCookie != "" {
		for _, seg := range strings.Split(bodyCookie, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(seg), "=")
			if !ok {
				continue
			}
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if v != "" && (k == "MUSIC_U" || k == "__csrf" || k == "NMTID") {
				parts[k] = v
			}
		}
	}
	var out []string
	for _, k := range []string{"MUSIC_U", "__csrf", "NMTID"} {
		if v := parts[k]; v != "" {
			out = append(out, k+"="+v)
		}
	}
	return strings.Join(out, "; ")
}

var musicURE = regexp.MustCompile(`(?i)MUSIC_U=([^;\s]+)`)

func normalizeNeteaseCookieInput(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "Cookie:")
	s = strings.TrimPrefix(s, "cookie:")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if m := musicURE.FindStringSubmatch(s); len(m) == 2 {
		return extractNeteaseCookie(nil, s)
	}
	// Bare MUSIC_U value without key prefix.
	if !strings.Contains(s, "=") && len(s) >= 24 {
		return "MUSIC_U=" + s
	}
	return s
}

func (p *plugin) fetchNeteaseProfile(ctx context.Context, cookie string) (*pluginv1.AccountProfile, bool, error) {
	body, _, err := p.postEAPIFull(ctx, "/api/nuser/account/get", map[string]any{}, cookie, []int{200})
	if err != nil {
		body, _, err = p.postWeapi(ctx, "/weapi/nuser/account/get", map[string]any{}, cookie)
		if err != nil {
			return nil, false, err
		}
	}
	var resp struct {
		Code    int `json:"code"`
		Account *struct {
			ID      int64  `json:"id"`
			VipType int    `json:"vipType"`
			Anon    bool   `json:"anonimousUser"`
			User    string `json:"userName"`
		} `json:"account"`
		Profile *struct {
			UserID    int64  `json:"userId"`
			Nickname  string `json:"nickname"`
			AvatarURL string `json:"avatarUrl"`
			VipType   int    `json:"vipType"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, false, err
	}
	if resp.Code != 200 || resp.Profile == nil || resp.Profile.UserID == 0 {
		return nil, false, nil
	}
	if resp.Account != nil && resp.Account.Anon {
		return nil, false, nil
	}
	vip := resp.Profile.VipType
	if vip == 0 && resp.Account != nil {
		vip = resp.Account.VipType
	}
	tier := "Free"
	switch {
	case vip >= 11:
		tier = "VIP"
	case vip > 0:
		tier = "VIP"
	}
	return pluginv1.AccountProfile_builder{
		AccountId:   proto.String(strconv.FormatInt(resp.Profile.UserID, 10)),
		DisplayName: proto.String(resp.Profile.Nickname),
		AvatarUrl:   proto.String(resp.Profile.AvatarURL),
		Tier:        proto.String(tier),
		Subtitle:    proto.String("UID " + strconv.FormatInt(resp.Profile.UserID, 10)),
	}.Build(), true, nil
}

// ============================================================================
// AccountLinkService
// ============================================================================

func (p *plugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
	return pluginv1.ListAccountProvidersResponse_builder{
		Providers: []*pluginv1.AccountProviderInfo{
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("netease"),
				Name:           proto.String("NetEase Cloud Music"),
				Description:    proto.String("Scan QR code with the NetEase Cloud Music mobile app to sync personal playlists and unlock VIP streams."),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(true),
				Methods: []*pluginv1.AccountLoginMethod{
					pluginv1.AccountLoginMethod_builder{
						Id:          proto.String("qr"),
						Name:        proto.String("QR Code"),
						Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_QR.Enum(),
						Description: proto.String("Scan with the NetEase Cloud Music mobile app"),
					}.Build(),
					pluginv1.AccountLoginMethod_builder{
						Id:          proto.String("sms"),
						Name:        proto.String("SMS Code"),
						Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_SMS.Enum(),
						Description: proto.String("Sign in using a mobile phone verification code"),
					}.Build(),
					pluginv1.AccountLoginMethod_builder{
						Id:          proto.String("cookie"),
						Name:        proto.String("Manual Cookie"),
						Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_COOKIE.Enum(),
						Description: proto.String("Paste MUSIC_U or Cookie header from music.163.com"),
						Advanced:    proto.Bool(true),
					}.Build(),
				},
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) StartAccountLogin(ctx context.Context, req *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	if req.GetProvider() != "netease" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	switch req.GetMethod() {
	case "qr":
		var resp struct {
			Code   int    `json:"code"`
			Unikey string `json:"unikey"`
		}
		useEAPI := false
		if ebody, _, eerr := p.postEAPIFull(ctx, "/api/login/qrcode/unikey", map[string]any{"type": 3}, "", []int{200}); eerr == nil {
			if json.Unmarshal(ebody, &resp) == nil && resp.Unikey != "" {
				useEAPI = true
			}
		}
		if resp.Unikey == "" {
			form := url.Values{}
			form.Set("type", "1")
			body, _, err := p.postAPIForm(ctx, "/api/login/qrcode/unikey", form, "")
			if err != nil {
				return pluginv1.StartAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String("Unable to reach NetEase Cloud Music (" + err.Error() + "). Check your network or plugin proxy settings and try again."),
					}.Build(),
				}.Build(), nil
			}
			if jsonErr := json.Unmarshal(body, &resp); jsonErr != nil || resp.Unikey == "" {
				// Protocol fallback to weapi only when /api responded without a unikey.
				if wbody, _, werr := p.postWeapi(ctx, "/weapi/login/qrcode/unikey", map[string]any{"type": 1}, ""); werr == nil {
					_ = json.Unmarshal(wbody, &resp)
				}
			}
		}
		if resp.Unikey == "" {
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("NetEase Cloud Music did not return a QR code key. Please try again."),
				}.Build(),
			}.Build(), nil
		}
		stRaw, _ := json.Marshal(neteaseLoginState{Unikey: resp.Unikey, UseEAPI: useEAPI})
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(string(stRaw)),
				PollAfterMs: proto.Int32(2000),
				Qr: pluginv1.AccountLoginQR_builder{
					Content: proto.String("https://music.163.com/login?codekey=" + resp.Unikey),
					Hint:    proto.String("Open NetEase Cloud Music app and scan this QR code"),
				}.Build(),
				Message: proto.String("Waiting for scan..."),
			}.Build(),
		}.Build(), nil

	case "sms":
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("phone"),
					Message:     proto.String("Enter your mobile number"),
					Placeholder: proto.String("13800138000 (or +86 13800138000)"),
					Help:        proto.String("NetEase will send a one-time SMS verification code to this number."),
				}.Build(),
			}.Build(),
		}.Build(), nil

	case "cookie":
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("cookie"),
					Message:     proto.String("Paste your NetEase Cookie"),
					Placeholder: proto.String("MUSIC_U=..."),
					Secret:      proto.Bool(true),
					Multiline:   proto.Bool(true),
					Help:        proto.String("Paste either the MUSIC_U cookie value or the full Cookie header copied from music.163.com."),
				}.Build(),
			}.Build(),
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported login method %q", req.GetMethod())
	}
}

func (p *plugin) PollAccountLogin(ctx context.Context, req *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	if req.GetProvider() != "netease" || req.GetMethod() != "qr" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "polling is only supported for QR login")
	}
	var st neteaseLoginState
	if err := json.Unmarshal([]byte(req.GetState()), &st); err != nil || st.Unikey == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid login state")
	}
	var (
		body    []byte
		cookies []*http.Cookie
		err     error
	)
	if st.UseEAPI {
		body, cookies, err = p.postEAPIFull(ctx, "/api/login/qrcode/client/login", map[string]any{"key": st.Unikey, "type": 3}, "", []int{800, 801, 802, 803})
	} else {
		form := url.Values{}
		form.Set("type", "1")
		form.Set("key", st.Unikey)
		body, cookies, err = p.postAPIForm(ctx, "/api/login/qrcode/client/login", form, "")
	}
	if err != nil {
		// Transient network hiccup while polling: keep the QR code alive and retry next poll.
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(req.GetState()),
				PollAfterMs: proto.Int32(3000),
				Message:     proto.String("Waiting for scan..."),
			}.Build(),
		}.Build(), nil
	}
	var resp struct {
		Code      int    `json:"code"`
		Message   string `json:"message"`
		Cookie    string `json:"cookie"`
		Nickname  string `json:"nickname"`
		AvatarURL string `json:"avatarUrl"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "decode QR status: %v", err).WithCause(err)
	}
	switch resp.Code {
	case 800:
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_EXPIRED.Enum(),
				Message: proto.String("QR code expired. Generate a new QR code to retry."),
			}.Build(),
		}.Build(), nil
	case 801:
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(req.GetState()),
				PollAfterMs: proto.Int32(2000),
				Qr: pluginv1.AccountLoginQR_builder{
					Content: proto.String("https://music.163.com/login?codekey=" + st.Unikey),
					Hint:    proto.String("Open NetEase Cloud Music app and scan this QR code"),
				}.Build(),
				Message: proto.String("Waiting for scan..."),
			}.Build(),
		}.Build(), nil
	case 802:
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SCANNED.Enum(),
				State:       proto.String(req.GetState()),
				PollAfterMs: proto.Int32(1500),
				Qr: pluginv1.AccountLoginQR_builder{
					Content: proto.String("https://music.163.com/login?codekey=" + st.Unikey),
				}.Build(),
				ScannedProfile: pluginv1.AccountProfile_builder{
					DisplayName: proto.String(resp.Nickname),
					AvatarUrl:   proto.String(resp.AvatarURL),
				}.Build(),
				Message: proto.String("Scanned — confirm sign-in on your phone"),
			}.Build(),
		}.Build(), nil
	case 803:
		cookie := extractNeteaseCookie(cookies, resp.Cookie)
		if cookie == "" {
			return pluginv1.PollAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("NetEase confirmed login but returned no MUSIC_U cookie"),
				}.Build(),
			}.Build(), nil
		}
		return p.finishNeteaseLogin(ctx, cookie)
	default:
		msg := resp.Message
		if msg == "" {
			msg = fmt.Sprintf("NetEase QR login failed (code %d)", resp.Code)
		}
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String(msg),
			}.Build(),
		}.Build(), nil
	}
}

func (p *plugin) finishNeteaseLogin(ctx context.Context, cookie string) (*pluginv1.PollAccountLoginResponse, error) {
	step, err := p.buildNeteaseSuccessStep(ctx, cookie)
	if err != nil {
		return nil, err
	}
	return pluginv1.PollAccountLoginResponse_builder{Step: step}.Build(), nil
}

func (p *plugin) buildNeteaseSuccessStep(ctx context.Context, cookie string) (*pluginv1.AccountLoginStep, error) {
	prof, ok, err := p.fetchNeteaseProfile(ctx, cookie)
	if err != nil || !ok {
		prof = pluginv1.AccountProfile_builder{
			DisplayName: proto.String("NetEase User"),
		}.Build()
	}
	credJSON, _ := json.Marshal(neteaseCredential{
		Cookie: cookie,
		UserID: prof.GetAccountId(),
	})
	return pluginv1.AccountLoginStep_builder{
		Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
		Message: proto.String("Connected to NetEase Cloud Music"),
		Result: pluginv1.AccountCredentialResult_builder{
			CredentialJson: proto.String(string(credJSON)),
			Profile:        prof,
			ExpiresAt:      timestamppb.New(time.Now().Add(90 * 24 * time.Hour)),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	if req.GetProvider() != "netease" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	switch req.GetMethod() {
	case "cookie":
		cookie := normalizeNeteaseCookieInput(req.GetValue())
		if cookie == "" || !strings.Contains(cookie, "MUSIC_U=") {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Could not find a MUSIC_U token in the pasted cookie"),
				}.Build(),
			}.Build(), nil
		}
		prof, ok, err := p.fetchNeteaseProfile(ctx, cookie)
		if err != nil || !ok {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Cookie validation failed — please check that MUSIC_U is fresh and active"),
				}.Build(),
			}.Build(), nil
		}
		credJSON, _ := json.Marshal(neteaseCredential{Cookie: cookie, UserID: prof.GetAccountId()})
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
				Message: proto.String("Connected to NetEase Cloud Music"),
				Result: pluginv1.AccountCredentialResult_builder{
					CredentialJson: proto.String(string(credJSON)),
					Profile:        prof,
					ExpiresAt:      timestamppb.New(time.Now().Add(90 * 24 * time.Hour)),
				}.Build(),
			}.Build(),
		}.Build(), nil

	case "sms":
		if req.GetPromptId() == "phone" {
			ctcode, phone := parsePhoneNumber(req.GetValue())
			if phone == "" {
				return pluginv1.AnswerAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String("Invalid mobile number"),
					}.Build(),
				}.Build(), nil
			}
			body, _, err := p.postWeapi(ctx, "/weapi/sms/captcha/sent", map[string]any{
				"ctcode":    ctcode,
				"cellphone": phone,
			}, "")
			if err != nil {
				return nil, connect.Errorf(connect.CodeUnavailable, "send SMS code: %v", err).WithCause(err)
			}
			var resp struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			_ = json.Unmarshal(body, &resp)
			if resp.Code != 200 {
				msg := resp.Message
				if msg == "" {
					msg = fmt.Sprintf("Failed to send SMS code (code %d)", resp.Code)
				}
				return pluginv1.AnswerAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String(msg),
					}.Build(),
				}.Build(), nil
			}
			stRaw, _ := json.Marshal(neteaseLoginState{Phone: phone, CTCode: ctcode})
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
					State:  proto.String(string(stRaw)),
					Prompt: pluginv1.AccountLoginPrompt_builder{
						Id:          proto.String("code"),
						Message:     proto.String("Enter the SMS verification code"),
						Placeholder: proto.String("1234"),
					}.Build(),
					Message: proto.String("Verification code sent to " + phone),
				}.Build(),
			}.Build(), nil
		}
		var st neteaseLoginState
		if err := json.Unmarshal([]byte(req.GetState()), &st); err != nil || st.Phone == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid SMS login state")
		}
		code := strings.TrimSpace(req.GetValue())
		body, cookies, err := p.postWeapi(ctx, "/weapi/login/cellphone", map[string]any{
			"phone":         st.Phone,
			"countrycode":   st.CTCode,
			"captcha":       code,
			"rememberLogin": "true",
		}, "")
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "verify SMS code: %v", err).WithCause(err)
		}
		var resp struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Cookie  string `json:"cookie"`
		}
		_ = json.Unmarshal(body, &resp)
		if resp.Code != 200 {
			msg := resp.Message
			if msg == "" {
				msg = fmt.Sprintf("SMS login failed (code %d)", resp.Code)
			}
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String(msg),
				}.Build(),
			}.Build(), nil
		}
		cookie := extractNeteaseCookie(cookies, resp.Cookie)
		step, err := p.buildNeteaseSuccessStep(ctx, cookie)
		if err != nil {
			return nil, err
		}
		return pluginv1.AnswerAccountLoginResponse_builder{Step: step}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "method %q does not accept prompt answers", req.GetMethod())
	}
}

func (p *plugin) VerifyAccount(ctx context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	if req.GetProvider() != "netease" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred neteaseCredential
	if req.GetCredentialJson() == "" || json.Unmarshal([]byte(req.GetCredentialJson()), &cred) != nil || cred.Cookie == "" {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED.Enum(),
			Message: proto.String("Anonymous mode active (charts, metadata and lyrics work without signing in)"),
			Diagnostics: []*pluginv1.AccountDiagnostic{
				pluginv1.AccountDiagnostic_builder{Key: proto.String("api"), Label: proto.String("API Endpoint"), Value: proto.String(p.apiBase()), Ok: proto.Bool(true)}.Build(),
			},
		}.Build(), nil
	}
	prof, ok, err := p.fetchNeteaseProfile(ctx, cred.Cookie)
	if err != nil {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_ERROR.Enum(),
			Message: proto.String(err.Error()),
		}.Build(), nil
	}
	if !ok {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED.Enum(),
			Message: proto.String("Session expired — scan QR code again to reconnect"),
		}.Build(), nil
	}
	return pluginv1.VerifyAccountResponse_builder{
		Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
		Profile: prof,
		Message: proto.String("Session active"),
		Diagnostics: []*pluginv1.AccountDiagnostic{
			pluginv1.AccountDiagnostic_builder{Key: proto.String("account"), Label: proto.String("Account"), Value: proto.String(prof.GetDisplayName()), Ok: proto.Bool(true)}.Build(),
			pluginv1.AccountDiagnostic_builder{Key: proto.String("tier"), Label: proto.String("Membership"), Value: proto.String(prof.GetTier()), Ok: proto.Bool(true)}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) RefreshAccount(ctx context.Context, req *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	var cred neteaseCredential
	if err := json.Unmarshal([]byte(req.GetCredentialJson()), &cred); err != nil || cred.Cookie == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "missing NetEase cookie")
	}
	_, cookies, err := p.postWeapi(ctx, "/weapi/login/token/refresh", map[string]any{}, cred.Cookie)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "refresh NetEase token: %v", err).WithCause(err)
	}
	if updated := extractNeteaseCookie(cookies, ""); updated != "" && strings.Contains(updated, "MUSIC_U=") {
		cred.Cookie = updated
	}
	prof, ok, err := p.fetchNeteaseProfile(ctx, cred.Cookie)
	if err != nil || !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "NetEase session expired")
	}
	raw, _ := json.Marshal(cred)
	return pluginv1.RefreshAccountResponse_builder{
		CredentialJson: proto.String(string(raw)),
		Profile:        prof,
		ExpiresAt:      timestamppb.New(time.Now().Add(90 * 24 * time.Hour)),
	}.Build(), nil
}

func parsePhoneNumber(input string) (ctcode, phone string) {
	s := strings.TrimSpace(input)
	ctcode = "86"
	if strings.HasPrefix(s, "+") {
		s = strings.TrimPrefix(s, "+")
		if idx := strings.IndexAny(s, " -"); idx > 0 {
			ctcode = strings.TrimSpace(s[:idx])
			s = s[idx+1:]
		}
	}
	var digits strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	return ctcode, digits.String()
}

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const spotifyScopes = "user-read-private user-library-read user-library-modify playlist-read-private playlist-read-collaborative playlist-modify-public playlist-modify-private user-top-read user-read-recently-played user-follow-read user-follow-modify"

type spotifyCredential struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	UserID       string `json:"user_id,omitempty"`
	DisplayName  string `json:"display_name,omitempty"`
}

type spotifyPKCEState struct {
	Verifier    string `json:"verifier"`
	RedirectURI string `json:"redirect_uri"`
	ClientID    string `json:"client_id"`
}

type spotifyTokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

type spotifyUserProfile struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Product     string `json:"product"`
	Images      []struct {
		URL string `json:"url"`
	} `json:"images"`
}

func generatePKCE() (verifier, challenge string, err error) {
	buf := make([]byte, 48)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func extractAuthCode(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") || strings.Contains(s, "code=") {
		if u, err := url.Parse(s); err == nil {
			if c := strings.TrimSpace(u.Query().Get("code")); c != "" {
				return c
			}
		}
		if idx := strings.Index(s, "code="); idx >= 0 {
			rest := s[idx+5:]
			if amp := strings.IndexByte(rest, '&'); amp >= 0 {
				rest = rest[:amp]
			}
			if decoded, err := url.QueryUnescape(rest); err == nil && strings.TrimSpace(decoded) != "" {
				return strings.TrimSpace(decoded)
			}
		}
	}
	return s
}

func (p *plugin) resolvedUserCred(ctx context.Context) (spotifyCredential, bool) {
	var cred spotifyCredential
	if guest.DecodeAccountCredential(ctx, "spotify", &cred) && strings.TrimSpace(cred.AccessToken) != "" {
		return cred, true
	}
	p.mu.RLock()
	ov := p.credOverride
	p.mu.RUnlock()
	if ov != nil && strings.TrimSpace(ov.AccessToken) != "" {
		return *ov, true
	}
	return spotifyCredential{}, false
}

func (p *plugin) exchangeToken(ctx context.Context, form url.Values) (*spotifyTokenResponse, error) {
	fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fctx, http.MethodPost, p.accountsBase+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	var out spotifyTokenResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("spotify token decode (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || out.Error != "" {
		msg := out.ErrorDesc
		if msg == "" {
			msg = out.Error
		}
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("spotify token error: %s", msg)
	}
	if out.AccessToken == "" {
		return nil, fmt.Errorf("spotify token response missing access_token")
	}
	return &out, nil
}

func (p *plugin) fetchMe(ctx context.Context, accessToken string) (*spotifyUserProfile, int, error) {
	fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, p.apiBase+"/v1/me", nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, resp.StatusCode, fmt.Errorf("spotify /v1/me HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var me spotifyUserProfile
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&me); err != nil {
		return nil, resp.StatusCode, err
	}
	return &me, resp.StatusCode, nil
}

func spotifyAccountProfile(me *spotifyUserProfile) *pluginv1.AccountProfile {
	if me == nil {
		return pluginv1.AccountProfile_builder{DisplayName: proto.String("Spotify User")}.Build()
	}
	name := strings.TrimSpace(me.DisplayName)
	if name == "" {
		name = me.ID
	}
	if name == "" {
		name = "Spotify User"
	}
	tier := ""
	switch strings.ToLower(me.Product) {
	case "premium":
		tier = "Premium"
	case "free", "open":
		tier = "Free"
	}
	avatar := ""
	if len(me.Images) > 0 {
		avatar = me.Images[0].URL
	}
	return pluginv1.AccountProfile_builder{
		AccountId:   proto.String(me.ID),
		DisplayName: proto.String(name),
		AvatarUrl:   proto.String(avatar),
		Tier:        proto.String(tier),
		Subtitle:    proto.String(me.ID),
	}.Build()
}

func (p *plugin) refreshSpotifyCred(ctx context.Context, cred spotifyCredential) (spotifyCredential, error) {
	if strings.TrimSpace(cred.RefreshToken) == "" {
		return cred, fmt.Errorf("no refresh token stored")
	}
	cfg := p.config()
	clientID := strings.TrimSpace(cred.ClientID)
	if clientID == "" {
		clientID = strings.TrimSpace(cfg.ClientID)
	}
	if clientID == "" {
		return cred, fmt.Errorf("spotify client_id is required to refresh tokens")
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", cred.RefreshToken)
	form.Set("client_id", clientID)
	if sec := strings.TrimSpace(cfg.ClientSecret); sec != "" {
		form.Set("client_secret", sec)
	}
	tok, err := p.exchangeToken(ctx, form)
	if err != nil {
		return cred, err
	}
	next := cred
	next.AccessToken = tok.AccessToken
	if tok.RefreshToken != "" {
		next.RefreshToken = tok.RefreshToken
	}
	if tok.ExpiresIn > 0 {
		next.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).Unix()
	}
	next.ClientID = clientID
	return next, nil
}

func (p *plugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
	cfg := p.config()
	var methods []*pluginv1.AccountLoginMethod
	if strings.TrimSpace(cfg.ClientID) != "" {
		methods = append(methods, pluginv1.AccountLoginMethod_builder{
			Id:          proto.String("oauth_pkce"),
			Name:        proto.String("Spotify OAuth (PKCE)"),
			Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_OAUTH_URL.Enum(),
			Description: proto.String("Sign in with Spotify in your browser and paste the redirected URL or code"),
		}.Build())
	}
	methods = append(methods, pluginv1.AccountLoginMethod_builder{
		Id:          proto.String("token"),
		Name:        proto.String("Access Token"),
		Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_TOKEN.Enum(),
		Description: proto.String("Paste an existing Spotify Web API access token"),
		Advanced:    proto.Bool(len(methods) > 0),
	}.Build())

	return pluginv1.ListAccountProvidersResponse_builder{
		Providers: []*pluginv1.AccountProviderInfo{
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("spotify"),
				Name:           proto.String("Spotify"),
				Description:    proto.String("Link your Spotify account to sync playlists, liked songs, saved albums, and personal recommendations."),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(false),
				Methods:        methods,
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) StartAccountLogin(_ context.Context, req *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	if req.GetProvider() != "spotify" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	cfg := p.config()
	switch req.GetMethod() {
	case "oauth_pkce":
		clientID := strings.TrimSpace(cfg.ClientID)
		if clientID == "" {
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Spotify Client ID is not configured in plugin settings"),
				}.Build(),
			}.Build(), nil
		}
		verifier, challenge, err := generatePKCE()
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "generate PKCE: %v", err).WithCause(err)
		}
		redirectURI := strings.TrimSpace(cfg.RedirectURI)
		if redirectURI == "" {
			redirectURI = defaultSpotifyRedirectURI
		}
		stRaw, _ := json.Marshal(spotifyPKCEState{
			Verifier:    verifier,
			RedirectURI: redirectURI,
			ClientID:    clientID,
		})
		q := url.Values{}
		q.Set("client_id", clientID)
		q.Set("response_type", "code")
		q.Set("redirect_uri", redirectURI)
		q.Set("code_challenge_method", "S256")
		q.Set("code_challenge", challenge)
		q.Set("scope", spotifyScopes)
		authURL := p.accountsBase + "/authorize?" + q.Encode()
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				State:  proto.String(string(stRaw)),
				Url: pluginv1.AccountLoginURL_builder{
					Url:          proto.String(authURL),
					Instructions: proto.String("Open Spotify in your browser, approve access, then copy the full redirected address bar URL (or the code parameter) and paste it below."),
				}.Build(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("code"),
					Message:     proto.String("Redirect URL or Authorization Code"),
					Placeholder: proto.String("Paste the redirected URL or code=..."),
				}.Build(),
			}.Build(),
		}.Build(), nil

	case "token":
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				Url: pluginv1.AccountLoginURL_builder{
					Url:          proto.String("https://developer.spotify.com/dashboard"),
					Instructions: proto.String("Configure a Spotify Client ID in plugin settings for OAuth PKCE sign-in, or paste an active Web API access token below."),
				}.Build(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("token"),
					Message:     proto.String("Access Token"),
					Placeholder: proto.String("BQ..."),
					Secret:      proto.Bool(true),
				}.Build(),
			}.Build(),
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported Spotify login method %q", req.GetMethod())
	}
}

func (p *plugin) PollAccountLogin(context.Context, *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	return nil, connect.NewError(connect.CodeInvalidArgument, "polling is not used by this provider")
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	if req.GetProvider() != "spotify" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred spotifyCredential
	if req.GetMethod() == "oauth_pkce" {
		var st spotifyPKCEState
		if err := json.Unmarshal([]byte(req.GetState()), &st); err != nil || st.Verifier == "" || st.ClientID == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing Spotify PKCE state")
		}
		code := extractAuthCode(req.GetValue())
		if code == "" {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Authorization code cannot be empty"),
				}.Build(),
			}.Build(), nil
		}
		form := url.Values{}
		form.Set("grant_type", "authorization_code")
		form.Set("code", code)
		form.Set("redirect_uri", st.RedirectURI)
		form.Set("client_id", st.ClientID)
		form.Set("code_verifier", st.Verifier)
		if sec := strings.TrimSpace(p.config().ClientSecret); sec != "" {
			form.Set("client_secret", sec)
		}
		tok, err := p.exchangeToken(ctx, form)
		if err != nil {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String(err.Error()),
				}.Build(),
			}.Build(), nil
		}
		cred = spotifyCredential{
			AccessToken:  tok.AccessToken,
			RefreshToken: tok.RefreshToken,
			ClientID:     st.ClientID,
		}
		if tok.ExpiresIn > 0 {
			cred.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).Unix()
		}
	} else {
		raw := strings.TrimSpace(req.GetValue())
		if raw == "" {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Access token cannot be empty"),
				}.Build(),
			}.Build(), nil
		}
		if strings.HasPrefix(raw, "{") {
			if err := json.Unmarshal([]byte(raw), &cred); err != nil || strings.TrimSpace(cred.AccessToken) == "" {
				return pluginv1.AnswerAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String("Invalid JSON token payload"),
					}.Build(),
				}.Build(), nil
			}
		} else {
			cred.AccessToken = strings.TrimPrefix(raw, "Bearer ")
		}
	}

	me, status, err := p.fetchMe(ctx, cred.AccessToken)
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Spotify rejected this token"),
				}.Build(),
			}.Build(), nil
		}
		return nil, connect.Errorf(connect.CodeUnavailable, "verify Spotify profile: %v", err).WithCause(err)
	}
	cred.UserID = me.ID
	cred.DisplayName = me.DisplayName
	credRaw, _ := json.Marshal(cred)
	resBuilder := pluginv1.AccountCredentialResult_builder{
		CredentialJson: proto.String(string(credRaw)),
		Profile:        spotifyAccountProfile(me),
		Renewable:      proto.Bool(cred.RefreshToken != ""),
	}
	if cred.ExpiresAt > 0 {
		resBuilder.ExpiresAt = timestamppb.New(time.Unix(cred.ExpiresAt, 0))
	}
	return pluginv1.AnswerAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
			Message: proto.String("Connected to Spotify as " + spotifyAccountProfile(me).GetDisplayName()),
			Result:  resBuilder.Build(),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) VerifyAccount(ctx context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	if req.GetProvider() != "spotify" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred spotifyCredential
	if req.GetCredentialJson() == "" || json.Unmarshal([]byte(req.GetCredentialJson()), &cred) != nil || cred.AccessToken == "" {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED.Enum(),
			Message: proto.String("Not linked"),
		}.Build(), nil
	}
	var refreshedJSON string
	if cred.ExpiresAt > 0 && time.Now().Unix() >= cred.ExpiresAt-60 && cred.RefreshToken != "" {
		if next, err := p.refreshSpotifyCred(ctx, cred); err == nil {
			cred = next
			if b, err := json.Marshal(cred); err == nil {
				refreshedJSON = string(b)
			}
		}
	}
	me, status, err := p.fetchMe(ctx, cred.AccessToken)
	if err != nil && status == http.StatusUnauthorized && cred.RefreshToken != "" {
		if next, rerr := p.refreshSpotifyCred(ctx, cred); rerr == nil {
			cred = next
			me, status, err = p.fetchMe(ctx, cred.AccessToken)
			if err == nil {
				if b, err := json.Marshal(cred); err == nil {
					refreshedJSON = string(b)
				}
			}
		}
	}
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return pluginv1.VerifyAccountResponse_builder{
				Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED.Enum(),
				Message: proto.String("Spotify access token expired or revoked"),
			}.Build(), nil
		}
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_ERROR.Enum(),
			Message: proto.String(err.Error()),
		}.Build(), nil
	}
	b := pluginv1.VerifyAccountResponse_builder{
		Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
		Message: proto.String("Token verified"),
		Profile: spotifyAccountProfile(me),
	}
	if refreshedJSON != "" {
		b.RefreshedCredentialJson = proto.String(refreshedJSON)
	}
	if cred.ExpiresAt > 0 {
		b.ExpiresAt = timestamppb.New(time.Unix(cred.ExpiresAt, 0))
	}
	return b.Build(), nil
}

func (p *plugin) RefreshAccount(ctx context.Context, req *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	if req.GetProvider() != "spotify" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred spotifyCredential
	if err := json.Unmarshal([]byte(req.GetCredentialJson()), &cred); err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid credential json: %v", err).WithCause(err)
	}
	next, err := p.refreshSpotifyCred(ctx, cred)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnauthenticated, "refresh Spotify token: %v", err).WithCause(err)
	}
	var prof *pluginv1.AccountProfile
	if me, _, err := p.fetchMe(ctx, next.AccessToken); err == nil {
		next.UserID = me.ID
		next.DisplayName = me.DisplayName
		prof = spotifyAccountProfile(me)
	}
	raw, _ := json.Marshal(next)
	b := pluginv1.RefreshAccountResponse_builder{
		CredentialJson: proto.String(string(raw)),
		Profile:        prof,
	}
	if next.ExpiresAt > 0 {
		b.ExpiresAt = timestamppb.New(time.Unix(next.ExpiresAt, 0))
	}
	return b.Build(), nil
}

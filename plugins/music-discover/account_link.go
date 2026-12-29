package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

type listenBrainzCredential struct {
	Token    string `json:"token"`
	Username string `json:"username,omitempty"`
}

type lastfmCredential struct {
	SessionKey string `json:"session_key"`
	Username   string `json:"username,omitempty"`
}

type lastfmOAuthState struct {
	Token string `json:"token"`
}

// resolvedUserScrobbleCreds returns per-user linked scrobble credentials from
// ctx when an explicit userID is attached to a server event, falling back to
// plugin-level config only when no userID is present (single-user / legacy).
func (p *plugin) resolvedUserScrobbleCreds(ctx context.Context, userID string) (lbToken, lfmSK string) {
	var lb listenBrainzCredential
	if guest.DecodeAccountCredential(ctx, "listenbrainz", &lb) && lb.Token != "" {
		lbToken = lb.Token
	}
	var lfm lastfmCredential
	if guest.DecodeAccountCredential(ctx, "lastfm", &lfm) && lfm.SessionKey != "" {
		lfmSK = lfm.SessionKey
	}
	if lbToken != "" || lfmSK != "" {
		return lbToken, lfmSK
	}
	if strings.TrimSpace(userID) == "" {
		cfg := p.config()
		return cfg.ListenBrainzToken, cfg.LastfmSessionKey
	}
	return "", ""
}

func (p *plugin) validateListenBrainzToken(ctx context.Context, token string) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.lbBase+"/1/validate-token", nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Authorization", "Token "+token)
	resp, err := p.client().Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var payload struct {
		Valid    bool   `json:"valid"`
		UserName string `json:"user_name"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", false, err
	}
	return payload.UserName, payload.Valid, nil
}

func signLastfm(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(params[k])
	}
	b.WriteString(secret)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func (p *plugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
	lfmKey, lfmSecret := p.lastfmKey()
	var lfmMethods []*pluginv1.AccountLoginMethod
	if lfmKey != "" && lfmSecret != "" {
		lfmMethods = append(lfmMethods, pluginv1.AccountLoginMethod_builder{
			Id:          proto.String("oauth_url"),
			Name:        proto.String("Last.fm Authorize"),
			Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_OAUTH_URL.Enum(),
			Description: proto.String("Approve Mavio on last.fm and return to complete linking"),
		}.Build())
	}
	lfmMethods = append(lfmMethods, pluginv1.AccountLoginMethod_builder{
		Id:          proto.String("token"),
		Name:        proto.String("Session Key"),
		Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_TOKEN.Enum(),
		Description: proto.String("Paste an existing Last.fm session key"),
		Advanced:    proto.Bool(len(lfmMethods) > 0),
	}.Build())

	return pluginv1.ListAccountProvidersResponse_builder{
		Providers: []*pluginv1.AccountProviderInfo{
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("listenbrainz"),
				Name:           proto.String("ListenBrainz"),
				Description:    proto.String("Link your ListenBrainz User Token for personal scrobbling and recommendations."),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(false),
				Methods: []*pluginv1.AccountLoginMethod{
					pluginv1.AccountLoginMethod_builder{
						Id:          proto.String("token"),
						Name:        proto.String("User Token"),
						Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_TOKEN.Enum(),
						Description: proto.String("Paste your ListenBrainz User Token (verified live)"),
					}.Build(),
				},
			}.Build(),
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("lastfm"),
				Name:           proto.String("Last.fm"),
				Description:    proto.String("Link your Last.fm account for personal scrobbling."),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(false),
				Methods:        lfmMethods,
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) StartAccountLogin(ctx context.Context, req *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	switch req.GetProvider() {
	case "listenbrainz":
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				Url: pluginv1.AccountLoginURL_builder{
					Url:          proto.String("https://listenbrainz.org/settings/"),
					Instructions: proto.String("Open your ListenBrainz settings page to copy your User Token, then paste it below."),
				}.Build(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("token"),
					Message:     proto.String("ListenBrainz User Token"),
					Placeholder: proto.String("xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"),
					Secret:      proto.Bool(true),
					Help:        proto.String("Mavio validates the token live and automatically detects your ListenBrainz username."),
				}.Build(),
			}.Build(),
		}.Build(), nil

	case "lastfm":
		switch req.GetMethod() {
		case "oauth_url":
			key, secret := p.lastfmKey()
			if key == "" || secret == "" {
				return pluginv1.StartAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String("Last.fm API key & secret are not configured in plugin settings"),
					}.Build(),
				}.Build(), nil
			}
			params := map[string]string{"method": "auth.getToken", "api_key": key}
			q := url.Values{}
			q.Set("method", "auth.getToken")
			q.Set("api_key", key)
			q.Set("api_sig", signLastfm(params, secret))
			q.Set("format", "json")
			httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.lastfmBase+"?"+q.Encode(), nil)
			if err != nil {
				return nil, err
			}
			resp, err := p.client().Do(httpReq)
			if err != nil {
				return nil, connect.Errorf(connect.CodeUnavailable, "request Last.fm auth token: %v", err).WithCause(err)
			}
			defer resp.Body.Close()
			var payload struct {
				Token string `json:"token"`
			}
			_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&payload)
			if payload.Token == "" {
				return nil, connect.NewError(connect.CodeUnavailable, "Last.fm did not return an authorization token")
			}
			stRaw, _ := json.Marshal(lastfmOAuthState{Token: payload.Token})
			authURL := fmt.Sprintf("https://www.last.fm/api/auth/?api_key=%s&token=%s", url.QueryEscape(key), url.QueryEscape(payload.Token))
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
					State:  proto.String(string(stRaw)),
					Url: pluginv1.AccountLoginURL_builder{
						Url:          proto.String(authURL),
						Instructions: proto.String("Open Last.fm, approve access for Mavio, then submit below to complete linking."),
					}.Build(),
					Prompt: pluginv1.AccountLoginPrompt_builder{
						Id:          proto.String("confirm"),
						Message:     proto.String("After approving on Last.fm, click Continue (optional: type ok)"),
						Placeholder: proto.String("ok"),
					}.Build(),
				}.Build(),
			}.Build(), nil

		case "token":
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
					Url: pluginv1.AccountLoginURL_builder{
						Url:          proto.String("https://www.last.fm/api/account/create"),
						Instructions: proto.String("For one-click browser sign-in, an administrator can add a free Last.fm API Key & Shared Secret in the Music Discovery plugin settings. Or paste an existing Session Key below."),
					}.Build(),
					Prompt: pluginv1.AccountLoginPrompt_builder{
						Id:          proto.String("session_key"),
						Message:     proto.String("Last.fm Session Key"),
						Placeholder: proto.String("32-character session key"),
						Secret:      proto.Bool(true),
					}.Build(),
				}.Build(),
			}.Build(), nil
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported Last.fm method %q", req.GetMethod())
		}

	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
}

func (p *plugin) PollAccountLogin(context.Context, *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	return nil, connect.NewError(connect.CodeInvalidArgument, "polling is not used by this provider")
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	switch req.GetProvider() {
	case "listenbrainz":
		tok := strings.TrimSpace(req.GetValue())
		if tok == "" {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("User token cannot be empty"),
				}.Build(),
			}.Build(), nil
		}
		user, valid, err := p.validateListenBrainzToken(ctx, tok)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "validate ListenBrainz token: %v", err).WithCause(err)
		}
		if !valid {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("ListenBrainz rejected this token — check that you copied the full User Token"),
				}.Build(),
			}.Build(), nil
		}
		credRaw, _ := json.Marshal(listenBrainzCredential{Token: tok, Username: user})
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
				Message: proto.String("Connected to ListenBrainz as " + user),
				Result: pluginv1.AccountCredentialResult_builder{
					CredentialJson: proto.String(string(credRaw)),
					Profile: pluginv1.AccountProfile_builder{
						AccountId:   proto.String(user),
						DisplayName: proto.String(user),
						Tier:        proto.String("Scrobbler"),
						Subtitle:    proto.String("listenbrainz.org/user/" + user),
					}.Build(),
				}.Build(),
			}.Build(),
		}.Build(), nil

	case "lastfm":
		if req.GetMethod() == "oauth_url" {
			var st lastfmOAuthState
			if err := json.Unmarshal([]byte(req.GetState()), &st); err != nil || st.Token == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, "missing Last.fm OAuth token state")
			}
			key, secret := p.lastfmKey()
			params := map[string]string{"method": "auth.getSession", "api_key": key, "token": st.Token}
			q := url.Values{}
			q.Set("method", "auth.getSession")
			q.Set("api_key", key)
			q.Set("token", st.Token)
			q.Set("api_sig", signLastfm(params, secret))
			q.Set("format", "json")
			httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.lastfmBase+"?"+q.Encode(), nil)
			if err != nil {
				return nil, err
			}
			resp, err := p.client().Do(httpReq)
			if err != nil {
				return nil, connect.Errorf(connect.CodeUnavailable, "finish Last.fm auth: %v", err).WithCause(err)
			}
			defer resp.Body.Close()
			var payload struct {
				Session *struct {
					Name string `json:"name"`
					Key  string `json:"key"`
				} `json:"session"`
				Message string `json:"message"`
			}
			_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&payload)
			if payload.Session == nil || payload.Session.Key == "" {
				msg := payload.Message
				if msg == "" {
					msg = "Last.fm authorization not completed yet"
				}
				return pluginv1.AnswerAccountLoginResponse_builder{
					Step: pluginv1.AccountLoginStep_builder{
						Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
						Error:  proto.String(msg),
					}.Build(),
				}.Build(), nil
			}
			credRaw, _ := json.Marshal(lastfmCredential{SessionKey: payload.Session.Key, Username: payload.Session.Name})
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
					Message: proto.String("Connected to Last.fm as " + payload.Session.Name),
					Result: pluginv1.AccountCredentialResult_builder{
						CredentialJson: proto.String(string(credRaw)),
						Profile: pluginv1.AccountProfile_builder{
							AccountId:   proto.String(payload.Session.Name),
							DisplayName: proto.String(payload.Session.Name),
							Tier:        proto.String("Scrobbler"),
							Subtitle:    proto.String("last.fm/user/" + payload.Session.Name),
						}.Build(),
					}.Build(),
				}.Build(),
			}.Build(), nil
		}
		sk := strings.TrimSpace(req.GetValue())
		if sk == "" {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Session key cannot be empty"),
				}.Build(),
			}.Build(), nil
		}
		credRaw, _ := json.Marshal(lastfmCredential{SessionKey: sk})
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
				Message: proto.String("Saved Last.fm session key"),
				Result: pluginv1.AccountCredentialResult_builder{
					CredentialJson: proto.String(string(credRaw)),
					Profile: pluginv1.AccountProfile_builder{
						DisplayName: proto.String("Last.fm User"),
						Tier:        proto.String("Scrobbler"),
					}.Build(),
				}.Build(),
			}.Build(),
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
}

func (p *plugin) VerifyAccount(ctx context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	switch req.GetProvider() {
	case "listenbrainz":
		var cred listenBrainzCredential
		if req.GetCredentialJson() == "" || json.Unmarshal([]byte(req.GetCredentialJson()), &cred) != nil || cred.Token == "" {
			return pluginv1.VerifyAccountResponse_builder{
				Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED.Enum(),
				Message: proto.String("Not linked"),
			}.Build(), nil
		}
		user, valid, err := p.validateListenBrainzToken(ctx, cred.Token)
		if err != nil {
			return pluginv1.VerifyAccountResponse_builder{
				Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_ERROR.Enum(),
				Message: proto.String(err.Error()),
			}.Build(), nil
		}
		if !valid {
			return pluginv1.VerifyAccountResponse_builder{
				Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED.Enum(),
				Message: proto.String("ListenBrainz token is invalid or revoked"),
			}.Build(), nil
		}
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
			Message: proto.String("Token verified"),
			Profile: pluginv1.AccountProfile_builder{
				AccountId:   proto.String(user),
				DisplayName: proto.String(user),
				Tier:        proto.String("Scrobbler"),
				Subtitle:    proto.String("listenbrainz.org/user/" + user),
			}.Build(),
		}.Build(), nil

	case "lastfm":
		var cred lastfmCredential
		if req.GetCredentialJson() == "" || json.Unmarshal([]byte(req.GetCredentialJson()), &cred) != nil || cred.SessionKey == "" {
			return pluginv1.VerifyAccountResponse_builder{
				Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED.Enum(),
				Message: proto.String("Not linked"),
			}.Build(), nil
		}
		name := cred.Username
		if name == "" {
			name = "Last.fm User"
		}
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
			Message: proto.String("Session key active"),
			Profile: pluginv1.AccountProfile_builder{
				AccountId:   proto.String(name),
				DisplayName: proto.String(name),
				Tier:        proto.String("Scrobbler"),
			}.Build(),
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
}

func (p *plugin) RefreshAccount(context.Context, *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "tokens do not require refresh")
}

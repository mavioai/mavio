// Command music-lastfm is the Last.fm WASM plugin providing charting artists
// discovery, OAuth / session-key account linking, and per-user scrobbling.
package main

import (
	"context"
	"crypto/md5"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

//go:embed manifest.json
var manifestJSON []byte

var shipped = func() *pluginv1.Manifest {
	m := &pluginv1.Manifest{}
	if err := protojson.Unmarshal(manifestJSON, m); err != nil {
		panic(fmt.Sprintf("manifest.json: %v", err))
	}
	return m
}()

// Build-time injectable release app API keys (optional; users may override in config).
var (
	defaultLastfmAPIKey    = ""
	defaultLastfmAPISecret = ""
)

func init() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterEventConsumerServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAccountLinkServiceHandler(guest.Server(), p)
}

type config struct {
	LastfmAPIKey     string `json:"lastfm_api_key"`
	LastfmAPISecret  string `json:"lastfm_api_secret"`
	LastfmSessionKey string `json:"lastfm_session_key"`
}

type lastfmCredential struct {
	SessionKey string `json:"session_key"`
	Username   string `json:"username,omitempty"`
}

type lastfmOAuthState struct {
	Token string `json:"token"`
}

type plugin struct {
	mu            sync.RWMutex
	cfg           config
	httpClient    *http.Client
	lastfmBase    string
	scrobbleMu    sync.Mutex
	scrobbledKeys map[string]struct{}
}

func newPlugin() *plugin {
	return &plugin{
		lastfmBase:    "https://ws.audioscrobbler.com/2.0/",
		scrobbledKeys: map[string]struct{}{},
	}
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var cfg config
	if req.GetConfigJson() != "" {
		if err := json.Unmarshal([]byte(req.GetConfigJson()), &cfg); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "configuration: %v", err).WithCause(err)
		}
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

func (p *plugin) client() *http.Client {
	if p.httpClient != nil {
		return p.httpClient
	}
	return guest.HTTPClient()
}

func (p *plugin) config() config {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.cfg
}

func (p *plugin) lastfmKey() (string, string) {
	cfg := p.config()
	k := strings.TrimSpace(cfg.LastfmAPIKey)
	if k == "" {
		k = defaultLastfmAPIKey
	}
	s := strings.TrimSpace(cfg.LastfmAPISecret)
	if s == "" {
		s = defaultLastfmAPISecret
	}
	return k, s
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

// ============================================================================
// DiscoveryProviderService
// ============================================================================

func (p *plugin) ListCatalogs(_ context.Context, _ *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{
		Catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{
				Id:         proto.String("lastfm_top_artists"),
				Name:       proto.String("Charting Artists (Last.fm)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_TOP_RATED.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ARTIST},
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	if req.GetCatalog() != "lastfm_top_artists" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown catalog %q", req.GetCatalog())
	}
	return p.chartArtists(ctx)
}

func (p *plugin) chartArtists(ctx context.Context) (*pluginv1.DiscoverResponse, error) {
	key, _ := p.lastfmKey()
	if key == "" {
		return &pluginv1.DiscoverResponse{}, nil
	}
	fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	params := url.Values{}
	params.Set("method", "chart.gettopartists")
	params.Set("api_key", key)
	params.Set("format", "json")
	params.Set("limit", "25")
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, p.lastfmBase+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("lastfm chart: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &pluginv1.DiscoverResponse{}, nil
	}
	var payload struct {
		Artists struct {
			Artist []struct {
				Name      string `json:"name"`
				MBID      string `json:"mbid"`
				Listeners string `json:"listeners"`
			} `json:"artist"`
		} `json:"artists"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(payload.Artists.Artist))
	for _, a := range payload.Artists.Artist {
		ids := map[string]string{}
		if a.MBID != "" {
			ids["musicbrainz_artist"] = a.MBID
		} else {
			ids["lastfm_artist"] = a.Name
		}
		pop, _ := strconv.ParseFloat(a.Listeners, 64)
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_MUSIC_ARTIST.Enum(),
			Name:        proto.String(a.Name),
			ExternalIds: ids,
			Popularity:  proto.Float64(pop),
		}.Build())
	}
	return pluginv1.DiscoverResponse_builder{
		Titles:       titles,
		Page:         proto.Int32(1),
		TotalPages:   proto.Int32(1),
		TotalResults: proto.Int32(int32(len(titles))),
	}.Build(), nil
}

func (p *plugin) ListFilterValues(context.Context, *pluginv1.ListFilterValuesRequest) (*pluginv1.ListFilterValuesResponse, error) {
	return &pluginv1.ListFilterValuesResponse{}, nil
}

func (p *plugin) SearchTitles(context.Context, *pluginv1.SearchTitlesRequest) (*pluginv1.SearchTitlesResponse, error) {
	return &pluginv1.SearchTitlesResponse{}, nil
}

func (p *plugin) GetPerson(context.Context, *pluginv1.GetPersonRequest) (*pluginv1.GetPersonResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "people not supported")
}

func (p *plugin) GetCollection(context.Context, *pluginv1.GetCollectionRequest) (*pluginv1.GetCollectionResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "collections not supported")
}

// ============================================================================
// EventConsumerService (Scrobbling)
// ============================================================================

var errTransientScrobble = errors.New("transient scrobble error")

func isTransientLastfmCode(code int) bool {
	// Last.fm official transient error codes:
	// 8 = Operation failed, 11 = Service Offline, 16 = Temporarily unavailable, 29 = Rate limit exceeded.
	return code == 8 || code == 11 || code == 16 || code == 29
}

func (p *plugin) wasScrobbled(key string) bool {
	if key == "" {
		return false
	}
	p.scrobbleMu.Lock()
	defer p.scrobbleMu.Unlock()
	_, ok := p.scrobbledKeys[key]
	return ok
}

func (p *plugin) markScrobbledKey(key string) {
	if key == "" {
		return
	}
	p.scrobbleMu.Lock()
	defer p.scrobbleMu.Unlock()
	if p.scrobbledKeys == nil {
		p.scrobbledKeys = map[string]struct{}{}
	}
	if len(p.scrobbledKeys) >= 4096 {
		clear(p.scrobbledKeys)
	}
	p.scrobbledKeys[key] = struct{}{}
}

func (p *plugin) resolvedUserSessionKey(ctx context.Context, userID string) string {
	var lfm lastfmCredential
	if guest.DecodeAccountCredential(ctx, "lastfm", &lfm) && lfm.SessionKey != "" {
		return lfm.SessionKey
	}
	if strings.TrimSpace(userID) == "" {
		return p.config().LastfmSessionKey
	}
	return ""
}

func (p *plugin) Consume(ctx context.Context, req *pluginv1.ConsumeRequest) (*pluginv1.ConsumeResponse, error) {
	lfmKey, lfmSecret := p.lastfmKey()
	var firstTransient error
	var trackEvents int
	var handledAny bool
	for _, ev := range req.GetEvents() {
		if ev.GetType() != "playback.completed" {
			continue
		}
		attrs := ev.GetAttributes()
		if attrs["kind"] != "track" || attrs["title"] == "" || attrs["artist"] == "" {
			continue
		}
		trackEvents++
		sk := p.resolvedUserSessionKey(ctx, ev.GetUserId())
		if lfmKey == "" || lfmSecret == "" || sk == "" {
			continue
		}
		ts := time.Now().Unix()
		if ev.GetTime() != nil && ev.GetTime().IsValid() {
			if t := ev.GetTime().AsTime().Unix(); t > 0 {
				ts = t
			}
		}
		evKey := attrs["play_event_id"]
		if evKey == "" {
			evKey = ev.GetId()
		}
		lfmK := evKey + ":lfm"
		if p.wasScrobbled(lfmK) {
			handledAny = true
			continue
		}
		if err := p.scrobbleLastfm(ctx, lfmKey, lfmSecret, sk, attrs["artist"], attrs["title"], attrs["album"], ts); err != nil {
			if errors.Is(err, errTransientScrobble) {
				if firstTransient == nil {
					firstTransient = err
				}
			} else {
				p.markScrobbledKey(lfmK)
				handledAny = true
			}
		} else {
			p.markScrobbledKey(lfmK)
			handledAny = true
		}
	}
	if firstTransient != nil {
		return nil, connect.NewError(connect.CodeUnavailable, firstTransient.Error())
	}
	if trackEvents > 0 && !handledAny {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "no Last.fm credentials linked for user")
	}
	return &pluginv1.ConsumeResponse{}, nil
}

func (p *plugin) scrobbleLastfm(ctx context.Context, apiKey, secret, sk, artist, track, album string, ts int64) error {
	params := map[string]string{
		"method":    "track.scrobble",
		"api_key":   apiKey,
		"sk":        sk,
		"artist":    artist,
		"track":     track,
		"timestamp": strconv.FormatInt(ts, 10),
	}
	if album != "" {
		params["album"] = album
	}
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	form.Set("api_sig", signLastfm(params, secret))
	form.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.lastfmBase, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.client().Do(req)
	if err != nil {
		return fmt.Errorf("%w: lastfm request: %w", errTransientScrobble, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return fmt.Errorf("%w: lastfm scrobble HTTP %d: %s", errTransientScrobble, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("lastfm scrobble HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var errResp struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &errResp) == nil && errResp.Error != 0 {
		if isTransientLastfmCode(errResp.Error) {
			return fmt.Errorf("%w: lastfm scrobble error %d: %s", errTransientScrobble, errResp.Error, errResp.Message)
		}
		return fmt.Errorf("lastfm scrobble error %d: %s", errResp.Error, errResp.Message)
	}
	return nil
}

// ============================================================================
// AccountLinkService
// ============================================================================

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
	if req.GetProvider() != "lastfm" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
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
					Instructions: proto.String("For one-click browser sign-in, an administrator can add a free Last.fm API Key & Shared Secret in the Last.fm plugin settings. Or paste an existing Session Key below."),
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
}

func (p *plugin) PollAccountLogin(context.Context, *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	return nil, connect.NewError(connect.CodeInvalidArgument, "polling is not used by this provider")
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	if req.GetProvider() != "lastfm" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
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
}

func (p *plugin) VerifyAccount(_ context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	if req.GetProvider() != "lastfm" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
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
}

func (p *plugin) RefreshAccount(context.Context, *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "Last.fm session keys do not require refresh")
}

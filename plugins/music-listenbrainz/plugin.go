// Command music-listenbrainz is the ListenBrainz WASM plugin providing fresh
// releases discovery, import lists, live-validated user token linking, and
// per-user playback.completed scrobbling.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

func init() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterListProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterEventConsumerServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAccountLinkServiceHandler(guest.Server(), p)
}

type config struct {
	ListenBrainzToken string `json:"listenbrainz_token"`
	ListenBrainzUser  string `json:"listenbrainz_user"`
}

type listenBrainzCredential struct {
	Token    string `json:"token"`
	Username string `json:"username,omitempty"`
}

const catalogCacheTTL = 10 * time.Minute

type cachedCatalog struct {
	resp *pluginv1.DiscoverResponse
	at   time.Time
}

type plugin struct {
	mu            sync.RWMutex
	cfg           config
	httpClient    *http.Client
	lbBase        string
	scrobbleMu    sync.Mutex
	scrobbledKeys map[string]struct{}
	catalogMu     sync.Mutex
	catalogCache  map[string]cachedCatalog
}

func newPlugin() *plugin {
	return &plugin{
		lbBase:        "https://api.listenbrainz.org",
		scrobbledKeys: map[string]struct{}{},
		catalogCache:  map[string]cachedCatalog{},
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

func parseYear(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, err := strconv.Atoi(date[:4])
	if err != nil || y < 1800 || y > 2200 {
		return 0
	}
	return y
}

// ============================================================================
// DiscoveryProviderService & ListProviderService
// ============================================================================

func (p *plugin) ListCatalogs(_ context.Context, _ *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{
		Catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{
				Id:         proto.String("lb_top_tracks"),
				Name:       proto.String("Top Tracks (ListenBrainz)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_TRENDING.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
			}.Build(),
			pluginv1.Catalog_builder{
				Id:         proto.String("lb_fresh_releases"),
				Name:       proto.String("Fresh Releases (ListenBrainz)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_UPCOMING.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM},
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) getCachedCatalog(key string) (*pluginv1.DiscoverResponse, bool) {
	p.catalogMu.Lock()
	defer p.catalogMu.Unlock()
	if p.catalogCache == nil {
		return nil, false
	}
	e, ok := p.catalogCache[key]
	if !ok || time.Since(e.at) >= catalogCacheTTL {
		return nil, false
	}
	return e.resp, true
}

func (p *plugin) putCachedCatalog(key string, resp *pluginv1.DiscoverResponse) {
	if resp == nil || len(resp.GetTitles()) == 0 {
		return
	}
	p.catalogMu.Lock()
	defer p.catalogMu.Unlock()
	if p.catalogCache == nil {
		p.catalogCache = map[string]cachedCatalog{}
	}
	p.catalogCache[key] = cachedCatalog{resp: resp, at: time.Now()}
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	cat := req.GetCatalog()
	cacheKey := p.lbBase + "\x00" + cat
	if cached, ok := p.getCachedCatalog(cacheKey); ok {
		return cached, nil
	}
	var (
		resp *pluginv1.DiscoverResponse
		err  error
	)
	switch cat {
	case "lb_top_tracks":
		resp, err = p.topTracks(ctx)
	case "lb_fresh_releases":
		resp, err = p.freshReleases(ctx)
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown catalog %q", cat)
	}
	if err == nil {
		p.putCachedCatalog(cacheKey, resp)
	}
	return resp, err
}

func (p *plugin) topTracks(ctx context.Context) (*pluginv1.DiscoverResponse, error) {
	fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	u := p.lbBase + "/1/stats/sitewide/recordings?range=week&count=60"
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("listenbrainz top tracks: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &pluginv1.DiscoverResponse{}, nil
	}
	var payload struct {
		Payload struct {
			Recordings []struct {
				TrackName      string `json:"track_name"`
				ArtistName     string `json:"artist_name"`
				ReleaseName    string `json:"release_name"`
				RecordingMBID  string `json:"recording_mbid"`
				ReleaseMBID    string `json:"release_mbid"`
				CAAReleaseMBID string `json:"caa_release_mbid"`
				ListenCount    int    `json:"listen_count"`
			} `json:"recordings"`
		} `json:"payload"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	seenMBID := make(map[string]struct{}, 40)
	seenName := make(map[string]struct{}, 40)
	titles := make([]*pluginv1.DiscoveredTitle, 0, 30)
	for _, r := range payload.Payload.Recordings {
		track := strings.TrimSpace(r.TrackName)
		if track == "" {
			continue
		}
		artist := strings.TrimSpace(r.ArtistName)
		if r.RecordingMBID != "" {
			if _, dup := seenMBID[r.RecordingMBID]; dup {
				continue
			}
			seenMBID[r.RecordingMBID] = struct{}{}
		}
		normKey := strings.ToLower(artist) + "\x00" + strings.ToLower(track)
		if _, dup := seenName[normKey]; dup {
			continue
		}
		seenName[normKey] = struct{}{}

		ids := map[string]string{}
		if r.RecordingMBID != "" {
			ids["musicbrainz_track"] = r.RecordingMBID
		} else {
			sum := sha256.Sum256([]byte(normKey))
			ids["listenbrainz"] = "rec-" + hex.EncodeToString(sum[:8])
		}
		poster := ""
		if r.CAAReleaseMBID != "" {
			poster = "https://coverartarchive.org/release/" + r.CAAReleaseMBID + "/front-500"
		}
		name := track
		if artist != "" {
			name = artist + " - " + track
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: ids,
			PosterUrl:   proto.String(poster),
			Popularity:  proto.Float64(float64(r.ListenCount)),
		}.Build())
		if len(titles) >= 30 {
			break
		}
	}
	return pluginv1.DiscoverResponse_builder{
		Titles:       titles,
		Page:         proto.Int32(1),
		TotalPages:   proto.Int32(1),
		TotalResults: proto.Int32(int32(len(titles))),
	}.Build(), nil
}

func isMusicRelease(primary string, secondary []string) bool {
	switch strings.ToLower(strings.TrimSpace(primary)) {
	case "album", "ep", "single":
	default:
		return false
	}
	for _, s := range secondary {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "audiobook", "audio drama", "spokenword", "interview", "dj-mix":
			return false
		}
	}
	return true
}

func (p *plugin) freshReleases(ctx context.Context) (*pluginv1.DiscoverResponse, error) {
	fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	u := p.lbBase + "/1/explore/fresh-releases/?days=3&sort=release_date&future=false"
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("listenbrainz fresh releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &pluginv1.DiscoverResponse{}, nil
	}
	type lbRelease struct {
		ReleaseMBID      string   `json:"release_mbid"`
		ReleaseGroupMBID string   `json:"release_group_mbid"`
		ReleaseName      string   `json:"release_name"`
		ArtistCreditName string   `json:"artist_credit_name"`
		ReleaseDate      string   `json:"release_date"`
		CAAReleaseMBID   string   `json:"caa_release_mbid"`
		PrimaryType      string   `json:"release_group_primary_type"`
		SecondaryType    string   `json:"release_group_secondary_type"`
		SecondaryTypes   []string `json:"release_group_secondary_type_list"`
		ReleaseTags      []string `json:"release_tags"`
		ListenCount      int      `json:"listen_count"`
		TotalListenCount int      `json:"total_listen_count"`
	}
	var payload struct {
		Payload struct {
			Releases []lbRelease `json:"releases"`
		} `json:"payload"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 12<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	listensOf := func(r lbRelease) int {
		if r.ListenCount > 0 {
			return r.ListenCount
		}
		return r.TotalListenCount
	}
	secondaryOf := func(r lbRelease) []string {
		if r.SecondaryType == "" {
			return r.SecondaryTypes
		}
		if len(r.SecondaryTypes) == 0 {
			return []string{r.SecondaryType}
		}
		out := make([]string, 0, len(r.SecondaryTypes)+1)
		out = append(out, r.SecondaryType)
		out = append(out, r.SecondaryTypes...)
		return out
	}
	releases := make([]lbRelease, 0, len(payload.Payload.Releases))
	for _, r := range payload.Payload.Releases {
		if strings.TrimSpace(r.ReleaseName) == "" {
			continue
		}
		sec := secondaryOf(r)
		if r.PrimaryType != "" && !isMusicRelease(r.PrimaryType, sec) {
			continue
		}
		if r.PrimaryType == "" && len(sec) > 0 && !isMusicRelease("Album", sec) {
			continue
		}
		releases = append(releases, r)
	}
	slices.SortStableFunc(releases, func(a, b lbRelease) int {
		la, lb := listensOf(a), listensOf(b)
		if la != lb {
			return lb - la
		}
		ha, hb := a.CAAReleaseMBID != "", b.CAAReleaseMBID != ""
		if ha != hb {
			if hb {
				return 1
			}
			return -1
		}
		ta, tb := len(a.ReleaseTags) > 0, len(b.ReleaseTags) > 0
		if ta != tb {
			if tb {
				return 1
			}
			return -1
		}
		return strings.Compare(b.ReleaseDate, a.ReleaseDate)
	})
	limit := min(len(releases), 40)
	titles := make([]*pluginv1.DiscoveredTitle, 0, limit)
	for _, r := range releases[:limit] {
		ids := map[string]string{}
		if r.ReleaseMBID != "" {
			ids["musicbrainz_album"] = r.ReleaseMBID
		}
		if r.ReleaseGroupMBID != "" {
			ids["musicbrainz_release_group"] = r.ReleaseGroupMBID
		}
		poster := ""
		if r.CAAReleaseMBID != "" {
			poster = "https://coverartarchive.org/release/" + r.CAAReleaseMBID + "/front-500"
		}
		name := r.ReleaseName
		if r.ArtistCreditName != "" {
			name = r.ArtistCreditName + " - " + r.ReleaseName
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:    pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM.Enum(),
			Name:         proto.String(name),
			PremiereDate: proto.String(r.ReleaseDate),
			Year:         proto.Int32(int32(parseYear(r.ReleaseDate))),
			ExternalIds:  ids,
			PosterUrl:    proto.String(poster),
			Popularity:   proto.Float64(float64(listensOf(r))),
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

func (p *plugin) ListSources(context.Context, *pluginv1.ListSourcesRequest) (*pluginv1.ListSourcesResponse, error) {
	return pluginv1.ListSourcesResponse_builder{
		Sources: []*pluginv1.ListSource{
			pluginv1.ListSource_builder{
				Id:          proto.String("lb_fresh_releases"),
				Name:        proto.String("ListenBrainz Fresh Releases"),
				Description: proto.String("Recent notable album releases from ListenBrainz"),
				Kinds:       []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM},
				Subject:     pluginv1.ListSubject_LIST_SUBJECT_NONE.Enum(),
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) FetchList(ctx context.Context, req *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	if req.GetSource() != "lb_fresh_releases" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown list source %q", req.GetSource())
	}
	disc, err := p.freshReleases(ctx)
	if err != nil {
		return nil, err
	}
	entries := make([]*pluginv1.ListEntry, 0, len(disc.GetTitles()))
	for _, t := range disc.GetTitles() {
		entries = append(entries, pluginv1.ListEntry_builder{
			Kind:        t.GetMediaKind().Enum(),
			Name:        proto.String(t.GetName()),
			Year:        proto.Int32(t.GetYear()),
			ReleaseDate: proto.String(t.GetPremiereDate()),
			ExternalIds: t.GetExternalIds(),
			ImageUrl:    proto.String(t.GetPosterUrl()),
		}.Build())
	}
	return pluginv1.FetchListResponse_builder{Entries: entries}.Build(), nil
}

// ============================================================================
// EventConsumerService (Scrobbling)
// ============================================================================

var errTransientScrobble = errors.New("transient scrobble error")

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

func (p *plugin) resolvedUserToken(ctx context.Context, userID string) string {
	var lb listenBrainzCredential
	if guest.DecodeAccountCredential(ctx, "listenbrainz", &lb) && lb.Token != "" {
		return lb.Token
	}
	if strings.TrimSpace(userID) == "" {
		return p.config().ListenBrainzToken
	}
	return ""
}

func (p *plugin) Consume(ctx context.Context, req *pluginv1.ConsumeRequest) (*pluginv1.ConsumeResponse, error) {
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
		lbToken := p.resolvedUserToken(ctx, ev.GetUserId())
		if lbToken == "" {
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
		lbKey := evKey + ":lb"
		if p.wasScrobbled(lbKey) {
			handledAny = true
			continue
		}
		if err := p.scrobbleListenBrainz(ctx, lbToken, attrs["artist"], attrs["title"], attrs["album"], ts); err != nil {
			if errors.Is(err, errTransientScrobble) {
				if firstTransient == nil {
					firstTransient = err
				}
			} else {
				p.markScrobbledKey(lbKey)
				handledAny = true
			}
		} else {
			p.markScrobbledKey(lbKey)
			handledAny = true
		}
	}
	if firstTransient != nil {
		return nil, connect.NewError(connect.CodeUnavailable, firstTransient.Error())
	}
	if trackEvents > 0 && !handledAny {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "no ListenBrainz credentials linked for user")
	}
	return &pluginv1.ConsumeResponse{}, nil
}

func (p *plugin) scrobbleListenBrainz(ctx context.Context, token, artist, track, album string, ts int64) error {
	body, _ := json.Marshal(map[string]any{
		"listen_type": "single",
		"payload": []map[string]any{{
			"listened_at": ts,
			"track_metadata": map[string]any{
				"artist_name":  artist,
				"track_name":   track,
				"release_name": album,
			},
		}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.lbBase+"/1/submit-listens", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client().Do(req)
	if err != nil {
		return fmt.Errorf("%w: listenbrainz request: %w", errTransientScrobble, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%w: listenbrainz submit-listens HTTP %d: %s", errTransientScrobble, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("listenbrainz submit-listens HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

// ============================================================================
// AccountLinkService
// ============================================================================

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

func (p *plugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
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
		},
	}.Build(), nil
}

func (p *plugin) StartAccountLogin(_ context.Context, req *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	if req.GetProvider() != "listenbrainz" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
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
}

func (p *plugin) PollAccountLogin(context.Context, *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	return nil, connect.NewError(connect.CodeInvalidArgument, "polling is not used by this provider")
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	if req.GetProvider() != "listenbrainz" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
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
}

func (p *plugin) VerifyAccount(ctx context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	if req.GetProvider() != "listenbrainz" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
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
}

func (p *plugin) RefreshAccount(context.Context, *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "tokens do not require refresh")
}

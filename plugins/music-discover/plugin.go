// Command music-discover is the WASM music discovery, charts, lists, and
// scrobbling plugin combining ListenBrainz, Apple Music RSS / iTunes, and Last.fm.
package main

import (
	"bytes"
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
	pluginv1connect.RegisterListProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterEventConsumerServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAccountLinkServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMusicPlatformServiceHandler(guest.Server(), p)
}

type config struct {
	Region            string `json:"region"`
	ListenBrainzToken string `json:"listenbrainz_token"`
	ListenBrainzUser  string `json:"listenbrainz_user"`
	LastfmAPIKey      string `json:"lastfm_api_key"`
	LastfmAPISecret   string `json:"lastfm_api_secret"`
	LastfmSessionKey  string `json:"lastfm_session_key"`
}

type plugin struct {
	mu            sync.RWMutex
	cfg           config
	httpClient    *http.Client
	appleBase     string
	lbBase        string
	lastfmBase    string
	itunesBase    string
	scrobbleMu    sync.Mutex
	scrobbledKeys map[string]struct{}
}

func newPlugin() *plugin {
	return &plugin{
		cfg:           config{Region: "us"},
		appleBase:     "https://rss.marketingtools.apple.com",
		lbBase:        "https://api.listenbrainz.org",
		lastfmBase:    "https://ws.audioscrobbler.com/2.0/",
		itunesBase:    "https://itunes.apple.com",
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
	if strings.TrimSpace(cfg.Region) == "" {
		cfg.Region = "us"
	}
	cfg.Region = strings.ToLower(strings.TrimSpace(cfg.Region))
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
	k := cfg.LastfmAPIKey
	if k == "" {
		k = defaultLastfmAPIKey
	}
	s := cfg.LastfmAPISecret
	if s == "" {
		s = defaultLastfmAPISecret
	}
	return k, s
}

func (p *plugin) ListCatalogs(_ context.Context, _ *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	catalogs := []*pluginv1.Catalog{
		pluginv1.Catalog_builder{
			Id:         proto.String("apple_top_albums"),
			Name:       proto.String("Top Albums (Apple Music)"),
			Kind:       pluginv1.CatalogKind_CATALOG_KIND_POPULAR.Enum(),
			MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM},
		}.Build(),
		pluginv1.Catalog_builder{
			Id:         proto.String("apple_top_songs"),
			Name:       proto.String("Top Songs (Apple Music)"),
			Kind:       pluginv1.CatalogKind_CATALOG_KIND_TRENDING.Enum(),
			MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
		}.Build(),
		pluginv1.Catalog_builder{
			Id:         proto.String("lb_fresh_releases"),
			Name:       proto.String("Fresh Releases (ListenBrainz)"),
			Kind:       pluginv1.CatalogKind_CATALOG_KIND_UPCOMING.Enum(),
			MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM},
		}.Build(),
		pluginv1.Catalog_builder{
			Id:         proto.String("lastfm_top_artists"),
			Name:       proto.String("Charting Artists (Last.fm)"),
			Kind:       pluginv1.CatalogKind_CATALOG_KIND_TOP_RATED.Enum(),
			MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ARTIST},
		}.Build(),
	}
	return pluginv1.ListCatalogsResponse_builder{Catalogs: catalogs}.Build(), nil
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	region := strings.ToLower(strings.TrimSpace(req.GetRegion()))
	if region == "" {
		region = p.config().Region
	}
	switch req.GetCatalog() {
	case "apple_top_albums":
		return p.appleFeed(ctx, region, "most-played", "albums", pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM)
	case "apple_top_songs":
		return p.appleFeed(ctx, region, "most-played", "songs", pluginv1.MediaKind_MEDIA_KIND_TRACK)
	case "lb_fresh_releases":
		return p.listenBrainzFreshReleases(ctx)
	case "lastfm_top_artists":
		return p.lastfmChartArtists(ctx)
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown catalog %q", req.GetCatalog())
	}
}

func (p *plugin) appleFeed(ctx context.Context, region, feedType, kind string, mk pluginv1.MediaKind) (*pluginv1.DiscoverResponse, error) {
	u := fmt.Sprintf("%s/api/v2/%s/music/%s/25/%s.json", p.appleBase, url.PathEscape(region), feedType, kind)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("apple rss: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &pluginv1.DiscoverResponse{}, nil
	}
	var payload struct {
		Feed struct {
			Results []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				ArtistName  string `json:"artistName"`
				ReleaseDate string `json:"releaseDate"`
				ArtworkURL  string `json:"artworkUrl100"`
				Genres      []struct {
					Name string `json:"name"`
				} `json:"genres"`
			} `json:"results"`
		} `json:"feed"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(payload.Feed.Results))
	for i, r := range payload.Feed.Results {
		var genres []string
		for _, g := range r.Genres {
			if g.Name != "" && !strings.EqualFold(g.Name, "Music") {
				genres = append(genres, g.Name)
			}
		}
		year := parseYear(r.ReleaseDate)
		poster := strings.ReplaceAll(r.ArtworkURL, "100x100bb", "600x600bb")
		title := r.Name
		if r.ArtistName != "" {
			title = r.ArtistName + " - " + r.Name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:    mk.Enum(),
			Name:         proto.String(title),
			PremiereDate: proto.String(r.ReleaseDate),
			Year:         proto.Int32(int32(year)),
			ExternalIds:  map[string]string{"apple_music": r.ID},
			Genres:       genres,
			PosterUrl:    proto.String(poster),
			Popularity:   proto.Float64(float64(100 - i)),
		}.Build())
	}
	return pluginv1.DiscoverResponse_builder{
		Titles:       titles,
		Page:         proto.Int32(1),
		TotalPages:   proto.Int32(1),
		TotalResults: proto.Int32(int32(len(titles))),
	}.Build(), nil
}

func (p *plugin) listenBrainzFreshReleases(ctx context.Context) (*pluginv1.DiscoverResponse, error) {
	u := p.lbBase + "/1/explore/fresh-releases/?days=14&sort=total_listen_count&future=false"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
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
	var payload struct {
		Payload struct {
			Releases []struct {
				ReleaseMBID      string `json:"release_mbid"`
				ReleaseGroupMBID string `json:"release_group_mbid"`
				ReleaseName      string `json:"release_name"`
				ArtistCreditName string `json:"artist_credit_name"`
				ReleaseDate      string `json:"release_date"`
				CAAID            int64  `json:"caa_id"`
				CAAReleaseMBID   string `json:"caa_release_mbid"`
				ListenCount      int    `json:"total_listen_count"`
			} `json:"releases"`
		} `json:"payload"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	limit := min(len(payload.Payload.Releases), 40)
	titles := make([]*pluginv1.DiscoveredTitle, 0, limit)
	for _, r := range payload.Payload.Releases[:limit] {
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
			Popularity:   proto.Float64(float64(r.ListenCount)),
		}.Build())
	}
	return pluginv1.DiscoverResponse_builder{
		Titles:       titles,
		Page:         proto.Int32(1),
		TotalPages:   proto.Int32(1),
		TotalResults: proto.Int32(int32(len(titles))),
	}.Build(), nil
}

func (p *plugin) lastfmChartArtists(ctx context.Context) (*pluginv1.DiscoverResponse, error) {
	key, _ := p.lastfmKey()
	if key == "" {
		return &pluginv1.DiscoverResponse{}, nil
	}
	params := url.Values{}
	params.Set("method", "chart.gettopartists")
	params.Set("api_key", key)
	params.Set("format", "json")
	params.Set("limit", "25")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.lastfmBase+"?"+params.Encode(), nil)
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

func (p *plugin) SearchTitles(ctx context.Context, req *pluginv1.SearchTitlesRequest) (*pluginv1.SearchTitlesResponse, error) {
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	params := url.Values{}
	params.Set("term", q)
	params.Set("media", "music")
	params.Set("entity", "album")
	params.Set("limit", "20")
	params.Set("country", p.config().Region)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.itunesBase+"/search?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client().Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("itunes search: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	var payload struct {
		Results []struct {
			CollectionID   int64  `json:"collectionId"`
			CollectionName string `json:"collectionName"`
			ArtistName     string `json:"artistName"`
			ReleaseDate    string `json:"releaseDate"`
			ArtworkURL100  string `json:"artworkUrl100"`
			PrimaryGenre   string `json:"primaryGenreName"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(payload.Results))
	for _, r := range payload.Results {
		var genres []string
		if r.PrimaryGenre != "" {
			genres = []string{r.PrimaryGenre}
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:    pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM.Enum(),
			Name:         proto.String(r.ArtistName + " - " + r.CollectionName),
			PremiereDate: proto.String(strings.Split(r.ReleaseDate, "T")[0]),
			Year:         proto.Int32(int32(parseYear(r.ReleaseDate))),
			ExternalIds:  map[string]string{"apple_music": strconv.FormatInt(r.CollectionID, 10)},
			Genres:       genres,
			PosterUrl:    proto.String(strings.ReplaceAll(r.ArtworkURL100, "100x100bb", "600x600bb")),
		}.Build())
	}
	return pluginv1.SearchTitlesResponse_builder{
		Titles:       titles,
		Page:         proto.Int32(1),
		TotalPages:   proto.Int32(1),
		TotalResults: proto.Int32(int32(len(titles))),
	}.Build(), nil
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
	disc, err := p.listenBrainzFreshReleases(ctx)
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

// errTransientScrobble marks upstream network/5xx/429/temporary errors that
// should trigger retry; permanent 4xx/invalid-argument rejections are logged
// and skipped so one bad track never blocks or duplicates sibling events.
var errTransientScrobble = errors.New("transient scrobble error")

func isTransientLastfmCode(code int) bool {
	// Last.fm official transient error codes:
	// 8 = Operation failed, 11 = Service Offline, 16 = Temporarily unavailable, 29 = Rate limit exceeded.
	return code == 8 || code == 11 || code == 16 || code == 29
}

// Consume receives playback.completed events and scrobbles music tracks to
// ListenBrainz and/or Last.fm using the user's linked credentials.
// Returns FailedPrecondition when the user has no configured scrobble accounts
// so the host leaves play_events.scrobbled=false until they link one, and
// deduplicates per (play_event_id, provider) so partial-failure retries never
// duplicate already-accepted scrobbles.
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
		lbToken, lfmSK := p.resolvedUserScrobbleCreds(ctx, ev.GetUserId())
		hasLB := lbToken != ""
		hasLFM := lfmKey != "" && lfmSecret != "" && lfmSK != ""
		if !hasLB && !hasLFM {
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
		if hasLB {
			lbKey := evKey + ":lb"
			if p.wasScrobbled(lbKey) {
				handledAny = true
			} else if err := p.scrobbleListenBrainz(ctx, lbToken, attrs["artist"], attrs["title"], attrs["album"], ts); err != nil {
				if errors.Is(err, errTransientScrobble) {
					if firstTransient == nil {
						firstTransient = err
					}
				} else {
					// Permanent 4xx rejection: mark handled so it does not poison sibling events.
					p.markScrobbledKey(lbKey)
					handledAny = true
				}
			} else {
				p.markScrobbledKey(lbKey)
				handledAny = true
			}
		}
		if hasLFM {
			lfmK := evKey + ":lfm"
			if p.wasScrobbled(lfmK) {
				handledAny = true
			} else if err := p.scrobbleLastfm(ctx, lfmKey, lfmSecret, lfmSK, attrs["artist"], attrs["title"], attrs["album"], ts); err != nil {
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
	}
	if firstTransient != nil {
		return nil, connect.NewError(connect.CodeUnavailable, firstTransient.Error())
	}
	if trackEvents > 0 && !handledAny {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "no scrobble credentials linked for user")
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
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var sigBuf strings.Builder
	for _, k := range keys {
		sigBuf.WriteString(k)
		sigBuf.WriteString(params[k])
	}
	sigBuf.WriteString(secret)
	sum := md5.Sum([]byte(sigBuf.String()))
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	form.Set("api_sig", hex.EncodeToString(sum[:]))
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

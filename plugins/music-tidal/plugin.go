// Command music-tidal is the standalone TIDAL Hi-Res / Lossless FLAC
// streaming, device-code OAuth linking, personal playlist/favorites sync, and
// catalog discovery WASM plugin for Mavio.
package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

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

const (
	defaultTidalAuthBase = "https://auth.tidal.com"
	defaultTidalAPIBase  = "https://api.tidal.com"
	tidalImageBase       = "https://resources.tidal.com/images"
	tidalHomeCacheTTL    = 5 * time.Minute
)

// defaultClientID and defaultClientSecret are optional build-time OAuth
// credentials injected by release builds via
// -ldflags "-X main.defaultClientID=... -X main.defaultClientSecret=...".
// Plugin configuration always takes precedence over these defaults.
var (
	defaultClientID     string
	defaultClientSecret string
)

func init() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMusicPlatformServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMediaSourceProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAccountLinkServiceHandler(guest.Server(), p)
}

type config struct {
	APIMode      string `json:"api_mode"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RedirectURI  string `json:"redirect_uri"`
	OAuthScopes  string `json:"oauth_scopes"`
	CountryCode  string `json:"country_code"`
	MaxQuality   string `json:"max_quality"`
}

type tidalCredential struct {
	Mode         string `json:"mode,omitempty"` // "openapi" or "legacy" (empty defaults to legacy)
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope,omitempty"`
	UserID       string `json:"user_id,omitempty"`
	Username     string `json:"username,omitempty"`
	CountryCode  string `json:"country_code,omitempty"`
	Tier         string `json:"tier,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
}

type tidalDeviceState struct {
	DeviceCode   string `json:"device_code"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

type cachedHome struct {
	sections []*pluginv1.MusicSection
	at       time.Time
}

type plugin struct {
	pluginv1connect.UnimplementedMusicPlatformServiceHandler

	mu                  sync.RWMutex
	cfg                 config
	httpClient          *http.Client
	loginBase           string
	authBase            string
	apiBase             string
	openAPIBase         string
	testCred            *tidalCredential
	defaultClientID     string
	defaultClientSecret string

	appTokMu  sync.Mutex
	appToken  string
	appExpiry time.Time

	cacheMu    sync.Mutex
	homeCache  map[string]cachedHome
	likedCache map[string]cachedLikedSet
}

func newPlugin() *plugin {
	return &plugin{
		cfg: config{
			APIMode:     "auto",
			RedirectURI: defaultTidalRedirectURI,
			OAuthScopes: defaultTidalOAuthScopes,
			CountryCode: "US",
			MaxQuality:  "HI_RES_LOSSLESS",
		},
		loginBase:           defaultTidalLoginBase,
		authBase:            defaultTidalAuthBase,
		apiBase:             defaultTidalAPIBase,
		openAPIBase:         defaultTidalOpenAPIBase,
		defaultClientID:     strings.TrimSpace(defaultClientID),
		defaultClientSecret: strings.TrimSpace(defaultClientSecret),
		homeCache:           map[string]cachedHome{},
		likedCache:          map[string]cachedLikedSet{},
	}
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	cfg := config{
		APIMode:     "auto",
		RedirectURI: defaultTidalRedirectURI,
		OAuthScopes: defaultTidalOAuthScopes,
		CountryCode: "US",
		MaxQuality:  "HI_RES_LOSSLESS",
	}
	if req.GetConfigJson() != "" {
		if err := json.Unmarshal([]byte(req.GetConfigJson()), &cfg); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "configuration: %v", err).WithCause(err)
		}
	}
	cfg.APIMode = strings.ToLower(strings.TrimSpace(cfg.APIMode))
	switch cfg.APIMode {
	case "openapi", "legacy":
	default:
		cfg.APIMode = "auto"
	}
	if strings.TrimSpace(cfg.RedirectURI) == "" {
		cfg.RedirectURI = defaultTidalRedirectURI
	}
	if strings.TrimSpace(cfg.OAuthScopes) == "" {
		cfg.OAuthScopes = defaultTidalOAuthScopes
	}
	cfg.CountryCode = strings.ToUpper(strings.TrimSpace(cfg.CountryCode))
	if cfg.CountryCode == "" {
		cfg.CountryCode = "US"
	}
	if strings.TrimSpace(cfg.MaxQuality) == "" {
		cfg.MaxQuality = "HI_RES_LOSSLESS"
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
	p.appTokMu.Lock()
	p.appToken = ""
	p.appExpiry = time.Time{}
	p.appTokMu.Unlock()
	p.cacheMu.Lock()
	clear(p.homeCache)
	clear(p.likedCache)
	p.cacheMu.Unlock()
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

func (p *plugin) resolvedCred(ctx context.Context) (tidalCredential, bool) {
	var cred tidalCredential
	if guest.DecodeAccountCredential(ctx, "tidal", &cred) && strings.TrimSpace(cred.AccessToken) != "" {
		cred.AccessToken = strings.TrimSpace(cred.AccessToken)
		if cred.CountryCode == "" {
			cred.CountryCode = p.config().CountryCode
		}
		return cred, true
	}
	if p.testCred != nil && strings.TrimSpace(p.testCred.AccessToken) != "" {
		c := *p.testCred
		if c.CountryCode == "" {
			c.CountryCode = p.config().CountryCode
		}
		return c, true
	}
	return tidalCredential{CountryCode: p.config().CountryCode}, false
}

func isChinese(lang string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "zh")
}

func parseYear(date string) int32 {
	if len(date) < 4 {
		return 0
	}
	y, err := strconv.Atoi(date[:4])
	if err != nil || y < 1800 || y > 2200 {
		return 0
	}
	return int32(y)
}

func tidalImageURL(uuid string, size int) string {
	u := strings.TrimSpace(uuid)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	path := strings.ReplaceAll(u, "-", "/")
	if size <= 0 {
		size = 640
	}
	return fmt.Sprintf("%s/%s/%dx%d.jpg", tidalImageBase, path, size, size)
}

func (p *plugin) apiDo(ctx context.Context, method, path string, cred tidalCredential, body io.Reader, contentType string, out any) (int, error) {
	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	cc := cred.CountryCode
	if cc == "" {
		cc = "US"
	}
	fullURL := p.apiBase + path + sep + "countryCode=" + url.QueryEscape(cc)
	req, err := http.NewRequestWithContext(fctx, method, fullURL, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if cred.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return resp.StatusCode, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return resp.StatusCode, connect.NewError(connect.CodeUnauthenticated, "TIDAL authentication expired")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("tidal HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

// ============================================================================
// TIDAL API models & converters
// ============================================================================

type tdArtist struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Picture string `json:"picture"`
}

func (a tdArtist) toProto() *pluginv1.MusicArtistRef {
	return pluginv1.MusicArtistRef_builder{
		Id:       proto.String(strconv.FormatInt(a.ID, 10)),
		Name:     proto.String(strings.TrimSpace(a.Name)),
		ImageUrl: proto.String(tidalImageURL(a.Picture, 750)),
	}.Build()
}

type tdAlbum struct {
	ID             int64      `json:"id"`
	Title          string     `json:"title"`
	Cover          string     `json:"cover"`
	ReleaseDate    string     `json:"releaseDate"`
	NumberOfTracks int32      `json:"numberOfTracks"`
	Artist         *tdArtist  `json:"artist"`
	Artists        []tdArtist `json:"artists"`
}

func (a tdAlbum) toProto() *pluginv1.MusicAlbumRef {
	var artists []*pluginv1.MusicArtistRef
	for _, ar := range a.Artists {
		if ar.Name != "" {
			artists = append(artists, ar.toProto())
		}
	}
	if len(artists) == 0 && a.Artist != nil && a.Artist.Name != "" {
		artists = append(artists, a.Artist.toProto())
	}
	return pluginv1.MusicAlbumRef_builder{
		Id:         proto.String(strconv.FormatInt(a.ID, 10)),
		Name:       proto.String(strings.TrimSpace(a.Title)),
		ImageUrl:   proto.String(tidalImageURL(a.Cover, 640)),
		Artists:    artists,
		Released:   proto.String(a.ReleaseDate),
		TrackCount: proto.Int32(a.NumberOfTracks),
	}.Build()
}

type tdTrack struct {
	ID           int64      `json:"id"`
	Title        string     `json:"title"`
	Version      string     `json:"version"`
	Duration     int64      `json:"duration"`
	AudioQuality string     `json:"audioQuality"`
	AllowStream  *bool      `json:"allowStreaming"`
	Artist       *tdArtist  `json:"artist"`
	Artists      []tdArtist `json:"artists"`
	Album        *tdAlbum   `json:"album"`
}

func (tr tdTrack) toProto() *pluginv1.MusicTrack {
	title := strings.TrimSpace(tr.Title)
	if v := strings.TrimSpace(tr.Version); v != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(v)) {
		title = title + " (" + v + ")"
	}
	var artists []*pluginv1.MusicArtistRef
	for _, ar := range tr.Artists {
		if ar.Name != "" {
			artists = append(artists, ar.toProto())
		}
	}
	if len(artists) == 0 && tr.Artist != nil && tr.Artist.Name != "" {
		artists = append(artists, tr.Artist.toProto())
	}
	var album *pluginv1.MusicAlbumRef
	cover := ""
	var year int32
	if tr.Album != nil {
		album = tr.Album.toProto()
		cover = tidalImageURL(tr.Album.Cover, 640)
		year = parseYear(tr.Album.ReleaseDate)
	}
	unavail := tr.AllowStream != nil && !*tr.AllowStream
	hint := "standard"
	switch strings.ToUpper(strings.TrimSpace(tr.AudioQuality)) {
	case "HI_RES_LOSSLESS", "HI_RES":
		hint = "hires"
	case "LOSSLESS":
		hint = "lossless"
	case "HIGH":
		hint = "high"
	}
	return pluginv1.MusicTrack_builder{
		Id:          proto.String(strconv.FormatInt(tr.ID, 10)),
		Title:       proto.String(title),
		Artists:     artists,
		Album:       album,
		DurationMs:  proto.Int64(max(tr.Duration, 0) * 1000),
		CoverUrl:    proto.String(cover),
		Year:        proto.Int32(year),
		Unavailable: proto.Bool(unavail),
		QualityHint: proto.String(hint),
	}.Build()
}

type tdPlaylist struct {
	UUID           string `json:"uuid"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	SquareImage    string `json:"squareImage"`
	Image          string `json:"image"`
	NumberOfTracks int32  `json:"numberOfTracks"`
	Creator        struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"creator"`
}

func (pl tdPlaylist) toProto(myUserID string) *pluginv1.MusicPlaylistRef {
	img := tidalImageURL(pl.SquareImage, 640)
	if img == "" {
		img = tidalImageURL(pl.Image, 640)
	}
	owner := strings.TrimSpace(pl.Creator.Name)
	if owner == "" {
		owner = "TIDAL"
	}
	mine := myUserID != "" && strconv.FormatInt(pl.Creator.ID, 10) == myUserID
	return pluginv1.MusicPlaylistRef_builder{
		Id:          proto.String(strings.TrimSpace(pl.UUID)),
		Name:        proto.String(strings.TrimSpace(pl.Title)),
		Description: proto.String(strings.TrimSpace(pl.Description)),
		ImageUrl:    proto.String(img),
		Owner:       proto.String(owner),
		TrackCount:  proto.Int32(pl.NumberOfTracks),
		Mine:        proto.Bool(mine),
	}.Build()
}

// ============================================================================
// DiscoveryProviderService
// ============================================================================

func (p *plugin) ListCatalogs(_ context.Context, _ *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{
		Catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{
				Id:         proto.String("tidal_top_tracks"),
				Name:       proto.String("Top Tracks (TIDAL)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_TRENDING.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
			}.Build(),
			pluginv1.Catalog_builder{
				Id:         proto.String("tidal_new_albums"),
				Name:       proto.String("New Albums (TIDAL)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_POPULAR.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM},
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		if !ok {
			return &pluginv1.DiscoverResponse{}, nil
		}
		lib, err := p.oaGetMusicUserLibrary(ctx)
		if err != nil {
			return &pluginv1.DiscoverResponse{}, nil
		}
		switch req.GetCatalog() {
		case "tidal_top_tracks":
			titles := make([]*pluginv1.DiscoveredTitle, 0, len(lib.GetLikedTracks()))
			for i, tr := range lib.GetLikedTracks() {
				name := tr.GetTitle()
				if len(tr.GetArtists()) > 0 && tr.GetArtists()[0].GetName() != "" {
					name = tr.GetArtists()[0].GetName() + " - " + name
				}
				titles = append(titles, pluginv1.DiscoveredTitle_builder{
					MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
					Name:        proto.String(name),
					ExternalIds: map[string]string{"tidal": tr.GetId()},
					PosterUrl:   proto.String(tr.GetCoverUrl()),
					Popularity:  proto.Float64(float64(100 - i)),
				}.Build())
			}
			return pluginv1.DiscoverResponse_builder{
				Titles:       titles,
				Page:         proto.Int32(1),
				TotalPages:   proto.Int32(1),
				TotalResults: proto.Int32(int32(len(titles))),
			}.Build(), nil
		case "tidal_new_albums":
			titles := make([]*pluginv1.DiscoveredTitle, 0, len(lib.GetSavedAlbums()))
			for i, a := range lib.GetSavedAlbums() {
				name := a.GetName()
				if len(a.GetArtists()) > 0 && a.GetArtists()[0].GetName() != "" {
					name = a.GetArtists()[0].GetName() + " - " + name
				}
				titles = append(titles, pluginv1.DiscoveredTitle_builder{
					MediaKind:    pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM.Enum(),
					Name:         proto.String(name),
					PremiereDate: proto.String(a.GetReleased()),
					Year:         proto.Int32(parseYear(a.GetReleased())),
					ExternalIds:  map[string]string{"tidal": a.GetId()},
					PosterUrl:    proto.String(a.GetImageUrl()),
					Popularity:   proto.Float64(float64(100 - i)),
				}.Build())
			}
			return pluginv1.DiscoverResponse_builder{
				Titles:       titles,
				Page:         proto.Int32(1),
				TotalPages:   proto.Int32(1),
				TotalResults: proto.Int32(int32(len(titles))),
			}.Build(), nil
		default:
			return nil, connect.Errorf(connect.CodeNotFound, "unknown catalog %q", req.GetCatalog())
		}
	}
	if !ok {
		return &pluginv1.DiscoverResponse{}, nil
	}
	switch req.GetCatalog() {
	case "tidal_top_tracks":
		var payload struct {
			Items []tdTrack `json:"items"`
		}
		if _, err := p.apiDo(ctx, http.MethodGet, "/v1/featured/top/tracks?limit=30", cred, nil, "", &payload); err != nil {
			return nil, err
		}
		titles := make([]*pluginv1.DiscoveredTitle, 0, len(payload.Items))
		for i, tr := range payload.Items {
			name := tr.Title
			if tr.Artist != nil && tr.Artist.Name != "" {
				name = tr.Artist.Name + " - " + tr.Title
			}
			cover := ""
			if tr.Album != nil {
				cover = tidalImageURL(tr.Album.Cover, 640)
			}
			titles = append(titles, pluginv1.DiscoveredTitle_builder{
				MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:        proto.String(name),
				ExternalIds: map[string]string{"tidal": strconv.FormatInt(tr.ID, 10)},
				PosterUrl:   proto.String(cover),
				Popularity:  proto.Float64(float64(100 - i)),
			}.Build())
		}
		return pluginv1.DiscoverResponse_builder{
			Titles:       titles,
			Page:         proto.Int32(1),
			TotalPages:   proto.Int32(1),
			TotalResults: proto.Int32(int32(len(titles))),
		}.Build(), nil

	case "tidal_new_albums":
		var payload struct {
			Items []tdAlbum `json:"items"`
		}
		if _, err := p.apiDo(ctx, http.MethodGet, "/v1/featured/new/albums?limit=30", cred, nil, "", &payload); err != nil {
			return nil, err
		}
		titles := make([]*pluginv1.DiscoveredTitle, 0, len(payload.Items))
		for i, a := range payload.Items {
			name := a.Title
			if a.Artist != nil && a.Artist.Name != "" {
				name = a.Artist.Name + " - " + a.Title
			}
			titles = append(titles, pluginv1.DiscoveredTitle_builder{
				MediaKind:    pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM.Enum(),
				Name:         proto.String(name),
				PremiereDate: proto.String(a.ReleaseDate),
				Year:         proto.Int32(parseYear(a.ReleaseDate)),
				ExternalIds:  map[string]string{"tidal": strconv.FormatInt(a.ID, 10)},
				PosterUrl:    proto.String(tidalImageURL(a.Cover, 640)),
				Popularity:   proto.Float64(float64(100 - i)),
			}.Build())
		}
		return pluginv1.DiscoverResponse_builder{
			Titles:       titles,
			Page:         proto.Int32(1),
			TotalPages:   proto.Int32(1),
			TotalResults: proto.Int32(int32(len(titles))),
		}.Build(), nil
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown catalog %q", req.GetCatalog())
	}
}

func (p *plugin) ListFilterValues(context.Context, *pluginv1.ListFilterValuesRequest) (*pluginv1.ListFilterValuesResponse, error) {
	return &pluginv1.ListFilterValuesResponse{}, nil
}

func (p *plugin) SearchTitles(ctx context.Context, req *pluginv1.SearchTitlesRequest) (*pluginv1.SearchTitlesResponse, error) {
	if strings.TrimSpace(req.GetQuery()) == "" {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	cred, ok := p.resolvedCred(ctx)
	if !ok && !p.useOpenAPI(cred, ok) {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	res, err := p.SearchMusicPlatform(ctx, pluginv1.SearchMusicPlatformRequest_builder{
		Query: proto.String(req.GetQuery()),
		Kind:  proto.String("tracks"),
		Limit: proto.Int32(20),
	}.Build())
	if err != nil {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(res.GetTracks()))
	for _, tr := range res.GetTracks() {
		name := tr.GetTitle()
		if len(tr.GetArtists()) > 0 {
			name = tr.GetArtists()[0].GetName() + " - " + name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: map[string]string{"tidal": tr.GetId()},
			PosterUrl:   proto.String(tr.GetCoverUrl()),
		}.Build())
	}
	_ = cred
	return pluginv1.SearchTitlesResponse_builder{Titles: titles}.Build(), nil
}

func (p *plugin) GetPerson(context.Context, *pluginv1.GetPersonRequest) (*pluginv1.GetPersonResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "people not supported")
}

func (p *plugin) GetCollection(context.Context, *pluginv1.GetCollectionRequest) (*pluginv1.GetCollectionResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "collections not supported")
}

// ============================================================================
// MusicPlatformService
// ============================================================================

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	cfg := p.config()
	canStream := cfg.APIMode != "openapi"
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			Browse:          proto.Bool(true),
			SearchKinds:     []string{"tracks", "albums", "artists", "playlists"},
			Album:           proto.Bool(true),
			Artist:          proto.Bool(true),
			Playlist:        proto.Bool(true),
			UserLibrary:     proto.Bool(true),
			Stations:        proto.Bool(true),
			LikeTrack:       proto.Bool(true),
			SaveAlbum:       proto.Bool(true),
			FollowArtist:    proto.Bool(cfg.APIMode != "legacy"),
			SavePlaylist:    proto.Bool(cfg.APIMode != "legacy"),
			ManagePlaylists: proto.Bool(cfg.APIMode != "legacy"),
			Stream:          proto.Bool(canStream),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaGetMusicHome(ctx, req)
	}
	if !ok {
		return &pluginv1.GetMusicHomeResponse{}, nil
	}
	zh := isChinese(req.GetLanguage())
	cacheKey := cred.UserID + "\x00" + cred.CountryCode + "\x00" + strconv.FormatBool(zh)
	p.cacheMu.Lock()
	if c, hit := p.homeCache[cacheKey]; hit && time.Since(c.at) < tidalHomeCacheTTL {
		p.cacheMu.Unlock()
		return pluginv1.GetMusicHomeResponse_builder{Sections: c.sections}.Build(), nil
	}
	p.cacheMu.Unlock()

	var (
		wg        sync.WaitGroup
		topTracks struct {
			Items []tdTrack `json:"items"`
		}
		newAlbums struct {
			Items []tdAlbum `json:"items"`
		}
		featuredPls struct {
			Items []tdPlaylist `json:"items"`
		}
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/featured/top/tracks?limit=20", cred, nil, "", &topTracks)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/featured/new/albums?limit=20", cred, nil, "", &newAlbums)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/featured/recommended/playlists?limit=16", cred, nil, "", &featuredPls)
	}()
	wg.Wait()

	var sections []*pluginv1.MusicSection
	if len(featuredPls.Items) > 0 {
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(featuredPls.Items))
		for _, pl := range featuredPls.Items {
			pls = append(pls, pl.toProto(cred.UserID))
		}
		title := "TIDAL Curated Playlists"
		if zh {
			title = "TIDAL 精选歌单"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:        proto.String("tidal_playlists"),
			Title:     proto.String(title),
			Kind:      proto.String("playlists"),
			Playlists: pls,
		}.Build())
	}
	if len(newAlbums.Items) > 0 {
		albs := make([]*pluginv1.MusicAlbumRef, 0, len(newAlbums.Items))
		for _, a := range newAlbums.Items {
			albs = append(albs, a.toProto())
		}
		title := "TIDAL New Releases"
		if zh {
			title = "TIDAL 新碟上架"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:     proto.String("tidal_new_albums"),
			Title:  proto.String(title),
			Kind:   proto.String("albums"),
			Albums: albs,
		}.Build())
	}
	if len(topTracks.Items) > 0 {
		tracks := make([]*pluginv1.MusicTrack, 0, len(topTracks.Items))
		for _, tr := range topTracks.Items {
			tracks = append(tracks, tr.toProto())
		}
		title := "TIDAL Top Tracks"
		if zh {
			title = "TIDAL 热门歌曲"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:     proto.String("tidal_top_tracks"),
			Title:  proto.String(title),
			Kind:   proto.String("tracks"),
			Tracks: tracks,
		}.Build())
	}
	if len(sections) > 0 {
		p.cacheMu.Lock()
		p.homeCache[cacheKey] = cachedHome{sections: sections, at: time.Now()}
		p.cacheMu.Unlock()
	}
	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) SearchMusicPlatform(ctx context.Context, req *pluginv1.SearchMusicPlatformRequest) (*pluginv1.SearchMusicPlatformResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaSearchMusicPlatform(ctx, req)
	}
	if !ok {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	offset := max(int(req.GetOffset()), 0)
	types := "TRACKS,ALBUMS,ARTISTS,PLAYLISTS"
	switch strings.ToLower(strings.TrimSpace(req.GetKind())) {
	case "tracks":
		types = "TRACKS"
	case "albums":
		types = "ALBUMS"
	case "artists":
		types = "ARTISTS"
	case "playlists":
		types = "PLAYLISTS"
	}
	var payload struct {
		Tracks struct {
			Items []tdTrack `json:"items"`
		} `json:"tracks"`
		Albums struct {
			Items []tdAlbum `json:"items"`
		} `json:"albums"`
		Artists struct {
			Items []tdArtist `json:"items"`
		} `json:"artists"`
		Playlists struct {
			Items []tdPlaylist `json:"items"`
		} `json:"playlists"`
	}
	path := fmt.Sprintf("/v1/search?query=%s&limit=%d&offset=%d&types=%s", url.QueryEscape(q), limit, offset, types)
	if _, err := p.apiDo(ctx, http.MethodGet, path, cred, nil, "", &payload); err != nil {
		return nil, err
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Tracks.Items))
	for _, tr := range payload.Tracks.Items {
		tracks = append(tracks, tr.toProto())
	}
	albums := make([]*pluginv1.MusicAlbumRef, 0, len(payload.Albums.Items))
	for _, a := range payload.Albums.Items {
		albums = append(albums, a.toProto())
	}
	artists := make([]*pluginv1.MusicArtistRef, 0, len(payload.Artists.Items))
	for _, a := range payload.Artists.Items {
		artists = append(artists, a.toProto())
	}
	playlists := make([]*pluginv1.MusicPlaylistRef, 0, len(payload.Playlists.Items))
	for _, pl := range payload.Playlists.Items {
		playlists = append(playlists, pl.toProto(cred.UserID))
	}
	return pluginv1.SearchMusicPlatformResponse_builder{
		Tracks:    tracks,
		Albums:    albums,
		Artists:   artists,
		Playlists: playlists,
	}.Build(), nil
}

func (p *plugin) GetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaGetMusicAlbum(ctx, req)
	}
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "TIDAL account is not linked")
	}
	id := strings.TrimSpace(req.GetAlbumId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "album_id is required")
	}
	var (
		wg     sync.WaitGroup
		alb    tdAlbum
		tracks struct {
			Items []tdTrack `json:"items"`
		}
		albErr error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, albErr = p.apiDo(ctx, http.MethodGet, "/v1/albums/"+url.PathEscape(id), cred, nil, "", &alb)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/albums/"+url.PathEscape(id)+"/tracks?limit=100", cred, nil, "", &tracks)
	}()
	wg.Wait()
	if albErr != nil {
		return nil, albErr
	}
	outTracks := make([]*pluginv1.MusicTrack, 0, len(tracks.Items))
	for _, tr := range tracks.Items {
		if tr.Album == nil {
			tr.Album = &alb
		}
		outTracks = append(outTracks, tr.toProto())
	}
	return pluginv1.GetMusicAlbumResponse_builder{
		Album:  alb.toProto(),
		Tracks: outTracks,
	}.Build(), nil
}

func (p *plugin) GetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaGetMusicArtist(ctx, req)
	}
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "TIDAL account is not linked")
	}
	id := strings.TrimSpace(req.GetArtistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "artist_id is required")
	}
	var (
		wg     sync.WaitGroup
		artist tdArtist
		top    struct {
			Items []tdTrack `json:"items"`
		}
		albums struct {
			Items []tdAlbum `json:"items"`
		}
		artErr error
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		_, artErr = p.apiDo(ctx, http.MethodGet, "/v1/artists/"+url.PathEscape(id), cred, nil, "", &artist)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/artists/"+url.PathEscape(id)+"/toptracks?limit=25", cred, nil, "", &top)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/artists/"+url.PathEscape(id)+"/albums?limit=30", cred, nil, "", &albums)
	}()
	wg.Wait()
	if artErr != nil {
		return nil, artErr
	}
	outTracks := make([]*pluginv1.MusicTrack, 0, len(top.Items))
	for _, tr := range top.Items {
		outTracks = append(outTracks, tr.toProto())
	}
	outAlbums := make([]*pluginv1.MusicAlbumRef, 0, len(albums.Items))
	for _, a := range albums.Items {
		outAlbums = append(outAlbums, a.toProto())
	}
	return pluginv1.GetMusicArtistResponse_builder{
		Artist: artist.toProto(),
		Tracks: outTracks,
		Albums: outAlbums,
	}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaGetMusicPlaylist(ctx, req)
	}
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "TIDAL account is not linked")
	}
	id := strings.TrimSpace(req.GetPlaylistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "playlist_id is required")
	}
	var (
		wg     sync.WaitGroup
		pl     tdPlaylist
		tracks struct {
			Items []tdTrack `json:"items"`
		}
		plErr error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, plErr = p.apiDo(ctx, http.MethodGet, "/v1/playlists/"+url.PathEscape(id), cred, nil, "", &pl)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/playlists/"+url.PathEscape(id)+"/tracks?limit=100", cred, nil, "", &tracks)
	}()
	wg.Wait()
	if plErr != nil {
		return nil, plErr
	}
	outTracks := make([]*pluginv1.MusicTrack, 0, len(tracks.Items))
	for _, tr := range tracks.Items {
		outTracks = append(outTracks, tr.toProto())
	}
	return pluginv1.GetMusicPlaylistResponse_builder{
		Playlist: pl.toProto(cred.UserID),
		Tracks:   outTracks,
	}.Build(), nil
}

func (p *plugin) GetMusicUserLibrary(ctx context.Context, _ *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaGetMusicUserLibrary(ctx)
	}
	if !ok || cred.UserID == "" {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
	}
	uid := url.PathEscape(cred.UserID)
	var (
		wg    sync.WaitGroup
		favTr struct {
			Items []struct {
				Item tdTrack `json:"item"`
			} `json:"items"`
		}
		favAlb struct {
			Items []struct {
				Item tdAlbum `json:"item"`
			} `json:"items"`
		}
		myPls struct {
			Items []tdPlaylist `json:"items"`
		}
		favPls struct {
			Items []struct {
				Playlist tdPlaylist `json:"playlist"`
			} `json:"items"`
		}
	)
	wg.Add(4)
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/users/"+uid+"/favorites/tracks?limit=100&order=DATE&orderDirection=DESC", cred, nil, "", &favTr)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/users/"+uid+"/favorites/albums?limit=50&order=DATE&orderDirection=DESC", cred, nil, "", &favAlb)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/users/"+uid+"/playlists?limit=50", cred, nil, "", &myPls)
	}()
	go func() {
		defer wg.Done()
		_, _ = p.apiDo(ctx, http.MethodGet, "/v1/users/"+uid+"/favorites/playlists?limit=50", cred, nil, "", &favPls)
	}()
	wg.Wait()

	liked := make([]*pluginv1.MusicTrack, 0, len(favTr.Items))
	for _, it := range favTr.Items {
		if it.Item.ID > 0 {
			tr := it.Item.toProto()
			tr.SetLiked(true)
			liked = append(liked, tr)
		}
	}
	savedAlbums := make([]*pluginv1.MusicAlbumRef, 0, len(favAlb.Items))
	for _, it := range favAlb.Items {
		if it.Item.ID > 0 {
			a := it.Item.toProto()
			a.SetSaved(true)
			savedAlbums = append(savedAlbums, a)
		}
	}
	mine := make([]*pluginv1.MusicPlaylistRef, 0, len(myPls.Items))
	for _, pl := range myPls.Items {
		ref := pl.toProto(cred.UserID)
		ref.SetMine(true)
		mine = append(mine, ref)
	}
	saved := make([]*pluginv1.MusicPlaylistRef, 0, len(favPls.Items))
	for _, it := range favPls.Items {
		if it.Playlist.UUID != "" {
			ref := it.Playlist.toProto(cred.UserID)
			ref.SetSaved(true)
			saved = append(saved, ref)
		}
	}
	return pluginv1.GetMusicUserLibraryResponse_builder{
		SignedIn:       proto.Bool(true),
		LikedTracks:    liked,
		SavedAlbums:    savedAlbums,
		MyPlaylists:    mine,
		SavedPlaylists: saved,
	}.Build(), nil
}

func (p *plugin) GetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaGetMusicStationTracks(ctx, req)
	}
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "TIDAL account is not linked")
	}
	sid := strings.TrimSpace(req.GetStationId())
	var path string
	if tid, has := strings.CutPrefix(sid, "track:"); has {
		path = "/v1/tracks/" + url.PathEscape(tid) + "/radio?limit=25"
	} else if aid, has := strings.CutPrefix(sid, "artist:"); has {
		path = "/v1/artists/" + url.PathEscape(aid) + "/radio?limit=25"
	} else {
		path = "/v1/featured/top/tracks?limit=25"
	}
	var payload struct {
		Items []tdTrack `json:"items"`
	}
	if _, err := p.apiDo(ctx, http.MethodGet, path, cred, nil, "", &payload); err != nil {
		return nil, err
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Items))
	for _, tr := range payload.Items {
		tracks = append(tracks, tr.toProto())
	}
	return pluginv1.GetMusicStationTracksResponse_builder{
		Station: pluginv1.MusicStationRef_builder{
			Id:   proto.String(sid),
			Name: proto.String("TIDAL Radio"),
		}.Build(),
		Tracks: tracks,
	}.Build(), nil
}

func (p *plugin) SetMusicFavorite(ctx context.Context, req *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaSetMusicFavorite(ctx, req)
	}
	if !ok || cred.UserID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "TIDAL account is not linked")
	}
	uid := url.PathEscape(cred.UserID)
	id := strings.TrimSpace(req.GetId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "id is required")
	}
	var resource, field string
	switch req.GetKind() {
	case "track":
		resource, field = "tracks", "trackIds"
	case "album":
		resource, field = "albums", "albumIds"
	default:
		return nil, connect.Errorf(connect.CodeUnimplemented, "unsupported favorite kind %q", req.GetKind())
	}
	if req.GetFavorite() {
		form := url.Values{field: {id}}.Encode()
		if _, err := p.apiDo(ctx, http.MethodPost, "/v1/users/"+uid+"/favorites/"+resource, cred, strings.NewReader(form), "application/x-www-form-urlencoded", nil); err != nil {
			return nil, err
		}
	} else {
		if _, err := p.apiDo(ctx, http.MethodDelete, "/v1/users/"+uid+"/favorites/"+resource+"/"+url.PathEscape(id), cred, nil, "", nil); err != nil {
			return nil, err
		}
	}
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(req.GetFavorite())}.Build(), nil
}

func (p *plugin) CheckMusicLiked(ctx context.Context, req *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaCheckMusicLiked(ctx, req)
	}
	if !ok || cred.UserID == "" || len(req.GetTrackIds()) == 0 {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	var payload struct {
		Track []int64 `json:"TRACK"`
	}
	if _, err := p.apiDo(ctx, http.MethodGet, "/v1/users/"+url.PathEscape(cred.UserID)+"/favorites/ids", cred, nil, "", &payload); err != nil {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	favSet := make(map[string]bool, len(payload.Track))
	for _, id := range payload.Track {
		favSet[strconv.FormatInt(id, 10)] = true
	}
	liked := make(map[string]bool, len(req.GetTrackIds()))
	for _, id := range req.GetTrackIds() {
		if favSet[id] {
			liked[id] = true
		}
	}
	return pluginv1.CheckMusicLikedResponse_builder{Liked: liked}.Build(), nil
}

func (p *plugin) ManageMusicPlaylist(ctx context.Context, req *pluginv1.ManageMusicPlaylistRequest) (*pluginv1.ManageMusicPlaylistResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		return p.oaManageMusicPlaylist(ctx, req)
	}
	return nil, connect.NewError(connect.CodeUnimplemented, "playlist management requires TIDAL OpenAPI v2 mode")
}

// ============================================================================
// Audio Stream Resolution (16-bit FLAC & 24-bit Hi-Res FLAC)
// ============================================================================

func qualityOrder(reqQuality, cfgMax string) []string {
	maxTier := strings.ToUpper(strings.TrimSpace(cfgMax))
	want := strings.ToLower(strings.TrimSpace(reqQuality))
	var full []string
	switch want {
	case "standard":
		full = []string{"HIGH", "LOW"}
	case "high":
		full = []string{"HIGH", "LOSSLESS", "LOW"}
	case "lossless":
		full = []string{"LOSSLESS", "HIGH", "LOW"}
	default:
		full = []string{"HI_RES_LOSSLESS", "LOSSLESS", "HIGH", "LOW"}
	}
	switch maxTier {
	case "LOSSLESS":
		filtered := full[:0]
		for _, q := range full {
			if q != "HI_RES_LOSSLESS" {
				filtered = append(filtered, q)
			}
		}
		full = filtered
	case "HIGH":
		full = []string{"HIGH", "LOW"}
	case "LOW":
		full = []string{"LOW"}
	}
	return full
}

type tidalPlaybackInfo struct {
	TrackID          int64  `json:"trackId"`
	AudioQuality     string `json:"audioQuality"`
	ManifestMimeType string `json:"manifestMimeType"`
	Manifest         string `json:"manifest"`
	BitDepth         int32  `json:"bitDepth"`
	SampleRate       int32  `json:"sampleRate"`
}

func parseTidalManifest(info tidalPlaybackInfo) (streamURL, format string, ok bool) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(info.Manifest))
	if err != nil || len(decoded) == 0 {
		return "", "", false
	}
	mime := strings.ToLower(strings.TrimSpace(info.ManifestMimeType))
	if strings.Contains(mime, "tidal.bts") || decoded[0] == '{' {
		var bts struct {
			MimeType string   `json:"mimeType"`
			Codecs   string   `json:"codecs"`
			URLs     []string `json:"urls"`
		}
		if json.Unmarshal(decoded, &bts) == nil && len(bts.URLs) > 0 && bts.URLs[0] != "" {
			f := "flac"
			if strings.Contains(strings.ToLower(bts.MimeType), "mp4") || strings.Contains(strings.ToLower(bts.Codecs), "mp4a") {
				f = "m4a"
			}
			return bts.URLs[0], f, true
		}
		return "", "", false
	}
	if strings.Contains(mime, "dash+xml") {
		// Some Hi-Res manifests include a direct single-file BaseURL; segmented
		// DASH-only manifests return ok=false so the caller seamlessly falls
		// back to LOSSLESS BTS (16-bit FLAC single-file direct stream).
		var mpd struct {
			BaseURL string `xml:"BaseURL"`
			Periods []struct {
				BaseURL       string `xml:"BaseURL"`
				AdaptationSet []struct {
					Representation []struct {
						Codecs  string `xml:"codecs,attr"`
						BaseURL string `xml:"BaseURL"`
					} `xml:"Representation"`
				} `xml:"AdaptationSet"`
			} `xml:"Period"`
		}
		if xml.Unmarshal(decoded, &mpd) == nil {
			for _, per := range mpd.Periods {
				for _, as := range per.AdaptationSet {
					for _, rep := range as.Representation {
						if u := strings.TrimSpace(rep.BaseURL); strings.HasPrefix(u, "http") {
							f := "flac"
							if strings.Contains(strings.ToLower(rep.Codecs), "mp4a") {
								f = "m4a"
							}
							return u, f, true
						}
					}
				}
			}
		}
	}
	return "", "", false
}

func (p *plugin) GetMusicStream(ctx context.Context, req *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	cred, ok := p.resolvedCred(ctx)
	if p.useOpenAPI(cred, ok) {
		if !ok {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "TIDAL OpenAPI v2 catalog mode does not provide direct audio streams")
		}
		return p.oaGetMusicStream(ctx, req, cred)
	}
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "TIDAL account is not linked")
	}
	id := strings.TrimSpace(req.GetTrackId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "track_id is required")
	}
	var lastErr error
	for _, tier := range qualityOrder(req.GetQuality(), p.config().MaxQuality) {
		path := fmt.Sprintf("/v1/tracks/%s/playbackinfopostpaywall?audioquality=%s&playbackmode=STREAM&assetpresentation=FULL",
			url.PathEscape(id), url.QueryEscape(tier))
		var info tidalPlaybackInfo
		if _, err := p.apiDo(ctx, http.MethodGet, path, cred, nil, "", &info); err != nil {
			lastErr = err
			if connect.CodeOf(err) == connect.CodeUnauthenticated {
				return nil, err
			}
			continue
		}
		streamURL, format, parsed := parseTidalManifest(info)
		if !parsed {
			continue
		}
		qual := "high"
		bitrate := int32(320)
		switch strings.ToUpper(info.AudioQuality) {
		case "HI_RES_LOSSLESS", "HI_RES":
			qual = "hires"
			bitrate = 2304
		case "LOSSLESS":
			qual = "lossless"
			bitrate = 1411
		case "LOW":
			qual = "standard"
			bitrate = 96
		}
		return pluginv1.GetMusicStreamResponse_builder{
			Url:         proto.String(streamURL),
			Format:      proto.String(format),
			Quality:     proto.String(qual),
			BitrateKbps: proto.Int32(bitrate),
			SourceName:  proto.String("TIDAL"),
		}.Build(), nil
	}
	if lastErr != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "resolve TIDAL stream: %v", lastErr).WithCause(lastErr)
	}
	return nil, connect.NewError(connect.CodeNotFound, "no playable TIDAL stream available for track")
}

func (p *plugin) GetMediaSources(ctx context.Context, req *pluginv1.GetMediaSourcesRequest) (*pluginv1.GetMediaSourcesResponse, error) {
	tid := strings.TrimSpace(req.GetExternalIds()["tidal"])
	if tid == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	stream, err := p.GetMusicStream(ctx, pluginv1.GetMusicStreamRequest_builder{
		TrackId: proto.String(tid),
		Quality: proto.String("hires"),
	}.Build())
	if err != nil || stream.GetUrl() == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	return pluginv1.GetMediaSourcesResponse_builder{
		Sources: []*pluginv1.RemoteMediaSource{
			pluginv1.RemoteMediaSource_builder{
				Id:   proto.String("tidal-" + tid),
				Name: proto.String("TIDAL (" + strings.ToUpper(stream.GetQuality()) + ")"),
				Url:  proto.String(stream.GetUrl()),
			}.Build(),
		},
	}.Build(), nil
}

// ============================================================================
// AccountLinkService (OAuth 2.1 PKCE + Legacy Device-Code + Manual Token)
// ============================================================================

func (p *plugin) oauthClient() (id, secret string) {
	cfg := p.config()
	id = strings.TrimSpace(cfg.ClientID)
	secret = strings.TrimSpace(cfg.ClientSecret)
	if id == "" {
		id = p.defaultClientID
		if secret == "" {
			secret = p.defaultClientSecret
		}
	}
	return id, secret
}

func (p *plugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
	cfg := p.config()
	var methods []*pluginv1.AccountLoginMethod
	if cfg.APIMode != "legacy" {
		methods = append(methods, pluginv1.AccountLoginMethod_builder{
			Id:          proto.String("oauth_pkce"),
			Name:        proto.String("TIDAL OAuth (PKCE · Official API)"),
			Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_OAUTH_URL.Enum(),
			Description: proto.String("Sign in with your free developer.tidal.com app in your browser and paste the redirected URL or code"),
		}.Build())
	}
	if cfg.APIMode != "openapi" {
		methods = append(methods, pluginv1.AccountLoginMethod_builder{
			Id:          proto.String("device_code"),
			Name:        proto.String("Device Code (Legacy v1)"),
			Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_DEVICE_CODE.Enum(),
			Description: proto.String("Sign in in your browser using a short device code (for legacy Hi-Res/FLAC clients)"),
			Advanced:    proto.Bool(cfg.APIMode != "legacy"),
		}.Build())
	}
	methods = append(methods, pluginv1.AccountLoginMethod_builder{
		Id:          proto.String("token"),
		Name:        proto.String("Access Token (Manual)"),
		Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_TOKEN.Enum(),
		Description: proto.String("Paste an existing TIDAL OAuth access token"),
		Advanced:    proto.Bool(true),
	}.Build())

	return pluginv1.ListAccountProvidersResponse_builder{
		Providers: []*pluginv1.AccountProviderInfo{
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("tidal"),
				Name:           proto.String("TIDAL"),
				Description:    proto.String("Link your TIDAL account via official OAuth 2.1 PKCE (developer.tidal.com) for playlists, favorites, and mixes, or via device code for direct lossless FLAC playback."),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(true),
				Methods:        methods,
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) StartAccountLogin(ctx context.Context, req *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	if req.GetProvider() != "tidal" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	method := strings.TrimSpace(req.GetMethod())
	if method == "" {
		if p.config().APIMode == "legacy" {
			method = "device_code"
		} else {
			method = "oauth_pkce"
		}
	}
	switch method {
	case "oauth_pkce":
		cid, csec := p.oauthClient()
		if cid == "" {
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Configure your TIDAL OAuth Client ID from developer.tidal.com in plugin settings first."),
				}.Build(),
			}.Build(), nil
		}
		verifier, challenge, err := generatePKCE()
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "generate PKCE: %v", err).WithCause(err)
		}
		redirectURI := p.oaRedirectURI()
		scopes := p.oaScopes()
		stRaw, _ := json.Marshal(tidalPKCEState{
			Verifier:     verifier,
			RedirectURI:  redirectURI,
			ClientID:     cid,
			ClientSecret: csec,
			Scopes:       scopes,
		})
		q := url.Values{}
		q.Set("response_type", "code")
		q.Set("client_id", cid)
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", scopes)
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
		// Encode spaces as %20 (RFC 3986) for strict OAuth 2.1 servers.
		authURL := p.loginBase + "/authorize?" + strings.ReplaceAll(q.Encode(), "+", "%20")
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				State:  proto.String(string(stRaw)),
				Url: pluginv1.AccountLoginURL_builder{
					Url:          proto.String(authURL),
					Instructions: proto.String("Open TIDAL in your browser, approve access, then copy the full redirected address bar URL (or the code parameter) and paste it below."),
				}.Build(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("code"),
					Message:     proto.String("Redirect URL or Authorization Code"),
					Placeholder: proto.String("Paste the redirected URL or code=..."),
				}.Build(),
			}.Build(),
		}.Build(), nil

	case "device_code":
		cid, csec := p.oauthClient()
		if cid == "" {
			return pluginv1.StartAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("Configure TIDAL OAuth Client ID and Client Secret in plugin settings first, or use OAuth PKCE / manual Access Token."),
				}.Build(),
			}.Build(), nil
		}
		form := url.Values{
			"client_id": {cid},
			"scope":     {"r_usr w_usr w_sub"},
		}.Encode()
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.authBase+"/v1/oauth2/device_authorization", strings.NewReader(form))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := p.client().Do(httpReq)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "start TIDAL device login: %v", err).WithCause(err)
		}
		defer resp.Body.Close()
		var payload struct {
			DeviceCode              string `json:"deviceCode"`
			UserCode                string `json:"userCode"`
			VerificationURI         string `json:"verificationUri"`
			VerificationURIComplete string `json:"verificationUriComplete"`
			ExpiresIn               int32  `json:"expiresIn"`
			Interval                int32  `json:"interval"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&payload); err != nil || payload.DeviceCode == "" {
			return nil, connect.NewError(connect.CodeUnavailable, "TIDAL did not return a device code")
		}
		verifyURL := payload.VerificationURIComplete
		if verifyURL == "" {
			verifyURL = payload.VerificationURI
		}
		if verifyURL != "" && !strings.HasPrefix(verifyURL, "http") {
			verifyURL = "https://" + verifyURL
		}
		stRaw, _ := json.Marshal(tidalDeviceState{DeviceCode: payload.DeviceCode, ClientID: cid, ClientSecret: csec})
		interval := payload.Interval
		if interval <= 0 {
			interval = 3
		}
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(string(stRaw)),
				Message:     proto.String("Open the link in your browser and enter the code to authorize TIDAL."),
				PollAfterMs: proto.Int32(interval * 1000),
				DeviceCode: pluginv1.AccountLoginDeviceCode_builder{
					UserCode:        proto.String(payload.UserCode),
					VerificationUrl: proto.String(verifyURL),
					QrContent:       proto.String(verifyURL),
				}.Build(),
			}.Build(),
		}.Build(), nil

	case "token":
		return pluginv1.StartAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
				Prompt: pluginv1.AccountLoginPrompt_builder{
					Id:          proto.String("token"),
					Message:     proto.String("TIDAL OAuth Access Token"),
					Placeholder: proto.String("eyJhbGciOi..."),
					Secret:      proto.Bool(true),
				}.Build(),
			}.Build(),
		}.Build(), nil
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported TIDAL login method %q", req.GetMethod())
	}
}

func (p *plugin) PollAccountLogin(ctx context.Context, req *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	if req.GetProvider() != "tidal" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var st tidalDeviceState
	if err := json.Unmarshal([]byte(req.GetState()), &st); err != nil || st.DeviceCode == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid TIDAL device state token")
	}
	form := url.Values{
		"client_id":   {st.ClientID},
		"device_code": {st.DeviceCode},
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"scope":       {"r_usr w_usr w_sub"},
	}
	if st.ClientSecret != "" {
		form.Set("client_secret", st.ClientSecret)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.authBase+"/v1/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.client().Do(httpReq)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "poll TIDAL token: %v", err).WithCause(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var payload tidalTokenResponse
	_ = json.Unmarshal(raw, &payload)
	if payload.Error == "authorization_pending" || payload.Error == "slow_down" {
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
				State:       proto.String(req.GetState()),
				PollAfterMs: proto.Int32(3000),
				Message:     proto.String("Waiting for authorization on TIDAL..."),
			}.Build(),
		}.Build(), nil
	}
	if payload.AccessToken == "" {
		msg := payload.ErrorDesc
		if msg == "" {
			msg = payload.Error
		}
		if msg == "" {
			msg = "TIDAL authorization failed"
		}
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String(msg),
			}.Build(),
		}.Build(), nil
	}
	uid := ""
	if payload.User.UserID > 0 {
		uid = strconv.FormatInt(payload.User.UserID, 10)
	}
	name := strings.TrimSpace(payload.User.Username)
	if name == "" {
		name = "TIDAL User"
	}
	cc := strings.ToUpper(strings.TrimSpace(payload.User.CountryCode))
	if cc == "" {
		cc = p.config().CountryCode
	}
	exp := int64(0)
	if payload.ExpiresIn > 0 {
		exp = time.Now().Unix() + payload.ExpiresIn
	}
	cred := tidalCredential{
		Mode:         "legacy",
		AccessToken:  payload.AccessToken,
		RefreshToken: payload.RefreshToken,
		Scope:        payload.Scope,
		UserID:       uid,
		Username:     name,
		CountryCode:  cc,
		Tier:         "HiFi",
		ExpiresAt:    exp,
		ClientID:     st.ClientID,
		ClientSecret: st.ClientSecret,
	}
	credRaw, _ := json.Marshal(cred)
	var expTS *timestamppb.Timestamp
	if exp > 0 {
		expTS = timestamppb.New(time.Unix(exp, 0))
	}
	return pluginv1.PollAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
			Message: proto.String("Connected to TIDAL as " + name),
			Result: pluginv1.AccountCredentialResult_builder{
				CredentialJson: proto.String(string(credRaw)),
				ExpiresAt:      expTS,
				Renewable:      proto.Bool(cred.RefreshToken != ""),
				Profile: pluginv1.AccountProfile_builder{
					AccountId:   proto.String(uid),
					DisplayName: proto.String(name),
					Tier:        proto.String(cred.Tier),
					Subtitle:    proto.String("TIDAL · " + cc),
				}.Build(),
			}.Build(),
		}.Build(),
	}.Build(), nil
}

func tidalOpenAPIProfile(cred tidalCredential) *pluginv1.AccountProfile {
	name := strings.TrimSpace(cred.Username)
	if name == "" {
		name = "TIDAL User"
	}
	tier := strings.TrimSpace(cred.Tier)
	if tier == "" {
		tier = "OpenAPI v2"
	}
	cc := strings.ToUpper(strings.TrimSpace(cred.CountryCode))
	sub := "TIDAL OpenAPI"
	if cc != "" {
		sub = "TIDAL OpenAPI · " + cc
	}
	return pluginv1.AccountProfile_builder{
		AccountId:   proto.String(cred.UserID),
		DisplayName: proto.String(name),
		Tier:        proto.String(tier),
		Subtitle:    proto.String(sub),
	}.Build()
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	if req.GetProvider() != "tidal" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}

	if req.GetMethod() == "oauth_pkce" {
		var st tidalPKCEState
		if err := json.Unmarshal([]byte(req.GetState()), &st); err != nil || st.Verifier == "" || st.ClientID == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing TIDAL PKCE state")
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
		if st.ClientSecret != "" {
			form.Set("client_secret", st.ClientSecret)
		}
		tok, err := p.exchangeTokenForm(ctx, form, "", "")
		if err != nil {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String(err.Error()),
				}.Build(),
			}.Build(), nil
		}
		cred := tidalCredential{
			Mode:         "openapi",
			AccessToken:  tok.AccessToken,
			RefreshToken: tok.RefreshToken,
			Scope:        tok.Scope,
			CountryCode:  p.config().CountryCode,
			Tier:         "OpenAPI v2",
			ClientID:     st.ClientID,
			ClientSecret: st.ClientSecret,
		}
		if cred.Scope == "" {
			cred.Scope = st.Scopes
		}
		if tok.ExpiresIn > 0 {
			cred.ExpiresAt = time.Now().Unix() + tok.ExpiresIn
		}
		if uid, attr, _, uerr := p.oaFetchMe(ctx, cred.AccessToken); uerr == nil {
			cred.UserID = uid
			if n := attr.displayName(); n != "" {
				cred.Username = n
			}
			if cc := strings.ToUpper(strings.TrimSpace(attr.Country)); cc != "" {
				cred.CountryCode = cc
			}
			if attr.DeveloperAccessTier != "" {
				cred.Tier = attr.DeveloperAccessTier
			}
		} else if tok.User.UserID > 0 {
			cred.UserID = strconv.FormatInt(tok.User.UserID, 10)
			if tok.User.Username != "" {
				cred.Username = tok.User.Username
			}
			if tok.User.CountryCode != "" {
				cred.CountryCode = strings.ToUpper(tok.User.CountryCode)
			}
		}
		if cred.Username == "" {
			cred.Username = "TIDAL User"
		}
		credRaw, _ := json.Marshal(cred)
		resBuilder := pluginv1.AccountCredentialResult_builder{
			CredentialJson: proto.String(string(credRaw)),
			Renewable:      proto.Bool(cred.RefreshToken != ""),
			Profile:        tidalOpenAPIProfile(cred),
		}
		if cred.ExpiresAt > 0 {
			resBuilder.ExpiresAt = timestamppb.New(time.Unix(cred.ExpiresAt, 0))
		}
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
				Message: proto.String("Connected to TIDAL as " + cred.Username),
				Result:  resBuilder.Build(),
			}.Build(),
		}.Build(), nil
	}

	raw := strings.TrimSpace(req.GetValue())
	if raw == "" {
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String("Access token cannot be empty"),
			}.Build(),
		}.Build(), nil
	}
	cred := tidalCredential{CountryCode: p.config().CountryCode}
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
		cred.AccessToken = strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))
	}

	apiMode := p.config().APIMode
	if apiMode == "openapi" || (apiMode == "auto" && cred.Mode != "legacy") {
		if uid, attr, _, err := p.oaFetchMe(ctx, cred.AccessToken); err == nil {
			cred.Mode = "openapi"
			cred.UserID = uid
			cred.Username = attr.displayName()
			if cred.Username == "" {
				cred.Username = "TIDAL User"
			}
			if cc := strings.ToUpper(strings.TrimSpace(attr.Country)); cc != "" {
				cred.CountryCode = cc
			}
			cred.Tier = "OpenAPI v2"
			if attr.DeveloperAccessTier != "" {
				cred.Tier = attr.DeveloperAccessTier
			}
			credRaw, _ := json.Marshal(cred)
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
					Message: proto.String("Connected to TIDAL as " + cred.Username),
					Result: pluginv1.AccountCredentialResult_builder{
						CredentialJson: proto.String(string(credRaw)),
						Renewable:      proto.Bool(cred.RefreshToken != ""),
						Profile:        tidalOpenAPIProfile(cred),
					}.Build(),
				}.Build(),
			}.Build(), nil
		} else if apiMode == "openapi" {
			return pluginv1.AnswerAccountLoginResponse_builder{
				Step: pluginv1.AccountLoginStep_builder{
					Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
					Error:  proto.String("TIDAL OpenAPI rejected this access token"),
				}.Build(),
			}.Build(), nil
		}
	}

	var sess struct {
		UserID      int64  `json:"userId"`
		CountryCode string `json:"countryCode"`
	}
	if _, err := p.apiDo(ctx, http.MethodGet, "/v1/sessions", cred, nil, "", &sess); err != nil {
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String("TIDAL rejected this access token"),
			}.Build(),
		}.Build(), nil
	}
	cred.Mode = "legacy"
	if sess.UserID > 0 {
		cred.UserID = strconv.FormatInt(sess.UserID, 10)
	}
	if sess.CountryCode != "" {
		cred.CountryCode = strings.ToUpper(sess.CountryCode)
	}
	cred.Username = "TIDAL User"
	cred.Tier = "HiFi"
	credRaw, _ := json.Marshal(cred)
	return pluginv1.AnswerAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
			Message: proto.String("Connected to TIDAL"),
			Result: pluginv1.AccountCredentialResult_builder{
				CredentialJson: proto.String(string(credRaw)),
				Profile: pluginv1.AccountProfile_builder{
					AccountId:   proto.String(cred.UserID),
					DisplayName: proto.String(cred.Username),
					Tier:        proto.String(cred.Tier),
					Subtitle:    proto.String("TIDAL · " + cred.CountryCode),
				}.Build(),
			}.Build(),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) VerifyAccount(ctx context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	if req.GetProvider() != "tidal" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred tidalCredential
	if req.GetCredentialJson() == "" || json.Unmarshal([]byte(req.GetCredentialJson()), &cred) != nil || cred.AccessToken == "" {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED.Enum(),
			Message: proto.String("Not linked"),
		}.Build(), nil
	}
	if p.useOpenAPI(cred, true) {
		var refreshedJSON string
		if cred.ExpiresAt > 0 && time.Now().Unix() >= cred.ExpiresAt-60 && cred.RefreshToken != "" {
			if next, err := p.oaRefreshCred(ctx, cred); err == nil {
				cred = next
				if b, err := json.Marshal(cred); err == nil {
					refreshedJSON = string(b)
				}
			}
		}
		uid, attr, status, err := p.oaFetchMe(ctx, cred.AccessToken)
		if err != nil && status == http.StatusUnauthorized && cred.RefreshToken != "" {
			if next, rerr := p.oaRefreshCred(ctx, cred); rerr == nil {
				cred = next
				uid, attr, status, err = p.oaFetchMe(ctx, cred.AccessToken)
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
					Message: proto.String("TIDAL session expired — sign in again"),
				}.Build(), nil
			}
			return nil, connect.Errorf(connect.CodeUnavailable, "verify TIDAL OpenAPI session: %v", err).WithCause(err)
		}
		if uid != "" {
			cred.UserID = uid
		}
		if n := attr.displayName(); n != "" {
			cred.Username = n
		}
		if cc := strings.ToUpper(strings.TrimSpace(attr.Country)); cc != "" {
			cred.CountryCode = cc
		}
		b := pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
			Message: proto.String("Connected"),
			Profile: tidalOpenAPIProfile(cred),
		}
		if refreshedJSON != "" {
			b.RefreshedCredentialJson = proto.String(refreshedJSON)
		}
		if cred.ExpiresAt > 0 {
			b.ExpiresAt = timestamppb.New(time.Unix(cred.ExpiresAt, 0))
		}
		return b.Build(), nil
	}

	var sess struct {
		UserID      int64  `json:"userId"`
		CountryCode string `json:"countryCode"`
	}
	if _, err := p.apiDo(ctx, http.MethodGet, "/v1/sessions", cred, nil, "", &sess); err != nil {
		if connect.CodeOf(err) == connect.CodeUnauthenticated {
			return pluginv1.VerifyAccountResponse_builder{
				Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED.Enum(),
				Message: proto.String("TIDAL session expired — sign in again"),
			}.Build(), nil
		}
		return nil, connect.Errorf(connect.CodeUnavailable, "verify TIDAL session: %v", err).WithCause(err)
	}
	name := cred.Username
	if name == "" {
		name = "TIDAL User"
	}
	return pluginv1.VerifyAccountResponse_builder{
		Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
		Message: proto.String("Connected"),
		Profile: pluginv1.AccountProfile_builder{
			AccountId:   proto.String(cred.UserID),
			DisplayName: proto.String(name),
			Tier:        proto.String(cred.Tier),
			Subtitle:    proto.String("TIDAL · " + cred.CountryCode),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) RefreshAccount(ctx context.Context, req *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	if req.GetProvider() != "tidal" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred tidalCredential
	if err := json.Unmarshal([]byte(req.GetCredentialJson()), &cred); err != nil || cred.RefreshToken == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "no TIDAL refresh token available")
	}
	if p.useOpenAPI(cred, true) {
		next, err := p.oaRefreshCred(ctx, cred)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnauthenticated, "refresh TIDAL token: %v", err).WithCause(err)
		}
		if uid, attr, _, uerr := p.oaFetchMe(ctx, next.AccessToken); uerr == nil {
			next.UserID = uid
			if n := attr.displayName(); n != "" {
				next.Username = n
			}
			if cc := strings.ToUpper(strings.TrimSpace(attr.Country)); cc != "" {
				next.CountryCode = cc
			}
		}
		raw, _ := json.Marshal(next)
		var expTS *timestamppb.Timestamp
		if next.ExpiresAt > 0 {
			expTS = timestamppb.New(time.Unix(next.ExpiresAt, 0))
		}
		return pluginv1.RefreshAccountResponse_builder{
			CredentialJson: proto.String(string(raw)),
			ExpiresAt:      expTS,
			Profile:        tidalOpenAPIProfile(next),
		}.Build(), nil
	}

	cid, csec := cred.ClientID, cred.ClientSecret
	if cid == "" {
		cid, csec = p.oauthClient()
	}
	form := url.Values{
		"client_id":     {cid},
		"refresh_token": {cred.RefreshToken},
		"grant_type":    {"refresh_token"},
		"scope":         {"r_usr w_usr w_sub"},
	}
	if csec != "" {
		form.Set("client_secret", csec)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.authBase+"/v1/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.client().Do(httpReq)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "refresh TIDAL token: %v", err).WithCause(err)
	}
	defer resp.Body.Close()
	var payload tidalTokenResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&payload); err != nil || payload.AccessToken == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "TIDAL token refresh rejected")
	}
	cred.AccessToken = payload.AccessToken
	if payload.RefreshToken != "" {
		cred.RefreshToken = payload.RefreshToken
	}
	if payload.ExpiresIn > 0 {
		cred.ExpiresAt = time.Now().Unix() + payload.ExpiresIn
	}
	raw, _ := json.Marshal(cred)
	var expTS *timestamppb.Timestamp
	if cred.ExpiresAt > 0 {
		expTS = timestamppb.New(time.Unix(cred.ExpiresAt, 0))
	}
	return pluginv1.RefreshAccountResponse_builder{
		CredentialJson: proto.String(string(raw)),
		ExpiresAt:      expTS,
		Profile: pluginv1.AccountProfile_builder{
			AccountId:   proto.String(cred.UserID),
			DisplayName: proto.String(cred.Username),
			Tier:        proto.String(cred.Tier),
			Subtitle:    proto.String("TIDAL · " + cred.CountryCode),
		}.Build(),
	}.Build(), nil
}

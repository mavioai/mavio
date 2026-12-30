// Command music-spotify is the Spotify Web API WASM plugin providing personal
// playlists, library sync, new releases, and catalog discovery. Playback is
// intentionally routed via Mavio's cross-source resolver (local lossless or
// streaming platforms) rather than DRM-encrypted direct playback.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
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

const defaultSpotifyRedirectURI = "http://127.0.0.1:8686/spotify/callback"

func init() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMusicPlatformServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAccountLinkServiceHandler(guest.Server(), p)
}

type config struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RedirectURI  string `json:"redirect_uri"`
	Market       string `json:"market"`
}

type plugin struct {
	mu           sync.RWMutex
	cfg          config
	httpClient   *http.Client
	accountsBase string
	apiBase      string
	credOverride *spotifyCredential

	appTokMu  sync.Mutex
	appToken  string
	appExpiry time.Time
}

func newPlugin() *plugin {
	return &plugin{
		cfg:          config{Market: "US", RedirectURI: defaultSpotifyRedirectURI},
		accountsBase: "https://accounts.spotify.com",
		apiBase:      "https://api.spotify.com",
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
	cfg.Market = strings.ToUpper(strings.TrimSpace(cfg.Market))
	if cfg.Market == "" {
		cfg.Market = "US"
	}
	if strings.TrimSpace(cfg.RedirectURI) == "" {
		cfg.RedirectURI = defaultSpotifyRedirectURI
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
	p.appTokMu.Lock()
	p.appToken = ""
	p.appExpiry = time.Time{}
	p.appTokMu.Unlock()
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

func (p *plugin) market() string {
	m := strings.ToUpper(strings.TrimSpace(p.config().Market))
	if m == "" {
		return "US"
	}
	return m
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
// Token Resolution & Spotify Web API Helpers
// ============================================================================

func (p *plugin) appAccessToken(ctx context.Context) (string, error) {
	cfg := p.config()
	if strings.TrimSpace(cfg.ClientID) == "" || strings.TrimSpace(cfg.ClientSecret) == "" {
		return "", nil
	}
	p.appTokMu.Lock()
	if p.appToken != "" && time.Now().Before(p.appExpiry) {
		tok := p.appToken
		p.appTokMu.Unlock()
		return tok, nil
	}
	p.appTokMu.Unlock()

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", strings.TrimSpace(cfg.ClientID))
	form.Set("client_secret", strings.TrimSpace(cfg.ClientSecret))
	tokResp, err := p.exchangeToken(ctx, form)
	if err != nil {
		return "", err
	}
	exp := time.Duration(max(tokResp.ExpiresIn-60, 60)) * time.Second
	p.appTokMu.Lock()
	p.appToken = tokResp.AccessToken
	p.appExpiry = time.Now().Add(exp)
	p.appTokMu.Unlock()
	return tokResp.AccessToken, nil
}

// resolveToken returns the bearer token to use and whether it is a user token.
func (p *plugin) resolveToken(ctx context.Context, requireUser bool) (token string, userCred spotifyCredential, isUser bool, err error) {
	if cred, ok := p.resolvedUserCred(ctx); ok {
		if cred.ExpiresAt > 0 && time.Now().Unix() >= cred.ExpiresAt-60 && cred.RefreshToken != "" {
			if next, rerr := p.refreshSpotifyCred(ctx, cred); rerr == nil {
				cred = next
			}
		}
		return cred.AccessToken, cred, true, nil
	}
	if requireUser {
		return "", spotifyCredential{}, false, connect.NewError(connect.CodeUnauthenticated, "Spotify account not linked")
	}
	appTok, err := p.appAccessToken(ctx)
	if err != nil {
		return "", spotifyCredential{}, false, err
	}
	return appTok, spotifyCredential{}, false, nil
}

func (p *plugin) apiDo(ctx context.Context, method, path string, body any, requireUser bool, out any) error {
	tok, cred, isUser, err := p.resolveToken(ctx, requireUser)
	if err != nil {
		return err
	}
	if tok == "" {
		return connect.NewError(connect.CodeUnauthenticated, "Spotify credentials not configured")
	}
	var payload []byte
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	doOnce := func(bearer string) (int, []byte, error) {
		fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var rdr io.Reader
		if len(payload) > 0 {
			rdr = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(fctx, method, p.apiBase+path, rdr)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		if len(payload) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := p.client().Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return resp.StatusCode, raw, nil
	}
	status, raw, err := doOnce(tok)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized && isUser && cred.RefreshToken != "" {
		if next, rerr := p.refreshSpotifyCred(ctx, cred); rerr == nil {
			status, raw, err = doOnce(next.AccessToken)
			if err != nil {
				return err
			}
		}
	}
	if status == http.StatusUnauthorized {
		return connect.NewError(connect.CodeUnauthenticated, "Spotify access token expired or unauthorized")
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("spotify %s %s HTTP %d: %s", method, path, status, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

// ============================================================================
// Spotify JSON Models & Converters
// ============================================================================

type spImage struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type spArtist struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Images []spImage `json:"images"`
	Genres []string  `json:"genres"`
}

type spAlbum struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Images      []spImage  `json:"images"`
	Artists     []spArtist `json:"artists"`
	ReleaseDate string     `json:"release_date"`
	TotalTracks int32      `json:"total_tracks"`
}

type spTrack struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Artists     []spArtist `json:"artists"`
	Album       *spAlbum   `json:"album"`
	DurationMs  int64      `json:"duration_ms"`
	IsPlayable  *bool      `json:"is_playable"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
}

type spPlaylist struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Images      []spImage `json:"images"`
	Owner       struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"owner"`
	Tracks struct {
		Total int32 `json:"total"`
	} `json:"tracks"`
}

func bestImage(imgs []spImage) string {
	if len(imgs) == 0 {
		return ""
	}
	return imgs[0].URL
}

func toArtistRefs(arts []spArtist) []*pluginv1.MusicArtistRef {
	out := make([]*pluginv1.MusicArtistRef, 0, len(arts))
	for _, a := range arts {
		if a.Name == "" {
			continue
		}
		out = append(out, pluginv1.MusicArtistRef_builder{
			Id:       proto.String(a.ID),
			Name:     proto.String(a.Name),
			ImageUrl: proto.String(bestImage(a.Images)),
		}.Build())
	}
	return out
}

func toAlbumRef(a *spAlbum) *pluginv1.MusicAlbumRef {
	if a == nil || a.ID == "" {
		return nil
	}
	return pluginv1.MusicAlbumRef_builder{
		Id:         proto.String(a.ID),
		Name:       proto.String(a.Name),
		ImageUrl:   proto.String(bestImage(a.Images)),
		Artists:    toArtistRefs(a.Artists),
		Released:   proto.String(a.ReleaseDate),
		TrackCount: proto.Int32(a.TotalTracks),
	}.Build()
}

func toMusicTrack(t spTrack, fallbackAlb *spAlbum) *pluginv1.MusicTrack {
	if t.ID == "" || t.Name == "" {
		return nil
	}
	alb := t.Album
	if alb == nil {
		alb = fallbackAlb
	}
	cov := ""
	year := 0
	if alb != nil {
		cov = bestImage(alb.Images)
		year = parseYear(alb.ReleaseDate)
	}
	unavail := t.IsPlayable != nil && !*t.IsPlayable
	return pluginv1.MusicTrack_builder{
		Id:          proto.String(t.ID),
		Title:       proto.String(t.Name),
		Artists:     toArtistRefs(t.Artists),
		Album:       toAlbumRef(alb),
		DurationMs:  proto.Int64(t.DurationMs),
		CoverUrl:    proto.String(cov),
		Year:        proto.Int32(int32(year)),
		Unavailable: proto.Bool(unavail),
	}.Build()
}

func toPlaylistRef(pl spPlaylist, meID string) *pluginv1.MusicPlaylistRef {
	owner := strings.TrimSpace(pl.Owner.DisplayName)
	if owner == "" {
		owner = pl.Owner.ID
	}
	mine := meID != "" && pl.Owner.ID == meID
	return pluginv1.MusicPlaylistRef_builder{
		Id:          proto.String(pl.ID),
		Name:        proto.String(pl.Name),
		ImageUrl:    proto.String(bestImage(pl.Images)),
		Description: proto.String(pl.Description),
		Owner:       proto.String(owner),
		TrackCount:  proto.Int32(pl.Tracks.Total),
		Mine:        proto.Bool(mine),
		Saved:       proto.Bool(!mine && meID != ""),
	}.Build()
}

// ============================================================================
// DiscoveryProviderService
// ============================================================================

func (p *plugin) ListCatalogs(_ context.Context, _ *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{
		Catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{
				Id:         proto.String("spotify_new_releases"),
				Name:       proto.String("New Releases (Spotify)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_UPCOMING.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM},
			}.Build(),
			pluginv1.Catalog_builder{
				Id:         proto.String("spotify_top_tracks"),
				Name:       proto.String("Your Top Tracks (Spotify)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_TRENDING.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	switch req.GetCatalog() {
	case "spotify_new_releases":
		albs, err := p.fetchNewReleases(ctx, 25)
		if err != nil {
			return &pluginv1.DiscoverResponse{}, nil
		}
		titles := make([]*pluginv1.DiscoveredTitle, 0, len(albs))
		for i, a := range albs {
			name := a.Name
			if len(a.Artists) > 0 && a.Artists[0].Name != "" {
				name = a.Artists[0].Name + " - " + a.Name
			}
			titles = append(titles, pluginv1.DiscoveredTitle_builder{
				MediaKind:    pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM.Enum(),
				Name:         proto.String(name),
				PremiereDate: proto.String(a.ReleaseDate),
				Year:         proto.Int32(int32(parseYear(a.ReleaseDate))),
				ExternalIds:  map[string]string{"spotify": a.ID},
				PosterUrl:    proto.String(bestImage(a.Images)),
				Popularity:   proto.Float64(float64(100 - i)),
			}.Build())
		}
		return pluginv1.DiscoverResponse_builder{
			Titles:       titles,
			Page:         proto.Int32(1),
			TotalPages:   proto.Int32(1),
			TotalResults: proto.Int32(int32(len(titles))),
		}.Build(), nil

	case "spotify_top_tracks":
		tracks, err := p.fetchTopTracks(ctx, 25)
		if err != nil {
			return &pluginv1.DiscoverResponse{}, nil
		}
		titles := make([]*pluginv1.DiscoveredTitle, 0, len(tracks))
		for i, t := range tracks {
			name := t.Name
			if len(t.Artists) > 0 && t.Artists[0].Name != "" {
				name = t.Artists[0].Name + " - " + t.Name
			}
			ids := map[string]string{"spotify": t.ID}
			if t.ExternalIDs.ISRC != "" {
				ids["isrc"] = t.ExternalIDs.ISRC
			}
			cov, rel := "", ""
			if t.Album != nil {
				cov = bestImage(t.Album.Images)
				rel = t.Album.ReleaseDate
			}
			titles = append(titles, pluginv1.DiscoveredTitle_builder{
				MediaKind:    pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:         proto.String(name),
				PremiereDate: proto.String(rel),
				Year:         proto.Int32(int32(parseYear(rel))),
				ExternalIds:  ids,
				PosterUrl:    proto.String(cov),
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
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	var payload struct {
		Albums struct {
			Items []spAlbum `json:"items"`
		} `json:"albums"`
	}
	path := "/v1/search?type=album&limit=20&market=" + url.QueryEscape(p.market()) + "&q=" + url.QueryEscape(q)
	if err := p.apiDo(ctx, http.MethodGet, path, nil, false, &payload); err != nil {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(payload.Albums.Items))
	for _, a := range payload.Albums.Items {
		name := a.Name
		if len(a.Artists) > 0 && a.Artists[0].Name != "" {
			name = a.Artists[0].Name + " - " + a.Name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:    pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM.Enum(),
			Name:         proto.String(name),
			PremiereDate: proto.String(a.ReleaseDate),
			Year:         proto.Int32(int32(parseYear(a.ReleaseDate))),
			ExternalIds:  map[string]string{"spotify": a.ID},
			PosterUrl:    proto.String(bestImage(a.Images)),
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

// ============================================================================
// MusicPlatformService (Catalog & Library Sync; Stream=false)
// ============================================================================

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			DailyPicks:      proto.Bool(false),
			Browse:          proto.Bool(true),
			SearchKinds:     []string{"tracks", "albums", "artists", "playlists"},
			Album:           proto.Bool(true),
			Artist:          proto.Bool(true),
			Playlist:        proto.Bool(true),
			UserLibrary:     proto.Bool(true),
			Stations:        proto.Bool(false),
			Comments:        proto.Bool(false),
			LikeTrack:       proto.Bool(true),
			SaveAlbum:       proto.Bool(true),
			FollowArtist:    proto.Bool(true),
			SavePlaylist:    proto.Bool(true),
			ManagePlaylists: proto.Bool(true),
			PostComment:     proto.Bool(false),
			LikeComment:     proto.Bool(false),
			Stream:          proto.Bool(false),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) fetchNewReleases(ctx context.Context, limit int) ([]spAlbum, error) {
	var payload struct {
		Albums struct {
			Items []spAlbum `json:"items"`
		} `json:"albums"`
	}
	path := fmt.Sprintf("/v1/browse/new-releases?country=%s&limit=%d", url.QueryEscape(p.market()), limit)
	if err := p.apiDo(ctx, http.MethodGet, path, nil, false, &payload); err != nil {
		return nil, err
	}
	return payload.Albums.Items, nil
}

func (p *plugin) fetchTopTracks(ctx context.Context, limit int) ([]spTrack, error) {
	var payload struct {
		Items []spTrack `json:"items"`
	}
	path := fmt.Sprintf("/v1/me/top/tracks?time_range=short_term&limit=%d", limit)
	if err := p.apiDo(ctx, http.MethodGet, path, nil, true, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (p *plugin) fetchMyPlaylists(ctx context.Context, limit int) ([]spPlaylist, error) {
	var payload struct {
		Items []spPlaylist `json:"items"`
	}
	path := fmt.Sprintf("/v1/me/playlists?limit=%d", limit)
	if err := p.apiDo(ctx, http.MethodGet, path, nil, true, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (p *plugin) fetchRecentlyPlayed(ctx context.Context, limit int) ([]spTrack, error) {
	var payload struct {
		Items []struct {
			Track spTrack `json:"track"`
		} `json:"items"`
	}
	path := fmt.Sprintf("/v1/me/player/recently-played?limit=%d", limit)
	if err := p.apiDo(ctx, http.MethodGet, path, nil, true, &payload); err != nil {
		return nil, err
	}
	out := make([]spTrack, 0, len(payload.Items))
	for _, it := range payload.Items {
		if it.Track.ID != "" {
			out = append(out, it.Track)
		}
	}
	return out, nil
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	tok, cred, isUser, err := p.resolveToken(ctx, false)
	if err != nil || tok == "" {
		return &pluginv1.GetMusicHomeResponse{}, nil
	}

	var sections []*pluginv1.MusicSection
	var leadCover string

	if isUser {
		if pls, err := p.fetchMyPlaylists(ctx, 16); err == nil && len(pls) > 0 {
			refs := make([]*pluginv1.MusicPlaylistRef, 0, len(pls))
			for _, pl := range pls {
				if pl.ID == "" {
					continue
				}
				refs = append(refs, toPlaylistRef(pl, cred.UserID))
			}
			if len(refs) > 0 {
				if leadCover == "" {
					leadCover = refs[0].GetImageUrl()
				}
				title := "Spotify Playlists"
				if zh {
					title = "Spotify 我的歌单与发现"
				}
				sections = append(sections, pluginv1.MusicSection_builder{
					Id:        proto.String("spotify_playlists"),
					Title:     proto.String(title),
					Kind:      proto.String("playlists"),
					Playlists: refs,
				}.Build())
			}
		}

		if top, err := p.fetchTopTracks(ctx, 15); err == nil && len(top) > 0 {
			tracks := make([]*pluginv1.MusicTrack, 0, len(top))
			for _, t := range top {
				if mt := toMusicTrack(t, nil); mt != nil {
					tracks = append(tracks, mt)
				}
			}
			if len(tracks) > 0 {
				if leadCover == "" {
					leadCover = tracks[0].GetCoverUrl()
				}
				title := "Your Spotify Top Tracks"
				if zh {
					title = "Spotify 近期常听"
				}
				sections = append(sections, pluginv1.MusicSection_builder{
					Id:       proto.String("spotify_top_tracks"),
					Title:    proto.String(title),
					Kind:     proto.String("tracks"),
					Tracks:   tracks,
					MorePage: proto.String("top_tracks"),
				}.Build())
			}
		}
	}

	if albs, err := p.fetchNewReleases(ctx, 16); err == nil && len(albs) > 0 {
		refs := make([]*pluginv1.MusicAlbumRef, 0, len(albs))
		for i := range albs {
			if ref := toAlbumRef(&albs[i]); ref != nil {
				refs = append(refs, ref)
			}
		}
		if len(refs) > 0 {
			if leadCover == "" {
				leadCover = refs[0].GetImageUrl()
			}
			title := "Spotify New Releases"
			if zh {
				title = "Spotify 新碟上架"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:       proto.String("spotify_new_releases"),
				Title:    proto.String(title),
				Kind:     proto.String("albums"),
				Albums:   refs,
				MorePage: proto.String("new_releases"),
			}.Build())
		}
	}

	if len(sections) > 0 {
		chTitle, nrTitle, nrSub := "Spotify Explore", "New Releases", "Fresh albums on Spotify"
		if zh {
			chTitle, nrTitle, nrSub = "Spotify 精选频道", "新碟发行", "Spotify 最新上架专辑"
		}
		links := []*pluginv1.MusicLink{
			pluginv1.MusicLink_builder{Title: proto.String(nrTitle), Subtitle: proto.String(nrSub), ImageUrl: proto.String(leadCover), Page: proto.String("new_releases")}.Build(),
		}
		if isUser {
			ttTitle, ttSub, rpTitle, rpSub := "Top Tracks", "Your most-played tracks on Spotify", "Recently Played", "Your recent Spotify listening history"
			if zh {
				ttTitle, ttSub, rpTitle, rpSub = "近期最爱", "你在 Spotify 播放最多的单曲", "最近播放", "你的 Spotify 最近收听记录"
			}
			links = append(links,
				pluginv1.MusicLink_builder{Title: proto.String(ttTitle), Subtitle: proto.String(ttSub), ImageUrl: proto.String(leadCover), Page: proto.String("top_tracks")}.Build(),
				pluginv1.MusicLink_builder{Title: proto.String(rpTitle), Subtitle: proto.String(rpSub), ImageUrl: proto.String(leadCover), Page: proto.String("recently_played")}.Build(),
			)
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:    proto.String("spotify_channels"),
			Title: proto.String(chTitle),
			Kind:  proto.String("links"),
			Links: links,
		}.Build())
	}

	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) GetMusicBrowse(ctx context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	switch strings.TrimSpace(req.GetPage()) {
	case "new_releases":
		albs, err := p.fetchNewReleases(ctx, 30)
		if err != nil {
			return nil, err
		}
		refs := make([]*pluginv1.MusicAlbumRef, 0, len(albs))
		for i := range albs {
			if ref := toAlbumRef(&albs[i]); ref != nil {
				refs = append(refs, ref)
			}
		}
		title := "Spotify New Releases"
		if zh {
			title = "Spotify 新碟上架"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("spotify_browse_new"), Title: proto.String(title), Kind: proto.String("albums"), Albums: refs}.Build(),
			},
		}.Build(), nil

	case "top_tracks":
		top, err := p.fetchTopTracks(ctx, 30)
		if err != nil {
			return nil, err
		}
		tracks := make([]*pluginv1.MusicTrack, 0, len(top))
		for _, t := range top {
			if mt := toMusicTrack(t, nil); mt != nil {
				tracks = append(tracks, mt)
			}
		}
		title := "Your Spotify Top Tracks"
		if zh {
			title = "Spotify 近期最爱"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("spotify_browse_top"), Title: proto.String(title), Kind: proto.String("tracks"), Tracks: tracks}.Build(),
			},
		}.Build(), nil

	case "recently_played":
		recent, err := p.fetchRecentlyPlayed(ctx, 30)
		if err != nil {
			return nil, err
		}
		tracks := make([]*pluginv1.MusicTrack, 0, len(recent))
		for _, t := range recent {
			if mt := toMusicTrack(t, nil); mt != nil {
				tracks = append(tracks, mt)
			}
		}
		title := "Spotify Recently Played"
		if zh {
			title = "Spotify 最近播放"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("spotify_browse_recent"), Title: proto.String(title), Kind: proto.String("tracks"), Tracks: tracks}.Build(),
			},
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown browse page %q", req.GetPage())
	}
}

func (p *plugin) SearchMusicPlatform(ctx context.Context, req *pluginv1.SearchMusicPlatformRequest) (*pluginv1.SearchMusicPlatformResponse, error) {
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	kind := strings.ToLower(strings.TrimSpace(req.GetKind()))
	var types []string
	switch kind {
	case "tracks":
		types = []string{"track"}
	case "albums":
		types = []string{"album"}
	case "artists":
		types = []string{"artist"}
	case "playlists":
		types = []string{"playlist"}
	default:
		types = []string{"track", "album", "artist", "playlist"}
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 30 {
		limit = 15
	}
	offset := max(int(req.GetOffset()), 0)
	path := fmt.Sprintf("/v1/search?q=%s&type=%s&market=%s&limit=%d&offset=%d",
		url.QueryEscape(q), strings.Join(types, ","), url.QueryEscape(p.market()), limit, offset)
	var payload struct {
		Tracks struct {
			Items []spTrack `json:"items"`
			Next  string    `json:"next"`
		} `json:"tracks"`
		Albums struct {
			Items []spAlbum `json:"items"`
			Next  string    `json:"next"`
		} `json:"albums"`
		Artists struct {
			Items []spArtist `json:"items"`
			Next  string     `json:"next"`
		} `json:"artists"`
		Playlists struct {
			Items []*spPlaylist `json:"items"`
			Next  string        `json:"next"`
		} `json:"playlists"`
	}
	if err := p.apiDo(ctx, http.MethodGet, path, nil, false, &payload); err != nil {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	b := pluginv1.SearchMusicPlatformResponse_builder{
		HasMore: proto.Bool(payload.Tracks.Next != "" || payload.Albums.Next != "" || payload.Artists.Next != "" || payload.Playlists.Next != ""),
	}
	for _, t := range payload.Tracks.Items {
		if mt := toMusicTrack(t, nil); mt != nil {
			b.Tracks = append(b.Tracks, mt)
		}
	}
	for i := range payload.Albums.Items {
		if ref := toAlbumRef(&payload.Albums.Items[i]); ref != nil {
			b.Albums = append(b.Albums, ref)
		}
	}
	b.Artists = toArtistRefs(payload.Artists.Items)
	for _, pl := range payload.Playlists.Items {
		if pl != nil && pl.ID != "" {
			b.Playlists = append(b.Playlists, toPlaylistRef(*pl, ""))
		}
	}
	return b.Build(), nil
}

func (p *plugin) GetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	id := strings.TrimSpace(req.GetAlbumId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing album_id")
	}
	var payload struct {
		spAlbum
		Tracks struct {
			Items []spTrack `json:"items"`
		} `json:"tracks"`
	}
	path := fmt.Sprintf("/v1/albums/%s?market=%s", url.PathEscape(id), url.QueryEscape(p.market()))
	if err := p.apiDo(ctx, http.MethodGet, path, nil, false, &payload); err != nil {
		return nil, err
	}
	alb := toAlbumRef(&payload.spAlbum)
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Tracks.Items))
	for _, t := range payload.Tracks.Items {
		if mt := toMusicTrack(t, &payload.spAlbum); mt != nil {
			tracks = append(tracks, mt)
		}
	}
	return pluginv1.GetMusicAlbumResponse_builder{Album: alb, Tracks: tracks}.Build(), nil
}

func (p *plugin) GetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	id := strings.TrimSpace(req.GetArtistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing artist_id")
	}
	var art spArtist
	if err := p.apiDo(ctx, http.MethodGet, "/v1/artists/"+url.PathEscape(id), nil, false, &art); err != nil {
		return nil, err
	}
	var topPayload struct {
		Tracks []spTrack `json:"tracks"`
	}
	_ = p.apiDo(ctx, http.MethodGet, fmt.Sprintf("/v1/artists/%s/top-tracks?market=%s", url.PathEscape(id), url.QueryEscape(p.market())), nil, false, &topPayload)
	var albPayload struct {
		Items []spAlbum `json:"items"`
	}
	_ = p.apiDo(ctx, http.MethodGet, fmt.Sprintf("/v1/artists/%s/albums?include_groups=album,single&market=%s&limit=25", url.PathEscape(id), url.QueryEscape(p.market())), nil, false, &albPayload)

	tracks := make([]*pluginv1.MusicTrack, 0, len(topPayload.Tracks))
	for _, t := range topPayload.Tracks {
		if mt := toMusicTrack(t, nil); mt != nil {
			tracks = append(tracks, mt)
		}
	}
	albums := make([]*pluginv1.MusicAlbumRef, 0, len(albPayload.Items))
	for i := range albPayload.Items {
		if ref := toAlbumRef(&albPayload.Items[i]); ref != nil {
			albums = append(albums, ref)
		}
	}
	return pluginv1.GetMusicArtistResponse_builder{
		Artist: pluginv1.MusicArtistRef_builder{
			Id:       proto.String(art.ID),
			Name:     proto.String(art.Name),
			ImageUrl: proto.String(bestImage(art.Images)),
		}.Build(),
		Tracks: tracks,
		Albums: albums,
	}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	id := strings.TrimSpace(req.GetPlaylistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
	}
	var payload struct {
		spPlaylist
		Tracks struct {
			Total int32 `json:"total"`
			Items []struct {
				Track *spTrack `json:"track"`
			} `json:"items"`
		} `json:"tracks"`
	}
	path := fmt.Sprintf("/v1/playlists/%s?market=%s", url.PathEscape(id), url.QueryEscape(p.market()))
	if err := p.apiDo(ctx, http.MethodGet, path, nil, false, &payload); err != nil {
		return nil, err
	}
	payload.spPlaylist.Tracks.Total = payload.Tracks.Total
	cred, _ := p.resolvedUserCred(ctx)
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Tracks.Items))
	for _, item := range payload.Tracks.Items {
		if item.Track == nil {
			continue
		}
		if mt := toMusicTrack(*item.Track, nil); mt != nil {
			tracks = append(tracks, mt)
		}
	}
	return pluginv1.GetMusicPlaylistResponse_builder{
		Playlist: toPlaylistRef(payload.spPlaylist, cred.UserID),
		Tracks:   tracks,
	}.Build(), nil
}

func (p *plugin) GetMusicUserLibrary(ctx context.Context, _ *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	cred, ok := p.resolvedUserCred(ctx)
	if !ok {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
	}
	meID := cred.UserID
	if meID == "" {
		if me, _, err := p.fetchMe(ctx, cred.AccessToken); err == nil {
			meID = me.ID
		}
	}
	b := pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(true)}

	var savedTracks struct {
		Items []struct {
			Track spTrack `json:"track"`
		} `json:"items"`
	}
	if err := p.apiDo(ctx, http.MethodGet, "/v1/me/tracks?limit=50", nil, true, &savedTracks); err == nil {
		for _, it := range savedTracks.Items {
			if mt := toMusicTrack(it.Track, nil); mt != nil {
				mt.SetLiked(true)
				b.LikedTracks = append(b.LikedTracks, mt)
			}
		}
	}

	if pls, err := p.fetchMyPlaylists(ctx, 50); err == nil {
		for _, pl := range pls {
			if pl.ID == "" {
				continue
			}
			ref := toPlaylistRef(pl, meID)
			if ref.GetMine() {
				b.MyPlaylists = append(b.MyPlaylists, ref)
			} else {
				b.SavedPlaylists = append(b.SavedPlaylists, ref)
			}
		}
	}

	var savedAlbums struct {
		Items []struct {
			Album spAlbum `json:"album"`
		} `json:"items"`
	}
	if err := p.apiDo(ctx, http.MethodGet, "/v1/me/albums?limit=30", nil, true, &savedAlbums); err == nil {
		for i := range savedAlbums.Items {
			if ref := toAlbumRef(&savedAlbums.Items[i].Album); ref != nil {
				ref.SetSaved(true)
				b.SavedAlbums = append(b.SavedAlbums, ref)
			}
		}
	}

	if recent, err := p.fetchRecentlyPlayed(ctx, 20); err == nil {
		for _, t := range recent {
			if mt := toMusicTrack(t, nil); mt != nil {
				b.RecentTracks = append(b.RecentTracks, mt)
			}
		}
	}

	return b.Build(), nil
}

func (p *plugin) SetMusicFavorite(ctx context.Context, req *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	id := strings.TrimSpace(req.GetId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing id")
	}
	method := http.MethodDelete
	if req.GetFavorite() {
		method = http.MethodPut
	}
	var err error
	switch strings.ToLower(strings.TrimSpace(req.GetKind())) {
	case "track":
		err = p.apiDo(ctx, method, "/v1/me/tracks?ids="+url.QueryEscape(id), nil, true, nil)
	case "album":
		err = p.apiDo(ctx, method, "/v1/me/albums?ids="+url.QueryEscape(id), nil, true, nil)
	case "artist":
		err = p.apiDo(ctx, method, "/v1/me/following?type=artist&ids="+url.QueryEscape(id), nil, true, nil)
	case "playlist":
		err = p.apiDo(ctx, method, "/v1/playlists/"+url.PathEscape(id)+"/followers", nil, true, nil)
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported favorite kind %q", req.GetKind())
	}
	if err != nil {
		return nil, err
	}
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(req.GetFavorite())}.Build(), nil
}

func (p *plugin) CheckMusicLiked(ctx context.Context, req *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	ids := req.GetTrackIds()
	if len(ids) == 0 {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	if _, ok := p.resolvedUserCred(ctx); !ok {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	liked := make(map[string]bool, len(ids))
	for i := 0; i < len(ids); i += 50 {
		end := min(i+50, len(ids))
		chunk := ids[i:end]
		var res []bool
		if err := p.apiDo(ctx, http.MethodGet, "/v1/me/tracks/contains?ids="+url.QueryEscape(strings.Join(chunk, ",")), nil, true, &res); err != nil {
			continue
		}
		for j, id := range chunk {
			if j < len(res) && res[j] {
				liked[id] = true
			}
		}
	}
	return pluginv1.CheckMusicLikedResponse_builder{Liked: liked}.Build(), nil
}

func (p *plugin) ManageMusicPlaylist(ctx context.Context, req *pluginv1.ManageMusicPlaylistRequest) (*pluginv1.ManageMusicPlaylistResponse, error) {
	action := strings.ToLower(strings.TrimSpace(req.GetAction()))
	plID := strings.TrimSpace(req.GetPlaylistId())
	switch action {
	case "create":
		name := strings.TrimSpace(req.GetName())
		if name == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist name")
		}
		cred, ok := p.resolvedUserCred(ctx)
		if !ok {
			return nil, connect.NewError(connect.CodeUnauthenticated, "Spotify account not linked")
		}
		meID := cred.UserID
		if meID == "" {
			me, _, err := p.fetchMe(ctx, cred.AccessToken)
			if err != nil {
				return nil, err
			}
			meID = me.ID
		}
		var created spPlaylist
		if err := p.apiDo(ctx, http.MethodPost, "/v1/users/"+url.PathEscape(meID)+"/playlists", map[string]any{
			"name":   name,
			"public": false,
		}, true, &created); err != nil {
			return nil, err
		}
		return pluginv1.ManageMusicPlaylistResponse_builder{Playlist: toPlaylistRef(created, meID)}.Build(), nil

	case "rename":
		if plID == "" || strings.TrimSpace(req.GetName()) == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or name")
		}
		if err := p.apiDo(ctx, http.MethodPut, "/v1/playlists/"+url.PathEscape(plID), map[string]any{
			"name": strings.TrimSpace(req.GetName()),
		}, true, nil); err != nil {
			return nil, err
		}
		return pluginv1.ManageMusicPlaylistResponse_builder{
			Playlist: pluginv1.MusicPlaylistRef_builder{Id: proto.String(plID), Name: proto.String(strings.TrimSpace(req.GetName())), Mine: proto.Bool(true)}.Build(),
		}.Build(), nil

	case "delete":
		if plID == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
		}
		if err := p.apiDo(ctx, http.MethodDelete, "/v1/playlists/"+url.PathEscape(plID)+"/followers", nil, true, nil); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	case "add_tracks":
		if plID == "" || len(req.GetTrackIds()) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or track_ids")
		}
		uris := make([]string, 0, len(req.GetTrackIds()))
		for _, id := range req.GetTrackIds() {
			if strings.HasPrefix(id, "spotify:track:") {
				uris = append(uris, id)
			} else if id != "" {
				uris = append(uris, "spotify:track:"+id)
			}
		}
		if err := p.apiDo(ctx, http.MethodPost, "/v1/playlists/"+url.PathEscape(plID)+"/tracks", map[string]any{
			"uris": uris,
		}, true, nil); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	case "remove_tracks":
		if plID == "" || len(req.GetTrackIds()) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or track_ids")
		}
		tracks := make([]map[string]string, 0, len(req.GetTrackIds()))
		for _, id := range req.GetTrackIds() {
			uri := id
			if !strings.HasPrefix(uri, "spotify:track:") {
				uri = "spotify:track:" + id
			}
			tracks = append(tracks, map[string]string{"uri": uri})
		}
		if err := p.apiDo(ctx, http.MethodDelete, "/v1/playlists/"+url.PathEscape(plID)+"/tracks", map[string]any{
			"tracks": tracks,
		}, true, nil); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported playlist action %q", req.GetAction())
	}
}

func (p *plugin) GetMusicStationTracks(context.Context, *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "stations not supported")
}

func (p *plugin) GetMusicTrackComments(context.Context, *pluginv1.GetMusicTrackCommentsRequest) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	return &pluginv1.GetMusicTrackCommentsResponse{}, nil
}

func (p *plugin) PostMusicComment(context.Context, *pluginv1.PostMusicCommentRequest) (*pluginv1.PostMusicCommentResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "comments not supported")
}

func (p *plugin) LikeMusicComment(context.Context, *pluginv1.LikeMusicCommentRequest) (*pluginv1.LikeMusicCommentResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "comments not supported")
}

func (p *plugin) GetMusicStream(context.Context, *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "direct streams not supported")
}

func (p *plugin) GetMusicVideos(context.Context, *pluginv1.GetMusicVideosRequest) (*pluginv1.GetMusicVideosResponse, error) {
	return &pluginv1.GetMusicVideosResponse{}, nil
}

func (p *plugin) GetMusicVideoStream(context.Context, *pluginv1.GetMusicVideoStreamRequest) (*pluginv1.GetMusicVideoStreamResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "music video streams not supported")
}

// Command music-deezer is the login-free Deezer global charts, editorial
// playlists, genre channels, artist radio, and catalog discovery WASM plugin
// for Mavio. Playback is intentionally routed via Mavio's cross-source
// resolver (local lossless or linked streaming platforms) rather than
// decrypting encrypted streams.
package main

import (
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

const (
	defaultDeezerBase        = "https://api.deezer.com"
	deezerCacheTTL           = 5 * time.Minute
	deezerTopWorldwideListID = "3155776842"
)

func init() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMusicPlatformServiceHandler(guest.Server(), p)
}

type cachedHome struct {
	sections []*pluginv1.MusicSection
	at       time.Time
}

type plugin struct {
	pluginv1connect.UnimplementedMusicPlatformServiceHandler

	httpClient *http.Client
	deezerBase string

	cacheMu   sync.Mutex
	homeCache map[string]cachedHome
}

func newPlugin() *plugin {
	return &plugin{
		deezerBase: defaultDeezerBase,
		homeCache:  map[string]cachedHome{},
	}
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(context.Context, *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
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

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func (p *plugin) getJSON(ctx context.Context, path string, out any) error {
	fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, p.deezerBase+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("deezer HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// ============================================================================
// Deezer API types & converters
// ============================================================================

type dzArtist struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	PictureXL     string `json:"picture_xl"`
	PictureBig    string `json:"picture_big"`
	PictureMedium string `json:"picture_medium"`
}

func (a dzArtist) toProto() *pluginv1.MusicArtistRef {
	return pluginv1.MusicArtistRef_builder{
		Id:       proto.String(strconv.FormatInt(a.ID, 10)),
		Name:     proto.String(strings.TrimSpace(a.Name)),
		ImageUrl: proto.String(firstNonEmpty(a.PictureBig, a.PictureXL, a.PictureMedium)),
	}.Build()
}

type dzAlbum struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	CoverXL     string   `json:"cover_xl"`
	CoverBig    string   `json:"cover_big"`
	CoverMedium string   `json:"cover_medium"`
	ReleaseDate string   `json:"release_date"`
	NbTracks    int32    `json:"nb_tracks"`
	Artist      dzArtist `json:"artist"`
}

func (a dzAlbum) cover() string {
	return firstNonEmpty(a.CoverBig, a.CoverXL, a.CoverMedium)
}

func (a dzAlbum) toProto() *pluginv1.MusicAlbumRef {
	var artists []*pluginv1.MusicArtistRef
	if a.Artist.Name != "" {
		artists = []*pluginv1.MusicArtistRef{a.Artist.toProto()}
	}
	return pluginv1.MusicAlbumRef_builder{
		Id:         proto.String(strconv.FormatInt(a.ID, 10)),
		Name:       proto.String(strings.TrimSpace(a.Title)),
		ImageUrl:   proto.String(a.cover()),
		Artists:    artists,
		Released:   proto.String(a.ReleaseDate),
		TrackCount: proto.Int32(a.NbTracks),
	}.Build()
}

type dzTrack struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Duration int64    `json:"duration"`
	Artist   dzArtist `json:"artist"`
	Album    dzAlbum  `json:"album"`
}

func (tr dzTrack) toProto() *pluginv1.MusicTrack {
	var artists []*pluginv1.MusicArtistRef
	if tr.Artist.Name != "" {
		artists = []*pluginv1.MusicArtistRef{tr.Artist.toProto()}
	}
	var album *pluginv1.MusicAlbumRef
	cover := tr.Album.cover()
	if tr.Album.ID > 0 || tr.Album.Title != "" {
		album = tr.Album.toProto()
	}
	if cover == "" {
		cover = firstNonEmpty(tr.Artist.PictureBig, tr.Artist.PictureMedium)
	}
	return pluginv1.MusicTrack_builder{
		Id:         proto.String(strconv.FormatInt(tr.ID, 10)),
		Title:      proto.String(strings.TrimSpace(tr.Title)),
		Artists:    artists,
		Album:      album,
		DurationMs: proto.Int64(max(tr.Duration, 0) * 1000),
		CoverUrl:   proto.String(cover),
		Year:       proto.Int32(parseYear(tr.Album.ReleaseDate)),
	}.Build()
}

type dzPlaylist struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	NbTracks      int32  `json:"nb_tracks"`
	PictureXL     string `json:"picture_xl"`
	PictureBig    string `json:"picture_big"`
	PictureMedium string `json:"picture_medium"`
	User          struct {
		Name string `json:"name"`
	} `json:"user"`
	Creator struct {
		Name string `json:"name"`
	} `json:"creator"`
}

func (pl dzPlaylist) toProto() *pluginv1.MusicPlaylistRef {
	owner := firstNonEmpty(pl.User.Name, pl.Creator.Name, "Deezer")
	return pluginv1.MusicPlaylistRef_builder{
		Id:          proto.String(strconv.FormatInt(pl.ID, 10)),
		Name:        proto.String(strings.TrimSpace(pl.Title)),
		Description: proto.String(strings.TrimSpace(pl.Description)),
		ImageUrl:    proto.String(firstNonEmpty(pl.PictureBig, pl.PictureXL, pl.PictureMedium)),
		Owner:       proto.String(owner),
		TrackCount:  proto.Int32(pl.NbTracks),
	}.Build()
}

type dzChartPayload struct {
	Tracks struct {
		Data []dzTrack `json:"data"`
	} `json:"tracks"`
	Albums struct {
		Data []dzAlbum `json:"data"`
	} `json:"albums"`
	Artists struct {
		Data []dzArtist `json:"data"`
	} `json:"artists"`
	Playlists struct {
		Data []dzPlaylist `json:"data"`
	} `json:"playlists"`
}

// ============================================================================
// DiscoveryProviderService (Charts page)
// ============================================================================

func (p *plugin) ListCatalogs(_ context.Context, _ *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{
		Catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{
				Id:         proto.String("deezer_top_tracks"),
				Name:       proto.String("Global Top Tracks (Deezer)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_TRENDING.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
			}.Build(),
			pluginv1.Catalog_builder{
				Id:         proto.String("deezer_top_albums"),
				Name:       proto.String("Global Top Albums (Deezer)"),
				Kind:       pluginv1.CatalogKind_CATALOG_KIND_POPULAR.Enum(),
				MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM},
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) fetchGlobalTracks(ctx context.Context, limit int) ([]dzTrack, error) {
	var payload struct {
		Data []dzTrack `json:"data"`
	}
	if err := p.getJSON(ctx, fmt.Sprintf("/chart/0/tracks?limit=%d", limit), &payload); err == nil && len(payload.Data) > 0 {
		return payload.Data, nil
	}
	// In regions where /chart/0/tracks is geo-filtered to an empty list,
	// Deezer's official Top Worldwide playlist remains globally accessible.
	var pl struct {
		Data []dzTrack `json:"data"`
	}
	if err := p.getJSON(ctx, fmt.Sprintf("/playlist/%s/tracks?limit=%d", deezerTopWorldwideListID, limit), &pl); err != nil {
		return nil, err
	}
	return pl.Data, nil
}

func albumsFromTracks(tracks []dzTrack, limit int) []dzAlbum {
	seen := make(map[int64]struct{}, limit)
	out := make([]dzAlbum, 0, limit)
	for _, tr := range tracks {
		if tr.Album.ID == 0 || strings.TrimSpace(tr.Album.Title) == "" {
			continue
		}
		if _, dup := seen[tr.Album.ID]; dup {
			continue
		}
		seen[tr.Album.ID] = struct{}{}
		alb := tr.Album
		if alb.Artist.Name == "" {
			alb.Artist = tr.Artist
		}
		out = append(out, alb)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	switch req.GetCatalog() {
	case "deezer_top_tracks":
		data, err := p.fetchGlobalTracks(ctx, 50)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "deezer chart tracks: %v", err).WithCause(err)
		}
		titles := make([]*pluginv1.DiscoveredTitle, 0, len(data))
		for i, tr := range data {
			name := tr.Title
			if tr.Artist.Name != "" {
				name = tr.Artist.Name + " - " + tr.Title
			}
			titles = append(titles, pluginv1.DiscoveredTitle_builder{
				MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:        proto.String(name),
				Year:        proto.Int32(parseYear(tr.Album.ReleaseDate)),
				ExternalIds: map[string]string{"deezer": strconv.FormatInt(tr.ID, 10)},
				PosterUrl:   proto.String(tr.Album.cover()),
				Popularity:  proto.Float64(float64(100 - i)),
			}.Build())
		}
		return pluginv1.DiscoverResponse_builder{
			Titles:       titles,
			Page:         proto.Int32(1),
			TotalPages:   proto.Int32(1),
			TotalResults: proto.Int32(int32(len(titles))),
		}.Build(), nil

	case "deezer_top_albums":
		var payload struct {
			Data []dzAlbum `json:"data"`
		}
		_ = p.getJSON(ctx, "/chart/0/albums?limit=30", &payload)
		albums := payload.Data
		if len(albums) == 0 {
			if tracks, err := p.fetchGlobalTracks(ctx, 60); err == nil {
				albums = albumsFromTracks(tracks, 30)
			}
		}
		titles := make([]*pluginv1.DiscoveredTitle, 0, len(albums))
		for i, a := range albums {
			name := a.Title
			if a.Artist.Name != "" {
				name = a.Artist.Name + " - " + a.Title
			}
			titles = append(titles, pluginv1.DiscoveredTitle_builder{
				MediaKind:    pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM.Enum(),
				Name:         proto.String(name),
				PremiereDate: proto.String(a.ReleaseDate),
				Year:         proto.Int32(parseYear(a.ReleaseDate)),
				ExternalIds:  map[string]string{"deezer": strconv.FormatInt(a.ID, 10)},
				PosterUrl:    proto.String(a.cover()),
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
		Data []dzTrack `json:"data"`
	}
	if err := p.getJSON(ctx, "/search/track?limit=20&q="+url.QueryEscape(q), &payload); err != nil {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(payload.Data))
	for _, tr := range payload.Data {
		name := tr.Title
		if tr.Artist.Name != "" {
			name = tr.Artist.Name + " - " + tr.Title
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: map[string]string{"deezer": strconv.FormatInt(tr.ID, 10)},
			PosterUrl:   proto.String(tr.Album.cover()),
		}.Build())
	}
	return pluginv1.SearchTitlesResponse_builder{Titles: titles}.Build(), nil
}

func (p *plugin) GetPerson(context.Context, *pluginv1.GetPersonRequest) (*pluginv1.GetPersonResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "people not supported")
}

func (p *plugin) GetCollection(context.Context, *pluginv1.GetCollectionRequest) (*pluginv1.GetCollectionResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "collections not supported")
}

// ============================================================================
// MusicPlatformService (Discover Home, Genres, Search, Album, Artist, Playlist, Radio)
// ============================================================================

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			Browse:      proto.Bool(true),
			SearchKinds: []string{"tracks", "albums", "artists", "playlists"},
			Album:       proto.Bool(true),
			Artist:      proto.Bool(true),
			Playlist:    proto.Bool(true),
			Stations:    proto.Bool(true),
			Stream:      proto.Bool(false),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := isChinese(req.GetLanguage())
	cacheKey := p.deezerBase + "\x00" + strconv.FormatBool(zh)
	p.cacheMu.Lock()
	if c, ok := p.homeCache[cacheKey]; ok && time.Since(c.at) < deezerCacheTTL {
		p.cacheMu.Unlock()
		return pluginv1.GetMusicHomeResponse_builder{Sections: c.sections}.Build(), nil
	}
	p.cacheMu.Unlock()

	var (
		wg     sync.WaitGroup
		chart  dzChartPayload
		genres struct {
			Data []struct {
				ID            int64  `json:"id"`
				Name          string `json:"name"`
				PictureMedium string `json:"picture_medium"`
				PictureBig    string `json:"picture_big"`
			} `json:"data"`
		}
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = p.getJSON(ctx, "/chart/0?limit=20", &chart)
	}()
	go func() {
		defer wg.Done()
		_ = p.getJSON(ctx, "/genre", &genres)
	}()
	wg.Wait()
	if len(chart.Tracks.Data) == 0 {
		if fallbackTracks, err := p.fetchGlobalTracks(ctx, 25); err == nil {
			chart.Tracks.Data = fallbackTracks
		}
	}
	if len(chart.Albums.Data) == 0 && len(chart.Tracks.Data) > 0 {
		chart.Albums.Data = albumsFromTracks(chart.Tracks.Data, 16)
	}

	var sections []*pluginv1.MusicSection
	if len(chart.Playlists.Data) > 0 {
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(chart.Playlists.Data))
		for _, pl := range chart.Playlists.Data {
			pls = append(pls, pl.toProto())
		}
		title := "Deezer Editorial Playlists"
		if zh {
			title = "Deezer 编辑精选歌单"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:        proto.String("deezer_playlists"),
			Title:     proto.String(title),
			Kind:      proto.String("playlists"),
			Playlists: pls,
		}.Build())
	}
	if len(chart.Tracks.Data) > 0 {
		tracks := make([]*pluginv1.MusicTrack, 0, len(chart.Tracks.Data))
		for _, tr := range chart.Tracks.Data {
			tracks = append(tracks, tr.toProto())
		}
		title := "Deezer Global Top Tracks"
		if zh {
			title = "Deezer 全球热歌榜"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:     proto.String("deezer_top_tracks"),
			Title:  proto.String(title),
			Kind:   proto.String("tracks"),
			Tracks: tracks,
		}.Build())
	}
	if len(chart.Albums.Data) > 0 {
		albums := make([]*pluginv1.MusicAlbumRef, 0, len(chart.Albums.Data))
		for _, a := range chart.Albums.Data {
			albums = append(albums, a.toProto())
		}
		title := "Deezer Top Albums"
		if zh {
			title = "Deezer 热门专辑"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:     proto.String("deezer_top_albums"),
			Title:  proto.String(title),
			Kind:   proto.String("albums"),
			Albums: albums,
		}.Build())
	}
	if len(chart.Artists.Data) > 0 {
		artists := make([]*pluginv1.MusicArtistRef, 0, len(chart.Artists.Data))
		for _, a := range chart.Artists.Data {
			artists = append(artists, a.toProto())
		}
		title := "Trending Artists (Deezer)"
		if zh {
			title = "Deezer 热门艺人"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:      proto.String("deezer_top_artists"),
			Title:   proto.String(title),
			Kind:    proto.String("artists"),
			Artists: artists,
		}.Build())
	}
	if len(genres.Data) > 0 {
		var links []*pluginv1.MusicLink
		for _, g := range genres.Data {
			if g.ID == 0 || strings.TrimSpace(g.Name) == "" {
				continue
			}
			links = append(links, pluginv1.MusicLink_builder{
				Title:    proto.String(g.Name),
				ImageUrl: proto.String(firstNonEmpty(g.PictureBig, g.PictureMedium)),
				Page:     proto.String("genre:" + strconv.FormatInt(g.ID, 10) + ":" + g.Name),
			}.Build())
			if len(links) >= 16 {
				break
			}
		}
		if len(links) > 0 {
			title := "Deezer Genres"
			if zh {
				title = "Deezer 流派频道"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:    proto.String("deezer_genres"),
				Title: proto.String(title),
				Kind:  proto.String("links"),
				Links: links,
			}.Build())
		}
	}

	if len(sections) > 0 {
		p.cacheMu.Lock()
		p.homeCache[cacheKey] = cachedHome{sections: sections, at: time.Now()}
		p.cacheMu.Unlock()
	}
	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) GetMusicBrowse(ctx context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	page := strings.TrimSpace(req.GetPage())
	zh := isChinese(req.GetLanguage())
	if rest, ok := strings.CutPrefix(page, "genre:"); ok {
		parts := strings.SplitN(rest, ":", 2)
		genreID := strings.TrimSpace(parts[0])
		title := genreID
		if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
			title = strings.TrimSpace(parts[1])
		}
		var chart dzChartPayload
		if err := p.getJSON(ctx, "/chart/"+url.PathEscape(genreID)+"?limit=25", &chart); err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "deezer genre chart: %v", err).WithCause(err)
		}
		var sections []*pluginv1.MusicSection
		if len(chart.Tracks.Data) > 0 {
			tracks := make([]*pluginv1.MusicTrack, 0, len(chart.Tracks.Data))
			for _, tr := range chart.Tracks.Data {
				tracks = append(tracks, tr.toProto())
			}
			t := "Top Tracks"
			if zh {
				t = "热门单曲"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:     proto.String("genre_tracks"),
				Title:  proto.String(t),
				Kind:   proto.String("tracks"),
				Tracks: tracks,
			}.Build())
		}
		if len(chart.Playlists.Data) > 0 {
			pls := make([]*pluginv1.MusicPlaylistRef, 0, len(chart.Playlists.Data))
			for _, pl := range chart.Playlists.Data {
				pls = append(pls, pl.toProto())
			}
			t := "Featured Playlists"
			if zh {
				t = "精选歌单"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:        proto.String("genre_playlists"),
				Title:     proto.String(t),
				Kind:      proto.String("playlists"),
				Playlists: pls,
			}.Build())
		}
		if len(chart.Albums.Data) > 0 {
			albums := make([]*pluginv1.MusicAlbumRef, 0, len(chart.Albums.Data))
			for _, a := range chart.Albums.Data {
				albums = append(albums, a.toProto())
			}
			t := "Top Albums"
			if zh {
				t = "热门专辑"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:     proto.String("genre_albums"),
				Title:  proto.String(t),
				Kind:   proto.String("albums"),
				Albums: albums,
			}.Build())
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title:    proto.String(title),
			Subtitle: proto.String("Deezer"),
			Sections: sections,
		}.Build(), nil
	}
	return nil, connect.Errorf(connect.CodeNotFound, "unknown browse page %q", page)
}

func (p *plugin) SearchMusicPlatform(ctx context.Context, req *pluginv1.SearchMusicPlatformRequest) (*pluginv1.SearchMusicPlatformResponse, error) {
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	offset := max(int(req.GetOffset()), 0)
	kind := strings.ToLower(strings.TrimSpace(req.GetKind()))
	if kind == "" {
		kind = "all"
	}
	qs := fmt.Sprintf("?q=%s&limit=%d&index=%d", url.QueryEscape(q), limit, offset)

	var (
		wg        sync.WaitGroup
		tracks    []*pluginv1.MusicTrack
		albums    []*pluginv1.MusicAlbumRef
		artists   []*pluginv1.MusicArtistRef
		playlists []*pluginv1.MusicPlaylistRef
	)
	if kind == "all" || kind == "tracks" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res struct {
				Data []dzTrack `json:"data"`
			}
			if p.getJSON(ctx, "/search/track"+qs, &res) == nil {
				for _, tr := range res.Data {
					tracks = append(tracks, tr.toProto())
				}
			}
		}()
	}
	if kind == "all" || kind == "albums" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res struct {
				Data []dzAlbum `json:"data"`
			}
			if p.getJSON(ctx, "/search/album"+qs, &res) == nil {
				for _, a := range res.Data {
					albums = append(albums, a.toProto())
				}
			}
		}()
	}
	if kind == "all" || kind == "artists" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res struct {
				Data []dzArtist `json:"data"`
			}
			if p.getJSON(ctx, "/search/artist"+qs, &res) == nil {
				for _, a := range res.Data {
					artists = append(artists, a.toProto())
				}
			}
		}()
	}
	if kind == "all" || kind == "playlists" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res struct {
				Data []dzPlaylist `json:"data"`
			}
			if p.getJSON(ctx, "/search/playlist"+qs, &res) == nil {
				for _, pl := range res.Data {
					playlists = append(playlists, pl.toProto())
				}
			}
		}()
	}
	wg.Wait()
	return pluginv1.SearchMusicPlatformResponse_builder{
		Tracks:    tracks,
		Albums:    albums,
		Artists:   artists,
		Playlists: playlists,
	}.Build(), nil
}

func (p *plugin) GetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	id := strings.TrimSpace(req.GetAlbumId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "album_id is required")
	}
	var payload struct {
		dzAlbum
		Tracks struct {
			Data []dzTrack `json:"data"`
		} `json:"tracks"`
	}
	if err := p.getJSON(ctx, "/album/"+url.PathEscape(id), &payload); err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "deezer album: %v", err).WithCause(err)
	}
	alb := payload.toProto()
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Tracks.Data))
	for _, tr := range payload.Tracks.Data {
		if tr.Album.ID == 0 {
			tr.Album = payload.dzAlbum
		}
		tracks = append(tracks, tr.toProto())
	}
	return pluginv1.GetMusicAlbumResponse_builder{
		Album:  alb,
		Tracks: tracks,
	}.Build(), nil
}

func (p *plugin) GetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	id := strings.TrimSpace(req.GetArtistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "artist_id is required")
	}
	var (
		wg     sync.WaitGroup
		artist dzArtist
		top    struct {
			Data []dzTrack `json:"data"`
		}
		albums struct {
			Data []dzAlbum `json:"data"`
		}
		artErr error
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		artErr = p.getJSON(ctx, "/artist/"+url.PathEscape(id), &artist)
	}()
	go func() {
		defer wg.Done()
		_ = p.getJSON(ctx, "/artist/"+url.PathEscape(id)+"/top?limit=25", &top)
	}()
	go func() {
		defer wg.Done()
		_ = p.getJSON(ctx, "/artist/"+url.PathEscape(id)+"/albums?limit=30", &albums)
	}()
	wg.Wait()
	if artErr != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "deezer artist: %v", artErr).WithCause(artErr)
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(top.Data))
	for _, tr := range top.Data {
		tracks = append(tracks, tr.toProto())
	}
	albs := make([]*pluginv1.MusicAlbumRef, 0, len(albums.Data))
	for _, a := range albums.Data {
		if a.Artist.Name == "" {
			a.Artist = artist
		}
		albs = append(albs, a.toProto())
	}
	return pluginv1.GetMusicArtistResponse_builder{
		Artist: artist.toProto(),
		Tracks: tracks,
		Albums: albs,
	}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	id := strings.TrimSpace(req.GetPlaylistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "playlist_id is required")
	}
	var payload struct {
		dzPlaylist
		Tracks struct {
			Data []dzTrack `json:"data"`
		} `json:"tracks"`
	}
	if err := p.getJSON(ctx, "/playlist/"+url.PathEscape(id), &payload); err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "deezer playlist: %v", err).WithCause(err)
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Tracks.Data))
	for _, tr := range payload.Tracks.Data {
		tracks = append(tracks, tr.toProto())
	}
	return pluginv1.GetMusicPlaylistResponse_builder{
		Playlist: payload.toProto(),
		Tracks:   tracks,
	}.Build(), nil
}

func (p *plugin) GetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	sid := strings.TrimSpace(req.GetStationId())
	var path, name string
	if aid, ok := strings.CutPrefix(sid, "radio:"); ok && strings.TrimSpace(aid) != "" {
		path = "/artist/" + url.PathEscape(strings.TrimSpace(aid)) + "/radio?limit=25"
		name = "Deezer Artist Radio"
	} else {
		path = "/chart/0/tracks?limit=25"
		name = "Deezer Global Mix"
	}
	var payload struct {
		Data []dzTrack `json:"data"`
	}
	if err := p.getJSON(ctx, path, &payload); err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "deezer station: %v", err).WithCause(err)
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Data))
	for _, tr := range payload.Data {
		tracks = append(tracks, tr.toProto())
	}
	return pluginv1.GetMusicStationTracksResponse_builder{
		Station: pluginv1.MusicStationRef_builder{
			Id:   proto.String(sid),
			Name: proto.String(name),
		}.Build(),
		Tracks: tracks,
	}.Build(), nil
}

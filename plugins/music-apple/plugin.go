// Command music-apple is the Apple Music / iTunes catalog and chart discovery
// WASM plugin for Mavio. Playback is intentionally routed via Mavio's
// cross-source resolver (local lossless or streaming platforms) rather than
// DRM-encrypted direct playback.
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

func init() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMusicPlatformServiceHandler(guest.Server(), p)
}

type config struct {
	Region string `json:"region"`
}

type plugin struct {
	mu         sync.RWMutex
	cfg        config
	httpClient *http.Client
	appleBase  string
	itunesBase string
}

func newPlugin() *plugin {
	return &plugin{
		cfg:        config{Region: "us"},
		appleBase:  "https://rss.marketingtools.apple.com",
		itunesBase: "https://itunes.apple.com",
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
	cfg.Region = strings.ToLower(strings.TrimSpace(cfg.Region))
	if cfg.Region == "" {
		cfg.Region = "us"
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

func (p *plugin) region() string {
	p.mu.RLock()
	r := p.cfg.Region
	p.mu.RUnlock()
	if r == "" {
		return "us"
	}
	return r
}

func itunesArtwork(u string) string {
	u = strings.ReplaceAll(u, "100x100bb", "{size}x{size}bb")
	u = strings.ReplaceAll(u, "60x60bb", "{size}x{size}bb")
	u = strings.ReplaceAll(u, "600x600bb", "{size}x{size}bb")
	return u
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
// DiscoveryProviderService
// ============================================================================

func (p *plugin) ListCatalogs(_ context.Context, _ *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{
		Catalogs: []*pluginv1.Catalog{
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
		},
	}.Build(), nil
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	region := strings.ToLower(strings.TrimSpace(req.GetRegion()))
	if region == "" {
		region = p.region()
	}
	switch req.GetCatalog() {
	case "apple_top_albums":
		return p.appleFeed(ctx, region, "most-played", "albums", pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM)
	case "apple_top_songs":
		return p.appleFeed(ctx, region, "most-played", "songs", pluginv1.MediaKind_MEDIA_KIND_TRACK)
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown catalog %q", req.GetCatalog())
	}
}

func (p *plugin) appleFeed(ctx context.Context, region, feedType, kind string, mk pluginv1.MediaKind) (*pluginv1.DiscoverResponse, error) {
	fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/api/v2/%s/music/%s/25/%s.json", p.appleBase, url.PathEscape(region), feedType, kind)
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, u, nil)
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
	params.Set("country", p.region())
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

// ============================================================================
// MusicPlatformService (catalog & discovery only; Stream=false)
// ============================================================================

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			DailyPicks:      proto.Bool(false),
			Browse:          proto.Bool(true),
			SearchKinds:     []string{"tracks", "albums"},
			Album:           proto.Bool(true),
			Artist:          proto.Bool(true),
			Playlist:        proto.Bool(false),
			UserLibrary:     proto.Bool(false),
			Stations:        proto.Bool(false),
			Comments:        proto.Bool(false),
			LikeTrack:       proto.Bool(false),
			SaveAlbum:       proto.Bool(false),
			FollowArtist:    proto.Bool(false),
			SavePlaylist:    proto.Bool(false),
			ManagePlaylists: proto.Bool(false),
			PostComment:     proto.Bool(false),
			LikeComment:     proto.Bool(false),
			Stream:          proto.Bool(false),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	region := p.region()
	var sections []*pluginv1.MusicSection
	var leadCover string

	if resp, err := p.appleFeed(ctx, region, "most-played", "albums", pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM); err == nil && len(resp.GetTitles()) > 0 {
		albs := titlesToAppleAlbums(resp.GetTitles())
		if len(albs) > 0 {
			leadCover = albs[0].GetImageUrl()
		}
		title := "Apple Music Top Albums"
		if zh {
			title = "Apple Music 热门专辑"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:       proto.String("apple_top_albums"),
			Title:    proto.String(title),
			Kind:     proto.String("albums"),
			Albums:   albs,
			MorePage: proto.String("top_albums"),
		}.Build())
	}

	if resp, err := p.appleFeed(ctx, region, "most-played", "songs", pluginv1.MediaKind_MEDIA_KIND_TRACK); err == nil && len(resp.GetTitles()) > 0 {
		tracks := titlesToAppleTracks(resp.GetTitles())
		if leadCover == "" && len(tracks) > 0 {
			leadCover = tracks[0].GetCoverUrl()
		}
		title := "Apple Music Top Songs"
		if zh {
			title = "Apple Music 热门单曲"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:       proto.String("apple_top_songs"),
			Title:    proto.String(title),
			Kind:     proto.String("tracks"),
			Tracks:   tracks,
			MorePage: proto.String("top_songs"),
		}.Build())
	}

	chTitle, albTitle, albSub, songTitle, songSub := "Apple Music Charts", "Top Albums", "Most-played albums on Apple Music", "Top Songs", "Most-played tracks on Apple Music"
	if zh {
		chTitle, albTitle, albSub, songTitle, songSub = "Apple Music 精选频道", "热门专辑榜", "Apple Music 当前热门专辑", "热门单曲榜", "Apple Music 当前热门单曲"
	}
	sections = append(sections, pluginv1.MusicSection_builder{
		Id:    proto.String("apple_channels"),
		Title: proto.String(chTitle),
		Kind:  proto.String("links"),
		Links: []*pluginv1.MusicLink{
			pluginv1.MusicLink_builder{Title: proto.String(albTitle), Subtitle: proto.String(albSub), ImageUrl: proto.String(leadCover), Page: proto.String("top_albums")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(songTitle), Subtitle: proto.String(songSub), ImageUrl: proto.String(leadCover), Page: proto.String("top_songs")}.Build(),
		},
	}.Build())

	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func titlesToAppleAlbums(titles []*pluginv1.DiscoveredTitle) []*pluginv1.MusicAlbumRef {
	albs := make([]*pluginv1.MusicAlbumRef, 0, len(titles))
	for _, t := range titles {
		artist, title := "", t.GetName()
		if a, b, ok := strings.Cut(t.GetName(), " - "); ok {
			artist, title = a, b
		}
		var arts []*pluginv1.MusicArtistRef
		if artist != "" {
			arts = append(arts, pluginv1.MusicArtistRef_builder{Name: proto.String(artist)}.Build())
		}
		albs = append(albs, pluginv1.MusicAlbumRef_builder{
			Id:       proto.String(t.GetExternalIds()["apple_music"]),
			Name:     proto.String(title),
			ImageUrl: proto.String(itunesArtwork(t.GetPosterUrl())),
			Artists:  arts,
			Released: proto.String(t.GetPremiereDate()),
		}.Build())
	}
	return albs
}

func titlesToAppleTracks(titles []*pluginv1.DiscoveredTitle) []*pluginv1.MusicTrack {
	tracks := make([]*pluginv1.MusicTrack, 0, len(titles))
	for _, t := range titles {
		artist, title := "", t.GetName()
		if a, b, ok := strings.Cut(t.GetName(), " - "); ok {
			artist, title = a, b
		}
		var arts []*pluginv1.MusicArtistRef
		if artist != "" {
			arts = append(arts, pluginv1.MusicArtistRef_builder{Name: proto.String(artist)}.Build())
		}
		tracks = append(tracks, pluginv1.MusicTrack_builder{
			Id:       proto.String(t.GetExternalIds()["apple_music"]),
			Title:    proto.String(title),
			Artists:  arts,
			CoverUrl: proto.String(itunesArtwork(t.GetPosterUrl())),
			Year:     proto.Int32(int32(parseYear(t.GetPremiereDate()))),
		}.Build())
	}
	return tracks
}

func (p *plugin) GetMusicBrowse(ctx context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	region := p.region()
	switch strings.TrimSpace(req.GetPage()) {
	case "top_albums":
		resp, err := p.appleFeed(ctx, region, "most-played", "albums", pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM)
		if err != nil {
			return nil, err
		}
		title := "Apple Music Top Albums"
		if zh {
			title = "Apple Music 热门专辑"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("apple_browse_albums"), Title: proto.String(title), Kind: proto.String("albums"), Albums: titlesToAppleAlbums(resp.GetTitles())}.Build(),
			},
		}.Build(), nil
	case "top_songs":
		resp, err := p.appleFeed(ctx, region, "most-played", "songs", pluginv1.MediaKind_MEDIA_KIND_TRACK)
		if err != nil {
			return nil, err
		}
		title := "Apple Music Top Songs"
		if zh {
			title = "Apple Music 热门单曲"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("apple_browse_songs"), Title: proto.String(title), Kind: proto.String("tracks"), Tracks: titlesToAppleTracks(resp.GetTitles())}.Build(),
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
	if kind == "" {
		kind = "all"
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 30 {
		limit = 15
	}
	resp := pluginv1.SearchMusicPlatformResponse_builder{}

	fetchItunes := func(entity string, lim int) []map[string]any {
		fctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		u := p.itunesBase + "/search?media=music&entity=" + url.QueryEscape(entity) +
			"&country=" + url.QueryEscape(p.region()) +
			"&limit=" + strconv.Itoa(lim) + "&term=" + url.QueryEscape(q)
		httpReq, err := http.NewRequestWithContext(fctx, http.MethodGet, u, nil)
		if err != nil {
			return nil
		}
		r, err := p.client().Do(httpReq)
		if err != nil {
			return nil
		}
		defer r.Body.Close()
		var payload struct {
			Results []map[string]any `json:"results"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&payload)
		return payload.Results
	}

	strVal := func(m map[string]any, k string) string {
		v, _ := m[k].(string)
		return v
	}
	int64Val := func(m map[string]any, k string) int64 {
		v, _ := m[k].(float64)
		return int64(v)
	}

	if kind == "all" || kind == "tracks" {
		for _, r := range fetchItunes("song", min(limit, 12)) {
			tid := strconv.FormatInt(int64Val(r, "trackId"), 10)
			if tid == "0" {
				continue
			}
			artID := strconv.FormatInt(int64Val(r, "artistId"), 10)
			albID := strconv.FormatInt(int64Val(r, "collectionId"), 10)
			art := strVal(r, "artistName")
			cov := itunesArtwork(strVal(r, "artworkUrl100"))
			var arts []*pluginv1.MusicArtistRef
			if art != "" {
				arts = append(arts, pluginv1.MusicArtistRef_builder{Id: proto.String(artID), Name: proto.String(art)}.Build())
			}
			var alb *pluginv1.MusicAlbumRef
			if name := strVal(r, "collectionName"); name != "" {
				alb = pluginv1.MusicAlbumRef_builder{Id: proto.String(albID), Name: proto.String(name), ImageUrl: proto.String(cov)}.Build()
			}
			resp.Tracks = append(resp.Tracks, pluginv1.MusicTrack_builder{
				Id:         proto.String(tid),
				Title:      proto.String(strVal(r, "trackName")),
				Artists:    arts,
				Album:      alb,
				DurationMs: proto.Int64(int64Val(r, "trackTimeMillis")),
				CoverUrl:   proto.String(cov),
				Year:       proto.Int32(int32(parseYear(strVal(r, "releaseDate")))),
			}.Build())
		}
	}
	if kind == "all" || kind == "albums" {
		for _, r := range fetchItunes("album", min(limit, 8)) {
			aid := strconv.FormatInt(int64Val(r, "collectionId"), 10)
			if aid == "0" {
				continue
			}
			artID := strconv.FormatInt(int64Val(r, "artistId"), 10)
			art := strVal(r, "artistName")
			var arts []*pluginv1.MusicArtistRef
			if art != "" {
				arts = append(arts, pluginv1.MusicArtistRef_builder{Id: proto.String(artID), Name: proto.String(art)}.Build())
			}
			rel := strVal(r, "releaseDate")
			if len(rel) >= 10 {
				rel = rel[:10]
			}
			resp.Albums = append(resp.Albums, pluginv1.MusicAlbumRef_builder{
				Id:         proto.String(aid),
				Name:       proto.String(strVal(r, "collectionName")),
				ImageUrl:   proto.String(itunesArtwork(strVal(r, "artworkUrl100"))),
				Artists:    arts,
				Released:   proto.String(rel),
				TrackCount: proto.Int32(int32(int64Val(r, "trackCount"))),
			}.Build())
		}
	}
	return resp.Build(), nil
}

func (p *plugin) GetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	id := strings.TrimSpace(req.GetAlbumId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing album_id")
	}
	u := p.itunesBase + "/lookup?id=" + url.QueryEscape(id) + "&entity=song"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	r, err := p.client().Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var payload struct {
		Results []struct {
			WrapperType     string `json:"wrapperType"`
			CollectionID    int64  `json:"collectionId"`
			CollectionName  string `json:"collectionName"`
			ArtistID        int64  `json:"artistId"`
			ArtistName      string `json:"artistName"`
			ArtworkURL100   string `json:"artworkUrl100"`
			ReleaseDate     string `json:"releaseDate"`
			TrackCount      int32  `json:"trackCount"`
			TrackID         int64  `json:"trackId"`
			TrackName       string `json:"trackName"`
			TrackTimeMillis int64  `json:"trackTimeMillis"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	var alb *pluginv1.MusicAlbumRef
	var tracks []*pluginv1.MusicTrack
	for _, it := range payload.Results {
		cov := itunesArtwork(it.ArtworkURL100)
		artRef := pluginv1.MusicArtistRef_builder{
			Id:   proto.String(strconv.FormatInt(it.ArtistID, 10)),
			Name: proto.String(it.ArtistName),
		}.Build()
		if it.WrapperType == "collection" {
			rel := it.ReleaseDate
			if len(rel) >= 10 {
				rel = rel[:10]
			}
			alb = pluginv1.MusicAlbumRef_builder{
				Id:         proto.String(strconv.FormatInt(it.CollectionID, 10)),
				Name:       proto.String(it.CollectionName),
				ImageUrl:   proto.String(cov),
				Artists:    []*pluginv1.MusicArtistRef{artRef},
				Released:   proto.String(rel),
				TrackCount: proto.Int32(it.TrackCount),
			}.Build()
		} else if it.WrapperType == "track" && it.TrackID > 0 {
			tracks = append(tracks, pluginv1.MusicTrack_builder{
				Id:         proto.String(strconv.FormatInt(it.TrackID, 10)),
				Title:      proto.String(it.TrackName),
				Artists:    []*pluginv1.MusicArtistRef{artRef},
				Album:      alb,
				DurationMs: proto.Int64(it.TrackTimeMillis),
				CoverUrl:   proto.String(cov),
				Year:       proto.Int32(int32(parseYear(it.ReleaseDate))),
			}.Build())
		}
	}
	if alb == nil {
		return nil, connect.NewError(connect.CodeNotFound, "album not found")
	}
	return pluginv1.GetMusicAlbumResponse_builder{Album: alb, Tracks: tracks}.Build(), nil
}

func (p *plugin) GetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	id := strings.TrimSpace(req.GetArtistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing artist_id")
	}
	u := p.itunesBase + "/lookup?id=" + url.QueryEscape(id) + "&entity=album&limit=20"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	r, err := p.client().Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var payload struct {
		Results []struct {
			WrapperType    string `json:"wrapperType"`
			ArtistID       int64  `json:"artistId"`
			ArtistName     string `json:"artistName"`
			CollectionID   int64  `json:"collectionId"`
			CollectionName string `json:"collectionName"`
			ArtworkURL100  string `json:"artworkUrl100"`
			ReleaseDate    string `json:"releaseDate"`
			TrackCount     int32  `json:"trackCount"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	var artist *pluginv1.MusicArtistRef
	var albums []*pluginv1.MusicAlbumRef
	for _, it := range payload.Results {
		if it.WrapperType == "artist" {
			artist = pluginv1.MusicArtistRef_builder{
				Id:   proto.String(strconv.FormatInt(it.ArtistID, 10)),
				Name: proto.String(it.ArtistName),
			}.Build()
		} else if it.WrapperType == "collection" && it.CollectionID > 0 {
			rel := it.ReleaseDate
			if len(rel) >= 10 {
				rel = rel[:10]
			}
			cov := itunesArtwork(it.ArtworkURL100)
			if artist != nil && artist.GetImageUrl() == "" {
				artist.SetImageUrl(cov)
			}
			albums = append(albums, pluginv1.MusicAlbumRef_builder{
				Id:         proto.String(strconv.FormatInt(it.CollectionID, 10)),
				Name:       proto.String(it.CollectionName),
				ImageUrl:   proto.String(cov),
				Released:   proto.String(rel),
				TrackCount: proto.Int32(it.TrackCount),
			}.Build())
		}
	}
	if artist == nil {
		return nil, connect.NewError(connect.CodeNotFound, "artist not found")
	}
	return pluginv1.GetMusicArtistResponse_builder{Artist: artist, Albums: albums}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(context.Context, *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "playlists not supported")
}

func (p *plugin) GetMusicUserLibrary(context.Context, *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
}

func (p *plugin) GetMusicStationTracks(context.Context, *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "stations not supported")
}

func (p *plugin) GetMusicTrackComments(context.Context, *pluginv1.GetMusicTrackCommentsRequest) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	return &pluginv1.GetMusicTrackCommentsResponse{}, nil
}

func (p *plugin) SetMusicFavorite(context.Context, *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "favorites not supported")
}

func (p *plugin) CheckMusicLiked(context.Context, *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	return &pluginv1.CheckMusicLikedResponse{}, nil
}

func (p *plugin) ManageMusicPlaylist(context.Context, *pluginv1.ManageMusicPlaylistRequest) (*pluginv1.ManageMusicPlaylistResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "playlist management not supported")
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

// Command music-netease is the NetEase Cloud Music WASM plugin for Mavio.
// It provides Chinese music metadata, charts, public/personal playlists,
// lyrics (LRC/YRC + translation), preview URLs, and a per-user QR/Cookie
// settings page isolated by Mavio-User-Id.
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
	"google.golang.org/protobuf/types/known/durationpb"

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

const defaultAPIBase = "https://music.163.com"

func init() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMetadataProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterListProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterLyricsProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMediaSourceProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAccountLinkServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMusicPlatformServiceHandler(guest.Server(), p)
}

type config struct {
	APIBase          string `json:"api_base"`
	Cookie           string `json:"cookie"`
	PreferredQuality string `json:"preferred_quality"`
}

type neteaseLikedCache struct {
	uid string
	ids []string
	set map[string]struct{}
	at  time.Time
}

type neteaseCachedMVStream struct {
	resp *pluginv1.GetMusicVideoStreamResponse
	at   time.Time
}

type plugin struct {
	mu            sync.RWMutex
	cfg           config
	httpClient    *http.Client
	deviceID      string
	nmtid         string
	likedCaches   map[string]*neteaseLikedCache
	mvStreamCache map[string]neteaseCachedMVStream
}

func newPlugin() *plugin {
	return &plugin{
		cfg:         config{APIBase: defaultAPIBase, PreferredQuality: "exhigh"},
		deviceID:    generateNeteaseDeviceID(),
		likedCaches: make(map[string]*neteaseLikedCache),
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
	cfg.APIBase = strings.TrimSuffix(strings.TrimSpace(cfg.APIBase), "/")
	if cfg.APIBase == "" {
		cfg.APIBase = defaultAPIBase
	}
	if cfg.PreferredQuality == "" {
		cfg.PreferredQuality = "exhigh"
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

func (p *plugin) apiBase() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.cfg.APIBase
}

func (p *plugin) doGet(ctx context.Context, endpoint string) ([]byte, error) {
	reqCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, 3500*time.Millisecond)
		defer cancel()
	} else if d, ok := ctx.Deadline(); ok && time.Until(d) > 3500*time.Millisecond {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, 3500*time.Millisecond)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.apiBase()+endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://music.163.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	if c := p.resolvedCookie(ctx); c != "" {
		req.Header.Set("Cookie", c)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("netease status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// ============================================================================
// MetadataProviderService
// ============================================================================

type neteaseSong struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Duration int64  `json:"duration"`
	DT       int64  `json:"dt"`
	Artists  []struct {
		ID    int64    `json:"id"`
		Name  string   `json:"name"`
		Alias []string `json:"alias"`
	} `json:"artists"`
	AR []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"ar"`
	Album struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		PicURL      string `json:"picUrl"`
		PublishTime int64  `json:"publishTime"`
	} `json:"album"`
	AL struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		PicURL string `json:"picUrl"`
	} `json:"al"`
	Fee       int   `json:"fee"`
	MV        int64 `json:"mv"`
	MVID      int64 `json:"mvid"`
	Privilege *struct {
		ID int64 `json:"id"`
		ST int   `json:"st"`
		PL int   `json:"pl"`
	} `json:"privilege,omitempty"`
}

func (s neteaseSong) mvID() string {
	if s.MV > 0 {
		return strconv.FormatInt(s.MV, 10)
	}
	if s.MVID > 0 {
		return strconv.FormatInt(s.MVID, 10)
	}
	return ""
}

func (s neteaseSong) isUnavailable() bool {
	if s.Privilege != nil {
		return s.Privilege.ST < 0 || s.Privilege.PL <= 0
	}
	return false
}

func (s neteaseSong) artistNames() []string {
	var out []string
	for _, a := range s.Artists {
		if a.Name != "" {
			out = append(out, a.Name)
		}
	}
	if len(out) == 0 {
		for _, a := range s.AR {
			if a.Name != "" {
				out = append(out, a.Name)
			}
		}
	}
	return out
}

func (s neteaseSong) albumName() string {
	if s.Album.Name != "" {
		return s.Album.Name
	}
	return s.AL.Name
}

func (s neteaseSong) picURL() string {
	if s.Album.PicURL != "" {
		return s.Album.PicURL
	}
	return s.AL.PicURL
}

func (s neteaseSong) durationMS() int64 {
	if s.Duration > 0 {
		return s.Duration
	}
	return s.DT
}

func (p *plugin) searchSongs(ctx context.Context, query string, limit int) ([]neteaseSong, error) {
	params := url.Values{}
	params.Set("s", query)
	params.Set("type", "1")
	params.Set("limit", strconv.Itoa(limit))
	params.Set("total", "true")
	raw, err := p.doGet(ctx, "/api/cloudsearch/pc?"+params.Encode())
	if err != nil {
		raw, err = p.doGet(ctx, "/api/search/get/web?"+params.Encode())
		if err != nil {
			return nil, err
		}
	}
	var payload struct {
		Result struct {
			Songs []neteaseSong `json:"songs"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return payload.Result.Songs, nil
}

func (p *plugin) Search(ctx context.Context, req *pluginv1.SearchRequest) (*pluginv1.SearchResponse, error) {
	q := strings.TrimSpace(req.GetLookup().GetName())
	if q == "" {
		return &pluginv1.SearchResponse{}, nil
	}
	songs, err := p.searchSongs(ctx, q, 10)
	if err != nil {
		return &pluginv1.SearchResponse{}, nil
	}
	results := make([]*pluginv1.SearchResult, 0, len(songs))
	for _, s := range songs {
		year := int32(0)
		if s.Album.PublishTime > 0 {
			year = int32(time.UnixMilli(s.Album.PublishTime).UTC().Year())
		}
		results = append(results, pluginv1.SearchResult_builder{
			Name:        proto.String(s.Name),
			Year:        proto.Int32(year),
			Overview:    proto.String(strings.Join(s.artistNames(), " / ")),
			ExternalIds: map[string]string{"netease": strconv.FormatInt(s.ID, 10)},
			ImageUrl:    proto.String(s.picURL()),
		}.Build())
	}
	return pluginv1.SearchResponse_builder{Results: results}.Build(), nil
}

func (p *plugin) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	lookup := req.GetLookup()
	if lookup == nil {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	id := lookup.GetExternalIds()["netease"]
	if id == "" && lookup.GetName() != "" {
		songs, err := p.searchSongs(ctx, lookup.GetName(), 1)
		if err == nil && len(songs) > 0 {
			id = strconv.FormatInt(songs[0].ID, 10)
		}
	}
	if id == "" {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	raw, err := p.doGet(ctx, "/api/song/detail?ids=["+url.QueryEscape(id)+"]")
	if err != nil {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	var payload struct {
		Songs []neteaseSong `json:"songs"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || len(payload.Songs) == 0 {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	s := payload.Songs[0]
	var imgs []*pluginv1.RemoteImage
	if pic := s.picURL(); pic != "" {
		imgs = append(imgs, pluginv1.RemoteImage_builder{
			Kind: pluginv1.ImageKind_IMAGE_KIND_PRIMARY.Enum(),
			Url:  proto.String(pic),
		}.Build())
	}
	meta := pluginv1.Metadata_builder{
		Name:        proto.String(s.Name),
		Artists:     s.artistNames(),
		ExternalIds: map[string]string{"netease": strconv.FormatInt(s.ID, 10)},
		Images:      imgs,
	}.Build()
	return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(true), Metadata: meta}.Build(), nil
}

// ============================================================================
// DiscoveryProviderService & ListProviderService
// ============================================================================

var neteaseCharts = map[string]struct {
	id   string
	name string
}{
	"netease_hot":      {id: "3778678", name: "NetEase Hot Songs"},
	"netease_new":      {id: "3779629", name: "NetEase New Songs"},
	"netease_soaring":  {id: "19723756", name: "NetEase Soaring Chart"},
	"netease_original": {id: "2884035", name: "NetEase Original Chart"},
}

func (p *plugin) ListCatalogs(context.Context, *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	catalogs := []*pluginv1.Catalog{
		pluginv1.Catalog_builder{Id: proto.String("netease_hot"), Name: proto.String("NetEase Hot Songs"), Kind: pluginv1.CatalogKind_CATALOG_KIND_POPULAR.Enum(), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK}}.Build(),
		pluginv1.Catalog_builder{Id: proto.String("netease_new"), Name: proto.String("NetEase New Songs"), Kind: pluginv1.CatalogKind_CATALOG_KIND_UPCOMING.Enum(), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK}}.Build(),
		pluginv1.Catalog_builder{Id: proto.String("netease_soaring"), Name: proto.String("NetEase Soaring Chart"), Kind: pluginv1.CatalogKind_CATALOG_KIND_TRENDING.Enum(), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK}}.Build(),
		pluginv1.Catalog_builder{Id: proto.String("netease_original"), Name: proto.String("NetEase Original Chart"), Kind: pluginv1.CatalogKind_CATALOG_KIND_TOP_RATED.Enum(), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK}}.Build(),
	}
	return pluginv1.ListCatalogsResponse_builder{Catalogs: catalogs}.Build(), nil
}

func (p *plugin) fetchPlaylistTracks(ctx context.Context, playlistID string) ([]neteaseSong, error) {
	raw, err := p.doGet(ctx, "/api/v6/playlist/detail?id="+url.QueryEscape(playlistID)+"&n=50")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Playlist struct {
			Tracks []neteaseSong `json:"tracks"`
		} `json:"playlist"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return payload.Playlist.Tracks, nil
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	chart, ok := neteaseCharts[req.GetCatalog()]
	if !ok {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown catalog %q", req.GetCatalog())
	}
	tracks, err := p.fetchPlaylistTracks(ctx, chart.id)
	if err != nil {
		return &pluginv1.DiscoverResponse{}, nil
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(tracks))
	for i, t := range tracks {
		name := t.Name
		if arts := t.artistNames(); len(arts) > 0 {
			name = strings.Join(arts, " / ") + " - " + t.Name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: map[string]string{"netease": strconv.FormatInt(t.ID, 10)},
			PosterUrl:   proto.String(t.picURL()),
			Popularity:  proto.Float64(float64(100 - i)),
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
	songs, err := p.searchSongs(ctx, req.GetQuery(), 20)
	if err != nil {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(songs))
	for _, s := range songs {
		name := s.Name
		if arts := s.artistNames(); len(arts) > 0 {
			name = strings.Join(arts, " / ") + " - " + s.Name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: map[string]string{"netease": strconv.FormatInt(s.ID, 10)},
			PosterUrl:   proto.String(s.picURL()),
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
				Id:          proto.String("netease_playlist"),
				Name:        proto.String("NetEase Playlist"),
				Description: proto.String("Sync tracks from a NetEase Cloud Music playlist by ID"),
				Kinds:       []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
				Subject:     pluginv1.ListSubject_LIST_SUBJECT_NONE.Enum(),
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) FetchList(ctx context.Context, req *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	plID := "3778678"
	if raw, ok := req.GetParamsJson()["id"]; ok {
		var s string
		if json.Unmarshal([]byte(raw), &s) == nil && s != "" {
			plID = s
		}
	}
	tracks, err := p.fetchPlaylistTracks(ctx, plID)
	if err != nil {
		return &pluginv1.FetchListResponse{}, nil
	}
	entries := make([]*pluginv1.ListEntry, 0, len(tracks))
	for _, t := range tracks {
		entries = append(entries, pluginv1.ListEntry_builder{
			Kind:        pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(t.Name),
			ExternalIds: map[string]string{"netease": strconv.FormatInt(t.ID, 10)},
			ImageUrl:    proto.String(t.picURL()),
		}.Build())
	}
	return pluginv1.FetchListResponse_builder{Entries: entries}.Build(), nil
}

// ============================================================================
// LyricsProviderService
// ============================================================================

func (p *plugin) SearchLyrics(ctx context.Context, req *pluginv1.SearchLyricsRequest) (*pluginv1.SearchLyricsResponse, error) {
	q := strings.TrimSpace(req.GetName())
	if len(req.GetArtists()) > 0 {
		q = req.GetArtists()[0] + " " + q
	}
	songs, err := p.searchSongs(ctx, q, 5)
	if err != nil {
		return &pluginv1.SearchLyricsResponse{}, nil
	}
	out := make([]*pluginv1.RemoteLyrics, 0, len(songs))
	for i, s := range songs {
		out = append(out, pluginv1.RemoteLyrics_builder{
			Id:       proto.String(strconv.FormatInt(s.ID, 10)),
			Name:     proto.String(s.Name),
			Artists:  s.artistNames(),
			Album:    proto.String(s.albumName()),
			Duration: durationpb.New(time.Duration(s.durationMS()) * time.Millisecond),
			Synced:   proto.Bool(true),
			Score:    proto.Float64(max(0.5, 0.95-float64(i)*0.08)),
		}.Build())
	}
	return pluginv1.SearchLyricsResponse_builder{Lyrics: out}.Build(), nil
}

type neteaseLyricPayload struct {
	LRC struct {
		Lyric string `json:"lyric"`
	} `json:"lrc"`
	YRC struct {
		Lyric string `json:"lyric"`
	} `json:"yrc"`
	TLyric struct {
		Lyric string `json:"lyric"`
	} `json:"tlyric"`
	YTLRC struct {
		Lyric string `json:"lyric"`
	} `json:"ytlrc"`
	RomaLRC struct {
		Lyric string `json:"lyric"`
	} `json:"romalrc"`
	YRomaLRC struct {
		Lyric string `json:"lyric"`
	} `json:"yromalrc"`
}

func buildNeteaseLyricsResponse(payload neteaseLyricPayload, fallbackTrans string) *pluginv1.DownloadLyricsResponse {
	lrc := strings.TrimSpace(payload.LRC.Lyric)
	yrc := strings.TrimSpace(payload.YRC.Lyric)
	tlyric := strings.TrimSpace(payload.TLyric.Lyric)
	if tlyric == "" {
		tlyric = fallbackTrans
	}
	ytlrc := strings.TrimSpace(payload.YTLRC.Lyric)
	romalrc := strings.TrimSpace(payload.RomaLRC.Lyric)
	yromalrc := strings.TrimSpace(payload.YRomaLRC.Lyric)

	content := lrc
	format := "lrc"
	translation := tlyric
	romanization := romalrc
	if yrc != "" && strings.Contains(yrc, "(") && strings.Contains(yrc, "[") {
		content = yrc
		format = "yrc"
		if ytlrc != "" {
			translation = ytlrc
		}
		if yromalrc != "" {
			romanization = yromalrc
		}
	}
	if content == "" {
		return nil
	}
	synced := format == "yrc" || strings.Contains(content, "[0") || strings.Contains(content, "[1") || strings.Contains(content, "[2")
	return pluginv1.DownloadLyricsResponse_builder{
		Content:      proto.String(content),
		Synced:       proto.Bool(synced),
		Translation:  proto.String(translation),
		Romanization: proto.String(romanization),
		Format:       proto.String(format),
	}.Build()
}

func (p *plugin) DownloadLyrics(ctx context.Context, req *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	id := strings.TrimSpace(req.GetId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing song id")
	}

	// 1. Desktop EAPI /api/song/lyric/v1 is the only endpoint that returns
	// word-timed YRC + YTLRC lyrics (especially when signed in).
	var desktopFallbackTrans string
	if p.resolvedCookie(ctx) != "" {
		if raw, err := p.postEAPI(ctx, "/api/song/lyric/v1", map[string]any{
			"id":  id,
			"cp":  false,
			"tv":  0,
			"lv":  0,
			"rv":  0,
			"kv":  0,
			"yv":  0,
			"ytv": 0,
			"yrv": 0,
		}, false); err == nil {
			var desktop neteaseLyricPayload
			if json.Unmarshal(raw, &desktop) == nil {
				desktopFallbackTrans = strings.TrimSpace(desktop.TLyric.Lyric)
				if res := buildNeteaseLyricsResponse(desktop, ""); res != nil {
					return res, nil
				}
			}
		}
	}

	// 2. Web /api/song/lyric fallback (works anonymously and in mocks).
	raw, err := p.doGet(ctx, "/api/song/lyric?id="+url.QueryEscape(id)+"&lv=-1&tv=-1&rv=-1&yv=-1")
	if err != nil {
		return nil, err
	}
	var payload neteaseLyricPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if res := buildNeteaseLyricsResponse(payload, desktopFallbackTrans); res != nil {
		return res, nil
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no lyrics found for %s", id)
}

// ============================================================================
// MediaSourceProviderService
// ============================================================================

func (p *plugin) GetMediaSources(ctx context.Context, req *pluginv1.GetMediaSourcesRequest) (*pluginv1.GetMediaSourcesResponse, error) {
	if kind := req.GetKind(); kind != pluginv1.MediaKind_MEDIA_KIND_UNSPECIFIED && kind != pluginv1.MediaKind_MEDIA_KIND_TRACK {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	id := req.GetExternalIds()["netease"]
	if id == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	st, err := p.GetMusicStream(ctx, pluginv1.GetMusicStreamRequest_builder{
		TrackId: proto.String(id),
	}.Build())
	if err != nil || st.GetUrl() == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	return pluginv1.GetMediaSourcesResponse_builder{
		Sources: []*pluginv1.RemoteMediaSource{
			pluginv1.RemoteMediaSource_builder{
				Id:   proto.String("netease-" + id),
				Name: proto.String(st.GetSourceName()),
				Url:  proto.String(st.GetUrl()),
			}.Build(),
		},
	}.Build(), nil
}

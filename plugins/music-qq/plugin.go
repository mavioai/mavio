// Command music-qq is the QQ Music WASM plugin for Mavio.
// It provides Chinese music metadata, charts, playlists, synced lyrics,
// preview URLs, and a per-user Cookie login settings page isolated by
// Mavio-User-Id.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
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

const (
	defaultAPIBase   = "https://u.y.qq.com"
	defaultLyricBase = "https://c.y.qq.com"
)

func init() {
	p := newPlugin()
	guest.Handle(pluginv1connect.NewPluginServiceHandler(p))
	guest.Handle(pluginv1connect.NewMetadataProviderServiceHandler(p))
	guest.Handle(pluginv1connect.NewDiscoveryProviderServiceHandler(p))
	guest.Handle(pluginv1connect.NewListProviderServiceHandler(p))
	guest.Handle(pluginv1connect.NewLyricsProviderServiceHandler(p))
	guest.Handle(pluginv1connect.NewMediaSourceProviderServiceHandler(p))
	guest.HandleHTTP(p.httpHandler())
}

type config struct {
	APIBase   string `json:"api_base"`
	LyricBase string `json:"lyric_base"`
	Cookie    string `json:"cookie"`
}

type plugin struct {
	mu          sync.RWMutex
	cfg         config
	userCookies map[string]string
	httpClient  *http.Client
}

func newPlugin() *plugin {
	return &plugin{
		cfg:         config{APIBase: defaultAPIBase, LyricBase: defaultLyricBase},
		userCookies: map[string]string{},
	}
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var cfg config
	if req.GetConfigJson() != "" {
		if err := json.Unmarshal([]byte(req.GetConfigJson()), &cfg); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("configuration: %w", err))
		}
	}
	cfg.APIBase = strings.TrimSuffix(strings.TrimSpace(cfg.APIBase), "/")
	if cfg.APIBase == "" {
		cfg.APIBase = defaultAPIBase
	}
	cfg.LyricBase = strings.TrimSuffix(strings.TrimSpace(cfg.LyricBase), "/")
	if cfg.LyricBase == "" {
		cfg.LyricBase = defaultLyricBase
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

func (p *plugin) bases() (apiBase, lyricBase string) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.cfg.APIBase, p.cfg.LyricBase
}

func (p *plugin) cookieFor(userID string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if userID != "" {
		if c, ok := p.userCookies[userID]; ok && c != "" {
			return c
		}
	}
	return p.cfg.Cookie
}

func (p *plugin) postMusicu(ctx context.Context, body map[string]any, userID string) ([]byte, error) {
	apiBase, _ := p.bases()
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/cgi-bin/musicu.fcg", bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")
	if c := p.cookieFor(userID); c != "" {
		req.Header.Set("Cookie", c)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qqmusic status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

type qqSong struct {
	MID      string `json:"mid"`
	Title    string `json:"title"`
	Name     string `json:"name"`
	Interval int    `json:"interval"`
	TimePub  string `json:"time_public"`
	Singer   []struct {
		MID  string `json:"mid"`
		Name string `json:"name"`
	} `json:"singer"`
	Album struct {
		MID  string `json:"mid"`
		Name string `json:"name"`
	} `json:"album"`
}

func (s qqSong) displayName() string {
	if s.Title != "" {
		return s.Title
	}
	return s.Name
}

func (s qqSong) artists() []string {
	out := make([]string, 0, len(s.Singer))
	for _, a := range s.Singer {
		if a.Name != "" {
			out = append(out, a.Name)
		}
	}
	return out
}

func (s qqSong) coverURL() string {
	if s.Album.MID == "" {
		return ""
	}
	return "https://y.gtimg.cn/music/photo_new/T002R500x500M000" + s.Album.MID + ".jpg"
}

func (p *plugin) searchSongs(ctx context.Context, query string, limit int) ([]qqSong, error) {
	raw, err := p.postMusicu(ctx, map[string]any{
		"req": map[string]any{
			"module": "music.search.SearchCgiService",
			"method": "DoSearchForQQMusicDesktop",
			"param": map[string]any{
				"query":        query,
				"page_num":     1,
				"num_per_page": limit,
				"search_type":  0,
			},
		},
	}, "")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Req struct {
			Data struct {
				Body struct {
					Song struct {
						List []qqSong `json:"list"`
					} `json:"song"`
				} `json:"body"`
			} `json:"data"`
		} `json:"req"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return resp.Req.Data.Body.Song.List, nil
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
	out := make([]*pluginv1.SearchResult, 0, len(songs))
	for _, s := range songs {
		out = append(out, pluginv1.SearchResult_builder{
			Name:        proto.String(s.displayName()),
			Year:        proto.Int32(int32(parseYear(s.TimePub))),
			Overview:    proto.String(strings.Join(s.artists(), " / ")),
			ExternalIds: map[string]string{"qqmusic": s.MID},
			ImageUrl:    proto.String(s.coverURL()),
		}.Build())
	}
	return pluginv1.SearchResponse_builder{Results: out}.Build(), nil
}

func (p *plugin) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	lookup := req.GetLookup()
	if lookup == nil {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	mid := lookup.GetExternalIds()["qqmusic"]
	var song *qqSong
	if mid == "" && lookup.GetName() != "" {
		songs, err := p.searchSongs(ctx, lookup.GetName(), 1)
		if err == nil && len(songs) > 0 {
			song = &songs[0]
			mid = song.MID
		}
	}
	if mid == "" {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	if song == nil {
		songs, err := p.searchSongs(ctx, mid, 1)
		if err == nil && len(songs) > 0 {
			song = &songs[0]
		}
	}
	if song == nil {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	var imgs []*pluginv1.RemoteImage
	if c := song.coverURL(); c != "" {
		imgs = append(imgs, pluginv1.RemoteImage_builder{Kind: pluginv1.ImageKind_IMAGE_KIND_PRIMARY.Enum(), Url: proto.String(c)}.Build())
	}
	meta := pluginv1.Metadata_builder{
		Name:           proto.String(song.displayName()),
		Artists:        song.artists(),
		ProductionYear: proto.Int32(int32(parseYear(song.TimePub))),
		ExternalIds:    map[string]string{"qqmusic": song.MID},
		Images:         imgs,
	}.Build()
	return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(true), Metadata: meta}.Build(), nil
}

var qqCharts = map[string]int{
	"qq_hot": 26, // Hot Songs
	"qq_new": 27, // New Songs
	"qq_pop": 4,  // Pop Index
}

func (p *plugin) ListCatalogs(context.Context, *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{
		Catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{Id: proto.String("qq_hot"), Name: proto.String("QQ Music Hot Chart"), Kind: pluginv1.CatalogKind_CATALOG_KIND_POPULAR.Enum(), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK}}.Build(),
			pluginv1.Catalog_builder{Id: proto.String("qq_new"), Name: proto.String("QQ Music New Songs"), Kind: pluginv1.CatalogKind_CATALOG_KIND_UPCOMING.Enum(), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK}}.Build(),
			pluginv1.Catalog_builder{Id: proto.String("qq_pop"), Name: proto.String("QQ Music Pop Index"), Kind: pluginv1.CatalogKind_CATALOG_KIND_TRENDING.Enum(), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK}}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) fetchChart(ctx context.Context, topID int) ([]qqSong, error) {
	raw, err := p.postMusicu(ctx, map[string]any{
		"detail": map[string]any{
			"module": "musicToplist.ToplistInfoServer",
			"method": "GetDetail",
			"param": map[string]any{
				"topId":  topID,
				"offset": 0,
				"num":    50,
			},
		},
	}, "")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Detail struct {
			Data struct {
				SongInfoList []qqSong `json:"songInfoList"`
			} `json:"data"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return payload.Detail.Data.SongInfoList, nil
}

func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	topID, ok := qqCharts[req.GetCatalog()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown catalog %q", req.GetCatalog()))
	}
	songs, err := p.fetchChart(ctx, topID)
	if err != nil {
		return &pluginv1.DiscoverResponse{}, nil
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(songs))
	for i, s := range songs {
		name := s.displayName()
		if arts := s.artists(); len(arts) > 0 {
			name = strings.Join(arts, " / ") + " - " + name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: map[string]string{"qqmusic": s.MID},
			PosterUrl:   proto.String(s.coverURL()),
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
		name := s.displayName()
		if arts := s.artists(); len(arts) > 0 {
			name = strings.Join(arts, " / ") + " - " + name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: map[string]string{"qqmusic": s.MID},
			PosterUrl:   proto.String(s.coverURL()),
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
	return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("people not supported"))
}

func (p *plugin) GetCollection(context.Context, *pluginv1.GetCollectionRequest) (*pluginv1.GetCollectionResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("collections not supported"))
}

func (p *plugin) ListSources(context.Context, *pluginv1.ListSourcesRequest) (*pluginv1.ListSourcesResponse, error) {
	return pluginv1.ListSourcesResponse_builder{
		Sources: []*pluginv1.ListSource{
			pluginv1.ListSource_builder{
				Id:          proto.String("qq_hot_chart"),
				Name:        proto.String("QQ Music Hot Chart"),
				Description: proto.String("Tracks from the QQ Music Hot Chart"),
				Kinds:       []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
				Subject:     pluginv1.ListSubject_LIST_SUBJECT_NONE.Enum(),
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) FetchList(ctx context.Context, _ *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	songs, err := p.fetchChart(ctx, 26)
	if err != nil {
		return &pluginv1.FetchListResponse{}, nil
	}
	entries := make([]*pluginv1.ListEntry, 0, len(songs))
	for _, s := range songs {
		entries = append(entries, pluginv1.ListEntry_builder{
			Kind:        pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(s.displayName()),
			ExternalIds: map[string]string{"qqmusic": s.MID},
			ImageUrl:    proto.String(s.coverURL()),
		}.Build())
	}
	return pluginv1.FetchListResponse_builder{Entries: entries}.Build(), nil
}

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
			Id:       proto.String(s.MID),
			Name:     proto.String(s.displayName()),
			Artists:  s.artists(),
			Album:    proto.String(s.Album.Name),
			Duration: durationpb.New(time.Duration(s.Interval) * time.Second),
			Synced:   proto.Bool(true),
			Score:    proto.Float64(max(0.5, 0.95-float64(i)*0.08)),
		}.Build())
	}
	return pluginv1.SearchLyricsResponse_builder{Lyrics: out}.Build(), nil
}

func (p *plugin) DownloadLyrics(ctx context.Context, req *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	mid := strings.TrimSpace(req.GetId())
	if mid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("missing song mid"))
	}
	_, lyricBase := p.bases()
	u := lyricBase + "/lyric/fcgi-bin/fcg_query_lyric_new.fcg?format=json&nobase64=0&songmid=" + url.QueryEscape(mid)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Referer", "https://y.qq.com/")
	resp, err := p.client().Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qqmusic lyrics status %d", resp.StatusCode)
	}
	var payload struct {
		Lyric string `json:"lyric"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	decoded, err := base64.StdEncoding.DecodeString(payload.Lyric)
	if err != nil {
		decoded = []byte(payload.Lyric)
	}
	content := strings.TrimSpace(string(decoded))
	if content == "" {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no lyrics for %s", mid))
	}
	return pluginv1.DownloadLyricsResponse_builder{
		Content: proto.String(content),
		Synced:  proto.Bool(strings.Contains(content, "[0")),
	}.Build(), nil
}

func (p *plugin) GetMediaSources(ctx context.Context, req *pluginv1.GetMediaSourcesRequest) (*pluginv1.GetMediaSourcesResponse, error) {
	if kind := req.GetKind(); kind != pluginv1.MediaKind_MEDIA_KIND_UNSPECIFIED && kind != pluginv1.MediaKind_MEDIA_KIND_TRACK {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	mid := req.GetExternalIds()["qqmusic"]
	if mid == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	raw, err := p.postMusicu(ctx, map[string]any{
		"req_0": map[string]any{
			"module": "vkey.GetVkeyServer",
			"method": "CgiGetVkey",
			"param": map[string]any{
				"guid":      "mavio",
				"songmid":   []string{mid},
				"songtype":  []int{0},
				"uin":       "0",
				"loginflag": 1,
				"platform":  "20",
			},
		},
	}, "")
	if err != nil {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	var payload struct {
		Req0 struct {
			Data struct {
				SIP        []string `json:"sip"`
				MidURLInfo []struct {
					PURL string `json:"purl"`
				} `json:"midurlinfo"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	var sources []*pluginv1.RemoteMediaSource
	sip := "https://isure.stream.qqmusic.qq.com/"
	if len(payload.Req0.Data.SIP) > 0 && payload.Req0.Data.SIP[0] != "" {
		sip = payload.Req0.Data.SIP[0]
	}
	for _, info := range payload.Req0.Data.MidURLInfo {
		if info.PURL == "" {
			continue
		}
		sources = append(sources, pluginv1.RemoteMediaSource_builder{
			Id:   proto.String("qq-" + mid),
			Name: proto.String("QQ Music Stream"),
			Url:  proto.String(sip + info.PURL),
		}.Build())
	}
	return pluginv1.GetMediaSourcesResponse_builder{Sources: sources}.Build(), nil
}

func (p *plugin) httpHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, r *http.Request) {
		uid := r.Header.Get("Mavio-User-Id")
		loggedIn := p.cookieFor(uid) != ""
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>QQ Music</title></head>
<body style="font-family:system-ui,sans-serif;padding:20px;max-width:560px">
<h2>QQ Music Account</h2>
<p>Status: <strong>%s</strong> (anonymous charts, metadata and lyrics work without signing in).</p>
<form method="POST" action="cookie">
<label>Personal Cookie:<br>
<textarea name="cookie" rows="3" style="width:100%%;margin:8px 0"></textarea></label><br>
<button type="submit">Save Cookie for My Account</button>
</form></body></html>`, map[bool]string{true: "Connected", false: "Anonymous"}[loggedIn])
	})
	mux.HandleFunc("POST /cookie", func(w http.ResponseWriter, r *http.Request) {
		uid := r.Header.Get("Mavio-User-Id")
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		cookie := strings.TrimSpace(r.FormValue("cookie"))
		p.mu.Lock()
		if uid != "" {
			if cookie == "" {
				delete(p.userCookies, uid)
			} else {
				p.userCookies[uid] = cookie
			}
		} else {
			p.cfg.Cookie = cookie
		}
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	return mux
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

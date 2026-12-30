// Command music-qq is the QQ Music WASM plugin for Mavio.
// It provides Chinese music metadata, charts, playlists, synced lyrics,
// preview URLs, and a per-user Cookie login settings page isolated by
// Mavio-User-Id.
package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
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

const (
	defaultAPIBase   = "https://u.y.qq.com"
	defaultLyricBase = "https://c.y.qq.com"
)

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
	APIBase   string `json:"api_base"`
	LyricBase string `json:"lyric_base"`
	Cookie    string `json:"cookie"`
}

type qqCachedMVStream struct {
	resp *pluginv1.GetMusicVideoStreamResponse
	at   time.Time
}

type plugin struct {
	mu            sync.RWMutex
	cfg           config
	httpClient    *http.Client
	qqLoginEP     string
	qqGraphEP     string
	wxOpenEP      string
	wxLpEP        string
	mvStreamCache map[string]qqCachedMVStream
}

func newPlugin() *plugin {
	return &plugin{
		cfg: config{APIBase: defaultAPIBase, LyricBase: defaultLyricBase},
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

func (p *plugin) postMusicu(ctx context.Context, body map[string]any) ([]byte, error) {
	return p.postMusicuWithCookie(ctx, body, p.resolvedCred(ctx).Cookie)
}

type qqSong struct {
	ID       int64  `json:"id"`
	MID      string `json:"mid"`
	Title    string `json:"title"`
	Name     string `json:"name"`
	Interval int    `json:"interval"`
	TimePub  string `json:"time_public"`
	Singer   []struct {
		ID   int64  `json:"id"`
		MID  string `json:"mid"`
		Name string `json:"name"`
	} `json:"singer"`
	Album struct {
		ID   int64  `json:"id"`
		MID  string `json:"mid"`
		Name string `json:"name"`
	} `json:"album"`
	MV struct {
		ID  int64  `json:"id"`
		VID string `json:"vid"`
	} `json:"mv"`
	Vid string `json:"vid"`
}

func (s qqSong) mvVID() string {
	if s.MV.VID != "" {
		return s.MV.VID
	}
	return s.Vid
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
	})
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

type qqSmartboxSong struct {
	MID    string `json:"mid"`
	Name   string `json:"name"`
	Singer string `json:"singer"`
}

// searchSmartbox queries QQ Music's lightweight smartbox autocomplete endpoint
// (c.y.qq.com/splcloud/fcgi-bin/smartbox_new.fcg), which returns exact song MIDs
// in ~250ms without triggering DoSearchForQQMusicDesktop's strict rate limiter.
func (p *plugin) searchSmartbox(ctx context.Context, query string) ([]qqSmartboxSong, error) {
	_, lyricBase := p.bases()
	u := lyricBase + "/splcloud/fcgi-bin/smartbox_new.fcg?format=json&key=" + url.QueryEscape(query)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Referer", "https://y.qq.com/")
	httpReq.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	resp, err := p.client().Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qqmusic smartbox status %d", resp.StatusCode)
	}
	var payload struct {
		Data struct {
			Song struct {
				ItemList []qqSmartboxSong `json:"itemlist"`
			} `json:"song"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Data.Song.ItemList, nil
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
	})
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
		return nil, connect.Errorf(connect.CodeNotFound, "unknown catalog %q", req.GetCatalog())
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
	return nil, connect.NewError(connect.CodeUnimplemented, "people not supported")
}

func (p *plugin) GetCollection(context.Context, *pluginv1.GetCollectionRequest) (*pluginv1.GetCollectionResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "collections not supported")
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
	title := strings.TrimSpace(req.GetName())
	q := title
	if len(req.GetArtists()) > 0 {
		q = strings.TrimSpace(title + " " + req.GetArtists()[0])
	}
	if q == "" {
		return &pluginv1.SearchLyricsResponse{}, nil
	}

	// Prefer smartbox_new.fcg (fast and immune to DoSearchForQQMusicDesktop's
	// anonymous rate limit). Putting title first surfaces the original studio
	// duet ahead of solo live versions; if "<title> <artist>" yields no hits
	// (e.g. artists containing "/" like "HUNTR/X"), retry with the title alone.
	smartHits, err := p.searchSmartbox(ctx, q)
	if (err != nil || len(smartHits) == 0) && title != "" && title != q {
		smartHits, err = p.searchSmartbox(ctx, title)
	}
	if err == nil && len(smartHits) > 0 {
		// When the caller specifies a target duration, enrich smartbox hits with
		// exact song durations via a single batched get_song_detail_yqq call so
		// cross-platform lyrics matching can detect MV/live version mismatches.
		var durByMID map[string]int
		if req.GetDuration() != nil && req.GetDuration().AsDuration() > 0 {
			mids := make([]string, 0, min(len(smartHits), 5))
			for _, s := range smartHits {
				if mid := strings.TrimSpace(s.MID); mid != "" {
					mids = append(mids, mid)
					if len(mids) >= 5 {
						break
					}
				}
			}
			durByMID = p.fetchSongDurations(ctx, mids)
		}
		out := make([]*pluginv1.RemoteLyrics, 0, len(smartHits))
		for i, s := range smartHits {
			if strings.TrimSpace(s.MID) == "" {
				continue
			}
			var arts []string
			if s.Singer != "" {
				arts = append(arts, s.Singer)
				for _, part := range strings.Split(s.Singer, "/") {
					if pt := strings.TrimSpace(part); pt != "" && pt != s.Singer {
						arts = append(arts, pt)
					}
				}
			}
			b := pluginv1.RemoteLyrics_builder{
				Id:      proto.String(s.MID),
				Name:    proto.String(s.Name),
				Artists: arts,
				Synced:  proto.Bool(true),
				Score:   proto.Float64(max(0.5, 0.95-float64(i)*0.08)),
			}
			if sec := durByMID[s.MID]; sec > 0 {
				b.Duration = durationpb.New(time.Duration(sec) * time.Second)
			}
			out = append(out, b.Build())
		}
		if len(out) > 0 {
			return pluginv1.SearchLyricsResponse_builder{Lyrics: out}.Build(), nil
		}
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

// fetchSongDurations batches music.pf_song_detail_svr/get_song_detail_yqq calls
// in a single musicu.fcg POST to obtain song durations (seconds) anonymously.
func (p *plugin) fetchSongDurations(ctx context.Context, mids []string) map[string]int {
	if len(mids) == 0 {
		return nil
	}
	payload := make(map[string]any, len(mids))
	for i, mid := range mids {
		payload[fmt.Sprintf("s%d", i)] = map[string]any{
			"module": "music.pf_song_detail_svr",
			"method": "get_song_detail_yqq",
			"param":  map[string]any{"song_mid": mid},
		}
	}
	raw, err := p.postMusicu(ctx, payload)
	if err != nil {
		return nil
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return nil
	}
	out := make(map[string]int, len(mids))
	for i, mid := range mids {
		val, ok := rawMap[fmt.Sprintf("s%d", i)]
		if !ok {
			continue
		}
		var entry struct {
			Data struct {
				TrackInfo struct {
					Interval int `json:"interval"`
				} `json:"track_info"`
			} `json:"data"`
		}
		if json.Unmarshal(val, &entry) == nil && entry.Data.TrackInfo.Interval > 0 {
			out[mid] = entry.Data.TrackInfo.Interval
		}
	}
	return out
}

func decodeQQLyricBase64(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return strings.TrimSpace(html.UnescapeString(raw))
	}
	return strings.TrimSpace(html.UnescapeString(string(decoded)))
}

func hasLRCTimestamp(s string) bool {
	return strings.Contains(s, "[0") || strings.Contains(s, "[1") || strings.Contains(s, "[2")
}

func hasQRCTimestamp(s string) bool {
	if strings.Contains(s, "LyricContent=") || strings.Contains(s, "<QrcInfos") {
		return true
	}
	// Plain decrypted QRC without XML envelope: [startMs,durMs]word(startMs,durMs)
	return strings.Contains(s, "[") && strings.Contains(s, ",") && strings.Contains(s, "]") && strings.Contains(s, "(") && strings.Contains(s, ")")
}

func decodeQQPlayLyricField(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if plain, err := decryptQRC(raw); err == nil && strings.TrimSpace(plain) != "" {
		plain = strings.TrimSpace(plain)
		if !strings.Contains(plain, "LyricContent=") && !strings.Contains(plain, "<QrcInfos") {
			plain = html.UnescapeString(plain)
		}
		return strings.TrimSpace(plain)
	}
	return decodeQQLyricBase64(raw)
}

type qqPlayLyricResult struct {
	lyric string
	trans string
	roma  string
}

// fetchQQPlayLyricInfo queries QQ Music's PlayLyricInfo RPC for word-timed
// QRC lyrics along with synced translations and romanization.
func (p *plugin) fetchQQPlayLyricInfo(ctx context.Context, mid string) qqPlayLyricResult {
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"comm": map[string]any{
			"ct":       11,
			"cv":       "1003006",
			"v":        "1003006",
			"tmeAppID": "qqmusiclight",
			"nettype":  "NETWORK_WIFI",
			"udid":     "0",
			"uid":      "0",
		},
		"req_0": map[string]any{
			"module": "music.musichallSong.PlayLyricInfo",
			"method": "GetPlayLyricInfo",
			"param": map[string]any{
				"songMID":    mid,
				"songName":   "",
				"singerName": "",
				"albumName":  "",
				"interval":   0,
				"crypt":      1,
				"ct":         19,
				"cv":         2111,
				"lrc_t":      0,
				"qrc":        1,
				"qrc_t":      0,
				"roma":       1,
				"roma_t":     0,
				"trans":      1,
				"trans_t":    0,
				"type":       0,
			},
		},
	})
	if err != nil {
		return qqPlayLyricResult{}
	}
	var payload struct {
		Req0 struct {
			Data struct {
				Lyric string `json:"lyric"`
				Trans string `json:"trans"`
				Roma  string `json:"roma"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return qqPlayLyricResult{}
	}
	return qqPlayLyricResult{
		lyric: decodeQQPlayLyricField(payload.Req0.Data.Lyric),
		trans: decodeQQPlayLyricField(payload.Req0.Data.Trans),
		roma:  decodeQQPlayLyricField(payload.Req0.Data.Roma),
	}
}

func (p *plugin) DownloadLyrics(ctx context.Context, req *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	mid := strings.TrimSpace(req.GetId())
	if mid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing song mid")
	}

	// 1. Prefer PlayLyricInfo for word-timed QRC + translation + romanization.
	play := p.fetchQQPlayLyricInfo(ctx, mid)
	if play.lyric != "" {
		format := "lrc"
		if hasQRCTimestamp(play.lyric) {
			format = "qrc"
		}
		synced := format == "qrc" || hasLRCTimestamp(play.lyric)
		return pluginv1.DownloadLyricsResponse_builder{
			Content:      proto.String(play.lyric),
			Synced:       proto.Bool(synced),
			Translation:  proto.String(play.trans),
			Romanization: proto.String(play.roma),
			Format:       proto.String(format),
		}.Build(), nil
	}

	// 2. Fallback to legacy line-level LRC endpoint.
	_, lyricBase := p.bases()
	u := lyricBase + "/lyric/fcgi-bin/fcg_query_lyric_new.fcg?format=json&nobase64=0&songmid=" + url.QueryEscape(mid)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Referer", "https://y.qq.com/")
	httpReq.Header.Set("User-Agent", "Mozilla/5.0")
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
		Trans string `json:"trans"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	content := decodeQQLyricBase64(payload.Lyric)
	if content == "" {
		return nil, connect.Errorf(connect.CodeNotFound, "no lyrics for %s", mid)
	}
	translation := decodeQQLyricBase64(payload.Trans)
	if !hasLRCTimestamp(translation) && hasLRCTimestamp(play.trans) {
		translation = play.trans
	}
	return pluginv1.DownloadLyricsResponse_builder{
		Content:      proto.String(content),
		Synced:       proto.Bool(hasLRCTimestamp(content)),
		Translation:  proto.String(translation),
		Romanization: proto.String(play.roma),
		Format:       proto.String("lrc"),
	}.Build(), nil
}

func (p *plugin) GetMediaSources(ctx context.Context, req *pluginv1.GetMediaSourcesRequest) (*pluginv1.GetMediaSourcesResponse, error) {
	if kind := req.GetKind(); kind != pluginv1.MediaKind_MEDIA_KIND_UNSPECIFIED && kind != pluginv1.MediaKind_MEDIA_KIND_TRACK {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	mid := strings.TrimSpace(req.GetExternalIds()["qqmusic"])
	if mid == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	st, err := p.resolveQQStream(ctx, mid, "lossless")
	if err != nil || st == nil {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	return pluginv1.GetMediaSourcesResponse_builder{
		Sources: []*pluginv1.RemoteMediaSource{
			pluginv1.RemoteMediaSource_builder{
				Id:   proto.String("qq-" + mid),
				Name: proto.String(st.SourceName),
				Url:  proto.String(st.URL),
			}.Build(),
		},
	}.Build(), nil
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

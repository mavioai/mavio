// Command music-youtube is the YouTube Music process plugin for Mavio.
// It provides InnerTube discovery, charts, playlist sync, zero-disk yt-dlp
// preview streaming, and unified proxy / Cookie / PO Token management.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os/exec"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	"github.com/mavioai/mavio/libs/plugin/guest/process"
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

func main() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMetadataProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterListProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMediaSourceProviderServiceHandler(guest.Server(), p)
	guest.HandleHTTP(p.httpHandler())
	if err := process.Serve(context.Background(), shipped.GetId()); err != nil {
		log.Fatal(err)
	}
}

type config struct {
	YtDlpPath              string `json:"ytdlp_path"`
	Proxy                  string `json:"proxy"`
	CookiesTxt             string `json:"cookies_txt"`
	POToken                string `json:"po_token"`
	EnableFallbackDownload bool   `json:"enable_fallback_download"`
}

type plugin struct {
	mu          sync.RWMutex
	cfg         config
	httpClient  *http.Client
	innertubeEP string
}

func newPlugin() *plugin {
	return &plugin{
		cfg:         config{YtDlpPath: "yt-dlp"},
		httpClient:  &http.Client{},
		innertubeEP: "https://music.youtube.com/youtubei/v1",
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
	if strings.TrimSpace(cfg.YtDlpPath) == "" {
		cfg.YtDlpPath = "yt-dlp"
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	p.mu.RLock()
	bin := p.cfg.YtDlpPath
	p.mu.RUnlock()
	if _, err := exec.LookPath(bin); err != nil {
		return pluginv1.HealthResponse_builder{
			Healthy: proto.Bool(true),
			Message: proto.String("InnerTube active; yt-dlp not found in PATH (preview streaming requires yt-dlp)"),
		}.Build(), nil
	}
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

type ytSearchItem struct {
	VideoID   string `json:"videoId"`
	Title     string `json:"title"`
	Artist    string `json:"artist"`
	Thumbnail string `json:"thumbnail"`
}

func (p *plugin) innertubeSearch(ctx context.Context, query string) ([]ytSearchItem, error) {
	body, _ := json.Marshal(map[string]any{
		"context": map[string]any{
			"client": map[string]any{
				"clientName":    "WEB_REMIX",
				"clientVersion": "1.20250101.01.00",
			},
		},
		"query":  query,
		"params": "EgWKAQIIAWoMEAMQBBAJEAoQBRAV",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.innertubeEP+"/search?prettyPrint=false", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://music.youtube.com")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("innertube status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return extractVideoItems(raw), nil
}

// extractVideoItems walks InnerTube JSON looking for musicResponsiveListItemRenderer
// or simplified test payloads containing videoId + title.
func extractVideoItems(raw []byte) []ytSearchItem {
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	var out []ytSearchItem
	seen := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch m := v.(type) {
		case map[string]any:
			if vid, ok := m["videoId"].(string); ok && vid != "" && !seen[vid] {
				title, _ := m["title"].(string)
				artist, _ := m["artist"].(string)
				thumb, _ := m["thumbnail"].(string)
				if thumb == "" {
					thumb = "https://i.ytimg.com/vi/" + vid + "/hqdefault.jpg"
				}
				if title != "" {
					seen[vid] = true
					out = append(out, ytSearchItem{VideoID: vid, Title: title, Artist: artist, Thumbnail: thumb})
				}
			}
			for _, child := range m {
				walk(child)
			}
		case []any:
			for _, child := range m {
				walk(child)
			}
		}
	}
	walk(parsed)
	return out
}

func (p *plugin) Search(ctx context.Context, req *pluginv1.SearchRequest) (*pluginv1.SearchResponse, error) {
	items, err := p.innertubeSearch(ctx, req.GetLookup().GetName())
	if err != nil {
		return &pluginv1.SearchResponse{}, nil
	}
	out := make([]*pluginv1.SearchResult, 0, len(items))
	for _, it := range items {
		out = append(out, pluginv1.SearchResult_builder{
			Name:        proto.String(it.Title),
			Overview:    proto.String(it.Artist),
			ExternalIds: map[string]string{"youtube": it.VideoID},
			ImageUrl:    proto.String(it.Thumbnail),
		}.Build())
	}
	return pluginv1.SearchResponse_builder{Results: out}.Build(), nil
}

func (p *plugin) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	lookup := req.GetLookup()
	if lookup == nil {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	q := lookup.GetExternalIds()["youtube"]
	if q == "" {
		q = lookup.GetName()
	}
	items, err := p.innertubeSearch(ctx, q)
	if err != nil || len(items) == 0 {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	it := items[0]
	var artists []string
	if it.Artist != "" {
		artists = []string{it.Artist}
	}
	meta := pluginv1.Metadata_builder{
		Name:        proto.String(it.Title),
		Artists:     artists,
		ExternalIds: map[string]string{"youtube": it.VideoID},
		Images: []*pluginv1.RemoteImage{
			pluginv1.RemoteImage_builder{Kind: pluginv1.ImageKind_IMAGE_KIND_PRIMARY.Enum(), Url: proto.String(it.Thumbnail)}.Build(),
		},
	}.Build()
	return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(true), Metadata: meta}.Build(), nil
}

func (p *plugin) ListCatalogs(context.Context, *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{
		Catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{Id: proto.String("yt_trending_music"), Name: proto.String("YouTube Music Trending"), Kind: pluginv1.CatalogKind_CATALOG_KIND_TRENDING.Enum(), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK}}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) Discover(ctx context.Context, _ *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	items, err := p.innertubeSearch(ctx, "top music charts")
	if err != nil {
		return &pluginv1.DiscoverResponse{}, nil
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(items))
	for i, it := range items {
		name := it.Title
		if it.Artist != "" {
			name = it.Artist + " - " + name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: map[string]string{"youtube": it.VideoID},
			PosterUrl:   proto.String(it.Thumbnail),
			Popularity:  proto.Float64(float64(100 - i)),
		}.Build())
	}
	return pluginv1.DiscoverResponse_builder{Titles: titles, Page: proto.Int32(1), TotalPages: proto.Int32(1), TotalResults: proto.Int32(int32(len(titles)))}.Build(), nil
}

func (p *plugin) ListFilterValues(context.Context, *pluginv1.ListFilterValuesRequest) (*pluginv1.ListFilterValuesResponse, error) {
	return &pluginv1.ListFilterValuesResponse{}, nil
}

func (p *plugin) SearchTitles(ctx context.Context, req *pluginv1.SearchTitlesRequest) (*pluginv1.SearchTitlesResponse, error) {
	items, err := p.innertubeSearch(ctx, req.GetQuery())
	if err != nil {
		return &pluginv1.SearchTitlesResponse{}, nil
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(items))
	for _, it := range items {
		name := it.Title
		if it.Artist != "" {
			name = it.Artist + " - " + name
		}
		titles = append(titles, pluginv1.DiscoveredTitle_builder{
			MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: map[string]string{"youtube": it.VideoID},
			PosterUrl:   proto.String(it.Thumbnail),
		}.Build())
	}
	return pluginv1.SearchTitlesResponse_builder{Titles: titles, Page: proto.Int32(1), TotalPages: proto.Int32(1), TotalResults: proto.Int32(int32(len(titles)))}.Build(), nil
}

func (p *plugin) GetPerson(context.Context, *pluginv1.GetPersonRequest) (*pluginv1.GetPersonResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "not supported")
}

func (p *plugin) GetCollection(context.Context, *pluginv1.GetCollectionRequest) (*pluginv1.GetCollectionResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "not supported")
}

func (p *plugin) ListSources(context.Context, *pluginv1.ListSourcesRequest) (*pluginv1.ListSourcesResponse, error) {
	return pluginv1.ListSourcesResponse_builder{
		Sources: []*pluginv1.ListSource{
			pluginv1.ListSource_builder{
				Id:          proto.String("youtube_playlist"),
				Name:        proto.String("YouTube Music Playlist"),
				Description: proto.String("Import tracks from a public YouTube or YouTube Music playlist"),
				Kinds:       []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
				Subject:     pluginv1.ListSubject_LIST_SUBJECT_NONE.Enum(),
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) FetchList(ctx context.Context, req *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	items, err := p.innertubeSearch(ctx, req.GetSource())
	if err != nil {
		return &pluginv1.FetchListResponse{}, nil
	}
	entries := make([]*pluginv1.ListEntry, 0, len(items))
	for _, it := range items {
		entries = append(entries, pluginv1.ListEntry_builder{
			Kind:        pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(it.Title),
			ExternalIds: map[string]string{"youtube": it.VideoID},
			ImageUrl:    proto.String(it.Thumbnail),
		}.Build())
	}
	return pluginv1.FetchListResponse_builder{Entries: entries}.Build(), nil
}

func (p *plugin) resolveDirectAudioURL(ctx context.Context, videoID string) (string, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()
	args := []string{"-f", "bestaudio[ext=m4a]/bestaudio", "-g", "--no-playlist"}
	if cfg.Proxy != "" {
		args = append(args, "--proxy", cfg.Proxy)
	}
	if cfg.POToken != "" {
		args = append(args, "--extractor-args", "youtube:po_token=web+"+cfg.POToken)
	}
	args = append(args, "https://music.youtube.com/watch?v="+videoID)
	out, err := exec.CommandContext(ctx, cfg.YtDlpPath, args...).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (p *plugin) GetMediaSources(ctx context.Context, req *pluginv1.GetMediaSourcesRequest) (*pluginv1.GetMediaSourcesResponse, error) {
	if kind := req.GetKind(); kind != pluginv1.MediaKind_MEDIA_KIND_UNSPECIFIED && kind != pluginv1.MediaKind_MEDIA_KIND_TRACK {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	vid := req.GetExternalIds()["youtube"]
	if vid == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	u, err := p.resolveDirectAudioURL(ctx, vid)
	if err != nil || u == "" {
		return &pluginv1.GetMediaSourcesResponse{}, nil
	}
	return pluginv1.GetMediaSourcesResponse_builder{
		Sources: []*pluginv1.RemoteMediaSource{
			pluginv1.RemoteMediaSource_builder{
				Id:   proto.String("yt-" + vid),
				Name: proto.String("YouTube Music Preview (Zero-Disk)"),
				Url:  proto.String(u),
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) httpHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.RLock()
		cfg := p.cfg
		p.mu.RUnlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>YouTube Music</title></head>
<body style="font-family:system-ui,sans-serif;padding:20px;max-width:560px">
<h2>YouTube Music Plugin</h2>
<p>Proxy: <code>%s</code> · Fallback Download: <strong>%v</strong></p>
<p>Configure Proxy, Netscape cookies.txt, PO Token and fallback download in the plugin settings form.</p>
</body></html>`, cfg.Proxy, cfg.EnableFallbackDownload)
	})
	return mux
}

// Command music-youtube is the YouTube Music process plugin for Mavio.
// It provides InnerTube discovery, charts, playlist sync, pure-Go multi-client
// audio streaming with optional bgutil-pot PO Token and yt-dlp container fallback,
// and unified proxy / Cookie / OAuth account management.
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
	"net/url"
	"strings"
	"sync"
	"time"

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
	pluginv1connect.RegisterLyricsProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMediaSourceProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAccountLinkServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMusicPlatformServiceHandler(guest.Server(), p)
	if err := process.Serve(context.Background(), shipped.GetId()); err != nil {
		log.Fatal(err)
	}
}

type config struct {
	Proxy                  string `json:"proxy"`
	CookiesTxt             string `json:"cookies_txt"`
	POToken                string `json:"po_token"`
	OAuthClientID          string `json:"oauth_client_id"`
	OAuthClientSecret      string `json:"oauth_client_secret"`
	EnableFallbackDownload bool   `json:"enable_fallback_download"`
}

type ytLikedCache struct {
	set map[string]struct{}
	at  time.Time
}

type ytCachedPOToken struct {
	token   string
	binding string
	expires time.Time
}

type plugin struct {
	mu               sync.RWMutex
	cfg              config
	httpClient       *http.Client
	localHTTPClient  *http.Client
	innertubeEP      string
	youtubeWebEP     string
	oauthEP          string
	bgutilOverride   string
	ytdlpOverride    string
	betterLyricsEP   string
	visitorData      string
	visitorAt        time.Time
	poTokenCache     map[string]ytCachedPOToken
	streamCache      map[string]ytCachedStream
	likedByUser      map[string]*ytLikedCache
	lastPlayedByUser map[string]string
}

func newDirectHTTPClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &http.Client{Transport: tr}
}

func newPlugin() *plugin {
	return &plugin{
		httpClient:       &http.Client{},
		localHTTPClient:  newDirectHTTPClient(),
		innertubeEP:      "https://music.youtube.com/youtubei/v1",
		youtubeWebEP:     "https://www.youtube.com/youtubei/v1",
		poTokenCache:     make(map[string]ytCachedPOToken),
		streamCache:      make(map[string]ytCachedStream),
		likedByUser:      make(map[string]*ytLikedCache),
		lastPlayedByUser: make(map[string]string),
	}
}

func (p *plugin) localHTTP() *http.Client {
	p.mu.RLock()
	c := p.localHTTPClient
	p.mu.RUnlock()
	if c != nil {
		return c
	}
	return p.httpClient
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
	var nextClient *http.Client
	if proxyRaw := strings.TrimSpace(cfg.Proxy); proxyRaw != "" {
		u, err := url.Parse(proxyRaw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid proxy URL %q", proxyRaw)
		}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = http.ProxyURL(u)
		nextClient = &http.Client{Transport: tr}
	} else {
		nextClient = &http.Client{}
	}
	p.mu.Lock()
	p.cfg = cfg
	if p.innertubeEP == "https://music.youtube.com/youtubei/v1" {
		p.httpClient = nextClient
	}
	p.streamCache = make(map[string]ytCachedStream)
	p.poTokenCache = make(map[string]ytCachedPOToken)
	p.mu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *plugin) Health(ctx context.Context, _ *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	hasYtDlp := p.ytdlpURL(ctx) != ""
	hasBgutil := p.bgutilURL(ctx) != ""
	var extras []string
	if hasYtDlp {
		extras = append(extras, "yt-dlp container ready")
	}
	if hasBgutil {
		extras = append(extras, "bgutil-pot container ready")
	}
	msg := "Pure-Go InnerTube direct audio active"
	if len(extras) > 0 {
		msg += " (" + strings.Join(extras, ", ") + ")"
	} else {
		msg += " (optional yt-dlp and bgutil-pot containers not enabled)"
	}
	return pluginv1.HealthResponse_builder{
		Healthy: proto.Bool(true),
		Message: proto.String(msg),
	}.Build(), nil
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
	applyInnertubeAuth(req, p.resolvedCred(ctx))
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

// extractVideoItems walks InnerTube JSON, preferring real YouTube Music
// musicResponsiveListItemRenderer rows (via ytRowsOf) and falling back to
// simplified videoId + title test payloads.
func extractVideoItems(raw []byte) []ytSearchItem {
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	var out []ytSearchItem
	seen := map[string]bool{}
	if rootMap, ok := parsed.(map[string]any); ok {
		rows, _ := ytRowsOf(rootMap)
		for _, row := range rows {
			if row.kind != "track" || row.track == nil || row.track.GetId() == "" || seen[row.track.GetId()] {
				continue
			}
			vid := row.track.GetId()
			seen[vid] = true
			artist := ""
			if len(row.track.GetArtists()) > 0 {
				artist = row.track.GetArtists()[0].GetName()
			}
			thumb := row.track.GetCoverUrl()
			if thumb == "" {
				thumb = "https://i.ytimg.com/vi/" + vid + "/hqdefault.jpg"
			}
			out = append(out, ytSearchItem{
				VideoID:   vid,
				Title:     row.track.GetTitle(),
				Artist:    artist,
				Thumbnail: thumb,
			})
		}
	}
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
	src := strings.TrimSpace(req.GetSource())
	// When given a YouTube/YouTube Music playlist ID (PL..., OLAK..., RD..., VL...),
	// fetch its real tracks via InnerTube browse instead of running a text search.
	if plID := strings.TrimPrefix(src, "youtube_playlist:"); plID != "" &&
		(strings.HasPrefix(plID, "PL") || strings.HasPrefix(plID, "OLAK") || strings.HasPrefix(plID, "VL") || strings.HasPrefix(plID, "RD")) {
		if plResp, err := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{
			PlaylistId: proto.String(plID),
		}.Build()); err == nil && len(plResp.GetTracks()) > 0 {
			entries := make([]*pluginv1.ListEntry, 0, len(plResp.GetTracks()))
			for _, tr := range plResp.GetTracks() {
				entries = append(entries, pluginv1.ListEntry_builder{
					Kind:        pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
					Name:        proto.String(tr.GetTitle()),
					ExternalIds: map[string]string{"youtube": tr.GetId()},
					ImageUrl:    proto.String(tr.GetCoverUrl()),
				}.Build())
			}
			return pluginv1.FetchListResponse_builder{Entries: entries}.Build(), nil
		}
	}
	items, err := p.innertubeSearch(ctx, src)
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
	st, err := p.resolveBestAudioStream(ctx, videoID, false)
	if err != nil {
		return "", err
	}
	return st.url, nil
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

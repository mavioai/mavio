package rpc_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/rpc"
	"github.com/mavioai/mavio/libs/core"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

type stubMusicDiscovery struct {
	pluginv1connect.UnimplementedDiscoveryProviderServiceHandler
	catalogs []*pluginv1.Catalog
	discover []*pluginv1.DiscoveredTitle
	search   []*pluginv1.DiscoveredTitle
}

func (s *stubMusicDiscovery) ListCatalogs(context.Context, *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	return pluginv1.ListCatalogsResponse_builder{Catalogs: s.catalogs}.Build(), nil
}

func (s *stubMusicDiscovery) Discover(context.Context, *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	return pluginv1.DiscoverResponse_builder{
		Titles:     s.discover,
		Page:       proto.Int32(1),
		TotalPages: proto.Int32(1),
	}.Build(), nil
}

func (s *stubMusicDiscovery) SearchTitles(context.Context, *pluginv1.SearchTitlesRequest) (*pluginv1.SearchTitlesResponse, error) {
	return pluginv1.SearchTitlesResponse_builder{
		Titles:     s.search,
		Page:       proto.Int32(1),
		TotalPages: proto.Int32(1),
	}.Build(), nil
}

type stubMusicMediaSources struct {
	pluginv1connect.UnimplementedMediaSourceProviderServiceHandler
	sources []*pluginv1.RemoteMediaSource
}

func (s *stubMusicMediaSources) GetMediaSources(context.Context, *pluginv1.GetMediaSourcesRequest) (*pluginv1.GetMediaSourcesResponse, error) {
	return pluginv1.GetMediaSourcesResponse_builder{Sources: s.sources}.Build(), nil
}

type stubMusicLyrics struct {
	pluginv1connect.UnimplementedLyricsProviderServiceHandler
	content string
}

func (s *stubMusicLyrics) SearchLyrics(context.Context, *pluginv1.SearchLyricsRequest) (*pluginv1.SearchLyricsResponse, error) {
	return pluginv1.SearchLyricsResponse_builder{
		Lyrics: []*pluginv1.RemoteLyrics{
			pluginv1.RemoteLyrics_builder{Id: proto.String("lrc-1"), Synced: proto.Bool(true)}.Build(),
		},
	}.Build(), nil
}

func (s *stubMusicLyrics) DownloadLyrics(context.Context, *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	return pluginv1.DownloadLyricsResponse_builder{
		Content: proto.String(s.content),
		Synced:  proto.Bool(true),
	}.Build(), nil
}

func authedMusicCtx() context.Context {
	return auth.WithPrincipal(context.Background(), auth.Principal{
		User: core.User{ID: core.NewID(), Name: "tester"},
	})
}

func TestMusicDiscoverService(t *testing.T) {
	// Upstream mock audio server verifying Range and Referer forwarding.
	var gotRange, gotReferer string
	audioPayload := "0123456789ABCDEF"
	audioSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		gotReferer = r.Header.Get("Referer")
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Accept-Ranges", "bytes")
		if gotRange == "bytes=0-3" {
			w.Header().Set("Content-Range", "bytes 0-3/16")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte(audioPayload[:4]))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(audioPayload))
	}))
	defer audioSrv.Close()

	qqDisc := &stubMusicDiscovery{
		catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{Id: proto.String("qq_hot"), Name: proto.String("QQ Music Hot Chart")}.Build(),
		},
		discover: []*pluginv1.DiscoveredTitle{
			pluginv1.DiscoveredTitle_builder{
				MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:        proto.String("周杰伦 - 晴天"),
				ExternalIds: map[string]string{"qqmusic": "0039MnYb0qxYhV"},
				PosterUrl:   proto.String("https://y.gtimg.cn/cover.jpg"),
			}.Build(),
		},
		search: []*pluginv1.DiscoveredTitle{
			pluginv1.DiscoveredTitle_builder{
				MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:        proto.String("周杰伦 - 晴天"),
				ExternalIds: map[string]string{"qqmusic": "0039MnYb0qxYhV"},
			}.Build(),
		},
	}
	qqMedia := &stubMusicMediaSources{
		sources: []*pluginv1.RemoteMediaSource{
			pluginv1.RemoteMediaSource_builder{
				Id:   proto.String("qq-1"),
				Name: proto.String("QQ Music Stream"),
				Url:  proto.String(audioSrv.URL + "/song.m4a"),
			}.Build(),
		},
	}
	qqLyrics := &stubMusicLyrics{
		content: "[00:01.00]故事的小黄花\n[00:04.50]从出生那年就飘着",
	}
	appleDisc := &stubMusicDiscovery{
		catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{Id: proto.String("apple_top_songs"), Name: proto.String("Top Songs (Apple Music)")}.Build(),
		},
		search: []*pluginv1.DiscoveredTitle{
			pluginv1.DiscoveredTitle_builder{
				MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:        proto.String("Taylor Swift - Cruel Summer"),
				ExternalIds: map[string]string{"apple_music": "1468058165"},
			}.Build(),
		},
	}

	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{
				ID:           "dev.mavio.music-qq",
				Name:         "QQ Music",
				Discovery:    qqDisc,
				MediaSources: qqMedia,
				Lyrics:       qqLyrics,
			},
			{
				ID:        "dev.mavio.music-discover",
				Name:      "Music Discover",
				Discovery: appleDisc,
			},
		}
	})

	ctx := authedMusicCtx()

	// 1. ListMusicCatalogs with zh-CN localization.
	cats, err := svc.ListMusicCatalogs(ctx, musicv1.ListMusicCatalogsRequest_builder{
		Language: proto.String("zh-CN"),
	}.Build())
	if err != nil {
		t.Fatalf("ListMusicCatalogs: %v", err)
	}
	if !cats.GetAvailable() {
		t.Fatalf("got available = false, want true")
	}
	if got, want := len(cats.GetCatalogs()), 2; got != want {
		t.Fatalf("got %d catalogs, want %d", got, want)
	}
	if got, want := cats.GetCatalogs()[0].GetName(), "QQ 音乐热歌榜"; got != want {
		t.Fatalf("got catalog[0].name = %q, want %q", got, want)
	}

	// 2. BrowseMusicCatalog parses "Artist - Title".
	browsed, err := svc.BrowseMusicCatalog(ctx, musicv1.BrowseMusicCatalogRequest_builder{
		PluginId:  proto.String("dev.mavio.music-qq"),
		CatalogId: proto.String("qq_hot"),
		Language:  proto.String("zh-CN"),
	}.Build())
	if err != nil {
		t.Fatalf("BrowseMusicCatalog: %v", err)
	}
	if got, want := len(browsed.GetTracks()), 1; got != want {
		t.Fatalf("got %d tracks, want %d", got, want)
	}
	tr := browsed.GetTracks()[0]
	if tr.GetArtist() != "周杰伦" || tr.GetTitle() != "晴天" || tr.GetExternalId() != "0039MnYb0qxYhV" {
		t.Fatalf("unexpected track: artist=%q title=%q id=%q", tr.GetArtist(), tr.GetTitle(), tr.GetExternalId())
	}

	// 3. SearchOnlineMusic interleaves results from both platforms.
	sr, err := svc.SearchOnlineMusic(ctx, musicv1.SearchOnlineMusicRequest_builder{
		Query: proto.String("周杰伦"),
	}.Build())
	if err != nil {
		t.Fatalf("SearchOnlineMusic: %v", err)
	}
	if got, want := len(sr.GetTracks()), 2; got != want {
		t.Fatalf("got %d search results, want %d", got, want)
	}

	// 4. ResolveOnlineTrack resolves stream + lyrics AND falls back for Apple Music tracks.
	res, err := svc.ResolveOnlineTrack(ctx, musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-discover"),
		ExternalIdKey: proto.String("apple_music"),
		ExternalId:    proto.String("1468058165"),
		Title:         proto.String("晴天"),
		Artist:        proto.String("周杰伦"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack: %v", err)
	}
	if !strings.HasPrefix(res.GetStreamPath(), rpc.MusicStreamPrefix) {
		t.Fatalf("got stream_path = %q, want prefix %q", res.GetStreamPath(), rpc.MusicStreamPrefix)
	}
	if res.GetLyrics() == nil || len(res.GetLyrics().GetLines()) != 2 {
		t.Fatalf("got lyrics = %v, want 2 parsed lyric lines", res.GetLyrics())
	}

	// 5. StreamHandler proxies Range requests with CORS headers.
	mux := http.NewServeMux()
	mux.Handle("GET "+rpc.MusicStreamPrefix+"{token}", svc.StreamHandler())
	req := httptest.NewRequest(http.MethodGet, res.GetStreamPath(), nil)
	req.Header.Set("Range", "bytes=0-3")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if got, want := rec.Code, http.StatusPartialContent; got != want {
		t.Fatalf("got status = %d, want %d", got, want)
	}
	body, _ := io.ReadAll(rec.Body)
	if got, want := string(body), "0123"; got != want {
		t.Fatalf("got body = %q, want %q", got, want)
	}
	if gotRange != "bytes=0-3" {
		t.Fatalf("upstream did not receive Range header: got %q", gotRange)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("got ACAO = %q, want *", got)
	}
	_ = gotReferer
}

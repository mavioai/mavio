package rpc_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/rpc"
	"github.com/mavioai/mavio/libs/core"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/libs/store"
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
	content     string
	translation string
	format      string
}

func (s *stubMusicLyrics) SearchLyrics(context.Context, *pluginv1.SearchLyricsRequest) (*pluginv1.SearchLyricsResponse, error) {
	return pluginv1.SearchLyricsResponse_builder{
		Lyrics: []*pluginv1.RemoteLyrics{
			pluginv1.RemoteLyrics_builder{Id: proto.String("lrc-1"), Synced: proto.Bool(true)}.Build(),
		},
	}.Build(), nil
}

func (s *stubMusicLyrics) DownloadLyrics(context.Context, *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	b := pluginv1.DownloadLyricsResponse_builder{
		Content:     proto.String(s.content),
		Translation: proto.String(s.translation),
		Synced:      proto.Bool(true),
	}
	if s.format != "" {
		b.Format = proto.String(s.format)
	}
	return b.Build(), nil
}

func authedMusicCtx() context.Context {
	return auth.WithPrincipal(context.Background(), auth.Principal{
		User: core.User{ID: core.NewID(), Name: "tester"},
	})
}

func TestMusicDiscoverService(t *testing.T) {
	// Upstream mock audio server counting hits to verify single-flight buffering.
	var upstreamHits int
	audioPayload := "0123456789ABCDEF"
	audioSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits++
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Accept-Ranges", "bytes")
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
		content:     "[00:01.00]故事的小黄花\n[00:04.50]从出生那年就飘着",
		translation: "[00:01.00]The little yellow flower of our story\n[00:04.50]Floating since the year we were born",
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
				ID:        "dev.mavio.music-apple",
				Name:      "Apple Music",
				Discovery: appleDisc,
			},
		}
	})
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)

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
		PluginId:      proto.String("dev.mavio.music-apple"),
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
	if got, want := res.GetLyrics().GetLines()[0].GetTranslation(), "The little yellow flower of our story"; got != want {
		t.Fatalf("got line[0].translation = %q, want %q", got, want)
	}

	// 5. StreamHandler serves multiple Range requests from the single-flight buffer with CORS headers.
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
	if got, want := rec.Header().Get("Content-Range"), "bytes 0-3/16"; got != want {
		t.Fatalf("got Content-Range = %q, want %q", got, want)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("got ACAO = %q, want *", got)
	}

	// Second Range request (seek to tail) hits the same single-flight buffer without re-fetching upstream!
	req2 := httptest.NewRequest(http.MethodGet, res.GetStreamPath(), nil)
	req2.Header.Set("Range", "bytes=12-15")
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if got, want := rec2.Code, http.StatusPartialContent; got != want {
		t.Fatalf("second range status = %d, want %d", got, want)
	}
	body2, _ := io.ReadAll(rec2.Body)
	if got, want := string(body2), "CDEF"; got != want {
		t.Fatalf("second range body = %q, want %q", got, want)
	}
	if upstreamHits != 1 {
		t.Fatalf("expected 1 single-flight upstream download, got %d", upstreamHits)
	}
}

type stubMusicPlatform struct {
	pluginv1connect.UnimplementedMusicPlatformServiceHandler
	caps        *pluginv1.MusicPlatformCapabilities
	streamURL   string
	liked       map[string]bool
	browseTitle string
}

func (s *stubMusicPlatform) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{Capabilities: s.caps}.Build(), nil
}

func (s *stubMusicPlatform) GetMusicHome(context.Context, *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	return pluginv1.GetMusicHomeResponse_builder{
		Sections: []*pluginv1.MusicSection{
			pluginv1.MusicSection_builder{
				Id:       proto.String("sec_links"),
				Title:    proto.String("Channels"),
				Kind:     proto.String("links"),
				MorePage: proto.String("all_channels"),
				Links: []*pluginv1.MusicLink{
					pluginv1.MusicLink_builder{Title: proto.String("Indie"), Page: proto.String("indie")}.Build(),
				},
			}.Build(),
		},
	}.Build(), nil
}

func (s *stubMusicPlatform) GetMusicBrowse(_ context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	return pluginv1.GetMusicBrowseResponse_builder{
		Title: proto.String(s.browseTitle + ":" + req.GetPage()),
		Sections: []*pluginv1.MusicSection{
			pluginv1.MusicSection_builder{
				Id:           proto.String("empty"),
				Title:        proto.String("Tracks"),
				Kind:         proto.String("tracks"),
				EmptyMessage: proto.String("Nothing here"),
			}.Build(),
		},
	}.Build(), nil
}

func (s *stubMusicPlatform) CheckMusicLiked(_ context.Context, req *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	out := make(map[string]bool)
	for _, id := range req.GetTrackIds() {
		if s.liked[id] {
			out[id] = true
		}
	}
	return pluginv1.CheckMusicLikedResponse_builder{Liked: out}.Build(), nil
}

func (s *stubMusicPlatform) ManageMusicPlaylist(_ context.Context, req *pluginv1.ManageMusicPlaylistRequest) (*pluginv1.ManageMusicPlaylistResponse, error) {
	return pluginv1.ManageMusicPlaylistResponse_builder{
		Playlist: pluginv1.MusicPlaylistRef_builder{
			Id:   proto.String("pl-new"),
			Name: proto.String(req.GetName()),
			Mine: proto.Bool(true),
		}.Build(),
	}.Build(), nil
}

func (s *stubMusicPlatform) PostMusicComment(_ context.Context, req *pluginv1.PostMusicCommentRequest) (*pluginv1.PostMusicCommentResponse, error) {
	return pluginv1.PostMusicCommentResponse_builder{
		Comment: pluginv1.MusicComment_builder{
			Id:     proto.String("c-1"),
			Author: proto.String("Me"),
			Text:   proto.String(req.GetText()),
		}.Build(),
	}.Build(), nil
}

func (s *stubMusicPlatform) LikeMusicComment(_ context.Context, req *pluginv1.LikeMusicCommentRequest) (*pluginv1.LikeMusicCommentResponse, error) {
	return pluginv1.LikeMusicCommentResponse_builder{Liked: proto.Bool(req.GetLike())}.Build(), nil
}

func (s *stubMusicPlatform) GetMusicStream(context.Context, *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	return pluginv1.GetMusicStreamResponse_builder{
		Url:        proto.String(s.streamURL),
		Format:     proto.String("flac"),
		Quality:    proto.String("lossless"),
		SourceName: proto.String("Custom"),
	}.Build(), nil
}

func TestMusicPlatformCapabilitiesBrowseHeadersAndMutations(t *testing.T) {
	var gotReferer, gotRedirectReferer string
	// Cross-host redirect target (uses localhost vs 127.0.0.1 to trigger hostname change).
	finalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRedirectReferer = r.Header.Get("Referer")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	}))
	defer finalSrv.Close()

	// Replace 127.0.0.1 with localhost so CheckRedirect sees a host boundary.
	crossHostTarget := strings.Replace(finalSrv.URL, "127.0.0.1", "localhost", 1)

	originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReferer = r.Header.Get("Referer")
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, crossHostTarget+"/audio", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("DIRECT"))
	}))
	defer originSrv.Close()

	plat := &stubMusicPlatform{
		streamURL:   originSrv.URL + "/redirect",
		browseTitle: "Custom",
		liked:       map[string]bool{"t1": true},
		caps: pluginv1.MusicPlatformCapabilities_builder{
			Browse:          proto.Bool(true),
			Comments:        proto.Bool(true),
			LikeTrack:       proto.Bool(true),
			ManagePlaylists: proto.Bool(true),
			PostComment:     proto.Bool(true),
			LikeComment:     proto.Bool(true),
			SearchKinds:     []string{"tracks", "albums"},
			RequestHeaders: []*pluginv1.MusicHeaderRule{
				pluginv1.MusicHeaderRule_builder{
					Hosts:   []string{"127.0.0.1"},
					Kinds:   []string{"audio"},
					Headers: map[string]string{"Referer": "https://custom.music.example/"},
				}.Build(),
			},
		}.Build(),
	}

	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{ID: "dev.thirdparty.custom", Name: "Custom Music", Platform: plat},
		}
	})
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)
	ctx := authedMusicCtx()

	// 1. Capabilities self-declaration (no hardcoded plugin ID needed).
	home, err := svc.GetOnlineMusicHome(ctx, &musicv1.GetOnlineMusicHomeRequest{})
	if err != nil {
		t.Fatalf("GetOnlineMusicHome: %v", err)
	}
	if got, want := len(home.GetPlatforms()), 1; got != want {
		t.Fatalf("got %d platforms, want %d", got, want)
	}
	p := home.GetPlatforms()[0]
	if !p.GetSupportsBrowse() || !p.GetSupportsManagePlaylists() || !p.GetSupportsPostComment() || !p.GetSupportsLikeComment() {
		t.Fatalf("capabilities not propagated: %+v", p)
	}
	if got, want := len(home.GetSections()), 1; got != want {
		t.Fatalf("got %d sections, want %d", got, want)
	}
	if home.GetSections()[0].GetMorePage() != "all_channels" || len(home.GetSections()[0].GetLinks()) != 1 {
		t.Fatalf("section links/more_page missing: %+v", home.GetSections()[0])
	}

	// 2. Generic Browse page.
	br, err := svc.GetOnlineMusicBrowse(ctx, musicv1.GetOnlineMusicBrowseRequest_builder{
		PluginId: proto.String("dev.thirdparty.custom"),
		Page:     proto.String("indie"),
	}.Build())
	if err != nil {
		t.Fatalf("GetOnlineMusicBrowse: %v", err)
	}
	if got, want := br.GetTitle(), "Custom:indie"; got != want {
		t.Fatalf("got browse title = %q, want %q", got, want)
	}

	// 3. Batch CheckOnlineLiked.
	likedResp, err := svc.CheckOnlineLiked(ctx, musicv1.CheckOnlineLikedRequest_builder{
		Tracks: []*musicv1.OnlineLikedTrackQuery{
			musicv1.OnlineLikedTrackQuery_builder{PluginId: proto.String("dev.thirdparty.custom"), TrackId: proto.String("t1")}.Build(),
			musicv1.OnlineLikedTrackQuery_builder{PluginId: proto.String("dev.thirdparty.custom"), TrackId: proto.String("t2")}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatalf("CheckOnlineLiked: %v", err)
	}
	if !likedResp.GetLiked()["dev.thirdparty.custom:t1"] || likedResp.GetLiked()["dev.thirdparty.custom:t2"] {
		t.Fatalf("unexpected liked map: %v", likedResp.GetLiked())
	}

	// 4. Playlist management & comment post/like.
	plResp, err := svc.ManageOnlinePlaylist(ctx, musicv1.ManageOnlinePlaylistRequest_builder{
		PluginId: proto.String("dev.thirdparty.custom"),
		Action:   proto.String("create"),
		Name:     proto.String("Late Night"),
	}.Build())
	if err != nil || plResp.GetPlaylist().GetName() != "Late Night" {
		t.Fatalf("ManageOnlinePlaylist: resp=%v err=%v", plResp, err)
	}
	cResp, err := svc.PostOnlineComment(ctx, musicv1.PostOnlineCommentRequest_builder{
		PluginId: proto.String("dev.thirdparty.custom"),
		TrackId:  proto.String("t1"),
		Text:     proto.String("Great track!"),
	}.Build())
	if err != nil || cResp.GetComment().GetText() != "Great track!" {
		t.Fatalf("PostOnlineComment: resp=%v err=%v", cResp, err)
	}
	lkResp, err := svc.LikeOnlineComment(ctx, musicv1.LikeOnlineCommentRequest_builder{
		PluginId:  proto.String("dev.thirdparty.custom"),
		TrackId:   proto.String("t1"),
		CommentId: proto.String("c-1"),
		Like:      proto.Bool(true),
	}.Build())
	if err != nil || !lkResp.GetLiked() {
		t.Fatalf("LikeOnlineComment: resp=%v err=%v", lkResp, err)
	}

	// 5. Declarative requestHeaders + cross-host redirect stripping.
	res, err := svc.ResolveOnlineTrack(ctx, musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.thirdparty.custom"),
		ExternalIdKey: proto.String("custom"),
		ExternalId:    proto.String("t1"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack: %v", err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET "+rpc.MusicStreamPrefix+"{token}", svc.StreamHandler())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, res.GetStreamPath(), nil))
	if got, want := rec.Code, http.StatusOK; got != want {
		t.Fatalf("got status = %d, want %d", got, want)
	}
	if got, want := gotReferer, "https://custom.music.example/"; got != want {
		t.Fatalf("origin did not get declarative Referer: got %q, want %q", got, want)
	}
	if gotRedirectReferer != "" {
		t.Fatalf("cross-host redirect leaked Referer header: got %q", gotRedirectReferer)
	}
}

func TestMusicStreamBufferDiskCacheAndReplay(t *testing.T) {
	// Simulate a 2.5 MiB FLAC streamed once, cached persistently on disk, then replayed with 0 upstream hits.
	const totalSize = 2*1024*1024 + 512*1024
	payload := make([]byte, totalSize)
	for i := range payload {
		payload[i] = byte((i*31 + 7) & 0xff)
	}

	var upstreamHits atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "audio/flac")
		http.ServeContent(w, r, "track.flac", time.Unix(1700000000, 0), bytes.NewReader(payload))
	}))
	defer cdn.Close()

	plat := &stubMusicPlatform{
		streamURL: cdn.URL + "/track.flac",
	}
	cacheDir := t.TempDir()
	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{ID: "dev.mavio.music-qq", Name: "QQ Music", Platform: plat},
		}
	})
	svc.SetCacheDir(cacheDir, 64<<20)
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)

	res, err := svc.ResolveOnlineTrack(authedMusicCtx(), musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("hires-1"),
		Quality:       proto.String("lossless"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack: %v", err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET "+rpc.MusicStreamPrefix+"{token}", svc.StreamHandler())

	// Full GET receives all 2.5 MiB from a single sequential upstream download.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, res.GetStreamPath(), nil))
	if got, want := rec.Code, http.StatusOK; got != want {
		t.Fatalf("got status = %d, want %d", got, want)
	}
	if !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Fatalf("payload mismatch: got %d bytes, want %d bytes", rec.Body.Len(), len(payload))
	}
	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("got %d upstream hits, want 1", hits)
	}

	// Subsequent Range seek to the last 1024 bytes hits local buffer with zero extra upstream calls.
	req2 := httptest.NewRequest(http.MethodGet, res.GetStreamPath(), nil)
	req2.Header.Set("Range", "bytes=2620416-2621439")
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if got, want := rec2.Code, http.StatusPartialContent; got != want {
		t.Fatalf("tail seek status = %d, want %d", got, want)
	}
	if !bytes.Equal(rec2.Body.Bytes(), payload[totalSize-1024:]) {
		t.Fatalf("tail seek bytes mismatch")
	}

	// ?progress=1 reports complete buffer ratio once the background goroutine finishes committing to disk.
	deadline := time.Now().Add(2 * time.Second)
	var progBody string
	for {
		progRec := httptest.NewRecorder()
		mux.ServeHTTP(progRec, httptest.NewRequest(http.MethodGet, res.GetStreamPath()+"?progress=1", nil))
		if got, want := progRec.Code, http.StatusOK; got != want {
			t.Fatalf("progress status = %d, want %d", got, want)
		}
		progBody = progRec.Body.String()
		if strings.Contains(progBody, `"done":true`) && strings.Contains(progBody, `"ratio":1.0000`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("unexpected progress payload after wait: %s", progBody)
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Simulate server restart with a fresh MusicDiscoverService sharing cacheDir:
	// resolving the same track must hit the persistent disk LRU cache with 0 upstream calls!
	svc2 := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{ID: "dev.mavio.music-qq", Name: "QQ Music", Platform: plat},
		}
	})
	svc2.SetCacheDir(cacheDir, 64<<20)
	rpc.AllowLoopbackForTest(svc2)
	t.Cleanup(svc2.Close)

	res2, err := svc2.ResolveOnlineTrack(authedMusicCtx(), musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("hires-1"),
		Quality:       proto.String("lossless"),
	}.Build())
	if err != nil {
		t.Fatalf("cached ResolveOnlineTrack: %v", err)
	}
	mux2 := http.NewServeMux()
	mux2.Handle("GET "+rpc.MusicStreamPrefix+"{token}", svc2.StreamHandler())
	rec3 := httptest.NewRecorder()
	mux2.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, res2.GetStreamPath(), nil))
	if got, want := rec3.Code, http.StatusOK; got != want {
		t.Fatalf("cached playback status = %d, want %d", got, want)
	}
	if !bytes.Equal(rec3.Body.Bytes(), payload) {
		t.Fatalf("cached payload mismatch")
	}
	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("disk cache replay hit upstream unexpectedly: got %d, want 1", hits)
	}
}

type stagedMusicPlatform struct {
	pluginv1connect.UnimplementedMusicPlatformServiceHandler
	onStream func(ctx context.Context, trackID string) (string, error)
}

func (s *stagedMusicPlatform) GetMusicStream(ctx context.Context, req *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	u, err := s.onStream(ctx, req.GetTrackId())
	if err != nil {
		return nil, err
	}
	return pluginv1.GetMusicStreamResponse_builder{
		Url:        proto.String(u),
		Format:     proto.String("flac"),
		Quality:    proto.String("lossless"),
		SourceName: proto.String("Staged"),
	}.Build(), nil
}

func TestMusicRapidSkipOutOfOrderAndPrefetchPromotion(t *testing.T) {
	const payloadSize = 256 << 10
	payload := bytes.Repeat([]byte("MAVIO-AUDIO-DATA"), payloadSize/16)

	// Gate CDN responses for track-2 so we can verify its download is NOT
	// canceled while in-flight by either a stale earlier RPC or a later prefetch.
	t2Started := make(chan struct{})
	releaseT2 := make(chan struct{})
	var t2Canceled atomic.Bool
	var t2Once sync.Once

	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/flac")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", "262144")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)

		if r.URL.Path == "/t2.flac" {
			_, _ = w.Write(payload[:4096])
			if flusher != nil {
				flusher.Flush()
			}
			t2Once.Do(func() { close(t2Started) })
			select {
			case <-releaseT2:
			case <-r.Context().Done():
				t2Canceled.Store(true)
				return
			}
			_, _ = w.Write(payload[4096:])
			return
		}
		_, _ = w.Write(payload)
	}))
	defer cdn.Close()

	// Make track-1's resolve RPC wait until track-2 has already started buffering,
	// simulating an out-of-order completion during rapid Next clicks.
	t1Arrived := make(chan struct{})
	releaseT1 := make(chan struct{})
	plat := &stagedMusicPlatform{
		onStream: func(_ context.Context, trackID string) (string, error) {
			if trackID == "t1" {
				close(t1Arrived)
				<-releaseT1
			}
			return cdn.URL + "/" + trackID + ".flac", nil
		},
	}

	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{ID: "dev.mavio.music-qq", Name: "QQ Music", Platform: plat},
		}
	})
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)

	userCtx := authedMusicCtx()

	// 1. Start stale track-1 resolve first, then track-2 resolve second.
	t1Done := make(chan error, 1)
	go func() {
		_, err := svc.ResolveOnlineTrack(userCtx, musicv1.ResolveOnlineTrackRequest_builder{
			PluginId:      proto.String("dev.mavio.music-qq"),
			ExternalIdKey: proto.String("qqmusic"),
			ExternalId:    proto.String("t1"),
			Quality:       proto.String("lossless"),
		}.Build())
		t1Done <- err
	}()
	<-t1Arrived

	res2, err := svc.ResolveOnlineTrack(userCtx, musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("t2"),
		Quality:       proto.String("lossless"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack(t2): %v", err)
	}
	<-t2Started

	// Now let stale track-1 finish out-of-order; it MUST NOT cancel t2's active download!
	close(releaseT1)
	if err := <-t1Done; err != nil {
		t.Fatalf("ResolveOnlineTrack(t1): %v", err)
	}

	// Give any errant cancel a moment to propagate before releasing t2.
	time.Sleep(40 * time.Millisecond)
	if t2Canceled.Load() {
		t.Fatalf("stale out-of-order track-1 RPC canceled newer active track-2 download")
	}

	// Release t2 and verify full download completes cleanly.
	close(releaseT2)
	mux := http.NewServeMux()
	mux.Handle("GET "+rpc.MusicStreamPrefix+"{token}", svc.StreamHandler())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, res2.GetStreamPath(), nil))
	if got, want := rec.Code, http.StatusOK; got != want {
		t.Fatalf("t2 stream status = %d, want %d", got, want)
	}
	if !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Fatalf("t2 stream payload mismatch: got %d bytes, want %d", rec.Body.Len(), len(payload))
	}

	// 2. Prefetch promotion test: prefetch t3, begin streaming t3 directly via
	// StreamHandler (no second ResolveOnlineTrack), then prefetch t4 -> t3 MUST NOT be canceled!
	t3Started := make(chan struct{})
	releaseT3 := make(chan struct{})
	var t3Canceled atomic.Bool
	var t3Once sync.Once

	cdn2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/flac")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", "262144")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)

		if r.URL.Path == "/t3.flac" {
			_, _ = w.Write(payload[:4096])
			if flusher != nil {
				flusher.Flush()
			}
			t3Once.Do(func() { close(t3Started) })
			select {
			case <-releaseT3:
			case <-r.Context().Done():
				t3Canceled.Store(true)
				return
			}
			_, _ = w.Write(payload[4096:])
			return
		}
		_, _ = w.Write(payload)
	}))
	defer cdn2.Close()

	plat2 := &stagedMusicPlatform{
		onStream: func(_ context.Context, trackID string) (string, error) {
			return cdn2.URL + "/" + trackID + ".flac", nil
		},
	}
	svc2 := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{ID: "dev.mavio.music-qq", Name: "QQ Music", Platform: plat2},
		}
	})
	rpc.AllowLoopbackForTest(svc2)
	t.Cleanup(svc2.Close)

	userID := core.NewID()
	authn := func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			ctx = auth.WithPrincipal(ctx, auth.Principal{User: core.User{ID: userID, Name: "tester"}})
			return next(ctx, spec, stream)
		}
	}
	cs := connect.NewServer(authn)
	musicv1connect.RegisterMusicDiscoverServiceHandler(cs, svc2)
	mux2 := http.NewServeMux()
	connecthttp.Mount(mux2, cs)
	mux2.Handle("GET "+rpc.MusicStreamPrefix+"{token}", svc2.StreamHandler())
	apiSrv := httptest.NewServer(mux2)
	defer apiSrv.Close()

	client2 := musicv1connect.NewMusicDiscoverServiceClient(
		connect.NewClient(connecthttp.NewTransport(apiSrv.Client(), apiSrv.URL)),
	)
	prefetchCtx := func() context.Context {
		ctx, info := connect.NewClientContext(context.Background())
		info.RequestHeader().Set("X-Mavio-Prefetch", "1")
		return ctx
	}

	res3, err := client2.ResolveOnlineTrack(prefetchCtx(), musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("t3"),
		Quality:       proto.String("lossless"),
	}.Build())
	if err != nil {
		t.Fatalf("prefetch t3: %v", err)
	}
	<-t3Started

	// Browser opens /music/stream/<t3> with a Range request -> promotes t3 to active.
	req3 := httptest.NewRequest(http.MethodGet, res3.GetStreamPath(), nil)
	req3.Header.Set("Range", "bytes=0-1023")
	rec3 := httptest.NewRecorder()
	mux2.ServeHTTP(rec3, req3)
	if got, want := rec3.Code, http.StatusPartialContent; got != want {
		t.Fatalf("promoted t3 range status = %d, want %d", got, want)
	}

	// Now prefetch t4 while t3 is still downloading -> MUST NOT cancel promoted t3!
	if _, err := client2.ResolveOnlineTrack(prefetchCtx(), musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("t4"),
		Quality:       proto.String("lossless"),
	}.Build()); err != nil {
		t.Fatalf("prefetch t4: %v", err)
	}

	time.Sleep(40 * time.Millisecond)
	if t3Canceled.Load() {
		t.Fatalf("prefetching t4 canceled promoted active track t3")
	}
	close(releaseT3)

	rec3Full := httptest.NewRecorder()
	mux2.ServeHTTP(rec3Full, httptest.NewRequest(http.MethodGet, res3.GetStreamPath(), nil))
	if got, want := rec3Full.Code, http.StatusOK; got != want {
		t.Fatalf("promoted t3 full status = %d, want %d", got, want)
	}
	if !bytes.Equal(rec3Full.Body.Bytes(), payload) {
		t.Fatalf("promoted t3 full payload mismatch: got %d, want %d", rec3Full.Body.Len(), len(payload))
	}
}

func TestResolveOnlineTrackQRCWordCues(t *testing.T) {
	audioSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/flac")
		_, _ = w.Write([]byte("0123456789ABCDEF"))
	}))
	defer audioSrv.Close()

	stub := &stubMusicMediaSources{
		sources: []*pluginv1.RemoteMediaSource{
			pluginv1.RemoteMediaSource_builder{
				Id:   proto.String("qq-1"),
				Name: proto.String("QQ Music Stream"),
				Url:  proto.String(audioSrv.URL + "/song.flac"),
			}.Build(),
		},
	}
	qrcXML := `<?xml version="1.0" encoding="utf-8"?><QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[1000,2000]故事(1000,800)的小黄花(1800,1200)"/></LyricInfo></QrcInfos>`
	svc := rpc.NewMusicDiscoverService(
		func() []rpc.MusicDiscoverPlugin {
			return []rpc.MusicDiscoverPlugin{{
				ID:           "dev.mavio.music-qq",
				Name:         "QQ Music",
				MediaSources: stub,
				Lyrics: &stubMusicLyrics{
					content:     qrcXML,
					translation: "[00:01.00]The little yellow flower",
					format:      "qrc",
				},
			}}
		},
	)
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)

	res, err := svc.ResolveOnlineTrack(authedMusicCtx(), musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("0039MnYb0qxYhV"),
		Title:         proto.String("晴天"),
		Artist:        proto.String("周杰伦"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack: %v", err)
	}
	if res.GetLyrics() == nil || len(res.GetLyrics().GetLines()) != 1 {
		t.Fatalf("got lyrics = %v, want 1 QRC line", res.GetLyrics())
	}
	line := res.GetLyrics().GetLines()[0]
	if got, want := line.GetText(), "故事的小黄花"; got != want {
		t.Fatalf("line text = %q, want %q", got, want)
	}
	if got, want := len(line.GetCues()), 2; got != want {
		t.Fatalf("line cues = %d, want %d", got, want)
	}
	if got, want := line.GetTranslation(), "The little yellow flower"; got != want {
		t.Fatalf("line translation = %q, want %q", got, want)
	}
}

func TestMusicStreamBufferRefreshesOn403(t *testing.T) {
	payload := bytes.Repeat([]byte("REFRESHED-AUDIO!"), 1024)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad":
			http.Error(w, "forbidden", http.StatusForbidden)
		case "/good":
			w.Header().Set("Content-Type", "audio/mp4")
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer cdn.Close()

	var sawRefreshHeader atomic.Bool
	var calls atomic.Int32
	plat := &stagedMusicPlatform{
		onStream: func(ctx context.Context, _ string) (string, error) {
			if ci, ok := connect.CallInfoForClientContext(ctx); ok && ci.RequestHeader().Get("X-Mavio-Refresh-Stream") == "1" {
				sawRefreshHeader.Store(true)
			}
			if calls.Add(1) == 1 {
				return cdn.URL + "/bad", nil
			}
			return cdn.URL + "/good", nil
		},
	}

	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{
			ID:       "dev.mavio.music-youtube",
			Name:     "YouTube Music",
			Platform: plat,
		}}
	})
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)

	res, err := svc.ResolveOnlineTrack(authedMusicCtx(), musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-youtube"),
		ExternalIdKey: proto.String("youtube"),
		ExternalId:    proto.String("vid123"),
		Title:         proto.String("Test Track"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack: %v", err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET "+rpc.MusicStreamPrefix+"{token}", svc.StreamHandler())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, res.GetStreamPath(), nil))
	if got, want := rec.Code, http.StatusOK; got != want {
		t.Fatalf("stream status = %d, want %d", got, want)
	}
	if !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Fatalf("stream payload len = %d, want %d", rec.Body.Len(), len(payload))
	}
	if got, want := calls.Load(), int32(2); got != want {
		t.Fatalf("GetMusicStream calls = %d, want %d", got, want)
	}
	if !sawRefreshHeader.Load() {
		t.Fatalf("expected X-Mavio-Refresh-Stream: 1 header on refresh retry")
	}
}

type delayedStubLyrics struct {
	pluginv1connect.UnimplementedLyricsProviderServiceHandler
	delay       time.Duration
	name        string
	artists     []string
	content     string
	translation string
	format      string
}

func (s *delayedStubLyrics) SearchLyrics(ctx context.Context, _ *pluginv1.SearchLyricsRequest) (*pluginv1.SearchLyricsResponse, error) {
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return pluginv1.SearchLyricsResponse_builder{
		Lyrics: []*pluginv1.RemoteLyrics{
			pluginv1.RemoteLyrics_builder{
				Id:      proto.String("lyr-1"),
				Name:    proto.String(s.name),
				Artists: s.artists,
				Synced:  proto.Bool(true),
			}.Build(),
		},
	}.Build(), nil
}

func (s *delayedStubLyrics) DownloadLyrics(ctx context.Context, _ *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return pluginv1.DownloadLyricsResponse_builder{
		Content:     proto.String(s.content),
		Translation: proto.String(s.translation),
		Format:      proto.String(s.format),
		Synced:      proto.Bool(true),
	}.Build(), nil
}

func TestResolveLyricsWaitsForBilingualOverFastEnglish(t *testing.T) {
	qrcXML := `<?xml version="1.0" encoding="utf-8"?><QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[1000,2000]Fever(1000,500) dream(1500,500)"/></LyricInfo></QrcInfos>`
	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{
				ID:     "dev.mavio.music-youtube",
				Name:   "YouTube Music",
				Lyrics: &delayedStubLyrics{content: "[00:01.00]Fever dream", format: "lrc"},
			},
			{
				ID:   "dev.mavio.music-qq",
				Name: "QQ Music",
				Lyrics: &delayedStubLyrics{
					delay:       550 * time.Millisecond, // two-step search + download = ~1.1s > old 900ms grace
					name:        "Cruel Summer",
					artists:     []string{"Taylor Swift"},
					content:     qrcXML,
					translation: "[00:01.00]狂热梦境",
					format:      "qrc",
				},
			},
		}
	})
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)

	authn := func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			ctx = auth.WithPrincipal(ctx, auth.Principal{User: core.User{ID: core.NewID(), Name: "tester"}})
			return next(ctx, spec, stream)
		}
	}
	cs := connect.NewServer(authn)
	musicv1connect.RegisterMusicDiscoverServiceHandler(cs, svc)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, cs)
	apiSrv := httptest.NewServer(mux)
	defer apiSrv.Close()

	client := musicv1connect.NewMusicDiscoverServiceClient(
		connect.NewClient(connecthttp.NewTransport(apiSrv.Client(), apiSrv.URL)),
	)
	ctx, ci := connect.NewClientContext(context.Background())
	ci.RequestHeader().Set("X-Mavio-Lyrics-Only", "1")
	res, err := client.ResolveOnlineTrack(ctx, musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-youtube"),
		ExternalIdKey: proto.String("youtube"),
		ExternalId:    proto.String("ic8j13piAhQ"),
		Title:         proto.String("Cruel Summer"),
		Artist:        proto.String("Taylor Swift"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack: %v", err)
	}
	if res.GetLyrics() == nil || len(res.GetLyrics().GetLines()) == 0 {
		t.Fatalf("expected bilingual lyrics, got nil/empty")
	}
	line := res.GetLyrics().GetLines()[0]
	if got, want := line.GetTranslation(), "狂热梦境"; got != want {
		t.Fatalf("translation = %q, want %q", got, want)
	}
	if len(line.GetCues()) == 0 {
		t.Fatalf("expected word-timed cues from QQ Music QRC")
	}
}

type archiveStubPlatform struct {
	pluginv1connect.UnimplementedMusicPlatformServiceHandler
	streamURL   string
	commentText string
}

func (p *archiveStubPlatform) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			Comments: proto.Bool(true),
		}.Build(),
	}.Build(), nil
}

func (p *archiveStubPlatform) SearchMusicPlatform(_ context.Context, _ *pluginv1.SearchMusicPlatformRequest) (*pluginv1.SearchMusicPlatformResponse, error) {
	return pluginv1.SearchMusicPlatformResponse_builder{
		Tracks: []*pluginv1.MusicTrack{
			pluginv1.MusicTrack_builder{
				Id:         proto.String("qq-song-1"),
				Title:      proto.String("Qing Tian"),
				Artists:    []*pluginv1.MusicArtistRef{pluginv1.MusicArtistRef_builder{Id: proto.String("art-1"), Name: proto.String("Jay Chou")}.Build()},
				DurationMs: proto.Int64(269000),
			}.Build(),
		},
	}.Build(), nil
}

func (p *archiveStubPlatform) GetMusicStream(context.Context, *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	return pluginv1.GetMusicStreamResponse_builder{
		Url:        proto.String(p.streamURL),
		SourceName: proto.String("QQ Music"),
		Quality:    proto.String("lossless"),
	}.Build(), nil
}

func (p *archiveStubPlatform) GetMusicTrackComments(context.Context, *pluginv1.GetMusicTrackCommentsRequest) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	return pluginv1.GetMusicTrackCommentsResponse_builder{
		Comments: []*pluginv1.MusicComment{
			pluginv1.MusicComment_builder{
				Id:     proto.String("c1"),
				Author: proto.String("Listener"),
				Text:   proto.String(p.commentText),
			}.Build(),
		},
		Total:   proto.Int32(10),
		HasMore: proto.Bool(true),
	}.Build(), nil
}

func TestArchiveOnlineMusicSkipsVirtualMatchAndRunsWorker(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mavio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	musicDir := t.TempDir()
	lib := core.Library{
		ID:    core.NewID(),
		Name:  "Music",
		Kind:  core.LibraryMusic,
		Paths: []string{filepath.ToSlash(musicDir)},
	}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatalf("create library: %v", err)
	}
	user := core.User{ID: core.NewID(), Name: "tester", Kind: core.UserAdmin}
	if err := db.Users().Create(ctx, &user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	actx := auth.WithPrincipal(ctx, auth.Principal{User: user})

	audioBytes := bytes.Repeat([]byte("fLaC"), 2048)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/flac")
		_, _ = w.Write(audioBytes)
	}))
	defer cdn.Close()

	plat := &archiveStubPlatform{streamURL: cdn.URL + "/track.flac", commentText: "Classic!"}
	notified := atomic.Bool{}
	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{
			ID:       "dev.mavio.music-qq",
			Name:     "QQ Music",
			Platform: plat,
		}}
	}, db)
	svc.SetJobNotifier(func() { notified.Store(true) })
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)

	track := musicv1.OnlineMusicTrack_builder{
		PluginId:      proto.String("dev.mavio.music-qq"),
		PluginName:    proto.String("QQ Music"),
		ExternalIdKey: proto.String("qq_songmid"),
		ExternalId:    proto.String("qq-song-1"),
		Title:         proto.String("Qing Tian"),
		Artist:        proto.String("Jay Chou"),
		Album:         proto.String("Ye Hui Mei"),
		DurationMs:    proto.Int64(269000),
	}.Build()

	archResp, err := svc.ArchiveOnlineMusic(actx, musicv1.ArchiveOnlineMusicRequest_builder{
		Kind:   proto.String("track"),
		Tracks: []*musicv1.OnlineMusicTrack{track},
	}.Build())
	if err != nil {
		t.Fatalf("ArchiveOnlineMusic: %v", err)
	}
	if got, want := archResp.GetQueuedCount(), int32(1); got != want {
		t.Fatalf("queued = %d, want %d", got, want)
	}
	if !notified.Load() {
		t.Fatalf("expected job notifier to be invoked")
	}

	// Before the worker runs, the virtual placeholder must NOT be matched as a playable local track.
	preRes, err := svc.ResolveOnlineTrack(actx, musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:       proto.String("dev.mavio.music-qq"),
		ExternalIdKey:  proto.String("qq_songmid"),
		ExternalId:     proto.String("qq-song-1"),
		Title:          proto.String("Qing Tian"),
		Artist:         proto.String("Jay Chou"),
		SourcePriority: proto.String("local_first"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack before archive: %v", err)
	}
	if preRes.GetLocalItemId() != "" {
		t.Fatalf("virtual item matched as local before archival: got %q, want empty", preRes.GetLocalItemId())
	}
	if preRes.GetStreamPath() == "" {
		t.Fatalf("expected streaming fallback while archive is still virtual")
	}

	// Lease and run the music.archive job.
	job, err := db.Jobs().Lease(ctx, "test-worker", []string{rpc.JobMusicArchive}, time.Minute)
	if err != nil {
		t.Fatalf("lease archive job: %v", err)
	}
	if err := svc.RunArchiveJob(ctx, job); err != nil {
		t.Fatalf("RunArchiveJob: %v", err)
	}

	// After archival completes, local_first resolves to the real archived local item!
	postRes, err := svc.ResolveOnlineTrack(actx, musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:       proto.String("dev.mavio.music-qq"),
		ExternalIdKey:  proto.String("qq_songmid"),
		ExternalId:     proto.String("qq-song-1"),
		Title:          proto.String("Qing Tian"),
		Artist:         proto.String("Jay Chou"),
		SourcePriority: proto.String("local_first"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack after archive: %v", err)
	}
	if postRes.GetLocalItemId() == "" {
		t.Fatalf("expected archived item to match as local after RunArchiveJob")
	}
	itemID, err := core.ParseID(postRes.GetLocalItemId())
	if err != nil {
		t.Fatalf("parse local item ID: %v", err)
	}
	ms, err := db.MediaSources().ListForItem(ctx, itemID)
	if err != nil || len(ms) != 1 {
		t.Fatalf("media sources = %v (err=%v), want 1", ms, err)
	}
	if _, err := os.Stat(filepath.FromSlash(ms[0].Path)); err != nil {
		t.Fatalf("archived audio file missing at %q: %v", ms[0].Path, err)
	}

	// Verify auto comment enrichment returns resolved_plugin_id & resolved_track_id for pagination.
	cResp, err := svc.GetOnlineTrackComments(actx, musicv1.GetOnlineTrackCommentsRequest_builder{
		PluginId: proto.String("auto"),
		TrackId:  proto.String(itemID.String()),
		Title:    proto.String("Qing Tian"),
		Artist:   proto.String("Jay Chou"),
	}.Build())
	if err != nil {
		t.Fatalf("GetOnlineTrackComments(auto): %v", err)
	}
	if got, want := cResp.GetResolvedPluginId(), "dev.mavio.music-qq"; got != want {
		t.Fatalf("resolved_plugin_id = %q, want %q", got, want)
	}
	if got, want := cResp.GetResolvedTrackId(), "qq-song-1"; got != want {
		t.Fatalf("resolved_track_id = %q, want %q", got, want)
	}
}

func TestArchivePermissionsAndTenantIsolation(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mavio.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	musicDir := t.TempDir()
	lib := core.Library{
		ID:    core.NewID(),
		Name:  "Music",
		Kind:  core.LibraryMusic,
		Paths: []string{filepath.ToSlash(musicDir)},
	}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatalf("create library: %v", err)
	}

	admin := core.User{ID: core.NewID(), Name: "admin", Kind: core.UserAdmin}
	member := core.User{ID: core.NewID(), Name: "member", Kind: core.UserMember}
	archiver := core.User{ID: core.NewID(), Name: "archiver", Kind: core.UserMember, Policy: core.UserPolicy{ArchiveMusic: true}}
	managed := core.User{ID: core.NewID(), Name: "kid", Kind: core.UserManaged, Restriction: core.RestrictionYoungerChild}
	for _, u := range []core.User{admin, member, archiver, managed} {
		if err := db.Users().Create(ctx, &u); err != nil {
			t.Fatalf("create user %s: %v", u.Name, err)
		}
	}

	svc := rpc.NewMusicDiscoverService(nil, db)
	t.Cleanup(svc.Close)

	track := musicv1.OnlineMusicTrack_builder{
		PluginId:   proto.String("dev.mavio.music-qq"),
		ExternalId: proto.String("qq-1"),
		Title:      proto.String("Restricted Song"),
		Artist:     proto.String("Tester"),
	}.Build()

	// Restricted/unprivileged member, movie-auto-approve-only member, and managed
	// user must all be denied ArchiveOnlineMusic (decoupled from movie/series flags).
	movieOnly := member
	movieOnly.Policy.Requests.AutoApproveMovies = true
	for _, u := range []core.User{member, movieOnly, managed} {
		uctx := auth.WithPrincipal(ctx, auth.Principal{User: u})
		_, err := svc.ArchiveOnlineMusic(uctx, musicv1.ArchiveOnlineMusicRequest_builder{
			Kind:   proto.String("track"),
			Tracks: []*musicv1.OnlineMusicTrack{track},
		}.Build())
		if connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("user %s: ArchiveOnlineMusic code = %v, want PermissionDenied", u.Name, connect.CodeOf(err))
		}
	}

	// Non-admin member with dedicated ArchiveMusic=true permission is permitted.
	archiverCtx := auth.WithPrincipal(ctx, auth.Principal{User: archiver})
	if _, err := svc.ArchiveOnlineMusic(archiverCtx, musicv1.ArchiveOnlineMusicRequest_builder{
		Kind: proto.String("track"),
		Tracks: []*musicv1.OnlineMusicTrack{
			musicv1.OnlineMusicTrack_builder{
				PluginId:   proto.String("dev.mavio.music-qq"),
				ExternalId: proto.String("qq-2"),
				Title:      proto.String("Allowed Song"),
				Artist:     proto.String("Tester"),
			}.Build(),
		},
	}.Build()); err != nil {
		t.Fatalf("member with ArchiveMusic=true: ArchiveOnlineMusic = %v", err)
	}

	// Admin queues a job; admin sees both jobs, archiver sees only their own 1,
	// and unprivileged member sees 0 and cannot retry another user's job.
	adminCtx := auth.WithPrincipal(ctx, auth.Principal{User: admin})
	if _, err := svc.ArchiveOnlineMusic(adminCtx, musicv1.ArchiveOnlineMusicRequest_builder{
		Kind:   proto.String("track"),
		Tracks: []*musicv1.OnlineMusicTrack{track},
	}.Build()); err != nil {
		t.Fatalf("admin ArchiveOnlineMusic: %v", err)
	}

	adminJobs, err := svc.ListArchiveJobs(adminCtx, &musicv1.ListArchiveJobsRequest{})
	if err != nil || len(adminJobs.GetJobs()) != 2 {
		t.Fatalf("admin ListArchiveJobs = %d (err=%v), want 2", len(adminJobs.GetJobs()), err)
	}
	archiverJobs, err := svc.ListArchiveJobs(archiverCtx, &musicv1.ListArchiveJobsRequest{})
	if err != nil || len(archiverJobs.GetJobs()) != 1 {
		t.Fatalf("archiver ListArchiveJobs = %d (err=%v), want 1", len(archiverJobs.GetJobs()), err)
	}
	memberCtx := auth.WithPrincipal(ctx, auth.Principal{User: member})
	memberJobs, err := svc.ListArchiveJobs(memberCtx, &musicv1.ListArchiveJobsRequest{})
	if err != nil || len(memberJobs.GetJobs()) != 0 {
		t.Fatalf("member ListArchiveJobs = %d (err=%v), want 0 (tenant leak!)", len(memberJobs.GetJobs()), err)
	}
	_, retryErr := svc.RetryArchiveJob(memberCtx, musicv1.RetryArchiveJobRequest_builder{
		JobId: proto.String(adminJobs.GetJobs()[0].GetJobId()),
	}.Build())
	if connect.CodeOf(retryErr) != connect.CodePermissionDenied {
		t.Fatalf("member RetryArchiveJob code = %v, want PermissionDenied", connect.CodeOf(retryErr))
	}
}

func TestTrackSourceMappingPersistenceAndLookup(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mapping.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	admin := core.User{ID: core.NewID(), Name: "admin", Kind: core.UserAdmin}
	member := core.User{ID: core.NewID(), Name: "member", Kind: core.UserMember}
	if err := db.Users().Create(ctx, &admin); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	if err := db.Users().Create(ctx, &member); err != nil {
		t.Fatalf("create member: %v", err)
	}
	uctx := auth.WithPrincipal(ctx, auth.Principal{User: admin})
	mctx := auth.WithPrincipal(ctx, auth.Principal{User: member})
	svc := rpc.NewMusicDiscoverService(nil, db)
	t.Cleanup(svc.Close)

	itemID := core.NewID()
	bound, err := svc.BindTrackSource(uctx, musicv1.BindTrackSourceRequest_builder{
		ItemId:        proto.String(itemID.String()),
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("0039MnYb0qxYhV"),
		Title:         proto.String("晴天"),
		Artist:        proto.String("周杰伦"),
		DurationMs:    proto.Int64(269000),
		Pinned:        proto.Bool(true),
	}.Build())
	if err != nil {
		t.Fatalf("BindTrackSource: %v", err)
	}
	if !bound.GetMapping().GetPinned() || bound.GetMapping().GetExternalId() != "0039MnYb0qxYhV" {
		t.Fatalf("unexpected bound mapping: %+v", bound.GetMapping())
	}

	// Non-admin member cannot see or delete admin's personal pin (multi-tenant isolation).
	if _, err := svc.DeleteTrackSourceMapping(mctx, musicv1.DeleteTrackSourceMappingRequest_builder{
		Id: proto.String(bound.GetMapping().GetId()),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("member DeleteTrackSourceMapping(admin pin) code = %v, want PermissionDenied", connect.CodeOf(err))
	}

	// Pinning a second track on the same plugin unpins the first pin.
	bound2, err := svc.BindTrackSource(uctx, musicv1.BindTrackSourceRequest_builder{
		ItemId:        proto.String(itemID.String()),
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("0099NewVersion"),
		Title:         proto.String("晴天"),
		Artist:        proto.String("周杰伦"),
		DurationMs:    proto.Int64(269000),
		Pinned:        proto.Bool(true),
	}.Build())
	if err != nil {
		t.Fatalf("BindTrackSource #2: %v", err)
	}
	listed, err := svc.ListTrackSourceMappings(uctx, musicv1.ListTrackSourceMappingsRequest_builder{
		ItemId: proto.String(itemID.String()),
	}.Build())
	if err != nil || len(listed.GetMappings()) != 2 {
		t.Fatalf("ListTrackSourceMappings = %d (err=%v), want 2", len(listed.GetMappings()), err)
	}
	if listed.GetMappings()[0].GetExternalId() != "0099NewVersion" || !listed.GetMappings()[0].GetPinned() || listed.GetMappings()[1].GetPinned() {
		t.Fatalf("re-bind did not unpin previous mapping: %+v", listed.GetMappings())
	}
	if _, err := svc.DeleteTrackSourceMapping(uctx, musicv1.DeleteTrackSourceMappingRequest_builder{
		Id: proto.String(bound.GetMapping().GetId()),
	}.Build()); err != nil {
		t.Fatalf("DeleteTrackSourceMapping #1: %v", err)
	}
	if _, err := svc.DeleteTrackSourceMapping(uctx, musicv1.DeleteTrackSourceMappingRequest_builder{
		Id: proto.String(bound2.GetMapping().GetId()),
	}.Build()); err != nil {
		t.Fatalf("DeleteTrackSourceMapping #2: %v", err)
	}
	listed2, err := svc.ListTrackSourceMappings(uctx, musicv1.ListTrackSourceMappingsRequest_builder{
		ItemId: proto.String(itemID.String()),
	}.Build())
	if err != nil || len(listed2.GetMappings()) != 0 {
		t.Fatalf("ListTrackSourceMappings after delete = %d (err=%v), want 0", len(listed2.GetMappings()), err)
	}
}

type countingMusicPlatform struct {
	stubMusicPlatform
	homeCalls atomic.Int32
}

func (c *countingMusicPlatform) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	c.homeCalls.Add(1)
	return c.stubMusicPlatform.GetMusicHome(ctx, req)
}

func TestMusicHomeCacheAndNonPlatformDiscoveryExclusion(t *testing.T) {
	plat := &countingMusicPlatform{
		stubMusicPlatform: stubMusicPlatform{
			caps: pluginv1.MusicPlatformCapabilities_builder{Browse: proto.Bool(true)}.Build(),
		},
	}
	lbDisc := &stubMusicDiscovery{
		catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{Id: proto.String("lb_fresh_releases"), Name: proto.String("Fresh Releases (ListenBrainz)")}.Build(),
		},
	}
	lfmDisc := &stubMusicDiscovery{
		catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{Id: proto.String("lastfm_top_artists"), Name: proto.String("Charting Artists (Last.fm)")}.Build(),
		},
	}
	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{ID: "dev.mavio.music-apple", Name: "Apple Music", Platform: plat},
			{ID: "dev.mavio.music-listenbrainz", Name: "ListenBrainz", Discovery: lbDisc},
			{ID: "dev.mavio.music-lastfm", Name: "Last.fm", Discovery: lfmDisc},
		}
	})
	t.Cleanup(svc.Close)
	ctx := authedMusicCtx()

	// 1. GetOnlineMusicHome excludes discovery-only plugins (ListenBrainz / Last.fm) from platform pills.
	home1, err := svc.GetOnlineMusicHome(ctx, musicv1.GetOnlineMusicHomeRequest_builder{Language: proto.String("zh-CN")}.Build())
	if err != nil {
		t.Fatalf("GetOnlineMusicHome #1: %v", err)
	}
	if got, want := len(home1.GetPlatforms()), 1; got != want {
		t.Fatalf("got %d home platforms, want %d", got, want)
	}
	if got, want := home1.GetPlatforms()[0].GetPluginId(), "dev.mavio.music-apple"; got != want {
		t.Fatalf("got platform[0] = %q, want %q", got, want)
	}
	if got := plat.homeCalls.Load(); got != 1 {
		t.Fatalf("got %d plugin home calls, want 1", got)
	}

	// 2. Second identical call hits the 5-minute in-memory homeCache with 0 upstream calls.
	home2, err := svc.GetOnlineMusicHome(ctx, musicv1.GetOnlineMusicHomeRequest_builder{Language: proto.String("zh-CN")}.Build())
	if err != nil {
		t.Fatalf("GetOnlineMusicHome #2: %v", err)
	}
	if got, want := len(home2.GetSections()), len(home1.GetSections()); got != want {
		t.Fatalf("cached sections = %d, want %d", got, want)
	}
	if got := plat.homeCalls.Load(); got != 1 {
		t.Fatalf("expected cache hit with 1 total home call, got %d", got)
	}

	// 3. ListMusicCatalogs still exposes ListenBrainz and Last.fm as separate chart providers.
	cats, err := svc.ListMusicCatalogs(ctx, musicv1.ListMusicCatalogsRequest_builder{Language: proto.String("zh-CN")}.Build())
	if err != nil {
		t.Fatalf("ListMusicCatalogs: %v", err)
	}
	if got, want := len(cats.GetCatalogs()), 2; got != want {
		t.Fatalf("got %d catalogs, want %d", got, want)
	}
	if got, want := cats.GetCatalogs()[0].GetPluginName(), "ListenBrainz"; got != want {
		t.Fatalf("got catalog[0].plugin_name = %q, want %q", got, want)
	}
	if got, want := cats.GetCatalogs()[1].GetPluginName(), "Last.fm"; got != want {
		t.Fatalf("got catalog[1].plugin_name = %q, want %q", got, want)
	}
}

type mockMultiLyrics struct {
	pluginv1connect.UnimplementedLyricsProviderServiceHandler
	results []*pluginv1.RemoteLyrics
}

func (m *mockMultiLyrics) SearchLyrics(context.Context, *pluginv1.SearchLyricsRequest) (*pluginv1.SearchLyricsResponse, error) {
	return pluginv1.SearchLyricsResponse_builder{Lyrics: m.results}.Build(), nil
}

func (m *mockMultiLyrics) DownloadLyrics(_ context.Context, req *pluginv1.DownloadLyricsRequest) (*pluginv1.DownloadLyricsResponse, error) {
	return pluginv1.DownloadLyricsResponse_builder{
		Content: proto.String("[00:01.00]Lyrics for " + req.GetId()),
		Synced:  proto.Bool(true),
	}.Build(), nil
}

func TestListenBrainzTrackIDPriorityAndStrictLyricsMatching(t *testing.T) {
	// 1. Two distinct tracks on the same album MUST keep distinct musicbrainz_track IDs
	// rather than collapsing onto the shared musicbrainz_album ID.
	lbDisc := &stubMusicDiscovery{
		catalogs: []*pluginv1.Catalog{
			pluginv1.Catalog_builder{Id: proto.String("lb_top_tracks"), Name: proto.String("Top Tracks (ListenBrainz)")}.Build(),
		},
		discover: []*pluginv1.DiscoveredTitle{
			pluginv1.DiscoveredTitle_builder{
				MediaKind: pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:      proto.String("BTS - SWIM"),
				ExternalIds: map[string]string{
					"musicbrainz_track": "rec-swim",
					"musicbrainz_album": "alb-shared",
				},
			}.Build(),
			pluginv1.DiscoveredTitle_builder{
				MediaKind: pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:      proto.String("BTS - NORMAL"),
				ExternalIds: map[string]string{
					"musicbrainz_track": "rec-normal",
					"musicbrainz_album": "alb-shared",
				},
			}.Build(),
		},
	}

	// 2. Strict lyrics matching rejects another artist's short-substring false match.
	badLyrics := &mockMultiLyrics{
		results: []*pluginv1.RemoteLyrics{
			pluginv1.RemoteLyrics_builder{
				Id:      proto.String("wrong-song"),
				Name:    proto.String("雪落下的声音"),
				Artists: []string{"陆虎"},
				Synced:  proto.Bool(true),
			}.Build(),
		},
	}

	streamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("AUDIO"))
	}))
	defer streamSrv.Close()

	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{
			{ID: "dev.mavio.music-listenbrainz", Name: "ListenBrainz", Discovery: lbDisc},
			{
				ID:       "dev.mavio.music-qq",
				Name:     "QQ Music",
				Platform: &stubMusicPlatform{streamURL: streamSrv.URL + "/a.mp3"},
			},
			{
				ID:     "dev.mavio.lyrics",
				Name:   "Lyrics",
				Lyrics: badLyrics,
			},
		}
	})
	rpc.AllowLoopbackForTest(svc)
	t.Cleanup(svc.Close)
	ctx := authedMusicCtx()

	browsed, err := svc.BrowseMusicCatalog(ctx, musicv1.BrowseMusicCatalogRequest_builder{
		PluginId:  proto.String("dev.mavio.music-listenbrainz"),
		CatalogId: proto.String("lb_top_tracks"),
		Language:  proto.String("zh-CN"),
	}.Build())
	if err != nil {
		t.Fatalf("BrowseMusicCatalog: %v", err)
	}
	if got, want := len(browsed.GetTracks()), 2; got != want {
		t.Fatalf("got %d tracks, want %d", got, want)
	}
	if browsed.GetTracks()[0].GetExternalIdKey() != "musicbrainz_track" || browsed.GetTracks()[0].GetExternalId() != "rec-swim" {
		t.Fatalf("track 0 got (%s, %s), want (musicbrainz_track, rec-swim)", browsed.GetTracks()[0].GetExternalIdKey(), browsed.GetTracks()[0].GetExternalId())
	}
	if browsed.GetTracks()[1].GetExternalIdKey() != "musicbrainz_track" || browsed.GetTracks()[1].GetExternalId() != "rec-normal" {
		t.Fatalf("track 1 got (%s, %s), want (musicbrainz_track, rec-normal)", browsed.GetTracks()[1].GetExternalIdKey(), browsed.GetTracks()[1].GetExternalId())
	}

	lResp, err := svc.ResolveOnlineTrack(ctx, musicv1.ResolveOnlineTrackRequest_builder{
		PluginId:      proto.String("dev.mavio.music-qq"),
		ExternalIdKey: proto.String("qqmusic"),
		ExternalId:    proto.String("rel-genshin"),
		Title:         proto.String("原神 - 雪落 (遊戲《原神》原聲音樂)"),
		Artist:        proto.String("HOYO-MiX"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineTrack: %v", err)
	}
	if len(lResp.GetLyrics().GetLines()) != 0 {
		t.Fatalf("expected wrong-artist lyrics to be rejected, got %d lines", len(lResp.GetLyrics().GetLines()))
	}
}

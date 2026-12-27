package rpc_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
	content     string
	translation string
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
		Content:     proto.String(s.content),
		Translation: proto.String(s.translation),
		Synced:      proto.Bool(true),
	}.Build(), nil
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
				ID:        "dev.mavio.music-discover",
				Name:      "Music Discover",
				Discovery: appleDisc,
			},
		}
	})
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

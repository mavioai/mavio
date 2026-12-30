package rpc_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/hub"
	"github.com/mavioai/mavio/apps/server/internal/music"
	"github.com/mavioai/mavio/apps/server/internal/rpc"
	"github.com/mavioai/mavio/libs/core"
	hubv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/hub/v1"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/libs/store"
)

type stubMVPlatform struct {
	pluginv1connect.UnimplementedMusicPlatformServiceHandler
	caps        *pluginv1.MusicPlatformCapabilities
	videos      []*pluginv1.MusicVideoRef
	videoStream *pluginv1.GetMusicVideoStreamResponse
	audioStream *pluginv1.GetMusicStreamResponse
}

func (s *stubMVPlatform) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{Capabilities: s.caps}.Build(), nil
}

func (s *stubMVPlatform) GetMusicVideos(context.Context, *pluginv1.GetMusicVideosRequest) (*pluginv1.GetMusicVideosResponse, error) {
	return pluginv1.GetMusicVideosResponse_builder{Videos: s.videos}.Build(), nil
}

func (s *stubMVPlatform) GetMusicVideoStream(context.Context, *pluginv1.GetMusicVideoStreamRequest) (*pluginv1.GetMusicVideoStreamResponse, error) {
	return s.videoStream, nil
}

func (s *stubMVPlatform) GetMusicStream(context.Context, *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	return s.audioStream, nil
}

func TestMusicVideoACLAndMappingIsolation(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mv_acl.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	// Create two MV libraries: one allowed, one restricted, plus a restricted rating item.
	allowedLib := &core.Library{ID: core.NewID(), Name: "MVs", Kind: core.LibraryMusicVideos, Paths: []string{"/mvs"}}
	hiddenLib := &core.Library{ID: core.NewID(), Name: "Private MVs", Kind: core.LibraryMusicVideos, Paths: []string{"/private-mvs"}}
	if err := st.Libraries().Create(ctx, allowedLib); err != nil {
		t.Fatal(err)
	}
	if err := st.Libraries().Create(ctx, hiddenLib); err != nil {
		t.Fatal(err)
	}

	okMV := &core.Item{
		ID: core.NewID(), LibraryID: allowedLib.ID, Kind: core.KindMusicVideo,
		Name: "晴天", Artists: []string{"周杰伦"}, Path: "/mvs/Jay/晴天.mkv",
		OfficialRating: "PG", Tags: []string{"Official MV"},
	}
	blockedRatingMV := &core.Item{
		ID: core.NewID(), LibraryID: allowedLib.ID, Kind: core.KindMusicVideo,
		Name: "Explicit Song", Artists: []string{"ArtistX"}, Path: "/mvs/ArtistX/Explicit.mkv",
		OfficialRating: "R", Tags: []string{"explicit"},
	}
	blockedLibMV := &core.Item{
		ID: core.NewID(), LibraryID: hiddenLib.ID, Kind: core.KindMusicVideo,
		Name: "Secret Song", Artists: []string{"Secret"}, Path: "/private-mvs/Secret.mkv",
	}
	for _, it := range []*core.Item{okMV, blockedRatingMV, blockedLibMV} {
		if err := st.Items().Upsert(ctx, *it); err != nil {
			t.Fatal(err)
		}
	}

	kid := core.User{
		ID: core.NewID(), Name: "kid", Kind: core.UserMember,
		Access: core.LibraryAccess{
			Libraries: []core.ID{allowedLib.ID},
			ContentLimits: core.ContentLimits{
				BlockedLabels: []string{"explicit"},
			},
		},
	}
	matcher := music.NewLibraryMatcher(st)
	if id := matcher.MatchMusicVideo(ctx, &kid, "晴天", "周杰伦", 0); id != okMV.ID.String() {
		t.Fatalf("MatchMusicVideo allowed: got = %q, want = %q", id, okMV.ID.String())
	}
	if id := matcher.MatchMusicVideo(ctx, &kid, "Explicit Song", "ArtistX", 0); id != "" {
		t.Fatalf("MatchMusicVideo should block item with blocked label, got %q", id)
	}
	if id := matcher.MatchMusicVideo(ctx, &kid, "Secret Song", "Secret", 0); id != "" {
		t.Fatalf("MatchMusicVideo should block item outside user's library ACL, got %q", id)
	}

	// Verify 5-tuple TrackSourceMapping isolates audio vs video and cleans up on Item delete.
	audioMap := &core.TrackSourceMapping{
		ID: core.NewID(), UserScope: kid.ID.String(), CanonicalKey: "晴天|周杰伦",
		MediaType: core.TrackMediaTypeAudio, PluginID: "dev.mavio.music-qq", ExternalID: "song-1",
		Pinned: true,
	}
	videoMap := &core.TrackSourceMapping{
		ID: core.NewID(), UserScope: kid.ID.String(), CanonicalKey: "晴天|周杰伦",
		MediaType: core.TrackMediaTypeVideo, PluginID: core.LocalMusicVideoPluginID, ExternalID: okMV.ID.String(),
		Pinned: true,
	}
	if err := st.TrackSourceMappings().Upsert(ctx, audioMap); err != nil {
		t.Fatal(err)
	}
	if err := st.TrackSourceMappings().Upsert(ctx, videoMap); err != nil {
		t.Fatal(err)
	}
	rows, err := st.TrackSourceMappings().ListByCanonicalKey(ctx, "晴天|周杰伦", kid.ID.String())
	if err != nil || len(rows) != 2 {
		t.Fatalf("ListByCanonicalKey: got = %d rows (%v), want = 2", len(rows), err)
	}

	// Unpinning audio must NOT unpin video.
	if err := st.TrackSourceMappings().UnpinForPlugin(ctx, kid.ID.String(), "晴天|周杰伦", core.NilID, core.TrackMediaTypeAudio, "dev.mavio.music-qq"); err != nil {
		t.Fatal(err)
	}
	rows, _ = st.TrackSourceMappings().ListByCanonicalKey(ctx, "晴天|周杰伦", kid.ID.String())
	for _, r := range rows {
		if r.MediaType == core.TrackMediaTypeVideo && !r.Pinned {
			t.Errorf("video mapping should stay pinned when audio was unpinned")
		}
		if r.MediaType == core.TrackMediaTypeAudio && r.Pinned {
			t.Errorf("audio mapping should have been unpinned")
		}
	}

	// Deleting the local MV item removes its local TrackSourceMapping row.
	if err := st.Items().Delete(ctx, okMV.ID); err != nil {
		t.Fatal(err)
	}
	rows, _ = st.TrackSourceMappings().ListByCanonicalKey(ctx, "晴天|周杰伦", kid.ID.String())
	for _, r := range rows {
		if r.PluginID == core.LocalMusicVideoPluginID && r.ExternalID == okMV.ID.String() {
			t.Errorf("local MV mapping should be deleted when item is deleted")
		}
	}
}

func TestPlayEventConcertExclusionAndHubExclusion(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mv_hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	u := core.User{ID: core.NewID(), Name: "alice", Kind: core.UserAdmin}
	if err := st.Users().Create(ctx, &u); err != nil {
		t.Fatal(err)
	}
	mvLib := &core.Library{ID: core.NewID(), Name: "Concert & MVs", Kind: core.LibraryMusicVideos, Paths: []string{"/mvs"}}
	movieLib := &core.Library{ID: core.NewID(), Name: "Movies", Kind: core.LibraryMovies, Paths: []string{"/movies"}}
	_ = st.Libraries().Create(ctx, mvLib)
	_ = st.Libraries().Create(ctx, movieLib)

	mvItem := &core.Item{
		ID: core.NewID(), LibraryID: mvLib.ID, Kind: core.KindMusicVideo,
		Name: "Alive 2007 Concert", Artists: []string{"Daft Punk"}, Path: "/mvs/Alive.mkv",
		Runtime: 75 * time.Minute,
	}
	movieItem := &core.Item{
		ID: core.NewID(), LibraryID: movieLib.ID, Kind: core.KindMovie,
		Name: "Interstellar", Path: "/movies/Interstellar.mkv",
		Runtime: 169 * time.Minute,
	}
	_ = st.Items().Upsert(ctx, *mvItem)
	_ = st.Items().Upsert(ctx, *movieItem)

	// Mark both as in-progress so Continue Watching has both.
	now := time.Now().UTC()
	_ = st.UserData().Put(ctx, &core.UserData{UserID: u.ID, ItemID: mvItem.ID, Position: 10 * time.Minute, LastPlayedAt: &now})
	_ = st.UserData().Put(ctx, &core.UserData{UserID: u.ID, ItemID: movieItem.ID, Position: 20 * time.Minute, LastPlayedAt: &now})

	// Hub with exclude_music_videos = true must omit the MV library hub AND omit KindMusicVideo from Continue Watching.
	hubSvc := rpc.NewHubService(st, hub.New(st, nil))
	uctx := auth.WithPrincipal(ctx, auth.Principal{User: u})
	resp, err := hubSvc.ListHubs(uctx, hubv1.ListHubsRequest_builder{
		ExcludeMusicVideos: proto.Bool(true),
	}.Build())
	if err != nil {
		t.Fatalf("ListHubs: %v", err)
	}
	for _, h := range resp.GetHubs() {
		if h.GetId() == "library:"+mvLib.ID.String() {
			t.Errorf("MV library hub should be excluded when exclude_music_videos=true")
		}
		for _, it := range h.GetItems() {
			if it.GetId() == mvItem.ID.String() {
				t.Errorf("MV item should be excluded from Continue Watching when exclude_music_videos=true")
			}
		}
	}

	// Concert play events (>15 min) must be excluded from Unscrobbled and GetMusicStats totals.
	musicSvc := rpc.NewMusicStatsService(st)
	if _, err := musicSvc.RecordPlayEvent(uctx, musicv1.RecordPlayEventRequest_builder{
		ItemId:         proto.String(mvItem.ID.String()),
		DurationPlayed: durationpb.New(30 * time.Minute),
		Completed:      proto.Bool(true),
		ContentKind:    proto.String(core.PlayContentConcert),
	}.Build()); err != nil {
		t.Fatalf("RecordPlayEvent concert: %v", err)
	}
	unscrobbled, err := st.PlayEvents().Unscrobbled(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(unscrobbled) != 0 {
		t.Errorf("concert play event should never enter Unscrobbled queue, got %d", len(unscrobbled))
	}
	stats, err := musicSvc.GetMusicStats(uctx, musicv1.GetMusicStatsRequest_builder{Days: proto.Int32(0)}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if stats.GetTotalPlays() != 0 {
		t.Errorf("concert should be excluded from TotalPlays: got = %d, want = 0", stats.GetTotalPlays())
	}
	if len(stats.GetTopTracks()) != 0 {
		t.Errorf("concert should be excluded from TopTracks: got = %d, want = 0", len(stats.GetTopTracks()))
	}
	if len(stats.GetOnRepeat()) != 0 {
		t.Errorf("concert should be excluded from OnRepeat: got = %d, want = 0", len(stats.GetOnRepeat()))
	}
	if len(stats.GetUnifiedOnRepeat()) != 0 {
		t.Errorf("concert should be excluded from UnifiedOnRepeat: got = %d, want = 0", len(stats.GetUnifiedOnRepeat()))
	}
	if len(stats.GetRecentPlays()) == 0 && len(stats.GetRecentUnifiedPlays()) == 0 {
		t.Errorf("concert should remain in RecentPlays / RecentUnifiedPlays")
	}
}

func TestMusicVideoHLSRewriteGrantCapAndAudioOnlyFallback(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mv_hls.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Upstream HLS + audio server.
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/master.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1200000\nseg/index.m3u8\n"))
		case "/seg/index.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:4.0,\nchunk0.ts\n"))
		case "/seg/chunk0.ts":
			w.Header().Set("Content-Type", "video/mp2t")
			_, _ = w.Write([]byte("TSDATA"))
		case "/audio.m4a":
			w.Header().Set("Content-Type", "audio/mp4")
			_, _ = w.Write([]byte("AUDIOBYTES"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstreamSrv.Close()

	plat := &stubMVPlatform{
		caps: pluginv1.MusicPlatformCapabilities_builder{
			Stream:     proto.Bool(true),
			MusicVideo: proto.Bool(true),
		}.Build(),
		videoStream: pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind:      pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS.Enum(),
			Url:             proto.String(upstreamSrv.URL + "/master.m3u8"),
			ContentType:     proto.String("application/vnd.apple.mpegurl"),
			Height:          proto.Int32(1080),
			ResolutionLabel: proto.String("1080p"),
		}.Build(),
		audioStream: pluginv1.GetMusicStreamResponse_builder{
			Url:     proto.String(upstreamSrv.URL + "/audio.m4a"),
			Format:  proto.String("m4a"),
			Quality: proto.String("high"),
		}.Build(),
	}

	svc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{
			ID: "dev.mavio.music-youtube", Name: "YouTube Music", Platform: plat,
		}}
	}, st)
	rpc.AllowLoopbackForTest(svc)
	defer svc.Close()

	u := core.User{ID: core.NewID(), Name: "bob", Kind: core.UserAdmin}
	uctx := auth.WithPrincipal(ctx, auth.Principal{
		User:    u,
		Session: core.AuthSession{ID: core.NewID(), DeviceID: "dev-1"},
	})

	// 1. Resolve HLS MV and verify rewritten playlist + HMAC-signed child fetch.
	res, err := svc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
		PluginId: proto.String("dev.mavio.music-youtube"),
		MvId:     proto.String("vid-1"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineMusicVideo: %v", err)
	}
	if !strings.HasPrefix(res.GetStreamPath(), rpc.MusicVideoPrefix) {
		t.Fatalf("unexpected stream_path %q", res.GetStreamPath())
	}

	mux := http.NewServeMux()
	mux.Handle("GET /music/video/{token}", svc.VideoHandler())
	mux.Handle("GET /music/video/{token}/{rest...}", svc.VideoHandler())

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, res.GetStreamPath(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("HLS master fetch: HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/hls?u=") || !strings.Contains(body, "&sig=") {
		t.Fatalf("expected rewritten HMAC HLS URI, got:\n%s", body)
	}

	// Extract rewritten URI and verify forged sig fails with 403 while real sig returns 200.
	var childURI string
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, rpc.MusicVideoPrefix) {
			childURI = strings.TrimSpace(line)
			break
		}
	}
	if childURI == "" {
		t.Fatalf("could not find rewritten child URI in:\n%s", body)
	}
	forged := childURI[:strings.LastIndex(childURI, "sig=")] + "sig=deadbeef"
	recForged := httptest.NewRecorder()
	mux.ServeHTTP(recForged, httptest.NewRequest(http.MethodGet, forged, nil))
	if recForged.Code != http.StatusForbidden {
		t.Errorf("forged HLS sig: got HTTP %d, want 403", recForged.Code)
	}

	recChild := httptest.NewRecorder()
	mux.ServeHTTP(recChild, httptest.NewRequest(http.MethodGet, childURI, nil))
	if recChild.Code != http.StatusOK {
		t.Fatalf("child m3u8 fetch failed: HTTP %d body=%s", recChild.Code, recChild.Body.String())
	}
	var segURI string
	for line := range strings.SplitSeq(recChild.Body.String(), "\n") {
		if strings.HasPrefix(line, rpc.MusicVideoPrefix) {
			segURI = strings.TrimSpace(line)
			break
		}
	}
	if segURI == "" {
		t.Fatalf("could not find rewritten segment URI in:\n%s", recChild.Body.String())
	}
	recSeg := httptest.NewRecorder()
	mux.ServeHTTP(recSeg, httptest.NewRequest(http.MethodGet, segURI, nil))
	if recSeg.Code != http.StatusOK || recSeg.Body.String() != "TSDATA" {
		t.Fatalf("segment fetch: HTTP %d body=%q, want 200 TSDATA", recSeg.Code, recSeg.Body.String())
	}

	// 2. Per-device concurrency cap (max 3): issuing 3 more grants revokes the first grant!
	for _, vid := range []string{"vid-2", "vid-3", "vid-4"} {
		if _, err := svc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
			PluginId: proto.String("dev.mavio.music-youtube"),
			MvId:     proto.String(vid),
		}.Build()); err != nil {
			t.Fatalf("grant %s: %v", vid, err)
		}
	}
	recRevoked := httptest.NewRecorder()
	mux.ServeHTTP(recRevoked, httptest.NewRequest(http.MethodGet, res.GetStreamPath(), nil))
	if recRevoked.Code != http.StatusNotFound {
		t.Errorf("oldest grant should be revoked after exceeding 3 per device: got HTTP %d, want 404", recRevoked.Code)
	}

	// 3. CarPlay/Android Auto prefer_audio_only returns audio stream path (NOT video).
	audioRes, err := svc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
		PluginId:        proto.String("dev.mavio.music-youtube"),
		MvId:            proto.String("vid-carplay"),
		PreferAudioOnly: proto.Bool(true),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineMusicVideo prefer_audio_only: %v", err)
	}
	if audioRes.GetStreamKind() != "audio_only" || !strings.HasPrefix(audioRes.GetStreamPath(), rpc.MusicStreamPrefix) {
		t.Errorf("expected audio_only fallback on %s, got stream_kind=%q path=%q",
			rpc.MusicStreamPrefix, audioRes.GetStreamKind(), audioRes.GetStreamPath())
	}
	_ = io.Discard
}

func TestMusicVideoSecurityDASHContainerScoringAndHLS(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mv_sec.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Secondary cross-host server to verify Cookie/Authorization stripping (P1-5).
	var crossHostCookie, crossHostAuth string
	crossHostSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crossHostCookie = r.Header.Get("Cookie")
		crossHostAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte("CROSSSEG"))
	}))
	defer crossHostSrv.Close()

	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/master":
			// Extensionless master & variant playlists + multiple URI="..." on one line.
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,URI=\"audio-var\",KEYURI=\"key-var\"\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nvariant-no-ext?id=1\n"))
		case "/variant-no-ext":
			// No .m3u8 extension and generic content-type; detected by #EXTM3U magic bytes.
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:4.0,\n" + crossHostSrv.URL + "/seg.ts\n"))
		case "/video.webm":
			w.Header().Set("Content-Type", "video/webm")
			w.Header().Set("Accept-Ranges", "bytes")
			_, _ = w.Write([]byte("WEBMVIDEO"))
		case "/audio.webm":
			w.Header().Set("Content-Type", "audio/webm")
			w.Header().Set("Accept-Ranges", "bytes")
			_, _ = w.Write([]byte("WEBMAUDIO"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstreamSrv.Close()

	u := core.User{ID: core.NewID(), Name: "sec", Kind: core.UserAdmin}
	uctx := auth.WithPrincipal(ctx, auth.Principal{
		User:    u,
		Session: core.AuthSession{ID: core.NewID(), DeviceID: "dev-sec"},
	})

	// 1. P0-1: Non-HTTP(S) scheme must be rejected before minting a grant.
	badPlat := &stubMVPlatform{
		caps: pluginv1.MusicPlatformCapabilities_builder{MusicVideo: proto.Bool(true)}.Build(),
		videoStream: pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind: pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE.Enum(),
			Url:        proto.String("file:///etc/passwd"),
		}.Build(),
	}
	badSvc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{ID: "dev.mavio.music-bad", Name: "Bad", Platform: badPlat}}
	}, st)
	rpc.AllowLoopbackForTest(badSvc)
	defer badSvc.Close()
	if _, err := badSvc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
		PluginId: proto.String("dev.mavio.music-bad"),
		MvId:     proto.String("evil"),
	}.Build()); err == nil {
		t.Errorf("expected file:// upstream URL to be rejected")
	}

	// 2. P1-1: Search fallback must reject unrelated candidate videos (never blindly pick videos[0]).
	mismatchPlat := &stubMVPlatform{
		caps: pluginv1.MusicPlatformCapabilities_builder{MusicVideo: proto.Bool(true)}.Build(),
		videos: []*pluginv1.MusicVideoRef{
			pluginv1.MusicVideoRef_builder{
				Id:      proto.String("wrong-1"),
				Title:   proto.String("Totally Unrelated Instrumental"),
				Artists: []*pluginv1.MusicArtistRef{pluginv1.MusicArtistRef_builder{Name: proto.String("Other Artist")}.Build()},
			}.Build(),
		},
		videoStream: pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind: pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE.Enum(),
			Url:        proto.String(upstreamSrv.URL + "/video.webm"),
		}.Build(),
	}
	mismatchSvc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{ID: "dev.mavio.music-qq", Name: "QQ", Platform: mismatchPlat}}
	}, st)
	rpc.AllowLoopbackForTest(mismatchSvc)
	defer mismatchSvc.Close()
	if _, err := mismatchSvc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
		PluginId: proto.String("dev.mavio.music-qq"),
		Title:    proto.String("Bohemian Rhapsody"),
		Artist:   proto.String("Queen"),
	}.Build()); err == nil {
		t.Errorf("expected unrelated MV search candidate to be rejected with NotFound")
	}

	// 3. P0-2: VP9/Opus split DASH selects video/webm, exposes /manifest.mpd, and sets Accept-Ranges: none on piped root.
	dashPlat := &stubMVPlatform{
		caps: pluginv1.MusicPlatformCapabilities_builder{MusicVideo: proto.Bool(true)}.Build(),
		videoStream: pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind:       pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE.Enum(),
			Url:              proto.String(upstreamSrv.URL + "/video.webm"),
			AudioUrl:         proto.String(upstreamSrv.URL + "/audio.webm"),
			ContentType:      proto.String("video/webm"),
			AudioContentType: proto.String("audio/webm"),
			Height:           proto.Int32(2160),
			ResolutionLabel:  proto.String("2160p"),
			DurationMs:       proto.Int64(245500),
		}.Build(),
	}
	dashSvc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{ID: "dev.mavio.music-youtube", Name: "YouTube", Platform: dashPlat}}
	}, st)
	rpc.AllowLoopbackForTest(dashSvc)
	dashRes, err := dashSvc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
		PluginId: proto.String("dev.mavio.music-youtube"),
		MvId:     proto.String("4k-vp9"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineMusicVideo DASH: %v", err)
	}
	if dashRes.GetContentType() != "video/webm" {
		t.Errorf("DASH VP9/Opus content type: got = %q, want = video/webm", dashRes.GetContentType())
	}
	dashMux := http.NewServeMux()
	dashMux.Handle("GET /music/video/{token}", dashSvc.VideoHandler())
	dashMux.Handle("HEAD /music/video/{token}", dashSvc.VideoHandler())
	dashMux.Handle("GET /music/video/{token}/{rest...}", dashSvc.VideoHandler())

	headRec := httptest.NewRecorder()
	dashMux.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, dashRes.GetStreamPath(), nil))
	if headRec.Header().Get("Accept-Ranges") != "none" {
		t.Errorf("piped DASH HEAD Accept-Ranges: got = %q, want = none", headRec.Header().Get("Accept-Ranges"))
	}
	mpdRec := httptest.NewRecorder()
	dashMux.ServeHTTP(mpdRec, httptest.NewRequest(http.MethodGet, dashRes.GetStreamPath()+"/manifest.mpd", nil))
	mpdBody := mpdRec.Body.String()
	if mpdRec.Code != http.StatusOK ||
		!strings.Contains(mpdBody, `mediaPresentationDuration="PT245.500S"`) ||
		!strings.Contains(mpdBody, `bandwidth="4000000"`) ||
		!strings.Contains(mpdBody, "/video</BaseURL>") ||
		!strings.Contains(mpdBody, "/audio</BaseURL>") {
		t.Errorf("unexpected MPD response: HTTP %d body=%s", mpdRec.Code, mpdBody)
	}
	// P1-5: Close() revokes active video grants.
	dashSvc.Close()
	afterClose := httptest.NewRecorder()
	dashMux.ServeHTTP(afterClose, httptest.NewRequest(http.MethodGet, dashRes.GetStreamPath()+"/manifest.mpd", nil))
	if afterClose.Code != http.StatusNotFound {
		t.Errorf("grant after Close(): got HTTP %d, want 404", afterClose.Code)
	}

	// 4. P1-5: Extensionless HLS variant playlist detection, multi-URI rewrite, and cross-host header stripping.
	hlsPlat := &stubMVPlatform{
		caps: pluginv1.MusicPlatformCapabilities_builder{MusicVideo: proto.Bool(true)}.Build(),
		videoStream: pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind:  pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS.Enum(),
			Url:         proto.String(upstreamSrv.URL + "/master"),
			ContentType: proto.String("application/vnd.apple.mpegurl"),
			Headers: map[string]string{
				"Cookie":        "secret=1",
				"Authorization": "Bearer topsecret",
			},
		}.Build(),
	}
	hlsSvc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{ID: "dev.mavio.music-hls", Name: "HLS", Platform: hlsPlat}}
	}, st)
	rpc.AllowLoopbackForTest(hlsSvc)
	defer hlsSvc.Close()
	hlsRes, err := hlsSvc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
		PluginId: proto.String("dev.mavio.music-hls"),
		MvId:     proto.String("hls-extless"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineMusicVideo HLS: %v", err)
	}
	hlsMux := http.NewServeMux()
	hlsMux.Handle("GET /music/video/{token}", hlsSvc.VideoHandler())
	hlsMux.Handle("GET /music/video/{token}/{rest...}", hlsSvc.VideoHandler())

	masterRec := httptest.NewRecorder()
	hlsMux.ServeHTTP(masterRec, httptest.NewRequest(http.MethodGet, hlsRes.GetStreamPath(), nil))
	masterBody := masterRec.Body.String()
	if strings.Count(masterBody, "URI=\"/music/video/") < 2 {
		t.Errorf("expected both URI attributes on single line to be rewritten, got:\n%s", masterBody)
	}
	var varURI string
	for line := range strings.SplitSeq(masterBody, "\n") {
		if strings.HasPrefix(line, rpc.MusicVideoPrefix) {
			varURI = strings.TrimSpace(line)
			break
		}
	}
	varRec := httptest.NewRecorder()
	hlsMux.ServeHTTP(varRec, httptest.NewRequest(http.MethodGet, varURI, nil))
	if varRec.Code != http.StatusOK || !strings.Contains(varRec.Body.String(), "/hls?u=") {
		t.Fatalf("extensionless variant playlist was not rewritten: HTTP %d body=%s", varRec.Code, varRec.Body.String())
	}
	var segURI string
	for line := range strings.SplitSeq(varRec.Body.String(), "\n") {
		if strings.HasPrefix(line, rpc.MusicVideoPrefix) {
			segURI = strings.TrimSpace(line)
			break
		}
	}
	segRec := httptest.NewRecorder()
	hlsMux.ServeHTTP(segRec, httptest.NewRequest(http.MethodGet, segURI, nil))
	if segRec.Code != http.StatusOK || segRec.Body.String() != "CROSSSEG" {
		t.Fatalf("cross-host segment fetch: HTTP %d body=%q", segRec.Code, segRec.Body.String())
	}
	if crossHostCookie != "" || crossHostAuth != "" {
		t.Errorf("cross-host sensitive headers leaked: Cookie=%q Auth=%q", crossHostCookie, crossHostAuth)
	}
}

func TestMusicVideoLoopbackFFmpegTrailingMoovAndSplitDASHSeek(t *testing.T) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not in PATH")
	}
	ctx := t.Context()
	tmp := t.TempDir()

	// Generate a non-faststart MP4 (moov atom at the end, >64 KiB) to prove
	// serveFFmpegAudioOnlyDemux handles trailing-moov MP4s via Range-capable
	// loopback HTTP feed (which previously failed on unseekable pipe:0).
	mp4Path := filepath.Join(tmp, "trailing_moov.mp4")
	genMP4 := exec.CommandContext(ctx, ffmpegPath,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=duration=3:size=320x240:rate=15",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-c:v", "libx264", "-b:v", "350k", "-c:a", "aac", "-b:a", "64k",
		mp4Path,
	)
	if out, gerr := genMP4.CombinedOutput(); gerr != nil {
		t.Skipf("ffmpeg test mp4 generation unavailable: %v (%s)", gerr, string(out))
	}
	mp4Bytes, err := os.ReadFile(mp4Path)
	if err != nil || len(mp4Bytes) < 40_000 {
		t.Fatalf("unexpected test mp4 size=%d err=%v", len(mp4Bytes), err)
	}

	// Generate separate video-only and audio-only MP4s for split DASH + ?start=1.0 seek.
	vidOnly := filepath.Join(tmp, "v.mp4")
	audOnly := filepath.Join(tmp, "a.m4a")
	if out, gerr := exec.CommandContext(ctx, ffmpegPath, "-y", "-hide_banner", "-loglevel", "error", "-i", mp4Path, "-an", "-c:v", "copy", vidOnly).CombinedOutput(); gerr != nil {
		t.Fatalf("split video: %v (%s)", gerr, string(out))
	}
	if out, gerr := exec.CommandContext(ctx, ffmpegPath, "-y", "-hide_banner", "-loglevel", "error", "-i", mp4Path, "-vn", "-c:a", "copy", audOnly).CombinedOutput(); gerr != nil {
		t.Fatalf("split audio: %v (%s)", gerr, string(out))
	}
	vBytes, _ := os.ReadFile(vidOnly)
	aBytes, _ := os.ReadFile(audOnly)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/trailing.mp4":
			http.ServeContent(w, r, "trailing.mp4", time.Now(), bytes.NewReader(mp4Bytes))
		case "/v.mp4":
			http.ServeContent(w, r, "v.mp4", time.Now(), bytes.NewReader(vBytes))
		case "/a.m4a":
			http.ServeContent(w, r, "a.m4a", time.Now(), bytes.NewReader(aBytes))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	st, err := store.Open(ctx, "sqlite:"+filepath.Join(tmp, "mv_ffmpeg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u := core.User{ID: core.NewID(), Name: "ff", Kind: core.UserAdmin}
	uctx := auth.WithPrincipal(ctx, auth.Principal{
		User:    u,
		Session: core.AuthSession{ID: core.NewID(), DeviceID: "dev-ff"},
	})

	// 1. Trailing-moov MP4 audio-only demux.
	progPlat := &stubMVPlatform{
		caps: pluginv1.MusicPlatformCapabilities_builder{MusicVideo: proto.Bool(true)}.Build(),
		videoStream: pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind:  pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE.Enum(),
			Url:         proto.String(upstream.URL + "/trailing.mp4"),
			ContentType: proto.String("video/mp4"),
		}.Build(),
	}
	progSvc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{ID: "dev.mavio.music-qq", Name: "QQ", Platform: progPlat}}
	}, st)
	progSvc.SetFFmpegPath(ffmpegPath)
	rpc.AllowLoopbackForTest(progSvc)
	defer progSvc.Close()

	res1, err := progSvc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
		PluginId: proto.String("dev.mavio.music-qq"),
		MvId:     proto.String("mv-moov"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineMusicVideo progressive: %v", err)
	}
	mux1 := http.NewServeMux()
	mux1.Handle("GET /music/video/{token}/{rest...}", progSvc.VideoHandler())
	rec1 := httptest.NewRecorder()
	mux1.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, res1.GetStreamPath()+"/audio-only", nil))
	if rec1.Code != http.StatusOK || rec1.Body.Len() < 4096 {
		t.Fatalf("audio-only trailing-moov demux failed: HTTP %d bytes=%d", rec1.Code, rec1.Body.Len())
	}

	// 2. Split DASH remux with ?start=1.0 seek via loopback HTTP feed.
	dashPlat := &stubMVPlatform{
		caps: pluginv1.MusicPlatformCapabilities_builder{MusicVideo: proto.Bool(true)}.Build(),
		videoStream: pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind:       pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE.Enum(),
			Url:              proto.String(upstream.URL + "/v.mp4"),
			AudioUrl:         proto.String(upstream.URL + "/a.m4a"),
			ContentType:      proto.String("video/mp4"),
			AudioContentType: proto.String("audio/mp4"),
			DurationMs:       proto.Int64(3000),
		}.Build(),
	}
	dashSvc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{ID: "dev.mavio.music-youtube", Name: "YT", Platform: dashPlat}}
	}, st)
	dashSvc.SetFFmpegPath(ffmpegPath)
	rpc.AllowLoopbackForTest(dashSvc)
	defer dashSvc.Close()

	res2, err := dashSvc.ResolveOnlineMusicVideo(uctx, musicv1.ResolveOnlineMusicVideoRequest_builder{
		PluginId: proto.String("dev.mavio.music-youtube"),
		MvId:     proto.String("mv-dash"),
	}.Build())
	if err != nil {
		t.Fatalf("ResolveOnlineMusicVideo dash: %v", err)
	}
	mux2 := http.NewServeMux()
	mux2.Handle("GET /music/video/{token}", dashSvc.VideoHandler())
	rec2 := httptest.NewRecorder()
	mux2.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, res2.GetStreamPath()+"?start=1.000", nil))
	if rec2.Code != http.StatusOK || rec2.Body.Len() < 4096 {
		t.Fatalf("split-DASH ?start=1.0 remux failed: HTTP %d bytes=%d", rec2.Code, rec2.Body.Len())
	}
}

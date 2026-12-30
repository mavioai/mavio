package rpc_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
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

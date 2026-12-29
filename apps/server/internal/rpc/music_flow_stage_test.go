package rpc_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/rpc"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/store"
)

func TestFlowOfflineStagingPromotionAndEviction(t *testing.T) {
	ctx := t.Context()
	rootDir := t.TempDir()
	db, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "flow.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	musicLib := core.Library{
		ID:    core.NewID(),
		Name:  "Music",
		Kind:  core.LibraryMusic,
		Paths: []string{filepath.ToSlash(rootDir)},
	}
	if err := db.Libraries().Create(ctx, &musicLib); err != nil {
		t.Fatalf("create music lib: %v", err)
	}
	admin := core.User{ID: core.NewID(), Name: "admin", Kind: core.UserAdmin}
	if err := db.Users().Create(ctx, &admin); err != nil {
		t.Fatalf("create user: %v", err)
	}
	uctx := auth.WithPrincipal(ctx, auth.Principal{User: admin})

	// Fake audio bytes with fLaC header (> 4096 bytes) and fake JPEG cover (> 64 bytes).
	flacBytes := append([]byte("fLaC"), make([]byte, 8192)...)
	jpgBytes := append([]byte{0xff, 0xd8, 0xff, 0xe0}, make([]byte, 128)...)
	audioSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".jpg") {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpgBytes)
			return
		}
		w.Header().Set("Content-Type", "audio/flac")
		_, _ = w.Write(flacBytes)
	}))
	t.Cleanup(audioSrv.Close)

	discStub := &stubMusicDiscovery{
		search: []*pluginv1.DiscoveredTitle{
			pluginv1.DiscoveredTitle_builder{
				MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:        proto.String("Nujabes - Feather"),
				PosterUrl:   proto.String(audioSrv.URL + "/cover_{size}.jpg"),
				ExternalIds: map[string]string{"qqmusic": "flow-1"},
			}.Build(),
			pluginv1.DiscoveredTitle_builder{
				MediaKind:   pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
				Name:        proto.String("Nujabes - Luv(sic)"),
				PosterUrl:   proto.String(audioSrv.URL + "/cover_{size}.jpg"),
				ExternalIds: map[string]string{"qqmusic": "flow-2"},
			}.Build(),
		},
	}
	mediaStub := &stubMusicMediaSources{
		sources: []*pluginv1.RemoteMediaSource{
			pluginv1.RemoteMediaSource_builder{
				Id:   proto.String("s1"),
				Name: proto.String("Test Stream"),
				Url:  proto.String(audioSrv.URL + "/song.flac"),
			}.Build(),
		},
	}

	discoverSvc := rpc.NewMusicDiscoverService(func() []rpc.MusicDiscoverPlugin {
		return []rpc.MusicDiscoverPlugin{{
			ID:           "dev.mavio.music-qq",
			Name:         "QQ Music",
			Discovery:    discStub,
			MediaSources: mediaStub,
		}}
	}, db)
	rpc.AllowLoopbackForTest(discoverSvc)
	t.Cleanup(discoverSvc.Close)

	flowSvc := rpc.NewFlowService(db)
	flowSvc.SetDiscover(discoverSvc)
	// Exercise the production s.storages != nil codepath (verifying st.MkdirAll + _flows/.ignore).
	flowSvc.SetStorages(&library.Storages{})

	created, err := flowSvc.CreateFlow(uctx, musicv1.CreateFlowRequest_builder{
		LibraryId:        proto.String(musicLib.ID.String()),
		Name:             proto.String("Chill Discover"),
		SeedKind:         proto.String("artist"),
		SeedValue:        proto.String("Nujabes"),
		TargetCount:      proto.Int32(10),
		RotateEveryHours: proto.Int32(24),
		DownloadBudgetMb: proto.Int32(50),
	}.Build())
	if err != nil {
		t.Fatalf("CreateFlow: %v", err)
	}
	flowID := created.GetFlow().GetId()

	// Rotation 1: stages both tracks into _flows/<flowID>/ as Temporary=true.
	rot1, err := flowSvc.RotateFlowNow(uctx, musicv1.RotateFlowNowRequest_builder{
		Id: proto.String(flowID),
	}.Build())
	if err != nil {
		t.Fatalf("RotateFlowNow #1: %v", err)
	}
	if len(rot1.GetTracks()) != 2 {
		t.Fatalf("rotation #1 tracks = %d, want 2", len(rot1.GetTracks()))
	}
	// _flows/.ignore must exist so library scans never index _flows as an artist/album.
	if _, err := os.Stat(filepath.Join(rootDir, "_flows", ".ignore")); err != nil {
		t.Fatalf("missing _flows/.ignore marker: %v", err)
	}
	var keptID, evictedID core.ID
	var evictedPath string
	for _, tr := range rot1.GetTracks() {
		id, _ := core.ParseID(tr.GetId())
		it, err := db.Items().Get(ctx, id)
		if err != nil {
			t.Fatalf("get staged track: %v", err)
		}
		if !it.Temporary || !strings.Contains(it.Path, "/_flows/"+flowID+"/") {
			t.Fatalf("staged track not in _flows: temp=%v path=%q", it.Temporary, it.Path)
		}
		if _, err := os.Stat(filepath.FromSlash(it.Path)); err != nil {
			t.Fatalf("staged file missing on disk: %v", err)
		}
		if keptID.IsZero() {
			keptID = id
		} else {
			evictedID = id
			evictedPath = it.Path
		}
	}

	// User favorites the first track; leave second unloved.
	if err := db.UserData().Put(ctx, &core.UserData{UserID: admin.ID, ItemID: keptID, Favorite: true}); err != nil {
		t.Fatalf("favorite track: %v", err)
	}

	// Disable further external staging (budget = 0) and rotate again:
	// favorited track must be auto-promoted out of _flows/, unloved track must be evicted!
	_, err = flowSvc.UpdateFlow(uctx, musicv1.UpdateFlowRequest_builder{
		Id:               proto.String(flowID),
		Name:             proto.String("Chill Discover"),
		SeedKind:         proto.String("artist"),
		SeedValue:        proto.String("Nujabes"),
		TargetCount:      proto.Int32(10),
		RotateEveryHours: proto.Int32(24),
		DownloadBudgetMb: proto.Int32(0),
		Enabled:          proto.Bool(true),
	}.Build())
	if err != nil {
		t.Fatalf("UpdateFlow: %v", err)
	}
	if _, err := flowSvc.RotateFlowNow(uctx, musicv1.RotateFlowNowRequest_builder{
		Id: proto.String(flowID),
	}.Build()); err != nil {
		t.Fatalf("RotateFlowNow #2: %v", err)
	}

	promoted, err := db.Items().Get(ctx, keptID)
	if err != nil {
		t.Fatalf("favorited track should survive rotation: %v", err)
	}
	if promoted.Temporary || strings.Contains(promoted.Path, "/_flows/") {
		t.Fatalf("favorited track was not promoted out of _flows: temp=%v path=%q", promoted.Temporary, promoted.Path)
	}
	if _, err := os.Stat(filepath.FromSlash(promoted.Path)); err != nil {
		t.Fatalf("promoted file missing on disk: %v", err)
	}
	promotedImgs, err := db.Images().ListForOwner(ctx, promoted.ID)
	if err != nil || len(promotedImgs) == 0 || strings.Contains(promotedImgs[0].Path, "/_flows/") {
		t.Fatalf("promoted track missing migrated cover image: imgs=%+v err=%v", promotedImgs, err)
	}
	if _, err := os.Stat(filepath.FromSlash(promotedImgs[0].Path)); err != nil {
		t.Fatalf("promoted cover file missing on disk: %v", err)
	}
	// Single without an album must use a per-track cover filename (not shared cover.jpg)
	// and must not overwrite the parent KindMusicArtist avatar.
	if strings.HasSuffix(promotedImgs[0].Path, "/cover.jpg") {
		t.Fatalf("albumless single wrote shared cover.jpg: %q", promotedImgs[0].Path)
	}
	if !promoted.ParentID.IsZero() {
		if parentImgs, _ := db.Images().ListForOwner(ctx, promoted.ParentID); len(parentImgs) > 0 {
			t.Fatalf("albumless single cover polluted parent artist avatar: %+v", parentImgs)
		}
	}
	if _, err := db.Items().Get(ctx, evictedID); err == nil {
		t.Fatalf("unloved temporary track %s should have been evicted from DB", evictedID)
	}
	if _, err := os.Stat(filepath.FromSlash(evictedPath)); err == nil {
		t.Fatalf("unloved temporary file %q should have been deleted from disk", evictedPath)
	}
}

package rpc

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	playbackv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1"
)

func TestMusicRPCServicesEndToEnd(t *testing.T) {
	db := openStore(t)
	u := core.User{ID: core.NewID(), Name: "music-tester", Kind: core.UserAdmin}
	if err := db.Users().Create(t.Context(), &u); err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: u})

	lib := core.Library{ID: core.NewID(), Name: "Music", Kind: core.LibraryMusic, Paths: []string{t.TempDir()}}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	t1 := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindTrack, Name: "晴天", Artists: []string{"周杰伦"}, Genres: []string{"Mandopop"}, ProductionYear: 2003, Runtime: 4 * time.Minute, DateAdded: time.Now()}
	t2 := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindTrack, Name: "七里香", Artists: []string{"周杰伦"}, Genres: []string{"Mandopop"}, ProductionYear: 2004, Runtime: 5 * time.Minute, DateAdded: time.Now()}
	t3 := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindTrack, Name: "Blue", Artists: []string{"Miles"}, Genres: []string{"Jazz"}, ProductionYear: 1959, Runtime: 6 * time.Minute, DateAdded: time.Now()}
	if err := db.Items().Upsert(ctx, t1, t2, t3); err != nil {
		t.Fatal(err)
	}
	for _, a := range []core.AudioAnalysis{
		{ItemID: t1.ID, BPM: 75, Energy: 0.45, Danceability: 0.5, Valence: 0.6, Acousticness: 0.6, LoudnessLUFS: -14},
		{ItemID: t2.ID, BPM: 82, Energy: 0.52, Danceability: 0.55, Valence: 0.65, Acousticness: 0.5, LoudnessLUFS: -13.5},
		{ItemID: t3.ID, BPM: 128, Energy: 0.25, Danceability: 0.3, Valence: 0.35, Acousticness: 0.9, LoudnessLUFS: -19},
	} {
		if err := db.AudioAnalyses().Put(ctx, &a); err != nil {
			t.Fatal(err)
		}
	}

	// 1. PlayQueueService.
	pqSvc := NewPlayQueueService(db)
	savedQ, err := pqSvc.SavePlayQueue(ctx, playbackv1.SavePlayQueueRequest_builder{
		DeviceId:     proto.String("web"),
		ItemIds:      []string{t1.ID.String(), t2.ID.String()},
		CurrentIndex: proto.Int32(0),
		Position:     durationpb.New(30 * time.Second),
		RepeatMode:   playbackv1.RepeatMode_REPEAT_MODE_ALL.Enum(),
	}.Build())
	if err != nil || len(savedQ.GetQueue().GetItems()) != 2 {
		t.Fatalf("SavePlayQueue = %+v, err=%v", savedQ, err)
	}

	// 2. SmartPlaylistService (Navidrome .nsp import + evaluation).
	spSvc := NewSmartPlaylistService(db)
	imp, err := spSvc.ImportNavidromeSmartPlaylist(ctx, libraryv1.ImportNavidromeSmartPlaylistRequest_builder{
		Name:    proto.String("Mandopop Classics"),
		NspJson: proto.String(`{"all":[{"contains":{"genre":"Mandopop"}}],"sort":"year","order":"asc"}`),
	}.Build())
	if err != nil {
		t.Fatalf("ImportNavidromeSmartPlaylist: %v", err)
	}
	ev, err := spSvc.EvaluateSmartPlaylist(ctx, libraryv1.EvaluateSmartPlaylistRequest_builder{
		Id: proto.String(imp.GetPlaylist().GetId()),
	}.Build())
	if err != nil || ev.GetTotal() != 2 || ev.GetItems()[0].GetId() != t1.ID.String() {
		t.Fatalf("EvaluateSmartPlaylist = %+v, err=%v", ev, err)
	}

	// 3. MusicLibraryService (shelf, scope, analysis, similar, bridge).
	mlSvc := NewMusicLibraryService(db)
	if _, err := mlSvc.AddToMyMusicLibrary(ctx, musicv1.AddToMyMusicLibraryRequest_builder{ItemId: proto.String(t1.ID.String()), Pinned: proto.Bool(true)}.Build()); err != nil {
		t.Fatalf("AddToMyMusicLibrary: %v", err)
	}
	if _, err := mlSvc.SetMusicLibraryScope(ctx, musicv1.SetMusicLibraryScopeRequest_builder{Scope: musicv1.MusicLibraryScope_MUSIC_LIBRARY_SCOPE_PERSONAL.Enum()}.Build()); err != nil {
		t.Fatalf("SetMusicLibraryScope: %v", err)
	}
	shelf, err := mlSvc.GetMyMusicLibrary(ctx, &musicv1.GetMyMusicLibraryRequest{})
	if err != nil || shelf.GetTotal() != 1 || !shelf.GetEntries()[0].GetPinned() {
		t.Fatalf("GetMyMusicLibrary = %+v, err=%v", shelf, err)
	}
	sim, err := mlSvc.FindSimilarByEar(ctx, musicv1.FindSimilarByEarRequest_builder{SeedItemId: proto.String(t1.ID.String()), Limit: proto.Int32(2)}.Build())
	if err != nil || len(sim.GetTracks()) != 2 || sim.GetTracks()[0].GetTrack().GetId() != t2.ID.String() {
		t.Fatalf("FindSimilarByEar = %+v, err=%v", sim, err)
	}
	br, err := mlSvc.BridgeTwoSongs(ctx, musicv1.BridgeTwoSongsRequest_builder{StartItemId: proto.String(t1.ID.String()), EndItemId: proto.String(t3.ID.String()), Steps: proto.Int32(1)}.Build())
	if err != nil || len(br.GetTracks()) != 3 || br.GetTracks()[1].GetId() != t2.ID.String() {
		t.Fatalf("BridgeTwoSongs = %+v, err=%v", br, err)
	}

	// 4. FlowService.
	flowSvc := NewFlowService(db)
	cf, err := flowSvc.CreateFlow(ctx, musicv1.CreateFlowRequest_builder{
		LibraryId: proto.String(lib.ID.String()),
		Name:      proto.String("Mandopop Flow"),
		SeedKind:  proto.String("genre"),
		SeedValue: proto.String("Mandopop"),
	}.Build())
	if err != nil {
		t.Fatalf("CreateFlow: %v", err)
	}
	rot, err := flowSvc.RotateFlowNow(ctx, musicv1.RotateFlowNowRequest_builder{Id: proto.String(cf.GetFlow().GetId())}.Build())
	if err != nil || len(rot.GetTracks()) != 2 {
		t.Fatalf("RotateFlowNow = %+v, err=%v", rot, err)
	}

	// 5. MusicStatsService.
	statsSvc := NewMusicStatsService(db)
	if _, err := statsSvc.RecordPlayEvent(ctx, musicv1.RecordPlayEventRequest_builder{
		ItemId:         proto.String(t1.ID.String()),
		DurationPlayed: durationpb.New(3 * time.Minute),
		Completed:      proto.Bool(true),
		Source:         proto.String("library"),
	}.Build()); err != nil {
		t.Fatalf("RecordPlayEvent: %v", err)
	}
	st, err := statsSvc.GetMusicStats(ctx, musicv1.GetMusicStatsRequest_builder{Days: proto.Int32(30)}.Build())
	if err != nil || st.GetTotalPlays() != 1 || len(st.GetTopTracks()) != 1 {
		t.Fatalf("GetMusicStats = %+v, err=%v", st, err)
	}
	tp, err := statsSvc.RebuildTasteProfile(ctx, &musicv1.RebuildTasteProfileRequest{})
	if err != nil || len(tp.GetGroups()) == 0 {
		t.Fatalf("RebuildTasteProfile = %+v, err=%v", tp, err)
	}
}

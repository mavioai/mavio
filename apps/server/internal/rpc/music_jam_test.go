package rpc_test

import (
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/rpc"
	"github.com/mavioai/mavio/libs/core"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
)

func TestMusicJamCollaborativeSessionLifecycle(t *testing.T) {
	ctx := t.Context()
	svc := rpc.NewMusicJamService()

	alice := core.User{ID: core.NewID(), Name: "Alice", Kind: core.UserAdmin}
	bob := core.User{ID: core.NewID(), Name: "Bob", Kind: core.UserMember}
	aliceCtx := auth.WithPrincipal(ctx, auth.Principal{User: alice})
	bobCtx := auth.WithPrincipal(ctx, auth.Principal{User: bob})

	created, err := svc.CreateJamSession(aliceCtx, musicv1.CreateJamSessionRequest_builder{
		Name: proto.String("Friday Synthwave"),
		InitialQueue: []*musicv1.MixedPlaylistEntryInput{
			musicv1.MixedPlaylistEntryInput_builder{ItemId: proto.String(core.NewID().String())}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatalf("CreateJamSession: %v", err)
	}
	code := created.GetSession().GetCode()
	if len(code) != 6 || len(created.GetSession().GetQueue()) != 1 {
		t.Fatalf("unexpected created session: %+v", created.GetSession())
	}

	// Unjoined user Bob must NOT see Alice's private room code in ListJamSessions
	// and must NOT be able to inspect room state via GetJamSession before joining.
	bobList, err := svc.ListJamSessions(bobCtx, &musicv1.ListJamSessionsRequest{})
	if err != nil || len(bobList.GetSessions()) != 0 {
		t.Fatalf("unjoined ListJamSessions = %d (err=%v), want 0 (room code leak!)", len(bobList.GetSessions()), err)
	}
	if _, err := svc.GetJamSession(bobCtx, musicv1.GetJamSessionRequest_builder{
		Code: proto.String(code),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("unjoined GetJamSession code = %v, want PermissionDenied", connect.CodeOf(err))
	}

	// Bob cannot control playback before joining.
	if _, err := svc.UpdateJamPlayback(bobCtx, musicv1.UpdateJamPlaybackRequest_builder{
		Code:    proto.String(code),
		Playing: proto.Bool(true),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("unjoined UpdateJamPlayback code = %v, want PermissionDenied", connect.CodeOf(err))
	}

	// Bob joins, adds an online track, and syncs playback.
	joined, err := svc.JoinJamSession(bobCtx, musicv1.JoinJamSessionRequest_builder{Code: proto.String(code)}.Build())
	if err != nil || len(joined.GetSession().GetParticipants()) != 2 {
		t.Fatalf("JoinJamSession = %+v, err=%v", joined, err)
	}
	added, err := svc.AddJamQueueTrack(bobCtx, musicv1.AddJamQueueTrackRequest_builder{
		Code: proto.String(code),
		Entry: musicv1.MixedPlaylistEntryInput_builder{
			OnlineTrack: musicv1.OnlineMusicTrack_builder{
				PluginId:   proto.String("dev.mavio.music-qq"),
				ExternalId: proto.String("qq-jam-1"),
				Title:      proto.String("Nightcall"),
				Artist:     proto.String("Kavinsky"),
			}.Build(),
		}.Build(),
	}.Build())
	if err != nil || len(added.GetSession().GetQueue()) != 2 {
		t.Fatalf("AddJamQueueTrack = %+v, err=%v", added, err)
	}
	synced, err := svc.UpdateJamPlayback(bobCtx, musicv1.UpdateJamPlaybackRequest_builder{
		Code:         proto.String(code),
		CurrentIndex: proto.Int32(1),
		Playing:      proto.Bool(true),
		PositionMs:   proto.Int64(42000),
	}.Build())
	if err != nil || !synced.GetSession().GetPlaying() || synced.GetSession().GetPositionMs() != 42000 {
		t.Fatalf("UpdateJamPlayback = %+v, err=%v", synced, err)
	}
	// Polling GetJamSession while playing must keep UpdatedAt anchored to the last
	// real mutation so clients do not mistake clock ticks for remote state changes.
	polled, err := svc.GetJamSession(bobCtx, musicv1.GetJamSessionRequest_builder{Code: proto.String(code)}.Build())
	if err != nil {
		t.Fatalf("GetJamSession while playing: %v", err)
	}
	if !polled.GetSession().GetUpdatedAt().AsTime().Equal(synced.GetSession().GetUpdatedAt().AsTime()) {
		t.Fatalf("UpdatedAt mutated on read poll: got %v, want %v", polled.GetSession().GetUpdatedAt().AsTime(), synced.GetSession().GetUpdatedAt().AsTime())
	}
	// Host deletes track 0 (before currentIndex=1) -> currentIndex must decrement to 0.
	afterDel, err := svc.RemoveJamQueueTrack(aliceCtx, musicv1.RemoveJamQueueTrackRequest_builder{
		Code:    proto.String(code),
		EntryId: proto.String(added.GetSession().GetQueue()[0].GetId()),
	}.Build())
	if err != nil || afterDel.GetSession().GetCurrentIndex() != 0 {
		t.Fatalf("RemoveJamQueueTrack before currentIndex = %+v, err=%v", afterDel, err)
	}

	// Host Alice leaves -> Bob automatically becomes host!
	if _, err := svc.LeaveJamSession(aliceCtx, musicv1.LeaveJamSessionRequest_builder{Code: proto.String(code)}.Build()); err != nil {
		t.Fatalf("LeaveJamSession(alice): %v", err)
	}
	got, err := svc.GetJamSession(bobCtx, musicv1.GetJamSessionRequest_builder{Code: proto.String(code)}.Build())
	if err != nil || got.GetSession().GetHostUserId() != bob.ID.String() {
		t.Fatalf("host transfer failed: %+v, err=%v", got, err)
	}

	// Last participant leaves -> room cleaned up.
	if _, err := svc.LeaveJamSession(bobCtx, musicv1.LeaveJamSessionRequest_builder{Code: proto.String(code)}.Build()); err != nil {
		t.Fatalf("LeaveJamSession(bob): %v", err)
	}
	if _, err := svc.GetJamSession(bobCtx, musicv1.GetJamSessionRequest_builder{Code: proto.String(code)}.Build()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("expected NotFound after last member left, got %v", err)
	}
}

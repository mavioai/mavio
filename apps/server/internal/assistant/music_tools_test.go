package assistant

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	assistantv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/assistant/v1"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
)

type stubMusicDiscover struct {
	musicv1connect.UnimplementedMusicDiscoverServiceHandler
}

func (stubMusicDiscover) SearchOnlineMusic(_ context.Context, _ *musicv1.SearchOnlineMusicRequest) (*musicv1.SearchOnlineMusicResponse, error) {
	return &musicv1.SearchOnlineMusicResponse{}, nil
}

func TestPlayOnlineMusicNilActGuardAndDefaultExtKey(t *testing.T) {
	s := New(Config{Services: Services{
		MusicDiscover: stubMusicDiscover{},
	}})
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: core.User{ID: core.NewID(), Name: "tester"}})
	args := json.RawMessage(`{"plugin_id":"dev.mavio.music-qq","external_id":"qq-42","title":"Qingtian","artist":"Jay Chou"}`)

	// Headless / device-less call (c.act == nil) must NOT panic; it returns a structured no_device failure.
	headless := &call{s: s, ctx: ctx, act: nil}
	if _, err := s.tool["play_online_music"].run(headless, args); err == nil {
		t.Fatalf("expected no_device error when c.act is nil, got nil")
	}

	// Active device call dispatches PlayAction with online_tracks and default external_id_key.
	var got *assistantv1.ClientAction
	active := &call{s: s, ctx: ctx, act: func(a *assistantv1.ClientAction) { got = a }}
	if _, err := s.tool["play_online_music"].run(active, args); err != nil {
		t.Fatalf("play_online_music failed: %v", err)
	}
	if got == nil || got.GetPlay() == nil || len(got.GetPlay().GetOnlineTracks()) != 1 {
		t.Fatalf("unexpected ClientAction: %+v", got)
	}
	tr := got.GetPlay().GetOnlineTracks()[0]
	if tr.GetExternalIdKey() != "qqmusic" || tr.GetExternalId() != "qq-42" {
		t.Fatalf("online track = %+v, want external_id_key=qqmusic external_id=qq-42", tr)
	}
}

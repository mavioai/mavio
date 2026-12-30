package rpc

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestLyricsDurationGuardAndCandidateRanking(t *testing.T) {
	// Studio (187s) vs MV (204s) for "Thunder" by Imagine Dragons.
	studio := pluginv1.RemoteLyrics_builder{
		Id:       proto.String("studio-187"),
		Name:     proto.String("Thunder"),
		Artists:  []string{"Imagine Dragons"},
		Duration: durationpb.New(187 * time.Second),
		Synced:   proto.Bool(true),
	}.Build()
	mv := pluginv1.RemoteLyrics_builder{
		Id:       proto.String("mv-204"),
		Name:     proto.String("Thunder"),
		Artists:  []string{"Imagine Dragons"},
		Duration: durationpb.New(204 * time.Second),
		Synced:   proto.Bool(true),
	}.Build()

	// When both exist, pickLyricsCandidate prefers the duration-matching version.
	got := pickLyricsCandidate([]*pluginv1.RemoteLyrics{studio, mv}, "Thunder", "Imagine Dragons", 204_000)
	if got == nil || got.GetId() != "mv-204" {
		t.Fatalf("pickLyricsCandidate got = %v, want mv-204", got.GetId())
	}

	// Cross-platform 187s studio lyrics on a 204s MV audio triggers duration mismatch (17s > 8s).
	syncedResp := libraryv1.GetLyricsResponse_builder{
		Synced: proto.Bool(true),
		Lines: []*libraryv1.LyricLine{
			libraryv1.LyricLine_builder{
				Start:       durationpb.New(8 * time.Second),
				Text:        proto.String("Just a young gun with a quick fuse"),
				Translation: proto.String("年少轻狂一点就着"),
			}.Build(),
		},
	}.Build()
	if !lyricsDurationMismatched(204_000, studio, syncedResp) {
		t.Fatalf("expected 187s studio lyrics on 204s MV to be flagged as mismatched")
	}
	if lyricsDurationMismatched(189_000, studio, syncedResp) {
		t.Fatalf("expected 187s studio lyrics on 189s audio (2s diff) to stay synced")
	}

	// Demoting strips timestamps/cues while preserving text & bilingual translation.
	demoted := demoteToUnsyncedLyrics(syncedResp)
	if demoted.GetSynced() {
		t.Fatalf("expected demoted lyrics Synced = false")
	}
	if len(demoted.GetLines()) != 1 || demoted.GetLines()[0].GetStart() != nil || demoted.GetLines()[0].GetTranslation() != "年少轻狂一点就着" {
		t.Fatalf("unexpected demoted line: %+v", demoted.GetLines())
	}
}

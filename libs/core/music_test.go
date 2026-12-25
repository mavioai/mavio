package core

import (
	"testing"
	"time"
)

func TestMusicEntitiesValidate(t *testing.T) {
	uid := NewID()
	iid := NewID()
	id := NewID()

	aa := &AudioAnalysis{
		ItemID:       iid,
		LoudnessLUFS: -14.2,
		BPM:          120,
		FadeIn:       200 * time.Millisecond,
		FadeOut:      3 * time.Minute,
	}
	if err := aa.Validate(); err != nil {
		t.Fatalf("AudioAnalysis.Validate() = %v", err)
	}

	ule := &UserLibraryEntry{ID: id, UserID: uid, ItemID: iid, Kind: KindMusicAlbum}
	if err := ule.Validate(); err != nil {
		t.Fatalf("UserLibraryEntry.Validate() = %v", err)
	}
	badUle := &UserLibraryEntry{ID: id, UserID: uid, ItemID: iid, Kind: KindMovie}
	if err := badUle.Validate(); err == nil {
		t.Fatal("UserLibraryEntry with KindMovie should fail validation")
	}

	pe := &PlayEvent{ID: id, UserID: uid, ItemID: iid, DurationPlayed: 2 * time.Minute, Completed: true}
	if err := pe.Validate(); err != nil {
		t.Fatalf("PlayEvent.Validate() = %v", err)
	}

	pq := &PlayQueue{ID: id, UserID: uid, ItemIDs: []ID{iid}, Repeat: RepeatAll}
	if err := pq.Validate(); err != nil {
		t.Fatalf("PlayQueue.Validate() = %v", err)
	}

	fc := &FlowConfig{ID: id, UserID: uid, Name: "Late Night Focus", SeedKind: FlowSeedMood, SeedValue: "chill", TargetCount: 25, RotateEveryHours: 24}
	if err := fc.Validate(); err != nil {
		t.Fatalf("FlowConfig.Validate() = %v", err)
	}
}

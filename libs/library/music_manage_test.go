package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
)

func minimalTestFLAC() []byte {
	out := []byte("fLaC")
	out = append(out, 0x00, 0x00, 0x00, 0x22)
	si := make([]byte, 34)
	si[0] = 0x10
	si[2] = 0x10
	si[10] = 0x0A
	si[11] = 0xC4
	si[12] = 0x42
	si[13] = 0xF0
	si[17] = 44
	out = append(out, si...)
	out = append(out, 0x81, 0x00, 0x00, 0x10)
	out = append(out, make([]byte, 16)...)
	return out
}

func TestMusicManagerPreviewApplyUndo(t *testing.T) {
	ctx := t.Context()
	root := filepath.ToSlash(t.TempDir())
	srcRel := "unsorted/raw.flac"
	full := filepath.FromSlash(root + "/" + srcRel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, minimalTestFLAC(), 0o644); err != nil {
		t.Fatal(err)
	}

	ms := newMemStore()
	lib := core.Library{ID: core.NewID(), Name: "Music", Kind: core.LibraryMusic, Paths: []string{root}}
	if err := ms.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	tn := 3
	it := core.Item{
		ID:             core.NewID(),
		LibraryID:      lib.ID,
		Kind:           core.KindTrack,
		Name:           "晴天",
		Album:          "叶惠美",
		Artists:        []string{"周杰伦"},
		AlbumArtists:   []string{"周杰伦"},
		IndexNumber:    &tn,
		ProductionYear: 2003,
		ISRC:           "TWK970300403",
		Path:           root + "/" + srcRel,
		DateAdded:      time.Now(),
	}
	if err := ms.Items().Upsert(ctx, it); err != nil {
		t.Fatal(err)
	}

	mgr := NewMusicManager(ms)
	plan, err := mgr.Preview(ctx, []core.ID{it.ID}, true, true)
	if err != nil {
		t.Fatalf("Preview() error = %v", err)
	}
	if len(plan.Diffs) != 1 || len(plan.Diffs[0].TagDiffs) < 4 || plan.Diffs[0].NewPath == "" {
		t.Fatalf("unexpected plan = %+v", plan)
	}

	undoID, updated, err := mgr.Apply(ctx, plan.ID)
	if err != nil || updated != 1 {
		t.Fatalf("Apply() = undo=%q updated=%d err=%v", undoID, updated, err)
	}
	newFull := filepath.FromSlash(plan.Diffs[0].NewPath)
	raw, err := os.ReadFile(newFull)
	if err != nil {
		t.Fatalf("read organized file: %v", err)
	}
	tags, err := metadata.ReadAudioTags(ctx, "03.flac", raw)
	if err != nil || tags.Title != "晴天" || tags.ISRC != "TWK970300403" || tags.TrackNumber != 3 {
		t.Fatalf("written tags = %+v, err=%v", tags, err)
	}

	restored, err := mgr.Undo(ctx, undoID)
	if err != nil || restored != 1 {
		t.Fatalf("Undo() = restored=%d err=%v", restored, err)
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatalf("original file not restored: %v", err)
	}
}

func TestMusicManagerCaseOnlyRenameAndDuplicateTracklessSafety(t *testing.T) {
	ctx := t.Context()
	root := filepath.ToSlash(t.TempDir())

	// 1. Case-only path rename (critical on case-insensitive macOS APFS / Windows NTFS).
	lowerRel := "jay chou/fantasy (2001)/01 - love.flac"
	lowerFull := filepath.FromSlash(root + "/" + lowerRel)
	if err := os.MkdirAll(filepath.Dir(lowerFull), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lowerFull, minimalTestFLAC(), 0o644); err != nil {
		t.Fatal(err)
	}
	lrcFull := filepath.FromSlash(root + "/jay chou/fantasy (2001)/01 - love.lrc")
	if err := os.WriteFile(lrcFull, []byte("[00:01.00]Hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Two trackless tracks with identical sanitized title/artist/album must NOT overwrite each other.
	dup1Rel := "unsorted/a.flac"
	dup2Rel := "unsorted/b.flac"
	if err := os.MkdirAll(filepath.FromSlash(root+"/unsorted"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.FromSlash(root+"/"+dup1Rel), minimalTestFLAC(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.FromSlash(root+"/"+dup2Rel), minimalTestFLAC(), 0o644); err != nil {
		t.Fatal(err)
	}

	ms := newMemStore()
	lib := core.Library{ID: core.NewID(), Name: "Music", Kind: core.LibraryMusic, Paths: []string{root}}
	if err := ms.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	tn := 1
	caseItem := core.Item{
		ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindTrack,
		Name: "Love", Album: "Fantasy", Artists: []string{"Jay Chou"}, AlbumArtists: []string{"Jay Chou"},
		IndexNumber: &tn, ProductionYear: 2001, Path: root + "/" + lowerRel, DateAdded: time.Now(),
	}
	dup1 := core.Item{
		ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindTrack,
		Name: "Bonus", Album: "Extras", Artists: []string{"Artist"}, AlbumArtists: []string{"Artist"},
		Path: root + "/" + dup1Rel, DateAdded: time.Now(),
	}
	dup2 := core.Item{
		ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindTrack,
		Name: "Bonus", Album: "Extras", Artists: []string{"Artist"}, AlbumArtists: []string{"Artist"},
		Path: root + "/" + dup2Rel, DateAdded: time.Now(),
	}
	for _, it := range []core.Item{caseItem, dup1, dup2} {
		if err := ms.Items().Upsert(ctx, it); err != nil {
			t.Fatal(err)
		}
	}

	mgr := NewMusicManager(ms)
	plan, err := mgr.Preview(ctx, []core.ID{caseItem.ID, dup1.ID, dup2.ID}, false, true)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if len(plan.Diffs) != 3 {
		t.Fatalf("expected 3 diffs, got %d", len(plan.Diffs))
	}
	if plan.Diffs[1].NewPath == plan.Diffs[2].NewPath {
		t.Fatalf("duplicate trackless items collided on %q", plan.Diffs[1].NewPath)
	}

	undoID, updated, err := mgr.Apply(ctx, plan.ID)
	if err != nil || updated != 3 {
		t.Fatalf("Apply = undo=%q updated=%d err=%v", undoID, updated, err)
	}
	for _, d := range plan.Diffs {
		if _, err := os.Stat(filepath.FromSlash(d.NewPath)); err != nil {
			t.Fatalf("organized file missing (self-deleted!): %q: %v", d.NewPath, err)
		}
	}
	if _, err := mgr.Undo(ctx, undoID); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if _, err := os.Stat(lowerFull); err != nil {
		t.Fatalf("case-only undo deleted file %q: %v", lowerFull, err)
	}
}

func TestExpandCueSheet(t *testing.T) {
	cue := []byte(`PERFORMER "周杰伦"
TITLE "叶惠美"
REM DATE 2003
REM GENRE Mandopop
FILE "Ye Hui Mei.flac" WAVE
  TRACK 01 AUDIO
    TITLE "以父之名"
    INDEX 01 00:00:00
  TRACK 02 AUDIO
    TITLE "晴天"
    INDEX 01 05:42:00
`)
	sheet, tracks, err := ExpandCueSheet(cue, "/music/Jay/YeHuiMei", core.NewID(), core.NewID(), 10*time.Minute, 123456, time.Now())
	if err != nil || sheet.Title != "叶惠美" || len(tracks) != 2 {
		t.Fatalf("ExpandCueSheet = %+v, len=%d, err=%v", sheet, len(tracks), err)
	}
	if tracks[0].Source.CueStart != 0 || tracks[0].Source.CueEnd != 5*time.Minute+42*time.Second {
		t.Errorf("track0 cue = [%v, %v]", tracks[0].Source.CueStart, tracks[0].Source.CueEnd)
	}
	if tracks[1].Item.Name != "晴天" || tracks[1].Item.ProductionYear != 2003 {
		t.Errorf("track1 item = %+v", tracks[1].Item)
	}
}

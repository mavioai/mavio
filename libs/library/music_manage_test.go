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

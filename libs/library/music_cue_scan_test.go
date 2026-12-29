package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func TestCueSheetTracksSurviveSecondUnchangedScan(t *testing.T) {
	ctx := t.Context()
	rootDir := t.TempDir()
	albumDir := filepath.Join(rootDir, "Pink Floyd", "Dark Side")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(albumDir, "album.flac"), []byte("fLaC0000"), 0o644); err != nil {
		t.Fatal(err)
	}
	cue := `PERFORMER "Pink Floyd"
TITLE "Dark Side"
FILE "album.flac" WAVE
  TRACK 01 AUDIO
    TITLE "Speak to Me"
    INDEX 01 00:00:00
  TRACK 02 AUDIO
    TITLE "Breathe"
    INDEX 01 01:13:00
`
	if err := os.WriteFile(filepath.Join(albumDir, "album.cue"), []byte(cue), 0o644); err != nil {
		t.Fatal(err)
	}

	st := newMemStore()
	lib := core.Library{
		ID:    core.NewID(),
		Name:  "Music",
		Kind:  core.LibraryMusic,
		Paths: []string{filepath.ToSlash(rootDir)},
	}
	if err := st.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}

	sc := &Scanner{Store: st, Resolver: NewResolver()}
	// First scan: folder changed == true -> expands CUE tracks.
	if _, err := sc.Scan(ctx, lib); err != nil {
		t.Fatalf("first scan: %v", err)
	}
	page1, err := st.Items().Query(ctx, core.ItemQuery{
		LibraryIDs: []core.ID{lib.ID},
		Kinds:      []core.ItemKind{core.KindTrack},
		Limit:      20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(page1.Items), 2; got != want {
		t.Fatalf("after 1st scan: tracks = %d, want %d", got, want)
	}

	// Second scan: folder unchanged (changed == false) -> sc.touch MUST keep CUE tracks alive!
	if _, err := sc.Scan(ctx, lib); err != nil {
		t.Fatalf("second scan: %v", err)
	}
	page2, err := st.Items().Query(ctx, core.ItemQuery{
		LibraryIDs: []core.ID{lib.ID},
		Kinds:      []core.ItemKind{core.KindTrack},
		Limit:      20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(page2.Items), 2; got != want {
		t.Fatalf("after 2nd unchanged scan: tracks = %d (missing tracks lost!), want %d", got, want)
	}
	for _, it := range page2.Items {
		if it.MissingSince != nil {
			t.Fatalf("CUE track %q was wrongly marked missing after 2nd scan", it.Name)
		}
	}
}

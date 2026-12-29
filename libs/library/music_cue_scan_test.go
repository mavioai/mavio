package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	// Reference album.wav (classic EAC/XLD pattern) even though the actual file on disk is album.flac.
	cue := `PERFORMER "Pink Floyd"
TITLE "Dark Side"
FILE "album.wav" WAVE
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
	// First scan: folder changed == true -> expands CUE tracks via .wav -> .flac fallback.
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
		t.Fatalf("after 1st scan: tracks = %d, want %d (EAC .wav fallback failed or album.flac duplicated)", got, want)
	}
	for _, it := range page1.Items {
		if !strings.Contains(it.Path, "album.flac#track=") {
			t.Fatalf("expected virtual path referencing album.flac, got %q", it.Path)
		}
	}

	// Simulate probed MediaSources + scraped metadata on the last track ("Breathe").
	var breathe core.Item
	for _, it := range page1.Items {
		if it.Name == "Breathe" {
			breathe = it
		}
	}
	breathe.Genres = []string{"Progressive Rock"}
	breathe.Runtime = 2*time.Minute + 49*time.Second
	breathe.ExternalIDs = map[core.Provider]string{"musicbrainz_track": "mbid-123"}
	if err := st.Items().Upsert(ctx, breathe); err != nil {
		t.Fatal(err)
	}
	srcs, _ := st.MediaSources().ListForItem(ctx, breathe.ID)
	srcs[0].CueEnd = srcs[0].CueStart + breathe.Runtime
	srcs[0].Duration = breathe.Runtime
	srcs[0].ProbedAt = time.Now().UTC()
	if err := st.MediaSources().Replace(ctx, breathe.ID, srcs); err != nil {
		t.Fatal(err)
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

	// Third scan: modify folder by adding cover.jpg -> sc.save runs expandMusicCueSheets
	// and MUST preserve scraped metadata, probed Runtime, and ProbedAt!
	if err := os.WriteFile(filepath.Join(albumDir, "cover.jpg"), []byte{0xff, 0xd8, 0xff}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.Scan(ctx, lib); err != nil {
		t.Fatalf("third modified scan: %v", err)
	}
	gotBreathe, err := st.Items().Get(ctx, breathe.ID)
	if err != nil {
		t.Fatalf("get breathe after 3rd scan: %v", err)
	}
	if gotBreathe.Runtime != breathe.Runtime {
		t.Fatalf("rescan wiped probed Runtime: got %v, want %v", gotBreathe.Runtime, breathe.Runtime)
	}
	if len(gotBreathe.Genres) != 1 || gotBreathe.Genres[0] != "Progressive Rock" {
		t.Fatalf("rescan wiped scraped Genres: got %v", gotBreathe.Genres)
	}
	if gotBreathe.ExternalIDs["musicbrainz_track"] != "mbid-123" {
		t.Fatalf("rescan wiped ExternalIDs: got %v", gotBreathe.ExternalIDs)
	}
	gotSrcs, _ := st.MediaSources().ListForItem(ctx, breathe.ID)
	if len(gotSrcs) != 1 || gotSrcs[0].ProbedAt.IsZero() {
		t.Fatalf("rescan wiped ProbedAt on unchanged CUE MediaSource: %+v", gotSrcs)
	}

	// Fourth scan: edit track title inside album.cue (advancing its mtime) ->
	// unlocked Name should refresh while keeping scraped Genres/ExternalIDs/Runtime/ProbedAt!
	editedCue := strings.Replace(cue, `"Breathe"`, `"Breathe (In the Air)"`, 1)
	cuePath := filepath.Join(albumDir, "album.cue")
	if err := os.WriteFile(cuePath, []byte(editedCue), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(cuePath, future, future); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.Scan(ctx, lib); err != nil {
		t.Fatalf("fourth cue-edited scan: %v", err)
	}
	gotEdited, err := st.Items().Get(ctx, breathe.ID)
	if err != nil {
		t.Fatalf("get breathe after 4th scan: %v", err)
	}
	if gotEdited.Name != "Breathe (In the Air)" {
		t.Fatalf("CUE title edit did not sync: got %q, want %q", gotEdited.Name, "Breathe (In the Air)")
	}
	if gotEdited.Runtime != breathe.Runtime || len(gotEdited.Genres) != 1 || gotEdited.ExternalIDs["musicbrainz_track"] != "mbid-123" {
		t.Fatalf("CUE title edit wiped scraped metadata: %+v", gotEdited)
	}
}

func TestLyricStemAndArtistDirWithLooseTrack(t *testing.T) {
	if got, want := LyricStem("Artist/Album/CDImage.flac#track=02"), "Artist/Album/CDImage.track02"; got != want {
		t.Fatalf("LyricStem(cue) = %q, want %q", got, want)
	}
	if got, want := LyricStem("Artist/Album/01 - Song.flac"), "Artist/Album/01 - Song"; got != want {
		t.Fatalf("LyricStem(plain) = %q, want %q", got, want)
	}

	// Artist root containing both child album folders and a stray loose audio file
	// must resolve as KindMusicArtist so child albums keep their artist container.
	ctx := t.Context()
	rootDir := t.TempDir()
	artistDir := filepath.Join(rootDir, "Jay Chou")
	albumDir := filepath.Join(artistDir, "Fantasy (2001)")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artistDir, "stray-single.flac"), []byte("flac"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(albumDir, "01 - Love.flac"), []byte("flac"), 0o644); err != nil {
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
	if _, err := sc.Scan(ctx, lib); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	page, err := st.Items().Query(ctx, core.ItemQuery{
		LibraryIDs: []core.ID{lib.ID},
		Limit:      50,
	})
	if err != nil {
		t.Fatal(err)
	}
	var artistID, albumParent core.ID
	for _, it := range page.Items {
		if it.Kind == core.KindMusicArtist && it.Name == "Jay Chou" {
			artistID = it.ID
		}
		if it.Kind == core.KindMusicAlbum && it.Name == "Fantasy" {
			albumParent = it.ParentID
		}
	}
	if artistID.IsZero() {
		t.Fatalf("expected Jay Chou to resolve as KindMusicArtist, got items: %+v", page.Items)
	}
	if albumParent != artistID {
		t.Fatalf("album parent = %s, want artistID %s", albumParent, artistID)
	}
}

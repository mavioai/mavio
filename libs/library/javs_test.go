package library

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// work returns the JAV work of a code key.
func (f *scanFixture) work(key string) core.Item {
	f.t.Helper()
	it, err := f.store.Items().GetByCode(f.t.Context(), f.lib.ID, key)
	if err != nil {
		f.t.Fatalf("no work %s: %v", key, err)
	}
	return it
}

func (f *scanFixture) sourcePaths(id core.ID) []string {
	var paths []string
	for _, s := range f.store.sources[id] {
		paths = append(paths, s.Path[len(f.root)+1:])
	}
	slices.Sort(paths)
	return paths
}

func TestScanJAV(t *testing.T) {
	f := newScan(t, core.LibraryJAV)
	tree(t, f.root,
		"S1/SSIS-001.mp4", "S1/SSIS-001-C.mp4", "S1/SSIS-001-trailer.mp4",
		"Dup/ssis001.mkv",
		"Parts/ABP-123-cd1.mp4", "Parts/ABP-123-cd2.mp4",
		"holiday.mp4", "notes.txt")
	st := f.scan()
	if st.Ignored != 1 {
		t.Errorf("ignored = %d, want = 1", st.Ignored)
	}
	ssis := f.work("SSIS-001")
	if ssis.Kind != core.KindJAV || ssis.Code != "SSIS-001" || ssis.JAVSystem != core.JAVSystemCensored || ssis.Name != "SSIS-001" {
		t.Errorf("SSIS-001 = %+v", ssis)
	}
	if got, want := f.sourcePaths(ssis.ID), []string{"Dup/ssis001.mkv", "S1/SSIS-001-C.mp4", "S1/SSIS-001.mp4"}; !slices.Equal(got, want) {
		t.Errorf("SSIS-001 sources: got = %v, want = %v", got, want)
	}
	for _, s := range f.store.sources[ssis.ID] {
		if want := s.Path == f.root+"/S1/SSIS-001-C.mp4"; (s.Variant.HardSubLanguage != "") != want {
			t.Errorf("variant of %s = %+v", s.Path, s.Variant)
		}
	}
	if trailer := f.item("S1/SSIS-001-trailer.mp4"); trailer.Extra != core.ExtraTrailer || trailer.OwnerID != ssis.ID {
		t.Errorf("trailer = %+v", trailer)
	}
	abp := f.work("ABP-123")
	if srcs := f.store.sources[abp.ID]; len(srcs) != 1 || len(srcs[0].Parts) != 1 || srcs[0].Path != f.root+"/Parts/ABP-123-cd1.mp4" {
		t.Errorf("ABP-123 sources = %+v", srcs)
	}

	// Unchanged, nothing is saved once probed.
	for id, srcs := range f.store.sources {
		for i := range srcs {
			srcs[i].ProbedAt = f.clock
		}
		f.store.sources[id] = srcs
	}
	f.clock = f.clock.Add(time.Hour)
	if st = f.scan(); st.Saved != 0 || st.Missing != 0 {
		t.Errorf("rescan = %+v", st)
	}

	// A version gone leaves the others.
	if err := os.Remove(f.root + "/Dup/ssis001.mkv"); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Hour)
	f.scan()
	if got, want := f.sourcePaths(ssis.ID), []string{"S1/SSIS-001-C.mp4", "S1/SSIS-001.mp4"}; !slices.Equal(got, want) {
		t.Errorf("SSIS-001 sources after a version went: got = %v, want = %v", got, want)
	}

	// The folder of the work's path gone, the work moves to its other
	// version's, keeping its ID.
	tree(t, f.root, "Dup/SSIS-001.mp4")
	f.clock = f.clock.Add(time.Hour)
	f.scan()
	if err := os.RemoveAll(f.root + "/S1"); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Hour)
	f.scan()
	moved := f.work("SSIS-001")
	if moved.ID != ssis.ID || moved.Path != f.root+"/Dup/SSIS-001.mp4" || moved.MissingSince != nil {
		t.Errorf("moved = %+v", moved)
	}
	if got, want := f.sourcePaths(ssis.ID), []string{"Dup/SSIS-001.mp4"}; !slices.Equal(got, want) {
		t.Errorf("SSIS-001 sources after its folder went: got = %v, want = %v", got, want)
	}
}

func TestScanJAVAdoptsWanted(t *testing.T) {
	f := newScan(t, core.LibraryJAV)
	wanted := core.Item{
		ID: core.NewID(), LibraryID: f.lib.ID, Kind: core.KindJAV, Name: "タイトル", Virtual: true,
		Code: "SSIS-001", CodeKey: "SSIS-001", Monitored: true,
	}
	if err := f.store.Items().Upsert(t.Context(), wanted); err != nil {
		t.Fatal(err)
	}
	tree(t, f.root, "SSIS-001.mp4")
	f.scan()
	got := f.work("SSIS-001")
	if got.ID != wanted.ID || got.Virtual || got.Name != "タイトル" || got.Path != f.root+"/SSIS-001.mp4" {
		t.Errorf("adopted = %+v", got)
	}
}

// A version in another folder than the work's path goes with its file,
// though the work's folder is unchanged and not saved again.
func TestScanJAVVersionElsewhereGone(t *testing.T) {
	f := newScan(t, core.LibraryJAV)
	tree(t, f.root, "S1/SSIS-001.mp4")
	f.scan()
	tree(t, f.root, "Dup/ssis001.mkv")
	f.clock = f.clock.Add(time.Hour)
	f.scan()
	ssis := f.work("SSIS-001")
	if got, want := f.sourcePaths(ssis.ID), []string{"Dup/ssis001.mkv", "S1/SSIS-001.mp4"}; !slices.Equal(got, want) {
		t.Fatalf("SSIS-001 sources: got = %v, want = %v", got, want)
	}
	if err := os.Remove(f.root + "/Dup/ssis001.mkv"); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Hour)
	f.scan()
	if got, want := f.sourcePaths(ssis.ID), []string{"S1/SSIS-001.mp4"}; !slices.Equal(got, want) {
		t.Errorf("SSIS-001 sources after a version went: got = %v, want = %v", got, want)
	}
	if got := f.work("SSIS-001"); got.ID != ssis.ID || got.Path != f.root+"/S1/SSIS-001.mp4" {
		t.Errorf("work = %+v", got)
	}
}

package library

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// tree creates files below dir; names ending in "/" are folders.
func tree(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if f[len(f)-1] == '/' {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type scanFixture struct {
	t     *testing.T
	root  string
	lib   core.Library
	store *memStore
	sc    *Scanner
	clock time.Time
}

func newScan(t *testing.T, kind core.LibraryKind) *scanFixture {
	root := filepath.ToSlash(t.TempDir())
	f := &scanFixture{t: t, root: root, store: newMemStore(), clock: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}
	f.lib = core.Library{ID: core.NewID(), Name: "Test", Kind: kind, Paths: []string{root}}
	f.sc = &Scanner{Store: f.store, Resolver: NewResolver(), Now: func() time.Time { return f.clock }}
	return f
}

func (f *scanFixture) scan() ScanStats {
	f.t.Helper()
	st, err := f.sc.Scan(f.t.Context(), f.lib)
	if err != nil {
		f.t.Fatal(err)
	}
	return st
}

// items returns the present items as path (relative to the root) → kind.
func (f *scanFixture) items() map[string]core.ItemKind {
	out := map[string]core.ItemKind{}
	for p, it := range f.store.present() {
		rel, _ := filepath.Rel(f.root, p)
		out[filepath.ToSlash(rel)] = it.Kind
	}
	return out
}

func (f *scanFixture) item(rel string) core.Item {
	f.t.Helper()
	it, ok := f.store.present()[f.root+"/"+rel]
	if !ok {
		f.t.Fatalf("no item %s", rel)
	}
	return it
}

// touchLater moves a path's modification time forward, as a later write
// would.
func touchLater(t *testing.T, p string, d time.Duration) {
	t.Helper()
	at := time.Now().Add(d)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestScanMovies(t *testing.T) {
	f := newScan(t, core.LibraryMovies)
	tree(t, f.root, "Up (2009)/Up (2009).mkv", "Up (2009)/Up (2009)-trailer.mkv", "Up (2009)/trailers/Teaser.mkv",
		"Brazil (1985)/Brazil (1985).mkv", "Brazil (1985)/Brazil (1985) - 1080p.mkv", "loose.mp4", "notes.txt")
	st := f.scan()
	want := map[string]core.ItemKind{
		"Up (2009)/Up (2009).mkv":         core.KindMovie,
		"Up (2009)/Up (2009)-trailer.mkv": core.KindVideo,
		"Up (2009)/trailers/Teaser.mkv":   core.KindVideo,
		"Brazil (1985)/Brazil (1985).mkv": core.KindMovie,
		"loose.mp4":                       core.KindMovie,
	}
	if got := f.items(); !maps.Equal(got, want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	up := f.item("Up (2009)/Up (2009).mkv")
	if up.Name != "Up" || up.ProductionYear != 2009 {
		t.Errorf("Up = %q %d", up.Name, up.ProductionYear)
	}
	trailer := f.item("Up (2009)/Up (2009)-trailer.mkv")
	if trailer.Extra != core.ExtraTrailer || trailer.OwnerID != up.ID || trailer.Name != "Trailer" {
		t.Errorf("trailer = %+v", trailer)
	}
	brazil := f.item("Brazil (1985)/Brazil (1985).mkv")
	if srcs := f.store.sources[brazil.ID]; len(srcs) != 2 || srcs[1].Name != "1080p" {
		t.Errorf("Brazil sources = %+v", srcs)
	}
	if st.Probes != 5 || len(f.store.jobs) != 5 {
		t.Errorf("probes = %d, jobs = %d", st.Probes, len(f.store.jobs))
	}

	// Unchanged: everything is pruned and nothing is saved.
	f.clock = f.clock.Add(time.Hour)
	st = f.scan()
	if st.Listed != 0 || st.Saved != 0 || st.Missing != 0 || len(f.items()) != 5 {
		t.Errorf("rescan = %+v, items %v", st, f.items())
	}

	// A new trailer in the extras folder is found although the movie
	// folder itself did not change.
	tree(t, f.root, "Up (2009)/trailers/Final.mkv")
	touchLater(t, f.root+"/Up (2009)/trailers", time.Second)
	f.scan()
	if f.items()["Up (2009)/trailers/Final.mkv"] != core.KindVideo {
		t.Errorf("new extra = %v", f.items())
	}

	// Rename, delete and content change.
	if err := os.Rename(f.root+"/Brazil (1985)", f.root+"/Brazil (1986)"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.root+"/Brazil (1986)/Brazil (1985).mkv", f.root+"/Brazil (1986)/Brazil (1986).mkv"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f.root + "/loose.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.root+"/Up (2009)/Up (2009).mkv", []byte("longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	jobs := len(f.store.jobs)
	st = f.scan()
	got := f.items()
	if _, ok := got["Brazil (1985)/Brazil (1985).mkv"]; ok {
		t.Error("renamed folder still present")
	}
	if got["Brazil (1986)/Brazil (1986).mkv"] != core.KindMovie {
		t.Errorf("renamed movie missing: %v", got)
	}
	if _, ok := got["loose.mp4"]; ok {
		t.Error("deleted file still present")
	}
	if st.Missing != 2 {
		t.Errorf("missing = %d, want 2 (old Brazil, loose.mp4)", st.Missing)
	}
	// The changed movie is probed again, the renamed one for the first time.
	if added := len(f.store.jobs) - jobs; added != 2 {
		t.Errorf("new probe jobs = %d, want 2", added)
	}
	if srcs := f.store.sources[f.item("Up (2009)/Up (2009).mkv").ID]; srcs[0].Size != 6 {
		t.Errorf("changed source = %+v", srcs)
	}

	// Missing items are purged after the grace period.
	f.clock = f.clock.Add(31 * 24 * time.Hour)
	if st = f.scan(); st.Purged != 2 {
		t.Errorf("purged = %d", st.Purged)
	}
}

func TestScanReportsFolders(t *testing.T) {
	f := newScan(t, core.LibraryMovies)
	tree(t, f.root, "Up (2009)/Up (2009).mkv", "Brazil (1985)/Brazil (1985).mkv")
	type report struct{ read, found int }
	var reports []report
	f.sc.OnFolders = func(lib core.ID, read, found int) {
		if lib != f.lib.ID {
			t.Errorf("library = %v, want %v", lib, f.lib.ID)
		}
		reports = append(reports, report{read, found})
	}
	f.scan()
	if got, want := reports[0], (report{0, 1}); got != want {
		t.Errorf("first report = %v, want %v", got, want)
	}
	last := reports[len(reports)-1]
	if last.read != last.found || last.read < 3 {
		t.Errorf("last report = %v, want every folder read, the root and both movies'", last)
	}
	for _, r := range reports {
		if r.read > r.found {
			t.Errorf("report = %v, read more than found", r)
		}
	}
	for _, j := range f.store.jobs {
		var p ProbePayload
		if err := json.Unmarshal(j.Payload, &p); err != nil || p.LibraryID != f.lib.ID {
			t.Errorf("probe payload = %s, want library %v", j.Payload, f.lib.ID)
		}
	}
}

func TestScanUnavailableRoot(t *testing.T) {
	f := newScan(t, core.LibraryMovies)
	tree(t, f.root, "A (2000)/A (2000).mkv", "B (2001)/B (2001).mkv", "C (2002)/C (2002).mkv")
	f.scan()
	// C goes missing before the mount point disappears, and stays missing.
	if err := os.RemoveAll(filepath.Join(f.root, "C (2002)")); err != nil {
		t.Fatal(err)
	}
	if st := f.scan(); st.Missing != 1 {
		t.Fatalf("C deleted: stats %+v", st)
	}
	// The mount point disappears.
	moved := f.root + ".away"
	if err := os.Rename(f.root, moved); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(moved) })
	st := f.scan()
	if st.Unreadable != 1 || st.Missing != 0 || len(f.items()) != 2 {
		t.Errorf("unavailable root: stats %+v, items %v", st, f.items())
	}
	if c := f.store.byPath(f.root + "/C (2002)/C (2002).mkv"); c.MissingSince == nil {
		t.Errorf("C while unavailable = %+v, want = missing", c)
	}
	// It comes back.
	if err := os.Rename(moved, f.root); err != nil {
		t.Fatal(err)
	}
	if st = f.scan(); st.Missing != 0 || len(f.items()) != 2 {
		t.Errorf("after return: stats %+v, items %v", st, f.items())
	}
}

func TestScanShows(t *testing.T) {
	f := newScan(t, core.LibraryShows)
	tree(t, f.root, "Show (2010)/Season 01/Show S01E01.mkv", "Show (2010)/Season 01/Show S01E02.mkv",
		"Show (2010)/Specials/Show S00E01.mkv", "Show (2010)/trailer.mkv")
	f.scan()
	series := f.item("Show (2010)")
	season := f.item("Show (2010)/Season 01")
	ep := f.item("Show (2010)/Season 01/Show S01E02.mkv")
	special := f.item("Show (2010)/Specials/Show S00E01.mkv")
	if series.Kind != core.KindSeries || season.ParentID != series.ID || ep.ParentID != season.ID ||
		*ep.ParentIndexNumber != 1 || *ep.IndexNumber != 2 || *special.ParentIndexNumber != 0 {
		t.Errorf("series %+v\nseason %+v\nepisode %+v", series, season, ep)
	}
	if tr := f.item("Show (2010)/trailer.mkv"); tr.OwnerID != series.ID || tr.Extra != core.ExtraTrailer {
		t.Errorf("series trailer = %+v", tr)
	}
	// A new episode in the season folder.
	tree(t, f.root, "Show (2010)/Season 01/Show S01E03.mkv")
	touchLater(t, f.root+"/Show (2010)/Season 01", time.Second)
	f.scan()
	if e3 := f.item("Show (2010)/Season 01/Show S01E03.mkv"); e3.ParentID != season.ID {
		t.Errorf("new episode = %+v", e3)
	}
}

// seasonsOf lists a series' seasons by number, missing and virtual ones
// too, and fails when the series holds anything else but extras.
func (f *scanFixture) seasonsOf(series core.Item) map[int]core.Item {
	f.t.Helper()
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	out := map[int]core.Item{}
	for _, it := range f.store.items {
		if it.ParentID != series.ID {
			continue
		}
		if it.Kind != core.KindSeason || it.IndexNumber == nil {
			f.t.Fatalf("series holds %s %q, want = only numbered seasons", it.Kind, it.Name)
		}
		out[*it.IndexNumber] = it
	}
	return out
}

func TestScanEpisodesOutsideSeasonFolders(t *testing.T) {
	f := newScan(t, core.LibraryShows)
	tree(t, f.root, "Show (2010)/Show S01E01.mkv", "Show (2010)/Show S01E02.mkv", "Show (2010)/Show S02E01.mkv")
	f.scan()
	series := f.item("Show (2010)")
	seasons := f.seasonsOf(series)
	if len(seasons) != 2 {
		t.Fatalf("seasons = %v, want = 1 and 2", seasons)
	}
	one, two := seasons[1], seasons[2]
	if one.Name != "Season 1" || one.Path != "" || one.Virtual {
		t.Errorf("season 1 = %+v, want = a season without a folder", one)
	}
	for _, c := range []struct {
		rel    string
		season core.ID
	}{{"Show (2010)/Show S01E01.mkv", one.ID}, {"Show (2010)/Show S01E02.mkv", one.ID}, {"Show (2010)/Show S02E01.mkv", two.ID}} {
		if got := f.item(c.rel).ParentID; got != c.season {
			t.Errorf("%s parent = %s, want = %s", c.rel, got, c.season)
		}
	}

	// Episodes a scan before seasons without folders left in the series are
	// moved into them, though their folder did not change.
	e1 := f.item("Show (2010)/Show S01E01.mkv")
	e1.ParentID = series.ID
	if err := f.store.Items().Upsert(t.Context(), e1); err != nil {
		t.Fatal(err)
	}
	f.scan()
	if got := f.item("Show (2010)/Show S01E01.mkv").ParentID; got != one.ID {
		t.Errorf("regrouped episode parent = %s, want = %s", got, one.ID)
	}
	if got := f.seasonsOf(series); len(got) != 2 || got[1].ID != one.ID {
		t.Errorf("seasons after rescan = %v, want = the same two", got)
	}

	// A season folder takes over the season of its number.
	if err := os.MkdirAll(filepath.Join(f.root, "Show (2010)", "Season 02"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(f.root, "Show (2010)", "Show S02E01.mkv"), filepath.Join(f.root, "Show (2010)", "Season 02", "Show S02E01.mkv")); err != nil {
		t.Fatal(err)
	}
	touchLater(t, filepath.Join(f.root, "Show (2010)"), time.Second)
	f.scan()
	if s := f.item("Show (2010)/Season 02"); s.ID != two.ID {
		t.Errorf("season folder = %s, want = the season without a folder %s", s.ID, two.ID)
	}
	if got := f.item("Show (2010)/Season 02/Show S02E01.mkv").ParentID; got != two.ID {
		t.Errorf("moved episode parent = %s, want = %s", got, two.ID)
	}

	// A season without a folder is missing with its episodes, and is
	// present again when one comes back.
	for _, e := range []string{"Show S01E01.mkv", "Show S01E02.mkv"} {
		if err := os.Remove(filepath.Join(f.root, "Show (2010)", e)); err != nil {
			t.Fatal(err)
		}
	}
	touchLater(t, filepath.Join(f.root, "Show (2010)"), 2*time.Second)
	f.scan()
	if s := f.seasonsOf(series)[1]; s.MissingSince == nil {
		t.Errorf("season 1 without episodes = %+v, want = missing", s)
	}
	tree(t, f.root, "Show (2010)/Show S01E01.mkv")
	touchLater(t, filepath.Join(f.root, "Show (2010)"), 3*time.Second)
	f.scan()
	if s := f.seasonsOf(series)[1]; s.ID != one.ID || s.MissingSince != nil {
		t.Errorf("season 1 with an episode again = %+v, want = %s present", s, one.ID)
	}
}

func TestScanIgnoreFiles(t *testing.T) {
	f := newScan(t, core.LibraryMovies)
	tree(t, f.root, "A (2000)/A (2000).mkv", "Private/B (2001)/B (2001).mkv", "C/C.sample.mkv",
		"Some/D (2002)/D (2002).mkv", "Some/E (2003)/E (2003).mkv")
	// An empty .ignore ignores its folder; rules ignore what they match.
	write(t, filepath.Join(f.root, "Private", ".ignore"), "")
	write(t, filepath.Join(f.root, "Some", ".ignore"), "E (2003)/\n")
	f.scan()
	got := slices.Collect(maps.Keys(f.items()))
	slices.Sort(got)
	if !slices.Equal(got, []string{"A (2000)/A (2000).mkv", "Some/D (2002)/D (2002).mkv"}) {
		t.Errorf("items = %v", got)
	}
}

func TestScanFullReconciliation(t *testing.T) {
	f := newScan(t, core.LibraryMovies)
	tree(t, f.root, "A (2000)/A (2000).mkv")
	f.scan()
	f.sc.NoPruning = true
	if st := f.scan(); st.Pruned != 0 || st.Listed != 2 {
		t.Errorf("no pruning: %+v", st)
	}
}

func TestVersionName(t *testing.T) {
	tests := []struct {
		primary, file, want string
	}{
		{"/m/Up (2009)/Up (2009) - 2160p.mkv", "/m/Up (2009)/Up (2009) - 2160p.mkv", "2160p"},
		{"/m/Up (2009)/Up (2009) - 2160p.mkv", "/m/Up (2009)/Up (2009) - 1080p.mkv", "1080p"},
		{"/m/Up (2009)/up (2009) - [Director's Cut].mkv", "/m/Up (2009)/up (2009) - [Director's Cut].mkv", "[Director's Cut]"},
		{"/m/Up (2009)/Up (2009).mkv", "/m/Up (2009)/Up (2009).mkv", "Up (2009)"},
		{"/m/Up (2009)/Up (2009).mkv", "/m/Up (2009)/Up (2009) - 1080p.mkv", "1080p"},
		{"/m/Up/Movie.mkv", "/m/Up/Movie.mkv", "Movie"},
		{"/m/Up/Movie.mkv", "/m/Up/Movie - 4K.mkv", "4K"},
	}
	for _, tt := range tests {
		if got := versionName(tt.primary, tt.file); got != tt.want {
			t.Errorf("versionName(%q, %q) = %q, want = %q", tt.primary, tt.file, got, tt.want)
		}
	}
}

// flakyStorage fails the calls of names fail picks as a storage limiting
// its rate would.
type flakyStorage struct {
	core.Storage
	fail func(name string) bool
}

var errThrottled = errors.New("rate limit exceeded")

func (s flakyStorage) Stat(ctx context.Context, name string) (fs.FileInfo, error) {
	if s.fail(name) {
		return nil, errThrottled
	}
	return s.Storage.Stat(ctx, name)
}

func (s flakyStorage) ReadDir(ctx context.Context, name string) ([]fs.DirEntry, error) {
	if s.fail(name) {
		return nil, errThrottled
	}
	return s.Storage.ReadDir(ctx, name)
}

func TestScanStorageFailures(t *testing.T) {
	f := newScan(t, core.LibraryMovies)
	tree(t, f.root, "A (2000)/A (2000).mkv", "B (2001)/B (2001).mkv")
	failing := false
	f.lib.Paths = []string{"remote:test:Movies"}
	f.sc.Storages = &Storages{Remote: func(context.Context, string, string) (core.Storage, error) {
		st, err := OpenLocalStorage(f.root)
		return flakyStorage{st, func(name string) bool { return failing && strings.HasPrefix(name, "B (2001)/") }}, err
	}}
	if st := f.scan(); len(f.store.present()) != 2 {
		t.Fatalf("first scan: stats %+v, items %v", st, f.store.present())
	}
	// Whatever of B's folder the storage fails on, B is not missing.
	failing = true
	if st := f.scan(); st.Missing != 0 || st.Unreadable == 0 || len(f.store.present()) != 2 {
		t.Errorf("failing storage: stats %+v, items %v, want B kept", st, f.store.present())
	}
}

// countingStorage counts the calls of a storage whose listings tell what
// Stat does, as an rclone remote's.
type countingStorage struct {
	core.Storage
	mu    sync.Mutex
	stats map[string]int
	lists map[string]int
}

func (s *countingStorage) Capabilities() core.StorageCapabilities {
	return core.StorageCapabilities{ListedInfo: true}
}

func (s *countingStorage) Stat(ctx context.Context, name string) (fs.FileInfo, error) {
	s.mu.Lock()
	s.stats[name]++
	s.mu.Unlock()
	return s.Storage.Stat(ctx, name)
}

func (s *countingStorage) ReadDir(ctx context.Context, name string) ([]fs.DirEntry, error) {
	s.mu.Lock()
	s.lists[name]++
	s.mu.Unlock()
	return s.Storage.ReadDir(ctx, name)
}

func TestScanListedInfo(t *testing.T) {
	for _, tc := range []struct {
		kind  core.LibraryKind
		files []string
	}{
		{core.LibraryMovies, []string{
			"A (2000)/A (2000).mkv", "A (2000)/A (2000).nfo", "A (2000)/extras/Making of.mkv",
			"B (2001)/CD1/B (2001).mkv", "B (2001)/CD2/B (2001).mkv",
			"C (2002)/C (2002).mkv", "C (2002)/.ignore", "C (2002)/sample.mkv",
		}},
		{core.LibraryShows, []string{
			"Show/Season 1/Show S01E01.mkv", "Show/Season 1/Show S01E02.mkv", "Show/Specials/Show S00E01.mkv",
			"Show/tvshow.nfo",
		}},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			plain := newScan(t, tc.kind)
			tree(t, plain.root, tc.files...)
			if err := os.WriteFile(filepath.Join(plain.root, "C (2002)", ".ignore"), []byte("sample.mkv\n"), 0o644); err != nil && tc.kind == core.LibraryMovies {
				t.Fatal(err)
			}
			plain.scan()

			f := newScan(t, tc.kind)
			f.root = plain.root
			f.lib.Paths = []string{"remote:test:Media"}
			st := &countingStorage{stats: map[string]int{}, lists: map[string]int{}}
			f.sc.Storages = &Storages{Remote: func(context.Context, string, string) (core.Storage, error) {
				local, err := OpenLocalStorage(f.root)
				st.Storage = local
				return st, err
			}}
			f.scan()
			want, got := map[string]core.ItemKind{}, map[string]core.ItemKind{}
			for p, it := range plain.store.present() {
				want[strings.TrimPrefix(p, plain.root)] = it.Kind
			}
			for p, it := range f.store.present() {
				got[strings.TrimPrefix(p, "remote:test:Media")] = it.Kind
			}
			if !maps.Equal(got, want) {
				t.Errorf("items = %v, want = %v", got, want)
			}
			for name, n := range st.lists {
				if n != 1 {
					t.Errorf("folder %q listed %d times, want once", name, n)
				}
			}
			// Only the root is stat'ed, and .ignore files where one is.
			for name := range st.stats {
				if name != "." && path.Base(name) != ".ignore" {
					t.Errorf("stat of %q, want none of listed entries", name)
				}
			}
			if n := st.stats[".ignore"]; n != 0 {
				t.Errorf("stats of the root's .ignore = %d, want none: the root has none", n)
			}
		})
	}
}

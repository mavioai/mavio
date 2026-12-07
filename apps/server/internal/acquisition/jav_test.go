package acquisition

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
)

const (
	javTitle = "[ThZu.Cc]ssis001-C 1080p BluRay"
	javHash  = "cccccccccccccccccccccccccccccccccccccccc"
)

// TestJAVAcquisition checks a JAV work added by its code is searched for
// by its code, grabbed as a JAV download from the releases of its code
// alone and imported named by its code and variant.
func TestJAVAcquisition(t *testing.T) {
	e := newEnv(t)
	javDir := t.TempDir()
	lib := core.Library{ID: core.NewID(), Name: "JAV", Kind: core.LibraryJAV, Paths: []string{javDir}}
	if err := e.db.Libraries().Create(e.ctx, &lib); err != nil {
		t.Fatal(err)
	}
	it, w, err := e.rt.AddJAV(e.ctx, NewJAV{LibraryID: lib.ID, Code: "ssis001", QualityProfileID: e.javProfile})
	if err != nil {
		t.Fatal(err)
	}
	got := e.item(it.ID)
	if got.Kind != core.KindJAV || got.Code != "SSIS-001" || got.CodeKey != "SSIS-001" || !got.Virtual || !got.Monitored || got.JAVSystem != core.JAVSystemCensored {
		t.Errorf("item = %+v, want = virtual monitored SSIS-001", got)
	}
	if got := e.refreshes(); !slices.Equal(got, []core.ID{it.ID}) || w.QualityProfileID != e.javProfile {
		t.Errorf("refreshes = %v, wanted = %+v, want = the work's refresh queued and the work wanted", got, w)
	}
	for _, tc := range []struct {
		name string
		n    NewJAV
		want error
	}{
		{"duplicate", NewJAV{LibraryID: lib.ID, Code: "SSIS-001", QualityProfileID: e.javProfile}, core.ErrConflict},
		{"movie profile", NewJAV{LibraryID: lib.ID, Code: "SSIS-003", QualityProfileID: e.profile}, core.ErrInvalid},
		{"movie library", NewJAV{LibraryID: e.lib.ID, Code: "SSIS-002", QualityProfileID: e.javProfile}, core.ErrInvalid},
		{"no code", NewJAV{LibraryID: lib.ID, Code: "The Matrix", QualityProfileID: e.javProfile}, core.ErrInvalid},
	} {
		if _, _, err := e.rt.AddJAV(e.ctx, tc.n); !errors.Is(err, tc.want) {
			t.Errorf("%s: AddJAV() err = %v, want = %v", tc.name, err, tc.want)
		}
	}

	e.indexer.set([]*pluginv1.Release{
		torrent("other", "SSIS-002 1080p", 4*gb, "dddddddddddddddddddddddddddddddddddddddd", e.clock.Add(-time.Hour)),
		torrent("trailer", "SSIS-001 trailer 1080p", 1*gb, "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", e.clock.Add(-time.Hour)),
		torrent("work", javTitle, 4*gb, javHash, e.clock.Add(-time.Hour)),
	}, nil)
	if err := e.rt.SearchMovie(e.ctx, it.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := e.client.titles(); !slices.Equal(got, []string{javTitle}) {
		t.Fatalf("grabbed = %v, want = [%s]", got, javTitle)
	}
	if kind := e.client.added[0].GetKind(); kind != pluginv1.DownloadKind_DOWNLOAD_KIND_JAV {
		t.Errorf("download kind = %v, want = JAV", kind)
	}
	var queries []string
	for _, r := range e.indexer.requests {
		queries = append(queries, r.GetQuery())
	}
	if !slices.Contains(queries, "SSIS-001") {
		t.Errorf("queries = %q, want SSIS-001 among them", queries)
	}

	e.completed(javHash, javTitle, "ssis001-C.mp4", "SSIS-001 trailer.mp4")
	if err := e.rt.CheckQueue(e.ctx); err != nil {
		t.Fatal(err)
	}
	if d := e.download(javHash); d.State != core.DownloadImported {
		t.Fatalf("download = %s %v, want = imported", d.State, d.Messages)
	}
	if _, err := os.Stat(filepath.Join(javDir, "SSIS-001", "SSIS-001-C.mp4")); err != nil {
		t.Errorf("imported file: %v, want = SSIS-001/SSIS-001-C.mp4", err)
	}
}

// TestSyncJAVImportList checks a JAV import list adds the works of its
// codes not blocklisted, as wanted works without scraping unmonitored
// ones.
func TestSyncJAVImportList(t *testing.T) {
	e := newEnv(t)
	lib := core.Library{ID: core.NewID(), Name: "JAV", Kind: core.LibraryJAV, Paths: []string{t.TempDir()}}
	if err := e.db.Libraries().Create(e.ctx, &lib); err != nil {
		t.Fatal(err)
	}
	work := func(code, date string) *pluginv1.ListEntry {
		return pluginv1.ListEntry_builder{
			Kind: pluginv1.MediaKind_MEDIA_KIND_JAV.Enum(), Name: new(code), OriginalName: new("タイトル " + code), ReleaseDate: new(date),
			ExternalIds: map[string]string{"code": code},
		}.Build()
	}
	e.rt.ListProviders = func() []ListProvider {
		return []ListProvider{{ID: "scraper-jav", Lists: &fakeLists{pages: [][]*pluginv1.ListEntry{{
			work("SSIS-001", "2026-07-01"), work("SSIS-002", "2026-07-02"), work("SSIS-003", "2020-01-01"),
			pluginv1.ListEntry_builder{Kind: pluginv1.MediaKind_MEDIA_KIND_JAV.Enum(), Name: new("no code")}.Build(),
		}}}}}
	}
	if err := e.db.BlockedTitles().Add(e.ctx, &core.BlockedTitle{TitleKey: core.JAVTitle("SSIS-002")}); err != nil {
		t.Fatal(err)
	}
	l := core.ImportList{
		ID: core.NewID(), Kind: core.KindJAV, Name: "Actress", Plugin: "scraper-jav", List: "actress",
		Params: map[string]string{"id": `"1062909"`}, LibraryID: lib.ID, QualityProfileID: e.javProfile,
		Monitor: core.ListMonitorNone, After: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Enabled: true,
	}
	if err := e.db.ImportLists().Create(e.ctx, &l); err != nil {
		t.Fatal(err)
	}
	added, err := e.rt.SyncImportList(e.ctx, l.ID)
	if err != nil || added != 1 {
		t.Fatalf("SyncImportList() = %d, %v, want = 1 added", added, err)
	}
	var got []core.Item
	for it, err := range e.db.Items().Walk(e.ctx, core.ItemQuery{LibraryIDs: []core.ID{lib.ID}, IncludeVirtual: true, IncludeMissing: true}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, it)
	}
	if len(got) != 1 || got[0].Code != "SSIS-001" || got[0].Monitored || got[0].OriginalTitle != "タイトル SSIS-001" ||
		got[0].PremiereDate == nil || got[0].PremiereDate.Format(time.DateOnly) != "2026-07-01" || len(e.refreshes()) != 0 {
		t.Errorf("items = %+v, refreshes %v, want = SSIS-001 unmonitored with the list's details, not scraped", got, e.refreshes())
	}
	if w, err := e.db.Wanted().Get(e.ctx, got[0].ID); err != nil || w.AddedBy != l.ID {
		t.Errorf("wanted = %+v, %v, want = added by the list", w, err)
	}
	if added, err := e.rt.SyncImportList(e.ctx, l.ID); err != nil || added != 0 {
		t.Errorf("second SyncImportList() = %d, %v, want = none added", added, err)
	}

	entries, _, err := e.rt.FetchListPage(e.ctx, "scraper-jav", "actress", nil, "")
	if err != nil || len(entries) != 4 {
		t.Fatalf("FetchListPage() = %d entries, %v, want = 4", len(entries), err)
	}
	marks := func(le ListedEntry) [3]bool { return [3]bool{!le.ItemID.IsZero(), le.Wanted, le.Blocked} }
	for i, want := range [][3]bool{{true, false, false}, {false, false, true}, {}, {}} {
		if got := marks(entries[i]); got != want {
			t.Errorf("entry %s: got = %v (have, wanted, blocked), want = %v", entries[i].Entry.GetName(), got, want)
		}
	}
	if _, _, err := e.rt.FetchListPage(e.ctx, "nope", "ranking", nil, ""); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("unknown plugin: got = %v, want = ErrInvalid", err)
	}
}

// refreshes returns the items whose metadata refreshes are queued.
func (e *env) refreshes() []core.ID {
	e.t.Helper()
	page, err := e.db.Jobs().List(e.ctx, core.JobQuery{Kinds: []string{library.JobRefresh}})
	if err != nil {
		e.t.Fatal(err)
	}
	var ids []core.ID
	for _, j := range page.Items {
		var p library.ItemPayload
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			e.t.Fatal(err)
		}
		ids = append(ids, p.ItemID)
	}
	return ids
}

package acquisition

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"

	"github.com/mavioai/mavio/libs/core"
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
	var scraped []core.ID
	e.rt.Scrape = func(_ context.Context, _ core.Library, id core.ID) (core.Item, error) {
		scraped = append(scraped, id)
		return e.db.Items().Get(e.ctx, id)
	}
	it, w, err := e.rt.AddJAV(e.ctx, NewJAV{LibraryID: lib.ID, Code: "ssis001", QualityProfileID: e.profile})
	if err != nil {
		t.Fatal(err)
	}
	got := e.item(it.ID)
	if got.Kind != core.KindJAV || got.Code != "SSIS-001" || got.CodeKey != "SSIS-001" || !got.Virtual || !got.Monitored || got.JAVSystem != core.JAVSystemCensored {
		t.Errorf("item = %+v, want = virtual monitored SSIS-001", got)
	}
	if !slices.Equal(scraped, []core.ID{it.ID}) || w.QualityProfileID != e.profile {
		t.Errorf("scraped = %v, wanted = %+v, want = the work scraped and wanted", scraped, w)
	}
	for _, tc := range []struct {
		name string
		n    NewJAV
		want error
	}{
		{"duplicate", NewJAV{LibraryID: lib.ID, Code: "SSIS-001", QualityProfileID: e.profile}, core.ErrConflict},
		{"movie library", NewJAV{LibraryID: e.lib.ID, Code: "SSIS-002", QualityProfileID: e.profile}, core.ErrInvalid},
		{"no code", NewJAV{LibraryID: lib.ID, Code: "The Matrix", QualityProfileID: e.profile}, core.ErrInvalid},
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

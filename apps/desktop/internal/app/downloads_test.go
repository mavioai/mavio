package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDownloads(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	want := func(texts ...string) {
		t.Helper()
		for _, w := range texts {
			if !h.tt.HasText(w) {
				t.Errorf("no %q; texts = %q", w, h.tt.Texts())
			}
		}
	}
	d := h.core.downloads
	locked := func(fn func()) {
		d.mu.Lock()
		defer d.mu.Unlock()
		fn()
	}
	st := &h.app.settingsState.admin.downloads

	// The queue: a download's progress, and one blocked, imported by hand.
	h.app.router.Push("/settings/downloads")
	h.settle()
	want("Dune", "Downloading", "Dune.2021.1080p.BluRay.x265-GRP", "Bluray-1080p · English · 4.2 GB · Nyaa · 25 min left · 2 hours ago",
		"Arrival", "Import blocked", "350 MB", "No files found are eligible for import", "2 downloads")
	h.save(shots, "settings-downloads")
	// Importing by hand opens a sheet over the queue.
	h.click("Import Manually")
	want("Import Arrival", "Arrival.mkv", "2.5 GB · WEBDL-2160p · GRP")
	h.click("Import")
	want("Imported")
	locked(func() {
		if len(d.imported) != 1 || d.imported[0].GetId() != "q2" || d.imported[0].GetPath() != "/downloads/Arrival/Arrival.mkv" {
			t.Errorf("imported = %v, want Arrival.mkv of q2", d.imported)
		}
	})

	h.click("Done")
	if st.importOpen {
		t.Errorf("the import sheet stayed open")
	}

	// A download removed in a dialog, its release blocklisted.
	h.click("Remove")
	want("Remove Dune from the queue?")
	h.click("Blocklist the release")
	want("Search for another release")
	h.save(shots, "settings-downloads-remove")
	st.removals["q1"].search = true
	h.app.dirty()
	h.settle()
	// The dialog's Remove, after its Cancel.
	r, _ := h.tt.Find("Cancel")
	h.tt.ClickAt(ui.Point{X: r.X + r.W + 30, Y: r.Y + r.H/2})
	h.settle()
	locked(func() {
		if len(d.removed) != 1 || d.removed[0].GetId() != "q1" || !d.removed[0].GetRemoveFromClient() || !d.removed[0].GetBlocklist() || !d.removed[0].GetSearch() {
			t.Errorf("removed = %v, want q1 from the client, blocklisted and searched", d.removed)
		}
	})

	// The history, a grab marked failed.
	st.tab = 1
	h.app.dirty()
	h.settle()
	want("Grabbed", "Heat.1995.720p", "2 events")
	// The event's data shows once disclosed.
	if h.tt.HasText("indexer=Nyaa") {
		t.Errorf("the data showed before its disclosure")
	}
	h.click("Details")
	want("indexer=Nyaa")
	h.click("Mark Failed")
	want("Blocklist this release and search again?")
	h.click("Mark Failed")
	locked(func() {
		if !slices.Equal(d.failed, []string{"h1"}) {
			t.Errorf("failed = %q, want h1", d.failed)
		}
	})
	st.event = 2
	h.app.dirty()
	h.settle()
	want("1 event")

	// The blocklist, an entry removed.
	st.tab = 2
	h.app.dirty()
	h.settle()
	want("Dune.2021.CAM", "Manually marked failed")
	h.click("Remove")
	want("The blocklist is empty.")

	// The completed downloads no grab tracks, one the server cannot read.
	st.tab = 3
	h.app.dirty()
	h.settle()
	want("Completed Downloads Not Tracked", "Heat.1995.1080p", "qBittorrent · 8 GB", "Ronin.1998.720p",
		"The server cannot read /elsewhere/Ronin; set where it reads the client’s folders.")
	h.click("Scan")
	if st.folder != "/mnt/seedbox/Heat" {
		t.Errorf("folder = %q, want = the untracked download's", st.folder)
	}

	// A folder's files.
	st.path = "/mnt/incoming"
	h.app.dirty()
	h.settle()
	r, _ = h.tt.Find("Browse")
	h.tt.ClickAt(ui.Point{X: r.X - 60, Y: r.Y + r.H/2})
	h.settle()
	want("Unknown.mkv", "Unknown Movie")
}

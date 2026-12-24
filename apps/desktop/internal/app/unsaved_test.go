package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestUnsavedMoves turns each way of leaving a page back, and makes it
// again once the changes are discarded.
func TestUnsavedMoves(t *testing.T) {
	tests := []struct {
		name string
		// visit are the pages gone to before the form's, which is the last;
		// before moves back from it that far first.
		visit  []string
		before int
		move   func(r *ui.Router)
		// want is where the move goes once discarded.
		want string
	}{
		{"push", []string{"/a", "/b"}, 0, func(r *ui.Router) { r.Push("/c") }, "/c"},
		{"back", []string{"/a", "/b"}, 0, (*ui.Router).Back, "/a"},
		{"back two", []string{"/a", "/b", "/c"}, 0, func(r *ui.Router) { r.Go(-2) }, "/a"},
		{"forward to the last", []string{"/a", "/b", "/c"}, 1, (*ui.Router).Forward, "/c"},
		{"forward", []string{"/a", "/b", "/c", "/d"}, 2, (*ui.Router).Forward, "/c"},
		{"push after back", []string{"/a", "/b", "/c"}, 1, func(r *ui.Router) { r.Push("/e") }, "/e"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &App{router: ui.NewRouter(tt.visit[0])}
			a.followUnsaved()
			for _, p := range tt.visit[1:] {
				a.router.Push(p)
				a.followUnsaved()
			}
			for range tt.before {
				a.router.Back()
				a.followUnsaved()
			}
			form := a.router.Location()
			discarded := false
			a.guardUnsaved(true, func() { discarded = true })

			tt.move(a.router)
			a.followUnsaved()
			if got := a.router.Location(); got != form || !a.unsaved.asking {
				t.Fatalf("after the move, location = %q, asking = %v, want = %q, true", got, a.unsaved.asking, form)
			}
			// The page reports its changes again as it is built.
			a.guardUnsaved(true, func() { discarded = true })
			a.discardUnsaved()
			a.followUnsaved()
			if got := a.router.Location(); got != tt.want || !discarded {
				t.Errorf("discarded, location = %q, discarded = %v, want = %q, true", got, discarded, tt.want)
			}
		})
	}
}

// TestUnsavedLeaves lets a page be left without asking while unchanged,
// replaced, or once allowed.
func TestUnsavedLeaves(t *testing.T) {
	tests := []struct {
		name string
		// changed is the form's, and leave what leaves it.
		changed bool
		leave   func(a *App)
	}{
		{"unchanged", false, func(a *App) { a.router.Push("/b") }},
		{"replaced", true, func(a *App) { a.replace("/b") }},
		{"allowed", true, func(a *App) { a.leaveUnsaved(); a.router.Push("/b") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &App{router: ui.NewRouter("/a")}
			a.followUnsaved()
			a.guardUnsaved(tt.changed, func() {})
			tt.leave(a)
			a.followUnsaved()
			if got := a.router.Location(); got != "/b" || a.unsaved.asking {
				t.Errorf("location = %q, asking = %v, want = %q, false", got, a.unsaved.asking, "/b")
			}
		})
	}
}

// TestUnsavedSettings asks before leaving a settings section with changes:
// Cancel stays with them, Discard drops them and leaves, and a section
// saved leaves at once.
func TestUnsavedSettings(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	f := &h.app.settingsState.admin.server.general
	asking := func() bool { return h.tt.HasText("Discard Changes?") }

	h.app.router.Push("/settings/general")
	h.settle()
	saved := f.draft.name
	f.draft.name = "Den"
	h.app.dirty()
	h.settle()

	// Another section asks; Cancel stays.
	h.app.router.Push("/settings/transcoding")
	h.settle()
	if got := h.app.router.Path(); got != "/settings/general" || !asking() {
		t.Fatalf("path = %q, asking = %v, want = /settings/general, true", got, asking())
	}
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if got := h.app.router.Path(); got != "/settings/general" || asking() || f.draft.name != "Den" {
		t.Fatalf("cancelled: path = %q, asking = %v, name = %q, want = /settings/general, false, Den", got, asking(), f.draft.name)
	}

	// Back asks too; Discard leaves without the changes.
	h.app.router.Back()
	h.settle()
	if !asking() {
		t.Fatalf("Back did not ask; texts = %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if got := h.app.router.Path(); got == "/settings/general" || asking() || f.draft.name != saved {
		t.Fatalf("discarded: path = %q, asking = %v, name = %q, want another page, false, %q", got, asking(), f.draft.name, saved)
	}

	// Saved, the section is left at once.
	h.app.router.Push("/settings/general")
	h.settle()
	f.draft.name = "Den"
	h.app.dirty()
	h.settle()
	h.click("Save")
	h.app.router.Push("/settings/transcoding")
	h.settle()
	if got := h.app.router.Path(); got != "/settings/transcoding" || asking() {
		t.Errorf("saved: path = %q, asking = %v, want = /settings/transcoding, false", got, asking())
	}
}

// TestUnsavedDialog asks before a dialog with changes closes by Escape:
// unchanged, it closes at once.
func TestUnsavedDialog(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	ps := &h.app.settingsState.admin.proxies
	asking := func() bool { return h.tt.HasText("Discard Changes?") }

	h.app.router.Push("/settings/proxies")
	h.settle()
	h.click("Add Proxy")
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if ps.editing != nil || asking() {
		t.Fatalf("unchanged: editing = %v, asking = %v, want closed at once", ps.editing, asking())
	}

	h.click("Add Proxy")
	ps.draft.name = "Lab"
	h.app.dirty()
	h.settle()
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if ps.editing == nil || !asking() {
		t.Fatalf("changed: editing = %v, asking = %v, want open and asking", ps.editing, asking())
	}
	// Cancel stays.
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if ps.editing == nil || asking() || !h.tt.HasText("New Proxy") {
		t.Fatalf("cancelled: editing = %v, asking = %v, want open", ps.editing, asking())
	}
	// Discard closes.
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if ps.editing != nil || asking() {
		t.Errorf("discarded: editing = %v, asking = %v, want closed", ps.editing, asking())
	}
}

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

func TestTitleRules(t *testing.T) {
	h := newHarness(t, true, 1280, 1200)
	want := func(texts ...string) {
		t.Helper()
		for _, w := range texts {
			if !h.tt.HasText(w) {
				t.Errorf("no %q; texts = %q", w, h.tt.Texts())
			}
		}
	}
	rules := h.core.acq.rules
	titles := func() []*acquisitionv1.TitleRule {
		rules.mu.Lock()
		defer rules.mu.Unlock()
		return rules.titles
	}
	server := h.core.s.Server.ID
	h.app.router.Push("/settings/acquisition")
	h.settle()
	h.click("Title Rules")
	want("Rules, in Order", "国语中字", "Block · Subtitled", "Test")

	// A line that does not parse is shown in its dialog, not saved.
	h.click("Add Title Rule")
	want("New Title Rule")
	st := h.app.titleRulesOf(server, "")
	st.draft.line = "国语 =>"
	h.app.dirty()
	h.settle()
	h.click("Save")
	want("nothing to replace with")
	if n := len(titles()); n != 1 {
		t.Errorf("len(titles) = %d, want 1: an invalid line saved", n)
	}
	st.draft.line = "国语 => 中文"
	h.app.dirty()
	h.settle()
	h.save(shots, "settings-title-rules-dialog")
	h.click("Save")
	want("国语 => 中文", "Replace")
	if got := titles(); len(got) != 2 || got[1].HasItemId() {
		t.Errorf("titles = %v, want the rule added, of every title", got)
	}

	// The test of a title.
	st.title = "三体.国语.S01E03"
	h.app.dirty()
	h.settle()
	// Enter in the title runs it.
	if err := h.tt.Click("Release title"); err != nil {
		t.Fatal(err)
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	want("三体..S01E03", "Three Body", "2023", "tmdb: 108545")
	h.save(shots, "settings-title-rules")

	// Deleting the rule added.
	h.click("国语 => 中文")
	want("Edit Title Rule")
	h.click("Delete")
	want("Delete this entry?")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if n := len(titles()); n != 1 {
		t.Errorf("len(titles) = %d, want 1 once deleted", n)
	}
}

func TestLibraryRules(t *testing.T) {
	h := newHarness(t, true, 1280, 1200)
	want := func(texts ...string) {
		t.Helper()
		for _, w := range texts {
			if !h.tt.HasText(w) {
				t.Errorf("no %q; texts = %q", w, h.tt.Texts())
			}
		}
	}
	rules := h.core.acq.rules
	library := func() []*acquisitionv1.LibraryRule {
		rules.mu.Lock()
		defer rules.mu.Unlock()
		return rules.library
	}
	st := &h.app.settingsState.admin.acquisition
	h.app.router.Push(acquisitionPath("libraryRules", ""))
	h.settle()
	want("Movies", "Series", "Anime Movies", "Movies · ja · tmdb:16", "No rules.")

	// A rule from a preset, of movies, into the movies' library.
	h.app.editEntry(key("new", int32(libraryv1.ItemKind_ITEM_KIND_MOVIE)))
	st.libraryRule = libraryRuleDraft{name: "Chinese Movies", enabled: true, languages: "zh，yue", countries: "cn tw"}
	h.app.dirty()
	h.settle()
	want("New Library Rule")
	st.libraryRule.library = "movies"
	h.app.dirty()
	h.settle()
	h.save(shots, "settings-library-rules-sheet")
	h.click("Save")
	want("Chinese Movies", "Movies · zh,yue · CN,TW")
	if got := library(); len(got) != 2 || got[1].GetLibraryId() != "movies" {
		t.Errorf("library rules = %v, want Chinese Movies added", got)
	}
	h.save(shots, "settings-library-rules")

	// Moving it first, by the Move Up of its row.
	up, _ := h.tt.Find("Move Up")
	name, _ := h.tt.Find("Chinese Movies")
	detail, _ := h.tt.Find("Movies · zh,yue · CN,TW")
	h.tt.ClickAt(ui.Point{X: up.X + up.W/2, Y: (name.Y + detail.Y + detail.H) / 2})
	h.settle()
	if got := library(); got[0].GetName() != "Chinese Movies" {
		t.Errorf("first rule = %q, want Chinese Movies", got[0].GetName())
	}
}

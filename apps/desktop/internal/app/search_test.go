package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/mavioai/mavio/libs/client-rust/capi"
	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
)

// Search runs as the expanded sidebar's field confirms it, on the Search
// page, and lists the server's row titled From the Server, then the
// titles discovery finds, as the web UI's.
func TestSearch(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	h.settle()
	h.save(shots, "search-sidebar")
	h.tt.Key(ui.Cmd, ui.KeyK) // the sidebar's field
	h.tt.Type("orb")
	h.settle()
	if p := h.app.router.Path(); p != "/home" || h.tt.HasText("From the Server") {
		t.Fatalf("typing left the page or searched: path = %q, texts = %q", p, h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEnter)
	for range 20 {
		if h.tt.HasText("From Discover") {
			break
		}
		h.settle()
	}
	if l := h.app.router.Location(); l != "/search?q=orb" {
		t.Errorf("location = %q, want = %q", l, "/search?q=orb")
	}
	for _, w := range []string{"From the Server", "From Discover", "The Long Orbit"} {
		if !h.tt.HasText(w) {
			t.Errorf("no %q; texts = %q", w, h.tt.Texts())
		}
	}
	h.save(shots, "search")

	// Confirming the query again searches again, keeping the results
	// shown meanwhile.
	before := len(h.core.requestsOf((*capiv1.Request).HasSearchServer))
	h.tt.Key(0, ui.KeyEnter)
	if !h.tt.HasText("The Long Orbit") {
		t.Errorf("the results went as the search ran again; texts = %q", h.tt.Texts())
	}
	h.settle()
	after := len(h.core.requestsOf((*capiv1.Request).HasSearchServer))
	if after != before+1 {
		t.Errorf("searches = %d, want = %d", after, before+1)
	}

	// A query nothing matches says so, with no row.
	h.click("Clear")
	h.tt.Type("zzz")
	h.tt.Key(0, ui.KeyEnter)
	for range 10 {
		if h.tt.HasText("No results") {
			break
		}
		h.settle()
	}
	if !h.tt.HasText("No results") || h.tt.HasText("From the Server") {
		t.Errorf("no results: texts = %q", h.tt.Texts())
	}

	// Each search is an entry of the history: Back returns to the one
	// before, the field following it.
	h.app.router.Go(-1)
	h.settle()
	if got := h.app.searchState.query; got != "orb" || !h.tt.HasText("The Long Orbit") {
		t.Errorf("back: query = %q, texts = %q", got, h.tt.Texts())
	}
	// Leaving Search empties the field; Search, chosen again, returns
	// to its query.
	h.click("Home")
	if got := h.app.searchState.query; got != "" {
		t.Errorf("query on Home = %q, want = empty", got)
	}
	// Confirming no query stays where it is.
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if p := h.app.router.Path(); p != "/home" {
		t.Errorf("path = %q, want = /home", p)
	}
	h.app.openPlace("/search")
	h.settle()
	if l, q := h.app.router.Location(), h.app.searchState.query; l != "/search?q=orb" || q != "orb" {
		t.Errorf("location = %q, query = %q, want = /search?q=orb", l, q)
	}
}

// A server the core cannot search shows as unreachable, the results of
// discovery still shown.
func TestSearchFailed(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	h.core.searchErr = &capi.Error{Code: capiv1.Error_CODE_INVALID, Reason: "unreachable"}
	h.app.searchFor("orb")
	for range 20 {
		if h.tt.HasText("From Discover") {
			break
		}
		h.settle()
	}
	want := h.core.s.Server.Name + " is unreachable"
	for _, w := range []string{want, "From Discover"} {
		if !h.tt.HasText(w) {
			t.Errorf("no %q; texts = %q", w, h.tt.Texts())
		}
	}
}

// A search lists the people the server credits whose names match, after
// its items, titled People, each with the number of their items, opening
// their page; a server with only people shows them in place of No
// Results.
func TestSearchPeople(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	h.app.searchFor("mara")
	for range 20 {
		if h.tt.HasText("Mara Ellison") {
			break
		}
		h.settle()
	}
	for _, w := range []string{"People", "Mara Ellison", "3 items"} {
		if !h.tt.HasText(w) {
			t.Errorf("no %q; texts = %q", w, h.tt.Texts())
		}
	}
	if h.tt.HasText("No results") || h.tt.HasText("From the Server") {
		t.Errorf("people alone: texts = %q", h.tt.Texts())
	}
	h.save(shots, "search-people")
	if err := h.tt.Click("Mara Ellison"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got, want := h.app.router.Path(), "/person/"+h.core.s.Server.ID+"/mara"; got != want {
		t.Errorf("path = %q, want = %q", got, want)
	}
}

// With several servers each server's people are titled People on its
// name.
func TestSearchPeopleOnSeveralServers(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	h.core.others = map[string]string{"friend": "Friend"}
	h.app.servers = append(h.app.servers, capiv1.ServerRecord_builder{Id: "friend", Name: "Friend"}.Build())
	h.app.searchFor("mara")
	want := []string{"People on " + h.core.s.Server.Name, "People on Friend"}
	for range 20 {
		if h.tt.HasText(want[0]) && h.tt.HasText(want[1]) {
			break
		}
		h.settle()
	}
	for _, w := range want {
		if !h.tt.HasText(w) {
			t.Errorf("no %q; texts = %q", w, h.tt.Texts())
		}
	}
	if slices.Contains(h.tt.Texts(), "People") {
		t.Errorf("a row titled People alone: texts = %q", h.tt.Texts())
	}
}

// In the TV mode a server's people are a grid titled People, each opening
// their page.
func TestSearchPeopleTV(t *testing.T) {
	h := newHarness(t, true, 1920, 1080)
	h.app.setTV(true)
	h.settle()
	h.app.searchFor("inès")
	for range 20 {
		if h.tt.HasText("Inès Varga") {
			break
		}
		h.settle()
	}
	for _, w := range []string{"People", "Inès Varga", "3 items"} {
		if !h.tt.HasText(w) {
			t.Errorf("no %q; texts = %q", w, h.tt.Texts())
		}
	}
	if h.tt.HasText("No results") {
		t.Errorf("texts = %q", h.tt.Texts())
	}
	h.save(shots, "tv-search-people")
	if err := h.tt.Click("Inès Varga"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got, want := h.app.router.Path(), "/person/"+h.core.s.Server.ID+"/ines"; got != want {
		t.Errorf("path = %q, want = %q", got, want)
	}
}

// The TV mode's search shows a server's results in rows by kind: movies
// and JAV titles, series, episodes, then every other kind, each in its
// order.
func TestByKind(t *testing.T) {
	card := func(title string, kind capiv1.CardKind) *capiv1.Card {
		return capiv1.Card_builder{Title: title, Kind: kind}.Build()
	}
	rows := byKind([]*capiv1.Card{
		card("Album", capiv1.CardKind_CARD_KIND_ALBUM),
		card("Movie", capiv1.CardKind_CARD_KIND_MOVIE),
		card("Episode", capiv1.CardKind_CARD_KIND_EPISODE),
		card("JAV", capiv1.CardKind_CARD_KIND_JAV),
		card("Series", capiv1.CardKind_CARD_KIND_SERIES),
		card("Season", capiv1.CardKind_CARD_KIND_SEASON),
		card("Collection", capiv1.CardKind_CARD_KIND_COLLECTION),
		card("Unknown", capiv1.CardKind_CARD_KIND_UNSPECIFIED),
	})
	want := [searchKinds][]string{
		searchMovies:   {"Movie", "JAV"},
		searchSeries:   {"Series"},
		searchEpisodes: {"Episode"},
		searchMore:     {"Album", "Season", "Collection", "Unknown"},
	}
	for k, cards := range rows {
		var got []string
		for _, c := range cards {
			got = append(got, c.GetTitle())
		}
		if !slices.Equal(got, want[k]) {
			t.Errorf("row %d: got = %q, want = %q", k, got, want[k])
		}
	}
}

// The TV mode's search shows the titles discovery finds that have a
// poster and are known: by 5 votes or a popularity of 3.
func TestDiscoverable(t *testing.T) {
	for _, tc := range []struct {
		name       string
		poster     string
		votes      int32
		popularity float64
		want       bool
	}{
		{"known by votes", "p.jpg", 5, 0, true},
		{"known by popularity", "p.jpg", 0, 3, true},
		{"unknown", "p.jpg", 4, 2.9, false},
		{"no poster", "", 1000, 100, false},
	} {
		title := acquisitionv1.DiscoveredTitle_builder{PosterUrl: &tc.poster, VoteCount: &tc.votes, Popularity: &tc.popularity}.Build()
		if got := discoverable(title); got != tc.want {
			t.Errorf("%s: got = %v, want = %v", tc.name, got, tc.want)
		}
	}
}

// Focus starts on the keyboard's middle letter.
func TestTVMiddleKey(t *testing.T) {
	if got := tvKeys[tvMiddleKey()]; got != "o" {
		t.Errorf("got = %q, want = o", got)
	}
}

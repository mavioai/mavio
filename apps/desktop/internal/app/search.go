package app

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// searchDelay is how long typing pauses before the search runs.
const searchDelay = 300 * time.Millisecond

// searchState is the search's state.
type searchState struct {
	// query is the fields' text; the query searched is the Search page's
	// address's q, as the web UI's, so that each search is an entry of
	// the history.
	query string
	// seen is the address's query when the text last followed it.
	seen    string
	typed   string // the TV mode's text and pinyin when they last changed
	changed time.Time
	// composing is what an input method composes into the TV mode's
	// query, not yet typed: no search runs while it does.
	composing string
	// pinyin is what the TV mode's keyboard typed in its Chinese mode, not
	// yet converted, pending after the query: no search runs while any
	// is. pinyinTyped is it when it last changed, at pinyinChanged, and
	// pinyinAsked what a server was last asked to convert, converted its
	// answer; toCandidates moves focus to the first candidate once they
	// show, after one was picked with pinyin left.
	pinyin, pinyinTyped, pinyinAsked string
	pinyinChanged                    time.Time
	converted                        task[pinyinAnswer]
	toCandidates                     bool
	// refocus is the key focus returns to, 0 for none, the frame after
	// the one refocusWait tells; candidatesShown names the candidates the
	// row shows, which start at its start.
	refocus         uint64
	refocusWait     bool
	candidatesShown string
	// caret is where the TV mode's caret was, for an input method's
	// candidates to show by.
	caret ui.Rect
	// onKeys tells that focus is on the TV mode's keyboard, visited that
	// it has been; middleKey is its middle letter and lastKey the key
	// focus was last on, tracked by name across rebuilds.
	onKeys, visited    bool
	middleKey, lastKey uint64
	lastKeyName        string
	// shown is the query whose results the TV mode shows.
	shown string
	// servers are what each server found, searched one by one so that
	// each one's row shows as it answers.
	servers map[string]*task[searched]
	// titles are the titles discovery finds.
	titles task[[]*acquisitionv1.DiscoveredTitle]
}

// searched is what a server found for a query.
type searched struct {
	query   string
	results *capiv1.ServerResults
}

// searchPath returns the Search page's address searching for query.
func searchPath(query string) string {
	if query == "" {
		return "/search"
	}
	return "/search?" + url.Values{"q": {query}}.Encode()
}

// searchedQuery returns the query the page shown searches for: its
// address's on Search, else none.
func (a *App) searchedQuery() string {
	if a.router.Path() != "/search" {
		return ""
	}
	loc := a.router.Location()
	_, raw, _ := strings.Cut(loc, "?")
	v, _ := url.ParseQuery(raw)
	return strings.TrimSpace(v.Get("q"))
}

// followSearch sets the fields' text to the query searched as it changes
// other than by typing, as going back, and to nothing leaving Search.
func (a *App) followSearch() {
	s := &a.searchState
	if q := a.searchedQuery(); q != s.seen {
		s.seen, s.query, s.pinyin = q, q, ""
	}
}

// search builds the search: a field, confirmed with Return, and what each
// server found (docs/clients.md §5.4); in the TV mode it runs as the
// keyboard types, the address following the query after a pause.
func (a *App) search() {
	c := ui.Current()
	s := &a.searchState
	tv := style.TV()
	a.followSearch()
	query := s.seen
	if tv {
		now := c.Now()
		if t := s.query + "\x00" + s.pinyin; t != s.typed {
			s.typed, s.changed = t, now
		}
		// The search waits for an input method's composition to end, and
		// for the pending pinyin to be converted.
		if typed := strings.TrimSpace(s.query); typed != query && s.composing == "" && s.pinyin == "" {
			if wait := searchDelay - now.Sub(s.changed); wait > 0 {
				afterDirty(c, wait)
			} else {
				// The address takes the query's place, so that results
				// are its own while Back leaves the page rather than
				// going back through each query.
				s.seen, query = typed, typed
				a.replace(searchPath(typed))
			}
		}
	}
	if query != "" {
		a.searchServers(query)
	}
	if tv {
		a.tvSearch(query)
		return
	}
	// The sidebar has the field.
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		a.pageHeader(style.T("nav.search"), nil)
		if query == "" {
			return
		}
		ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Grow(1)).Children(func() {
			ui.Column().Style(mygostyle.Padding(0, 0, 40), mygostyle.Gap(24)).Children(func() {
				a.searchResults(query, false)
			})
		})
	})
}

// confirmSearch searches for the query typed, as the web UI's: on the
// Search page, in a new entry of the history; results are kept, coming
// back to them, and confirming the query searched again searches again.
// Confirming no query does nothing.
func (a *App) confirmSearch() {
	q := strings.TrimSpace(a.searchState.query)
	switch {
	case q != "" && q == a.searchedQuery():
		a.searchAgain()
	case q != "":
		a.searchFor(q)
	}
}

// searchFor opens the Search page searching for query.
func (a *App) searchFor(query string) {
	s := &a.searchState
	s.seen, s.query = query, query
	a.router.Push(searchPath(query))
}

// searchAgain searches every server and discovery again for the query
// searched, keeping what they found meanwhile.
func (a *App) searchAgain() {
	s := &a.searchState
	for _, t := range s.servers {
		t.key = ""
	}
	s.titles.key = ""
}

// searchServers searches each server for query, those not searched for
// it yet.
func (a *App) searchServers(query string) {
	s := &a.searchState
	if s.servers == nil {
		s.servers = map[string]*task[searched]{}
	}
	for _, sv := range a.servers {
		id := sv.GetId()
		t := s.servers[id]
		if t == nil {
			t = &task[searched]{}
			s.servers[id] = t
		}
		load(a, t, key("search", id, query, a.generation), func(ctx context.Context) (searched, error) {
			m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{SearchServer: capiv1.SearchServer_builder{ServerId: id, Query: query}.Build()}.Build())
			if err != nil {
				return searched{}, err
			}
			servers := m.GetSearchResults().GetServers()
			if len(servers) == 0 {
				return searched{}, fmt.Errorf("search %s: no results", id)
			}
			return searched{query, servers[0]}, nil
		})
	}
}

// tvKeys are the keys of the TV mode's search, as the web UI's.
var tvKeys = strings.Split(tvLetters+tvDigits, "")

// tvColumns is how many keys a row of the TV mode search's keyboard has.
const tvColumns = 6

// tvMiddleKey returns the key focus starts on in the TV mode search's
// keyboard: in the middle column of the middle row of its letters, O.
func tvMiddleKey() int {
	rows := (len(tvLetters) + tvColumns - 1) / tvColumns
	return rows/2*tvColumns + (tvColumns-1)/2
}

// tvSearch builds the TV mode's search (docs/tv.md §6.4): on the left,
// staying in place, the query, Space, Delete, Clear and the mode, the
// candidates of the pending pinyin in the Chinese mode, and the keys of
// the letters and digits, with focus on its middle letter as the page
// opens; on the right, Home's rows while there is no query, else what
// each server found by kind and the titles discovery finds, in rows.
func (a *App) tvSearch(query string) {
	c := ui.Current()
	s := &a.searchState
	w, _ := windowSize(c)
	layout := style.Layout()
	left := min(max(w*0.3, 300), 480)
	if s.shown != query {
		// New results start at the top, each row at its start.
		s.shown = query
		a.pageScroll(a.pagePath).ScrollTo(0, 0, ui.Animation{})
		for k, sc := range a.scrolls {
			if strings.HasPrefix(k, "search/") {
				sc.ScrollTo(0, 0, ui.Animation{})
			}
		}
	}
	chinese := a.prefs.TVKeyboard == tvKeyboardChinese
	candidates := a.pinyinCandidates()
	onKeys := false
	var shown []uint64 // the candidates' elements
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(48, 0, 0, layout.Margin), mygostyle.Gap(layout.Gutter), mygostyle.Align(mygostyle.Start)).Children(func() {
		a.inRegion("search", func() {
			// Focus entering the keyboard from elsewhere the first time
			// lands on its middle letter, as the page opens with it.
			a.inChoice(func() {
				ui.Column().Style(mygostyle.Width(left), mygostyle.NoShrink(true), mygostyle.Gap(16)).Label(style.T("nav.search")).Children(func() {
					a.tvQuery()
					focus := func(b ui.Element, middle bool) bool {
						a.tvSearchTyping(b)
						a.tvFocus(b, middle && !s.visited)
						if b.Focused() {
							onKeys = true
						}
						return b.Focused()
					}
					// The keys, which focus returns to from the candidates
					// and the results.
					key := func(b ui.Element, name string, middle bool) {
						if focus(b, middle) {
							s.lastKey = b.ID()
							s.lastKeyName = name
						} else if s.lastKeyName == name {
							if s.refocus != 0 && s.refocus == s.lastKey {
								s.refocus = b.ID()
							}
							s.lastKey = b.ID()
						}
					}
					if len(candidates) > 0 {
						candIdx := 0
						shown = a.tvCandidates(candidates, func(b ui.Element) {
							ci := candIdx
							candIdx++
							focus(b, false)
							if ci < len(candidates) {
								cand := candidates[ci]
								a.tvSearchTypingPress(b, func() {
									a.chooseCandidate(cand)
									a.dirty()
								})
							}
						})
					}
					// Keyed, so that the keys stay the elements they are as
					// the candidates come and go.
					ui.Row().Key("controls").Style(mygostyle.Gap(8)).Children(func() {
						mode := style.T("search.letterMode")
						if chinese {
							mode = style.T("search.chineseMode")
						}
						for _, k := range []struct {
							key, label string
							f          func()
						}{
							{"space", style.T("search.space"), func() { s.spaceKey(candidates) }},
							{"delete", style.T("search.backspace"), s.eraseKey},
							{"clear", style.T("search.clear"), s.clearKey},
							{"mode", mode, func() { a.setTVKeyboard(!chinese) }},
						} {
							b := tvKey(k.key, k.label, false, false).Style(mygostyle.Grow(1), mygostyle.Basis(0))
							key(b, k.key, false)
							press := func() {
								if idx := a.focus.focused(); idx >= 0 {
									a.focus.at = idx
								}
								k.f()
								a.dirty()
							}
							b.OnClick(press)
							a.tvSearchTypingPress(b, press)
						}
					})
					size := (left - (tvColumns-1)*8) / tvColumns
					middle := tvMiddleKey()
					ui.Column().Key("keys").Style(mygostyle.Gap(8)).Children(func() {
						for r := 0; r < len(tvKeys); r += tvColumns {
							ui.Row().Key(r).Style(mygostyle.Gap(8)).Children(func() {
								for i, k := range tvKeys[r : r+tvColumns] {
									b := tvKey(k, strings.ToUpper(k), false, false).Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.Height(size))
									if r+i == middle {
										a.initialFocus(func() { key(b, k, true) })
										s.middleKey = b.ID()
									} else {
										key(b, k, false)
									}
									press := func() {
										if idx := a.focus.focused(); idx >= 0 {
											a.focus.at = idx
										}
										s.typeKey(k, chinese)
										a.dirty()
									}
									b.OnClick(press)
									a.tvSearchTypingPress(b, press)
								}
							})
						}
					})
				})
			})
		})
		// The results start right of the keyboard, past the gutter; their
		// rows keep room for a focused card to grow.
		width := a.contentWidth
		a.contentWidth = w - layout.Margin - left - layout.Gutter
		ui.Themed(style.Pane(c.Theme().Dark)).Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinWidth(0), mygostyle.Height(mygostyle.Fill), mygostyle.Background(mygostyle.Transparent)).Children(func() {
			ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
				ui.Column().Style(mygostyle.Padding(0, 0, 40), mygostyle.Gap(32)).Children(func() {
					if query == "" {
						a.loadHome()
						for _, r := range a.homeState.rows {
							a.row(r)
						}
						return
					}
					a.searchResults(query, true)
				})
			})
		})
		a.contentWidth = width
	})
	s.onKeys = onKeys
	a.tvSearchRefocus(shown)
	if onKeys {
		s.visited = true
	} else {
		// A composition ends with focus leaving the keyboard.
		s.composing = ""
		// A computer's keyboard types as well while focus is in the
		// results; on the keyboard, its keys take what it types
		// (tvSearchTyping).
		for _, k := range tvKeys {
			ui.Shortcut(0, tvKeyOf(k), func() {
				s.commitPinyin()
				s.query += k
				a.dirty()
			})
		}
	}
}

// tvSearchBack is Back in the TV mode's search while focus is in its
// results: focus returns to the keyboard, on the key it was last on, and
// it reports true; on the keyboard it reports false, for Back to leave
// the page, keeping the query (docs/tv.md §6.4).
func (a *App) tvSearchBack() bool {
	s := &a.searchState
	f := &a.focus
	if s.onKeys {
		return false
	}
	for _, id := range []uint64{s.lastKey, s.middleKey} {
		if i := slices.IndexFunc(f.items, func(it focusItem) bool { return it.id == id && id != 0 }); i >= 0 {
			a.focusTo(i)
			return true
		}
	}
	return false
}

// tvSearchTyping has key b of the TV mode search's keyboard take what a
// computer's keyboard types while it has focus: its text, as the system's
// input methods commit it, their composition showing in the query until
// then (s.composing), where no search runs; Space types a space rather
// than pressing the key. Backspace stays Back, as MyGo's spatial focus has
// it for what is no text field: only the Delete key deletes.
type tvSearchTextClient struct {
	a *App
}

func (tc tvSearchTextClient) InsertText(text string, _ bool, _, _ int) {
	s := &tc.a.searchState
	s.composing = ""
	s.commitPinyin()
	s.query += typedText(text)
	tc.a.dirty()
}

func (tc tvSearchTextClient) Compose(text string, _ int, _ bool, _, _ int) {
	s := &tc.a.searchState
	if text != "" {
		s.commitPinyin()
	}
	s.composing = text
	tc.a.dirty()
}

func (tc tvSearchTextClient) EndComposition() {}

func (tc tvSearchTextClient) TextInputState() ui.TextInputState {
	s := &tc.a.searchState
	caret := s.caret
	if caret.W <= 0 {
		caret = ui.Rect{W: 1, H: 1}
	}
	return ui.TextInputState{Caret: caret}
}

func (a *App) tvSearchTyping(b ui.Element) {
	a.tvSearchTypingPress(b, nil)
}

func (a *App) tvSearchTypingPress(b ui.Element, onEnter func()) {
	b.TextClient(tvSearchTextClient{a: a}).OnKey(func(ev ui.KeyEvent) bool {
		if onEnter != nil && ev.Mods == 0 && ev.Key == ui.KeyEnter {
			onEnter()
			return true
		}
		// Their text follows, via InsertText, rather than the key
		// pressing the button or typing as a shortcut (tvSearch).
		return ev.Mods&^ui.Shift == 0 && (ev.Key == ui.KeySpace || ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ || ev.Key >= ui.Key0 && ev.Key <= ui.Key9)
	})
}

// typedText returns text typed without its control characters, as a
// newline.
func typedText(t string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, t)
}

// tvKeyOf returns the keyboard's key of the letter or digit k.
func tvKeyOf(k string) ui.Key {
	if k[0] >= 'a' {
		return ui.KeyA + ui.Key(k[0]-'a')
	}
	return ui.Key0 + ui.Key(k[0]-'0')
}

// tvQuery builds the TV mode search's query, with the pending pinyin and
// what an input method composes underlined after it and a caret blinking where the keys type,
// wherever focus is.
func (a *App) tvQuery() {
	c := ui.Current()
	s := &a.searchState
	colors := style.Colors()
	now := c.Now()
	blink := now.Sub(a.searchState.changed) % time.Second
	afterDirty(c, time.Second/2-blink%(time.Second/2))
	ui.Row().Style(mygostyle.MinHeight(64), mygostyle.Padding(0, 20), mygostyle.Gap(12), mygostyle.Radius(design.RadiusLg), mygostyle.Align(mygostyle.Center), mygostyle.Background(style.Color(colors.SurfaceRaised))).Children(func() {
		ui.Icon(style.Icon("search", false)).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.NoShrink(true), mygostyle.TextColor(style.Color(colors.TextSecondary)))
		ui.Row().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Align(mygostyle.Center)).Children(func() {
			if s.query != "" {
				style.Text(ui.Text(s.query), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Shrink(1), mygostyle.MinWidth(0))
			}
			if s.pinyin != "" {
				style.Text(ui.Text(s.pinyin), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Underline(true), mygostyle.SingleLine(true), mygostyle.Shrink(1), mygostyle.MinWidth(0))
			}
			if s.composing != "" {
				style.Text(ui.Text(s.composing), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Underline(true), mygostyle.SingleLine(true), mygostyle.Shrink(1), mygostyle.MinWidth(0))
			}
			caretAttrs := []mygostyle.Attr{mygostyle.Width(2), mygostyle.Height(style.Type().Title3.Size * 1.1), mygostyle.Margin(0, 1), mygostyle.Radius(1), mygostyle.NoShrink(true), mygostyle.Background(style.Color(colors.Accent))}
			if blink >= time.Second/2 {
				caretAttrs = append(caretAttrs, mygostyle.Opacity(0))
			}
			caret := ui.Box().Style(caretAttrs...)
			s.caret = caret.Bounds()
			if s.query == "" && s.pinyin == "" && s.composing == "" {
				style.Text(ui.Text(style.T("search.placeholder")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.SingleLine(true), mygostyle.Shrink(1), mygostyle.MinWidth(0))
			}
		})
	})
}

// searchKind is a row of a server's results on the television, by the
// kind of what it holds (docs/tv.md §6.4).
type searchKind int

// The rows of a server's results, in their order.
const (
	searchMovies searchKind = iota
	searchSeries
	searchEpisodes
	searchMore
	searchKinds
)

// kindOfCard returns the row of a server's results a card belongs in:
// movies and JAV titles in Movies, series in Series, episodes in Episodes,
// and every other kind in More.
func kindOfCard(card *capiv1.Card) searchKind {
	switch card.GetKind() {
	case capiv1.CardKind_CARD_KIND_MOVIE, capiv1.CardKind_CARD_KIND_JAV:
		return searchMovies
	case capiv1.CardKind_CARD_KIND_SERIES:
		return searchSeries
	case capiv1.CardKind_CARD_KIND_EPISODE:
		return searchEpisodes
	}
	return searchMore
}

// byKind returns cards by the row of a server's results each belongs in,
// in their order.
func byKind(cards []*capiv1.Card) [searchKinds][]*capiv1.Card {
	var rows [searchKinds][]*capiv1.Card
	for _, card := range cards {
		k := kindOfCard(card)
		rows[k] = append(rows[k], card)
	}
	return rows
}

// key returns the row's string, and id its name among a server's rows.
func (k searchKind) key() (key, id string) {
	switch k {
	case searchMovies:
		return "search.movies", "movies"
	case searchSeries:
		return "search.series", "series"
	case searchEpisodes:
		return "search.episodes", "episodes"
	}
	return "search.more", "more"
}

// discoverable reports whether the TV mode's search shows a title
// discovery found: one with a poster that enough people know of, by its
// votes or its popularity (docs/tv.md §6.4).
func discoverable(t *acquisitionv1.DiscoveredTitle) bool {
	return t.GetPosterUrl() != "" && (t.GetVoteCount() >= 5 || t.GetPopularity() >= 3)
}

// searchResults builds what the search found for query, as the web
// UI's: a row of each server that answered with results, in their order,
// titled by its name when there are several, then a row of the people it
// credits whose names match, a line for one that cannot be reached and
// nothing for one that found nothing, while it searches or after;
// then the titles the first server that discovers finds, to request
// (§6.3.28). The TV mode has a row of each kind of a server's results
// in place of its row (docs/tv.md §6.4), and only the titles discovery
// finds that are well enough known.
func (a *App) searchResults(query string, tv bool) {
	s := &a.searchState
	colors := style.Colors()
	layout := style.Layout()
	several := len(a.servers) > 1
	server, catalogs, pending := a.discovery()
	found := &s.titles
	var titles []*acquisitionv1.DiscoveredTitle
	// What each server found so far, in their order, and whether any
	// still searches.
	var answered []*capiv1.ServerResults
	searching := false
	var started time.Time
	for _, sv := range a.servers {
		t := s.servers[sv.GetId()]
		if t == nil || t.key != key("search", sv.GetId(), query, a.generation) {
			searching = true
			continue
		}
		if started.IsZero() || t.started.Before(started) {
			started = t.started
		}
		// Searching again keeps what it found meanwhile.
		searching = searching || t.loading
		switch {
		case !t.loaded:
			searching = true
		case t.err != nil:
			answered = append(answered, capiv1.ServerResults_builder{ServerId: sv.GetId(), ServerName: sv.GetName(), Error: t.err.Error()}.Build())
		case t.value.query != query:
			searching = true
		default:
			answered = append(answered, t.value.results)
		}
	}
	// They are asked for once the query has settled, as the search.
	if server != "" && len(catalogs) > 0 && !started.IsZero() {
		language := discoverLanguage()
		k := key("titles", server, query, language, a.generation)
		load(a, found, k, func(ctx context.Context) ([]*acquisitionv1.DiscoveredTitle, error) {
			res, err := a.discoverService(server).SearchTitles(ctx, acquisitionv1.SearchTitlesRequest_builder{Query: &query, Language: &language}.Build())
			return res.GetTitles(), err
		})
		if found.loaded && !found.loading {
			titles = found.value
			if tv {
				titles = slices.DeleteFunc(slices.Clone(titles), func(t *acquisitionv1.DiscoveredTitle) bool { return !discoverable(t) })
			}
		}
	} else {
		server = ""
	}
	section := func(id, title string, cards func()) {
		a.shelf("search/"+id, title, nil, cards)
	}
	title := func(name string) string {
		if several {
			return name
		}
		return style.T("search.server")
	}
	// The TV mode's row of a kind of a server's results: posters, but
	// for episodes' wide cards.
	kinds := func(r *capiv1.ServerResults) {
		for k, cards := range byKind(r.GetCards()) {
			if len(cards) == 0 {
				continue
			}
			key, id := searchKind(k).key()
			name := style.T(key)
			if several {
				name = style.T("search.kindOn", "kind", name, "server", r.GetServerName())
			}
			section(r.GetServerId()+"/"+id, name, func() {
				for _, card := range cards {
					if searchKind(k) == searchEpisodes {
						a.thumbCard(card, layout.Thumbnail*0.85)
					} else {
						a.posterCard(card, layout.Poster)
					}
				}
			})
		}
	}
	shown := len(titles) > 0
	for _, r := range answered {
		shown = shown || r.GetError() != "" || len(r.GetCards()) > 0 || len(r.GetPeople()) > 0
	}
	// One indicator while nothing is drawn yet, and No Results once all
	// answered with nothing.
	if !shown {
		if searching || pending || server != "" && (!found.loaded || found.loading) {
			loading(started)
		} else {
			statusView("search", style.T("search.noResults"), "", nil)
		}
		return
	}
	// A server's row shows once it answers with results, never while
	// it searches.
	for _, r := range answered {
		switch {
		case r.GetError() != "":
			ui.Row().Key(r.GetServerId()).Style(mygostyle.Padding(12, layout.Margin), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Icon(style.Icon("offline", false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(style.Color(colors.TextTertiary)))
				style.Text(ui.Text(style.T("home.serverUnreachable", "server", r.GetServerName())), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)))
			})
		default:
			switch {
			case tv:
				kinds(r)
			case len(r.GetCards()) > 0:
				section(r.GetServerId(), title(r.GetServerName()), func() {
					for _, card := range r.GetCards() {
						a.posterCard(card, layout.Poster)
					}
				})
			}
			if len(r.GetPeople()) > 0 {
				people := style.T("search.people")
				if several {
					people = style.T("search.peopleOn", "server", r.GetServerName())
				}
				section(r.GetServerId()+"/people", people, func() {
					a.searchPeople(r)
				})
			}
		}
	}
	if server != "" && len(titles) > 0 {
		section("discover", style.T("search.discover"), func() {
			for _, title := range titles {
				a.discoveredCard(server, title, layout.Poster, "")
			}
		})
	}
}

// searchPeople builds the people a server's search found by name, as the
// cast's tiles, each with the number of the server's items crediting
// them.
func (a *App) searchPeople(r *capiv1.ServerResults) {
	for _, p := range r.GetPeople() {
		e := creditEntry{personID: p.GetPersonId(), name: p.GetName(), photo: p.GetPhoto().GetUrl()}
		a.personTile(r.GetServerId(), e, style.T("library.itemCount", "count", int(p.GetItemCount())), 120).Key(p.GetPersonId())
	}
}

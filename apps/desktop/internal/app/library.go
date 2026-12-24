package app

import (
	"context"
	"net/url"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// pageSize is how many items a grid loads at a time.
const pageSize = 100

// grid is the state of a grid of cards loaded page by page.
type grid struct {
	key     string
	cards   []*capiv1.Card
	total   int // -1 when unknown
	more    bool
	loading bool
	err     error
	started time.Time // when it started loading for key
}

// libraryState is a library page's state.
type libraryState struct {
	tab         int
	sort        capiv1.Sort
	filter      int // 0 all, 1 unplayed, 2 played, 3 favorites
	recommended task[[]*capiv1.Row]
}

// library builds a library: its Recommended tab and the grid of all its
// items.
func (a *App) library(r *ui.Route) {
	server, id := r.Param("server"), r.Param("id")
	name, kind := "", capiv1.LibraryType_LIBRARY_TYPE_UNSPECIFIED
	for _, l := range a.serverLibraries(server).value.GetLibraries() {
		if l.GetId() == id {
			name, kind = libraryName(l), l.GetKind()
		}
	}
	// The collections and playlists users curate have no hubs: they show
	// their items alone.
	hubless := curated(kind)
	r.Title(name)
	st := a.libraryStates[key(server, id)]
	if st == nil {
		st = &libraryState{}
		a.libraryStates[key(server, id)] = st
	}
	tabs := func() {
		if hubless {
			return
		}
		if style.TV() {
			a.tvPill([]string{style.T("library.recommended"), style.T("library.all")}, &st.tab)
			return
		}
		segmented(&st.tab, style.T("library.recommended"), style.T("library.all")).Style(mygostyle.Width(240))
	}
	if st.tab == 0 && !hubless {
		t := load(a, &st.recommended, key("recommended", server, id, a.generation), func(ctx context.Context) ([]*capiv1.Row, error) {
			m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{GetRecommended: capiv1.GetRecommended_builder{ServerId: server, LibraryId: id}.Build()}.Build())
			return m.GetRows().GetRows(), err
		})
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
			a.pageHeader(name, tabs)
			if taskStatus(t, func() { st.recommended.key = "" }, nil) {
				return
			}
			if len(t.value) == 0 {
				statusView("", style.T("state.empty"), "", nil)
				return
			}
			ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Grow(1)).Children(func() {
				ui.Column().Style(mygostyle.Gap(32), mygostyle.Padding(0, 0, 40)).Children(func() {
					for _, row := range t.value {
						a.row(row)
					}
				})
			})
		})
		return
	}
	// An item's details open the items of one of its genres, keywords or
	// studios, which a pill tells and removes.
	var value, valueLabel string
	for _, v := range []struct{ query, label string }{{"genre", "library.genreValue"}, {"tag", "library.tagValue"}, {"studio", "library.studioValue"}} {
		if q := r.Query(v.query); q != "" && value == "" {
			value, valueLabel = v.query+"\x00"+q, style.T(v.label, "value", q)
		}
	}
	filters := []string{"library.filterAll", "library.filterUnplayed", "library.filterPlayed", "library.filterFavorites"}
	sorts := []struct {
		sort capiv1.Sort
		key  string
	}{
		{capiv1.Sort_SORT_UNSPECIFIED, "library.sortName"},
		{capiv1.Sort_SORT_DATE_ADDED, "library.sortDateAdded"},
		{capiv1.Sort_SORT_RELEASED, "library.sortReleased"},
		{capiv1.Sort_SORT_RATING, "library.sortRating"},
		{capiv1.Sort_SORT_LAST_PLAYED, "library.sortLastPlayed"},
		{capiv1.Sort_SORT_RANDOM, "library.sortRandom"},
	}
	sortName := ""
	for _, s := range sorts {
		if s.sort == st.sort {
			sortName = style.T(s.key)
		}
	}
	controls := func() {
		tabs()
		if valueLabel != "" {
			a.valuePill(valueLabel).OnClick(func() {
				a.router.Replace(libraryPath(server, id, "", ""))
				a.dirty()
			})
		}
		// On the television, the filters are a pill alike, which focus
		// applies (docs/tv.md §6.3).
		if style.TV() {
			labels := make([]string, len(filters))
			for i, f := range filters {
				labels[i] = style.T(f)
			}
			a.tvPill(labels, &st.filter)
		}
		ui.Spacer()
		if style.TV() {
			labels := make([]string, len(sorts))
			current := 0
			for i, s := range sorts {
				labels[i] = style.T(s.key)
				if s.sort == st.sort {
					current = i
				}
			}
			if i := a.tvChoiceMenu("sort", "sort", style.T("library.sortBy", "sort", sortName), labels, current); i >= 0 {
				st.sort = sorts[i].sort
			}
			return
		}
		ui.MenuButton(style.T("library.sortBy", "sort", sortName), func(m *ui.Menu) {
			for _, s := range sorts {
				m.Item(style.T(s.key)).Checked(s.sort == st.sort).OnClick(func() {
					st.sort = s.sort
					a.dirty()
				})
			}
		})
		ui.MenuButton(style.T(filters[st.filter]), func(m *ui.Menu) {
			for i, f := range filters {
				m.Item(style.T(f)).Checked(i == st.filter).OnClick(func() {
					st.filter = i
					a.dirty()
				})
			}
		})
	}
	filter := capiv1.Filter_builder{}
	switch st.filter {
	case 1:
		filter.Played = new(false)
	case 2:
		filter.Played = new(true)
	case 3:
		filter.Favorite = true
	}
	switch kind, v, _ := cutValue(value); kind {
	case "genre":
		filter.Genre = v
	case "tag":
		filter.Tag = v
	case "studio":
		filter.Studio = v
	}
	f := filter.Build()
	a.cardGrid(key("library", server, id, st.sort, st.filter, value), name, controls, func(ctx context.Context, offset, limit uint32) (*capiv1.Page, error) {
		m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{ListLibraryItems: capiv1.ListLibraryItems_builder{
			ServerId: server, LibraryId: id, Sort: st.sort, Filter: f, Offset: offset, Limit: limit,
		}.Build()}.Build())
		return m.GetPage(), err
	})
}

// libraryPath returns the path of a library's grid, of the items with a
// genre, tag or studio when kind names one.
func libraryPath(server, id, kind, value string) string {
	p := "/library/" + server + "/" + id
	if kind != "" {
		p += "?" + url.Values{kind: {value}}.Encode()
	}
	return p
}

// cutValue splits a library's value filter into its kind and value.
func cutValue(v string) (kind, value string, ok bool) {
	for i := range len(v) {
		if v[i] == 0 {
			return v[:i], v[i+1:], true
		}
	}
	return "", "", false
}

// valuePill builds the accent pill telling a library's value filter,
// which removes it.
func (a *App) valuePill(label string) ui.Element {
	colors := style.Colors()
	tv := style.TV()
	attrs := []mygostyle.Attr{
		mygostyle.Gap(6), mygostyle.Radius(design.RadiusFull), mygostyle.Align(mygostyle.Center),
		mygostyle.Background(style.Color(colors.Accent)),
		mygostyle.Hover(mygostyle.Opacity(0.9)),
	}
	if tv {
		attrs = append(attrs, mygostyle.Height(48), mygostyle.Padding(0, 20))
	} else {
		attrs = append(attrs, mygostyle.Height(32), mygostyle.Padding(0, 10, 0, 14))
	}
	b := ui.ButtonBase().Style(attrs...).Label(label + ", " + style.T("library.clearValue"))
	b.Children(func() {
		ts := style.Type().Callout
		if tv {
			ts = style.Type().Headline
		}
		style.Text(ui.Text(label), ts).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.OnAccent)), mygostyle.SingleLine(true))
		ui.Icon(style.Icon("close", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(colors.OnAccent)))
	})
	return b
}

// pageHeader builds the top of a page with a title and controls beside it.
func (a *App) pageHeader(title string, controls func()) {
	colors := style.Colors()
	// On the television, the name heads the page at the top left, beside
	// the controls (docs/tv.md §6.3).
	if style.TV() {
		ui.Row().Style(mygostyle.Padding(48, style.Layout().Margin, 24), mygostyle.Gap(32), mygostyle.Align(mygostyle.Center)).DragWindow().Children(func() {
			style.Text(ui.Text(title), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Shrink(1))
			if controls != nil {
				ui.Row().Style(mygostyle.Grow(1), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Children(controls)
			}
		})
		return
	}
	ui.Column().Style(mygostyle.Padding(a.pageTop(), style.Layout().Margin, 16), mygostyle.Gap(12)).DragWindow().Children(func() {
		style.Text(ui.Text(title), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
		if controls != nil {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(controls)
		}
	})
}

// cardGrid builds a page of a grid of cards that fetch loads page by page,
// starting anew when id changes.
func (a *App) cardGrid(id, title string, controls func(), fetch func(ctx context.Context, offset, limit uint32) (*capiv1.Page, error)) {
	g := a.grids[id]
	if g == nil {
		g = &grid{}
		a.grids[id] = g
	}
	k := key(id, a.generation)
	if g.key != k {
		*g = grid{key: k, total: -1, more: true, started: time.Now()}
	}
	next := func() {
		if g.loading || !g.more || g.err != nil {
			return
		}
		g.loading = true
		offset := uint32(len(g.cards))
		go func() {
			p, err := fetch(a.ctx, offset, pageSize)
			a.opts.Update(func() {
				if g.key != k {
					return
				}
				g.loading, g.err = false, err
				if err != nil {
					return
				}
				g.cards = append(g.cards, p.GetCards()...)
				g.more = p.GetMore() && len(p.GetCards()) > 0
				if p.HasTotal() {
					g.total = int(p.GetTotal())
				}
			})
		}()
	}
	if len(g.cards) == 0 {
		next()
	}
	colors := style.Colors()
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		a.pageHeader(title, func() {
			if controls != nil {
				controls()
			}
			if g.total >= 0 {
				style.Text(ui.Text(style.T("library.itemCount", "count", g.total)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			}
		})
		switch {
		case len(g.cards) == 0 && g.err != nil:
			statusView("error", style.T("state.error"), errorMessage(g.err), func() { g.err = nil; next() })
			return
		case len(g.cards) == 0 && !g.more:
			statusView("", style.T("state.empty"), "", nil)
			return
		case len(g.cards) == 0:
			loading(g.started)
			return
		}
		width, _ := a.gridColumns()
		height := width*1.5 + 58
		ui.GridView(g.cards, func(card *capiv1.Card) string {
			return card.GetServerId() + "\x00" + card.GetItemId()
		}, func(card *capiv1.Card, r ui.ListRow) {
			if r.Index() >= len(g.cards)-pageSize/2 {
				next()
			}
			a.posterCard(card, width)
		}).CellSize(width-1, height).Style(mygostyle.Grow(1), mygostyle.Gap(style.Layout().Gutter), mygostyle.Padding(0, style.Layout().Margin, 40))
	})
}

// gridColumns returns the width of the cards of a grid filling the page,
// as many as fit at least the poster's width, and how many there are.
func (a *App) gridColumns() (float32, int) {
	avail := a.contentWidth - 2*style.Layout().Margin
	gap := style.Layout().Gutter
	cols := max(int((avail+gap)/(style.Layout().Poster+gap)), 1)
	return (avail - gap*float32(cols-1)) / float32(cols), cols
}

// librariesPage builds the TV mode's Libraries: each server's libraries,
// under the server's name when there are several, as a grid of their
// artwork at least a thumbnail wide (docs/tv.md §3).
func (a *App) librariesPage() {
	colors := style.Colors()
	layout := style.Layout()
	avail := a.contentWidth - 2*layout.Margin
	cols := max(int((avail+layout.Gutter)/(layout.Thumbnail*0.75+layout.Gutter)), 1)
	width := (avail - layout.Gutter*float32(cols-1)) / float32(cols)
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Padding(8, layout.Margin, 40), mygostyle.Gap(32)).Children(func() {
			for _, s := range a.servers {
				libs := a.serverLibraries(s.GetId()).value.GetLibraries()
				if len(libs) == 0 {
					continue
				}
				ui.Column().Key(s.GetId()).Style(mygostyle.Gap(16)).Children(func() {
					if len(a.servers) > 1 {
						style.Text(ui.Text(s.GetName()), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
					}
					ui.Row().Style(mygostyle.Wrap(true), mygostyle.Gap(layout.Gutter)).Children(func() {
						for _, l := range libs {
							a.libraryCard(s.GetId(), l, width)
						}
					})
				})
			}
		})
	})
}

// libraryCard builds a library's card on Libraries: its collage and name.
func (a *App) libraryCard(server string, l *capiv1.Library, width float32) {
	colors := style.Colors()
	b := ui.ButtonBase().Key(l.GetId()).Style(mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(width), mygostyle.Gap(10), mygostyle.Align(mygostyle.Start)).Label(libraryName(l))
	focused := a.cardFocus(b)
	b.Children(func() {
		a.artwork(capiv1.Artwork_builder{Url: l.GetImageUrl()}.Build(), libraryIcon(l.GetKind()), nil, width, width*9/16, focused)
		style.Text(ui.Text(libraryName(l)), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Width(width))
	})
	b.OnClick(func() {
		a.router.Push("/library/" + server + "/" + l.GetId())
		a.dirty()
	})
}

package app

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// discoverState is the state of Discover, its catalogs, titles and
// requests.
type discoverState struct {
	reload   int // counts the requests made, approved and changed
	catalogs map[string]*task[[]*acquisitionv1.Catalog]
	shelves  map[string]*task[*acquisitionv1.DiscoverResponse]
	grids    map[string]*titleGrid
	titles   map[string]*task[*acquisitionv1.Title]
	seasons  map[string]*task[[]*acquisitionv1.SeasonEpisode]
	open     map[string]bool // the seasons expanded, by title and number
	requests map[string]*requestList
	quotas   map[string]*task[*acquisitionv1.GetQuotaResponse]
	users    map[string]*task[[]*userv1.User]

	busy     bool  // a request is being made or changed
	creating bool  // a request is being made
	err      error // of the last request made or changed
	dialog   bool  // the seasons' dialog is open
	asking   *acquisitionv1.Title
	editing  *acquisitionv1.Request // the request whose seasons the dialog changes
	chosen   map[int32]bool
	removing string // the request whose removal is being confirmed
	// managing tells the title's manage panel is open; manage holds
	// its item's downloads.
	managing bool
	manage   acquireState

	filters filtersState
}

// titleGrid is a catalog's titles loaded page by page.
type titleGrid struct {
	key     string
	titles  []*acquisitionv1.DiscoveredTitle
	seen    map[string]bool
	page    int32 // the last page loaded
	more    bool
	loading bool
	err     error
}

// requestList is the requests of a server of a status, loaded as far as
// limit.
type requestList struct {
	filter int
	limit  int32
	list   task[*acquisitionv1.ListRequestsResponse]
}

func (a *App) discoverService(id string) acquisitionv1connect.DiscoverServiceClient {
	return acquisitionv1connect.NewDiscoverServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) requestService(id string) acquisitionv1connect.RequestServiceClient {
	return acquisitionv1connect.NewRequestServiceClient(a.connectHTTP(), serverURL(id))
}

// discoverLanguage is the language titles are discovered in: the app's,
// without its region.
func discoverLanguage() string {
	c := ui.Current()
	l, _, _ := strings.Cut(c.Locale(), "-")
	return l
}

// tmdbImage matches the original size of a TMDB image.
var tmdbImage = regexp.MustCompile(`(image\.tmdb\.org/t/p/)original/`)

// sized returns the same TMDB image at a width, rather than its original
// size.
func sized(u string, width int) string {
	return tmdbImage.ReplaceAllString(u, fmt.Sprintf("${1}w%d/", width))
}

// kindParam is a title's kind in addresses.
func kindParam(k acquisitionv1.MediaKind) string {
	if k == acquisitionv1.MediaKind_MEDIA_KIND_SERIES {
		return "series"
	}
	return "movie"
}

func mediaKindOf(p string) acquisitionv1.MediaKind {
	switch p {
	case "series":
		return acquisitionv1.MediaKind_MEDIA_KIND_SERIES
	case "movie":
		return acquisitionv1.MediaKind_MEDIA_KIND_MOVIE
	}
	return acquisitionv1.MediaKind_MEDIA_KIND_UNSPECIFIED
}

// titlePath is the address of a discovered title.
func titlePath(server string, kind acquisitionv1.MediaKind, tmdb int32) string {
	return "/title/" + server + "/" + kindParam(kind) + "/" + fmt.Sprint(tmdb)
}

func tmdbOf(t *acquisitionv1.DiscoveredTitle) int32 {
	n, _ := strconv.Atoi(t.GetExternalIds()["tmdb"])
	return int32(n)
}

// discovery returns the server Discover asks: the first signed-in server
// whose discovery providers offer catalogs, with its catalogs; pending
// while servers have not answered.
func (a *App) discovery() (server string, catalogs []*acquisitionv1.Catalog, pending bool) {
	st := &a.discoverState
	if st.catalogs == nil {
		st.catalogs = map[string]*task[[]*acquisitionv1.Catalog]{}
	}
	language := discoverLanguage()
	for _, s := range a.servers {
		id := s.GetId()
		t := st.catalogs[id]
		if t == nil {
			t = &task[[]*acquisitionv1.Catalog]{}
			st.catalogs[id] = t
		}
		load(a, t, key("catalogs", id, language, a.generation), func(ctx context.Context) ([]*acquisitionv1.Catalog, error) {
			res, err := a.discoverService(id).ListCatalogs(ctx, acquisitionv1.ListCatalogsRequest_builder{Language: &language}.Build())
			return res.GetCatalogs(), err
		})
		if !t.loaded {
			return "", nil, true
		}
		if len(t.value) > 0 {
			return id, t.value, false
		}
	}
	return "", nil, false
}

// catalogRow is a row of Discover: a catalog, of one kind of title unless
// it mixes them.
type catalogRow struct {
	catalog *acquisitionv1.Catalog
	kind    acquisitionv1.MediaKind
}

// rowKinds are the catalogs Discover shows, in its order; those that need
// a title to start from are left out.
var rowKinds = []pluginv1.CatalogKind{
	pluginv1.CatalogKind_CATALOG_KIND_TRENDING, pluginv1.CatalogKind_CATALOG_KIND_POPULAR, pluginv1.CatalogKind_CATALOG_KIND_UPCOMING,
	pluginv1.CatalogKind_CATALOG_KIND_TOP_RATED, pluginv1.CatalogKind_CATALOG_KIND_LIST,
}

// rowsOf returns the catalogs' rows: one, or one per kind of title it
// lists apart.
func rowsOf(catalogs []*acquisitionv1.Catalog) []catalogRow {
	var rows []catalogRow
	for _, kind := range rowKinds {
		for _, cat := range catalogs {
			if cat.GetKind() != kind {
				continue
			}
			kinds := cat.GetMediaKinds()
			switch {
			case cat.GetMixed():
				rows = append(rows, catalogRow{cat, acquisitionv1.MediaKind_MEDIA_KIND_UNSPECIFIED})
			case len(kinds) < 2:
				k := acquisitionv1.MediaKind_MEDIA_KIND_UNSPECIFIED
				if len(kinds) == 1 {
					k = kinds[0]
				}
				rows = append(rows, catalogRow{cat, k})
			default:
				for _, k := range []acquisitionv1.MediaKind{acquisitionv1.MediaKind_MEDIA_KIND_MOVIE, acquisitionv1.MediaKind_MEDIA_KIND_SERIES} {
					if slices.Contains(kinds, k) {
						rows = append(rows, catalogRow{cat, k})
					}
				}
			}
		}
	}
	return rows
}

// catalogRowTitle names a row of Discover by its catalog's kind and its
// kind of title.
func catalogRowTitle(r catalogRow) string {
	series := r.kind == acquisitionv1.MediaKind_MEDIA_KIND_SERIES
	pick := func(movies, shows string) string {
		if series {
			return style.T(shows)
		}
		return style.T(movies)
	}
	switch r.catalog.GetKind() {
	case pluginv1.CatalogKind_CATALOG_KIND_TRENDING:
		if r.kind == acquisitionv1.MediaKind_MEDIA_KIND_UNSPECIFIED {
			return style.T("discover.trending")
		}
	case pluginv1.CatalogKind_CATALOG_KIND_POPULAR:
		return pick("discover.popularMovies", "discover.popularSeries")
	case pluginv1.CatalogKind_CATALOG_KIND_UPCOMING:
		return pick("discover.upcomingMovies", "discover.upcomingSeries")
	case pluginv1.CatalogKind_CATALOG_KIND_TOP_RATED:
		return pick("discover.topRatedMovies", "discover.topRatedSeries")
	}
	return r.catalog.GetName()
}

// statusLabel returns the status a title's card and header show, if any.
func statusLabel(s acquisitionv1.MediaStatus) string {
	switch s {
	case acquisitionv1.MediaStatus_MEDIA_STATUS_AVAILABLE:
		return style.T("discover.available")
	case acquisitionv1.MediaStatus_MEDIA_STATUS_PARTIALLY_AVAILABLE:
		return style.T("discover.partiallyAvailable")
	case acquisitionv1.MediaStatus_MEDIA_STATUS_REQUESTED:
		return style.T("discover.requested")
	case acquisitionv1.MediaStatus_MEDIA_STATUS_WANTED:
		return style.T("discover.processing")
	case acquisitionv1.MediaStatus_MEDIA_STATUS_BLOCKLISTED:
		return style.T("discover.blocklisted")
	}
	return ""
}

// discoverPage builds Discover: a row of each catalog of the first server
// that discovers.
func (a *App) discoverPage(r *ui.Route) {
	r.Title(style.T("nav.discover"))
	server, catalogs, pending := a.discovery()
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		switch {
		case pending:
			a.discoverHeader("")
			ui.Column().Style(mygostyle.Gap(32)).Children(func() { placeholderShelf(8); placeholderShelf(8) })
			return
		case server == "":
			a.discoverHeader("")
			statusView("discover", style.T("discover.notSetUp"), style.T("discover.notSetUpMessage"), nil)
			return
		}
		// The header scrolls with the rows, as the web UI's does.
		ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Grow(1)).Children(func() {
			ui.Column().Style(mygostyle.Padding(0, 0, 40)).Children(func() {
				a.discoverHeader(server)
				ui.Column().Style(mygostyle.Gap(32)).Children(func() {
					for _, row := range rowsOf(catalogs) {
						a.catalogShelf(server, row, catalogRowTitle(row), 0)
					}
				})
			})
		})
	})
}

// discoverHeader builds Discover's header: its title, but on the
// television, and at the right Requests, opening the requests of server
// when it is not "", aside above the first row (docs/tv.md §4).
func (a *App) discoverHeader(server string) {
	colors := style.Colors()
	tv := style.TV()
	top, bottom := a.pageTop(), float32(16)
	if tv {
		top, bottom = 16, 8
	}
	ui.Row().Style(mygostyle.Padding(top, style.Layout().Margin, bottom), mygostyle.Gap(12), mygostyle.Align(mygostyle.End)).DragWindow().Children(func() {
		if !tv {
			style.Text(ui.Text(style.T("nav.discover")), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Shrink(1))
		}
		ui.Spacer()
		if server == "" {
			return
		}
		label := style.T("requests.title")
		b := ui.ButtonBase().Key("requests").Label(label)
		fg := style.Color(colors.TextPrimary)
		var lit bool
		a.marked(focusMarks{aside: true}, func() { lit = a.tvFocusLit(b, false) })
		attrs := []mygostyle.Attr{mygostyle.MinHeight(36), mygostyle.Padding(6, 16), mygostyle.Gap(6), mygostyle.Radius(18), mygostyle.Align(mygostyle.Center), mygostyle.NoShrink(true)}
		if lit {
			fg = mygostyle.RGB(0, 0, 0)
		} else {
			attrs = append(attrs, mygostyle.Background(style.Color(colors.Fill)), mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))))
		}
		b.Style(attrs...)
		b.Children(func() {
			ui.Icon(style.Icon("pending", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(fg))
			style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg), mygostyle.SingleLine(true))
		})
		b.OnClick(func() {
			a.router.Push("/requests/" + server)
			a.dirty()
		})
	})
}

// catalogShelf builds a row of a catalog's first page, with its titles
// all opening from its title; tmdb names the title of recommendations and
// similar titles.
func (a *App) catalogShelf(server string, row catalogRow, title string, tmdb int32) {
	st := &a.discoverState
	if st.shelves == nil {
		st.shelves = map[string]*task[*acquisitionv1.DiscoverResponse]{}
	}
	id, kind, language := row.catalog.GetId(), row.kind, discoverLanguage()
	k := key("shelf", server, id, kind, tmdb, language, a.generation, st.reload)
	t := st.shelves[key(server, id, kind, tmdb)]
	if t == nil {
		t = &task[*acquisitionv1.DiscoverResponse]{}
		st.shelves[key(server, id, kind, tmdb)] = t
	}
	load(a, t, k, func(ctx context.Context) (*acquisitionv1.DiscoverResponse, error) {
		return a.discoverService(server).Discover(ctx, acquisitionv1.DiscoverRequest_builder{
			Catalog: &id, MediaKind: &kind, TmdbId: &tmdb, Language: &language, Page: new(int32(1)),
		}.Build())
	})
	titles := t.value.GetTitles()
	if t.err != nil || (t.loaded && len(titles) == 0) {
		return
	}
	if !t.loaded {
		placeholderShelf(8)
		return
	}
	var more func()
	if t.value.GetPage() < t.value.GetTotalPages() {
		more = func() {
			q := url.Values{"title": {title}}
			if kind != acquisitionv1.MediaKind_MEDIA_KIND_UNSPECIFIED {
				q.Set("kind", kindParam(kind))
			}
			if tmdb != 0 {
				q.Set("tmdb", fmt.Sprint(tmdb))
			}
			a.router.Push("/catalog/" + server + "/" + id + "?" + q.Encode())
		}
	}
	a.shelf(key(server, id, kind, tmdb), title, more, func() {
		for _, title := range titles {
			a.discoveredCard(server, title, style.Layout().Poster, "")
		}
		// On the television, More is the row's last card instead.
		if more != nil && style.TV() {
			a.seeAllCard(style.T("home.more"), more, false)
		}
	})
}

// discoveredCard builds the card of a discovered title width wide, which
// opens it; under its year and kind, a person's role in it.
func (a *App) discoveredCard(server string, t *acquisitionv1.DiscoveredTitle, width float32, role string) ui.Element {
	colors := style.Colors()
	tmdb := tmdbOf(t)
	b := ui.ButtonBase().Key(key(t.GetMediaKind(), tmdb, t.GetName())).Style(
		mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(width), mygostyle.Gap(6), mygostyle.Align(mygostyle.Start),
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
	).Label(t.GetName())
	hovered := a.cardFocus(b)
	kind, icon := style.T("discover.movie"), "movies"
	if t.GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES {
		kind, icon = style.T("discover.series"), "shows"
	}
	var facts []string
	if t.GetYear() > 0 {
		facts = append(facts, fmt.Sprint(t.GetYear()))
	}
	facts = append(facts, kind)
	b.Children(func() {
		ui.Box().Children(func() {
			a.artwork(artworkOf(sized(t.GetPosterUrl(), 342)), icon, nil, width, width*1.5, hovered)
			statusMark(t.GetStatus())
		})
		style.Text(ui.Text(t.GetName()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Width(width))
		style.Text(ui.Text(strings.Join(facts, " · ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true), mygostyle.Width(width))
		if role != "" {
			style.Text(ui.Text(role), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true), mygostyle.Width(width))
		}
	})
	b.OnClick(func() {
		if tmdb > 0 {
			a.router.Push(titlePath(server, t.GetMediaKind(), tmdb))
			a.dirty()
		}
	})
	return b
}

// statusMark builds the mark of a card's status: a check once available,
// a clock while requested or processing.
func statusMark(s acquisitionv1.MediaStatus) {
	colors := style.Colors()
	available := s == acquisitionv1.MediaStatus_MEDIA_STATUS_AVAILABLE || s == acquisitionv1.MediaStatus_MEDIA_STATUS_PARTIALLY_AVAILABLE
	waiting := s == acquisitionv1.MediaStatus_MEDIA_STATUS_REQUESTED || s == acquisitionv1.MediaStatus_MEDIA_STATUS_WANTED
	if !available && !waiting {
		return
	}
	icon, bg := "check", style.Color(colors.Success)
	if waiting {
		icon, bg = "pending", style.Color(colors.Scrim)
	}
	attrs := []mygostyle.Attr{
		mygostyle.Position(mygostyle.Absolute), mygostyle.Top(6), mygostyle.Right(6), mygostyle.Width(22), mygostyle.Height(22),
		mygostyle.Radius(11), mygostyle.Background(bg), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center),
	}
	if s == acquisitionv1.MediaStatus_MEDIA_STATUS_PARTIALLY_AVAILABLE {
		attrs = append(attrs, mygostyle.Opacity(0.7))
	}
	m := ui.Box().Style(attrs...).Tooltip(statusLabel(s))
	m.Children(func() {
		ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(mygostyle.RGB(255, 255, 255)))
	})
}

// catalogPage builds all the titles of a catalog, page by page.
func (a *App) catalogPage(r *ui.Route) {
	server, id, title := r.Param("server"), r.Param("catalog"), r.Query("title")
	kind := mediaKindOf(r.Query("kind"))
	tmdb64, _ := strconv.ParseInt(r.Query("tmdb"), 10, 32)
	tmdb := int32(tmdb64)
	filter := parseFilter(r.Query("f"))
	language := discoverLanguage()
	r.Title(title)
	st := &a.discoverState
	if st.grids == nil {
		st.grids = map[string]*titleGrid{}
	}
	gk := key(server, id, kind, tmdb, filter.param())
	g := st.grids[gk]
	if g == nil {
		g = &titleGrid{}
		st.grids[gk] = g
	}
	k := key(gk, language, a.generation, st.reload)
	if g.key != k {
		*g = titleGrid{key: k, more: true, seen: map[string]bool{}}
	}
	next := func() {
		if g.loading || !g.more || g.err != nil {
			return
		}
		g.loading = true
		page := g.page + 1
		go func() {
			b := acquisitionv1.DiscoverRequest_builder{Catalog: &id, MediaKind: &kind, TmdbId: &tmdb, Language: &language, Page: &page}
			filter.request(&b)
			res, err := a.discoverService(server).Discover(a.ctx, b.Build())
			a.opts.Update(func() {
				if g.key != k {
					return
				}
				g.loading, g.err = false, err
				if err != nil {
					return
				}
				g.page = page
				for _, t := range res.GetTitles() {
					tk := key(t.GetMediaKind(), t.GetExternalIds()["tmdb"], t.GetName())
					if !g.seen[tk] {
						g.seen[tk] = true
						g.titles = append(g.titles, t)
					}
				}
				g.more = res.GetPage() < res.GetTotalPages() && len(res.GetTitles()) > 0
			})
		}()
	}
	if len(g.titles) == 0 {
		next()
	}
	colors := style.Colors()
	_, catalogs, _ := a.discovery()
	var found *acquisitionv1.Catalog
	for _, cat := range catalogs {
		if cat.GetId() == id {
			found = cat
		}
	}
	// Recommendations and similar titles take no filters.
	filterable := found != nil && tmdb == 0 && (len(found.GetFilters()) > 0 || len(found.GetSorts()) > 0)
	filtered := filter.count() > 0 || filter.Sort != pluginv1.DiscoverSort_DISCOVER_SORT_UNSPECIFIED
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		var controls func()
		if filterable {
			controls = func() {
				label := style.T("discover.filters")
				if n := filter.count(); n > 0 {
					label = fmt.Sprintf("%s (%d)", label, n)
				}
				var b ui.Element
				if filtered {
					b = ui.PrimaryButton(label)
				} else {
					b = secondaryButton("filter", label)
				}
				b.OnClick(func() {
					a.openFilters(filter)
					a.dirty()
				})
			}
		}
		a.pageHeader(title, controls)
		switch {
		case len(g.titles) == 0 && g.err != nil:
			statusView("error", style.T("state.error"), errorMessage(g.err), func() { g.err = nil; next() })
			return
		case len(g.titles) == 0 && !g.more && filtered:
			statusView("search", style.T("discover.noMatches"), "", nil)
			return
		case len(g.titles) == 0 && !g.more:
			statusView("", style.T("state.empty"), "", nil)
			return
		case len(g.titles) == 0:
			ui.Row().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.Gap(style.Layout().Gutter), mygostyle.Wrap(true), mygostyle.Overflow(mygostyle.ClipY), mygostyle.Grow(1)).Children(func() {
				for range 12 {
					ui.Box().Style(mygostyle.Width(style.Layout().Poster), mygostyle.Height(style.Layout().Poster*1.5), mygostyle.Radius(design.RadiusMd), mygostyle.Background(style.Color(colors.Fill)))
				}
			})
			return
		}
		width, _ := a.gridColumns()
		ui.GridView(g.titles, func(t *acquisitionv1.DiscoveredTitle) string {
			return key(t.GetMediaKind(), tmdbOf(t), t.GetName())
		}, func(t *acquisitionv1.DiscoveredTitle, r ui.ListRow) {
			if r.Index() >= len(g.titles)-10 {
				next()
			}
			a.discoveredCard(server, t, width, "")
		}).CellSize(width-1, width*1.5+58).Style(mygostyle.Grow(1), mygostyle.Gap(style.Layout().Gutter), mygostyle.Padding(0, style.Layout().Margin, 24))
	})
	if found != nil {
		a.filtersDialog(server, found, kind, func(f catalogFilter) {
			a.replace(catalogLocation(server, id, title, kind, tmdb, f))
		})
	}
}

// discoveredTitle loads a title of a server, with what the server has of
// it and of its seasons.
func (a *App) discoveredTitle(server string, kind acquisitionv1.MediaKind, tmdb int32) *task[*acquisitionv1.Title] {
	st := &a.discoverState
	if st.titles == nil {
		st.titles = map[string]*task[*acquisitionv1.Title]{}
	}
	t := st.titles[key(server, kind, tmdb)]
	if t == nil {
		t = &task[*acquisitionv1.Title]{}
		st.titles[key(server, kind, tmdb)] = t
	}
	language := discoverLanguage()
	return load(a, t, key("title", server, kind, tmdb, language, a.generation, st.reload), func(ctx context.Context) (*acquisitionv1.Title, error) {
		res, err := a.discoverService(server).GetTitle(ctx, acquisitionv1.GetTitleRequest_builder{MediaKind: &kind, TmdbId: &tmdb, Language: &language}.Build())
		return res.GetTitle(), err
	})
}

// isAdmin reports whether the user administers a server.
func (a *App) isAdmin(server string) bool {
	return a.currentUser(server).value.GetAdmin()
}

// titlePage builds a discovered title: to watch when a library has it and
// to request when none does.
func (a *App) titlePage(r *ui.Route) {
	server, kind := r.Param("server"), mediaKindOf(r.Param("kind"))
	tmdb64, _ := strconv.ParseInt(r.Param("tmdb"), 10, 32)
	tmdb := int32(tmdb64)
	t := a.discoveredTitle(server, kind, tmdb)
	if taskStatus(t, func() { a.discoverState.titles[key(server, kind, tmdb)].key = "" }, nil) {
		return
	}
	title := t.value
	if title == nil {
		statusView("error", style.T("state.notFound"), style.T("state.notFoundMessage"), nil)
		return
	}
	r.Title(title.GetName())
	_, catalogs, _ := a.discovery()
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Gap(32), mygostyle.Padding(0, 0, 40)).Children(func() {
			a.titleHeader(server, title)
			a.titleOverview(server, title)
			if title.GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES && len(title.GetSeasons()) > 0 {
				a.titleSeasons(server, title)
			}
			a.titleCast(server, title)
			for _, cat := range catalogs {
				k := cat.GetKind()
				if (k != pluginv1.CatalogKind_CATALOG_KIND_RECOMMENDATIONS && k != pluginv1.CatalogKind_CATALOG_KIND_SIMILAR) || !slices.Contains(cat.GetMediaKinds(), title.GetMediaKind()) {
					continue
				}
				name := style.T("discover.similar")
				if k == pluginv1.CatalogKind_CATALOG_KIND_RECOMMENDATIONS {
					name = style.T("discover.recommendations")
				}
				a.catalogShelf(server, catalogRow{cat, title.GetMediaKind()}, name, title.GetTmdbId())
			}
		})
	})
	a.requestDialog(server)
	if a.discoverState.managing {
		a.manageDialog(server, title)
	}
	a.issueDialogs(server)
}

// titleFacts returns the line of a title's facts, as Seerr's: the year,
// then its kind, rating and runtime; its genres follow.
func titleFacts(t *acquisitionv1.Title) string {
	var facts []string
	if t.GetYear() > 0 {
		facts = append(facts, fmt.Sprint(t.GetYear()))
	}
	if t.GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES {
		facts = append(facts, style.T("discover.series"))
	} else {
		facts = append(facts, style.T("discover.movie"))
	}
	if r := t.GetOfficialRating(); r != "" {
		facts = append(facts, r)
	}
	if m := t.GetRuntimeMinutes(); m > 0 {
		facts = append(facts, style.T("time.minutes", "count", int(m)))
	}
	return strings.Join(facts, " · ")
}

// titleGenres builds a title's first three genres after its facts, each
// opening the popular titles of the genre.
func (a *App) titleGenres(server string, title *acquisitionv1.Title, fg mygostyle.Color) {
	genres := title.GetGenreRefs()
	if len(genres) == 0 {
		for _, g := range title.GetGenres() {
			genres = append(genres, pluginv1.Reference_builder{Name: &g}.Build())
		}
	}
	for i, g := range genres[:min(len(genres), 3)] {
		sep := "/"
		if i == 0 {
			sep = "·"
		}
		style.Text(ui.Text(sep).Key(key("sep", i)), style.Type().Callout).Style(mygostyle.TextColor(fg), mygostyle.Margin(0, 5))
		path := ""
		if g.GetId() != "" {
			path = a.alikePath(server, title.GetMediaKind(), catalogFilter{Genres: []string{g.GetId()}})
		}
		if path == "" {
			style.Text(ui.Text(g.GetName()).Key(i), style.Type().Callout).Style(mygostyle.TextColor(fg))
			continue
		}
		hovered := ui.NewSignal(false)
		b := ui.ButtonBase().Key(i).Style(mygostyle.Cursor(mygostyle.CursorPointer)).Label(g.GetName()).OnHover(hovered.Set)
		tc := fg
		lit := a.tvLink(b, 6)
		if lit {
			tc = mygostyle.RGB(0, 0, 0)
		}
		b.Children(func() {
			tAttrs := []mygostyle.Attr{mygostyle.TextColor(tc)}
			if !lit {
				tAttrs = append(tAttrs, hoverStyle(hovered, mygostyle.Underline(true)))
			}
			style.Text(ui.Text(g.GetName()), style.Type().Callout).Style(tAttrs...)
		})
		b.OnClick(func() {
			a.router.Push(path)
			a.dirty()
		})
	}
}

func (a *App) titleHeader(server string, title *acquisitionv1.Title) {
	c := ui.Current()
	st := &a.discoverState
	_, wh := windowSize(c)
	tv := style.TV()
	height := min(max(wh*0.7, 520), 700)
	posterW, textW, titleSize := float32(200), float32(640), float32(52)
	if tv {
		height, posterW, textW, titleSize = wh*0.86, 300, 960, 72
	}
	white := mygostyle.RGB(255, 255, 255)
	backdrop, blurred := sized(title.GetBackdropUrl(), 1280), false
	if backdrop == "" {
		backdrop, blurred = sized(title.GetPosterUrl(), 342), true
	}
	ui.Box().Style(mygostyle.Height(height), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(design.DarkColors.SurfaceRaised))).DragWindow().Children(func() {
		if bitmap := a.opts.Images.Get(backdrop, a.contentWidth, scale); bitmap != nil {
			img := ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0))
			if blurred {
				img.Blur(40)
			}
		}
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), ui.GradientFill(ui.LinearGradient{
			Angle: 55,
			Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGBA(0, 0, 0, 0.9)}, {At: 0.5, Color: mygostyle.RGBA(0, 0, 0, 0.45)}, {At: 1, Color: mygostyle.RGBA(0, 0, 0, 0)}},
		}))
		bLeft, bRight, bBottom := float32(40), float32(40), float32(40)
		if tv {
			margin := style.Layout().Margin
			bLeft, bRight, bBottom = margin, margin, wh*0.1
		}
		block := ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(bLeft), mygostyle.Right(bRight), mygostyle.Bottom(bBottom), mygostyle.Gap(40), mygostyle.Align(mygostyle.End))
		block.Children(func() {
			if poster := a.opts.Images.Get(sized(title.GetPosterUrl(), 500), posterW, scale); poster != nil {
				ui.Box().Style(mygostyle.Width(posterW), mygostyle.Height(posterW*1.5), mygostyle.NoShrink(true), mygostyle.Radius(8), mygostyle.Overflow(mygostyle.Clip), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.4)})).Children(func() {
					ui.Image(poster).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
				})
			}
			ui.Column().Style(mygostyle.MaxWidth(textW), mygostyle.MinWidth(0), mygostyle.Gap(12)).Children(func() {
				style.Text(ui.Text(title.GetName()), style.Type().Display).Style(mygostyle.FontSize(titleSize), mygostyle.FontWeight(700), mygostyle.LineHeight(1.05), mygostyle.TextColor(white), mygostyle.MaxLines(3)).Selectable()
				// On the television the genres, the actions and the overview
				// below are each a region of their own (docs/tv.md §6.3).
				a.inFlow(func() {
					ui.Row().Style(mygostyle.GapX(12), mygostyle.GapY(6), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
						ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
							style.Text(ui.Text(titleFacts(title)), style.Type().Callout).Style(mygostyle.TextColor(white.Alpha(0.8)))
							a.titleGenres(server, title, white.Alpha(0.8))
						})
						if s := statusLabel(title.GetStatus()); s != "" {
							style.Text(ui.Text(s), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(white), mygostyle.Padding(1, 6), mygostyle.Radius(4), mygostyle.Background(white.Alpha(0.2)))
						}
					})
				})
				if o := title.GetOverview(); tv && o != "" {
					style.Text(ui.Text(o), style.Type().Body).Style(mygostyle.TextColor(white.Alpha(0.85)), mygostyle.MaxLines(2))
				}
				a.initialFocus(func() {
					a.inFlow(func() { a.titleActions(server, title) })
				})
				if st.err != nil {
					style.Text(ui.Text(style.T("discover.requestFailed", "reason", errorMessage(st.err))), style.Type().Callout).Style(mygostyle.TextColor(white)).Selectable()
				}
			})
		})
	})
}

// titleActions builds a title's actions: to watch it, its trailer but on
// the television, which opens no web pages, to request it, and to approve
// or decline its pending requests.
func (a *App) titleActions(server string, title *acquisitionv1.Title) {
	st := &a.discoverState
	series := title.GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES
	admin := a.isAdmin(server)
	var pending []string
	for _, r := range title.GetRequests() {
		if r.GetStatus() == acquisitionv1.RequestStatus_REQUEST_STATUS_PENDING {
			pending = append(pending, r.GetId())
		}
	}
	some := slices.ContainsFunc(title.GetSeasons(), func(s *acquisitionv1.SeasonStatus) bool {
		return s.GetStatus() != acquisitionv1.MediaStatus_MEDIA_STATUS_UNSPECIFIED && s.GetStatus() != acquisitionv1.MediaStatus_MEDIA_STATUS_DELETED
	})
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Wrap(true), mygostyle.Padding(8, 0, 0)).Children(func() {
		primary := true
		// Watched where it has files; else opened in its library, as a
		// wanted title.
		if title.GetItemId() != "" {
			s := title.GetStatus()
			available := s == acquisitionv1.MediaStatus_MEDIA_STATUS_AVAILABLE || s == acquisitionv1.MediaStatus_MEDIA_STATUS_PARTIALLY_AVAILABLE
			icon, label := "play", style.T("discover.watch")
			if !available {
				icon, label = "", style.T("discover.openItem")
			}
			a.heroButton(icon, label, available).OnClick(func() {
				a.router.Push("/item/" + server + "/" + title.GetItemId())
				a.dirty()
			})
			primary = false
		}
		if urls := title.GetTrailerUrls(); len(urls) > 0 && a.opts.OpenURL != nil && !style.TV() {
			a.heroButton("movies", style.T("item.trailer"), false).OnClick(func() {
				_ = a.opts.OpenURL(urls[0])
			})
		}
		if title.GetRequestable() {
			label := style.T("discover.request")
			if series && some {
				label = style.T("discover.requestMore")
			}
			if st.creating {
				// The request on its way.
				label = "…"
			}
			b := a.heroButton("add", label, primary)
			if st.busy {
				b.Style(mygostyle.Opacity(0.5))
			}
			b.OnClick(func() {
				if st.busy {
					return
				}
				if series {
					a.askSeasons(title, nil)
					a.dirty()
				} else {
					a.createRequest(server, title, nil)
				}
			})
		}
		if admin && len(pending) > 0 {
			a.heroButton("check", style.T("requests.approve"), false).OnClick(func() {
				if !st.busy {
					a.requestAction(server, pending, "approve")
				}
			})
			a.heroButton("close", style.T("requests.decline"), false).OnClick(func() {
				if !st.busy {
					a.requestAction(server, pending, "decline")
				}
			})
		}
		if title.GetItemId() != "" && a.mayReport(server) {
			a.heroButton("error", style.T("discover.reportIssue"), false).OnClick(func() {
				a.report(titleItem(title))
				a.dirty()
			})
		}
		if admin {
			a.heroButton("settings", style.T("discover.manage"), false).OnClick(func() {
				st.managing, st.manage = true, acquireState{}
				a.dirty()
			})
		}
	})
}

// askSeasons opens the dialog choosing the seasons of a series to
// request, or, given a pending request, to change its seasons.
func (a *App) askSeasons(title *acquisitionv1.Title, editing *acquisitionv1.Request) {
	st := &a.discoverState
	st.asking, st.editing, st.dialog, st.chosen = title, editing, true, map[int32]bool{}
	if editing != nil {
		for _, s := range editing.GetSeasons() {
			st.chosen[s.GetSeasonNumber()] = true
		}
		return
	}
	for _, s := range title.GetSeasons() {
		if s.GetRequestable() {
			st.chosen[s.GetSeasonNumber()] = true
		}
	}
}

// createRequest requests a movie, or seasons of a series, all those not
// requested yet when seasons is nil.
func (a *App) createRequest(server string, title *acquisitionv1.Title, seasons []int32) {
	st := &a.discoverState
	st.busy, st.creating, st.err = true, true, nil
	a.dirty()
	kind, tmdb := title.GetMediaKind(), title.GetTmdbId()
	all := kind == acquisitionv1.MediaKind_MEDIA_KIND_SERIES && seasons == nil
	go func() {
		_, err := a.requestService(server).CreateRequest(a.ctx, acquisitionv1.CreateRequestRequest_builder{
			MediaKind: &kind, TmdbId: &tmdb, Seasons: seasons, AllSeasons: &all,
		}.Build())
		a.opts.Update(func() {
			st.busy, st.creating, st.err, st.dialog = false, false, err, false
			st.reload++
		})
	}()
}

// requestAction approves, declines, retries or removes requests.
func (a *App) requestAction(server string, ids []string, action string) {
	st := &a.discoverState
	st.busy, st.err = true, nil
	a.dirty()
	go func() {
		var err error
		svc := a.requestService(server)
		for _, id := range ids {
			switch action {
			case "approve":
				_, err = svc.ApproveRequest(a.ctx, acquisitionv1.ApproveRequestRequest_builder{Id: &id}.Build())
			case "decline":
				_, err = svc.DeclineRequest(a.ctx, acquisitionv1.DeclineRequestRequest_builder{Id: &id}.Build())
			case "retry":
				_, err = svc.RetryRequest(a.ctx, acquisitionv1.RetryRequestRequest_builder{Id: &id}.Build())
			case "remove":
				_, err = svc.DeleteRequest(a.ctx, acquisitionv1.DeleteRequestRequest_builder{Id: &id}.Build())
			}
			if err != nil {
				break
			}
		}
		a.opts.Update(func() {
			st.busy, st.err, st.removing = false, err, ""
			st.reload++
		})
	}()
}

// updateRequest changes the seasons of a pending request.
func (a *App) updateRequest(server, id string, seasons []int32) {
	st := &a.discoverState
	st.busy, st.err = true, nil
	a.dirty()
	go func() {
		_, err := a.requestService(server).UpdateRequest(a.ctx, acquisitionv1.UpdateRequestRequest_builder{Id: &id, Seasons: seasons}.Build())
		a.opts.Update(func() {
			st.busy, st.err, st.dialog = false, err, false
			st.reload++
		})
	}()
}

func seasonName(n int32) string {
	if n == 0 {
		return style.T("discover.specials")
	}
	return style.T("discover.season", "number", n)
}

// requestDialog builds the dialog choosing the seasons of a series to
// request: all those not requested yet, or some; or changing a pending
// request's seasons.
func (a *App) requestDialog(server string) {
	st := &a.discoverState
	if !st.dialog || st.asking == nil {
		return
	}
	colors := style.Colors()
	title, editing := st.asking, st.editing
	choosable := func(s *acquisitionv1.SeasonStatus) bool {
		return s.GetRequestable() || (editing != nil && slices.ContainsFunc(editing.GetSeasons(), func(r *acquisitionv1.SeasonRequest) bool {
			return r.GetSeasonNumber() == s.GetSeasonNumber()
		}))
	}
	var open []int32
	for _, s := range title.GetSeasons() {
		if choosable(s) {
			open = append(open, s.GetSeasonNumber())
		}
	}
	var chosen []int32
	for _, n := range open {
		if st.chosen[n] {
			chosen = append(chosen, n)
		}
	}
	all := len(chosen) == len(open)
	ui.Dialog(bindBool(&st.dialog), func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(440), mygostyle.MaxHeight(600), mygostyle.Gap(12)).Children(func() {
			heading := style.T("discover.requestTitle", "name", title.GetName())
			if editing != nil {
				heading = style.T("requests.editTitle", "name", title.GetName())
			}
			style.Text(ui.Text(heading), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Shrink(1)).Children(func() {
				ui.Column().Style(mygostyle.Gap(2)).Children(func() {
					on := all
					ui.Checkbox(bindBoolChange(&on, func(v bool) {
						for _, n := range open {
							st.chosen[n] = v
						}
					}), style.T("discover.allSeasons")).Style(mygostyle.MinHeight(40))
					for _, s := range title.GetSeasons() {
						n := s.GetSeasonNumber()
						on := st.chosen[n]
						ui.Row().Key(n).Style(mygostyle.MinHeight(40), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
							ui.Checkbox(bindBoolChange(&on, func(v bool) {
								st.chosen[n] = v
							}), seasonName(n)).Style(mygostyle.Grow(1)).Disabled(!choosable(s))
							if s.GetEpisodeCount() > 0 {
								style.Text(ui.Text(style.T("item.episodeCount", "count", int(s.GetEpisodeCount()))), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
							}
							if l := statusLabel(s.GetStatus()); l != "" {
								style.Text(ui.Text(l), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
							}
						})
					}
				})
			})
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Justify(mygostyle.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).OnClick(func() {
					st.dialog = false
					a.dirty()
				})
				label := style.T("discover.requestSeasons", "count", len(chosen))
				if editing != nil {
					label = style.T("action.save")
				}
				if st.busy {
					label = "…"
				}
				ui.PrimaryButton(label).Disabled(st.busy || len(chosen) == 0).OnClick(func() {
					switch {
					case editing != nil:
						a.updateRequest(server, editing.GetId(), chosen)
					case all:
						a.createRequest(server, title, nil)
					default:
						a.createRequest(server, title, chosen)
					}
				})
			})
		})
	})
}

// titleSeasons builds a series' seasons with what the server has of each,
// as Seerr lists them: the latest first, specials last, each expanding to
// its episodes.
func (a *App) titleSeasons(server string, title *acquisitionv1.Title) {
	colors := style.Colors()
	st := &a.discoverState
	if st.open == nil {
		st.open = map[string]bool{}
	}
	seasons := slices.Clone(title.GetSeasons())
	slices.SortFunc(seasons, func(x, y *acquisitionv1.SeasonStatus) int {
		xs, ys := x.GetSeasonNumber() == 0, y.GetSeasonNumber() == 0
		if xs != ys {
			if xs {
				return 1
			}
			return -1
		}
		return int(y.GetSeasonNumber() - x.GetSeasonNumber())
	})
	tv := style.TV()
	// A block of its own: down from it, focus lands on the cast's first.
	a.marked(focusMarks{block: "seasons"}, func() {
		ui.Column().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.Gap(8)).Children(func() {
			style.Text(ui.Text(style.T("item.seasons")), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			for _, s := range seasons {
				n := s.GetSeasonNumber()
				ok := key(server, title.GetTmdbId(), n)
				open := st.open[ok]
				boxAttrs := []mygostyle.Attr{mygostyle.Radius(10), mygostyle.Overflow(mygostyle.Clip)}
				// On the television a box of color.fill, white and raised with
				// its row's focus; while it shows its episodes, only its row
				// white and the box its size, as the web UI's.
				if tv {
					boxAttrs = append(boxAttrs, mygostyle.Background(style.Color(colors.Fill)))
				} else {
					boxAttrs = append(boxAttrs, mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border)), mygostyle.Background(style.Color(colors.SurfaceRaised)))
				}
				box := ui.Column().Key(n).Style(boxAttrs...)
				box.Children(func() {
					b := ui.ButtonBase().Label(seasonName(n))
					bAttrs := []mygostyle.Attr{mygostyle.MinHeight(48), mygostyle.Padding(8, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)}
					fg, sub, pill := style.Color(colors.TextPrimary), style.Color(colors.TextSecondary), style.Color(colors.Fill)
					lit := a.tvFocus(b, false)
					scale := float32(1)
					if lit {
						fg, sub, pill = mygostyle.RGB(0, 0, 0), style.Color(design.LightColors.TextSecondary), style.Color(design.LightColors.Fill)
						boxAttrs = append(boxAttrs, mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: style.Color(colors.TvFocusShadow)}))
						if open {
							bAttrs = append(bAttrs, mygostyle.Background(mygostyle.RGB(255, 255, 255)))
						} else {
							boxAttrs = append(boxAttrs, mygostyle.Background(mygostyle.RGB(255, 255, 255)))
							scale = 1.02
						}
					}
					if tv {
						boxAttrs = append(boxAttrs, mygostyle.Origin(0.5, 0.5), mygostyle.Scale(scale))
					}
					box.Style(boxAttrs...)
					b.Style(bAttrs...)
					b.Children(func() {
						style.Text(ui.Text(seasonName(n)), style.Type().Headline).Style(mygostyle.TextColor(fg), mygostyle.Grow(1), mygostyle.SingleLine(true))
						if s.GetEpisodeCount() > 0 {
							style.Text(ui.Text(style.T("item.episodeCount", "count", int(s.GetEpisodeCount()))), style.Type().Callout).Style(mygostyle.TextColor(sub))
						}
						if l := statusLabel(s.GetStatus()); l != "" {
							style.Text(ui.Text(l), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg), mygostyle.Padding(2, 10), mygostyle.Radius(design.RadiusFull), mygostyle.Background(pill))
						}
						chevronAttrs := []mygostyle.Attr{mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(sub)}
						if open {
							chevronAttrs = append(chevronAttrs, mygostyle.Rotate(180))
						}
						ui.Icon(style.Icon("expand", false)).Style(chevronAttrs...)
					})
					b.OnClick(func() {
						st.open[ok] = !open
						a.dirty()
					})
					if open {
						ui.Column().Style(mygostyle.NoShrink(true)).Children(func() {
							a.seasonEpisodes(server, title.GetTmdbId(), n)
						})
					}
				})
			}
		})
	})
}

// seasonEpisodes builds the episodes of an expanded season, the latest
// first, as Seerr's.
func (a *App) seasonEpisodes(server string, tmdb, number int32) {
	colors := style.Colors()
	st := &a.discoverState
	if st.seasons == nil {
		st.seasons = map[string]*task[[]*acquisitionv1.SeasonEpisode]{}
	}
	sk := key(server, tmdb, number)
	t := st.seasons[sk]
	if t == nil {
		t = &task[[]*acquisitionv1.SeasonEpisode]{}
		st.seasons[sk] = t
	}
	language := discoverLanguage()
	load(a, t, key("season", sk, language), func(ctx context.Context) ([]*acquisitionv1.SeasonEpisode, error) {
		res, err := a.discoverService(server).GetSeason(ctx, acquisitionv1.GetSeasonRequest_builder{TmdbId: &tmdb, SeasonNumber: &number, Language: &language}.Build())
		return res.GetEpisodes(), err
	})
	note := func(text string) {
		style.Text(ui.Text(text), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(0, 16, 16))
	}
	switch {
	case !t.loaded:
		ui.Column().Style(mygostyle.Padding(16), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() { activityIndicator(20, t.started) })
		return
	case t.err != nil:
		note(style.T("state.error"))
		return
	case len(t.value) == 0:
		note(style.T("discover.noEpisodes"))
		return
	}
	ui.Column().Style(mygostyle.Margin(0, 16)).Children(func() {
		for i := len(t.value) - 1; i >= 0; i-- {
			e := t.value[i]
			ui.Box().Key(i).Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
			ui.Row().Key(e.GetEpisodeNumber()).Style(mygostyle.Padding(16, 0), mygostyle.Gap(16), mygostyle.Align(mygostyle.Start)).Children(func() {
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(4)).Children(func() {
					ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
						style.Text(ui.Text(style.T("discover.episodeTitle", "number", e.GetEpisodeNumber(), "name", e.GetName())), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
						if d := e.GetAirDate(); d != "" {
							style.Text(ui.Text(dayText(d)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Padding(2, 10), mygostyle.Radius(design.RadiusFull), mygostyle.Background(style.Color(colors.Fill)))
						}
					})
					if o := e.GetOverview(); o != "" {
						style.Text(ui.Text(o), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
					}
				})
				if still := sized(e.GetStillUrl(), 300); still != "" {
					a.artwork(artworkOf(still), "shows", nil, 224, 126, false)
				}
			})
		}
	})
}

// dayText formats a date of the form 2006-01-02 as the web UI's dates.
func dayText(d string) string {
	if t, err := parseDay(d); err == nil {
		return longDate(t)
	}
	return d
}

// titleCast builds a title's cast in billing order.
func (a *App) titleCast(server string, title *acquisitionv1.Title) {
	var cast []creditEntry
	for _, e := range titleCredits(title) {
		if e.cast() {
			cast = append(cast, e)
		}
	}
	if len(cast) == 0 {
		return
	}
	slices.SortStableFunc(cast, func(x, y creditEntry) int { return int(x.order - y.order) })
	cast = cast[:min(len(cast), 20)]
	all := func() {
		a.router.Push(titlePath(server, title.GetMediaKind(), title.GetTmdbId()) + "/credits")
		a.dirty()
	}
	a.labeledShelf(key("titleCast", server, title.GetTmdbId()), style.T("item.cast"), all, style.T("credits.all"), func() {
		for i, e := range cast {
			a.personTile(server, e, e.role, 120).Key(i)
		}
	})
}

// requestFilters are the statuses the requests page shows, all first.
var requestFilters = []struct {
	label    string
	statuses []acquisitionv1.RequestStatus
}{
	{"requests.all", nil},
	{"requests.pending", []acquisitionv1.RequestStatus{acquisitionv1.RequestStatus_REQUEST_STATUS_PENDING}},
	{"requests.approved", []acquisitionv1.RequestStatus{acquisitionv1.RequestStatus_REQUEST_STATUS_APPROVED}},
	{"requests.available", []acquisitionv1.RequestStatus{acquisitionv1.RequestStatus_REQUEST_STATUS_COMPLETED}},
	{"requests.failed", []acquisitionv1.RequestStatus{acquisitionv1.RequestStatus_REQUEST_STATUS_FAILED}},
	{"requests.declined", []acquisitionv1.RequestStatus{acquisitionv1.RequestStatus_REQUEST_STATUS_DECLINED}},
}

// requestStatuses are how requests of each status show.
var requestStatuses = map[acquisitionv1.RequestStatus]struct {
	label string
	color func(colors *design.Colors) (bg, fg mygostyle.Color)
}{
	acquisitionv1.RequestStatus_REQUEST_STATUS_PENDING: {"requests.pending", func(k *design.Colors) (mygostyle.Color, mygostyle.Color) {
		return style.Color(k.Fill), style.Color(k.TextPrimary)
	}},
	acquisitionv1.RequestStatus_REQUEST_STATUS_APPROVED: {"requests.approved", func(k *design.Colors) (mygostyle.Color, mygostyle.Color) {
		return style.Color(k.Button), style.Color(k.OnButton)
	}},
	acquisitionv1.RequestStatus_REQUEST_STATUS_COMPLETED: {"requests.available", func(*design.Colors) (mygostyle.Color, mygostyle.Color) {
		return mygostyle.RGB(0x34, 0xC7, 0x59), mygostyle.RGB(255, 255, 255)
	}},
	acquisitionv1.RequestStatus_REQUEST_STATUS_FAILED: {"requests.failed", func(k *design.Colors) (mygostyle.Color, mygostyle.Color) {
		return style.Color(k.Danger), mygostyle.RGB(255, 255, 255)
	}},
	acquisitionv1.RequestStatus_REQUEST_STATUS_DECLINED: {"requests.declined", func(k *design.Colors) (mygostyle.Color, mygostyle.Color) {
		return style.Color(k.Fill), style.Color(k.TextSecondary)
	}},
}

// requestsPage builds the requests of a server, the user's own or, for
// its administrators, everyone's, filtered by status.
func (a *App) requestsPage(r *ui.Route) {
	server := r.Param("server")
	r.Title(style.T("requests.title"))
	colors := style.Colors()
	st := &a.discoverState
	if st.requests == nil {
		st.requests = map[string]*requestList{}
	}
	l := st.requests[server]
	if l == nil {
		l = &requestList{limit: 50}
		st.requests[server] = l
	}
	admin := a.isAdmin(server)
	statuses := requestFilters[l.filter].statuses
	limit := l.limit
	t := load(a, &l.list, key("requests", server, l.filter, limit, a.generation, st.reload), func(ctx context.Context) (*acquisitionv1.ListRequestsResponse, error) {
		return a.requestService(server).ListRequests(ctx, acquisitionv1.ListRequestsRequest_builder{Statuses: statuses, Limit: &limit}.Build())
	})
	names := map[string]string{}
	if admin {
		if st.users == nil {
			st.users = map[string]*task[[]*userv1.User]{}
		}
		u := st.users[server]
		if u == nil {
			u = &task[[]*userv1.User]{}
			st.users[server] = u
		}
		load(a, u, key("users", server, a.generation), func(ctx context.Context) ([]*userv1.User, error) {
			res, err := a.userService(server).ListUsers(ctx, &userv1.ListUsersRequest{})
			return res.GetUsers(), err
		})
		for _, x := range u.value {
			names[x.GetId()] = userName(x)
		}
	}
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Padding(0, 0, 40), mygostyle.Gap(16)).Children(func() {
			a.pageHeader(style.T("requests.title"), func() {
				labels := make([]string, len(requestFilters))
				for i, f := range requestFilters {
					labels[i] = style.T(f.label)
				}
				segmented(&l.filter, labels...)
			})
			if !admin {
				a.quotas(server)
			}
			ui.Column().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.Gap(8)).Children(func() {
				if st.err != nil {
					style.Text(ui.Text(errorMessage(st.err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
				}
				if taskStatus(t, func() { l.list.key = "" }, nil) {
					return
				}
				list := t.value.GetRequests()
				if len(list) == 0 {
					statusView("discover", style.T("requests.none"), style.T("requests.noneMessage"), nil)
					return
				}
				group("requests", "", "", func(g *settingsGroup) {
					for _, req := range list {
						g.divider()
						a.requestRow(server, req, admin, names[req.GetRequestedBy()])
					}
					if int(t.value.GetTotal()) > len(list) {
						g.more(style.T("activity.showMore")).OnClick(func() {
							l.limit += 50
							a.dirty()
						})
					}
				})
			})
		})
	})
	if st.dialog {
		a.requestDialog(server)
	}
}

// quotaText tells how many more movies, or seasons, the user may request,
// when limited.
func quotaText(q *acquisitionv1.Quota, movies bool) string {
	if q.GetLimit() == 0 {
		return ""
	}
	args := []any{"remaining", q.GetRemaining(), "limit", q.GetLimit(), "days", q.GetDays()}
	k := "requests.seasonQuota"
	if movies {
		k = "requests.movieQuota"
	}
	if q.GetDays() > 0 {
		k += "Days"
	}
	return style.T(k, args...)
}

// quotas builds how many more movies and seasons the user may request,
// when limited.
func (a *App) quotas(server string) {
	st := &a.discoverState
	if st.quotas == nil {
		st.quotas = map[string]*task[*acquisitionv1.GetQuotaResponse]{}
	}
	t := st.quotas[server]
	if t == nil {
		t = &task[*acquisitionv1.GetQuotaResponse]{}
		st.quotas[server] = t
	}
	load(a, t, key("quota", server, a.generation, st.reload), func(ctx context.Context) (*acquisitionv1.GetQuotaResponse, error) {
		return a.requestService(server).GetQuota(ctx, &acquisitionv1.GetQuotaRequest{})
	})
	var lines []string
	for i, q := range []*acquisitionv1.Quota{t.value.GetMovie(), t.value.GetSeries()} {
		if l := quotaText(q, i == 0); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > 0 {
		style.Text(ui.Text(strings.Join(lines, " · ")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().TextSecondary)), mygostyle.Padding(0, style.Layout().Margin))
	}
}

func seasonsText(r *acquisitionv1.Request) string {
	var numbers []int32
	for _, s := range r.GetSeasons() {
		numbers = append(numbers, s.GetSeasonNumber())
	}
	slices.Sort(numbers)
	names := make([]string, len(numbers))
	for i, n := range numbers {
		names[i] = seasonName(n)
	}
	return strings.Join(names, ", ")
}

// requestRow builds a request with what the user may do to it.
func (a *App) requestRow(server string, r *acquisitionv1.Request, admin bool, userName string) {
	colors := style.Colors()
	st := &a.discoverState
	series := r.GetMediaKind() == acquisitionv1.MediaKind_MEDIA_KIND_SERIES
	title := a.discoveredTitle(server, r.GetMediaKind(), r.GetTmdbId())
	pending := r.GetStatus() == acquisitionv1.RequestStatus_REQUEST_STATUS_PENDING
	var detail []string
	if series {
		detail = append(detail, style.T("discover.series"))
	} else {
		detail = append(detail, style.T("discover.movie"))
	}
	if s := seasonsText(r); s != "" {
		detail = append(detail, s)
	}
	if userName != "" {
		detail = append(detail, style.T("requests.by", "name", userName))
	}
	if r.HasCreateTime() {
		detail = append(detail, fromNow(r.GetCreateTime().AsTime()))
	}
	open := func() { a.router.Push(titlePath(server, r.GetMediaKind(), r.GetTmdbId())) }
	// Named in the UI's language, as the request keeps the name it was
	// made with.
	name := title.value.GetName()
	if name == "" {
		name = r.GetTitle()
	}
	if name == "" {
		name = fmt.Sprint(r.GetTmdbId())
	}
	ui.Row().Key(r.GetId()).Style(mygostyle.Padding(12, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Start)).Children(func() {
		poster := ui.ButtonBase().Style(mygostyle.Cursor(mygostyle.CursorPointer)).Label(name)
		poster.Children(func() {
			a.artwork(artworkOf(sized(title.value.GetPosterUrl(), 154)), "", nil, 64, 96, false)
		})
		poster.OnClick(func() {
			open()
			a.dirty()
		})
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(4)).Children(func() {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				linkHovered := ui.NewSignal(false)
				link := ui.ButtonBase().Style(mygostyle.Cursor(mygostyle.CursorPointer)).Label(name).OnHover(linkHovered.Set)
				link.Children(func() {
					style.Text(ui.Text(name), style.Type().Headline).Style(
						mygostyle.TextColor(style.Color(colors.TextPrimary)),
						hoverStyle(linkHovered, mygostyle.Underline(true)),
					)
				})
				link.OnClick(func() {
					open()
					a.dirty()
				})
				if r.GetYear() > 0 {
					style.Text(ui.Text(fmt.Sprint(r.GetYear())), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				}
				if s, ok := requestStatuses[r.GetStatus()]; ok {
					bg, fg := s.color(colors)
					style.Text(ui.Text(style.T(s.label)), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(fg), mygostyle.Padding(2, 8), mygostyle.Radius(design.RadiusFull), mygostyle.Background(bg))
				}
			})
			style.Text(ui.Text(strings.Join(detail, " · ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			if r.GetStatus() == acquisitionv1.RequestStatus_REQUEST_STATUS_FAILED && r.GetMessage() != "" {
				style.Text(ui.Text(r.GetMessage()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Wrap(true), mygostyle.Align(mygostyle.Center), mygostyle.Padding(4, 0, 0)).Children(func() {
				id := r.GetId()
				if st.removing == id {
					style.Text(ui.Text(style.T("requests.removeTitle")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
					smallButton(style.T("action.cancel"), false).Key("cancelRemove").OnClick(func() {
						st.removing = ""
						a.dirty()
					})
					smallButton(style.T("requests.remove"), st.busy).Key("confirmRemove").OnClick(func() {
						a.requestAction(server, []string{id}, "remove")
					})
					return
				}
				if admin && pending {
					ui.PrimaryButton(style.T("requests.approve")).Disabled(st.busy).OnClick(func() {
						a.requestAction(server, []string{id}, "approve")
					})
					smallButton(style.T("requests.decline"), st.busy).Key("decline").OnClick(func() {
						a.requestAction(server, []string{id}, "decline")
					})
				}
				if admin && r.GetStatus() == acquisitionv1.RequestStatus_REQUEST_STATUS_FAILED {
					ui.PrimaryButton(style.T("requests.retry")).Disabled(st.busy).OnClick(func() {
						a.requestAction(server, []string{id}, "retry")
					})
				}
				if pending && series && title.value != nil {
					smallButton(style.T("requests.editSeasons"), st.busy).Key("editSeasons").OnClick(func() {
						a.askSeasons(title.value, r)
						a.dirty()
					})
				}
				if admin || pending {
					label := style.T("requests.remove")
					remHovered := ui.NewSignal(false)
					b := ui.ButtonBase().Key("removeLink").Label(label).OnHover(remHovered.Set)
					b.Children(func() {
						style.Text(ui.Text(label), style.Type().Callout).Style(
							mygostyle.FontWeight(600),
							mygostyle.TextColor(style.Color(colors.Danger)),
							hoverStyle(remHovered, mygostyle.Underline(true)),
						)
					})
					b.OnClick(func() {
						st.removing = id
						a.dirty()
					})
				}
			})
		})
	})
}

// artworkOf returns the artwork of an image's address.
func artworkOf(u string) *capiv1.Artwork {
	return capiv1.Artwork_builder{Url: u}.Build()
}

// parseDay parses a date of the form 2006-01-02.
func parseDay(d string) (time.Time, error) {
	return time.Parse(time.DateOnly, d)
}

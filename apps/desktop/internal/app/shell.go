package app

import (
	"context"
	"math"
	goruntime "runtime"
	"unicode"
	"unicode/utf8"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// shell builds the desktop layout: the sidebar beside the page shown.
// It does not collapse: the window's controls would straddle a rail of
// icons as narrow as the web UI's.
func (a *App) shell() {
	c := ui.Current()
	a.places.tv = style.TV()
	if a.places.tv {
		a.tvShell()
		return
	}
	w, _ := windowSize(c)
	a.contentWidth = w - a.sidebarWidth()
	colors := style.Colors()
	vibrancy := c.Vibrancy().Get()
	if vibrancy {
		c.Root().Style(mygostyle.Background(mygostyle.Transparent))
	}
	a.visitPlaces()
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		bar := ui.Column().Style(mygostyle.NoShrink(true), mygostyle.Width(a.sidebarWidth()))
		if !vibrancy {
			bar.Style(mygostyle.Background(style.Color(colors.Sidebar)))
		}
		bar.Children(func() {
			a.sidebar()
			a.sidebarResizer()
		})
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Background(style.Color(colors.Background))).Children(func() {
			a.router.View(func(r *ui.Route) { a.page(r) })
			a.backButton()
		})
	})
}

// sidebarWidths are the widths the sidebar's edge is dragged between.
var sidebarWidths = struct{ min, max float32 }{200, 320}

// sidebarWidth returns the width of the expanded sidebar: the one chosen
// by dragging its edge, else the layout's.
func (a *App) sidebarWidth() float32 {
	if w := a.prefs.SidebarWidth; w > 0 {
		return min(max(w, sidebarWidths.min), sidebarWidths.max)
	}
	return design.DesktopLayout.Sidebar
}

// sidebarResizer builds the right edge of an expanded sidebar, dragged or
// moved with the arrow keys to widen or narrow it within sidebarWidths,
// and double-clicked to return it to the layout's width. The width is
// kept, and shared by the app's sidebar and the settings'.
func (a *App) sidebarResizer() {
	colors := style.Colors()
	hovered := ui.NewSignal(false)
	dragging := ui.NewSignal(a.sidebarResizing)
	edge := ui.Box().Key("sidebar-resizer").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Bottom(0), mygostyle.Right(0), mygostyle.Width(6), mygostyle.Cursor(mygostyle.CursorResizeEW)).Focusable().FocusRing(false).Role(ui.RoleSplitter).
		Label(style.T("nav.resizeSidebar")).OnHover(hovered.Set)
	resize := func(w float32) {
		a.prefs.SidebarWidth = float32(math.Round(float64(min(max(w, sidebarWidths.min), sidebarWidths.max))))
	}
	var dragStartW float32
	var dragged bool
	edge.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Clicks == 2 {
				a.prefs.SidebarWidth = 0
				a.savePreferences()
				a.dirty()
				return
			}
			a.sidebarDragStartX = ev.X
			dragStartW = a.sidebarWidth()
			dragged = false
			a.sidebarResizing = true
			dragging.Set(true)
		case ui.PointerMove:
			if a.sidebarResizing {
				if dx := ev.X - a.sidebarDragStartX; dx != 0 {
					dragged = true
					resize(dragStartW + dx)
				}
			}
		case ui.PointerRelease, ui.PointerCancel:
			if a.sidebarResizing {
				a.sidebarResizing = false
				dragging.Set(false)
				if dragged {
					a.savePreferences()
					a.dirty()
				}
			}
		}
	})
	for key, step := range map[ui.Key]float32{ui.KeyLeft: -10, ui.KeyRight: 10} {
		edge.OnShortcut(0, key, func() {
			resize(a.sidebarWidth() + step)
			a.savePreferences()
			a.dirty()
		})
	}
	edge.Children(func() {
		ui.Show(func() bool { return hovered.Get() || dragging.Get() || edge.Focused() }, func() {
			ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Bottom(0), mygostyle.Right(0), mygostyle.Width(2), mygostyle.Background(style.Color(colors.Accent)))
		})
	})
}

// page builds the page at the router's path.
func (a *App) page(r *ui.Route) {
	a.pagePath = r.Path()
	// A page going away keeps no focus.
	leaving := a.focus.leaving
	a.focus.leaving = r.Path() != a.router.Path()
	defer func() { a.focus.leaving = leaving }()
	switch {
	case r.Match("/home"):
		r.Title(style.T("nav.home"))
		a.home()
	case r.Match("/libraries"):
		r.Title(style.T("nav.libraries"))
		a.librariesPage()
	case r.Match("/search"):
		r.Title(style.T("nav.search"))
		a.search()
	case r.Match("/library/{server}/{id}"):
		a.library(r)
	case r.Match("/hub/{server}/{hub}"):
		a.hubPage(r)
	case r.Match("/item/{server}/{id}"):
		a.details(r, r.Param("server"), r.Param("id"))
	case r.Match("/credits/{server}/{id}"):
		a.creditsPage(r, r.Param("server"), r.Param("id"), false)
	case r.Match("/crew/{server}/{id}"):
		a.creditsPage(r, r.Param("server"), r.Param("id"), true)
	case r.Match("/person/{server}/{id}"):
		a.person(r, r.Param("server"), r.Param("id"))
	case r.Match("/discover"):
		a.discoverPage(r)
	case r.Match("/catalog/{server}/{catalog}"):
		a.catalogPage(r)
	case r.Match("/title/{server}/{kind}/{tmdb}/credits"):
		a.titleCreditsPage(r, false)
	case r.Match("/title/{server}/{kind}/{tmdb}/crew"):
		a.titleCreditsPage(r, true)
	case r.Match("/title/{server}/{kind}/{tmdb}"):
		a.titlePage(r)
	case r.Match("/discover/person/{server}/{tmdb}"):
		a.discoveredPersonPage(r)
	case r.Match("/discover/collection/{server}/{tmdb}"):
		a.collectionPage(r)
	case r.Match("/requests/{server}"):
		a.requestsPage(r)
	case r.Match("/tools/{tool}"):
		a.toolPage(r)
	default:
		a.home()
	}
}

// navItem is an entry of the sidebar.
type navItem struct {
	path, icon, label string
	// tile is the color of a tool's tile, its icon drawn on it.
	tile *mygostyle.Color
}

// navItems returns the top-level destinations, then each server's
// libraries, under the server's name when there are several.
func (a *App) navItems() (top []navItem, sections []navSection) {
	top = []navItem{
		{path: "/search", icon: "search", label: style.T("nav.search")},
		{path: "/home", icon: "home", label: style.T("nav.home")},
	}
	if server, _, _ := a.discovery(); server != "" {
		top = append(top, navItem{path: "/discover", icon: "discover", label: style.T("nav.discover")})
	}
	// The advanced tools pinned, as a place each.
	if pinned := a.pinnedTools(); len(pinned) > 0 {
		sec := navSection{title: style.T("nav.features")}
		for _, s := range pinned {
			sec.items = append(sec.items, navItem{path: toolPath(s.id), icon: s.icon, label: style.T(s.title), tile: &s.color})
		}
		sections = append(sections, sec)
	}
	for _, s := range a.servers {
		libs := a.serverLibraries(s.GetId())
		if len(libs.value.GetLibraries()) == 0 {
			continue
		}
		title := style.T("nav.libraries")
		if len(a.servers) > 1 {
			title = s.GetName()
		}
		sec := navSection{title: title}
		for _, l := range libs.value.GetLibraries() {
			sec.items = append(sec.items, navItem{path: "/library/" + s.GetId() + "/" + l.GetId(), icon: libraryIcon(l.GetKind()), label: libraryName(l)})
		}
		sections = append(sections, sec)
	}
	return top, sections
}

type navSection struct {
	title string
	items []navItem
}

// serverLibraries loads the libraries of the server with id.
func (a *App) serverLibraries(id string) *task[*capiv1.Libraries] {
	t := a.libraries[id]
	if t == nil {
		t = &task[*capiv1.Libraries]{}
		a.libraries[id] = t
	}
	return load(a, t, key("libraries", id, a.generation), func(ctx context.Context) (*capiv1.Libraries, error) {
		m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{ListLibraries: capiv1.ListLibraries_builder{ServerId: id}.Build()}.Build())
		return m.GetLibraries(), err
	})
}

func libraryIcon(k capiv1.LibraryType) string {
	switch k {
	case capiv1.LibraryType_LIBRARY_TYPE_MOVIES, capiv1.LibraryType_LIBRARY_TYPE_JAV:
		return "movies"
	case capiv1.LibraryType_LIBRARY_TYPE_SHOWS:
		return "shows"
	case capiv1.LibraryType_LIBRARY_TYPE_MUSIC, capiv1.LibraryType_LIBRARY_TYPE_MUSIC_VIDEOS:
		return "music"
	case capiv1.LibraryType_LIBRARY_TYPE_HOME_VIDEOS:
		return "homeVideos"
	case capiv1.LibraryType_LIBRARY_TYPE_BOOKS:
		return "books"
	case capiv1.LibraryType_LIBRARY_TYPE_PHOTOS:
		return "photos"
	case capiv1.LibraryType_LIBRARY_TYPE_COLLECTIONS:
		return "collections"
	case capiv1.LibraryType_LIBRARY_TYPE_PLAYLISTS:
		return "playlists"
	}
	return "folder"
}

// libraryName is a library's name: the server creates its libraries of
// collections and playlists named in English, which are named in the UI's
// language while they keep that name.
func libraryName(l *capiv1.Library) string {
	switch {
	case l.GetKind() == capiv1.LibraryType_LIBRARY_TYPE_COLLECTIONS && l.GetName() == "Collections":
		return style.T("library.collections")
	case l.GetKind() == capiv1.LibraryType_LIBRARY_TYPE_PLAYLISTS && l.GetName() == "Playlists":
		return style.T("library.playlists")
	}
	return l.GetName()
}

// curated reports whether a library is one users curate, of collections or
// playlists, which has no hubs.
func curated(k capiv1.LibraryType) bool {
	return k == capiv1.LibraryType_LIBRARY_TYPE_COLLECTIONS || k == capiv1.LibraryType_LIBRARY_TYPE_PLAYLISTS
}

// titleBar builds the band under the window controls, which drags the
// window, with the assistant's button.
func (a *App) titleBar() {
	c := ui.Current()
	bar := c.TitleBar().Get()
	h := max(bar.Height, 28)
	ui.Row().Style(mygostyle.Height(h+style.Layout().Gutter/2), mygostyle.PaddingStart(bar.Left), mygostyle.PaddingEnd(8), mygostyle.Align(mygostyle.Center)).DragWindow().Children(func() {
		ui.Spacer()
		a.assistantButton(nil, 28)
	})
}

// sidebar builds the sidebar.
func (a *App) sidebar() {
	top, sections := a.navItems()
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Label(style.T("nav.navigation")).Children(func() {
		a.titleBar()
		ui.ScrollView().Style(mygostyle.Grow(1)).Children(func() {
			ui.Column().Style(mygostyle.Padding(0, 12, 12), mygostyle.Gap(2)).Children(func() {
				for _, it := range top {
					if it.path == "/search" {
						a.sidebarSearch()
						continue
					}
					a.sidebarRow(it, a.places.current == it.path)
				}
				for _, sec := range sections {
					style.Text(ui.Text(sec.title), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(style.Colors().TextTertiary)), mygostyle.SingleLine(true), mygostyle.Padding(16, 8, 6))
					for _, it := range sec.items {
						a.sidebarRow(it, a.places.current == it.path)
					}
				}
			})
		})
		a.userButton()
	})
}

// sidebarSearch builds the sidebar's search field, in place of Search's
// row, as the web UI's: its search runs on the Search page as Return
// confirms a query, and typing alone does not leave the page (docs/clients.md
// §5.4). ⌘K (Ctrl+K) puts the focus in it.
func (a *App) sidebarSearch() {
	colors := style.Colors()
	s := &a.searchState
	// Its text is the query searched while Search shows, else what was
	// typed since leaving it.
	a.followSearch()
	q := bindString(&s.query)
	ui.Box().Style(mygostyle.Margin(0, 0, 8)).Children(func() {
		f := ui.SearchField(q).Placeholder(style.T("nav.search")).OnSubmit(func() {
			a.confirmSearch()
			a.dirty()
		}).Label(style.T("nav.search")).
			Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(36), mygostyle.Radius(design.RadiusMd), mygostyle.Background(style.Color(colors.Fill)))
		ui.Shortcut(ui.Cmd, ui.KeyK, func() {
			f.Focus()
		})
		ui.Show(func() bool { return q.Get() == "" }, func() {
			keys := "⌘K"
			if goruntime.GOOS != "darwin" {
				keys = "Ctrl+K"
			}
			ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Bottom(0), mygostyle.Right(10), mygostyle.Align(mygostyle.Center)).PassThrough(true).Children(func() {
				style.Text(ui.Text(keys), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)))
			})
		})
	})
}

func (a *App) sidebarRow(it navItem, selected bool) {
	colors := style.Colors()
	attrs := []mygostyle.Attr{
		mygostyle.MinHeight(36),
		mygostyle.Padding(0, 10),
		mygostyle.Gap(10),
		mygostyle.Radius(10),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
	}
	if selected {
		attrs = append(attrs, mygostyle.Background(style.Color(colors.FillSelected)))
	} else {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	row := ui.ButtonBase().Key(it.path).Style(attrs...).Label(it.label)
	row.Children(func() {
		if it.tile != nil {
			toolTile(it.icon, *it.tile, 24)
		} else {
			ui.Icon(style.Icon(it.icon, selected)).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.TextColor(style.Color(colors.TextPrimary)))
		}
		t := style.Text(ui.Text(it.label), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Grow(1))
		if selected {
			t.Style(mygostyle.FontWeight(600))
		}
	})
	row.OnClick(func() {
		a.openPlace(it.path)
		a.dirty()
	})
}

// iconButton builds a borderless button of an icon.
func iconButton(icon, label string) ui.Element {
	colors := style.Colors()
	b := ui.ButtonBase().Style(
		mygostyle.Width(28),
		mygostyle.Height(28),
		mygostyle.Radius(design.RadiusMd),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
	).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(style.Color(colors.TextSecondary)))
	})
	return b
}

// avatar builds a user's avatar, size DIPs wide: the name's initial, quiet
// and the same for everyone.
func avatar(name string, size float32) {
	r, _ := utf8.DecodeRuneInString(name)
	initial := ""
	if r != utf8.RuneError {
		initial = string(unicode.ToUpper(r))
	}
	colors := style.Colors()
	// TODO(mygo 1.0): .Background(style.Color(colors.FillSelected)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.Radius(size/2), mygostyle.Background(style.Color(colors.FillSelected)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(style.Color(colors.TextSecondary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(initial).Style(mygostyle.FontSize(size*0.42), mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextSecondary)))
	})
}

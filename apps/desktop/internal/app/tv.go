package app

import (
	"strings"

	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// tvBarHeight is the height of the TV mode's navigation bar, below which
// the pages that show it start.
const tvBarHeight = 128

// tvTab is a tab of the TV mode's navigation bar.
type tvTab struct{ path, label string }

// tvTabs returns the tabs: Home, Libraries, Discover where a server
// discovers, and Search (docs/tv.md §3).
func (a *App) tvTabs() []tvTab {
	tabs := []tvTab{{"/home", style.T("nav.home")}, {"/libraries", style.T("nav.libraries")}}
	if server, _, _ := a.discovery(); server != "" {
		tabs = append(tabs, tvTab{"/discover", style.T("nav.discover")})
	}
	return append(tabs, tvTab{"/search", style.T("nav.search")})
}

// tvShowsBar reports whether the page at path shows the navigation bar:
// a title's details, a discovered title, a library, a catalog and Search
// hide it (docs/tv.md §3).
func tvShowsBar(path string) bool {
	if path == "/search" {
		return false
	}
	for _, p := range []string{"/item/", "/title/", "/library/", "/catalog/", "/discover/"} {
		if strings.HasPrefix(path, p) {
			return false
		}
	}
	return true
}

// tvShell builds the TV mode's layout (docs/tv.md): the page on the
// screen's whole width, under the navigation bar where it shows it, with
// focus moved by the arrow keys and back going up a level.
func (a *App) tvShell() {
	c := ui.Current()
	colors := style.Colors()
	a.contentWidth, _ = windowSize(c)
	a.visitPlaces()
	a.focusPage()
	a.beginFocus()
	path := a.router.Path()
	bar := tvShowsBar(path)
	// A menu of the page closes as the page builds, as a choice is made.
	menuWasOpen := a.menuOpen()
	page := ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Background(style.Color(colors.Background)))
	a.tvFocusArrows(page)
	// Home's hero reaches the top of the screen, behind the bar.
	if bar && path != "/home" {
		page.Style(mygostyle.Padding(tvBarHeight, 0, 0))
	}
	page.Children(func() {
		a.router.View(func(r *ui.Route) { a.page(r) })
	})
	if bar {
		a.tvBar()
	} else {
		a.userMenuOpen = false
	}
	a.tvKeyboardKeys()
	a.tvBack()
	a.focusKeys(a.menuOpen())
	// Focus returns to the menu's button as the menu closes.
	if menuWasOpen && !a.menuOpen() {
		a.focus.want = a.focus.menuButton
		afterDirty(c, 0)
	}
}

// menuOpen tells whether a menu is open in the TV mode, where focus stays
// within it (docs/tv.md §5).
func (a *App) menuOpen() bool {
	return a.userMenuOpen || a.tvMenuOpen != ""
}

// tvBar builds the navigation bar: the tabs in a pill centered at the
// top, and the user menu's button at the screen's right, over a band of
// the background once the page scrolls.
func (a *App) tvBar() {
	colors := style.Colors()
	path := a.router.Path()
	tabs := a.tvTabs()
	onTab := false
	for _, t := range tabs {
		onTab = onTab || t.path == path
	}
	band := ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Height(tvBarHeight), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Padding(32, style.Layout().Margin, 24)).
		DragWindow()
	a.tvFocusArrows(band)
	if s, ok := a.scrolls["page:"+a.pagePath]; ok && s.Y() > 0 && path != "/home" || path == "/home" && a.scrolledHome() {
		band.Style(mygostyle.Background(style.Color(colors.Background)))
	}
	band.Children(func() {
		a.inRegion(regionTabs, func() {
			pill := ui.Row().Style(mygostyle.Gap(4), mygostyle.Radius(design.RadiusFull)).Material(glass.Blur{Radius: 30}).Label(style.T("nav.navigation"))
			pill.Children(func() {
				ui.Row().Style(mygostyle.Gap(4), mygostyle.Padding(6), mygostyle.Radius(design.RadiusFull), mygostyle.Background(style.Color(colors.SurfaceRaised).Alpha(0.6))).Children(func() {
					for _, t := range tabs {
						a.tvTabButton(t, path, onTab)
					}
				})
			})
			ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(42), mygostyle.Right(style.Layout().Margin), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				a.tvAssistantButton()
				a.tvDots()
			})
		})
	})
}

// scrolledHome reports whether Home has scrolled from its top.
func (a *App) scrolledHome() bool {
	s, ok := a.scrolls["page:/home"]
	return ok && s.Y() > 0
}

// tvTabButton builds a tab: filled while current, white with focus. On a
// tab's own page, focus on another tab opens it in its place; deeper pages
// open a tab only when it is selected, and Search opens only so.
func (a *App) tvTabButton(t tvTab, path string, onTab bool) {
	current := a.places.current == t.path
	b := ui.ButtonBase().Key(t.path).Label(t.label).Selected(current)
	focused := a.tvFocus(b, current)
	pillLook(b, t.label, focused, current)
	b.OnClick(a.act(func() {
		a.openPlace(t.path)
	}))
	if focused && onTab && t.path != path && t.path != "/search" {
		a.replace(t.path)
		a.places.current = t.path
		// Focus stays on the tab rather than going to the page.
		a.focus.location = a.router.Location()
	}
}

// pillLook dresses b as an element of a pill like the tabs: filled while
// current, white with black text with focus.
func pillLook(b ui.Element, label string, focused, current bool) {
	colors := style.Colors()
	b.Style(mygostyle.Padding(10, 28), mygostyle.Radius(design.RadiusFull))
	fg := style.Color(colors.TextSecondary)
	switch {
	case focused:
		b.Style(mygostyle.Background(mygostyle.RGB(255, 255, 255)))
		fg = mygostyle.RGB(0, 0, 0)
	case current:
		b.Style(mygostyle.Background(style.Color(colors.FillSelected)))
		fg = style.Color(colors.TextPrimary)
	}
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.TextColor(fg), mygostyle.SingleLine(true))
	})
}

// tvPill builds a choice in a pill that looks like the tabs, as a
// library's Recommended and All: focus chooses without selecting, and
// focus entering it lands on the current one (docs/tv.md §6.3).
func (a *App) tvPill(labels []string, current *int) {
	colors := style.Colors()
	a.inChoice(func() {
		ui.Row().Style(mygostyle.NoShrink(true), mygostyle.Gap(4), mygostyle.Padding(6), mygostyle.Radius(design.RadiusFull), mygostyle.Background(style.Color(colors.SurfaceRaised).Alpha(0.6))).
			Role(ui.RoleTabList).Children(func() {
			for i, l := range labels {
				b := ui.ButtonBase().Key(i).Label(l).Selected(i == *current)
				focused := a.tvFocus(b, i == *current)
				pillLook(b, l, focused, i == *current)
				b.OnClick(a.act(func() {
					*current = i
				}))
				if focused && i != *current {
					*current = i
				}
			}
		})
	})
}

// tvDots builds the user menu's button: three vertical dots in the tabs'
// glass, as the assistant's button; white with focus, which it shows not
// while its menu is open (docs/tv.md §3, §5).
func (a *App) tvDots() {
	if len(a.servers) == 0 {
		return
	}
	colors := style.Colors()
	name, _ := a.accountName()
	label := style.T("nav.userMenu", "name", name)
	b := ui.ButtonBase().Key("tv-dots").Style(mygostyle.Width(48), mygostyle.Height(48), mygostyle.Radius(design.RadiusFull)).Label(label)
	a.focus.dots = len(a.focus.items)
	focused := a.tvFocus(b, false) && !a.userMenuOpen
	fg := style.Color(colors.TextSecondary)
	if focused {
		b.Style(mygostyle.Background(mygostyle.RGB(255, 255, 255)))
		fg = mygostyle.RGB(0, 0, 0)
	} else {
		b.Material(glass.Blur{Radius: 30})
	}
	b.Children(func() {
		inner := ui.Box().Style(mygostyle.Width(48), mygostyle.Height(48), mygostyle.Radius(design.RadiusFull), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
		if !focused {
			inner.Style(mygostyle.Background(style.Color(colors.SurfaceRaised).Alpha(0.6)))
		}
		inner.Children(func() {
			ui.Icon(style.Icon("moreVertical", false)).Style(mygostyle.Width(26), mygostyle.Height(26), mygostyle.TextColor(fg))
		})
	})
	b.OnClick(a.act(func() {
		a.userMenuOpen = !a.userMenuOpen
	}))
	if a.userMenuOpen {
		a.focus.menuButton = a.focus.dots
	}
	ui.PopoverBase(b, bindBool(&a.userMenuOpen), func(panel ui.Element) {
		a.tvFocusArrows(panel)
		a.inRegion(regionMenu, func() { a.userMenu(panel) })
	})
}

var tvChoicePending = map[string]int{}

// tvChoiceMenu builds a button opening a menu of choices of the app's own
// in the TV mode, as the web UI's (docs/tv.md §5): with icon and label,
// white with focus and filled with color.fill while its menu is open; the
// menu in frosted glass, 320 points wide, its items marking the current
// choice and opening with focus on it. Back closes it, focus returning to
// the button. It returns the choice made, -1 for none.
func (a *App) tvChoiceMenu(key, icon, label string, choices []string, current int) int {
	colors := style.Colors()
	chosen := -1
	if v, ok := tvChoicePending[key]; ok {
		delete(tvChoicePending, key)
		chosen = v
		afterDirty(ui.Current(), 0)
	}
	open := a.tvMenuOpen == key
	b := ui.ButtonBase().Key("menu-"+key).Style(mygostyle.Height(48), mygostyle.Padding(0, 20), mygostyle.Gap(8), mygostyle.Radius(design.RadiusFull), mygostyle.Align(mygostyle.Center)).Label(label)
	at := len(a.focus.items)
	fg := style.Color(colors.TextSecondary)
	switch {
	case a.tvFocus(b, false):
		b.Style(mygostyle.Background(mygostyle.RGB(255, 255, 255)))
		fg = mygostyle.RGB(0, 0, 0)
	case open:
		b.Style(mygostyle.Background(style.Color(colors.Fill)))
		fg = style.Color(colors.TextPrimary)
	}
	b.Children(func() {
		ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(22), mygostyle.Height(22), mygostyle.TextColor(fg))
		style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.TextColor(fg), mygostyle.SingleLine(true))
	})
	b.OnClick(a.act(func() {
		if a.tvMenuOpen == key {
			a.tvMenuOpen = ""
		} else {
			a.tvMenuOpen = key
		}
	}))
	if open {
		a.focus.menuButton = at
	}
	openSig := bindBoolChange(&open, func(v bool) {
		if v {
			a.tvMenuOpen = key
		} else if a.tvMenuOpen == key {
			a.tvMenuOpen = ""
			a.focus.want = a.focus.menuButton
		}
	})
	ui.PopoverBase(b, openSig, func(panel ui.Element) {
		a.tvFocusArrows(panel)
		a.inRegion(regionMenu, func() {
			menuPanel(panel, 320, 0.45, 48, func() {
				for i, choice := range choices {
					it := ui.ButtonBase().Key(i).Style(mygostyle.MinHeight(48), mygostyle.Padding(6, 10), mygostyle.Gap(10), mygostyle.Radius(8), mygostyle.Align(mygostyle.Center)).
						Label(choice).Role(ui.RoleMenuItemRadio).Checked(i == current)
					if i == current && a.focus.want == -1 && a.focus.restore == -1 {
						it.AutoFocus()
					}
					if a.tvFocus(it, i == current) {
						it.Style(mygostyle.Background(style.Color(colors.Fill)))
					}
					it.Children(func() {
						ui.Box().Style(mygostyle.Width(16), mygostyle.NoShrink(true)).Children(func() {
							if i == current {
								ui.Icon(style.Icon("check", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.AccentText)))
							}
						})
						style.Text(ui.Text(choice), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Grow(1))
					})
					it.OnClick(a.act(func() {
						tvChoicePending[key] = i
						a.tvMenuOpen = ""
						a.focus.want = a.focus.menuButton
					}))
				}
			})
		})
	})
	return chosen
}

// tvBack goes up a level with Escape and Backspace (docs/tv.md §4): on a
// tab's page from the page to its tab, the page returning to its top;
// from a tab to Home's; from any deeper page to where it was opened from.
// An open menu closes by itself.
func (a *App) tvBack() {
	handle := a.act(func() {
		if a.menuOpen() {
			// Back closes the menu, focus returning to its button.
			a.userMenuOpen, a.tvMenuOpen = false, ""
			a.focus.want = a.focus.menuButton
			return
		}
		f := &a.focus
		path := a.router.Path()
		if !a.places.isPlace(path) {
			a.goBack()
			return
		}
		if path == "/search" && a.tvSearchBack() {
			// Back from Search's results returns to its keyboard first
			// (docs/tv.md §6.4).
			return
		}
		if path == "/search" {
			// Search, which hides the tabs, returns to where it was opened
			// from, keeping its query and dropping the pending pinyin
			// (docs/tv.md §4, §6.4).
			a.searchState.pinyin = ""
			if a.places.at > 0 {
				a.router.Go(-1)
			} else {
				a.replace("/home")
			}
			return
		}
		at := f.focused()
		if at >= 0 && f.items[at].region == regionTabs {
			if path != "/home" {
				a.openPlace("/home")
			}
			return
		}
		if s, ok := a.scrolls["page:"+a.pagePath]; ok {
			s.ScrollTo(0, 0, ui.Smooth)
		}
		for k, s := range a.scrolls {
			if !strings.HasPrefix(k, "page:") {
				s.ScrollTo(0, 0, ui.Smooth)
			}
		}
		tab := f.currentTab()
		if tab < 0 && path != "/home" {
			// A tab's page without its tab, as Discover with no server
			// discovering, leaves for Home.
			a.replace("/home")
			return
		}
		a.focusTo(tab)
	})
	ui.Shortcut(0, ui.KeyEscape, handle)
	ui.Shortcut(0, ui.KeyBackspace, handle)
}

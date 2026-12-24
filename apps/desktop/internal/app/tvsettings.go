package app

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// tvSettingsView builds the settings in the TV mode (docs/tv.md §6.6):
// the list of their sections, a menu's list or a section in its place,
// with no sidebar, focus moved by the arrows and back going up a level.
func (a *App) tvSettingsView() {
	colors := style.Colors()
	a.visitPlaces()
	a.focusPage()
	a.beginFocus()
	root := ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Background(style.Color(colors.Background)))
	a.tvFocusArrows(root)
	root.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
			return
		}
		cur := ui.Current()
		if !a.tvKeys.open && ev.Key == ui.KeyEnter {
			if f, ok := cur.FocusedTextField(); ok && !f.Expanded {
				field := f
				cur.Post(func() {
					if !a.tvKeys.open {
						a.tvKeys = tvKeyboard{open: true, field: field, original: field.Text, text: field.Text}
						a.dirty()
					}
				})
				return
			}
		}
		if len(a.focus.items) == 0 && !cur.FocusInOverlay() {
			switch ev.Key {
			case ui.KeyDown:
				a.focus.spatialAt++
				a.focus.at = a.focus.spatialAt
			case ui.KeyUp:
				if a.focus.spatialAt > 0 {
					a.focus.spatialAt--
					a.focus.at = a.focus.spatialAt
				}
			}
		}
	})
	root.Children(func() {
		a.router.View(func(r *ui.Route) { a.settings(r) })
	})
	a.tvKeyboardKeys()
	ui.Shortcut(0, ui.KeyEscape, a.act(func() { a.settingsBack() }))
	ui.Shortcut(0, ui.KeyBackspace, a.act(func() { a.settingsBack() }))
	a.focusKeys(false)
}

// tvSettings builds the page of the settings at id in the TV mode: their
// list, a menu's sections, or a section alone.
func (a *App) tvSettings(r *ui.Route, id string) {
	r.Title(style.T("nav.settings"))
	r.Page().Style(mygostyle.Background(style.Color(style.Colors().Background)))
	admin, _ := a.admin()
	key := subpageKey(id, r)
	ui.ScrollView().Key(key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Padding(64, style.Layout().Margin, 48), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxWidth(768), mygostyle.Gap(28)).Children(func() {
				if m, ok := menuOf(id); ok {
					ids := shownSections(m.sections, admin)
					if len(ids) > 1 {
						m.sections = ids
						a.tvMenuList(m)
						return
					}
					id = m.sections[0]
					if len(ids) == 1 {
						id = ids[0]
					}
				}
				if id == "" {
					a.tvSettingsList()
					return
				}
				if sec, ok := sectionOf(id); !ok || sec.admin && !admin {
					id = "devices"
				}
				if offered, known := a.adultOffered(); id == "adult" && known && !offered {
					id = "devices"
				}
				if a.focus.spatialSeed {
					c := ui.Current()
					seed := ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(88), mygostyle.Right(0), mygostyle.Width(288), mygostyle.Height(36)).Focusable().FocusRing(false)
					var cancel func()
					var check func()
					check = func() {
						if !seed.Valid() {
							return
						}
						if seed.Bounds().W == 0 {
							cancel = c.After(16*time.Millisecond, check)
							return
						}
						seed.Focus()
						a.focus.spatialSeed = false
						a.focus.want = -1
						a.dirty()
					}
					cancel = c.After(16*time.Millisecond, check)
					ui.OnCleanup(func() {
						if cancel != nil {
							cancel()
						}
					})
				}
				a.settingsSection(r, id)
				// A server's section names the server chosen beside its
				// title, as the sidebar would.
				if !slices.Contains(settingsGroups[0].entries, id) && id != "account" && id != "about" && a.choosesServer() {
					ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Right(0), mygostyle.Width(280)).Children(func() { a.serverChoice() })
				}
			})
		})
	})
}

// tvSettingsList builds the list of the settings: the account, then the
// sections and menus by group, and signing out.
func (a *App) tvSettingsList() {
	colors := style.Colors()
	style.Text(ui.Text(style.T("nav.settings")), style.Type().Display).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
	a.tvAccountRow()
	a.tvMembers()
	admin, _ := a.admin()
	server := a.chosenServer()
	for _, g := range settingsGroups {
		if g.server && server == nil {
			continue
		}
		title := ""
		if g.title != "" {
			title = style.T(g.title)
		}
		group(cmp.Or(g.title, g.entries[0]), title, "", func(gr *settingsGroup) {
			if g.server && a.choosesServer() {
				gr.block(func() { a.serverChoice() })
			}
			for _, id := range g.entries {
				if m, ok := menuOf(id); ok {
					ids := shownSections(m.sections, admin)
					if len(ids) > 1 {
						a.tvEntryRow(gr, m.id, m.icon, m.color, m.title)
						continue
					}
					if len(ids) == 0 {
						continue
					}
					id = ids[0]
				}
				s, _ := sectionOf(id)
				if s.admin && !admin || !a.entryShown(id) {
					continue
				}
				a.tvEntryRow(gr, s.id, s.icon, s.color, s.title)
			}
		})
	}
	if len(a.servers) > 0 {
		b := ui.ButtonBase().Key("sign-out").Style(mygostyle.Height(52), mygostyle.Radius(14), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Label(style.T("auth.signOut"))
		lit := a.tvFocusLit(b, false)
		if !lit {
			b.Style(mygostyle.Background(style.Color(colors.Surface)))
		}
		fg := style.Color(colors.Danger)
		b.Children(func() {
			style.Text(ui.Text(style.T("auth.signOut")), style.Type().Headline).Style(mygostyle.TextColor(fg))
		})
		b.OnClick(a.act(func() {
			a.signOut()
		}))
	}
}

// tvMenuList builds a menu's list of its sections, under its title and
// the choice of the server, whose they are.
func (a *App) tvMenuList(m settingsMenu) {
	colors := style.Colors()
	ui.Row().Style(mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Children(func() {
		style.Text(ui.Text(style.T(m.title)), style.Type().Display).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1), mygostyle.MinWidth(0))
		if a.choosesServer() {
			ui.Box().Style(mygostyle.Width(280)).Children(func() { a.serverChoice() })
		}
	})
	group(m.id, "", "", func(g *settingsGroup) {
		for _, id := range m.sections {
			s, _ := sectionOf(id)
			a.tvEntryRow(g, s.id, s.icon, s.color, s.title)
		}
	})
}

// tvAccountRow builds the user's card, opening the account's section.
func (a *App) tvAccountRow() {
	colors := style.Colors()
	name, line := a.accountName()
	if a.account != nil {
		line = style.T("auth.mavioAccount")
	}
	b := ui.ButtonBase().Key("account").Style(mygostyle.Padding(16), mygostyle.Gap(16), mygostyle.Radius(14), mygostyle.Align(mygostyle.Center)).Label(name)
	lit := a.tvFocusLit(b, false)
	fg, sub := style.Color(colors.TextPrimary), style.Color(colors.TextSecondary)
	if lit {
		fg, sub = mygostyle.RGB(0, 0, 0), style.Color(design.LightColors.TextSecondary)
	} else {
		b.Style(mygostyle.Background(style.Color(colors.Surface)))
	}
	b.Children(func() {
		avatar(name, 64)
		ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Grow(1)).Children(func() {
			style.Text(ui.Text(name), style.Type().Title3).Style(mygostyle.TextColor(fg), mygostyle.SingleLine(true))
			style.Text(ui.Text(line), style.Type().Callout).Style(mygostyle.TextColor(sub), mygostyle.SingleLine(true))
		})
		ui.Icon(style.Icon("forward", false)).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.NoShrink(true), mygostyle.TextColor(sub))
	})
	b.OnClick(a.act(func() {
		a.router.Push("/settings/account")
	}))
}

// tvEntryRow adds the row of a section or a menu, opening it, white with
// focus and filling the group's row, its corners rounded as the group's
// (docs/tv.md §4).
func (a *App) tvEntryRow(g *settingsGroup, id, icon string, color mygostyle.Color, title string) {
	g.divider()
	colors := style.Colors()
	label := style.T(title)
	b := ui.ButtonBase().Key(id).Style(mygostyle.MinHeight(64), mygostyle.Padding(12, 20), mygostyle.Gap(16), mygostyle.Radius(14), mygostyle.Align(mygostyle.Center)).Label(label)
	lit := a.tvFocusLit(b, false)
	fg, sub := style.Color(colors.TextPrimary), style.Color(colors.TextTertiary)
	if lit {
		fg, sub = mygostyle.RGB(0, 0, 0), style.Color(design.LightColors.TextSecondary)
	}
	b.Children(func() {
		sectionTile(icon, color)
		style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(fg), mygostyle.SingleLine(true), mygostyle.Grow(1))
		ui.Icon(style.Icon("forward", false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.NoShrink(true), mygostyle.TextColor(sub))
	})
	b.OnClick(a.act(func() {
		a.router.Push("/settings/" + id)
	}))
}

// settingsSubpages are the parameters naming a page within a section of
// the settings, as a user or a library.
var settingsSubpages = []string{"user", "library", "remote", "acquisition", "subtitles", "id", "plugin", "catalogs", "conversation"}

// subpageKey returns the key of a section's page, which scrolls on its
// own: the section's ID and its subpage's parameters.
func subpageKey(id string, r *ui.Route) string {
	var b strings.Builder
	b.WriteString(id)
	for _, k := range settingsSubpages {
		b.WriteString("/" + r.Query(k))
	}
	return b.String()
}

// settingsNested are the pages within a page within a section, by the
// page they lie in.
var settingsNested = map[string]map[string]string{"acquisition": {"format": "formats"}}

// settingsDepth returns how deep the location loc lies in the settings:
// their list 0, a menu 1, a section 2, a page within one 3 and a page
// within that 4; any other page -1.
func settingsDepth(loc string) int {
	path, query, _ := strings.Cut(loc, "?")
	if path == "/settings" {
		return 0
	}
	id, ok := strings.CutPrefix(path, "/settings/")
	if !ok {
		return -1
	}
	if _, ok := menuOf(id); ok {
		return 1
	}
	q, _ := url.ParseQuery(query)
	for k, pages := range settingsNested {
		if _, ok := pages[q.Get(k)]; ok {
			return 4
		}
	}
	for _, k := range settingsSubpages {
		if q.Has(k) {
			return 3
		}
	}
	if id == "" {
		return 0
	}
	return 2
}

// settingsParent returns the page the page at loc lies in: a nested page's
// page, a page within a section's section, a section's menu or their list,
// a menu's list. A menu left with one section of those shown to the
// user, an administrator or not, is that section.
func settingsParent(loc string, admin bool) string {
	path, query, _ := strings.Cut(loc, "?")
	q, _ := url.ParseQuery(query)
	switch settingsDepth(loc) {
	case 4:
		for k, pages := range settingsNested {
			if up, ok := pages[q.Get(k)]; ok {
				return path + "?" + url.Values{k: {up}}.Encode()
			}
		}
	case 3:
		for _, k := range settingsSubpages {
			q.Del(k)
		}
		if len(q) > 0 {
			return path + "?" + q.Encode()
		}
		return path
	case 2:
		id := strings.TrimPrefix(path, "/settings/")
		for _, m := range settingsMenus {
			if len(shownSections(m.sections, admin)) > 1 && slices.Contains(m.sections, id) {
				return "/settings/" + m.id
			}
		}
	}
	return "/settings"
}

// settingsBack goes up a level in the settings (docs/tv.md §6.6): to the
// last page before in the history lying above this one, past those beside
// it, as a user's or a format's opened from a list; failing one, to the
// page it lies in, and from their list to the page they were opened from,
// else Home.
func (a *App) settingsBack() {
	p := &a.places
	loc := a.router.Location()
	depth := settingsDepth(loc)
	for k := p.at - 1; k >= 0; k-- {
		if settingsDepth(p.history[k]) < depth {
			a.router.Go(k - p.at)
			return
		}
	}
	if depth == 0 {
		a.replace("/home")
		return
	}
	admin, _ := a.admin()
	a.replace(settingsParent(loc, admin))
}

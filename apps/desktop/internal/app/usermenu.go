package app

import (
	goruntime "runtime"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// userButton builds the foot of the sidebar: the user's avatar, name and
// server or account, which open the user menu.
func (a *App) userButton() {
	if len(a.servers) == 0 {
		return
	}
	colors := style.Colors()
	name, line := a.accountName()
	label := style.T("nav.userMenu", "name", name)
	b := ui.ButtonBase().Style(s.Margin(8, 12, 12), s.Padding(8), s.Gap(10), s.Radius(10), s.Align(s.Center), s.Hover(s.Background(style.Color(colors.Fill)))).Label(label)
	if a.userMenuOpen {
		b.Style(s.Background(style.Color(colors.Fill)))
	}
	b.Children(func() {
		avatar(name, 32)
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			style.Text(ui.Text(name), style.Type().Callout).Style(s.FontWeight(600), s.TextColor(style.Color(colors.TextPrimary)), s.SingleLine(true))
			style.Text(ui.Text(line), style.Type().Caption).Style(s.TextColor(style.Color(colors.TextSecondary)), s.SingleLine(true))
		})
		ui.Icon(style.Icon("selector", false)).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(style.Color(colors.TextTertiary)))
	})
	b.OnClick(func() {
		a.userMenuOpen = !a.userMenuOpen
		a.dirty()
	})
	ui.PopoverBase(b, bindBool(&a.userMenuOpen), func(panel ui.Element) {
		a.userMenu(panel)
	})
}

// userMenu fills the user menu, as the web UI's: who is signed in beside
// the appearance, the settings, the TV mode, managing the account or the
// servers, and signing out. It is a popup of glass, its tint on a column
// of its own over the blur, as an element's background takes the place of
// its material.
func (a *App) userMenu(panel ui.Element) {
	colors := style.Colors()
	// On the television, wider for the larger type and in frosted glass,
	// so that the artwork behind shows through (docs/tv.md §5).
	tv := style.TV()
	width, blur, tint := float32(300), float32(24), float32(0.9)
	if tv {
		width, blur, tint = 400, 48, 0.45
	}
	menuPanel(panel, width, tint, blur, func() {
		name, line := a.accountName()
		kind := style.T("auth.standaloneUser", "server", line)
		if a.account != nil {
			kind = style.T("auth.mavioAccount")
		}
		ui.Row().Style(s.Padding(8, 10), s.Gap(12), s.Align(s.Center)).Children(func() {
			avatar(name, 36)
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				style.Text(ui.Text(name), style.Type().Headline).Style(s.TextColor(style.Color(colors.TextPrimary)), s.SingleLine(true))
				style.Text(ui.Text(kind), style.Type().Footnote).Style(s.TextColor(style.Color(colors.TextSecondary)), s.SingleLine(true))
			})
			a.themeSwitch()
		})
		a.switchMenu()
		menuSeparator()
		settings, tvKeys := "⌘,", "⌃⌘T"
		if goruntime.GOOS != "darwin" {
			settings, tvKeys = "Ctrl+,", "Shift+F11"
		}
		// A remote cannot press a shortcut.
		if tv {
			settings, tvKeys = "", ""
		}
		a.menuItem("settings", style.T("nav.settings"), settings, tv, func() {
			a.userMenuOpen = false
			a.router.Push("/settings")
		})
		icon, text := "television", style.T("menu.tvMode")
		if tv {
			icon, text = "sidebar", style.T("menu.standardMode")
		}
		a.menuItem(icon, text, tvKeys, false, func() {
			a.userMenuOpen = false
			a.setTV(!tv)
		})
		if tv && a.opts.ToggleFullScreen != nil {
			icon, text := "fullScreen", style.T("menu.fullScreen")
			if a.opts.IsFullScreen != nil && a.opts.IsFullScreen() {
				icon, text = "exitFullScreen", style.T("menu.exitFullScreen")
			}
			a.menuItem(icon, text, "", false, func() {
				a.userMenuOpen = false
				a.opts.ToggleFullScreen()
			})
		}
		if a.account != nil {
			if a.opts.OpenURL != nil && !tv {
				a.menuItem("external", style.T("menu.manageAccount"), "", false, func() {
					a.userMenuOpen = false
					_ = a.opts.OpenURL(a.mavioDevSite() + "/account")
				})
			}
		} else {
			a.menuItem("server", style.T("menu.manageServers"), "", false, func() {
				a.userMenuOpen = false
				a.router.Push("/settings/account")
			})
		}
		menuSeparator()
		a.menuItem("signOut", style.T("auth.signOut"), "", false, func() {
			a.userMenuOpen = false
			a.signOut()
		})
	})
}

// themeSwitch builds the appearance's choice beside the account's name:
// the system's, light or dark, each a round icon.
func (a *App) themeSwitch() {
	colors := style.Colors()
	ui.Row().Style(s.NoShrink(true), s.Gap(2), s.Padding(2), s.Radius(design.RadiusFull), s.Background(style.Color(colors.Fill))).
		Label(style.T("settings.appearance")).Children(func() {
		for _, it := range []struct {
			appearance Appearance
			icon, key  string
		}{
			{AppearanceSystem, "appearance", "settings.system"},
			{AppearanceLight, "lightMode", "settings.light"},
			{AppearanceDark, "darkMode", "settings.dark"},
		} {
			chosen := a.Appearance() == it.appearance
			label := style.T(it.key)
			sz := float32(28)
			if style.TV() {
				sz = 36
			}
			b := ui.ButtonBase().Style(s.Width(sz), s.Height(sz), s.Radius(design.RadiusFull), s.Align(s.Center), s.Justify(s.Center)).Label(label).Tooltip(label).Selected(chosen)
			if a.tvFocus(b, chosen) {
				b.Style(s.Background(s.RGB(255, 255, 255)))
				b.Children(func() {
					ui.Icon(style.Icon(it.icon, false)).Style(s.Width(16), s.Height(16), s.TextColor(s.RGB(0, 0, 0)))
				})
				b.OnClick(func() {
					a.setAppearance(it.appearance)
					a.dirty()
				})
				continue
			}
			if chosen {
				l1 := design.ElevationLevel1
				b.Style(s.Background(style.Color(colors.SurfaceRaised)), s.Shadow(s.BoxShadow{X: l1.X, Y: l1.Y, Blur: l1.Blur, Spread: l1.Spread, Color: style.Color(l1.Color)}))
				b.Children(func() {
					ui.Icon(style.Icon(it.icon, false)).Style(s.Width(16), s.Height(16), s.TextColor(style.Color(colors.TextPrimary)))
				})
			} else {
				hovered := ui.NewSignal(false)
				b.OnHover(hovered.Set)
				b.Children(func() {
					ui.Icon(style.Icon(it.icon, false)).Style(s.Width(16), s.Height(16), s.TextColor(style.Color(colors.TextSecondary)), hoverStyle(hovered, s.TextColor(style.Color(colors.TextPrimary))))
				})
			}
			b.OnClick(func() {
				a.setAppearance(it.appearance)
				a.dirty()
			})
		}
	})
}

// menuPanel lays out a menu of the app's own in panel, a popup of glass
// width points wide blurred by blur, its tint at tint on a column of its
// own over the blur, as an element's background takes the place of its
// material; fill builds its items.
func menuPanel(panel ui.Element, width, tint, blur float32, fill func()) {
	colors := style.Colors()
	shadow := design.ElevationLevel3
	panel.Style(s.Margin(8, 0, 0, 0), s.Width(width), s.Radius(14), s.Align(s.Stretch),
		s.Shadow(s.BoxShadow{X: shadow.X, Y: shadow.Y, Blur: shadow.Blur, Spread: shadow.Spread, Color: style.Color(shadow.Color)})).Material(glass.Blur{Radius: blur})
	ui.Column().Style(s.Radius(14), s.Background(style.Color(colors.SurfaceOverlay).Alpha(tint)), s.BorderWidth(1), s.BorderColor(style.Color(colors.Border)), s.Padding(6), s.Align(s.Stretch)).Children(fill)
}

// menuItem builds an item of a menu of the app's own, as the web UI's:
// its icon, its text and the keys of its shortcut, highlighted as it is
// hovered, or on the television as it has focus, which the menu opens
// with on its first item.
func (a *App) menuItem(icon, text, shortcut string, first bool, onClick func()) {
	colors := style.Colors()
	b := ui.ButtonBase().Key(icon).Style(s.MinHeight(28), s.Padding(4, 8), s.Gap(8), s.Radius(6), s.Align(s.Center), s.Hover(s.Background(style.Color(colors.Fill)))).Label(text)
	if first {
		b.AutoFocus()
	}
	if a.tvFocus(b, false) {
		b.Style(s.Background(style.Color(colors.Fill)))
	}
	b.Children(func() {
		ui.Icon(style.Icon(icon, false)).Style(s.Width(18), s.Height(18), s.NoShrink(true), s.TextColor(style.Color(colors.TextSecondary)))
		style.Text(ui.Text(text), style.Type().Body).Style(s.TextColor(style.Color(colors.TextPrimary)), s.SingleLine(true), s.Grow(1))
		if shortcut != "" {
			style.Text(ui.Text(shortcut), style.Type().Footnote).Style(s.TextColor(style.Color(colors.TextTertiary)))
		}
	})
	b.OnClick(func() {
		onClick()
		a.dirty()
	})
}

// menuSeparator builds the line between a menu's groups.
func menuSeparator() {
	ui.Box().Style(s.Height(1), s.Margin(4, 10), s.Background(style.Color(style.Colors().Border)))
}

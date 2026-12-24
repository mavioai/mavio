package app

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1/sessionv1connect"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1/userv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// userService returns the UserService client of the server with id.
func (a *App) userService(id string) userv1connect.UserServiceClient {
	return userv1connect.NewUserServiceClient(a.connectHTTP(), serverURL(id))
}

// sessionService returns the SessionService client of the server with id.
func (a *App) sessionService(id string) sessionv1connect.SessionServiceClient {
	return sessionv1connect.NewSessionServiceClient(a.connectHTTP(), serverURL(id))
}

// settingsSection is a section of the settings, as the web UI's.
type settingsSection struct {
	id, icon string
	color    mygostyle.Color
	title    string // its string's key
	// admin marks a section of the server's administrators.
	admin bool
	// tool marks an advanced tool, which chooses its servers itself.
	tool bool
}

var settingsSections = []settingsSection{
	{id: "overview", icon: "server", color: mygostyle.RGB(0x8E, 0x8E, 0x93), title: "settings.overview", admin: true},
	{id: "general", icon: "settings", color: mygostyle.RGB(0x8E, 0x8E, 0x93), title: "settings.general", admin: true},
	{id: "users", icon: "users", color: mygostyle.RGB(0xFF, 0x95, 0x00), title: "settings.users", admin: true},
	{id: "api-keys", icon: "lock", color: mygostyle.RGB(0x63, 0x63, 0x66), title: "settings.apiKeys", admin: true},
	{id: "ai", icon: "key", color: mygostyle.RGB(0xBF, 0x5A, 0xF2), title: "settings.ai", admin: true},
	{id: "plugins", icon: "plugins", color: mygostyle.RGB(0xAF, 0x52, 0xDE), title: "settings.plugins", admin: true},
	{id: "proxies", icon: "network", color: mygostyle.RGB(0x30, 0xB0, 0xC7), title: "settings.proxies", admin: true},
	{id: "libraries", icon: "folder", color: mygostyle.RGB(0x00, 0x7A, 0xFF), title: "settings.libraries", admin: true},
	{id: "storage", icon: "server", color: mygostyle.RGB(0x30, 0xB0, 0xC7), title: "settings.storage", admin: true},
	{id: "acquisition", icon: "downloads", color: mygostyle.RGB(0x34, 0xC7, 0x59), title: "settings.acquisition", admin: true},
	{id: "wanted", icon: "pending", color: mygostyle.RGB(0xFF, 0x3B, 0x30), title: "settings.wanted", admin: true},
	{id: "downloads", icon: "downloads", color: mygostyle.RGB(0x34, 0xC7, 0x59), title: "settings.downloads", admin: true},
	{id: "subtitles", icon: "subtitles", color: mygostyle.RGB(0xFF, 0x95, 0x00), title: "settings.subtitles", admin: true},
	{id: "transcoding", icon: "quality", color: mygostyle.RGB(0xFF, 0x2D, 0x55), title: "settings.transcoding", admin: true},
	{id: "activity", icon: "activity", color: mygostyle.RGB(0xFF, 0x2D, 0x55), title: "settings.activity", admin: true},
	{id: "tasks", icon: "pending", color: mygostyle.RGB(0x58, 0x56, 0xD6), title: "settings.tasks", admin: true},
	{id: "issues", icon: "error", color: mygostyle.RGB(0xFF, 0x95, 0x00), title: "settings.issues"},
	{id: "backups", icon: "folder", color: mygostyle.RGB(0x58, 0x56, 0xD6), title: "settings.backups", admin: true},
	{id: "logs", icon: "info", color: mygostyle.RGB(0x8E, 0x8E, 0x93), title: "settings.logs", admin: true},
	{id: "appearance", icon: "appearance", color: mygostyle.RGB(0x5E, 0x5C, 0xE6), title: "settings.appearance"},
	{id: "playback", icon: "play", color: mygostyle.RGB(0xFF, 0x3B, 0x30), title: "settings.playback"},
	{id: "assistant", icon: "microphone", color: mygostyle.RGB(0xFF, 0x2D, 0x55), title: "assistant.title"},
	{id: "account", icon: "profile", color: mygostyle.RGB(0xFF, 0x95, 0x00), title: "settings.account"},
	{id: "devices", icon: "devices", color: mygostyle.RGB(0x32, 0xAD, 0xE6), title: "settings.devices"},
	{id: "adult", icon: "lock", color: mygostyle.RGB(0xFF, 0x3B, 0x30), title: "settings.adult"},
	{id: "about", icon: "info", color: mygostyle.RGB(0x8E, 0x8E, 0x93), title: "settings.about"},
}

func sectionOf(id string) (settingsSection, bool) {
	all := slices.Concat(tools, settingsSections)
	i := slices.IndexFunc(all, func(s settingsSection) bool { return s.id == id })
	if i < 0 {
		return settingsSection{}, false
	}
	return all[i], true
}

// settingsMenu is a menu of the server's settings, holding the sections
// of one concern: a group of the sidebar, a second level on the
// television.
type settingsMenu struct {
	id, icon string
	color    mygostyle.Color
	title    string
	sections []string
}

var settingsMenus = []settingsMenu{
	{id: "media", icon: "movies", color: mygostyle.RGB(0xFF, 0x9F, 0x0A), title: "settings.mediaMenu", sections: []string{"libraries", "storage", "transcoding"}},
	{id: "acquiring", icon: "cloud", color: mygostyle.RGB(0x30, 0xD1, 0x58), title: "settings.acquisitionMenu", sections: []string{"acquisition", "wanted", "downloads", "subtitles"}},
	{id: "maintenance", icon: "admin", color: mygostyle.RGB(0x8E, 0x8E, 0x93), title: "settings.maintenanceMenu", sections: []string{"activity", "issues", "tasks", "logs", "backups", "api-keys"}},
}

// settingsGroups are the sidebar's groups: this device's sections, then
// the server's, in the order a server is set up and kept, with its menus.
var settingsGroups = []struct {
	title   string
	entries []string
	server  bool
}{
	{"settings.thisDevice", []string{"appearance", "playback", "assistant"}, false},
	{"settings.serverGroup", []string{"overview", "general", "users", "devices", "adult", "media", "acquiring", "ai", "plugins", "proxies", "maintenance"}, true},
	// About, last, in a group of its own, as the other apps'.
	{"settings.about", []string{"about"}, false},
}

func menuOf(id string) (settingsMenu, bool) {
	i := slices.IndexFunc(settingsMenus, func(m settingsMenu) bool { return m.id == id })
	if i < 0 {
		return settingsMenu{}, false
	}
	return settingsMenus[i], true
}

// shownSections returns the sections of ids shown to the user, an
// administrator or not. A menu left with one is that section, and one
// left with none is not shown, as on the web UI.
func shownSections(ids []string, admin bool) []string {
	var out []string
	for _, id := range ids {
		if s, _ := sectionOf(id); !s.admin || admin {
			out = append(out, id)
		}
	}
	return out
}

// admin reports whether the user administers the server chosen; known
// tells whether that is known yet.
func (a *App) admin() (admin, known bool) {
	s := a.chosenServer()
	if s == nil {
		return false, true
	}
	t := a.currentUser(s.GetId())
	return t.value.GetAdmin(), t.loaded
}

// settingsState is the state of the settings.
type settingsState struct {
	// server is the ID of the server whose settings are shown.
	server string
	// users are the user signed in to each server.
	users map[string]*task[*userv1.User]
	admin adminState
	// assistant is this device's Assistant section.
	assistant assistantPrefsState
	// adult is the Adult Content section.
	adult adultState
	// indexers is the indexer search.
	indexers indexerSearchState
	// subtitleLookLoading tells that the Subtitle Appearance section
	// asked for the account's look.
	subtitleLookLoading bool
	// subtitleLookMore tells that the subtitles' font, colors, edge and
	// background show.
	subtitleLookMore bool
	// subtitleScope is the devices the user picked for the look to apply
	// to, until the looks say it themselves.
	subtitleScope *subtitleScope
	// about is the About section.
	about aboutState

	languages languagesForm
	sessions  task[[]*sessionv1.Session]
	reload    int // counts the sessions' changes
	revoking  string
	// remote is the control of a device.
	remote    remoteState
	err       error // of the last change
	copied    string
	code      string // the Quick Connect code typed
	authorize struct {
		busy, done bool
		err        error
	}
}

// languagesForm is the form of the user's languages and when subtitles
// show, as loaded and as edited.
type languagesForm struct {
	key                         string // the user it was loaded for
	audio, subtitles, secondary []string
	mode                        userv1.SubtitleMode
	saving                      bool
	err                         error
	playDefaultAudioTrack       bool
}

// chosenServer returns the server whose settings are shown: the one chosen,
// else the first.
func (a *App) chosenServer() *capiv1.ServerRecord {
	chosen := cmpOr(a.itemServer, a.settingsState.server)
	for _, s := range a.servers {
		if s.GetId() == chosen {
			return s
		}
	}
	if len(a.servers) > 0 {
		return a.servers[0]
	}
	return nil
}

// settings builds the settings, in a window of their own layout: the
// sidebar of the sections beside the section shown.
func (a *App) settings(r *ui.Route) {
	// The settings are a layout: the sidebar stays as the section beside
	// it changes, which alone fades in.
	c := ui.Current()
	r.Match("/settings/{section...}")
	id := strings.SplitN(r.Param("section"), "/", 2)[0]
	if style.TV() {
		a.tvSettings(r, id)
		return
	}
	if id == "" {
		// A section, so that going to another fades it in rather than
		// sliding in as a page deeper.
		a.instantPage = true
		a.replace("/settings/appearance")
		id = "appearance"
	}
	if m, ok := menuOf(id); ok {
		id = m.sections[0]
	}
	sec, ok := sectionOf(id)
	if !ok {
		id = "appearance"
	}
	// The tools are an administrator's.
	if admins, known := a.adminServers(); sec.tool && known && len(admins) == 0 {
		id = "appearance"
	}
	// A server the user does not administer has no administration.
	if admin, known := a.admin(); sec.admin && known && !admin {
		id = "devices"
	}
	// Adult Content is there only while the server offers it.
	if offered, known := a.adultOffered(); id == "adult" && known && !offered {
		id = "devices"
	}
	r.Title(style.T("nav.settings"))
	colors := style.Colors()
	vibrancy := c.Vibrancy().Get()
	if vibrancy {
		c.Root().Style(mygostyle.Background(mygostyle.Transparent))
	}
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		bar := ui.Column().Style(mygostyle.NoShrink(true), mygostyle.Width(a.sidebarWidth()))
		if !vibrancy {
			bar.Style(mygostyle.Background(style.Color(colors.Sidebar)))
		}
		bar.Children(func() {
			a.settingsSidebar(id)
			a.sidebarResizer()
		})
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Background(style.Color(colors.Background))).Children(func() {
			top := max(c.TitleBar().Get().Height, 12)
			r.View(func(r *ui.Route) {
				r.Page().Style(mygostyle.Background(style.Color(colors.Background)))
				ui.ScrollView().Key(subpageKey(id, r)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
					ui.Column().Style(mygostyle.Padding(top+28, 56, 40), mygostyle.Align(mygostyle.Center)).Children(func() {
						ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxWidth(900), mygostyle.Gap(28)).Children(func() { a.settingsSection(r, id) })
					})
				})
			})
			// The band under the title bar drags the window, and zooms it
			// when double-clicked, as the home screen's.
			ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Height(top+16)).DragWindow()
		})
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		a.router.Push("/home")
		a.dirty()
	})
}

func (a *App) settingsSidebar(current string) {
	c := ui.Current()
	colors := style.Colors()
	top := max(c.TitleBar().Get().Height, 12)
	// The title stays under the window's buttons; what follows it scrolls.
	ui.Column().Style(mygostyle.Padding(top+8, 16, 12), mygostyle.NoShrink(true)).DragWindow().Children(func() {
		ui.Box().Style(mygostyle.Height(4), mygostyle.Width(mygostyle.Fill))
		homeHovered := ui.NewSignal(false)
		home := ui.ButtonBase().Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center), mygostyle.Margin(0, 0, 10)).Label(style.T("nav.home")).OnHover(homeHovered.Set)
		home.Children(func() {
			ui.Icon(style.Icon("back", false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(style.Color(colors.AccentText)))
			style.Text(ui.Text(style.T("nav.home")), style.Type().Body).Style(
				mygostyle.TextColor(style.Color(colors.AccentText)),
				hoverStyle(homeHovered, mygostyle.Underline(true)),
			)
		})
		home.OnClick(func() {
			a.router.Push("/home")
			a.dirty()
		})
		style.Text(ui.Text(style.T("nav.settings")), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Padding(0, 4))
	})
	ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.MinHeight(0)).Children(func() {
		ui.Column().Style(mygostyle.Padding(12, 16, 20), mygostyle.Gap(16)).Children(func() {
			a.accountCard(current == "account")
			server := a.chosenServer()
			admin, _ := a.admin()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if admins, _ := a.adminServers(); len(admins) > 0 {
				ui.Column().Key("tools").Style(mygostyle.Gap(2)).Children(func() {
					sidebarHeading(style.T("settings.advancedGroup"))
					for _, s := range tools {
						a.toolLink(s, s.id == current)
					}
				})
			}
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, g := range settingsGroups {
				if g.server && server == nil {
					continue
				}
				// The menus are flat on the desktop: their sections are listed
				// in the server's group, in their place.
				var sections []string
				for _, id := range g.entries {
					if m, ok := menuOf(id); ok {
						sections = append(sections, shownSections(m.sections, admin)...)
						continue
					}
					if a.entryShown(id) {
						sections = append(sections, shownSections([]string{id}, admin)...)
					}
				}
				ui.Column().Key(cmp.Or(g.title, g.entries[0])).Style(mygostyle.Gap(2)).Children(func() {
					if g.title != "" {
						sidebarHeading(style.T(g.title))
					}
					if g.server && a.choosesServer() {
						a.serverChoice()
					}
					for _, id := range sections {
						s, _ := sectionOf(id)
						a.sidebarLink(s, s.id == current)
					}
				})
			}
		})
	})
}

// sidebarHeading builds the heading of a group in the sidebar.
func sidebarHeading(title string) {
	style.Text(ui.Text(title), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(style.Colors().TextTertiary)), mygostyle.Padding(0, 8, 4))
}

// choosesServer reports whether the settings choose the server whose
// they are: with a Mavio account, as the web UI's, even for one server; a
// standalone server's user is signed in to one.
func (a *App) choosesServer() bool { return a.account != nil && len(a.servers) > 0 }

// serverChoice builds the choice of the server whose settings are shown,
// in the sidebar as wide and tall as its rows.
func (a *App) serverChoice() {
	names := make([]string, len(a.servers))
	for i, s := range a.servers {
		names[i] = s.GetName()
	}
	chosen := a.chosenServer().GetName()
	selectOf(&chosen, names, func(v string) {
		if i := slices.Index(names, v); i >= 0 {
			a.settingsState.server = a.servers[i].GetId()
			a.dirty()
		}
	}).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(40), mygostyle.Radius(10), mygostyle.Margin(0, 0, 6)).Label(style.T("settings.serverChoice"))
}

// sidebarLink builds a section's link in the sidebar.
func (a *App) sidebarLink(s settingsSection, selected bool) {
	colors := style.Colors()
	attrs := []mygostyle.Attr{
		mygostyle.Height(40),
		mygostyle.Padding(0, 8),
		mygostyle.Gap(12),
		mygostyle.Radius(10),
		mygostyle.Align(mygostyle.Center),
	}
	if selected {
		attrs = append(attrs, mygostyle.Background(style.Color(colors.FillSelected)))
	} else {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b := ui.ButtonBase().Key(s.id).Style(attrs...).Label(style.T(s.title)).Selected(selected)
	b.Children(func() {
		sectionTile(s.icon, s.color)
		style.Text(ui.Text(style.T(s.title)), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Grow(1))
	})
	b.OnClick(func() {
		if !selected {
			a.replace("/settings/" + s.id)
			a.dirty()
		}
	})
}

// sectionTile builds a section's icon on its colored tile.
func sectionTile(icon string, color mygostyle.Color) {
	ui.Box().Style(mygostyle.Width(28), mygostyle.Height(28), mygostyle.NoShrink(true), mygostyle.Radius(7), mygostyle.Background(color), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		ui.Icon(style.Icon(icon, true)).Style(mygostyle.Width(17), mygostyle.Height(17), mygostyle.TextColor(mygostyle.RGB(255, 255, 255)))
	})
}

// accountName returns the name of the account signed in, and the line
// under it: how many servers it has, or the server of a standalone user.
func (a *App) accountName() (name, line string) {
	if a.account != nil {
		return a.account.GetName(), style.T("menu.serverCount", "count", len(a.servers))
	}
	if len(a.servers) > 0 {
		return a.servers[0].GetUserName(), a.servers[0].GetName()
	}
	return "", ""
}

// accountCard builds the user's card, opening the account's section.
func (a *App) accountCard(active bool) {
	c := ui.Current()
	colors := style.Colors()
	name, line := a.accountName()
	if a.account != nil {
		line = style.T("auth.mavioAccount")
	}
	rest, hovered := style.Color(colors.Surface), style.Color(colors.Fill).Over(style.Color(colors.Surface))
	if c.Vibrancy().Get() {
		rest, hovered = mygostyle.Transparent, style.Color(colors.Fill)
	}
	attrs := []mygostyle.Attr{
		mygostyle.Padding(12),
		mygostyle.Gap(12),
		mygostyle.Radius(14),
		mygostyle.Align(mygostyle.Center),
	}
	if active {
		attrs = append(attrs, mygostyle.Background(style.Color(colors.FillSelected)))
	} else {
		attrs = append(attrs, mygostyle.Background(rest), mygostyle.Hover(mygostyle.Background(hovered)))
	}
	b := ui.ButtonBase().Style(attrs...).Label(name).Selected(active)
	b.Children(func() {
		avatar(name, 44)
		ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Grow(1)).Children(func() {
			style.Text(ui.Text(name), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
			style.Text(ui.Text(line), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
		})
	})
	b.OnClick(func() {
		if !active {
			a.replace("/settings/account")
			a.dirty()
		}
	})
}

// settingsSection builds the section with id.
func (a *App) settingsSection(r *ui.Route, id string) {
	switch id {
	case "appearance":
		a.appearanceSection()
	case "playback":
		a.playbackSection()
	case "assistant":
		a.assistantPrefs()
	case "indexer-search":
		a.indexerSearch()
	case "account":
		a.accountSection()
	case "devices":
		a.devicesSection()
	case "adult":
		a.adultSection()
	case "overview":
		a.overviewSection()
	case "general":
		a.generalSection()
	case "users":
		a.usersSection(r)
	case "api-keys":
		a.apiKeysSection()
	case "transcoding":
		a.transcodingSection()
	case "ai":
		a.aiSection(r)
	case "plugins":
		a.pluginsSection(r)
	case "proxies":
		a.proxiesSection()
	case "libraries":
		a.librariesSection(r)
	case "storage":
		a.storageSection(r)
	case "acquisition":
		a.acquisitionSection(r)
	case "wanted":
		a.wantedSection()
	case "downloads":
		a.downloadsSection()
	case "subtitles":
		a.subtitlesSection(r)
	case "activity":
		a.activitySection()
	case "tasks":
		a.tasksSection()
	case "logs":
		a.logsSection()
	case "issues":
		a.issuesSection()
	case "backups":
		a.backupsSection()
	case "about":
		a.aboutSection()
	}
}

// sectionHeader builds a section's title and the line under it.
func sectionHeader(title, message string) {
	colors := style.Colors()
	ui.Column().Style(mygostyle.Gap(4)).Children(func() {
		// TODO(mygo 1.0): .TextColor(style.Color(colors.TextPrimary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		style.Text(ui.Text(title), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
		if message != "" {
			// TODO(mygo 1.0): .TextColor(style.Color(colors.TextSecondary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			style.Text(ui.Text(message), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		}
	})
}

// settingsGroup is a group of rows on a surface, as the web UI's Group.
type settingsGroup struct {
	c    *ui.Context
	rows int
}

// group builds a group, with a title over it and a footer under it, of
// the rows fn adds.
func group(key, title, footer string, fn func(g *settingsGroup)) {
	groupWith(key, title, nil, footer, fn)
}

// groupWith is group with a control at the end of its title, such as a
// filter of its rows.
func groupWith(key, title string, control func(), footer string, fn func(g *settingsGroup)) {
	c := ui.Current()
	colors := style.Colors()
	ui.Column().Key(key).Style(mygostyle.Gap(8)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if title != "" || control != nil {
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 4)).Children(func() {
				// TODO(mygo 1.0): .TextColor(style.Color(colors.TextPrimary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				style.Text(ui.Text(title), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1))
				if control != nil {
					control()
				}
			})
		}
		// TODO(mygo 1.0): .Background(style.Color(colors.Surface)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(mygostyle.Radius(14), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(colors.Surface))).Children(func() {
			fn(&settingsGroup{c: c})
		})
		if footer != "" {
			// TODO(mygo 1.0): .TextColor(style.Color(colors.TextSecondary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			style.Text(ui.Text(footer), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(0, 4))
		}
	})
}

// divider separates a row from the one before it.
func (g *settingsGroup) divider() {
	if g.rows > 0 {
		ui.Box().Style(mygostyle.Height(1), mygostyle.Margin(0, 0, 0, 16), mygostyle.Background(style.Color(style.Colors().Border)))
	}
	g.rows++
}

// row adds a row of a label, the line under it, what leads it and its
// control.
func (g *settingsGroup) row(label, detail string, leading, control func()) {
	g.divider()
	colors := style.Colors()
	ui.Row().Key(g.rows).Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		if leading != nil {
			leading()
		}
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			if detail != "" {
				style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
			}
		})
		if control != nil {
			control()
		}
	})
}

// switchRow adds a row of a switch, which a click anywhere on the row
// toggles. When onChange is given, it runs after *on changes.
func (g *settingsGroup) switchRow(label, detail string, on *bool, onChange ...func(bool)) {
	g.switchRowOf(label, detail, on, false, onChange...)
}

// switchRowOf is switchRow, its switch disabled when disabled.
func (g *settingsGroup) switchRowOf(label, detail string, on *bool, disabled bool, onChange ...func(bool)) {
	g.divider()
	var cb func(bool)
	if len(onChange) > 0 {
		cb = onChange[0]
	}
	sig := bindBoolChange(on, cb)
	b := ui.ButtonBase().Key(g.rows).Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Label(label).Disabled(disabled)
	fg, sub := rowColors(b)
	b.Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(fg))
			if detail != "" {
				style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(sub))
			}
		})
		ui.Switch(sig, "").Label(label).Disabled(disabled)
	})
	b.OnClick(func() {
		if !disabled {
			sig.Set(!sig.Peek())
		}
	})
}

// link adds a row of a page's link, or of what is listed when it opens
// nothing: its tile when icon is set, its label and the line under it.
func (g *settingsGroup) link(key, icon string, color mygostyle.Color, label, detail string, opens bool, onClick ...func()) ui.Element {
	return g.linkBelow(key, icon, color, label, detail, opens, nil, onClick...)
}

// linkBelow is link with below, if any, built under the row's detail.
func (g *settingsGroup) linkBelow(key, icon string, color mygostyle.Color, label, detail string, opens bool, below func(), onClick ...func()) ui.Element {
	g.divider()
	colors := style.Colors()
	dirty := currentDirty()
	attrs := []mygostyle.Attr{
		mygostyle.MinHeight(52),
		mygostyle.Padding(10, 16),
		mygostyle.Gap(12),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Start),
	}
	if opens && !style.TV() {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(label).Disabled(!opens)
	fg, sub := style.Color(colors.TextPrimary), style.Color(colors.TextSecondary)
	if opens {
		fg, sub = rowColors(b)
	}
	b.Children(func() {
		if icon != "" {
			sectionTile(icon, color)
		}
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(fg), mygostyle.MaxLines(1))
			if detail != "" {
				style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(sub))
			}
			if below != nil {
				below()
			}
		})
		if opens {
			ui.Icon(style.Icon("forward", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true), mygostyle.TextColor(sub))
		}
	})
	if opens && len(onClick) > 0 && onClick[0] != nil {
		fn := onClick[0]
		b.OnClick(func() {
			fn()
			dirty()
		})
	}
	return b
}

// rowColors returns the colors of a row's text and the line under it: in
// the TV mode a row with focus turns white, its text black, its corners
// rounded as its group's (docs/tv.md §4).
func rowColors(b ui.Element) (fg, sub mygostyle.Color) {
	colors := style.Colors()
	if !style.TV() {
		return style.Color(colors.TextPrimary), style.Color(colors.TextSecondary)
	}
	b.FocusRing(false).Style(
		mygostyle.Radius(14),
		mygostyle.Focused(
			mygostyle.Background(mygostyle.RGB(255, 255, 255)),
			mygostyle.Shadow(mygostyle.BoxShadow{Y: 8, Blur: 24, Color: style.Color(colors.TvFocusShadow)}),
		),
	)
	if !b.Focused() {
		return style.Color(colors.TextPrimary), style.Color(colors.TextSecondary)
	}
	return mygostyle.RGB(0, 0, 0), style.Color(design.LightColors.TextSecondary)
}

// disclosure adds a row showing or hiding the rows under it, and turns
// *open when clicked.
func (g *settingsGroup) disclosure(label string, open *bool) {
	g.divider()
	colors := style.Colors()
	dirty := currentDirty()
	attrs := []mygostyle.Attr{
		mygostyle.MinHeight(44),
		mygostyle.Padding(0, 16),
		mygostyle.Gap(12),
		mygostyle.Align(mygostyle.Center),
	}
	if !style.TV() {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b := ui.ButtonBase().Key(g.rows).Style(attrs...).Label(label)
	fg, sub := rowColors(b)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(fg), mygostyle.Grow(1))
		icon := "forward"
		if *open {
			icon = "expand"
		}
		ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true), mygostyle.TextColor(sub))
	})
	b.OnClick(func() {
		*open = !*open
		dirty()
	})
}

// titleLink builds a link beside a group's title, as the web UI's: the
// accent's text, dimmed when disabled.
func titleLink(label string, disabled bool, onClick ...func()) ui.Element {
	colors := style.Colors()
	dirty := currentDirty()
	attrs := []mygostyle.Attr{
		mygostyle.Padding(2, 4),
		mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center),
	}
	color := colors.AccentText
	if disabled {
		color = colors.TextTertiary
	} else {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b := ui.ButtonBase().Style(attrs...).Label(label).Disabled(disabled)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(style.Color(color)))
	})
	if !disabled && len(onClick) > 0 && onClick[0] != nil {
		fn := onClick[0]
		b.OnClick(func() {
			fn()
			dirty()
		})
	}
	return b
}

// block adds a row of its own content.
func (g *settingsGroup) block(fn func()) {
	g.divider()
	ui.Column().Key(g.rows).Style(mygostyle.Padding(16), mygostyle.Gap(16)).Children(fn)
}

// choose builds a drop-down of labels choosing *value, an index of them.
func choose(label string, value *int, labels []string, onChange ...func(int)) {
	chosen := labels[max(0, min(*value, len(labels)-1))]
	selectOf(&chosen, labels, func(v string) {
		if i := slices.Index(labels, v); i >= 0 && i != *value {
			*value = i
			if len(onChange) > 0 && onChange[0] != nil {
				onChange[0](i)
			}
		}
	}).Style(mygostyle.MinWidth(200)).Label(label)
}

// selectSearchFrom is how many options a select lists without a field
// searching them.
const selectSearchFrom = 16

// selectOf builds a drop-down of labels choosing *chosen.
func selectOf(chosen *string, labels []string, onChange ...func(string)) ui.Element {
	var cb func(string)
	if len(onChange) > 0 {
		cb = onChange[0]
	}
	if !style.TV() {
		return deskSelect(chosen, labels, cb)
	}
	colors := style.Colors()
	dirty := currentDirty()
	sig := bindSignal(chosen, func(v string) {
		if cb != nil {
			cb(v)
		}
		dirty()
	})
	sp := ui.SelectBase(sig)
	sp.Trigger.PassArrows()
	b := sp.Trigger.FocusRing(false).Style(
		mygostyle.MinHeight(36),
		mygostyle.Padding(0, 10),
		mygostyle.Gap(8),
		mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Background(style.Color(colors.Fill)),
		mygostyle.Focused(mygostyle.Background(mygostyle.RGB(255, 255, 255))),
	)
	fg, sub := style.Color(colors.TextPrimary), style.Color(colors.TextSecondary)
	if b.Focused() {
		fg, sub = mygostyle.RGB(0, 0, 0), style.Color(design.LightColors.TextSecondary)
	}
	b.Children(func() {
		style.Text(ui.Text(sig), style.Type().Callout).Style(mygostyle.TextColor(fg), mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0))
		ui.Icon(style.Icon("expand", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.NoShrink(true), mygostyle.TextColor(sub))
	})
	shadow := design.ElevationLevel3
	sp.Popup(func(panel ui.Element) {
		panel.Material(glass.Blur{Radius: 48}).Style(
			mygostyle.Margin(8, 0, 0, 0),
			mygostyle.Radius(14),
			mygostyle.Align(mygostyle.Stretch),
			mygostyle.Shadow(mygostyle.BoxShadow{X: shadow.X, Y: shadow.Y, Blur: shadow.Blur, Spread: shadow.Spread, Color: style.Color(shadow.Color)}),
		)
		ui.ScrollView().Style(mygostyle.MaxHeight(384), mygostyle.Radius(14), mygostyle.Background(style.Color(colors.SurfaceOverlay).Alpha(0.45)), mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border))).Children(func() {
			ui.Column().Style(mygostyle.Padding(6), mygostyle.Align(mygostyle.Stretch)).Children(func() {
				for _, l := range labels {
					item := sp.Item(l).Style(
						mygostyle.MinHeight(48),
						mygostyle.Padding(0, 10),
						mygostyle.Gap(10),
						mygostyle.Radius(8),
						mygostyle.Align(mygostyle.Center),
						mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
						mygostyle.Focused(mygostyle.Background(style.Color(colors.Fill))),
					)
					item.Children(func() {
						check := ui.Box().Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true))
						if l == *chosen {
							check.Children(func() {
								ui.Icon(style.Icon("check", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.Accent)))
							})
						}
						style.Text(ui.Text(l), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
					})
				}
			})
		})
	})
	return b
}

// deskSelect builds selectOf in the desktop layout.
func deskSelect(chosen *string, labels []string, onChange func(string)) ui.Element {
	colors := style.Colors()
	dirty := currentDirty()
	sig := bindSignal(chosen, func(v string) {
		if onChange != nil {
			onChange(v)
		}
		dirty()
	})
	sp := ui.SelectBase(sig)
	b := sp.Trigger.Style(
		mygostyle.MinHeight(28),
		mygostyle.Padding(0, 6, 0, 8),
		mygostyle.Gap(6),
		mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Background(style.Color(colors.Fill)),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))),
	)
	b.Children(func() {
		style.Text(ui.Text(sig), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0))
		ui.Icon(style.Icon("expand", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.NoShrink(true), mygostyle.TextColor(style.Color(colors.TextSecondary)))
	})
	width := b.Bounds().W
	searched := len(labels) >= selectSearchFrom
	shadow := design.ElevationLevel3
	sp.Popup(func(panel ui.Element) {
		query := ui.NewSignal("")
		panelAttrs := []mygostyle.Attr{
			mygostyle.Margin(4, 0, 0, 0),
			mygostyle.MinWidth(width),
			mygostyle.Radius(14),
			mygostyle.Align(mygostyle.Stretch),
			mygostyle.Shadow(mygostyle.BoxShadow{X: shadow.X, Y: shadow.Y, Blur: shadow.Blur, Spread: shadow.Spread, Color: style.Color(shadow.Color)}),
		}
		if searched {
			panelAttrs = append(panelAttrs,
				mygostyle.MinWidth(max(width, 256)),
				mygostyle.Background(style.Color(colors.SurfaceOverlay)),
				mygostyle.BorderWidth(1),
				mygostyle.BorderColor(style.Color(colors.Border)),
			)
		}
		panel.Style(panelAttrs...)
		if searched {
			ui.SearchField(query).Placeholder(style.T("nav.search")).AutoFocus().Style(mygostyle.Margin(6, 6, 0))
		}
		scrollAttrs := []mygostyle.Attr{mygostyle.MaxHeight(384), mygostyle.Radius(14)}
		if !searched {
			scrollAttrs = append(scrollAttrs,
				mygostyle.Background(style.Color(colors.SurfaceOverlay)),
				mygostyle.BorderWidth(1),
				mygostyle.BorderColor(style.Color(colors.Border)),
			)
		}
		ui.Dynamic(func() {
			shown := labels
			if searched {
				q := strings.ToLower(strings.TrimSpace(query.Get()))
				shown = slices.DeleteFunc(slices.Clone(labels), func(l string) bool { return !strings.Contains(strings.ToLower(l), q) })
				if len(shown) == 0 {
					style.Text(ui.Text(style.T("schema.noMatches")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(8, 16))
					return
				}
			}
			ui.ScrollView().Style(scrollAttrs...).Children(func() {
				ui.Column().Style(mygostyle.Padding(6), mygostyle.Align(mygostyle.Stretch)).Children(func() {
					for _, l := range shown {
						item := sp.Item(l).Style(
							mygostyle.MinHeight(28),
							mygostyle.Padding(0, 8),
							mygostyle.Gap(8),
							mygostyle.Radius(6),
							mygostyle.Align(mygostyle.Center),
							mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
							mygostyle.Focused(mygostyle.Background(style.Color(colors.Fill))),
						)
						item.Children(func() {
							check := ui.Box().Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true))
							if l == sig.Peek() {
								check.Children(func() {
									ui.Icon(style.Icon("check", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.Accent)))
								})
							}
							style.Text(ui.Text(l), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
						})
					}
				})
			})
		})
	})
	return b
}

func (a *App) appearanceSection() {
	colors := style.Colors()
	sectionHeader(style.T("settings.appearance"), style.T("settings.appearanceMessage"))
	themes := []struct {
		appearance Appearance
		key        string
	}{
		{AppearanceSystem, "settings.system"},
		{AppearanceLight, "settings.light"},
		{AppearanceDark, "settings.dark"},
	}
	ui.Row().Style(mygostyle.Gap(16)).Children(func() {
		for _, th := range themes {
			on := a.Appearance() == th.appearance
			hovered := ui.NewSignal(false)
			b := ui.ButtonBase().Key(th.key).Style(mygostyle.Basis(0), mygostyle.Grow(1), mygostyle.Direction(mygostyle.Vertical), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Label(style.T(th.key)).OnHover(hovered.Set)
			b.Children(func() {
				themePreview(th.appearance, on, hovered)
				t := style.Text(ui.Text(style.T(th.key)), style.Type().Callout)
				if on {
					t.Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextPrimary)))
				} else {
					t.Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				}
			})
			b.OnClick(func() {
				a.setAppearance(th.appearance)
				a.dirty()
			})
		}
	})
	locales := append([]string{""}, design.Locales...)
	labels := make([]string, len(locales))
	for i, l := range locales {
		if l == "" {
			labels[i] = style.T("settings.systemLanguage")
			continue
		}
		name := display.Self.Name(language.Make(l))
		if r := []rune(name); len(r) > 0 {
			name = string(unicode.ToUpper(r[0])) + string(r[1:])
		}
		labels[i] = name
	}
	group("language", "", "", func(g *settingsGroup) {
		g.row(style.T("settings.language"), "", nil, func() {
			i := max(slices.Index(locales, a.prefs.Language), 0)
			choose(style.T("settings.language"), &i, labels, func(next int) {
				a.setLanguage(locales[next])
			})
		})
	})
	group("tv", "", style.T("settings.tvModeNote"), func(g *settingsGroup) {
		on := a.prefs.TV
		g.switchRow(style.T("settings.tvMode"), style.T("settings.tvModeMessage"), &on, func(v bool) {
			a.setTV(v)
		})
	})
}

// themePreview builds a small window in a theme; System shows both
// halves.
func themePreview(theme Appearance, on bool, hovered *ui.Signal[bool]) {
	colors := style.Colors()
	pane := func(dark bool) {
		bg, side, line := mygostyle.RGB(0xF2, 0xF2, 0xF7), mygostyle.RGB(255, 255, 255), mygostyle.RGB(0xD1, 0xD1, 0xD6)
		if dark {
			bg, side, line = mygostyle.RGB(0x1C, 0x1C, 0x1E), mygostyle.RGB(0x2C, 0x2C, 0x2E), mygostyle.RGB(0x3A, 0x3A, 0x3C)
		}
		ui.Row().Style(mygostyle.Basis(0), mygostyle.Grow(1), mygostyle.Align(mygostyle.Stretch), mygostyle.Padding(8), mygostyle.Gap(6), mygostyle.Background(bg)).Children(func() {
			ui.Box().Style(mygostyle.Basis(0), mygostyle.Grow(1), mygostyle.Radius(4), mygostyle.Background(side))
			ui.Column().Style(mygostyle.Basis(0), mygostyle.Grow(3), mygostyle.Gap(6)).Children(func() {
				ui.Box().Style(mygostyle.Basis(0), mygostyle.Grow(1), mygostyle.Radius(4), ui.GradientFill(ui.LinearGradient{
					Angle: 135,
					Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGB(0xFF, 0xD3, 0x4E)}, {At: 0.5, Color: mygostyle.RGB(0xFF, 0x9A, 0x2E)}, {At: 1, Color: mygostyle.RGB(0xF0, 0x41, 0x2F)}},
				}))
				ui.Box().Style(mygostyle.Height(6), mygostyle.Width(60), mygostyle.Radius(3), mygostyle.Background(line))
				ui.Box().Style(mygostyle.Basis(0), mygostyle.Grow(1))
			})
		})
	}
	box := ui.Row().Style(
		mygostyle.Width(mygostyle.Fill),
		mygostyle.AspectRatio(1.6),
		mygostyle.Radius(12),
		mygostyle.Overflow(mygostyle.Clip),
		mygostyle.Align(mygostyle.Stretch),
		mygostyle.Dynamic(func() mygostyle.Attr {
			if on || (hovered != nil && hovered.Get()) {
				return mygostyle.Of(mygostyle.BorderWidth(2), mygostyle.BorderColor(style.Color(colors.Accent)))
			}
			return mygostyle.Of(mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border)))
		}),
	)
	box.Children(func() {
		if theme == AppearanceSystem {
			pane(false)
			pane(true)
		} else {
			pane(theme == AppearanceDark)
		}
	})
}

// qualityName returns how a quality is called.
func qualityName(q quality) string {
	if q.key == "original" || q.key == "auto" {
		return style.T("player.quality" + strings.ToUpper(q.key[:1]) + q.key[1:])
	}
	return q.key
}

// playbackSection builds playback: this device's quality, autoplay and
// windows, then the account's languages and when subtitles show, then
// how subtitles look.
func (a *App) playbackSection() {
	sectionHeader(style.T("settings.playback"), style.T("settings.playbackMessage"))
	group("playback", "", "", func(g *settingsGroup) {
		g.row(style.T("settings.maxQuality"), "", nil, func() {
			labels := make([]string, len(qualities))
			for i, q := range qualities {
				labels[i] = qualityName(q)
			}
			i := slices.IndexFunc(qualities, func(q quality) bool { return q.key == a.quality().key })
			choose(style.T("settings.maxQuality"), &i, labels, func(next int) {
				a.prefs.Quality = qualities[next].key
				a.savePreferences()
			})
		})
		on := a.autoplayNext()
		g.switchRow(style.T("settings.autoplayNext"), "", &on, func(v bool) {
			a.prefs.NoAutoplayNext = !v
			a.savePreferences()
		})
		windows := a.prefs.PlayerWindows
		g.switchRow(style.T("settings.playerWindows"), style.T("settings.playerWindowsMessage"), &windows, func(v bool) {
			a.prefs.PlayerWindows = v
			a.savePreferences()
		})
	})
	if len(a.servers) == 0 {
		return
	}
	a.languagesSection()
	a.subtitleStyleSection()
}

// subtitleModes are the choices of when subtitles show, in their order.
var subtitleModes = []struct {
	mode userv1.SubtitleMode
	key  string
}{
	{userv1.SubtitleMode_SUBTITLE_MODE_UNSPECIFIED, "settings.subtitleModeDefault"},
	{userv1.SubtitleMode_SUBTITLE_MODE_ALWAYS, "settings.subtitleModeAlways"},
	{userv1.SubtitleMode_SUBTITLE_MODE_FOREIGN, "settings.subtitleModeForeign"},
	{userv1.SubtitleMode_SUBTITLE_MODE_SMART, "settings.subtitleModeSmart"},
	{userv1.SubtitleMode_SUBTITLE_MODE_FORCED, "settings.subtitleModeForced"},
	{userv1.SubtitleMode_SUBTITLE_MODE_NONE, "settings.subtitleModeNone"},
}

// currentUser loads the user signed in to a server: whose preferences
// the section of languages shows, and whether they administer it.
func (a *App) currentUser(server string) *task[*userv1.User] {
	st := &a.settingsState
	if st.users == nil {
		st.users = map[string]*task[*userv1.User]{}
	}
	t := st.users[server]
	if t == nil {
		t = &task[*userv1.User]{}
		st.users[server] = t
	}
	return load(a, t, key("me", server, a.generation), func(ctx context.Context) (*userv1.User, error) {
		res, err := a.userService(server).GetCurrentUser(ctx, &userv1.GetCurrentUserRequest{})
		return res.GetUser(), err
	})
}

// languagesSection builds the user's languages and when subtitles show,
// read from the first server and saved to each once changed: the
// preferred audio, primary and secondary subtitle languages, each a select
// of several of the server's languages.
func (a *App) languagesSection() {
	if len(a.servers) == 0 {
		return
	}
	server := a.servers[0].GetId()
	t := a.currentUser(server)
	if taskStatus(t, func() { t.key = "" }, nil) {
		return
	}
	f := &a.settingsState.languages
	if f.key != t.key {
		p := t.value.GetPlaybackPreferences()
		*f = languagesForm{
			key: t.key, audio: p.GetAudioLanguages(), subtitles: p.GetSubtitleLanguages(), secondary: p.GetSecondarySubtitleLanguages(),
			mode: p.GetSubtitleMode(), playDefaultAudioTrack: !p.HasPlayDefaultAudioTrack() || p.GetPlayDefaultAudioTrack(),
		}
	}
	options := languageOptions(a.languages(server))
	picker := func(g *settingsGroup, label, none string, codes *[]string) {
		g.row(label, "", nil, func() {
			languagesSelect(label, none, *codes, options, f.saving, func(next []string) {
				*codes = next
				a.saveLanguages(f)
			})
		})
	}
	footer := style.T("settings.languagesOrderHint")
	if f.err != nil {
		footer = errorMessage(f.err)
	}
	group("languages", style.T("settings.languagesSubtitles"), footer, func(g *settingsGroup) {
		picker(g, style.T("settings.audioLanguages"), style.T("settings.audioLanguagesDefault"), &f.audio)
		picker(g, style.T("settings.subtitleLanguages"), style.T("settings.subtitleLanguagesApp"), &f.subtitles)
		picker(g, style.T("settings.secondarySubtitleLanguages"), style.T("settings.secondaryNone"), &f.secondary)
		g.row(style.T("settings.subtitleMode"), "", nil, func() {
			labels := make([]string, len(subtitleModes))
			for i, m := range subtitleModes {
				labels[i] = style.T(m.key)
			}
			i := slices.IndexFunc(subtitleModes, func(m struct {
				mode userv1.SubtitleMode
				key  string
			},
			) bool {
				return m.mode == f.mode
			})
			choose(style.T("settings.subtitleMode"), &i, labels, func(next int) {
				f.mode = subtitleModes[next].mode
				a.saveLanguages(f)
			})
		})
	})
}

// saveLanguages saves the languages and the mode to every server.
func (a *App) saveLanguages(f *languagesForm) {
	if f.saving {
		return
	}
	f.saving, f.err = true, nil
	mode := f.mode
	prefs := userv1.PlaybackPreferences_builder{
		AudioLanguages: slices.Clone(f.audio), SubtitleLanguages: slices.Clone(f.subtitles),
		SecondarySubtitleLanguages: slices.Clone(f.secondary), SubtitleMode: &mode, PlayDefaultAudioTrack: &f.playDefaultAudioTrack,
	}.Build()
	servers := slices.Clone(a.servers)
	go func() {
		var err error
		for _, s := range servers {
			_, e := a.userService(s.GetId()).UpdatePlaybackPreferences(a.ctx, userv1.UpdatePlaybackPreferencesRequest_builder{PlaybackPreferences: prefs}.Build())
			if e != nil && err == nil {
				err = e
			}
		}
		a.opts.Update(func() { f.saving, f.err = false, err })
	}()
}

// mavioDevSite returns mavio.dev's site of the account's API.
func (a *App) mavioDevSite() string {
	if a.account == nil {
		return ""
	}
	return strings.TrimSuffix(strings.TrimSuffix(a.account.GetApi(), "/"), "/api")
}

func (a *App) accountSection() {
	colors := style.Colors()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.account != nil {
		sectionHeader(style.T("settings.account"), style.T("settings.mavioAccountMessage"))
		name, line := a.accountName()
		group("account", "", "", func(g *settingsGroup) {
			g.row(name, line, func() { avatar(name, 44) }, func() {
				if a.opts.OpenURL == nil {
					return
				}
				bHovered := ui.NewSignal(false)
				b := ui.ButtonBase().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Label(style.T("settings.manageAtMavio")).OnHover(bHovered.Set)
				b.Children(func() {
					style.Text(ui.Text(style.T("settings.manageAtMavio")), style.Type().Body).Style(
						mygostyle.TextColor(style.Color(colors.AccentText)),
						hoverStyle(bHovered, mygostyle.Underline(true)),
					)
					ui.Icon(style.Icon("external", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.AccentText)))
				})
				b.OnClick(func() {
					_ = a.opts.OpenURL(a.mavioDevSite() + "/account")
				})
			})
		})
	} else if len(a.servers) > 0 {
		s := a.servers[0]
		sectionHeader(style.T("settings.account"), style.T("settings.standaloneAccountMessage", "name", s.GetUserName(), "server", s.GetName()))
		a.authorizeDevice(s.GetId())
	}
	a.serversGroup()
}

// authorizeDevice builds the signing in of another device showing a Quick
// Connect code, as the user of a standalone server.
func (a *App) authorizeDevice(server string) {
	colors := style.Colors()
	st := &a.settingsState
	submit := func() {
		if len(st.code) < 6 || st.authorize.busy {
			return
		}
		st.authorize.busy, st.authorize.err = true, nil
		code := st.code
		a.dirty()
		go func() {
			_, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{
				AuthorizeQuickConnect: capiv1.AuthorizeQuickConnect_builder{ServerId: server, Code: code}.Build(),
			}.Build())
			a.opts.Update(func() {
				st.authorize.busy, st.authorize.err, st.authorize.done = false, err, err == nil
				if err == nil {
					st.code = ""
				}
			})
		}()
	}
	group("authorize", style.T("auth.authorizeDevice"), "", func(g *settingsGroup) {
		g.block(func() {
			codeSig := bindString(&st.code)
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.End), mygostyle.Wrap(true)).Children(func() {
				ui.Column().Style(mygostyle.Width(160), mygostyle.Gap(6)).Children(func() {
					style.Text(ui.Text(style.T("auth.quickConnect")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					ui.TextInput(codeSig).Placeholder("000000").OnSubmit(submit).OnChange(func() {
						digits := strings.Map(func(r rune) rune {
							if r >= '0' && r <= '9' {
								return r
							}
							return -1
						}, codeSig.Peek())
						digits = digits[:min(len(digits), 6)]
						if digits != codeSig.Peek() {
							codeSig.Set(digits)
						}
						st.code = digits
						st.authorize.done, st.authorize.err = false, nil
					}).Label(style.T("auth.quickConnect"))
				})
				ui.PrimaryButton(style.T("auth.authorize")).Disabled(func() bool { return len(codeSig.Get()) < 6 || st.authorize.busy }).OnClick(submit)
			})
			switch {
			case st.authorize.done:
				style.Text(ui.Text(style.T("auth.authorized")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			case st.authorize.err != nil:
				style.Text(ui.Text(errorMessage(st.authorize.err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger)))
			}
		})
	})
}

// serversGroup builds the servers in the user's order, each with its
// address, moved up and down.
func (a *App) serversGroup() {
	c := ui.Current()
	colors := style.Colors()
	st := &a.settingsState
	footer := style.T("settings.serversMessage")
	if a.account != nil {
		footer = style.T("settings.serversMavioMessage")
	}
	move := func(i, by int) {
		ids := make([]string, len(a.servers))
		for j, s := range a.servers {
			ids[j] = s.GetId()
		}
		ids[i], ids[i+by] = ids[i+by], ids[i]
		servers := slices.Clone(a.servers)
		servers[i], servers[i+by] = servers[i+by], servers[i]
		a.servers = servers
		go func() {
			if _, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{OrderServers: capiv1.OrderServers_builder{ServerIds: ids}.Build()}.Build()); err != nil {
				a.opts.Update(func() { st.err = err })
			}
			a.listServers()
		}()
	}
	group("servers", style.T("auth.servers"), footer, func(g *settingsGroup) {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, s := range a.servers {
			detail := style.T("auth.signedInAs", "name", s.GetUserName()) + " · " + s.GetAddress()
			leading := func() {
				// TODO(mygo 1.0): .Background(style.Color(colors.Fill)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(mygostyle.Width(36), mygostyle.Height(36), mygostyle.NoShrink(true), mygostyle.Radius(9), mygostyle.Background(style.Color(colors.Fill)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(style.Color(colors.TextPrimary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					style.Text(ui.Text(initials(s.GetName())[:min(len(initials(s.GetName())), 1)]), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
				})
			}
			g.row(s.GetName(), detail, leading, func() {
				ui.Row().Key(s.GetId()).Style(mygostyle.Gap(2), mygostyle.Align(mygostyle.Center)).Children(func() {
					if len(a.servers) > 1 {
						iconButton("expand", style.T("auth.moveUp")).Key("up-"+s.GetId()).Style(mygostyle.Width(36), mygostyle.Height(36), mygostyle.Rotate(180)).Disabled(i == 0).OnClick(func() {
							if i > 0 {
								move(i, -1)
								a.dirty()
							}
						})
						iconButton("expand", style.T("auth.moveDown")).Key("down-"+s.GetId()).Style(mygostyle.Width(36), mygostyle.Height(36)).Disabled(i == len(a.servers)-1).OnClick(func() {
							if i < len(a.servers)-1 {
								move(i, 1)
								a.dirty()
							}
						})
					}
					icon := "copy"
					if st.copied == s.GetId() {
						icon = "check"
					}
					iconButton(icon, style.T("settings.copyAddress")).Key("copy-"+s.GetId()).Style(mygostyle.Width(36), mygostyle.Height(36)).OnClick(func() {
						c.WriteClipboard(s.GetAddress())
						st.copied = s.GetId()
						a.dirty()
					})
				})
			})
		}
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if st.err != nil {
		// TODO(mygo 1.0): .TextColor(style.Color(colors.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		style.Text(ui.Text(errorMessage(st.err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger)))
	}
}

// devicesSection builds the devices signed in to the server chosen as the
// user, to sign them out.
func (a *App) devicesSection() {
	colors := style.Colors()
	st := &a.settingsState
	sectionHeader(style.T("settings.devices"), style.T("settings.devicesMessage"))
	server := a.chosenServer()
	if server == nil {
		return
	}
	id := server.GetId()
	t := load(a, &st.sessions, key("sessions", id, a.generation, st.reload), func(ctx context.Context) ([]*sessionv1.Session, error) {
		res, err := a.sessionService(id).ListSessions(ctx, &sessionv1.ListSessionsRequest{})
		return res.GetSessions(), err
	})
	if taskStatus(t, func() { st.sessions.key = "" }, nil) {
		return
	}
	group("sessions", "", "", func(g *settingsGroup) {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, s := range t.value {
			name := cmp.Or(s.GetDeviceName(), s.GetClient(), "—")
			var detail []string
			if s.GetClient() != "" {
				detail = append(detail, s.GetClient())
			}
			switch {
			case s.GetNowPlaying().GetItem() != nil:
				detail = append(detail, style.T("remote.playing", "name", s.GetNowPlaying().GetItem().GetName()))
			case s.GetOnline():
				detail = append(detail, style.T("remote.online"))
			case s.HasLastSeenTime():
				detail = append(detail, mediumDateTime(s.GetLastSeenTime().AsTime()))
			}
			if s.GetHideAdult() {
				detail = append(detail, style.T("settings.deviceHidesAdult"))
			}
			leading := func() {
				// TODO(mygo 1.0): .Background(style.Color(colors.Fill)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(mygostyle.Width(36), mygostyle.Height(36), mygostyle.NoShrink(true), mygostyle.Radius(9), mygostyle.Background(style.Color(colors.Fill)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(style.Color(colors.TextPrimary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(style.Icon("devices", false)).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.TextColor(style.Color(colors.TextPrimary)))
				})
			}
			g.row(name, strings.Join(detail, " · "), leading, func() {
				a.deviceAdultAction(id, s)
				if s.GetCurrent() {
					// TODO(mygo 1.0): .TextColor(style.Color(colors.TextSecondary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					style.Text(ui.Text(style.T("settings.thisDevice")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					return
				}
				if s.GetOnline() {
					cb := ui.ButtonBase().Key("control-"+s.GetId()).Style(mygostyle.Padding(6, 10), mygostyle.Radius(8), mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill)))).Label(style.T("remote.control"))
					cb.Children(func() {
						style.Text(ui.Text(style.T("remote.control")), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.Accent)))
					})
					cb.OnClick(func() {
						st.remote = remoteState{open: true, session: s.GetId(), volume: 100}
						a.dirty()
					})
				}
				if s.GetPluginId() != "" {
					return
				}
				b := ui.ButtonBase().Key(s.GetId()).Style(mygostyle.Padding(6, 10), mygostyle.Radius(8), mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill)))).Label(style.T("auth.signOut")).Disabled(st.revoking != "")
				b.Children(func() {
					style.Text(ui.Text(style.T("auth.signOut")), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.Danger)))
				})
				b.OnClick(func() {
					if st.revoking != "" {
						return
					}
					st.revoking, st.err = s.GetId(), nil
					sid := s.GetId()
					a.dirty()
					go func() {
						_, err := a.sessionService(id).RevokeSession(a.ctx, sessionv1.RevokeSessionRequest_builder{Id: &sid}.Build())
						a.opts.Update(func() {
							st.revoking, st.err = "", err
							st.reload++
						})
					}()
				})
			})
		}
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if st.err != nil {
		// TODO(mygo 1.0): .TextColor(style.Color(colors.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		style.Text(ui.Text(errorMessage(st.err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger)))
	}
	if st.remote.open {
		a.remoteDialog(&st.remote, id)
	}
}

// mediumDateTime formats a time as the web UI's medium date and short time.
func mediumDateTime(t time.Time) string { return t.Local().Format("Jan 2, 2006, 3:04 PM") }

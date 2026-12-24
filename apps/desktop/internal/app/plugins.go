package app

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// pluginsState is the state of the settings' Plugins.
type pluginsState struct {
	installed task[[]*systemv1.Plugin]
	catalog   task[[]*systemv1.CatalogPlugin]
	logs      task[[]*systemv1.LogRecord]
	// tab is Available or Installed; category the category shown, -1 for
	// all.
	tab      int
	category int32
	// busy is the action being taken, such as "install:1.2.0"; err why
	// the last failed.
	busy string
	err  error
	// confirming asks before uninstalling; confirmingInstall before
	// installing installVersion ("" for the newest) of a plugin of adult
	// content; restarting holds the proxy a process plugin restarts to
	// take, once confirmed.
	confirming        bool
	confirmingInstall bool
	installVersion    string
	restarting        *string
	proxyErr          error
	catalogURL        string
	config            pluginConfigState
}

// pluginCategories are how the plugins of each category show.
var pluginCategories = map[pluginv1.Category]struct {
	title, icon string
	color       mygostyle.Color
}{
	pluginv1.Category_CATEGORY_UNSPECIFIED:    {"plugins.categoryOther", "plugins", mygostyle.RGB(0x8E, 0x8E, 0x93)},
	pluginv1.Category_CATEGORY_METADATA:       {"plugins.categoryMetadata", "info", mygostyle.RGB(0x00, 0x7A, 0xFF)},
	pluginv1.Category_CATEGORY_SUBTITLES:      {"plugins.categorySubtitles", "subtitles", mygostyle.RGB(0x34, 0xC7, 0x59)},
	pluginv1.Category_CATEGORY_DOWNLOADS:      {"plugins.categoryDownloads", "downloads", mygostyle.RGB(0xFF, 0x95, 0x00)},
	pluginv1.Category_CATEGORY_AUTHENTICATION: {"plugins.categoryAuthentication", "key", mygostyle.RGB(0xFF, 0x2D, 0x55)},
	pluginv1.Category_CATEGORY_NOTIFICATIONS:  {"plugins.categoryNotifications", "pending", mygostyle.RGB(0xFF, 0x3B, 0x30)},
	pluginv1.Category_CATEGORY_DEVICES:        {"plugins.categoryDevices", "television", mygostyle.RGB(0x32, 0xAD, 0xE6)},
	pluginv1.Category_CATEGORY_AI:             {"plugins.categoryAi", "plugins", mygostyle.RGB(0xAF, 0x52, 0xDE)},
	pluginv1.Category_CATEGORY_SPEECH:         {"plugins.categorySpeech", "plugins", mygostyle.RGB(0x58, 0x56, 0xD6)},
	pluginv1.Category_CATEGORY_ADULT:          {"plugins.categoryAdult", "lock", mygostyle.RGB(0xA2, 0x84, 0x5E)},
}

func pluginCategory(c pluginv1.Category) (title, icon string, color mygostyle.Color) {
	k, ok := pluginCategories[c]
	if !ok {
		k = pluginCategories[pluginv1.Category_CATEGORY_UNSPECIFIED]
	}
	return k.title, k.icon, k.color
}

var pluginStates = map[systemv1.PluginState]string{
	systemv1.PluginState_PLUGIN_STATE_READY:        "plugins.stateReady",
	systemv1.PluginState_PLUGIN_STATE_UNCONFIGURED: "plugins.stateUnconfigured",
	systemv1.PluginState_PLUGIN_STATE_FAILED:       "plugins.stateFailed",
	systemv1.PluginState_PLUGIN_STATE_DISABLED:     "plugins.stateDisabled",
}

func pluginStateName(s systemv1.PluginState) string {
	if k, ok := pluginStates[s]; ok {
		return style.T(k)
	}
	return ""
}

// pluginEntry is a plugin as shown: what its catalog offers of it and
// what is installed, either or both.
type pluginEntry struct {
	id, name, description, author string
	category                      pluginv1.Category
	offered                       *systemv1.CatalogPlugin
	installed                     *systemv1.Plugin
}

func newPluginEntry(id string, offered *systemv1.CatalogPlugin, installed *systemv1.Plugin) pluginEntry {
	m := installed.GetManifest()
	return pluginEntry{
		id:          id,
		name:        cmpOr(m.GetName(), offered.GetName(), id),
		description: cmpOr(m.GetDescription(), offered.GetDescription()),
		author:      cmpOr(m.GetAuthor(), offered.GetAuthor()),
		category:    cmp.Or(m.GetCategory(), offered.GetCategory()),
		offered:     offered,
		installed:   installed,
	}
}

// update returns the newest version the catalog offers when newer than
// the one installed.
func (e pluginEntry) update() string {
	if e.installed == nil || len(e.offered.GetVersions()) == 0 {
		return ""
	}
	newest, current := e.offered.GetVersions()[0].GetVersion(), e.installed.GetManifest().GetVersion()
	if newest == "" || current == "" || newest == current {
		return ""
	}
	return newest
}

// pluginEntries are the plugins of the server chosen: those its catalogs
// offer and those installed. The installed load again every 2 seconds
// while any is under development, which the server restarts as it is
// built.
type pluginEntries struct {
	installed, catalog bool // loaded
	catalogErr         error
	available, mine    []pluginEntry
	byID               map[string]pluginEntry
}

func (a *App) pluginEntries() pluginEntries {
	st := &a.settingsState.admin.plugins
	dev := slices.ContainsFunc(st.installed.value, func(p *systemv1.Plugin) bool { return p.GetDevFolder() != "" })
	var tick int64
	if dev {
		tick = every(2 * time.Second)
	}
	installed := adminTask(a, &st.installed, "plugins", func(ctx context.Context, s string) ([]*systemv1.Plugin, error) {
		res, err := a.pluginService(s).ListPlugins(ctx, &systemv1.ListPluginsRequest{})
		return res.GetPlugins(), err
	}, tick)
	catalog := adminTask(a, &st.catalog, "catalog-plugins", func(ctx context.Context, s string) ([]*systemv1.CatalogPlugin, error) {
		res, err := a.pluginService(s).ListCatalogPlugins(ctx, &systemv1.ListCatalogPluginsRequest{})
		return res.GetPlugins(), err
	})
	offered := map[string]*systemv1.CatalogPlugin{}
	for _, p := range catalog.value {
		offered[p.GetId()] = p
	}
	mine := map[string]*systemv1.Plugin{}
	for _, p := range installed.value {
		mine[p.GetManifest().GetId()] = p
	}
	out := pluginEntries{installed: installed.loaded, catalog: catalog.loaded, catalogErr: catalog.err, byID: map[string]pluginEntry{}}
	for _, p := range catalog.value {
		e := newPluginEntry(p.GetId(), p, mine[p.GetId()])
		out.available = append(out.available, e)
		out.byID[e.id] = e
	}
	for _, p := range installed.value {
		id := p.GetManifest().GetId()
		e := newPluginEntry(id, offered[id], p)
		out.mine = append(out.mine, e)
		out.byID[id] = e
	}
	return out
}

// pluginsPath returns the path of the Plugins: their list, a plugin's
// page, or with catalogs the catalogs' page.
func pluginsPath(plugin string, catalogs bool) string {
	switch {
	case catalogs:
		return "/settings/plugins?catalogs=1"
	case plugin != "":
		return "/settings/plugins?" + url.Values{"plugin": {plugin}}.Encode()
	}
	return "/settings/plugins"
}

// pluginsSection builds the settings' Plugins, as the web UI's: their
// list, a plugin's page or the catalogs'.
func (a *App) pluginsSection(r *ui.Route) {
	switch {
	case r.Query("catalogs") != "":
		a.pluginCatalogs()
	case r.Query("plugin") != "":
		a.pluginPage(r.Query("plugin"))
	default:
		a.pluginList()
	}
}

func (a *App) pluginList() {
	st := &a.settingsState.admin.plugins
	colors := style.Colors()
	sectionHeader(style.T("settings.plugins"), style.T("settings.pluginsMessage"))
	es := a.pluginEntries()
	shown := es.available
	if st.tab == 1 {
		shown = es.mine
	}
	var present []pluginv1.Category
	for _, e := range shown {
		if !slices.Contains(present, e.category) {
			present = append(present, e.category)
		}
	}
	slices.Sort(present)
	if st.category >= 0 && !slices.Contains(present, pluginv1.Category(st.category)) {
		st.category = -1
	}
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		segmented(&st.tab, style.T("plugins.available"), style.T("plugins.installed")).Label(style.T("settings.plugins"))
		ui.Box().Style(mygostyle.Grow(1))
		labels := []string{style.T("plugins.allCategories")}
		for _, k := range present {
			title, _, _ := pluginCategory(k)
			labels = append(labels, style.T(title))
		}
		i := 0
		if st.category >= 0 {
			i = slices.Index(present, pluginv1.Category(st.category)) + 1
		}
		choose(style.T("plugins.category"), &i, labels, func(i int) {
			st.category = -1
			if i > 0 {
				st.category = int32(present[i-1])
			}
		})
		smallButton(style.T("plugins.manageCatalogs"), false, func() {
			a.router.Push(pluginsPath("", true))
			a.dirty()
		})
	})
	if st.tab == 0 && es.catalogErr != nil {
		footnote(style.T("plugins.catalogsUnreachable", "reason", errorMessage(es.catalogErr)), true)
	}
	var list []pluginEntry
	for _, e := range shown {
		if st.category < 0 || e.category == pluginv1.Category(st.category) {
			list = append(list, e)
		}
	}
	slices.SortFunc(list, func(x, y pluginEntry) int { return strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name)) })
	loaded := es.catalog
	if st.tab == 1 {
		loaded = es.installed
	}
	if loaded && len(list) == 0 {
		msg := style.T("plugins.noneAvailable")
		switch {
		case st.category >= 0:
			msg = style.T("plugins.noneInCategory")
		case st.tab == 1:
			msg = style.T("plugins.noneInstalled")
		}
		style.Text(ui.Text(msg), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.AlignSelf(mygostyle.Center), mygostyle.Padding(40, 0))
	}
	ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.Gap(16)).Children(func() {
		for _, e := range list {
			a.pluginCard(e)
		}
	})
}

// pluginTile builds a category's icon on its colored tile.
func pluginTile(category pluginv1.Category, size float32) {
	_, icon, color := pluginCategory(category)
	ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.Radius(size*0.22), mygostyle.Background(color), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		s := float32(int(size*0.55 + 0.5))
		ui.Icon(style.Icon(icon, true)).Style(mygostyle.Width(s), mygostyle.Height(s), mygostyle.TextColor(mygostyle.RGB(255, 255, 255)))
	})
}

func (a *App) pluginCard(e pluginEntry) {
	colors := style.Colors()
	b := ui.ButtonBase().Key(e.id).Style(
		mygostyle.Direction(mygostyle.Vertical),
		mygostyle.Align(mygostyle.Start),
		mygostyle.Justify(mygostyle.Start),
		mygostyle.MinHeight(160),
		mygostyle.MinWidth(0),
		mygostyle.Gap(12),
		mygostyle.Padding(16),
		mygostyle.Radius(14),
		mygostyle.Background(style.Color(colors.Surface)),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
	).Label(e.name)
	b.Children(func() {
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			pluginTile(e.category, 40)
			ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Shrink(1)).Children(func() {
				style.Text(ui.Text(e.name), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
				title, _, _ := pluginCategory(e.category)
				style.Text(ui.Text(joinDetail(style.T(title), e.installed.GetManifest().GetVersion())), style.Type().Footnote).
					Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
			})
		})
		style.Text(ui.Text(e.description), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.MaxLines(3), mygostyle.Grow(1))
		pluginBadge(e)
	})
	b.OnClick(func() {
		a.router.Push(pluginsPath(e.id, false))
	})
}

// pluginBadge builds a plugin's state as short marks.
func pluginBadge(e pluginEntry) {
	colors := style.Colors()
	mark := func(text string, color mygostyle.Color) {
		style.Text(ui.Text(text), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(color))
	}
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Wrap(true)).Children(func() {
		if e.installed == nil {
			if v := e.offered.GetVersions(); len(v) > 0 {
				mark(v[0].GetVersion(), style.Color(colors.TextSecondary))
			} else {
				mark(style.T("plugins.noVersion"), style.Color(colors.TextTertiary))
			}
			return
		}
		if e.installed.GetDevFolder() != "" {
			mark(style.T("plugins.development"), style.Color(colors.AccentText))
		} else {
			mark(style.T("plugins.installed"), style.Color(colors.TextSecondary))
		}
		color := style.Color(colors.TextSecondary)
		switch e.installed.GetState() {
		case systemv1.PluginState_PLUGIN_STATE_FAILED:
			color = style.Color(colors.Danger)
		case systemv1.PluginState_PLUGIN_STATE_READY:
			color = mygostyle.RGB(0x34, 0xC7, 0x59)
		}
		mark(pluginStateName(e.installed.GetState()), color)
		if e.update() != "" {
			mark(style.T("plugins.updateAvailable"), style.Color(colors.TextPrimary))
		}
	})
}

// pluginAction takes an action on the plugin, keyed busy; the plugins
// load again once it ends.
func (a *App) pluginAction(busy string, fn func(ctx context.Context, s string) error) {
	st := &a.settingsState.admin.plugins
	server := a.chosenServer().GetId()
	st.busy, st.err = busy, nil
	go func() {
		err := fn(a.ctx, server)
		a.opts.Update(func() {
			st.busy, st.err = "", err
			a.settingsState.admin.reload++
		})
	}()
}

func (a *App) pluginPage(id string) {
	st := &a.settingsState.admin.plugins
	colors := style.Colors()
	a.backTo(style.T("settings.plugins"), pluginsPath("", false))
	es := a.pluginEntries()
	e, ok := es.byID[id]
	if !ok {
		if es.installed && es.catalog {
			style.Text(ui.Text(style.T("plugins.notFound")), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		}
		return
	}
	m := e.installed.GetManifest()
	var newest string
	if v := e.offered.GetVersions(); len(v) > 0 {
		newest = v[0].GetVersion()
	}
	dev := e.installed.GetDevFolder()
	// A plugin under development takes no catalog version.
	update := ""
	if dev == "" {
		update = e.update()
	}
	enabled := e.installed.GetState() != systemv1.PluginState_PLUGIN_STATE_DISABLED
	installNow := func(version string) {
		a.pluginAction("install:"+version, func(ctx context.Context, s string) error {
			req := systemv1.InstallPluginRequest_builder{PluginId: &id}
			if version != "" {
				req.Version = &version
			}
			_, err := a.pluginService(s).InstallPlugin(ctx, req.Build())
			return err
		})
	}
	// A plugin of adult content not yet installed asks before installing.
	install := func(version string) {
		if e.installed == nil && e.category == pluginv1.Category_CATEGORY_ADULT {
			st.confirmingInstall, st.installVersion = true, version
			return
		}
		installNow(version)
	}
	installLabel := func(version, label string) string {
		if st.busy == "install:"+version {
			return "…"
		}
		return label
	}
	ui.Row().Style(mygostyle.Gap(16), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		pluginTile(e.category, 64)
		ui.Column().Style(mygostyle.MinWidth(192), mygostyle.Grow(1), mygostyle.Shrink(1)).Children(func() {
			style.Text(ui.Text(e.name), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			if e.author != "" {
				style.Text(ui.Text(style.T("plugins.by", "author", e.author)), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			}
		})
		ui.Row().Style(mygostyle.Gap(12), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center)).Children(func() {
			if e.installed == nil && newest != "" {
				ui.PrimaryButton(installLabel("", style.T("plugins.install"))).Disabled(st.busy != "").OnClick(func() {
					install("")
					a.dirty()
				})
			}
			if update != "" {
				ui.PrimaryButton(installLabel(update, style.T("plugins.update", "version", update))).Disabled(st.busy != "").OnClick(func() {
					install(update)
					a.dirty()
				})
			}
			if e.installed == nil {
				return
			}
			// Starting or stopping a process plugin takes a while; the switch waits for it.
			on := enabled
			toggling := strings.HasPrefix(st.busy, "enable:")
			if toggling {
				on = !enabled
			}
			sw := ui.Switch(bindBoolChange(&on, func(want bool) {
				a.pluginAction("enable:"+id, func(ctx context.Context, s string) error {
					_, err := a.pluginService(s).SetPluginEnabled(ctx, systemv1.SetPluginEnabledRequest_builder{PluginId: &id, Enabled: &want}.Build())
					return err
				})
			}), "").Label(style.T("plugins.enabled")).Disabled(toggling)
			if toggling {
				sw.Tooltip(style.T(map[bool]string{true: "plugins.disabling", false: "plugins.enabling"}[enabled]))
			}
			if enabled {
				label := style.T("plugins.restart")
				if st.busy == "restart" {
					label = "…"
				}
				smallButton(label, st.busy != "", func() {
					a.pluginAction("restart", func(ctx context.Context, s string) error {
						_, err := a.pluginService(s).RestartPlugin(ctx, systemv1.RestartPluginRequest_builder{PluginId: &id}.Build())
						return err
					})
					a.dirty()
				})
			}
			if dev == "" {
				dangerButton(style.T("plugins.uninstall"), st.busy != "", func() {
					st.confirming = true
					a.dirty()
				})
			}
		})
	})
	ui.AlertDialog(bindBool(&st.confirming), style.T("plugins.uninstallTitle", "name", e.name), style.T("plugins.uninstallMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("plugins.uninstall"), OnClick: func() {
			a.pluginAction("uninstall", func(ctx context.Context, s string) error {
				_, err := a.pluginService(s).UninstallPlugin(ctx, systemv1.UninstallPluginRequest_builder{PluginId: &id}.Build())
				return err
			})
			a.dirty()
		}},
	)
	ui.AlertDialog(bindBool(&st.confirmingInstall), style.T("plugins.installAdultTitle", "name", e.name), style.T("plugins.installAdultMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("plugins.install"), OnClick: func() {
			installNow(st.installVersion)
			a.dirty()
		}},
	)
	if st.err != nil {
		footnote(errorMessage(st.err), true)
	}
	if e.description != "" {
		style.Text(ui.Text(e.description), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
	}
	if e.installed != nil && (m.GetConfigSchema() != "" || m.GetConfigPage() != "") {
		a.pluginConfiguration(id, m.GetConfigSchema(), m.GetConfigPage())
	}
	hosts := m.GetPermissions().GetHttpHosts()
	if e.installed != nil && (m.GetRuntime() == pluginv1.Runtime_RUNTIME_WASM && len(hosts) > 0 || m.GetRuntime() == pluginv1.Runtime_RUNTIME_PROCESS) {
		if m.GetRuntime() == pluginv1.Runtime_RUNTIME_PROCESS {
			hosts = nil
		}
		a.pluginProxy(id, e.name, hosts, e.installed.GetProxy())
	}
	if e.installed != nil && len(m.GetContainers()) > 0 {
		a.pluginContainersGroup(id)
	}
	a.pluginInformation(e, newest)
	if e.installed != nil {
		a.pluginLogs(id, dev)
	}
	if dev == "" && len(e.offered.GetVersions()) > 0 {
		group("versions", style.T("plugins.versions"), "", func(g *settingsGroup) {
			for _, v := range e.offered.GetVersions() {
				ver := v.GetVersion()
				var detail []string
				if v.HasReleaseTime() {
					detail = append(detail, mediumDate(v.GetReleaseTime().AsTime()))
				}
				if v.GetChangelog() != "" {
					detail = append(detail, v.GetChangelog())
				}
				g.row(ver, strings.Join(detail, " · "), nil, func() {
					switch {
					case ver == m.GetVersion():
						style.Text(ui.Text(style.T("plugins.installed")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					case e.installed != nil:
						smallButton(installLabel(ver, style.T("plugins.installThis")), st.busy != "", func() {
							install(ver)
							a.dirty()
						})
					}
				})
			}
		})
	}
}

// pluginInformation builds what is known of a plugin: its state, version
// and where it runs from, its category, author, license, website and
// catalog, and the hosts it reaches.
func (a *App) pluginInformation(e pluginEntry, newest string) {
	colors := style.Colors()
	m := e.installed.GetManifest()
	type fact struct{ label, value, link string }
	var info []fact
	if e.installed != nil {
		state := pluginStateName(e.installed.GetState())
		if e.installed.GetState() == systemv1.PluginState_PLUGIN_STATE_FAILED && e.installed.GetError() != "" {
			state += ": " + e.installed.GetError()
		}
		info = append(info, fact{label: style.T("plugins.state"), value: state})
		if v := m.GetVersion(); v != "" {
			info = append(info, fact{label: style.T("plugins.version"), value: v})
		}
		if d := e.installed.GetDevFolder(); d != "" {
			info = append(info, fact{label: style.T("plugins.devFolder"), value: d})
		}
	}
	if newest != "" {
		info = append(info, fact{label: style.T("plugins.latestVersion"), value: newest})
	}
	title, _, _ := pluginCategory(e.category)
	info = append(info, fact{label: style.T("plugins.category"), value: style.T(title)})
	if e.author != "" {
		info = append(info, fact{label: style.T("plugins.author"), value: e.author})
	}
	if l := m.GetLicense(); l != "" {
		info = append(info, fact{label: style.T("plugins.license"), value: l})
	}
	if h := cmpOr(m.GetHomepage(), e.offered.GetHomepage()); h != "" {
		info = append(info, fact{label: style.T("plugins.website"), value: h, link: h})
	}
	if e.offered != nil {
		info = append(info, fact{label: style.T("plugins.catalog"), value: e.offered.GetCatalogUrl()})
	}
	if hosts := m.GetPermissions().GetHttpHosts(); len(hosts) > 0 {
		info = append(info, fact{label: style.T("plugins.networkAccess"), value: strings.Join(hosts, ", ")})
	}
	group("information", style.T("plugins.information"), "", func(g *settingsGroup) {
		for i, f := range info {
			g.divider()
			ui.Row().Key(i).Style(mygostyle.MinHeight(44), mygostyle.Padding(10, 16), mygostyle.Gap(24)).Children(func() {
				style.Text(ui.Text(f.label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Width(160), mygostyle.NoShrink(true))
				if f.link != "" && a.opts.OpenURL != nil {
					hovered := ui.NewSignal(false)
					b := ui.ButtonBase().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center), mygostyle.Shrink(1)).Label(f.value).OnHover(hovered.Set)
					b.Children(func() {
						style.Text(ui.Text(f.value), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.AccentText)), hoverStyle(hovered, mygostyle.Underline(true)))
						ui.Icon(style.Icon("external", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(colors.AccentText)))
					})
					b.OnClick(func() {
						_ = a.opts.OpenURL(f.link)
					})
					return
				}
				style.Text(ui.Text(f.value), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0)).Selectable()
			})
		}
	})
}

// pluginLogs builds a plugin's recent log records, newest first, loaded
// again every 3 seconds; under development, with where it runs from.
func (a *App) pluginLogs(id, dev string) {
	st := &a.settingsState.admin.plugins
	t := adminTask(a, &st.logs, "plugin-logs", func(ctx context.Context, s string) ([]*systemv1.LogRecord, error) {
		res, err := a.systemService(s).ListLogs(ctx, systemv1.ListLogsRequest_builder{PluginId: &id, Limit: new(int32(200))}.Build())
		return res.GetRecords(), err
	}, id, every(3*time.Second))
	footer := style.T("plugins.logsFooter")
	if dev != "" {
		footer += " " + style.T("plugins.devFolderDetail")
	}
	group("logs", style.T("plugins.logs"), footer, func(g *settingsGroup) {
		switch {
		case t.err != nil && len(t.value) == 0:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(t.value) == 0:
			g.note(style.T("logs.none"), false)
		}
		ui.ScrollView().Style(mygostyle.MaxHeight(384)).Children(func() {
			ui.Column().Children(func() {
				for i, r := range t.value {
					logRow(g, i, r)
				}
			})
		})
	})
}

// pluginProxy builds the proxy a plugin reaches sites through, saved as it
// is chosen: a WASM plugin's requests to hosts, which the server performs,
// or a process plugin's, without hosts; a process plugin going from direct
// to proxied or back restarts, once confirmed.
func (a *App) pluginProxy(id, name string, hosts []string, current string) {
	st := &a.settingsState.admin.plugins
	list := a.proxies().value
	saving := st.busy == "proxy"
	ids, labels := proxyChoices(list, current)
	save := func(p string) {
		st.busy, st.proxyErr = "proxy", nil
		server := a.chosenServer().GetId()
		go func() {
			_, err := a.pluginService(server).SetPluginProxy(a.ctx, systemv1.SetPluginProxyRequest_builder{PluginId: &id, Proxy: &p}.Build())
			a.opts.Update(func() {
				st.busy, st.proxyErr, st.restarting = "", err, nil
				a.settingsState.admin.reload++
			})
		}()
	}
	detail := style.T("plugins.proxyProcessDetail")
	if hosts != nil {
		detail = style.T("plugins.proxyDetail", "hosts", strings.Join(hosts, ", "))
	}
	group("network", style.T("plugins.network"), "", func(g *settingsGroup) {
		g.row(style.T("plugins.proxy"), detail, nil, func() {
			chosen := labels[max(0, slices.Index(ids, current))]
			selectOf(&chosen, labels, func(chosen string) {
				p := ids[slices.Index(labels, chosen)]
				was, wasKnown := proxyDirect(list, current)
				next, nextKnown := proxyDirect(list, p)
				if hosts == nil && wasKnown && nextKnown && was != next {
					st.restarting = &p
				} else {
					save(p)
				}
			}).Style(mygostyle.Width(192)).Label(style.T("plugins.proxy")).Disabled(saving)
		})
		if st.proxyErr != nil {
			g.note(errorMessage(st.proxyErr), true)
		}
	})
	if st.restarting == nil {
		return
	}
	open := true
	ui.AlertDialog(bindBoolChange(&open, func(v bool) {
		if !v && !saving {
			st.restarting = nil
		}
	}), style.T("plugins.proxyRestartTitle", "name", name), style.T("plugins.proxyRestartMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("plugins.proxyRestart"), OnClick: func() {
			if st.restarting != nil {
				save(*st.restarting)
				a.dirty()
			}
		}},
	)
}

// proxyDirect reports whether a proxy choice reaches sites directly: none,
// or the system proxy while the system sets none; known is false before
// the proxies are read.
func proxyDirect(list []*systemv1.Proxy, id string) (direct, known bool) {
	switch id {
	case "":
		return true, true
	case systemProxyID:
		for _, p := range list {
			if p.GetSystem() {
				return p.GetKind() == systemv1.ProxyKind_PROXY_KIND_UNSPECIFIED, true
			}
		}
		return false, false
	}
	return false, true
}

// pluginCatalogs builds the catalogs' page: their addresses, to remove,
// and adding one.
func (a *App) pluginCatalogs() {
	st := &a.settingsState.admin.plugins
	ss := &a.settingsState.admin.server
	a.backTo(style.T("settings.plugins"), pluginsPath("", false))
	sectionHeader(style.T("plugins.catalogs"), style.T("plugins.catalogsMessage"))
	t := adminTask(a, &ss.catalogs, "plugin-catalogs", func(ctx context.Context, s string) ([]string, error) {
		res, err := a.pluginService(s).GetPluginCatalogs(ctx, &systemv1.GetPluginCatalogsRequest{})
		return res.GetUrls(), err
	})
	list := t.value
	busy := ss.busy != ""
	set := func(urls []string, done func()) {
		st.err = nil
		a.saveSettings(func(ctx context.Context, server string) error {
			_, err := a.pluginService(server).UpdatePluginCatalogs(ctx, systemv1.UpdatePluginCatalogsRequest_builder{Urls: urls}.Build())
			return err
		}, func(err error) {
			st.err = err
			if err == nil && done != nil {
				done()
			}
		})
	}
	group("catalogs", "", "", func(g *settingsGroup) {
		for _, u := range list {
			urlStr := u
			g.row(urlStr, "", nil, func() {
				dangerButton(style.T("plugins.removeCatalog"), busy, func() {
					set(slices.DeleteFunc(slices.Clone(list), func(o string) bool { return o == urlStr }), nil)
					a.dirty()
				})
			})
		}
		g.block(func() {
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				doAdd := func() {
					u := strings.TrimSpace(st.catalogURL)
					if u != "" && !slices.Contains(list, u) && !busy {
						set(append(slices.Clone(list), u), func() { st.catalogURL = "" })
						a.dirty()
					}
				}
				ui.TextInput(bindStringDirty(&st.catalogURL)).Placeholder(style.T("plugins.catalogAddress")).OnSubmit(doAdd).Style(mygostyle.Grow(1)).Label(style.T("plugins.catalogAddress"))
				u := strings.TrimSpace(st.catalogURL)
				ok := u != "" && !slices.Contains(list, u) && !busy
				smallButton(style.T("plugins.addCatalog"), !ok, doAdd)
			})
		})
	})
	if st.err != nil {
		footnote(errorMessage(st.err), true)
	}
}

// pluginConfigState is the state of a plugin's configuration and its
// container dependencies.
type pluginConfigState struct {
	config task[string]
	// plugin is whose configuration value holds, as edited; saved is the
	// JSON stored, to tell a change by.
	plugin  string
	value   any
	saved   string
	saving  bool
	done    bool
	err     error
	options map[string]*task[[]*systemv1.PluginConfigOption]
	form    schemaFormState

	containers task[[]*systemv1.PluginContainer]
	// chosen is how each dependency is to run, by name, and address the
	// one it is given; busy the dependency being set.
	chosen       map[string]pluginv1.ContainerMode
	address      map[string]string
	busy         string
	containerErr map[string]error
	// recreating holds the proxy a managed container is recreated to take,
	// once confirmed, of the dependency named recreatingName.
	recreating     *string
	recreatingName string
	// places are the server's folders each managed dependency mounts and
	// the port it publishes for peers, as edited, by name.
	places map[string]*containerPlaces
}

// containerPlaces are a managed container dependency's folders and peer
// port as edited, and the container they were drafted from.
type containerPlaces struct {
	from     *systemv1.PluginContainer
	folders  map[string]string
	peerPort string
}

func containerPlacesOf(p *systemv1.PluginContainer) *containerPlaces {
	return &containerPlaces{from: p, folders: maps.Clone(p.GetFolders()), peerPort: strconv.FormatUint(uint64(p.GetPeerPort()), 10)}
}

// changed tells whether the places differ from those saved.
func (x *containerPlaces) changed() bool {
	d := x.from.GetDependency()
	for _, f := range d.GetFolders() {
		if strings.TrimSpace(x.folders[f.GetName()]) != x.from.GetFolders()[f.GetName()] {
			return true
		}
	}
	return d.GetPeerPort() > 0 && x.peerPort != strconv.FormatUint(uint64(x.from.GetPeerPort()), 10)
}

// absoluteFolder is the pattern of a folder of the server a container
// mounts.
var absoluteFolder = regexp.MustCompile(`^(/|[A-Za-z]:[\\/])`)

// jsonText returns a configuration's JSON as compared: keys sorted, an
// empty configuration as {}.
func jsonText(v any) string {
	if v == nil {
		v = map[string]any{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func parseConfig(text string) any {
	var v any
	if text == "" || json.Unmarshal([]byte(text), &v) != nil {
		return map[string]any{}
	}
	return v
}

// pluginConfiguration builds an installed plugin's configuration: the
// form of its schema, saved by Save, and a link to its own page.
func (a *App) pluginConfiguration(id, schemaText, page string) {
	c := ui.Current()
	st := &a.settingsState.admin.plugins.config
	colors := style.Colors()
	s := parseSchema(schemaText)
	if s != nil && len(s.properties) == 0 {
		s = nil
	}
	ui.Column().Key("configuration").Style(mygostyle.Gap(8)).Children(func() {
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Padding(0, 4), mygostyle.Align(mygostyle.Center)).Children(func() {
			style.Text(ui.Text(style.T("plugins.configuration")), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1))
			if page != "" && a.opts.OpenURL != nil {
				own := strings.TrimSuffix(a.chosenServer().GetAddress(), "/") + "/plugins/" + url.PathEscape(id) + "/" + page
				b := ui.ButtonBase().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Label(style.T("plugins.openSettingsPage"))
				b.Children(func() {
					style.Text(ui.Text(style.T("plugins.openSettingsPage")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.AccentText)))
					ui.Icon(style.Icon("external", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(colors.AccentText)))
				})
				b.OnClick(func() {
					_ = a.opts.OpenURL(own)
				})
			}
		})
		if s == nil {
			return
		}
		t := adminTask(a, &st.config, "plugin-config", func(ctx context.Context, server string) (string, error) {
			res, err := a.pluginService(server).GetPluginConfig(ctx, systemv1.GetPluginConfigRequest_builder{PluginId: &id}.Build())
			return res.GetConfigJson(), err
		}, id)
		if t.err != nil {
			footnote(errorMessage(t.err), true)
			return
		}
		if !t.loaded {
			return
		}
		if st.plugin != id {
			st.plugin, st.value, st.saved, st.done, st.err, st.form = id, parseConfig(t.value), jsonText(parseConfig(t.value)), false, nil, schemaFormState{}
		}
		form := &schemaForm{c: c, state: &st.form, options: a.pluginConfigOptions(id, optionSources(s)), unset: a.containerUnset(id)}
		form.draw(s, st.value, func(v any) {
			st.value, st.done = v, false
			a.dirty()
		})
		changed := jsonText(st.value) != st.saved
		a.guardUnsaved(changed, func() { st.plugin = "" })
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			label := style.T("action.save")
			if st.saving {
				label = "…"
			}
			ui.PrimaryButton(label).Disabled(!changed || st.saving).OnClick(func() {
				a.savePluginConfig(id, jsonText(st.value))
				a.dirty()
			})
			if st.done && !changed {
				style.Text(ui.Text(style.T("plugins.configurationSaved")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			}
			if st.err != nil {
				style.Text(ui.Text(errorMessage(st.err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
			}
		})
	})
}

// savePluginConfig stores a plugin's configuration; the form then holds
// what is stored, with the IDs the server generated.
func (a *App) savePluginConfig(id, text string) {
	st := &a.settingsState.admin.plugins.config
	server := a.chosenServer().GetId()
	st.saving, st.done, st.err = true, false, nil
	go func() {
		res, err := a.pluginService(server).SetPluginConfig(a.ctx, systemv1.SetPluginConfigRequest_builder{PluginId: &id, ConfigJson: &text}.Build())
		a.opts.Update(func() {
			st.saving, st.err = false, err
			if err != nil || st.plugin != id {
				return
			}
			v := parseConfig(res.GetConfigJson())
			st.value, st.saved, st.done = v, jsonText(v), true
			a.settingsState.admin.reload++
		})
	}()
}

// pluginConfigOptions loads the options of the sources a plugin's schema
// names, and returns them by source: nil while they load or when they
// cannot be had.
func (a *App) pluginConfigOptions(id string, sources []string) func(string) []*systemv1.PluginConfigOption {
	st := &a.settingsState.admin.plugins.config
	if st.options == nil {
		st.options = map[string]*task[[]*systemv1.PluginConfigOption]{}
	}
	for _, source := range sources {
		t := st.options[source]
		if t == nil {
			t = &task[[]*systemv1.PluginConfigOption]{}
			st.options[source] = t
		}
		adminTask(a, t, "plugin-options", func(ctx context.Context, server string) ([]*systemv1.PluginConfigOption, error) {
			res, err := a.pluginService(server).ListPluginConfigOptions(ctx, systemv1.ListPluginConfigOptionsRequest_builder{PluginId: &id, Source: &source}.Build())
			return res.GetOptions(), err
		}, id, source)
	}
	return func(source string) []*systemv1.PluginConfigOption {
		t := st.options[source]
		if t == nil || !t.loaded || t.err != nil {
			return nil
		}
		if t.value == nil {
			return []*systemv1.PluginConfigOption{}
		}
		return t.value
	}
}

// pluginContainers loads a plugin's container dependencies, again every 5
// seconds, as managed ones pull and start in the background.
func (a *App) pluginContainers(id string) *task[[]*systemv1.PluginContainer] {
	st := &a.settingsState.admin.plugins.config
	return adminTask(a, &st.containers, "plugin-containers", func(ctx context.Context, server string) ([]*systemv1.PluginContainer, error) {
		res, err := a.pluginService(server).ListPluginContainers(ctx, systemv1.ListPluginContainersRequest_builder{PluginId: &id}.Build())
		return res.GetContainers(), err
	}, id, every(containersInterval))
}

// containerUnset returns whether a container dependency of the plugin is
// not set up, by its name.
func (a *App) containerUnset(id string) func(string) bool {
	st := &a.settingsState.admin.plugins.config
	return func(name string) bool {
		for _, p := range st.containers.value {
			if p.GetDependency().GetName() == name {
				return p.GetStatus().GetMode() == pluginv1.ContainerMode_CONTAINER_MODE_UNSPECIFIED
			}
		}
		return false
	}
}

// pluginContainersGroup builds an installed plugin's container
// dependencies: how each runs, its state, and the commands running it
// elsewhere.
func (a *App) pluginContainersGroup(id string) {
	colors := style.Colors()
	t := a.pluginContainers(id)
	ui.Column().Key("containers").Style(mygostyle.Gap(8)).Children(func() {
		style.Text(ui.Text(style.T("plugins.containers")), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Padding(0, 4))
		for _, p := range t.value {
			a.containerDependency(id, p)
		}
		if t.err != nil {
			footnote(errorMessage(t.err), true)
		}
	})
}

func (a *App) containerDependency(id string, p *systemv1.PluginContainer) {
	st := &a.settingsState.admin.plugins.config
	colors := style.Colors()
	d, s := p.GetDependency(), p.GetStatus()
	name := d.GetName()
	gpu := a.settingsState.admin.overview.runtime.value.GetGpu()
	mode := s.GetMode()
	if st.chosen == nil {
		st.chosen, st.address, st.containerErr = map[string]pluginv1.ContainerMode{}, map[string]string{}, map[string]error{}
	}
	chosen, ok := st.chosen[name]
	if !ok {
		chosen = mode
		st.chosen[name] = mode
		if mode == pluginv1.ContainerMode_CONTAINER_MODE_EXTERNAL {
			st.address[name] = s.GetAddress()
		}
	}
	busy := st.busy == name
	if st.places == nil {
		st.places = map[string]*containerPlaces{}
	}
	places := st.places[name]
	if places == nil || places.from != p && !places.changed() {
		places = containerPlacesOf(p)
		st.places[name] = places
	}
	set := func(m pluginv1.ContainerMode, address string, useGPU bool, proxy *string, with ...func(*systemv1.SetPluginContainerRequest_builder)) {
		server := a.chosenServer().GetId()
		st.busy, st.containerErr[name] = name, nil
		req := systemv1.SetPluginContainerRequest_builder{PluginId: &id, Name: &name, Mode: &m, UseGpu: &useGPU, Proxy: proxy}
		if address != "" {
			req.Address = &address
		}
		for _, f := range with {
			f(&req)
		}
		go func() {
			_, err := a.pluginService(server).SetPluginContainer(a.ctx, req.Build())
			a.opts.Update(func() {
				st.busy, st.containerErr[name] = "", err
				if proxy != nil {
					st.recreating = nil
				}
				a.settingsState.admin.reload++
			})
		}()
	}
	useGPU := gpu && p.GetUseGpu()
	state := ""
	if s != nil {
		state = containerState(s)
	}
	var detail []string
	for _, x := range []string{d.GetDescription(), state} {
		if x != "" {
			detail = append(detail, x)
		}
	}
	group("container-"+name, "", "", func(g *settingsGroup) {
		g.divider()
		ui.Row().Key("head").Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			ui.Column().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(224)).Children(func() {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					style.Text(ui.Text(name), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
					need := style.T("plugins.containerOptional")
					if d.GetRequired() {
						need = style.T("plugins.containerRequired")
					}
					style.Text(ui.Text(need), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(2, 8), mygostyle.Radius(999), mygostyle.Background(style.Color(colors.Fill)))
				})
				if len(detail) > 0 {
					style.Text(ui.Text(strings.Join(detail, " · ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
				}
			})
			modes := []pluginv1.ContainerMode{pluginv1.ContainerMode_CONTAINER_MODE_UNSPECIFIED, pluginv1.ContainerMode_CONTAINER_MODE_MANAGED, pluginv1.ContainerMode_CONTAINER_MODE_EXTERNAL}
			labels := []string{style.T("plugins.containerUnset"), style.T("plugins.containerManaged"), style.T("plugins.containerExternal")}
			i := max(0, slices.Index(modes, chosen))
			l := labels[i]
			selectOf(&l, labels, func(l string) {
				m := modes[slices.Index(labels, l)]
				st.chosen[name] = m
				// One whose folders are not chosen yet runs once they are saved.
				foldersSet := !slices.ContainsFunc(d.GetFolders(), func(f *pluginv1.ContainerFolder) bool { return p.GetFolders()[f.GetName()] == "" })
				if m != pluginv1.ContainerMode_CONTAINER_MODE_EXTERNAL && (m != pluginv1.ContainerMode_CONTAINER_MODE_MANAGED || foldersSet) {
					gpuOn := m == pluginv1.ContainerMode_CONTAINER_MODE_MANAGED && (d.GetGpu() == pluginv1.GpuSupport_GPU_SUPPORT_REQUIRED || useGPU)
					set(m, "", gpuOn, nil)
				}
			}).Label(style.T("plugins.containerMode")).Disabled(busy)
		})
		managed := chosen == pluginv1.ContainerMode_CONTAINER_MODE_MANAGED
		if managed && d.GetGpu() != pluginv1.GpuSupport_GPU_SUPPORT_UNSPECIFIED && gpu {
			g.row(style.T("plugins.containerUseGpu"), "", nil, func() {
				on := p.GetUseGpu()
				ui.Switch(bindBoolChange(&on, func(v bool) {
					set(pluginv1.ContainerMode_CONTAINER_MODE_MANAGED, "", v, nil)
				}), "").Label(style.T("plugins.containerUseGpu")).Disabled(busy || d.GetGpu() == pluginv1.GpuSupport_GPU_SUPPORT_REQUIRED)
			})
		}
		if managed && (len(d.GetFolders()) > 0 || d.GetPeerPort() > 0) {
			a.containerPlaces(g, d, places, mode == pluginv1.ContainerMode_CONTAINER_MODE_MANAGED, busy, func() {
				folders := map[string]string{}
				for _, f := range d.GetFolders() {
					folders[f.GetName()] = strings.TrimSpace(places.folders[f.GetName()])
				}
				gpuOn := d.GetGpu() == pluginv1.GpuSupport_GPU_SUPPORT_REQUIRED || useGPU
				set(pluginv1.ContainerMode_CONTAINER_MODE_MANAGED, "", gpuOn, nil, func(r *systemv1.SetPluginContainerRequest_builder) {
					r.Folders = folders
					if d.GetPeerPort() > 0 {
						port, _ := strconv.ParseUint(places.peerPort, 10, 16)
						r.PeerPort = new(uint32(port))
					}
				})
			})
		}
		if managed && mode == pluginv1.ContainerMode_CONTAINER_MODE_MANAGED {
			// A container given the proxy of each request reaches sites directly.
			if !d.GetDirect() {
				list := a.proxies().value
				current := p.GetProxy()
				ids, labels := proxyChoices(list, current)
				g.row(style.T("plugins.proxy"), style.T("plugins.containerProxyDetail"), nil, func() {
					l := labels[max(0, slices.Index(ids, current))]
					selectOf(&l, labels, func(l string) {
						next := ids[slices.Index(labels, l)]
						was, wasKnown := proxyDirect(list, current)
						now, nowKnown := proxyDirect(list, next)
						if wasKnown && nowKnown && was != now {
							st.recreating, st.recreatingName = &next, name
						} else {
							set(pluginv1.ContainerMode_CONTAINER_MODE_MANAGED, "", useGPU, &next)
						}
					}).Style(mygostyle.Width(192)).Label(style.T("plugins.proxy")).Disabled(busy)
				})
			}
			if p.GetCommand() != "" {
				g.divider()
				ui.Box().Key("command").Style(mygostyle.Padding(10, 0, 0)).Children(func() {
					a.containerDisclosure(id+"/"+name+"/command", style.T("plugins.command"), p.GetCommand(), false)
				})
			}
		}
		if s.GetError() != "" {
			g.divider()
			ui.Box().Key("error").Style(mygostyle.Padding(10, 0, 0)).Children(func() {
				a.containerDisclosure(id+"/"+name+"/error", style.T("plugins.containerError"), s.GetError(), true)
			})
		}
		if chosen == pluginv1.ContainerMode_CONTAINER_MODE_EXTERNAL {
			hint := cmpOr(p.GetCommands().GetAddress(), p.GetGpuCommands().GetAddress())
			g.block(func() {
				ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
					address := st.address[name]
					doSave := func() {
						v := strings.TrimSpace(st.address[name])
						if v != "" && !busy && (mode != pluginv1.ContainerMode_CONTAINER_MODE_EXTERNAL || strings.TrimSuffix(v, "/") != s.GetAddress()) {
							set(pluginv1.ContainerMode_CONTAINER_MODE_EXTERNAL, v, false, nil)
							a.dirty()
						}
					}
					ui.TextInput(bindSignal(&address, func(v string) {
						st.address[name] = v
						a.dirty()
					})).Placeholder(cmpOr(hint, style.T("plugins.containerAddress"))).OnSubmit(doSave).Style(mygostyle.Grow(1)).Label(style.T("plugins.containerAddress"))
					v := strings.TrimSpace(address)
					ok := v != "" && !busy && (mode != pluginv1.ContainerMode_CONTAINER_MODE_EXTERNAL || strings.TrimSuffix(v, "/") != s.GetAddress())
					smallButton(style.T("action.save"), !ok, doSave)
				})
			})
			g.note(style.T("plugins.containerCommandsHint", "address", hint), false)
			containerCommands(g, style.T("plugins.containerCommands"), p.GetCommands())
			containerCommands(g, style.T("plugins.containerGpuCommands"), p.GetGpuCommands())
		}
		if err := st.containerErr[name]; err != nil {
			g.note(errorMessage(err), true)
		}
	})
	if st.recreating == nil || st.recreatingName != name {
		return
	}
	open := true
	ui.AlertDialog(bindBoolChange(&open, func(v bool) {
		if !v && !busy {
			st.recreating = nil
		}
	}), style.T("plugins.containerProxyTitle", "name", name), style.T("plugins.containerProxyMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("plugins.containerRecreate"), OnClick: func() {
			if st.recreating != nil {
				set(pluginv1.ContainerMode_CONTAINER_MODE_MANAGED, "", useGPU, st.recreating)
				a.dirty()
			}
		}},
	)
}

// containerCommands adds the commands running a container dependency
// elsewhere: docker run and Compose's service.
func containerCommands(g *settingsGroup, title string, cmds *systemv1.ContainerCommands) {
	if cmds == nil {
		return
	}
	colors := style.Colors()
	code := func(text string) {
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10), mygostyle.Radius(6), mygostyle.Background(style.Color(colors.Fill))).Children(func() {
			style.Text(ui.Text(text), style.Type().Footnote).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
		})
	}
	note := func(text string) {
		style.Text(ui.Text(text), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
	}
	// A server in a container is joined on its network, which the
	// administrator names.
	network := strings.Contains(cmds.GetDockerRun(), "<network>")
	g.divider()
	ui.Column().Key(title).Style(mygostyle.Padding(10, 16), mygostyle.Gap(6)).Children(func() {
		style.Text(ui.Text(title), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		if network {
			note(style.T("plugins.containerDockerRunNetwork", "network", "<network>"))
		} else {
			note(style.T("plugins.containerDockerRun"))
		}
		code(cmds.GetDockerRun())
		if network {
			note(style.T("plugins.containerComposeServer"))
		} else {
			note(style.T("plugins.containerCompose"))
		}
		code(cmds.GetCompose())
	})
}

// containerPlaces adds the server's folders a managed dependency mounts
// and the port it publishes for peers, saved together; running tells
// whether it runs managed already, when Save takes only changes.
func (a *App) containerPlaces(g *settingsGroup, d *pluginv1.ContainerDependency, x *containerPlaces, running, busy bool, save func()) {
	colors := style.Colors()
	if len(d.GetFolders()) > 0 {
		g.note(style.T("plugins.containerFoldersHint"), false)
	}
	for _, f := range d.GetFolders() {
		fname := f.GetName()
		g.divider()
		ui.Column().Key("folder-"+fname).Style(mygostyle.Padding(10, 16), mygostyle.Gap(6)).Children(func() {
			ui.Row().Style(mygostyle.Gap(4), mygostyle.Wrap(true)).Children(func() {
				style.Text(ui.Text(f.GetPath()), style.Type().Callout).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(style.Color(colors.TextPrimary)))
				if f.GetDescription() != "" {
					style.Text(ui.Text("· "+f.GetDescription()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				}
			})
			v := x.folders[fname]
			ui.TextInput(bindSignal(&v, func(val string) {
				if x.folders == nil {
					x.folders = map[string]string{}
				}
				x.folders[fname] = val
				a.dirty()
			})).Placeholder(style.T("plugins.containerFolderPath")).Style(mygostyle.Width(mygostyle.Fill)).Label(f.GetPath())
		})
	}
	portValid := true
	if d.GetPeerPort() > 0 {
		n, err := strconv.ParseUint(x.peerPort, 10, 32)
		portValid = err == nil && n <= 65535
		g.row(style.T("plugins.containerPeerPort"), style.T("plugins.containerPeerPortDetail"), nil, func() {
			attrs := []mygostyle.Attr{mygostyle.Width(96)}
			if !portValid {
				attrs = append(attrs, mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Danger)))
			}
			ui.TextInput(bindStringDirty(&x.peerPort)).Style(attrs...).Label(style.T("plugins.containerPeerPort"))
		})
	}
	valid := portValid && !slices.ContainsFunc(d.GetFolders(), func(f *pluginv1.ContainerFolder) bool {
		return !absoluteFolder.MatchString(strings.TrimSpace(x.folders[f.GetName()]))
	})
	g.block(func() {
		smallButton(style.T("action.save"), !valid || (running && !x.changed()) || busy, func() {
			save()
			a.dirty()
		})
	})
}

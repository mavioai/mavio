package app

import (
	"context"
	goruntime "runtime"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
)

// aboutState is the About section: the core's version and what the system
// tells, each asked once.
type aboutState struct {
	core   task[string]
	system task[System]
}

// aboutSection builds About, the settings' last section, as the other
// apps': the app, its name as the servers know it, its versions and
// license; and this device, the name and ID the servers know it by, its
// maker and model, its system and architecture.
func (a *App) aboutSection() {
	st := &a.settingsState.about
	sectionHeader(style.T("settings.about"), "")
	core := load(a, &st.core, "core", func(ctx context.Context) (string, error) {
		m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{GetVersion: &capiv1.GetVersion{}}.Build())
		return m.GetVersion(), err
	})
	system := load(a, &st.system, "system", func(ctx context.Context) (System, error) {
		if a.opts.System == nil {
			return System{}, nil
		}
		return a.opts.System(ctx), nil
	})
	d := a.opts.Device
	group("about.app", style.T("about.app"), "", func(g *settingsGroup) {
		aboutFacts(g, [][2]string{
			{style.T("about.appName"), d.GetClient()},
			{style.T("about.clientVersion"), d.GetClientVersion()},
			{style.T("about.coreVersion"), core.value},
			{style.T("about.license"), "GPL-3.0"},
		})
	})
	s := system.value
	group("about.device", style.T("about.device"), style.T("about.deviceFooter"), func(g *settingsGroup) {
		aboutFacts(g, [][2]string{
			{style.T("about.deviceName"), d.GetName()},
			{style.T("about.deviceId"), d.GetId()},
			{style.T("about.manufacturer"), s.Manufacturer},
			{style.T("about.model"), s.Model},
			{style.T("about.system"), s.Version},
			{style.T("about.architecture"), goruntime.GOARCH},
		})
	})
}

// aboutFacts adds a row of each fact known, its label and its value,
// which takes the rest of the row and wraps when it is long, as a
// device's ID.
func aboutFacts(g *settingsGroup, facts [][2]string) {
	colors := style.Colors()
	for _, f := range facts {
		if f[1] == "" {
			continue
		}
		g.divider()
		ui.Row().Key(g.rows).Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Children(func() {
			style.Text(ui.Text(f[0]), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.NoShrink(true))
			style.Text(ui.Text(f[1]), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.TextAlign(mygostyle.End)).Selectable()
		})
	}
}

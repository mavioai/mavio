package app

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// overviewState is the state of the Overview's load and containers.
type overviewState struct {
	load       task[[]*systemv1.LoadSample]
	runtime    task[*systemv1.ContainerRuntime]
	containers task[[]*systemv1.PluginContainer]
	plugins    task[[]*systemv1.Plugin]
	// shown are the containers' commands and errors shown, by key.
	shown map[string]bool
}

// The load refreshes every 2 seconds, the containers every 5, as the web
// UI's.
const (
	loadInterval       = 2 * time.Second
	containersInterval = 5 * time.Second
)

// loadColumns are the samples a graph has room for: two minutes', as the
// server keeps; loadRows the dots of a column.
const (
	loadColumns = 60
	loadRows    = 6
)

// every returns the period of length d now is in, to key what refreshes
// that often, and asks for a frame as the next begins.
func every(d time.Duration) int64 {
	c := ui.Current()
	dirty := currentDirty()
	now := c.Now()
	n := now.UnixNano() / int64(d)
	c.After(time.Unix(0, (n+1)*int64(d)).Sub(now), dirty)
	return n
}

// loadGroup builds the load of the server's computer, as the web UI's: a
// card each of its CPU, memory, disks and network, with what it is now,
// three figures more and a graph of the last two minutes.
func (a *App) loadGroup() {
	st := &a.settingsState.admin.overview
	t := adminTask(a, &st.load, "load", func(ctx context.Context, s string) ([]*systemv1.LoadSample, error) {
		res, err := a.systemService(s).GetSystemLoad(ctx, &systemv1.GetSystemLoadRequest{})
		return res.GetSamples(), err
	}, every(loadInterval))
	samples := t.value
	var now *systemv1.LoadSample
	if len(samples) > 0 {
		now = samples[len(samples)-1]
	}
	colors := style.Colors()
	group("load", style.T("overview.load"), style.T("overview.loadFooter"), func(g *settingsGroup) {
		if t.err != nil && len(samples) == 0 {
			g.note(errorMessage(t.err), true)
			return
		}
		g.divider()
		ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.Gap(1), mygostyle.Background(style.Color(colors.Border))).Children(func() {
			cpuCard(now, samples)
			memoryCard(now, samples)
			diskCard(now, samples)
			networkCard(now, samples)
		})
	})
}

// loadCard is a card of the load: its tile and title, what it is now,
// three figures more and the graph of the last samples. told is false
// where the server's system does not tell it; while no sample came, the
// figures wait.
type loadCard struct {
	icon, title string
	color       mygostyle.Color
	badge       func()
	told        bool
	value       func()
	caption     string
	stats       [3][2]string
	graph       []float64 // below 0 where a sample has no value
}

func (k loadCard) build() {
	colors := style.Colors()
	ui.Column().Key(k.title).Style(mygostyle.MinWidth(0), mygostyle.Gap(12), mygostyle.Padding(16), mygostyle.Background(style.Color(colors.Surface))).Label(k.title).Children(func() {
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Box().Style(mygostyle.Width(24), mygostyle.Height(24), mygostyle.NoShrink(true), mygostyle.Radius(6), mygostyle.Background(k.color), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
				ui.Icon(style.Icon(k.icon, true)).Style(mygostyle.Width(15), mygostyle.Height(15), mygostyle.TextColor(mygostyle.RGB(255, 255, 255)))
			})
			style.Text(ui.Text(k.title), style.Type().Headline).Style(mygostyle.TextColor(k.color), mygostyle.Grow(1))
			if k.badge != nil {
				k.badge()
			}
		})
		if !k.told {
			style.Text(ui.Text(style.T("overview.loadUnknown")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			return
		}
		ui.Row().Style(mygostyle.MinHeight(36), mygostyle.Gap(8), mygostyle.Align(mygostyle.End)).Children(func() {
			if k.value == nil {
				style.Text(ui.Text("…"), style.Type().Title2).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)))
				return
			}
			k.value()
			if k.caption != "" {
				style.Text(ui.Text(k.caption), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(0, 0, 3))
			}
		})
		ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(3, mygostyle.Fr(1))), mygostyle.Gap(8)).Children(func() {
			for _, s := range k.stats {
				ui.Column().Key(s[0]).Style(mygostyle.MinWidth(0)).Children(func() {
					style.Text(ui.Text(s[0]), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
					style.Text(ui.Text(cmpOr(s[1], "…")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.FontFeatures("tnum"), mygostyle.SingleLine(true))
				})
			}
		})
		loadDots(k.graph, k.color)
	})
}

// loadDots builds a graph of dots: a column per sample, the latest at the
// right, lit from the bottom as high as its value, from 0 to 1; columns
// without a sample stay unlit.
func loadDots(values []float64, color mygostyle.Color) {
	if len(values) > loadColumns {
		values = values[len(values)-loadColumns:]
	}
	offset := loadColumns - len(values)
	off := style.Color(style.Colors().TextSecondary).Alpha(0.12)
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.AspectRatio(loadColumns/loadRows)).Draw(func(p *ui.Painter, r ui.Rect) {
		cell := r.W / loadColumns
		var lit, unlit ui.Path
		for x := range loadColumns {
			n := 0
			if x >= offset {
				// A value above nothing lights a dot, so that activity shows.
				if v := values[x-offset]; v > 0 {
					n = max(1, int(math.Round(min(1, v)*loadRows)))
				}
			}
			for y := range loadRows {
				path := &unlit
				if loadRows-y <= n {
					path = &lit
				}
				path.Circle(r.X+float32(x)*cell+cell/2, r.Y+float32(y)*cell+cell/2, cell*1.7/6)
			}
		}
		p.FillPath(&unlit, off)
		p.FillPath(&lit, color)
	})
}

// bigFigure builds a figure large, its unit small, and what follows it.
func bigFigure(text, after string) {
	colors := style.Colors()
	digits, unit := text, ""
	if m := figureParts.FindStringSubmatch(text); m != nil {
		digits, unit = m[1]+strings.TrimSpace(m[2]), strings.TrimSpace(m[3])
	}
	ui.Row().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.End)).Children(func() {
		style.Text(ui.Text(digits), style.Type().Title2).Style(mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(style.Color(colors.TextPrimary)))
		if unit != "" {
			style.Text(ui.Text(unit), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(0, 0, 2))
		}
		if after != "" {
			style.Text(ui.Text(after), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(0, 0, 3, 4))
		}
	})
}

var figureParts = regexp.MustCompile(`^([^\d]*)([\d.,\s]+)(.*)$`)

func cpuCard(now *systemv1.LoadSample, samples []*systemv1.LoadSample) {
	k := loadCard{icon: "cpu", color: mygostyle.RGB(0x00, 0x7A, 0xFF), title: style.T("overview.cpu"), told: now == nil || now.HasCpu()}
	k.stats = [3][2]string{{style.T("overview.cpuUser")}, {style.T("overview.cpuSystem")}, {style.T("overview.byServer")}}
	if l := now.GetCpu(); now.HasCpu() {
		k.value = func() { bigFigure(percentOf(l.GetUser()+l.GetSystem()), "") }
		k.stats[0][1], k.stats[1][1], k.stats[2][1] = percentOf(l.GetUser()), percentOf(l.GetSystem()), percentOf(l.GetServer())
	}
	for _, s := range samples {
		v := -1.0
		if s.HasCpu() {
			v = s.GetCpu().GetUser() + s.GetCpu().GetSystem()
		}
		k.graph = append(k.graph, v)
	}
	k.build()
}

func memoryCard(now *systemv1.LoadSample, samples []*systemv1.LoadSample) {
	k := loadCard{icon: "memory", color: mygostyle.RGB(0x34, 0xC7, 0x59), title: style.T("overview.memory"), told: now == nil || now.HasMemory()}
	k.stats = [3][2]string{{style.T("overview.memoryAvailable")}, {style.T("overview.swap")}, {style.T("overview.byServer")}}
	if m := now.GetMemory(); now.HasMemory() {
		k.value = func() {
			bigFigure(capacityOf(m.GetUsedBytes()), style.T("overview.memoryOf", "total", capacityOf(m.GetTotalBytes())))
		}
		swap := "–"
		if m.GetSwapTotalBytes() > 0 {
			swap = capacityOf(m.GetSwapUsedBytes())
		}
		k.stats[0][1], k.stats[1][1], k.stats[2][1] = capacityOf(m.GetTotalBytes()-m.GetUsedBytes()), swap, capacityOf(m.GetServerBytes())
		if m.GetTotalBytes() > 0 {
			high := float64(m.GetUsedBytes())/float64(m.GetTotalBytes()) >= 0.9
			label, fg, bg := style.T("overview.memoryNormal"), mygostyle.RGB(0x24, 0x8A, 0x3D), mygostyle.RGB(0x34, 0xC7, 0x59).Alpha(0.15)
			if high {
				label, fg, bg = style.T("overview.memoryHigh"), mygostyle.RGB(0xC9, 0x34, 0x00), mygostyle.RGB(0xFF, 0x95, 0x00).Alpha(0.15)
			}
			k.badge = func() {
				ui.Box().Style(mygostyle.Padding(2, 8), mygostyle.Radius(999), mygostyle.Background(bg)).Children(func() {
					style.Text(ui.Text(label), style.Type().Caption).Style(mygostyle.TextColor(fg))
				})
			}
		}
	}
	for _, s := range samples {
		v := -1.0
		if m := s.GetMemory(); s.HasMemory() && m.GetTotalBytes() > 0 {
			v = float64(m.GetUsedBytes()) / float64(m.GetTotalBytes())
		}
		k.graph = append(k.graph, v)
	}
	k.build()
}

func diskCard(now *systemv1.LoadSample, samples []*systemv1.LoadSample) {
	colors := style.Colors()
	k := loadCard{icon: "disk", color: mygostyle.RGB(0xFF, 0x95, 0x00), title: style.T("overview.disk"), told: now == nil || now.HasDisk()}
	k.stats = [3][2]string{{style.T("overview.read")}, {style.T("overview.write")}, {style.T("overview.written")}}
	if d := now.GetDisk(); now.HasDisk() {
		k.value = func() {
			if !d.HasTotalBytes() {
				style.Text(ui.Text("–"), style.Type().Title2).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)))
				return
			}
			bigFigure(capacityOf(d.GetAvailableBytes()), style.T("overview.diskAvailable", "total", capacityOf(d.GetTotalBytes())))
		}
		k.stats[0][1], k.stats[1][1], k.stats[2][1] = "–", "–", "–"
		if d.HasReadRate() {
			k.stats[0][1] = rateOf(d.GetReadRate())
		}
		if d.HasWriteRate() {
			k.stats[1][1] = rateOf(d.GetWriteRate())
		}
		if d.HasWrittenBytes() {
			k.stats[2][1] = capacityOf(d.GetWrittenBytes())
		}
	}
	for _, s := range samples {
		v := -1.0
		if s.HasDisk() {
			v = s.GetDisk().GetReadRate() + s.GetDisk().GetWriteRate()
		}
		k.graph = append(k.graph, v)
	}
	k.graph = scaledLoad(k.graph, 1e6)
	k.build()
}

func networkCard(now *systemv1.LoadSample, samples []*systemv1.LoadSample) {
	k := loadCard{icon: "network", color: mygostyle.RGB(0x30, 0xB0, 0xC7), title: style.T("overview.network"), told: now == nil || now.HasNetwork()}
	k.caption = style.T("overview.download")
	k.stats = [3][2]string{{style.T("overview.upload")}, {style.T("overview.received")}, {style.T("overview.sent")}}
	if n := now.GetNetwork(); now.HasNetwork() {
		k.value = func() { bigFigure(rateOf(n.GetReceiveRate()), "") }
		k.stats[0][1], k.stats[1][1], k.stats[2][1] = rateOf(n.GetSendRate()), capacityOf(n.GetReceivedBytes()), capacityOf(n.GetSentBytes())
	}
	for _, s := range samples {
		v := -1.0
		if s.HasNetwork() {
			v = s.GetNetwork().GetReceiveRate() + s.GetNetwork().GetSendRate()
		}
		k.graph = append(k.graph, v)
	}
	k.graph = scaledLoad(k.graph, 1e5)
	k.build()
}

// scaledLoad returns rates as shares of the highest of them, or of floor
// when all are lower; those without a value stay without.
func scaledLoad(values []float64, floor float64) []float64 {
	top := floor
	for _, v := range values {
		top = max(top, v)
	}
	out := make([]float64, len(values))
	for i, v := range values {
		out[i] = v
		if v > 0 {
			out[i] = v / top
		}
	}
	return out
}

// percentOf returns a share from 0 to 1 as a whole percentage.
func percentOf(v float64) string { return fmt.Sprintf("%d%%", int(math.Round(v*100))) }

// rateOf returns bytes per second in kilobytes, megabytes or gigabytes as
// it is large, a decimal only below ten, as the web UI's.
func rateOf(b float64) string {
	n, unit := b/1e3, "kB/s"
	switch {
	case b >= 1e9:
		n, unit = b/1e9, "GB/s"
	case b >= 1e6:
		n, unit = b/1e6, "MB/s"
	}
	digits := 0
	if n < 10 {
		digits = 1
	}
	s := fmt.Sprintf("%.*f", digits, n)
	if digits == 1 {
		s = strings.TrimSuffix(s, ".0")
	}
	return s + " " + unit
}

// containersGroup builds the plugins' containers, as the web UI's: which
// plugin each is for, its state, the command it runs as, and why it
// failed.
func (a *App) containersGroup() {
	st := &a.settingsState.admin.overview
	t := adminTask(a, &st.containers, "containers", func(ctx context.Context, s string) ([]*systemv1.PluginContainer, error) {
		res, err := a.pluginService(s).ListContainers(ctx, &systemv1.ListContainersRequest{})
		return res.GetContainers(), err
	}, every(containersInterval))
	plugins := adminTask(a, &st.plugins, "overview-plugins", func(ctx context.Context, s string) ([]*systemv1.Plugin, error) {
		res, err := a.pluginService(s).ListPlugins(ctx, &systemv1.ListPluginsRequest{})
		return res.GetPlugins(), err
	})
	pluginName := func(id string) string {
		for _, p := range plugins.value {
			if p.GetManifest().GetId() == id {
				return cmpOr(p.GetManifest().GetName(), id)
			}
		}
		return id
	}
	group("containers", style.T("overview.containers"), "", func(g *settingsGroup) {
		if t.loaded && t.err == nil && len(t.value) == 0 {
			g.note(style.T("overview.containersNone"), false)
		}
		for _, k := range t.value {
			s := k.GetStatus()
			external := s.GetMode() == pluginv1.ContainerMode_CONTAINER_MODE_EXTERNAL
			parts := []string{style.T("overview.containerOf", "plugin", pluginName(k.GetPluginId()))}
			command := k.GetCommand()
			if k.HasStatus() {
				if external {
					parts = append(parts, style.T("overview.containerExternal", "address", s.GetAddress()))
					command = k.GetCommands().GetDockerRun()
					if k.GetUseGpu() {
						command = k.GetGpuCommands().GetDockerRun()
					}
				} else {
					parts = append(parts, containerState(s))
				}
			}
			id := k.GetPluginId() + "/" + k.GetDependency().GetName()
			g.row(k.GetDependency().GetName(), strings.Join(parts, " · "), nil, nil)
			if command != "" {
				a.containerDisclosure(id+"/command", style.T("plugins.command"), command, false)
			}
			if e := s.GetError(); e != "" {
				a.containerDisclosure(id+"/error", style.T("plugins.containerError"), e, true)
			}
		}
		if t.err != nil {
			g.note(errorMessage(t.err), true)
		}
	})
}

// containerState tells a container's state, with its download's progress.
func containerState(s *pluginv1.ContainerStatus) string {
	switch s.GetState() {
	case pluginv1.ContainerState_CONTAINER_STATE_PULLING:
		if s.GetQueued() {
			return style.T("plugins.containerQueued")
		}
		if p := s.GetProgress(); p > 0 {
			return fmt.Sprintf("%s %d%%", style.T("plugins.containerPulling"), int(p*100))
		}
		return style.T("plugins.containerPulling")
	case pluginv1.ContainerState_CONTAINER_STATE_STARTING:
		return style.T("plugins.containerStarting")
	case pluginv1.ContainerState_CONTAINER_STATE_READY:
		return style.T("plugins.containerReady")
	case pluginv1.ContainerState_CONTAINER_STATE_UNHEALTHY:
		return style.T("plugins.containerUnhealthy")
	}
	return style.T("plugins.containerUnavailable")
}

// containerDisclosure builds text of a container's, such as its command or
// error, shown when asked for.
func (a *App) containerDisclosure(id, label, text string, danger bool) {
	st := &a.settingsState.admin.overview
	colors := style.Colors()
	shown := st.shown[id]
	ui.Column().Key(id).Style(mygostyle.Padding(0, 16, 10), mygostyle.Gap(6), mygostyle.Align(mygostyle.Start)).Children(func() {
		b := ui.ButtonBase().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Label(label)
		hovered := ui.NewSignal(false)
		b.OnHover(hovered.Set)
		fg := style.Color(colors.TextSecondary)
		fgHover := hoverStyle(hovered, mygostyle.TextColor(style.Color(colors.TextPrimary)))
		b.Children(func() {
			iconStyle := []mygostyle.Attr{mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(fg), fgHover}
			if !shown {
				iconStyle = append(iconStyle, mygostyle.Rotate(-90))
			}
			ui.Icon(style.Icon("expand", false)).Style(iconStyle...)
			style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(fg), fgHover)
		})
		b.OnClick(func() {
			if st.shown == nil {
				st.shown = map[string]bool{}
			}
			st.shown[id] = !shown
			a.dirty()
		})
		if shown {
			fg := style.Color(colors.TextPrimary)
			if danger {
				fg = style.Color(colors.Danger)
			}
			ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10), mygostyle.Radius(6), mygostyle.Background(style.Color(colors.Fill))).Children(func() {
				style.Text(ui.Text(text), style.Type().Footnote).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(fg)).Selectable()
			})
		}
	})
}

// containerEngine tells the container engine the server found, or why it
// found none, and its endpoint; empty while it loads.
func (a *App) containerEngine() (engine, endpoint string) {
	st := &a.settingsState.admin.overview
	t := adminTask(a, &st.runtime, "runtime", func(ctx context.Context, s string) (*systemv1.ContainerRuntime, error) {
		res, err := a.pluginService(s).GetContainerRuntime(ctx, &systemv1.GetContainerRuntimeRequest{})
		return res.GetRuntime(), err
	})
	rt := t.value
	if rt == nil {
		return "", ""
	}
	if !rt.GetAvailable() {
		return style.T("overview.containerEngineNone", "reason", rt.GetReason()), ""
	}
	name := map[string]string{"docker": "Docker", "podman": "Podman"}[rt.GetEngine()]
	parts := []string{cmpOr(name, rt.GetEngine()) + " " + rt.GetVersion(), "API " + rt.GetApiVersion()}
	if rt.GetRootless() {
		parts = append(parts, style.T("overview.containerEngineRootless"))
	}
	return strings.Join(parts, " · "), rt.GetEndpoint()
}

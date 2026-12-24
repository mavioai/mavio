package app

import (
	"context"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	storagev1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/storage/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// storageState is the state of the settings' Storage: the disks of the
// server's computer, its rclone, the remotes, the remote shown with its
// form, and the download clients of offline downloads.
type storageState struct {
	status    task[*storagev1.GetStatusResponse]
	disks     task[[]*storagev1.Disk]
	remotes   task[[]*storagev1.Remote]
	providers task[[]*storagev1.Provider]
	roots     map[string]*task[[]string] // each remote's root, listed to see that it is reached
	usage     map[string]*task[*storagev1.GetRemoteUsageResponse]
	folders   map[string]*task[[]string]
	qrs       map[string]*ui.SVG // the QR codes of questions' help, by the help
	form      remoteForm
	offline   offlineState
}

// remoteForm is the page of a remote, or of a new one: its settings as
// edited, and the questions of its configuration while they are answered.
type remoteForm struct {
	remote     string // the remote of the page, "new" for a new one
	name, kind string // a new one's
	values     map[string]string
	advanced   bool
	path       string // the folder shown

	question  *storagev1.ConfigQuestion
	answer    string
	scan      *helpQR // the QR code kept while rclone asks again without it
	scanState string
	waiting   bool // an answer of yes is to be sent again
	cancelled bool // cancelling, once the answer being sent is back

	busy       string
	notice     string
	err        error
	confirming bool // asks before deleting the remote
}

// offlineState is the state of a remote's offline downloads: the
// response drafted from, the draft, and whether removing them is asked.
type offlineState struct {
	downloads task[*storagev1.GetOfflineDownloadsResponse]
	from      *storagev1.GetOfflineDownloadsResponse
	draft     offlineDraft
	busy      bool
	err       error
	stopping  bool
}

// offlineDraft is a remote's offline downloads as edited; tags as typed.
type offlineDraft struct {
	folder, tags                  string
	enabled                       bool
	priority                      float64
	removeCompleted, removeFailed bool
}

func storagePath(remote string) string {
	if remote == "" {
		return "/settings/storage"
	}
	return "/settings/storage?remote=" + url.QueryEscape(remote)
}

func (a *App) storageStatus() *task[*storagev1.GetStatusResponse] {
	ss := &a.settingsState.admin.storage
	return adminTask(a, &ss.status, "storage-status", func(ctx context.Context, s string) (*storagev1.GetStatusResponse, error) {
		return a.storageService(s).GetStatus(ctx, &storagev1.GetStatusRequest{})
	})
}

func (a *App) storageRemotes() *task[[]*storagev1.Remote] {
	ss := &a.settingsState.admin.storage
	return adminTask(a, &ss.remotes, "storage-remotes", func(ctx context.Context, s string) ([]*storagev1.Remote, error) {
		res, err := a.storageService(s).ListRemotes(ctx, &storagev1.ListRemotesRequest{})
		return res.GetRemotes(), err
	})
}

func (a *App) storageProviders() *task[[]*storagev1.Provider] {
	ss := &a.settingsState.admin.storage
	return adminTask(a, &ss.providers, "storage-providers", func(ctx context.Context, s string) ([]*storagev1.Provider, error) {
		res, err := a.storageService(s).ListProviders(ctx, &storagev1.ListProvidersRequest{})
		return res.GetProviders(), err
	})
}

func (a *App) storageSection(r *ui.Route) {
	switch remote := r.Query("remote"); remote {
	case "":
		a.storageList()
	case "new":
		a.newRemote()
	default:
		a.remotePage(remote)
	}
}

func (a *App) storageList() {
	ss := &a.settingsState.admin.storage
	sectionHeader(style.T("settings.storage"), style.T("storage.message"))
	status := a.storageStatus()
	disks := adminTask(a, &ss.disks, "disks", func(ctx context.Context, s string) ([]*storagev1.Disk, error) {
		res, err := a.storageService(s).ListDisks(ctx, &storagev1.ListDisksRequest{})
		return res.GetDisks(), err
	})
	group("disks", style.T("storage.disks"), style.T("storage.disksFooter"), func(g *settingsGroup) {
		for _, d := range disks.value {
			diskRow(g, d)
		}
		switch {
		case disks.err != nil:
			g.note(errorMessage(disks.err), true)
		case disks.loaded && len(disks.value) == 0:
			g.note(style.T("storage.noDisks"), false)
		}
	})
	available := status.value.GetAvailable()
	var remotes []*storagev1.Remote
	if available {
		rt, providers := a.storageRemotes(), a.storageProviders()
		remotes = rt.value
		group("remotes", style.T("storage.remotes"), style.T("storage.remotesFooter"), func(g *settingsGroup) {
			sorted := slices.Clone(remotes)
			slices.SortFunc(sorted, func(x, y *storagev1.Remote) int {
				return strings.Compare(strings.ToLower(x.GetName()), strings.ToLower(y.GetName()))
			})
			for _, r := range sorted {
				a.remoteRow(g, r, kindOf(providers.value, r.GetType()))
			}
			switch {
			case rt.err != nil:
				g.note(errorMessage(rt.err), true)
			case rt.loaded && len(remotes) == 0:
				g.note(style.T("storage.noRemotes"), false)
			}
			g.addRow(style.T("storage.add"), func() {
				a.router.Push(storagePath("new"))
			})
		})
	}
	// Without rclone there are no remotes; the Overview tells of it.
	if status.loaded && status.err == nil && !available {
		group("remotes", style.T("storage.remotes"), "", func(g *settingsGroup) {
			g.note(cmpOr(status.value.GetError(), style.T("storage.unavailable")), true)
		})
	}
}

// diskKinds are the tile and name of each kind of disk.
var diskKinds = map[storagev1.DiskKind]struct {
	icon  string
	color mygostyle.Color
	label string
}{
	storagev1.DiskKind_DISK_KIND_UNSPECIFIED: {"disk", mygostyle.RGB(0x8E, 0x8E, 0x93), "storage.diskUnknown"},
	storagev1.DiskKind_DISK_KIND_SSD:         {"disk", mygostyle.RGB(0x5E, 0x5C, 0xE6), "storage.diskSsd"},
	storagev1.DiskKind_DISK_KIND_HDD:         {"disk", mygostyle.RGB(0x5E, 0x5C, 0xE6), "storage.diskHdd"},
	storagev1.DiskKind_DISK_KIND_NETWORK:     {"network", mygostyle.RGB(0x00, 0x7A, 0xFF), "storage.diskNetwork"},
	storagev1.DiskKind_DISK_KIND_CLOUD:       {"cloud", mygostyle.RGB(0x30, 0xB0, 0xC7), "storage.diskCloud"},
}

// diskRow adds a disk of the server's computer: its name or path, its kind
// and file system, and how much of it is used.
func diskRow(g *settingsGroup, d *storagev1.Disk) {
	colors := style.Colors()
	k := diskKinds[d.GetKind()]
	g.divider()
	ui.Row().Key(d.GetPath()).Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		sectionTile(k.icon, k.color)
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				style.Text(ui.Text(cmpOr(d.GetName(), d.GetPath())), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.MaxLines(1), mygostyle.Grow(1), mygostyle.MinWidth(0))
				facts := style.T(k.label)
				if d.GetFileSystem() != "" {
					facts += " · " + d.GetFileSystem()
				}
				style.Text(ui.Text(facts), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.NoShrink(true))
			})
			if d.GetName() != "" {
				style.Text(ui.Text(d.GetPath()), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.MaxLines(1)).Selectable()
			}
			if d.HasTotalBytes() {
				usageBar(d.GetUsedBytes(), d.GetTotalBytes())
			} else {
				style.Text(ui.Text(style.T("storage.noAnswer")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)))
			}
		})
	})
}

// usageBar builds a bar of how much of a disk or a remote is used, orange
// when nearly full and red when full, and its sizes.
func usageBar(used, total int64) {
	colors := style.Colors()
	share := 0.0
	if total > 0 {
		share = min(1, float64(used)/float64(total))
	}
	color := mygostyle.RGB(0x00, 0x7A, 0xFF)
	switch {
	case share >= 0.95:
		color = style.Color(colors.Danger)
	case share >= 0.85:
		color = mygostyle.RGB(0xFF, 0x95, 0x00)
	}
	text := style.T("storage.usage", "used", capacityOf(used), "total", capacityOf(total))
	ui.Column().Style(mygostyle.Gap(4), mygostyle.Margin(6, 0, 0)).Children(func() {
		ui.Row().Style(mygostyle.Height(6), mygostyle.Radius(3), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(colors.Fill))).Label(text).Children(func() {
			if share > 0 {
				ui.Box().Style(mygostyle.Height(6), mygostyle.Grow(float32(share)), mygostyle.Radius(3), mygostyle.Background(color))
			}
			if share < 1 {
				ui.Box().Style(mygostyle.Height(6), mygostyle.Grow(float32(1-share)))
			}
		})
		style.Text(ui.Text(text), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
	})
}

// capacityOf returns a disk's or a remote's size in terabytes, gigabytes
// or megabytes as it is large, as file managers tell them.
func capacityOf(n int64) string {
	v, unit := float64(n)/1e6, "MB"
	switch {
	case n >= 1e12:
		v, unit = float64(n)/1e12, "TB"
	case n >= 1e9:
		v, unit = float64(n)/1e9, "GB"
	}
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) + " " + unit
}

// remoteRow adds a remote, with a dot telling whether the server reaches
// it: listing its root, green when that succeeds and red, with the error,
// when it fails, as a remote whose login expired does; and how much of it
// is used, where its backend tells.
func (a *App) remoteRow(g *settingsGroup, r *storagev1.Remote, kind string) {
	ss := &a.settingsState.admin.storage
	colors := style.Colors()
	name := r.GetName()
	root := adminTask(a, taskIn(&ss.roots, name), "root", func(ctx context.Context, s string) ([]string, error) {
		path := "remote:" + name + ":"
		res, err := a.storageService(s).ListFolders(ctx, storagev1.ListFoldersRequest_builder{Path: &path}.Build())
		return res.GetFolders(), err
	}, name)
	usage := adminTask(a, taskIn(&ss.usage, name), "usage", func(ctx context.Context, s string) (*storagev1.GetRemoteUsageResponse, error) {
		return a.storageService(s).GetRemoteUsage(ctx, storagev1.GetRemoteUsageRequest_builder{Remote: &name}.Build())
	}, name)
	u := usage.value
	used, hasUsed := u.GetUsedBytes(), u.HasUsedBytes()
	if !hasUsed && u.HasTotalBytes() && u.HasFreeBytes() {
		used, hasUsed = u.GetTotalBytes()-u.GetFreeBytes(), true
	}
	state, mark := style.T("storage.checking"), style.Color(colors.Fill)
	switch {
	case root.err != nil:
		state, mark = style.T("storage.unreached"), style.Color(colors.Danger)
	case root.loaded:
		state, mark = style.T("storage.reached"), mygostyle.RGB(0x34, 0xC7, 0x59)
	}
	g.divider()
	b := ui.ButtonBase().Key(name).Style(
		mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
	).Label(name)
	b.Children(func() {
		sectionTile("cloud", mygostyle.RGB(0x30, 0xB0, 0xC7))
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				style.Text(ui.Text(name), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.MaxLines(1), mygostyle.Shrink(1), mygostyle.MinWidth(0))
				ui.Box().Style(mygostyle.Width(6), mygostyle.Height(6), mygostyle.NoShrink(true), mygostyle.Radius(3), mygostyle.Background(mark)).Label(state)
			})
			style.Text(ui.Text(kind), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.MaxLines(1))
			switch {
			case root.err != nil:
				style.Text(ui.Text(errorMessage(root.err)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger)), mygostyle.MaxLines(2))
			case !hasUsed:
			case u.GetTotalBytes() > 0:
				usageBar(used, u.GetTotalBytes())
			default:
				style.Text(ui.Text(style.T("storage.used", "used", capacityOf(used))), style.Type().Footnote).
					Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			}
		})
		ui.Icon(style.Icon("forward", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true), mygostyle.TextColor(style.Color(colors.TextTertiary)))
	})
	b.OnClick(func() {
		a.router.Push(storagePath(name))
		a.dirty()
	})
}

// kindKeys are the keys of the kinds of remotes whose names are not
// camelCase as they are.
var kindKeys = map[string]string{"b2": "backblaze", "cloud115": "cloudOneFifteen", "cloud123": "cloudOneTwentyThree", "s3": "amazon"}

var spacedWord = regexp.MustCompile(` (\w)`)

// kindOf returns a kind of remote's name in the UI's language, else as
// rclone describes it.
func kindOf(providers []*storagev1.Provider, typ string) string {
	k, ok := kindKeys[typ]
	if !ok {
		k = spacedWord.ReplaceAllStringFunc(typ, func(s string) string { return strings.ToUpper(s[1:]) })
	}
	key := "storage.provider." + k
	if s := style.T(key); s != key {
		return s
	}
	for _, p := range providers {
		if p.GetName() == typ && p.GetDescription() != "" {
			return p.GetDescription()
		}
	}
	return typ
}

// providerMatches reports whether an rclone provider filter, "AWS,Ceph"
// or "!AWS,Ceph", takes a provider.
func providerMatches(filter, provider string) bool {
	if filter == "" {
		return true
	}
	negated := strings.HasPrefix(filter, "!")
	list := strings.Split(strings.TrimPrefix(filter, "!"), ",")
	for i := range list {
		list[i] = strings.TrimSpace(list[i])
	}
	return slices.Contains(list, provider) != negated
}

// providerOf returns the provider values choose among a kind's.
func providerOf(options []*storagev1.Option, values map[string]string) string {
	if v, ok := values["provider"]; ok {
		return v
	}
	for _, o := range options {
		if o.GetName() == "provider" {
			return o.GetDefaultValue()
		}
	}
	return ""
}

// shownOptions returns the options of a kind shown for the values set:
// those its provider takes.
func shownOptions(options []*storagev1.Option, values map[string]string, advanced bool) []*storagev1.Option {
	provider := providerOf(options, values)
	var shown []*storagev1.Option
	for _, o := range options {
		if (advanced || !o.GetAdvanced() || o.GetRequired()) && providerMatches(o.GetProvider(), provider) {
			shown = append(shown, o)
		}
	}
	return shown
}

// changedValues returns the values to send: those set, differing from
// their defaults.
func changedValues(options []*storagev1.Option, values map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range values {
		i := slices.IndexFunc(options, func(o *storagev1.Option) bool { return o.GetName() == k })
		if i < 0 {
			if v != "" {
				out[k] = v
			}
			continue
		}
		def := options[i].GetDefaultValue()
		if v != def && (v != "" || def == "") && strings.TrimSpace(v) != "" {
			out[k] = v
		}
	}
	return out
}

// optionControl builds the control of an option's value, set or else
// its default, calling onChange with a new value.
func optionControl(o *storagev1.Option, value string, set bool, provider, placeholder string, onChange func(string)) {
	dirty := currentDirty()
	var examples []*storagev1.Example
	for _, e := range o.GetExamples() {
		if providerMatches(e.GetProvider(), provider) {
			examples = append(examples, e)
		}
	}
	current := value
	if !set {
		current = o.GetDefaultValue()
	}
	if placeholder == "" {
		placeholder = o.GetDefaultValue()
	}
	if o.GetType() == "bool" {
		on := current == "true"
		ui.Switch(bindBoolChange(&on, func(v bool) {
			onChange(strconv.FormatBool(v))
		}), o.GetName())
		return
	}
	if len(examples) > 0 && o.GetExclusive() {
		var values, labels []string
		for _, e := range examples {
			label := e.GetValue()
			if h, _, _ := strings.Cut(e.GetHelp(), "\n"); h != "" {
				label += " — " + h
			}
			values, labels = append(values, e.GetValue()), append(labels, label)
		}
		if !slices.Contains(values, current) {
			values, labels = append([]string{current}, values...), append([]string{cmpOr(current, "—")}, labels...)
		}
		v := current
		chooseString(o.GetName(), &v, values, labels, onChange)
		return
	}
	v := value
	if !set {
		v = ""
	}
	sig := bindSignal(&v, func(val string) {
		onChange(val)
		dirty()
	})
	if len(examples) > 0 && !o.GetPassword() {
		suggestions := make([]string, len(examples))
		for i, e := range examples {
			suggestions[i] = e.GetValue()
		}
		ui.Autocomplete(sig, suggestions).Placeholder(placeholder).Style(mygostyle.Width(288)).Label(o.GetName())
	} else {
		in := ui.TextInput(sig).Placeholder(placeholder)
		if o.GetPassword() {
			in = in.Password(true)
		}
		in.Style(mygostyle.Width(288)).Label(o.GetName())
	}
}

// optionsGroup builds a remote's settings: its kind's options, with
// those rarely changed behind a switch; placeholder names the
// placeholder of an option, if not its default.
func optionsGroup(options []*storagev1.Option, values map[string]string, advanced *bool, placeholder func(o *storagev1.Option) string, changed func()) {
	colors := style.Colors()
	provider := providerOf(options, values)
	group("options", style.T("storage.settings"), style.T("storage.settingsFooter"), func(g *settingsGroup) {
		for _, o := range shownOptions(options, values, *advanced) {
			g.divider()
			ui.Row().Key(o.GetName()).Style(mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(240), mygostyle.Gap(2)).Children(func() {
					ui.Row().Children(func() {
						style.Text(ui.Text(o.GetName()), style.Type().Body).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(style.Color(colors.TextPrimary)))
						if o.GetRequired() {
							style.Text(ui.Text(" *"), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.Danger)))
						}
					})
					if help := strings.TrimSpace(o.GetHelp()); help != "" {
						style.Text(ui.Text(help), style.Type().Caption).Style(mygostyle.FontWeight(400), mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
					}
				})
				p := ""
				if placeholder != nil {
					p = placeholder(o)
				}
				value, set := values[o.GetName()]
				optionControl(o, value, set, provider, p, func(v string) {
					values[o.GetName()] = v
					changed()
				})
			})
		}
		if slices.ContainsFunc(options, func(o *storagev1.Option) bool { return o.GetAdvanced() && !o.GetRequired() }) {
			g.switchRow(style.T("storage.advanced"), "", advanced)
		}
	})
}

// remoteName is the pattern of remotes' names.
var remoteName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+@-]*$`)

func (a *App) newRemote() {
	ss := &a.settingsState.admin.storage
	f := &ss.form
	if f.remote != "new" {
		*f = remoteForm{remote: "new", values: map[string]string{}}
	}
	a.backTo(style.T("settings.storage"), storagePath(""))
	name := strings.TrimSpace(f.name)
	if f.question != nil {
		sectionHeader(name, style.T("storage.questionMessage"))
		a.questionStep(name, true)
		return
	}
	sectionHeader(style.T("storage.new"), "")
	providers, remotes := a.storageProviders(), a.storageRemotes()
	sorted := slices.Clone(providers.value)
	slices.SortFunc(sorted, func(x, y *storagev1.Provider) int {
		return strings.Compare(strings.ToLower(kindOf(nil, x.GetName())), strings.ToLower(kindOf(nil, y.GetName())))
	})
	taken := slices.ContainsFunc(remotes.value, func(r *storagev1.Remote) bool { return r.GetName() == name })
	group("remote", "", "", func(g *settingsGroup) {
		detail := style.T("storage.nameDetail")
		if taken {
			detail = style.T("storage.nameTaken")
		}
		g.row(style.T("storage.name"), detail, nil, func() {
			ui.TextInput(bindStringDirty(&f.name)).Style(mygostyle.Width(288)).Label(style.T("storage.name"))
		})
		g.row(style.T("storage.kind"), "", nil, func() {
			values, labels := []string{""}, []string{style.T("storage.chooseKind")}
			for _, p := range sorted {
				values, labels = append(values, p.GetName()), append(labels, fmt.Sprintf("%s (%s)", kindOf(providers.value, p.GetName()), p.GetName()))
			}
			chooseString(style.T("storage.kind"), &f.kind, values, labels, func(string) {
				f.values, f.advanced = map[string]string{}, false
			})
		})
		if providers.err != nil {
			g.note(errorMessage(providers.err), true)
		}
	})
	i := slices.IndexFunc(sorted, func(p *storagev1.Provider) bool { return p.GetName() == f.kind })
	var provider *storagev1.Provider
	if i >= 0 {
		provider = sorted[i]
		optionsGroup(provider.GetOptions(), f.values, &f.advanced, nil, func() {})
	}
	missing := provider == nil || slices.ContainsFunc(shownOptions(provider.GetOptions(), f.values, false), func(o *storagev1.Option) bool {
		v, ok := f.values[o.GetName()]
		if !ok {
			v = o.GetDefaultValue()
		}
		return o.GetRequired() && v == ""
	})
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("storage.create")
		if f.busy == "create" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!remoteName.MatchString(name) || taken || missing || f.busy != "").OnClick(func() {
			typ, params := f.kind, changedValues(provider.GetOptions(), f.values)
			a.remoteAction("create", func(ctx context.Context, s string) (*storagev1.ConfigQuestion, error) {
				res, err := a.storageService(s).CreateRemote(ctx, storagev1.CreateRemoteRequest_builder{Name: &name, Type: &typ, Parameters: params}.Build())
				return res.GetQuestion(), err
			}, func(q *storagev1.ConfigQuestion) {
				if q != nil {
					a.askQuestion(q)
					return
				}
				a.replace(storagePath(name))
			})
			a.dirty()
		})
		if f.err != nil {
			dangerText(errorMessage(f.err))
		}
	})
}

// remoteAction runs a change of the remote's form in the background,
// what showing busy until it ends; done takes the question the
// configuration asks next on the main thread, if it succeeded.
func (a *App) remoteAction(what string, fn func(ctx context.Context, server string) (*storagev1.ConfigQuestion, error), done func(q *storagev1.ConfigQuestion)) {
	ss := &a.settingsState.admin.storage
	f := &ss.form
	f.busy, f.err, f.notice = what, nil, ""
	server := a.chosenServer().GetId()
	go func() {
		q, err := fn(a.ctx, server)
		a.opts.Update(func() {
			f.busy = ""
			if err != nil {
				f.err = err
				return
			}
			a.settingsState.admin.reload++
			done(q)
		})
	}()
}

// askQuestion shows a question of the remote's configuration.
func (a *App) askQuestion(q *storagev1.ConfigQuestion) {
	f := &a.settingsState.admin.storage.form
	f.question, f.answer, f.cancelled, f.waiting = q, q.GetOption().GetDefaultValue(), false, false
}

func (a *App) remotePage(name string) {
	ss := &a.settingsState.admin.storage
	f := &ss.form
	if f.remote != name {
		*f = remoteForm{remote: name, path: "remote:" + name + ":"}
	}
	a.backTo(style.T("settings.storage"), storagePath(""))
	remotes, providers := a.storageRemotes(), a.storageProviders()
	if f.question != nil {
		sectionHeader(name, style.T("storage.questionMessage"))
		a.questionStep(name, false)
		return
	}
	if taskStatus(remotes, func() { ss.remotes.key = "" }, nil) {
		return
	}
	i := slices.IndexFunc(remotes.value, func(r *storagev1.Remote) bool { return r.GetName() == name })
	if i < 0 {
		sectionHeader(name, "")
		secondaryText(style.T("storage.noRemote"))
		return
	}
	remote := remotes.value[i]
	sectionHeader(name, kindOf(providers.value, remote.GetType()))
	if providers.err != nil {
		dangerText(errorMessage(providers.err))
	}
	if j := slices.IndexFunc(providers.value, func(p *storagev1.Provider) bool { return p.GetName() == remote.GetType() }); j >= 0 {
		a.remoteForm(remote, providers.value[j])
	}
	a.offlineDownloads(name)
	a.remoteFolders(name)
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		dangerButton(style.T("storage.remove"), f.busy != "", func() {
			f.confirming = true
		})
		if f.busy == "delete" {
			secondaryText("…")
		}
	})
	ui.AlertDialog(bindBool(&f.confirming), style.T("storage.removeConfirm", "name", name), style.T("storage.removeDetail"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("storage.remove"), OnClick: func() {
			a.remoteAction("delete", func(ctx context.Context, s string) (*storagev1.ConfigQuestion, error) {
				_, err := a.storageService(s).DeleteRemote(ctx, storagev1.DeleteRemoteRequest_builder{Name: &name}.Build())
				return nil, err
			}, func(*storagev1.ConfigQuestion) { a.replace(storagePath("")) })
			a.dirty()
		}},
	)
}

// remoteForm builds a remote's settings, saved, or configured again.
// Secrets are never listed: an empty one keeps what is set.
func (a *App) remoteForm(remote *storagev1.Remote, provider *storagev1.Provider) {
	f := &a.settingsState.admin.storage.form
	if f.values == nil {
		f.values = maps.Clone(remote.GetParameters())
		if f.values == nil {
			f.values = map[string]string{}
		}
	}
	options := provider.GetOptions()
	secret := func(o *storagev1.Option) bool { return o.GetPassword() || o.GetSensitive() }
	changes := map[string]string{}
	for k, v := range f.values {
		i := slices.IndexFunc(options, func(o *storagev1.Option) bool { return o.GetName() == k })
		if i < 0 {
			continue
		}
		if secret(options[i]) && v != "" || !secret(options[i]) && v != remote.GetParameters()[k] {
			changes[k] = v
		}
	}
	placeholder := func(o *storagev1.Option) string {
		if secret(o) {
			return style.T("storage.secretKept")
		}
		return ""
	}
	optionsGroup(options, f.values, &f.advanced, placeholder, func() { f.notice = "" })
	a.guardUnsaved(len(changes) > 0, func() { f.values = nil })
	name := remote.GetName()
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("action.save")
		if f.busy == "save" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(len(changes) == 0 || f.busy != "").OnClick(func() {
			a.updateRemote(name, changes, "storage.saved")
			a.dirty()
		})
		smallButton(style.T("storage.reconfigure"), f.busy != "", func() {
			a.updateRemote(name, map[string]string{}, "storage.reconfigured")
		})
		if f.notice != "" && len(changes) == 0 {
			secondaryText(style.T(f.notice))
		}
		if f.err != nil {
			dangerText(errorMessage(f.err))
		}
	})
}

// updateRemote changes a remote's settings, which configures it again,
// asking what it needs; notice is said once it is done.
func (a *App) updateRemote(name string, params map[string]string, notice string) {
	f := &a.settingsState.admin.storage.form
	a.remoteAction("save", func(ctx context.Context, s string) (*storagev1.ConfigQuestion, error) {
		res, err := a.storageService(s).UpdateRemote(ctx, storagev1.UpdateRemoteRequest_builder{Name: &name, Parameters: params}.Build())
		if err == nil && res.GetQuestion() == nil {
			a.opts.Update(func() { f.values = maps.Clone(res.GetRemote().GetParameters()) })
		}
		return res.GetQuestion(), err
	}, func(q *storagev1.ConfigQuestion) {
		if q != nil {
			a.askQuestion(q)
			return
		}
		f.notice = notice
	})
}

// questionStep builds the questions of a remote's configuration — a yes
// or no, a choice, a value, or the token of authorizing a cloud drive —
// answered until none is left. A question drawing a QR code, as 115's
// login asks, is answered yes again and again until the phone confirms
// the login, its code kept on screen while rclone asks again without it.
// Cancelling stops asking once no answer is being sent, and deletes a
// new remote, leaving an existing one as its answers left it.
func (a *App) questionStep(name string, isNew bool) {
	ss := &a.settingsState.admin.storage
	f := &ss.form
	colors := style.Colors()
	q := f.question
	o := q.GetOption()
	drawn := qrOf(o.GetHelp())
	qr := drawn
	if qr == nil && f.scan != nil && f.scanState == q.GetState() {
		qr = f.scan
	}
	confirm := o.GetType() == "bool"
	waiting := qr != nil && confirm && f.err == nil && !f.cancelled
	pending := f.busy == "answer"
	send := func(answer string) {
		state := q.GetState()
		f.busy, f.err = "answer", nil
		server := a.chosenServer().GetId()
		go func() {
			res, err := a.storageService(server).ContinueRemote(a.ctx, storagev1.ContinueRemoteRequest_builder{Name: &name, State: &state, Answer: &answer}.Build())
			a.opts.Update(func() {
				f.busy = ""
				switch {
				case f.cancelled:
					a.cancelQuestion(name, isNew)
				case err != nil:
					f.err = err
				case res.GetQuestion() == nil:
					a.settingsState.admin.reload++
					if isNew {
						a.replace(storagePath(name))
						return
					}
					f.question, f.values, f.notice = nil, nil, "storage.saved"
				default:
					if drawn != nil {
						f.scan, f.scanState = drawn, state
					}
					a.askQuestion(res.GetQuestion())
				}
			})
		}()
	}
	// Each yes waits for the last; the one sent answers the question shown.
	if waiting && !pending && !f.waiting {
		f.waiting = true
		go func() {
			select {
			case <-time.After(2500 * time.Millisecond):
			case <-a.ctx.Done():
				return
			}
			a.opts.Update(func() {
				if f.question == q && f.waiting && !f.cancelled && f.busy == "" {
					f.waiting = false
					send("true")
				}
			})
		}()
	}
	footer := ""
	if o.GetName() == "config_token" {
		footer = style.T("storage.questionFooter")
	}
	group("question", "", footer, func(g *settingsGroup) {
		g.block(func() {
			help := strings.TrimSpace(o.GetHelp())
			switch {
			case o == nil:
				secondaryText(style.T("storage.questionNone"))
			case qr != nil:
				if qr.before != "" {
					style.Text(ui.Text(qr.before), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
				}
				if svg := ss.qrSVG(qr); svg != nil {
					ui.Box().Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Padding(8), mygostyle.Radius(8), mygostyle.Background(mygostyle.RGB(255, 255, 255))).Children(func() {
						ui.Image(svg).Style(mygostyle.Width(208), mygostyle.Height(208)).Label("QR")
					})
				}
				if !f.cancelled {
					text := qr.after
					if waiting {
						text = style.T("storage.waitingScan")
					}
					style.Text(ui.Text(text), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				}
			case help != "":
				style.Text(ui.Text(help), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			}
			if o != nil && !confirm {
				optionControl(o, f.answer, true, "", "", func(v string) {
					f.answer = v
				})
			}
		})
		if q.GetError() != "" {
			g.note(q.GetError(), true)
		}
	})
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		switch {
		case waiting || f.cancelled:
		case confirm:
			yes, no := style.T("storage.yes"), style.T("storage.no")
			if o.GetDefaultValue() == "false" {
				ui.PrimaryButton(no).Disabled(pending).OnClick(func() {
					send("false")
					a.dirty()
				})
				smallButton(yes, pending, func() {
					send("true")
				})
			} else {
				ui.PrimaryButton(yes).Disabled(pending).OnClick(func() {
					send("true")
					a.dirty()
				})
				smallButton(no, pending, func() {
					send("false")
				})
			}
		default:
			label := style.T("storage.continue")
			if pending {
				label = "…"
			}
			ui.PrimaryButton(label).Disabled(pending).OnClick(func() {
				send(f.answer)
				a.dirty()
			})
		}
		label := style.T("action.cancel")
		if f.cancelled {
			label = style.T("storage.cancelling")
		}
		linkButton(label).Disabled(f.cancelled).OnClick(func() {
			if f.cancelled {
				return
			}
			f.cancelled, f.waiting = true, false
			if !pending {
				a.cancelQuestion(name, isNew)
			}
			a.dirty()
		})
		if f.err != nil {
			dangerText(errorMessage(f.err))
		}
	})
}

// cancelQuestion stops asking: a new remote is deleted, and an existing
// one is left as its answers left it.
func (a *App) cancelQuestion(name string, isNew bool) {
	f := &a.settingsState.admin.storage.form
	if !isNew {
		f.question, f.cancelled = nil, false
		return
	}
	server := a.chosenServer().GetId()
	go func() {
		_, _ = a.storageService(server).DeleteRemote(a.ctx, storagev1.DeleteRemoteRequest_builder{Name: &name}.Build())
		a.opts.Update(func() {
			a.settingsState.admin.reload++
			f.remote = ""
			a.replace(storagePath(""))
		})
	}()
}

// helpQR is a help split around a QR code drawn in it, as rclone's
// configuration questions draw one for a terminal: rows of half blocks,
// each character two modules high, a block where a module is light. dark
// holds its modules, true where dark.
type helpQR struct {
	before, after string
	dark          [][]bool
}

// qrOf returns the QR code an option's help draws, if it draws one.
func qrOf(help string) *helpQR {
	lines := strings.Split(help, "\n")
	art := func(l string) bool {
		return len([]rune(l)) >= 21 && strings.Trim(l, " █▀▄") == "" && strings.ContainsAny(l, "█▀▄")
	}
	start := slices.IndexFunc(lines, art)
	if start < 0 {
		return nil
	}
	end := start
	for end < len(lines) && art(lines[end]) {
		end++
	}
	var dark [][]bool
	for i, l := range lines[start:end] {
		chars := []rune(l)
		top, bottom := make([]bool, len(chars)), make([]bool, len(chars))
		for j, ch := range chars {
			top[j], bottom[j] = ch != '█' && ch != '▀', ch != '█' && ch != '▄'
		}
		dark = append(dark, top)
		// An odd last row is drawn as the top halves of its line alone.
		if i < end-start-1 || strings.ContainsAny(l, "█▄") {
			dark = append(dark, bottom)
		}
	}
	if len(dark) < 21 {
		return nil
	}
	return &helpQR{
		before: strings.TrimSpace(strings.Join(lines[:start], "\n")),
		dark:   dark,
		after:  strings.TrimSpace(strings.Join(lines[end:], "\n")),
	}
}

// qrSVG returns the image of a QR code, dark on light whatever the theme,
// for a phone to scan.
func (ss *storageState) qrSVG(qr *helpQR) *ui.SVG {
	var b strings.Builder
	width := 0
	for _, row := range qr.dark {
		width = max(width, len(row))
	}
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d"><path fill="#000" d="`, width, len(qr.dark))
	for y, row := range qr.dark {
		for x, on := range row {
			if on {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	k := b.String()
	if svg, ok := ss.qrs[k]; ok {
		return svg
	}
	svg, err := ui.ParseSVG([]byte(k))
	if err != nil {
		return nil
	}
	if ss.qrs == nil {
		ss.qrs = map[string]*ui.SVG{}
	}
	ss.qrs[k] = svg
	return svg
}

// remoteFolders builds a remote's folders, to walk and to see that it is
// reached.
func (a *App) remoteFolders(name string) {
	ss := &a.settingsState.admin.storage
	f := &ss.form
	colors := style.Colors()
	root := "remote:" + name + ":"
	path := f.path
	t := adminTask(a, taskIn(&ss.folders, path), "folders", func(ctx context.Context, s string) ([]string, error) {
		res, err := a.storageService(s).ListFolders(ctx, storagev1.ListFoldersRequest_builder{Path: &path}.Build())
		return res.GetFolders(), err
	}, path)
	parent, hasParent := "", path != root
	if hasParent {
		parent = root
		if i := strings.LastIndex(path, "/"); i >= 0 {
			parent = path[:i]
		}
	}
	group("folders", style.T("storage.folders"), style.T("storage.foldersFooter"), func(g *settingsGroup) {
		g.divider()
		style.Text(ui.Text(path), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(10, 16)).Selectable()
		g.divider()
		ui.ScrollView().Key(path).Style(mygostyle.MaxHeight(320)).Children(func() {
			ui.Column().Children(func() {
				row := func(key, label, icon, to string) {
					b := ui.ButtonBase().Key(key).Style(
						mygostyle.MinHeight(44), mygostyle.Padding(0, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start),
						mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
					).Label(label)
					b.Children(func() {
						ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.NoShrink(true), mygostyle.TextColor(style.Color(colors.TextSecondary)))
						style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.MaxLines(1), mygostyle.Grow(1), mygostyle.MinWidth(0))
					})
					b.OnClick(func() {
						f.path = to
						a.dirty()
					})
				}
				if hasParent {
					row("..", style.T("libraries.parentFolder"), "back", parent)
				}
				for _, p := range t.value {
					sep := ":"
					if strings.Contains(p, "/") {
						sep = "/"
					}
					row(p, p[strings.LastIndex(p, sep)+1:], "folder", p)
				}
				note := func(text string, color mygostyle.Color) {
					style.Text(ui.Text(text), style.Type().Callout).Style(mygostyle.TextColor(color), mygostyle.Padding(12, 16)).Selectable()
				}
				switch {
				case t.err != nil:
					note(errorMessage(t.err), style.Color(colors.Danger))
				case !t.loaded:
					note("…", style.Color(colors.TextSecondary))
				case len(t.value) == 0:
					note(style.T("libraries.noFolders"), style.Color(colors.TextSecondary))
				}
			})
		})
	})
}

func offlineDraftOf(o *storagev1.OfflineDownloads) offlineDraft {
	return offlineDraft{
		folder: o.GetFolder(), tags: strings.Join(o.GetTags(), ", "),
		enabled: o.GetEnabled(), priority: float64(o.GetPriority()),
		removeCompleted: o.GetRemoveCompletedDownloads(), removeFailed: o.GetRemoveFailedDownloads(),
	}
}

func (d offlineDraft) settings() *storagev1.OfflineDownloads {
	return storagev1.OfflineDownloads_builder{
		Enabled: new(d.enabled), Priority: new(int32(max(1, d.priority))), Folder: new(strings.TrimSpace(d.folder)),
		Tags: splitList(d.tags, ","), RemoveCompletedDownloads: new(d.removeCompleted), RemoveFailedDownloads: new(d.removeFailed),
	}.Build()
}

// validOfflineFolder tells whether f is a folder below a remote's root:
// relative, without "." or "..".
func validOfflineFolder(f string) bool {
	for p := range strings.SplitSeq(strings.Trim(strings.TrimSpace(f), "/"), "/") {
		if p == "" || p == "." || p == ".." || strings.Contains(p, `\`) {
			return false
		}
	}
	return true
}

// offlineDownloads builds a remote's offline downloads, shown when its
// backend makes them: the drive downloads magnet links itself into a
// folder of the remote, as a download client named after the remote.
func (a *App) offlineDownloads(remote string) {
	off := &a.settingsState.admin.storage.offline
	t := adminTask(a, &off.downloads, "offline/"+remote, func(ctx context.Context, s string) (*storagev1.GetOfflineDownloadsResponse, error) {
		return a.storageService(s).GetOfflineDownloads(ctx, storagev1.GetOfflineDownloadsRequest_builder{Remote: &remote}.Build())
	})
	if t.err != nil {
		dangerText(errorMessage(t.err))
		return
	}
	if !t.value.GetSupported() {
		return
	}
	settings := t.value.GetSettings()
	if off.from != t.value && (off.from == nil || off.draft == offlineDraftOf(off.from.GetSettings())) {
		off.from, off.draft, off.stopping = t.value, offlineDraftOf(settings), false
	}
	update := func(next *storagev1.OfflineDownloads) {
		off.busy, off.err = true, nil
		server := a.chosenServer().GetId()
		go func() {
			_, err := a.storageService(server).UpdateOfflineDownloads(a.ctx, storagev1.UpdateOfflineDownloadsRequest_builder{Remote: &remote, Settings: next}.Build())
			a.opts.Update(func() {
				off.busy, off.err = false, err
				if err == nil {
					off.stopping = false
					a.settingsState.admin.reload++
				}
			})
		}()
	}
	busy := func(label string) string {
		if off.busy {
			return "…"
		}
		return label
	}
	group("offline", style.T("storage.offline"), style.T("storage.offlineRemoteFooter"), func(g *settingsGroup) {
		if settings == nil {
			g.block(func() {
				ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
					ui.Button(busy(style.T("storage.offlineSetUp"))).Disabled(off.busy).OnClick(func() {
						update(storagev1.OfflineDownloads_builder{Enabled: new(true), Priority: new(int32(1)), RemoveCompletedDownloads: new(true)}.Build())
						a.dirty()
					})
					if off.err != nil {
						dangerText(errorMessage(off.err))
					}
				})
			})
			return
		}
		d := &off.draft
		g.switchRow(style.T("storage.offlineEnabled"), "", &d.enabled)
		g.row(style.T("storage.offlineDownloadFolder"), style.T("storage.offlineFolderBelow"), nil, func() {
			attrs := []mygostyle.Attr{mygostyle.Width(288)}
			if !validOfflineFolder(d.folder) && strings.TrimSpace(d.folder) != "" {
				attrs = append(attrs, mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(style.Colors().Danger)))
			}
			ui.TextInput(bindStringDirty(&d.folder)).Placeholder("downloads").Style(attrs...).Label(style.T("storage.offlineDownloadFolder"))
		})
		g.row(style.T("storage.offlineTags"), style.T("storage.offlineTagsDetail"), nil, func() {
			ui.TextInput(bindStringDirty(&d.tags)).Style(mygostyle.Width(288)).Label(style.T("storage.offlineTags"))
		})
		g.row(style.T("storage.offlinePriority"), style.T("storage.offlinePriorityDetail"), nil, func() {
			ui.NumberInput(bindFloat(&d.priority), 1, 50, 1).Label(style.T("storage.offlinePriority"))
		})
		g.switchRow(style.T("storage.removeCompleted"), "", &d.removeCompleted)
		g.switchRow(style.T("storage.removeFailed"), "", &d.removeFailed)
		changed := *d != offlineDraftOf(settings)
		a.guardUnsaved(changed, func() { off.draft = offlineDraftOf(settings) })
		valid := strings.TrimSpace(d.folder) == "" || validOfflineFolder(d.folder)
		g.block(func() {
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				ui.PrimaryButton(busy(style.T("action.save"))).Disabled(!changed || !valid || off.busy).OnClick(func() {
					update(d.settings())
					a.dirty()
				})
				if off.stopping {
					dangerButton(style.T("storage.removeOfflineConfirm"), off.busy, func() {
						update(nil)
					})
					secondaryText(style.T("storage.removeOfflineDetail"))
				} else {
					dangerButton(style.T("storage.offlineStop"), false, func() {
						off.stopping = true
					})
				}
				if off.err != nil {
					dangerText(errorMessage(off.err))
				}
			})
		})
	})
}

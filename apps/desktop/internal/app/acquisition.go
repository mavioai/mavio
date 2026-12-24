package app

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// acquisitionState is the state of the settings' Acquisition: what the
// server chosen grabs releases with and by, and the form of the page
// shown.
type acquisitionState struct {
	indexers    task[*acquisitionv1.ListIndexersResponse]
	clients     task[*acquisitionv1.ListDownloadClientsResponse]
	plugins     task[[]*systemv1.Plugin]
	profiles    task[[]*acquisitionv1.QualityProfile]
	definitions map[string]*task[[]*acquisitionv1.QualityDefinition] // by kind
	formats     task[[]*acquisitionv1.CustomFormat]
	delays      task[[]*acquisitionv1.DelayProfile]
	releases    task[[]*acquisitionv1.ReleaseProfile]
	settings    task[*acquisitionv1.AcquisitionSettings]
	paths       task[*acquisitionv1.GetDownloadClientPathsResponse]
	// libraryRules are the library rules and their presets; titleRules
	// the title rules' states, every title's and items', by server and
	// item.
	libraryRules task[*acquisitionv1.ListLibraryRulesResponse]
	titleRules   map[string]*titleRulesState
	// tests are the enabled indexers' tests, by plugin and indexer, nil
	// while one runs.
	tests map[string]*indexerTest

	page  string                                     // the page the form is of, its query
	kind  int                                        // the index of the kind whose qualities are shown
	sizes map[int32]*acquisitionv1.QualityDefinition // the qualities' sizes changed

	// The quality profile or custom format edited, and as saved.
	profile, profile0 *acquisitionv1.QualityProfile
	format, format0   *acquisitionv1.CustomFormat

	editing     *string // the ID of the delay or release profile or library rule edited, "new" ("new-…") for a new one
	delay       delayDraft
	release     releaseDraft
	libraryRule libraryRuleDraft
	options     optionsForm
	requests    requestsForm
	folders     *folderDrafts // the download client's folders edited

	busy       string
	notice     string
	err        error
	confirming bool // asks before deleting the profile or format
	removing   bool // asks again before removing the entry edited
	// closing asks before the entry's form closes with its changes.
	closing closeGuard
}

// indexerTest is what testing an indexer found: how many recent releases
// it lists, or why it failed.
type indexerTest struct {
	releases int
	failure  string
	err      error
}

// testIndexers reads each enabled indexer's recent releases on its own, as
// a search of it alone without a query does.
func (a *App) testIndexers(server string, indexers []*acquisitionv1.Indexer) {
	st := &a.settingsState.admin.acquisition
	st.tests = map[string]*indexerTest{}
	for _, x := range indexers {
		if !x.GetEnabled() {
			continue
		}
		k := x.GetPluginId() + "/" + x.GetId()
		st.tests[k] = nil
		tests := st.tests
		ref := acquisitionv1.IndexerRef_builder{PluginId: new(x.GetPluginId()), IndexerId: new(x.GetId())}.Build()
		go func() {
			res, err := a.releaseService(server).SearchReleases(a.ctx, acquisitionv1.SearchReleasesRequest_builder{Indexers: []*acquisitionv1.IndexerRef{ref}}.Build())
			r := &indexerTest{releases: len(res.GetReleases())}
			switch {
			case err != nil:
				r.err = err
			case len(res.GetFailures()) > 0:
				r.failure = res.GetFailures()[0].GetMessage()
			}
			a.opts.Update(func() { tests[k] = r })
		}()
	}
}

// mediaKinds are the kinds of quality profiles and definitions, named.
var mediaKinds = []struct {
	kind  acquisitionv1.MediaKind
	title string
}{
	{acquisitionv1.MediaKind_MEDIA_KIND_MOVIE, "acquisition.movies"},
	{acquisitionv1.MediaKind_MEDIA_KIND_SERIES, "acquisition.series"},
}

func mediaKindTitle(k acquisitionv1.MediaKind) string {
	for _, m := range mediaKinds {
		if m.kind == k {
			return style.T(m.title)
		}
	}
	return ""
}

// clientProtocols names the protocols a download client takes.
func clientProtocols(x *acquisitionv1.DownloadClient) string {
	names := []string{protocolTitle(x.GetProtocol())}
	for _, p := range x.GetAdditionalProtocols() {
		names = append(names, protocolTitle(p))
	}
	return strings.Join(names, " + ")
}

func protocolTitle(p acquisitionv1.DownloadProtocol) string {
	switch p {
	case acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT:
		return style.T("acquisition.torrent")
	case acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_USENET:
		return style.T("acquisition.usenet")
	case acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_ED2K:
		return style.T("acquisition.edonkey")
	}
	return ""
}

func privacyTitle(p acquisitionv1.IndexerPrivacy) string {
	switch p {
	case acquisitionv1.IndexerPrivacy_INDEXER_PRIVACY_PUBLIC:
		return style.T("acquisition.public")
	case acquisitionv1.IndexerPrivacy_INDEXER_PRIVACY_SEMI_PRIVATE:
		return style.T("acquisition.semiPrivate")
	case acquisitionv1.IndexerPrivacy_INDEXER_PRIVACY_PRIVATE:
		return style.T("acquisition.private")
	}
	return ""
}

// joinDetail joins the parts of a row's line that are set.
func joinDetail(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " · ")
}

// leftOut tells why an indexer or download client is left out: it is
// off, or failed, until when.
func leftOut(enabled bool, failure string, until *timestamppb.Timestamp) string {
	if !enabled {
		return style.T("acquisition.off")
	}
	if until == nil || !until.AsTime().After(time.Now()) {
		return ""
	}
	return style.T("acquisition.leftOut", "when", fromNow(until.AsTime()), "failure", failure)
}

func (a *App) profileService(id string) acquisitionv1connect.ProfileServiceClient {
	return acquisitionv1connect.NewProfileServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) releaseService(id string) acquisitionv1connect.ReleaseServiceClient {
	return acquisitionv1connect.NewReleaseServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) downloadService(id string) acquisitionv1connect.DownloadServiceClient {
	return acquisitionv1connect.NewDownloadServiceClient(a.connectHTTP(), serverURL(id))
}

// acquisitionPath returns the path of a page of the settings' Acquisition,
// the list's when page is empty.
func acquisitionPath(page, id string) string {
	q := url.Values{}
	if page != "" {
		q.Set("acquisition", page)
	}
	if id != "" {
		q.Set("id", id)
	}
	if len(q) == 0 {
		return "/settings/acquisition"
	}
	return "/settings/acquisition?" + q.Encode()
}

func (a *App) qualityProfiles() *task[[]*acquisitionv1.QualityProfile] {
	st := &a.settingsState.admin.acquisition
	return adminTask(a, &st.profiles, "quality-profiles", func(ctx context.Context, s string) ([]*acquisitionv1.QualityProfile, error) {
		res, err := a.profileService(s).ListQualityProfiles(ctx, &acquisitionv1.ListQualityProfilesRequest{})
		return res.GetProfiles(), err
	})
}

func (a *App) qualityDefinitions(kind acquisitionv1.MediaKind) *task[[]*acquisitionv1.QualityDefinition] {
	st := &a.settingsState.admin.acquisition
	k := kind.String()
	return adminTask(a, taskIn(&st.definitions, k), "quality-definitions", func(ctx context.Context, s string) ([]*acquisitionv1.QualityDefinition, error) {
		res, err := a.profileService(s).ListQualityDefinitions(ctx, acquisitionv1.ListQualityDefinitionsRequest_builder{Kind: &kind}.Build())
		return res.GetDefinitions(), err
	}, k)
}

func (a *App) customFormats() *task[[]*acquisitionv1.CustomFormat] {
	st := &a.settingsState.admin.acquisition
	return adminTask(a, &st.formats, "custom-formats", func(ctx context.Context, s string) ([]*acquisitionv1.CustomFormat, error) {
		res, err := a.profileService(s).ListCustomFormats(ctx, &acquisitionv1.ListCustomFormatsRequest{})
		return res.GetFormats(), err
	})
}

func (a *App) acquisitionIndexers() *task[*acquisitionv1.ListIndexersResponse] {
	st := &a.settingsState.admin.acquisition
	return adminTask(a, &st.indexers, "indexers", func(ctx context.Context, s string) (*acquisitionv1.ListIndexersResponse, error) {
		return a.releaseService(s).ListIndexers(ctx, &acquisitionv1.ListIndexersRequest{})
	})
}

// acquisitionAction runs a change of the page shown in the background,
// what showing busy until it ends; done runs on the main thread if it
// succeeded.
func (a *App) acquisitionAction(what string, fn func(ctx context.Context, server string) error, done func()) {
	st := &a.settingsState.admin.acquisition
	st.busy, st.err, st.notice = what, nil, ""
	server := a.chosenServer().GetId()
	go func() {
		err := fn(a.ctx, server)
		a.opts.Update(func() {
			st.busy, st.err = "", err
			if err != nil {
				return
			}
			a.settingsState.admin.reload++
			if done != nil {
				done()
			}
		})
	}()
}

func (a *App) acquisitionSection(r *ui.Route) {
	st := &a.settingsState.admin.acquisition
	page, id := r.Query("acquisition"), r.Query("id")
	if k := page + "/" + id; st.page != k {
		st.page, st.sizes, st.profile, st.profile0, st.format, st.format0 = k, nil, nil, nil, nil, nil
		st.editing, st.folders, st.options, st.requests = nil, nil, optionsForm{}, requestsForm{}
		st.notice, st.err, st.confirming, st.removing = "", nil, false, false
	}
	switch page {
	case "profile":
		a.qualityProfilePage(id)
	case "qualities":
		a.qualityDefinitionsPage()
	case "formats":
		a.customFormatsPage()
	case "format":
		a.customFormatPage(id)
	case "delays":
		a.delayProfilesPage()
	case "releases":
		a.releaseProfilesPage()
	case "titleRules":
		a.titleRulesPage()
	case "libraryRules":
		a.libraryRulesPage()
	case "client":
		a.downloadClientPage(id)
	case "options":
		a.acquisitionOptionsPage()
	case "requests":
		a.requestSettingsPage()
	default:
		a.acquisitionList()
	}
}

func (a *App) acquisitionList() {
	st := &a.settingsState.admin.acquisition
	sectionHeader(style.T("settings.acquisition"), style.T("acquisition.message"))
	indexers := a.acquisitionIndexers()
	clients := adminTask(a, &st.clients, "download-clients", func(ctx context.Context, s string) (*acquisitionv1.ListDownloadClientsResponse, error) {
		return a.downloadService(s).ListDownloadClients(ctx, &acquisitionv1.ListDownloadClientsRequest{})
	})
	plugins := adminTask(a, &st.plugins, "plugins", func(ctx context.Context, s string) ([]*systemv1.Plugin, error) {
		res, err := a.pluginService(s).ListPlugins(ctx, &systemv1.ListPluginsRequest{})
		return res.GetPlugins(), err
	})
	profiles := a.qualityProfiles()
	pluginName := func(id string) string {
		for _, p := range plugins.value {
			if m := p.GetManifest(); m.GetId() == id && m.GetName() != "" {
				return m.GetName()
			}
		}
		return id
	}
	// leftOutColor is the color of an indexer's or client's tile.
	tileColor := func(enabled bool, failure string, color mygostyle.Color) mygostyle.Color {
		switch {
		case !enabled:
			return mygostyle.RGB(0x8E, 0x8E, 0x93)
		case failure != "":
			return mygostyle.RGB(0xFF, 0x95, 0x00)
		}
		return color
	}
	colors := style.Colors()
	// The result of an indexer's test under it, once tested.
	testResult := func(k string) func() {
		r, ok := st.tests[k]
		if !ok {
			return nil
		}
		return func() {
			text, color := style.T("acquisition.testing"), colors.TextSecondary
			switch {
			case r == nil:
			case r.err != nil:
				text, color = style.T("acquisition.testFailed", "message", errorMessage(r.err)), colors.Danger
			case r.failure != "":
				text, color = style.T("acquisition.testFailed", "message", r.failure), colors.Danger
			case r.releases == 0:
				text = style.T("acquisition.testEmpty")
			default:
				text, color = style.T("acquisition.testPassed", "count", r.releases), colors.Success
			}
			style.Text(ui.Text(text), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(color)))
		}
	}
	group("indexers", style.T("acquisition.indexers"), style.T("acquisition.indexersFooter"), func(g *settingsGroup) {
		enabled := false
		for _, x := range indexers.value.GetIndexers() {
			failure := leftOut(x.GetEnabled(), x.GetFailure(), x.GetDisabledUntil())
			k := x.GetPluginId() + "/" + x.GetId()
			g.linkBelow(k, "search", tileColor(x.GetEnabled(), failure, mygostyle.RGB(0x58, 0x56, 0xD6)), x.GetName(),
				joinDetail(pluginName(x.GetPluginId()), protocolTitle(x.GetProtocol()), privacyTitle(x.GetPrivacy()),
					style.T("acquisition.priority", "priority", x.GetPriority()), failure), false, testResult(k))
			enabled = enabled || x.GetEnabled()
		}
		if enabled {
			testing := slices.ContainsFunc(slices.Collect(maps.Values(st.tests)), func(r *indexerTest) bool { return r == nil })
			label := style.T("acquisition.testIndexers")
			if testing {
				label = style.T("acquisition.testing")
			}
			g.divider()
			ui.Row().Key("test").Style(mygostyle.Padding(10, 16)).Children(func() {
				smallButton(label, testing, func() {
					a.testIndexers(a.chosenServer().GetId(), indexers.value.GetIndexers())
					a.dirty()
				})
			})
		}
		failures := indexers.value.GetFailures()
		for _, f := range failures {
			g.note(pluginName(f.GetPluginId())+": "+f.GetMessage(), true)
		}
		switch {
		case indexers.err != nil:
			g.note(errorMessage(indexers.err), true)
		case indexers.loaded && len(indexers.value.GetIndexers()) == 0 && len(failures) == 0:
			g.note(style.T("acquisition.noIndexers"), false)
		}
	})
	group("clients", style.T("acquisition.clients"), style.T("acquisition.clientsFooter"), func(g *settingsGroup) {
		for _, x := range clients.value.GetClients() {
			failure := leftOut(x.GetEnabled(), x.GetFailure(), x.GetDisabledUntil())
			offline := x.GetPluginId() == offlineProvider
			provider := pluginName(x.GetPluginId())
			if offline {
				provider = style.T("storage.offline")
			}
			pid, cid := x.GetPluginId(), x.GetId()
			g.link(pid+"/"+cid, "downloads", tileColor(x.GetEnabled(), failure, mygostyle.RGB(0x34, 0xC7, 0x59)), x.GetName(),
				joinDetail(provider, clientProtocols(x),
					style.T("acquisition.priority", "priority", x.GetPriority()), failure), true, func() {
					// A remote's offline downloads are set on the remote's page.
					if offline {
						a.router.Push(storagePath(cid))
					} else {
						a.router.Push(acquisitionPath("client", pid+"/"+cid))
					}
				})
		}
		failures := clients.value.GetFailures()
		for _, plugin := range slices.Sorted(func(yield func(string) bool) {
			for k := range failures {
				if !yield(k) {
					return
				}
			}
		}) {
			g.note(pluginName(plugin)+": "+failures[plugin], true)
		}
		switch {
		case clients.err != nil:
			g.note(errorMessage(clients.err), true)
		case clients.loaded && len(clients.value.GetClients()) == 0 && len(failures) == 0:
			g.note(style.T("acquisition.noClients"), false)
		}
	})
	for _, k := range mediaKinds {
		group(k.kind.String(), style.T("acquisition.profilesOf", "kind", style.T(k.title)), "", func(g *settingsGroup) {
			var list []*acquisitionv1.QualityProfile
			for _, p := range profiles.value {
				if p.GetKind() == k.kind {
					list = append(list, p)
				}
			}
			slices.SortFunc(list, func(x, y *acquisitionv1.QualityProfile) int {
				return strings.Compare(strings.ToLower(x.GetName()), strings.ToLower(y.GetName()))
			})
			for _, p := range list {
				pid := p.GetId()
				detail := ""
				if p.GetUpgradeAllowed() {
					detail = style.T("acquisition.upgrades")
				}
				g.link(pid, "", mygostyle.Color{}, p.GetName(), detail, true, func() {
					a.router.Push(acquisitionPath("profile", pid))
				})
			}
			kind := k.kind
			g.addRow(style.T("acquisition.addProfile"), func() {
				id := "new-movie"
				if kind == acquisitionv1.MediaKind_MEDIA_KIND_SERIES {
					id = "new-series"
				}
				a.router.Push(acquisitionPath("profile", id))
			})
			if profiles.err != nil {
				g.note(errorMessage(profiles.err), true)
			}
		})
	}
	group("rules", style.T("acquisition.rules"), "", func(g *settingsGroup) {
		for _, l := range []struct {
			page, icon string
			color      mygostyle.Color
			title      string
		}{
			{"qualities", "quality", mygostyle.RGB(0xFF, 0x2D, 0x55), "qualities"},
			{"formats", "filter", mygostyle.RGB(0xAF, 0x52, 0xDE), "formats"},
			{"delays", "pending", mygostyle.RGB(0xFF, 0x95, 0x00), "delays"},
			{"releases", "sort", mygostyle.RGB(0x00, 0x7A, 0xFF), "releases"},
			{"titleRules", "selector", mygostyle.RGB(0x34, 0xC7, 0x59), "titlerules.title"},
			{"libraryRules", "folder", mygostyle.RGB(0x58, 0x56, 0xD6), "libraryrules.title"},
			{"requests", "discover", mygostyle.RGB(0x5A, 0xC8, 0xFA), "requestsettings.title"},
			{"options", "settings", mygostyle.RGB(0x8E, 0x8E, 0x93), "options.options"},
		} {
			title := l.title
			if !strings.Contains(title, ".") {
				title = "acquisition." + title
			}
			detail := title + "Detail"
			if t, ok := strings.CutSuffix(title, ".title"); ok {
				detail = t + ".detail"
			}
			page := l.page
			g.link(page, l.icon, l.color, style.T(title), style.T(detail), true, func() {
				a.router.Push(acquisitionPath(page, ""))
			})
		}
	})
}

// numberField builds a number input of a value, which set takes when it
// changes.
func numberField(label string, value, lo, hi, step float64, set func(v float64)) {
	v := value
	dirty := currentDirty()
	ui.NumberInput(bindSignal(&v, func(val float64) {
		set(val)
		dirty()
	}), lo, hi, step).Style(mygostyle.Width(128)).Label(label)
}

// moveButton builds a button moving a row up, or down.
func moveButton(up, disabled bool, onClick ...func()) ui.Element {
	colors := style.Colors()
	label := style.T("acquisition.moveDown")
	if up {
		label = style.T("acquisition.moveUp")
	}
	attrs := []mygostyle.Attr{
		mygostyle.Width(28),
		mygostyle.Height(28),
		mygostyle.NoShrink(true),
		mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
	}
	if disabled {
		attrs = append(attrs, mygostyle.Opacity(0.3))
	} else {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b := ui.ButtonBase().Style(attrs...).Label(label).Tooltip(label).Disabled(disabled)
	b.Children(func() {
		iconAttrs := []mygostyle.Attr{mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.TextSecondary))}
		if up {
			iconAttrs = append(iconAttrs, mygostyle.Rotate(180))
		}
		ui.Icon(style.Icon("expand", false)).Style(iconAttrs...)
	})
	if !disabled && len(onClick) > 0 && onClick[0] != nil {
		fn := onClick[0]
		dirty := currentDirty()
		b.OnClick(func() {
			fn()
			dirty()
		})
	}
	return b
}

// acquisitionSave builds a page's Save, labeled label, its notice once
// saved and the error of the last change.
func (a *App) acquisitionSave(label string, enabled, changed bool, save func()) {
	a.acquisitionSaveWhy(label, enabled, changed, "", save)
}

// acquisitionSaveWhy is acquisitionSave saying, beside a Save disabled
// for a change, why: why names what the change still needs. Leaving the
// page while changed asks first; discarding forgets the page's form.
func (a *App) acquisitionSaveWhy(label string, enabled, changed bool, why string, save func()) {
	st := &a.settingsState.admin.acquisition
	a.guardUnsaved(changed, func() { st.page = "" })
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		if st.busy == "save" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!enabled || st.busy != "").OnClick(func() {
			save()
		})
		if changed && !enabled && why != "" {
			secondaryText(why)
		}
		if st.notice != "" && !changed {
			secondaryText(style.T(st.notice))
		}
		if st.err != nil {
			dangerText(errorMessage(st.err))
		}
	})
}

func (a *App) qualityDefinitionsPage() {
	st := &a.settingsState.admin.acquisition
	colors := style.Colors()
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	sectionHeader(style.T("acquisition.qualities"), style.T("acquisition.qualitiesMessage"))
	labels := make([]string, len(mediaKinds))
	for i, k := range mediaKinds {
		labels[i] = style.T(k.title)
	}
	ui.Row().Children(func() {
		choose(style.T("acquisition.kind"), &st.kind, labels, func(int) {
			st.sizes, st.notice, st.err = nil, "", nil
		})
	})
	kind := mediaKinds[st.kind].kind
	t := a.qualityDefinitions(kind)
	var changed []*acquisitionv1.QualityDefinition
	for _, saved := range t.value {
		if d := st.sizes[saved.GetQuality()]; d != nil && !proto.Equal(d, saved) {
			changed = append(changed, d)
		}
	}
	const most = 1_000_000
	group("definitions", "", style.T("acquisition.qualitiesFooter"), func(g *settingsGroup) {
		g.divider()
		ui.Row().Key("head").Style(mygostyle.MinHeight(44), mygostyle.Padding(0, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			head := func(key string, width float32) {
				attrs := []mygostyle.Attr{mygostyle.TextColor(style.Color(colors.TextSecondary))}
				if width > 0 {
					attrs = append(attrs, mygostyle.Width(width))
				} else {
					attrs = append(attrs, mygostyle.Grow(1))
				}
				style.Text(ui.Text(style.T(key)), style.Type().Footnote).Style(attrs...)
			}
			head("acquisition.quality", 0)
			head("acquisition.minSize", 128)
			head("acquisition.preferredSize", 128)
			head("acquisition.maxSize", 128)
		})
		for _, saved := range t.value {
			q := saved.GetQuality()
			d := saved
			if e := st.sizes[q]; e != nil {
				d = e
			}
			set := func(f func(d *acquisitionv1.QualityDefinition)) {
				n := proto.CloneOf(d)
				f(n)
				if st.sizes == nil {
					st.sizes = map[int32]*acquisitionv1.QualityDefinition{}
				}
				st.sizes[q], st.notice = n, ""
			}
			title := d.GetTitle()
			g.divider()
			ui.Row().Key(q).Style(mygostyle.MinHeight(52), mygostyle.Padding(8, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				style.Text(ui.Text(title), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1), mygostyle.MinWidth(0))
				numberField(title+" "+style.T("acquisition.minSize"), d.GetMinSize(), 0, most, 0.1,
					func(v float64) { set(func(d *acquisitionv1.QualityDefinition) { d.SetMinSize(v) }) })
				numberField(title+" "+style.T("acquisition.preferredSize"), d.GetPreferredSize(), 0, most, 0.1,
					func(v float64) { set(func(d *acquisitionv1.QualityDefinition) { d.SetPreferredSize(v) }) })
				numberField(title+" "+style.T("acquisition.maxSize"), d.GetMaxSize(), 0, most, 0.1,
					func(v float64) { set(func(d *acquisitionv1.QualityDefinition) { d.SetMaxSize(v) }) })
			})
		}
		if t.err != nil {
			g.note(errorMessage(t.err), true)
		}
	})
	a.acquisitionSave(style.T("action.save"), len(changed) > 0, len(changed) > 0, func() {
		a.acquisitionAction("save", func(ctx context.Context, s string) error {
			_, err := a.profileService(s).UpdateQualityDefinitions(ctx, acquisitionv1.UpdateQualityDefinitionsRequest_builder{
				Kind: &kind, Definitions: changed,
			}.Build())
			return err
		}, func() { st.sizes, st.notice = nil, "acquisition.saved" })
	})
}

// itemID returns the ID an item of a quality profile is ranked by: a
// group's, else its quality's.
func itemID(it *acquisitionv1.QualityProfileItem) int32 {
	if it.GetId() != 0 {
		return it.GetId()
	}
	return it.GetQuality()
}

// qualityProfilePage builds a quality profile's page; id is "new-movie"
// or "new-series" for one to add.
func (a *App) qualityProfilePage(id string) {
	st := &a.settingsState.admin.acquisition
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	profiles := a.qualityProfiles()
	isNew := strings.HasPrefix(id, "new-")
	kind := acquisitionv1.MediaKind_MEDIA_KIND_MOVIE
	var saved *acquisitionv1.QualityProfile
	if isNew {
		if id == "new-series" {
			kind = acquisitionv1.MediaKind_MEDIA_KIND_SERIES
		}
	} else if i := slices.IndexFunc(profiles.value, func(p *acquisitionv1.QualityProfile) bool { return p.GetId() == id }); i >= 0 {
		saved = profiles.value[i]
		kind = saved.GetKind()
	}
	defs := a.qualityDefinitions(kind)
	if !isNew && profiles.loaded && profiles.err == nil && saved == nil {
		sectionHeader(style.T("acquisition.profile"), "")
		secondaryText(style.T("acquisition.noProfile"))
		return
	}
	title := saved.GetName()
	if title == "" {
		title = style.T("acquisition.newProfile")
	}
	sectionHeader(title, mediaKindTitle(kind))
	for _, err := range []error{profiles.err, defs.err} {
		if err != nil {
			dangerText(errorMessage(err))
		}
	}
	if st.profile == nil {
		switch {
		case saved != nil:
			st.profile0 = saved
		case isNew && defs.loaded && defs.err == nil:
			items := make([]*acquisitionv1.QualityProfileItem, len(defs.value))
			for i, d := range defs.value {
				items[i] = acquisitionv1.QualityProfileItem_builder{Quality: new(d.GetQuality()), Allowed: new(false)}.Build()
			}
			st.profile0 = acquisitionv1.QualityProfile_builder{Kind: &kind, Items: items, UpgradeAllowed: new(true)}.Build()
		}
		if st.profile0 != nil {
			st.profile = proto.CloneOf(st.profile0)
		}
	}
	if st.profile == nil || !defs.loaded {
		return
	}
	a.profileForm(defs.value)
}

func (a *App) profileForm(defs []*acquisitionv1.QualityDefinition) {
	st := &a.settingsState.admin.acquisition
	colors := style.Colors()
	d := st.profile
	isNew := st.profile0.GetId() == ""
	titles := map[int32]string{}
	for _, def := range defs {
		titles[def.GetQuality()] = def.GetTitle()
	}
	nameOf := func(it *acquisitionv1.QualityProfileItem) string {
		if it.GetId() != 0 {
			return it.GetName()
		}
		if t, ok := titles[it.GetQuality()]; ok {
			return t
		}
		return strconv.Itoa(int(it.GetQuality()))
	}
	edited := func() { st.notice = "" }
	items := d.GetItems()
	var allowed []*acquisitionv1.QualityProfileItem
	for _, it := range items {
		if it.GetAllowed() {
			allowed = append(allowed, it)
		}
	}
	// setItems changes the items, moving the cutoff to the best allowed
	// when it is no longer allowed.
	setItems := func(items []*acquisitionv1.QualityProfileItem) {
		cutoffAllowed := slices.ContainsFunc(items, func(it *acquisitionv1.QualityProfileItem) bool {
			return it.GetAllowed() && itemID(it) == d.GetCutoff()
		})
		d.SetItems(items)
		if !cutoffAllowed {
			for _, it := range slices.Backward(items) {
				if it.GetAllowed() {
					d.SetCutoff(itemID(it))
					break
				}
			}
		}
		edited()
	}
	group("profile", "", "", func(g *settingsGroup) {
		g.row(style.T("acquisition.profileName"), "", nil, func() {
			name := d.GetName()
			ui.TextInput(bindSignal(&name, func(v string) {
				d.SetName(v)
				edited()
				a.dirty()
			})).Style(mygostyle.Width(288)).Label(style.T("acquisition.profileName"))
		})
		upgrade := d.GetUpgradeAllowed()
		g.switchRow(style.T("acquisition.upgradeAllowed"), style.T("acquisition.upgradeAllowedDetail"), &upgrade, func(v bool) {
			d.SetUpgradeAllowed(v)
			edited()
		})
		if upgrade {
			g.row(style.T("acquisition.cutoff"), style.T("acquisition.cutoffDetail"), nil, func() {
				var values, labels []string
				if !slices.ContainsFunc(allowed, func(it *acquisitionv1.QualityProfileItem) bool { return itemID(it) == d.GetCutoff() }) {
					values, labels = append(values, strconv.Itoa(int(d.GetCutoff()))), append(labels, "—")
				}
				for _, it := range slices.Backward(allowed) {
					values, labels = append(values, strconv.Itoa(int(itemID(it)))), append(labels, nameOf(it))
				}
				i := max(0, slices.Index(values, strconv.Itoa(int(d.GetCutoff()))))
				choose(style.T("acquisition.cutoff"), &i, labels, func(i int) {
					if n, err := strconv.Atoi(values[i]); err == nil && int32(n) != d.GetCutoff() {
						d.SetCutoff(int32(n))
						edited()
					}
				})
			})
		}
		if d.GetKind() == acquisitionv1.MediaKind_MEDIA_KIND_MOVIE {
			g.row(style.T("acquisition.language"), style.T("acquisition.languageDetail"), nil, func() {
				values := []string{"", "Original", "Unknown"}
				labels := []string{style.T("acquisition.languageAny"), style.T("acquisition.languageOriginal"), style.T("acquisition.languageUnknown")}
				sorted, names := sortedReleaseLanguages()
				values, labels = append(values, sorted...), append(labels, names...)
				language := d.GetLanguage()
				if language == "Any" {
					language = ""
				}
				i := max(0, slices.Index(values, language))
				choose(style.T("acquisition.language"), &i, labels, func(i int) {
					d.SetLanguage(values[i])
					edited()
				})
			})
		}
	})
	group("qualities", style.T("acquisition.profileQualities"), style.T("acquisition.profileQualitiesFooter"), func(g *settingsGroup) {
		// Best first, as Radarr shows them; the profile keeps them lowest
		// first.
		for i := len(items) - 1; i >= 0; i-- {
			idx := i
			it := items[idx]
			name := nameOf(it)
			g.divider()
			ui.Row().Key(itemID(it)).Style(mygostyle.MinHeight(44), mygostyle.Padding(6, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				on := it.GetAllowed()
				ui.Switch(bindBoolChange(&on, func(v bool) {
					next := slices.Clone(items)
					n := proto.CloneOf(it)
					n.SetAllowed(v)
					for _, q := range n.GetItems() {
						q.SetAllowed(v)
					}
					next[idx] = n
					setItems(next)
				}), "").Label(name)
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					color := colors.TextPrimary
					if !on {
						color = colors.TextSecondary
					}
					style.Text(ui.Text(name), style.Type().Body).Style(mygostyle.TextColor(style.Color(color)))
					if it.GetId() > 0 {
						var names []string
						for _, q := range it.GetItems() {
							names = append(names, nameOf(q))
						}
						style.Text(ui.Text(strings.Join(names, ", ")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					}
				})
				move := func(by int) {
					next := slices.Clone(items)
					next[idx], next[idx+by] = next[idx+by], next[idx]
					setItems(next)
				}
				moveButton(true, idx == len(items)-1, func() { move(1) })
				moveButton(false, idx == 0, func() { move(-1) })
			})
		}
	})
	formats := a.customFormats()
	group("scores", style.T("acquisition.formatScores"), style.T("acquisition.formatScoresFooter"), func(g *settingsGroup) {
		const most = 100_000
		for _, f := range formats.value {
			fid := f.GetId()
			score := 0.0
			for _, s := range d.GetFormatScores() {
				if s.GetFormatId() == fid {
					score = float64(s.GetScore())
				}
			}
			g.row(f.GetName(), "", nil, func() {
				numberField(f.GetName(), score, -most, most, 1, func(v float64) {
					scores := slices.DeleteFunc(slices.Clone(d.GetFormatScores()), func(s *acquisitionv1.FormatScore) bool { return s.GetFormatId() == fid })
					if v != 0 {
						scores = append(scores, acquisitionv1.FormatScore_builder{FormatId: &fid, Score: new(int32(v))}.Build())
					}
					d.SetFormatScores(scores)
					edited()
				})
			})
		}
		switch {
		case formats.err != nil:
			g.note(errorMessage(formats.err), true)
		case formats.loaded && len(formats.value) == 0:
			g.note(style.T("acquisition.noFormats"), false)
		}
		score := func(key string, value int32, lo float64, set func(int32)) {
			g.row(style.T(key), style.T(key+"Detail"), nil, func() {
				numberField(style.T(key), float64(value), lo, most, 1, func(v float64) {
					set(int32(v))
					edited()
				})
			})
		}
		score("acquisition.minFormatScore", d.GetMinFormatScore(), -most, d.SetMinFormatScore)
		if d.GetUpgradeAllowed() {
			score("acquisition.cutoffFormatScore", d.GetCutoffFormatScore(), -most, d.SetCutoffFormatScore)
			score("acquisition.minUpgradeFormatScore", d.GetMinUpgradeFormatScore(), 1, d.SetMinUpgradeFormatScore)
		}
	})
	changed := !proto.Equal(d, st.profile0)
	label := style.T("action.save")
	if isNew {
		label = style.T("acquisition.create")
	}
	why := ""
	switch {
	case strings.TrimSpace(d.GetName()) == "":
		why = style.T("acquisition.profileNeedsName")
	case len(allowed) == 0:
		why = style.T("acquisition.profileNeedsQuality")
	}
	a.acquisitionSaveWhy(label, changed && why == "", changed, why, func() {
		p := proto.CloneOf(d)
		p.SetName(strings.TrimSpace(p.GetName()))
		var created string
		a.acquisitionAction("save", func(ctx context.Context, s string) error {
			if isNew {
				res, err := a.profileService(s).CreateQualityProfile(ctx, acquisitionv1.CreateQualityProfileRequest_builder{Profile: p}.Build())
				created = res.GetProfile().GetId()
				return err
			}
			_, err := a.profileService(s).UpdateQualityProfile(ctx, acquisitionv1.UpdateQualityProfileRequest_builder{Profile: p}.Build())
			return err
		}, func() {
			if isNew {
				a.replace(acquisitionPath("profile", created))
				return
			}
			st.profile0, st.notice = p, "acquisition.saved"
			st.profile = proto.CloneOf(p)
		})
	})
	if isNew {
		return
	}
	a.removeButton("acquisition.removeProfile", "acquisition.removeProfileConfirm", "acquisition.removeProfileDetail", st.profile0.GetName(),
		func(ctx context.Context, s string) error {
			_, err := a.profileService(s).DeleteQualityProfile(ctx, acquisitionv1.DeleteQualityProfileRequest_builder{Id: new(st.profile0.GetId())}.Build())
			return err
		}, acquisitionPath("", ""))
}

// removeButton builds the button deleting what a page shows, which asks
// first, then goes back to back.
func (a *App) removeButton(label, confirm, detail, name string, remove func(ctx context.Context, s string) error, back string) {
	st := &a.settingsState.admin.acquisition
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		dangerButton(style.T(label), st.busy != "", func() {
			st.confirming = true
			a.dirty()
		})
		if st.busy == "delete" {
			secondaryText("…")
		}
	})
	ui.AlertDialog(bindBool(&st.confirming), style.T(confirm, "name", name), style.T(detail),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T(label), OnClick: func() {
			a.acquisitionAction("delete", remove, func() { a.replace(back) })
			a.dirty()
		}},
	)
}

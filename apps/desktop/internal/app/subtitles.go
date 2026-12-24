package app

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// subtitlesState is the state of the settings' Subtitles: the providers,
// translators, profiles and their libraries, the profile edited, and the
// settings edited on one of their pages.
type subtitlesState struct {
	page           string // the page and ID shown, whose change resets the drafts
	providers      task[*acquisitionv1.ListSubtitleProvidersResponse]
	translators    task[*acquisitionv1.ListSubtitleTranslatorsResponse]
	profiles       task[[]*acquisitionv1.SubtitleProfile]
	assignments    task[map[string]string]
	plugins        task[[]*systemv1.Plugin]
	settings       task[*acquisitionv1.SubtitleSettings]
	models         task[[]*pluginv1.AiModel]
	transcriptions task[*acquisitionv1.ListSubtitleTranscriptionsResponse]
	transcription  task[*acquisitionv1.SubtitleTranscription]
	trLimit        int
	trPolling      bool
	trReload       int

	profile, profile0           *acquisitionv1.SubtitleProfile
	mustContain, mustNotContain string
	draft, draft0               *acquisitionv1.SubtitleSettings
	words                       map[string]string // the text of the rows of words, by label

	busy       string
	notice     string
	err        error
	confirming bool
}

// extraSubtitleLanguages are the languages a subtitle can have beyond the
// server's, which name only ISO 639-1 codes.
var extraSubtitleLanguages = []string{"pt-BR", "zh-Hans", "zh-Hant"}

// subtitleCutoffAny is the cutoff that ends the search once any language
// has subtitles.
const subtitleCutoffAny = 65535

func (a *App) subtitleService(id string) acquisitionv1connect.SubtitleServiceClient {
	return acquisitionv1connect.NewSubtitleServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) aiProviderService(id string) systemv1connect.AiProviderServiceClient {
	return systemv1connect.NewAiProviderServiceClient(a.connectHTTP(), serverURL(id))
}

// subtitlesPath returns the path of a page of the settings' Subtitles: the
// list when page is empty.
func subtitlesPath(page, id string) string {
	q := url.Values{}
	if page != "" {
		q.Set("subtitles", page)
	}
	if id != "" {
		q.Set("id", id)
	}
	if len(q) == 0 {
		return "/settings/subtitles"
	}
	return "/settings/subtitles?" + q.Encode()
}

func (a *App) subtitlesSection(r *ui.Route) {
	st := &a.settingsState.admin.subtitles
	page, id := r.Query("subtitles"), r.Query("id")
	if k := page + "/" + id; st.page != k {
		st.page, st.profile, st.profile0, st.draft, st.draft0, st.words = k, nil, nil, nil, nil, nil
		st.notice, st.err, st.confirming = "", nil, false
	}
	switch page {
	case "profile":
		a.subtitleProfilePage(id)
	case "settings", "sync", "translation":
		a.subtitleSettingsPage(page)
	case "transcriptions":
		a.subtitleTranscriptionsPage()
	case "transcription":
		a.subtitleTranscriptionPage(id)
	default:
		a.subtitlesList()
	}
}

// subtitleAction runs a change of the subtitles in the background, what
// showing busy until it ends; done runs on the main thread if it
// succeeded.
func (a *App) subtitleAction(what string, fn func(ctx context.Context, s acquisitionv1connect.SubtitleServiceClient) error, done func()) {
	st := &a.settingsState.admin.subtitles
	st.busy, st.err, st.notice = what, nil, ""
	s := a.subtitleService(a.chosenServer().GetId())
	go func() {
		err := fn(a.ctx, s)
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

func (a *App) subtitleProfiles() *task[[]*acquisitionv1.SubtitleProfile] {
	st := &a.settingsState.admin.subtitles
	t := adminTask(a, &st.profiles, "subtitle-profiles", func(ctx context.Context, s string) ([]*acquisitionv1.SubtitleProfile, error) {
		res, err := a.subtitleService(s).ListSubtitleProfiles(ctx, &acquisitionv1.ListSubtitleProfilesRequest{})
		return res.GetProfiles(), err
	})
	return t
}

func (a *App) subtitleProviders() *task[*acquisitionv1.ListSubtitleProvidersResponse] {
	st := &a.settingsState.admin.subtitles
	return adminTask(a, &st.providers, "subtitle-providers", func(ctx context.Context, s string) (*acquisitionv1.ListSubtitleProvidersResponse, error) {
		return a.subtitleService(s).ListSubtitleProviders(ctx, &acquisitionv1.ListSubtitleProvidersRequest{})
	})
}

func (a *App) subtitleTranslators() *task[*acquisitionv1.ListSubtitleTranslatorsResponse] {
	st := &a.settingsState.admin.subtitles
	return adminTask(a, &st.translators, "subtitle-translators", func(ctx context.Context, s string) (*acquisitionv1.ListSubtitleTranslatorsResponse, error) {
		return a.subtitleService(s).ListSubtitleTranslators(ctx, &acquisitionv1.ListSubtitleTranslatorsRequest{})
	})
}

// subtitleLanguages returns the codes and names of the languages a
// subtitle can have, in the order of their names, with any of values the
// server's list lacks.
func (a *App) subtitleLanguages(values ...string) (codes, labels []string) {
	type named struct{ code, name string }
	var list []named
	add := func(code, name string) {
		if code != "" && !slices.ContainsFunc(list, func(n named) bool { return n.code == code }) {
			list = append(list, named{code, cmpOr(languageName(code), name, code)})
		}
	}
	for _, l := range a.languages(a.chosenServer().GetId()) {
		add(l.GetCode(), l.GetName())
	}
	for _, code := range extraSubtitleLanguages {
		add(code, code)
	}
	for _, code := range values {
		add(code, code)
	}
	slices.SortStableFunc(list, func(x, y named) int { return strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name)) })
	for _, n := range list {
		codes, labels = append(codes, n.code), append(labels, n.name)
	}
	return codes, labels
}

// subtitleItemName names a profile's language, as "French (forced)".
func subtitleItemName(it *acquisitionv1.SubtitleProfileItem) string {
	var kinds []string
	if it.GetForced() {
		kinds = append(kinds, style.T("subtitles.forced"))
	}
	switch it.GetHearingImpaired() {
	case acquisitionv1.SubtitleHearingImpaired_SUBTITLE_HEARING_IMPAIRED_REQUIRED:
		kinds = append(kinds, style.T("subtitles.hiShort"))
	case acquisitionv1.SubtitleHearingImpaired_SUBTITLE_HEARING_IMPAIRED_EXCLUDED:
		kinds = append(kinds, style.T("subtitles.noHiShort"))
	}
	name := cmpOr(languageName(it.GetLanguage()), it.GetLanguage())
	if len(kinds) > 0 {
		return name + " (" + strings.Join(kinds, ", ") + ")"
	}
	return name
}

func (a *App) subtitlesList() {
	st := &a.settingsState.admin.subtitles
	sectionHeader(style.T("settings.subtitles"), style.T("subtitles.message"))
	providers, translators, profiles := a.subtitleProviders(), a.subtitleTranslators(), a.subtitleProfiles()
	plugins := adminTask(a, &st.plugins, "plugins", func(ctx context.Context, s string) ([]*systemv1.Plugin, error) {
		res, err := a.pluginService(s).ListPlugins(ctx, &systemv1.ListPluginsRequest{})
		return res.GetPlugins(), err
	})
	pluginName := func(id string) string {
		for _, p := range plugins.value {
			if m := p.GetManifest(); m.GetId() == id && m.GetName() != "" {
				return m.GetName()
			}
		}
		return id
	}
	gray := mygostyle.RGB(0x8E, 0x8E, 0x93)
	group("providers", style.T("subtitles.providers"), style.T("subtitles.providersFooter"), func(g *settingsGroup) {
		list := providers.value.GetProviders()
		for _, p := range list {
			color := mygostyle.RGB(0x34, 0xC7, 0x59)
			var kinds []string
			if p.GetMovies() {
				kinds = append(kinds, style.T("subtitles.movies"))
			}
			if p.GetEpisodes() {
				kinds = append(kinds, style.T("subtitles.episodes"))
			}
			detail := []string{pluginName(p.GetPluginId()), strings.Join(kinds, " + ")}
			if !p.GetEnabled() {
				color = gray
				detail = append(detail, style.T("acquisition.off"))
			}
			if until := p.GetThrottledUntil(); until != nil && until.AsTime().After(time.Now()) {
				if p.GetEnabled() {
					color = mygostyle.RGB(0xFF, 0x95, 0x00)
				}
				detail = append(detail, style.T("subtitles.throttled", "when", fromNow(until.AsTime()), "reason", p.GetThrottleReason()))
			}
			g.link(p.GetPluginId()+"/"+p.GetId(), "subtitles", color, cmpOr(p.GetDisplayName(), p.GetName()), joinDetail(detail...), false)
		}
		failed := providers.value.GetFailedPlugins()
		for _, id := range failed {
			g.note(style.T("subtitles.pluginFailed", "plugin", pluginName(id)), true)
		}
		switch {
		case !providers.loaded:
			g.block(func() { activityIndicator(20, providers.started) })
		case providers.err != nil:
			g.note(errorMessage(providers.err), true)
		case providers.loaded && len(list) == 0 && len(failed) == 0:
			g.note(style.T("subtitles.noProviders"), false)
		}
	})
	group("translators", style.T("subtitles.translators"), style.T("subtitles.translatorsFooter"), func(g *settingsGroup) {
		list := translators.value.GetTranslators()
		for _, x := range list {
			color := mygostyle.RGB(0x00, 0x7A, 0xFF)
			detail := []string{pluginName(x.GetPluginId())}
			if !x.GetEnabled() {
				color = gray
				detail = append(detail, style.T("acquisition.off"))
			}
			g.link(x.GetPluginId()+"/"+x.GetId(), "subtitles", color, cmpOr(x.GetDisplayName(), x.GetName()), joinDetail(detail...), false)
		}
		failed := translators.value.GetFailedPlugins()
		for _, id := range failed {
			g.note(style.T("subtitles.pluginFailed", "plugin", pluginName(id)), true)
		}
		switch {
		case !translators.loaded:
			g.block(func() { activityIndicator(20, translators.started) })
		case translators.err != nil:
			g.note(errorMessage(translators.err), true)
		case translators.loaded && len(list) == 0 && len(failed) == 0:
			g.note(style.T("subtitles.noTranslators"), false)
		}
	})
	sorted := slices.Clone(profiles.value)
	slices.SortFunc(sorted, func(x, y *acquisitionv1.SubtitleProfile) int {
		return strings.Compare(strings.ToLower(x.GetName()), strings.ToLower(y.GetName()))
	})
	group("profiles", style.T("subtitles.profiles"), style.T("subtitles.profilesFooter"), func(g *settingsGroup) {
		for _, p := range sorted {
			pid := p.GetId()
			var names []string
			for _, it := range p.GetItems() {
				names = append(names, subtitleItemName(it))
			}
			g.link(pid, "", mygostyle.Color{}, p.GetName(), strings.Join(names, ", "), true, func() {
				a.router.Push(subtitlesPath("profile", pid))
			})
		}
		g.addRow(style.T("subtitles.addProfile"), func() {
			a.router.Push(subtitlesPath("profile", "new"))
		})
		if profiles.err != nil {
			g.note(errorMessage(profiles.err), true)
		}
	})
	a.libraryProfiles(sorted)
	group("settings", style.T("subtitles.settings"), "", func(g *settingsGroup) {
		for _, p := range []struct {
			page, icon string
			color      mygostyle.Color
			label      string
		}{
			{"settings", "search", mygostyle.RGB(0x58, 0x56, 0xD6), "subtitles.searching"},
			{"sync", "pending", mygostyle.RGB(0xFF, 0x95, 0x00), "subtitles.sync"},
			{"translation", "subtitles", mygostyle.RGB(0x00, 0x7A, 0xFF), "subtitles.translation"},
			{"transcriptions", "microphone", mygostyle.RGB(0xFF, 0x2D, 0x55), "subtitles.transcriptions"},
		} {
			detail := strings.TrimPrefix(p.label, "subtitles.")
			page := p.page
			g.link(page, p.icon, p.color, style.T(p.label), style.T("subtitles."+detail+"Detail"), true, func() {
				a.router.Push(subtitlesPath(page, ""))
			})
		}
	})
}

// libraryProfiles builds each library with the profile assigned to it.
func (a *App) libraryProfiles(profiles []*acquisitionv1.SubtitleProfile) {
	st := &a.settingsState.admin.subtitles
	libraries := a.adminLibraries()
	assignments := adminTask(a, &st.assignments, "subtitle-assignments", func(ctx context.Context, s string) (map[string]string, error) {
		res, err := a.subtitleService(s).ListSubtitleProfileAssignments(ctx, &acquisitionv1.ListSubtitleProfileAssignmentsRequest{})
		m := map[string]string{}
		for _, x := range res.GetAssignments() {
			m[x.GetTargetId()] = x.GetProfileId()
		}
		return m, err
	})
	values, labels := []string{""}, []string{style.T("subtitles.noProfile")}
	for _, p := range profiles {
		values, labels = append(values, p.GetId()), append(labels, p.GetName())
	}
	// Collections and playlists hold no media of their own to subtitle.
	subtitled := slices.DeleteFunc(slices.Clone(libraries.value), func(l *libraryv1.Library) bool { return !accessible(l) })
	group("libraries", style.T("subtitles.libraries"), style.T("subtitles.librariesFooter"), func(g *settingsGroup) {
		for _, l := range subtitled {
			id := l.GetId()
			g.row(l.GetName(), "", nil, func() {
				i := max(0, slices.Index(values, assignments.value[id]))
				choose(l.GetName(), &i, labels, func(i int) {
					profile := values[i]
					a.subtitleAction("assign", func(ctx context.Context, s acquisitionv1connect.SubtitleServiceClient) error {
						_, err := s.AssignSubtitleProfile(ctx, acquisitionv1.AssignSubtitleProfileRequest_builder{TargetId: &id, ProfileId: &profile}.Build())
						return err
					}, nil)
				})
			})
		}
		switch {
		case libraries.loaded && libraries.err == nil && len(subtitled) == 0:
			g.note(style.T("subtitles.noLibraries"), false)
		case assignments.err != nil:
			g.note(errorMessage(assignments.err), true)
		case st.err != nil && st.page == "/":
			g.note(errorMessage(st.err), true)
		}
	})
}

// subtitleProfilePage builds a subtitle profile's page; id is "new" for
// one to add.
func (a *App) subtitleProfilePage(id string) {
	st := &a.settingsState.admin.subtitles
	a.backTo(style.T("settings.subtitles"), subtitlesPath("", ""))
	profiles := a.subtitleProfiles()
	isNew := id == "new"
	if st.profile == nil {
		switch {
		case isNew:
			st.profile0 = acquisitionv1.SubtitleProfile_builder{Items: []*acquisitionv1.SubtitleProfileItem{
				acquisitionv1.SubtitleProfileItem_builder{Id: new(int32(1)), Language: new("en")}.Build(),
			}}.Build()
		default:
			if i := slices.IndexFunc(profiles.value, func(p *acquisitionv1.SubtitleProfile) bool { return p.GetId() == id }); i >= 0 {
				st.profile0 = profiles.value[i]
			}
		}
		if st.profile0 != nil {
			st.profile = proto.CloneOf(st.profile0)
			st.mustContain = strings.Join(st.profile0.GetMustContain(), "\n")
			st.mustNotContain = strings.Join(st.profile0.GetMustNotContain(), "\n")
		}
	}
	if st.profile == nil {
		sectionHeader(style.T("subtitles.profile"), "")
		switch {
		case profiles.err != nil:
			dangerText(errorMessage(profiles.err))
		case profiles.loaded:
			secondaryText(style.T("subtitles.profileGone"))
		}
		return
	}
	a.subtitleProfileForm()
}

// lines returns the lines of a text that are not blank, trimmed.
func lines(s string) []string {
	var out []string
	for l := range strings.SplitSeq(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

var whitespace = regexp.MustCompile(`\s`)

func (a *App) subtitleProfileForm() {
	c := ui.Current()
	st := &a.settingsState.admin.subtitles
	d := st.profile
	isNew := st.profile0.GetId() == ""
	title := st.profile0.GetName()
	if title == "" {
		title = style.T("subtitles.newProfile")
	}
	sectionHeader(title, "")
	edited := func() { st.notice = "" }
	var used []string
	for _, it := range d.GetItems() {
		used = append(used, it.GetLanguage())
	}
	codes, names := a.subtitleLanguages(used...)
	group("name", "", "", func(g *settingsGroup) {
		g.row(style.T("rules.name"), "", nil, func() {
			name := d.GetName()
			ui.TextInput(bindSignal(&name, func(v string) {
				d.SetName(v)
				edited()
				a.dirty()
			})).Style(mygostyle.Width(288)).Label(style.T("rules.name"))
		})
	})
	items := d.GetItems()
	setItem := func(i int, f func(it *acquisitionv1.SubtitleProfileItem)) {
		next := slices.Clone(items)
		next[i] = proto.CloneOf(items[i])
		f(next[i])
		d.SetItems(next)
		edited()
	}
	add := func() {
		next := int32(0)
		for _, it := range items {
			next = max(next, it.GetId())
		}
		base, _, _ := strings.Cut(c.Locale(), "-")
		language := "en"
		for _, l := range append([]string{base, "en"}, codes...) {
			if l != "" && !slices.Contains(used, l) {
				language = l
				break
			}
		}
		d.SetItems(append(slices.Clone(items), acquisitionv1.SubtitleProfileItem_builder{Id: new(next + 1), Language: &language}.Build()))
		edited()
	}
	addButton := func() {
		linkButton(style.T("rules.add")).OnClick(func() {
			add()
			a.dirty()
		})
	}
	hiLabels := []string{style.T("subtitles.hiAllowed"), style.T("subtitles.hiRequired"), style.T("subtitles.hiExcluded")}
	groupWith("languages", style.T("subtitles.languages"), addButton, style.T("subtitles.languagesFooter"), func(g *settingsGroup) {
		for i, it := range items {
			idx, item := i, it
			g.divider()
			ui.Column().Key(it.GetId()).Style(mygostyle.Padding(10, 16), mygostyle.Gap(8)).Children(func() {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
					langIdx := max(0, slices.Index(codes, item.GetLanguage()))
					choose(style.T("subtitles.language"), &langIdx, names, func(langIdx int) {
						setItem(idx, func(it *acquisitionv1.SubtitleProfileItem) { it.SetLanguage(codes[langIdx]) })
					})
					hi := int(item.GetHearingImpaired())
					choose(style.T("subtitles.hearingImpaired"), &hi, hiLabels, func(hi int) {
						setItem(idx, func(it *acquisitionv1.SubtitleProfileItem) {
							it.SetHearingImpaired(acquisitionv1.SubtitleHearingImpaired(hi))
						})
					})
					ui.Box().Style(mygostyle.Grow(1))
					remove := iconButton("close", style.T("rules.remove")).Disabled(len(items) == 1)
					if len(items) == 1 {
						remove.Style(mygostyle.Opacity(0.3))
					} else {
						remove.OnClick(func() {
							cutoff := d.GetCutoff()
							if cutoff == item.GetId() {
								cutoff = 0
							}
							d.SetItems(slices.Delete(slices.Clone(items), idx, idx+1))
							d.SetCutoff(cutoff)
							edited()
							a.dirty()
						})
					}
				})
				ui.Row().Style(mygostyle.Gap(16), mygostyle.Wrap(true)).Children(func() {
					forced, exclude, only := item.GetForced(), item.GetAudioExclude(), item.GetAudioOnlyInclude()
					ui.Checkbox(bindBoolChange(&forced, func(v bool) {
						setItem(idx, func(it *acquisitionv1.SubtitleProfileItem) { it.SetForced(v) })
					}), style.T("subtitles.forcedOnly"))
					ui.Checkbox(bindBoolChange(&exclude, func(v bool) {
						setItem(idx, func(it *acquisitionv1.SubtitleProfileItem) {
							it.SetAudioExclude(v)
							if v {
								it.SetAudioOnlyInclude(false)
							}
						})
					}), style.T("subtitles.audioExclude"))
					ui.Checkbox(bindBoolChange(&only, func(v bool) {
						setItem(idx, func(it *acquisitionv1.SubtitleProfileItem) {
							it.SetAudioOnlyInclude(v)
							if v {
								it.SetAudioExclude(false)
							}
						})
					}), style.T("subtitles.audioOnlyInclude"))
				})
			})
		}
	})
	group("options", "", "", func(g *settingsGroup) {
		g.row(style.T("subtitles.cutoff"), style.T("subtitles.cutoffDetail"), nil, func() {
			values := []string{"0", strconv.Itoa(subtitleCutoffAny)}
			labels := []string{style.T("subtitles.cutoffNone"), style.T("subtitles.cutoffAny")}
			for _, it := range items {
				values, labels = append(values, strconv.Itoa(int(it.GetId()))), append(labels, subtitleItemName(it))
			}
			i := max(0, slices.Index(values, strconv.Itoa(int(d.GetCutoff()))))
			choose(style.T("subtitles.cutoff"), &i, labels, func(i int) {
				if n, err := strconv.Atoi(values[i]); err == nil && int32(n) != d.GetCutoff() {
					d.SetCutoff(int32(n))
					edited()
				}
			})
		})
		original := d.GetOriginalFormat()
		g.switchRow(style.T("subtitles.originalFormat"), style.T("subtitles.originalFormatDetail"), &original, func(v bool) {
			d.SetOriginalFormat(v)
			edited()
		})
		g.row(style.T("subtitles.tag"), style.T("subtitles.tagDetail"), nil, func() {
			tag := d.GetTag()
			ui.TextInput(bindSignal(&tag, func(v string) {
				d.SetTag(v)
				edited()
				a.dirty()
			})).Style(mygostyle.Width(192)).Label(style.T("subtitles.tag"))
		})
	})
	group("names", style.T("subtitles.releaseNames"), style.T("subtitles.releaseNamesFooter"), func(g *settingsGroup) {
		for _, f := range []struct {
			label string
			value *string
		}{{"subtitles.mustContain", &st.mustContain}, {"subtitles.mustNotContain", &st.mustNotContain}} {
			g.divider()
			ui.Column().Key(f.label).Style(mygostyle.Padding(10, 16), mygostyle.Gap(6)).Children(func() {
				label := style.T(f.label)
				style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(style.Colors().TextPrimary)))
				ui.TextArea(bindSignal(f.value, func(string) {
					edited()
					a.dirty()
				})).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(56), mygostyle.Font("SF Mono, Menlo, monospace")).Label(label)
			})
		}
	})
	result := proto.CloneOf(d)
	result.SetName(strings.TrimSpace(d.GetName()))
	result.SetTag(strings.TrimSpace(d.GetTag()))
	result.SetMustContain(lines(st.mustContain))
	result.SetMustNotContain(lines(st.mustNotContain))
	changed := isNew || !proto.Equal(result, st.profile0)
	// A new profile asks before it is left once edited.
	edits := !proto.Equal(d, st.profile0) || st.mustContain != strings.Join(st.profile0.GetMustContain(), "\n") ||
		st.mustNotContain != strings.Join(st.profile0.GetMustNotContain(), "\n")
	a.guardUnsaved(changed && edits, func() { st.page = "" })
	valid := result.GetName() != "" && len(result.GetItems()) > 0 && !whitespace.MatchString(result.GetTag())
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		label := style.T("action.save")
		if st.busy == "save" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!changed || !valid || st.busy != "").OnClick(func() {
			var created string
			a.subtitleAction("save", func(ctx context.Context, s acquisitionv1connect.SubtitleServiceClient) error {
				if isNew {
					res, err := s.CreateSubtitleProfile(ctx, acquisitionv1.CreateSubtitleProfileRequest_builder{Profile: result}.Build())
					created = res.GetProfile().GetId()
					return err
				}
				_, err := s.UpdateSubtitleProfile(ctx, acquisitionv1.UpdateSubtitleProfileRequest_builder{Profile: result}.Build())
				return err
			}, func() {
				if isNew {
					a.replace(subtitlesPath("profile", created))
					return
				}
				st.profile0, st.profile = result, proto.CloneOf(result)
			})
			a.dirty()
		})
		if !isNew {
			dangerButton(style.T("subtitles.remove"), st.busy != "", func() {
				st.confirming = true
				a.dirty()
			})
		}
		if st.err != nil {
			dangerText(errorMessage(st.err))
		}
	})
	ui.AlertDialog(bindBool(&st.confirming), style.T("subtitles.removeTitle", "name", st.profile0.GetName()), style.T("subtitles.removeMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("subtitles.remove"), OnClick: func() {
			id := st.profile0.GetId()
			a.subtitleAction("delete", func(ctx context.Context, s acquisitionv1connect.SubtitleServiceClient) error {
				_, err := s.DeleteSubtitleProfile(ctx, acquisitionv1.DeleteSubtitleProfileRequest_builder{Id: &id}.Build())
				return err
			}, func() { a.replace(subtitlesPath("", "")) })
			a.dirty()
		}},
	)
}

// aiModels returns the models of the AI providers that can be used, none
// without the AI gateway.
func (a *App) aiModels() *task[[]*pluginv1.AiModel] {
	st := &a.settingsState.admin.subtitles
	return adminTask(a, &st.models, "ai-models", func(ctx context.Context, s string) ([]*pluginv1.AiModel, error) {
		res, err := a.aiProviderService(s).ListAiModels(ctx, systemv1.ListAiModelsRequest_builder{Available: new(true)}.Build())
		if connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return res.GetModels(), nil
	})
}

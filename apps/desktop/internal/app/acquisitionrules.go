package app

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// specKinds are the kinds of a custom format's conditions, named.
var specKinds = []struct {
	kind  acquisitionv1.CustomFormatSpecKind
	title string
}{
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RELEASE_TITLE, "formats.releaseTitle"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_EDITION, "formats.edition"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_LANGUAGE, "formats.language"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_INDEXER_FLAG, "formats.indexerFlag"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_SOURCE, "formats.source"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RESOLUTION, "formats.resolution"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_QUALITY_MODIFIER, "formats.modifier"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_SIZE, "formats.size"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RELEASE_GROUP, "formats.releaseGroup"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_YEAR, "formats.year"},
	{acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RELEASE_TYPE, "formats.releaseType"},
}

// specChoices are the values of the conditions that take one of a list,
// by the names libs/acquire gives them, and their labels.
var specChoices = map[acquisitionv1.CustomFormatSpecKind][2][]string{
	acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_INDEXER_FLAG: {
		{"freeleech", "halfleech", "doubleupload", "internal", "scene", "exclusive", "nuked", "neutralleech"},
	},
	acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_SOURCE: {
		{"cam", "telesync", "telecine", "workprint", "dvd", "tv", "webdl", "webrip", "bluray", "unknown"},
		{"CAM", "Telesync", "Telecine", "Workprint", "DVD", "TV", "WEB-DL", "WEBRip", "Blu-ray", "Unknown"},
	},
	acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RESOLUTION: {
		{"360", "480", "540", "576", "720", "1080", "2160"},
		{"360p", "480p", "540p", "576p", "720p", "1080p", "2160p"},
	},
	acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_QUALITY_MODIFIER: {
		{"none", "regional", "screener", "rawhd", "brdisk", "remux"},
		{"None", "Regional", "Screener", "Raw-HD", "BR-DISK", "Remux"},
	},
	acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RELEASE_TYPE: {
		{"single_episode", "multi_episode", "season_pack", "unknown"},
		{"Single episode", "Multi-episode", "Season pack", "Unknown"},
	},
}

func patterned(k acquisitionv1.CustomFormatSpecKind) bool {
	return k == acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RELEASE_TITLE ||
		k == acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_EDITION ||
		k == acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RELEASE_GROUP
}

func ranged(k acquisitionv1.CustomFormatSpecKind) bool {
	return k == acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_SIZE ||
		k == acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_YEAR
}

func specKindTitle(k acquisitionv1.CustomFormatSpecKind) string {
	for _, s := range specKinds {
		if s.kind == k {
			return style.T(s.title)
		}
	}
	return ""
}

func (a *App) customFormatsPage() {
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	sectionHeader(style.T("acquisition.formats"), style.T("formats.message"))
	t := a.customFormats()
	group("formats", "", "", func(g *settingsGroup) {
		list := slices.Clone(t.value)
		slices.SortFunc(list, func(x, y *acquisitionv1.CustomFormat) int {
			return strings.Compare(strings.ToLower(x.GetName()), strings.ToLower(y.GetName()))
		})
		for _, f := range list {
			var kinds []string
			for _, s := range f.GetSpecifications() {
				if k := specKindTitle(s.GetKind()); !slices.Contains(kinds, k) {
					kinds = append(kinds, k)
				}
			}
			fid := f.GetId()
			g.link(fid, "", mygostyle.Color{}, f.GetName(), strings.Join(kinds, ", "), true, func() {
				a.router.Push(acquisitionPath("format", fid))
			})
		}
		g.addRow(style.T("formats.add"), func() {
			a.router.Push(acquisitionPath("format", "new"))
		})
		if t.err != nil {
			g.note(errorMessage(t.err), true)
		}
	})
}

// customFormatPage builds a custom format's page; id is "new" for one to
// add.
func (a *App) customFormatPage(id string) {
	st := &a.settingsState.admin.acquisition
	back := acquisitionPath("formats", "")
	a.backTo(style.T("acquisition.formats"), back)
	t := a.customFormats()
	isNew := id == "new"
	var saved *acquisitionv1.CustomFormat
	if i := slices.IndexFunc(t.value, func(f *acquisitionv1.CustomFormat) bool { return f.GetId() == id }); i >= 0 {
		saved = t.value[i]
	}
	if !isNew && t.loaded && t.err == nil && saved == nil {
		sectionHeader(style.T("acquisition.formats"), "")
		secondaryText(style.T("formats.none"))
		return
	}
	title := saved.GetName()
	if title == "" {
		title = style.T("formats.new")
	}
	sectionHeader(title, "")
	if t.err != nil {
		dangerText(errorMessage(t.err))
	}
	if st.format == nil {
		switch {
		case isNew:
			st.format0 = &acquisitionv1.CustomFormat{}
		case saved != nil:
			st.format0 = saved
		}
		if st.format0 != nil {
			st.format = proto.CloneOf(st.format0)
		}
	}
	d := st.format
	if d == nil {
		return
	}
	edited := func() { st.notice = "" }
	group("format", "", "", func(g *settingsGroup) {
		g.row(style.T("formats.name"), "", nil, func() {
			name := d.GetName()
			ui.TextInput(bindSignal(&name, func(v string) {
				d.SetName(v)
				edited()
				a.dirty()
			})).Style(mygostyle.Width(288)).Label(style.T("formats.name"))
		})
		rename := d.GetIncludeWhenRenaming()
		g.switchRow(style.T("formats.rename"), style.T("formats.renameDetail"), &rename, func(v bool) {
			d.SetIncludeWhenRenaming(v)
			edited()
		})
	})
	add := func() {
		linkButton(style.T("formats.addCondition")).OnClick(func() {
			kind := acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_RELEASE_TITLE
			d.SetSpecifications(append(d.GetSpecifications(), acquisitionv1.CustomFormatSpec_builder{Kind: &kind}.Build()))
			edited()
			a.dirty()
		})
	}
	groupWith("conditions", style.T("formats.conditions"), add, style.T("formats.conditionsFooter"), func(g *settingsGroup) {
		specs := d.GetSpecifications()
		for i, s := range specs {
			idx := i
			g.block(func() {
				specForm(s, func() {
					d.SetSpecifications(slices.Delete(slices.Clone(specs), idx, idx+1))
				})
			})
		}
		if len(specs) == 0 {
			g.note(style.T("formats.noConditions"), false)
		}
	})
	// The edits of conditions change them in place: the notice of saving
	// stays until something differs from what is saved.
	changed := !proto.Equal(d, st.format0)
	if changed {
		st.notice = ""
	}
	complete := !slices.ContainsFunc(d.GetSpecifications(), func(s *acquisitionv1.CustomFormatSpec) bool {
		if strings.TrimSpace(s.GetName()) == "" {
			return true
		}
		if ranged(s.GetKind()) {
			return s.GetMax() <= s.GetMin()
		}
		return strings.TrimSpace(s.GetValue()) == ""
	})
	label := style.T("action.save")
	if isNew {
		label = style.T("acquisition.create")
	}
	a.acquisitionSave(label, changed && strings.TrimSpace(d.GetName()) != "" && complete, changed, func() {
		f := proto.CloneOf(d)
		f.SetName(strings.TrimSpace(f.GetName()))
		a.acquisitionAction("save", func(ctx context.Context, s string) error {
			if isNew {
				_, err := a.profileService(s).CreateCustomFormat(ctx, acquisitionv1.CreateCustomFormatRequest_builder{Format: f}.Build())
				return err
			}
			_, err := a.profileService(s).UpdateCustomFormat(ctx, acquisitionv1.UpdateCustomFormatRequest_builder{Format: f}.Build())
			return err
		}, func() {
			if isNew {
				a.replace(back)
				return
			}
			st.format0, st.format, st.notice = f, proto.CloneOf(f), "acquisition.saved"
		})
	})
	if !isNew {
		a.removeButton("formats.remove", "formats.removeConfirm", "formats.removeDetail", st.format0.GetName(),
			func(ctx context.Context, s string) error {
				_, err := a.profileService(s).DeleteCustomFormat(ctx, acquisitionv1.DeleteCustomFormatRequest_builder{Id: new(st.format0.GetId())}.Build())
				return err
			}, back)
	}
}

// specForm builds the form of a custom format's condition, changing it in
// place, and calls onRemove when its Remove is clicked.
func specForm(s *acquisitionv1.CustomFormatSpec, onRemove func()) {
	colors := style.Colors()
	dirty := currentDirty()
	kind := s.GetKind()
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		labels := make([]string, len(specKinds))
		i := 0
		for j, k := range specKinds {
			labels[j] = style.T(k.title)
			if k.kind == kind {
				i = j
			}
		}
		choose(style.T("formats.kind"), &i, labels, func(i int) {
			s.SetKind(specKinds[i].kind)
			s.SetValue("")
			s.SetMin(0)
			s.SetMax(0)
			s.SetExceptLanguage(false)
		})
		name := s.GetName()
		ui.TextInput(bindSignal(&name, func(v string) {
			s.SetName(v)
			dirty()
		})).Placeholder(style.T("formats.conditionName")).Style(mygostyle.Grow(1), mygostyle.MinWidth(160)).Label(style.T("formats.conditionName"))
		dangerButton(style.T("formats.removeCondition"), false, onRemove)
	})
	ui.Row().Style(mygostyle.Gap(16), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		if patterned(kind) {
			value := s.GetValue()
			ui.TextInput(bindSignal(&value, func(v string) {
				s.SetValue(v)
				dirty()
			})).Placeholder(style.T("formats.pattern")).Key("pattern").Style(mygostyle.Grow(1), mygostyle.MinWidth(240)).Label(style.T("formats.pattern"))
		}
		list, ok := specChoices[kind]
		if kind == acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_LANGUAGE {
			// The languages, named in the app's language.
			values := append([]string{"Original", "Unknown"}, releaseLanguages...)
			labels := make([]string, len(values))
			for i, v := range values {
				labels[i] = releaseLanguageName(v)
			}
			list, ok = [2][]string{values, labels}, true
		}
		if ok {
			values, labels := list[0], list[1]
			if labels == nil {
				labels = values
			}
			if !slices.Contains(values, s.GetValue()) {
				label := s.GetValue()
				if label == "" {
					label = style.T("formats.choose")
				}
				values, labels = append([]string{s.GetValue()}, values...), append([]string{label}, labels...)
			}
			i := max(0, slices.Index(values, s.GetValue()))
			choose(style.T("formats.value"), &i, labels, func(i int) {
				s.SetValue(values[i])
			})
		}
		if ranged(kind) {
			step := 1.0
			if kind == acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_SIZE {
				step = 0.1
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				numberField(style.T("formats.min"), s.GetMin(), 0, 1_000_000, step, s.SetMin)
				style.Text(ui.Text("–"), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				numberField(style.T("formats.max"), s.GetMax(), 0, 1_000_000, step, s.SetMax)
				if step < 1 {
					secondaryText(style.T("formats.gigabytes"))
				}
			})
		}
		check := func(label string, on bool, set func(bool)) {
			ui.Checkbox(bindBoolChange(&on, set), label).Key(label)
		}
		if kind == acquisitionv1.CustomFormatSpecKind_CUSTOM_FORMAT_SPEC_KIND_LANGUAGE {
			check(style.T("formats.exceptLanguage"), s.GetExceptLanguage(), s.SetExceptLanguage)
		}
		check(style.T("formats.negate"), s.GetNegate(), s.SetNegate)
		check(style.T("formats.required"), s.GetRequired(), s.SetRequired)
	})
}

// splitList returns the entries of a list typed with sep between them.
func splitList(s, sep string) []string {
	var list []string
	for x := range strings.SplitSeq(s, sep) {
		if x = strings.TrimSpace(x); x != "" {
			list = append(list, x)
		}
	}
	return list
}

// editEntry opens the form of a delay or release profile, by its ID,
// "new" for a new one.
func (a *App) editEntry(id string) {
	st := &a.settingsState.admin.acquisition
	st.editing, st.err, st.removing = &id, nil, false
}

// entryRow adds a row of a list that opens its form, its trailing
// controls after it.
func entryRow(g *settingsGroup, key, label, detail string, disabled bool, trailing func(), onClick ...func()) ui.Element {
	colors := style.Colors()
	g.divider()
	var b ui.Element
	ui.Row().Key(key).Style(mygostyle.MinHeight(52), mygostyle.Padding(0, 8, 0, 0), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Children(func() {
		attrs := []mygostyle.Attr{
			mygostyle.Grow(1),
			mygostyle.MinWidth(0),
			mygostyle.Padding(10, 16),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Justify(mygostyle.Start),
		}
		if !disabled {
			attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
		}
		b = ui.ButtonBase().Style(attrs...).Label(label).Disabled(disabled)
		b.Children(func() {
			ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
				style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.MaxLines(1))
				if detail != "" {
					style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				}
			})
		})
		if !disabled && len(onClick) > 0 && onClick[0] != nil {
			fn := onClick[0]
			dirty := currentDirty()
			b.OnClick(func() {
				fn()
				dirty()
			})
		}
		if trailing != nil {
			trailing()
		}
	})
	return b
}

// editSurface builds the form of the entry edited on an acquisition page,
// titled newTitle for a new one ("new" or "new-…") and editTitle
// otherwise, in a dialog, or with sheet in a sheet.
func (a *App) editSurface(sheet bool, newTitle, editTitle string, fields func(g *settingsGroup) entryForm) {
	st := &a.settingsState.admin.acquisition
	if st.editing == nil {
		st.closing = closeGuard{}
		return
	}
	open, title := true, editTitle
	if strings.HasPrefix(*st.editing, "new") {
		title = newTitle
	}
	entrySurface(sheet, &open, &st.closing, title, st.busy != "", st.err, &st.removing, fields)
	if !open {
		st.editing, st.removing = nil, false
	}
}

// delayDraft is a delay profile as edited, its delays in minutes and its
// tags as typed.
type delayDraft struct {
	usenet, torrent, ed2k, bypassQuality, bypassScore bool
	preferred                                         acquisitionv1.DownloadProtocol
	usenetDelay, torrentDelay, ed2kDelay, minScore    float64
	tags                                              string
}

// enabled returns the protocols the draft enables.
func (d delayDraft) enabled() []acquisitionv1.DownloadProtocol {
	var out []acquisitionv1.DownloadProtocol
	for _, p := range []struct {
		on       bool
		protocol acquisitionv1.DownloadProtocol
	}{
		{d.usenet, acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_USENET},
		{d.torrent, acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT},
		{d.ed2k, acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_ED2K},
	} {
		if p.on {
			out = append(out, p.protocol)
		}
	}
	return out
}

// preferredProtocol returns the preferred protocol among those enabled.
func (d delayDraft) preferredProtocol() acquisitionv1.DownloadProtocol {
	enabled := d.enabled()
	if slices.Contains(enabled, d.preferred) || len(enabled) == 0 {
		return cmp.Or(d.preferred, acquisitionv1.DownloadProtocol_DOWNLOAD_PROTOCOL_USENET)
	}
	return enabled[0]
}

func minutesOf(d *durationpb.Duration) float64 {
	return float64((d.AsDuration() + 30*time.Second) / time.Minute)
}

func delayDraftOf(p *acquisitionv1.DelayProfile) delayDraft {
	return delayDraft{
		usenet: p.GetEnableUsenet(), torrent: p.GetEnableTorrent(), ed2k: p.GetEnableEd2K(),
		preferred:   p.GetPreferredProtocol(),
		usenetDelay: minutesOf(p.GetUsenetDelay()), torrentDelay: minutesOf(p.GetTorrentDelay()), ed2kDelay: minutesOf(p.GetEd2KDelay()),
		bypassQuality: p.GetBypassIfHighestQuality(), bypassScore: p.GetBypassIfAboveCustomFormatScore(),
		minScore: float64(p.GetMinimumCustomFormatScore()), tags: strings.Join(p.GetTags(), ", "),
	}
}

// profile returns the delay profile p as edited.
func (d delayDraft) profile(p *acquisitionv1.DelayProfile) *acquisitionv1.DelayProfile {
	n := proto.CloneOf(p)
	n.SetEnableUsenet(d.usenet)
	n.SetEnableTorrent(d.torrent)
	n.SetEnableEd2K(d.ed2k)
	n.SetPreferredProtocol(d.preferredProtocol())
	n.SetUsenetDelay(durationpb.New(time.Duration(d.usenetDelay) * time.Minute))
	n.SetTorrentDelay(durationpb.New(time.Duration(d.torrentDelay) * time.Minute))
	n.SetEd2KDelay(durationpb.New(time.Duration(d.ed2kDelay) * time.Minute))
	n.SetBypassIfHighestQuality(d.bypassQuality)
	n.SetBypassIfAboveCustomFormatScore(d.bypassScore)
	n.SetMinimumCustomFormatScore(int32(d.minScore))
	n.SetTags(nil)
	if !p.GetDefault() {
		n.SetTags(splitList(d.tags, ","))
	}
	return n
}

func (a *App) delayProfilesPage() {
	st := &a.settingsState.admin.acquisition
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	sectionHeader(style.T("acquisition.delays"), style.T("rules.delaysMessage"))
	t := adminTask(a, &st.delays, "delay-profiles", func(ctx context.Context, s string) ([]*acquisitionv1.DelayProfile, error) {
		res, err := a.profileService(s).ListDelayProfiles(ctx, &acquisitionv1.ListDelayProfilesRequest{})
		return res.GetProfiles(), err
	})
	list := t.value
	var ordered []*acquisitionv1.DelayProfile
	for _, p := range list {
		if !p.GetDefault() {
			ordered = append(ordered, p)
		}
	}
	move := func(i, by int) {
		ids := make([]string, len(ordered))
		for j, p := range ordered {
			ids[j] = p.GetId()
		}
		ids[i], ids[i+by] = ids[i+by], ids[i]
		a.acquisitionAction("reorder", func(ctx context.Context, s string) error {
			_, err := a.profileService(s).ReorderDelayProfiles(ctx, acquisitionv1.ReorderDelayProfilesRequest_builder{Ids: ids}.Build())
			return err
		}, nil)
	}
	summary := func(p *acquisitionv1.DelayProfile) string {
		var protocols []string
		if p.GetEnableUsenet() {
			protocols = append(protocols, style.T("acquisition.usenet"))
		}
		if p.GetEnableTorrent() {
			protocols = append(protocols, style.T("acquisition.torrent"))
		}
		if p.GetEnableEd2K() {
			protocols = append(protocols, style.T("acquisition.edonkey"))
		}
		preferred := cmp.Or(protocolTitle(p.GetPreferredProtocol()), style.T("acquisition.usenet"))
		parts := []string{strings.Join(protocols, " + "), style.T("rules.prefers", "protocol", preferred)}
		if p.GetEnableUsenet() {
			parts = append(parts, style.T("rules.usenetDelayOf", "minutes", int(minutesOf(p.GetUsenetDelay()))))
		}
		if p.GetEnableTorrent() {
			parts = append(parts, style.T("rules.torrentDelayOf", "minutes", int(minutesOf(p.GetTorrentDelay()))))
		}
		if p.GetEnableEd2K() {
			parts = append(parts, style.T("rules.edonkeyDelayOf", "minutes", int(minutesOf(p.GetEd2KDelay()))))
		}
		return joinDetail(parts...)
	}
	add := func() {
		linkButton(style.T("rules.add")).OnClick(func() {
			a.editEntry("new")
			st.delay = delayDraft{usenet: true, torrent: true, ed2k: true}
			a.dirty()
		})
	}
	edited := acquisitionv1.DelayProfile_builder{}.Build()
	groupWith("delays", style.T("rules.delaysInOrder"), add, style.T("rules.delaysFooter"), func(g *settingsGroup) {
		for _, p := range list {
			prof := p
			if st.editing != nil && *st.editing == prof.GetId() {
				edited = prof
			}
			label := strings.Join(prof.GetTags(), ", ")
			if prof.GetDefault() {
				label = style.T("rules.defaultDelay")
			}
			i := slices.Index(ordered, prof)
			trailing := func() {
				if prof.GetDefault() {
					return
				}
				moveButton(true, i == 0 || st.busy != "", func() {
					move(i, -1)
				})
				moveButton(false, i == len(ordered)-1 || st.busy != "", func() {
					move(i, 1)
				})
			}
			entryRow(g, prof.GetId(), label, summary(prof), false, trailing, func() {
				a.editEntry(prof.GetId())
				st.delay = delayDraftOf(prof)
			})
		}
		if t.err != nil {
			g.note(errorMessage(t.err), true)
		}
		if st.err != nil && st.editing == nil {
			g.note(errorMessage(st.err), true)
		}
	})
	a.editSurface(false, style.T("rules.newDelay"), style.T("rules.editDelay"), func(g *settingsGroup) entryForm { return a.delayForm(g, edited) })
}

// delayForm adds the fields of the delay profile p, or of a new one.
func (a *App) delayForm(g *settingsGroup, p *acquisitionv1.DelayProfile) entryForm {
	st := &a.settingsState.admin.acquisition
	d := &st.delay
	isNew := p.GetId() == ""
	if !p.GetDefault() {
		g.row(style.T("rules.tags"), style.T("rules.delayTagsDetail"), nil, func() {
			ui.TextInput(bindStringDirty(&d.tags)).Style(mygostyle.Width(288)).Label(style.T("rules.tags"))
		})
	}
	g.switchRow(style.T("acquisition.usenet"), "", &d.usenet)
	g.switchRow(style.T("acquisition.torrent"), "", &d.torrent)
	g.switchRow(style.T("acquisition.edonkey"), "", &d.ed2k)
	if enabled := d.enabled(); len(enabled) > 1 {
		g.row(style.T("rules.preferred"), "", nil, func() {
			i := max(slices.Index(enabled, d.preferredProtocol()), 0)
			names := make([]string, len(enabled))
			for j, p := range enabled {
				names[j] = protocolTitle(p)
			}
			choose(style.T("rules.preferred"), &i, names, func(i int) {
				d.preferred = enabled[i]
			})
		})
	}
	minutes := func(label string, value *float64) {
		g.row(label, style.T("rules.minutes"), nil, func() {
			ui.NumberInput(bindFloat(value), 0, 525600, 1).Style(mygostyle.Width(128)).Label(label)
		})
	}
	if d.usenet {
		minutes(style.T("rules.usenetDelay"), &d.usenetDelay)
	}
	if d.torrent {
		minutes(style.T("rules.torrentDelay"), &d.torrentDelay)
	}
	if d.ed2k {
		minutes(style.T("rules.edonkeyDelay"), &d.ed2kDelay)
	}
	g.switchRow(style.T("rules.bypassQuality"), style.T("rules.bypassQualityDetail"), &d.bypassQuality)
	g.switchRow(style.T("rules.bypassScore"), "", &d.bypassScore)
	if d.bypassScore {
		g.row(style.T("rules.minScore"), "", nil, func() {
			ui.NumberInput(bindFloat(&d.minScore), -100000, 100000, 1).Style(mygostyle.Width(128)).Label(style.T("rules.minScore"))
		})
	}
	valid := len(d.enabled()) > 0 && (p.GetDefault() || len(splitList(d.tags, ",")) > 0)
	done := func() { st.editing = nil }
	save := func() {
		n := d.profile(p)
		a.acquisitionAction("save", func(ctx context.Context, s string) error {
			if isNew {
				_, err := a.profileService(s).CreateDelayProfile(ctx, acquisitionv1.CreateDelayProfileRequest_builder{Profile: n}.Build())
				return err
			}
			_, err := a.profileService(s).UpdateDelayProfile(ctx, acquisitionv1.UpdateDelayProfileRequest_builder{Profile: n}.Build())
			return err
		}, done)
	}
	var remove func()
	if !isNew && !p.GetDefault() {
		remove = func() {
			a.acquisitionAction("delete", func(ctx context.Context, s string) error {
				_, err := a.profileService(s).DeleteDelayProfile(ctx, acquisitionv1.DeleteDelayProfileRequest_builder{Id: new(p.GetId())}.Build())
				return err
			}, done)
		}
	}
	return entryForm{valid: valid, draft: *d, save: save, remove: remove}
}

// releaseDraft is a release profile as edited: its terms one a line, its
// indexer as plugin/indexer, and its tags as typed.
type releaseDraft struct {
	name, required, ignored, indexer, tags string
	enabled                                bool
}

func releaseDraftOf(p *acquisitionv1.ReleaseProfile) releaseDraft {
	d := releaseDraft{
		name: p.GetName(), enabled: p.GetEnabled(), tags: strings.Join(p.GetTags(), ", "),
		required: strings.Join(p.GetRequired(), "\n"), ignored: strings.Join(p.GetIgnored(), "\n"),
	}
	if i := p.GetIndexer(); i != nil {
		d.indexer = i.GetPluginId() + "/" + i.GetIndexerId()
	}
	return d
}

func (a *App) releaseProfilesPage() {
	st := &a.settingsState.admin.acquisition
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	sectionHeader(style.T("acquisition.releases"), style.T("rules.releasesMessage"))
	t := adminTask(a, &st.releases, "release-profiles", func(ctx context.Context, s string) ([]*acquisitionv1.ReleaseProfile, error) {
		res, err := a.profileService(s).ListReleaseProfiles(ctx, &acquisitionv1.ListReleaseProfilesRequest{})
		return res.GetProfiles(), err
	})
	indexers := a.acquisitionIndexers().value.GetIndexers()
	indexerName := func(p *acquisitionv1.ReleaseProfile) string {
		ref := p.GetIndexer()
		if ref == nil {
			return ""
		}
		for _, x := range indexers {
			if x.GetPluginId() == ref.GetPluginId() && x.GetId() == ref.GetIndexerId() {
				return x.GetName()
			}
		}
		return ref.GetIndexerId()
	}
	add := func() {
		linkButton(style.T("rules.add")).OnClick(func() {
			a.editEntry("new")
			st.release = releaseDraft{enabled: true}
			a.dirty()
		})
	}
	groupWith("releases", style.T("acquisition.releases"), add, style.T("rules.releasesFooter"), func(g *settingsGroup) {
		for _, p := range t.value {
			prof := p
			var parts []string
			if !prof.GetEnabled() {
				parts = append(parts, style.T("acquisition.off"))
			}
			if n := len(prof.GetRequired()); n > 0 {
				parts = append(parts, style.T("rules.requiredCount", "count", n))
			}
			if n := len(prof.GetIgnored()); n > 0 {
				parts = append(parts, style.T("rules.ignoredCount", "count", n))
			}
			parts = append(parts, indexerName(prof), strings.Join(prof.GetTags(), ", "))
			label := cmpOr(prof.GetName(), style.T("rules.unnamed"))
			entryRow(g, prof.GetId(), label, joinDetail(parts...), false, nil, func() {
				a.editEntry(prof.GetId())
				st.release = releaseDraftOf(prof)
			})
		}
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(t.value) == 0:
			g.note(style.T("rules.noReleases"), false)
		}
	})
	a.editSurface(true, style.T("rules.newRelease"), style.T("rules.editRelease"), func(g *settingsGroup) entryForm {
		id := *st.editing
		if id == "new" {
			id = ""
		}
		return a.releaseForm(g, id, indexers)
	})
}

// releaseForm adds the fields of the release profile of an ID, "" for a
// new one.
func (a *App) releaseForm(g *settingsGroup, id string, indexers []*acquisitionv1.Indexer) entryForm {
	st := &a.settingsState.admin.acquisition
	d := &st.release
	g.row(style.T("rules.name"), "", nil, func() {
		ui.TextInput(bindStringDirty(&d.name)).Style(mygostyle.Width(288)).Label(style.T("rules.name"))
	})
	g.switchRow(style.T("rules.enabled"), "", &d.enabled)
	terms := func(value *string, label, detail string) {
		g.block(func() {
			colors := style.Colors()
			ui.Column().Style(mygostyle.Gap(6)).Children(func() {
				style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
				style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				ui.TextArea(bindStringDirty(value)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(76)).Label(label)
			})
		})
	}
	terms(&d.required, style.T("rules.required"), style.T("rules.requiredDetail"))
	terms(&d.ignored, style.T("rules.ignored"), style.T("rules.ignoredDetail"))
	g.row(style.T("rules.indexer"), "", nil, func() {
		values, labels := []string{""}, []string{style.T("rules.allIndexers")}
		for _, x := range indexers {
			values, labels = append(values, x.GetPluginId()+"/"+x.GetId()), append(labels, x.GetName())
		}
		if d.indexer != "" && !slices.Contains(values, d.indexer) {
			_, rest, _ := strings.Cut(d.indexer, "/")
			values, labels = append(values, d.indexer), append(labels, rest)
		}
		i := max(0, slices.Index(values, d.indexer))
		choose(style.T("rules.indexer"), &i, labels, func(i int) {
			d.indexer = values[i]
		})
	})
	g.row(style.T("rules.tags"), style.T("rules.releaseTagsDetail"), nil, func() {
		ui.TextInput(bindStringDirty(&d.tags)).Style(mygostyle.Width(288)).Label(style.T("rules.tags"))
	})
	required, ignored := splitList(d.required, "\n"), splitList(d.ignored, "\n")
	done := func() { st.editing = nil }
	save := func() {
		b := acquisitionv1.ReleaseProfile_builder{
			Id: &id, Name: new(strings.TrimSpace(d.name)), Enabled: &d.enabled,
			Required: required, Ignored: ignored, Tags: splitList(d.tags, ","),
		}
		if plugin, indexer, ok := strings.Cut(d.indexer, "/"); ok {
			b.Indexer = acquisitionv1.IndexerRef_builder{PluginId: &plugin, IndexerId: &indexer}.Build()
		}
		p := b.Build()
		a.acquisitionAction("save", func(ctx context.Context, s string) error {
			if id == "" {
				_, err := a.profileService(s).CreateReleaseProfile(ctx, acquisitionv1.CreateReleaseProfileRequest_builder{Profile: p}.Build())
				return err
			}
			_, err := a.profileService(s).UpdateReleaseProfile(ctx, acquisitionv1.UpdateReleaseProfileRequest_builder{Profile: p}.Build())
			return err
		}, done)
	}
	var remove func()
	if id != "" {
		remove = func() {
			a.acquisitionAction("delete", func(ctx context.Context, s string) error {
				_, err := a.profileService(s).DeleteReleaseProfile(ctx, acquisitionv1.DeleteReleaseProfileRequest_builder{Id: &id}.Build())
				return err
			}, done)
		}
	}
	return entryForm{valid: len(required)+len(ignored) > 0, draft: *d, save: save, remove: remove}
}

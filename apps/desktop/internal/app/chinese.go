package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// Acquisition's rules of Chinese releases and metadata (docs/chinese.md):
// title rules, MoviePilot's 识别词, which block or rewrite releases'
// titles before they are parsed, with a test of a title against them; and
// library rules, MoviePilot's categories, which choose the library and
// quality profile of a movie or series added by a request or by hand.

func (a *App) titleRuleService(id string) acquisitionv1connect.TitleRuleServiceClient {
	return acquisitionv1connect.NewTitleRuleServiceClient(a.connectHTTP(), serverURL(id))
}

func (a *App) libraryRuleService(id string) acquisitionv1connect.LibraryRuleServiceClient {
	return acquisitionv1connect.NewLibraryRuleServiceClient(a.connectHTTP(), serverURL(id))
}

// titleRulesState is the state of title rules, every title's or an item's:
// the rule edited in its dialog, and the test of a title against them.
type titleRulesState struct {
	list    task[[]*acquisitionv1.TitleRule]
	reload  int
	editing *string // the ID of the rule edited, "" for a new one
	draft   titleRuleDraft
	invalid []*acquisitionv1.InvalidTitleRule // why the line saved does not parse
	busy    bool
	err     error
	// removing asks before deleting the rule edited, and closing before
	// its form closes with its changes.
	removing bool
	closing  closeGuard

	title, description string
	testing            bool
	result             *acquisitionv1.TestTitleRulesResponse
	testErr            error
}

// titleRuleDraft is a title rule as edited.
type titleRuleDraft struct {
	line, comment string
	enabled       bool
}

// titleRulesOf returns the state of the title rules of an item on a
// server, every title's when item is "".
func (a *App) titleRulesOf(server, item string) *titleRulesState {
	st := &a.settingsState.admin.acquisition
	if st.titleRules == nil {
		st.titleRules = map[string]*titleRulesState{}
	}
	k := key(server, item)
	if st.titleRules[k] == nil {
		st.titleRules[k] = &titleRulesState{}
	}
	return st.titleRules[k]
}

// titleRuleKinds name the kinds of title rules.
var titleRuleKinds = map[acquisitionv1.TitleRuleKind]string{
	acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_BLOCK:          "titlerules.block",
	acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_REPLACE:        "titlerules.replace",
	acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_OFFSET:         "titlerules.offset",
	acquisitionv1.TitleRuleKind_TITLE_RULE_KIND_REPLACE_OFFSET: "titlerules.replaceOffset",
}

// titleRulesPage is acquisition's page of the title rules, every title's,
// in order.
func (a *App) titleRulesPage() {
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	sectionHeader(style.T("titlerules.title"), style.T("titlerules.message"))
	a.titleRules(a.chosenServer().GetId(), "")
}

// titleRules builds the title rules of an item, every title's when item is
// "", to add, edit and move, and the test of a title against them.
func (a *App) titleRules(server, item string) {
	st := a.titleRulesOf(server, item)
	t := load(a, &st.list, key("title-rules", server, item, a.generation, st.reload), func(ctx context.Context) ([]*acquisitionv1.TitleRule, error) {
		res, err := a.titleRuleService(server).ListTitleRules(ctx, acquisitionv1.ListTitleRulesRequest_builder{ItemId: unlessEmpty(item)}.Build())
		return res.GetRules(), err
	})
	list := t.value
	title, footer := style.T("titlerules.inOrder"), style.T("titlerules.footer")
	if item != "" {
		title, footer = style.T("titlerules.ofTitle"), style.T("titlerules.ofTitleFooter")
	}
	var edited *acquisitionv1.TitleRule
	group("title-rules", title, footer, func(g *settingsGroup) {
		for i, r := range list {
			if st.editing != nil && *st.editing == r.GetId() {
				edited = r
			}
			var parts []string
			if !r.GetEnabled() {
				parts = append(parts, style.T("acquisition.off"))
			}
			if k, ok := titleRuleKinds[r.GetKind()]; ok {
				parts = append(parts, style.T(k))
			}
			parts = append(parts, r.GetComment())
			trailing := func() {
				moveButton(true, i == 0 || st.busy, func() {
					a.reorderTitleRules(st, server, item, moved(list, i, -1))
				}).Key("up-" + r.GetId())
				moveButton(false, i == len(list)-1 || st.busy, func() {
					a.reorderTitleRules(st, server, item, moved(list, i, 1))
				}).Key("down-" + r.GetId())
			}
			entryRow(g, r.GetId(), r.GetLine(), joinDetail(parts...), false, trailing, func() {
				id := r.GetId()
				st.editing, st.err, st.invalid, st.removing = &id, nil, nil, false
				st.draft = titleRuleDraft{line: r.GetLine(), comment: r.GetComment(), enabled: r.GetEnabled()}
			})
		}
		switch {
		case t.err != nil:
			g.note(errorMessage(t.err), true)
		case t.loaded && len(list) == 0:
			g.note(style.T("titlerules.none"), false)
		}
		if st.err != nil && st.editing == nil {
			g.note(errorMessage(st.err), true)
		}
		if t.loaded && t.err == nil {
			g.addRow(style.T("titlerules.add"), func() {
				st.editing, st.err, st.invalid, st.removing = new(""), nil, nil, false
				st.draft = titleRuleDraft{enabled: true}
			})
		}
	})
	a.titleRulesTest(st, server, item)
	if st.editing == nil || *st.editing != "" && edited == nil {
		st.closing = closeGuard{}
		return
	}
	open, dialogTitle := true, style.T("titlerules.newTitle")
	if edited != nil {
		dialogTitle = style.T("titlerules.editTitle")
	}
	entrySurface(false, &open, &st.closing, dialogTitle, st.busy, st.err, &st.removing, func(g *settingsGroup) entryForm {
		return a.titleRuleForm(g, st, server, item, edited)
	})
	if !open {
		st.editing, st.removing = nil, false
	}
}

// moved returns the IDs of the rules with the one at i moved by places.
func moved[T interface{ GetId() string }](list []T, i, by int) []string {
	ids := make([]string, len(list))
	for j, x := range list {
		ids[j] = x.GetId()
	}
	ids[i], ids[i+by] = ids[i+by], ids[i]
	return ids
}

// titleRulesAction runs a change of title rules in the background, busy
// until it ends; done runs on the main thread if it succeeded.
func (a *App) titleRulesAction(st *titleRulesState, server string, fn func(ctx context.Context, s acquisitionv1connect.TitleRuleServiceClient) error, done func()) {
	st.busy, st.err = true, nil
	s := a.titleRuleService(server)
	go func() {
		err := fn(a.ctx, s)
		a.opts.Update(func() {
			st.busy, st.err = false, err
			if err != nil {
				return
			}
			st.reload++
			if done != nil {
				done()
			}
		})
	}()
}

func (a *App) reorderTitleRules(st *titleRulesState, server, item string, ids []string) {
	a.titleRulesAction(st, server, func(ctx context.Context, s acquisitionv1connect.TitleRuleServiceClient) error {
		_, err := s.ReorderTitleRules(ctx, acquisitionv1.ReorderTitleRulesRequest_builder{ItemId: unlessEmpty(item), Ids: ids}.Build())
		return err
	}, nil)
}

// titleRuleForm adds the fields of the rule r, or of a new one when nil:
// its line, which is checked before it is saved, whether it is on, and
// its note.
func (a *App) titleRuleForm(g *settingsGroup, st *titleRulesState, server, item string, r *acquisitionv1.TitleRule) entryForm {
	colors := style.Colors()
	d := &st.draft
	g.block(func() {
		ui.Column().Style(mygostyle.Gap(6)).Children(func() {
			style.Text(ui.Text(style.T("titlerules.line")), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			style.Text(ui.Text(style.T("titlerules.lineDetail")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			lineSig := bindSignal(&d.line, func(string) {
				st.invalid = nil
				a.dirty()
			})
			ui.TextInput(lineSig).Style(mygostyle.Width(mygostyle.Fill)).Label(style.T("titlerules.line"))
			for _, x := range st.invalid {
				footnote(x.GetMessage(), true)
			}
		})
	})
	g.switchRow(style.T("rules.enabled"), "", &d.enabled)
	g.row(style.T("titlerules.comment"), "", nil, func() {
		ui.TextInput(bindStringDirty(&d.comment)).Style(mygostyle.Width(224)).Label(style.T("titlerules.comment"))
	})
	line := strings.TrimSpace(d.line)
	done := func() { st.editing = nil }
	save := func() {
		rule := acquisitionv1.TitleRule_builder{Id: unlessEmpty(r.GetId()), Line: &line, Enabled: new(d.enabled), Comment: new(strings.TrimSpace(d.comment)), ItemId: unlessEmpty(item)}.Build()
		var invalid []*acquisitionv1.InvalidTitleRule
		a.titleRulesAction(st, server, func(ctx context.Context, s acquisitionv1connect.TitleRuleServiceClient) error {
			// A line that does not parse is shown, not saved.
			check, err := s.TestTitleRules(ctx, acquisitionv1.TestTitleRulesRequest_builder{Title: new("-"), Lines: []string{line}}.Build())
			if err != nil {
				return err
			}
			if invalid = check.GetInvalid(); len(invalid) > 0 {
				return nil
			}
			if r == nil {
				_, err = s.CreateTitleRule(ctx, acquisitionv1.CreateTitleRuleRequest_builder{Rule: rule}.Build())
			} else {
				_, err = s.UpdateTitleRule(ctx, acquisitionv1.UpdateTitleRuleRequest_builder{Rule: rule}.Build())
			}
			return err
		}, func() {
			if st.invalid = invalid; len(invalid) == 0 {
				done()
			}
		})
	}
	var remove func()
	if r != nil {
		remove = func() {
			id := r.GetId()
			a.titleRulesAction(st, server, func(ctx context.Context, s acquisitionv1connect.TitleRuleServiceClient) error {
				_, err := s.DeleteTitleRule(ctx, acquisitionv1.DeleteTitleRuleRequest_builder{Id: &id}.Build())
				return err
			}, done)
		}
	}
	return entryForm{valid: line != "", draft: *d, save: save, remove: remove}
}

// titleRulesTest builds the test of a release's title against the saved
// title rules, every title's and, of an item, the item's.
func (a *App) titleRulesTest(st *titleRulesState, server, item string) {
	colors := style.Colors()
	run := func() {
		title, description := strings.TrimSpace(st.title), strings.TrimSpace(st.description)
		if title == "" || st.testing {
			return
		}
		st.testing, st.testErr = true, nil
		s := a.titleRuleService(server)
		go func() {
			res, err := s.TestTitleRules(a.ctx, acquisitionv1.TestTitleRulesRequest_builder{Title: &title, Description: &description, ItemId: unlessEmpty(item)}.Build())
			a.opts.Update(func() { st.testing, st.result, st.testErr = false, res, err })
		}()
	}
	group("title-rules-test", style.T("titlerules.test"), style.T("titlerules.testFooter"), func(g *settingsGroup) {
		g.block(func() {
			ui.Column().Style(mygostyle.Gap(8)).Children(func() {
				ui.TextInput(bindStringDirty(&st.title)).Placeholder(style.T("titlerules.testTitle")).OnSubmit(func() {
					run()
					a.dirty()
				}).Key("title").Style(mygostyle.Width(mygostyle.Fill)).Label(style.T("titlerules.testTitle"))
				ui.TextInput(bindString(&st.description)).Placeholder(style.T("titlerules.testDescription")).OnSubmit(func() {
					run()
					a.dirty()
				}).Key("description").Style(mygostyle.Width(mygostyle.Fill)).Label(style.T("titlerules.testDescription"))
				ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
					label := style.T("titlerules.run")
					if st.testing {
						label = "…"
					}
					smallButton(label, strings.TrimSpace(st.title) == "" || st.testing, func() {
						run()
					})
					if st.testErr != nil {
						dangerText(errorMessage(st.testErr))
					}
				})
			})
		})
		r := st.result
		if r == nil {
			return
		}
		g.divider()
		row := func(label, value string) {
			if value == "" {
				return
			}
			ui.Row().Key(label).Style(mygostyle.Padding(4, 16), mygostyle.Gap(12)).Children(func() {
				style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Width(112), mygostyle.NoShrink(true))
				style.Text(ui.Text(value), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1), mygostyle.MinWidth(0)).Selectable()
			})
		}
		ui.Column().Key("result").Style(mygostyle.Padding(6, 0)).Children(func() {
			row(style.T("titlerules.result"), r.GetTitle())
			row(style.T("titlerules.testDescription"), r.GetDescription())
			applied := style.T("titlerules.noneApplied")
			if len(r.GetApplied()) > 0 {
				applied = strings.Join(r.GetApplied(), "\n")
			}
			row(style.T("titlerules.applied"), applied)
			if p := r.GetParsed(); p != nil {
				row(style.T("titlerules.parsedTitles"), strings.Join(p.GetTitles(), " / "))
				if p.GetYear() > 0 {
					row(style.T("titlerules.year"), fmt.Sprint(p.GetYear()))
				}
				if p.GetSeason() > 0 || p.GetFullSeason() {
					row(style.T("titlerules.season"), fmt.Sprint(p.GetSeason()))
				}
				episodes := p.GetEpisodes()
				if len(episodes) == 0 {
					episodes = p.GetAbsoluteEpisodes()
				}
				row(style.T("titlerules.episodes"), joinNumbers(episodes))
				row(style.T("titlerules.quality"), p.GetQuality().GetName())
				row(style.T("titlerules.group"), p.GetReleaseGroup())
			}
			var ids []string
			for _, k := range slices.Sorted(maps.Keys(r.GetExplicitIds())) {
				ids = append(ids, k+": "+r.GetExplicitIds()[k])
			}
			row(style.T("titlerules.ids"), strings.Join(ids, ", "))
		})
	})
}

// unlessEmpty returns a pointer to s, nil when it is empty: a field
// left unset rather than set empty, which its validation would reject.
func unlessEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// joinNumbers joins numbers with commas.
func joinNumbers(ns []int32) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = fmt.Sprint(n)
	}
	return strings.Join(s, ", ")
}

// libraryRuleDraft is a library rule as edited, its lists as typed.
type libraryRuleDraft struct {
	name, languages, countries, genres string
	enabled                            bool
	yearFrom, yearTo                   float64
	library, profile                   string
}

// libraryRuleKinds are the kinds library rules are of, with the kinds of
// their libraries and quality profiles.
var libraryRuleKinds = []struct {
	kind    libraryv1.ItemKind
	library libraryv1.LibraryKind
	profile acquisitionv1.MediaKind
	title   string
}{
	{libraryv1.ItemKind_ITEM_KIND_MOVIE, libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, acquisitionv1.MediaKind_MEDIA_KIND_MOVIE, "acquisition.movies"},
	{libraryv1.ItemKind_ITEM_KIND_SERIES, libraryv1.LibraryKind_LIBRARY_KIND_SHOWS, acquisitionv1.MediaKind_MEDIA_KIND_SERIES, "acquisition.series"},
}

// splitRuleList returns the entries of a library rule's list as typed,
// separated by commas, Chinese commas or spaces.
func splitRuleList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == '\t' || r == '\n' })
}

// libraryRulesPage is acquisition's page of the library rules, of movies
// and of series, in order.
func (a *App) libraryRulesPage() {
	st := &a.settingsState.admin.acquisition
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	sectionHeader(style.T("libraryrules.title"), style.T("libraryrules.message"))
	t := adminTask(a, &st.libraryRules, "library-rules", func(ctx context.Context, s string) (*acquisitionv1.ListLibraryRulesResponse, error) {
		return a.libraryRuleService(s).ListLibraryRules(ctx, &acquisitionv1.ListLibraryRulesRequest{})
	})
	libraries, profiles := a.adminLibraries().value, a.qualityProfiles().value
	libraryName := func(id string) string {
		for _, l := range libraries {
			if l.GetId() == id {
				return l.GetName()
			}
		}
		return id
	}
	var edited *acquisitionv1.LibraryRule
	for _, k := range libraryRuleKinds {
		var ofKind []*acquisitionv1.LibraryRule
		for _, r := range t.value.GetRules() {
			if r.GetKind() == k.kind {
				ofKind = append(ofKind, r)
			}
		}
		var presets []*acquisitionv1.LibraryRulePreset
		for _, p := range t.value.GetPresets() {
			if p.GetKind() == k.kind {
				presets = append(presets, p)
			}
		}
		edit := func(id string, d libraryRuleDraft) {
			a.editEntry(id)
			st.libraryRule = d
		}
		fromPreset := func() {
			if len(presets) == 0 {
				return
			}
			labels, i := []string{style.T("libraryrules.fromPreset")}, 0
			for _, p := range presets {
				labels = append(labels, p.GetName())
			}
			choose(style.T("libraryrules.fromPreset"), &i, labels, func(i int) {
				if i > 0 {
					p := presets[i-1]
					edit(key("new", int32(k.kind)), libraryRuleDraft{
						name: p.GetName(), enabled: true, languages: strings.Join(p.GetLanguages(), ", "),
						countries: strings.Join(p.GetCountries(), ", "), genres: strings.Join(p.GetGenres(), ", "),
					})
				}
			})
		}
		groupWith(key("library-rules", int32(k.kind)), style.T("libraryrules.of", "kind", style.T(k.title)), fromPreset, style.T("libraryrules.footer"), func(g *settingsGroup) {
			for i, r := range ofKind {
				if st.editing != nil && *st.editing == r.GetId() {
					edited = r
				}
				var parts []string
				if !r.GetEnabled() {
					parts = append(parts, style.T("acquisition.off"))
				}
				parts = append(parts, libraryName(r.GetLibraryId()), libraryRuleConditions(r))
				trailing := func() {
					reorder := func(by int) {
						ids, kind := moved(ofKind, i, by), k.kind
						a.acquisitionAction("reorder", func(ctx context.Context, s string) error {
							_, err := a.libraryRuleService(s).ReorderLibraryRules(ctx, acquisitionv1.ReorderLibraryRulesRequest_builder{Kind: &kind, Ids: ids}.Build())
							return err
						}, nil)
					}
					moveButton(true, i == 0 || st.busy != "", func() {
						reorder(-1)
					}).Key("up-" + r.GetId())
					moveButton(false, i == len(ofKind)-1 || st.busy != "", func() {
						reorder(1)
					}).Key("down-" + r.GetId())
				}
				entryRow(g, r.GetId(), r.GetName(), joinDetail(parts...), false, trailing, func() {
					edit(r.GetId(), libraryRuleDraft{
						name: r.GetName(), enabled: r.GetEnabled(), languages: strings.Join(r.GetLanguages(), ", "),
						countries: strings.Join(r.GetCountries(), ", "), genres: strings.Join(r.GetGenres(), ", "),
						yearFrom: float64(r.GetYearFrom()), yearTo: float64(r.GetYearTo()),
						library: r.GetLibraryId(), profile: r.GetQualityProfileId(),
					})
				})
			}
			if t.loaded && t.err == nil && len(ofKind) == 0 {
				g.note(style.T("libraryrules.none"), false)
			}
			if t.loaded && t.err == nil {
				g.addRow(style.T("libraryrules.add"), func() {
					edit(key("new", int32(k.kind)), libraryRuleDraft{enabled: true})
				})
			}
		})
	}
	if t.err != nil {
		dangerText(errorMessage(t.err))
	}
	if st.err != nil && st.editing == nil {
		dangerText(errorMessage(st.err))
	}
	if st.editing == nil {
		return
	}
	kind := edited.GetKind()
	for _, k := range libraryRuleKinds {
		if *st.editing == key("new", int32(k.kind)) {
			kind = k.kind
		}
	}
	for _, k := range libraryRuleKinds {
		if k.kind != kind {
			continue
		}
		a.editSurface(true, style.T("libraryrules.newTitle"), style.T("libraryrules.editTitle"), func(g *settingsGroup) entryForm {
			var libs, profs [][2]string
			for _, l := range libraries {
				if l.GetKind() == k.library {
					libs = append(libs, [2]string{l.GetId(), l.GetName()})
				}
			}
			for _, p := range profiles {
				if p.GetKind() == k.profile {
					profs = append(profs, [2]string{p.GetId(), p.GetName()})
				}
			}
			return a.libraryRuleForm(g, edited, kind, libs, profs)
		})
	}
}

// libraryRuleConditions returns a library rule's conditions, short.
func libraryRuleConditions(r *acquisitionv1.LibraryRule) string {
	var parts []string
	for _, l := range [][]string{r.GetLanguages(), r.GetCountries(), r.GetGenres()} {
		if len(l) > 0 {
			parts = append(parts, strings.Join(l, ","))
		}
	}
	if r.GetYearFrom() > 0 || r.GetYearTo() > 0 {
		year := func(y int32) string {
			if y == 0 {
				return "…"
			}
			return fmt.Sprint(y)
		}
		parts = append(parts, year(r.GetYearFrom())+"–"+year(r.GetYearTo()))
	}
	if len(parts) == 0 {
		return style.T("libraryrules.always")
	}
	return strings.Join(parts, " · ")
}

// libraryRuleForm adds the fields of the library rule r, or of a new one
// of kind when nil, choosing among libraries and profiles, as ID and
// name.
func (a *App) libraryRuleForm(g *settingsGroup, r *acquisitionv1.LibraryRule, kind libraryv1.ItemKind, libraries, profiles [][2]string) entryForm {
	st := &a.settingsState.admin.acquisition
	d := &st.libraryRule
	g.row(style.T("rules.name"), "", nil, func() {
		ui.TextInput(bindStringDirty(&d.name)).Style(mygostyle.Width(256)).Label(style.T("rules.name"))
	})
	g.switchRow(style.T("rules.enabled"), "", &d.enabled)
	list := func(value *string, label, detail string) {
		g.row(label, detail, nil, func() {
			ui.TextInput(bindStringDirty(value)).Key(label).Style(mygostyle.Width(224)).Label(label)
		})
	}
	list(&d.languages, style.T("libraryrules.languages"), style.T("libraryrules.languagesDetail"))
	list(&d.countries, style.T("libraryrules.countries"), style.T("libraryrules.countriesDetail"))
	list(&d.genres, style.T("libraryrules.genres"), style.T("libraryrules.genresDetail"))
	g.row(style.T("libraryrules.years"), style.T("libraryrules.yearsDetail"), nil, func() {
		ui.Row().Style(mygostyle.NoShrink(true), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.NumberInput(bindFloat(&d.yearFrom), 0, 9999, 1).Key("from").Style(mygostyle.Width(96)).Label(style.T("libraryrules.yearFrom"))
			secondaryText("–")
			ui.NumberInput(bindFloat(&d.yearTo), 0, 9999, 1).Key("to").Style(mygostyle.Width(96)).Label(style.T("libraryrules.yearTo"))
		})
	})
	// A choice no longer offered, such as a deleted library, stays shown
	// until changed.
	choice := func(label, detail, none string, value *string, options [][2]string) {
		g.row(label, detail, nil, func() {
			values, labels := []string{""}, []string{none}
			for _, o := range options {
				values, labels = append(values, o[0]), append(labels, o[1])
			}
			if *value != "" && !slices.Contains(values, *value) {
				values, labels = append(values, *value), append(labels, *value)
			}
			chooseString(label, value, values, labels)
		})
	}
	choice(style.T("requestsettings.library"), "", style.T("requestsettings.none"), &d.library, libraries)
	choice(style.T("requestsettings.profile"), style.T("libraryrules.profileDetail"), style.T("libraryrules.settingsProfile"), &d.profile, profiles)
	valid := strings.TrimSpace(d.name) != "" && d.library != "" && (d.yearFrom == 0 || d.yearTo == 0 || d.yearFrom <= d.yearTo)
	done := func() { st.editing = nil }
	save := func() {
		countries := splitRuleList(d.countries)
		for i, x := range countries {
			countries[i] = strings.ToUpper(x)
		}
		rule := acquisitionv1.LibraryRule_builder{
			Id: unlessEmpty(r.GetId()), Kind: &kind, Name: new(strings.TrimSpace(d.name)), Enabled: new(d.enabled),
			Languages: splitRuleList(d.languages), Countries: countries, Genres: splitRuleList(d.genres),
			YearFrom: new(int32(d.yearFrom)), YearTo: new(int32(d.yearTo)),
			LibraryId: new(d.library), QualityProfileId: unlessEmpty(d.profile),
		}.Build()
		a.acquisitionAction("save", func(ctx context.Context, s string) error {
			if r == nil {
				_, err := a.libraryRuleService(s).CreateLibraryRule(ctx, acquisitionv1.CreateLibraryRuleRequest_builder{Rule: rule}.Build())
				return err
			}
			_, err := a.libraryRuleService(s).UpdateLibraryRule(ctx, acquisitionv1.UpdateLibraryRuleRequest_builder{Rule: rule}.Build())
			return err
		}, done)
	}
	var remove func()
	if r != nil {
		remove = func() {
			id := r.GetId()
			a.acquisitionAction("delete", func(ctx context.Context, s string) error {
				_, err := a.libraryRuleService(s).DeleteLibraryRule(ctx, acquisitionv1.DeleteLibraryRuleRequest_builder{Id: &id}.Build())
				return err
			}, done)
		}
	}
	return entryForm{valid: valid, draft: *d, save: save, remove: remove}
}

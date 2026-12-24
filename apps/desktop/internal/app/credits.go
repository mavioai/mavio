package app

import (
	"context"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// creditEntry is a person credited on an item.
type creditEntry struct {
	personID, name, role string
	tmdb                 string // of a discovered title's credit, whose page is Discover's
	kind                 libraryv1.CreditKind
	order                int32
	photo                string
}

func (e creditEntry) cast() bool {
	return e.kind == libraryv1.CreditKind_CREDIT_KIND_ACTOR || e.kind == libraryv1.CreditKind_CREDIT_KIND_GUEST_STAR
}

// crewLabels are the crew's jobs in the order the credits list them.
var crewLabels = []struct {
	kind  libraryv1.CreditKind
	label string
}{
	{libraryv1.CreditKind_CREDIT_KIND_CREATOR, "item.creators"},
	{libraryv1.CreditKind_CREDIT_KIND_DIRECTOR, "item.director"},
	{libraryv1.CreditKind_CREDIT_KIND_WRITER, "item.writers"},
	{libraryv1.CreditKind_CREDIT_KIND_AUTHOR, "credits.authors"},
	{libraryv1.CreditKind_CREDIT_KIND_PRODUCER, "item.producers"},
	{libraryv1.CreditKind_CREDIT_KIND_COMPOSER, "item.music"},
	{libraryv1.CreditKind_CREDIT_KIND_CONDUCTOR, "credits.conductors"},
	{libraryv1.CreditKind_CREDIT_KIND_LYRICIST, "credits.lyricists"},
	{libraryv1.CreditKind_CREDIT_KIND_ARTIST, "credits.artists"},
	{libraryv1.CreditKind_CREDIT_KIND_NARRATOR, "credits.narrators"},
	{libraryv1.CreditKind_CREDIT_KIND_OTHER, "credits.other"},
}

// jobKeys are the crew's jobs the strings name, by TMDB's English name in
// lowercase.
var jobKeys = map[string]string{
	"director":                  "credits.jobDirector",
	"screenplay":                "credits.jobScreenplay",
	"writer":                    "credits.jobWriter",
	"story":                     "credits.jobStory",
	"novel":                     "credits.jobNovel",
	"teleplay":                  "credits.jobTeleplay",
	"characters":                "credits.jobCharacters",
	"producer":                  "credits.jobProducer",
	"executive producer":        "credits.jobExecutiveProducer",
	"co-producer":               "credits.jobCoProducer",
	"associate producer":        "credits.jobAssociateProducer",
	"co-executive producer":     "credits.jobCoExecutiveProducer",
	"line producer":             "credits.jobLineProducer",
	"original music composer":   "credits.jobOriginalMusicComposer",
	"composer":                  "credits.jobComposer",
	"music":                     "credits.jobMusic",
	"editor":                    "credits.jobEditor",
	"director of photography":   "credits.jobDirectorOfPhotography",
	"casting":                   "credits.jobCasting",
	"production design":         "credits.jobProductionDesign",
	"art direction":             "credits.jobArtDirection",
	"costume design":            "credits.jobCostumeDesign",
	"set decoration":            "credits.jobSetDecoration",
	"makeup artist":             "credits.jobMakeupArtist",
	"visual effects supervisor": "credits.jobVisualEffectsSupervisor",
	"sound designer":            "credits.jobSoundDesigner",
	"animation":                 "credits.jobAnimation",
	"stunt coordinator":         "credits.jobStuntCoordinator",
	"assistant director":        "credits.jobAssistantDirector",
	"script supervisor":         "credits.jobScriptSupervisor",
	"music supervisor":          "credits.jobMusicSupervisor",
	"supervising sound editor":  "credits.jobSupervisingSoundEditor",
}

// jobName returns a crew member's job in the UI's language where the
// strings name it, else as the metadata provider tells it.
func jobName(role string) string {
	if k, ok := jobKeys[strings.ToLower(strings.TrimSpace(role))]; ok {
		return style.T(k)
	}
	return role
}

// jobNames returns crew jobs joined with commas, each in the UI's language.
func jobNames(roles string) string {
	parts := strings.Split(roles, ", ")
	for i, p := range parts {
		parts[i] = jobName(p)
	}
	return strings.Join(parts, ", ")
}

// crewRank returns where a job comes among crewLabels, past them when it
// is not one of them.
func crewRank(k libraryv1.CreditKind) int {
	for i, l := range crewLabels {
		if l.kind == k {
			return i
		}
	}
	return len(crewLabels)
}

// libraryCredits returns an item's credits of people of the server. An
// actor credited for several characters is listed once, as the first of
// them.
func (a *App) libraryCredits(server string, credits []*libraryv1.Credit) []creditEntry {
	seen := map[string]bool{}
	var out []creditEntry
	for _, c := range credits {
		p := c.GetPerson()
		if p == nil {
			continue
		}
		e := creditEntry{
			personID: p.GetId(), name: p.GetName(), role: c.GetRole(), kind: c.GetKind(), order: c.GetOrder(),
			photo: a.imageOf(server, p.GetImages(), libraryv1.ImageKind_IMAGE_KIND_PRIMARY).GetUrl(),
		}
		if e.cast() {
			if seen[e.personID] {
				continue
			}
			seen[e.personID] = true
		}
		out = append(out, e)
	}
	return out
}

// coreCredits returns the credits of the core's details, for when the
// server's own cannot be had: the cast in billing order, then the crew,
// whose jobs the core does not tell.
func coreCredits(d *capiv1.Details) []creditEntry {
	var out []creditEntry
	for i, c := range d.GetCredits() {
		kind := libraryv1.CreditKind_CREDIT_KIND_OTHER
		if c.GetCast() {
			kind = libraryv1.CreditKind_CREDIT_KIND_ACTOR
		}
		out = append(out, creditEntry{
			personID: c.GetPersonId(), name: c.GetName(), role: c.GetRole(), kind: kind, order: int32(i), photo: c.GetPhoto().GetUrl(),
		})
	}
	return out
}

// shelfCrew are the jobs the cast shelf shows after the cast.
var shelfCrew = []libraryv1.CreditKind{
	libraryv1.CreditKind_CREDIT_KIND_CREATOR, libraryv1.CreditKind_CREDIT_KIND_DIRECTOR, libraryv1.CreditKind_CREDIT_KIND_WRITER,
}

// castShelf builds the cast in billing order, then the creators,
// directors and writers, with See All opening the whole cast and crew.
func (a *App) castShelf(server, id string, credits []creditEntry) {
	var shown []creditEntry
	for _, e := range credits {
		if e.cast() || slices.Contains(shelfCrew, e.kind) {
			shown = append(shown, e)
		}
	}
	if len(shown) == 0 {
		return
	}
	slices.SortStableFunc(shown, func(x, y creditEntry) int {
		if x.cast() != y.cast() {
			if x.cast() {
				return -1
			}
			return 1
		}
		return int(x.order - y.order)
	})
	label := func(e creditEntry) string {
		if e.cast() {
			return e.role
		}
		return style.T(crewLabels[crewRank(e.kind)].label)
	}
	all := func() { a.router.Push("/credits/" + server + "/" + id); a.dirty() }
	a.labeledShelf(key("cast", server, id), style.T("item.cast"), all, style.T("credits.all"), func() {
		for i, e := range shown {
			a.personTile(server, e, label(e), 120).Key(i)
		}
	})
}

// personTile builds a credited person width wide: their photo, else the
// placeholder of missing artwork, their name, and under it a label, such as the character they
// play or their job; it opens their page.
func (a *App) personTile(server string, e creditEntry, label string, width float32) ui.Element {
	colors := style.Colors()
	photo := width - 24
	if style.TV() {
		// On the television, as large as the web UI's, and focused as a card
		// is (docs/tv.md §4).
		width, photo = 160, 144
	}
	hoveredSig := ui.NewSignal(false)
	b := ui.ButtonBase().Style(
		s.Cursor(s.CursorPointer), s.Direction(s.Vertical), s.Width(width), s.Gap(4), s.Align(s.Center),
		s.Pressed(s.Opacity(0.8)),
	).Label(e.name).OnHover(hoveredSig.Set)
	focused := a.cardFocus(b)
	b.Children(func() {
		circleAttrs := []s.Attr{s.Width(photo), s.Height(photo), s.Radius(photo / 2), s.Background(style.Color(colors.Fill))}
		if focused {
			circleAttrs = append(circleAttrs, artRingAttr())
		} else {
			circleAttrs = append(circleAttrs, hoverStyle(hoveredSig, artRingAttr()))
		}
		circle := ui.Box().Style(circleAttrs...)
		circle.Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(photo/2), s.Overflow(s.Clip)).Children(func() {
				if bitmap := a.opts.Images.Get(e.photo, photo, scale); bitmap != nil {
					ui.Image(bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
				} else {
					noArtwork("profile", photo)
				}
			})
		})
		style.Text(ui.Text(e.name), style.Type().Callout).Style(
			s.TextColor(style.Color(colors.TextPrimary)), s.TextAlign(s.Center), s.MaxLines(2), s.Margin(4, 0, 0),
			hoverStyle(hoveredSig, s.Underline(true)),
		)
		style.Text(ui.Text(label), style.Type().Footnote).Style(s.TextColor(style.Color(colors.TextSecondary)), s.TextAlign(s.Center), s.MaxLines(2))
	})
	b.OnClick(func() {
		a.openPerson(server, e)
		a.dirty()
	})
	return b
}

// openPerson opens a credited person's page: the server's when it has
// them, else Discover's.
func (a *App) openPerson(server string, e creditEntry) {
	switch {
	case e.personID != "":
		a.router.Push("/person/" + server + "/" + e.personID)
	case e.tmdb != "":
		a.router.Push(discoveredPersonPath(server, e.tmdb))
	}
}

// creditsState is the state of an item's credits page.
type creditsState struct {
	item task[*libraryv1.GetItemResponse]
}

// creditsPage builds the whole cast and crew of an item: the cast in
// billing order, then the crew by job; the crew alone when crew.
func (a *App) creditsPage(r *ui.Route, server, id string, crew bool) {
	st := a.creditStates[key(server, id)]
	if st == nil {
		st = &creditsState{}
		a.creditStates[key(server, id)] = st
	}
	t := load(a, &st.item, key("item", server, id, a.generation), func(ctx context.Context) (*libraryv1.GetItemResponse, error) {
		return a.itemService(server).GetItem(ctx, libraryv1.GetItemRequest_builder{Id: &id}.Build())
	})
	if taskStatus(t, func() { st.item.key = "" }, nil) {
		return
	}
	title := style.T("item.cast")
	if crew {
		title = style.T("credits.fullCrew")
	}
	r.Title(title)
	credits := a.libraryCredits(server, t.value.GetCredits())
	if crew {
		credits = slices.DeleteFunc(credits, creditEntry.cast)
	}
	colors := style.Colors()
	of := func(kind libraryv1.CreditKind) []creditEntry {
		var out []creditEntry
		for _, e := range credits {
			if e.kind == kind {
				out = append(out, e)
			}
		}
		slices.SortStableFunc(out, func(x, y creditEntry) int { return int(x.order - y.order) })
		return out
	}
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Gap(24), s.Padding(0, 0, 40)).Children(func() {
			a.pageHeader(title, func() {
				style.Text(ui.Text(t.value.GetItem().GetName()), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)))
			})
			if len(credits) == 0 {
				style.Text(ui.Text(style.T("credits.none")), style.Type().Body).Style(s.TextColor(style.Color(colors.TextSecondary)), s.Margin(0, style.Layout().Margin))
			}
			a.people(server, style.T("credits.cast"), of(libraryv1.CreditKind_CREDIT_KIND_ACTOR))
			a.people(server, style.T("credits.guestStars"), of(libraryv1.CreditKind_CREDIT_KIND_GUEST_STAR))
			for _, l := range crewLabels {
				a.people(server, style.T(l.label), of(l.kind))
			}
		})
	})
}

// people builds a heading over its people, in a grid.
func (a *App) people(server, title string, credits []creditEntry) {
	if len(credits) == 0 {
		return
	}
	colors := style.Colors()
	ui.Column().Key(title).Style(s.Gap(12)).Children(func() {
		style.Text(ui.Text(title), style.Type().Title3).Style(s.TextColor(style.Color(colors.TextPrimary)), s.Margin(0, style.Layout().Margin))
		ui.Row().Style(s.Padding(0, style.Layout().Margin), s.GapX(style.Layout().Gutter), s.GapY(24), s.Wrap(true)).Children(func() {
			for i, e := range credits {
				role := e.role
				if !e.cast() {
					role = jobName(role)
				}
				a.personTile(server, e, role, 120).Key(i)
			}
		})
	})
}

// crewList builds an item's leading crew, each their job over their
// name, with View Full Crew opening the whole cast and crew. On the
// television, in a region of the page's flow, left and right cross from
// them to the column beside, and View Full Crew is reached by up and down
// only from the last name of a row (docs/tv.md §6.2).
func (a *App) crewList(server, id string, credits []creditEntry) {
	var crew []creditEntry
	for _, e := range credits {
		if !e.cast() && crewRank(e.kind) < len(crewLabels) {
			crew = append(crew, e)
		}
	}
	if len(crew) == 0 {
		return
	}
	slices.SortStableFunc(crew, func(x, y creditEntry) int { return crewRank(x.kind) - crewRank(y.kind) })
	crew = crew[:min(len(crew), 6)]
	ui.Column().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
		a.marked(focusMarks{block: "crew", beside: true}, func() {
			a.crewNames(server, crew)
		})
		a.marked(focusMarks{block: "crew", beside: true, end: true}, func() {
			a.crewMore().OnClick(func() {
				a.router.Push("/crew/" + server + "/" + id)
				a.dirty()
			})
		})
	})
}

// crewMore builds the link under the leading crew opening the whole crew,
// as the web UI's: at the end of the names, before a chevron.
func (a *App) crewMore() ui.Element {
	colors := style.Colors()
	label := style.T("discover.fullCrew")
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("full-crew").Style(s.Gap(4), s.Align(s.Center), s.AlignSelf(s.End), s.Cursor(s.CursorPointer)).Label(label).OnHover(hovered.Set)
	lit := a.tvLink(b, 6)
	colorAttrs := []s.Attr{s.TextColor(style.Color(colors.TextSecondary))}
	if lit {
		colorAttrs = []s.Attr{s.TextColor(s.RGB(0, 0, 0))}
	} else {
		colorAttrs = append(colorAttrs, hoverStyle(hovered, s.TextColor(style.Color(colors.TextPrimary))))
	}
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Callout).Style(colorAttrs...)
		ui.Icon(style.Icon("forward", false)).Style(append([]s.Attr{s.Width(16), s.Height(16)}, colorAttrs...)...)
	})
	return b
}

// crewNames builds the leading crew, each their job over their name,
// opening their page.
func (a *App) crewNames(server string, crew []creditEntry) {
	colors := style.Colors()
	ui.Row().Style(s.GapX(24), s.GapY(16), s.Wrap(true)).Children(func() {
		for i, e := range crew {
			job := style.T(crewLabels[crewRank(e.kind)].label)
			if e.kind == libraryv1.CreditKind_CREDIT_KIND_OTHER && e.role != "" {
				job = jobName(e.role)
			}
			ui.Column().Key(i).Style(s.Width(160), s.Align(s.Start)).Children(func() {
				style.Text(ui.Text(job), style.Type().Headline).Style(s.TextColor(style.Color(colors.TextPrimary)), s.SingleLine(true))
				// One with no page is no link, which focus would stop at.
				if e.personID == "" && e.tmdb == "" {
					style.Text(ui.Text(e.name), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)), s.SingleLine(true), s.MaxWidth(160))
					return
				}
				hovered := ui.NewSignal(false)
				b := ui.ButtonBase().Style(s.Cursor(s.CursorPointer), s.MaxWidth(160)).Label(e.name).OnHover(hovered.Set)
				lit := a.tvLink(b, 6)
				b.Children(func() {
					attrs := []s.Attr{s.SingleLine(true)}
					if lit {
						attrs = append(attrs, s.TextColor(s.RGB(0, 0, 0)))
					} else {
						attrs = append(attrs,
							s.TextColor(style.Color(colors.TextSecondary)),
							hoverStyle(hovered, s.Of(s.TextColor(style.Color(colors.TextPrimary)), s.Underline(true))),
						)
					}
					style.Text(ui.Text(e.name), style.Type().Callout).Style(attrs...)
				})
				b.OnClick(func() {
					a.openPerson(server, e)
					a.dirty()
				})
			})
		}
	})
}

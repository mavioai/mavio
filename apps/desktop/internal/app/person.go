package app

import (
	"context"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// personState is a person's page's state.
type personState struct {
	person task[*libraryv1.Person]
	items  task[[]*capiv1.Card]
	more   bool // the whole biography shown
}

// person builds a person's page, opened from the cast on an item's
// details: their photo, dates, biography and links, and the movies,
// series and episodes of the server crediting them.
func (a *App) person(r *ui.Route, server, id string) {
	st := a.personStates[key(server, id)]
	if st == nil {
		st = &personState{}
		a.personStates[key(server, id)] = st
	}
	items := a.itemService(server)
	t := load(a, &st.person, key("person", server, id, a.generation), func(ctx context.Context) (*libraryv1.Person, error) {
		res, err := items.GetPerson(ctx, libraryv1.GetPersonRequest_builder{Id: &id}.Build())
		return res.GetPerson(), err
	})
	cards := load(a, &st.items, key("personItems", server, id, a.generation), func(ctx context.Context) ([]*capiv1.Card, error) {
		res, err := items.ListItems(ctx, libraryv1.ListItemsRequest_builder{
			PersonId: &id,
			Kinds:    []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_MOVIE, libraryv1.ItemKind_ITEM_KIND_SERIES, libraryv1.ItemKind_ITEM_KIND_EPISODE},
			Sort: []*libraryv1.SortSpec{
				libraryv1.SortSpec_builder{Field: new(libraryv1.SortField_SORT_FIELD_PREMIERE_DATE), Descending: new(true)}.Build(),
			},
		}.Build())
		var cards []*capiv1.Card
		for _, it := range res.GetItems() {
			cards = append(cards, a.cardOf(server, it))
		}
		return cards, err
	})
	if taskStatus(t, func() { st.person.key = "" }, nil) {
		return
	}
	p := t.value
	r.Title(p.GetName())
	colors := style.Colors()
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Gap(32), s.Padding(0, 0, 40)).Children(func() {
			a.personHeader(st, server, p)
			of := func(kind capiv1.CardKind) []*capiv1.Card {
				var out []*capiv1.Card
				for _, card := range cards.value {
					if card.GetKind() == kind {
						out = append(out, card)
					}
				}
				return out
			}
			a.personTitles(style.T("person.movies"), of(capiv1.CardKind_CARD_KIND_MOVIE), false)
			a.personTitles(style.T("person.series"), of(capiv1.CardKind_CARD_KIND_SERIES), false)
			a.personTitles(style.T("person.episodes"), of(capiv1.CardKind_CARD_KIND_EPISODE), true)
			switch {
			case cards.err != nil:
				style.Text(ui.Text(errorMessage(cards.err)), style.Type().Body).Style(s.TextColor(style.Color(colors.Danger)), s.Margin(0, style.Layout().Margin))
			case cards.loaded && len(cards.value) == 0:
				style.Text(ui.Text(style.T("person.none")), style.Type().Body).Style(s.TextColor(style.Color(colors.TextSecondary)), s.Margin(0, style.Layout().Margin))
			}
		})
	})
}

// yearsBetween returns the whole years from one date to another.
func yearsBetween(from, to time.Time) int {
	years := to.Year() - from.Year()
	if to.Month() < from.Month() || (to.Month() == from.Month() && to.Day() < from.Day()) {
		years--
	}
	return years
}

func (a *App) personHeader(st *personState, server string, p *libraryv1.Person) {
	colors := style.Colors()
	const w = 208
	ui.Row().Style(s.Padding(a.pageTop(), style.Layout().Margin, 0), s.Gap(24), s.Align(s.Start), s.Wrap(true)).Children(func() {
		ui.Box().Style(s.Width(w), s.Height(w*1.5), s.NoShrink(true), s.Radius(14), s.Overflow(s.Clip), s.Background(style.Color(colors.Fill)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if bitmap := a.opts.Images.Get(a.imageOf(server, p.GetImages(), libraryv1.ImageKind_IMAGE_KIND_PRIMARY).GetUrl(), w, scale); bitmap != nil {
				ui.Image(bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			} else {
				noArtwork("profile", w)
			}
		})
		ui.Column().Style(s.Basis(320), s.Grow(1), s.MaxWidth(768), s.Gap(12)).Children(func() {
			style.Text(ui.Text(p.GetName()), style.Type().Title1).Style(s.TextColor(style.Color(colors.TextPrimary))).Selectable()
			var facts []string
			if p.HasBirthDate() {
				born := p.GetBirthDate().AsTime()
				end := time.Now()
				if p.HasDeathDate() {
					end = p.GetDeathDate().AsTime()
				}
				facts = append(facts, style.T("person.born", "date", longDate(born), "age", yearsBetween(born, end)))
			}
			if p.GetBirthPlace() != "" {
				facts = append(facts, p.GetBirthPlace())
			}
			if p.HasDeathDate() {
				facts = append(facts, style.T("person.died", "date", longDate(p.GetDeathDate().AsTime())))
			}
			for _, f := range facts {
				style.Text(ui.Text(f), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)))
			}
			if bio := p.GetOverview(); bio != "" {
				ui.Column().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
					attrs := []s.Attr{s.TextColor(style.Color(colors.TextPrimary))}
					if !st.more {
						attrs = append(attrs, s.MaxLines(5))
					}
					style.Text(ui.Text(bio), style.Type().Body).Style(attrs...).Selectable()
					label := style.T("person.more")
					if st.more {
						label = style.T("person.less")
					}
					linkButton(label).OnClick(func() {
						st.more = !st.more
						a.dirty()
					})
				})
			}
			if links := p.GetExternalUrls(); len(links) > 0 && a.opts.OpenURL != nil {
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Padding(4, 0, 0)).Children(func() {
					for i, l := range links {
						b := ui.ButtonBase().Key(i).Style(
							s.Height(30), s.Padding(0, 14), s.Gap(6), s.Radius(design.RadiusFull), s.Align(s.Center),
							s.Background(style.Color(colors.Fill)),
							s.Hover(s.Background(style.Color(colors.FillSelected))),
						).Label(l.GetName())
						b.Children(func() {
							style.Text(ui.Text(l.GetName()), style.Type().Footnote).Style(s.FontWeight(600), s.TextColor(style.Color(colors.TextPrimary)))
							ui.Icon(style.Icon("external", false)).Style(s.Width(14), s.Height(14), s.TextColor(style.Color(colors.TextSecondary)))
						})
						b.OnClick(func() {
							_ = a.opts.OpenURL(l.GetUrl())
						})
					}
				})
			}
		})
	})
}

// linkButton builds a button of accent text.
func linkButton(label string) ui.Element {
	colors := style.Colors()
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Label(label).OnHover(hovered.Set)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Callout).Style(
			s.FontWeight(600),
			s.TextColor(style.Color(colors.AccentText)),
			hoverStyle(hovered, s.Underline(true)),
		)
	})
	return b
}

// personTitles builds a section of a person's titles, a grid of posters,
// or of thumbnails when thumb.
func (a *App) personTitles(title string, cards []*capiv1.Card, thumb bool) {
	if len(cards) == 0 {
		return
	}
	colors := style.Colors()
	width, _ := a.gridColumns()
	if thumb {
		width, _ = a.thumbColumns()
	}
	ui.Column().Style(s.Gap(12)).Children(func() {
		ui.Row().Style(s.Padding(0, style.Layout().Margin), s.Gap(8), s.Align(s.End)).Children(func() {
			style.Text(ui.Text(title), style.Type().Title3).Style(s.TextColor(style.Color(colors.TextPrimary)))
			style.Text(ui.Text(fmt.Sprint(len(cards))), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)))
		})
		ui.Row().Style(s.Padding(0, style.Layout().Margin), s.Gap(style.Layout().Gutter), s.Wrap(true)).Children(func() {
			for _, card := range cards {
				if thumb {
					a.thumbCard(card, width)
				} else {
					a.posterCard(card, width)
				}
			}
		})
	})
}

// thumbColumns returns the width of the thumbnail cards of a grid filling
// the page, and how many there are.
func (a *App) thumbColumns() (float32, int) {
	avail := a.contentWidth - 2*style.Layout().Margin
	gap := style.Layout().Gutter
	cols := max(int((avail+gap)/(style.Layout().Thumbnail+gap)), 1)
	return (avail - gap*float32(cols-1)) / float32(cols), cols
}

// longDate formats a date as the web UI's long date style does.
func longDate(t time.Time) string { return t.UTC().Format("January 2, 2006") }

package app

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// heroInterval is how long the hero shows each title.
const heroInterval = 9 * time.Second

// heroTitles is how many titles the hero shows at most.
const heroTitles = 5

// homeState is Home's state: its rows, all of them each time the core
// sends them as the servers answer.
type homeState struct {
	key     string
	rows    []*capiv1.Row
	err     error
	loading bool
	started time.Time // when it started loading
	// heroAt is the title the hero shows and heroSince when it began, or
	// how long it had shown while the pointer was over the hero, which
	// pauses it.
	heroAt     int
	heroSince  time.Time
	heroShown  time.Duration
	heroPaused bool
}

// loadHome loads Home again when the servers' content changed.
func (a *App) loadHome() {
	h := &a.homeState
	k := key("home", a.generation)
	if h.key == k {
		return
	}
	h.key, h.loading, h.started = k, true, time.Now()
	go func() {
		_, err := a.opts.Core.Stream(a.ctx, capiv1.Request_builder{LoadHome: &capiv1.LoadHome{}}.Build(), func(m *capiv1.Message) {
			rows := m.GetRows().GetRows()
			a.opts.Update(func() {
				if h.key == k {
					h.rows = rows
				}
			})
		})
		a.opts.Update(func() {
			if h.key == k {
				h.err, h.loading = err, false
			}
		})
	}()
}

// home builds Home: the hero, then the rows.
func (a *App) home() {
	a.loadHome()
	h := &a.homeState
	// Nothing yet from any server: the activity indicator alone.
	if len(h.rows) > 0 && !slices.ContainsFunc(h.rows, func(r *capiv1.Row) bool { return !r.HasLoading() }) {
		loading(h.started)
		return
	}
	if len(h.rows) == 0 {
		switch {
		case h.loading:
			loading(h.started)
		case h.err != nil:
			statusView("error", style.T("state.error"), errorMessage(h.err), func() { h.key = "" })
		case len(a.servers) == 0:
			// An account with access to no server is told why.
			statusView("", style.T("home.noServers"), style.T("home.noServersMessage"), nil)
		default:
			statusView("", style.T("state.empty"), "", nil)
		}
		return
	}
	ui.ScrollView().TrackScroll(a.pageScroll(a.pagePath)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Gap(32), mygostyle.Padding(0, 0, 40)).Children(func() {
			if hero := a.heroEntries(h.rows); len(hero) > 0 {
				a.hero(hero)
			} else {
				header(style.T("nav.home"))
			}
			for _, r := range h.rows {
				a.row(r)
			}
		})
	})
}

// heroEntry is a title the hero shows, and the line above it: the title
// of the row it comes from.
type heroEntry struct {
	card    *capiv1.Card
	eyebrow string
}

// heroKindsFor returns the card kinds eligible for Home's hero; Music Videos
// remain eligible until the app opts into a dedicated Music Space UI.
func heroKindsFor(supportsMusicSpace bool) []capiv1.CardKind {
	if supportsMusicSpace {
		return []capiv1.CardKind{
			capiv1.CardKind_CARD_KIND_MOVIE, capiv1.CardKind_CARD_KIND_SERIES,
			capiv1.CardKind_CARD_KIND_VIDEO,
		}
	}
	return []capiv1.CardKind{
		capiv1.CardKind_CARD_KIND_MOVIE, capiv1.CardKind_CARD_KIND_SERIES,
		capiv1.CardKind_CARD_KIND_VIDEO, capiv1.CardKind_CARD_KIND_MUSIC_VIDEO,
	}
}

// heroEntries returns up to five titles with backdrops from Home's rows,
// Continue Watching aside, as the web UI's.
func (a *App) heroEntries(rows []*capiv1.Row) []heroEntry {
	return heroEntriesWithKinds(rows, heroKindsFor(a.supportsMusicSpace))
}

func heroEntriesWithKinds(rows []*capiv1.Row, kinds []capiv1.CardKind) []heroEntry {
	var out []heroEntry
	seen := map[string]bool{}
	for _, r := range rows {
		if r.GetKind() == capiv1.RowKind_ROW_KIND_CONTINUE_WATCHING || !r.HasItems() {
			continue
		}
		for _, card := range r.GetItems().GetCards() {
			k := key(card.GetServerId(), card.GetItemId())
			if seen[k] || !slices.Contains(kinds, card.GetKind()) || card.GetBackdrop().GetUrl() == "" {
				continue
			}
			seen[k] = true
			out = append(out, heroEntry{card, rowTitle(r)})
			if len(out) == heroTitles {
				return out
			}
		}
	}
	return out
}

// hero builds the titles at the top of Home, one after another, as the
// web UI's: each with the row it comes from, its logo or title, its
// facts, overview and the buttons to play it and open its details. The
// pointer over it pauses it.
func (a *App) hero(entries []heroEntry) {
	c := ui.Current()
	h := &a.homeState
	now := c.Now()
	if h.heroSince.IsZero() {
		h.heroSince = now
	}
	shown := h.heroShown
	if !h.heroPaused {
		shown += now.Sub(h.heroSince)
	}
	if len(entries) > 1 && !h.heroPaused {
		if shown >= heroInterval {
			h.heroAt, h.heroSince, h.heroShown, shown = h.heroAt+1, now, 0, 0
		}
		afterDirty(c, heroInterval-shown)
	}
	at := h.heroAt % len(entries)
	card, eyebrow := entries[at].card, entries[at].eyebrow
	_, wh := windowSize(c)
	tv := style.TV()
	height := float32(470)
	if tv {
		// On the television, 78 % of the screen, behind the bar (docs/tv.md §6.1).
		height = wh * 0.78
	}
	white := mygostyle.RGB(255, 255, 255)
	frame := ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(height), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(style.Color(design.DarkColors.SurfaceRaised))).DragWindow()
	frame.OnHover(func(in bool) {
		paused := in && !tv
		if paused != h.heroPaused {
			if paused {
				h.heroShown = shown
			}
			h.heroPaused, h.heroSince = paused, c.Now()
			a.dirty()
		}
	})
	frame.Children(func() {
		w, _ := windowSize(c)
		if bitmap := a.opts.Images.Get(card.GetBackdrop().GetUrl(), w, scale); bitmap != nil {
			ui.Image(bitmap).Fit(ui.Cover).Key(card.GetItemId()).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0))
		}
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), ui.GradientFill(ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGBA(0, 0, 0, 0.78)}, {At: 0.45, Color: mygostyle.RGBA(0, 0, 0, 0.35)}, {At: 0.75, Color: mygostyle.RGBA(0, 0, 0, 0)}},
		}))
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), ui.GradientFill(ui.LinearGradient{
			Angle: 0,
			Stops: []ui.GradientStop{{At: 0, Color: mygostyle.RGBA(0, 0, 0, 0.55)}, {At: 0.45, Color: mygostyle.RGBA(0, 0, 0, 0)}},
		}))
		textLeft, textBottom, textMaxW := float32(40), float32(40), float32(560)
		if tv {
			textLeft, textBottom, textMaxW = style.Layout().Margin, wh*0.14, 860
		}
		text := ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(textLeft), mygostyle.Bottom(textBottom), mygostyle.MaxWidth(textMaxW), mygostyle.Gap(12))
		text.Children(func() {
			style.Text(ui.Text(strings.ToUpper(eyebrow)), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.LetterSpacing(0.4), mygostyle.TextColor(white.Alpha(0.75)), mygostyle.SingleLine(true))
			logo := false
			if u := card.GetLogo().GetUrl(); u != "" {
				logoH := float32(96)
				if tv {
					logoH = 160
				}
				if bitmap := a.opts.Images.Get(u, 600, scale); bitmap != nil {
					ui.Image(bitmap).Fit(ui.Contain).Style(mygostyle.MaxWidth(448), mygostyle.MaxHeight(logoH), mygostyle.AlignSelf(mygostyle.Start)).Label(card.GetTitle())
					logo = true
				}
			}
			if !logo {
				size := float32(52)
				if tv {
					size = 72
				}
				style.Text(ui.Text(card.GetTitle()), style.Type().Display).Style(mygostyle.FontSize(size), mygostyle.FontWeight(700), mygostyle.LineHeight(1.05), mygostyle.TextColor(white), mygostyle.MaxLines(2))
			}
			facts := []string{}
			if card.GetYear() > 0 {
				facts = append(facts, strconv.Itoa(int(card.GetYear())))
			}
			if r := card.GetRuntimeMs(); r > 0 {
				facts = append(facts, runtime(time.Duration(r)*time.Millisecond))
			}
			facts = append(facts, card.GetGenres()[:min(2, len(card.GetGenres()))]...)
			if len(facts) > 0 || card.GetOfficialRating() != "" {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
					if len(facts) > 0 {
						style.Text(ui.Text(strings.Join(facts, " · ")), style.Type().Callout).Style(mygostyle.TextColor(white.Alpha(0.8)))
					}
					if rating := card.GetOfficialRating(); rating != "" {
						ui.Box().Style(mygostyle.Padding(0, 6), mygostyle.Radius(4), mygostyle.BorderWidth(1), mygostyle.BorderColor(white.Alpha(0.5))).Children(func() {
							style.Text(ui.Text(rating), style.Type().Caption).Style(mygostyle.TextColor(white.Alpha(0.9)))
						})
					}
				})
			}
			if o := card.GetOverview(); o != "" {
				style.Text(ui.Text(o), style.Type().Body).Style(mygostyle.TextColor(white.Alpha(0.85)), mygostyle.MaxLines(3))
			}
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Margin(8, 0, 0)).Children(func() {
				if card.GetKind() != capiv1.CardKind_CARD_KIND_SERIES {
					label := style.T("item.play")
					if card.HasProgress() && card.GetProgress() > 0 {
						label = style.T("item.resume")
					}
					a.heroButton("play", label, true).OnClick(func() {
						a.play(card.GetServerId(), card.GetItemId(), nil)
						a.dirty()
					})
				}
				a.heroButton("info", style.T("item.details"), false).OnClick(func() {
					a.open(card)
					a.dirty()
				})
			})
		})
		if len(entries) > 1 {
			dotsRight, dotsBottom := float32(32), float32(32)
			if tv {
				dotsRight, dotsBottom = style.Layout().Margin, wh*0.14
			}
			dots := ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(dotsRight), mygostyle.Bottom(dotsBottom), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center))
			dots.Children(func() {
				for j, e := range entries {
					dotAttrs := []mygostyle.Attr{mygostyle.Height(6), mygostyle.Radius(3)}
					if j == at {
						dotAttrs = append(dotAttrs, mygostyle.Width(20), mygostyle.Background(white))
					} else {
						dotAttrs = append(dotAttrs, mygostyle.Width(6), mygostyle.Background(white.Alpha(0.45)), mygostyle.Hover(mygostyle.Background(white.Alpha(0.7))))
					}
					dot := ui.ButtonBase().Key(j).Style(dotAttrs...).Label(e.card.GetTitle())
					dot.OnClick(func() {
						h.heroAt, h.heroSince, h.heroShown = j, now, 0
						a.dirty()
					})
				}
			})
		}
	})
}

// heroButton builds a button over artwork: white with black content when
// primary, else translucent. On the television it is 64 points high, and
// white belongs to focus alone (docs/tv.md §4).
func (a *App) heroButton(icon, label string, primary bool) ui.Element {
	key := icon
	if key == "" {
		key = label
	}
	tv := style.TV()
	b := ui.ButtonBase().Key(key).Label(label)
	if tv {
		primary = a.tvFocus(b, false)
	}
	fg, bg := mygostyle.RGB(0, 0, 0), mygostyle.RGB(255, 255, 255)
	hoverBg := mygostyle.RGBA(255, 255, 255, 0.9)
	if !primary {
		fg, bg = mygostyle.RGB(255, 255, 255), mygostyle.RGBA(255, 255, 255, 0.2)
		hoverBg = mygostyle.RGBA(255, 255, 255, 0.3)
	}
	attrs := []mygostyle.Attr{
		mygostyle.Radius(10), mygostyle.Align(mygostyle.Center),
		mygostyle.Background(bg), mygostyle.Pressed(mygostyle.Opacity(0.8)),
	}
	if tv {
		attrs = append(attrs, mygostyle.Height(64), mygostyle.Padding(0, 40), mygostyle.Gap(12))
	} else {
		attrs = append(attrs, mygostyle.Height(44), mygostyle.Padding(0, 24), mygostyle.Gap(8), mygostyle.Hover(mygostyle.Background(hoverBg)))
	}
	b.Style(attrs...)
	b.Children(func() {
		if icon != "" {
			ui.Icon(style.Icon(icon, true)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(fg))
		}
		style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.TextColor(fg), mygostyle.SingleLine(true))
	})
	return b
}

// runtime returns a length as "1 hr 52 min" or "48 min", in the UI's
// language.
func runtime(d time.Duration) string {
	f := func(unit string, n int) string { return style.T("time."+unit, "count", n) }
	m := int(d / time.Minute)
	switch {
	case m < 60:
		return f("minutes", m)
	case m%60 != 0:
		return f("hours", m/60) + " " + f("minutes", m%60)
	}
	return f("hours", m/60)
}

func joinFacts(facts []string) string {
	s := ""
	for i, f := range facts {
		if i > 0 {
			s += " · "
		}
		s += f
	}
	return s
}

// rowTitle returns what names a row.
func rowTitle(r *capiv1.Row) string {
	lib, seed := r.GetLibraryName(), r.GetSeedName()
	switch r.GetKind() {
	case capiv1.RowKind_ROW_KIND_CONTINUE_WATCHING:
		return style.T("home.continueWatching")
	case capiv1.RowKind_ROW_KIND_AVAILABLE_REQUESTS:
		return style.T("home.availableRequests")
	case capiv1.RowKind_ROW_KIND_RECENTLY_ADDED:
		return style.T("home.latest", "library", lib)
	case capiv1.RowKind_ROW_KIND_RECENTLY_RELEASED:
		return style.T("home.recentlyReleased", "library", lib)
	case capiv1.RowKind_ROW_KIND_RECENTLY_AIRED:
		return style.T("home.recentlyAired", "library", lib)
	case capiv1.RowKind_ROW_KIND_TOP_RATED:
		return style.T("home.topRated", "library", lib)
	case capiv1.RowKind_ROW_KIND_TOP_UNPLAYED:
		return style.T("home.topUnplayed", "library", lib)
	case capiv1.RowKind_ROW_KIND_START_WATCHING:
		return style.T("home.startWatching", "library", lib)
	case capiv1.RowKind_ROW_KIND_REDISCOVER:
		return style.T("home.rediscover", "library", lib)
	case capiv1.RowKind_ROW_KIND_BECAUSE_YOU_WATCHED:
		return style.T("home.becauseYouWatched", "title", seed)
	case capiv1.RowKind_ROW_KIND_BECAUSE_YOU_LIKE:
		return style.T("home.becauseYouLike", "title", seed)
	case capiv1.RowKind_ROW_KIND_MORE_IN_GENRE:
		return style.T("home.moreInGenre", "genre", seed)
	case capiv1.RowKind_ROW_KIND_STARRING:
		return style.T("home.starring", "name", seed)
	case capiv1.RowKind_ROW_KIND_DIRECTED_BY:
		return style.T("home.directedBy", "name", seed)
	case capiv1.RowKind_ROW_KIND_TRENDING:
		return style.T("home.trending")
	}
	return r.GetServerName()
}

// row builds a row of Home or of a Recommended tab.
func (a *App) row(r *capiv1.Row) {
	colors := style.Colors()
	switch {
	case r.HasLoading():
		placeholderShelf(8)
		return
	case r.HasUnavailable():
		ui.Row().Key(r.GetId()).Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Icon(style.Icon("offline", false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(style.Color(colors.TextTertiary)))
			style.Text(ui.Text(style.T("home.serverUnreachable", "server", r.GetServerName())), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		})
		return
	}
	title := rowTitle(r)
	if len(a.servers) > 1 && r.GetServerName() != "" && r.GetKind() != capiv1.RowKind_ROW_KIND_UNSPECIFIED {
		title += " · " + r.GetServerName()
	}
	var more func()
	if r.GetMore() && r.GetHubId() != "" {
		more = func() {
			a.router.Push("/hub/" + r.GetServerId() + "/" + r.GetHubId() + "?title=" + url.QueryEscape(title))
		}
	}
	if titles := r.GetTitles().GetTitles(); len(titles) > 0 {
		a.shelf(r.GetId(), title, nil, func() {
			for _, t := range titles {
				a.titleCard(r.GetServerId(), t)
			}
		})
		return
	}
	cards := r.GetItems().GetCards()
	if len(cards) == 0 {
		return
	}
	thumbs := r.GetKind() == capiv1.RowKind_ROW_KIND_CONTINUE_WATCHING || allWide(cards)
	a.shelf(r.GetId(), title, more, func() {
		for _, card := range cards {
			if thumbs {
				a.thumbCard(card, style.Layout().Thumbnail*0.85)
			} else {
				a.posterCard(card, style.Layout().Poster)
			}
		}
	})
}

func allWide(cards []*capiv1.Card) bool {
	for _, card := range cards {
		if !wide(card) {
			return false
		}
	}
	return true
}

// titleCard builds a poster of a title discovery offers, which opens it
// as the server discovers it.
func (a *App) titleCard(server string, t *capiv1.TitleCard) {
	colors := style.Colors()
	w := style.Layout().Poster
	b := ui.ButtonBase().Key(t.GetTitle()+fmt.Sprint(t.GetYear())).Style(
		mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(w), mygostyle.Gap(6), mygostyle.Align(mygostyle.Start),
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
	).Label(t.GetTitle())
	hovered := a.cardFocus(b)
	b.Children(func() {
		a.artwork(capiv1.Artwork_builder{Url: t.GetPosterUrl()}.Build(), "", nil, w, w*1.5, hovered)
		style.Text(ui.Text(t.GetTitle()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Width(w))
		if t.GetYear() > 0 {
			style.Text(ui.Text(fmt.Sprint(t.GetYear())), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
		}
	})
	tmdb, _ := strconv.Atoi(t.GetExternalIds()["tmdb"])
	b.OnClick(func() {
		if tmdb > 0 && server != "" {
			kind := acquisitionv1.MediaKind_MEDIA_KIND_SERIES
			if t.GetMovie() {
				kind = acquisitionv1.MediaKind_MEDIA_KIND_MOVIE
			}
			a.router.Push(titlePath(server, kind, int32(tmdb)))
			a.dirty()
		}
	})
}

// hubPage builds the page of a hub's items, from a row's "more".
func (a *App) hubPage(r *ui.Route) {
	server, hub, title := r.Param("server"), r.Param("hub"), r.Query("title")
	r.Title(title)
	a.cardGrid(key("hub", server, hub), title, nil, func(ctx context.Context, offset, limit uint32) (*capiv1.Page, error) {
		m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{GetHub: capiv1.GetHub_builder{ServerId: server, HubId: hub, Offset: offset, Limit: limit}.Build()}.Build())
		return m.GetPage(), err
	})
}

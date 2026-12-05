package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// scale is the display scale images are loaded for.
const scale = 2

// key joins parts into a key of a task or an element.
func key(parts ...any) string {
	s := make([]string, len(parts))
	for i, p := range parts {
		s[i] = fmt.Sprint(p)
	}
	return strings.Join(s, "/")
}

// errorMessage returns what to tell the user of err.
func errorMessage(c *ui.Context, err error) string {
	if e := coreError(err); e != nil {
		switch e.Code {
		case capiv1.Error_CODE_UNAUTHENTICATED:
			return style.T(c, "auth.wrongPassword")
		case capiv1.Error_CODE_UNREACHABLE:
			return style.T(c, "auth.unreachable")
		}
		if e.Reason != "" {
			return e.Reason
		}
	}
	return style.T(c, "state.error")
}

// segmented builds a segmented control as MyGo's ui.Segmented looks,
// its segments showing the pointing hand under the pointer, as the web
// UI's do.
func segmented(c *ui.Context, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	parts := ui.SegmentedBase(c, selected, len(labels))
	g := parts.Track.AlignItems(ui.Stretch).Padding(t.Space(0.5)).Gap(t.Space(0.5)).Radius(t.Radius).
		Background(t.Surface).Border(1, t.Border)
	g.Children(func() {
		for i, label := range labels {
			s := parts.Segment(i).Padding(t.Space(1), t.Space(3)).Radius(max(t.Radius-t.Space(0.5), 0)).
				TextColor(t.Text).Cursor(ui.CursorPointer)
			switch {
			case i == *selected:
				chosen := t.Background
				if t.Dark {
					chosen = t.SurfacePressed
				}
				s.Background(chosen).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.12))
			case s.Pressed():
				s.Background(t.SurfacePressed)
			case s.Hovered():
				s.Background(t.SurfaceHover)
			}
			s.Children(func() { ui.Text(c, label).SingleLine() })
		}
	})
	return g
}

// secondaryButton builds a button on the fill color.
func secondaryButton(c *ui.Context, icon, label string) ui.Element {
	return tintedButton(c, icon, label, style.Color(style.Colors(c).TextPrimary))
}

// destructiveButton builds a button on the fill color whose label is of
// the danger color.
func destructiveButton(c *ui.Context, label string) ui.Element {
	return tintedButton(c, "", label, style.Color(style.Colors(c).Danger))
}

// tintedButton builds a button on the fill color with content of fg.
func tintedButton(c *ui.Context, icon, label string, fg ui.Color) ui.Element {
	colors := style.Colors(c)
	b := ui.ButtonBase(c).Height(36).Padding(0, 16).Gap(8).Radius(18).AlignItems(ui.Center).Justify(ui.Center).
		Background(style.Color(colors.Fill)).Label(label)
	if b.Hovered() {
		b.Background(style.Color(colors.FillSelected))
	}
	if b.Pressed() {
		b.Opacity(0.8)
	}
	b.Children(func() {
		if icon != "" {
			ui.Icon(c, style.Icon(icon, false)).Size(18, 18).TextColor(fg)
		}
		style.Text(ui.Text(c, label), style.Type(c).Headline).TextColor(fg).SingleLine()
	})
	return b
}

// statusView builds the empty, error or offline state of a screen: an
// icon, a title, a message and a retry action, which retry runs when not
// nil.
func statusView(c *ui.Context, icon, title, message string, retry func()) {
	colors := style.Colors(c)
	ui.Column(c).Grow(1).Padding(48).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		if icon != "" {
			ui.Icon(c, style.Icon(icon, false)).Size(48, 48).TextColor(style.Color(colors.TextTertiary))
		}
		style.Text(ui.Text(c, title), style.Type(c).Title3).TextColor(style.Color(colors.TextPrimary)).TextAlign(ui.Center)
		if message != "" {
			style.Text(ui.Text(c, message), style.Type(c).Body).TextColor(style.Color(colors.TextSecondary)).TextAlign(ui.Center).MaxWidth(420)
		}
		if retry != nil && secondaryButton(c, "retry", style.T(c, "action.retry")).Margin(8, 0, 0).Clicked() {
			retry()
		}
	})
}

// loading builds a page's content on its way, loading since since: the
// activity indicator, centered in the room the page is given.
func loading(c *ui.Context, since time.Time) {
	ui.Column(c).Grow(1).Padding(48).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		activityIndicator(c, 28, since)
	})
}

// activityIndicator builds the activity indicator size wide, for what
// started loading at since: eight spokes in the tertiary text's color,
// fading around the circle and turning a spoke a step, once in 0.9 s. It
// fades in from 0.4 s after since, so that what comes quickly shows
// nothing first.
func activityIndicator(c *ui.Context, size float32, since time.Time) {
	color := style.Color(style.Colors(c).TextTertiary)
	ui.Box(c).Size(size, size).Shrink(0).Role(ui.RoleProgress).Label(style.T(c, "state.loading")).Draw(func(p *ui.Painter, r ui.Rect) {
		const spokes, turn, delay, fade = 8, 900 * time.Millisecond, 400 * time.Millisecond, 300 * time.Millisecond
		now := p.Now()
		shown := now.Sub(since) - delay
		if shown < 0 {
			p.After(-shown)
			return
		}
		alpha := float32(1)
		if shown < fade {
			alpha = float32(shown) / float32(fade)
			p.AnimationFrame()
		}
		step := int(now.UnixMilli()%turn.Milliseconds()) * spokes / int(turn.Milliseconds())
		p.After(turn / spokes)
		// In a box of 24: spokes from 4 to 10 from the center, 2 wide.
		u := r.W / 24
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		for i := range spokes {
			// The spoke i ahead of the one leading is i steps behind it.
			a := float64(i+step) * 2 * math.Pi / spokes
			sin, cos := float32(math.Sin(a)), float32(math.Cos(a))
			var path ui.Path
			path.MoveTo(cx+sin*5*u, cy-cos*5*u).LineTo(cx+sin*9*u, cy-cos*9*u)
			p.StrokePath(&path, 2*u, color.Alpha(alpha*(0.2+0.8*float32(i)/(spokes-1))))
		}
	})
}

// taskStatus builds the state of a task that has no value to show: its
// placeholder while it loads, or the activity indicator without one, else
// its error; it reports whether it built
// one.
func taskStatus[T any](c *ui.Context, t *task[T], retry func(), placeholder func()) bool {
	switch {
	case !t.loaded:
		if placeholder != nil {
			placeholder()
		} else {
			loading(c, t.started)
		}
		return true
	case t.err != nil:
		if e := coreError(t.err); e != nil && e.Code == capiv1.Error_CODE_UNREACHABLE {
			statusView(c, "offline", style.T(c, "state.offline"), "", retry)
		} else {
			statusView(c, "error", style.T(c, "state.error"), errorMessage(c, t.err), retry)
		}
		return true
	}
	return false
}

// artwork builds a card's artwork width × height: the image, else the
// placeholder of missing artwork with icon, or with the icon of card's
// kind when icon is empty, and the card's overlays.
func (a *App) artwork(c *ui.Context, art *capiv1.Artwork, icon string, card *capiv1.Card, width, height float32, hovered bool) {
	colors := style.Colors(c)
	// The fill, which shows on the light theme's white as on the dark.
	box := ui.Box(c).Size(width, height).Shrink(0).Radius(design.RadiusMd).Background(style.Color(colors.Fill))
	artRing(c, box, hovered)
	box.Children(func() {
		ui.Box(c).Fill().Radius(design.RadiusMd).Clip().Children(func() {
			if bitmap := a.opts.Images.Get(art.GetUrl(), width, scale); bitmap != nil {
				ui.Image(c, bitmap).Fill().Fit(ui.Cover)
			} else if art.GetUrl() == "" || a.imageFailed(art.GetUrl(), width) {
				if icon == "" {
					icon = cardIcon(card.GetKind())
				}
				noArtwork(c, icon, width)
			}
			if card == nil {
				return
			}
			white := ui.RGB(255, 255, 255)
			if card.HasProgress() && card.GetProgress() > 0 {
				ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(3).Background(style.Color(colors.Scrim)).Children(func() {
					ui.Box(c).Height(3).WidthPercent(min(card.GetProgress(), 1) * 100).Background(style.Color(colors.Progress))
				})
				if left := time.Duration(float64(card.GetRuntimeMs())*(1-float64(card.GetProgress()))) * time.Millisecond; left > time.Minute && width >= style.Layout(c).Thumbnail/2 && height < width {
					style.Text(ui.Text(c, style.T(c, "item.minutesLeft", "count", int(left.Minutes()))), style.Type(c).Caption).
						TextColor(white).Absolute().Left(8).Bottom(10).Padding(2, 6).Radius(design.RadiusSm).Background(style.Color(colors.Scrim))
				}
			}
			if card.GetPlayed() {
				ui.Box(c).Absolute().Top(6).Right(6).Size(22, 22).Radius(11).Background(style.Color(colors.Scrim)).Center().Children(func() {
					ui.Icon(c, style.Icon("played", true)).Size(16, 16).TextColor(white)
				})
			}
		})
	})
}

// artRing rings a card's artwork el when hovered, or focused on the
// television: a thin ring of the accent a little apart from it, over a
// shadow on the television (libs/design/components.md, States).
func artRing(c *ui.Context, el ui.Element, hovered bool) {
	if !hovered {
		return
	}
	colors := style.Colors(c)
	ring, gap := float32(3), float32(1)
	if style.TV(c) {
		ring, gap = 3.5, 1.5
		el.Shadow(0, 12, 32, 0, style.Color(colors.TvFocusShadow))
	}
	el.Shadow(0, 0, 0, ring, style.Color(colors.Accent)).Shadow(0, 0, 0, gap, style.Color(colors.Background))
}

// noArtwork builds the placeholder of missing artwork, width wide: a quiet
// wash of gray from its top left, gone by 70% of the way, and icon.
func noArtwork(c *ui.Context, icon string, width float32) {
	colors := style.Colors(c)
	fill := style.Color(colors.Fill)
	size := min(width*0.26, 56)
	ui.Box(c).Fill().LinearGradient(ui.LinearGradient{From: fill, To: fill.Alpha(0), Angle: 160, End: 0.7}).Center().Children(func() {
		ui.Icon(c, style.Icon(icon, false)).Size(size, size).TextColor(style.Color(colors.TextTertiary)).Opacity(0.6)
	})
}

// cardIcon returns the icon of a card of kind, on its artwork's
// placeholder.
func cardIcon(kind capiv1.CardKind) string {
	switch kind {
	case capiv1.CardKind_CARD_KIND_SERIES, capiv1.CardKind_CARD_KIND_SEASON, capiv1.CardKind_CARD_KIND_EPISODE:
		return "shows"
	case capiv1.CardKind_CARD_KIND_ARTIST, capiv1.CardKind_CARD_KIND_ALBUM, capiv1.CardKind_CARD_KIND_TRACK, capiv1.CardKind_CARD_KIND_MUSIC_VIDEO:
		return "music"
	case capiv1.CardKind_CARD_KIND_AUDIOBOOK, capiv1.CardKind_CARD_KIND_BOOK:
		return "books"
	case capiv1.CardKind_CARD_KIND_PHOTO_ALBUM, capiv1.CardKind_CARD_KIND_PHOTO:
		return "photos"
	case capiv1.CardKind_CARD_KIND_VIDEO:
		return "homeVideos"
	case capiv1.CardKind_CARD_KIND_FOLDER:
		return "folder"
	case capiv1.CardKind_CARD_KIND_COLLECTION:
		return "collections"
	}
	return "movies"
}

// imageFailed reports whether the image of url shown width wide is not
// coming: it failed to load.
func (a *App) imageFailed(url string, width float32) bool {
	return a.opts.Images.Failed(url, width, scale)
}

// posterCard builds a 2:3 card of width.
func (a *App) posterCard(c *ui.Context, card *capiv1.Card, width float32) {
	colors := style.Colors(c)
	b := ui.ButtonBase(c.Key(key(card.GetServerId(), card.GetItemId()))).Cursor(ui.CursorPointer).Column().Width(width).Gap(6).AlignItems(ui.Start).Label(card.GetTitle())
	hovered := a.cardFocus(c, b) || b.Hovered()
	if b.Pressed() {
		b.Opacity(0.8)
	}
	art := card.GetPoster()
	if art.GetUrl() == "" && card.GetKind() == capiv1.CardKind_CARD_KIND_EPISODE {
		art = card.GetThumb()
	}
	b.Children(func() {
		a.artwork(c, art, "", card, width, width*1.5, hovered)
		style.Text(ui.Text(c, card.GetTitle()), style.Type(c).Headline).TextColor(style.Color(colors.TextPrimary)).SingleLine().Width(width)
		if sub := cardSubtitle(card); sub != "" {
			style.Text(ui.Text(c, sub), style.Type(c).Footnote).TextColor(style.Color(colors.TextSecondary)).SingleLine().Width(width)
		}
	})
	if b.Clicked() {
		a.open(card)
	}
}

// thumbCard builds a 16:9 card of width.
func (a *App) thumbCard(c *ui.Context, card *capiv1.Card, width float32) {
	colors := style.Colors(c)
	b := ui.ButtonBase(c.Key(key(card.GetServerId(), card.GetItemId()))).Cursor(ui.CursorPointer).Column().Width(width).Gap(6).AlignItems(ui.Start).Label(card.GetTitle())
	hovered := a.cardFocus(c, b) || b.Hovered()
	if b.Pressed() {
		b.Opacity(0.8)
	}
	b.Children(func() {
		a.artwork(c, card.GetThumb(), "", card, width, width*9/16, hovered)
		style.Text(ui.Text(c, card.GetTitle()), style.Type(c).Headline).TextColor(style.Color(colors.TextPrimary)).SingleLine().Width(width)
		if sub := card.GetSubtitle(); sub != "" {
			style.Text(ui.Text(c, sub), style.Type(c).Footnote).TextColor(style.Color(colors.TextSecondary)).SingleLine().Width(width)
		}
	})
	if b.Clicked() {
		a.open(card)
	}
}

// cardFocus makes a card one focus moves to in the TV mode, which grows
// by the layout's focus scale with focus while the other cards of its row
// fade to 75 % (docs/tv.md §4), and reports whether it has focus.
func (a *App) cardFocus(c *ui.Context, b ui.Element) bool {
	if !style.TV(c) {
		return false
	}
	focused := a.tvFocus(c, b, false)
	scale := float32(1)
	if focused {
		scale = style.Layout(c).FocusScale
	}
	s := b.Animate("focus", scale, design.DurationFast)
	b.TransformOrigin(0.5, 0.5).Scale(s, s)
	return focused
}

// cardSubtitle returns what a poster card shows under its title.
func cardSubtitle(card *capiv1.Card) string {
	if card.GetSubtitle() != "" {
		return card.GetSubtitle()
	}
	if card.GetYear() > 0 {
		return fmt.Sprint(card.GetYear())
	}
	return ""
}

// open opens a card's details.
func (a *App) open(card *capiv1.Card) {
	a.router.Push("/item/" + card.GetServerId() + "/" + card.GetItemId())
}

// wide reports whether a card shows as a thumbnail card.
func wide(card *capiv1.Card) bool {
	switch card.GetKind() {
	case capiv1.CardKind_CARD_KIND_EPISODE, capiv1.CardKind_CARD_KIND_VIDEO, capiv1.CardKind_CARD_KIND_MUSIC_VIDEO:
		return true
	}
	return false
}

// shelf builds a titled horizontal row of cards; more, when not nil, is
// its "more" action.
func (a *App) shelf(c *ui.Context, id, title string, more func(), cards func()) {
	a.labeledShelf(c, id, title, more, "", cards)
}

// labeledShelf builds a shelf whose "more" action also shows as a link
// of label at its end, when label is not empty.
func (a *App) labeledShelf(c *ui.Context, id, title string, more func(), label string, cards func()) {
	colors := style.Colors(c)
	scroll := a.shelfScroll(id)
	ui.Column(c.Key(id)).Gap(6).Children(func() {
		head := ui.Row(c).Padding(0, style.Layout(c).Margin).Gap(8).AlignItems(ui.Center)
		hovered := head.Hovered()
		head.Children(func() {
			t := style.Text(ui.Text(c, title), style.Type(c).Title3).TextColor(style.Color(colors.TextPrimary)).SingleLine()
			if more != nil {
				t.Cursor(ui.CursorPointer)
				if t.Clicked() {
					more()
				}
			}
			ui.Spacer(c)
			// On the television, See All is the row's last card instead.
			if label != "" && !style.TV(c) && linkButton(c, label).Clicked() {
				more()
			}
			// A remote has no arrows to scroll a row with.
			if scroll.MaxX <= 0 || style.TV(c) {
				return
			}
			w, _ := c.Size()
			step := max(w*0.8, 200)
			back := iconButton(c, "back", style.T(c, "action.scrollBack")).Disabled(scroll.X <= 0).Opacity(arrowOpacity(hovered, scroll.X <= 0))
			if back.Clicked() {
				scroll.ScrollTo(max(scroll.X-step, 0), 0, ui.Smooth)
			}
			fwd := iconButton(c, "forward", style.T(c, "action.scrollForward")).Disabled(scroll.X >= scroll.MaxX).Opacity(arrowOpacity(hovered, scroll.X >= scroll.MaxX))
			if fwd.Clicked() {
				scroll.ScrollTo(min(scroll.X+step, scroll.MaxX), 0, ui.Smooth)
			}
		})
		a.cardRow(c, scroll, func() {
			cards()
			if label != "" && more != nil && style.TV(c) {
				a.seeAllCard(c, label, more, true)
			}
		})
	})
}

// cardRow builds cards in a row that scroll scrolls sideways, without
// bars; on the television focus moving along it scrolls it.
func (a *App) cardRow(c *ui.Context, scroll *ui.ScrollState, cards func()) {
	// The padding leaves room for a hovered card's ring, which the scroll
	// would clip; the column's gap is the less for it.
	row := ui.ScrollHorizontal(c).TrackScroll(scroll).Scrollbars(false)
	gap, pad := style.Layout(c).Gutter*1.5, float32(4)
	if style.TV(c) {
		// Room above and below for a focused card to grow.
		gap, pad = style.Layout(c).Gutter, 20
	}
	row.Children(func() {
		a.inScrollRow(row.Bounds(), scroll, func() {
			ui.Row(c).Padding(pad, style.Layout(c).Margin).Gap(gap).AlignItems(ui.Start).Children(cards)
		})
	})
}

// seeAllCard builds the card ending a row on the television, which opens
// all of what the row shows (docs/tv.md §6.2, §6.3): round as a person's
// when round, else a poster's, focused as a card is.
func (a *App) seeAllCard(c *ui.Context, label string, more func(), round bool) {
	colors := style.Colors(c)
	width, art := style.Layout(c).Poster, style.Layout(c).Poster*1.5
	if round {
		width, art = 160, 144
	}
	b := ui.ButtonBase(c.Key("see-all")).Cursor(ui.CursorPointer).Column().Width(width).Gap(8).AlignItems(ui.Center).Label(label)
	focused := a.cardFocus(c, b) || b.Hovered()
	// The fill, which shows on the light theme's white, where white also
	// belongs to focus alone on the television (docs/tv.md §4).
	bg := colors.Fill
	b.Children(func() {
		box := ui.Column(c).Size(width, art).Radius(design.RadiusMd).Gap(12).Center().Background(style.Color(bg))
		if round {
			box.Size(art, art).Radius(art / 2)
		}
		artRing(c, box, focused)
		box.Children(func() {
			ui.Icon(c, style.Icon("forward", false)).Size(40, 40).TextColor(style.Color(colors.TextPrimary))
			if !round {
				style.Text(ui.Text(c, label), style.Type(c).Headline).TextColor(style.Color(colors.TextPrimary)).TextAlign(ui.Center)
			}
		})
		if round {
			style.Text(ui.Text(c, label), style.Type(c).Callout).TextColor(style.Color(colors.TextPrimary)).TextAlign(ui.Center).MaxLines(2)
		}
	})
	if b.Clicked() {
		more()
	}
}

func arrowOpacity(hovered, atEnd bool) float32 {
	switch {
	case atEnd:
		return 0.3
	case hovered:
		return 1
	}
	return 0.6
}

// shelfScroll returns the scroll state of the shelf id.
func (a *App) shelfScroll(id string) *ui.ScrollState {
	s, ok := a.scrolls[id]
	if !ok {
		s = &ui.ScrollState{}
		a.scrolls[id] = s
	}
	return s
}

// placeholderShelf builds a shelf's loading state.
func placeholderShelf(c *ui.Context, n int) {
	colors := style.Colors(c)
	ui.Column(c).Gap(10).Children(func() {
		ui.Box(c).Margin(0, style.Layout(c).Margin).Size(180, 22).Radius(design.RadiusSm).Background(style.Color(colors.Fill))
		ui.Row(c).Padding(0, style.Layout(c).Margin).Gap(style.Layout(c).Gutter * 1.5).ClipX().Children(func() {
			for range n {
				ui.Box(c).Size(style.Layout(c).Poster, style.Layout(c).Poster*1.5).Shrink(0).Radius(design.RadiusMd).Background(style.Color(colors.Fill))
			}
		})
	})
}

// header builds the top of a page: room for the window controls, which
// drags the window, and the title.
func header(c *ui.Context, title string) {
	colors := style.Colors(c)
	bar := c.TitleBar()
	ui.Row(c).MinHeight(max(bar.Height, 28)+24).Padding(max(bar.Height, 12), style.Layout(c).Margin, 12).AlignItems(ui.End).DragWindow().Children(func() {
		style.Text(ui.Text(c, title), style.Type(c).Title1).TextColor(style.Color(colors.TextPrimary)).SingleLine()
	})
}

// Where a change is made (libs/design/components.md, Editing surfaces): an
// entry of a list never unfolds into its form; adding or editing opens a
// dialog, of a short task, or a sheet, of a longer one, over the list.

// formDialog builds a dialog of a short task while *open: centered over
// the dimmed page, narrow, titled with what it changes, its body, and its
// foot of Cancel and its action, a destructive action at the foot's
// leading side. Clicking outside it or Escape closes it, asking first
// while guard's form has unsaved changes.
func formDialog(c *ui.Context, open *bool, guard *closeGuard, title string, body, foot func()) {
	colors := style.Colors(c)
	guardClose(c, open, guard, func(open *bool) {
		ui.Modal(c, open, func() {
			ui.Column(c).Width(480).MaxHeight(640).Gap(16).Children(func() {
				style.Text(ui.Text(c, title), style.Type(c).Title3).TextColor(style.Color(colors.TextPrimary))
				ui.Scroll(c).Shrink(1).Children(func() {
					ui.Column(c).Gap(8).Children(body)
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Wrap().Children(foot)
			})
		})
	})
}

// formSheet builds a sheet of a longer task while *open: a panel over the
// page's trailing side, the window's full height and 560 wide, the page
// beside it dimmed, with a header of its title and a close button and a
// foot that stay while its content scrolls between them. Clicking beside
// it, its close button or Escape closes it, asking first while guard's
// form has unsaved changes.
func formSheet(c *ui.Context, open *bool, guard *closeGuard, title string, body, foot func()) {
	guardClose(c, open, guard, func(open *bool) { sheetPanel(c, open, title, body, foot) })
}

// sheetPanel builds formSheet's sheet, which closes by setting *open.
func sheetPanel(c *ui.Context, open *bool, title string, body, foot func()) {
	colors := style.Colors(c)
	ui.DialogBase(c, open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.25)).Row().Justify(ui.End).AlignItems(ui.Stretch)
		panel.Column().Width(560).Background(style.Color(colors.Background)).Shadow(0, 0, 30, 0, ui.RGBA(0, 0, 0, 0.25))
		ui.Row(c).MinHeight(56).Padding(12, 16, 12, 24).Gap(12).AlignItems(ui.Center).Children(func() {
			style.Text(ui.Text(c, title), style.Type(c).Title3).TextColor(style.Color(colors.TextPrimary)).Grow(1).MinWidth(0)
			if iconButton(c, "close", style.T(c, "action.close")).Clicked() {
				*open = false
			}
		})
		ui.Box(c).Height(1).Background(style.Color(colors.Border))
		ui.Scroll(c).Grow(1).Shrink(1).Children(func() {
			ui.Column(c).Padding(16, 24).Gap(12).Children(body)
		})
		if foot != nil {
			ui.Box(c).Height(1).Background(style.Color(colors.Border))
			ui.Row(c).Padding(12, 24).Gap(8).AlignItems(ui.Center).Justify(ui.End).Wrap().Children(foot)
		}
	})
}

// entryForm is the form of an entry of a list, in a dialog or a sheet:
// whether its fields are valid, its draft as edited, a comparable value
// whose change from the draft the form opened with tells that it is
// changed, what saves it, and what deletes the entry when it may be
// deleted.
type entryForm struct {
	valid        bool
	draft        any
	save, remove func()
}

// entrySurface builds the form of an entry of a list while *open, in a
// dialog, or with sheet in a sheet: the fields fields adds in a group, the
// error of saving it, and a foot of Delete at its leading side, Cancel and
// Save. Delete sets *removing, which the caller confirms. Closing it other
// than by Cancel asks first, with guard, while its fields are changed.
func entrySurface(c *ui.Context, sheet bool, open *bool, guard *closeGuard, title string, busy bool, err error, removing *bool, fields func(g *settingsGroup) entryForm) {
	var f entryForm
	body := func() {
		group(c, "fields", "", "", func(g *settingsGroup) { f = fields(g) })
		guard.compare(f.draft)
		if err != nil && !*removing {
			footnote(c, errorMessage(c, err), true)
		}
	}
	foot := func() {
		if f.remove != nil {
			if dangerButton(c, style.T(c, "rules.remove"), busy) {
				*removing = true
			}
			ui.Box(c).Grow(1)
		}
		if secondaryButton(c, "", style.T(c, "action.cancel")).Clicked() {
			*open = false
		}
		label := style.T(c, "action.save")
		if busy {
			label = "…"
		}
		if ui.PrimaryButton(c, label).Disabled(!f.valid || busy).Clicked() {
			f.save()
		}
	}
	if sheet {
		formSheet(c, open, guard, title, body, foot)
	} else {
		formDialog(c, open, guard, title, body, foot)
	}
	if *open && f.remove != nil && ui.AlertDialog(c, removing, style.T(c, "rules.removeTitle"), "", style.T(c, "action.cancel"), style.T(c, "rules.remove")) == 1 {
		f.remove()
	}
}

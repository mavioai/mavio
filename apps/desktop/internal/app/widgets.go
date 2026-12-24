package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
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
func errorMessage(err error) string {
	if e := coreError(err); e != nil {
		switch e.Code {
		case capiv1.Error_CODE_UNAUTHENTICATED:
			return style.T("auth.wrongPassword")
		case capiv1.Error_CODE_UNREACHABLE:
			return style.T("auth.unreachable")
		}
		if e.Reason != "" {
			return e.Reason
		}
	}
	return style.T("state.error")
}

// segmented builds a segmented control as MyGo's ui.Segmented looks,
// its segments showing the pointing hand under the pointer, as the web
// UI's do.
func segmented(selected *int, labels ...string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	sig := bindInt(selected)
	parts := ui.SegmentedBase(sig)
	g := parts.Group.Style(
		mygostyle.Align(mygostyle.Stretch),
		mygostyle.Padding(t.Space(0.5)),
		mygostyle.Gap(t.Space(0.5)),
		mygostyle.Radius(t.Radius),
		mygostyle.Background(mygostyle.Palette.Surface),
		mygostyle.BorderWidth(1),
		mygostyle.BorderColor(mygostyle.Palette.Border),
	)
	g.Children(func() {
		for i, label := range labels {
			attrs := []mygostyle.Attr{
				mygostyle.Padding(t.Space(1), t.Space(3)),
				mygostyle.Radius(max(t.Radius-t.Space(0.5), 0)),
				mygostyle.TextColor(mygostyle.Palette.Text),
				mygostyle.Cursor(mygostyle.CursorPointer),
			}
			if i == *selected {
				chosen := mygostyle.Palette.Background
				if t.Dark {
					chosen = mygostyle.Palette.SurfacePressed
				}
				attrs = append(attrs,
					mygostyle.Background(chosen),
					mygostyle.Shadow(mygostyle.BoxShadow{Y: 1, Blur: 2, Color: mygostyle.RGBA(0, 0, 0, 0.12)}),
				)
			} else {
				attrs = append(attrs,
					mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)),
					mygostyle.Pressed(mygostyle.Background(mygostyle.Palette.SurfacePressed)),
				)
			}
			seg := parts.Segment().Style(attrs...)
			seg.Children(func() { ui.Text(label).Style(mygostyle.SingleLine(true)) })
		}
	})
	return g
}

// secondaryButton builds a button on the fill color.
func secondaryButton(icon, label string) ui.Element {
	return tintedButton(icon, label, style.Color(style.Colors().TextPrimary))
}

// destructiveButton builds a button on the fill color whose label is of
// the danger color.
func destructiveButton(label string) ui.Element {
	return tintedButton("", label, style.Color(style.Colors().Danger))
}

// tintedButton builds a button on the fill color with content of fg.
func tintedButton(icon, label string, fg mygostyle.Color) ui.Element {
	colors := style.Colors()
	b := ui.ButtonBase().Style(
		mygostyle.Height(36),
		mygostyle.Padding(0, 16),
		mygostyle.Gap(8),
		mygostyle.Radius(18),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
		mygostyle.Background(style.Color(colors.Fill)),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))),
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
	).Label(label)
	b.Children(func() {
		if icon != "" {
			ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(fg))
		}
		style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.TextColor(fg), mygostyle.SingleLine(true))
	})
	return b
}

// statusView builds the empty, error or offline state of a screen: an
// icon, a title, a message and a retry action, which retry runs when not
// nil.
func statusView(icon, title, message string, retry func()) {
	colors := style.Colors()
	dirty := currentDirty()
	ui.Column().Style(mygostyle.Grow(1), mygostyle.Padding(48), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		if icon != "" {
			ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(48), mygostyle.Height(48), mygostyle.TextColor(style.Color(colors.TextTertiary)))
		}
		style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.TextAlign(mygostyle.Center))
		if message != "" {
			style.Text(ui.Text(message), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.TextAlign(mygostyle.Center), mygostyle.MaxWidth(420))
		}
		if retry != nil {
			secondaryButton("retry", style.T("action.retry")).Style(mygostyle.Margin(8, 0, 0)).OnClick(func() {
				retry()
				dirty()
			})
		}
	})
}

// loading builds a page's content on its way, loading since since: the
// activity indicator, centered in the room the page is given.
func loading(since time.Time) {
	ui.Column().Style(mygostyle.Grow(1), mygostyle.Padding(48), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		activityIndicator(28, since)
	})
}

// activityIndicator builds the activity indicator size wide, for what
// started loading at since: eight spokes in the tertiary text's color,
// fading around the circle and turning a spoke a step, once in 0.9 s. It
// fades in from 0.4 s after since, so that what comes quickly shows
// nothing first.
func activityIndicator(size float32, since time.Time) {
	color := style.Color(style.Colors().TextTertiary)
	ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true)).Role(ui.RoleProgress).Label(style.T("state.loading")).Draw(func(p *ui.Painter, r ui.Rect) {
		const spokes, turn, delay, fade = 8, 900 * time.Millisecond, 400 * time.Millisecond, 300 * time.Millisecond
		now := p.Now()
		shown := now.Sub(since) - delay
		if shown < 0 {
			p.RepaintAfter(-shown)
			return
		}
		alpha := float32(1)
		if shown < fade {
			alpha = float32(shown) / float32(fade)
			p.AnimationFrame()
		}
		step := int(now.UnixMilli()%turn.Milliseconds()) * spokes / int(turn.Milliseconds())
		p.RepaintAfter(turn / spokes)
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
func taskStatus[T any](t *task[T], retry func(), placeholder func()) bool {
	switch {
	case !t.loaded:
		if placeholder != nil {
			placeholder()
		} else {
			loading(t.started)
		}
		return true
	case t.err != nil:
		if e := coreError(t.err); e != nil && e.Code == capiv1.Error_CODE_UNREACHABLE {
			statusView("offline", style.T("state.offline"), "", retry)
		} else {
			statusView("error", style.T("state.error"), errorMessage(t.err), retry)
		}
		return true
	}
	return false
}

// artwork builds a card's artwork width × height: the image, else the
// placeholder of missing artwork with icon, or with the icon of card's
// kind when icon is empty, and the card's overlays.
func (a *App) artwork(art *capiv1.Artwork, icon string, card *capiv1.Card, width, height float32, hovered bool) {
	colors := style.Colors()
	// The fill, which shows on the light theme's white as on the dark.
	// TODO(mygo 1.0): .Background(style.Color(colors.Fill)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	box := ui.Box().Style(mygostyle.Width(width), mygostyle.Height(height), mygostyle.NoShrink(true), mygostyle.Radius(design.RadiusMd), mygostyle.Background(style.Color(colors.Fill)))
	artRing(box, hovered)
	box.Children(func() {
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Radius(design.RadiusMd), mygostyle.Overflow(mygostyle.Clip)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if bitmap := a.opts.Images.Get(art.GetUrl(), width, scale); bitmap != nil {
				ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
			} else if art.GetUrl() == "" || a.imageFailed(art.GetUrl(), width) {
				if icon == "" {
					icon = cardIcon(card.GetKind())
				}
				noArtwork(icon, width)
			}
			if card == nil {
				return
			}
			white := mygostyle.RGB(255, 255, 255)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if card.HasProgress() && card.GetProgress() > 0 {
				// TODO(mygo 1.0): .Background(style.Color(colors.Scrim)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Height(3), mygostyle.Background(style.Color(colors.Scrim))).Children(func() {
					// TODO(mygo 1.0): .WidthPercent(min(card.GetProgress(), 1) * 100) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Background(style.Color(colors.Progress)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(mygostyle.Height(3), mygostyle.Width(mygostyle.Percent(min(card.GetProgress(), 1)*100)), mygostyle.Background(style.Color(colors.Progress)))
				})
				if left := time.Duration(float64(card.GetRuntimeMs())*(1-float64(card.GetProgress()))) * time.Millisecond; left > time.Minute && width >= style.Layout().Thumbnail/2 && height < width {
					// TODO(mygo 1.0): .Background(style.Color(colors.Scrim)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					style.Text(ui.Text(style.T("item.minutesLeft", "count", int(left.Minutes()))), style.Type().Caption).
						Style(mygostyle.TextColor(white), mygostyle.Position(mygostyle.Absolute), mygostyle.Left(8), mygostyle.Bottom(10), mygostyle.Padding(2, 6), mygostyle.Radius(design.RadiusSm), mygostyle.Background(style.Color(colors.Scrim)))
				}
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if card.GetPlayed() {
				// TODO(mygo 1.0): .Background(style.Color(colors.Scrim)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(6), mygostyle.Right(6), mygostyle.Width(22), mygostyle.Height(22), mygostyle.Radius(11), mygostyle.Background(style.Color(colors.Scrim)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
					ui.Icon(style.Icon("played", true)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(white))
				})
			}
		})
	})
}

// artRing rings a card's artwork el when hovered, or focused on the
// television: a thin ring of the accent a little apart from it, over a
// shadow on the television (libs/design/components.md, States).
func artRing(el ui.Element, hovered bool) {
	if !hovered {
		return
	}
	el.Style(artRingAttr())
}

func artRingAttr() mygostyle.Attr {
	colors := style.Colors()
	ring, gap := float32(3), float32(1)
	var shadows []mygostyle.BoxShadow
	if style.TV() {
		ring, gap = 3.5, 1.5
		shadows = append(shadows, mygostyle.BoxShadow{Y: 12, Blur: 32, Color: style.Color(colors.TvFocusShadow)})
	}
	shadows = append(shadows,
		mygostyle.BoxShadow{Spread: ring, Color: style.Color(colors.Accent)},
		mygostyle.BoxShadow{Spread: gap, Color: style.Color(colors.Background)},
	)
	return mygostyle.Shadow(shadows[0], shadows[1:]...)
}

// noArtwork builds the placeholder of missing artwork, width wide: a quiet
// wash of gray from its top left, gone by 70% of the way, and icon.
func noArtwork(icon string, width float32) {
	colors := style.Colors()
	fill := style.Color(colors.Fill)
	size := min(width*0.26, 56)
	// TODO(mygo 1.0): .LinearGradient(ui.LinearGradient{From: fill, To: fill.Alpha(0), Angle: 160, End: 0.7}) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, ui.GradientFill(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), ui.GradientFill(ui.LinearGradient{From: fill, To: fill.Alpha(0), Angle: 160, End: 0.7}), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(style.Color(colors.TextTertiary)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.Opacity(0.6))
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
func (a *App) posterCard(card *capiv1.Card, width float32) {
	colors := style.Colors()
	b := ui.ButtonBase().Key(key(card.GetServerId(), card.GetItemId())).Style(
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.Direction(mygostyle.Vertical),
		mygostyle.Width(width),
		mygostyle.Gap(6),
		mygostyle.Align(mygostyle.Start),
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
	).Label(card.GetTitle())
	focused := a.cardFocus(b)
	art := card.GetPoster()
	if art.GetUrl() == "" && card.GetKind() == capiv1.CardKind_CARD_KIND_EPISODE {
		art = card.GetThumb()
	}
	b.Children(func() {
		a.artwork(art, "", card, width, width*1.5, focused)
		style.Text(ui.Text(card.GetTitle()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Width(width))
		if sub := cardSubtitle(card); sub != "" {
			style.Text(ui.Text(sub), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true), mygostyle.Width(width))
		}
	})
	b.OnClick(func() {
		a.open(card)
	})
}

// thumbCard builds a 16:9 card of width.
func (a *App) thumbCard(card *capiv1.Card, width float32) {
	colors := style.Colors()
	b := ui.ButtonBase().Key(key(card.GetServerId(), card.GetItemId())).Style(
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.Direction(mygostyle.Vertical),
		mygostyle.Width(width),
		mygostyle.Gap(6),
		mygostyle.Align(mygostyle.Start),
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
	).Label(card.GetTitle())
	focused := a.cardFocus(b)
	b.Children(func() {
		a.artwork(card.GetThumb(), "", card, width, width*9/16, focused)
		style.Text(ui.Text(card.GetTitle()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Width(width))
		if sub := card.GetSubtitle(); sub != "" {
			style.Text(ui.Text(sub), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true), mygostyle.Width(width))
		}
	})
	b.OnClick(func() {
		a.open(card)
	})
}

// cardFocus makes a card one focus moves to in the TV mode, which grows
// by the layout's focus scale with focus while the other cards of its row
// fade to 75 % (docs/tv.md §4), and reports whether it has focus.
func (a *App) cardFocus(b ui.Element) bool {
	if !style.TV() {
		return false
	}
	focused := a.tvFocus(b, false)
	scale := float32(1)
	if focused {
		scale = style.Layout().FocusScale
	}
	b.Style(
		mygostyle.Origin(0.5, 0.5),
		mygostyle.Scale(scale),
		ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: design.DurationFast, Ease: ui.EaseOut}}),
	)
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
func (a *App) shelf(id, title string, more func(), cards func()) {
	a.labeledShelf(id, title, more, "", cards)
}

// labeledShelf builds a shelf whose "more" action also shows as a link
// of label at its end, when label is not empty.
func (a *App) labeledShelf(id, title string, more func(), label string, cards func()) {
	c := ui.Current()
	colors := style.Colors()
	scroll := a.shelfScroll(id)
	ui.Column().Key(id).Style(mygostyle.Gap(6)).Children(func() {
		headHovered := ui.NewSignal(false)
		head := ui.Row().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).OnHover(headHovered.Set)
		head.Children(func() {
			t := style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
			if more != nil {
				t.Style(mygostyle.Cursor(mygostyle.CursorPointer))
				t.OnClick(func() {
					more()
					a.dirty()
				})
			}
			ui.Spacer()
			// On the television, See All is the row's last card instead.
			if label != "" && !style.TV() {
				linkButton(label).OnClick(func() {
					more()
					a.dirty()
				})
			}
			// A remote has no arrows to scroll a row with.
			if scroll.MaxX() <= 0 || style.TV() {
				return
			}
			w, _ := windowSize(c)
			step := max(w*0.8, 200)
			back := iconButton("back", style.T("action.scrollBack")).Disabled(func() bool { return scroll.X() <= 0 }).Style(mygostyle.Opacity(func() float32 {
				return arrowOpacity(headHovered.Get(), scroll.X() <= 0)
			}))
			back.OnClick(func() {
				scroll.ScrollTo(max(scroll.X()-step, 0), 0, ui.Smooth)
			})
			fwd := iconButton("forward", style.T("action.scrollForward")).Disabled(func() bool { return scroll.X() >= scroll.MaxX() }).Style(mygostyle.Opacity(func() float32 {
				return arrowOpacity(headHovered.Get(), scroll.X() >= scroll.MaxX())
			}))
			fwd.OnClick(func() {
				scroll.ScrollTo(min(scroll.X()+step, scroll.MaxX()), 0, ui.Smooth)
			})
		})
		a.cardRow(scroll, func() {
			cards()
			if label != "" && more != nil && style.TV() {
				a.seeAllCard(label, more, true)
			}
		})
	})
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// cardRow builds cards in a row that scroll scrolls sideways, without
// bars; on the television focus moving along it scrolls it.
func (a *App) cardRow(scroll *ui.ScrollState, cards func()) {
	// The padding leaves room for a hovered card's ring, which the scroll
	// would clip; the column's gap is the less for it.
	row := ui.ScrollView().Style(mygostyle.Direction(mygostyle.Horizontal), mygostyle.Overflow(mygostyle.ScrollX)).TrackScroll(scroll).Scrollbars(false)
	gap, pad := style.Layout().Gutter*1.5, float32(4)
	if style.TV() {
		// Room above and below for a focused card to grow.
		gap, pad = style.Layout().Gutter, 20
	}
	row.Children(func() {
		a.inScrollRow(row.Bounds(), scroll, func() {
			// TODO(mygo 1.0): .Padding(style.Layout().Margin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(mygostyle.Padding(pad, style.Layout().Margin), mygostyle.Gap(gap), mygostyle.Align(mygostyle.Start)).Children(cards)
		})
	})
}

// seeAllCard builds the card ending a row on the television, which opens
// all of what the row shows (docs/tv.md §6.2, §6.3): round as a person's
// when round, else a poster's, focused as a card is.
func (a *App) seeAllCard(label string, more func(), round bool) {
	colors := style.Colors()
	width, art := style.Layout().Poster, style.Layout().Poster*1.5
	if round {
		width, art = 160, 144
	}
	b := ui.ButtonBase().Key("see-all").Style(mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(width), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Label(label)
	focused := a.cardFocus(b)
	// The fill, which shows on the light theme's white, where white also
	// belongs to focus alone on the television (docs/tv.md §4).
	bg := colors.Fill
	b.Children(func() {
		w, h, rad := width, art, float32(design.RadiusMd)
		if round {
			w, h, rad = art, art, art/2
		}
		box := ui.Column().Style(
			mygostyle.Width(w),
			mygostyle.Height(h),
			mygostyle.Radius(rad),
			mygostyle.Gap(12),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Justify(mygostyle.Center),
			mygostyle.Background(style.Color(bg)),
			mygostyle.Hover(artRingAttr()),
		)
		artRing(box, focused)
		box.Children(func() {
			ui.Icon(style.Icon("forward", false)).Style(mygostyle.Width(40), mygostyle.Height(40), mygostyle.TextColor(style.Color(colors.TextPrimary)))
			if !round {
				style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.TextAlign(mygostyle.Center))
			}
		})
		if round {
			style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.TextAlign(mygostyle.Center), mygostyle.MaxLines(2))
		}
	})
	b.OnClick(func() {
		more()
		a.dirty()
	})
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

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// shelfScroll returns the scroll state of the shelf id.
func (a *App) shelfScroll(id string) *ui.ScrollState {
	s, ok := a.scrolls[id]
	if !ok {
		s = ui.NewScrollState()
		a.scrolls[id] = s
	}
	return s
}

// placeholderShelf builds a shelf's loading state.
func placeholderShelf(n int) {
	colors := style.Colors()
	ui.Column().Style(mygostyle.Gap(10)).Children(func() {
		// TODO(mygo 1.0): .Margin(style.Layout().Margin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(style.Color(colors.Fill)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Margin(0, style.Layout().Margin), mygostyle.Width(180), mygostyle.Height(22), mygostyle.Radius(design.RadiusSm), mygostyle.Background(style.Color(colors.Fill)))
		// TODO(mygo 1.0): .Padding(style.Layout().Margin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(style.Layout().Gutter * 1.5) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(mygostyle.Padding(0, style.Layout().Margin), mygostyle.Gap(style.Layout().Gutter*1.5), mygostyle.Overflow(mygostyle.ClipX)).Children(func() {
			for range n {
				// TODO(mygo 1.0): .Size(style.Layout().Poster) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(style.Color(colors.Fill)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(mygostyle.Width(style.Layout().Poster), mygostyle.Height(style.Layout().Poster*1.5), mygostyle.NoShrink(true), mygostyle.Radius(design.RadiusMd), mygostyle.Background(style.Color(colors.Fill)))
			}
		})
	})
}

// header builds the top of a page: room for the window controls, which
// drags the window, and the title.
func header(title string) {
	c := ui.Current()
	colors := style.Colors()
	bar := c.TitleBar().Get()
	ui.Row().Style(
		mygostyle.MinHeight(max(bar.Height, 28)+24),
		mygostyle.Align(mygostyle.End),
		mygostyle.Padding(max(bar.Height, 12), style.Layout().Margin, 12),
	).DragWindow().Children(func() {
		style.Text(ui.Text(title), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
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
func formDialog(open *bool, guard *closeGuard, title string, body, foot func()) {
	colors := style.Colors()
	guardClose(open, guard, func(open *bool) {
		ui.Dialog(bindBool(open), func(_ ui.Element) {
			ui.Column().Style(mygostyle.Width(480), mygostyle.MaxHeight(640), mygostyle.Gap(16)).Children(func() {
				style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
				ui.ScrollView().Style(mygostyle.Shrink(1)).Children(func() {
					ui.Column().Style(mygostyle.Gap(8)).Children(body)
				})
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.End), mygostyle.Wrap(true)).Children(foot)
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
func formSheet(open *bool, guard *closeGuard, title string, body, foot func()) {
	guardClose(open, guard, func(open *bool) { sheetPanel(open, title, body, foot) })
}

// sheetPanel builds formSheet's sheet, which closes by setting *open.
func sheetPanel(open *bool, title string, body, foot func()) {
	colors := style.Colors()
	dirty := currentDirty()
	ui.DialogBase(bindBool(open), func(back, panel ui.Element) {
		back.Style(
			mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.25)),
			mygostyle.Direction(mygostyle.Horizontal),
			mygostyle.Justify(mygostyle.End),
			mygostyle.Align(mygostyle.Stretch),
		)
		panel.Style(
			mygostyle.Direction(mygostyle.Vertical),
			mygostyle.Width(560),
			mygostyle.Background(style.Color(colors.Background)),
			mygostyle.Shadow(mygostyle.BoxShadow{Blur: 30, Color: mygostyle.RGBA(0, 0, 0, 0.25)}),
		)
		ui.Row().Style(mygostyle.MinHeight(56), mygostyle.Padding(12, 16, 12, 24), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Grow(1), mygostyle.MinWidth(0))
			iconButton("close", style.T("action.close")).OnClick(func() {
				*open = false
				dirty()
			})
		})
		ui.Box().Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
		ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Shrink(1)).Children(func() {
			ui.Column().Style(mygostyle.Padding(16, 24), mygostyle.Gap(12)).Children(body)
		})
		if foot != nil {
			ui.Box().Style(mygostyle.Height(1), mygostyle.Background(style.Color(colors.Border)))
			ui.Row().Style(mygostyle.Padding(12, 24), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.End), mygostyle.Wrap(true)).Children(foot)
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
func entrySurface(sheet bool, open *bool, guard *closeGuard, title string, busy bool, err error, removing *bool, fields func(g *settingsGroup) entryForm) {
	dirty := currentDirty()
	var f entryForm
	body := func() {
		group("fields", "", "", func(g *settingsGroup) { f = fields(g) })
		guard.compare(f.draft)
		if err != nil && !*removing {
			footnote(errorMessage(err), true)
		}
	}
	foot := func() {
		if f.remove != nil {
			dangerButton(style.T("rules.remove"), busy, func() {
				*removing = true
				dirty()
			})
			ui.Box().Style(mygostyle.Grow(1))
		}
		secondaryButton("", style.T("action.cancel")).OnClick(func() {
			*open = false
			dirty()
		})
		label := style.T("action.save")
		if busy {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!f.valid || busy).OnClick(func() {
			f.save()
			dirty()
		})
	}
	if sheet {
		formSheet(open, guard, title, body, foot)
	} else {
		formDialog(open, guard, title, body, foot)
	}
	if *open && f.remove != nil {
		ui.AlertDialog(bindBool(removing), style.T("rules.removeTitle"), "",
			ui.AlertButton{Label: style.T("action.cancel")},
			ui.AlertButton{Label: style.T("rules.remove"), OnClick: func() {
				f.remove()
				dirty()
			}},
		)
	}
}

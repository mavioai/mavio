package app

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// The TV mode's player, as the web UI's (docs/tv.md §7): playing, nothing
// shows; any key brings up the controller along the bottom with the
// title and the source's badges, the time and when the item ends, the
// timeline, and a row of tabs. Down moves focus into the tabs, each
// opening its glass panel of tiles above them as it takes focus, and up
// enters the panel. Left and right seek through the trickplay thumbnails,
// by longer steps as they repeat, landing a second after the last press
// or at once with select; back returns to where the seek began. At an
// episode's end a card offers the next one, and changes are told in a
// line at the bottom left.

// playerTab is a tab of the TV mode's player, in the order they show.
type playerTab int

const (
	tabNone playerTab = iota
	tabInfo
	tabEpisodes
	tabChapters
	tabSubtitles
	tabAudio
	tabQuality
	tabSpeed
	tabMore
)

// The TV mode's seeking: a seek lands seekDelay after its last press;
// presses closer than streakGap make one seek, whose step grows with them
// (tvStep).
const seekDelay, streakGap = time.Second, 700 * time.Millisecond

// tvStep is the seek's step by how many presses it has had: 10 seconds,
// 30 after three and 60 after eight.
func tvStep(presses int) time.Duration {
	switch {
	case presses <= 3:
		return 10 * time.Second
	case presses <= 8:
		return 30 * time.Second
	}
	return 60 * time.Second
}

// upNextBefore is how long before the end the card of the next episode
// shows, the credits being unknown.
const upNextBefore = 25 * time.Second

// tvNoticeTime is how long a change's line shows in the TV mode.
const tvNoticeTime = 2500 * time.Millisecond

// The widths of the thumbnail a seek goes to and of those beside it, of a
// card of a panel, and the room kept beside a tile focus moves to.
const frameWide, frameNarrow, tvCardWidth, revealRoom = 384, 240, 300, 48

// tvScrub is a seek through the thumbnails: where it goes, where it began,
// its step and when it lands.
type tvScrub struct {
	target, origin, step time.Duration
	landAt               time.Time
}

// tvTileRef is a tile of a panel as the frame before laid it out: where it
// is, its row and group, -1 for none, and whether it is the one chosen.
type tvTileRef struct {
	el         ui.Element
	row, group int
	current    bool
}

// tvRowRef is a row of a panel's tiles: its viewport and its scroll.
type tvRowRef struct {
	el     ui.Element
	scroll *ui.ScrollState
}

// tvPlayerState is what the TV mode's player keeps.
type tvPlayerState struct {
	// tab is the tab with focus, whose panel shows, tabNone for none;
	// inPanel tells that focus is in the panel, on the tile at panelAt,
	// -1 until the panel chooses its current one.
	tab     playerTab
	inPanel bool
	panelAt int
	// tiles, rows and groups are those of the panel, as the frame before
	// built them; row and group are those being built, -1 for none.
	tiles      []tvTileRef
	rows       []tvRowRef
	groups     []ui.Element
	row, group int
	// tilesOf is the tab whose panel built the tiles.
	tilesOf playerTab
	// view is the panel's viewport, scroll its scroll, and rowScrolls the
	// scrolls of its rows, by their IDs.
	viewEl     ui.Element
	scroll     *ui.ScrollState
	rowScrolls map[string]*ui.ScrollState
	// scrub is the seek on its way, presses how many presses it has had,
	// and lastPress when the last came.
	scrub     *tvScrub
	presses   int
	lastPress time.Time
	// upNextDismissed tells that back dismissed the card of the next
	// episode, which the episode then ends without.
	upNextDismissed bool
	// item is the item played, with its media sources; episodes are its
	// series' episodes, in order, and season the season their panel
	// shows, 0 until it is the item's.
	item     task[*libraryv1.GetItemResponse]
	episodes task[[]*libraryv1.Item]
	season   int32
	seasonOK bool
}

// tvPlayerKeys handles the player's keys in the TV mode, as a remote's
// (docs/tv.md §7).
func (a *App) tvPlayerKeys(p *player) {
	handle := func(k ui.Key) {
		c := ui.Current()
		t := &p.tv
		now := c.Now()
		shown := p.controlsShown(now)
		p.input, p.hidden = now, false
		switch {
		// A seek takes the arrows, select lands it, back returns.
		case t.scrub != nil:
			switch k {
			case ui.KeyLeft:
				a.nudge(p, -1)
			case ui.KeyRight:
				a.nudge(p, 1)
			case ui.KeyEscape, ui.KeyBackspace:
				t.scrub, t.presses = nil, 0
			case ui.KeyEnter, ui.KeySpace, ui.KeyUp, ui.KeyDown:
				a.landSeek(p)
			}
		// In the panel, above the tabs, the arrows move among its tiles, down
		// out of it to its tab; select presses the tile with focus.
		case t.tab != tabNone && t.inPanel:
			switch k {
			case ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight:
				t.move(k)
			case ui.KeyEscape, ui.KeyBackspace:
				t.inPanel = false
			}
		// In the tabs, left and right move among them, opening each one's
		// panel, up or select enter it, down and back leave for the bar; the
		// tab with focus takes select itself (playerTabRow).
		case t.tab != tabNone:
			tabs := a.playerTabs(p)
			at := slices.Index(tabs, t.tab)
			switch k {
			case ui.KeyLeft:
				if at > 0 {
					t.focusTab(tabs[at-1])
				}
			case ui.KeyRight:
				if at >= 0 && at+1 < len(tabs) {
					t.focusTab(tabs[at+1])
				}
			case ui.KeyUp:
				t.enterPanel()
			case ui.KeyDown, ui.KeyEscape, ui.KeyBackspace:
				t.tab, t.inPanel = tabNone, false
			}
		// The card of the next episode: select starts it, back dismisses it.
		case a.upNextShown(p, now, shown) && (k == ui.KeyEnter || k == ui.KeySpace):
			a.playNext(p)
		case a.upNextShown(p, now, shown) && (k == ui.KeyEscape || k == ui.KeyBackspace):
			// Dismissing the card leaves the controller hidden.
			t.upNextDismissed, p.hidden = true, true
		case k == ui.KeyEscape || k == ui.KeyBackspace:
			if shown {
				p.hidden = true
			} else {
				a.closePlayer(p, true)
			}
		case k == ui.KeyLeft:
			a.nudge(p, -1)
		case k == ui.KeyRight:
			a.nudge(p, 1)
		case k == ui.KeyEnter || k == ui.KeySpace:
			// Paused, the controller stays; playing on, it goes.
			p.hidden = p.state.Paused
			a.togglePause(p)
		case k == ui.KeyDown:
			if tabs := a.playerTabs(p); shown && len(tabs) > 0 {
				t.focusTab(tabs[0])
			}
		case k == ui.KeyUp:
			p.hidden = shown && !p.state.Paused
		}
		a.dirty()
	}
	for _, k := range []ui.Key{ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyEnter, ui.KeySpace, ui.KeyEscape, ui.KeyBackspace} {
		key := k
		ui.Shortcut(0, key, func() { handle(key) })
	}
}

// focusTab moves focus to tab, opening its panel.
func (t *tvPlayerState) focusTab(tab playerTab) {
	if tab != t.tab {
		t.scroll = ui.NewScrollState()
	}
	t.tab, t.inPanel = tab, false
}

// enterPanel moves focus into the panel, on its current tile, else its
// first, and reports whether it has any.
func (t *tvPlayerState) enterPanel() bool {
	if t.tilesOf != t.tab {
		// The panel built no tiles yet: it chooses as it does.
		t.inPanel, t.panelAt = true, -1
		return true
	}
	if len(t.tiles) == 0 {
		return false
	}
	t.inPanel, t.panelAt = true, t.currentTile()
	t.reveal(t.panelAt, false)
	return true
}

// currentTile returns the panel's current tile, else its first.
func (t *tvPlayerState) currentTile() int {
	return max(slices.IndexFunc(t.tiles, func(r tvTileRef) bool { return r.current }), 0)
}

// move moves focus in the panel the way dir points, to the nearest tile
// there; down from its last row returns to its tab.
func (t *tvPlayerState) move(dir ui.Key) {
	if t.panelAt < 0 || t.panelAt >= len(t.tiles) {
		return
	}
	from := t.tiles[t.panelAt].el.Bounds()
	cx, cy := from.X+from.W/2, from.Y+from.H/2
	best, score := -1, float32(math.MaxFloat32)
	for i, it := range t.tiles {
		if i == t.panelAt {
			continue
		}
		r := it.el.Bounds()
		var along, across float32
		switch dir {
		case ui.KeyRight:
			along, across = r.X-(from.X+from.W), abs(r.Y+r.H/2-cy)
		case ui.KeyLeft:
			along, across = from.X-(r.X+r.W), abs(r.Y+r.H/2-cy)
		case ui.KeyDown:
			along, across = r.Y-(from.Y+from.H), abs(r.X+r.W/2-cx)
		case ui.KeyUp:
			along, across = from.Y-(r.Y+r.H), abs(r.X+r.W/2-cx)
		}
		if along < -1 {
			continue
		}
		if s := along + across*2; s < score {
			best, score = i, s
		}
	}
	switch {
	case best >= 0:
		t.panelAt = best
		t.reveal(best, true)
	case dir == ui.KeyDown:
		t.inPanel = false
	}
}

// reveal scrolls the panel and tile i's row so that it shows whole, with
// room beside it; the first and last of a row, and the first and last
// region of the panel, scroll to the edge, so that their padding shows
// too (docs/tv.md §4).
func (t *tvPlayerState) reveal(i int, smooth bool) {
	if i < 0 || i >= len(t.tiles) {
		return
	}
	to := func(s *ui.ScrollState, x, y float32) {
		if smooth {
			s.ScrollTo(x, y, ui.Smooth)
		} else {
			s.ScrollTo(x, y)
		}
	}
	it := t.tiles[i]
	r := it.el.Bounds()
	var region ui.Rect
	if it.row >= 0 && it.row < len(t.rows) {
		row := t.rows[it.row]
		v := row.el.Bounds()
		region = v
		first, last := true, true
		for j, o := range t.tiles {
			if o.row == it.row {
				first, last = first && j >= i, last && j <= i
			}
		}
		if s := row.scroll; s != nil {
			switch {
			case first:
				to(s, 0, s.Y())
			case last:
				to(s, s.MaxX(), s.Y())
			case r.X < v.X+revealRoom:
				to(s, max(s.X()-(v.X+revealRoom-r.X), 0), s.Y())
			case r.X+r.W > v.X+v.W-revealRoom:
				to(s, min(s.X()+(r.X+r.W-(v.X+v.W-revealRoom)), s.MaxX()), s.Y())
			}
		}
	}
	in := func(j int) bool {
		o := t.tiles[j]
		if it.group >= 0 {
			return o.group == it.group
		}
		return o.row == it.row
	}
	if it.group >= 0 && it.group < len(t.groups) {
		region = t.groups[it.group].Bounds()
	}
	if t.scroll == nil {
		t.scroll = ui.NewScrollState()
	}
	s, v, pad := t.scroll, t.viewEl.Bounds(), float32(28)
	switch {
	case in(0):
		to(s, s.X(), 0)
	case in(len(t.tiles) - 1):
		to(s, s.X(), s.MaxY())
	case region.Y < v.Y+pad:
		to(s, s.X(), max(s.Y()-(v.Y+pad-region.Y), 0))
	case region.Y+region.H > v.Y+v.H-pad:
		to(s, s.X(), min(s.Y()+(region.Y+region.H-(v.Y+v.H-pad)), s.MaxY()))
	}
}

// nudge seeks the way dir points by a step that grows as the presses
// come close together or the key is held, landing a second after the
// last press.
func (a *App) nudge(p *player, dir int) {
	c := ui.Current(
	// Until the video plays, a seek would go from its beginning.
	)
	t := &p.tv

	if p.video == nil || t.scrub == nil && !p.state.Loaded {
		return
	}
	now := c.Now()
	if c.ShortcutRepeated() || now.Sub(t.lastPress) < streakGap {
		t.presses++
	} else {
		t.presses = 1
	}
	t.lastPress = now
	step := tvStep(t.presses)
	from, origin := p.state.Position, p.state.Position
	if t.scrub != nil {
		from, origin = t.scrub.target, t.scrub.origin
	}
	target := max(from+time.Duration(dir)*step, 0)
	if total := p.total(); total > 0 {
		target = min(target, max(total-time.Second, 0))
	}
	t.scrub = &tvScrub{target: target, origin: origin, step: step, landAt: now.Add(seekDelay)}
}

// landSeek seeks where the seek through the thumbnails goes.
func (a *App) landSeek(p *player) {
	t := &p.tv
	if t.scrub != nil {
		a.seekTo(p, t.scrub.target, true)
	}
	t.scrub, t.presses = nil, 0
}

// total returns the length of what p plays: mpv's, else the item's.
func (p *player) total() time.Duration {
	if p.state.Duration > 0 {
		return p.state.Duration
	}
	return time.Duration(p.details.value.GetCard().GetRuntimeMs()) * time.Millisecond
}

// upNextShown reports whether the card of the next episode shows: from
// shortly before the end, while the controller does not, until it starts
// the next or is dismissed.
func (a *App) upNextShown(p *player, now time.Time, shown bool) bool {
	total := p.total()
	at := p.state.Position
	return len(p.next) > 0 && a.autoplayNext() && !p.tv.upNextDismissed && p.tv.scrub == nil && !shown && p.tv.tab == tabNone &&
		total > upNextBefore*4 && at >= total-upNextBefore && at < total
}

// playerTabs returns the tabs that apply, in their order.
func (a *App) playerTabs(p *player) []playerTab {
	tabs := []playerTab{tabInfo}
	if p.tv.item.value.GetItem().GetSeriesId() != "" {
		tabs = append(tabs, tabEpisodes)
	}
	if len(p.source().GetChapters()) > 1 {
		tabs = append(tabs, tabChapters)
	}
	if len(p.playback.GetSubtitles()) > 0 {
		tabs = append(tabs, tabSubtitles)
	}
	return append(tabs, tabAudio, tabQuality, tabSpeed, tabMore)
}

func tabLabel(tab playerTab) string {
	switch tab {
	case tabEpisodes:
		return style.T("player.episodes")
	case tabChapters:
		return style.T("player.chapters")
	case tabSubtitles:
		return style.T("player.subtitles")
	case tabAudio:
		return style.T("player.audio")
	case tabQuality:
		return style.T("player.quality")
	case tabSpeed:
		return style.T("player.speedShort")
	case tabMore:
		return style.T("player.more")
	}
	return style.T("player.info")
}

// tvController builds the TV mode's controller over the video, and
// returns how high above the bottom it reaches while it shows, the
// subtitles' place over it.
func (a *App) tvController(p *player, shown bool) float32 {
	c := ui.Current()
	t := &p.tv
	pal := a.playerPaletteOf(p)
	w, h := windowSize(c)
	now := c.Now()
	side, foot := w*0.05, h*0.035
	load(a, &t.item, key("tv-item", p.server, p.item), func(ctx context.Context) (*libraryv1.GetItemResponse, error) {
		return a.itemService(p.server).GetItem(ctx, libraryv1.GetItemRequest_builder{Id: &p.item}.Build())
	})
	tabs := a.playerTabs(p)
	// The tab gone, as the subtitles found to be none, closes.
	if t.tab != tabNone && !slices.Contains(tabs, t.tab) {
		t.tab, t.inPanel = tabNone, false
	}
	if s := t.scrub; s != nil {
		if now.Before(s.landAt) {
			afterDirty(c, s.landAt.Sub(now))
		} else {
			a.landSeek(p)
		}
	}
	shown = shown || t.scrub != nil
	total := p.total()
	if shown {
		ui.Box().Style(
			mygostyle.Position(mygostyle.Absolute),
			mygostyle.Top(0),
			mygostyle.Left(0),
			mygostyle.Right(0),
			mygostyle.Height(128),
			ui.GradientFill(ui.LinearGradient{Angle: 180, From: pal.scrimTop, To: mygostyle.RGBA(0, 0, 0, 0)}),
		).PassThrough(true)
		style.Text(ui.Text(now.Format("15:04")), style.Type().Title2).Style(mygostyle.FontSize(28), mygostyle.FontWeight(500), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkSecondary), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.Position(mygostyle.Absolute), mygostyle.Top(h*0.045), mygostyle.Right(side)).PassThrough(true)
	}
	if a.upNextShown(p, now, shown) {
		left := int(math.Ceil((total - p.state.Position).Seconds()))
		a.upNextCard(p, max(left, 0)).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(side), mygostyle.Bottom(h*0.07))
	}
	lift := float32(0)
	const fade = 160
	bar := ui.Column().Key("tv-controls").Style(
		mygostyle.Position(mygostyle.Absolute),
		mygostyle.Left(0),
		mygostyle.Right(0),
		mygostyle.Bottom(0),
		mygostyle.Padding(fade, side, foot),
		mygostyle.Opacity(boolf(shown)),
	).PassThrough(true)
	if shown {
		bar.Style(ui.GradientFill(ui.LinearGradient{Angle: 0, Stops: []ui.GradientStop{
			{At: 0, Color: pal.scrimBottom}, {At: 0.5, Color: pal.scrimMid}, {At: 1, Color: mygostyle.RGBA(0, 0, 0, 0)},
		}}))
		bar.Children(func() {
			if t.tab != tabNone {
				a.tvPanel(p, h*0.58)
			} else {
				a.tvTitleRow(p, total)
			}
			a.tvTabRow(p, tabs)
		})
		bar.Draw(func(_ *ui.Painter, r ui.Rect) {
			if r.H > fade {
				p.tvBarHeight = r.H
				a.liftSubtitles(p, r.H-fade+16)
			}
		})
		if h := bar.LayoutBounds().H; h > fade {
			p.tvBarHeight = h
		}
		if p.tvBarHeight > fade {
			lift = p.tvBarHeight - fade + 16
		}
	}
	if t.tab == tabNone {
		t.tiles, t.rows, t.groups, t.tilesOf = t.tiles[:0], t.rows[:0], t.groups[:0], tabNone
	}
	if opacity, ok := noticeOpacity(p.notice, tvNoticeTime); ok {
		bottom := h * 0.05
		if shown {
			bottom = bar.LayoutBounds().H - fade + foot + 20
		}
		a.tvNotice(p.notice, pal).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(side), mygostyle.Bottom(bottom), mygostyle.Opacity(opacity))
	}
	return lift
}

// tvTitleRow builds the title, the source's badges, the time and when the
// item ends over the timeline, and over them the thumbnails while seeking.
func (a *App) tvTitleRow(p *player, total time.Duration) {
	c := ui.Current()
	pal := a.playerPaletteOf(p)
	t := &p.tv
	at := p.state.Position
	if t.scrub != nil {
		at = t.scrub.target
	}
	sheets := chooseTrickplay(p.details.value.GetTrickplay(), int32(frameWide*scale))
	if t.scrub != nil && sheets != nil {
		a.filmstrip(p, t.scrub)
	}
	it := t.item.value.GetItem()
	title, subtitle := headerTitle(p.details.value), ""
	if p.details.value.GetCard().GetKind() == capiv1.CardKind_CARD_KIND_EPISODE {
		var parts []string
		if it.GetIndexNumber() > 0 {
			parts = append(parts, style.T("item.episodeNumber", "season", it.GetParentIndexNumber(), "episode", it.GetIndexNumber()))
		}
		if series := it.GetSeriesName(); series != "" {
			parts = append(parts, title)
			title = series
		}
		subtitle = strings.Join(parts, " · ")
	}
	ui.Row().Style(mygostyle.Gap(32), mygostyle.Align(mygostyle.End)).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			style.Text(ui.Text(title), style.Type().Title1).Style(mygostyle.FontSize(40), mygostyle.FixedLineHeight(48), mygostyle.FontWeight(700), mygostyle.TextColor(pal.inkPrimary), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.SingleLine(true))
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Margin(4, 0, 0)).Children(func() {
				if subtitle != "" {
					style.Text(ui.Text(subtitle), style.Type().Headline).Style(mygostyle.TextColor(pal.inkSecondary), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.SingleLine(true), mygostyle.Shrink(1))
				}
				for _, b := range tvBadges(a.playedSource(p)) {
					ui.Box().Style(mygostyle.NoShrink(true), mygostyle.Padding(2, 8), mygostyle.Radius(6), mygostyle.Background(pal.badgeFill), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.badgeBorder)).Children(func() {
						style.Text(ui.Text(b), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.inkSecondary), mygostyle.SingleLine(true))
					})
				}
			})
		})
		ui.Column().Style(mygostyle.NoShrink(true), mygostyle.Align(mygostyle.End)).Children(func() {
			ui.Row().Children(func() {
				style.Text(ui.Text(clock(at)), style.Type().Title1).Style(mygostyle.FontSize(28), mygostyle.FixedLineHeight(34), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkPrimary), ui.TextShadow(0, 2, 8, pal.shadowColor))
				style.Text(ui.Text(" / "+clock(total)), style.Type().Title1).Style(mygostyle.FontSize(28), mygostyle.FixedLineHeight(34), mygostyle.FontWeight(400), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkMuted), ui.TextShadow(0, 2, 8, pal.shadowColor))
			})
			if total > 0 {
				speed := max(cmp.Or(p.state.Speed, 1), 0.1)
				ends := c.Now().Add(time.Duration(float64(max(total-at, 0)) / speed))
				style.Text(ui.Text(style.T("item.endsAt", "time", ends.Format("15:04"))), style.Type().Callout).
					Style(mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkMuted), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.SingleLine(true), mygostyle.Margin(4, 0, 0))
			}
		})
	})
	label := ""
	if t.scrub != nil && sheets == nil {
		label = clock(at)
	}
	a.tvTimeline(p, total, label)
}

// tvTimeline builds the timeline: what has played, gaps where chapters
// start, and while seeking where the seek goes, its time over it without
// thumbnails.
func (a *App) tvTimeline(p *player, total time.Duration, label string) {
	pal := a.playerPaletteOf(p)
	frac := func(d time.Duration) float32 {
		if total <= 0 {
			return 0
		}
		return float32(min(max(d.Seconds()/total.Seconds(), 0), 1))
	}
	played := frac(p.state.Position)
	head, target := played, float32(-1)
	if s := p.tv.scrub; s != nil {
		target = frac(s.target)
		head = target
	}
	var cuts []float32
	for _, ch := range p.source().GetChapters() {
		if at := time.Duration(ch.GetStartMs()) * time.Millisecond; at > 0 && at < total {
			cuts = append(cuts, frac(at))
		}
	}
	top := float32(20)
	if label != "" {
		top = 64
	}
	line := ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(24), mygostyle.Margin(top, 0, 0)).Label(style.T("player.position"))
	line.Draw(func(pt *ui.Painter, r ui.Rect) {
		y, hh := r.Y+r.H/2-2, float32(4)
		track := ui.Rect{X: r.X, Y: y, W: r.W, H: hh}
		pt.Clip(track, 2, func() {
			pt.Fill(track, pal.trackBg, 0)
			pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W * played, H: hh}, pal.trackPlayed, 0)
			if target >= 0 {
				lo, hi := min(target, played), max(target, played)
				pt.Fill(ui.Rect{X: r.X + r.W*lo, Y: y, W: r.W * (hi - lo), H: hh}, pal.seekAccent, 0)
			}
			for _, x := range cuts {
				pt.Fill(ui.Rect{X: r.X + r.W*x - 1.5, Y: y, W: 3, H: hh}, mygostyle.RGBA(0, 0, 0, 0.7), 0)
			}
		})
		knob := float32(13)
		if target >= 0 {
			knob = 17
		}
		pt.Fill(ui.Rect{X: r.X + r.W*head - (knob+4)/2, Y: r.Y + r.H/2 - (knob+4)/2, W: knob + 4, H: knob + 4}, mygostyle.RGBA(0, 0, 0, 0.45), (knob+4)/2)
		pt.Fill(ui.Rect{X: r.X + r.W*head - knob/2, Y: r.Y + r.H/2 - knob/2, W: knob, H: knob}, pal.scrubberThumb, knob/2)
	})
	if label != "" {
		line.Children(func() {
			width := line.Bounds().W
			ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Bottom(28), mygostyle.Left(max(width*head-48, 0)), mygostyle.Padding(4, 12), mygostyle.Radius(16), mygostyle.Background(pal.glass), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.glassBorder)).Children(func() {
				style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkPrimary), mygostyle.SingleLine(true))
			})
		})
	}
}

// filmstrip builds the thumbnails around where a seek goes, the one it
// goes to outlined with its time above it.
func (a *App) filmstrip(p *player, s *tvScrub) {
	pal := a.playerPaletteOf(p)
	total := p.total()
	ui.Row().Style(mygostyle.Gap(16), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.End), mygostyle.Margin(0, 0, 24)).Children(func() {
		for k := -2; k <= 2; k++ {
			at := s.target + time.Duration(k)*s.step
			width := float32(frameNarrow)
			if k == 0 {
				width = frameWide
			}
			ui.Column().Key(key("frame", k)).Style(mygostyle.Width(width), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				if k == 0 {
					ui.Box().Style(mygostyle.Padding(4, 12), mygostyle.Radius(16), mygostyle.Background(pal.glass), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.glassBorder)).Children(func() {
						style.Text(ui.Text(clock(s.target)), style.Type().Title3).Style(mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkPrimary), mygostyle.SingleLine(true))
					})
				}
				var frame ui.Element
				ok := false
				if at >= 0 && at <= total {
					frame, ok = a.trickplayFrame(p, at, width)
				}
				if !ok {
					frame = ui.Box().Style(mygostyle.Width(width), mygostyle.Height(width*9/16), mygostyle.Radius(12), mygostyle.Background(pal.cardPlaceholder))
				}
				if k == 0 {
					frame.Style(
						mygostyle.Radius(12),
						mygostyle.BorderWidth(2.5),
						mygostyle.BorderColor(pal.focusBorder),
						mygostyle.Shadow(mygostyle.BoxShadow{Y: 12, Blur: 32, Color: mygostyle.RGBA(0, 0, 0, 0.5)}),
					)
				} else {
					frame.Style(mygostyle.Radius(12), mygostyle.Opacity(0.55))
				}
			})
		}
	})
}

// tvBadges returns the badges of a source: its resolution, dynamic range
// and surround sound.
func tvBadges(s *libraryv1.MediaSource) []string {
	badges := []string{resolutionOf(s)}
	if v := videoOf(s); v != nil {
		badges = append(badges, rangeNames[v.GetRange()])
	}
	most := int32(0)
	for _, m := range s.GetStreams() {
		if m.GetKind() == libraryv1.StreamKind_STREAM_KIND_AUDIO {
			most = max(most, m.GetChannels())
		}
	}
	switch {
	case most >= 8:
		badges = append(badges, "7.1")
	case most >= 6:
		badges = append(badges, "5.1")
	}
	return slices.DeleteFunc(badges, func(b string) bool { return b == "" })
}

// playedSource returns the server's media source p plays, nil until it is
// known.
func (a *App) playedSource(p *player) *libraryv1.MediaSource {
	for _, s := range p.tv.item.value.GetMediaSources() {
		if s.GetId() == p.playback.GetMediaSourceId() {
			return s
		}
	}
	return nil
}

// tvTabRow builds the row of tabs: the one with focus softly highlighted,
// the one whose panel focus is in crisp, the others quieter.
func (a *App) tvTabRow(p *player, tabs []playerTab) {
	pal := a.playerPaletteOf(p)
	t := &p.tv
	ui.Row().Style(mygostyle.Gap(8), mygostyle.Margin(16, 0, 0, -20), mygostyle.Align(mygostyle.Center)).Label(style.T("player.options")).Children(func() {
		for _, tab := range tabs {
			label := tabLabel(tab)
			b := ui.ButtonBase().Key(key("tab", int(tab))).Style(mygostyle.Height(48), mygostyle.Padding(0, 20), mygostyle.Radius(24), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.NoShrink(true)).Label(label).FocusRing(false)
			color := pal.inkMuted
			switch {
			case t.tab == tab && !t.inPanel:
				b.Style(mygostyle.Background(pal.focusSurface))
				color = pal.onFocus
				if !b.Focused() {
					b.Focus()
				}
			case t.tab == tab:
				b.Style(mygostyle.Background(pal.selectedSurface))
				color = pal.inkPrimary
			default:
				b.Style(mygostyle.Hover(mygostyle.Background(pal.tileHover)))
			}
			b.Children(func() {
				style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.FontWeight(600), mygostyle.TextColor(color), mygostyle.SingleLine(true))
			})
			b.OnClick(a.act(func() {
				// Select on the tab with focus enters its panel.
				p.input = ui.Current().Now()
				if t.tab == tab && !t.inPanel {
					t.enterPanel()
				} else {
					t.focusTab(tab)
				}
			}))
		}
	})
}

// tvPanel builds the glass panel of the tab with focus, at most maxH high,
// its tiles in rows that scroll sideways.
func (a *App) tvPanel(p *player, maxH float32) {
	c := ui.Current()
	t := &p.tv
	if t.scroll == nil {
		t.scroll = ui.NewScrollState()
	}
	pal := a.playerPaletteOf(p)
	t.tiles, t.rows, t.groups, t.row, t.group = t.tiles[:0], t.rows[:0], t.groups[:0], -1, -1
	t.tilesOf = t.tab
	// The glass's tint goes on a column of its own over the blur, as an
	// element's background takes the place of its material.
	ui.Column().Key(key("panel", int(t.tab))).Style(mygostyle.MaxHeight(maxH), mygostyle.Radius(28), mygostyle.Overflow(mygostyle.Clip), mygostyle.Align(mygostyle.Stretch), mygostyle.Margin(0, 0, 20)).Material(glass.Blur{Radius: 40}).
		Label(style.T("player.options")).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Radius(28), mygostyle.Background(pal.glass), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.glassBorder), mygostyle.Align(mygostyle.Stretch)).Children(func() {
			scroll := ui.ScrollView().TrackScroll(t.scroll).Scrollbars(false).Style(mygostyle.Grow(1), mygostyle.MinHeight(0))
			t.viewEl = scroll
			scroll.Children(func() {
				ui.Column().Style(mygostyle.Padding(28), mygostyle.Gap(24), mygostyle.Align(mygostyle.Stretch)).Children(func() {
					switch t.tab {
					case tabInfo:
						a.tvInfoPanel(p)
					case tabEpisodes:
						a.tvEpisodesPanel(p)
					case tabChapters:
						a.tvChaptersPanel(p)
					case tabSubtitles:
						a.tvSubtitlesPanel(p)
					case tabAudio:
						a.tvAudioPanel(p)
					case tabQuality:
						a.tvRow(p, "quality", func() {
							for _, q := range qualities {
								checked := q.key == a.quality().key
								name := qualityName(q)
								if a.tvTile(p, tvTileSpec{id: q.key, name: name, checked: checked, check: true}) && !checked {
									a.tell(p, "quality", style.T("player.quality")+" · "+name)
									a.chooseQuality(p, q)
								}
							}
						})
					case tabSpeed:
						a.tvRow(p, "speed", func() {
							for _, r := range speeds {
								label := strconv.FormatFloat(r, 'f', -1, 64)
								details := ""
								if r == 1 {
									details = style.T("player.speedNormal")
								}
								if a.tvTile(p, tvTileSpec{id: key("speed", r), name: label + "×", details: details, checked: r == p.state.Speed, check: true, compact: true}) {
									p.state.Speed = r
									a.setVideo(p, "speed", label)
									a.tell(p, "speed", style.T("player.speed")+" "+label+"×")
								}
							}
						})
					case tabMore:
						a.tvMorePanel(p)
					}
				})
			})
		})
	})
	// Focus entering a panel that had not built its tiles lands now.
	if t.inPanel && (t.panelAt < 0 || t.panelAt >= len(t.tiles)) {
		if len(t.tiles) == 0 {
			t.inPanel = false
		} else {
			t.panelAt = t.currentTile()
			afterDirty(c, 0)
		}
	}
}

// tvRow builds a row of a panel's tiles, scrolling sideways, with room
// for focus to grow.
func (a *App) tvRow(p *player, id string, fn func()) {
	t := &p.tv
	if t.rowScrolls == nil {
		t.rowScrolls = map[string]*ui.ScrollState{}
	}
	s, ok := t.rowScrolls[id]
	if !ok {
		s = ui.NewScrollState()
		t.rowScrolls[id] = s
	}
	row := ui.ScrollView().Style(mygostyle.Direction(mygostyle.Horizontal), mygostyle.Overflow(mygostyle.ScrollX), mygostyle.Margin(-12)).Key(key("row", id)).TrackScroll(s).Scrollbars(false)
	t.rows = append(t.rows, tvRowRef{el: row, scroll: s})
	was := t.row
	t.row = len(t.rows) - 1
	row.Children(func() {
		ui.Row().Style(mygostyle.Padding(12), mygostyle.Gap(16), mygostyle.Align(mygostyle.Stretch)).Children(fn)
	})
	t.row = was
}

// tvGroup builds a group of a panel, under its title.
func (a *App) tvGroup(p *player, title string, fn func()) {
	pal := a.playerPaletteOf(p)
	t := &p.tv
	g := ui.Column().Key(key("group", title)).Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Stretch))
	t.groups = append(t.groups, g)
	was := t.group
	t.group = len(t.groups) - 1
	g.Children(func() {
		style.Text(ui.Text(title), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.inkMuted))
		fn()
	})
	t.group = was
}

var tvPlayerClicked = map[string]bool{}

// tvFocusTile makes el a tile of the panel, chosen when current, and
// reports whether it has focus and whether it was clicked.
func (p *player) tvFocusTile(el ui.Element, clickKey string, current bool) (lit, clicked bool) {
	t := &p.tv
	i := len(t.tiles)
	el.FocusRing(false)
	t.tiles = append(t.tiles, tvTileRef{el: el, row: t.row, group: t.group, current: current})
	clicked = tvPlayerClicked[clickKey]
	if clicked {
		delete(tvPlayerClicked, clickKey)
	}
	dirty := currentDirty()
	el.OnClick(func() {
		p.input = ui.Current().Now()
		t.inPanel, t.panelAt = true, i
		tvPlayerClicked[clickKey] = true
		dirty()
	})
	lit = t.inPanel && t.panelAt == i
	if lit && !el.Focused() {
		el.Focus()
	}
	scale := boolf(lit)*0.06 + 1
	el.Style(mygostyle.Origin(0.5, 0.5), mygostyle.Scale(scale))
	return lit, clicked
}

// tvTileSpec is a tile: its name and details, which show quieter, an icon,
// whether it is checked where check, and whether it is compact.
type tvTileSpec struct {
	id, name, details, icon, label string
	checked, check, compact        bool
}

// tvTile builds a tile of a panel: softly highlighted with focus, the one
// chosen checked and crisp, the others quieter; and reports whether it was pressed.
func (a *App) tvTile(p *player, s tvTileSpec) bool {
	pal := a.playerPaletteOf(p)
	label := cmp.Or(s.label, s.name)
	k := key("tile", s.id)
	b := ui.ButtonBase().Key(k).Style(mygostyle.NoShrink(true), mygostyle.Padding(0, 24), mygostyle.Gap(12), mygostyle.Radius(18), mygostyle.Align(mygostyle.Center)).Label(label)
	if s.compact {
		b.Style(mygostyle.Height(64))
	} else {
		b.Style(mygostyle.Height(88), mygostyle.MinWidth(220), mygostyle.MaxWidth(420))
	}
	if s.check {
		b.Checked(s.checked)
	}
	color := pal.inkSecondary
	lit, clicked := p.tvFocusTile(b, k, s.checked)
	switch {
	case lit:
		b.Style(mygostyle.Background(pal.focusSurface))
		color = pal.onFocus
	case s.checked:
		b.Style(mygostyle.Background(pal.selectedSurface), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.selectedBorder))
		color = pal.inkPrimary
	default:
		b.Style(mygostyle.Background(pal.tileSurface), mygostyle.Hover(mygostyle.Background(pal.tileHover)))
	}
	b.Children(func() {
		if s.checked {
			ui.Icon(style.Icon("check", false)).Style(mygostyle.Width(22), mygostyle.Height(22), mygostyle.NoShrink(true), mygostyle.TextColor(color))
		}
		if s.icon != "" {
			ui.Icon(style.Icon(s.icon, false)).Style(mygostyle.Width(22), mygostyle.Height(22), mygostyle.NoShrink(true), mygostyle.TextColor(color))
		}
		if s.name == "" {
			return
		}
		ui.Column().Style(mygostyle.MinWidth(0)).Children(func() {
			weight := 500
			if s.checked {
				weight = 700
			}
			style.Text(ui.Text(s.name), style.Type().Headline).Style(mygostyle.FontWeight(mygostyle.Weight(weight)), mygostyle.TextColor(color), mygostyle.SingleLine(true))
			if s.details != "" {
				style.Text(ui.Text(s.details), style.Type().Footnote).Style(mygostyle.TextColor(color.Alpha(0.65)), mygostyle.SingleLine(true))
			}
		})
	})
	return clicked
}

// tvValue builds the value between a panel's steps, as an offset's.
func (a *App) tvValue(p *player, text string) {
	pal := a.playerPaletteOf(p)
	ui.Box().Style(mygostyle.MinWidth(112), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		style.Text(ui.Text(text), style.Type().Title3).Style(mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkPrimary), mygostyle.SingleLine(true))
	})
}

// tvCard builds a card of a panel with a picture, as an episode or a
// chapter, and reports whether it was pressed.
func (a *App) tvCard(p *player, id, title, detail, badge string, current bool, progress float32, art func()) bool {
	pal := a.playerPaletteOf(p)
	k := key("card", id)
	b := ui.ButtonBase().Key(k).Style(mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(tvCardWidth), mygostyle.NoShrink(true), mygostyle.Gap(2), mygostyle.Align(mygostyle.Stretch)).Label(title)
	lit, clicked := p.tvFocusTile(b, k, current)
	b.Children(func() {
		box := ui.Box().Style(mygostyle.Width(tvCardWidth), mygostyle.Height(tvCardWidth*9/16), mygostyle.Radius(14), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(pal.cardPlaceholder))
		if lit {
			box.Style(
				mygostyle.BorderWidth(3),
				mygostyle.BorderColor(pal.accentBadge),
				mygostyle.Shadow(mygostyle.BoxShadow{Y: 12, Blur: 32, Color: mygostyle.RGBA(0, 0, 0, 0.5)}),
			)
		}
		box.Children(func() {
			art()
			if badge != "" {
				ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(10), mygostyle.Left(10), mygostyle.Gap(6), mygostyle.Padding(4, 12), mygostyle.Radius(12), mygostyle.Align(mygostyle.Center), mygostyle.Background(pal.accentBadge)).Children(func() {
					ui.Icon(style.Icon("play", true)).Style(mygostyle.Width(12), mygostyle.Height(12), mygostyle.TextColor(pal.onFocus))
					style.Text(ui.Text(badge), style.Type().Caption).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.onFocus), mygostyle.SingleLine(true))
				})
			}
			if progress > 0 {
				ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(12), mygostyle.Right(12), mygostyle.Bottom(10), mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(pal.trackBg)).Children(func() {
					ui.Box().Style(mygostyle.Height(4), mygostyle.Width(mygostyle.Percent(min(progress, 1)*100)), mygostyle.Background(pal.trackPlayed))
				})
			}
		})
		color := pal.inkSecondary
		if current || lit {
			color = pal.inkPrimary
		}
		style.Text(ui.Text(title), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(color), mygostyle.SingleLine(true), mygostyle.Margin(8, 0, 0))
		if detail != "" {
			style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(pal.inkMuted), mygostyle.SingleLine(true))
		}
	})
	return clicked
}

// tell tells a change in the line at the bottom left.
func (a *App) tell(p *player, icon, text string) {
	c := ui.Current()
	p.notice = playerNotice{icon: icon, text: text, level: -1, at: c.Now()}
}

// tvNotice builds the line telling a change, in the clients' glass.
func (a *App) tvNotice(n playerNotice, pal playerPalette) ui.Element {
	return ui.Row().Key("tv-notice").Style(mygostyle.Radius(28), mygostyle.Overflow(mygostyle.Clip)).Material(glass.Blur{Radius: 40}).PassThrough(true).Children(func() {
		ui.Row().Style(mygostyle.Padding(10, 24, 10, 20), mygostyle.Gap(12), mygostyle.Radius(28), mygostyle.Align(mygostyle.Center), mygostyle.MaxWidth(900), mygostyle.Background(pal.glass), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.glassBorder)).Children(func() {
			ui.Icon(style.Icon(n.icon, true)).Style(mygostyle.Width(22), mygostyle.Height(22), mygostyle.NoShrink(true), mygostyle.TextColor(pal.inkSecondary))
			style.Text(ui.Text(n.text), style.Type().Headline).Style(mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkPrimary), mygostyle.SingleLine(true), mygostyle.Shrink(1))
		})
	})
}

// upNextCard builds the card offering the next episode as the credits
// play, which starts in seconds.
func (a *App) upNextCard(p *player, seconds int) ui.Element {
	pal := a.playerPaletteOf(p)
	next := p.next[0]
	const width = 420
	card := ui.Column().Key("up-next").Style(mygostyle.Width(width), mygostyle.Radius(24), mygostyle.Overflow(mygostyle.Clip), mygostyle.Align(mygostyle.Stretch)).Material(glass.Blur{Radius: 40}).PassThrough(true)
	card.Children(func() {
		ui.Column().Style(mygostyle.Radius(24), mygostyle.Background(pal.glass), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.glassBorder), mygostyle.Align(mygostyle.Stretch)).Children(func() {
			ui.Box().Style(mygostyle.Width(width), mygostyle.Height(width*9/16), mygostyle.Background(pal.cardPlaceholder)).Children(func() {
				if bitmap := a.opts.Images.Get(next.GetThumb().GetUrl(), width, scale); bitmap != nil {
					ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
				}
				ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Padding(40, 20, 12), ui.GradientFill(ui.LinearGradient{Angle: 0, From: pal.scrimBottom, To: mygostyle.RGBA(0, 0, 0, 0)})).
					Children(func() {
						style.Text(ui.Text(strings.ToUpper(style.T("player.upNext"))), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.inkMuted), mygostyle.SingleLine(true))
						name := next.GetTitle()
						if n := episodeNumber(next, nil); n != "" {
							name = n + " · " + name
						}
						style.Text(ui.Text(name), style.Type().Headline).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.inkPrimary), mygostyle.SingleLine(true))
					})
			})
			ui.Row().Style(mygostyle.Padding(16, 20), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Row().Style(mygostyle.Height(44), mygostyle.Padding(0, 20), mygostyle.Gap(8), mygostyle.Radius(22), mygostyle.Align(mygostyle.Center), mygostyle.Background(pal.focusSurface)).Children(func() {
					ui.Icon(style.Icon("play", true)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(pal.onFocus))
					style.Text(ui.Text(style.T("player.playNow")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.onFocus), mygostyle.SingleLine(true))
				})
				style.Text(ui.Text(style.T("player.upNextIn", "count", seconds)), style.Type().Callout).Style(mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkSecondary), mygostyle.SingleLine(true))
			})
		})
	})
	return card
}

// tvInfoPanel builds the info tab: the title, its rating, year, runtime,
// content rating and genres, its overview and the way to its details;
// beside them, for the server's administrators, how it plays and its
// source.
func (a *App) tvInfoPanel(p *player) {
	pal := a.playerPaletteOf(p)
	d := p.details.value
	card := d.GetCard()
	ui.Row().Style(mygostyle.Gap(40), mygostyle.Align(mygostyle.Start)).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			style.Text(ui.Text(headerTitle(d)), style.Type().Title2).Style(mygostyle.FontWeight(700), mygostyle.TextColor(pal.inkPrimary), mygostyle.SingleLine(true))
			ui.Row().Style(mygostyle.Gap(16), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true), mygostyle.Margin(8, 0, 0)).Children(func() {
				if d.HasCommunityRating() && d.GetCommunityRating() > 0 {
					ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
						ui.Icon(style.Icon("rating", true)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(pal.ratingGold))
						style.Text(ui.Text(strconv.FormatFloat(float64(d.GetCommunityRating()), 'f', 1, 32)), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.inkPrimary))
					})
				}
				var facts []string
				if card.GetYear() > 0 {
					facts = append(facts, strconv.Itoa(int(card.GetYear())))
				}
				if card.GetRuntimeMs() > 0 {
					facts = append(facts, runtime(time.Duration(card.GetRuntimeMs())*time.Millisecond))
				}
				facts = append(facts, d.GetOfficialRating())
				facts = append(facts, d.GetGenres()[:min(len(d.GetGenres()), 3)]...)
				for _, f := range facts {
					if f != "" {
						style.Text(ui.Text(f), style.Type().Callout).Style(mygostyle.TextColor(pal.inkMuted), mygostyle.SingleLine(true))
					}
				}
			})
			if o := d.GetOverview(); o != "" {
				style.Text(ui.Text(o), style.Type().Body).Style(mygostyle.TextColor(pal.inkSecondary), mygostyle.MaxLines(3), mygostyle.MaxWidth(960), mygostyle.Margin(16, 0, 0))
			}
			ui.Column().Style(mygostyle.Margin(24, 0, 0), mygostyle.Align(mygostyle.Stretch)).Children(func() {
				a.tvRow(p, "info", func() {
					if a.tvTile(p, tvTileSpec{id: "details", name: style.T("item.details"), icon: "info", compact: true}) {
						a.closePlayer(p, true)
						a.open(card)
					}
				})
			})
		})
		if p.playback == nil || !a.isAdmin(p.server) {
			return
		}
		ui.Column().Style(mygostyle.Width(360), mygostyle.NoShrink(true), mygostyle.Gap(16), mygostyle.Padding(0, 0, 0, 32), mygostyle.BorderColor(pal.glassBorder), mygostyle.BorderWidth(0, 0, 0, 1)).Children(func() {
			fact := func(label, value string) {
				ui.Column().Key(key("fact", label)).Style(mygostyle.Gap(2)).Children(func() {
					style.Text(ui.Text(label), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.inkMuted))
					style.Text(ui.Text(value), style.Type().Callout).Style(mygostyle.TextColor(pal.inkPrimary))
				})
			}
			fact(style.T("player.method"), playMethod(p.playback))
			if s := p.source(); s != nil {
				fact(style.T("player.source"), sourceFacts(s))
			}
		})
	})
}

// tvEpisodesPanel builds the episodes tab: the series' seasons, and the
// episodes of the one chosen, the one playing marked.
func (a *App) tvEpisodesPanel(p *player) {
	t := &p.tv
	it := t.item.value.GetItem()
	series := it.GetSeriesId()
	if series == "" {
		return
	}
	tk := load(a, &t.episodes, key("tv-episodes", p.server, series, a.generation), func(ctx context.Context) ([]*libraryv1.Item, error) {
		res, err := a.itemService(p.server).ListItems(ctx, libraryv1.ListItemsRequest_builder{
			ParentId: &series, Recursive: new(true), Kinds: []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_EPISODE},
		}.Build())
		if err != nil {
			return nil, err
		}
		return slices.SortedStableFunc(slices.Values(res.GetItems()), func(x, y *libraryv1.Item) int {
			return cmp.Or(cmp.Compare(x.GetParentIndexNumber(), y.GetParentIndexNumber()), cmp.Compare(x.GetIndexNumber(), y.GetIndexNumber()))
		}), nil
	})
	episodes := tk.value
	if !t.seasonOK {
		t.season, t.seasonOK = it.GetParentIndexNumber(), true
	}
	var seasons []int32
	names := map[int32]string{}
	for _, e := range episodes {
		n := e.GetParentIndexNumber()
		if !slices.Contains(seasons, n) {
			seasons = append(seasons, n)
			names[n] = cmpOr(e.GetSeasonName(), style.T("player.season", "number", n))
		}
	}
	if len(seasons) > 1 {
		a.tvRow(p, "seasons", func() {
			for _, n := range seasons {
				// Focus on a season shows its episodes.
				if a.tvTile(p, tvTileSpec{id: key("season", n), name: names[n], checked: n == t.season, compact: true}) {
					t.season = n
				}
				if t.inPanel && t.panelAt == len(t.tiles)-1 {
					t.season = n
				}
			}
		})
	}
	a.tvRow(p, key("episodes", t.season), func() {
		for i, e := range episodes {
			if e.GetParentIndexNumber() != t.season {
				continue
			}
			ec := a.cardOf(p.server, e)
			playing := e.GetId() == p.item
			title := e.GetName()
			if e.GetIndexNumber() > 0 {
				title = fmt.Sprintf("%d. %s", e.GetIndexNumber(), title)
			}
			detail := ""
			if ec.GetRuntimeMs() > 0 {
				detail = runtime(time.Duration(ec.GetRuntimeMs()) * time.Millisecond)
			}
			progress := float32(0)
			badge := ""
			switch {
			case playing:
				badge = style.T("player.playing")
			case ec.GetPlayed():
				progress = 1
			case ec.HasProgress():
				progress = ec.GetProgress()
			}
			art := func() {
				if bitmap := a.opts.Images.Get(ec.GetThumb().GetUrl(), tvCardWidth, scale); bitmap != nil {
					ui.Image(bitmap).Fit(ui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
				} else {
					ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
						ui.Icon(style.Icon("shows", false)).Style(mygostyle.Width(40), mygostyle.Height(40), mygostyle.TextColor(a.playerPaletteOf(p).inkMuted))
					})
				}
			}
			if a.tvCard(p, e.GetId(), title, detail, badge, playing, progress, art) && !playing {
				var options *capiv1.PlaybackOptions
				if u := e.GetUserData(); u.HasPosition() && !u.GetPlayed() {
					options = capiv1.PlaybackOptions_builder{StartPositionMs: new(u.GetPosition().AsDuration().Milliseconds())}.Build()
				}
				var next []*capiv1.Card
				for _, f := range episodes[i+1:] {
					next = append(next, a.cardOf(p.server, f))
				}
				a.play(p.server, e.GetId(), options, next...)
			}
		}
	})
}

// tvChaptersPanel builds the chapters tab: a card of each chapter, its
// picture the trickplay thumbnail where it starts, the one playing marked.
func (a *App) tvChaptersPanel(p *player) {
	chapters := p.source().GetChapters()
	current := -1
	for i, ch := range chapters {
		if time.Duration(ch.GetStartMs())*time.Millisecond <= p.state.Position+500*time.Millisecond {
			current = i
		}
	}
	a.tvRow(p, "chapters", func() {
		for i, ch := range chapters {
			at := time.Duration(ch.GetStartMs()) * time.Millisecond
			name := cmpOr(ch.GetName(), clock(at))
			art := func() { a.trickplayFrame(p, at, tvCardWidth) }
			if a.tvCard(p, key("chapter", i), name, clock(at), "", i == current, 0, art) {
				a.seekTo(p, at, true)
				a.tell(p, "seekForward", name)
			}
		}
	})
}

// tvSubtitlesPanel builds the subtitles tab: off and the tracks, and the
// offset of those shown.
func (a *App) tvSubtitlesPanel(p *player) {
	current := p.playback.GetSubtitleStreamIndex()
	if !p.playback.HasSubtitleStreamIndex() {
		current = -1
	}
	label := style.T("player.subtitles")
	a.tvRow(p, "subtitles", func() {
		off := style.T("player.subtitlesOff")
		if a.tvTile(p, tvTileSpec{id: "sub-off", name: off, checked: current < 0, check: true}) && current >= 0 {
			a.tell(p, "subtitles", label+" · "+off)
			a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetSubtitleStreamIndex(-1) })
		}
		for _, s := range p.playback.GetSubtitles() {
			name := trackName(s.GetTitle(), s.GetLanguage(), s.GetStreamIndex())
			checked := s.GetStreamIndex() == current
			if a.tvTile(p, tvTileSpec{id: key("sub", s.GetStreamIndex()), name: name, details: subtitleDetails(s), checked: checked, check: true}) && !checked {
				index := s.GetStreamIndex()
				a.tell(p, "subtitles", label+" · "+name)
				a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetSubtitleStreamIndex(index) })
			}
		}
	})
	a.tvSecondary(p)
	if current < 0 {
		return
	}
	a.tvOffset(p, "sub", style.T("player.subtitleOffset"), p.state.SubtitleDelay, func(d time.Duration) {
		p.state.SubtitleDelay = d
		a.setVideo(p, "sub-delay", strconv.FormatFloat(d.Seconds(), 'f', 3, 64))
	})
	for _, s := range p.playback.GetSubtitles() {
		if s.GetStreamIndex() == current {
			a.tvSubtitleStyle(p, s)
		}
	}
}

// tvSecondary builds the secondary subtitle's group: none and the other
// text subtitles, chosen without restarting the playback.
func (a *App) tvSecondary(p *player) {
	tracks := secondaryTracks(p.playback)
	if len(tracks) == 0 {
		return
	}
	shown := shownSecondary(p.playback)
	label := style.T("player.secondarySubtitle")
	title := label
	if primaryBilingual(p.playback) {
		title += " · " + style.T("player.secondaryBilingual")
	}
	a.tvGroup(p, title, func() {
		a.tvRow(p, "secondary", func() {
			none := style.T("player.secondaryNone")
			if a.tvTile(p, tvTileSpec{id: "secondary-none", name: none, checked: shown < 0, check: true, compact: true}) && shown >= 0 {
				a.tell(p, "subtitles", label+" · "+none)
				a.pickSecondary(p, -1)
			}
			for _, s := range tracks {
				name := trackName(s.GetTitle(), s.GetLanguage(), s.GetStreamIndex())
				on := s.GetStreamIndex() == shown
				if a.tvTile(p, tvTileSpec{id: key("secondary", s.GetStreamIndex()), name: name, details: subtitleDetails(s), checked: on, check: true, compact: true}) && !on {
					a.tell(p, "subtitles", label+" · "+name)
					a.pickSecondary(p, s.GetStreamIndex())
				}
			}
		})
	})
}

// tvSubtitleStyle builds the groups of the subtitles' look: their size,
// and an SSA one's styles giving way.
func (a *App) tvSubtitleStyle(p *player, track *capiv1.SubtitleTrack) {
	l := a.subtitleLookOf(p.server)
	a.tvGroup(p, style.T("subtitleStyle.size")+": "+percentOf(float64(l.size)), func() {
		a.tvRow(p, "look-size", func() {
			if a.tvTile(p, tvTileSpec{id: "look-smaller", name: style.T("subtitleStyle.smaller"), compact: true}) && l.size > 0.5 {
				a.changeSubtitleLook(l.stepped(-0.1))
			}
			if a.tvTile(p, tvTileSpec{id: "look-larger", name: style.T("subtitleStyle.larger"), compact: true}) && l.size < 2 {
				a.changeSubtitleLook(l.stepped(0.1))
			}
		})
	})
	if f := strings.ToLower(track.GetFormat()); f == "ass" || f == "ssa" {
		a.tvGroup(p, style.T("subtitleStyle.assOverride"), func() {
			a.tvRow(p, "look-ass", func() {
				for _, o := range assOverrides {
					on := l.ass == o.value
					if a.tvTile(p, tvTileSpec{id: key("look-ass", int32(o.value)), name: style.T(o.key), checked: on, check: true, compact: true}) && !on {
						l.ass = o.value
						a.changeSubtitleLook(l)
					}
				}
			})
		})
	}
}

// tvOffset builds an offset's group: earlier, the offset, later, and back
// to none.
func (a *App) tvOffset(p *player, id, title string, offset time.Duration, set func(time.Duration)) {
	a.tvGroup(p, title, func() {
		a.tvRow(p, key("offset", id), func() {
			if a.tvTile(p, tvTileSpec{id: key(id, "earlier"), name: style.T("player.offsetEarlier"), compact: true}) {
				set((offset - 100*time.Millisecond).Round(time.Millisecond))
			}
			a.tvValue(p, fmt.Sprintf("%+.1f s", offset.Seconds()))
			if a.tvTile(p, tvTileSpec{id: key(id, "later"), name: style.T("player.offsetLater"), compact: true}) {
				set((offset + 100*time.Millisecond).Round(time.Millisecond))
			}
			if offset != 0 && a.tvTile(p, tvTileSpec{id: key(id, "reset"), name: style.T("player.offsetReset"), compact: true}) {
				set(0)
			}
		})
	})
}

// tvAudioPanel builds the audio tab: the tracks, the volume and muting,
// the offset of the sound, and the device it plays to.
func (a *App) tvAudioPanel(p *player) {
	c := ui.Current()
	label := style.T("player.audio")
	if audio := p.source().GetAudio(); len(audio) > 0 {
		a.tvRow(p, "audio", func() {
			for _, s := range audio {
				name := trackName(s.GetTitle(), s.GetLanguage(), s.GetIndex())
				checked := p.playback.HasAudioStreamIndex() && s.GetIndex() == p.playback.GetAudioStreamIndex()
				if a.tvTile(p, tvTileSpec{id: key("audio", s.GetIndex()), name: name, details: audioDetails(s), checked: checked, check: true}) && !checked {
					index := s.GetIndex()
					a.tell(p, "audio", label+" · "+name)
					a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetAudioStreamIndex(index) })
				}
			}
		})
	}
	a.tvGroup(p, style.T("player.volume"), func() {
		a.tvRow(p, "volume", func() {
			icon := "mute"
			if p.state.Muted {
				icon = ""
			}
			if a.tvTile(p, tvTileSpec{id: "mute", name: style.T("player.mute"), icon: icon, checked: p.state.Muted, check: true, compact: true}) {
				a.toggleMute(c.Now(), p)
			}
			if a.tvTile(p, tvTileSpec{id: "volume-down", name: "−", label: style.T("player.volumeDown"), compact: true}) {
				a.changeVolume(c.Now(), p, -10)
			}
			level := p.volume
			if p.state.Muted {
				level = 0
			}
			a.tvValue(p, strconv.Itoa(level)+"%")
			if a.tvTile(p, tvTileSpec{id: "volume-up", name: "+", label: style.T("player.volumeUp"), compact: true}) {
				a.changeVolume(c.Now(), p, 10)
			}
		})
	})
	a.tvOffset(p, "audio", style.T("player.audioOffset"), p.state.AudioDelay, func(d time.Duration) {
		p.state.AudioDelay = d
		a.prefs.AudioDelay = d.Seconds()
		a.setVideo(p, "audio-delay", strconv.FormatFloat(d.Seconds(), 'f', 3, 64))
	})
	devices := p.state.AudioDevices
	if len(devices) < 2 {
		return
	}
	title := style.T("player.audioDevice")
	a.tvGroup(p, title, func() {
		a.tvRow(p, "outputs", func() {
			current := cmpOr(p.state.AudioDevice, "auto")
			for _, d := range devices {
				name := d.Description
				if d.Name == "auto" {
					name = style.T("player.audioDeviceSystem")
				}
				name = cmpOr(name, d.Name)
				checked := d.Name == current
				if a.tvTile(p, tvTileSpec{id: key("output", d.Name), name: name, checked: checked, check: true, compact: true}) && !checked {
					a.tell(p, "audio", title+" · "+name)
					a.chooseOutput(p, d.Name)
				}
			}
		})
	})
}

// tvMorePanel builds the more tab: the next episode and playing the next
// automatically; full screen and the assistant.
func (a *App) tvMorePanel(p *player) {
	c := ui.Current()
	episode := p.details.value.GetCard().GetKind() == capiv1.CardKind_CARD_KIND_EPISODE
	if len(p.next) > 0 || episode {
		a.tvGroup(p, style.T("player.playback"), func() {
			a.tvRow(p, "playback", func() {
				if len(p.next) > 0 && a.tvTile(p, tvTileSpec{id: "next", name: style.T("player.nextEpisode"), icon: "next", compact: true}) {
					a.playNext(p)
					return
				}
				if episode {
					on := a.autoplayNext()
					state := style.T("player.off")
					if on {
						state = style.T("player.on")
					}
					if a.tvTile(p, tvTileSpec{id: "autoplay", name: style.T("settings.autoplayNext"), details: state, checked: on, check: true, compact: true}) {
						a.prefs.NoAutoplayNext = on
						a.savePreferences()
					}
				}
			})
		})
	}
	a.tvGroup(p, style.T("player.display"), func() {
		a.tvRow(p, "display", func() {
			full := a.isFullScreen(p)
			icon := "fullScreen"
			if full {
				icon = ""
			}
			if a.tvTile(p, tvTileSpec{id: "full-screen", name: style.T("player.fullScreen"), icon: icon, checked: full, check: true, compact: true}) {
				a.toggleFullScreen(p)
			}
			if a.assistantOn() && a.tvTile(p, tvTileSpec{id: "assistant", name: style.T("assistant.title"), icon: "microphone", compact: true}) {
				a.startAssistant(p.win, c.Locale())
			}
		})
	})
}

// noticeOpacity returns how opaque notice n shows now, which it shows for
// total, fading out at its end, and whether it shows.
func noticeOpacity(n playerNotice, total time.Duration) (float32, bool) {
	c := ui.Current()
	since := c.Now().Sub(n.at)
	if n.at.IsZero() || since >= total {
		return 0, false
	}
	if fade := since - (total - noticeFade); fade > 0 {
		afterDirty(c, 16*time.Millisecond)
		return 1 - float32(fade)/float32(noticeFade), true
	}
	afterDirty(c, total-noticeFade-since)
	return 1, true
}

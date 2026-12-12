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
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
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
	rect       ui.Rect
	row, group int
	current    bool
}

// tvRowRef is a row of a panel's tiles: its viewport and its scroll.
type tvRowRef struct {
	view   ui.Rect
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
	groups     []ui.Rect
	row, group int
	// tilesOf is the tab whose panel built the tiles.
	tilesOf playerTab
	// view is the panel's viewport, scroll its scroll, and rowScrolls the
	// scrolls of its rows, by their IDs.
	view       ui.Rect
	scroll     ui.ScrollState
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
func (a *App) tvPlayerKeys(c *ui.Context, p *player, pressed func(...ui.Key) bool) {
	t := &p.tv
	now := c.Now()
	shown := p.controlsShown(now)
	switch {
	// A seek takes the arrows, select lands it, back returns.
	case t.scrub != nil:
		switch {
		case pressed(ui.KeyLeft):
			a.nudge(c, p, -1)
		case pressed(ui.KeyRight):
			a.nudge(c, p, 1)
		case pressed(ui.KeyEscape, ui.KeyBackspace):
			t.scrub, t.presses = nil, 0
		case pressed(ui.KeyEnter, ui.KeySpace, ui.KeyUp, ui.KeyDown):
			a.landSeek(p)
		}
	// In the panel, above the tabs, the arrows move among its tiles, down
	// out of it to its tab; select presses the tile with focus.
	case t.tab != tabNone && t.inPanel:
		for _, k := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight} {
			if pressed(k) {
				t.move(c, k)
			}
		}
		if pressed(ui.KeyEscape, ui.KeyBackspace) {
			t.inPanel = false
		}
	// In the tabs, left and right move among them, opening each one's
	// panel, up or select enter it, down and back leave for the bar; the
	// tab with focus takes select itself (playerTabRow).
	case t.tab != tabNone:
		tabs := a.playerTabs(p)
		at := slices.Index(tabs, t.tab)
		switch {
		case pressed(ui.KeyLeft):
			if at > 0 {
				t.focusTab(tabs[at-1])
			} else {
				c.ShakeFocus()
			}
		case pressed(ui.KeyRight):
			if at >= 0 && at+1 < len(tabs) {
				t.focusTab(tabs[at+1])
			} else {
				c.ShakeFocus()
			}
		case pressed(ui.KeyUp):
			if !t.enterPanel() {
				c.ShakeFocus()
			}
		case pressed(ui.KeyDown, ui.KeyEscape, ui.KeyBackspace):
			t.tab, t.inPanel = tabNone, false
		}
	// The card of the next episode: select starts it, back dismisses it.
	case a.upNextShown(p, now, shown) && pressed(ui.KeyEnter, ui.KeySpace):
		a.playNext(p)
	case a.upNextShown(p, now, shown) && pressed(ui.KeyEscape, ui.KeyBackspace):
		// Dismissing the card leaves the controller hidden.
		t.upNextDismissed, p.hidden = true, true
	case pressed(ui.KeyEscape, ui.KeyBackspace):
		if shown {
			p.hidden = true
		} else {
			a.closePlayer(p, true)
		}
	case pressed(ui.KeyLeft):
		a.nudge(c, p, -1)
	case pressed(ui.KeyRight):
		a.nudge(c, p, 1)
	case pressed(ui.KeyEnter, ui.KeySpace):
		// Paused, the controller stays; playing on, it goes.
		p.hidden = p.state.Paused
		a.togglePause(p)
	case pressed(ui.KeyDown):
		if tabs := a.playerTabs(p); shown && len(tabs) > 0 {
			t.focusTab(tabs[0])
		}
	case pressed(ui.KeyUp):
		p.hidden = shown && !p.state.Paused
	}
}

// focusTab moves focus to tab, opening its panel.
func (t *tvPlayerState) focusTab(tab playerTab) {
	if tab != t.tab {
		t.scroll = ui.ScrollState{}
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
func (t *tvPlayerState) move(c *ui.Context, dir ui.Key) {
	if t.panelAt < 0 || t.panelAt >= len(t.tiles) {
		return
	}
	from := t.tiles[t.panelAt].rect
	cx, cy := from.X+from.W/2, from.Y+from.H/2
	best, score := -1, float32(math.MaxFloat32)
	for i, it := range t.tiles {
		if i == t.panelAt {
			continue
		}
		r := it.rect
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
	default:
		c.ShakeFocus()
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
			s.X, s.Y = x, y
		}
	}
	it := t.tiles[i]
	r := it.rect
	var region ui.Rect
	if it.row >= 0 && it.row < len(t.rows) {
		row := t.rows[it.row]
		region = row.view
		first, last := true, true
		for j, o := range t.tiles {
			if o.row == it.row {
				first, last = first && j >= i, last && j <= i
			}
		}
		if s, v := row.scroll, row.view; s != nil {
			switch {
			case first:
				to(s, 0, s.Y)
			case last:
				to(s, s.MaxX, s.Y)
			case r.X < v.X+revealRoom:
				to(s, max(s.X-(v.X+revealRoom-r.X), 0), s.Y)
			case r.X+r.W > v.X+v.W-revealRoom:
				to(s, min(s.X+(r.X+r.W-(v.X+v.W-revealRoom)), s.MaxX), s.Y)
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
		region = t.groups[it.group]
	}
	s, v, pad := &t.scroll, t.view, float32(28)
	switch {
	case in(0):
		to(s, s.X, 0)
	case in(len(t.tiles) - 1):
		to(s, s.X, s.MaxY)
	case region.Y < v.Y+pad:
		to(s, s.X, max(s.Y-(v.Y+pad-region.Y), 0))
	case region.Y+region.H > v.Y+v.H-pad:
		to(s, s.X, min(s.Y+(region.Y+region.H-(v.Y+v.H-pad)), s.MaxY))
	}
}

// nudge seeks the way dir points by a step that grows as the presses
// come close together or the key is held, landing a second after the
// last press.
func (a *App) nudge(c *ui.Context, p *player, dir int) {
	t := &p.tv
	// Until the video plays, a seek would go from its beginning.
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

func tabLabel(c *ui.Context, tab playerTab) string {
	switch tab {
	case tabEpisodes:
		return style.T(c, "player.episodes")
	case tabChapters:
		return style.T(c, "player.chapters")
	case tabSubtitles:
		return style.T(c, "player.subtitles")
	case tabAudio:
		return style.T(c, "player.audio")
	case tabQuality:
		return style.T(c, "player.quality")
	case tabSpeed:
		return style.T(c, "player.speedShort")
	case tabMore:
		return style.T(c, "player.more")
	}
	return style.T(c, "player.info")
}

// tvController builds the TV mode's controller over the video, and
// returns how high above the bottom it reaches while it shows, the
// subtitles' place over it.
func (a *App) tvController(c *ui.Context, p *player, shown bool) float32 {
	t := &p.tv
	white := ui.RGB(255, 255, 255)
	w, h := c.Size()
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
			c.After(s.landAt.Sub(now))
		} else {
			a.landSeek(p)
		}
	}
	shown = shown || t.scrub != nil
	total := p.total()
	if shown {
		style.Text(ui.Text(c, now.Format("15:04")), style.Type(c).Title2).FontSize(28).FontWeight(600).FontFeatures("tnum").
			TextColor(white).TextShadow(0, 1, 8, ui.RGBA(0, 0, 0, 0.6)).Absolute().Top(h * 0.045).Right(side).PassThrough()
	}
	if a.upNextShown(p, now, shown) {
		left := int(math.Ceil((total - p.state.Position).Seconds()))
		a.upNextCard(c, p, max(left, 0)).Absolute().Right(side).Bottom(h * 0.07)
	}
	lift := float32(0)
	const fade = 160
	bar := ui.Column(c.Key("tv-controls")).Absolute().Left(0).Right(0).Bottom(0).Padding(fade, side, foot).PassThrough()
	bar.Opacity(bar.Animate("shown", boolf(shown), 300*time.Millisecond))
	if shown {
		bar.LinearGradient(ui.LinearGradient{Angle: 0, Stops: []ui.GradientStop{
			{At: 0, Color: ui.RGBA(0, 0, 0, 0.9)}, {At: 0.5, Color: ui.RGBA(0, 0, 0, 0.55)}, {At: 1, Color: ui.RGBA(0, 0, 0, 0)},
		}})
		bar.Children(func() {
			if t.tab != tabNone {
				a.tvPanel(c, p, h*0.58)
			} else {
				a.tvTitleRow(c, p, total)
			}
			a.tvTabRow(c, p, tabs)
		})
		lift = bar.LayoutBounds().H - fade + 16
	}
	if t.tab == tabNone {
		t.tiles, t.rows, t.groups, t.tilesOf = t.tiles[:0], t.rows[:0], t.groups[:0], tabNone
	}
	if opacity, ok := noticeOpacity(c, p.notice, tvNoticeTime); ok {
		bottom := h * 0.05
		if shown {
			bottom = bar.LayoutBounds().H - fade + foot + 20
		}
		a.tvNotice(c, p.notice).Absolute().Left(side).Bottom(bottom).Opacity(opacity)
	}
	return lift
}

// tvTitleRow builds the title, the source's badges, the time and when the
// item ends over the timeline, and over them the thumbnails while seeking.
func (a *App) tvTitleRow(c *ui.Context, p *player, total time.Duration) {
	white := ui.RGB(255, 255, 255)
	t := &p.tv
	at := p.state.Position
	if t.scrub != nil {
		at = t.scrub.target
	}
	sheets := chooseTrickplay(p.details.value.GetTrickplay(), int32(frameWide*scale))
	if t.scrub != nil && sheets != nil {
		a.filmstrip(c, p, t.scrub)
	}
	it := t.item.value.GetItem()
	title, subtitle := headerTitle(p.details.value), ""
	if p.details.value.GetCard().GetKind() == capiv1.CardKind_CARD_KIND_EPISODE {
		var parts []string
		if it.GetIndexNumber() > 0 {
			parts = append(parts, style.T(c, "item.episodeNumber", "season", it.GetParentIndexNumber(), "episode", it.GetIndexNumber()))
		}
		if series := it.GetSeriesName(); series != "" {
			parts = append(parts, title)
			title = series
		}
		subtitle = strings.Join(parts, " · ")
	}
	ui.Row(c).Gap(32).AlignItems(ui.End).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			style.Text(ui.Text(c, title), style.Type(c).Title1).FontSize(40).FixedLineHeight(48).FontWeight(700).TextColor(white).SingleLine()
			ui.Row(c).Gap(12).Margin(4, 0, 0).AlignItems(ui.Center).Children(func() {
				if subtitle != "" {
					style.Text(ui.Text(c, subtitle), style.Type(c).Headline).TextColor(white.Alpha(0.8)).SingleLine().Shrink(1)
				}
				for _, b := range tvBadges(a.playedSource(p)) {
					ui.Box(c).Shrink(0).Padding(2, 8).Radius(6).Border(1, white.Alpha(0.35)).Children(func() {
						style.Text(ui.Text(c, b), style.Type(c).Caption).FontWeight(600).TextColor(white.Alpha(0.85)).SingleLine()
					})
				}
			})
		})
		ui.Column(c).Shrink(0).AlignItems(ui.End).Children(func() {
			ui.Row(c).Children(func() {
				style.Text(ui.Text(c, clock(at)), style.Type(c).Title1).FontSize(28).FixedLineHeight(34).FontWeight(700).FontFeatures("tnum").TextColor(white)
				style.Text(ui.Text(c, " / "+clock(total)), style.Type(c).Title1).FontSize(28).FixedLineHeight(34).FontWeight(400).FontFeatures("tnum").TextColor(white.Alpha(0.6))
			})
			if total > 0 {
				speed := max(cmp.Or(p.state.Speed, 1), 0.1)
				ends := c.Now().Add(time.Duration(float64(max(total-at, 0)) / speed))
				style.Text(ui.Text(c, style.T(c, "item.endsAt", "time", ends.Format("15:04"))), style.Type(c).Callout).
					TextColor(white.Alpha(0.6)).Margin(4, 0, 0).SingleLine()
			}
		})
	})
	label := ""
	if t.scrub != nil && sheets == nil {
		label = clock(at)
	}
	a.tvTimeline(c, p, total, label)
}

// tvTimeline builds the timeline: what has played, gaps where chapters
// start, and while seeking where the seek goes, its time over it without
// thumbnails.
func (a *App) tvTimeline(c *ui.Context, p *player, total time.Duration, label string) {
	white := ui.RGB(255, 255, 255)
	accent := style.Color(design.DarkColors.Accent)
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
	line := ui.Box(c).FillWidth().Height(24).Margin(top, 0, 0).Label(style.T(c, "player.position"))
	line.Draw(func(pt *ui.Painter, r ui.Rect) {
		y, hh := r.Y+r.H/2-2, float32(4)
		track := ui.Rect{X: r.X, Y: y, W: r.W, H: hh}
		pt.Clip(track, 2, func() {
			pt.Fill(track, white.Alpha(0.2), 0)
			pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W * played, H: hh}, white, 0)
			if target >= 0 {
				lo, hi := min(target, played), max(target, played)
				pt.Fill(ui.Rect{X: r.X + r.W*lo, Y: y, W: r.W * (hi - lo), H: hh}, accent.Alpha(0.8), 0)
			}
			for _, x := range cuts {
				pt.Fill(ui.Rect{X: r.X + r.W*x - 1.5, Y: y, W: 3, H: hh}, ui.RGBA(0, 0, 0, 0.7), 0)
			}
		})
		knob := float32(16)
		if target >= 0 {
			knob = 20
		}
		pt.Fill(ui.Rect{X: r.X + r.W*head - knob/2, Y: r.Y + r.H/2 - knob/2, W: knob, H: knob}, white, knob/2)
	})
	if label != "" {
		line.Children(func() {
			width := line.Bounds().W
			ui.Box(c).Absolute().Bottom(28).Left(max(width*head-48, 0)).Padding(4, 12).Radius(16).
				Background(ui.RGBA(23, 23, 23, 0.7)).Children(func() {
				style.Text(ui.Text(c, label), style.Type(c).Headline).FontWeight(600).FontFeatures("tnum").TextColor(white).SingleLine()
			})
		})
	}
}

// filmstrip builds the thumbnails around where a seek goes, the one it
// goes to outlined with its time above it.
func (a *App) filmstrip(c *ui.Context, p *player, s *tvScrub) {
	white := ui.RGB(255, 255, 255)
	total := p.total()
	ui.Row(c).Gap(16).Margin(0, 0, 24).Justify(ui.Center).AlignItems(ui.End).Children(func() {
		for k := -2; k <= 2; k++ {
			at := s.target + time.Duration(k)*s.step
			width := float32(frameNarrow)
			if k == 0 {
				width = frameWide
			}
			ui.Column(c.Key(key("frame", k))).Width(width).Gap(8).AlignItems(ui.Center).Children(func() {
				if k == 0 {
					ui.Box(c).Padding(4, 12).Radius(16).Background(ui.RGBA(23, 23, 23, 0.7)).Children(func() {
						style.Text(ui.Text(c, clock(s.target)), style.Type(c).Title3).FontWeight(600).FontFeatures("tnum").TextColor(white).SingleLine()
					})
				}
				var frame ui.Element
				ok := false
				if at >= 0 && at <= total {
					frame, ok = a.trickplayFrame(c, p, at, width)
				}
				if !ok {
					frame = ui.Box(c).Size(width, width*9/16).Radius(12).Background(white.Alpha(0.05))
				}
				if k == 0 {
					frame.Radius(12).Border(3, white).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.5))
				} else {
					frame.Radius(12).Opacity(0.6)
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

// tvTabRow builds the row of tabs: the one with focus white, the one whose
// panel focus is in bright, the others quieter.
func (a *App) tvTabRow(c *ui.Context, p *player, tabs []playerTab) {
	white := ui.RGB(255, 255, 255)
	t := &p.tv
	ui.Row(c).Gap(8).Margin(16, 0, 0, -20).AlignItems(ui.Center).Label(style.T(c, "player.options")).Children(func() {
		for _, tab := range tabs {
			label := tabLabel(c, tab)
			b := ui.ButtonBase(c.Key(key("tab", int(tab)))).Height(48).Padding(0, 20).Radius(24).Center().Shrink(0).Label(label).FocusRing(false)
			color := white.Alpha(0.65)
			switch {
			case t.tab == tab && !t.inPanel:
				b.Background(white)
				color = ui.RGB(0, 0, 0)
				if !b.Focused() {
					b.Focus()
				}
			case t.tab == tab:
				b.Background(white.Alpha(0.2))
				color = white
			case b.Hovered():
				b.Background(white.Alpha(0.1))
			}
			b.Children(func() {
				style.Text(ui.Text(c, label), style.Type(c).Headline).FontWeight(600).TextColor(color).SingleLine()
			})
			if b.Clicked() {
				// Select on the tab with focus enters its panel.
				p.input = c.Now()
				if t.tab == tab && !t.inPanel {
					if !t.enterPanel() {
						c.ShakeFocus()
					}
				} else {
					t.focusTab(tab)
				}
			}
		}
	})
}

// tvPanel builds the glass panel of the tab with focus, at most maxH high,
// its tiles in rows that scroll sideways.
func (a *App) tvPanel(c *ui.Context, p *player, maxH float32) {
	t := &p.tv
	white := ui.RGB(255, 255, 255)
	t.tiles, t.rows, t.groups, t.row, t.group = t.tiles[:0], t.rows[:0], t.groups[:0], -1, -1
	t.tilesOf = t.tab
	// The glass's tint goes on a column of its own over the blur, as an
	// element's background takes the place of its material.
	ui.Column(c.Key(key("panel", int(t.tab)))).MaxHeight(maxH).Margin(0, 0, 20).Radius(28).Clip().Material(glass.Blur{Radius: 40}).
		AlignItems(ui.Stretch).Label(style.T(c, "player.options")).Children(func() {
		ui.Column(c).Grow(1).MinHeight(0).Radius(28).Background(ui.RGBA(23, 23, 23, 0.55)).Border(1, white.Alpha(0.1)).
			AlignItems(ui.Stretch).Children(func() {
			scroll := ui.Scroll(c).TrackScroll(&t.scroll).Scrollbars(false).Grow(1).MinHeight(0)
			t.view = scroll.Bounds()
			scroll.Children(func() {
				ui.Column(c).Padding(28).Gap(24).AlignItems(ui.Stretch).Children(func() {
					switch t.tab {
					case tabInfo:
						a.tvInfoPanel(c, p)
					case tabEpisodes:
						a.tvEpisodesPanel(c, p)
					case tabChapters:
						a.tvChaptersPanel(c, p)
					case tabSubtitles:
						a.tvSubtitlesPanel(c, p)
					case tabAudio:
						a.tvAudioPanel(c, p)
					case tabQuality:
						a.tvRow(c, p, "quality", func() {
							for _, q := range qualities {
								checked := q.key == a.quality().key
								name := qualityName(c, q)
								if a.tvTile(c, p, tvTileSpec{id: q.key, name: name, checked: checked, check: true}) && !checked {
									a.tell(c, p, "quality", style.T(c, "player.quality")+" · "+name)
									a.chooseQuality(p, q)
								}
							}
						})
					case tabSpeed:
						a.tvRow(c, p, "speed", func() {
							for _, r := range speeds {
								label := strconv.FormatFloat(r, 'f', -1, 64)
								details := ""
								if r == 1 {
									details = style.T(c, "player.speedNormal")
								}
								if a.tvTile(c, p, tvTileSpec{id: key("speed", r), name: label + "×", details: details, checked: r == p.state.Speed, check: true, compact: true}) {
									p.state.Speed = r
									a.setVideo(p, "speed", label)
									a.tell(c, p, "speed", style.T(c, "player.speed")+" "+label+"×")
								}
							}
						})
					case tabMore:
						a.tvMorePanel(c, p)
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
			c.After(0)
		}
	}
}

// tvRow builds a row of a panel's tiles, scrolling sideways, with room
// for focus to grow.
func (a *App) tvRow(c *ui.Context, p *player, id string, fn func()) {
	t := &p.tv
	if t.rowScrolls == nil {
		t.rowScrolls = map[string]*ui.ScrollState{}
	}
	s, ok := t.rowScrolls[id]
	if !ok {
		s = &ui.ScrollState{}
		t.rowScrolls[id] = s
	}
	row := ui.ScrollHorizontal(c.Key(key("row", id))).TrackScroll(s).Scrollbars(false).Margin(-12)
	t.rows = append(t.rows, tvRowRef{view: row.Bounds(), scroll: s})
	was := t.row
	t.row = len(t.rows) - 1
	row.Children(func() {
		ui.Row(c).Padding(12).Gap(16).AlignItems(ui.Stretch).Children(fn)
	})
	t.row = was
}

// tvGroup builds a group of a panel, under its title.
func (a *App) tvGroup(c *ui.Context, p *player, title string, fn func()) {
	t := &p.tv
	g := ui.Column(c.Key(key("group", title))).Gap(12).AlignItems(ui.Stretch)
	t.groups = append(t.groups, g.Bounds())
	was := t.group
	t.group = len(t.groups) - 1
	g.Children(func() {
		style.Text(ui.Text(c, title), style.Type(c).Callout).FontWeight(600).TextColor(ui.RGB(255, 255, 255).Alpha(0.55))
		fn()
	})
	t.group = was
}

// tvFocusTile makes el a tile of the panel, chosen when current, and
// reports whether it has focus.
func (p *player) tvFocusTile(c *ui.Context, el ui.Element, current bool) bool {
	t := &p.tv
	i := len(t.tiles)
	el.FocusRing(false)
	t.tiles = append(t.tiles, tvTileRef{rect: el.Bounds(), row: t.row, group: t.group, current: current})
	if el.Clicked() {
		p.input = c.Now()
		t.inPanel, t.panelAt = true, i
	}
	lit := t.inPanel && t.panelAt == i
	if lit && !el.Focused() {
		el.Focus()
	}
	s := el.Animate("focus", boolf(lit)*0.06+1, design.DurationFast)
	el.TransformOrigin(0.5, 0.5).Scale(s, s)
	return lit
}

// tvTileSpec is a tile: its name and details, which show quieter, an icon,
// whether it is checked where check, and whether it is compact.
type tvTileSpec struct {
	id, name, details, icon, label string
	checked, check, compact        bool
}

// tvTile builds a tile of a panel: white with focus, the one chosen checked
// and bright, the others quieter; and reports whether it was pressed.
func (a *App) tvTile(c *ui.Context, p *player, s tvTileSpec) bool {
	white := ui.RGB(255, 255, 255)
	label := cmp.Or(s.label, s.name)
	b := ui.ButtonBase(c.Key(key("tile", s.id))).Shrink(0).Padding(0, 24).Gap(12).Radius(18).AlignItems(ui.Center).Label(label)
	if s.compact {
		b.Height(64)
	} else {
		b.Height(88).MinWidth(220).MaxWidth(420)
	}
	if s.check {
		b.Checked(s.checked)
	}
	color := white.Alpha(0.75)
	switch {
	case p.tvFocusTile(c, b, s.checked):
		b.Background(white)
		color = ui.RGB(0, 0, 0)
	case s.checked:
		b.Background(white.Alpha(0.2))
		color = white
	case b.Hovered():
		b.Background(white.Alpha(0.12))
	default:
		b.Background(white.Alpha(0.07))
	}
	b.Children(func() {
		if s.checked {
			ui.Icon(c, style.Icon("check", false)).Size(22, 22).Shrink(0).TextColor(color)
		}
		if s.icon != "" {
			ui.Icon(c, style.Icon(s.icon, false)).Size(22, 22).Shrink(0).TextColor(color)
		}
		if s.name == "" {
			return
		}
		ui.Column(c).MinWidth(0).Children(func() {
			weight := 500
			if s.checked {
				weight = 700
			}
			style.Text(ui.Text(c, s.name), style.Type(c).Headline).FontWeight(weight).TextColor(color).SingleLine()
			if s.details != "" {
				style.Text(ui.Text(c, s.details), style.Type(c).Footnote).TextColor(color.Alpha(0.6)).SingleLine()
			}
		})
	})
	return b.Clicked()
}

// tvValue builds the value between a panel's steps, as an offset's.
func tvValue(c *ui.Context, text string) {
	ui.Box(c).MinWidth(112).Center().Children(func() {
		style.Text(ui.Text(c, text), style.Type(c).Title3).FontWeight(600).FontFeatures("tnum").TextColor(ui.RGB(255, 255, 255)).SingleLine()
	})
}

// tvCard builds a card of a panel with a picture, as an episode or a
// chapter, and reports whether it was pressed.
func (a *App) tvCard(c *ui.Context, p *player, id, title, detail, badge string, current bool, progress float32, art func()) bool {
	white := ui.RGB(255, 255, 255)
	b := ui.ButtonBase(c.Key(key("card", id))).Column().Width(tvCardWidth).Shrink(0).Gap(2).AlignItems(ui.Stretch).Label(title)
	lit := p.tvFocusTile(c, b, current)
	b.Children(func() {
		box := ui.Box(c).Size(tvCardWidth, tvCardWidth*9/16).Radius(14).Clip().Background(white.Alpha(0.05))
		if lit {
			box.Border(3, white).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.5))
		}
		box.Children(func() {
			art()
			if badge != "" {
				ui.Row(c).Absolute().Top(10).Left(10).Gap(6).Padding(4, 12).Radius(12).AlignItems(ui.Center).
					Background(style.Color(design.DarkColors.Accent)).Children(func() {
					ui.Icon(c, style.Icon("play", true)).Size(12, 12).TextColor(white)
					style.Text(ui.Text(c, badge), style.Type(c).Caption).FontWeight(600).TextColor(white).SingleLine()
				})
			}
			if progress > 0 {
				ui.Box(c).Absolute().Left(12).Right(12).Bottom(10).Height(4).Radius(2).Clip().Background(white.Alpha(0.25)).Children(func() {
					ui.Box(c).Height(4).WidthPercent(min(progress, 1) * 100).Background(white)
				})
			}
		})
		color := white.Alpha(0.8)
		if current || lit {
			color = white
		}
		style.Text(ui.Text(c, title), style.Type(c).Callout).FontWeight(600).TextColor(color).SingleLine().Margin(8, 0, 0)
		if detail != "" {
			style.Text(ui.Text(c, detail), style.Type(c).Footnote).TextColor(white.Alpha(0.5)).SingleLine()
		}
	})
	return b.Clicked()
}

// tell tells a change in the line at the bottom left.
func (a *App) tell(c *ui.Context, p *player, icon, text string) {
	p.notice = playerNotice{icon: icon, text: text, level: -1, at: c.Now()}
}

// tvNotice builds the line telling a change, in the clients' glass.
func (a *App) tvNotice(c *ui.Context, n playerNotice) ui.Element {
	white := ui.RGB(255, 255, 255)
	return ui.Row(c.Key("tv-notice")).Radius(28).Clip().Material(glass.Blur{Radius: 40}).PassThrough().Children(func() {
		ui.Row(c).Padding(10, 24, 10, 20).Gap(12).Radius(28).AlignItems(ui.Center).MaxWidth(900).
			Background(ui.RGBA(23, 23, 23, 0.6)).Border(1, white.Alpha(0.1)).Children(func() {
			ui.Icon(c, style.Icon(n.icon, true)).Size(22, 22).Shrink(0).TextColor(white)
			style.Text(ui.Text(c, n.text), style.Type(c).Headline).FontWeight(600).FontFeatures("tnum").TextColor(white).SingleLine().Shrink(1)
		})
	})
}

// upNextCard builds the card offering the next episode as the credits
// play, which starts in seconds.
func (a *App) upNextCard(c *ui.Context, p *player, seconds int) ui.Element {
	white := ui.RGB(255, 255, 255)
	next := p.next[0]
	const width = 420
	card := ui.Column(c.Key("up-next")).Width(width).Radius(24).Clip().Material(glass.Blur{Radius: 40}).AlignItems(ui.Stretch).PassThrough()
	card.Children(func() {
		ui.Column(c).Radius(24).Background(ui.RGBA(23, 23, 23, 0.6)).Border(1, white.Alpha(0.1)).AlignItems(ui.Stretch).Children(func() {
			ui.Box(c).Size(width, width*9/16).Background(white.Alpha(0.05)).Children(func() {
				if bitmap := a.opts.Images.Get(next.GetThumb().GetUrl(), width, scale); bitmap != nil {
					ui.Image(c, bitmap).Fill().Fit(ui.Cover)
				}
				ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Padding(40, 20, 12).
					LinearGradient(ui.LinearGradient{Angle: 0, From: ui.RGBA(0, 0, 0, 0.8), To: ui.RGBA(0, 0, 0, 0)}).Children(func() {
					style.Text(ui.Text(c, strings.ToUpper(style.T(c, "player.upNext"))), style.Type(c).Footnote).FontWeight(600).TextColor(white.Alpha(0.7)).SingleLine()
					name := next.GetTitle()
					if n := episodeNumber(c, next, nil); n != "" {
						name = n + " · " + name
					}
					style.Text(ui.Text(c, name), style.Type(c).Headline).FontWeight(600).TextColor(white).SingleLine()
				})
			})
			ui.Row(c).Padding(16, 20).Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Height(44).Padding(0, 20).Gap(8).Radius(22).AlignItems(ui.Center).Background(white).Children(func() {
					ui.Icon(c, style.Icon("play", true)).Size(18, 18).TextColor(ui.RGB(0, 0, 0))
					style.Text(ui.Text(c, style.T(c, "player.playNow")), style.Type(c).Callout).FontWeight(600).TextColor(ui.RGB(0, 0, 0)).SingleLine()
				})
				style.Text(ui.Text(c, style.T(c, "player.upNextIn", "count", seconds)), style.Type(c).Callout).FontFeatures("tnum").TextColor(white.Alpha(0.7)).SingleLine()
			})
		})
	})
	return card
}

// tvInfoPanel builds the info tab: the title, its rating, year, runtime,
// content rating and genres, its overview and the way to its details;
// beside them, for the server's administrators, how it plays and its
// source.
func (a *App) tvInfoPanel(c *ui.Context, p *player) {
	white := ui.RGB(255, 255, 255)
	d := p.details.value
	card := d.GetCard()
	ui.Row(c).Gap(40).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			style.Text(ui.Text(c, headerTitle(d)), style.Type(c).Title2).FontWeight(700).TextColor(white).SingleLine()
			ui.Row(c).Gap(16).Margin(8, 0, 0).AlignItems(ui.Center).Wrap().Children(func() {
				if d.HasCommunityRating() && d.GetCommunityRating() > 0 {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, style.Icon("rating", true)).Size(18, 18).TextColor(ui.RGB(0xf5, 0xc5, 0x18))
						style.Text(ui.Text(c, strconv.FormatFloat(float64(d.GetCommunityRating()), 'f', 1, 32)), style.Type(c).Callout).FontWeight(600).TextColor(white)
					})
				}
				var facts []string
				if card.GetYear() > 0 {
					facts = append(facts, strconv.Itoa(int(card.GetYear())))
				}
				if card.GetRuntimeMs() > 0 {
					facts = append(facts, runtime(c, time.Duration(card.GetRuntimeMs())*time.Millisecond))
				}
				facts = append(facts, d.GetOfficialRating())
				facts = append(facts, d.GetGenres()[:min(len(d.GetGenres()), 3)]...)
				for _, f := range facts {
					if f != "" {
						style.Text(ui.Text(c, f), style.Type(c).Callout).TextColor(white.Alpha(0.7)).SingleLine()
					}
				}
			})
			if o := d.GetOverview(); o != "" {
				style.Text(ui.Text(c, o), style.Type(c).Body).TextColor(white.Alpha(0.85)).MaxLines(3).MaxWidth(960).Margin(16, 0, 0)
			}
			ui.Column(c).Margin(24, 0, 0).AlignItems(ui.Stretch).Children(func() {
				a.tvRow(c, p, "info", func() {
					if a.tvTile(c, p, tvTileSpec{id: "details", name: style.T(c, "item.details"), icon: "info", compact: true}) {
						a.closePlayer(p, true)
						a.open(card)
					}
				})
			})
		})
		if p.playback == nil || !a.isAdmin(p.server) {
			return
		}
		ui.Column(c).Width(360).Shrink(0).Gap(16).Padding(0, 0, 0, 32).BorderWidth(0, 0, 0, 1).BorderColor(white.Alpha(0.1)).Children(func() {
			fact := func(label, value string) {
				ui.Column(c.Key(key("fact", label))).Gap(2).Children(func() {
					style.Text(ui.Text(c, label), style.Type(c).Footnote).FontWeight(600).TextColor(white.Alpha(0.55))
					style.Text(ui.Text(c, value), style.Type(c).Callout).TextColor(white)
				})
			}
			fact(style.T(c, "player.method"), playMethod(c, p.playback))
			if s := p.source(); s != nil {
				fact(style.T(c, "player.source"), sourceFacts(s))
			}
		})
	})
}

// tvEpisodesPanel builds the episodes tab: the series' seasons, and the
// episodes of the one chosen, the one playing marked.
func (a *App) tvEpisodesPanel(c *ui.Context, p *player) {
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
			names[n] = cmpOr(e.GetSeasonName(), style.T(c, "player.season", "number", n))
		}
	}
	if len(seasons) > 1 {
		a.tvRow(c, p, "seasons", func() {
			for _, n := range seasons {
				// Focus on a season shows its episodes.
				if a.tvTile(c, p, tvTileSpec{id: key("season", n), name: names[n], checked: n == t.season, compact: true}) {
					t.season = n
				}
				if t.inPanel && t.panelAt == len(t.tiles)-1 {
					t.season = n
				}
			}
		})
	}
	a.tvRow(c, p, key("episodes", t.season), func() {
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
				detail = runtime(c, time.Duration(ec.GetRuntimeMs())*time.Millisecond)
			}
			progress := float32(0)
			badge := ""
			switch {
			case playing:
				badge = style.T(c, "player.playing")
			case ec.GetPlayed():
				progress = 1
			case ec.HasProgress():
				progress = ec.GetProgress()
			}
			art := func() {
				if bitmap := a.opts.Images.Get(ec.GetThumb().GetUrl(), tvCardWidth, scale); bitmap != nil {
					ui.Image(c, bitmap).Fill().Fit(ui.Cover)
				} else {
					ui.Box(c).Fill().Center().Children(func() {
						ui.Icon(c, style.Icon("shows", false)).Size(40, 40).TextColor(ui.RGBA(255, 255, 255, 0.3))
					})
				}
			}
			if a.tvCard(c, p, e.GetId(), title, detail, badge, playing, progress, art) && !playing {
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
func (a *App) tvChaptersPanel(c *ui.Context, p *player) {
	chapters := p.source().GetChapters()
	current := -1
	for i, ch := range chapters {
		if time.Duration(ch.GetStartMs())*time.Millisecond <= p.state.Position+500*time.Millisecond {
			current = i
		}
	}
	a.tvRow(c, p, "chapters", func() {
		for i, ch := range chapters {
			at := time.Duration(ch.GetStartMs()) * time.Millisecond
			name := cmpOr(ch.GetName(), clock(at))
			art := func() { a.trickplayFrame(c, p, at, tvCardWidth) }
			if a.tvCard(c, p, key("chapter", i), name, clock(at), "", i == current, 0, art) {
				a.seekTo(p, at, true)
				a.tell(c, p, "seekForward", name)
			}
		}
	})
}

// tvSubtitlesPanel builds the subtitles tab: off and the tracks, and the
// offset of those shown.
func (a *App) tvSubtitlesPanel(c *ui.Context, p *player) {
	current := p.playback.GetSubtitleStreamIndex()
	if !p.playback.HasSubtitleStreamIndex() {
		current = -1
	}
	label := style.T(c, "player.subtitles")
	a.tvRow(c, p, "subtitles", func() {
		off := style.T(c, "player.subtitlesOff")
		if a.tvTile(c, p, tvTileSpec{id: "sub-off", name: off, checked: current < 0, check: true}) && current >= 0 {
			a.tell(c, p, "subtitles", label+" · "+off)
			a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetSubtitleStreamIndex(-1) })
		}
		for _, s := range p.playback.GetSubtitles() {
			name := trackName(c, s.GetTitle(), s.GetLanguage(), s.GetStreamIndex())
			checked := s.GetStreamIndex() == current
			if a.tvTile(c, p, tvTileSpec{id: key("sub", s.GetStreamIndex()), name: name, details: subtitleDetails(c, s), checked: checked, check: true}) && !checked {
				index := s.GetStreamIndex()
				a.tell(c, p, "subtitles", label+" · "+name)
				a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetSubtitleStreamIndex(index) })
			}
		}
	})
	a.tvSecondary(c, p)
	if current < 0 {
		return
	}
	a.tvOffset(c, p, "sub", style.T(c, "player.subtitleOffset"), p.state.SubtitleDelay, func(d time.Duration) {
		p.state.SubtitleDelay = d
		a.setVideo(p, "sub-delay", strconv.FormatFloat(d.Seconds(), 'f', 3, 64))
	})
	for _, s := range p.playback.GetSubtitles() {
		if s.GetStreamIndex() == current {
			a.tvSubtitleStyle(c, p, s)
		}
	}
}

// tvSecondary builds the secondary subtitle's group: none and the other
// text subtitles, chosen without restarting the playback.
func (a *App) tvSecondary(c *ui.Context, p *player) {
	tracks := secondaryTracks(p.playback)
	if len(tracks) == 0 {
		return
	}
	shown := shownSecondary(p.playback)
	label := style.T(c, "player.secondarySubtitle")
	title := label
	if primaryBilingual(p.playback) {
		title += " · " + style.T(c, "player.secondaryBilingual")
	}
	a.tvGroup(c, p, title, func() {
		a.tvRow(c, p, "secondary", func() {
			none := style.T(c, "player.secondaryNone")
			if a.tvTile(c, p, tvTileSpec{id: "secondary-none", name: none, checked: shown < 0, check: true, compact: true}) && shown >= 0 {
				a.tell(c, p, "subtitles", label+" · "+none)
				a.pickSecondary(p, -1)
			}
			for _, s := range tracks {
				name := trackName(c, s.GetTitle(), s.GetLanguage(), s.GetStreamIndex())
				on := s.GetStreamIndex() == shown
				if a.tvTile(c, p, tvTileSpec{id: key("secondary", s.GetStreamIndex()), name: name, details: subtitleDetails(c, s), checked: on, check: true, compact: true}) && !on {
					a.tell(c, p, "subtitles", label+" · "+name)
					a.pickSecondary(p, s.GetStreamIndex())
				}
			}
		})
	})
}

// tvSubtitleStyle builds the groups of the subtitles' look: their size,
// and an SSA one's styles giving way.
func (a *App) tvSubtitleStyle(c *ui.Context, p *player, track *capiv1.SubtitleTrack) {
	l := a.subtitleLookOf(p.server)
	a.tvGroup(c, p, style.T(c, "subtitleStyle.size")+": "+percentOf(float64(l.size)), func() {
		a.tvRow(c, p, "look-size", func() {
			if a.tvTile(c, p, tvTileSpec{id: "look-smaller", name: style.T(c, "subtitleStyle.smaller"), compact: true}) && l.size > 0.5 {
				a.changeSubtitleLook(l.stepped(-0.1))
			}
			if a.tvTile(c, p, tvTileSpec{id: "look-larger", name: style.T(c, "subtitleStyle.larger"), compact: true}) && l.size < 2 {
				a.changeSubtitleLook(l.stepped(0.1))
			}
		})
	})
	if f := strings.ToLower(track.GetFormat()); f == "ass" || f == "ssa" {
		a.tvGroup(c, p, style.T(c, "subtitleStyle.assOverride"), func() {
			a.tvRow(c, p, "look-ass", func() {
				for _, o := range assOverrides {
					on := l.ass == o.value
					if a.tvTile(c, p, tvTileSpec{id: key("look-ass", int32(o.value)), name: style.T(c, o.key), checked: on, check: true, compact: true}) && !on {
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
func (a *App) tvOffset(c *ui.Context, p *player, id, title string, offset time.Duration, set func(time.Duration)) {
	a.tvGroup(c, p, title, func() {
		a.tvRow(c, p, key("offset", id), func() {
			if a.tvTile(c, p, tvTileSpec{id: key(id, "earlier"), name: style.T(c, "player.offsetEarlier"), compact: true}) {
				set((offset - 100*time.Millisecond).Round(time.Millisecond))
			}
			tvValue(c, fmt.Sprintf("%+.1f s", offset.Seconds()))
			if a.tvTile(c, p, tvTileSpec{id: key(id, "later"), name: style.T(c, "player.offsetLater"), compact: true}) {
				set((offset + 100*time.Millisecond).Round(time.Millisecond))
			}
			if offset != 0 && a.tvTile(c, p, tvTileSpec{id: key(id, "reset"), name: style.T(c, "player.offsetReset"), compact: true}) {
				set(0)
			}
		})
	})
}

// tvAudioPanel builds the audio tab: the tracks, the volume and muting,
// the offset of the sound, and the device it plays to.
func (a *App) tvAudioPanel(c *ui.Context, p *player) {
	label := style.T(c, "player.audio")
	if audio := p.source().GetAudio(); len(audio) > 0 {
		a.tvRow(c, p, "audio", func() {
			for _, s := range audio {
				name := trackName(c, s.GetTitle(), s.GetLanguage(), s.GetIndex())
				checked := p.playback.HasAudioStreamIndex() && s.GetIndex() == p.playback.GetAudioStreamIndex()
				if a.tvTile(c, p, tvTileSpec{id: key("audio", s.GetIndex()), name: name, details: audioDetails(s), checked: checked, check: true}) && !checked {
					index := s.GetIndex()
					a.tell(c, p, "audio", label+" · "+name)
					a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetAudioStreamIndex(index) })
				}
			}
		})
	}
	a.tvGroup(c, p, style.T(c, "player.volume"), func() {
		a.tvRow(c, p, "volume", func() {
			icon := "mute"
			if p.state.Muted {
				icon = ""
			}
			if a.tvTile(c, p, tvTileSpec{id: "mute", name: style.T(c, "player.mute"), icon: icon, checked: p.state.Muted, check: true, compact: true}) {
				a.toggleMute(c.Now(), p)
			}
			if a.tvTile(c, p, tvTileSpec{id: "volume-down", name: "−", label: style.T(c, "player.volumeDown"), compact: true}) {
				a.changeVolume(c.Now(), p, -10)
			}
			level := p.volume
			if p.state.Muted {
				level = 0
			}
			tvValue(c, strconv.Itoa(level)+"%")
			if a.tvTile(c, p, tvTileSpec{id: "volume-up", name: "+", label: style.T(c, "player.volumeUp"), compact: true}) {
				a.changeVolume(c.Now(), p, 10)
			}
		})
	})
	a.tvOffset(c, p, "audio", style.T(c, "player.audioOffset"), p.state.AudioDelay, func(d time.Duration) {
		p.state.AudioDelay = d
		a.prefs.AudioDelay = d.Seconds()
		a.setVideo(p, "audio-delay", strconv.FormatFloat(d.Seconds(), 'f', 3, 64))
	})
	devices := p.state.AudioDevices
	if len(devices) < 2 {
		return
	}
	title := style.T(c, "player.audioDevice")
	a.tvGroup(c, p, title, func() {
		a.tvRow(c, p, "outputs", func() {
			current := cmpOr(p.state.AudioDevice, "auto")
			for _, d := range devices {
				name := d.Description
				if d.Name == "auto" {
					name = style.T(c, "player.audioDeviceSystem")
				}
				name = cmpOr(name, d.Name)
				checked := d.Name == current
				if a.tvTile(c, p, tvTileSpec{id: key("output", d.Name), name: name, checked: checked, check: true, compact: true}) && !checked {
					a.tell(c, p, "audio", title+" · "+name)
					a.chooseOutput(p, d.Name)
				}
			}
		})
	})
}

// tvMorePanel builds the more tab: the next episode and playing the next
// automatically; full screen and the assistant.
func (a *App) tvMorePanel(c *ui.Context, p *player) {
	episode := p.details.value.GetCard().GetKind() == capiv1.CardKind_CARD_KIND_EPISODE
	if len(p.next) > 0 || episode {
		a.tvGroup(c, p, style.T(c, "player.playback"), func() {
			a.tvRow(c, p, "playback", func() {
				if len(p.next) > 0 && a.tvTile(c, p, tvTileSpec{id: "next", name: style.T(c, "player.nextEpisode"), icon: "next", compact: true}) {
					a.playNext(p)
					return
				}
				if episode {
					on := a.autoplayNext()
					state := style.T(c, "player.off")
					if on {
						state = style.T(c, "player.on")
					}
					if a.tvTile(c, p, tvTileSpec{id: "autoplay", name: style.T(c, "settings.autoplayNext"), details: state, checked: on, check: true, compact: true}) {
						a.prefs.NoAutoplayNext = on
						a.savePreferences()
					}
				}
			})
		})
	}
	a.tvGroup(c, p, style.T(c, "player.display"), func() {
		a.tvRow(c, p, "display", func() {
			full := a.isFullScreen(p)
			icon := "fullScreen"
			if full {
				icon = ""
			}
			if a.tvTile(c, p, tvTileSpec{id: "full-screen", name: style.T(c, "player.fullScreen"), icon: icon, checked: full, check: true, compact: true}) {
				a.toggleFullScreen(p)
			}
			if a.assistantOn(c) && a.tvTile(c, p, tvTileSpec{id: "assistant", name: style.T(c, "assistant.title"), icon: "microphone", compact: true}) {
				a.startAssistant(p.win, c.Locale())
			}
		})
	})
}

// noticeOpacity returns how opaque notice n shows now, which it shows for
// total, fading out at its end, and whether it shows.
func noticeOpacity(c *ui.Context, n playerNotice, total time.Duration) (float32, bool) {
	since := c.Now().Sub(n.at)
	if n.at.IsZero() || since >= total {
		return 0, false
	}
	if fade := since - (total - noticeFade); fade > 0 {
		c.After(16 * time.Millisecond)
		return 1 - float32(fade)/float32(noticeFade), true
	}
	c.After(total - noticeFade - since)
	return 1, true
}

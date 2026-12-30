package app

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"google.golang.org/protobuf/proto"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/mpv"
	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// Video plays media into a native view of the window: libmpv's, made by
// Options.NewVideo.
type Video interface {
	// View returns the view the video shows in, for ui.NativeVideo; nil for none.
	View() ui.NativeVideoView
	// Load plays url from start, replacing what played.
	Load(url string, start time.Duration) error
	// Command runs a command of mpv's.
	Command(args ...string) error
	// Set sets a property of mpv's.
	Set(name, value string) error
	// Close stops the video and frees it, off the main thread.
	Close()
}

// Window is a window of the player's, made by Options.NewWindow.
type Window interface {
	Close()
	Focus()
	SetTitle(title string)
	ToggleFullScreen()
	IsFullScreen() bool
	// ContentSize and SetContentSize are the size of what the window
	// shows, and Position and SetPosition where its frame is, in DIPs.
	ContentSize() (width, height int)
	SetContentSize(width, height int)
	Position() (x, y int)
	SetPosition(x, y int)
}

// quality is a quality offered, as the web UI's, with the bitrate it
// allows.
type quality struct {
	key     string
	bitrate int64
}

// localAuto is the bitrate Auto allows from a server on the local
// network, where the internet's limits do not hold.
const localAuto = 100_000_000

// qualities are the qualities, in the order they are offered.
var qualities = []quality{
	{"original", 200_000_000},
	{"auto", 40_000_000},
	{"1080p", 10_000_000},
	{"720p", 4_000_000},
	{"480p", 1_500_000},
}

var speeds = []float64{0.5, 0.75, 1, 1.25, 1.5, 1.75, 2}

// controlsTimeout is how long the controls show without input during
// playback.
const controlsTimeout = 3 * time.Second

// player is a playback and its screen.
type player struct {
	server, item string
	// next are the episodes that follow, played in a row.
	next []*capiv1.Card
	// options are what the next Play asks.
	options *capiv1.PlaybackOptions
	details task[*capiv1.Details]
	video   Video
	// secondary is the secondary subtitle shown under the primary.
	secondary secondarySub
	// playback is the server's session, once it answers.
	playback *capiv1.Playback
	// starting counts the Play calls, of which the latest answer wins.
	starting int
	err      error
	state    mpv.State
	// loading tells that a file loads until its first frame shows, which
	// mpv's count of restarts passing loaded tells.
	loading bool
	loaded  int
	// selected tells that the playback's streams were selected in mpv.
	selected bool
	// input is when the user last moved the pointer or pressed a key.
	input   time.Time
	pointer [2]float32
	// scrub is the scrubber's value, in seconds, and scrubbing tells that
	// the pointer holds it, its seeks to keyframes until it lets go.
	scrub        float64
	scrubbing    bool
	scrubHovered bool
	scrubX       float32
	scrubWidth   float32
	// reported is when the position was last sent to the core.
	reported time.Time
	release  func()
	// win is the window the player shows in, nil for the app's, and title
	// the title it was given.
	win   Window
	title string
	// hidden tells that the TV mode's back or play hid the controller,
	// until a key is pressed or the pointer moves (docs/tv.md §7).
	hidden bool
	// tv is what the TV mode's controller keeps.
	tv tvPlayerState
	// volume is mpv's, from 0 to 100, which the assistant, the slider,
	// the keys and the wheel set; volumeValue is the slider's.
	volume      int
	volumeValue float64
	// following is the episode after p's beyond its season, looked up
	// when next has none.
	following task[*capiv1.Card]
	// wheelAt is when the wheel or trackpad last turned, wheelSeek tells
	// that its gesture seeks, else it sets the volume, and wheelTarget is
	// where it seeks to.
	wheelAt     time.Time
	wheelSeek   bool
	wheelTarget time.Duration
	// notice is what the player tells a moment over the picture.
	notice playerNotice
	// fitted is the size of the picture the window was fitted to.
	fitted [2]int64
	// menu is the menu of the controller's row that is open.
	menu rowMenu
	// seek is the seek the picture waits for.
	seek playerSeek
	// subPos is where mpv places the subtitles, in percent of the height.
	subPos int
	// barHeight is the bottom controller bar's laid-out height, kept across
	// rebuilds so liftSubtitles does not dip to 100 while rebuilding.
	barHeight   float32
	tvBarHeight float32
	// recovered tells that the video was loaded again after it failed.
	recovered bool
	// swallow tells that a press outside a menu closed it, which the
	// picture then ignores.
	swallow bool
}

// rowMenu is a menu of the controller's row, as the Mac app's.
type rowMenu int

const (
	menuNone rowMenu = iota
	menuSpeed
	menuSubtitles
	menuAudio
	menuQuality
	menuInfo
)

// playerSeek is a seek the picture waits for, as the web UI's: for a beat
// nothing changes, so that one within what is buffered does not flash, and
// after it the old frame hides behind the activity indicator until mpv
// starts again at the new time. The timeline shows target meanwhile.
type playerSeek struct {
	pending bool
	// at is when the seek began, restarts mpv's count of restarts then.
	at       time.Time
	target   time.Duration
	restarts int
}

// seekBeat is how long a seek shows the old frame.
const seekBeat = 200 * time.Millisecond

// playerNotice is what the player tells a moment over the picture, as the
// volume, the speed or where the wheel seeks to: an icon, a text and a
// level from 0 to 1, none when negative.
type playerNotice struct {
	icon, text string
	level      float64
	at         time.Time
}

// noticeTime is how long a notice shows, and noticeFade how long of that
// it fades out.
const noticeTime, noticeFade = 1500 * time.Millisecond, 500 * time.Millisecond

// thumbWidth is the width of the timeline's thumbnails, in DIPs.
const thumbWidth = 200

// playerOf returns the player showing in win, nil for the app's window.
func (a *App) playerOf(win Window) *player {
	for _, p := range a.players {
		if p.win == win {
			return p
		}
	}
	return nil
}

// playing reports whether p still plays.
func (a *App) playing(p *player) bool { return slices.Contains(a.players, p) }

// play plays an item of server, with options when not nil, followed by
// the episodes of next: in a window of the player's, a new one for each
// video when the preferences ask, else in place of what plays. In the TV
// mode it plays in the app's window, which a remote stays in.
func (a *App) play(server, item string, options *capiv1.PlaybackOptions, next ...*capiv1.Card) {
	windows := a.opts.NewWindow != nil && !a.prefs.TV
	var win Window
	if !windows || !a.prefs.PlayerWindows {
		for _, p := range slices.Clone(a.players) {
			if windows && p.win != nil && win == nil {
				win = p.win
				a.endPlayer(p, true)
				continue
			}
			a.closePlayer(p, true)
		}
	}
	if windows && win == nil {
		var w Window
		w = a.opts.NewWindow(func() { a.playerWindowView(w) }, func() { a.windowClosed(w) })
		win = w
	}
	a.playIn(win, server, item, options, next...)
}

// playIn plays an item of server in win, the app's window when nil.
func (a *App) playIn(win Window, server, item string, options *capiv1.PlaybackOptions, next ...*capiv1.Card) {
	if options == nil {
		options = &capiv1.PlaybackOptions{}
	}
	p := &player{server: server, item: item, next: next, options: options, win: win, volume: 100, secondary: secondarySub{index: -1}}
	if a.prefs.Volume != nil {
		p.volume = *a.prefs.Volume
	}
	a.players = append(a.players, p)
	if win != nil {
		win.Focus()
	}
	if a.opts.NewVideo != nil {
		p.video, p.err = a.opts.NewVideo(win, func(s mpv.State) { a.videoChanged(p, s) })
	}
	if p.video != nil {
		a.styleSubtitles(p)
		if _, ok := a.subtitleLooks[server]; !ok {
			a.loadSubtitleLook(server)
		}
		// The sound as the last video left it.
		if p.volume != 100 {
			a.setVideo(p, "volume", strconv.Itoa(p.volume))
		}
		if a.prefs.AudioDevice != "" {
			a.setVideo(p, "audio-device", a.prefs.AudioDevice)
		}
		if a.prefs.AudioDelay != 0 {
			a.setVideo(p, "audio-delay", strconv.FormatFloat(a.prefs.AudioDelay, 'f', 3, 64))
		}
	}
	if a.opts.KeepAwake != nil {
		p.release = a.opts.KeepAwake("Playing")
	}
	a.startPlayback(p)
}

// startPlayback asks the server how to play p's item with its options.
func (a *App) startPlayback(p *player) {
	p.starting++
	n := p.starting
	options := proto.CloneOf(p.options)
	options.SetMaxBitrate(a.bitrate(p.server))
	caps, err := proto.Marshal(capabilities(options.GetMaxBitrate()))
	if err != nil {
		p.err = err
		return
	}
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{Play: capiv1.Play_builder{
			ServerId: p.server, ItemId: p.item, Capabilities: caps, Options: options,
		}.Build()}.Build())
		a.opts.Update(func() {
			if err != nil {
				if a.playing(p) && p.starting == n {
					p.err = err
				}
				return
			}
			pb := m.GetPlayback()
			if !a.playing(p) || p.starting != n {
				a.stopSession(pb, true, p.state.Position)
				return
			}
			p.playback, p.selected = pb, false
			// The file loaded anew drops the secondary subtitle's script.
			a.removeSecondary(p)
			p.secondary.index, p.secondary.cues = -1, nil
			if p.video == nil {
				return
			}
			p.err = nil
			start := time.Duration(options.GetStartPositionMs()) * time.Millisecond
			if pb.HasStartPositionMs() {
				start = time.Duration(pb.GetStartPositionMs()) * time.Millisecond
			}
			if a.musicMV != nil && p.details.value != nil {
				switch p.details.value.GetCard().GetKind() {
				case capiv1.CardKind_CARD_KIND_TRACK:
					a.musicMV.Surface = MusicSurfaceAudio
				case capiv1.CardKind_CARD_KIND_MUSIC_VIDEO:
					a.musicMV.Surface = MusicSurfaceMV
				}
			}
			if err := a.loadVideo(p, pb.GetUrl(), start); err != nil {
				p.err = err
			}
		})
	}()
}

// loadVideo loads url into p's video from start, loading until its first
// frame shows.
func (a *App) loadVideo(p *player, url string, start time.Duration) error {
	if err := p.video.Load(url, start); err != nil {
		return err
	}
	p.loading, p.loaded = true, p.state.Restarts
	return nil
}

// restart plays p again where it is, with other streams or another
// quality.
func (a *App) restart(p *player, change func(o *capiv1.PlaybackOptions)) {
	if p.playback != nil {
		p.options.SetMediaSourceId(p.playback.GetMediaSourceId())
		p.options.SetSecondarySubtitleStreamIndex(shownSecondary(p.playback))
		a.stopSession(p.playback, true, p.state.Position)
		p.playback = nil
	}
	p.options.SetStartPositionMs(p.state.Position.Milliseconds())
	change(p.options)
	a.startPlayback(p)
}

// stopSession ends a playback's session, where it is unless played to the
// end.
func (a *App) stopSession(pb *capiv1.Playback, stopped bool, at time.Duration) {
	stop := capiv1.StopPlayback_builder{Session: pb.GetSession()}
	if stopped {
		stop.PositionMs = new(at.Milliseconds())
	}
	go func() {
		if _, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{StopPlayback: stop.Build()}.Build()); err != nil {
			slog.ErrorContext(a.ctx, "stop the playback", "error", err)
		}
		a.opts.Update(func() { a.generation++ })
	}()
}

// closePlayer leaves player p, ending its session where it is when
// stopped, else as played to the end, and closes its window.
func (a *App) closePlayer(p *player, stopped bool) {
	a.endPlayer(p, stopped)
	if p.win != nil {
		p.win.Close()
	}
}

// windowClosed ends the player of win, which closed.
func (a *App) windowClosed(win Window) {
	if p := a.playerOf(win); p != nil && win != nil {
		a.endPlayer(p, true)
	}
}

// endPlayer ends player p, as closePlayer does, but leaves its window.
func (a *App) endPlayer(p *player, stopped bool) {
	if !a.playing(p) {
		return
	}
	a.players = slices.DeleteFunc(a.players, func(q *player) bool { return q == p })
	if p.playback != nil {
		a.stopSession(p.playback, stopped, p.state.Position)
	}
	a.removeSecondary(p)
	if p.release != nil {
		p.release()
	}
	if p.video != nil {
		go p.video.Close()
	}
	// The volume, which the next video takes.
	a.savePreferences()
}

// videoChanged takes the video's state, from its goroutine; the position
// alone redraws four times a second.
func (a *App) videoChanged(p *player, s mpv.State) {
	a.opts.Update(func() {
		if !a.playing(p) {
			return
		}
		prev := p.state
		p.state = s
		if p.loading && (s.Restarts > p.loaded || s.Err != nil) {
			p.loading = false
		}
		if p.seek.pending {
			if s.Restarts > p.seek.restarts || !s.Loaded || s.Err != nil {
				p.seek = playerSeek{}
			} else {
				p.state.Position = p.seek.target
			}
		}
		a.playerStateChanged(p, prev)
	})
}

// playerStateChanged acts on a change of p's video from prev.
func (a *App) playerStateChanged(p *player, prev mpv.State) {
	s := p.state
	if s.Err != nil && prev.Err == nil {
		// As the web UI rebuilds its pipeline after a media error, the
		// video loads once more where it was, decoded in software, as when
		// a hardware decoder fails on HEVC.
		if !p.recovered && p.playback != nil && p.video != nil && prev.Loaded {
			p.recovered, p.selected = true, false
			slog.WarnContext(a.ctx, "the video failed; load it again", "error", s.Err)
			a.setVideo(p, "hwdec", "no")
			if err := a.loadVideo(p, p.playback.GetUrl(), prev.Position); err == nil {
				return
			}
		}
		p.err = s.Err
	}
	if p.playback == nil {
		return
	}
	if s.Loaded && !prev.Loaded {
		a.addSubtitles(p)
		a.loadSecondary(p)
	}
	a.selectSecondary(p)
	if s.Loaded && !p.selected && p.video != nil {
		a.selectStreams(p)
	}
	if s.Width > 0 && s.Height > 0 && [2]int64{s.Width, s.Height} != p.fitted {
		a.fitWindow(p)
	}
	if s.Loaded && (time.Since(p.reported) >= time.Second || s.Paused != prev.Paused) {
		p.reported = time.Now()
		update := capiv1.UpdatePlayback_builder{Session: p.playback.GetSession(), PositionMs: s.Position.Milliseconds(), Paused: s.Paused}.Build()
		go func() {
			if _, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{UpdatePlayback: update}.Build()); err != nil {
				slog.WarnContext(a.ctx, "report the playback", "error", err)
			}
		}()
	}
	if s.Paused != prev.Paused {
		// The controller shows a while from the next frame.
		p.input = time.Time{}
	}
	if s.Ended && !prev.Ended {
		if len(p.next) > 0 && a.autoplayNext() && !p.tv.upNextDismissed {
			a.playNext(p)
		} else {
			a.closePlayer(p, false)
		}
	}
}

// playNext plays the episode after p's in its place, in its window.
func (a *App) playNext(p *player) {
	stopped := !p.state.Ended
	a.endPlayer(p, stopped)
	a.playIn(p.win, p.next[0].GetServerId(), p.next[0].GetItemId(), nil, p.next[1:]...)
}

// addSubtitles adds the playback's subtitles delivered as files of their
// own, selecting the one chosen.
func (a *App) addSubtitles(p *player) {
	for _, s := range p.playback.GetSubtitles() {
		if s.GetUrl() == "" {
			continue
		}
		flag := "auto"
		if s.GetStreamIndex() == p.playback.GetSubtitleStreamIndex() {
			flag = "select"
		}
		if err := p.video.Command("sub-add", s.GetUrl(), flag, subtitleName(s), s.GetLanguage()); err != nil {
			slog.WarnContext(a.ctx, "add a subtitle", "error", err)
		}
	}
}

// selectStreams selects the audio and subtitles the server chose, by
// their indexes in the file when it plays as it is.
func (a *App) selectStreams(p *player) {
	pb := p.playback
	direct := pb.GetKind() == capiv1.PlayKind_PLAY_KIND_UNSPECIFIED
	if direct && pb.HasAudioStreamIndex() {
		if t, ok := findTrack(p.state.Tracks, "audio", int64(pb.GetAudioStreamIndex()), ""); ok {
			_ = p.video.Set("aid", strconv.FormatInt(t.ID, 10))
		}
	}
	if !pb.HasSubtitleStreamIndex() {
		p.selected = true
		return
	}
	index := pb.GetSubtitleStreamIndex()
	if index < 0 {
		_ = p.video.Set("sid", "no")
		p.selected = true
		return
	}
	var url string
	for _, s := range pb.GetSubtitles() {
		if s.GetStreamIndex() == index {
			url = s.GetUrl()
		}
	}
	switch {
	case url != "":
		// sub-add selected it once it loaded.
		if _, ok := findTrack(p.state.Tracks, "sub", -1, url); !ok {
			return
		}
	case direct:
		if t, ok := findTrack(p.state.Tracks, "sub", int64(index), ""); ok {
			_ = p.video.Set("sid", strconv.FormatInt(t.ID, 10))
		}
	default:
		// HLS carries the one chosen, or burns it in.
		if t, ok := findTrack(p.state.Tracks, "sub", -2, ""); ok {
			_ = p.video.Set("sid", strconv.FormatInt(t.ID, 10))
		}
	}
	p.selected = true
}

// findTrack finds a track of kind: by its URL when external is not
// empty, by its index in the file when index is not -2, else the first.
func findTrack(tracks []mpv.Track, kind string, index int64, external string) (mpv.Track, bool) {
	i := slices.IndexFunc(tracks, func(t mpv.Track) bool {
		switch {
		case t.Type != kind:
			return false
		case external != "":
			return t.External == external
		case index != -2:
			return t.External == "" && t.Index == index
		}
		return true
	})
	if i < 0 {
		return mpv.Track{}, false
	}
	return tracks[i], true
}

// quality returns the quality the user chose.
func (a *App) quality() quality {
	for _, q := range qualities {
		if q.key == a.prefs.Quality {
			return q
		}
	}
	return qualities[1]
}

// bitrate returns the bitrate the quality chosen allows from a server:
// Auto allows more from one on the local network.
func (a *App) bitrate(server string) int64 {
	q := a.quality()
	if q.key != "auto" {
		return q.bitrate
	}
	i := slices.IndexFunc(a.servers, func(s *capiv1.ServerRecord) bool { return s.GetId() == server })
	if i >= 0 && a.servers[i].GetLocal() {
		return localAuto
	}
	return q.bitrate
}

// clock formats d as "1:02:03" or "2:03".
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d / time.Second)
	if h := s / 3600; h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// languageName names a language code in the app's language.
func languageName(code string) string {
	c := ui.Current()
	if code == "" || code == "und" {
		return ""
	}
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	// No namer speaks a language display does not know.
	namer := display.Tags(language.Make(c.Locale()))
	if namer == nil {
		namer = display.Tags(language.English)
	}
	if name := namer.Name(tag); name != "" {
		return name
	}
	return code
}

// trackName names a track by its language, then its title, else by its
// index: a title that only names the language, as "English", is left out,
// so that two tracks titled Forced read apart by their languages.
func trackName(title, lang string, index int32) string {
	name := languageName(lang)
	title = strings.TrimSpace(title)
	english := ""
	if tag, err := language.Parse(lang); err == nil && lang != "und" {
		english = display.Tags(language.English).Name(tag)
	}
	if strings.EqualFold(title, name) || strings.EqualFold(title, english) {
		title = ""
	}
	var parts []string
	for _, p := range []string{name, title} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("#%d", index)
	}
	return strings.Join(parts, " · ")
}

// subtitleDetails returns a subtitle's format and flags, and the translator
// of a translation, in the UI's language.
func subtitleDetails(s *capiv1.SubtitleTrack) string {
	details := []string{strings.ToUpper(s.GetFormat())}
	if s.GetForced() {
		details = append(details, style.T("subtitles.forced"))
	}
	if t := s.GetTranslator(); t != "" {
		details = append(details, style.T("player.translatedBy", "translator", t))
	}
	return strings.Join(details, " · ")
}

func subtitleName(s *capiv1.SubtitleTrack) string {
	return cmpOr(s.GetTitle(), s.GetLanguage(), fmt.Sprintf("#%d", s.GetStreamIndex()))
}

func cmpOr(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// playerKeys handles the player's keys, as the Mac app's: space and k
// play and pause, left and right and j and l seek, up and down set the
// volume and m mutes, [ and ] change the speed and \ resets it, s saves a
// screenshot in the Pictures folder, f enters full screen; Escape closes
// the menu, then leaves full screen, then the player.
func (a *App) playerKeys(p *player) {
	// The assistant's panel over the player takes the keys.
	if a.assistant.open && a.assistant.win == p.win {
		return
	}
	if style.TV() {
		a.tvPlayerKeys(p)
		return
	}
	bind := func(fn func(), keys ...ui.Key) {
		for _, k := range keys {
			ui.Shortcut(0, k, func() {
				p.input, p.hidden = ui.Current().Now(), false
				fn()
				a.dirty()
			})
		}
	}
	bind(func() {
		switch {
		case p.menu != menuNone:
			p.menu = menuNone
		case a.isFullScreen(p):
			a.toggleFullScreen(p)
		default:
			a.closePlayer(p, true)
		}
	}, ui.KeyEscape)
	bind(func() { a.togglePause(p) }, ui.KeySpace, ui.KeyK)
	bind(func() { a.seekBy(p, -10*time.Second) }, ui.KeyLeft, ui.KeyJ)
	bind(func() { a.seekBy(p, 10*time.Second) }, ui.KeyRight, ui.KeyL)
	bind(func() { a.toggleFullScreen(p) }, ui.KeyF)
	bind(func() { a.toggleMute(ui.Current().Now(), p) }, ui.KeyM)
	bind(func() { a.changeVolume(ui.Current().Now(), p, 5) }, ui.KeyUp)
	bind(func() { a.changeVolume(ui.Current().Now(), p, -5) }, ui.KeyDown)
	bind(func() { a.stepSpeed(ui.Current().Now(), p, -1) }, ui.KeyBracketLeft)
	bind(func() { a.stepSpeed(ui.Current().Now(), p, 1) }, ui.KeyBracketRight)
	bind(func() { a.stepSpeed(ui.Current().Now(), p, 0) }, ui.KeyBackslash)
	bind(func() { a.screenshot(p) }, ui.KeyS)
}

// changeVolume changes p's volume by d and tells it.
func (a *App) changeVolume(now time.Time, p *player, d int) {
	level := p.volume
	if p.state.Muted {
		level = 0
		a.setVideo(p, "mute", "no")
		p.state.Muted = false
	}
	a.setVolume(p, level+d)
	volumeNotice(now, p)
}

// toggleMute mutes p or restores its sound, and tells it.
func (a *App) toggleMute(now time.Time, p *player) {
	p.state.Muted = !p.state.Muted
	a.setVideo(p, "mute", yesNo(p.state.Muted))
	volumeNotice(now, p)
}

func volumeNotice(now time.Time, p *player) {
	level := p.volume
	icon := "volume"
	if p.state.Muted || level == 0 {
		level, icon = 0, "mute"
	}
	p.notice = playerNotice{icon: icon, text: strconv.Itoa(level) + "%", level: float64(level) / 100, at: now}
}

// stepSpeed sets p's speed to the next of speeds up or down, by step's
// sign, or back to normal when step is 0, and tells it.
func (a *App) stepSpeed(now time.Time, p *player, step int) {
	speed := 1.0
	if step != 0 {
		i := slices.Index(speeds, p.state.Speed)
		if i < 0 {
			i = slices.Index(speeds, 1.0)
		}
		speed = speeds[min(max(i+step, 0), len(speeds)-1)]
	}
	p.state.Speed = speed
	label := strconv.FormatFloat(speed, 'f', -1, 64)
	a.setVideo(p, "speed", label)
	p.notice = playerNotice{icon: "speed", text: label + "×", level: -1, at: now}
}

// screenshot saves the picture, without the subtitles, as a PNG in the
// Pictures folder, named after what plays and where, and tells it.
func (a *App) screenshot(p *player) {
	c := ui.Current()
	home, err := os.UserHomeDir()
	if err != nil || p.video == nil {
		return
	}
	dir := filepath.Join(home, "Pictures")
	title := cmpOr(headerTitle(p.details.value), "Mavio")
	base := strings.NewReplacer("/", "-", ":", ".").Replace(title + " " + clock(p.state.Position))
	path := filepath.Join(dir, base+".png")
	for n := 2; ; n++ {
		if _, err := os.Stat(path); err != nil {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s %d.png", base, n))
	}
	if err := p.video.Command("screenshot-to-file", path, "video"); err != nil {
		p.notice = playerNotice{icon: "error", text: err.Error(), level: -1, at: c.Now()}
		return
	}
	p.notice = playerNotice{icon: "photos", text: style.T("player.screenshotSaved"), level: -1, at: c.Now()}
}

// playerScrolled takes a turn of the wheel or trackpad over the picture,
// or over the controller when bar: across seeks and up and down set the
// volume, the axis held for the gesture, as the Mac app's; over the
// controller up and down seek too. MyGo tells not a gesture's phases, so
// one ends as the turns pause.
func (a *App) playerScrolled(p *player, ev ui.ScrollEvent, bar bool) {
	now := ui.Current().Now()
	p.input, p.hidden = now, false
	// Fingers to the right and up, with the system's natural scrolling.
	right, up := -float64(ev.DX), float64(ev.DY)
	if right == 0 && up == 0 {
		return
	}
	gesture := now.Sub(p.wheelAt) < 300*time.Millisecond
	p.wheelAt = now
	if !gesture {
		p.wheelSeek = bar || math.Abs(right) > math.Abs(up)
		p.wheelTarget = p.state.Position
	}
	// A wheel turns by lines of 40 DIPs: 5 seconds or 5% a line.
	perSecond, perLevel := 0.25, 0.5
	if !ev.Precise {
		perSecond, perLevel = 5.0/40, 5.0/40
	}
	if !p.wheelSeek {
		a.changeVolume(now, p, int(math.Round(up*perLevel)))
		return
	}
	delta := right
	if bar && math.Abs(up) > math.Abs(right) {
		delta = up
	}
	at := p.wheelTarget + seconds(delta*perSecond)
	at = max(at, 0)
	if p.state.Duration > 0 {
		at = min(at, p.state.Duration)
	}
	p.wheelTarget = at
	a.seekTo(p, at, true)
	icon := "seekForward"
	if delta < 0 {
		icon = "seekBack"
	}
	level := -1.0
	if p.state.Duration > 0 {
		level = at.Seconds() / p.state.Duration.Seconds()
	}
	p.notice = playerNotice{icon: icon, text: clock(at) + " / " + clock(p.state.Duration), level: level, at: now}
}

// playerMinWidth and playerMinHeight are the least size of a window of
// the player's.
const playerMinWidth, playerMinHeight = 480, 270

// fitWindow fits p's window to the aspect of its picture, keeping its area
// and its center, unless it is in full screen; MyGo cannot lock the
// window to the aspect as it is resized.
func (a *App) fitWindow(p *player) {
	s := p.state
	p.fitted = [2]int64{s.Width, s.Height}
	if p.win == nil || p.win.IsFullScreen() {
		return
	}
	w, h := p.win.ContentSize()
	if w <= 0 || h <= 0 {
		return
	}
	aspect := float64(s.Width) / float64(s.Height)
	tw := math.Sqrt(float64(w*h) * aspect)
	th := tw / aspect
	grow := max(1, playerMinWidth/tw, playerMinHeight/th)
	nw, nh := int(math.Round(tw*grow)), int(math.Round(th*grow))
	if nw == w && nh == h {
		return
	}
	x, y := p.win.Position()
	p.win.SetPosition(x+(w-nw)/2, y+(h-nh)/2)
	p.win.SetContentSize(nw, nh)
}

// controlsShown reports whether the controller shows at now: while the
// TV mode's tabs or a menu are open or the item cannot play, and, unless
// hidden, while it is paused or loading and for a while after the last
// input.
func (p *player) controlsShown(now time.Time) bool {
	return p.tv.tab != tabNone || p.tv.scrub != nil || p.menu != menuNone || p.err != nil ||
		!p.hidden && (p.state.Paused || !p.state.Loaded || now.Sub(p.input) < controlsTimeout)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func (a *App) setVideo(p *player, name, value string) {
	if p.video == nil {
		return
	}
	if err := p.video.Set(name, value); err != nil {
		slog.WarnContext(a.ctx, "set the video", "name", name, "error", err)
	}
}

func (a *App) togglePause(p *player) { a.setVideo(p, "pause", yesNo(!p.state.Paused)) }

func (a *App) seekBy(p *player, d time.Duration) {
	a.seekTo(p, p.state.Position+d, true)
}

// seekTo seeks to at; exactly unless dragging the scrubber.
func (a *App) seekTo(p *player, at time.Duration, exact bool) {
	if p.video == nil {
		return
	}
	at = max(0, at)
	if p.state.Duration > 0 {
		at = min(at, p.state.Duration)
	}
	mode := "absolute+exact"
	if !exact {
		mode = "absolute+keyframes"
	} else if p.state.Loaded {
		// A seek while the old frame hides keeps it hidden.
		if !p.seek.pending {
			p.seek = playerSeek{pending: true, restarts: p.state.Restarts}
		}
		p.seek.target = at
	}
	p.state.Position = at
	if err := p.video.Command("seek", strconv.FormatFloat(at.Seconds(), 'f', 3, 64), mode); err != nil {
		slog.WarnContext(a.ctx, "seek", "error", err)
	}
}

// toggleFullScreen enters or leaves full screen in p's window.
func (a *App) toggleFullScreen(p *player) {
	switch {
	case p.win != nil:
		p.win.ToggleFullScreen()
	case a.opts.ToggleFullScreen != nil:
		a.opts.ToggleFullScreen()
	}
}

// isFullScreen reports whether p's window is in full screen.
func (a *App) isFullScreen(p *player) bool {
	if p.win != nil {
		return p.win.IsFullScreen()
	}
	return a.opts.IsFullScreen != nil && a.opts.IsFullScreen()
}

// playerWindowView builds a window of the player's: the player showing in
// it, titled after what it plays.
func (a *App) playerWindowView(win Window) {
	c := ui.Current()
	c.SetTheme(style.Theme(true, false))
	a.windowKeys()
	ui.Dynamic(func() {
		prev := viewApp
		viewApp = a
		defer func() { viewApp = prev }()
		_ = a.rev.Get()
		_ = c.Size().Get()
		style.SetLocale(c.Locale())
		p := a.playerOf(win)
		if win == nil || p == nil {
			ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Background(mygostyle.RGB(0, 0, 0))).DragWindow()
			return
		}
		if title := headerTitle(p.details.value); title != "" && title != p.title {
			p.title = title
			win.SetTitle(title)
		}
		a.playerView(p)
		a.assistantPanel(win)
	})
}

// playerView builds player p: the video under the on-screen controller
// (docs/clients.md §6.5).
func (a *App) playerView(p *player) {
	c := ui.Current()
	a.playerKeys(p)
	if !a.playing(p) {
		return
	}
	tv := style.TV()
	load(a, &p.details, key("details", p.server, p.item), func(ctx context.Context) (*capiv1.Details, error) {
		return a.getDetails(ctx, p.server, p.item)
	})
	a.followingEpisode(p)
	now := c.Now()
	if p.input.IsZero() {
		// The controller shows as the player opens, and as it pauses or
		// plays on.
		p.input = now
	}
	idle := now.Sub(p.input)
	shown := p.controlsShown(now)
	if shown && idle < controlsTimeout {
		// Hidden then, until the pointer moves or a key is pressed.
		afterDirty(c, controlsTimeout-idle)
	}
	black := mygostyle.RGB(0, 0, 0)
	root := ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Background(black))
	root.OnPointerMove(func(x, y float32) {
		if x != p.pointer[0] || y != p.pointer[1] {
			now := ui.Current().Now()
			wasShown := p.controlsShown(now)
			p.pointer = [2]float32{x, y}
			p.input, p.hidden = now, false
			if !wasShown {
				a.dirty()
			}
		}
	})
	root.Children(func() {
		if p.video != nil && p.video.View() != nil {
			ui.NativeVideo(p.video.View()).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0))
		}
		surface := ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)).DragWindow()
		if !shown && !tv {
			// The pointer hides with the controller.
			surface.Style(mygostyle.Cursor(mygostyle.CursorNone))
		}
		if !tv {
			surface.OnScroll(func(ev ui.ScrollEvent) bool {
				a.playerScrolled(p, ev, false)
				a.dirty()
				return true
			})
		}
		if tv && p.tv.tab == tabNone {
			// Focus outside the tabs and the panel is on an element of its
			// own, which shows it nowhere and leaves select to the keys.
			sink := ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Width(1), mygostyle.Height(1)).PassThrough(true).Focusable().FocusRing(false)
			if !sink.Focused() {
				sink.Focus()
			}
		}
		surface.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks >= 2 {
				a.toggleFullScreen(p)
				a.dirty()
			}
		}).OnClick(a.act(func() {
			if p.swallow {
				p.swallow = false
				return
			}
			if p.tv.tab != tabNone {
				p.tv.tab, p.tv.inPanel = tabNone, false
			} else {
				a.togglePause(p)
			}
		}))
		// After a seek's beat the old frame hides, the subtitles drawn on
		// it too, behind the activity indicator.
		hiding := false
		if p.seek.pending {
			if p.seek.at.IsZero() {
				p.seek.at = now
			}
			if since := now.Sub(p.seek.at); since >= seekBeat {
				hiding = true
			} else {
				afterDirty(c, seekBeat-since)
			}
		}
		if hiding {
			ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(black)).PassThrough(true)
		}
		pal := a.playerPaletteOf(p)
		if (p.playback == nil || p.loading) && p.err == nil || p.state.Buffering && !p.seek.pending || hiding {
			ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).PassThrough(true).Children(func() {
				ui.Spinner().Style(mygostyle.Width(48), mygostyle.Height(48), mygostyle.TextColor(pal.spinner))
			})
		}
		// Keyed, the controls keep their state, as their fade and the
		// bottom bar's height, as the activity indicator before them comes
		// and goes.
		if tv {
			a.liftSubtitles(p, a.tvController(p, shown))
		} else {
			controls := ui.Box().Key("controls").Style(
				mygostyle.Position(mygostyle.Absolute),
				mygostyle.Top(0),
				mygostyle.Left(0),
				mygostyle.Right(0),
				mygostyle.Bottom(0),
				mygostyle.Opacity(boolf(shown)),
			).PassThrough(true)
			lift := float32(0)
			if shown {
				controls.Children(func() {
					a.playerTopBar(p)
					// The subtitles 8 DIPs above the controls.
					lift = a.playerBottomBar(p) + 8
				})
			}
			a.liftSubtitles(p, lift)
			if opacity, ok := noticeOpacity(p.notice, noticeTime); ok {
				playerNoticeView(p.notice, pal).Style(mygostyle.Opacity(opacity))
			}
		}
		if p.err != nil {
			a.playerError(p)
		}
	})
}

// playerNoticeView builds a notice at the picture's top leading corner, as
// the web UI's and the Mac app's: its icon and text, and its level as a
// bar after them.
func playerNoticeView(n playerNotice, pal playerPalette) ui.Element {
	return ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(80), mygostyle.Left(20), mygostyle.Padding(8, 16, 8, 14), mygostyle.Gap(12), mygostyle.Radius(10), mygostyle.Align(mygostyle.Center), mygostyle.Background(pal.glass), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.glassBorder)).PassThrough(true).Children(func() {
		ui.Icon(style.Icon(n.icon, true)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(pal.inkSecondary))
		style.Text(ui.Text(n.text), style.Type().Headline).Style(mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkPrimary), mygostyle.SingleLine(true))
		if n.level >= 0 {
			level := float32(min(n.level, 1))
			ui.Box().Style(mygostyle.Width(100), mygostyle.Height(6)).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(r, pal.trackBg, 3)
				pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * level, H: r.H}, pal.trackPlayed, 3)
			})
		}
	})
}

// liftSubtitles places the subtitles above the controller while it shows,
// lift DIPs from the bottom, and back where they were as it hides, as the
// web UI's. mpv's place of 100 % keeps the look's margin under them.
func (a *App) liftSubtitles(p *player, lift float32) {
	c := ui.Current()
	_, h := windowSize(c)
	pos := 100
	if lift > 0 && h > 0 {
		margin := a.subtitleLookOf(p.server).margin
		pos = int(math.Round(100 * (1 - float64(max(lift-h*margin, 0)/h))))
	}
	if pos != cmp.Or(p.subPos, 100) {
		p.subPos = pos
		a.setVideo(p, "sub-pos", strconv.Itoa(pos))
	}
}

// followingEpisode looks up the episode after p's beyond its season when
// no episode is to follow, as the web UI does: the series' episodes in
// order of their seasons and numbers, and the one after p's.
func (a *App) followingEpisode(p *player) {
	card := p.details.value.GetCard()
	if len(p.next) > 0 || card.GetKind() != capiv1.CardKind_CARD_KIND_EPISODE {
		return
	}
	t := load(a, &p.following, key("following", p.server, p.item), func(ctx context.Context) (*capiv1.Card, error) {
		items := a.itemService(p.server)
		it, err := items.GetItem(ctx, libraryv1.GetItemRequest_builder{Id: &p.item}.Build())
		if err != nil {
			return nil, err
		}
		series := it.GetItem().GetSeriesId()
		if series == "" {
			return nil, nil
		}
		res, err := items.ListItems(ctx, libraryv1.ListItemsRequest_builder{
			ParentId: &series, Recursive: new(true), Kinds: []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_EPISODE},
		}.Build())
		if err != nil {
			return nil, err
		}
		episodes := slices.SortedStableFunc(slices.Values(res.GetItems()), func(x, y *libraryv1.Item) int {
			return cmp.Or(cmp.Compare(x.GetParentIndexNumber(), y.GetParentIndexNumber()), cmp.Compare(x.GetIndexNumber(), y.GetIndexNumber()))
		})
		i := slices.IndexFunc(episodes, func(e *libraryv1.Item) bool { return e.GetId() == p.item })
		if i < 0 || i+1 >= len(episodes) {
			return nil, nil
		}
		e := episodes[i+1]
		return capiv1.Card_builder{ServerId: p.server, ItemId: e.GetId(), Kind: capiv1.CardKind_CARD_KIND_EPISODE, Title: e.GetName()}.Build(), nil
	})
	if t.value != nil {
		p.next = []*capiv1.Card{t.value}
	}
}

func boolf(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// playerButton builds a round button of the controller.
func playerButton(pal playerPalette, icon, label string, fill, active bool, size float32) ui.Element {
	attrs := []mygostyle.Attr{
		mygostyle.Width(size),
		mygostyle.Height(size),
		mygostyle.Radius(size / 2),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
		mygostyle.Hover(mygostyle.Background(pal.tileHover)),
		mygostyle.Pressed(mygostyle.Opacity(0.8)),
	}
	if active {
		attrs = append(attrs, mygostyle.Background(pal.selectedSurface))
	}
	b := ui.ButtonBase().Style(attrs...).Label(label).Tooltip(label)
	iconSize := float32(22)
	if size > 44 {
		iconSize = 30
	}
	b.Children(func() {
		ui.Icon(style.Icon(icon, fill)).Style(mygostyle.Width(iconSize), mygostyle.Height(iconSize), mygostyle.TextColor(pal.inkPrimary))
	})
	return b
}

// playerTopBar builds the title and, in the app's window, the way back;
// a window of the player's closes as windows do. It drags the window.
func (a *App) playerTopBar(p *player) {
	pal := a.playerPaletteOf(p)
	card := p.details.value.GetCard()
	bar := ui.Row().Style(
		mygostyle.Position(mygostyle.Absolute),
		mygostyle.Top(0),
		mygostyle.Left(0),
		mygostyle.Right(0),
		mygostyle.Gap(12),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Padding(28, 20, 48),
		ui.GradientFill(ui.LinearGradient{Angle: 180, From: pal.scrimBottom.Alpha(0.8), To: mygostyle.RGBA(0, 0, 0, 0)}),
	).DragWindow()

	bar.Children(func() {
		if p.win == nil {
			playerButton(pal, "back", style.T("player.back"), false, false, 44).OnClick(a.act(func() {
				a.closePlayer(p, true)
			}))
		}
		ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Grow(1)).Children(func() {
			if card.GetKind() == capiv1.CardKind_CARD_KIND_EPISODE && card.GetSubtitle() != "" {
				style.Text(ui.Text(card.GetSubtitle()), style.Type().Footnote).Style(mygostyle.TextColor(pal.inkSecondary), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.SingleLine(true))
			}
			style.Text(ui.Text(headerTitle(p.details.value)), style.Type().Title3).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.inkPrimary), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.SingleLine(true))
		})
	})
}

// playerBottomBar builds the scrubber and the controls under it, and
// returns how high above the bottom they reach, the subtitles' place over
// them.
func (a *App) playerBottomBar(p *player) float32 {
	c := ui.Current()
	pal := a.playerPaletteOf(p)
	total := p.state.Duration
	if total == 0 {
		total = time.Duration(p.details.value.GetCard().GetRuntimeMs()) * time.Millisecond
	}
	// The gradient reaches over the picture, high above the controls.
	const fade = 64
	bar := ui.Column().Style(
		mygostyle.Position(mygostyle.Absolute),
		mygostyle.Left(0),
		mygostyle.Right(0),
		mygostyle.Bottom(0),
		mygostyle.Gap(8),
		mygostyle.Padding(fade, 20, 16),
		ui.GradientFill(ui.LinearGradient{Angle: 0, Stops: []ui.GradientStop{
			{At: 0, Color: pal.scrimBottom}, {At: 0.5, Color: pal.scrimMid}, {At: 1, Color: mygostyle.RGBA(0, 0, 0, 0)},
		}}),
	)
	bar.OnScroll(func(ev ui.ScrollEvent) bool {
		a.playerScrolled(p, ev, true)
		a.dirty()
		return true
	})
	bar.Children(func() {
		// The time played and the time left on either side of the
		// scrubber, as the Mac app's.
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			times := func(s string) {
				style.Text(ui.Text(s), style.Type().Footnote).Style(mygostyle.TextColor(pal.inkSecondary), mygostyle.FontFeatures("tnum"), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.SingleLine(true))
			}
			times(clock(p.state.Position))
			ui.Box().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() { a.scrubber(p, total) })
			times("-" + clock(max(total-p.state.Position, 0)))
		})
		// As the Mac app's: playing and the sound on the leading side,
		// the menus and the window on the trailing one, with no buttons
		// seeking back and forward.
		ui.Row().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Children(func() {
			label, icon := style.T("player.pause"), "pause"
			if p.state.Paused {
				label, icon = style.T("player.play"), "play"
			}
			playerButton(pal, icon, label, true, false, 48).OnClick(a.act(func() {
				a.togglePause(p)
			}))
			label, icon = style.T("player.mute"), "volume"
			if p.state.Muted {
				label, icon = style.T("player.unmute"), "mute"
			}
			playerButton(pal, icon, label, false, false, 44).OnClick(a.act(func() {
				a.toggleMute(c.Now(), p)
			}))
			a.volumeSlider(p)
			if len(p.next) > 0 {
				playerButton(pal, "next", style.T("player.nextEpisode"), true, false, 44).OnClick(a.act(func() {
					a.playNext(p)
				}))
			}
			ui.Spacer()
			if a.assistantOn() {
				b := playerButton(pal, "microphone", style.T("assistant.title"), a.assistant.open, false, 44)
				if a.voiceOn() {
					a.voicePress(b, "player-button", p.win)
				} else {
					b.OnClick(a.act(func() { a.openAssistant(p.win) }))
				}
			}
			a.rowMenu(p, menuSpeed, "speed", false, style.T("player.speed"), func(close func()) { a.speedMenu(p, close) })
			if len(p.playback.GetSubtitles()) > 0 {
				on := p.playback.GetSubtitleStreamIndex() >= 0
				a.rowMenu(p, menuSubtitles, "subtitles", on, style.T("player.subtitles"), func(close func()) { a.subtitlesMenu(p, close) })
			}
			a.rowMenu(p, menuAudio, "audio", false, style.T("player.audio"), func(close func()) { a.audioMenu(p, close) })
			a.rowMenu(p, menuQuality, "quality", false, style.T("player.quality"), func(close func()) { a.qualityMenu(p, close) })
			if p.playback != nil {
				a.rowMenu(p, menuInfo, "info", false, style.T("player.info"), func(func()) { a.infoMenu(p) })
			}
			icon = "fullScreen"
			if a.isFullScreen(p) {
				icon = "exitFullScreen"
			}
			playerButton(pal, icon, style.T("player.fullScreen"), false, false, 44).OnClick(a.act(func() {
				a.toggleFullScreen(p)
			}))
		})
	})
	bar.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.H > fade {
			p.barHeight = r.H
			a.liftSubtitles(p, r.H-fade+8)
		}
	})
	if h := bar.LayoutBounds().H; h > fade {
		p.barHeight = h
	}
	if p.barHeight > fade {
		return p.barHeight - fade
	}
	return 0
}

// volumeSlider builds the slider of the volume beside the mute button.
func (a *App) volumeSlider(p *player) {
	pal := a.playerPaletteOf(p)
	p.volumeValue = float64(p.volume)
	if p.state.Muted {
		p.volumeValue = 0
	}
	volSig := bindSignal(&p.volumeValue, func(val float64) {
		if p.state.Muted {
			p.state.Muted = false
			a.setVideo(p, "mute", "no")
		}
		a.setVolume(p, int(math.Round(val)))
		a.dirty()
	})
	hovered, held := false, false
	v := ui.SliderBase(volSig, 0, 100).Style(mygostyle.Width(96), mygostyle.Height(20), mygostyle.Padding(0, 6)).Label(style.T("player.volume"))
	v.OnHover(func(in bool) { hovered = in; v.Repaint() })
	v.OnPress(func(down bool) { held = down; v.Repaint() })
	v.Draw(func(pt *ui.Painter, r ui.Rect) {
		h := float32(4)
		x0, w := r.X+6, r.W-12
		y := r.Y + (r.H-h)/2
		at := w * float32(volSig.Peek()/100)
		pt.Fill(ui.Rect{X: x0, Y: y, W: w, H: h}, pal.trackBg, h/2)
		pt.Fill(ui.Rect{X: x0, Y: y, W: at, H: h}, pal.trackPlayed, h/2)
		if hovered || held {
			pt.Fill(ui.Rect{X: x0 + at - 6, Y: r.Y + r.H/2 - 6, W: 12, H: 12}, pal.scrubberThumb, 6)
		}
	})
}

// scrubber builds the timeline: a slim bar that thickens under the
// pointer, marked where the chapters start, and over the time under the
// pointer, as the Mac app's, its thumbnail, its chapter and the time.
func (a *App) scrubber(p *player, total time.Duration) {
	pal := a.playerPaletteOf(p)
	hi := max(total.Seconds(), 1)
	chapters := p.source().GetChapters()
	if !p.scrubbing {
		p.scrub = min(p.state.Position.Seconds(), hi)
	}
	ui.Box().Style(mygostyle.Width(mygostyle.Fill)).Children(func() {
		scrubSig := bindSignal(&p.scrub, func(val float64) {
			a.seekTo(p, time.Duration(val*float64(time.Second)), !p.scrubbing)
			if !p.scrubbing {
				a.dirty()
			}
		})
		hovered := ui.NewSignal(p.scrubHovered)
		pointerX := ui.NewSignal(p.scrubX)
		s := ui.SliderBase(scrubSig, 0, hi).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(20), mygostyle.Padding(0, 8)).Label(style.T("player.position"))
		s.OnHover(func(in bool) { p.scrubHovered = in; hovered.Set(in); s.Repaint() })
		s.OnPointerMove(func(x, _ float32) {
			p.scrubX = x
			pointerX.Set(x)
			p.input, p.hidden = ui.Current().Now(), false
		})
		s.OnPress(func(down bool) {
			if down {
				p.scrubbing = true
			} else if p.scrubbing {
				p.scrubbing = false
				a.seekTo(p, time.Duration(p.scrub*float64(time.Second)), true)
				a.dirty()
			}
			s.Repaint()
		})
		s.Draw(func(pt *ui.Painter, r ui.Rect) {
			if r.W > 16 {
				p.scrubWidth = r.W
			}
			active := hovered.Peek() || p.scrubbing
			h := float32(4)
			if active {
				h = 6
			}
			// The track is inset by half the knob, so that the knob stays
			// within the bar at either end.
			x0, w := r.X+8, r.W-16
			y := r.Y + (r.H-h)/2
			at := w * float32(scrubSig.Peek()/hi)
			// A gap of 2 DIPs where each chapter after the first starts,
			// cut out of one rounded track and its fill alike.
			cuts := []float32{x0}
			for _, ch := range chapters {
				if sec := float64(ch.GetStartMs()) / 1000; sec > 0 && sec < hi {
					x := x0 + w*float32(sec/hi)
					cuts = append(cuts, x-1, x+1)
				}
			}
			cuts = append(cuts, x0+w)
			pt.Clip(ui.Rect{X: x0, Y: y, W: w, H: h}, h/2, func() {
				for i := 0; i+1 < len(cuts); i += 2 {
					from, to := cuts[i], cuts[i+1]
					pt.Fill(ui.Rect{X: from, Y: y, W: to - from, H: h}, pal.trackBg, 0)
					if fill := min(to, x0+at); fill > from {
						pt.Fill(ui.Rect{X: from, Y: y, W: fill - from, H: h}, pal.trackPlayed, 0)
					}
				}
			})
			if active {
				pt.Fill(ui.Rect{X: x0 + at - 8, Y: r.Y + r.H/2 - 8, W: 16, H: 16}, mygostyle.RGBA(0, 0, 0, 0.45), 8)
				pt.Fill(ui.Rect{X: x0 + at - 6, Y: r.Y + r.H/2 - 6, W: 12, H: 12}, pal.scrubberThumb, 6)
			}
		})
		ui.Show(func() bool { return (hovered.Get() || p.scrubbing) && total > 0 }, func() {
			ui.Dynamic(func() {
				width := s.LayoutBounds().W
				if width <= 16 {
					width = p.scrubWidth
				}
				if width <= 16 {
					return
				}
				x := pointerX.Get()
				if p.scrubbing {
					x = 8 + (width-16)*float32(scrubSig.Get()/hi)
				}
				at := time.Duration(min(max(float64((x-8)/(width-16)), 0), 1) * hi * float64(time.Second))
				left := min(max(x-thumbWidth/2, 0), width-thumbWidth)
				ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Bottom(24), mygostyle.Left(left), mygostyle.Width(thumbWidth), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).PassThrough(true).Children(func() {
					a.trickplayThumbnail(p, at)
					if name := chapterAt(chapters, at); name != "" {
						style.Text(ui.Text(name), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(pal.inkPrimary), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.SingleLine(true), mygostyle.MaxWidth(thumbWidth))
					}
					style.Text(ui.Text(clock(at)), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(pal.inkPrimary), ui.TextShadow(0, 2, 8, pal.shadowColor), mygostyle.SingleLine(true))
				})
			})
		})
	})
}

// chapterAt names the chapter playing at, empty for none.
func chapterAt(chapters []*capiv1.Chapter, at time.Duration) string {
	name := ""
	for _, ch := range chapters {
		if time.Duration(ch.GetStartMs())*time.Millisecond > at {
			break
		}
		name = ch.GetName()
	}
	return name
}

// chooseTrickplay returns the sheets whose thumbnails are at least wide
// pixels wide, the narrowest of those, else the widest; nil for none.
func chooseTrickplay(sheets []*capiv1.Trickplay, wide int32) *capiv1.Trickplay {
	var at, widest *capiv1.Trickplay
	for _, t := range sheets {
		if t.GetWidth() >= wide && (at == nil || t.GetWidth() < at.GetWidth()) {
			at = t
		}
		if widest == nil || t.GetWidth() > widest.GetWidth() {
			widest = t
		}
	}
	if at != nil {
		return at
	}
	return widest
}

// trickplayThumbnail builds the thumbnail of p's video at, cut from its
// sheet; nothing without sheets, and an empty frame while one loads.
func (a *App) trickplayThumbnail(p *player, at time.Duration) {
	a.trickplayFrame(p, at, thumbWidth)
}

// trickplayFrame builds the thumbnail of p's video at, width wide, cut
// from its sheet, and returns its frame; nothing without sheets, which it
// reports, and an empty frame while one loads.
func (a *App) trickplayFrame(p *player, at time.Duration, width float32) (ui.Element, bool) {
	t := chooseTrickplay(p.details.value.GetTrickplay(), int32(float64(width)*scale))
	cols, rows, count, interval := t.GetColumns(), t.GetRows(), t.GetCount(), t.GetIntervalMs()
	if cols <= 0 || rows <= 0 || count <= 0 || interval <= 0 || t.GetWidth() <= 0 || t.GetHeight() <= 0 {
		return ui.Element{}, false
	}
	index := min(max(int32(at.Milliseconds()/interval), 0), count-1)
	per := cols * rows
	bitmap := a.opts.Images.Get(fmt.Sprintf("%s/%d.jpg", t.GetUrl(), index/per), 0, 0)
	height := width * float32(t.GetHeight()) / float32(t.GetWidth())
	pal := a.playerPaletteOf(p)
	box := ui.Box().Style(mygostyle.Width(width), mygostyle.Height(height), mygostyle.Radius(6), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(mygostyle.RGB(0, 0, 0)), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.badgeBorder))
	if bitmap == nil {
		return box, true
	}
	// The sheet's own size, should it have been scaled.
	bw, bh := bitmap.Size()
	tileW, tileH := float32(bw)/float32(cols), float32(bh)/float32(rows)
	if tileW <= 0 || tileH <= 0 {
		return box, true
	}
	k := width / tileW
	tile := index % per
	box.Children(func() {
		ui.Image(bitmap).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(-float32(tile%cols)*width), mygostyle.Top(-float32(tile/cols)*tileH*k), mygostyle.Width(float32(bw)*k), mygostyle.Height(float32(bh)*k))
	})
	return box, true
}

// source returns the source p plays, of its details.
func (p *player) source() *capiv1.Source {
	for _, s := range p.details.value.GetSources() {
		if s.GetServerId() == p.server && s.GetMediaSourceId() == p.playback.GetMediaSourceId() {
			return s
		}
	}
	return nil
}

// playMethod names how pb plays.
func playMethod(pb *capiv1.Playback) string {
	switch pb.GetKind() {
	case capiv1.PlayKind_PLAY_KIND_DIRECT_STREAM:
		return style.T("player.directStream")
	case capiv1.PlayKind_PLAY_KIND_TRANSCODE:
		return style.T("player.transcode")
	}
	return style.T("player.directPlay")
}

// sourceFacts tells a source's name and container.
func sourceFacts(s *capiv1.Source) string {
	var parts []string
	if s.GetName() != "" {
		parts = append(parts, s.GetName())
	}
	if s.GetContainer() != "" {
		parts = append(parts, strings.ToUpper(s.GetContainer()))
	}
	return strings.Join(parts, " · ")
}

// audioDetails tells an audio stream's codec and channels.
func audioDetails(s *capiv1.AudioStream) string {
	details := []string{strings.ToUpper(s.GetCodec())}
	switch ch := s.GetChannels(); ch {
	case 0:
	case 6:
		details = append(details, "5.1")
	case 8:
		details = append(details, "7.1")
	default:
		details = append(details, fmt.Sprintf("%d ch", ch))
	}
	return strings.Join(details, " · ")
}

// chooseOutput plays p's sound to the device named, which the next videos
// keep.
func (a *App) chooseOutput(p *player, name string) {
	a.prefs.AudioDevice = name
	if name == "auto" {
		a.prefs.AudioDevice = ""
	}
	a.savePreferences()
	a.setVideo(p, "audio-device", name)
}

// chooseQuality plays p again where it is in quality q, which the next
// videos keep.
func (a *App) chooseQuality(p *player, q quality) {
	a.prefs.Quality = q.key
	a.savePreferences()
	a.restart(p, func(*capiv1.PlaybackOptions) {})
}

// playerError builds why the item cannot play, with the way back.
func (a *App) playerError(p *player) {
	pal := a.playerPaletteOf(p)
	ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.7)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(12), mygostyle.Padding(24)).Children(func() {
		ui.Icon(style.Icon("error", false)).Style(mygostyle.Width(48), mygostyle.Height(48), mygostyle.TextColor(pal.inkSecondary))
		style.Text(ui.Text(errorMessage(p.err)), style.Type().Body).Style(mygostyle.TextColor(pal.inkPrimary), mygostyle.TextAlign(mygostyle.Center), mygostyle.MaxWidth(420))
		b := ui.ButtonBase().Style(
			mygostyle.Height(36),
			mygostyle.Padding(0, 16),
			mygostyle.Radius(10),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Justify(mygostyle.Center),
			mygostyle.Background(pal.selectedSurface),
			mygostyle.Hover(mygostyle.Background(pal.tileHover)),
		).Label(style.T("player.back"))
		b.Children(func() {
			style.Text(ui.Text(style.T("player.back")), style.Type().Headline).Style(mygostyle.TextColor(pal.inkPrimary))
		})
		b.OnClick(a.act(func() {
			a.closePlayer(p, true)
		}))
	})
}

// rowMenu builds a button of the controller's row opening a menu of
// frosted glass above it, centered on it, as the Mac app's; fill builds its
// items, and close closes it. The press outside that closes it does not go
// on to the picture.
func (a *App) rowMenu(p *player, which rowMenu, icon string, fill bool, label string, items func(close func())) {
	b := playerButton(a.playerPaletteOf(p), icon, label, fill, p.menu == which, 44).Key(key("rowmenu", int(which)))
	b.OnClick(a.act(func() {
		p.input = ui.Current().Now()
		if p.menu == which {
			p.menu = menuNone
		} else {
			p.menu = which
		}
	}))
	open := p.menu == which
	openSig := bindBoolChange(&open, func(v bool) {
		if !v && p.menu == which {
			p.menu, p.swallow = menuNone, true
			p.input = ui.Current().Now()
		}
	})
	ui.PopoverBase(b, openSig, func(panel ui.Element) {
		colors := style.Colors()
		shadow := design.ElevationLevel3
		panel.Style(
			mygostyle.Width(288),
			mygostyle.Radius(12),
			mygostyle.Align(mygostyle.Stretch),
			mygostyle.Shadow(mygostyle.BoxShadow{X: shadow.X, Y: shadow.Y, Blur: shadow.Blur, Spread: shadow.Spread, Color: style.Color(shadow.Color)}),
		).Material(glass.Blur{Radius: 64})
		// The tint goes on a column of its own over the blur, as an
		// element's background takes the place of its material.
		ui.Column().Style(mygostyle.Radius(12), mygostyle.Background(style.Color(colors.SurfaceOverlay).Alpha(0.45)), mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border)), mygostyle.Padding(6), mygostyle.Align(mygostyle.Stretch)).Children(func() {
			items(a.act(func() {
				p.input = ui.Current().Now()
				p.menu = menuNone
			}))
		})
	}, ui.Placement{Side: ui.SideTop, Align: mygostyle.Center, Offset: 8, SwallowOutside: true})
}

// menuHeading builds a heading of a row's menu, lined up after the column
// of the checks.
func menuHeading(text string) {
	style.Text(ui.Text(text), style.Type().Caption).Style(mygostyle.TextColor(style.Color(style.Colors().TextSecondary)), mygostyle.Padding(6, 10, 4, 32), mygostyle.SingleLine(true))
}

// menuFact builds a line of a row's menu that tells, not does, as the
// Mac's disabled items.
func menuFact(text string) {
	style.Text(ui.Text(text), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().TextSecondary)), mygostyle.Padding(0, 10, 6, 32))
}

var menuChoiceClicked = map[string]bool{}

// menuChoice builds an item of a row's menu, checked or not, its details
// after its name, and reports whether it was chosen; no item has an icon.
func menuChoice(id, name, details string, checked, disabled bool) bool {
	colors := style.Colors()
	attrs := []mygostyle.Attr{
		mygostyle.MinHeight(28),
		mygostyle.Padding(4, 8),
		mygostyle.Gap(8),
		mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center),
	}
	if disabled {
		attrs = append(attrs, mygostyle.Opacity(0.5))
	} else {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
	}
	b := ui.ButtonBase().Key(id).Style(attrs...).Label(name).Disabled(disabled)
	b.Children(func() {
		ui.Box().Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true)).Children(func() {
			if checked {
				ui.Icon(style.Icon("check", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.AccentText)))
			}
		})
		ui.Row().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
			style.Text(ui.Text(name), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Shrink(1))
			if details != "" {
				style.Text(ui.Text(details), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.SingleLine(true), mygostyle.Shrink(1))
			}
		})
	})
	clicked := menuChoiceClicked[id]
	if clicked {
		delete(menuChoiceClicked, id)
	}
	dirty := currentDirty()
	b.OnClick(func() {
		if !disabled {
			menuChoiceClicked[id] = true
			dirty()
		}
	})
	return clicked
}

func (a *App) speedMenu(p *player, close func()) {
	menuHeading(style.T("player.speed"))
	for _, r := range speeds {
		label := strconv.FormatFloat(r, 'f', -1, 64)
		if menuChoice(key("speed", r), label+"×", "", r == p.state.Speed, false) {
			p.state.Speed = r
			a.setVideo(p, "speed", label)
			close()
		}
	}
}

func (a *App) subtitlesMenu(p *player, close func()) {
	current := p.playback.GetSubtitleStreamIndex()
	if !p.playback.HasSubtitleStreamIndex() {
		current = -1
	}
	menuHeading(style.T("player.subtitles"))
	if menuChoice(key("sub", -1), style.T("player.subtitlesOff"), "", current < 0, false) {
		close()
		if current >= 0 {
			a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetSubtitleStreamIndex(-1) })
		}
	}
	for _, s := range p.playback.GetSubtitles() {
		name := trackName(s.GetTitle(), s.GetLanguage(), s.GetStreamIndex())
		checked := s.GetStreamIndex() == current
		if menuChoice(key("sub", s.GetStreamIndex()), name, subtitleDetails(s), checked, false) {
			close()
			if !checked {
				index := s.GetStreamIndex()
				a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetSubtitleStreamIndex(index) })
			}
		}
	}
	a.secondaryItems(p, close)
	if current < 0 {
		return
	}
	menuSeparator()
	offsetItems("sub", style.T("player.subtitleOffset"), p.state.SubtitleDelay, func(d time.Duration) {
		p.state.SubtitleDelay = d
		a.setVideo(p, "sub-delay", strconv.FormatFloat(d.Seconds(), 'f', 3, 64))
	})
	for _, s := range p.playback.GetSubtitles() {
		if s.GetStreamIndex() == current {
			a.subtitleStyleItems(p, s)
		}
	}
}

// secondaryItems builds the secondary subtitle's items: none and the
// other text subtitles, chosen without restarting the playback.
func (a *App) secondaryItems(p *player, close func()) {
	tracks := secondaryTracks(p.playback)
	if len(tracks) == 0 {
		return
	}
	shown := shownSecondary(p.playback)
	menuSeparator()
	menuHeading(style.T("player.secondarySubtitle"))
	if primaryBilingual(p.playback) {
		menuFact(style.T("player.secondaryBilingual"))
	}
	if menuChoice(key("secondary", -1), style.T("player.secondaryNone"), "", shown < 0, false) {
		close()
		a.pickSecondary(p, -1)
	}
	for _, s := range tracks {
		name := trackName(s.GetTitle(), s.GetLanguage(), s.GetStreamIndex())
		if menuChoice(key("secondary", s.GetStreamIndex()), name, subtitleDetails(s), s.GetStreamIndex() == shown, false) {
			close()
			a.pickSecondary(p, s.GetStreamIndex())
		}
	}
}

// offsetItems builds an offset's heading, telling it, and the items moving
// it a tenth of a second earlier or later and back, which keep the menu
// open, as the web UI's.
func offsetItems(id, title string, offset time.Duration, set func(time.Duration)) {
	menuHeading(fmt.Sprintf("%s: %+.1f s", title, offset.Seconds()))
	if menuChoice(key("offset", id, -1), style.T("player.offsetEarlier"), "", false, false) {
		set((offset - 100*time.Millisecond).Round(time.Millisecond))
	}
	if menuChoice(key("offset", id, 1), style.T("player.offsetLater"), "", false, false) {
		set((offset + 100*time.Millisecond).Round(time.Millisecond))
	}
	if menuChoice(key("offset", id, 0), style.T("player.offsetReset"), "", false, offset == 0) {
		set(0)
	}
}

func (a *App) audioMenu(p *player, close func()) {
	menuHeading(style.T("player.audio"))
	for _, s := range p.source().GetAudio() {
		name := trackName(s.GetTitle(), s.GetLanguage(), s.GetIndex())
		checked := p.playback.HasAudioStreamIndex() && s.GetIndex() == p.playback.GetAudioStreamIndex()
		if menuChoice(key("audio", s.GetIndex()), name, audioDetails(s), checked, false) {
			close()
			if !checked {
				index := s.GetIndex()
				a.restart(p, func(o *capiv1.PlaybackOptions) { o.SetAudioStreamIndex(index) })
			}
		}
	}
	menuSeparator()
	offsetItems("audio", style.T("player.audioOffset"), p.state.AudioDelay, func(d time.Duration) {
		p.state.AudioDelay = d
		a.prefs.AudioDelay = d.Seconds()
		a.setVideo(p, "audio-delay", strconv.FormatFloat(d.Seconds(), 'f', 3, 64))
	})
	devices := p.state.AudioDevices
	if len(devices) < 2 {
		return
	}
	menuSeparator()
	menuHeading(style.T("player.audioDevice"))
	current := cmpOr(p.state.AudioDevice, "auto")
	for _, d := range devices {
		name := d.Description
		if d.Name == "auto" {
			name = style.T("player.audioDeviceSystem")
		}
		checked := d.Name == current
		if menuChoice(key("output", d.Name), cmpOr(name, d.Name), "", checked, false) {
			close()
			if !checked {
				a.chooseOutput(p, d.Name)
			}
		}
	}
}

func (a *App) qualityMenu(p *player, close func()) {
	menuHeading(style.T("player.quality"))
	for _, q := range qualities {
		checked := q.key == a.quality().key
		if menuChoice(key("quality", q.key), qualityName(q), "", checked, false) {
			close()
			if !checked {
				a.chooseQuality(p, q)
			}
		}
	}
}

func (a *App) infoMenu(p *player) {
	menuHeading(style.T("player.method"))
	menuFact(playMethod(p.playback))
	if s := p.source(); s != nil {
		menuHeading(style.T("player.source"))
		menuFact(sourceFacts(s))
	}
}

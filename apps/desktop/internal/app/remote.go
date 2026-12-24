package app

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/types/known/durationpb"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// remoteState is the state of the dialogs playing an item on another of
// the user's devices and controlling one.
type remoteState struct {
	open bool
	// session is the device controlled, empty while one is chosen to
	// play on.
	session  string
	sessions task[[]*sessionv1.Session]
	busy     bool
	err      error
	volume   float64
	// scrub is the position as the slider is dragged, in seconds.
	scrub     float64
	scrubbing bool
	text      string
	sent      bool
}

// playable reports whether a device plays an item of a kind by itself.
func playable(kind libraryv1.ItemKind) bool {
	switch kind {
	case libraryv1.ItemKind_ITEM_KIND_MOVIE, libraryv1.ItemKind_ITEM_KIND_EPISODE, libraryv1.ItemKind_ITEM_KIND_VIDEO,
		libraryv1.ItemKind_ITEM_KIND_MUSIC_VIDEO, libraryv1.ItemKind_ITEM_KIND_TRACK, libraryv1.ItemKind_ITEM_KIND_AUDIOBOOK:
		return true
	}
	return false
}

// deviceName returns a device's name, else its client's.
func deviceName(s *sessionv1.Session) string {
	return cmp.Or(s.GetDeviceName(), s.GetClient(), "—")
}

// remoteSessions loads the user's devices, again as they change.
func (a *App) remoteSessions(rs *remoteState, server string) *task[[]*sessionv1.Session] {
	return load(a, &rs.sessions, key("remote", server, a.generation, a.sessionsChanged), func(ctx context.Context) ([]*sessionv1.Session, error) {
		res, err := a.sessionService(server).ListSessions(ctx, &sessionv1.ListSessionsRequest{})
		return res.GetSessions(), err
	})
}

// sendCommand sends a device a command, then runs done when it went.
func (a *App) sendCommand(rs *remoteState, server, id string, cmd *sessionv1.Command, done func()) {
	rs.busy, rs.err = true, nil
	go func() {
		_, err := a.sessionService(server).SendCommand(a.ctx, sessionv1.SendCommandRequest_builder{SessionId: &id, Command: cmd}.Build())
		a.opts.Update(func() {
			rs.busy, rs.err = false, err
			if err == nil && done != nil {
				done()
			}
		})
	}()
}

// playOnDialog builds the dialog choosing one of the user's other online
// devices to play the item on, as the web UI's
// (apps/web/src/screens/remote.tsx), then controlling it.
func (a *App) playOnDialog(rs *remoteState, server string, it *libraryv1.Item) {
	if rs.session != "" {
		a.remoteDialog(rs, server)
		return
	}
	colors := style.Colors()
	sessions := a.remoteSessions(rs, server)
	ui.Dialog(bindBool(&rs.open), func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(440), mygostyle.MaxHeight(600), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(style.T("remote.playOnTitle", "name", it.GetName())), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			ui.ScrollView().Style(mygostyle.Grow(1), mygostyle.Shrink(1)).Children(func() {
				ui.Column().Style(mygostyle.Gap(2)).Children(func() {
					targets := 0
					for _, s := range sessions.value {
						if !s.GetOnline() || s.GetCurrent() {
							continue
						}
						targets++
						b := ui.ButtonBase().Key(s.GetId()).Style(mygostyle.MinHeight(48), mygostyle.Padding(6, 12), mygostyle.Gap(12), mygostyle.Radius(8), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill)))).Label(deviceName(s)).Disabled(rs.busy)
						if a.tvFocus(b, false) {
							b.Style(mygostyle.Background(style.Color(colors.Fill)))
						}
						icon := "devices"
						if s.GetPluginId() != "" {
							icon = "television"
						}
						detail := s.GetClient()
						if np := s.GetNowPlaying().GetItem(); np != nil {
							detail = style.T("remote.playing", "name", np.GetName())
						}
						b.Children(func() {
							ui.Icon(style.Icon(icon, false)).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.TextColor(style.Color(colors.TextSecondary)))
							ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
								style.Text(ui.Text(deviceName(s)), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
								style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
							})
						})
						b.OnClick(func() {
							play := sessionv1.Play_builder{ItemIds: []string{it.GetId()}}
							if u := it.GetUserData(); u.HasPosition() {
								play.StartPosition = u.GetPosition()
							}
							id := s.GetId()
							a.sendCommand(rs, server, id, sessionv1.Command_builder{Play: play.Build()}.Build(), func() { rs.session = id })
							a.dirty()
						})
					}
					if sessions.loaded && sessions.err == nil && targets == 0 {
						style.Text(ui.Text(style.T("remote.noDevices")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(0, 12))
					}
				})
			})
			if err := cmp.Or(rs.err, sessions.err); err != nil {
				style.Text(ui.Text(errorMessage(err)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(mygostyle.Justify(mygostyle.End)).Children(func() {
				secondaryButton("", style.T("action.cancel")).OnClick(func() {
					rs.open = false
					a.dirty()
				})
			})
		})
	})
}

// remoteDialog builds the control of a device: its playback, its volume,
// and a message to show on it.
func (a *App) remoteDialog(rs *remoteState, server string) {
	colors := style.Colors()
	sessions := a.remoteSessions(rs, server)
	var s *sessionv1.Session
	for _, x := range sessions.value {
		if x.GetId() == rs.session {
			s = x
		}
	}
	np := s.GetNowPlaying()
	it := np.GetItem()
	runtime := it.GetRuntime().AsDuration()
	position := np.GetPosition().AsDuration()
	state := func(cmd sessionv1.PlayStateCommand) {
		a.sendCommand(rs, server, rs.session, sessionv1.Command_builder{PlayState: sessionv1.PlayState_builder{Command: &cmd}.Build()}.Build(), nil)
	}
	seek := func(d time.Duration) {
		a.sendCommand(rs, server, rs.session, sessionv1.Command_builder{Seek: sessionv1.Seek_builder{Position: durationpb.New(max(d, 0))}.Build()}.Build(), nil)
	}
	title := style.T("remote.title")
	if s != nil {
		title = deviceName(s)
	}
	ui.Dialog(bindBool(&rs.open), func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(440), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			secondary := func(text string) {
				style.Text(ui.Text(text), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
			}
			switch {
			case s != nil && !s.GetOnline():
				secondary(style.T("remote.offline"))
			case s != nil && it == nil:
				secondary(style.T("remote.idle"))
			}
			if it != nil {
				ui.Column().Style(mygostyle.Gap(8)).Children(func() {
					ui.Column().Children(func() {
						style.Text(ui.Text(it.GetName()), style.Type().Headline).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
						if sub := cardSubtitle(a.cardOf(server, it)); sub != "" {
							style.Text(ui.Text(sub), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
						}
					})
					if runtime > 0 {
						hi := runtime.Seconds()
						if !rs.scrubbing {
							rs.scrub = min(position.Seconds(), hi)
						}
						scrubSig := ui.NewSignal(rs.scrub)
						ui.Watch(scrubSig.Get, func(v, _ float64) {
							rs.scrub = v
						})
						ui.Slider(scrubSig, 0, hi).Step(1).Label(style.T("remote.position")).
							OnDragging(func(d bool) {
								rs.scrubbing = d
								if !d {
									seek(time.Duration(rs.scrub * float64(time.Second)))
									a.dirty()
								}
							}).
							OnChange(func() {
								if !rs.scrubbing {
									seek(time.Duration(rs.scrub * float64(time.Second)))
									a.dirty()
								}
							})
						ui.Row().Style(mygostyle.Justify(mygostyle.SpaceBetween)).Children(func() {
							style.Text(ui.Text(func() string {
								return clock(time.Duration(scrubSig.Get() * float64(time.Second)))
							}), style.Type().Caption).Style(mygostyle.FontFeatures("tnum"), mygostyle.TextColor(style.Color(colors.TextSecondary)))
							style.Text(ui.Text(clock(runtime)), style.Type().Caption).Style(mygostyle.FontFeatures("tnum"), mygostyle.TextColor(style.Color(colors.TextSecondary)))
						})
					}
					ui.Row().Style(mygostyle.Gap(4), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
						a.remoteControl("previous", style.T("remote.previous"), false, func() {
							state(sessionv1.PlayStateCommand_PLAY_STATE_COMMAND_PREVIOUS)
						})
						a.remoteControl("seekBack", style.T("player.seekBack", "count", 10), false, func() {
							seek(position - 10*time.Second)
						})
						icon, label, cmd := "pause", style.T("player.pause"), sessionv1.PlayStateCommand_PLAY_STATE_COMMAND_PAUSE
						if np.GetPaused() {
							icon, label, cmd = "play", style.T("player.play"), sessionv1.PlayStateCommand_PLAY_STATE_COMMAND_UNPAUSE
						}
						a.remoteControl(icon, label, true, func() {
							state(cmd)
						})
						a.remoteControl("seekForward", style.T("player.seekForward", "count", 10), false, func() {
							seek(position + 10*time.Second)
						})
						a.remoteControl("next", style.T("remote.next"), false, func() {
							state(sessionv1.PlayStateCommand_PLAY_STATE_COMMAND_NEXT)
						})
					})
					ui.Row().Style(mygostyle.Justify(mygostyle.Center)).Children(func() {
						destructiveButton(style.T("remote.stop")).OnClick(func() {
							state(sessionv1.PlayStateCommand_PLAY_STATE_COMMAND_STOP)
							a.dirty()
						})
					})
				})
			}
			if s.GetOnline() {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					a.remoteControl("mute", style.T("player.mute"), false, func() {
						a.sendCommand(rs, server, rs.session, sessionv1.Command_builder{Volume: sessionv1.Volume_builder{Muted: new(true)}.Build()}.Build(), nil)
					})
					volSig := ui.NewSignal(rs.volume)
					ui.Watch(volSig.Get, func(v, _ float64) {
						rs.volume = v
					})
					volDragging := false
					sendVolume := func() {
						a.sendCommand(rs, server, rs.session, sessionv1.Command_builder{Volume: sessionv1.Volume_builder{Level: new(int32(rs.volume)), Muted: new(false)}.Build()}.Build(), nil)
						a.dirty()
					}
					ui.Slider(volSig, 0, 100).Step(1).Style(mygostyle.Grow(1)).Label(style.T("remote.volume")).
						OnDragging(func(d bool) {
							volDragging = d
							if !d {
								sendVolume()
							}
						}).
						OnChange(func() {
							if !volDragging {
								sendVolume()
							}
						})
					style.Text(ui.Text(func() string {
						return fmt.Sprint(int(volSig.Get()))
					}), style.Type().Footnote).Style(mygostyle.FontFeatures("tnum"), mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Width(32), mygostyle.TextAlign(mygostyle.End))
				})
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					textSig := bindString(&rs.text)
					sendMessage := func() {
						text := strings.TrimSpace(rs.text)
						if text == "" || len(text) > 1000 || rs.busy {
							return
						}
						a.sendCommand(rs, server, rs.session, sessionv1.Command_builder{Message: sessionv1.Message_builder{Text: &text}.Build()}.Build(), func() {
							rs.text, rs.sent = "", true
						})
						a.dirty()
					}
					ui.TextInput(textSig).Placeholder(style.T("remote.message")).OnChange(func() {
						if rs.sent {
							rs.sent = false
							a.dirty()
						}
					}).OnSubmit(sendMessage).Style(mygostyle.Grow(1)).Label(style.T("remote.message"))
					label := style.T("remote.send")
					if rs.sent {
						label = style.T("remote.sent")
					}
					secondaryButton("", label).Disabled(func() bool {
						text := strings.TrimSpace(textSig.Get())
						return text == "" || len(text) > 1000 || rs.busy
					}).OnClick(sendMessage)
				})
			}
			if err := cmp.Or(rs.err, sessions.err); err != nil {
				style.Text(ui.Text(errorMessage(err)), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.Danger)))
			}
			ui.Row().Style(mygostyle.Justify(mygostyle.End)).Children(func() {
				ui.PrimaryButton(style.T("keys.done")).OnClick(func() {
					rs.open = false
					a.dirty()
				})
			})
		})
	})
}

// remoteControl builds a round button of the remote control, larger and
// on the fill color for play and pause.
func (a *App) remoteControl(icon, label string, large bool, onClick func()) {
	colors := style.Colors()
	size, glyph := float32(44), float32(22)
	if large {
		size, glyph = 56, 28
	}
	attrs := []mygostyle.Attr{
		mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size / 2),
		mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center),
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))),
	}
	if large {
		attrs = append(attrs, mygostyle.Background(style.Color(colors.Fill)))
	}
	b := ui.ButtonBase().Key(icon).Style(attrs...).Label(label).Tooltip(label)
	if a.tvFocus(b, false) {
		b.Style(mygostyle.Background(style.Color(colors.FillSelected)))
	}
	b.Children(func() {
		ui.Icon(style.Icon(icon, large)).Style(mygostyle.Width(glyph), mygostyle.Height(glyph), mygostyle.TextColor(style.Color(colors.TextPrimary)))
	})
	b.OnClick(func() {
		onClick()
		a.dirty()
	})
}

package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/encoding/protojson"

	design "github.com/mavioai/mavio/libs/design/gen/go"
	assistantv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/assistant/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
	"github.com/mavioai/mavio/apps/desktop/internal/voice"
)

// The voice assistant (docs/assistant.md §9.1, §9.5;
// libs/design/components.md, Assistant), as the web UI's: an orb floating
// at the top right shows the voice session's state, and cards below it
// what the user said, the answer with its words lit as they are spoken,
// the tools run, results to choose from and a pending confirmation. The
// assistant button, the orb or V tapped starts a voice session and tapped
// again ends it; the button or the orb held talks while held. It goes away
// on its own a few seconds after the session ends, and by a click outside
// it or Escape.

// holdTime is how long the button must be held to talk while held, rather
// than start a conversation.
const holdTime = 400 * time.Millisecond

// leaveTime is how long the orb and cards take to fade out.
const leaveTime = design.DurationSlow

// assistantHold is a press of the assistant's button or orb: held once it
// lasted holdTime.
type assistantHold struct {
	held  bool
	timer *time.Timer
}

// voiceOn reports whether the app has voice sessions.
func (a *App) voiceOn() bool { return a.opts.Voice != nil }

// pressAssistant tells that the button, the orb or V went down in win,
// nil for the app's window.
func (a *App) pressAssistant(win Window, lang string) {
	st := &a.assistant
	v := st.voice
	// A conversation ends when pressed again.
	if v != nil && !v.pushToTalk {
		a.closeAssistant()
		return
	}
	h := &assistantHold{}
	st.hold = h
	h.timer = time.AfterFunc(holdTime, func() {
		a.opts.Update(func() {
			if st.hold != h {
				return
			}
			h.held = true
			switch s := st.voice; {
			case s != nil && s.pushToTalk:
				s.talk(true)
				st.talking = true
			case s != nil:
				a.connectVoice(true, lang)
			}
		})
	})
	if v == nil {
		a.captureVoice(win, lang)
	}
}

// releaseAssistant tells that the button, the orb or V went up.
func (a *App) releaseAssistant(lang string) {
	st := &a.assistant
	h := st.hold
	st.hold = nil
	if h == nil {
		return
	}
	h.timer.Stop()
	v := st.voice
	switch {
	case h.held:
		if v != nil {
			v.talk(false)
		}
		st.talking = false
	// A tap: a conversation starts, or a session held to talk ends.
	case v != nil && v.pushToTalk:
		a.closeAssistant()
	case v != nil:
		a.connectVoice(false, lang)
	}
}

// tapAssistant presses and releases the assistant, as a key does.
func (a *App) tapAssistant(win Window, lang string) {
	a.pressAssistant(win, lang)
	a.releaseAssistant(lang)
}

// captureVoice opens the microphone, and the voice session once it is
// known whether the user holds to talk.
func (a *App) captureVoice(win Window, lang string) {
	st := &a.assistant
	server := a.assistantServer()
	if server == "" {
		return
	}
	if st.cancel != nil {
		st.cancel()
	}
	st.run++
	st.leave++
	st.opening++
	n := st.opening
	st.open, st.win, st.server, st.leaving, st.lingering = true, win, server, false, 0
	st.heard, st.heardAt, st.answer, st.answerAt, st.activity, st.err = "", time.Time{}, "", time.Time{}, nil, ""
	st.working, st.confirmation, st.waits = false, nil, false
	if !st.choose {
		st.items = nil
	}
	if !st.info.value.GetVoice() {
		st.err = "assistant.noVoice"
		return
	}
	st.turn = ""
	st.listening, st.capturing, st.userSpeaking, st.speaking, st.voiced, st.pushToTalk, st.talking = true, false, false, false, false, false, false
	h := voiceHandlers{
		event: func(e voiceEvent) {
			if st.opening == n {
				a.voiceEvent(e)
			}
		},
		closed: func(err string) {
			if st.opening != n {
				return
			}
			st.voice = nil
			st.listening, st.capturing, st.speaking, st.userSpeaking, st.working = false, false, false, false, false
			if err != "" {
				st.err = err
				return
			}
			a.linger(st.run)
		},
		capturing: func() {
			if st.opening == n {
				st.capturing = true
			}
		},
		silent: func(device string) {
			if st.opening == n {
				st.err = "assistant.silentMicrophone:" + device
			}
		},
	}
	audio, mic := a.opts.Voice, a.prefs.Microphone
	go func() {
		v, err := openVoice(a.ctx, audio, mic, a.opts.Update, h)
		a.opts.Update(func() {
			if st.opening != n || !st.listening || st.leaving {
				if v != nil {
					v.close()
				}
				return
			}
			if err != nil {
				st.listening = false
				if errors.Is(err, voice.ErrDenied) {
					st.err = "assistant.microphoneDenied"
				} else {
					st.err = "assistant.noMicrophone:" + err.Error()
				}
				return
			}
			st.voice = v
			// Let go before the microphone opened: a tap.
			if st.hold == nil {
				a.connectVoice(false, lang)
			} else if st.hold.held {
				a.connectVoice(true, lang)
			}
		})
	}()
}

// connectVoice starts the session on the server: a conversation, or
// talking while held.
func (a *App) connectVoice(pushToTalk bool, lang string) {
	st := &a.assistant
	v := st.voice
	if v == nil || v.connecting {
		return
	}
	server := st.server
	mode := pluginv1.VoiceMode_VOICE_MODE_CONVERSATION
	if pushToTalk {
		mode = pluginv1.VoiceMode_VOICE_MODE_PUSH_TO_TALK
	}
	req := assistantv1.StartVoiceSessionRequest_builder{
		Language: new(lang), Mode: &mode, Context: a.askContext(slices.Compact([]string{lang, a.prefs.Language})),
	}.Build()
	v.connect(pushToTalk, func(ctx context.Context) (string, error) {
		res, err := a.assistantService(server).StartVoiceSession(ctx, req)
		if err != nil {
			if e := coreError(err); e != nil && e.Reason != "" {
				return "", errors.New(e.Reason)
			}
			return "", err
		}
		u := a.serverURLOf(server, res.GetUrl())
		return "ws" + strings.TrimPrefix(u, "http"), nil
	})
	st.pushToTalk, st.talking, st.sentPath = pushToTalk, pushToTalk, a.router.Path()
	if pushToTalk {
		v.talk(true)
	}
}

// voiceEvent carries out what the voice session tells (§8.6).
func (a *App) voiceEvent(e voiceEvent) {
	st := &a.assistant
	text := e.str("text")
	switch e.str("type") {
	case "user_started":
		st.lingering = 0
		st.userSpeaking = true
	case "user_stopped":
		st.userSpeaking = false
	case "interrupt":
		st.interrupts++
		st.speaking, st.userSpeaking = false, true
	case "transcript":
		said := func(s ...string) string {
			return strings.Join(slices.DeleteFunc(s, func(x string) bool { return x == "" }), " ")
		}
		if e.flag("final") {
			st.turn = said(st.turn, strings.TrimSpace(text))
			st.heard = st.turn
		} else {
			st.heard = said(st.turn, strings.TrimSpace(text))
		}
		st.heardAt = time.Time{}
	case "run":
		st.turn = ""
		if text != "" {
			st.heard = text
		}
		st.heardAt, st.working, st.userSpeaking, st.voiced = time.Now(), true, false, false
		st.activity, st.answer, st.answerAt, st.err, st.confirmation = nil, "", time.Time{}, "", nil
		if !st.choose {
			st.items = nil
		}
	case "intent":
		if text != "" {
			st.heard = text
		}
	case "tool":
		id := e.str("id")
		st.activity = slices.DeleteFunc(st.activity, func(l toolLine) bool { return l.id == id })
		st.activity = append(st.activity, toolLine{id, e.str("summary"), e.flag("done"), e.flag("failed")})
	case "action":
		b, err := json.Marshal(e["action"])
		if err != nil {
			break
		}
		act := &assistantv1.ClientAction{}
		if (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, act) == nil {
			a.perform(st.server, act)
		}
	case "confirm":
		st.confirmation = assistantv1.Confirmation_builder{Id: new(e.str("id")), Text: new(text)}.Build()
	case "answer":
		st.answer += text
	case "end":
		st.working, st.answerAt = false, time.Now()
		if s := e.str("answer"); s != "" {
			st.answer = s
		}
		if e.str("status") == "failed" && st.answer == "" {
			st.err = "assistant.cantDo"
		}
	case "bot_started":
		st.speaking, st.voiced = true, true
	case "bot_stopped":
		st.speaking = false
	case "error":
		st.working = false
		st.err = text
		if m := e.str("message"); m != "" {
			st.err = m
		} else if st.err == "" {
			st.err = e.str("code")
		}
	}
}

// voiceContext sends the page's context to the session as it changes.
func (a *App) voiceContext(lang string) {
	v := a.assistant.voice
	if v == nil || !v.connecting {
		return
	}
	b, err := protojson.Marshal(a.askContext(slices.Compact([]string{lang, a.prefs.Language})))
	if err != nil {
		return
	}
	v.send(voiceEvent{"type": "context", "context": json.RawMessage(b)})
}

// orbMode is the orb's state, from the session's.
func (a *App) orbMode() orbMode {
	st := &a.assistant
	switch {
	case st.leaving:
		return orbEnded
	case st.err != "":
		return orbError
	case st.speaking:
		return orbSpeaking
	case st.userSpeaking:
		return orbHearing
	case st.working:
		return orbThinking
	case st.listening && !st.capturing:
		return orbOpening
	case st.listening && (!st.pushToTalk || st.talking):
		return orbIdle
	}
	return orbResting
}

// assistantMessage is the text of the assistant's error or note: a
// string's key, with its argument after a colon, or a message as it is.
func (a *App) assistantMessage(msg string) string {
	key, arg, _ := strings.Cut(msg, ":")
	switch key {
	case "assistant.cantDo", "assistant.noVoice", "assistant.microphoneDenied":
		return style.T(key)
	case "assistant.noMicrophone":
		return style.T(key, "error", arg)
	case "assistant.silentMicrophone":
		if arg == "" {
			arg = style.T("assistant.microphone")
		}
		return style.T(key, "device", arg)
	}
	if msg == errUnreachable.Error() {
		name := ""
		for _, s := range a.servers {
			if s.GetId() == a.assistant.server {
				name = s.GetName()
			}
		}
		return style.T("home.serverUnreachable", "server", name)
	}
	return msg
}

// voicePress builds the press of an element starting or ending a voice
// session, held or tapped: el is the assistant's button or the orb, which
// key names.
func (a *App) voicePress(el ui.Element, key string, win Window) {
	c := ui.Current()
	st := &a.assistant
	lang := c.Locale()
	var handled bool
	el.OnPress(func(down bool) {
		switch {
		case down && st.down == "":
			st.down = key
			handled = true
			a.pressAssistant(win, lang)
		case !down && st.down == key:
			st.down = ""
			a.releaseAssistant(lang)
			a.dirty()
		}
	}).OnClick(func() {
		// A keyboard's press taps it.
		if handled {
			handled = false
			return
		}
		if st.down == "" {
			a.tapAssistant(win, lang)
			a.dirty()
		}
	})
}

// voiceOverlay builds the orb and the cards over the window win, nil for
// the app's.
func (a *App) voiceOverlay(win Window) {
	c := ui.Current()
	st := &a.assistant
	colors := style.Colors()
	lang := c.Locale()
	ui.Shortcut(0, ui.KeyEscape, a.act(func() {
		a.closeAssistant()
	}))
	_, h := windowSize(c)
	opacity := float32(1)
	if st.leaving {
		opacity = 0
	}
	material := style.Color(colors.SurfaceOverlay).Alpha(0.72)
	if !c.Theme().Dark {
		material = mygostyle.RGB(255, 255, 255).Alpha(0.74)
	}
	card := func(key string) ui.Element {
		return ui.Column().Key(key).Style(mygostyle.Radius(design.RadiusXl), mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border)), mygostyle.Background(material), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: style.Color(design.ElevationLevel3.Color)})).Material(glass.Blur{Radius: 28})
	}
	mode := a.orbMode()
	var status string
	switch {
	case mode == orbOpening:
		status = style.T("state.loading")
	case mode == orbIdle && st.heard == "":
		status = style.T("assistant.listening")
	}
	root := ui.Box().Key("voice").Style(
		mygostyle.Position(mygostyle.Absolute),
		mygostyle.Top(0),
		mygostyle.Right(0),
		mygostyle.Bottom(0),
		mygostyle.Left(0),
		mygostyle.Opacity(opacity),
	).PassThrough(true)
	root.Children(func() {
		top := ui.Row().Key("voice-orb").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(12), mygostyle.Right(12), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center))
		top.Children(func() {
			if status != "" {
				style.Text(ui.Text(status), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Padding(4, 12), mygostyle.Radius(design.RadiusFull), mygostyle.Background(material), mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border)), mygostyle.SingleLine(true)).Material(glass.Blur{Radius: 24})
			}
			label := style.T("assistant.talk")
			if st.listening {
				label = style.T("assistant.stopListening")
			}
			scale := float32(1)
			if st.leaving {
				scale = 0.4
			}
			b := ui.ButtonBase().Key("orb-button").Style(mygostyle.Width(orbSize), mygostyle.Height(orbSize), mygostyle.Radius(orbSize/2), mygostyle.Scale(scale)).Label(label)
			b.Children(func() {
				orb(&st.orb, mode, a.orbLevel, st.interrupts)
			})
			a.voicePress(b, "orb", win)
		})
		cards := ui.Column().Key("voice-cards").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(80), mygostyle.Right(16), mygostyle.Width(380), mygostyle.MaxHeight(h-96), mygostyle.Gap(8)).PassThrough(true)
		cards.Children(func() {
			ui.ScrollView().Key("voice-scroll").Style(mygostyle.Shrink(1)).Children(func() {
				ui.Column().Style(mygostyle.Padding(4), mygostyle.Gap(8)).Children(func() { a.voiceCards(card, lang) })
			})
		})
		// Over the cards, the assistant stays.
		cards.OnHover(func(hovered bool) {
			switch {
			case hovered && !st.hovered:
				st.lingering = 0
			case !hovered && st.hovered && st.voice == nil && !st.working && !st.leaving:
				a.linger(st.run)
			}
			st.hovered = hovered
		})
		// A click outside the orb and the cards dismisses them.
		top.OnPressOutside(func() {
			if !st.hovered && st.down == "" && !st.leaving {
				a.closeAssistant()
				a.dirty()
			}
		})
	})
}

// orbLevel is the audio the orb follows: the playback's while the answer
// is spoken, else the microphone's.
func (a *App) orbLevel() float32 {
	st := &a.assistant
	switch v := st.voice; {
	case v == nil:
		return 0
	case st.speaking:
		return v.outputLevel()
	default:
		return v.inputLevel()
	}
}

// voiceCards builds the cards: the off note, what was said and the
// answer, the tools, the results, a confirmation and an error.
func (a *App) voiceCards(card func(string) ui.Element, lang string) {
	st := &a.assistant
	colors := style.Colors()
	body := style.Type().Body
	if st.info.err == nil && st.info.value != nil && !st.info.value.GetEnabled() {
		card("card-off").Style(mygostyle.Padding(14, 16)).Children(func() {
			style.Text(ui.Text(style.T("assistant.off")), body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		})
	}
	if st.heard != "" || st.answer != "" {
		card("card-talk").Style(mygostyle.Padding(14, 16), mygostyle.Gap(10)).Children(func() {
			if st.heard != "" {
				spans := []ui.Span{{Text: st.heard, Style: mygostyle.TextColor(style.Color(colors.TextSecondary))}}
				if !st.userSpeaking && !st.heardAt.IsZero() {
					spans = append(spans, ui.Span{Text: " ›", Style: mygostyle.TextColor(style.Color(colors.TextTertiary))})
				}
				style.Text(ui.Spans(spans), body).Selectable()
			}
			if st.answer != "" {
				a.spoken(st.answer, st.voiced && (st.speaking || st.working || st.answerAt.IsZero()))
			}
		})
	}
	if len(st.activity) > 0 {
		card("card-tools").Style(mygostyle.Padding(12, 14), mygostyle.Gap(8)).Children(func() {
			for _, l := range st.activity {
				ui.Row().Key(l.id).Style(mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
					ui.Box().Style(mygostyle.Width(26), mygostyle.Height(26), mygostyle.NoShrink(true), mygostyle.Radius(design.RadiusSm), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(style.Color(colors.Accent).Alpha(0.16))).Children(func() {
						ui.Icon(style.Icon("search", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(colors.Accent)))
					})
					style.Text(ui.Text(l.summary), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Grow(1), mygostyle.MinWidth(0))
					switch {
					case l.failed:
						ui.Icon(style.Icon("close", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.Danger)))
					case l.done:
						ui.Icon(style.Icon("check", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.Success)))
					default:
						activityIndicator(16, time.Time{})
					}
				})
			}
		})
	}
	if len(st.items) > 0 {
		card("card-results").Style(mygostyle.Padding(10), mygostyle.Gap(2)).Children(func() { a.voiceResults() })
	}
	if cf := st.confirmation; cf != nil {
		card("card-confirm").Style(mygostyle.Padding(14, 16), mygostyle.Gap(12)).Children(func() {
			style.Text(ui.Text(cf.GetText()), body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			ui.Row().Style(mygostyle.Gap(8)).Children(func() {
				answer := func(ok bool) {
					a.ask(lang, assistantv1.AskRequest_builder{Answer: assistantv1.ConfirmationAnswer_builder{Id: new(cf.GetId()), Confirmed: new(ok)}.Build()}.Build())
					a.dirty()
				}
				voiceButton(style.T("action.cancel"), false, func() { answer(false) })
				voiceButton(style.T("assistant.confirm"), true, func() { answer(true) })
			})
		})
	}
	if st.err != "" {
		card("card-error").Style(mygostyle.Padding(14, 16)).Children(func() {
			style.Text(ui.Text(a.assistantMessage(st.err)), body).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
		})
	}
}

// voiceButton builds a button of a confirmation's card: Confirm the
// accent's, Cancel the fill's.
func voiceButton(label string, primary bool, onClick func()) {
	colors := style.Colors()
	bg, fg := style.Color(colors.Fill), style.Color(colors.TextPrimary)
	hover := mygostyle.Background(style.Color(colors.FillSelected))
	if primary {
		bg, fg = style.Color(colors.Accent), style.Color(colors.OnAccent)
		hover = mygostyle.Opacity(0.9)
	}
	b := ui.ButtonBase().Key("voice-"+label).Style(
		mygostyle.Grow(1),
		mygostyle.Basis(0),
		mygostyle.MinHeight(36),
		mygostyle.Radius(design.RadiusMd),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
		mygostyle.Background(bg),
		mygostyle.Hover(hover),
	).Label(label)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(fg))
	})
	b.OnClick(onClick)
}

// voiceResults builds the results of an answer: to choose from,
// numbered, or to open.
func (a *App) voiceResults() {
	c := ui.Current()
	st := &a.assistant
	colors := style.Colors()
	for i, it := range st.items {
		card := a.cardOf(st.server, it)
		b := ui.ButtonBase().Key("result-"+it.GetId()).Style(
			mygostyle.Padding(6),
			mygostyle.Gap(10),
			mygostyle.Radius(design.RadiusMd),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
		).Label(it.GetName())
		b.Children(func() {
			if st.choose {
				style.Text(ui.Text(strconv.Itoa(i+1)), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.Width(16), mygostyle.TextAlign(mygostyle.Center), mygostyle.NoShrink(true))
			}
			ui.Box().Style(mygostyle.Width(34), mygostyle.Height(51), mygostyle.Radius(5), mygostyle.Overflow(mygostyle.Clip), mygostyle.NoShrink(true)).Children(func() {
				a.artwork(card.GetPoster(), "film", card, 34, 51, false)
			})
			ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
				style.Text(ui.Text(it.GetName()), style.Type().Callout).Style(mygostyle.FontWeight(500), mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true))
				if sub := card.GetSubtitle(); sub != "" {
					style.Text(ui.Text(sub), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true))
				}
			})
		})
		b.OnClick(a.act(func() {
			if st.choose {
				a.ask(c.Locale(), assistantv1.AskRequest_builder{Choice: new(it.GetId())}.Build())
			} else {
				a.leavePlayer()
				a.router.Push("/item/" + st.server + "/" + it.GetId())
			}
		}))
	}
}

// sayTime is how long a piece of the answer takes to say, roughly: its
// words are lit by these against how much of its speech has played.
func sayTime(word string) time.Duration {
	var ms int
	for _, r := range word {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			ms += 230
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			ms += 62
		case strings.ContainsRune(",.;:!?，。；：！？、", r):
			ms += 180
		}
	}
	return time.Duration(ms) * time.Millisecond
}

// answerWords splits text into its words, each CJK character one, and what is
// between them.
func answerWords(text string) []string {
	var out []string
	cjk := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}
	word := func(r rune) bool { return (unicode.IsLetter(r) || unicode.IsNumber(r) || r == '\'') && !cjk(r) }
	start := 0
	rs := []rune(text)
	for i := 1; i <= len(rs); i++ {
		if i < len(rs) && word(rs[i]) && word(rs[i-1]) {
			continue
		}
		out = append(out, string(rs[start:i]))
		start = i
	}
	return out
}

// spoken builds the answer, its words lit as its speech plays; all lit
// when it is not spoken.
func (a *App) spoken(text string, live bool) {
	colors := style.Colors()
	var played time.Duration
	if v := a.assistant.voice; live && v != nil {
		played, _ = v.dev.Progress()
	}
	var spans []ui.Span
	var prevColor mygostyle.Color
	var at time.Duration
	for _, w := range answerWords(text) {
		at += sayTime(w)
		color := colors.TextPrimary
		if live && at > played+120*time.Millisecond {
			color = colors.TextTertiary
		}
		sc := style.Color(color)
		if n := len(spans); n > 0 && prevColor == sc {
			spans[n-1].Text += w
			continue
		}
		prevColor = sc
		spans = append(spans, ui.Span{Text: w, Style: mygostyle.TextColor(sc)})
	}
	style.Text(ui.Spans(spans).Key("answer"), style.Type().Body).Selectable()
	if live {
		a.tick()
	}
}

// tick builds the view again in a moment, while the answer's words light
// up as they are spoken.
func (a *App) tick() {
	st := &a.assistant
	if st.ticking {
		return
	}
	st.ticking = true
	time.AfterFunc(50*time.Millisecond, func() { a.opts.Update(func() { st.ticking = false }) })
}

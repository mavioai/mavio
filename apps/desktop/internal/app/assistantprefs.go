package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"
	assistantv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/assistant/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
	"github.com/mavioai/mavio/apps/desktop/internal/voice"
)

// assistantPrefsState is the state of this device's Assistant section
// (docs/assistant.md §9.1): the microphone voice sessions listen with,
// what the assistant of the server chosen remembers about the user, and
// the user's conversations with it.
type assistantPrefsState struct {
	info          task[*assistantv1.GetAssistantResponse]
	microphones   task[[]voice.Microphone]
	memories      task[[]*assistantv1.AssistantMemory]
	conversations task[[]*assistantv1.AssistantConversation]
	conversation  task[*assistantv1.GetAssistantConversationResponse]
	// reload loads the memories and conversations again after a change.
	reload int

	// shown is the conversation whose messages show.
	shown string
	// text is the memory typed to add.
	text   string
	busy   bool
	err    error
	asking bool
}

// assistantPrefs builds this device's Assistant section, as the web UI's:
// the microphone voice sessions listen with where the server has them, the
// assistant's memories of the user, and the user's conversations with it,
// on the server chosen.
func (a *App) assistantPrefs() {
	c := ui.Current()
	st := &a.settingsState.assistant
	sectionHeader(style.T("assistant.title"), style.T("assistant.settingsMessage"))
	server := a.chosenServer().GetId()
	if server == "" {
		return
	}
	lang := c.Locale()
	info := load(a, &st.info, key("assistant-prefs", server, lang, a.generation), func(ctx context.Context) (*assistantv1.GetAssistantResponse, error) {
		return a.assistantService(server).GetAssistant(ctx, assistantv1.GetAssistantRequest_builder{Language: &lang}.Build())
	})
	switch {
	case info.err != nil:
		dangerText(errorMessage(info.err))
		return
	case info.value == nil:
		return
	case !info.value.GetEnabled():
		group("assistant-off", "", "", func(g *settingsGroup) {
			g.row(style.T("assistant.off"), "", nil, nil)
		})
		return
	}
	if info.value.GetVoice() && a.voiceOn() {
		a.assistantMicrophone()
	}
	a.assistantMemories(server, info.value.GetAi(), info.value.GetMemory())
	if info.value.GetAi() {
		a.assistantConversations(server)
	}
}

// assistantMicrophone builds the choice of the microphone voice sessions
// listen with: the system's default, or one of the others.
func (a *App) assistantMicrophone() {
	st := &a.settingsState.assistant
	audio := a.opts.Voice
	mics := load(a, &st.microphones, key("microphones", a.generation), func(context.Context) ([]voice.Microphone, error) {
		return audio.Microphones()
	})
	group("microphone", "", style.T("assistant.deviceMicrophoneFooter"), func(g *settingsGroup) {
		g.row(style.T("assistant.microphoneChoice"), "", nil, func() {
			labels := []string{style.T("assistant.systemMicrophone")}
			ids := []string{""}
			for _, m := range mics.value {
				labels, ids = append(labels, m.Name), append(ids, m.ID)
			}
			// One chosen that is gone is the system's until it is back.
			i := max(0, slices.Index(ids, a.prefs.Microphone))
			choose(style.T("assistant.microphoneChoice"), &i, labels, func(idx int) {
				a.prefs.Microphone = ids[idx]
				a.savePreferences()
				a.dirty()
			})
		})
		if mics.err != nil {
			g.note(errorMessage(mics.err), true)
		}
	})
}

// assistantChange runs a change of the memories or conversations, which
// load again once it ends.
func (a *App) assistantChange(server string, fn func(ctx context.Context, s string) error, done func()) {
	st := &a.settingsState.assistant
	st.busy, st.err = true, nil
	go func() {
		err := fn(a.ctx, server)
		a.opts.Update(func() {
			st.busy, st.err = false, err
			st.reload++
			if err == nil && done != nil {
				done()
			}
		})
	}()
}

func (a *App) assistantMemories(server string, ai, on bool) {
	st := &a.settingsState.assistant
	if !on {
		label := "assistant.memoryNoAi"
		if ai {
			label = "assistant.memoryOff"
		}
		group("memories", style.T("assistant.memory"), "", func(g *settingsGroup) {
			g.row(style.T(label), "", nil, nil)
		})
		return
	}
	memories := load(a, &st.memories, key("assistant-memories", server, a.generation, st.reload), func(ctx context.Context) ([]*assistantv1.AssistantMemory, error) {
		res, err := a.assistantService(server).ListAssistantMemories(ctx, &assistantv1.ListAssistantMemoriesRequest{})
		return res.GetMemories(), err
	})
	forget := func(ids ...string) {
		a.assistantChange(server, func(ctx context.Context, s string) error {
			_, err := a.assistantService(s).DeleteAssistantMemories(ctx, assistantv1.DeleteAssistantMemoriesRequest_builder{Ids: ids}.Build())
			return err
		}, func() { st.asking = false })
	}
	group("memories", style.T("assistant.memory"), style.T("assistant.memoryFooter"), func(g *settingsGroup) {
		for _, m := range memories.value {
			detail := ""
			if m.HasUpdateTime() {
				detail = mediumDateTime(m.GetUpdateTime().AsTime())
			}
			g.row(m.GetText(), detail, nil, func() {
				moreMenu("memory-"+m.GetId(), func(close func()) {
					menuDangerItem(style.T("assistant.forget"), a.act(func() {
						close()
						forget(m.GetId())
					}))
				})
			})
		}
		if memories.loaded && memories.err == nil && len(memories.value) == 0 {
			g.row(style.T("assistant.noMemories"), "", nil, nil)
		}
		g.divider()
		ui.Row().Key("new-memory").Style(mygostyle.Padding(10, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			label := style.T("assistant.newMemory")
			submit := func() {
				text := strings.TrimSpace(st.text)
				if text == "" || st.busy {
					return
				}
				a.assistantChange(server, func(ctx context.Context, s string) error {
					_, err := a.assistantService(s).UpdateAssistantMemory(ctx, assistantv1.UpdateAssistantMemoryRequest_builder{Text: &text}.Build())
					return err
				}, func() { st.text = "" })
				a.dirty()
			}
			ui.TextInput(bindStringDirty(&st.text)).Placeholder(label).OnSubmit(submit).Key("new-memory-input").Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Label(label)
			text := strings.TrimSpace(st.text)
			smallButton(style.T("assistant.remember"), text == "" || st.busy, submit)
			if len(memories.value) > 0 {
				moreMenu("memories", func(close func()) {
					menuDangerItem(style.T("assistant.forgetAll"), a.act(func() {
						close()
						st.asking = true
					}))
				})
			}
		})
		for _, err := range []error{st.err, memories.err} {
			if err != nil {
				g.note(errorMessage(err), true)
				break
			}
		}
	})
	ui.AlertDialog(bindBool(&st.asking), style.T("assistant.forgetAllConfirm"), "",
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("assistant.forgetAll"), OnClick: a.act(func() { forget() })},
	)
}

func (a *App) assistantConversations(server string) {
	st := &a.settingsState.assistant
	colors := style.Colors()
	list := load(a, &st.conversations, key("assistant-conversations", server, a.generation, st.reload), func(ctx context.Context) ([]*assistantv1.AssistantConversation, error) {
		res, err := a.assistantService(server).ListAssistantConversations(ctx, &assistantv1.ListAssistantConversationsRequest{})
		return res.GetConversations(), err
	})
	group("assistant-conversations", style.T("assistant.conversations"), style.T("assistant.conversationsFooter"), func(g *settingsGroup) {
		for _, conv := range list.value {
			// The assistant's conversations have no titles: they go by when
			// they were, and where.
			when := ""
			if conv.HasUpdateTime() {
				when = mediumDateTime(conv.GetUpdateTime().AsTime())
			}
			label, detail := conv.GetTitle(), []string{conv.GetDeviceName()}
			if label == "" {
				label = when
			} else {
				detail = append(detail, when)
			}
			id := conv.GetId()
			g.divider()
			b := ui.ButtonBase().Key("conversation-"+id).Style(
				mygostyle.MinHeight(52),
				mygostyle.Padding(10, 16),
				mygostyle.Gap(12),
				mygostyle.Align(mygostyle.Center),
				mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
			).Label(label)
			b.Children(func() {
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
					if d := joinDetail(detail...); d != "" {
						style.Text(ui.Text(d), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
					}
				})
			})
			b.OnClick(a.act(func() {
				if st.shown == id {
					st.shown = ""
				} else {
					st.shown = id
				}
			}))
			if st.shown == id {
				a.assistantMessages(server, id)
			}
		}
		if list.loaded && list.err == nil && len(list.value) == 0 {
			g.row(style.T("assistant.noConversations"), "", nil, nil)
		}
		if list.err != nil {
			g.note(errorMessage(list.err), true)
		}
	})
}

// assistantMessages builds a conversation's messages under its row, as the
// web UI's: the user's on the right in the button's color, the answers on
// the left in the fill, each with the bar copying it and telling its time;
// then Delete Conversation.
func (a *App) assistantMessages(server, id string) {
	st := &a.settingsState.assistant
	colors := style.Colors()
	res := load(a, &st.conversation, key("assistant-conversation", server, id, a.generation), func(ctx context.Context) (*assistantv1.GetAssistantConversationResponse, error) {
		return a.assistantService(server).GetAssistantConversation(ctx, assistantv1.GetAssistantConversationRequest_builder{Id: &id}.Build())
	})
	ui.Column().Key("messages-"+id).Style(mygostyle.Padding(12, 16), mygostyle.Gap(16), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		if res.value.GetConversation().GetId() == id {
			for i, m := range res.value.GetMessages() {
				row := ui.Column().Key(i).Style(mygostyle.Gap(2), mygostyle.Width(mygostyle.Fill))
				if m.GetUser() {
					row.Style(mygostyle.Align(mygostyle.End), mygostyle.Padding(0, 0, 0, 96))
				} else {
					row.Style(mygostyle.Align(mygostyle.Start), mygostyle.Padding(0, 96, 0, 0))
				}
				row.Children(func() {
					bg, fg := style.Color(colors.Fill), style.Color(colors.TextPrimary)
					if m.GetUser() {
						bg, fg = style.Color(colors.Button), style.Color(colors.OnButton)
					}
					ui.Box().Style(mygostyle.Padding(8, 12), mygostyle.Radius(14), mygostyle.Background(bg)).Children(func() {
						style.Text(ui.Text(m.GetText()), style.Type().Callout).Style(mygostyle.TextColor(fg)).Selectable()
					})
					var at time.Time
					if m.HasTime() {
						at = m.GetTime().AsTime()
					}
					a.messageBar("assistant-"+id+"-"+strconv.Itoa(i), m.GetText(), at)
				})
			}
		}
		if res.err != nil {
			dangerText(errorMessage(res.err))
		}
		ui.Row().Children(func() {
			label := style.T("assistant.deleteConversation")
			b := ui.ButtonBase().Key("delete").Style(
				mygostyle.MinHeight(28),
				mygostyle.Padding(0, 8),
				mygostyle.Radius(design.RadiusMd),
				mygostyle.Align(mygostyle.Center),
				mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
			).Label(label).Disabled(st.busy)
			b.Children(func() {
				style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.Danger)))
			})
			b.OnClick(a.act(func() {
				if !st.busy {
					a.assistantChange(server, func(ctx context.Context, s string) error {
						_, err := a.assistantService(s).DeleteAssistantConversation(ctx, assistantv1.DeleteAssistantConversationRequest_builder{Id: &id}.Build())
						return err
					}, func() { st.shown = "" })
				}
			}))
		})
	})
}

// moreMenu builds a button of three dots, as the web UI's row menus,
// opening a menu which fill builds; close closes it.
func moreMenu(key string, fill func(close func())) {
	colors := style.Colors()
	label := style.T("item.more")
	open := ui.NewSignal(false)
	b := ui.ButtonBase().Key("more-"+key).Style(
		mygostyle.Width(32),
		mygostyle.Height(32),
		mygostyle.Radius(16),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
		mygostyle.NoShrink(true),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
		mygostyle.Dynamic(func() mygostyle.Attr {
			if open.Get() {
				return mygostyle.Background(style.Color(colors.Fill))
			}
			return mygostyle.Attr{}
		}),
	).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Icon(style.Icon("moreVertical", false)).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.TextColor(style.Color(colors.TextSecondary)))
	})
	b.OnClick(func() {
		open.Set(!open.Peek())
	})
	ui.PopoverBase(b, open, func(panel ui.Element) {
		menuPanel(panel, 192, 0.9, 24, func() {
			fill(func() { open.Set(false) })
		})
	})
}

// menuDangerItem builds an item of a menu that removes something, its
// text the danger color.
func menuDangerItem(text string, onClick func()) {
	colors := style.Colors()
	b := ui.ButtonBase().Key("item-"+text).Style(
		mygostyle.MinHeight(28),
		mygostyle.Padding(4, 8),
		mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
	).Label(text)
	b.Children(func() {
		style.Text(ui.Text(text), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.Danger)), mygostyle.SingleLine(true), mygostyle.Grow(1))
	})
	b.OnClick(onClick)
}

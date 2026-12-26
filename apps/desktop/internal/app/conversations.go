package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// convState is the state of the AI settings' conversations (docs/clients.md
// §6.3.26): those kept, the one shown, a new one's form and the message
// being answered.
type convState struct {
	list task[[]*pluginv1.AgentSession]
	one  task[*systemv1.GetAiConversationResponse]
	// reload loads the conversations again, without the rest of the
	// settings.
	reload int

	// The new conversation's form.
	model, instructions, first string
	creating                   bool
	createErr                  error

	// The conversation's page: the message typed, the one being answered,
	// and its deleting.
	text       string
	exchange   *aiExchange
	deleting   bool
	deleteErr  error
	confirming bool
	// shown is what the page last scrolled to the end for: its messages
	// and the answer so far.
	shown string
}

// aiExchange is a message being answered: its text and the answer so far,
// or its error once failed, until it is sent again or another is.
type aiExchange struct {
	conversation, request string
	text, answer          string
	err                   error
}

func (a *App) aiConversationService(id string) systemv1connect.AiConversationServiceClient {
	return systemv1connect.NewAiConversationServiceClient(a.connectClient(id))
}

func conversationPath(id string) string {
	return "/settings/ai?" + url.Values{"conversation": {id}}.Encode()
}

// isAssistantConversation reports whether a conversation is one of the
// assistant's: the server labels them so.
func isAssistantConversation(s *pluginv1.AgentSession) bool {
	return s.GetLabels()["mavio.assistant"] != ""
}

// conversationTitle is a conversation's title; the assistant's have none,
// and are named so.
func conversationTitle(s *pluginv1.AgentSession) string {
	switch {
	case s.GetTitle() != "":
		return s.GetTitle()
	case isAssistantConversation(s):
		return style.T("conversations.assistant")
	}
	return style.T("conversations.untitled")
}

// grouped writes n with its thousands grouped.
func grouped(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// usageDollars writes a cost in dollars to three significant digits, as
// the web UI's.
func usageDollars(v float64) string {
	if v == 0 {
		return "$0.00"
	}
	digits := max(2, 2-int(math.Floor(math.Log10(v))))
	return "$" + strconv.FormatFloat(v, 'f', digits, 64)
}

func usageOf(u *pluginv1.AiUsage) string {
	return style.T("conversations.usage", "input", grouped(u.GetInputTokens()), "output", grouped(u.GetOutputTokens()),
		"cost", usageDollars(u.GetCost()))
}

// conversationModel is a conversation's model as the picker lists it, else
// by its IDs, as for a model its provider no longer has.
func conversationModel(options []modelOption, s *pluginv1.AgentSession) modelOption {
	value := s.GetProvider() + "/" + s.GetModel()
	for _, o := range options {
		if o.value == value {
			return o
		}
	}
	return modelOption{value: value, label: s.GetModel(), provider: s.GetProvider(), providerName: s.GetProvider()}
}

// modelName is a model's name and its provider's, on one line.
func modelName(o modelOption) string { return o.label + " (" + o.providerName + ")" }

// partedMessage parts a user's message to the assistant from the context
// line the assistant put before it for the model, as the assistant's own
// conversations leave it out (docs/assistant.md).
func partedMessage(assistant bool, text string) (context, rest string) {
	if !assistant || !strings.HasPrefix(text, "[") {
		return "", text
	}
	end := strings.Index(text, "]\n")
	if end < 0 {
		return "", text
	}
	return text[:end+1], text[end+2:]
}

func (a *App) conversationList() *task[[]*pluginv1.AgentSession] {
	st := &a.settingsState.admin.ai.conv
	return adminTask(a, &st.list, "ai-conversations", func(ctx context.Context, s string) ([]*pluginv1.AgentSession, error) {
		res, err := a.aiConversationService(s).ListAiConversations(ctx, &systemv1.ListAiConversationsRequest{})
		return res.GetConversations(), err
	}, st.reload)
}

// aiConversations builds the groups of the conversations at the end of the
// AI settings, as the web UI's: a new one, and those kept.
func (a *App) aiConversations() {
	list := a.conversationList()
	if isNoAiGateway(list.err) {
		group("conversations-plugin", style.T("settings.conversations"), style.T("conversations.noPluginFooter"), func(g *settingsGroup) {
			g.link("plugins", "plugins", mygostyle.RGB(0xAF, 0x52, 0xDE), style.T("conversations.noPlugin"), style.T("ai.noGatewayDetail"), true, func() {
				a.router.Push(pluginsPath("", false))
			})
		})
		return
	}
	options := modelOptions("", a.aiModels().value, a.providerNames())
	a.newConversation(options)
	names := map[string]string{}
	for _, u := range a.users().value {
		names[u.GetId()] = userName(u)
	}
	group("conversations", style.T("conversations.list"), style.T("conversations.message"), func(g *settingsGroup) {
		for _, s := range list.value {
			var detail []string
			if isAssistantConversation(s) {
				// An assistant's conversation says whose it is, and where it
				// started.
				detail = append(detail, names[s.GetOwner()], s.GetLabels()["device"])
			}
			detail = append(detail, modelName(conversationModel(options, s)))
			if s.HasUpdated() {
				detail = append(detail, fromNow(s.GetUpdated().AsTime()))
			}
			detail = append(detail, usageOf(s.GetUsage()))
			g.link("conversation-"+s.GetId(), "", mygostyle.Color{}, conversationTitle(s), joinDetail(detail...), true, func() {
				a.router.Push(conversationPath(s.GetId()))
			})
		}
		if list.loaded && list.err == nil && len(list.value) == 0 {
			g.note(style.T("conversations.none"), false)
		}
		if list.err != nil {
			g.note(errorMessage(list.err), true)
		}
	})
}

// newConversation builds the form starting a conversation with a model,
// instructions and its first message, as the web UI's.
func (a *App) newConversation(options []modelOption) {
	st := &a.settingsState.admin.ai.conv
	colors := style.Colors()
	if a.aiModels().loaded && len(options) == 0 {
		group("new-conversation", style.T("conversations.new"), "", func(g *settingsGroup) {
			g.note(style.T("conversations.noModels"), false)
		})
		return
	}
	chosen := st.model
	if chosen == "" && len(options) > 0 {
		chosen = options[0].value
	}
	label := ""
	for _, o := range options {
		if o.value == chosen {
			label = o.label
		}
	}
	group("new-conversation", style.T("conversations.new"), style.T("conversations.newFooter"), func(g *settingsGroup) {
		g.row(style.T("conversations.model"), "", nil, func() {
			modelPicker(style.T("conversations.model"), style.T("conversations.model"), &chosen, options, false, 288, func(v string) {
				st.model = v
			})
		})
		g.block(func() {
			ui.Column().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Stretch)).Children(func() {
				instructions := style.T("conversations.instructions")
				ui.TextArea(bindString(&st.instructions)).
					Placeholder(instructions+" ("+style.T("conversations.instructionsPlaceholder")+")").Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(64)).Label(instructions)

				a.composer("new", &st.first, style.T("conversations.placeholder", "model", label),
					style.T("conversations.start"), st.creating, chosen == "", func() {
						a.startConversation(chosen)
						a.dirty()
					})
				if st.createErr != nil {
					style.Text(ui.Text(errorMessage(st.createErr)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
				}
			})
		})
	})
}

// startConversation starts a conversation with the model chosen, by
// "provider/model", and sends its first message on its page.
func (a *App) startConversation(model string) {
	st := &a.settingsState.admin.ai.conv
	message := strings.TrimSpace(st.first)
	provider, id, ok := strings.Cut(model, "/")
	if !ok || message == "" || st.creating {
		return
	}
	title, _, _ := strings.Cut(message, "\n")
	if utf8.RuneCountInString(title) > 80 {
		title = string([]rune(title)[:80])
	}
	instructions := strings.TrimSpace(st.instructions)
	st.creating, st.createErr = true, nil
	s := a.aiConversationService(a.chosenServer().GetId())
	go func() {
		res, err := s.CreateAiConversation(a.ctx, systemv1.CreateAiConversationRequest_builder{
			Provider: &provider, Model: &id, Instructions: &instructions, Title: &title,
		}.Build())
		a.opts.Update(func() {
			st.creating, st.createErr = false, err
			if err != nil {
				return
			}
			st.first, st.instructions, st.reload = "", "", st.reload+1
			conversation := res.GetConversation().GetId()
			a.router.Replace(conversationPath(conversation))
			a.sendAiMessage(conversation, message)
		})
	}()
}

// sendAiMessage sends a message to a conversation, with the answer shown
// as the model writes it; the conversation loads again with both once
// answered, or with what was kept of them once failed.
func (a *App) sendAiMessage(conversation, text string) {
	st := &a.settingsState.admin.ai.conv
	ex := &aiExchange{conversation: conversation, request: rand.Text(), text: text}
	st.exchange = ex
	mine := func() bool { return st.exchange == ex }
	s := a.aiConversationService(a.chosenServer().GetId())
	go func() {
		stream, err := s.SendAiMessage(a.ctx, systemv1.SendAiMessageRequest_builder{
			ConversationId: &conversation, Text: &text, RequestId: &ex.request,
		}.Build())
		if err == nil {
			for {
				m, rerr := stream.Receive()
				if rerr != nil {
					if !errors.Is(rerr, io.EOF) {
						err = rerr
					}
					break
				}
				if m.HasText() {
					answer := m.GetText()
					a.opts.Update(func() {
						if mine() {
							ex.answer = answer
						}
					})
				}
			}
			_ = stream.Close()
		}
		a.opts.Update(func() {
			st.reload++
			if !mine() {
				return
			}
			if err != nil {
				ex.answer, ex.err = "", err
				return
			}
			st.exchange = nil
		})
	}()
}

// composer builds a field for a message with its button sending it at its
// end, as the web UI's: the field grows with its text, and ⌘↩ sends it as
// the button does.
func (a *App) composer(key string, value *string, label, action string, busy, disabled bool, onSend func()) {
	colors := style.Colors()
	valSig := bindString(value)
	focused := ui.NewSignal(false)
	isDisabled := func() bool {
		return disabled || busy || strings.TrimSpace(valSig.Get()) == ""
	}
	send := func() {
		if !isDisabled() && onSend != nil {
			onSend()
		}
	}
	box := ui.Row().Key("composer-"+key).Style(
		mygostyle.Gap(8), mygostyle.Padding(6, 6, 6, 0), mygostyle.Align(mygostyle.End),
		mygostyle.Radius(design.RadiusMd), mygostyle.BorderWidth(1),
		mygostyle.Dynamic(func() mygostyle.Attr {
			if focused.Get() {
				return mygostyle.BorderColor(style.Color(colors.Accent))
			}
			return mygostyle.BorderColor(style.Color(colors.Border))
		}),
		mygostyle.Background(style.Color(colors.Background)),
	)
	box.Children(func() {
		f := ui.TextAreaBase(valSig).
			Placeholder(label).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.MinHeight(56), mygostyle.MaxHeight(240), mygostyle.Padding(2, 0, 0, 12)).
			Label(label)
		f.OnFocus(focused.Set)
		f.OnShortcut(ui.Cmd, ui.KeyEnter, send)
		b := ui.ButtonBase().Key("send").Style(
			mygostyle.Width(28), mygostyle.Height(28), mygostyle.Radius(14),
			mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.NoShrink(true),
			mygostyle.Background(style.Color(colors.Button)),
			mygostyle.Dynamic(func() mygostyle.Attr {
				if isDisabled() {
					return mygostyle.Opacity(0.4)
				}
				return mygostyle.Attr{}
			}),
			mygostyle.Hover(mygostyle.Opacity(0.85)),
		).Label(action).Tooltip(action + " (⌘↩)").Disabled(isDisabled)
		b.Children(func() {
			if busy {
				ui.Spinner().Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.OnButton)))
			} else {
				ui.Icon(style.Icon("send", false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(style.Color(colors.OnButton)))
			}
		})
		b.OnClick(send)
	})
}

func (a *App) conversation(id string) *task[*systemv1.GetAiConversationResponse] {
	st := &a.settingsState.admin.ai.conv
	return adminTask(a, &st.one, "ai-conversation", func(ctx context.Context, s string) (*systemv1.GetAiConversationResponse, error) {
		return a.aiConversationService(s).GetAiConversation(ctx, systemv1.GetAiConversationRequest_builder{Id: &id}.Build())
	}, id, st.reload)
}

// conversationPage builds a conversation's page, below the AI settings, as
// the web UI's: its messages, the user's on the right and the model's on
// the left under the model, the answer shown as the model writes it, then
// the field for the next message and Delete Conversation.
func (a *App) conversationPage(id string) {
	st := &a.settingsState.admin.ai.conv
	colors := style.Colors()
	a.backTo(style.T("settings.ai"), aiPath(""))
	res := a.conversation(id)
	s := res.value.GetConversation()
	if res.value != nil && s.GetId() != id {
		s = nil
	}
	if s == nil {
		sectionHeader(style.T("settings.conversations"), "")
		switch {
		case res.err != nil:
			dangerText(errorMessage(res.err))
		case res.loaded:
			secondaryText(style.T("conversations.gone"))
		}
		return
	}
	options := modelOptions("", a.aiModels().value, a.providerNames())
	model := conversationModel(options, s)
	sectionHeader(conversationTitle(s), modelName(model)+" · "+usageOf(s.GetUsage()))

	// The user's messages are the caller's, or those of the user whose
	// conversation it is: another's assistant conversation, or one another
	// administrator started.
	asker := style.T("conversations.you")
	if owner := s.GetOwner(); owner != "" && owner != a.chosenServer().GetUserId() {
		asker = style.T("conversations.user")
		for _, u := range a.users().value {
			if u.GetId() == owner {
				asker = cmpOr(userName(u), asker)
			}
		}
	}
	assistant := isAssistantConversation(s)
	ex := st.exchange
	if ex != nil && ex.conversation != id {
		ex = nil
	}
	messages := res.value.GetMessages()
	sending := ex != nil && ex.err == nil
	// Only the caller's own messages are sent again, here.
	own := (s.GetOwner() == "" || s.GetOwner() == a.chosenServer().GetUserId()) && !assistant
	ui.Column().Style(mygostyle.Gap(24), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		for i, m := range messages {
			user := m.GetRole() == pluginv1.AiRole_AI_ROLE_USER
			context, text := partedMessage(user && assistant, m.GetText())
			var who *modelOption
			if !user {
				who = &model
			}
			var retry func()
			if user && m.GetError() != "" && own && !sending {
				retry = func() { a.sendAiMessage(id, text) }
			}
			a.conversationBubble(strconv.Itoa(i), who, asker, context, text, false, m, retry)
		}
		// A failed message shows as the conversation kept it.
		if sending {
			a.conversationBubble("sending", nil, asker, "", ex.text, false, nil, nil)
			a.conversationBubble("answer", &model, asker, "", ex.answer, true, nil, nil)
		}
	})
	// A failure the conversation did not keep, as one before the message
	// reached the model.
	kept := len(messages) > 0 && messages[len(messages)-1].GetRole() == pluginv1.AiRole_AI_ROLE_USER &&
		messages[len(messages)-1].GetError() != ""
	if ex != nil && ex.err != nil && !kept {
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			style.Text(ui.Text(errorMessage(ex.err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger))).Selectable()
			smallButton(style.T("conversations.retry"), false, func() {
				a.sendAiMessage(id, ex.text)
			})
		})
	}
	end := ui.Column().Key("conversation-end").Style(mygostyle.Align(mygostyle.Stretch))
	end.Children(func() {
		a.composer("message", &st.text, style.T("conversations.placeholder", "model", model.label),
			style.T("conversations.send"), sending, false, func() {
				text := strings.TrimSpace(st.text)
				st.text = ""
				a.sendAiMessage(id, text)
				a.dirty()
			})
	})
	// The end in view as messages come and the answer grows.
	shown := fmt.Sprint(id, len(messages), ex != nil)
	if ex != nil {
		shown += ex.text + ex.answer
	}
	if shown != st.shown {
		st.shown = shown
		end.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	ui.Row().Children(func() {
		dangerButton(style.T("conversations.delete"), st.deleting, func() {
			st.confirming = true
		})
	})
	if st.deleteErr != nil {
		dangerText(errorMessage(st.deleteErr))
	}
	ui.AlertDialog(bindBool(&st.confirming), style.T("conversations.deleteConfirm"), style.T("conversations.deleteMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("conversations.delete"), OnClick: func() {
			st.deleting, st.deleteErr = true, nil
			svc := a.aiConversationService(a.chosenServer().GetId())
			go func() {
				_, err := svc.DeleteAiConversation(a.ctx, systemv1.DeleteAiConversationRequest_builder{Id: &id}.Build())
				a.opts.Update(func() {
					st.deleting, st.deleteErr = false, err
					if err == nil {
						st.reload++
						a.router.Replace(aiPath(""))
					}
				})
			}()
			a.dirty()
		}},
	)
}

// conversationBubble builds a message of a conversation, as the web UI's:
// the user's on the right under who asked, the model's on the left under
// the model as the picker's rows show it, each short of the other side;
// the context line of a user's message to the assistant above its text,
// and the bar copying it and telling its time under it, once answered; why
// the model did not answer a user's message under it, with retry sending
// it again when there is one.
func (a *App) conversationBubble(key string, who *modelOption, asker, context, text string, pending bool,
	m *pluginv1.AgentMessage, retry func(),
) {
	colors := style.Colors()
	user := who == nil
	rowAttrs := []mygostyle.Attr{mygostyle.Gap(4), mygostyle.Width(mygostyle.Fill)}
	if user {
		rowAttrs = append(rowAttrs, mygostyle.Align(mygostyle.End), mygostyle.Padding(0, 0, 0, 96))
	} else {
		rowAttrs = append(rowAttrs, mygostyle.Align(mygostyle.Start), mygostyle.Padding(0, 96, 0, 0))
	}
	row := ui.Column().Key("message-" + key).Style(rowAttrs...)
	row.Children(func() {
		if who != nil {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 4), mygostyle.MaxWidth(mygostyle.Percent(100))).Children(func() {
				modelLabel(*who, style.Color(colors.TextPrimary))
			})
		} else {
			style.Text(ui.Text(asker), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextTertiary)), mygostyle.Padding(0, 4))
		}
		bubbleAttrs := []mygostyle.Attr{mygostyle.MaxWidth(672), mygostyle.Padding(8, 12), mygostyle.Radius(design.RadiusLg), mygostyle.Background(style.Color(colors.Surface))}
		if !user {
			bubbleAttrs = append(bubbleAttrs, mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Accent).Alpha(0.5)), mygostyle.BorderStyle(mygostyle.Dashed))
		}
		b := ui.Column().Style(bubbleAttrs...)
		b.Children(func() {
			if context != "" {
				style.Text(ui.Text(context), style.Type().Caption).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.TextColor(style.Color(colors.TextTertiary))).Selectable()
				ui.Box().Style(mygostyle.Height(1), mygostyle.Width(mygostyle.Fill), mygostyle.Margin(6, 0), mygostyle.Background(style.Color(colors.Border)))
			}
			shown := text
			if shown == "" && pending {
				shown = "…"
			}
			style.Text(ui.Text(shown), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
		})
		if !pending && text != "" {
			var at time.Time
			if m.HasTime() {
				at = m.GetTime().AsTime()
			}
			a.messageBar("conversation-"+key, text, at)
		}
		if failed := m.GetError(); user && failed != "" {
			ui.Row().Key("error").Style(mygostyle.Gap(12), mygostyle.Padding(0, 4), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.End), mygostyle.Wrap(true)).Children(func() {
				footnote(failed, true)
				if retry != nil {
					smallButton(style.T("conversations.retry"), false, retry)
				}
			})
		}
	})
}

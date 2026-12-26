package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	assistantv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/assistant/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// aiState is the state of the settings' AI (docs/clients.md §6.3.13).
type aiState struct {
	providers task[[]*pluginv1.AiProvider]
	// models are those of the provider whose page shows.
	models task[[]*pluginv1.AiModel]

	// The server's assistant settings: those loaded, the draft of them
	// and the settings it started from, and its saving.
	assistant task[*assistantv1.GetAssistantSettingsResponse]
	draft     *assistantv1.AssistantSettings
	draftOf   *assistantv1.AssistantSettings
	// numbers are the texts typed in its fields of numbers.
	numbers map[string]string
	saving  bool
	saved   bool
	saveErr error

	// A provider's page: its API key typed, its saving and signing out.
	apiKey     string
	keySaved   bool
	keyBusy    bool
	keyErr     error
	signingOut bool
	signOutErr error
	confirming bool
	login      aiLogin
	copied     string

	conv convState
}

// aiLogin is a provider's OAuth login, followed as it runs.
type aiLogin struct {
	provider, id string
	state        *systemv1.WatchAiLoginResponse
	err          error
	starting     bool
	answering    bool
	stop         context.CancelFunc
	// answer is the value typed or chosen for the prompt promptID.
	answer, promptID string
}

// isNoAiGateway reports whether an error says that no AI gateway plugin
// runs.
func isNoAiGateway(err error) bool { return connect.CodeOf(err) == connect.CodeFailedPrecondition }

func aiPath(provider string) string {
	if provider == "" {
		return "/settings/ai"
	}
	return "/settings/ai?" + url.Values{"id": {provider}}.Encode()
}

// aiSection builds the settings' AI, as the web UI's: the assistant's
// settings and the providers, or a provider's page.
func (a *App) aiSection(r *ui.Route) {
	if id := r.Query("id"); id != "" {
		a.aiProviderPage(id)
		return
	}
	if id := r.Query("conversation"); id != "" {
		a.conversationPage(id)
		return
	}
	a.aiProviders()
}

func (a *App) aiProviderList() *task[[]*pluginv1.AiProvider] {
	st := &a.settingsState.admin.ai
	return adminTask(a, &st.providers, "ai-providers", func(ctx context.Context, s string) ([]*pluginv1.AiProvider, error) {
		res, err := a.aiProviderService(s).ListAiProviders(ctx, &systemv1.ListAiProvidersRequest{})
		return res.GetProviders(), err
	})
}

// providerNames are the names of the AI providers by their IDs.
func (a *App) providerNames() map[string]string {
	names := map[string]string{}
	for _, p := range a.aiProviderList().value {
		names[p.GetId()] = p.GetName()
	}
	return names
}

// credentialOf is where a provider's credential comes from, or that it has
// none.
func credentialOf(p *pluginv1.AiProvider) string {
	switch {
	case !p.GetAvailable():
		return style.T("ai.notSignedIn")
	case p.GetCredential() == pluginv1.AiCredential_AI_CREDENTIAL_OAUTH:
		return style.T("ai.signedIn", "label", cmpOr(p.GetOauthLabel(), p.GetName()))
	case p.GetCredential() == pluginv1.AiCredential_AI_CREDENTIAL_API_KEY:
		return style.T("ai.apiKeyStored")
	}
	return style.T("ai.fromSource", "source", p.GetSource())
}

func (a *App) aiProviders() {
	sectionHeader(style.T("settings.ai"), style.T("ai.message"))
	providers := a.aiProviderList()
	a.assistantServerSettings()
	if isNoAiGateway(providers.err) {
		group("no-gateway", "", style.T("ai.noGatewayFooter"), func(g *settingsGroup) {
			g.link("plugins", "plugins", mygostyle.RGB(0xAF, 0x52, 0xDE), style.T("ai.noGateway"), style.T("ai.noGatewayDetail"), true, func() {
				a.router.Push(pluginsPath("", false))
			})
		})
		return
	}
	models := a.aiModels()
	byName := func(x, y *pluginv1.AiProvider) int {
		return strings.Compare(strings.ToLower(x.GetName()), strings.ToLower(y.GetName()))
	}
	var added, others []*pluginv1.AiProvider
	for _, p := range providers.value {
		if p.GetAvailable() {
			added = append(added, p)
		} else {
			others = append(others, p)
		}
	}
	slices.SortFunc(added, byName)
	slices.SortFunc(others, byName)
	group("providers", style.T("ai.providers"), style.T("ai.providersFooter"), func(g *settingsGroup) {
		for _, p := range added {
			n := 0
			for _, m := range models.value {
				if m.GetProvider() == p.GetId() {
					n++
				}
			}
			detail := []string{credentialOf(p), style.T("ai.modelCount", "count", n)}
			if p.GetCustom() {
				detail = append(detail, style.T("ai.custom"))
			}
			g.link("provider-"+p.GetId(), "key", mygostyle.RGB(0x34, 0xC7, 0x59), p.GetName(), strings.Join(detail, " · "), true, func() {
				a.router.Push(aiPath(p.GetId()))
			})
		}
		if providers.loaded && providers.err == nil && len(added) == 0 {
			g.note(style.T("ai.noProviders"), false)
		}
		if providers.err != nil {
			g.note(errorMessage(providers.err), true)
		}
		if len(others) > 0 {
			g.row(style.T("ai.addProvider"), "", nil, func() {
				options := make([]modelOption, 0, len(others))
				for _, p := range others {
					var ways []string
					if p.GetApiKey() {
						ways = append(ways, style.T("ai.apiKey"))
					}
					if p.GetOauth() {
						ways = append(ways, style.T("ai.oauth"))
					}
					if p.GetCustom() {
						ways = append(ways, style.T("ai.custom"))
					}
					options = append(options, modelOption{value: p.GetId(), label: p.GetName(), detail: strings.Join(ways, " · "), provider: p.GetId()})
				}
				chosen := ""
				modelPicker(style.T("ai.addProvider"), style.T("ai.chooseProvider"), &chosen, options, false, 256, func(v string) {
					a.router.Push(aiPath(v))
				})
			})
		}
	})
	a.aiConversations()
}

func (a *App) aiProviderPage(id string) {
	st := &a.settingsState.admin.ai
	colors := style.Colors()
	a.backTo(style.T("settings.ai"), aiPath(""))
	providers := a.aiProviderList()
	i := slices.IndexFunc(providers.value, func(p *pluginv1.AiProvider) bool { return p.GetId() == id })
	if i < 0 {
		sectionHeader(id, "")
		switch {
		case providers.err != nil:
			dangerText(errorMessage(providers.err))
		case providers.loaded:
			style.Text(ui.Text(style.T("ai.providerGone")), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		}
		return
	}
	p := providers.value[i]
	if st.login.provider != id {
		a.stopLogin()
		st.login = aiLogin{provider: id}
		st.apiKey, st.keySaved, st.keyErr, st.signOutErr = "", false, nil, nil
	}
	sectionHeader(p.GetName(), credentialOf(p))
	if p.GetOauth() {
		a.oauthLogin(p)
	}
	if p.GetApiKey() {
		a.apiKeyGroup(p)
	}
	if p.GetCredential() != pluginv1.AiCredential_AI_CREDENTIAL_UNSPECIFIED {
		a.aiSignOut(p)
	}
	a.providerModels(p)
}

func (a *App) apiKeyGroup(p *pluginv1.AiProvider) {
	st := &a.settingsState.admin.ai
	stored := p.GetCredential() == pluginv1.AiCredential_AI_CREDENTIAL_API_KEY
	footer := style.T("ai.apiKeyFooter")
	if stored {
		footer = style.T("ai.apiKeyReplaceFooter")
	}
	group("api-key", style.T("ai.apiKey"), footer, func(g *settingsGroup) {
		g.row(style.T("ai.apiKey"), "", nil, func() {
			sig := bindSignal(&st.apiKey, func(string) {
				st.keySaved = false
				a.dirty()
			})
			in := ui.TextInput(sig).Password(true)
			if stored {
				in = in.Placeholder("••••••••")
			}
			in.Key("api-key").Style(mygostyle.Width(288)).Label(style.T("ai.apiKey"))
		})
		g.block(func() {
			ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				label := style.T("action.save")
				if st.keyBusy {
					label = "…"
				}
				key := strings.TrimSpace(st.apiKey)
				ui.PrimaryButton(label).Disabled(key == "" || st.keyBusy).OnClick(func() {
					provider := p.GetId()
					st.keyBusy, st.keyErr = true, nil
					a.aiAction(func(ctx context.Context, s systemv1connect.AiProviderServiceClient) error {
						_, err := s.SetAiApiKey(ctx, systemv1.SetAiApiKeyRequest_builder{Provider: &provider, Key: &key}.Build())
						return err
					}, func(err error) {
						st.keyBusy, st.keyErr = false, err
						if err == nil {
							st.apiKey, st.keySaved = "", true
						}
					})
					a.dirty()
				})
				if st.keySaved {
					secondaryText(style.T("ai.apiKeySaved"))
				}
				if st.keyErr != nil {
					dangerText(errorMessage(st.keyErr))
				}
			})
		})
	})
}

// aiAction runs a change of the AI providers in the background; done
// takes its result on the main thread, and the providers and models load
// again.
func (a *App) aiAction(fn func(ctx context.Context, s systemv1connect.AiProviderServiceClient) error, done func(err error)) {
	s := a.aiProviderService(a.chosenServer().GetId())
	go func() {
		err := fn(a.ctx, s)
		a.opts.Update(func() {
			done(err)
			a.settingsState.admin.reload++
		})
	}()
}

func (a *App) aiSignOut(p *pluginv1.AiProvider) {
	st := &a.settingsState.admin.ai
	action := style.T("ai.removeKey")
	if p.GetCredential() == pluginv1.AiCredential_AI_CREDENTIAL_OAUTH {
		action = style.T("ai.signOut")
	}
	ui.Row().Children(func() {
		dangerButton(action, st.signingOut, func() {
			st.confirming = true
		})
	})
	if st.signOutErr != nil {
		dangerText(errorMessage(st.signOutErr))
	}
	ui.AlertDialog(bindBool(&st.confirming), action, style.T("ai.signOutFooter"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: action, OnClick: func() {
			provider := p.GetId()
			st.signingOut, st.signOutErr = true, nil
			a.aiAction(func(ctx context.Context, s systemv1connect.AiProviderServiceClient) error {
				_, err := s.LogoutAi(ctx, systemv1.LogoutAiRequest_builder{Provider: &provider}.Build())
				return err
			}, func(err error) { st.signingOut, st.signOutErr = false, err })
			a.dirty()
		}},
	)
}

// stopLogin stops following the login under way, if any.
func (a *App) stopLogin() {
	if l := &a.settingsState.admin.ai.login; l.stop != nil {
		l.stop()
		l.stop = nil
	}
}

// startLogin starts a provider's OAuth login and follows it until it
// ends, the providers and models loading again then.
func (a *App) startLogin(provider string) {
	st := &a.settingsState.admin.ai
	a.stopLogin()
	st.login = aiLogin{provider: provider, starting: true}
	s := a.aiProviderService(a.chosenServer().GetId())
	ctx, stop := context.WithCancel(a.ctx)
	st.login.stop = stop
	mine := func() bool { return st.login.provider == provider && st.login.stop != nil && ctx.Err() == nil }
	go func() {
		res, err := s.StartAiLogin(ctx, systemv1.StartAiLoginRequest_builder{Provider: &provider}.Build())
		id := res.GetLoginId()
		a.opts.Update(func() {
			if !mine() {
				return
			}
			st.login.starting, st.login.err, st.login.id = false, err, id
		})
		if err != nil {
			return
		}
		stream, err := s.WatchAiLogin(ctx, systemv1.WatchAiLoginRequest_builder{LoginId: &id}.Build())
		if err == nil {
			for {
				m, rerr := stream.Receive()
				if rerr != nil {
					if !errors.Is(rerr, io.EOF) {
						err = rerr
					}
					break
				}
				a.opts.Update(func() {
					if mine() {
						st.login.state = m
					}
				})
			}
			_ = stream.Close()
		}
		a.opts.Update(func() {
			if ctx.Err() != nil {
				return
			}
			if mine() && err != nil {
				st.login.err = err
			}
			a.settingsState.admin.reload++
		})
	}()
}

// oauthLogin builds a provider's OAuth login, as the web UI's: started
// here, then followed in a sheet as it shows pages and codes and asks
// questions, until it ends.
func (a *App) oauthLogin(p *pluginv1.AiProvider) {
	st := &a.settingsState.admin.ai
	l := &st.login
	label := cmpOr(p.GetOauthLabel(), p.GetName())
	footer := ""
	if p.GetSubscription() {
		footer = style.T("ai.subscriptionFooter")
	}
	group("oauth", style.T("ai.oauth"), footer, func(g *settingsGroup) {
		detail := ""
		if p.GetCredential() == pluginv1.AiCredential_AI_CREDENTIAL_OAUTH {
			detail = style.T("ai.signInAgain")
		}
		g.row(style.T("ai.signInWith", "label", label), detail, nil, func() {
			text := style.T("ai.signIn")
			if l.starting {
				text = "…"
			}
			smallButton(text, l.starting || l.id != "", func() {
				a.startLogin(p.GetId())
			})
		})
		if l.err != nil && l.id == "" {
			g.note(errorMessage(l.err), true)
		}
	})
	if l.id != "" {
		a.loginSheet(p, label)
	}
}

// loginSheet builds the sheet a provider's sign-in runs in once started:
// its steps, what it asks, and how it ended; closing it while it runs
// cancels it.
func (a *App) loginSheet(p *pluginv1.AiProvider, label string) {
	l := &a.settingsState.admin.ai.login
	state := l.state.GetState()
	running := (l.state == nil || state == pluginv1.AiLoginState_AI_LOGIN_STATE_RUNNING) && l.err == nil
	closeLogin := func() {
		id := l.id
		a.stopLogin()
		*l = aiLogin{provider: p.GetId()}
		if running {
			a.aiAction(func(ctx context.Context, s systemv1connect.AiProviderServiceClient) error {
				_, err := s.CancelAiLogin(ctx, systemv1.CancelAiLoginRequest_builder{LoginId: &id}.Build())
				return err
			}, func(err error) {
				if err != nil && l.provider == p.GetId() && l.id == "" {
					l.err = err
				}
			})
		}
		a.dirty()
	}
	open := true
	formSheet(&open, nil, style.T("ai.signInWith", "label", label), func() {
		group("login", "", "", func(g *settingsGroup) {
			for i, e := range l.state.GetEvents() {
				a.loginEvent(g, i, e)
			}
			if pr := l.state.GetPrompt(); running && pr != nil {
				a.loginPrompt(g, pr)
			}
			switch {
			case running:
				g.note(style.T("ai.waiting"), false)
			case state == pluginv1.AiLoginState_AI_LOGIN_STATE_SUCCEEDED:
				g.note(style.T("ai.loginSucceeded"), false)
			case state == pluginv1.AiLoginState_AI_LOGIN_STATE_FAILED:
				g.note(cmpOr(l.state.GetError(), style.T("ai.loginFailed")), true)
			case state == pluginv1.AiLoginState_AI_LOGIN_STATE_CANCELED:
				g.note(style.T("ai.loginCanceled"), false)
			}
			if l.err != nil {
				g.note(errorMessage(l.err), true)
			}
		})
	}, func() {
		if running {
			secondaryButton("", style.T("action.cancel")).OnClick(closeLogin)
		} else {
			ui.PrimaryButton(style.T("keys.done")).OnClick(closeLogin)
		}
	})
}

// loginEvent builds what a login shows: a message with its links, a page
// to open, a code to enter on a page, or its progress.
func (a *App) loginEvent(g *settingsGroup, i int, e *pluginv1.AiLoginEvent) {
	colors := style.Colors()
	link := func(k, label, href string) {
		hovered := ui.NewSignal(false)
		b := ui.ButtonBase().Key(k).Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Cursor(mygostyle.CursorPointer)).Label(label)
		b.OnHover(hovered.Set)
		b.Children(func() {
			style.Text(ui.Text(label), style.Type().Callout).Style(
				mygostyle.TextColor(style.Color(colors.AccentText)),
				hoverStyle(hovered, mygostyle.Underline(true)),
			)
		})
		b.OnClick(func() {
			_ = a.opts.OpenURL(href)
		})
	}
	g.divider()
	ui.Column().Key(key("event", i)).Style(mygostyle.Padding(10, 16), mygostyle.Gap(6)).Children(func() {
		switch {
		case e.HasInfo():
			info := e.GetInfo()
			style.Text(ui.Text(info.GetMessage()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			for j, l := range info.GetLinks() {
				link(key("link", j), cmpOr(l.GetLabel(), l.GetUrl()), l.GetUrl())
			}
		case e.HasUrl():
			u := e.GetUrl()
			if u.GetInstructions() != "" {
				style.Text(ui.Text(u.GetInstructions()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			}
			ui.Row().Children(func() {
				ui.Button(style.T("ai.openPage")).OnClick(func() {
					_ = a.opts.OpenURL(u.GetUrl())
				})
			})
			a.copyableURL(u.GetUrl())
		case e.HasDeviceCode():
			d := e.GetDeviceCode()
			style.Text(ui.Text(style.T("ai.enterCode")), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			ui.Box().Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Padding(6, 12), mygostyle.Radius(6), mygostyle.Background(style.Color(colors.SurfaceRaised))).Children(func() {
				style.Text(ui.Text(d.GetUserCode()), style.Type().Title3).Style(mygostyle.Font("SF Mono, Menlo, monospace"), mygostyle.LetterSpacing(2), mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
			})
			link("verify", d.GetVerificationUri(), d.GetVerificationUri())
		case e.HasProgress():
			style.Text(ui.Text(e.GetProgress()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		}
	})
}

// copyableURL builds a long address on one line, cut to fit, with a
// button copying it.
func (a *App) copyableURL(u string) {
	c := ui.Current()
	st := &a.settingsState.admin.ai
	colors := style.Colors()
	ui.Row().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Children(func() {
		style.Text(ui.Text(u), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0)).Tooltip(u)
		icon, label := "copy", style.T("ai.copyLink")
		if st.copied == u {
			icon, label = "check", style.T("users.copied")
		}
		hovered := ui.NewSignal(false)
		b := ui.ButtonBase().Key("copy-link").Style(
			mygostyle.Width(32), mygostyle.Height(32), mygostyle.NoShrink(true), mygostyle.Radius(8),
			mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center),
			mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
		).Label(style.T("ai.copyLink")).Tooltip(label)
		b.OnHover(hovered.Set)
		b.Children(func() {
			ui.Icon(style.Icon(icon, false)).Style(
				mygostyle.Width(16), mygostyle.Height(16),
				mygostyle.Dynamic(func() mygostyle.Attr {
					if hovered.Get() {
						return mygostyle.TextColor(style.Color(colors.TextPrimary))
					}
					return mygostyle.TextColor(style.Color(colors.TextSecondary))
				}),
			)
		})
		b.OnClick(func() {
			c.WriteClipboard(u)
			st.copied = u
			a.dirty()
		})
	})
}

// loginPrompt builds a login's question: text, a secret, a choice, or the
// code of a page whose redirect could not reach the plugin.
func (a *App) loginPrompt(g *settingsGroup, pr *pluginv1.AiLoginPrompt) {
	l := &a.settingsState.admin.ai.login
	colors := style.Colors()
	kind := pr.GetKind()
	if l.promptID != pr.GetId() {
		l.promptID, l.answer = pr.GetId(), ""
		if kind == pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_SELECT && len(pr.GetOptions()) > 0 {
			l.answer = pr.GetOptions()[0].GetId()
		}
	}
	label := cmpOr(pr.GetMessage(), style.T("ai.answer"))
	g.divider()
	ui.Column().Key("prompt-"+pr.GetId()).Style(mygostyle.Padding(10, 16), mygostyle.Gap(8)).Children(func() {
		style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary))).Selectable()
		if kind == pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_SELECT {
			var ids, labels []string
			for _, o := range pr.GetOptions() {
				ids = append(ids, o.GetId())
				if o.GetDescription() != "" {
					labels = append(labels, o.GetLabel()+" — "+o.GetDescription())
				} else {
					labels = append(labels, o.GetLabel())
				}
			}
			ui.Row().Children(func() {
				chooseString(label, &l.answer, ids, labels)
			})
		} else {
			in := ui.TextInput(bindStringDirty(&l.answer)).Placeholder(pr.GetPlaceholder())
			if kind == pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_SECRET {
				in = in.Password(true)
			}
			in.Key("answer").Label(label)
		}
		if kind == pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_MANUAL_CODE {
			style.Text(ui.Text(style.T("ai.manualCode")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		}
		ui.Row().Children(func() {
			text := style.T("ai.submit")
			if l.answering {
				text = "…"
			}
			value := strings.TrimSpace(l.answer)
			ui.PrimaryButton(text).Disabled(value == "" || l.answering).OnClick(func() {
				id, prompt, provider := l.id, pr.GetId(), l.provider
				l.answering, l.err = true, nil
				a.aiAction(func(ctx context.Context, s systemv1connect.AiProviderServiceClient) error {
					_, err := s.AnswerAiLogin(ctx, systemv1.AnswerAiLoginRequest_builder{LoginId: &id, PromptId: &prompt, Value: &value}.Build())
					return err
				}, func(err error) {
					if l.provider == provider {
						l.answering, l.err = false, err
					}
				})
				a.dirty()
			})
		})
	})
}

func (a *App) providerModels(p *pluginv1.AiProvider) {
	st := &a.settingsState.admin.ai
	colors := style.Colors()
	id := p.GetId()
	models := adminTask(a, &st.models, "ai-provider-models", func(ctx context.Context, s string) ([]*pluginv1.AiModel, error) {
		res, err := a.aiProviderService(s).ListAiModels(ctx, systemv1.ListAiModelsRequest_builder{Provider: &id}.Build())
		return res.GetModels(), err
	}, id)
	footer := ""
	if !p.GetAvailable() {
		footer = style.T("ai.modelsFooter")
	}
	group("models", style.T("ai.models"), footer, func(g *settingsGroup) {
		if len(models.value) > 0 {
			g.divider()
			// Providers list up to hundreds of models; the list scrolls
			// within the group.
			ui.ScrollView().Key("models").Style(mygostyle.MaxHeight(448)).Children(func() {
				ui.Column().Children(func() {
					for i, m := range models.value {
						if i > 0 {
							ui.Box().Style(mygostyle.Height(1), mygostyle.Margin(0, 0, 0, 16), mygostyle.Background(style.Color(colors.Border)))
						}
						ui.Column().Key(m.GetId()).Style(mygostyle.Padding(10, 16), mygostyle.Gap(2)).Children(func() {
							style.Text(ui.Text(cmpOr(m.GetName(), m.GetId())), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
							if d := modelDetail(m); d != "" {
								style.Text(ui.Text(d), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary))).Selectable()
							}
						})
					}
				})
			})
		}
		if models.loaded && models.err == nil && len(models.value) == 0 {
			g.note(style.T("ai.noModels"), false)
		}
		if models.err != nil {
			g.note(errorMessage(models.err), true)
		}
	})
}

// modelDetail is a model's details on one line, as the web UI's: its ID
// when it has a name, its context window, reasoning, images and cost.
func modelDetail(m *pluginv1.AiModel) string {
	var parts []string
	if m.GetName() != "" && m.GetId() != m.GetName() {
		parts = append(parts, m.GetId())
	}
	if w := m.GetContextWindow(); w > 0 {
		parts = append(parts, style.T("ai.contextWindow", "tokens", compactNumber(w)))
	}
	if m.GetReasoning() {
		parts = append(parts, style.T("ai.reasoning"))
	}
	if m.GetImages() {
		parts = append(parts, style.T("ai.images"))
	}
	if cost := m.GetCost(); cost.GetInput() > 0 || cost.GetOutput() > 0 {
		parts = append(parts, style.T("ai.cost", "input", dollars(cost.GetInput()), "output", dollars(cost.GetOutput())))
	}
	return strings.Join(parts, " · ")
}

// compactNumber is a count in the compact notation, as 128K or 1M: two
// significant digits under a hundred of the unit.
func compactNumber(n int64) string {
	units := []struct {
		size   float64
		suffix string
	}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}}
	for _, u := range units {
		if float64(n) >= u.size {
			v := float64(n) / u.size
			if v < 100 {
				p := math.Pow(10, 1-math.Floor(math.Log10(v)))
				v = math.Round(v*p) / p
			} else {
				v = math.Round(v)
			}
			return strconv.FormatFloat(v, 'f', -1, 64) + u.suffix
		}
	}
	return strconv.FormatInt(n, 10)
}

func dollars(v float64) string { return fmt.Sprintf("$%.2f", v) }

// assistantServerSettings builds the server's assistant settings, in its
// AI settings, as the web UI's (docs/assistant.md §10).
func (a *App) assistantServerSettings() {
	st := &a.settingsState.admin.ai
	res := adminTask(a, &st.assistant, "assistant-settings", func(ctx context.Context, s string) (*assistantv1.GetAssistantSettingsResponse, error) {
		return a.assistantService(s).GetAssistantSettings(ctx, &assistantv1.GetAssistantSettingsRequest{})
	})
	if res.err != nil {
		dangerText(errorMessage(res.err))
		return
	}
	settings := res.value.GetSettings()
	if settings == nil {
		return
	}
	if st.draftOf != settings {
		st.draftOf, st.draft, st.numbers = settings, proto.CloneOf(settings), map[string]string{}
	}
	d := st.draft
	t := func(k string) string { return style.T(k) }
	off := !d.GetEnabled()
	changed := !proto.Equal(d, settings)
	a.guardUnsaved(changed, func() { st.draft, st.numbers = proto.CloneOf(settings), map[string]string{} })
	switchRow := func(g *settingsGroup, label, detail string, on bool, disabled bool, set func(bool)) {
		g.switchRowOf(label, detail, &on, disabled, func(v bool) {
			set(v)
			st.saved = false
		})
	}
	group("assistant", t("assistant.server"), "", func(g *settingsGroup) {
		switchRow(g, t("assistant.enabled"), t("assistant.enabledDetail"), d.GetEnabled(), false, d.SetEnabled)
		g.row(t("assistant.model"), "", nil, func() {
			options := append([]modelOption{{label: t("assistant.noModel")}}, modelOptions("ai/", a.aiModels().value, a.providerNames())...)
			model := d.GetModel()
			modelPicker(t("assistant.model"), t("assistant.noModel"), &model, options, off, 288, func(v string) {
				d.SetModel(v)
				st.saved = false
			})
		})
		switchRow(g, t("assistant.codeMode"), t("assistant.codeModeDetail"), d.GetCodeMode(), off || d.GetModel() == "", d.SetCodeMode)
		g.row(t("assistant.aiAccess"), "", nil, func() {
			values := []assistantv1.AssistantAccess{
				assistantv1.AssistantAccess_ASSISTANT_ACCESS_ALL,
				assistantv1.AssistantAccess_ASSISTANT_ACCESS_ADMINISTRATORS,
				assistantv1.AssistantAccess_ASSISTANT_ACCESS_SELECTED,
			}
			i := max(0, slices.Index(values, d.GetAiAccess()))
			labels := []string{t("assistant.accessAll"), t("assistant.accessAdmins"), t("assistant.accessSelected")}
			chosen := labels[i]
			selectOf(&chosen, labels, func(v string) {
				d.SetAiAccess(values[slices.Index(labels, v)])
				st.saved = false
			}).Style(mygostyle.MinWidth(200)).Label(t("assistant.aiAccess")).Disabled(off || d.GetModel() == "")
		})
		if d.GetAiAccess() == assistantv1.AssistantAccess_ASSISTANT_ACCESS_SELECTED {
			g.divider()
			ui.Row().Key("ai-users").Style(mygostyle.Padding(12, 16), mygostyle.GapX(20), mygostyle.GapY(8), mygostyle.Wrap(true)).Children(func() {
				for _, u := range a.users().value {
					on := slices.Contains(d.GetAiUserIds(), u.GetId())
					ui.Checkbox(bindBoolChange(&on, func(v bool) {
						ids := slices.DeleteFunc(slices.Clone(d.GetAiUserIds()), func(x string) bool { return x == u.GetId() })
						if v {
							ids = append(ids, u.GetId())
						}
						d.SetAiUserIds(ids)
						st.saved = false
					}), userName(u)).Key("user-" + u.GetId())
				}
			})
		}
		g.row(t("assistant.idleMinutes"), "", nil, func() {
			optionalNumber(st.numbers, t("assistant.idleMinutes"), "30", float64(d.GetIdleMinutes()), 1, 1440, true, false, func(v float64) {
				d.SetIdleMinutes(int32(v))
				st.saved = false
			})
		})
		g.row(t("assistant.retentionDays"), "", nil, func() {
			optionalNumber(st.numbers, t("assistant.retentionDays"), "30", float64(d.GetRetentionDays()), 1, 3650, true, false, func(v float64) {
				d.SetRetentionDays(int32(v))
				st.saved = false
			})
		})
		switchRow(g, t("assistant.serverMemory"), t("assistant.serverMemoryDetail"), d.GetMemory(), off, d.SetMemory)
		switchRow(g, t("assistant.hints"), t("assistant.hintsDetail"), d.GetHints(), off, d.SetHints)
	})
	a.assistantSpeech(d, res.value, off)
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		label := t("action.save")
		if st.saving {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!changed || st.saving).OnClick(func() {
			draft := proto.CloneOf(d)
			server := a.chosenServer().GetId()
			st.saving, st.saveErr = true, nil
			go func() {
				_, err := a.assistantService(server).UpdateAssistantSettings(a.ctx, assistantv1.UpdateAssistantSettingsRequest_builder{Settings: draft}.Build())
				a.opts.Update(func() {
					st.saving, st.saveErr, st.saved = false, err, err == nil
					if err == nil {
						a.settingsState.admin.reload++
					}
				})
			}()
			a.dirty()
		})
		if changed {
			ui.Button(t("action.cancel")).OnClick(func() {
				st.draft, st.numbers = proto.CloneOf(settings), map[string]string{}
				a.dirty()
			})
		}
		if st.saved && !changed {
			secondaryText(t("assistant.saved"))
		}
		if st.saveErr != nil {
			dangerText(errorMessage(st.saveErr))
		}
	})
}

// assistantSpeech builds the recognizer and voice of each language and the
// timing of turns.
func (a *App) assistantSpeech(d *assistantv1.AssistantSettings, res *assistantv1.GetAssistantSettingsResponse, off bool) {
	c := ui.Current()
	st := &a.settingsState.admin.ai
	t := func(k string) string { return style.T(k) }
	engines := func(es []*assistantv1.VoiceEngine) (ids, labels []string) {
		ids, labels = []string{""}, []string{t("assistant.firstReady")}
		for _, e := range es {
			ids, labels = append(ids, e.GetId()), append(labels, cmpOr(e.GetName(), e.GetId()))
		}
		return ids, labels
	}
	recognizers, recognizerLabels := engines(res.GetRecognizers())
	voices, voiceLabels := engines(res.GetVoices())
	set := func(i int, fn func(s *assistantv1.AssistantSpeech)) {
		speech := slices.Clone(d.GetSpeech())
		s := proto.CloneOf(speech[i])
		fn(s)
		speech[i] = s
		d.SetSpeech(speech)
		st.saved = false
	}
	group("speech", t("assistant.speech"), t("assistant.speechFooter"), func(g *settingsGroup) {
		for i, s := range d.GetSpeech() {
			g.divider()
			ui.Row().Key(key("speech", i)).Style(mygostyle.Padding(10, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				lang := s.GetLanguage()
				langSig := bindSignal(&lang, func(v string) {
					set(i, func(s *assistantv1.AssistantSpeech) { s.SetLanguage(strings.TrimSpace(v)) })
					a.dirty()
				})
				ui.TextInput(langSig).Placeholder("en").Key("language").Style(mygostyle.Width(96)).Label(t("assistant.language")).Disabled(off)
				ui.Box().Key("recognizer").Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					v := s.GetRecognizer()
					chooseString(t("assistant.recognizer"), &v, recognizers, recognizerLabels, func(v string) {
						if !off {
							set(i, func(s *assistantv1.AssistantSpeech) { s.SetRecognizer(v) })
						}
					})
				})
				ui.Box().Key("voice").Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					v := s.GetVoice()
					chooseString(t("assistant.voice"), &v, voices, voiceLabels, func(v string) {
						if !off {
							set(i, func(s *assistantv1.AssistantSpeech) { s.SetVoice(v) })
						}
					})
				})
				dangerButton(t("action.delete"), false, func() {
					d.SetSpeech(slices.Delete(slices.Clone(d.GetSpeech()), i, i+1))
					st.saved = false
				})
			})
		}
		if len(res.GetRecognizers()) == 0 && len(res.GetVoices()) == 0 {
			g.link("voice-plugins", "plugins", mygostyle.RGB(0xAF, 0x52, 0xDE), t("assistant.noVoicePlugin"), t("ai.noGatewayDetail"), true, func() {
				a.router.Push(pluginsPath("", false))
			})
		}
		g.block(func() {
			ui.Row().Children(func() {
				ui.Button(t("assistant.addLanguage")).Disabled(off).OnClick(func() {
					lang, _, _ := strings.Cut(c.Locale(), "-")
					d.SetSpeech(append(slices.Clone(d.GetSpeech()), assistantv1.AssistantSpeech_builder{Language: &lang}.Build()))
					st.saved = false
					a.dirty()
				})
			})
		})
		durationRow := func(label, placeholder string, v *durationpb.Duration, lo, hi float64, integer bool, setD func(*durationpb.Duration)) {
			g.row(label, "", nil, func() {
				secs := 0.0
				if v != nil {
					secs = v.AsDuration().Seconds()
				}
				optionalNumber(st.numbers, label, placeholder, secs, lo, hi, integer, off, func(s float64) {
					if s == 0 {
						setD(nil)
					} else {
						setD(durationpb.New(time.Duration(math.Round(s*1000)) * time.Millisecond))
					}
					st.saved = false
				})
			})
		}
		durationRow(t("assistant.longestPause"), "3", d.GetLongestPause(), 0.5, 10, false, d.SetLongestPause)
		durationRow(t("assistant.commitDelay"), "0.7", d.GetCommitDelay(), 0, 3, false, d.SetCommitDelay)
		durationRow(t("assistant.sessionIdle"), "8", d.GetSessionIdle(), 3, 120, true, d.SetSessionIdle)
	})
}

// optionalNumber builds a field of a number between lo and hi, empty for
// 0, which leaves the server's default, placeholder. What is typed stays
// in texts, by label, until it is a number in range, which set takes.
func optionalNumber(texts map[string]string, label, placeholder string, value, lo, hi float64, integer, disabled bool, set func(float64)) {
	dirty := currentDirty()
	text, typing := texts[label]
	if !typing && value != 0 {
		text = strconv.FormatFloat(value, 'f', -1, 64)
	}
	sig := bindSignal(&text, func(v string) {
		texts[label] = v
		t := strings.TrimSpace(v)
		if t == "" {
			set(0)
			dirty()
			return
		}
		n, err := strconv.ParseFloat(t, 64)
		if err != nil || math.IsNaN(n) || n < lo || n > hi || (integer && n != math.Trunc(n)) {
			dirty()
			return
		}
		set(n)
		dirty()
	})
	ui.TextInput(sig).Placeholder(placeholder).Key(label).Style(mygostyle.Width(128)).Label(label).Disabled(disabled)
}

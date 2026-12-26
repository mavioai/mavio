package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable/storage/sqlite/node"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

type testHarness struct {
	plugin    *agentPlugin
	server    *httptest.Server
	lifecycle pluginv1connect.PluginServiceClient
	aiClient  pluginv1connect.AiGatewayServiceClient
	agents    pluginv1connect.AgentSessionServiceClient
	closed    bool
}

func (th *testHarness) close(t *testing.T) {
	t.Helper()
	if th.closed {
		return
	}
	th.closed = true
	th.server.Close()
	if err := th.plugin.close(context.Background()); err != nil {
		t.Errorf("close plugin: %v", err)
	}
}

func startTestPlugin(t *testing.T, providers []*ai.ModelsProvider, dataDir string) *testHarness {
	t.Helper()
	p, err := openPlugin(context.Background(), pluginOptions{
		providers: providers,
		dataDir:   dataDir,
	})
	if err != nil {
		t.Fatalf("openPlugin: %v", err)
	}
	cs := connect.NewServer()
	pluginv1connect.RegisterPluginServiceHandler(cs, p)
	pluginv1connect.RegisterAiGatewayServiceHandler(cs, p.gateway)
	pluginv1connect.RegisterAgentSessionServiceHandler(cs, p.sessions)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, cs)
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = &protocols
	srv.Start()
	var clientProtocols http.Protocols
	clientProtocols.SetUnencryptedHTTP2(true)
	client := &http.Client{Transport: &http.Transport{Protocols: &clientProtocols}}
	cc := connect.NewClient(connecthttp.NewTransport(client, srv.URL))
	th := &testHarness{
		plugin:    p,
		server:    srv,
		lifecycle: pluginv1connect.NewPluginServiceClient(cc),
		aiClient:  pluginv1connect.NewAiGatewayServiceClient(cc),
		agents:    pluginv1connect.NewAgentSessionServiceClient(cc),
	}
	t.Cleanup(func() { th.close(t) })
	return th
}

func errCode(err error) connect.Code {
	if err == nil {
		return 0
	}
	return connect.CodeOf(err)
}

func newFaux(t *testing.T, cfg ai.FauxConfig) *ai.FauxProviderHandle {
	t.Helper()
	f := ai.NewFauxProvider(cfg)
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func fauxMsg(text string, opts ...ai.FauxAssistantMessageOptions) ai.AssistantMessage {
	var o ai.FauxAssistantMessageOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	return ai.FauxAssistantMessage(ai.FauxContentString(text), o)
}

func fauxBlocks(blocks []ai.FauxContentBlock, opts ...ai.FauxAssistantMessageOptions) ai.AssistantMessage {
	var o ai.FauxAssistantMessageOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	return ai.FauxAssistantMessage(ai.FauxContentBlocks(blocks), o)
}

func oauthTestProvider(t *testing.T) *ai.ModelsProvider {
	t.Helper()
	faux := newFaux(t, ai.FauxConfig{ProviderID: "example"})
	base := faux.Provider()
	name := "Example"
	var models []ai.AnyModel
	for _, m := range faux.Models() {
		models = append(models, m)
	}
	return ai.CreateProvider(ai.CreateProviderOptions{
		ID:     "example",
		Name:   &name,
		Models: models,
		Auth: ai.ProviderAuth{
			OAuth: &ai.OAuthAuth{
				Name:           "Example (Pro)",
				IsSubscription: true,
				LoginLabel:     "Sign in with Example Pro",
				Login: func(ctx context.Context, interaction ai.AuthInteraction, _ ai.LoginOptions) (ai.Credential, error) {
					interaction.Notify(ai.AuthURLEvent{
						URL:          "https://example.com/authorize",
						Instructions: "Open the link",
					})
					code, err := interaction.Prompt(ctx, ai.AuthManualCodePrompt{
						Message: "Paste the code",
					})
					if err != nil {
						return ai.Credential{}, err
					}
					cred := ai.Credential{
						Type:    ai.CredentialOAuth,
						Access:  "access-" + code,
						Refresh: "refresh",
					}
					cred.SetExpiresMillis(float64(time.Now().Add(time.Hour).UnixMilli()))
					return cred, nil
				},
				Refresh: func(_ context.Context, cred ai.Credential) (ai.Credential, error) {
					return cred, nil
				},
				ToAuth: func(cred ai.Credential) (ai.ModelAuth, error) {
					return ai.ModelAuth{APIKey: cred.Access}, nil
				},
			},
		},
		API: &ai.ProviderStreams{
			Stream:       base.Stream,
			StreamSimple: base.StreamSimple,
		},
	})
}

func customKeyTestProvider(t *testing.T) *ai.ModelsProvider {
	t.Helper()
	faux := newFaux(t, ai.FauxConfig{ProviderID: "keyed"})
	base := faux.Provider()
	var models []ai.AnyModel
	for _, m := range faux.Models() {
		models = append(models, m)
	}
	return ai.CreateProvider(ai.CreateProviderOptions{
		ID:     "keyed",
		Models: models,
		Auth: ai.ProviderAuth{
			APIKey: &ai.APIKeyAuth{
				Name: "Keyed API key",
				Login: func(context.Context, ai.AuthInteraction) (ai.Credential, error) {
					return ai.Credential{Type: ai.CredentialAPIKey}, nil
				},
				Resolve: func(_ context.Context, input ai.APIKeyAuthInput) (*ai.AuthResult, error) {
					if input.Credential != nil && input.Credential.Key != "" {
						return &ai.AuthResult{
							Auth:          ai.ModelAuth{APIKey: input.Credential.Key},
							Source:        "stored credential",
							SourcePresent: true,
						}, nil
					}
					return nil, nil
				},
			},
		},
		API: &ai.ProviderStreams{
			Stream:       base.Stream,
			StreamSimple: base.StreamSimple,
		},
	})
}

func TestGatewayListsProvidersAndModels(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider(), oauthTestProvider(t)}, "")

	listed, err := th.aiClient.ListAiProviders(ctx, &pluginv1.ListAiProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]*pluginv1.AiProvider)
	for _, p := range listed.GetProviders() {
		byID[p.GetId()] = p
	}
	if !byID["faux"].GetAvailable() {
		t.Errorf("faux available = false, want true")
	}
	ex := byID["example"]
	if !ex.GetOauth() || !ex.GetSubscription() || ex.GetOauthLabel() != "Sign in with Example Pro" || ex.GetAvailable() {
		t.Errorf("example provider = %+v", ex)
	}

	modelsResp, err := th.aiClient.ListAiModels(ctx, pluginv1.ListAiModelsRequest_builder{Provider: new("faux")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range modelsResp.GetModels() {
		ids = append(ids, m.GetId())
	}
	if !slices.Equal(ids, []string{"faux-1"}) {
		t.Errorf("models = %v, want [faux-1]", ids)
	}
	_, err = th.aiClient.ListAiModels(ctx, pluginv1.ListAiModelsRequest_builder{Provider: new("missing")}.Build())
	if got := errCode(err); got != connect.CodeNotFound {
		t.Errorf("missing provider code = %v, want NotFound", got)
	}
}

func TestGatewayCompletes(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	faux.SetResponses([]ai.FauxResponseStep{
		ai.FauxFactoryStep(func(tc ai.TranscriptContext, _ ai.StreamOptions, _ *ai.FauxProviderState, _ *ai.Model) (ai.AssistantMessage, error) {
			var sys string
			for _, m := range tc.Messages() {
				if sm, ok := m.(ai.SystemMessage); ok {
					if st, ok := sm.Content.(ai.SystemText); ok {
						sys = string(st)
					}
				}
			}
			return fauxMsg("system: " + sys), nil
		}),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	res, err := th.aiClient.CompleteAi(ctx, pluginv1.CompleteAiRequest_builder{
		Provider: new("faux"),
		Model:    new("faux-1"),
		System:   new("Translate."),
		Messages: []*pluginv1.AiMessage{
			pluginv1.AiMessage_builder{Role: pluginv1.AiRole_AI_ROLE_USER.Enum(), Text: new("Hallo")}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if res.GetText() != "system: Translate." {
		t.Errorf("text = %q, want %q", res.GetText(), "system: Translate.")
	}
	if res.GetStopReason() != "stop" {
		t.Errorf("stopReason = %q, want stop", res.GetStopReason())
	}
	if res.GetUsage() == nil {
		t.Errorf("usage = nil, want non-nil")
	}
}

func TestGatewayStreamsCompletions(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{
		TokenSize: &ai.FauxTokenSize{Min: new(2), Max: new(2)},
	})
	faux.SetResponses([]ai.FauxResponseStep{
		fauxMsg("Bonjour tout le monde"),
		fauxMsg("", ai.FauxAssistantMessageOptions{StopReason: "error", ErrorMessage: "429 Too Many Requests"}),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	comp := pluginv1.CompleteAiRequest_builder{
		Provider: new("faux"),
		Model:    new("faux-1"),
		Messages: []*pluginv1.AiMessage{
			pluginv1.AiMessage_builder{Role: pluginv1.AiRole_AI_ROLE_USER.Enum(), Text: new("Hello everyone")}.Build(),
		},
	}.Build()
	stream, err := th.aiClient.StreamAi(ctx, pluginv1.StreamAiRequest_builder{Completion: comp}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	var done *pluginv1.CompleteAiResponse
	for {
		ev, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if ev.HasText() {
			texts = append(texts, ev.GetText())
		} else if ev.HasDone() {
			done = ev.GetDone()
		}
	}
	if len(texts) <= 1 {
		t.Errorf("len(texts) = %d, want > 1", len(texts))
	}
	if strings.Join(texts, "") != "Bonjour tout le monde" {
		t.Errorf("joined = %q, want %q", strings.Join(texts, ""), "Bonjour tout le monde")
	}
	if done == nil || done.GetText() != "Bonjour tout le monde" || done.GetUsage() == nil {
		t.Errorf("done = %+v", done)
	}

	errStream, err := th.aiClient.StreamAi(ctx, pluginv1.StreamAiRequest_builder{Completion: comp}.Build())
	if err == nil {
		for {
			if _, err = errStream.Receive(); err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				break
			}
		}
	}
	if got := errCode(err); got != connect.CodeUnavailable {
		t.Errorf("error stream code = %v, want Unavailable", got)
	}
}

func TestGatewayOutputSchema(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	translations := map[string]any{
		"translations": []any{map[string]any{"position": float64(1), "line": "Hello"}},
	}
	faux.SetResponses([]ai.FauxResponseStep{
		fauxBlocks([]ai.FauxContentBlock{ai.FauxToolCall("respond", translations, nil)}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
		fauxMsg("```json\n{\"translations\":[]}\n```"),
		fauxMsg("no JSON here"),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	req := pluginv1.CompleteAiRequest_builder{
		Provider:     new("faux"),
		Model:        new("faux-1"),
		Messages:     []*pluginv1.AiMessage{pluginv1.AiMessage_builder{Role: pluginv1.AiRole_AI_ROLE_USER.Enum(), Text: new(`[{"position":1,"line":"Hallo"}]`)}.Build()},
		OutputSchema: new(`{"type":"object","properties":{"translations":{"type":"array"}}}`),
	}.Build()

	r1, err := th.aiClient.CompleteAi(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var got1 map[string]any
	if err := json.Unmarshal([]byte(r1.GetOutputJson()), &got1); err != nil {
		t.Fatal(err)
	}
	if rawGot, _ := json.Marshal(got1); string(rawGot) != `{"translations":[{"line":"Hello","position":1}]}` {
		t.Errorf("r1 outputJson = %s", rawGot)
	}

	r2, err := th.aiClient.CompleteAi(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if r2.GetOutputJson() != `{"translations":[]}` {
		t.Errorf("r2 outputJson = %q", r2.GetOutputJson())
	}

	_, err = th.aiClient.CompleteAi(ctx, req)
	if got := errCode(err); got != connect.CodeUnknown {
		t.Errorf("r3 code = %v, want Unknown", got)
	}
}

func TestGatewayReportsRetryableFailures(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	faux.SetResponses([]ai.FauxResponseStep{
		fauxMsg("", ai.FauxAssistantMessageOptions{StopReason: "error", ErrorMessage: "429 Too Many Requests"}),
		fauxMsg("", ai.FauxAssistantMessageOptions{StopReason: "error", ErrorMessage: "invalid model"}),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	req := pluginv1.CompleteAiRequest_builder{
		Provider: new("faux"),
		Model:    new("faux-1"),
		Messages: []*pluginv1.AiMessage{pluginv1.AiMessage_builder{Role: pluginv1.AiRole_AI_ROLE_USER.Enum(), Text: new("Hi")}.Build()},
	}.Build()

	if _, err := th.aiClient.CompleteAi(ctx, req); errCode(err) != connect.CodeUnavailable {
		t.Errorf("429 code = %v, want Unavailable", errCode(err))
	}
	if _, err := th.aiClient.CompleteAi(ctx, req); errCode(err) != connect.CodeUnknown {
		t.Errorf("invalid model code = %v, want Unknown", errCode(err))
	}
	missing := pluginv1.CompleteAiRequest_builder{
		Provider: new("faux"),
		Model:    new("missing"),
		Messages: req.GetMessages(),
	}.Build()
	if _, err := th.aiClient.CompleteAi(ctx, missing); errCode(err) != connect.CodeNotFound {
		t.Errorf("missing model code = %v, want NotFound", errCode(err))
	}
}

func TestGatewayKeepsAPIKeys(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	faux := newFaux(t, ai.FauxConfig{})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider(), customKeyTestProvider(t)}, dir)

	_, err := th.aiClient.SetAiApiKey(ctx, pluginv1.SetAiApiKeyRequest_builder{Provider: new("keyed"), Key: new("secret")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	findKeyed := func() *pluginv1.AiProvider {
		resp, err := th.aiClient.ListAiProviders(ctx, &pluginv1.ListAiProvidersRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range resp.GetProviders() {
			if p.GetId() == "keyed" {
				return p
			}
		}
		return nil
	}
	keyed := findKeyed()
	if keyed.GetCredential() != pluginv1.AiCredential_AI_CREDENTIAL_API_KEY || !keyed.GetAvailable() {
		t.Fatalf("keyed = %+v", keyed)
	}
	credFile := filepath.Join(dir, "credentials.json")
	raw, err := os.ReadFile(credFile)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]struct{ Key string }
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["keyed"].Key != "secret" {
		t.Errorf("stored key = %q, want secret", parsed["keyed"].Key)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(credFile)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("mode = %o, want 600", mode)
		}
	}

	_, err = th.aiClient.SetAiApiKey(ctx, pluginv1.SetAiApiKeyRequest_builder{Provider: new("keyed"), Key: new("")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	keyed = findKeyed()
	if keyed.GetCredential() != pluginv1.AiCredential_AI_CREDENTIAL_UNSPECIFIED || keyed.GetAvailable() {
		t.Fatalf("after clear keyed = %+v", keyed)
	}
}

func TestGatewayRelaysOAuthLogins(t *testing.T) {
	ctx := context.Background()
	th := startTestPlugin(t, []*ai.ModelsProvider{oauthTestProvider(t)}, "")

	started, err := th.aiClient.StartAiLogin(ctx, pluginv1.StartAiLoginRequest_builder{Provider: new("example")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	loginID := started.GetLoginId()

	watch, err := th.aiClient.WatchAiLogin(ctx, pluginv1.WatchAiLoginRequest_builder{LoginId: new(loginID)}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var login *pluginv1.WatchAiLoginResponse
	var watchErr error
	for {
		msg, err := watch.Receive()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				watchErr = err
			}
			break
		}
		login = msg
		if login.GetPrompt() != nil {
			break
		}
	}
	if login == nil || login.GetPrompt() == nil {
		t.Fatalf("expected prompt, err = %v", watchErr)
	}
	if login.GetState() != pluginv1.AiLoginState_AI_LOGIN_STATE_RUNNING {
		t.Errorf("state = %v, want RUNNING", login.GetState())
	}
	gotLogin, err := th.aiClient.GetAiLogin(ctx, pluginv1.GetAiLoginRequest_builder{LoginId: new(loginID)}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if gotLogin.GetPrompt().GetId() != login.GetPrompt().GetId() {
		t.Errorf("prompt id mismatch")
	}
	if len(login.GetEvents()) == 0 || login.GetEvents()[0].GetUrl().GetUrl() != "https://example.com/authorize" {
		t.Errorf("events = %+v", login.GetEvents())
	}
	if login.GetPrompt().GetKind() != pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_MANUAL_CODE {
		t.Errorf("prompt kind = %v, want MANUAL_CODE", login.GetPrompt().GetKind())
	}

	_, err = th.aiClient.AnswerAiLogin(ctx, pluginv1.AnswerAiLoginRequest_builder{
		LoginId: new(loginID), PromptId: new("stale"), Value: new("x"),
	}.Build())
	if errCode(err) != connect.CodeFailedPrecondition {
		t.Errorf("stale prompt code = %v, want FailedPrecondition", errCode(err))
	}

	_, err = th.aiClient.AnswerAiLogin(ctx, pluginv1.AnswerAiLoginRequest_builder{
		LoginId: new(loginID), PromptId: new(login.GetPrompt().GetId()), Value: new("42"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	for {
		msg, err := watch.Receive()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		login = msg
	}
	if login.GetState() != pluginv1.AiLoginState_AI_LOGIN_STATE_SUCCEEDED {
		t.Errorf("final state = %v, want SUCCEEDED", login.GetState())
	}

	missingWatch, err := th.aiClient.WatchAiLogin(ctx, pluginv1.WatchAiLoginRequest_builder{LoginId: new("missing")}.Build())
	if err == nil {
		for {
			if _, err = missingWatch.Receive(); err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				break
			}
		}
	}
	if errCode(err) != connect.CodeNotFound {
		t.Errorf("missing login code = %v, want NotFound", errCode(err))
	}

	listed, err := th.aiClient.ListAiProviders(ctx, &pluginv1.ListAiProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if listed.GetProviders()[0].GetCredential() != pluginv1.AiCredential_AI_CREDENTIAL_OAUTH || !listed.GetProviders()[0].GetAvailable() {
		t.Errorf("provider after login = %+v", listed.GetProviders()[0])
	}

	if _, err := th.aiClient.LogoutAi(ctx, pluginv1.LogoutAiRequest_builder{Provider: new("example")}.Build()); err != nil {
		t.Fatal(err)
	}
	listed, err = th.aiClient.ListAiProviders(ctx, &pluginv1.ListAiProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if listed.GetProviders()[0].GetAvailable() {
		t.Errorf("expected unavailable after logout")
	}
}

func TestGatewayCancelsLogins(t *testing.T) {
	ctx := context.Background()
	th := startTestPlugin(t, []*ai.ModelsProvider{oauthTestProvider(t)}, "")

	started, err := th.aiClient.StartAiLogin(ctx, pluginv1.StartAiLoginRequest_builder{Provider: new("example")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := th.aiClient.CancelAiLogin(ctx, pluginv1.CancelAiLoginRequest_builder{LoginId: new(started.GetLoginId())}.Build()); err != nil {
		t.Fatal(err)
	}
	watch, err := th.aiClient.WatchAiLogin(ctx, pluginv1.WatchAiLoginRequest_builder{LoginId: new(started.GetLoginId())}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var state pluginv1.AiLoginState
	for {
		msg, err := watch.Receive()
		if err != nil {
			break
		}
		state = msg.GetState()
	}
	if state != pluginv1.AiLoginState_AI_LOGIN_STATE_CANCELED {
		t.Errorf("state = %v, want CANCELED", state)
	}
	_, err = th.aiClient.StartAiLogin(ctx, pluginv1.StartAiLoginRequest_builder{Provider: new("keyed")}.Build())
	if errCode(err) != connect.CodeNotFound {
		t.Errorf("unknown provider code = %v, want NotFound", errCode(err))
	}
}

func TestGatewayCancelsRunningLoginWhenAnotherStarts(t *testing.T) {
	ctx := context.Background()
	th := startTestPlugin(t, []*ai.ModelsProvider{oauthTestProvider(t)}, "")

	first, err := th.aiClient.StartAiLogin(ctx, pluginv1.StartAiLoginRequest_builder{Provider: new("example")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	w1, err := th.aiClient.WatchAiLogin(ctx, pluginv1.WatchAiLoginRequest_builder{LoginId: new(first.GetLoginId())}.Build())
	if err != nil {
		t.Fatal(err)
	}
	for {
		msg, err := w1.Receive()
		if err != nil {
			break
		}
		if msg.GetPrompt() != nil {
			break
		}
	}
	_ = w1.Close()

	second, err := th.aiClient.StartAiLogin(ctx, pluginv1.StartAiLoginRequest_builder{Provider: new("example")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	w1End, err := th.aiClient.WatchAiLogin(ctx, pluginv1.WatchAiLoginRequest_builder{LoginId: new(first.GetLoginId())}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var state1 pluginv1.AiLoginState
	for {
		msg, err := w1End.Receive()
		if err != nil {
			break
		}
		state1 = msg.GetState()
	}
	if state1 != pluginv1.AiLoginState_AI_LOGIN_STATE_CANCELED {
		t.Errorf("first login state = %v, want CANCELED", state1)
	}

	w2, err := th.aiClient.WatchAiLogin(ctx, pluginv1.WatchAiLoginRequest_builder{LoginId: new(second.GetLoginId())}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var state2 pluginv1.AiLoginState
	answered := false
	for {
		msg, err := w2.Receive()
		if err != nil {
			break
		}
		state2 = msg.GetState()
		if !answered && msg.GetPrompt() != nil {
			answered = true
			if _, err := th.aiClient.AnswerAiLogin(ctx, pluginv1.AnswerAiLoginRequest_builder{
				LoginId: new(second.GetLoginId()), PromptId: new(msg.GetPrompt().GetId()), Value: new("7"),
			}.Build()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if state2 != pluginv1.AiLoginState_AI_LOGIN_STATE_SUCCEEDED {
		t.Errorf("second login state = %v, want SUCCEEDED", state2)
	}
}

func TestConfigurationAddsOpenAICompatibleProviders(t *testing.T) {
	ctx := context.Background()
	var authHeader string
	openai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"created\":0,\"model\":%q,\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Bonjour\"},\"finish_reason\":null}]}\n\n", body.Model)
		fmt.Fprintf(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"created\":0,\"model\":%q,\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n", body.Model)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer openai.Close()

	faux := newFaux(t, ai.FauxConfig{})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	cfg := fmt.Sprintf(`{"providers":[{"id":"local","name":"Local","base_url":%q,"models":[{"id":"llama"}]}]}`, openai.URL+"/v1")
	if _, err := th.lifecycle.Configure(ctx, pluginv1.ConfigureRequest_builder{ConfigJson: new(cfg)}.Build()); err != nil {
		t.Fatal(err)
	}

	listed, err := th.aiClient.ListAiProviders(ctx, &pluginv1.ListAiProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var local *pluginv1.AiProvider
	for _, p := range listed.GetProviders() {
		if p.GetId() == "local" {
			local = p
		}
	}
	if local == nil || !local.GetCustom() || !local.GetAvailable() {
		t.Fatalf("local provider = %+v", local)
	}

	res, err := th.aiClient.CompleteAi(ctx, pluginv1.CompleteAiRequest_builder{
		Provider: new("local"),
		Model:    new("llama"),
		Messages: []*pluginv1.AiMessage{pluginv1.AiMessage_builder{Role: pluginv1.AiRole_AI_ROLE_USER.Enum(), Text: new("Hello")}.Build()},
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if res.GetText() != "Bonjour" {
		t.Errorf("text = %q, want Bonjour", res.GetText())
	}
	if authHeader != "Bearer none" {
		t.Errorf("Authorization = %q, want Bearer none", authHeader)
	}

	if _, err := th.lifecycle.Configure(ctx, pluginv1.ConfigureRequest_builder{ConfigJson: new("{}")}.Build()); err != nil {
		t.Fatal(err)
	}
	listed, err = th.aiClient.ListAiProviders(ctx, &pluginv1.ListAiProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range listed.GetProviders() {
		if p.GetId() == "local" {
			t.Fatalf("local provider should have been removed")
		}
	}

	invalid := []string{
		`{"providers":[{"id":"faux","base_url":"http://x","models":[{"id":"m"}]}]}`,
		`{"providers":[{"id":"a","base_url":"ftp://x","models":[{"id":"m"}]}]}`,
		`{"providers":[{"id":"a","base_url":"http://x","models":[]}]}`,
	}
	for _, c := range invalid {
		if _, err := th.lifecycle.Configure(ctx, pluginv1.ConfigureRequest_builder{ConfigJson: new(c)}.Build()); errCode(err) != connect.CodeInvalidArgument {
			t.Errorf("invalid config %s: code = %v, want InvalidArgument", c, errCode(err))
		}
	}
}

func TestSessionsKeepConversationsAcrossRestarts(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	faux := newFaux(t, ai.FauxConfig{})
	faux.SetResponses([]ai.FauxResponseStep{fauxMsg("Paris."), fauxMsg("Lyon.")})

	th1 := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, dir)
	created, err := th1.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider:     new("faux"),
		Model:        new("faux-1"),
		Title:        new("Geography"),
		Instructions: new("Answer in one word."),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	id := created.GetSession().GetId()
	sent, err := th1.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{
		SessionId: new(id), Text: new("Capital of France?"), RequestId: new("q1"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if sent.GetAnswer().GetText() != "Paris." || sent.GetAnswer().GetRole() != pluginv1.AiRole_AI_ROLE_ASSISTANT {
		t.Fatalf("answer = %+v", sent.GetAnswer())
	}
	th1.close(t)

	th2 := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, dir)
	if _, err := th2.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{
		SessionId: new(id), Text: new("Second city?"),
	}.Build()); err != nil {
		t.Fatal(err)
	}
	got, err := th2.agents.GetAgentSession(ctx, pluginv1.GetAgentSessionRequest_builder{Id: new(id)}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if got.GetSession().GetTitle() != "Geography" {
		t.Errorf("title = %q, want Geography", got.GetSession().GetTitle())
	}
	var pairs [][2]string
	for _, m := range got.GetMessages() {
		pairs = append(pairs, [2]string{m.GetRole().String(), m.GetText()})
	}
	want := [][2]string{
		{pluginv1.AiRole_AI_ROLE_USER.String(), "Capital of France?"},
		{pluginv1.AiRole_AI_ROLE_ASSISTANT.String(), "Paris."},
		{pluginv1.AiRole_AI_ROLE_USER.String(), "Second city?"},
		{pluginv1.AiRole_AI_ROLE_ASSISTANT.String(), "Lyon."},
	}
	if !slices.Equal(pairs, want) {
		t.Errorf("messages = %v, want %v", pairs, want)
	}

	listed, err := th2.agents.ListAgentSessions(ctx, &pluginv1.ListAgentSessionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.GetSessions()) != 1 || listed.GetSessions()[0].GetId() != id {
		t.Errorf("sessions = %+v", listed.GetSessions())
	}

	if _, err := th2.agents.DeleteAgentSession(ctx, pluginv1.DeleteAgentSessionRequest_builder{Id: new(id)}.Build()); err != nil {
		t.Fatal(err)
	}
	listed, err = th2.agents.ListAgentSessions(ctx, &pluginv1.ListAgentSessionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.GetSessions()) != 0 {
		t.Errorf("after delete sessions = %+v", listed.GetSessions())
	}
	if _, err := th2.agents.GetAgentSession(ctx, pluginv1.GetAgentSessionRequest_builder{Id: new(id)}.Build()); errCode(err) != connect.CodeNotFound {
		t.Errorf("get deleted code = %v, want NotFound", errCode(err))
	}
	if _, err := th2.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{SessionId: new("nope"), Text: new("Hi")}.Build()); errCode(err) != connect.CodeNotFound {
		t.Errorf("send missing code = %v, want NotFound", errCode(err))
	}
}

func TestSessionsKeepOwnersAcrossRestarts(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	faux := newFaux(t, ai.FauxConfig{})
	th1 := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, dir)

	a, err := th1.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{Provider: new("faux"), Model: new("faux-1"), Owner: new("u1"), Title: new("A")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	b, err := th1.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{Provider: new("faux"), Model: new("faux-1"), Owner: new("u2"), Title: new("B")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	none, err := th1.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{Provider: new("faux"), Model: new("faux-1"), Title: new("None")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if a.GetSession().GetOwner() != "u1" || b.GetSession().GetOwner() != "u2" || none.GetSession().GetOwner() != "" {
		t.Fatalf("unexpected owners")
	}
	th1.close(t)

	th2 := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, dir)
	listIDs := func(owner string) []string {
		resp, err := th2.agents.ListAgentSessions(ctx, pluginv1.ListAgentSessionsRequest_builder{Owner: new(owner)}.Build())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range resp.GetSessions() {
			out = append(out, s.GetId())
		}
		slices.Sort(out)
		return out
	}
	if got := listIDs("u1"); !slices.Equal(got, []string{a.GetSession().GetId()}) {
		t.Errorf("u1 = %v", got)
	}
	if got := listIDs("u2"); !slices.Equal(got, []string{b.GetSession().GetId()}) {
		t.Errorf("u2 = %v", got)
	}
	if got := listIDs("u3"); len(got) != 0 {
		t.Errorf("u3 = %v", got)
	}
	allWant := []string{a.GetSession().GetId(), b.GetSession().GetId(), none.GetSession().GetId()}
	slices.Sort(allWant)
	if got := listIDs(""); !slices.Equal(got, allWant) {
		t.Errorf("all = %v, want %v", got, allWant)
	}
}

func TestSessionsStreamAnswers(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{
		TokenSize:       &ai.FauxTokenSize{Min: new(1), Max: new(1)},
		TokensPerSecond: 50,
	})
	faux.SetResponses([]ai.FauxResponseStep{fauxMsg("The capital of France is Paris.")})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	created, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{Provider: new("faux"), Model: new("faux-1")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	stream, err := th.agents.StreamAgentMessage(ctx, pluginv1.StreamAgentMessageRequest_builder{
		Message: pluginv1.SendAgentMessageRequest_builder{SessionId: new(created.GetSession().GetId()), Text: new("Capital of France?")}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	var done *pluginv1.SendAgentMessageResponse
	for {
		ev, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if ev.HasText() {
			texts = append(texts, ev.GetText())
		} else if ev.HasDone() {
			done = ev.GetDone()
		}
	}
	const want = "The capital of France is Paris."
	if done == nil || done.GetAnswer().GetText() != want {
		t.Fatalf("done = %+v", done)
	}
	if len(texts) == 0 {
		t.Errorf("expected at least one streamed text")
	}
	for _, txt := range texts {
		if !strings.HasPrefix(want, txt) {
			t.Errorf("streamed %q is not a prefix of %q", txt, want)
		}
	}

	miss, err := th.agents.StreamAgentMessage(ctx, pluginv1.StreamAgentMessageRequest_builder{
		Message: pluginv1.SendAgentMessageRequest_builder{SessionId: new("nope"), Text: new("Hi")}.Build(),
	}.Build())
	if err == nil {
		for {
			if _, err = miss.Receive(); err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				break
			}
		}
	}
	if errCode(err) != connect.CodeNotFound {
		t.Errorf("missing stream code = %v, want NotFound", errCode(err))
	}
}

func TestSessionsPurgedOnceDeleted(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	faux := newFaux(t, ai.FauxConfig{})
	faux.SetResponses([]ai.FauxResponseStep{fauxMsg("Paris."), fauxMsg("Rome.")})

	th1 := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, dir)
	var ids []string
	for _, q := range []string{"Capital of France?", "Capital of Italy?"} {
		created, err := th1.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{Provider: new("faux"), Model: new("faux-1")}.Build())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := th1.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{
			SessionId: new(created.GetSession().GetId()), Text: new(q),
		}.Build()); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.GetSession().GetId())
	}
	if _, err := th1.agents.DeleteAgentSession(ctx, pluginv1.DeleteAgentSessionRequest_builder{Id: new(ids[0])}.Build()); err != nil {
		t.Fatal(err)
	}
	th1.close(t)

	countRows := func(id string) int64 {
		db, err := node.OpenNodeSqliteDatabase(filepath.Join(dir, "agent.db"), node.NodeSqliteDatabaseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		n, _ := strconv.ParseInt(id, 10, 64)
		row, err := db.Get("SELECT count(*) AS n FROM entries WHERE conversation_id = ?", n)
		if err != nil {
			t.Fatal(err)
		}
		cnt, _ := asInt64(row["n"])
		return cnt
	}
	if countRows(ids[0]) == 0 {
		t.Fatalf("expected rows before purge")
	}

	th2 := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, dir)
	if got := countRows(ids[0]); got != 0 {
		t.Errorf("rows for deleted session = %d, want 0", got)
	}
	if got := countRows(ids[1]); got == 0 {
		t.Errorf("rows for kept session = 0, want > 0")
	}
	kept, err := th2.agents.GetAgentSession(ctx, pluginv1.GetAgentSessionRequest_builder{Id: new(ids[1])}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, m := range kept.GetMessages() {
		texts = append(texts, m.GetText())
	}
	if !slices.Equal(texts, []string{"Capital of Italy?", "Rome."}) {
		t.Errorf("kept messages = %v", texts)
	}
	rawDeleted, err := os.ReadFile(filepath.Join(dir, "deleted-sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(rawDeleted) != "[]" {
		t.Errorf("deleted-sessions.json = %q, want []", rawDeleted)
	}
}

func testSearchTool() *pluginv1.AgentTool {
	return pluginv1.AgentTool_builder{
		Name:           new("search_library"),
		Description:    new("Search the library."),
		ParametersJson: new(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`),
	}.Build()
}

func startHostToolWatcher(t *testing.T, agents pluginv1connect.AgentSessionServiceClient, handle func(*pluginv1.AgentToolCall)) func() {
	t.Helper()
	wctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		stream, err := agents.WatchAgentToolCalls(wctx, &pluginv1.WatchAgentToolCallsRequest{})
		if err != nil {
			return
		}
		defer stream.Close()
		for {
			msg, err := stream.Receive()
			if err != nil {
				break
			}
			handle(msg.GetCall())
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func TestHostToolsMultiCallAnswer(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{
		TokenSize:       &ai.FauxTokenSize{Min: new(1), Max: new(1)},
		TokensPerSecond: 50,
	})
	faux.SetResponses([]ai.FauxResponseStep{
		fauxBlocks([]ai.FauxContentBlock{ai.FauxText("\n\nLet me look.\n\n"), ai.FauxToolCall("search_library", map[string]any{"query": "inception"}, nil)}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
		fauxBlocks([]ai.FauxContentBlock{ai.FauxText("Found it.\n\n"), ai.FauxToolCall("search_library", map[string]any{"query": "inception 2010"}, nil)}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
		fauxMsg("It is in your library."),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	created, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Tools: []*pluginv1.AgentTool{testSearchTool()}, Owner: new("u1"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	stopHost := startHostToolWatcher(t, th.agents, func(call *pluginv1.AgentToolCall) {
		_, _ = th.agents.SubmitAgentToolResult(ctx, pluginv1.SubmitAgentToolResultRequest_builder{
			CallId: new(call.GetId()), Text: new("Inception (2010)"),
		}.Build())
	})
	defer stopHost()

	stream, err := th.agents.StreamAgentMessage(ctx, pluginv1.StreamAgentMessageRequest_builder{
		Message: pluginv1.SendAgentMessageRequest_builder{SessionId: new(created.GetSession().GetId()), Text: new("Do I have Inception?")}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	var done *pluginv1.SendAgentMessageResponse
	for {
		ev, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if ev.HasText() {
			texts = append(texts, ev.GetText())
		} else if ev.HasDone() {
			done = ev.GetDone()
		}
	}
	const want = "Let me look.\n\nFound it.\n\nIt is in your library."
	if done == nil || done.GetAnswer().GetText() != want {
		t.Fatalf("answer = %q, want %q", done.GetAnswer().GetText(), want)
	}
	for i := 1; i < len(texts); i++ {
		if !strings.HasPrefix(texts[i], texts[i-1]) {
			t.Errorf("texts[%d]=%q does not extend texts[%d]=%q", i, texts[i], i-1, texts[i-1])
		}
	}
	for _, txt := range texts {
		if !strings.HasPrefix(want, txt) {
			t.Errorf("streamed %q not prefix of %q", txt, want)
		}
	}
	got, err := th.agents.GetAgentSession(ctx, pluginv1.GetAgentSessionRequest_builder{Id: new(created.GetSession().GetId())}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.GetMessages()) != 2 || got.GetMessages()[1].GetText() != want {
		t.Errorf("messages = %+v", got.GetMessages())
	}
}

func TestHostToolsRunByHost(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	faux.SetResponses([]ai.FauxResponseStep{
		fauxBlocks([]ai.FauxContentBlock{ai.FauxToolCall("search_library", map[string]any{"query": "inception"}, nil)}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
		fauxMsg("It is in your library."),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	created, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Tools: []*pluginv1.AgentTool{testSearchTool()}, Owner: new("u1"),
		Labels: map[string]string{"device": "d1"},
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []*pluginv1.AgentToolCall
	stopHost := startHostToolWatcher(t, th.agents, func(call *pluginv1.AgentToolCall) {
		mu.Lock()
		seen = append(seen, call)
		mu.Unlock()
		_, _ = th.agents.SubmitAgentToolResult(ctx, pluginv1.SubmitAgentToolResultRequest_builder{
			CallId: new(call.GetId()), Text: new("Inception (2010)"),
		}.Build())
	})
	defer stopHost()

	sent, err := th.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{
		SessionId: new(created.GetSession().GetId()), Text: new("Do I have Inception?"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if sent.GetAnswer().GetText() != "It is in your library." {
		t.Errorf("answer = %q", sent.GetAnswer().GetText())
	}
	mu.Lock()
	if len(seen) != 1 || seen[0].GetTool() != "search_library" || seen[0].GetOwner() != "u1" || seen[0].GetSessionId() != created.GetSession().GetId() {
		t.Errorf("seen = %+v", seen)
	}
	mu.Unlock()
	mine, err := th.agents.ListAgentSessions(ctx, pluginv1.ListAgentSessionsRequest_builder{Owner: new("u1")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if len(mine.GetSessions()) != 1 || mine.GetSessions()[0].GetLabels()["device"] != "d1" {
		t.Errorf("mine = %+v", mine.GetSessions())
	}
}

func TestHostToolsSteer(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	var seenUsers []string
	faux.SetResponses([]ai.FauxResponseStep{
		fauxBlocks([]ai.FauxContentBlock{ai.FauxToolCall("search_library", map[string]any{"query": "interstellar"}, nil)}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
		ai.FauxFactoryStep(func(tc ai.TranscriptContext, _ ai.StreamOptions, _ *ai.FauxProviderState, _ *ai.Model) (ai.AssistantMessage, error) {
			for _, m := range tc.Messages() {
				if um, ok := m.(ai.UserMessage); ok {
					seenUsers = append(seenUsers, userMessageText(um))
				}
			}
			return fauxMsg("Inception it is."), nil
		}),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	created, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Tools: []*pluginv1.AgentTool{testSearchTool()}, Owner: new("u1"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	id := created.GetSession().GetId()
	if _, err := th.agents.SteerAgentMessage(ctx, pluginv1.SteerAgentMessageRequest_builder{SessionId: new(id), Text: new("no")}.Build()); errCode(err) != connect.CodeFailedPrecondition {
		t.Errorf("idle steer code = %v, want FailedPrecondition", errCode(err))
	}

	stopHost := startHostToolWatcher(t, th.agents, func(call *pluginv1.AgentToolCall) {
		_, _ = th.agents.SteerAgentMessage(ctx, pluginv1.SteerAgentMessageRequest_builder{SessionId: new(id), Text: new("no, Inception")}.Build())
		_, _ = th.agents.SubmitAgentToolResult(ctx, pluginv1.SubmitAgentToolResultRequest_builder{
			CallId: new(call.GetId()), Failed: new(true), Text: new("not done"),
		}.Build())
	})
	defer stopHost()

	sent, err := th.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{SessionId: new(id), Text: new("Play Interstellar")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if sent.GetAnswer().GetText() != "Inception it is." {
		t.Errorf("answer = %q", sent.GetAnswer().GetText())
	}
	if !slices.Equal(seenUsers, []string{"Play Interstellar", "no, Inception"}) {
		t.Errorf("seenUsers = %v", seenUsers)
	}
}

func TestHostToolsAbort(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	faux.SetResponses([]ai.FauxResponseStep{
		fauxBlocks([]ai.FauxContentBlock{ai.FauxToolCall("search_library", map[string]any{"query": "inception"}, nil)}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	created, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Tools: []*pluginv1.AgentTool{testSearchTool()}, Owner: new("u1"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	id := created.GetSession().GetId()
	stopHost := startHostToolWatcher(t, th.agents, func(_ *pluginv1.AgentToolCall) {
		_, _ = th.agents.AbortAgentMessage(ctx, pluginv1.AbortAgentMessageRequest_builder{SessionId: new(id)}.Build())
	})
	_, err = th.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{SessionId: new(id), Text: new("Do I have Inception?")}.Build())
	stopHost()
	if errCode(err) != connect.CodeUnavailable {
		t.Fatalf("aborted send code = %v, want Unavailable", errCode(err))
	}

	faux.SetResponses([]ai.FauxResponseStep{fauxMsg("Yes.")})
	sent, err := th.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{SessionId: new(id), Text: new("Do I?")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if sent.GetAnswer().GetText() != "Yes." {
		t.Errorf("answer = %q, want Yes.", sent.GetAnswer().GetText())
	}
	got, err := th.agents.GetAgentSession(ctx, pluginv1.GetAgentSessionRequest_builder{Id: new(id)}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var users []*pluginv1.AgentMessage
	for _, m := range got.GetMessages() {
		if m.GetRole() == pluginv1.AiRole_AI_ROLE_USER {
			users = append(users, m)
		}
	}
	if len(users) != 2 || users[0].GetError() == "" || users[1].GetError() != "" {
		t.Errorf("users = %+v", users)
	}
}

func TestHostToolsCodeMode(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	var lastMsgJSON string
	faux.SetResponses([]ai.FauxResponseStep{
		fauxBlocks([]ai.FauxContentBlock{
			ai.FauxToolCall("codemode", map[string]any{
				"code": `const r = await tools.search_library({ query: "alien" }); text("found: " + r);`,
			}, nil),
		}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
		ai.FauxFactoryStep(func(tc ai.TranscriptContext, _ ai.StreamOptions, _ *ai.FauxProviderState, _ *ai.Model) (ai.AssistantMessage, error) {
			msgs := tc.Messages()
			if len(msgs) > 0 {
				raw, _ := json.Marshal(msgs[len(msgs)-1])
				lastMsgJSON = string(raw)
			}
			return fauxMsg("Found it."), nil
		}),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	created, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Tools: []*pluginv1.AgentTool{testSearchTool()}, CodeMode: new(true),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	stopHost := startHostToolWatcher(t, th.agents, func(call *pluginv1.AgentToolCall) {
		_, _ = th.agents.SubmitAgentToolResult(ctx, pluginv1.SubmitAgentToolResultRequest_builder{
			CallId: new(call.GetId()), Text: new("Alien (1979)"),
		}.Build())
	})
	defer stopHost()

	sent, err := th.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{
		SessionId: new(created.GetSession().GetId()), Text: new("Find Alien"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if sent.GetAnswer().GetText() != "Found it." {
		t.Errorf("answer = %q, want Found it.", sent.GetAnswer().GetText())
	}
	if !strings.Contains(lastMsgJSON, "Alien (1979)") {
		t.Errorf("last message = %s, want to contain Alien (1979)", lastMsgJSON)
	}
}

func TestHostToolsValidateJSONSchemas(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	bad := pluginv1.AgentTool_builder{
		Name:           new("search_library"),
		Description:    new("Search"),
		ParametersJson: new("not json"),
	}.Build()
	if _, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Tools: []*pluginv1.AgentTool{bad},
	}.Build()); errCode(err) != connect.CodeInvalidArgument {
		t.Errorf("bad schema code = %v, want InvalidArgument", errCode(err))
	}
	dup := testSearchTool()
	if _, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Tools: []*pluginv1.AgentTool{dup, dup},
	}.Build()); errCode(err) != connect.CodeInvalidArgument {
		t.Errorf("dup tool code = %v, want InvalidArgument", errCode(err))
	}
}

func TestMemoryLearnedShownConsolidatedAndEdited(t *testing.T) {
	ctx := context.Background()
	faux := newFaux(t, ai.FauxConfig{})
	var seenCtx string
	faux.SetResponses([]ai.FauxResponseStep{
		fauxBlocks([]ai.FauxContentBlock{ai.FauxToolCall("remember", map[string]any{"text": "Has a daughter called Mia."}, nil)}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
		fauxMsg("Noted."),
		fauxMsg(`{"add": ["Prefers the original audio."]}`),
		ai.FauxFactoryStep(func(tc ai.TranscriptContext, _ ai.StreamOptions, _ *ai.FauxProviderState, _ *ai.Model) (ai.AssistantMessage, error) {
			raw, _ := json.Marshal(tc.Messages())
			seenCtx = string(raw)
			return fauxMsg("Hello again."), nil
		}),
	})
	th := startTestPlugin(t, []*ai.ModelsProvider{faux.Provider()}, "")

	created, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Owner: new("u1"), Memory: new(true),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	id := created.GetSession().GetId()

	sent, err := th.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{
		SessionId: new(id), Text: new("My daughter is Mia."),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if sent.GetAnswer().GetText() != "Noted." {
		t.Fatalf("answer = %q, want Noted.", sent.GetAnswer().GetText())
	}

	memTexts := func() []string {
		resp, err := th.agents.ListAgentMemories(ctx, pluginv1.ListAgentMemoriesRequest_builder{Owner: new("u1")}.Build())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range resp.GetMemories() {
			out = append(out, m.GetText())
		}
		slices.Sort(out)
		return out
	}
	if got := memTexts(); !slices.Equal(got, []string{"Has a daughter called Mia."}) {
		t.Fatalf("memories = %v", got)
	}

	if _, err := th.agents.AddAgentMessages(ctx, pluginv1.AddAgentMessagesRequest_builder{
		SessionId: new(id),
		Messages: []*pluginv1.AgentMessage{
			pluginv1.AgentMessage_builder{Role: pluginv1.AiRole_AI_ROLE_USER.Enum(), Text: new("Switch to the original audio")}.Build(),
			pluginv1.AgentMessage_builder{Role: pluginv1.AiRole_AI_ROLE_ASSISTANT.Enum(), Text: new("Switched to Japanese.")}.Build(),
		},
	}.Build()); err != nil {
		t.Fatal(err)
	}
	got, err := th.agents.GetAgentSession(ctx, pluginv1.GetAgentSessionRequest_builder{Id: new(id)}.Build())
	if err != nil {
		t.Fatal(err)
	}
	n := len(got.GetMessages())
	if n < 2 || got.GetMessages()[n-2].GetText() != "Switch to the original audio" || got.GetMessages()[n-1].GetText() != "Switched to Japanese." {
		t.Fatalf("last messages = %+v", got.GetMessages())
	}

	if _, err := th.agents.EndAgentSession(ctx, pluginv1.EndAgentSessionRequest_builder{Id: new(id)}.Build()); err != nil {
		t.Fatal(err)
	}
	th.plugin.idle()
	if got := memTexts(); !slices.Equal(got, []string{"Has a daughter called Mia.", "Prefers the original audio."}) {
		t.Fatalf("consolidated memories = %v", got)
	}
	got, err = th.agents.GetAgentSession(ctx, pluginv1.GetAgentSessionRequest_builder{Id: new(id)}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if !got.GetSession().GetEnded() {
		t.Errorf("session ended = false, want true")
	}
	if _, err := th.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{SessionId: new(id), Text: new("Hi")}.Build()); errCode(err) != connect.CodeFailedPrecondition {
		t.Errorf("send after end code = %v, want FailedPrecondition", errCode(err))
	}

	next, err := th.agents.CreateAgentSession(ctx, pluginv1.CreateAgentSessionRequest_builder{
		Provider: new("faux"), Model: new("faux-1"), Owner: new("u1"), Memory: new(true),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := th.agents.SendAgentMessage(ctx, pluginv1.SendAgentMessageRequest_builder{
		SessionId: new(next.GetSession().GetId()), Text: new("Hi"),
	}.Build()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seenCtx, "Has a daughter called Mia.") {
		t.Errorf("seenCtx missing memory: %s", seenCtx)
	}

	putResp, err := th.agents.PutAgentMemory(ctx, pluginv1.PutAgentMemoryRequest_builder{
		Owner: new("u1"), Text: new("Watches the Bake Off on Saturdays."),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	memID := putResp.GetMemory().GetId()
	if _, err := th.agents.PutAgentMemory(ctx, pluginv1.PutAgentMemoryRequest_builder{
		Owner: new("u1"), Id: new(memID), Text: new("Watches the Bake Off on Sundays."),
	}.Build()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(memTexts(), "Watches the Bake Off on Sundays.") {
		t.Errorf("updated memory missing: %v", memTexts())
	}
	if _, err := th.agents.PutAgentMemory(ctx, pluginv1.PutAgentMemoryRequest_builder{
		Owner: new("u1"), Id: new("nope"), Text: new("x"),
	}.Build()); errCode(err) != connect.CodeNotFound {
		t.Errorf("missing memory code = %v, want NotFound", errCode(err))
	}
	if _, err := th.agents.DeleteAgentMemories(ctx, pluginv1.DeleteAgentMemoriesRequest_builder{
		Owner: new("u1"), Ids: []string{memID},
	}.Build()); err != nil {
		t.Fatal(err)
	}
	if len(memTexts()) != 2 {
		t.Errorf("after single delete = %v", memTexts())
	}
	if _, err := th.agents.DeleteAgentMemories(ctx, pluginv1.DeleteAgentMemoriesRequest_builder{
		Owner: new("u1"),
	}.Build()); err != nil {
		t.Fatal(err)
	}
	if len(memTexts()) != 0 {
		t.Errorf("after delete all = %v", memTexts())
	}
}

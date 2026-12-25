// AiGatewayService: the AI providers the plugin reaches through PiG, their
// credentials and logins, and completions for the server's features.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/Pi-in-Go/PiG/ai"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// outputTool is the tool a model answers through when the request has an output schema.
const outputTool = "respond"

var codeFencePattern = regexp.MustCompile(`(?s)^\s*` + "```" + `(?:json)?\s*|\s*` + "```" + `\s*$`)

// gatewayService implements AiGatewayService.
type gatewayService struct {
	models      *ai.Models
	credentials ai.CredentialStore
	logins      *logins
	custom      func() map[string]bool
}

var _ pluginv1connect.AiGatewayServiceHandler = (*gatewayService)(nil)

func (g *gatewayService) provider(id string) (*ai.ModelsProvider, error) {
	p := g.models.GetProvider(id)
	if p == nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no AI provider %s", id))
	}
	return p, nil
}

func (g *gatewayService) ListAiProviders(ctx context.Context, _ *pluginv1.ListAiProvidersRequest) (*pluginv1.ListAiProvidersResponse, error) {
	customSet := g.custom()
	all := g.models.GetProviders()
	out := make([]*pluginv1.AiProvider, 0, len(all))
	for _, p := range all {
		stored, err := g.credentials.Read(ctx, p.ID)
		if err != nil && errors.Is(err, context.Canceled) {
			return nil, connect.NewError(connect.CodeCanceled, err)
		}
		check, _ := g.models.CheckAuth(ctx, p.ID)

		cred := pluginv1.AiCredential_AI_CREDENTIAL_UNSPECIFIED
		if stored != nil {
			switch stored.Type {
			case ai.CredentialOAuth:
				cred = pluginv1.AiCredential_AI_CREDENTIAL_OAUTH
			case ai.CredentialAPIKey:
				cred = pluginv1.AiCredential_AI_CREDENTIAL_API_KEY
			}
		}

		var oauthLabel string
		var subscription bool
		if p.Auth.OAuth != nil {
			subscription = p.Auth.OAuth.IsSubscription
			oauthLabel = p.Auth.OAuth.LoginLabel
			if oauthLabel == "" {
				oauthLabel = p.Auth.OAuth.Name
			}
		}
		var source string
		if check != nil {
			source = check.Source
		}
		name := p.Name
		if name == "" {
			name = p.ID
		}
		out = append(out, pluginv1.AiProvider_builder{
			Id:           new(p.ID),
			Name:         new(name),
			ApiKey:       new(p.Auth.APIKey != nil && p.Auth.APIKey.Login != nil),
			Oauth:        new(p.Auth.OAuth != nil),
			Subscription: new(subscription),
			OauthLabel:   new(oauthLabel),
			Credential:   cred.Enum(),
			Available:    new(check != nil),
			Source:       new(source),
			Custom:       new(customSet[p.ID]),
		}.Build())
	}
	return pluginv1.ListAiProvidersResponse_builder{Providers: out}.Build(), nil
}

func (g *gatewayService) ListAiModels(ctx context.Context, req *pluginv1.ListAiModelsRequest) (*pluginv1.ListAiModelsResponse, error) {
	id := req.GetProvider()
	if id != "" {
		if _, err := g.provider(id); err != nil {
			return nil, err
		}
	}
	var models []*ai.Model
	if req.GetAvailable() {
		var err error
		if id != "" {
			models, err = g.models.GetAvailable(ctx, id)
		} else {
			models, err = g.models.GetAvailable(ctx)
		}
		if err != nil {
			return nil, connectErrorFrom(err)
		}
	} else {
		if id != "" {
			models = g.models.GetModels(id)
		} else {
			models = g.models.GetModels()
		}
	}
	out := make([]*pluginv1.AiModel, 0, len(models))
	for _, m := range models {
		out = append(out, protoModel(m))
	}
	return pluginv1.ListAiModelsResponse_builder{Models: out}.Build(), nil
}

func (g *gatewayService) SetAiApiKey(ctx context.Context, req *pluginv1.SetAiApiKeyRequest) (*pluginv1.SetAiApiKeyResponse, error) {
	p, err := g.provider(req.GetProvider())
	if err != nil {
		return nil, err
	}
	if p.Auth.APIKey == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("%s takes no API key", p.ID))
	}
	if req.GetKey() == "" {
		stored, err := g.credentials.Read(ctx, p.ID)
		if err != nil {
			return nil, connectErrorFrom(err)
		}
		if stored != nil && stored.Type == ai.CredentialAPIKey {
			if err := g.credentials.Delete(ctx, p.ID); err != nil {
				return nil, connectErrorFrom(err)
			}
		}
	} else {
		_, err := g.credentials.Modify(ctx, p.ID, func(current *ai.Credential) (*ai.Credential, error) {
			next := ai.Credential{
				Type: ai.CredentialAPIKey,
				Key:  req.GetKey(),
			}
			if current != nil && current.Type == ai.CredentialAPIKey && len(current.Env) > 0 {
				next.Env = current.Env
			}
			return &next, nil
		})
		if err != nil {
			return nil, connectErrorFrom(err)
		}
	}
	return &pluginv1.SetAiApiKeyResponse{}, nil
}

func (g *gatewayService) StartAiLogin(_ context.Context, req *pluginv1.StartAiLoginRequest) (*pluginv1.StartAiLoginResponse, error) {
	p, err := g.provider(req.GetProvider())
	if err != nil {
		return nil, err
	}
	if p.Auth.OAuth == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("%s has no OAuth login; set its API key", p.ID))
	}
	loginID := g.logins.start(p.ID, ai.CredentialOAuth)
	return pluginv1.StartAiLoginResponse_builder{LoginId: new(loginID)}.Build(), nil
}

func (g *gatewayService) GetAiLogin(_ context.Context, req *pluginv1.GetAiLoginRequest) (*pluginv1.GetAiLoginResponse, error) {
	v, ok := g.logins.get(req.GetLoginId())
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no login %s", req.GetLoginId()))
	}
	state, events, prompt, errMsg := protoLoginParts(v)
	return pluginv1.GetAiLoginResponse_builder{
		State:  state.Enum(),
		Events: events,
		Prompt: prompt,
		Error:  new(errMsg),
	}.Build(), nil
}

func (g *gatewayService) WatchAiLogin(ctx context.Context, req *pluginv1.WatchAiLoginRequest, stream *connect.ServerStream[pluginv1.WatchAiLoginResponse]) error {
	found, err := g.logins.watch(ctx, req.GetLoginId(), func(v loginView) error {
		state, events, prompt, errMsg := protoLoginParts(v)
		return stream.Send(pluginv1.WatchAiLoginResponse_builder{
			State:  state.Enum(),
			Events: events,
			Prompt: prompt,
			Error:  new(errMsg),
		}.Build())
	})
	if err != nil {
		return err
	}
	if !found {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("no login %s", req.GetLoginId()))
	}
	return nil
}

func (g *gatewayService) AnswerAiLogin(_ context.Context, req *pluginv1.AnswerAiLoginRequest) (*pluginv1.AnswerAiLoginResponse, error) {
	if !g.logins.answer(req.GetLoginId(), req.GetPromptId(), req.GetValue()) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("login %s does not wait for prompt %s", req.GetLoginId(), req.GetPromptId()))
	}
	return &pluginv1.AnswerAiLoginResponse{}, nil
}

func (g *gatewayService) CancelAiLogin(_ context.Context, req *pluginv1.CancelAiLoginRequest) (*pluginv1.CancelAiLoginResponse, error) {
	if !g.logins.cancel(req.GetLoginId()) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no login %s", req.GetLoginId()))
	}
	return &pluginv1.CancelAiLoginResponse{}, nil
}

func (g *gatewayService) LogoutAi(ctx context.Context, req *pluginv1.LogoutAiRequest) (*pluginv1.LogoutAiResponse, error) {
	if _, err := g.provider(req.GetProvider()); err != nil {
		return nil, err
	}
	if err := g.models.Logout(ctx, req.GetProvider()); err != nil {
		return nil, connectErrorFrom(err)
	}
	return &pluginv1.LogoutAiResponse{}, nil
}

func (g *gatewayService) CompleteAi(ctx context.Context, req *pluginv1.CompleteAiRequest) (*pluginv1.CompleteAiResponse, error) {
	c, err := buildCompletion(ctx, g.models, req)
	if err != nil {
		return nil, err
	}
	answer := g.models.CompleteSimple(ctx, c.model, c.context, c.options)
	if answer == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("the model returned no answer"))
	}
	return buildCompletionResponse(req, answer)
}

func (g *gatewayService) StreamAi(ctx context.Context, req *pluginv1.StreamAiRequest, stream *connect.ServerStream[pluginv1.StreamAiResponse]) error {
	comp := req.GetCompletion()
	if comp == nil {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("completion is required"))
	}
	c, err := buildCompletion(ctx, g.models, comp)
	if err != nil {
		return err
	}
	var answer *ai.AssistantMessage
	evStream := g.models.StreamSimple(ctx, c.model, c.context, c.options)
	for ev := range evStream.Events(ctx) {
		switch e := ev.(type) {
		case ai.TextDeltaEvent:
			if err := stream.Send(pluginv1.StreamAiResponse_builder{Text: new(e.Delta)}.Build()); err != nil {
				return err
			}
		case ai.ThinkingDeltaEvent:
			if err := stream.Send(pluginv1.StreamAiResponse_builder{Thinking: new(e.Delta)}.Build()); err != nil {
				return err
			}
		case ai.DoneEvent:
			answer = e.Message
		case ai.ErrorEvent:
			answer = e.Error
		}
	}
	if answer == nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("the model's answer ended early"))
	}
	done, err := buildCompletionResponse(comp, answer)
	if err != nil {
		return err
	}
	return stream.Send(pluginv1.StreamAiResponse_builder{Done: done}.Build())
}

type completionSpec struct {
	model   *ai.Model
	context ai.Context
	options ai.StreamOptions
}

func buildCompletion(ctx context.Context, models *ai.Models, req *pluginv1.CompleteAiRequest) (completionSpec, error) {
	m := models.GetModel(req.GetProvider(), req.GetModel())
	if m == nil {
		return completionSpec{}, connect.NewError(connect.CodeNotFound, fmt.Errorf("no model %s/%s", req.GetProvider(), req.GetModel()))
	}
	nowMs := time.Now().UnixMilli()
	msgs := make([]ai.Message, 0, len(req.GetMessages()))
	for _, x := range req.GetMessages() {
		if x.GetRole() == pluginv1.AiRole_AI_ROLE_ASSISTANT {
			msgs = append(msgs, ai.AssistantMessage{
				Content:    []ai.AssistantContentBlock{ai.TextContent{Text: x.GetText()}},
				API:        m.ProviderMeta.API,
				Provider:   m.ProviderMeta.ProviderID,
				Model:      m.ID,
				StopReason: ai.StopReasonStop,
				Timestamp:  nowMs,
			})
		} else {
			msgs = append(msgs, ai.UserMessage{
				Content:   ai.UserText(x.GetText()),
				Timestamp: nowMs,
			})
		}
	}
	aiCtx := ai.Context{Messages: msgs}
	system := req.GetSystem()
	if req.GetOutputSchema() != "" {
		var params map[string]any
		if err := json.Unmarshal([]byte(req.GetOutputSchema()), &params); err != nil {
			return completionSpec{}, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("output_schema: %w", err))
		}
		if params == nil {
			return completionSpec{}, connect.NewError(connect.CodeInvalidArgument, errors.New("output_schema: must be a JSON object"))
		}
		tool := ai.ToolSchema{
			Name:        outputTool,
			Description: "Respond with the result.",
			Parameters:  params,
			ConstrainedSampling: &ai.ConstrainedSamplingConfig{
				Type:   ai.ConstrainedSamplingJSONSchema,
				Strict: ai.ConstrainedSamplingStrictPrefer,
			},
		}
		aiCtx.Tools = []ai.ToolSchema{tool}
		directive := fmt.Sprintf("Respond only by calling the %s tool once with the result.", outputTool)
		if system != "" {
			system = system + "\n\n" + directive
		} else {
			system = directive
		}
	}
	if system != "" {
		aiCtx.SystemPrompt = system
	}
	check, err := models.CheckAuth(ctx, m.ProviderMeta.ProviderID)
	if err != nil {
		return completionSpec{}, connectErrorFrom(err)
	}
	if check == nil {
		return completionSpec{}, connect.NewError(connect.CodeUnauthenticated, fmt.Errorf("no credential for %s", m.ProviderMeta.ProviderID))
	}
	opts := ai.StreamOptions{
		Signal: ctx,
	}
	if level, ok := thinkingLevel(req.GetThinking()); ok {
		opts.Thinking = level
	}
	if req.GetMaxTokens() > 0 {
		opts.MaxTokens = int(req.GetMaxTokens())
	}
	if req.HasTemperature() {
		opts.Temperature = req.GetTemperature()
		opts.TemperatureSet = true
	}
	return completionSpec{model: m, context: aiCtx, options: opts}, nil
}

func buildCompletionResponse(req *pluginv1.CompleteAiRequest, answer *ai.AssistantMessage) (*pluginv1.CompleteAiResponse, error) {
	if answer.StopReason == ai.StopReasonError || answer.StopReason == ai.StopReasonAborted {
		return nil, completionFailure(answer)
	}
	txt := assistantText(answer)
	var outputJSON string
	if req.GetOutputSchema() != "" {
		var found bool
		for _, block := range answer.Content {
			tc, ok := block.(ai.ToolCall)
			if !ok || tc.Name != outputTool {
				continue
			}
			raw, err := tc.ArgumentsJSON()
			if err != nil {
				raw, err = json.Marshal(tc.Arguments)
				if err != nil {
					return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("encode tool output: %w", err))
				}
			}
			outputJSON = string(raw)
			found = true
			break
		}
		if !found {
			// Models that ignore the tool often answer with the JSON itself.
			trimmed := codeFencePattern.ReplaceAllString(txt, "")
			var parsed any
			if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
				return nil, connect.NewError(connect.CodeUnknown, errors.New("the model did not answer with the output schema"))
			}
			norm, err := json.Marshal(parsed)
			if err != nil {
				return nil, connect.NewError(connect.CodeUnknown, errors.New("the model did not answer with the output schema"))
			}
			outputJSON = string(norm)
		}
	}
	return pluginv1.CompleteAiResponse_builder{
		Text:       new(txt),
		OutputJson: new(outputJSON),
		Usage:      protoUsage(answer.Usage),
		StopReason: new(string(answer.StopReason)),
	}.Build(), nil
}

func completionFailure(m *ai.AssistantMessage) error {
	msg := m.ErrorMessage
	if msg == "" {
		msg = fmt.Sprintf("the model stopped: %s", m.StopReason)
	}
	if m.StopReason == ai.StopReasonAborted {
		return connect.NewError(connect.CodeCanceled, errors.New(msg))
	}
	if ai.IsContextOverflow(*m, 0) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New(msg))
	}
	if ai.IsRetryableAssistantError(*m) {
		return connect.NewError(connect.CodeUnavailable, errors.New(msg))
	}
	return connect.NewError(connect.CodeUnknown, errors.New(msg))
}

func assistantText(m *ai.AssistantMessage) string {
	if m == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range m.Content {
		if t, ok := c.(ai.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

func protoUsage(u ai.Usage) *pluginv1.AiUsage {
	return pluginv1.AiUsage_builder{
		InputTokens:      new(int64(u.Input)),
		OutputTokens:     new(int64(u.Output)),
		CacheReadTokens:  new(int64(u.CacheRead)),
		CacheWriteTokens: new(int64(u.CacheWrite)),
		Cost:             new(u.Cost.Total),
	}.Build()
}

func protoModel(m *ai.Model) *pluginv1.AiModel {
	name := m.DisplayName
	if name == "" {
		name = m.ID
	}
	images := m.Capabilities.SupportsImages || slices.Contains(m.Input, ai.ModelInputImage)
	reasoning := m.ProviderMeta.Reasoning || m.Capabilities.MaxThinking != ""
	return pluginv1.AiModel_builder{
		Provider:        new(m.ProviderMeta.ProviderID),
		Id:              new(m.ID),
		Name:            new(name),
		Reasoning:       new(reasoning),
		Images:          new(images),
		ContextWindow:   new(int64(m.Capabilities.ContextWindow)),
		MaxOutputTokens: new(int64(m.Capabilities.MaxOutputTokens)),
		Cost: pluginv1.AiModelCost_builder{
			Input:      new(m.Capabilities.InputCostPer1M),
			Output:     new(m.Capabilities.OutputCostPer1M),
			CacheRead:  new(m.Capabilities.CacheReadCostPer1M),
			CacheWrite: new(m.Capabilities.CacheWriteCostPer1M),
		}.Build(),
	}.Build()
}

func protoLoginParts(v loginView) (pluginv1.AiLoginState, []*pluginv1.AiLoginEvent, *pluginv1.AiLoginPrompt, string) {
	state := pluginv1.AiLoginState_AI_LOGIN_STATE_UNSPECIFIED
	switch v.state {
	case loginRunning:
		state = pluginv1.AiLoginState_AI_LOGIN_STATE_RUNNING
	case loginSucceeded:
		state = pluginv1.AiLoginState_AI_LOGIN_STATE_SUCCEEDED
	case loginFailed:
		state = pluginv1.AiLoginState_AI_LOGIN_STATE_FAILED
	case loginCanceled:
		state = pluginv1.AiLoginState_AI_LOGIN_STATE_CANCELED
	}
	events := make([]*pluginv1.AiLoginEvent, 0, len(v.events))
	for _, ev := range v.events {
		if pe := protoLoginEvent(ev); pe != nil {
			events = append(events, pe)
		}
	}
	var prompt *pluginv1.AiLoginPrompt
	if v.prompt != nil {
		prompt = protoLoginPrompt(v.prompt)
	}
	return state, events, prompt, v.errMsg
}

func protoLoginEvent(ev ai.AuthEvent) *pluginv1.AiLoginEvent {
	switch e := ev.(type) {
	case ai.AuthInfoEvent:
		links := make([]*pluginv1.AiLoginLink, 0, len(e.Links))
		for _, l := range e.Links {
			links = append(links, pluginv1.AiLoginLink_builder{
				Url:   new(l.URL),
				Label: new(l.Label),
			}.Build())
		}
		return pluginv1.AiLoginEvent_builder{
			Info: pluginv1.AiLoginInfo_builder{
				Message: new(e.Message),
				Links:   links,
			}.Build(),
		}.Build()
	case ai.AuthURLEvent:
		return pluginv1.AiLoginEvent_builder{
			Url: pluginv1.AiLoginUrl_builder{
				Url:          new(e.URL),
				Instructions: new(e.Instructions),
			}.Build(),
		}.Build()
	case ai.AuthDeviceCodeEvent:
		var expires int32
		if e.ExpiresInSeconds != nil {
			expires = int32(*e.ExpiresInSeconds)
		}
		return pluginv1.AiLoginEvent_builder{
			DeviceCode: pluginv1.AiLoginDeviceCode_builder{
				UserCode:         new(e.UserCode),
				VerificationUri:  new(e.VerificationURI),
				ExpiresInSeconds: new(expires),
			}.Build(),
		}.Build()
	case ai.AuthProgressEvent:
		return pluginv1.AiLoginEvent_builder{
			Progress: new(e.Message),
		}.Build()
	default:
		return nil
	}
}

func protoLoginPrompt(p *pendingPrompt) *pluginv1.AiLoginPrompt {
	switch pr := p.prompt.(type) {
	case ai.AuthTextPrompt:
		return pluginv1.AiLoginPrompt_builder{
			Id:          new(p.id),
			Kind:        pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_TEXT.Enum(),
			Message:     new(pr.Message),
			Placeholder: new(pr.Placeholder),
		}.Build()
	case ai.AuthSecretPrompt:
		return pluginv1.AiLoginPrompt_builder{
			Id:          new(p.id),
			Kind:        pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_SECRET.Enum(),
			Message:     new(pr.Message),
			Placeholder: new(pr.Placeholder),
		}.Build()
	case ai.AuthManualCodePrompt:
		return pluginv1.AiLoginPrompt_builder{
			Id:          new(p.id),
			Kind:        pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_MANUAL_CODE.Enum(),
			Message:     new(pr.Message),
			Placeholder: new(pr.Placeholder),
		}.Build()
	case ai.AuthSelectPrompt:
		opts := make([]*pluginv1.AiLoginOption, 0, len(pr.Options))
		for _, o := range pr.Options {
			opts = append(opts, pluginv1.AiLoginOption_builder{
				Id:          new(o.ID),
				Label:       new(o.Label),
				Description: new(o.Description),
			}.Build())
		}
		return pluginv1.AiLoginPrompt_builder{
			Id:      new(p.id),
			Kind:    pluginv1.AiLoginPromptKind_AI_LOGIN_PROMPT_KIND_SELECT.Enum(),
			Message: new(pr.Message),
			Options: opts,
		}.Build()
	default:
		return nil
	}
}

func thinkingLevel(t pluginv1.AiThinking) (ai.ThinkingLevel, bool) {
	switch t {
	case pluginv1.AiThinking_AI_THINKING_MINIMAL:
		return ai.ThinkingLevelMinimal, true
	case pluginv1.AiThinking_AI_THINKING_LOW:
		return ai.ThinkingLevelLow, true
	case pluginv1.AiThinking_AI_THINKING_MEDIUM:
		return ai.ThinkingLevelMedium, true
	case pluginv1.AiThinking_AI_THINKING_HIGH:
		return ai.ThinkingLevelHigh, true
	default:
		return "", false
	}
}

func connectErrorFrom(err error) error {
	var ce *connect.Error
	if errors.As(err, &ce) {
		return ce
	}
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, err)
	}
	return connect.NewError(connect.CodeUnknown, err)
}

// The host's tools: tools a session's creator declares as data, whose calls
// the host runs. A call waits in the plugin until the host answers it through
// SubmitAgentToolResult; the tools are safe to replay, so a call interrupted
// by a restart is handed to the host again with the same ID, and the host
// answers a repeated call without running it again.

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/harness"
	"google.golang.org/protobuf/types/known/timestamppb"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// hostTool is a tool of the host, as the session keeps it.
type hostTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  string `json:"parameters"`
	Result      string `json:"result"`
}

// sessionMeta is what a session's conversation keeps of its creator's request.
type sessionMeta struct {
	Owner    string     `json:"owner"`
	Memory   bool       `json:"memory"`
	CodeMode bool       `json:"codeMode"`
	Tools    []hostTool `json:"tools"`
}

// sessionMetaDoc is a session's settings, written when it is created.
var sessionMetaDoc = durable.DefineDoc(durable.DocDefinition[sessionMeta]{
	CommonDocDefinition: durable.CommonDocDefinition[sessionMeta]{
		Kind:    "mavio.session",
		Version: 1,
		CheckpointWhen: func(sessionMeta, []durable.Op, durable.CheckpointInfo) bool {
			return false
		},
		Initial: func() sessionMeta {
			return sessionMeta{Tools: []hostTool{}}
		},
	},
	DocumentSemantics: durable.NewLatestConversationSemantics(durable.ForkCurrent).DocumentSemantics,
})

const (
	hostCallTimeout = 15 * time.Minute
	earlyAnswerTTL  = time.Hour
)

type waitingCall struct {
	call   *pluginv1.AgentToolCall
	answer chan *pluginv1.SubmitAgentToolResultRequest
}

type earlyAnswer struct {
	result *pluginv1.SubmitAgentToolResultRequest
	at     time.Time
}

// hostCalls are the calls of the host's tools waiting for the host.
type hostCalls struct {
	now func() time.Time

	mu       sync.Mutex
	waiting  map[string]*waitingCall
	early    map[string]earlyAnswer
	watchers map[chan *pluginv1.AgentToolCall]struct{}
}

func newHostCalls(now func() time.Time) *hostCalls {
	if now == nil {
		now = time.Now
	}
	return &hostCalls{
		now:      now,
		waiting:  make(map[string]*waitingCall),
		early:    make(map[string]earlyAnswer),
		watchers: make(map[chan *pluginv1.AgentToolCall]struct{}),
	}
}

// wait hands a call to the host and returns its answer.
func (h *hostCalls) wait(ctx context.Context, call *pluginv1.AgentToolCall) (*pluginv1.SubmitAgentToolResultRequest, error) {
	id := call.GetId()
	h.mu.Lock()
	if early, ok := h.early[id]; ok {
		delete(h.early, id)
		h.mu.Unlock()
		return early.result, nil
	}
	if err := ctx.Err(); err != nil {
		h.mu.Unlock()
		return nil, err
	}
	w := &waitingCall{
		call:   call,
		answer: make(chan *pluginv1.SubmitAgentToolResultRequest, 1),
	}
	h.waiting[id] = w
	for ch := range h.watchers {
		select {
		case ch <- call:
		default:
			go func(c chan *pluginv1.AgentToolCall, item *pluginv1.AgentToolCall) {
				c <- item
			}(ch, call)
		}
	}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if h.waiting[id] == w {
			delete(h.waiting, id)
		}
		h.mu.Unlock()
	}()

	timer := time.NewTimer(hostCallTimeout)
	defer timer.Stop()

	select {
	case res := <-w.answer:
		return res, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errors.New("the host did not answer the call")
	}
}

// submit answers a call; an answer to a call not waiting is kept for it a while.
func (h *hostCalls) submit(result *pluginv1.SubmitAgentToolResultRequest) {
	id := result.GetCallId()
	h.mu.Lock()
	if w, ok := h.waiting[id]; ok {
		delete(h.waiting, id)
		h.mu.Unlock()
		select {
		case w.answer <- result:
		default:
		}
		return
	}
	now := h.now()
	for k, e := range h.early {
		if now.Sub(e.at) > earlyAnswerTTL {
			delete(h.early, k)
		}
	}
	h.early[id] = earlyAnswer{result: result, at: now}
	h.mu.Unlock()
}

// watch delivers waiting calls, then each new one, until ctx ends.
func (h *hostCalls) watch(ctx context.Context, emit func(*pluginv1.AgentToolCall) error) error {
	ch := make(chan *pluginv1.AgentToolCall, 64)
	h.mu.Lock()
	initial := make([]*pluginv1.AgentToolCall, 0, len(h.waiting))
	for _, w := range h.waiting {
		initial = append(initial, w.call)
	}
	h.watchers[ch] = struct{}{}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.watchers, ch)
		h.mu.Unlock()
	}()

	for _, call := range initial {
		if ctx.Err() != nil {
			return nil
		}
		if err := emit(call); err != nil {
			return err
		}
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case call := <-ch:
			if err := emit(call); err != nil {
				return err
			}
		}
	}
}

func convertHostTools(tools []*pluginv1.AgentTool) []hostTool {
	out := make([]hostTool, 0, len(tools))
	for _, t := range tools {
		out = append(out, hostTool{
			Name:        t.GetName(),
			Description: t.GetDescription(),
			Parameters:  t.GetParametersJson(),
			Result:      t.GetResultJson(),
		})
	}
	return out
}

func parseSchemaObject(raw, what string) (map[string]any, error) {
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("%s is not JSON: %w", what, err)
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj == nil {
		return nil, fmt.Errorf("%s is not a JSON Schema object", what)
	}
	return obj, nil
}

func checkTools(tools []hostTool) error {
	seen := make(map[string]bool, len(tools))
	for _, t := range tools {
		if seen[t.Name] {
			return fmt.Errorf("tool %s is declared twice", t.Name)
		}
		seen[t.Name] = true
		if _, err := parseSchemaObject(t.Parameters, fmt.Sprintf("the parameters of %s", t.Name)); err != nil {
			return err
		}
		if t.Result != "" {
			if _, err := parseSchemaObject(t.Result, fmt.Sprintf("the result of %s", t.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func makeHostTool(t hostTool, calls *hostCalls, now func() time.Time) (*durable.ToolRegistration, error) {
	params, err := parseSchemaObject(t.Parameters, fmt.Sprintf("the parameters of %s", t.Name))
	if err != nil {
		return nil, err
	}
	var resultSchema map[string]any
	if t.Result != "" {
		resultSchema, err = parseSchemaObject(t.Result, fmt.Sprintf("the result of %s", t.Name))
		if err != nil {
			return nil, err
		}
	}
	return harness.DefineTool(durable.ToolRegistration{
		ToolSchema: ai.ToolSchema{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  params,
		},
		StructuredOutputSchema: resultSchema,
		Replay:                 durable.ReplaySafe,
		Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
			meta, err := durable.Snapshot(ctx, api, sessionMetaDoc, api.ConversationId())
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			// Keep the creation time across restarts, like the ID.
			createdVal, err := api.MemoCandidate(ctx, "created", float64(now().UnixMilli()))
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			createdMs, _ := asInt64(createdVal)
			if createdMs == 0 {
				createdMs = now().UnixMilli()
			}
			if args == nil {
				args = map[string]any{}
			}
			argsJSON, err := json.Marshal(args)
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			var owner string
			if meta != nil {
				owner = meta.Owner
			}
			call := pluginv1.AgentToolCall_builder{
				Id:            new(fmt.Sprintf("%d.%d", api.ConversationId(), api.TaskId())),
				SessionId:     new(strconv.FormatInt(int64(api.ConversationId()), 10)),
				Owner:         new(owner),
				Tool:          new(t.Name),
				ArgumentsJson: new(string(argsJSON)),
				CreateTime:    timestamppb.New(time.UnixMilli(createdMs)),
			}.Build()
			result, err := calls.wait(ctx, call)
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			textOut := result.GetText()
			if textOut == "" {
				textOut = result.GetResultJson()
			}
			res := durable.ToolExecutionResult{
				Output: []ai.ToolResultMessageContent{ai.TextContent{Text: textOut}},
			}
			if result.GetFailed() {
				res.IsError = new(true)
			} else if result.GetResultJson() != "" && t.Result != "" {
				var parsed any
				if err := json.Unmarshal([]byte(result.GetResultJson()), &parsed); err == nil {
					if jval, err := durable.ToJsonValue(parsed); err == nil {
						res.StructuredOutput = jval
						res.HasStructuredOutput = true
					}
				}
			}
			return res, nil
		},
	}), nil
}

// hostExtension returns the extension of a set of the host's tools, installing
// it once: sessions declaring the same tools share it.
func hostExtension(registry harness.Registry, tools []hostTool, calls *hostCalls, now func() time.Time) (*durable.Extension, error) {
	raw, err := json.Marshal(tools)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	name := "mavio.host." + hex.EncodeToString(sum[:])[:16]
	if existing := registry.Snapshot().Extension(name); existing != nil {
		return existing, nil
	}
	regs := make([]*durable.ToolRegistration, 0, len(tools))
	for _, t := range tools {
		reg, err := makeHostTool(t, calls, now)
		if err != nil {
			return nil, err
		}
		regs = append(regs, reg)
	}
	ext := &durable.Extension{
		Name:  name,
		Tools: regs,
	}
	if err := registry.Install(ext); err != nil {
		return nil, err
	}
	return ext, nil
}

// AgentSessionService: conversations with a model kept by PiG durable, so a
// conversation and an answer in progress survive the plugin restarting. A
// conversation may offer the model the host's tools, whose calls the host
// runs, and remember what its owner tells about themselves.

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/harness"
	"google.golang.org/protobuf/types/known/timestamppb"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// sessionInfo is what the plugin keeps of a session besides its conversation.
type sessionInfo struct {
	Title       string            `json:"title"`
	Provider    string            `json:"provider"`
	Model       string            `json:"model"`
	Created     int64             `json:"created"`
	Updated     int64             `json:"updated"`
	Owner       string            `json:"owner"`
	Labels      map[string]string `json:"labels"`
	Ended       bool              `json:"ended"`
	Consolidate bool              `json:"consolidate"`
}

type sessionIndexState struct {
	Sessions map[string]sessionInfo `json:"sessions"`
}

// sessionIndexDoc holds the sessions by conversation ID.
var sessionIndexDoc = durable.DefineDoc(durable.DocDefinition[sessionIndexState]{
	CommonDocDefinition: durable.CommonDocDefinition[sessionIndexState]{
		Kind:    "mavio.sessions",
		Version: 1,
		CheckpointWhen: func(sessionIndexState, []durable.Op, durable.CheckpointInfo) bool {
			return false
		},
		Initial: func() sessionIndexState {
			return sessionIndexState{Sessions: map[string]sessionInfo{}}
		},
	},
	DocumentSemantics: durable.DocumentSemantics{Scope: durable.ScopeSession},
})

type unansweredState struct {
	Errors map[string]string `json:"errors"`
}

// unansweredDoc records why the model did not answer a conversation's
// messages, by the ID of each user's entry, for GetAgentSession to tell.
var unansweredDoc = durable.DefineDoc(durable.DocDefinition[unansweredState]{
	CommonDocDefinition: durable.CommonDocDefinition[unansweredState]{
		Kind:    "mavio.unanswered",
		Version: 1,
		CheckpointWhen: func(unansweredState, []durable.Op, durable.CheckpointInfo) bool {
			return false
		},
		Initial: func() unansweredState {
			return unansweredState{Errors: map[string]string{}}
		},
	},
	DocumentSemantics: durable.NewLatestConversationSemantics(durable.ForkCurrent).DocumentSemantics,
})

const (
	addedEntryKind = "mavio.added"
	maxMessages    = 1000
	maxTranscript  = 60_000
)

type sessionsOptions struct {
	harness  harness.Harness
	deleted  *deletedSessions
	registry harness.Registry
	models   *ai.Models
	calls    *hostCalls
	memory   *durable.Extension
	codemode *durable.Extension
	now      func() time.Time
	log      *slog.Logger
}

type sessionsService struct {
	harness  harness.Harness
	deleted  *deletedSessions
	registry harness.Registry
	models   *ai.Models
	calls    *hostCalls
	memory   *durable.Extension
	codemode *durable.Extension
	now      func() time.Time
	log      *slog.Logger

	bgWG sync.WaitGroup

	runMu   sync.Mutex
	running map[string]int
}

var _ pluginv1connect.AgentSessionServiceHandler = (*sessionsService)(nil)

func newSessionsService(o sessionsOptions) *sessionsService {
	if o.now == nil {
		o.now = time.Now
	}
	if o.log == nil {
		o.log = slog.Default()
	}
	return &sessionsService{
		harness:  o.harness,
		deleted:  o.deleted,
		registry: o.registry,
		models:   o.models,
		calls:    o.calls,
		memory:   o.memory,
		codemode: o.codemode,
		now:      o.now,
		log:      o.log,
		running:  make(map[string]int),
	}
}

func (s *sessionsService) runBackground(fn func(context.Context) error) {
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		if err := fn(context.Background()); err != nil {
			s.log.Error("agent sessions background work", "err", err)
		}
	}()
}

// restore installs the host's tools of the sessions kept, before the harness
// resumes, and consolidates the memories that wait.
func (s *sessionsService) restore(ctx context.Context) error {
	idx, err := s.index(ctx)
	if err != nil {
		return err
	}
	for id, info := range idx {
		convID, err := parseConversationID(id)
		if err != nil {
			continue
		}
		meta, err := durable.Snapshot(ctx, s.harness, sessionMetaDoc, convID)
		if err != nil {
			return err
		}
		if meta != nil && len(meta.Tools) > 0 {
			if _, err := hostExtension(s.registry, meta.Tools, s.calls, s.now); err != nil {
				return err
			}
		}
		if info.Consolidate {
			sessionID := id
			s.runBackground(func(bgCtx context.Context) error {
				return s.consolidate(bgCtx, sessionID)
			})
		}
	}
	return nil
}

// idle waits until all background consolidation work finishes.
func (s *sessionsService) idle() {
	s.bgWG.Wait()
}

func (s *sessionsService) index(ctx context.Context) (map[string]sessionInfo, error) {
	doc, err := durable.Snapshot(ctx, s.harness, sessionIndexDoc)
	if err != nil {
		return nil, err
	}
	if doc == nil || doc.Sessions == nil {
		return map[string]sessionInfo{}, nil
	}
	return doc.Sessions, nil
}

func (s *sessionsService) find(ctx context.Context, id string) (sessionInfo, harness.Conversation, error) {
	idx, err := s.index(ctx)
	if err != nil {
		return sessionInfo{}, nil, connectErrorFrom(err)
	}
	info, ok := idx[id]
	if !ok {
		return sessionInfo{}, nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no agent session %s", id))
	}
	convID, err := parseConversationID(id)
	if err != nil {
		return sessionInfo{}, nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no agent session %s", id))
	}
	conv, err := s.harness.Conversation(ctx, convID)
	if err != nil {
		return sessionInfo{}, nil, connectErrorFrom(err)
	}
	if conv == nil {
		return sessionInfo{}, nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no agent session %s", id))
	}
	return info, conv, nil
}

func (s *sessionsService) open(ctx context.Context, id string) (sessionInfo, harness.Conversation, error) {
	info, conv, err := s.find(ctx, id)
	if err != nil {
		return sessionInfo{}, nil, err
	}
	if info.Ended {
		return sessionInfo{}, nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("agent session %s has ended", id))
	}
	return info, conv, nil
}

func (s *sessionsService) protoSession(ctx context.Context, id string, info sessionInfo) (*pluginv1.AgentSession, error) {
	convID, err := parseConversationID(id)
	if err != nil {
		return nil, err
	}
	spent, err := durable.Snapshot(ctx, s.harness, harness.UsageDoc, convID)
	if err != nil {
		return nil, err
	}
	var total ai.Usage
	if spent != nil {
		for _, u := range spent.Models {
			total = addUsage(total, u)
		}
	}
	labels := maps.Clone(info.Labels)
	if labels == nil {
		labels = map[string]string{}
	}
	return pluginv1.AgentSession_builder{
		Id:       new(id),
		Title:    new(info.Title),
		Provider: new(info.Provider),
		Model:    new(info.Model),
		Created:  timestamppb.New(time.UnixMilli(info.Created)),
		Updated:  timestamppb.New(time.UnixMilli(info.Updated)),
		Usage:    protoUsage(total),
		Owner:    new(info.Owner),
		Labels:   labels,
		Ended:    new(info.Ended),
	}.Build(), nil
}

func (s *sessionsService) touch(ctx context.Context, id string) error {
	_, err := s.harness.Commit(ctx, func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, sessionIndexDoc)
		if err != nil {
			return nil, err
		}
		if infoObj := draft.Object("sessions").Object(id); infoObj != nil {
			return nil, infoObj.Set("updated", float64(s.now().UnixMilli()))
		}
		return nil, nil
	})
	return err
}

func (s *sessionsService) submit(ctx context.Context, req *pluginv1.SendAgentMessageRequest) (harness.Conversation, durable.Submission, func(), error) {
	_, conv, err := s.open(ctx, req.GetSessionId())
	if err != nil {
		return nil, nil, nil, err
	}
	draft := durable.SubmissionDraft{
		Type:    durable.SubmissionTypeInput,
		Content: ai.UserText(req.GetText()),
	}
	if req.GetRequestId() != "" {
		reqID := req.GetRequestId()
		draft.RequestId = &reqID
	}
	sub, err := conv.Submit(ctx, draft)
	if err != nil {
		return nil, nil, nil, connectErrorFrom(err)
	}
	s.runMu.Lock()
	s.running[req.GetSessionId()]++
	s.runMu.Unlock()

	var once sync.Once
	settle := func() {
		once.Do(func() {
			s.runMu.Lock()
			n := s.running[req.GetSessionId()] - 1
			if n > 0 {
				s.running[req.GetSessionId()] = n
			} else {
				delete(s.running, req.GetSessionId())
			}
			s.runMu.Unlock()
		})
	}
	return conv, sub, settle, nil
}

func (s *sessionsService) answer(ctx context.Context, id string, conv harness.Conversation, settled durable.SettledSubmissionRecord) (*pluginv1.SendAgentMessageResponse, error) {
	bg := context.Background()
	_ = s.touch(bg, id)
	if settled.Type != durable.SubmissionTypeInput || settled.Status != durable.SubmissionDone {
		var why string
		if detailStr, ok := settled.Detail.(string); ok && detailStr != "" {
			why = detailStr
		} else if settled.Reason != nil && *settled.Reason != "" {
			why = *settled.Reason
		} else {
			why = string(settled.Status)
		}
		if settled.Type == durable.SubmissionTypeInput && settled.Entry != nil {
			convID, err := parseConversationID(id)
			if err == nil {
				entryKey := strconv.FormatInt(int64(*settled.Entry), 10)
				_, _ = s.harness.Commit(bg, func(tx durable.Tx) (any, error) {
					draft, err := durable.TxDoc(tx, unansweredDoc, convID)
					if err != nil {
						return nil, err
					}
					return nil, draft.Object("errors").Set(entryKey, why)
				})
			}
		}
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("the model did not answer: %s", why))
	}
	if settled.Answer == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("the answer is missing"))
	}
	rawEntry, err := conv.Commit(bg, func(tx durable.Tx) (any, error) {
		return durable.TxEntry(tx, durable.AssistantEntry, *settled.Answer)
	})
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	typedEntry, _ := rawEntry.(*durable.TypedEntry[durable.Never])
	var ans *ai.AssistantMessage
	if typedEntry != nil && len(typedEntry.Model) > 0 {
		if m, ok := typedEntry.Model[0].(ai.AssistantMessage); ok {
			ans = &m
		}
	}
	if ans == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("the answer is missing"))
	}
	var said []ai.AssistantMessage
	if settled.Entry != nil {
		said, err = collectAnswers(bg, conv, *settled.Entry)
		if err != nil {
			return nil, connectErrorFrom(err)
		}
	}
	ansText := assistantText(ans)
	if len(said) > 0 {
		parts := make([]string, len(said))
		for i := range said {
			parts[i] = assistantText(&said[i])
		}
		ansText = joinedTexts(parts)
	}
	return pluginv1.SendAgentMessageResponse_builder{
		Answer: pluginv1.AgentMessage_builder{
			Role: pluginv1.AiRole_AI_ROLE_ASSISTANT.Enum(),
			Text: new(ansText),
			Time: timestamppb.New(time.UnixMilli(ans.Timestamp)),
		}.Build(),
		Usage: protoUsage(ans.Usage),
	}.Build(), nil
}

func (s *sessionsService) consolidate(ctx context.Context, id string) error {
	info, conv, err := s.find(ctx, id)
	if err != nil {
		return err
	}
	convID, err := parseConversationID(id)
	if err != nil {
		return err
	}
	meta, err := durable.Snapshot(ctx, s.harness, sessionMetaDoc, convID)
	if err != nil {
		return err
	}
	if meta != nil && meta.Memory && meta.Owner != "" {
		msgs, err := collectMessages(ctx, conv, maxMessages, nil)
		if err != nil {
			return err
		}
		lines := make([]string, len(msgs))
		for i, m := range msgs {
			who := "Assistant"
			if m.GetRole() == pluginv1.AiRole_AI_ROLE_USER {
				who = "User"
			}
			lines[i] = who + ": " + m.GetText()
		}
		transcript := strings.Join(lines, "\n")
		if len(transcript) > maxTranscript {
			transcript = transcript[len(transcript)-maxTranscript:]
		}
		if transcript != "" {
			if err := consolidateMemories(ctx, s.harness, s.models, consolidateOptions{
				owner:      meta.Owner,
				session:    id,
				provider:   info.Provider,
				model:      info.Model,
				transcript: transcript,
			}, s.now); err != nil {
				return err
			}
		}
	}
	_, err = s.harness.Commit(ctx, func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, sessionIndexDoc)
		if err != nil {
			return nil, err
		}
		if kept := draft.Object("sessions").Object(id); kept != nil {
			return nil, kept.Set("consolidate", false)
		}
		return nil, nil
	})
	return err
}

func (s *sessionsService) CreateAgentSession(ctx context.Context, req *pluginv1.CreateAgentSessionRequest) (*pluginv1.CreateAgentSessionResponse, error) {
	tools := convertHostTools(req.GetTools())
	if err := checkTools(tools); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if req.GetMemory() && req.GetOwner() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("memory needs an owner"))
	}
	exts := make([]*durable.Extension, 0, 3)
	if len(tools) > 0 {
		ext, err := hostExtension(s.registry, tools, s.calls, s.now)
		if err != nil {
			return nil, connectErrorFrom(err)
		}
		exts = append(exts, ext)
	}
	if req.GetMemory() {
		exts = append(exts, s.memory)
	}
	if req.GetCodeMode() {
		if s.codemode == nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("code mode is not available"))
		}
		exts = append(exts, s.codemode)
	}
	meta := sessionMeta{
		Owner:    req.GetOwner(),
		Memory:   req.GetMemory(),
		CodeMode: req.GetCodeMode(),
		Tools:    tools,
	}
	agentChange := &harness.AgentChange{
		Model: harness.SetTo(durable.ModelRef{
			Provider: req.GetProvider(),
			ModelId:  req.GetModel(),
		}),
		Extensions: harness.SetTo(harness.ExtensionChange{List: exts}),
	}
	if req.GetInstructions() != "" {
		agentChange.Instructions = harness.SetTo(req.GetInstructions())
	}
	bg := context.Background()
	conv, err := s.harness.CreateConversation(bg, harness.ConversationCreateOptions{
		Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
		Agent:     agentChange,
		Init: func(tx durable.Tx, convID durable.ConversationId) error {
			draft, err := durable.TxDoc(tx, sessionMetaDoc, convID)
			if err != nil {
				return err
			}
			jval, err := durable.ToJsonValue(meta)
			if err != nil {
				return err
			}
			obj, _ := jval.(durable.JsonObject)
			if obj != nil {
				for _, k := range []string{"owner", "memory", "codeMode", "tools"} {
					if v, ok := obj.Get(k); ok {
						if err := draft.Set(k, v); err != nil {
							return err
						}
					}
				}
			}
			return nil
		},
	})
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	id := strconv.FormatInt(int64(conv.Id()), 10)
	t := s.now().UnixMilli()
	labels := maps.Clone(req.GetLabels())
	if labels == nil {
		labels = map[string]string{}
	}
	info := sessionInfo{
		Title:    req.GetTitle(),
		Provider: req.GetProvider(),
		Model:    req.GetModel(),
		Created:  t,
		Updated:  t,
		Owner:    req.GetOwner(),
		Labels:   labels,
	}
	_, err = s.harness.Commit(bg, func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, sessionIndexDoc)
		if err != nil {
			return nil, err
		}
		jval, err := durable.ToJsonValue(info)
		if err != nil {
			return nil, err
		}
		return nil, draft.Object("sessions").Set(id, jval)
	})
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	if req.GetMemory() {
		if err := markMemoriesUsed(bg, s.harness, req.GetOwner(), t); err != nil {
			return nil, connectErrorFrom(err)
		}
	}
	ps, err := s.protoSession(bg, id, info)
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	return pluginv1.CreateAgentSessionResponse_builder{Session: ps}.Build(), nil
}

func (s *sessionsService) ListAgentSessions(ctx context.Context, req *pluginv1.ListAgentSessionsRequest) (*pluginv1.ListAgentSessionsResponse, error) {
	bg := context.Background()
	idx, err := s.index(bg)
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	type item struct {
		id   string
		info sessionInfo
	}
	all := make([]item, 0, len(idx))
	for id, info := range idx {
		if req.GetOwner() == "" || info.Owner == req.GetOwner() {
			all = append(all, item{id: id, info: info})
		}
	}
	slices.SortFunc(all, func(a, b item) int {
		if a.info.Updated != b.info.Updated {
			if a.info.Updated > b.info.Updated {
				return -1
			}
			return 1
		}
		return strings.Compare(b.id, a.id)
	})
	out := make([]*pluginv1.AgentSession, 0, len(all))
	for _, it := range all {
		ps, err := s.protoSession(bg, it.id, it.info)
		if err != nil {
			return nil, connectErrorFrom(err)
		}
		out = append(out, ps)
	}
	return pluginv1.ListAgentSessionsResponse_builder{Sessions: out}.Build(), nil
}

func (s *sessionsService) GetAgentSession(_ context.Context, req *pluginv1.GetAgentSessionRequest) (*pluginv1.GetAgentSessionResponse, error) {
	bg := context.Background()
	info, conv, err := s.find(bg, req.GetId())
	if err != nil {
		return nil, err
	}
	convID, err := parseConversationID(req.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	unanswered, err := durable.Snapshot(bg, s.harness, unansweredDoc, convID)
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	var errs map[string]string
	if unanswered != nil {
		errs = unanswered.Errors
	}
	ps, err := s.protoSession(bg, req.GetId(), info)
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	msgs, err := collectMessages(bg, conv, maxMessages, errs)
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	return pluginv1.GetAgentSessionResponse_builder{
		Session:  ps,
		Messages: msgs,
	}.Build(), nil
}

func (s *sessionsService) SendAgentMessage(ctx context.Context, req *pluginv1.SendAgentMessageRequest) (*pluginv1.SendAgentMessageResponse, error) {
	conv, sub, settle, err := s.submit(ctx, req)
	if err != nil {
		return nil, err
	}
	defer settle()
	settled, err := sub.Wait(ctx)
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	return s.answer(ctx, req.GetSessionId(), conv, settled)
}

func (s *sessionsService) StreamAgentMessage(ctx context.Context, req *pluginv1.StreamAgentMessageRequest, stream *connect.ServerStream[pluginv1.StreamAgentMessageResponse]) error {
	msg := req.GetMessage()
	if msg == nil {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("message is required"))
	}
	conv, sub, settle, err := s.submit(ctx, msg)
	if err != nil {
		return err
	}
	convID, err := parseConversationID(msg.GetSessionId())
	if err != nil {
		settle()
		return connect.NewError(connect.CodeNotFound, err)
	}

	watch, err := durable.WatchDoc(ctx, s.harness, harness.LiveDoc, convID)
	if err != nil {
		settle()
		return connectErrorFrom(err)
	}

	// Keep the latest LiveState in a mutex and signal via a buffered channel so
	// the watch listener never blocks the Session line (PiG D224).
	var (
		liveMu     sync.Mutex
		latestLive *harness.LiveState
		sawTools   bool
	)
	liveNotify := make(chan struct{}, 1)
	pushLive := func(st harness.LiveState) {
		liveMu.Lock()
		if len(st.Tools) > 0 {
			sawTools = true
		}
		copySt := st
		latestLive = &copySt
		liveMu.Unlock()
		select {
		case liveNotify <- struct{}{}:
		default:
		}
	}
	if watch != nil {
		pushLive(watch.Value())
		watch.Start(func(_ context.Context, call chord.WatchCall[harness.LiveState]) error {
			pushLive(call.Value)
			return nil
		})
		defer func() {
			_, _ = watch.Stop()
		}()
	}

	type waitResult struct {
		resp *pluginv1.SendAgentMessageResponse
		err  error
	}
	doneCh := make(chan waitResult, 1)
	go func() {
		settled, err := sub.Wait(ctx)
		settle()
		if err != nil {
			doneCh <- waitResult{err: connectErrorFrom(err)}
			return
		}
		resp, err := s.answer(ctx, msg.GetSessionId(), conv, settled)
		doneCh <- waitResult{resp: resp, err: err}
	}()

	var shown, before string
	processLive := func() error {
		liveMu.Lock()
		st := latestLive
		liveMu.Unlock()
		if st == nil || st.Generation == nil || st.Generation.Message == nil {
			return nil
		}
		t := assistantText(st.Generation.Message)
		if t == "" {
			return nil
		}
		liveMu.Lock()
		rounds := sawTools
		sawTools = false
		liveMu.Unlock()
		if rounds {
			if status, err := sub.Status(ctx); err == nil && status.Type == durable.SubmissionTypeInput && status.Entry != nil {
				if prev, err := collectAnswers(ctx, conv, *status.Entry); err == nil {
					parts := make([]string, len(prev))
					for i := range prev {
						parts[i] = assistantText(&prev[i])
					}
					before = joinedTexts(parts)
				}
			}
		}
		t = joinedTexts([]string{before, t})
		if t != "" && t != shown {
			shown = t
			return stream.Send(pluginv1.StreamAgentMessageResponse_builder{Text: new(t)}.Build())
		}
		return nil
	}

	for {
		select {
		case <-liveNotify:
			if err := processLive(); err != nil {
				return err
			}
		case res := <-doneCh:
			// Drain any final live update before ending.
			select {
			case <-liveNotify:
				if err := processLive(); err != nil {
					return err
				}
			default:
			}
			if res.err != nil {
				return res.err
			}
			return stream.Send(pluginv1.StreamAgentMessageResponse_builder{Done: res.resp}.Build())
		case <-ctx.Done():
			return connect.NewError(connect.CodeCanceled, ctx.Err())
		}
	}
}

func (s *sessionsService) SteerAgentMessage(ctx context.Context, req *pluginv1.SteerAgentMessageRequest) (*pluginv1.SteerAgentMessageResponse, error) {
	s.runMu.Lock()
	active := s.running[req.GetSessionId()] > 0
	s.runMu.Unlock()
	if !active {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("no message of %s is in progress", req.GetSessionId()))
	}
	_, conv, err := s.open(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	draft := durable.SubmissionDraft{
		Type:     durable.SubmissionTypeInput,
		Content:  ai.UserText(req.GetText()),
		WhenBusy: durable.WhenBusySteer,
	}
	if req.GetRequestId() != "" {
		reqID := req.GetRequestId()
		draft.RequestId = &reqID
	}
	if _, err := conv.Submit(ctx, draft); err != nil {
		return nil, connectErrorFrom(err)
	}
	return &pluginv1.SteerAgentMessageResponse{}, nil
}

func (s *sessionsService) AbortAgentMessage(ctx context.Context, req *pluginv1.AbortAgentMessageRequest) (*pluginv1.AbortAgentMessageResponse, error) {
	_, conv, err := s.find(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	if err := conv.Abort(ctx, nil); err != nil {
		return nil, connectErrorFrom(err)
	}
	return &pluginv1.AbortAgentMessageResponse{}, nil
}

func (s *sessionsService) DeleteAgentSession(_ context.Context, req *pluginv1.DeleteAgentSessionRequest) (*pluginv1.DeleteAgentSessionResponse, error) {
	bg := context.Background()
	_, conv, err := s.find(bg, req.GetId())
	if err != nil {
		return nil, err
	}
	if err := conv.Abort(bg, nil); err != nil {
		return nil, connectErrorFrom(err)
	}
	_, err = s.harness.Commit(bg, func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, sessionIndexDoc)
		if err != nil {
			return nil, err
		}
		draft.Object("sessions").Delete(req.GetId())
		return nil, nil
	})
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	if err := s.deleted.add(req.GetId()); err != nil {
		return nil, connectErrorFrom(err)
	}
	return &pluginv1.DeleteAgentSessionResponse{}, nil
}

func (s *sessionsService) AddAgentMessages(ctx context.Context, req *pluginv1.AddAgentMessagesRequest) (*pluginv1.AddAgentMessagesResponse, error) {
	info, conv, err := s.open(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	m := s.models.GetModel(info.Provider, info.Model)
	api := ai.APIOpenAICompletions
	if m != nil {
		api = m.ProviderMeta.API
	}
	added := make([]ai.Message, 0, len(req.GetMessages()))
	for _, msg := range req.GetMessages() {
		if msg.GetText() == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a message has no text"))
		}
		ts := s.now().UnixMilli()
		if msg.GetTime() != nil {
			ts = msg.GetTime().AsTime().UnixMilli()
		}
		switch msg.GetRole() {
		case pluginv1.AiRole_AI_ROLE_USER:
			added = append(added, ai.UserMessage{
				Content:   ai.UserText(msg.GetText()),
				Timestamp: ts,
			})
		case pluginv1.AiRole_AI_ROLE_ASSISTANT:
			added = append(added, ai.AssistantMessage{
				Content:    []ai.AssistantContentBlock{ai.TextContent{Text: msg.GetText()}},
				API:        api,
				Provider:   info.Provider,
				Model:      info.Model,
				StopReason: ai.StopReasonStop,
				Timestamp:  ts,
			})
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("messages are the user's or the assistant's"))
		}
	}
	draft := durable.SubmissionDraft{
		Type: durable.SubmissionTypeWrite,
		Entry: &durable.EntryDraft{
			Kind:  addedEntryKind,
			Model: added,
		},
	}
	if req.GetRequestId() != "" {
		reqID := req.GetRequestId()
		draft.RequestId = &reqID
	}
	if _, err := conv.Submit(ctx, draft); err != nil {
		return nil, connectErrorFrom(err)
	}
	if err := s.touch(context.Background(), req.GetSessionId()); err != nil {
		return nil, connectErrorFrom(err)
	}
	return &pluginv1.AddAgentMessagesResponse{}, nil
}

func (s *sessionsService) EndAgentSession(_ context.Context, req *pluginv1.EndAgentSessionRequest) (*pluginv1.EndAgentSessionResponse, error) {
	bg := context.Background()
	info, _, err := s.find(bg, req.GetId())
	if err != nil {
		return nil, err
	}
	if info.Ended {
		return &pluginv1.EndAgentSessionResponse{}, nil
	}
	convID, err := parseConversationID(req.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	meta, err := durable.Snapshot(bg, s.harness, sessionMetaDoc, convID)
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	remember := meta != nil && meta.Memory && meta.Owner != ""
	_, err = s.harness.Commit(bg, func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, sessionIndexDoc)
		if err != nil {
			return nil, err
		}
		if kept := draft.Object("sessions").Object(req.GetId()); kept != nil {
			if err := kept.Set("ended", true); err != nil {
				return nil, err
			}
			if err := kept.Set("consolidate", remember); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	if remember {
		sessionID := req.GetId()
		s.runBackground(func(bgCtx context.Context) error {
			return s.consolidate(bgCtx, sessionID)
		})
	}
	return &pluginv1.EndAgentSessionResponse{}, nil
}

func (s *sessionsService) WatchAgentToolCalls(ctx context.Context, _ *pluginv1.WatchAgentToolCallsRequest, stream *connect.ServerStream[pluginv1.WatchAgentToolCallsResponse]) error {
	return s.calls.watch(ctx, func(call *pluginv1.AgentToolCall) error {
		return stream.Send(pluginv1.WatchAgentToolCallsResponse_builder{Call: call}.Build())
	})
}

func (s *sessionsService) SubmitAgentToolResult(_ context.Context, req *pluginv1.SubmitAgentToolResultRequest) (*pluginv1.SubmitAgentToolResultResponse, error) {
	s.calls.submit(req)
	return &pluginv1.SubmitAgentToolResultResponse{}, nil
}

func (s *sessionsService) ListAgentMemories(_ context.Context, req *pluginv1.ListAgentMemoriesRequest) (*pluginv1.ListAgentMemoriesResponse, error) {
	doc, err := durable.Snapshot(context.Background(), s.harness, memoryDoc, req.GetOwner())
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	type item struct {
		id string
		m  memoryEntry
	}
	var items []item
	if doc != nil {
		for id, m := range doc.Memories {
			items = append(items, item{id: id, m: m})
		}
	}
	slices.SortFunc(items, func(a, b item) int {
		if a.m.Updated != b.m.Updated {
			if a.m.Updated > b.m.Updated {
				return -1
			}
			return 1
		}
		return strings.Compare(a.id, b.id)
	})
	out := make([]*pluginv1.AgentMemory, len(items))
	for i, it := range items {
		out[i] = protoMemory(it.id, it.m)
	}
	return pluginv1.ListAgentMemoriesResponse_builder{Memories: out}.Build(), nil
}

func (s *sessionsService) PutAgentMemory(_ context.Context, req *pluginv1.PutAgentMemoryRequest) (*pluginv1.PutAgentMemoryResponse, error) {
	t := s.now().UnixMilli()
	id := req.GetId()
	if id == "" {
		id = "u" + newUUID()[:8]
	}
	type putResult struct {
		entry     *memoryEntry
		notFound  bool
		exhausted bool
	}
	resAny, err := s.harness.Commit(context.Background(), func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, memoryDoc, req.GetOwner(), req.GetOwner())
		if err != nil {
			return nil, err
		}
		cur, err := durable.DecodeDoc[memoryDocState](draft.Snapshot())
		if err != nil {
			return nil, err
		}
		old, existed := cur.Memories[id]
		if req.GetId() != "" && !existed {
			return putResult{notFound: true}, nil
		}
		if !existed && len(cur.Memories) >= maxMemories {
			return putResult{exhausted: true}, nil
		}
		next := memoryEntry{
			Text:    req.GetText(),
			Created: t,
			Updated: t,
			Used:    0,
			Session: "",
		}
		if existed {
			next = old
			next.Text = req.GetText()
			next.Updated = t
		}
		jval, err := durable.ToJsonValue(next)
		if err != nil {
			return nil, err
		}
		if err := draft.Object("memories").Set(id, jval); err != nil {
			return nil, err
		}
		return putResult{entry: &next}, nil
	})
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	res := resAny.(putResult)
	if res.notFound {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no memory %s", req.GetId()))
	}
	if res.exhausted {
		return nil, connect.NewError(connect.CodeResourceExhausted, fmt.Errorf("at most %d memories are kept", maxMemories))
	}
	return pluginv1.PutAgentMemoryResponse_builder{Memory: protoMemory(id, *res.entry)}.Build(), nil
}

func (s *sessionsService) DeleteAgentMemories(_ context.Context, req *pluginv1.DeleteAgentMemoriesRequest) (*pluginv1.DeleteAgentMemoriesResponse, error) {
	_, err := s.harness.Commit(context.Background(), func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, memoryDoc, req.GetOwner(), req.GetOwner())
		if err != nil {
			return nil, err
		}
		if len(req.GetIds()) == 0 {
			jval, err := durable.ToJsonValue(map[string]memoryEntry{})
			if err != nil {
				return nil, err
			}
			return nil, draft.Set("memories", jval)
		}
		mems := draft.Object("memories")
		for _, id := range req.GetIds() {
			mems.Delete(id)
		}
		return nil, nil
	})
	if err != nil {
		return nil, connectErrorFrom(err)
	}
	return &pluginv1.DeleteAgentMemoriesResponse{}, nil
}

func protoMemory(id string, m memoryEntry) *pluginv1.AgentMemory {
	b := pluginv1.AgentMemory_builder{
		Id:         new(id),
		Text:       new(m.Text),
		CreateTime: timestamppb.New(time.UnixMilli(m.Created)),
		UpdateTime: timestamppb.New(time.UnixMilli(m.Updated)),
		SessionId:  new(m.Session),
	}
	if m.Used > 0 {
		b.UseTime = timestamppb.New(time.UnixMilli(m.Used))
	}
	return b.Build()
}

func parseConversationID(id string) (durable.ConversationId, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid conversation id %q", id)
	}
	return durable.ConversationId(n), nil
}

func addUsage(a, b ai.Usage) ai.Usage {
	return ai.Usage{
		Input:       a.Input + b.Input,
		Output:      a.Output + b.Output,
		CacheRead:   a.CacheRead + b.CacheRead,
		CacheWrite:  a.CacheWrite + b.CacheWrite,
		TotalTokens: a.TotalTokens + b.TotalTokens,
		Cost: ai.UsageCost{
			Input:      a.Cost.Input + b.Cost.Input,
			Output:     a.Cost.Output + b.Cost.Output,
			CacheRead:  a.Cost.CacheRead + b.Cost.CacheRead,
			CacheWrite: a.Cost.CacheWrite + b.Cost.CacheWrite,
			Total:      a.Cost.Total + b.Cost.Total,
		},
	}
}

func userMessageText(m ai.UserMessage) string {
	switch c := m.Content.(type) {
	case ai.UserText:
		return string(c)
	case ai.UserContentBlocks:
		var b strings.Builder
		for _, blk := range c {
			if t, ok := blk.(ai.TextContent); ok {
				b.WriteString(t.Text)
			}
		}
		return b.String()
	default:
		return ""
	}
}

func convertDisplayMessage(m ai.Message) (*pluginv1.AgentMessage, bool) {
	switch msg := m.(type) {
	case ai.UserMessage:
		return pluginv1.AgentMessage_builder{
			Role: pluginv1.AiRole_AI_ROLE_USER.Enum(),
			Text: new(userMessageText(msg)),
			Time: timestamppb.New(time.UnixMilli(msg.Timestamp)),
		}.Build(), true
	case ai.AssistantMessage:
		if msg.StopReason == ai.StopReasonStop || msg.StopReason == ai.StopReasonToolUse {
			t := assistantText(&msg)
			if t != "" {
				return pluginv1.AgentMessage_builder{
					Role: pluginv1.AiRole_AI_ROLE_ASSISTANT.Enum(),
					Text: new(t),
					Time: timestamppb.New(time.UnixMilli(msg.Timestamp)),
				}.Build(), true
			}
		}
	}
	return nil, false
}

func collectMessages(ctx context.Context, conv harness.Conversation, max int, errs map[string]string) ([]*pluginv1.AgentMessage, error) {
	var out []*pluginv1.AgentMessage
	var cursor durable.Cursor
	for {
		page, err := conv.Entries(ctx, durable.EntryQuery{}, 200, cursor)
		if err != nil {
			return nil, err
		}
		for _, entry := range page.Items {
			var models []ai.Message
			switch {
			case durable.UserEntry.Is(&entry) || durable.AssistantEntry.Is(&entry):
				if len(entry.Model) > 0 {
					models = entry.Model[:1]
				}
			case entry.Kind == addedEntryKind:
				models = entry.Model
			}
			for i := len(models) - 1; i >= 0; i-- {
				m := models[i]
				shown, ok := convertDisplayMessage(m)
				if !ok {
					continue
				}
				if _, isUser := m.(ai.UserMessage); isUser && durable.UserEntry.Is(&entry) && errs != nil {
					if e := errs[strconv.FormatInt(int64(entry.Id), 10)]; e != "" {
						shown.SetError(e)
					}
				}
				// What a run's model said before calling tools leads its next answer, as one message.
				if am, isAsst := m.(ai.AssistantMessage); isAsst && am.StopReason == ai.StopReasonToolUse && len(out) > 0 && out[len(out)-1].GetRole() == pluginv1.AiRole_AI_ROLE_ASSISTANT {
					newer := out[len(out)-1]
					newer.SetText(joinedTexts([]string{shown.GetText(), newer.GetText()}))
				} else {
					out = append(out, shown)
				}
			}
		}
		if page.Next == nil || len(out) >= max {
			break
		}
		cursor = *page.Next
	}
	if len(out) > max {
		out = out[:max]
	}
	slices.Reverse(out)
	return out, nil
}

func joinedTexts(texts []string) string {
	var parts []string
	for _, t := range texts {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, "\n\n")
}

func collectAnswers(ctx context.Context, conv harness.Conversation, after durable.EntryId) ([]ai.AssistantMessage, error) {
	var out []ai.AssistantMessage
	minID := after + 1
	order := durable.ScanAscending
	var cursor durable.Cursor
	for {
		page, err := conv.Entries(ctx, durable.EntryQuery{
			MinEntryId: &minID,
			Order:      &order,
		}, 200, cursor)
		if err != nil {
			return nil, err
		}
		for _, entry := range page.Items {
			if !durable.AssistantEntry.Is(&entry) || len(entry.Model) == 0 {
				continue
			}
			if am, ok := entry.Model[0].(ai.AssistantMessage); ok {
				if _, shown := convertDisplayMessage(am); shown {
					out = append(out, am)
				}
			}
		}
		if page.Next == nil {
			break
		}
		cursor = *page.Next
	}
	return out, nil
}

// The processor that takes the user's turns to the server's Ask, in place of a
// Pipego LLM service.

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/greatacademy/pipego/frames"
	"github.com/greatacademy/pipego/llm"
	"github.com/greatacademy/pipego/pipeline"
)

const (
	// speechStartTimeout is how long a run's end waits for speech after the voice is silent.
	speechStartTimeout = 3 * time.Second
	// heldAnswerWait is how long an answer held while the user spoke waits for words once the turn ends.
	heldAnswerWait = 500 * time.Millisecond
)

// userText joins the user messages in context from index start on.
func userText(llmCtx *llm.Context, start int) string {
	if llmCtx == nil {
		return ""
	}
	msgs := llmCtx.Messages()
	if start >= len(msgs) {
		return ""
	}
	var texts []string
	for _, m := range msgs[start:] {
		if m.Role != llm.RoleUser {
			continue
		}
		var piece string
		if len(m.Parts) > 0 {
			var parts []string
			for _, p := range m.Parts {
				if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
					parts = append(parts, strings.TrimSpace(p.Text))
				}
			}
			piece = strings.Join(parts, " ")
		} else {
			piece = strings.TrimSpace(m.Content)
		}
		if piece != "" {
			texts = append(texts, piece)
		}
	}
	return strings.Join(texts, " ")
}

type heldChunk struct {
	runID string
	text  string
}

// mavioAssistant asks the server with each turn of the user and speaks the answer.
type mavioAssistant struct {
	*pipeline.BaseProcessor

	ask     asker
	log     *slog.Logger
	prefix  string
	mu      sync.Mutex
	askCtx  map[string]any
	nextID  int
	runID   string
	runText string
	// runCancel cancels the active Ask goroutine; runDone closes when it exits.
	runCancel context.CancelFunc
	runDone   chan struct{}

	answered bool
	speaking bool

	pending       map[string]any
	botSpeaking   bool
	pendingTimer  *time.Timer
	holding       bool
	held          []heldChunk
	heldEnd       map[string]any
	releaseTimer  *time.Timer
	askedMessages int
	speechTimeout time.Duration
	heldWait      time.Duration
}

func newMavioAssistant(ask asker, initialContext map[string]any, log *slog.Logger) *mavioAssistant {
	if log == nil {
		log = slog.Default()
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	ctxCopy := maps.Clone(initialContext)
	if ctxCopy == nil {
		ctxCopy = map[string]any{}
	}
	a := &mavioAssistant{
		ask:           ask,
		log:           log,
		prefix:        hex.EncodeToString(b[:]),
		askCtx:        ctxCopy,
		speechTimeout: speechStartTimeout,
		heldWait:      heldAnswerWait,
	}
	a.BaseProcessor = pipeline.NewBaseProcessor("MavioAssistant", a.handleFrame)
	return a
}

func (a *mavioAssistant) Stop(ctx context.Context) error {
	a.stopReleaseTimer()
	a.cancelRun(ctx, false, false)
	return a.BaseProcessor.Stop(ctx)
}

func (a *mavioAssistant) handleFrame(ctx context.Context, frame frames.Frame, dir pipeline.Direction) error {
	switch f := frame.(type) {
	case *llm.ContextFrame:
		if dir != pipeline.Downstream {
			return a.PushFrame(ctx, frame, dir)
		}
		a.mu.Lock()
		text := userText(f.Context, a.askedMessages)
		if f.Context != nil {
			a.askedMessages = len(f.Context.Messages())
		}
		wasHolding := a.holding
		hasHeld := len(a.held) > 0 || a.heldEnd != nil
		a.holding = false
		a.mu.Unlock()

		if wasHolding {
			a.stopReleaseTimer()
			if hasHeld {
				a.dropHeld(ctx)
				if text != "" {
					a.startRun(text)
				}
				return nil
			}
		}
		if a.steer(ctx, text) {
			return nil
		}
		a.cancelRun(ctx, true, true)
		if text != "" {
			a.startRun(text)
		}
		return nil

	case *frames.UserStartedSpeakingFrame:
		if dir == pipeline.Downstream {
			a.mu.Lock()
			if a.runCancel != nil && !a.answered {
				a.holding = true
			}
			a.mu.Unlock()
		}

	case *frames.UserStoppedSpeakingFrame:
		if dir == pipeline.Downstream {
			a.mu.Lock()
			if a.holding && a.releaseTimer == nil {
				wait := a.heldWait
				a.releaseTimer = time.AfterFunc(wait, a.releaseHeld)
			}
			a.mu.Unlock()
		}

	case *frames.InterruptionFrame:
		a.mu.Lock()
		answered := a.answered
		hasRun := a.runCancel != nil
		a.mu.Unlock()
		if answered || !hasRun {
			a.cancelRun(ctx, false, false)
		}

	case *frames.TransportMessageFrame:
		if dir == pipeline.Downstream {
			if msg, ok := f.Message.(map[string]any); ok {
				a.handleClientMessage(ctx, msg)
			}
		}

	case *frames.BotStartedSpeakingFrame:
		a.mu.Lock()
		a.botSpeaking = true
		a.mu.Unlock()

	case *frames.BotStoppedSpeakingFrame:
		a.mu.Lock()
		a.botSpeaking = false
		a.mu.Unlock()
		a.endPending(ctx)
	}

	return a.PushFrame(ctx, frame, dir)
}

func (a *mavioAssistant) handleClientMessage(ctx context.Context, msg map[string]any) {
	typ, _ := msg["type"].(string)
	switch typ {
	case "context":
		if c, ok := msg["context"].(map[string]any); ok {
			a.mu.Lock()
			a.askCtx = maps.Clone(c)
			a.mu.Unlock()
		}
	case "text":
		if txt, ok := msg["text"].(string); ok {
			trimmed := strings.TrimSpace(txt)
			if trimmed != "" {
				a.cancelRun(ctx, true, true)
				a.startRun(trimmed)
			}
		}
	case "interrupt":
		a.cancelRun(ctx, true, true)
	}
}

func (a *mavioAssistant) wireID(runID string) string {
	return a.prefix + "-" + runID
}

func (a *mavioAssistant) stopReleaseTimer() {
	a.mu.Lock()
	t := a.releaseTimer
	a.releaseTimer = nil
	a.mu.Unlock()
	if t != nil {
		t.Stop()
	}
}

func (a *mavioAssistant) releaseHeld() {
	a.mu.Lock()
	a.releaseTimer = nil
	a.holding = false
	held := a.held
	end := a.heldEnd
	a.held = nil
	a.heldEnd = nil
	a.mu.Unlock()

	ctx := context.Background()
	for _, h := range held {
		a.say(ctx, h.runID, h.text)
	}
	if end != nil {
		a.finish(ctx, end)
	}
}

func (a *mavioAssistant) dropHeld(ctx context.Context) {
	a.mu.Lock()
	a.held = nil
	a.heldEnd = nil
	cancel := a.runCancel
	done := a.runDone
	runID := a.runID
	a.runCancel = nil
	a.runDone = nil
	a.mu.Unlock()

	if cancel != nil {
		_ = a.ask.abort(ctx, a.wireID(runID))
		cancel()
		if done != nil {
			<-done
		}
	}
	a.emitEvent(ctx, map[string]any{"type": "end", "id": runID, "status": "cancelled"})
}

func (a *mavioAssistant) steer(ctx context.Context, text string) bool {
	if text == "" {
		return false
	}
	a.mu.Lock()
	active := a.runCancel != nil && !a.answered
	runID := a.runID
	a.mu.Unlock()
	if !active {
		return false
	}
	if err := a.ask.steer(ctx, a.wireID(runID), text); err != nil {
		a.log.InfoContext(ctx, "voice session: steer", "err", err)
		return false
	}
	a.mu.Lock()
	a.runText = a.runText + " " + text
	joined := a.runText
	a.mu.Unlock()
	a.emitEvent(ctx, map[string]any{"type": "run", "id": runID, "text": joined})
	return true
}

func (a *mavioAssistant) endPending(ctx context.Context) {
	a.mu.Lock()
	pending := a.pending
	a.pending = nil
	timer := a.pendingTimer
	a.pendingTimer = nil
	a.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	if pending != nil {
		a.emitEvent(ctx, pending)
	}
}

func (a *mavioAssistant) cancelRun(ctx context.Context, endResponse, interrupt bool) {
	a.mu.Lock()
	shouldInterrupt := interrupt && (a.speaking || a.botSpeaking || a.pending != nil)
	a.mu.Unlock()
	if shouldInterrupt {
		_ = a.BroadcastInterruption(ctx)
	}
	a.endPending(ctx)

	a.mu.Lock()
	cancel := a.runCancel
	done := a.runDone
	runID := a.runID
	a.runCancel = nil
	a.runDone = nil
	wasSpeaking := a.speaking
	a.speaking = false
	a.mu.Unlock()

	if cancel != nil {
		_ = a.ask.abort(ctx, a.wireID(runID))
		cancel()
		if done != nil {
			<-done
		}
		a.emitEvent(ctx, map[string]any{"type": "end", "id": runID, "status": "cancelled"})
	}
	if wasSpeaking && endResponse {
		_ = a.PushFrame(ctx, frames.NewLLMFullResponseEndFrame(), pipeline.Downstream)
	}
}

func (a *mavioAssistant) startRun(text string) {
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.mu.Lock()
	a.nextID++
	runID := strconv.Itoa(a.nextID)
	a.runID = runID
	a.runText = text
	a.answered = false
	a.runCancel = cancel
	a.runDone = done
	askCtx := maps.Clone(a.askCtx)
	a.mu.Unlock()

	a.Go(func() {
		defer close(done)
		a.runRequest(runCtx, runID, text, askCtx)
	})
}

func (a *mavioAssistant) runRequest(ctx context.Context, runID, text string, askCtx map[string]any) {
	a.emitEvent(ctx, map[string]any{"type": "run", "id": runID, "text": text})
	request := map[string]any{
		"text":   text,
		"spoken": true,
		"runId":  a.wireID(runID),
	}
	if len(askCtx) > 0 {
		request["context"] = askCtx
	}
	answered := false
	end := map[string]any{"type": "end", "id": runID, "status": "failed"}

	for resp, err := range a.ask.ask(ctx, request) {
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			a.log.WarnContext(ctx, "voice session: Ask failed", "err", err)
			code := "unavailable"
			var ae *askError
			if errors.As(err, &ae) {
				code = ae.code
			}
			a.emitEvent(ctx, map[string]any{"type": "error", "code": code, "message": err.Error()})
			break
		}
		if ctx.Err() != nil {
			return
		}
		switch {
		case resp["understood"] != nil:
			if m, ok := resp["understood"].(map[string]any); ok {
				ev := maps.Clone(m)
				ev["type"] = "intent"
				a.emitEvent(ctx, ev)
			}
		case resp["tool"] != nil:
			if m, ok := resp["tool"].(map[string]any); ok {
				ev := maps.Clone(m)
				ev["type"] = "tool"
				a.emitEvent(ctx, ev)
			}
		case resp["action"] != nil:
			a.emitEvent(ctx, map[string]any{"type": "action", "action": resp["action"]})
		case resp["confirmation"] != nil:
			if m, ok := resp["confirmation"].(map[string]any); ok {
				ev := maps.Clone(m)
				ev["type"] = "confirm"
				a.emitEvent(ctx, ev)
			}
		case resp["answer"] != nil:
			if ans, ok := resp["answer"].(string); ok {
				answered = true
				a.say(ctx, runID, ans)
			}
		case resp["done"] != nil:
			a.mu.Lock()
			a.answered = true
			a.mu.Unlock()
			if doneMap, ok := resp["done"].(map[string]any); ok {
				doneAns, _ := doneMap["answer"].(string)
				if !answered && doneAns != "" {
					a.say(ctx, runID, doneAns)
				}
				status := "completed"
				if cancelled, _ := doneMap["cancelled"].(bool); cancelled {
					status = "cancelled"
				}
				convID, _ := doneMap["conversationId"].(string)
				lang, _ := doneMap["language"].(string)
				end = map[string]any{
					"type":            "end",
					"id":              runID,
					"status":          status,
					"conversation_id": convID,
					"answer":          doneAns,
					"language":        lang,
				}
			}
		}
	}

	if ctx.Err() != nil {
		return
	}

	a.mu.Lock()
	if a.runID == runID {
		a.runCancel = nil
		a.runDone = nil
	}
	holding := a.holding
	if holding {
		a.heldEnd = end
	}
	a.mu.Unlock()
	if holding {
		return
	}
	a.finish(ctx, end)
}

func (a *mavioAssistant) finish(ctx context.Context, end map[string]any) {
	a.mu.Lock()
	wasSpeaking := a.speaking
	if !wasSpeaking {
		a.mu.Unlock()
		a.emitEvent(ctx, end)
		return
	}
	a.speaking = false
	a.pending = end
	timeout := a.speechTimeout
	if a.pendingTimer != nil {
		a.pendingTimer.Stop()
	}
	a.pendingTimer = time.AfterFunc(timeout, func() {
		a.mu.Lock()
		botSpeaking := a.botSpeaking
		a.mu.Unlock()
		if !botSpeaking {
			a.endPending(context.Background())
		}
	})
	a.mu.Unlock()
	_ = a.PushFrame(ctx, frames.NewLLMFullResponseEndFrame(), pipeline.Downstream)
}

func (a *mavioAssistant) say(ctx context.Context, runID, text string) {
	a.mu.Lock()
	a.answered = true
	if a.holding {
		a.held = append(a.held, heldChunk{runID: runID, text: text})
		a.mu.Unlock()
		return
	}
	startSpeech := false
	if !a.speaking {
		a.speaking = true
		startSpeech = true
	}
	a.mu.Unlock()

	if startSpeech {
		_ = a.PushFrame(ctx, frames.NewLLMFullResponseStartFrame(), pipeline.Downstream)
	}
	a.emitEvent(ctx, map[string]any{"type": "answer", "id": runID, "text": text})
	_ = a.PushFrame(ctx, frames.NewLLMTextFrame(text), pipeline.Downstream)
}

func (a *mavioAssistant) emitEvent(ctx context.Context, ev map[string]any) {
	if ctx.Err() != nil {
		ctx = context.Background()
	}
	_ = a.PushFrame(ctx, frames.NewOutputTransportMessageUrgentFrame(ev), pipeline.Downstream)
}

// formatWireRunID is unused externally; kept for debugging clarity.
var _ = fmt.Sprintf

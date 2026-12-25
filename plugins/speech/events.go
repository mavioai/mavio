// Processors turning pipeline frames into Mavio's client protocol events.

package main

import (
	"context"

	"github.com/greatacademy/pipego/frames"
	"github.com/greatacademy/pipego/pipeline"
)

// sessionEvents turns user turns, transcripts, and bot speech frames into
// urgent JSON transport messages for the client.
type sessionEvents struct {
	*pipeline.BaseProcessor
}

func newSessionEvents() *sessionEvents {
	se := &sessionEvents{}
	se.BaseProcessor = pipeline.NewBaseProcessor("SessionEvents", se.handleFrame)
	return se
}

func (se *sessionEvents) handleFrame(ctx context.Context, frame frames.Frame, dir pipeline.Direction) error {
	if err := se.PushFrame(ctx, frame, dir); err != nil {
		return err
	}
	if ev := frameEvent(frame, dir); ev != nil {
		return se.PushFrame(ctx, frames.NewOutputTransportMessageUrgentFrame(ev), pipeline.Downstream)
	}
	return nil
}

func frameEvent(frame frames.Frame, dir pipeline.Direction) map[string]any {
	switch f := frame.(type) {
	case *frames.UserStartedSpeakingFrame:
		if dir != pipeline.Downstream {
			return nil
		}
		return map[string]any{"type": "user_started"}
	case *frames.UserStoppedSpeakingFrame:
		if dir != pipeline.Downstream {
			return nil
		}
		return map[string]any{"type": "user_stopped"}
	case *frames.TranscriptionFrame:
		if dir != pipeline.Downstream {
			return nil
		}
		ev := map[string]any{
			"type":  "transcript",
			"text":  f.Text,
			"final": true,
		}
		if f.Language != "" {
			ev["language"] = f.Language
		}
		return ev
	case *frames.InterimTranscriptionFrame:
		if dir != pipeline.Downstream {
			return nil
		}
		ev := map[string]any{
			"type":  "transcript",
			"text":  f.Text,
			"final": false,
		}
		if f.Language != "" {
			ev["language"] = f.Language
		}
		return ev
	case *frames.BotStartedSpeakingFrame:
		// OutputTransport emits BotStartedSpeakingFrame both upstream and
		// downstream; emit the client event once (from the upstream copy).
		if dir != pipeline.Upstream {
			return nil
		}
		return map[string]any{"type": "bot_started"}
	case *frames.BotStoppedSpeakingFrame:
		if dir != pipeline.Upstream {
			return nil
		}
		return map[string]any{"type": "bot_stopped"}
	default:
		return nil
	}
}

// interruptNotifier forwards downstream InterruptionFrames as {"type": "interrupt"}
// urgent transport messages right before the WebSocket output transport so the
// client drops buffered audio it has not played yet.
type interruptNotifier struct {
	*pipeline.BaseProcessor
}

func newInterruptNotifier() *interruptNotifier {
	n := &interruptNotifier{}
	n.BaseProcessor = pipeline.NewBaseProcessor("InterruptNotifier", n.handleFrame)
	return n
}

func (n *interruptNotifier) handleFrame(ctx context.Context, frame frames.Frame, dir pipeline.Direction) error {
	if dir == pipeline.Downstream {
		if _, ok := frame.(*frames.InterruptionFrame); ok {
			_ = n.PushFrame(ctx, frames.NewOutputTransportMessageUrgentFrame(map[string]any{"type": "interrupt"}), pipeline.Downstream)
		}
	}
	return n.PushFrame(ctx, frame, dir)
}

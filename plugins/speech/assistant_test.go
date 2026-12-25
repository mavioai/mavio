package main

import (
	"context"
	"iter"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/greatacademy/pipego/frames"
	"github.com/greatacademy/pipego/llm"
	"github.com/greatacademy/pipego/pipeline"
)

type fakeAsk struct {
	mu       sync.Mutex
	plans    [][]any // each item is map[string]any or time.Duration
	requests []map[string]any
	steers   [][2]string
	aborts   []string
}

func newFakeAsk(plans ...[]any) *fakeAsk {
	return &fakeAsk{plans: plans}
}

func (f *fakeAsk) close() error { return nil }

func (f *fakeAsk) ask(ctx context.Context, req map[string]any) iter.Seq2[map[string]any, error] {
	f.mu.Lock()
	cp := make(map[string]any, len(req))
	for k, v := range req {
		cp[k] = v
	}
	f.requests = append(f.requests, cp)
	var plan []any
	if len(f.plans) > 0 {
		plan = f.plans[0]
		f.plans = f.plans[1:]
	}
	f.mu.Unlock()

	return func(yield func(map[string]any, error) bool) {
		for _, step := range plan {
			switch s := step.(type) {
			case time.Duration:
				select {
				case <-time.After(s):
				case <-ctx.Done():
					return
				}
			case map[string]any:
				if ctx.Err() != nil {
					return
				}
				if !yield(s, nil) {
					return
				}
			}
		}
	}
}

func (f *fakeAsk) steer(_ context.Context, runID, text string) error {
	f.mu.Lock()
	f.steers = append(f.steers, [2]string{runID, text})
	f.mu.Unlock()
	return nil
}

func (f *fakeAsk) abort(_ context.Context, runID string) error {
	f.mu.Lock()
	f.aborts = append(f.aborts, runID)
	f.mu.Unlock()
	return nil
}

type frameCollector struct {
	*pipeline.BaseProcessor
	mu     sync.Mutex
	frames []frames.Frame
}

func newFrameCollector() *frameCollector {
	c := &frameCollector{}
	c.BaseProcessor = pipeline.NewBaseProcessor("Collector", func(ctx context.Context, f frames.Frame, dir pipeline.Direction) error {
		if dir == pipeline.Downstream {
			c.mu.Lock()
			c.frames = append(c.frames, f)
			c.mu.Unlock()
		}
		return c.PushFrame(ctx, f, dir)
	})
	return c
}

func (c *frameCollector) snapshot() []frames.Frame {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.frames)
}

func collectEvents(fs []frames.Frame) []map[string]any {
	var out []map[string]any
	for _, f := range fs {
		if u, ok := f.(*frames.TransportMessageUrgentFrame); ok {
			if m, ok := u.Message.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func eventTypes(fs []frames.Frame) []string {
	evs := collectEvents(fs)
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i], _ = e["type"].(string)
	}
	return out
}

func speechSeq(fs []frames.Frame) []string {
	var out []string
	for _, f := range fs {
		switch x := f.(type) {
		case *frames.LLMFullResponseStartFrame:
			out = append(out, "start")
		case *frames.LLMTextFrame:
			out = append(out, x.Text)
		case *frames.LLMFullResponseEndFrame:
			out = append(out, "end")
		}
	}
	return out
}

func makeCtxFrame(pairs ...[2]string) *llm.ContextFrame {
	msgs := make([]llm.Message, len(pairs))
	for i, p := range pairs {
		msgs[i] = llm.Message{Role: llm.Role(p[0]), Content: p[1]}
	}
	return llm.NewContextFrame(llm.NewContext(msgs...))
}

func runAssistantTest(t *testing.T, a *mavioAssistant, steps []any) []frames.Frame {
	t.Helper()
	col := newFrameCollector()
	pipe := pipeline.New(a, col)
	ctx := context.Background()
	if err := pipe.Start(ctx); err != nil {
		t.Fatal(err)
	}
	_ = pipe.QueueFrame(ctx, frames.NewStartFrame(), pipeline.Downstream)
	for _, s := range steps {
		switch item := s.(type) {
		case time.Duration:
			time.Sleep(item)
		case frames.Frame:
			_ = pipe.QueueFrame(ctx, item, pipeline.Downstream)
		}
	}
	if err := pipe.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	return col.snapshot()
}

func TestUserText(t *testing.T) {
	cases := []struct {
		msgs  [][2]string
		start int
		want  string
	}{
		{[][2]string{{"user", "hi"}}, 0, "hi"},
		{[][2]string{{"user", "a"}, {"assistant", "b"}, {"user", "play"}, {"user", "the matrix"}}, 2, "play the matrix"},
		{[][2]string{{"user", "a"}, {"assistant", "b"}}, 1, ""},
		{[][2]string{{"user", "how's the weather"}, {"user", "and tomorrow"}}, 1, "and tomorrow"},
	}
	for _, tc := range cases {
		f := makeCtxFrame(tc.msgs...)
		if got := userText(f.Context, tc.start); got != tc.want {
			t.Errorf("userText(%v, %d) = %q, want = %q", tc.msgs, tc.start, got, tc.want)
		}
	}
}

func TestAssistantAnswerIsSpoken(t *testing.T) {
	ask := newFakeAsk([]any{
		map[string]any{"understood": map[string]any{"text": "hi", "ai": true}},
		map[string]any{"answer": "Hel"},
		map[string]any{"answer": "lo"},
		map[string]any{"done": map[string]any{"answer": "Hello", "language": "en", "conversationId": "c1"}},
	})
	a := newMavioAssistant(ask, nil, nil)
	a.speechTimeout = 50 * time.Millisecond
	down := runAssistantTest(t, a, []any{
		makeCtxFrame([2]string{"user", "hi"}),
		150 * time.Millisecond,
	})
	if len(ask.requests) != 1 || ask.requests[0]["text"] != "hi" {
		t.Fatalf("requests = %+v", ask.requests)
	}
	if got := eventTypes(down); !slices.Equal(got, []string{"run", "intent", "answer", "answer", "end"}) {
		t.Errorf("events = %v", got)
	}
	if got := speechSeq(down); !slices.Equal(got, []string{"start", "Hel", "lo", "end"}) {
		t.Errorf("speech = %v", got)
	}
}

func TestAssistantEndFollowsSpeech(t *testing.T) {
	ask := newFakeAsk([]any{
		map[string]any{"answer": "Hello"},
		map[string]any{"done": map[string]any{"answer": "Hello", "conversationId": "c1"}},
	})
	down := runAssistantTest(t, newMavioAssistant(ask, nil, nil), []any{
		makeCtxFrame([2]string{"user", "hi"}),
		80 * time.Millisecond,
		frames.NewBotStartedSpeakingFrame(),
		frames.NewBotStoppedSpeakingFrame(),
		50 * time.Millisecond,
	})
	evs := collectEvents(down)
	end := evs[len(evs)-1]
	if end["type"] != "end" || end["status"] != "completed" || end["conversation_id"] != "c1" || end["answer"] != "Hello" {
		t.Errorf("end = %+v", end)
	}
}

func TestAssistantFastPathAnswerInDone(t *testing.T) {
	ask := newFakeAsk([]any{
		map[string]any{"understood": map[string]any{"intent": "pause"}},
		map[string]any{"done": map[string]any{"answer": "Paused."}},
	})
	a := newMavioAssistant(ask, nil, nil)
	a.speechTimeout = 50 * time.Millisecond
	down := runAssistantTest(t, a, []any{
		makeCtxFrame([2]string{"user", "pause"}),
		120 * time.Millisecond,
	})
	if got := speechSeq(down); !slices.Equal(got, []string{"start", "Paused.", "end"}) {
		t.Errorf("speech = %v", got)
	}
}

func TestAssistantNextTurnSteers(t *testing.T) {
	ask := newFakeAsk([]any{
		map[string]any{"understood": map[string]any{"text": "play"}},
		150 * time.Millisecond,
		map[string]any{"done": map[string]any{"answer": "Playing The Matrix."}},
	})
	a := newMavioAssistant(ask, nil, nil)
	a.speechTimeout = 50 * time.Millisecond
	down := runAssistantTest(t, a, []any{
		makeCtxFrame([2]string{"user", "play"}),
		50 * time.Millisecond,
		frames.NewInterruptionFrame(),
		makeCtxFrame([2]string{"user", "play"}, [2]string{"user", "the matrix"}),
		220 * time.Millisecond,
	})
	if len(ask.requests) != 1 || len(ask.steers) != 1 || ask.steers[0][1] != "the matrix" || len(ask.aborts) != 0 {
		t.Fatalf("requests=%+v steers=%+v aborts=%+v", ask.requests, ask.steers, ask.aborts)
	}
	if got := speechSeq(down); !slices.Equal(got, []string{"start", "Playing The Matrix.", "end"}) {
		t.Errorf("speech = %v", got)
	}
}

func TestAssistantInterruptionAbortsAnswer(t *testing.T) {
	ask := newFakeAsk([]any{
		map[string]any{"answer": "Playing"},
		500 * time.Millisecond,
		map[string]any{"done": map[string]any{"answer": "Playing"}},
	})
	down := runAssistantTest(t, newMavioAssistant(ask, nil, nil), []any{
		makeCtxFrame([2]string{"user", "play x"}),
		60 * time.Millisecond,
		frames.NewInterruptionFrame(),
		60 * time.Millisecond,
	})
	if got := eventTypes(down); !slices.Equal(got, []string{"run", "answer", "end"}) {
		t.Errorf("events = %v", got)
	}
	evs := collectEvents(down)
	if evs[len(evs)-1]["status"] != "cancelled" {
		t.Errorf("end = %+v", evs[len(evs)-1])
	}
	if len(ask.aborts) != 1 {
		t.Errorf("aborts = %v", ask.aborts)
	}
}

func TestAssistantAnswerHeldWhileUserSpeaksIsDropped(t *testing.T) {
	ask := newFakeAsk(
		[]any{
			80 * time.Millisecond,
			map[string]any{"answer": "Ha, thanks!"},
			map[string]any{"done": map[string]any{"answer": "Ha, thanks!", "conversationId": "c1"}},
		},
		[]any{
			map[string]any{"answer": "I can't check the weather."},
			map[string]any{"done": map[string]any{"conversationId": "c1"}},
		},
	)
	a := newMavioAssistant(ask, nil, nil)
	a.speechTimeout = 50 * time.Millisecond
	down := runAssistantTest(t, a, []any{
		makeCtxFrame([2]string{"user", "you're fun"}),
		30 * time.Millisecond,
		frames.NewUserStartedSpeakingFrame(),
		frames.NewInterruptionFrame(),
		120 * time.Millisecond,
		frames.NewUserStoppedSpeakingFrame(),
		makeCtxFrame([2]string{"user", "you're fun"}, [2]string{"user", "how's the weather"}),
		150 * time.Millisecond,
	})
	if len(ask.requests) != 2 || ask.requests[0]["text"] != "you're fun" || ask.requests[1]["text"] != "how's the weather" {
		t.Fatalf("requests = %+v", ask.requests)
	}
	if got := speechSeq(down); !slices.Equal(got, []string{"start", "I can't check the weather.", "end"}) {
		t.Errorf("speech = %v", got)
	}
}

func TestAssistantAnswerHeldThroughWordlessTurnIsSpoken(t *testing.T) {
	ask := newFakeAsk([]any{
		60 * time.Millisecond,
		map[string]any{"answer": "Hello"},
		map[string]any{"done": map[string]any{"answer": "Hello", "conversationId": "c1"}},
	})
	a := newMavioAssistant(ask, nil, nil)
	a.heldWait = 80 * time.Millisecond
	a.speechTimeout = 50 * time.Millisecond
	down := runAssistantTest(t, a, []any{
		makeCtxFrame([2]string{"user", "hi"}),
		20 * time.Millisecond,
		frames.NewUserStartedSpeakingFrame(),
		frames.NewInterruptionFrame(),
		100 * time.Millisecond,
		frames.NewUserStoppedSpeakingFrame(),
		200 * time.Millisecond,
	})
	if got := speechSeq(down); !slices.Equal(got, []string{"start", "Hello", "end"}) {
		t.Errorf("speech = %v", got)
	}
	if got := eventTypes(down); !slices.Equal(got, []string{"run", "answer", "end"}) {
		t.Errorf("events = %v", got)
	}
}

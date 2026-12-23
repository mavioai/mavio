package subtitles

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/libs/subtitle"
)

func TestAlignLinesToWords(t *testing.T) {
	words := []timedWord{
		{Start: 1000 * time.Millisecond, End: 1300 * time.Millisecond, Text: "Hello"},
		{Start: 1300 * time.Millisecond, End: 1600 * time.Millisecond, Text: "world"},
		{Start: 1700 * time.Millisecond, End: 2000 * time.Millisecond, Text: "how"},
		{Start: 2000 * time.Millisecond, End: 2200 * time.Millisecond, Text: "are"},
		{Start: 2200 * time.Millisecond, End: 2600 * time.Millisecond, Text: "you"},
	}
	lines := []string{"Hello world,", "how are you?"}
	got, ok := alignLinesToWords(lines, words)
	if !ok {
		t.Fatal("alignLinesToWords returned ok = false, want true")
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want = 2", len(got))
	}
	if got[0].Start != 1000*time.Millisecond || got[0].End != 1600*time.Millisecond || got[0].Text != "Hello world," {
		t.Errorf("got[0] = %+v, want [1s..1.6s] Hello world,", got[0])
	}
	if got[1].Start != 1700*time.Millisecond || got[1].End != 2600*time.Millisecond || got[1].Text != "how are you?" {
		t.Errorf("got[1] = %+v, want [1.7s..2.6s] how are you?", got[1])
	}
}

func TestResegmentTranscriptionSelfRepair(t *testing.T) {
	e := newEnv(t)
	var calls atomic.Int32
	ai := &fakeAI{
		answer: func(req *pluginv1.CompleteAiRequest) (string, error) {
			n := calls.Add(1)
			if n == 1 {
				// First attempt alters text (low similarity) -> triggers self-repair.
				return "Completely rewritten text<br>that does not match", nil
			}
			// Second attempt preserves text verbatim with <br>.
			return "This is a very long spoken sentence<br>that should be split naturally here", nil
		},
	}
	e.rt.AI = func() (pluginv1connect.AiGatewayServiceClient, bool) { return ai, true }
	e.s.Translation.Translator = "ai/p/m"

	rawWords := strings.Fields("This is a very long spoken sentence that should be split naturally here")
	words := make([]timedWord, len(rawWords))
	for i, w := range rawWords {
		words[i] = timedWord{
			Start: time.Duration(i) * time.Second,
			End:   time.Duration(i+1) * time.Second,
			Text:  w,
		}
	}
	cues := []timedCue{
		{
			Cue: subtitle.Cue{
				Index: 1,
				Start: 0,
				End:   13 * time.Second, // > maxCue (10s), triggers re-segmentation
				Text:  "This is a very long spoken sentence that should be split naturally here",
			},
			Words: words,
		},
	}

	got := e.rt.resegmentTranscription(e.ctx, "en", cues, &e.s)
	if calls.Load() != 2 {
		t.Errorf("AI calls = %d, want = 2 (1 failed + 1 self-repaired)", calls.Load())
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d (%+v), want = 2", len(got), got)
	}
	if got[0].Text != "This is a very long spoken sentence" || got[0].Start != 0 || got[0].End != 7*time.Second {
		t.Errorf("got[0] = %+v, want [0s..7s] 'This is a very long spoken sentence'", got[0])
	}
	if got[1].Text != "that should be split naturally here" || got[1].Start != 7*time.Second || got[1].End != 13*time.Second {
		t.Errorf("got[1] = %+v, want [7s..13s] 'that should be split naturally here'", got[1])
	}
}

func TestResegmentTranscriptionFallbackOnPersistentHallucination(t *testing.T) {
	e := newEnv(t)
	var calls atomic.Int32
	ai := &fakeAI{
		answer: func(_ *pluginv1.CompleteAiRequest) (string, error) {
			calls.Add(1)
			return "Hallucinated garbage<br>every single time", nil
		},
	}
	e.rt.AI = func() (pluginv1connect.AiGatewayServiceClient, bool) { return ai, true }
	e.s.Translation.Translator = "ai/p/m"

	cues := []timedCue{
		{
			Cue: subtitle.Cue{Index: 1, Start: 0, End: 12 * time.Second, Text: "Original long spoken line that stays intact"},
			Words: []timedWord{
				{Start: 0, End: 6 * time.Second, Text: "Original long spoken"},
				{Start: 6 * time.Second, End: 12 * time.Second, Text: "line that stays intact"},
			},
		},
	}
	got := e.rt.resegmentTranscription(e.ctx, "en", cues, &e.s)
	if calls.Load() != resegmentMaxAttempts {
		t.Errorf("AI calls = %d, want = %d", calls.Load(), resegmentMaxAttempts)
	}
	if len(got) != 1 || got[0].Text != "Original long spoken line that stays intact" {
		t.Fatalf("got = %+v, want original cue preserved on fallback", got)
	}
}

func TestResegmentTranscriptionPreservesShortRapidDialogue(t *testing.T) {
	e := newEnv(t)
	var calls atomic.Int32
	ai := &fakeAI{
		answer: func(_ *pluginv1.CompleteAiRequest) (string, error) {
			calls.Add(1)
			return "should not be called", nil
		},
	}
	e.rt.AI = func() (pluginv1connect.AiGatewayServiceClient, bool) { return ai, true }
	e.s.Translation.Translator = "ai/p/m"

	cues := []timedCue{
		{
			Cue:   subtitle.Cue{Index: 1, Start: 1000 * time.Millisecond, End: 1800 * time.Millisecond, Text: "ダメですか?"},
			Words: []timedWord{{Start: 1000 * time.Millisecond, End: 1400 * time.Millisecond, Text: "ダメ"}, {Start: 1400 * time.Millisecond, End: 1800 * time.Millisecond, Text: "ですか"}},
		},
		{
			Cue:   subtitle.Cue{Index: 2, Start: 2000 * time.Millisecond, End: 2500 * time.Millisecond, Text: "ダメ"},
			Words: []timedWord{{Start: 2000 * time.Millisecond, End: 2500 * time.Millisecond, Text: "ダメ"}},
		},
		{
			Cue:   subtitle.Cue{Index: 3, Start: 2700 * time.Millisecond, End: 3500 * time.Millisecond, Text: "どうしてもダメですか?"},
			Words: []timedWord{{Start: 2700 * time.Millisecond, End: 3100 * time.Millisecond, Text: "どうしても"}, {Start: 3100 * time.Millisecond, End: 3500 * time.Millisecond, Text: "ダメですか"}},
		},
	}

	got := e.rt.resegmentTranscription(e.ctx, "ja", cues, &e.s)
	if calls.Load() != 0 {
		t.Errorf("AI calls = %d, want = 0 (short rapid dialogue must not be merged)", calls.Load())
	}
	if len(got) != 3 || got[0].Text != "ダメですか?" || got[1].Text != "ダメ" || got[2].Text != "どうしてもダメですか?" {
		t.Fatalf("got = %+v, want 3 original dialogue cues preserved", got)
	}
}

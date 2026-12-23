package subtitles

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/libs/subtitle"
)

func TestProofreadTranscription(t *testing.T) {
	e := newEnv(t)
	var sawPrompt string
	ai := &fakeAI{
		answer: func(req *pluginv1.CompleteAiRequest) (string, error) {
			sawPrompt = req.GetSystem() + "\n" + req.GetMessages()[0].GetText()
			return `{"fixes":[{"index":2,"text":"お二人とも人妻です"},{"index":99,"text":"ignored"}]}`, nil
		},
	}
	e.rt.AI = func() (pluginv1connect.AiGatewayServiceClient, bool) { return ai, true }
	e.s.Translation.Translator = "ai/p/m"
	tgt := &target{item: e.movie, owner: e.movie}
	cues := []subtitle.Cue{
		{Index: 1, Start: time.Second, End: 2 * time.Second, Text: "はじめまして"},
		{Index: 2, Start: 3 * time.Second, End: 5 * time.Second, Text: "お二人とも一妻です"},
		{Index: 3, Start: 6 * time.Second, End: 7 * time.Second, Text: "はい"},
	}
	prog := e.rt.progressOf(core.NewID(), nil)
	got := e.rt.proofreadTranscription(e.ctx, tgt, "ja", cues, prog, &e.s)
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want = 3", len(got))
	}
	if got[0].Text != "はじめまして" || got[1].Text != "お二人とも人妻です" || got[2].Text != "はい" {
		t.Errorf("got = [%q, %q, %q], want = [はじめまして, お二人とも人妻です, はい]", got[0].Text, got[1].Text, got[2].Text)
	}
	if !strings.Contains(sawPrompt, "Japanese") || !strings.Contains(sawPrompt, "2: お二人とも一妻です") {
		t.Errorf("prompt missing expected context: %s", sawPrompt)
	}
	if prog.Proofread.Finished == nil || prog.Proofread.Done != 1 || prog.Proofread.Total != 1 {
		t.Errorf("progress = %+v, want finished 1/1", prog.Proofread)
	}
}

func TestProofreadFixValid(t *testing.T) {
	tests := []struct {
		name  string
		orig  string
		fixed string
		lang  string
		want  bool
	}{
		{"homophone_ja", "お二人とも一妻です", "お二人とも人妻です", "ja", true},
		{"kana_to_kanji_short_ja", "うそ", "嘘", "ja", true},
		{"kanji_only_ja", "東京", "京都", "ja", true},
		{"english_typo", "Welcome to the Mavio server", "Welcome to the Mavio service", "en", true},
		{"truncated_ja", "今日はとてもいい天気ですね", "今日は", "ja", false},
		{"bloated_en", "Hello world", "Hello world this is a completely fabricated long sentence added by hallucination", "en", false},
		{"translated_ja_to_en", "お二人とも一妻です", "Both of them are married", "ja", false},
		{"translated_ja_to_zh", "今日はとてもいい天気ですね", "今天天气非常好", "ja", false},
		{"translated_en_to_zh", "Hello everyone", "大家好", "en", false},
		{"translated_en_to_fr", "Welcome to the Mavio media server", "Bienvenue sur le serveur multimédia Mavio", "en", false},
		{"unrelated_rewrite", "昨日は渋谷で友達と映画を見ました", "明日は大阪へ出張に行く予定です", "ja", false},
		{"empty_fix", "はじめまして", "   ", "ja", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := proofreadFixValid(tc.orig, tc.fixed, tc.lang); got != tc.want {
				t.Errorf("proofreadFixValid(%q, %q, %q) = %v, want = %v", tc.orig, tc.fixed, tc.lang, got, tc.want)
			}
		})
	}
}

func TestProofreadTranscriptionConcurrentAndGuard(t *testing.T) {
	e := newEnv(t)
	var inFlight, maxInFlight atomic.Int32
	ai := &fakeAI{
		answer: func(req *pluginv1.CompleteAiRequest) (string, error) {
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer inFlight.Add(-1)
			text := req.GetMessages()[0].GetText()
			if strings.Contains(text, "1: Hello wrold today") {
				// One valid fix (#1) and one hallucinated translation (#2) that must be rejected.
				return `{"fixes":[{"index":1,"text":"Hello world today"},{"index":2,"text":"你好世界"}]}`, nil
			}
			if strings.Contains(text, "51: Second btach line") {
				return `{"fixes":[{"index":51,"text":"Second batch line"}]}`, nil
			}
			return `{"fixes":[]}`, nil
		},
	}
	e.rt.AI = func() (pluginv1connect.AiGatewayServiceClient, bool) { return ai, true }
	e.s.Translation.Translator = "ai/p/m"
	e.s.Translation.Concurrency = 4
	tgt := &target{item: e.movie, owner: e.movie}

	cues := make([]subtitle.Cue, 105)
	for i := range cues {
		cues[i] = subtitle.Cue{
			Index: i + 1,
			Start: time.Duration(i) * time.Second,
			End:   time.Duration(i+1) * time.Second,
			Text:  fmt.Sprintf("Line number %d here", i+1),
		}
	}
	cues[0].Text = "Hello wrold today"
	cues[1].Text = "How are you doing"
	cues[50].Text = "Second btach line"

	prog := e.rt.progressOf(core.NewID(), nil)
	got := e.rt.proofreadTranscription(e.ctx, tgt, "en", cues, prog, &e.s)
	if got[0].Text != "Hello world today" {
		t.Errorf("got[0].Text = %q, want = %q", got[0].Text, "Hello world today")
	}
	if got[1].Text != "How are you doing" {
		t.Errorf("got[1].Text = %q, want = %q (guard should reject Chinese translation)", got[1].Text, "How are you doing")
	}
	if got[50].Text != "Second batch line" {
		t.Errorf("got[50].Text = %q, want = %q", got[50].Text, "Second batch line")
	}
	if prog.Proofread.Finished == nil || prog.Proofread.Done != 3 || prog.Proofread.Total != 3 {
		t.Errorf("progress = %+v, want finished 3/3", prog.Proofread)
	}
}

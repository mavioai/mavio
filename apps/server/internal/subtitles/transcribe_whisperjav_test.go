package subtitles

import (
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/subtitle"
)

func TestIsJapaneseNonverbal(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"あ。", true},
		{"は！", true},
		{"ふっ", true},
		{"ん…", true},
		{"あ、あ、あ", true},
		{"はぁはぁ", true},
		{"ちゅっ", true},
		{"。。。", true},
		{"はい", false},
		{"うん", false},
		{"おやすみ", false},
		{"気持ちいい", false},
		{"おふろ", false},
		{"うち", false},
		{"ちょっと待って", false},
		{"ダメですか?", false},
		{"やってる", false},
		{"OK", false},
	}
	for _, tc := range tests {
		if got := isJapaneseNonverbal(tc.text); got != tc.want {
			t.Errorf("isJapaneseNonverbal(%q) = %v, want = %v", tc.text, got, tc.want)
		}
	}
}

func TestRetimeAnomalousStarts(t *testing.T) {
	cues := []subtitle.Cue{
		// 3 CJK chars smeared across 9s -> start pulled in to end - 1s (minShow).
		{Index: 1, Start: 1 * time.Second, End: 10 * time.Second, Text: "大丈夫"},
		// 8 CJK chars across 9s -> legitimate slow speech (8 >= 1.0 * 5.0), untouched.
		{Index: 2, Start: 11 * time.Second, End: 20 * time.Second, Text: "本当に大丈夫ですよ"},
		// > 12s duration hallucination -> pulled in.
		{Index: 3, Start: 25 * time.Second, End: 40 * time.Second, Text: "ありがとうございます"},
	}
	got := retimeAnomalousStarts(cues, "ja")
	if got[0].Start != 9*time.Second || got[0].End != 10*time.Second {
		t.Errorf("got[0] = [%s..%s], want [9s..10s]", got[0].Start, got[0].End)
	}
	if got[1].Start != 11*time.Second || got[1].End != 20*time.Second {
		t.Errorf("got[1] = [%s..%s], want unchanged [11s..20s]", got[1].Start, got[1].End)
	}
	if got[2].Start <= 25*time.Second || got[2].End != 40*time.Second {
		t.Errorf("got[2] = [%s..%s], want start pulled later with end=40s", got[2].Start, got[2].End)
	}
}

func TestWatermarkSymbolAndCrossCueDedup(t *testing.T) {
	if !invented("♪ 音楽 ♪") || !invented("★字幕提供★") || !invented("🐯 Sound") {
		t.Error("invented() should drop emoji/symbol watermarks")
	}
	if invented("普通のセリフです") {
		t.Error("invented() should keep normal Japanese dialogue")
	}

	cues := []subtitle.Cue{
		{Index: 1, Start: 1 * time.Second, End: 2 * time.Second, Text: "おはようございます"},
		{Index: 2, Start: 2500 * time.Millisecond, End: 3500 * time.Millisecond, Text: "おはようございます"},
		{Index: 3, Start: 4 * time.Second, End: 5 * time.Second, Text: "おはようございます!"},
		{Index: 4, Start: 6 * time.Second, End: 7 * time.Second, Text: "次のセリフです"},
	}
	got := dedupConsecutiveCues(cues)
	if len(got) != 2 {
		t.Fatalf("len(got) = %d (%+v), want = 2", len(got), got)
	}
	if got[0].Text != "おはようございます" || got[1].Text != "次のセリフです" {
		t.Errorf("got = [%q, %q], want [おはようございます, 次のセリフです]", got[0].Text, got[1].Text)
	}
}

func TestPromptNamesSkipsJAV(t *testing.T) {
	e := newEnv(t)
	javItem := core.Item{ID: core.NewID(), Kind: core.KindJAV, Name: "SSNI-674"}
	tg := &target{item: javItem, owner: javItem}
	if got := e.rt.promptNames(e.ctx, tg, "ja"); got != "" {
		t.Errorf("promptNames for JAV = %q, want empty", got)
	}
}

func TestCleanTimedCuesSkipVADWhenVocalSeparated(t *testing.T) {
	// Raw audio VAD sees zero speech (e.g. loud BGM masking dialogue).
	silentRawVAD := make(voice, 1000)
	input := []timedCue{
		{Cue: subtitle.Cue{Index: 1, Start: 20 * time.Second, End: 22 * time.Second, Text: "おはようございます"}},
		{Cue: subtitle.Cue{Index: 2, Start: 23 * time.Second, End: 24 * time.Second, Text: "あ、あ、あ"}},
		{Cue: subtitle.Cue{Index: 3, Start: 25 * time.Second, End: 26 * time.Second, Text: "★字幕提供★"}},
	}
	// Without skipVAD, all cues are dropped by raw-audio silence check.
	if got := cleanTimedCues(input, silentRawVAD, "ja", false); len(got) != 0 {
		t.Fatalf("skipVAD=false: len(got) = %d, want = 0", len(got))
	}
	// With skipVAD=true, BGM-masked dialogue survives while nonverbal & watermark are still filtered.
	got := cleanTimedCues(input, silentRawVAD, "ja", true)
	if len(got) != 1 || got[0].Cue.Text != "おはようございます" {
		t.Fatalf("skipVAD=true: got = %+v, want [おはようございます]", got)
	}
}

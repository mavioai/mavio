package subtitles

import (
	"slices"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/subtitle"
)

func TestCleanCues(t *testing.T) {
	const s = time.Second
	v := speechOf(30*s, 0, 10*s, 20*s, 30*s)
	// Quiet speech (VAD probability 0.25, below 0.50 but above cleanThreshold).
	for i := window(17 * s); i < window(19*s); i++ {
		v[i] = 0.25
	}
	cues := []subtitle.Cue{
		{Start: 0, End: 2 * s, Text: "うん分かった"},
		// Over silence.
		{Start: 12 * s, End: 16 * s, Text: "ありがとう"},
		// Quiet speech must be kept.
		{Start: 17 * s, End: 19 * s, Text: "ねえ聞いてる？"},
		// Whisper's invention.
		{Start: 4 * s, End: 6 * s, Text: "ご視聴ありがとうございました。"},
		{Start: 20 * s, End: 22 * s, Text: "Thanks for watching!"},
		// A loop, cut down.
		{Start: 22 * s, End: 25 * s, Text: "気持ちいい気持ちいい気持ちいい気持ちいい気持ちいい"},
		{Start: 25 * s, End: 26 * s, Text: "あっあっあっあっあっあっ"},
		// Numbers are left alone.
		{Start: 26 * s, End: 27 * s, Text: "1000000円"},
	}
	var got []string
	for _, c := range cleanCues(cues, v) {
		got = append(got, c.Text)
	}
	want := []string{"うん分かった", "ねえ聞いてる？", "気持ちいい気持ちいい気持ちいい", "あっあっあっ", "1000000円"}
	if !slices.Equal(got, want) {
		t.Errorf("cleanCues = %q, want = %q", got, want)
	}
}

func TestMergeFragments(t *testing.T) {
	const ms = time.Millisecond
	cues := []subtitle.Cue{
		// Leading particle merged into next cue (0 ms gap).
		{Start: 1000 * ms, End: 1200 * ms, Text: "で"},
		{Start: 1200 * ms, End: 2400 * ms, Text: "ちょっとリフレッシュ"},
		// Strict-suffix echo collapsed into previous cue.
		{Start: 5000 * ms, End: 6000 * ms, Text: "ぜひ見てください"},
		{Start: 6000 * ms, End: 7000 * ms, Text: "ください"},
		// Two speakers saying the same line must both be kept.
		{Start: 9000 * ms, End: 10000 * ms, Text: "頑張れ"},
		{Start: 10100 * ms, End: 11000 * ms, Text: "頑張れ"},
		// Trailing grammatical suffix merged into previous cue.
		{Start: 15000 * ms, End: 16000 * ms, Text: "はい、行け"},
		{Start: 16800 * ms, End: 17800 * ms, Text: "ます"},
	}
	got := mergeFragments(cues)
	var texts []string
	for _, c := range got {
		texts = append(texts, c.Text)
	}
	want := []string{"でちょっとリフレッシュ", "ぜひ見てください", "頑張れ", "頑張れ", "はい、行けます"}
	if !slices.Equal(texts, want) {
		t.Errorf("mergeFragments = %q, want = %q", texts, want)
	}
}

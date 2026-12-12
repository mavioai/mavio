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
	cues := []subtitle.Cue{
		{Start: 0, End: 2 * s, Text: "うん分かった"},
		// Over silence.
		{Start: 12 * s, End: 16 * s, Text: "ありがとう"},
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
	want := []string{"うん分かった", "気持ちいい気持ちいい気持ちいい", "あっあっあっ", "1000000円"}
	if !slices.Equal(got, want) {
		t.Errorf("cleanCues = %q, want = %q", got, want)
	}
}

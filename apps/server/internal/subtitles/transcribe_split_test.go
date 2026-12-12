package subtitles

import (
	"slices"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/subtitle"
)

// speechOf returns the speech of audio of a length holding speech in the
// spans given as pairs of start and end.
func speechOf(length time.Duration, spans ...time.Duration) voice {
	s := make(voice, window(length))
	for i := 0; i+1 < len(spans); i += 2 {
		for w := window(spans[i]); w < window(spans[i+1]) && w < len(s); w++ {
			s[w] = 0.9
		}
	}
	return s
}

func TestSegmentStarts(t *testing.T) {
	const m = time.Minute
	tests := []struct {
		name   string
		s      voice
		length time.Duration
		want   []time.Duration
	}{
		{"short", speechOf(5*m, 0, 5*m), 5 * m, []time.Duration{0}},
		{
			"at the longest pause", speechOf(25*m, 0, 9*m+40*time.Second, 9*m+41*time.Second, 9*m+45*time.Second, 9*m+48*time.Second, 25*m), 25 * m,
			// The pause of 3 s from 9:45 beats the one of 1 s at 9:40, the
			// last of its seconds; the next segment ends 10 minutes after
			// it, in speech, at the quietest second: all are alike, so the
			// last.
			[]time.Duration{0, 9*m + 47*time.Second, 19*m + 47*time.Second},
		},
		{"silence", speechOf(15 * m), 15 * m, []time.Duration{0, 10 * m}},
		{"speech throughout", speechOf(15*m, 0, 15*m), 15 * m, []time.Duration{0, 10 * m}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := segmentStarts(tt.s, tt.length, 10*m)
			if !slices.Equal(got, tt.want) {
				t.Errorf("segmentStarts = %v, want = %v", got, tt.want)
			}
			for i, start := range got {
				end := tt.length
				if i+1 < len(got) {
					end = got[i+1]
				}
				if end-start > 10*m {
					t.Errorf("segment %d is %v long, want at most 10m", i, end-start)
				}
			}
		})
	}
}

func TestSplitCue(t *testing.T) {
	s := time.Second
	ms := time.Millisecond
	tests := []struct {
		name string
		cue  subtitle.Cue
		sp   voice
		want []subtitle.Cue
	}{
		{
			"short",
			subtitle.Cue{Start: s, End: 3 * s, Text: "うん"},
			speechOf(10*s, s, 3*s),
			[]subtitle.Cue{{Index: 1, Start: s, End: 3 * s, Text: "うん"}},
		},
		{
			// Three sentences with pauses of 1 s and 500 ms: the longest
			// pause first, then the other.
			"japanese at pauses",
			subtitle.Cue{Start: 0, End: 18*s + 800*ms, Text: "うん分かったリンゴ入りのカレーねそうこれから仕事なのね私もこれから自治会の会議なの"},
			speechOf(20*s, 0, 6*s+800*ms, 7*s+800*ms, 12*s+400*ms, 12*s+900*ms, 18*s+800*ms),
			[]subtitle.Cue{
				{Index: 1, Start: 0, End: 6*s + 800*ms, Text: "うん分かったリンゴ入りのカレーね"},
				{Index: 2, Start: 7*s + 800*ms, End: 12*s + 400*ms, Text: "そうこれから仕事なのね"},
				{Index: 3, Start: 12*s + 900*ms, End: 18*s + 800*ms, Text: "私もこれから自治会の会議なの"},
			},
		},
		{
			"english at spaces",
			subtitle.Cue{Start: 0, End: 12 * s, Text: "I thought you were coming home tonight, but you never called me back."},
			speechOf(12*s, 0, 6*s+600*ms, 7*s+200*ms, 12*s),
			[]subtitle.Cue{
				{Index: 1, Start: 0, End: 6*s + 600*ms, Text: "I thought you were coming home tonight,"},
				{Index: 2, Start: 7*s + 200*ms, End: 12 * s, Text: "but you never called me back."},
			},
		},
		{
			"no pause",
			subtitle.Cue{Start: 0, End: 12 * s, Text: "ずっと喋り続けているけれど区切りのない長い文"},
			speechOf(12*s, 0, 12*s),
			[]subtitle.Cue{{Index: 1, Start: 0, End: 12 * s, Text: "ずっと喋り続けているけれど区切りのない長い文"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := splitCues([]subtitle.Cue{tt.cue}, tt.sp)
			for i := range got {
				// Speech is told by windows of 32 ms.
				got[i].Start, got[i].End = got[i].Start.Round(100*ms), got[i].End.Round(100*ms)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("splitCues = %+v,\nwant = %+v", got, tt.want)
			}
		})
	}
}

func TestDensest(t *testing.T) {
	const s = time.Second
	v := speechOf(300*s, 10*s, 20*s, 100*s, 130*s, 200*s, 225*s)
	got := densest(v, 300*s, 30*s, 3, 5*s)
	if want := []time.Duration{100 * s, 195 * s, 0}; !slices.Equal(got, want) {
		t.Errorf("densest = %v, want = %v", got, want)
	}
	if got := densest(speechOf(60*s), 60*s, 30*s, 3, s); len(got) != 0 {
		t.Errorf("densest of silence = %v, want none", got)
	}
}

func TestTidyCues(t *testing.T) {
	const s = time.Second
	ms := time.Millisecond
	v := speechOf(20*s, 2*s, 4*s, 10*s, 10*s+300*ms)
	cues := []subtitle.Cue{
		{Start: time.Second, End: 8 * s, Text: "Hello there"},
		{Start: 9 * s, End: 15 * s, Text: "Oh"},
		{Start: 16 * s, End: 18 * s, Text: "Nothing heard"},
		{Start: 18 * s, End: 19 * s, Text: "This line is far too wide to be shown on a single line of the screen"},
	}
	got := tidyCues(cues, v)
	want := []subtitle.Cue{
		// Fitted to the speech, with a lead in and out.
		{Start: 1800 * ms, End: 4400 * ms, Text: "Hello there"},
		// Shown long enough to be read.
		{Start: 9800 * ms, End: 10800 * ms, Text: "Oh"},
		// Without speech, left as it is but for the time the cue after it,
		// too short to be read, takes from it and the silence after.
		{Start: 16 * s, End: 17 * s, Text: "Nothing heard"},
		{Start: 17 * s, End: 19700 * ms, Text: "This line is far too wide to be\nshown on a single line of the screen"},
	}
	for i := range want {
		g := got[i]
		g.Start, g.End = g.Start.Round(100*ms), g.End.Round(100*ms)
		if g != want[i] {
			t.Errorf("cue %d = %+v, want = %+v", i, g, want[i])
		}
	}
}

func TestSpreadShort(t *testing.T) {
	ms := time.Millisecond
	cues := []subtitle.Cue{
		{Start: 1000 * ms, End: 4000 * ms, Text: "私は前年度の会長なので"},
		{Start: 4000 * ms, End: 4200 * ms, Text: "自治会の会長なので"},
		{Start: 4200 * ms, End: 4240 * ms, Text: "初めてで"},
		{Start: 20000 * ms, End: 22000 * ms, Text: "そうなの"},
	}
	spreadShort(cues)
	for i, c := range cues[:3] {
		if c.End-c.Start < minShow {
			t.Errorf("cue %d = %+v, want shown at least %s", i, c, minShow)
		}
		if i > 0 && c.Start != cues[i-1].End {
			t.Errorf("cue %d starts %s, want where the one before ends, %s", i, c.Start, cues[i-1].End)
		}
	}
	if cues[0].Start != time.Second || cues[2].End > 20*time.Second {
		t.Errorf("run = %+v, want it from where it started and before the next", cues[:3])
	}
	if cues[3].Start != 20*time.Second || cues[3].End != 22*time.Second {
		t.Errorf("cue long enough = %+v, want it untouched", cues[3])
	}
}

func TestTranscriptionPrompt(t *testing.T) {
	if writtenFor("一ノ瀬真美", "en") || !writtenFor("Neo", "en") || !writtenFor("一ノ瀬真美", "ja") {
		t.Error("writtenFor names names in scripts their languages are not written in")
	}
}

// TestTranscriptionPromptNames checks that a segment is prompted with the
// cast and their characters alone: kotoba-whisper, given the title, leaves
// most of the speech out.
func TestTranscriptionPromptNames(t *testing.T) {
	e := newEnv(t)
	neo := core.Person{ID: core.NewID(), Name: "Keanu Reeves"}
	if err := e.db.People().Upsert(e.ctx, neo); err != nil {
		t.Fatal(err)
	}
	if err := e.db.People().ReplaceCredits(e.ctx, e.movie.ID, []core.Credit{
		{ItemID: e.movie.ID, PersonID: neo.ID, Kind: core.CreditActor, Role: "Neo"},
	}); err != nil {
		t.Fatal(err)
	}
	tg, err := e.rt.load(e.ctx, e.movie.ID, &e.s)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := e.rt.promptNames(e.ctx, tg, "en"), "Keanu Reeves, Neo"; got != want {
		t.Errorf("promptNames = %q, want = %q", got, want)
	}
}

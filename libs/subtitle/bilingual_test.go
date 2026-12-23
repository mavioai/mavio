package subtitle

import (
	"slices"
	"testing"
	"time"
)

func TestBilingual(t *testing.T) {
	tests := []struct {
		title, file string
		want        []string
	}{
		{"简英双语", "", []string{"chi", "eng"}},
		{"", "/m/Movie.2020.1080p.简英.ass", []string{"chi", "eng"}},
		{"繁日雙語", "", []string{"chi", "jpn"}},
		{"中韩", "", []string{"chi", "kor"}},
		{"", "Movie.chs&eng.ass", []string{"chi", "eng"}},
		{"", "Movie.sc.en.srt", []string{"chi", "eng"}},
		{"", "Movie.cht_jpn.ass", []string{"chi", "jpn"}},
		{"", `C:\subs\Movie.eng+chs.srt`, []string{"chi", "eng"}},
		{"简体&英文", "", []string{"chi", "eng"}},
		{"Chinese / English", "", []string{"chi", "eng"}},
		{"双语", "", []string{"chi", "eng"}},
		{"English", "Movie.en.srt", nil},
		{"简体中文", "Movie.chs.srt", nil},
		{"", "Movie.en.forced.srt", nil},
		{"", "Scene.sc.2020.srt", nil},
		{"", "", nil},
	}
	for _, tt := range tests {
		if got := Bilingual(tt.title, tt.file); !slices.Equal(got, tt.want) {
			t.Errorf("Bilingual(%q, %q) got = %v, want = %v", tt.title, tt.file, got, tt.want)
		}
	}
}

func TestSplitBilingualConcatenated(t *testing.T) {
	enLines := []string{
		"Principle on indeterminacy",
		"with unpredictable properties",
		"Like the movement of particles",
		"There are things you have no choice but to rely on",
		"Gambling is like that in this world",
		"A world of terrible probability and luck",
		"The smell in this room is disgusting",
		"Hey, I thought of a young friend today",
		"No matter how bloody the gambling table is",
		"I will follow you even when I die",
		"Let us take a look at the same thing again",
		"You still do not understand the situation here",
	}
	koLines := []string{
		"불확정성의 원리",
		"예측할 수 없는 성질을 가진",
		"입자의 운동같이",
		"의존할 수밖에 없는 것들이 있다",
		"도박이 원래 그렇다",
		"처절한 확률의 세계",
		"냄새가 정말 역겹다",
		"어린 친구 생각이 났어",
		"아무리 피비린내 나는 도박판이라도",
		"죽어서도 끝까지 따라간다",
		"똑같은 걸 한번 보자고",
		"아직도 상황 파악이 안 되나 보네",
	}
	var cues []Cue
	for i, line := range enLines {
		start := time.Duration(i*5+10) * time.Second
		cues = append(cues, Cue{Index: len(cues) + 1, Start: start, End: start + 2*time.Second, Text: line})
	}
	for i, line := range koLines {
		start := time.Duration(i*5+10) * time.Second
		cues = append(cues, Cue{Index: len(cues) + 1, Start: start, End: start + 2*time.Second, Text: line})
	}
	tracks, ok := SplitBilingual(&Subtitle{Cues: cues})
	if !ok {
		t.Fatalf("SplitBilingual got ok = false, want true")
	}
	if len(tracks) != 2 {
		t.Fatalf("SplitBilingual tracks = %d, want 2", len(tracks))
	}
	if tracks[0].Language != "en" || len(tracks[0].Subtitle.Cues) != len(enLines) {
		t.Errorf("track 0 got = (%q, %d cues), want (en, %d)", tracks[0].Language, len(tracks[0].Subtitle.Cues), len(enLines))
	}
	if tracks[1].Language != "ko" || len(tracks[1].Subtitle.Cues) != len(koLines) {
		t.Errorf("track 1 got = (%q, %d cues), want (ko, %d)", tracks[1].Language, len(tracks[1].Subtitle.Cues), len(koLines))
	}
	if tracks[1].Subtitle.Cues[0].Index != 1 {
		t.Errorf("track 1 first cue index = %d, want 1", tracks[1].Subtitle.Cues[0].Index)
	}
}

func TestSplitBilingualStacked(t *testing.T) {
	pairs := [][2]string{
		{"不确定性原理", "Principle of indeterminacy"},
		{"具有无法预测的性质", "With unpredictable properties"},
		{"就像粒子的运动一样", "Like the movement of particles"},
		{"有些事情你只能选择相信", "There are things you can only rely on"},
		{"赌博本来就是这样的", "Gambling is just like that"},
		{"一个残酷的概率世界", "A world of terrible probability"},
		{"这味道真是令人恶心", "The smell is really disgusting"},
		{"我想起了一个年轻的朋友", "I thought of a young friend"},
		{"不管赌桌上有多血腥", "No matter how bloody the table is"},
		{"我就算死了也会跟着你", "I will follow you even when I die"},
		{"让我们再看一次同样的东西", "Let us look at the same thing again"},
		{"你到现在还没搞清楚状况", "You still do not understand the situation"},
	}
	var cues []Cue
	for i, p := range pairs {
		start := time.Duration(i*4+5) * time.Second
		cues = append(cues, Cue{Index: i + 1, Start: start, End: start + 2*time.Second, Text: p[0] + "\n" + p[1]})
	}
	tracks, ok := SplitBilingual(&Subtitle{Cues: cues})
	if !ok {
		t.Fatalf("SplitBilingual stacked got ok = false, want true")
	}
	if tracks[0].Language != "zh-Hans" || tracks[1].Language != "en" {
		t.Errorf("languages got = (%q, %q), want (zh-Hans, en)", tracks[0].Language, tracks[1].Language)
	}
	if tracks[0].Subtitle.Cues[0].Text != "不确定性原理" || tracks[1].Subtitle.Cues[0].Text != "Principle of indeterminacy" {
		t.Errorf("cue 0 got = (%q, %q)", tracks[0].Subtitle.Cues[0].Text, tracks[1].Subtitle.Cues[0].Text)
	}
}

func TestSplitBilingualSingleLanguageWrappedNotSplit(t *testing.T) {
	var cues []Cue
	for i := range 12 {
		start := time.Duration(i*4+5) * time.Second
		cues = append(cues, Cue{
			Index: i + 1, Start: start, End: start + 2*time.Second,
			Text: "This is the first line of an English sentence\nthat simply wraps onto a second line here.",
		})
	}
	if tracks, ok := SplitBilingual(&Subtitle{Cues: cues}); ok {
		t.Errorf("SplitBilingual single-language wrapped got ok = true (%d tracks), want false", len(tracks))
	}
}

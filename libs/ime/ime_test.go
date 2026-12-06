package ime

import (
	"slices"
	"testing"
)

var (
	bladeRunner = Phrase{Text: "银翼杀手", Syllables: []string{"yin", "yi", "sha", "shou"}}
	farewell    = Phrase{Text: "霸王别姬", Syllables: []string{"ba", "wang", "bie", "ji"}}
)

func TestConvert(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		phrases []Phrase
		// want is a candidate expected within the first within.
		want   Candidate
		within int
	}{
		{"initials with a phrase", "yyss", []Phrase{bladeRunner}, Candidate{"银翼杀手", 4}, 1},
		{"initials with phrases", "bwbj", []Phrase{bladeRunner, farewell}, Candidate{"霸王别姬", 4}, 1},
		{"initials of a dictionary word", "bwbj", nil, Candidate{"霸王别姬", 4}, 1},
		{"full pinyin", "faxian", nil, Candidate{"发现", 6}, 1},
		{"initials", "fx", nil, Candidate{"发现", 2}, 3},
		{"full pinyin of a film", "dianying", nil, Candidate{"电影", 8}, 1},
		{"one syllable before two", "xian", nil, Candidate{"先", 4}, 1},
		{"two syllables of one", "xian", nil, Candidate{"西安", 4}, 10},
		{"apostrophe", "xi'an", nil, Candidate{"西安", 5}, 1},
		{"character before an apostrophe", "xi'an", nil, Candidate{"西", 3}, 10},
		{"mixed", "yinyss", nil, Candidate{"饮用水", 5}, 1},
		{"mixed with a phrase", "yinyss", []Phrase{bladeRunner}, Candidate{"银翼杀手", 6}, 1},
		{"mixed phrase of initials", "yyshashou", []Phrase{bladeRunner}, Candidate{"银翼杀手", 9}, 1},
		{"prefix of the input", "yinyishashou", nil, Candidate{"音译", 5}, 1},
		{"character of the first syllable", "yinyishashou", nil, Candidate{"银", 3}, 10},
		{"phrase of the whole input", "yinyishashou", []Phrase{bladeRunner}, Candidate{"银翼杀手", 12}, 1},
		{"phrase of a prefix", "yinyishashouhao", []Phrase{bladeRunner}, Candidate{"银翼杀手", 12}, 1},
		{"incomplete syllable", "yiny", nil, Candidate{"音乐", 4}, 3},
		{"incomplete syllable of a phrase", "yinyishas", []Phrase{bladeRunner}, Candidate{"银翼杀手", 9}, 1},
		{"zh as z", "zg", nil, Candidate{"中国", 2}, 3},
		{"phrase reading of lüe", "lue", []Phrase{{Text: "略", Syllables: []string{"lve"}}}, Candidate{"略", 3}, 1},
		{"phrase reading with ü", "lvse", []Phrase{{Text: "绿色", Syllables: []string{"lü", "se"}}}, Candidate{"绿色", 4}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Convert(tc.input, 0, tc.phrases)
			i := slices.Index(got, tc.want)
			if i < 0 || i >= tc.within {
				t.Errorf("Convert(%q) got = %v, want = %v within the first %d", tc.input, got[:min(len(got), 12)], tc.want, tc.within)
			}
		})
	}
}

func TestConvertNothing(t *testing.T) {
	for _, input := range []string{"", "'", "Faxian", "fa xian", "fa1", "发现", "v", "iii"} {
		if got := Convert(input, 0, []Phrase{bladeRunner}); len(got) != 0 {
			t.Errorf("Convert(%q) got = %v, want = none", input, got)
		}
	}
}

func TestConvertLimitAndRepeats(t *testing.T) {
	for _, tc := range []struct {
		limit, want int
	}{
		{0, DefaultLimit},
		{5, 5},
		{1000, MaxLimit},
	} {
		got := Convert("y", tc.limit, nil)
		if len(got) != tc.want {
			t.Errorf("Convert(y, %d) got = %d candidates, want = %d", tc.limit, len(got), tc.want)
		}
		seen := map[string]bool{}
		for _, c := range got {
			if seen[c.Text] {
				t.Errorf("Convert(y, %d) repeats %q", tc.limit, c.Text)
			}
			seen[c.Text] = true
		}
	}
	got := Convert("xian", MaxLimit, []Phrase{{Text: "先", Syllables: []string{"xian"}}})
	if n := len(slices.DeleteFunc(slices.Clone(got), func(c Candidate) bool { return c.Text != "先" })); n != 1 || got[0].Text != "先" {
		t.Errorf("Convert(xian) with the phrase 先 got = %v, want = 先 first and once", got[:min(len(got), 5)])
	}
}

func TestSegment(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"yinyishashou", []string{"yin", "yi", "sha", "shou"}},
		{"yinyss", []string{"yin", "y", "s", "s"}},
		{"yyss", []string{"y", "y", "s", "s"}},
		{"zhs", []string{"zh", "s"}},
		{"xian", []string{"xian"}},
		{"xi'an", []string{"xi", "an"}},
		{"fangan", []string{"fang", "an"}},
		{"yiny", []string{"yin", "y"}},
		{"zhon", []string{"zhon"}},
		{"", nil},
		{"v", nil},
		{"Xian", nil},
	} {
		if got := Segment(tc.input); !slices.Equal(got, tc.want) {
			t.Errorf("Segment(%q) got = %q, want = %q", tc.input, got, tc.want)
		}
	}
}

func TestDictionary(t *testing.T) {
	d := load()
	if len(d.entries) < 50000 || d.maxSyllables < 4 || d.maxLen != 6 || len(d.names) < 400 {
		t.Errorf("dictionary got = %d words, %d syllables at most, %d distinct syllables of %d letters at most",
			len(d.entries), d.maxSyllables, len(d.names), d.maxLen)
	}
	for _, s := range []string{"n", "ng", "m", "hm", "hng"} {
		if d.syllables[s] {
			t.Errorf("dictionary has the syllable %q", s)
		}
	}
}

func BenchmarkConvert(b *testing.B) {
	load()
	phrases := []Phrase{bladeRunner, farewell}
	for b.Loop() {
		for _, in := range []string{"y", "yyss", "faxian", "yinyishashou", "zhongguorenmin"} {
			Convert(in, 0, phrases)
		}
	}
}

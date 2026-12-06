package app

import (
	"slices"
	"testing"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

func candidate(text string, consumed int32) *libraryv1.PinyinCandidate {
	return libraryv1.PinyinCandidate_builder{Text: &text, Consumed: &consumed}.Build()
}

// TestPinyinKeys checks the keys of the TV mode search's keyboard with
// pinyin pending (docs/tv.md §6.4).
func TestPinyinKeys(t *testing.T) {
	yin, yinyi := candidate("银", 1), candidate("银翼", 2)
	tests := []struct {
		name              string
		query, pinyin     string
		keys              func(s *searchState)
		wantQuery, wantPy string
	}{
		{"letters type into the query", "a", "", func(s *searchState) { s.typeKey("b", false) }, "ab", ""},
		{"Chinese letters are pinyin", "a", "", func(s *searchState) { s.typeKey("y", true); s.typeKey("y", true) }, "a", "yy"},
		{"a digit commits the pinyin", "a", "yy", func(s *searchState) { s.typeKey("2", true) }, "ayy2", ""},
		{"delete removes a pinyin letter", "a", "yy", func(s *searchState) { s.eraseKey() }, "a", "y"},
		{"delete without pinyin deletes from the query", "a北", "", func(s *searchState) { s.eraseKey() }, "a", ""},
		{"space picks the first candidate", "a", "yyss", func(s *searchState) { s.spaceKey([]*libraryv1.PinyinCandidate{yinyi, yin}) }, "a银翼", "ss"},
		{"space without candidates commits", "a", "yy", func(s *searchState) { s.spaceKey(nil) }, "ayy", ""},
		{"space without pinyin types a space", "a", "", func(s *searchState) { s.spaceKey([]*libraryv1.PinyinCandidate{yin}) }, "a ", ""},
		{"clear clears both", "a", "yy", func(s *searchState) { s.clearKey() }, "", ""},
		{"commit puts the pinyin as typed", "a", "xi'an", func(s *searchState) { s.commitPinyin() }, "axi'an", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &searchState{query: tt.query, pinyin: tt.pinyin}
			tt.keys(s)
			if s.query != tt.wantQuery || s.pinyin != tt.wantPy {
				t.Errorf("query, pinyin = %q, %q, want = %q, %q", s.query, s.pinyin, tt.wantQuery, tt.wantPy)
			}
		})
	}
}

// TestPinyinChoose checks that a candidate takes the place of the pinyin
// it consumes, and of an apostrophe following it.
func TestPinyinChoose(t *testing.T) {
	tests := []struct {
		pinyin     string
		c          *libraryv1.PinyinCandidate
		wantQuery  string
		wantPinyin string
		wantLeft   bool
	}{
		{"yyss", candidate("银翼杀手", 4), "q银翼杀手", "", false},
		{"yyss", candidate("银", 1), "q银", "yss", true},
		{"xi'an", candidate("西", 2), "q西", "an", true},
		{"xian", candidate("西安", 0), "q西安", "ian", true},
		{"ab", candidate("阿伯", 9), "q阿伯", "", false},
	}
	for _, tt := range tests {
		s := &searchState{query: "q", pinyin: tt.pinyin}
		left := s.choose(tt.c)
		if s.query != tt.wantQuery || s.pinyin != tt.wantPinyin || left != tt.wantLeft {
			t.Errorf("choose %q in %q: query, pinyin, left = %q, %q, %v, want = %q, %q, %v",
				tt.c.GetText(), tt.pinyin, s.query, s.pinyin, left, tt.wantQuery, tt.wantPinyin, tt.wantLeft)
		}
	}
}

// TestPinyinCandidatesFor checks which candidates of an answer show for
// the pinyin typed, as the web UI's.
func TestPinyinCandidatesFor(t *testing.T) {
	answer := pinyinAnswer{"yyss", []*libraryv1.PinyinCandidate{candidate("银翼杀手", 4), candidate("银翼", 2), candidate("银", 1)}}
	tests := []struct {
		input string
		want  []string
	}{
		{"yyss", []string{"银翼杀手", "银翼", "银"}},
		{"yyssh", []string{"银翼杀手", "银翼", "银"}},
		{"yys", []string{"银翼", "银"}},
		{"y", []string{"银"}},
		{"ab", nil},
		{"", nil},
	}
	for _, tt := range tests {
		var got []string
		for _, c := range pinyinCandidatesFor(tt.input, answer) {
			got = append(got, c.GetText())
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("pinyinCandidatesFor(%q) = %q, want = %q", tt.input, got, tt.want)
		}
	}
	if got := pinyinCandidatesFor("y", pinyinAnswer{}); got != nil {
		t.Errorf("no answer: got = %v, want = none", got)
	}
}

// TestTVKeyboardMode checks that switching the mode puts the pending
// pinyin into the query as typed and keeps the mode.
func TestTVKeyboardMode(t *testing.T) {
	a := &App{}
	a.setTVKeyboard(true)
	if a.prefs.TVKeyboard != tvKeyboardChinese {
		t.Fatalf("mode = %q, want = %q", a.prefs.TVKeyboard, tvKeyboardChinese)
	}
	a.searchState.query, a.searchState.pinyin = "a", "yy"
	a.setTVKeyboard(false)
	if s := a.searchState; s.query != "ayy" || s.pinyin != "" || a.prefs.TVKeyboard != "" {
		t.Errorf("letters: query, pinyin, mode = %q, %q, %q, want = ayy, none, letters", s.query, s.pinyin, a.prefs.TVKeyboard)
	}
}

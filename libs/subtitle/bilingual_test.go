package subtitle

import (
	"slices"
	"testing"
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

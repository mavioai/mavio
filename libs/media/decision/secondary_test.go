package decision

import (
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func sub(index int, lang, codec string, mods ...func(*core.MediaStream)) core.MediaStream {
	st := core.MediaStream{Index: index, Kind: core.StreamSubtitle, Language: lang, Codec: codec}
	for _, m := range mods {
		m(&st)
	}
	return st
}

func forced(st *core.MediaStream) { st.Forced = true }

func titled(t string) func(*core.MediaStream) { return func(st *core.MediaStream) { st.Title = t } }

func pointers(streams []core.MediaStream) []*core.MediaStream {
	out := make([]*core.MediaStream, len(streams))
	for i := range streams {
		out[i] = &streams[i]
	}
	return out
}

func idx(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func TestFallbackSubtitleIndex(t *testing.T) {
	streams := []core.MediaStream{
		{Index: 0, Kind: core.StreamVideo},
		sub(1, "fre", "subrip", forced),
		sub(2, "ger", "hdmv_pgs_subtitle"),
		sub(3, "spa", "subrip"),
	}
	tests := []struct {
		name  string
		mode  SubtitleMode
		audio string
		want  int
	}{
		{"always", SubtitlesAlways, "eng", 3},
		{"smart, foreign audio", SubtitlesSmart, "jpn", 3},
		{"smart, preferred audio", SubtitlesSmart, "chi", -1},
		{"default", SubtitlesDefault, "jpn", -1},
		{"none", SubtitlesNone, "jpn", -1},
	}
	for _, tt := range tests {
		if got := idx(FallbackSubtitleIndex(streams, []string{"chi"}, tt.mode, tt.audio)); got != tt.want {
			t.Errorf("%s: got = %d, want = %d", tt.name, got, tt.want)
		}
	}
}

func TestSecondarySubtitleIndex(t *testing.T) {
	streams := []core.MediaStream{
		sub(2, "chi", "subrip"),
		sub(3, "eng", "subrip", forced),
		sub(4, "eng", "hdmv_pgs_subtitle"),
		sub(5, "eng", "ass"),
		sub(6, "jpn", "subrip"),
		sub(7, "chi", "ass", titled("简英双语")),
		sub(8, "zho", "subrip"),
	}
	tests := []struct {
		name      string
		primary   int
		languages []string
		want      int
	}{
		{"english under chinese", 2, []string{"eng"}, 5},
		{"by preference", 2, []string{"jpn", "eng"}, 6},
		{"not the primary's language", 2, []string{"chi"}, -1},
		{"bilingual primary", 7, []string{"eng"}, -1},
		{"no languages", 2, nil, -1},
		{"no primary", -1, []string{"eng"}, -1},
		{"chinese under english", 5, []string{"chi"}, 2},
	}
	for _, tt := range tests {
		var primary *core.MediaStream
		for i := range streams {
			if streams[i].Index == tt.primary {
				primary = &streams[i]
			}
		}
		if got := idx(SecondarySubtitleIndex(pointers(streams), primary, tt.languages)); got != tt.want {
			t.Errorf("%s: got = %d, want = %d", tt.name, got, tt.want)
		}
	}
}

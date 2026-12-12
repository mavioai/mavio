package subtitles

import (
	"testing"

	"github.com/mavioai/mavio/libs/subtitle"
)

func TestSplitBilingualCues(t *testing.T) {
	tests := []struct {
		name, format, in, translation, original string
		bilingual                               bool
	}{
		{
			name: "subrip", format: subtitle.SRT,
			in:          "1\n00:00:01,000 --> 00:00:02,000\nSalut Néo\n<font color=\"#C0C0C0\">Hi Neo\nyou</font>\n\n2\n00:00:03,000 --> 00:00:04,000\nOK\n\n",
			translation: "1\n00:00:01,000 --> 00:00:02,000\nSalut Néo\n\n2\n00:00:03,000 --> 00:00:04,000\nOK\n\n",
			original:    "1\n00:00:01,000 --> 00:00:02,000\nHi Neo\nyou\n\n2\n00:00:03,000 --> 00:00:04,000\nOK\n\n",
			bilingual:   true,
		},
		{
			name: "plain", format: subtitle.SRT,
			in:        "1\n00:00:01,000 --> 00:00:02,000\nSalut\n\n",
			bilingual: false,
		},
	}
	for _, tt := range tests {
		sub, err := subtitle.Parse([]byte(tt.in), tt.format)
		if err != nil {
			t.Fatal(err)
		}
		tr, orig, ok := splitBilingualCues(sub)
		if ok != tt.bilingual {
			t.Errorf("%s: bilingual got = %v, want = %v", tt.name, ok, tt.bilingual)
			continue
		}
		if !ok {
			continue
		}
		for _, c := range []struct {
			s    *subtitle.Subtitle
			want string
		}{{tr, tt.translation}, {orig, tt.original}} {
			got, err := subtitle.Write(c.s, tt.format)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Errorf("%s: got = %q, want = %q", tt.name, got, c.want)
			}
		}
	}
}

func TestSplitBilingualASS(t *testing.T) {
	in := "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize\nStyle: Default,Arial,20\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Salut\\N{\\c&HC0C0C0&}Hi\\Nyou\n"
	sub, err := subtitle.Parse([]byte(in), subtitle.ASS)
	if err != nil {
		t.Fatal(err)
	}
	tr, orig, ok := splitBilingualCues(sub)
	if !ok {
		t.Fatal("ASS not bilingual")
	}
	if got := tr.Cues[0].Text; got != "Salut" {
		t.Errorf("translation got = %q, want = %q", got, "Salut")
	}
	if got := orig.Cues[0].Text; got != "Hi\nyou" {
		t.Errorf("original got = %q, want = %q", got, "Hi\nyou")
	}
}

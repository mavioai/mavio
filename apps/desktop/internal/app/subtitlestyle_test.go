package app

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
)

func TestSubtitleLookRoundTrip(t *testing.T) {
	l := baseSubtitleLook().withPreset(2)
	l.margin, l.originalSize, l.ass = 0.1, 0.6, userv1.AssOverride_ASS_OVERRIDE_SCALE
	if got := lookOf(l.appearance(), userv1.DeviceKind_DEVICE_KIND_COMPUTER); got != l {
		t.Errorf("lookOf(appearance()) = %+v, want = %+v", got, l)
	}
	if got := lookOf(nil, userv1.DeviceKind_DEVICE_KIND_TV); got != defaultSubtitleLook(userv1.DeviceKind_DEVICE_KIND_TV) {
		t.Errorf("lookOf(nil) = %+v, want = the default", got)
	}
}

func TestSubtitlePresets(t *testing.T) {
	mine := baseSubtitleLook()
	mine.margin, mine.ass = 0.1, userv1.AssOverride_ASS_OVERRIDE_FORCE
	if got := mine.preset(); got != -1 {
		t.Errorf("preset() following the system = %d, want = -1", got)
	}
	for i := range subtitlePresets {
		p := mine.withPreset(i)
		if got := p.preset(); got != i {
			t.Errorf("withPreset(%d).preset() = %d, want = %d", i, got, i)
		}
		if p.margin != 0.1 || p.ass != userv1.AssOverride_ASS_OVERRIDE_FORCE {
			t.Errorf("withPreset(%d) margin, ass = %v, %v, want = 0.1, force", i, p.margin, p.ass)
		}
	}
	if got := mine.withPreset(1).stepped(0.1).preset(); got != -1 {
		t.Errorf("a larger preset's preset() = %d, want = -1", got)
	}
}

func TestSubtitleStepped(t *testing.T) {
	tests := []struct{ size, by, want float32 }{
		{1, 0.1, 1.1}, {1.97, 0.1, 2}, {0.55, -0.1, 0.5}, {1.33, -0.1, 1.25},
	}
	for _, tt := range tests {
		l := baseSubtitleLook()
		l.size = tt.size
		if got := l.stepped(tt.by).size; got != tt.want {
			t.Errorf("stepped(%v) of %v = %v, want = %v", tt.by, tt.size, got, tt.want)
		}
	}
}

func TestSubtitleMpvOptions(t *testing.T) {
	get := func(o [][2]string, name string) string {
		for _, kv := range o {
			if kv[0] == name {
				return kv[1]
			}
		}
		return ""
	}
	boxed := baseSubtitleLook().withPreset(3)
	boxed.font = userv1.SubtitleFont_SUBTITLE_FONT_MONOSPACE
	o := boxed.mpvOptions("linux")
	for name, want := range map[string]string{
		"sub-font-size": "40.0", "sub-margin-y": "43.2", "sub-border-style": "background-box",
		"sub-back-color": "#B3000000", "sub-color": "#FFFFFFFF", "sub-outline-size": "0.0",
		"sub-shadow-offset": "0.0", "sub-ass-override": "yes", "sub-scale": "1.00", "sub-font": "monospace",
	} {
		if got := get(o, name); got != want {
			t.Errorf("boxed %s = %q, want = %q", name, got, want)
		}
	}
	scaled := baseSubtitleLook()
	scaled.size, scaled.ass = 1.5, userv1.AssOverride_ASS_OVERRIDE_SCALE
	o = scaled.mpvOptions("linux")
	if got, want := [3]string{get(o, "sub-font-size"), get(o, "sub-scale"), get(o, "sub-ass-override")}, [3]string{"40.0", "1.50", "scale"}; got != want {
		t.Errorf("scaled size, scale, override = %v, want = %v", got, want)
	}
	if got := get(o, "sub-font"); got != "" {
		t.Errorf("the system's font = %q, want none", got)
	}
}

func TestSecondarySubtitle(t *testing.T) {
	vtt := "WEBVTT\r\n\r\nNOTE a note\r\n\r\n1\r\n00:00:01.000 --> 00:00:03.500 align:center\r\n<i>Hello</i> &amp; bye\r\nthere\r\n\r\n00:02.000 --> 00:04.000\r\n{x}\r\n\r\n00:00:05.000 --> 00:00:05.000\r\nEmpty span\r\n"
	cues := parseWebVTT(vtt)
	want := []textCue{
		{time.Second, 3500 * time.Millisecond, "Hello & bye\nthere"},
		{2 * time.Second, 4 * time.Second, "{x}"},
	}
	if !slices.Equal(cues, want) {
		t.Fatalf("parseWebVTT() = %+v, want = %+v", cues, want)
	}
	l := baseSubtitleLook()
	l.followSystem, l.margin, l.originalSize, l.originalColor = false, 0.05, 0.75, 0x112233CC
	l.edge = userv1.SubtitleEdge_SUBTITLE_EDGE_OUTLINE
	ass := l.secondaryASS(cues, nil)
	for _, line := range []string{
		"Style: Default,sans-serif,30.0,&H33332211,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,2.5,0.0,2,40,40,36,1\n",
		"Dialogue: 0,0:00:01.00,0:00:03.50,Default,,0,0,0,,Hello & bye\\Nthere\n",
		"Dialogue: 0,0:00:02.00,0:00:04.00,Default,,0,0,0,,(x)\n",
	} {
		if !strings.Contains(ass, line) {
			t.Errorf("secondaryASS() = %s, want a line %q", ass, line)
		}
	}
	if got, want := l.secondaryMargin(cues), 111.0; math.Abs(got-want) > 0.01 {
		t.Errorf("secondaryMargin() = %v, want = %v", got, want)
	}
	pb := capiv1.Playback_builder{
		SubtitleStreamIndex: new(int32(2)),
		Subtitles: []*capiv1.SubtitleTrack{
			capiv1.SubtitleTrack_builder{StreamIndex: 2, TextUrl: "http://s/2.vtt", Languages: []string{"chi", "eng"}}.Build(),
			capiv1.SubtitleTrack_builder{StreamIndex: 3, TextUrl: "http://s/3.vtt"}.Build(),
			capiv1.SubtitleTrack_builder{StreamIndex: 4}.Build(),
		},
	}.Build()
	var got []int32
	for _, s := range secondaryTracks(pb) {
		got = append(got, s.GetStreamIndex())
	}
	if !slices.Equal(got, []int32{3}) {
		t.Errorf("secondaryTracks() = %v, want = [3]", got)
	}
	if !primaryBilingual(pb) {
		t.Errorf("primaryBilingual() = false, want = true")
	}
	if got := shownSecondary(pb); got != -1 {
		t.Errorf("shownSecondary() = %d, want = -1", got)
	}
}

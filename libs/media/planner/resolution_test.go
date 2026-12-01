package planner

import (
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func TestNormalizeResolution(t *testing.T) {
	source := func(bitrate, fps int64) *core.MediaStream {
		return &core.MediaStream{Kind: core.StreamVideo, Codec: "hevc", Width: 1920, Height: 960, Bitrate: bitrate, FrameRate: core.Rational{Num: fps, Den: 1}}
	}
	tests := []struct {
		name     string
		video    *core.MediaStream
		codec    string
		bitrate  int
		maxWidth int
		want     int
	}{
		{"480p at 24 fps", source(8_000_000, 24), "h264", 1_116_000, 0, 1280},
		{"480p at 30 fps", source(8_000_000, 30), "h264", 1_116_000, 0, 960},
		{"lowest", source(8_000_000, 30), "h264", 80_000, 0, 416},
		{"1080p", source(20_000_000, 24), "h264", 9_616_000, 0, 1920},
		{"in HEVC", source(20_000_000, 30), "hevc", 3_000_000, 0, 1280},
		{"at 60 fps", source(20_000_000, 60), "h264", 4_000_000, 0, 960},
		{"device's width is narrower", source(8_000_000, 30), "h264", 1_116_000, 720, 720},
		{"at the source's bitrate", source(1_000_000, 30), "h264", 1_116_000, 0, 0},
		{"copied", source(8_000_000, 30), Copy, 1_116_000, 0, 0},
		{"no bitrate", source(8_000_000, 30), "h264", 0, 0, 0},
		{"beyond the table", source(200_000_000, 30), "h264", 100_000_000, 0, 0},
	}
	for _, tt := range tests {
		j := &Job{Video: tt.video, VideoCodec: tt.codec, VideoBitrate: tt.bitrate, MaxWidth: tt.maxWidth}
		normalizeResolution(j)
		if j.MaxWidth != tt.want {
			t.Errorf("%s: MaxWidth got = %d, want = %d", tt.name, j.MaxWidth, tt.want)
		}
	}
}

package planner

import (
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/media/decision"
)

func TestH264LevelArgs(t *testing.T) {
	tests := []struct {
		encoder, level string
		want           []string // the -level argument; nil for none
	}{
		{"libx264", "41", []string{"-level", "4.1"}},
		{"libx264", "12", []string{"-level", "1.2"}},
		{"libx264", "62", []string{"-level", "5.1"}},
		{"libx264", "", nil},
		{"h264_videotoolbox", "41", []string{"-level", "4.1"}},
		{"h264_videotoolbox", "30", []string{"-level", "3.0"}},
		{"h264_videotoolbox", "12", nil},
		{"h264_videotoolbox", "60", []string{"-level", "5.1"}},
	}
	p := &Planner{Options: DefaultOptions()}
	for _, tt := range tests {
		d := &decision.Decision{}
		if tt.level != "" {
			d.SetOption("h264", "level", tt.level)
		}
		args := p.profileArgs(&Job{Request: d}, tt.encoder)
		var got []string
		if i := slices.Index(args, "-level"); i >= 0 {
			got = args[i : i+2]
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s level %q: got = %v, want = %v", tt.encoder, tt.level, got, tt.want)
		}
	}
}

func TestVideoToolboxH264LevelBitrateCap(t *testing.T) {
	tests := []struct {
		name    string
		profile string
		level   string
		bitrate int
		wantBV  string
	}{
		{"high L4.1 clamps 100Mbps to 62.5Mbps", "high", "41", 99_360_000, "62500000"},
		{"main L4.1 clamps 100Mbps to 50Mbps", "main", "41", 99_360_000, "50000000"},
		{"high L4.0 clamps 33Mbps to 25Mbps", "high", "40", 33_382_153, "25000000"},
		{"high L4.1 keeps bitrate below cap", "high", "41", 33_382_153, "33382153"},
		{"no level leaves bitrate uncapped", "high", "", 99_360_000, "99360000"},
	}
	p := &Planner{Options: DefaultOptions()}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &decision.Decision{}
			if tt.profile != "" {
				d.SetOption("h264", "profile", tt.profile)
			}
			if tt.level != "" {
				d.SetOption("h264", "level", tt.level)
			}
			args := p.videoQualityArgs(&Job{Request: d, VideoBitrate: tt.bitrate}, "h264_videotoolbox")
			i := slices.Index(args, "-b:v")
			if i < 0 || i+1 >= len(args) {
				t.Fatalf("missing -b:v in %v", args)
			}
			if got := args[i+1]; got != tt.wantBV {
				t.Errorf("-b:v: got = %s, want = %s", got, tt.wantBV)
			}
		})
	}
}

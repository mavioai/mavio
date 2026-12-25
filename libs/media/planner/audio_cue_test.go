package planner

import (
	"slices"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/media/decision"
)

func TestProgressiveAudioCueSliceArgs(t *testing.T) {
	p := &Planner{Options: DefaultOptions()}
	j := &Job{
		Delivery:   Progressive,
		Source:     &decision.Source{MediaSource: &core.MediaSource{Path: "/music/album.flac", Container: "flac"}},
		AudioCodec: "opus",
		Container:  "ogg",
		Start:      3*time.Minute + 12*time.Second + 500*time.Millisecond,
		Duration:   4*time.Minute + 5*time.Second,
	}
	args := p.ProgressiveAudioArgs(j, "/tmp/out.ogg")
	if !slices.Contains(args, "-ss") || !slices.Contains(args, "00:03:12.500") {
		t.Errorf("args missing -ss 00:03:12.500: %v", args)
	}
	if !slices.Contains(args, "-t") || !slices.Contains(args, "00:04:05.000") {
		t.Errorf("args missing -t 00:04:05.000: %v", args)
	}
}

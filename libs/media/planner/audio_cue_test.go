package planner

import (
	"bytes"
	"os/exec"
	"path/filepath"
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
	args := p.ProgressiveAudioArgs(j, "pipe:1")
	if !slices.Contains(args, "-ss") || !slices.Contains(args, "00:03:12.500") {
		t.Errorf("args missing -ss 00:03:12.500: %v", args)
	}
	if !slices.Contains(args, "-t") || !slices.Contains(args, "00:04:05.000") {
		t.Errorf("args missing -t 00:04:05.000: %v", args)
	}
	if !slices.Contains(args, "-f") || !slices.Contains(args, "ogg") {
		t.Errorf("args missing explicit -f ogg for pipe:1: %v", args)
	}
	if slices.Contains(args, "-write_id3v1") {
		t.Errorf("ogg output should not include -write_id3v1: %v", args)
	}
}

func TestProgressiveAudioPipeWithRealFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found on PATH")
	}
	// Synthesize a 2-second stereo FLAC source file.
	srcPath := filepath.Join(t.TempDir(), "src.flac")
	gen := exec.CommandContext(t.Context(), ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=2",
		"-ac", "2", "-y", srcPath,
	)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate test flac: %v (%s)", err, out)
	}

	p := &Planner{Options: DefaultOptions()}
	cases := []struct {
		container string
		codec     string
		bitrate   int
	}{
		{"mp3", "mp3", 192_000},
		{"flac", "flac", 0},
		{"ogg", "opus", 128_000},
		{"m4a", "aac", 192_000},
		{"aac", "aac", 128_000},
		{"wav", "pcm_s16le", 0},
	}
	for _, tc := range cases {
		t.Run(tc.container+"_"+tc.codec, func(t *testing.T) {
			j := &Job{
				Delivery:     Progressive,
				Source:       &decision.Source{MediaSource: &core.MediaSource{Path: srcPath, Container: "flac"}},
				AudioCodec:   tc.codec,
				Container:    tc.container,
				AudioBitrate: tc.bitrate,
				Start:        500 * time.Millisecond,
				Duration:     1 * time.Second,
			}
			args := p.ProgressiveArgs(j, "pipe:1")
			var stdout, stderr bytes.Buffer
			cmd := exec.CommandContext(t.Context(), ffmpeg, args...)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("ffmpeg ProgressiveArgs(%s) failed: %v\nargs: %v\nstderr: %s", tc.container, err, args, stderr.String())
			}
			if stdout.Len() < 256 {
				t.Fatalf("ffmpeg pipe output too small for %s: %d bytes", tc.container, stdout.Len())
			}
		})
	}
}

package subtitles

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadPieceShort(t *testing.T) {
	const least = 1000
	tests := []struct {
		name string
		// sizes are those of the reads in turn, the last repeated.
		sizes  []int64
		cached int64
		want   int64
		reads  int
		fails  bool
	}{
		{name: "whole", sizes: []int64{least}, want: least, reads: 1},
		{name: "short, then whole", sizes: []int64{10, least}, want: least, reads: 2},
		{name: "short alike twice", sizes: []int64{10, 20, 20}, want: 20, reads: 3},
		{name: "short unlike", sizes: []int64{10, 20, 30}, reads: segmentTries, fails: true},
		{name: "cached whole", cached: least, want: least},
		{name: "cached short", cached: 10, sizes: []int64{least}, want: least, reads: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reads := 0
			r := &Runtime{retryDelay: time.Millisecond}
			r.extract = func(_ context.Context, _ string, _, _ int, out string) error {
				size := tt.sizes[min(reads, len(tt.sizes)-1)]
				reads++
				return os.WriteFile(out, make([]byte, size), 0o644)
			}
			seg := filepath.Join(t.TempDir(), "audio.0000.pcm")
			if tt.cached > 0 {
				if err := os.WriteFile(seg, make([]byte, tt.cached), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := r.readPiece(context.Background(), "in", 0, 0, seg, least)
			if (err != nil) != tt.fails {
				t.Fatalf("err = %v, want failing %v", err, tt.fails)
			}
			if got != tt.want || reads != tt.reads {
				t.Errorf("size, reads got = %d, %d, want = %d, %d", got, reads, tt.want, tt.reads)
			}
		})
	}
}

func TestLeastBytes(t *testing.T) {
	m := time.Minute
	tests := []struct {
		length time.Duration
		i      int
		want   int64
	}{
		{0, 0, 0},
		{145*m + 57*time.Second, 9, segmentBytes},
		{145*m + 57*time.Second, 14, int64(5*60+27) * 32000},
		{140*m + 20*time.Second, 14, 0},
	}
	for _, tt := range tests {
		if got := leastBytes(tt.length, tt.i); got != tt.want {
			t.Errorf("leastBytes(%s, %d) got = %d, want = %d", tt.length, tt.i, got, tt.want)
		}
	}
}

func TestInputFailed(t *testing.T) {
	tests := []struct {
		name string
		log  string
		want bool
	}{
		{"clean", "", false},
		{"decoding", "[aac @ 0x1] Error decoding AAC frame header\n", false},
		{"cut short", "[http @ 0x1] Stream ends prematurely at 123, should be 456\n", true},
		{"server", "[http @ 0x1] HTTP error 502 Bad Gateway\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := inputFailed([]byte(tt.log))
			if got := errors.Is(err, errInputFailed); got != tt.want {
				t.Errorf("inputFailed(%q) = %v, want failed = %v", tt.log, err, tt.want)
			}
		})
	}
}

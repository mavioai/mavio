package audioanalysis

import (
	"context"
	"math"
	"testing"
	"time"
)

func TestAnalyzePCMSyntheticTrack(t *testing.T) {
	const sr = 22050
	const durSec = 4
	total := sr * durSec
	pcm := make([]float32, total*2) // stereo
	freqs := []float64{261.63, 329.63, 392.00}
	beat := sr / 2 // 120 BPM

	for i := sr / 2; i < total-sr/2; i++ {
		sec := float64(i) / sr
		var v float64
		for _, f := range freqs {
			v += 0.12 * math.Sin(2*math.Pi*f*sec)
		}
		if pos := (i - sr/2) % beat; pos < 300 {
			env := 1.0 - float64(pos)/300.0
			v += 0.45 * env * math.Sin(2*math.Pi*1200*sec)
		}
		pcm[i*2] = float32(v)
		pcm[i*2+1] = float32(v)
	}

	res, err := AnalyzePCM(context.Background(), pcm, 2, sr)
	if err != nil {
		t.Fatalf("AnalyzePCM() error = %v", err)
	}
	if res.Duration < 3950*time.Millisecond || res.Duration > 4050*time.Millisecond {
		t.Errorf("Duration = %v, want ~4s", res.Duration)
	}
	if res.LoudnessLUFS <= -25 || res.LoudnessLUFS >= -5 {
		t.Errorf("LoudnessLUFS = %.2f, want in (-25, -5)", res.LoudnessLUFS)
	}
	if res.FadeIn < 400*time.Millisecond || res.FadeIn > 700*time.Millisecond {
		t.Errorf("FadeIn = %v, want ~500ms", res.FadeIn)
	}
	if res.FadeOut < 3300*time.Millisecond || res.FadeOut > 3700*time.Millisecond {
		t.Errorf("FadeOut = %v, want ~3500ms", res.FadeOut)
	}
	if math.Abs(res.BPM-120) > 4 {
		t.Errorf("BPM = %.2f, want ~120", res.BPM)
	}
	if res.Key != "C major" {
		t.Errorf("Key = %q, want C major", res.Key)
	}
	if len(res.WaveformPeaks) != 128 || res.WaveformPeaks[0] > 10 || res.WaveformPeaks[64] < 100 {
		t.Errorf("WaveformPeaks unexpected: [0]=%d [64]=%d", res.WaveformPeaks[0], res.WaveformPeaks[64])
	}
	if sim := FingerprintSimilarity(res.Fingerprint, res.Fingerprint); sim != 1.0 {
		t.Errorf("self FingerprintSimilarity = %v, want 1.0", sim)
	}
}

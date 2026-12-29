package main

import (
	"math"
	"testing"
)

func synthSine(freqHz float64, secs float64) []float32 {
	n := int(float64(melSampleRate) * secs)
	out := make([]float32, n)
	for i := range n {
		t := float64(i) / float64(melSampleRate)
		out[i] = float32(0.5 * math.Sin(2.0*math.Pi*freqHz*t))
	}
	return out
}

func TestLogMelSpectrogramAndAcousticEmbeddingSimilarity(t *testing.T) {
	p := newPlugin()
	toneA1 := synthSine(440, 2.0)
	toneA2 := synthSine(442, 2.0)
	toneHigh := synthSine(3200, 2.0)

	vA1, model, err := p.embedPCM(toneA1, nil, "logmel-spectral-fallback")
	if err != nil || len(vA1) != fallbackEmbDim || model != "logmel-spectral-fallback" {
		t.Fatalf("embedPCM(440Hz) = len %d, model=%q, err=%v", len(vA1), model, err)
	}
	vA2, _, err := p.embedPCM(toneA2, nil, "logmel-spectral-fallback")
	if err != nil {
		t.Fatalf("embedPCM(442Hz): %v", err)
	}
	vHigh, _, err := p.embedPCM(toneHigh, nil, "logmel-spectral-fallback")
	if err != nil {
		t.Fatalf("embedPCM(3200Hz): %v", err)
	}

	simNear := cosineSimilarity(vA1, vA2)
	simFar := cosineSimilarity(vA1, vHigh)
	if simNear < 0.95 {
		t.Fatalf("near-pitch similarity = %.4f, want >= 0.95", simNear)
	}
	if simNear <= simFar+0.2 {
		t.Fatalf("expected near-pitch similarity (%.4f) >> far-pitch similarity (%.4f)", simNear, simFar)
	}
}

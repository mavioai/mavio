package main

import (
	"math"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync/atomic"
	"testing"
)

func TestMLXCatalogAndParseSegments(t *testing.T) {
	cat := defaultCatalog()
	_, hasMLX := cat.transcription[mlxServiceName]
	want := runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
	if hasMLX != want {
		t.Fatalf("hasMLX = %v, want = %v", hasMLX, want)
	}

	raw := []map[string]any{
		{"start": 0.5, "end": 2.4, "text": "  こんにちは  ", "avg_logprob": -0.3, "no_speech_prob": 0.05, "compression_ratio": 1.2},
		{"start": 3.0, "end": 4.0, "text": "ご視聴ありがとうございました", "avg_logprob": -0.2},
		{"start": 5.0, "end": 6.0, "text": "noise", "avg_logprob": -3.0},
	}
	got := parseMLXSegments(raw, 10.0, 100.0)
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want = 1 (%+v)", len(got), got)
	}
	if got[0].text != "こんにちは" || math.Abs(got[0].start-100.5) > 1e-6 || math.Abs(got[0].end-102.4) > 1e-6 {
		t.Fatalf("got[0] = %+v", got[0])
	}
}

func TestSTFTMonoDeduplicationMatchesStereo(t *testing.T) {
	fft := newMDXFFT()
	win := hannWindow(mdxNFFT)
	left := make([]float32, mdxChunkSize)
	for i := range left {
		left[i] = float32(math.Sin(2 * math.Pi * 440 * float64(i) / vocalModelRate))
	}
	rightCopy := append([]float32(nil), left...)

	monoSpec := stftMDX(fft, left, left, win)
	stereoSpec := stftMDX(fft, left, rightCopy, win)
	if len(monoSpec) != len(stereoSpec) {
		t.Fatalf("len mismatch: %d vs %d", len(monoSpec), len(stereoSpec))
	}
	for i := range monoSpec {
		if math.Abs(float64(monoSpec[i]-stereoSpec[i])) > 1e-5 {
			t.Fatalf("spec[%d]: mono=%v stereo=%v", i, monoSpec[i], stereoSpec[i])
		}
	}
}

func TestSpeachesHasCachesPositiveHits(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := newSpeachesClient(nil, srv.URL, nil)
	if !c.has(t.Context(), "deepdml/faster-whisper-large-v3-turbo-ct2") {
		t.Fatal("first has() = false, want true")
	}
	if !c.has(t.Context(), "deepdml/faster-whisper-large-v3-turbo-ct2") {
		t.Fatal("second has() = false, want true")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("HTTP hits = %d, want = 1 (cached)", got)
	}
}

func TestMLXVADSpansSilenceAndSpeech(t *testing.T) {
	eng := newMLXEngine(t.TempDir(), nil)
	defer eng.close()
	// 2 seconds of pure silence -> should return empty spans.
	silence := make([]byte, 2*sttRate*sttBytesPerSample)
	eng.mu.Lock()
	spans, err := eng.vadSpansLocked(t.Context(), silence, nil)
	eng.mu.Unlock()
	if err != nil {
		t.Fatalf("vadSpansLocked(silence): %v", err)
	}
	if len(spans) != 0 {
		t.Fatalf("silence spans = %v, want empty", spans)
	}
}

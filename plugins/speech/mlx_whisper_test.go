package main

import (
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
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

	// Verify istftMDXMono matches 0.5*(L+R) from istftMDX.
	outL, outR := istftMDX(fft, stereoSpec, win)
	outMono := istftMDXMono(fft, stereoSpec, win)
	if len(outMono) != len(outL) {
		t.Fatalf("istft len mismatch: %d vs %d", len(outMono), len(outL))
	}
	for i := range outMono {
		want := 0.5 * (outL[i] + outR[i])
		if math.Abs(float64(outMono[i]-want)) > 1e-4 {
			t.Fatalf("istft[%d]: mono=%v want=%v", i, outMono[i], want)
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

func TestWithoutIPv6CIDR(t *testing.T) {
	in := "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7,.local"
	want := "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,.local"
	if got := withoutIPv6CIDR(in); got != want {
		t.Fatalf("withoutIPv6CIDR(%q) = %q, want = %q", in, got, want)
	}
}

func TestVocalSeparatorCoreMLIntegration(t *testing.T) {
	modelsDir := os.Getenv("MAVIO_SPEECH_MODELS")
	if modelsDir == "" {
		t.Skip("set MAVIO_SPEECH_MODELS to run local ONNX/CoreML vocal separator integration test")
	}
	sep := newVocalSeparator(filepath.Join(modelsDir, "vocal-separator"), filepath.Join(modelsDir, "lib"))
	if !sep.ready() {
		t.Skip("vocal separator model or libonnxruntime not present")
	}
	defer sep.release()

	// 12 seconds of 440 Hz sine wave at 16 kHz PCM16 (~2 MDX chunks).
	n := 12 * vocalInRate
	pcm := make([]byte, n*2)
	for i := range n {
		s := int16(12000 * math.Sin(2*math.Pi*440*float64(i)/vocalInRate))
		pcm[2*i] = byte(s)
		pcm[2*i+1] = byte(s >> 8)
	}
	t0 := time.Now()
	out, err := sep.separate(pcm)
	if err != nil {
		t.Fatalf("separate: %v", err)
	}
	if len(out) != len(pcm) {
		t.Fatalf("len(out) = %d, want = %d", len(out), len(pcm))
	}
	t.Logf("separated 12s audio in %v", time.Since(t0))
}

func TestMLXWhisperIntegration(t *testing.T) {
	modelsDir := os.Getenv("MAVIO_SPEECH_MODELS")
	pcmPath := os.Getenv("MAVIO_SPEECH_TEST_PCM")
	if modelsDir == "" || pcmPath == "" {
		t.Skip("set MAVIO_SPEECH_MODELS and MAVIO_SPEECH_TEST_PCM to run local MLX Whisper integration test")
	}
	eng := newMLXEngine(modelsDir, nil)
	defer eng.close()
	repoID := mlxModelOptions[0].value.(string)
	if !eng.modelReady(repoID) {
		t.Fatalf("MLX model %s not ready under %s", repoID, modelsDir)
	}
	f, err := os.Open(pcmPath)
	if err != nil {
		t.Fatalf("open pcm: %v", err)
	}
	defer f.Close()
	// Read up to 60 seconds (starting at 10:00 if the file is long enough, else 0).
	st, err := f.Stat()
	if err != nil {
		t.Fatalf("stat pcm: %v", err)
	}
	offsetBytes := int64(600 * sttRate * sttBytesPerSample)
	if st.Size() <= offsetBytes {
		offsetBytes = 0
	}
	pcm := make([]byte, 60*sttRate*sttBytesPerSample)
	n, err := f.ReadAt(pcm, offsetBytes)
	if err != nil && n == 0 {
		t.Fatalf("read pcm: %v", err)
	}
	pcm = pcm[:n]

	t0 := time.Now()
	lang, segs, err := eng.transcribePCM(t.Context(), repoID, pcm, "ja", false, "", nil)
	if err != nil {
		t.Fatalf("transcribePCM (cold): %v", err)
	}
	t.Logf("MLX Whisper cold 60s: %v, lang=%q, segs=%d", time.Since(t0), lang, len(segs))
	for i, s := range segs {
		if i < 5 {
			t.Logf("  [%.2f-%.2f] %s", s.start, s.end, s.text)
		}
	}

	t1 := time.Now()
	lang2, segs2, err := eng.transcribePCM(t.Context(), repoID, pcm, "ja", false, "", nil)
	if err != nil {
		t.Fatalf("transcribePCM (warm): %v", err)
	}
	t.Logf("MLX Whisper warm 60s: %v, lang=%q, segs=%d", time.Since(t1), lang2, len(segs2))
}

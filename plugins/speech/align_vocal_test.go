package main

import (
	"math"
	"math/cmplx"
	"slices"
	"testing"
)

func TestCTCPath(t *testing.T) {
	// 6 frames, vocab size 4 (0=blank, 1=a, 2=b, 3=c); tokens = [1, 2, 2].
	const (
		nFrames = 6
		vocab   = 4
	)
	emission := make([]float32, nFrames*vocab)
	for i := range emission {
		emission[i] = -5.0
	}
	// Frame 0: a, Frame 1: blank, Frame 2: b, Frame 3: blank, Frame 4: b, Frame 5: blank.
	peaks := []int{1, 0, 2, 0, 2, 0}
	for f, p := range peaks {
		emission[f*vocab+p] = -0.1
	}
	first, last, conf := ctcPath(emission, nFrames, vocab, []int{1, 2, 2})
	if !slices.Equal(first, []int{0, 2, 4}) || !slices.Equal(last, []int{0, 2, 4}) {
		t.Fatalf("path = (%v, %v), want ([0 2 4], [0 2 4])", first, last)
	}
	if math.Abs(conf) > 1e-5 {
		t.Errorf("confidence = %f, want 0", conf)
	}
}

func TestRomanizeAndSentences(t *testing.T) {
	vocab := map[rune]int{}
	for i, r := range "abcdefghijklmnopqrstuvwxyz" {
		vocab[r] = i + 1
	}
	jaUnits := romanizeUnits("きょう", "ja", vocab)
	if len(jaUnits) != 2 || jaUnits[0].text != "きょ" || jaUnits[1].text != "う" || !jaUnits[1].joined {
		t.Fatalf("ja units = %+v", jaUnits)
	}
	zhUnits := romanizeUnits("你好", "zh-CN", vocab)
	if len(zhUnits) != 2 || len(zhUnits[0].letters) == 0 {
		t.Fatalf("zh units = %+v", zhUnits)
	}

	units := []alignUnit{
		{text: "Hello", at: 0, hasTime: true, start: 0.0, end: 0.4},
		{text: "world.", at: 6, hasTime: true, start: 0.5, end: 0.9},
		{text: "Next", at: 13, hasTime: true, start: 2.5, end: 3.0},
	}
	sents := splitAlignSentences("Hello world. Next", units)
	if len(sents) != 2 {
		t.Fatalf("sentences = %+v, want 2", sents)
	}
	if sents[0].text != "Hello world." || sents[1].text != "Next" {
		t.Errorf("sentences texts = %q, %q", sents[0].text, sents[1].text)
	}
}

func TestMDXFFTRoundtripAndSTFT(t *testing.T) {
	fft := newMDXFFT()
	in := make([]complex128, mdxNFFT)
	fwd := make([]complex128, mdxNFFT)
	inv := make([]complex128, mdxNFFT)
	for i := range mdxNFFT {
		in[i] = complex(math.Sin(2*math.Pi*440*float64(i)/vocalModelRate), 0)
	}
	fft.transform(in, fwd, false)
	fft.transform(fwd, inv, true)
	maxErr := 0.0
	for i := range mdxNFFT {
		if d := cmplx.Abs(in[i] - inv[i]); d > maxErr {
			maxErr = d
		}
	}
	if maxErr > 1e-10 {
		t.Fatalf("MDX 7680-pt FFT roundtrip maxErr = %e, want <= 1e-10", maxErr)
	}

	win := hannWindow(mdxNFFT)
	sig := make([]float32, mdxChunkSize)
	for i := range sig {
		sig[i] = float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/vocalModelRate))
	}
	spec := stftMDX(fft, sig, sig, win)
	recL, recR := istftMDX(fft, spec, win)
	var maxRecErr float64
	for i := mdxMargin; i < mdxChunkSize-mdxMargin; i++ {
		if d := math.Abs(float64(sig[i] - recL[i])); d > maxRecErr {
			maxRecErr = d
		}
		if d := math.Abs(float64(sig[i] - recR[i])); d > maxRecErr {
			maxRecErr = d
		}
	}
	if maxRecErr > 1e-4 {
		t.Fatalf("STFT/ISTFT reconstruction maxErr = %e, want <= 1e-4", maxRecErr)
	}
}

func TestResampleLinear(t *testing.T) {
	in := []float32{0, 1, 0, -1, 0}
	up := resampleLinear(in, 16000, 44100, 0)
	if len(up) != 14 {
		t.Fatalf("len(up) = %d, want 14", len(up))
	}
	down := resampleLinear(up, 44100, 16000, len(in))
	if len(down) != len(in) {
		t.Fatalf("len(down) = %d, want %d", len(down), len(in))
	}
}

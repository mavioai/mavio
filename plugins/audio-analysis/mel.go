package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"math/cmplx"
	"os/exec"
	"strings"
	"time"
)

const (
	melSampleRate  = 16000
	melNFFT        = 512
	melHopLength   = 256
	melNumBands    = 96
	musicnnFrames  = 187 // ~3 seconds at 16kHz / hop 256 (MusiCNN standard input [1, 187, 96])
	maxDecodeSecs  = 90
	fallbackEmbDim = 64
)

// decodeMonoPCM16k uses ffmpeg to decode up to maxDecodeSecs of mono 16 kHz
// float32 PCM without CGO, honoring optional CUE track start/duration bounds
// and skipping non-local remote URIs (e.g. rclone:) that ffmpeg cannot open directly.
func decodeMonoPCM16k(ctx context.Context, ffmpegPath, audioPath string, startSec, durSec float64) ([]float32, error) {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	if strings.Contains(audioPath, ":") && !strings.HasPrefix(audioPath, "/") && (len(audioPath) < 2 || audioPath[1] != ':') {
		return nil, fmt.Errorf("non-local remote path %q unsupported by local ffmpeg", audioPath)
	}
	dctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	args := []string{"-v", "error"}
	if startSec > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", startSec))
	}
	args = append(args, "-i", audioPath)
	capDur := float64(maxDecodeSecs)
	if durSec > 0 && durSec < capDur {
		capDur = durSec
	}
	args = append(args, "-t", fmt.Sprintf("%.3f", capDur), "-ac", "1", "-ar", fmt.Sprintf("%d", melSampleRate), "-f", "f32le", "pipe:1")
	cmd := exec.CommandContext(dctx, ffmpegPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg decode %s: %w (%s)", audioPath, err, stderr.String())
	}
	raw := stdout.Bytes()
	n := len(raw) / 4
	if n == 0 {
		return nil, fmt.Errorf("empty audio stream for %s", audioPath)
	}
	pcm := make([]float32, n)
	for i := range n {
		pcm[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4 : i*4+4]))
	}
	return pcm, nil
}

// extractLogMelSpectrogram computes a [frames][nMels] log-compressed Mel
// spectrogram matching MusiCNN's front-end (16 kHz, 512 FFT, 256 hop, 96 mels).
func extractLogMelSpectrogram(pcm []float32, sampleRate, nFFT, hopLength, nMels int) [][]float32 {
	if len(pcm) < nFFT || nFFT&(nFFT-1) != 0 {
		return nil
	}
	hann := make([]float64, nFFT)
	for i := range nFFT {
		hann[i] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(nFFT-1)))
	}
	fb := melFilterbank(sampleRate, nFFT, nMels)
	numFrames := 1 + (len(pcm)-nFFT)/hopLength
	out := make([][]float32, numFrames)
	buf := make([]complex128, nFFT)
	nBins := nFFT/2 + 1
	power := make([]float64, nBins)

	for f := range numFrames {
		off := f * hopLength
		for i := range nFFT {
			buf[i] = complex(float64(pcm[off+i])*hann[i], 0)
		}
		fftRadix2(buf)
		for b := range nBins {
			re, im := real(buf[b]), imag(buf[b])
			power[b] = re*re + im*im
		}
		row := make([]float32, nMels)
		for m := range nMels {
			var sum float64
			for _, w := range fb[m] {
				sum += power[w.bin] * w.weight
			}
			// MusiCNN standard log(1 + 10000 * E) compression.
			row[m] = float32(math.Log1p(10000.0 * sum))
		}
		out[f] = row
	}
	return out
}

type melWeight struct {
	bin    int
	weight float64
}

func hzToMel(hz float64) float64 { return 2595.0 * math.Log10(1.0+hz/700.0) }
func melToHz(m float64) float64  { return 700.0 * (math.Pow(10.0, m/2595.0) - 1.0) }

func melFilterbank(sampleRate, nFFT, nMels int) [][]melWeight {
	nBins := nFFT/2 + 1
	melMin := hzToMel(0)
	melMax := hzToMel(float64(sampleRate) / 2.0)
	bins := make([]float64, nMels+2)
	for i := range nMels + 2 {
		m := melMin + float64(i)*(melMax-melMin)/float64(nMels+1)
		hz := melToHz(m)
		bins[i] = hz * float64(nFFT+1) / float64(sampleRate)
	}
	fb := make([][]melWeight, nMels)
	for m := range nMels {
		left, center, right := bins[m], bins[m+1], bins[m+2]
		if center <= left {
			center = left + 1e-6
		}
		if right <= center {
			right = center + 1e-6
		}
		startBin := max(0, int(math.Floor(left)))
		endBin := min(nBins-1, int(math.Ceil(right)))
		var ws []melWeight
		for b := startBin; b <= endBin; b++ {
			bf := float64(b)
			var w float64
			switch {
			case bf >= left && bf <= center:
				w = (bf - left) / (center - left)
			case bf > center && bf <= right:
				w = (right - bf) / (right - center)
			}
			if w > 0 {
				ws = append(ws, melWeight{bin: b, weight: w})
			}
		}
		fb[m] = ws
	}
	return fb
}

// fftRadix2 computes an in-place Cooley-Tukey radix-2 FFT.
func fftRadix2(x []complex128) {
	n := len(x)
	// Bit-reversal permutation.
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		angle := -2.0 * math.Pi / float64(size)
		wStep := cmplx.Rect(1, angle)
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := range half {
				u := x[start+k]
				v := w * x[start+k+half]
				x[start+k] = u + v
				x[start+k+half] = u - v
				w *= wStep
			}
		}
	}
}

// computeONNXEmbedding runs a MusiCNN-compatible ONNX session over 3-second
// [1, 187, 96] log-mel patches, averaging and L2-normalizing patch outputs.
func computeONNXEmbedding(sess *ortSession, mel [][]float32) ([]float32, error) {
	if len(mel) < musicnnFrames {
		return nil, fmt.Errorf("too few mel frames (%d < %d)", len(mel), musicnnFrames)
	}
	step := musicnnFrames
	var (
		acc   []float64
		count int
	)
	patch := make([]float32, musicnnFrames*melNumBands)
	shape := []int64{1, musicnnFrames, melNumBands}
	for start := 0; start+musicnnFrames <= len(mel) && count < 12; start += step {
		for f := range musicnnFrames {
			copy(patch[f*melNumBands:(f+1)*melNumBands], mel[start+f][:melNumBands])
		}
		out, _, err := sess.runFloat32(patch, shape)
		if err != nil {
			return nil, err
		}
		if len(out) == 0 {
			continue
		}
		if acc == nil {
			acc = make([]float64, len(out))
		}
		for i := range min(len(acc), len(out)) {
			acc[i] += float64(out[i])
		}
		count++
	}
	if count == 0 || len(acc) == 0 {
		return nil, fmt.Errorf("onnx session produced empty embedding")
	}
	vec := make([]float32, len(acc))
	for i, v := range acc {
		vec[i] = float32(v / float64(count))
	}
	return l2Normalize(vec), nil
}

// computeSpectralEmbedding builds a 64-dim L2-normalized acoustic timbre vector
// directly from the 96-band log-mel spectrogram (16 perceptual macro-bands x
// {mean, std, temporal delta mean, peak-to-mean ratio}) when no external ONNX
// weights file is installed.
func computeSpectralEmbedding(mel [][]float32) []float32 {
	if len(mel) == 0 || len(mel[0]) == 0 {
		return nil
	}
	const groups = 16
	nBands := len(mel[0])
	bandPerGroup := max(1, nBands/groups)
	nFrames := len(mel)

	series := make([][]float64, groups)
	for g := range groups {
		series[g] = make([]float64, nFrames)
		lo := g * bandPerGroup
		hi := min(nBands, lo+bandPerGroup)
		if g == groups-1 {
			hi = nBands
		}
		cnt := float64(max(1, hi-lo))
		for f := range nFrames {
			var s float64
			for b := lo; b < hi; b++ {
				s += float64(mel[f][b])
			}
			series[g][f] = s / cnt
		}
	}

	vec := make([]float32, fallbackEmbDim)
	for g := range groups {
		xs := series[g]
		var sum, peak float64
		for _, v := range xs {
			sum += v
			if v > peak {
				peak = v
			}
		}
		mean := sum / float64(nFrames)
		var sq, delta float64
		for i, v := range xs {
			d := v - mean
			sq += d * d
			if i > 0 {
				delta += math.Abs(v - xs[i-1])
			}
		}
		std := math.Sqrt(sq / float64(nFrames))
		flux := 0.0
		if nFrames > 1 {
			flux = delta / float64(nFrames-1)
		}
		crest := peak - mean
		vec[g*4+0] = float32(mean)
		vec[g*4+1] = float32(std)
		vec[g*4+2] = float32(flux)
		vec[g*4+3] = float32(crest)
	}
	return l2Normalize(vec)
}

func l2Normalize(v []float32) []float32 {
	var norm float64
	for _, x := range v {
		norm += float64(x) * float64(x)
	}
	if norm <= 0 {
		return v
	}
	inv := float32(1.0 / math.Sqrt(norm))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

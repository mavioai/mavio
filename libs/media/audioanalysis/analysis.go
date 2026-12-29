package audioanalysis

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"time"

	"github.com/mavioai/mavio/libs/media/internal/dspwasm"
)

// Result holds the complete acoustic profile of a single track.
type Result struct {
	LoudnessLUFS  float64
	TruePeakDBTP  float64
	FadeIn        time.Duration
	FadeOut       time.Duration
	BPM           float64
	BPMConfidence float64
	Key           string
	KeyConfidence float64
	Energy        float64
	Danceability  float64
	Valence       float64
	Acousticness  float64
	WaveformPeaks []uint8
	Fingerprint   string
	Duration      time.Duration
}

var pitchNames = [12]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

var defaultPool = dspwasm.NewPool(nil)

// AnalyzePCM runs DSP audio analysis on interleaved float32 PCM samples.
func AnalyzePCM(ctx context.Context, samples []float32, channels, sampleRate int) (*Result, error) {
	inst, err := defaultPool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("audioanalysis: acquire wasm: %w", err)
	}
	defer defaultPool.Release(inst)

	raw, err := inst.AudioAnalyzePCM(ctx, samples, channels, sampleRate)
	if err != nil {
		return nil, fmt.Errorf("audioanalysis: analyze: %w", err)
	}
	return resultFromRaw(raw), nil
}

func resultFromRaw(raw dspwasm.AudioAnalysisRaw) *Result {
	keyName := ""
	if raw.KeyIndex >= 0 && int(raw.KeyIndex) < len(pitchNames) {
		mode := "minor"
		if raw.IsMajor != 0 {
			mode = "major"
		}
		keyName = pitchNames[raw.KeyIndex] + " " + mode
	}

	peaks := make([]uint8, len(raw.WaveformPeaks))
	copy(peaks, raw.WaveformPeaks[:])

	fp := ""
	if raw.FingerprintCount > 0 {
		n := min(int(raw.FingerprintCount), len(raw.Fingerprint))
		buf := make([]byte, n*4)
		for i := range n {
			binary.LittleEndian.PutUint32(buf[i*4:], raw.Fingerprint[i])
		}
		fp = base64.RawURLEncoding.EncodeToString(buf)
	}

	return &Result{
		LoudnessLUFS:  raw.LoudnessLUFS,
		TruePeakDBTP:  raw.TruePeakDBTP,
		FadeIn:        time.Duration(raw.FadeInMS) * time.Millisecond,
		FadeOut:       time.Duration(raw.FadeOutMS) * time.Millisecond,
		BPM:           raw.BPM,
		BPMConfidence: raw.BPMConfidence,
		Key:           keyName,
		KeyConfidence: raw.KeyConfidence,
		Energy:        raw.Energy,
		Danceability:  raw.Danceability,
		Valence:       raw.Valence,
		Acousticness:  raw.Acousticness,
		WaveformPeaks: peaks,
		Fingerprint:   fp,
		Duration:      time.Duration(raw.DurationMS) * time.Millisecond,
	}
}

// FingerprintSimilarity returns a normalized similarity in [0, 1] between two
// base64url chroma subfingerprints produced by AnalyzePCM (1.0 = identical).
func FingerprintSimilarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	ba, err1 := base64.RawURLEncoding.DecodeString(a)
	bb, err2 := base64.RawURLEncoding.DecodeString(b)
	if err1 != nil || err2 != nil || len(ba) < 4 || len(bb) < 4 {
		return 0
	}
	n := min(len(ba), len(bb))
	same := 0
	total := n * 8
	for i := range n {
		diff := ba[i] ^ bb[i]
		for bit := range 8 {
			if diff&(1<<bit) == 0 {
				same++
			}
		}
	}
	return float64(same) / float64(total)
}

// AnalyzeFile decodes filePath (optionally sliced to [start, end] for CUE
// virtual tracks) via ffmpeg into 48 kHz stereo float32 PCM (preserving full
// 20 kHz bandwidth for ITU-R BS.1770-4 K-weighting and 4x FIR true peak),
// streaming stdout in fixed-size chunks to halve peak memory usage.
func AnalyzeFile(ctx context.Context, ffmpegPath, filePath string, start, end time.Duration) (*Result, error) {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	const targetRate = 48000
	const targetChannels = 2
	// Cap analysis window at 8 minutes to bound memory cleanly even at 48 kHz stereo.
	const maxSeconds = 480

	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start.Seconds(), 'f', 3, 64))
	}
	args = append(args, "-i", filePath)
	if end > start {
		dur := (end - start).Seconds()
		if dur > maxSeconds {
			dur = maxSeconds
		}
		args = append(args, "-t", strconv.FormatFloat(dur, 'f', 3, 64))
	} else {
		args = append(args, "-t", strconv.Itoa(maxSeconds))
	}
	args = append(args,
		"-vn",
		"-ac", strconv.Itoa(targetChannels),
		"-ar", strconv.Itoa(targetRate),
		"-f", "f32le",
		"pipe:1",
	)

	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("audioanalysis: stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("audioanalysis: start ffmpeg: %w", err)
	}

	// Stream-convert float32 PCM directly into the pooled streaming WASM
	// analyzer in reusable 64 KiB frame-aligned chunks so neither Go nor WASM
	// ever holds the full decoded track in memory.
	inst, err := defaultPool.Acquire(ctx)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("audioanalysis: acquire wasm: %w", err)
	}
	defer defaultPool.Release(inst)
	if err := inst.AudioAnalyzeStart(ctx, targetChannels, targetRate); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("audioanalysis: start wasm stream: %w", err)
	}

	const frameBytes = targetChannels * 4 // 8 bytes per stereo f32 frame
	chunk := make([]byte, 64*1024)
	floats := make([]float32, 0, len(chunk)/4)
	var carry [frameBytes]byte
	carryLen := 0
	var totalSamples int64
	var readErr error
	for {
		n, rerr := stdout.Read(chunk)
		if n > 0 {
			buf := chunk[:n]
			floats = floats[:0]
			if carryLen > 0 {
				need := frameBytes - carryLen
				if len(buf) >= need {
					copy(carry[carryLen:], buf[:need])
					for c := range targetChannels {
						floats = append(floats, math.Float32frombits(binary.LittleEndian.Uint32(carry[c*4:])))
					}
					buf = buf[need:]
					carryLen = 0
				} else {
					copy(carry[carryLen:], buf)
					carryLen += len(buf)
					buf = nil
				}
			}
			fullFrames := len(buf) / frameBytes
			for f := range fullFrames {
				off := f * frameBytes
				for c := range targetChannels {
					floats = append(floats, math.Float32frombits(binary.LittleEndian.Uint32(buf[off+c*4:])))
				}
			}
			rem := len(buf) % frameBytes
			if rem > 0 {
				copy(carry[:], buf[fullFrames*frameBytes:])
				carryLen = rem
			}
			if len(floats) > 0 {
				totalSamples += int64(len(floats))
				if perr := inst.AudioAnalyzePush(ctx, floats); perr != nil {
					readErr = perr
					break
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			readErr = rerr
			break
		}
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, fmt.Errorf("audioanalysis: stream pcm: %w", readErr)
	}
	if waitErr != nil {
		return nil, fmt.Errorf("audioanalysis: ffmpeg failed (%s): %w", stderr.String(), waitErr)
	}
	if totalSamples == 0 {
		return nil, fmt.Errorf("audioanalysis: no audio samples decoded from %q", filePath)
	}
	raw, err := inst.AudioAnalyzeFinish(ctx)
	if err != nil {
		return nil, fmt.Errorf("audioanalysis: finish wasm stream: %w", err)
	}
	return resultFromRaw(raw), nil
}

package providers

import (
	"context"
	"errors"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/media/audioanalysis"
	"github.com/mavioai/mavio/libs/media/keyframes"
	"github.com/mavioai/mavio/libs/media/thumbnails"
)

// ChapterImageWidth is the width of chapter images.
const ChapterImageWidth = 640

// Thumbnails makes trickplay sheets and chapter images with ffmpeg as a
// library.Thumbnailer.
type Thumbnails struct {
	Maker   *thumbnails.Maker
	Options thumbnails.Options
}

func video(v library.VideoFrame) thumbnails.Video {
	return thumbnails.Video{Duration: v.Duration, Width: v.Width, Height: v.Height, Crop: v.Crop}
}

// Trickplay writes a video's sheets into dir: through its index, or when
// whole is set and it has none, from the whole file.
func (t Thumbnails) Trickplay(ctx context.Context, f library.MediaFile, v library.VideoFrame, dir string, whole bool) (core.Trickplay, bool, error) {
	in := thumbnails.Input{URL: f.URL, Open: func() (thumbnails.File, error) { return f.Open(ctx) }}
	tp, err := t.Maker.Trickplay(ctx, in, video(v), t.Options, dir, whole)
	if !whole && errors.Is(err, keyframes.ErrNoIndex) {
		return core.Trickplay{}, false, nil
	}
	return tp, err == nil, err
}

// ChapterImages writes the picture at each time into the file of files at
// the same index: through the video's index, or when seek is set and it
// has none, by seeking to each time.
func (t Thumbnails) ChapterImages(ctx context.Context, f library.MediaFile, at []time.Duration, v library.VideoFrame, files []string, seek bool) (bool, error) {
	in := thumbnails.Input{URL: f.URL, Open: func() (thumbnails.File, error) { return f.Open(ctx) }}
	err := t.Maker.ChapterImages(ctx, in, at, video(v), ChapterImageWidth, files, seek)
	if !seek && errors.Is(err, keyframes.ErrNoIndex) {
		return false, nil
	}
	return err == nil, err
}

// Loudness measures the integrated loudness of tracks with ffmpeg, as a
// library.LoudnessMeter.
type Loudness struct {
	Maker *thumbnails.Maker
}

// Loudness measures a track's first audio stream, in LUFS.
func (l Loudness) Loudness(ctx context.Context, f library.MediaFile) (float64, error) {
	return l.Maker.Loudness(ctx, f.URL)
}

// AudioAnalyzer runs full in-core DSP analysis (EBU R128 loudness, fade
// edges, BPM, key, energy/mood descriptors, waveform peaks, chroma
// fingerprint) on tracks via ffmpeg + Rust/WASM dsp.
type AudioAnalyzer struct {
	FFmpeg string
}

// AnalyzeAudio decodes f (optionally sliced to [start, end]) and analyzes it.
func (a AudioAnalyzer) AnalyzeAudio(ctx context.Context, f library.MediaFile, start, end time.Duration) (core.AudioAnalysis, error) {
	res, err := audioanalysis.AnalyzeFile(ctx, a.FFmpeg, f.URL, start, end)
	if err != nil {
		return core.AudioAnalysis{}, err
	}
	return core.AudioAnalysis{
		LoudnessLUFS:  res.LoudnessLUFS,
		TruePeakDBTP:  res.TruePeakDBTP,
		FadeIn:        res.FadeIn,
		FadeOut:       res.FadeOut,
		BPM:           res.BPM,
		BPMConfidence: res.BPMConfidence,
		Key:           res.Key,
		KeyConfidence: res.KeyConfidence,
		Energy:        res.Energy,
		Danceability:  res.Danceability,
		Valence:       res.Valence,
		Acousticness:  res.Acousticness,
		WaveformPeaks: res.WaveformPeaks,
		Fingerprint:   res.Fingerprint,
	}, nil
}

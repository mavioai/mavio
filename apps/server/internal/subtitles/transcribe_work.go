package subtitles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/media/vad"
	"github.com/mavioai/mavio/libs/subtitle"
)

const (
	// workTTL is how long the work folder of a transcription that did
	// not finish is kept for its retries.
	workTTL = 7 * 24 * time.Hour
	// segmentLength is how much audio is extracted at once: a read of
	// the video that fails loses no more.
	segmentLength = 10 * time.Minute
	// segmentTries is how often a segment is read before the attempt
	// fails, and segmentRetryDelay the wait before the second try,
	// doubled after each.
	segmentTries      = 3
	segmentRetryDelay = 5 * time.Second
	// shortSlack is how much before the video's end its audio may end, a
	// segment read shorter than that being read again.
	shortSlack = 30 * time.Second
	// audioFile is the extracted audio in a work folder.
	audioFile = "audio.pcm"
)

// segmentBytes is the size of a whole segment of 16 kHz 16-bit audio.
const segmentBytes = int64(segmentLength/time.Second) * vad.SampleRate * 2

// work is the folder a transcription asked for by hand keeps what it has
// done in, so that a retry after a failure resumes it: the audio of the
// video, extracted segment by segment, and the transcription, until it is
// saved beside the video. It is removed once the transcription is saved.
type work struct{ dir string }

// work returns the work folder of the target's video, made when missing,
// and removes those left by transcriptions untouched for workTTL; nil
// without a WorkDir.
func (r *Runtime) work(t *target) (*work, error) {
	if r.WorkDir == "" {
		return nil, nil
	}
	r.pruneWork()
	dir := filepath.Join(r.WorkDir, t.item.ID.String()+"-"+t.source().ID.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("transcription work folder: %w", err)
	}
	now := r.now()
	if err := os.Chtimes(dir, now, now); err != nil {
		return nil, fmt.Errorf("transcription work folder: %w", err)
	}
	return &work{dir: dir}, nil
}

// pruneWork removes the work folders untouched for workTTL.
func (r *Runtime) pruneWork() {
	entries, err := os.ReadDir(r.WorkDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || r.now().Sub(info.ModTime()) < workTTL {
			continue
		}
		if err := os.RemoveAll(filepath.Join(r.WorkDir, e.Name())); err != nil {
			r.logger().Warn("remove transcription work folder", "folder", e.Name(), "err", err)
		}
	}
}

// remove removes the work folder.
func (w *work) remove() error { return os.RemoveAll(w.dir) }

// segmentFile is where the transcription of the segment of the audio from
// start is kept for the attempts after this one.
func (w *work) segmentFile(transcriber, language string, start time.Duration) string {
	return filepath.Join(w.dir, fmt.Sprintf("transcription.%s.%s.%06d.srt", language, strings.ReplaceAll(transcriber, "/", "_"), int(start/time.Second)))
}

// segment returns the cues kept for the transcription of the segment of
// the audio from start, at their times in all of it; false when none were
// kept.
func (w *work) segment(transcriber, language string, start time.Duration) ([]subtitle.Cue, bool, error) {
	data, err := os.ReadFile(w.segmentFile(transcriber, language, start))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		// Nothing was said in it.
		return nil, true, nil
	}
	sub, err := subtitle.Parse(data, subtitle.SRT)
	if err != nil {
		return nil, false, err
	}
	return sub.Cues, true, nil
}

// keepSegment keeps the cues of the transcription of the segment from
// start, empty when nothing was said in it.
func (w *work) keepSegment(transcriber, language string, start time.Duration, cues []subtitle.Cue) error {
	var data []byte
	if len(cues) > 0 {
		var err error
		if data, err = subtitle.Write(&subtitle.Subtitle{Cues: cues}, subtitle.SRT); err != nil {
			return err
		}
	}
	return writeAtomic(w.segmentFile(transcriber, language, start), func(f *os.File) error {
		_, err := f.Write(data)
		return err
	})
}

// writeAtomic writes a file through a temporary one beside it, so that
// the file is whole or missing.
func writeAtomic(name string, write func(f *os.File) error) error {
	tmp := name + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	err = write(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, name)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// extractSegment writes seconds of an audio stream of input from start,
// as 16 kHz mono 16-bit samples, to out; the audio is padded at the start
// of the video to begin with it.
func (r *Runtime) extractSegment(ctx context.Context, input string, stream, start, seconds int, out string) error {
	if r.extract != nil {
		return r.extract(ctx, input, start, seconds, out)
	}
	args := ffmpegAudioArgs(input, stream, start, seconds, out)
	cmd := exec.CommandContext(ctx, r.FFmpeg, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return inputFailed(stderr.Bytes())
}

// errInputFailed is a read of a video that failed while ffmpeg read it:
// ffmpeg ends at the failure as at the end of the file, without an error,
// but a segment it cut short is not the end of the audio.
var errInputFailed = errors.New("reading the video failed")

// inputErrors are what ffmpeg logs when reading its input fails, rather
// than decoding what it read.
var inputErrors = []string{
	"Stream ends prematurely", "I/O error", "Input/output error", "HTTP error", "Server returned",
	"Connection reset", "Connection refused", "Connection timed out", "timed out", "Error during demuxing",
}

// inputFailed returns errInputFailed when ffmpeg's log tells that reading
// its input failed.
func inputFailed(log []byte) error {
	for line := range bytes.Lines(log) {
		for _, e := range inputErrors {
			if bytes.Contains(line, []byte(e)) {
				return fmt.Errorf("ffmpeg: %w: %s", errInputFailed, bytes.TrimSpace(line))
			}
		}
	}
	return nil
}

// trim cuts a segment ffmpeg wrote a little long down to a whole segment,
// so that the segments join without drifting.
func trim(name string, size int64) error {
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	if info.Size() > size {
		return os.Truncate(name, size)
	}
	return nil
}

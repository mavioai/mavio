package subtitles

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/media/vad"
)

const (
	// audioReads is how many segments of a video's audio are read at
	// once, so that a cloud drive's latency is waited for once for two.
	audioReads = 2
	// audioDoneFile marks the audio of a work folder read whole.
	audioDoneFile = "audio.done"
)

// audioSource is the audio stream of a video a transcription reads.
type audioSource struct {
	lib  core.Library
	path string
	// stream is the audio stream, from 0.
	stream int
	// name names the video in errors.
	name string
	// length is the video's, 0 when unknown.
	length time.Duration
}

// audioLength returns the length of size bytes of 16 kHz 16-bit audio.
func audioLength(size int64) time.Duration {
	return time.Duration(size) * time.Second / (vad.SampleRate * 2)
}

// audioRead is the audio of a work folder as it is read, for those
// transcribing it meanwhile.
type audioRead struct {
	mu sync.Mutex
	// changed is closed when the state changes.
	changed chan struct{}
	// size is that of the audio file, all of it joined in order; voice
	// is its probabilities of speech.
	size  int64
	voice voice
	done  bool
	err   error
}

func newAudioRead() *audioRead { return &audioRead{changed: make(chan struct{})} }

// update changes the state and wakes those waiting for it.
func (a *audioRead) update(f func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f()
	close(a.changed)
	a.changed = make(chan struct{})
}

// fail ends the reading with an error.
func (a *audioRead) fail(err error) { a.update(func() { a.err = err }) }

// wait returns the audio read once it reaches until or all of it is read:
// its probabilities of speech, its length and whether it is all; an error
// when reading it failed.
func (a *audioRead) wait(ctx context.Context, until time.Duration) (voice, time.Duration, bool, error) {
	for {
		a.mu.Lock()
		v, length, done, err, changed := a.voice, audioLength(a.size), a.done, a.err, a.changed
		a.mu.Unlock()
		switch {
		case err != nil:
			return nil, 0, false, err
		case done || length >= until:
			return v, length, done, nil
		}
		select {
		case <-ctx.Done():
			return nil, 0, false, ctx.Err()
		case <-changed:
		}
	}
}

// detectSpeech returns the probabilities of speech of 16 kHz 16-bit
// audio, a window at a time.
func (r *Runtime) detectSpeech(ctx context.Context, audio io.Reader) ([]float32, error) {
	if r.speechOf != nil {
		return r.speechOf(ctx, audio)
	}
	m, err := r.vad()
	if err != nil {
		return nil, err
	}
	p, err := m.Detect(ctx, audio, 0)
	if err != nil {
		return nil, fmt.Errorf("detect speech: %w", err)
	}
	return p, nil
}

// piece is where the i'th segment of the audio is read to before it is
// joined to the rest.
func (w *work) piece(i int) string { return filepath.Join(w.dir, fmt.Sprintf("audio.%04d.pcm", i)) }

// speechFile is where the probabilities of speech of the i'th segment of
// the audio are kept.
func (w *work) speechFile(i int) string {
	return filepath.Join(w.dir, fmt.Sprintf("speech.%04d.f32", i))
}

// speech returns the probabilities of speech of the i'th segment of the
// audio, kept for the attempts after this one: detected from what reads
// it when they were not kept.
func (r *Runtime) speech(ctx context.Context, w *work, i int, read func() (io.ReadCloser, error)) (voice, error) {
	name := w.speechFile(i)
	if data, err := os.ReadFile(name); err == nil && len(data)%4 == 0 {
		v := make(voice, len(data)/4)
		for k := range v {
			v[k] = math.Float32frombits(binary.LittleEndian.Uint32(data[4*k:]))
		}
		return v, nil
	}
	in, err := read()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	p, err := r.detectSpeech(ctx, in)
	if err != nil {
		return nil, err
	}
	data := make([]byte, 4*len(p))
	for k, x := range p {
		binary.LittleEndian.PutUint32(data[4*k:], math.Float32bits(x))
	}
	if err := writeAtomic(name, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	}); err != nil {
		return nil, err
	}
	return voice(p), nil
}

// resumeAudio returns what earlier attempts read of the audio into the
// work folder: the size of the audio file, whether it is all, and its
// probabilities of speech. A segment whose joining was cut short is cut
// off again, to be joined anew.
func (r *Runtime) resumeAudio(ctx context.Context, w *work) (int64, bool, voice, error) {
	file := filepath.Join(w.dir, audioFile)
	var size int64
	if info, err := os.Stat(file); err == nil {
		size = info.Size()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil, err
	}
	_, err := os.Stat(filepath.Join(w.dir, audioDoneFile))
	done := err == nil
	whole := size / segmentBytes
	if !done && size%segmentBytes != 0 {
		if _, err := os.Stat(w.piece(int(whole))); err == nil {
			size = whole * segmentBytes
			if err := os.Truncate(file, size); err != nil {
				return 0, false, nil, err
			}
		} else {
			// The last segment, shorter, was joined.
			done = true
			if err := markRead(w); err != nil {
				return 0, false, nil, err
			}
		}
	}
	pieces := int((size + segmentBytes - 1) / segmentBytes)
	var v voice
	for i := range pieces {
		p, err := r.speech(ctx, w, i, func() (io.ReadCloser, error) {
			f, err := os.Open(file)
			if err != nil {
				return nil, err
			}
			return struct {
				io.Reader
				io.Closer
			}{io.NewSectionReader(f, int64(i)*segmentBytes, segmentBytes), f}, nil
		})
		if err != nil {
			return 0, false, nil, err
		}
		v = append(v, p...)
	}
	return size, done, v, nil
}

// markRead marks the audio of a work folder read whole.
func markRead(w *work) error {
	return writeAtomic(filepath.Join(w.dir, audioDoneFile), func(*os.File) error { return nil })
}

// readAudio reads the audio of src into the work folder, segment by
// segment, audioReads of them at once, joining them to the audio file in
// turn with their probabilities of speech, and telling a and done how far
// it is. It resumes with what earlier attempts read; a read that fails is
// tried again, then fails the attempt, whose retry resumes with it.
func (r *Runtime) readAudio(ctx context.Context, src audioSource, w *work, a *audioRead, done func(n int)) error {
	err := r.readPieces(ctx, src, w, a, done)
	if err != nil {
		a.fail(err)
	}
	return err
}

func (r *Runtime) readPieces(ctx context.Context, src audioSource, w *work, a *audioRead, done func(n int)) error {
	size, finished, v, err := r.resumeAudio(ctx, w)
	if err != nil {
		return fmt.Errorf("resume reading the audio of %s: %w", src.name, err)
	}
	if finished && size == 0 {
		return fmt.Errorf("%w: %s has no audio", ErrUnavailable, src.name)
	}
	a.update(func() { a.size, a.done, a.voice = size, finished, v })
	pieces := int((size + segmentBytes - 1) / segmentBytes)
	done(pieces)
	if finished {
		return nil
	}
	input, closeInput, _, err := r.audioInput(ctx, src.lib, src.path)
	if err != nil {
		return fmt.Errorf("read the audio of %s: %w", src.name, err)
	}
	defer closeInput()

	type read struct {
		i    int
		size int64
		err  error
		done chan struct{}
	}
	rctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()
	var reading []*read
	next := pieces
	expected := segments(src.length)
	for {
		// Read ahead, but past the end the video's length tells only once
		// what is read before it says there is more.
		for len(reading) < audioReads && (len(reading) == 0 || expected == 0 || next < expected) {
			rd := &read{i: next, done: make(chan struct{})}
			next++
			reading = append(reading, rd)
			wg.Go(func() {
				defer close(rd.done)
				rd.size, rd.err = r.readPiece(rctx, input, src.stream, rd.i, w.piece(rd.i), leastBytes(src.length, rd.i))
			})
		}
		rd := reading[0]
		reading = reading[1:]
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-rd.done:
		}
		if rd.err != nil {
			return fmt.Errorf("read the audio of %s from %s: %w", src.name, time.Duration(rd.i)*segmentLength, rd.err)
		}
		p, err := r.speech(ctx, w, rd.i, func() (io.ReadCloser, error) { return os.Open(w.piece(rd.i)) })
		if err != nil {
			return fmt.Errorf("the speech of %s from %s: %w", src.name, time.Duration(rd.i)*segmentLength, err)
		}
		if err := join(w, rd.i); err != nil {
			return fmt.Errorf("join the audio of %s: %w", src.name, err)
		}
		last := rd.size < segmentBytes
		if last {
			if err := markRead(w); err != nil {
				return err
			}
		}
		a.update(func() {
			a.size = int64(rd.i)*segmentBytes + rd.size
			a.voice = append(a.voice, p...)
			a.done = last
		})
		done(rd.i + 1)
		if !last {
			continue
		}
		cancel()
		wg.Wait()
		// Segments read past the end are of nothing.
		for _, rd := range reading {
			_ = os.Remove(w.piece(rd.i))
			_ = os.Remove(w.speechFile(rd.i))
		}
		if rd.i == 0 && rd.size == 0 {
			return fmt.Errorf("%w: %s has no audio", ErrUnavailable, src.name)
		}
		return nil
	}
}

// errAudioEnds tells that a segment read short is the end of the audio.
var errAudioEnds = errors.New("the audio ends")

// shortRead returns an error when the segment read to name is shorter
// than least, or errAudioEnds when the try before read it as long, short
// holding the size of the last short read.
func shortRead(name string, least int64, short *int64) error {
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	size := info.Size()
	if size >= least {
		return nil
	}
	if size == *short {
		return errAudioEnds
	}
	*short = size
	return fmt.Errorf("read %s of the segment, short of the %s the video's length asks for", audioLength(size), audioLength(least))
}

// join appends the i'th segment read to the audio file, cut back first
// to the segments before it, then removes it.
func join(w *work, i int) error {
	name := w.piece(i)
	in, err := os.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := os.OpenFile(filepath.Join(w.dir, audioFile), os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	err = f.Truncate(int64(i) * segmentBytes)
	if err == nil {
		_, err = f.Seek(int64(i)*segmentBytes, io.SeekStart)
	}
	if err == nil {
		_, err = io.Copy(f, in)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Remove(name)
}

// leastBytes returns the least size of the i'th segment of the audio of
// a video length long, short of its end by up to shortSlack, as the audio
// stream may end a little before the video; 0 when the length is unknown.
func leastBytes(length time.Duration, i int) int64 {
	left := length - time.Duration(i)*segmentLength - shortSlack
	if length <= 0 || left <= 0 {
		return 0
	}
	return min(segmentBytes, int64(left/time.Second)*vad.SampleRate*2)
}

// readPiece extracts the i'th segment of an audio stream of input to seg
// unless an earlier attempt did, trying again after a failure, and
// returns its size: segmentBytes, or less for the last. A segment shorter
// than least, as a read of a cloud drive that ends early without an error
// leaves it, is a failure too, unless two tries end it at the same place:
// then the audio stream ends there, before the video.
func (r *Runtime) readPiece(ctx context.Context, input string, stream, i int, seg string, least int64) (int64, error) {
	if info, err := os.Stat(seg); err == nil {
		if info.Size() >= least {
			return info.Size(), nil
		}
		// Read short by a version that took it for the end.
		if err := os.Remove(seg); err != nil {
			return 0, err
		}
	}
	seconds := int(segmentLength / time.Second)
	delay := cmp.Or(r.retryDelay, segmentRetryDelay)
	var err error
	short := int64(-1)
	for try := 1; ; try++ {
		tmp := seg + ".part"
		if err = r.extractSegment(ctx, input, stream, i*seconds, seconds, tmp); err == nil {
			err = trim(tmp, segmentBytes)
		}
		if err == nil {
			err = shortRead(tmp, least, &short)
			if errors.Is(err, errAudioEnds) {
				r.logger().WarnContext(ctx, "audio ends before the video", "segment", i, "at", time.Duration(i)*segmentLength+audioLength(short))
				err = nil
			}
		}
		if err == nil {
			if err = os.Rename(tmp, seg); err == nil {
				info, serr := os.Stat(seg)
				if serr != nil {
					return 0, serr
				}
				return info.Size(), nil
			}
		}
		_ = os.Remove(tmp)
		if try == segmentTries || ctx.Err() != nil {
			return 0, err
		}
		r.logger().WarnContext(ctx, "read audio segment", "segment", i, "try", try, "err", err)
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
	}
}

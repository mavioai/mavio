package vad

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"runtime"

	"golang.org/x/sync/errgroup"
)

// Detector detects speech in one stream, window by window, keeping the
// model's state between them as Silero's OnnxWrapper does.
type Detector struct {
	m     *Model
	h, c  [hidden]float32
	input [contextSize + WindowSize]float32
}

// NewDetector returns a detector at the start of a stream.
func (m *Model) NewDetector() *Detector {
	return &Detector{m: m}
}

// Reset returns the detector to the start of a stream.
func (d *Detector) Reset() {
	d.h, d.c = [hidden]float32{}, [hidden]float32{}
	clear(d.input[:contextSize])
}

// Process returns the probability that the next window of the stream,
// WindowSize samples from -1 to 1, holds speech.
func (d *Detector) Process(window []float32) (float32, error) {
	if len(window) != WindowSize {
		return 0, fmt.Errorf("window of %d samples, want %d", len(window), WindowSize)
	}
	copy(d.input[contextSize:], window)
	inst, err := d.m.pool.Acquire(context.Background())
	if err != nil {
		return 0, err
	}
	defer d.m.pool.Release(inst)
	var prob [1]float32
	if err := inst.VADProcessBlock(context.Background(), d.input[:], 1, &d.h, &d.c, prob[:]); err != nil {
		return 0, err
	}
	copy(d.input[:contextSize], d.input[WindowSize:])
	return prob[0], nil
}

// blockWindows is the number of windows Detect computes the features of at
// once.
const blockWindows = 1024

// Detect reads a stream of 16-bit little-endian mono samples at SampleRate,
// as ffmpeg's s16le output, and returns the probability of speech of each
// window of WindowSize samples, the last one padded with silence. The
// convolutions of a block of windows run on up to workers goroutines
// (GOMAXPROCS when 0), the LSTM after them in order.
func (m *Model) Detect(ctx context.Context, r io.Reader, workers int) ([]float32, error) {
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	br := bufio.NewReaderSize(r, 1<<16)
	// samples holds the context of the block's first window and the block.
	samples := make([]float32, contextSize+blockWindows*WindowSize)
	feats := make([]float32, blockWindows*hidden)
	probs := make([]float32, blockWindows)
	raw := make([]byte, blockWindows*WindowSize*2)
	var h, c [hidden]float32
	var out []float32
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := io.ReadFull(br, raw)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("read audio: %w", err)
		}
		if n == 0 {
			return out, nil
		}
		count := n / 2
		windows := (count + WindowSize - 1) / WindowSize
		block := samples[contextSize:]
		for i := range count {
			block[i] = float32(int16(binary.LittleEndian.Uint16(raw[2*i:]))) / 32768
		}
		clear(block[count : windows*WindowSize])

		if workers == 1 || windows <= 16 {
			inst, err := m.pool.Acquire(ctx)
			if err != nil {
				return nil, err
			}
			err = inst.VADProcessBlock(ctx, samples[:contextSize+windows*WindowSize], windows, &h, &c, probs[:windows])
			m.pool.Release(inst)
			if err != nil {
				return nil, err
			}
		} else {
			g, gctx := errgroup.WithContext(ctx)
			per := (windows + workers - 1) / workers
			for w := range workers {
				lo, hi := w*per, min((w+1)*per, windows)
				if lo >= hi {
					break
				}
				g.Go(func() error {
					inst, err := m.pool.Acquire(gctx)
					if err != nil {
						return err
					}
					defer m.pool.Release(inst)
					nWin := hi - lo
					return inst.VADFeaturesBatch(
						gctx,
						samples[lo*WindowSize:contextSize+hi*WindowSize],
						nWin,
						feats[lo*hidden:hi*hidden],
					)
				})
			}
			if err := g.Wait(); err != nil {
				return nil, err
			}
			inst, err := m.pool.Acquire(ctx)
			if err != nil {
				return nil, err
			}
			err = inst.VADStepBatch(ctx, feats[:windows*hidden], windows, &h, &c, probs[:windows])
			m.pool.Release(inst)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, probs[:windows]...)
		if count < blockWindows*WindowSize {
			return out, nil
		}
		copy(samples[:contextSize], samples[len(samples)-contextSize:])
	}
}

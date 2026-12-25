package vad

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/mavioai/mavio/libs/media/internal/dspwasm"
)

// ModelSource is the ONNX file the embedded weights were read from.
const ModelSource = "https://github.com/snakers4/silero-vad/raw/1e261b036686cd0017d500ee96acd1c4ba572a9d/src/silero_vad/data/silero_vad_16k_op15.onnx " +
	"(sha256 7ed98ddbad84ccac4cd0aeb3099049280713df825c610a8ed34543318f1b2c49)"

//go:embed weights.bin
var weights []byte

const (
	// SampleRate is the sample rate the model takes.
	SampleRate = 16000
	// WindowSize is the number of samples of one window.
	WindowSize = 512
	// contextSize is the number of samples before a window the model also
	// reads.
	contextSize = 64

	nFFT   = 256
	bins   = nFFT/2 + 1 // 129
	hidden = 128
)

// Model holds the weights of Silero VAD's 16 kHz model. It is read-only and
// may be shared by any number of detectors.
type Model struct {
	pool *dspwasm.Pool
}

// expected lists the tensors of the weights with their dimensions.
var expected = []struct {
	name string
	dims []uint32
}{
	{"model.stft.forward_basis_buffer", []uint32{2 * bins, 1, nFFT}},
	{"model.encoder.0.reparam_conv.weight", []uint32{128, bins, 3}},
	{"model.encoder.0.reparam_conv.bias", []uint32{128}},
	{"model.encoder.1.reparam_conv.weight", []uint32{64, 128, 3}},
	{"model.encoder.1.reparam_conv.bias", []uint32{64}},
	{"model.encoder.2.reparam_conv.weight", []uint32{64, 64, 3}},
	{"model.encoder.2.reparam_conv.bias", []uint32{64}},
	{"model.encoder.3.reparam_conv.weight", []uint32{128, 64, 3}},
	{"model.encoder.3.reparam_conv.bias", []uint32{128}},
	{"model.decoder.rnn.weight_ih", []uint32{4 * hidden, hidden}},
	{"model.decoder.rnn.weight_hh", []uint32{4 * hidden, hidden}},
	{"model.decoder.rnn.bias_ih", []uint32{4 * hidden}},
	{"model.decoder.rnn.bias_hh", []uint32{4 * hidden}},
	{"model.decoder.decoder.2.weight", []uint32{1, hidden, 1}},
	{"model.decoder.decoder.2.bias", []uint32{1}},
}

// NewModel reads the embedded weights and prepares a SIMD128 WASM pool.
func NewModel() (*Model, error) {
	if _, err := parseWeights(weights); err != nil {
		return nil, fmt.Errorf("vad weights: %w", err)
	}
	return &Model{pool: dspwasm.NewPool(weights)}, nil
}

// parseWeights reads the tensors silerogen writes, checking them against
// expected.
func parseWeights(b []byte) ([][]float32, error) {
	le := binary.LittleEndian
	if len(b) < 8 || string(b[:4]) != "SVAD" {
		return nil, errors.New("not Silero VAD weights")
	}
	n := int(le.Uint32(b[4:]))
	if n != len(expected) {
		return nil, fmt.Errorf("%d tensors, want %d", n, len(expected))
	}
	b = b[8:]
	out := make([][]float32, n)
	short := errors.New("truncated")
	for i := range n {
		if len(b) < 2 {
			return nil, short
		}
		l := int(le.Uint16(b))
		if len(b) < 3+l {
			return nil, short
		}
		name := string(b[2 : 2+l])
		nd := int(b[2+l])
		b = b[3+l:]
		if len(b) < 4*nd {
			return nil, short
		}
		dims := make([]uint32, nd)
		size := 1
		for j := range dims {
			dims[j] = le.Uint32(b[4*j:])
			size *= int(dims[j])
		}
		b = b[4*nd:]
		if name != expected[i].name || !slices.Equal(dims, expected[i].dims) {
			return nil, fmt.Errorf("tensor %d is %s %v, want %s %v", i, name, dims, expected[i].name, expected[i].dims)
		}
		if len(b) < 4*size {
			return nil, short
		}
		v := make([]float32, size)
		for j := range v {
			v[j] = math.Float32frombits(le.Uint32(b[4*j:]))
		}
		out[i] = v
		b = b[4*size:]
	}
	if len(b) != 0 {
		return nil, errors.New("trailing data")
	}
	return out, nil
}

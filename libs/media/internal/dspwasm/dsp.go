package dspwasm

import (
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sync"
	"unsafe"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

//go:embed dsp.wasm
var wasmBytes []byte

type engine struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
}

var getEngine = sync.OnceValues(func() (*engine, error) {
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("dspwasm: compile module: %w", err)
	}
	return &engine{runtime: rt, compiled: compiled}, nil
})

// Pool manages reusable wazero module instances safe for concurrent use.
type Pool struct {
	mu      sync.Mutex
	free    []*Instance
	weights []byte
}

// NewPool creates a pool of DSP WASM instances. If vadWeights is non-empty,
// each newly instantiated module loads those weights once before being handed out.
func NewPool(vadWeights []byte) *Pool {
	return &Pool{weights: vadWeights}
}

// Acquire borrows an instance from the pool or creates a new one.
func (p *Pool) Acquire(ctx context.Context) (*Instance, error) {
	p.mu.Lock()
	if n := len(p.free); n > 0 {
		inst := p.free[n-1]
		p.free = p.free[:n-1]
		p.mu.Unlock()
		return inst, nil
	}
	weights := p.weights
	p.mu.Unlock()

	inst, err := newInstance(ctx)
	if err != nil {
		return nil, err
	}
	if len(weights) > 0 {
		if err := inst.LoadVADWeights(ctx, weights); err != nil {
			_ = inst.Close(ctx)
			return nil, err
		}
	}
	return inst, nil
}

// Release returns an instance to the pool.
func (p *Pool) Release(inst *Instance) {
	if inst == nil {
		return
	}
	p.mu.Lock()
	p.free = append(p.free, inst)
	p.mu.Unlock()
}

// Instance is a single non-thread-safe wazero module instance with reusable
// linear-memory buffers.
type Instance struct {
	mod api.Module

	fnAlloc        api.Function
	fnDealloc      api.Function
	fnVADLoad      api.Function
	fnVADFeatBatch api.Function
	fnVADStepBatch api.Function
	fnVADProcBlock api.Function
	fnSubBest      api.Function
	fnSubFull      api.Function
	fnAudioAnalyze api.Function
	fnAudioInit    api.Function
	fnAudioPush    api.Function
	fnAudioFinish  api.Function

	// Reusable scratch allocations inside linear memory.
	bufSamples wasmBuf
	bufFeats   wasmBuf
	bufH       wasmBuf
	bufC       wasmBuf
	bufProbs   wasmBuf
	bufRef     wasmBuf
	bufSub     wasmBuf
	bufOut     wasmBuf
	bufScalar  wasmBuf
}

type wasmBuf struct {
	ptr uint32
	cap uint32
}

func (inst *Instance) ensure(ctx context.Context, b *wasmBuf, need uint32) (uint32, error) {
	if need == 0 {
		return 0, nil
	}
	if b.cap >= need {
		return b.ptr, nil
	}
	if b.cap > 0 {
		if _, err := inst.fnDealloc.Call(ctx, uint64(b.ptr), uint64(b.cap)); err != nil {
			return 0, err
		}
		b.ptr, b.cap = 0, 0
	}
	// Round up to avoid frequent reallocations.
	allocSize := max(need, 4096)
	res, err := inst.fnAlloc.Call(ctx, uint64(allocSize))
	if err != nil {
		return 0, err
	}
	ptr := uint32(res[0])
	if ptr == 0 {
		return 0, errors.New("dspwasm: allocation failed")
	}
	b.ptr, b.cap = ptr, allocSize
	return ptr, nil
}

func newInstance(ctx context.Context) (*Instance, error) {
	eng, err := getEngine()
	if err != nil {
		return nil, err
	}
	mod, err := eng.runtime.InstantiateModule(ctx, eng.compiled, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, fmt.Errorf("dspwasm: instantiate: %w", err)
	}
	inst := &Instance{
		mod:            mod,
		fnAlloc:        mod.ExportedFunction("dsp_alloc"),
		fnDealloc:      mod.ExportedFunction("dsp_dealloc"),
		fnVADLoad:      mod.ExportedFunction("vad_load"),
		fnVADFeatBatch: mod.ExportedFunction("vad_features_batch"),
		fnVADStepBatch: mod.ExportedFunction("vad_step_batch"),
		fnVADProcBlock: mod.ExportedFunction("vad_process_block"),
		fnSubBest:      mod.ExportedFunction("subsync_correlate_best"),
		fnSubFull:      mod.ExportedFunction("subsync_correlate_full"),
		fnAudioAnalyze: mod.ExportedFunction("audio_analyze_pcm"),
		fnAudioInit:    mod.ExportedFunction("audio_analyze_init"),
		fnAudioPush:    mod.ExportedFunction("audio_analyze_push"),
		fnAudioFinish:  mod.ExportedFunction("audio_analyze_finish"),
	}
	return inst, nil
}

// Close releases the underlying wazero module instance.
func (inst *Instance) Close(ctx context.Context) error {
	return inst.mod.Close(ctx)
}

// LoadVADWeights loads Silero VAD binary weights into this instance.
func (inst *Instance) LoadVADWeights(ctx context.Context, weights []byte) error {
	if len(weights) == 0 {
		return errors.New("dspwasm: empty VAD weights")
	}
	res, err := inst.fnAlloc.Call(ctx, uint64(len(weights)))
	if err != nil {
		return err
	}
	ptr := uint32(res[0])
	if ptr == 0 {
		return errors.New("dspwasm: weights allocation failed")
	}
	defer func() {
		_, _ = inst.fnDealloc.Call(ctx, uint64(ptr), uint64(len(weights)))
	}()
	if !inst.mod.Memory().Write(ptr, weights) {
		return errors.New("dspwasm: write weights out of range")
	}
	rc, err := inst.fnVADLoad.Call(ctx, uint64(ptr), uint64(len(weights)))
	if err != nil {
		return err
	}
	if int32(rc[0]) != 0 {
		return errors.New("dspwasm: invalid VAD weights")
	}
	return nil
}

// VADFeaturesBatch computes encoder features for numWindows windows.
// samples must have length 64 + numWindows*512; featsOut must have length numWindows*128.
func (inst *Instance) VADFeaturesBatch(ctx context.Context, samples []float32, numWindows int, featsOut []float32) error {
	if numWindows == 0 {
		return nil
	}
	sBytes := uint32(len(samples) * 4)
	fBytes := uint32(numWindows * 128 * 4)
	sPtr, err := inst.ensure(ctx, &inst.bufSamples, sBytes)
	if err != nil {
		return err
	}
	fPtr, err := inst.ensure(ctx, &inst.bufFeats, fBytes)
	if err != nil {
		return err
	}
	mem := inst.mod.Memory()
	if !mem.Write(sPtr, float32ToBytes(samples)) {
		return errors.New("dspwasm: write samples failed")
	}
	rc, err := inst.fnVADFeatBatch.Call(ctx, uint64(sPtr), uint64(numWindows), uint64(fPtr))
	if err != nil {
		return err
	}
	if int32(rc[0]) != 0 {
		return fmt.Errorf("dspwasm: vad_features_batch failed (%d)", int32(rc[0]))
	}
	raw, ok := mem.Read(fPtr, fBytes)
	if !ok {
		return errors.New("dspwasm: read feats failed")
	}
	copy(float32ToBytes(featsOut[:numWindows*128]), raw)
	return nil
}

// VADStepBatch runs the sequential LSTM + decoder over numWindows feature vectors.
func (inst *Instance) VADStepBatch(ctx context.Context, feats []float32, numWindows int, h, c *[128]float32, probsOut []float32) error {
	if numWindows == 0 {
		return nil
	}
	fBytes := uint32(numWindows * 128 * 4)
	pBytes := uint32(numWindows * 4)
	const stateBytes = 128 * 4

	fPtr, err := inst.ensure(ctx, &inst.bufFeats, fBytes)
	if err != nil {
		return err
	}
	hPtr, err := inst.ensure(ctx, &inst.bufH, stateBytes)
	if err != nil {
		return err
	}
	cPtr, err := inst.ensure(ctx, &inst.bufC, stateBytes)
	if err != nil {
		return err
	}
	pPtr, err := inst.ensure(ctx, &inst.bufProbs, pBytes)
	if err != nil {
		return err
	}
	mem := inst.mod.Memory()
	if !mem.Write(fPtr, float32ToBytes(feats[:numWindows*128])) ||
		!mem.Write(hPtr, float32ToBytes(h[:])) ||
		!mem.Write(cPtr, float32ToBytes(c[:])) {
		return errors.New("dspwasm: write step inputs failed")
	}
	rc, err := inst.fnVADStepBatch.Call(ctx, uint64(fPtr), uint64(numWindows), uint64(hPtr), uint64(cPtr), uint64(pPtr))
	if err != nil {
		return err
	}
	if int32(rc[0]) != 0 {
		return fmt.Errorf("dspwasm: vad_step_batch failed (%d)", int32(rc[0]))
	}
	hRaw, ok1 := mem.Read(hPtr, stateBytes)
	cRaw, ok2 := mem.Read(cPtr, stateBytes)
	pRaw, ok3 := mem.Read(pPtr, pBytes)
	if !ok1 || !ok2 || !ok3 {
		return errors.New("dspwasm: read step outputs failed")
	}
	copy(float32ToBytes(h[:]), hRaw)
	copy(float32ToBytes(c[:]), cRaw)
	copy(float32ToBytes(probsOut[:numWindows]), pRaw)
	return nil
}

// VADProcessBlock runs encoder + LSTM + decoder for numWindows consecutive windows.
func (inst *Instance) VADProcessBlock(ctx context.Context, samples []float32, numWindows int, h, c *[128]float32, probsOut []float32) error {
	if numWindows == 0 {
		return nil
	}
	sBytes := uint32(len(samples) * 4)
	pBytes := uint32(numWindows * 4)
	const stateBytes = 128 * 4

	sPtr, err := inst.ensure(ctx, &inst.bufSamples, sBytes)
	if err != nil {
		return err
	}
	hPtr, err := inst.ensure(ctx, &inst.bufH, stateBytes)
	if err != nil {
		return err
	}
	cPtr, err := inst.ensure(ctx, &inst.bufC, stateBytes)
	if err != nil {
		return err
	}
	pPtr, err := inst.ensure(ctx, &inst.bufProbs, pBytes)
	if err != nil {
		return err
	}
	mem := inst.mod.Memory()
	if !mem.Write(sPtr, float32ToBytes(samples)) ||
		!mem.Write(hPtr, float32ToBytes(h[:])) ||
		!mem.Write(cPtr, float32ToBytes(c[:])) {
		return errors.New("dspwasm: write block inputs failed")
	}
	rc, err := inst.fnVADProcBlock.Call(ctx, uint64(sPtr), uint64(numWindows), uint64(hPtr), uint64(cPtr), uint64(pPtr))
	if err != nil {
		return err
	}
	if int32(rc[0]) != 0 {
		return fmt.Errorf("dspwasm: vad_process_block failed (%d)", int32(rc[0]))
	}
	hRaw, ok1 := mem.Read(hPtr, stateBytes)
	cRaw, ok2 := mem.Read(cPtr, stateBytes)
	pRaw, ok3 := mem.Read(pPtr, pBytes)
	if !ok1 || !ok2 || !ok3 {
		return errors.New("dspwasm: read block outputs failed")
	}
	copy(float32ToBytes(h[:]), hRaw)
	copy(float32ToBytes(c[:]), cRaw)
	copy(float32ToBytes(probsOut[:numWindows]), pRaw)
	return nil
}

// CorrelateBest computes the best subtitle alignment offset and score using
// cached reference real-FFT inside the WASM instance.
func (inst *Instance) CorrelateBest(ctx context.Context, refID uint64, ref, sub []float32, maxOffset int) (offset int, score float64, ok bool, err error) {
	if len(ref) == 0 || len(sub) == 0 {
		return 0, 0, false, nil
	}
	refPtr, err := inst.ensure(ctx, &inst.bufRef, uint32(len(ref)*4))
	if err != nil {
		return 0, 0, false, err
	}
	subPtr, err := inst.ensure(ctx, &inst.bufSub, uint32(len(sub)*4))
	if err != nil {
		return 0, 0, false, err
	}
	scalarPtr, err := inst.ensure(ctx, &inst.bufScalar, 16)
	if err != nil {
		return 0, 0, false, err
	}
	mem := inst.mod.Memory()
	if !mem.Write(refPtr, float32ToBytes(ref)) || !mem.Write(subPtr, float32ToBytes(sub)) {
		return 0, 0, false, errors.New("dspwasm: write speech failed")
	}
	rc, err := inst.fnSubBest.Call(
		ctx,
		uint64(refPtr), uint64(len(ref)),
		uint64(subPtr), uint64(len(sub)),
		uint64(uint32(int32(maxOffset))),
		refID,
		uint64(scalarPtr),
		uint64(scalarPtr+8),
	)
	if err != nil {
		return 0, 0, false, err
	}
	code := int32(rc[0])
	if code < 0 {
		return 0, 0, false, fmt.Errorf("dspwasm: subsync_correlate_best failed (%d)", code)
	}
	if code == 0 {
		return 0, 0, false, nil
	}
	raw, okRead := mem.Read(scalarPtr, 16)
	if !okRead {
		return 0, 0, false, errors.New("dspwasm: read correlate result failed")
	}
	off := int(int32(binary.LittleEndian.Uint32(raw[0:4])))
	sc := math.Float64frombits(binary.LittleEndian.Uint64(raw[8:16]))
	return off, sc, true, nil
}

// CorrelateFull computes the full circular cross-correlation array of ref and sub.
func (inst *Instance) CorrelateFull(ctx context.Context, ref, sub []float32) ([]float64, error) {
	if len(ref) == 0 || len(sub) == 0 {
		return nil, nil
	}
	n := 2
	for n < len(ref)+len(sub)-1 {
		n <<= 1
	}
	refPtr, err := inst.ensure(ctx, &inst.bufRef, uint32(len(ref)*4))
	if err != nil {
		return nil, err
	}
	subPtr, err := inst.ensure(ctx, &inst.bufSub, uint32(len(sub)*4))
	if err != nil {
		return nil, err
	}
	outBytes := uint32(n * 8)
	outPtr, err := inst.ensure(ctx, &inst.bufOut, outBytes)
	if err != nil {
		return nil, err
	}
	mem := inst.mod.Memory()
	if !mem.Write(refPtr, float32ToBytes(ref)) || !mem.Write(subPtr, float32ToBytes(sub)) {
		return nil, errors.New("dspwasm: write speech failed")
	}
	rc, err := inst.fnSubFull.Call(
		ctx,
		uint64(refPtr), uint64(len(ref)),
		uint64(subPtr), uint64(len(sub)),
		uint64(outPtr), uint64(n),
	)
	if err != nil {
		return nil, err
	}
	gotN := int(int32(rc[0]))
	if gotN <= 0 {
		return nil, fmt.Errorf("dspwasm: subsync_correlate_full failed (%d)", gotN)
	}
	raw, ok := mem.Read(outPtr, uint32(gotN*8))
	if !ok {
		return nil, errors.New("dspwasm: read correlate_full failed")
	}
	out := make([]float64, gotN)
	for i := range out {
		out[i] = math.Float64frombits(binary.LittleEndian.Uint64(raw[8*i:]))
	}
	return out, nil
}

// AudioAnalysisRaw mirrors the #[repr(C)] AudioAnalysisOutput in Rust dspwasm.
type AudioAnalysisRaw struct {
	LoudnessLUFS     float64
	TruePeakDBTP     float64
	FadeInMS         int64
	FadeOutMS        int64
	BPM              float64
	BPMConfidence    float64
	Energy           float64
	Danceability     float64
	Valence          float64
	Acousticness     float64
	KeyIndex         int32
	IsMajor          int32
	KeyConfidence    float64
	DurationMS       int64
	FingerprintCount uint32
	WaveformPeaks    [128]uint8
	Fingerprint      [64]uint32
}

// AudioAnalyzeStart initializes a streaming audio analysis session on this
// WASM instance. Push PCM chunks via AudioAnalyzePush and finish with
// AudioAnalyzeFinish.
func (inst *Instance) AudioAnalyzeStart(ctx context.Context, channels, sampleRate int) error {
	if channels <= 0 || sampleRate <= 0 {
		return errors.New("dspwasm: invalid PCM parameters")
	}
	rc, err := inst.fnAudioInit.Call(ctx, uint64(channels), uint64(sampleRate))
	if err != nil {
		return err
	}
	if int32(rc[0]) != 0 {
		return fmt.Errorf("dspwasm: audio_analyze_init failed (%d)", int32(rc[0]))
	}
	return nil
}

// AudioAnalyzePush feeds a chunk of interleaved float32 PCM samples into the
// active streaming audio analysis session.
func (inst *Instance) AudioAnalyzePush(ctx context.Context, samples []float32) error {
	if len(samples) == 0 {
		return nil
	}
	sBytes := uint32(len(samples) * 4)
	sPtr, err := inst.ensure(ctx, &inst.bufSamples, sBytes)
	if err != nil {
		return err
	}
	if !inst.mod.Memory().Write(sPtr, float32ToBytes(samples)) {
		return errors.New("dspwasm: write PCM chunk failed")
	}
	rc, err := inst.fnAudioPush.Call(ctx, uint64(sPtr), uint64(len(samples)))
	if err != nil {
		return err
	}
	if int32(rc[0]) != 0 {
		return fmt.Errorf("dspwasm: audio_analyze_push failed (%d)", int32(rc[0]))
	}
	return nil
}

// AudioAnalyzeFinish completes the active streaming audio analysis session and
// returns the computed acoustic profile.
func (inst *Instance) AudioAnalyzeFinish(ctx context.Context) (AudioAnalysisRaw, error) {
	var out AudioAnalysisRaw
	const structSize = 112 + 128 + 256 // 496 bytes
	oPtr, err := inst.ensure(ctx, &inst.bufOut, structSize)
	if err != nil {
		return out, err
	}
	rc, err := inst.fnAudioFinish.Call(ctx, uint64(oPtr))
	if err != nil {
		return out, err
	}
	if int32(rc[0]) != 0 {
		return out, fmt.Errorf("dspwasm: audio_analyze_finish failed (%d)", int32(rc[0]))
	}
	raw, ok := inst.mod.Memory().Read(oPtr, structSize)
	if !ok {
		return out, errors.New("dspwasm: read analysis result failed")
	}
	return decodeAudioAnalysisRaw(raw), nil
}

// AudioAnalyzePCM runs in-core audio DSP analysis on interleaved float32 PCM
// samples using fixed-size streaming chunks so WASM linear memory stays small.
func (inst *Instance) AudioAnalyzePCM(ctx context.Context, samples []float32, channels, sampleRate int) (AudioAnalysisRaw, error) {
	var out AudioAnalysisRaw
	if len(samples) == 0 || channels <= 0 || sampleRate <= 0 {
		return out, errors.New("dspwasm: invalid PCM parameters")
	}
	if err := inst.AudioAnalyzeStart(ctx, channels, sampleRate); err != nil {
		return out, err
	}
	// Stream in 16,384-sample (~64 KiB) frame-aligned chunks to cap WASM buffer growth.
	chunkSamples := (16384 / channels) * channels
	if chunkSamples <= 0 {
		chunkSamples = channels
	}
	for start := 0; start < len(samples); start += chunkSamples {
		end := min(start+chunkSamples, len(samples))
		if err := inst.AudioAnalyzePush(ctx, samples[start:end]); err != nil {
			return out, err
		}
	}
	return inst.AudioAnalyzeFinish(ctx)
}

func decodeAudioAnalysisRaw(raw []byte) AudioAnalysisRaw {
	var out AudioAnalysisRaw
	f64 := func(off int) float64 { return math.Float64frombits(binary.LittleEndian.Uint64(raw[off:])) }
	i64 := func(off int) int64 { return int64(binary.LittleEndian.Uint64(raw[off:])) }
	i32 := func(off int) int32 { return int32(binary.LittleEndian.Uint32(raw[off:])) }

	out.LoudnessLUFS = f64(0)
	out.TruePeakDBTP = f64(8)
	out.FadeInMS = i64(16)
	out.FadeOutMS = i64(24)
	out.BPM = f64(32)
	out.BPMConfidence = f64(40)
	out.Energy = f64(48)
	out.Danceability = f64(56)
	out.Valence = f64(64)
	out.Acousticness = f64(72)
	out.KeyIndex = i32(80)
	out.IsMajor = i32(84)
	out.KeyConfidence = f64(88)
	out.DurationMS = i64(96)
	out.FingerprintCount = binary.LittleEndian.Uint32(raw[104:108])
	copy(out.WaveformPeaks[:], raw[112:112+128])
	for i := range out.Fingerprint {
		out.Fingerprint[i] = binary.LittleEndian.Uint32(raw[240+4*i:])
	}
	return out
}

// float32ToBytes reinterprets a little-endian float32 slice as bytes with zero copy.
func float32ToBytes(s []float32) []byte {
	if len(s) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), len(s)*4)
}

// Zero-CGO ONNX Runtime C API wrapper via purego for photo-analysis models
// (InsightFace SCRFD/ArcFace, SigLIP2/CLIP image & text encoders, PP-OCRv5).

package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	ortAPIVersion            uint32 = 17
	ortLoggingLevelWarning   int32  = 2
	ortEnableAll             int32  = 99
	ortArenaAllocator        int32  = 0
	ortMemTypeDefault        int32  = 0
	onnxTensorElementFloat32 int32  = 1
	onnxTensorElementInt32   int32  = 6
	onnxTensorElementInt64   int32  = 7

	coremlFlagEnableOnSubgraph uint32 = 0x002
	coremlFlagCreateMLProgram  uint32 = 0x010
)

const (
	idxGetErrorMessage               = 2
	idxCreateEnv                     = 3
	idxCreateSession                 = 7
	idxRun                           = 9
	idxCreateSessionOptions          = 10
	idxSetSessionGraphOptLevel       = 23
	idxSetIntraOpNumThreads          = 24
	idxSessionGetInputCount          = 30
	idxSessionGetOutputCount         = 31
	idxSessionGetInputName           = 36
	idxSessionGetOutputName          = 37
	idxCreateTensorWithData          = 49
	idxGetTensorMutableData          = 51
	idxGetDimensionsCount            = 61
	idxGetDimensions                 = 62
	idxGetTensorTypeAndShape         = 65
	idxCreateCpuMemoryInfo           = 69
	idxAllocatorFree                 = 76
	idxGetAllocatorWithDefaultOpts   = 78
	idxReleaseEnv                    = 92
	idxReleaseStatus                 = 93
	idxReleaseMemoryInfo             = 94
	idxReleaseSession                = 95
	idxReleaseValue                  = 96
	idxReleaseTensorTypeAndShapeInfo = 99
	idxReleaseSessionOptions         = 100
)

type ortAPI struct {
	getErrorMessage               func(status uintptr) uintptr
	createEnv                     func(level int32, logID *byte, out *uintptr) uintptr
	createSession                 func(env uintptr, modelPath uintptr, opts uintptr, out *uintptr) uintptr
	run                           func(sess uintptr, runOpts uintptr, inputNames **byte, inputs *uintptr, inputLen uintptr, outputNames **byte, outputLen uintptr, outputs *uintptr) uintptr
	createSessionOptions          func(out *uintptr) uintptr
	setSessionGraphOptLevel       func(opts uintptr, level int32) uintptr
	setIntraOpNumThreads          func(opts uintptr, threads int32) uintptr
	sessionGetInputCount          func(sess uintptr, out *uintptr) uintptr
	sessionGetOutputCount         func(sess uintptr, out *uintptr) uintptr
	sessionGetInputName           func(sess uintptr, index uintptr, alloc uintptr, out **byte) uintptr
	sessionGetOutputName          func(sess uintptr, index uintptr, alloc uintptr, out **byte) uintptr
	createTensorWithData          func(memInfo uintptr, data unsafe.Pointer, dataLen uintptr, shape *int64, shapeLen uintptr, elemType int32, out *uintptr) uintptr
	getTensorMutableData          func(val uintptr, out *unsafe.Pointer) uintptr
	getDimensionsCount            func(info uintptr, out *uintptr) uintptr
	getDimensions                 func(info uintptr, dims *int64, dimsLen uintptr) uintptr
	getTensorTypeAndShape         func(val uintptr, out *uintptr) uintptr
	createCpuMemoryInfo           func(allocType int32, memType int32, out *uintptr) uintptr
	allocatorFree                 func(alloc uintptr, p unsafe.Pointer) uintptr
	getAllocatorWithDefaultOpts   func(out *uintptr) uintptr
	releaseEnv                    func(env uintptr)
	releaseStatus                 func(status uintptr)
	releaseMemoryInfo             func(info uintptr)
	releaseSession                func(sess uintptr)
	releaseValue                  func(val uintptr)
	releaseTensorTypeAndShapeInfo func(info uintptr)
	releaseSessionOptions         func(opts uintptr)
	appendCoreML                  func(opts uintptr, flags uint32) uintptr

	env     uintptr
	memInfo uintptr
	alloc   uintptr
}

var (
	ortMu       sync.Mutex
	ortInstance *ortAPI
)

func ortLibFilename() string {
	switch runtime.GOOS {
	case "darwin":
		return "libonnxruntime.dylib"
	case "windows":
		return "onnxruntime.dll"
	default:
		return "libonnxruntime.so"
	}
}

func findORTLibrary(searchDirs ...string) string {
	if env := os.Getenv("ONNXRUNTIME_LIB_PATH"); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env
		}
	}
	name := ortLibFilename()
	for _, dir := range searchDirs {
		if dir == "" {
			continue
		}
		cand := filepath.Join(dir, name)
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	for _, c := range []string{
		name,
		"/opt/homebrew/lib/libonnxruntime.dylib",
		"/usr/local/lib/libonnxruntime.dylib",
		"/usr/lib/libonnxruntime.so",
		"/usr/local/lib/libonnxruntime.so",
		"/usr/lib/x86_64-linux-gnu/libonnxruntime.so",
		"/usr/lib/aarch64-linux-gnu/libonnxruntime.so",
	} {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func loadORT(searchDirs ...string) (*ortAPI, error) {
	ortMu.Lock()
	defer ortMu.Unlock()
	if ortInstance != nil {
		return ortInstance, nil
	}
	libPath := findORTLibrary(searchDirs...)
	if libPath == "" {
		return nil, errors.New("libonnxruntime not found; set ONNXRUNTIME_LIB_PATH or place library in model_dir")
	}
	handle, err := openSharedLib(libPath)
	if err != nil {
		return nil, fmt.Errorf("dlopen %s: %w", libPath, err)
	}
	var getAPIBase func() uintptr
	purego.RegisterLibFunc(&getAPIBase, handle, "OrtGetApiBase")
	basePtr := getAPIBase()
	if basePtr == 0 {
		return nil, errors.New("OrtGetApiBase returned NULL")
	}
	//nolint:govet // C struct function pointer table from purego dlopen.
	getAPIFnPtr := *(*uintptr)(unsafe.Pointer(basePtr))
	var getAPI func(version uint32) uintptr
	purego.RegisterFunc(&getAPI, getAPIFnPtr)
	apiPtr := getAPI(ortAPIVersion)
	if apiPtr == 0 {
		return nil, fmt.Errorf("OrtApiBase.GetApi(%d) returned NULL", ortAPIVersion)
	}

	slot := func(idx uintptr) uintptr {
		//nolint:govet // C struct function pointer table from purego dlopen.
		return *(*uintptr)(unsafe.Pointer(apiPtr + idx*unsafe.Sizeof(uintptr(0))))
	}

	api := &ortAPI{}
	purego.RegisterFunc(&api.getErrorMessage, slot(idxGetErrorMessage))
	purego.RegisterFunc(&api.createEnv, slot(idxCreateEnv))
	purego.RegisterFunc(&api.createSession, slot(idxCreateSession))
	purego.RegisterFunc(&api.run, slot(idxRun))
	purego.RegisterFunc(&api.createSessionOptions, slot(idxCreateSessionOptions))
	purego.RegisterFunc(&api.setSessionGraphOptLevel, slot(idxSetSessionGraphOptLevel))
	purego.RegisterFunc(&api.setIntraOpNumThreads, slot(idxSetIntraOpNumThreads))
	purego.RegisterFunc(&api.sessionGetInputCount, slot(idxSessionGetInputCount))
	purego.RegisterFunc(&api.sessionGetOutputCount, slot(idxSessionGetOutputCount))
	purego.RegisterFunc(&api.sessionGetInputName, slot(idxSessionGetInputName))
	purego.RegisterFunc(&api.sessionGetOutputName, slot(idxSessionGetOutputName))
	purego.RegisterFunc(&api.createTensorWithData, slot(idxCreateTensorWithData))
	purego.RegisterFunc(&api.getTensorMutableData, slot(idxGetTensorMutableData))
	purego.RegisterFunc(&api.getDimensionsCount, slot(idxGetDimensionsCount))
	purego.RegisterFunc(&api.getDimensions, slot(idxGetDimensions))
	purego.RegisterFunc(&api.getTensorTypeAndShape, slot(idxGetTensorTypeAndShape))
	purego.RegisterFunc(&api.createCpuMemoryInfo, slot(idxCreateCpuMemoryInfo))
	purego.RegisterFunc(&api.allocatorFree, slot(idxAllocatorFree))
	purego.RegisterFunc(&api.getAllocatorWithDefaultOpts, slot(idxGetAllocatorWithDefaultOpts))
	purego.RegisterFunc(&api.releaseEnv, slot(idxReleaseEnv))
	purego.RegisterFunc(&api.releaseStatus, slot(idxReleaseStatus))
	purego.RegisterFunc(&api.releaseMemoryInfo, slot(idxReleaseMemoryInfo))
	purego.RegisterFunc(&api.releaseSession, slot(idxReleaseSession))
	purego.RegisterFunc(&api.releaseValue, slot(idxReleaseValue))
	purego.RegisterFunc(&api.releaseTensorTypeAndShapeInfo, slot(idxReleaseTensorTypeAndShapeInfo))
	purego.RegisterFunc(&api.releaseSessionOptions, slot(idxReleaseSessionOptions))

	if runtime.GOOS == "darwin" {
		if fn, err := lookupCoreMLEP(handle); err == nil {
			api.appendCoreML = fn
		}
	}

	logID := []byte("mavio-photo\x00")
	if err := api.check(api.createEnv(ortLoggingLevelWarning, &logID[0], &api.env)); err != nil {
		return nil, fmt.Errorf("OrtCreateEnv: %w", err)
	}
	if err := api.check(api.createCpuMemoryInfo(ortArenaAllocator, ortMemTypeDefault, &api.memInfo)); err != nil {
		return nil, fmt.Errorf("OrtCreateCpuMemoryInfo: %w", err)
	}
	if err := api.check(api.getAllocatorWithDefaultOpts(&api.alloc)); err != nil {
		return nil, fmt.Errorf("OrtGetAllocatorWithDefaultOptions: %w", err)
	}
	ortInstance = api
	return api, nil
}

func (a *ortAPI) check(status uintptr) error {
	if status == 0 {
		return nil
	}
	msg := cString(a.getErrorMessage(status))
	a.releaseStatus(status)
	return errors.New(msg)
}

func cString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	var out []byte
	for i := uintptr(0); ; i++ {
		//nolint:govet // C null-terminated string from ONNX Runtime C API.
		b := *(*byte)(unsafe.Pointer(ptr + i))
		if b == 0 {
			break
		}
		out = append(out, b)
	}
	return string(out)
}

type ortSession struct {
	api         *ortAPI
	sess        uintptr
	inputName   []byte
	outputName  []byte
	inputNames  [][]byte
	outputNames [][]byte
	useInt32    bool
}

type ortTensorOut struct {
	Data  []float32
	Shape []int64
}

func newORTSession(modelPath string, useCoreML bool, searchDirs ...string) (*ortSession, error) {
	api, err := loadORT(searchDirs...)
	if err != nil {
		return nil, err
	}
	var opts uintptr
	if err := api.check(api.createSessionOptions(&opts)); err != nil {
		return nil, err
	}
	defer api.releaseSessionOptions(opts)
	_ = api.check(api.setSessionGraphOptLevel(opts, ortEnableAll))
	threads := min(max(runtime.NumCPU(), 1), 8)
	_ = api.check(api.setIntraOpNumThreads(opts, int32(threads)))

	pathArg, keep := ortPathArg(modelPath)
	var sess uintptr
	if useCoreML && api.appendCoreML != nil {
		var coremlOpts uintptr
		if err := api.check(api.createSessionOptions(&coremlOpts)); err == nil {
			_ = api.check(api.setSessionGraphOptLevel(coremlOpts, ortEnableAll))
			_ = api.check(api.setIntraOpNumThreads(coremlOpts, int32(threads)))
			if epErr := api.check(api.appendCoreML(coremlOpts, coremlFlagCreateMLProgram|coremlFlagEnableOnSubgraph)); epErr == nil {
				if cerr := api.check(api.createSession(api.env, pathArg, coremlOpts, &sess)); cerr == nil {
					slog.Info("photo-analysis: CoreML enabled", "model", filepath.Base(modelPath))
				} else {
					sess = 0
				}
			}
			api.releaseSessionOptions(coremlOpts)
		}
	}
	if sess == 0 {
		if err := api.check(api.createSession(api.env, pathArg, opts, &sess)); err != nil {
			runtime.KeepAlive(keep)
			return nil, fmt.Errorf("OrtCreateSession(%s): %w", modelPath, err)
		}
	}
	runtime.KeepAlive(keep)

	var inCount, outCount uintptr
	_ = api.check(api.sessionGetInputCount(sess, &inCount))
	_ = api.check(api.sessionGetOutputCount(sess, &outCount))
	if inCount == 0 {
		inCount = 1
	}
	if outCount == 0 {
		outCount = 1
	}
	inNames := make([][]byte, 0, inCount)
	for i := uintptr(0); i < inCount; i++ {
		var p *byte
		if err := api.check(api.sessionGetInputName(sess, i, api.alloc, &p)); err != nil {
			api.releaseSession(sess)
			return nil, err
		}
		inNames = append(inNames, append([]byte(cString(uintptr(unsafe.Pointer(p)))), 0))
		_ = api.check(api.allocatorFree(api.alloc, unsafe.Pointer(p)))
	}
	outNames := make([][]byte, 0, outCount)
	for i := uintptr(0); i < outCount; i++ {
		var p *byte
		if err := api.check(api.sessionGetOutputName(sess, i, api.alloc, &p)); err != nil {
			api.releaseSession(sess)
			return nil, err
		}
		outNames = append(outNames, append([]byte(cString(uintptr(unsafe.Pointer(p)))), 0))
		_ = api.check(api.allocatorFree(api.alloc, unsafe.Pointer(p)))
	}

	return &ortSession{
		api:         api,
		sess:        sess,
		inputName:   inNames[0],
		outputName:  outNames[0],
		inputNames:  inNames,
		outputNames: outNames,
	}, nil
}

func (s *ortSession) close() {
	if s != nil && s.sess != 0 {
		s.api.releaseSession(s.sess)
		s.sess = 0
	}
}

func (s *ortSession) runFloat32(input []float32, shape []int64) ([]float32, []int64, error) {
	if s == nil || s.sess == 0 {
		return nil, nil, errors.New("ort session closed")
	}
	var inVal uintptr
	var dataPtr unsafe.Pointer
	if len(input) > 0 {
		dataPtr = unsafe.Pointer(&input[0])
	}
	err := s.api.check(s.api.createTensorWithData(
		s.api.memInfo, dataPtr, uintptr(len(input))*4,
		&shape[0], uintptr(len(shape)), onnxTensorElementFloat32, &inVal,
	))
	runtime.KeepAlive(input)
	runtime.KeepAlive(shape)
	if err != nil {
		return nil, nil, err
	}
	defer s.api.releaseValue(inVal)

	inNames := []*byte{&s.inputName[0]}
	outNames := []*byte{&s.outputName[0]}
	var outVal uintptr
	err = s.api.check(s.api.run(s.sess, 0, &inNames[0], &inVal, 1, &outNames[0], 1, &outVal))
	runtime.KeepAlive(input)
	runtime.KeepAlive(inNames)
	runtime.KeepAlive(outNames)
	if err != nil {
		return nil, nil, err
	}
	defer s.api.releaseValue(outVal)

	var typeInfo uintptr
	if err := s.api.check(s.api.getTensorTypeAndShape(outVal, &typeInfo)); err != nil {
		return nil, nil, err
	}
	defer s.api.releaseTensorTypeAndShapeInfo(typeInfo)

	var ndims uintptr
	if err := s.api.check(s.api.getDimensionsCount(typeInfo, &ndims)); err != nil {
		return nil, nil, err
	}
	outShape := make([]int64, ndims)
	if ndims > 0 {
		if err := s.api.check(s.api.getDimensions(typeInfo, &outShape[0], ndims)); err != nil {
			return nil, nil, err
		}
	}
	total := int64(1)
	for _, d := range outShape {
		total *= d
	}
	var rawOut unsafe.Pointer
	if err := s.api.check(s.api.getTensorMutableData(outVal, &rawOut)); err != nil {
		return nil, nil, err
	}
	out := make([]float32, total)
	if total > 0 && rawOut != nil {
		copy(out, unsafe.Slice((*float32)(rawOut), total))
	}
	return out, outShape, nil
}

// runMultiOutputFloat32 executes a single float32 input tensor and returns all
// float32 output tensors (used by multi-stride detectors such as SCRFD).
func (s *ortSession) runMultiOutputFloat32(input []float32, shape []int64) ([]ortTensorOut, error) {
	if s == nil || s.sess == 0 {
		return nil, errors.New("ort session closed")
	}
	var inVal uintptr
	var dataPtr unsafe.Pointer
	if len(input) > 0 {
		dataPtr = unsafe.Pointer(&input[0])
	}
	err := s.api.check(s.api.createTensorWithData(
		s.api.memInfo, dataPtr, uintptr(len(input))*4,
		&shape[0], uintptr(len(shape)), onnxTensorElementFloat32, &inVal,
	))
	runtime.KeepAlive(input)
	runtime.KeepAlive(shape)
	if err != nil {
		return nil, err
	}
	defer s.api.releaseValue(inVal)

	inNames := []*byte{&s.inputName[0]}
	nOut := len(s.outputNames)
	outNamePtrs := make([]*byte, nOut)
	for i := range nOut {
		outNamePtrs[i] = &s.outputNames[i][0]
	}
	outVals := make([]uintptr, nOut)
	err = s.api.check(s.api.run(s.sess, 0, &inNames[0], &inVal, 1, &outNamePtrs[0], uintptr(nOut), &outVals[0]))
	runtime.KeepAlive(input)
	runtime.KeepAlive(inNames)
	runtime.KeepAlive(outNamePtrs)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, v := range outVals {
			if v != 0 {
				s.api.releaseValue(v)
			}
		}
	}()

	results := make([]ortTensorOut, nOut)
	for i, outVal := range outVals {
		var typeInfo uintptr
		if err := s.api.check(s.api.getTensorTypeAndShape(outVal, &typeInfo)); err != nil {
			return nil, err
		}
		var ndims uintptr
		err := s.api.check(s.api.getDimensionsCount(typeInfo, &ndims))
		outShape := make([]int64, ndims)
		if err == nil && ndims > 0 {
			err = s.api.check(s.api.getDimensions(typeInfo, &outShape[0], ndims))
		}
		s.api.releaseTensorTypeAndShapeInfo(typeInfo)
		if err != nil {
			return nil, err
		}
		total := int64(1)
		for _, d := range outShape {
			total *= d
		}
		var rawOut unsafe.Pointer
		if err := s.api.check(s.api.getTensorMutableData(outVal, &rawOut)); err != nil {
			return nil, err
		}
		buf := make([]float32, total)
		if total > 0 && rawOut != nil {
			copy(buf, unsafe.Slice((*float32)(rawOut), total))
		}
		results[i] = ortTensorOut{Data: buf, Shape: outShape}
	}
	return results, nil
}

// runInt64 executes a text encoder taking int64 or int32 token IDs (and optional
// attention_mask if the model has 2 inputs) and returns its float32 output. If
// the ONNX model expects int32 tokens (like OpenCLIP/MCLIP exports), it
// automatically retries with int32 and caches the dtype on the session.
func (s *ortSession) runInt64(tokenIDs []int64, attentionMask []int64, shape []int64) ([]float32, []int64, error) {
	if s.useInt32 {
		return s.runIntTokens(tokenIDs, attentionMask, shape, true)
	}
	out, outShape, err := s.runIntTokens(tokenIDs, attentionMask, shape, false)
	if err != nil && (strings.Contains(err.Error(), "int32") || strings.Contains(err.Error(), "tensor(int32)")) {
		s.useInt32 = true
		return s.runIntTokens(tokenIDs, attentionMask, shape, true)
	}
	return out, outShape, err
}

func (s *ortSession) runIntTokens(tokenIDs []int64, attentionMask []int64, shape []int64, asInt32 bool) ([]float32, []int64, error) {
	if s == nil || s.sess == 0 {
		return nil, nil, errors.New("ort session closed")
	}
	var (
		inVal0   uintptr
		err      error
		ids32    []int32
		mask32   []int32
		elemType = onnxTensorElementInt64
	)
	if asInt32 {
		elemType = onnxTensorElementInt32
		ids32 = make([]int32, len(tokenIDs))
		for i, v := range tokenIDs {
			ids32[i] = int32(v)
		}
		err = s.api.check(s.api.createTensorWithData(
			s.api.memInfo, unsafe.Pointer(&ids32[0]), uintptr(len(ids32))*4,
			&shape[0], uintptr(len(shape)), elemType, &inVal0,
		))
	} else {
		err = s.api.check(s.api.createTensorWithData(
			s.api.memInfo, unsafe.Pointer(&tokenIDs[0]), uintptr(len(tokenIDs))*8,
			&shape[0], uintptr(len(shape)), elemType, &inVal0,
		))
	}
	runtime.KeepAlive(tokenIDs)
	runtime.KeepAlive(ids32)
	runtime.KeepAlive(shape)
	if err != nil {
		return nil, nil, err
	}
	defer s.api.releaseValue(inVal0)

	inNames := []*byte{&s.inputNames[0][0]}
	inVals := []uintptr{inVal0}
	var inVal1 uintptr
	if len(s.inputNames) >= 2 && len(attentionMask) == len(tokenIDs) {
		var merr error
		if asInt32 {
			mask32 = make([]int32, len(attentionMask))
			for i, v := range attentionMask {
				mask32[i] = int32(v)
			}
			merr = s.api.check(s.api.createTensorWithData(
				s.api.memInfo, unsafe.Pointer(&mask32[0]), uintptr(len(mask32))*4,
				&shape[0], uintptr(len(shape)), elemType, &inVal1,
			))
		} else {
			merr = s.api.check(s.api.createTensorWithData(
				s.api.memInfo, unsafe.Pointer(&attentionMask[0]), uintptr(len(attentionMask))*8,
				&shape[0], uintptr(len(shape)), elemType, &inVal1,
			))
		}
		if merr == nil {
			defer s.api.releaseValue(inVal1)
			inNames = append(inNames, &s.inputNames[1][0])
			inVals = append(inVals, inVal1)
		}
	}
	outNames := []*byte{&s.outputName[0]}
	var outVal uintptr
	err = s.api.check(s.api.run(s.sess, 0, &inNames[0], &inVals[0], uintptr(len(inVals)), &outNames[0], 1, &outVal))
	runtime.KeepAlive(tokenIDs)
	runtime.KeepAlive(ids32)
	runtime.KeepAlive(attentionMask)
	runtime.KeepAlive(mask32)
	runtime.KeepAlive(inNames)
	runtime.KeepAlive(inVals)
	runtime.KeepAlive(outNames)
	if err != nil {
		return nil, nil, err
	}
	defer s.api.releaseValue(outVal)

	var typeInfo uintptr
	if err := s.api.check(s.api.getTensorTypeAndShape(outVal, &typeInfo)); err != nil {
		return nil, nil, err
	}
	defer s.api.releaseTensorTypeAndShapeInfo(typeInfo)

	var ndims uintptr
	if err := s.api.check(s.api.getDimensionsCount(typeInfo, &ndims)); err != nil {
		return nil, nil, err
	}
	outShape := make([]int64, ndims)
	if ndims > 0 {
		if err := s.api.check(s.api.getDimensions(typeInfo, &outShape[0], ndims)); err != nil {
			return nil, nil, err
		}
	}
	total := int64(1)
	for _, d := range outShape {
		total *= d
	}
	var rawOut unsafe.Pointer
	if err := s.api.check(s.api.getTensorMutableData(outVal, &rawOut)); err != nil {
		return nil, nil, err
	}
	out := make([]float32, total)
	if total > 0 && rawOut != nil {
		copy(out, unsafe.Slice((*float32)(rawOut), total))
	}
	return out, outShape, nil
}

// sessionPool manages lazy-loaded ONNX sessions with reference-counted active
// borrows and automatic idle TTL eviction so sessions are NEVER released while
// a concurrent inference call is using the underlying C OrtSession handle.
type sessionPool struct {
	mu       sync.Mutex
	ttl      time.Duration
	now      func() time.Time
	sessions map[string]*pooledSession
	closeFn  func(any)
}

type pooledSession struct {
	val      any
	lastUsed time.Time
	refs     int
	closing  bool
}

func newSessionPool(ttl time.Duration, closeFn func(any)) *sessionPool {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &sessionPool{
		ttl:      ttl,
		now:      time.Now,
		sessions: make(map[string]*pooledSession),
		closeFn:  closeFn,
	}
}

func (p *sessionPool) SetTTL(ttl time.Duration) {
	if ttl < 0 {
		ttl = 5 * time.Minute
	}
	p.mu.Lock()
	p.ttl = ttl
	p.mu.Unlock()
}

// Acquire returns a ref-counted handle to the session for key and a release
// function that MUST be called when inference finishes.
func (p *sessionPool) Acquire(key string, load func() (any, error)) (any, func(), error) {
	p.mu.Lock()
	if ps, ok := p.sessions[key]; ok {
		ps.refs++
		ps.lastUsed = p.now()
		p.mu.Unlock()
		return ps.val, p.makeRelease(ps), nil
	}
	p.mu.Unlock()

	val, err := load()
	if err != nil {
		return nil, nil, err
	}
	p.mu.Lock()
	if existing, ok := p.sessions[key]; ok {
		// Another goroutine raced to load the same key; close our duplicate cleanly.
		existing.refs++
		existing.lastUsed = p.now()
		p.mu.Unlock()
		if p.closeFn != nil {
			p.closeFn(val)
		}
		return existing.val, p.makeRelease(existing), nil
	}
	ps := &pooledSession{val: val, lastUsed: p.now(), refs: 1}
	p.sessions[key] = ps
	p.mu.Unlock()
	return ps.val, p.makeRelease(ps), nil
}

func (p *sessionPool) makeRelease(ps *pooledSession) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			var toClose any
			p.mu.Lock()
			ps.refs--
			ps.lastUsed = p.now()
			if ps.refs <= 0 && ps.closing {
				toClose = ps.val
			}
			p.mu.Unlock()
			if toClose != nil && p.closeFn != nil {
				p.closeFn(toClose)
			}
		})
	}
}

// EvictIdle closes and removes any unreferenced session unused for >= TTL.
// A TTL of 0 disables automatic idle eviction (P1-03).
func (p *sessionPool) EvictIdle() int {
	p.mu.Lock()
	if p.ttl <= 0 {
		p.mu.Unlock()
		return 0
	}
	now := p.now()
	var toClose []any
	for k, ps := range p.sessions {
		if ps.refs == 0 && now.Sub(ps.lastUsed) >= p.ttl {
			ps.closing = true
			toClose = append(toClose, ps.val)
			delete(p.sessions, k)
		}
	}
	p.mu.Unlock()
	if p.closeFn != nil {
		for _, v := range toClose {
			p.closeFn(v)
		}
	}
	return len(toClose)
}

// CloseAll detaches all pooled sessions, closing idle ones immediately and
// deferring in-flight sessions until their final release() completes.
func (p *sessionPool) CloseAll() {
	p.mu.Lock()
	var toClose []any
	for k, ps := range p.sessions {
		ps.closing = true
		if ps.refs == 0 {
			toClose = append(toClose, ps.val)
		}
		delete(p.sessions, k)
	}
	p.mu.Unlock()
	if p.closeFn != nil {
		for _, v := range toClose {
			p.closeFn(v)
		}
	}
}

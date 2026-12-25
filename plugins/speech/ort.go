// Zero-CGO ONNX Runtime C API wrapper via purego for running external ONNX
// models (MMS forced aligner and Kim_Vocal_2 vocal separator).

package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// ONNX Runtime C API constants (stable since ORT API v1).
const (
	ortAPIVersion            uint32 = 17
	ortLoggingLevelWarning   int32  = 2
	ortEnableAll             int32  = 99
	ortArenaAllocator        int32  = 0
	ortMemTypeDefault        int32  = 0
	onnxTensorElementFloat32 int32  = 1

	// CoreML EP flags (coreml_provider_factory.h).
	coremlFlagEnableOnSubgraph uint32 = 0x002
	coremlFlagCreateMLProgram  uint32 = 0x010
)

// OrtApi struct slot indices (stable across ONNX Runtime v1.17+).
const (
	idxGetErrorMessage               = 2
	idxCreateEnv                     = 3
	idxCreateSession                 = 7
	idxRun                           = 9
	idxCreateSessionOptions          = 10
	idxSetSessionGraphOptLevel       = 23
	idxSetIntraOpNumThreads          = 24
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
		if matches, err := filepath.Glob(filepath.Join(dir, "libonnxruntime*.dylib")); err == nil && len(matches) > 0 {
			return matches[0]
		}
		if matches, err := filepath.Glob(filepath.Join(dir, "libonnxruntime.so*")); err == nil && len(matches) > 0 {
			return matches[0]
		}
	}
	// Try standard system paths.
	candidates := []string{
		name,
		"/opt/homebrew/lib/libonnxruntime.dylib",
		"/usr/local/lib/libonnxruntime.dylib",
		"/usr/lib/libonnxruntime.so",
		"/usr/local/lib/libonnxruntime.so",
		"/usr/lib/x86_64-linux-gnu/libonnxruntime.so",
		"/usr/lib/aarch64-linux-gnu/libonnxruntime.so",
	}
	for _, c := range candidates {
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
		return nil, errors.New("libonnxruntime not found; set ONNXRUNTIME_LIB_PATH or run download-models")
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
	// OrtApiBase: struct { const OrtApi* (*GetApi)(uint32_t version); const char* (*GetVersionString)(void); }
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

	// On macOS, optionally enable Apple CoreML (GPU/ANE) acceleration when
	// libonnxruntime.dylib exports OrtSessionOptionsAppendExecutionProvider_CoreML.
	if runtime.GOOS == "darwin" {
		if fn, err := lookupCoreMLEP(handle); err == nil {
			api.appendCoreML = fn
		}
	}

	logID := []byte("mavio\x00")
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
	msgPtr := a.getErrorMessage(status)
	msg := cString(msgPtr)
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

// ortSession wraps a loaded ONNX Runtime InferenceSession with a single
// float32 input and single float32 output tensor.
type ortSession struct {
	api        *ortAPI
	sess       uintptr
	inputName  []byte
	outputName []byte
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
	threads := runtime.NumCPU()
	if threads > 8 {
		threads = 8
	}
	if threads < 1 {
		threads = 1
	}
	_ = api.check(api.setIntraOpNumThreads(opts, int32(threads)))

	// When requested (static-shape FP32 models such as Kim_Vocal_2.onnx), prefer
	// CoreML MLProgram (Apple Silicon GPU/ANE), falling back to legacy NeuralNetwork
	// and then CPU. Dynamic-shape INT8 models (such as MMS model_int8.onnx) pass
	// useCoreML=false because CoreML fragments them into >100 subgraphs and runs
	// far slower than CPU INT8 NEON/AVX.
	pathArg, keep := ortPathArg(modelPath)
	var sess uintptr
	if useCoreML && api.appendCoreML != nil {
		for _, attempt := range []struct {
			name  string
			flags uint32
		}{
			{"MLProgram", coremlFlagCreateMLProgram | coremlFlagEnableOnSubgraph},
			{"NeuralNetwork", 0},
		} {
			var coremlOpts uintptr
			if err := api.check(api.createSessionOptions(&coremlOpts)); err != nil {
				break
			}
			_ = api.check(api.setSessionGraphOptLevel(coremlOpts, ortEnableAll))
			_ = api.check(api.setIntraOpNumThreads(coremlOpts, int32(threads)))
			if epErr := api.check(api.appendCoreML(coremlOpts, attempt.flags)); epErr == nil {
				if cerr := api.check(api.createSession(api.env, pathArg, coremlOpts, &sess)); cerr == nil {
					slog.Info("onnxruntime session enabled CoreML acceleration", "model", filepath.Base(modelPath), "format", attempt.name)
					api.releaseSessionOptions(coremlOpts)
					break
				} else {
					slog.Warn("onnxruntime CoreML session failed, trying fallback", "model", filepath.Base(modelPath), "format", attempt.name, "err", cerr)
					sess = 0
				}
			}
			api.releaseSessionOptions(coremlOpts)
		}
	}
	if sess == 0 {
		err = api.check(api.createSession(api.env, pathArg, opts, &sess))
		runtime.KeepAlive(keep)
		if err != nil {
			return nil, fmt.Errorf("OrtCreateSession(%s): %w", modelPath, err)
		}
	}
	runtime.KeepAlive(keep)

	var inPtr, outPtr *byte
	if err := api.check(api.sessionGetInputName(sess, 0, api.alloc, &inPtr)); err != nil {
		api.releaseSession(sess)
		return nil, err
	}
	inName := append([]byte(cString(uintptr(unsafe.Pointer(inPtr)))), 0)
	_ = api.check(api.allocatorFree(api.alloc, unsafe.Pointer(inPtr)))

	if err := api.check(api.sessionGetOutputName(sess, 0, api.alloc, &outPtr)); err != nil {
		api.releaseSession(sess)
		return nil, err
	}
	outName := append([]byte(cString(uintptr(unsafe.Pointer(outPtr)))), 0)
	_ = api.check(api.allocatorFree(api.alloc, unsafe.Pointer(outPtr)))

	return &ortSession{
		api:        api,
		sess:       sess,
		inputName:  inName,
		outputName: outName,
	}, nil
}

func (s *ortSession) close() {
	if s != nil && s.sess != 0 {
		s.api.releaseSession(s.sess)
		s.sess = 0
	}
}

// runFloat32 runs the session on a float32 input tensor and returns the output
// float32 slice and its shape.
func (s *ortSession) runFloat32(input []float32, shape []int64) ([]float32, []int64, error) {
	if s == nil || s.sess == 0 {
		return nil, nil, errors.New("ort session closed")
	}
	var inVal uintptr
	dataBytes := uintptr(len(input)) * 4
	var dataPtr unsafe.Pointer
	if len(input) > 0 {
		dataPtr = unsafe.Pointer(&input[0])
	}
	err := s.api.check(s.api.createTensorWithData(
		s.api.memInfo,
		dataPtr,
		dataBytes,
		&shape[0],
		uintptr(len(shape)),
		onnxTensorElementFloat32,
		&inVal,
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
		src := unsafe.Slice((*float32)(rawOut), total)
		copy(out, src)
	}
	return out, outShape, nil
}

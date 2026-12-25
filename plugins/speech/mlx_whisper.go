// Native Apple Silicon (Metal / MLX) Whisper transcription on macOS arm64.
//
// Runs a warm persistent mlx-whisper worker in a dedicated uv-managed venv
// under the plugin's data directory so Metal GPU weights stay hot across all
// chunks of a video (avoiding Docker / speaches CPU overhead) while using
// Pipego's embedded Rust WASM Silero VAD in Go and sharing the plugin's
// download-models task, CoreML vocal separator, and MMS forced aligner.

package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/greatacademy/pipego/dsp"
)

const (
	mlxServiceName = "mlx-whisper"
	mlxReadyMarker = ".ready"

	mlxVADWindowSamples  = 512 // 32 ms at 16 kHz, required by Silero VAD v5
	mlxVADThreshold      = 0.30
	mlxVADNegThreshold   = 0.18
	mlxVocalRMSThreshold = 0.015
	mlxVocalRMSNeg       = 0.008
	mlxVADMinSilenceS    = 0.40
	mlxVADPadS           = 0.30
	mlxVADMaxChunkS      = 28.0
	mlxVADMergeGapS      = 1.5
	mlxVADMinAudioS      = 30.0
)

var (
	mlxModelOptions = []settingOption{
		{"mlx-community/whisper-large-v3-turbo", "large-v3-turbo (1.6 GB)"},
		{"mlx-community/whisper-large-v3-mlx", "large-v3 (3 GB)"},
		{"mlx-community/whisper-medium-mlx", "medium (1.5 GB)"},
		{"mlx-community/whisper-small-mlx", "small (480 MB)"},
		{"mlx-community/whisper-base-mlx", "base (145 MB)"},
		{"mlx-community/whisper-tiny-mlx", "tiny (75 MB)"},
	}

	mlxQuality = map[string]int{
		"mlx-community/whisper-tiny-mlx":       1,
		"mlx-community/whisper-base-mlx":       2,
		"mlx-community/whisper-small-mlx":      3,
		"mlx-community/whisper-medium-mlx":     4,
		"mlx-community/whisper-large-v3-turbo": 5,
		"mlx-community/whisper-large-v3-mlx":   6,
	}

	mlxSettings = []settingField{
		{
			name:    "model",
			label:   "Model",
			help:    "Native Apple Silicon (Metal) MLX Whisper model. Runs directly on GPU with no Docker container.",
			typ:     "select",
			def:     mlxModelOptions[0].value,
			options: mlxModelOptions,
		},
	}
)

func mlxWhisperSupported() bool {
	return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
}

const mlxWorkerScript = `
import json, sys, types
import numpy as np

if "numba" not in sys.modules:
    try:
        import numba
    except ImportError:
        stub = types.ModuleType("numba")
        stub.jit = lambda *_a, **_kw: lambda f: f
        sys.modules["numba"] = stub

import mlx_whisper

sys.stdout.write(json.dumps({"ready": True}) + "\n")
sys.stdout.flush()

for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    try:
        req = json.loads(line)
        if req.get("cmd") == "quit":
            break
        with open(req["pcm_path"], "rb") as f:
            raw = f.read()
        audio = np.frombuffer(raw, dtype=np.int16).astype(np.float32) / 32768.0
        kwargs = {
            "path_or_hf_repo": req["model_path"],
            "task": "translate" if req.get("translate") else "transcribe",
            "condition_on_previous_text": False,
            "no_speech_threshold": 0.8,
            "logprob_threshold": -2.0,
            "temperature": (0.0, 0.2),
        }
        lang = req.get("language") or ""
        if lang and not req.get("translate"):
            kwargs["language"] = lang
        prompt = req.get("prompt") or ""
        if prompt:
            kwargs["initial_prompt"] = prompt
        res = mlx_whisper.transcribe(audio, **kwargs)
        segs = []
        for s in (res.get("segments") or []):
            segs.append({
                "start": float(s.get("start", 0.0)),
                "end": float(s.get("end", 0.0)),
                "text": str(s.get("text", "")),
                "avg_logprob": float(s.get("avg_logprob", 0.0)),
                "no_speech_prob": float(s.get("no_speech_prob", 0.0)),
                "compression_ratio": float(s.get("compression_ratio", 0.0)),
            })
        out = {"ok": True, "language": str(res.get("language", "")), "segments": segs}
    except Exception as exc:
        out = {"ok": False, "error": str(exc)}
    sys.stdout.write(json.dumps(out, ensure_ascii=False) + "\n")
    sys.stdout.flush()
`

type mlxWorkerReq struct {
	PCMPath   string `json:"pcm_path"`
	ModelPath string `json:"model_path"`
	Language  string `json:"language,omitempty"`
	Translate bool   `json:"translate,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
}

type mlxWorkerResp struct {
	OK       bool             `json:"ok"`
	Error    string           `json:"error,omitempty"`
	Language string           `json:"language,omitempty"`
	Segments []map[string]any `json:"segments,omitempty"`
}

type mlxEngine struct {
	modelsDir string
	venvDir   string
	log       *slog.Logger

	mu        sync.Mutex
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    *bufio.Scanner
	idleTimer *time.Timer
	dspRT     *dsp.Runtime
}

func newMLXEngine(modelsDir string, log *slog.Logger) *mlxEngine {
	if log == nil {
		log = slog.Default()
	}
	return &mlxEngine{
		modelsDir: modelsDir,
		venvDir:   filepath.Join(modelsDir, "mlx-venv"),
		log:       log,
	}
}

func (e *mlxEngine) pythonBin() string {
	return filepath.Join(e.venvDir, "bin", "python")
}

func (e *mlxEngine) modelDir(repoID string) string {
	safe := strings.ReplaceAll(repoID, "/", "--")
	return filepath.Join(e.modelsDir, "mlx-whisper", safe)
}

func (e *mlxEngine) modelReady(repoID string) bool {
	if !mlxWhisperSupported() || repoID == "" {
		return false
	}
	if _, err := os.Stat(e.pythonBin()); err != nil {
		return false
	}
	dir := e.modelDir(repoID)
	if _, err := os.Stat(filepath.Join(dir, mlxReadyMarker)); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		return false
	}
	return true
}

func findUVBinary() (string, error) {
	if p, err := exec.LookPath("uv"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/opt/homebrew/bin/uv",
		"/usr/local/bin/uv",
		filepath.Join(home, ".local", "bin", "uv"),
		filepath.Join(home, ".local", "share", "mise", "shims", "uv"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", errors.New("uv binary not found on PATH; install uv to enable Apple Silicon MLX Whisper")
}

func (e *mlxEngine) ensureVenv(ctx context.Context) error {
	py := e.pythonBin()
	if _, err := os.Stat(py); err == nil {
		chk := exec.CommandContext(ctx, py, "-c", "import mlx_whisper, numpy, huggingface_hub")
		if chk.Run() == nil {
			return nil
		}
	}
	uvBin, err := findUVBinary()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(e.venvDir), 0o755); err != nil {
		return err
	}
	e.log.InfoContext(ctx, "creating mlx-whisper Python venv", "dir", e.venvDir)
	venvCmd := exec.CommandContext(ctx, uvBin, "venv", "--clear", "--python", "3.12", e.venvDir)
	venvCmd.Env = sanitizedPythonEnv(os.Environ())
	if out, err := venvCmd.CombinedOutput(); err != nil {
		// Fall back to system python3 if 3.12 isn't available.
		fallback := exec.CommandContext(ctx, uvBin, "venv", "--clear", e.venvDir)
		fallback.Env = sanitizedPythonEnv(os.Environ())
		if out2, err2 := fallback.CombinedOutput(); err2 != nil {
			return fmt.Errorf("uv venv failed: %w (%s / %s)", err2, string(out), string(out2))
		}
	}
	e.log.InfoContext(ctx, "installing mlx-whisper into venv")
	pipCmd := exec.CommandContext(ctx, uvBin, "pip", "install", "--python", py, "mlx-whisper", "numpy", "huggingface_hub")
	pipCmd.Env = sanitizedPythonEnv(os.Environ())
	if out, err := pipCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("uv pip install mlx-whisper: %w: %s", err, string(out))
	}
	return nil
}

// withoutIPv6CIDR strips IPv6 CIDR blocks (such as fc00::/7) from a NO_PROXY
// list; Python's httpx rejects them when building a client from the environment.
func withoutIPv6CIDR(noProxy string) string {
	parts := strings.Split(noProxy, ",")
	kept := make([]string, 0, len(parts))
	for _, raw := range parts {
		h := strings.TrimSpace(raw)
		if strings.Contains(h, "/") {
			if p, err := netip.ParsePrefix(h); err == nil && p.Addr().Is6() {
				continue
			}
		}
		kept = append(kept, raw)
	}
	return strings.Join(kept, ",")
}

func sanitizedPythonEnv(base []string) []string {
	out := make([]string, 0, len(base)+2)
	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			out = append(out, kv)
			continue
		}
		switch k {
		case "NO_PROXY", "no_proxy":
			out = append(out, k+"="+withoutIPv6CIDR(v))
		default:
			out = append(out, kv)
		}
	}
	out = append(out, "HF_HUB_DISABLE_TELEMETRY=1", "HF_HUB_ENABLE_HF_TRANSFER=0")
	return out
}

func (e *mlxEngine) download(ctx context.Context, repoID string) error {
	if !mlxWhisperSupported() {
		return errors.New("mlx-whisper requires macOS arm64 (Apple Silicon)")
	}
	if err := e.ensureVenv(ctx); err != nil {
		return err
	}
	dest := e.modelDir(repoID)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	pyScript := `import huggingface_hub, pathlib, sys
repo_id, dest = sys.argv[1], sys.argv[2]
huggingface_hub.snapshot_download(repo_id=repo_id, local_dir=dest)
(pathlib.Path(dest) / ".ready").write_text(repo_id)
`
	cmd := exec.CommandContext(ctx, e.pythonBin(), "-c", pyScript, repoID, dest)
	cmd.Env = sanitizedPythonEnv(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("download mlx model %s: %w: %s", repoID, err, string(out))
	}
	return nil
}

func (e *mlxEngine) startWorkerLocked(ctx context.Context) error {
	if e.cmd != nil && e.cmd.Process != nil {
		return nil
	}
	py := e.pythonBin()
	if _, err := os.Stat(py); err != nil {
		return fmt.Errorf("mlx-whisper venv missing (%w); run download-models", err)
	}
	// Detach worker lifecycle from a single request context; idle timer or close() stops it.
	cmd := exec.Command(py, "-u", "-c", mlxWorkerScript)
	cmd.Env = sanitizedPythonEnv(os.Environ())
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start mlx worker: %w", err)
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 32<<20)

	readyCh := make(chan bool, 1)
	go func() {
		readyCh <- sc.Scan()
	}()
	select {
	case ok := <-readyCh:
		if !ok {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return errors.New("mlx worker exited before becoming ready")
		}
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return ctx.Err()
	}

	e.cmd = cmd
	e.stdin = stdin
	e.stdout = sc
	e.log.InfoContext(ctx, "started warm MLX Whisper Metal worker", "pid", cmd.Process.Pid)
	return nil
}

func (e *mlxEngine) stopWorkerLocked() {
	if e.idleTimer != nil {
		e.idleTimer.Stop()
		e.idleTimer = nil
	}
	if e.stdin != nil {
		_, _ = io.WriteString(e.stdin, "{\"cmd\":\"quit\"}\n")
		_ = e.stdin.Close()
		e.stdin = nil
	}
	if e.cmd != nil {
		done := make(chan struct{})
		go func(c *exec.Cmd) {
			_ = c.Wait()
			close(done)
		}(e.cmd)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			if e.cmd.Process != nil {
				_ = e.cmd.Process.Kill()
			}
			<-done
		}
		e.cmd = nil
		e.stdout = nil
	}
}

func (e *mlxEngine) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopWorkerLocked()
	if e.dspRT != nil {
		_ = e.dspRT.Close(context.Background())
		e.dspRT = nil
	}
}

func (e *mlxEngine) callWorkerLocked(ctx context.Context, pcm []byte, modelPath, language string, translate bool, prompt string) (string, []map[string]any, error) {
	if err := e.startWorkerLocked(ctx); err != nil {
		return "", nil, err
	}
	tmp, err := os.CreateTemp("", "mavio-mlx-*.pcm")
	if err != nil {
		return "", nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(pcm); err != nil {
		_ = tmp.Close()
		return "", nil, err
	}
	if err := tmp.Close(); err != nil {
		return "", nil, err
	}

	reqLine, err := json.Marshal(mlxWorkerReq{
		PCMPath:   tmpPath,
		ModelPath: modelPath,
		Language:  language,
		Translate: translate,
		Prompt:    prompt,
	})
	if err != nil {
		return "", nil, err
	}
	if _, err := e.stdin.Write(append(reqLine, '\n')); err != nil {
		e.stopWorkerLocked()
		return "", nil, fmt.Errorf("write mlx worker: %w", err)
	}

	type scanResult struct {
		ok   bool
		text string
	}
	resCh := make(chan scanResult, 1)
	go func(sc *bufio.Scanner) {
		ok := sc.Scan()
		resCh <- scanResult{ok: ok, text: sc.Text()}
	}(e.stdout)

	var line string
	select {
	case r := <-resCh:
		if !r.ok {
			e.stopWorkerLocked()
			return "", nil, errors.New("mlx worker closed unexpectedly")
		}
		line = r.text
	case <-ctx.Done():
		e.stopWorkerLocked()
		return "", nil, ctx.Err()
	}

	var resp mlxWorkerResp
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return "", nil, fmt.Errorf("decode mlx response: %w", err)
	}
	if !resp.OK {
		return "", nil, fmt.Errorf("mlx transcribe: %s", resp.Error)
	}
	return resp.Language, resp.Segments, nil
}

// vadProbabilitiesLocked evaluates Silero VAD probabilities for every 32 ms
// frame of pcm across parallel WASM sessions (each shard warmed with a 0.5 s
// overlap prefix so the RNN hidden state matches serial evaluation).
func (e *mlxEngine) vadProbabilitiesLocked(ctx context.Context, pcm []byte, nFrames int) ([]float64, error) {
	winBytes := mlxVADWindowSamples * sttBytesPerSample
	probs := make([]float64, nFrames)

	workers := min(max(runtime.NumCPU(), 1), 8)
	// Small clips (<256 frames / ~8 s) aren't worth spinning up extra WASM sessions.
	if nFrames < 256 {
		workers = 1
	}
	if workers > nFrames {
		workers = nFrames
	}
	const warmupFrames = 16 // 512 ms RNN state warmup before shard start

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	setErr := func(err error) {
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		errMu.Unlock()
	}

	chunkFrames := (nFrames + workers - 1) / workers
	for w := range workers {
		startFrame := w * chunkFrames
		if startFrame >= nFrames {
			break
		}
		endFrame := min(nFrames, startFrame+chunkFrames)
		wg.Add(1)
		go func(sf, ef int) {
			defer wg.Done()
			sess, err := e.dspRT.NewSession(ctx)
			if err != nil {
				setErr(err)
				return
			}
			defer sess.Close(ctx)
			if err := sess.InitSileroVAD(ctx); err != nil {
				setErr(err)
				return
			}
			sess.ResetSileroVAD(ctx)
			warmStart := max(0, sf-warmupFrames)
			for i := warmStart; i < ef; i++ {
				if err := ctx.Err(); err != nil {
					setErr(err)
					return
				}
				off := i * winBytes
				prob, err := sess.VoiceConfidence(ctx, pcm[off:off+winBytes], sttRate)
				if err != nil {
					setErr(err)
					return
				}
				if i >= sf {
					probs[i] = prob
				}
			}
		}(startFrame, endFrame)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return probs, nil
}

// vadSpans runs Pipego's embedded Rust WASM Silero VAD on raw pcm (and optional
// vocal-separated vadPCM) plus vocal-RMS fallback, returning merged speech
// sample ranges [(startSample, endSample), ...] <= 28 s each.
func (e *mlxEngine) vadSpansLocked(ctx context.Context, pcm, vadPCM []byte) ([][2]int, error) {
	if e.dspRT == nil {
		rt, err := dsp.NewRuntime(ctx)
		if err != nil {
			return nil, err
		}
		e.dspRT = rt
	}

	nSamples := len(pcm) / sttBytesPerSample
	winBytes := mlxVADWindowSamples * sttBytesPerSample
	nFrames := nSamples / mlxVADWindowSamples
	if nFrames == 0 {
		return nil, nil
	}

	rawProbs, err := e.vadProbabilitiesLocked(ctx, pcm, nFrames)
	if err != nil {
		return nil, err
	}

	hasSep := len(vadPCM) == len(pcm) && len(vadPCM) > 0 && &vadPCM[0] != &pcm[0]
	var sepProbs []float64
	if hasSep {
		sepProbs, err = e.vadProbabilitiesLocked(ctx, vadPCM, nFrames)
		if err != nil {
			return nil, err
		}
	}

	minSilenceFrames := max(1, int(math.Floor(mlxVADMinSilenceS*sttRate/mlxVADWindowSamples)))
	padSamples := int(mlxVADPadS * sttRate)
	maxChunkSamples := int(mlxVADMaxChunkS * sttRate)
	mergeGapSamples := int(mlxVADMergeGapS * sttRate)

	var raw [][2]int
	speaking := false
	startSample := 0
	silentFrames := 0

	for i := range nFrames {
		pos := i * mlxVADWindowSamples
		prob := rawProbs[i]
		if sepProbs != nil && sepProbs[i] > prob {
			prob = sepProbs[i]
		}
		vocalRMS := 0.0
		if hasSep {
			off := i * winBytes
			var sumSq float64
			for s := range mlxVADWindowSamples {
				v := float64(int16(binary.LittleEndian.Uint16(vadPCM[off+2*s:off+2*s+2]))) / 32768.0
				sumSq += v * v
			}
			vocalRMS = math.Sqrt(sumSq / mlxVADWindowSamples)
		}

		active := prob >= mlxVADThreshold || vocalRMS >= mlxVocalRMSThreshold
		quiet := prob < mlxVADNegThreshold && vocalRMS < mlxVocalRMSNeg
		if !speaking {
			if active {
				speaking = true
				startSample = pos
				silentFrames = 0
			}
		} else {
			if quiet {
				silentFrames++
				if silentFrames >= minSilenceFrames {
					endSample := pos - (silentFrames-1)*mlxVADWindowSamples
					raw = append(raw, [2]int{max(0, startSample-padSamples), min(nSamples, endSample+padSamples)})
					speaking = false
					silentFrames = 0
				}
			} else {
				silentFrames = 0
			}
		}
	}
	if speaking {
		raw = append(raw, [2]int{max(0, startSample-padSamples), nSamples})
	}
	if len(raw) == 0 {
		return nil, nil
	}

	var pieces [][2]int
	for _, r := range raw {
		a, b := r[0], r[1]
		for b-a > maxChunkSamples {
			pieces = append(pieces, [2]int{a, a + maxChunkSamples})
			a += maxChunkSamples
		}
		if b > a {
			pieces = append(pieces, [2]int{a, b})
		}
	}

	merged := [][2]int{pieces[0]}
	for _, p := range pieces[1:] {
		last := &merged[len(merged)-1]
		if p[0]-last[1] <= mergeGapSamples && p[1]-last[0] <= maxChunkSamples {
			if p[1] > last[1] {
				last[1] = p[1]
			}
		} else {
			merged = append(merged, p)
		}
	}
	return merged, nil
}

func (e *mlxEngine) transcribePCM(ctx context.Context, repoID string, pcm []byte, language string, translate bool, prompt string, vadPCM []byte) (string, []timedSegment, error) {
	if len(pcm) == 0 {
		return "", nil, nil
	}
	if !e.modelReady(repoID) {
		return "", nil, fmt.Errorf("the MLX Whisper model %s is not downloaded", repoID)
	}
	modelPath := e.modelDir(repoID)

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.idleTimer != nil {
		e.idleTimer.Stop()
		e.idleTimer = nil
	}
	defer func() {
		e.idleTimer = time.AfterFunc(modelIdleRelease, func() {
			e.mu.Lock()
			e.stopWorkerLocked()
			e.mu.Unlock()
		})
	}()

	nSamples := len(pcm) / sttBytesPerSample
	if nSamples > int(mlxVADMinAudioS*sttRate) {
		spans, err := e.vadSpansLocked(ctx, pcm, vadPCM)
		if err == nil {
			if len(spans) == 0 {
				return language, nil, nil
			}
			detected := ""
			var out []timedSegment
			for _, sp := range spans {
				clip := pcm[sp[0]*sttBytesPerSample : sp[1]*sttBytesPerSample]
				clipDur := float64(sp[1]-sp[0]) / sttRate
				offsetS := float64(sp[0]) / sttRate
				d, rawSegs, err := e.callWorkerLocked(ctx, clip, modelPath, language, translate, prompt)
				if err != nil {
					return "", nil, err
				}
				if detected == "" {
					detected = d
				}
				out = append(out, parseMLXSegments(rawSegs, clipDur, offsetS)...)
			}
			if detected == "" {
				detected = language
			}
			return detected, out, nil
		}
		e.log.WarnContext(ctx, "WASM Silero VAD failed for MLX chunk, transcribing whole chunk", "err", err)
	}

	clipDur := float64(nSamples) / sttRate
	detected, rawSegs, err := e.callWorkerLocked(ctx, pcm, modelPath, language, translate, prompt)
	if err != nil {
		return "", nil, err
	}
	return detected, parseMLXSegments(rawSegs, clipDur, 0), nil
}

func parseMLXSegments(rawSegs []map[string]any, clipDur, offsetS float64) []timedSegment {
	out := make([]timedSegment, 0, len(rawSegs))
	for _, s := range rawSegs {
		txt := strings.TrimSpace(strSetting(s, "text"))
		if txt == "" || isDoubtfulSegment(s) || isMadeUpText(txt) {
			continue
		}
		ss, _ := asFloat64(s["start"])
		se, _ := asFloat64(s["end"])
		segStart := max(0.0, min(ss, clipDur))
		segEnd := max(segStart, min(se, clipDur))
		out = append(out, timedSegment{
			start: offsetS + segStart,
			end:   offsetS + segEnd,
			text:  txt,
		})
	}
	return out
}

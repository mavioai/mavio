// A voice session's Pipego pipeline on a WebSocket (docs/assistant.md §8.2).

package main

import (
	"context"
	"encoding/binary"
	"log/slog"
	"math"
	"sync"
	"time"

	ws "github.com/coder/websocket"
	"github.com/greatacademy/pipego/audio"
	"github.com/greatacademy/pipego/dsp"
	"github.com/greatacademy/pipego/frames"
	"github.com/greatacademy/pipego/llm"
	"github.com/greatacademy/pipego/pipeline"
	"github.com/greatacademy/pipego/smartturn"
	"github.com/greatacademy/pipego/transports/websocket"
	"github.com/greatacademy/pipego/turns"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const (
	defaultLongestPause = 3 * time.Second
	defaultSessionIdle  = 8 * time.Second
	bargeInWords        = 2
)

// sessionServices holds a session's recognizer and voice processors.
type sessionServices struct {
	stt pipeline.Processor
	tts pipeline.Processor
}

// turnConfig holds how a session takes turns.
type turnConfig struct {
	mode         pluginv1.VoiceMode
	longestPause time.Duration
	idle         time.Duration
	context      map[string]any
}

func turnConfigFromRequest(req *pluginv1.OpenVoiceSessionRequest, askCtx map[string]any) turnConfig {
	mode := req.GetMode()
	if mode == pluginv1.VoiceMode_VOICE_MODE_UNSPECIFIED {
		mode = pluginv1.VoiceMode_VOICE_MODE_CONVERSATION
	}
	longestPause := defaultLongestPause
	idle := defaultSessionIdle
	if t := req.GetTurns(); t != nil {
		if t.HasLongestPause() && t.GetLongestPause() != nil {
			longestPause = t.GetLongestPause().AsDuration()
		}
		if t.HasIdle() && t.GetIdle() != nil {
			idle = t.GetIdle().AsDuration()
		}
	}
	return turnConfig{
		mode:         mode,
		longestPause: longestPause,
		idle:         idle,
		context:      askCtx,
	}
}

// pushToTalk silences audio between ptt_end and ptt_start, and translates
// ptt_start/ptt_end transport messages into Pipego external turn frames.
type pushToTalk struct {
	*pipeline.BaseProcessor
	mu   sync.Mutex
	held bool
}

func newPushToTalk() *pushToTalk {
	p := &pushToTalk{}
	p.BaseProcessor = pipeline.NewBaseProcessor("PushToTalk", p.handleFrame)
	return p
}

func (p *pushToTalk) handleFrame(ctx context.Context, frame frames.Frame, dir pipeline.Direction) error {
	if dir != pipeline.Downstream {
		return p.PushFrame(ctx, frame, dir)
	}
	switch f := frame.(type) {
	case *frames.InputAudioRawFrame:
		p.mu.Lock()
		held := p.held
		p.mu.Unlock()
		if !held {
			silent := make([]byte, len(f.Audio))
			frame = frames.NewInputAudioRawFrame(silent, f.SampleRate, f.NumChannels)
		}
	case *frames.TransportMessageFrame:
		if msg, ok := f.Message.(map[string]any); ok {
			typ, _ := msg["type"].(string)
			switch typ {
			case "ptt_start":
				p.mu.Lock()
				changed := !p.held
				p.held = true
				p.mu.Unlock()
				if changed {
					_ = p.PushFrame(ctx, turns.NewExternalTurnStartFrame(true), pipeline.Downstream)
				}
			case "ptt_end":
				p.mu.Lock()
				changed := p.held
				p.held = false
				p.mu.Unlock()
				if changed {
					_ = p.PushFrame(ctx, turns.NewExternalTurnStopFrame(), pipeline.Downstream)
				}
			}
		}
	}
	return p.PushFrame(ctx, frame, dir)
}

// sessionLog logs key turn and audio milestones relative to session start.
type sessionLog struct {
	*pipeline.BaseProcessor
	log      *slog.Logger
	start    time.Time
	mu       sync.Mutex
	audioSec float64
	peak     int
	first    time.Time
	reported bool
}

func newSessionLog(log *slog.Logger) *sessionLog {
	if log == nil {
		log = slog.Default()
	}
	sl := &sessionLog{log: log, start: time.Now()}
	sl.BaseProcessor = pipeline.NewBaseProcessor("SessionLog", sl.handleFrame)
	return sl
}

func (sl *sessionLog) logMilestone(what string) {
	sl.log.Info("voice session", "at", time.Since(sl.start).Round(10*time.Millisecond), "event", what)
}

func (sl *sessionLog) handleFrame(ctx context.Context, frame frames.Frame, dir pipeline.Direction) error {
	if err := sl.PushFrame(ctx, frame, dir); err != nil {
		return err
	}
	switch f := frame.(type) {
	case *frames.InputAudioRawFrame:
		if f.SampleRate > 0 && f.NumChannels > 0 {
			sl.mu.Lock()
			sl.audioSec += float64(len(f.Audio)) / float64(2*f.NumChannels*f.SampleRate)
			if !sl.reported {
				if p := pcmPeak(f.Audio); p > sl.peak {
					sl.peak = p
				}
				now := time.Now()
				if sl.first.IsZero() {
					sl.first = now
					sl.mu.Unlock()
					sl.logMilestone("the first audio")
					return nil
				}
				if now.Sub(sl.first) >= time.Second {
					sl.reported = true
					audioSec := sl.audioSec
					peak := sl.peak
					sl.mu.Unlock()
					db := math.Inf(-1)
					if peak > 0 {
						db = 20 * math.Log10(float64(peak)/32768.0)
					}
					sl.log.Info("voice session", "at", time.Since(sl.start).Round(10*time.Millisecond), "audio_s", audioSec, "peak_dbfs", math.Round(db))
					return nil
				}
			}
			sl.mu.Unlock()
		}
	case *frames.UserStartedSpeakingFrame:
		if dir == pipeline.Downstream {
			sl.logMilestone("the user's turn starts")
		}
	case *frames.UserStoppedSpeakingFrame:
		if dir == pipeline.Downstream {
			sl.logMilestone("the user's turn ends")
		}
	case *frames.BotStartedSpeakingFrame:
		if dir == pipeline.Upstream {
			sl.logMilestone("the assistant speaks")
		}
	}
	return nil
}

func pcmPeak(pcm []byte) int {
	peak := 0
	for i := 0; i+1 < len(pcm); i += 2 {
		v := int(int16(binary.LittleEndian.Uint16(pcm[i : i+2])))
		if v < 0 {
			v = -v
		}
		if v > peak {
			peak = v
		}
	}
	return peak
}

// voiceRuntimes holds shared compiled WASM runtimes for Silero VAD and SmartTurn v3.2.
type voiceRuntimes struct {
	dsp       *dsp.Runtime
	smartTurn *smartturn.Runtime
}

func newVoiceRuntimes(ctx context.Context) (*voiceRuntimes, error) {
	dspRT, err := dsp.NewRuntime(ctx)
	if err != nil {
		return nil, err
	}
	stRT, err := smartturn.NewRuntime(ctx)
	if err != nil {
		_ = dspRT.Close(ctx)
		return nil, err
	}
	return &voiceRuntimes{dsp: dspRT, smartTurn: stRT}, nil
}

func (vr *voiceRuntimes) close(ctx context.Context) {
	if vr == nil {
		return
	}
	if vr.smartTurn != nil {
		_ = vr.smartTurn.Close(ctx)
	}
	if vr.dsp != nil {
		_ = vr.dsp.Close(ctx)
	}
}

type runSessionOptions struct {
	sessionID string
	runtimes  *voiceRuntimes
	onIdle    func()
	log       *slog.Logger
}

// runSession runs a voice session on an already-accepted WebSocket connection
// until the client leaves, ctx cancels, or the user stays idle after an answer.
func runSession(
	ctx context.Context,
	conn *ws.Conn,
	ask asker,
	services sessionServices,
	cfg turnConfig,
	opts runSessionOptions,
) error {
	log := opts.log
	if log == nil {
		log = slog.Default()
	}
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var vadAnalyzer audio.VADAnalyzer
	var dspSess *dsp.Session
	if opts.runtimes != nil && opts.runtimes.dsp != nil {
		s, err := opts.runtimes.dsp.NewSession(sessionCtx)
		if err != nil {
			return err
		}
		if err := s.InitSileroVAD(sessionCtx); err != nil {
			_ = s.Close(context.Background())
			return err
		}
		dspSess = s
		vadAnalyzer = s
		defer func() { _ = dspSess.Close(context.Background()) }()
	}

	var stAnalyzer *smartturn.Analyzer
	var ctrlOpts []turns.ControllerOption
	if cfg.mode == pluginv1.VoiceMode_VOICE_MODE_PUSH_TO_TALK {
		ctrlOpts = append(ctrlOpts,
			turns.WithStartStrategies(turns.NewExternalUserTurnStartStrategy(true)),
			turns.WithStopStrategies(turns.NewExternalUserTurnStopStrategy()),
		)
	} else {
		ctrlOpts = append(ctrlOpts,
			turns.WithStartStrategies(
				turns.NewQuietVADTurnStartStrategy(),
				turns.NewTranscriptionStartStrategy(bargeInWords, true),
			),
		)
		if opts.runtimes != nil && opts.runtimes.smartTurn != nil {
			a, err := opts.runtimes.smartTurn.NewAnalyzer(sessionCtx, 0.5, nil)
			if err == nil {
				stAnalyzer = a
				ctrlOpts = append(ctrlOpts, turns.WithTurnAnalyzer(a))
				defer func() { _ = stAnalyzer.Close(context.Background()) }()
			}
		}
	}

	vadParams := audio.DefaultVADParams()
	if cfg.longestPause > 0 {
		vadParams.StopSecs = cfg.longestPause.Seconds()
	}
	vadCtrl := audio.NewVADController(vadAnalyzer, vadParams)
	turnCtrl := turns.NewTurnController(vadCtrl, ctrlOpts...)

	serializer := &mavioSerializer{log: log}
	transport := websocket.NewTransport(conn, serializer)

	llmCtx := llm.NewContext()
	pair := llm.NewAggregatorPair(llmCtx)

	dictation := cfg.mode == pluginv1.VoiceMode_VOICE_MODE_DICTATION
	procs := []pipeline.Processor{
		transport.Input(),
		newSessionLog(log),
	}
	if cfg.mode == pluginv1.VoiceMode_VOICE_MODE_PUSH_TO_TALK {
		procs = append(procs, newPushToTalk())
	}
	procs = append(procs,
		services.stt,
		turnCtrl,
		newSessionEvents(),
		pair.User,
	)
	if !dictation {
		procs = append(procs,
			newMavioAssistant(ask, cfg.context, log),
			services.tts,
		)
	}
	procs = append(procs,
		newInterruptNotifier(),
		transport.Output(),
		pair.Assistant,
	)
	if !dictation && cfg.idle > 0 {
		idleCtrl := turns.NewUserIdleController(cfg.idle, func(_ context.Context, _ int) (bool, error) {
			log.Info("voice session: the user stayed silent")
			if opts.onIdle != nil {
				opts.onIdle()
			}
			cancel()
			return false, nil
		})
		procs = append(procs, idleCtrl)
	}

	pipe := pipeline.New(procs...)
	startFrame := frames.NewStartFrame()
	startFrame.AudioInSampleRate = inputSampleRate
	startFrame.AudioOutSampleRate = outputSampleRate
	startFrame.EnableMetrics = true
	startFrame.AllowInterruptions = true

	// Send the protocol's ready event once the pipeline starts.
	ready := map[string]any{
		"type":               "ready",
		"input_sample_rate":  inputSampleRate,
		"output_sample_rate": outputSampleRate,
	}
	if opts.sessionID != "" {
		ready["session_id"] = opts.sessionID
	}
	go func() {
		select {
		case <-time.After(10 * time.Millisecond):
			_ = pipe.QueueFrame(sessionCtx, frames.NewOutputTransportMessageUrgentFrame(ready), pipeline.Downstream)
		case <-sessionCtx.Done():
		}
	}()

	return pipe.Run(sessionCtx, startFrame)
}

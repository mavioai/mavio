// The plugin: voice sessions (VOICE_SESSION), subtitle transcription
// (SPEECH_TO_TEXT), and model downloads (TASK_RUNNER) on Pipego.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	ws "github.com/coder/websocket"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

const (
	voicePrefix        = "/_mavio/voice/"
	voiceSessionHeader = "Mavio-Voice-Session"
	downloadTaskID     = "download-models"
)

// speaks reports whether an engine of languages accepts a BCP 47 tag: any when
// it lists none, else one sharing the primary language.
func speaks(languages []string, language string) bool {
	if len(languages) == 0 || language == "" {
		return true
	}
	base := strings.ToLower(strings.Split(language, "-")[0])
	for _, lang := range languages {
		if strings.ToLower(strings.Split(lang, "-")[0]) == base {
			return true
		}
	}
	return false
}

// speechState holds configured engines, the service catalog, and model state.
type speechState struct {
	models  *modelsStore
	catalog *serviceCatalog
	log     *slog.Logger

	mu     sync.RWMutex
	config pluginConfig
}

func newSpeechState(models *modelsStore, cat *serviceCatalog, log *slog.Logger) *speechState {
	if cat == nil {
		cat = defaultCatalog()
	}
	if log == nil {
		log = slog.Default()
	}
	return &speechState{models: models, catalog: cat, log: log}
}

func (s *speechState) getConfig() pluginConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

func (s *speechState) setConfig(cfg pluginConfig) {
	s.mu.Lock()
	s.config = cfg
	s.mu.Unlock()
}

func (s *speechState) engineModels(eng engineConfig, kind map[string]serviceDef) []modelRef {
	svc := kind[eng.Service]
	return svc.modelRefs(svc.values(eng.Settings))
}

func (s *speechState) engineInfo(ctx context.Context, eng engineConfig, kind map[string]serviceDef) *pluginv1.VoiceEngineInfo {
	svc := kind[eng.Service]
	vals := svc.values(eng.Settings)
	ready := true
	for _, ref := range svc.modelRefs(vals) {
		if !s.models.ready(ctx, ref) {
			ready = false
			break
		}
	}
	name := eng.Name
	if name == "" {
		name = svc.displayName
	}
	return pluginv1.VoiceEngineInfo_builder{
		Id:        new(eng.ID),
		Name:      new(name),
		Service:   new(eng.Service),
		Enabled:   new(eng.Enabled),
		Languages: svc.langs(vals),
		Hints:     new(svc.hints),
		Ready:     new(ready),
	}.Build()
}

func (s *speechState) pick(ctx context.Context, engines []engineConfig, kind map[string]serviceDef, id, language string, isRecognizer bool) (engineConfig, serviceDef, error) {
	for _, e := range engines {
		if !e.Enabled || (id != "" && e.ID != id) {
			continue
		}
		info := s.engineInfo(ctx, e, kind)
		if info.GetReady() && (id != "" || speaks(info.GetLanguages(), language)) {
			return e, kind[e.Service], nil
		}
	}
	what := "voice"
	if isRecognizer {
		what = "recognizer"
	}
	if id != "" {
		return engineConfig{}, serviceDef{}, connect.Errorf(connect.CodeFailedPrecondition, "no %s %q is ready", what, id)
	}
	return engineConfig{}, serviceDef{}, connect.Errorf(connect.CodeFailedPrecondition, "no %s is ready for %q", what, language)
}

func (s *speechState) missing(ctx context.Context) []modelRef {
	cfg := s.getConfig()
	cat := s.catalog
	var refs []modelRef
	for _, e := range cfg.Recognizers {
		if e.Enabled {
			refs = append(refs, s.engineModels(e, cat.recognition)...)
		}
	}
	for _, e := range cfg.Voices {
		if e.Enabled {
			refs = append(refs, s.engineModels(e, cat.synthesis)...)
		}
	}
	hasTranscriber := false
	for _, e := range cfg.Transcribers {
		if e.Enabled {
			hasTranscriber = true
			refs = append(refs, s.engineModels(e, cat.transcription)...)
		}
	}
	if hasTranscriber {
		refs = append(refs, alignerModel)
	}
	seen := make(map[modelRef]bool, len(refs))
	var out []modelRef
	for _, r := range refs {
		if seen[r] {
			continue
		}
		seen[r] = true
		if !s.models.ready(ctx, r) {
			out = append(out, r)
		}
	}
	return out
}

func (s *speechState) warm(ctx context.Context) {
	cfg := s.getConfig()
	seen := make(map[modelRef]bool)
	for _, e := range cfg.Recognizers {
		if !e.Enabled {
			continue
		}
		for _, m := range s.engineModels(e, s.catalog.recognition) {
			if m.kind != "whisper" || seen[m] {
				continue
			}
			seen[m] = true
			if !s.models.ready(ctx, m) {
				continue
			}
			if err := s.models.speaches.load(ctx, m.name); err != nil {
				s.log.WarnContext(ctx, "warm whisper model", "model", m.name, "err", err)
			}
		}
	}
}

// sessionsService implements VoiceSessionServiceHandler and WebSocket dispatch.
type sessionsService struct {
	speech    *speechState
	makeAsker func(token string) asker
	makeSvcs  func(ctx context.Context, req *pluginv1.OpenVoiceSessionRequest) (sessionServices, error)
	runtimes  *voiceRuntimes
	log       *slog.Logger

	mu      sync.Mutex
	opened  map[string]*pluginv1.OpenVoiceSessionRequest
	running map[string]context.CancelFunc
}

var _ pluginv1connect.VoiceSessionServiceHandler = (*sessionsService)(nil)

func newSessionsService(makeAsker func(string) asker, speech *speechState, runtimes *voiceRuntimes, log *slog.Logger) *sessionsService {
	if log == nil {
		log = slog.Default()
	}
	ss := &sessionsService{
		speech:    speech,
		makeAsker: makeAsker,
		runtimes:  runtimes,
		log:       log,
		opened:    make(map[string]*pluginv1.OpenVoiceSessionRequest),
		running:   make(map[string]context.CancelFunc),
	}
	ss.makeSvcs = ss.servicesOf
	return ss
}

func (s *sessionsService) servicesOf(ctx context.Context, req *pluginv1.OpenVoiceSessionRequest) (sessionServices, error) {
	cfg := s.speech.getConfig()
	cat := s.speech.catalog
	lang := req.GetLanguage()

	rec, sttDef, err := s.speech.pick(ctx, cfg.Recognizers, cat.recognition, req.GetRecognizer(), lang, true)
	if err != nil {
		return sessionServices{}, err
	}
	voice, ttsDef, err := s.speech.pick(ctx, cfg.Voices, cat.synthesis, req.GetVoice(), lang, false)
	if err != nil {
		return sessionServices{}, err
	}
	var hints []string
	if sttDef.hints {
		hints = req.GetHints()
	}
	spec := sessionSpec{language: lang, hints: hints}
	sttProc, err := sttDef.make(sttDef.values(rec.Settings), spec, s.speech.models)
	if err != nil {
		return sessionServices{}, connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
	}
	ttsProc, err := ttsDef.make(ttsDef.values(voice.Settings), spec, s.speech.models)
	if err != nil {
		return sessionServices{}, connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
	}
	return sessionServices{stt: sttProc, tts: ttsProc}, nil
}

func (s *sessionsService) ListVoiceServices(ctx context.Context, _ *pluginv1.ListVoiceServicesRequest) (*pluginv1.ListVoiceServicesResponse, error) {
	cat := s.speech.catalog
	var services []*pluginv1.VoiceServiceInfo
	appendSvcs := func(order []string, kind map[string]serviceDef, recognizes bool) {
		for _, name := range order {
			v := kind[name]
			fields := make([]*pluginv1.SettingField, len(v.settings))
			for i, f := range v.settings {
				fields[i] = f.proto()
			}
			services = append(services, pluginv1.VoiceServiceInfo_builder{
				Name:        new(v.name),
				DisplayName: new(v.displayName),
				Recognizes:  new(recognizes),
				Settings:    fields,
			}.Build())
		}
	}
	appendSvcs(cat.recognitionOrder, cat.recognition, true)
	appendSvcs(cat.synthesisOrder, cat.synthesis, false)

	cfg := s.speech.getConfig()
	recognizers := make([]*pluginv1.VoiceEngineInfo, len(cfg.Recognizers))
	for i, e := range cfg.Recognizers {
		recognizers[i] = s.speech.engineInfo(ctx, e, cat.recognition)
	}
	voices := make([]*pluginv1.VoiceEngineInfo, len(cfg.Voices))
	for i, e := range cfg.Voices {
		voices[i] = s.speech.engineInfo(ctx, e, cat.synthesis)
	}
	return pluginv1.ListVoiceServicesResponse_builder{
		Services:    services,
		Recognizers: recognizers,
		Voices:      voices,
	}.Build(), nil
}

func (s *sessionsService) OpenVoiceSession(_ context.Context, req *pluginv1.OpenVoiceSessionRequest) (*pluginv1.OpenVoiceSessionResponse, error) {
	if req.GetSessionId() == "" || req.GetSessionToken() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a session needs its ID and token")
	}
	s.mu.Lock()
	s.opened[req.GetSessionId()] = req
	s.mu.Unlock()
	return pluginv1.OpenVoiceSessionResponse_builder{
		Path: new(voicePrefix + req.GetSessionId()),
	}.Build(), nil
}

func (s *sessionsService) CloseVoiceSession(_ context.Context, req *pluginv1.CloseVoiceSessionRequest) (*pluginv1.CloseVoiceSessionResponse, error) {
	s.mu.Lock()
	delete(s.opened, req.GetSessionId())
	cancel := s.running[req.GetSessionId()]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return &pluginv1.CloseVoiceSessionResponse{}, nil
}

func (s *sessionsService) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("session_id")
	if sessionID == "" {
		sessionID = strings.TrimPrefix(r.URL.Path, voicePrefix)
	}
	s.mu.Lock()
	opened := s.opened[sessionID]
	_, alreadyRunning := s.running[sessionID]
	s.mu.Unlock()

	conn, err := ws.Accept(w, r, &ws.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		s.log.Warn("accept voice websocket", "session", sessionID, "err", err)
		return
	}
	if opened == nil || alreadyRunning {
		_ = conn.Close(ws.StatusPolicyViolation, "invalid session")
		return
	}
	svcs, err := s.makeSvcs(r.Context(), opened)
	if err != nil {
		msg := err.Error()
		var ce *connect.Error
		if errors.As(err, &ce) {
			msg = ce.Message()
		}
		s.log.Warn("voice session unavailable", "session", sessionID, "err", msg)
		payload, _ := json.Marshal(map[string]any{"type": "error", "code": "unavailable", "message": msg})
		_ = conn.Write(r.Context(), ws.MessageText, payload)
		_ = conn.Close(ws.StatusInternalError, msg)
		return
	}

	var askCtx map[string]any
	if opened.GetContextJson() != "" {
		_ = json.Unmarshal([]byte(opened.GetContextJson()), &askCtx)
	}
	runCtx, cancel := context.WithCancel(r.Context())
	s.mu.Lock()
	s.running[sessionID] = cancel
	s.mu.Unlock()

	ask := s.makeAsker(opened.GetSessionToken())
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.running, sessionID)
		delete(s.opened, sessionID)
		s.mu.Unlock()
		_ = ask.close()
		_ = conn.Close(ws.StatusNormalClosure, "session ended")
	}()

	if err := runSession(runCtx, conn, ask, svcs, turnConfigFromRequest(opened, askCtx), runSessionOptions{
		sessionID: sessionID,
		runtimes:  s.runtimes,
		log:       s.log,
	}); err != nil && !errors.Is(err, context.Canceled) {
		s.log.Info("voice session ended", "session", sessionID, "err", err)
	}
}

// tasksService implements TaskRunnerServiceHandler for download-models.
type tasksService struct {
	speech *speechState
	host   pluginv1connect.HostServiceClient
	log    *slog.Logger
}

var _ pluginv1connect.TaskRunnerServiceHandler = (*tasksService)(nil)

func newTasksService(speech *speechState, hostHTTP *http.Client, log *slog.Logger) *tasksService {
	if log == nil {
		log = slog.Default()
	}
	var hostClient pluginv1connect.HostServiceClient
	if hostHTTP != nil {
		hostClient = pluginv1connect.NewHostServiceClient(guest.ConnectClient(hostHTTP, guest.HostURL))
	}
	return &tasksService{speech: speech, host: hostClient, log: log}
}

func (t *tasksService) download(ctx context.Context, progress progressFunc) ([]string, error) {
	missing := t.speech.missing(ctx)
	done, err := t.speech.models.download(ctx, missing, progress)
	t.speech.warm(ctx)
	return done, err
}

func (t *tasksService) reportProgress(ctx context.Context, fraction float64, status string) {
	if t.host == nil {
		return
	}
	if len(status) > 200 {
		status = status[:200]
	}
	_, err := t.host.ReportTaskProgress(ctx, pluginv1.ReportTaskProgressRequest_builder{
		TaskId:   new(downloadTaskID),
		Progress: new(fraction),
		Status:   new(status),
	}.Build())
	if err != nil {
		t.log.DebugContext(ctx, "report task progress", "err", err)
	}
}

func (t *tasksService) RunTask(ctx context.Context, req *pluginv1.RunTaskRequest) (*pluginv1.RunTaskResponse, error) {
	if req.GetTaskId() != downloadTaskID {
		return nil, connect.Errorf(connect.CodeNotFound, "no task %q", req.GetTaskId())
	}
	done, err := t.download(ctx, t.reportProgress)
	if err != nil {
		return nil, err
	}
	return pluginv1.RunTaskResponse_builder{
		Message: new(strings.Join(done, ", ")),
	}.Build(), nil
}

type pluginOptions struct {
	modelsDir string
	host      *http.Client
	log       *slog.Logger
}

// pipecatPlugin owns all services and implements PluginServiceHandler.
type pipecatPlugin struct {
	speech        *speechState
	sessions      *sessionsService
	transcription *transcriptionService
	tasks         *tasksService
	host          pluginv1connect.HostServiceClient
	runtimes      *voiceRuntimes
	log           *slog.Logger
}

var _ pluginv1connect.PluginServiceHandler = (*pipecatPlugin)(nil)

func newPlugin(ctx context.Context, o pluginOptions) (*pipecatPlugin, error) {
	log := o.log
	if log == nil {
		log = slog.Default()
	}
	speaches := newSpeachesClient(o.host, "", log)
	models := newModelsStore(o.modelsDir, speaches, log)
	speech := newSpeechState(models, defaultCatalog(), log)
	runtimes, err := newVoiceRuntimes(ctx)
	if err != nil {
		log.WarnContext(ctx, "voice WASM runtimes unavailable", "err", err)
	}
	makeAsker := func(token string) asker {
		return newAskClient(guest.HostURL, o.host, map[string]string{voiceSessionHeader: token})
	}
	sessions := newSessionsService(makeAsker, speech, runtimes, log)
	tasks := newTasksService(speech, o.host, log)
	transcription := newTranscriptionService(o.host, nil, models, speech.catalog, speech.getConfig, log)
	var hostClient pluginv1connect.HostServiceClient
	if o.host != nil {
		hostClient = pluginv1connect.NewHostServiceClient(guest.ConnectClient(o.host, guest.HostURL))
	}
	return &pipecatPlugin{
		speech:        speech,
		sessions:      sessions,
		transcription: transcription,
		tasks:         tasks,
		host:          hostClient,
		runtimes:      runtimes,
		log:           log,
	}, nil
}

func (p *pipecatPlugin) Describe(_ context.Context, _ *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{
		Manifest: pluginv1.Manifest_builder{
			Id:      new(ID),
			Version: new(Version),
		}.Build(),
	}.Build(), nil
}

func (p *pipecatPlugin) Configure(ctx context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	cfg, err := parseConfig(req.GetConfigJson(), p.speech.catalog)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "configuration: %v", err).WithCause(err)
	}
	p.speech.setConfig(cfg)
	p.speech.models.speaches.refresh(ctx)
	if len(p.speech.missing(ctx)) > 0 && p.host != nil {
		if _, err := p.host.StartTask(ctx, pluginv1.StartTaskRequest_builder{TaskId: new(downloadTaskID)}.Build()); err != nil {
			p.log.WarnContext(ctx, "host queued no download of the models", "err", err)
		}
	}
	go p.speech.warm(context.Background())
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *pipecatPlugin) Health(_ context.Context, _ *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: new(true)}.Build(), nil
}

func (p *pipecatPlugin) Shutdown(_ context.Context, _ *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	p.speech.models.mlx.close()
	return &pluginv1.ShutdownResponse{}, nil
}

func (p *pipecatPlugin) close(ctx context.Context) {
	p.speech.models.mlx.close()
	p.speech.models.aligner.release()
	p.speech.models.vocalSeparator.release()
	if p.runtimes != nil {
		p.runtimes.close(ctx)
	}
}

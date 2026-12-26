package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	ws "github.com/coder/websocket"
	"github.com/greatacademy/pipego/frames"
	"github.com/greatacademy/pipego/pipeline"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestTranscriptionFiltersAndSpans(t *testing.T) {
	if !isDoubtfulSegment(map[string]any{"compression_ratio": 3.0}) {
		t.Error("expected high compression_ratio to be doubtful")
	}
	if !isDoubtfulSegment(map[string]any{"avg_logprob": -2.5}) {
		t.Error("expected very low logprob to be doubtful")
	}
	if isDoubtfulSegment(map[string]any{"no_speech_prob": 0.9, "avg_logprob": -0.3}) {
		t.Error("high no_speech with strong logprob should not be doubtful")
	}
	if !isMadeUpText("Thanks for watching!") {
		t.Error("expected closing phrase to be made up")
	}
	if !isMadeUpText("はいはいはいはいはいはい") {
		t.Error("expected 6x repetition to be made up")
	}
	if isMadeUpText("はいはいはい") {
		t.Error("4x repetition should not be made up")
	}

	unc := uncoveredSpans(
		[]timeSpan{{0, 10}},
		[]timeSpan{{2, 5}},
		0.8, 25,
	)
	want := []timeSpan{{0, 2}, {5, 10}}
	if !slices.Equal(unc, want) {
		t.Errorf("uncoveredSpans = %v, want %v", unc, want)
	}
	packed := packSpans([]timeSpan{{0, 2}, {3, 5}, {10, 12}}, 12, 1.5, nil)
	if !slices.Equal(packed, []timeSpan{{0, 5}, {10, 12}}) {
		t.Errorf("packSpans = %v", packed)
	}
}

func TestTranscriptionEndToEnd(t *testing.T) {
	ctx := context.Background()
	pcm := make([]byte, sttRate*sttBytesPerSample*2) // 2s of silence
	audioSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(pcm)
	}))
	defer audioSrv.Close()

	whisperSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"language": "English",
			"segments": []map[string]any{
				{"start": 0.1, "end": 1.2, "text": "Hello Neo."},
				{"start": 1.3, "end": 1.9, "text": "Thank you for watching"},
			},
		})
	}))
	defer whisperSrv.Close()

	models := newModelsStore(t.TempDir(), nil, nil)
	cfg := pluginConfig{
		Transcribers: []engineConfig{
			{
				ID:      "t1",
				Service: "openai",
				Name:    "Cloud",
				Enabled: true,
				Settings: map[string]any{
					"base_url": whisperSrv.URL + "/v1",
					"model":    "whisper-1",
				},
			},
		},
	}
	svc := newTranscriptionService(audioSrv.Client(), whisperSrv.Client(), models, defaultCatalog(), func() pluginConfig { return cfg }, nil)

	listed, err := svc.ListTranscribers(ctx, &pluginv1.ListTranscribersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.GetTranscribers()) != 1 || !listed.GetTranscribers()[0].GetReady() {
		t.Fatalf("transcribers = %+v", listed.GetTranscribers())
	}

	resp, err := svc.TranscribeSpeech(ctx, pluginv1.TranscribeSpeechRequest_builder{
		Transcriber: new("t1"),
		Audio:       pluginv1.SpeechAudio_builder{Url: new(audioSrv.URL + "/audio")}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetLanguage() != "en" {
		t.Errorf("language = %q, want en", resp.GetLanguage())
	}
	if len(resp.GetSegments()) != 1 || resp.GetSegments()[0].GetText() != "Hello Neo." {
		t.Errorf("segments = %+v", resp.GetSegments())
	}

	det, err := svc.DetectSpeechLanguage(ctx, pluginv1.DetectSpeechLanguageRequest_builder{
		Transcriber: new("t1"),
		Audio:       pluginv1.SpeechAudio_builder{Url: new(audioSrv.URL + "/audio")}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if det.GetLanguage() != "en" {
		t.Errorf("detected = %q, want en", det.GetLanguage())
	}

	// Silence / hallucination-only clips must return "" so the caller tries another audio window
	// instead of accepting Whisper's default "en" prior.
	hallucSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"language": "English",
			"segments": []map[string]any{
				{"start": 0.0, "end": 1.5, "text": "Thank you for watching"},
			},
		})
	}))
	defer hallucSrv.Close()
	cfgHalluc := pluginConfig{
		Transcribers: []engineConfig{{
			ID: "t1", Service: "openai", Name: "Cloud", Enabled: true,
			Settings: map[string]any{"base_url": hallucSrv.URL + "/v1", "model": "whisper-1"},
		}},
	}
	svcHalluc := newTranscriptionService(audioSrv.Client(), hallucSrv.Client(), models, defaultCatalog(), func() pluginConfig { return cfgHalluc }, nil)
	detEmpty, err := svcHalluc.DetectSpeechLanguage(ctx, pluginv1.DetectSpeechLanguageRequest_builder{
		Transcriber: new("t1"),
		Audio:       pluginv1.SpeechAudio_builder{Url: new(audioSrv.URL + "/audio")}.Build(),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if detEmpty.GetLanguage() != "" {
		t.Errorf("detected on hallucination-only clip = %q, want empty", detEmpty.GetLanguage())
	}
}

func TestVoiceSessionWebSocketFlow(t *testing.T) {
	ctx := context.Background()
	models := newModelsStore(t.TempDir(), nil, nil)
	speech := newSpeechState(models, defaultCatalog(), nil)
	ask := newFakeAsk([]any{
		map[string]any{"answer": "Hello back."},
		map[string]any{"done": map[string]any{"answer": "Hello back.", "conversationId": "c1"}},
	})
	sess := newSessionsService(func(string) asker { return ask }, speech, nil, nil)

	// Fake passthrough STT and TTS that emits one PCM chunk per LLMTextFrame.
	sttProc := &passProcessor{}
	sttProc.BaseProcessor = pipeline.NewBaseProcessor("FakeSTT", func(ctx context.Context, f frames.Frame, dir pipeline.Direction) error {
		return sttProc.PushFrame(ctx, f, dir)
	})
	ttsProc := &passProcessor{}
	ttsProc.BaseProcessor = pipeline.NewBaseProcessor("FakeTTS", func(ctx context.Context, f frames.Frame, dir pipeline.Direction) error {
		if dir == pipeline.Downstream {
			if tf, ok := f.(*frames.LLMTextFrame); ok && tf.Text != "" {
				_ = ttsProc.PushFrame(ctx, frames.NewTTSAudioRawFrame(make([]byte, 960), outputSampleRate, 1), pipeline.Downstream)
			}
		}
		return ttsProc.PushFrame(ctx, f, dir)
	})
	sess.makeSvcs = func(context.Context, *pluginv1.OpenVoiceSessionRequest) (sessionServices, error) {
		return sessionServices{stt: sttProc, tts: ttsProc}, nil
	}

	openResp, err := sess.OpenVoiceSession(ctx, pluginv1.OpenVoiceSessionRequest_builder{
		SessionId:    new("sess123456"),
		SessionToken: new("tok-abc"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if openResp.GetPath() != "/_mavio/voice/sess123456" {
		t.Fatalf("path = %q", openResp.GetPath())
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET "+voicePrefix+"{session_id}", sess.handleWebSocket)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + openResp.GetPath()
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, _, err := ws.Dial(dialCtx, wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ws.StatusNormalClosure, "done")

	// Send a client text request.
	if err := conn.Write(dialCtx, ws.MessageText, []byte(`{"type":"text","text":"hello"}`)); err != nil {
		t.Fatal(err)
	}

	var gotReady, gotAnswer, gotAudio, gotEnd bool
	for !gotReady || !gotAnswer || !gotAudio || !gotEnd {
		typ, data, err := conn.Read(dialCtx)
		if err != nil {
			t.Fatalf("read ws (ready=%v answer=%v audio=%v end=%v): %v", gotReady, gotAnswer, gotAudio, gotEnd, err)
		}
		if typ == ws.MessageBinary {
			gotAudio = true
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal(data, &ev); err != nil {
			t.Fatal(err)
		}
		switch ev["type"] {
		case "ready":
			gotReady = true
		case "answer":
			if ev["text"] == "Hello back." {
				gotAnswer = true
			}
		case "end":
			if ev["status"] == "completed" {
				gotEnd = true
			}
		}
	}

	// Verify TaskRunnerService returns NotFound for unknown tasks.
	tasks := newTasksService(speech, nil, nil)
	if _, err := tasks.RunTask(ctx, pluginv1.RunTaskRequest_builder{TaskId: new("missing")}.Build()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("unknown task code = %v, want NotFound", connect.CodeOf(err))
	}
}

func TestVoiceRuntimesInit(t *testing.T) {
	ctx := context.Background()
	rt, err := newVoiceRuntimes(ctx)
	if err != nil {
		t.Fatalf("newVoiceRuntimes: %v", err)
	}
	defer rt.close(ctx)

	sess, err := rt.dsp.NewSession(ctx)
	if err != nil {
		t.Fatalf("dsp.NewSession: %v", err)
	}
	defer sess.Close(ctx)
	if err := sess.InitSileroVAD(ctx); err != nil {
		t.Fatalf("InitSileroVAD: %v", err)
	}
	conf, err := sess.VoiceConfidence(ctx, make([]byte, 512*2), 16000)
	if err != nil {
		t.Fatalf("VoiceConfidence: %v", err)
	}
	if conf < 0 || conf > 1 {
		t.Errorf("confidence = %f, want in [0, 1]", conf)
	}

	st, err := rt.smartTurn.NewAnalyzer(ctx, 0.5, nil)
	if err != nil {
		t.Fatalf("smartTurn.NewAnalyzer: %v", err)
	}
	defer st.Close(ctx)
	st.AppendAudio(make([]byte, 16000*2), 16000)
	pred, err := st.PredictEndOfTurn(ctx)
	if err != nil {
		t.Fatalf("PredictEndOfTurn: %v", err)
	}
	if pred.Probability < 0 || pred.Probability > 1 {
		t.Errorf("probability = %f, want in [0, 1]", pred.Probability)
	}
}

type passProcessor struct {
	*pipeline.BaseProcessor
}

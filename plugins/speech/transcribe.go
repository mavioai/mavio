// Subtitle transcription (SPEECH_TO_TEXT, docs/assistant.md §8.9): the
// transcribers of the plugin's settings, on Whisper in its speaches container
// or another OpenAI-compatible transcription API, answering verbose_json; one
// video at a time, so that voice sessions keep their latency.

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

const (
	sttRate             = 16000
	sttBytesPerSample   = 2
	sttChunkBytes       = 10 * 60 * sttRate * sttBytesPerSample
	sttDetectSeconds    = 30
	sttPromptChars      = 200
	sttCompressionRatio = 2.4
	sttNoSpeech         = 0.8
	sttNoSpeechLogprob  = -1.0
	sttLogprob          = -2.0

	sensitiveVADThreshold    = 0.30
	sensitiveVADNegThreshold = 0.18
	sensitiveMinSilenceMs    = 400
	sensitiveSpeechPadMs     = 300
	minQuietGap              = 0.8
	packLoudGap              = 1.5
	packQuietGap             = 3.0
	distilledMaxSpeechS      = 12.0
	standardMaxSpeechS       = 25.0
	batchGapS                = 30.5
	batchMaxClips            = 16
	quietJoinMaxS            = 28.0
	quietJoinGapS            = 0.5
	hallucinationRepeats     = 6
	modelIdleRelease         = 5 * time.Minute
)

var madeUpPhrases = []string{
	"ご視聴ありがとうございました",
	"チャンネル登録",
	"高評価",
	"字幕提供",
	"請不吝點贊",
	"请不吝点赞",
	"订阅",
	"字幕由",
	"字幕志愿者",
	"amara.org",
	"thank you for watching",
	"thanks for watching",
	"please subscribe",
	"subtitles by",
	"시청해주셔서 감사합니다",
	"구독과 좋아요",
}

type timeSpan struct {
	start float64
	end   float64
}

func isDoubtfulSegment(s map[string]any) bool {
	if ratio, ok := asFloat64(s["compression_ratio"]); ok && ratio > sttCompressionRatio {
		return true
	}
	if logprob, ok := asFloat64(s["avg_logprob"]); ok {
		if logprob < sttLogprob {
			return true
		}
		if noSpeech, ok := asFloat64(s["no_speech_prob"]); ok && noSpeech > sttNoSpeech {
			return logprob < sttNoSpeechLogprob
		}
	}
	return false
}

func isMadeUpText(text string) bool {
	plain := strings.ToLower(text)
	for _, p := range madeUpPhrases {
		if strings.Contains(plain, p) {
			return true
		}
	}
	var compact []rune
	for _, r := range plain {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			compact = append(compact, r)
		}
	}
	maxSize := len(compact) / hallucinationRepeats
	for size := 1; size <= maxSize; size++ {
		times := len(compact) / size
		if len(compact)-size*times >= size {
			continue
		}
		unit := compact[:size]
		match := true
		for t := 1; t < times; t++ {
			if !slices.Equal(compact[t*size:(t+1)*size], unit) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func isDistilledModel(model string) bool {
	low := strings.ToLower(model)
	return strings.Contains(low, "kotoba-whisper") || strings.Contains(low, "distil")
}

func uncoveredSpans(sensitive, covered []timeSpan, minLen, maxLen float64) []timeSpan {
	var out []timeSpan
	for _, s := range sensitive {
		parts := []timeSpan{s}
		for _, c := range covered {
			if c.end <= s.start || c.start >= s.end {
				continue
			}
			var next []timeSpan
			for _, p := range parts {
				if c.end <= p.start || c.start >= p.end {
					next = append(next, p)
				} else {
					if c.start > p.start {
						next = append(next, timeSpan{p.start, c.start})
					}
					if c.end < p.end {
						next = append(next, timeSpan{c.end, p.end})
					}
				}
			}
			parts = next
		}
		for _, p := range parts {
			a, b := p.start, p.end
			for b-a > maxLen {
				out = append(out, timeSpan{a, a + maxLen})
				a += maxLen
			}
			if b-a >= minLen {
				out = append(out, timeSpan{a, b})
			}
		}
	}
	return out
}

func packSpans(spans []timeSpan, maxLen, maxGap float64, avoid []timeSpan) []timeSpan {
	if len(spans) == 0 {
		return nil
	}
	ordered := slices.Clone(spans)
	slices.SortFunc(ordered, func(a, b timeSpan) int {
		if a.start < b.start {
			return -1
		}
		if a.start > b.start {
			return 1
		}
		if a.end < b.end {
			return -1
		}
		if a.end > b.end {
			return 1
		}
		return 0
	})
	out := []timeSpan{ordered[0]}
	for _, s := range ordered[1:] {
		last := &out[len(out)-1]
		bridged := false
		for _, c := range avoid {
			if c.start < s.start && c.end > last.end {
				bridged = true
				break
			}
		}
		if s.start-last.end <= maxGap && s.end-last.start <= maxLen && !bridged {
			if s.end > last.end {
				last.end = s.end
			}
		} else {
			out = append(out, s)
		}
	}
	return out
}

func trimPrompt(text string) string {
	runes := []rune(text)
	if len(runes) > sttPromptChars {
		runes = runes[len(runes)-sttPromptChars:]
	}
	return strings.TrimLeftFunc(string(runes), unicode.IsSpace)
}

func encodeWAV(pcm []byte) []byte {
	dataLen := uint32(len(pcm))
	out := make([]byte, 44+len(pcm))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], 36+dataLen)
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:24], 1) // mono
	binary.LittleEndian.PutUint32(out[24:28], sttRate)
	binary.LittleEndian.PutUint32(out[28:32], sttRate*sttBytesPerSample)
	binary.LittleEndian.PutUint16(out[32:34], sttBytesPerSample)
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], dataLen)
	copy(out[44:], pcm)
	return out
}

func secondsDuration(s float64) *durationpb.Duration {
	return durationpb.New(time.Duration(math.Round(s * float64(time.Second))))
}

func asFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

// transcriptionService implements SpeechToTextServiceHandler.
type transcriptionService struct {
	host       *http.Client
	cloud      *http.Client
	models     *modelsStore
	catalog    *serviceCatalog
	getConfig  func() pluginConfig
	log        *slog.Logger
	transcribe sync.Mutex

	timerMu    sync.Mutex
	alignTimer *time.Timer
	vocalTimer *time.Timer
}

var _ pluginv1connect.SpeechToTextServiceHandler = (*transcriptionService)(nil)

func newTranscriptionService(host, cloud *http.Client, models *modelsStore, cat *serviceCatalog, getConfig func() pluginConfig, log *slog.Logger) *transcriptionService {
	if cloud == nil {
		cloud = &http.Client{Timeout: 10 * time.Minute}
	}
	if cat == nil {
		cat = defaultCatalog()
	}
	if log == nil {
		log = slog.Default()
	}
	return &transcriptionService{
		host:      host,
		cloud:     cloud,
		models:    models,
		catalog:   cat,
		getConfig: getConfig,
		log:       log,
	}
}

func (t *transcriptionService) isReady(ctx context.Context, eng engineConfig) bool {
	svc, ok := t.catalog.transcription[eng.Service]
	if !ok {
		return false
	}
	vals := svc.values(eng.Settings)
	for _, ref := range svc.modelRefs(vals) {
		if !t.models.ready(ctx, ref) {
			return false
		}
	}
	return true
}

func (t *transcriptionService) ListTranscribers(ctx context.Context, _ *pluginv1.ListTranscribersRequest) (*pluginv1.ListTranscribersResponse, error) {
	services := make([]*pluginv1.TranscriptionServiceInfo, 0, len(t.catalog.transcriptionOrder))
	for _, name := range t.catalog.transcriptionOrder {
		s := t.catalog.transcription[name]
		fields := make([]*pluginv1.SettingField, len(s.settings))
		for i, f := range s.settings {
			fields[i] = f.proto()
		}
		services = append(services, pluginv1.TranscriptionServiceInfo_builder{
			Name:        new(s.name),
			DisplayName: new(s.displayName),
			Settings:    fields,
		}.Build())
	}

	cfg := t.getConfig()
	transcribers := make([]*pluginv1.TranscriberInfo, 0, len(cfg.Transcribers))
	for _, e := range cfg.Transcribers {
		svc := t.catalog.transcription[e.Service]
		vals := svc.values(e.Settings)
		name := e.Name
		if name == "" {
			name = svc.displayName
		}
		transcribers = append(transcribers, pluginv1.TranscriberInfo_builder{
			Id:         new(e.ID),
			Name:       new(name),
			Service:    new(e.Service),
			Enabled:    new(e.Enabled),
			Ready:      new(t.isReady(ctx, e)),
			Languages:  svc.langs(vals),
			Translates: new(true),
			Quality:    new(int32(svc.rank(vals))),
		}.Build())
	}
	return pluginv1.ListTranscribersResponse_builder{
		Services:     services,
		Transcribers: transcribers,
	}.Build(), nil
}

func (t *transcriptionService) findEngine(id string) (engineConfig, map[string]any, error) {
	for _, e := range t.getConfig().Transcribers {
		if e.ID == id && e.Enabled {
			svc := t.catalog.transcription[e.Service]
			return e, svc.values(e.Settings), nil
		}
	}
	return engineConfig{}, nil, connect.Errorf(connect.CodeNotFound, "no transcriber %q", id)
}

func (t *transcriptionService) fetchAudio(ctx context.Context, audio *pluginv1.SpeechAudio) ([]byte, error) {
	if audio == nil || audio.GetUrl() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "audio url is required")
	}
	u := audio.GetUrl()
	if strings.HasPrefix(u, "/") {
		u = guest.HostURL + u
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "read the audio: %v", err).WithCause(err)
	}
	resp, err := t.host.Do(req)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "read the audio: %v", err).WithCause(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, connect.Errorf(connect.CodeUnavailable, "read the audio: status %d", resp.StatusCode)
	}
	pcm, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "read the audio: %v", err).WithCause(err)
	}
	if audio.HasLimit() && audio.GetLimit() != nil {
		maxBytes := int(audio.GetLimit().AsDuration().Seconds()*sttRate) * sttBytesPerSample
		if maxBytes >= 0 && len(pcm) > maxBytes {
			pcm = pcm[:maxBytes]
		}
	}
	return pcm, nil
}

func (t *transcriptionService) resolveSettings(ctx context.Context, eng engineConfig, settings map[string]any) (map[string]any, error) {
	if eng.Service != containerName {
		return settings, nil
	}
	base, err := t.models.speaches.baseURL()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
	}
	model := strSetting(settings, "model")
	if !t.models.speaches.has(ctx, model) {
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "the Whisper model %s is not downloaded", model)
	}
	return map[string]any{
		"base_url":   base,
		"model":      model,
		"vad_filter": true,
	}, nil
}

func (t *transcriptionService) TranscribeSpeech(ctx context.Context, req *pluginv1.TranscribeSpeechRequest) (*pluginv1.TranscribeSpeechResponse, error) {
	eng, settings, err := t.findEngine(req.GetTranscriber())
	if err != nil {
		return nil, err
	}
	lang := ""
	if req.GetLanguage() != "" {
		lang = whisperCode(req.GetLanguage())
	}

	t.transcribe.Lock()
	defer t.transcribe.Unlock()

	pcm, err := t.fetchAudio(ctx, req.GetAudio())
	if err != nil {
		return nil, err
	}
	var vadPCM []byte
	if req.GetVocalSeparation() && len(pcm) > 0 {
		vadPCM = t.separateVocals(ctx, pcm)
	}
	if eng.Service == mlxServiceName {
		detected, segments, err := t.transcribeMLX(ctx, settings, pcm, lang, req.GetTranslate(), req.GetPrompt(), !req.GetTranslate(), vadPCM)
		if err != nil {
			return nil, err
		}
		return buildTranscribeResponse(detected, segments), nil
	}
	resolved, err := t.resolveSettings(ctx, eng, settings)
	if err != nil {
		return nil, err
	}
	detected, segments, err := t.transcribeOpenAI(ctx, resolved, pcm, lang, req.GetTranslate(), req.GetPrompt(), !req.GetTranslate(), false, vadPCM)
	if err != nil {
		return nil, err
	}
	return buildTranscribeResponse(detected, segments), nil
}

func buildTranscribeResponse(detected string, segments []timedSegment) *pluginv1.TranscribeSpeechResponse {
	protoSegs := make([]*pluginv1.SpeechSegment, 0, len(segments))
	for _, s := range segments {
		if s.text == "" {
			continue
		}
		words := make([]*pluginv1.SpeechWord, 0, len(s.words))
		for _, w := range s.words {
			if w.text == "" {
				continue
			}
			words = append(words, pluginv1.SpeechWord_builder{
				Start: secondsDuration(w.start),
				End:   secondsDuration(w.end),
				Text:  new(w.text),
			}.Build())
		}
		protoSegs = append(protoSegs, pluginv1.SpeechSegment_builder{
			Start: secondsDuration(s.start),
			End:   secondsDuration(s.end),
			Text:  new(s.text),
			Words: words,
		}.Build())
	}
	return pluginv1.TranscribeSpeechResponse_builder{
		Language: new(tagOf(detected)),
		Segments: protoSegs,
	}.Build()
}

func (t *transcriptionService) transcribeMLX(ctx context.Context, settings map[string]any, pcm []byte, language string, translate bool, prompt string, align bool, vadPCM []byte) (string, []timedSegment, error) {
	model := strSetting(settings, "model")
	if !t.models.mlx.modelReady(model) {
		return "", nil, connect.Errorf(connect.CodeFailedPrecondition, "the MLX Whisper model %s is not downloaded", model)
	}
	detected := ""
	var out []timedSegment
	totalBytes := max(len(pcm), 1)
	for offset := 0; offset < totalBytes; offset += sttChunkBytes {
		startSec := float64(offset) / (sttRate * sttBytesPerSample)
		endOff := min(offset+sttChunkBytes, len(pcm))
		chunk := pcm[offset:endOff]
		var vadChunk []byte
		if len(vadPCM) == len(pcm) && len(vadPCM) > 0 {
			vadChunk = vadPCM[offset:endOff]
		}
		d, said, err := t.models.mlx.transcribePCM(ctx, model, chunk, language, translate, prompt, vadChunk)
		if err != nil {
			return "", nil, connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
		}
		if detected == "" {
			detected = d
		}
		if align && len(said) > 0 {
			alignLang := language
			if alignLang == "" {
				alignLang = tagOf(detected)
			}
			said = t.alignSegments(chunk, said, alignLang)
		}
		for _, seg := range said {
			words := make([]timedWord, len(seg.words))
			for i, w := range seg.words {
				words[i] = timedWord{start: startSec + w.start, end: startSec + w.end, text: w.text}
			}
			out = append(out, timedSegment{
				start: startSec + seg.start,
				end:   startSec + seg.end,
				text:  seg.text,
				words: words,
			})
		}
	}
	return detected, out, nil
}

func (t *transcriptionService) DetectSpeechLanguage(ctx context.Context, req *pluginv1.DetectSpeechLanguageRequest) (*pluginv1.DetectSpeechLanguageResponse, error) {
	eng, settings, err := t.findEngine(req.GetTranscriber())
	if err != nil {
		return nil, err
	}

	t.transcribe.Lock()
	defer t.transcribe.Unlock()

	pcm, err := t.fetchAudio(ctx, req.GetAudio())
	if err != nil {
		return nil, err
	}
	maxBytes := sttDetectSeconds * sttRate * sttBytesPerSample
	if len(pcm) > maxBytes {
		pcm = pcm[:maxBytes]
	}
	if eng.Service == mlxServiceName {
		model := strSetting(settings, "model")
		if !t.models.mlx.modelReady(model) {
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "the MLX Whisper model %s is not downloaded", model)
		}
		detected, segs, err := t.models.mlx.transcribePCM(ctx, model, pcm, "", false, "", nil)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
		}
		if len(segs) == 0 {
			detected = ""
		}
		return pluginv1.DetectSpeechLanguageResponse_builder{
			Language: new(tagOf(detected)),
		}.Build(), nil
	}
	resolved, err := t.resolveSettings(ctx, eng, settings)
	if err != nil {
		return nil, err
	}
	detected, segs, err := t.transcribeOpenAI(ctx, resolved, pcm, "", false, "", false, true, nil)
	if err != nil {
		return nil, err
	}
	if len(segs) == 0 {
		detected = ""
	}
	return pluginv1.DetectSpeechLanguageResponse_builder{
		Language: new(tagOf(detected)),
	}.Build(), nil
}

func (t *transcriptionService) vadTimestamps(ctx context.Context, base string, wav []byte, threshold float64, negThreshold *float64, minSilenceMs int, maxSpeechS float64, speechPadMs int) ([]timeSpan, bool) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("threshold", strconv.FormatFloat(threshold, 'f', -1, 64))
	_ = mw.WriteField("min_silence_duration_ms", strconv.Itoa(minSilenceMs))
	_ = mw.WriteField("max_speech_duration_s", strconv.FormatFloat(maxSpeechS, 'f', -1, 64))
	_ = mw.WriteField("speech_pad_ms", strconv.Itoa(speechPadMs))
	if negThreshold != nil {
		_ = mw.WriteField("neg_threshold", strconv.FormatFloat(*negThreshold, 'f', -1, 64))
	}
	fw, err := mw.CreateFormFile("file", "audio.wav")
	if err != nil {
		return nil, false
	}
	_, _ = fw.Write(wav)
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/audio/speech/timestamps", &body)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := t.cloud.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var items []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, false
	}
	spans := make([]timeSpan, 0, len(items))
	for _, it := range items {
		s, ok1 := asFloat64(it["start"])
		e, ok2 := asFloat64(it["end"])
		if ok1 && ok2 && e > s {
			spans = append(spans, timeSpan{start: s / 1000.0, end: e / 1000.0})
		}
	}
	return spans, true
}

func (t *transcriptionService) isSilentChunk(ctx context.Context, base string, wav []byte) bool {
	spans, ok := t.vadTimestamps(ctx, base, wav, 0.5, nil, 160, 30, 400)
	return ok && len(spans) == 0
}

func (t *transcriptionService) postTranscription(ctx context.Context, endpoint, apiKey string, settings map[string]any, wav []byte, language string, translate bool, prompt string) (int, []byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	model := strSetting(settings, "model")
	_ = mw.WriteField("model", model)
	_ = mw.WriteField("response_format", "verbose_json")
	_ = mw.WriteField("stream", "false")
	_ = mw.WriteField("timestamp_granularities[]", "segment")
	if language != "" && !translate {
		_ = mw.WriteField("language", language)
	}
	if prompt != "" && !isDistilledModel(model) {
		_ = mw.WriteField("prompt", trimPrompt(prompt))
	}
	if vad, _ := settings["vad_filter"].(bool); vad {
		_ = mw.WriteField("vad_filter", "true")
		_ = mw.WriteField("without_timestamps", "false")
	}
	fw, err := mw.CreateFormFile("file", "audio.wav")
	if err != nil {
		return 0, nil, err
	}
	_, _ = fw.Write(wav)
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return 0, nil, connect.Errorf(connect.CodeUnavailable, "transcription: %v", err).WithCause(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := t.cloud.Do(req)
	if err != nil {
		return 0, nil, connect.Errorf(connect.CodeUnavailable, "transcription: %v", err).WithCause(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, connect.Errorf(connect.CodeUnavailable, "transcription: %v", err).WithCause(err)
	}
	return resp.StatusCode, raw, nil
}

func checkTranscriptionStatus(status int, raw []byte) error {
	if status == http.StatusOK {
		return nil
	}
	code := connect.CodeUnavailable
	switch status {
	case http.StatusUnauthorized:
		code = connect.CodeUnauthenticated
	case http.StatusForbidden:
		code = connect.CodePermissionDenied
	case http.StatusTooManyRequests:
		code = connect.CodeResourceExhausted
	}
	snippet := string(raw)
	if len(snippet) > 200 {
		snippet = snippet[:200]
	}
	return connect.Errorf(code, "transcription: %d %s", status, snippet)
}

func parseVerboseSegments(body map[string]any, clipDur, offsetS float64) []timedSegment {
	var said []timedSegment
	rawSegs, _ := body["segments"].([]any)
	for _, raw := range rawSegs {
		s, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		txt := strings.TrimSpace(strSetting(s, "text"))
		if txt == "" || isDoubtfulSegment(s) || isMadeUpText(txt) {
			continue
		}
		ss, _ := asFloat64(s["start"])
		se, _ := asFloat64(s["end"])
		segStart := max(0.0, min(ss, clipDur))
		segEnd := max(segStart, min(se, clipDur))
		var words []timedWord
		if rawWords, ok := s["words"].([]any); ok {
			for _, rw := range rawWords {
				wm, ok := rw.(map[string]any)
				if !ok {
					continue
				}
				wTxt := strings.TrimSpace(strSetting(wm, "word"))
				if wTxt == "" {
					wTxt = strings.TrimSpace(strSetting(wm, "text"))
				}
				ws, ok1 := asFloat64(wm["start"])
				we, ok2 := asFloat64(wm["end"])
				if wTxt == "" || !ok1 || !ok2 {
					continue
				}
				ws = max(0.0, min(ws, clipDur))
				we = max(ws, min(we, clipDur))
				words = append(words, timedWord{start: offsetS + ws, end: offsetS + we, text: wTxt})
			}
		}
		said = append(said, timedSegment{start: offsetS + segStart, end: offsetS + segEnd, text: txt, words: words})
	}
	if len(rawSegs) == 0 {
		if txt := strings.TrimSpace(strSetting(body, "text")); txt != "" && !isMadeUpText(txt) {
			said = append(said, timedSegment{start: offsetS, end: offsetS + clipDur, text: txt})
		}
	}
	return said
}

type clipLayout struct {
	bStart float64
	bEnd   float64
	orig   float64
	dur    float64
}

func (t *transcriptionService) transcribeQuietClips(ctx context.Context, endpoint, apiKey string, settings map[string]any, chunk []byte, clips []timeSpan, language string, translate bool, prompt string) (string, []timedSegment, error) {
	totalSamples := len(chunk) / sttBytesPerSample
	gap := make([]byte, int(quietJoinGapS*sttRate)*sttBytesPerSample)
	gapS := float64(len(gap)) / (sttRate * sttBytesPerSample)

	type sampleSpan struct{ lo, hi int }
	var groups [][]sampleSpan
	var cur []sampleSpan
	curDur := 0.0
	for _, c := range clips {
		lo := max(0, min(int(c.start*sttRate), totalSamples))
		hi := max(lo, min(int(c.end*sttRate), totalSamples))
		if hi <= lo {
			continue
		}
		dur := float64(hi-lo) / sttRate
		added := dur
		if len(cur) > 0 {
			added += gapS
		}
		if len(cur) > 0 && curDur+added > quietJoinMaxS {
			groups = append(groups, cur)
			cur = []sampleSpan{{lo, hi}}
			curDur = dur
		} else {
			cur = append(cur, sampleSpan{lo, hi})
			curDur += added
		}
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}

	detected := ""
	var said []timedSegment
	for _, group := range groups {
		var joined bytes.Buffer
		layout := make([]clipLayout, 0, len(group))
		cursor := 0.0
		for _, sp := range group {
			if joined.Len() > 0 {
				joined.Write(gap)
				cursor += gapS
			}
			sub := chunk[sp.lo*sttBytesPerSample : sp.hi*sttBytesPerSample]
			dur := float64(sp.hi-sp.lo) / sttRate
			layout = append(layout, clipLayout{cursor, cursor + dur, float64(sp.lo) / sttRate, dur})
			joined.Write(sub)
			cursor += dur
		}
		status, raw, err := t.postTranscription(ctx, endpoint, apiKey, settings, encodeWAV(joined.Bytes()), language, translate, prompt)
		if err != nil {
			return "", nil, err
		}
		if err := checkTranscriptionStatus(status, raw); err != nil {
			return "", nil, err
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			return "", nil, err
		}
		if detected == "" {
			detected = strSetting(body, "language")
		}
		if len(layout) == 1 {
			said = append(said, parseVerboseSegments(body, layout[0].dur, layout[0].orig)...)
		} else {
			for _, seg := range parseVerboseSegments(body, cursor, 0) {
				mid := (seg.start + seg.end) / 2.0
				for _, l := range layout {
					if mid >= l.bStart-quietJoinGapS && mid <= l.bEnd+quietJoinGapS {
						s := max(0.0, min(seg.start-l.bStart, l.dur))
						e := max(s, min(seg.end-l.bStart, l.dur))
						said = append(said, timedSegment{start: l.orig + s, end: l.orig + e, text: seg.text})
						break
					}
				}
			}
		}
	}
	return detected, said, nil
}

func (t *transcriptionService) transcribeBatchedClips(ctx context.Context, endpoint, apiKey string, settings map[string]any, chunk []byte, clips []timeSpan, language string, translate bool, prompt string) (string, []timedSegment, error) {
	if len(clips) <= 1 {
		return t.transcribeQuietClips(ctx, endpoint, apiKey, settings, chunk, clips, language, translate, prompt)
	}
	totalSamples := len(chunk) / sttBytesPerSample
	gap := make([]byte, int(batchGapS*sttRate)*sttBytesPerSample)
	gapS := float64(len(gap)) / (sttRate * sttBytesPerSample)

	detected := ""
	var said []timedSegment
	for batchStart := 0; batchStart < len(clips); batchStart += batchMaxClips {
		batchEnd := min(batchStart+batchMaxClips, len(clips))
		batch := clips[batchStart:batchEnd]
		var joined bytes.Buffer
		var layout []clipLayout
		cursor := 0.0
		for _, c := range batch {
			lo := max(0, min(int(c.start*sttRate), totalSamples))
			hi := max(lo, min(int(c.end*sttRate), totalSamples))
			if hi <= lo {
				continue
			}
			if joined.Len() > 0 {
				joined.Write(gap)
				cursor += gapS
			}
			sub := chunk[lo*sttBytesPerSample : hi*sttBytesPerSample]
			dur := float64(hi-lo) / sttRate
			layout = append(layout, clipLayout{cursor, cursor + dur, float64(lo) / sttRate, dur})
			joined.Write(sub)
			cursor += dur
		}
		if len(layout) == 0 {
			continue
		}
		status, raw, err := t.postTranscription(ctx, endpoint, apiKey, settings, encodeWAV(joined.Bytes()), language, translate, prompt)
		if err != nil {
			return "", nil, err
		}
		if err := checkTranscriptionStatus(status, raw); err != nil {
			return "", nil, err
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			return "", nil, err
		}
		if detected == "" {
			detected = strSetting(body, "language")
		}
		for _, seg := range parseVerboseSegments(body, cursor, 0) {
			mid := (seg.start + seg.end) / 2.0
			for _, l := range layout {
				if mid >= l.bStart-1.0 && mid <= l.bEnd+1.0 {
					s := max(0.0, min(seg.start-l.bStart, l.dur))
					e := max(s, min(seg.end-l.bStart, l.dur))
					said = append(said, timedSegment{start: l.orig + s, end: l.orig + e, text: seg.text})
					break
				}
			}
		}
	}
	return detected, said, nil
}

func (t *transcriptionService) transcribeOpenAI(ctx context.Context, settings map[string]any, pcm []byte, language string, translate bool, prompt string, align, detect bool, vadPCM []byte) (string, []timedSegment, error) {
	base := strings.TrimRight(strSetting(settings, "base_url"), "/")
	endpoint := base + "/audio/transcriptions"
	if translate {
		endpoint = base + "/audio/translations"
	}
	apiKey := strSetting(settings, "api_key")
	vadFilter, _ := settings["vad_filter"].(bool)
	distilled := isDistilledModel(strSetting(settings, "model"))
	useVADSplit := vadFilter && !translate && !detect
	negThresh := sensitiveVADNegThreshold

	detected := ""
	var out []timedSegment
	totalBytes := max(len(pcm), 1)
	for offset := 0; offset < totalBytes; offset += sttChunkBytes {
		startSec := float64(offset) / (sttRate * sttBytesPerSample)
		endOff := min(offset+sttChunkBytes, len(pcm))
		chunk := pcm[offset:endOff]
		chunkDur := float64(len(chunk)) / (sttRate * sttBytesPerSample)
		wav := encodeWAV(chunk)
		vadWav := wav
		if len(vadPCM) == len(pcm) && len(vadPCM) > 0 {
			vadWav = encodeWAV(vadPCM[offset:endOff])
		}

		var said []timedSegment
		usedDistilledClips := false

		if useVADSplit && distilled {
			loud, okL := t.vadTimestamps(ctx, base, vadWav, 0.5, nil, sensitiveMinSilenceMs, distilledMaxSpeechS, sensitiveSpeechPadMs)
			sens, okS := t.vadTimestamps(ctx, base, vadWav, sensitiveVADThreshold, &negThresh, sensitiveMinSilenceMs, distilledMaxSpeechS, sensitiveSpeechPadMs)
			if okL && okS {
				usedDistilledClips = true
				packedLoud := packSpans(loud, distilledMaxSpeechS, packLoudGap, nil)
				quiet := packSpans(uncoveredSpans(sens, loud, minQuietGap, distilledMaxSpeechS), distilledMaxSpeechS, packQuietGap, loud)
				if len(packedLoud) > 0 {
					d, loudSaid, err := t.transcribeBatchedClips(ctx, endpoint, apiKey, settings, chunk, packedLoud, language, translate, prompt)
					if err != nil {
						return "", nil, err
					}
					if detected == "" {
						detected = d
					}
					said = append(said, loudSaid...)
				}
				if len(quiet) > 0 {
					d, quietSaid, err := t.transcribeQuietClips(ctx, endpoint, apiKey, settings, chunk, quiet, language, translate, prompt)
					if err != nil {
						return "", nil, err
					}
					if detected == "" {
						detected = d
					}
					said = append(said, quietSaid...)
				}
				sortTimedSegments(said)
			}
		}

		if !usedDistilledClips {
			status, raw, err := t.postTranscription(ctx, endpoint, apiKey, settings, wav, language, translate, prompt)
			if err != nil {
				return "", nil, err
			}
			silentChunk := false
			if status == http.StatusInternalServerError && vadFilter && t.isSilentChunk(ctx, base, wav) {
				silentChunk = true
			} else {
				if err := checkTranscriptionStatus(status, raw); err != nil {
					return "", nil, err
				}
				var body map[string]any
				if err := json.Unmarshal(raw, &body); err != nil {
					return "", nil, err
				}
				if detected == "" {
					detected = strSetting(body, "language")
				}
				said = parseVerboseSegments(body, chunkDur, 0)
			}

			if useVADSplit {
				if sens, okS := t.vadTimestamps(ctx, base, vadWav, sensitiveVADThreshold, &negThresh, sensitiveMinSilenceMs, standardMaxSpeechS, sensitiveSpeechPadMs); okS && len(sens) > 0 {
					var covered []timeSpan
					okC := true
					if !silentChunk {
						covered, okC = t.vadTimestamps(ctx, base, vadWav, 0.5, nil, 160, 30, 400)
					}
					if okC {
						already := make([]timeSpan, len(said))
						for i, seg := range said {
							already[i] = timeSpan{seg.start, seg.end}
						}
						combined := append(slices.Clone(covered), already...)
						quiet := packSpans(uncoveredSpans(sens, combined, minQuietGap, standardMaxSpeechS), standardMaxSpeechS, packQuietGap, covered)
						if len(quiet) > 0 {
							d, extra, err := t.transcribeQuietClips(ctx, endpoint, apiKey, settings, chunk, quiet, language, translate, prompt)
							if err != nil {
								return "", nil, err
							}
							if detected == "" {
								detected = d
							}
							said = append(said, extra...)
							sortTimedSegments(said)
						}
					}
				}
			}
		}

		if align && len(said) > 0 {
			alignLang := language
			if alignLang == "" {
				alignLang = tagOf(detected)
			}
			said = t.alignSegments(chunk, said, alignLang)
		}

		for _, seg := range said {
			words := make([]timedWord, len(seg.words))
			for i, w := range seg.words {
				words[i] = timedWord{start: startSec + w.start, end: startSec + w.end, text: w.text}
			}
			out = append(out, timedSegment{
				start: startSec + seg.start,
				end:   startSec + seg.end,
				text:  seg.text,
				words: words,
			})
		}
	}
	return detected, out, nil
}

func sortTimedSegments(segs []timedSegment) {
	slices.SortFunc(segs, func(a, b timedSegment) int {
		if a.start < b.start {
			return -1
		}
		if a.start > b.start {
			return 1
		}
		if a.end < b.end {
			return -1
		}
		if a.end > b.end {
			return 1
		}
		return 0
	})
}

func (t *transcriptionService) alignSegments(pcm []byte, said []timedSegment, language string) []timedSegment {
	if language == "" || !t.models.aligner.ready() {
		return said
	}
	t.timerMu.Lock()
	if t.alignTimer != nil {
		t.alignTimer.Stop()
	}
	t.timerMu.Unlock()
	defer func() {
		t.timerMu.Lock()
		t.alignTimer = time.AfterFunc(modelIdleRelease, t.models.aligner.release)
		t.timerMu.Unlock()
	}()
	aligned, err := t.models.aligner.align(pcm, said, language)
	if err != nil {
		t.log.Warn("aligning transcription failed", "err", err)
		return said
	}
	return aligned
}

func (t *transcriptionService) separateVocals(ctx context.Context, pcm []byte) []byte {
	sep := t.models.vocalSeparator
	if !sep.ready() {
		if _, err := t.models.download(ctx, []modelRef{vocalSeparatorModel}, nil); err != nil {
			t.log.WarnContext(ctx, "downloading vocal separator failed, using raw audio", "err", err)
			return pcm
		}
	}
	if !sep.ready() {
		return pcm
	}
	t.timerMu.Lock()
	if t.vocalTimer != nil {
		t.vocalTimer.Stop()
	}
	t.timerMu.Unlock()
	defer func() {
		t.timerMu.Lock()
		t.vocalTimer = time.AfterFunc(modelIdleRelease, sep.release)
		t.timerMu.Unlock()
	}()
	out, err := sep.separate(pcm)
	if err != nil {
		t.log.WarnContext(ctx, "vocal separation failed, using raw audio", "err", err)
		return pcm
	}
	return out
}

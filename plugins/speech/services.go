// The recognition, synthesis and transcription services the plugin bundles
// (docs/assistant.md §8.7, §8.9): their settings and Pipego constructors.

package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/greatacademy/pipego/pipeline"
	"github.com/greatacademy/pipego/providers/assemblyai"
	"github.com/greatacademy/pipego/providers/cartesia"
	"github.com/greatacademy/pipego/providers/deepgram"
	"github.com/greatacademy/pipego/providers/elevenlabs"
	"github.com/greatacademy/pipego/providers/google"
	"github.com/greatacademy/pipego/providers/openai"
	"github.com/greatacademy/pipego/providers/speechextra"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const (
	maxHints          = 100
	kokoroSpeachesID  = "speaches-ai/Kokoro-82M-v1.0-ONNX"
	piperSpeachesPref = "speaches-ai/piper-"
)

type settingOption struct {
	value any
	label string
}

type settingField struct {
	name     string
	label    string
	help     string
	typ      string // "text", "number", "select", "multi_select", "checkbox"
	def      any
	options  []settingOption
	secret   bool
	advanced bool
}

func (f settingField) proto() *pluginv1.SettingField {
	fieldType := pluginv1.SettingFieldType_SETTING_FIELD_TYPE_TEXT
	switch f.typ {
	case "number":
		fieldType = pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER
	case "select":
		fieldType = pluginv1.SettingFieldType_SETTING_FIELD_TYPE_SELECT
	case "multi_select":
		fieldType = pluginv1.SettingFieldType_SETTING_FIELD_TYPE_MULTI_SELECT
	case "checkbox":
		fieldType = pluginv1.SettingFieldType_SETTING_FIELD_TYPE_CHECKBOX
	}
	var defJSON string
	if f.def != nil {
		if raw, err := json.Marshal(f.def); err == nil {
			defJSON = string(raw)
		}
	}
	opts := make([]*pluginv1.SettingFieldOption, 0, len(f.options))
	for _, o := range f.options {
		raw, _ := json.Marshal(o.value)
		opts = append(opts, pluginv1.SettingFieldOption_builder{
			ValueJson: new(string(raw)),
			Label:     new(o.label),
		}.Build())
	}
	return pluginv1.SettingField_builder{
		Name:        new(f.name),
		Label:       new(f.label),
		HelpText:    new(f.help),
		Type:        fieldType.Enum(),
		DefaultJson: new(defJSON),
		Options:     opts,
		Advanced:    new(f.advanced),
		Secret:      new(f.secret),
	}.Build()
}

// sessionSpec is what a session's services are made for.
type sessionSpec struct {
	language string
	hints    []string
}

// serviceDef describes a recognition, synthesis, or transcription service.
type serviceDef struct {
	name        string
	displayName string
	settings    []settingField
	hints       bool
	make        func(settings map[string]any, session sessionSpec, models *modelsStore) (pipeline.Processor, error)
	models      func(settings map[string]any) []modelRef
	languages   func(settings map[string]any) []string
	quality     func(settings map[string]any) int
}

func (s serviceDef) values(raw map[string]any) map[string]any {
	out := make(map[string]any, len(s.settings)+len(raw))
	for _, f := range s.settings {
		if f.def != nil {
			out[f.name] = f.def
		}
	}
	for k, v := range raw {
		if v == nil {
			continue
		}
		if str, ok := v.(string); ok && str == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func (s serviceDef) modelRefs(settings map[string]any) []modelRef {
	if s.models == nil {
		return nil
	}
	return s.models(settings)
}

func (s serviceDef) langs(settings map[string]any) []string {
	if s.languages == nil {
		return nil
	}
	return s.languages(settings)
}

func (s serviceDef) rank(settings map[string]any) int {
	if s.quality == nil {
		return 0
	}
	return s.quality(settings)
}

type serviceCatalog struct {
	recognitionOrder   []string
	recognition        map[string]serviceDef
	synthesisOrder     []string
	synthesis          map[string]serviceDef
	transcriptionOrder []string
	transcription      map[string]serviceDef
}

var (
	whisperModelOptions = []settingOption{
		{"deepdml/faster-whisper-large-v3-turbo-ct2", "large-v3-turbo (1.6 GB)"},
		{"kotoba-tech/kotoba-whisper-v2.0-faster", "kotoba-whisper-v2.0, Japanese (1.5 GB)"},
		{"Systran/faster-whisper-large-v3", "large-v3 (3 GB)"},
		{"Systran/faster-whisper-medium", "medium (1.5 GB)"},
		{"Systran/faster-whisper-small", "small (480 MB)"},
		{"Systran/faster-whisper-base", "base (145 MB)"},
		{"Systran/faster-whisper-tiny", "tiny (75 MB)"},
	}

	whisperQuality = map[string]int{
		"Systran/faster-whisper-tiny":               1,
		"Systran/faster-whisper-base":               2,
		"Systran/faster-whisper-small":              3,
		"Systran/faster-whisper-medium":             4,
		"deepdml/faster-whisper-large-v3-turbo-ct2": 5,
		"kotoba-tech/kotoba-whisper-v2.0-faster":    5,
		"Systran/faster-whisper-large-v3":           6,
	}

	whisperModelLanguages = map[string][]string{
		"kotoba-tech/kotoba-whisper-v2.0-faster": {"ja"},
	}

	apiKeySetting = settingField{name: "api_key", label: "API key", typ: "text", secret: true}

	whisperSettings = []settingField{
		{
			name:    "model",
			label:   "Model",
			help:    "Larger models transcribe better. small and the smaller ones are for English: they mishear or leave out much of other languages.",
			typ:     "select",
			def:     whisperModelOptions[0].value,
			options: whisperModelOptions,
		},
	}

	openaiSettings = []settingField{
		{
			name:  "base_url",
			label: "Base URL",
			help:  "The API's base URL, such as that of speaches or Groq",
			typ:   "text",
			def:   "https://api.openai.com/v1",
		},
		apiKeySetting,
	}

	googleSettings = []settingField{
		{
			name:   "credentials",
			label:  "Service account key",
			help:   "The JSON key of a Google Cloud service account",
			typ:    "text",
			secret: true,
		},
		{
			name:     "location",
			label:    "Location",
			typ:      "text",
			def:      "global",
			advanced: true,
		},
	}

	transcriberLanguagesSetting = settingField{
		name:  "languages",
		label: "Languages",
		help:  "The languages it transcribes, BCP 47 tags separated by commas such as ja; empty for any, or for those of its model. A transcriber for a language is used for it rather than one for any.",
		typ:   "text",
	}
)

func strSetting(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func clippedHints(hints []string) []string {
	if len(hints) > maxHints {
		return hints[:maxHints]
	}
	return hints
}

func hintPrompt(hints []string) string {
	h := clippedHints(hints)
	if len(h) == 0 {
		return ""
	}
	return strings.Join(h, ", ")
}

func transcriberLanguages(settings map[string]any) []string {
	raw := strSetting(settings, "languages")
	var named []string
	for _, part := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(part); t != "" {
			named = append(named, t)
		}
	}
	if len(named) > 0 {
		return named
	}
	if langs, ok := whisperModelLanguages[strSetting(settings, "model")]; ok {
		return append([]string(nil), langs...)
	}
	return nil
}

func defaultCatalog() *serviceCatalog {
	kokoroOpts := make([]settingOption, len(kokoroVoices))
	for i, v := range kokoroVoices {
		kokoroOpts[i] = settingOption{value: v, label: v}
	}
	piperOpts := make([]settingOption, len(piperVoices))
	for i, v := range piperVoices {
		piperOpts[i] = settingOption{value: v.name, label: fmt.Sprintf("%s (%d MB)", v.name, v.mb)}
	}

	rec := []serviceDef{
		{
			name:        containerName,
			displayName: "Speaches",
			settings:    whisperSettings,
			hints:       true,
			models:      func(s map[string]any) []modelRef { return []modelRef{whisperModel(strSetting(s, "model"))} },
			make: func(s map[string]any, sess sessionSpec, models *modelsStore) (pipeline.Processor, error) {
				base, err := models.speaches.baseURL()
				if err != nil {
					return nil, err
				}
				return openai.NewWhisperSTTService(openai.WhisperSTTConfig{
					APIKey:     "none",
					BaseURL:    base,
					Model:      strSetting(s, "model"),
					Language:   whisperCode(sess.language),
					Prompt:     hintPrompt(sess.hints),
					SampleRate: inputSampleRate,
				}), nil
			},
		},
		{
			name:        "openai",
			displayName: "OpenAI-compatible",
			settings:    append(append([]settingField(nil), openaiSettings...), settingField{name: "model", label: "Model", typ: "text", def: "gpt-4o-transcribe"}),
			hints:       true,
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				key := strSetting(s, "api_key")
				if key == "" {
					key = "none"
				}
				return openai.NewWhisperSTTService(openai.WhisperSTTConfig{
					APIKey:     key,
					BaseURL:    strSetting(s, "base_url"),
					Model:      strSetting(s, "model"),
					Language:   whisperCode(sess.language),
					Prompt:     hintPrompt(sess.hints),
					SampleRate: inputSampleRate,
				}), nil
			},
		},
		{
			name:        "deepgram",
			displayName: "Deepgram",
			settings:    []settingField{apiKeySetting, {name: "model", label: "Model", typ: "text", def: "nova-3"}},
			hints:       true,
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				lang := sess.language
				if lang == "" {
					lang = "multi"
				}
				return deepgram.NewSTTService(deepgram.STTConfig{
					APIKey:     strSetting(s, "api_key"),
					Model:      strSetting(s, "model"),
					Language:   lang,
					SampleRate: inputSampleRate,
					Keyterms:   clippedHints(sess.hints),
				}), nil
			},
		},
		{
			name:        "cartesia",
			displayName: "Cartesia",
			settings: []settingField{
				apiKeySetting,
				{name: "model", label: "Model", help: "Only the ink-2 models take the users' hints", typ: "text", def: "ink-whisper"},
			},
			hints: true,
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				model := strSetting(s, "model")
				var keyterms []string
				if strings.HasPrefix(model, "ink-2") || strings.HasPrefix(model, "ink-preview") {
					keyterms = clippedHints(sess.hints)
				}
				return cartesia.NewSTTService(cartesia.STTConfig{
					APIKey:     strSetting(s, "api_key"),
					Model:      model,
					Language:   sess.language,
					SampleRate: inputSampleRate,
					Keyterms:   keyterms,
				}), nil
			},
		},
		{
			name:        "elevenlabs",
			displayName: "ElevenLabs",
			settings:    []settingField{apiKeySetting, {name: "model", label: "Model", typ: "text", def: "scribe_v2_realtime"}},
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				return elevenlabs.NewSTTService(elevenlabs.STTConfig{
					APIKey:     strSetting(s, "api_key"),
					Model:      strSetting(s, "model"),
					Language:   sess.language,
					SampleRate: inputSampleRate,
				}), nil
			},
		},
		{
			name:        "assemblyai",
			displayName: "AssemblyAI",
			settings:    []settingField{apiKeySetting, {name: "model", label: "Model", typ: "text", def: "universal-3-6-pro"}},
			hints:       true,
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				return assemblyai.NewSTTService(assemblyai.STTConfig{
					APIKey:         strSetting(s, "api_key"),
					Model:          strSetting(s, "model"),
					Language:       sess.language,
					KeytermsPrompt: clippedHints(sess.hints),
					SampleRate:     inputSampleRate,
				}), nil
			},
		},
		{
			name:        "soniox",
			displayName: "Soniox",
			settings:    []settingField{apiKeySetting, {name: "model", label: "Model", typ: "text", def: "stt-rt-v5"}},
			hints:       true,
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				var langHints []string
				if sess.language != "" {
					langHints = []string{sess.language}
				}
				return speechextra.NewSonioxRealtimeSTT(speechextra.SonioxRealtimeSTTConfig{
					APIKey:        strSetting(s, "api_key"),
					Model:         strSetting(s, "model"),
					LanguageHints: langHints,
					ContextTerms:  clippedHints(sess.hints),
					SampleRate:    inputSampleRate,
				}), nil
			},
		},
		{
			name:        "speechmatics",
			displayName: "Speechmatics",
			settings:    []settingField{apiKeySetting},
			hints:       true,
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				lang := sess.language
				if lang == "" {
					lang = "en"
				}
				return speechextra.NewSpeechmaticsRealtimeSTT(speechextra.SpeechmaticsRealtimeSTTConfig{
					APIKey:          strSetting(s, "api_key"),
					Language:        lang,
					AdditionalVocab: clippedHints(sess.hints),
					SampleRate:      inputSampleRate,
				}), nil
			},
		},
		{
			name:        "google",
			displayName: "Google Cloud",
			settings:    append(append([]settingField(nil), googleSettings...), settingField{name: "model", label: "Model", typ: "text", def: "latest_long"}),
			hints:       true,
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				langs := []string{"en-US"}
				if sess.language != "" {
					langs = []string{sess.language}
				}
				return google.NewSTTService(google.STTConfig{
					CloudCredentials: google.CloudCredentials{CredentialsJSON: []byte(strSetting(s, "credentials"))},
					Location:         strSetting(s, "location"),
					Model:            strSetting(s, "model"),
					Languages:        langs,
					PhraseSets:       clippedHints(sess.hints),
					SampleRate:       inputSampleRate,
				})
			},
		},
	}

	syn := []serviceDef{
		{
			name:        "kokoro",
			displayName: "Kokoro",
			settings: []settingField{
				{
					name:    "voice",
					label:   "Voices",
					help:    "Kokoro voices, named after their language: af_heart American English, bf_emma British, zf_xiaobei Mandarin, jf_alpha Japanese…; a session speaks with the first of its language",
					typ:     "multi_select",
					def:     kokoroDefaultVoices,
					options: kokoroOpts,
				},
			},
			models:    func(_ map[string]any) []modelRef { return []modelRef{speachesModel(kokoroSpeachesID)} },
			languages: func(s map[string]any) []string { return voiceLanguages(s["voice"], kokoroLanguage) },
			make: func(s map[string]any, sess sessionSpec, models *modelsStore) (pipeline.Processor, error) {
				base, err := models.speaches.baseURL()
				if err != nil {
					return nil, err
				}
				voice := pickVoice(s["voice"], kokoroLanguage, sess.language)
				return openai.NewTTSService(openai.TTSConfig{
					APIKey:        "none",
					BaseURL:       base,
					Model:         kokoroSpeachesID,
					Voice:         voice,
					SampleRate:    outputSampleRate,
					TextTransform: spokenText,
				}), nil
			},
		},
		{
			name:        "openai",
			displayName: "OpenAI-compatible",
			settings: append(append([]settingField(nil), openaiSettings...),
				settingField{name: "model", label: "Model", typ: "text", def: "gpt-4o-mini-tts"},
				settingField{name: "voice", label: "Voice", typ: "text", def: "alloy"},
			),
			make: func(s map[string]any, _ sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				key := strSetting(s, "api_key")
				if key == "" {
					key = "none"
				}
				return openai.NewTTSService(openai.TTSConfig{
					APIKey:        key,
					BaseURL:       strSetting(s, "base_url"),
					Model:         strSetting(s, "model"),
					Voice:         strSetting(s, "voice"),
					SampleRate:    outputSampleRate,
					TextTransform: spokenText,
				}), nil
			},
		},
		{
			name:        "deepgram",
			displayName: "Deepgram",
			settings:    []settingField{apiKeySetting, {name: "voice", label: "Voice", typ: "text", def: "aura-2-helena-en"}},
			make: func(s map[string]any, _ sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				return deepgram.NewTTSService(deepgram.TTSConfig{
					APIKey:        strSetting(s, "api_key"),
					Model:         strSetting(s, "voice"),
					SampleRate:    outputSampleRate,
					TextTransform: spokenText,
				}), nil
			},
		},
		{
			name:        "cartesia",
			displayName: "Cartesia",
			settings: []settingField{
				apiKeySetting,
				{name: "model", label: "Model", typ: "text", def: "sonic-3"},
				{name: "voice", label: "Voice", help: "The voice's ID", typ: "text"},
			},
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				return cartesia.NewTTSService(cartesia.TTSConfig{
					APIKey:        strSetting(s, "api_key"),
					ModelID:       strSetting(s, "model"),
					VoiceID:       strSetting(s, "voice"),
					Language:      sess.language,
					SampleRate:    outputSampleRate,
					TextTransform: spokenText,
				}), nil
			},
		},
		{
			name:        "elevenlabs",
			displayName: "ElevenLabs",
			settings: []settingField{
				apiKeySetting,
				{name: "model", label: "Model", typ: "text", def: "eleven_flash_v2_5"},
				{name: "voice", label: "Voice", help: "The voice's ID", typ: "text"},
			},
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				return elevenlabs.NewTTSService(elevenlabs.TTSConfig{
					APIKey:        strSetting(s, "api_key"),
					ModelID:       strSetting(s, "model"),
					VoiceID:       strSetting(s, "voice"),
					Language:      sess.language,
					SampleRate:    outputSampleRate,
					TextTransform: spokenText,
				}), nil
			},
		},
		{
			name:        "piper",
			displayName: "Piper",
			settings: []settingField{
				{
					name:    "voice",
					label:   "Voices",
					help:    "Piper voices, named after their language: en_US-lessac-medium, zh_CN-huayan-medium, de_DE-thorsten-medium…; each is downloaded, and a session speaks with the first of its language",
					typ:     "multi_select",
					def:     []string{"en_US-lessac-medium"},
					options: piperOpts,
				},
			},
			models: func(s map[string]any) []modelRef {
				vs := parseVoices(s["voice"])
				refs := make([]modelRef, len(vs))
				for i, v := range vs {
					refs[i] = speachesModel(piperSpeachesPref + v)
				}
				return refs
			},
			languages: func(s map[string]any) []string { return voiceLanguages(s["voice"], piperLanguage) },
			make: func(s map[string]any, sess sessionSpec, models *modelsStore) (pipeline.Processor, error) {
				base, err := models.speaches.baseURL()
				if err != nil {
					return nil, err
				}
				voice := pickVoice(s["voice"], piperLanguage, sess.language)
				return openai.NewTTSService(openai.TTSConfig{
					APIKey:        "none",
					BaseURL:       base,
					Model:         piperSpeachesPref + voice,
					Voice:         voice,
					SampleRate:    outputSampleRate,
					TextTransform: spokenText,
				}), nil
			},
		},
		{
			name:        "soniox",
			displayName: "Soniox",
			settings: []settingField{
				apiKeySetting,
				{name: "model", label: "Model", typ: "text", def: "tts-rt-v2"},
				{name: "voice", label: "Voice", typ: "text", def: "Bryce"},
			},
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				return speechextra.NewSonioxTTS(speechextra.SonioxTTSConfig{
					APIKey:        strSetting(s, "api_key"),
					Model:         strSetting(s, "model"),
					Voice:         strSetting(s, "voice"),
					Language:      sess.language,
					SampleRate:    outputSampleRate,
					TextTransform: spokenText,
				}), nil
			},
		},
		{
			name:        "google",
			displayName: "Google Cloud",
			settings: append(append([]settingField(nil), googleSettings...),
				settingField{
					name:  "voice",
					label: "Voice",
					help:  "A Chirp 3 HD voice, named after its language: en-US-Chirp3-HD-Charon, cmn-CN-Chirp3-HD-Aoede…",
					typ:   "text",
					def:   "en-US-Chirp3-HD-Charon",
				},
			),
			languages: func(s map[string]any) []string {
				if lang := googleLanguage(strSetting(s, "voice")); lang != "" {
					return []string{lang}
				}
				return nil
			},
			make: func(s map[string]any, sess sessionSpec, _ *modelsStore) (pipeline.Processor, error) {
				voice := strSetting(s, "voice")
				lang := googleLanguage(voice)
				if lang == "" {
					lang = sess.language
				}
				if lang == "" {
					lang = "en-US"
				}
				return google.NewTTSService(google.TTSConfig{
					CloudCredentials: google.CloudCredentials{CredentialsJSON: []byte(strSetting(s, "credentials"))},
					Location:         strSetting(s, "location"),
					Voice:            voice,
					Language:         lang,
					SampleRate:       outputSampleRate,
					TextTransform:    spokenText,
				})
			},
		},
	}

	trans := make([]serviceDef, 0, 3)
	if mlxWhisperSupported() {
		trans = append(trans, serviceDef{
			name:        mlxServiceName,
			displayName: "Whisper (MLX)",
			settings:    append(append([]settingField(nil), mlxSettings...), transcriberLanguagesSetting),
			models:      func(s map[string]any) []modelRef { return []modelRef{mlxWhisperModel(strSetting(s, "model"))} },
			languages:   transcriberLanguages,
			quality:     func(s map[string]any) int { return mlxQuality[strSetting(s, "model")] },
		})
	}
	trans = append(trans,
		serviceDef{
			name:        containerName,
			displayName: "Speaches",
			settings:    append(append([]settingField(nil), whisperSettings...), transcriberLanguagesSetting),
			models:      func(s map[string]any) []modelRef { return []modelRef{whisperModel(strSetting(s, "model"))} },
			languages:   transcriberLanguages,
			quality:     func(s map[string]any) int { return whisperQuality[strSetting(s, "model")] },
		},
		serviceDef{
			name:        "openai",
			displayName: "OpenAI-compatible",
			settings: append(append([]settingField(nil), openaiSettings...),
				settingField{name: "model", label: "Model", typ: "text", def: "whisper-1"},
				transcriberLanguagesSetting,
			),
			languages: transcriberLanguages,
		},
	)

	cat := &serviceCatalog{
		recognition:   make(map[string]serviceDef, len(rec)),
		synthesis:     make(map[string]serviceDef, len(syn)),
		transcription: make(map[string]serviceDef, len(trans)),
	}
	for _, s := range rec {
		cat.recognitionOrder = append(cat.recognitionOrder, s.name)
		cat.recognition[s.name] = s
	}
	for _, s := range syn {
		cat.synthesisOrder = append(cat.synthesisOrder, s.name)
		cat.synthesis[s.name] = s
	}
	for _, s := range trans {
		cat.transcriptionOrder = append(cat.transcriptionOrder, s.name)
		cat.transcription[s.name] = s
	}
	return cat
}

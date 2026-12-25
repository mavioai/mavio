package main

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/greatacademy/pipego/frames"
	"github.com/greatacademy/pipego/pipeline"
)

func TestParseConfig(t *testing.T) {
	cfg, err := parseConfig(`{
		"recognizers": [{"id": "r1", "service": "openai", "name": "Cloud", "settings": {"model": "whisper-1"}}],
		"voices": [{"id": "v1", "service": "kokoro", "name": "Local", "enabled": false}],
		"transcribers": [{"id": "t1", "service": "speaches", "name": "Sub"}]
	}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recognizers) != 1 || cfg.Recognizers[0].ID != "r1" || !cfg.Recognizers[0].Enabled {
		t.Fatalf("recognizers = %+v", cfg.Recognizers)
	}
	if len(cfg.Voices) != 1 || cfg.Voices[0].Enabled {
		t.Fatalf("voices = %+v", cfg.Voices)
	}
	if len(cfg.Transcribers) != 1 || cfg.Transcribers[0].Service != containerName {
		t.Fatalf("transcribers = %+v", cfg.Transcribers)
	}

	bad := []string{
		`[]`,
		`{"recognizers": "nope"}`,
		`{"recognizers": [{"service": "unknown"}]}`,
		`{"voices": [{"service": "openai", "settings": "bad"}]}`,
	}
	for _, raw := range bad {
		if _, err := parseConfig(raw, nil); err == nil {
			t.Errorf("parseConfig(%s) succeeded, want error", raw)
		}
	}
}

func TestSpokenText(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Hello world.", "Hello world."},
		{"Playing Inception 🎬 now!", "Playing Inception now!"},
		{"🎬✨", ""},
		{"1️⃣ First item", " First item"},
		{"Done ✅", "Done "},
	}
	for _, tc := range cases {
		if got := spokenText(tc.in); got != tc.want {
			t.Errorf("spokenText(%q): got = %q, want = %q", tc.in, got, tc.want)
		}
	}
}

func TestLanguagesAndVoices(t *testing.T) {
	if got := whisperCode("zh-CN"); got != "zh" {
		t.Errorf("whisperCode(zh-CN) = %q, want zh", got)
	}
	if got := whisperCode("gsw-CH"); got != "de" {
		t.Errorf("whisperCode(gsw-CH) = %q, want de", got)
	}
	if got := whisperCode("jv"); got != "jw" {
		t.Errorf("whisperCode(jv) = %q, want jw", got)
	}
	if got := tagOf("Japanese"); got != "ja" {
		t.Errorf("tagOf(Japanese) = %q, want ja", got)
	}
	if got := tagOf("jw"); got != "jv" {
		t.Errorf("tagOf(jw) = %q, want jv", got)
	}
	if !speaks([]string{"en-US", "zh"}, "zh-CN") {
		t.Errorf("expected speaks to match zh-CN")
	}
	if speaks([]string{"en-US"}, "fr") {
		t.Errorf("expected speaks not to match fr")
	}
	if got := pickVoice([]string{"af_heart", "bf_emma", "zf_xiaobei"}, kokoroLanguage, "en-GB"); got != "bf_emma" {
		t.Errorf("pickVoice(en-GB) = %q, want bf_emma", got)
	}
	if got := pickVoice([]string{"af_heart", "zf_xiaobei"}, kokoroLanguage, "zh-CN"); got != "zf_xiaobei" {
		t.Errorf("pickVoice(zh-CN) = %q, want zf_xiaobei", got)
	}
	if got := piperLanguage("zh_CN-huayan-medium"); got != "zh-CN" {
		t.Errorf("piperLanguage = %q, want zh-CN", got)
	}
	if got := googleLanguage("cmn-CN-Chirp3-HD-Aoede"); got != "zh-CN" {
		t.Errorf("googleLanguage = %q, want zh-CN", got)
	}
}

func TestMavioSerializer(t *testing.T) {
	s := &mavioSerializer{}

	pcm := []byte{1, 2, 3, 4}
	f, err := s.Deserialize(pcm, true)
	if err != nil {
		t.Fatal(err)
	}
	inAudio, ok := f.(*frames.InputAudioRawFrame)
	if !ok || !slices.Equal(inAudio.Audio, pcm) || inAudio.SampleRate != inputSampleRate {
		t.Fatalf("deserialized audio = %+v", f)
	}

	f, err = s.Deserialize([]byte(`{"type":"ptt_start"}`), false)
	if err != nil {
		t.Fatal(err)
	}
	tm, ok := f.(*frames.TransportMessageFrame)
	if !ok {
		t.Fatalf("deserialized text = %T", f)
	}
	if tm.Message.(map[string]any)["type"] != "ptt_start" {
		t.Fatalf("msg = %+v", tm.Message)
	}

	if bad, err := s.Deserialize([]byte(`not-json`), false); err != nil || bad != nil {
		t.Errorf("bad json = (%v, %v), want (nil, nil)", bad, err)
	}
	if bad, err := s.Deserialize([]byte(`{"foo":1}`), false); err != nil || bad != nil {
		t.Errorf("missing type = (%v, %v), want (nil, nil)", bad, err)
	}

	outBytes, isBin, ok, err := s.Serialize(frames.NewTTSAudioRawFrame(pcm, outputSampleRate, 1))
	if err != nil || !ok || !isBin || !slices.Equal(outBytes, pcm) {
		t.Errorf("serialize TTSAudioRawFrame = (%v, %v, %v, %v)", outBytes, isBin, ok, err)
	}

	evBytes, isBin, ok, err := s.Serialize(frames.NewOutputTransportMessageUrgentFrame(map[string]any{"type": "ready"}))
	if err != nil || !ok || isBin {
		t.Fatalf("serialize event = (%q, %v, %v, %v)", evBytes, isBin, ok, err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(evBytes, &parsed); err != nil || parsed["type"] != "ready" {
		t.Errorf("event json = %q", evBytes)
	}
}

func TestFrameEventMapping(t *testing.T) {
	if ev := frameEvent(frames.NewUserStartedSpeakingFrame(), pipeline.Downstream); ev["type"] != "user_started" {
		t.Errorf("user_started = %+v", ev)
	}
	if ev := frameEvent(frames.NewUserStoppedSpeakingFrame(), pipeline.Downstream); ev["type"] != "user_stopped" {
		t.Errorf("user_stopped = %+v", ev)
	}
	if ev := frameEvent(frames.NewTranscriptionFrame("hi", "", "en"), pipeline.Downstream); ev["type"] != "transcript" || ev["final"] != true || ev["language"] != "en" {
		t.Errorf("final transcript = %+v", ev)
	}
	if ev := frameEvent(frames.NewInterimTranscriptionFrame("h", "", ""), pipeline.Downstream); ev["type"] != "transcript" || ev["final"] != false {
		t.Errorf("interim transcript = %+v", ev)
	}
	if ev := frameEvent(frames.NewBotStartedSpeakingFrame(), pipeline.Upstream); ev["type"] != "bot_started" {
		t.Errorf("bot_started upstream = %+v", ev)
	}
	if ev := frameEvent(frames.NewBotStartedSpeakingFrame(), pipeline.Downstream); ev != nil {
		t.Errorf("bot_started downstream should be ignored, got = %+v", ev)
	}
	if ev := frameEvent(frames.NewBotStoppedSpeakingFrame(), pipeline.Upstream); ev["type"] != "bot_stopped" {
		t.Errorf("bot_stopped upstream = %+v", ev)
	}
}

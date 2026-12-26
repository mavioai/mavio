package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/libs/media/vad"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/mavioai/mavio/apps/server/internal/speech"
	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/subtitle"
)

// fakeTranscriber detects lang and transcribes a segment, recording what
// it is asked.
type fakeTranscriber struct {
	lang string
	// failures is how many transcriptions fail as a service restarting
	// fails; block, when set, has them wait until they are canceled,
	// telling started first.
	failures int
	block    bool
	started  chan struct{}

	mu          sync.Mutex
	detections  []string
	transcribed []string
}

func (f *fakeTranscriber) ListTranscribers(context.Context, *pluginv1.ListTranscribersRequest) (*pluginv1.ListTranscribersResponse, error) {
	return &pluginv1.ListTranscribersResponse{}, nil
}

func (f *fakeTranscriber) TranscribeSpeech(ctx context.Context, req *pluginv1.TranscribeSpeechRequest) (*pluginv1.TranscribeSpeechResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transcribed = append(f.transcribed, strings.Join([]string{
		req.GetTranscriber(), req.GetAudio().GetUrl(), req.GetLanguage(), map[bool]string{true: "translate"}[req.GetTranslate()], req.GetName(),
	}, " "))
	if f.block {
		f.mu.Unlock()
		close(f.started)
		<-ctx.Done()
		f.mu.Lock()
		return nil, ctx.Err()
	}
	if f.failures > 0 {
		f.failures--
		return nil, connect.NewError(connect.CodeUnavailable, "speaches restarting")
	}
	return pluginv1.TranscribeSpeechResponse_builder{Segments: []*pluginv1.SpeechSegment{
		pluginv1.SpeechSegment_builder{Start: durationpb.New(time.Second), End: durationpb.New(2 * time.Second), Text: proto.String(" Hi ")}.Build(),
	}}.Build(), nil
}

func (f *fakeTranscriber) DetectSpeechLanguage(_ context.Context, req *pluginv1.DetectSpeechLanguageRequest) (*pluginv1.DetectSpeechLanguageResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.detections = append(f.detections, req.GetAudio().GetUrl()+" "+req.GetAudio().GetLimit().AsDuration().String())
	return pluginv1.DetectSpeechLanguageResponse_builder{Language: proto.String(f.lang)}.Build(), nil
}

// fakeAudio has the runtime read audio of a length from videos, all of it
// speech.
func fakeAudio(r *Runtime, length time.Duration) {
	r.extract = func(_ context.Context, _ string, start, seconds int, out string) error {
		size := max(min(int64(length/time.Second)-int64(start), int64(seconds)), 0) * 32000
		return os.WriteFile(out, make([]byte, size), 0o644)
	}
	r.speechOf = allSpeech
}

// allSpeech tells that all of the audio is speech.
func allSpeech(_ context.Context, audio io.Reader) ([]float32, error) {
	n, err := io.Copy(io.Discard, audio)
	p := make([]float32, n/2/vad.WindowSize)
	for i := range p {
		p[i] = 0.9
	}
	return p, err
}

// whisperInfo describes a transcriber like whisper's.
func whisperInfo() *pluginv1.TranscriberInfo {
	return pluginv1.TranscriberInfo_builder{
		Id: proto.String("whisper"), Name: proto.String("Whisper"), Service: proto.String("whisper"), Enabled: proto.Bool(true),
		Ready: proto.Bool(true), Languages: []string{"en", "fr", "de", "jv", "gsw"}, Translates: proto.Bool(true),
	}.Build()
}

func newTranscriber(f *fakeTranscriber, infos ...*pluginv1.TranscriberInfo) *transcriber {
	r := &Runtime{Transcribers: func(context.Context) []speech.Transcriber {
		var out []speech.Transcriber
		for _, info := range infos {
			p := speech.Plugin{ID: "dev.mavio.speech", Client: f}
			out = append(out, speech.Transcriber{ID: p.ID + "/" + info.GetId(), Plugin: p, Info: info})
		}
		return out
	}}
	return &transcriber{r}
}

func spokenStream(index int32, lang string) *pluginv1.SubtitleAudioStream {
	return pluginv1.SubtitleAudioStream_builder{Index: proto.Int32(index), Language: proto.String(lang)}.Build()
}

func wantedLanguages(tags ...string) []*pluginv1.SubtitleLanguage {
	var out []*pluginv1.SubtitleLanguage
	for _, t := range tags {
		out = append(out, pluginv1.SubtitleLanguage_builder{Language: proto.String(t)}.Build())
	}
	return out
}

func TestTranscriptionSearch(t *testing.T) {
	cases := []struct {
		name    string
		streams []*pluginv1.SubtitleAudioStream
		detect  string
		langs   []string
		// want are the release names found.
		want    []string
		detects int
	}{
		{
			name:    "tagged",
			streams: []*pluginv1.SubtitleAudioStream{spokenStream(0, "fre")},
			langs:   []string{"en", "fr", "de"},
			want:    []string{"translate French audio -> English SRT", "transcribe French audio -> French SRT"},
		},
		{
			name:    "untagged",
			streams: []*pluginv1.SubtitleAudioStream{spokenStream(0, "")},
			detect:  "de",
			langs:   []string{"en", "de"},
			want:    []string{"translate German audio -> English SRT", "transcribe German audio -> German SRT"},
			detects: 1,
		},
		{
			name:    "ambiguous",
			streams: []*pluginv1.SubtitleAudioStream{spokenStream(0, "und"), spokenStream(1, "eng")},
			detect:  "jv",
			langs:   []string{"en", "fr"},
			want:    []string{"translate Javanese audio -> English SRT"},
			detects: 1,
		},
		{
			name:    "undetected",
			streams: []*pluginv1.SubtitleAudioStream{spokenStream(0, "mul")},
			langs:   []string{"en"},
			detects: 5,
		},
		{
			name:    "swiss german",
			streams: []*pluginv1.SubtitleAudioStream{spokenStream(0, "gsw")},
			langs:   []string{"de"},
			want:    []string{"transcribe German audio -> German SRT"},
		},
		{
			name:    "unrecognized",
			streams: []*pluginv1.SubtitleAudioStream{spokenStream(0, "kor")},
			langs:   []string{"ko", "en"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeTranscriber{lang: c.detect}
			tr := newTranscriber(f, whisperInfo())
			req := pluginv1.SearchSubtitlesRequest_builder{
				Video: pluginv1.SubtitleVideo_builder{
					Kind: pluginv1.MediaKind_MEDIA_KIND_EPISODE.Enum(), AudioUrl: proto.String("http://mavio.host/subtitles/audio/tok"), AudioStreams: c.streams,
				}.Build(),
				Languages: wantedLanguages(c.langs...),
			}.Build()
			resp, err := tr.SearchSubtitles(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range resp.GetSubtitles() {
				got = append(got, s.GetReleaseNames()...)
				if s.GetProvider() != "dev.mavio.speech/whisper" || !slices.Equal(s.GetMatches(), []string{"series", "season", "episode"}) || s.GetFormat() != "srt" {
					t.Errorf("subtitle = %v, want whisper's with an episode's matches", s)
				}
			}
			if !slices.Equal(got, c.want) || len(f.detections) != c.detects {
				t.Errorf("found %q with %d detections, want %q with %d", got, len(f.detections), c.want, c.detects)
			}
			if c.detects > 0 && f.detections[0] != "http://mavio.host/subtitles/audio/tok?seconds=30&stream=0 30s" {
				t.Errorf("detected from %q, want the first 30 seconds of the first stream", f.detections[0])
			}
			if c.detects > 1 && f.detections[1] != "http://mavio.host/subtitles/audio/tok?seconds=30&start=120&stream=0 30s" {
				t.Errorf("detected again from %q, want 30 seconds two minutes in", f.detections[1])
			}
			// Detections are remembered.
			if _, err := tr.SearchSubtitles(t.Context(), req); err != nil || len(f.detections) != c.detects {
				t.Errorf("searched again: %d detections, %v; want %d", len(f.detections), err, c.detects)
			}
		})
	}
}

// japaneseInfo describes a transcriber of Japanese only, like
// kotoba-whisper's.
func japaneseInfo() *pluginv1.TranscriberInfo {
	return pluginv1.TranscriberInfo_builder{
		Id: proto.String("kotoba"), Enabled: proto.Bool(true), Ready: proto.Bool(true),
		Languages: []string{"ja"}, Translates: proto.Bool(true),
	}.Build()
}

// anyInfo describes a transcriber of any language.
func anyInfo() *pluginv1.TranscriberInfo {
	return pluginv1.TranscriberInfo_builder{
		Id: proto.String("turbo"), Enabled: proto.Bool(true), Ready: proto.Bool(true), Translates: proto.Bool(true),
	}.Build()
}

func TestTranscriptionByLanguage(t *testing.T) {
	for _, c := range []struct {
		name   string
		stream string
		detect string
		// want are the subtitles found, as "<transcriber> <release>".
		want []string
	}{
		{
			name: "japanese", stream: "jpn",
			want: []string{
				"dev.mavio.speech/kotoba transcribe Japanese audio -> Japanese SRT",
				"dev.mavio.speech/turbo translate Japanese audio -> English SRT",
			},
		},
		{
			name: "detected japanese", stream: "und", detect: "ja",
			want: []string{
				"dev.mavio.speech/kotoba transcribe Japanese audio -> Japanese SRT",
				"dev.mavio.speech/turbo translate Japanese audio -> English SRT",
			},
		},
		{
			name: "french", stream: "fre",
			want: []string{
				"dev.mavio.speech/turbo transcribe French audio -> French SRT",
				"dev.mavio.speech/turbo translate French audio -> English SRT",
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeTranscriber{lang: c.detect}
			tr := newTranscriber(f, japaneseInfo(), anyInfo())
			resp, err := tr.SearchSubtitles(t.Context(), pluginv1.SearchSubtitlesRequest_builder{
				Video: pluginv1.SubtitleVideo_builder{
					AudioUrl: proto.String("http://mavio.host/subtitles/audio/tok"), AudioStreams: []*pluginv1.SubtitleAudioStream{spokenStream(0, c.stream)},
				}.Build(),
				Languages: wantedLanguages("ja", "en", "fr"),
			}.Build())
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range resp.GetSubtitles() {
				got = append(got, s.GetProvider()+" "+s.GetReleaseNames()[0])
			}
			slices.Sort(got)
			if !slices.Equal(got, c.want) {
				t.Errorf("found %q, want = %q", got, c.want)
			}
			// The language is detected once, by the transcriber of any.
			if c.detect != "" && len(f.detections) != 1 {
				t.Errorf("detections = %q, want one", f.detections)
			}
		})
	}
}

func TestTranscriptionDownload(t *testing.T) {
	f := &fakeTranscriber{}
	tr := newTranscriber(f, whisperInfo())
	v := pluginv1.SubtitleVideo_builder{
		FileName: proto.String("Amélie (2001).mkv"), AudioUrl: proto.String("http://mavio.host/subtitles/audio/tok"),
		AudioStreams: []*pluginv1.SubtitleAudioStream{spokenStream(0, "eng"), spokenStream(1, "fre")},
	}.Build()
	found, err := tr.SearchSubtitles(t.Context(), pluginv1.SearchSubtitlesRequest_builder{Video: v, Languages: wantedLanguages("fr", "en")}.Build())
	if err != nil || len(found.GetSubtitles()) != 2 {
		t.Fatalf("SearchSubtitles = %v, %v; want French and English", found, err)
	}
	for _, s := range found.GetSubtitles() {
		resp, err := tr.DownloadSubtitle(t.Context(), pluginv1.DownloadSubtitleRequest_builder{Provider: proto.String(s.GetProvider()), Id: proto.String(s.GetId()), Video: v}.Build())
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetFormat() != "srt" || string(resp.GetData()) != "1\n00:00:01,000 --> 00:00:02,000\nHi\n\n" {
			t.Errorf("DownloadSubtitle = %q as %s, want the segment as SubRip", resp.GetData(), resp.GetFormat())
		}
	}
	want := []string{
		"whisper http://mavio.host/subtitles/audio/tok?stream=1 fr  Amélie (2001).mkv",
		"whisper http://mavio.host/subtitles/audio/tok?stream=0 en  Amélie (2001).mkv",
	}
	if !slices.Equal(f.transcribed, want) {
		t.Errorf("transcribed = %q, want = %q", f.transcribed, want)
	}

	// Without audio, nothing is found.
	v.SetAudioUrl("")
	if found, err := tr.SearchSubtitles(t.Context(), pluginv1.SearchSubtitlesRequest_builder{Video: v, Languages: wantedLanguages("fr")}.Build()); err != nil || len(found.GetSubtitles()) != 0 {
		t.Errorf("SearchSubtitles without audio = %v, %v; want nothing", found, err)
	}
}

func TestTranscribeByHand(t *testing.T) {
	e := newEnv(t)
	e.rt.Class = func(context.Context, string) core.StorageClass { return core.StorageCloud }
	f := &fakeTranscriber{}
	e.rt.Transcribers = newTranscriber(f, whisperInfo()).r.Transcribers
	tr := &fakeTranslator{enabled: true, batch: 10}
	e.rt.Translators = func() []Translator { return []Translator{{ID: "plug", Client: tr}} }

	// Without ffmpeg the audio is not read.
	if _, err := e.rt.QueueTranscribe(e.ctx, TranscribePayload{ItemID: e.movie.ID}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("QueueTranscribe without ffmpeg: err = %v, want ErrUnavailable", err)
	}
	e.rt.FFmpeg = "ffmpeg"
	fakeAudio(e.rt, 5*time.Second)
	it, err := e.rt.Item(e.ctx, e.movie.ID)
	if err != nil || !it.Transcribable || !it.Cloud {
		t.Fatalf("Item = %+v, %v; want transcribable on cloud storage", it, err)
	}
	if _, err := e.rt.QueueTranscribe(e.ctx, TranscribePayload{ItemID: e.movie.ID, Transcriber: "transcription/other"}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("QueueTranscribe by an unknown transcriber: err = %v, want ErrNotFound", err)
	}
	// An item is transcribed once at a time.
	p := TranscribePayload{ItemID: e.movie.ID, TranslateTo: []core.SubtitleLanguage{{Language: "en"}, {Language: "fr"}}}
	for range 2 {
		if _, err := e.rt.QueueTranscribe(e.ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if jobs, err := e.db.Jobs().List(e.ctx, core.JobQuery{Kinds: []string{JobTranscribe}}); err != nil || jobs.Total != 1 {
		t.Errorf("transcriptions queued = %d, %v; want 1", jobs.Total, err)
	}

	ev, err := e.rt.Transcribe(e.ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	// The video's audio is served though it is on cloud storage; language
	// detection listens to the audio first and falls back to the stream tag
	// only when detection returns nothing.
	if len(f.transcribed) != 1 || !strings.Contains(f.transcribed[0], "/subtitles/audio/") || !strings.Contains(f.transcribed[0], "?stream=0 en ") || len(f.detections) == 0 {
		t.Errorf("transcribed = %q with %d detections, want English audio after detection", f.transcribed, len(f.detections))
	}
	if ev.Action != core.SubtitleManual || ev.Language.Language != "en" || ev.Provider != "transcription/dev.mavio.speech/whisper" {
		t.Errorf("event = %+v, want an English transcription by whisper", ev)
	}
	if got := e.file(path.Base(ev.Path)); !strings.Contains(got, "Hi") {
		t.Errorf("transcription = %q, want the segment", got)
	}
	// Translated into the other languages only.
	jobs, err := e.db.Jobs().List(e.ctx, core.JobQuery{Kinds: []string{JobTranslate}})
	if err != nil || jobs.Total != 1 {
		t.Fatalf("translations queued = %d, %v; want 1", jobs.Total, err)
	}
	var tp TranslatePayload
	if err := json.Unmarshal(jobs.Items[0].Payload, &tp); err != nil || tp.Path != ev.Path || tp.Language.Language != "fr" {
		t.Errorf("translation = %+v, %v; want the transcription into French", tp, err)
	}

	// The transcriber for the language spoken transcribes it, unless
	// another is asked for.
	english := pluginv1.TranscriberInfo_builder{
		Id: proto.String("english"), Enabled: proto.Bool(true), Ready: proto.Bool(true), Languages: []string{"en"},
	}.Build()
	e.rt.Transcribers = newTranscriber(f, whisperInfo(), english).r.Transcribers
	for _, c := range []struct{ transcriber, want string }{
		{"", "transcription/dev.mavio.speech/english"},
		{"transcription/dev.mavio.speech/whisper", "transcription/dev.mavio.speech/whisper"},
	} {
		ev, err := e.rt.Transcribe(e.ctx, TranscribePayload{ItemID: e.movie.ID, Transcriber: c.transcriber})
		if err != nil {
			t.Fatal(err)
		}
		if ev.Provider != c.want {
			t.Errorf("transcribed by %s asking for %q, want %s", ev.Provider, c.transcriber, c.want)
		}
	}
}

func TestTranscribeDetectsAudioLanguageOverWrongStreamTag(t *testing.T) {
	e := newEnv(t)
	e.rt.FFmpeg, e.rt.WorkDir = "ffmpeg", t.TempDir()
	fakeAudio(e.rt, 60*time.Second)
	f := &fakeTranscriber{lang: "ja"}
	jaWhisper := pluginv1.TranscriberInfo_builder{
		Id: proto.String("whisper"), Name: proto.String("Whisper"), Service: proto.String("whisper"),
		Enabled: proto.Bool(true), Ready: proto.Bool(true),
		Languages: []string{"en", "ja", "zh"}, Translates: proto.Bool(true),
	}.Build()
	e.rt.Transcribers = newTranscriber(f, jaWhisper).r.Transcribers

	// e.movie's container audio stream is tagged "eng", yet Whisper detects "ja".
	ev, err := e.rt.Transcribe(e.ctx, TranscribePayload{ItemID: e.movie.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.detections) == 0 {
		t.Fatalf("expected Whisper audio language detection to run, got 0 detections")
	}
	if ev.Language.Language != "ja" {
		t.Errorf("got language = %q, want = %q (detected from audio, overriding wrong eng tag)", ev.Language.Language, "ja")
	}
	if len(f.transcribed) != 1 || !strings.Contains(f.transcribed[0], " ja ") {
		t.Errorf("transcribed = %q, want ja", f.transcribed)
	}
}

func TestTranscribeResumes(t *testing.T) {
	e := newEnv(t)
	e.rt.FFmpeg, e.rt.WorkDir, e.rt.retryDelay = "ffmpeg", t.TempDir(), time.Millisecond
	f := &fakeTranscriber{lang: "en"}
	e.rt.Transcribers = newTranscriber(f, whisperInfo()).r.Transcribers
	e.rt.speechOf = allSpeech
	// The video's audio is a whole segment, written a little long, and a
	// short last one; reading the second fails until fail is false. Two
	// segments are read at once.
	var mu sync.Mutex
	var reads []int
	fail := true
	count := func(start int) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, r := range reads {
			if r == start {
				n++
			}
		}
		return n
	}
	e.rt.extract = func(_ context.Context, _ string, start, seconds int, out string) error {
		mu.Lock()
		reads = append(reads, start)
		failing := fail
		mu.Unlock()
		if seconds != int(segmentLength/time.Second) {
			t.Errorf("extracted %d seconds, want a segment", seconds)
		}
		switch {
		case start == 0:
			return os.WriteFile(out, make([]byte, segmentBytes+100), 0o644)
		case failing:
			// Let segment 0 finish language detection and transcription before
			// the final failing read of segment 1 cancels the errgroup.
			if start == 600 && count(600) == segmentTries {
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					if matches, _ := filepath.Glob(filepath.Join(e.rt.WorkDir, "*", "transcription.*.srt")); len(matches) > 0 {
						break
					}
					time.Sleep(time.Millisecond)
				}
			}
			_ = os.WriteFile(out, []byte("partial"), 0o644)
			return errors.New("cloud read failed")
		case start == 600:
			return os.WriteFile(out, make([]byte, 3*32000), 0o644)
		default:
			return os.WriteFile(out, nil, 0o644)
		}
	}
	p := TranscribePayload{ItemID: e.movie.ID}
	payload, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	job := core.Job{ID: core.NewID(), Kind: JobTranscribe, Payload: payload, MaxAttempts: 1, RunAt: time.Now()}
	if _, err := e.db.Jobs().Enqueue(e.ctx, &job); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Jobs().Lease(e.ctx, "w", []string{JobTranscribe}, time.Minute); err != nil {
		t.Fatal(err)
	}
	_, err = e.rt.transcribe(e.ctx, job.ID, p)
	if err == nil || !strings.Contains(err.Error(), "cloud read failed") {
		t.Fatalf("Transcribe with a failing read: err = %v, want it", err)
	}
	if err := e.db.Jobs().Fail(e.ctx, job.ID, "w", err); err != nil {
		t.Fatal(err)
	}
	// The first segment was transcribed while the second was read.
	if count(0) != 1 || count(600) != segmentTries || len(f.transcribed) != 1 || !strings.Contains(f.transcribed[0], "?seconds=600&stream=0 en ") {
		t.Errorf("reads = %v, transcribed = %q; want the second segment tried %d times and the first transcribed", reads, f.transcribed, segmentTries)
	}
	dirs, err := os.ReadDir(e.rt.WorkDir)
	if err != nil || len(dirs) != 1 {
		t.Fatalf("work folders = %v, %v; want one", dirs, err)
	}
	w := &work{dir: filepath.Join(e.rt.WorkDir, dirs[0].Name())}
	if names := dirNames(t, w.dir); !slices.Equal(names, []string{audioFile, progressFile, "speech.0000.f32", "transcription.en.dev.mavio.speech_whisper.000000.srt"}) {
		t.Errorf("work folder holds %v, want the first segment, its speech and transcription, and the progress", names)
	}
	// The failed transcription tells where it stopped, and what it
	// transcribed.
	tr, err := e.rt.Transcription(e.ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, tx := tr.Progress.Audio, tr.Progress.Transcribe
	if tr.Job.State != core.JobFailed || tr.ItemName != e.movie.Name || a.Done != 1 || tr.StepState(a) != StepFailed ||
		tr.StepState(tr.Progress.Language) != StepDone || tx.Done != 1 || tr.StepState(tx) != StepFailed {
		t.Errorf("transcription = %+v, want failed reading the audio after a segment, and transcribing after one", tr)
	}
	if len(tr.Cues) != 1 || tr.Cues[0].Text != "Hi" {
		t.Errorf("cues = %+v, want those of the first segment", tr.Cues)
	}
	if list, total, err := e.rt.Transcriptions(e.ctx, 10, 0); err != nil || total != 1 || list[0].Job.ID != job.ID {
		t.Errorf("Transcriptions = %+v, %d, %v; want the failed one", list, total, err)
	}
	// It is retried as a new job, which takes over its progress.
	retry, err := e.rt.RetryTranscription(e.ctx, job.ID, RetryResume)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.rt.RetryTranscription(e.ctx, retry, RetryResume); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("RetryTranscription of a pending one: err = %v, want ErrInvalid", err)
	}
	if tr, err := e.rt.Transcription(e.ctx, retry); err != nil || tr.Progress.Audio.Done != 1 {
		t.Errorf("retry = %+v, %v; want the progress of the failed one", tr, err)
	}
	// A segment transcribed by an earlier attempt is not transcribed again.
	if err := w.keepSegment("dev.mavio.speech/whisper", "en", 0, []subtitle.Cue{{Index: 1, Start: time.Second, End: 2 * time.Second, Text: "Kept"}}); err != nil {
		t.Fatal(err)
	}

	// The retry reads only from the segment that failed, then removes its
	// work.
	mu.Lock()
	reads, fail = nil, false
	mu.Unlock()
	ev, err := e.rt.transcribe(e.ctx, retry, p)
	if err != nil {
		t.Fatal(err)
	}
	if count(0) != 0 || count(600) != 1 || len(f.transcribed) != 2 || !strings.Contains(f.transcribed[1], "?start=592&stream=0 en ") {
		t.Errorf("reads = %v, transcribed = %q; want the second segment read and transcribed", reads, f.transcribed)
	}
	want := "1\n00:00:01,000 --> 00:00:02,000\nKept\n\n2\n00:09:53,000 --> 00:09:54,000\nHi\n\n"
	if got := e.file(path.Base(ev.Path)); got != want {
		t.Errorf("transcription = %q, want = %q", got, want)
	}
	if _, err := os.Stat(w.dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("work folder after the transcription: %v, want it removed", err)
	}

	// One that succeeded is asked for again from reading the audio,
	// whatever the step.
	if _, err := e.db.Jobs().Lease(e.ctx, "w", []string{JobTranscribe}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Jobs().Complete(e.ctx, retry, "w", ""); err != nil {
		t.Fatal(err)
	}
	again, err := e.rt.RetryTranscription(e.ctx, retry, RetryTranscribe)
	if err != nil {
		t.Fatalf("RetryTranscription of a succeeded one: %v", err)
	}
	if tr, err := e.rt.Transcription(e.ctx, again); err != nil || tr.Job.State != core.JobPending || tr.Progress.Audio.Done != 0 || tr.Progress.Transcribe.Done != 0 {
		t.Errorf("transcribed again = %+v, %v; want pending with no progress", tr, err)
	}
}

func TestAudioFromWork(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(t.TempDir(), "audio.pcm")
	if err := os.WriteFile(file, make([]byte, 5*32000), 0o644); err != nil {
		t.Fatal(err)
	}
	s := e.rt.settings()
	tg, err := e.rt.load(e.ctx, e.movie.ID, &s)
	if err != nil {
		t.Fatal(err)
	}
	u := e.rt.grantFile(tg, file)
	mux := http.NewServeMux()
	mux.Handle(AudioPath, e.rt.AudioHandler())
	for _, c := range []struct {
		query string
		code  int
		size  int
	}{
		{"", 200, 5 * 32000},
		{"?seconds=2", 200, 2 * 32000},
		{"?start=4", 200, 32000},
		{"?start=2&seconds=2", 200, 2 * 32000},
		{"?start=9", 200, 0},
		{"?start=-1", 400, -1},
		{"?stream=1", 404, -1},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(u, "http://mavio.host")+c.query, nil))
		if rec.Code != c.code || (c.size >= 0 && rec.Body.Len() != c.size) {
			t.Errorf("GET %s = %d with %d bytes, want %d with %d", c.query, rec.Code, rec.Body.Len(), c.code, c.size)
		}
	}
	e.rt.revoke(u)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(u, "http://mavio.host"), nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET after revoking = %d, want 404", rec.Code)
	}
}

// dirNames returns the names in a folder.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestDetectStarts(t *testing.T) {
	m := time.Minute
	for _, c := range []struct {
		d    time.Duration
		want []time.Duration
	}{
		{0, []time.Duration{0, 2 * m, 5 * m, 10 * m, 20 * m}},
		{20 * time.Second, []time.Duration{0}},
		{60 * m, []time.Duration{0, 10 * m, 20 * m, 30 * m, 40 * m, 50 * m}},
		{200 * m, []time.Duration{0, 33*m + 20*time.Second, 66*m + 40*time.Second, 100 * m, 133*m + 20*time.Second, 166*m + 40*time.Second}},
	} {
		if got := detectStarts(c.d); !slices.Equal(got, c.want) {
			t.Errorf("detectStarts(%s) = %v, want = %v", c.d, got, c.want)
		}
	}
}

func TestTranscribeRetriesAndCancels(t *testing.T) {
	e := newEnv(t)
	e.rt.FFmpeg, e.rt.WorkDir, e.rt.retryDelay = "ffmpeg", t.TempDir(), time.Millisecond
	fakeAudio(e.rt, 5*time.Second)
	f := &fakeTranscriber{failures: 2}
	e.rt.Transcribers = newTranscriber(f, whisperInfo()).r.Transcribers
	p := TranscribePayload{ItemID: e.movie.ID}

	// A transcriber failing for a while is waited for.
	if _, err := e.rt.Transcribe(e.ctx, p); err != nil {
		t.Fatalf("Transcribe with a transcriber failing twice: %v", err)
	}
	if len(f.transcribed) != 3 {
		t.Errorf("transcribed %d times, want 3", len(f.transcribed))
	}

	// A transcription canceled stops, fails for good and leaves nothing.
	f.transcribed, f.block, f.started = nil, true, make(chan struct{})
	id, err := e.rt.QueueTranscribe(e.ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Jobs().Lease(e.ctx, "w", []string{JobTranscribe}, time.Minute); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.rt.transcribe(e.ctx, id, p)
		done <- err
	}()
	<-f.started
	if err := e.rt.CancelTranscription(e.ctx, id); err != nil {
		t.Fatal(err)
	}
	err = <-done
	if !errors.Is(err, errCanceled) || !core.IsCanceled(err) {
		t.Fatalf("transcribe canceled: err = %v, want errCanceled, canceled", err)
	}
	if err := e.db.Jobs().Fail(e.ctx, id, "w", err); err != nil {
		t.Fatal(err)
	}
	if names, _ := os.ReadDir(e.rt.WorkDir); len(names) != 0 {
		t.Errorf("work folders after canceling = %v, want none", names)
	}
	if err := e.rt.CancelTranscription(e.ctx, id); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("CancelTranscription of a canceled one: err = %v, want ErrInvalid", err)
	}
	// Canceling a pending transcription marks it canceled immediately without waiting to be leased.
	pendingID, err := e.rt.QueueTranscribe(e.ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.rt.CancelTranscription(e.ctx, pendingID); err != nil {
		t.Fatalf("CancelTranscription(pending): %v", err)
	}
	got, err := e.db.Jobs().List(e.ctx, core.JobQuery{Kinds: []string{JobTranscribe}, States: []core.JobState{core.JobCanceled}})
	if err != nil || len(got.Items) != 2 {
		t.Fatalf("canceled transcriptions = %d, %v; want 2", len(got.Items), err)
	}
}

func TestRetryFromStep(t *testing.T) {
	segment := "transcription.ja.dev.mavio.speech_whisper.000000.srt"
	at := time.Now()
	done := TranscriptionStep{Started: &at, Finished: &at, Done: 1, Total: 1, Detail: "x"}
	full := TranscriptionProgress{Audio: done, Language: done, Transcribe: done, Save: TranscriptionStep{Started: &at}}
	for _, c := range []struct {
		from              RetryFrom
		files             []string
		language, transcr bool // whether they are kept
		save              bool
	}{
		{RetryResume, []string{audioFile, segment}, true, true, true},
		{RetrySave, []string{audioFile, segment}, true, true, false},
		{RetryTranscribe, []string{audioFile}, true, false, false},
		{RetryLanguage, []string{audioFile}, false, false, false},
		{RetryAudio, nil, false, false, false},
	} {
		w := &work{dir: filepath.Join(t.TempDir(), "w")}
		if err := os.MkdirAll(w.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{audioFile, segment} {
			if err := os.WriteFile(filepath.Join(w.dir, f), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		prog, err := w.restart(full, c.from)
		if err != nil {
			t.Fatalf("restart(%q): %v", c.from, err)
		}
		var files []string
		if entries, err := os.ReadDir(w.dir); err == nil {
			for _, e := range entries {
				files = append(files, e.Name())
			}
		}
		if !slices.Equal(files, c.files) {
			t.Errorf("restart(%q) leaves %v, want = %v", c.from, files, c.files)
		}
		kept := func(s TranscriptionStep) bool { return s.Started != nil }
		if kept(prog.Language) != c.language || kept(prog.Transcribe) != c.transcr || kept(prog.Save) != c.save ||
			kept(prog.Audio) != (c.from != RetryAudio) {
			t.Errorf("restart(%q) progress = %+v, want language %v, transcribe %v, save %v kept", c.from, prog, c.language, c.transcr, c.save)
		}
	}
	if _, err := (&work{dir: t.TempDir()}).restart(full, "nope"); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("restart from no step: err = %v, want ErrInvalid", err)
	}
}

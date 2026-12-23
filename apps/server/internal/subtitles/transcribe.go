package subtitles

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/mavioai/mavio/apps/server/internal/speech"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/subtitle"
)

// TranscriptionID is the ID of the subtitle source transcribing videos'
// audio with the transcribers of the SPEECH_TO_TEXT plugins, as Bazarr's
// Whisper provider: its subtitles are those of providers
// "transcription/<plugin>/<transcriber>".
const TranscriptionID = "transcription"

const (
	// detectLength is how much audio languages are detected from: Whisper
	// detects them from the first 30 seconds.
	detectLength = 30 * time.Second
	// detectTries is at how many places of a video of known length its
	// language is detected from at most.
	detectTries = 6
	// detectedSize bounds the languages detected kept, as Bazarr's
	// lru_cache(2048).
	detectedSize = 2048
)

// ambiguousCodes are the language codes of audio streams that do not say
// their language, whose language is detected.
var ambiguousCodes = []string{"alg", "art", "ath", "aus", "mis", "mul", "sgn", "und", "zxx"}

// writtenAs are languages transcribed as another they are written in:
// Swiss German as German.
var writtenAs = map[string]string{"gsw": "de"}

// transcriber is the transcription source, as a subtitle provider plugin.
type transcriber struct{ r *Runtime }

// transcription is a subtitle a search found, as its ID holds it.
type transcription struct {
	// Task is "transcribe" or "translate".
	Task string `json:"task"`
	// Audio is the audio's language, BCP 47.
	Audio string `json:"audio"`
	// Stream is the audio stream transcribed.
	Stream int `json:"stream"`
}

// transcribers returns the transcribers.
func (tr *transcriber) transcribers(ctx context.Context) []speech.Transcriber {
	if tr.r.Transcribers == nil {
		return nil
	}
	return tr.r.Transcribers(ctx)
}

// ListSubtitleProviders implements SubtitleProviderServiceClient: a
// provider per transcriber.
func (tr *transcriber) ListSubtitleProviders(ctx context.Context, _ *pluginv1.ListSubtitleProvidersRequest) (*pluginv1.ListSubtitleProvidersResponse, error) {
	var out []*pluginv1.SubtitleProviderInfo
	for _, rec := range tr.transcribers(ctx) {
		out = append(out, pluginv1.SubtitleProviderInfo_builder{
			Name: proto.String(rec.ID), DisplayName: proto.String(rec.Info.GetName()), Enabled: proto.Bool(true),
			Languages: rec.Info.GetLanguages(), Movies: proto.Bool(true), Episodes: proto.Bool(true),
		}.Build())
	}
	return pluginv1.ListSubtitleProvidersResponse_builder{Providers: out}.Build(), nil
}

// SearchSubtitles implements SubtitleProviderServiceClient: a subtitle
// per transcriber and language the audio can be transcribed or translated
// to.
func (tr *transcriber) SearchSubtitles(ctx context.Context, req *pluginv1.SearchSubtitlesRequest) (*pluginv1.SearchSubtitlesResponse, error) {
	v := req.GetVideo()
	resp := &pluginv1.SearchSubtitlesResponse{}
	if v.GetAudioUrl() == "" {
		return resp, nil
	}
	matches := []string{"title"}
	if v.GetKind() == pluginv1.MediaKind_MEDIA_KIND_EPISODE {
		matches = []string{"series", "season", "episode"}
	}
	list := tr.transcribers(ctx)
	for _, rec := range list {
		for _, l := range req.GetLanguages() {
			t, err := tr.query(ctx, list, rec, v, l.GetLanguage())
			if err != nil {
				tr.r.logger().WarnContext(ctx, "transcription search", "transcriber", rec.ID, "err", err)
				resp.SetFailures(append(resp.GetFailures(), pluginv1.SubtitleProviderFailure_builder{
					Provider: proto.String(rec.ID), Message: proto.String(err.Error()),
				}.Build()))
				break
			}
			if t == nil {
				continue
			}
			id, err := json.Marshal(t)
			if err != nil {
				return nil, err
			}
			resp.SetSubtitles(append(resp.GetSubtitles(), pluginv1.RemoteSubtitle_builder{
				Provider: proto.String(rec.ID), Id: proto.String(string(id)), Language: l, Format: proto.String(subtitle.SRT),
				ReleaseNames: []string{fmt.Sprintf("%s %s audio -> %s SRT", t.Task, languageName(t.Audio, false), languageName(l.GetLanguage(), false))},
				Matches:      matches,
			}.Build()))
		}
	}
	return resp, nil
}

// spoken returns the BCP 47 tag of an audio stream's language as it is
// transcribed.
func spoken(code string) string {
	t := Tag(code)
	if w, ok := writtenAs[t]; ok {
		return w
	}
	return t
}

// query decides how a transcriber of list transcribes a video into a
// language, as Bazarr's Whisper provider; nil when it does not, or when
// another transcriber is for the audio's language and rec is not. The
// language is detected by the transcriber for any language.
func (tr *transcriber) query(ctx context.Context, list []speech.Transcriber, rec speech.Transcriber, v *pluginv1.SubtitleVideo, target string) (*transcription, error) {
	info := rec.Info
	if !speech.Speaks(info.GetLanguages(), target) {
		return nil, nil
	}
	t := &transcription{Task: "transcribe"}
	var tagged []*pluginv1.SubtitleAudioStream
	for _, s := range v.GetAudioStreams() {
		if s.GetLanguage() != "" {
			tagged = append(tagged, s)
		}
	}
	detect := len(tagged) == 0
	if !detect {
		i := slices.IndexFunc(tagged, func(s *pluginv1.SubtitleAudioStream) bool {
			return speech.Base(spoken(s.GetLanguage())) == speech.Base(target)
		})
		if i >= 0 {
			t.Audio = spoken(tagged[i].GetLanguage())
			if len(tagged) > 1 {
				t.Stream = int(tagged[i].GetIndex())
			}
		} else {
			t.Task, t.Audio = "translate", spoken(tagged[0].GetLanguage())
		}
		detect = slices.ContainsFunc(tagged, func(s *pluginv1.SubtitleAudioStream) bool {
			return slices.Contains(ambiguousCodes, strings.ToLower(s.GetLanguage()))
		})
	}
	if detect {
		detector, _ := speech.Detector(list)
		detected, err := tr.r.detect(ctx, detector, v.GetAudioUrl(), 0)
		if err != nil {
			return nil, err
		}
		if detected == "" {
			tr.r.logger().InfoContext(ctx, "language detection failed", "transcriber", rec.ID, "file", v.GetFileName())
			return nil, nil
		}
		t.Audio, t.Task, t.Stream = detected, "transcribe", 0
		if speech.Base(detected) != speech.Base(target) {
			t.Task = "translate"
		}
	}
	if t.Audio == "" || !speech.Speaks(info.GetLanguages(), t.Audio) {
		return nil, nil
	}
	if t.Task == "translate" && (speech.Base(target) != "en" || !info.GetTranslates()) {
		return nil, nil
	}
	if t.Task == "transcribe" && !speech.Preferred(list, rec, t.Audio) {
		return nil, nil
	}
	return t, nil
}

// detectStarts are where in a video of length d (0 when unknown) its
// language is detected from, in turn, until it is: its start, then
// further in, as a video may open on music or silence.
func detectStarts(d time.Duration) []time.Duration {
	if d <= 0 {
		return []time.Duration{0, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute}
	}
	starts := []time.Duration{0}
	for k := range time.Duration(detectTries - 1) {
		s := (d * (k + 1) / detectTries).Truncate(time.Second)
		if s+detectLength > d {
			break
		}
		starts = append(starts, s)
	}
	return starts
}

// detect returns the language of a video's first audio stream, of length
// d (0 when unknown), as a transcriber detects it from 30 seconds of it at
// each of detectStarts until it tells one; "" when it cannot be.
// Detections are kept by transcriber and audio.
func (r *Runtime) detect(ctx context.Context, rec speech.Transcriber, audioURL string, d time.Duration) (string, error) {
	return r.detectAt(ctx, rec, audioURL, detectStarts(d))
}

// detectAt returns the language of a video's first audio stream as a
// transcriber detects it from detectLength of it at each of starts until
// it tells one; "" when it cannot be. Detections are kept by transcriber
// and audio.
func (r *Runtime) detectAt(ctx context.Context, rec speech.Transcriber, audioURL string, starts []time.Duration) (string, error) {
	key := rec.ID + "\x00" + audioURL
	r.detectedMu.Lock()
	lang, ok := r.detected[key]
	r.detectedMu.Unlock()
	if ok {
		return lang, nil
	}
	for _, start := range starts {
		var err error
		lang, err = rec.DetectLanguage(ctx, pluginv1.SpeechAudio_builder{
			Url: proto.String(streamURL(audioURL, 0, start, detectLength)), Limit: durationpb.New(detectLength),
		}.Build())
		if err != nil {
			return "", err
		}
		if lang != "" {
			break
		}
	}
	r.detectedMu.Lock()
	defer r.detectedMu.Unlock()
	if r.detected == nil || len(r.detected) >= detectedSize {
		r.detected = map[string]string{}
	}
	r.detected[key] = lang
	return lang, nil
}

// timedWord is a single word or character unit within a transcribed cue,
// carrying its start and end times from forced alignment or word decoding.
type timedWord struct {
	Start, End time.Duration
	Text       string
}

// timedCue pairs a transcribed subtitle cue with its optional word-level
// timestamps.
type timedCue struct {
	Cue   subtitle.Cue
	Words []timedWord
}

// transcribeCues transcribes the audio at a URL, or translates it into
// English, into cues starting from 1, prompted with what the speech likely
// follows; offset is added to their times.
func transcribeCues(ctx context.Context, rec speech.Transcriber, audioURL, language string, translate bool, name string, offset time.Duration, prompt string) ([]subtitle.Cue, error) {
	timed, err := transcribeTimedCues(ctx, rec, audioURL, language, translate, name, offset, prompt, false)
	if err != nil {
		return nil, err
	}
	cues := make([]subtitle.Cue, len(timed))
	for i, tc := range timed {
		cues[i] = tc.Cue
	}
	return cues, nil
}

// transcribeTimedCues is like transcribeCues but preserves any word-level
// timestamps returned by the transcriber and optionally runs vocal
// separation before decoding.
func transcribeTimedCues(ctx context.Context, rec speech.Transcriber, audioURL, language string, translate bool, name string, offset time.Duration, prompt string, vocalSeparation bool) ([]timedCue, error) {
	resp, err := rec.Transcribe(ctx, pluginv1.TranscribeSpeechRequest_builder{
		Audio:           pluginv1.SpeechAudio_builder{Url: proto.String(audioURL)}.Build(),
		Language:        proto.String(language),
		Translate:       proto.Bool(translate),
		Name:            proto.String(name),
		Prompt:          proto.String(prompt),
		VocalSeparation: proto.Bool(vocalSeparation),
	}.Build())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rec.ID, err)
	}
	var cues []timedCue
	for _, s := range resp.GetSegments() {
		if text := strings.TrimSpace(s.GetText()); text != "" {
			var words []timedWord
			for _, w := range s.GetWords() {
				if wt := strings.TrimSpace(w.GetText()); wt != "" {
					words = append(words, timedWord{
						Start: offset + w.GetStart().AsDuration(),
						End:   offset + w.GetEnd().AsDuration(),
						Text:  wt,
					})
				}
			}
			cues = append(cues, timedCue{
				Cue: subtitle.Cue{
					Index: len(cues) + 1, Start: offset + s.GetStart().AsDuration(), End: offset + s.GetEnd().AsDuration(), Text: text,
				},
				Words: words,
			})
		}
	}
	return cues, nil
}

// streamURL returns the URL of an audio stream of the audio route from
// start, all of it or d of it when d is positive.
func streamURL(audioURL string, stream int, start, d time.Duration) string {
	q := url.Values{"stream": {strconv.Itoa(stream)}}
	if start > 0 {
		q.Set("start", strconv.Itoa(int(start/time.Second)))
	}
	if d > 0 {
		q.Set("seconds", strconv.Itoa(int(d/time.Second)))
	}
	return audioURL + "?" + q.Encode()
}

// transcribeVideo transcribes an audio stream of the video a grant serves
// as a transcription asked for by hand does, in a work folder of its own
// removed afterwards: read, as the server reads videos searched for, and
// transcribed a segment at a time, cut at pauses.
func (r *Runtime) transcribeVideo(ctx context.Context, g audioGrant, t transcription, rec speech.Transcriber, name string) ([]subtitle.Cue, error) {
	root := cmp.Or(r.WorkDir, os.TempDir())
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("transcription work folder: %w", err)
	}
	dir, err := os.MkdirTemp(root, "search-")
	if err != nil {
		return nil, fmt.Errorf("transcription work folder: %w", err)
	}
	w := &work{dir: dir}
	defer func() { _ = w.remove() }()
	audioURL := r.grantPath(g.lib, g.path, filepath.Join(dir, audioFile))
	defer r.revoke(audioURL)
	a := newAudioRead()
	eg, ectx := errgroup.WithContext(ctx)
	eg.Go(func() error {
		return r.readAudio(ectx, audioSource{lib: g.lib, path: g.path, stream: t.Stream, name: name}, w, a, func(int) {})
	})
	var cues []subtitle.Cue
	eg.Go(func() error {
		var err error
		cues, err = r.transcribeSegments(ectx, w, a, segmentRun{
			rec: rec, language: t.Audio, translate: t.Task == "translate", audioURL: audioURL, name: name,
		})
		return err
	})
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	return cues, nil
}

// DownloadSubtitle implements SubtitleProviderServiceClient: the
// transcriber transcribes the audio stream, as SubRip; that of a video the
// server serves is read and transcribed as transcribeVideo does.
func (tr *transcriber) DownloadSubtitle(ctx context.Context, req *pluginv1.DownloadSubtitleRequest) (*pluginv1.DownloadSubtitleResponse, error) {
	var t transcription
	if err := json.Unmarshal([]byte(req.GetId()), &t); err != nil {
		return nil, fmt.Errorf("invalid subtitle ID %q: %w", req.GetId(), err)
	}
	v := req.GetVideo()
	if v.GetAudioUrl() == "" {
		return nil, fmt.Errorf("%w: the video's audio is not served", ErrUnavailable)
	}
	list := tr.transcribers(ctx)
	i := slices.IndexFunc(list, func(rec speech.Transcriber) bool { return rec.ID == req.GetProvider() })
	if i < 0 {
		return nil, fmt.Errorf("%w: no transcriber %s", ErrUnavailable, req.GetProvider())
	}
	rec := list[i]
	start := tr.r.now()
	tr.r.logger().InfoContext(ctx, "transcription starting", "transcriber", rec.ID, "task", t.Task, "file", v.GetFileName())
	var cues []subtitle.Cue
	var err error
	if g, ok := tr.r.grantOf(v.GetAudioUrl()); ok && g.file == "" {
		cues, err = tr.r.transcribeVideo(ctx, g, t, rec, v.GetFileName())
	} else {
		cues, err = transcribeCues(ctx, rec, streamURL(v.GetAudioUrl(), t.Stream, 0, 0), t.Audio, t.Task == "translate", v.GetFileName(), 0, "")
	}
	if err != nil {
		return nil, err
	}
	tr.r.logger().InfoContext(ctx, "transcription completed", "transcriber", rec.ID, "took", tr.r.now().Sub(start).Round(time.Second), "file", v.GetFileName())
	if len(cues) == 0 {
		return pluginv1.DownloadSubtitleResponse_builder{Failure: pluginv1.SubtitleProviderFailure_builder{
			Provider: proto.String(rec.ID), Message: proto.String("nothing was said"),
			Kind: pluginv1.SubtitleFailureKind_SUBTITLE_FAILURE_KIND_BAD_SUBTITLE.Enum(),
		}.Build()}.Build(), nil
	}
	data, err := subtitle.Write(&subtitle.Subtitle{Cues: cues}, subtitle.SRT)
	if err != nil {
		return nil, err
	}
	return pluginv1.DownloadSubtitleResponse_builder{Data: data, Format: proto.String(subtitle.SRT)}.Build(), nil
}

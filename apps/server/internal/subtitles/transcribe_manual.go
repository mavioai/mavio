package subtitles

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/sync/errgroup"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/speech"
	"github.com/mavioai/mavio/libs/acquire/subtitles"
	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/subtitle"
)

// JobTranscribe transcribes a video's audio asked for by hand; the payload
// is a TranscribePayload.
const JobTranscribe = "subtitles.transcribe"

// TranscribePayload is the payload of JobTranscribe jobs: the item whose
// first audio stream is transcribed in its own language, the transcriber,
// and the languages the transcription is then translated into.
type TranscribePayload struct {
	ItemID core.ID `json:"item_id"`
	// Transcriber is a transcriber's ID, as the transcription source's
	// providers are named; empty for the one for the language spoken.
	Transcriber string `json:"transcriber,omitempty"`
	// TranslateTo are the languages the transcription is translated into
	// by the settings' translators; those of the audio are left out.
	TranslateTo []core.SubtitleLanguage `json:"translate_to,omitempty"`
	// VocalSeparation strips background music and noise before transcribing
	// when supported by the transcriber plugin (off by default).
	VocalSeparation bool `json:"vocal_separation,omitempty"`
}

// Transcribable reports whether an item's audio can be transcribed by
// hand: with ffmpeg and a transcriber, wherever the video is stored.
func (r *Runtime) Transcribable(ctx context.Context) bool {
	return r.FFmpeg != "" && len((&transcriber{r}).transcribers(ctx)) > 0
}

// pickTranscriber returns the transcriber of an ID, or when id is empty
// the one that detects languages, and the transcribers.
func (r *Runtime) pickTranscriber(ctx context.Context, id string) (speech.Transcriber, []speech.Transcriber, error) {
	list := (&transcriber{r}).transcribers(ctx)
	if len(list) == 0 {
		return speech.Transcriber{}, nil, fmt.Errorf("%w: no transcriber", ErrUnavailable)
	}
	if id == "" {
		rec, _ := speech.Detector(list)
		return rec, list, nil
	}
	id = strings.TrimPrefix(id, TranscriptionID+"/")
	i := slices.IndexFunc(list, func(rec speech.Transcriber) bool { return rec.ID == id })
	if i < 0 {
		return speech.Transcriber{}, nil, fmt.Errorf("transcriber %s: %w", id, core.ErrNotFound)
	}
	return list[i], list, nil
}

// QueueTranscribe checks a transcription asked for by hand and queues it,
// returning its job's ID. An item is transcribed once at a time: asking
// again while its transcription waits queues nothing more.
func (r *Runtime) QueueTranscribe(ctx context.Context, p TranscribePayload) (core.ID, error) {
	s := r.settings()
	t, err := r.load(ctx, p.ItemID, &s)
	if err != nil {
		return core.ID{}, err
	}
	if r.FFmpeg == "" {
		return core.ID{}, fmt.Errorf("%w: the server has no ffmpeg to read the audio with", ErrUnavailable)
	}
	if len(t.sources) == 0 || !slices.ContainsFunc(t.source().Streams, isAudio) {
		return core.ID{}, fmt.Errorf("%w: %s has no audio", core.ErrInvalid, t.item.Name)
	}
	if _, _, err := r.pickTranscriber(ctx, p.Transcriber); err != nil {
		return core.ID{}, err
	}
	for _, l := range p.TranslateTo {
		if err := l.Validate(); err != nil {
			return core.ID{}, err
		}
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return core.ID{}, err
	}
	job := core.Job{
		ID: core.NewID(), Kind: JobTranscribe, Payload: payload, Priority: core.JobPriorityHigh, MaxAttempts: transcribeAttempts, RunAt: r.now(),
		UniqueKey: JobTranscribe + ":" + p.ItemID.String(),
	}
	if _, err := r.Store.Jobs().Enqueue(ctx, &job); err != nil {
		return core.ID{}, fmt.Errorf("queue subtitle transcription: %w", err)
	}
	return job.ID, nil
}

// transcribeAttempts is how often a transcription is attempted; each
// retry resumes what the one before did.
const transcribeAttempts = 3

// isAudio reports whether a stream is one of the video's audio streams.
func isAudio(st core.MediaStream) bool { return st.Kind == core.StreamAudio && st.ExternalPath == "" }

// Transcribe transcribes the first audio stream of an item's video in its
// own language, as tagged or else detected, saves the transcription as a
// subtitle file and queues its translations into the languages asked for.
// Unlike the transcription source of searches it reads videos on cloud
// drives too: all of the video, once. What it has done is kept in its
// work folder until the transcription is saved, so that a retry resumes
// with what failed: the audio's segment, the transcription or its saving.
func (r *Runtime) Transcribe(ctx context.Context, p TranscribePayload) (core.SubtitleHistoryEvent, error) {
	return r.transcribe(ctx, core.ID{}, p)
}

// errCanceled is the error of a transcription canceled.
var errCanceled = errors.New("transcription canceled")

// canceledFile marks the work folder of a transcription canceled, holding
// its job's ID, for the attempt that runs it next.
const canceledFile = "canceled"

// transcribe is Transcribe as a job runs it, recording its progress. A
// transcription canceled fails for good, and what it did is removed.
func (r *Runtime) transcribe(ctx context.Context, jobID core.ID, p TranscribePayload) (core.SubtitleHistoryEvent, error) {
	s := r.settings()
	t, err := r.load(ctx, p.ItemID, &s)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	if r.FFmpeg == "" || len(t.sources) == 0 {
		return core.SubtitleHistoryEvent{}, fmt.Errorf("%w: the audio of %s is not read", ErrUnavailable, t.item.Name)
	}
	rec, list, err := r.pickTranscriber(ctx, p.Transcriber)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	w, err := r.work(t)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	prog := r.progressOf(jobID, w)
	if w == nil {
		return r.transcribeDirect(ctx, t, p, rec, list, prog, &s)
	}
	if !jobID.IsZero() {
		if data, err := os.ReadFile(filepath.Join(w.dir, canceledFile)); err == nil && string(data) == jobID.String() {
			return core.SubtitleHistoryEvent{}, r.dropWork(ctx, w)
		}
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		r.runningMu.Lock()
		if r.running == nil {
			r.running = map[core.ID]context.CancelCauseFunc{}
		}
		r.running[jobID] = cancel
		r.runningMu.Unlock()
		defer func() {
			r.runningMu.Lock()
			delete(r.running, jobID)
			r.runningMu.Unlock()
		}()
	}
	e, err := r.transcribeWork(ctx, t, p, rec, list, w, prog, &s)
	if err != nil && errors.Is(context.Cause(ctx), errCanceled) {
		return core.SubtitleHistoryEvent{}, r.dropWork(ctx, w)
	}
	return e, err
}

// dropWork removes the work of a transcription canceled, returning the
// error failing its job for good.
func (r *Runtime) dropWork(ctx context.Context, w *work) error {
	if err := w.remove(); err != nil {
		r.logger().WarnContext(ctx, "remove transcription work folder", "folder", w.dir, "err", err)
	}
	return core.Canceled(errCanceled)
}

// CancelTranscription cancels a transcription asked for by hand that has
// not finished: a pending job is canceled immediately (freeing its unique key),
// while a running job is stopped and its work folder removed.
func (r *Runtime) CancelTranscription(ctx context.Context, jobID core.ID) error {
	job, err := r.transcriptionJob(ctx, jobID)
	if err != nil {
		return err
	}
	if job.State == core.JobSucceeded || job.State == core.JobFailed || job.State == core.JobCanceled {
		return fmt.Errorf("%w: transcription %s has finished", core.ErrInvalid, jobID)
	}
	var p TranscribePayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return fmt.Errorf("transcription payload of %s: %w", job.ID, err)
	}
	s := r.settings()
	var w *work
	if t, err := r.load(ctx, p.ItemID, &s); err == nil {
		w, _ = r.work(t)
	}
	// Cancel a pending job directly in the queue so it does not linger in
	// waiting state or block a new transcription for the same item.
	if job.State == core.JobPending {
		canceled, err := r.Store.Jobs().Cancel(ctx, jobID, errCanceled.Error())
		if err != nil {
			return fmt.Errorf("cancel transcription %s: %w", jobID, err)
		}
		if canceled {
			if w != nil {
				if prog, ok := r.keptProgress(p.ItemID); ok && prog.JobID == jobID {
					_ = w.remove()
				}
			}
			return nil
		}
	}
	if w != nil {
		if err := writeAtomic(filepath.Join(w.dir, canceledFile), func(f *os.File) error {
			_, err := f.WriteString(jobID.String())
			return err
		}); err != nil {
			return fmt.Errorf("cancel transcription %s: %w", jobID, err)
		}
	}
	r.runningMu.Lock()
	defer r.runningMu.Unlock()
	if cancel, ok := r.running[jobID]; ok {
		cancel(errCanceled)
	}
	return nil
}

// transcribeDirect transcribes without a work folder: the transcriber
// reads all of the audio from the video at once.
func (r *Runtime) transcribeDirect(ctx context.Context, t *target, p TranscribePayload, rec speech.Transcriber, list []speech.Transcriber, prog *progress, s *core.SubtitleSettings) (core.SubtitleHistoryEvent, error) {
	audioURL := r.grantAudio(t)
	defer r.revoke(audioURL)
	prog.start(&prog.Language, "")
	audio, err := r.spokenLanguage(ctx, t, rec, list, audioURL, nil)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	prog.finish(&prog.Language, audio)
	rec, err = transcriberFor(rec, list, p, audio)
	r.warnSmallModel(ctx, rec, audio)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	id, f := transcriptionFound(r, rec, audio)
	video := pluginv1.SubtitleVideo_builder{
		FileName: proto.String(path.Base(t.source().Path)), AudioUrl: proto.String(audioURL),
	}.Build()
	start := r.now()
	prog.start(&prog.Transcribe, rec.ID)
	data, format, err := r.fetch(ctx, t, f, video, s)
	if err != nil {
		return core.SubtitleHistoryEvent{}, transcribeError(t, err)
	}
	prog.finish(&prog.Transcribe, "")
	return r.saveTranscription(ctx, t, p, rec, audio, id, format, data, start, nil, prog, s)
}

// transcribeWork transcribes the audio as it is read into the work
// folder: its language is told from the first of it holding speech, and
// each segment is transcribed once it is read, so that reading and
// transcribing take the time of the longer. A retry resumes with what
// earlier attempts read and transcribed.
func (r *Runtime) transcribeWork(ctx context.Context, t *target, p TranscribePayload, rec speech.Transcriber, list []speech.Transcriber, w *work, prog *progress, s *core.SubtitleSettings) (core.SubtitleHistoryEvent, error) {
	src := audioSource{lib: t.lib, path: t.source().Path, name: t.item.Name, length: t.source().Duration}
	audioURL := r.grantFile(t, filepath.Join(w.dir, audioFile))
	defer r.revoke(audioURL)
	if prog.Audio.Finished == nil {
		prog.start(&prog.Audio, "")
		prog.set(func() { prog.Audio.Total = segments(src.length) })
	}
	a := newAudioRead()
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		err := r.readAudio(gctx, src, w, a, func(n int) {
			prog.set(func() { prog.Audio.Done = max(n, prog.Audio.Done) })
		})
		if err == nil && prog.Audio.Finished == nil {
			prog.set(func() { prog.Audio.Total = prog.Audio.Done })
			prog.finish(&prog.Audio, "")
		}
		return err
	})
	var e core.SubtitleHistoryEvent
	g.Go(func() error {
		var err error
		e, err = r.transcribeRead(gctx, t, p, rec, list, w, a, audioURL, prog, s)
		return err
	})
	if err := g.Wait(); err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	return e, nil
}

// transcribeRead tells the language spoken and transcribes the audio read
// into the work folder, then saves the transcription.
func (r *Runtime) transcribeRead(ctx context.Context, t *target, p TranscribePayload, rec speech.Transcriber, list []speech.Transcriber, w *work, a *audioRead, audioURL string, prog *progress, s *core.SubtitleSettings) (core.SubtitleHistoryEvent, error) {
	prog.start(&prog.Language, "")
	audio, err := r.spokenLanguage(ctx, t, rec, list, audioURL, a)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	prog.finish(&prog.Language, audio)
	rec, err = transcriberFor(rec, list, p, audio)
	r.warnSmallModel(ctx, rec, audio)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	id, _ := transcriptionFound(r, rec, audio)
	start := r.now()
	prog.start(&prog.Transcribe, rec.ID)
	cues, err := r.transcribeSegments(ctx, w, a, segmentRun{
		rec: rec, language: audio, audioURL: audioURL, name: path.Base(t.source().Path),
		names: r.promptNames(ctx, t, audio), length: t.source().Duration,
		settings: s, vocalSeparation: p.VocalSeparation,
		progress: func(done, total int) {
			prog.set(func() { prog.Transcribe.Done, prog.Transcribe.Total = done, total })
		},
	})
	var data []byte
	format := subtitle.SRT
	if err == nil && len(cues) == 0 {
		err = fmt.Errorf("%w: nothing was said", errBadSubtitle)
	}
	if err == nil {
		prog.finish(&prog.Transcribe, "")
		cues = r.proofreadTranscription(ctx, t, audio, cues, prog, s)
		data, err = subtitle.Write(&subtitle.Subtitle{Cues: cues}, subtitle.SRT)
	}
	if err == nil {
		original := t.profile != nil && t.profile.OriginalFormat
		data, format, err = r.prepare(data, subtitle.SRT, audio, original, s)
	}
	if err != nil {
		return core.SubtitleHistoryEvent{}, transcribeError(t, err)
	}
	return r.saveTranscription(ctx, t, p, rec, audio, id, format, data, start, w, prog, s)
}

// transcriberFor returns the transcriber of a language spoken: the one
// asked for, else the one for the language, such as a Japanese model for
// Japanese.
func transcriberFor(rec speech.Transcriber, list []speech.Transcriber, p TranscribePayload, audio string) (speech.Transcriber, error) {
	if p.Transcriber == "" {
		if preferred := speech.For(list, audio); len(preferred) > 0 {
			rec = preferred[0]
		}
	}
	if !speech.Speaks(rec.Info.GetLanguages(), audio) {
		return rec, fmt.Errorf("%w: %s does not transcribe %s", ErrUnavailable, rec.ID, languageName(audio, false))
	}
	return rec, nil
}

// smallModel is the best quality of transcribers' models made for
// English, which mishear or leave out much of other languages.
const smallModel = 3

// warnSmallModel logs a transcriber of a model made for English
// transcribing another language.
func (r *Runtime) warnSmallModel(ctx context.Context, rec speech.Transcriber, audio string) {
	if q := rec.Info.GetQuality(); q > 0 && q <= smallModel && speech.Base(audio) != "en" {
		r.logger().WarnContext(ctx, "a small transcription model for a language other than English: choose a larger one",
			"transcriber", rec.ID, "language", audio)
	}
}

// transcriptionFound returns the subtitle ID of a transcription in a
// language, and the subtitle it is as the transcription source finds it.
func transcriptionFound(r *Runtime, rec speech.Transcriber, audio string) (string, *found) {
	id, _ := json.Marshal(transcription{Task: "transcribe", Audio: audio})
	f := &found{
		Candidate: subtitles.Candidate{
			Provider: providerName(TranscriptionID, rec.ID), ID: string(id),
			Language: core.SubtitleLanguage{Language: audio}, Matches: subtitles.Matches{},
		},
		plugin: Provider{ID: TranscriptionID, Client: &transcriber{r}}, provider: rec.ID,
		remote: pluginv1.RemoteSubtitle_builder{Format: proto.String(subtitle.SRT)}.Build(),
	}
	return string(id), f
}

// transcribeError describes a transcription that failed; a subtitle that
// is no good is invalid.
func transcribeError(t *target, err error) error {
	if errors.Is(err, errBadSubtitle) {
		err = fmt.Errorf("%w: %w", core.ErrInvalid, err)
	}
	return fmt.Errorf("transcribe %s: %w", t.item.Name, err)
}

// saveTranscription saves a transcription beside the video, records it
// and queues its translations, then removes the work folder.
func (r *Runtime) saveTranscription(ctx context.Context, t *target, p TranscribePayload, rec speech.Transcriber, audio, id, format string, data []byte, start time.Time, w *work, prog *progress, s *core.SubtitleSettings) (core.SubtitleHistoryEvent, error) {
	lang := core.SubtitleLanguage{Language: audio}
	provider := providerName(TranscriptionID, rec.ID)
	prog.start(&prog.Save, "")
	saved, err := r.save(onSaveRetry(ctx, func(err error) {
		prog.start(&prog.Save, "waiting for the storage: "+err.Error())
	}), t, lang, format, data, s)
	if err != nil {
		return core.SubtitleHistoryEvent{}, fmt.Errorf("save transcription of %s: %w", t.item.Name, err)
	}
	e := core.SubtitleHistoryEvent{
		ID: core.NewID(), Action: core.SubtitleManual, ItemID: t.item.ID, Date: r.now(), Language: lang,
		Provider: provider, SubtitleID: id, Path: saved, VideoPath: t.source().Path,
		Description: fmt.Sprintf("%s subtitles transcribed by %s in %s.", lang, rec.ID, r.now().Sub(start).Round(time.Second)),
	}
	if t.series != nil {
		e.ParentID = t.series.ID
	}
	if err := r.record(ctx, t, &e); err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	prog.finish(&prog.Save, saved)
	var translations []TranscriptionTranslation
	for _, l := range p.TranslateTo {
		if sameLanguage(l.Language, audio) {
			continue
		}
		tt := TranscriptionTranslation{Language: l}
		id, err := r.QueueTranslate(ctx, TranslatePayload{ItemID: t.item.ID, Path: saved, Language: l, Transcribed: true})
		if err != nil {
			r.logger().WarnContext(ctx, "queue translation of transcription", "item", t.item.ID, "language", l, "err", err)
			tt.Error = err.Error()
		}
		tt.JobID = id
		translations = append(translations, tt)
	}
	prog.set(func() { prog.Translations = translations })
	prog.result(ctx)
	if w != nil {
		if err := w.remove(); err != nil {
			r.logger().WarnContext(ctx, "remove transcription work folder", "item", t.item.ID, "err", err)
		}
	}
	return e, nil
}

const (
	// transcribeTries is how often a segment is transcribed before the
	// attempt fails, and transcribeRetryDelay the wait before the second
	// try, doubled after each: a transcriber's service restarting, as
	// speaches does after a crash, is back by then.
	transcribeTries      = 4
	transcribeRetryDelay = 15 * time.Second
	// detectSpeech is how much speech the span a language is detected
	// from holds for the detection not to wait for more of the audio, and
	// leastDetectSpeech the least it holds to be tried; detectWait is how
	// much of the audio is waited for at most.
	enoughDetectSpeech = 15 * time.Second
	leastDetectSpeech  = 3 * time.Second
	detectWait         = 30 * time.Minute
)

// segmentRun is a transcription of audio read into a work folder.
type segmentRun struct {
	rec speech.Transcriber
	// language is the language spoken, BCP 47; translate translates it
	// into English.
	language  string
	translate bool
	// audioURL serves the audio file.
	audioURL string
	// name is the video's file name, for the transcriber's logs.
	name string
	// names prompt each segment.
	names string
	// length is the audio's as known before it is read, 0 when unknown,
	// to tell how many segments there are until all of it is.
	length time.Duration
	// settings enables LLM semantic re-segmentation of word-timed cues
	// when an AI model is configured; nil skips it.
	settings *core.SubtitleSettings
	// vocalSeparation asks the transcriber plugin to separate vocals from
	// background music before decoding.
	vocalSeparation bool
	// progress is told how many segments are transcribed, and how many
	// there are, 0 when unknown; nil tells nothing.
	progress func(done, total int)
}

// transcribeSegments transcribes the audio as it is read into the work
// folder, a segment at a time once it is read, so that its progress is
// told and a retry resumes from the segment that failed. The segments are
// cut at pauses, so that no sentence is heard in halves, and each is
// prompted with the names; of the cues, those
// likely made up are left out, those too long or too wide split at the
// pauses in them, and all fitted to the speech they are of, as the VAD
// tells it.
func (r *Runtime) transcribeSegments(ctx context.Context, w *work, a *audioRead, j segmentRun) ([]subtitle.Cue, error) {
	key := j.language
	if j.translate {
		key += ".en"
	}
	tell := func(done, total int) {
		if j.progress != nil {
			j.progress(done, total)
		}
	}
	var cues []subtitle.Cue
	start := time.Duration(0)
	prevEnd := time.Duration(0)
	for i := 0; ; i++ {
		v, length, done, err := a.wait(ctx, start+segmentLength)
		if err != nil {
			return nil, err
		}
		last := done && length-start <= segmentLength
		var end, nextStart time.Duration
		if !last {
			end, nextStart = nextSegmentCut(v, start, segmentLength)
		}
		total := segmentsLeft(v, start, length, done, j.length) + i
		tell(i, total)
		kept, ok, err := w.segment(j.rec.ID, key, start)
		if err != nil {
			return nil, fmt.Errorf("read the kept transcription: %w", err)
		}
		if !ok {
			var span time.Duration // the rest, for the last one
			if !last {
				span = end - start
			}
			var timed []timedCue
			if timed, err = r.transcribeSegmentTimed(ctx, j, start, span, j.names); err != nil {
				return nil, fmt.Errorf("from %s: %w", start, err)
			}
			cleaned := cleanTimedCues(timed, v, j.language, j.vocalSeparation)
			reseg := r.resegmentTranscription(ctx, j.language, cleaned, j.settings)
			tidyVoice := v
			if j.vocalSeparation {
				tidyVoice = nil
			}
			kept = retimeAnomalousStarts(tidyCues(splitCues(dedupConsecutiveCues(mergeFragments(reseg)), v), tidyVoice), j.language)
			if err := w.keepSegment(j.rec.ID, key, start, kept); err != nil {
				return nil, fmt.Errorf("keep the transcription: %w", err)
			}
		}
		cues = mergeSegmentCues(cues, kept, start, prevEnd)
		tell(i+1, total)
		if last {
			break
		}
		prevEnd = end
		start = nextStart
	}
	for i := range cues {
		cues[i].Index = i + 1
		if i > 0 && cues[i-1].End > cues[i].Start {
			cues[i-1].End = max(cues[i-1].Start, cues[i].Start)
		}
	}
	return cues, nil
}

// segmentsLeft returns how many segments are left of audio from start:
// as nextSegmentCut cuts them once all of it is read, else as the length
// known before it is tells, roughly; 0 when it is unknown.
func segmentsLeft(v voice, start, length time.Duration, done bool, known time.Duration) int {
	if done {
		n := 1
		for s := start; length-s > segmentLength; n++ {
			_, s = nextSegmentCut(v, s, segmentLength)
		}
		return n
	}
	if known <= start {
		return 0
	}
	step := segmentLength - cutSearch/2
	return max(int((known-start+step-1)/step), 1)
}

// transcribeSegmentTimed transcribes span of the audio from start, the
// rest of it when span is 0, preserving word-level timestamps and trying
// again after failures worth retrying.
func (r *Runtime) transcribeSegmentTimed(ctx context.Context, j segmentRun, start, span time.Duration, prompt string) ([]timedCue, error) {
	delay := cmp.Or(r.retryDelay, transcribeRetryDelay)
	for try := 1; ; try++ {
		cues, err := transcribeTimedCues(ctx, j.rec, streamURL(j.audioURL, 0, start, span), j.language, j.translate, j.name, start, prompt, j.vocalSeparation)
		if err == nil || try == transcribeTries || ctx.Err() != nil || !retryable(err) {
			return cues, err
		}
		r.logger().WarnContext(ctx, "transcribe segment", "from", start, "try", try, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
	}
}

// retryable reports whether a transcriber's failure may pass: not one of
// what it was asked, its configuration or its credentials.
func retryable(err error) bool {
	switch connect.CodeOf(err) {
	case connect.CodeNotFound, connect.CodeInvalidArgument, connect.CodeUnauthenticated, connect.CodePermissionDenied,
		connect.CodeFailedPrecondition, connect.CodeUnimplemented, connect.CodeCanceled:
		return false
	}
	return true
}

// detectFrom returns where in the audio being read its language is
// detected from, in turn: the spans of detectLength holding the most
// speech of what is read once one holds enough of it, or detectWait of it
// is read, or all of it; where detectStarts tells when none holds any.
func detectFrom(ctx context.Context, a *audioRead) ([]time.Duration, error) {
	for until := segmentLength; ; until += segmentLength {
		v, length, done, err := a.wait(ctx, until)
		if err != nil {
			return nil, err
		}
		starts := densest(v, length, detectLength, detectTries/2, leastDetectSpeech)
		enough := len(starts) > 0 && v.speaking(starts[0], starts[0]+detectLength) >= enoughDetectSpeech
		if enough || done || until >= detectWait {
			if len(starts) == 0 {
				return detectStarts(length), nil
			}
			return starts, nil
		}
	}
}

// spokenLanguage returns the language spoken in the first audio stream of
// the target's video as detected from the audio itself by the broadest
// transcriber. Container language tags are notoriously wrong on rip/encode
// files (e.g. Japanese audio tagged "eng"), so the stream's tag is used
// only as a fallback when no speech language could be detected from audio.
func (r *Runtime) spokenLanguage(ctx context.Context, t *target, rec speech.Transcriber, list []speech.Transcriber, audioURL string, a *audioRead) (string, error) {
	src := t.source()
	i := slices.IndexFunc(src.Streams, isAudio)
	if i < 0 {
		return "", fmt.Errorf("%w: %s has no audio", core.ErrInvalid, t.item.Name)
	}
	detector := rec
	if d, ok := speech.Detector(list); ok {
		detector = d
	}
	starts := detectStarts(t.source().Duration)
	if a != nil {
		var err error
		if starts, err = detectFrom(ctx, a); err != nil {
			return "", err
		}
	}
	l, err := r.detectAt(ctx, detector, audioURL, starts)
	if err != nil {
		return "", fmt.Errorf("detect the language of %s: %w", t.item.Name, err)
	}
	if l != "" {
		return l, nil
	}
	if code := src.Streams[i].Language; code != "" && !slices.Contains(ambiguousCodes, strings.ToLower(code)) {
		if fallback := spoken(code); fallback != "" {
			return fallback, nil
		}
	}
	return "", fmt.Errorf("%w: the language spoken in %s was not detected", ErrUnavailable, t.item.Name)
}

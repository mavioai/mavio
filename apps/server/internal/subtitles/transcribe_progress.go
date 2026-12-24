package subtitles

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/subtitle"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
)

// progressFile is a transcription's progress in its work folder.
const progressFile = "progress.json"

// TranscriptionStep is a step of a transcription asked for by hand: when
// it started and finished, as its last attempt left it.
type TranscriptionStep struct {
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
	// Done and Total count the audio's segments read; Total is 0 when the
	// video's length is unknown.
	Done  int `json:"done,omitempty"`
	Total int `json:"total,omitempty"`
	// Detail is what the step found or used: the language spoken, the
	// transcriber, the subtitle file saved.
	Detail string `json:"detail,omitempty"`
}

// TranscriptionTranslation is a translation a transcription queued.
type TranscriptionTranslation struct {
	Language core.SubtitleLanguage `json:"language"`
	// JobID is its job's; zero when it was not queued, as Error tells.
	JobID core.ID `json:"job_id,omitzero"`
	Error string  `json:"error,omitempty"`
}

// TranscriptionProgress is what a transcription asked for by hand did:
// kept in its work folder while it runs, so that a retry resumes it, and
// as its job's result once it succeeds.
type TranscriptionProgress struct {
	// JobID is the job whose attempts made the progress.
	JobID        core.ID                    `json:"job_id"`
	Audio        TranscriptionStep          `json:"audio"`
	Language     TranscriptionStep          `json:"language"`
	Transcribe   TranscriptionStep          `json:"transcribe"`
	Proofread    TranscriptionStep          `json:"proofread,omitempty"`
	Save         TranscriptionStep          `json:"save"`
	Translations []TranscriptionTranslation `json:"translations,omitempty"`
}

// progress records a transcription's progress as it goes; the audio's
// reading and its transcription record theirs at once.
type progress struct {
	r  *Runtime
	w  *work
	mu sync.Mutex
	TranscriptionProgress
}

// progressOf returns the progress of a job's transcription, resuming what
// an earlier attempt of it left in the work folder.
func (r *Runtime) progressOf(jobID core.ID, w *work) *progress {
	p := &progress{r: r, w: w}
	if w != nil {
		if data, err := os.ReadFile(filepath.Join(w.dir, progressFile)); err == nil {
			_ = json.Unmarshal(data, &p.TranscriptionProgress)
		}
	}
	if p.JobID != jobID {
		// Another job's: what it did is in the folder still, but its
		// steps are this job's to time.
		p.TranscriptionProgress = TranscriptionProgress{JobID: jobID}
	}
	return p
}

// set changes the progress and keeps it.
func (p *progress) set(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f()
	p.saveLocked()
}

// start marks a step started, with what it uses; a step an earlier
// attempt of the job started and did not finish keeps its start, so that
// its time is that of all its attempts.
func (p *progress) start(s *TranscriptionStep, detail string) {
	p.set(func() {
		now := p.r.now()
		if s.Started == nil || s.Finished != nil {
			s.Started = &now
		}
		s.Finished, s.Detail = nil, detail
	})
}

// finish marks a step finished, with what it found.
func (p *progress) finish(s *TranscriptionStep, detail string) {
	p.set(func() {
		now := p.r.now()
		if s.Started == nil {
			s.Started = &now
		}
		s.Finished = &now
		if detail != "" {
			s.Detail = detail
		}
	})
}

// save keeps the progress in the work folder.
func (p *progress) save() { p.set(func() {}) }

func (p *progress) saveLocked() {
	if p.w == nil {
		return
	}
	data, err := json.Marshal(p.TranscriptionProgress)
	if err == nil {
		err = writeAtomic(filepath.Join(p.w.dir, progressFile), func(f *os.File) error {
			_, err := f.Write(data)
			return err
		})
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.r.logger().Warn("keep transcription progress", "folder", p.w.dir, "err", err)
	}
}

// result records the progress as the job's result.
func (p *progress) result(ctx context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if data, err := json.Marshal(p.TranscriptionProgress); err == nil {
		library.SetResult(ctx, string(data))
	}
}

// segments returns how many segments a video's audio is read in; 0 when
// its length is unknown.
func segments(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int((d + segmentLength - 1) / segmentLength)
}

// Transcription is a transcription asked for by hand, as its job and the
// progress of its attempts tell.
type Transcription struct {
	Job      core.Job
	Payload  TranscribePayload
	ItemName string
	Progress TranscriptionProgress
	// TranscriberName is the name of the transcriber that transcribes it,
	// or of the one asked for; only Transcription tells it.
	TranscriberName string
	// Translations are the jobs of the translations it queued, by ID; a
	// job purged since is missing.
	Translations map[core.ID]core.Job
	// Cues are those of the segments transcribed so far while it has not
	// finished; only Transcription tells them.
	Cues []subtitle.Cue
}

// Transcriptions lists the transcriptions asked for by hand, most
// recently asked for first, and how many there are.
func (r *Runtime) Transcriptions(ctx context.Context, limit, offset int) ([]Transcription, int, error) {
	page, err := r.Store.Jobs().List(ctx, core.JobQuery{Kinds: []string{JobTranscribe}, Limit: limit, Offset: offset})
	if err != nil {
		return nil, 0, err
	}
	out := make([]Transcription, 0, len(page.Items))
	for _, job := range page.Items {
		tr, err := r.transcription(ctx, job)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, tr)
	}
	return out, page.Total, nil
}

// Transcription returns a transcription asked for by hand by its job's ID.
func (r *Runtime) Transcription(ctx context.Context, jobID core.ID) (Transcription, error) {
	job, err := r.transcriptionJob(ctx, jobID)
	if err != nil {
		return Transcription{}, err
	}
	tr, err := r.transcription(ctx, job)
	if err != nil {
		return Transcription{}, err
	}
	if id := cmp.Or(tr.Progress.Transcribe.Detail, strings.TrimPrefix(tr.Payload.Transcriber, TranscriptionID+"/")); id != "" {
		for _, rec := range (&transcriber{r}).transcribers(ctx) {
			if rec.ID == id {
				tr.TranscriberName = cmp.Or(rec.Info.GetName(), rec.ID)
			}
		}
	}
	if tr.Job.State != core.JobSucceeded && tr.Progress.Transcribe.Detail != "" {
		tr.Cues = r.keptCues(tr.Payload.ItemID, tr.Progress.Transcribe.Detail, tr.Progress.Language.Detail)
	}
	return tr, nil
}

// keptCues returns the cues kept in the work folder of an item's
// transcription by a transcriber in a language, in order.
func (r *Runtime) keptCues(itemID core.ID, transcriber, language string) []subtitle.Cue {
	if r.WorkDir == "" || language == "" {
		return nil
	}
	pattern := filepath.Base((&work{}).segmentFile(transcriber, language, 0))
	pattern = strings.TrimSuffix(pattern, "000000.srt") + "[0-9]*.srt"
	files, err := filepath.Glob(filepath.Join(r.WorkDir, itemID.String()+"-*", pattern))
	if err != nil || len(files) == 0 {
		return nil
	}
	slices.Sort(files)
	var out []subtitle.Cue
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil || len(strings.TrimSpace(string(data))) == 0 {
			continue
		}
		if sub, err := subtitle.Parse(data, subtitle.SRT); err == nil {
			out = append(out, sub.Cues...)
		}
	}
	return out
}

func (r *Runtime) transcriptionJob(ctx context.Context, jobID core.ID) (core.Job, error) {
	page, err := r.Store.Jobs().List(ctx, core.JobQuery{IDs: []core.ID{jobID}, Kinds: []string{JobTranscribe}})
	if err != nil {
		return core.Job{}, err
	}
	if len(page.Items) == 0 {
		return core.Job{}, fmt.Errorf("transcription %s: %w", jobID, core.ErrNotFound)
	}
	return page.Items[0], nil
}

func (r *Runtime) transcription(ctx context.Context, job core.Job) (Transcription, error) {
	tr := Transcription{Job: job}
	if err := json.Unmarshal(job.Payload, &tr.Payload); err != nil {
		return Transcription{}, fmt.Errorf("transcription payload of %s: %w", job.ID, err)
	}
	it, err := r.Store.Items().Get(ctx, tr.Payload.ItemID)
	switch {
	case err == nil:
		tr.ItemName = it.Name
	case !errors.Is(err, core.ErrNotFound):
		return Transcription{}, err
	}
	if job.State == core.JobSucceeded && job.Result != "" {
		_ = json.Unmarshal([]byte(job.Result), &tr.Progress)
	} else if p, ok := r.keptProgress(tr.Payload.ItemID); ok && p.JobID == job.ID {
		tr.Progress = p
	}
	var ids []core.ID
	for _, t := range tr.Progress.Translations {
		if !t.JobID.IsZero() {
			ids = append(ids, t.JobID)
		}
	}
	if len(ids) > 0 {
		page, err := r.Store.Jobs().List(ctx, core.JobQuery{IDs: ids})
		if err != nil {
			return Transcription{}, err
		}
		tr.Translations = map[core.ID]core.Job{}
		for _, j := range page.Items {
			tr.Translations[j.ID] = j
		}
	}
	return tr, nil
}

// keptProgress returns the progress kept in the work folder of an item's
// transcription.
func (r *Runtime) keptProgress(itemID core.ID) (TranscriptionProgress, bool) {
	if r.WorkDir == "" {
		return TranscriptionProgress{}, false
	}
	dirs, err := filepath.Glob(filepath.Join(r.WorkDir, itemID.String()+"-*"))
	if err != nil {
		return TranscriptionProgress{}, false
	}
	for _, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, progressFile))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var p TranscriptionProgress
		if err == nil && json.Unmarshal(data, &p) == nil {
			return p, true
		}
	}
	return TranscriptionProgress{}, false
}

// RetryFrom names the step a retried transcription starts again from.
type RetryFrom string

// The steps a retry starts again from; RetryResume resumes with all the
// failed one left.
const (
	RetryResume     RetryFrom = ""
	RetryAudio      RetryFrom = "audio"
	RetryLanguage   RetryFrom = "language"
	RetryTranscribe RetryFrom = "transcribe"
	RetrySave       RetryFrom = "save"
)

// RetryTranscription asks again for a transcription that failed or
// succeeded, returning the new job's ID: one that failed resumes with what
// it left, or starts again from a step, dropping what that step and the
// ones after it did; one that succeeded, its work folder removed once it
// saved, starts again from reading the audio, its subtitle and
// translations replaced when the new one saves. The language is told
// again in every attempt, so starting again from it drops the transcribed
// segments, as from transcribing.
func (r *Runtime) RetryTranscription(ctx context.Context, jobID core.ID, from RetryFrom) (core.ID, error) {
	job, err := r.transcriptionJob(ctx, jobID)
	if err != nil {
		return core.ID{}, err
	}
	switch job.State {
	case core.JobFailed, core.JobCanceled:
	case core.JobSucceeded:
		from = RetryAudio
	default:
		return core.ID{}, fmt.Errorf("%w: transcription %s has not finished", core.ErrInvalid, jobID)
	}
	var p TranscribePayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return core.ID{}, fmt.Errorf("transcription payload of %s: %w", job.ID, err)
	}
	var w *work
	prog, kept := r.keptProgress(p.ItemID)
	kept = kept && prog.JobID == jobID
	if kept {
		s := r.settings()
		if t, err := r.load(ctx, p.ItemID, &s); err == nil {
			w, _ = r.work(t)
		}
	}
	if w != nil {
		// The failed job no longer runs, so what it left is dropped
		// before the new one is queued.
		if prog, err = w.restart(prog, from); err != nil {
			return core.ID{}, err
		}
	}
	id, err := r.QueueTranscribe(ctx, p)
	if err != nil {
		return core.ID{}, err
	}
	// The new job takes over the progress of the failed one.
	if w != nil && from != RetryAudio {
		prog.JobID = id
		(&progress{r: r, w: w, TranscriptionProgress: prog}).save()
	}
	return id, nil
}

// restart drops what a step and the ones after it did in the work folder,
// returning the progress left.
func (w *work) restart(prog TranscriptionProgress, from RetryFrom) (TranscriptionProgress, error) {
	switch from {
	case RetryResume:
		return prog, nil
	case RetryAudio:
		if err := w.remove(); err != nil {
			return prog, fmt.Errorf("remove the transcription work folder: %w", err)
		}
		return TranscriptionProgress{}, nil
	case RetryLanguage, RetryTranscribe:
		files, err := filepath.Glob(filepath.Join(w.dir, "transcription.*.srt"))
		if err != nil {
			return prog, err
		}
		for _, f := range files {
			if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return prog, fmt.Errorf("remove a transcribed segment: %w", err)
			}
		}
		if from == RetryLanguage {
			prog.Language = TranscriptionStep{}
		}
		prog.Transcribe = TranscriptionStep{}
		prog.Save = TranscriptionStep{}
		return prog, nil
	case RetrySave:
		prog.Save = TranscriptionStep{}
		return prog, nil
	}
	return prog, fmt.Errorf("%w: no step %q", core.ErrInvalid, from)
}

// TranslationState returns the state of a translation's job and its
// error: failed when it was not queued, "" when its job was purged.
func (tr *Transcription) TranslationState(t TranscriptionTranslation) (core.JobState, string) {
	if t.JobID.IsZero() {
		return core.JobFailed, t.Error
	}
	j, ok := tr.Translations[t.JobID]
	if !ok {
		return "", ""
	}
	return j.State, j.LastError
}

// StepState is the state of a step of a transcription: done once it
// finished, running while the job runs it, failed when its last attempt
// stopped in it, else pending.
func (tr *Transcription) StepState(s TranscriptionStep) StepState {
	switch {
	case s.Finished != nil:
		return StepDone
	case s.Started == nil:
		return StepPending
	case tr.Job.State == core.JobRunning:
		return StepRunning
	default:
		return StepFailed
	}
}

// StepState is the state of a step of a transcription.
type StepState int

// Step states.
const (
	StepPending StepState = iota
	StepRunning
	StepDone
	StepFailed
)

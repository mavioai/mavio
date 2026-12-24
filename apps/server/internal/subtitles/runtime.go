package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/mavioai/mavio/apps/server/internal/speech"
	"github.com/mavioai/mavio/apps/server/internal/zhconv"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/media/vad"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// The kinds of the subtitle jobs.
const (
	// JobSearch searches for the missing subtitles of a movie or an
	// episode; the payload is a SearchPayload.
	JobSearch = "subtitles.search"
	// JobWantedMovies and JobWantedEpisodes search for the missing
	// subtitles of every movie and episode, every
	// WantedSearchIntervalMovie and WantedSearchInterval.
	JobWantedMovies   = "subtitles.wanted_movies"
	JobWantedEpisodes = "subtitles.wanted_episodes"
	// JobWantedRefresh finds anew what every movie and episode is
	// missing, after profiles, their assignments or the settings change.
	JobWantedRefresh = "subtitles.wanted_refresh"
	// JobUpgrade searches for better subtitles than those downloaded
	// lately, every UpgradeInterval.
	JobUpgrade = "subtitles.upgrade"
)

// ErrUnavailable is the error of what cannot be done now, such as
// synchronizing subtitles without ffmpeg or of videos on cloud drives.
var ErrUnavailable = errors.New("unavailable")

// SearchPayload is the payload of JobSearch jobs.
type SearchPayload struct {
	ItemID core.ID `json:"item_id"`
}

// scheduledPayload is the payload of the recurring jobs.
type scheduledPayload struct {
	// Scheduled runs enqueue the next one.
	Scheduled bool `json:"scheduled,omitempty"`
}

// Provider is a subtitle provider plugin.
type Provider struct {
	ID     string
	Client pluginv1connect.SubtitleProviderServiceClient
}

// Translator is a subtitle translator plugin.
type Translator struct {
	ID     string
	Client pluginv1connect.SubtitleTranslatorServiceClient
}

// Activity records what happened.
type Activity interface {
	Publish(a core.Activity)
}

// Runtime acquires subtitles. Store and Subtitles are required.
type Runtime struct {
	Store core.Store
	// Settings returns the current subtitle settings; nil uses the
	// defaults.
	Settings func() core.SubtitleSettings
	// Providers returns the ready subtitle provider plugins; nil returns
	// none.
	Providers func() []Provider
	// Subtitles reads and writes the subtitle files beside videos.
	Subtitles *library.Subtitles
	// Storages opens the storage of library paths; nil opens local
	// folders only.
	Storages *library.Storages
	// Class returns the storage class of a path, which decides what the
	// server reads on its own; nil takes rclone remotes for cloud drives
	// and other paths for local disks.
	Class func(ctx context.Context, path string) core.StorageClass
	// FFmpeg is the ffmpeg synchronization reads audio with; "" does not
	// synchronize against audio.
	FFmpeg string
	// Extracted returns an embedded text subtitle stream of a video's source
	// and its format; nil extracts none.
	Extracted func(ctx context.Context, itemID core.ID, src *core.MediaSource, st *core.MediaStream) ([]byte, string, error)
	// Translators returns the ready subtitle translator plugins; nil
	// returns none.
	Translators func() []Translator
	// AI returns the AI gateway plugin's client, whose models translate
	// as "ai/<provider>/<model>"; nil returns none.
	AI func() (pluginv1connect.AiGatewayServiceClient, bool)
	// AdultModel returns the AI settings' AdultModel, the model first
	// translating the subtitles of adult items; nil or empty, they are
	// translated as others.
	AdultModel func() string
	// Transcribers returns the transcribers of the SPEECH_TO_TEXT plugins;
	// nil returns none.
	Transcribers func(ctx context.Context) []speech.Transcriber
	// WorkDir is the folder, an operating system path, transcriptions
	// asked for by hand keep their audio and transcription in until they
	// are saved, so that a retry resumes them; "" keeps nothing.
	WorkDir string
	// Activity records downloads; nil records none.
	Activity Activity
	Now      func() time.Time
	Logger   *slog.Logger

	// extract, when set, extracts audio in place of ffmpeg, as
	// extractSegment does.
	extract func(ctx context.Context, input string, start, seconds int, out string) error
	// speechOf, when set, tells the probabilities of speech of audio in
	// place of the VAD, as detectSpeech does.
	speechOf func(ctx context.Context, audio io.Reader) ([]float32, error)
	// retryDelay, when set, is the wait before an audio segment is read
	// or transcribed again in place of segmentRetryDelay and
	// transcribeRetryDelay.
	retryDelay time.Duration

	// running cancels the transcriptions this server runs, by job.
	runningMu sync.Mutex
	running   map[core.ID]context.CancelCauseFunc

	vadOnce  sync.Once
	vadModel *vad.Model
	vadErr   error

	// audioGrants are the videos audio URLs serve, by token, and
	// audioTokens the tokens by video path.
	audioMu     sync.Mutex
	audioGrants map[string]*audioGrant
	audioTokens map[string]string

	// detected are the languages transcribers detected, by transcriber and
	// audio URL.
	detectedMu sync.Mutex
	detected   map[string]string

	// autoCursor is where the translation automation's next run starts
	// among what is wanted.
	autoMu     sync.Mutex
	autoCursor int

	// zh are the Chinese converters translations use, by direction.
	zhMu sync.Mutex
	zh   map[zhconv.Direction]*zhconv.Converter
}

func (r *Runtime) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runtime) logger() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func (r *Runtime) settings() core.SubtitleSettings {
	if r.Settings == nil {
		return core.DefaultSubtitleSettings()
	}
	return r.Settings()
}

// providers returns the subtitle provider plugins, and the transcription
// source last when transcribers are wired.
func (r *Runtime) providers() []Provider {
	var out []Provider
	if r.Providers != nil {
		out = r.Providers()
	}
	if r.Transcribers != nil {
		out = append(out[:len(out):len(out)], Provider{ID: TranscriptionID, Client: &transcriber{r}})
	}
	return out
}

// Sources returns the subtitle provider plugins and the transcription
// source.
func (r *Runtime) Sources() []Provider { return r.providers() }

func (r *Runtime) publish(a core.Activity) {
	if r.Activity != nil {
		r.Activity.Publish(a)
	}
}

// vad returns the voice activity detector, loaded once.
func (r *Runtime) vad() (*vad.Model, error) {
	r.vadOnce.Do(func() { r.vadModel, r.vadErr = vad.NewModel() })
	return r.vadModel, r.vadErr
}

// FastHandlers returns the lightweight subtitle search, translation,
// proofreading and wanted-list handlers, isolated from heavy local transcription.
func (r *Runtime) FastHandlers() map[string]library.Handler {
	return map[string]library.Handler{
		JobSearch: func(ctx context.Context, job core.Job) ([]core.Job, error) {
			var p SearchPayload
			if err := json.Unmarshal(job.Payload, &p); err != nil {
				return nil, fmt.Errorf("subtitle search payload: %w", err)
			}
			_, err := r.SearchItem(ctx, p.ItemID)
			return nil, err
		},
		JobTranslate: func(ctx context.Context, job core.Job) ([]core.Job, error) {
			var p TranslatePayload
			if err := json.Unmarshal(job.Payload, &p); err != nil {
				return nil, fmt.Errorf("subtitle translation payload: %w", err)
			}
			_, err := r.Translate(ctx, p)
			return nil, err
		},
		JobSplitBilingual: func(ctx context.Context, _ core.Job) ([]core.Job, error) {
			n, err := r.SplitBilingual(ctx)
			if n > 0 {
				r.logger().InfoContext(ctx, "split bilingual translations", "files", n)
			}
			return nil, err
		},
		JobProofread: func(ctx context.Context, job core.Job) ([]core.Job, error) {
			var p ProofreadPayload
			if err := json.Unmarshal(job.Payload, &p); err != nil {
				return nil, fmt.Errorf("subtitle proofreading payload: %w", err)
			}
			_, err := r.Proofread(ctx, p)
			return nil, err
		},
		JobTranslateWanted: r.recurring(JobTranslateWanted, automationInterval, r.TranslateWanted),
		JobWantedMovies: r.recurring(JobWantedMovies, func(s core.SubtitleSettings) time.Duration { return s.WantedSearchIntervalMovie },
			func(ctx context.Context) error { return r.SearchWanted(ctx, core.KindMovie) }),
		JobWantedEpisodes: r.recurring(JobWantedEpisodes, func(s core.SubtitleSettings) time.Duration { return s.WantedSearchInterval },
			func(ctx context.Context) error { return r.SearchWanted(ctx, core.KindEpisode) }),
		JobWantedRefresh: r.recurring(JobWantedRefresh, func(core.SubtitleSettings) time.Duration { return 0 }, r.RefreshWanted),
		JobUpgrade: r.recurring(JobUpgrade, func(s core.SubtitleSettings) time.Duration {
			if !s.Upgrade {
				return 0
			}
			return s.UpgradeInterval
		}, r.Upgrade),
	}
}

// TranscribeHandlers returns the local audio-transcription handler so heavy
// ffmpeg/MDX-Net/Whisper work runs on its own single-slot worker.
func (r *Runtime) TranscribeHandlers() map[string]library.Handler {
	return map[string]library.Handler{
		JobTranscribe: func(ctx context.Context, job core.Job) ([]core.Job, error) {
			var p TranscribePayload
			if err := json.Unmarshal(job.Payload, &p); err != nil {
				return nil, fmt.Errorf("subtitle transcription payload: %w", err)
			}
			_, err := r.transcribe(ctx, job.ID, p)
			return nil, err
		},
	}
}

// Handlers returns all subtitle handlers for a single combined Worker.
func (r *Runtime) Handlers() map[string]library.Handler {
	all := r.FastHandlers()
	maps.Copy(all, r.TranscribeHandlers())
	return all
}

// recurring returns the handler of a recurring job, which runs run and
// schedules the next run after the interval the settings give; an
// interval of 0 schedules none. Even a panic reschedules the next run.
func (r *Runtime) recurring(kind string, interval func(core.SubtitleSettings) time.Duration, run func(context.Context) error) library.Handler {
	return library.Recurring(func(job core.Job) (core.Job, bool) {
		var p scheduledPayload
		if len(job.Payload) > 0 && json.Unmarshal(job.Payload, &p) != nil {
			return core.Job{}, false
		}
		if !p.Scheduled {
			return core.Job{}, false
		}
		d := interval(r.settings())
		if d <= 0 {
			return core.Job{}, false
		}
		return scheduledJob(kind, r.now().Add(d), true), true
	}, func(ctx context.Context, job core.Job) error {
		var p scheduledPayload
		if len(job.Payload) > 0 {
			if err := json.Unmarshal(job.Payload, &p); err != nil {
				return fmt.Errorf("%s payload: %w", kind, err)
			}
		}
		return run(ctx)
	})
}

// scheduledJob returns a recurring job at a time. Scheduled and
// requested runs have separate keys, so that asking for a run does not
// wait for the next scheduled one.
func scheduledJob(kind string, at time.Time, scheduled bool) core.Job {
	payload, _ := json.Marshal(scheduledPayload{Scheduled: scheduled})
	key := kind
	if scheduled {
		key += ":scheduled"
	}
	priority := core.JobPriorityNormal
	if kind == JobUpgrade {
		priority = core.JobPriorityLow
	}
	return core.Job{ID: core.NewID(), Kind: kind, Payload: payload, UniqueKey: key, Priority: priority, MaxAttempts: 1, RunAt: at}
}

// RunJob returns a job running a recurring job now, apart from its
// scheduled runs.
func RunJob(kind string, at time.Time) core.Job { return scheduledJob(kind, at, false) }

// SearchJob returns a job searching for an item's missing subtitles.
func SearchJob(itemID core.ID, at time.Time) core.Job {
	payload, _ := json.Marshal(SearchPayload{ItemID: itemID})
	return core.Job{ID: core.NewID(), Kind: JobSearch, Payload: payload, UniqueKey: JobSearch + ":" + itemID.String(), Priority: core.JobPriorityHigh, MaxAttempts: 1, RunAt: at}
}

// Schedule enqueues the recurring jobs s turns on that are not pending.
// It is called at startup and whenever the settings change, with the
// settings applied: settings appliers run under the settings lock, so it
// must not read the settings through Settings.
func (r *Runtime) Schedule(ctx context.Context, s core.SubtitleSettings) error {
	now := r.now()
	// What is wanted depends on the settings; it is found anew at
	// startup too, for what changed while the server was stopped.
	jobs := []core.Job{RunJob(JobWantedRefresh, now)}
	if s.WantedSearchIntervalMovie > 0 {
		jobs = append(jobs, scheduledJob(JobWantedMovies, now.Add(s.WantedSearchIntervalMovie), true))
	}
	if s.WantedSearchInterval > 0 {
		jobs = append(jobs, scheduledJob(JobWantedEpisodes, now.Add(s.WantedSearchInterval), true))
	}
	if s.Upgrade && s.UpgradeInterval > 0 {
		jobs = append(jobs, scheduledJob(JobUpgrade, now.Add(s.UpgradeInterval), true))
	}
	if d := automationInterval(s); d > 0 {
		jobs = append(jobs, scheduledJob(JobTranslateWanted, now.Add(d), true))
	}
	for i := range jobs {
		if _, err := r.Store.Jobs().Enqueue(ctx, &jobs[i]); err != nil {
			return fmt.Errorf("schedule %s: %w", jobs[i].Kind, err)
		}
	}
	return nil
}

// QueueSearch enqueues searches for the missing subtitles of items and
// reports how many were queued; an item whose search is pending counts
// as queued.
func (r *Runtime) QueueSearch(ctx context.Context, itemIDs []core.ID) (int, error) {
	now := r.now()
	for _, id := range itemIDs {
		job := SearchJob(id, now)
		if _, err := r.Store.Jobs().Enqueue(ctx, &job); err != nil {
			return 0, fmt.Errorf("queue subtitle search: %w", err)
		}
	}
	return len(itemIDs), nil
}

// Probed queues a search for the subtitles of a movie, JAV work or episode whose
// new or changed video files were probed, once its metadata is refreshed,
// as Bazarr searches for those of the files Radarr and Sonarr add.
func (r *Runtime) Probed(ctx context.Context, _ core.Library, it core.Item) {
	if !core.HasSubtitles(it.Kind) {
		return
	}
	if _, err := r.QueueSearch(ctx, []core.ID{it.ID}); err != nil {
		r.logger().WarnContext(ctx, "queue subtitle search", "item", it.ID, "err", err)
	}
}

// Queue enqueues a run of a recurring job.
func (r *Runtime) Queue(ctx context.Context, kind string) error {
	job := RunJob(kind, r.now())
	if _, err := r.Store.Jobs().Enqueue(ctx, &job); err != nil {
		return fmt.Errorf("queue %s: %w", kind, err)
	}
	return nil
}

// Task is a recurring subtitle job, as administrators see and run it
// among the server's tasks.
type Task struct {
	// Kind is the job kind it runs, which is also its task ID.
	Kind, Name, Description string
	// Interval is how often it runs; 0 when it runs on demand only.
	Interval time.Duration
}

// Tasks returns the recurring jobs with the intervals the settings give,
// as Bazarr's tasks.
func (r *Runtime) Tasks() []Task {
	s := r.settings()
	upgrade := s.UpgradeInterval
	if !s.Upgrade {
		upgrade = 0
	}
	return []Task{
		{
			Kind: JobWantedMovies, Name: "Search for missing movies subtitles", Interval: s.WantedSearchIntervalMovie,
			Description: "Searches the subtitle providers for the subtitles movies and JAV works are missing.",
		},
		{
			Kind: JobWantedEpisodes, Name: "Search for missing series subtitles", Interval: s.WantedSearchInterval,
			Description: "Searches the subtitle providers for the subtitles episodes are missing.",
		},
		{
			Kind: JobUpgrade, Name: "Upgrade previously downloaded subtitles", Interval: upgrade,
			Description: "Searches for better subtitles than those downloaded lately below the best score.",
		},
		{
			Kind: JobTranslateWanted, Name: "Translate missing subtitles", Interval: automationInterval(s),
			Description: "Translates the subtitles movies and episodes are missing from those they have in the source languages.",
		},
	}
}

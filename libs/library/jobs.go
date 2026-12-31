package library

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library/storage"
)

// Job kinds besides JobProbe.
const (
	// JobScan scans a library; the payload is a LibraryPayload.
	JobScan = "library.scan"
	// JobRefresh refreshes an item's metadata; the payload is an
	// ItemPayload.
	JobRefresh = "item.refresh"
)

// LibraryPayload is the payload of JobScan jobs.
type LibraryPayload struct {
	LibraryID core.ID `json:"library_id"`
	// Scheduled scans enqueue the next one after the library's scan
	// interval.
	Scheduled bool `json:"scheduled,omitempty"`
}

// ItemPayload is the payload of JobRefresh jobs.
type ItemPayload struct {
	ItemID core.ID `json:"item_id"`
	// LibraryID is the library whose scan queued the refresh, which follows
	// its progress; empty for other refreshes.
	LibraryID core.ID `json:"library_id,omitzero"`
	// Probed marks a refresh following a probe of new or changed media
	// files.
	Probed bool `json:"probed,omitempty"`
}

// ScanJob returns a job scanning lib at the given time. Scheduled and
// requested scans have separate keys, so that asking for a scan does not
// wait for the next scheduled one.
func ScanJob(lib core.Library, at time.Time, scheduled bool) core.Job {
	payload, _ := json.Marshal(LibraryPayload{LibraryID: lib.ID, Scheduled: scheduled})
	key := JobScan + ":" + lib.ID.String()
	if scheduled {
		key += ":scheduled"
	}
	return core.Job{ID: core.NewID(), Kind: JobScan, Payload: payload, UniqueKey: key, MaxAttempts: 3, RunAt: at, Priority: 10}
}

// RefreshJob returns a job refreshing an item's metadata.
func RefreshJob(itemID core.ID, at time.Time) core.Job {
	payload, _ := json.Marshal(ItemPayload{ItemID: itemID})
	return core.Job{ID: core.NewID(), Kind: JobRefresh, Payload: payload, UniqueKey: JobRefresh + ":" + itemID.String(), MaxAttempts: 3, RunAt: at}
}

// ScanRefreshJob returns a job refreshing an item's metadata that the scan
// of lib queued, which follows the scan's progress.
func ScanRefreshJob(itemID, lib core.ID, at time.Time) core.Job {
	job := RefreshJob(itemID, at)
	job.Payload, _ = json.Marshal(ItemPayload{ItemID: itemID, LibraryID: lib})
	return job
}

// ProbedRefreshJob returns a job refreshing an item's metadata after its
// new or changed media files were probed, which Jobs.Probed is told of;
// lib is the library whose scan queued the probe, if any.
func ProbedRefreshJob(itemID, lib core.ID, at time.Time) core.Job {
	payload, _ := json.Marshal(ItemPayload{ItemID: itemID, LibraryID: lib, Probed: true})
	return core.Job{ID: core.NewID(), Kind: JobRefresh, Payload: payload, UniqueKey: JobRefresh + ":probed:" + itemID.String(), MaxAttempts: 3, RunAt: at}
}

// ProbeResult is what probing a media file found.
type ProbeResult struct {
	// Source carries the container facts, streams and chapters.
	Source core.MediaSource
	// Tags are the metadata embedded in audio files, such as title,
	// artists and track number.
	Tags core.Item
	// ContainerTitle is the title tag of the container itself, which
	// often holds a video's release name and which Radarr's and Sonarr's
	// AugmentQualityFromMediaInfo read its source from; "" for none.
	ContainerTitle string
}

// Prober reads the facts of a media file, such as with ffprobe.
type Prober interface {
	Probe(ctx context.Context, f MediaFile, audio bool) (ProbeResult, error)
}

// Jobs runs the library's background jobs: scans, probes of new and changed
// media files, and metadata refreshes.
type Jobs struct {
	Store   core.Store
	Scanner *Scanner
	// Paused reports whether the scans of a library are paused, as those of
	// JAV libraries are while no plugin provides JAV metadata; its
	// scheduled scans still follow. Nil pauses none.
	Paused func(lib *core.Library) bool
	// Storages opens the storage of media files; nil opens local files
	// only.
	Storages *Storages
	Prober   Prober
	// Keyframes extracts the keyframes of probed video files; nil skips
	// them.
	Keyframes KeyframeExtractor
	// Borders finds the black borders of video files; nil leaves them
	// unknown.
	Borders   BorderDetector
	Refresher *Refresher
	// Images measures items' images and computes their placeholders after
	// each refresh; nil skips them.
	Images ImageAnalyzer
	// Thumbnails makes trickplay sheets and chapter images in MetadataDir
	// for libraries that ask for them; nil makes none.
	Thumbnails  Thumbnailer
	MetadataDir string
	// Loudness measures the loudness of tracks for libraries that ask for
	// it; nil measures none.
	Loudness LoudnessMeter
	// AudioAnalyzer runs full in-core DSP analysis (loudness, fade edges,
	// BPM, key, energy/mood descriptors, waveform peaks, fingerprint) on
	// tracks; when set, supersedes Loudness for tracks.
	AudioAnalyzer AudioAnalyzer
	// Probed is told of the items refreshed after their new or changed
	// media files were probed, with their metadata and streams; nil
	// ignores them.
	Probed func(ctx context.Context, lib core.Library, it core.Item)
	// OnScanned is called after Scanner.Scan succeeds for a library; nil
	// ignores it.
	OnScanned func(ctx context.Context, lib core.Library)
	// Segments returns the segment providers; nil asks none.
	Segments func() []SegmentProvider
	// Fails suppresses images of media that failed lately; nil retries.
	Fails  *FailNotes
	Now    func() time.Time
	Logger *slog.Logger

	mu      sync.Mutex
	coverMu sync.Mutex
	scans   map[core.ID]*sync.Mutex
}

func (j *Jobs) logger() *slog.Logger {
	if j.Logger != nil {
		return j.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func (j *Jobs) now() time.Time {
	if j.Now != nil {
		return j.Now()
	}
	return time.Now()
}

// IngestHandlers returns the fast ingest and metadata handlers: directory
// scans, probing, metadata refreshes and localization.
func (j *Jobs) IngestHandlers() map[string]Handler {
	return map[string]Handler{
		JobScan:       j.scan,
		JobScanFolder: j.scanFolder,
		JobProbe:      j.probe,
		JobRefresh:    j.refresh,
		JobLocalize:   j.localize,
	}
}

// MediaHandlers returns the heavier background media analysis and housekeeping
// handlers so they can run on a dedicated worker without blocking ingest.
func (j *Jobs) MediaHandlers() map[string]Handler {
	return map[string]Handler{
		JobKeyframes:     j.keyframes,
		JobBorders:       j.borders,
		JobPlaceholders:  j.placeholders,
		JobCleanup:       j.cleanup,
		JobTrickplay:     j.trickplay,
		JobChapterImages: j.chapterImages,
		JobLoudness:      j.loudness,
		JobSegments:      j.segments,
		JobExtras:        j.extras,
	}
}

// Handlers returns all handlers for a single combined Worker.
func (j *Jobs) Handlers() map[string]Handler {
	all := j.IngestHandlers()
	maps.Copy(all, j.MediaHandlers())
	return all
}

// Schedule enqueues a scan of every library with folders now, as on server
// startup, and for libraries with a scan interval the scheduled scan after
// it, unless one is pending; each scheduled scan enqueues the next. A
// library on cloud storage scanned within its scan interval is not scanned
// now, for listing cloud storage is slow and rate limited; its scheduled
// scan still follows.
func (j *Jobs) Schedule(ctx context.Context) error {
	libs, err := j.Store.Libraries().List(ctx)
	if err != nil {
		return err
	}
	now := j.now()
	recent, err := j.recentCloudScans(ctx, libs, now)
	if err != nil {
		return err
	}
	for _, lib := range libs {
		if lib.Kind.Curated() {
			continue
		}
		var jobs []core.Job
		if recent[lib.ID] {
			j.logger().InfoContext(ctx, "skipping the startup scan of a library on cloud storage scanned lately", "library", lib.Name)
		} else {
			jobs = append(jobs, ScanJob(lib, now, false))
		}
		if lib.ScanInterval > 0 {
			jobs = append(jobs, ScanJob(lib, now.Add(lib.ScanInterval), true))
		}
		for i := range jobs {
			if _, err := j.Store.Jobs().Enqueue(ctx, &jobs[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// recentCloudScans returns which libraries among libs, with a scan interval
// and all their folders on cloud storage, a scan finished within their scan
// interval before now.
func (j *Jobs) recentCloudScans(ctx context.Context, libs []core.Library, now time.Time) (map[core.ID]bool, error) {
	intervals := map[core.ID]time.Duration{}
	for i := range libs {
		lib := &libs[i]
		if !lib.Kind.Curated() && lib.ScanInterval > 0 && len(lib.Paths) > 0 && j.onCloud(lib) {
			intervals[lib.ID] = lib.ScanInterval
		}
	}
	recent := map[core.ID]bool{}
	if len(intervals) == 0 {
		return recent, nil
	}
	q := core.JobQuery{Kinds: []string{JobScan}, States: []core.JobState{core.JobSucceeded}}
	for {
		page, err := j.Store.Jobs().List(ctx, q)
		if err != nil {
			return nil, fmt.Errorf("list scans: %w", err)
		}
		for _, job := range page.Items {
			var p LibraryPayload
			if job.FinishedAt == nil || json.Unmarshal(job.Payload, &p) != nil {
				continue
			}
			if interval, ok := intervals[p.LibraryID]; ok && now.Sub(*job.FinishedAt) < interval {
				recent[p.LibraryID] = true
			}
		}
		q.Offset += len(page.Items)
		if len(page.Items) == 0 || q.Offset >= page.Total {
			return recent, nil
		}
	}
}

// onCloud reports whether all the folders of lib are on cloud storage.
func (j *Jobs) onCloud(lib *core.Library) bool {
	classify := storage.NewClassifier(nil).Classify
	if j.Scanner != nil {
		classify = func(lib *core.Library, path string) core.StorageClass { return j.Scanner.classify(lib, path) }
	}
	return !slices.ContainsFunc(lib.Paths, func(p string) bool { return classify(lib, p) != core.StorageCloud })
}

// libraryLock serializes the scans of one library, which a scheduled and a
// requested scan could otherwise run at once.
func (j *Jobs) libraryLock(id core.ID) *sync.Mutex {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.scans == nil {
		j.scans = map[core.ID]*sync.Mutex{}
	}
	if j.scans[id] == nil {
		j.scans[id] = &sync.Mutex{}
	}
	return j.scans[id]
}

func (j *Jobs) scan(ctx context.Context, job core.Job) ([]core.Job, error) {
	var p LibraryPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return nil, fmt.Errorf("scan payload: %w", err)
	}
	lib, err := j.Store.Libraries().Get(ctx, p.LibraryID)
	if err != nil || lib.Kind.Curated() {
		return nil, err
	}
	if j.Paused != nil && j.Paused(&lib) {
		j.logger().InfoContext(ctx, "skipping the scan of a paused library", "library", lib.Name)
	} else {
		lock := j.libraryLock(lib.ID)
		lock.Lock()
		defer lock.Unlock()
		if _, err := j.Scanner.Scan(ctx, lib); err != nil {
			return nil, err
		}
		if j.OnScanned != nil {
			j.OnScanned(ctx, lib)
		}
	}
	if p.Scheduled && lib.ScanInterval > 0 {
		return []core.Job{ScanJob(lib, j.now().Add(lib.ScanInterval), true)}, nil
	}
	return nil, nil
}

// probeFile probes one file: on a serialized device while holding the
// device, with its head and tail read ahead where the storage policy
// allows speculative reads.
func (j *Jobs) probeFile(ctx context.Context, f MediaFile, audio bool, policy StoragePolicy) (ProbeResult, error) {
	path := f.Path
	if sc := j.Scanner; sc != nil && sc.VolumeLedger != nil {
		devices := sc.Devices
		if devices == nil {
			devices = &storage.Detector{}
		}
		if dev := devices.Device(path); dev.Serialized() && dev.ID != "" {
			release, err := sc.VolumeLedger.Acquire(ctx, dev.ID)
			if err != nil {
				return ProbeResult{}, err
			}
			defer release()
		}
	}
	if policy.Speculative && f.Local != "" {
		_ = storage.PrefetchHeadTail(f.Local, 1024*1024, 256*1024)
	}
	return j.Prober.Probe(ctx, f, audio)
}

// probe probes an item's media sources that have not been probed since
// their file changed, and queues a metadata refresh.
func (j *Jobs) probe(ctx context.Context, job core.Job) ([]core.Job, error) {
	var p ProbePayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return nil, fmt.Errorf("probe payload: %w", err)
	}
	it, err := j.Store.Items().Get(ctx, p.ItemID)
	if err != nil {
		return nil, ignoreGone(err)
	}
	sources, err := j.Store.MediaSources().ListForItem(ctx, it.ID)
	if err != nil {
		return nil, err
	}
	lib, err := j.Store.Libraries().Get(ctx, it.LibraryID)
	if err != nil {
		return nil, ignoreGone(err)
	}
	audio := it.Kind == core.KindTrack || it.Kind == core.KindAudioBook
	probed := map[string]ProbeResult{}
	// keyframes is set when a probed video file has no index of them.
	keyframes := false
	for _, src := range sources {
		if !src.ProbedAt.IsZero() || src.Disc != "" {
			continue
		}
		if j.Scanner != nil && j.Scanner.QuietGate != nil {
			if err := j.Scanner.QuietGate.PauseOrCancel(ctx); err != nil {
				return nil, err
			}
		}
		f, err := j.Storages.Media(core.WithReadIntent(ctx, core.ReadIntent{Kind: core.ReadProbe}), src.Path)
		if err != nil {
			return nil, fmt.Errorf("probe %s: %w", src.Path, err)
		}
		res, err := j.probeFile(ctx, f, audio, j.policy(&lib, src.Path))
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("probe %s: %w", src.Path, err)
		}
		if j.Keyframes != nil && !audio && hasVideo(res.Source.Streams) {
			// A container index gives the keyframes in a few reads of the
			// file just probed; files without one wait for the keyframe job.
			kf, read, err := j.Keyframes.Keyframes(ctx, f, false)
			switch {
			case err != nil:
				j.logger().WarnContext(ctx, "keyframe index", "path", src.Path, "err", err)
			case read:
				if kf == nil {
					kf = []time.Duration{}
				}
				res.Source.Keyframes = kf
			}
		}
		_ = f.Close()
		probed[src.Path] = res
	}
	if len(probed) > 0 {
		err = j.Store.InTx(ctx, func(tx core.Store) error {
			// A scan may have replaced the sources meanwhile; only results
			// for files still known as they were probed are kept.
			current, err := tx.MediaSources().ListForItem(ctx, it.ID)
			if err != nil {
				return err
			}
			for i, src := range current {
				res, ok := probed[src.Path]
				if !ok || !slices.ContainsFunc(sources, func(s core.MediaSource) bool {
					return s.Path == src.Path && s.Size == src.Size && s.Modified.Equal(src.Modified)
				}) {
					continue
				}
				r := res.Source
				src.Container, src.Bitrate = r.Container, r.Bitrate
				// Preserve CUE time-sliced track durations and backfill the final
				// CUE track's CueEnd/Duration from the underlying file's total duration.
				if src.CueStart > 0 || src.CueEnd > 0 || strings.Contains(it.Path, "#track=") {
					if src.CueEnd > src.CueStart {
						src.Duration = src.CueEnd - src.CueStart
					} else if r.Duration > src.CueStart {
						src.CueEnd = r.Duration
						src.Duration = r.Duration - src.CueStart
					}
				} else {
					src.Duration = r.Duration
				}
				// Probing finds the embedded streams; the sidecar files the
				// scan found stay after them.
				src.Streams, src.Chapters = withSidecars(r.Streams, sidecarsOf(src.Streams)), r.Chapters
				src.Keyframes = r.Keyframes
				src.ProbedAt = j.now()
				current[i] = src
				if NeedsKeyframes(&src) {
					keyframes = true
				}
				// Register alternate editions and bonus extras from a newly probed .iso.
				if isISOPath(src.Path) && !strings.Contains(src.Path, "#title=") && j.Storages != nil && j.Storages.DiscTitles != nil {
					editions, extras := j.Storages.DiscTitles(src.Path)
					for _, ed := range editions {
						edPath := src.Path + "#title=" + ed.ID
						if !slices.ContainsFunc(current, func(s core.MediaSource) bool { return s.Path == edPath }) {
							current = append(current, core.MediaSource{
								ID: core.NewID(), ItemID: it.ID, Path: edPath, Name: ed.Name,
								Container: ed.Container, Size: ed.Size, Duration: ed.Duration, Modified: src.Modified,
							})
						}
					}
					if len(extras) > 0 && it.Kind == core.KindMovie {
						j.registerDiscExtras(ctx, tx, it, src, extras)
					}
				}
			}
			if err := tx.MediaSources().Replace(ctx, it.ID, current); err != nil {
				return err
			}
			it, err := tx.Items().Get(ctx, it.ID)
			if err != nil {
				return err
			}
			// The file gives its runtime to an item without one. A runtime
			// the metadata gave stays, rather than being the file's until the
			// refresh queued below gives it back, as acquisition decisions
			// read it meanwhile; that refresh takes the file's when the
			// metadata gives none.
			if it.Runtime == 0 && len(current) > 0 && current[0].Duration > 0 && !slices.Contains(it.LockedFields, core.FieldRuntime) {
				it.Runtime = current[0].Duration
			}
			if audio {
				if !strings.Contains(it.Path, "#track=") {
					if res, ok := probed[it.Path]; ok {
						applyMetadata(&it, res.Tags, false)
					}
				}
				if it.Kind == core.KindTrack && j.Storages != nil {
					j.enrichProbedTrack(ctx, tx, lib, &it)
				}
			}
			return tx.Items().Upsert(ctx, it)
		})
		if err != nil {
			return nil, ignoreGone(err)
		}
	}
	next := []core.Job{ScanRefreshJob(it.ID, p.LibraryID, j.now())}
	if len(probed) > 0 {
		next[0] = ProbedRefreshJob(it.ID, p.LibraryID, j.now())
	}
	if j.Keyframes != nil && !audio && keyframes {
		next = append(next, KeyframesJob(it.ID, j.now(), KeyframesBackground))
	}
	if j.Borders != nil && !audio && len(probed) > 0 {
		next = append(next, BordersJob(it.ID, j.now()))
	}
	if len(probed) > 0 {
		current, err := j.Store.MediaSources().ListForItem(ctx, it.ID)
		if err != nil {
			return nil, ignoreGone(err)
		}
		src, _ := videoSource(current)
		next = append(next, j.extrasJobs(lib, it, src)...)
	}
	return next, nil
}

func (j *Jobs) refresh(ctx context.Context, job core.Job) ([]core.Job, error) {
	var p ItemPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return nil, fmt.Errorf("refresh payload: %w", err)
	}
	it, err := j.Store.Items().Get(ctx, p.ItemID)
	if err != nil {
		return nil, ignoreGone(err)
	}
	lib, err := j.Store.Libraries().Get(ctx, it.LibraryID)
	if err != nil {
		return nil, ignoreGone(err)
	}
	if err := j.Refresher.Refresh(ctx, lib, it.ID); err != nil {
		return nil, ignoreGone(err)
	}
	if p.Probed && j.Probed != nil {
		if it, err = j.Store.Items().Get(ctx, it.ID); err != nil {
			return nil, ignoreGone(err)
		}
		j.Probed(ctx, lib, it)
	}
	if j.Images == nil {
		return nil, nil
	}
	return []core.Job{PlaceholdersJob(it.ID, j.now())}, nil
}

// registerDiscExtras creates Extra child items for bonus titles inside a disc
// image (.iso) that are not yet present under parent.
func (j *Jobs) registerDiscExtras(ctx context.Context, tx core.Store, parent core.Item, src core.MediaSource, extras []DiscTitle) {
	page, err := tx.Items().Query(ctx, core.ItemQuery{ParentID: parent.ID, Kinds: []core.ItemKind{core.KindVideo}, Limit: core.MaxPageSize})
	if err != nil {
		return
	}
	existing := map[string]bool{}
	for _, it := range page.Items {
		existing[it.Path] = true
	}
	now := j.now()
	for _, ex := range extras {
		exPath := src.Path + "#title=" + ex.ID
		if existing[exPath] {
			continue
		}
		id := core.NewID()
		item := core.Item{
			ID: id, LibraryID: parent.LibraryID, ParentID: parent.ID,
			Kind: core.KindVideo, Extra: core.ExtraFeaturette,
			Name: ex.Name, SortName: ex.Name, Path: exPath,
			DateAdded: now,
		}
		if err := tx.Items().Upsert(ctx, item); err != nil {
			j.logger().WarnContext(ctx, "register disc extra", "item", parent.ID, "extra", ex.ID, "err", err)
			continue
		}
		ms := core.MediaSource{
			ID: core.NewID(), ItemID: id, Path: exPath, Name: ex.Name,
			Container: ex.Container, Size: ex.Size, Duration: ex.Duration, Modified: src.Modified,
		}
		if err := tx.MediaSources().Replace(ctx, id, []core.MediaSource{ms}); err != nil {
			j.logger().WarnContext(ctx, "register disc extra source", "item", id, "err", err)
		}
	}
}

// ignoreGone treats items deleted since the job was queued as done.
func ignoreGone(err error) error {
	if err != nil && isNotFound(err) {
		return nil
	}
	return err
}

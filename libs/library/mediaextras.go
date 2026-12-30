package library

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// Jobs making what media has beyond its streams.
const (
	// JobTrickplay makes a video's trickplay sheets.
	JobTrickplay = "media.trickplay"
	// JobChapterImages takes an image of each chapter of a video.
	JobChapterImages = "media.chapters"
	// JobLoudness measures the loudness of a track.
	JobLoudness = "media.loudness"
	// JobSegments asks the segment providers for a video's segments.
	JobSegments = "media.segments"
	// JobExtras queues the extras jobs of every item of a library.
	JobExtras = "library.extras"
)

// ExtrasPriority runs extras after everything else but border detection,
// whose crop trickplay and chapter images use.
const ExtrasPriority = BordersPriority - 10

// Thumbnailer takes images of videos, such as with ffmpeg.
type Thumbnailer interface {
	// Trickplay writes the sheets of a video into dir as 0.jpg, 1.jpg, …
	// and describes them: from a keyframe a thumbnail read through the
	// container's index, and for a file without one when whole is set, by
	// decoding the whole file. made is false when the sheets are not made:
	// the file has no index and whole is unset.
	Trickplay(ctx context.Context, f MediaFile, v VideoFrame, dir string, whole bool) (t core.Trickplay, made bool, err error)
	// ChapterImages writes the picture at each time, which must increase,
	// into the file of files at the same index: from its keyframe read
	// through the container's index, and for a file without one when seek
	// is set, by seeking to the time. made is false when the images are not
	// made: the file has no index and seek is unset.
	ChapterImages(ctx context.Context, f MediaFile, at []time.Duration, v VideoFrame, files []string, seek bool) (made bool, err error)
}

// VideoFrame describes the picture of a video.
type VideoFrame struct {
	Duration      time.Duration
	Width, Height int
	Crop          core.Crop
}

// LoudnessMeter measures the integrated loudness of audio, in LUFS.
type LoudnessMeter interface {
	Loudness(ctx context.Context, f MediaFile) (float64, error)
}

// AudioAnalyzer runs full acoustic DSP analysis (EBU R128 loudness, fade
// edges, BPM, musical key, energy/mood descriptors, waveform peaks and chroma
// fingerprint) on a track, supporting optional CUE time-slicing.
type AudioAnalyzer interface {
	AnalyzeAudio(ctx context.Context, f MediaFile, start, end time.Duration) (core.AudioAnalysis, error)
}

// SegmentProvider finds the segments of videos, such as a segment plugin.
type SegmentProvider interface {
	Name() string
	Segments(ctx context.Context, q SegmentQuery) ([]core.MediaSegment, error)
}

// SegmentQuery describes the video segments are looked for in.
type SegmentQuery struct {
	Kind              core.ItemKind
	Name              string
	ExternalIDs       map[core.Provider]string
	SeriesExternalIDs map[core.Provider]string
	// SeasonNumber and EpisodeNumber place episodes.
	SeasonNumber, EpisodeNumber *int
	Path                        string
	Duration                    time.Duration
	Chapters                    []core.Chapter
}

// FailNotes remember the files whose images failed, so that broken media
// is not read again and again while a note lasts.
type FailNotes struct {
	// TTL is how long a note lasts; Capacity how many are kept, the
	// oldest forgotten first.
	TTL      time.Duration
	Capacity int
	Now      func() time.Time

	mu    sync.Mutex
	notes map[string]time.Time
}

// NewFailNotes keeps up to capacity notes for ttl.
func NewFailNotes(ttl time.Duration, capacity int) *FailNotes {
	return &FailNotes{TTL: ttl, Capacity: capacity}
}

func (f *FailNotes) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// failKey names a file as it is now.
func failKey(kind string, src *core.MediaSource) string {
	return kind + "\x00" + src.Path + "\x00" + strconv.FormatInt(src.Size, 10) + "\x00" + src.Modified.UTC().Format(time.RFC3339Nano)
}

// Failed reports whether a note for key lasts.
func (f *FailNotes) Failed(key string) bool {
	if f == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := f.notes[key]
	if ok && f.now().Sub(at) >= f.TTL {
		delete(f.notes, key)
		return false
	}
	return ok
}

// Note records a failure.
func (f *FailNotes) Note(key string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.notes == nil {
		f.notes = map[string]time.Time{}
	}
	if len(f.notes) >= f.Capacity {
		oldest, oldestAt := "", time.Time{}
		for k, at := range f.notes {
			if oldest == "" || at.Before(oldestAt) {
				oldest, oldestAt = k, at
			}
		}
		delete(f.notes, oldest)
	}
	f.notes[key] = f.now()
}

// ItemJob returns a job of kind about an item, once per item while queued.
func ItemJob(kind string, itemID core.ID, at time.Time) core.Job {
	payload, _ := json.Marshal(ItemPayload{ItemID: itemID})
	return core.Job{
		ID: core.NewID(), Kind: kind, Payload: payload, UniqueKey: kind + ":" + itemID.String(),
		MaxAttempts: 2, RunAt: at, Priority: ExtrasPriority,
	}
}

// ExtrasJob returns the job queueing the extras of every item of a
// library.
func ExtrasJob(lib core.Library, at time.Time) core.Job {
	payload, _ := json.Marshal(LibraryPayload{LibraryID: lib.ID})
	return core.Job{
		ID: core.NewID(), Kind: JobExtras, Payload: payload, UniqueKey: JobExtras + ":" + lib.ID.String(),
		MaxAttempts: 3, RunAt: at, Priority: ExtrasPriority,
	}
}

// extrasJobs returns the extras jobs of a probed item, given its video
// source if it has one: those its library asks for, the storage policy of
// its file allows and the server can do.
func (j *Jobs) extrasJobs(lib core.Library, it core.Item, video *core.MediaSource) []core.Job {
	now := j.now()
	var out []core.Job
	switch {
	case video != nil:
		// On network/cloud storage, skip background Trickplay sheets and
		// chapter frame extraction for Music Videos to avoid multi-GB
		// bandwidth storms on 4K MVs and full concert discs.
		isRemoteMV := it.Kind == core.KindMusicVideo && j.isRemoteStorage(&lib, it.Path)
		// Trickplay of a file without an index reads it whole where the
		// storage policy allows.
		if j.Thumbnails != nil && lib.ExtractTrickplay && !isRemoteMV {
			out = append(out, ItemJob(JobTrickplay, it.ID, now))
		}
		// Chapter images of one seek to each chapter where it allows
		// samples.
		if j.Thumbnails != nil && lib.ExtractChapterImages && len(video.Chapters) > 0 && !isRemoteMV {
			out = append(out, ItemJob(JobChapterImages, it.ID, now))
		}
		if j.Segments != nil && it.Extra == "" && (it.Kind == core.KindMovie || it.Kind == core.KindEpisode) {
			out = append(out, ItemJob(JobSegments, it.ID, now))
		}
	case it.Kind == core.KindTrack:
		if (j.AudioAnalyzer != nil || j.Loudness != nil) && lib.AnalyzeLoudness && j.policy(&lib, it.Path).WholeFiles {
			out = append(out, ItemJob(JobLoudness, it.ID, now))
		}
	}
	return out
}

// extrasFolder is an item's folder within the metadata folder.
func extrasFolder(metadataDir string, id core.ID, parts ...string) string {
	return filepath.Join(append([]string{metadataDir, id.String()[:2], id.String()}, parts...)...)
}

// TrickplayDir returns the folder of an item's trickplay sheets at a
// width within the metadata folder.
func TrickplayDir(metadataDir string, itemID core.ID, width int) string {
	return extrasFolder(metadataDir, itemID, "trickplay", strconv.Itoa(width))
}

// ExtractedSubtitlesDir returns the folder of the embedded text subtitles
// extracted from a media source of an item within the metadata folder.
func ExtractedSubtitlesDir(metadataDir string, itemID, sourceID core.ID) string {
	return extrasFolder(metadataDir, itemID, "extracted", sourceID.String())
}

// ChapterImagePath returns the file of a chapter's image of a media
// source of an item within the metadata folder.
func ChapterImagePath(metadataDir string, itemID, sourceID core.ID, index int) string {
	return filepath.Join(extrasFolder(metadataDir, itemID, "chapters", sourceID.String()), strconv.Itoa(index)+".jpg")
}

// videoSource returns an item's first probed video file and its video
// stream, nil when it has none.
func videoSource(sources []core.MediaSource) (*core.MediaSource, *core.MediaStream) {
	for i := range sources {
		src := &sources[i]
		if src.ProbedAt.IsZero() || src.Disc != "" || src.Duration <= 0 {
			continue
		}
		for k := range src.Streams {
			st := &src.Streams[k]
			if st.Kind == core.StreamVideo && st.ExternalPath == "" && st.Width > 0 && st.Height > 0 && !st.IsDolbyVisionEnhancement() {
				return src, st
			}
		}
	}
	return nil, nil
}

func frameOf(src *core.MediaSource, st *core.MediaStream) VideoFrame {
	v := VideoFrame{Duration: src.Duration, Width: st.Width, Height: st.Height}
	if st.Crop != nil {
		v.Crop = *st.Crop
	}
	return v
}

// itemAndLibrary loads a job's item and its library.
func (j *Jobs) itemAndLibrary(ctx context.Context, job core.Job) (core.Item, core.Library, error) {
	var p ItemPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return core.Item{}, core.Library{}, fmt.Errorf("%s payload: %w", job.Kind, err)
	}
	it, err := j.Store.Items().Get(ctx, p.ItemID)
	if err != nil {
		return it, core.Library{}, err
	}
	lib, err := j.Store.Libraries().Get(ctx, it.LibraryID)
	return it, lib, err
}

// quiet waits for foreground I/O to pause.
func (j *Jobs) quiet(ctx context.Context) error {
	if j.Scanner != nil && j.Scanner.QuietGate != nil {
		return j.Scanner.QuietGate.PauseOrCancel(ctx)
	}
	return nil
}

func (j *Jobs) trickplay(ctx context.Context, job core.Job) ([]core.Job, error) {
	if j.Thumbnails == nil || j.MetadataDir == "" {
		return nil, nil
	}
	it, lib, err := j.itemAndLibrary(ctx, job)
	if err != nil || !lib.ExtractTrickplay {
		return nil, ignoreGone(err)
	}
	sources, err := j.Store.MediaSources().ListForItem(ctx, it.ID)
	if err != nil {
		return nil, ignoreGone(err)
	}
	src, st := videoSource(sources)
	if src == nil {
		return nil, nil
	}
	key := failKey(JobTrickplay, src)
	if j.Fails.Failed(key) {
		return nil, nil
	}
	if err := j.quiet(ctx); err != nil {
		return nil, err
	}
	// The sheets are written aside and replace the old ones at once.
	parent := extrasFolder(j.MetadataDir, it.ID, "trickplay")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(parent, ".new-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	f, err := j.Storages.Media(core.WithReadIntent(ctx, core.ReadIntent{Kind: core.ReadBackground}), src.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	t, made, err := j.Thumbnails.Trickplay(ctx, f, frameOf(src, st), tmp, j.policy(&lib, src.Path).WholeFiles)
	if err != nil {
		if ctx.Err() == nil {
			j.Fails.Note(key)
		}
		return nil, err
	}
	if !made {
		return nil, nil
	}
	t.ItemID = it.ID
	dir := TrickplayDir(j.MetadataDir, it.ID, t.Width)
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}
	return nil, ignoreGone(j.Store.Trickplay().Put(ctx, &t))
}

// chapterTime is where a chapter's image is taken: its start, or a little
// after the start of a video, which is often black.
func chapterTime(chapters []core.Chapter, i int, duration time.Duration) time.Duration {
	at := chapters[i].Start
	if at == 0 {
		end := duration
		if i+1 < len(chapters) {
			end = chapters[i+1].Start
		}
		at = min(10*time.Second, end/10)
	}
	return at
}

func (j *Jobs) chapterImages(ctx context.Context, job core.Job) ([]core.Job, error) {
	if j.Thumbnails == nil || j.MetadataDir == "" {
		return nil, nil
	}
	it, lib, err := j.itemAndLibrary(ctx, job)
	if err != nil || !lib.ExtractChapterImages {
		return nil, ignoreGone(err)
	}
	sources, err := j.Store.MediaSources().ListForItem(ctx, it.ID)
	if err != nil {
		return nil, ignoreGone(err)
	}
	src, st := videoSource(sources)
	if src == nil || len(src.Chapters) == 0 {
		return nil, nil
	}
	key := failKey(JobChapterImages, src)
	if j.Fails.Failed(key) {
		return nil, nil
	}
	dir := extrasFolder(j.MetadataDir, it.ID, "chapters", src.ID.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var (
		chapters []int
		at       []time.Duration
		files    []string
	)
	for i := range src.Chapters {
		if src.Chapters[i].ImagePath == "" {
			chapters = append(chapters, i)
			at = append(at, chapterTime(src.Chapters, i, src.Duration))
			files = append(files, ChapterImagePath(j.MetadataDir, it.ID, src.ID, i))
		}
	}
	if len(chapters) == 0 {
		return nil, nil
	}
	if err := j.quiet(ctx); err != nil {
		return nil, err
	}
	f, err := j.Storages.Media(core.WithReadIntent(ctx, core.ReadIntent{Kind: core.ReadBackground}), src.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	made, err := j.Thumbnails.ChapterImages(ctx, f, at, frameOf(src, st), files, j.policy(&lib, src.Path).Samples)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		j.Fails.Note(key)
		j.logger().WarnContext(ctx, "chapter images failed", "item", it.ID, "err", err)
		return nil, nil
	}
	if !made {
		return nil, nil
	}
	images := map[int]string{}
	for k, i := range chapters {
		images[i] = files[k]
	}
	if len(images) == 0 {
		return nil, nil
	}
	err = j.Store.InTx(ctx, func(tx core.Store) error {
		current, err := tx.MediaSources().ListForItem(ctx, it.ID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(current, func(s core.MediaSource) bool { return s.ID == src.ID })
		if i < 0 || len(current[i].Chapters) != len(src.Chapters) {
			return nil
		}
		for n, file := range images {
			current[i].Chapters[n].ImagePath = filepath.ToSlash(file)
		}
		return tx.MediaSources().Replace(ctx, it.ID, current)
	})
	return nil, ignoreGone(err)
}

func (j *Jobs) loudness(ctx context.Context, job core.Job) ([]core.Job, error) {
	if j.AudioAnalyzer == nil && j.Loudness == nil {
		return nil, nil
	}
	it, lib, err := j.itemAndLibrary(ctx, job)
	if err != nil || !lib.AnalyzeLoudness || it.Kind != core.KindTrack {
		return nil, ignoreGone(err)
	}
	sources, err := j.Store.MediaSources().ListForItem(ctx, it.ID)
	if err != nil || len(sources) == 0 || !j.policy(&lib, sources[0].Path).WholeFiles {
		return nil, ignoreGone(err)
	}
	key := failKey(JobLoudness, &sources[0])
	if j.Fails.Failed(key) {
		return nil, nil
	}
	if err := j.quiet(ctx); err != nil {
		return nil, err
	}
	f, err := j.Storages.Media(core.WithReadIntent(ctx, core.ReadIntent{Kind: core.ReadBackground}), sources[0].Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lufs float64
	var fullAnalysis *core.AudioAnalysis
	if j.AudioAnalyzer != nil {
		a, aerr := j.AudioAnalyzer.AnalyzeAudio(ctx, f, sources[0].CueStart, sources[0].CueEnd)
		if aerr != nil {
			if ctx.Err() == nil {
				j.Fails.Note(key)
			}
			return nil, aerr
		}
		a.ItemID = it.ID
		a.AnalyzedAt = j.now()
		lufs = a.LoudnessLUFS
		fullAnalysis = &a
	} else {
		lufs, err = j.Loudness.Loudness(ctx, f)
		if err != nil {
			if ctx.Err() == nil {
				j.Fails.Note(key)
			}
			return nil, err
		}
	}
	err = j.Store.InTx(ctx, func(tx core.Store) error {
		it, err := tx.Items().Get(ctx, it.ID)
		if err != nil {
			return err
		}
		it.Loudness = &lufs
		if fullAnalysis != nil {
			// Never overwrite an existing AcoustID/Chromaprint fingerprint from
			// embedded audio tags with the internal chroma similarity hash;
			// the chroma hash stays stored on AudioAnalysis.Fingerprint.
			if fullAnalysis.Fingerprint != "" && it.AudioFingerprint == "" {
				it.AudioFingerprint = fullAnalysis.Fingerprint
			}
			if err := tx.AudioAnalyses().Put(ctx, fullAnalysis); err != nil {
				return err
			}
		}
		if err := tx.Items().Upsert(ctx, it); err != nil {
			return err
		}
		return albumLoudness(ctx, tx, it.ParentID)
	})
	return nil, ignoreGone(err)
}

// albumLoudness sets an album's loudness once all its tracks have theirs:
// the mean of their energies, weighted by duration.
func albumLoudness(ctx context.Context, tx core.Store, albumID core.ID) error {
	if albumID.IsZero() {
		return nil
	}
	album, err := tx.Items().Get(ctx, albumID)
	if err != nil || album.Kind != core.KindMusicAlbum {
		return err
	}
	var energy, total float64
	for tr, err := range tx.Items().Walk(ctx, core.ItemQuery{ParentID: albumID, Kinds: []core.ItemKind{core.KindTrack}}) {
		if err != nil {
			return err
		}
		if tr.Loudness == nil {
			return nil
		}
		w := max(tr.Runtime.Seconds(), 1)
		energy += w * math.Pow(10, *tr.Loudness/10)
		total += w
	}
	if total == 0 {
		return nil
	}
	l := 10 * math.Log10(energy/total)
	album.Loudness = &l
	return tx.Items().Upsert(ctx, album)
}

func (j *Jobs) segments(ctx context.Context, job core.Job) ([]core.Job, error) {
	if j.Segments == nil {
		return nil, nil
	}
	it, lib, err := j.itemAndLibrary(ctx, job)
	if err != nil {
		return nil, ignoreGone(err)
	}
	providers := ordered(j.Segments(), lib.Providers.Segments)
	sources, err := j.Store.MediaSources().ListForItem(ctx, it.ID)
	if err != nil || len(sources) == 0 {
		return nil, ignoreGone(err)
	}
	q := SegmentQuery{
		Kind: it.Kind, Name: it.Name, ExternalIDs: it.ExternalIDs, Path: sources[0].Path,
		Duration: sources[0].Duration, Chapters: sources[0].Chapters,
	}
	if it.Kind == core.KindEpisode {
		q.SeasonNumber, q.EpisodeNumber = it.ParentIndexNumber, it.IndexNumber
		for id := it.ParentID; !id.IsZero(); {
			p, err := j.Store.Items().Get(ctx, id)
			if err != nil {
				break
			}
			if p.Kind == core.KindSeries {
				q.SeriesExternalIDs = p.ExternalIDs
				break
			}
			id = p.ParentID
		}
	}
	var all []core.MediaSegment
	for _, p := range providers {
		found, err := p.Segments(ctx, q)
		if err != nil {
			j.logger().WarnContext(ctx, "segment provider failed", "provider", p.Name(), "item", it.ID, "err", err)
			continue
		}
		for _, s := range found {
			s.ID, s.ItemID, s.Provider = core.NewID(), it.ID, p.Name()
			if s.Validate() == nil && !slices.ContainsFunc(all, func(o core.MediaSegment) bool { return o.Kind == s.Kind && overlap(o, s) }) {
				all = append(all, s)
			}
		}
	}
	return nil, ignoreGone(j.Store.MediaSegments().Replace(ctx, it.ID, all))
}

// overlap reports whether two segments overlap; the first provider's
// segment of a kind wins.
func overlap(a, b core.MediaSegment) bool { return a.Start < b.End && b.Start < a.End }

// extras queues the extras jobs of every probed item of a library.
func (j *Jobs) extras(ctx context.Context, job core.Job) ([]core.Job, error) {
	var p LibraryPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return nil, fmt.Errorf("extras payload: %w", err)
	}
	lib, err := j.Store.Libraries().Get(ctx, p.LibraryID)
	if err != nil {
		return nil, ignoreGone(err)
	}
	var next []core.Job
	kinds := []core.ItemKind{core.KindMovie, core.KindEpisode, core.KindVideo, core.KindMusicVideo, core.KindJAV, core.KindTrack}
	for it, err := range j.Store.Items().Walk(ctx, core.ItemQuery{LibraryIDs: []core.ID{lib.ID}, Kinds: kinds, IncludeExtras: true}) {
		if err != nil {
			return nil, err
		}
		sources, err := j.Store.MediaSources().ListForItem(ctx, it.ID)
		if err != nil {
			return nil, err
		}
		src, _ := videoSource(sources)
		next = append(next, j.extrasJobs(lib, it, src)...)
	}
	return next, nil
}

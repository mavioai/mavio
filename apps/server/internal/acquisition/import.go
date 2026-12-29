package acquisition

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/acquire/organize"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/naming"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/release"
)

// warning is a warning of imports: the string "rejection.import."+key of
// libs/design, english being its English with {name} for each argument.
type warning struct{ key, english string }

// err returns the warning with args, pairs of an argument's name and its
// value, as an error people read (core.TextError).
func (w warning) err(args ...string) error {
	return core.TextError("rejection.import."+w.key, w.english, args...)
}

// fill returns the warning's English with args.
func (w warning) fill(args ...string) string { return w.err(args...).Error() }

// joinReasons returns the English of why a file is not imported.
func joinReasons(reasons []error) string {
	msgs := make([]string, len(reasons))
	for i, r := range reasons {
		msgs[i] = r.Error()
	}
	return strings.Join(msgs, "; ")
}

// The warnings of imports, Radarr's.
var (
	msgNoOutputPath    = warning{"noOutputPath", "Download doesn't contain intermediate path, Skipping."}
	msgNotLocalPath    = warning{"notLocalPath", "[{path}] is not a valid local path. Set where the server reads it in the folders of the download client {client}."}
	msgNoMovie         = warning{"noMovie", "Unable to parse download, automatic import is not possible."}
	msgNoFiles         = warning{"noFiles", "No files found are eligible for import in {folder}"}
	msgNotAllImported  = warning{"notAllImported", "One or more movies expected in this release were not imported or missing"}
	msgSample          = warning{"sample", "Sample"}
	msgSampleUnknown   = warning{"sampleUnknown", "Unable to determine if file is a sample"}
	msgNoAudio         = warning{"noAudio", "No audio tracks detected"}
	msgUnreadable      = warning{"unreadable", "Unable to read file: {error}"}
	msgNoFreeSpace     = warning{"noFreeSpace", "Not enough free space"}
	msgNoLibraryFolder = warning{"noLibraryFolder", "Movie folder is not in a folder of the library"}
	msgOtherWork       = warning{"otherWork", "File is not of {code}"}
)

// importFile is a video file of a download.
type importFile struct {
	// path is the server's path; rel is that below the download's.
	path, rel string
	size      int64
	// inFolder reports whether the download is a folder.
	inFolder bool
}

// importDownload imports the best video file of a completed download into
// its movie's folder, as Radarr's CompletedDownloadService.Import and
// ImportApprovedMovie: the largest file no import specification rejects
// is imported, upgrading the movie's file; when none is, the download is
// blocked with why.
func (r *Runtime) importDownload(ctx context.Context, rn *run, d *core.Download, p polled, mappings []acquire.DownloadPathMapping) error {
	out := p.item.GetOutputPath()
	if strings.TrimSpace(out) == "" {
		return r.warn(ctx, d, msgNoOutputPath.english)
	}
	local, ok := downloadPath(acquire.RemapDownloadPath(mappings, p.client.Ref(), out))
	if !ok {
		return r.warn(ctx, d, msgNotLocalPath.fill("path", local, "client", p.client.GetName()))
	}
	if isSeriesDownload(*d) {
		return r.importEpisodeDownload(ctx, rn, d, p, local, mappings)
	}
	if done, err := r.alreadyImported(ctx, d); err != nil || done {
		if done {
			return r.completeImport(ctx, d, p)
		}
		return err
	}
	if !d.ItemID.IsZero() {
		if it, ierr := r.Store.Items().Get(ctx, d.ItemID); ierr == nil &&
			(it.Kind == core.KindMusicAlbum || it.Kind == core.KindTrack || it.Kind == core.KindMusicArtist) {
			return r.importMusicDownload(ctx, d, p, local, it)
		}
	}
	m, err := rn.movie(ctx, d.ItemID)
	if errors.Is(err, core.ErrNotFound) {
		d.State = core.DownloadImportBlocked
		return r.warn(ctx, d, msgNoMovie.english)
	}
	if err != nil {
		return err
	}
	// The messages are cleared so that the state the import ends in is
	// stored, even when its messages are those of the attempt before.
	d.State, d.Messages = core.DownloadImporting, nil
	if err := r.putDownload(ctx, d); err != nil {
		return err
	}
	files, err := r.importFiles(ctx, local)
	if err != nil {
		r.logger().WarnContext(ctx, "couldn't read download", "path", local, "err", err)
	}
	if len(files) == 0 {
		d.State = core.DownloadImportPending
		return r.warn(ctx, d, msgNoFiles.fill("folder", local))
	}
	msgs := []string{msgNotAllImported.english}
	for _, f := range files {
		reasons, err := r.importOne(ctx, rn, m, d, p, f)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			reasons = append(reasons, err)
		}
		if len(reasons) == 0 {
			if p.item.GetCanMoveFiles() {
				r.cleanDownloadFolder(ctx, m, local, mappings)
			}
			return r.completeImport(ctx, d, p)
		}
		msgs = append(msgs, filepath.Base(f.path)+": "+joinReasons(reasons))
	}
	d.State = core.DownloadImportBlocked
	return r.warn(ctx, d, msgs...)
}

// importMusicDownload imports every audio track of a completed music album or
// single download into its music library folder without deleting sibling tracks,
// then queues a targeted folder scan so the scanner probes tags & waveforms.
func (r *Runtime) importMusicDownload(ctx context.Context, d *core.Download, p polled, local string, it core.Item) error {
	d.State, d.Messages = core.DownloadImporting, nil
	if err := r.putDownload(ctx, d); err != nil {
		return err
	}
	files, err := r.importFiles(ctx, local)
	if err != nil {
		r.logger().WarnContext(ctx, "couldn't read music download", "path", local, "err", err)
	}
	parser := naming.Default()
	audioFiles := make([]importFile, 0, len(files))
	for _, f := range files {
		if parser.IsAudioFile(f.path) {
			audioFiles = append(audioFiles, f)
		}
	}
	if len(audioFiles) == 0 {
		d.State = core.DownloadImportPending
		return r.warn(ctx, d, msgNoFiles.fill("folder", local))
	}

	lib, err := r.Store.Libraries().Get(ctx, it.LibraryID)
	if err != nil {
		return err
	}
	if len(lib.Paths) == 0 {
		d.State = core.DownloadImportBlocked
		return r.warn(ctx, d, msgNoLibraryFolder.english)
	}
	// Resolve the exact library root (supporting multi-root music libraries and
	// rclone: remote paths without mangling URIs via OS-specific filepath.Clean).
	var (
		libPath string
		folder  string
	)
	if it.Path != "" {
		if root, rel, ok := library.RootOf(lib.Paths, it.Path); ok {
			libPath = root
			if it.Kind == core.KindTrack {
				folder = path.Dir(rel)
			} else {
				folder = rel
			}
		}
	}
	if libPath == "" {
		libPath = lib.Paths[0]
		if !core.IsRemotePath(libPath) {
			libPath = filepath.Clean(libPath)
		}
	}
	if folder == "" || folder == "." {
		artistName := "Unknown Artist"
		if len(it.AlbumArtists) > 0 && strings.TrimSpace(it.AlbumArtists[0]) != "" {
			artistName = it.AlbumArtists[0]
		} else if len(it.Artists) > 0 && strings.TrimSpace(it.Artists[0]) != "" {
			artistName = it.Artists[0]
		}
		albumName := strings.TrimSpace(it.Album)
		if albumName == "" && it.Kind == core.KindMusicAlbum {
			albumName = strings.TrimSpace(it.Name)
		}
		if albumName == "" {
			albumName = strings.TrimSpace(d.Title)
		}
		if albumName == "" {
			albumName = filepath.Base(local)
		}
		folder = path.Join(sanitizeMusicPathSeg(artistName), sanitizeMusicPathSeg(albumName))
	}

	root, err := r.openFolder(ctx, libPath)
	if err != nil {
		return fmt.Errorf("music library folder: %w", err)
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(ctx, folder); err != nil {
		return fmt.Errorf("music album folder: %w", err)
	}

	s := r.settings()
	mode := transferCopy
	switch {
	case p.item.GetCanMoveFiles():
		mode = transferMove
	case s.CopyUsingHardlinks:
		mode = transferHardLinkOrCopy
	}
	// Preserve track order deterministically by relative path.
	slices.SortStableFunc(audioFiles, func(a, b importFile) int { return cmp.Compare(a.rel, b.rel) })

	var totalBytes int64
	var importedCount int
	for _, f := range audioFiles {
		relSub := filepath.ToSlash(f.rel)
		if relSub == "" || strings.HasPrefix(relSub, "/") || strings.Contains(relSub, "..") {
			relSub = filepath.Base(f.path)
		}
		rel := filepath.FromSlash(path.Join(folder, relSub))
		if !filepath.IsLocal(rel) {
			rel = filepath.FromSlash(path.Join(folder, filepath.Base(f.path)))
		}
		if subDir := path.Dir(filepath.ToSlash(rel)); subDir != "." && subDir != "" {
			if err := root.MkdirAll(ctx, subDir); err != nil {
				return fmt.Errorf("music disc folder: %w", err)
			}
		}
		dest := root.path(rel)
		done, err := r.pace(ctx, dest)
		if err != nil {
			return err
		}
		terr := r.transfer(ctx, root, f.path, rel, mode)
		done()
		if terr != nil {
			return fmt.Errorf("%s audio file %q: %w", mode, filepath.Base(f.path), terr)
		}
		totalBytes += f.size
		importedCount++
	}

	targetFolder := root.path(filepath.FromSlash(folder))
	it.Virtual = false
	if it.Path == "" && it.Kind == core.KindMusicAlbum {
		it.Path = targetFolder
	}
	if err := r.Store.Items().Upsert(ctx, it); err != nil {
		return err
	}
	job := library.ScanFolderJob(lib, targetFolder, r.now())
	if _, err := r.Store.Jobs().Enqueue(ctx, &job); err != nil {
		return fmt.Errorf("queue music scan: %w", err)
	}
	data := map[string]string{
		dataImportedPath: targetFolder,
		dataDroppedPath:  filepath.ToSlash(local),
		dataSceneName:    d.Title,
		dataSize:         strconv.FormatInt(totalBytes, 10),
		dataIndexer:      d.Indexer,
		"tracks":         strconv.Itoa(importedCount),
	}
	if p.client.DownloadClient != nil {
		data[dataDownloadClient], data[dataDownloadClientName] = p.client.Ref(), p.client.GetName()
	}
	if err := r.Store.History().Add(ctx, core.HistoryEvent{
		ID:          core.NewID(),
		Type:        core.HistoryImported,
		ItemID:      it.ID,
		Date:        r.now(),
		SourceTitle: d.Title,
		DownloadID:  d.DownloadID,
		Data:        data,
	}); err != nil {
		return err
	}
	r.logger().InfoContext(ctx, "imported music download", "item", it.ID, "tracks", importedCount, "to", targetFolder, "mode", mode.String())
	r.imported(ctx, it.ID)
	return r.completeImport(ctx, d, p)
}

func sanitizeMusicPathSeg(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\x00':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(strings.TrimSpace(b.String()), ".")
	if out == "" {
		return "Unknown"
	}
	return out
}

// alreadyImported reports whether a download's movie was imported from
// it, as Radarr's TrackedDownloadAlreadyImported.
func (r *Runtime) alreadyImported(ctx context.Context, d *core.Download) (bool, error) {
	page, err := r.Store.History().List(ctx, core.HistoryQuery{
		ItemIDs: []core.ID{d.ItemID}, Types: []core.HistoryEventType{core.HistoryImported}, DownloadID: d.DownloadID, Limit: 1,
	})
	if err != nil {
		return false, err
	}
	return len(page.Items) > 0, nil
}

// completeImport marks a download imported, tells its client and removes
// it from the client when the client is set to, as Radarr's
// DownloadEventHub on DownloadCompletedEvent.
func (r *Runtime) completeImport(ctx context.Context, d *core.Download, p polled) error {
	d.State, d.Messages = core.DownloadImported, nil
	if err := r.putDownload(ctx, d); err != nil {
		return err
	}
	if api := r.clientAPI(d.PluginID); api != nil {
		_, err := api.MarkDownloadImported(ctx, pluginv1.MarkDownloadImportedRequest_builder{ClientId: new(d.ClientID), DownloadId: new(d.DownloadID)}.Build())
		if err != nil && connect.CodeOf(err) != connect.CodeUnimplemented {
			r.logger().ErrorContext(ctx, "couldn't mark download as imported", "download", d.Title, "err", err)
		}
	}
	return r.removeImported(ctx, d, p)
}

// importFiles returns the video files of a download, the largest first,
// leaving out those of extras, samples and hidden folders, as Radarr's
// DiskScanService.
func (r *Runtime) importFiles(ctx context.Context, local string) ([]importFile, error) {
	parser := naming.Default()
	fi, err := r.statDownload(ctx, local)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		if !parser.IsVideoFile(local) && !parser.IsAudioFile(local) {
			return nil, nil
		}
		return []importFile{{path: local, rel: fi.Name(), size: fi.Size()}}, nil
	}
	sizes := map[string]int64{}
	var paths []string
	err = r.walkDownload(ctx, local, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() || (!parser.IsVideoFile(p) && !parser.IsAudioFile(p)) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		paths = append(paths, p)
		sizes[p] = info.Size()
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []importFile
	for _, p := range acquire.FilterImportPaths(local, paths) {
		rel, _ := core.StorageName(local, p)
		out = append(out, importFile{path: p, rel: filepath.FromSlash(rel), size: sizes[p], inFolder: true})
	}
	slices.SortStableFunc(out, func(a, b importFile) int { return cmp.Compare(b.size, a.size) })
	return out, nil
}

// importPlan is what an import of a file was decided with.
type importPlan struct {
	probed          library.ProbeResult
	q               acquire.QualityModel
	langs           []release.Language
	formats         []acquire.CustomFormat
	libPath, folder string
	// edition and releaseGroup are read from the download's title, else
	// from the file's path.
	edition, releaseGroup string
	// mode, when set, is how the file is transferred rather than as its
	// download's client allows.
	mode *transferMode
	// variant is what a JAV file's names mark.
	variant core.Variant
}

// importOne imports a file of a download for a movie unless an import
// specification rejects it, returning why; errors are of the transfer.
func (r *Runtime) importOne(ctx context.Context, rn *run, m *movie, d *core.Download, p polled, f importFile) ([]error, error) {
	plan, reasons, err := r.planImport(ctx, rn, m, d, f, nil, false)
	if err != nil || len(reasons) > 0 {
		return reasons, err
	}
	return nil, r.importPlanned(ctx, rn, m, d, p, f, plan)
}

// planImport decides the import of a file of a download for a movie,
// returning why the import specifications reject it: the first reasons
// found, or every reason when all is set. quality, when set, is the
// file's quality rather than that read from it and its names. The plan
// has no library folder when the movie has none.
func (r *Runtime) planImport(ctx context.Context, rn *run, m *movie, d *core.Download, f importFile, quality *acquire.QualityModel, all bool) (importPlan, []error, error) {
	var plan importPlan
	probed, reasons, err := r.verify(ctx, m, f)
	if err != nil {
		return plan, nil, err
	}
	if len(reasons) > 0 && !all {
		return plan, reasons, nil
	}
	plan.probed = probed
	if m.item.Kind == core.KindJAV {
		v, ok := javFile(m.item, d, f)
		if !ok {
			if reasons = append(reasons, msgOtherWork.err("code", m.item.Code)); !all {
				return plan, reasons, nil
			}
		}
		plan.variant = v
	}
	plan.q = importQuality(d, f, probed)
	if quality != nil {
		plan.q = *quality
	}
	parsed := rn.parseMovieName(m.item.ID, d.Title)
	if parsed == nil {
		parsed = release.ParseMoviePath(f.path)
	}
	if parsed != nil {
		plan.edition, plan.releaseGroup = parsed.Edition, parsed.ReleaseGroup
	}
	plan.langs = languagesOf(d.Languages)
	if d.ID.IsZero() {
		// A folder that is not a tracked download: the languages its
		// file's name, else the folder's, says, as Radarr's
		// AggregateLanguage.
		if fp := release.ParseMoviePath(f.path); fp != nil && knownLanguages(fp.Languages) {
			plan.langs = fp.Languages
		} else if parsed != nil {
			plan.langs = parsed.Languages
		}
	}
	plan.formats = rn.formats(d.Title, plan.q, plan.langs, f.size, nil)
	upgrades := acquire.Upgrades{Propers: rn.env.Config.Propers}
	if reason, msg := upgrades.ImportUpgrade(m.target.Profile, m.acq.File, plan.q, plan.formats); reason != "" {
		if reasons = append(reasons, msg); !all {
			return plan, reasons, nil
		}
	}

	libPath, folder, ok := libraryFolder(m)
	if !ok {
		return plan, append(reasons, msgNoLibraryFolder.err()), nil
	}
	plan.libPath, plan.folder = libPath, folder
	s := r.settings()
	if !s.SkipFreeSpaceCheck {
		// The volume of the movie's folder, which may be another than the
		// library folder's, or of its nearest parent until it exists, as
		// Radarr's FreeSpaceSpecification.
		dir := filepath.Join(libPath, filepath.FromSlash(folder))
		if free, known := r.freeSpace(dir); known && free < f.size+int64(s.MinimumFreeSpace)*1024*1024 {
			reasons = append(reasons, msgNoFreeSpace.err())
		}
	}
	return plan, reasons, nil
}

// importPlanned imports a file of a download for a movie as planned.
func (r *Runtime) importPlanned(ctx context.Context, rn *run, m *movie, d *core.Download, p polled, f importFile, plan importPlan) error {
	probed, q, langs, formats := plan.probed, plan.q, plan.langs, plan.formats
	libPath, folder := plan.libPath, plan.folder
	s := r.settings()

	file := organize.File{
		Quality: rn.qualityTitle(q.Quality), Revision: organize.Revision{Version: q.Revision.Version, Real: q.Revision.Real},
		SceneName: d.Title, RelativePath: filepath.ToSlash(f.rel), Path: filepath.ToSlash(f.path),
	}
	file.Edition, file.ReleaseGroup = plan.edition, plan.releaseGroup
	file.MediaInfo = mediaInfoOf(probed, d.Title)
	for _, cf := range formats {
		file.CustomFormats = append(file.CustomFormats, organize.CustomFormat{Name: cf.Name, IncludeWhenRenaming: cf.IncludeWhenRenaming})
	}
	name, err := organize.BuildFileName(rn.naming(), organizeMovie(m.item), file)
	if m.item.Kind == core.KindJAV {
		name, err = organize.JAVFileName(rn.naming(), organize.DefaultJAVFileFormat, m.jav, organize.JAVFile{Variant: plan.variant, Quality: file.Quality}), nil
	}
	if err != nil {
		return fmt.Errorf("name file: %w", err)
	}
	rel := filepath.FromSlash(path.Join(folder, name)) + filepath.Ext(f.path)
	if !filepath.IsLocal(rel) {
		return fmt.Errorf("file name %q leaves the library folder", rel)
	}
	root, err := r.openFolder(ctx, libPath)
	if err != nil {
		return fmt.Errorf("library folder: %w", err)
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(ctx, path.Dir(filepath.ToSlash(rel))); err != nil {
		return fmt.Errorf("movie folder: %w", err)
	}

	mode := transferCopy
	switch {
	case p.item.GetCanMoveFiles():
		mode = transferMove
	case s.CopyUsingHardlinks:
		mode = transferHardLinkOrCopy
	}
	if plan.mode != nil {
		mode = *plan.mode
	}
	dest := root.path(rel)
	done, err := r.pace(ctx, dest)
	if err != nil {
		return err
	}
	defer done()
	if m.file != "" {
		old := filepath.FromSlash(m.file)
		if err := r.recycle(ctx, old, path.Base(path.Dir(m.file))); err != nil {
			return err
		}
		r.recycleExtras(ctx, m.item.ID, path.Base(path.Dir(m.file)))
		if err := r.Store.History().Add(ctx, core.HistoryEvent{
			ID: core.NewID(), Type: core.HistoryFileDeleted, ItemID: m.item.ID, Date: r.now(), SourceTitle: m.file,
			Quality: qualityRef(m.acq.File.Quality), Languages: languageNames(m.acq.File.Languages), Data: map[string]string{dataReason: "Upgrade"},
		}); err != nil {
			return err
		}
	}
	if err := r.transfer(ctx, root, f.path, rel, mode); err != nil {
		return fmt.Errorf("%s file: %w", mode, err)
	}
	r.logger().InfoContext(ctx, "imported movie file", "item", m.item.ID, "from", f.path, "to", dest, "mode", mode.String())
	if s.ImportExtraFiles {
		r.recordExtras(ctx, m.item.ID, r.importMovieExtras(ctx, root, m, f, rel, mode, s.ExtraFileExtensions))
	}

	imported := dest
	it, err := r.Store.Items().Get(ctx, m.item.ID)
	if err != nil {
		return err
	}
	it.Path, it.Virtual = imported, false
	if err := r.Store.Items().Upsert(ctx, it); err != nil {
		return err
	}
	// A scan of the movie's folder alone, rather than of its library.
	job := library.ScanFolderJob(m.lib, path.Dir(dest), r.now())
	if _, err := r.Store.Jobs().Enqueue(ctx, &job); err != nil {
		return fmt.Errorf("queue scan: %w", err)
	}
	data := map[string]string{
		dataImportedPath: imported, dataDroppedPath: filepath.ToSlash(f.path),
		dataSceneName: d.Title, dataSize: strconv.FormatInt(f.size, 10), dataIndexer: d.Indexer,
		dataCustomFormatScore: strconv.Itoa(m.target.Profile.FormatScore(formats)),
	}
	if p.client.DownloadClient != nil {
		// Files of folders that are not tracked downloads have no client.
		data[dataDownloadClient], data[dataDownloadClientName] = p.client.Ref(), p.client.GetName()
	}
	if file.ReleaseGroup != "" {
		data[dataReleaseGroup] = file.ReleaseGroup
	}
	if err := r.Store.History().Add(ctx, core.HistoryEvent{
		ID: core.NewID(), Type: core.HistoryImported, ItemID: m.item.ID, Date: r.now(), SourceTitle: d.Title,
		Quality: qualityRef(q), Languages: languageNames(langs), DownloadID: d.DownloadID, Data: data,
	}); err != nil {
		return err
	}
	// The movie has its file now: later decisions in this run see it.
	delete(rn.movies, m.item.ID)
	r.imported(ctx, m.item.ID)
	return nil
}

// verify reads a file and rejects samples and files without audio, as
// Radarr's NotSampleSpecification and HasAudioTrackSpecification; a file
// that cannot be read is rejected too.
func (r *Runtime) verify(ctx context.Context, m *movie, f importFile) (library.ProbeResult, []error, error) {
	res, reasons, err := r.probeFile(ctx, f)
	if res == nil {
		return library.ProbeResult{}, reasons, err
	}
	return *res, checkProbe(f, res, m.acq.Runtime, false), nil
}

// probeFile reads a file; nil with why when it cannot be read.
func (r *Runtime) probeFile(ctx context.Context, f importFile) (*library.ProbeResult, []error, error) {
	if r.Prober == nil {
		return nil, []error{msgUnreadable.err("error", "no prober")}, nil
	}
	done, err := r.pace(ctx, f.path)
	if err != nil {
		return nil, nil, err
	}
	res, err := r.probe(ctx, f.path)
	done()
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, []error{msgUnreadable.err("error", err.Error())}, nil
	}
	return &res, nil, nil
}

// checkProbe rejects samples of a runtime in minutes and files without
// audio among files read; specials are not checked for samples.
func checkProbe(f importFile, res *library.ProbeResult, runtime int, special bool) []error {
	var reasons []error
	if !special {
		switch acquire.IsSample(f.path, &res.Source.Duration, runtime) {
		case acquire.SampleYes:
			reasons = append(reasons, msgSample.err())
		case acquire.SampleIndeterminate:
			reasons = append(reasons, msgSampleUnknown.err())
		}
	}
	if !slices.ContainsFunc(res.Source.Streams, func(s core.MediaStream) bool { return s.Kind == core.StreamAudio }) {
		reasons = append(reasons, msgNoAudio.err())
	}
	return reasons
}

// libraryFolder returns the library folder a movie's folder is in and the
// movie folder below it.
func libraryFolder(m *movie) (string, string, bool) {
	folder := m.target.Path
	for _, p := range m.lib.Paths {
		base := filepath.ToSlash(filepath.Clean(p))
		if rel, ok := strings.CutPrefix(folder, strings.TrimSuffix(base, "/")+"/"); ok && rel != "" {
			return filepath.Clean(p), rel, true
		}
	}
	return "", "", false
}

// qualityTitle returns a quality's title, as the definitions name it.
func (rn *run) qualityTitle(q release.Quality) string {
	for _, d := range rn.env.Definitions {
		if d.Quality == q && d.Title != "" {
			return d.Title
		}
	}
	return q.String()
}

// knownLanguages reports whether languages names one other than unknown.
func knownLanguages(langs []release.Language) bool {
	return slices.ContainsFunc(langs, func(l release.Language) bool { return l != release.LanguageUnknown })
}

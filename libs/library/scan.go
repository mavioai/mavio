package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library/storage"
	"github.com/mavioai/mavio/libs/metadata"
)

// JobProbe is the kind of jobs that probe an item's new or changed media
// files; the payload is a ProbePayload.
const JobProbe = "media.probe"

// ProbePayload is the payload of JobProbe jobs.
type ProbePayload struct {
	ItemID core.ID `json:"item_id"`
	// LibraryID is the library whose scan queued the probe, which follows
	// its progress.
	LibraryID core.ID `json:"library_id,omitzero"`
}

// Scanner reconciles libraries with their folders.
type Scanner struct {
	Store    core.Store
	Resolver *Resolver
	// Resolvers gives the folder resolvers, which leave entries out and
	// may claim folders before Resolver; nil means none.
	Resolvers func() []FolderResolver
	Logger    *slog.Logger
	// Concurrency bounds the folders scanned at once; default 4.
	Concurrency int
	// NoPruning lists every folder, also those whose modification time and
	// file ID did not change.
	NoPruning bool
	// MissingGrace is how long missing items are kept before they are
	// purged; default 30 days.
	MissingGrace time.Duration
	// Now returns the current time; default time.Now.
	Now func() time.Time

	// VolumeLedger serializes reads of rotational hard drives and remote
	// volumes per physical device.
	VolumeLedger *storage.VolumeLedger
	// Devices detects the device of each folder; nil detects anew in each
	// scan.
	Devices *storage.Detector
	// Classifier classifies the folders of libraries, whose storage policy
	// decides what scans and jobs read; nil classifies with Devices.
	Classifier *storage.Classifier
	// QuietGate pauses or throttles background scans during active client streaming.
	QuietGate *storage.QuietGate
	// Storages opens the storage of library paths; nil opens local
	// folders only.
	Storages *Storages
	// GrowthPolicy leaves files still being written, such as downloads,
	// for a later scan; RunDeferred scans their libraries once they
	// settle. Without it only files with download suffixes are left out.
	GrowthPolicy *storage.GrowthPolicy

	// NewSeasonMonitored tells whether a season a scan finds in a series,
	// and that no refresh added before, is monitored, as for
	// Refresher.NewSeasonMonitored; nil follows the series' monitoring.
	NewSeasonMonitored func(ctx context.Context, series core.Item) bool
	// OnMissing is told of the items a scan marked missing; nil ignores
	// them.
	OnMissing func(ctx context.Context, lib core.Library, ids []core.ID)
	// OnSidecars is told of the items whose subtitle files a scan found
	// changed while their media files were not, which are not probed;
	// nil ignores them.
	OnSidecars func(ctx context.Context, lib core.Library, ids []core.ID)
	// SubtitleFolder gives where subtitle files are found besides beside
	// their videos; nil finds them beside their videos only.
	SubtitleFolder func() SubtitleFolder
	// OnFolders is told, as a scan reads a library's folders, how many it
	// has read and how many it has found, its roots among them; nil
	// ignores them.
	OnFolders func(lib core.ID, read, found int)
}

// classify returns the storage class of a file or folder of lib.
func (s *Scanner) classify(lib *core.Library, path string) core.StorageClass {
	if s.Classifier != nil {
		return s.Classifier.Classify(lib, path)
	}
	return storage.NewClassifier(s.Devices).Classify(lib, path)
}

// ScanStats summarizes a scan.
type ScanStats struct {
	Generation int64
	// Listed folders were read; Pruned ones were unchanged and taken from
	// the previous scan.
	Listed, Pruned int
	// Unreadable folders and roots kept their items.
	Unreadable int
	// Saved items were added or changed; Probes were queued for new or
	// changed media files.
	Saved, Probes int
	Missing       int
	Purged        int
	// Ignored video files were left out, as those of a JAV library
	// without a code.
	Ignored int
}

func (s *Scanner) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func (s *Scanner) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Scan reconciles lib with its folders: new and changed files are resolved
// into items and queued for probing, items whose files are gone are marked
// missing, and items missing for longer than the grace period are purged.
// A root that cannot be read keeps all its items.
func (s *Scanner) Scan(ctx context.Context, lib core.Library) (ScanStats, error) {
	gen, err := s.Store.Scans().NextGeneration(ctx, lib.ID)
	if err != nil {
		return ScanStats{}, err
	}
	sc := &scan{Scanner: s, lib: lib, gen: gen, devices: s.Devices, stats: ScanStats{Generation: gen}}
	if s.SubtitleFolder != nil {
		sc.subFolder = s.SubtitleFolder()
	}
	if sc.devices == nil {
		sc.devices = &storage.Detector{}
	}
	sc.folders(0, len(lib.Paths))
	for _, root := range lib.Paths {
		if err := sc.root(ctx, root); err != nil {
			return sc.stats, err
		}
	}
	now := s.now()
	missing, err := s.Store.Items().MarkMissing(ctx, lib.ID, gen, now)
	if err != nil {
		return sc.stats, err
	}
	sc.stats.Missing = len(missing)
	if len(missing) > 0 && s.OnMissing != nil {
		s.OnMissing(ctx, lib, missing)
	}
	if err := sc.folderlessSeasons(ctx, now); err != nil {
		return sc.stats, err
	}
	if err := s.Store.Scans().DeleteFolders(ctx, lib.ID, gen); err != nil {
		return sc.stats, err
	}
	grace := s.MissingGrace
	if grace <= 0 {
		grace = 30 * 24 * time.Hour
	}
	purged, err := s.Store.Items().PurgeMissing(ctx, lib.ID, now.Add(-grace))
	sc.stats.Purged = len(purged)
	s.logger().InfoContext(ctx, "library scanned", "library", lib.Name, "generation", gen,
		"listed", sc.stats.Listed, "pruned", sc.stats.Pruned, "saved", sc.stats.Saved,
		"missing", sc.stats.Missing, "purged", sc.stats.Purged)
	return sc.stats, err
}

// scan is one run of Scan.
type scan struct {
	*Scanner
	lib     core.Library
	gen     int64
	devices *storage.Detector
	mu      sync.Mutex
	// seasons serializes the saves that may make seasons without folders,
	// so that folders scanned at once make one season of a number.
	seasons sync.Mutex
	stats   ScanStats
	// read and found count the folders for OnFolders.
	read, found int
	// subFolder is where subtitle files are found besides beside their
	// videos.
	subFolder SubtitleFolder
}

func (sc *scan) count(f func(*ScanStats)) {
	sc.mu.Lock()
	f(&sc.stats)
	sc.mu.Unlock()
}

// folders counts folders read and found, and tells OnFolders.
func (sc *scan) folders(read, found int) {
	if sc.OnFolders == nil {
		return
	}
	sc.mu.Lock()
	sc.read += read
	sc.found += found
	r, f := sc.read, sc.found
	sc.mu.Unlock()
	sc.OnFolders(sc.lib.ID, r, f)
}

// task is a folder to scan.
type task struct {
	dir    string
	scope  Scope
	parent core.ID // the item the folder's items belong to
}

func (sc *scan) root(ctx context.Context, base string) error {
	base = cleanRoot(base)
	dev := sc.devices.Device(path.Join(base, "."))
	s, err := sc.Storages.Open(ctx, base)
	var info fs.FileInfo
	if err == nil {
		if info, err = s.Stat(ctx, "."); err != nil {
			_ = s.Close()
		}
	}
	if err != nil {
		// An unmounted or unreadable root keeps its items until it is back.
		sc.logger().WarnContext(ctx, "library folder unavailable", "path", base, "err", err)
		sc.count(func(s *ScanStats) { s.Unreadable++ })
		sc.folders(1, 0)
		return sc.Store.Items().MarkSeen(ctx, sc.lib.ID, base, sc.gen)
	}
	defer s.Close()
	rfs := newRootFS(ctx, s, base)
	rfs.keep(base, info)
	ignores := &IgnoreFiles{
		FS:         core.StorageFS(ctx, s),
		ExtraRules: ParseExclusionPatterns(sc.lib.EffectiveExclusionPatterns()),
	}
	return sc.walk(ctx, rfs, ignores, sc.walkers(dev, sc.policy(base)), task{dir: base, scope: Scope{Kind: sc.lib.Kind, Root: base}})
}

// policy returns the storage policy of a folder of the library.
func (sc *scan) policy(dir string) StoragePolicy {
	return PolicyOf(sc.classify(&sc.lib, filepath.FromSlash(dir)))
}

// walk scans a folder of a root and every folder below it, walkers folders
// at once.
func (sc *scan) walk(ctx context.Context, rfs rootFS, ignores *IgnoreFiles, walkers int, start task) error {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(walkers)
	var visit func(t task)
	visit = func(t task) {
		run := func() error {
			subs, err := sc.folder(gctx, rfs, ignores, t)
			if err != nil {
				return err
			}
			sc.folders(1, len(subs))
			for _, sub := range subs {
				visit(sub)
			}
			return nil
		}
		// A full pool runs the folder in the caller, so that waiting for a
		// slot can never block every worker.
		if !g.TryGo(run) {
			if err := run(); err != nil {
				g.Go(func() error { return err })
			}
		}
	}
	visit(start)
	return g.Wait()
}

// walkers returns how many folders of a device a scan reads at once: the
// bound of the storage policy, else one on serialized devices, else the
// configured concurrency, four by default.
func (sc *Scanner) walkers(dev storage.DeviceInfo, policy StoragePolicy) int {
	if policy.ScanConcurrency > 0 {
		return policy.ScanConcurrency
	}
	if dev.Serialized() {
		return 1
	}
	if sc.Concurrency > 0 {
		return sc.Concurrency
	}
	return 4
}

// folder scans one folder and returns its subfolders.
func (sc *scan) folder(ctx context.Context, rfs rootFS, ignores *IgnoreFiles, t task) ([]task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if sc.QuietGate != nil {
		if err := sc.QuietGate.PauseOrCancel(ctx); err != nil {
			return nil, err
		}
	}
	// On a serialized device, one folder is read at a time across scans
	// and probes.
	release := func() {}
	if dev := sc.devices.Device(path.Join(t.dir, ".")); sc.VolumeLedger != nil && dev.Serialized() && dev.ID != "" {
		var err error
		if release, err = sc.VolumeLedger.Acquire(ctx, dev.ID); err != nil {
			return nil, err
		}
	}
	var before []core.FolderEntry
	if t.scope.Kind == core.LibraryJAV {
		prev, err := sc.Store.Scans().Folder(ctx, sc.lib.ID, t.dir)
		if err != nil && !errors.Is(err, core.ErrNotFound) {
			release()
			return nil, err
		}
		before = prev.Entries
	}
	state, changed, err := sc.state(ctx, rfs, ignores, t.dir)
	release()
	if err != nil {
		// An unreadable folder keeps its items.
		sc.logger().WarnContext(ctx, "folder unreadable", "path", t.dir, "err", err)
		sc.count(func(s *ScanStats) { s.Unreadable++ })
		return nil, sc.Store.Items().MarkSeen(ctx, sc.lib.ID, t.dir, sc.gen)
	}
	entries := make([]Entry, len(state.Entries))
	stats := map[string]core.FolderEntry{}
	for i, e := range state.Entries {
		p := path.Join(t.dir, e.Name)
		entries[i] = Entry{Path: p, IsDir: e.IsDir}
		stats[p] = e
	}
	res, err := sc.resolve(ctx, t, entries, filtered{rfs, ignores})
	if rerr, lerr := (*resolverError)(nil), (*listError)(nil); errors.As(err, &rerr) || errors.As(err, &lerr) {
		// A folder a resolver failed on, or whose subfolders the storage
		// failed to list for it, keeps its items.
		sc.logger().WarnContext(ctx, "folder resolver failed", "path", t.dir, "err", err)
		sc.count(func(s *ScanStats) { s.Unreadable++ })
		return nil, sc.Store.Items().MarkSeen(ctx, sc.lib.ID, t.dir, sc.gen)
	}
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", t.dir, err)
	}
	if res.Ignored > 0 {
		sc.count(func(s *ScanStats) { s.Ignored += res.Ignored })
	}
	var parent core.ID
	if changed {
		if parent, err = sc.save(ctx, rfs, res, t.parent, stats); err != nil {
			return nil, err
		}
		if err := sc.dropGoneVersions(ctx, t.dir, before, state.Entries); err != nil {
			return nil, err
		}
	} else {
		if parent, err = sc.touch(ctx, rfs, res, t.parent, stats); err != nil {
			return nil, err
		}
	}
	if err := sc.Store.Scans().PutFolders(ctx, state); err != nil {
		return nil, err
	}
	subs := make([]task, len(res.Subfolders))
	for i, sub := range res.Subfolders {
		subs[i] = task{dir: sub.Path, scope: sub.Scope, parent: parent}
	}
	return subs, nil
}

// state returns the folder's state for this scan: its entries, taken from
// the previous scan when the folder's modification time and file ID did
// not change, and whether anything in it changed.
func (sc *scan) state(ctx context.Context, rfs rootFS, ignores *IgnoreFiles, dir string) (core.FolderState, bool, error) {
	info, err := rfs.stat(dir)
	if err != nil {
		return core.FolderState{}, false, err
	}
	st := core.FolderState{LibraryID: sc.lib.ID, Path: dir, ModTime: modTime(info), FileID: fileID(info), Generation: sc.gen}
	prev, err := sc.Store.Scans().Folder(ctx, sc.lib.ID, dir)
	switch {
	case errors.Is(err, core.ErrNotFound):
	case err != nil:
		return st, false, err
	case !sc.NoPruning && prev.ModTime.Equal(st.ModTime) && prev.FileID == st.FileID && sc.policy(dir).PruneFolders &&
		rfs.s.Capabilities().FolderModTimes:
		// Entries are as before; files may still have new contents.
		changed := false
		st.Entries = make([]core.FolderEntry, 0, len(prev.Entries))
		for _, e := range prev.Entries {
			// Subfolders count too: extras folders are resolved with the
			// folder, not on their own.
			fi, err := rfs.stat(path.Join(dir, e.Name))
			if err != nil {
				return sc.list(rfs, ignores, st)
			}
			size := fi.Size()
			if e.IsDir {
				size = 0
			}
			if size != e.Size || !modTime(fi).Equal(e.ModTime) {
				changed = true
				e.Size, e.ModTime = size, modTime(fi)
			}
			st.Entries = append(st.Entries, e)
		}
		sc.count(func(s *ScanStats) { s.Pruned++ })
		return st, changed, nil
	}
	return sc.list(rfs, ignores, st)
}

// list reads a folder's entries, without those .ignore files exclude.
func (sc *scan) list(rfs rootFS, ignores *IgnoreFiles, st core.FolderState) (core.FolderState, bool, error) {
	des, err := rfs.readDir(st.Path, true)
	if err != nil {
		return st, false, err
	}
	ignores.Listed(slashRel(rfs, st.Path), des)
	growth := sc.GrowthPolicy
	if growth != nil && !sc.policy(st.Path).DeferGrowing {
		growth = nil
	}
	for _, de := range des {
		e := Entry{Path: path.Join(st.Path, de.Name()), IsDir: de.IsDir()}
		if !e.IsDir && growth == nil && storage.HasDownloadSuffix(e.Path) {
			continue
		}
		// An entry the storage fails to tell of fails the folder, which
		// then keeps its items: dropping it would take its items for
		// missing.
		ignored, err := ignores.Ignored(slashRel(rfs, e.Path), e.IsDir)
		if err != nil {
			return st, false, err
		}
		if ignored {
			continue
		}
		fe := core.FolderEntry{Name: path.Base(e.Path), IsDir: e.IsDir}
		var fi fs.FileInfo
		if rfs.listed != nil {
			fi, err = de.Info()
		} else {
			fi, err = rfs.stat(e.Path)
		}
		if isNotExist(err) {
			continue // gone since listed
		}
		if err != nil {
			return st, false, err
		}
		fe.ModTime = modTime(fi)
		if !e.IsDir {
			fe.Size = fi.Size()
			if growth != nil && growth.Growing(sc.lib.ID.String(), e.Path, storage.FileStamp{Size: fe.Size, ModTime: fe.ModTime}) {
				// Files still being written are left for a later scan,
				// which must list the folder again: its modification time
				// does not change when they are written to.
				st.ModTime = time.Time{}
				continue
			}
		}
		st.Entries = append(st.Entries, fe)
	}
	sc.count(func(s *ScanStats) { s.Listed++ })
	return st, true, nil
}

// modTime returns a file's modification time as the store keeps it: in UTC
// and to the microsecond, so that an unchanged file compares equal to what
// the previous scan recorded.
func modTime(fi fs.FileInfo) time.Time { return fi.ModTime().UTC().Truncate(time.Microsecond) }

func slashRel(rfs rootFS, p string) string { return rfs.rel(p) }

// filtered lists folders for the resolver without what .ignore files
// exclude.
type filtered struct {
	rfs     rootFS
	ignores *IgnoreFiles
}

// listError is a storage failing to list a folder for a resolver; the
// folder resolved keeps its items.
type listError struct{ err error }

func (e *listError) Error() string { return e.err.Error() }

func (e *listError) Unwrap() error { return e.err }

func (f filtered) List(dir string) ([]Entry, error) {
	des, err := f.rfs.readDir(dir, false)
	if err != nil {
		return nil, &listError{err}
	}
	f.ignores.Listed(slashRel(f.rfs, dir), des)
	entries := make([]Entry, 0, len(des))
	for _, de := range des {
		entries = append(entries, Entry{Path: path.Join(dir, de.Name()), IsDir: de.IsDir()})
	}
	out := entries[:0]
	for _, e := range entries {
		ignored, err := f.ignores.Ignored(slashRel(f.rfs, e.Path), e.IsDir)
		if err != nil {
			return nil, &listError{err}
		}
		if !ignored {
			out = append(out, e)
		}
	}
	return out, nil
}

// touch marks the items of an unchanged folder seen and returns the item
// its subfolders belong to. JAV works whose path is in another folder are
// saved again, for that folder's files may be gone.
func (sc *scan) touch(ctx context.Context, rfs rootFS, res Result, parent core.ID, stats map[string]core.FolderEntry) (core.ID, error) {
	var paths []string
	add := func(n Node) {
		paths = append(paths, n.Path)
		for _, e := range n.Extras {
			paths = append(paths, e.Path)
		}
	}
	if res.Item != nil {
		add(*res.Item)
	}
	for _, n := range res.Items {
		add(n)
	}
	if sc.lib.Kind == core.LibraryMusic && rfs.s != nil {
		paths = append(paths, sc.cueVirtualPaths(ctx, rfs, stats)...)
	}
	if err := sc.Store.Items().Touch(ctx, sc.lib.ID, sc.gen, paths...); err != nil {
		return core.NilID, err
	}
	var elsewhere []Node
	for _, n := range res.Items {
		if n.CodeKey == "" {
			continue
		}
		if _, err := sc.Store.Items().GetByPath(ctx, sc.lib.ID, n.Path); errors.Is(err, core.ErrNotFound) {
			elsewhere = append(elsewhere, n)
		} else if err != nil {
			return core.NilID, err
		}
	}
	if len(elsewhere) > 0 {
		if _, err := sc.save(ctx, rfs, Result{Items: elsewhere}, parent, stats); err != nil {
			return core.NilID, err
		}
	}
	if res.Item == nil {
		return parent, sc.regroup(ctx, rfs, res.Items, parent, stats)
	}
	it, err := sc.Store.Items().GetByPath(ctx, sc.lib.ID, res.Item.Path)
	if errors.Is(err, core.ErrNotFound) {
		// Recorded before its item was saved; save it now.
		return sc.save(ctx, rootFS{}, Result{Item: res.Item}, parent, nil)
	}
	if err != nil {
		return core.NilID, err
	}
	return it.ID, sc.regroup(ctx, rfs, res.Items, it.ID, stats)
}

// regroup saves again the episodes of an unchanged folder that a series
// holds outside seasons, as scans before seasons without folders left
// them, for them to go in their seasons.
func (sc *scan) regroup(ctx context.Context, rfs rootFS, nodes []Node, parent core.ID, stats map[string]core.FolderEntry) error {
	var episodes []Node
	for _, n := range nodes {
		if n.Kind == core.KindEpisode && n.Extra == "" {
			episodes = append(episodes, n)
		}
	}
	if len(episodes) == 0 || parent.IsZero() {
		return nil
	}
	if series, err := sc.Store.Items().Get(ctx, parent); err != nil || series.Kind != core.KindSeries {
		return ignoreGone(err)
	}
	page, err := sc.Store.Items().Query(ctx, core.ItemQuery{
		ParentID: parent, Kinds: []core.ItemKind{core.KindEpisode}, IncludeMissing: true, Limit: 1,
	})
	if err != nil || len(page.Items) == 0 {
		return err
	}
	_, err = sc.save(ctx, rfs, Result{Items: episodes}, parent, stats)
	return err
}

// subtitleFiles lists the relative subtitle folders among a folder's
// entries, if the folder has videos; nil when there are none.
func (sc *scan) subtitleFiles(ctx context.Context, rfs rootFS, res Result, stats map[string]core.FolderEntry) map[string]core.FolderEntry {
	name := sc.subFolder.relative()
	if name == "" || (res.Item == nil && len(res.Items) == 0) {
		return nil
	}
	var out map[string]core.FolderEntry
	for p, e := range stats {
		if !e.IsDir || path.Base(p) != name {
			continue
		}
		entries, err := rfs.List(p)
		if err != nil {
			sc.logger().WarnContext(ctx, "subtitle folder unreadable", "path", p, "err", err)
			continue
		}
		if out == nil {
			out = map[string]core.FolderEntry{}
		}
		for _, e := range entries {
			out[e.Path] = core.FolderEntry{Name: path.Base(e.Path), IsDir: e.IsDir}
		}
	}
	return out
}

// save writes the items of a folder, queues probes of new or changed
// media files, which refresh their items' metadata once probed, and
// refreshes of new items without media, such as series and albums. It
// returns the item the folder's subfolders belong to.
func (sc *scan) save(ctx context.Context, rfs rootFS, res Result, parent core.ID, stats map[string]core.FolderEntry) (core.ID, error) {
	folderParent := parent
	subStats := sc.subtitleFiles(ctx, rfs, res, stats)
	if slices.ContainsFunc(res.Items, func(n Node) bool { return n.Kind == core.KindEpisode }) {
		sc.seasons.Lock()
		defer sc.seasons.Unlock()
	}
	var probes, refreshes, sidecars []core.ID
	err := sc.Store.InTx(ctx, func(tx core.Store) error {
		probes, refreshes, sidecars = nil, nil, nil
		p := saver{scan: sc, tx: tx, rfs: rfs, stats: stats, subStats: subStats, probes: &probes, refreshes: &refreshes, sidecars: &sidecars}
		if res.Item != nil {
			id, err := p.node(ctx, *res.Item, parent, core.NilID)
			if err != nil {
				return err
			}
			folderParent = id
			if err := p.extras(ctx, res.Item.Extras, id); err != nil {
				return err
			}
		}
		cueExpandedFiles := map[string]bool{}
		if sc.lib.Kind == core.LibraryMusic {
			if expanded, cerr := sc.expandMusicCueSheets(ctx, tx, rfs, folderParent, stats, &probes); cerr == nil {
				cueExpandedFiles = expanded
			}
		}
		for _, n := range res.Items {
			if n.Kind == core.KindTrack && cueExpandedFiles[strings.ToLower(n.Path)] {
				continue
			}
			id, err := p.node(ctx, n, folderParent, core.NilID)
			if err != nil {
				return err
			}
			if err := p.extras(ctx, n.Extras, id); err != nil {
				return err
			}
		}
		sc.count(func(s *ScanStats) { s.Saved += p.saved })
		return nil
	})
	if err != nil {
		return core.NilID, err
	}
	for _, id := range probes {
		payload, err := json.Marshal(ProbePayload{ItemID: id, LibraryID: sc.lib.ID})
		if err != nil {
			return core.NilID, err
		}
		added, err := sc.Store.Jobs().Enqueue(ctx, &core.Job{
			ID: core.NewID(), Kind: JobProbe, Payload: payload, UniqueKey: JobProbe + ":" + id.String(),
			MaxAttempts: 3, RunAt: sc.now(),
		})
		if err != nil {
			return core.NilID, err
		}
		if added {
			sc.count(func(s *ScanStats) { s.Probes++ })
		}
	}
	for _, id := range refreshes {
		job := ScanRefreshJob(id, sc.lib.ID, sc.now())
		if _, err := sc.Store.Jobs().Enqueue(ctx, &job); err != nil {
			return core.NilID, err
		}
	}
	if len(sidecars) > 0 && sc.OnSidecars != nil {
		sc.OnSidecars(ctx, sc.lib, sidecars)
	}
	return folderParent, nil
}

// saver writes the items of one folder within a transaction.
type saver struct {
	scan  *scan
	tx    core.Store
	rfs   rootFS
	stats map[string]core.FolderEntry
	// subStats are the files of the subtitle folders, as subtitleFiles
	// gives them.
	subStats map[string]core.FolderEntry
	saved    int
	// probes and refreshes collect the items to probe and to refresh,
	// sidecars those whose subtitle files alone changed.
	probes, refreshes, sidecars *[]core.ID
}

// sidecarFiles returns the files an item's video's subtitle files are
// found among.
func (p *saver) sidecarFiles(ctx context.Context, itemID core.ID) map[string]core.FolderEntry {
	dir := p.scan.subFolder.metadata(itemID)
	if p.subStats == nil && dir == "" {
		return p.stats
	}
	files := maps.Clone(p.stats)
	maps.Copy(files, p.subStats)
	if dir != "" {
		if err := readSidecarDir(ctx, p.scan.Storages, dir, files); err != nil {
			p.scan.logger().WarnContext(ctx, "subtitle folder unreadable", "path", dir, "err", err)
		}
	}
	return files
}

func (p *saver) extras(ctx context.Context, extras []Node, owner core.ID) error {
	for _, e := range extras {
		if _, err := p.node(ctx, e, core.NilID, owner); err != nil {
			return err
		}
	}
	return nil
}

// stat returns the size and modification time of a file, from the folder
// listing or the file system.
func (p *saver) stat(path string) (core.FolderEntry, bool) {
	if e, ok := p.stats[path]; ok {
		return e, true
	}
	if p.rfs.s == nil {
		return core.FolderEntry{}, false
	}
	fi, err := p.rfs.stat(path)
	if err != nil {
		return core.FolderEntry{}, false
	}
	return core.FolderEntry{Size: fi.Size(), ModTime: modTime(fi)}, true
}

// node writes one item, to be probed when its media are new or changed,
// or refreshed when it is new and has no media. New items take the
// resolved names and numbers; known items keep their metadata, which
// refreshes and users own, and only take the structure.
func (p *saver) node(ctx context.Context, n Node, parent, owner core.ID) (core.ID, error) {
	sc := p.scan
	parent, err := p.seasonFor(ctx, n, parent)
	if err != nil {
		return core.NilID, err
	}
	it, err := p.tx.Items().GetByPath(ctx, sc.lib.ID, n.Path)
	isNew := errors.Is(err, core.ErrNotFound)
	if err != nil && !isNew {
		return core.NilID, err
	}
	if n.CodeKey != "" {
		if it, isNew, err = p.byCode(ctx, &n, it, isNew); err != nil {
			return core.NilID, err
		}
	}
	before := it
	var covered []core.ID
	if isNew {
		it = core.Item{ID: core.NewID(), LibraryID: sc.lib.ID, DateAdded: sc.now(), Name: n.Name, Path: n.Path}
		if n.Year != nil {
			it.ProductionYear = *n.Year
		}
		if len(n.Artists) > 0 {
			it.Artists = slices.Clone(n.Artists)
		}
		if len(n.Tags) > 0 {
			it.Tags = slices.Clone(n.Tags)
		}
		it.IndexNumber, it.ParentIndexNumber, it.IndexNumberEnd = n.Index, n.ParentIndex, n.IndexEnd
		it.PremiereDate = n.Aired
		it.Video3DFormat = n.Format3D
		v, ok, cov, err := p.adopt(ctx, n, parent)
		covered = cov
		if err != nil {
			return core.NilID, err
		}
		if ok {
			// The virtual item becomes the file's, keeping its ID, metadata
			// and user data.
			v.Path, v.Virtual, v.IndexNumberEnd, v.Video3DFormat = n.Path, false, n.IndexEnd, n.Format3D
			if v.PremiereDate == nil {
				v.PremiereDate = n.Aired
			}
			it = v
		} else if it.Monitored, err = p.monitored(ctx, n, parent); err != nil {
			return core.NilID, err
		}
	} else if n.Extra != "" {
		it.Name = RenewExtraName(it.Name, it.Locked || slices.Contains(it.LockedFields, core.FieldName), n)
	}
	if it.Name == "" {
		it.Name = fileNameWithoutExt(n.Path)
	}
	if n.CodeKey != "" {
		it.Code, it.CodeKey = n.Code, n.CodeKey
		if it.JAVSystem == core.JAVSystemNone {
			// An administrator's choice stays.
			it.JAVSystem = n.JAVSystem
		}
	}
	it.Kind, it.Extra, it.ParentID, it.OwnerID = n.Kind, n.Extra, parent, owner
	for provider, id := range n.ExternalIDs {
		if it.ExternalIDs == nil {
			it.ExternalIDs = map[core.Provider]string{}
		}
		if _, ok := it.ExternalIDs[provider]; !ok {
			it.ExternalIDs[provider] = id
		}
	}
	it.ScanGeneration, it.MissingSince = sc.gen, nil

	sources, probe, err := p.sources(ctx, n, it.ID, it.Path, isNew)
	if err != nil {
		return core.NilID, err
	}
	if len(sources) > 0 {
		it.FileModified = sources[0].Modified
	}
	if isNew || probe || changedStructure(before, it) {
		if err := p.tx.Items().Upsert(ctx, it); err != nil {
			return core.NilID, fmt.Errorf("save %s: %w", n.Path, err)
		}
		p.saved++
		// Register artist CreditArtist Person edges for newly scanned Music Videos
		// so Artist pages can immediately query local MVs by PersonID.
		if isNew && it.Kind == core.KindMusicVideo && len(it.Artists) > 0 {
			people := make([]metadata.Person, 0, len(it.Artists))
			for _, a := range it.Artists {
				if a = strings.TrimSpace(a); a != "" {
					people = append(people, metadata.Person{Name: a, Kind: core.CreditArtist})
				}
			}
			if len(people) > 0 {
				if _, cerr := replaceCredits(ctx, p.tx, it.ID, people); cerr != nil {
					return core.NilID, cerr
				}
			}
		}
	} else if err := p.tx.Items().Touch(ctx, sc.lib.ID, sc.gen, it.Path); err != nil {
		return core.NilID, err
	}
	if len(covered) > 0 {
		// The virtual episodes a multi-episode file covers go, their
		// history kept by the file's item.
		if err := p.tx.History().MoveItems(ctx, it.ID, covered...); err != nil {
			return core.NilID, err
		}
		if err := p.tx.Items().Delete(ctx, covered...); err != nil {
			return core.NilID, err
		}
	}
	if sources != nil {
		if err := p.tx.MediaSources().Replace(ctx, it.ID, sources); err != nil {
			return core.NilID, err
		}
	}
	switch {
	case probe:
		*p.probes = append(*p.probes, it.ID)
	case isNew && !playable[n.Kind]:
		*p.refreshes = append(*p.refreshes, it.ID)
	case sources != nil && !isNew:
		*p.sidecars = append(*p.sidecars, it.ID)
	}
	return it.ID, nil
}

// byCode finds the JAV work of a node by its code key when no item has
// its path, or another item has its new key (docs/jav.md §7): a wanted
// work, which the file's becomes; a work whose versions are in other
// folders, which the node's versions join, taking its path when the file
// of its own is gone. A work whose file's code now reads as another
// work's keeps its key, for an administrator to merge them.
func (p *saver) byCode(ctx context.Context, n *Node, it core.Item, isNew bool) (core.Item, bool, error) {
	if !isNew && it.CodeKey == n.CodeKey {
		return it, false, nil
	}
	other, err := p.tx.Items().GetByCode(ctx, p.scan.lib.ID, n.CodeKey)
	switch {
	case errors.Is(err, core.ErrNotFound):
		return it, isNew, nil
	case err != nil:
		return it, isNew, err
	case !isNew:
		p.scan.logger().WarnContext(ctx, "a work's file now reads as another work's code; keeping its code",
			"path", n.Path, "code", it.Code, "other", other.Path)
		n.Code, n.CodeKey = it.Code, it.CodeKey
		return it, false, nil
	case other.Virtual:
		other.Path, other.Virtual = n.Path, false
	case !p.exists(other.Path):
		other.Path = n.Path
	}
	return other, false, nil
}

// exists reports whether a file of the library still is, assuming so of
// files under another of its folders.
func (p *saver) exists(file string) bool {
	if p.rfs.s == nil || !strings.HasPrefix(file, p.rfs.base+"/") {
		return true
	}
	_, ok := p.stat(file)
	return ok
}

// adopt finds the virtual season or episode a new season folder or
// episode file is, or the season without a folder a new season folder
// is: one of the same series with the same numbers. It
// returns the other virtual episodes a multi-episode file holds too,
// which go.
func (p *saver) adopt(ctx context.Context, n Node, parent core.ID) (core.Item, bool, []core.ID, error) {
	if n.Extra != "" || n.Index == nil || (n.Kind == core.KindEpisode && n.ParentIndex == nil) ||
		(n.Kind != core.KindEpisode && n.Kind != core.KindSeason) {
		return core.Item{}, false, nil, nil
	}
	series, err := p.seriesOf(ctx, parent)
	if err != nil || series.IsZero() {
		return core.Item{}, false, nil, err
	}
	q := core.ItemQuery{ParentID: series, Kinds: []core.ItemKind{n.Kind}, OnlyVirtual: true, IncludeMissing: true}
	last := *n.Index
	if n.Kind == core.KindSeason {
		// A season folder takes over a season without one too.
		q.IndexNumber, q.OnlyVirtual, q.IncludeVirtual = n.Index, false, true
	} else {
		q.Recursive, q.ParentIndexNumber = true, n.ParentIndex
		if n.IndexEnd != nil && *n.IndexEnd > last {
			last = *n.IndexEnd
		}
	}
	page, err := p.tx.Items().Query(ctx, q)
	if err != nil {
		return core.Item{}, false, nil, err
	}
	var adopted core.Item
	var found bool
	var covered []core.ID
	for _, v := range page.Items {
		switch {
		case !v.Virtual && !folderless(v):
		case v.IndexNumber == nil || *v.IndexNumber < *n.Index || *v.IndexNumber > last:
		case !found && *v.IndexNumber == *n.Index:
			adopted, found = v, true
		default:
			covered = append(covered, v.ID)
		}
	}
	return adopted, found, covered, nil
}

// monitored tells whether a new season or episode no refresh added before
// is monitored, as Sonarr's RefreshEpisodeService.GetMonitoredStatus: a
// season as the series' new seasons are, but not the specials; an episode
// as its season, but not an episode 0 outside season 1.
func (p *saver) monitored(ctx context.Context, n Node, parent core.ID) (bool, error) {
	if n.Extra != "" || n.Index == nil || (n.Kind != core.KindSeason && n.Kind != core.KindEpisode) {
		return false, nil
	}
	seriesID, err := p.seriesOf(ctx, parent)
	if err != nil || seriesID.IsZero() {
		return false, err
	}
	seasonNumber := *n.Index
	if n.Kind == core.KindEpisode {
		if n.ParentIndex == nil {
			return false, nil
		}
		seasonNumber = *n.ParentIndex
		if *n.Index == 0 && seasonNumber != 1 {
			return false, nil
		}
		seasons, err := p.tx.Items().Query(ctx, core.ItemQuery{
			ParentID: seriesID, Kinds: []core.ItemKind{core.KindSeason}, IndexNumber: &seasonNumber,
			IncludeVirtual: true, IncludeMissing: true,
		})
		if err != nil {
			return false, err
		}
		if len(seasons.Items) > 0 {
			return seasons.Items[0].Monitored, nil
		}
	}
	if seasonNumber == 0 {
		return false, nil
	}
	series, err := p.tx.Items().Get(ctx, seriesID)
	if err != nil {
		return false, err
	}
	if p.scan.NewSeasonMonitored != nil {
		return p.scan.NewSeasonMonitored(ctx, series), nil
	}
	return series.Monitored, nil
}

// seriesOf returns the series a season or episode under parent belongs
// to, or NilID outside series.
func (p *saver) seriesOf(ctx context.Context, parent core.ID) (core.ID, error) {
	for range 2 {
		if parent.IsZero() {
			return core.NilID, nil
		}
		it, err := p.tx.Items().Get(ctx, parent)
		if errors.Is(err, core.ErrNotFound) {
			return core.NilID, nil
		}
		if err != nil {
			return core.NilID, err
		}
		switch it.Kind {
		case core.KindSeries:
			return it.ID, nil
		case core.KindSeason:
			parent = it.ParentID
		default:
			return core.NilID, nil
		}
	}
	return core.NilID, nil
}

// changedStructure reports whether a scan changed what it owns of an item.
func changedStructure(a, b core.Item) bool {
	return a.Kind != b.Kind || a.Name != b.Name || a.Extra != b.Extra || a.ParentID != b.ParentID ||
		a.Path != b.Path || a.Virtual != b.Virtual || a.CodeKey != b.CodeKey || a.Code != b.Code ||
		a.OwnerID != b.OwnerID || a.MissingSince != nil || !a.FileModified.Equal(b.FileModified) ||
		len(a.ExternalIDs) != len(b.ExternalIDs)
}

// playable kinds have media sources.
var playable = map[core.ItemKind]bool{
	core.KindMovie: true, core.KindEpisode: true, core.KindVideo: true, core.KindMusicVideo: true,
	core.KindTrack: true, core.KindAudioBook: true, core.KindJAV: true,
}

// sources returns the item's media sources when they changed, nil when
// they did not, and whether any needs probing; a JAV work's versions in
// other folders are kept, after the node's when the item's path is the
// node's. Sources whose file kept its size and modification time keep
// their probe results.
func (p *saver) sources(ctx context.Context, n Node, itemID core.ID, itemPath string, isNew bool) ([]core.MediaSource, bool, error) {
	if !playable[n.Kind] {
		return nil, false, nil
	}
	var known []core.MediaSource
	if !isNew {
		var err error
		if known, err = p.tx.MediaSources().ListForItem(ctx, itemID); err != nil {
			return nil, false, err
		}
	}
	// A JAV work's versions in other folders stay while their files are.
	var others []core.MediaSource
	dropped := false
	if n.CodeKey != "" {
		dir := path.Dir(n.Path)
		known = slices.DeleteFunc(known, func(k core.MediaSource) bool {
			if path.Dir(k.Path) == dir {
				return false
			}
			if p.exists(k.Path) {
				others = append(others, k)
			} else {
				dropped = true
			}
			return true
		})
	}
	versions := append([]Version{{Path: n.Path, Parts: n.Parts, Variant: n.Variant}}, n.Versions...)
	sources := make([]core.MediaSource, 0, len(versions))
	probe, same := false, len(known) == len(versions)
	for i, v := range versions {
		src := core.MediaSource{ID: core.NewID(), ItemID: itemID, Path: v.Path, Parts: v.Parts, Disc: core.DiscKind(n.Disc), Variant: v.Variant}
		if len(versions) > 1 {
			src.Name = versionName(n.Path, v.Path)
		}
		if st, ok := p.stat(v.Path); ok {
			src.Size, src.Modified = st.Size, st.ModTime
		}
		reused := false
		for _, k := range known {
			if k.Path == v.Path && k.Size == src.Size && k.Modified.Equal(src.Modified) && !k.ProbedAt.IsZero() {
				// A version's name changes with its siblings.
				same = same && k.Name == src.Name
				same = same && k.Variant == src.Variant
				k.Parts, k.Disc, k.Name, k.Variant = src.Parts, src.Disc, src.Name, src.Variant
				src, reused = k, true
				break
			}
		}
		if !reused {
			probe = true
		}
		// Subtitle files come and go without probing.
		subs := sidecars(p.scan.Resolver.Parser, v.Path, p.scan.subFolder.dirs(v.Path, itemID), p.sidecarFiles(ctx, itemID))
		if !sameSidecars(sidecarsOf(src.Streams), subs) {
			src.Streams = withSidecars(src.Streams, subs)
			same = false
		}
		same = same && reused && known[i].Path == v.Path
		sources = append(sources, src)
	}
	if same && !isNew && !dropped {
		return nil, false, nil
	}
	if len(others) > 0 {
		// The work's path is its first version's.
		if itemPath == n.Path {
			sources = append(sources, others...)
		} else {
			sources = append(others, sources...)
		}
	}
	return sources, probe, nil
}

// versionName labels one of a title's versions by what its file name
// adds to its folder's name, as Jellyfin does, e.g. "1080p" for
// "Movie (2020)/Movie (2020) - 1080p.mkv"; otherwise an alternate by what
// its file name adds to the primary's.
func versionName(primary, file string) string {
	base := fileNameWithoutExt(file)
	if folder := path.Base(path.Dir(file)); len(base) > len(folder) && strings.EqualFold(base[:len(folder)], folder) {
		if label := strings.TrimLeft(base[len(folder):], " -"); label != "" {
			return label
		}
	}
	if file == primary {
		return base
	}
	common := fileNameWithoutExt(primary)
	for !strings.HasPrefix(base, common) && common != "" {
		common = common[:len(common)-1]
	}
	label := strings.Trim(strings.TrimPrefix(base, common), " -_.[]")
	if label == "" {
		return base
	}
	return label
}

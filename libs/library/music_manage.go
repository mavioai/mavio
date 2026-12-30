package library

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
)

const (
	musicManagePlanTTL = 24 * time.Hour
	musicManageMaxKeep = 32
)

// TagFieldDiff represents a single tag change in a Library Management plan.
type TagFieldDiff struct {
	Field  string
	Before string
	After  string
}

// MusicManageItemDiff describes the planned changes to one track file.
type MusicManageItemDiff struct {
	ItemID   core.ID
	Path     string
	NewPath  string
	TagDiffs []TagFieldDiff
	patch    metadata.AudioTagPatch
	root     string
	rel      string
	newRel   string
}

// MusicManagePlan is a dry-run preview generated before any file is touched.
type MusicManagePlan struct {
	ID            string
	WriteTags     bool
	OrganizeFiles bool
	Diffs         []MusicManageItemDiff
	CreatedAt     time.Time
}

type musicUndoRecord struct {
	ID        string
	CreatedAt time.Time
	Entries   []musicUndoEntry
}

type musicUndoEntry struct {
	ItemID       core.ID
	Root         string
	OriginalRel  string
	CurrentRel   string
	OriginalPath string
	RevertPatch  *metadata.AudioTagPatch
}

// MusicManager implements opt-in Picard-style Library Management with strict
// dry-run preview, atomic guarded tag writing via lofty WASM, and lightweight
// tag-snapshot undo compatible with both local and rclone storages.
type MusicManager struct {
	Store    core.Store
	Storages *Storages

	mu    sync.Mutex
	plans map[string]*MusicManagePlan
	undos map[string]*musicUndoRecord
}

// NewMusicManager creates a MusicManager backed by store.
func NewMusicManager(store core.Store) *MusicManager {
	return &MusicManager{
		Store: store,
		plans: map[string]*MusicManagePlan{},
		undos: map[string]*musicUndoRecord{},
	}
}

// Preview computes exact tag and path diffs for itemIDs without modifying disk.
func (m *MusicManager) Preview(ctx context.Context, itemIDs []core.ID, writeTags, organizeFiles bool) (*MusicManagePlan, error) {
	if len(itemIDs) == 0 {
		return nil, fmt.Errorf("%w: no items specified", core.ErrInvalid)
	}
	plan := &MusicManagePlan{
		ID:            core.NewID().String(),
		WriteTags:     writeTags,
		OrganizeFiles: organizeFiles,
		CreatedAt:     time.Now().UTC(),
	}
	libsCache := map[core.ID]core.Library{}
	usedTargets := map[string]bool{}

	for _, id := range itemIDs {
		it, err := m.Store.Items().Get(ctx, id)
		if err != nil {
			return nil, err
		}
		isMV := it.Kind == core.KindMusicVideo
		if (it.Kind != core.KindTrack && !isMV) || it.Path == "" || strings.Contains(it.Path, "#track=") {
			continue
		}
		lib, ok := libsCache[it.LibraryID]
		if !ok {
			lib, err = m.Store.Libraries().Get(ctx, it.LibraryID)
			if err != nil {
				return nil, err
			}
			libsCache[it.LibraryID] = lib
		}
		root, rel, ok := libraryRoot(lib, it.Path)
		if !ok {
			continue
		}
		diff := MusicManageItemDiff{
			ItemID: it.ID,
			Path:   it.Path,
			root:   root,
			rel:    rel,
		}
		// Video containers (.mkv/.m2ts/.ts/.mp4) are never rewritten with
		// audio tagwasm; Music Videos support dry-run folder/filename
		// organization and sidecar .nfo maintenance only.
		if writeTags && !isMV {
			raw, readErr := m.readFileBytes(ctx, root, rel)
			if readErr != nil {
				return nil, fmt.Errorf("read %q: %w", it.Path, readErr)
			}
			curTags, err := metadata.ReadAudioTags(ctx, path.Base(rel), raw)
			if err != nil {
				return nil, err
			}
			patch, tagDiffs := buildTagPatch(curTags, it)
			diff.patch = patch
			diff.TagDiffs = tagDiffs
		}
		if organizeFiles {
			newRel := organizedMusicRelPath(it, path.Ext(rel))
			if newRel != "" && newRel != rel {
				newRel = m.dedupeTargetRel(ctx, root, rel, newRel, usedTargets)
				if newRel != rel {
					diff.newRel = newRel
					diff.NewPath = path.Join(root, newRel)
				}
			}
		}
		targetKey := strings.ToLower(root + "|" + cmpOrString(diff.newRel, rel))
		usedTargets[targetKey] = true
		if len(diff.TagDiffs) > 0 || diff.NewPath != "" {
			plan.Diffs = append(plan.Diffs, diff)
		}
	}

	m.mu.Lock()
	m.pruneLocked(time.Now().UTC())
	m.plans[plan.ID] = plan
	m.mu.Unlock()
	return plan, nil
}

// Apply executes a previously previewed plan atomically and records a
// lightweight tag-snapshot undo ID (never keeping full audio bytes in memory).
func (m *MusicManager) Apply(ctx context.Context, planID string) (undoID string, updated int, err error) {
	m.mu.Lock()
	m.pruneLocked(time.Now().UTC())
	plan, ok := m.plans[planID]
	if ok {
		delete(m.plans, planID)
	}
	m.mu.Unlock()
	if !ok {
		return "", 0, fmt.Errorf("plan %s: %w", planID, core.ErrNotFound)
	}

	undo := &musicUndoRecord{
		ID:        core.NewID().String(),
		CreatedAt: time.Now().UTC(),
	}

	savePartialUndo := func() string {
		if len(undo.Entries) == 0 {
			return ""
		}
		m.mu.Lock()
		m.pruneLocked(time.Now().UTC())
		m.undos[undo.ID] = undo
		m.mu.Unlock()
		return undo.ID
	}

	for _, d := range plan.Diffs {
		origBytes, err := m.readFileBytes(ctx, d.root, d.rel)
		if err != nil {
			return savePartialUndo(), updated, fmt.Errorf("read original %q: %w", d.Path, err)
		}

		var revertPatch *metadata.AudioTagPatch
		curRel := d.rel
		outBytes := origBytes
		if plan.WriteTags && len(d.TagDiffs) > 0 {
			if curTags, terr := metadata.ReadAudioTags(ctx, path.Base(d.rel), origBytes); terr == nil && curTags != nil {
				rp := revertTagPatch(curTags, d.patch)
				revertPatch = &rp
			}
			outBytes, err = metadata.WriteAudioTags(ctx, path.Base(d.rel), origBytes, d.patch)
			if err != nil {
				return savePartialUndo(), updated, fmt.Errorf("write tags %q: %w", d.Path, err)
			}
		}

		targetRel := d.rel
		if plan.OrganizeFiles && d.newRel != "" {
			targetRel = d.newRel
		}

		if err := m.replaceOrMoveFile(ctx, d.root, d.rel, targetRel, outBytes); err != nil {
			return savePartialUndo(), updated, fmt.Errorf("atomic write %q: %w", targetRel, err)
		}
		if targetRel != d.rel {
			m.moveSidecarLyrics(ctx, d.root, d.rel, targetRel)
			curRel = targetRel
			// Update item & media source path in store.
			if it, err := m.Store.Items().Get(ctx, d.ItemID); err == nil {
				it.Path = d.NewPath
				_ = m.Store.Items().Upsert(ctx, it)
				if srcs, err := m.Store.MediaSources().ListForItem(ctx, d.ItemID); err == nil && len(srcs) > 0 {
					srcs[0].Path = d.NewPath
					_ = m.Store.MediaSources().Replace(ctx, d.ItemID, srcs)
				}
			}
		}

		undo.Entries = append(undo.Entries, musicUndoEntry{
			ItemID:       d.ItemID,
			Root:         d.root,
			OriginalRel:  d.rel,
			CurrentRel:   curRel,
			OriginalPath: d.Path,
			RevertPatch:  revertPatch,
		})
		updated++
	}

	return savePartialUndo(), updated, nil
}

// Undo restores tags and file paths modified by an earlier Apply call using
// lightweight metadata snapshots (supporting both local and rclone storages).
func (m *MusicManager) Undo(ctx context.Context, undoID string) (int, error) {
	m.mu.Lock()
	m.pruneLocked(time.Now().UTC())
	rec, ok := m.undos[undoID]
	if ok {
		delete(m.undos, undoID)
	}
	m.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("undo %s: %w", undoID, core.ErrNotFound)
	}
	restored := 0
	for _, e := range rec.Entries {
		curBytes, err := m.readFileBytes(ctx, e.Root, e.CurrentRel)
		if err != nil {
			return restored, err
		}
		outBytes := curBytes
		if e.RevertPatch != nil {
			if reverted, werr := metadata.WriteAudioTags(ctx, path.Base(e.CurrentRel), curBytes, *e.RevertPatch); werr == nil {
				outBytes = reverted
			}
		}
		if err := m.replaceOrMoveFile(ctx, e.Root, e.CurrentRel, e.OriginalRel, outBytes); err != nil {
			return restored, err
		}
		if e.CurrentRel != e.OriginalRel {
			m.moveSidecarLyrics(ctx, e.Root, e.CurrentRel, e.OriginalRel)
			if it, err := m.Store.Items().Get(ctx, e.ItemID); err == nil {
				it.Path = e.OriginalPath
				_ = m.Store.Items().Upsert(ctx, it)
				if srcs, err := m.Store.MediaSources().ListForItem(ctx, e.ItemID); err == nil && len(srcs) > 0 {
					srcs[0].Path = e.OriginalPath
					_ = m.Store.MediaSources().Replace(ctx, e.ItemID, srcs)
				}
			}
		}
		restored++
	}
	return restored, nil
}

func (m *MusicManager) pruneLocked(now time.Time) {
	for id, pl := range m.plans {
		if now.Sub(pl.CreatedAt) > musicManagePlanTTL {
			delete(m.plans, id)
		}
	}
	for id, u := range m.undos {
		if now.Sub(u.CreatedAt) > musicManagePlanTTL {
			delete(m.undos, id)
		}
	}
	for len(m.plans) > musicManageMaxKeep {
		var oldestID string
		var oldest time.Time
		for id, pl := range m.plans {
			if oldestID == "" || pl.CreatedAt.Before(oldest) {
				oldestID, oldest = id, pl.CreatedAt
			}
		}
		delete(m.plans, oldestID)
	}
	for len(m.undos) > musicManageMaxKeep {
		var oldestID string
		var oldest time.Time
		for id, u := range m.undos {
			if oldestID == "" || u.CreatedAt.Before(oldest) {
				oldestID, oldest = id, u.CreatedAt
			}
		}
		delete(m.undos, oldestID)
	}
}

func (m *MusicManager) readFileBytes(ctx context.Context, root, rel string) ([]byte, error) {
	if m.Storages != nil {
		st, err := m.Storages.Open(ctx, root)
		if err != nil {
			return nil, err
		}
		defer st.Close()
		rc, err := st.Open(ctx, rel)
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}
	osRoot, err := os.OpenRoot(filepath.FromSlash(root))
	if err != nil {
		return nil, fmt.Errorf("open library root %q: %w", root, err)
	}
	defer osRoot.Close()
	return osRoot.ReadFile(filepath.FromSlash(rel))
}

func (m *MusicManager) writeFileBytes(ctx context.Context, root, rel string, data []byte) error {
	if m.Storages != nil {
		st, err := m.Storages.Open(ctx, root)
		if err != nil {
			return err
		}
		defer st.Close()
		if dir := path.Dir(rel); dir != "." && dir != "" {
			if err := st.MkdirAll(ctx, dir); err != nil {
				return err
			}
		}
		return st.WriteFile(ctx, rel, data)
	}
	osRoot, err := os.OpenRoot(filepath.FromSlash(root))
	if err != nil {
		return err
	}
	defer osRoot.Close()
	return writeAtomicInRoot(osRoot, rel, data)
}

func cmpOrString(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// dedupeTargetRel avoids overwriting another file in the same batch or on disk
// when two tracks without track numbers share the same sanitized filename.
func (m *MusicManager) dedupeTargetRel(ctx context.Context, root, origRel, targetRel string, used map[string]bool) string {
	ext := path.Ext(targetRel)
	base := strings.TrimSuffix(targetRel, ext)
	cand := targetRel
	for n := 2; ; n++ {
		key := strings.ToLower(root + "|" + cand)
		isSelf := strings.EqualFold(cand, origRel)
		if !used[key] && (isSelf || !m.fileExists(ctx, root, cand)) {
			return cand
		}
		cand = fmt.Sprintf("%s (%d)%s", base, n, ext)
		if n > 999 {
			return cand
		}
	}
}

func (m *MusicManager) fileExists(ctx context.Context, root, rel string) bool {
	if m.Storages != nil {
		st, err := m.Storages.Open(ctx, root)
		if err != nil {
			return false
		}
		defer st.Close()
		_, err = st.Stat(ctx, rel)
		return err == nil
	}
	osRoot, err := os.OpenRoot(filepath.FromSlash(root))
	if err != nil {
		return false
	}
	defer osRoot.Close()
	_, err = osRoot.Stat(filepath.FromSlash(rel))
	return err == nil
}

// replaceOrMoveFile writes data to targetRel safely without deleting the file
// when oldRel and targetRel differ only by case on case-insensitive filesystems
// (macOS APFS/HFS+, Windows NTFS).
func (m *MusicManager) replaceOrMoveFile(ctx context.Context, root, oldRel, targetRel string, data []byte) error {
	if targetRel == oldRel {
		return m.writeFileBytes(ctx, root, targetRel, data)
	}
	if m.Storages != nil {
		if strings.EqualFold(oldRel, targetRel) {
			tmpRel := targetRel + ".mavio-case-" + core.NewID().String()[:8]
			if err := m.writeFileBytes(ctx, root, tmpRel, data); err != nil {
				return err
			}
			_ = m.removeFile(ctx, root, oldRel)
			if err := m.writeFileBytes(ctx, root, targetRel, data); err != nil {
				return err
			}
			_ = m.removeFile(ctx, root, tmpRel)
			return nil
		}
		if err := m.writeFileBytes(ctx, root, targetRel, data); err != nil {
			return err
		}
		_ = m.removeFile(ctx, root, oldRel)
		return nil
	}

	osRoot, err := os.OpenRoot(filepath.FromSlash(root))
	if err != nil {
		return err
	}
	defer osRoot.Close()

	samePhysical := false
	if oldInfo, oerr := osRoot.Stat(filepath.FromSlash(oldRel)); oerr == nil {
		if newInfo, nerr := osRoot.Stat(filepath.FromSlash(targetRel)); nerr == nil && os.SameFile(oldInfo, newInfo) {
			samePhysical = true
		}
	}

	if samePhysical {
		dir := path.Dir(targetRel)
		if dir != "." && dir != "" {
			if err := osRoot.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
				return err
			}
		}
		tmpNew := targetRel + ".mavio-new-" + core.NewID().String()[:8]
		if err := writeAtomicInRoot(osRoot, tmpNew, data); err != nil {
			return err
		}
		tmpOld := oldRel + ".mavio-old-" + core.NewID().String()[:8]
		if err := osRoot.Rename(filepath.FromSlash(oldRel), filepath.FromSlash(tmpOld)); err != nil {
			_ = osRoot.Remove(filepath.FromSlash(tmpNew))
			return err
		}
		if err := osRoot.Rename(filepath.FromSlash(tmpNew), filepath.FromSlash(targetRel)); err != nil {
			_ = osRoot.Rename(filepath.FromSlash(tmpOld), filepath.FromSlash(oldRel))
			_ = osRoot.Remove(filepath.FromSlash(tmpNew))
			return err
		}
		_ = osRoot.Remove(filepath.FromSlash(tmpOld))
		return nil
	}

	if err := writeAtomicInRoot(osRoot, targetRel, data); err != nil {
		return err
	}
	if oldInfo, oerr := osRoot.Stat(filepath.FromSlash(oldRel)); oerr == nil {
		if newInfo, nerr := osRoot.Stat(filepath.FromSlash(targetRel)); nerr == nil && os.SameFile(oldInfo, newInfo) {
			return nil
		}
	}
	_ = osRoot.Remove(filepath.FromSlash(oldRel))
	return nil
}

// moveSidecarLyrics keeps companion sidecar lyric files alongside an organized
// audio track when it is moved or renamed.
func (m *MusicManager) moveSidecarLyrics(ctx context.Context, root, oldRel, targetRel string) {
	oldStem := LyricStem(oldRel)
	newStem := LyricStem(targetRel)
	if oldStem == newStem {
		return
	}
	for _, ext := range append(slices.Clone(metadata.LyricExtensions), ".nfo") {
		src := oldStem + ext
		dst := newStem + ext
		raw, err := m.readFileBytes(ctx, root, src)
		if err != nil || len(raw) == 0 {
			continue
		}
		_ = m.replaceOrMoveFile(ctx, root, src, dst, raw)
	}
}

func (m *MusicManager) removeFile(ctx context.Context, root, rel string) error {
	if m.Storages != nil {
		st, err := m.Storages.Open(ctx, root)
		if err != nil {
			return err
		}
		defer st.Close()
		return st.Remove(ctx, rel)
	}
	osRoot, err := os.OpenRoot(filepath.FromSlash(root))
	if err != nil {
		return err
	}
	defer osRoot.Close()
	return osRoot.Remove(filepath.FromSlash(rel))
}

func revertTagPatch(orig *metadata.AudioTags, applied metadata.AudioTagPatch) metadata.AudioTagPatch {
	var rev metadata.AudioTagPatch
	if applied.Title != nil {
		v := orig.Title
		rev.Title = &v
	}
	if applied.Artist != nil {
		v := orig.Artist
		rev.Artist = &v
	}
	if applied.Album != nil {
		v := orig.Album
		rev.Album = &v
	}
	if applied.AlbumArtist != nil {
		v := orig.AlbumArtist
		rev.AlbumArtist = &v
	}
	if applied.Genre != nil {
		v := ""
		if len(orig.Genres) > 0 {
			v = orig.Genres[0]
		}
		rev.Genre = &v
	}
	if applied.TrackNumber != nil {
		v := uint32(max(orig.TrackNumber, 0))
		rev.TrackNumber = &v
	}
	if applied.DiscNumber != nil {
		v := uint32(max(orig.DiscNumber, 0))
		rev.DiscNumber = &v
	}
	if applied.Year != nil {
		v := uint32(max(orig.Year, 0))
		rev.Year = &v
	}
	if applied.ISRC != nil {
		v := orig.ISRC
		rev.ISRC = &v
	}
	if applied.CatalogNumber != nil {
		v := orig.CatalogNumber
		rev.CatalogNumber = &v
	}
	if applied.DiscSubtitle != nil {
		v := orig.DiscSubtitle
		rev.DiscSubtitle = &v
	}
	if applied.ReleaseType != nil {
		v := orig.ReleaseType
		rev.ReleaseType = &v
	}
	if applied.MusicBrainzTrackID != nil {
		v := orig.MusicBrainzTrackID
		rev.MusicBrainzTrackID = &v
	}
	if applied.MusicBrainzAlbumID != nil {
		v := orig.MusicBrainzAlbumID
		rev.MusicBrainzAlbumID = &v
	}
	return rev
}

func writeAtomicInRoot(root *os.Root, rel string, data []byte) error {
	dir := path.Dir(rel)
	if dir != "." && dir != "" {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			return err
		}
	}
	tmp := rel + ".mavio-tmp-" + core.NewID().String()[:8]
	f, err := root.OpenFile(filepath.FromSlash(tmp), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = root.Remove(filepath.FromSlash(tmp))
		return err
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(filepath.FromSlash(tmp))
		return err
	}
	return root.Rename(filepath.FromSlash(tmp), filepath.FromSlash(rel))
}

func buildTagPatch(cur *metadata.AudioTags, it core.Item) (metadata.AudioTagPatch, []TagFieldDiff) {
	var patch metadata.AudioTagPatch
	var diffs []TagFieldDiff
	cmpStr := func(field, before, after string, assign func(*string)) {
		if after != "" && before != after {
			v := after
			assign(&v)
			diffs = append(diffs, TagFieldDiff{Field: field, Before: before, After: after})
		}
	}
	cmpStr("title", cur.Title, it.Name, func(p *string) { patch.Title = p })
	if len(it.Artists) > 0 {
		cmpStr("artist", cur.Artist, it.Artists[0], func(p *string) { patch.Artist = p })
	}
	if len(it.AlbumArtists) > 0 {
		cmpStr("album_artist", cur.AlbumArtist, it.AlbumArtists[0], func(p *string) { patch.AlbumArtist = p })
	}
	cmpStr("album", cur.Album, it.Album, func(p *string) { patch.Album = p })
	if len(it.Genres) > 0 {
		beforeG := ""
		if len(cur.Genres) > 0 {
			beforeG = cur.Genres[0]
		}
		cmpStr("genre", beforeG, it.Genres[0], func(p *string) { patch.Genre = p })
	}
	if it.IndexNumber != nil && *it.IndexNumber > 0 && cur.TrackNumber != *it.IndexNumber {
		v := uint32(*it.IndexNumber)
		patch.TrackNumber = &v
		diffs = append(diffs, TagFieldDiff{Field: "track_number", Before: strconv.Itoa(cur.TrackNumber), After: strconv.Itoa(*it.IndexNumber)})
	}
	if it.ParentIndexNumber != nil && *it.ParentIndexNumber > 0 && cur.DiscNumber != *it.ParentIndexNumber {
		v := uint32(*it.ParentIndexNumber)
		patch.DiscNumber = &v
		diffs = append(diffs, TagFieldDiff{Field: "disc_number", Before: strconv.Itoa(cur.DiscNumber), After: strconv.Itoa(*it.ParentIndexNumber)})
	}
	if it.ProductionYear > 0 && cur.Year != it.ProductionYear {
		v := uint32(it.ProductionYear)
		patch.Year = &v
		diffs = append(diffs, TagFieldDiff{Field: "year", Before: strconv.Itoa(cur.Year), After: strconv.Itoa(it.ProductionYear)})
	}
	cmpStr("isrc", cur.ISRC, it.ISRC, func(p *string) { patch.ISRC = p })
	cmpStr("catalog_number", cur.CatalogNumber, it.CatalogNumber, func(p *string) { patch.CatalogNumber = p })
	cmpStr("disc_subtitle", cur.DiscSubtitle, it.DiscSubtitle, func(p *string) { patch.DiscSubtitle = p })
	cmpStr("release_type", cur.ReleaseType, it.ReleaseType, func(p *string) { patch.ReleaseType = p })
	if mb := it.ExternalIDs[core.ProviderMusicBrainzTrack]; mb != "" {
		cmpStr("musicbrainz_track_id", cur.MusicBrainzTrackID, mb, func(p *string) { patch.MusicBrainzTrackID = p })
	}
	if mb := it.ExternalIDs[core.ProviderMusicBrainzAlbum]; mb != "" {
		cmpStr("musicbrainz_album_id", cur.MusicBrainzAlbumID, mb, func(p *string) { patch.MusicBrainzAlbumID = p })
	}
	return patch, diffs
}

func organizedMusicRelPath(it core.Item, ext string) string {
	artist := "Unknown Artist"
	if len(it.AlbumArtists) > 0 && it.AlbumArtists[0] != "" {
		artist = it.AlbumArtists[0]
	} else if len(it.Artists) > 0 && it.Artists[0] != "" {
		artist = it.Artists[0]
	}
	title := sanitizePathPart(it.Name)
	if title == "" {
		if it.Kind == core.KindMusicVideo {
			title = "Music Video"
		} else {
			title = "Track"
		}
	}
	if it.Kind == core.KindMusicVideo {
		fileName := title
		if it.ProductionYear > 0 {
			fileName = fmt.Sprintf("%s (%d)", fileName, it.ProductionYear)
		}
		return path.Join(sanitizePathPart(artist), fileName+ext)
	}
	album := it.Album
	if album == "" {
		album = "Unknown Album"
	}
	albumDir := sanitizePathPart(album)
	if it.ProductionYear > 0 {
		albumDir = fmt.Sprintf("%s (%d)", albumDir, it.ProductionYear)
	}
	trackPrefix := ""
	if it.ParentIndexNumber != nil && *it.ParentIndexNumber > 1 {
		trackPrefix = fmt.Sprintf("%d-", *it.ParentIndexNumber)
	}
	if it.IndexNumber != nil && *it.IndexNumber > 0 {
		trackPrefix += fmt.Sprintf("%02d - ", *it.IndexNumber)
	}
	return path.Join(sanitizePathPart(artist), albumDir, trackPrefix+title+ext)
}

func sanitizePathPart(s string) string {
	r := strings.NewReplacer("/", "-", "\\", "-", ":", " -", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "-")
	return strings.TrimSpace(r.Replace(s))
}

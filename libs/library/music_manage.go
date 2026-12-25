package library

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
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
	ItemID        core.ID
	Root          string
	OriginalRel   string
	CurrentRel    string
	OriginalPath  string
	OriginalBytes []byte
}

// MusicManager implements opt-in Picard-style Library Management with strict
// dry-run preview, atomic guarded tag writing via lofty WASM, and full undo.
type MusicManager struct {
	Store core.Store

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

	for _, id := range itemIDs {
		it, err := m.Store.Items().Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if it.Kind != core.KindTrack || it.Path == "" || strings.Contains(it.Path, "#track=") {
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
		if writeTags {
			osRoot, err := os.OpenRoot(filepath.FromSlash(root))
			if err != nil {
				return nil, fmt.Errorf("open library root %q: %w", root, err)
			}
			raw, readErr := osRoot.ReadFile(filepath.FromSlash(rel))
			_ = osRoot.Close()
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
				diff.newRel = newRel
				diff.NewPath = path.Join(root, newRel)
			}
		}
		if len(diff.TagDiffs) > 0 || diff.NewPath != "" {
			plan.Diffs = append(plan.Diffs, diff)
		}
	}

	m.mu.Lock()
	m.plans[plan.ID] = plan
	m.mu.Unlock()
	return plan, nil
}

// Apply executes a previously previewed plan atomically and records an undo ID.
func (m *MusicManager) Apply(ctx context.Context, planID string) (undoID string, updated int, err error) {
	m.mu.Lock()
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

	for _, d := range plan.Diffs {
		osRoot, err := os.OpenRoot(filepath.FromSlash(d.root))
		if err != nil {
			return "", updated, fmt.Errorf("open root %q: %w", d.root, err)
		}
		origBytes, err := osRoot.ReadFile(filepath.FromSlash(d.rel))
		if err != nil {
			_ = osRoot.Close()
			return "", updated, fmt.Errorf("read original %q: %w", d.Path, err)
		}

		curRel := d.rel
		outBytes := origBytes
		if plan.WriteTags && len(d.TagDiffs) > 0 {
			outBytes, err = metadata.WriteAudioTags(ctx, path.Base(d.rel), origBytes, d.patch)
			if err != nil {
				_ = osRoot.Close()
				return "", updated, fmt.Errorf("write tags %q: %w", d.Path, err)
			}
		}

		targetRel := d.rel
		if plan.OrganizeFiles && d.newRel != "" {
			targetRel = d.newRel
		}

		if err := writeAtomicInRoot(osRoot, targetRel, outBytes); err != nil {
			_ = osRoot.Close()
			return "", updated, fmt.Errorf("atomic write %q: %w", targetRel, err)
		}
		if targetRel != d.rel {
			_ = osRoot.Remove(filepath.FromSlash(d.rel))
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
		_ = osRoot.Close()

		undo.Entries = append(undo.Entries, musicUndoEntry{
			ItemID:        d.ItemID,
			Root:          d.root,
			OriginalRel:   d.rel,
			CurrentRel:    curRel,
			OriginalPath:  d.Path,
			OriginalBytes: origBytes,
		})
		updated++
	}

	m.mu.Lock()
	m.undos[undo.ID] = undo
	m.mu.Unlock()
	return undo.ID, updated, nil
}

// Undo restores files and DB paths modified by an earlier Apply call.
func (m *MusicManager) Undo(ctx context.Context, undoID string) (int, error) {
	m.mu.Lock()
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
		osRoot, err := os.OpenRoot(filepath.FromSlash(e.Root))
		if err != nil {
			return restored, err
		}
		if err := writeAtomicInRoot(osRoot, e.OriginalRel, e.OriginalBytes); err != nil {
			_ = osRoot.Close()
			return restored, err
		}
		if e.CurrentRel != e.OriginalRel {
			_ = osRoot.Remove(filepath.FromSlash(e.CurrentRel))
			if it, err := m.Store.Items().Get(ctx, e.ItemID); err == nil {
				it.Path = e.OriginalPath
				_ = m.Store.Items().Upsert(ctx, it)
				if srcs, err := m.Store.MediaSources().ListForItem(ctx, e.ItemID); err == nil && len(srcs) > 0 {
					srcs[0].Path = e.OriginalPath
					_ = m.Store.MediaSources().Replace(ctx, e.ItemID, srcs)
				}
			}
		}
		_ = osRoot.Close()
		restored++
	}
	return restored, nil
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
	title := sanitizePathPart(it.Name)
	if title == "" {
		title = "Track"
	}
	return path.Join(sanitizePathPart(artist), albumDir, trackPrefix+title+ext)
}

func sanitizePathPart(s string) string {
	r := strings.NewReplacer("/", "-", "\\", "-", ":", " -", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "-")
	return strings.TrimSpace(r.Replace(s))
}

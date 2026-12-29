package library

import (
	"context"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
)

// enrichProbedTrack enriches a freshly probed KindTrack item using embedded
// lofty WASM tags (ReplayGain, MBIDs, AcoustID, ISRC, DiscSubtitle, etc.) and
// extracts embedded front cover artwork when the track/album has no cover yet.
func (j *Jobs) enrichProbedTrack(ctx context.Context, tx core.Store, lib core.Library, it *core.Item) {
	if j == nil || j.Storages == nil || it == nil || it.Path == "" {
		return
	}
	// Strip virtual fragment (#track=NN) when opening the underlying audio file.
	isCue := strings.Contains(it.Path, "#track=")
	physPath := it.Path
	if idx := strings.Index(physPath, "#"); idx > 0 {
		physPath = physPath[:idx]
	}
	root, relPath, ok := RootOf(lib.Paths, physPath)
	if !ok {
		return
	}
	st, err := j.Storages.Open(ctx, root)
	if err != nil {
		return
	}
	defer st.Close()

	storageClass := core.StorageLocal
	if core.IsRemotePath(root) {
		storageClass = core.StorageCloud
	}
	if isCue {
		// For CUE virtual tracks, preserve track-specific Title, Artists,
		// IndexNumber, and Runtime parsed from the .cue sheet; only fill
		// missing album-level tags from the underlying monolithic file.
		origName, origArtists, origIdx, origRuntime := it.Name, it.Artists, it.IndexNumber, it.Runtime
		_, _ = EnrichTrackFromAudioTags(ctx, st, relPath, storageClass, it)
		if origName != "" {
			it.Name = origName
		}
		if len(origArtists) > 0 {
			it.Artists = origArtists
		}
		if origIdx != nil {
			it.IndexNumber = origIdx
		}
		if origRuntime > 0 {
			it.Runtime = origRuntime
		}
	} else {
		_, _ = EnrichTrackFromAudioTags(ctx, st, relPath, storageClass, it)
	}

	// Extract embedded front cover into the track/album folder if no local
	// Primary image exists yet (local storage only to avoid extra cloud writes).
	if storageClass != core.StorageLocal {
		return
	}
	ownerID := it.ID
	if !it.ParentID.IsZero() {
		ownerID = it.ParentID
	}
	// Serialize cover extraction per ownerID so concurrent track probes in the
	// same album never race writing cover.jpg or replacing tx.Images().
	j.coverMu.Lock()
	defer j.coverMu.Unlock()

	if existing, ierr := tx.Images().ListForOwner(ctx, ownerID); ierr == nil {
		for _, img := range existing {
			if img.Kind == core.ImagePrimary {
				return
			}
		}
	}
	rc, err := st.Open(ctx, relPath)
	if err != nil {
		return
	}
	headBytes, rerr := io.ReadAll(io.LimitReader(rc, 16*1024*1024))
	_ = rc.Close()
	if rerr != nil || len(headBytes) == 0 {
		return
	}
	pic, mime, found, err := metadata.ExtractAudioCover(ctx, path.Base(relPath), headBytes)
	if err != nil || !found || len(pic) < 256 {
		return
	}
	ext := ".jpg"
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	}
	coverRel := path.Join(path.Dir(relPath), "cover"+ext)
	if strings.EqualFold(path.Base(path.Dir(relPath)), "_Singles") {
		coverRel = strings.TrimSuffix(relPath, path.Ext(relPath)) + ext
		ownerID = it.ID
	}
	if _, serr := st.Stat(ctx, coverRel); serr != nil {
		if werr := st.WriteFile(ctx, coverRel, pic); werr != nil {
			return
		}
	}
	fullCover := strings.TrimRight(root, "/") + "/" + strings.TrimLeft(coverRel, "/")
	img := core.Image{
		ID:      core.NewID(),
		OwnerID: ownerID,
		Kind:    core.ImagePrimary,
		Path:    fullCover,
	}
	existing, _ := tx.Images().ListForOwner(ctx, ownerID)
	_ = tx.Images().Replace(ctx, ownerID, append(existing, img))
}

// EnrichTrackFromAudioTags reads embedded audio tags from relPath inside st
// using the lofty WASM reader, respecting storageClass (512 KiB header read on
// network/cloud storage, full read on local storage), and merges parsed tags
// into it.
func EnrichTrackFromAudioTags(ctx context.Context, st core.Storage, relPath string, storageClass core.StorageClass, it *core.Item) (*metadata.AudioTags, error) {
	if st == nil || it == nil {
		return nil, nil
	}
	rc, err := st.Open(ctx, relPath)
	if err != nil {
		return nil, fmt.Errorf("open audio for tags %q: %w", relPath, err)
	}
	defer rc.Close()

	maxBytes := int64(512 * 1024)
	if storageClass == core.StorageLocal || storageClass == "" {
		maxBytes = 16 * 1024 * 1024
	}
	tags, err := metadata.ReadAudioTagsHeader(ctx, path.Base(relPath), rc, maxBytes)
	if err != nil {
		return nil, err
	}
	ApplyAudioTagsToItem(tags, it)
	return tags, nil
}

// ApplyAudioTagsToItem populates music fields of it from parsed AudioTags.
func ApplyAudioTagsToItem(tags *metadata.AudioTags, it *core.Item) {
	if tags == nil || it == nil {
		return
	}
	if tags.Title != "" {
		it.Name = tags.Title
	}
	if len(tags.Artists) > 0 {
		it.Artists = append([]string(nil), tags.Artists...)
	} else if tags.Artist != "" {
		it.Artists = []string{tags.Artist}
	}
	if len(tags.AlbumArtists) > 0 {
		it.AlbumArtists = append([]string(nil), tags.AlbumArtists...)
	} else if tags.AlbumArtist != "" {
		it.AlbumArtists = []string{tags.AlbumArtist}
	}
	if tags.Album != "" {
		it.Album = tags.Album
	}
	if tags.TrackNumber > 0 {
		n := tags.TrackNumber
		it.IndexNumber = &n
	}
	if tags.DiscNumber > 0 {
		d := tags.DiscNumber
		it.ParentIndexNumber = &d
	}
	if tags.DiscSubtitle != "" {
		it.DiscSubtitle = tags.DiscSubtitle
	}
	if tags.Year > 0 {
		it.ProductionYear = tags.Year
	}
	if len(tags.Genres) > 0 {
		it.Genres = append([]string(nil), tags.Genres...)
	}
	if tags.ISRC != "" {
		it.ISRC = tags.ISRC
	}
	if tags.CatalogNumber != "" {
		it.CatalogNumber = tags.CatalogNumber
	}
	if tags.ReleaseType != "" {
		it.ReleaseType = strings.ToLower(tags.ReleaseType)
	}
	if tags.DurationMS > 0 && it.Runtime == 0 {
		it.Runtime = time.Duration(tags.DurationMS) * time.Millisecond
	}
	if tags.AcoustIDFingerprint != "" && it.AudioFingerprint == "" {
		it.AudioFingerprint = tags.AcoustIDFingerprint
	}
	if tags.ReplayGainTrackGain != nil && it.Loudness == nil {
		// ReplayGain target is -18 LUFS; loudness = -18 - track_gain.
		lufs := core.NormalizationTarget - *tags.ReplayGainTrackGain
		it.Loudness = &lufs
	}
	if it.ExternalIDs == nil {
		it.ExternalIDs = map[core.Provider]string{}
	}
	setID := func(p core.Provider, v string) {
		if v != "" {
			it.ExternalIDs[p] = v
		}
	}
	setID(core.ProviderISRC, tags.ISRC)
	setID(core.ProviderAcoustID, tags.AcoustID)
	setID(core.ProviderMusicBrainzTrack, tags.MusicBrainzTrackID)
	setID(core.ProviderMusicBrainzAlbum, tags.MusicBrainzAlbumID)
	setID(core.ProviderMusicBrainzArtist, tags.MusicBrainzArtistID)
	setID(core.ProviderMusicBrainzAlbumArtist, tags.MusicBrainzAlbumArtistID)
	setID(core.ProviderMusicBrainzReleaseGroup, tags.MusicBrainzReleaseGroup)
}

// CueVirtualTrack pairs a virtual track item with its sliced MediaSource.
type CueVirtualTrack struct {
	Item   core.Item
	Source core.MediaSource
}

// ExpandCueSheet parses a .cue sheet and builds virtual track items + time-sliced
// MediaSources for each track in a single-file album image.
func ExpandCueSheet(cueData []byte, dirPath string, libraryID, albumID core.ID, fileDuration time.Duration, fileSize int64, fileMod time.Time) (*metadata.CueSheet, []CueVirtualTrack, error) {
	sheet, err := metadata.ParseCue(cueData)
	if err != nil {
		return nil, nil, err
	}
	out := make([]CueVirtualTrack, 0, len(sheet.Tracks))
	for i, tr := range sheet.Tracks {
		num := tr.Number
		var disc *int
		if sheet.DiscNumber > 0 {
			d := sheet.DiscNumber
			disc = &d
		}
		audioPath := path.Join(dirPath, tr.File)
		virtualPath := fmt.Sprintf("%s#track=%02d", audioPath, tr.Number)
		dur := sheet.TrackDuration(i, fileDuration)
		id := core.NewID()
		it := core.Item{
			ID:                id,
			LibraryID:         libraryID,
			ParentID:          albumID,
			Kind:              core.KindTrack,
			Name:              tr.Title,
			Path:              virtualPath,
			IndexNumber:       &num,
			ParentIndexNumber: disc,
			Album:             sheet.Title,
			CatalogNumber:     sheet.Catalog,
			ISRC:              tr.ISRC,
			Runtime:           dur,
			DateAdded:         time.Now().UTC(),
			FileModified:      fileMod,
		}
		if tr.Performer != "" {
			it.Artists = []string{tr.Performer}
		}
		if sheet.Performer != "" {
			it.AlbumArtists = []string{sheet.Performer}
		}
		if sheet.Genre != "" {
			it.Genres = []string{sheet.Genre}
		}
		if len(sheet.Date) >= 4 {
			var y int
			if _, err := fmt.Sscanf(sheet.Date[:4], "%d", &y); err == nil && y > 1900 && y < 2200 {
				it.ProductionYear = y
			}
		}
		if tr.ISRC != "" {
			it.ExternalIDs = map[core.Provider]string{core.ProviderISRC: tr.ISRC}
		}
		src := core.MediaSource{
			ID:        core.NewID(),
			ItemID:    id,
			Path:      audioPath,
			Container: strings.TrimPrefix(strings.ToLower(path.Ext(tr.File)), "."),
			Size:      fileSize,
			Modified:  fileMod,
			Duration:  dur,
			CueStart:  tr.Start,
			CueEnd:    tr.End,
		}
		out = append(out, CueVirtualTrack{Item: it, Source: src})
	}
	return sheet, out, nil
}

// cueFallbackExts lists audio extensions matched when an EAC/XLD .cue sheet
// references e.g. FILE "CDImage.wav" WAVE whose actual file was compressed to
// .flac, .ape, .wv, etc.
var cueFallbackExts = []string{".flac", ".ape", ".wv", ".m4a", ".alac", ".wav", ".aiff", ".aif", ".mp3", ".ogg", ".opus", ".dsf", ".dff"}

// resolveCueAudioPath resolves a CUE track's FILE reference against stats in
// dirPath, falling back to case-insensitive matching and same-stem lossless
// audio files when a CUE sheet still names an uncompressed .wav source.
func resolveCueAudioPath(dirPath, cueFile string, stats map[string]core.FolderEntry) (string, core.FolderEntry, bool) {
	exact := path.Join(dirPath, cueFile)
	if fi, ok := stats[exact]; ok && !fi.IsDir {
		return exact, fi, true
	}
	lowerExact := strings.ToLower(exact)
	for p, fi := range stats {
		if !fi.IsDir && strings.ToLower(p) == lowerExact {
			return p, fi, true
		}
	}
	wantStem := strings.ToLower(strings.TrimSuffix(path.Base(cueFile), path.Ext(cueFile)))
	if wantStem != "" {
		for _, ext := range cueFallbackExts {
			wantPath := strings.ToLower(path.Join(dirPath, wantStem+ext))
			for p, fi := range stats {
				if !fi.IsDir && strings.ToLower(p) == wantPath {
					return p, fi, true
				}
			}
		}
	}
	// If the folder contains a single audio file, fall back to it for single-FILE CUE sheets.
	var onlyPath string
	var onlyEntry core.FolderEntry
	audioCount := 0
	for p, fi := range stats {
		if fi.IsDir || path.Dir(p) != dirPath {
			continue
		}
		ext := strings.ToLower(path.Ext(p))
		for _, cand := range cueFallbackExts {
			if ext == cand {
				onlyPath = p
				onlyEntry = fi
				audioCount++
				break
			}
		}
	}
	if audioCount == 1 {
		return onlyPath, onlyEntry, true
	}
	return exact, core.FolderEntry{}, false
}

// cueVirtualPaths returns the #track=NN virtual paths for every .cue sheet in
// stats so unchanged-folder scans (sc.touch) keep CUE tracks in the current
// scan generation and MarkMissing never hides them.
func (sc *scan) cueVirtualPaths(ctx context.Context, rfs rootFS, stats map[string]core.FolderEntry) []string {
	var paths []string
	for p, st := range stats {
		if st.IsDir || !strings.EqualFold(path.Ext(p), ".cue") {
			continue
		}
		rc, err := rfs.s.Open(ctx, rfs.rel(p))
		if err != nil {
			continue
		}
		cueBytes, rerr := io.ReadAll(io.LimitReader(rc, 256*1024))
		_ = rc.Close()
		if rerr != nil || len(cueBytes) == 0 {
			continue
		}
		sheet, err := metadata.ParseCue(cueBytes)
		if err != nil || len(sheet.Tracks) == 0 {
			continue
		}
		dirPath := path.Dir(p)
		for _, tr := range sheet.Tracks {
			audioPath, _, _ := resolveCueAudioPath(dirPath, tr.File, stats)
			paths = append(paths, fmt.Sprintf("%s#track=%02d", audioPath, tr.Number))
		}
	}
	return paths
}

// expandMusicCueSheets scans stats for .cue sheets in a music folder, parses
// them via ExpandCueSheet, upserts their virtual track items + time-sliced
// MediaSources under albumID, and returns the lowercased paths of the
// underlying monolithic audio image files so the scanner does not also import
// them as bogus single tracks.
func (sc *scan) expandMusicCueSheets(
	ctx context.Context,
	tx core.Store,
	rfs rootFS,
	albumID core.ID,
	stats map[string]core.FolderEntry,
	probes *[]core.ID,
) (map[string]bool, error) {
	expandedFiles := map[string]bool{}
	for p, st := range stats {
		if st.IsDir || !strings.EqualFold(path.Ext(p), ".cue") {
			continue
		}
		rc, err := rfs.s.Open(ctx, rfs.rel(p))
		if err != nil {
			continue
		}
		cueBytes, rerr := io.ReadAll(io.LimitReader(rc, 256*1024))
		_ = rc.Close()
		if rerr != nil || len(cueBytes) == 0 {
			continue
		}
		dirPath := path.Dir(p)
		_, tracks, err := ExpandCueSheet(cueBytes, dirPath, sc.lib.ID, albumID, 0, 0, time.Time{})
		if err != nil || len(tracks) == 0 {
			continue
		}
		for _, vt := range tracks {
			// Resolve actual audio file (supporting EAC .wav -> .flac/.ape/.wv fallback)
			// so multi-FILE and transcoded CUE sheets match real files cleanly.
			resolvedPath, fi, found := resolveCueAudioPath(dirPath, path.Base(vt.Source.Path), stats)
			// Track the latest modtime across the backing audio file and the .cue
			// sheet itself so editing titles inside the .cue is detected cleanly.
			effectiveMod := fi.ModTime
			if st.ModTime.After(effectiveMod) {
				effectiveMod = st.ModTime
			}
			if found {
				vt.Source.Path = resolvedPath
				vt.Source.Container = strings.TrimPrefix(strings.ToLower(path.Ext(resolvedPath)), ".")
				vt.Source.Size = fi.Size
				vt.Source.Modified = fi.ModTime
				vt.Item.FileModified = effectiveMod
				if vt.Item.IndexNumber != nil {
					vt.Item.Path = fmt.Sprintf("%s#track=%02d", resolvedPath, *vt.Item.IndexNumber)
				}
			}

			needProbe := true
			if existing, gerr := tx.Items().GetByPath(ctx, sc.lib.ID, vt.Item.Path); gerr == nil {
				// Preserve scraped metadata, locked fields, probed duration, and
				// unchanged MediaSources when a folder rescans (e.g. cover.jpg added).
				// If the .cue sheet itself was modified after the item was last scanned,
				// refresh unlocked title/artist fields from the updated .cue text.
				cueEdited := !st.ModTime.IsZero() && st.ModTime.After(existing.FileModified)
				merged := existing
				merged.ParentID = albumID
				merged.FileModified = vt.Item.FileModified
				merged.ScanGeneration = sc.gen
				merged.MissingSince = nil
				if !existing.Locked {
					if (merged.Name == "" || cueEdited) && vt.Item.Name != "" && !slices.Contains(existing.LockedFields, core.FieldName) {
						merged.Name = vt.Item.Name
					}
					if (len(merged.Artists) == 0 || cueEdited) && len(vt.Item.Artists) > 0 {
						merged.Artists = vt.Item.Artists
					}
					if (len(merged.AlbumArtists) == 0 || cueEdited) && len(vt.Item.AlbumArtists) > 0 {
						merged.AlbumArtists = vt.Item.AlbumArtists
					}
					if (merged.Album == "" || cueEdited) && vt.Item.Album != "" {
						merged.Album = vt.Item.Album
					}
					if len(merged.Genres) == 0 && len(vt.Item.Genres) > 0 && !slices.Contains(existing.LockedFields, core.FieldGenres) {
						merged.Genres = vt.Item.Genres
					}
					if merged.ProductionYear == 0 && vt.Item.ProductionYear > 0 {
						merged.ProductionYear = vt.Item.ProductionYear
					}
					if merged.CatalogNumber == "" {
						merged.CatalogNumber = vt.Item.CatalogNumber
					}
					if merged.ISRC == "" {
						merged.ISRC = vt.Item.ISRC
					}
					if vt.Item.IndexNumber != nil {
						merged.IndexNumber = vt.Item.IndexNumber
					}
					if vt.Item.ParentIndexNumber != nil {
						merged.ParentIndexNumber = vt.Item.ParentIndexNumber
					}
					if vt.Item.Runtime > 0 {
						merged.Runtime = vt.Item.Runtime
					}
				}
				vt.Item = merged
				vt.Source.ItemID = existing.ID

				if prevSrcs, serr := tx.MediaSources().ListForItem(ctx, existing.ID); serr == nil && len(prevSrcs) == 1 {
					ps := prevSrcs[0]
					if ps.Path == vt.Source.Path &&
						ps.Size == vt.Source.Size &&
						ps.Modified.Equal(vt.Source.Modified) &&
						ps.CueStart == vt.Source.CueStart &&
						(vt.Source.CueEnd == 0 || ps.CueEnd == vt.Source.CueEnd) &&
						!ps.ProbedAt.IsZero() {
						needProbe = false
					}
				}
			} else {
				vt.Item.ScanGeneration = sc.gen
			}

			if err := tx.Items().Upsert(ctx, vt.Item); err != nil {
				return expandedFiles, err
			}
			if needProbe {
				if err := tx.MediaSources().Replace(ctx, vt.Item.ID, []core.MediaSource{vt.Source}); err != nil {
					return expandedFiles, err
				}
				if probes != nil {
					*probes = append(*probes, vt.Item.ID)
				}
			}
			if vt.Source.Path != "" {
				expandedFiles[strings.ToLower(vt.Source.Path)] = true
			}
		}
	}
	return expandedFiles, nil
}

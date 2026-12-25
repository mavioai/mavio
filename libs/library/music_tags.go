package library

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
)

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

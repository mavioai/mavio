package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"

	"github.com/mavioai/mavio/libs/metadata/internal/tagwasm"
)

// AudioTags holds structured metadata and stream properties read from an audio
// file (FLAC, MP3, M4A/MP4, OGG/Opus, WavPack, APE, WAV, AIFF) via the
// embedded lofty WebAssembly module.
type AudioTags struct {
	Title                    string   `json:"title,omitempty"`
	Artist                   string   `json:"artist,omitempty"`
	Artists                  []string `json:"artists,omitempty"`
	Album                    string   `json:"album,omitempty"`
	AlbumArtist              string   `json:"album_artist,omitempty"`
	AlbumArtists             []string `json:"album_artists,omitempty"`
	Composers                []string `json:"composers,omitempty"`
	Genres                   []string `json:"genres,omitempty"`
	TrackNumber              int      `json:"track_number,omitempty"`
	TrackTotal               int      `json:"track_total,omitempty"`
	DiscNumber               int      `json:"disc_number,omitempty"`
	DiscTotal                int      `json:"disc_total,omitempty"`
	DiscSubtitle             string   `json:"disc_subtitle,omitempty"`
	Year                     int      `json:"year,omitempty"`
	Date                     string   `json:"date,omitempty"`
	OriginalYear             int      `json:"original_year,omitempty"`
	ISRC                     string   `json:"isrc,omitempty"`
	CatalogNumber            string   `json:"catalog_number,omitempty"`
	Label                    string   `json:"label,omitempty"`
	Barcode                  string   `json:"barcode,omitempty"`
	ReleaseType              string   `json:"release_type,omitempty"`
	MusicBrainzTrackID       string   `json:"musicbrainz_track_id,omitempty"`
	MusicBrainzRecordingID   string   `json:"musicbrainz_recording_id,omitempty"`
	MusicBrainzAlbumID       string   `json:"musicbrainz_album_id,omitempty"`
	MusicBrainzArtistID      string   `json:"musicbrainz_artist_id,omitempty"`
	MusicBrainzAlbumArtistID string   `json:"musicbrainz_album_artist_id,omitempty"`
	MusicBrainzReleaseGroup  string   `json:"musicbrainz_release_group_id,omitempty"`
	AcoustID                 string   `json:"acoustid_id,omitempty"`
	AcoustIDFingerprint      string   `json:"acoustid_fingerprint,omitempty"`
	ReplayGainTrackGain      *float64 `json:"replaygain_track_gain,omitempty"`
	ReplayGainTrackPeak      *float64 `json:"replaygain_track_peak,omitempty"`
	ReplayGainAlbumGain      *float64 `json:"replaygain_album_gain,omitempty"`
	ReplayGainAlbumPeak      *float64 `json:"replaygain_album_peak,omitempty"`
	BPM                      *float64 `json:"bpm,omitempty"`
	InitialKey               string   `json:"initial_key,omitempty"`
	Lyrics                   string   `json:"lyrics,omitempty"`
	Comment                  string   `json:"comment,omitempty"`
	HasPicture               bool     `json:"has_picture,omitempty"`
	PictureMIME              string   `json:"picture_mime,omitempty"`
	DurationMS               int64    `json:"duration_ms,omitempty"`
	SampleRate               int      `json:"sample_rate,omitempty"`
	BitDepth                 int      `json:"bit_depth,omitempty"`
	Channels                 int      `json:"channels,omitempty"`
	BitrateKbps              int      `json:"bitrate_kbps,omitempty"`
	FileType                 string   `json:"file_type,omitempty"`
}

// AudioTagPatch describes selective tag updates to write back into an audio
// file. Nil fields leave the corresponding existing tag untouched.
type AudioTagPatch struct {
	Title                    *string `json:"title,omitempty"`
	Artist                   *string `json:"artist,omitempty"`
	Album                    *string `json:"album,omitempty"`
	AlbumArtist              *string `json:"album_artist,omitempty"`
	Genre                    *string `json:"genre,omitempty"`
	TrackNumber              *uint32 `json:"track_number,omitempty"`
	TrackTotal               *uint32 `json:"track_total,omitempty"`
	DiscNumber               *uint32 `json:"disc_number,omitempty"`
	DiscTotal                *uint32 `json:"disc_total,omitempty"`
	DiscSubtitle             *string `json:"disc_subtitle,omitempty"`
	Year                     *uint32 `json:"year,omitempty"`
	ISRC                     *string `json:"isrc,omitempty"`
	CatalogNumber            *string `json:"catalog_number,omitempty"`
	Label                    *string `json:"label,omitempty"`
	Barcode                  *string `json:"barcode,omitempty"`
	ReleaseType              *string `json:"release_type,omitempty"`
	MusicBrainzTrackID       *string `json:"musicbrainz_track_id,omitempty"`
	MusicBrainzRecordingID   *string `json:"musicbrainz_recording_id,omitempty"`
	MusicBrainzAlbumID       *string `json:"musicbrainz_album_id,omitempty"`
	MusicBrainzArtistID      *string `json:"musicbrainz_artist_id,omitempty"`
	MusicBrainzAlbumArtistID *string `json:"musicbrainz_album_artist_id,omitempty"`
	MusicBrainzReleaseGroup  *string `json:"musicbrainz_release_group_id,omitempty"`
	Lyrics                   *string `json:"lyrics,omitempty"`
	Comment                  *string `json:"comment,omitempty"`
}

// ReadAudioTags parses embedded audio tags from an in-memory audio buffer.
// filename is used only as a format hint (e.g. "01.flac").
func ReadAudioTags(ctx context.Context, filename string, data []byte) (*AudioTags, error) {
	raw, err := tagwasm.ReadTagsJSON(ctx, data, path.Ext(filename))
	if err != nil {
		return nil, fmt.Errorf("read audio tags %q: %w", filename, err)
	}
	var tags AudioTags
	if err := json.Unmarshal(raw, &tags); err != nil {
		return nil, fmt.Errorf("decode audio tags %q: %w", filename, err)
	}
	return &tags, nil
}

// ReadAudioTagsHeader reads up to maxBytes (default 512 KiB) from r to parse
// header-stored audio tags without downloading the entire file. This is ideal
// for network and cloud storage classes during library scans.
func ReadAudioTagsHeader(ctx context.Context, filename string, r io.Reader, maxBytes int64) (*AudioTags, error) {
	if maxBytes <= 0 {
		maxBytes = 512 * 1024
	}
	buf, err := io.ReadAll(io.LimitReader(r, maxBytes))
	if err != nil {
		return nil, fmt.Errorf("read audio header %q: %w", filename, err)
	}
	return ReadAudioTags(ctx, filename, buf)
}

// ExtractAudioCover extracts embedded front cover art bytes and MIME type from
// an audio buffer, returning ok=false when no picture is embedded.
func ExtractAudioCover(ctx context.Context, filename string, data []byte) ([]byte, string, bool, error) {
	pic, mime, ok, err := tagwasm.ExtractPicture(ctx, data, path.Ext(filename))
	if err != nil {
		return nil, "", false, fmt.Errorf("extract audio cover %q: %w", filename, err)
	}
	return pic, mime, ok, nil
}

// WriteAudioTags applies patch to an audio file's bytes via lofty in WASM,
// preserving audio frames and untouched tags, and verifies the resulting file
// parses cleanly before returning it.
func WriteAudioTags(ctx context.Context, filename string, data []byte, patch AudioTagPatch) ([]byte, error) {
	patchBytes, err := json.Marshal(patch)
	if err != nil {
		return nil, fmt.Errorf("marshal audio tag patch: %w", err)
	}
	out, err := tagwasm.WriteTags(ctx, data, path.Ext(filename), patchBytes)
	if err != nil {
		return nil, fmt.Errorf("write audio tags %q: %w", filename, err)
	}
	// Guard: verify the written bytes parse cleanly before callers persist them.
	if _, err := ReadAudioTags(ctx, filename, out); err != nil {
		return nil, fmt.Errorf("verify written audio tags %q: %w", filename, err)
	}
	return out, nil
}

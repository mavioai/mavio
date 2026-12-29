package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

// ReadAudioTagsHeader reads header-stored audio tags from r without downloading
// the entire audio payload. For FLAC and ID3v2 streams whose metadata blocks
// (such as high-resolution embedded cover art) exceed maxBytes, it inspects the
// container header size and reads through the metadata section (capped at
// 16 MiB) so lofty never fails with UnexpectedEof.
func ReadAudioTagsHeader(ctx context.Context, filename string, r io.Reader, maxBytes int64) (*AudioTags, error) {
	if maxBytes <= 0 {
		maxBytes = 512 * 1024
	}
	const hardCap = 16 * 1024 * 1024
	if maxBytes > hardCap {
		maxBytes = hardCap
	}

	head := make([]byte, 16)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("read audio header %q: %w", filename, err)
	}
	head = head[:n]
	if len(head) == 0 {
		return nil, fmt.Errorf("read audio header %q: empty stream", filename)
	}

	// Inspect ID3v2 header size: "ID3" + ver(2) + flags(1) + synchsafe size(4).
	wantBytes := maxBytes
	if len(head) >= 10 && head[0] == 'I' && head[1] == 'D' && head[2] == '3' {
		tagSize := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
		needed := tagSize + 10 + 64*1024
		if needed > wantBytes {
			wantBytes = min(needed, hardCap)
		}
	}

	// For FLAC ("fLaC"), walk the metadata block headers so large embedded
	// METADATA_BLOCK_PICTURE blocks before VORBIS_COMMENT are never truncated.
	if len(head) >= 4 && string(head[:4]) == "fLaC" {
		buf, ferr := readFLACHeaderBlocks(head, r, maxBytes, hardCap)
		if ferr != nil {
			return nil, fmt.Errorf("read flac header %q: %w", filename, ferr)
		}
		return ReadAudioTags(ctx, filename, buf)
	}

	rem := wantBytes - int64(len(head))
	if rem < 0 {
		rem = 0
	}
	rest, err := io.ReadAll(io.LimitReader(r, rem))
	if err != nil {
		return nil, fmt.Errorf("read audio header %q: %w", filename, err)
	}
	buf := make([]byte, 0, len(head)+len(rest))
	buf = append(buf, head...)
	buf = append(buf, rest...)
	return ReadAudioTags(ctx, filename, buf)
}

func readFLACHeaderBlocks(initial []byte, r io.Reader, minRead, hardCap int64) ([]byte, error) {
	// Combine already-read initial bytes with the remaining reader.
	combined := io.MultiReader(bytes.NewReader(initial), r)
	var out bytes.Buffer
	// Read the 4-byte "fLaC" marker.
	magic := make([]byte, 4)
	if _, err := io.ReadFull(combined, magic); err != nil {
		return nil, err
	}
	out.Write(magic)

	hdr := make([]byte, 4)
	for int64(out.Len()) < hardCap {
		if _, err := io.ReadFull(combined, hdr); err != nil {
			break
		}
		out.Write(hdr)
		isLast := (hdr[0] & 0x80) != 0
		blockLen := int64(hdr[1])<<16 | int64(hdr[2])<<8 | int64(hdr[3])
		if blockLen > 0 {
			allow := min(blockLen, hardCap-int64(out.Len()))
			if allow > 0 {
				if _, err := io.CopyN(&out, combined, allow); err != nil {
					break
				}
			}
		}
		if isLast {
			break
		}
	}
	// Read a small trailing window (or up to minRead) so lofty can also inspect
	// the first audio frame header when needed.
	extra := max(int64(64*1024), minRead-int64(out.Len()))
	if extra > hardCap-int64(out.Len()) {
		extra = hardCap - int64(out.Len())
	}
	if extra > 0 {
		_, _ = io.CopyN(&out, combined, extra)
	}
	return out.Bytes(), nil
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

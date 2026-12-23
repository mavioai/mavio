// Package disc parses Blu-ray (UDF 2.50/2.60 + BDMV) and DVD (ISO 9660 +
// VIDEO_TS) disc image (.iso) files over any io.ReaderAt without CGO or OS
// mounting, exposing their main feature, alternate editions, extras and
// chapters as seekable virtual MPEG-TS / VOB streams.
package disc

import (
	"errors"
	"path"
	"strings"
	"time"
)

// Errors returned when inspecting a disc image.
var (
	// ErrEncryptedDisc reports that the disc image is still AACS/BD+/CSS
	// encrypted and cannot be decoded directly.
	ErrEncryptedDisc = errors.New("encrypted disc image (AACS/BD+/CSS): use a decrypted image or MKV/REMUX")
	// ErrUnsupportedDisc reports that the image does not contain a recognized
	// Blu-ray (BDMV) or DVD (VIDEO_TS) layout.
	ErrUnsupportedDisc = errors.New("unsupported disc image layout")
)

// Format identifies the disc format inside an ISO image.
type Format string

const (
	// FormatBluray is a Blu-ray Disc (BDMV) image, usually UDF 2.50/2.60.
	FormatBluray Format = "bluray"
	// FormatDVD is a DVD-Video (VIDEO_TS) image, usually ISO 9660 or UDF 1.02.
	FormatDVD Format = "dvd"
)

// Extent is one contiguous byte range inside the ISO image file.
type Extent struct {
	Offset int64 `json:"offset"`
	Length int64 `json:"length"`
}

// Chapter is a chapter mark extracted from a Blu-ray MPLS or DVD IFO.
type Chapter struct {
	Start time.Duration `json:"start"`
	Title string        `json:"title,omitempty"`
}

// StreamLang records a stream's PID (Blu-ray) or track order and ISO 639-2
// language code extracted from an MPLS STN table.
type StreamLang struct {
	PID      uint16 `json:"pid"`
	Kind     string `json:"kind"` // "audio" or "subtitle"
	Language string `json:"language"`
}

// TitleKind classifies a playable title inside a disc image.
type TitleKind string

const (
	TitleMain    TitleKind = "main"
	TitleEdition TitleKind = "edition"
	TitleExtra   TitleKind = "extra"
)

// Title is one playable playlist or title inside a disc image.
type Title struct {
	// ID identifies the title inside the disc (e.g. "00800.mpls", "00001.m2ts", "vts01").
	ID        string        `json:"id"`
	Name      string        `json:"name,omitempty"`
	Kind      TitleKind     `json:"kind"`
	Container string        `json:"container"` // "m2ts" or "vob"
	Duration  time.Duration `json:"duration"`
	Size      int64         `json:"size"`
	// MultiSegment is true when the title concatenates multiple distinct clips
	// (seamless branching), which may have PTS/PCR discontinuities.
	MultiSegment bool         `json:"multi_segment,omitempty"`
	Extents      []Extent     `json:"extents"`
	Chapters     []Chapter    `json:"chapters,omitempty"`
	StreamLangs  []StreamLang `json:"stream_langs,omitempty"`
}

// Layout is the parsed structure of a disc image, suitable for caching by
// (path, size, modTime).
type Layout struct {
	Format  Format  `json:"format"`
	Size    int64   `json:"size"`
	ModUnix int64   `json:"mod_unix"`
	Titles  []Title `json:"titles"`
}

// Main returns the primary title of the layout, or nil if none exists.
func (l *Layout) Main() *Title {
	for i := range l.Titles {
		if l.Titles[i].Kind == TitleMain {
			return &l.Titles[i]
		}
	}
	if len(l.Titles) > 0 {
		return &l.Titles[0]
	}
	return nil
}

// TitleByID returns the title with id, or the main title when id is empty.
func (l *Layout) TitleByID(id string) *Title {
	if id == "" {
		return l.Main()
	}
	for i := range l.Titles {
		if strings.EqualFold(l.Titles[i].ID, id) {
			return &l.Titles[i]
		}
	}
	return nil
}

// Editions returns alternate feature-length titles (excluding the main title).
func (l *Layout) Editions() []Title {
	var out []Title
	for _, t := range l.Titles {
		if t.Kind == TitleEdition {
			out = append(out, t)
		}
	}
	return out
}

// Extras returns bonus / featurette titles on the disc.
func (l *Layout) Extras() []Title {
	var out []Title
	for _, t := range l.Titles {
		if t.Kind == TitleExtra {
			out = append(out, t)
		}
	}
	return out
}

// SplitPath splits a virtual disc path such as "dir/movie.iso#title=00801.mpls"
// into the underlying ISO path and optional title ID.
func SplitPath(p string) (isoPath, titleID string) {
	if base, frag, ok := strings.Cut(p, "#title="); ok {
		return base, frag
	}
	return p, ""
}

// JoinPath formats a virtual disc path for a non-main title.
func JoinPath(isoPath, titleID string) string {
	if titleID == "" {
		return isoPath
	}
	return isoPath + "#title=" + titleID
}

// IsISO reports whether p refers to an .iso disc image (with or without a
// #title=... fragment).
func IsISO(p string) bool {
	isoPath, _ := SplitPath(p)
	return strings.EqualFold(path.Ext(isoPath), ".iso")
}

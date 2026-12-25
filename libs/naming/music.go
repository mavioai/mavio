package naming

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// MusicTrack holds the metadata parsed from a music track's file path.
type MusicTrack struct {
	DiscNumber  *int
	TrackNumber *int
	Artist      string
	Title       string
	Container   string
}

// MusicAlbumFolder holds the metadata parsed from a music album folder name.
type MusicAlbumFolder struct {
	Name          string
	Year          *int
	Edition       string
	CatalogNumber string
	Format        string
}

var (
	// Matches "1-03 - Title", "2.05 Title", "CD1-02 - Artist - Title".
	discTrackPrefixRe = regexp.MustCompile(`^(?:(?:cd|disc|disk)\s*)?(\d{1,2})[-.](\d{1,3})(?:\s*[-._]\s*|\s+)(.+)$`)
	// Matches "01 - Title", "01. Title", "01 Title", "01_Title".
	trackPrefixRe = regexp.MustCompile(`^(\d{1,3})(?:\s*[-._]\s*|\s+)(.+)$`)
	// Matches disc folder names like "CD 1", "Disc 02", "Disk-3", "Vinyl 1", "Side A".
	discFolderNumRe = regexp.MustCompile(`(?i)^(?:cd|disc|disk|vinyl|lp|part)\s*[-._]?\s*(\d{1,2})\b`)
	// Matches bracketed/parenthesized year in album folder names.
	albumYearBracketRe = regexp.MustCompile(`[\(\[\{]\s*((?:19|20)\d{2})(?:-\d{2}(?:-\d{2})?)?\s*[\)\]\}]`)
	// Matches leading year "2020 - Album" or "2020. Album".
	albumYearPrefixRe = regexp.MustCompile(`^((?:19|20)\d{2})\s*[-._]\s*(.+)$`)
	// Matches bracketed annotations like "[FLAC 24-96]" or "(Deluxe Edition)".
	albumBracketRe = regexp.MustCompile(`(\[[^\]]+\]|\([^\)]+\))`)
	// Matches music format tags in brackets.
	albumFormatRe = regexp.MustCompile(`(?i)\b(flac|alac|wav|mp3|aac|opus|ogg|dsd|dsf|dff|ape|wv|24\s*bit|16\s*bit|hi-?res|320k?|v0|web|cd|vinyl|sacd)\b`)
	// Matches edition tags in brackets.
	albumEditionRe = regexp.MustCompile(`(?i)\b(deluxe|remaster(?:ed)?|expanded|special|collector'?s|anniversary|bonus|acoustic|live|unplugged|instrumental|limited|japan(?:ese)?|super\s+deluxe|edition|version|mix)\b`)
	// Matches catalog numbers like "[WPCL-12345]" or "[CAT-001]".
	albumCatalogRe = regexp.MustCompile(`^[A-Z]{2,6}[- ]?\d{3,6}[A-Z]?$`)
)

// ParseDiscNumber extracts a 1-based disc number from a disc folder name
// such as "CD 1", "Disc-2" or "Disk03".
func ParseDiscNumber(dir string) (int, bool) {
	name := strings.TrimSpace(path.Base(strings.ReplaceAll(dir, "\\", "/")))
	if name == "" || name == "." || name == "/" {
		return 0, false
	}
	m := discFolderNumRe.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// ParseMusicTrack parses a music track's disc number, track number, optional
// artist and title from its file path.
func ParseMusicTrack(p string) MusicTrack {
	slashed := strings.ReplaceAll(p, "\\", "/")
	ext := strings.ToLower(path.Ext(slashed))
	base := strings.TrimSuffix(path.Base(slashed), path.Ext(slashed))
	base = strings.TrimSpace(base)

	var out MusicTrack
	if ext != "" {
		out.Container = strings.TrimPrefix(ext, ".")
	}

	// Check parent folder for a disc number (e.g. "Album/CD 2/01 Song.flac").
	parentDir := path.Base(path.Dir(slashed))
	if d, ok := ParseDiscNumber(parentDir); ok {
		out.DiscNumber = &d
	}

	rest := base
	if m := discTrackPrefixRe.FindStringSubmatch(rest); m != nil {
		d, errD := strconv.Atoi(m[1])
		t, errT := strconv.Atoi(m[2])
		if errD == nil && errT == nil && d > 0 && t > 0 {
			out.DiscNumber = &d
			out.TrackNumber = &t
			rest = strings.TrimSpace(m[3])
		}
	} else if m := trackPrefixRe.FindStringSubmatch(rest); m != nil {
		if t, err := strconv.Atoi(m[1]); err == nil && t > 0 && t < 1000 {
			// Avoid misinterpreting a 4-digit year as a track number.
			out.TrackNumber = &t
			rest = strings.TrimSpace(m[2])
		}
	}

	// Split "Artist - Title" when clearly separated by " - ".
	if artist, title, ok := strings.Cut(rest, " - "); ok {
		artist = strings.TrimSpace(artist)
		title = strings.TrimSpace(title)
		if artist != "" && title != "" {
			out.Artist = artist
			out.Title = title
			return out
		}
	}

	out.Title = strings.TrimSpace(rest)
	return out
}

// ParseMusicAlbumFolder extracts the album name, optional release year,
// edition, catalog number and format hint from an album directory name.
func ParseMusicAlbumFolder(dir string) MusicAlbumFolder {
	name := strings.TrimSpace(path.Base(strings.ReplaceAll(dir, "\\", "/")))
	var out MusicAlbumFolder
	if name == "" || name == "." || name == "/" {
		return out
	}

	work := name
	if m := albumYearPrefixRe.FindStringSubmatch(work); m != nil {
		if y, err := strconv.Atoi(m[1]); err == nil {
			out.Year = &y
		}
		work = strings.TrimSpace(m[2])
	}

	if out.Year == nil {
		if m := albumYearBracketRe.FindStringSubmatchIndex(work); m != nil {
			if y, err := strconv.Atoi(work[m[2]:m[3]]); err == nil {
				out.Year = &y
			}
			work = strings.TrimSpace(work[:m[0]] + " " + work[m[1]:])
		}
	}

	var formats, editions []string
	work = albumBracketRe.ReplaceAllStringFunc(work, func(tok string) string {
		inner := strings.TrimSpace(tok[1 : len(tok)-1])
		switch {
		case inner == "":
			return ""
		case albumCatalogRe.MatchString(inner):
			if out.CatalogNumber == "" {
				out.CatalogNumber = inner
			}
			return ""
		case albumFormatRe.MatchString(inner) && !albumEditionRe.MatchString(inner):
			formats = append(formats, inner)
			return ""
		case albumEditionRe.MatchString(inner):
			editions = append(editions, inner)
			return ""
		default:
			return tok
		}
	})

	out.Format = strings.Join(formats, " ")
	out.Edition = strings.Join(editions, " / ")
	out.Name = strings.TrimSpace(collapseSpaces(work))
	out.Name = strings.TrimRightFunc(out.Name, func(r rune) bool {
		return r == '-' || r == '_' || unicode.IsSpace(r)
	})
	if out.Name == "" {
		out.Name = name
	}
	return out
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

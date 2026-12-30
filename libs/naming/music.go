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

// MusicVideo holds the metadata parsed from a music video file or folder path.
type MusicVideo struct {
	Artists []string
	Title   string
	Year    *int
	// Kind is "mv", "live", "lyric", or "concert".
	Kind       string
	Resolution string
	Container  string
}

var (
	mvResolutionRe  = regexp.MustCompile(`(?i)\b(4k|2160p|1440p|1080p|720p|480p|uhd|fhd|hd|hdr10\+?|hdr|dolby\s*vision|dv|blu-?ray|bdremux|remux|web-?dl|webrip|60fps|hevc|x265|x264|av1|vp9)\b`)
	mvConcertRe     = regexp.MustCompile(`(?i)\b(concert|tour|world\s+tour|live\s+at|live\s+in|live\s+from|unplugged|mtv\s+unplugged|blu-?ray\s+live|演唱会|巡回演唱会|巡演|现场版完整)\b`)
	mvLiveRe        = regexp.MustCompile(`(?i)\b(live|acoustic\s+session|tiny\s+desk|stage|performance|现场|舞台)\b`)
	mvLyricRe       = regexp.MustCompile(`(?i)\b(lyric\s+video|lyrics?|官方歌词版?|歌词版|pv)\b`)
	mvTagStripRe    = regexp.MustCompile(`(?i)\b(official\s+music\s+video|official\s+video|official\s+mv|official\s+hd\s+video|official\s+4k\s+video|music\s+video|mv|official\s+lyric\s+video|lyric\s+video|official\s+audio|official\s+visualizer|visualizer|官方\s*mv|官方完整版|完整版|高清版|修复版)\b`)
	mvArtistSplitRe = regexp.MustCompile(`(?i)(?:\s*(?:&|,|、|/|×)\s*|\s+(?:feat\.?|ft\.?|featuring|with)\s+)`)
	mvLeadYearRe    = regexp.MustCompile(`^((?:19|20)\d{2})\s*[-–—.]\s*(.+)$`)
)

// ParseMusicVideoPath extracts artists, cleaned title, release year, version
// kind ("mv", "live", "lyric", or "concert") and resolution label from a
// slash-separated music video path relative to the library root (for example
// "Artist/Title (Official MV) [4K].mkv", "Artist - Title (Official Music Video) [4K].mkv",
// or "Taylor Swift - Blank Space (2014)/video.mkv").
func ParseMusicVideoPath(relPath string) MusicVideo {
	norm := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/"), "/")
	var out MusicVideo
	if norm == "" {
		return out
	}
	base := path.Base(norm)
	ext := path.Ext(base)
	if ext != "" {
		out.Container = strings.TrimPrefix(strings.ToLower(ext), ".")
	}
	stem := strings.TrimSpace(strings.TrimSuffix(base, ext))
	parentDir := path.Dir(norm)
	parentName := ""
	if parentDir != "." && parentDir != "/" && parentDir != "" {
		parentName = strings.TrimSpace(path.Base(parentDir))
	}

	// If the filename is generic (e.g. "video.mkv", "movie.mkv") and its parent
	// folder carries "Artist - Title", parse the folder name instead.
	work := stem
	if parentName != "" && isGenericVideoStem(stem) && strings.Contains(parentName, " - ") {
		work = parentName
		parentDir = path.Dir(parentDir)
		if parentDir != "." && parentDir != "/" && parentDir != "" {
			parentName = strings.TrimSpace(path.Base(parentDir))
		} else {
			parentName = ""
		}
	}

	out.Kind = "mv"
	// Extract leading 4-digit year prefix (e.g. "2014 - Blank Space") before splitting "Artist - Title".
	if m := mvLeadYearRe.FindStringSubmatch(work); m != nil {
		if y, err := strconv.Atoi(m[1]); err == nil {
			out.Year = &y
		}
		work = strings.TrimSpace(m[2])
	}
	// Extract year from bracketed annotations.
	if out.Year == nil {
		if m := albumYearBracketRe.FindStringSubmatchIndex(work); m != nil {
			if y, err := strconv.Atoi(work[m[2]:m[3]]); err == nil {
				out.Year = &y
			}
			work = strings.TrimSpace(work[:m[0]] + " " + work[m[1]:])
		}
	}

	// Strip bracketed MV/resolution/kind annotations while classifying Kind & Resolution.
	work = albumBracketRe.ReplaceAllStringFunc(work, func(tok string) string {
		inner := strings.TrimSpace(tok[1 : len(tok)-1])
		if inner == "" {
			return ""
		}
		classifyMVTag(inner, &out)
		if mvResolutionRe.MatchString(inner) || mvTagStripRe.MatchString(inner) ||
			mvLyricRe.MatchString(inner) || mvLiveRe.MatchString(inner) || mvConcertRe.MatchString(inner) {
			return ""
		}
		return tok
	})

	// Also inspect unbracketed trailing tokens for resolution/kind hints.
	classifyMVTag(work, &out)

	// Split "Artist - Title" when clearly separated.
	var artistRaw string
	if a, t, ok := strings.Cut(work, " - "); ok {
		a = strings.TrimSpace(a)
		t = strings.TrimSpace(t)
		if a != "" && t != "" {
			artistRaw = a
			work = t
		}
	} else if parentName != "" && !strings.EqualFold(parentName, work) {
		// Common "Artist/Title (Official MV).mkv" layout.
		if pa, pt, ok := strings.Cut(parentName, " - "); ok && strings.TrimSpace(pa) != "" && strings.TrimSpace(pt) != "" {
			artistRaw = strings.TrimSpace(pa)
		} else {
			artistRaw = parentName
		}
	}

	// Strip trailing bare MV/resolution suffixes from the title.
	cleaned := mvTagStripRe.ReplaceAllString(work, " ")
	cleaned = mvResolutionRe.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(collapseSpaces(cleaned))
	cleaned = strings.TrimRightFunc(cleaned, func(r rune) bool {
		return r == '-' || r == '_' || unicode.IsSpace(r)
	})
	if cleaned == "" {
		cleaned = stem
	}
	out.Title = cleaned

	if artistRaw != "" {
		out.Artists = splitMVArtists(artistRaw)
	}
	return out
}

func isGenericVideoStem(stem string) bool {
	s := strings.ToLower(strings.TrimSpace(stem))
	switch s {
	case "", "video", "movie", "mv", "clip", "main", "concert", "live", "index", "disc1", "disc 1":
		return true
	default:
		return false
	}
}

func classifyMVTag(s string, out *MusicVideo) {
	if out.Resolution == "" {
		if m := mvResolutionRe.FindStringSubmatch(s); m != nil {
			res := strings.ToUpper(strings.TrimSpace(m[1]))
			switch res {
			case "2160P", "UHD":
				out.Resolution = "4K"
			case "1080P", "FHD":
				out.Resolution = "1080p"
			case "1440P":
				out.Resolution = "1440p"
			case "720P", "HD":
				out.Resolution = "720p"
			case "480P":
				out.Resolution = "480p"
			case "4K":
				out.Resolution = "4K"
			}
		}
	}
	switch {
	case mvConcertRe.MatchString(s):
		out.Kind = "concert"
	case mvLyricRe.MatchString(s) && out.Kind != "concert":
		out.Kind = "lyric"
	case mvLiveRe.MatchString(s) && out.Kind == "mv":
		out.Kind = "live"
	}
}

func splitMVArtists(raw string) []string {
	parts := mvArtistSplitRe.Split(strings.TrimSpace(raw), -1)
	var out []string
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		key := strings.ToLower(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

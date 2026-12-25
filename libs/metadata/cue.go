package metadata

import (
	"bytes"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wlynxg/chardet"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"
)

// CueSheet represents a parsed .cue sheet describing one or more audio files
// and the tracks inside them.
type CueSheet struct {
	Title      string
	Performer  string
	Songwriter string
	Catalog    string
	Genre      string
	Date       string
	DiscID     string
	Comment    string
	DiscNumber int
	TotalDiscs int
	Charset    string
	Files      []CueFile
	Tracks     []CueTrack
	REM        map[string]string
}

// CueFile is a FILE entry inside a CUE sheet.
type CueFile struct {
	Name string
	Type string
}

// CueTrack is a single AUDIO track entry in a CUE sheet.
type CueTrack struct {
	Number     int
	Title      string
	Performer  string
	Songwriter string
	ISRC       string
	File       string
	FileIndex  int
	// Pregap is the INDEX 00 timestamp when present, or nil.
	Pregap *time.Duration
	// Start is the INDEX 01 timestamp.
	Start time.Duration
	// End is the end timestamp within File: for tracks followed by another
	// track in the same File, it is the next track's INDEX 00 (if present) or
	// INDEX 01. For the last track of a File, End is 0 (play to end of file).
	End time.Duration
}

// ParseCue parses a raw CUE sheet byte slice, automatically detecting and
// converting legacy CJK/Latin encodings (UTF-8/BOM, UTF-16, GB18030/GBK,
// Shift-JIS, Big5, ISO-8859-1/Windows-1252) to UTF-8.
func ParseCue(data []byte) (*CueSheet, error) {
	text, charset, err := decodeCueText(data)
	if err != nil {
		return nil, fmt.Errorf("cue: decode charset: %w", err)
	}
	sheet := &CueSheet{
		Charset: charset,
		REM:     make(map[string]string),
	}

	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	currentFileIdx := -1
	var currentTrack *CueTrack

	flushTrack := func() {
		if currentTrack != nil {
			sheet.Tracks = append(sheet.Tracks, *currentTrack)
			currentTrack = nil
		}
	}

	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		cmd, rest := splitCueCommand(line)
		switch strings.ToUpper(cmd) {
		case "REM":
			k, v := splitCueCommand(rest)
			ku := strings.ToUpper(k)
			val := unquoteCue(v)
			if ku != "" {
				sheet.REM[ku] = val
			}
			switch ku {
			case "GENRE":
				sheet.Genre = val
			case "DATE":
				sheet.Date = val
			case "DISCID":
				sheet.DiscID = val
			case "COMMENT":
				sheet.Comment = val
			case "DISCNUMBER":
				if n, err := strconv.Atoi(val); err == nil && n > 0 {
					sheet.DiscNumber = n
				}
			case "TOTALDISCS":
				if n, err := strconv.Atoi(val); err == nil && n > 0 {
					sheet.TotalDiscs = n
				}
			}
		case "CATALOG":
			sheet.Catalog = unquoteCue(rest)
		case "TITLE":
			val := unquoteCue(rest)
			if currentTrack != nil {
				currentTrack.Title = val
			} else {
				sheet.Title = val
			}
		case "PERFORMER":
			val := unquoteCue(rest)
			if currentTrack != nil {
				currentTrack.Performer = val
			} else {
				sheet.Performer = val
			}
		case "SONGWRITER":
			val := unquoteCue(rest)
			if currentTrack != nil {
				currentTrack.Songwriter = val
			} else {
				sheet.Songwriter = val
			}
		case "ISRC":
			if currentTrack != nil {
				currentTrack.ISRC = unquoteCue(rest)
			}
		case "FILE":
			flushTrack()
			name, ftype := parseCueFileLine(rest)
			if name != "" {
				// Normalize Windows backslashes in CUE FILE references.
				name = strings.ReplaceAll(name, "\\", "/")
				sheet.Files = append(sheet.Files, CueFile{
					Name: path.Base(name),
					Type: ftype,
				})
				currentFileIdx = len(sheet.Files) - 1
			}
		case "TRACK":
			flushTrack()
			numStr, kind := splitCueCommand(rest)
			if strings.ToUpper(strings.TrimSpace(kind)) != "AUDIO" {
				continue
			}
			num, err := strconv.Atoi(numStr)
			if err != nil || num <= 0 {
				continue
			}
			t := &CueTrack{
				Number:    num,
				FileIndex: currentFileIdx,
			}
			if currentFileIdx >= 0 && currentFileIdx < len(sheet.Files) {
				t.File = sheet.Files[currentFileIdx].Name
			}
			currentTrack = t
		case "INDEX":
			if currentTrack == nil {
				continue
			}
			idxStr, tsStr := splitCueCommand(rest)
			idx, err := strconv.Atoi(idxStr)
			if err != nil {
				continue
			}
			dur, ok := parseCueTimestamp(strings.TrimSpace(tsStr))
			if !ok {
				continue
			}
			switch idx {
			case 0:
				d := dur
				currentTrack.Pregap = &d
			case 1:
				currentTrack.Start = dur
			}
		}
	}
	flushTrack()

	if len(sheet.Tracks) == 0 {
		return nil, fmt.Errorf("cue: no audio tracks found")
	}

	// Fill defaults and compute End boundaries for consecutive tracks sharing a FILE.
	for i := range sheet.Tracks {
		if sheet.Tracks[i].Performer == "" {
			sheet.Tracks[i].Performer = sheet.Performer
		}
		if i+1 < len(sheet.Tracks) && sheet.Tracks[i].FileIndex == sheet.Tracks[i+1].FileIndex {
			next := sheet.Tracks[i+1]
			if next.Pregap != nil && *next.Pregap > sheet.Tracks[i].Start {
				sheet.Tracks[i].End = *next.Pregap
			} else if next.Start > sheet.Tracks[i].Start {
				sheet.Tracks[i].End = next.Start
			}
		}
	}

	return sheet, nil
}

// TrackDuration returns the effective duration of track i given the total
// duration of the referenced audio file.
func (c *CueSheet) TrackDuration(i int, fileDuration time.Duration) time.Duration {
	if i < 0 || i >= len(c.Tracks) {
		return 0
	}
	t := c.Tracks[i]
	if t.End > t.Start {
		return t.End - t.Start
	}
	if fileDuration > t.Start {
		return fileDuration - t.Start
	}
	return 0
}

// ReferencesFile reports whether any FILE directive in the CUE sheet matches
// the given file base name (case-insensitive).
func (c *CueSheet) ReferencesFile(baseName string) bool {
	for _, f := range c.Files {
		if strings.EqualFold(f.Name, baseName) {
			return true
		}
	}
	return false
}

// parseCueTimestamp parses MM:SS:FF (75 CD frames per second).
func parseCueTimestamp(s string) (time.Duration, bool) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, false
	}
	mm, err1 := strconv.Atoi(parts[0])
	ss, err2 := strconv.Atoi(parts[1])
	ff, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || mm < 0 || ss < 0 || ss >= 60 || ff < 0 || ff >= 75 {
		return 0, false
	}
	// Exact integer millisecond rounding for 75 fps: ff * 1_000_000_000 / 75 ns.
	frameNS := (int64(ff)*int64(time.Second) + 37) / 75
	return time.Duration(mm)*time.Minute + time.Duration(ss)*time.Second + time.Duration(frameNS), true
}

func splitCueCommand(line string) (string, string) {
	line = strings.TrimSpace(line)
	for i, r := range line {
		if r == ' ' || r == '\t' {
			return line[:i], strings.TrimSpace(line[i+1:])
		}
	}
	return line, ""
}

func unquoteCue(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func parseCueFileLine(rest string) (name, ftype string) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", ""
	}
	if rest[0] == '"' {
		if end := strings.IndexByte(rest[1:], '"'); end >= 0 {
			name = rest[1 : 1+end]
			ftype = strings.TrimSpace(rest[2+end:])
			return name, ftype
		}
	}
	// Unquoted: last whitespace-separated token is the file type (WAVE/MP3/BINARY/etc.).
	if idx := strings.LastIndexAny(rest, " \t"); idx > 0 {
		return strings.TrimSpace(rest[:idx]), strings.TrimSpace(rest[idx+1:])
	}
	return rest, ""
}

func decodeCueText(data []byte) (string, string, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return string(data[3:]), "utf-8", nil
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE, 0, 0}):
		return decodeWith(data, utf32.UTF32(utf32.LittleEndian, utf32.UseBOM), "utf-32le")
	case bytes.HasPrefix(data, []byte{0, 0, 0xFE, 0xFF}):
		return decodeWith(data, utf32.UTF32(utf32.BigEndian, utf32.UseBOM), "utf-32be")
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return decodeWith(data, unicode.UTF16(unicode.LittleEndian, unicode.UseBOM), "utf-16le")
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return decodeWith(data, unicode.UTF16(unicode.BigEndian, unicode.UseBOM), "utf-16be")
	case utf8.Valid(data):
		return string(data), "utf-8", nil
	}

	res := chardet.Detect(data)
	det := strings.ToLower(res.Encoding)
	if det != "" && res.Confidence >= 80 && !isSingleByteWestern(det) {
		if enc := cueDecoder(det); enc != nil {
			if out, cs, err := decodeWith(data, enc, det); err == nil {
				return out, cs, nil
			}
		}
	}
	// Short CUE sheets are mostly ASCII keywords plus a few CJK titles, so
	// statistical detectors frequently mislabel Shift-JIS / GBK / Big5 as
	// Windows-1252. Score CJK decoders first when bytes decode cleanly with
	// CJK/Kana characters.
	bestOut, bestCS, bestScore := "", "", 0
	for _, fb := range []struct {
		name string
		enc  encoding.Encoding
	}{
		{"shift_jis", japanese.ShiftJIS},
		{"gb18030", simplifiedchinese.GB18030},
		{"big5", traditionalchinese.Big5},
	} {
		if out, err := fb.enc.NewDecoder().Bytes(data); err == nil && utf8.Valid(out) && !bytes.ContainsRune(out, '\uFFFD') {
			s := string(bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF}))
			score := scoreCJKDecode(s, fb.name)
			if score > bestScore {
				bestScore = score
				bestOut = s
				bestCS = fb.name
			}
		}
	}
	if bestScore > 0 {
		return bestOut, bestCS, nil
	}
	if det != "" {
		if enc := cueDecoder(det); enc != nil {
			if out, cs, err := decodeWith(data, enc, det); err == nil {
				return out, cs, nil
			}
		}
	}
	enc, err := htmlindex.Get("windows-1252")
	if err != nil {
		return string(data), "latin-1", nil
	}
	return decodeWith(data, enc, "windows-1252")
}

func isSingleByteWestern(cs string) bool {
	switch cs {
	case "windows-1252", "iso-8859-1", "iso-8859-2", "iso-8859-15":
		return true
	}
	return false
}

func scoreCJKDecode(s, charset string) int {
	score := 0
	for _, r := range s {
		switch {
		case r >= 0x3040 && r <= 0x30FF: // Hiragana + Katakana: very strong Shift-JIS signal
			if charset == "shift_jis" {
				score += 12
			} else {
				score += 2
			}
		case r >= 0x4E00 && r <= 0x9FFF: // CJK Unified Ideographs
			if charset == "gb18030" {
				score += 5
			} else {
				score += 4
			}
		case r >= 0xFF61 && r <= 0xFF9F: // Halfwidth Katakana (often mojibake in Shift-JIS when actually GBK)
			score -= 6
		case r >= 0x0080 && r <= 0x009F: // C1 control chars = mojibake
			score -= 10
		}
	}
	return score
}

func decodeWith(data []byte, enc encoding.Encoding, charset string) (string, string, error) {
	out, err := enc.NewDecoder().Bytes(data)
	if err != nil {
		return "", charset, err
	}
	return string(bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF})), charset, nil
}

func cueDecoder(charset string) encoding.Encoding {
	switch charset {
	case "gb2312", "gbk", "gb18030":
		return simplifiedchinese.GB18030
	case "shift_jis", "shift-jis", "sjis":
		return japanese.ShiftJIS
	case "big5", "big5-hkscs":
		return traditionalchinese.Big5
	case "utf-16le":
		return unicode.UTF16(unicode.LittleEndian, unicode.UseBOM)
	case "utf-16be", "utf-16":
		return unicode.UTF16(unicode.BigEndian, unicode.UseBOM)
	}
	enc, err := htmlindex.Get(charset)
	if err != nil {
		return nil
	}
	return enc
}

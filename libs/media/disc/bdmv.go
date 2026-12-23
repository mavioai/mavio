package disc

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

var zeroTime time.Time

const (
	minMainDuration  = 10 * time.Minute
	minExtraDuration = 2 * time.Minute
	maxExtraDuration = 60 * time.Minute
)

// Parse inspects a disc image (.iso) over ra and returns its parsed Layout
// (Blu-ray BDMV or DVD VIDEO_TS).
func Parse(ra io.ReaderAt, size int64, modTime time.Time) (*Layout, error) {
	fsys, err := openDiscFS(ra, size)
	if err != nil {
		return nil, err
	}
	if layout, ok, err := parseBluray(fsys, ra, size, modTime); err != nil {
		return nil, err
	} else if ok {
		return layout, nil
	}
	if layout, ok, err := parseDVD(fsys, ra, size, modTime); err != nil {
		return nil, err
	} else if ok {
		return layout, nil
	}
	return nil, ErrUnsupportedDisc
}

type mplsPlayItem struct {
	clip     string
	inTime   uint32
	outTime  uint32
	duration time.Duration
	langs    []StreamLang
}

type mplsPlaylist struct {
	name     string
	items    []mplsPlayItem
	chapters []Chapter
	duration time.Duration
	langs    []StreamLang
}

func parseBluray(fsys discFS, ra io.ReaderAt, size int64, modTime time.Time) (*Layout, bool, error) {
	streamEntries, err := fsys.ReadDir("BDMV/STREAM")
	if err != nil {
		return nil, false, nil
	}
	// Check if AACS directory is present (hint for encryption check).
	_, aacsErr := fsys.ReadDir("AACS")
	hasAACS := aacsErr == nil

	// Index available M2TS clips (case-insensitive stem -> full path).
	clips := map[string]string{}
	var largestClip string
	var largestSize int64
	for _, e := range streamEntries {
		if e.IsDir || !strings.HasSuffix(strings.ToLower(e.Name), ".m2ts") {
			continue
		}
		stem := strings.TrimSuffix(strings.ToUpper(e.Name), ".M2TS")
		full := "BDMV/STREAM/" + e.Name
		clips[stem] = full
		if e.Size > largestSize {
			largestSize = e.Size
			largestClip = full
		}
	}
	if len(clips) == 0 {
		return nil, false, nil
	}

	// Parse playlists from BDMV/PLAYLIST/*.mpls.
	var playlists []mplsPlaylist
	if plEntries, err := fsys.ReadDir("BDMV/PLAYLIST"); err == nil {
		for _, e := range plEntries {
			if e.IsDir || !strings.HasSuffix(strings.ToLower(e.Name), ".mpls") {
				continue
			}
			data, err := fsys.ReadFile("BDMV/PLAYLIST/"+e.Name, 2<<20)
			if err != nil {
				continue
			}
			if pl, ok := parseMPLS(e.Name, data); ok && len(pl.items) > 0 {
				playlists = append(playlists, pl)
			}
		}
	}

	// Build candidate Titles from playlists, deduplicating identical clip sequences.
	var titles []Title
	seenSeq := map[string]bool{}
	slices.SortFunc(playlists, func(a, b mplsPlaylist) int {
		return cmp.Or(cmp.Compare(b.duration, a.duration), cmp.Compare(a.name, b.name))
	})
	for _, pl := range playlists {
		var (
			extents    []Extent
			totalBytes int64
			clipSeq    []string
			missing    bool
		)
		for _, it := range pl.items {
			clipPath, ok := clips[strings.ToUpper(it.clip)]
			if !ok {
				missing = true
				break
			}
			exts, sz, err := fsys.Extents(clipPath)
			if err != nil || len(exts) == 0 {
				missing = true
				break
			}
			extents = append(extents, exts...)
			totalBytes += sz
			clipSeq = append(clipSeq, strings.ToUpper(it.clip))
		}
		if missing || totalBytes == 0 {
			continue
		}
		key := strings.Join(clipSeq, "+")
		if seenSeq[key] {
			continue
		}
		seenSeq[key] = true
		titles = append(titles, Title{
			ID:           pl.name,
			Container:    "m2ts",
			Duration:     pl.duration,
			Size:         totalBytes,
			MultiSegment: len(clipSeq) > 1,
			Extents:      extents,
			Chapters:     pl.chapters,
			StreamLangs:  pl.langs,
		})
	}

	// Fallback: if no valid MPLS playlists were found, use the largest M2TS clip.
	if len(titles) == 0 && largestClip != "" {
		exts, sz, err := fsys.Extents(largestClip)
		if err != nil || len(exts) == 0 {
			return nil, true, ErrUnsupportedDisc
		}
		titles = append(titles, Title{
			ID:        strings.TrimPrefix(largestClip, "BDMV/STREAM/"),
			Kind:      TitleMain,
			Container: "m2ts",
			Size:      sz,
			Extents:   exts,
		})
	}

	// Classify titles into Main, Editions, and Extras.
	classifyBlurayTitles(titles)

	// Verify the main title is not AACS/BD+ encrypted.
	main := &titles[0]
	if isM2TSEncrypted(ra, main.Extents, hasAACS) {
		return nil, true, ErrEncryptedDisc
	}

	// Keep Main, Editions, and non-overlapping Extras (up to 16 extras).
	var kept []Title
	extraCount := 0
	for _, t := range titles {
		switch t.Kind {
		case TitleMain, TitleEdition:
			kept = append(kept, t)
		case TitleExtra:
			if extraCount < 16 {
				kept = append(kept, t)
				extraCount++
			}
		}
	}
	if len(kept) == 0 {
		titles[0].Kind = TitleMain
		kept = titles[:1]
	}

	return &Layout{
		Format:  FormatBluray,
		Size:    size,
		ModUnix: modTime.Unix(),
		Titles:  kept,
	}, true, nil
}

func classifyBlurayTitles(titles []Title) {
	if len(titles) == 0 {
		return
	}
	// Already sorted longest duration first.
	titles[0].Kind = TitleMain
	mainDur := titles[0].Duration
	mainOffsets := map[int64]bool{}
	for _, e := range titles[0].Extents {
		mainOffsets[e.Offset] = true
	}

	editionNum := 2
	extraNum := 1
	for i := 1; i < len(titles); i++ {
		d := titles[i].Duration
		if mainDur >= minMainDuration && d >= mainDur*6/10 && d >= minMainDuration {
			titles[i].Kind = TitleEdition
			titles[i].Name = fmt.Sprintf("Edition %d (%s)", editionNum, formatDuration(d))
			editionNum++
			continue
		}
		// Extra: 2m..60m and does not share extents with main feature.
		if d >= minExtraDuration && d <= maxExtraDuration && !sharesExtent(titles[i].Extents, mainOffsets) {
			titles[i].Kind = TitleExtra
			titles[i].Name = fmt.Sprintf("Bonus %d (%s)", extraNum, formatDuration(d))
			extraNum++
		}
	}
}

func sharesExtent(exts []Extent, mainOffsets map[int64]bool) bool {
	for _, e := range exts {
		if mainOffsets[e.Offset] {
			return true
		}
	}
	return false
}

func formatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h := d / time.Hour
	m := (d % time.Hour) / time.Minute
	s := (d % time.Minute) / time.Second
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// isM2TSEncrypted inspects the first 32 KB of a BDAV M2TS stream (192-byte
// packets: 4-byte TP_extra_header + 188-byte TS packet starting with 0x47).
// Encrypted Blu-ray discs have transport_scrambling_control != 0 or scrambled
// sync bytes inside AACS-protected titles.
func isM2TSEncrypted(ra io.ReaderAt, extents []Extent, hasAACS bool) bool {
	if len(extents) == 0 {
		return false
	}
	rd := NewExtentReader(ra, nil, extents, "", zeroTime)
	buf := make([]byte, 192*64)
	n, _ := io.ReadFull(rd, buf)
	if n < 192*4 {
		return false
	}
	validSync := 0
	scrambled := 0
	for off := 0; off+192 <= n; off += 192 {
		if buf[off+4] == 0x47 {
			validSync++
			// Byte 3 of TS packet (off+7): top 2 bits are transport_scrambling_control.
			if buf[off+7]&0xc0 != 0 {
				scrambled++
			}
		}
	}
	if validSync == 0 && hasAACS {
		return true
	}
	return validSync > 0 && scrambled*2 > validSync
}

// parseMPLS parses a Blu-ray MPLS playlist binary file.
func parseMPLS(name string, data []byte) (mplsPlaylist, bool) {
	if len(data) < 40 || string(data[0:4]) != "MPLS" {
		return mplsPlaylist{}, false
	}
	plStart := int(binary.BigEndian.Uint32(data[8:12]))
	markStart := int(binary.BigEndian.Uint32(data[12:16]))
	if plStart <= 0 || plStart+10 > len(data) {
		return mplsPlaylist{}, false
	}

	numItems := int(binary.BigEndian.Uint16(data[plStart+6 : plStart+8]))
	off := plStart + 10
	var pl mplsPlaylist
	pl.name = name

	itemStarts := make([]time.Duration, 0, numItems)
	for range numItems {
		if off+2 > len(data) {
			break
		}
		itemLen := int(binary.BigEndian.Uint16(data[off : off+2]))
		off += 2
		if itemLen < 20 || off+itemLen > len(data) {
			break
		}
		item := data[off : off+itemLen]
		off += itemLen

		clip := strings.TrimSpace(string(item[0:5]))
		inTime := binary.BigEndian.Uint32(item[12:16])
		outTime := binary.BigEndian.Uint32(item[16:20])
		var dur time.Duration
		if outTime > inTime {
			dur = time.Duration(outTime-inTime) * time.Second / 45000
		}
		var langs []StreamLang
		if len(item) >= 34 {
			// Skip UO_mask(8) + misc(1) + still_mode(1) + still_time(2) + multi_angle if any.
			stnOff := 32
			if item[10]&0x10 != 0 && stnOff+2 <= len(item) { // is_multi_angle
				nAngles := int(item[stnOff])
				stnOff += 2 + max(nAngles-1, 0)*10
			}
			if stnOff+16 <= len(item) {
				langs = parseSTNTable(item[stnOff:])
			}
		}
		if len(pl.langs) == 0 && len(langs) > 0 {
			pl.langs = langs
		}
		itemStarts = append(itemStarts, pl.duration)
		pl.items = append(pl.items, mplsPlayItem{
			clip:     clip,
			inTime:   inTime,
			outTime:  outTime,
			duration: dur,
			langs:    langs,
		})
		pl.duration += dur
	}

	// Parse PlayListMark (chapters).
	if markStart > 0 && markStart+6 <= len(data) {
		numMarks := int(binary.BigEndian.Uint16(data[markStart+4 : markStart+6]))
		moff := markStart + 6
		for range numMarks {
			if moff+14 > len(data) {
				break
			}
			markType := data[moff+1]
			refItem := int(binary.BigEndian.Uint16(data[moff+2 : moff+4]))
			markTS := binary.BigEndian.Uint32(data[moff+4 : moff+8])
			moff += 14
			if markType != 1 || refItem < 0 || refItem >= len(pl.items) {
				continue
			}
			it := pl.items[refItem]
			var offset time.Duration
			if markTS >= it.inTime {
				offset = time.Duration(markTS-it.inTime) * time.Second / 45000
			}
			start := itemStarts[refItem] + offset
			if len(pl.chapters) > 0 && start <= pl.chapters[len(pl.chapters)-1].Start {
				continue
			}
			pl.chapters = append(pl.chapters, Chapter{
				Start: start,
				Title: fmt.Sprintf("Chapter %d", len(pl.chapters)+1),
			})
		}
	}
	return pl, len(pl.items) > 0
}

// parseSTNTable extracts primary audio and PG subtitle PIDs and ISO 639-2
// language codes from a Blu-ray PlayItem's STN_table.
func parseSTNTable(b []byte) []StreamLang {
	if len(b) < 16 {
		return nil
	}
	stnLen := int(binary.BigEndian.Uint16(b[0:2]))
	if stnLen < 14 || 2+stnLen > len(b) {
		return nil
	}
	table := b[2 : 2+stnLen]
	// Counts at offsets 2..9: video(2), audio(3), PG(4), IG(5), secAudio(6), secVideo(7), PIP(8)
	nVideo := int(table[2])
	nAudio := int(table[3])
	nPG := int(table[4])
	off := 14

	skipEntry := func() (pid uint16, lang string, ok bool) {
		if off+1 > len(table) {
			return 0, "", false
		}
		entryLen := int(table[off])
		off++
		if off+entryLen > len(table) {
			return 0, "", false
		}
		entry := table[off : off+entryLen]
		off += entryLen
		if len(entry) >= 3 && entry[0] == 1 {
			pid = binary.BigEndian.Uint16(entry[1:3])
		}
		if off+1 > len(table) {
			return pid, "", false
		}
		attrLen := int(table[off])
		off++
		if off+attrLen > len(table) {
			return pid, "", false
		}
		attr := table[off : off+attrLen]
		off += attrLen
		// Audio (coding type 0x80..0x86, 0xA1, 0xA2): language at attr[2:5]; PG (0x90): language at attr[1:4].
		if len(attr) >= 5 && (attr[0] >= 0x80 && attr[0] <= 0x86 || attr[0] == 0xa1 || attr[0] == 0xa2) {
			lang = cleanLang(string(attr[2:5]))
		} else if len(attr) >= 4 && attr[0] == 0x90 {
			lang = cleanLang(string(attr[1:4]))
		}
		return pid, lang, true
	}

	for range nVideo {
		if _, _, ok := skipEntry(); !ok {
			return nil
		}
	}
	var out []StreamLang
	for range nAudio {
		pid, lang, ok := skipEntry()
		if !ok {
			break
		}
		if pid != 0 && lang != "" {
			out = append(out, StreamLang{PID: pid, Kind: "audio", Language: lang})
		}
	}
	for range nPG {
		pid, lang, ok := skipEntry()
		if !ok {
			break
		}
		if pid != 0 && lang != "" {
			out = append(out, StreamLang{PID: pid, Kind: "subtitle", Language: lang})
		}
	}
	return out
}

func cleanLang(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) != 3 {
		return ""
	}
	for i := range 3 {
		if s[i] < 'a' || s[i] > 'z' {
			return ""
		}
	}
	return s
}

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

// parseDVD inspects a DVD-Video VIDEO_TS directory, reading VTS_XX_0.IFO for
// title durations and chapters and concatenating VTS_XX_1..9.VOB extents.
func parseDVD(fsys discFS, ra io.ReaderAt, size int64, modTime time.Time) (*Layout, bool, error) {
	entries, err := fsys.ReadDir("VIDEO_TS")
	if err != nil {
		return nil, false, nil
	}

	type vtsGroup struct {
		num  string // "01", "02", ...
		ifo  string
		vobs []string
	}
	groups := map[string]*vtsGroup{}
	for _, e := range entries {
		if e.IsDir {
			continue
		}
		up := strings.ToUpper(e.Name)
		if !strings.HasPrefix(up, "VTS_") || len(up) != 12 {
			continue
		}
		num := up[4:6]
		part := up[7:8]
		g := groups[num]
		if g == nil {
			g = &vtsGroup{num: num}
			groups[num] = g
		}
		switch {
		case strings.HasSuffix(up, "_0.IFO"):
			g.ifo = "VIDEO_TS/" + e.Name
		case strings.HasSuffix(up, ".VOB") && part >= "1" && part <= "9":
			g.vobs = append(g.vobs, "VIDEO_TS/"+e.Name)
		}
	}
	if len(groups) == 0 {
		return nil, false, nil
	}

	var titles []Title
	for _, g := range groups {
		if len(g.vobs) == 0 {
			continue
		}
		slices.Sort(g.vobs)
		var extents []Extent
		var total int64
		for _, vob := range g.vobs {
			exts, sz, err := fsys.Extents(vob)
			if err != nil || len(exts) == 0 {
				continue
			}
			extents = append(extents, exts...)
			total += sz
		}
		if len(extents) == 0 || total == 0 {
			continue
		}
		var dur time.Duration
		var chapters []Chapter
		if g.ifo != "" {
			if data, err := fsys.ReadFile(g.ifo, 512<<10); err == nil {
				dur, chapters = parseVTSIFO(data)
			}
		}
		titles = append(titles, Title{
			ID:           "vts" + g.num,
			Container:    "vob",
			Duration:     dur,
			Size:         total,
			MultiSegment: len(g.vobs) > 1,
			Extents:      extents,
			Chapters:     chapters,
		})
	}
	if len(titles) == 0 {
		return nil, false, nil
	}

	// Sort longest duration (or largest size) first.
	slices.SortFunc(titles, func(a, b Title) int {
		return cmp.Or(cmp.Compare(b.Duration, a.Duration), cmp.Compare(b.Size, a.Size), cmp.Compare(a.ID, b.ID))
	})

	if isVOBEncrypted(ra, titles[0].Extents) {
		return nil, true, ErrEncryptedDisc
	}

	titles[0].Kind = TitleMain
	extraNum := 1
	var kept []Title
	kept = append(kept, titles[0])
	for i := 1; i < len(titles); i++ {
		if titles[i].Duration >= minExtraDuration && titles[i].Duration <= maxExtraDuration && extraNum <= 16 {
			titles[i].Kind = TitleExtra
			titles[i].Name = fmt.Sprintf("Bonus %d (%s)", extraNum, formatDuration(titles[i].Duration))
			extraNum++
			kept = append(kept, titles[i])
		}
	}

	return &Layout{
		Format:  FormatDVD,
		Size:    size,
		ModUnix: modTime.Unix(),
		Titles:  kept,
	}, true, nil
}

// isVOBEncrypted checks DVD MPEG-2 PS PES scrambling control bits in the first
// 16 packs (32 KB) of the main VOB.
func isVOBEncrypted(ra io.ReaderAt, extents []Extent) bool {
	if len(extents) == 0 {
		return false
	}
	rd := NewExtentReader(ra, nil, extents, "", zeroTime)
	buf := make([]byte, sectorSize*16)
	n, _ := io.ReadFull(rd, buf)
	scrambled := 0
	checked := 0
	for off := 0; off+sectorSize <= n; off += sectorSize {
		// DVD pack header starts with 00 00 01 BA; PES starts at offset 14 (00 00 01 E0..EF or BD).
		if buf[off] == 0 && buf[off+1] == 0 && buf[off+2] == 1 && buf[off+3] == 0xba {
			if buf[off+14] == 0 && buf[off+15] == 0 && buf[off+16] == 1 && buf[off+17] >= 0xbd {
				checked++
				// PES_scrambling_control is bits 4..5 of byte 20 (off+20).
				if (buf[off+20]>>4)&0x03 != 0 {
					scrambled++
				}
			}
		}
	}
	return checked > 0 && scrambled*2 > checked
}

// parseVTSIFO extracts the longest PGC's duration and cell chapter marks from
// a DVD VTS_XX_0.IFO file.
func parseVTSIFO(data []byte) (time.Duration, []Chapter) {
	if len(data) < 0x100 || string(data[0:12]) != "DVDVIDEO-VTS" {
		return 0, nil
	}
	pgcitSec := int(binary.BigEndian.Uint32(data[0xcc:0xd0]))
	pgcitOff := pgcitSec * sectorSize
	if pgcitSec == 0 || pgcitOff+8 > len(data) {
		return 0, nil
	}
	nPGC := int(binary.BigEndian.Uint16(data[pgcitOff : pgcitOff+2]))
	var bestDur time.Duration
	var bestChapters []Chapter
	for i := range nPGC {
		srp := pgcitOff + 8 + i*8
		if srp+8 > len(data) {
			break
		}
		pgcRel := int(binary.BigEndian.Uint32(data[srp+4 : srp+8]))
		pgcOff := pgcitOff + pgcRel
		if pgcOff+0xec > len(data) {
			continue
		}
		dur := parseDVDBCDTime(data[pgcOff+4 : pgcOff+8])
		if dur <= bestDur {
			continue
		}
		bestDur = dur
		nCells := int(data[pgcOff+3])
		cellTableRel := int(binary.BigEndian.Uint16(data[pgcOff+0xe8 : pgcOff+0xea]))
		cellOff := pgcOff + cellTableRel
		var chapters []Chapter
		var cur time.Duration
		for c := range nCells {
			if cellOff+c*24+8 > len(data) {
				break
			}
			chapters = append(chapters, Chapter{
				Start: cur,
				Title: fmt.Sprintf("Chapter %d", c+1),
			})
			cur += parseDVDBCDTime(data[cellOff+c*24+4 : cellOff+c*24+8])
		}
		bestChapters = chapters
	}
	return bestDur, bestChapters
}

func parseDVDBCDTime(b []byte) time.Duration {
	if len(b) < 4 {
		return 0
	}
	bcd := func(v byte) int { return int(v>>4)*10 + int(v&0x0f) }
	h := bcd(b[0])
	m := bcd(b[1])
	s := bcd(b[2])
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second
}

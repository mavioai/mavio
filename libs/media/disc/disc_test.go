package disc

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// buildTestMPLS constructs a minimal valid Blu-ray MPLS binary with the given
// clips, durations, chapter offsets, and audio/subtitle languages.
func buildTestMPLS(clips []string, durs []time.Duration, chapters []time.Duration) []byte {
	var playItems []byte
	for i, clip := range clips {
		// PlayItem body: clip(5) + "M2TS"(4) + flags(3) + inTime(4) + outTime(4) + UO(8) + misc(4) + STN
		var body []byte
		name := []byte(clip)
		for len(name) < 5 {
			name = append(name, ' ')
		}
		body = append(body, name[:5]...)
		body = append(body, []byte("M2TS")...)
		body = append(body, 0, 0, 0) // misc flags
		inTS := uint32(45000)        // 1s
		outTS := inTS + uint32(durs[i]*45000/time.Second)
		body = binary.BigEndian.AppendUint32(body, inTS)
		body = binary.BigEndian.AppendUint32(body, outTS)
		body = append(body, make([]byte, 12)...) // UO_mask(8) + misc(1) + still(3)

		// Minimal STN table: 0 video, 1 audio (jpn, PID 0x1100), 1 PG (chi, PID 0x1200)
		var stn []byte
		stn = append(stn, 0, 0)       // reserved
		stn = append(stn, 0, 1, 1)    // nVideo=0, nAudio=1, nPG=1
		stn = append(stn, 0, 0, 0, 0) // IG, secA, secV, PIP
		stn = append(stn, make([]byte, 5)...)
		// Audio entry: len=3, type=1, pid=0x1100; attr: len=5, coding=0x80, fmt=0, lang="jpn"
		stn = append(stn, 3, 1, 0x11, 0x00, 5, 0x80, 0x00, 'j', 'p', 'n')
		// PG entry: len=3, type=1, pid=0x1200; attr: len=4, coding=0x90, lang="chi"
		stn = append(stn, 3, 1, 0x12, 0x00, 4, 0x90, 'c', 'h', 'i')
		body = binary.BigEndian.AppendUint16(body, uint16(len(stn)))
		body = append(body, stn...)

		playItems = binary.BigEndian.AppendUint16(playItems, uint16(len(body)))
		playItems = append(playItems, body...)
	}

	var plSec []byte
	plSec = binary.BigEndian.AppendUint32(plSec, uint32(6+len(playItems)))
	plSec = append(plSec, 0, 0)
	plSec = binary.BigEndian.AppendUint16(plSec, uint16(len(clips)))
	plSec = binary.BigEndian.AppendUint16(plSec, 0) // subpaths
	plSec = append(plSec, playItems...)

	var markSec []byte
	markSec = binary.BigEndian.AppendUint32(markSec, uint32(2+len(chapters)*14))
	markSec = binary.BigEndian.AppendUint16(markSec, uint16(len(chapters)))
	for _, ch := range chapters {
		var m [14]byte
		m[1] = 1 // entry-mark (chapter)
		binary.BigEndian.PutUint16(m[2:4], 0)
		binary.BigEndian.PutUint32(m[4:8], 45000+uint32(ch*45000/time.Second))
		markSec = append(markSec, m[:]...)
	}

	hdr := make([]byte, 40)
	copy(hdr[0:8], "MPLS0200")
	binary.BigEndian.PutUint32(hdr[8:12], 40)
	binary.BigEndian.PutUint32(hdr[12:16], uint32(40+len(plSec)))
	out := append(hdr, plSec...)
	out = append(out, markSec...)
	return out
}

func makeM2TS(packets int, scrambled bool) []byte {
	buf := make([]byte, packets*192)
	for i := range packets {
		off := i * 192
		buf[off+4] = 0x47
		if scrambled {
			buf[off+7] = 0xc0
		}
		buf[off+8] = byte(i)
	}
	return buf
}

// buildSyntheticISO9660 builds an in-memory ISO 9660 image from a 2-level dir tree
// (e.g. "BDMV/STREAM/00001.m2ts" or "VIDEO_TS/VTS_01_1.VOB").
func buildSyntheticISO9660(files map[string][]byte) []byte {
	// Simple 3-level layout starting at sector 20.
	type node struct {
		name     string
		isDir    bool
		children map[string]*node
		data     []byte
		sector   uint32
		size     uint32
	}
	root := &node{isDir: true, children: map[string]*node{}}
	for p, data := range files {
		cur := root
		parts := bytes.Split([]byte(p), []byte("/"))
		for i, raw := range parts {
			name := string(raw)
			isLast := i == len(parts)-1
			child := cur.children[name]
			if child == nil {
				child = &node{name: name, isDir: !isLast, children: map[string]*node{}}
				if isLast {
					child.data = data
				}
				cur.children[name] = child
			}
			cur = child
		}
	}

	nextSec := uint32(20)
	var assignFiles func(n *node)
	assignFiles = func(n *node) {
		if !n.isDir {
			n.sector = nextSec
			n.size = uint32(len(n.data))
			secs := (n.size + sectorSize - 1) / sectorSize
			if secs == 0 {
				secs = 1
			}
			nextSec += secs
			return
		}
		for _, c := range n.children {
			assignFiles(c)
		}
	}
	assignFiles(root)

	var buildDir func(n *node)
	buildDir = func(n *node) {
		for _, c := range n.children {
			if c.isDir {
				buildDir(c)
			}
		}
		var dirBuf []byte
		for _, c := range n.children {
			recLen := 33 + len(c.name)
			if recLen%2 == 1 {
				recLen++
			}
			rec := make([]byte, recLen)
			rec[0] = byte(recLen)
			binary.LittleEndian.PutUint32(rec[2:6], c.sector)
			binary.LittleEndian.PutUint32(rec[10:14], c.size)
			if c.isDir {
				rec[25] = 0x02
			}
			rec[32] = byte(len(c.name))
			copy(rec[33:], c.name)
			dirBuf = append(dirBuf, rec...)
		}
		n.sector = nextSec
		n.data = dirBuf
		n.size = uint32(len(dirBuf))
		secs := (n.size + sectorSize - 1) / sectorSize
		if secs == 0 {
			secs = 1
		}
		nextSec += secs
	}
	buildDir(root)

	img := make([]byte, int(nextSec)*sectorSize)
	pvd := img[16*sectorSize : 17*sectorSize]
	pvd[0] = 1
	copy(pvd[1:6], "CD001")
	binary.LittleEndian.PutUint16(pvd[128:130], sectorSize)
	binary.LittleEndian.PutUint32(pvd[156+2:156+6], root.sector)
	binary.LittleEndian.PutUint32(pvd[156+10:156+14], root.size)

	var writeAll func(n *node)
	writeAll = func(n *node) {
		copy(img[int(n.sector)*sectorSize:], n.data)
		for _, c := range n.children {
			writeAll(c)
		}
	}
	writeAll(root)
	return img
}

func TestParseBlurayAndProxy(t *testing.T) {
	clip1 := makeM2TS(16, false)
	clip2 := makeM2TS(16, false)
	extraClip := makeM2TS(16, false)
	mainMPLS := buildTestMPLS([]string{"00001", "00002"}, []time.Duration{60 * time.Minute, 60 * time.Minute}, []time.Duration{0, 15 * time.Minute, 45 * time.Minute})
	extraMPLS := buildTestMPLS([]string{"00003"}, []time.Duration{12 * time.Minute}, []time.Duration{0})

	img := buildSyntheticISO9660(map[string][]byte{
		"BDMV/PLAYLIST/00800.mpls": mainMPLS,
		"BDMV/PLAYLIST/00801.mpls": extraMPLS,
		"BDMV/STREAM/00001.m2ts":   clip1,
		"BDMV/STREAM/00002.m2ts":   clip2,
		"BDMV/STREAM/00003.m2ts":   extraClip,
	})

	layout, err := Parse(bytes.NewReader(img), int64(len(img)), time.Now())
	if err != nil {
		t.Fatalf("Parse bluray: %v", err)
	}
	if layout.Format != FormatBluray {
		t.Fatalf("format got = %q, want %q", layout.Format, FormatBluray)
	}
	main := layout.Main()
	if main == nil || main.ID != "00800.mpls" || !main.MultiSegment {
		t.Fatalf("main got = %+v, want 00800.mpls multi-segment", main)
	}
	if got, want := len(main.Chapters), 3; got != want {
		t.Errorf("chapters got = %d, want %d", got, want)
	}
	if got, want := len(main.StreamLangs), 2; got != want {
		t.Errorf("stream langs got = %d, want %d", got, want)
	}
	if extras := layout.Extras(); len(extras) != 1 || extras[0].ID != "00801.mpls" {
		t.Errorf("extras got = %+v, want [00801.mpls]", extras)
	}

	// Verify Resolver + loopback HTTP proxy Range reads.
	res, err := NewResolver(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Close() }()

	open := func(context.Context) (core.File, error) {
		return NewExtentReader(bytes.NewReader(img), nil, []Extent{{Offset: 0, Length: int64(len(img))}}, "movie.iso", time.Unix(1700000000, 0)), nil
	}
	u, title, err := res.MediaURL(t.Context(), "/movies/movie.iso", open)
	if err != nil {
		t.Fatalf("MediaURL: %v", err)
	}
	if title.Size != int64(len(clip1)+len(clip2)) {
		t.Fatalf("title size got = %d, want %d", title.Size, len(clip1)+len(clip2))
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, u, nil)
	req.Header.Set("Range", "bytes=0-191")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("status got = %d, want 206", resp.StatusCode)
	}
	got, _ := io.ReadAll(resp.Body)
	if !bytes.Equal(got, clip1[:192]) {
		t.Fatalf("proxy range payload mismatch")
	}
}

func TestEncryptedBlurayRejected(t *testing.T) {
	clip := makeM2TS(16, true)
	mpls := buildTestMPLS([]string{"00001"}, []time.Duration{90 * time.Minute}, []time.Duration{0})
	img := buildSyntheticISO9660(map[string][]byte{
		"AACS/Unit_Key_RO.inf":     []byte("encrypted"),
		"BDMV/PLAYLIST/00800.mpls": mpls,
		"BDMV/STREAM/00001.m2ts":   clip,
	})
	_, err := Parse(bytes.NewReader(img), int64(len(img)), time.Now())
	if !errors.Is(err, ErrEncryptedDisc) {
		t.Fatalf("Parse encrypted got = %v, want ErrEncryptedDisc", err)
	}
}

func TestParseDVD(t *testing.T) {
	vob1 := make([]byte, sectorSize*4)
	vob2 := make([]byte, sectorSize*4)
	vob1[0], vob1[1], vob1[2], vob1[3] = 0, 0, 1, 0xba
	img := buildSyntheticISO9660(map[string][]byte{
		"VIDEO_TS/VTS_01_1.VOB": vob1,
		"VIDEO_TS/VTS_01_2.VOB": vob2,
	})
	layout, err := Parse(bytes.NewReader(img), int64(len(img)), time.Now())
	if err != nil {
		t.Fatalf("Parse DVD: %v", err)
	}
	if layout.Format != FormatDVD {
		t.Fatalf("format got = %q, want %q", layout.Format, FormatDVD)
	}
	main := layout.Main()
	if main == nil || main.Container != "vob" || main.Size != int64(len(vob1)+len(vob2)) {
		t.Fatalf("DVD main got = %+v", main)
	}
}

package disc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"
)

const sectorSize = 2048

// discFS is the minimal read-only filesystem interface shared by UDF and ISO 9660.
type discFS interface {
	ReadDir(dir string) ([]discEntry, error)
	ReadFile(path string, maxBytes int64) ([]byte, error)
	Extents(path string) ([]Extent, int64, error)
}

type discEntry struct {
	Name  string
	IsDir bool
	Size  int64
}

// openDiscFS tries UDF (standard for Blu-ray & modern DVDs) first, falling back
// to ISO 9660 (classic DVDs).
func openDiscFS(ra io.ReaderAt, size int64) (discFS, error) {
	if u, err := openUDF(ra, size); err == nil {
		return u, nil
	}
	if iso, err := openISO9660(ra, size); err == nil {
		return iso, nil
	}
	return nil, ErrUnsupportedDisc
}

// --- OSTA UDF 1.02 / 2.01 / 2.50 / 2.60 (ECMA-167) ---

type udfPart struct {
	number uint16
	start  uint32 // physical sector
	length uint32
}

type udfMetaPart struct {
	partRef  uint16
	basePart uint16
	extents  []Extent // physical byte extents of the metadata file
}

type udfFS struct {
	ra        io.ReaderAt
	size      int64
	blockSize uint32
	parts     map[uint16]udfPart // by partition number
	partRefs  []uint16           // partition map index -> partition number
	metaPart  *udfMetaPart       // UDF 2.50/2.60 Type-2 Metadata Partition
	rootICB   udfLongAD
}

type udfLongAD struct {
	length uint32
	block  uint32
	part   uint16
}

func openUDF(ra io.ReaderAt, size int64) (*udfFS, error) {
	// Anchor Volume Descriptor Pointer (Tag 2) at sector 256 (or size/2048 - 1).
	avdp, err := readUDFSector(ra, 256, 2)
	if err != nil {
		if last := size/sectorSize - 1; last > 256 {
			avdp, err = readUDFSector(ra, last, 2)
		}
		if err != nil {
			return nil, err
		}
	}
	mvdsLen := binary.LittleEndian.Uint32(avdp[16:20])
	mvdsLoc := binary.LittleEndian.Uint32(avdp[20:24])
	if mvdsLen == 0 || mvdsLoc == 0 {
		return nil, errors.New("udf: empty MVDS")
	}

	u := &udfFS{
		ra:        ra,
		size:      size,
		blockSize: sectorSize,
		parts:     map[uint16]udfPart{},
	}

	var fsdAD udfLongAD
	var metaFileLoc uint32
	var metaPartRef uint16
	var metaBasePart uint16
	hasMeta := false

	nSectors := min(int(mvdsLen/sectorSize), 64)
	for i := range nSectors {
		sec := make([]byte, sectorSize)
		if _, err := ra.ReadAt(sec, int64(mvdsLoc+uint32(i))*sectorSize); err != nil {
			break
		}
		tag := binary.LittleEndian.Uint16(sec[0:2])
		if tag == 8 { // Terminating Descriptor
			break
		}
		switch tag {
		case 5: // Partition Descriptor
			pNum := binary.LittleEndian.Uint16(sec[22:24])
			pStart := binary.LittleEndian.Uint32(sec[188:192])
			pLen := binary.LittleEndian.Uint32(sec[192:196])
			u.parts[pNum] = udfPart{number: pNum, start: pStart, length: pLen}
		case 6: // Logical Volume Descriptor
			bs := binary.LittleEndian.Uint32(sec[212:216])
			if bs >= 512 && bs <= 65536 {
				u.blockSize = bs
			}
			// LogicalVolumeContentsUse (16 bytes at offset 248) is a LongAD pointing to FSD.
			fsdAD = parseLongAD(sec[248:264])
			mapLen := int(binary.LittleEndian.Uint32(sec[264:268]))
			off := 440
			end := min(off+mapLen, len(sec))
			for off+2 <= end {
				pmType := sec[off]
				pmLen := int(sec[off+1])
				if pmLen <= 0 || off+pmLen > end {
					break
				}
				refIdx := uint16(len(u.partRefs))
				switch pmType {
				case 1: // Type 1 Physical Partition Map (length 6)
					if pmLen >= 6 {
						pNum := binary.LittleEndian.Uint16(sec[off+4 : off+6])
						u.partRefs = append(u.partRefs, pNum)
					}
				case 2: // Type 2 Partition Map (length 64) - check for "*UDF Metadata Partition"
					pNum := binary.LittleEndian.Uint16(sec[off+38 : off+40])
					u.partRefs = append(u.partRefs, pNum)
					if pmLen >= 48 && strings.Contains(string(sec[off+4:off+36]), "UDF Metadata Partition") {
						metaFileLoc = binary.LittleEndian.Uint32(sec[off+40 : off+44])
						metaPartRef = refIdx
						metaBasePart = pNum
						hasMeta = true
					}
				}
				off += pmLen
			}
		}
	}

	if len(u.parts) == 0 || fsdAD.length == 0 {
		return nil, errors.New("udf: missing partition or FSD")
	}

	if hasMeta {
		base, ok := u.parts[metaBasePart]
		if !ok {
			return nil, errors.New("udf: missing base partition for metadata partition")
		}
		metaOff := int64(base.start+metaFileLoc) * int64(u.blockSize)
		fe, err := u.readFEAtPhysical(metaOff, metaBasePart)
		if err != nil {
			return nil, fmt.Errorf("udf: read metadata file entry: %w", err)
		}
		u.metaPart = &udfMetaPart{
			partRef:  metaPartRef,
			basePart: metaBasePart,
			extents:  fe.extents,
		}
	}

	// Read File Set Descriptor (Tag 256)
	fsdBuf, err := u.readLogicalBlock(fsdAD.part, fsdAD.block, int(u.blockSize))
	if err != nil {
		return nil, fmt.Errorf("udf: read FSD: %w", err)
	}
	if binary.LittleEndian.Uint16(fsdBuf[0:2]) != 256 {
		return nil, fmt.Errorf("udf: expected FSD tag 256, got %d", binary.LittleEndian.Uint16(fsdBuf[0:2]))
	}
	u.rootICB = parseLongAD(fsdBuf[400:416])
	return u, nil
}

func readUDFSector(ra io.ReaderAt, sector int64, wantTag uint16) ([]byte, error) {
	buf := make([]byte, sectorSize)
	if _, err := ra.ReadAt(buf, sector*sectorSize); err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint16(buf[0:2]) != wantTag {
		return nil, fmt.Errorf("udf: sector %d tag mismatch", sector)
	}
	return buf, nil
}

func parseLongAD(b []byte) udfLongAD {
	return udfLongAD{
		length: binary.LittleEndian.Uint32(b[0:4]) & 0x3fffffff,
		block:  binary.LittleEndian.Uint32(b[4:8]),
		part:   binary.LittleEndian.Uint16(b[8:10]),
	}
}

func (u *udfFS) partNum(partRef uint16) (uint16, error) {
	if int(partRef) < len(u.partRefs) {
		return u.partRefs[partRef], nil
	}
	if _, ok := u.parts[partRef]; ok {
		return partRef, nil
	}
	return 0, fmt.Errorf("udf: unknown partition ref %d", partRef)
}

func (u *udfFS) logicalToPhysical(partRef uint16, block uint32) (int64, error) {
	if u.metaPart != nil && partRef == u.metaPart.partRef {
		logicalOff := int64(block) * int64(u.blockSize)
		var acc int64
		for _, ext := range u.metaPart.extents {
			if logicalOff >= acc && logicalOff < acc+ext.Length {
				return ext.Offset + (logicalOff - acc), nil
			}
			acc += ext.Length
		}
		return 0, fmt.Errorf("udf: metadata block %d out of range", block)
	}
	pNum, err := u.partNum(partRef)
	if err != nil {
		return 0, err
	}
	p, ok := u.parts[pNum]
	if !ok {
		return 0, fmt.Errorf("udf: missing partition %d", pNum)
	}
	return int64(p.start+block) * int64(u.blockSize), nil
}

func (u *udfFS) readLogicalBlock(partRef uint16, block uint32, length int) ([]byte, error) {
	off, err := u.logicalToPhysical(partRef, block)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, length)
	if _, err := u.ra.ReadAt(buf, off); err != nil {
		return nil, err
	}
	return buf, nil
}

type udfFileEntry struct {
	isDir   bool
	size    int64
	inline  []byte
	extents []Extent
}

func (u *udfFS) readFE(icb udfLongAD) (*udfFileEntry, error) {
	off, err := u.logicalToPhysical(icb.part, icb.block)
	if err != nil {
		return nil, err
	}
	return u.readFEAtPhysical(off, icb.part)
}

func (u *udfFS) readFEAtPhysical(physOff int64, defaultPartRef uint16) (*udfFileEntry, error) {
	buf := make([]byte, u.blockSize)
	if _, err := u.ra.ReadAt(buf, physOff); err != nil {
		return nil, err
	}
	tag := binary.LittleEndian.Uint16(buf[0:2])
	var (
		fileType uint8
		flags    uint16
		infoLen  int64
		eaLen    uint32
		adLen    uint32
		adBase   int
	)
	switch tag {
	case 261: // File Entry
		fileType = buf[27]
		flags = binary.LittleEndian.Uint16(buf[34:36])
		infoLen = int64(binary.LittleEndian.Uint64(buf[56:64]))
		eaLen = binary.LittleEndian.Uint32(buf[168:172])
		adLen = binary.LittleEndian.Uint32(buf[172:176])
		adBase = 176 + int(eaLen)
	case 266: // Extended File Entry (standard in UDF 2.50/2.60 Blu-ray)
		fileType = buf[27]
		flags = binary.LittleEndian.Uint16(buf[34:36])
		infoLen = int64(binary.LittleEndian.Uint64(buf[56:64]))
		eaLen = binary.LittleEndian.Uint32(buf[208:212])
		adLen = binary.LittleEndian.Uint32(buf[212:216])
		adBase = 216 + int(eaLen)
	default:
		return nil, fmt.Errorf("udf: unexpected file entry tag %d", tag)
	}
	if adBase < 0 || adBase+int(adLen) > len(buf) {
		return nil, errors.New("udf: invalid allocation descriptor bounds")
	}
	adBytes := buf[adBase : adBase+int(adLen)]
	fe := &udfFileEntry{
		isDir: fileType == 4,
		size:  infoLen,
	}
	adType := flags & 0x07
	switch adType {
	case 0: // Short Allocation Descriptors (8 bytes each: len4 + pos4)
		// Per OSTA UDF 2.50/2.60 §2.2.13.1, regular file data referenced by
		// Short ADs resides in the base physical partition even when the File
		// Entry itself lives in the Metadata Partition.
		dataPartRef := defaultPartRef
		if !fe.isDir && u.metaPart != nil && defaultPartRef == u.metaPart.partRef {
			dataPartRef = u.metaPart.basePart
		}
		rem := infoLen
		for i := 0; i+8 <= len(adBytes) && rem > 0; i += 8 {
			rawLen := binary.LittleEndian.Uint32(adBytes[i : i+4])
			extType := rawLen >> 30
			extLen := int64(rawLen & 0x3fffffff)
			pos := binary.LittleEndian.Uint32(adBytes[i+4 : i+8])
			if extLen == 0 {
				continue
			}
			if extType == 3 { // Next Extent of Allocation Descriptors (Tag 258)
				cont, err := u.readLogicalBlock(defaultPartRef, pos, int(extLen))
				if err != nil {
					return nil, err
				}
				if len(cont) >= 24 && binary.LittleEndian.Uint16(cont[0:2]) == 258 {
					contLen := int(binary.LittleEndian.Uint32(cont[20:24]))
					if 24+contLen <= len(cont) {
						cont = cont[24 : 24+contLen]
					}
				}
				adBytes = cont
				i = -8
				continue
			}
			if extLen > rem {
				extLen = rem
			}
			phys, err := u.logicalToPhysical(dataPartRef, pos)
			if err != nil {
				return nil, err
			}
			fe.extents = append(fe.extents, Extent{Offset: phys, Length: extLen})
			rem -= extLen
		}
	case 1: // Long Allocation Descriptors (16 bytes each)
		rem := infoLen
		for i := 0; i+16 <= len(adBytes) && rem > 0; i += 16 {
			rawLen := binary.LittleEndian.Uint32(adBytes[i : i+4])
			extType := rawLen >> 30
			extLen := int64(rawLen & 0x3fffffff)
			pos := binary.LittleEndian.Uint32(adBytes[i+4 : i+8])
			pRef := binary.LittleEndian.Uint16(adBytes[i+8 : i+10])
			if extLen == 0 {
				continue
			}
			if extType == 3 {
				cont, err := u.readLogicalBlock(pRef, pos, int(extLen))
				if err != nil {
					return nil, err
				}
				if len(cont) >= 24 && binary.LittleEndian.Uint16(cont[0:2]) == 258 {
					contLen := int(binary.LittleEndian.Uint32(cont[20:24]))
					if 24+contLen <= len(cont) {
						cont = cont[24 : 24+contLen]
					}
				}
				adBytes = cont
				i = -16
				continue
			}
			if extLen > rem {
				extLen = rem
			}
			phys, err := u.logicalToPhysical(pRef, pos)
			if err != nil {
				return nil, err
			}
			fe.extents = append(fe.extents, Extent{Offset: phys, Length: extLen})
			rem -= extLen
		}
	case 3: // Data embedded directly in ICB
		n := min(int(infoLen), len(adBytes))
		fe.inline = append([]byte(nil), adBytes[:n]...)
	default:
		return nil, fmt.Errorf("udf: unsupported AD type %d", adType)
	}
	return fe, nil
}

func (u *udfFS) readFEData(fe *udfFileEntry, maxBytes int64) ([]byte, error) {
	if fe.inline != nil {
		n := len(fe.inline)
		if maxBytes > 0 && int64(n) > maxBytes {
			n = int(maxBytes)
		}
		return fe.inline[:n], nil
	}
	want := fe.size
	if maxBytes > 0 && want > maxBytes {
		want = maxBytes
	}
	rd := NewExtentReader(u.ra, nil, fe.extents, "", zeroTime)
	buf := make([]byte, want)
	n, err := io.ReadFull(rd, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:n], nil
}

func (u *udfFS) listDirFE(fe *udfFileEntry) (map[string]udfLongAD, error) {
	data, err := u.readFEData(fe, 4<<20)
	if err != nil {
		return nil, err
	}
	out := map[string]udfLongAD{}
	off := 0
	for off+38 <= len(data) {
		tag := binary.LittleEndian.Uint16(data[off : off+2])
		if tag != 257 { // File Identifier Descriptor
			break
		}
		chars := data[off+18]
		lenFI := int(data[off+19])
		icb := parseLongAD(data[off+20 : off+36])
		lenIU := int(binary.LittleEndian.Uint16(data[off+36 : off+38]))
		nameStart := off + 38 + lenIU
		nameEnd := nameStart + lenFI
		if nameEnd > len(data) {
			break
		}
		if chars&0x04 == 0 && chars&0x08 == 0 && lenFI > 0 { // not deleted, not parent
			name := decodeDString(data[nameStart:nameEnd])
			if name != "" {
				out[name] = icb
			}
		}
		recLen := 38 + lenIU + lenFI
		recLen = (recLen + 3) &^ 3 // padded to 4-byte boundary
		off += recLen
	}
	return out, nil
}

func (u *udfFS) resolve(p string) (*udfFileEntry, error) {
	fe, err := u.readFE(u.rootICB)
	if err != nil {
		return nil, err
	}
	p = strings.Trim(p, "/")
	if p == "" {
		return fe, nil
	}
	for part := range strings.SplitSeq(p, "/") {
		if !fe.isDir {
			return nil, fmt.Errorf("udf: %s is not a directory", p)
		}
		entries, err := u.listDirFE(fe)
		if err != nil {
			return nil, err
		}
		var icb udfLongAD
		found := false
		for name, child := range entries {
			if strings.EqualFold(name, part) {
				icb = child
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("udf: %s not found", p)
		}
		fe, err = u.readFE(icb)
		if err != nil {
			return nil, err
		}
	}
	return fe, nil
}

func (u *udfFS) ReadDir(dir string) ([]discEntry, error) {
	fe, err := u.resolve(dir)
	if err != nil {
		return nil, err
	}
	entries, err := u.listDirFE(fe)
	if err != nil {
		return nil, err
	}
	out := make([]discEntry, 0, len(entries))
	for name, icb := range entries {
		child, err := u.readFE(icb)
		if err != nil {
			continue
		}
		out = append(out, discEntry{Name: name, IsDir: child.isDir, Size: child.size})
	}
	return out, nil
}

func (u *udfFS) ReadFile(p string, maxBytes int64) ([]byte, error) {
	fe, err := u.resolve(p)
	if err != nil {
		return nil, err
	}
	return u.readFEData(fe, maxBytes)
}

func (u *udfFS) Extents(p string) ([]Extent, int64, error) {
	fe, err := u.resolve(p)
	if err != nil {
		return nil, 0, err
	}
	if len(fe.extents) == 0 {
		return nil, 0, fmt.Errorf("udf: %s has no extents", p)
	}
	return fe.extents, fe.size, nil
}

// decodeDString decodes an OSTA CS0 compressed Unicode string (8-bit or 16-bit BE).
func decodeDString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	switch b[0] {
	case 8:
		runes := make([]rune, len(b)-1)
		for i, c := range b[1:] {
			runes[i] = rune(c)
		}
		return string(runes)
	case 16:
		raw := b[1:]
		u16 := make([]uint16, len(raw)/2)
		for i := range u16 {
			u16[i] = binary.BigEndian.Uint16(raw[i*2 : i*2+2])
		}
		return string(utf16.Decode(u16))
	default:
		return string(b)
	}
}

// --- ISO 9660 (ECMA-119) read-only fallback for classic DVDs ---

type iso9660FS struct {
	ra        io.ReaderAt
	size      int64
	blockSize int64
	rootLoc   int64
	rootLen   int64
}

type iso9660Record struct {
	name  string
	isDir bool
	loc   int64
	size  int64
}

func openISO9660(ra io.ReaderAt, size int64) (*iso9660FS, error) {
	buf := make([]byte, sectorSize)
	if _, err := ra.ReadAt(buf, 16*sectorSize); err != nil {
		return nil, err
	}
	if buf[0] != 1 || string(buf[1:6]) != "CD001" {
		return nil, errors.New("iso9660: missing PVD")
	}
	bs := int64(binary.LittleEndian.Uint16(buf[128:130]))
	if bs == 0 {
		bs = sectorSize
	}
	root := buf[156 : 156+34]
	return &iso9660FS{
		ra:        ra,
		size:      size,
		blockSize: bs,
		rootLoc:   int64(binary.LittleEndian.Uint32(root[2:6])),
		rootLen:   int64(binary.LittleEndian.Uint32(root[10:14])),
	}, nil
}

func (f *iso9660FS) listRecords(loc, length int64) ([]iso9660Record, error) {
	if length <= 0 || length > 4<<20 {
		return nil, errors.New("iso9660: invalid directory length")
	}
	buf := make([]byte, length)
	if _, err := f.ra.ReadAt(buf, loc*f.blockSize); err != nil {
		return nil, err
	}
	var out []iso9660Record
	off := 0
	for off < len(buf) {
		recLen := int(buf[off])
		if recLen == 0 {
			// Skip to next sector boundary.
			next := ((off / int(f.blockSize)) + 1) * int(f.blockSize)
			if next <= off {
				break
			}
			off = next
			continue
		}
		if off+recLen > len(buf) || recLen < 33 {
			break
		}
		rec := buf[off : off+recLen]
		nameLen := int(rec[32])
		if 33+nameLen <= recLen {
			rawName := rec[33 : 33+nameLen]
			// Skip "." (0x00) and ".." (0x01)
			if nameLen != 1 || (rawName[0] != 0 && rawName[0] != 1) {
				name := strings.Split(string(rawName), ";")[0]
				name = strings.TrimSuffix(name, ".")
				out = append(out, iso9660Record{
					name:  name,
					isDir: rec[25]&0x02 != 0,
					loc:   int64(binary.LittleEndian.Uint32(rec[2:6])),
					size:  int64(binary.LittleEndian.Uint32(rec[10:14])),
				})
			}
		}
		off += recLen
	}
	return out, nil
}

func (f *iso9660FS) resolve(p string) (iso9660Record, error) {
	cur := iso9660Record{isDir: true, loc: f.rootLoc, size: f.rootLen}
	p = strings.Trim(p, "/")
	if p == "" {
		return cur, nil
	}
	for part := range strings.SplitSeq(p, "/") {
		if !cur.isDir {
			return iso9660Record{}, fmt.Errorf("iso9660: %s not a dir", p)
		}
		recs, err := f.listRecords(cur.loc, cur.size)
		if err != nil {
			return iso9660Record{}, err
		}
		found := false
		for _, r := range recs {
			if strings.EqualFold(r.name, part) {
				cur = r
				found = true
				break
			}
		}
		if !found {
			return iso9660Record{}, fmt.Errorf("iso9660: %s not found", p)
		}
	}
	return cur, nil
}

func (f *iso9660FS) ReadDir(dir string) ([]discEntry, error) {
	rec, err := f.resolve(dir)
	if err != nil {
		return nil, err
	}
	recs, err := f.listRecords(rec.loc, rec.size)
	if err != nil {
		return nil, err
	}
	out := make([]discEntry, 0, len(recs))
	for _, r := range recs {
		out = append(out, discEntry{Name: r.name, IsDir: r.isDir, Size: r.size})
	}
	return out, nil
}

func (f *iso9660FS) ReadFile(p string, maxBytes int64) ([]byte, error) {
	rec, err := f.resolve(p)
	if err != nil {
		return nil, err
	}
	want := rec.size
	if maxBytes > 0 && want > maxBytes {
		want = maxBytes
	}
	buf := make([]byte, want)
	if _, err := f.ra.ReadAt(buf, rec.loc*f.blockSize); err != nil {
		return nil, err
	}
	return buf, nil
}

func (f *iso9660FS) Extents(p string) ([]Extent, int64, error) {
	rec, err := f.resolve(p)
	if err != nil {
		return nil, 0, err
	}
	return []Extent{{Offset: rec.loc * f.blockSize, Length: rec.size}}, rec.size, nil
}

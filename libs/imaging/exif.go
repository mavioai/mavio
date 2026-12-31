package imaging

import (
	"bytes"
	"encoding/binary"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// PhotoMeta holds camera, capture-time, GPS, Live Photo, Motion Photo,
// panorama and XMP metadata extracted from an image or QuickTime container
// without CGO.
type PhotoMeta struct {
	Make               string
	Model              string
	LensModel          string
	FocalLength        *float64
	FNumber            *float64
	ExposureTime       string
	ISO                *int
	Orientation        int
	DateTimeOriginal   *time.Time
	LocalOffsetMinutes int
	HasLocalOffset     bool
	Latitude           *float64
	Longitude          *float64
	Description        string
	Rating             *int
	Tags               []string
	ProjectionType     string
	LivePhotoCID       string
	AutoStackID        string
	MotionOffset       int64
	MotionLength       int64
	IsHDR              bool
	Colorspace         string
}

// ParsePhotoMeta extracts EXIF, XMP and Android Motion Photo metadata from
// JPEG, WebP, PNG, TIFF/RAW/DNG or HEIC/HEIF/AVIF bytes.
func ParsePhotoMeta(data []byte) PhotoMeta {
	var meta PhotoMeta
	if len(data) < 12 {
		return meta
	}

	// 1. Extract EXIF TIFF block based on container signature.
	if tiff := extractExifTIFF(data); len(tiff) >= 8 {
		parseTIFF(tiff, &meta)
	}

	// 2. Parse embedded XMP packet (GPano, MotionPhoto, dc:description, xmp:Rating, dc:subject).
	if xmp := extractXMPPacket(data); len(xmp) > 0 {
		ParseXMP(xmp, &meta)
	}

	// 3. Detect Android Motion Photo embedded MP4 byte range.
	if off, length, ok := DetectMotionPhoto(data); ok {
		meta.MotionOffset = off
		meta.MotionLength = length
	}

	return meta
}

// ParseXMP parses an XMP XML packet (embedded or .xmp sidecar) and merges
// non-empty fields into meta.
func ParseXMP(xmp []byte, meta *PhotoMeta) {
	s := string(xmp)

	if meta.ProjectionType == "" {
		if v := xmpAttrOrTag(s, "ProjectionType"); v != "" {
			meta.ProjectionType = strings.ToUpper(strings.TrimSpace(v))
		}
	}
	if meta.Description == "" {
		if v := xmpDesc(s); v != "" {
			meta.Description = v
		}
	}
	if meta.Rating == nil {
		if v := xmpAttrOrTag(s, "Rating"); v != "" {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 && n <= 5 {
				meta.Rating = &n
			}
		}
	}
	if tags := xmpSubjects(s); len(tags) > 0 {
		seen := make(map[string]bool, len(meta.Tags))
		for _, t := range meta.Tags {
			seen[t] = true
		}
		for _, t := range tags {
			if !seen[t] {
				seen[t] = true
				meta.Tags = append(meta.Tags, t)
			}
		}
	}
	if meta.DateTimeOriginal == nil {
		for _, key := range []string{"DateTimeOriginal", "CreateDate", "DateCreated", "SourceImageCreateTime"} {
			if v := xmpAttrOrTag(s, key); v != "" {
				if ts, off, hasOff, ok := parseFlexibleDateTime(v); ok {
					meta.DateTimeOriginal = &ts
					if hasOff {
						meta.LocalOffsetMinutes = off
						meta.HasLocalOffset = true
					}
					break
				}
			}
		}
	}
	if meta.LivePhotoCID == "" {
		if v := xmpAttrOrTag(s, "ContentIdentifier"); v != "" {
			meta.LivePhotoCID = strings.TrimSpace(v)
		}
	}
}

// DetectMotionPhoto locates an embedded MP4 motion clip inside an Android
// Motion Photo (Pixel, Samsung, Xiaomi, Huawei) and verifies the MP4 ftyp
// box without copying bytes.
func DetectMotionPhoto(data []byte) (offset, length int64, ok bool) {
	xmp := extractXMPPacket(data)
	if len(xmp) > 0 {
		s := string(xmp)
		// Legacy Google Camera: GCamera:MicroVideoOffset="<bytes from end>"
		if offStr := xmpAttrOrTag(s, "MicroVideoOffset"); offStr != "" {
			if tailLen, err := strconv.ParseInt(strings.TrimSpace(offStr), 10, 64); err == nil && tailLen > 32 && tailLen < int64(len(data)) {
				off := int64(len(data)) - tailLen
				if isMP4Start(data[off:]) {
					return off, tailLen, true
				}
			}
		}
		// Modern XMP Container:Directory Item:Semantic="MotionPhoto" Item:Length="..."
		// Parse each <Container:Item .../> independently so attributes may appear in any order.
		if tailLen, ok := parseXMPMotionLength(s); ok && tailLen > 32 && tailLen < int64(len(data)) {
			off := int64(len(data)) - tailLen
			if isMP4Start(data[off:]) {
				return off, tailLen, true
			}
		}
	}
	// Samsung / Xiaomi MotionPhoto_Data marker fallback.
	if idx := bytes.Index(data, []byte("MotionPhoto_Data")); idx > 0 {
		off := int64(idx + len("MotionPhoto_Data"))
		if off+12 < int64(len(data)) && isMP4Start(data[off:]) {
			return off, int64(len(data)) - off, true
		}
	}
	return 0, 0, false
}

func isMP4Start(b []byte) bool {
	return len(b) >= 12 && string(b[4:8]) == "ftyp"
}

// ExtractRawPreview extracts the largest embedded JPEG preview from a
// TIFF-based RAW/DNG image (JpgFromRaw / PreviewImage / SubIFD JPEG).
func ExtractRawPreview(data []byte) ([]byte, bool) {
	if len(data) < 16 {
		return nil, false
	}
	bo, ok := tiffByteOrder(data)
	if !ok {
		return nil, false
	}
	ifdOff := int(bo.Uint32(data[4:8]))
	var best []byte
	visited := map[int]bool{}
	var scanIFD func(off int)
	scanIFD = func(off int) {
		if off <= 0 || off+2 > len(data) || visited[off] {
			return
		}
		visited[off] = true
		count := int(bo.Uint16(data[off : off+2]))
		pos := off + 2
		var jpgOff, jpgLen int
		var subIFDs []int
		for i := 0; i < count && pos+12 <= len(data); i++ {
			tag := bo.Uint16(data[pos : pos+2])
			typ := bo.Uint16(data[pos+2 : pos+4])
			cnt := int(bo.Uint32(data[pos+4 : pos+8]))
			valRaw := data[pos+8 : pos+12]
			pos += 12
			switch tag {
			case 0x0201, 0x0111: // JPEGInterchangeFormat or StripOffsets (when JPEG)
				v := int(tiffSingleUint(bo, typ, valRaw))
				if tag == 0x0201 || jpgOff == 0 {
					jpgOff = v
				}
			case 0x0202, 0x0117: // JPEGInterchangeFormatLength or StripByteCounts
				v := int(tiffSingleUint(bo, typ, valRaw))
				if tag == 0x0202 || jpgLen == 0 {
					jpgLen = v
				}
			case 0x014A: // SubIFDs
				if cnt == 1 {
					subIFDs = append(subIFDs, int(bo.Uint32(valRaw)))
				} else if cnt > 1 && cnt < 32 {
					arrOff := int(bo.Uint32(valRaw))
					for j := 0; j < cnt && arrOff+4*(j+1) <= len(data); j++ {
						subIFDs = append(subIFDs, int(bo.Uint32(data[arrOff+4*j:arrOff+4*(j+1)])))
					}
				}
			}
		}
		if jpgOff > 0 && jpgLen > 1024 && jpgOff+jpgLen <= len(data) {
			cand := data[jpgOff : jpgOff+jpgLen]
			if len(cand) > 3 && cand[0] == 0xFF && cand[1] == 0xD8 && cand[2] == 0xFF {
				if len(cand) > len(best) {
					best = cand
				}
			}
		}
		for _, sub := range subIFDs {
			scanIFD(sub)
		}
		if pos+4 <= len(data) {
			next := int(bo.Uint32(data[pos : pos+4]))
			if next > 0 {
				scanIFD(next)
			}
		}
	}
	scanIFD(ifdOff)
	if len(best) > 0 {
		out := make([]byte, len(best))
		copy(out, best)
		return out, true
	}
	return nil, false
}

// ExtractQuickTimeLivePhotoCID scans a QuickTime/MP4 file's metadata atoms
// for Apple's com.apple.quicktime.content.identifier (or MediaGroupUUID)
// and optional ISO 6709 GPS location.
func ExtractQuickTimeMeta(data []byte) PhotoMeta {
	var meta PhotoMeta
	// QuickTime keys atom stores "com.apple.quicktime.content.identifier"
	// followed in the sibling ilst atom by a UUID string (36 chars).
	key := []byte("com.apple.quicktime.content.identifier")
	if idx := bytes.Index(data, key); idx >= 0 {
		window := data[idx:]
		if len(window) > 4096 {
			window = window[:4096]
		}
		if m := uuidRe.Find(window); len(m) > 0 {
			meta.LivePhotoCID = strings.ToUpper(string(m))
		}
	}
	// ISO 6709 GPS string inside QuickTime ©xyz / com.apple.quicktime.location.ISO6709: e.g. +35.6762+139.6503/
	if m := iso6709Re.FindSubmatch(data); len(m) == 3 {
		if lat, err1 := strconv.ParseFloat(string(m[1]), 64); err1 == nil {
			if lon, err2 := strconv.ParseFloat(string(m[2]), 64); err2 == nil {
				if lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (lat != 0 || lon != 0) {
					meta.Latitude = &lat
					meta.Longitude = &lon
				}
			}
		}
	}
	return meta
}

var (
	uuidRe        = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	iso6709Re     = regexp.MustCompile(`([+-]\d{2}\.\d{3,6})([+-]\d{3}\.\d{3,6})(?:[+-]\d+(?:\.\d+)?)?/`)
	xmpItemTagRe  = regexp.MustCompile(`(?is)<[a-z0-9_-]+:Item\b([^>]*)>`)
	xmpItemAttrRe = regexp.MustCompile(`(?i)[a-z0-9_-]+:(Semantic|Length|Mime|Padding)\s*=\s*["']([^"']+)["']`)
	xmpSubjectRe  = regexp.MustCompile(`(?s)<dc:subject[^>]*>(.*?)</dc:subject>`)
	xmpLiRe       = regexp.MustCompile(`(?s)<rdf:li[^>]*>(.*?)</rdf:li>`)
	xmpDescRe     = regexp.MustCompile(`(?s)<dc:description[^>]*>.*?<rdf:li[^>]*>(.*?)</rdf:li>`)
)

// parseXMPMotionLength extracts Item:Length from a modern XMP Container:Directory
// entry whose Item:Semantic is "MotionPhoto", independent of attribute ordering.
func parseXMPMotionLength(s string) (int64, bool) {
	for _, tag := range xmpItemTagRe.FindAllStringSubmatch(s, -1) {
		attrs := tag[1]
		var semantic string
		var lengthStr string
		for _, m := range xmpItemAttrRe.FindAllStringSubmatch(attrs, -1) {
			switch strings.ToLower(m[1]) {
			case "semantic":
				semantic = strings.TrimSpace(m[2])
			case "length":
				lengthStr = strings.TrimSpace(m[2])
			}
		}
		if strings.EqualFold(semantic, "MotionPhoto") && lengthStr != "" {
			if n, err := strconv.ParseInt(lengthStr, 10, 64); err == nil && n > 0 {
				return n, true
			}
		}
	}
	return 0, false
}

func extractExifTIFF(data []byte) []byte {
	// Raw TIFF / DNG / CR2 / NEF / ARW directly starts with II* or MM*.
	if _, ok := tiffByteOrder(data); ok {
		return data
	}
	// JPEG: scan APP1 segments for "Exif\x00\x00".
	if len(data) > 4 && data[0] == 0xFF && data[1] == 0xD8 {
		pos := 2
		for pos+4 < len(data) {
			if data[pos] != 0xFF {
				break
			}
			marker := data[pos+1]
			if marker == 0xDA || marker == 0xD9 { // SOS / EOI
				break
			}
			if marker == 0x00 || (marker >= 0xD0 && marker <= 0xD7) {
				pos += 2
				continue
			}
			segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
			if segLen < 2 || pos+2+segLen > len(data) {
				break
			}
			if marker == 0xE1 && segLen > 8 && bytes.Equal(data[pos+4:pos+10], []byte("Exif\x00\x00")) {
				return data[pos+10 : pos+2+segLen]
			}
			pos += 2 + segLen
		}
	}
	// WebP: RIFF....WEBP with EXIF chunk.
	if len(data) > 20 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		pos := 12
		for pos+8 <= len(data) {
			fourcc := string(data[pos : pos+4])
			sz := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
			if pos+8+sz > len(data) {
				break
			}
			if fourcc == "EXIF" {
				chunk := data[pos+8 : pos+8+sz]
				if bytes.HasPrefix(chunk, []byte("Exif\x00\x00")) {
					return chunk[6:]
				}
				return chunk
			}
			pos += 8 + sz + (sz & 1)
		}
	}
	// PNG: eXIf chunk.
	if len(data) > 24 && string(data[0:8]) == "\x89PNG\r\n\x1a\n" {
		pos := 8
		for pos+12 <= len(data) {
			sz := int(binary.BigEndian.Uint32(data[pos : pos+4]))
			typ := string(data[pos+4 : pos+8])
			if pos+12+sz > len(data) {
				break
			}
			if typ == "eXIf" {
				return data[pos+8 : pos+8+sz]
			}
			pos += 12 + sz
		}
	}
	// HEIC / HEIF / AVIF (ISOBMFF): locate "Exif\x00\x00" header inside metadata.
	if len(data) > 12 && string(data[4:8]) == "ftyp" {
		if idx := bytes.Index(data, []byte("Exif\x00\x00")); idx >= 0 && idx+14 < len(data) {
			cand := data[idx+6:]
			if _, ok := tiffByteOrder(cand); ok {
				return cand
			}
		}
	}
	return nil
}

func extractXMPPacket(data []byte) []byte {
	start := bytes.Index(data, []byte("<x:xmpmeta"))
	if start < 0 {
		start = bytes.Index(data, []byte("<rdf:RDF"))
	}
	if start < 0 {
		return nil
	}
	end := bytes.Index(data[start:], []byte("</x:xmpmeta>"))
	if end >= 0 {
		return data[start : start+end+len("</x:xmpmeta>")]
	}
	end = bytes.Index(data[start:], []byte("</rdf:RDF>"))
	if end >= 0 {
		return data[start : start+end+len("</rdf:RDF>")]
	}
	return nil
}

func tiffByteOrder(b []byte) (binary.ByteOrder, bool) {
	if len(b) < 8 {
		return nil, false
	}
	if b[0] == 'I' && b[1] == 'I' && b[2] == 42 && b[3] == 0 {
		return binary.LittleEndian, true
	}
	if b[0] == 'M' && b[1] == 'M' && b[2] == 0 && b[3] == 42 {
		return binary.BigEndian, true
	}
	return nil, false
}

func parseTIFF(b []byte, meta *PhotoMeta) {
	bo, ok := tiffByteOrder(b)
	if !ok {
		return
	}
	ifd0 := int(bo.Uint32(b[4:8]))
	var exifOff, gpsOff int
	var dtOrig, dtCreate, dtMod, offOrig, offCreate string

	readIFD := func(off int, fn func(tag, typ uint16, cnt int, raw []byte)) {
		if off <= 0 || off+2 > len(b) {
			return
		}
		n := int(bo.Uint16(b[off : off+2]))
		pos := off + 2
		for i := 0; i < n && pos+12 <= len(b); i++ {
			tag := bo.Uint16(b[pos : pos+2])
			typ := bo.Uint16(b[pos+2 : pos+4])
			cnt := int(bo.Uint32(b[pos+4 : pos+8]))
			raw := b[pos+8 : pos+12]
			pos += 12
			fn(tag, typ, cnt, raw)
		}
	}

	readString := func(cnt int, raw []byte) string {
		if cnt <= 0 || cnt > 65536 {
			return ""
		}
		var slice []byte
		if cnt <= 4 {
			slice = raw[:cnt]
		} else {
			off := int(bo.Uint32(raw))
			if off < 0 || off+cnt > len(b) {
				return ""
			}
			slice = b[off : off+cnt]
		}
		return strings.TrimSpace(strings.TrimRight(string(slice), "\x00"))
	}

	readRational := func(raw []byte, signed bool) (float64, uint32, uint32, bool) {
		off := int(bo.Uint32(raw))
		if off < 0 || off+8 > len(b) {
			return 0, 0, 0, false
		}
		num := bo.Uint32(b[off : off+4])
		den := bo.Uint32(b[off+4 : off+8])
		if den == 0 {
			return 0, 0, 0, false
		}
		if signed {
			return float64(int32(num)) / float64(int32(den)), num, den, true
		}
		return float64(num) / float64(den), num, den, true
	}

	readIFD(ifd0, func(tag, typ uint16, cnt int, raw []byte) {
		switch tag {
		case 0x010E: // ImageDescription
			if v := readString(cnt, raw); v != "" {
				meta.Description = v
			}
		case 0x010F: // Make
			meta.Make = readString(cnt, raw)
		case 0x0110: // Model
			meta.Model = readString(cnt, raw)
		case 0x0112: // Orientation
			meta.Orientation = int(tiffSingleUint(bo, typ, raw))
		case 0x0132: // DateTime (ModifyDate)
			dtMod = readString(cnt, raw)
		case 0x8769: // ExifIFDPointer
			exifOff = int(bo.Uint32(raw))
		case 0x8825: // GPSInfoIFDPointer
			gpsOff = int(bo.Uint32(raw))
		}
	})

	if exifOff > 0 {
		readIFD(exifOff, func(tag, typ uint16, cnt int, raw []byte) {
			switch tag {
			case 0x829A: // ExposureTime
				if v, num, den, ok := readRational(raw, false); ok && v > 0 {
					if v >= 1 {
						meta.ExposureTime = strconv.FormatFloat(v, 'f', 1, 64)
					} else if num > 0 {
						meta.ExposureTime = "1/" + strconv.Itoa(int(math.Round(float64(den)/float64(num))))
					}
				}
			case 0x829D: // FNumber
				if v, _, _, ok := readRational(raw, false); ok && v > 0 {
					val := math.Round(v*10) / 10
					meta.FNumber = &val
				}
			case 0x8827: // ISOSpeedRatings
				iso := int(tiffSingleUint(bo, typ, raw))
				if iso > 0 {
					meta.ISO = &iso
				}
			case 0x9003: // DateTimeOriginal
				dtOrig = readString(cnt, raw)
			case 0x9004: // DateTimeDigitized / CreateDate
				dtCreate = readString(cnt, raw)
			case 0x9011: // OffsetTimeOriginal
				offOrig = readString(cnt, raw)
			case 0x9012: // OffsetTimeDigitized
				offCreate = readString(cnt, raw)
			case 0x920A: // FocalLength
				if v, _, _, ok := readRational(raw, false); ok && v > 0 {
					val := math.Round(v*10) / 10
					meta.FocalLength = &val
				}
			case 0xA001: // ColorSpace
				switch tiffSingleUint(bo, typ, raw) {
				case 1:
					meta.Colorspace = "sRGB"
				case 65535:
					meta.Colorspace = "Uncalibrated"
				}
			case 0xA434: // LensModel
				meta.LensModel = readString(cnt, raw)
			case 0x927C: // MakerNote (Apple Live Photo ContentIdentifier & BurstUUID)
				if cnt > 16 && cnt < 256*1024 {
					off := int(bo.Uint32(raw))
					if off > 0 && off+cnt <= len(b) {
						parseAppleMakerNote(b[off:off+cnt], meta)
					}
				}
			}
		})
	}

	// Resolve capture date + offset in Immich priority order.
	rawDate := dtOrig
	rawOff := offOrig
	if rawDate == "" {
		rawDate = dtCreate
		rawOff = offCreate
	}
	if rawDate == "" {
		rawDate = dtMod
	}
	if rawDate != "" {
		if ts, offMin, hasOff, ok := parseExifDate(rawDate, rawOff); ok {
			meta.DateTimeOriginal = &ts
			meta.LocalOffsetMinutes = offMin
			meta.HasLocalOffset = hasOff
		}
	}

	// GPS IFD
	if gpsOff > 0 {
		var latRef, lonRef string
		var latVal, lonVal *float64
		readGPSDMS := func(raw []byte) (float64, bool) {
			off := int(bo.Uint32(raw))
			if off < 0 || off+24 > len(b) {
				return 0, false
			}
			var vals [3]float64
			for i := 0; i < 3; i++ {
				num := bo.Uint32(b[off+i*8 : off+i*8+4])
				den := bo.Uint32(b[off+i*8+4 : off+i*8+8])
				if den == 0 {
					return 0, false
				}
				vals[i] = float64(num) / float64(den)
			}
			return vals[0] + vals[1]/60.0 + vals[2]/3600.0, true
		}
		readIFD(gpsOff, func(tag, _ uint16, cnt int, raw []byte) {
			switch tag {
			case 0x0001:
				latRef = readString(cnt, raw)
			case 0x0002:
				if v, ok := readGPSDMS(raw); ok {
					latVal = &v
				}
			case 0x0003:
				lonRef = readString(cnt, raw)
			case 0x0004:
				if v, ok := readGPSDMS(raw); ok {
					lonVal = &v
				}
			}
		})
		if latVal != nil && lonVal != nil {
			lat, lon := *latVal, *lonVal
			if strings.EqualFold(latRef, "S") {
				lat = -lat
			}
			if strings.EqualFold(lonRef, "W") {
				lon = -lon
			}
			if lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (math.Abs(lat) > 1e-6 || math.Abs(lon) > 1e-6) {
				meta.Latitude = &lat
				meta.Longitude = &lon
			}
		}
	}
}

func parseAppleMakerNote(mn []byte, meta *PhotoMeta) {
	if !bytes.HasPrefix(mn, []byte("Apple iOS\x00")) || len(mn) < 20 {
		return
	}
	// Apple MakerNote embeds a big-endian TIFF IFD starting at offset 14.
	var bo binary.ByteOrder = binary.BigEndian
	if mn[12] == 'I' && mn[13] == 'I' {
		bo = binary.LittleEndian
	}
	n := int(bo.Uint16(mn[14:16]))
	pos := 16
	for i := 0; i < n && pos+12 <= len(mn); i++ {
		tag := bo.Uint16(mn[pos : pos+2])
		cnt := int(bo.Uint32(mn[pos+4 : pos+8]))
		raw := mn[pos+8 : pos+12]
		pos += 12
		if tag != 0x0011 && tag != 0x000b {
			continue
		}
		if cnt <= 4 || cnt > 128 {
			continue
		}
		off := int(bo.Uint32(raw))
		if off < 0 || off+cnt > len(mn) {
			continue
		}
		val := strings.TrimSpace(strings.TrimRight(string(mn[off:off+cnt]), "\x00"))
		if tag == 0x0011 && meta.LivePhotoCID == "" && val != "" {
			meta.LivePhotoCID = strings.ToUpper(val)
		}
		if tag == 0x000b && meta.AutoStackID == "" && val != "" {
			meta.AutoStackID = val
		}
	}
}

func tiffSingleUint(bo binary.ByteOrder, typ uint16, raw []byte) uint32 {
	switch typ {
	case 1: // BYTE
		return uint32(raw[0])
	case 3: // SHORT
		return uint32(bo.Uint16(raw[:2]))
	default: // LONG
		return bo.Uint32(raw[:4])
	}
}

func parseExifDate(dateStr, offStr string) (time.Time, int, bool, bool) {
	dateStr = strings.TrimSpace(dateStr)
	if len(dateStr) < 19 || strings.HasPrefix(dateStr, "0000:00:00") {
		return time.Time{}, 0, false, false
	}
	// Normalize "2026:07:15 18:30:00" -> "2026-07-15 18:30:00"
	norm := strings.Replace(dateStr[:10], ":", "-", 2) + dateStr[10:]
	if offMin, ok := parseOffsetMinutes(offStr); ok {
		loc := time.FixedZone("exif", offMin*60)
		t, err := time.ParseInLocation("2006-01-02 15:04:05", norm[:19], loc)
		if err == nil {
			return t.UTC(), offMin, true, true
		}
	}
	t, err := time.Parse("2006-01-02 15:04:05", norm[:19])
	if err != nil {
		return time.Time{}, 0, false, false
	}
	return t.UTC(), 0, false, true
}

func parseFlexibleDateTime(v string) (time.Time, int, bool, bool) {
	v = strings.TrimSpace(v)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05-07:00", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, v); err == nil {
			_, offSec := t.Zone()
			hasOff := strings.HasSuffix(v, "Z") || strings.ContainsAny(v[10:], "+-")
			return t.UTC(), offSec / 60, hasOff, true
		}
	}
	return parseExifDate(v, "")
}

func parseOffsetMinutes(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if s == "Z" || s == "z" {
		return 0, true
	}
	if len(s) < 5 || (s[0] != '+' && s[0] != '-') {
		return 0, false
	}
	sign := 1
	if s[0] == '-' {
		sign = -1
	}
	rest := strings.ReplaceAll(s[1:], ":", "")
	if len(rest) < 4 {
		return 0, false
	}
	hh, err1 := strconv.Atoi(rest[:2])
	mm, err2 := strconv.Atoi(rest[2:4])
	if err1 != nil || err2 != nil || hh > 14 || mm > 59 {
		return 0, false
	}
	return sign * (hh*60 + mm), true
}

func xmpAttrOrTag(s, localName string) string {
	// Attribute form: foo:Name="value"
	attrRe := regexp.MustCompile(`(?i)[a-z0-9_-]+:` + regexp.QuoteMeta(localName) + `\s*=\s*["']([^"']+)["']`)
	if m := attrRe.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	// Element form: <foo:Name>value</foo:Name>
	tagRe := regexp.MustCompile(`(?is)<[a-z0-9_-]+:` + regexp.QuoteMeta(localName) + `[^>]*>([^<]+)</[a-z0-9_-]+:` + regexp.QuoteMeta(localName) + `>`)
	if m := tagRe.FindStringSubmatch(s); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func xmpDesc(s string) string {
	if m := xmpDescRe.FindStringSubmatch(s); len(m) == 2 {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

func xmpSubjects(s string) []string {
	m := xmpSubjectRe.FindStringSubmatch(s)
	if len(m) != 2 {
		return nil
	}
	items := xmpLiRe.FindAllStringSubmatch(m[1], -1)
	out := make([]string, 0, len(items))
	for _, it := range items {
		if v := strings.TrimSpace(html.UnescapeString(it[1])); v != "" {
			out = append(out, v)
		}
	}
	return out
}

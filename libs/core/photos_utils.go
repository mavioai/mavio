package core

import (
	"cmp"
	"fmt"
	"math"
	"math/bits"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ComputeLocalDateFields converts a UTC capture timestamp and the
// photographer's local UTC offset (in minutes) into YYYYMMDD and YYYYMM keys.
func ComputeLocalDateFields(takenAt time.Time, localOffsetMinutes int) (localTakenDate, takenMonth int) {
	loc := time.FixedZone("local", localOffsetMinutes*60)
	local := takenAt.In(loc)
	y, m, d := local.Date()
	return y*10000 + int(m)*100 + d, y*100 + int(m)
}

// IsLeapDayObserved reports whether a person born on Feb 29 should be
// celebrated on (year, month, day): Feb 28 in non-leap years.
// Ported from Immich date.ts.
func IsLeapDayObserved(year, month, day int) bool {
	return month == 2 && day == 28 && !isLeapYear(year)
}

func isLeapYear(year int) bool {
	return (year%4 == 0 && year%100 != 0) || year%400 == 0
}

// CalculateAge computes the elapsed (years, months) between birthDate and
// photoDate. Returns ok=false if photoDate precedes birthDate.
func CalculateAge(birthDate, photoDate time.Time) (years, months int, ok bool) {
	by, bm, bd := birthDate.Date()
	py, pm, pd := photoDate.Date()
	if py < by || (py == by && (pm < bm || (pm == bm && pd < bd))) {
		return 0, 0, false
	}
	years = py - by
	months = int(pm) - int(bm)
	if pd < bd {
		months--
	}
	if months < 0 {
		years--
		months += 12
	}
	return years, months, true
}

// HammingDistance64 returns the bitwise Hamming distance between two 64-bit
// perceptual hashes.
func HammingDistance64(a, b uint64) int {
	return bits.OnesCount64(a ^ b)
}

// StorageTemplateMeta provides variables for rendering upload storage templates.
type StorageTemplateMeta struct {
	TakenAt            time.Time
	LocalOffsetMinutes int
	Filename           string // base filename without extension
	Extension          string // extension without leading dot (e.g. "heic")
	AlbumName          string
	AlbumStartDate     *time.Time
	AlbumEndDate       *time.Time
	StorageLabel       string
	Make               string
	Model              string
	LensModel          string
	AssetID            ID
}

var (
	ifAlbumRe = regexp.MustCompile(`\{\{#if\s+album\}\}(.*?)(?:\{\{else\}\}(.*?))?\{\{/if\}\}`)
	tokenRe   = regexp.MustCompile(`\{\{([a-zA-Z0-9_-]+)\}\}`)
	badPathRe = regexp.MustCompile(`[<>:"\\|?*\x00-\x1f]`)
)

// RenderStorageTemplate renders an Immich-compatible storage template into a
// clean, slash-separated relative path with full path-traversal protection.
// Empty template defaults to DefaultPhotoStorageTemplate; "flat" writes directly
// under the library root as "{{filename}}".
func RenderStorageTemplate(tmpl string, meta StorageTemplateMeta) (string, error) {
	trimmed := strings.TrimSpace(tmpl)
	switch {
	case trimmed == "":
		tmpl = DefaultPhotoStorageTemplate
	case strings.EqualFold(trimmed, "flat"):
		tmpl = "{{filename}}"
	default:
		tmpl = trimmed
	}
	loc := time.FixedZone("local", meta.LocalOffsetMinutes*60)
	t := meta.TakenAt.In(loc)
	if meta.TakenAt.IsZero() {
		t = time.Now().UTC()
	}
	_, week := t.ISOWeek()

	cleanSeg := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.ReplaceAll(s, "/", "_")
		s = strings.ReplaceAll(s, "..", "_")
		s = badPathRe.ReplaceAllString(s, "_")
		return strings.Trim(s, ". ")
	}

	album := cleanSeg(meta.AlbumName)
	rendered := ifAlbumRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		sub := ifAlbumRe.FindStringSubmatch(match)
		if album != "" {
			return sub[1]
		}
		if len(sub) > 2 {
			return sub[2]
		}
		return ""
	})

	baseName := cleanSeg(meta.Filename)
	if baseName == "" {
		baseName = meta.AssetID.String()
	}
	ext := strings.TrimPrefix(strings.ToLower(cleanSeg(meta.Extension)), ".")

	vars := map[string]string{
		"y":            fmt.Sprintf("%04d", t.Year()),
		"yy":           fmt.Sprintf("%02d", t.Year()%100),
		"M":            fmt.Sprintf("%d", int(t.Month())),
		"MM":           fmt.Sprintf("%02d", int(t.Month())),
		"MMM":          t.Month().String()[:3],
		"MMMM":         t.Month().String(),
		"d":            fmt.Sprintf("%d", t.Day()),
		"dd":           fmt.Sprintf("%02d", t.Day()),
		"H":            fmt.Sprintf("%d", t.Hour()),
		"HH":           fmt.Sprintf("%02d", t.Hour()),
		"h":            fmt.Sprintf("%d", hour12(t.Hour())),
		"hh":           fmt.Sprintf("%02d", hour12(t.Hour())),
		"m":            fmt.Sprintf("%d", t.Minute()),
		"mm":           fmt.Sprintf("%02d", t.Minute()),
		"s":            fmt.Sprintf("%d", t.Second()),
		"ss":           fmt.Sprintf("%02d", t.Second()),
		"SSS":          fmt.Sprintf("%03d", t.Nanosecond()/1e6),
		"W":            fmt.Sprintf("%d", week),
		"WW":           fmt.Sprintf("%02d", week),
		"filename":     baseName,
		"ext":          ext,
		"album":        album,
		"storageLabel": cleanSeg(meta.StorageLabel),
		"make":         cleanSeg(meta.Make),
		"model":        cleanSeg(meta.Model),
		"lensModel":    cleanSeg(meta.LensModel),
		"assetId":      meta.AssetID.String(),
	}
	if meta.AlbumStartDate != nil && !meta.AlbumStartDate.IsZero() {
		st := meta.AlbumStartDate.In(loc)
		vars["album-startDate-y"] = fmt.Sprintf("%04d", st.Year())
		vars["album-startDate-MM"] = fmt.Sprintf("%02d", int(st.Month()))
		vars["album-startDate-dd"] = fmt.Sprintf("%02d", st.Day())
	}
	if meta.AlbumEndDate != nil && !meta.AlbumEndDate.IsZero() {
		et := meta.AlbumEndDate.In(loc)
		vars["album-endDate-y"] = fmt.Sprintf("%04d", et.Year())
		vars["album-endDate-MM"] = fmt.Sprintf("%02d", int(et.Month()))
		vars["album-endDate-dd"] = fmt.Sprintf("%02d", et.Day())
	}

	out := tokenRe.ReplaceAllStringFunc(rendered, func(m string) string {
		key := m[2 : len(m)-2]
		if v, ok := vars[key]; ok {
			return v
		}
		return ""
	})

	// Normalize segments, strip empty segments and reject traversal.
	rawSegs := strings.Split(strings.ReplaceAll(out, "\\", "/"), "/")
	segs := make([]string, 0, len(rawSegs))
	for _, s := range rawSegs {
		s = cleanSeg(s)
		if s == "" || s == "." || s == ".." {
			continue
		}
		segs = append(segs, s)
	}
	if len(segs) == 0 {
		segs = []string{baseName}
	}
	rel := path.Join(segs...)
	if ext != "" && !strings.HasSuffix(strings.ToLower(rel), "."+ext) {
		rel += "." + ext
	}
	if strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") {
		return "", fmt.Errorf("%w: unsafe rendered storage path %q", ErrInvalid, rel)
	}
	if len(rel) > 260 {
		return "", fmt.Errorf("%w: rendered storage path exceeds 260 characters (%d)", ErrInvalid, len(rel))
	}
	return rel, nil
}

func hour12(h int) int {
	h %= 12
	if h == 0 {
		return 12
	}
	return h
}

// ExifFieldCount counts populated EXIF fields for duplicate tie-breaking.
// Ported from Immich duplicate.ts (getExifCount).
func ExifFieldCount(exif *AssetExif, fileSize int64) int {
	count := 0
	if fileSize > 0 {
		count++
	}
	if exif == nil {
		return count
	}
	if exif.Make != "" {
		count++
	}
	if exif.Model != "" {
		count++
	}
	if exif.LensModel != "" {
		count++
	}
	if exif.FocalLength != nil && *exif.FocalLength != 0 {
		count++
	}
	if exif.FNumber != nil && *exif.FNumber != 0 {
		count++
	}
	if exif.ExposureTime != "" {
		count++
	}
	if exif.ISO != nil && *exif.ISO != 0 {
		count++
	}
	if exif.Orientation != 0 {
		count++
	}
	if exif.Colorspace != "" {
		count++
	}
	if exif.ProjectionType != "" {
		count++
	}
	if exif.Latitude != nil && *exif.Latitude != 0 {
		count++
	}
	if exif.Longitude != nil && *exif.Longitude != 0 {
		count++
	}
	if exif.Country != "" {
		count++
	}
	if exif.State != "" {
		count++
	}
	if exif.City != "" {
		count++
	}
	if exif.Description != "" {
		count++
	}
	if exif.Rating != nil && *exif.Rating != 0 {
		count++
	}
	if len(exif.Tags) > 0 {
		count++
	}
	return count
}

// SuggestDuplicateKeeper picks the best asset to retain in a duplicate group:
//  1. Largest file size in bytes
//  2. Highest count of populated EXIF fields as tie-breaker
//
// Ported from Immich duplicate.ts (suggestDuplicate).
func SuggestDuplicateKeeper(assets []PhotoAssetWithExif) *ID {
	if len(assets) == 0 {
		return nil
	}
	sorted := slices.Clone(assets)
	slices.SortStableFunc(sorted, func(a, b PhotoAssetWithExif) int {
		if c := cmp.Compare(a.Asset.FileSize, b.Asset.FileSize); c != 0 {
			return c
		}
		return cmp.Compare(
			ExifFieldCount(a.Exif, a.Asset.FileSize),
			ExifFieldCount(b.Exif, b.Asset.FileSize),
		)
	})
	id := sorted[len(sorted)-1].Asset.ItemID
	return &id
}

// ValidateAssetEdits validates an ordered non-destructive edit stack against
// the original (EXIF-oriented) image dimensions, tracking intermediate canvas
// dimensions as rotations (90°/270°) and crops are applied sequentially.
func ValidateAssetEdits(edits []AssetEdit, imgW, imgH int) error {
	cropSeen := false
	curW, curH := imgW, imgH
	for i, e := range edits {
		switch e.Action {
		case PhotoEditCrop:
			if cropSeen {
				return fmt.Errorf("%w: edit %d: at most one crop edit is allowed", ErrInvalid, i)
			}
			cropSeen = true
			if e.CropX < 0 || e.CropY < 0 || e.CropW < 1 || e.CropH < 1 {
				return fmt.Errorf("%w: edit %d: invalid crop rectangle", ErrInvalid, i)
			}
			if curW > 0 && curH > 0 && (e.CropX+e.CropW > curW || e.CropY+e.CropH > curH) {
				return fmt.Errorf("%w: edit %d: crop exceeds image bounds %dx%d", ErrInvalid, i, curW, curH)
			}
			curW, curH = e.CropW, e.CropH
		case PhotoEditRotate:
			if e.Angle != 0 && e.Angle != 90 && e.Angle != 180 && e.Angle != 270 {
				return fmt.Errorf("%w: edit %d: rotate angle must be 0, 90, 180 or 270", ErrInvalid, i)
			}
			if e.Angle == 90 || e.Angle == 270 {
				curW, curH = curH, curW
			}
		case PhotoEditMirror:
			if e.Axis != PhotoMirrorHorizontal && e.Axis != PhotoMirrorVertical {
				return fmt.Errorf("%w: edit %d: invalid mirror axis %q", ErrInvalid, i, e.Axis)
			}
		default:
			return fmt.Errorf("%w: edit %d: unknown action %q", ErrInvalid, i, e.Action)
		}
	}
	return nil
}

// GetEditedDimensions computes the output width and height after applying
// edits sequentially to (width, height).
func GetEditedDimensions(edits []AssetEdit, width, height int) (int, int) {
	w, h := width, height
	for _, e := range edits {
		switch e.Action {
		case PhotoEditCrop:
			w, h = e.CropW, e.CropH
		case PhotoEditRotate:
			if e.Angle == 90 || e.Angle == 270 {
				w, h = h, w
			}
		}
	}
	return w, h
}

// Point2D is a 2D pixel or normalized coordinate.
type Point2D struct {
	X, Y float64
}

// TransformEditPoints maps pixel points forward (inverse=false) or backward
// (inverse=true) sequentially through crop, rotate and mirror edits, given the
// original unedited oriented image dimensions (origW, origH).
// Forward mode expects points in original image pixel space and returns points
// in edited pixel space along with the final edited dimensions.
// Inverse mode expects points in edited pixel space and returns points in
// original image pixel space along with (origW, origH).
func TransformEditPoints(points []Point2D, edits []AssetEdit, origW, origH int, inverse bool) (out []Point2D, outW, outH int) {
	pts := slices.Clone(points)
	if len(edits) == 0 {
		return pts, origW, origH
	}

	// Precompute pre-step and post-step canvas dimensions along the forward order.
	preW := make([]float64, len(edits))
	preH := make([]float64, len(edits))
	curW, curH := float64(origW), float64(origH)
	for i, e := range edits {
		preW[i], preH[i] = curW, curH
		switch e.Action {
		case PhotoEditCrop:
			curW, curH = float64(e.CropW), float64(e.CropH)
		case PhotoEditRotate:
			if e.Angle == 90 || e.Angle == 270 {
				curW, curH = curH, curW
			}
		}
	}
	finalW, finalH := curW, curH

	if !inverse {
		curW, curH = float64(origW), float64(origH)
		for _, e := range edits {
			switch e.Action {
			case PhotoEditCrop:
				for i := range pts {
					pts[i].X -= float64(e.CropX)
					pts[i].Y -= float64(e.CropY)
				}
				curW, curH = float64(e.CropW), float64(e.CropH)
			case PhotoEditRotate:
				newW, newH := curW, curH
				if e.Angle == 90 || e.Angle == 270 {
					newW, newH = curH, curW
				}
				rad := float64(e.Angle) * math.Pi / 180.0
				cosA, sinA := math.Cos(rad), math.Sin(rad)
				for i := range pts {
					dx := pts[i].X - curW/2
					dy := pts[i].Y - curH/2
					pts[i].X = dx*cosA - dy*sinA + newW/2
					pts[i].Y = dx*sinA + dy*cosA + newH/2
				}
				curW, curH = newW, newH
			case PhotoEditMirror:
				for i := range pts {
					if e.Axis == PhotoMirrorHorizontal {
						pts[i].Y = curH - pts[i].Y
					} else {
						pts[i].X = curW - pts[i].X
					}
				}
			}
		}
		return pts, int(math.Round(curW)), int(math.Round(curH))
	}

	// Inverse: start from final edited dimensions and walk edits in reverse.
	curW, curH = finalW, finalH
	for idx := len(edits) - 1; idx >= 0; idx-- {
		e := edits[idx]
		pw, ph := preW[idx], preH[idx]
		switch e.Action {
		case PhotoEditCrop:
			for i := range pts {
				pts[i].X += float64(e.CropX)
				pts[i].Y += float64(e.CropY)
			}
			curW, curH = pw, ph
		case PhotoEditRotate:
			angle := (360 - e.Angle) % 360
			rad := float64(angle) * math.Pi / 180.0
			cosA, sinA := math.Cos(rad), math.Sin(rad)
			for i := range pts {
				dx := pts[i].X - curW/2
				dy := pts[i].Y - curH/2
				pts[i].X = dx*cosA - dy*sinA + pw/2
				pts[i].Y = dx*sinA + dy*cosA + ph/2
			}
			curW, curH = pw, ph
		case PhotoEditMirror:
			for i := range pts {
				if e.Axis == PhotoMirrorHorizontal {
					pts[i].Y = curH - pts[i].Y
				} else {
					pts[i].X = curW - pts[i].X
				}
			}
		}
	}
	return pts, int(math.Round(curW)), int(math.Round(curH))
}

// TransformFaceBox maps a normalized (0..1) face bounding box through edits.
func TransformFaceBox(x1, y1, x2, y2 float32, edits []AssetEdit, origW, origH int) (nx1, ny1, nx2, ny2 float32) {
	if len(edits) == 0 || origW <= 0 || origH <= 0 {
		return x1, y1, x2, y2
	}
	pts := []Point2D{
		{X: float64(x1) * float64(origW), Y: float64(y1) * float64(origH)},
		{X: float64(x2) * float64(origW), Y: float64(y2) * float64(origH)},
	}
	out, outW, outH := TransformEditPoints(pts, edits, origW, origH, false)
	if outW <= 0 || outH <= 0 {
		return x1, y1, x2, y2
	}
	minX := math.Min(out[0].X, out[1].X) / float64(outW)
	minY := math.Min(out[0].Y, out[1].Y) / float64(outH)
	maxX := math.Max(out[0].X, out[1].X) / float64(outW)
	maxY := math.Max(out[0].Y, out[1].Y) / float64(outH)
	return clamp01(minX), clamp01(minY), clamp01(maxX), clamp01(maxY)
}

// InverseTransformFaceBox maps a normalized face box drawn on an edited image
// back to the original image's normalized coordinates.
func InverseTransformFaceBox(x1, y1, x2, y2 float32, edits []AssetEdit, origW, origH int) (nx1, ny1, nx2, ny2 float32) {
	if len(edits) == 0 || origW <= 0 || origH <= 0 {
		return x1, y1, x2, y2
	}
	edW, edH := GetEditedDimensions(edits, origW, origH)
	if edW <= 0 || edH <= 0 {
		return x1, y1, x2, y2
	}
	pts := []Point2D{
		{X: float64(x1) * float64(edW), Y: float64(y1) * float64(edH)},
		{X: float64(x2) * float64(edW), Y: float64(y2) * float64(edH)},
	}
	out, _, _ := TransformEditPoints(pts, edits, origW, origH, true)
	minX := math.Min(out[0].X, out[1].X) / float64(origW)
	minY := math.Min(out[0].Y, out[1].Y) / float64(origH)
	maxX := math.Max(out[0].X, out[1].X) / float64(origW)
	maxY := math.Max(out[0].Y, out[1].Y) / float64(origH)
	return clamp01(minX), clamp01(minY), clamp01(maxX), clamp01(maxY)
}

// TransformOcrQuad maps a normalized 4-point OCR quad through edits.
func TransformOcrQuad(o AssetOcr, edits []AssetEdit, origW, origH int) AssetOcr {
	if len(edits) == 0 || origW <= 0 || origH <= 0 {
		return o
	}
	pts := []Point2D{
		{X: float64(o.X1) * float64(origW), Y: float64(o.Y1) * float64(origH)},
		{X: float64(o.X2) * float64(origW), Y: float64(o.Y2) * float64(origH)},
		{X: float64(o.X3) * float64(origW), Y: float64(o.Y3) * float64(origH)},
		{X: float64(o.X4) * float64(origW), Y: float64(o.Y4) * float64(origH)},
	}
	out, outW, outH := TransformEditPoints(pts, edits, origW, origH, false)
	if outW <= 0 || outH <= 0 {
		return o
	}
	o.X1, o.Y1 = clamp01(out[0].X/float64(outW)), clamp01(out[0].Y/float64(outH))
	o.X2, o.Y2 = clamp01(out[1].X/float64(outW)), clamp01(out[1].Y/float64(outH))
	o.X3, o.Y3 = clamp01(out[2].X/float64(outW)), clamp01(out[2].Y/float64(outH))
	o.X4, o.Y4 = clamp01(out[3].X/float64(outW)), clamp01(out[3].Y/float64(outH))
	return o
}

// CheckFaceVisibilityAfterEdits reports whether a normalized face box remains
// sufficiently visible (>= 30% of its transformed area inside [0,1]×[0,1])
// after applying non-destructive edits (ported from Immich media.service.ts).
func CheckFaceVisibilityAfterEdits(x1, y1, x2, y2 float32, edits []AssetEdit, origW, origH int) bool {
	if len(edits) == 0 || origW <= 0 || origH <= 0 {
		return true
	}
	pts := []Point2D{
		{X: float64(x1) * float64(origW), Y: float64(y1) * float64(origH)},
		{X: float64(x2) * float64(origW), Y: float64(y2) * float64(origH)},
	}
	out, outW, outH := TransformEditPoints(pts, edits, origW, origH, false)
	if outW <= 0 || outH <= 0 {
		return true
	}
	minX := math.Min(out[0].X, out[1].X) / float64(outW)
	maxX := math.Max(out[0].X, out[1].X) / float64(outW)
	minY := math.Min(out[0].Y, out[1].Y) / float64(outH)
	maxY := math.Max(out[0].Y, out[1].Y) / float64(outH)
	totalArea := (maxX - minX) * (maxY - minY)
	if totalArea <= 0 {
		return false
	}
	ix := math.Max(0, math.Min(1, maxX)-math.Max(0, minX))
	iy := math.Max(0, math.Min(1, maxY)-math.Max(0, minY))
	return (ix*iy)/totalArea >= 0.30
}

// CheckOcrVisibilityAfterEdits reports whether an OCR box's center remains
// inside the visible edited image bounds after applying edits.
func CheckOcrVisibilityAfterEdits(o AssetOcr, edits []AssetEdit, origW, origH int) bool {
	if len(edits) == 0 || origW <= 0 || origH <= 0 {
		return true
	}
	cx := float64(o.X1+o.X2+o.X3+o.X4) / 4.0 * float64(origW)
	cy := float64(o.Y1+o.Y2+o.Y3+o.Y4) / 4.0 * float64(origH)
	out, outW, outH := TransformEditPoints([]Point2D{{X: cx, Y: cy}}, edits, origW, origH, false)
	if outW <= 0 || outH <= 0 {
		return true
	}
	nx, ny := out[0].X/float64(outW), out[0].Y/float64(outH)
	return nx >= 0 && nx <= 1 && ny >= 0 && ny <= 1
}

// ShiftTakenAt applies an optional relative time shift (in minutes) and/or
// IANA timezone reinterpretation (e.g. "Asia/Tokyo") to an asset's capture time.
func ShiftTakenAt(takenAt time.Time, currentOffsetMin int, deltaMinutes int, ianaTZ string) (time.Time, int, string, error) {
	shifted := takenAt.UTC().Add(time.Duration(deltaMinutes) * time.Minute)
	offset := currentOffsetMin
	tzName := strings.TrimSpace(ianaTZ)
	if tzName != "" {
		loc, err := time.LoadLocation(tzName)
		if err != nil {
			return time.Time{}, 0, "", fmt.Errorf("%w: invalid timezone %q", ErrInvalid, tzName)
		}
		_, sec := shifted.In(loc).Zone()
		offset = sec / 60
	}
	return shifted, offset, tzName, nil
}

func clamp01(v float64) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return float32(v)
}

package main

import (
	"cmp"
	"encoding/json"
	"image"
	"math"
	"os"
	"slices"
	"strings"
)

// arcfaceDst is the canonical InsightFace / Immich 5-point landmark template
// for a 112x112 aligned face crop (left eye, right eye, nose, left mouth, right mouth).
var arcfaceDst = [5][2]float64{
	{38.2946, 51.6963},
	{73.5318, 51.5014},
	{56.0252, 71.7366},
	{41.5493, 92.3655},
	{70.7299, 92.2041},
}

// ============================================================================
// Pure-Go Umeyama 2D Similarity Transform & Face Alignment (InsightFace/Immich)
// ============================================================================

// svd2x2 computes the singular value decomposition A = U * diag(s0, s1) * V^T
// of a 2x2 real matrix A with s0 >= s1 >= 0.
func svd2x2(a [2][2]float64) (u [2][2]float64, s [2]float64, vt [2][2]float64) {
	// Form symmetric B = A^T A = [[p, r], [r, q]]
	p := a[0][0]*a[0][0] + a[1][0]*a[1][0]
	q := a[0][1]*a[0][1] + a[1][1]*a[1][1]
	r := a[0][0]*a[0][1] + a[1][0]*a[1][1]

	// Eigenvalues of B via closed-form quadratic.
	tr := p + q
	diff := p - q
	disc := math.Hypot(diff, 2*r)
	l0 := 0.5 * (tr + disc)
	l1 := 0.5 * (tr - disc)
	if l0 < 0 {
		l0 = 0
	}
	if l1 < 0 {
		l1 = 0
	}
	s[0] = math.Sqrt(l0)
	s[1] = math.Sqrt(l1)

	// Right singular vector v0 for l0.
	var vx, vy float64
	if math.Abs(r) > 1e-12 || math.Abs(p-l0) > 1e-12 {
		if math.Abs(l0-q) >= math.Abs(l0-p) {
			vx, vy = l0-q, r
		} else {
			vx, vy = r, l0-p
		}
		n := math.Hypot(vx, vy)
		if n > 1e-12 {
			vx /= n
			vy /= n
		} else {
			vx, vy = 1, 0
		}
	} else {
		vx, vy = 1, 0
	}
	// Orthonormal v1 = (-vy, vx)
	vt = [2][2]float64{
		{vx, vy},
		{-vy, vx},
	}

	// Left singular vectors u_i = (A * v_i) / s_i
	if s[0] > 1e-12 {
		u[0][0] = (a[0][0]*vx + a[0][1]*vy) / s[0]
		u[1][0] = (a[1][0]*vx + a[1][1]*vy) / s[0]
	} else {
		u[0][0], u[1][0] = 1, 0
	}
	if s[1] > 1e-12 {
		u[0][1] = (a[0][0]*(-vy) + a[0][1]*vx) / s[1]
		u[1][1] = (a[1][0]*(-vy) + a[1][1]*vx) / s[1]
	} else {
		u[0][1], u[1][1] = -u[1][0], u[0][0]
	}
	return u, s, vt
}

// umeyama2D computes the optimal 2D similarity matrix M = [a b tx; c d ty]
// (returned as [6]float64{a, b, tx, c, d, ty}) minimizing ||M*src_i - dst_i||^2
// without reflection, matching InsightFace & Immich's _ops.py umeyama().
func umeyama2D(src, dst [5][2]float64) ([6]float64, bool) {
	var srcMean, dstMean [2]float64
	for i := range 5 {
		srcMean[0] += src[i][0]
		srcMean[1] += src[i][1]
		dstMean[0] += dst[i][0]
		dstMean[1] += dst[i][1]
	}
	srcMean[0] /= 5
	srcMean[1] /= 5
	dstMean[0] /= 5
	dstMean[1] /= 5

	var cov [2][2]float64
	var srcVar float64
	for i := range 5 {
		sx := src[i][0] - srcMean[0]
		sy := src[i][1] - srcMean[1]
		dx := dst[i][0] - dstMean[0]
		dy := dst[i][1] - dstMean[1]
		srcVar += sx*sx + sy*sy
		cov[0][0] += dx * sx
		cov[0][1] += dx * sy
		cov[1][0] += dy * sx
		cov[1][1] += dy * sy
	}
	if srcVar < 1e-9 {
		return [6]float64{}, false
	}
	for i := range 2 {
		for j := range 2 {
			cov[i][j] /= 5.0
		}
	}

	u, s, vt := svd2x2(cov)
	// Ensure proper rotation (det(U * V^T) == +1).
	uv00 := u[0][0]*vt[0][0] + u[0][1]*vt[1][0]
	uv01 := u[0][0]*vt[0][1] + u[0][1]*vt[1][1]
	uv10 := u[1][0]*vt[0][0] + u[1][1]*vt[1][0]
	uv11 := u[1][0]*vt[0][1] + u[1][1]*vt[1][1]
	detUV := uv00*uv11 - uv01*uv10
	d := 1.0
	if detUV < 0 {
		d = -1.0
	}
	// R = U * diag(1, d) * V^T
	r00 := u[0][0]*vt[0][0] + u[0][1]*d*vt[1][0]
	r01 := u[0][0]*vt[0][1] + u[0][1]*d*vt[1][1]
	r10 := u[1][0]*vt[0][0] + u[1][1]*d*vt[1][0]
	r11 := u[1][0]*vt[0][1] + u[1][1]*d*vt[1][1]

	scale := (s[0] + d*s[1]) / (srcVar / 5.0)
	a := scale * r00
	b := scale * r01
	c := scale * r10
	e := scale * r11
	tx := dstMean[0] - (a*srcMean[0] + b*srcMean[1])
	ty := dstMean[1] - (c*srcMean[0] + e*srcMean[1])
	return [6]float64{a, b, tx, c, e, ty}, true
}

// bilinearRGB samples img at floating-point pixel coordinates (fx, fy) in
// image bounds coordinates, returning RGB in [0, 255].
func bilinearRGB(img image.Image, fx, fy float64) (r, g, b float32) {
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if fx < 0 || fy < 0 || fx > float64(w-1) || fy > float64(h-1) {
		return 0, 0, 0
	}
	x0 := int(math.Floor(fx))
	y0 := int(math.Floor(fy))
	x1 := min(x0+1, w-1)
	y1 := min(y0+1, h-1)
	dx := fx - float64(x0)
	dy := fy - float64(y0)
	w00 := (1 - dx) * (1 - dy)
	w10 := dx * (1 - dy)
	w01 := (1 - dx) * dy
	w11 := dx * dy

	r00, g00, b00, _ := img.At(bounds.Min.X+x0, bounds.Min.Y+y0).RGBA()
	r10, g10, b10, _ := img.At(bounds.Min.X+x1, bounds.Min.Y+y0).RGBA()
	r01, g01, b01, _ := img.At(bounds.Min.X+x0, bounds.Min.Y+y1).RGBA()
	r11, g11, b11, _ := img.At(bounds.Min.X+x1, bounds.Min.Y+y1).RGBA()

	rf := w00*float64(r00>>8) + w10*float64(r10>>8) + w01*float64(r01>>8) + w11*float64(r11>>8)
	gf := w00*float64(g00>>8) + w10*float64(g10>>8) + w01*float64(g01>>8) + w11*float64(g11>>8)
	bf := w00*float64(b00>>8) + w10*float64(b10>>8) + w01*float64(b01>>8) + w11*float64(b11>>8)
	return float32(rf), float32(gf), float32(bf)
}

// alignFaceToCHW warps img using the 5-point facial landmarks onto ARCFACE_DST
// (112x112) via Umeyama similarity alignment and writes an OpenCV BGR CHW
// float32 tensor normalized by (v - 127.5) / 127.5.
func alignFaceToCHW(img image.Image, kps [5][2]float64, outW, outH int) ([]float32, bool) {
	m, ok := umeyama2D(kps, arcfaceDst)
	if !ok {
		return nil, false
	}
	// Invert 2x2 linear part [a b; c e] to map destination (dx, dy) -> source (sx, sy).
	det := m[0]*m[4] - m[1]*m[3]
	if math.Abs(det) < 1e-12 {
		return nil, false
	}
	invA := m[4] / det
	invB := -m[1] / det
	invC := -m[3] / det
	invE := m[0] / det

	out := make([]float32, 3*outW*outH)
	plane := outW * outH
	for y := range outH {
		dy := float64(y) - m[5]
		for x := range outW {
			dx := float64(x) - m[2]
			sx := invA*dx + invB*dy
			sy := invC*dx + invE*dy
			r, g, b := bilinearRGB(img, sx, sy)
			idx := y*outW + x
			// OpenCV BGR order: C0=B, C1=G, C2=R.
			out[idx] = (b - 127.5) / 127.5
			out[plane+idx] = (g - 127.5) / 127.5
			out[2*plane+idx] = (r - 127.5) / 127.5
		}
	}
	return out, true
}

// letterboxToCHW scales img preserving aspect ratio into the top-left of a
// detSize x detSize black canvas (matching InsightFace SCRFD), emitting an
// OpenCV BGR CHW float32 tensor normalized by (v - 127.5) / 128.0.
func letterboxToCHW(img image.Image, detSize int) (tensor []float32, scale float32, origW, origH int) {
	b := img.Bounds()
	origW, origH = b.Dx(), b.Dy()
	if origW <= 0 || origH <= 0 {
		return make([]float32, 3*detSize*detSize), 1, 1, 1
	}
	sc := math.Min(float64(detSize)/float64(origW), float64(detSize)/float64(origH))
	newW := max(1, min(detSize, int(math.Round(float64(origW)*sc))))
	newH := max(1, min(detSize, int(math.Round(float64(origH)*sc))))

	out := make([]float32, 3*detSize*detSize)
	plane := detSize * detSize
	const padVal float32 = -127.5 / 128.0
	for i := range out {
		out[i] = padVal
	}
	for y := range newH {
		sy := (float64(y)+0.5)/sc - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(origH-1) {
			sy = float64(origH - 1)
		}
		for x := range newW {
			sx := (float64(x)+0.5)/sc - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(origW-1) {
				sx = float64(origW - 1)
			}
			r, g, bl := bilinearRGB(img, sx, sy)
			idx := y*detSize + x
			out[idx] = (bl - 127.5) / 128.0
			out[plane+idx] = (g - 127.5) / 128.0
			out[2*plane+idx] = (r - 127.5) / 128.0
		}
	}
	return out, float32(sc), origW, origH
}

// ============================================================================
// PP-OCRv5 Geometry: 32-Aligned Resize, Rotated Min-Area Box, Perspective Warp
// ============================================================================

type ocrQuad struct {
	// 4 clockwise points in pixel coordinates: TL, TR, BR, BL.
	pts   [4][2]float32
	score float32
}

// ocrResizeDims computes aspect-preserving dimensions divisible by 32 for
// PP-OCRv5 detection (ported from Immich ocr/detection.py).
func ocrResizeDims(w, h, maxRes int) (int, int) {
	if maxRes <= 0 {
		maxRes = 736
	}
	minSide := min(w, h)
	ratio := 1.0
	if minSide > maxRes {
		ratio = float64(maxRes) / float64(minSide)
	}
	round32 := func(v float64) int {
		r := int(math.Round(v/32.0)) * 32
		if r < 32 {
			r = 32
		}
		if r > 1536 {
			r = 1536
		}
		return r
	}
	return round32(float64(w) * ratio), round32(float64(h) * ratio)
}

type pt2 struct{ x, y float64 }

// convexHull computes Andrew's monotone chain convex hull for a set of 2D points.
func convexHull(pts []pt2) []pt2 {
	if len(pts) <= 3 {
		return pts
	}
	sorted := slices.Clone(pts)
	slices.SortFunc(sorted, func(a, b pt2) int {
		if c := cmp.Compare(a.x, b.x); c != 0 {
			return c
		}
		return cmp.Compare(a.y, b.y)
	})
	cross := func(o, a, b pt2) float64 {
		return (a.x-o.x)*(b.y-o.y) - (a.y-o.y)*(b.x-o.x)
	}
	lower := make([]pt2, 0, len(sorted))
	for _, p := range sorted {
		for len(lower) >= 2 && cross(lower[len(lower)-2], lower[len(lower)-1], p) <= 0 {
			lower = lower[:len(lower)-1]
		}
		lower = append(lower, p)
	}
	upper := make([]pt2, 0, len(sorted))
	for i := len(sorted) - 1; i >= 0; i-- {
		p := sorted[i]
		for len(upper) >= 2 && cross(upper[len(upper)-2], upper[len(upper)-1], p) <= 0 {
			upper = upper[:len(upper)-1]
		}
		upper = append(upper, p)
	}
	return append(lower[:len(lower)-1], upper[:len(upper)-1]...)
}

// minAreaRectUnclipped computes the minimum-area oriented rectangle around a
// set of boundary points, grows it by DBNet unclip_ratio, and returns the 4
// corners ordered clockwise (TL, TR, BR, BL) along with the shortest side.
func minAreaRectUnclipped(pts []pt2, unclipRatio float64) ([4][2]float32, float64) {
	hull := convexHull(pts)
	if len(hull) < 3 {
		minX, maxX := pts[0].x, pts[0].x
		minY, maxY := pts[0].y, pts[0].y
		for _, p := range pts[1:] {
			minX, maxX = min(minX, p.x), max(maxX, p.x)
			minY, maxY = min(minY, p.y), max(maxY, p.y)
		}
		w, h := maxX-minX, maxY-minY
		grow := 0.0
		if w+h > 0 {
			grow = w * h * unclipRatio / (w + h) * 0.5
		}
		return [4][2]float32{
			{float32(minX - grow), float32(minY - grow)},
			{float32(maxX + grow), float32(minY - grow)},
			{float32(maxX + grow), float32(maxY + grow)},
			{float32(minX - grow), float32(maxY + grow)},
		}, min(w, h) + 2*grow
	}

	bestArea := math.MaxFloat64
	var bestCorners [4]pt2
	var bestW, bestH float64

	for i := range hull {
		p0 := hull[i]
		p1 := hull[(i+1)%len(hull)]
		ex, ey := p1.x-p0.x, p1.y-p0.y
		el := math.Hypot(ex, ey)
		if el < 1e-9 {
			continue
		}
		ux, uy := ex/el, ey/el
		vx, vy := -uy, ux

		minU, maxU := math.MaxFloat64, -math.MaxFloat64
		minV, maxV := math.MaxFloat64, -math.MaxFloat64
		for _, p := range hull {
			pu := p.x*ux + p.y*uy
			pv := p.x*vx + p.y*vy
			if pu < minU {
				minU = pu
			}
			if pu > maxU {
				maxU = pu
			}
			if pv < minV {
				minV = pv
			}
			if pv > maxV {
				maxV = pv
			}
		}
		w := maxU - minU
		h := maxV - minV
		area := w * h
		if area < bestArea {
			bestArea = area
			bestW, bestH = w, h
			grow := 0.0
			if w+h > 0 {
				grow = w * h * unclipRatio / (w + h) * 0.5
			}
			u0, u1 := minU-grow, maxU+grow
			v0, v1 := minV-grow, maxV+grow
			bestCorners = [4]pt2{
				{u0*ux + v0*vx, u0*uy + v0*vy},
				{u1*ux + v0*vx, u1*uy + v0*vy},
				{u1*ux + v1*vx, u1*uy + v1*vy},
				{u0*ux + v1*vx, u0*uy + v1*vy},
			}
		}
	}

	var raw [4][2]float32
	for i := range 4 {
		raw[i] = [2]float32{float32(bestCorners[i].x), float32(bestCorners[i].y)}
	}
	growTotal := 0.0
	if bestW+bestH > 0 {
		growTotal = bestW * bestH * unclipRatio / (bestW + bestH)
	}
	return orderPointsClockwise(raw), min(bestW, bestH) + growTotal
}

// orderPointsClockwise sorts 4 quad corners into [TL, TR, BR, BL] (exact port
// of Immich ocr/postprocess.py order_points_clockwise).
func orderPointsClockwise(pts [4][2]float32) [4][2]float32 {
	p := pts
	// Sort by X ascending.
	for i := range 4 {
		for j := i + 1; j < 4; j++ {
			if p[j][0] < p[i][0] {
				p[i], p[j] = p[j], p[i]
			}
		}
	}
	left0, left1 := p[0], p[1]
	if left0[1] > left1[1] {
		left0, left1 = left1, left0
	}
	right0, right1 := p[2], p[3]
	if right0[1] > right1[1] {
		right0, right1 = right1, right0
	}
	return [4][2]float32{left0, right0, right1, left1}
}

// sortOCRReadingOrder orders detected text quads top-to-bottom, grouping lines
// within 10px vertical delta and sorting left-to-right inside each line (exact
// port of Immich ocr/detection.py reading_order).
func sortOCRReadingOrder(quads []ocrQuad) []ocrQuad {
	if len(quads) <= 1 {
		return quads
	}
	ySorted := slices.Clone(quads)
	slices.SortStableFunc(ySorted, func(a, b ocrQuad) int {
		return cmp.Compare(a.pts[0][1], b.pts[0][1])
	})
	type indexed struct {
		q    ocrQuad
		line int
	}
	items := make([]indexed, len(ySorted))
	line := 0
	for i, q := range ySorted {
		if i > 0 && (q.pts[0][1]-ySorted[i-1].pts[0][1]) >= 10 {
			line++
		}
		items[i] = indexed{q: q, line: line}
	}
	slices.SortStableFunc(items, func(a, b indexed) int {
		if c := cmp.Compare(a.line, b.line); c != 0 {
			return c
		}
		return cmp.Compare(a.q.pts[0][0], b.q.pts[0][0])
	})
	out := make([]ocrQuad, len(items))
	for i, it := range items {
		out[i] = it.q
	}
	return out
}

// solvePerspective8x8 computes the 8 homography coefficients mapping dst rectangle
// corners [(0,0),(W,0),(W,H),(0,H)] to source quad corners [TL,TR,BR,BL] so
// sampling at output (x,y) maps to source (u,v) = ((h0*x+h1*y+h2)/d, (h3*x+h4*y+h5)/d).
func solvePerspective8x8(w, h float64, quad [4][2]float32) ([8]float64, bool) {
	src := [4][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}}
	var a [8][9]float64 // augmented matrix [A | b]
	for i := range 4 {
		x, y := src[i][0], src[i][1]
		u, v := float64(quad[i][0]), float64(quad[i][1])
		r0, r1 := 2*i, 2*i+1
		a[r0] = [9]float64{x, y, 1, 0, 0, 0, -u * x, -u * y, u}
		a[r1] = [9]float64{0, 0, 0, x, y, 1, -v * x, -v * y, v}
	}
	// Gaussian elimination with partial pivoting.
	for col := range 8 {
		pivot := col
		for row := col + 1; row < 8; row++ {
			if math.Abs(a[row][col]) > math.Abs(a[pivot][col]) {
				pivot = row
			}
		}
		if math.Abs(a[pivot][col]) < 1e-12 {
			return [8]float64{}, false
		}
		a[col], a[pivot] = a[pivot], a[col]
		div := a[col][col]
		for j := col; j < 9; j++ {
			a[col][j] /= div
		}
		for row := range 8 {
			if row == col {
				continue
			}
			f := a[row][col]
			if f == 0 {
				continue
			}
			for j := col; j < 9; j++ {
				a[row][j] -= f * a[col][j]
			}
		}
	}
	var coeffs [8]float64
	for i := range 8 {
		coeffs[i] = a[i][8]
	}
	return coeffs, true
}

// warpOCRQuadToCHW perspective-deskews a rotated text quad, auto-rotates
// vertical text (h*2 >= w*3) by 90° CCW, resizes to recH x resizedW, right-pads
// to batchW with 0.0, and writes an OpenCV BGR CHW float32 tensor in [-1, 1].
func warpOCRQuadToCHW(img image.Image, quad [4][2]float32, recH int) (tensor []float32, batchW int, ok bool) {
	dist := func(a, b [2]float32) float64 {
		return math.Hypot(float64(b[0]-a[0]), float64(b[1]-a[1]))
	}
	cropW := max(1.0, max(dist(quad[0], quad[1]), dist(quad[3], quad[2])))
	cropH := max(1.0, max(dist(quad[0], quad[3]), dist(quad[1], quad[2])))

	coeffs, solved := solvePerspective8x8(cropW, cropH, quad)
	if !solved {
		return nil, 0, false
	}

	upright := cropH*2.0 >= cropW*3.0
	effW, effH := cropW, cropH
	if upright {
		effW, effH = cropH, cropW
	}
	ratio := effW / max(1.0, effH)
	resizedW := max(1, min(640, int(math.Ceil(float64(recH)*ratio))))
	batchW = min(640, max(48, int(math.Ceil(float64(resizedW)*1.25))))
	if resizedW > batchW {
		resizedW = batchW
	}

	out := make([]float32, 3*recH*batchW) // zero-padded past resizedW (0.0 in [-1,1])
	plane := recH * batchW
	for y := range recH {
		ty := (float64(y) + 0.5) / float64(recH)
		for x := range resizedW {
			tx := (float64(x) + 0.5) / float64(resizedW)
			var cx, cy float64
			if upright {
				// Rotate 90° CCW: (tx, ty) in rotated view maps to (cx, cy) in upright box.
				cx = (1.0 - ty) * cropW
				cy = tx * cropH
			} else {
				cx = tx * cropW
				cy = ty * cropH
			}
			denom := coeffs[6]*cx + coeffs[7]*cy + 1.0
			if math.Abs(denom) < 1e-9 {
				continue
			}
			sx := (coeffs[0]*cx + coeffs[1]*cy + coeffs[2]) / denom
			sy := (coeffs[3]*cx + coeffs[4]*cy + coeffs[5]) / denom
			r, g, b := bilinearRGB(img, sx, sy)
			idx := y*batchW + x
			// OpenCV BGR: (v / 127.5) - 1.0
			out[idx] = b/127.5 - 1.0
			out[plane+idx] = g/127.5 - 1.0
			out[2*plane+idx] = r/127.5 - 1.0
		}
	}
	return out, batchW, true
}

// ============================================================================
// CLIP / SigLIP2 Preprocessing Config & NLLB FLORES-200 Prefixing
// ============================================================================

type clipPreprocessCfg struct {
	Size       int        `json:"size"`
	ResizeMode string     `json:"resize_mode"` // "shortest" (default) or "squash"
	Mean       [3]float32 `json:"mean"`
	Std        [3]float32 `json:"std"`
}

func loadCLIPPreprocessCfg(path string, defaultSize int) clipPreprocessCfg {
	cfg := clipPreprocessCfg{
		Size:       defaultSize,
		ResizeMode: "shortest",
		Mean:       [3]float32{0.5, 0.5, 0.5},
		Std:        [3]float32{0.5, 0.5, 0.5},
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	var parsed struct {
		Size       json.RawMessage `json:"size"`
		ResizeMode string          `json:"resize_mode"`
		Mean       []float32       `json:"mean"`
		Std        []float32       `json:"std"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return cfg
	}
	var single int
	if json.Unmarshal(parsed.Size, &single) == nil && single > 0 {
		cfg.Size = single
	} else {
		var pair []int
		if json.Unmarshal(parsed.Size, &pair) == nil && len(pair) > 0 && pair[0] > 0 {
			cfg.Size = pair[0]
		}
	}
	if parsed.ResizeMode != "" {
		cfg.ResizeMode = parsed.ResizeMode
	}
	if len(parsed.Mean) == 3 {
		copy(cfg.Mean[:], parsed.Mean)
	}
	if len(parsed.Std) == 3 && parsed.Std[0] > 0 && parsed.Std[1] > 0 && parsed.Std[2] > 0 {
		copy(cfg.Std[:], parsed.Std)
	}
	return cfg
}

// imageCLIPPreprocessToCHW implements OpenCLIP/SigLIP2 visual preprocessing:
// "shortest" scales shortest edge to Size then center-crops Size×Size;
// "squash" resizes directly to Size×Size, with bilinear interpolation and
// model-specific RGB mean/std normalization.
func imageCLIPPreprocessToCHW(img image.Image, cfg clipPreprocessCfg) []float32 {
	b := img.Bounds()
	bw, bh := float64(b.Dx()), float64(b.Dy())
	size := cfg.Size
	if size <= 0 {
		size = 256
	}
	out := make([]float32, 3*size*size)
	plane := size * size

	if cfg.ResizeMode == "squash" || bw <= 0 || bh <= 0 {
		for y := range size {
			sy := (float64(y)+0.5)*bh/float64(size) - 0.5
			sy = max(0, min(bh-1, sy))
			for x := range size {
				sx := (float64(x)+0.5)*bw/float64(size) - 0.5
				sx = max(0, min(bw-1, sx))
				r, g, bl := bilinearRGB(img, sx, sy)
				idx := y*size + x
				out[idx] = (r/255.0 - cfg.Mean[0]) / cfg.Std[0]
				out[plane+idx] = (g/255.0 - cfg.Mean[1]) / cfg.Std[1]
				out[2*plane+idx] = (bl/255.0 - cfg.Mean[2]) / cfg.Std[2]
			}
		}
		return out
	}

	// "shortest": scale shortest side to size, then center crop size×size.
	scale := float64(size) / min(bw, bh)
	scaledW := bw * scale
	scaledH := bh * scale
	offX := (scaledW - float64(size)) * 0.5
	offY := (scaledH - float64(size)) * 0.5
	for y := range size {
		sy := (float64(y)+offY+0.5)/scale - 0.5
		sy = max(0, min(bh-1, sy))
		for x := range size {
			sx := (float64(x)+offX+0.5)/scale - 0.5
			sx = max(0, min(bw-1, sx))
			r, g, bl := bilinearRGB(img, sx, sy)
			idx := y*size + x
			out[idx] = (r/255.0 - cfg.Mean[0]) / cfg.Std[0]
			out[plane+idx] = (g/255.0 - cfg.Mean[1]) / cfg.Std[1]
			out[2*plane+idx] = (bl/255.0 - cfg.Mean[2]) / cfg.Std[2]
		}
	}
	return out
}

// weblateToFlores200 maps BCP-47 / Weblate language tags to FLORES-200 codes
// for NLLB-CLIP multilingual text encoders (ported from Immich constants).
var weblateToFlores200 = map[string]string{
	"en":      "eng_Latn",
	"zh":      "zho_Hans",
	"zh-cn":   "zho_Hans",
	"zh-hans": "zho_Hans",
	"zh-sg":   "zho_Hans",
	"zh-tw":   "zho_Hant",
	"zh-hk":   "zho_Hant",
	"zh-hant": "zho_Hant",
	"ja":      "jpn_Jpan",
	"ko":      "kor_Hang",
	"fr":      "fra_Latn",
	"de":      "deu_Latn",
	"es":      "spa_Latn",
	"it":      "ita_Latn",
	"pt":      "por_Latn",
	"ru":      "rus_Cyrl",
	"ar":      "arb_Arab",
	"hi":      "hin_Deva",
	"th":      "tha_Thai",
	"vi":      "vie_Latn",
	"nl":      "nld_Latn",
	"pl":      "pol_Latn",
	"tr":      "tur_Latn",
	"uk":      "ukr_Cyrl",
	"id":      "ind_Latn",
}

func flores200Prefix(modelName, lang string) string {
	if !strings.HasPrefix(strings.ToLower(modelName), "nllb") {
		return ""
	}
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-"))
	if code, ok := weblateToFlores200[norm]; ok {
		return code
	}
	if base, _, ok := strings.Cut(norm, "-"); ok {
		if code, ok := weblateToFlores200[base]; ok {
			return code
		}
	}
	return "eng_Latn"
}

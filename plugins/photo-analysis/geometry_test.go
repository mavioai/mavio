package main

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"
)

func TestUmeyama2DExactSimilarityRecovery(t *testing.T) {
	// Generate source landmarks by applying a known similarity transform
	// (scale=2.5, rotate=25°, translate=(120, 85)) to arcfaceDst, then verify
	// umeyama2D maps src back onto arcfaceDst with sub-pixel accuracy (<1e-4).
	angle := 25.0 * math.Pi / 180.0
	sc := 2.5
	tx, ty := 120.0, 85.0
	cosA, sinA := math.Cos(angle), math.Sin(angle)

	var src [5][2]float64
	for i, pt := range arcfaceDst {
		src[i][0] = sc*(cosA*pt[0]-sinA*pt[1]) + tx
		src[i][1] = sc*(sinA*pt[0]+cosA*pt[1]) + ty
	}

	m, ok := umeyama2D(src, arcfaceDst)
	if !ok {
		t.Fatalf("umeyama2D returned ok=false")
	}
	for i := range 5 {
		gotX := m[0]*src[i][0] + m[1]*src[i][1] + m[2]
		gotY := m[3]*src[i][0] + m[4]*src[i][1] + m[5]
		if math.Abs(gotX-arcfaceDst[i][0]) > 1e-4 || math.Abs(gotY-arcfaceDst[i][1]) > 1e-4 {
			t.Fatalf("pt %d: mapped = (%.4f, %.4f), want = (%.4f, %.4f)",
				i, gotX, gotY, arcfaceDst[i][0], arcfaceDst[i][1])
		}
	}
}

func TestSCRFDLetterboxAndLandmarksDecode(t *testing.T) {
	// Simulate a 1280x640 (2:1) landscape image letterboxed into 640x640 (scale=0.5).
	img := image.NewRGBA(image.Rect(0, 0, 1280, 640))
	tensor, scale, ow, oh := letterboxToCHW(img, 640)
	if len(tensor) != 3*640*640 || math.Abs(float64(scale)-0.5) > 1e-4 || ow != 1280 || oh != 640 {
		t.Fatalf("letterboxToCHW = (len=%d, scale=%.3f, %dx%d)", len(tensor), scale, ow, oh)
	}

	// Build minimal 3-stride SCRFD heads with 1 high-confidence face on stride 32 (20x20 grid, 2 anchors).
	makeHead := func(n, dim int) ortTensorOut {
		return ortTensorOut{Data: make([]float32, n*dim), Shape: []int64{int64(n), int64(dim)}}
	}
	s8, b8, k8 := makeHead(80*80*2, 1), makeHead(80*80*2, 4), makeHead(80*80*2, 10)
	s16, b16, k16 := makeHead(40*40*2, 1), makeHead(40*40*2, 4), makeHead(40*40*2, 10)
	s32, b32, k32 := makeHead(20*20*2, 1), makeHead(20*20*2, 4), makeHead(20*20*2, 10)

	// Anchor at row=5, col=10 -> center (320, 160) in 640x640 letterbox -> (640, 320) in 1280x640!
	cell := 5*20 + 10
	idx := cell * 2
	s32.Data[idx] = 0.95
	b32.Data[idx*4+0] = 2.0 // d0=64 -> x1=256 (0.4 of 640)
	b32.Data[idx*4+1] = 2.0 // d1=64 -> y1=96  (0.3 of 320)
	b32.Data[idx*4+2] = 2.0 // d2=64 -> x2=384 (0.6 of 640)
	b32.Data[idx*4+3] = 2.0 // d3=64 -> y2=224 (0.7 of 320)
	// Place left eye landmark at offset (-0.5, -0.5) * 32 = (-16, -16) -> canvas (304, 144) -> orig (608, 288).
	k32.Data[idx*10+0] = -0.5
	k32.Data[idx*10+1] = -0.5

	boxes := decodeSCRFDLetterbox([]ortTensorOut{s8, s16, s32, b8, b16, b32, k8, k16, k32}, 640, scale, ow, oh, 0.65)
	if len(boxes) != 1 {
		t.Fatalf("decodeSCRFDLetterbox len = %d, want 1", len(boxes))
	}
	fb := boxes[0]
	if !fb.hasKPS {
		t.Fatalf("expected hasKPS = true")
	}
	if math.Abs(float64(fb.x1)-0.4) > 1e-3 || math.Abs(float64(fb.y1)-0.3) > 1e-3 ||
		math.Abs(float64(fb.x2)-0.6) > 1e-3 || math.Abs(float64(fb.y2)-0.7) > 1e-3 {
		t.Fatalf("normalized bbox = (%.3f,%.3f)-(%.3f,%.3f), want (0.4,0.3)-(0.6,0.7)", fb.x1, fb.y1, fb.x2, fb.y2)
	}
	if math.Abs(fb.kps[0][0]-608) > 0.5 || math.Abs(fb.kps[0][1]-288) > 0.5 {
		t.Fatalf("kps[0] = (%.1f, %.1f), want (608, 288)", fb.kps[0][0], fb.kps[0][1])
	}
}

func TestOCRGeometryReadingOrderAndVerticalAutoRotate(t *testing.T) {
	// 1. 32-aligned resize preserves aspect ratio.
	w, h := ocrResizeDims(1920, 1080, 736)
	if w%32 != 0 || h%32 != 0 || w <= h {
		t.Fatalf("ocrResizeDims(1920,1080,736) = (%d,%d)", w, h)
	}

	// 2. Reading order sorts top-to-bottom, left-to-right within same line (<10px delta).
	quads := []ocrQuad{
		{pts: [4][2]float32{{200, 100}, {250, 100}, {250, 120}, {200, 120}}, score: 0.9}, // line 2 right
		{pts: [4][2]float32{{150, 12}, {220, 12}, {220, 32}, {150, 32}}, score: 0.9},     // line 1 right (y=12 vs y=10)
		{pts: [4][2]float32{{20, 10}, {100, 10}, {100, 30}, {20, 30}}, score: 0.9},       // line 1 left
		{pts: [4][2]float32{{30, 102}, {110, 102}, {110, 122}, {30, 122}}, score: 0.9},   // line 2 left
	}
	ordered := sortOCRReadingOrder(quads)
	if ordered[0].pts[0][0] != 20 || ordered[1].pts[0][0] != 150 || ordered[2].pts[0][0] != 30 || ordered[3].pts[0][0] != 200 {
		t.Fatalf("reading order mismatch: x0s = [%.0f, %.0f, %.0f, %.0f], want [20, 150, 30, 200]",
			ordered[0].pts[0][0], ordered[1].pts[0][0], ordered[2].pts[0][0], ordered[3].pts[0][0])
	}

	// 3. Perspective deskew + vertical text auto-rotation (h=200, w=40 -> h*2 >= w*3).
	img := image.NewRGBA(image.Rect(0, 0, 300, 300))
	for y := range 300 {
		for x := range 300 {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	vertQuad := [4][2]float32{{50, 20}, {90, 20}, {90, 220}, {50, 220}}
	tensor, batchW, ok := warpOCRQuadToCHW(img, vertQuad, 48)
	if !ok || batchW < 200 || len(tensor) != 3*48*batchW {
		t.Fatalf("warpOCRQuadToCHW(vertical) = (ok=%v, batchW=%d, len=%d)", ok, batchW, len(tensor))
	}
}

func TestCLIPPreprocessAndFlores200(t *testing.T) {
	if got := flores200Prefix("nllb-clip-base-siglip__v1", "zh-Hans"); got != "zho_Hans" {
		t.Fatalf("flores200Prefix(zh-Hans) = %q, want zho_Hans", got)
	}
	if got := flores200Prefix("nllb-clip-base-siglip__v1", "ja-JP"); got != "jpn_Jpan" {
		t.Fatalf("flores200Prefix(ja-JP) = %q, want jpn_Jpan", got)
	}
	if got := flores200Prefix("ViT-B-16-SigLIP2-256", "zh-Hans"); got != "" {
		t.Fatalf("non-nllb model got prefix %q, want empty", got)
	}

	// Wide 400x200 image with white center square and black borders: "shortest"
	// mode should center-crop and yield all +1.0 values in the 32x32 output!
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for y := range 200 {
		for x := 100; x < 300; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	cfg := clipPreprocessCfg{Size: 32, ResizeMode: "shortest", Mean: [3]float32{0.5, 0.5, 0.5}, Std: [3]float32{0.5, 0.5, 0.5}}
	out := imageCLIPPreprocessToCHW(img, cfg)
	if len(out) != 3*32*32 {
		t.Fatalf("len = %d, want %d", len(out), 3*32*32)
	}
	// Edge pixel (0,0) in center-cropped square should be white (+1.0), NOT black (-1.0)!
	if out[0] < 0.9 {
		t.Fatalf("center crop corner pixel = %.3f, want ~1.0", out[0])
	}
}

func TestBirthDateAwareFaceClustering(t *testing.T) {
	babyBirth := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC).Unix()
	oldPhoto := time.Date(2018, 5, 1, 0, 0, 0, 0, time.UTC).Unix()
	recentPhoto := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

	vec := []float32{1, 0, 0, 0}
	samples := []faceSample{
		{FaceID: "f-baby-known", PersonID: "p-baby", Embedding: vec, BirthDateUnix: babyBirth},
		{FaceID: "f-parent-2018", Embedding: vec, TakenAtUnix: oldPhoto},
		{FaceID: "f-baby-2025", Embedding: vec, TakenAtUnix: recentPhoto},
	}
	clusters := clusterFacesDBSCAN(samples, 0.5, 3)
	if len(clusters) != 1 || clusters[0].PersonID != "p-baby" {
		t.Fatalf("clusters = %+v, want 1 cluster for p-baby", clusters)
	}
	if len(clusters[0].FaceIDs) != 1 || clusters[0].FaceIDs[0] != "f-baby-2025" {
		t.Fatalf("matched faces = %v, want only [f-baby-2025] (must reject 2018 pre-birth face)", clusters[0].FaceIDs)
	}
}

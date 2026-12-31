package core_test

import (
	"math"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

func TestComputeLocalDateFieldsAndLeapDay(t *testing.T) {
	// 2026-07-15 17:30 UTC in Tokyo (+09:00 = +540m) is 2026-07-16 02:30 local.
	utc := time.Date(2026, 7, 15, 17, 30, 0, 0, time.UTC)
	date, month := core.ComputeLocalDateFields(utc, 540)
	if date != 20260716 || month != 202607 {
		t.Fatalf("got = (%d, %d), want = (20260716, 202607)", date, month)
	}
	// Same instant in New York (-04:00 = -240m) is 2026-07-15 13:30 local.
	dateNY, monthNY := core.ComputeLocalDateFields(utc, -240)
	if dateNY != 20260715 || monthNY != 202607 {
		t.Fatalf("got = (%d, %d), want = (20260715, 202607)", dateNY, monthNY)
	}

	// Ported from Immich date.spec.ts
	if !core.IsLeapDayObserved(2025, 2, 28) {
		t.Errorf("2025-02-28 should observe leap day")
	}
	if core.IsLeapDayObserved(2024, 2, 28) {
		t.Errorf("2024-02-28 (leap year) should not observe leap day on 28th")
	}
	if core.IsLeapDayObserved(2025, 3, 1) {
		t.Errorf("2025-03-01 should not observe leap day")
	}

	// Baby age calculation
	birth := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	y, m, ok := core.CalculateAge(birth, time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC))
	if !ok || y != 2 || m != 4 {
		t.Fatalf("got = (%d, %d, %v), want = (2, 4, true)", y, m, ok)
	}
	if _, _, ok := core.CalculateAge(birth, time.Date(2024, 3, 14, 0, 0, 0, 0, time.UTC)); ok {
		t.Fatalf("expected ok=false before birth date")
	}
}

func TestRenderStorageTemplate(t *testing.T) {
	assetID := core.NewID()
	meta := core.StorageTemplateMeta{
		TakenAt:            time.Date(2026, 2, 3, 4, 56, 5, 0, time.UTC),
		LocalOffsetMinutes: 0,
		Filename:           "IMG_56437",
		Extension:          "HEIC",
		AlbumName:          "Tokyo Trip",
		Make:               "Apple",
		Model:              "iPhone 16 Pro",
		LensModel:          "Main 24mm",
		AssetID:            assetID,
	}

	tests := []struct {
		name string
		tmpl string
		meta core.StorageTemplateMeta
		want string
	}{
		{"default", "", meta, "2026/2026-02/IMG_56437.heic"},
		{"ymd", "{{y}}/{{y}}-{{MM}}-{{dd}}/{{filename}}", meta, "2026/2026-02-03/IMG_56437.heic"},
		{"album present", "{{y}}/{{#if album}}{{album}}{{else}}Other/{{MM}}{{/if}}/{{filename}}", meta, "2026/Tokyo Trip/IMG_56437.heic"},
		{
			"album absent",
			"{{y}}/{{#if album}}{{album}}{{else}}Other/{{MM}}{{/if}}/{{filename}}",
			func() core.StorageTemplateMeta { c := meta; c.AlbumName = ""; return c }(),
			"2026/Other/02/IMG_56437.heic",
		},
		{"camera", "{{make}}/{{model}}/{{filename}}", meta, "Apple/iPhone 16 Pro/IMG_56437.heic"},
		{
			"traversal sanitized",
			"{{y}}/{{album}}/{{filename}}",
			func() core.StorageTemplateMeta {
				c := meta
				c.AlbumName = "../../etc/passwd"
				c.Filename = "../secret"
				return c
			}(),
			"2026/____etc_passwd/__secret.heic",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := core.RenderStorageTemplate(tt.tmpl, tt.meta)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got = %q, want = %q", got, tt.want)
			}
		})
	}
}

// Ported from Immich server/src/utils/duplicate.spec.ts.
func TestSuggestDuplicateKeeper(t *testing.T) {
	if got := core.SuggestDuplicateKeeper(nil); got != nil {
		t.Fatalf("got = %v, want = nil", got)
	}

	idSmall, idMed, idLarge := core.NewID(), core.NewID(), core.NewID()
	small := core.PhotoAssetWithExif{Asset: core.PhotoAsset{ItemID: idSmall, FileSize: 1000}}
	med := core.PhotoAssetWithExif{Asset: core.PhotoAsset{ItemID: idMed, FileSize: 3000}}
	large := core.PhotoAssetWithExif{Asset: core.PhotoAsset{ItemID: idLarge, FileSize: 5000}}

	if got := core.SuggestDuplicateKeeper([]core.PhotoAssetWithExif{small, large, med}); got == nil || *got != idLarge {
		t.Fatalf("got = %v, want = %v", got, idLarge)
	}

	// Tie-breaker by EXIF count when file size is equal.
	idLess, idMore := core.NewID(), core.NewID()
	lessExif := core.PhotoAssetWithExif{
		Asset: core.PhotoAsset{ItemID: idLess, FileSize: 2000},
		Exif:  &core.AssetExif{Make: "Canon"},
	}
	moreExif := core.PhotoAssetWithExif{
		Asset: core.PhotoAsset{ItemID: idMore, FileSize: 2000},
		Exif:  &core.AssetExif{Make: "Canon", Model: "EOS R5", City: "Tokyo", Country: "Japan"},
	}
	if got := core.SuggestDuplicateKeeper([]core.PhotoAssetWithExif{lessExif, moreExif}); got == nil || *got != idMore {
		t.Fatalf("got = %v, want = %v", got, idMore)
	}
	if got := core.SuggestDuplicateKeeper([]core.PhotoAssetWithExif{moreExif, lessExif}); got == nil || *got != idMore {
		t.Fatalf("got = %v, want = %v", got, idMore)
	}

	// File size takes precedence over EXIF count.
	smallRich := core.PhotoAssetWithExif{
		Asset: core.PhotoAsset{ItemID: idSmall, FileSize: 1000},
		Exif:  &core.AssetExif{Make: "Canon", Model: "EOS R5", City: "Tokyo", State: "Tokyo", Country: "Japan"},
	}
	largePlain := core.PhotoAssetWithExif{
		Asset: core.PhotoAsset{ItemID: idLarge, FileSize: 5000},
		Exif:  &core.AssetExif{Make: "Canon"},
	}
	if got := core.SuggestDuplicateKeeper([]core.PhotoAssetWithExif{smallRich, largePlain}); got == nil || *got != idLarge {
		t.Fatalf("got = %v, want = %v", got, idLarge)
	}
}

// Ported from Immich server/src/utils/editor.spec.ts & transform.spec.ts.
func TestAssetEditsAndTransforms(t *testing.T) {
	edits := []core.AssetEdit{
		{Sequence: 0, Action: core.PhotoEditCrop, CropX: 100, CropY: 50, CropW: 800, CropH: 600},
		{Sequence: 1, Action: core.PhotoEditRotate, Angle: 90},
		{Sequence: 2, Action: core.PhotoEditMirror, Axis: core.PhotoMirrorVertical},
	}
	if err := core.ValidateAssetEdits(edits, 1000, 800); err != nil {
		t.Fatalf("ValidateAssetEdits: %v", err)
	}
	if err := core.ValidateAssetEdits(edits, 500, 500); err == nil {
		t.Fatalf("expected crop out-of-bounds error")
	}

	w, h := core.GetEditedDimensions(edits, 1000, 800)
	if w != 600 || h != 800 {
		t.Fatalf("GetEditedDimensions = (%d, %d), want = (600, 800)", w, h)
	}

	// Forward + inverse face box transform must round-trip cleanly.
	fx1, fy1, fx2, fy2 := float32(0.25), float32(0.25), float32(0.45), float32(0.50)
	tx1, ty1, tx2, ty2 := core.TransformFaceBox(fx1, fy1, fx2, fy2, edits, 1000, 800)
	rx1, ry1, rx2, ry2 := core.InverseTransformFaceBox(tx1, ty1, tx2, ty2, edits, 1000, 800)
	for _, diff := range []float64{
		math.Abs(float64(rx1 - fx1)),
		math.Abs(float64(ry1 - fy1)),
		math.Abs(float64(rx2 - fx2)),
		math.Abs(float64(ry2 - fy2)),
	} {
		if diff > 0.005 {
			t.Fatalf("round-trip face box mismatch: got=(%.4f,%.4f,%.4f,%.4f), want=(%.4f,%.4f,%.4f,%.4f)",
				rx1, ry1, rx2, ry2, fx1, fy1, fx2, fy2)
		}
	}

	// R2-P1-1 & R3-P2-1: Sequential Rotate 90° -> Mirror -> Crop validates & round-trips face boxes cleanly!
	rotThenCrop := []core.AssetEdit{
		{Sequence: 0, Action: core.PhotoEditRotate, Angle: 90},
		{Sequence: 1, Action: core.PhotoEditMirror, Axis: core.PhotoMirrorVertical},
		{Sequence: 2, Action: core.PhotoEditCrop, CropX: 0, CropY: 100, CropW: 800, CropH: 800},
	}
	if err := core.ValidateAssetEdits(rotThenCrop, 1000, 800); err != nil {
		t.Fatalf("ValidateAssetEdits(rotate90+crop): %v", err)
	}
	if w2, h2 := core.GetEditedDimensions(rotThenCrop, 1000, 800); w2 != 800 || h2 != 800 {
		t.Fatalf("GetEditedDimensions(rotate90+crop) = (%d, %d), want (800, 800)", w2, h2)
	}
	tx2, ty2, tx3, ty3 := core.TransformFaceBox(0.3, 0.2, 0.6, 0.5, rotThenCrop, 1000, 800)
	rx2, ry2, rx3, ry3 := core.InverseTransformFaceBox(tx2, ty2, tx3, ty3, rotThenCrop, 1000, 800)
	for _, diff := range []float64{
		math.Abs(float64(rx2 - 0.3)),
		math.Abs(float64(ry2 - 0.2)),
		math.Abs(float64(rx3 - 0.6)),
		math.Abs(float64(ry3 - 0.5)),
	} {
		if diff > 0.005 {
			t.Fatalf("rotate->mirror->crop round-trip mismatch: got=(%.4f,%.4f,%.4f,%.4f)", rx2, ry2, rx3, ry3)
		}
	}

	// R2-P2-3: Explicit "flat" storage template writes directly under root without date folders.
	flatPath, err := core.RenderStorageTemplate("flat", core.StorageTemplateMeta{
		Filename: "IMG_0001", Extension: "jpg",
	})
	if err != nil || flatPath != "IMG_0001.jpg" {
		t.Fatalf("RenderStorageTemplate(flat) = %q, err=%v", flatPath, err)
	}
}

func TestPhotosV2Utilities(t *testing.T) {
	// 1. Storage template v2 tokens: SSS, storageLabel, album-startDate/endDate, 260-char guard.
	start := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2025, 4, 12, 0, 0, 0, 0, time.UTC)
	got, err := core.RenderStorageTemplate("{{storageLabel}}/{{album-startDate-y}}-{{album-startDate-MM}}-{{album-endDate-dd}}/{{filename}}_{{SSS}}", core.StorageTemplateMeta{
		TakenAt:        time.Date(2025, 4, 5, 10, 20, 30, 456_000_000, time.UTC),
		Filename:       "DSC001",
		Extension:      "JPG",
		StorageLabel:   "alice-home",
		AlbumStartDate: &start,
		AlbumEndDate:   &end,
	})
	if err != nil || got != "alice-home/2025-04-12/DSC001_456.jpg" {
		t.Fatalf("RenderStorageTemplate(v2) = %q, err=%v", got, err)
	}
	if _, err := core.RenderStorageTemplate("{{filename}}", core.StorageTemplateMeta{
		Filename:  string(make([]byte, 270)),
		Extension: "jpg",
	}); err == nil {
		// Replace NULs with 'a' to test pure length guard
		longName := make([]byte, 270)
		for i := range longName {
			longName[i] = 'a'
		}
		if _, err2 := core.RenderStorageTemplate("{{filename}}", core.StorageTemplateMeta{
			Filename:  string(longName),
			Extension: "jpg",
		}); err2 == nil {
			t.Fatal("expected error for >260 char rendered storage path")
		}
	}

	// 2. ShiftTakenAt with delta and IANA timezone.
	base := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	shifted, off, tz, err := core.ShiftTakenAt(base, 0, 90, "Asia/Tokyo")
	if err != nil {
		t.Fatalf("ShiftTakenAt: %v", err)
	}
	if !shifted.Equal(base.Add(90*time.Minute)) || off != 540 || tz != "Asia/Tokyo" {
		t.Fatalf("ShiftTakenAt = (%v, %d, %q), want (+90m, 540, Asia/Tokyo)", shifted, off, tz)
	}
	if _, _, _, err := core.ShiftTakenAt(base, 0, 0, "Not/A_Zone"); err == nil {
		t.Fatal("expected error for invalid IANA timezone")
	}

	// 3. CheckFaceVisibilityAfterEdits & CheckOcrVisibilityAfterEdits (Immich parity).
	cropRightHalf := []core.AssetEdit{
		{Sequence: 0, Action: core.PhotoEditCrop, CropX: 500, CropY: 0, CropW: 500, CropH: 1000},
	}
	if core.CheckFaceVisibilityAfterEdits(0.05, 0.1, 0.25, 0.3, cropRightHalf, 1000, 1000) {
		t.Fatal("face fully outside crop should not be visible")
	}
	if !core.CheckFaceVisibilityAfterEdits(0.6, 0.2, 0.8, 0.4, cropRightHalf, 1000, 1000) {
		t.Fatal("face fully inside crop should be visible")
	}
	// Face spanning [0.45..0.55] has 50% inside crop (>= 30% threshold) -> visible.
	if !core.CheckFaceVisibilityAfterEdits(0.45, 0.2, 0.55, 0.4, cropRightHalf, 1000, 1000) {
		t.Fatal("face 50% inside crop should remain visible")
	}
	// Face spanning [0.30..0.52] has ~9% inside crop (< 30% threshold) -> hidden.
	if core.CheckFaceVisibilityAfterEdits(0.30, 0.2, 0.52, 0.4, cropRightHalf, 1000, 1000) {
		t.Fatal("face <30% inside crop should be hidden")
	}
	ocrOutside := core.AssetOcr{X1: 0.1, Y1: 0.1, X2: 0.2, Y2: 0.1, X3: 0.2, Y3: 0.2, X4: 0.1, Y4: 0.2}
	ocrInside := core.AssetOcr{X1: 0.6, Y1: 0.1, X2: 0.8, Y2: 0.1, X3: 0.8, Y3: 0.2, X4: 0.6, Y4: 0.2}
	if core.CheckOcrVisibilityAfterEdits(ocrOutside, cropRightHalf, 1000, 1000) {
		t.Fatal("OCR outside crop should be hidden")
	}
	if !core.CheckOcrVisibilityAfterEdits(ocrInside, cropRightHalf, 1000, 1000) {
		t.Fatal("OCR inside crop should be visible")
	}

	// 4. NormalizePhotoTagValue.
	if got := core.NormalizePhotoTagValue(" /Trips / Japan//Kyoto/ "); got != "Trips/Japan/Kyoto" {
		t.Fatalf("NormalizePhotoTagValue = %q, want = %q", got, "Trips/Japan/Kyoto")
	}
}

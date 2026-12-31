package imaging_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/bits"
	"testing"

	"github.com/mavioai/mavio/libs/imaging"
)

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(1, w-1)),
				G: uint8((y * 255) / max(1, h-1)),
				B: 120,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestMotionPhotoAndXMPDetection(t *testing.T) {
	jpg := makeTestJPEG(t, 64, 48)
	mp4 := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}, make([]byte, 64)...)
	xmp := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description GPano:ProjectionType="equirectangular" xmp:Rating="4" GCamera:MicroVideoOffset="76">` +
		`<dc:description><rdf:Alt><rdf:li>Sunset in Sapporo</rdf:li></rdf:Alt></dc:description>` +
		`<dc:subject><rdf:Bag><rdf:li>travel</rdf:li><rdf:li>family</rdf:li></rdf:Bag></dc:subject>` +
		`</rdf:Description></rdf:RDF></x:xmpmeta>`

	// Inject XMP right after SOI (FFD8) as APP1, and append MP4 payload at end.
	var combined bytes.Buffer
	combined.Write(jpg[:2])
	payload := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), []byte(xmp)...)
	segLen := len(payload) + 2
	combined.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen & 0xFF)})
	combined.Write(payload)
	combined.Write(jpg[2:])
	wantOff := int64(combined.Len())
	combined.Write(mp4)

	meta := imaging.ParsePhotoMeta(combined.Bytes())
	if meta.ProjectionType != "EQUIRECTANGULAR" {
		t.Errorf("ProjectionType = %q, want EQUIRECTANGULAR", meta.ProjectionType)
	}
	if meta.Description != "Sunset in Sapporo" {
		t.Errorf("Description = %q, want Sunset in Sapporo", meta.Description)
	}
	if meta.Rating == nil || *meta.Rating != 4 {
		t.Errorf("Rating = %v, want 4", meta.Rating)
	}
	if len(meta.Tags) != 2 {
		t.Errorf("Tags = %v, want 2 tags", meta.Tags)
	}
	if meta.MotionOffset != wantOff || meta.MotionLength != int64(len(mp4)) {
		t.Errorf("Motion = (%d, %d), want (%d, %d)", meta.MotionOffset, meta.MotionLength, wantOff, len(mp4))
	}

	// Modern Android 14+ / Pixel XMP Container:Directory with Item:Length before Item:Semantic,
	// and also Semantic before Length.
	for _, tc := range []struct {
		name string
		item string
	}{
		{
			name: "semantic_before_length",
			item: `<Container:Item Item:Mime="video/mp4" Item:Semantic="MotionPhoto" Item:Length="76"/>`,
		},
		{
			name: "length_before_semantic",
			item: `<Container:Item Item:Length="76" Item:Mime="video/mp4" Item:Semantic="MotionPhoto"/>`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modernXMP := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
				`<rdf:Description><Container:Directory><rdf:Seq><rdf:li rdf:parseType="Resource">` +
				`<Container:Item Item:Mime="image/jpeg" Item:Semantic="Primary"/>` +
				`</rdf:li><rdf:li rdf:parseType="Resource">` + tc.item +
				`</rdf:li></rdf:Seq></Container:Directory></rdf:Description></rdf:RDF></x:xmpmeta>`
			var buf bytes.Buffer
			buf.Write(jpg[:2])
			pl := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), []byte(modernXMP)...)
			sl := len(pl) + 2
			buf.Write([]byte{0xFF, 0xE1, byte(sl >> 8), byte(sl & 0xFF)})
			buf.Write(pl)
			buf.Write(jpg[2:])
			off := int64(buf.Len())
			buf.Write(mp4)
			gotOff, gotLen, ok := imaging.DetectMotionPhoto(buf.Bytes())
			if !ok || gotOff != off || gotLen != int64(len(mp4)) {
				t.Fatalf("DetectMotionPhoto = (%d, %d, %v), want (%d, %d, true)", gotOff, gotLen, ok, off, len(mp4))
			}
		})
	}
}

func TestProcessPhotoOrientationEditsAndPHash(t *testing.T) {
	jpg := makeTestJPEG(t, 200, 100)
	tiers, err := imaging.ProcessPhoto(jpg, imaging.PhotoOptions{
		Edits: []imaging.EditOp{
			{Action: "crop", X: 20, Y: 10, W: 160, H: 80},
			{Action: "rotate", Angle: 90},
		},
	})
	if err != nil {
		t.Fatalf("ProcessPhoto: %v", err)
	}
	if tiers.Width != 80 || tiers.Height != 160 {
		t.Fatalf("dims = (%d, %d), want (80, 160)", tiers.Width, tiers.Height)
	}
	if len(tiers.Thumbhash) == 0 || len(tiers.Thumbnail) == 0 || len(tiers.Preview) == 0 || len(tiers.Fullsize) == 0 {
		t.Fatalf("expected all tiers populated")
	}

	// Same image at different resolution should have very small pHash Hamming distance.
	jpg2 := makeTestJPEG(t, 400, 200)
	t1, _ := imaging.ProcessPhoto(jpg, imaging.PhotoOptions{})
	t2, _ := imaging.ProcessPhoto(jpg2, imaging.PhotoOptions{})
	dist := bits.OnesCount64(t1.PHash ^ t2.PHash)
	if dist > 6 {
		t.Fatalf("pHash distance between scaled copies = %d, want <= 6", dist)
	}
}

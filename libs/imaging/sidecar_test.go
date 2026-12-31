package imaging

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strings"
	"testing"
	"time"
)

func TestOrientRegionInfoAllOrientations(t *testing.T) {
	// Ported from Immich metadata.service.spec.ts: verify MWG normalized face
	// region transformation across EXIF orientations 1..8.
	base := []MWGFaceRegion{{Name: "Alice", Type: "Face", X: 0.25, Y: 0.4, W: 0.2, H: 0.3}}

	cases := []struct {
		orientation int
		wantX       float64
		wantY       float64
		wantW       float64
		wantH       float64
	}{
		{1, 0.25, 0.4, 0.2, 0.3},
		{2, 0.75, 0.4, 0.2, 0.3},
		{3, 0.75, 0.6, 0.2, 0.3},
		{4, 0.25, 0.6, 0.2, 0.3},
		{5, 0.4, 0.25, 0.3, 0.2},
		{6, 0.6, 0.25, 0.3, 0.2},
		{7, 0.6, 0.75, 0.3, 0.2},
		{8, 0.4, 0.75, 0.3, 0.2},
	}
	for _, tc := range cases {
		got := OrientRegionInfo(base, tc.orientation)
		if len(got) != 1 {
			t.Fatalf("ori %d: got len %d, want 1", tc.orientation, len(got))
		}
		r := got[0]
		if math.Abs(r.X-tc.wantX) > 1e-6 || math.Abs(r.Y-tc.wantY) > 1e-6 ||
			math.Abs(r.W-tc.wantW) > 1e-6 || math.Abs(r.H-tc.wantH) > 1e-6 {
			t.Fatalf("ori %d: got = (%.3f,%.3f %.3fx%.3f), want = (%.3f,%.3f %.3fx%.3f)",
				tc.orientation, r.X, r.Y, r.W, r.H, tc.wantX, tc.wantY, tc.wantW, tc.wantH)
		}
	}
}

func TestParseMWGFaces(t *testing.T) {
	xmp := []byte(`
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description xmlns:mwg-rs="http://www.metadataworkinggroup.com/schemas/regions/"
                   xmlns:stArea="http://ns.adobe.com/xmp/sType/Area#">
   <mwg-rs:Regions rdf:parseType="Resource">
    <mwg-rs:RegionList>
     <rdf:Bag>
      <rdf:li rdf:parseType="Resource">
       <mwg-rs:Name>Emma</mwg-rs:Name>
       <mwg-rs:Type>Face</mwg-rs:Type>
       <mwg-rs:Area stArea:x="0.5" stArea:y="0.25" stArea:w="0.2" stArea:h="0.3" stArea:unit="normalized"/>
      </rdf:li>
     </rdf:Bag>
    </mwg-rs:RegionList>
   </mwg-rs:Regions>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)

	faces := ParseMWGFaces(xmp, 6) // Rotate90CW
	if len(faces) != 1 {
		t.Fatalf("got %d faces, want 1", len(faces))
	}
	f := faces[0]
	if f.Name != "Emma" {
		t.Fatalf("got name %q, want Emma", f.Name)
	}
	// Rotate90CW: (x=0.5, y=0.25) -> (x=0.75, y=0.5), (w=0.2, h=0.3) -> (w=0.3, h=0.2)
	if math.Abs(float64(f.X1)-0.60) > 1e-4 || math.Abs(float64(f.X2)-0.90) > 1e-4 ||
		math.Abs(float64(f.Y1)-0.40) > 1e-4 || math.Abs(float64(f.Y2)-0.60) > 1e-4 {
		t.Fatalf("got rotated box = (%.3f,%.3f)-(%.3f,%.3f), want (0.60,0.40)-(0.90,0.60)", f.X1, f.Y1, f.X2, f.Y2)
	}
}

func TestWriteXMPSidecarPreservesUnknownAndRoundTrips(t *testing.T) {
	existing := []byte(`<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about="" xmlns:custom="http://example.com/ns/">
   <custom:KeepMe>hello-world</custom:KeepMe>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`)

	desc := "Sunset at Shibuya & Tokyo <3"
	ts := time.Date(2026, 7, 15, 10, 30, 0, 0, time.UTC)
	lat, lon := 35.6762, 139.6503
	rating := 5
	out, err := WriteXMPSidecar(existing, SidecarFields{
		Description:        &desc,
		TakenAt:            &ts,
		LocalOffsetMinutes: 540,
		Latitude:           &lat,
		Longitude:          &lon,
		Rating:             &rating,
		Tags:               []string{"travel", "tokyo"},
		HierarchicalTags:   []string{"Travel/Japan/Tokyo"},
		WriteTags:          true,
	})
	if err != nil {
		t.Fatalf("WriteXMPSidecar: %v", err)
	}
	if err := ValidateXML(out); err != nil {
		t.Fatalf("invalid XML output: %v\n%s", err, string(out))
	}
	s := string(out)
	if !strings.Contains(s, "<custom:KeepMe>hello-world</custom:KeepMe>") {
		t.Fatalf("lost existing custom XMP node:\n%s", s)
	}
	if !strings.Contains(s, "Travel|Japan|Tokyo") {
		t.Fatalf("missing lr:hierarchicalSubject:\n%s", s)
	}
	if !strings.Contains(s, `xmp:Rating="5"`) {
		t.Fatalf("missing rating:\n%s", s)
	}

	// Verify ParsePhotoMeta reads back rating, tags and description cleanly.
	meta := ParsePhotoMeta(out)
	if meta.Rating == nil || *meta.Rating != 5 {
		t.Fatalf("roundtrip Rating = %v, want 5", meta.Rating)
	}
	if meta.Description != desc {
		t.Fatalf("roundtrip Description = %q, want %q", meta.Description, desc)
	}
}

func TestCropFaceThumbnail(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	thumb, err := CropFaceThumbnail(buf.Bytes(), 0.4, 0.3, 0.6, 0.55, PhotoOptions{})
	if err != nil {
		t.Fatalf("CropFaceThumbnail: %v", err)
	}
	if len(thumb) < 100 {
		t.Fatalf("unexpectedly small face thumb: %d bytes", len(thumb))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(thumb))
	if err != nil {
		t.Fatalf("decode thumb config: %v", err)
	}
	if cfg.Width != DefaultFaceThumbSize || cfg.Height != DefaultFaceThumbSize {
		t.Fatalf("face thumb size = %dx%d, want %dx%d", cfg.Width, cfg.Height, DefaultFaceThumbSize, DefaultFaceThumbSize)
	}
}

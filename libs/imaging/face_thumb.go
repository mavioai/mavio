package imaging

import (
	"fmt"
	"image"
	"math"
)

// DefaultFaceThumbSize is the square side length (px) of cropped person avatars,
// matching Immich's 250x250 portrait thumbnails.
const DefaultFaceThumbSize = 250

// CropFaceThumbnail decodes a photo (applying EXIF orientation and optional
// non-destructive edits), crops a square region centered on the normalized
// bounding box (x1, y1, x2, y2) with 45% context padding so the full head and
// hair remain framed, and encodes a 250x250 WebP portrait thumbnail.
func CropFaceThumbnail(data []byte, x1, y1, x2, y2 float32, opts PhotoOptions) ([]byte, error) {
	meta := ParsePhotoMeta(data)
	decodeSrc := data
	if preview, ok := ExtractRawPreview(data); ok {
		decodeSrc = preview
	}
	img, err := decode(decodeSrc)
	if err != nil && opts.FallbackDecoder != nil {
		img, err = opts.FallbackDecoder(data)
	}
	if err != nil {
		return nil, fmt.Errorf("imaging: decode for face crop: %w", err)
	}
	if meta.Orientation > 1 && meta.Orientation <= 8 {
		img = ApplyOrientation(img, meta.Orientation)
	}
	if len(opts.Edits) > 0 {
		img = ApplyEdits(img, opts.Edits)
	}
	size := opts.ThumbSize
	if size <= 0 {
		size = DefaultFaceThumbSize
	}
	q := opts.Quality
	if q <= 0 {
		q = 84
	}
	return CropFaceThumbnailFromImage(img, x1, y1, x2, y2, size, q)
}

// CropFaceThumbnailFromImage crops a padded square portrait around normalized
// bbox (x1, y1, x2, y2) from an already-oriented image and encodes WebP.
func CropFaceThumbnailFromImage(img image.Image, x1, y1, x2, y2 float32, size, quality int) ([]byte, error) {
	if size <= 0 {
		size = DefaultFaceThumbSize
	}
	if quality <= 0 {
		quality = 84
	}
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	if w < 1 || h < 1 {
		return nil, fmt.Errorf("imaging: empty image for face crop")
	}

	// Clamp normalized coordinates and ensure valid ordering.
	nx1 := clamp01(float64(x1))
	ny1 := clamp01(float64(y1))
	nx2 := clamp01(float64(x2))
	ny2 := clamp01(float64(y2))
	if nx2 < nx1 {
		nx1, nx2 = nx2, nx1
	}
	if ny2 < ny1 {
		ny1, ny2 = ny2, ny1
	}
	if nx2-nx1 < 0.005 || ny2-ny1 < 0.005 {
		return nil, fmt.Errorf("imaging: degenerate face bounding box")
	}

	px1, py1 := nx1*w, ny1*h
	px2, py2 := nx2*w, ny2*h
	bw, bh := px2-px1, py2-py1

	// Expand into a square with 45% context padding on each side (total 1.9x
	// the larger bbox side), slightly biased upward (+6%) to include hair.
	cx := (px1 + px2) / 2.0
	cy := (py1+py2)/2.0 - bh*0.06
	side := math.Max(bw, bh) * 1.90
	maxSide := math.Min(w, h)
	if side > maxSide {
		side = maxSide
	}
	if side < 16 {
		side = math.Min(16, maxSide)
	}

	rx1 := cx - side/2.0
	ry1 := cy - side/2.0
	if rx1 < 0 {
		rx1 = 0
	}
	if ry1 < 0 {
		ry1 = 0
	}
	if rx1+side > w {
		rx1 = w - side
	}
	if ry1+side > h {
		ry1 = h - side
	}
	if rx1 < 0 {
		rx1 = 0
	}
	if ry1 < 0 {
		ry1 = 0
	}

	cropRect := image.Rect(
		b.Min.X+int(math.Round(rx1)),
		b.Min.Y+int(math.Round(ry1)),
		b.Min.X+int(math.Round(rx1+side)),
		b.Min.Y+int(math.Round(ry1+side)),
	).Intersect(b)
	if cropRect.Empty() {
		cropRect = b
	}

	cropped := cropRectImage(img, cropRect)
	out, _, err := Render(cropped, Options{
		SizeOptions: SizeOptions{MaxWidth: size, MaxHeight: size},
		Format:      WebP,
		Quality:     quality,
	})
	if err != nil {
		return nil, fmt.Errorf("imaging: render face thumbnail: %w", err)
	}
	return out, nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func cropRectImage(src image.Image, rect image.Rectangle) image.Image {
	type subImager interface {
		SubImage(r image.Rectangle) image.Image
	}
	if si, ok := src.(subImager); ok {
		return si.SubImage(rect)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	for y := 0; y < rect.Dy(); y++ {
		for x := 0; x < rect.Dx(); x++ {
			dst.Set(x, y, src.At(rect.Min.X+x, rect.Min.Y+y))
		}
	}
	return dst
}

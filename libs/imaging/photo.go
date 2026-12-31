package imaging

import (
	"fmt"
	"image"

	"github.com/bbrks/go-blurhash"
	"go.n16f.net/thumbhash"
)

// PhotoTiers holds all outputs produced from a single decode of a photo.
type PhotoTiers struct {
	Meta      PhotoMeta
	Width     int
	Height    int
	Thumbhash []byte
	Blurhash  string
	Palette   []string
	PHash     uint64
	Thumbnail []byte // ~320px WebP for fast grid scrolling
	Preview   []byte // ~1440px WebP for lightbox & vision ML
	Fullsize  []byte // optional browser-safe fullsize when non-web format or edited
}

// PhotoOptions controls single-decode photo tier rendering.
type PhotoOptions struct {
	Edits           []EditOp
	WantFullsize    bool
	ThumbSize       int // default 320
	PreviewSize     int // default 1440
	FullsizeSize    int // 0 = uncapped, otherwise max width/height for fullsize tier
	Quality         int // default 82
	SkipRawEmbed    bool
	FallbackDecoder func([]byte) (image.Image, error)
}

// ProcessPhoto parses EXIF/XMP/MotionPhoto metadata, extracts RAW embedded
// previews when present, decodes once, applies EXIF orientation and optional
// non-destructive edits, and renders ThumbHash, pHash, Palette, Thumbnail,
// Preview and optional Fullsize in one pass.
func ProcessPhoto(data []byte, opts PhotoOptions) (PhotoTiers, error) {
	meta := ParsePhotoMeta(data)
	decodeSrc := data
	usedRawPreview := false
	if !opts.SkipRawEmbed {
		if preview, ok := ExtractRawPreview(data); ok {
			decodeSrc = preview
			usedRawPreview = true
		}
	}

	img, err := decode(decodeSrc)
	if err != nil && opts.FallbackDecoder != nil {
		img, err = opts.FallbackDecoder(data)
	}
	if err != nil {
		return PhotoTiers{}, fmt.Errorf("imaging: decode photo: %w", err)
	}

	// Only apply EXIF orientation when not double-rotated; embedded RAW
	// previews often lack their own EXIF orientation so the container's applies.
	_ = usedRawPreview
	if meta.Orientation > 1 && meta.Orientation <= 8 {
		img = ApplyOrientation(img, meta.Orientation)
	}
	if len(opts.Edits) > 0 {
		img = ApplyEdits(img, opts.Edits)
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	thumbSide := opts.ThumbSize
	if thumbSide <= 0 {
		thumbSide = 320
	}
	previewSide := opts.PreviewSize
	if previewSide <= 0 {
		previewSide = 1440
	}
	q := opts.Quality
	if q <= 0 {
		q = 82
	}

	// Placeholders & perceptual hash.
	th := thumbhash.EncodeImage(thumbnail(img, 100))
	bx, by := BlurhashComponents(w, h)
	bh, _ := blurhash.Encode(bx, by, thumbnail(img, 32))
	ph := PerceptualHash(img)

	var paletteHex []string
	if pal, err := ExtractPalette(img); err == nil {
		paletteHex = []string{pal.Dominant, pal.Muted, pal.Vibrant, pal.DarkSurface, pal.Accent}
	}

	thumbBytes, _, err := Render(img, Options{
		SizeOptions: SizeOptions{MaxWidth: thumbSide, MaxHeight: thumbSide},
		Format:      WebP,
		Quality:     q,
	})
	if err != nil {
		return PhotoTiers{}, fmt.Errorf("imaging: render thumb: %w", err)
	}

	previewBytes, _, err := Render(img, Options{
		SizeOptions: SizeOptions{MaxWidth: previewSide, MaxHeight: previewSide},
		Format:      WebP,
		Quality:     q,
	})
	if err != nil {
		return PhotoTiers{}, fmt.Errorf("imaging: render preview: %w", err)
	}

	var fullBytes []byte
	if opts.WantFullsize || len(opts.Edits) > 0 {
		fullOpts := Options{
			Format:  WebP,
			Quality: max(q, 88),
		}
		if opts.FullsizeSize > 0 {
			fullOpts.SizeOptions = SizeOptions{MaxWidth: opts.FullsizeSize, MaxHeight: opts.FullsizeSize}
		}
		fullBytes, _, err = Render(img, fullOpts)
		if err != nil {
			return PhotoTiers{}, fmt.Errorf("imaging: render fullsize: %w", err)
		}
	}

	return PhotoTiers{
		Meta:      meta,
		Width:     w,
		Height:    h,
		Thumbhash: th,
		Blurhash:  bh,
		Palette:   paletteHex,
		PHash:     ph,
		Thumbnail: thumbBytes,
		Preview:   previewBytes,
		Fullsize:  fullBytes,
	}, nil
}

// StripExif decodes a photo (using RAW embedded preview extraction and optional
// FallbackDecoder for HEIC/AVIF/JXL/RAW), normalizes its EXIF orientation, and
// re-encodes it as a clean JPEG without EXIF/GPS/XMP metadata.
func StripExif(data []byte, opts PhotoOptions) ([]byte, Format, error) {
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
		return nil, "", fmt.Errorf("imaging: decode for strip exif: %w", err)
	}
	if meta.Orientation > 1 && meta.Orientation <= 8 {
		img = ApplyOrientation(img, meta.Orientation)
	}
	if len(opts.Edits) > 0 {
		img = ApplyEdits(img, opts.Edits)
	}
	q := opts.Quality
	if q <= 0 {
		q = 92
	}
	return Render(img, Options{Format: JPEG, Quality: q})
}

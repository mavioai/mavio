package imaging

import (
	"fmt"
	"image"
	"image/draw"

	"github.com/mavioai/mavio/libs/imaging/internal/imgwasm"
)

// Palette holds cover-driven theme colors extracted from album or artist
// artwork. DarkSurface, LightSurface and Accent are adjusted to meet WCAG AA
// contrast ratios for text and UI controls.
type Palette struct {
	Dominant     string `json:"dominant"`
	Vibrant      string `json:"vibrant"`
	Muted        string `json:"muted"`
	DarkSurface  string `json:"darkSurface"`
	LightSurface string `json:"lightSurface"`
	Accent       string `json:"accent"`
}

// ExtractPalette computes a WCAG-safe color palette from img using the
// embedded Rust/WASM image processor.
func ExtractPalette(img image.Image) (Palette, error) {
	if img == nil {
		return Palette{}, fmt.Errorf("extract palette: nil image")
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return Palette{}, fmt.Errorf("extract palette: empty image")
	}
	rgba, ok := img.(*image.RGBA)
	if !ok || rgba.Stride != w*4 || b.Min.X != 0 || b.Min.Y != 0 {
		rgba = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	}
	raw, err := imgwasm.ExtractPaletteRGBA(rgba.Pix, w, h)
	if err != nil {
		return Palette{}, fmt.Errorf("extract palette: %w", err)
	}
	hex := func(c [3]uint8) string { return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]) }
	return Palette{
		Dominant:     hex(raw[0]),
		Vibrant:      hex(raw[1]),
		Muted:        hex(raw[2]),
		DarkSurface:  hex(raw[3]),
		LightSurface: hex(raw[4]),
		Accent:       hex(raw[5]),
	}, nil
}

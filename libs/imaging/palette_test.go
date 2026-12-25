package imaging

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"testing"
)

func parseHexRGB(t *testing.T, hex string) (r, g, b uint8) {
	t.Helper()
	h := strings.TrimPrefix(hex, "#")
	if len(h) != 6 {
		t.Fatalf("invalid hex color %q", hex)
	}
	rv, err1 := strconv.ParseUint(h[0:2], 16, 8)
	gv, err2 := strconv.ParseUint(h[2:4], 16, 8)
	bv, err3 := strconv.ParseUint(h[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatalf("invalid hex color %q", hex)
	}
	return uint8(rv), uint8(gv), uint8(bv)
}

func contrastRatio(r1, g1, b1, r2, g2, b2 uint8) float64 {
	lum := func(r, g, b uint8) float64 {
		lin := func(c uint8) float64 {
			v := float64(c) / 255.0
			if v <= 0.03928 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
	}
	l1, l2 := lum(r1, g1, b1), lum(r2, g2, b2)
	if l2 > l1 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestExtractPaletteWCAG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			if (x+y)%3 == 0 {
				img.SetRGBA(x, y, color.RGBA{R: 230, G: 60, B: 90, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 20, G: 45, B: 110, A: 255})
			}
		}
	}
	pal, err := ExtractPalette(img)
	if err != nil {
		t.Fatalf("ExtractPalette() error = %v", err)
	}
	dr, dg, db := parseHexRGB(t, pal.DarkSurface)
	lr, lg, lb := parseHexRGB(t, pal.LightSurface)
	ar, ag, ab := parseHexRGB(t, pal.Accent)

	if cr := contrastRatio(dr, dg, db, 255, 255, 255); cr < 7.0 {
		t.Errorf("DarkSurface %s vs white contrast = %.2f, want >= 7.0", pal.DarkSurface, cr)
	}
	if cr := contrastRatio(lr, lg, lb, 17, 17, 17); cr < 7.0 {
		t.Errorf("LightSurface %s vs #111 contrast = %.2f, want >= 7.0", pal.LightSurface, cr)
	}
	if cr := contrastRatio(ar, ag, ab, dr, dg, db); cr < 4.5 {
		t.Errorf("Accent %s vs DarkSurface %s contrast = %.2f, want >= 4.5", pal.Accent, pal.DarkSurface, cr)
	}
}

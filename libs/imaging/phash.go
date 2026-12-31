package imaging

import "image"

// PerceptualHash computes a 64-bit difference perceptual hash (dHash) of img
// for fast, zero-ML near-duplicate detection resilient to resizing, aspect
// tweaks and JPEG/WebP recompression.
func PerceptualHash(img image.Image) uint64 {
	// Downscale to 9x8 so every row produces 8 adjacent horizontal comparisons
	// (8 * 8 = 64 bits).
	const w, h = 9, 8
	small := ResizeImage(img, w, h)
	b := small.Bounds()

	var luma [h][w]uint32
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := small.At(b.Min.X+x, b.Min.Y+y).RGBA()
			// BT.601 integer luminance.
			luma[y][x] = (299*r + 587*g + 114*bl) / 1000
		}
	}

	var hash uint64
	bit := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w-1; x++ {
			if luma[y][x] > luma[y][x+1] {
				hash |= 1 << bit
			}
			bit++
		}
	}
	return hash
}

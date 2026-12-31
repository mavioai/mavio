package imaging

import (
	"image"
	"image/draw"
)

// EditOp describes one non-destructive crop, rotate or mirror operation.
type EditOp struct {
	Action string // "crop", "rotate", "mirror"
	X, Y   int
	W, H   int
	Angle  int    // 0, 90, 180, 270
	Axis   string // "horizontal", "vertical"
}

// ApplyOrientation rotates and/or flips img according to EXIF Orientation
// values 1..8. Unknown or 1 returns img unchanged.
func ApplyOrientation(img image.Image, orientation int) image.Image {
	switch orientation {
	case 2: // flip horizontal (mirror vertical axis)
		return flipVerticalAxis(img)
	case 3: // rotate 180
		return rotate180(img)
	case 4: // flip vertical (mirror horizontal axis)
		return flipHorizontalAxis(img)
	case 5: // transpose (rotate 90 CW + flip horizontal)
		return flipVerticalAxis(rotate90CW(img))
	case 6: // rotate 90 CW
		return rotate90CW(img)
	case 7: // transverse (rotate 270 CW + flip horizontal)
		return flipVerticalAxis(rotate270CW(img))
	case 8: // rotate 270 CW (90 CCW)
		return rotate270CW(img)
	default:
		return img
	}
}

// ApplyEdits applies non-destructive crop, rotate and mirror steps in order.
// ApplyEdits applies an ordered list of non-destructive edits (crop, rotate,
// mirror) sequentially to img, matching core.ValidateAssetEdits and
// core.GetEditedDimensions.
func ApplyEdits(img image.Image, edits []EditOp) image.Image {
	cur := img
	for _, e := range edits {
		switch e.Action {
		case "crop":
			cur = cropImage(cur, e.X, e.Y, e.W, e.H)
		case "rotate":
			switch e.Angle {
			case 90:
				cur = rotate90CW(cur)
			case 180:
				cur = rotate180(cur)
			case 270:
				cur = rotate270CW(cur)
			}
		case "mirror":
			switch e.Axis {
			case "horizontal":
				cur = flipHorizontalAxis(cur)
			case "vertical":
				cur = flipVerticalAxis(cur)
			}
		}
	}
	return cur
}

func toNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok && n.Bounds().Min == (image.Point{}) {
		return n
	}
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

func cropImage(img image.Image, x, y, w, h int) image.Image {
	src := toNRGBA(img)
	b := src.Bounds()
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x+w > b.Dx() {
		w = b.Dx() - x
	}
	if y+h > b.Dy() {
		h = b.Dy() - y
	}
	if w <= 0 || h <= 0 {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, image.Pt(x, y), draw.Src)
	return dst
}

func rotate90CW(img image.Image) *image.NRGBA {
	src := toNRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			so := src.PixOffset(x, y)
			do := dst.PixOffset(h-1-y, x)
			copy(dst.Pix[do:do+4], src.Pix[so:so+4])
		}
	}
	return dst
}

func rotate180(img image.Image) *image.NRGBA {
	src := toNRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			so := src.PixOffset(x, y)
			do := dst.PixOffset(w-1-x, h-1-y)
			copy(dst.Pix[do:do+4], src.Pix[so:so+4])
		}
	}
	return dst
}

func rotate270CW(img image.Image) *image.NRGBA {
	src := toNRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			so := src.PixOffset(x, y)
			do := dst.PixOffset(y, w-1-x)
			copy(dst.Pix[do:do+4], src.Pix[so:so+4])
		}
	}
	return dst
}

func flipVerticalAxis(img image.Image) *image.NRGBA {
	src := toNRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			so := src.PixOffset(x, y)
			do := dst.PixOffset(w-1-x, y)
			copy(dst.Pix[do:do+4], src.Pix[so:so+4])
		}
	}
	return dst
}

func flipHorizontalAxis(img image.Image) *image.NRGBA {
	src := toNRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		so := src.PixOffset(0, y)
		do := dst.PixOffset(0, h-1-y)
		copy(dst.Pix[do:do+w*4], src.Pix[so:so+w*4])
	}
	return dst
}

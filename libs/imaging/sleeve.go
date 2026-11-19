package imaging

import "image"

// The shapes of a sleeve, a cover that is back, spine and front side by
// side, such as a JAV cover: its aspect ratio lies between SleeveMinRatio
// and SleeveMaxRatio, and its front, on the right, is SleeveFrontAspect as
// wide as it is high.
const (
	SleeveMinRatio    = 1.2
	SleeveMaxRatio    = 1.65
	SleeveFrontAspect = 0.704
)

// SleeveFront returns the front of a sleeve as a JPEG, or PNG for an
// image with transparency; ok is false, and data is returned as it is,
// when the image is not shaped as a sleeve.
func SleeveFront(data []byte) (out []byte, ok bool, err error) {
	img, err := decode(data)
	if err != nil {
		return nil, false, err
	}
	front, ok := sleeveFront(img.Bounds())
	if !ok {
		return data, false, nil
	}
	sub, ok := img.(interface {
		SubImage(r image.Rectangle) image.Image
	})
	if !ok {
		return data, false, nil
	}
	out, _, err = Render(sub.SubImage(front), Options{Format: JPEG})
	return out, err == nil, err
}

// sleeveFront returns the front of a sleeve of the bounds.
func sleeveFront(b image.Rectangle) (image.Rectangle, bool) {
	w, h := b.Dx(), b.Dy()
	if h <= 0 || float64(w) < SleeveMinRatio*float64(h) || float64(w) > SleeveMaxRatio*float64(h) {
		return image.Rectangle{}, false
	}
	fw := int(SleeveFrontAspect*float64(h) + 0.5)
	return image.Rect(b.Max.X-fw, b.Min.Y, b.Max.X, b.Max.Y), true
}

package imaging

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestSleeveFront(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		ok            bool
		wantWidth     int
	}{
		{"DMM cover", 800, 538, true, 379},
		{"widest sleeve", 165, 100, true, 70},
		{"portrait poster", 379, 538, false, 0},
		{"16:9 still", 1920, 1080, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img := image.NewRGBA(image.Rect(0, 0, tt.width, tt.height))
			for x := range tt.width {
				for y := range tt.height {
					img.Set(x, y, color.RGBA{R: uint8(x * 255 / tt.width), A: 255})
				}
			}
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, img, nil); err != nil {
				t.Fatal(err)
			}
			out, ok, err := SleeveFront(buf.Bytes())
			if err != nil || ok != tt.ok {
				t.Fatalf("SleeveFront: got = %v %v, want = %v", ok, err, tt.ok)
			}
			if !ok {
				if !bytes.Equal(out, buf.Bytes()) {
					t.Errorf("got = changed, want = the image as it was")
				}
				return
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
			if err != nil || cfg.Width != tt.wantWidth || cfg.Height != tt.height {
				t.Errorf("front: got = %d×%d %v, want = %d×%d", cfg.Width, cfg.Height, err, tt.wantWidth, tt.height)
			}
		})
	}
}

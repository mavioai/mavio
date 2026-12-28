package rpc

import (
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDominantCoverColor(t *testing.T) {
	t.Run("picks vivid dominant hue over dark background", func(t *testing.T) {
		img := image.NewRGBA(image.Rect(0, 0, 48, 48))
		for y := range 48 {
			for x := range 48 {
				if x >= 12 && x < 36 && y >= 12 && y < 36 {
					img.SetRGBA(x, y, color.RGBA{R: 230, G: 95, B: 20, A: 255})
				} else {
					img.SetRGBA(x, y, color.RGBA{R: 12, G: 12, B: 14, A: 255})
				}
			}
		}
		got := dominantCoverColor(img)
		if got.R < 180 || got.G < 60 || got.B > 60 {
			t.Fatalf("got = %+v, want warm orange dominant color", got)
		}
	})

	t.Run("gray cover stays gray", func(t *testing.T) {
		img := image.NewRGBA(image.Rect(0, 0, 24, 24))
		for y := range 24 {
			for x := range 24 {
				img.SetRGBA(x, y, color.RGBA{R: 120, G: 120, B: 120, A: 255})
			}
		}
		got := dominantCoverColor(img)
		if got.R != 120 || got.G != 120 || got.B != 120 {
			t.Fatalf("got = %+v, want {R:120 G:120 B:120}", got)
		}
	})
}

func TestCoverTintHandlerRejectsPrivateHosts(t *testing.T) {
	svc := NewMusicDiscoverService(nil)
	h := svc.CoverTintHandler()

	for _, raw := range []string{
		"http://127.0.0.1:8686/secret.png",
		"http://localhost/foo.png",
		"http://192.168.1.1/a.jpg",
		"file:///etc/passwd",
	} {
		req := httptest.NewRequest(http.MethodGet, MusicCoverTintPath+"?url="+raw, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden && rec.Code != http.StatusBadRequest {
			t.Fatalf("url=%q: got status = %d, want 400 or 403", raw, rec.Code)
		}
	}
}

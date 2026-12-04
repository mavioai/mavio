package images

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/store"
)

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(0, 0, color.Black)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestServer(t *testing.T) {
	ctx := t.Context()
	s, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mavio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	root, outside := t.TempDir(), t.TempDir()
	lib := core.Library{Name: "Films", Kind: core.LibraryMovies, Paths: []string{root}}
	if err := s.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	movie := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Film"}
	if err := s.Items().Upsert(ctx, movie); err != nil {
		t.Fatal(err)
	}
	poster := jpegBytes(t, 400, 600)
	files := map[string][]byte{
		filepath.Join(root, "poster.jpg"):    poster,
		filepath.Join(outside, "secret.jpg"): poster,
		filepath.Join(root, "logo.svg"):      []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>`),
		filepath.Join(root, "evil.svg"):      []byte(`<svg xmlns="http://www.w3.org/2000/svg"><image href="http://tracker.example/x.png"/></svg>`),
	}
	for p, data := range files {
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var downloads atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backdrop.jpg" {
			http.NotFound(w, r)
			return
		}
		downloads.Add(1)
		_, _ = w.Write(jpegBytes(t, 1920, 1080))
	}))
	t.Cleanup(provider.Close)
	imgs := []core.Image{
		{Kind: core.ImagePrimary, Path: filepath.Join(root, "poster.jpg")},
		{Kind: core.ImageBackdrop, RemoteURL: provider.URL + "/backdrop.jpg"},
		{Kind: core.ImageLogo, Path: filepath.Join(root, "logo.svg")},
		{Kind: core.ImageArt, Path: filepath.Join(root, "evil.svg")},
		{Kind: core.ImageThumb, Path: filepath.Join(outside, "secret.jpg")},
		{Kind: core.ImageBanner, RemoteURL: provider.URL + "/missing.jpg"},
	}
	if err := s.Images().Replace(ctx, movie.ID, imgs); err != nil {
		t.Fatal(err)
	}
	stored, err := s.Images().ListForOwner(ctx, movie.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := map[core.ImageKind]string{}
	for _, img := range stored {
		id[img.Kind] = img.ID.String()
	}

	srv := httptest.NewServer(New(Config{Store: s, Dir: t.TempDir()}).Handler())
	t.Cleanup(srv.Close)
	get := func(path string, header ...string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, body
	}
	size := func(data []byte) (int, int) {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		return cfg.Width, cfg.Height
	}

	// The original as is, then resized, then from the cache by ETag.
	if resp, body := get("/images/" + id[core.ImagePrimary]); resp.StatusCode != http.StatusOK || !bytes.Equal(body, poster) || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("original poster = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp, body := get("/images/" + id[core.ImagePrimary] + "?maxWidth=200")
	if w, h := size(body); resp.StatusCode != http.StatusOK || w != 200 || h != 300 {
		t.Errorf("resized poster = %d, %d×%d", resp.StatusCode, w, h)
	}
	if again, _ := get("/images/"+id[core.ImagePrimary]+"?maxWidth=200", "If-None-Match", resp.Header.Get("ETag")); again.StatusCode != http.StatusNotModified {
		t.Errorf("conditional request = %d, want 304", again.StatusCode)
	}

	// Clients accepting WebP get it unless they ask for a format.
	if resp, body := get("/images/"+id[core.ImagePrimary]+"?maxWidth=100", "Accept", "image/avif,image/webp,*/*"); resp.Header.Get("Content-Type") != "image/webp" || resp.Header.Get("Vary") != "Accept" {
		t.Errorf("WebP negotiation = %s, Vary %q", resp.Header.Get("Content-Type"), resp.Header.Get("Vary"))
	} else if w, h := size(body); w != 100 || h != 150 {
		t.Errorf("WebP size = %d×%d", w, h)
	}
	if resp, _ := get("/images/"+id[core.ImagePrimary]+"?maxWidth=100&format=png", "Accept", "image/webp"); resp.Header.Get("Content-Type") != "image/png" {
		t.Errorf("format=png = %s", resp.Header.Get("Content-Type"))
	}
	if resp, body := get("/images/"+id[core.ImagePrimary], "Accept", "image/webp"); !bytes.Equal(body, poster) {
		t.Errorf("original with WebP accepted = %s", resp.Header.Get("Content-Type"))
	}

	// A provider image is downloaded once.
	for range 2 {
		resp, body := get("/images/" + id[core.ImageBackdrop] + "?fillWidth=480&fillHeight=270")
		if w, h := size(body); resp.StatusCode != http.StatusOK || w != 480 || h != 270 {
			t.Errorf("backdrop = %d, %d×%d", resp.StatusCode, w, h)
		}
	}
	if n := downloads.Load(); n != 1 {
		t.Errorf("downloads = %d, want 1", n)
	}

	if resp, _ := get("/images/" + id[core.ImageLogo] + "?maxWidth=10"); resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/svg+xml" {
		t.Errorf("SVG = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for name, path := range map[string]string{
		"unsafe SVG":          "/images/" + id[core.ImageArt],
		"outside the library": "/images/" + id[core.ImageThumb],
		"provider 404":        "/images/" + id[core.ImageBanner],
		"unknown image":       "/images/" + core.NewID().String(),
		"not an ID":           "/images/poster",
	} {
		if resp, _ := get(path); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", name, resp.StatusCode)
		}
	}
	// Analyzing measures images and computes their placeholders.
	img, err := s.Images().Get(ctx, core.MustParseID(id[core.ImagePrimary]))
	if err != nil {
		t.Fatal(err)
	}
	server := New(Config{Store: s, Dir: t.TempDir()})
	if f, err := server.Analyze(ctx, img); err != nil || f.Width != 400 || f.Height != 600 || f.Blurhash == "" || len(f.Thumbhash) == 0 {
		t.Errorf("Analyze(poster) = %+v, %v", f, err)
	}
	svg, _ := s.Images().Get(ctx, core.MustParseID(id[core.ImageLogo]))
	if f, err := server.Analyze(ctx, svg); err != nil || f.Blurhash != "" {
		t.Errorf("Analyze(SVG) = %+v, %v; want zero facts", f, err)
	}
	for _, q := range []string{"?width=0", "?maxWidth=x", "?quality=101", "?format=gif"} {
		if resp, _ := get("/images/" + id[core.ImagePrimary] + q); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", q, resp.StatusCode)
		}
	}
}

// TestServerRemoteImages checks images on remotes are read once a day,
// and served from the copy kept while the remote fails.
func TestServerRemoteImages(t *testing.T) {
	ctx := t.Context()
	s, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mavio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	lib := core.Library{Name: "Films", Kind: core.LibraryMovies, Paths: []string{"remote:drive:Films"}}
	if err := s.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	movie := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Film"}
	if err := s.Items().Upsert(ctx, movie); err != nil {
		t.Fatal(err)
	}
	if err := s.Images().Replace(ctx, movie.ID, []core.Image{{Kind: core.ImagePrimary, Path: "remote:drive:Films/Film/poster.jpg"}}); err != nil {
		t.Fatal(err)
	}
	stored, err := s.Images().ListForOwner(ctx, movie.ID)
	if err != nil {
		t.Fatal(err)
	}
	drive := t.TempDir()
	if err := os.MkdirAll(filepath.Join(drive, "Film"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(data []byte) {
		if err := os.WriteFile(filepath.Join(drive, "Film", "poster.jpg"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first, second := jpegBytes(t, 40, 60), jpegBytes(t, 60, 90)
	write(first)
	var opens atomic.Int32
	var down atomic.Bool
	storages := &library.Storages{Remote: func(ctx context.Context, remote, dir string) (core.Storage, error) {
		opens.Add(1)
		if down.Load() {
			return nil, errors.New("remote held")
		}
		return (&library.Storages{}).Open(ctx, filepath.ToSlash(drive))
	}}
	cache := t.TempDir()
	srv := httptest.NewServer(New(Config{Store: s, Dir: cache, Storages: storages}).Handler())
	t.Cleanup(srv.Close)
	get := func(name string, wantOpens int32, want []byte) {
		t.Helper()
		opens.Store(0)
		resp, err := http.Get(srv.URL + "/images/" + stored[0].ID.String())
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !bytes.Equal(body, want) {
			t.Errorf("%s: GET = %d, %d bytes; want = 200 and the %d bytes", name, resp.StatusCode, len(body), len(want))
		}
		if got := opens.Load(); got != wantOpens {
			t.Errorf("%s: remote opened %d times, want = %d", name, got, wantOpens)
		}
	}
	get("first", 1, first)
	write(second)
	get("again", 0, first)
	kept := filepath.Join(cache, "originals", "library", stored[0].ID.String())
	old := time.Now().Add(-remoteOriginalAge - time.Minute)
	if err := os.Chtimes(kept, old, old); err != nil {
		t.Fatal(err)
	}
	down.Store(true)
	get("a day later, the remote failing", 1, first)
	down.Store(false)
	get("a day later", 1, second)
	get("after reading it again", 0, second)
}

func TestFetchImageCrops(t *testing.T) {
	cover := jpegBytes(t, 800, 538)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(cover) }))
	t.Cleanup(provider.Close)
	s := New(Config{Dir: t.TempDir()})
	for _, tt := range []struct {
		crop          core.ImageCrop
		width, height int
	}{{core.ImageCropNone, 800, 538}, {core.ImageCropSleeveFront, 379, 538}} {
		data, err := s.FetchImage(t.Context(), core.Image{ID: core.NewID(), RemoteURL: provider.URL + "/pl.jpg", Crop: tt.crop})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != tt.width || cfg.Height != tt.height {
			t.Errorf("crop %q: got = %d×%d %v, want = %d×%d", tt.crop, cfg.Width, cfg.Height, err, tt.width, tt.height)
		}
	}
}

func TestImageReferer(t *testing.T) {
	tests := []struct{ host, want string }{
		{"img1.doubanio.com", "https://movie.douban.com/"},
		{"doubanio.com", "https://movie.douban.com/"},
		{"notdoubanio.com", ""},
		{"image.tmdb.org", ""},
	}
	for _, tt := range tests {
		if got := imageReferer(tt.host); got != tt.want {
			t.Errorf("imageReferer(%q) = %q, want = %q", tt.host, got, tt.want)
		}
	}
}

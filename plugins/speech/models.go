// The local models of the bundled services (docs/plugins.md §8.16):
// Whisper, Kokoro and Piper models in the speaches container's volume, and
// MMS's forced aligner + Kim_Vocal_2 vocal separator (+ libonnxruntime when
// needed) in the plugin's data folder.

package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// progressFunc receives download fraction [0, 1] and status text.
type progressFunc func(ctx context.Context, fraction float64, status string)

// modelRef identifies a downloadable local or container model.
type modelRef struct {
	kind string
	name string
}

func (m modelRef) String() string {
	if m.name == "" {
		return m.kind
	}
	return m.kind + " " + m.name
}

func whisperModel(name string) modelRef    { return modelRef{kind: "whisper", name: name} }
func speachesModel(name string) modelRef   { return modelRef{kind: "speaches", name: name} }
func mlxWhisperModel(name string) modelRef { return modelRef{kind: "mlx-whisper", name: name} }

var (
	alignerModel        = modelRef{kind: "aligner"}
	vocalSeparatorModel = modelRef{kind: "vocal-separator"}
)

const (
	ortReleaseVersion  = "1.32.0"
	ortIntelMacVersion = "1.20.1" // v1.32 dropped osx-x86_64 prebuilt archives
	ortVersionMarker   = ".ort-version"
)

func desiredORTVersion() string {
	if runtime.GOOS == "darwin" && runtime.GOARCH == "amd64" {
		return ortIntelMacVersion
	}
	return ortReleaseVersion
}

func ortArchiveURL() (string, error) {
	ver := desiredORTVersion()
	base := fmt.Sprintf("https://github.com/microsoft/onnxruntime/releases/download/v%s/", ver)
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64":
		return base + fmt.Sprintf("onnxruntime-osx-arm64-%s.tgz", ver), nil
	case "darwin/amd64":
		return base + fmt.Sprintf("onnxruntime-osx-x86_64-%s.tgz", ver), nil
	case "linux/amd64":
		return base + fmt.Sprintf("onnxruntime-linux-x64-%s.tgz", ver), nil
	case "linux/arm64":
		return base + fmt.Sprintf("onnxruntime-linux-aarch64-%s.tgz", ver), nil
	case "windows/amd64":
		return base + fmt.Sprintf("onnxruntime-win-x64-%s.zip", ver), nil
	default:
		return "", fmt.Errorf("no prebuilt onnxruntime for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
}

type activeDownload struct {
	done chan struct{}
	err  error
}

// modelsStore manages model files in root and in speaches.
type modelsStore struct {
	root           string
	libDir         string
	speaches       *speachesClient
	mlx            *mlxEngine
	aligner        *forcedAligner
	vocalSeparator *vocalSeparator
	httpClient     *http.Client
	log            *slog.Logger

	mu          sync.Mutex
	downloading map[modelRef]*activeDownload
}

func newModelsStore(root string, speaches *speachesClient, log *slog.Logger) *modelsStore {
	if speaches == nil {
		speaches = newSpeachesClient(nil, "", log)
	}
	if log == nil {
		log = slog.Default()
	}
	libDir := filepath.Join(root, "lib")
	return &modelsStore{
		root:           root,
		libDir:         libDir,
		speaches:       speaches,
		mlx:            newMLXEngine(root, log),
		aligner:        newForcedAligner(filepath.Join(root, "aligner"), libDir),
		vocalSeparator: newVocalSeparator(filepath.Join(root, "vocal-separator"), libDir),
		httpClient:     &http.Client{},
		log:            log,
		downloading:    make(map[modelRef]*activeDownload),
	}
}

func (m *modelsStore) ready(ctx context.Context, ref modelRef) bool {
	m.mu.Lock()
	_, inFlight := m.downloading[ref]
	m.mu.Unlock()
	if inFlight {
		return false
	}
	switch ref.kind {
	case "whisper", "speaches":
		return m.speaches.has(ctx, ref.name)
	case "mlx-whisper":
		return m.mlx.modelReady(ref.name)
	case "aligner":
		return m.aligner.ready()
	case "vocal-separator":
		return m.vocalSeparator.ready()
	default:
		return false
	}
}

func (m *modelsStore) download(ctx context.Context, refs []modelRef, progress progressFunc) ([]string, error) {
	seen := make(map[modelRef]bool, len(refs))
	var todo []modelRef
	for _, ref := range refs {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if !m.ready(ctx, ref) {
			todo = append(todo, ref)
		}
	}
	if progress == nil {
		progress = func(context.Context, float64, string) {}
	}
	var done []string
	var errs []error
	for i, ref := range todo {
		progress(ctx, float64(i)/float64(len(todo)), ref.String())
		part := func(pctx context.Context, f float64, status string) {
			msg := ref.String()
			if status != "" {
				msg += " · " + status
			}
			progress(pctx, (float64(i)+f)/float64(len(todo)), msg)
		}

		m.mu.Lock()
		ad, exists := m.downloading[ref]
		if !exists {
			ad = &activeDownload{done: make(chan struct{})}
			m.downloading[ref] = ad
			go func(r modelRef, d *activeDownload) {
				d.err = m.downloadOne(ctx, r, part)
				m.mu.Lock()
				delete(m.downloading, r)
				m.mu.Unlock()
				close(d.done)
			}(ref, ad)
		}
		m.mu.Unlock()

		select {
		case <-ad.done:
		case <-ctx.Done():
			return done, ctx.Err()
		}
		if ad.err != nil {
			m.log.WarnContext(ctx, "downloading model failed", "model", ref.String(), "err", ad.err)
			errs = append(errs, ad.err)
			continue
		}
		done = append(done, ref.String())
	}
	if len(errs) > 0 {
		return done, errors.Join(errs...)
	}
	return done, nil
}

func (m *modelsStore) ensureORT(ctx context.Context) error {
	wantVer := desiredORTVersion()
	if os.Getenv("ONNXRUNTIME_LIB_PATH") != "" {
		if findORTLibrary(m.libDir) != "" {
			return nil
		}
	}
	markerPath := filepath.Join(m.libDir, ortVersionMarker)
	if findORTLibrary(m.libDir) != "" {
		if raw, err := os.ReadFile(markerPath); err == nil && strings.TrimSpace(string(raw)) == wantVer {
			return nil
		}
	}
	u, err := ortArchiveURL()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.libDir, 0o755); err != nil {
		return err
	}
	archive := filepath.Join(m.libDir, path.Base(u))
	if err := m.fetchFile(ctx, u, archive, nil); err != nil {
		// If an older library is already usable on disk, keep going rather than breaking offline runs.
		if findORTLibrary(m.libDir) != "" {
			return nil
		}
		return err
	}
	defer os.Remove(archive)
	if strings.HasSuffix(u, ".zip") {
		if err := extractORTZip(archive, m.libDir); err != nil {
			return err
		}
	} else {
		if err := extractORTTarGz(archive, m.libDir); err != nil {
			return err
		}
	}
	_ = os.WriteFile(markerPath, []byte(wantVer+"\n"), 0o644)
	return nil
}

func (m *modelsStore) downloadOne(ctx context.Context, ref modelRef, progress progressFunc) error {
	m.log.InfoContext(ctx, "downloading model", "model", ref.String())
	switch ref.kind {
	case "whisper", "speaches":
		if err := m.speaches.download(ctx, ref.name); err != nil {
			return err
		}
	case "mlx-whisper":
		if err := m.mlx.download(ctx, ref.name); err != nil {
			return err
		}
	case "aligner":
		if err := m.ensureORT(ctx); err != nil {
			m.log.WarnContext(ctx, "onnxruntime library unavailable", "err", err)
		}
		folder := filepath.Join(m.root, "aligner")
		if err := m.fetchFile(ctx, alignerRepository+alignerVocabFile, filepath.Join(folder, alignerVocabFile), nil); err != nil {
			return err
		}
		if err := m.fetchFile(ctx, alignerRepository+alignerModelFile, filepath.Join(folder, filepath.Base(alignerModelFile)), progress); err != nil {
			return err
		}
	case "vocal-separator":
		if err := m.ensureORT(ctx); err != nil {
			m.log.WarnContext(ctx, "onnxruntime library unavailable", "err", err)
		}
		folder := filepath.Join(m.root, "vocal-separator")
		if err := m.fetchFile(ctx, vocalModelURL, filepath.Join(folder, vocalModelFile), progress); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown model %s", ref)
	}
	m.log.InfoContext(ctx, "downloaded model", "model", ref.String())
	return nil
}

func (m *modelsStore) fetchFile(ctx context.Context, rawURL, dest string, progress progressFunc) error {
	if _, err := os.Stat(dest); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %d", rawURL, resp.StatusCode)
	}
	part := dest + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	size := resp.ContentLength
	var got, logged int64
	buf := make([]byte, 1<<20)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				_ = os.Remove(part)
				return werr
			}
			got += int64(n)
			if size > 0 && got*10/size > logged {
				logged = got * 10 / size
				if progress != nil {
					progress(ctx, float64(logged)/10.0, fmt.Sprintf("%s · %d/%d MB", filepath.Base(dest), got>>20, size>>20))
				}
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			_ = f.Close()
			_ = os.Remove(part)
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, dest)
}

func extractORTTarGz(archive, destDir string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	target := ortLibFilename()
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := path.Base(hdr.Name)
		if strings.HasPrefix(base, "libonnxruntime") && (strings.HasSuffix(base, ".dylib") || strings.Contains(base, ".so")) {
			outPath := filepath.Join(destDir, target)
			out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			return nil
		}
	}
	return errors.New("libonnxruntime not found in archive")
}

func extractORTZip(archive, destDir string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if path.Base(zf.Name) != "onnxruntime.dll" {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(filepath.Join(destDir, "onnxruntime.dll"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		_ = rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return errors.New("onnxruntime.dll not found in archive")
}

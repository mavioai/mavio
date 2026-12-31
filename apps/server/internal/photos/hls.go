package photos

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/mavioai/mavio/libs/core"
)

const hlsSegmentSeconds = 4

type hlsVariant struct {
	Name      string // "2160p", "1080p", "720p", "480p"
	Height    int
	Bandwidth int
	CRF       int
}

// hlsVariantsFor computes the adaptive bitrate ladder for a home video based
// on its source height and administrator PhotoSystemConfig (P1-02: supports 4K/2160p).
func hlsVariantsFor(srcHeight int, cfg core.PhotoSystemConfig) []hlsVariant {
	maxRes := cfg.VideoMaxResolution
	if maxRes <= 0 {
		maxRes = 1080
	}
	crf := cfg.VideoCRF
	if crf < 16 || crf > 34 {
		crf = 23
	}
	if srcHeight <= 0 {
		srcHeight = 1080
	}
	capH := min(srcHeight, maxRes)
	var out []hlsVariant
	if capH >= 2160 {
		out = append(out, hlsVariant{Name: "2160p", Height: 2160, Bandwidth: 14000000, CRF: crf})
	}
	if capH >= 1080 {
		out = append(out, hlsVariant{Name: "1080p", Height: 1080, Bandwidth: 5500000, CRF: crf})
	}
	if capH >= 720 {
		out = append(out, hlsVariant{Name: "720p", Height: 720, Bandwidth: 2800000, CRF: crf + 1})
	}
	out = append(out, hlsVariant{Name: "480p", Height: 480, Bandwidth: 1200000, CRF: crf + 2})
	if capH < 480 {
		// Keep original resolution as single variant for low-res legacy clips.
		h := max(240, capH-(capH%2))
		out = []hlsVariant{{Name: "480p", Height: h, Bandwidth: 1200000, CRF: crf}}
	}
	return out
}

func (s *Service) hlsCacheDir(itemID core.ID, variant string) string {
	return filepath.Join(s.cacheDir, "photos", itemID.String(), "hls", variant)
}

func (s *Service) hlsSegLock(key string) *sync.Mutex {
	v, _ := s.hlsLocks.LoadOrStore(key, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// handleHLSMaster serves a multi-bitrate HLS master playlist for a home video.
func (s *Service) handleHLSMaster(w http.ResponseWriter, r *http.Request, itemID core.ID) {
	ctx := r.Context()
	entry, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	cfg, _ := s.store.PhotoExtras().GetSystemConfig(ctx)
	variants := hlsVariantsFor(entry.Asset.Height, cfg)

	// Forward query auth params (sig/exp/token) so hls.js and native Safari HLS
	// inherit authorization on variant playlists and segments seamlessly.
	qs := ""
	if r.URL.RawQuery != "" {
		qs = "?" + r.URL.RawQuery
	}

	codecs := "avc1.640028,mp4a.40.2"
	if strings.EqualFold(cfg.VideoCodec, "hevc") {
		codecs = "hvc1.1.6.L120.90,mp4a.40.2"
	}
	var sb strings.Builder
	sb.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	for _, v := range variants {
		wEst := max(2, int(math.Round(float64(v.Height)*16.0/9.0)))
		if entry.Asset.Width > 0 && entry.Asset.Height > 0 {
			wEst = max(2, int(math.Round(float64(v.Height)*float64(entry.Asset.Width)/float64(entry.Asset.Height))))
		}
		if wEst%2 != 0 {
			wEst++
		}
		fmt.Fprintf(&sb, "#EXT-X-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d,CODECS=\"%s\"\n",
			v.Bandwidth, wEst, v.Height, codecs)
		fmt.Fprintf(&sb, "%s/index.m3u8%s\n", v.Name, qs)
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write([]byte(sb.String()))
}

// handleHLSVariantPlaylist serves a deterministic VOD media playlist with 4s segments.
func (s *Service) handleHLSVariantPlaylist(w http.ResponseWriter, r *http.Request, itemID core.ID, variant string) {
	ctx := r.Context()
	entry, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !isValidHLSVariant(variant) {
		http.Error(w, "invalid variant", http.StatusBadRequest)
		return
	}
	durSec := float64(entry.Asset.DurationMs) / 1000.0
	if durSec <= 0 {
		durSec = float64(hlsSegmentSeconds)
	}
	totalSegs := max(1, int(math.Ceil(durSec/float64(hlsSegmentSeconds))))

	qs := ""
	if r.URL.RawQuery != "" {
		qs = "?" + r.URL.RawQuery
	}

	var sb strings.Builder
	sb.WriteString("#EXTM3U\n")
	sb.WriteString("#EXT-X-VERSION:3\n")
	fmt.Fprintf(&sb, "#EXT-X-TARGETDURATION:%d\n", hlsSegmentSeconds+1)
	sb.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	sb.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
	for i := range totalSegs {
		rem := durSec - float64(i*hlsSegmentSeconds)
		segDur := float64(hlsSegmentSeconds)
		if rem < segDur && rem > 0.05 {
			segDur = rem
		}
		fmt.Fprintf(&sb, "#EXTINF:%.3f,\nseg_%05d.ts%s\n", segDur, i, qs)
	}
	sb.WriteString("#EXT-X-ENDLIST\n")

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write([]byte(sb.String()))
}

// handleHLSSegment transcodes (or serves from cache) one 4-second MPEG-TS
// segment on demand with optional hardware acceleration and HDR-to-SDR
// tonemapping so 4K home videos start playing within ~1 second.
func (s *Service) handleHLSSegment(w http.ResponseWriter, r *http.Request, itemID core.ID, variant, segName string) {
	ctx := r.Context()
	if !isValidHLSVariant(variant) || !strings.HasPrefix(segName, "seg_") || !strings.HasSuffix(segName, ".ts") {
		http.Error(w, "invalid segment", http.StatusBadRequest)
		return
	}
	idxStr := strings.TrimSuffix(strings.TrimPrefix(segName, "seg_"), ".ts")
	segIdx, err := strconv.Atoi(idxStr)
	if err != nil || segIdx < 0 || segIdx > 100000 {
		http.Error(w, "invalid segment index", http.StatusBadRequest)
		return
	}

	dir := s.hlsCacheDir(itemID, variant)
	segPath := filepath.Join(dir, fmt.Sprintf("seg_%05d.ts", segIdx))

	if _, serr := os.Stat(segPath); serr != nil {
		lockKey := itemID.String() + ":" + variant + ":" + idxStr
		mu := s.hlsSegLock(lockKey)
		mu.Lock()
		defer mu.Unlock()
		if _, serr2 := os.Stat(segPath); serr2 != nil {
			if err := s.renderHLSSegment(ctx, itemID, variant, segIdx, segPath); err != nil {
				http.Error(w, "segment transcode failed: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	http.ServeFile(w, r, segPath)
}

func (s *Service) renderHLSSegment(ctx context.Context, itemID core.ID, variant string, segIdx int, segPath string) error {
	it, err := s.store.Items().Get(ctx, itemID)
	if err != nil || it.Path == "" {
		return fmt.Errorf("asset path missing")
	}
	entry, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		return err
	}
	cfg, _ := s.store.PhotoExtras().GetSystemConfig(ctx)
	targetH := 720
	crf := cfg.VideoCRF
	if crf < 16 || crf > 34 {
		crf = 23
	}
	switch variant {
	case "2160p":
		targetH = 2160
	case "1080p":
		targetH = 1080
	case "720p":
		targetH = 720
		crf++
	case "480p":
		targetH = 480
		crf += 2
	}

	if err := os.MkdirAll(filepath.Dir(segPath), 0o755); err != nil {
		return err
	}
	localSrc := filepath.FromSlash(it.Path)
	if strings.HasPrefix(it.Path, core.RemoteScheme) {
		// P0-04: Materialize remote:// source once per item via streaming io.Copy
		// under an item-scoped mutex with atomic rename (never load multi-GB
		// video into RAM and never overwrite/unlink a shared file across segments).
		cachedSrc, cerr := s.ensureRemoteHLSSource(ctx, itemID, it.Path)
		if cerr != nil {
			return cerr
		}
		localSrc = cachedSrc
	}

	ffmpeg := s.ffmpegPath
	if ffmpeg == "" {
		ffmpeg, _ = exec.LookPath("ffmpeg")
	}
	if ffmpeg == "" {
		return fmt.Errorf("ffmpeg unavailable")
	}

	startSec := segIdx * hlsSegmentSeconds
	vf := fmt.Sprintf("scale=-2:min(ih\\,%d),format=yuv420p", targetH)
	if entry.Exif != nil && entry.Exif.IsHDR && cfg.VideoToneMapping != "none" {
		tm := cfg.VideoToneMapping
		if tm == "" {
			tm = "hable"
		}
		vf = fmt.Sprintf("scale=-2:min(ih\\,%d),zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=%s:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p", targetH, tm)
	}

	tmpOut := segPath + ".tmp.ts"
	defer os.Remove(tmpOut)

	runFFmpeg := func(encoder string, extraEnc []string) error {
		args := []string{
			"-hide_banner", "-loglevel", "error", "-y",
			"-ss", strconv.Itoa(startSec),
			"-i", localSrc,
			"-t", strconv.Itoa(hlsSegmentSeconds),
			"-vf", vf,
			"-c:v", encoder,
		}
		args = append(args, extraEnc...)
		args = append(args,
			"-c:a", "aac", "-b:a", "128k", "-ac", "2",
			"-output_ts_offset", strconv.Itoa(startSec),
			"-muxdelay", "0",
			"-f", "mpegts",
			tmpOut,
		)
		cmd := exec.CommandContext(ctx, ffmpeg, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}

	useHEVC := strings.EqualFold(cfg.VideoCodec, "hevc")
	var encErr error
	if cfg.VideoHWAccel && runtime.GOOS == "darwin" {
		if useHEVC {
			encErr = runFFmpeg("hevc_videotoolbox", []string{"-tag:v", "hvc1", "-b:v", hlsBitrateForHeight(targetH)})
		} else {
			encErr = runFFmpeg("h264_videotoolbox", []string{"-b:v", hlsBitrateForHeight(targetH)})
		}
	} else {
		encErr = fmt.Errorf("use software")
	}
	if encErr != nil {
		if useHEVC {
			if err := runFFmpeg("libx265", []string{"-preset", "veryfast", "-crf", strconv.Itoa(crf), "-tag:v", "hvc1"}); err != nil {
				vf = fmt.Sprintf("scale=-2:min(ih\\,%d),format=yuv420p", targetH)
				if err2 := runFFmpeg("libx264", []string{"-preset", "veryfast", "-crf", strconv.Itoa(crf)}); err2 != nil {
					return err2
				}
			}
		} else {
			// Software libx264 (with simpler fallback if zscale HDR filter isn't compiled in).
			if err := runFFmpeg("libx264", []string{"-preset", "veryfast", "-crf", strconv.Itoa(crf), "-profile:v", "high", "-level", "4.1"}); err != nil {
				vf = fmt.Sprintf("scale=-2:min(ih\\,%d),format=yuv420p", targetH)
				if err2 := runFFmpeg("libx264", []string{"-preset", "veryfast", "-crf", strconv.Itoa(crf)}); err2 != nil {
					return err2
				}
			}
		}
	}
	return os.Rename(tmpOut, segPath)
}

func (s *Service) ensureRemoteHLSSource(ctx context.Context, itemID core.ID, remotePath string) (string, error) {
	hlsRoot := filepath.Join(s.cacheDir, "photos", itemID.String(), "hls")
	if err := os.MkdirAll(hlsRoot, 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(remotePath)
	if ext == "" || len(ext) > 10 {
		ext = ".mp4"
	}
	dst := filepath.Join(hlsRoot, "source"+ext)
	if fi, err := os.Stat(dst); err == nil && fi.Size() > 0 {
		return dst, nil
	}
	mu := s.hlsSegLock("src:" + itemID.String())
	mu.Lock()
	defer mu.Unlock()
	if fi, err := os.Stat(dst); err == nil && fi.Size() > 0 {
		return dst, nil
	}
	rc, err := s.openStorageFile(ctx, remotePath)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, rc); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

func hlsBitrateForHeight(h int) string {
	switch {
	case h >= 2160:
		return "14M"
	case h >= 1080:
		return "5M"
	case h >= 720:
		return "2500k"
	default:
		return "1100k"
	}
}

func isValidHLSVariant(v string) bool {
	return v == "2160p" || v == "1080p" || v == "720p" || v == "480p"
}

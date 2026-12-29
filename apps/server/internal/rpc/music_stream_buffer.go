package rpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxBufferedMusicStreams = 8
	maxMusicBufferBytes     = 120 << 20 // 120 MiB cap per track (protects against endless live streams)
	directRangeJumpBytes    = 4 << 20   // Fall back to a one-off Range probe when jumping >4 MiB past downloaded offset
	defaultMusicCacheLimit  = 2 << 30   // 2 GiB persistent LRU disk cache, matching mygo-music

	// Adaptive parallel Range boost: every track starts as a single sequential GET
	// (like mygo-music). Only if a Range-capable upstream with >2 MiB remaining
	// sustains below adaptiveSlowBytesPerSec after adaptiveProbeAfter (e.g. CDN
	// single-connection pacing on 24-bit FLAC) do we engage bounded parallel Range
	// workers — and immediately fall back to single-stream on any 403/429/non-206.
	adaptiveProbeAfter      = 800 * time.Millisecond
	adaptiveMinRemaining    = 2 << 20
	adaptiveSlowBytesPerSec = 320 << 10 // 320 KiB/s threshold (above 24-bit/48kHz FLAC bitrate)
	adaptiveChunkSize       = 512 << 10
	adaptiveChunkWorkers    = 5
	adaptiveChunkRetries    = 1
)

type cachedMusicMeta struct {
	ContentType    string `json:"content_type"`
	Size           int64  `json:"size"`
	SourceName     string `json:"source_name,omitempty"`
	Quality        string `json:"quality,omitempty"`
	BitrateKbps    int32  `json:"bitrate_kbps,omitempty"`
	MinCommitBytes int64  `json:"-"`
}

// musicStreamCache persists fully downloaded online music tracks in a bounded
// LRU directory (modeled on mygo-music/internal/player/cache.go) so replays,
// seeks, and recently prefetched tracks open locally with zero network latency.
type musicStreamCache struct {
	dir   string
	mu    sync.Mutex
	limit int64
}

func newMusicStreamCache(dir string, limitBytes int64) *musicStreamCache {
	if strings.TrimSpace(dir) == "" || limitBytes <= 0 {
		return nil
	}
	c := &musicStreamCache{dir: dir, limit: limitBytes}
	c.dropStaleParts(0) // Remove orphaned .part files left by any previous crash/SIGKILL.
	return c
}

func musicCacheKey(pluginID, extKey, extID, quality string) string {
	if strings.TrimSpace(extID) == "" {
		return ""
	}
	q := strings.ToLower(strings.TrimSpace(quality))
	if q == "" {
		q = "default"
	}
	sum := sha256.Sum256([]byte(pluginID + "\x00" + extKey + "\x00" + extID + "\x00" + q))
	return hex.EncodeToString(sum[:16])
}

func (c *musicStreamCache) Lookup(key string) (path string, meta cachedMusicMeta, ok bool) {
	if c == nil || key == "" {
		return "", cachedMusicMeta{}, false
	}
	metaBytes, err := os.ReadFile(filepath.Join(c.dir, key+".json"))
	if err != nil {
		return "", cachedMusicMeta{}, false
	}
	if json.Unmarshal(metaBytes, &meta) != nil || meta.Size <= 0 {
		return "", cachedMusicMeta{}, false
	}
	audioPath := filepath.Join(c.dir, key+".audio")
	info, err := os.Stat(audioPath)
	if err != nil || info.Size() != meta.Size {
		return "", cachedMusicMeta{}, false
	}
	now := time.Now()
	_ = os.Chtimes(audioPath, now, now)
	return audioPath, meta, true
}

func (c *musicStreamCache) CreatePart() (*os.File, error) {
	if c == nil {
		return os.CreateTemp("", "mavio-music-*.buf")
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return os.CreateTemp("", "mavio-music-*.buf")
	}
	return os.CreateTemp(c.dir, "mavio-music-*.part")
}

func (c *musicStreamCache) Commit(key, partPath string, meta cachedMusicMeta) (finalPath string, kept bool) {
	if c == nil || key == "" || partPath == "" || meta.Size <= 0 {
		return partPath, false
	}
	c.mu.Lock()
	limit := c.limit
	c.mu.Unlock()
	if limit <= 0 || meta.Size > min(maxMusicBufferBytes, limit/4) {
		return partPath, false
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return partPath, false
	}
	finalPath = filepath.Join(c.dir, key+".audio")
	if err := os.Rename(partPath, finalPath); err != nil {
		return partPath, false
	}
	if metaBytes, err := json.Marshal(meta); err == nil {
		_ = os.WriteFile(filepath.Join(c.dir, key+".json"), metaBytes, 0o600)
	}
	c.prune(finalPath)
	return finalPath, true
}

type cachedAudioEntry struct {
	path string
	size int64
	used time.Time
}

func (c *musicStreamCache) prune(keep string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropStaleParts(time.Hour)
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	var items []cachedAudioEntry
	var total int64
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".audio") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(c.dir, e.Name())
		items = append(items, cachedAudioEntry{path: p, size: info.Size(), used: info.ModTime()})
		total += info.Size()
	}
	if total <= c.limit {
		return
	}
	slices.SortFunc(items, func(a, b cachedAudioEntry) int {
		return a.used.Compare(b.used)
	})
	for _, it := range items {
		if total <= c.limit {
			return
		}
		if it.path == keep {
			continue
		}
		_ = os.Remove(it.path)
		_ = os.Remove(strings.TrimSuffix(it.path, ".audio") + ".json")
		total -= it.size
	}
}

func (c *musicStreamCache) dropStaleParts(minAge time.Duration) {
	if c == nil {
		return
	}
	parts, _ := filepath.Glob(filepath.Join(c.dir, "mavio-music-*.part"))
	for _, p := range parts {
		if minAge <= 0 {
			_ = os.Remove(p)
			continue
		}
		if info, err := os.Stat(p); err == nil && time.Since(info.ModTime()) > minAge {
			_ = os.Remove(p)
		}
	}
}

// musicStreamBuffer downloads an online audio track once in a single sequential
// upstream HTTP GET into a local file (modeled on mygo-music/internal/player/stream.go),
// committing complete downloads to musicStreamCache so any number of browser Range
// requests, seeks, and replays are served immediately at local page-cache speed
// without triggering upstream CDN concurrency limits.
type musicStreamBuffer struct {
	client    *http.Client
	targetURL string
	userAgent string
	headers   map[string]string
	cache     *musicStreamCache
	cacheKey  string
	metaSeed  cachedMusicMeta
	onFinish  func()

	cancel   context.CancelFunc
	pluginID string
	refresh  func(context.Context) (string, map[string]string, bool)

	mu          sync.Mutex
	cond        *sync.Cond
	refs        int
	started     bool
	metaReady   bool
	contentType string
	totalSize   int64 // -1 if unknown
	statusCode  int
	file        *os.File
	filePath    string
	cached      bool // true when file is owned by musicStreamCache (never delete on Close)
	written     int64
	done        bool
	canceled    bool
	err         error
	closed      bool
	readers     int
}

func newMusicStreamBuffer(
	client *http.Client,
	targetURL, userAgent string,
	headers map[string]string,
	cache *musicStreamCache,
	cacheKey string,
	metaSeed cachedMusicMeta,
	onFinish func(),
) *musicStreamBuffer {
	b := &musicStreamBuffer{
		client:    client,
		targetURL: targetURL,
		userAgent: userAgent,
		headers:   headers,
		cache:     cache,
		cacheKey:  cacheKey,
		metaSeed:  metaSeed,
		onFinish:  onFinish,
		refs:      1,
		totalSize: -1,
	}
	b.cond = sync.NewCond(&b.mu)
	return b
}

func newCachedMusicStreamBuffer(path string, meta cachedMusicMeta) (*musicStreamBuffer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	ct := meta.ContentType
	if ct == "" {
		ct = "audio/mpeg"
	}
	b := &musicStreamBuffer{
		refs:        1,
		started:     true,
		metaReady:   true,
		contentType: ct,
		totalSize:   meta.Size,
		statusCode:  http.StatusOK,
		file:        f,
		cached:      true,
		written:     meta.Size,
		done:        true,
		metaSeed:    meta,
	}
	b.cond = sync.NewCond(&b.mu)
	return b, nil
}

// Retain increments the shared reference count when multiple grants share one
// in-flight buffer (e.g. a prefetched track promoted to active playback).
func (b *musicStreamBuffer) Retain() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.canceled || b.refs <= 0 || (b.done && b.err != nil) {
		return false
	}
	b.refs++
	return true
}

// MetaSeed returns the resolved metadata associated with this buffer.
func (b *musicStreamBuffer) MetaSeed() cachedMusicMeta {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.metaSeed
}

// IsDone reports whether the track has completely finished downloading without error.
func (b *musicStreamBuffer) IsDone() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.done && b.err == nil && b.written > 0
}

// CancelDownload aborts an in-flight background download (e.g. when the user
// skips to a different track), leaving already-completed buffers untouched.
func (b *musicStreamBuffer) CancelDownload() {
	b.mu.Lock()
	if b.done || b.cached {
		b.mu.Unlock()
		return
	}
	b.canceled = true
	cancel := b.cancel
	b.cond.Broadcast()
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// SetPlugin associates the owning plugin ID with this buffer so upstream
// requests route through the same proxy as the plugin that resolved the URL.
func (b *musicStreamBuffer) SetPlugin(pluginID string) {
	b.mu.Lock()
	b.pluginID = pluginID
	b.mu.Unlock()
}

// SetRefresh registers a one-shot callback invoked when the initial upstream
// GET returns HTTP 403 or 410 (e.g. expired or rejected signed stream URL).
func (b *musicStreamBuffer) SetRefresh(fn func(context.Context) (string, map[string]string, bool)) {
	b.mu.Lock()
	b.refresh = fn
	b.mu.Unlock()
}

// Target returns the current upstream URL and headers (reflecting any refresh).
func (b *musicStreamBuffer) Target() (string, map[string]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.targetURL, b.headers
}

// Start kicks off the single background upstream download if not already started.
func (b *musicStreamBuffer) Start() {
	b.mu.Lock()
	if b.started || b.closed {
		b.mu.Unlock()
		return
	}
	b.started = true
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	b.mu.Unlock()

	go b.run(ctx)
}

func (b *musicStreamBuffer) run(ctx context.Context) {
	finish := func(err error) {
		b.mu.Lock()
		b.metaReady = true
		b.done = true
		if b.err == nil {
			b.err = err
		}
		b.cond.Broadcast()
		b.cleanupLocked()
		onFinish := b.onFinish
		b.onFinish = nil
		b.mu.Unlock()
		if onFinish != nil {
			onFinish()
		}
	}

	doFetch := func() (*http.Response, error) {
		b.mu.Lock()
		target := b.targetURL
		hdrs := b.headers
		pid := b.pluginID
		b.mu.Unlock()
		reqCtx := withStreamPlugin(ctx, pid)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		if b.userAgent != "" {
			req.Header.Set("User-Agent", b.userAgent)
		}
		for k, v := range hdrs {
			if k != "" && v != "" {
				req.Header.Set(k, v)
			}
		}
		return b.client.Do(req)
	}

	resp, err := doFetch()
	if err != nil {
		finish(err)
		return
	}

	for attempt := range 2 {
		if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusGone {
			break
		}
		b.mu.Lock()
		refreshFn := b.refresh
		pid := b.pluginID
		b.mu.Unlock()
		if refreshFn == nil {
			break
		}
		origStatus := resp.StatusCode
		_ = resp.Body.Close()
		slog.InfoContext(ctx, "refreshing online music stream after upstream error", "plugin", pid, "status", origStatus, "attempt", attempt+1)
		newURL, newHdrs, ok := refreshFn(ctx)
		if !ok || newURL == "" {
			b.mu.Lock()
			b.statusCode = origStatus
			b.mu.Unlock()
			finish(fmt.Errorf("upstream status %d", origStatus))
			return
		}
		b.mu.Lock()
		b.targetURL = newURL
		if len(newHdrs) > 0 {
			b.headers = newHdrs
		}
		b.mu.Unlock()
		resp, err = doFetch()
		if err != nil {
			finish(err)
			return
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b.mu.Lock()
		b.statusCode = resp.StatusCode
		b.mu.Unlock()
		finish(fmt.Errorf("upstream status %d", resp.StatusCode))
		return
	}

	if resp.ContentLength > maxMusicBufferBytes {
		finish(errors.New("stream exceeds buffer cap"))
		return
	}

	tmp, err := b.cache.CreatePart()
	if err != nil {
		finish(err)
		return
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "audio/mpeg"
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		finish(errors.New("buffer closed"))
		return
	}
	b.file = tmp
	b.filePath = tmp.Name()
	b.contentType = ct
	b.totalSize = resp.ContentLength
	b.statusCode = resp.StatusCode
	b.metaReady = true
	b.cond.Broadcast()
	b.mu.Unlock()

	acceptsRanges := strings.EqualFold(strings.TrimSpace(resp.Header.Get("Accept-Ranges")), "bytes")
	startedAt := time.Now()
	boostChecked := false
	boosted := false

	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			b.mu.Lock()
			if b.closed || b.written+int64(n) > maxMusicBufferBytes {
				b.mu.Unlock()
				finish(errors.New("buffer closed or cap exceeded"))
				return
			}
			off := b.written
			b.mu.Unlock()

			if _, werr := tmp.WriteAt(buf[:n], off); werr != nil {
				finish(werr)
				return
			}
			b.mu.Lock()
			b.written += int64(n)
			writtenNow := b.written
			totalNow := b.totalSize
			b.cond.Broadcast()
			b.mu.Unlock()

			// Check once after adaptiveProbeAfter whether this single connection is
			// being paced below lossless-safe throughput by an upstream Range CDN.
			if !boostChecked && acceptsRanges && totalNow > 0 && totalNow-writtenNow >= adaptiveMinRemaining {
				if elapsed := time.Since(startedAt); elapsed >= adaptiveProbeAfter {
					boostChecked = true
					rate := float64(writtenNow) / elapsed.Seconds()
					if rate < adaptiveSlowBytesPerSec {
						boosted = true
						break
					}
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			finish(rerr)
			return
		}
	}

	if boosted {
		_ = resp.Body.Close()
		b.mu.Lock()
		startFrom := b.written
		total := b.totalSize
		b.mu.Unlock()
		if err := b.finishParallelWithFallback(ctx, tmp, startFrom, total); err != nil {
			finish(err)
			return
		}
	}

	b.mu.Lock()
	if b.totalSize < 0 {
		b.totalSize = b.written
	}
	complete := !b.closed && b.written > 0 && (b.totalSize <= 0 || b.written == b.totalSize)
	meta := b.metaSeed
	meta.ContentType = b.contentType
	meta.Size = b.written
	partPath := b.filePath
	readers := b.readers
	b.mu.Unlock()

	allowCommit := meta.MinCommitBytes <= 0 || meta.Size >= meta.MinCommitBytes
	if complete && allowCommit && b.cache != nil && b.cacheKey != "" && partPath != "" {
		// If no reader currently holds the fd, close -> rename -> reopen
		// cleanly (required on Windows, harmless on Unix).
		if readers == 0 {
			b.mu.Lock()
			if !b.closed && b.readers == 0 && b.file != nil {
				_ = b.file.Close()
				finalPath, kept := b.cache.Commit(b.cacheKey, partPath, meta)
				if f, oerr := os.Open(finalPath); oerr == nil {
					b.file = f
					if kept {
						b.cached = true
						b.filePath = ""
					}
				} else {
					b.file = nil
				}
			}
			b.mu.Unlock()
		} else if _, kept := b.cache.Commit(b.cacheKey, partPath, meta); kept {
			b.mu.Lock()
			b.cached = true
			b.filePath = ""
			b.mu.Unlock()
		}
	}

	finish(nil)
}

var errRangeNotAllowed = errors.New("upstream rejected parallel range")

type adaptiveSpan struct {
	start int64
	end   int64
}

// finishParallelWithFallback downloads [startFrom, total) using bounded 512 KiB
// Range workers with live 64 KiB head-chunk progress (zero head-of-line blocking).
// If the upstream rejects Range or rate-limits concurrency (403/429/non-206), it
// falls back cleanly to a single sequential Range resume from b.written.
func (b *musicStreamBuffer) finishParallelWithFallback(ctx context.Context, f *os.File, startFrom, total int64) error {
	err := b.runAdaptiveParallel(ctx, f, startFrom, total)
	if err == nil || ctx.Err() != nil {
		return err
	}
	if !errors.Is(err, errRangeNotAllowed) {
		// Even on transient parallel errors, attempt a single sequential Range resume
		// from the current contiguous cursor before failing the stream.
		slog.DebugContext(ctx, "parallel boost falling back to single-stream resume", "err", err)
	}
	b.mu.Lock()
	resumeFrom := b.written
	b.mu.Unlock()
	if resumeFrom >= total {
		return nil
	}
	return b.streamSequentialRange(ctx, f, resumeFrom, total)
}

func (b *musicStreamBuffer) runAdaptiveParallel(ctx context.Context, f *os.File, startFrom, total int64) error {
	workCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	chunkProgress := make(map[int64]int64)
	advanceLocked := func() {
		for b.written < total {
			spanStart := startFrom + ((b.written-startFrom)/adaptiveChunkSize)*adaptiveChunkSize
			prog, ok := chunkProgress[spanStart]
			if !ok || prog <= b.written {
				break
			}
			b.written = prog
			if b.written >= min(spanStart+adaptiveChunkSize, total) {
				delete(chunkProgress, spanStart)
			}
		}
	}
	onProgress := func(spanStart, newEnd int64) {
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return
		}
		if newEnd > chunkProgress[spanStart] {
			chunkProgress[spanStart] = newEnd
			prev := b.written
			advanceLocked()
			if b.written > prev {
				b.cond.Broadcast()
			}
		}
		b.mu.Unlock()
	}

	jobs := make(chan adaptiveSpan)
	var errMu sync.Mutex
	var firstErr error
	setErr := func(err error) {
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
			cancelWorkers()
		}
		errMu.Unlock()
	}

	var wg sync.WaitGroup
	for range adaptiveChunkWorkers {
		wg.Go(func() {
			for span := range jobs {
				if workCtx.Err() != nil {
					return
				}
				if err := b.fetchAdaptiveSpan(workCtx, f, span, onProgress); err != nil {
					setErr(err)
					return
				}
				onProgress(span.start, span.end+1)
			}
		})
	}

	go func() {
		defer close(jobs)
		for off := startFrom; off < total; off += adaptiveChunkSize {
			end := min(off+adaptiveChunkSize-1, total-1)
			select {
			case jobs <- adaptiveSpan{start: off, end: end}:
			case <-workCtx.Done():
				return
			}
		}
	}()

	wg.Wait()
	errMu.Lock()
	err := firstErr
	errMu.Unlock()
	return err
}

func (b *musicStreamBuffer) fetchAdaptiveSpan(ctx context.Context, f *os.File, span adaptiveSpan, onProgress func(spanStart, newEnd int64)) error {
	var lastErr error
	for attempt := 0; attempt <= adaptiveChunkRetries; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		b.mu.Lock()
		target := b.targetURL
		hdrs := b.headers
		pid := b.pluginID
		b.mu.Unlock()
		req, err := http.NewRequestWithContext(withStreamPlugin(ctx, pid), http.MethodGet, target, nil)
		if err != nil {
			return err
		}
		if b.userAgent != "" {
			req.Header.Set("User-Agent", b.userAgent)
		}
		for k, v := range hdrs {
			if k != "" && v != "" {
				req.Header.Set(k, v)
			}
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", span.start, span.end))

		resp, err := b.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode == http.StatusRequestedRangeNotSatisfiable || resp.StatusCode != http.StatusPartialContent {
			_ = resp.Body.Close()
			return fmt.Errorf("%w: status %d", errRangeNotAllowed, resp.StatusCode)
		}

		wantLen := span.end - span.start + 1
		buf := make([]byte, 64<<10)
		var copied int64
		var readErr error
		for copied < wantLen {
			toRead := min(int64(len(buf)), wantLen-copied)
			n, rerr := resp.Body.Read(buf[:toRead])
			if n > 0 {
				b.mu.Lock()
				closed := b.closed
				b.mu.Unlock()
				if closed {
					_ = resp.Body.Close()
					return errors.New("buffer closed")
				}
				if _, werr := f.WriteAt(buf[:n], span.start+copied); werr != nil {
					_ = resp.Body.Close()
					return werr
				}
				copied += int64(n)
				onProgress(span.start, span.start+copied)
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				readErr = rerr
				break
			}
		}
		_ = resp.Body.Close()
		if readErr == nil && copied == wantLen {
			return nil
		}
		if readErr != nil {
			lastErr = readErr
		} else {
			lastErr = fmt.Errorf("short chunk read %d/%d", copied, wantLen)
		}
	}
	return lastErr
}

func (b *musicStreamBuffer) streamSequentialRange(ctx context.Context, f *os.File, startFrom, total int64) error {
	b.mu.Lock()
	target := b.targetURL
	hdrs := b.headers
	pid := b.pluginID
	b.mu.Unlock()
	req, err := http.NewRequestWithContext(withStreamPlugin(ctx, pid), http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	if b.userAgent != "" {
		req.Header.Set("User-Agent", b.userAgent)
	}
	for k, v := range hdrs {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-", startFrom))
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("resume status %d", resp.StatusCode)
	}
	off := startFrom
	if resp.StatusCode == http.StatusOK {
		// Upstream ignored Range and restarted from 0; discard already-written prefix.
		if _, derr := io.CopyN(io.Discard, resp.Body, startFrom); derr != nil {
			return derr
		}
	}
	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			b.mu.Lock()
			if b.closed || off+int64(n) > maxMusicBufferBytes {
				b.mu.Unlock()
				return errors.New("buffer closed or cap exceeded")
			}
			b.mu.Unlock()
			if _, werr := f.WriteAt(buf[:n], off); werr != nil {
				return werr
			}
			off += int64(n)
			b.mu.Lock()
			if off > b.written {
				b.written = off
				b.cond.Broadcast()
			}
			b.mu.Unlock()
		}
		if rerr == io.EOF {
			if total > 0 && off < total {
				return fmt.Errorf("resume short read %d/%d", off, total)
			}
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// Progress returns the contiguous bytes downloaded from offset 0, the known
// total size (-1 if unknown), whether the background download has finished
// cleanly, and whether it failed or was canceled before completion.
func (b *musicStreamBuffer) Progress() (written, total int64, done, failed bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.written, b.totalSize, b.done && b.err == nil, b.canceled || (b.done && b.err != nil)
}

// ServeProgress writes a tiny JSON payload reporting the server-side download
// progress so the player's progress bar can display the full buffered extent
// (like mygo-music's Downloaded()) even when the browser's <audio> element
// only reads a few seconds ahead.
func (b *musicStreamBuffer) ServeProgress(w http.ResponseWriter) {
	written, total, done, failed := b.Progress()
	ratio := 0.0
	if done && written > 0 {
		ratio = 1
	} else if total > 0 {
		ratio = min(1, float64(written)/float64(total))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = fmt.Fprintf(w, `{"written":%d,"total":%d,"done":%t,"failed":%t,"ratio":%.4f}`, written, total, done, failed, ratio)
}

// Close decrements this buffer's reference count; when the last owner releases
// it, any in-flight download is cancelled and temporary (non-cached) files are
// deleted once active readers finish.
func (b *musicStreamBuffer) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.refs--
	if b.refs > 0 {
		b.mu.Unlock()
		return
	}
	b.closed = true
	cancel := b.cancel
	b.cond.Broadcast()
	b.cleanupLocked()
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (b *musicStreamBuffer) cleanupLocked() {
	if !b.closed || b.readers > 0 {
		return
	}
	if b.file != nil {
		_ = b.file.Close()
		b.file = nil
	}
	if !b.cached && b.filePath != "" {
		_ = os.Remove(b.filePath)
		b.filePath = ""
	}
}

func (b *musicStreamBuffer) waitMeta(ctx context.Context) (contentType string, totalSize int64, ok bool) {
	b.Start()
	stop := context.AfterFunc(ctx, func() {
		b.mu.Lock()
		b.cond.Broadcast()
		b.mu.Unlock()
	})
	defer stop()

	b.mu.Lock()
	defer b.mu.Unlock()
	for !b.metaReady && !b.closed && !b.canceled && ctx.Err() == nil {
		b.cond.Wait()
	}
	if b.closed || ctx.Err() != nil || b.file == nil || b.canceled || (b.done && b.err != nil) {
		return "", -1, false
	}
	return b.contentType, b.totalSize, true
}

// ServeHTTP serves GET/HEAD requests (including single byte-range requests) from
// the shared download buffer. Returns false if the caller should fall back to a
// direct upstream proxy (e.g., far-ahead tail metadata probe or unsupported stream).
func (b *musicStreamBuffer) ServeHTTP(w http.ResponseWriter, r *http.Request) bool {
	ct, total, ok := b.waitMeta(r.Context())
	if !ok {
		return false
	}

	rngHeader := strings.TrimSpace(r.Header.Get("Range"))
	var start, end int64
	isRange := false
	if rngHeader != "" {
		if total <= 0 {
			return false
		}
		s, e, parsed := parseSingleByteRange(rngHeader, total)
		if !parsed {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
			http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
			return true
		}
		// If the browser probes far ahead (e.g. FLAC/MP4 tail seek table) while the
		// buffer is still near the start, let a one-off direct Range fetch answer
		// immediately so playback starts without waiting for the whole file.
		b.mu.Lock()
		farAhead := !b.done && s > b.written+directRangeJumpBytes
		b.mu.Unlock()
		if farAhead {
			return false
		}
		start, end, isRange = s, e, true
	} else {
		start = 0
		if total > 0 {
			end = total - 1
		} else {
			end = -1
		}
	}

	// Never commit a Content-Length header if the buffer was canceled/errored
	// before covering the requested range; fall back cleanly to direct proxy.
	b.mu.Lock()
	incomplete := (b.canceled || (b.done && b.err != nil)) && (end < 0 || end >= b.written)
	b.mu.Unlock()
	if incomplete {
		return false
	}

	dst := w.Header()
	dst.Set("Content-Type", ct)
	dst.Set("Accept-Ranges", "bytes")
	dst.Set("Access-Control-Allow-Origin", "*")
	dst.Set("Cache-Control", "private, max-age=3600")

	if isRange {
		dst.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		dst.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		if total > 0 {
			dst.Set("Content-Length", strconv.FormatInt(total, 10))
		}
		w.WriteHeader(http.StatusOK)
	}
	if r.Method == http.MethodHead {
		return true
	}

	b.mu.Lock()
	if b.closed || b.file == nil {
		b.mu.Unlock()
		return true
	}
	b.readers++
	f := b.file
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.readers--
		b.cleanupLocked()
		b.mu.Unlock()
	}()

	stop := context.AfterFunc(r.Context(), func() {
		b.mu.Lock()
		b.cond.Broadcast()
		b.mu.Unlock()
	})
	defer stop()

	flusher, _ := w.(http.Flusher)
	chunk := make([]byte, 64<<10)
	off := start

	for {
		if end >= 0 && off > end {
			return true
		}
		b.mu.Lock()
		for b.written <= off && !b.done && !b.closed && r.Context().Err() == nil {
			b.cond.Wait()
		}
		avail := b.written - off
		done := b.done
		streamErr := b.err
		closed := b.closed
		b.mu.Unlock()

		if closed || r.Context().Err() != nil {
			return true
		}
		if avail <= 0 {
			if done {
				if streamErr != nil {
					slog.DebugContext(r.Context(), "music stream buffer ended with error", "err", streamErr)
				}
				return true
			}
			continue
		}

		toRead := min(int64(len(chunk)), avail)
		if end >= 0 {
			toRead = min(toRead, end-off+1)
		}
		n, rerr := f.ReadAt(chunk[:toRead], off)
		if n > 0 {
			if _, werr := w.Write(chunk[:n]); werr != nil {
				return true
			}
			if flusher != nil {
				flusher.Flush()
			}
			off += int64(n)
		}
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return true
		}
	}
}

func parseSingleByteRange(header string, total int64) (start, end int64, ok bool) {
	if total <= 0 || !strings.HasPrefix(header, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(header, "bytes=")
	if strings.Contains(spec, ",") {
		return 0, 0, false
	}
	rawStart, rawEnd, found := strings.Cut(strings.TrimSpace(spec), "-")
	if !found {
		return 0, 0, false
	}
	if rawStart == "" {
		// Suffix range: bytes=-N
		suffix, err := strconv.ParseInt(rawEnd, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		if suffix >= total {
			return 0, total - 1, true
		}
		return total - suffix, total - 1, true
	}
	s, err := strconv.ParseInt(rawStart, 10, 64)
	if err != nil || s < 0 || s >= total {
		return 0, 0, false
	}
	if rawEnd == "" {
		return s, total - 1, true
	}
	e, err := strconv.ParseInt(rawEnd, 10, 64)
	if err != nil || e < s {
		return 0, 0, false
	}
	if e >= total {
		e = total - 1
	}
	return s, e, true
}

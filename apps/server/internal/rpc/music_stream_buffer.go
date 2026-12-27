package rpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
)

const (
	maxBufferedMusicStreams = 8
	maxMusicBufferBytes     = 120 << 20 // 120 MiB cap per track (protects against endless live streams)
	directRangeJumpBytes    = 4 << 20   // Fall back to a one-off Range probe when jumping >4 MiB past downloaded offset
	streamChunkSize         = 512 << 10 // 512 KiB per Range chunk: fits well inside CDN initial burst window & avoids head-of-line stalls
	streamChunkWorkers      = 6         // Concurrent Range chunk workers for tracks larger than streamChunkSize
	streamChunkRetries      = 2         // Per-chunk retry attempts on transient upstream resets
)

// musicStreamBuffer downloads an online audio track once in the background into
// a temporary file using bounded parallel Range chunks (when upstream supports
// Range) or a single sequential GET otherwise. Any number of browser Range
// requests and seeks are then served immediately at local page-cache speed
// without stalling or re-hitting rate-limited upstream CDNs.
type musicStreamBuffer struct {
	client    *http.Client
	targetURL string
	userAgent string
	headers   map[string]string

	cancel context.CancelFunc

	mu          sync.Mutex
	cond        *sync.Cond
	started     bool
	metaReady   bool
	contentType string
	totalSize   int64 // -1 if unknown
	statusCode  int
	file        *os.File
	filePath    string
	written     int64
	done        bool
	err         error
	closed      bool
	readers     int
}

func newMusicStreamBuffer(client *http.Client, targetURL, userAgent string, headers map[string]string) *musicStreamBuffer {
	b := &musicStreamBuffer{
		client:    client,
		targetURL: targetURL,
		userAgent: userAgent,
		headers:   headers,
		totalSize: -1,
	}
	b.cond = sync.NewCond(&b.mu)
	return b
}

// Start kicks off the background upstream download if not already started.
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

func (b *musicStreamBuffer) newRequest(ctx context.Context, rangeHeader string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.targetURL, nil)
	if err != nil {
		return nil, err
	}
	if b.userAgent != "" {
		req.Header.Set("User-Agent", b.userAgent)
	}
	for k, v := range b.headers {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	return req, nil
}

func (b *musicStreamBuffer) initFileLocked(ct string, totalSize int64, statusCode int) (*os.File, error) {
	if b.closed {
		return nil, errors.New("buffer closed")
	}
	tmp, err := os.CreateTemp("", "mavio-music-*.buf")
	if err != nil {
		return nil, err
	}
	if ct == "" {
		ct = "audio/mpeg"
	}
	b.file = tmp
	b.filePath = tmp.Name()
	b.contentType = ct
	b.totalSize = totalSize
	b.statusCode = statusCode
	b.metaReady = true
	b.cond.Broadcast()
	return tmp, nil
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
		b.mu.Unlock()
	}

	// Probe with a bounded first Range chunk so CDNs that pace long single-stream
	// downloads (e.g. QQ Music / NetEase FLAC) serve every chunk at full burst speed.
	req, err := b.newRequest(ctx, fmt.Sprintf("bytes=0-%d", streamChunkSize-1))
	if err != nil {
		finish(err)
		return
	}
	resp, err := b.client.Do(req)
	if err != nil {
		finish(err)
		return
	}

	// Some quirky servers reject an explicit Range when file size < requested end;
	// fall back cleanly to a plain GET.
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		_ = resp.Body.Close()
		req, err = b.newRequest(ctx, "")
		if err != nil {
			finish(err)
			return
		}
		resp, err = b.client.Do(req)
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

	ct := resp.Header.Get("Content-Type")

	// Path A: Upstream answered 206 Partial Content with a valid Content-Range.
	if resp.StatusCode == http.StatusPartialContent {
		start, end, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if ok && start == 0 && total > 0 && end >= 0 {
			if total > maxMusicBufferBytes {
				finish(errors.New("stream exceeds buffer cap"))
				return
			}
			b.mu.Lock()
			tmp, initErr := b.initFileLocked(ct, total, http.StatusOK)
			b.mu.Unlock()
			if initErr != nil {
				finish(initErr)
				return
			}
			err = b.runChunked(ctx, tmp, resp.Body, end+1, total)
			finish(err)
			return
		}
	}

	// Path B: Upstream returned 200 OK (single sequential stream).
	if resp.ContentLength > maxMusicBufferBytes {
		finish(errors.New("stream exceeds buffer cap"))
		return
	}
	b.mu.Lock()
	tmp, initErr := b.initFileLocked(ct, resp.ContentLength, resp.StatusCode)
	b.mu.Unlock()
	if initErr != nil {
		finish(initErr)
		return
	}
	finish(b.streamSequential(tmp, resp.Body))
}

func (b *musicStreamBuffer) streamSequential(f *os.File, body io.Reader) error {
	buf := make([]byte, 64<<10)
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			b.mu.Lock()
			if b.closed || b.written+int64(n) > maxMusicBufferBytes {
				b.mu.Unlock()
				return errors.New("buffer closed or cap exceeded")
			}
			off := b.written
			b.mu.Unlock()

			if _, werr := f.WriteAt(buf[:n], off); werr != nil {
				return werr
			}
			b.mu.Lock()
			b.written += int64(n)
			b.cond.Broadcast()
			b.mu.Unlock()
		}
		if rerr == io.EOF {
			b.mu.Lock()
			if b.totalSize < 0 {
				b.totalSize = b.written
			}
			b.mu.Unlock()
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

type byteSpan struct {
	start int64
	end   int64 // inclusive
}

// runChunked streams chunk 0 byte-by-byte (for minimal playback startup latency)
// while concurrently fetching the remaining 1 MiB spans with bounded workers.
func (b *musicStreamBuffer) runChunked(ctx context.Context, f *os.File, chunk0Body io.Reader, chunk0Len, total int64) error {
	// Fast path: the entire track fit inside chunk 0 (e.g. small tracks / unit tests).
	if chunk0Len >= total {
		return b.streamSequential(f, chunk0Body)
	}

	workCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	// chunkProgress maps each chunk's start offset to the highest contiguous
	// byte offset (exclusive) safely written for that chunk. Because every chunk
	// updates this live on every 64 KiB read, the head chunk streams bytes to
	// readers immediately with zero head-of-line blocking, and completed chunks
	// ahead of it advance b.written instantaneously once the gap closes.
	chunkProgress := make(map[int64]int64)
	chunk0Done := false

	advanceLocked := func() {
		if !chunk0Done {
			return
		}
		for b.written < total {
			spanStart := chunk0Len + ((b.written-chunk0Len)/streamChunkSize)*streamChunkSize
			prog, ok := chunkProgress[spanStart]
			if !ok || prog <= b.written {
				break
			}
			b.written = prog
			if b.written >= min(spanStart+streamChunkSize, total) {
				delete(chunkProgress, spanStart)
			}
		}
	}

	onChunkProgress := func(spanStart, newEnd int64) {
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return
		}
		if newEnd > chunkProgress[spanStart] {
			chunkProgress[spanStart] = newEnd
			prevWritten := b.written
			advanceLocked()
			if b.written > prevWritten {
				b.cond.Broadcast()
			}
		}
		b.mu.Unlock()
	}

	jobs := make(chan byteSpan)
	var workerErrMu sync.Mutex
	var workerErr error
	setWorkerErr := func(err error) {
		workerErrMu.Lock()
		if workerErr == nil {
			workerErr = err
			cancelWorkers()
		}
		workerErrMu.Unlock()
	}

	var wg sync.WaitGroup
	for range streamChunkWorkers {
		wg.Go(func() {
			for span := range jobs {
				if workCtx.Err() != nil {
					return
				}
				if err := b.fetchSpanWithRetry(workCtx, f, span, onChunkProgress); err != nil {
					setWorkerErr(err)
					return
				}
				onChunkProgress(span.start, span.end+1)
			}
		})
	}

	// Producer goroutine feeds sequential 1 MiB spans starting right after chunk 0.
	go func() {
		defer close(jobs)
		for off := chunk0Len; off < total; off += streamChunkSize {
			end := min(off+streamChunkSize-1, total-1)
			select {
			case jobs <- byteSpan{start: off, end: end}:
			case <-workCtx.Done():
				return
			}
		}
	}()

	// Stream chunk 0 directly into offset 0..chunk0Len-1 while workers run in parallel.
	buf := make([]byte, 64<<10)
	var off int64
	for {
		n, rerr := chunk0Body.Read(buf)
		if n > 0 {
			b.mu.Lock()
			if b.closed {
				b.mu.Unlock()
				cancelWorkers()
				wg.Wait()
				return errors.New("buffer closed")
			}
			b.mu.Unlock()
			if _, werr := f.WriteAt(buf[:n], off); werr != nil {
				cancelWorkers()
				wg.Wait()
				return werr
			}
			off += int64(n)
			b.mu.Lock()
			if off > b.written {
				b.written = off
			}
			b.cond.Broadcast()
			b.mu.Unlock()
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cancelWorkers()
			wg.Wait()
			return rerr
		}
	}
	if off < chunk0Len {
		// Chunk 0 truncated early: fill its remainder before unlocking workers' cursor.
		if err := b.fetchSpanWithRetry(workCtx, f, byteSpan{start: off, end: chunk0Len - 1}, nil); err != nil {
			cancelWorkers()
			wg.Wait()
			return err
		}
		off = chunk0Len
	}

	b.mu.Lock()
	if off > b.written {
		b.written = off
	}
	chunk0Done = true
	advanceLocked()
	b.cond.Broadcast()
	b.mu.Unlock()

	wg.Wait()

	workerErrMu.Lock()
	err := workerErr
	workerErrMu.Unlock()
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

func (b *musicStreamBuffer) fetchSpanWithRetry(ctx context.Context, f *os.File, span byteSpan, onProgress func(spanStart, newEnd int64)) error {
	var lastErr error
	for attempt := 0; attempt <= streamChunkRetries; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := b.fetchSpan(ctx, f, span, onProgress)
		if err == nil {
			return nil
		}
		lastErr = err
	}
	return lastErr
}

func (b *musicStreamBuffer) fetchSpan(ctx context.Context, f *os.File, span byteSpan, onProgress func(spanStart, newEnd int64)) error {
	req, err := b.newRequest(ctx, fmt.Sprintf("bytes=%d-%d", span.start, span.end))
	if err != nil {
		return err
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("chunk [%d-%d]: unexpected status %d", span.start, span.end, resp.StatusCode)
	}
	wantLen := span.end - span.start + 1
	buf := make([]byte, 64<<10)
	var copied int64
	for copied < wantLen {
		toRead := min(int64(len(buf)), wantLen-copied)
		n, rerr := resp.Body.Read(buf[:toRead])
		if n > 0 {
			b.mu.Lock()
			closed := b.closed
			b.mu.Unlock()
			if closed {
				return errors.New("buffer closed")
			}
			if _, werr := f.WriteAt(buf[:n], span.start+copied); werr != nil {
				return werr
			}
			copied += int64(n)
			if onProgress != nil {
				onProgress(span.start, span.start+copied)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if copied < wantLen {
		return fmt.Errorf("chunk [%d-%d]: short read %d/%d", span.start, span.end, copied, wantLen)
	}
	return nil
}

// Progress returns the contiguous bytes downloaded from offset 0, the known
// total size (-1 if unknown), and whether the background download has finished.
func (b *musicStreamBuffer) Progress() (written, total int64, done bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.written, b.totalSize, b.done
}

// ServeProgress writes a tiny JSON payload reporting the server-side download
// progress so the player's progress bar can display the full buffered extent
// (like mygo-music's Downloaded()) even when the browser's <audio> element
// only reads a few seconds ahead.
func (b *musicStreamBuffer) ServeProgress(w http.ResponseWriter) {
	written, total, done := b.Progress()
	ratio := 0.0
	if done && written > 0 {
		ratio = 1
	} else if total > 0 {
		ratio = min(1, float64(written)/float64(total))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = fmt.Fprintf(w, `{"written":%d,"total":%d,"done":%t,"ratio":%.4f}`, written, total, done, ratio)
}

// Close cancels any in-flight download and schedules temp file removal once active readers finish.
func (b *musicStreamBuffer) Close() {
	b.mu.Lock()
	if b.closed {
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
	if b.filePath != "" {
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
	for !b.metaReady && !b.closed && ctx.Err() == nil {
		b.cond.Wait()
	}
	if b.closed || ctx.Err() != nil || b.file == nil || (b.done && b.err != nil && b.written == 0) {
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

func parseContentRange(header string) (start, end, total int64, ok bool) {
	header = strings.TrimSpace(header)
	if !strings.HasPrefix(header, "bytes ") {
		return 0, 0, -1, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(header, "bytes "))
	rng, rawTotal, found := strings.Cut(spec, "/")
	if !found || rawTotal == "*" {
		return 0, 0, -1, false
	}
	tot, err := strconv.ParseInt(strings.TrimSpace(rawTotal), 10, 64)
	if err != nil || tot <= 0 {
		return 0, 0, -1, false
	}
	rawStart, rawEnd, found := strings.Cut(strings.TrimSpace(rng), "-")
	if !found {
		return 0, 0, -1, false
	}
	s, err := strconv.ParseInt(rawStart, 10, 64)
	if err != nil || s < 0 {
		return 0, 0, -1, false
	}
	e, err := strconv.ParseInt(rawEnd, 10, 64)
	if err != nil || e < s || e >= tot {
		return 0, 0, -1, false
	}
	return s, e, tot, true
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

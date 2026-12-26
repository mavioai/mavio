package rclone

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// origin is an object --rc-serve serves: ranges, its ETag and If-Match.
type origin struct {
	mu     sync.Mutex
	data   []byte
	etag   string
	fail   int // status of every response, when set
	reqs   int
	served int64
}

func (o *origin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	data, etag, fail := o.data, o.etag, o.fail
	o.reqs++
	o.mu.Unlock()
	if fail != 0 {
		w.Header().Set("Retry-After", "1")
		http.Error(w, http.StatusText(fail), fail)
		return
	}
	w.Header().Set("ETag", etag)
	http.ServeContent(&countWriter{ResponseWriter: w, o: o}, r, "", time.Time{}, bytes.NewReader(data))
}

func (o *origin) stats() (reqs int, served int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.reqs, o.served
}

// countWriter counts the bytes served before writing them, so that the
// count is whole once the client has read them all.
type countWriter struct {
	http.ResponseWriter
	o *origin
}

func (w *countWriter) Write(p []byte) (int, error) {
	w.o.add(int64(len(p)))
	n, err := w.ResponseWriter.Write(p)
	w.o.add(int64(n - len(p)))
	return n, err
}

func (o *origin) add(n int64) {
	o.mu.Lock()
	o.served += n
	o.mu.Unlock()
}

// newOrigin serves size random bytes; the cache returned reads them.
func newOrigin(t *testing.T, size int, dir string, max int64) (*origin, *BlockCache, string) {
	t.Helper()
	data := make([]byte, size)
	r := rand.NewChaCha8([32]byte{1})
	_, _ = r.Read(data)
	o := &origin{data: data, etag: `"v1"`}
	srv := httptest.NewServer(o)
	t.Cleanup(srv.Close)
	return o, newTestCache(t, srv.URL, dir, max), srv.URL + "/obj"
}

// noDiskSpace leaves the space of the test's disk unknown, so that a full
// disk does not trim the cache.
func noDiskSpace(string) (free, total int64, ok bool) { return 0, 0, false }

func newTestCache(t *testing.T, base, dir string, max int64) *BlockCache {
	t.Helper()
	c, err := NewClient(Endpoint{URL: base}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bc, err := newBlockCache(c, BlockCacheOptions{Dir: dir, MaxSize: max}, noDiskSpace)
	if err != nil {
		t.Fatalf("NewBlockCache() error = %v", err)
	}
	bc.backoff = func(error, int) time.Duration { return time.Millisecond }
	t.Cleanup(func() { _ = bc.Close() })
	return bc
}

// idle waits for the downloaders of it to end.
func idle(t *testing.T, it *blockItem) {
	t.Helper()
	for range 5000 {
		it.mu.Lock()
		refs := it.refs
		it.mu.Unlock()
		if refs == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("item %s still in use", it.name)
}

func TestBlockCacheReads(t *testing.T) {
	const size = 40<<20 + 12345
	dir := t.TempDir()
	o, bc, u := newOrigin(t, size, dir, 1<<30)
	ctx := t.Context()

	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	f := &cachedFile{ctx: ctx, it: it, info: fileInfo{item{Name: "a.mkv", Size: size}}, ahead: anyAhead}
	got, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(got, o.data) {
		t.Fatalf("ReadAll() = %d bytes, %v; want = the %d bytes served", len(got), err, size)
	}
	if reqs, served := o.stats(); served != size {
		t.Errorf("served = %d bytes in %d requests, want = %d", served, reqs, size)
	}
	_ = f.Close()
	idle(t, it)
	_ = bc.Close()

	// The cache survives a restart: nothing is read again.
	bc2 := newTestCache(t, strings.TrimSuffix(u, "/obj"), dir, 1<<30)
	it, err = bc2.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	reqs, _ := o.stats()
	p := make([]byte, 1000)
	if n, err := it.ReadAt(ctx, nil, p, size-500, 0); n != 500 || !errors.Is(err, io.EOF) || !bytes.Equal(p[:n], o.data[size-500:]) {
		t.Errorf("ReadAt(tail) = %d, %v; want = 500, EOF and the tail", n, err)
	}
	if n, err := it.ReadAt(ctx, nil, p, 7<<20, 0); n != len(p) || err != nil || !bytes.Equal(p, o.data[7<<20:7<<20+1000]) {
		t.Errorf("ReadAt() = %d, %v; want = %d, nil", n, err, len(p))
	}
	if again, _ := o.stats(); again != reqs {
		t.Errorf("requests after the restart = %d, want = 0", again-reqs)
	}
	it.release()
}

func TestBlockCacheSmallReads(t *testing.T) {
	const size = 64 << 20
	o, bc, u := newOrigin(t, size, t.TempDir(), 1<<30)
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	defer it.release()
	p := make([]byte, 4096)
	for _, off := range []int64{size - 4096, 30 << 20, 30<<20 + 100<<10} {
		if n, err := it.ReadAt(t.Context(), nil, p, off, 0); n != len(p) || err != nil || !bytes.Equal(p, o.data[off:off+4096]) {
			t.Errorf("ReadAt(%d) = %d, %v; want = %d, nil", off, n, err, len(p))
		}
	}
	// Reads fetch their bytes rounded up, and the read after the second
	// finds them: two requests of a megabyte at most.
	if reqs, served := o.stats(); reqs != 2 || served > 2<<20 {
		t.Errorf("served = %d bytes in %d requests, want = at most 2 MiB in 2", served, reqs)
	}
}

// A reader reading on slower than the cache fetches, as a player does,
// has what it reads ahead fetched again once half of it is left: in
// requests of half the read-ahead, not of the little each read moves on.
func TestBlockCacheReadAheadRefills(t *testing.T) {
	const size, ahead = 40 << 20, 8 << 20
	o, bc, u := newOrigin(t, size, t.TempDir(), 1<<30)
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	defer it.release()
	caughtUp := func() {
		for range 5000 {
			it.mu.Lock()
			busy := slices.ContainsFunc(it.dls, func(d *downloader) bool { return d.pos < min(d.target, it.size) })
			it.mu.Unlock()
			if !busy {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("downloaders did not reach their targets")
	}
	p := make([]byte, 64<<10)
	for off := int64(0); off < size; off += int64(len(p)) {
		if n, err := it.ReadAt(t.Context(), nil, p, off, ahead); n != len(p) || err != nil || !bytes.Equal(p, o.data[off:off+int64(n)]) {
			t.Fatalf("ReadAt(%d) = %d, %v; want = %d, nil", off, n, err, len(p))
		}
		caughtUp()
	}
	if reqs, served := o.stats(); served != size || reqs > size/(ahead/2)+2 {
		t.Errorf("served = %d bytes in %d requests, want = %d in at most %d", served, reqs, size, size/(ahead/2)+2)
	}
}

func TestBlockCacheChanged(t *testing.T) {
	const size = 8 << 20
	o, bc, u := newOrigin(t, size, t.TempDir(), 1<<30)
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	defer it.release()
	p := make([]byte, 1000)
	if _, err := it.ReadAt(t.Context(), nil, p, 0, 0); err != nil {
		t.Fatalf("ReadAt() error = %v", err)
	}
	o.mu.Lock()
	o.etag = `"v2"`
	o.mu.Unlock()
	if _, err := it.ReadAt(t.Context(), nil, p, 4<<20, 0); !errors.Is(err, ErrChanged) {
		t.Errorf("ReadAt() after a change error = %v, want = %v", err, ErrChanged)
	}
	if _, err := it.ReadAt(t.Context(), nil, p, 0, 0); !errors.Is(err, ErrChanged) {
		t.Errorf("ReadAt() of present bytes after a change error = %v, want = %v", err, ErrChanged)
	}
}

func TestBlockCacheFailures(t *testing.T) {
	// A file not found or refused fails the reads at once, and the reads
	// after it for refuseHold without a request; other failures after
	// maxErrors.
	for _, tc := range []struct {
		status, wantReqs int
	}{
		{http.StatusServiceUnavailable, maxErrors},
		{http.StatusNotFound, 1},
		{http.StatusForbidden, 1},
	} {
		const size = 1 << 20
		o, bc, u := newOrigin(t, size, t.TempDir(), 1<<30)
		o.fail = tc.status
		it, err := bc.open("k", u, size, false)
		if err != nil {
			t.Fatal(err)
		}
		var waits []time.Duration
		var mu sync.Mutex
		bc.backoff = func(err error, n int) time.Duration {
			mu.Lock()
			waits = append(waits, backoff(err, n))
			mu.Unlock()
			return time.Millisecond
		}
		var e *Error
		if _, err := it.ReadAt(t.Context(), nil, make([]byte, 10), 0, 0); !errors.As(err, &e) || e.Status != tc.status {
			t.Fatalf("%d: ReadAt() error = %v, want = the %d", tc.status, err, tc.status)
		}
		if reqs, _ := o.stats(); reqs != tc.wantReqs {
			t.Errorf("%d: requests = %d, want = %d", tc.status, reqs, tc.wantReqs)
		}
		mu.Lock()
		if tc.wantReqs > 1 && (len(waits) == 0 || waits[0] != time.Second) {
			t.Errorf("%d: waits = %v, want = the Retry-After of 1s", tc.status, waits)
		}
		mu.Unlock()
		now := time.Now()
		bc.now = func() time.Time { return now }
		_, err = it.ReadAt(t.Context(), nil, make([]byte, 10), size/2, 0)
		if reqs, _ := o.stats(); tc.wantReqs == 1 && (reqs != 1 || !errors.As(err, &e) || e.Status != tc.status) {
			t.Errorf("%d: read again: requests = %d, err = %v, want = 1 and the %d", tc.status, reqs, err, tc.status)
		}
		now = now.Add(refuseHold)
		o.mu.Lock()
		o.fail = 0
		o.mu.Unlock()
		if _, err := it.ReadAt(t.Context(), nil, make([]byte, 10), 0, 0); err != nil {
			t.Errorf("%d: ReadAt() after %v error = %v", tc.status, refuseHold, err)
		}
		it.release()
	}
}

func TestBlockCacheStalls(t *testing.T) {
	// A request the rcd stops answering fails after the stall time,
	// before its answer or before its bytes, and the reads
	// waiting for it fail after maxErrors such requests.
	const size = 1 << 20
	for _, tc := range []struct {
		name string
		sent int // bytes sent before the rcd stops; -1 for no headers
	}{
		{"no answer", -1},
		{"no bytes", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			reqs := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				reqs++
				mu.Unlock()
				if tc.sent >= 0 {
					w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", size-1, size))
					w.WriteHeader(http.StatusPartialContent)
					_, _ = w.Write(make([]byte, tc.sent))
					w.(http.Flusher).Flush()
				}
				<-r.Context().Done()
			}))
			t.Cleanup(srv.Close)
			bc := newTestCache(t, srv.URL, t.TempDir(), 1<<30)
			bc.stall = 20 * time.Millisecond
			it, err := bc.open("k", srv.URL+"/obj", size, false)
			if err != nil {
				t.Fatal(err)
			}
			defer it.release()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if _, err := it.ReadAt(ctx, nil, make([]byte, 10), size/2, 0); !errors.Is(err, errStalled) {
				t.Fatalf("ReadAt() error = %v, want = %v", err, errStalled)
			}
			mu.Lock()
			defer mu.Unlock()
			if reqs != maxErrors {
				t.Errorf("requests = %d, want = %d", reqs, maxErrors)
			}
		})
	}
}

func TestBlockCacheEviction(t *testing.T) {
	const size = 2 << 20
	_, bc, u := newOrigin(t, size, t.TempDir(), 3<<20)
	read := func(key string) *blockItem {
		t.Helper()
		it, err := bc.open(key, u, size, false)
		if err != nil {
			t.Fatal(err)
		}
		p := make([]byte, size)
		if n, err := it.ReadAt(t.Context(), nil, p, 0, 0); n != size || err != nil {
			t.Fatalf("ReadAt() = %d, %v", n, err)
		}
		return it
	}
	a := read("a")
	a.release()
	idle(t, a)
	b := read("b")
	// a, not in use, made room for b; b, in use, stays while c is read.
	bc.mu.Lock()
	_, hasA := bc.items[a.name]
	bc.mu.Unlock()
	if hasA {
		t.Errorf("item a kept, want it evicted for b")
	}
	c := read("c")
	bc.mu.Lock()
	_, hasB := bc.items[b.name]
	bc.mu.Unlock()
	if !hasB {
		t.Errorf("item b evicted while in use")
	}
	b.release()
	c.release()
	idle(t, b)
	idle(t, c)
	bc.mu.Lock()
	used := bc.used
	bc.mu.Unlock()
	if used > 3<<20 {
		t.Errorf("used = %d, want <= %d", used, 3<<20)
	}
}

func TestBlockCacheEvictsBehindReaders(t *testing.T) {
	const (
		size = 96 << 20
		max  = 48 << 20
	)
	o, bc, u := newOrigin(t, size, t.TempDir(), max)
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	f := &cachedFile{ctx: t.Context(), it: it, cur: it.attach(0), info: fileInfo{item{Name: "a.mkv", Size: size}}}
	defer f.Close()
	got, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(got, o.data) {
		t.Fatalf("ReadAll() = %d bytes, %v; want = the %d bytes served", len(got), err, size)
	}
	bc.mu.Lock()
	used, noPunch := bc.used, bc.noPunch
	bc.mu.Unlock()
	if noPunch {
		t.Skip("the disk of the test's folder frees no ranges of files")
	}
	if used > max {
		t.Errorf("used = %d, want <= %d", used, max)
	}
	it.mu.Lock()
	head := it.have.present(0, keepHead)
	behind := it.have.present(size-keepBehind, size)
	evicted := !it.have.present(keepHead, keepHead+evictUnit)
	durable := slices.Clone(it.durable)
	it.mu.Unlock()
	if !head || !behind || !evicted {
		t.Errorf("present: head %v, the last %d bytes %v, evicted after the head %v; want = true, true, true", head, keepBehind, behind, evicted)
	}
	// The saved ranges record no evicted data.
	if durable.present(keepHead, keepHead+evictUnit) {
		t.Errorf("saved ranges = %v, want = without the evicted bytes", durable)
	}
	if n, ok := diskUsage(it.dataPath()); ok && n > max+evictUnit {
		t.Errorf("disk usage = %d, want <= %d", n, max+evictUnit)
	}
	// Evicted bytes are fetched again.
	p := make([]byte, 4096)
	if n, err := f.ReadAt(p, 5<<20); n != len(p) || err != nil || !bytes.Equal(p, o.data[5<<20:5<<20+4096]) {
		t.Errorf("ReadAt(evicted) = %d, %v; want = %d, nil and the bytes served", n, err, len(p))
	}
}

func TestCachedFilePrefetch(t *testing.T) {
	const size = 8 << 20
	o, bc, u := newOrigin(t, size, t.TempDir(), 1<<30)
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	f := &cachedFile{ctx: t.Context(), it: it, cur: it.attach(0), info: fileInfo{item{Name: "a.mkv", Size: size}}}
	defer f.Close()
	f.Prefetch(2<<20, 4<<20)
	present := false
	for range 5000 {
		it.mu.Lock()
		present = it.have.present(2<<20, 4<<20)
		pos := f.cur.pos
		it.mu.Unlock()
		if pos != 2<<20 {
			t.Fatalf("reader at %d, want = %d", pos, 2<<20)
		}
		if present {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !present {
		t.Fatal("prefetched bytes never arrived")
	}
	if _, served := o.stats(); served > 2<<20 {
		t.Errorf("served = %d bytes, want <= %d", served, 2<<20)
	}
}

func TestRangesRemove(t *testing.T) {
	r := ranges{{0, 10}, {20, 30}, {40, 50}}
	if n := r.remove(5, 45); n != 5+10+5 {
		t.Errorf("remove() = %d, want = %d", n, 20)
	}
	if want := (ranges{{0, 5}, {45, 50}}); !slices.Equal(r, want) {
		t.Errorf("ranges = %v, want = %v", r, want)
	}
}

func TestBlockCacheDownloaders(t *testing.T) {
	const size = 128 << 20
	_, bc, u := newOrigin(t, size, t.TempDir(), 1<<30)
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	defer it.release()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := make([]byte, 10)
	for _, off := range []int64{0, 50 << 20, 100 << 20} {
		if _, err := it.ReadAt(ctx, nil, p, off, 64<<20); err != nil {
			t.Fatalf("ReadAt(%d) error = %v", off, err)
		}
		it.mu.Lock()
		n := len(it.dls)
		it.mu.Unlock()
		if n > maxDownloaders {
			t.Errorf("downloaders = %d, want <= %d", n, maxDownloaders)
		}
	}
}

// inflight counts a client's requests from their start until their body
// closes, and the most at once.
type inflight struct {
	mu        sync.Mutex
	now, most int
}

func (f *inflight) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.now++
	f.most = max(f.most, f.now)
	f.mu.Unlock()
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		f.done()
		return nil, err
	}
	resp.Body = &countedBody{ReadCloser: resp.Body, f: f}
	return resp, nil
}

func (f *inflight) done() {
	f.mu.Lock()
	f.now--
	f.mu.Unlock()
}

type countedBody struct {
	io.ReadCloser
	f    *inflight
	once sync.Once
}

func (b *countedBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.f.done)
	return err
}

func TestBlockCacheRequestsPerFile(t *testing.T) {
	// A downloader started in place of another lets its request end
	// first, so that a file never has more than maxDownloaders requests
	// at once: storage allowing that many streams of a file refuses
	// another, or closes one still being read.
	const size = 256 << 20
	_, _, u := newOrigin(t, size, t.TempDir(), 1<<30)
	f := &inflight{}
	c, err := NewClient(Endpoint{URL: strings.TrimSuffix(u, "/obj")}, f)
	if err != nil {
		t.Fatal(err)
	}
	bc, err := newBlockCache(c, BlockCacheOptions{Dir: t.TempDir(), MaxSize: 1 << 30}, noDiskSpace)
	if err != nil {
		t.Fatal(err)
	}
	bc.backoff = func(error, int) time.Duration { return time.Millisecond }
	t.Cleanup(func() { _ = bc.Close() })
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	defer it.release()
	p := make([]byte, 10)
	for range 3 {
		for _, off := range []int64{0, 60 << 20, 120 << 20, 180 << 20, 30 << 20, 90 << 20, 150 << 20, 210 << 20} {
			if _, err := it.ReadAt(t.Context(), nil, p, off, 64<<20); err != nil {
				t.Fatalf("ReadAt(%d) error = %v", off, err)
			}
		}
	}
	quiet(t, it)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.most > maxDownloaders {
		t.Errorf("requests at once = %d, want <= %d", f.most, maxDownloaders)
	}
}

func TestAheadOf(t *testing.T) {
	for _, tt := range []struct {
		name   string
		intent core.ReadIntent
		want   int64
	}{
		{"any", core.ReadIntent{}, anyAhead},
		{"probe", core.ReadIntent{Kind: core.ReadProbe}, 0},
		{"background", core.ReadIntent{Kind: core.ReadBackground}, backgroundAhead},
		{"playback", core.ReadIntent{Kind: core.ReadPlayback, Bitrate: 8_000_000}, 30_000_000},
		{"playback, high bitrate", core.ReadIntent{Kind: core.ReadPlayback, Bitrate: 200_000_000}, maxPlaybackAhead},
		{"playback, bitrate unknown", core.ReadIntent{Kind: core.ReadPlayback}, unknownPlaybackAhead},
	} {
		if got := aheadOf(tt.intent); got != tt.want {
			t.Errorf("%s: aheadOf() = %d, want = %d", tt.name, got, tt.want)
		}
	}
}

func TestBlockCacheStreams(t *testing.T) {
	// A reader reading a file through has it fetched in requests that
	// grow to chunkMax, not in one request for each window it reads
	// ahead.
	const size = 200 << 20
	o, bc, u := newOrigin(t, size, t.TempDir(), 1<<30)
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	defer it.release()
	p := make([]byte, 1<<20)
	for off := int64(0); off < size; off += int64(len(p)) {
		if n, err := it.ReadAt(t.Context(), nil, p, off, backgroundAhead); n != len(p) || err != nil || !bytes.Equal(p, o.data[off:off+int64(n)]) {
			t.Fatalf("ReadAt(%d) = %d, %v; want = %d, nil", off, n, err, len(p))
		}
	}
	quiet(t, it)
	// 16 + 32 + 64 + 128 MiB
	if reqs, served := o.stats(); served != size || reqs > 4 {
		t.Errorf("served = %d bytes in %d requests, want = %d in at most 4", served, reqs, size)
	}
}

func TestBlockCacheStreamPauses(t *testing.T) {
	// A streaming downloader reads no further than lead past what its
	// reader asked for, and ends once the reader goes away.
	const size = 200 << 20
	o, bc, u := newOrigin(t, size, t.TempDir(), 1<<30)
	it, err := bc.open("k", u, size, false)
	if err != nil {
		t.Fatal(err)
	}
	defer it.release()
	p := make([]byte, 1<<20)
	const read = 40 << 20
	for off := int64(0); off < read; off += int64(len(p)) {
		if _, err := it.ReadAt(t.Context(), nil, p, off, backgroundAhead); err != nil {
			t.Fatalf("ReadAt(%d) error = %v", off, err)
		}
	}
	quiet(t, it)
	limit := int64(read + backgroundAhead + lead + 2*blockWrite)
	if _, served := o.stats(); served > limit {
		t.Errorf("served = %d bytes, want at most %d", served, limit)
	}
}

func TestBlockCacheFirstWriteWakesEarly(t *testing.T) {
	// A small cold read (e.g., container header or MKV Cues) must wake as
	// soon as firstWrite (64 KiB) arrives instead of waiting for blockWrite
	// (1 MiB) to finish downloading.
	const size = 2 << 20
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i)
	}
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", blockWrite-1, size))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", blockWrite))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[:firstWrite])
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write(data[firstWrite:blockWrite])
	}))
	defer srv.Close()

	bc := newTestCache(t, srv.URL, t.TempDir(), 1<<30)
	it, err := bc.open("early", srv.URL+"/obj", size, false)
	if err != nil {
		t.Fatal(err)
	}
	defer it.release()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got := make([]byte, firstWrite)
	if _, err := it.ReadAt(ctx, nil, got, 0, 0); err != nil {
		close(release)
		t.Fatalf("ReadAt(firstWrite) blocked waiting for full blockWrite: %v", err)
	}
	close(release)
	if !bytes.Equal(got, data[:firstWrite]) {
		t.Fatal("ReadAt(firstWrite) returned wrong bytes")
	}
}

// quiet waits for the downloaders of it to end.
func quiet(t *testing.T, it *blockItem) {
	t.Helper()
	for range 10000 {
		it.mu.Lock()
		n := len(it.dls)
		it.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("item %s still downloading", it.name)
}

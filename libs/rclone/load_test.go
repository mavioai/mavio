package rclone

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// fileOrigin serves a file as --rc-serve would, at rate bytes a second
// per request, counting its requests and the most open at once.
type fileOrigin struct {
	path string
	rate int64
	fail int // status of the requests after the first bytes, when set

	mu      sync.Mutex
	reqs    int
	open    int
	maxOpen int
	served  int64
	log     []string
	start   time.Time
}

func (o *fileOrigin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	if o.fail != 0 && o.served > 0 {
		o.reqs++
		o.log = append(o.log, fmt.Sprintf("%6.1fs #%d refused %s", time.Since(o.start).Seconds(), o.reqs, r.Header.Get("Range")))
		o.mu.Unlock()
		http.Error(w, `{"status":403,"message":"115 pmt 3-2"}`, o.fail)
		return
	}
	o.reqs++
	o.open++
	o.maxOpen = max(o.maxOpen, o.open)
	n := o.reqs
	o.log = append(o.log, fmt.Sprintf("%6.1fs #%d open=%d %s", time.Since(o.start).Seconds(), n, o.open, r.Header.Get("Range")))
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		o.open--
		o.mu.Unlock()
	}()
	f, err := os.Open(o.path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer f.Close()
	w.Header().Set("ETag", `"v1"`)
	http.ServeContent(&rateWriter{ResponseWriter: w, o: o}, r, "", time.Time{}, f)
}

type rateWriter struct {
	http.ResponseWriter
	o *fileOrigin
}

func (w *rateWriter) Write(p []byte) (int, error) {
	const step = 256 << 10
	written := 0
	for len(p) > 0 {
		k := min(len(p), step)
		t := time.Now()
		n, err := w.ResponseWriter.Write(p[:k])
		written += n
		w.o.mu.Lock()
		w.o.served += int64(n)
		w.o.mu.Unlock()
		if err != nil {
			return written, err
		}
		p = p[k:]
		if d := time.Duration(int64(k) * int64(time.Second) / w.o.rate); d > time.Since(t) {
			time.Sleep(d - time.Since(t))
		}
	}
	return written, nil
}

// TestTranscriptionLoad reads a video as a transcription does, two
// segments of ten minutes at once through ffmpeg, and reports the
// requests the remote gets. MAVIO_LOAD_VIDEO names the video and
// MAVIO_LOAD_FFMPEG ffmpeg; MAVIO_LOAD_RATE sets the bytes a second each
// request is served at, 40 MiB by default, MAVIO_LOAD_REFUSE has the
// requests after the first bytes refused as 115 refuses a file, and
// MAVIO_LOAD_LOG logs every request.
func TestTranscriptionLoad(t *testing.T) {
	video, ffmpeg := os.Getenv("MAVIO_LOAD_VIDEO"), os.Getenv("MAVIO_LOAD_FFMPEG")
	if video == "" || ffmpeg == "" {
		t.Skip("MAVIO_LOAD_VIDEO and MAVIO_LOAD_FFMPEG are not set")
	}
	st, err := os.Stat(video)
	if err != nil {
		t.Fatal(err)
	}
	rate := int64(40 << 20)
	if s := os.Getenv("MAVIO_LOAD_RATE"); s != "" {
		_, _ = fmt.Sscan(s, &rate)
	}
	o := &fileOrigin{path: video, rate: rate, start: time.Now()}
	if os.Getenv("MAVIO_LOAD_REFUSE") != "" {
		o.fail = http.StatusForbidden
	}
	srv := http.Server{Handler: o}
	ln := listenLocal(t)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	base := "http://" + ln.Addr().String()
	bc := newTestCache(t, base, t.TempDir(), 64<<30)
	proxy := NewProxy(bc.c, nil)
	if err := proxy.Listen(); err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	m := Media{
		FsName: "remote", Remote: "film.mp4", Intent: core.ReadIntent{Kind: core.ReadBackground},
		blocks: bc, key: "film", size: st.Size(),
	}
	u, err := proxy.URL(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	dur := durationOf(t, ffmpeg, video)
	const segment = 600
	run := func(start int) error {
		args := []string{"-v", "error", "-nostdin"}
		if start > 0 {
			args = append(args, "-ss", fmt.Sprint(start))
		}
		args = append(args, "-i", u, "-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "1", "-ar", "16000",
			"-af", "aresample=async=1:first_pts=0", "-t", fmt.Sprint(segment), "-c:a", "pcm_s16le", "-f", "s16le", "-y", os.DevNull)
		out, err := exec.CommandContext(t.Context(), ffmpeg, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("segment at %d: %w: %s", start, err, out)
		}
		return nil
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	errs := make(chan error, dur/segment+1)
	for start := 0; start < dur; start += segment {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			errs <- run(start)
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && o.fail == 0 {
			t.Fatal(err)
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	t.Logf("%s: %d bytes, %d s", video, st.Size(), dur)
	t.Logf("requests = %d, most open at once = %d, served = %d bytes (%.2f of the file), %.0f s",
		o.reqs, o.maxOpen, o.served, float64(o.served)/float64(st.Size()), time.Since(o.start).Seconds())
	if os.Getenv("MAVIO_LOAD_LOG") != "" {
		sort.Strings(o.log)
		t.Log("\n" + strings.Join(o.log, "\n"))
	}
}

func durationOf(t *testing.T, ffmpeg, video string) int {
	t.Helper()
	out, _ := exec.Command(ffmpeg, "-i", video).CombinedOutput()
	s := string(out)
	i := strings.Index(s, "Duration: ")
	if i < 0 {
		t.Fatalf("no duration: %s", s)
	}
	var h, m, sec int
	if _, err := fmt.Sscanf(s[i+len("Duration: "):], "%d:%d:%d", &h, &m, &sec); err != nil {
		t.Fatal(err)
	}
	return h*3600 + m*60 + sec
}

func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// replay is a recorded answer of Douban's APIs with the request it
// answered: "METHOD path", and for searches "?q=" and the query.
type replay struct {
	Request  string          `json:"request"`
	Status   int             `json:"status"`
	Response json.RawMessage `json:"response"`
}

// received is a request the fake received.
type received struct {
	method, path string
	query        url.Values
	userAgent    string
	body         string
}

// fakeDouban serves the answers of testdata/replay, Frodo's under
// /api/v2 and the public API's under /v2, refusing Frodo requests that
// are not signed as the app signs them.
type fakeDouban struct {
	mu       sync.Mutex
	answers  map[string]replay
	requests []received
}

func newFakeDouban(t *testing.T) *fakeDouban {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "replay", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("replays: %v", err)
	}
	f := &fakeDouban{answers: map[string]replay{}}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var r replay
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		f.answers[r.Request] = r
	}
	return f
}

// set answers a request with a status and body.
func (f *fakeDouban) set(request string, status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[request] = replay{Request: request, Status: status, Response: json.RawMessage(body)}
}

func (f *fakeDouban) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	q := r.URL.Query()
	f.mu.Lock()
	f.requests = append(f.requests, received{r.Method, r.URL.Path, q, r.UserAgent(), string(body)})
	key := r.Method + " " + r.URL.Path
	answer, ok := f.answers[key+"?q="+q.Get("q")]
	if !ok {
		answer, ok = f.answers[key]
	}
	f.mu.Unlock()
	if strings.HasPrefix(r.URL.Path, "/api/v2/") &&
		(q.Get("apiKey") != frodoKey || q.Get("os_rom") != "android" || q.Get("_sig") != sign(r.Method, r.URL.Path, q.Get("_ts"))) {
		http.Error(w, `{"msg":"invalid_request_signature","code":996}`, http.StatusBadRequest)
		return
	}
	if !ok {
		http.Error(w, `{"msg":"not_found","code":1001}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(cmpStatus(answer.Status))
	_, _ = w.Write(answer.Response)
}

func cmpStatus(s int) int {
	if s == 0 {
		return http.StatusOK
	}
	return s
}

// count is how many requests the fake received for "METHOD path".
func (f *fakeDouban) count(request string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if r.method+" "+r.path == request {
			n++
		}
	}
	return n
}

func (f *fakeDouban) all() []received {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]received(nil), f.requests...)
}

// fakeClock is a clock tests move.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// testNow is 2026-12-03 in China, still 2026-12-02 in UTC.
var testNow = time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)

// newTestPlugin returns a plugin calling a fake of Douban's APIs, at a
// clock the test moves.
func newTestPlugin(t *testing.T) (*plugin, *fakeDouban, *fakeClock) {
	t.Helper()
	f := newFakeDouban(t)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	clock := &fakeClock{t: testNow}
	fr := newFrodo(srv.Client, clock.now)
	fr.baseURL = srv.URL + "/api/v2"
	fr.apiURL = srv.URL + "/v2"
	fr.pick = func(int) int { return 1 }
	return &plugin{frodo: fr}, f, clock
}

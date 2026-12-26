package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
)

// TestSign compares signatures with those MoviePilot's DoubanApi.__sign
// computes for the same paths and _ts 20261203 (python3, base64 of
// hmac.new(secret, "GET&"+quote(path, safe="")+"&20261203", sha1)).
func TestSign(t *testing.T) {
	tests := []struct {
		path, want string
	}{
		{"/api/v2/movie/1292052", "tGeES+d5UC9hXb+dUeEZ0SAU/DE="},
		{"/api/v2/search/weixin", "MvVNV/NPW/TdBFCnp817z6AOB30="},
		{"/api/v2/subject_collection/movie_top250/items", "GbwCdIHXeSY6ZIfPDTr2M9XHYNk="},
		{"/api/v2/tv/26816519/celebrities", "DLceq1YYce2VlFSDd6lqhIjuYkY="},
	}
	for _, tt := range tests {
		if got := sign("get", tt.path, "20261203"); got != tt.want {
			t.Errorf("sign(%q) = %q, want = %q", tt.path, got, tt.want)
		}
	}
}

func TestQuote(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/api/v2/movie/1", "%2Fapi%2Fv2%2Fmovie%2F1"},
		{"a_b.c-d~e", "a_b.c-d~e"},
		{"a b+c&", "a%20b%2Bc%26"},
		{"豆", "%E8%B1%86"},
	}
	for _, tt := range tests {
		if got := quote(tt.in); got != tt.want {
			t.Errorf("quote(%q) = %q, want = %q", tt.in, got, tt.want)
		}
	}
}

func TestGetIsSigned(t *testing.T) {
	p, f, _ := newTestPlugin(t)
	if _, err := p.frodo.detail(t.Context(), kindMovie, "1292052"); err != nil {
		t.Fatal(err)
	}
	r := f.all()[0]
	checks := []struct{ name, got, want string }{
		{"path", r.path, "/api/v2/movie/1292052"},
		{"apiKey", r.query.Get("apiKey"), frodoKey},
		{"os_rom", r.query.Get("os_rom"), "android"},
		{"_ts", r.query.Get("_ts"), "20261203"},
		{"_sig", r.query.Get("_sig"), "tGeES+d5UC9hXb+dUeEZ0SAU/DE="},
		{"User-Agent", r.userAgent, userAgents[1]},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %q, want = %q", c.name, c.got, c.want)
		}
	}
}

func TestIMDbLookup(t *testing.T) {
	p, f, _ := newTestPlugin(t)
	got, err := p.frodo.imdb(t.Context(), "tt0111161")
	if err != nil {
		t.Fatal(err)
	}
	if got.subjectID() != "1292052" {
		t.Errorf("subject = %q, want = %q", got.subjectID(), "1292052")
	}
	r := f.all()[0]
	if r.method != http.MethodPost || r.path != "/v2/movie/imdb/tt0111161" || r.body != "apikey="+apiKey || r.userAgent != browserAgent {
		t.Errorf("request = %+v, want = a POST of the API key to /v2/movie/imdb/tt0111161", r)
	}
	if _, err := p.frodo.imdb(t.Context(), "tt9999999"); !errors.Is(err, errNotFound) {
		t.Errorf("unknown IMDb ID: err = %v, want = %v", err, errNotFound)
	}
}

func TestCheckAnswer(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"ok", 200, `{"id":"1"}`, nil},
		{"code zero", 200, `{"code":0}`, nil},
		{"code string zero", 200, `{"code":"0"}`, nil},
		{"subject rate limit", 400, `{"msg":"subject_ip_rate_limit","code":1309}`, errRateLimited},
		{"search rate limit with 200", 200, `{"code":1309,"localized_message":"search_access_rate_limit"}`, errRateLimited},
		{"429", 429, ``, errRateLimited},
		{"not found", 404, `{"msg":"not_found"}`, errNotFound},
		{"other error", 500, `oops`, errors.New("douban: HTTP 500: oops")},
		{"error code", 200, `{"code":996,"msg":"invalid_request"}`, errors.New("douban: code 996: invalid_request")},
		{"not JSON", 200, `<html>`, errors.New("douban: answer is not JSON")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkAnswer(tt.status, []byte(tt.body))
			switch {
			case tt.want == nil && err != nil:
				t.Errorf("err = %v, want = nil", err)
			case errors.Is(tt.want, errRateLimited) || errors.Is(tt.want, errNotFound):
				if !errors.Is(err, tt.want) {
					t.Errorf("err = %v, want = %v", err, tt.want)
				}
			case tt.want != nil && (err == nil || err.Error() != tt.want.Error()):
				t.Errorf("err = %v, want = %v", err, tt.want)
			}
		})
	}
}

func TestCooldown(t *testing.T) {
	p, f, clock := newTestPlugin(t)
	const req = "GET /api/v2/movie/1"
	ask := func() error {
		_, err := p.frodo.detail(t.Context(), kindMovie, "1")
		return err
	}
	steps := []struct {
		name      string
		advance   time.Duration
		wantCalls int
		wantErr   bool
	}{
		{"limited", 0, 1, true},
		{"cooling down a minute", 59 * time.Second, 1, true},
		{"after a minute, limited again", 2 * time.Second, 2, true},
		{"cooling down two minutes", 119 * time.Second, 2, true},
		{"after two minutes, limited again", 2 * time.Second, 3, true},
		{"cooling down four minutes", 239 * time.Second, 3, true},
	}
	for _, s := range steps {
		clock.advance(s.advance)
		err := ask()
		if got := f.count(req); got != s.wantCalls {
			t.Fatalf("%s: requests = %d, want = %d", s.name, got, s.wantCalls)
		}
		if !errors.Is(err, errRateLimited) || connect.CodeOf(err) != connect.CodeUnavailable {
			t.Fatalf("%s: err = %v, want = unavailable, %v", s.name, err, errRateLimited)
		}
	}

	// A success ends the cooldown and starts the next at a minute again.
	f.set(req, 200, `{"id":"1","title":"一","type":"movie"}`)
	clock.advance(2 * time.Second)
	if err := ask(); err != nil {
		t.Fatalf("after the cooldown: err = %v, want = nil", err)
	}
	if p.frodo.cooldown != baseCooldown {
		t.Errorf("cooldown = %s, want = %s", p.frodo.cooldown, baseCooldown)
	}
	f.set("GET /api/v2/movie/2", 429, ``)
	if _, err := p.frodo.detail(t.Context(), kindMovie, "2"); !errors.Is(err, errRateLimited) {
		t.Fatalf("429: err = %v, want = %v", err, errRateLimited)
	}
	// Kept answers are served while cooling down.
	if err := ask(); err != nil {
		t.Errorf("kept answer while cooling down: err = %v, want = nil", err)
	}
	clock.advance(time.Minute)
	if _, err := p.frodo.detail(t.Context(), kindMovie, "2"); f.count("GET /api/v2/movie/2") != 2 || err == nil {
		t.Errorf("after a minute: requests = %d, err = %v; want = 2, limited", f.count("GET /api/v2/movie/2"), err)
	}
	// The longest cooldown is ten minutes.
	for range 6 {
		p.frodo.limited()
	}
	if p.frodo.cooldown != maxCooldown {
		t.Errorf("cooldown = %s, want = %s", p.frodo.cooldown, maxCooldown)
	}
}

func TestCacheExpiry(t *testing.T) {
	p, f, clock := newTestPlugin(t)
	ctx := t.Context()
	steps := []struct {
		name                     string
		advance                  time.Duration
		wantSubject, wantSearchs int
	}{
		{"first", 0, 1, 1},
		{"kept", 59 * time.Minute, 1, 1},
		{"searches kept an hour", 2 * time.Minute, 1, 2},
		{"subjects kept a day", 22 * time.Hour, 1, 3},
		{"subjects expire after a day", 2 * time.Hour, 2, 4},
	}
	for _, s := range steps {
		clock.advance(s.advance)
		if _, err := p.frodo.detail(ctx, kindMovie, "1292052"); err != nil {
			t.Fatal(err)
		}
		if _, err := p.frodo.search(ctx, "肖申克的救赎 1994", 0, 20); err != nil {
			t.Fatal(err)
		}
		if got := f.count("GET /api/v2/movie/1292052"); got != s.wantSubject {
			t.Errorf("%s: subject requests = %d, want = %d", s.name, got, s.wantSubject)
		}
		if got := f.count("GET /api/v2/search/weixin"); got != s.wantSearchs {
			t.Errorf("%s: search requests = %d, want = %d", s.name, got, s.wantSearchs)
		}
	}
}

func TestCacheEviction(t *testing.T) {
	now := testNow
	f := newFrodo(nil, func() time.Time { return now })
	for i := range cacheSize {
		f.cache[fmt.Sprint(i)] = cached{expires: now.Add(time.Duration(i+1) * time.Second)}
	}
	f.evict(now)
	if got, want := len(f.cache), cacheSize-cacheSize/4-1; got != want {
		t.Errorf("kept = %d, want = %d", got, want)
	}
	if _, ok := f.cache["0"]; ok {
		t.Errorf("the answer expiring first is kept, want = evicted")
	}
	f.evict(now.Add(time.Hour))
	if len(f.cache) != 0 {
		t.Errorf("kept = %d expired answers, want = 0", len(f.cache))
	}
	if !strings.HasPrefix(userAgents[0], "api-client/1 com.douban.frodo/") {
		t.Errorf("user agent = %q, want = the Frodo app's", userAgents[0])
	}
}

package main

// The Frodo client is ported from
// https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/modules/douban/apiv2.py
// (DoubanApi: _urls, _user_agents, _api_secret_key, _api_key, _api_key2,
// _base_url, _api_url, __sign, _prepare_get_request, _prepare_post_request,
// _handle_response) and its rate limiting from
// https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/modules/douban/__init__.py
// (_classify_douban_detail, _process_search_results, rate_limit_exponential's
// defaults).

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
)

// The APIs' base URLs.
const (
	// frodoURL is the API of Douban's Android app.
	frodoURL = "https://frodo.douban.com/api/v2"
	// apiURL is Douban's older public API, which still looks titles up by
	// their IMDb IDs.
	apiURL = "https://api.douban.com/v2"
)

// The app's key and secret, MoviePilot's _api_key, _api_secret_key and
// _api_key2. When Douban changes them, the plugin is upgraded from the
// catalog.
const (
	frodoKey    = "0dad551ec0f84ed02907ff5c42e8ec70"
	frodoSecret = "bf7dddc7c9cfe6f7"
	apiKey      = "0ab215a8b1977939201640fa14c66bab"
)

// userAgents are the User-Agents of versions of the Android app, one
// chosen per request. MoviePilot's list lacks the comma after its first
// entry, joining the first two; here they are separate.
var userAgents = []string{
	"api-client/1 com.douban.frodo/7.22.0.beta9(231) Android/23 product/Mate 40 vendor/HUAWEI model/Mate 40 brand/HUAWEI  rom/android  network/wifi  platform/AndroidPad",
	"api-client/1 com.douban.frodo/7.18.0(230) Android/22 product/MI 9 vendor/Xiaomi model/MI 9 brand/Android  rom/miui6  network/wifi  platform/mobile nd/1",
	"api-client/1 com.douban.frodo/7.1.0(205) Android/29 product/perseus vendor/Xiaomi model/Mi MIX 3  rom/miui6  network/wifi  platform/mobile nd/1",
	"api-client/1 com.douban.frodo/7.3.0(207) Android/22 product/MI 9 vendor/Xiaomi model/MI 9 brand/Android  rom/miui6  network/wifi platform/mobile nd/1",
}

// browserAgent is the User-Agent of IMDb lookups, a desktop browser's, as
// MoviePilot's NORMAL_USER_AGENT.
const browserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// chinaTime is the zone of the _ts date, Douban's.
var chinaTime = time.FixedZone("CST", 8*60*60)

// How long answers are kept: subjects and IMDb lookups a day, searches
// and collections an hour.
const (
	subjectTTL = 24 * time.Hour
	searchTTL  = time.Hour
	// cacheSize is the most answers kept.
	cacheSize = 2048
)

// The cooldown after Douban limits requests, as MoviePilot's
// rate_limit_exponential: a minute, doubled each time in a row, up to ten.
const (
	baseCooldown = time.Minute
	maxCooldown  = 10 * time.Minute
)

// The errors of Douban's answers.
var (
	errNotFound    = errors.New("douban: not found")
	errRateLimited = errors.New("douban: too many requests")
)

// rateLimitMessages are Douban's answers to too many requests.
var rateLimitMessages = []string{"subject_ip_rate_limit", "search_access_rate_limit"}

// frodo calls Douban's APIs, keeping their answers and cooling down when
// Douban limits requests. It is safe for concurrent use.
type frodo struct {
	// http returns the client requests go through: the host's in the WASM
	// runtime, which reaches sites through the proxy chosen for the plugin.
	http            func() *http.Client
	baseURL, apiURL string
	now             func() time.Time
	// pick chooses an index below n, the User-Agent of a request.
	pick func(n int) int

	mu       sync.Mutex
	cache    map[string]cached
	cooldown time.Duration
	until    time.Time
}

// cached is a kept answer.
type cached struct {
	body    []byte
	expires time.Time
}

func newFrodo(client func() *http.Client, now func() time.Time) *frodo {
	return &frodo{
		http: client, baseURL: frodoURL, apiURL: apiURL, now: now, pick: rand.IntN,
		cache: map[string]cached{}, cooldown: baseCooldown,
	}
}

// sign is the _sig of a request: the Base64 HMAC-SHA1, keyed by the app's
// secret, of the method, the URL-encoded path and the _ts date joined by
// "&".
func sign(method, path, ts string) string {
	mac := hmac.New(sha1.New, []byte(frodoSecret))
	mac.Write([]byte(strings.ToUpper(method) + "&" + quote(path) + "&" + ts))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// quote percent-encodes s as Python's urllib.parse.quote with an empty safe set:
// everything but letters, digits and "_.-~".
func quote(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9', strings.IndexByte("_.-~", c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

// get asks Frodo for path with the query, signed, and decodes the answer
// into out, keeping it for ttl.
func (f *frodo) get(ctx context.Context, path string, query url.Values, ttl time.Duration, out any) error {
	key := "GET " + path + "?" + query.Encode()
	return f.do(ctx, key, ttl, out, func() (*http.Request, error) {
		u, err := url.Parse(f.baseURL + path)
		if err != nil {
			return nil, err
		}
		q := url.Values{}
		maps.Copy(q, query)
		ts := f.now().In(chinaTime).Format("20060102")
		q.Set("apiKey", frodoKey)
		q.Set("os_rom", "android")
		q.Set("_ts", ts)
		q.Set("_sig", sign(http.MethodGet, u.Path, ts))
		u.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", userAgents[f.pick(len(userAgents))])
		return req, nil
	})
}

// imdb looks a title up by its IMDb ID on Douban's public API.
func (f *frodo) imdb(ctx context.Context, id string) (imdbSubject, error) {
	path := "/movie/imdb/" + url.PathEscape(id)
	var out imdbSubject
	err := f.do(ctx, "POST "+path, subjectTTL, &out, func() (*http.Request, error) {
		form := url.Values{"apikey": {apiKey}}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.apiURL+path, strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", browserAgent)
		return req, nil
	})
	return out, err
}

// do answers a request from the cache, else performs it unless cooling
// down, keeping a successful answer for ttl.
func (f *frodo) do(ctx context.Context, key string, ttl time.Duration, out any, build func() (*http.Request, error)) error {
	body, err := f.fetch(ctx, key, ttl, build)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("douban: %s: %w", key, err)
	}
	return nil
}

func (f *frodo) fetch(ctx context.Context, key string, ttl time.Duration, build func() (*http.Request, error)) ([]byte, error) {
	now := f.now()
	f.mu.Lock()
	if c, ok := f.cache[key]; ok && now.Before(c.expires) {
		f.mu.Unlock()
		return c.body, nil
	}
	until := f.until
	f.mu.Unlock()
	if now.Before(until) {
		return nil, connect.Errorf(connect.CodeUnavailable, "%v: cooling down until %s", errRateLimited, until.Format(time.RFC3339)).WithCause(errRateLimited)
	}

	req, err := build()
	if err != nil {
		return nil, fmt.Errorf("douban: %s: %w", key, err)
	}
	resp, err := f.http().Do(req)
	if err != nil {
		return nil, fmt.Errorf("douban: %s: %w", key, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("douban: %s: %w", key, err)
	}
	if err := checkAnswer(resp.StatusCode, body); err != nil {
		if errors.Is(err, errRateLimited) {
			wait := f.limited()
			slog.WarnContext(ctx, "douban limits requests; cooling down", "request", key, "wait", wait)
			return nil, connect.Errorf(connect.CodeUnavailable, "%s: %v", key, err).WithCause(err)
		}
		return nil, fmt.Errorf("%s: %w", key, err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.cooldown, f.until = baseCooldown, time.Time{}
	if len(f.cache) >= cacheSize {
		f.evict(now)
	}
	f.cache[key] = cached{body: body, expires: now.Add(ttl)}
	return body, nil
}

// limited starts a cooldown, doubling the next one, and returns its
// length.
func (f *frodo) limited() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	wait := f.cooldown
	f.until = f.now().Add(wait)
	f.cooldown = min(f.cooldown*2, maxCooldown)
	return wait
}

// evict drops the expired answers, and the oldest when none has expired.
// The caller holds mu.
func (f *frodo) evict(now time.Time) {
	maps.DeleteFunc(f.cache, func(_ string, c cached) bool { return !now.Before(c.expires) })
	if len(f.cache) < cacheSize {
		return
	}
	keys := slices.SortedFunc(maps.Keys(f.cache), func(a, b string) int { return f.cache[a].expires.Compare(f.cache[b].expires) })
	for _, k := range keys[:len(keys)/4+1] {
		delete(f.cache, k)
	}
}

// checkAnswer tells Douban's errors apart: too many requests (HTTP 429,
// or a message naming a rate limit, whatever the status), an unknown
// subject, and other failures, as MoviePilot's _handle_response does.
func checkAnswer(status int, body []byte) error {
	var answer map[string]any
	_ = json.Unmarshal(body, &answer)
	limited := status == http.StatusTooManyRequests
	for _, v := range answer {
		if s, ok := v.(string); ok && slices.ContainsFunc(rateLimitMessages, func(m string) bool { return strings.Contains(s, m) }) {
			limited = true
		}
	}
	msg, _ := answer["msg"].(string)
	switch {
	case limited:
		return fmt.Errorf("%w: %s", errRateLimited, strings.TrimSpace(cmp.Or(msg, http.StatusText(status))))
	case status == http.StatusNotFound:
		return errNotFound
	case status != http.StatusOK:
		return fmt.Errorf("douban: HTTP %d: %s", status, strings.TrimSpace(cmp.Or(msg, string(body))))
	case answer == nil && !json.Valid(body):
		return fmt.Errorf("douban: answer is not JSON")
	}
	switch code := answer["code"].(type) {
	case nil:
	case float64:
		if code != 0 {
			return fmt.Errorf("douban: code %v: %s", code, msg)
		}
	case string:
		if code != "" && code != "0" {
			return fmt.Errorf("douban: code %s: %s", code, msg)
		}
	}
	return nil
}

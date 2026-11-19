// Package source is the contract of the sites scraper-jav reads (docs/jav.md
// §8.2): a site's configuration, the session it fetches pages through, the
// record it returns and the reasons it fails. Every site is a Source; the
// metadata, the chain and the settlement only see Records.
package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Reason is why a site gave no result, as Peach's FailureReason.
type Reason string

// The reasons a site gives no result.
const (
	// ReasonChallenge is a Cloudflare challenge or block page.
	ReasonChallenge Reason = "cloudflare_challenge"
	// ReasonIPBanned is the site having banned the address.
	ReasonIPBanned Reason = "ip_banned"
	// ReasonGeoRestricted is the site refusing the address's region.
	ReasonGeoRestricted Reason = "geo_restricted"
	// ReasonAccountSuspended is the site having suspended the account
	// for a while.
	ReasonAccountSuspended Reason = "account_suspended"
	// ReasonAuthRequired is a login wall, an age gate or a 401 or 403.
	ReasonAuthRequired Reason = "auth_required"
	// ReasonNotFound is the site not having the code.
	ReasonNotFound Reason = "not_found"
	// ReasonGone is a work the site took down.
	ReasonGone Reason = "gone"
	// ReasonParse is a page the parser does not understand.
	ReasonParse Reason = "parse_error"
	// ReasonNoMetadata is a page without usable metadata.
	ReasonNoMetadata Reason = "no_usable_metadata"
	// ReasonRateLimited is a 429 or the site saying so.
	ReasonRateLimited Reason = "rate_limited"
	// ReasonServer is a 5xx.
	ReasonServer Reason = "server_error"
	// ReasonNetwork is a failure to connect.
	ReasonNetwork Reason = "network"
)

// Missing reports whether the reason says the site does not have the work,
// which the plugin remembers.
func (r Reason) Missing() bool {
	return r == ReasonNotFound || r == ReasonGone || r == ReasonNoMetadata
}

// Blocks reports whether the reason stops every request to the site for a
// while, not only this work's: the address cannot reach the site.
func (r Reason) Blocks() bool {
	switch r {
	case ReasonChallenge, ReasonIPBanned, ReasonGeoRestricted, ReasonRateLimited, ReasonAccountSuspended:
		return true
	}
	return false
}

// Failure is a site giving no result.
type Failure struct {
	Reason Reason
	// Status is the site's HTTP status, 0 when none.
	Status int
	// Message says what happened.
	Message string
	// Until is when a site that blocked says it may be asked again; zero
	// when it does not say.
	Until time.Time
}

func (f *Failure) Error() string {
	if f.Message == "" {
		return string(f.Reason)
	}
	return string(f.Reason) + ": " + f.Message
}

// Fail returns a Failure of the reason.
func Fail(r Reason, format string, args ...any) *Failure {
	return &Failure{Reason: r, Message: fmt.Sprintf(format, args...)}
}

// ReasonOf returns the reason of a Failure in err, ReasonNetwork for any
// other error.
func ReasonOf(err error) Reason {
	if f, ok := errors.AsType[*Failure](err); ok {
		return f.Reason
	}
	return ReasonNetwork
}

// Stage is a site's place in the settlement.
type Stage int

// The stages, from the most trusted.
const (
	// StageOfficial is a publisher's own catalog.
	StageOfficial Stage = iota
	// StageMirror mirrors an official catalog (r18.dev).
	StageMirror
	// StageCommunity is a site its users maintain.
	StageCommunity
)

// Config is a site's configuration.
type Config struct {
	// Name identifies the site in chains, cooldowns and candidates.
	Name string
	// Label is the site's name for people.
	Label   string
	BaseURL string
	Stage   Stage
	// Interval is the least time between two requests to the site; two
	// seconds when zero.
	Interval time.Duration
	// Cookie is whether requests carry the cookies of the plugin's
	// settings for the site.
	Cookie bool
	// PageLimit caps a page's size; 4 MiB when zero.
	PageLimit int64
}

// DefaultInterval is the interval between two requests to a site.
const DefaultInterval = 2 * time.Second

// DefaultPageLimit caps a page's size.
const DefaultPageLimit = 4 << 20

// Referer is the site's address, as the Referer of its requests.
func (c Config) Referer() string { return c.BaseURL + "/" }

// Page is a page fetched.
type Page struct {
	// URL is the final address.
	URL  string
	Body []byte
}

// Text returns the page's body as text.
func (p *Page) Text() string { return string(p.Body) }

// Gate waits before every request to a site and learns from its failures;
// the access package is one.
type Gate interface {
	// Wait returns when the site may be asked, or a Failure while it is
	// cooling down.
	Wait(ctx context.Context, c Config) error
	// Failed records a failure of the site.
	Failed(c Config, f *Failure)
	// Succeeded records an answer of the site.
	Succeeded(c Config)
}

// Session fetches pages for a query.
type Session struct {
	HTTP *http.Client
	// Gate is nil in tests.
	Gate Gate
	// Cookies are the cookies of a site by its name, as a Cookie header.
	Cookies map[string]string
}

// UserAgent is the User-Agent of every request.
const UserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// Get fetches a page of the site; headers are added to the request's.
func (s *Session) Get(ctx context.Context, c Config, url string, headers map[string]string) (*Page, error) {
	return s.Do(ctx, c, http.MethodGet, url, nil, headers)
}

// Post posts body to the site and returns the response.
func (s *Session) Post(ctx context.Context, c Config, url string, body []byte, headers map[string]string) (*Page, error) {
	return s.Do(ctx, c, http.MethodPost, url, body, headers)
}

// Do sends a request to the site. A status other than 200 or 206, a
// challenge or a refusal is a Failure, recorded with the gate.
func (s *Session) Do(ctx context.Context, c Config, method, url string, body []byte, headers map[string]string) (*Page, error) {
	p, err := s.do(ctx, c, method, url, body, headers)
	if s.Gate != nil {
		if f, ok := errors.AsType[*Failure](err); ok {
			s.Gate.Failed(c, f)
		} else if err == nil {
			s.Gate.Succeeded(c)
		}
	}
	return p, err
}

func (s *Session) do(ctx context.Context, c Config, method, url string, body []byte, headers map[string]string) (*Page, error) {
	if s.Gate != nil {
		if err := s.Gate.Wait(ctx, c); err != nil {
			return nil, err
		}
	}
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.Name, err)
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Referer", c.Referer())
	req.Header.Set("Accept-Language", "ja,en;q=0.9")
	if cookie := s.Cookies[c.Name]; c.Cookie && cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Failure{Reason: ReasonNetwork, Message: err.Error()}
	}
	defer resp.Body.Close()
	limit := c.PageLimit
	if limit == 0 {
		limit = DefaultPageLimit
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, &Failure{Reason: ReasonNetwork, Message: err.Error()}
	}
	page := &Page{URL: resp.Request.URL.String(), Body: data}
	if f := statusFailure(resp); f != nil {
		if Challenge(data) {
			f.Reason = ReasonChallenge
		}
		return page, f
	}
	if Challenge(data) {
		return page, &Failure{Reason: ReasonChallenge, Status: resp.StatusCode, Message: "challenge page"}
	}
	if r := Refusal(data); r != "" {
		return page, &Failure{Reason: r, Status: resp.StatusCode, Message: "refusal page"}
	}
	return page, nil
}

// statusFailure is the failure of a status other than 200 or 206.
func statusFailure(resp *http.Response) *Failure {
	st := resp.StatusCode
	if st == http.StatusOK || st == http.StatusPartialContent {
		return nil
	}
	f := &Failure{Status: st, Message: "HTTP " + strconv.Itoa(st)}
	switch {
	case st == http.StatusNotFound:
		f.Reason = ReasonNotFound
	case st == http.StatusGone:
		f.Reason = ReasonGone
	case st == http.StatusUnauthorized || st == http.StatusForbidden:
		f.Reason = ReasonAuthRequired
	case st == http.StatusTooManyRequests:
		f.Reason = ReasonRateLimited
		if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs > 0 {
			f.Until = time.Now().Add(time.Duration(secs) * time.Second)
		}
	case st >= 500:
		f.Reason = ReasonServer
	default:
		f.Reason = ReasonNetwork
	}
	return f
}

// The titles of Cloudflare's challenge and block pages.
var challengeTitle = regexp.MustCompile(`<title[^>]*>\s*(?:Just a moment\.\.\.|请稍候…|Attention Required! \| Cloudflare)\s*</title>`)

// Challenge reports whether the page is a Cloudflare challenge, judged by
// its title alone: Cloudflare injects its scripts into normal pages too.
func Challenge(body []byte) bool {
	return challengeTitle.Match(body[:min(len(body), 4096)])
}

// refusalScan is how much of a page a refusal is looked for in.
const refusalScan = 32 << 10

var (
	geoRefusal = regexp.MustCompile(`(?i)not available in your region|お住まいの地域からはご利用になれません|access to this site is prohibited in the country|本站禁止了你的網路所在國家的訪問`)
	banned     = regexp.MustCompile(`(?i)banned your access`)
	suspended  = []string{"帳號已被臨時停用", "账号已被临时停用", "帳號已被暫時停用", "账号已被暂时停用"}
	resumeAt   = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})\s+(\d{1,2}:\d{2})\s*[（(]\s*UTC\s*([+-])(\d{1,2}):?(\d{2})\s*[)）]`)
)

// Refusal returns why the page refuses the address: ReasonGeoRestricted,
// ReasonIPBanned, or empty when it does not.
func Refusal(body []byte) Reason {
	head := body[:min(len(body), refusalScan)]
	switch {
	case geoRefusal.Match(head):
		return ReasonGeoRestricted
	case banned.Match(head):
		return ReasonIPBanned
	}
	return ""
}

// Suspension reports whether the page says the account is suspended, and
// when it resumes, zero when it does not say.
func Suspension(body []byte) (bool, time.Time) {
	head := string(body[:min(len(body), refusalScan)])
	found := false
	for _, s := range suspended {
		found = found || strings.Contains(head, s)
	}
	if !found {
		return false, time.Time{}
	}
	m := resumeAt.FindStringSubmatch(head)
	if m == nil {
		return true, time.Time{}
	}
	clock := m[2]
	if len(clock) == 4 {
		clock = "0" + clock
	}
	hours, _ := strconv.Atoi(m[4])
	minutes, _ := strconv.Atoi(m[5])
	offset := hours*3600 + minutes*60
	if m[3] == "-" {
		offset = -offset
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", m[1]+"T"+clock, time.FixedZone("", offset))
	if err != nil {
		return true, time.Time{}
	}
	return true, t
}

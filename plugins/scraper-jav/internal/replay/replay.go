// Package replay replays the recordings of Peach's sources in tests
// (docs/jav.md §16.2): a recording keeps one query's requests and
// responses, and the transport answers the same requests offline, never
// reaching the network.
package replay

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
)

// Format is the version of the recordings read.
const Format = 1

// Cassette is a recording: one site's query of one code, its interactions
// and its outcome on the day it was recorded.
type Cassette struct {
	Format   int    `json:"format"`
	Source   string `json:"source"`
	Code     string `json:"code"`
	Recorded string `json:"recorded"`
	// Outcome is "ok" or the reason of the failure.
	Outcome string `json:"outcome"`
	// Payload is the record of an "ok" outcome, as Peach's payload().
	Payload      map[string]any `json:"payload"`
	Interactions []Interaction  `json:"interactions"`
}

// Interaction is a request and its response.
type Interaction struct {
	Method     string   `json:"method"`
	URL        string   `json:"url"`
	BodySHA256 string   `json:"body_sha256"`
	Response   Response `json:"response"`
}

// Response is a response as recorded: the text of text, the size of an
// image, the bytes of anything else in base64.
type Response struct {
	Status      int    `json:"status"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Location    string `json:"location"`
	Text        *string
	Base64      string `json:"base64"`
	Image       *struct {
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Format string `json:"format"`
	} `json:"image"`
}

// UnmarshalJSON keeps an empty text apart from none.
func (r *Response) UnmarshalJSON(b []byte) error {
	type plain Response
	var aux struct {
		plain
		Text *string `json:"text"`
	}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*r = Response(aux.plain)
	r.Text = aux.Text
	return nil
}

// Load reads a recording.
func Load(path string) (*Cassette, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Cassette
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.Format != Format {
		return nil, fmt.Errorf("%s: recording format %d, want %d", path, c.Format, Format)
	}
	return &c, nil
}

// NormalizeURL lowercases the scheme and host, sorts the query and drops
// the fragment, as Peach's normalize_url.
func NormalizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	type pair struct{ k, v string }
	var pairs []pair
	for k, vs := range u.Query() {
		for _, v := range vs {
			pairs = append(pairs, pair{k, v})
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if c := strings.Compare(a.k, b.k); c != 0 {
			return c
		}
		return strings.Compare(a.v, b.v)
	})
	q := make([]string, len(pairs))
	for i, p := range pairs {
		q[i] = url.QueryEscape(p.k) + "=" + url.QueryEscape(p.v)
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	out := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + path
	if len(q) > 0 {
		out += "?" + strings.Join(q, "&")
	}
	return out
}

func key(method, u, digest string) string {
	return strings.ToUpper(method) + " " + NormalizeURL(u) + " " + digest
}

// Transport answers the recording's requests.
type Transport struct {
	c     *Cassette
	table map[string]*Interaction

	mu     sync.Mutex
	used   map[string]bool
	misses []string
}

// NewTransport returns the transport of the recording.
func NewTransport(c *Cassette) *Transport {
	t := &Transport{c: c, table: map[string]*Interaction{}, used: map[string]bool{}}
	for i := range c.Interactions {
		in := &c.Interactions[i]
		t.table[key(in.Method, in.URL, in.BodySHA256)] = in
	}
	return t
}

// Client returns an HTTP client of the transport.
func (t *Transport) Client() *http.Client {
	return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	digest := ""
	if r.Body != nil {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if len(b) > 0 {
			sum := sha256.Sum256(b)
			digest = hex.EncodeToString(sum[:])
		}
	}
	k := key(r.Method, r.URL.String(), digest)
	t.mu.Lock()
	in := t.table[k]
	if in == nil {
		t.misses = append(t.misses, k)
	} else {
		t.used[k] = true
	}
	t.mu.Unlock()
	if in == nil {
		return nil, fmt.Errorf("replay: %s %s has no %s", t.c.Source, t.c.Code, k)
	}
	body, err := in.Response.body()
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	if in.Response.ContentType != "" {
		h.Set("Content-Type", in.Response.ContentType)
	}
	if in.Response.Location != "" {
		h.Set("Location", in.Response.Location)
	}
	req := r
	if in.Response.URL != "" && in.Response.URL != r.URL.String() {
		if u, err := url.Parse(in.Response.URL); err == nil {
			req = r.Clone(r.Context())
			req.URL = u
		}
	}
	return &http.Response{
		StatusCode: in.Response.Status, Status: http.StatusText(in.Response.Status), Header: h,
		Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: req,
	}, nil
}

// Misses returns the requests the recording had no answer for.
func (t *Transport) Misses() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.misses)
}

func (r *Response) body() ([]byte, error) {
	switch {
	case r.Text != nil:
		return []byte(*r.Text), nil
	case r.Base64 != "":
		return base64.StdEncoding.DecodeString(r.Base64)
	case r.Image != nil && r.Image.Width > 0 && r.Image.Height > 0:
		// A gray image of the size recorded: code measuring images sees
		// the sizes the site gave.
		img := image.NewGray(image.Rect(0, 0, r.Image.Width, r.Image.Height))
		for i := range img.Pix {
			img.Pix[i] = color.Gray{Y: 128}.Y
		}
		var buf bytes.Buffer
		var err error
		if strings.EqualFold(r.Image.Format, "PNG") {
			err = png.Encode(&buf, img)
		} else {
			err = jpeg.Encode(&buf, img, nil)
		}
		return buf.Bytes(), err
	}
	return nil, nil
}

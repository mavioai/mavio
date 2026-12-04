package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// errNotFound is Bangumi's answer for subjects it does not have, or hides
// from the token's user.
var errNotFound = errors.New("bangumi: not found")

// Subject types of Bangumi.
const subjectAnime = 2

// searchLimit is how many search results are considered, as MoviePilot's
// _candidate_ids keeps the first ten.
const searchLimit = 10

// client calls Bangumi's API v0.
type client struct {
	http      *http.Client
	baseURL   string
	token     string
	userAgent string
}

// do sends a request, with body encoded as JSON when not nil, and decodes
// the response into out.
func (c *client) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("bangumi %s: %w", path, err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, r)
	if err != nil {
		return fmt.Errorf("bangumi %s: %w", path, err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("bangumi %s: %w", path, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return errNotFound
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("bangumi %s: %s", path, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("bangumi %s: %w", path, err)
	}
	return nil
}

// subject fetches a subject by its ID.
func (c *client) subject(ctx context.Context, id int) (*subject, error) {
	var s subject
	if err := c.do(ctx, http.MethodGet, "/v0/subjects/"+strconv.Itoa(id), nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// search finds anime subjects by a keyword, in Bangumi's order.
func (c *client) search(ctx context.Context, keyword string) ([]subject, error) {
	body := map[string]any{"keyword": keyword, "filter": map[string]any{"type": []int{subjectAnime}}}
	var out struct {
		Data []subject `json:"data"`
	}
	q := url.Values{"limit": {strconv.Itoa(searchLimit)}}
	if err := c.do(ctx, http.MethodPost, "/v0/search/subjects?"+q.Encode(), body, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// subject is a Bangumi subject, as both its page and search results
// give it.
type subject struct {
	ID       int    `json:"id"`
	Type     int    `json:"type"`
	Name     string `json:"name"`
	NameCN   string `json:"name_cn"`
	Summary  string `json:"summary"`
	Date     string `json:"date"`
	Platform string `json:"platform"`
	Images   struct {
		Large string `json:"large"`
	} `json:"images"`
	Image         string         `json:"image"`
	Infobox       []infoboxEntry `json:"infobox"`
	Eps           int            `json:"eps"`
	TotalEpisodes int            `json:"total_episodes"`
	Rating        struct {
		Score float64 `json:"score"`
		Total int     `json:"total"`
	} `json:"rating"`
}

// infoboxEntry is an entry of a subject's infobox, whose value is a
// string or a list of {"k": …, "v": …} items.
type infoboxEntry struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// moviePlatforms are the platforms of anime films, as MoviePilot's
// MOVIE_PLATFORMS has them.
var moviePlatforms = map[string]bool{"movie": true, "电影": true, "剧场版": true}

// isMovie reports whether a subject is a film rather than a series.
func (s *subject) isMovie() bool {
	return moviePlatforms[strings.ToLower(strings.TrimSpace(s.Platform))]
}

// title is the subject's Chinese title, else its original one.
func (s *subject) title() string {
	if t := strings.TrimSpace(s.NameCN); t != "" {
		return t
	}
	return strings.TrimSpace(s.Name)
}

// year is the year of the subject's air date, 0 when unknown.
func (s *subject) year() int {
	if len(s.Date) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s.Date[:4])
	if err != nil {
		return 0
	}
	return y
}

// poster is the URL of the subject's cover.
func (s *subject) poster() string {
	u := s.Images.Large
	if u == "" {
		u = s.Image
	}
	return normalizeImageURL(u)
}

// aliases are the subject's aliases, the values of its infobox's first
// "别名" entry, in order.
//
// Ported from https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/domain/projection/bangumi.py (_aliases)
func (s *subject) aliases() []string {
	for _, e := range s.Infobox {
		if e.Key != "别名" {
			continue
		}
		var one string
		if json.Unmarshal(e.Value, &one) == nil {
			if one = strings.TrimSpace(one); one != "" {
				return []string{one}
			}
			return nil
		}
		var items []json.RawMessage
		if json.Unmarshal(e.Value, &items) != nil {
			return nil
		}
		var out []string
		for _, it := range items {
			var kv struct {
				V string `json:"v"`
			}
			if json.Unmarshal(it, &kv) != nil {
				// Items may also be plain strings.
				if json.Unmarshal(it, &kv.V) != nil {
					continue
				}
			}
			if v := strings.TrimSpace(kv.V); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	return nil
}

// imageHost is Bangumi's image host; only its URLs are rewritten.
const imageHost = "lain.bgm.tv"

// normalizeImageURL upgrades URLs of Bangumi's image host to HTTPS.
//
// Ported from https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/modules/bangumi/bangumi.py (BangumiApi._normalize_image_url, without its image proxies)
func normalizeImageURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != imageHost || u.Scheme != "http" {
		return raw
	}
	u.Scheme = "https"
	return u.String()
}

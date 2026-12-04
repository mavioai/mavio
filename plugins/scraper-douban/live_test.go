package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestLiveReplays asks Douban for every request the replays record and
// checks that its answers still carry the fields the replays give, so that
// the replays, written as Douban's answers, stay true to them. It calls
// Douban and runs only with MAVIO_DOUBAN_LIVE set; with
// MAVIO_DOUBAN_LIVE_DIR set it also writes the answers there.
func TestLiveReplays(t *testing.T) {
	if os.Getenv("MAVIO_DOUBAN_LIVE") == "" {
		t.Skip("calls Douban: set MAVIO_DOUBAN_LIVE to run")
	}
	dir := os.Getenv("MAVIO_DOUBAN_LIVE_DIR")
	files, err := filepath.Glob(filepath.Join("testdata", "replay", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := newFrodo(func() *http.Client { return &http.Client{Timeout: 30 * time.Second} }, time.Now)
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var r replay
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		if r.Status != http.StatusOK || name == "rate_limited" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			var got json.RawMessage
			method, target, _ := strings.Cut(r.Request, " ")
			path, query, _ := strings.Cut(target, "?")
			switch method {
			case http.MethodPost:
				err = f.do(t.Context(), r.Request, 0, &got, func() (*http.Request, error) {
					req, err := http.NewRequestWithContext(t.Context(), method, f.apiURL+strings.TrimPrefix(path, "/v2"),
						strings.NewReader(url.Values{"apikey": {apiKey}}.Encode()))
					if err != nil {
						return nil, err
					}
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					req.Header.Set("User-Agent", browserAgent)
					return req, nil
				})
			default:
				q := url.Values{}
				if v, ok := strings.CutPrefix(query, "q="); ok {
					q["q"] = []string{v}
				}
				err = f.get(t.Context(), strings.TrimPrefix(path, "/api/v2"), q, 0, &got)
			}
			if errors.Is(err, errRateLimited) {
				t.Skipf("rate limited: %v", err)
			}
			if err != nil {
				t.Fatalf("%s: %v", r.Request, err)
			}
			if dir != "" {
				if err := os.WriteFile(filepath.Join(dir, name+".json"), got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got == nil {
				return
			}
			var want, have any
			_ = json.Unmarshal(r.Response, &want)
			_ = json.Unmarshal(got, &have)
			for _, missing := range missingKeys("", want, have) {
				t.Errorf("%s: the replay's %s is not in Douban's answer", r.Request, missing)
			}
		})
	}
}

// TestLiveMatch matches titles on Douban as the plugin does, by IMDb ID,
// by Chinese and English names and by a season's. It calls Douban and runs
// only with MAVIO_DOUBAN_LIVE set.
func TestLiveMatch(t *testing.T) {
	if os.Getenv("MAVIO_DOUBAN_LIVE") == "" {
		t.Skip("calls Douban: set MAVIO_DOUBAN_LIVE to run")
	}
	f := newFrodo(func() *http.Client { return &http.Client{Timeout: 30 * time.Second} }, time.Now)
	tests := []struct {
		name string
		w    wanted
		want string
	}{
		{"by IMDb ID", wanted{kind: kindMovie, names: []string{"x"}, imdb: "tt0111161"}, "1292052"},
		{"by Chinese name", wanted{kind: kindMovie, names: []string{"肖申克的救赎"}, year: 1994}, "1292052"},
		{"by English name", wanted{kind: kindMovie, names: []string{"The Shawshank Redemption"}, year: 1994}, "1292052"},
		{"series", wanted{kind: kindTV, names: []string{"庆余年"}, year: 2019, season: 1}, "25853071"},
		{"second season", wanted{kind: kindTV, names: []string{"庆余年"}, year: 2024, season: 2}, "34937650"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := f.match(t.Context(), tt.w)
			if errors.Is(err, errRateLimited) {
				t.Skipf("rate limited: %v", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(s.ID) != tt.want {
				t.Errorf("match = %s %q, want = %s", s.ID, s.Title, tt.want)
			}
		})
	}
}

// missingKeys are the paths of want's object keys that have lacks, looking
// into objects and arrays.
func missingKeys(at string, want, have any) []string {
	var out []string
	switch w := want.(type) {
	case map[string]any:
		h, ok := have.(map[string]any)
		if !ok {
			return []string{at + " (an object)"}
		}
		for k, v := range w {
			hv, ok := h[k]
			if !ok {
				out = append(out, at+"."+k)
				continue
			}
			out = append(out, missingKeys(at+"."+k, v, hv)...)
		}
	case []any:
		// Each of want's elements is compared with the element of have that
		// lacks the fewest of its keys, as answers mix kinds of items.
		h, _ := have.([]any)
		for i, we := range w {
			var best []string
			for j, he := range h {
				m := missingKeys(fmt.Sprintf("%s[%d]", at, i), we, he)
				if j == 0 || len(m) < len(best) {
					best = m
				}
			}
			out = append(out, best...)
		}
	}
	slices.Sort(out)
	return out
}

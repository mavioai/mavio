package replay

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Run replays every recording of the site under dir (testdata/replay/<site>)
// against src: each query's outcome must be the recording's, and an "ok"
// record must carry the recorded payload's fields.
func Run(t *testing.T, dir string, src source.Source) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, src.Config().Name, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("no recordings of %s under %s", src.Config().Name, dir)
	}
	for _, path := range paths {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".json"), func(t *testing.T) {
			c, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			tr := NewTransport(c)
			recs, err := src.Query(context.Background(), &source.Session{HTTP: tr.Client()}, c.Code)
			if misses := tr.Misses(); len(misses) > 0 {
				t.Fatalf("requests the recording does not have: %v", misses)
			}
			if c.Outcome != "ok" {
				var f *source.Failure
				if !errors.As(err, &f) || string(f.Reason) != c.Outcome {
					t.Fatalf("err = %v, want reason %s", err, c.Outcome)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want ok", err)
			}
			Compare(t, recs[0], c.Payload)
		})
	}
}

// Compare checks a record against Peach's payload of it.
func Compare(t *testing.T, r source.Record, p map[string]any) {
	t.Helper()
	str := func(k string) string { s, _ := p[k].(string); return s }
	strs := func(k string) []string {
		var out []string
		list, _ := p[k].([]any)
		for _, v := range list {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	check := func(field string, got, want any) {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got = %#v, want = %#v", field, got, want)
		}
	}
	check("code", r.Code, str("id"))
	check("title", r.Title, str("title"))
	check("maker", r.Studio, str("maker"))
	check("label", r.Label, str("label"))
	check("series", r.Series, str("series"))
	check("director", r.Director, str("director"))
	check("release_date", r.ReleaseDate, str("release_date"))
	if rt, ok := p["runtime"].(float64); ok {
		check("runtime", r.Runtime, rt)
	}
	var names []string
	actresses, _ := p["actresses"].([]any)
	for _, a := range actresses {
		if m, ok := a.(map[string]any); ok {
			n, _ := m["japanese_name"].(string)
			names = append(names, n)
		}
	}
	var got []string
	for _, pf := range r.Performers {
		got = append(got, pf.Name)
	}
	check("actresses", got, names)
	check("cover_urls", r.Covers, strs("cover_urls"))
	if _, ok := p["genres"]; ok {
		want := strs("genres")
		if want == nil {
			want = []string{}
		}
		tags := r.Tags
		if tags == nil {
			tags = []string(nil)
		}
		check("genres", fmt.Sprint(tags), fmt.Sprint(want))
	}
}

// Dir is the recordings' directory of a test in an internal package of
// the plugin.
func Dir() string {
	for dir, _ := os.Getwd(); dir != "/"; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
			return filepath.Join(dir, "testdata", "replay")
		}
	}
	return "testdata/replay"
}

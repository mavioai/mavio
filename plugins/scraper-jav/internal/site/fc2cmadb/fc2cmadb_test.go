// The cases are ported from Peach at commit 9ecef3d4: tests/test_metadata_fc2.py
// (Fc2CodeTests and Fc2MirrorPageTests), tests/test_metadata_library.py
// (the two fc2cmadb second-ask cases), tests/test_scraping_access.py (the
// mirror's cookie) and tests/test_fc2_metadata.py (the comment parsers);
// each is named after its Peach test method.
package fc2cmadb

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/fc2"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const (
	// version is the fingerprint of the site's front end, as measured on
	// 2026-09-22.
	version = "fcb3b524d4c7f8f3d2c38e437b35b7a9"
	cover   = "https://storage92000.contents.fc2.com/file/261/26076760/1711813737.76.jpg"
	pageURL = "https://fc2cmadb.com/articles/3189161"
)

type mirror struct {
	video, title, image, slug, seller, release, duration, component, version string
	tags                                                                     []string
}

func defaultMirror() mirror {
	return mirror{
		video: "3189161", title: "【無】コスプレシリーズ", image: cover, slug: "rina_vlog",
		seller: "梨奈の射精動画＠個人撮影", release: "2023-02-19", duration: "46:06",
		component: Component, version: version, tags: []string{"ハメ撮り", "フェラ"},
	}
}

// html is the page: Inertia's props tree in a script, an empty body.
func (m mirror) html() string {
	tags := []map[string]any{}
	for _, t := range m.tags {
		tags = append(tags, map[string]any{"name": t})
	}
	video, _ := json.Number(m.video).Int64()
	page, _ := json.Marshal(map[string]any{
		"component": m.component, "version": m.version, "url": "/articles/" + m.video,
		"props": map[string]any{
			"appName": "FC2CMADB", "auth": map[string]any{"user": nil},
			"article": map[string]any{
				"id": 364910, "video_id": video, "title": m.title, "release_date": m.release,
				"duration": m.duration, "image_url": m.image,
				"writer": map[string]any{"id": 1818, "slug": m.slug, "name": m.seller},
				"tags":   tags,
			},
		},
	})
	return `<script data-page="app" type="application/json">` + string(page) + `</script><div id="app"></div>`
}

// actresses is the answer of the second request: props with that prop alone.
func actresses(named ...string) string {
	listed := []map[string]any{}
	for at, name := range named {
		listed = append(listed, map[string]any{
			"id": 3667 + at, "name": name, "description": nil,
			"alias_name": "ののみやすず 逢坂りの きたのあや", "redirect_url": nil,
			"pivot": map[string]any{"article_id": 521612, "actress_id": 3667 + at},
		})
	}
	b, _ := json.Marshal(map[string]any{
		"component": Component, "version": version, "url": "/articles/3189161",
		"props": map[string]any{"errors": map[string]any{}, "actresses": listed},
	})
	return string(b)
}

func parse(t *testing.T, html, code string) (source.Record, error) {
	t.Helper()
	return Parse(&source.Page{URL: "https://example.test/", Body: []byte(html)}, code)
}

type call struct{ url, referer, partial, cookie string }

// fake serves pages by URL through serve, 404 when it gives none, and
// records the calls.
type fake struct {
	serve func(u string, h http.Header) (string, bool)
	calls []call
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.PathUnescape(r.URL.String())
	f.calls = append(f.calls, call{u, r.Header.Get("Referer"), r.Header.Get("X-Inertia-Partial-Data"), r.Header.Get("Cookie")})
	status, body := http.StatusNotFound, ""
	if f.serve != nil {
		if b, ok := f.serve(u, r.Header); ok {
			status, body = http.StatusOK, b
		}
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

// pages serves the article and, to the second request, partial.
func pages(article string, partial func() (string, bool)) *fake {
	return &fake{serve: func(u string, h http.Header) (string, bool) {
		if u != pageURL {
			return "", false
		}
		if h.Get("X-Inertia") != "" {
			return partial()
		}
		return article, true
	}}
}

func session(f *fake) *source.Session { return &source.Session{HTTP: &http.Client{Transport: f}} }

func reason(err error) source.Reason {
	if f, ok := errors.AsType[*source.Failure](err); ok {
		return f.Reason
	}
	return ""
}

func query(t *testing.T, f *fake) source.Record {
	t.Helper()
	found, err := New().Query(context.Background(), session(f), "FC2-PPV-3189161")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("records: got = %d, want = 1", len(found))
	}
	return found[0]
}

func TestCodes(t *testing.T) {
	t.Run("test_a_ledger_code_becomes_the_shop_number_in_every_writing_it_wears", func(t *testing.T) {
		if got, want := ArticleURL("FC2PPV-4364209"), "https://fc2cmadb.com/articles/4364209"; got != want {
			t.Errorf("got = %q, want = %q", got, want)
		}
	})
	t.Run("test_a_collection_part_asks_nowhere", func(t *testing.T) {
		for _, code := range []string{"FC2-PPV-3312576-1", "FC2-PPV-3312576_4", "", "ABW-358"} {
			if got := ArticleURL(code); got != "" {
				t.Errorf("ArticleURL(%q): got = %q, want = \"\"", code, got)
			}
		}
	})
	t.Run("test_a_code_without_a_shop_number_fails_every_site_before_any_request", func(t *testing.T) {
		f := &fake{}
		_, err := New().Query(context.Background(), session(f), "FC2-PPV-3312576-1")
		if got := reason(err); got != source.ReasonNotFound {
			t.Errorf("reason: got = %q, want = %q", got, source.ReasonNotFound)
		}
		if len(f.calls) != 0 {
			t.Errorf("calls: got = %v, want = none", f.calls)
		}
	})
}

func TestMirrorPage(t *testing.T) {
	want := source.Record{
		Source: "fc2cmadb", Code: "FC2-PPV-3189161", URL: pageURL, Title: "【無】コスプレシリーズ",
		Studio: fc2.Studio, Label: "梨奈の射精動画＠個人撮影", ReleaseDate: "2023-02-19", Runtime: 46.1,
		Tags: []string{"ハメ撮り", "フェラ"}, Covers: []string{cover}, Portrait: true,
		IDs: map[string]string{"fc2": "3189161"},
	}
	t.Run("test_the_mirror_carries_what_the_shop_has_dropped", func(t *testing.T) {
		got, err := parse(t, defaultMirror().html(), "FC2-PPV-3189161")
		if err != nil {
			t.Fatal(err)
		}
		if got.Code != want.Code || got.URL != want.URL || got.Title != want.Title || got.ReleaseDate != want.ReleaseDate ||
			got.Runtime != want.Runtime || got.Studio != want.Studio || got.Label != want.Label || !reflect.DeepEqual(got.Tags, want.Tags) {
			t.Errorf("got = %+v, want = %+v", got, want)
		}
	})
	t.Run("test_the_whole_payload_matches_the_snapshot_shape_key_by_key", func(t *testing.T) {
		got, err := parse(t, defaultMirror().html(), "FC2-PPV-3189161")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got = %+v, want = %+v", got, want)
		}
	})
	t.Run("test_the_named_women_come_from_the_second_ask_not_from_this_page", func(t *testing.T) {
		if got, _ := parse(t, defaultMirror().html(), "FC2-PPV-3189161"); got.Performers != nil {
			t.Errorf("page performers: got = %v, want = none", got.Performers)
		}
		f := pages(defaultMirror().html(), func() (string, bool) { return actresses("野々宮すず"), true })
		got := query(t, f)
		// Peach also keeps alias_names; a Performer has no field for them.
		if w := []source.Performer{{Name: "野々宮すず", IDs: map[string]string{"fc2cmadb": "3667"}}}; !reflect.DeepEqual(got.Performers, w) {
			t.Errorf("performers: got = %+v, want = %+v", got.Performers, w)
		}
		if w := []call{{pageURL, "https://fc2cmadb.com/", "", ""}, {pageURL, pageURL, "actresses", ""}}; !reflect.DeepEqual(f.calls, w) {
			t.Errorf("calls: got = %v, want = %v", f.calls, w)
		}
		if Config.PageLimit != 2*1024*1024 {
			t.Errorf("page limit: got = %d, want = %d", Config.PageLimit, 2*1024*1024)
		}
	})
	t.Run("test_a_failed_second_ask_keeps_everything_else_the_mirror_gave", func(t *testing.T) {
		f := pages(defaultMirror().html(), func() (string, bool) { return "", false })
		got := query(t, f)
		if got.Title != "【無】コスプレシリーズ" || got.Performers != nil {
			t.Errorf("got = %q %v, want = %q none", got.Title, got.Performers, "【無】コスプレシリーズ")
		}
		if len(f.calls) != 2 {
			t.Errorf("calls: got = %d, want = 2", len(f.calls))
		}
	})
	t.Run("test_the_second_ask_names_this_page_and_only_the_column_it_wants", func(t *testing.T) {
		h := PartialHeaders([]byte(defaultMirror().html()))
		if h["X-Inertia-Version"] != version || h["X-Inertia-Partial-Component"] != Component || h["X-Inertia-Partial-Data"] != "actresses" {
			t.Errorf("got = %v, want = version %s, component %s, data actresses", h, version, Component)
		}
	})
	t.Run("test_a_page_that_is_not_a_product_page_is_never_asked_a_second_time", func(t *testing.T) {
		m := defaultMirror()
		m.component = "Error"
		e := defaultMirror()
		e.version = ""
		for _, html := range []string{m.html(), e.html(), "<div id='app'></div>"} {
			if h := PartialHeaders([]byte(html)); h != nil {
				t.Errorf("got = %v, want = none", h)
			}
		}
		other := defaultMirror()
		other.video = "4364209"
		f := pages(other.html(), func() (string, bool) { return actresses("x"), true })
		if _, err := New().Query(context.Background(), session(f), "FC2-PPV-3189161"); err == nil {
			t.Errorf("got = no error, want = a failure")
		}
		if len(f.calls) != 1 {
			t.Errorf("calls: got = %d, want = 1", len(f.calls))
		}
	})
	t.Run("test_the_stage_names_a_woman_has_worn_are_not_more_women", func(t *testing.T) {
		found := ParseActresses([]byte(actresses("野々宮すず", "ゆうか")))
		w := []source.Performer{
			{Name: "野々宮すず", IDs: map[string]string{"fc2cmadb": "3667"}},
			{Name: "ゆうか", IDs: map[string]string{"fc2cmadb": "3668"}},
		}
		// Peach's alias_names assertions do not apply: the aliases are not kept.
		if !reflect.DeepEqual(found, w) {
			t.Errorf("got = %+v, want = %+v", found, w)
		}
		if got := ParseActresses([]byte(actresses())); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
		if got := ParseActresses([]byte("<html>429</html>")); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
	})
	t.Run("test_the_mirror_cover_points_at_the_file_itself", func(t *testing.T) {
		m := defaultMirror()
		m.image = "https://contents-thumbnail2.fc2.com/w276/" + strings.TrimPrefix(cover, "https://")
		got, _ := parse(t, m.html(), "FC2-PPV-3189161")
		if !reflect.DeepEqual(got.Covers, []string{cover}) {
			t.Errorf("got = %v, want = %v", got.Covers, []string{cover})
		}
	})
	t.Run("test_the_mirrors_own_placeholder_is_not_a_cover", func(t *testing.T) {
		m := defaultMirror()
		m.image = "/storage/images/article/no-image.jpg"
		got, _ := parse(t, m.html(), "FC2-PPV-3189161")
		if len(got.Covers) != 0 || got.Portrait || got.Title != "【無】コスプレシリーズ" {
			t.Errorf("got = %v %v %q, want = no cover and the title", got.Covers, got.Portrait, got.Title)
		}
	})
	t.Run("test_another_products_mirror_page_is_not_this_ones_data", func(t *testing.T) {
		other := defaultMirror()
		other.video = "4364209"
		for _, html := range []string{other.html(), "<div id='app'></div>"} {
			_, err := parse(t, html, "FC2-PPV-3189161")
			if got := reason(err); got != source.ReasonNotFound {
				t.Errorf("got = %q, want = %q", got, source.ReasonNotFound)
			}
		}
	})
	t.Run("test_the_two_pages_hand_back_the_same_shape", func(t *testing.T) {
		// Peach also compares the payloads' keys; the Go port's Record is one
		// struct for every site, so only the names are checked.
		if fc2.Config.Name != "fc2" || Config.Name != "fc2cmadb" {
			t.Errorf("got = %q %q, want = fc2 fc2cmadb", fc2.Config.Name, Config.Name)
		}
	})
	// tests/test_metadata_library.py
	t.Run("test_fc2cmadb_asks_a_second_time_for_the_women_that_page_holds_back", func(t *testing.T) {
		f := pages(defaultMirror().html(), func() (string, bool) {
			return `{"props": {"actresses": [{"name": "野々宮すず"}]}}`, true
		})
		got := query(t, f)
		if w := []source.Performer{{Name: "野々宮すず"}}; !reflect.DeepEqual(got.Performers, w) {
			t.Errorf("got = %+v, want = %+v", got.Performers, w)
		}
		var partial []string
		for _, c := range f.calls {
			if c.partial != "" {
				partial = append(partial, c.partial)
			}
		}
		if !reflect.DeepEqual(partial, []string{"actresses"}) {
			t.Errorf("partial asks: got = %v, want = [actresses]", partial)
		}
	})
	t.Run("test_a_silent_second_ask_costs_the_women_and_nothing_else", func(t *testing.T) {
		f := &fake{serve: func(u string, h http.Header) (string, bool) {
			return defaultMirror().html(), u == pageURL && h.Get("X-Inertia") == ""
		}}
		got := query(t, f)
		if got.Performers != nil || got.Title != "【無】コスプレシリーズ" {
			t.Errorf("got = %v %q, want = none %q", got.Performers, got.Title, "【無】コスプレシリーズ")
		}
	})
	// tests/test_scraping_access.py
	t.Run("test_the_fc2_mirror_carries_the_pasted_cookie_too", func(t *testing.T) {
		f := pages(defaultMirror().html(), func() (string, bool) { return actresses(), true })
		s := session(f)
		s.Cookies = map[string]string{"fc2cmadb": "peach_session=abc"}
		if _, err := New().Query(context.Background(), s, "FC2-PPV-3189161"); err != nil {
			t.Fatal(err)
		}
		for _, c := range f.calls {
			if c.cookie != "peach_session=abc" {
				t.Errorf("cookie: got = %q, want = %q", c.cookie, "peach_session=abc")
			}
		}
	})
}

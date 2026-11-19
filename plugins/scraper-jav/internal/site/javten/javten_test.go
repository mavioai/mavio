// Tests ported from Peach (commit 9ecef3d4): tests/test_metadata_fc2.py
// (JavtenTests, and the shared Fc2CodeTests helpers).
package javten

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const (
	original  = "https://javten.com/video/1234567/id4898837/ふたり"
	storage   = "https://storage200000.contents.fc2.com/file/393/39269295/1778420440.09.png"
	gallery   = "//contents-thumbnail2.fc2.com/w1280/storage200000.contents.fc2.com/file/393/39269295/1778420440.53.png"
	challenge = `<!DOCTYPE html><html lang="en-US"><head><title>Just a moment...</title></head><body><div id="challenge-body-text">Verifying you are human.</div></body></html>`
	search    = "https://javten.com/search?kw=4898837"
)

type fixture struct {
	video, title, address, gallery string
	noGallery                      bool
}

func tenPage(w fixture) string {
	video, title, address, pic := w.video, w.title, w.address, w.gallery
	if video == "" {
		video = "4898837"
	}
	if title == "" {
		title = "ふたりの巨乳美少女と3P。"
	}
	if address == "" {
		address = original
	}
	if pic == "" && !w.noGallery {
		pic = gallery
	}
	seller, runtime, published := "ぷにぷに製作所", "55:00", "2026-05-10T22:02:04+07:00"
	var marks strings.Builder
	for at, tag := range []string{"巨乳", "3P"} {
		fmt.Fprintf(&marks, `<a class="badge badge-primary" href="https://javten.com/tag/%d/%s/newest">%s</a>`, at, tag, tag)
	}
	picture := ""
	if pic != "" {
		picture = `<a data-fancybox="gallery" href="` + pic + `"><img data-src="` + strings.Replace(pic, "w1280", "w500", 1) + `"></a>`
	}
	return `<html><head><meta property="og:title" content="[FC2-PPV-` + video + `]` + title + `">` +
		`<meta name="description" content="[FC2-PPV-` + video + `] | ` + title + ` | By ` + seller + ` | ` + runtime + ` | Free Sample Video">` +
		`<meta property="og:url" content="` + address + `"><link rel="canonical" href="` + address + `">` +
		`<meta property="og:image" content="` + storage + `">` +
		`<meta property="videos:published_time" content="` + published + `"></head>` +
		`<body><h1 class="card-title fc2-id">FC2-PPV-` + video + `</h1><h2 class="card-title">` + title + `</h2>` +
		picture + marks.String() +
		`<a href="https://javten.com/seller/99/` + seller + `">この売り手からのすべてのビデオ</a>` +
		`<a href="https://javten.com/tw/video/1234567/id4898837/x">繁體</a></body></html>`
}

func tenResults(videos ...string) string {
	var rows strings.Builder
	for at, v := range videos {
		fmt.Fprintf(&rows, `<a href="https://javten.com/video/%d/id%s/title-%s">FC2-PPV-%s</a>`, 1000+at, v, v, v)
		fmt.Fprintf(&rows, `<a href="https://javten.com/en/video/%d/id%s/title-%s">EN</a>`, 1000+at, v, v)
	}
	return "<html><body>" + rows.String() + "<a href='https://javten.com/video/7/id7777777/about-4898837'>别的片</a></body></html>"
}

type call struct{ url, referer string }

// fake serves pages by their unescaped address, 404 for the others.
type fake struct {
	pages map[string]string
	calls []call
}

func (f *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	u, _ := url.PathUnescape(req.URL.String())
	f.calls = append(f.calls, call{u, req.Header.Get("Referer")})
	body, ok := f.pages[u]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func query(pages map[string]string) (source.Record, *fake, error) {
	f := &fake{pages: pages}
	rs, err := New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: f}}, "FC2-PPV-4898837")
	if err != nil {
		return source.Record{}, f, err
	}
	return rs[0], f, nil
}

func ten(html, code string) (source.Record, error) {
	return parse(&source.Page{URL: original, Body: []byte(html)}, code)
}

func reason(err error) source.Reason {
	if f, ok := errors.AsType[*source.Failure](err); ok {
		return f.Reason
	}
	return ""
}

func TestFc2Code(t *testing.T) {
	t.Run("test_a_ledger_code_becomes_the_shop_number_in_every_writing_it_wears", func(t *testing.T) {
		for _, code := range []string{"FC2-PPV-4364209", "FC2PPV-4364209", "fc2_ppv_4364209", "FC2 PPV 4364209", "FC2-4364209"} {
			if got := videoID(code); got != "4364209" {
				t.Errorf("videoID(%q): got = %q, want = 4364209", code, got)
			}
		}
		if got := canonicalCode("4364209"); got != "FC2-PPV-4364209" {
			t.Errorf("got = %q, want = FC2-PPV-4364209", got)
		}
	})
	t.Run("test_a_collection_part_asks_nowhere", func(t *testing.T) {
		for _, code := range []string{"FC2-PPV-3312576-1", "FC2-PPV-3312576_4", "", "ABW-358"} {
			if got := videoID(code); got != "" {
				t.Errorf("videoID(%q): got = %q, want = \"\"", code, got)
			}
			if got := searchURL(code); got != "" {
				t.Errorf("searchURL(%q): got = %q, want = \"\"", code, got)
			}
		}
	})
	t.Run("test_both_runtime_writings_read_as_minutes", func(t *testing.T) {
		for _, tt := range []struct {
			raw  string
			want float64
		}{{"41:50", 41.83}, {"1:23:45", 83.75}, {"", 0}, {"収録時間 41:50", 0}} {
			if got := runtimeMinutes(tt.raw); got != tt.want {
				t.Errorf("runtimeMinutes(%q): got = %v, want = %v", tt.raw, got, tt.want)
			}
		}
	})
}

func TestJavten(t *testing.T) {
	t.Run("test_the_work_page_gives_the_japanese_title_the_seller_the_tags_and_the_storage_originals", func(t *testing.T) {
		r, err := ten(tenPage(fixture{}), "FC2-PPV-4898837")
		if err != nil {
			t.Fatal(err)
		}
		want := source.Record{
			Source: "javten", Code: "FC2-PPV-4898837", URL: original, Title: "ふたりの巨乳美少女と3P。",
			Studio: "FC2-PPV", Label: "ぷにぷに製作所", ReleaseDate: "2026-05-10", Runtime: 55,
			Tags:   []string{"巨乳", "3P"},
			Covers: []string{storage, "https://storage200000.contents.fc2.com/file/393/39269295/1778420440.53.png"},
			IDs:    map[string]string{"fc2": "4898837"},
		}
		if !reflect.DeepEqual(r, want) {
			t.Errorf("got = %+v, want = %+v", r, want)
		}
		r, err = ten(tenPage(fixture{noGallery: true}), "FC2-PPV-4898837")
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{storage}; !reflect.DeepEqual(r.Covers, want) {
			t.Errorf("got = %v, want = %v", r.Covers, want)
		}
	})
	t.Run("test_the_search_page_gives_up_only_this_shop_numbers_japanese_page", func(t *testing.T) {
		if got, want := links(tenResults("4898837", "1111111"), "FC2-PPV-4898837"), []string{"https://javten.com/video/1000/id4898837/title-4898837"}; !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
		if got := links(tenResults("48988370"), "FC2-PPV-4898837"); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
		if got := links(tenResults("4898837"), "ORETD-615"); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
	})
	t.Run("test_a_single_hit_lands_on_the_work_page_and_a_translated_landing_fetches_the_original", func(t *testing.T) {
		r, f, err := query(map[string]string{search: tenPage(fixture{})})
		if err != nil {
			t.Fatal(err)
		}
		if got := [2]string{r.Title, r.URL}; got != [2]string{"ふたりの巨乳美少女と3P。", original} {
			t.Errorf("got = %v, want = %v", got, [2]string{"ふたりの巨乳美少女と3P。", original})
		}
		if len(f.calls) != 1 || f.calls[0].url != search {
			t.Errorf("got = %v, want = [%s]", f.calls, search)
		}
		translated := "https://javten.com/tw/video/1234567/id4898837/ふたり"
		_, f, err = query(map[string]string{search: tenPage(fixture{address: translated}), original: tenPage(fixture{})})
		if err != nil {
			t.Fatal(err)
		}
		if want := []call{{search, "https://javten.com/"}, {original, search}}; !reflect.DeepEqual(f.calls, want) {
			t.Errorf("got = %v, want = %v", f.calls, want)
		}
		_, f, err = query(map[string]string{search: tenResults("4898837"), "https://javten.com/video/1000/id4898837/title-4898837": tenPage(fixture{})})
		if err != nil {
			t.Fatal(err)
		}
		if len(f.calls) != 2 {
			t.Errorf("got = %d calls, want = 2", len(f.calls))
		}
	})
	t.Run("test_a_translated_page_is_never_read_as_the_title", func(t *testing.T) {
		_, err := ten(tenPage(fixture{address: "https://javten.com/tw/video/1234567/id4898837/x", title: "兩個巨乳美少女的3P"}), "FC2-PPV-4898837")
		if got := reason(err); got != source.ReasonParse {
			t.Errorf("got = %v, want = %v", got, source.ReasonParse)
		}
	})
	t.Run("test_a_missing_product_and_a_challenge_page_each_keep_their_tier", func(t *testing.T) {
		_, _, err := query(map[string]string{search: tenResults("1111111")})
		if got := reason(err); got != source.ReasonNotFound {
			t.Errorf("got = %v, want = %v", got, source.ReasonNotFound)
		}
		// The session reads the challenge page; parse does too, for a page
		// handed to it.
		_, _, err = query(map[string]string{search: challenge})
		if got := reason(err); got != source.ReasonChallenge {
			t.Errorf("got = %v, want = %v", got, source.ReasonChallenge)
		}
		_, err = ten(challenge, "FC2-PPV-4898837")
		if f, ok := errors.AsType[*source.Failure](err); !ok || f.Reason != source.ReasonChallenge || f.Status != 403 {
			t.Errorf("got = %v, want = cloudflare_challenge 403", err)
		}
		for _, tt := range []struct{ html, code string }{
			{tenPage(fixture{video: "48988370"}), "FC2-PPV-4898837"},
			{tenPage(fixture{}), "ORETD-615"},
		} {
			_, err := ten(tt.html, tt.code)
			if got := reason(err); got != source.ReasonNotFound {
				t.Errorf("%s: got = %v, want = %v", tt.code, got, source.ReasonNotFound)
			}
		}
	})
	t.Run("test_the_fifth_page_hands_back_the_same_shape_as_the_others", func(t *testing.T) {
		// The comparison of payload keys with fc2cmadb's has no Go
		// counterpart: every site returns a source.Record.
		if Config.Name != "javten" {
			t.Errorf("got = %q, want = javten", Config.Name)
		}
		if got, want := searchURL("FC2-PPV-4898837"), "https://javten.com/search?kw=4898837"; got != want {
			t.Errorf("got = %q, want = %q", got, want)
		}
		if got := searchURL("ORETD-615"); got != "" {
			t.Errorf("got = %q, want = \"\"", got)
		}
	})
}

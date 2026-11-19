// The cases are ported from Peach's tests/test_metadata_fc2.py
// (Fc2ppvdbTests) at commit 9ecef3d4; each is named after its Peach test
// method. Peach's leak mark and seller_url have no field in a Record, so
// their assertions are left out where noted.
package fc2ppvdb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/fc2"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const (
	dbCover = "https://d39jz7pbpqkw9s.cloudfront.net/thumbnails/48/4898837.webp"
	pageURL = "https://fc2ppv-db.com/ja/videos/4898837"
	// challenge is a Cloudflare check page.
	challenge = `<!DOCTYPE html><html lang="en-US"><head><title>Just a moment...</title></head>` +
		`<body><div id="challenge-body-text">Verifying you are human.</div></body></html>`
	// missingPage is the site's 200 page for a product it does not have.
	missingPage = "<html><head><title>404</title></head><body><main><h1>404</h1><p>ページが見つかりません</p></main></body></html>"
)

// actress is the uuid of an actress page, as measured
// 5fb206c2-f8a0-4447-8e6e-c33869f54ea3.
func actress(at int) string { return fmt.Sprintf("5fb206c2-f8a0-4447-8e6e-%012d", at) }

type db struct {
	video, title, seller, slug, sold, runtime, leaked string
	performers, tags                                  []string
}

func defaultDB() db {
	return db{
		video: "4898837", title: "ふたりの巨乳美少女と3P。", seller: "ぷにぷに製作所", slug: "punipuni",
		sold: "2026年5月10日", runtime: "55:00", leaked: "流出なし",
		performers: []string{"川北すずね"}, tags: []string{"巨乳", "3P"},
	}
}

// html is a video page: the details block is nested divs and ps; the
// promotions and related videos link actress pages too.
func (d db) html() string {
	cast := "<p>情報がありません</p>"
	if len(d.performers) > 0 {
		var b strings.Builder
		for at, name := range d.performers {
			b.WriteString(`<a href="/ja/actresses/` + actress(at) + `"><span><img alt="` + name + `" src="/a.webp"></span><span>` + name + `</span></a>`)
		}
		cast = b.String()
	}
	var marks strings.Builder
	for _, t := range d.tags {
		marks.WriteString(`<a href="/ja/videos?tags=` + t + `">` + t + `</a>`)
	}
	return `<html><head><meta name="description" content="` +
		`FC2-PPV-` + d.video + ` ` + d.title + ` - 販売者: ` + d.seller + ` / 公開日: 2026年5月9日 / 再生時間: ` + d.runtime + `">` +
		`<meta property="og:image" content="` + dbCover + `"><meta property="og:image:width" content="800"></head>` +
		`<body><nav><a href="/ja/actresses/pr-uuid">今日の女優</a></nav><main>` +
		`<h1>FC2-PPV-` + d.video + ` ` + d.title + `</h1>` +
		`<img src="` + dbCover + `" alt="">` +
		`<section><h2>動画詳細情報</h2>` +
		`<div><div><p>動画ID</p></div><div><p>` + d.video + `</p></div></div>` +
		`<div><p>販売日</p><p>` + d.sold + `</p></div>` +
		`<div><span>` + d.leaked + `</span><span>モザイクあり</span></div>` +
		`<div><div><p>出演女優</p></div><div>` + cast + `</div></div>` +
		`<div><a href="/ja/sellers/` + d.slug + `"><span><img alt="` + d.seller + `" src="/s.webp"></span>` +
		`<span><span>販売者</span><span>` + d.seller + `</span></span></a></div>` +
		`<div><div><span>タグ</span></div><div>` + marks.String() + `</div></div>` +
		`</section></main>` +
		`<aside><h2>関連動画</h2><a href="/ja/actresses/other-uuid"><span>別の人</span></a></aside>` +
		`</body></html>`
}

func parse(t *testing.T, html, code string) (source.Record, error) {
	t.Helper()
	return Parse(&source.Page{URL: pageURL, Body: []byte(html)}, code)
}

func mustParse(t *testing.T, html string) source.Record {
	t.Helper()
	r, err := parse(t, html, "FC2-PPV-4898837")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func reason(err error) source.Reason {
	if f, ok := errors.AsType[*source.Failure](err); ok {
		return f.Reason
	}
	return ""
}

type call struct{ url, referer string }

type fake struct {
	pages map[string]string
	calls []call
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls = append(f.calls, call{r.URL.String(), r.Header.Get("Referer")})
	body, ok := f.pages[r.URL.String()]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func TestDatabasePage(t *testing.T) {
	t.Run("test_the_database_page_gives_the_women_the_seller_the_date_and_the_leak_mark", func(t *testing.T) {
		// The leak mark and the seller's page are not kept.
		got := mustParse(t, defaultDB().html())
		want := source.Record{
			Source: "fc2ppvdb", Code: "FC2-PPV-4898837", URL: pageURL, Title: "ふたりの巨乳美少女と3P。",
			Performers: []source.Performer{{Name: "川北すずね", IDs: map[string]string{"fc2ppvdb": actress(0)}}},
			Studio:     fc2.Studio, Label: "ぷにぷに製作所", ReleaseDate: "2026-05-10", Runtime: 55,
			Tags: []string{"巨乳", "3P"}, IDs: map[string]string{"fc2": "4898837"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got = %+v, want = %+v", got, want)
		}
	})
	t.Run("test_the_thumbnail_is_not_handed_over_as_a_cover", func(t *testing.T) {
		if got := mustParse(t, defaultDB().html()); got.Covers != nil || got.Portrait {
			t.Errorf("got = %v, want = no cover", got.Covers)
		}
	})
	t.Run("test_only_the_cast_block_names_the_women_of_this_film", func(t *testing.T) {
		d := defaultDB()
		d.performers = []string{"A", "B"}
		w := []source.Performer{
			{Name: "A", IDs: map[string]string{"fc2ppvdb": actress(0)}},
			{Name: "B", IDs: map[string]string{"fc2ppvdb": actress(1)}},
		}
		if got := mustParse(t, d.html()).Performers; !reflect.DeepEqual(got, w) {
			t.Errorf("got = %+v, want = %+v", got, w)
		}
		d.performers = nil
		if got := mustParse(t, d.html()).Performers; got != nil {
			t.Errorf("got = %+v, want = none", got)
		}
	})
	t.Run("test_each_woman_carries_her_actress_page_id_once", func(t *testing.T) {
		d := defaultDB()
		d.performers = []string{"A", "A"}
		if got, w := mustParse(t, d.html()).Performers, []source.Performer{{Name: "A", IDs: map[string]string{"fc2ppvdb": actress(0)}}}; !reflect.DeepEqual(got, w) {
			t.Errorf("got = %+v, want = %+v", got, w)
		}
		d.performers = []string{"A"}
		odd := strings.Replace(d.html(), "/ja/actresses/"+actress(0), "/ja/actresses/a-page", 1)
		if got, w := mustParse(t, odd).Performers, []source.Performer{{Name: "A"}}; !reflect.DeepEqual(got, w) {
			t.Errorf("got = %+v, want = %+v", got, w)
		}
	})
	t.Run("test_the_sale_date_falls_back_to_the_meta_line_and_japanese_dates_read_as_iso", func(t *testing.T) {
		if got := JapaneseDate("2026年9月21日"); got != "2026-09-21" {
			t.Errorf("got = %q, want = %q", got, "2026-09-21")
		}
		if got := JapaneseDate("いつか"); got != "" {
			t.Errorf("got = %q, want = \"\"", got)
		}
		missing := strings.Replace(defaultDB().html(), "<div><p>販売日</p><p>2026年5月10日</p></div>", "", 1)
		if got := mustParse(t, missing).ReleaseDate; got != "2026-05-09" {
			t.Errorf("got = %q, want = %q", got, "2026-05-09")
		}
	})
	t.Run("test_a_missing_product_and_a_challenge_page_each_keep_their_tier", func(t *testing.T) {
		longer := defaultDB()
		longer.video = "48988370"
		for _, c := range []struct {
			html, code string
			want       source.Reason
		}{
			{missingPage, "FC2-PPV-99999999", source.ReasonNotFound},
			{longer.html(), "FC2-PPV-4898837", source.ReasonNotFound},
			{defaultDB().html(), "ORETD-615", source.ReasonNotFound},
			{challenge, "FC2-PPV-4898837", source.ReasonChallenge},
		} {
			_, err := parse(t, c.html, c.code)
			if got := reason(err); got != c.want {
				t.Errorf("%s: got = %q, want = %q", c.code, got, c.want)
			}
		}
		// The age check is the session's state, not the work missing.
		gate := &source.Page{
			URL:  "https://fc2ppv-db.com/ja/age-verify?returnTo=%2Fja%2Fvideos%2F4898837",
			Body: []byte("<html><head><title>年齢確認 | FC2PPV Database</title></head><body><h1>年齢確認</h1></body></html>"),
		}
		_, err := Parse(gate, "FC2-PPV-4898837")
		if got := reason(err); got != source.ReasonAuthRequired {
			t.Errorf("age check: got = %q, want = %q", got, source.ReasonAuthRequired)
		}
	})
	t.Run("test_the_database_is_asked_once_on_its_own_host_and_hands_back_the_same_shape", func(t *testing.T) {
		// Peach also compares the payloads' keys; the Record is one struct.
		f := &fake{pages: map[string]string{pageURL: defaultDB().html()}}
		found, err := New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: f}}, "FC2-PPV-4898837")
		if err != nil {
			t.Fatal(err)
		}
		if len(found) != 1 || found[0].Title != "ふたりの巨乳美少女と3P。" {
			t.Errorf("got = %+v, want = one record titled ふたりの巨乳美少女と3P。", found)
		}
		if w := []call{{pageURL, "https://fc2ppv-db.com/"}}; !reflect.DeepEqual(f.calls, w) {
			t.Errorf("calls: got = %v, want = %v", f.calls, w)
		}
		if Config.PageLimit != 2*1024*1024 || Config.Name != "fc2ppvdb" {
			t.Errorf("config: got = %d %q, want = %d fc2ppvdb", Config.PageLimit, Config.Name, 2*1024*1024)
		}
		if got := VideoURL("ORETD-615"); got != "" {
			t.Errorf("got = %q, want = \"\"", got)
		}
	})
}

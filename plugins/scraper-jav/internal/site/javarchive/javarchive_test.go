// Tests ported from Peach (commit 9ecef3d4): tests/test_metadata_fc2.py
// (JavArchiveTests, and Fc2CodeTests' JavArchive cases).
package javarchive

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const (
	archiveLink     = "/926949-FC2-PPV-4137487-Gカップ・脅威-マジ凄いです！脅威のパイパーGカップグラマラス!-pn.html"
	archiveTitle    = "Gカップ・脅威 マジ凄いです！脅威のパイパーGカップグラマラス!"
	archivePictures = "https://img.javstore.net/images/2023/12/26/"
	search          = "https://javarchive.com/search?q=FC2-PPV-4137487"
	repost          = "https://javarchive.com/800025-fc2ppv-4137487-離婚の後遺症で性欲が止まらない変態女-pn.html"
)

func searchPage(video string, reposted bool) string {
	heading := "FC2-PPV-" + video + " " + archiveTitle
	thumb := `<img src="` + archivePictures + video + `ps.jpg" alt="` + heading + `" loading="lazy">`
	again := ""
	if reposted {
		again = `<li><a href="/800025-fc2ppv-` + video + `-離婚の後遺症で性欲が止まらない変態女-pn.html" title="FC2PPV ` + video + ` 離婚の後遺症">转存的那一条</a></li>`
	}
	return `<ul><li><a href="/1000-featured-articles-cn.html">Featured</a></li>` +
		`<li><a href="/4-av-censored-cn.html">AV Censored</a></li></ul>` +
		`<div class="news_1n"><ul><li>` +
		`<a href="/926949-FC2-PPV-` + video + `-Gカップ・脅威-マジ凄いです！脅威のパイパーGカップグラマラス!-pn.html" title="` + heading + `">` + thumb + `</a>` +
		`</li><li>` +
		`<a href="/735702-fc2-ppv-1863914-10代美少女、圧倒的透明感のしほちゃん。-pn.html" title="FC2 PPV 1863914 10代美少女、圧倒的透明感のしほちゃん。">另一部</a>` +
		`</li>` + again + `</ul></div>`
}

type fixture struct {
	video, title, large, small, tags, release, runtime string
	noLarge, noSmall, noRows                           bool
}

func archivePage(f fixture) string {
	video := cmpOr(f.video, "4137487")
	heading := cmpOr(f.title, "FC2-PPV-"+video+" "+archiveTitle)
	large, small := cmpOr(f.large, "{root}{video}pl.jpg"), cmpOr(f.small, "{root}{video}ps.jpg")
	if f.noLarge {
		large = ""
	}
	if f.noSmall {
		small = ""
	}
	tags, release, runtime := cmpOr(f.tags, "ハメ撮り｜素人｜爆乳"), cmpOr(f.release, "2023/11/21"), cmpOr(f.runtime, "50:03")
	if f.noRows {
		tags, release, runtime = "", "", ""
	}
	fill := strings.NewReplacer("{root}", archivePictures, "{video}", video)
	l := archiveLink
	if video != "4137487" {
		l = "/926949-FC2-PPV-" + video + "-x-pn.html"
	}
	var slots string
	if large != "" {
		slots += `<div class="fisrst_sc"><img src="` + fill.Replace(large) + `" alt="` + heading + `" /></div>`
	}
	if small != "" {
		slots += `<img itemprop="image" src="` + fill.Replace(small) + `" alt="` + heading + `">`
	}
	var rows string
	for _, r := range [][2]string{{"标签", tags}, {"日期", release}, {"时长", runtime}} {
		if r[1] != "" {
			rows += r[0] + "：" + r[1] + " <br class='a5555' />"
		}
	}
	return `<head><meta name="description" content="商品名称：FC2-PPV-` + video + ` ` + archiveTitle + ` 标签：ハメ撮り｜素人｜S級..." /></head>` +
		`<div class="menudd"><h1><a href="` + l + `" title="` + heading + `">` + heading + `</a></h1></div>` +
		`<div class="news"><div class="first_des">` + heading + `</div>` + slots +
		`商品名称：` + heading + ` <br class='a5555' />` + rows +
		`Original version: <a href="` + archivePictures + `ARCHIVE-FC2PPV-` + video + `_s.jpg">CLICK HERE!</a>` +
		`<img src="` + archivePictures + `fc2ppv-` + video + `_s.jpg" alt="` + heading + `" />` +
		`<div class="downloads">https://rapidgator.net/file/deadbeef/x.mp4.html</div></div>`
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

type call struct{ url, referer string }

// fake serves pages by their unescaped address, 404 for the others, or
// status for every one.
type fake struct {
	pages  map[string]string
	status int
	calls  []call
}

func (f *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	u, _ := url.PathUnescape(req.URL.String())
	f.calls = append(f.calls, call{u, req.Header.Get("Referer")})
	body, ok := f.pages[u]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	if f.status != 0 {
		status = f.status
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func records(f *fake, code string) ([]source.Record, error) {
	return New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: f}}, code)
}

func archive(t *testing.T, html, code string) source.Record {
	t.Helper()
	r, err := parse(&source.Page{URL: "https://example.test/", Body: []byte(html)}, code)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return r
}

func reason(err error) source.Reason {
	if f, ok := errors.AsType[*source.Failure](err); ok {
		return f.Reason
	}
	return ""
}

func TestFc2Code(t *testing.T) {
	t.Run("test_a_collection_part_asks_nowhere", func(t *testing.T) {
		for _, code := range []string{"FC2-PPV-3312576-1", "FC2-PPV-3312576_4", "", "ABW-358"} {
			if got := searchURL(code); got != "" {
				t.Errorf("searchURL(%q): got = %q, want = \"\"", code, got)
			}
		}
	})
	t.Run("test_a_code_without_a_shop_number_fails_every_site_before_any_request", func(t *testing.T) {
		f := &fake{}
		_, err := records(f, "FC2-PPV-3312576-1")
		if got := reason(err); got != source.ReasonNotFound {
			t.Errorf("got = %v, want = %v", got, source.ReasonNotFound)
		}
		if len(f.calls) != 0 {
			t.Errorf("got = %v, want = no requests", f.calls)
		}
	})
}

func TestJavArchive(t *testing.T) {
	t.Run("test_the_search_page_gives_up_the_link_that_carries_this_shop_number", func(t *testing.T) {
		for _, code := range []string{"FC2-PPV-4137487", "fc2ppv4137487"} {
			if got := links(searchPage("4137487", false), code); !reflect.DeepEqual(got, []string{archiveLink}) {
				t.Errorf("%s: got = %v, want = %v", code, got, []string{archiveLink})
			}
		}
	})
	t.Run("test_a_longer_number_that_merely_starts_the_same_is_not_this_one", func(t *testing.T) {
		for _, tt := range []struct{ page, code string }{
			{searchPage("41374870", false), "FC2-PPV-4137487"},
			{searchPage("4137487", false), "FC2-PPV-9999999"},
			{searchPage("4137487", false), "ORETD-615"},
		} {
			if got := links(tt.page, tt.code); len(got) != 0 {
				t.Errorf("%s: got = %v, want = none", tt.code, got)
			}
		}
	})
	t.Run("test_one_search_page_holds_several_works_and_each_code_finds_its_own", func(t *testing.T) {
		page := searchPage("4137487", false)
		if got := links(page, "FC2-PPV-1863914"); len(got) == 0 || !strings.HasPrefix(got[0], "/735702-") {
			t.Errorf("got = %v, want = /735702-…", got)
		}
		if got := links(page, "FC2-PPV-4137487"); len(got) == 0 || !strings.HasPrefix(got[0], "/926949-") {
			t.Errorf("got = %v, want = /926949-…", got)
		}
	})
	t.Run("test_every_repost_of_the_same_work_is_handed_over", func(t *testing.T) {
		var got []string
		for _, l := range links(searchPage("4137487", true), "FC2-PPV-4137487") {
			got = append(got, strings.SplitN(l, "-", 2)[0])
		}
		if want := []string{"/926949", "/800025"}; !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
	})
	t.Run("test_every_repost_becomes_its_own_record_and_a_dead_one_is_skipped", func(t *testing.T) {
		both := &fake{pages: map[string]string{
			search: searchPage("4137487", true), "https://javarchive.com" + archiveLink: archivePage(fixture{}),
			repost: archivePage(fixture{large: "{root}FC2PPV-{video}.jpg", noSmall: true}),
		}}
		found, err := records(both, "FC2-PPV-4137487")
		if err != nil {
			t.Fatal(err)
		}
		var covers [][]string
		for _, r := range found {
			covers = append(covers, r.Covers)
		}
		if want := [][]string{{archivePictures + "4137487pl.jpg", archivePictures + "4137487ps.jpg"}, {archivePictures + "FC2PPV-4137487.jpg"}}; !reflect.DeepEqual(covers, want) {
			t.Errorf("got = %v, want = %v", covers, want)
		}
		referer := "https://javarchive.com/"
		if want := []call{{search, referer}, {"https://javarchive.com" + archiveLink, referer}, {repost, referer}}; !reflect.DeepEqual(both.calls, want) {
			t.Errorf("got = %v, want = %v", both.calls, want)
		}
		if Config.PageLimit != 2<<20 {
			t.Errorf("got = %d, want = %d", Config.PageLimit, 2<<20)
		}
		one := &fake{pages: map[string]string{search: searchPage("4137487", true), repost: archivePage(fixture{})}}
		if found, err := records(one, "FC2-PPV-4137487"); err != nil || len(found) != 1 {
			t.Errorf("got = %d records, %v, want = 1", len(found), err)
		}
		stray := &fake{pages: map[string]string{search: searchPage("4137487", true), repost: archivePage(fixture{video: "4364209"})}}
		if _, err := records(stray, "FC2-PPV-4137487"); reason(err) != source.ReasonNotFound {
			t.Errorf("got = %v, want = not_found", err)
		}
	})
	t.Run("test_a_search_without_this_shop_number_is_absent_and_a_refusal_keeps_its_tier", func(t *testing.T) {
		if _, err := records(&fake{pages: map[string]string{search: searchPage("41374870", false)}}, "FC2-PPV-4137487"); reason(err) != source.ReasonNotFound {
			t.Errorf("got = %v, want = not_found", err)
		}
		_, err := records(&fake{status: http.StatusForbidden}, "FC2-PPV-4137487")
		if got := reason(err); got != source.ReasonAuthRequired || !strings.Contains(err.Error(), "HTTP 403") {
			t.Errorf("got = %v, want = auth_required: HTTP 403", err)
		}
	})
	t.Run("test_the_archive_page_gives_the_title_without_the_code_in_front_of_it", func(t *testing.T) {
		r := archive(t, archivePage(fixture{}), "FC2-PPV-4137487")
		got := []string{r.Title, r.Code, r.IDs["fc2"], r.Studio, r.URL}
		want := []string{archiveTitle, "FC2-PPV-4137487", "4137487", "FC2-PPV", "https://javarchive.com" + archiveLink}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
		if got := archive(t, archivePage(fixture{title: "FC2PPV 4137487 素顔"}), "FC2-PPV-4137487").Title; got != "素顔" {
			t.Errorf("got = %q, want = 素顔", got)
		}
	})
	t.Run("test_the_whole_payload_matches_the_snapshot_shape_key_by_key", func(t *testing.T) {
		want := source.Record{
			Source: "javarchive", Code: "FC2-PPV-4137487", URL: "https://javarchive.com" + archiveLink,
			Title: archiveTitle, Studio: "FC2-PPV", ReleaseDate: "2023-11-21", Runtime: 50.05,
			Tags:   []string{"ハメ撮り", "素人", "爆乳"},
			Covers: []string{archivePictures + "4137487pl.jpg", archivePictures + "4137487ps.jpg"},
			IDs:    map[string]string{"fc2": "4137487"},
		}
		if r := archive(t, archivePage(fixture{}), "FC2-PPV-4137487"); !reflect.DeepEqual(r, want) {
			t.Errorf("got = %+v, want = %+v", r, want)
		}
	})
	t.Run("test_the_cover_is_read_from_its_slot_whatever_the_transferrer_named_the_file", func(t *testing.T) {
		tests := []struct {
			f    fixture
			want []string
		}{
			{fixture{}, []string{archivePictures + "4137487pl.jpg", archivePictures + "4137487ps.jpg"}},
			{fixture{large: "{root}FC2PPV-{video}.jpg", small: "{root}FC2PPV{video}-2.jpg"}, []string{archivePictures + "FC2PPV-4137487.jpg", archivePictures + "FC2PPV4137487-2.jpg"}},
			{fixture{noLarge: true}, []string{archivePictures + "4137487ps.jpg"}},
			{fixture{noLarge: true, noSmall: true}, nil},
		}
		for _, tt := range tests {
			if got := archive(t, archivePage(tt.f), "FC2-PPV-4137487").Covers; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%+v: got = %v, want = %v", tt.f, got, tt.want)
			}
		}
	})
	t.Run("test_the_stitched_preview_is_never_a_cover", func(t *testing.T) {
		if got := archive(t, archivePage(fixture{noLarge: true, noSmall: true}), "FC2-PPV-4137487").Covers; len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
		for _, c := range archive(t, archivePage(fixture{}), "FC2-PPV-4137487").Covers {
			if strings.Contains(c, "_s.jpg") {
				t.Errorf("got = %v, want = no _s.jpg", c)
			}
		}
	})
	t.Run("test_the_body_block_gives_up_the_tags_the_date_and_the_runtime", func(t *testing.T) {
		r := archive(t, archivePage(fixture{}), "FC2-PPV-4137487")
		got := []any{r.Tags, r.ReleaseDate, r.Runtime}
		if want := []any{[]string{"ハメ撮り", "素人", "爆乳"}, "2023-11-21", 50.05}; !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
	})
	t.Run("test_an_empty_block_stays_empty_instead_of_taking_the_truncated_meta_line", func(t *testing.T) {
		bare := archive(t, archivePage(fixture{noRows: true}), "FC2-PPV-4137487")
		if got := []any{bare.Tags, bare.ReleaseDate, bare.Runtime}; !reflect.DeepEqual(got, []any{[]string{}, "", 0.0}) {
			t.Errorf("got = %#v, want = [[] \"\" 0]", got)
		}
		if got := archive(t, archivePage(fixture{tags: "--"}), "FC2-PPV-4137487").Tags; !reflect.DeepEqual(got, []string{}) {
			t.Errorf("got = %#v, want = []string{}", got)
		}
	})
	t.Run("test_another_products_archive_page_is_not_this_ones_data", func(t *testing.T) {
		for _, tt := range []struct{ html, code string }{
			{archivePage(fixture{video: "4364209"}), "FC2-PPV-4137487"},
			{"<div class='news'></div>", "FC2-PPV-4137487"},
			{archivePage(fixture{}), "ORETD-615"},
		} {
			_, err := parse(&source.Page{URL: "https://example.test/", Body: []byte(tt.html)}, tt.code)
			if got := reason(err); got != source.ReasonNotFound {
				t.Errorf("%s %.40s: got = %v, want = %v", tt.code, tt.html, got, source.ReasonNotFound)
			}
		}
	})
	t.Run("test_the_third_page_hands_back_the_same_shape_as_the_first_two", func(t *testing.T) {
		// The comparison of payload keys with fc2cmadb's and FC2PPV-DB's has
		// no Go counterpart: every site returns a source.Record.
		if Config.Name != "javarchive" {
			t.Errorf("got = %q, want = javarchive", Config.Name)
		}
		if got, want := searchURL("FC2-PPV-4137487"), search; got != want {
			t.Errorf("got = %q, want = %q", got, want)
		}
		if got := searchURL("ORETD-615"); got != "" {
			t.Errorf("got = %q, want = \"\"", got)
		}
	})
}

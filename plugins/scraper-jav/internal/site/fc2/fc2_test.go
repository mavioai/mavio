// The cases are ported from Peach's tests/test_metadata_fc2.py (Fc2CodeTests
// and Fc2ShopPageTests) at commit 9ecef3d4; each is named after its Peach
// test method.
package fc2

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

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const (
	cover = "https://storage92000.contents.fc2.com/file/261/26076760/1711813737.76.jpg"
	title = "みお(19)可愛い巨乳JDの初アナル貫通動画"
)

type shop struct {
	video, title, image, slug, seller, sold, runtime string
	tags                                             []string
}

func defaultShop() shop {
	return shop{
		video: "4364209", title: title, image: cover, slug: "otonakamenz", seller: "大人仮面Z",
		sold: "2024/03/31", runtime: "41:50", tags: []string{"おっぱい", "お尻", "素人"},
	}
}

// html is the parts of a product page the parser uses, marked up as on the
// site.
func (s shop) html() string {
	product, _ := json.Marshal(map[string]any{
		"@type": "Product", "@id": "article:" + s.video, "sku": s.video, "name": s.title,
		"description": "本編と別アングルの2本立て。",
		"image":       map[string]any{"url": s.image, "@type": "ImageObject"},
		"brand":       map[string]any{"name": nil, "url": "https://adult.contents.fc2.com/users/" + s.slug + "/", "@type": "Brand"},
	})
	var links strings.Builder
	for _, t := range s.tags {
		links.WriteString(`<a class="tag tagTag" href="/search/?tag=x">` + t + `</a>`)
	}
	return `<script type="application/ld+json">{"@type": "BreadcrumbList"}</script>` +
		`<script type="application/ld+json">` + string(product) + `</script>` +
		`<div class="items_article_headerInfo"><h3>` + s.title + `</h3>` +
		`<a href="https://adult.contents.fc2.com/users/` + s.slug + `/">` + s.seller + `</a></div>` +
		`<p class="items_article_info">` + s.runtime + `</p>` +
		`<div class="items_article_Releasedate"><p>販売日 : ` + s.sold + `</p></div>` +
		`<section class="items_article_TagArea"><h3>商品タグ</h3>` + links.String() + `</section>`
}

// gonePage is a delisted product: still 200, without the Product.
const gonePage = `<script type="application/ld+json">{"@type": "BreadcrumbList"}</script>` +
	`<div class="items_notfound"><h3>見つかりませんでした</h3></div>`

func parse(t *testing.T, html, code string) (source.Record, error) {
	t.Helper()
	return Parse(&source.Page{URL: "https://example.test/", Body: []byte(html)}, code)
}

type call struct{ url, referer string }

// fake serves pages by URL, 404 for the others, and records the calls.
type fake struct {
	pages map[string]string
	calls []call
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.PathUnescape(r.URL.String())
	f.calls = append(f.calls, call{u, r.Header.Get("Referer")})
	body, ok := f.pages[u]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func session(f *fake) *source.Session { return &source.Session{HTTP: &http.Client{Transport: f}} }

func reason(err error) source.Reason {
	if f, ok := errors.AsType[*source.Failure](err); ok {
		return f.Reason
	}
	return ""
}

func TestCodes(t *testing.T) {
	t.Run("test_a_ledger_code_becomes_the_shop_number_in_every_writing_it_wears", func(t *testing.T) {
		for _, code := range []string{"FC2-PPV-4364209", "FC2PPV-4364209", "fc2_ppv_4364209", "FC2 PPV 4364209", "FC2-4364209"} {
			if got := VideoID(code); got != "4364209" {
				t.Errorf("VideoID(%q): got = %q, want = %q", code, got, "4364209")
			}
		}
		if got := CanonicalCode("4364209"); got != "FC2-PPV-4364209" {
			t.Errorf("got = %q, want = %q", got, "FC2-PPV-4364209")
		}
		if got, want := ArticleURL("FC2PPV-4364209"), "https://adult.contents.fc2.com/article/4364209/"; got != want {
			t.Errorf("got = %q, want = %q", got, want)
		}
	})
	t.Run("test_a_collection_part_asks_nowhere", func(t *testing.T) {
		for _, code := range []string{"FC2-PPV-3312576-1", "FC2-PPV-3312576_4", "", "ABW-358"} {
			if got := VideoID(code); got != "" {
				t.Errorf("VideoID(%q): got = %q, want = \"\"", code, got)
			}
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
	t.Run("test_both_runtime_writings_read_as_minutes", func(t *testing.T) {
		for _, c := range []struct {
			in   string
			want float64
		}{{"41:50", 41.83}, {"1:23:45", 83.75}, {"", 0}, {"収録時間 41:50", 0}} {
			if got := RuntimeMinutes(c.in); got != c.want {
				t.Errorf("RuntimeMinutes(%q): got = %v, want = %v", c.in, got, c.want)
			}
		}
	})
}

func TestShopPage(t *testing.T) {
	want := source.Record{
		Source: "fc2", Code: "FC2-PPV-4364209", URL: "https://adult.contents.fc2.com/article/4364209/",
		Title: title, Overview: "本編と別アングルの2本立て。", Studio: Studio, Label: "大人仮面Z",
		ReleaseDate: "2024-03-31", Runtime: 41.83, Tags: []string{"おっぱい", "お尻", "素人"},
		Covers: []string{cover}, Portrait: true, IDs: map[string]string{"fc2": "4364209"},
	}
	t.Run("test_the_shop_page_gives_every_field_the_review_card_shows", func(t *testing.T) {
		got, err := parse(t, defaultShop().html(), "FC2-PPV-4364209")
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct{ name, got, want string }{
			{"code", got.Code, "FC2-PPV-4364209"},
			{"content_id", got.IDs["fc2"], "4364209"},
			{"url", got.URL, want.URL},
			{"title", got.Title, title},
			{"release_date", got.ReleaseDate, "2024-03-31"},
			{"maker", got.Studio, Studio},
			{"label", got.Label, "大人仮面Z"},
		} {
			if c.got != c.want {
				t.Errorf("%s: got = %q, want = %q", c.name, c.got, c.want)
			}
		}
		if got.Runtime != 41.83 {
			t.Errorf("runtime: got = %v, want = 41.83", got.Runtime)
		}
		if !reflect.DeepEqual(got.Tags, want.Tags) || !reflect.DeepEqual(got.Covers, want.Covers) {
			t.Errorf("tags, covers: got = %v %v, want = %v %v", got.Tags, got.Covers, want.Tags, want.Covers)
		}
	})
	t.Run("test_the_whole_payload_matches_the_snapshot_shape_key_by_key", func(t *testing.T) {
		got, err := parse(t, defaultShop().html(), "FC2-PPV-4364209")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got = %+v, want = %+v", got, want)
		}
	})
	t.Run("test_the_shop_page_names_no_performers", func(t *testing.T) {
		got, _ := parse(t, defaultShop().html(), "FC2-PPV-4364209")
		if got.Performers != nil {
			t.Errorf("got = %v, want = none", got.Performers)
		}
	})
	t.Run("test_another_products_page_is_not_this_ones_data", func(t *testing.T) {
		s := defaultShop()
		s.video = "4470851"
		_, err := parse(t, s.html(), "FC2-PPV-4364209")
		if got := reason(err); got != source.ReasonNotFound {
			t.Errorf("got = %q, want = %q", got, source.ReasonNotFound)
		}
	})
	t.Run("test_a_delisted_product_reads_as_absent_not_as_a_broken_page", func(t *testing.T) {
		_, err := parse(t, gonePage, "FC2-PPV-4364209")
		if got := reason(err); got != source.ReasonNotFound {
			t.Errorf("got = %q, want = %q", got, source.ReasonNotFound)
		}
	})
	t.Run("test_a_seller_without_a_name_keeps_the_page_that_identifies_it", func(t *testing.T) {
		s := defaultShop()
		s.seller = ""
		html := strings.Replace(s.html(), `<a href="https://adult.contents.fc2.com/users/otonakamenz/"></a>`, "", 1)
		got, err := parse(t, html, "FC2-PPV-4364209")
		if err != nil {
			t.Fatal(err)
		}
		if w := "https://adult.contents.fc2.com/users/otonakamenz/"; got.Label != w {
			t.Errorf("got = %q, want = %q", got.Label, w)
		}
	})
	t.Run("test_the_shop_is_asked_once_on_its_own_host_with_the_fc2_page_limit", func(t *testing.T) {
		u := "https://adult.contents.fc2.com/article/4364209/"
		f := &fake{pages: map[string]string{u: defaultShop().html()}}
		found, err := New().Query(context.Background(), session(f), "FC2-PPV-4364209")
		if err != nil {
			t.Fatal(err)
		}
		if len(found) != 1 || found[0].Title != title {
			t.Errorf("got = %+v, want = one record titled %q", found, title)
		}
		if w := []call{{u, "https://adult.contents.fc2.com/"}}; !reflect.DeepEqual(f.calls, w) {
			t.Errorf("calls: got = %v, want = %v", f.calls, w)
		}
		if Config.PageLimit != 2*1024*1024 {
			t.Errorf("page limit: got = %d, want = %d", Config.PageLimit, 2*1024*1024)
		}
	})
}

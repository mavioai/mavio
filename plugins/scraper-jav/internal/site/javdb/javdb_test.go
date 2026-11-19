// Tests ported from Peach (commit 9ecef3d4): tests/test_community_catalog.py
// (CommunityCatalogTests' javdb cases, PublicSourceTests),
// tests/test_metadata_sources.py (JavDBResourceTests),
// tests/test_scraping_access.py (the suspended-account case),
// tests/test_javdb_public.py and tests/test_javdb_cn_names.py.
package javdb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const (
	title        = "涼森れむ流 HOW TO SEX！！"
	coverURL     = "https://c0.jdbstatic.com/covers/zb/Zb7mX.jpg"
	searchURL    = "https://javdb.com/search?q=ABW-358&f=all"
	detailURL    = "https://javdb.com/v/Zb7mX?locale=zh"
	loginPage    = "<title>登入 | JavDB</title>"
	coverTag     = `<div class="column column-video-cover"><img class="video-cover" width="600" height="404" fetchpriority="high" src="` + coverURL + `" /></div>`
	coverEarlier = `<img src="` + coverURL + `" class="video-cover" alt="">`
	results      = `<a href="/v/Q1" class="box" title="別"><div class="video-title"><strong>ABW-3580</strong></div></a>` +
		`<a href="/v/Zb7mX" class="box" title="涼森れむ流"><div class="video-title"><strong>ABW-358</strong> ` + title + `</div></a>`
	workPage = `<strong class="current-title">` + title + `</strong>` + coverTag +
		`<div class="panel-block first-block"><strong>番號:</strong>&nbsp;<span class="value"><a href="/video_codes/ABW">ABW</a>-358</span></div>` +
		`<div class="panel-block"><strong>日期:</strong>&nbsp;<span class="value">2023-05-23</span></div>` +
		`<div class="panel-block"><strong>時長:</strong>&nbsp;<span class="value"> 210 分鍾</span></div>` +
		`<div class="panel-block"><strong>片商:</strong>&nbsp;<span class="value"><a href="/makers/x">PRESTIGE,プレステージ</a></span></div>` +
		`<div class="panel-block"><strong>演員:</strong>&nbsp;<span class="value"><a href="/actors/a" class="actor-female">涼森れむ</a><a href="/actors/b">男優</a></span></div>`
)

type fake struct {
	pages  map[string]string
	status int
	calls  []string
}

func (f *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL.String()
	f.calls = append(f.calls, u)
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

func session(pages map[string]string) (*source.Session, *fake) {
	f := &fake{pages: pages}
	return &source.Session{HTTP: &http.Client{Transport: f}}, f
}

func query(t *testing.T, pages map[string]string) (source.Record, error) {
	t.Helper()
	ss, _ := session(pages)
	rs, err := New().Query(context.Background(), ss, "ABW-358")
	if err != nil {
		return source.Record{}, err
	}
	return rs[0], nil
}

func reason(err error) source.Reason {
	if f, ok := errors.AsType[*source.Failure](err); ok {
		return f.Reason
	}
	return ""
}

func parse(t *testing.T, u, html, code string) source.Record {
	t.Helper()
	r, err := Parse(&source.Page{URL: u, Body: []byte(html)}, code)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return r
}

var cast = []source.Performer{
	{Name: "涼森れむ", IDs: map[string]string{"javdb": "a"}, Thumb: cdn + "avatars/a/a.jpg"},
	{Name: "男優", IDs: map[string]string{"javdb": "b"}, Thumb: cdn + "avatars/b/b.jpg", Male: true},
}

func TestCommunityCatalog(t *testing.T) {
	pages := map[string]string{searchURL: results, detailURL: workPage}
	t.Run("test_javdb_opens_the_exact_code_and_keeps_the_japanese_maker", func(t *testing.T) {
		r, err := query(t, pages)
		if err != nil {
			t.Fatal(err)
		}
		got := []any{r.Code, r.Title, r.Studio, r.ReleaseDate, r.Runtime, r.URL, r.Covers}
		want := []any{"ABW-358", title, "プレステージ", "2023-05-23", 210.0, "https://javdb.com/v/Zb7mX", []string{coverURL}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
		// Peach leaves the men out; the port keeps them, marked Male.
		if !reflect.DeepEqual(r.Performers, cast) {
			t.Errorf("got = %+v, want = %+v", r.Performers, cast)
		}
	})
	t.Run("test_javdb_reads_the_cover_whichever_side_of_the_class_the_src_sits", func(t *testing.T) {
		earlier := strings.Replace(workPage, coverTag, coverEarlier, 1)
		if earlier == workPage {
			t.Fatal("the two writings must differ")
		}
		for _, page := range []string{workPage, earlier} {
			r, err := query(t, map[string]string{searchURL: results, detailURL: page})
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{coverURL}; !reflect.DeepEqual(r.Covers, want) {
				t.Errorf("got = %v, want = %v", r.Covers, want)
			}
		}
	})
	t.Run("test_javdb_reads_the_actor_id_whichever_side_of_the_class_it_sits", func(t *testing.T) {
		tests := []struct {
			html string
			want []source.Performer
		}{
			{`<a class="actor-female" href="/actors/z9">葵いぶき</a>`, []source.Performer{{Name: "葵いぶき", IDs: map[string]string{"javdb": "z9"}, Thumb: cdn + "avatars/z9/z9.jpg"}}},
			{`<a class="actor-female">名字没挂链接</a>`, []source.Performer{{Name: "名字没挂链接"}}},
		}
		for _, tt := range tests {
			if got := performers(tt.html); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("performers(%q): got = %+v, want = %+v", tt.html, got, tt.want)
			}
		}
	})
	t.Run("test_javdb_categories_keep_source_words_in_the_shared_record_and_snapshot", func(t *testing.T) {
		categories := `<div class="panel-block"><strong>類別:</strong><span class="value">` +
			`<a href="/tags/a"> 高跟鞋 </a><a href="/tags/b"><b>絲襪</b></a>` +
			`<a href="/tags/c">アナル</a><a href="/tags/d">未收录分類</a>` +
			`<a href="/tags/a">高跟鞋</a><a href="/tags/empty"> </a></span></div>`
		page := workPage + categories
		r := parse(t, "https://javdb.com/v/Zb7mX", page, "ABW-358")
		want := []string{"高跟鞋", "絲襪", "アナル", "未收录分類"}
		if !reflect.DeepEqual(r.Tags, want) {
			t.Errorf("got = %v, want = %v", r.Tags, want)
		}
		q, err := query(t, map[string]string{searchURL: results, detailURL: page})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(q, r) {
			t.Errorf("got = %+v, want = %+v", q, r)
		}
	})
	t.Run("test_javdb_empty_categories_are_an_empty_genres_snapshot", func(t *testing.T) {
		empty := `<div class="panel-block"><strong>類別:</strong><span class="value"><a href="/tags/empty"> </a></span></div>`
		for _, extra := range []string{"", empty} {
			r := parse(t, "https://javdb.com/v/Zb7mX", workPage+extra, "ABW-358")
			if r.Tags == nil || len(r.Tags) != 0 {
				t.Errorf("got = %#v, want = []string{}", r.Tags)
			}
		}
	})
	t.Run("test_javdb_reports_a_missing_code_and_a_login_wall_differently", func(t *testing.T) {
		_, err := query(t, map[string]string{searchURL: strings.Replace(results, "<strong>ABW-358</strong>", "<strong>ABW-359</strong>", 1)})
		if got := reason(err); got != source.ReasonNotFound {
			t.Errorf("got = %v, want = %v", got, source.ReasonNotFound)
		}
		_, err = query(t, map[string]string{searchURL: loginPage})
		if got := reason(err); got != source.ReasonAuthRequired {
			t.Errorf("got = %v, want = %v", got, source.ReasonAuthRequired)
		}
	})
	t.Run("test_javdb_payload_equals_the_snapshot_shape_field_for_field", func(t *testing.T) {
		want := source.Record{
			Source: "javdb", Code: "ABW-358", URL: "https://javdb.com/v/Zb7mX", Title: title,
			Performers: cast, Studio: "プレステージ", ReleaseDate: "2023-05-23", Runtime: 210,
			Tags: []string{}, Covers: []string{coverURL}, IDs: map[string]string{"javdb": "Zb7mX"},
		}
		r, err := query(t, pages)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(r, want) {
			t.Errorf("got = %+v, want = %+v", r, want)
		}
		if p := parse(t, "https://javdb.com/v/Zb7mX", workPage, "ABW-358"); !reflect.DeepEqual(p, want) {
			t.Errorf("got = %+v, want = %+v", p, want)
		}
	})
	t.Run("test_the_two_sites_report_failures_through_the_shared_reason_table", func(t *testing.T) {
		_, err := query(t, map[string]string{searchURL: loginPage})
		if got := reason(err); got != source.ReasonAuthRequired {
			t.Errorf("got = %v, want = %v", got, source.ReasonAuthRequired)
		}
		_, err = query(t, map[string]string{searchURL: results})
		if got := fmt.Sprint(reason(err), " ", err); got != "not_found not_found: HTTP 404" {
			t.Errorf("got = %v, want = not_found not_found: HTTP 404", got)
		}
		mismatched := strings.Replace(workPage, `<a href="/video_codes/ABW">ABW</a>-358`, `<a href="/video_codes/ABW">ABW</a>-359`, 1)
		_, err = Parse(&source.Page{URL: "https://javdb.com/v/Zb7mX", Body: []byte(mismatched)}, "ABW-358")
		if got := reason(err); got != source.ReasonParse {
			t.Errorf("got = %v, want = %v", got, source.ReasonParse)
		}
	})
}

func TestPublicSource(t *testing.T) {
	for _, name := range []string{
		"test_public_record_has_the_page_snapshot_shape_and_page_genre_words",
		"test_an_unknown_genre_id_withholds_tags_instead_of_guessing",
		"test_fc2_seller_is_evidence_label_not_studio",
		"test_query_maps_public_answers_without_holding_the_page_cooldown",
		"test_query_reads_the_detail_page_when_the_api_cannot_answer",
	} {
		t.Run(name, func(t *testing.T) {
			t.Skip("JavDB's signed anonymous API (JavDBPublicSource) is not ported; the port reads the detail page")
		})
	}
}

func TestJavDBResource(t *testing.T) {
	const codePanel = `<div class="panel-block"><strong>番號:</strong><span class="value">MIKR-023</span></div>`
	t.Run("test_title_projection_accepts_original_only_display_only_and_english_original", func(t *testing.T) {
		tests := []struct{ html, title, zh string }{
			{`<span class="origin-title">日本語原題</span>`, "日本語原題", ""},
			{`<strong class="current-title">仅显示标题</strong>`, "仅显示标题", ""},
			{`<strong class="current-title">译文</strong><span class="origin-title">Original *Title*</span>`, "Original *Title*", "译文"},
		}
		for _, tt := range tests {
			r := parse(t, "https://javdb.com/v/XeYkdb", tt.html+codePanel, "MIKR-023")
			if got := [2]string{r.Title, r.TitleZH}; got != [2]string{tt.title, tt.zh} {
				t.Errorf("%s: got = %v, want = %v", tt.html, got, [2]string{tt.title, tt.zh})
			}
		}
	})
	t.Run("test_original_title_is_separate_from_localized_display_and_keeps_source_identity", func(t *testing.T) {
		html := `<strong class="current-title">自动翻译标题</strong>
        <span class="origin-title" style="display:none">Original *A* **j*yqy*pq* 日本語</span>` + codePanel
		r := parse(t, "https://javdb.com/v/XeYkdb", html, "MIKR-023")
		got := []string{r.Title, r.TitleZH, r.IDs["javdb"]}
		want := []string{"Original *A* **j*yqy*pq* 日本語", "自动翻译标题", "XeYkdb"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
	})
	card := func(id string) string {
		return `<a href="/v/` + id + `" class="box" title="film"><strong>MIKR-023</strong></a>`
	}
	search := "https://javdb.com/search?q=MIKR-023&f=all"
	t.Run("test_same_number_different_source_ids_are_not_selected_by_search_order", func(t *testing.T) {
		for _, ids := range [][2]string{{"XeYkdb", "MO50k"}, {"MO50k", "XeYkdb"}} {
			ss, f := session(map[string]string{search: card(ids[0]) + card(ids[1])})
			_, err := New().Query(context.Background(), ss, "MIKR-023")
			if got := reason(err); got != source.ReasonParse || !strings.Contains(err.Error(), "identity ambiguous") {
				t.Errorf("%v: got = %v, want = parse_error identity ambiguous", ids, err)
			}
			if len(f.calls) != 1 {
				t.Errorf("got = %d calls, want = 1", len(f.calls))
			}
		}
	})
	t.Run("test_repeated_card_for_one_source_id_is_not_a_second_work", func(t *testing.T) {
		ss, _ := session(map[string]string{search: card("XeYkdb") + card("XeYkdb"), "https://javdb.com/v/XeYkdb?locale=zh": codePanel})
		rs, err := New().Query(context.Background(), ss, "MIKR-023")
		if err != nil {
			t.Fatal(err)
		}
		if got, want := rs[0].URL, "https://javdb.com/v/XeYkdb"; got != want {
			t.Errorf("got = %v, want = %v", got, want)
		}
	})
	t.Run("test_categories_keep_raw_words_and_deduplicate_links_after_identity_check", func(t *testing.T) {
		// The mapping of the words to Peach's taxonomy (extract_peach_fields)
		// is not the site's; only the raw words and the identity are checked.
		html := `<div class="panel-block"><strong>番號:</strong><span class="value">ABW-220</span></div>
        <div class="panel-block"><strong>類別:</strong><span class="value">
        <a href="/tags?c=1">高跟鞋</a><a href="/tags?c=2">絲襪、過膝襪</a>
        <a href="/tags?c=3"><b>尚未收錄的分類</b></a><a href="/tags?c=1">高跟鞋</a>
        <a href="/tags?c=4">單體作品</a></span></div>`
		r := parse(t, "https://javdb.com/v/demo", html, "ABW-220")
		if want := []string{"高跟鞋", "絲襪、過膝襪", "尚未收錄的分類", "單體作品"}; !reflect.DeepEqual(r.Tags, want) {
			t.Errorf("got = %v, want = %v", r.Tags, want)
		}
		if _, err := Parse(&source.Page{URL: "https://javdb.com/v/demo", Body: []byte(html)}, "ABW-221"); err == nil {
			t.Error("got = nil, want = a failure")
		}
	})
	t.Run("test_resource_area_and_comment_links_share_identity", func(t *testing.T) {
		t.Skip("magnet and comment resources (parse_comment_text, merge_resources) are not part of the metadata source")
	})
}

func TestScrapingAccess(t *testing.T) {
	t.Run("test_a_suspended_account_pauses_until_the_page_says_it_resumes", func(t *testing.T) {
		zone := time.FixedZone("", 8*3600)
		resume := time.Now().In(zone).Truncate(time.Minute).Add(5 * time.Hour)
		body := "<html><body><div>帳號已被臨時停用：系統檢測到該帳號的瀏覽速度遠超正常用戶，判定為異常採集行為。" +
			"將於 " + resume.Format("2006-01-02 15:04") + "（UTC+08:00）自動恢復。</div></body></html>"
		f := &fake{pages: map[string]string{searchURL: body}, status: http.StatusForbidden}
		_, err := New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: f}}, "ABW-358")
		failure, ok := errors.AsType[*source.Failure](err)
		if !ok || failure.Reason != source.ReasonAccountSuspended {
			t.Fatalf("got = %v, want = account_suspended", err)
		}
		if !failure.Until.Equal(resume) {
			t.Errorf("got = %v, want = %v", failure.Until, resume)
		}
	})
}

func TestJavDBPublic(t *testing.T) {
	for _, name := range []string{"PublicProtocolTests", "DetailProjectionTests"} {
		t.Run(name, func(t *testing.T) {
			t.Skip("tests of Peach's javdb_public API client, web detail projection, magnet/comment resources and ledger; none is part of the metadata source")
		})
	}
}

func TestJavDBCNNames(t *testing.T) {
	for _, name := range []string{"ParseTests", "JudgeTests", "SimplifyTests", "TargetTests", "AliasCandidateTests", "HarvestTests", "ApplyAliasTests", "MappingCsvTests"} {
		t.Run(name, func(t *testing.T) {
			t.Skip("actor-page name helpers of peach/javdb.py and the harvest_javdb_cn_names scripts; the work parser uses only LOGIN and clean from it")
		})
	}
}

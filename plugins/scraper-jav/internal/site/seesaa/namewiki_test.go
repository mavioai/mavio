// Ported from Peach's tests/test_metadata_seesaa_name_wikis.py (commit
// 9ecef3d4); each case is named after the Peach test method. Peach's
// av_name cases run against av_neme, which reads with the same name-wiki
// parser (av_name itself is not a site of the plugin), under av_neme's
// root.
package seesaa

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const neme = avNemeRoot

func page(t *testing.T, inner string) []byte {
	t.Helper()
	return eucJP(t, `<div id="page-body"><div class="user-area">`+inner+`</div></div>`)
}

func section(heading, body string) string {
	edit := `<a title="部分編集" href="` + neme + `e/edit?id=1&amp;part=content_1" rel="nofollow" class="part-edit"><img src="x.gif" /></a>`
	return `<div class="wiki-section-3"><div class="title-3"><h5 id="content_1_1_1">` + heading + ` ` + edit +
		`</h5></div><div class="wiki-section-body-3">` + body + `</div></div>`
}

// codePage is av_name's page of one code: a key-value table.
func codePage(t *testing.T, code string) []byte {
	cast := `<span class="fsize"><b><a href="` + neme + `d/A">架空花子（架空はなこ）</a></b></span><br/>` +
		`<span class="fsize"><b><a href="` + neme + `d/B">架空春子</a></b></span>（かくう はるこ）`
	return page(t, code+`に出てるAV女優の名前は、<a href="`+neme+`d/A">架空花子</a>。`+
		`<div class="wiki-section-1"><div class="title-1"><h3 id="content_1">基本情報</h3></div>`+
		`<div class="wiki-section-body-1"><table id="content_block_2"><tbody>`+
		`<tr><th>品番</th><td>`+code+`</td></tr><tr><th>配信品番</th><td>abc001</td></tr>`+
		`<tr><th>素人名義</th><td>はなちゃん</td></tr>`+
		`<tr><th>出演女優</th><td style="background-color:#d4edda;">`+cast+`</td></tr>`+
		`<tr><th>配信開始日</th><td>2026-09-24</td></tr>`+
		`<tr><th>レーベル</th><td><a href="`+neme+`d/L">架空レーベル</a></td></tr>`+
		`</tbody></table></div></div>`)
}

// nameEntry is a work on av_name's label page.
func nameEntry(code, cast string) string {
	return section(code, `<a href="https://image.example/pf.jpg"><img src="https://image.example/pf.jpg"/></a>`+
		`<ul class="list-1"><li> 出演女優: `+cast+`</li>`+
		`<li> タイトル: <a class="outlink" href="https://www.mgstage.com/product/product_detail/`+code+`/">`+
		`架空の作品…</a></li><li> 配信日: 2021-03-01</li></ul>`)
}

// nemeEntry is a work on av_neme's series and month pages.
func nemeEntry(code, cast, tail string) string {
	return section(code+`| 架空シリーズ`,
		`<a href="https://image.example/pf.jpg"><img src="https://image.example/pf.jpg"/></a><br />`+
			`<span class="fsize" style="font-size:18px;"><b>名前(女優名)</b>：`+cast+`</span>`+tail+`<br />`+
			`<a class="outlink" href="https://www.mgstage.com/product/product_detail/x/">架空の作品</a>`+
			`(<a href="`+neme+`d/Series">レーベル一覧</a>)<br />別名：はなちゃん 25歳 会社員<br />`)
}

func searchPage(t *testing.T, pages ...string) []byte {
	var b strings.Builder
	for _, p := range pages {
		fmt.Fprintf(&b, `<div class="body"><h3 class="keyword"><a href="%sd/%s">%s</a></h3><p class="url"><a href="%sd/%s">%sd/%s</a></p></div>`,
			neme, p, p, neme, p, neme, p)
	}
	return eucJP(t, `<div class="result-box"><p class="title">全文検索</p>`+b.String()+`</div>`)
}

func TestAvName(t *testing.T) {
	w := NewAVNeme().w
	t.Run("test_code_page_reads_linked_cast_without_readings_and_keeps_details_as_evidence", func(t *testing.T) {
		r := rowsOf(t, w, codePage(t, "ABC-001"), neme+"d/ABC%2d001")[0]
		if r.code != "ABC-001" || r.url != neme+"d/ABC%2d001" {
			t.Errorf("got = %s %s, want = ABC-001 %sd/ABC%%2d001", r.code, r.url, neme)
		}
		if got, want := names(r.performers), []string{"架空花子", "架空春子"}; !reflect.DeepEqual(got, want) {
			t.Errorf("performers: got = %v, want = %v", got, want)
		}
		if want := (personLink{"架空花子（架空はなこ）", neme + "d/A"}); !r.complete || r.links[0] != want {
			t.Errorf("evidence: got = %v %v, want = complete, %v", r.complete, r.links, want)
		}
		if got := r.details["素人名義"]; got != "はなちゃん" {
			t.Errorf("details: got = %q, want = はなちゃん", got)
		}
		if r.title != "" || r.date != "" || r.covers != nil {
			t.Errorf("only the cast is a candidate: got = %q %q %v", r.title, r.date, r.covers)
		}
	})
	t.Run("test_label_page_rows_split_complete_unidentified_and_pageless_names", func(t *testing.T) {
		body := page(t, nameEntry("300ABC-010", `<span class="fsize"><a href="`+neme+`d/A">架空花子</a></span>`)+
			nameEntry("300ABC-011", "--")+
			nameEntry("300ABC-012", `<span class="fsize"><a href="`+neme+`d/A">架空花子</a></span>・`+
				`<span class="fsize"><span style="color:gray">架空夏子</span><small>`+
				`<a rel="nofollow" href="`+neme+`e/add?pagename=%b2">?</a></small></span>`))
		rows := map[string]row{}
		for _, r := range rowsOf(t, w, body, neme+"d/Label") {
			rows[r.code] = r
		}
		if len(rows) != 3 {
			t.Fatalf("got = %v, want = three rows", rows)
		}
		if got := names(rows["300ABC-010"].performers); !reflect.DeepEqual(got, []string{"架空花子"}) {
			t.Errorf("300ABC-010: got = %v, want = [架空花子]", got)
		}
		for code, text := range map[string]string{"300ABC-011": "--", "300ABC-012": "架空花子 ・ 架空夏子 ?"} {
			r := rows[code]
			if r.performers != nil || r.complete || r.actressText != text {
				t.Errorf("%s: got = %v %v %q, want = none, incomplete, %q", code, r.performers, r.complete, r.actressText, text)
			}
		}
	})
	t.Run("test_person_page_history_is_not_a_record", func(t *testing.T) {
		body := page(t, section("300ABC-010", `<ul class="list-1"><li> タイトル: 架空の作品</li>`+
			`<li> メーカー: <a href="`+neme+`d/M">架空メーカー</a></li></ul>`))
		if got := rowsOf(t, w, body, neme+"d/Person"); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
	})
	t.Run("test_search_reads_the_code_page_first_and_rejects_substring_hits", func(t *testing.T) {
		f := &fake{t: t, routes: map[string]response{
			neme + "search?keywords=ABC-001": {status: 200, body: searchPage(t, "Person", "ABC%2d001")},
			neme + "d/ABC%2d001":             {status: 200, body: codePage(t, "ABC-001")},
			neme + "search?keywords=BC-001":  {status: 200, body: searchPage(t, "ABC%2d001")},
		}}
		s := NewAVNeme()
		recs, err := s.Query(context.Background(), f.session(), "ABC-001")
		if err != nil || recs[0].Source != "av_neme" || recs[0].Code != "ABC-001" {
			t.Fatalf("got = %v, %v, want = av_neme's ABC-001", recs, err)
		}
		if want := []string{neme + "search?keywords=ABC-001", neme + "d/ABC%2d001"}; !reflect.DeepEqual(f.calls, want) {
			t.Errorf("requests: got = %v, want = %v", f.calls, want)
		}
		if _, err := s.Query(context.Background(), f.session(), "BC-001"); reasonOf(err) != source.ReasonNotFound {
			t.Errorf("BC-001: got = %v, want = %s", err, source.ReasonNotFound)
		}
	})
}

func TestAvNeme(t *testing.T) {
	w := NewAVNeme().w
	t.Run("test_series_entry_reads_the_code_before_the_bar", func(t *testing.T) {
		r := rowsOf(t, w, page(t, nemeEntry("300ABC-010", `<a href="`+neme+`d/A">架空花子</a>`, "")), neme+"d/Series")[0]
		if r.code != "300ABC-010" || !reflect.DeepEqual(names(r.performers), []string{"架空花子"}) {
			t.Errorf("got = %s %v, want = 300ABC-010 [架空花子]", r.code, r.performers)
		}
		if !strings.Contains(r.entryText, "別名：はなちゃん") {
			t.Errorf("entry text: got = %q, want = it to hold 別名：はなちゃん", r.entryText)
		}
	})
	t.Run("test_uncertain_marks_and_broken_links_keep_only_the_raw_text", func(t *testing.T) {
		cases := [][3]string{
			{"300ABC-011", `<a href="` + neme + `d/A">架空花子</a>`, "？"},
			{"300ABC-012", `<a href="` + neme + `d/A">架空花子</a>▲`, ""},
			{"300ABC-013", `<span style="color:gray">&gt;</span><small><a rel="nofollow" href="` + neme + `e/add?pagename=%3e">?</a></small>`, ""},
		}
		var b strings.Builder
		for _, c := range cases {
			b.WriteString(nemeEntry(c[0], c[1], c[2]))
		}
		rows := rowsOf(t, w, page(t, b.String()), neme+"d/2021%c7%af4%b7%ee")
		if len(rows) != len(cases) {
			t.Fatalf("got = %d rows, want = %d", len(rows), len(cases))
		}
		for i, r := range rows {
			if r.code != cases[i][0] || r.performers != nil || r.complete {
				t.Errorf("%s: got = %s %v %v, want = no performers, incomplete", cases[i][0], r.code, r.performers, r.complete)
			}
		}
	})
	t.Run("test_search_does_not_follow_person_page_label_links", func(t *testing.T) {
		person := page(t, section("架空シリーズ", `(<a href="`+neme+`d/Series">レーベル一覧</a>)`))
		month := page(t, nemeEntry("300ABC-010", `<a href="`+neme+`d/A">架空花子</a>`, "")+
			nemeEntry("300ABC-020", `<a href="`+neme+`d/B">架空春子</a>`, ""))
		f := &fake{t: t, routes: map[string]response{
			neme + "search?keywords=300ABC-010": {status: 200, body: searchPage(t, "Person", "Month")},
			neme + "d/Person":                   {status: 200, body: person},
			neme + "d/Month":                    {status: 200, body: month},
		}}
		s := NewAVNeme()
		// 300ABC-020 comes from the month page read for 300ABC-010.
		for _, c := range [][2]string{{"300ABC-010", "架空花子"}, {"300ABC-020", "架空春子"}} {
			code, want := c[0], c[1]
			recs, err := s.Query(context.Background(), f.session(), code)
			if err != nil || !reflect.DeepEqual(names(recs[0].Performers), []string{want}) {
				t.Errorf("%s: got = %v, %v, want = [%s]", code, recs, err, want)
			}
		}
		if len(f.calls) != 3 {
			t.Errorf("requests: got = %v, want = three", f.calls)
		}
	})
}

func TestScrapeCodes(t *testing.T) {
	for _, name := range []string{
		"test_named_wikis_share_one_host_interval_and_their_own_prefetched_pages",
		"test_search_misses_do_not_cool_the_wiki_down_but_transport_failures_do",
		"test_cli_writes_review_candidates_per_wiki_without_touching_the_ledger",
	} {
		t.Run(name, func(t *testing.T) {
			t.Skip("Peach's scrape_codes script (prefetched pages, throttle, CSVs) has no counterpart in the site; pacing and cooldowns are the access layer's")
		})
	}
}

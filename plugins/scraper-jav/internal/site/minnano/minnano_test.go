// Ported from Peach's tests/test_minnano_av.py (commit 9ecef3d4), and the
// cases of minnano_av's profile, names and search in
// tests/test_performer_profile_followup.py, tests/test_performer_header.py
// and tests/test_performer_alias_followup.py (same commit); each case is
// named after the Peach test method.
package minnano

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const roster = `
<html><head>
<link rel="canonical" href="https://www.minnano-av.com/actress_list.php?production=134">
<link rel="next" href="/actress_list.php?production=134&amp;page=2">
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"CollectionPage",
 "mainEntity":{"@type":"ItemList","numberOfItems":249,
  "itemListElement":[
   {"@type":"ListItem","position":1,
    "item":{"@type":"Person","name":"鈴北梨乃",
            "url":"https://www.minnano-av.com/actress231277.html"}},
   {"@type":"ListItem","position":2,
    "item":{"@type":"Person","name":"明日花 キララ",
            "url":"https://www.minnano-av.com/actress3145.html"}}]}}
</script>
</head><body>
<a href="/actress231277.html">鈴北梨乃女優情報</a>
<a href="/actress3145.html">明日花 キララ女優情報</a>
</body></html>
`

const profileTable = `
<table>
<tr><td><span>血液型</span><p><a href="actress_list.php?blood_type=A">A型</a></p></td></tr>
<tr><td><span>所属事務所</span><p>
  <a href="actress_list.php?production=573">KRONE(クローネ)</a></p></td></tr>
</table>
`

const lastPage = `
<html><head>
<script type="application/ld+json">
{"@type":"CollectionPage","mainEntity":{"@type":"ItemList","numberOfItems":249,
 "itemListElement":[{"item":{"name":"篠田ゆう",
  "url":"https://www.minnano-av.com/actress9999.html"}}]}}
</script>
</head><body></body></html>
`

func TestRosterPage(t *testing.T) {
	t.Run("test_the_names_come_from_the_structured_data_not_the_anchor_text", func(t *testing.T) {
		members, _, _ := RosterPage(roster, "")
		if want := []Member{{"鈴北梨乃", "231277"}, {"明日花 キララ", "3145"}}; !reflect.DeepEqual(members, want) {
			t.Errorf("got = %v, want = %v", members, want)
		}
	})
	t.Run("test_the_declared_headcount_is_read_back_for_reconciliation", func(t *testing.T) {
		if _, total, _ := RosterPage(roster, ""); total != 249 {
			t.Errorf("got = %d, want = 249", total)
		}
	})
	t.Run("test_the_next_page_address_is_unescaped_before_it_is_used", func(t *testing.T) {
		_, _, following := RosterPage(roster, "https://www.minnano-av.com/actress_list.php")
		if want := "https://www.minnano-av.com/actress_list.php?production=134&page=2"; following != want {
			t.Errorf("got = %s, want = %s", following, want)
		}
	})
	t.Run("test_a_page_without_a_next_link_ends_the_walk", func(t *testing.T) {
		members, total, following := RosterPage(lastPage, "")
		if len(members) != 1 || members[0].Name != "篠田ゆう" || total != 249 || following != "" {
			t.Errorf("got = %v %d %q, want = [篠田ゆう] 249 \"\"", members, total, following)
		}
	})
	t.Run("test_a_page_of_junk_yields_nothing_instead_of_raising", func(t *testing.T) {
		members, total, following := RosterPage(`<html><script type="application/ld+json">{</script>`, "")
		if members != nil || total != 0 || following != "" {
			t.Errorf("got = %v %d %q, want = nothing", members, total, following)
		}
	})
}

func TestProductionRef(t *testing.T) {
	t.Run("test_the_internal_link_gives_both_the_number_and_the_name_on_the_site", func(t *testing.T) {
		if id, name := ProductionRef(profileTable); id != "573" || name != "KRONE(クローネ)" {
			t.Errorf("got = %s %s, want = 573 KRONE(クローネ)", id, name)
		}
	})
	t.Run("test_the_agency_cell_is_still_read_as_plain_text", func(t *testing.T) {
		if got := ProfileText(profileTable, "所属事務所"); got != "KRONE(クローネ)" {
			t.Errorf("got = %q, want = KRONE(クローネ)", got)
		}
	})
	t.Run("test_a_profile_without_an_agency_link_yields_nothing", func(t *testing.T) {
		if id, name := ProductionRef("<td><span>所属事務所</span><p>フリー</p></td>"); id != "" || name != "" {
			t.Errorf("got = %q %q, want = empty", id, name)
		}
	})
}

func TestAddresses(t *testing.T) {
	t.Run("test_the_first_roster_page_carries_no_page_parameter", func(t *testing.T) {
		for _, c := range []struct {
			page int
			want string
		}{
			{1, "https://www.minnano-av.com/actress_list.php?production=134"},
			{2, "https://www.minnano-av.com/actress_list.php?production=134&page=2"},
		} {
			if got := RosterURL("134", c.page); got != c.want {
				t.Errorf("page %d: got = %s, want = %s", c.page, got, c.want)
			}
		}
	})
	t.Run("test_the_actress_number_only_counts_when_the_redirect_landed_on_a_profile", func(t *testing.T) {
		if got := ActressID("https://www.minnano-av.com/actress3145.html"); got != "3145" {
			t.Errorf("got = %q, want = 3145", got)
		}
		if got := ActressID("https://www.minnano-av.com/search_result.php?x=1"); got != "" {
			t.Errorf("got = %q, want = empty", got)
		}
	})
	t.Run("test_the_search_word_is_percent_encoded_as_utf8", func(t *testing.T) {
		if got := SearchURL("篠田ゆう"); !strings.HasSuffix(got, "%E7%AF%A0%E7%94%B0%E3%82%86%E3%81%86") {
			t.Errorf("got = %s, want = the name in UTF-8", got)
		}
	})
}

// From tests/test_performer_profile_followup.py.
const fullProfile = `<!doctype html><html lang="ja"><head>
<link rel="canonical" href="https://www.minnano-av.com/actress387589.html">
</head><body>
<h1>美ノ嶋めぐり<span>みのしまめぐり / Minoshima Meguri</span></h1>
<div class="act-profile">
	<table width="100%" cellspacing="0" cellpadding="0" border="0">
		<tr><td><h2>美ノ嶋めぐり （みのしまめぐり / Minoshima Meguri）</h2></td></tr>
		<tr><td><span>別名</span><p>中村めぐり （なかむらめぐり / Nakamura Meguri）</p></td></tr>
		<tr><td><span>生年月日</span><p>2001年12月08日
			（現在 <a href="actress_list.php?birthday=2001-12-08">24歳</a>）いて座</td>		</p></td></tr>
		<tr><td><span>サイズ</span><p>T156 / B86(<a href="actress_list.php?cup=E">Eカップ</a>) / W58 / H85 / S</p></td></tr>
		<tr><td><span>血液型</span><p><a href="actress_list.php?blood_type=B">B型</a></p></td></tr>
		<tr><td><span>出身地</span><p><a href="actress_list.php?place=29">奈良県</a></p></td></tr>
		<tr><td><span>所属事務所</span>
			<p>
				<a href="actress_list.php?production=831">LINX</a>
			</p>
		</td></tr>
		<tr><td><span>趣味・特技</span><p>ゲーム</p></td></tr>
		<tr><td><span>AV出演期間</span><p>2021年 -</p></td></tr>
		<tr><td><span>デビュー作品</span><p>新人 プレステージ専属デビュー（2021年05月 21日）</p></td></tr>
		<tr><td><span>ブログ</span><p><a href="https://twitter.com/minoshimameguri" target="_blank">http://twitter.com/minoshimameguri</a></p>
			</td></tr>
		<tr><td><span>公式サイト</span><p><a href="http://pub.linx.live/contents/model/5081/" target="_blank">http://pub.linx.live/contents/model/5081/</a></p></td></tr>
		<tr valign="top"><td><span>タグ</span>
			<div class="tagarea">
				<a href="actress_list.php?tag_a_id=28">美乳</a>
				<a href="actress_list.php?tag_a_id=61">美人</a>
		</td></tr>
	</table></div>
<div class="comment"><table><tr><td><span>生年月日</span><p>1990年01月01日</p></td></tr></table></div>
</body></html>`

const sparseProfile = `<!doctype html><html lang="ja"><head>
<link rel="canonical" href="https://www.minnano-av.com/actress12345.html">
</head><body>
<h1>白石まり<span>しらいしまり / </span></h1>
<div class="act-profile"><table>
<tr><td><span>サイズ</span><p>T- / B-(-カップ) / W- / H-</p></td></tr>
<tr><td><span>AV出演期間</span><p>2015年 - 2019年</p></td></tr>
<tr><td><span>デビュー作品</span><p>はじめての撮影</p></td></tr>
</table></div></body></html>`

const searchPage = `<!doctype html><html lang="ja"><body>
<table width="100%" cellspacing="0" cellpadding="0" border="0" class="tbllist actress">
<tr><th class="t9"></th><th class="t9" align="left">名前</th></tr>
<tr><td><a href="actress699633.html"><img alt="神山ももか"></a></td>
<td class="details"><h2 class="ttl"><a href="actress699633.html">神山ももか</a></h2>
<p class="furi">（雲母そら）</p></td></tr>
<tr><td><a href="actress699633.html"><img alt="神山ももか(天然むすめ)"></a></td>
<td class="details"><h2 class="ttl"><a href="actress699633.html">神山ももか(天然むすめ)</a></h2>
<p class="furi">（雲母そら）</p></td></tr>
</table>
<div class="recommend"><a href="actress111111.html">おすすめの誰か</a></div>
</body></html>`

// From tests/test_performer_alias_followup.py.
const kiraraProfile = `<!doctype html><html lang="ja"><head>
<link rel="canonical" href="https://www.minnano-av.com/actress699633.html">
</head><body>
<h1>雲母そら<span>きららそら / Kirara Sora</span></h1>
<div class="act-profile">
<table width="100%" cellspacing="0" cellpadding="0" border="0">
<tr><td><h2>雲母そら （きららそら / Kirara Sora）</h2></td></tr>
<tr><td><span>別名</span><p>未来ちゃん(FC2) （みらいちゃん / ）</p></td></tr>
<tr><td><span>別名</span><p>いちかちゃん(FC2) （いちかちゃん / ）</p></td></tr>
<tr><td><span>別名</span><p>雫つむぎ(FC2) （しずくつむぎ / SizukuTsumugi）</p></td></tr>
<tr><td><span>別名</span><p>神山ももか （かみやまももか / KamiyamaMomoka）</p></td></tr>
<tr><td><span>別名</span><p>朝霧いのり(着エロ) （あさぎりいのり / Asagiri Inori）</p></td></tr>
<tr><td><span>別名</span><p>神山ももか(天然むすめ) （かみやまももか / Kamiyama Momoka）</p></td></tr>
<tr><td><span>別名</span><p>雲母そら （きららそら / Kirara Sora）</p></td></tr>
<tr><td><span>別名</span><p>美雲そら【旧名】 （みくもそら / Mikumo Sora）</p></td></tr>
<tr><td><span>所属事務所</span><p><a href="actress_list.php?production=282">Bambi Promotion</a></p></td></tr>
</table></div>
<div class="comment"><table><tr><td><span>別名</span><p>コメント欄の誰か</p></td></tr></table></div>
</body></html>`

// From tests/test_performer_header.py.
const shinodaProfile = `<!doctype html><html lang="ja"><head>
<link rel="canonical" href="https://www.minnano-av.com/actress504478.html">
</head><body>
<h1>篠田ゆう<span>しのだゆう / Shinoda Yu</span></h1>
<div class="act-profile">
<table width="100%" cellspacing="0" cellpadding="0" border="0">
<tr><td><span>別名</span><p>篠崎ゆう子 （しのざきゆうこ / Shinozaki Yuuko）</p></td></tr>
<tr><td><span>生年月日</span><p>1991年07月21日</p></td></tr>
</table></div></body></html>`

func TestProfile(t *testing.T) {
	t.Run("test_a_full_profile_table_is_normalised_column_by_column", func(t *testing.T) {
		p := ParseProfile(fullProfile)
		got := []any{
			p.Kana, p.Romaji, p.Birthday, p.Height, p.Bust, p.Cup, p.Waist, p.Hip, p.BloodType, p.Birthplace,
			p.Hobbies, p.DebutYear, p.ActiveUntil, p.Debut, p.DebutDate, p.Blog, p.Site, p.Tags,
		}
		want := []any{
			"みのしまめぐり", "Minoshima Meguri", "2001-12-08", 156, 86, "E", 58, 85, "B", "奈良県",
			"ゲーム", 2021, 0, "新人 プレステージ専属デビュー", "2021-05-21", "https://twitter.com/minoshimameguri",
			"http://pub.linx.live/contents/model/5081/",
			[]string{"美乳", "美人"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
		if p.ID != "387589" || p.Name != "美ノ嶋めぐり" || p.ProductionID != "831" || p.Production != "LINX" {
			t.Errorf("got = %s %s %s %s, want = 387589 美ノ嶋めぐり 831 LINX", p.ID, p.Name, p.ProductionID, p.Production)
		}
		if !reflect.DeepEqual(p.Aliases, []string{"中村めぐり"}) {
			t.Errorf("aliases: got = %v, want = [中村めぐり]", p.Aliases)
		}
	})
	t.Run("test_the_raw_cells_keep_every_label_and_aliases_as_a_list", func(t *testing.T) {
		p := ParseProfile(fullProfile)
		if want := []string{"中村めぐり （なかむらめぐり / Nakamura Meguri）"}; !reflect.DeepEqual(p.RawAliases, want) {
			t.Errorf("aliases: got = %v, want = %v", p.RawAliases, want)
		}
		if got := p.Raw["サイズ"]; got != "T156 / B86( Eカップ ) / W58 / H85 / S" {
			t.Errorf("sizes: got = %q", got)
		}
		if got := p.Raw["所属事務所"]; got != "LINX" {
			t.Errorf("agency: got = %q, want = LINX", got)
		}
	})
	t.Run("test_the_comment_section_does_not_override_the_profile_table", func(t *testing.T) {
		if got := ParseProfile(fullProfile).Birthday; got != "2001-12-08" {
			t.Errorf("got = %s, want = 2001-12-08", got)
		}
	})
	t.Run("test_missing_rows_and_dashes_stay_empty_instead_of_guessed", func(t *testing.T) {
		p := ParseProfile(sparseProfile)
		if p.Birthday != "" || p.Height != 0 || p.Bust != 0 || p.Cup != "" || p.Waist != 0 || p.Hip != 0 ||
			p.BloodType != "" || p.Birthplace != "" || p.Hobbies != "" || p.DebutDate != "" || p.Romaji != "" ||
			p.Blog != "" || p.Site != "" {
			t.Errorf("got = %+v, want = empty fields", p)
		}
		if p.Kana != "しらいしまり" || p.DebutYear != 2015 || p.ActiveUntil != 2019 || p.Debut != "はじめての撮影" || len(p.Tags) != 0 {
			t.Errorf("got = %+v", p)
		}
	})
	t.Run("test_multiple_career_periods_use_the_first_debut_and_latest_end", func(t *testing.T) {
		for _, c := range []struct {
			periods string
			until   int
		}{{"2017年 - 2018年、2021年 -", 0}, {"2017年 - 2018年、2021年 - 2024年", 2024}} {
			p := ParseProfile(strings.ReplaceAll(sparseProfile, "2015年 - 2019年", c.periods))
			if p.DebutYear != 2017 || p.ActiveUntil != c.until {
				t.Errorf("%s: got = %d %d, want = 2017 %d", c.periods, p.DebutYear, p.ActiveUntil, c.until)
			}
		}
	})
	t.Run("test_an_impossible_date_is_dropped", func(t *testing.T) {
		page := strings.ReplaceAll(sparseProfile, "<tr><td><span>サイズ</span>",
			"<tr><td><span>生年月日</span><p>1999年02月30日</p></td></tr><tr><td><span>サイズ</span>")
		if got := ParseProfile(page).Birthday; got != "" {
			t.Errorf("got = %s, want = empty", got)
		}
	})
	t.Run("test_a_page_that_is_not_a_profile_yields_none", func(t *testing.T) {
		if got := ParseProfile(searchPage); got != nil {
			t.Errorf("got = %+v, want = nil", got)
		}
	})
	t.Run("test_the_raw_cells_keep_the_main_name_of_the_page", func(t *testing.T) {
		if got := ParseProfile(shinodaProfile).Raw[RawName]; got != "篠田ゆう" {
			t.Errorf("got = %q, want = 篠田ゆう", got)
		}
	})
}

func TestNames(t *testing.T) {
	t.Run("test_alias_annotation_cells_have_no_names", func(t *testing.T) {
		for _, marker := range []string{"(注)", "（注）", "【注】"} {
			if got := NameEntries("<p>" + marker + "現在は”楓カレン”が正式女優名です。…復活！！ （ / ）</p>"); got != nil {
				t.Errorf("%s: got = %v, want = none", marker, got)
			}
		}
	})
	t.Run("test_alias_cells_split_names_and_carry_their_channel_note", func(t *testing.T) {
		if got, want := NameEntries("<p>橋本真紀&amp;桧山彩音（舞ワイフ名義）</p>"), []Name{{Name: "橋本真紀", Note: "舞ワイフ"}, {Name: "桧山彩音", Note: "舞ワイフ"}}; !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
		if got, want := NameEntries("<p>あいな （吉原ソープ 薔薇の園 / Aina）</p>"), []Name{{Name: "あいな", Romaji: "Aina", Note: "吉原ソープ 薔薇の園"}}; !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
		if got := NameEntries("美雲そら【旧名】 （みくもそら / Mikumo Sora）")[0].Note; got != "" {
			t.Errorf("former name: got = %q, want = no note", got)
		}
	})
	t.Run("test_minnano_reads_only_the_profile_table", func(t *testing.T) {
		main, names := ProfileNames(kiraraProfile)
		if main != "雲母そら" || len(names) != 8 || strings.Contains(strings.Join(names, ","), "コメント欄の誰か") {
			t.Errorf("got = %s %v, want = 雲母そら and her 8 names", main, names)
		}
		if main, names := ProfileNames(searchPage); main != "" || names != nil {
			t.Errorf("search page: got = %q %v, want = nothing", main, names)
		}
	})
	t.Run("test_minnano_search_counts_people_not_rows", func(t *testing.T) {
		hits := SearchHits(searchPage)
		if len(hits) != 2 || hits[0].ID != "699633" || hits[1].ID != "699633" {
			t.Errorf("got = %v, want = two rows of 699633", hits)
		}
	})
}

type fake map[string]string

func (f fake) RoundTrip(req *http.Request) (*http.Response, error) {
	body, ok := f[req.URL.String()]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// TestActress checks the lookup by name, as Peach's
// performer_alias_followup.minnano_profile_pages: the page the search
// lands on, else the one person the results list under the name.
func TestActress(t *testing.T) {
	ss := &source.Session{HTTP: &http.Client{Transport: fake{
		SearchURL("美ノ嶋めぐり"):  fullProfile,
		SearchURL("神山ももか"):   searchPage,
		ActressURL("699633"): kiraraProfile,
		SearchURL("誰でもない"):   `<table class="tbllist actress"><tr><th>名前</th></tr></table>`,
	}}}
	p, err := New().Actress(context.Background(), ss, "美ノ嶋めぐり")
	if err != nil || p.ID != "387589" {
		t.Errorf("landed: got = %+v, %v, want = 387589", p, err)
	}
	p, err = New().Actress(context.Background(), ss, "神山ももか")
	if err != nil || p.ID != "699633" || p.Name != "雲母そら" {
		t.Errorf("listed: got = %+v, %v, want = 699633 雲母そら", p, err)
	}
	_, err = New().Actress(context.Background(), ss, "誰でもない")
	var f *source.Failure
	if !errors.As(err, &f) || f.Reason != source.ReasonNotFound {
		t.Errorf("missing: got = %v, want = %s", err, source.ReasonNotFound)
	}
}

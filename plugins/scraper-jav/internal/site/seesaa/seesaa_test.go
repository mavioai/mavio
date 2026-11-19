// Ported from Peach's tests/test_metadata_seesaa.py (commit 9ecef3d4); each
// case is named after the Peach test method.
package seesaa

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"golang.org/x/text/encoding/japanese"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const root = sougouwikiRoot

// eucJP encodes a fixture as the wiki serves it.
func eucJP(t *testing.T, s string) []byte {
	t.Helper()
	b, err := japanese.EUCJP.NewEncoder().String(s)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(b)
}

const defaultActors = `<a href="/w/sougouwiki/d/OtherName">架空花子</a>／<a href="/w/sougouwiki/d/B">架空春子</a>`

func fixtureHTML(code, actors string) string {
	return `<div id="page-body"><div class="user-area"><table id="table_edit_1">` +
		`<tr><th>NO</th><th>PHOTO</th><th>TITLE</th><th>ACTRESS</th><th>RELEASE</th><th>NOTE</th></tr>` +
		`<tr><td>` + code + `</td><td><a href="https://example.org/cover.jpg">画像</a></td>` +
		`<td>架空の作品</td><td>` + actors + `</td><td>2024/11/20</td><td>別版 ABC-008</td></tr>` +
		`</table></div></div><aside>ABC-008 別の出演者</aside>`
}

func fixture(t *testing.T, code, actors string) []byte {
	t.Helper()
	return eucJP(t, fixtureHTML(code, actors))
}

func rowsOf(t *testing.T, w *wiki, body []byte, u string) []row {
	t.Helper()
	rows, err := w.rows(&source.Page{URL: u, Body: body})
	if err != nil {
		t.Fatalf("rows: %v", err)
	}
	return rows
}

func names(ps []source.Performer) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

// response is a fake response; location makes it a 302.
type response struct {
	status   int
	body     []byte
	location string
	err      error
}

// fake answers requests from routes, or from a queue of responses in
// order, and records the URLs asked.
type fake struct {
	t      *testing.T
	mu     sync.Mutex
	routes map[string]response
	queue  []response
	calls  []string
}

func (f *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := req.URL.String()
	f.calls = append(f.calls, u)
	var r response
	switch {
	case f.routes != nil:
		var ok bool
		if r, ok = f.routes[u]; !ok {
			f.t.Errorf("unexpected request %s", u)
			r = response{status: 599}
		}
	case len(f.queue) > 0:
		r, f.queue = f.queue[0], f.queue[1:]
	default:
		f.t.Errorf("unexpected request %s", u)
		r = response{status: 599}
	}
	if r.err != nil {
		return nil, r.err
	}
	resp := &http.Response{StatusCode: r.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(r.body))), Request: req}
	if r.location != "" {
		resp.StatusCode = http.StatusFound
		resp.Header.Set("Location", r.location)
	}
	return resp, nil
}

func (f *fake) session() *source.Session { return &source.Session{HTTP: &http.Client{Transport: f}} }

func reasonOf(err error) source.Reason {
	var f *source.Failure
	if errors.As(err, &f) {
		return f.Reason
	}
	return ""
}

func TestRows(t *testing.T) {
	w := NewSougouwiki().w
	t.Run("test_table_scopes_code_cast_date_and_evidence", func(t *testing.T) {
		r := rowsOf(t, w, fixture(t, "ABC-007", defaultActors), root+"d/Label")[0]
		if r.code != "ABC-007" || r.date != "2024-11-20" {
			t.Errorf("got = %s %s, want = ABC-007 2024-11-20", r.code, r.date)
		}
		if got, want := names(r.performers), []string{"架空花子", "架空春子"}; !reflect.DeepEqual(got, want) {
			t.Errorf("performers: got = %v, want = %v", got, want)
		}
		if got := r.links[0].URL; got != root+"d/OtherName" {
			t.Errorf("link: got = %s, want = %s", got, root+"d/OtherName")
		}
		if r.notes != "別版 ABC-008" {
			t.Errorf("notes: got = %q, want = %q", r.notes, "別版 ABC-008")
		}
		if want := []string{"https://example.org/cover.jpg"}; !reflect.DeepEqual(r.covers, want) {
			t.Errorf("covers: got = %v, want = %v", r.covers, want)
		}
	})
	t.Run("test_uncertain_or_unlinked_cast_is_evidence_only", func(t *testing.T) {
		for _, tail := range []string{"／？", "／3人目", "／未確認", "／未リンク花子"} {
			r := rowsOf(t, w, fixture(t, "ABC-007", `<a href="/w/sougouwiki/d/A">架空花子</a>`+tail), root+"d/Label")[0]
			if r.performers != nil || r.complete {
				t.Errorf("%s: got = %v complete=%v, want = no performers, incomplete", tail, r.performers, r.complete)
			}
		}
	})
	t.Run("test_edit_comments_and_unscoped_tables_are_not_records", func(t *testing.T) {
		body := eucJP(t, strings.ReplaceAll(fixtureHTML("ABC-007", defaultActors), "user-area", "comments"))
		if got := rowsOf(t, w, body, root+"d/Label"); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
		for _, u := range []string{"https://evil.test/w/sougouwiki/d/X", root + "e/edit", root + "d/X?edit=1"} {
			if _, err := w.pageURL(u); err == nil {
				t.Errorf("pageURL(%s): got = nil, want = an error", u)
			}
		}
	})
	t.Run("test_conflicting_rows_and_neighbor_codes_are_not_selected", func(t *testing.T) {
		w := NewSougouwiki().w
		w.remember("one", rowsOf(t, w, fixture(t, "ABC-007", defaultActors), root+"d/One"))
		if r, err := w.match("ABC-008"); r != nil || err != nil {
			t.Errorf("ABC-008: got = %v, %v, want = nil, nil", r, err)
		}
		w.remember("two", rowsOf(t, w, fixture(t, "ABC-007", `<a href="/w/sougouwiki/d/C">架空夏子</a>`), root+"d/Two"))
		if _, err := w.match("ABC-007"); reasonOf(err) != source.ReasonParse {
			t.Errorf("ABC-007: got = %v, want = a conflict (%s)", err, source.ReasonParse)
		}
	})
	t.Run("test_mgs_and_dvd_rows_keep_separate_release_identities", func(t *testing.T) {
		w := NewSougouwiki().w
		w.remember("mgs", rowsOf(t, w, fixture(t, "390JAC-040", defaultActors), root+"d/Jackson"))
		w.remember("dvd", rowsOf(t, w, fixture(t, "JAC-040", "未詳"), root+"d/Jackson"))
		for _, code := range []string{"390JAC-040", "JAC-040"} {
			r, err := w.match(code)
			if err != nil || r == nil || r.code != code {
				t.Errorf("%s: got = %v, %v, want = its own row", code, r, err)
			}
		}
	})
}

func TestQuery(t *testing.T) {
	search := []byte(`<div class="result-box"><div class="body"><h3><a href="/w/sougouwiki/d/Person">Person</a></h3></div></div>`)
	person := eucJP(t, `<div id="page-body"><div class="user-area"><a href="/w/sougouwiki/d/Label">(レーベル一覧)</a></div></div>`)
	t.Run("test_search_discovers_label_without_using_person_as_entire_cast", func(t *testing.T) {
		f := &fake{t: t, queue: []response{{status: 200, body: search}, {status: 200, body: person}, {status: 200, body: fixture(t, "ABC-007", defaultActors)}}}
		s := NewSougouwiki()
		recs, err := s.Query(context.Background(), f.session(), "ABC-007")
		if err != nil {
			t.Fatal(err)
		}
		if got := len(recs[0].Performers); got != 2 {
			t.Errorf("performers: got = %d, want = 2", got)
		}
		if r, _ := s.w.match("123ABC-007"); r != nil || len(f.calls) != 3 {
			t.Errorf("got = %v after %d requests, want = nil after 3", r, len(f.calls))
		}
	})
	t.Run("test_success_cache_resumes_and_failures_remain_retryable", func(t *testing.T) {
		t.Skip("the page cache on disk across runs is the access layer's snapshot cache, not the site's")
	})
	t.Run("test_search_requests_cache_keys_and_the_unfound_code_are_fixed", func(t *testing.T) {
		f := &fake{t: t, queue: []response{{status: 200, body: search}, {status: 200, body: person}, {status: 200, body: fixture(t, "ABC-007", defaultActors)}, {status: 200, body: search}}}
		s := NewSougouwiki()
		recs, err := s.Query(context.Background(), f.session(), "ABC-007")
		if err != nil || recs[0].Code != "ABC-007" {
			t.Fatalf("got = %v, %v, want = ABC-007", recs, err)
		}
		want := []string{root + "search?keywords=ABC-007", root + "d/Person", root + "d/Label"}
		if !reflect.DeepEqual(f.calls, want) {
			t.Errorf("requests: got = %v, want = %v", f.calls, want)
		}
		// The cache keys (SHA-256 of the address) are the access layer's.
		_, err = s.Query(context.Background(), f.session(), "ABC-009")
		if reasonOf(err) != source.ReasonNotFound {
			t.Errorf("ABC-009: got = %v, want = %s", err, source.ReasonNotFound)
		}
	})
	t.Run("test_one_label_table_serves_the_next_code_of_the_same_label_without_another_search", func(t *testing.T) {
		table := strings.ReplaceAll(fixtureHTML("ABC-007", defaultActors), "</table>",
			`<tr><td>ABC-008</td><td></td><td>別の作品</td><td><a href="/w/sougouwiki/d/C">架空秋子</a></td><td>2024/12/01</td><td></td></tr></table>`)
		f := &fake{t: t, queue: []response{{status: 200, body: search}, {status: 200, body: person}, {status: 200, body: eucJP(t, table)}}}
		s := NewSougouwiki()
		first, err := s.Query(context.Background(), f.session(), "ABC-007")
		if err != nil {
			t.Fatal(err)
		}
		second, err := s.Query(context.Background(), f.session(), "ABC-008")
		if err != nil {
			t.Fatal(err)
		}
		if first[0].Source != "sougouwiki" || len(first[0].Performers) != 2 || !reflect.DeepEqual(names(second[0].Performers), []string{"架空秋子"}) {
			t.Errorf("got = %v / %v, want = 2 performers / 架空秋子", first[0].Performers, second[0].Performers)
		}
		if len(f.calls) != 3 {
			t.Errorf("requests: got = %d, want = 3", len(f.calls))
		}
	})
	t.Run("test_an_unfound_code_is_a_miss_and_a_spent_budget_is_not_a_network_failure", func(t *testing.T) {
		f := &fake{t: t, queue: []response{{status: 200, body: []byte(`<div class="result-box"></div>`)}}}
		_, err := NewSougouwiki().Query(context.Background(), f.session(), "ABC-007")
		if reasonOf(err) != source.ReasonNotFound {
			t.Errorf("got = %v, want = %s", err, source.ReasonNotFound)
		}
		// The deadline half: a query's deadline is its context's, which
		// the session honors; there is no budget of the site's own.
	})
}

func TestFailures(t *testing.T) {
	big := []byte(strings.Repeat("x", source.DefaultPageLimit+1))
	for _, c := range []struct {
		name string
		resp response
		want source.Reason
	}{
		// test_block_budget_timeout_and_large_responses_are_bounded and
		// test_authentication_walls_are_told_apart_from_missing_pages and
		// test_every_failure_keeps_its_kind_wording_status_and_retry_flags:
		// the reasons, Mavio's names of Peach's kinds. Stopping the batch
		// after a block is the gate's, and the budget has no counterpart.
		{"http403", response{status: 403}, source.ReasonAuthRequired},
		{"http401", response{status: 401}, source.ReasonAuthRequired},
		{"login", response{location: "https://seesaawiki.jp/auth/login"}, source.ReasonAuthRequired},
		{"http429", response{status: 429}, source.ReasonRateLimited},
		{"http404", response{status: 404}, source.ReasonNotFound},
		{"http500", response{status: 500}, source.ReasonServer},
		{"challenge", response{status: 200, body: []byte("Just a moment")}, source.ReasonChallenge},
		{"redirect", response{location: root + "d/Other"}, source.ReasonParse},
		{"size", response{status: 200, body: big}, source.ReasonParse},
		{"timeout", response{err: errors.New("timeout")}, source.ReasonNetwork},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, routes: map[string]response{
				root + "d/Label":                   c.resp,
				"https://seesaawiki.jp/auth/login": {status: 200, body: []byte("<html>login</html>")},
				root + "d/Other":                   {status: 200, body: []byte("x")},
			}}
			_, err := NewSougouwiki().w.load(context.Background(), f.session(), root+"d/Label")
			if got := reasonOf(err); got != c.want {
				t.Errorf("got = %v (%v), want = %s", got, err, c.want)
			}
		})
	}
	t.Run("budget", func(t *testing.T) {
		t.Skip("Peach's per-batch request budget has no counterpart: the gate paces and cools a site down")
	})
}

func TestContract(t *testing.T) {
	w := NewSougouwiki().w
	t.Run("test_payload_keeps_every_table_key_and_only_adds_the_empty_contract_keys", func(t *testing.T) {
		r := rowsOf(t, w, fixture(t, "ABC-007", defaultActors), root+"d/Label")[0]
		got := r.record()
		want := source.Record{
			Source: "sougouwiki", Code: "ABC-007", URL: root + "d/Label", Title: "架空の作品", ReleaseDate: "2024-11-20",
			Performers: []source.Performer{{Name: "架空花子"}, {Name: "架空春子"}},
			Covers:     []string{"https://example.org/cover.jpg"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("record: got = %+v, want = %+v", got, want)
		}
		wantLinks := []personLink{{"架空花子", root + "d/OtherName"}, {"架空春子", root + "d/B"}}
		if r.table != "table_edit_1" || r.index != 1 || !reflect.DeepEqual(r.links, wantLinks) || !r.complete ||
			r.actressText != "架空花子 ／ 架空春子" || r.notes != "別版 ABC-008" {
			t.Errorf("evidence: got = %+v", r)
		}
	})
	t.Run("test_incomplete_cast_and_missing_photo_rows_are_fixed_key_by_key", func(t *testing.T) {
		dvd := rowsOf(t, w, fixture(t, "JAC-040", "未詳"), root+"d/Jackson")[0]
		if dvd.code != "JAC-040" || dvd.performers != nil || dvd.complete || len(dvd.links) != 0 || dvd.actressText != "未詳" || dvd.notes != "別版 ABC-008" {
			t.Errorf("dvd: got = %+v", dvd)
		}
		noPhoto := strings.ReplaceAll(strings.ReplaceAll(fixtureHTML("ABC-007", defaultActors), "<th>PHOTO</th>", ""),
			`<td><a href="https://example.org/cover.jpg">画像</a></td>`, "")
		r := rowsOf(t, w, eucJP(t, noPhoto), root+"d/Label")[0]
		if r.covers != nil || r.title != "架空の作品" || len(r.performers) != 2 {
			t.Errorf("no photo: got = %+v", r)
		}
	})
	t.Run("test_parse_reads_one_page_without_any_transport", func(t *testing.T) {
		p := &source.Page{URL: root + "d/Label", Body: fixture(t, "ABC-007", defaultActors)}
		r, err := w.parsePage(p, "abc-007")
		if err != nil || r.source != "sougouwiki" || r.code != "ABC-007" || r.url != root+"d/Label" {
			t.Errorf("got = %+v, %v", r, err)
		}
		if _, err := w.parsePage(p, "ABC-008"); reasonOf(err) != source.ReasonNotFound {
			t.Errorf("ABC-008: got = %v, want = %s", err, source.ReasonNotFound)
		}
	})
	t.Run("test_registered_under_the_existing_source_identity", func(t *testing.T) {
		if got := NewSougouwiki().Config().Name; got != "sougouwiki" {
			t.Errorf("got = %s, want = sougouwiki", got)
		}
	})
	t.Run("test_cli_outputs_community_candidates_without_the_chain_provider_or_ledger_changes", func(t *testing.T) {
		t.Skip("Peach's scrape_codes script and ledger have no counterpart in the plugin")
	})
}

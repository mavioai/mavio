// Ported from Peach's tests/test_metadata_dmm.py at commit 9ecef3d4: each
// case is named after the Peach test method it comes from.
package dmm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/replay"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

func TestReplay(t *testing.T) { replay.Run(t, replay.Dir(), New()) }

const (
	endpoint = "https://api.video.dmm.co.jp/graphql"
	pageURL  = "https://video.dmm.co.jp/av/content/?id=ssis00057"
	cover    = "https://awsimgsrc.dmm.co.jp/pics_dig/digital/video/ssis00057/ssis00057pl.jpg"
	sample   = "https://awsimgsrc.dmm.co.jp/pics_dig/digital/video/ssis00057/ssis00057-1.jpg"
)

// itemSSIS057 is ppvContent(id: "ssis00057") as DMM answered it on
// 2026-09-24, its description cut.
func itemSSIS057() map[string]any {
	return map[string]any{
		"id": "ssis00057", "title": "パンティーストッキングマニア 三宮つばき", "description": "新人OLの‘つばき’は才色兼備で",
		"makerContentId": "SSIS-057", "makerReleasedAt": "2021-05-06T15:00:00Z", "duration": 9069,
		"maker": map[string]any{"id": "3152", "name": "エスワン ナンバーワンスタイル"}, "label": map[string]any{"id": "3474", "name": "S1 NO.1 STYLE"},
		"series": nil, "actresses": []any{map[string]any{"id": "1062909", "name": "三宮つばき"}},
		"directors":    []any{map[string]any{"id": "110733", "name": "肉尊"}},
		"genres":       []any{map[string]any{"id": "6017", "name": "ギリモザ"}, map[string]any{"id": "4025", "name": "単体作品"}},
		"packageImage": map[string]any{"largeUrl": cover, "mediumUrl": strings.Replace(cover, "pl.jpg", "ps.jpg", 1)},
		"sampleImages": []any{map[string]any{"imageUrl": sample}},
	}
}

func itemFKOS006() map[string]any {
	return map[string]any{
		"id": "h_1721fkos00006", "title": "個人撮影6", "makerContentId": "FKOS-006", "makerReleasedAt": "2023-01-19T15:00:00Z",
		"duration": 3600, "maker": map[string]any{"id": "1", "name": "FKOS"}, "actresses": []any{}, "genres": []any{}, "packageImage": nil,
	}
}

func with(m map[string]any, kv ...any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// expectedSSIS057 is the record of itemSSIS057.
func expectedSSIS057() source.Record {
	return source.Record{
		Source: "dmm", Code: "SSIS-057", URL: pageURL, Title: "パンティーストッキングマニア 三宮つばき",
		Overview:   "新人OLの‘つばき’は才色兼備で",
		Performers: []source.Performer{{Name: "三宮つばき", IDs: map[string]string{"dmm": "1062909"}}},
		Studio:     "エスワン ナンバーワンスタイル", Label: "S1 NO.1 STYLE", Director: "肉尊",
		StudioIDs: map[string]string{"dmm_maker": "3152"}, LabelIDs: map[string]string{"dmm_label": "3474"},
		ReleaseDate: "2021-05-07", Runtime: 151.15, Tags: []string{"ギリモザ", "単体作品"},
		Covers: []string{cover}, Samples: []string{sample}, IDs: map[string]string{"dmm_cid": "ssis00057"},
	}
}

// call is a request the fake API saw.
type call struct {
	method, url, referer, contentType, query string
	variables                                map[string]any
}

// fake answers queries by their body: searches with contents, details by
// cid from items (a status code answers with that status).
type fake struct {
	contents []string
	items    map[string]any
	reply    func(body []byte) (int, []byte)

	mu    sync.Mutex
	calls []call
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(r.Body)
	status, out := 200, []byte(nil)
	if f.reply != nil {
		status, out = f.reply(body)
	} else {
		var p struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, err
		}
		f.mu.Lock()
		f.calls = append(f.calls, call{r.Method, r.URL.String(), r.Header.Get("Referer"), r.Header.Get("Content-Type"), p.Query, p.Variables})
		f.mu.Unlock()
		if p.Query == SearchQuery {
			var rows []any
			for _, c := range f.contents {
				rows = append(rows, map[string]any{"id": c})
			}
			out = mustJSON(map[string]any{"data": map[string]any{"legacySearchPPV": map[string]any{"result": map[string]any{"contents": rows}}}})
		} else {
			it := f.items[p.Variables["id"].(string)]
			if st, ok := it.(int); ok {
				status, it = st, nil
			}
			out = mustJSON(map[string]any{"data": map[string]any{"ppvContent": it}})
		}
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(out)), Request: r}, nil
}

func (f *fake) session() *source.Session { return &source.Session{HTTP: &http.Client{Transport: f}} }

// asked lists the queries sent: "detail <cid>" or "search <word>".
func (f *fake) asked() []string {
	var out []string
	for _, c := range f.calls {
		if c.query == SearchQuery {
			out = append(out, "search "+c.variables["queryWord"].(string))
		} else {
			out = append(out, "detail "+c.variables["id"].(string))
		}
	}
	return out
}

func query(t *testing.T, f *fake, code string) (source.Record, error) {
	t.Helper()
	recs, err := New().Query(context.Background(), f.session(), code)
	if err != nil {
		return source.Record{}, err
	}
	return recs[0], nil
}

func reasonOf(err error) source.Reason {
	var f *source.Failure
	if errors.As(err, &f) {
		return f.Reason
	}
	return ""
}

func eq(t *testing.T, field string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got = %#v, want = %#v", field, got, want)
	}
}

func TestCodeMapping(t *testing.T) {
	t.Run("test_dmm_product_identity_keeps_the_release_suffix_and_uses_the_dmm_namespace", func(t *testing.T) {
		// Peach's code_from_cid is libs/jav's FromProduct in Mavio.
		for product, want := range map[string]string{
			"1dandy00899": "DANDY-899", "118abw00220": "ABW-220", "h_086iqqq00026": "IQQQ-026",
			"1dandy00851c": "DANDY-851C", "48midv00012ai": "MIDV-012AI",
		} {
			c, _ := jav.FromProduct(product)
			eq(t, product, c.Display, want)
		}
		if c, ok := jav.FromProduct("opaque_cid"); ok {
			t.Errorf("opaque_cid: got = %q, want = none", c.Display)
		}
	})
	t.Run("test_sod_bonus_edition_maps_to_the_regular_release", func(t *testing.T) {
		for product, want := range map[string]string{"1sdjs00304v": "SDJS-304", "1start00644v": "START-644"} {
			c, _ := jav.FromProduct(product)
			eq(t, product, c.Display, want)
		}
	})
	t.Run("test_code_parts_keep_the_numeric_prefix_and_the_digits_as_written", func(t *testing.T) {
		for code, want := range map[string]Parts{
			"SSIS-057": {"", "SSIS", "057"}, "ssis057": {"", "SSIS", "057"},
			"300MIUM-1239": {"300", "MIUM", "1239"}, "MIDV-012ai": {"", "MIDV", "012AI"},
		} {
			got, ok := CodeParts(code)
			if !ok || got != want {
				t.Errorf("CodeParts(%q): got = %v %v, want = %v", code, got, ok, want)
			}
		}
		for _, code := range []string{"", "FC2-PPV-1812235", "092415_001", "n0780"} {
			if got, ok := CodeParts(code); ok {
				t.Errorf("CodeParts(%q): got = %v, want = none", code, got)
			}
		}
	})
	t.Run("test_the_guess_is_lowercase_letters_and_five_digits", func(t *testing.T) {
		for code, want := range map[string]string{
			"SSIS-057": "ssis00057", "START-640": "start00640", "300MIUM-1239": "300mium01239",
			"DANDY-851C": "dandy00851c", "092415_001": "",
		} {
			eq(t, code, GuessedCID(code), want)
		}
	})
	matching := []struct {
		name, code string
		cids, want []string
	}{
		{
			"test_matching_cids_compare_the_letters_and_the_number_not_the_substring", "SSIS-057",
			[]string{"ssis00570", "ssis00579", "ssis00057", "1ssis00057"},
			[]string{"ssis00057", "1ssis00057"},
		},
		{
			"test_matching_cids_compare_the_letters_and_the_number_not_the_substring", "ERK-116",
			[]string{"h_1838erkr01116", "gerk116", "erk116"},
			[]string{"erk116"},
		},
		{
			"test_matching_cids_compare_the_letters_and_the_number_not_the_substring", "FKOS-006",
			[]string{"h_1721fkos00006"},
			[]string{"h_1721fkos00006"},
		},
		{
			"test_matching_cids_compare_the_letters_and_the_number_not_the_substring", "FNS-061",
			[]string{"1fns00061"},
			[]string{"1fns00061"},
		},
		{
			"test_suffixed_variants_sort_after_the_plain_cid", "MIDV-012",
			[]string{"48midv00012ai", "midv00127", "midv00012", "48midv00012"},
			[]string{"midv00012", "48midv00012", "48midv00012ai"},
		},
		{
			"test_suffixed_variants_sort_after_the_plain_cid", "DANDY-851C",
			[]string{"1dandy00851", "1dandy00851c", "1dandy00851ai"},
			[]string{"1dandy00851c"},
		},
		{
			"test_a_numeric_prefix_in_the_code_must_lead_the_cid", "300MIUM-1239",
			[]string{"300mium01239", "mium01239", "259mium01239"},
			[]string{"300mium01239"},
		},
		{"test_a_numeric_prefix_in_the_code_must_lead_the_cid", "092415_001", []string{"anything"}, []string{}},
	}
	for _, c := range matching {
		t.Run(c.name+"/"+c.code, func(t *testing.T) {
			got := MatchingCIDs(c.code, c.cids)
			if got == nil {
				got = []string{}
			}
			eq(t, "MatchingCIDs", got, c.want)
		})
	}
	t.Run("test_release_date_is_the_japanese_calendar_day", func(t *testing.T) {
		for in, want := range map[string]string{
			"2021-05-06T15:00:00Z": "2021-05-07", "2026-10-21T15:00:00+00:00": "2026-10-22",
			"2021-05-07": "2021-05-07", "2021-05-07T00:00:00": "2021-05-07",
			"not a date at all": "not a date", "": "",
		} {
			eq(t, in, ReleaseDate(in), want)
		}
	})
}

func TestSite(t *testing.T) {
	t.Run("test_the_config_and_the_endpoint", func(t *testing.T) {
		c := New().Config()
		// A zero interval is the default two seconds, Peach's 2.0.
		eq(t, "config", []any{c.Name, c.Label, c.Stage, c.Interval, c.Cookie, c.PageLimit},
			[]any{"dmm", "DMM / FANZA", source.StageOfficial, time.Duration(0), false, int64(1 << 20)})
		eq(t, "endpoint", Endpoint(), endpoint)
		eq(t, "content", ContentURL("ssis00057"), pageURL)
		eq(t, "content", ContentURL("h_1721fkos00006"), strings.Replace(pageURL, "ssis00057", "h_1721fkos00006", 1))
	})
	t.Run("test_parse_reads_the_content_json_without_any_transport", func(t *testing.T) {
		r, err := parse(mustJSON(itemSSIS057()), pageURL, "SSIS-057")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "record", r, expectedSSIS057())
	})
	t.Run("test_parse_tolerates_missing_fields_and_null_objects", func(t *testing.T) {
		body := `{"id": "ssis00057", "title": "x", "series": null, "packageImage": null, "duration": 0}`
		r, err := parse([]byte(body), pageURL, "SSIS-057")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "fields", []any{r.Series, r.Director, r.ReleaseDate, r.Runtime, r.Covers, r.Tags, r.Performers},
			[]any{"", "", "", 0.0, []string(nil), []string{}, []source.Performer(nil)})
	})
	t.Run("test_query_hits_the_guessed_cid_in_one_post", func(t *testing.T) {
		f := &fake{items: map[string]any{"ssis00057": itemSSIS057()}}
		r, err := query(t, f, "SSIS-057")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "record", r, expectedSSIS057())
		eq(t, "asked", f.asked(), []string{"detail ssis00057"})
		eq(t, "call", f.calls[0], call{"POST", endpoint, "https://api.video.dmm.co.jp/", "application/json", DetailQuery, map[string]any{"id": "ssis00057"}})
	})
	t.Run("test_query_falls_back_to_the_search_when_the_guess_is_not_on_dmm", func(t *testing.T) {
		f := &fake{contents: []string{"h_1721fkos00006"}, items: map[string]any{"h_1721fkos00006": itemFKOS006()}}
		r, err := query(t, f, "FKOS-006")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "record", []any{r.Code, r.IDs["dmm_cid"], r.ReleaseDate, r.Covers}, []any{"FKOS-006", "h_1721fkos00006", "2023-01-20", []string(nil)})
		eq(t, "asked", f.asked(), []string{"detail fkos00006", "search FKOS 006", "detail h_1721fkos00006"})
		eq(t, "variables", f.calls[1].variables, map[string]any{"limit": float64(SearchLimit), "sort": "RELEASE_DATE", "queryWord": "FKOS 006"})
	})
	t.Run("test_a_detail_that_is_another_film_is_not_trusted", func(t *testing.T) {
		other := with(itemSSIS057(), "id", "ssis00570", "makerContentId", "SSIS-570")
		f := &fake{
			contents: []string{"1ssis00057", "2ssis00057"},
			items:    map[string]any{"1ssis00057": other, "2ssis00057": with(itemSSIS057(), "id", "2ssis00057")},
		}
		r, err := query(t, f, "SSIS-057")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "cid", r.IDs["dmm_cid"], "2ssis00057")
		eq(t, "asked", f.asked(), []string{"detail ssis00057", "search SSIS 057", "detail 1ssis00057", "detail 2ssis00057"})
	})
	t.Run("test_search_hits_are_capped_and_the_guess_is_not_asked_twice", func(t *testing.T) {
		f := &fake{contents: []string{"midv00012", "48midv00012", "48midv00012ai"}, items: map[string]any{}}
		_, err := query(t, f, "MIDV-012")
		eq(t, "reason", reasonOf(err), source.ReasonNotFound)
		eq(t, "asked", f.asked(), []string{"detail midv00012", "search MIDV 012", "detail 48midv00012", "detail 48midv00012ai"})
		eq(t, "attempts", len(f.asked())-2, DetailAttempts)
	})
	t.Run("test_the_provider_payload_equals_the_snapshot_shape_field_for_field", func(t *testing.T) {
		t.Skip("Peach's LibraryMetadataProvider is not ported; the record against Peach's payload is checked by TestReplay")
	})
	t.Run("test_failures_come_through_the_shared_reason_table", func(t *testing.T) {
		f := &fake{}
		_, err := query(t, f, "FC2-PPV-1812235")
		eq(t, "unrecognized", reasonOf(err), source.ReasonNotFound)
		eq(t, "unrecognized calls", len(f.calls), 0)
		_, err = parse(mustJSON(with(itemSSIS057(), "makerContentId", "SSIS-570", "id", "ssis00570")), pageURL, "SSIS-057")
		eq(t, "mismatch", reasonOf(err), source.ReasonParse)
		for _, body := range []string{"<html>maintenance</html>", "[1, 2]", `{"title": "no id"}`} {
			_, err := parse([]byte(body), pageURL, "SSIS-057")
			eq(t, body, reasonOf(err), source.ReasonParse)
		}
	})
	t.Run("test_a_refused_query_and_a_non_json_reply_are_parse_errors", func(t *testing.T) {
		f := &fake{reply: func([]byte) (int, []byte) {
			return 200, []byte(`{"errors": [{"message": "Cannot query field \"largeUrl\""}]}`)
		}}
		_, err := query(t, f, "SSIS-057")
		eq(t, "refused", reasonOf(err), source.ReasonParse)
		if err == nil || !strings.Contains(err.Error(), `Cannot query field "largeUrl"`) {
			t.Errorf("refused: got = %v, want = the site's message", err)
		}
		f = &fake{reply: func([]byte) (int, []byte) { return 200, []byte("<html>Just a moment</html>") }}
		_, err = query(t, f, "SSIS-057")
		eq(t, "not json", reasonOf(err), source.ReasonParse)
	})
	t.Run("test_transport_tiers_keep_their_semantics", func(t *testing.T) {
		for status, want := range map[int]source.Reason{503: source.ReasonServer, 422: source.ReasonNetwork} {
			_, err := query(t, &fake{items: map[string]any{"ssis00057": status}}, "SSIS-057")
			var fl *source.Failure
			if !errors.As(err, &fl) || fl.Reason != want || fl.Status != status {
				t.Errorf("HTTP %d: got = %v, want = %s %d", status, err, want, status)
			}
		}
		paused := source.Fail(source.ReasonRateLimited, "cooling down")
		ss := (&fake{}).session()
		ss.Gate = gate{paused}
		_, err := New().Query(context.Background(), ss, "SSIS-057")
		if !errors.Is(err, paused) {
			t.Errorf("paused: got = %v, want = %v", err, paused)
		}
	})
}

// gate refuses every request with err.
type gate struct{ err error }

func (g gate) Wait(context.Context, source.Config) error { return g.err }
func (gate) Failed(source.Config, *source.Failure)       {}
func (gate) Succeeded(source.Config)                     {}

func TestActressWorks(t *testing.T) {
	for _, name := range []string{
		"test_pages_until_the_catalogue_says_there_is_no_more",
		"test_a_page_with_a_seen_work_stops_paging_and_skips_its_codes",
		"test_the_first_poll_stops_at_the_limit",
		"test_an_empty_catalogue_is_zero_works_not_a_failure",
		"test_failures_are_classified",
		"test_rate_limits_cool_the_whole_source",
	} {
		t.Run(name, func(t *testing.T) {
			t.Skip("DMM's actress works feed (Peach's actress_works) is a list capability outside the source.Source contract and is not ported here")
		})
	}
}

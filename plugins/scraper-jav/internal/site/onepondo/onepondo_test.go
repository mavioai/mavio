// Tests ported from Peach (commit 9ecef3d4): tests/test_metadata_1pondo.py.
package onepondo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

const (
	cover  = "https://www.1pondo.tv/moviepages/112312_478/images/str.jpg"
	detail = "https://www.1pondo.tv/dyn/phpauto/movie_details/movie_id/112312_478.json"
)

type options struct {
	movie                  string
	duration               any
	actresses, english     []string
	noThumbs               bool
	setActresses, setEnFor bool
}

func details(o options) string {
	movie := o.movie
	if movie == "" {
		movie = "112312_478"
	}
	actresses, english := []string{"飯岡かなこ"}, []string{"Kanako Iioka"}
	if o.setActresses {
		actresses = o.actresses
	}
	if o.setEnFor {
		english = o.english
	}
	var duration any = 3874
	if o.duration != nil {
		duration = o.duration
	}
	actor := ""
	if len(actresses) > 0 {
		actor = actresses[0]
	}
	raw := map[string]any{
		"MovieID": movie, "Title": "裸演奏 〜第5回演奏会・ホルン〜", "Release": "2012-11-23", "Duration": duration,
		"Desc": "楽器とエロスのハーモニー。", "DescEn": nil, "Series": "裸演奏", "SeriesEn": "Hadaka Enso",
		"Actor": actor, "ActressesJa": actresses, "ActressesEn": english,
		"UCNAME": []string{"AV女優", "スレンダー", "中出し", "720p"}, "SiteID": 2470, "Status": true,
		"MovieThumb": "https://www.1pondo.tv/moviepages/" + movie + "/images/thum_b.jpg",
	}
	if !o.noThumbs {
		for _, f := range []string{"ThumbLow", "ThumbMed", "ThumbHigh", "ThumbUltra"} {
			raw[f] = "https://www.1pondo.tv/moviepages/" + movie + "/images/str.jpg"
		}
	}
	b, _ := json.Marshal(raw)
	return string(b)
}

// null is a JSON null duration.
type null struct{}

func (null) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

func parseDetails(t *testing.T, body, code string) (source.Record, error) {
	t.Helper()
	return parse(&source.Page{URL: detail, Body: []byte(body)}, code)
}

func mustParse(t *testing.T, body, code string) source.Record {
	t.Helper()
	r, err := parseDetails(t, body, code)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return r
}

type fake struct {
	pages map[string]string
	calls []string
}

func (f *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls = append(f.calls, req.URL.String()+" "+req.Header.Get("Referer"))
	body, ok := f.pages[req.URL.String()]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func failure(err error) (source.Reason, string) {
	if f, ok := errors.AsType[*source.Failure](err); ok {
		return f.Reason, f.Message
	}
	return "", ""
}

func TestOnePondoCode(t *testing.T) {
	t.Run("test_the_shop_writes_the_code_with_an_underscore", func(t *testing.T) {
		for _, tt := range []struct{ code, want string }{{"112312_478", "112312_478"}, {"092415-001", "092415_001"}} {
			if got := movieID(tt.code); got != tt.want {
				t.Errorf("movieID(%q): got = %q, want = %q", tt.code, got, tt.want)
			}
		}
		if got, want := detailURL("092415-001"), "https://www.1pondo.tv/dyn/phpauto/movie_details/movie_id/092415_001.json"; got != want {
			t.Errorf("got = %q, want = %q", got, want)
		}
	})
	t.Run("test_codes_that_are_not_dated_ask_nowhere", func(t *testing.T) {
		for _, code := range []string{"ABW-358", "FC2-PPV-4364209", "n1234", "125735-816", ""} {
			if got := movieID(code); got != "" {
				t.Errorf("movieID(%q): got = %q, want = \"\"", code, got)
			}
			if got := detailURL(code); got != "" {
				t.Errorf("detailURL(%q): got = %q, want = \"\"", code, got)
			}
		}
		f := &fake{}
		_, err := New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: f}}, "ABW-358")
		if r, _ := failure(err); r != source.ReasonNotFound {
			t.Errorf("got = %v, want = %v", r, source.ReasonNotFound)
		}
		if len(f.calls) != 0 {
			t.Errorf("got = %v, want = no requests", f.calls)
		}
	})
	t.Run("test_only_local_evidence_names_this_studio", func(t *testing.T) {
		tests := []struct {
			evidence []string
			want     bool
		}{
			{[]string{"B:/云下载/[JAV] [Uncensored] 1pon 112312_478/x.mp4", "", ""}, true},
			{[]string{"B:/MVP/1pondo-092415_159-001-FHD/x.mp4", "x.mp4", ""}, true},
			{[]string{"", "", "一本道"}, true},
			{[]string{"B:/云下载/Carib-040221-001-FHD/x.mp4", "x.mp4", "カリビアンコム"}, false},
			{nil, false},
		}
		for _, tt := range tests {
			if got := namesThisStudio(tt.evidence...); got != tt.want {
				t.Errorf("namesThisStudio(%q): got = %v, want = %v", tt.evidence, got, tt.want)
			}
		}
	})
}

func TestApplies(t *testing.T) {
	tests := []struct {
		code     string
		evidence []string
		want     bool
	}{
		{"112312_478", []string{"[JAV] 1pon 112312_478.mp4"}, true},
		{"112312-478", []string{"", "一本道"}, true},
		{"112312_478", []string{"Carib-112312-478.mp4"}, false},
		{"ABW-358", []string{"1pondo"}, false},
		{"125735_816", []string{"1pondo VID_20220818_125735_816.mp4"}, false},
	}
	for _, tt := range tests {
		if got := New().Applies(tt.code, tt.evidence); got != tt.want {
			t.Errorf("Applies(%q, %q): got = %v, want = %v", tt.code, tt.evidence, got, tt.want)
		}
	}
}

func TestOnePondoDetail(t *testing.T) {
	whole := source.Record{
		Source: "1pondo", Code: "112312_478", URL: "https://www.1pondo.tv/movies/112312_478/",
		Title: "裸演奏 〜第5回演奏会・ホルン〜", Overview: "楽器とエロスのハーモニー。",
		Performers: []source.Performer{{Name: "飯岡かなこ", Romaji: "Kanako Iioka"}},
		Studio:     "一本道", Series: "裸演奏", ReleaseDate: "2012-11-23", Runtime: 64.57,
		Tags: []string{"AV女優", "スレンダー", "中出し", "720p"}, Covers: []string{cover},
		IDs: map[string]string{"onepondo": "112312_478"},
	}
	t.Run("test_the_work_json_gives_every_field_the_review_card_shows", func(t *testing.T) {
		r := mustParse(t, details(options{}), "112312_478")
		got := []any{r.Code, r.IDs["onepondo"], r.URL, r.Title, r.ReleaseDate, r.Studio, r.Series, r.Tags, r.Covers}
		want := []any{whole.Code, "112312_478", whole.URL, whole.Title, whole.ReleaseDate, Studio, whole.Series, whole.Tags, whole.Covers}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
	})
	t.Run("test_the_whole_payload_matches_the_snapshot_shape_key_by_key", func(t *testing.T) {
		if r := mustParse(t, details(options{}), "112312_478"); !reflect.DeepEqual(r, whole) {
			t.Errorf("got = %+v, want = %+v", r, whole)
		}
	})
	t.Run("test_the_runtime_arrives_in_seconds_and_lands_in_minutes", func(t *testing.T) {
		for _, tt := range []struct {
			duration any
			want     float64
		}{{nil, 64.57}, {0, 0}, {null{}, 0}} {
			if got := mustParse(t, details(options{duration: tt.duration}), "112312_478").Runtime; got != tt.want {
				t.Errorf("duration %v: got = %v, want = %v", tt.duration, got, tt.want)
			}
		}
	})
	t.Run("test_the_japanese_name_is_the_identity_and_the_romaji_follows_as_an_alias", func(t *testing.T) {
		r := mustParse(t, details(options{setActresses: true, actresses: []string{"白咲碧", "陽菜"}, setEnFor: true, english: []string{"Aoi Shirosaki", "Hina"}}), "112312_478")
		want := []source.Performer{{Name: "白咲碧", Romaji: "Aoi Shirosaki"}, {Name: "陽菜", Romaji: "Hina"}}
		if !reflect.DeepEqual(r.Performers, want) {
			t.Errorf("got = %+v, want = %+v", r.Performers, want)
		}
	})
	t.Run("test_a_work_with_only_the_single_actor_field_still_names_her", func(t *testing.T) {
		r := mustParse(t, details(options{setEnFor: true, english: []string{}}), "112312_478")
		if want := []source.Performer{{Name: "飯岡かなこ"}}; !reflect.DeepEqual(r.Performers, want) {
			t.Errorf("got = %+v, want = %+v", r.Performers, want)
		}
	})
	t.Run("test_another_works_json_is_not_this_ones_data", func(t *testing.T) {
		for _, tt := range []struct{ body, code string }{
			{details(options{movie: "092415_001"}), "112312_478"},
			{"null", "112312_478"},
			{details(options{}), "ABW-358"},
		} {
			_, err := parseDetails(t, tt.body, tt.code)
			if r, _ := failure(err); r != source.ReasonNotFound {
				t.Errorf("%s %.30s: got = %v, want = %v", tt.code, tt.body, r, source.ReasonNotFound)
			}
		}
	})
	t.Run("test_a_body_that_is_not_json_is_a_changed_site_not_a_missing_work", func(t *testing.T) {
		_, err := parseDetails(t, "<html>维护中</html>", "112312_478")
		if r, _ := failure(err); r != source.ReasonParse {
			t.Errorf("got = %v, want = %v", r, source.ReasonParse)
		}
	})
	t.Run("test_the_cover_falls_back_to_the_list_thumb_when_the_still_is_missing", func(t *testing.T) {
		r := mustParse(t, details(options{noThumbs: true}), "112312_478")
		if want := []string{"https://www.1pondo.tv/moviepages/112312_478/images/thum_b.jpg"}; !reflect.DeepEqual(r.Covers, want) {
			t.Errorf("got = %v, want = %v", r.Covers, want)
		}
		if Config.Name != "1pondo" {
			t.Errorf("got = %q, want = 1pondo", Config.Name)
		}
	})
}

func TestOnePondoQuery(t *testing.T) {
	t.Run("test_the_json_is_asked_on_the_shop_host_with_its_own_page_limit", func(t *testing.T) {
		f := &fake{pages: map[string]string{detail: details(options{})}}
		rs, err := New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: f}}, "112312-478")
		if err != nil {
			t.Fatal(err)
		}
		if got, want := rs[0].Title, "裸演奏 〜第5回演奏会・ホルン〜"; got != want {
			t.Errorf("got = %q, want = %q", got, want)
		}
		if want := []string{detail + " https://www.1pondo.tv/"}; !reflect.DeepEqual(f.calls, want) {
			t.Errorf("got = %v, want = %v", f.calls, want)
		}
		if Config.PageLimit != 1<<20 {
			t.Errorf("got = %d, want = %d", Config.PageLimit, 1<<20)
		}
	})
	t.Run("test_a_withdrawn_work_answers_404_and_reads_as_absent", func(t *testing.T) {
		_, err := New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: &fake{}}}, "112312_478")
		if r, msg := failure(err); r != source.ReasonNotFound || msg != "1pondo does not have the work" {
			t.Errorf("got = %v %q, want = not_found", r, msg)
		}
	})
}

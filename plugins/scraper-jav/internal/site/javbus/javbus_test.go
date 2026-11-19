// Ported from Peach at commit 9ecef3d4: the JavBus cases of
// tests/test_community_catalog.py (CommunityCatalogTests) and of
// tests/test_scraping_access.py; each case is named after the Peach test
// method it comes from.
package javbus

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/replay"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

func TestReplay(t *testing.T) { replay.Run(t, replay.Dir(), New()) }

const (
	title       = "涼森れむ流 HOW TO SEX！！"
	javbusCover = "https://www.javbus.com/pics/cover/9x2a_b.jpg"
	javbusWork  = "https://www.javbus.com/ABW-358"
)

// workPage is shaped after a JavBus work page from Peach's maker lookup
// cache (PRED-340): line breaks and indentation between the field lines,
// the actresses outside them.
const workPage = "<h3>ABW-358 " + title + "</h3>\n" +
	`<a class="bigImage" href="/pics/cover/9x2a_b.jpg"><img src="/pics/cover/9x2a_b.jpg"></a>` + "\n" +
	`<p><span class="header">識別碼:</span> <span style="color:#CC0000;">ABW-358</span>` + "\n</p>\n" +
	`<p><span class="header">發行日期:</span> 2023-05-26</p>` + "\n" +
	`<p><span class="header">長度:</span> 210分鐘</p>` + "\n" +
	`<p><span class="header">製作商:</span> <a href="https://www.javbus.com/studio/x">プレステージ</a>` + "\n" +
	`            </p>            <p><span class="header">發行商:</span> ` +
	`<a href="https://www.javbus.com/label/y">ABSOLUTELY WONDERFUL</a>` + "\n</p>" +
	`<p class="header">類別:<span id="genre-toggle"></span></p>` + "\n" +
	`<div class="star-name"><a href="https://www.javbus.com/star/z" title="涼森れむ">涼森れむ</a></div>`

var wantABW358 = source.Record{
	Source: "javbus", Code: "ABW-358", URL: javbusWork, Title: title,
	Performers: []source.Performer{{Name: "涼森れむ"}}, Studio: "プレステージ", Label: "ABSOLUTELY WONDERFUL",
	ReleaseDate: "2023-05-26", Runtime: 210, Covers: []string{javbusCover},
}

// serve answers the pages by URL, 404 for any other; seen keeps the
// requests.
type serve struct {
	pages map[string]string
	seen  []*http.Request
}

func (s *serve) RoundTrip(r *http.Request) (*http.Response, error) {
	s.seen = append(s.seen, r)
	body, ok := s.pages[r.URL.String()]
	status := 200
	if !ok {
		status = 404
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func work(t *testing.T, s *serve, code string) (source.Record, error) {
	t.Helper()
	recs, err := New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: s}}, code)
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

func TestCommunityCatalog(t *testing.T) {
	t.Run("test_javbus_reads_the_work_page_fields_and_the_big_cover", func(t *testing.T) {
		r, err := work(t, &serve{pages: map[string]string{javbusWork: workPage}}, "ABW-358")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "fields", []any{r.Code, r.Title, r.Studio, r.Label, r.ReleaseDate, r.Runtime},
			[]any{"ABW-358", title, "プレステージ", "ABSOLUTELY WONDERFUL", "2023-05-26", 210.0})
		eq(t, "performers", r.Performers, []source.Performer{{Name: "涼森れむ"}})
		eq(t, "url and covers", []any{r.URL, r.Covers}, []any{javbusWork, []string{javbusCover}})
	})
	t.Run("test_javbus_tells_a_missing_code_apart_from_its_age_gate", func(t *testing.T) {
		_, err := work(t, &serve{}, "ABW-358")
		eq(t, "404", reasonOf(err), source.ReasonNotFound)
		other := strings.Replace(workPage, ">ABW-358</span>", ">ABW-359</span>", 1)
		_, err = work(t, &serve{pages: map[string]string{javbusWork: other}}, "ABW-358")
		eq(t, "another code", reasonOf(err), source.ReasonNotFound)
		_, err = work(t, &serve{pages: map[string]string{javbusWork: "<html><title>Age Verification JavBus</title></html>"}}, "ABW-358")
		eq(t, "age gate", reasonOf(err), source.ReasonAuthRequired)
		if err == nil || !strings.Contains(err.Error(), "cookie") {
			t.Errorf("age gate: got = %v, want = a message asking for the cookie", err)
		}
	})
	t.Run("test_javbus_payload_equals_the_snapshot_shape_field_for_field", func(t *testing.T) {
		r, err := work(t, &serve{pages: map[string]string{javbusWork: workPage}}, "ABW-358")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "record", r, wantABW358)
		p, err := parse(&source.Page{URL: javbusWork, Body: []byte(workPage)}, "ABW-358")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "parse alone", p, r)
	})
	t.Run("test_the_two_sites_report_failures_through_the_shared_reason_table", func(t *testing.T) {
		// The JavBus half; the JavDB half belongs to the javdb package.
		_, err := work(t, &serve{pages: map[string]string{javbusWork: "<html>Age Verification</html>"}}, "ABW-358")
		eq(t, "age gate", reasonOf(err), source.ReasonAuthRequired)
		_, err = work(t, &serve{}, "ABW-358")
		eq(t, "404", reasonOf(err), source.ReasonNotFound)
	})
}

func TestScrapingAccess(t *testing.T) {
	t.Run("test_javbus_language_preference_reaches_checks_and_work_pages", func(t *testing.T) {
		// The work page half: the request is in Chinese and carries the
		// cookie. The connection check and the cover request are the
		// plugin's access layer, not this site's.
		page := `<h3>ABW-123 测试作品</h3>` +
			`<p><span class="header">識別碼:</span> ABW-123</p>` +
			`<a class="bigImage" href="/imgs/cover/test.jpg"></a>`
		s := &serve{pages: map[string]string{"https://www.javbus.com/ABW-123": page}}
		ss := &source.Session{HTTP: &http.Client{Transport: s}, Cookies: map[string]string{"javbus": "PHPSESSID=test-session"}}
		recs, err := New().Query(context.Background(), ss, "ABW-123")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "code", recs[0].Code, "ABW-123")
		eq(t, "covers", recs[0].Covers, []string{"https://www.javbus.com/imgs/cover/test.jpg"})
		eq(t, "Accept-Language", s.seen[0].Header.Get("Accept-Language"), AcceptLanguage)
		if c := s.seen[0].Header.Get("Cookie"); !strings.Contains(c, "PHPSESSID=test-session") {
			t.Errorf("cookie: got = %q, want = PHPSESSID=test-session", c)
		}
	})
}

// Ported from Peach's tests/test_community_catalog.py at commit 9ecef3d4
// (the AVBase cases of CommunityCatalogTests): each case is named after the
// Peach test method it comes from.
package avbase

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/replay"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

func TestReplay(t *testing.T) { replay.Run(t, replay.Dir(), New()) }

const (
	title    = "涼森れむ流 HOW TO SEX！！"
	dmmCover = "https://pics.dmm.co.jp/mono/movie/adult/118abw358/118abw358pl.jpg"
	mgsCover = "https://image.mgstage.com/images/prestige/abw/358/pb_e_abw-358.jpg"

	searchABW358 = "https://www.avbase.net/works?q=ABW-358"
	searchLUXU   = "https://www.avbase.net/works?q=259LUXU-1514"

	luxuTitle = "ラグジュTV 1485 綺麗で笑顔が素敵な看護師さんが「普通のセックスでは物足りない…」と刺激を求めて登場！"
	luxuCover = "https://image.mgstage.com/images/luxutv/sp/259luxu/1514/pake-03_sp-259luxu-1514.jpg"
)

// dataABW358 has another work first and, among the work's listings, a
// compilation that contains it, whose title and product ID are not the
// work's: its cover and maker must not be taken.
const dataABW358 = `{"props": {"pageProps": {"works": [
  {"work_id": "ABW-3580", "title": "別の作品", "products": []},
  {"prefix": "prestige", "work_id": "ABW-358", "title": "` + title + `", "actors": [{"name": "涼森れむ"}], "products": [
    {"source": "duga", "title": "総集編 8時間", "product_id": "prestige-9999",
     "image_url": "https://pic.duga.jp/unsecure/prestige/9999/noauth/jacket.jpg", "maker": {"name": "別メーカー"}},
    {"source": "mgstage", "title": "` + title + `", "product_id": "ABW-358", "image_url": "` + mgsCover + `",
     "maker": {"name": "プレステージ"}, "date": "Tue May 23 2023 09:00:00 GMT+0900"},
    {"source": "fanza", "title": "` + title + `", "product_id": "118abw358", "image_url": "` + dmmCover + `",
     "maker": {"name": "プレステージ"}, "label": {"name": "ABSOLUTELY WONDERFUL"},
     "date": "Fri May 26 2023 09:00:00 GMT+0900", "iteminfo": {"director": "監督A"}}
  ]}
]}}}`

// dataLUXU is 259LUXU-1514's page as measured: the work's title is the
// FANZA compilation's; only the MGStage listing sells the work itself.
const dataLUXU = `{"props": {"pageProps": {"works": [
  {"work_id": "259LUXU-1514", "title": "FIRST CLASS ファーストクラス File/006",
   "actors": [{"name": "東條なつ"}], "products": [
     {"source": "fanza", "title": "FIRST CLASS ファーストクラス File/006", "product_id": "118sng013",
      "image_url": "https://pics.dmm.co.jp/mono/movie/adult/118sng013/118sng013pl.jpg",
      "maker": {"name": "プレステージ"}, "label": {"name": "SINGLE"},
      "series": {"name": "FIRST CLASS ファーストクラス"},
      "date": "Fri Aug 16 2024 09:00:00 GMT+0900"},
     {"source": "mgstage", "title": "` + luxuTitle + `", "product_id": "259LUXU-1514", "image_url": "` + luxuCover + `",
      "maker": {"name": "ラグジュTV"}, "series": {"name": "ラグジュTV"},
      "date": "Fri Nov 19 2021 09:00:00 GMT+0900"}
  ]}
]}}}`

func page(data string) []byte {
	return []byte(`<html><script id="__NEXT_DATA__" type="application/json">` + data + `</script></html>`)
}

// serve answers the pages by URL, 404 for any other.
type serve map[string][]byte

func (s serve) RoundTrip(r *http.Request) (*http.Response, error) {
	body, ok := s[r.URL.String()]
	status := 200
	if !ok {
		status = 404
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func work(t *testing.T, pages serve, code string) (source.Record, error) {
	t.Helper()
	recs, err := New().Query(context.Background(), &source.Session{HTTP: &http.Client{Transport: pages}}, code)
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

var (
	wantABW358 = source.Record{
		Source: "avbase", Code: "ABW-358", URL: "https://www.avbase.net/works/prestige:ABW-358", Title: title,
		Performers: []source.Performer{{Name: "涼森れむ"}}, Studio: "プレステージ", Label: "ABSOLUTELY WONDERFUL",
		Director: "監督A", ReleaseDate: "2023-05-26", Covers: []string{dmmCover, mgsCover},
	}
	wantLUXU = source.Record{
		Source: "avbase", Code: "259LUXU-1514", URL: "https://www.avbase.net/works/259LUXU-1514", Title: luxuTitle,
		Performers: []source.Performer{{Name: "東條なつ"}}, Studio: "ラグジュTV", Series: "ラグジュTV",
		ReleaseDate: "2021-11-19", Covers: []string{luxuCover},
	}
)

func TestCommunityCatalog(t *testing.T) {
	t.Run("test_avbase_takes_the_fanza_listing_and_skips_compilations", func(t *testing.T) {
		r, err := work(t, serve{searchABW358: page(dataABW358)}, "ABW-358")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "fields", []any{r.Code, r.Title, r.Studio, r.Label, r.Director}, []any{"ABW-358", title, "プレステージ", "ABSOLUTELY WONDERFUL", "監督A"})
		eq(t, "release_date", r.ReleaseDate, "2023-05-26")
		eq(t, "performers", r.Performers, []source.Performer{{Name: "涼森れむ"}})
		eq(t, "covers", r.Covers, []string{dmmCover, mgsCover})
		eq(t, "url", r.URL, "https://www.avbase.net/works/prestige:ABW-358")
	})
	t.Run("test_avbase_keeps_the_shop_listing_whose_product_number_is_this_code", func(t *testing.T) {
		r, err := work(t, serve{searchLUXU: page(dataLUXU)}, "259LUXU-1514")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "fields", []any{r.Title, r.Studio, r.Series, r.ReleaseDate}, []any{luxuTitle, "ラグジュTV", "ラグジュTV", "2021-11-19"})
		eq(t, "covers", r.Covers, []string{luxuCover})
	})
	t.Run("test_avbase_tells_an_unknown_code_apart_from_a_page_it_cannot_read", func(t *testing.T) {
		_, err := work(t, serve{searchABW358: page(`{"props": {"pageProps": {"works": []}}}`)}, "ABW-358")
		eq(t, "empty", reasonOf(err), source.ReasonNotFound)
		// The session already reads a 200 challenge page as one; parse
		// reads it too, for a page that reaches it.
		challenge := []byte("<html><title>Just a moment...</title></html>")
		_, err = work(t, serve{searchABW358: challenge}, "ABW-358")
		eq(t, "challenge", reasonOf(err), source.ReasonChallenge)
		_, err = parse(&source.Page{URL: searchABW358, Body: challenge}, "ABW-358")
		eq(t, "challenge parse", reasonOf(err), source.ReasonChallenge)
		_, err = work(t, serve{searchABW358: []byte("<html><body>redesigned</body></html>")}, "ABW-358")
		eq(t, "redesigned", reasonOf(err), source.ReasonParse)
	})
	t.Run("test_avbase_payload_equals_the_snapshot_shape_field_for_field", func(t *testing.T) {
		r, err := work(t, serve{searchABW358: page(dataABW358)}, "ABW-358")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "record", r, wantABW358)
		p, err := parse(&source.Page{URL: searchABW358, Body: page(dataABW358)}, "ABW-358")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "parse alone", p, r)
		r, err = work(t, serve{searchLUXU: page(dataLUXU)}, "259LUXU-1514")
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		eq(t, "luxu", r, wantLUXU)
	})
}

// TestListingDate is Mavio's own, of the date AVBase writes.
func TestListingDate(t *testing.T) {
	for in, want := range map[string]string{
		"Fri May 26 2023 09:00:00 GMT+0900": "2023-05-26",
		"Tue Feb 2 2021 09:00:00 GMT+0900":  "2021-02-02",
		"Fri Mai 26 2023":                   "",
		"":                                  "",
	} {
		eq(t, in, ListingDate(in), want)
	}
}

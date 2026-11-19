// Ported from Peach's tests/test_metadata_kmib.py (commit 9ecef3d4); each
// case is named after the Peach test method.
package kmib

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

type video struct {
	code, actor, date, runtime, cover string
	categories                        []string
}

func defaults() video {
	return video{
		code: "AIN-203", actor: "Ain", date: "2024-11-20", runtime: "00:31:03",
		categories: []string{"Blowjob", "Sexy", "Kiss"}, cover: "/uploads/image/streaming/a.jpg",
	}
}

func (v video) page() []byte {
	var tags []string
	for _, c := range v.categories {
		tags = append(tags, `<p onclick="viewTag('1', 'T');">`+c+`</p>`)
	}
	boxes := [][2]string{
		{"Title", "Do you wanna be my slave"},
		{"Introduction", "intro"},
		{"Release date", v.date},
		{"Playing time", v.runtime},
		{"Actor", v.actor},
		{"Code", v.code},
		{"Category", strings.Join(tags, ", ")},
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="video-wrap"><div class="control"><img src="%s" alt=""></div></div>`, v.cover)
	for _, box := range boxes {
		fmt.Fprintf(&b, `<div class="info-box"><div class="head">%s</div><div class="conts">%s</div></div>`, box[0], box[1])
	}
	return []byte(b.String())
}

const starPage = `
<div class="profile-img"><span><img src="/uploads/image/actor/ain.jpg"></span></div>
<div class="main-conts"><em>Ain</em><div class="txt">adult movie actor</div></div>
<div class="profile-detail"><ul>
<li><div class="head">Name</div><div class="conts">Ain</div></li>
<li><div class="head">Age</div><div class="conts">24</div></li>
<li><div class="head">B-W-H</div><div class="conts">33-25-36</div></li>
<li><div class="head">Tag</div><div class="conts"><p>Big Tits</p>, <p>Slender</p></div></li>
</ul></div>
`

func parseVideo(t *testing.T, v video, idx string) *source.Record {
	t.Helper()
	r, err := ParseVideo(v.page(), idx)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func names(ps []source.Performer) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

func TestPages(t *testing.T) {
	t.Run("test_video_page_yields_catalog_fields", func(t *testing.T) {
		r := parseVideo(t, defaults(), "7")
		want := &source.Record{
			Source: "kmib", Code: "AIN-203", URL: "https://www.k-mib.com/video/video-view.php?idx=7",
			Title: "Do you wanna be my slave", Overview: "intro", ReleaseDate: "2024-11-20", Runtime: 31.05,
			Performers: []source.Performer{{Name: "Ain"}}, Studio: "MIB",
			Tags:   []string{"Blowjob", "Sexy", "Kiss"},
			Covers: []string{"https://www.k-mib.com/uploads/image/streaming/a.jpg"},
			IDs:    map[string]string{"kmib": "7"},
		}
		if !reflect.DeepEqual(r, want) {
			t.Errorf("got = %+v, want = %+v", r, want)
		}
	})
	t.Run("test_placeholder_page_is_not_a_release", func(t *testing.T) {
		v := defaults()
		v.code, v.date = "", "1970-01-01"
		if r := parseVideo(t, v, "5"); r != nil {
			t.Errorf("got = %+v, want = nil", r)
		}
	})
	t.Run("test_partner_label_in_actor_column_becomes_the_maker", func(t *testing.T) {
		v := defaults()
		v.code, v.actor = "JS-012", "JS MEDIA"
		r := parseVideo(t, v, "9")
		if r.Studio != "JS MEDIA" || r.Performers != nil {
			t.Errorf("got = %q %v, want = JS MEDIA, no performers", r.Studio, r.Performers)
		}
	})
	t.Run("test_partner_prefix_keeps_its_real_cast", func(t *testing.T) {
		v := defaults()
		v.code, v.actor = "MMP-001", "Noah, Seoyeon"
		r := parseVideo(t, v, "10")
		if r.Studio != "MMP" || !reflect.DeepEqual(names(r.Performers), []string{"Noah", "Seoyeon"}) {
			t.Errorf("got = %q %v, want = MMP [Noah Seoyeon]", r.Studio, names(r.Performers))
		}
	})
	t.Run("test_underscore_code_is_the_ledger_writing", func(t *testing.T) {
		v := defaults()
		v.code = "SOY_101"
		if got := parseVideo(t, v, "11").Code; got != "SOY-101" {
			t.Errorf("got = %s, want = SOY-101", got)
		}
	})
	t.Run("test_star_page_yields_name_portrait_and_profile", func(t *testing.T) {
		s, err := ParseStar([]byte(starPage), "3")
		if err != nil {
			t.Fatal(err)
		}
		want := &Star{
			Idx: "3", Name: "Ain", URL: "https://www.k-mib.com/star/star-view.php?idx=3",
			Image: "https://www.k-mib.com/uploads/image/actor/ain.jpg",
			Tags:  []string{"Big Tits", "Slender"}, Age: "24", BWH: "33-25-36",
		}
		if !reflect.DeepEqual(s, want) {
			t.Errorf("got = %+v, want = %+v", s, want)
		}
	})
	t.Run("test_list_page_separates_videos_and_stars", func(t *testing.T) {
		page := `<a onclick="view('432','/video/video-view.php')"></a>` +
			`<a onclick="view('30','star-view.php')"></a>` +
			`<a onclick="view('432','/video/video-view.php')"></a>`
		if got, want := ParseList([]byte(page)), (List{Video: []string{"432"}, Star: []string{"30"}}); !reflect.DeepEqual(got, want) {
			t.Errorf("got = %+v, want = %+v", got, want)
		}
	})
}

func TestSkipped(t *testing.T) {
	for name, why := range map[string]string{
		"test_mib_filenames_yield_their_codes":                               "file name codes are libs/jav's",
		"test_the_mib_filename_rule_stays_inside_mib_prefixes":               "file name codes are libs/jav's",
		"test_official_catalogue_prefixes_are_korean_mib":                    "MIB's prefixes are libs/jav's (IsKoreanMIB)",
		"test_attackers_yuj_is_not_a_mib_prefix":                             "MIB's prefixes and routing are libs/jav's and routes'",
		"test_kmib_categories_project_onto_existing_tags":                    "the genre vocabulary is the genres package's",
		"test_candidates_carry_their_own_item_keys_and_identity":             "Peach's harvest script and ledger have no counterpart",
		"test_missing_codes_come_from_filenames_listed_on_the_official_site": "Peach's harvest script and ledger have no counterpart",
		"test_ledger_codes_missing_from_the_site_are_not_obtained":           "Peach's harvest script and ledger have no counterpart",
		"test_auto_apply_fills_empty_fields_and_links_the_performer":         "Peach's harvest script and ledger have no counterpart",
	} {
		t.Run(name, func(t *testing.T) { t.Skip(why) })
	}
}

type fake map[string][]byte

func (f fake) RoundTrip(req *http.Request) (*http.Response, error) {
	body, ok := f[req.URL.String()]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(body))), Request: req}, nil
}

// TestQuery checks the search the Go port adds: Peach harvests by index.
func TestQuery(t *testing.T) {
	search := []byte(`<div class="item-box" onclick="viewCount('22', 'm_streaming'); view('22', '/video/video-view.php');"></div>` +
		`<div class="item-box" onclick="viewCount('23', 'm_streaming'); view('23', '/video/video-view.php');"></div>`)
	other := defaults()
	other.code = "AIN-2030"
	ss := &source.Session{HTTP: &http.Client{Transport: fake{
		"https://www.k-mib.com/site/search-list.php?keyword=AIN-203": search,
		"https://www.k-mib.com/video/video-view.php?idx=22":          other.page(),
		"https://www.k-mib.com/video/video-view.php?idx=23":          defaults().page(),
		"https://www.k-mib.com/site/search-list.php?keyword=AIN-999": []byte(`<div class="conts-item-wrap"></div>`),
	}}}
	recs, err := New().Query(context.Background(), ss, "AIN-203")
	if err != nil || recs[0].Code != "AIN-203" || recs[0].IDs["kmib"] != "23" {
		t.Errorf("got = %+v, %v, want = AIN-203 at idx 23", recs, err)
	}
	_, err = New().Query(context.Background(), ss, "AIN-999")
	var f *source.Failure
	if !errors.As(err, &f) || f.Reason != source.ReasonNotFound {
		t.Errorf("AIN-999: got = %v, want = %s", err, source.ReasonNotFound)
	}
}

func TestActorIDs(t *testing.T) {
	v := defaults()
	v.actor = `<p onclick="actorView('30');" style="display: inline;">Ain</p>`
	r := parseVideo(t, v, "22")
	if want := []source.Performer{{Name: "Ain", IDs: map[string]string{"kmib": "30"}}}; !reflect.DeepEqual(r.Performers, want) {
		t.Errorf("got = %+v, want = %+v", r.Performers, want)
	}
}

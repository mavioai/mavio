package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// searches are the search fixtures by keyword; other keywords find
// nothing. The fake ignores the type filter, as search_your_name.json,
// recorded without it, has subjects of other types.
var searches = map[string]string{
	"葬送的芙莉莲":                       "search_frieren.json",
	"葬送的芙莉莲 第二季":                   "search_frieren.json",
	"Sousou no Frieren 2nd Season": "search_frieren.json",
	"芙莉莲 外传":                       "search_frieren.json",
	"你的名字。":                        "search_your_name.json",
	"葬送的芙莉莲 第三季":                   "search_frieren.json",
}

// fakeAPI serves the fixtures of testdata as Bangumi's API does, and
// records the requests it is sent.
type fakeAPI struct {
	t  *testing.T
	mu sync.Mutex
	// requests are the requests' methods and paths; headers their
	// headers.
	requests []string
	headers  []http.Header
	// keywords are the searches' keywords.
	keywords []string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	f.headers = append(f.headers, r.Header.Clone())
	f.mu.Unlock()
	var file string
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v0/subjects/"):
		file = "subject_" + strings.TrimPrefix(r.URL.Path, "/v0/subjects/") + ".json"
	case r.Method == http.MethodPost && r.URL.Path == "/v0/search/subjects":
		if got := r.URL.Query().Get("limit"); got != "10" {
			f.t.Errorf("search limit got = %q, want = 10", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			f.t.Errorf("search Content-Type got = %q, want = application/json", got)
		}
		var body struct {
			Keyword string `json:"keyword"`
			Filter  struct {
				Type []int `json:"type"`
			} `json:"filter"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Errorf("search body: %v", err)
		}
		if !slices.Equal(body.Filter.Type, []int{2}) {
			f.t.Errorf("search filter type got = %v, want = [2]", body.Filter.Type)
		}
		f.mu.Lock()
		f.keywords = append(f.keywords, body.Keyword)
		f.mu.Unlock()
		file = searches[body.Keyword]
		if file == "" {
			_, _ = w.Write([]byte(`{"data":[],"total":0,"limit":10,"offset":0}`))
			return
		}
	}
	b, err := os.ReadFile(filepath.Join("testdata", file))
	if file == "" || err != nil {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"title":"Not Found","description":"resource can't be found in the database or has been removed"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func newTestPlugin(t *testing.T, configJSON string) (*plugin, *fakeAPI) {
	t.Helper()
	f := &fakeAPI{t: t}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	p := &plugin{baseURL: srv.URL}
	if _, err := p.Configure(t.Context(), pluginv1.ConfigureRequest_builder{ConfigJson: proto.String(configJSON)}.Build()); err != nil {
		t.Fatal(err)
	}
	return p, f
}

func lookup(kind pluginv1.MediaKind, name string, year int32, ids map[string]string) *pluginv1.Lookup {
	return pluginv1.Lookup_builder{Kind: kind.Enum(), Name: proto.String(name), Year: proto.Int32(year), ExternalIds: ids}.Build()
}

const (
	series = pluginv1.MediaKind_MEDIA_KIND_SERIES
	season = pluginv1.MediaKind_MEDIA_KIND_SEASON
)

func TestGetMetadata(t *testing.T) {
	tests := []struct {
		name string
		l    *pluginv1.Lookup
		// want is the subject described, 0 for none; wantID whether its
		// ID is among the item's.
		want   string
		wantID bool
	}{
		{"season by ID", lookup(season, "Season 2", 0, map[string]string{keyBangumi: "515759"}), "葬送的芙莉莲 第二季", true},
		{"unknown ID", lookup(season, "葬送的芙莉莲", 2023, map[string]string{keyBangumi: "999"}), "", false},
		{"series by Chinese title and year", lookup(series, "葬送的芙莉莲", 2023, nil), "葬送的芙莉莲", false},
		{"series by Chinese title without year", lookup(series, "葬送的芙莉莲", 0, nil), "葬送的芙莉莲", false},
		{"season by Chinese title and year", lookup(season, "葬送的芙莉莲 第二季", 2026, nil), "葬送的芙莉莲 第二季", true},
		{"season by alias", lookup(season, "Sousou no Frieren 2nd Season", 2026, nil), "葬送的芙莉莲 第二季", true},
		{"wrong year", lookup(series, "葬送的芙莉莲", 2020, nil), "", false},
		{"films and other types", lookup(series, "你的名字。", 2016, nil), "", false},
		{"title mismatch", lookup(series, "芙莉莲 外传", 0, nil), "", false},
		{"nothing found", lookup(series, "不存在的动画", 0, nil), "", false},
		{"season named by its number", lookup(season, "第 2 季", 2026, nil), "", false},
		{"movie", lookup(pluginv1.MediaKind_MEDIA_KIND_MOVIE, "你的名字。", 2016, nil), "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := newTestPlugin(t, "")
			resp, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{Lookup: tt.l}.Build())
			if err != nil {
				t.Fatal(err)
			}
			if got := resp.GetFound(); got != (tt.want != "") {
				t.Fatalf("found got = %v, want = %v (%q)", got, tt.want != "", resp.GetMetadata().GetName())
			}
			if got := resp.GetMetadata().GetName(); got != tt.want {
				t.Errorf("name got = %q, want = %q", got, tt.want)
			}
			_, gotID := resp.GetMetadata().GetExternalIds()[keyBangumi]
			if gotID != tt.wantID {
				t.Errorf("bangumi ID got = %v, want = %v", gotID, tt.wantID)
			}
		})
	}
}

func TestSeasonMetadata(t *testing.T) {
	p, _ := newTestPlugin(t, "")
	resp, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{
		Lookup: lookup(season, "", 0, map[string]string{keyBangumi: "515759"}),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	md := resp.GetMetadata()
	for _, c := range []struct{ field, got, want string }{
		{"name", md.GetName(), "葬送的芙莉莲 第二季"},
		{"original title", md.GetOriginalTitle(), "葬送のフリーレン 第2期"},
		{"premiere date", md.GetPremiereDate(), "2026-01-16"},
		{"overview", md.GetOverview(), "「流泪道别并不适合我们，因为下次再见时会很难为情。」"},
		{"bangumi", md.GetExternalIds()[keyBangumi], "515759"},
	} {
		if c.got != c.want {
			t.Errorf("%s got = %q, want = %q", c.field, c.got, c.want)
		}
	}
	if got := md.GetProductionYear(); got != 2026 {
		t.Errorf("year got = %d, want = 2026", got)
	}
	if got := md.GetCommunityRating(); got != 7.5 {
		t.Errorf("rating got = %v, want = 7.5", got)
	}
	wantAlt := []string{
		"Sousou no Frieren 2nd Season", "Frieren: Beyond Journey's End Season 2", "Sousou no Frieren (2026)",
		"Beyond Journey`s End (2026)", "葬送のフリーレン (2026)",
	}
	if got := md.GetAlternativeTitles(); !slices.Equal(got, wantAlt) {
		t.Errorf("alternative titles got = %q, want = %q", got, wantAlt)
	}
	images := md.GetImages()
	if len(images) != 1 || images[0].GetKind() != pluginv1.ImageKind_IMAGE_KIND_PRIMARY ||
		images[0].GetUrl() != "https://lain.bgm.tv/pic/cover/l/0b/24/515759_qA1Zc.jpg" {
		t.Errorf("images got = %v, want = the large cover", images)
	}
}

func TestMatchFetchesOnlyTheMatch(t *testing.T) {
	p, f := newTestPlugin(t, "")
	if _, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{
		Lookup: lookup(season, "葬送的芙莉莲 第二季", 2026, nil),
	}.Build()); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /v0/search/subjects", "GET /v0/subjects/515759"}
	if !slices.Equal(f.requests, want) {
		t.Errorf("requests got = %q, want = %q", f.requests, want)
	}
}

func TestHeaders(t *testing.T) {
	tests := []struct {
		name, config, wantAuth string
	}{
		{"without a token", "", ""},
		{"empty configuration", "{}", ""},
		{"with a token", `{"access_token":"secret"}`, "Bearer secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, f := newTestPlugin(t, tt.config)
			for _, l := range []*pluginv1.Lookup{
				lookup(season, "", 0, map[string]string{keyBangumi: "400602"}),
				lookup(series, "葬送的芙莉莲", 2023, nil),
			} {
				if _, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{Lookup: l}.Build()); err != nil {
					t.Fatal(err)
				}
			}
			if len(f.headers) == 0 {
				t.Fatal("no requests")
			}
			for _, h := range f.headers {
				if got := h.Get("Authorization"); got != tt.wantAuth {
					t.Errorf("Authorization got = %q, want = %q", got, tt.wantAuth)
				}
				if got, want := h.Get("User-Agent"), "mavio/0.1.0 (https://github.com/mavioai/mavio)"; got != want {
					t.Errorf("User-Agent got = %q, want = %q", got, want)
				}
			}
		})
	}
}

func TestSearch(t *testing.T) {
	p, _ := newTestPlugin(t, "")
	resp, err := p.Search(t.Context(), pluginv1.SearchRequest_builder{
		Lookup: lookup(series, "葬送的芙莉莲", 2023, nil), Limit: proto.Int32(3),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range resp.GetResults() {
		got = append(got, r.GetExternalIds()[keyBangumi])
	}
	// The exact title first, then those of 2023 or not yet dated
	// containing it, then the other years'.
	want := []string{"400602", "459283", "638133"}
	if !slices.Equal(got, want) {
		t.Errorf("results got = %q, want = %q", got, want)
	}
	if r := resp.GetResults()[0]; r.GetScore() != 1 || r.GetYear() != 2023 || r.GetName() != "葬送的芙莉莲" {
		t.Errorf("first result got = %v, want = 葬送的芙莉莲 (2023) scoring 1", r)
	}

	resp, err = p.Search(t.Context(), pluginv1.SearchRequest_builder{Lookup: lookup(series, "你的名字。", 2016, nil)}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(resp.GetResults()); n != 0 {
		t.Errorf("results of films and other types got = %d, want = 0", n)
	}
}

func TestConfigureInvalid(t *testing.T) {
	p := &plugin{}
	if _, err := p.Configure(t.Context(), pluginv1.ConfigureRequest_builder{ConfigJson: proto.String("{")}.Build()); err == nil {
		t.Error("err got = nil, want = an error")
	}
}

func seasonLookup(name, seriesName string, number, year int32) *pluginv1.Lookup {
	return pluginv1.Lookup_builder{
		Kind: season.Enum(), Name: proto.String(name), SeriesName: proto.String(seriesName),
		SeasonNumber: proto.Int32(number), Year: proto.Int32(year),
	}.Build()
}

func TestSeasonBySeriesName(t *testing.T) {
	const frieren = "葬送的芙莉莲"
	tests := []struct {
		name string
		l    *pluginv1.Lookup
		// want is the subject's ID, empty for none; keywords the
		// searches made.
		want     string
		keywords []string
	}{
		{"second season", seasonLookup("Season 2", frieren, 2, 2026), "515759", []string{"葬送的芙莉莲 第二季"}},
		{"second season in Chinese", seasonLookup("第 2 季", frieren, 2, 0), "515759", []string{"葬送的芙莉莲 第二季"}},
		{"first season", seasonLookup("Season 1", frieren, 1, 2023), "400602", []string{frieren}},
		{"unnamed first season", seasonLookup("", frieren, 1, 0), "400602", []string{frieren}},
		{"third season, not yet dated", seasonLookup("Season 3", frieren, 3, 0), "638133", []string{"葬送的芙莉莲 第三季"}},
		{"third season, not yet dated, with a year", seasonLookup("Season 3", frieren, 3, 2027), "", []string{"葬送的芙莉莲 第三季", "葬送的芙莉莲 第3季", frieren}},
		{"wrong year", seasonLookup("Season 2", frieren, 2, 2020), "", []string{"葬送的芙莉莲 第二季", "葬送的芙莉莲 第2季", frieren}},
		{"no such season", seasonLookup("Season 4", frieren, 4, 0), "", []string{"葬送的芙莉莲 第四季", "葬送的芙莉莲 第4季", frieren}},
		{"films only", seasonLookup("Season 1", "你的名字。", 1, 2016), "", []string{"你的名字。"}},
		{"own name first", seasonLookup("葬送的芙莉莲 第二季", "葬送的芙莉莲", 2, 2026), "515759", []string{"葬送的芙莉莲 第二季"}},
		{"no series name", seasonLookup("Season 2", "", 2, 2026), "", nil},
		{"specials", seasonLookup("Specials", frieren, 0, 0), "", nil},
		{"series", pluginv1.Lookup_builder{Kind: series.Enum(), Name: proto.String("Season 2"), SeriesName: proto.String(frieren), SeasonNumber: proto.Int32(2)}.Build(), "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, f := newTestPlugin(t, "")
			resp, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{Lookup: tt.l}.Build())
			if err != nil {
				t.Fatal(err)
			}
			got := resp.GetMetadata().GetExternalIds()[keyBangumi]
			if resp.GetFound() && tt.l.GetKind() == series {
				got = resp.GetMetadata().GetName()
			}
			if got != tt.want {
				t.Errorf("subject got = %q, want = %q", got, tt.want)
			}
			if !slices.Equal(f.keywords, tt.keywords) {
				t.Errorf("searches got = %q, want = %q", f.keywords, tt.keywords)
			}
		})
	}
}

func TestSearchSeasonBySeriesName(t *testing.T) {
	p, _ := newTestPlugin(t, "")
	resp, err := p.Search(t.Context(), pluginv1.SearchRequest_builder{
		Lookup: seasonLookup("Season 2", "葬送的芙莉莲", 2, 0), Limit: proto.Int32(1),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(resp.GetResults()); n != 1 || resp.GetResults()[0].GetExternalIds()[keyBangumi] != "400602" {
		t.Errorf("results got = %v, want = the series' subjects", resp.GetResults())
	}
}

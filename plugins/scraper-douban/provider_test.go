package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func lookup(kind pluginv1.MediaKind, name string, year int32, ids, seriesIDs map[string]string, season int32, seriesName string) *pluginv1.Lookup {
	return pluginv1.Lookup_builder{
		Kind: kind.Enum(), Name: proto.String(name), Year: proto.Int32(year), ExternalIds: ids,
		SeriesExternalIds: seriesIDs, SeasonNumber: proto.Int32(season), SeriesName: proto.String(seriesName),
	}.Build()
}

const (
	movieKind  = pluginv1.MediaKind_MEDIA_KIND_MOVIE
	seriesKind = pluginv1.MediaKind_MEDIA_KIND_SERIES
	seasonKind = pluginv1.MediaKind_MEDIA_KIND_SEASON
)

func TestGetMetadataMovie(t *testing.T) {
	p, _, _ := newTestPlugin(t)
	resp, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{
		Lookup: lookup(movieKind, "", 0, map[string]string{"douban": "1292052"}, nil, 0, ""),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if !resp.GetFound() {
		t.Fatal("found = false, want = true")
	}
	md := resp.GetMetadata()
	checks := []struct {
		name string
		got  any
		want any
	}{
		{"name", md.GetName(), "肖申克的救赎"},
		{"original title", md.GetOriginalTitle(), "The Shawshank Redemption"},
		{"alternative titles", md.GetAlternativeTitles(), []string{"月黑高飞", "刺激1995", "地狱诺言", "铁窗岁月", "消香克的救赎"}},
		{"translated titles", md.GetTranslatedTitles(), []string{"肖申克的救赎"}},
		{"overview", md.GetOverview(), "一场谋杀案使银行家安迪蒙冤入狱。"},
		{"year", md.GetProductionYear(), int32(1994)},
		{"premiere", md.GetPremiereDate(), "1994-09-10"},
		{"runtime", md.GetRuntime().AsDuration(), 142 * time.Minute},
		{"rating", md.GetCommunityRating(), 9.7},
		{"votes", md.GetVoteCount(), int32(3204921)},
		{"genres", md.GetGenres(), []string{"剧情", "犯罪"}},
		{"countries", md.GetProductionLocations(), []string{"美国"}},
		{"country codes", md.GetProductionCountries(), []string{"US"}},
		{"language", md.GetOriginalLanguage(), "en"},
		{"external IDs", md.GetExternalIds(), map[string]string{"douban": "1292052"}},
		{"poster", md.GetImages()[0].GetUrl(), "https://img9.doubanio.com/view/photo/m_ratio_poster/public/p480747492.jpg"},
		{"people", len(md.GetPeople()), 3},
		{"director", md.GetPeople()[0].GetName() + "/" + md.GetPeople()[0].GetKind().String(), "弗兰克·德拉邦特/CREDIT_KIND_DIRECTOR"},
		{"director's Latin name", md.GetPeople()[0].GetAliases()[0].GetName(), "Frank Darabont"},
		{"actor's part", md.GetPeople()[1].GetRole(), "安迪·杜佛兰 Andy Dufresne"},
		{"actor's image", md.GetPeople()[1].GetImageUrl(), "https://img2.doubanio.com/view/celebrity/raw/public/p17525.jpg"},
		{"second actor's order", md.GetPeople()[2].GetOrder(), int32(1)},
	}
	for _, c := range checks {
		if !equal(c.got, c.want) {
			t.Errorf("%s = %v, want = %v", c.name, c.got, c.want)
		}
	}
}

func equal(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func TestGetMetadataFinds(t *testing.T) {
	tests := []struct {
		name     string
		lookup   *pluginv1.Lookup
		wantID   string
		wantIMDb string
		wantName string
	}{
		{"movie by IMDb ID", lookup(movieKind, "", 0, map[string]string{"imdb": "tt0111161"}, nil, 0, ""), "1292052", "tt0111161", "肖申克的救赎"},
		{"movie by name and year", lookup(movieKind, "肖申克的救赎", 1994, nil, nil, 0, ""), "1292052", "", "肖申克的救赎"},
		{"movie by English name", lookup(movieKind, "The Shawshank Redemption", 1994, nil, nil, 0, ""), "1292052", "", "肖申克的救赎"},
		{"series by its first season's ID", lookup(seriesKind, "", 0, map[string]string{"douban": "25853071"}, nil, 0, ""), "25853071", "", "庆余年"},
		{"first season by its series' ID", lookup(seasonKind, "第 1 季", 2019, nil, map[string]string{"douban": "25853071"}, 1, "庆余年"), "25853071", "", "庆余年 第一季"},
		{"second season by its series' ID", lookup(seasonKind, "第 2 季", 2024, nil, map[string]string{"douban": "25853071"}, 2, ""), "34937650", "", "庆余年 第二季"},
		{"second season by its series' name", lookup(seasonKind, "2", 2024, nil, nil, 2, "庆余年"), "34937650", "", "庆余年 第二季"},
		{"season by its own ID", lookup(seasonKind, "", 0, map[string]string{"douban": "34937650"}, map[string]string{"douban": "25853071"}, 2, ""), "34937650", "", "庆余年 第二季"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _, _ := newTestPlugin(t)
			resp, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{Lookup: tt.lookup}.Build())
			if err != nil {
				t.Fatal(err)
			}
			md := resp.GetMetadata()
			if !resp.GetFound() || md.GetExternalIds()["douban"] != tt.wantID || md.GetExternalIds()["imdb"] != tt.wantIMDb || md.GetName() != tt.wantName {
				t.Errorf("got = %v %v %q, want = found, douban %s, imdb %q, %q", resp.GetFound(), md.GetExternalIds(), md.GetName(), tt.wantID, tt.wantIMDb, tt.wantName)
			}
		})
	}
}

func TestGetMetadataNotFound(t *testing.T) {
	tests := []struct {
		name   string
		lookup *pluginv1.Lookup
	}{
		{"unknown ID", lookup(movieKind, "", 0, map[string]string{"douban": "404"}, nil, 0, "")},
		{"unknown name", lookup(movieKind, "不存在", 2000, nil, nil, 0, "")},
		{"episode", lookup(pluginv1.MediaKind_MEDIA_KIND_EPISODE, "庆余年", 2019, map[string]string{"douban": "25853071"}, nil, 1, "")},
		{"season without its series", lookup(seasonKind, "2", 2024, nil, nil, 2, "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, f, _ := newTestPlugin(t)
			resp, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{Lookup: tt.lookup}.Build())
			if err != nil {
				t.Fatal(err)
			}
			if resp.GetFound() {
				t.Errorf("found = true, want = false (requests %v)", f.all())
			}
		})
	}
}

func TestGetMetadataRateLimited(t *testing.T) {
	p, _, _ := newTestPlugin(t)
	_, err := p.GetMetadata(t.Context(), pluginv1.GetMetadataRequest_builder{
		Lookup: lookup(movieKind, "", 0, map[string]string{"douban": "1"}, nil, 0, ""),
	}.Build())
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("code = %v, want = %v", connect.CodeOf(err), connect.CodeUnavailable)
	}
}

func TestSearch(t *testing.T) {
	p, _, _ := newTestPlugin(t)
	resp, err := p.Search(t.Context(), pluginv1.SearchRequest_builder{
		Lookup: lookup(movieKind, "肖申克的救赎", 1994, map[string]string{"imdb": "tt0111161"}, nil, 0, ""),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		ID    string
		Score float64
	}
	var got []result
	for _, r := range resp.GetResults() {
		got = append(got, result{r.GetExternalIds()["douban"], r.GetScore()})
	}
	// The IMDb ID's subject, then the other movie; the series and the book
	// are left out.
	want := []result{{"1292052", scoreAccepted}, {"1300000", scoreOther}}
	if !slices.Equal(got, want) {
		t.Errorf("results = %v, want = %v", got, want)
	}
	if r := resp.GetResults()[0]; r.GetName() != "肖申克的救赎" || r.GetYear() != 1994 || r.GetImageUrl() == "" {
		t.Errorf("first result = %v, want = 肖申克的救赎 of 1994 with a poster", r)
	}

	seasons, err := p.Search(t.Context(), pluginv1.SearchRequest_builder{Lookup: lookup(seasonKind, "庆余年", 2024, nil, nil, 2, "")}.Build())
	if err != nil || len(seasons.GetResults()) != 0 {
		t.Errorf("seasons: results = %v, err = %v; want = none", seasons.GetResults(), err)
	}
}

func TestGetRatings(t *testing.T) {
	tests := []struct {
		name string
		req  *pluginv1.GetRatingsRequest
		want []float64
	}{
		{"by douban ID", pluginv1.GetRatingsRequest_builder{MediaKind: seriesKind.Enum(), ExternalIds: map[string]string{"douban": "25853071"}}.Build(), []float64{7.9}},
		{"by IMDb ID", pluginv1.GetRatingsRequest_builder{MediaKind: movieKind.Enum(), ExternalIds: map[string]string{"imdb": "tt0111161", "tmdb": "278"}}.Build(), []float64{9.7}},
		{"by English name and year", pluginv1.GetRatingsRequest_builder{MediaKind: movieKind.Enum(), Name: proto.String("The Shawshank Redemption"), Year: proto.Int32(1994)}.Build(), []float64{9.7}},
		{"unknown", pluginv1.GetRatingsRequest_builder{MediaKind: movieKind.Enum(), Name: proto.String("不存在"), Year: proto.Int32(2000)}.Build(), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _, _ := newTestPlugin(t)
			resp, err := p.GetRatings(t.Context(), tt.req)
			if err != nil {
				t.Fatal(err)
			}
			var got []float64
			for _, r := range resp.GetRatings() {
				got = append(got, r.GetScore())
				if r.GetSource() != pluginv1.RatingSource_RATING_SOURCE_DOUBAN || r.GetVotes() == 0 || r.GetUrl() == "" {
					t.Errorf("rating = %v, want = Douban's with votes and a page", r)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("scores = %v, want = %v", got, tt.want)
			}
		})
	}
}

func TestListCatalogs(t *testing.T) {
	p, _, _ := newTestPlugin(t)
	for _, tt := range []struct{ language, want string }{{"", "Douban Top 250"}, {"zh-CN", "豆瓣电影 Top 250"}} {
		resp, err := p.ListCatalogs(t.Context(), pluginv1.ListCatalogsRequest_builder{Language: proto.String(tt.language)}.Build())
		if err != nil {
			t.Fatal(err)
		}
		if n := len(resp.GetCatalogs()); n != len(collections) {
			t.Fatalf("catalogs = %d, want = %d", n, len(collections))
		}
		top := resp.GetCatalogs()[3]
		if top.GetId() != "movie_top250" || top.GetName() != tt.want || top.GetKind() != pluginv1.CatalogKind_CATALOG_KIND_TOP_RATED {
			t.Errorf("language %q: catalog = %v, want = movie_top250 named %q", tt.language, top, tt.want)
		}
	}
}

func TestDiscover(t *testing.T) {
	p, f, _ := newTestPlugin(t)
	resp, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("movie_top250")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	r := f.all()[0]
	if r.path != "/api/v2/subject_collection/movie_top250/items" || r.query.Get("start") != "0" || r.query.Get("count") != "20" {
		t.Errorf("request = %s?%s, want = the first 20 items of movie_top250", r.path, r.query.Encode())
	}
	if resp.GetTotalResults() != 250 || resp.GetTotalPages() != 13 || len(resp.GetTitles()) != 2 {
		t.Fatalf("response = %v, want = 2 titles of 250 in 13 pages", resp)
	}
	first, second := resp.GetTitles()[0], resp.GetTitles()[1]
	// The collection gives no original title nor date, and the year only
	// in the card's subtitle.
	if first.GetName() != "肖申克的救赎" || first.GetYear() != 1994 ||
		first.GetExternalIds()["douban"] != "1292052" || first.GetCommunityRating() != 9.7 ||
		first.GetMediaKind() != movieKind {
		t.Errorf("first = %v", first)
	}
	if want := "https://img1.doubanio.com/view/photo/s_ratio_poster/public/p2911.jpg?imageView2/1/w/500/h/750/format/webp"; second.GetPosterUrl() != want {
		t.Errorf("poster = %q, want = %q", second.GetPosterUrl(), want)
	}

	if _, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("movie_top250"), Page: proto.Int32(3)}.Build()); err != nil {
		t.Fatal(err)
	}
	if got := f.all()[1].query.Get("start"); got != "40" {
		t.Errorf("third page starts at %s, want = 40", got)
	}

	series, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("movie_top250"), MediaKind: seriesKind.Enum()}.Build())
	if err != nil || len(series.GetTitles()) != 0 || len(f.all()) != 2 {
		t.Errorf("series of a movie catalog: %v, %v; want = none, without asking", series, err)
	}
	if _, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("nope")}.Build()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("unknown catalog: code = %v, want = %v", connect.CodeOf(err), connect.CodeNotFound)
	}
}

func TestFetchList(t *testing.T) {
	p, f, _ := newTestPlugin(t)
	resp, err := p.FetchList(t.Context(), pluginv1.FetchListRequest_builder{Source: proto.String("movie_top250")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	// The next page starts after the entries Douban gave.
	if resp.GetNextPage() != "2" || len(resp.GetEntries()) != 2 {
		t.Fatalf("response = %v, want = 2 entries, next page 2", resp)
	}
	if e := resp.GetEntries()[0]; e.GetName() != "肖申克的救赎" || e.GetYear() != 1994 || e.GetExternalIds()["douban"] != "1292052" || e.GetKind() != movieKind {
		t.Errorf("entry = %v", e)
	}
	if _, err := p.FetchList(t.Context(), pluginv1.FetchListRequest_builder{Source: proto.String("movie_top250"), Page: proto.String("2")}.Build()); err != nil {
		t.Fatal(err)
	}
	if r := f.all()[1]; r.query.Get("start") != "2" || r.query.Get("count") != "50" {
		t.Errorf("second page: start %s count %s, want = 2, 50", r.query.Get("start"), r.query.Get("count"))
	}

	hot, err := p.FetchList(t.Context(), pluginv1.FetchListRequest_builder{Source: proto.String("tv_hot")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if hot.GetNextPage() != "" || hot.GetEntries()[0].GetKind() != seriesKind {
		t.Errorf("tv_hot = %v, want = one series, the last page", hot)
	}
	for _, page := range []string{"x", "-1"} {
		if _, err := p.FetchList(t.Context(), pluginv1.FetchListRequest_builder{Source: proto.String("tv_hot"), Page: proto.String(page)}.Build()); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("page %q: code = %v, want = %v", page, connect.CodeOf(err), connect.CodeInvalidArgument)
		}
	}
}

// TestLocales checks that the Chinese locale translates the manifest's
// strings and the list sources'.
func TestLocales(t *testing.T) {
	b, err := os.ReadFile("locales/zh-Hans.json")
	if err != nil {
		t.Fatal(err)
	}
	var zh map[string]string
	if err := json.Unmarshal(b, &zh); err != nil {
		t.Fatal(err)
	}
	p, _, _ := newTestPlugin(t)
	sources, err := p.ListSources(t.Context(), &pluginv1.ListSourcesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{shipped.GetName(), shipped.GetDescription()}
	for _, s := range sources.GetSources() {
		want = append(want, s.GetName(), s.GetDescription())
		if s.GetSubject() != pluginv1.ListSubject_LIST_SUBJECT_NONE {
			t.Errorf("source %s: subject = %v, want = none", s.GetId(), s.GetSubject())
		}
	}
	for _, s := range want {
		if zh[s] == "" {
			t.Errorf("zh-Hans lacks %q", s)
		}
	}
}

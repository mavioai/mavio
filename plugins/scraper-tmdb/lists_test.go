package main

import (
	"maps"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

var listRoutes = map[string]string{
	"/3/person/525/movie_credits": `{"cast":[{"id":1,"title":"Cameo","release_date":"2010-01-01","character":"Himself"}],
		"crew":[{"id":2,"title":"Oppenheimer","release_date":"2023-07-19","job":"Director","department":"Directing","poster_path":"/opp.jpg"},
			{"id":2,"title":"Oppenheimer","release_date":"2023-07-19","job":"Writer","department":"Writing"},
			{"id":3,"title":"Next","department":"Directing","job":"Director"},
			{"id":4,"title":"Adult","adult":true,"department":"Directing","job":"Director"}]}`,
	"/3/discover/movie":   `{"page":1,"total_pages":2,"total_results":21,"results":[{"id":5,"title":"Civil War","release_date":"2024-04-10"}]}`,
	"/3/genre/movie/list": `{"genres":[{"id":12,"name":"Adventure"},{"id":878,"name":"Science Fiction"}]}`,
	"/3/genre/tv/list":    `{"genres":[{"id":18,"name":"Drama"},{"id":878,"name":"Other"}]}`,
}

func fetchList(t *testing.T, p *plugin, source string, params map[string]string, page string) *pluginv1.FetchListResponse {
	t.Helper()
	resp, err := p.FetchList(t.Context(), pluginv1.FetchListRequest_builder{
		Source: proto.String(source), ParamsJson: params, Page: proto.String(page),
	}.Build())
	if err != nil {
		t.Fatalf("FetchList(%s) = %v", source, err)
	}
	return resp
}

func TestListSources(t *testing.T) {
	p, _ := newDiscoveryPlugin(t)
	resp, err := p.ListSources(t.Context(), &pluginv1.ListSourcesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range resp.GetSources() {
		ids = append(ids, s.GetId()+"/"+s.GetSubjectProvider())
	}
	want := []string{"person_movies/tmdb", "person_series/tmdb", "company_movies/tmdb_company", "network_series/tmdb_network", "collection_movies/tmdb_collection"}
	if !slices.Equal(ids, want) {
		t.Errorf("sources = %v, want = %v", ids, want)
	}
}

func TestFetchPersonList(t *testing.T) {
	p, fake := newDiscoveryPlugin(t)
	for k, v := range listRoutes {
		fake.routes[k] = v
	}
	tests := []struct {
		department string
		want       []string
	}{
		{`""`, []string{"Oppenheimer:Director, Writer", "Cameo:Himself", "Next:Director"}},
		{`"Directing"`, []string{"Oppenheimer:Director", "Next:Director"}},
		{`"Acting"`, []string{"Cameo:Himself"}},
	}
	for _, tt := range tests {
		resp := fetchList(t, p, listPersonMovies, map[string]string{"id": "525", "department": tt.department}, "")
		var got []string
		for _, e := range resp.GetEntries() {
			got = append(got, e.GetName()+":"+e.GetRole())
		}
		if !slices.Equal(got, tt.want) || resp.GetNextPage() != "" {
			t.Errorf("department %s: entries = %v, next = %q, want = %v", tt.department, got, resp.GetNextPage(), tt.want)
		}
	}
	first := fetchList(t, p, listPersonMovies, map[string]string{"id": "525"}, "").GetEntries()[0]
	if first.GetKind() != pluginv1.MediaKind_MEDIA_KIND_MOVIE || first.GetYear() != 2023 || first.GetExternalIds()["tmdb"] != "2" ||
		first.GetImageUrl() == "" {
		t.Errorf("first entry = %v, want = a movie of 2023 with its TMDB ID and poster", first)
	}
}

func TestFetchCompanyList(t *testing.T) {
	p, fake := newDiscoveryPlugin(t)
	for k, v := range listRoutes {
		fake.routes[k] = v
	}
	resp := fetchList(t, p, listCompanyMovies, map[string]string{"id": "41077"}, "")
	if len(resp.GetEntries()) != 1 || resp.GetEntries()[0].GetName() != "Civil War" || resp.GetNextPage() != "2" {
		t.Errorf("entries = %v, next = %q, want = Civil War and page 2", resp.GetEntries(), resp.GetNextPage())
	}
	q := fake.requests[len(fake.requests)-1].URL.Query()
	if q.Get("with_companies") != "41077" || q.Get("sort_by") != "primary_release_date.desc" || q.Get("page") != "1" {
		t.Errorf("query = %v, want = the company's movies, newest first", q)
	}
	collection := fetchList(t, p, listCollectionMovies, map[string]string{"id": "726871"}, "")
	if got := len(collection.GetEntries()); got != 2 || collection.GetEntries()[0].GetName() != "Dune: Part Two" {
		t.Errorf("collection entries = %v, want = its two movies, newest first", collection.GetEntries())
	}
	if _, err := p.FetchList(t.Context(), pluginv1.FetchListRequest_builder{Source: proto.String(listCompanyMovies)}.Build()); err == nil {
		t.Error("FetchList without an ID = nil error, want = an error")
	}
}

func TestListGenres(t *testing.T) {
	p, fake := newDiscoveryPlugin(t)
	for k, v := range listRoutes {
		fake.routes[k] = v
	}
	resp, err := p.ListGenres(t.Context(), &pluginv1.ListGenresRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, g := range resp.GetGenres() {
		keys = append(keys, g.GetKey())
	}
	if want := []string{"tmdb:12", "tmdb:18", "tmdb:878"}; !slices.Equal(keys, want) {
		t.Errorf("keys = %v, want = %v", keys, want)
	}
	// A movie genre's name wins over a series genre's of the same ID.
	if sf := resp.GetGenres()[2]; sf.GetNames()["en"] != "Science Fiction" || sf.GetNames()["zh-Hans"] == "" {
		t.Errorf("tmdb:878 names = %v, want = Science Fiction in every language", sf.GetNames())
	}
}

func TestFillGenreNames(t *testing.T) {
	tests := []struct {
		name           string
		names, builtin map[string]string
		want           map[string]string
	}{
		{
			name:    "English and simplified Chinese are replaced",
			names:   map[string]string{"en": "War & Politics", "zh-Hans": "War & Politics", "zh-Hant": "War & Politics", "ru": "Война и Политика"},
			builtin: builtinGenreNames[10768],
			want:    map[string]string{"en": "War & Politics", "zh-Hans": "战争政治", "zh-Hant": "戰爭政治", "ru": "Война и Политика", "ja": "戦争＆政治", "ko": "전쟁 & 정치", "de": "Krieg & Politik", "fr": "Guerre & Politique", "es": "Bélica y política", "it": "Guerra e politica", "pt": "Guerra e política"},
		},
		{
			name:    "zh-Hant given in simplified Chinese",
			names:   map[string]string{"en": "News", "zh-Hans": "新闻", "zh-Hant": "新闻"},
			builtin: map[string]string{"zh-Hans": "新闻", "zh-Hant": "新聞"},
			want:    map[string]string{"en": "News", "zh-Hans": "新闻", "zh-Hant": "新聞"},
		},
		{
			name:    "TMDB's translations are kept",
			names:   map[string]string{"en": "Kids", "zh-Hans": "少儿", "fr": "Jeunesse"},
			builtin: map[string]string{"zh-Hans": "儿童", "fr": "Enfants"},
			want:    map[string]string{"en": "Kids", "zh-Hans": "少儿", "fr": "Jeunesse"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fillGenreNames(tt.names, tt.builtin)
			if !maps.Equal(tt.names, tt.want) {
				t.Errorf("names = %v, want = %v", tt.names, tt.want)
			}
		})
	}
}

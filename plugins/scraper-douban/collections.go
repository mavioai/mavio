package main

// The collections are those of
// https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/modules/douban/apiv2.py
// (DoubanApi._urls: movie_showing, movie_soon, movie_hot_gaia, movie_top250,
// tv_hot, tv_domestic, tv_american, tv_japanese, tv_korean, tv_animation,
// tv_variety_show, tv_chinese_best_weekly, tv_global_best_weekly).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// collection is one of Douban's collections of movies or series, offered
// as a catalog and as an import list.
type collection struct {
	// id is Douban's, the catalog's and the list source's.
	id string
	// name and description in English, the list's translated by the
	// locales; zhName is the catalog's name in Chinese.
	name, zhName, description string
	kind                      pluginv1.CatalogKind
	media                     pluginv1.MediaKind
}

var (
	movies = pluginv1.MediaKind_MEDIA_KIND_MOVIE
	series = pluginv1.MediaKind_MEDIA_KIND_SERIES
)

var collections = []collection{
	{"movie_showing", "In Cinemas", "正在热映", "Movies in cinemas now", pluginv1.CatalogKind_CATALOG_KIND_TRENDING, movies},
	{"movie_soon", "Coming Soon", "即将上映", "Movies coming to cinemas soon", pluginv1.CatalogKind_CATALOG_KIND_UPCOMING, movies},
	{"movie_hot_gaia", "Hot Movies", "热门电影", "Movies popular on Douban now", pluginv1.CatalogKind_CATALOG_KIND_POPULAR, movies},
	{"movie_top250", "Douban Top 250", "豆瓣电影 Top 250", "Douban's 250 best rated movies", pluginv1.CatalogKind_CATALOG_KIND_TOP_RATED, movies},
	{"tv_hot", "Hot Series", "热播剧集", "Series popular on Douban now", pluginv1.CatalogKind_CATALOG_KIND_POPULAR, series},
	{"tv_domestic", "Chinese Series", "国产剧", "Chinese series popular on Douban now", pluginv1.CatalogKind_CATALOG_KIND_LIST, series},
	{"tv_american", "American Series", "美剧", "American series popular on Douban now", pluginv1.CatalogKind_CATALOG_KIND_LIST, series},
	{"tv_japanese", "Japanese Series", "日剧", "Japanese series popular on Douban now", pluginv1.CatalogKind_CATALOG_KIND_LIST, series},
	{"tv_korean", "Korean Series", "韩剧", "Korean series popular on Douban now", pluginv1.CatalogKind_CATALOG_KIND_LIST, series},
	{"tv_animation", "Animated Series", "动画", "Animated series popular on Douban now", pluginv1.CatalogKind_CATALOG_KIND_LIST, series},
	{"tv_variety_show", "Variety Shows", "综艺", "Variety shows popular on Douban now", pluginv1.CatalogKind_CATALOG_KIND_LIST, series},
	{"tv_chinese_best_weekly", "Weekly Chinese Series Chart", "华语口碑剧集榜", "The week's best rated Chinese series on Douban", pluginv1.CatalogKind_CATALOG_KIND_LIST, series},
	{"tv_global_best_weekly", "Weekly Global Series Chart", "全球口碑剧集榜", "The week's best rated series worldwide on Douban", pluginv1.CatalogKind_CATALOG_KIND_LIST, series},
}

func collectionOf(id string) (collection, bool) {
	for _, c := range collections {
		if c.id == id {
			return c, true
		}
	}
	return collection{}, false
}

// collectionPage is a page of a collection's items.
type collectionPage struct {
	Items []subject `json:"subject_collection_items"`
	Start int       `json:"start"`
	Count int       `json:"count"`
	Total int       `json:"total"`
}

// items fetches count items of a collection from start, keeping only
// movies and series.
func (f *frodo) items(ctx context.Context, c collection, start, count int) (collectionPage, error) {
	var page collectionPage
	q := url.Values{"start": {strconv.Itoa(start)}, "count": {strconv.Itoa(count)}}
	if err := f.get(ctx, "/subject_collection/"+c.id+"/items", q, searchTTL, &page); err != nil {
		return page, err
	}
	kept := page.Items[:0]
	for _, s := range page.Items {
		// The movie collections give no year, which starts the card's
		// subtitle, as 1994 / 美国 / 剧情 犯罪.
		if s.Year == 0 {
			s.Year = year(parseYear(s.CardSubtitle))
		}
		if s.ID != "" && (s.kind() == kindMovie || s.kind() == kindTV) {
			kept = append(kept, s)
		}
	}
	page.Items = kept
	return page, nil
}

// mediaKind is the host's kind of a subject, else the collection's.
func mediaKind(s subject, c collection) pluginv1.MediaKind {
	switch s.kind() {
	case kindMovie:
		return movies
	case kindTV:
		return series
	}
	return c.media
}

// discoverPageSize is how many titles a page of a catalog lists.
const discoverPageSize = 20

func (p *plugin) ListCatalogs(_ context.Context, req *pluginv1.ListCatalogsRequest) (*pluginv1.ListCatalogsResponse, error) {
	chinese := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	out := make([]*pluginv1.Catalog, len(collections))
	for i, c := range collections {
		name := c.name
		if chinese {
			name = c.zhName
		}
		out[i] = pluginv1.Catalog_builder{
			Id: proto.String(c.id), Name: proto.String(name), Kind: c.kind.Enum(), MediaKinds: []pluginv1.MediaKind{c.media},
		}.Build()
	}
	return pluginv1.ListCatalogsResponse_builder{Catalogs: out}.Build(), nil
}

// Discover lists a page of a collection, in Douban's order.
func (p *plugin) Discover(ctx context.Context, req *pluginv1.DiscoverRequest) (*pluginv1.DiscoverResponse, error) {
	c, ok := collectionOf(req.GetCatalog())
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown catalog %q", req.GetCatalog()))
	}
	page := max(req.GetPage(), 1)
	if k := req.GetMediaKind(); k != pluginv1.MediaKind_MEDIA_KIND_UNSPECIFIED && k != c.media {
		return pluginv1.DiscoverResponse_builder{Page: proto.Int32(page), TotalPages: proto.Int32(0), TotalResults: proto.Int32(0)}.Build(), nil
	}
	items, err := p.frodo.items(ctx, c, int(page-1)*discoverPageSize, discoverPageSize)
	if errors.Is(err, errNotFound) {
		return pluginv1.DiscoverResponse_builder{Page: proto.Int32(page)}.Build(), nil
	}
	if err != nil {
		return nil, err
	}
	titles := make([]*pluginv1.DiscoveredTitle, 0, len(items.Items))
	for _, s := range items.Items {
		titles = append(titles, discovered(s, c))
	}
	return pluginv1.DiscoverResponse_builder{
		Titles: titles, Page: proto.Int32(page),
		TotalPages:   proto.Int32(int32((items.Total + discoverPageSize - 1) / discoverPageSize)),
		TotalResults: proto.Int32(int32(items.Total)),
	}.Build(), nil
}

func discovered(s subject, c collection) *pluginv1.DiscoveredTitle {
	t := pluginv1.DiscoveredTitle_builder{
		MediaKind:        mediaKind(s, c).Enum(),
		Name:             proto.String(s.Title),
		OriginalTitle:    proto.String(s.OriginalTitle),
		OriginalLanguage: proto.String(s.originalLanguage()),
		Overview:         proto.String(cmp.Or(s.Intro, s.CardSubtitle)),
		ExternalIds:      map[string]string{keyDouban: string(s.ID)},
		PosterUrl:        proto.String(s.poster()),
	}.Build()
	if s.Year > 0 {
		t.SetYear(int32(s.Year))
	}
	if d := s.premiere(); d != "" {
		t.SetPremiereDate(d)
	}
	if s.Rating != nil && s.Rating.Value > 0 {
		t.SetCommunityRating(s.Rating.Value)
		t.SetVoteCount(int32(min(s.Rating.Count, 1<<31-1)))
	}
	return t
}

// ListFilterValues lists no values: the collections take no filters.
func (p *plugin) ListFilterValues(context.Context, *pluginv1.ListFilterValuesRequest) (*pluginv1.ListFilterValuesResponse, error) {
	return &pluginv1.ListFilterValuesResponse{}, nil
}

// SearchTitles is not offered: searches go to providers searching TMDB,
// whose IDs the host's titles carry.
func (p *plugin) SearchTitles(context.Context, *pluginv1.SearchTitlesRequest) (*pluginv1.SearchTitlesResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("scraper-douban does not search titles"))
}

// GetPerson is not offered.
func (p *plugin) GetPerson(context.Context, *pluginv1.GetPersonRequest) (*pluginv1.GetPersonResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("scraper-douban does not know people"))
}

// GetCollection is not offered: Douban's collections are catalogs.
func (p *plugin) GetCollection(context.Context, *pluginv1.GetCollectionRequest) (*pluginv1.GetCollectionResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("scraper-douban does not know collections of movies"))
}

// listPageSize is how many entries a page of an import list holds.
const listPageSize = 50

// ListSources lists Douban's collections as lists of no one thing.
func (p *plugin) ListSources(context.Context, *pluginv1.ListSourcesRequest) (*pluginv1.ListSourcesResponse, error) {
	out := make([]*pluginv1.ListSource, len(collections))
	for i, c := range collections {
		out[i] = pluginv1.ListSource_builder{
			Id: proto.String(c.id), Name: proto.String(c.name), Description: proto.String(c.description),
			Kinds: []pluginv1.MediaKind{c.media}, Subject: pluginv1.ListSubject_LIST_SUBJECT_NONE.Enum(),
		}.Build()
	}
	return pluginv1.ListSourcesResponse_builder{Sources: out}.Build(), nil
}

// FetchList returns a page of a collection's entries, in Douban's order;
// a page token is the offset of its first entry.
func (p *plugin) FetchList(ctx context.Context, req *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	c, ok := collectionOf(req.GetSource())
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unknown list %q", req.GetSource()))
	}
	start := 0
	if token := req.GetPage(); token != "" {
		n, err := strconv.Atoi(token)
		if err != nil || n < 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("page %q", token))
		}
		start = n
	}
	page, err := p.frodo.items(ctx, c, start, listPageSize)
	if errors.Is(err, errNotFound) {
		return &pluginv1.FetchListResponse{}, nil
	}
	if err != nil {
		return nil, err
	}
	resp := &pluginv1.FetchListResponse{}
	entries := make([]*pluginv1.ListEntry, 0, len(page.Items))
	for _, s := range page.Items {
		e := pluginv1.ListEntry_builder{
			Kind: mediaKind(s, c).Enum(), Name: proto.String(s.Title), OriginalName: proto.String(s.OriginalTitle),
			ReleaseDate: proto.String(s.premiere()), ExternalIds: map[string]string{keyDouban: string(s.ID)},
			ImageUrl: proto.String(s.poster()),
		}.Build()
		if s.Year > 0 {
			e.SetYear(int32(s.Year))
		}
		entries = append(entries, e)
	}
	resp.SetEntries(entries)
	if next := start + cmp.Or(page.Count, listPageSize); next < page.Total {
		resp.SetNextPage(strconv.Itoa(next))
	}
	return resp, nil
}

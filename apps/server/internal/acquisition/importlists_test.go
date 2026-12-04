package acquisition

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// fakeLists serves a list in pages of entries.
type fakeLists struct{ pages [][]*pluginv1.ListEntry }

func (f *fakeLists) ListSources(context.Context, *pluginv1.ListSourcesRequest) (*pluginv1.ListSourcesResponse, error) {
	return &pluginv1.ListSourcesResponse{}, nil
}

func (f *fakeLists) FetchList(_ context.Context, req *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	if req.GetSource() != "person_movies" && req.GetSource() != "person_series" && req.GetSource() != "actress" {
		return nil, errors.New("unknown list")
	}
	i := 0
	if req.GetPage() == "2" {
		i = 1
	}
	b := pluginv1.FetchListResponse_builder{Entries: f.pages[i]}
	if i+1 < len(f.pages) {
		b.NextPage = new("2")
	}
	return b.Build(), nil
}

// fakeSeriesMetadata tells Breaking Bad's TVDB ID by its TMDB ID.
type fakeSeriesMetadata struct {
	pluginv1connect.MetadataProviderServiceClient
}

func (fakeSeriesMetadata) GetMetadata(_ context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	if req.GetLookup().GetExternalIds()["tmdb"] != "1396" {
		return pluginv1.GetMetadataResponse_builder{Found: new(false)}.Build(), nil
	}
	return pluginv1.GetMetadataResponse_builder{
		Found: new(true), Metadata: pluginv1.Metadata_builder{ExternalIds: map[string]string{"tvdb": "81189"}}.Build(),
	}.Build(), nil
}

func listEntry(kind pluginv1.MediaKind, tmdb, date string) *pluginv1.ListEntry {
	return pluginv1.ListEntry_builder{
		Kind: &kind, Name: new("TMDB " + tmdb), ReleaseDate: &date, ExternalIds: map[string]string{"tmdb": tmdb},
	}.Build()
}

func TestSyncImportList(t *testing.T) {
	e := newSeriesEnv(t)
	movie, series := pluginv1.MediaKind_MEDIA_KIND_MOVIE, pluginv1.MediaKind_MEDIA_KIND_SERIES
	lists := &fakeLists{pages: [][]*pluginv1.ListEntry{
		{listEntry(movie, "604", "2021-05-01"), listEntry(movie, "605", "2001-05-01"), listEntry(series, "1396", "2008-01-20")},
		{listEntry(movie, "603", "2020-01-01")},
	}}
	e.rt.ListProviders = func() []ListProvider {
		return []ListProvider{{ID: "scraper-tmdb", Lists: lists, Metadata: fakeSeriesMetadata{}}}
	}
	if err := e.db.BlockedTitles().Add(e.ctx, &core.BlockedTitle{TitleKey: core.TmdbTitle(core.KindMovie, 604)}); err != nil {
		t.Fatal(err)
	}
	l := core.ImportList{
		ID: core.NewID(), Kind: core.KindMovie, Name: "Nolan", Plugin: "scraper-tmdb", List: "person_movies",
		Params: map[string]string{"id": "525"}, LibraryID: e.lib.ID, QualityProfileID: e.profile,
		Monitor: core.ListMonitorNone, After: time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC), Enabled: true,
	}
	if err := e.db.ImportLists().Create(e.ctx, &l); err != nil {
		t.Fatal(err)
	}
	added, err := e.rt.SyncImportList(e.ctx, l.ID)
	if err != nil || added != 1 {
		t.Fatalf("SyncImportList() = %d, %v, want = 1 added: the movie not blocklisted, released after", added, err)
	}
	wanted, err := e.db.Wanted().List(e.ctx)
	if err != nil || len(wanted) != 1 || wanted[0].AddedBy != l.ID {
		t.Fatalf("wanted = %+v, %v, want = one added by the list", wanted, err)
	}
	if it := e.item(wanted[0].ItemID); it.Monitored {
		t.Errorf("added movie monitored, want = unmonitored as the list says")
	}
	if jobs := e.jobs(JobSearch); len(jobs) != 0 {
		t.Errorf("search jobs = %v, want = none", jobs)
	}
	if got, _ := e.db.ImportLists().Get(e.ctx, l.ID); !got.LastSyncedAt.Equal(e.clock) || got.LastError != "" {
		t.Errorf("list = synced %v error %q, want = synced now", got.LastSyncedAt, got.LastError)
	}
	if added, err := e.rt.SyncImportList(e.ctx, l.ID); err != nil || added != 0 {
		t.Errorf("SyncImportList() again = %d, %v, want = none added", added, err)
	}

	shows := core.ImportList{
		ID: core.NewID(), Kind: core.KindSeries, Name: "Gilligan", Plugin: "scraper-tmdb", List: "person_series",
		LibraryID: e.shows.ID, QualityProfileID: e.seriesProfile, Monitor: core.ListMonitorWanted, Enabled: true,
	}
	if err := e.db.ImportLists().Create(e.ctx, &shows); err != nil {
		t.Fatal(err)
	}
	if added, err := e.rt.SyncImportList(e.ctx, shows.ID); err != nil || added != 1 {
		t.Errorf("SyncImportList(series) = %d, %v, want = Breaking Bad by its TVDB ID", added, err)
	}

	broken := l
	broken.ID, broken.Plugin = core.NewID(), "gone"
	if err := e.db.ImportLists().Create(e.ctx, &broken); err != nil {
		t.Fatal(err)
	}
	if err := e.rt.SyncImportLists(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.db.ImportLists().Get(e.ctx, broken.ID); got.LastError == "" {
		t.Errorf("list of a plugin gone has no error recorded")
	}
}

// fakeTitleSearch finds Breaking Bad on TMDB by its name and year.
type fakeTitleSearch struct {
	fakeSeriesMetadata
}

func (fakeTitleSearch) Search(_ context.Context, req *pluginv1.SearchRequest) (*pluginv1.SearchResponse, error) {
	l := req.GetLookup()
	if l.GetName() != "绝命毒师" || l.GetKind() != pluginv1.MediaKind_MEDIA_KIND_SERIES {
		return &pluginv1.SearchResponse{}, nil
	}
	return pluginv1.SearchResponse_builder{Results: []*pluginv1.SearchResult{
		pluginv1.SearchResult_builder{Name: new("Breaking Bad"), Year: new(int32(2008)), ExternalIds: map[string]string{"tmdb": "1396"}}.Build(),
	}}.Build(), nil
}

func TestSyncImportListWithoutTmdbIDs(t *testing.T) {
	e := newSeriesEnv(t)
	series := pluginv1.MediaKind_MEDIA_KIND_SERIES
	entry := func(name string, year int32) *pluginv1.ListEntry {
		return pluginv1.ListEntry_builder{Kind: &series, Name: new(name), Year: new(year), ExternalIds: map[string]string{"douban": "2" + name}}.Build()
	}
	lists := &fakeLists{pages: [][]*pluginv1.ListEntry{{entry("绝命毒师", 2008), entry("绝命毒师", 1990), entry("无人知晓", 2020)}}}
	e.rt.ListProviders = func() []ListProvider {
		// Douban's own metadata knows nothing of TVDB.
		return []ListProvider{{ID: "scraper-douban", Lists: lists, Metadata: fakeSeriesMetadata{}}}
	}
	e.rt.MetadataProviders = func() []MetadataProvider {
		return []MetadataProvider{{ID: "scraper-douban", Client: fakeSeriesMetadata{}}, {ID: "scraper-tmdb", Client: fakeTitleSearch{}}}
	}
	l := core.ImportList{
		ID: core.NewID(), Kind: core.KindSeries, Name: "豆瓣热门剧集", Plugin: "scraper-douban", List: "person_series",
		LibraryID: e.shows.ID, QualityProfileID: e.seriesProfile, Monitor: core.ListMonitorWanted, Enabled: true,
	}
	if err := e.db.ImportLists().Create(e.ctx, &l); err != nil {
		t.Fatal(err)
	}
	if added, err := e.rt.SyncImportList(e.ctx, l.ID); err != nil || added != 1 {
		t.Errorf("SyncImportList() = %d, %v, want = Breaking Bad found on TMDB by its name and year, the rest left", added, err)
	}
}

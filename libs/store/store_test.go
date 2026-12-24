package store_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store"
)

func ptr[T any](v T) *T { return &v }

func newLibrary(t *testing.T, s *store.Store, path string) core.Library {
	t.Helper()
	lib := core.Library{Name: "Library " + path, Kind: core.LibraryMixed, Paths: []string{path}}
	if err := s.Libraries().Create(t.Context(), &lib); err != nil {
		t.Fatalf("create library: %v", err)
	}
	return lib
}

func newItem(lib core.Library, kind core.ItemKind, name string) core.Item {
	return core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: kind, Name: name, DateAdded: time.Now()}
}

func upsert(t *testing.T, s *store.Store, items ...core.Item) {
	t.Helper()
	if err := s.Items().Upsert(t.Context(), items...); err != nil {
		t.Fatalf("upsert: %v", err)
	}
}

func names(items []core.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Name
	}
	return out
}

func query(t *testing.T, s *store.Store, q core.ItemQuery) []string {
	t.Helper()
	page, err := s.Items().Query(t.Context(), q)
	if err != nil {
		t.Fatalf("query %+v: %v", q, err)
	}
	return names(page.Items)
}

func TestLibraries(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := core.Library{Name: "Movies", Kind: core.LibraryMovies, Paths: []string{"/media/movies/"}, ScanInterval: time.Hour, PreferredLanguage: "en"}
		if err := s.Libraries().Create(ctx, &lib); err != nil {
			t.Fatal(err)
		}
		if lib.ID.IsZero() || lib.CreatedAt.IsZero() || lib.Paths[0] != "/media/movies" {
			t.Errorf("created library = %+v", lib)
		}
		got, err := s.Libraries().Get(ctx, lib.ID)
		if err != nil || got.Name != "Movies" || got.ScanInterval != time.Hour || got.PreferredLanguage != "en" {
			t.Errorf("Get = %+v, %v", got, err)
		}

		for _, p := range []string{"/media/movies", "/media/movies/4k", "/media"} {
			other := core.Library{Name: "Other", Kind: core.LibraryShows, Paths: []string{p}}
			if err := s.Libraries().Create(ctx, &other); !errors.Is(err, core.ErrConflict) {
				t.Errorf("overlapping path %s: error = %v, want ErrConflict", p, err)
			}
		}
		shows := core.Library{Name: "Shows", Kind: core.LibraryShows, Paths: []string{"/media/movies-old"}}
		if err := s.Libraries().Create(ctx, &shows); err != nil {
			t.Errorf("sibling path rejected: %v", err)
		}

		lib.Name = "Films"
		if err := s.Libraries().Update(ctx, &lib); err != nil || lib.Name != "Films" {
			t.Errorf("Update = %v", err)
		}
		list, err := s.Libraries().List(ctx)
		if err != nil || len(list) != 2 || list[0].Name != "Films" {
			t.Errorf("List = %+v, %v", list, err)
		}

		movie := newItem(lib, core.KindMovie, "Heat")
		upsert(t, s, movie)
		if err := s.Libraries().Delete(ctx, lib.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Items().Get(ctx, movie.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("item after library delete: %v, want ErrNotFound", err)
		}
		if _, err := s.Libraries().Get(ctx, lib.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get deleted library: %v", err)
		}
	})
}

func TestItemRoundTrip(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		premiere := time.Date(1995, 12, 15, 0, 0, 0, 0, time.UTC)
		modified := time.Now().Truncate(time.Microsecond).UTC()
		movie := newItem(lib, core.KindMovie, "Heat")
		movie.OriginalTitle = "Heat"
		movie.Path = "/media/Heat (1995)/Heat.mkv"
		movie.ProductionYear = 1995
		movie.PremiereDate = &premiere
		movie.Runtime = 170 * time.Minute
		movie.OfficialRating = "R"
		movie.ParentalRating = ptr(17)
		movie.CommunityRating = 8.3
		movie.Genres = []string{"Crime", "Drama", "Action"}
		movie.Studios = []string{"Warner Bros."}
		movie.ExternalIDs = map[core.Provider]string{core.ProviderTMDB: "949", core.ProviderIMDb: "tt0113277"}
		movie.FileModified = modified
		upsert(t, s, movie)

		got, err := s.Items().Get(ctx, movie.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.SortName != "Heat" || !slices.Equal(got.Genres, movie.Genres) || !slices.Equal(got.Studios, movie.Studios) ||
			got.ExternalIDs[core.ProviderIMDb] != "tt0113277" || !got.PremiereDate.Equal(premiere) ||
			got.Runtime != movie.Runtime || *got.ParentalRating != 17 || !got.FileModified.Equal(modified) {
			t.Errorf("Get = %+v", got)
		}

		// Metadata fields from NFO files round-trip.
		meta := newItem(lib, core.KindEpisode, "Pilot")
		meta.CustomRating = "TV-MA"
		meta.ProductionLocations = []string{"US", "CA"}
		meta.RemoteTrailers = []string{"https://www.youtube.com/watch?v=x"}
		meta.CollectionName = "Set"
		meta.OriginalLanguage, meta.SecondaryYear = "fr", 2019
		meta.DigitalReleaseDate = ptr(time.Date(2020, 3, 1, 0, 0, 0, 0, time.UTC))
		meta.PhysicalReleaseDate = ptr(time.Date(2020, 4, 1, 0, 0, 0, 0, time.UTC))
		meta.AlternativeTitles, meta.TranslatedTitles = []string{"Other"}, []string{"Autre"}
		meta.AspectRatio = "2.35:1"
		meta.Video3DFormat = core.Video3DHalfSideBySide
		meta.Album = "Arrival"
		meta.AirDays = []time.Weekday{time.Friday, time.Sunday}
		meta.AirTime = "9 PM"
		meta.DisplayOrder = core.OrderDVD
		meta.SeriesType = core.SeriesAnime
		meta.AbsoluteNumber = ptr(25)
		meta.Virtual, meta.Monitored = true, true
		meta.AirsBeforeSeasonNumber, meta.AirsAfterSeasonNumber, meta.AirsBeforeEpisodeNumber = ptr(3), ptr(2), ptr(1)
		meta.MetadataLanguage, meta.MetadataCountry = "en", "us"
		meta.Locked = true
		meta.LockedFields = []core.MetadataField{core.FieldCast, core.FieldOverview}
		upsert(t, s, meta)
		gotMeta, err := s.Items().Get(ctx, meta.ID)
		if err != nil {
			t.Fatal(err)
		}
		meta.SortName = "Pilot"
		meta.DateAdded, gotMeta.DateAdded = time.Time{}, time.Time{}
		if !reflect.DeepEqual(gotMeta, meta) {
			t.Errorf("metadata fields: got = %+v\nwant = %+v", gotMeta, meta)
		}

		if byPath, err := s.Items().GetByPath(ctx, lib.ID, movie.Path); err != nil || byPath.ID != movie.ID {
			t.Errorf("GetByPath = %v, %v", byPath.ID, err)
		}

		// Upsert replaces fields and multi-valued attributes.
		movie.Genres = []string{"Thriller"}
		movie.Overview = "A group of professional bank robbers…"
		upsert(t, s, movie)
		got, _ = s.Items().Get(ctx, movie.ID)
		if !slices.Equal(got.Genres, []string{"Thriller"}) || got.Overview != movie.Overview {
			t.Errorf("after re-upsert = %+v", got)
		}

		// Writing the item again without optional fields clears them.
		movie.PremiereDate, movie.ParentalRating, movie.FileModified = nil, nil, time.Time{}
		upsert(t, s, movie)
		got, _ = s.Items().Get(ctx, movie.ID)
		if got.PremiereDate != nil || got.ParentalRating != nil || got.InheritedRating != nil || !got.FileModified.IsZero() {
			t.Errorf("after clearing = premiere %v, rating %v, inherited %v, modified %v", got.PremiereDate, got.ParentalRating, got.InheritedRating, got.FileModified)
		}

		// A path belongs to one item per library.
		dup := newItem(lib, core.KindMovie, "Heat copy")
		dup.Path = movie.Path
		if err := s.Items().Upsert(ctx, dup); !errors.Is(err, core.ErrConflict) {
			t.Errorf("duplicate path: %v, want ErrConflict", err)
		}
		if err := s.Items().Upsert(ctx, core.Item{ID: core.NewID()}); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("invalid item: %v, want ErrInvalid", err)
		}
	})
}

// showTree creates a series with two seasons of two episodes each.
func showTree(t *testing.T, s *store.Store, lib core.Library) (series core.Item, episodes []core.Item) {
	t.Helper()
	series = newItem(lib, core.KindSeries, "The Wire")
	upsert(t, s, series)
	for sn := 1; sn <= 2; sn++ {
		season := newItem(lib, core.KindSeason, fmt.Sprintf("Season %d", sn))
		season.ParentID = series.ID
		season.IndexNumber = ptr(sn)
		upsert(t, s, season)
		for en := 2; en >= 1; en-- {
			ep := newItem(lib, core.KindEpisode, fmt.Sprintf("S%02dE%02d", sn, en))
			ep.ParentID = season.ID
			ep.ParentIndexNumber = ptr(sn)
			ep.IndexNumber = ptr(en)
			upsert(t, s, ep)
			episodes = append(episodes, ep)
		}
	}
	return series, episodes
}

func TestItemQuery(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		series, episodes := showTree(t, s, lib)

		movies := []core.Item{
			newItem(lib, core.KindMovie, "amélie"),
			newItem(lib, core.KindMovie, "Brazil"),
			newItem(lib, core.KindMovie, "千と千尋の神隠し"),
			newItem(lib, core.KindMovie, "Ｃａｒｏｌ"),
		}
		movies[0].Genres, movies[0].ProductionYear, movies[0].ParentalRating = []string{"Comedy", "Romance"}, 2001, ptr(12)
		movies[1].Genres, movies[1].ProductionYear, movies[1].ParentalRating = []string{"Drama"}, 1985, ptr(15)
		movies[2].Genres, movies[2].ProductionYear, movies[2].OriginalTitle = []string{"Animation"}, 2001, "Spirited Away"
		movies[3].ProductionYear, movies[3].ParentalRating = 2015, ptr(15)
		movies[0].ExternalIDs = map[core.Provider]string{core.ProviderTMDB: "194", core.ProviderIMDb: "tt0211915"}
		movies[1].ExternalIDs = map[core.Provider]string{core.ProviderTMDB: "68"}
		trailer := newItem(lib, core.KindVideo, "Brazil Trailer")
		trailer.Extra, trailer.OwnerID = core.ExtraTrailer, movies[1].ID
		upsert(t, s, append(movies, trailer)...)

		byName := []core.SortSpec{{Field: core.SortName}}
		moviesOnly := []core.ItemKind{core.KindMovie}
		tests := []struct {
			name string
			q    core.ItemQuery
			want []string
		}{
			{"by kind, case-insensitive name order", core.ItemQuery{Kinds: moviesOnly, Sort: byName}, []string{"amélie", "Brazil", "Ｃａｒｏｌ", "千と千尋の神隠し"}},
			{"descending", core.ItemQuery{Kinds: moviesOnly, Sort: []core.SortSpec{{Field: core.SortName, Desc: true}}}, []string{"千と千尋の神隠し", "Ｃａｒｏｌ", "Brazil", "amélie"}},
			{"children", core.ItemQuery{ParentID: series.ID, Sort: byName}, []string{"Season 1", "Season 2"}},
			{"top level", core.ItemQuery{TopLevel: true, Sort: byName}, []string{"amélie", "Brazil", "Ｃａｒｏｌ", "千と千尋の神隠し", "The Wire"}},
			{"descendants by index", core.ItemQuery{ParentID: series.ID, Recursive: true, Kinds: []core.ItemKind{core.KindEpisode}, Sort: []core.SortSpec{{Field: core.SortIndex}}}, []string{"S01E01", "S01E02", "S02E01", "S02E02"}},
			{"search ignores accents", core.ItemQuery{Search: "AMELIE"}, []string{"amélie"}},
			{"search full-width", core.ItemQuery{Search: "carol"}, []string{"Ｃａｒｏｌ"}},
			{"search CJK substring", core.ItemQuery{Search: "千尋"}, []string{"千と千尋の神隠し"}},
			{"search original title", core.ItemQuery{Search: "spirited"}, []string{"千と千尋の神隠し"}},
			{"extras excluded", core.ItemQuery{Search: "brazil"}, []string{"Brazil"}},
			{"extras included", core.ItemQuery{Search: "brazil", IncludeExtras: true, Sort: byName}, []string{"Brazil", "Brazil Trailer"}},
			{"extras of an item", core.ItemQuery{OwnerID: movies[1].ID}, []string{"Brazil Trailer"}},
			{"extras of an item without them", core.ItemQuery{OwnerID: movies[0].ID}, nil},
			{"genres any of", core.ItemQuery{Genres: []string{"Drama", "Animation"}, Sort: byName}, []string{"Brazil", "千と千尋の神隠し"}},
			{"external IDs any of", core.ItemQuery{ExternalIDs: map[core.Provider]string{core.ProviderTMDB: "68", core.ProviderIMDb: "tt0211915"}, Sort: byName}, []string{"amélie", "Brazil"}},
			{"external ID of another provider", core.ItemQuery{ExternalIDs: map[core.Provider]string{core.ProviderTVDB: "194"}}, nil},
			{"year range", core.ItemQuery{Kinds: moviesOnly, YearFrom: 2000, YearTo: 2010, Sort: byName}, []string{"amélie", "千と千尋の神隠し"}},
			{"max rating includes unrated", core.ItemQuery{Kinds: moviesOnly, Limits: core.ContentLimits{MaxParentalRating: ptr(12)}, Sort: byName}, []string{"amélie", "千と千尋の神隠し"}},
			{"max rating skips unrated", core.ItemQuery{Kinds: moviesOnly, Limits: core.ContentLimits{MaxParentalRating: ptr(12), BlockUnrated: true}}, []string{"amélie"}},
			{"year then name", core.ItemQuery{Kinds: moviesOnly, Sort: []core.SortSpec{{Field: core.SortProductionYear, Desc: true}, {Field: core.SortName}}}, []string{"Ｃａｒｏｌ", "amélie", "千と千尋の神隠し", "Brazil"}},
		}
		for _, tt := range tests {
			if got := query(t, s, tt.q); !slices.Equal(got, tt.want) {
				t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
			}
		}

		// Paging is stable and reports the total.
		page, err := s.Items().Query(ctx, core.ItemQuery{Kinds: moviesOnly, Sort: byName, Limit: 2, Offset: 1})
		if err != nil || page.Total != 4 || !slices.Equal(names(page.Items), []string{"Brazil", "Ｃａｒｏｌ"}) {
			t.Errorf("page = %q total %d, %v", names(page.Items), page.Total, err)
		}
		if _, err := s.Items().Query(ctx, core.ItemQuery{Limit: -1}); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("invalid query: %v", err)
		}

		// Walk streams everything regardless of limits.
		var walked int
		for _, err := range s.Items().Walk(ctx, core.ItemQuery{LibraryIDs: []core.ID{lib.ID}, Limit: 1}) {
			if err != nil {
				t.Fatal(err)
			}
			walked++
		}
		if want := 1 + 2 + len(episodes) + len(movies); walked != want {
			t.Errorf("Walk yielded %d items, want %d", walked, want)
		}

		// Deleting the series removes seasons and episodes.
		if err := s.Items().Delete(ctx, series.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Items().Get(ctx, episodes[0].ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("episode after series delete: %v", err)
		}
		// Deleting a movie removes its extras.
		if err := s.Items().Delete(ctx, movies[1].ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Items().Get(ctx, trailer.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("extra after owner delete: %v", err)
		}
	})
}

func TestInheritedRatings(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		series, episodes := showTree(t, s, lib)
		allowed := func() []string {
			t.Helper()
			return query(t, s, core.ItemQuery{Kinds: []core.ItemKind{core.KindEpisode}, Limits: core.ContentLimits{MaxParentalRating: ptr(12)}, Sort: []core.SortSpec{{Field: core.SortName}}})
		}
		if got := allowed(); len(got) != 4 {
			t.Fatalf("unrated series: got %q, want all episodes", got)
		}

		// Rating the series hides its unrated episodes, not a rated one.
		episodes[0].ParentalRating = ptr(7) // S01E02
		upsert(t, s, episodes[0])
		series.ParentalRating = ptr(17)
		upsert(t, s, series)
		if got, want := allowed(), []string{"S01E02"}; !slices.Equal(got, want) {
			t.Errorf("rated series: got %q, want %q", got, want)
		}
		got, err := s.Items().Get(ctx, episodes[1].ID)
		if err != nil || got.InheritedRating == nil || *got.InheritedRating != 17 || got.ParentalRating != nil {
			t.Errorf("episode = rating %v inherited %v, %v; want unrated and 17", got.ParentalRating, got.InheritedRating, err)
		}

		// Episodes written later inherit too, also when written with their
		// season.
		season := newItem(lib, core.KindSeason, "Season 3")
		season.ParentID = series.ID
		ep := newItem(lib, core.KindEpisode, "S03E01")
		ep.ParentID = season.ID
		upsert(t, s, ep, season)
		if got, err := s.Items().Get(ctx, ep.ID); err != nil || got.InheritedRating == nil || *got.InheritedRating != 17 {
			t.Errorf("new episode inherited %v, %v; want 17", got.InheritedRating, err)
		}

		// Unrating the series clears what its episodes inherited.
		series.ParentalRating = nil
		upsert(t, s, series)
		if got := allowed(); len(got) != 5 {
			t.Errorf("unrated again: got %q, want all episodes", got)
		}
	})
}

func TestInheritedLabels(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		series, episodes := showTree(t, s, lib)
		owner := core.NewID()
		if err := s.Users().Create(ctx, &core.User{ID: owner, Name: "kid", Kind: core.UserMember}); err != nil {
			t.Fatal(err)
		}
		playlist := newItem(lib, core.KindPlaylist, "Mine")
		playlist.UserID = owner
		upsert(t, s, playlist)
		labelled := func(l core.ContentLimits) []string {
			t.Helper()
			return query(t, s, core.ItemQuery{Kinds: []core.ItemKind{core.KindEpisode, core.KindPlaylist}, Limits: l, UserID: owner, Sort: []core.SortSpec{{Field: core.SortName}}})
		}
		kids := core.ContentLimits{AllowedLabels: []string{"Kids"}}
		if got := labelled(kids); !slices.Equal(got, []string{"Mine"}) {
			t.Errorf("no labels: got %q, want only the user's playlist", got)
		}

		// Labelling the series labels its episodes.
		series.Tags = []string{"KIDS", "Cartoon"}
		upsert(t, s, series)
		if got := labelled(kids); len(got) != 5 {
			t.Errorf("labelled series: got %q, want all episodes and the playlist", got)
		}
		got, err := s.Items().Get(ctx, episodes[0].ID)
		if err != nil || !slices.Equal(got.InheritedTags, []string{"kids", "cartoon"}) {
			t.Errorf("episode inherited tags = %q, %v; want kids and cartoon", got.InheritedTags, err)
		}

		// A label of one episode blocks it alone.
		episodes[0].Tags = []string{"scary"}
		upsert(t, s, episodes[0])
		if got := labelled(core.ContentLimits{AllowedLabels: []string{"kids"}, BlockedLabels: []string{"Scary"}}); len(got) != 4 || slices.Contains(got, episodes[0].Name) {
			t.Errorf("blocked episode: got %q, want the others", got)
		}

		// Unlabelling the series clears what its episodes inherited.
		series.Tags = nil
		upsert(t, s, series)
		if got := labelled(core.ContentLimits{AllowedLabels: []string{"scary"}}); !slices.Equal(got, []string{"Mine", episodes[0].Name}) {
			t.Errorf("unlabelled series: got %q, want the scary episode and the playlist", got)
		}
	})
}

func TestUserScopedQueries(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		a, b, c := newItem(lib, core.KindMovie, "A"), newItem(lib, core.KindMovie, "B"), newItem(lib, core.KindMovie, "C")
		upsert(t, s, a, b, c)
		alice := core.User{Name: "alice", Kind: core.UserMember}
		bob := core.User{Name: "bob", Kind: core.UserMember}
		for _, u := range []*core.User{&alice, &bob} {
			if err := s.Users().Create(ctx, u); err != nil {
				t.Fatal(err)
			}
		}
		earlier, later := time.Now().Add(-time.Hour), time.Now()
		for _, d := range []core.UserData{
			{UserID: alice.ID, ItemID: a.ID, Played: true, PlayCount: 3, LastPlayedAt: &earlier},
			{UserID: alice.ID, ItemID: b.ID, Position: 10 * time.Minute, Favorite: true, LastPlayedAt: &later, PlayCount: 1},
			{UserID: bob.ID, ItemID: c.ID, Played: true},
		} {
			if err := s.UserData().Put(ctx, &d); err != nil {
				t.Fatal(err)
			}
		}

		yes, no := true, false
		base := core.ItemQuery{UserID: alice.ID, Kinds: []core.ItemKind{core.KindMovie}, Sort: []core.SortSpec{{Field: core.SortName}}}
		with := func(f func(*core.ItemQuery)) core.ItemQuery { q := base; f(&q); return q }
		tests := []struct {
			name string
			q    core.ItemQuery
			want []string
		}{
			{"played", with(func(q *core.ItemQuery) { q.Played = &yes }), []string{"A"}},
			{"unplayed", with(func(q *core.ItemQuery) { q.Played = &no }), []string{"B", "C"}},
			{"favorite", with(func(q *core.ItemQuery) { q.Favorite = &yes }), []string{"B"}},
			{"resumable", with(func(q *core.ItemQuery) { q.Resumable = true }), []string{"B"}},
			{"last played", with(func(q *core.ItemQuery) { q.Sort = []core.SortSpec{{Field: core.SortLastPlayed, Desc: true}} }), []string{"B", "A", "C"}},
			{"play count", with(func(q *core.ItemQuery) { q.Sort = []core.SortSpec{{Field: core.SortPlayCount, Desc: true}} }), []string{"A", "B", "C"}},
		}
		for _, tt := range tests {
			if got := query(t, s, tt.q); !slices.Equal(got, tt.want) {
				t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
			}
		}

		got, err := s.UserData().Get(ctx, alice.ID, b.ID)
		if err != nil || got.Position != 10*time.Minute || !got.Favorite || got.LastPlayedAt == nil {
			t.Errorf("Get user data = %+v, %v", got, err)
		}
		if _, err := s.UserData().Get(ctx, bob.ID, a.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("missing user data: %v", err)
		}
		// Put replaces the state, clearing unset optional fields.
		reset := core.UserData{UserID: bob.ID, ItemID: c.ID, AudioStream: new(1), SubtitleStream: new(2), Rating: new(7.0), LastPlayedAt: &later}
		if err := s.UserData().Put(ctx, &reset); err != nil {
			t.Fatal(err)
		}
		reset = core.UserData{UserID: bob.ID, ItemID: c.ID}
		if err := s.UserData().Put(ctx, &reset); err != nil {
			t.Fatal(err)
		}
		if got, err := s.UserData().Get(ctx, bob.ID, c.ID); err != nil || got.Played || got.AudioStream != nil || got.SubtitleStream != nil || got.Rating != nil || got.LastPlayedAt != nil {
			t.Errorf("after replacing with empty state = %+v, %v", got, err)
		}
		many, err := s.UserData().GetMany(ctx, alice.ID, []core.ID{a.ID, b.ID, c.ID})
		if err != nil || len(many) != 2 || !many[a.ID].Played {
			t.Errorf("GetMany = %v, %v", many, err)
		}
		// Deleting a user removes their state.
		if err := s.Users().Delete(ctx, alice.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.UserData().Get(ctx, alice.ID, a.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("user data after user delete: %v", err)
		}
	})
}

func TestMediaSourcesAndImages(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		movie := newItem(lib, core.KindMovie, "Dune")
		upsert(t, s, movie)

		sources := []core.MediaSource{
			{
				Path: "/media/Dune/Dune 4K.mkv", Name: "4K", Container: "matroska,webm", Size: 60 << 30, Duration: 155 * time.Minute,
				Streams: []core.MediaStream{
					{
						Index: 0, Kind: core.StreamVideo, Codec: "hevc", Width: 3840, Height: 1600, ColorTransfer: "smpte2084", ColorPrimaries: "bt2020", ColorSpace: "bt2020nc",
						FrameRate: core.Rational{Num: 24000, Den: 1001}, DolbyVision: &core.DolbyVision{Profile: 8, Level: 6, BLCompatibilityID: 1, RPUPresent: true, BLPresent: true},
					},
					{Index: 1, Kind: core.StreamAudio, Codec: "truehd", Channels: 8, Language: "eng", Default: true},
					{Index: 2, Kind: core.StreamSubtitle, Codec: "hdmv_pgs_subtitle", Language: "eng"},
				},
				Chapters:  []core.Chapter{{Start: 0, Title: "Opening"}, {Start: 5 * time.Minute, Title: "Arrakis"}},
				Keyframes: []time.Duration{0, 2 * time.Second, 4 * time.Second},
				FileHash:  "8e245d9679d31e12",
			},
			{Path: "/media/Dune/Dune 1080p.mkv", Name: "1080p", Container: "matroska,webm"},
		}
		if err := s.MediaSources().Replace(ctx, movie.ID, sources); err != nil {
			t.Fatal(err)
		}
		got, err := s.MediaSources().ListForItem(ctx, movie.ID)
		if err != nil || len(got) != 2 || got[0].Name != "4K" {
			t.Fatalf("ListForItem = %+v, %v", got, err)
		}
		v := got[0].Streams[0]
		if v.DolbyVision == nil || v.DolbyVision.Profile != 8 || v.VideoRangeType() != core.RangeTypeDOVIWithHDR10 || v.FrameRate.Den != 1001 || len(got[0].Chapters) != 2 || len(got[0].Keyframes) != 3 {
			t.Errorf("source round trip = %+v", got[0])
		}
		if err := s.MediaSources().Replace(ctx, movie.ID, sources[1:]); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.MediaSources().ListForItem(ctx, movie.ID); len(got) != 1 || got[0].Name != "1080p" || got[0].Keyframes != nil {
			t.Errorf("after Replace = %+v", got)
		}
		// Keyframes read from a file without any differ from none read.
		sources[1].Keyframes = []time.Duration{}
		if err := s.MediaSources().Replace(ctx, movie.ID, sources[1:]); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.MediaSources().ListForItem(ctx, movie.ID); len(got) != 1 || got[0].Keyframes == nil || len(got[0].Keyframes) != 0 {
			t.Errorf("empty keyframes round trip = %#v", got[0].Keyframes)
		}

		person := core.Person{ID: core.NewID(), Name: "Denis Villeneuve"}
		if err := s.People().Upsert(ctx, person); err != nil {
			t.Fatal(err)
		}
		for _, owner := range []core.ID{movie.ID, person.ID} {
			imgs := []core.Image{
				{Kind: core.ImagePrimary, Path: "/cache/a.webp", Width: 400, Height: 600, Blurhash: "LEHV6nWB2yk8", Thumbhash: []byte{1, 2, 3}},
				{Kind: core.ImageBackdrop, Index: 1, RemoteURL: "https://example.com/b.jpg"},
			}
			if err := s.Images().Replace(ctx, owner, imgs); err != nil {
				t.Fatal(err)
			}
			got, err := s.Images().ListForOwner(ctx, owner)
			if err != nil || len(got) != 2 {
				t.Fatalf("images of %s = %+v, %v", owner, got, err)
			}
			// Ordered by kind, then index.
			backdrop, primary := got[0], got[1]
			if backdrop.Kind != core.ImageBackdrop || backdrop.RemoteURL != "https://example.com/b.jpg" || backdrop.OwnerID != owner ||
				primary.Kind != core.ImagePrimary || primary.Width != 400 || !slices.Equal(primary.Thumbhash, []byte{1, 2, 3}) {
				t.Errorf("images of %s = %+v", owner, got)
			}
		}
		// Batched by owner, and by ID.
		many, err := s.Images().ListForOwners(ctx, []core.ID{movie.ID, person.ID, core.NewID()})
		if err != nil || len(many) != 2 || len(many[movie.ID]) != 2 || len(many[person.ID]) != 2 || many[movie.ID][0].Kind != core.ImageBackdrop {
			t.Errorf("ListForOwners = %+v, %v", many, err)
		}
		if one, err := s.Images().Get(ctx, many[person.ID][1].ID); err != nil || one.OwnerID != person.ID || one.Kind != core.ImagePrimary {
			t.Errorf("Get image = %+v, %v", one, err)
		}
		if _, err := s.Images().Get(ctx, core.NewID()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get unknown image: %v", err)
		}
		if err := s.Images().Replace(ctx, core.NewID(), nil); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("images for unknown owner: %v", err)
		}

		// Deleting the item removes its sources and images.
		if err := s.Items().Delete(ctx, movie.ID); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.MediaSources().ListForItem(ctx, movie.ID); len(got) != 0 {
			t.Errorf("sources after delete = %d", len(got))
		}
		if got, _ := s.Images().ListForOwner(ctx, movie.ID); len(got) != 0 {
			t.Errorf("images after delete = %d", len(got))
		}
	})
}

func TestPeopleAndCredits(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		heat, ronin := newItem(lib, core.KindMovie, "Heat"), newItem(lib, core.KindMovie, "Ronin")
		upsert(t, s, heat, ronin)
		fetched := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
		deNiro := core.Person{
			ID: core.NewID(), Name: "Robert De Niro", ExternalIDs: map[core.Provider]string{core.ProviderTMDB: "380"},
			DetailsFetchedAt: &fetched,
		}
		pacino := core.Person{ID: core.NewID(), Name: "Al Pacino"}
		if err := s.People().Upsert(ctx, deNiro, pacino); err != nil {
			t.Fatal(err)
		}
		if p, err := s.People().FindByName(ctx, "robert de niro"); err != nil || p.ID != deNiro.ID || p.ExternalIDs[core.ProviderTMDB] != "380" ||
			p.DetailsFetchedAt == nil || !p.DetailsFetchedAt.Equal(fetched) {
			t.Errorf("FindByName = %+v, %v", p, err)
		}
		credits := []core.Credit{
			{PersonID: pacino.ID, Kind: core.CreditActor, Role: "Vincent Hanna", Order: 0},
			{PersonID: deNiro.ID, Kind: core.CreditActor, Role: "Neil McCauley", Order: 1},
		}
		if err := s.People().ReplaceCredits(ctx, heat.ID, credits); err != nil {
			t.Fatal(err)
		}
		if err := s.People().ReplaceCredits(ctx, ronin.ID, []core.Credit{{PersonID: deNiro.ID, Kind: core.CreditActor, Role: "Sam"}}); err != nil {
			t.Fatal(err)
		}
		got, err := s.People().CreditsForItem(ctx, heat.ID)
		if err != nil || len(got) != 2 || got[0].Role != "Vincent Hanna" {
			t.Errorf("CreditsForItem = %+v, %v", got, err)
		}
		if got := query(t, s, core.ItemQuery{PersonID: deNiro.ID, Sort: []core.SortSpec{{Field: core.SortName}}}); !slices.Equal(got, []string{"Heat", "Ronin"}) {
			t.Errorf("items of person = %q", got)
		}
	})
}

func TestUsers(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		u := core.User{
			Name: "Alice", Kind: core.UserAdmin,
			Access:      core.LibraryAccess{Libraries: []core.ID{lib.ID}, ContentLimits: core.ContentLimits{MaxParentalRating: ptr(13)}},
			Policy:      core.UserPolicy{AllowTranscoding: true},
			Preferences: core.PlaybackPreferences{AudioLanguages: []string{"jpn", "eng"}, SubtitleMode: core.SubtitlesSmart},
		}
		if err := s.Users().Create(ctx, &u); err != nil {
			t.Fatal(err)
		}
		got, err := s.Users().GetByName(ctx, "ALICE")
		if err != nil || got.ID != u.ID || !got.IsAdmin() || *got.Access.MaxParentalRating != 13 ||
			!slices.Equal(got.Preferences.AudioLanguages, []string{"jpn", "eng"}) || !got.Access.CanAccessLibrary(lib.ID) {
			t.Errorf("GetByName = %+v, %v", got, err)
		}
		dup := core.User{Name: "alice", Kind: core.UserMember, AuthProvider: "ldap"}
		if err := s.Users().Create(ctx, &dup); !errors.Is(err, core.ErrConflict) {
			t.Errorf("duplicate name: %v, want ErrConflict", err)
		}
		login := time.Now()
		u.Disabled, u.LastLoginAt = true, &login
		u.Access.BlockedLabels = []string{"Horror"}
		if err := s.Users().Update(ctx, &u); err != nil || !u.Disabled || u.LastLoginAt == nil {
			t.Errorf("Update = %+v, %v", u, err)
		}
		if got, err := s.Users().Get(ctx, u.ID); err != nil || !slices.Equal(got.Access.BlockedLabels, []string{"Horror"}) {
			t.Errorf("updated access = %+v, %v", got.Access, err)
		}
		if list, err := s.Users().List(ctx); err != nil || len(list) != 1 {
			t.Errorf("List = %v, %v", list, err)
		}
		// A server has one administrator.
		if err := s.Users().Create(ctx, &core.User{Name: "Bob", Kind: core.UserAdmin}); !errors.Is(err, core.ErrConflict) {
			t.Errorf("second administrator: %v, want ErrConflict", err)
		}
		kid := core.User{Name: "Kid", DisplayName: "Kiddo", Kind: core.UserManaged, Restriction: core.RestrictionOlderChild}
		if err := s.Users().Create(ctx, &kid); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Users().Get(ctx, kid.ID); err != nil || got.Kind != core.UserManaged || got.Restriction != core.RestrictionOlderChild || got.DisplayName != "Kiddo" {
			t.Errorf("managed user = %+v, %v", got, err)
		}
		kid.DisplayName = "Kit"
		if err := s.Users().Update(ctx, &kid); err != nil || kid.DisplayName != "Kit" {
			t.Errorf("renamed user = %+v, %v, want DisplayName = Kit", kid, err)
		}

		// Credentials: one of each kind, replaced, and deleted with the user.
		creds := s.Credentials()
		for _, c := range []core.Credential{
			{UserID: u.ID, Kind: core.CredentialPassword, Data: "$argon2id$a"},
			{UserID: u.ID, Kind: core.CredentialPassword, Data: "$argon2id$b"},
			{UserID: u.ID, Kind: core.CredentialPIN, Data: "$argon2id$pin"},
			{UserID: kid.ID, Kind: core.CredentialPIN, Data: "$argon2id$kid"},
		} {
			if err := creds.Put(ctx, &c); err != nil {
				t.Fatal(err)
			}
		}
		if err := creds.Put(ctx, &core.Credential{UserID: u.ID, Kind: "magic", Data: "x"}); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("unknown credential kind: %v, want ErrInvalid", err)
		}
		if got, err := creds.Get(ctx, u.ID, core.CredentialPassword); err != nil || got.Data != "$argon2id$b" {
			t.Errorf("replaced password = %+v, %v", got, err)
		}
		if list, err := creds.List(ctx, u.ID); err != nil || len(list) != 2 {
			t.Errorf("List = %+v, %v", list, err)
		}
		// Passkeys are many; putting one with its ID updates it.
		laptop := core.Credential{UserID: u.ID, Kind: core.CredentialPasskey, Name: "laptop", Data: `{"id":"a"}`}
		phone := core.Credential{UserID: u.ID, Kind: core.CredentialPasskey, Name: "phone", Data: `{"id":"b"}`}
		for _, c := range []*core.Credential{&laptop, &phone} {
			if err := creds.Put(ctx, c); err != nil {
				t.Fatal(err)
			}
		}
		used := time.Now().Truncate(time.Second)
		laptop.Data, laptop.LastUsedAt = `{"id":"a","count":2}`, &used
		if err := creds.Put(ctx, &laptop); err != nil {
			t.Fatal(err)
		}
		if list, err := creds.List(ctx, u.ID); err != nil || len(list) != 4 {
			t.Errorf("List with passkeys = %+v, %v", list, err)
		} else if i := slices.IndexFunc(list, func(c core.Credential) bool { return c.ID == laptop.ID }); i < 0 ||
			list[i].Data != laptop.Data || list[i].LastUsedAt == nil || !list[i].LastUsedAt.Equal(used) {
			t.Errorf("updated passkey = %+v", list)
		}
		if err := creds.Remove(ctx, phone.ID); err != nil {
			t.Fatal(err)
		}
		if err := creds.Delete(ctx, u.ID, core.CredentialPasskey); err != nil {
			t.Fatal(err)
		}
		if list, err := creds.List(ctx, u.ID); err != nil || len(list) != 2 {
			t.Errorf("List after removing passkeys = %+v, %v", list, err)
		}
		if err := creds.Delete(ctx, u.ID, core.CredentialPIN); err != nil {
			t.Fatal(err)
		}
		if err := creds.Delete(ctx, u.ID, core.CredentialPIN); err != nil {
			t.Errorf("deleting a missing credential: %v", err)
		}
		if _, err := creds.Get(ctx, u.ID, core.CredentialPIN); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("deleted PIN: %v, want ErrNotFound", err)
		}
		if err := s.Users().Delete(ctx, kid.ID); err != nil {
			t.Fatal(err)
		}
		if list, err := creds.List(ctx, kid.ID); err != nil || len(list) != 0 {
			t.Errorf("credentials of a deleted user = %+v, %v", list, err)
		}
		if _, err := s.Users().Get(ctx, core.NewID()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("unknown user: %v", err)
		}
	})
}

func TestTransactions(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/media")
		committed, rolledBack := newItem(lib, core.KindMovie, "Committed"), newItem(lib, core.KindMovie, "Rolled back")
		if err := s.InTx(ctx, func(tx core.Store) error { return tx.Items().Upsert(ctx, committed) }); err != nil {
			t.Fatal(err)
		}
		boom := errors.New("boom")
		err := s.InTx(ctx, func(tx core.Store) error {
			if err := tx.Items().Upsert(ctx, rolledBack); err != nil {
				return err
			}
			if _, err := tx.Jobs().Enqueue(ctx, &core.Job{Kind: "x", MaxAttempts: 1}); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("InTx error = %v", err)
		}
		if _, err := s.Items().Get(ctx, committed.ID); err != nil {
			t.Errorf("committed item: %v", err)
		}
		if _, err := s.Items().Get(ctx, rolledBack.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("rolled back item: %v", err)
		}
		if _, err := s.Jobs().Lease(ctx, "w", []string{"x"}, time.Minute); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("job enqueued in rolled back transaction: %v", err)
		}
	})
}

func TestJobQueue(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		q := s.Jobs()
		enqueue := func(j core.Job) core.Job {
			t.Helper()
			if j.MaxAttempts == 0 {
				j.MaxAttempts = 3
			}
			added, err := q.Enqueue(ctx, &j)
			if err != nil || !added {
				t.Fatalf("Enqueue(%s) = %v, %v", j.Kind, added, err)
			}
			return j
		}

		low := enqueue(core.Job{Kind: "scan", Priority: 0, UniqueKey: "scan:lib1"})
		high := enqueue(core.Job{Kind: "scan", Priority: 5})
		enqueue(core.Job{Kind: "scan", RunAt: time.Now().Add(time.Hour)}) // not due
		enqueue(core.Job{Kind: "other"})

		if added, err := q.Enqueue(ctx, &core.Job{Kind: "scan", UniqueKey: "scan:lib1", MaxAttempts: 1}); err != nil || added {
			t.Errorf("duplicate unique key: added=%v err=%v", added, err)
		}

		j, err := q.Lease(ctx, "w1", []string{"scan"}, time.Minute)
		if err != nil || j.ID != high.ID || j.State != core.JobRunning || j.Attempts != 1 || j.LeaseOwner != "w1" {
			t.Fatalf("first lease = %+v, %v; want the high-priority job", j, err)
		}
		if j2, err := q.Lease(ctx, "w2", []string{"scan"}, time.Minute); err != nil || j2.ID != low.ID {
			t.Fatalf("second lease = %+v, %v", j2, err)
		}
		if _, err := q.Lease(ctx, "w3", []string{"scan"}, time.Minute); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("third lease: %v, want ErrNotFound (remaining job not due)", err)
		}
		// Workers lease the kinds they handle at once.
		if _, err := q.Lease(ctx, "w3", []string{"probe", "scan", "refresh"}, time.Minute); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("lease of several kinds: %v, want ErrNotFound (remaining job not due)", err)
		}
		if j, err := q.Lease(ctx, "w3", []string{"probe", "other", "refresh"}, time.Minute); err != nil || j.Kind != "other" {
			t.Errorf("lease of several kinds = %+v, %v, want = the other job", j, err)
		}

		if err := q.Complete(ctx, high.ID, "intruder", ""); !errors.Is(err, core.ErrConflict) {
			t.Errorf("complete by non-owner: %v, want ErrConflict", err)
		}
		if err := q.Extend(ctx, high.ID, "w1", time.Minute); err != nil {
			t.Errorf("Extend: %v", err)
		}
		if err := q.Complete(ctx, high.ID, "w1", "scanned 3 files"); err != nil {
			t.Errorf("Complete: %v", err)
		}
		done, err := q.List(ctx, core.JobQuery{States: []core.JobState{core.JobSucceeded}})
		if err != nil || len(done.Items) != 1 || done.Items[0].ID != high.ID || done.Items[0].Result != "scanned 3 files" {
			t.Errorf("succeeded jobs = %+v, %v, want = the completed job with its result", done.Items, err)
		}
		if err := q.Complete(ctx, high.ID, "w1", ""); !errors.Is(err, core.ErrConflict) {
			t.Errorf("complete twice: %v, want ErrConflict", err)
		}

		// A failure schedules a retry with backoff; the key is free again
		// only after the job finishes for good.
		if err := q.Fail(ctx, low.ID, "w2", errors.New("disk offline")); err != nil {
			t.Fatal(err)
		}
		if _, err := q.Lease(ctx, "w2", []string{"scan"}, time.Minute); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("lease during backoff: %v, want ErrNotFound", err)
		}
	})
}

func TestJobRelease(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		q := s.Jobs()
		earlier := time.Now().Add(-2 * time.Minute)
		later := time.Now().Add(-time.Minute)

		first := core.Job{Kind: "transcribe", UniqueKey: "tr:1", MaxAttempts: 2, RunAt: earlier}
		if _, err := q.Enqueue(ctx, &first); err != nil {
			t.Fatal(err)
		}
		second := core.Job{Kind: "transcribe", UniqueKey: "tr:2", MaxAttempts: 2, RunAt: later}
		if _, err := q.Enqueue(ctx, &second); err != nil {
			t.Fatal(err)
		}

		leased, err := q.Lease(ctx, "w1", []string{"transcribe"}, time.Minute)
		if err != nil || leased.ID != first.ID || leased.Attempts != 1 {
			t.Fatalf("Lease = %+v, %v; want first with attempts=1", leased, err)
		}
		if err := q.Release(ctx, first.ID, "wrong-owner"); !errors.Is(err, core.ErrConflict) {
			t.Errorf("Release by non-owner = %v, want ErrConflict", err)
		}
		if err := q.Release(ctx, first.ID, "w1"); err != nil {
			t.Fatalf("Release: %v", err)
		}

		// Re-leased immediately ahead of second, without incrementing attempts past 1.
		again, err := q.Lease(ctx, "w2", []string{"transcribe"}, time.Minute)
		if err != nil || again.ID != first.ID || again.Attempts != 1 {
			t.Fatalf("re-Lease = %+v, %v; want first with attempts=1", again, err)
		}

		// When a duplicate pending job is queued while running, Release completes the
		// running row cleanly so the queued one runs next without unique-key conflicts.
		dup := core.Job{Kind: "transcribe", UniqueKey: "tr:1", MaxAttempts: 2, RunAt: later}
		if added, err := q.Enqueue(ctx, &dup); err != nil || !added {
			t.Fatalf("Enqueue dup = %v, %v", added, err)
		}
		if err := q.Release(ctx, first.ID, "w2"); err != nil {
			t.Fatalf("Release with pending dup: %v", err)
		}
		next, err := q.Lease(ctx, "w3", []string{"transcribe"}, time.Minute)
		if err != nil || (next.ID != second.ID && next.ID != dup.ID) {
			t.Fatalf("Lease after dup release = %+v, %v", next, err)
		}
	})
}

func TestJobCancel(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		q := s.Jobs()

		j := core.Job{Kind: "transcribe", UniqueKey: "tr:cancel", MaxAttempts: 3}
		if _, err := q.Enqueue(ctx, &j); err != nil {
			t.Fatal(err)
		}
		canceled, err := q.Cancel(ctx, j.ID, "transcription canceled")
		if err != nil || !canceled {
			t.Fatalf("Cancel pending = %v, %v; want true, nil", canceled, err)
		}
		got, err := q.List(ctx, core.JobQuery{Kinds: []string{"transcribe"}, States: []core.JobState{core.JobCanceled}})
		if err != nil || len(got.Items) != 1 || got.Items[0].ID != j.ID {
			t.Fatalf("canceled jobs = %+v, %v; want 1 canceled job", got.Items, err)
		}
		// Already canceled: second cancel returns false, and the UniqueKey is free immediately.
		if again, err := q.Cancel(ctx, j.ID, "again"); err != nil || again {
			t.Errorf("Cancel twice = %v, %v; want false, nil", again, err)
		}
		replacement := core.Job{Kind: "transcribe", UniqueKey: "tr:cancel", MaxAttempts: 3}
		if added, err := q.Enqueue(ctx, &replacement); err != nil || !added {
			t.Fatalf("Enqueue after cancel = %v, %v; want true, nil", added, err)
		}
		// Running jobs are not canceled by Cancel.
		if _, err := q.Lease(ctx, "w1", []string{"transcribe"}, time.Minute); err != nil {
			t.Fatal(err)
		}
		if running, err := q.Cancel(ctx, replacement.ID, "nope"); err != nil || running {
			t.Errorf("Cancel running = %v, %v; want false, nil", running, err)
		}
	})
}

func TestJobUniqueKeys(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		q := s.Jobs()
		kinds := []string{"refresh"}
		enqueue := func(key string) (core.Job, bool) {
			t.Helper()
			j := core.Job{Kind: "refresh", UniqueKey: key, MaxAttempts: 3}
			added, err := q.Enqueue(ctx, &j)
			if err != nil {
				t.Fatalf("Enqueue(%s): %v", key, err)
			}
			return j, added
		}
		lease := func(owner string, ttl time.Duration) (core.Job, error) {
			t.Helper()
			return q.Lease(ctx, owner, kinds, ttl)
		}

		// A pending job deduplicates.
		first, added := enqueue("refresh:1")
		if !added {
			t.Fatal("first job not enqueued")
		}
		if _, added := enqueue("refresh:1"); added {
			t.Error("duplicate of a pending job: added = true, want = false")
		}

		// A running one does not: the job asked for while it runs is queued.
		if j, err := lease("w1", time.Minute); err != nil || j.ID != first.ID {
			t.Fatalf("lease = %v, %v, want = the first job", j.ID, err)
		}
		second, added := enqueue("refresh:1")
		if !added {
			t.Fatal("job asked for while another runs: added = false, want = true")
		}
		if _, added := enqueue("refresh:1"); added {
			t.Error("duplicate of the queued job: added = true, want = false")
		}
		// It waits while the first runs; other keys do not.
		other, _ := enqueue("refresh:2")
		if j, err := lease("w2", time.Minute); err != nil || j.ID != other.ID {
			t.Fatalf("lease = %v, %v, want = the job of another key", j.ID, err)
		}
		if j, err := lease("w2", time.Minute); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("lease while the key runs = %v, %v, want = ErrNotFound", j.ID, err)
		}
		// Once the first is done, the second is leased.
		if err := q.Complete(ctx, first.ID, "w1", ""); err != nil {
			t.Fatal(err)
		}
		if j, err := lease("w2", time.Minute); err != nil || j.ID != second.ID {
			t.Fatalf("lease after completion = %v, %v, want = the second job", j.ID, err)
		}

		// An expired lease is taken over before the pending job of its key,
		// which waits until the job is done.
		third, _ := enqueue("refresh:1")
		if err := q.Complete(ctx, second.ID, "w2", ""); err != nil {
			t.Fatal(err)
		}
		if j, err := lease("crashed", 10*time.Millisecond); err != nil || j.ID != third.ID {
			t.Fatalf("lease = %v, %v, want = the third job", j.ID, err)
		}
		fourth, _ := enqueue("refresh:1")
		time.Sleep(30 * time.Millisecond)
		if j, err := lease("w3", time.Minute); err != nil || j.ID != third.ID || j.Attempts != 2 {
			t.Fatalf("lease after expiry = %v (attempt %d), %v, want = the third job again", j.ID, j.Attempts, err)
		}
		if j, err := lease("w3", time.Minute); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("lease while the key runs again = %v, %v, want = ErrNotFound", j.ID, err)
		}
		// A failure retried under the key: the queued job stands for the
		// retry, so the failed one finishes for good.
		if err := q.Fail(ctx, third.ID, "w3", errors.New("boom")); err != nil {
			t.Fatal(err)
		}
		if j, err := lease("w3", time.Minute); err != nil || j.ID != fourth.ID {
			t.Fatalf("lease after failure = %v, %v, want = the fourth job", j.ID, err)
		}
		page, err := q.List(ctx, core.JobQuery{States: []core.JobState{core.JobFailed}})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 1 || page.Items[0].ID != third.ID {
			t.Errorf("failed jobs = %d, want = the third job", page.Total)
		}
		// Without one queued, a failure is retried under the key.
		if err := q.Fail(ctx, fourth.ID, "w3", errors.New("boom")); err != nil {
			t.Fatal(err)
		}
		if _, added := enqueue("refresh:1"); added {
			t.Error("duplicate of a job awaiting its retry: added = true, want = false")
		}
	})
}

func TestJobRetriesAndExpiry(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		q := s.Jobs()
		job := core.Job{Kind: "refresh", MaxAttempts: 1, UniqueKey: "refresh:1"}
		if _, err := q.Enqueue(ctx, &job); err != nil {
			t.Fatal(err)
		}

		// An expired lease makes the job available to another worker.
		if _, err := q.Lease(ctx, "crashed", []string{"refresh"}, 10*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
		j, err := q.Lease(ctx, "w2", []string{"refresh"}, time.Minute)
		if err != nil || j.ID != job.ID || j.Attempts != 2 {
			t.Fatalf("re-lease after expiry = %+v, %v", j, err)
		}
		if err := q.Complete(ctx, job.ID, "crashed", ""); !errors.Is(err, core.ErrConflict) {
			t.Errorf("stale owner completed the job: %v", err)
		}

		// Attempts exhausted: the job fails for good and frees its key.
		if err := q.Fail(ctx, job.ID, "w2", errors.New("bad metadata")); err != nil {
			t.Fatal(err)
		}
		if added, err := q.Enqueue(ctx, &core.Job{Kind: "refresh", UniqueKey: "refresh:1", MaxAttempts: 1}); err != nil || !added {
			t.Errorf("enqueue after failure: added=%v err=%v", added, err)
		}

		// A final error fails the job though it has attempts left.
		final := core.Job{Kind: "final", MaxAttempts: 5}
		if _, err := q.Enqueue(ctx, &final); err != nil {
			t.Fatal(err)
		}
		if _, err := q.Lease(ctx, "w", []string{"final"}, time.Minute); err != nil {
			t.Fatal(err)
		}
		if err := q.Fail(ctx, final.ID, "w", fmt.Errorf("stop: %w", core.Final(errors.New("canceled")))); err != nil {
			t.Fatal(err)
		}
		page, err := q.List(ctx, core.JobQuery{IDs: []core.ID{final.ID}})
		if err != nil || len(page.Items) != 1 || page.Items[0].State != core.JobFailed {
			t.Errorf("job failed with a final error = %+v, %v; want failed", page.Items, err)
		}
	})
}

func TestConcurrentLeases(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := context.Background()
		const n = 20
		for range n {
			if _, err := s.Jobs().Enqueue(ctx, &core.Job{Kind: "work", MaxAttempts: 1}); err != nil {
				t.Fatal(err)
			}
		}
		var (
			mu     sync.Mutex
			leased = map[core.ID]string{}
			wg     sync.WaitGroup
		)
		for w := range 5 {
			wg.Go(func() {
				owner := fmt.Sprintf("w%d", w)
				for {
					j, err := s.Jobs().Lease(ctx, owner, []string{"work"}, time.Minute)
					if errors.Is(err, core.ErrNotFound) {
						return
					}
					if err != nil {
						t.Errorf("lease: %v", err)
						return
					}
					mu.Lock()
					if prev, dup := leased[j.ID]; dup {
						t.Errorf("job %s leased by %s and %s", j.ID, prev, owner)
					}
					leased[j.ID] = owner
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		if len(leased) != n {
			t.Errorf("leased %d jobs, want %d", len(leased), n)
		}
	})
}

func TestReopenSQLite(t *testing.T) {
	ctx := t.Context()
	dsn := "sqlite:" + t.TempDir() + "/mavio.db"
	s, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	lib := newLibrary(t, s, "/media")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Migrations already applied are skipped; data survives.
	s, err = store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()
	if _, err := s.Libraries().Get(ctx, lib.ID); err != nil {
		t.Errorf("library after reopen: %v", err)
	}
	if s.Dialect() != store.DialectSQLite {
		t.Errorf("Dialect() = %q", s.Dialect())
	}
}

func TestOpenRejectsUnknownDSN(t *testing.T) {
	if _, err := store.Open(t.Context(), "mysql://localhost/mavio"); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("Open(mysql) error = %v, want ErrInvalid", err)
	}
}

func TestUserAccounts(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		u := core.User{Name: "alice", Kind: core.UserMember, AccountID: "acct-alice"}
		if err := s.Users().Create(ctx, &u); err != nil {
			t.Fatal(err)
		}
		got, err := s.Users().GetByAccountID(ctx, "acct-alice")
		if err != nil || got.ID != u.ID || got.AccountID != "acct-alice" {
			t.Errorf("GetByAccountID = %+v, %v", got, err)
		}
		if _, err := s.Users().GetByAccountID(ctx, "acct-other"); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("unknown account: %v, want ErrNotFound", err)
		}
		dup := core.User{Name: "bob", Kind: core.UserMember, AccountID: "acct-alice"}
		if err := s.Users().Create(ctx, &dup); !errors.Is(err, core.ErrConflict) {
			t.Errorf("duplicate account: %v, want ErrConflict", err)
		}
		// Users without accounts do not collide.
		for _, name := range []string{"carol", "dave"} {
			if err := s.Users().Create(ctx, &core.User{Name: name, Kind: core.UserMember}); err != nil {
				t.Fatal(err)
			}
		}
		u.AccountID = ""
		if err := s.Users().Update(ctx, &u); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Users().GetByAccountID(ctx, "acct-alice"); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("cleared account: %v, want ErrNotFound", err)
		}
	})
}

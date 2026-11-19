package store_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store"
)

func studioNames(list []core.Studio) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.Name
	}
	return out
}

func TestStudios(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		repo := s.Studios()
		a24 := core.Studio{
			ID: core.NewID(), Kind: core.StudioGeneric, Name: "A24", Aliases: []string{"A24 Films"},
			ExternalIDs: map[core.Provider]string{"tmdb_company": "41077"},
		}
		s1 := core.Studio{ID: core.NewID(), Kind: core.StudioMaker, Name: "S1 NO.1 STYLE", OriginalName: "エスワン ナンバーワンスタイル"}
		dup := core.Studio{
			ID: core.NewID(), Kind: core.StudioMaker, Name: "S1", Aliases: []string{"s1 no1 style"},
			ExternalIDs: map[core.Provider]string{"dmm_maker": "3152"},
		}
		for _, st := range []*core.Studio{&a24, &s1, &dup} {
			if err := repo.Create(ctx, st); err != nil {
				t.Fatal(err)
			}
		}
		clash := core.Studio{ID: core.NewID(), Kind: core.StudioGeneric, Name: "Other", ExternalIDs: map[core.Provider]string{"tmdb_company": "41077"}}
		if err := repo.Create(ctx, &clash); !errors.Is(err, core.ErrConflict) {
			t.Errorf("Create(taken external ID) = %v, want = ErrConflict", err)
		}
		got, err := repo.Get(ctx, a24.ID)
		if err != nil || !reflect.DeepEqual(got, a24) {
			t.Fatalf("Get() = %+v, %v, want = %+v", got, err, a24)
		}

		matches := []struct {
			name string
			ref  core.StudioRef
			want []string
		}{
			{"external ID", core.StudioRef{Kind: core.StudioGeneric, Name: "x", ExternalIDs: map[core.Provider]string{"tmdb_company": "41077"}}, []string{"A24"}},
			{"external ID of another kind", core.StudioRef{Kind: core.StudioLabel, ExternalIDs: map[core.Provider]string{"dmm_maker": "3152"}}, []string{"S1"}},
			{"name", core.StudioRef{Kind: core.StudioGeneric, Name: "a24"}, []string{"A24"}},
			{"original name", core.StudioRef{Kind: core.StudioMaker, Name: "?", OriginalName: "エスワン ナンバーワンスタイル"}, []string{"S1 NO.1 STYLE"}},
			{"alias", core.StudioRef{Kind: core.StudioGeneric, Name: "A24 FILMS"}, []string{"A24"}},
			{"name of another kind", core.StudioRef{Kind: core.StudioNetwork, Name: "A24"}, []string{}},
		}
		for _, tt := range matches {
			found, err := repo.Match(ctx, tt.ref)
			if err != nil {
				t.Fatal(err)
			}
			if got := studioNames(found); !slices.Equal(got, tt.want) {
				t.Errorf("Match(%s) = %q, want = %q", tt.name, got, tt.want)
			}
		}

		page, err := repo.List(ctx, core.StudioQuery{Kinds: []core.StudioKind{core.StudioMaker}})
		if err != nil || page.Total != 2 || !slices.Equal(studioNames(page.Items), []string{"S1", "S1 NO.1 STYLE"}) {
			t.Errorf("List(makers) = %q (%d), %v", studioNames(page.Items), page.Total, err)
		}
		page, err = repo.List(ctx, core.StudioQuery{Search: "films"})
		if err != nil || !slices.Equal(studioNames(page.Items), []string{"A24"}) {
			t.Errorf("List(search alias) = %q, %v", studioNames(page.Items), err)
		}

		lib := newLibrary(t, s, "/studios")
		movie := newItem(lib, core.KindMovie, "Work")
		movie.Studios, movie.StudioIDs = []string{"S1", "S1 NO.1 STYLE"}, []core.ID{dup.ID, s1.ID}
		other := newItem(lib, core.KindMovie, "Other")
		other.StudioIDs = []core.ID{dup.ID}
		upsert(t, s, movie, other)
		it, err := s.Items().Get(ctx, movie.ID)
		if err != nil || !slices.Equal(it.StudioIDs, movie.StudioIDs) || !slices.Equal(it.Studios, movie.Studios) {
			t.Fatalf("Get(item) studios = %v %q, %v", it.StudioIDs, it.Studios, err)
		}
		if got := query(t, s, core.ItemQuery{StudioIDs: []core.ID{dup.ID}}); !slices.Equal(slices.Sorted(slices.Values(got)), []string{"Other", "Work"}) {
			t.Errorf("Query(studio) = %q", got)
		}
		img := core.Image{ID: core.NewID(), Kind: core.ImageLogo, RemoteURL: "https://example.com/s1.png"}
		if err := s.Images().Replace(ctx, dup.ID, []core.Image{img}); err != nil {
			t.Fatal(err)
		}

		if err := repo.Merge(ctx, dup.ID, s1.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Get(ctx, dup.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get(merged) = %v, want = ErrNotFound", err)
		}
		merged, err := repo.Get(ctx, s1.ID)
		if err != nil || !slices.Equal(merged.Aliases, []string{"S1", "s1 no1 style"}) || merged.ExternalIDs["dmm_maker"] != "3152" {
			t.Errorf("Get(target) = %+v, %v", merged, err)
		}
		if it, _ := s.Items().Get(ctx, movie.ID); !slices.Equal(it.StudioIDs, []core.ID{s1.ID}) {
			t.Errorf("item studios after merging = %v, want = [%s]", it.StudioIDs, s1.ID)
		}
		if it, _ := s.Items().Get(ctx, other.ID); !slices.Equal(it.StudioIDs, []core.ID{s1.ID}) {
			t.Errorf("other item studios after merging = %v, want = [%s]", it.StudioIDs, s1.ID)
		}
		if imgs, err := s.Images().ListForOwner(ctx, s1.ID); err != nil || len(imgs) != 1 || imgs[0].OwnerID != s1.ID {
			t.Errorf("logo after merging = %+v, %v", imgs, err)
		}
		if found, _ := repo.Match(ctx, core.StudioRef{Kind: core.StudioMaker, ExternalIDs: map[core.Provider]string{"dmm_maker": "3152"}}); !slices.Equal(studioNames(found), []string{"S1 NO.1 STYLE"}) {
			t.Errorf("Match(after merging) = %q", studioNames(found))
		}

		if err := repo.Delete(ctx, s1.ID); err != nil {
			t.Fatal(err)
		}
		if it, _ := s.Items().Get(ctx, movie.ID); len(it.StudioIDs) != 0 {
			t.Errorf("item studios after deleting = %v, want = none", it.StudioIDs)
		}
	})
}

func TestGenres(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		repo := s.Genres()
		sf := core.Genre{Key: "tmdb:878", Names: map[string]string{"en": "Science Fiction"}}
		cp := core.Genre{Key: "jav:creampie", Names: map[string]string{"ja": "中出し", "zh-Hans": "中出"}, Aliases: []string{"Creampie", "内射"}}
		if err := repo.Merge(ctx, sf, cp); err != nil {
			t.Fatal(err)
		}
		if err := repo.Merge(ctx, core.Genre{Key: "tmdb:878", Names: map[string]string{"zh-Hans": "科幻"}, Aliases: []string{"Sci-Fi"}}); err != nil {
			t.Fatal(err)
		}
		got, err := repo.Get(ctx, "tmdb:878")
		want := core.Genre{Key: "tmdb:878", Names: map[string]string{"en": "Science Fiction", "zh-Hans": "科幻"}, Aliases: []string{"Sci-Fi"}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Get() = %+v, %v, want = %+v", got, err, want)
		}
		list, err := repo.List(ctx, "jav:")
		if err != nil || len(list) != 1 || list[0].Key != "jav:creampie" {
			t.Errorf("List(jav:) = %+v, %v", list, err)
		}
		for word, want := range map[string][]string{"creampie": {"jav:creampie"}, "中出し": {"jav:creampie"}, "科幻": {"tmdb:878"}, "nothing": nil} {
			if got, err := repo.MatchAlias(ctx, word); err != nil || !slices.Equal(got, want) {
				t.Errorf("MatchAlias(%q) = %q, %v, want = %q", word, got, err, want)
			}
		}
		lib := newLibrary(t, s, "/genres")
		movie := newItem(lib, core.KindMovie, "Arrival")
		movie.Genres, movie.GenreKeys = []string{"Science Fiction"}, []string{"tmdb:878"}
		upsert(t, s, movie)
		if it, err := s.Items().Get(ctx, movie.ID); err != nil || !slices.Equal(it.GenreKeys, movie.GenreKeys) {
			t.Errorf("Get(item) genre keys = %q, %v", it.GenreKeys, err)
		}
		if err := repo.Delete(ctx, "tmdb:878"); err != nil {
			t.Fatal(err)
		}
		if it, _ := s.Items().Get(ctx, movie.ID); len(it.GenreKeys) != 0 || len(it.Genres) != 1 {
			t.Errorf("item genres after deleting = %q %q", it.GenreKeys, it.Genres)
		}
	})
}

func TestPeopleAliasesAndMerging(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		repo := s.People()
		yua := core.Person{
			ID: core.NewID(), Name: "Yua Mikami", Gender: core.GenderFemale,
			Aliases: []core.PersonAlias{{Name: "三上悠亜", Language: "ja"}}, ExternalIDs: map[core.Provider]string{"dmm_actress": "1044099"},
		}
		old := core.Person{ID: core.NewID(), Name: "鬼頭桃菜", ExternalIDs: map[core.Provider]string{"javdb": "abc"}}
		madonna := core.Person{ID: core.NewID(), Name: "Madonna"}
		if err := repo.Upsert(ctx, yua, old, madonna); err != nil {
			t.Fatal(err)
		}
		got, err := repo.Get(ctx, yua.ID)
		if err != nil || !reflect.DeepEqual(got, yua) {
			t.Fatalf("Get() = %+v, %v, want = %+v", got, err, yua)
		}
		matches := []struct {
			name, person string
			ids          map[core.Provider]string
			want         []string
		}{
			{"external ID", "x", map[core.Provider]string{"dmm_actress": "1044099"}, []string{"Yua Mikami"}},
			{"name", "yua mikami", nil, []string{"Yua Mikami"}},
			{"alias", "三上悠亜", nil, []string{"Yua Mikami"}},
			{"single word", "Madonna", nil, nil},
		}
		for _, tt := range matches {
			found, err := repo.Match(ctx, tt.person, tt.ids)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, p := range found {
				got = append(got, p.Name)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Match(%s) = %q, want = %q", tt.name, got, tt.want)
			}
		}

		lib := newLibrary(t, s, "/people")
		a, b := newItem(lib, core.KindMovie, "A"), newItem(lib, core.KindMovie, "B")
		upsert(t, s, a, b)
		for _, c := range []struct {
			item   core.ID
			people []core.ID
		}{{a.ID, []core.ID{yua.ID, old.ID}}, {b.ID, []core.ID{old.ID}}} {
			var credits []core.Credit
			for i, p := range c.people {
				credits = append(credits, core.Credit{PersonID: p, Kind: core.CreditActor, Order: i})
			}
			if err := repo.ReplaceCredits(ctx, c.item, credits); err != nil {
				t.Fatal(err)
			}
		}
		lst := core.ImportList{
			ID: core.NewID(), Kind: core.KindMovie, Name: "Follow", Plugin: "p", List: "person",
			Subject: old.ID, LibraryID: lib.ID, QualityProfileID: core.NewID(), Monitor: core.ListMonitorNone, Enabled: true,
		}
		if err := s.ImportLists().Create(ctx, &lst); err != nil {
			t.Fatal(err)
		}

		if err := repo.Merge(ctx, old.ID, yua.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Get(ctx, old.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get(merged) = %v, want = ErrNotFound", err)
		}
		got, _ = repo.Get(ctx, yua.ID)
		if !slices.Equal(got.Aliases, []core.PersonAlias{{Name: "三上悠亜", Language: "ja"}, {Name: "鬼頭桃菜"}}) || got.ExternalIDs["javdb"] != "abc" {
			t.Errorf("Get(target) = %+v", got)
		}
		for _, item := range []core.ID{a.ID, b.ID} {
			credits, err := repo.CreditsForItem(ctx, item)
			if err != nil || len(credits) != 1 || credits[0].PersonID != yua.ID {
				t.Errorf("CreditsForItem() = %+v, %v, want = one credit of the target", credits, err)
			}
		}
		if l, _ := s.ImportLists().Get(ctx, lst.ID); l.Subject != yua.ID {
			t.Errorf("follow subject after merging = %s, want = %s", l.Subject, yua.ID)
		}
	})
}

func TestImportLists(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		repo := s.ImportLists()
		lib := newLibrary(t, s, "/lists")
		follow := core.ImportList{
			ID: core.NewID(), Kind: core.KindMovie, Name: "Nolan", Plugin: "scraper-tmdb", List: "person",
			Params: map[string]string{"id": "525"}, Subject: core.NewID(), LibraryID: lib.ID, QualityProfileID: core.NewID(), Monitor: core.ListMonitorNone,
			Filters: map[string]string{"x": "y"}, Tags: []string{"nolan"}, Enabled: true,
		}
		top := core.ImportList{
			ID: core.NewID(), Kind: core.KindMovie, Name: "Popular", Plugin: "scraper-tmdb", List: "popular",
			LibraryID: lib.ID, QualityProfileID: core.NewID(), Monitor: core.ListMonitorNone,
		}
		for _, l := range []*core.ImportList{&follow, &top} {
			if err := repo.Create(ctx, l); err != nil {
				t.Fatal(err)
			}
		}
		got, err := repo.Get(ctx, follow.ID)
		if err != nil || !reflect.DeepEqual(got, follow) {
			t.Fatalf("Get() = %+v, %v, want = %+v", got, err, follow)
		}
		lists := func(q core.ImportListQuery) []string {
			list, err := repo.List(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, l := range list {
				out = append(out, l.Name)
			}
			return out
		}
		yes, no := true, false
		for name, tt := range map[string]struct {
			q    core.ImportListQuery
			want []string
		}{
			"all":     {core.ImportListQuery{}, []string{"Nolan", "Popular"}},
			"follows": {core.ImportListQuery{Follows: &yes}, []string{"Nolan"}},
			"lists":   {core.ImportListQuery{Follows: &no}, []string{"Popular"}},
			"enabled": {core.ImportListQuery{Enabled: true}, []string{"Nolan"}},
			"subject": {core.ImportListQuery{Subject: follow.Subject}, []string{"Nolan"}},
		} {
			if got := lists(tt.q); !slices.Equal(got, tt.want) {
				t.Errorf("List(%s) = %q, want = %q", name, got, tt.want)
			}
		}
		follow.Subject, follow.LastError = core.NilID, "plugin unavailable"
		if err := repo.Update(ctx, &follow); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.Get(ctx, follow.ID); !reflect.DeepEqual(got, follow) {
			t.Errorf("Get(updated) = %+v, want = %+v", got, follow)
		}
		if err := repo.Delete(ctx, top.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.Libraries().Delete(ctx, lib.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Get(ctx, follow.ID); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get(after deleting the library) = %v, want = ErrNotFound", err)
		}
	})
}

func TestMetadataCandidates(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		repo := s.MetadataCandidates()
		lib := newLibrary(t, s, "/review")
		it := newItem(lib, core.KindMovie, "Work")
		upsert(t, s, it)
		first := []core.MetadataCandidate{
			{Field: core.FieldName, Value: "Title B", Sources: []string{"javbus"}, Reason: core.ReasonConflict},
			{Field: core.FieldCast, Value: "Aoi", Matches: []core.ID{core.NewID(), core.NewID()}, Reason: core.ReasonAmbiguous},
		}
		if err := repo.ReplacePending(ctx, it.ID, first); err != nil {
			t.Fatal(err)
		}
		page, err := repo.List(ctx, core.CandidateQuery{ItemID: it.ID})
		if err != nil || page.Total != 2 {
			t.Fatalf("List() = %+v, %v", page, err)
		}
		got, err := repo.Get(ctx, first[1].ID)
		if err != nil || !slices.Equal(got.Matches, first[1].Matches) || got.Status != core.CandidatePending {
			t.Errorf("Get() = %+v, %v", got, err)
		}
		if err := repo.SetStatus(ctx, first[0].ID, core.CandidateRejected); err != nil {
			t.Fatal(err)
		}
		second := []core.MetadataCandidate{{Field: core.FieldName, Value: "Title B"}, {Field: core.FieldName, Value: "Title C"}}
		if err := repo.ReplacePending(ctx, it.ID, second); err != nil {
			t.Fatal(err)
		}
		pending, err := repo.List(ctx, core.CandidateQuery{Status: core.CandidatePending})
		if err != nil || pending.Total != 1 || pending.Items[0].Value != "Title C" {
			t.Errorf("List(pending) = %+v, %v, want = Title C alone", pending.Items, err)
		}
		if err := repo.SetStatus(ctx, first[0].ID, "done"); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("SetStatus(unknown) = %v, want = ErrInvalid", err)
		}
	})
}

func TestMediaSourceVariant(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		lib := newLibrary(t, s, "/variants")
		it := newItem(lib, core.KindMovie, "Work")
		upsert(t, s, it)
		src := core.MediaSource{
			ID: core.NewID(), Path: "/variants/SSIS-001-C.mp4",
			Variant: core.Variant{Edition: "Director's Cut", HardSubLanguage: "zh-Hans", Uncensored: core.UncensoredLeak},
		}
		if err := s.MediaSources().Replace(ctx, it.ID, []core.MediaSource{src}); err != nil {
			t.Fatal(err)
		}
		list, err := s.MediaSources().ListForItem(ctx, it.ID)
		if err != nil || len(list) != 1 || list[0].Variant != src.Variant {
			t.Errorf("ListForItem() = %+v, %v, want variant %+v", list, err, src.Variant)
		}
	})
}

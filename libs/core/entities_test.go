package core

import (
	"errors"
	"slices"
	"testing"
)

func TestEntitiesValidate(t *testing.T) {
	id := NewID()
	list := func(f func(*ImportList)) *ImportList {
		l := &ImportList{ID: id, Kind: KindMovie, Name: "Nolan", Plugin: "scraper-tmdb", List: "person", LibraryID: id, QualityProfileID: id, Monitor: ListMonitorNone}
		f(l)
		return l
	}
	tests := []struct {
		name string
		v    interface{ Validate() error }
		ok   bool
	}{
		{"studio", &Studio{ID: id, Kind: StudioGeneric, Name: "A24"}, true},
		{"studio without a name", &Studio{ID: id, Kind: StudioGeneric}, false},
		{"studio of unknown kind", &Studio{ID: id, Kind: "brand", Name: "A24"}, false},
		{"studio with an empty alias", &Studio{ID: id, Kind: StudioMaker, Name: "S1", Aliases: []string{" "}}, false},
		{"studio query past a page", &StudioQuery{Limit: MaxPageSize + 1}, false},
		{"genre", &Genre{Key: "tmdb:878", Names: map[string]string{"en": "Science Fiction"}}, true},
		{"genre without a namespace", &Genre{Key: "878", Names: map[string]string{"en": "Science Fiction"}}, false},
		{"genre without names", &Genre{Key: "tmdb:878"}, false},
		{"import list", list(func(*ImportList) {}), true},
		{"wanting import list", list(func(l *ImportList) { l.Monitor = ListMonitorWanted }), true},
		{"import list without a profile", list(func(l *ImportList) { l.QualityProfileID = NilID }), false},
		{"import list of JAV", list(func(l *ImportList) { l.Kind = KindJAV }), true},
		{"import list of episodes", list(func(l *ImportList) { l.Kind = KindEpisode }), false},
		{"import list without a source", list(func(l *ImportList) { l.List = "" }), false},
		{"import list without a library", list(func(l *ImportList) { l.LibraryID = NilID }), false},
		{"candidate", &MetadataCandidate{ID: id, ItemID: id, Field: FieldName, Value: "x", Status: CandidatePending}, true},
		{"candidate of unknown field", &MetadataCandidate{ID: id, ItemID: id, Field: "plot", Value: "x", Status: CandidatePending}, false},
		{"candidate of unknown status", &MetadataCandidate{ID: id, ItemID: id, Field: FieldName, Value: "x", Status: "done"}, false},
		{"candidate query of unknown status", &CandidateQuery{Status: "done"}, false},
		{"person of unknown gender", &Person{ID: id, Name: "x", Gender: "other"}, false},
		{"person with an empty alias", &Person{ID: id, Name: "x", Aliases: []PersonAlias{{}}}, false},
		{"media source of unknown uncensoring", &MediaSource{ID: id, ItemID: id, Path: "/a", Variant: Variant{Uncensored: "ai"}}, false},
		{"blocked title by another provider", &BlockedTitle{TitleKey: TitleKey{Kind: KindMovie, Provider: ProviderIMDb, ExternalID: "tt0133093"}}, true},
		{"blocked JAV work", &BlockedTitle{TitleKey: JAVTitle("SSIS-001")}, true},
		{"blocked JAV work by TMDB ID", &BlockedTitle{TitleKey: TitleKey{Kind: KindJAV, Provider: ProviderTMDB, ExternalID: "1"}}, false},
		{"blocked movie by code", &BlockedTitle{TitleKey: TitleKey{Kind: KindMovie, Provider: ProviderCode, ExternalID: "SSIS-001"}}, false},
		{"blocked title of an invalid TMDB ID", &BlockedTitle{TitleKey: TitleKey{Kind: KindMovie, Provider: ProviderTMDB, ExternalID: "x"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.v.Validate()
			if (err == nil) != tt.ok || err != nil && !errors.Is(err, ErrInvalid) {
				t.Errorf("Validate() = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

func TestGenreNameIn(t *testing.T) {
	g := Genre{Key: "jav:x", Names: map[string]string{"ja": "中出し", "zh": "中出", "zh-Hant": "中齣", "en": "Creampie"}}
	for lang, want := range map[string]string{"zh-Hant": "中齣", "zh-Hans": "中出", "ja-JP": "中出し", "fr": "Creampie"} {
		if got := g.NameIn(lang); got != want {
			t.Errorf("NameIn(%q) = %q, want = %q", lang, got, want)
		}
	}
	if got := (&Genre{Names: map[string]string{"ko": "b", "de": "a"}}).NameIn("fr"); got != "a" {
		t.Errorf("NameIn without English = %q, want = %q", got, "a")
	}
}

func TestStudioNames(t *testing.T) {
	s := Studio{Name: "S1 NO.1 STYLE", OriginalName: "エスワン", Aliases: []string{"s1 no.1 style", "S1"}}
	if got, want := s.Names(), []string{"S1 NO.1 STYLE", "エスワン", "S1"}; !slices.Equal(got, want) {
		t.Errorf("Names() = %q, want = %q", got, want)
	}
}

func TestPersonAddAlias(t *testing.T) {
	p := Person{Name: "Yua Mikami"}
	for _, a := range []PersonAlias{{Name: "三上悠亜", Language: "ja"}, {Name: "yua mikami"}, {Name: "三上悠亜"}, {Name: "鬼頭桃菜", Language: "ja"}} {
		p.AddAlias(a)
	}
	if got, want := p.Aliases, []PersonAlias{{"三上悠亜", "ja"}, {"鬼頭桃菜", "ja"}}; !slices.Equal(got, want) {
		t.Errorf("Aliases = %v, want = %v", got, want)
	}
}

func TestSingleWordName(t *testing.T) {
	for name, want := range map[string]bool{"Madonna": true, "Yua Mikami": false, "三上悠亜": false, "": false, "Ai・Uehara": false} {
		if got := SingleWordName(name); got != want {
			t.Errorf("SingleWordName(%q) = %v, want = %v", name, got, want)
		}
	}
}

func TestTitleKey(t *testing.T) {
	k := TmdbTitle(KindMovie, 603)
	if k.ExternalID != "603" || k.TmdbID() != 603 {
		t.Errorf("TmdbTitle = %+v, TmdbID() = %d, want = 603", k, k.TmdbID())
	}
	if got := (TitleKey{Provider: ProviderIMDb, ExternalID: "603"}).TmdbID(); got != 0 {
		t.Errorf("TmdbID() of an IMDb key = %d, want = 0", got)
	}
}

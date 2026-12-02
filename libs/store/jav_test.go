package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store"
)

func TestJAVWorks(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		jav := core.Library{Name: "JAV", Kind: core.LibraryJAV, Paths: []string{"/media/jav"}}
		if err := s.Libraries().Create(ctx, &jav); err != nil {
			t.Fatal(err)
		}
		movies := newLibrary(t, s, "/media/movies")
		work := newItem(jav, core.KindJAV, "SSIS-001")
		work.Code, work.CodeKey, work.JAVSystem = "SSIS-001", "SSIS-001", core.JAVSystemCensored
		work.ParentalRating = new(18) // ignored: adult libraries are always rated adult
		movie := newItem(movies, core.KindMovie, "Heat")
		movie.Adult = true // ignored: only collections take Adult from callers
		set := newItem(movies, core.KindCollection, "S1 Series")
		set.Adult = true
		upsert(t, s, work, movie, set)

		got, err := s.Items().GetByCode(ctx, jav.ID, "SSIS-001")
		if err != nil {
			t.Fatal(err)
		}
		if !got.Adult || got.ParentalRating == nil || *got.ParentalRating != core.AdultRating || got.Code != "SSIS-001" || got.JAVSystem != core.JAVSystemCensored {
			t.Errorf("GetByCode() = adult %v, rating %v, code %q, system %q, want = adult, %d, SSIS-001, censored", got.Adult, got.ParentalRating, got.Code, got.JAVSystem, core.AdultRating)
		}
		if _, err := s.Items().GetByCode(ctx, jav.ID, "SSIS-002"); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("GetByCode(unknown) = %v, want = ErrNotFound", err)
		}

		dup := newItem(jav, core.KindJAV, "SSIS-001 again")
		dup.Code, dup.CodeKey = "SSIS-001", "SSIS-001"
		if err := s.Items().Upsert(ctx, dup); !errors.Is(err, core.ErrConflict) {
			t.Errorf("Upsert(duplicate code key) = %v, want = ErrConflict", err)
		}

		hidden := core.ContentLimits{HideAdult: true}
		if got, want := query(t, s, core.ItemQuery{Limits: hidden, Kinds: []core.ItemKind{core.KindJAV, core.KindMovie, core.KindCollection}}), []string{"Heat"}; !slices.Equal(got, want) {
			t.Errorf("Query(HideAdult) = %v, want = %v", got, want)
		}
		if got := query(t, s, core.ItemQuery{CodeKey: "SSIS-001"}); len(got) != 1 {
			t.Errorf("Query(CodeKey) = %v, want = one work", got)
		}

		// A search for a code finds the work of that code, whatever its title.
		titled := newItem(jav, core.KindJAV, "A Title")
		titled.Code, titled.CodeKey = "ABP-123", "ABP-123"
		upsert(t, s, titled)
		if got, want := query(t, s, core.ItemQuery{Search: "abp-123", SearchCodeKey: "ABP-123"}), []string{"A Title"}; !slices.Equal(got, want) {
			t.Errorf("Query(search for a code) = %v, want = %v", got, want)
		}
		if got := query(t, s, core.ItemQuery{Search: "abp-123"}); len(got) != 0 {
			t.Errorf("Query(search without its code key) = %v, want = none", got)
		}
	})
}

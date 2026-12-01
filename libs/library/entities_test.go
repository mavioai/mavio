package library

import (
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
)

func TestResolveGenres(t *testing.T) {
	ctx := t.Context()
	db := newMemStore()
	if err := db.Genres().Merge(ctx,
		core.Genre{Key: "tmdb:28", Names: map[string]string{"en": "Action"}},
		core.Genre{Key: "tmdb:18", Names: map[string]string{"en": "Drama"}, Aliases: []string{"Dramatic"}},
	); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		item core.Item
		want []string
	}{
		{"by name and alias", core.Item{Genres: []string{"Action", "dramatic", "Unknown"}}, []string{"tmdb:28", "tmdb:18"}},
		{"keys kept", core.Item{Genres: []string{"Action"}, GenreKeys: []string{"tmdb:18"}}, []string{"tmdb:18"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := resolveGenres(ctx, db, &tt.item); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(tt.item.GenreKeys, tt.want) {
				t.Errorf("genre keys = %v, want = %v", tt.item.GenreKeys, tt.want)
			}
		})
	}
}

func TestResolveStudios(t *testing.T) {
	ctx := t.Context()
	db := newMemStore()
	twin := func(name string) core.Studio {
		s := core.Studio{ID: core.NewID(), Kind: core.StudioGeneric, Name: name}
		if err := db.Studios().Create(ctx, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	a, b := twin("Twin"), twin("Twin")
	results := []*metadata.Result{
		{Studios: []metadata.Studio{{StudioRef: core.StudioRef{Name: "Ignored"}}}},
		{Studios: []metadata.Studio{{
			StudioRef: core.StudioRef{Name: "HBO", Kind: core.StudioNetwork, ExternalIDs: map[core.Provider]string{"tmdb_company": "1"}},
			LogoURL:   "https://image.example/lucas.png",
		}}},
	}
	it := core.Item{Studios: []string{"HBO", "Twin", "HBO"}}
	candidates, err := resolveStudios(ctx, db, &it, results)
	if err != nil {
		t.Fatal(err)
	}
	if len(it.StudioIDs) != 2 || it.StudioIDs[1] != a.ID && it.StudioIDs[1] != b.ID {
		t.Fatalf("studio IDs = %v, want = HBO and a twin", it.StudioIDs)
	}
	lucas, err := db.Studios().Get(ctx, it.StudioIDs[0])
	if err != nil || lucas.Name != "HBO" || lucas.Kind != core.StudioNetwork || lucas.ExternalIDs["tmdb_company"] != "1" {
		t.Errorf("created studio = %+v, %v, want = the credit of the most trusted source", lucas, err)
	}
	if images, _ := db.Images().ListForOwner(ctx, lucas.ID); len(images) != 1 || images[0].Kind != core.ImageLogo {
		t.Errorf("images = %+v, want = the source's logo", images)
	}
	if len(candidates) != 1 || candidates[0].Value != "Twin" || len(candidates[0].Matches) != 2 || candidates[0].Reason != core.ReasonAmbiguous {
		t.Errorf("candidates = %+v, want = Twin, ambiguous between two studios", candidates)
	}

	// Refreshing again finds the same studio by its external ID.
	again := core.Item{Studios: []string{"HBO"}}
	if _, err := resolveStudios(ctx, db, &again, results); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(again.StudioIDs, it.StudioIDs[:1]) {
		t.Errorf("studio IDs = %v, want = %v", again.StudioIDs, it.StudioIDs[:1])
	}
}

// TestResolveStudiosOfSameName keeps a JAV work's maker and label of the
// same name as two studios, pairing names with credits in order.
func TestResolveStudiosOfSameName(t *testing.T) {
	ctx := t.Context()
	db := newMemStore()
	results := []*metadata.Result{{Studios: []metadata.Studio{
		{StudioRef: core.StudioRef{Name: "S1 NO.1 STYLE", Kind: core.StudioMaker, ExternalIDs: map[core.Provider]string{"dmm_maker": "3152"}}},
		{StudioRef: core.StudioRef{Name: "S1 NO.1 STYLE", Kind: core.StudioLabel, ExternalIDs: map[core.Provider]string{"dmm_label": "3474"}}},
	}}}
	it := core.Item{Studios: []string{"S1 NO.1 STYLE", "S1 NO.1 STYLE"}}
	if _, err := resolveStudios(ctx, db, &it, results); err != nil {
		t.Fatal(err)
	}
	if len(it.StudioIDs) != 2 {
		t.Fatalf("studio IDs = %v, want = the maker and the label", it.StudioIDs)
	}
	for i, want := range []core.StudioKind{core.StudioMaker, core.StudioLabel} {
		if s, err := db.Studios().Get(ctx, it.StudioIDs[i]); err != nil || s.Kind != want {
			t.Errorf("studio %d = %+v, %v, want = kind %s", i, s, err, want)
		}
	}

	// Editing the names keeps both studios.
	ids := slices.Clone(it.StudioIDs)
	if err := editStudios(ctx, db, &it, it.Studios, ids); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(it.StudioIDs, ids) {
		t.Errorf("edited studio IDs = %v, want = %v", it.StudioIDs, ids)
	}
}

func TestEditStudios(t *testing.T) {
	ctx := t.Context()
	db := newMemStore()
	kept := core.NewID()
	it := core.Item{Studios: []string{"Gone", "Kept", "New"}}
	if err := editStudios(ctx, db, &it, []string{"Gone", "kept"}, []core.ID{core.NewID(), kept}); err != nil {
		t.Fatal(err)
	}
	if len(it.StudioIDs) != 3 || it.StudioIDs[1] != kept {
		t.Fatalf("studio IDs = %v, want = three, the kept name keeping %v", it.StudioIDs, kept)
	}
	if s, err := db.Studios().Get(ctx, it.StudioIDs[2]); err != nil || s.Name != "New" {
		t.Errorf("new studio = %+v, %v, want = created by name", s, err)
	}
}

func TestCandidatesOf(t *testing.T) {
	c := core.MetadataCandidate{Field: core.FieldCast, Value: "A"}
	results := []*metadata.Result{{Candidates: []core.MetadataCandidate{c}}, {Candidates: []core.MetadataCandidate{c}}}
	got := candidatesOf(results, c, core.MetadataCandidate{Field: core.FieldStudios, Value: "A"})
	if len(got) != 2 {
		t.Errorf("candidates = %+v, want = each field's value once", got)
	}
}

func TestReplaceCreditsAmbiguousAndGender(t *testing.T) {
	ctx := t.Context()
	db := newMemStore()
	for range 2 {
		if err := db.People().Upsert(ctx, core.Person{ID: core.NewID(), Name: "Jane Doe"}); err != nil {
			t.Fatal(err)
		}
	}
	people := []metadata.Person{
		{Name: "Jane Doe", Kind: core.CreditActor},
		{Name: "Ann Lee", Kind: core.CreditActor, Gender: core.GenderFemale, Aliases: []core.PersonAlias{{Name: "李安妮", Language: "zh"}}},
	}
	candidates, err := replaceCredits(ctx, db, core.NewID(), people)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].Field != core.FieldCast || len(candidates[0].Matches) != 2 {
		t.Errorf("candidates = %+v, want = Jane Doe ambiguous", candidates)
	}
	ann, err := db.People().FindByName(ctx, "Ann Lee")
	if err != nil || ann.Gender != core.GenderFemale || len(ann.Aliases) != 1 {
		t.Errorf("person = %+v, %v, want = gender and alias", ann, err)
	}
}

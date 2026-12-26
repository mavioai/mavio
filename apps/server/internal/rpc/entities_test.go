package rpc

import (
	"slices"
	"testing"

	"connectrpc.com/connect/v2"
	"golang.org/x/text/language"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

func TestGenreLanguage(t *testing.T) {
	g := core.Genre{Key: "tmdb:878", Names: map[string]string{"en": "Science Fiction", "zh-Hans": "科幻", "zh-Hant": "科幻片"}}
	for _, tt := range []struct{ accept, want string }{
		{"zh-CN", "科幻"}, {"zh-TW", "科幻片"}, {"en-US", "Science Fiction"}, {"", "Science Fiction"}, {"ja", "Science Fiction"},
	} {
		tags, _, _ := language.ParseAcceptLanguage(tt.accept)
		if got := g.NameIn(genreLanguageOf(tags)); got != tt.want {
			t.Errorf("name for %q = %q, want = %q", tt.accept, got, tt.want)
		}
	}
}

func TestStudiosAndReview(t *testing.T) {
	admin := core.User{ID: core.NewID(), Kind: core.UserAdmin}
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: admin})
	db := openStore(t)
	lib := core.Library{ID: core.NewID(), Name: "Films", Kind: core.LibraryMovies, Paths: []string{t.TempDir()}}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	twins := make([]core.Studio, 2)
	for i := range twins {
		twins[i] = core.Studio{ID: core.NewID(), Kind: core.StudioGeneric, Name: "Twin"}
		if err := db.Studios().Create(ctx, &twins[i]); err != nil {
			t.Fatal(err)
		}
	}
	it := core.Item{
		ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Film", Path: "/f.mkv",
		Studios: []string{"Twin"}, StudioIDs: []core.ID{twins[0].ID},
	}
	if err := db.Items().Upsert(ctx, it); err != nil {
		t.Fatal(err)
	}
	cand := core.MetadataCandidate{Field: core.FieldStudios, Value: "Twin", Matches: []core.ID{twins[0].ID, twins[1].ID}, Reason: core.ReasonAmbiguous}
	if err := db.MetadataCandidates().ReplacePending(ctx, it.ID, []core.MetadataCandidate{cand}); err != nil {
		t.Fatal(err)
	}

	studios := NewStudioService(db)
	list, err := studios.ListStudios(ctx, libraryv1.ListStudiosRequest_builder{Search: new("twin")}.Build())
	if err != nil || list.GetTotal() != 2 {
		t.Fatalf("ListStudios() = %v, %v, want = both twins", list, err)
	}
	counts := map[string]int32{}
	for _, s := range list.GetStudios() {
		counts[s.GetId()] = s.GetItemCount()
	}
	if counts[twins[0].ID.String()] != 1 || counts[twins[1].ID.String()] != 0 {
		t.Errorf("item counts = %v, want = the film on the first twin", counts)
	}

	review := NewMetadataReviewService(db)
	pending, err := review.ListCandidates(ctx, libraryv1.ListCandidatesRequest_builder{
		Status: new(libraryv1.CandidateStatus_CANDIDATE_STATUS_PENDING),
	}.Build())
	if err != nil || len(pending.GetCandidates()) != 1 || pending.GetCandidates()[0].GetItemName() != "Film" {
		t.Fatalf("ListCandidates() = %v, %v, want = the twin of the film", pending, err)
	}
	c := pending.GetCandidates()[0]
	_, err = review.ReviewCandidate(ctx, libraryv1.ReviewCandidateRequest_builder{Id: new(c.GetId()), Accept: new(true)}.Build())
	wantCode(t, "accepting without a match", err, connect.CodeInvalidArgument)
	got, err := review.ReviewCandidate(ctx, libraryv1.ReviewCandidateRequest_builder{
		Id: new(c.GetId()), Accept: new(true), MatchId: new(twins[1].ID.String()),
	}.Build())
	if err != nil || got.GetCandidate().GetStatus() != libraryv1.CandidateStatus_CANDIDATE_STATUS_ACCEPTED {
		t.Fatalf("ReviewCandidate() = %v, %v, want = accepted", got, err)
	}
	film, err := db.Items().Get(ctx, it.ID)
	if err != nil || len(film.StudioIDs) != 1 || film.StudioIDs[0] != twins[1].ID || !slices.Contains(film.LockedFields, core.FieldStudios) {
		t.Errorf("film = studios %v locked %v, %v, want = the twin chosen, locked", film.StudioIDs, film.LockedFields, err)
	}

	merged, err := studios.MergeStudios(ctx, libraryv1.MergeStudiosRequest_builder{
		SourceId: new(twins[1].ID.String()), TargetId: new(twins[0].ID.String()),
	}.Build())
	if err != nil || merged.GetStudio().GetItemCount() != 1 {
		t.Errorf("MergeStudios() = %v, %v, want = the target with the film", merged, err)
	}
}

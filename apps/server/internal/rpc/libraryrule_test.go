package rpc

import (
	"net/http"
	"slices"
	"testing"

	"connectrpc.com/connect"

	"github.com/mavioai/mavio/apps/server/internal/requests"
	"github.com/mavioai/mavio/libs/core"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

// TestLibraryRuleService runs LibraryRuleService against a store: creating,
// listing with the presets, updating, reordering and deleting rules.
func TestLibraryRuleService(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	shows := core.Library{ID: core.NewID(), Name: "Shows", Kind: core.LibraryShows, Paths: []string{t.TempDir()}}
	movies := core.Library{ID: core.NewID(), Name: "Movies", Kind: core.LibraryMovies, Paths: []string{t.TempDir()}}
	for _, l := range []*core.Library{&shows, &movies} {
		if err := db.Libraries().Create(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	url := testHandlers(t, func(opts connect.HandlerOption) (string, http.Handler) {
		return acquisitionv1connect.NewLibraryRuleServiceHandler(NewLibraryRuleService(db, &requests.Service{Store: db}), opts)
	})
	admin := acquisitionv1connect.NewLibraryRuleServiceClient(http.DefaultClient, url, as("admin"))
	user := acquisitionv1connect.NewLibraryRuleServiceClient(http.DefaultClient, url, as("user"))
	series := libraryv1.ItemKind_ITEM_KIND_SERIES

	create := func(name string, lib core.ID, countries ...string) (*acquisitionv1.LibraryRule, error) {
		res, err := admin.CreateLibraryRule(ctx, acquisitionv1.CreateLibraryRuleRequest_builder{Rule: acquisitionv1.LibraryRule_builder{
			Name: new(name), Kind: new(series), Enabled: new(true), Countries: countries, Genres: []string{" tmdb:16 "},
			LibraryId: new(lib.String()),
		}.Build()}.Build())
		return res.GetRule(), err
	}
	names := func() []string {
		t.Helper()
		res, err := admin.ListLibraryRules(ctx, &acquisitionv1.ListLibraryRulesRequest{})
		if err != nil {
			t.Fatalf("ListLibraryRules: %v", err)
		}
		if len(res.GetPresets()) == 0 {
			t.Error("ListLibraryRules gave no presets")
		}
		var out []string
		for _, r := range res.GetRules() {
			out = append(out, r.GetName())
		}
		return out
	}

	_, err := user.ListLibraryRules(ctx, &acquisitionv1.ListLibraryRulesRequest{})
	wantCode(t, "ListLibraryRules as a user", err, connect.CodePermissionDenied)
	_, err = create("Wrong library", movies.ID)
	wantCode(t, "CreateLibraryRule into a movie library", err, connect.CodeInvalidArgument)

	cn, err := create("Chinese animation", shows.ID, "CN", "TW")
	if err != nil {
		t.Fatalf("CreateLibraryRule: %v", err)
	}
	if got := cn.GetGenres(); !slices.Equal(got, []string{"tmdb:16"}) {
		t.Errorf("genres = %q, want them trimmed", got)
	}
	jp, err := create("Japanese animation", shows.ID, "JP")
	if err != nil {
		t.Fatalf("CreateLibraryRule: %v", err)
	}
	if got, want := names(), []string{"Chinese animation", "Japanese animation"}; !slices.Equal(got, want) {
		t.Errorf("rules = %q, want = %q", got, want)
	}

	_, err = admin.ReorderLibraryRules(ctx, acquisitionv1.ReorderLibraryRulesRequest_builder{Kind: new(series), Ids: []string{jp.GetId()}}.Build())
	wantCode(t, "ReorderLibraryRules of part of the kind", err, connect.CodeInvalidArgument)
	if _, err := admin.ReorderLibraryRules(ctx, acquisitionv1.ReorderLibraryRulesRequest_builder{Kind: new(series), Ids: []string{jp.GetId(), cn.GetId()}}.Build()); err != nil {
		t.Fatalf("ReorderLibraryRules: %v", err)
	}
	if got, want := names(), []string{"Japanese animation", "Chinese animation"}; !slices.Equal(got, want) {
		t.Errorf("rules = %q, want = %q", got, want)
	}

	cn.SetName("国漫")
	cn.SetYearFrom(2000)
	res, err := admin.UpdateLibraryRule(ctx, acquisitionv1.UpdateLibraryRuleRequest_builder{Rule: cn}.Build())
	if err != nil {
		t.Fatalf("UpdateLibraryRule: %v", err)
	}
	if res.GetRule().GetName() != "国漫" || res.GetRule().GetYearFrom() != 2000 {
		t.Errorf("updated rule = %v", res.GetRule())
	}

	// A title no provider knows is not found.
	_, err = admin.MatchLibraryRule(ctx, acquisitionv1.MatchLibraryRuleRequest_builder{Kind: new(series), TmdbId: new(int32(1))}.Build())
	wantCode(t, "MatchLibraryRule of an unknown title", err, connect.CodeNotFound)

	if _, err := admin.DeleteLibraryRule(ctx, acquisitionv1.DeleteLibraryRuleRequest_builder{Id: new(jp.GetId())}.Build()); err != nil {
		t.Fatalf("DeleteLibraryRule: %v", err)
	}
	if got, want := names(), []string{"国漫"}; !slices.Equal(got, want) {
		t.Errorf("rules = %q, want = %q", got, want)
	}
}

package rpc

import (
	"net/http"
	"slices"
	"testing"

	"connectrpc.com/connect"

	"github.com/mavioai/mavio/libs/core"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
)

// TestListItemsOfPersonAndStudioWithAdult lists a person's and a Studio's
// works across libraries with their adult works for a user who may see
// them, and without for one who may not; searching across libraries
// leaves adult works out unless it is for a code or the user mixes them in.
func TestListItemsOfPersonAndStudioWithAdult(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	movies := core.Library{ID: core.NewID(), Name: "Movies", Kind: core.LibraryMovies, Paths: []string{t.TempDir()}}
	jav := core.Library{ID: core.NewID(), Name: "JAV", Kind: core.LibraryJAV, Paths: []string{t.TempDir()}}
	studio := core.Studio{ID: core.NewID(), Name: "S1", Kind: core.StudioMaker}
	if err := db.Studios().Create(ctx, &studio); err != nil {
		t.Fatal(err)
	}
	person := core.Person{ID: core.NewID(), Name: "Aoi"}
	if err := db.People().Upsert(ctx, person); err != nil {
		t.Fatal(err)
	}
	for _, lib := range []*core.Library{&movies, &jav} {
		if err := db.Libraries().Create(ctx, lib); err != nil {
			t.Fatal(err)
		}
		kind := map[bool]core.ItemKind{true: core.KindJAV, false: core.KindMovie}[lib.Kind == core.LibraryJAV]
		it := core.Item{
			ID: core.NewID(), LibraryID: lib.ID, Kind: kind, Name: lib.Name + " work", Path: lib.Paths[0] + "/work.mkv",
			Adult: lib.Kind.Adult(), Studios: []string{studio.Name}, StudioIDs: []core.ID{studio.ID},
		}
		if it.Kind == core.KindJAV {
			it.Code, it.CodeKey, it.JAVSystem = "SSIS-001", "SSIS-001", core.JAVSystemCensored
		}
		if err := db.Items().Upsert(ctx, it); err != nil {
			t.Fatal(err)
		}
		if err := db.People().ReplaceCredits(ctx, it.ID, []core.Credit{{ItemID: it.ID, PersonID: person.ID, Kind: core.CreditActor}}); err != nil {
			t.Fatal(err)
		}
	}
	url := testHandlers(t, func(opts connect.HandlerOption) (string, http.Handler) {
		return libraryv1connect.NewItemServiceHandler(NewItemService(db), opts)
	})
	kinds := []libraryv1.ItemKind{libraryv1.ItemKind_ITEM_KIND_MOVIE, libraryv1.ItemKind_ITEM_KIND_JAV}
	for _, tc := range []struct {
		role, query string
		req         *libraryv1.ListItemsRequest
		want        []string
	}{
		{"admin", "person", libraryv1.ListItemsRequest_builder{PersonId: new(person.ID.String()), Kinds: kinds}.Build(), []string{"JAV work", "Movies work"}},
		{"admin", "studio", libraryv1.ListItemsRequest_builder{StudioIds: []string{studio.ID.String()}, Kinds: kinds}.Build(), []string{"JAV work", "Movies work"}},
		{"admin", "search", libraryv1.ListItemsRequest_builder{Search: new("work"), Kinds: kinds}.Build(), []string{"Movies work"}},
		{"admin", "code", libraryv1.ListItemsRequest_builder{Search: new("ssis001"), Kinds: kinds}.Build(), []string{"JAV work"}},
		{"mixed", "search", libraryv1.ListItemsRequest_builder{Search: new("work"), Kinds: kinds}.Build(), []string{"JAV work", "Movies work"}},
		{"user", "code", libraryv1.ListItemsRequest_builder{Search: new("SSIS-001"), Kinds: kinds}.Build(), nil},
		{"user", "person", libraryv1.ListItemsRequest_builder{PersonId: new(person.ID.String()), Kinds: kinds}.Build(), []string{"Movies work"}},
		{"user", "studio", libraryv1.ListItemsRequest_builder{StudioIds: []string{studio.ID.String()}, Kinds: kinds}.Build(), []string{"Movies work"}},
	} {
		c := libraryv1connect.NewItemServiceClient(http.DefaultClient, url, as(tc.role))
		res, err := c.ListItems(ctx, tc.req)
		if err != nil {
			t.Fatalf("ListItems by %s as %s: %v", tc.query, tc.role, err)
		}
		var got []string
		for _, it := range res.GetItems() {
			got = append(got, it.GetName())
		}
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("ListItems by %s as %s = %v, want = %v", tc.query, tc.role, got, tc.want)
		}
	}
}

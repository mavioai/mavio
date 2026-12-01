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

// TestGetItemStudioKinds gives a JAV work's maker and label of the same
// name their kinds, in the order of its studios.
func TestGetItemStudioKinds(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	lib := core.Library{ID: core.NewID(), Name: "JAV", Kind: core.LibraryJAV, Paths: []string{t.TempDir()}}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	maker := core.Studio{ID: core.NewID(), Name: "S1 NO.1 STYLE", Kind: core.StudioMaker}
	label := core.Studio{ID: core.NewID(), Name: "S1 NO.1 STYLE", Kind: core.StudioLabel}
	for _, st := range []*core.Studio{&maker, &label} {
		if err := db.Studios().Create(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	work := core.Item{
		ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindJAV, Name: "SSIS-001", Path: lib.Paths[0] + "/SSIS-001.mp4",
		Adult: true, Code: "SSIS-001", CodeKey: "SSIS-001", JAVSystem: core.JAVSystemCensored,
		Studios: []string{maker.Name, label.Name}, StudioIDs: []core.ID{maker.ID, label.ID},
	}
	if err := db.Items().Upsert(ctx, work); err != nil {
		t.Fatal(err)
	}
	url := testHandlers(t, func(opts connect.HandlerOption) (string, http.Handler) {
		return libraryv1connect.NewItemServiceHandler(NewItemService(db), opts)
	})
	c := libraryv1connect.NewItemServiceClient(http.DefaultClient, url, as("admin"))
	res, err := c.GetItem(ctx, libraryv1.GetItemRequest_builder{Id: new(work.ID.String())}.Build())
	if err != nil {
		t.Fatal(err)
	}
	want := []libraryv1.StudioKind{libraryv1.StudioKind_STUDIO_KIND_MAKER, libraryv1.StudioKind_STUDIO_KIND_LABEL}
	if got := res.GetItem().GetStudioKinds(); !slices.Equal(got, want) {
		t.Errorf("studio kinds = %v, want = %v", got, want)
	}
}

package rpc

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/libs/core"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
)

// TestListItemsSortsInCallersLanguage sorts items by name as the caller
// reads them: a client in Chinese by their Chinese names, in pinyin.
func TestListItemsSortsInCallersLanguage(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	lib := core.Library{ID: core.NewID(), Name: "Movies", Kind: core.LibraryMovies, Paths: []string{t.TempDir()}}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	// By pinyin: qian yu qian xun, up, yi xing; Up has no Chinese name.
	for name, zh := range map[string]string{"Alien": "异形", "Spirited Away": "千与千寻", "Up": ""} {
		it := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: name, Path: lib.Paths[0] + "/" + name + ".mkv"}
		if err := db.Items().Upsert(ctx, it); err != nil {
			t.Fatal(err)
		}
		if zh != "" {
			if err := db.Localizations().Put(ctx, &core.ItemLocalization{ItemID: it.ID, Language: "zh", Name: zh, FetchedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
	}
	url := testHandlers(t, func(s *connect.Server) {
		libraryv1connect.RegisterItemServiceHandler(s, NewItemService(db))
	})
	byName := []*libraryv1.SortSpec{libraryv1.SortSpec_builder{Field: new(libraryv1.SortField_SORT_FIELD_NAME)}.Build()}
	for _, tc := range []struct {
		name string
		opts []connect.ClientInterceptor
		want []string
	}{
		{"in English", []connect.ClientInterceptor{as("admin")}, []string{"Alien", "Spirited Away", "Up"}},
		{"in Chinese", []connect.ClientInterceptor{as("admin"), inChinese()}, []string{"千与千寻", "Up", "异形"}},
	} {
		c := libraryv1connect.NewItemServiceClient(rpcClient(http.DefaultClient, url, tc.opts...))
		res, err := c.ListItems(ctx, libraryv1.ListItemsRequest_builder{LibraryIds: []string{lib.ID.String()}, Sort: byName}.Build())
		if err != nil {
			t.Fatalf("ListItems %s: %v", tc.name, err)
		}
		var got []string
		for _, it := range res.GetItems() {
			got = append(got, it.GetName())
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("ListItems %s by name = %v, want = %v", tc.name, got, tc.want)
		}
	}
}

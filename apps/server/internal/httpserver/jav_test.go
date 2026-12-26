package httpserver_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/apps/server/internal/httpserver"
	"github.com/mavioai/mavio/libs/core"
	javv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1/javv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
)

func TestJAVSwitch(t *testing.T) {
	ctx := t.Context()
	var available atomic.Bool
	h, s := newHandler(t, nil, func(o *httpserver.Options) { o.JAVAvailable = available.Load })
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	token := signUp(t, srv.URL)
	libraries := libraryv1connect.NewLibraryServiceClient(rpcClient(http.DefaultClient, srv.URL, withToken(token)))
	jav := javv1connect.NewJAVServiceClient(rpcClient(http.DefaultClient, srv.URL, withToken(token)))
	spec := func(kind libraryv1.LibraryKind) *libraryv1.LibrarySpec {
		return libraryv1.LibrarySpec_builder{Name: new("JAV"), Kind: &kind, Paths: []string{t.TempDir()}}.Build()
	}
	state := func() (bool, bool) {
		resp, err := jav.GetState(ctx, &javv1.GetStateRequest{})
		if err != nil {
			t.Fatalf("GetState: %v", err)
		}
		return resp.GetAvailable(), resp.GetAllowed()
	}
	listed := func() int {
		resp, err := libraries.ListLibraries(ctx, &libraryv1.ListLibrariesRequest{})
		if err != nil {
			t.Fatalf("ListLibraries: %v", err)
		}
		n := 0
		for _, l := range resp.GetLibraries() {
			if l.GetKind() == libraryv1.LibraryKind_LIBRARY_KIND_JAV {
				n++
			}
		}
		return n
	}

	if got, allowed := state(); got || !allowed {
		t.Errorf("GetState without a plugin = %v, %v, want = false, true", got, allowed)
	}
	_, err := libraries.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{Spec: spec(libraryv1.LibraryKind_LIBRARY_KIND_JAV)}.Build())
	wantCode(t, "CreateLibrary without a plugin", err, connect.CodeFailedPrecondition)

	available.Store(true)
	created, err := libraries.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{Spec: spec(libraryv1.LibraryKind_LIBRARY_KIND_JAV)}.Build())
	if err != nil {
		t.Fatalf("CreateLibrary: %v", err)
	}
	if got, _ := state(); !got {
		t.Error("GetState with a plugin: available = false, want = true")
	}
	if got := listed(); got != 1 {
		t.Errorf("JAV libraries listed = %d, want = 1", got)
	}
	lib := created.GetLibrary().GetId()
	work := core.Item{
		ID: core.NewID(), LibraryID: core.MustParseID(lib), Kind: core.KindJAV, Name: "SSIS-001",
		Code: "SSIS-001", CodeKey: "SSIS-001", JAVSystem: core.JAVSystemCensored,
	}
	if err := s.Items().Upsert(ctx, work); err != nil {
		t.Fatal(err)
	}
	items := libraryv1connect.NewItemServiceClient(rpcClient(http.DefaultClient, srv.URL, withToken(token)))
	for _, tt := range []struct {
		name      string
		code      string
		libraries []string
		want      int
	}{
		{"written another way", "ssis001", []string{lib}, 1},
		{"another code", "SSIS-002", []string{lib}, 0},
		{"not a code", "hello", []string{lib}, 0},
		{"across libraries", "SSIS-001", nil, 0},
	} {
		resp, err := items.ListItems(ctx, libraryv1.ListItemsRequest_builder{Code: &tt.code, LibraryIds: tt.libraries}.Build())
		if err != nil {
			t.Fatalf("ListItems %s: %v", tt.name, err)
		}
		if got := len(resp.GetItems()); got != tt.want {
			t.Errorf("ListItems %s: got = %d items, want = %d", tt.name, got, tt.want)
		}
	}
	_, err = libraries.UpdateLibrary(ctx, libraryv1.UpdateLibraryRequest_builder{
		Id: new(created.GetLibrary().GetId()), Spec: spec(libraryv1.LibraryKind_LIBRARY_KIND_MOVIES),
	}.Build())
	wantCode(t, "UpdateLibrary from JAV to movies", err, connect.CodeInvalidArgument)

	available.Store(false)
	if got := listed(); got != 0 {
		t.Errorf("JAV libraries listed without a plugin = %d, want = 0", got)
	}
	_, err = libraries.GetLibrary(ctx, libraryv1.GetLibraryRequest_builder{Id: new(created.GetLibrary().GetId())}.Build())
	wantCode(t, "GetLibrary without a plugin", err, connect.CodeNotFound)
}

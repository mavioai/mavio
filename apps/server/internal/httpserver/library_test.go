package httpserver_test

import (
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/durationpb"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1/userv1connect"
)

func TestLibraryService(t *testing.T) {
	ctx := t.Context()
	url := newServer(t)
	token := signUp(t, url)
	asAdmin := libraryv1connect.NewLibraryServiceClient(rpcClient(http.DefaultClient, url, withToken(token)))
	movies, shows := t.TempDir(), t.TempDir()
	spec := func(name string, kind libraryv1.LibraryKind, paths ...string) *libraryv1.LibrarySpec {
		return libraryv1.LibrarySpec_builder{Name: &name, Kind: &kind, Paths: paths}.Build()
	}
	create := func(s *libraryv1.LibrarySpec) (*libraryv1.Library, error) {
		resp, err := asAdmin.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{Spec: s}.Build())
		return resp.GetLibrary(), err
	}

	films, err := create(spec("Films", libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, movies))
	if err != nil {
		t.Fatalf("CreateLibrary: %v", err)
	}
	if films.GetName() != "Films" || len(films.GetPaths()) != 1 || films.GetKind() != libraryv1.LibraryKind_LIBRARY_KIND_MOVIES {
		t.Errorf("created = %v", films)
	}
	tv, err := create(spec("TV", libraryv1.LibraryKind_LIBRARY_KIND_SHOWS, shows))
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]*libraryv1.LibrarySpec{
		"relative path": spec("X", libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, "media/films"),
		"missing path":  spec("X", libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, filepath.Join(movies, "missing")),
		"no kind":       libraryv1.LibrarySpec_builder{Name: new("X"), Paths: []string{movies}}.Build(),
	} {
		_, err := create(s)
		wantCode(t, name, err, connect.CodeInvalidArgument)
	}
	_, err = create(spec("Again", libraryv1.LibraryKind_LIBRARY_KIND_MOVIES, movies))
	wantCode(t, "path of another library", err, connect.CodeAlreadyExists)

	// Creating queued a scan, so asking for one adds nothing.
	scan, err := asAdmin.ScanLibrary(ctx, libraryv1.ScanLibraryRequest_builder{Id: new(films.GetId())}.Build())
	if err != nil || scan.GetEnqueued() || scan.HasJobId() {
		t.Errorf("ScanLibrary with a scan pending = %v, %v", scan, err)
	}

	updated, err := asAdmin.UpdateLibrary(ctx, libraryv1.UpdateLibraryRequest_builder{
		Id: new(films.GetId()), Spec: libraryv1.LibrarySpec_builder{
			Name: new("Movies"), Kind: new(libraryv1.LibraryKind_LIBRARY_KIND_MOVIES), Paths: []string{movies},
			ScanInterval: durationpb.New(6 * time.Hour), PreferredLanguage: new("de"), MetadataCountry: new("DE"),
			DownloadLyrics: new(true), ProviderOrder: libraryv1.ProviderOrder_builder{
				Metadata: libraryv1.ProviderList_builder{PluginIds: []string{"tmdb", "omdb"}}.Build(),
				Images:   &libraryv1.ProviderList{},
			}.Build(),
		}.Build(),
	}.Build())
	order := updated.GetLibrary().GetProviderOrder()
	if err != nil || updated.GetLibrary().GetName() != "Movies" || updated.GetLibrary().GetScanInterval().AsDuration() != 6*time.Hour ||
		updated.GetLibrary().GetMetadataCountry() != "DE" || !updated.GetLibrary().GetDownloadLyrics() ||
		!slices.Equal(order.GetMetadata().GetPluginIds(), []string{"tmdb", "omdb"}) || !order.HasImages() || len(order.GetImages().GetPluginIds()) != 0 || order.HasLyrics() {
		t.Errorf("UpdateLibrary = %v, %v", updated, err)
	}
	if _, err := asAdmin.UpdateLibrary(ctx, libraryv1.UpdateLibraryRequest_builder{
		Id: new(films.GetId()), Spec: libraryv1.LibrarySpec_builder{
			Name: new("Movies"), Kind: new(libraryv1.LibraryKind_LIBRARY_KIND_MOVIES), Paths: []string{movies},
			ProviderOrder: libraryv1.ProviderOrder_builder{
				Lyrics: libraryv1.ProviderList_builder{PluginIds: []string{"a", "a"}}.Build(),
			}.Build(),
		}.Build(),
	}.Build()); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("UpdateLibrary naming a provider twice = %v, want InvalidArgument", err)
	}
	cloud := map[string]libraryv1.StorageClass{movies: libraryv1.StorageClass_STORAGE_CLASS_CLOUD}
	classed, err := asAdmin.UpdateLibrary(ctx, libraryv1.UpdateLibraryRequest_builder{
		Id: new(films.GetId()), Spec: libraryv1.LibrarySpec_builder{
			Name: new("Movies"), Kind: new(libraryv1.LibraryKind_LIBRARY_KIND_MOVIES), Paths: []string{movies}, StorageClasses: cloud,
		}.Build(),
	}.Build())
	if err != nil || !maps.Equal(classed.GetLibrary().GetStorageClasses(), cloud) || !maps.Equal(classed.GetLibrary().GetEffectiveStorageClasses(), cloud) {
		t.Errorf("UpdateLibrary with storage classes = %v, %v", classed, err)
	}
	if got, _ := asAdmin.GetLibrary(ctx, libraryv1.GetLibraryRequest_builder{Id: new(tv.GetId())}.Build()); len(got.GetLibrary().GetEffectiveStorageClasses()) != 1 {
		t.Errorf("effective storage classes of a library setting none = %v", got.GetLibrary().GetEffectiveStorageClasses())
	}
	if _, err := asAdmin.UpdateLibrary(ctx, libraryv1.UpdateLibraryRequest_builder{
		Id: new(films.GetId()), Spec: libraryv1.LibrarySpec_builder{
			Name: new("Movies"), Kind: new(libraryv1.LibraryKind_LIBRARY_KIND_MOVIES), Paths: []string{movies},
			StorageClasses: map[string]libraryv1.StorageClass{shows: libraryv1.StorageClass_STORAGE_CLASS_LOCAL},
		}.Build(),
	}.Build()); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("UpdateLibrary classing a path of another library = %v, want InvalidArgument", err)
	}

	// A user limited to the TV library sees it, without paths.
	users := userv1connect.NewUserServiceClient(rpcClient(http.DefaultClient, url, withToken(token)))
	if _, err := users.CreateUser(ctx, userv1.CreateUserRequest_builder{
		Name: new("kid"), Password: new("pw"), Policy: userv1.UserPolicy_builder{LibraryIds: []string{tv.GetId()}}.Build(),
	}.Build()); err != nil {
		t.Fatal(err)
	}
	asKid := libraryv1connect.NewLibraryServiceClient(rpcClient(http.DefaultClient, url, withToken(login(t, url, "kid", "pw", "tablet"))))
	list, err := asKid.ListLibraries(ctx, &libraryv1.ListLibrariesRequest{})
	if err != nil || len(list.GetLibraries()) != 1 || list.GetLibraries()[0].GetName() != "TV" || len(list.GetLibraries()[0].GetPaths()) != 0 {
		t.Errorf("ListLibraries as kid = %v, %v", list, err)
	}
	_, err = asKid.GetLibrary(ctx, libraryv1.GetLibraryRequest_builder{Id: new(films.GetId())}.Build())
	wantCode(t, "GetLibrary of a forbidden library", err, connect.CodeNotFound)
	_, err = asKid.ScanLibrary(ctx, libraryv1.ScanLibraryRequest_builder{Id: new(tv.GetId())}.Build())
	wantCode(t, "ScanLibrary as kid", err, connect.CodePermissionDenied)

	if _, err := asAdmin.DeleteLibrary(ctx, libraryv1.DeleteLibraryRequest_builder{Id: new(films.GetId())}.Build()); err != nil {
		t.Fatalf("DeleteLibrary: %v", err)
	}
	_, err = asAdmin.GetLibrary(ctx, libraryv1.GetLibraryRequest_builder{Id: new(films.GetId())}.Build())
	wantCode(t, "GetLibrary after delete", err, connect.CodeNotFound)
}

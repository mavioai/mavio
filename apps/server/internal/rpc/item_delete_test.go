package rpc

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

func TestDeleteItem(t *testing.T) {
	rootOS := t.TempDir()
	root := filepath.ToSlash(rootOS)

	adminCtx := auth.WithPrincipal(t.Context(), auth.Principal{User: core.User{ID: core.NewID(), Kind: core.UserAdmin}})
	memberCtx := auth.WithPrincipal(t.Context(), auth.Principal{User: core.User{ID: core.NewID(), Kind: core.UserMember}})

	db := openStore(t)
	lib := core.Library{ID: core.NewID(), Name: "Movies", Kind: core.LibraryMovies, Paths: []string{root}}
	if err := db.Libraries().Create(adminCtx, &lib); err != nil {
		t.Fatal(err)
	}

	writeFile := func(rel string, data string) string {
		full := filepath.Join(rootOS, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(full)
	}

	// 1. Dedicated folder movie (should purge whole folder, leaving sibling untouched).
	movieFile := writeFile("Film (2020)/Film.mkv", "video-bytes")
	movieSub := writeFile("Film (2020)/Film.ja.srt", "1\n00:00:01,000 --> 00:00:02,000\nhi\n")
	writeFile("Film (2020)/Film.nfo", "<movie/>")
	siblingFile := writeFile("Other (2021)/Other.mkv", "other-bytes")

	movie := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Film", Path: movieFile}
	sibling := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Other", Path: siblingFile}
	if err := db.Items().Upsert(adminCtx, movie, sibling); err != nil {
		t.Fatal(err)
	}
	if err := db.MediaSources().Replace(adminCtx, movie.ID, []core.MediaSource{{
		ID: core.NewID(), ItemID: movie.ID, Path: movieFile, Size: 11,
		Streams: []core.MediaStream{{Index: 1, Kind: core.StreamSubtitle, ExternalPath: movieSub}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := db.MediaSources().Replace(adminCtx, sibling.ID, []core.MediaSource{{
		ID: core.NewID(), ItemID: sibling.ID, Path: siblingFile, Size: 11,
	}}); err != nil {
		t.Fatal(err)
	}

	// 2. Shared flat folder movies (should delete only flat1's files, NOT root or flat2).
	flat1File := writeFile("Flat1.mkv", "flat1")
	flat1Sub := writeFile("Flat1.srt", "sub1")
	flat2File := writeFile("Flat2.mkv", "flat2")
	flat1 := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Flat1", Path: flat1File}
	flat2 := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Flat2", Path: flat2File}
	if err := db.Items().Upsert(adminCtx, flat1, flat2); err != nil {
		t.Fatal(err)
	}
	if err := db.MediaSources().Replace(adminCtx, flat1.ID, []core.MediaSource{{
		ID: core.NewID(), ItemID: flat1.ID, Path: flat1File, Size: 5,
		Streams: []core.MediaStream{{Index: 1, Kind: core.StreamSubtitle, ExternalPath: flat1Sub}},
	}}); err != nil {
		t.Fatal(err)
	}

	svc := NewItemService(db)

	// Non-admin is rejected.
	mid := movie.ID.String()
	if _, err := svc.GetItemDeletePreview(memberCtx, libraryv1.GetItemDeletePreviewRequest_builder{ItemId: &mid}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("member preview: got = %v, want = PermissionDenied", err)
	}
	if _, err := svc.DeleteItem(memberCtx, libraryv1.DeleteItemRequest_builder{ItemId: &mid}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("member delete: got = %v, want = PermissionDenied", err)
	}

	// Preview + delete dedicated folder movie.
	prev, err := svc.GetItemDeletePreview(adminCtx, libraryv1.GetItemDeletePreviewRequest_builder{ItemId: &mid}.Build())
	if err != nil {
		t.Fatalf("preview movie: %v", err)
	}
	if !prev.GetRemovesFolder() {
		t.Errorf("preview removes_folder: got = false, want = true")
	}
	if prev.GetFileCount() != 2 || prev.GetTotalSize() != 11 {
		t.Errorf("preview counts: got files=%d size=%d, want files=2 size=11", prev.GetFileCount(), prev.GetTotalSize())
	}
	res, err := svc.DeleteItem(adminCtx, libraryv1.DeleteItemRequest_builder{ItemId: &mid}.Build())
	if err != nil {
		t.Fatalf("delete movie: %v", err)
	}
	if res.GetDeletedFolders() != 1 {
		t.Errorf("deleted_folders: got = %d, want = 1", res.GetDeletedFolders())
	}
	if _, err := os.Stat(filepath.Join(rootOS, "Film (2020)")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Film (2020) still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootOS, "Other (2021)/Other.mkv")); err != nil {
		t.Errorf("sibling file missing after delete: %v", err)
	}
	if _, err := db.Items().Get(adminCtx, movie.ID); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("deleted movie still in DB: %v", err)
	}

	// Preview + delete flat folder movie: must NOT delete library root or Flat2.
	f1id := flat1.ID.String()
	prevFlat, err := svc.GetItemDeletePreview(adminCtx, libraryv1.GetItemDeletePreviewRequest_builder{ItemId: &f1id}.Build())
	if err != nil {
		t.Fatalf("preview flat1: %v", err)
	}
	if prevFlat.GetRemovesFolder() {
		t.Errorf("flat1 removes_folder: got = true, want = false")
	}
	resFlat, err := svc.DeleteItem(adminCtx, libraryv1.DeleteItemRequest_builder{ItemId: &f1id}.Build())
	if err != nil {
		t.Fatalf("delete flat1: %v", err)
	}
	if resFlat.GetDeletedFolders() != 0 || resFlat.GetDeletedFiles() != 2 {
		t.Errorf("flat1 deleted: got folders=%d files=%d, want 0, 2", resFlat.GetDeletedFolders(), resFlat.GetDeletedFiles())
	}
	if _, err := os.Stat(filepath.Join(rootOS, "Flat1.mkv")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Flat1.mkv still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootOS, "Flat1.srt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Flat1.srt still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootOS, "Flat2.mkv")); err != nil {
		t.Errorf("Flat2.mkv missing after deleting Flat1: %v", err)
	}
}

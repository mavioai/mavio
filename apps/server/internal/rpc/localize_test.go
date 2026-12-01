package rpc

import (
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// TestLocalizerAppliesToEveryCopy localizes an item listed twice, as in a
// playlist, in both places.
func TestLocalizerAppliesToEveryCopy(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	lib := core.Library{ID: core.NewID(), Name: "Movies", Kind: core.LibraryMovies, Paths: []string{t.TempDir()}}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	it := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Spirited Away", Path: lib.Paths[0] + "/Spirited Away.mkv"}
	if err := db.Items().Upsert(ctx, it); err != nil {
		t.Fatal(err)
	}
	if err := db.Localizations().Put(ctx, &core.ItemLocalization{ItemID: it.ID, Language: "zh", Name: "千与千寻", FetchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	settings, err := db.Settings().Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	l := &localizer{store: db, language: "zh", settings: settings.Metadata, libs: map[core.ID]*core.Library{}}
	first, second := it, it
	if err := l.apply(ctx, []*core.Item{&first, &second}, newAncestry(db)); err != nil {
		t.Fatal(err)
	}
	for i, got := range []string{first.Name, second.Name} {
		if got != "千与千寻" {
			t.Errorf("copy %d: Name got = %q, want = 千与千寻", i, got)
		}
	}
}

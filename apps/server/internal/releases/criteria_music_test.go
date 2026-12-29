package releases

import (
	"context"
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

type musicStubItems struct {
	core.ItemRepository
	items map[core.ID]core.Item
}

func (m musicStubItems) Get(_ context.Context, id core.ID) (core.Item, error) {
	it, ok := m.items[id]
	if !ok {
		return core.Item{}, core.ErrNotFound
	}
	return it, nil
}

func TestSearcherCriteriaSupportsMusicAlbumAndTrack(t *testing.T) {
	albumID := core.NewID()
	trackID := core.NewID()
	s := &Searcher{
		Items: musicStubItems{
			items: map[core.ID]core.Item{
				albumID: {
					ID:           albumID,
					Kind:         core.KindMusicAlbum,
					Name:         "Fantasy",
					AlbumArtists: []string{"Jay Chou"},
				},
				trackID: {
					ID:      trackID,
					Kind:    core.KindTrack,
					Name:    "Simple Love",
					Album:   "Fantasy",
					Artists: []string{"Jay Chou"},
				},
			},
		},
	}

	cAlbum, err := s.criteria(t.Context(), Search{ItemID: albumID})
	if err != nil {
		t.Fatalf("criteria(album): %v", err)
	}
	if cAlbum.text == nil || cAlbum.text.Query != "Jay Chou Fantasy" {
		t.Fatalf("album criteria query = %+v, want 'Jay Chou Fantasy'", cAlbum.text)
	}
	if !slices.Equal(cAlbum.categories, []int32{3000, 3040, 3010}) {
		t.Fatalf("album categories = %v, want [3000 3040 3010]", cAlbum.categories)
	}

	cTrack, err := s.criteria(t.Context(), Search{ItemID: trackID})
	if err != nil {
		t.Fatalf("criteria(track): %v", err)
	}
	if cTrack.text == nil || cTrack.text.Query != "Jay Chou Simple Love" {
		t.Fatalf("track criteria query = %+v, want 'Jay Chou Simple Love'", cTrack.text)
	}
}

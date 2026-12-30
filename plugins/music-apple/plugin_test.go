package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestAppleMusicHomeAndCatalogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/us/music/most-played/25/albums.json":
			_, _ = w.Write([]byte(`{"feed":{"results":[{"id":"123","name":"Midnight","artistName":"Taylor Swift","releaseDate":"2024-01-01","artworkUrl100":"https://img/100x100bb.jpg"}]}}`))
		case "/api/v2/us/music/most-played/25/songs.json":
			_, _ = w.Write([]byte(`{"feed":{"results":[{"id":"456","name":"Anti-Hero","artistName":"Taylor Swift","releaseDate":"2024-01-01","artworkUrl100":"https://img/100x100bb.jpg"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.appleBase = srv.URL
	p.itunesBase = srv.URL

	cats, err := p.ListCatalogs(t.Context(), &pluginv1.ListCatalogsRequest{})
	if err != nil || len(cats.GetCatalogs()) != 2 {
		t.Fatalf("ListCatalogs: got = %d (%v), want = 2", len(cats.GetCatalogs()), err)
	}

	home, err := p.GetMusicHome(t.Context(), pluginv1.GetMusicHomeRequest_builder{Language: proto.String("zh-CN")}.Build())
	if err != nil {
		t.Fatalf("GetMusicHome: %v", err)
	}
	if len(home.GetSections()) != 3 {
		t.Fatalf("GetMusicHome sections: got = %d, want = 3", len(home.GetSections()))
	}
	if home.GetSections()[0].GetTitle() != "Apple Music 热门专辑" {
		t.Errorf("section[0] title = %q, want = Apple Music 热门专辑", home.GetSections()[0].GetTitle())
	}
	if home.GetSections()[1].GetTitle() != "Apple Music 热门单曲" {
		t.Errorf("section[1] title = %q, want = Apple Music 热门单曲", home.GetSections()[1].GetTitle())
	}
}

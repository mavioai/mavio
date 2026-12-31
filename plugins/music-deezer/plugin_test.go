package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestDeezerHomeSearchAndCharts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chart/0":
			_, _ = w.Write([]byte(`{
				"tracks":{"data":[{"id":101,"title":"Instant Crush","duration":337,"artist":{"id":27,"name":"Daft Punk","picture_big":"https://img/dp.jpg"},"album":{"id":500,"title":"Random Access Memories","cover_big":"https://img/ram.jpg","release_date":"2013-05-17"}}]},
				"albums":{"data":[{"id":500,"title":"Random Access Memories","cover_big":"https://img/ram.jpg","release_date":"2013-05-17","artist":{"id":27,"name":"Daft Punk"}}]},
				"artists":{"data":[{"id":27,"name":"Daft Punk","picture_big":"https://img/dp.jpg"}]},
				"playlists":{"data":[{"id":900,"title":"Global Hits","nb_tracks":50,"picture_big":"https://img/hits.jpg","user":{"name":"Deezer Editorial"}}]}
			}`))
		case "/genre":
			_, _ = w.Write([]byte(`{"data":[{"id":0,"name":"All"},{"id":132,"name":"Pop","picture_big":"https://img/pop.jpg"}]}`))
		case "/chart/0/tracks":
			_, _ = w.Write([]byte(`{"data":[{"id":101,"title":"Instant Crush","duration":337,"artist":{"id":27,"name":"Daft Punk"},"album":{"id":500,"title":"Random Access Memories","cover_big":"https://img/ram.jpg","release_date":"2013-05-17"}}]}`))
		case "/search/track":
			_, _ = w.Write([]byte(`{"data":[{"id":101,"title":"Instant Crush","duration":337,"artist":{"id":27,"name":"Daft Punk"},"album":{"id":500,"title":"Random Access Memories","cover_big":"https://img/ram.jpg"}}]}`))
		case "/playlist/900":
			_, _ = w.Write([]byte(`{"id":900,"title":"Global Hits","nb_tracks":1,"picture_big":"https://img/hits.jpg","tracks":{"data":[{"id":101,"title":"Instant Crush","duration":337,"artist":{"id":27,"name":"Daft Punk"},"album":{"id":500,"title":"Random Access Memories","cover_big":"https://img/ram.jpg"}}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.deezerBase = srv.URL

	caps, err := p.GetMusicCapabilities(t.Context(), &pluginv1.GetMusicCapabilitiesRequest{})
	if err != nil || caps.GetCapabilities().GetStream() {
		t.Fatalf("expected stream=false cross-source discovery plugin, got %v (err=%v)", caps, err)
	}

	home, err := p.GetMusicHome(t.Context(), pluginv1.GetMusicHomeRequest_builder{Language: proto.String("zh-CN")}.Build())
	if err != nil || len(home.GetSections()) != 5 {
		t.Fatalf("GetMusicHome sections = %d (err=%v), want 5", len(home.GetSections()), err)
	}

	disc, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("deezer_top_tracks")}.Build())
	if err != nil || len(disc.GetTitles()) != 1 || disc.GetTitles()[0].GetExternalIds()["deezer"] != "101" {
		t.Fatalf("Discover deezer_top_tracks = %v (err=%v)", disc, err)
	}

	search, err := p.SearchMusicPlatform(t.Context(), pluginv1.SearchMusicPlatformRequest_builder{
		Query: proto.String("Instant Crush"),
		Kind:  proto.String("tracks"),
	}.Build())
	if err != nil || len(search.GetTracks()) != 1 {
		t.Fatalf("SearchMusicPlatform = %v (err=%v)", search, err)
	}

	pl, err := p.GetMusicPlaylist(t.Context(), pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String("900")}.Build())
	if err != nil || len(pl.GetTracks()) != 1 {
		t.Fatalf("GetMusicPlaylist = %v (err=%v)", pl, err)
	}
}

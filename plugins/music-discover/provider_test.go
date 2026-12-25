package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestMusicDiscoverAppleAndListenBrainz(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/music/most-played/25/albums.json"):
			_, _ = w.Write([]byte(`{"feed":{"results":[{"id":"123","name":"Ye Hui Mei","artistName":"Jay Chou","releaseDate":"2003-07-31","artworkUrl100":"https://img/100x100bb.jpg","genres":[{"name":"Mandopop"}]}]}}`))
		case strings.Contains(r.URL.Path, "/1/explore/fresh-releases/"):
			_, _ = w.Write([]byte(`{"payload":{"releases":[{"release_mbid":"mb-1","release_name":"Fresh Album","artist_credit_name":"Indie Band","release_date":"2026-01-10","total_listen_count":420}]}}`))
		case r.URL.Path == "/1/submit-listens":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.appleBase = srv.URL
	p.lbBase = srv.URL

	cats, err := p.ListCatalogs(t.Context(), &pluginv1.ListCatalogsRequest{})
	if err != nil || len(cats.GetCatalogs()) < 3 {
		t.Fatalf("ListCatalogs = %+v, err=%v", cats, err)
	}
	res, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("apple_top_albums")}.Build())
	if err != nil || len(res.GetTitles()) != 1 || res.GetTitles()[0].GetYear() != 2003 {
		t.Fatalf("Discover(apple) = %+v, err=%v", res, err)
	}
	lb, err := p.FetchList(t.Context(), pluginv1.FetchListRequest_builder{Source: proto.String("lb_fresh_releases")}.Build())
	if err != nil || len(lb.GetEntries()) != 1 || lb.GetEntries()[0].GetExternalIds()["musicbrainz_album"] != "mb-1" {
		t.Fatalf("FetchList(lb) = %+v, err=%v", lb, err)
	}
}

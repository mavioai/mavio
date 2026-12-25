package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestMusicSourcesPreviewsAndSlskd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" && r.URL.Query().Get("media") == "music" {
			_, _ = w.Write([]byte(`{"results":[{"previewUrl":"https://audio-ssl.itunes.apple.com/preview.m4a"}]}`))
			return
		}
		if r.URL.Path == "/search" {
			_, _ = w.Write([]byte(`{"data":[{"preview":"https://cdns-preview.dzcdn.net/preview.mp3"}]}`))
			return
		}
		if r.URL.Path == "/api/v0/searches" {
			_, _ = w.Write([]byte(`{"id":"search-1","state":"Completed"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.deezerBase = srv.URL
	p.itunesBase = srv.URL
	p.cfg.SlskdURL = srv.URL

	ms, err := p.GetMediaSources(t.Context(), pluginv1.GetMediaSourcesRequest_builder{
		Name: proto.String("Jay Chou Qingtian"),
	}.Build())
	if err != nil || len(ms.GetSources()) != 2 {
		t.Fatalf("GetMediaSources = %+v, err=%v", ms, err)
	}
	raw, err := p.searchSlskd(t.Context(), "Jay Chou FLAC")
	if err != nil || len(raw) == 0 {
		t.Fatalf("searchSlskd = %q, err=%v", string(raw), err)
	}
}

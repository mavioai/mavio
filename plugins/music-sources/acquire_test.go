package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestMusicSourcesIndexerAndDownloadClientIntegration(t *testing.T) {
	var enqueued atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v0/application":
			_, _ = w.Write([]byte(`{"version":"0.22.3"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v0/searches":
			_, _ = w.Write([]byte(`{"id":"search-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v0/searches/search-1/responses":
			_, _ = w.Write([]byte(`[{
				"username": "flac_peer",
				"hasFreeUploadSlot": true,
				"files": [
					{"filename": "Music\\Jay Chou - Fantasy (2001)\\01 - Love.flac", "size": 32000000, "bitDepth": 16, "sampleRate": 44100},
					{"filename": "Music\\Jay Chou - Fantasy (2001)\\02 - Simple Love.flac", "size": 28000000, "bitDepth": 16, "sampleRate": 44100}
				]
			}]`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v0/transfers/downloads/flac_peer"):
			enqueued.Store(true)
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v0/transfers/downloads":
			_, _ = w.Write([]byte(`[{
				"username": "flac_peer",
				"directories": [{
					"directory": "Music\\Jay Chou - Fantasy (2001)",
					"files": [
						{"id": "f1", "filename": "01 - Love.flac", "size": 32000000, "bytesRemaining": 0, "state": "Completed, Succeeded"}
					]
				}]
			}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	p := newPlugin()
	p.httpClient = srv.Client()
	cfgRaw, _ := json.Marshal(config{SlskdURL: srv.URL, SlskdAPIKey: "secret"})
	if _, err := p.Configure(t.Context(), pluginv1.ConfigureRequest_builder{
		ConfigJson: proto.String(string(cfgRaw)),
	}.Build()); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	idxResp, err := p.ListIndexers(t.Context(), &pluginv1.ListIndexersRequest{})
	if err != nil || len(idxResp.GetIndexers()) != 1 || idxResp.GetIndexers()[0].GetId() != "slskd" {
		t.Fatalf("ListIndexers = %+v, err=%v", idxResp, err)
	}
	testIdx, err := p.TestIndexer(t.Context(), pluginv1.TestIndexerRequest_builder{IndexerId: proto.String("slskd")}.Build())
	if err != nil || testIdx.GetFailure() != "" {
		t.Fatalf("TestIndexer = %+v, err=%v", testIdx, err)
	}

	sr, err := p.SearchReleases(t.Context(), pluginv1.SearchReleasesRequest_builder{
		Query: proto.String("Jay Chou Fantasy"),
	}.Build())
	if err != nil || len(sr.GetReleases()) != 1 {
		t.Fatalf("SearchReleases = %+v, err=%v", sr, err)
	}
	rel := sr.GetReleases()[0]
	if !strings.Contains(rel.GetTitle(), "FLAC 16-44.1") || rel.GetFiles() != 2 || rel.GetSize() != 60000000 {
		t.Fatalf("unexpected release: %+v", rel)
	}

	dlResp, err := p.AddDownload(t.Context(), pluginv1.AddDownloadRequest_builder{
		ClientId:  proto.String("slskd"),
		Title:     proto.String(rel.GetTitle()),
		MagnetUrl: proto.String(rel.GetMagnetUrl()),
	}.Build())
	if err != nil || dlResp.GetDownloadId() == "" || !enqueued.Load() {
		t.Fatalf("AddDownload = %+v, err=%v, enqueued=%v", dlResp, err, enqueued.Load())
	}

	dls, err := p.ListDownloads(t.Context(), &pluginv1.ListDownloadsRequest{})
	if err != nil || len(dls.GetDownloads()) != 1 || dls.GetDownloads()[0].GetStatus() != pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED {
		t.Fatalf("ListDownloads = %+v, err=%v", dls, err)
	}
}

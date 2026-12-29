package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestMusicSourcesIndexerAndDownloadClientIntegration(t *testing.T) {
	var enqueued, deletedSingle, deletedAll, deletedSearch atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v0/application":
			_, _ = w.Write([]byte(`{"version":"0.22.3"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v0/searches":
			_, _ = w.Write([]byte(`{"id":"search-1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v0/searches/search-1":
			deletedSearch.Store(true)
			w.WriteHeader(http.StatusNoContent)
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
		case r.Method == http.MethodGet && r.URL.Path == "/api/v0/transfers/downloads/flac_peer":
			_, _ = w.Write([]byte(`{
				"directories": [{
					"directory": "Music\\Jay Chou - Fantasy (2001)",
					"files": [{"id": "f1"}]
				}]
			}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v0/transfers/downloads/flac_peer/f1":
			deletedSingle.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/all/completed"):
			deletedAll.Store(true)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	p := newPlugin()
	p.httpClient = srv.Client()
	p.slskdPollInterval = 5 * time.Millisecond
	p.slskdMinCollect = 10 * time.Millisecond
	p.slskdSearchTimeout = 100 * time.Millisecond
	cfgRaw, _ := json.Marshal(config{SlskdURL: srv.URL, SlskdAPIKey: "secret", SlskdDownloadDir: "/downloads/slskd"})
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
	if got, want := dls.GetDownloads()[0].GetOutputPath(), "/downloads/slskd/Jay Chou - Fantasy (2001)"; got != want {
		t.Fatalf("OutputPath = %q, want %q (must map to local slskd_download_dir)", got, want)
	}
	if _, err := p.RemoveDownload(t.Context(), pluginv1.RemoveDownloadRequest_builder{
		ClientId:   proto.String("slskd"),
		DownloadId: proto.String(dlResp.GetDownloadId()),
	}.Build()); err != nil {
		t.Fatalf("RemoveDownload: %v", err)
	}
	if !deletedSingle.Load() || deletedAll.Load() {
		t.Fatalf("RemoveDownload single=%v all=%v, want single=true all=false", deletedSingle.Load(), deletedAll.Load())
	}
	if !deletedSearch.Load() {
		t.Fatalf("expected DELETE /api/v0/searches/search-1 cleanup after search")
	}
	if dls.GetDownloads()[0].GetCanMoveFiles() {
		t.Fatalf("slskd CanMoveFiles = true, want false to protect multi-track album imports")
	}
	// Multi-disc CD1 folder combines parent album name for display while mapping
	// local output path to slskd's real flat <download_dir>/<leaf> directory.
	if got, want := slskdReleaseFolderName("Music/Pink Floyd - The Wall/CD1"), "Pink Floyd - The Wall - CD1"; got != want {
		t.Fatalf("slskdReleaseFolderName = %q, want %q", got, want)
	}
	if got, want := slskdLocalOutputPath("", "Music/Pink Floyd - The Wall/CD1"), "/app/downloads/CD1"; got != want {
		t.Fatalf("slskdLocalOutputPath = %q, want %q", got, want)
	}
	// Non-audio searches (movie/TV/JAV categories) must never hit Soulseek.
	for _, tc := range []struct {
		name string
		req  *pluginv1.SearchReleasesRequest
	}{
		{"movie-type", pluginv1.SearchReleasesRequest_builder{Query: proto.String("Inception"), Type: pluginv1.IndexerSearchType_INDEXER_SEARCH_TYPE_MOVIE.Enum()}.Build()},
		{"tv-type", pluginv1.SearchReleasesRequest_builder{Query: proto.String("Severance"), Type: pluginv1.IndexerSearchType_INDEXER_SEARCH_TYPE_TV.Enum()}.Build()},
		{"jav-cat", pluginv1.SearchReleasesRequest_builder{Query: proto.String("SSIS-123"), Categories: []int32{6000}}.Build()},
	} {
		resp, err := p.SearchReleases(t.Context(), tc.req)
		if err != nil || len(resp.GetReleases()) != 0 {
			t.Fatalf("%s leaked into music-sources: resp=%+v err=%v", tc.name, resp, err)
		}
	}
}

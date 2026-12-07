package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/download-clients/internal/client"
)

// fakeSearcher is a client that searches, finding results or failing.
type fakeSearcher struct {
	fakeClient
	off     bool
	results []client.SearchResult
	query   client.SearchQuery
}

func (s *fakeSearcher) Searches() bool { return !s.off }

func (s *fakeSearcher) Search(_ context.Context, q client.SearchQuery) ([]client.SearchResult, error) {
	s.query = q
	return s.results, s.err
}

// configureSearchers configures the plugin with searching clients of
// those names.
func configureSearchers(t *testing.T, p *plugin, searchers map[string]*fakeSearcher) {
	t.Helper()
	def := client.Definition{
		ID: "fake-search", Name: "Fake search", Protocol: client.Ed2k,
		Fields: []client.Field{{Name: "name", Label: "Name", Type: client.FieldText}},
		New: func(raw []byte, _ client.Env) (client.Client, error) {
			var s struct{ Name string }
			if err := json.Unmarshal(raw, &s); err != nil {
				return nil, err
			}
			return searchers[s.Name], nil
		},
	}
	p.defs = append(p.defs, def)
	p.byID[def.ID] = def
	var c config
	for _, n := range slices.Sorted(maps.Keys(searchers)) {
		c.Clients = append(c.Clients, clientConfig{ID: n, Name: "Client " + n, Definition: def.ID, Settings: json.RawMessage(`{"name":"` + n + `"}`)})
	}
	data, _ := json.Marshal(c)
	if _, err := p.Configure(t.Context(), pluginv1.ConfigureRequest_builder{ConfigJson: proto.String(string(data))}.Build()); err != nil {
		t.Fatal(err)
	}
}

func TestListIndexers(t *testing.T) {
	p := newTestPlugin(t, nil)
	configureSearchers(t, p, map[string]*fakeSearcher{"a": {}, "off": {off: true}})
	resp, err := p.ListIndexers(t.Context(), &pluginv1.ListIndexersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetIndexers()) != 1 {
		t.Fatalf("indexers = %v, want = only a", resp.GetIndexers())
	}
	ix := resp.GetIndexers()[0]
	if ix.GetId() != "a" || ix.GetDownloadClientId() != ID+"/a" || ix.GetProtocol() != pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_ED2K {
		t.Errorf("indexer = %v, want = a of eD2k sending to %s/a", ix, ID)
	}
}

func TestSearchReleases(t *testing.T) {
	const hash = "0123456789ABCDEF0123456789ABCDEF"
	a := &fakeSearcher{results: []client.SearchResult{
		{Name: "Show S01E02.mkv", Size: 1000, Hash: hash, Link: "ed2k://|file|Show%20S01E02.mkv|1000|" + hash + "|/", Sources: 5, CompleteSources: 2},
		{Name: "Show S01E02.nfo", Size: 1000, Hash: hash},
		{Name: "Show S01E02 small.mkv", Size: 10, Hash: hash},
	}}
	b := &fakeSearcher{fakeClient: fakeClient{err: errors.New("not connected")}}
	p := newTestPlugin(t, nil)
	configureSearchers(t, p, map[string]*fakeSearcher{"a": a, "b": b})
	resp, err := p.SearchReleases(t.Context(), pluginv1.SearchReleasesRequest_builder{
		Type: pluginv1.IndexerSearchType_INDEXER_SEARCH_TYPE_TV.Enum(), Title: proto.String("Show"),
		Season: proto.Int32(1), Episode: proto.String("2"), MinSize: proto.Int64(100),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if a.query.Text != "Show S01E02" || a.query.MinSize != 100 {
		t.Errorf("query = %+v, want = %q of at least 100 bytes", a.query, "Show S01E02")
	}
	rels := resp.GetReleases()
	if len(rels) != 1 {
		t.Fatalf("releases = %v, want = the video of its size", rels)
	}
	r := rels[0]
	if r.GetGuid() != "ed2k:"+hash || r.GetDownloadUrl() != a.results[0].Link || r.GetSeeders() != 2 || r.GetPeers() != 5 ||
		!slices.Equal(r.GetCategories(), []int32{categoryTV}) || r.GetProtocol() != pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_ED2K {
		t.Errorf("release = %v, want = the file's link in TV with 2 seeders", r)
	}
	if f := resp.GetFailures(); len(f) != 1 || f[0].GetIndexerId() != "b" {
		t.Errorf("failures = %v, want = b's", f)
	}
	file, err := p.GetReleaseFile(t.Context(), pluginv1.GetReleaseFileRequest_builder{DownloadUrl: proto.String(r.GetDownloadUrl())}.Build())
	if err != nil || file.GetEd2KUrl() != r.GetDownloadUrl() {
		t.Errorf("GetReleaseFile() = %v, %v, want = the link", file, err)
	}
}

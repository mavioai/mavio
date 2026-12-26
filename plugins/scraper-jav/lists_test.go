package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/dmm"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// listPlugin returns a plugin whose DMM answers lists with contents,
// recording the variables of each query.
func listPlugin(t *testing.T, contents []any, more bool, sent *[]map[string]any) *plugin {
	t.Helper()
	p, _ := newTestPlugin(t, map[string]*source.Record{dmm.Config.Name: nil}, nil)
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var q struct {
			Variables map[string]any `json:"variables"`
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &q)
		*sent = append(*sent, q.Variables)
		out, _ := json.Marshal(map[string]any{"data": map[string]any{"legacySearchPPV": map[string]any{"result": map[string]any{
			"contents": contents, "pageInfo": map[string]any{"hasNext": more},
		}}}})
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(out)), Request: r}, nil
	})}
	p.q.sess = &source.Session{HTTP: hc}
	return p
}

func fetch(source, page string, params map[string]string) *pluginv1.FetchListRequest {
	return pluginv1.FetchListRequest_builder{Source: proto.String(source), Page: proto.String(page), ParamsJson: params}.Build()
}

func TestFetchList(t *testing.T) {
	contents := []any{
		map[string]any{"id": "ssis00057", "title": "パンティーストッキングマニア", "deliveryStartAt": "2021-05-06T15:00:00Z", "packageImage": map[string]any{"largeUrl": "https://p/ssis00057pl.jpg"}},
		map[string]any{"id": "ssis00100", "title": "三宮つばき 8時間BEST"},
		map[string]any{"id": "sivr00100", "title": "【VR】三宮つばき"},
		map[string]any{"id": "not-a-code", "title": "x"},
	}
	var sent []map[string]any
	p := listPlugin(t, contents, true, &sent)
	got, err := p.FetchList(context.Background(), fetch(listActress, "", map[string]string{"id": `"1062909"`}))
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if n := len(got.GetEntries()); n != 1 {
		t.Fatalf("entries: got = %d, want = 1", n)
	}
	e := got.GetEntries()[0]
	if e.GetKind() != pluginv1.MediaKind_MEDIA_KIND_JAV || e.GetExternalIds()["code"] != "SSIS-057" || e.GetExternalIds()["dmm_cid"] != "ssis00057" ||
		e.GetReleaseDate() != "2021-05-07" || e.GetYear() != 2021 || e.GetOriginalName() != "パンティーストッキングマニア" || e.GetImageUrl() != "https://p/ssis00057pl.jpg" {
		t.Errorf("entry: got = %v", e)
	}
	if got.GetNextPage() != "50" {
		t.Errorf("next page: got = %q, want = 50", got.GetNextPage())
	}
	if f, ok := sent[0]["filter"].(map[string]any)["actressIds"]; !ok || sent[0]["sort"] != dmm.SortNewest {
		t.Errorf("variables: got = %v, want = actressIds newest first (%v)", sent[0], f)
	}

	sent = nil
	p = listPlugin(t, contents, false, &sent)
	got, err = p.FetchList(context.Background(), fetch(listRanking, "50", map[string]string{"exclude_compilations": "false", "exclude_vr": "false"}))
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if n := len(got.GetEntries()); n != 3 || got.GetNextPage() != "" {
		t.Errorf("unfiltered: got = %d entries, next %q, want = 3, none", n, got.GetNextPage())
	}
	if sent[0]["sort"] != dmm.SortBestSelling || sent[0]["offset"] != float64(50) || sent[0]["filter"] != nil {
		t.Errorf("variables: got = %v, want = best sellers from 50", sent[0])
	}

	for _, req := range []*pluginv1.FetchListRequest{fetch(listMaker, "", nil), fetch("series", "", nil), fetch(listNew, "-1", nil)} {
		var ce *connect.Error
		if _, err := p.FetchList(context.Background(), req); !errors.As(err, &ce) || ce.Code() != connect.CodeInvalidArgument {
			t.Errorf("%s: got = %v, want = invalid argument", req.GetSource(), err)
		}
	}
}

func TestListSources(t *testing.T) {
	p, _ := newTestPlugin(t, nil, nil)
	got, err := p.ListSources(context.Background(), &pluginv1.ListSourcesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	subjects := map[string]string{}
	for _, s := range got.GetSources() {
		subjects[s.GetId()] = s.GetSubjectProvider()
	}
	want := map[string]string{listActress: "dmm_actress", listMaker: "dmm_maker", listLabel: "dmm_label", listRanking: "", listNew: ""}
	for id, provider := range want {
		if got, ok := subjects[id]; !ok || got != provider {
			t.Errorf("%s: got = %q, want = %q", id, got, provider)
		}
	}
}

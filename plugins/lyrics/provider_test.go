package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestLRCLIBSearchAndDownload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search":
			_, _ = w.Write([]byte(`[
				{"id":101,"trackName":"晴天","artistName":"周杰伦","albumName":"叶惠美","duration":269,"syncedLyrics":"[00:10.00]故事的小黄花\n","plainLyrics":"故事的小黄花"},
				{"id":102,"trackName":"晴天","artistName":"周杰伦","albumName":"叶惠美","duration":269,"plainLyrics":"故事的小黄花"}
			]`))
		case "/api/get/101":
			_, _ = w.Write([]byte(`{"id":101,"syncedLyrics":"[00:10.00]故事的小黄花\n"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := &plugin{baseURL: srv.URL, httpClient: srv.Client()}
	sr, err := p.SearchLyrics(t.Context(), pluginv1.SearchLyricsRequest_builder{
		Name:     proto.String("晴天"),
		Artists:  []string{"周杰伦"},
		Album:    proto.String("叶惠美"),
		Duration: durationpb.New(269 * time.Second),
	}.Build())
	if err != nil {
		t.Fatalf("SearchLyrics: %v", err)
	}
	if len(sr.GetLyrics()) != 2 || sr.GetLyrics()[0].GetId() != "101" || !sr.GetLyrics()[0].GetSynced() {
		t.Fatalf("unexpected search results: %+v", sr.GetLyrics())
	}

	dl, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("101")}.Build())
	if err != nil {
		t.Fatalf("DownloadLyrics: %v", err)
	}
	if !dl.GetSynced() || dl.GetContent() != "[00:10.00]故事的小黄花" {
		t.Fatalf("unexpected download: synced=%v content=%q", dl.GetSynced(), dl.GetContent())
	}
}

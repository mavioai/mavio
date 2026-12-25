package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestQQMusicSearchChartLyricsAndUserCookieIsolation(t *testing.T) {
	lrc := base64.StdEncoding.EncodeToString([]byte("[00:10.00]天青色等烟雨\n"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cgi-bin/musicu.fcg":
			_, _ = w.Write([]byte(`{
				"req":{"data":{"body":{"song":{"list":[{"mid":"001abc","title":"青花瓷","interval":239,"time_public":"2007-11-02","singer":[{"mid":"s1","name":"周杰伦"}],"album":{"mid":"a1","name":"我很忙"}}]}}}},
				"detail":{"data":{"songInfoList":[{"mid":"001abc","title":"青花瓷","singer":[{"mid":"s1","name":"周杰伦"}],"album":{"mid":"a1","name":"我很忙"}}]}},
				"req_0":{"data":{"sip":["https://stream.qq/"],"midurlinfo":[{"purl":"C400001abc.m4a?vkey=ok"}]}}
			}`))
		case strings.HasPrefix(r.URL.Path, "/lyric/fcgi-bin/fcg_query_lyric_new.fcg"):
			_, _ = w.Write([]byte(`{"lyric":"` + lrc + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.LyricBase = srv.URL

	sr, err := p.Search(t.Context(), pluginv1.SearchRequest_builder{
		Lookup: pluginv1.Lookup_builder{Name: proto.String("青花瓷")}.Build(),
	}.Build())
	if err != nil || len(sr.GetResults()) != 1 || sr.GetResults()[0].GetExternalIds()["qqmusic"] != "001abc" {
		t.Fatalf("Search = %+v, err=%v", sr, err)
	}
	disc, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("qq_hot")}.Build())
	if err != nil || len(disc.GetTitles()) != 1 {
		t.Fatalf("Discover = %+v, err=%v", disc, err)
	}
	dl, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("001abc")}.Build())
	if err != nil || !dl.GetSynced() || !strings.Contains(dl.GetContent(), "天青色等烟雨") {
		t.Fatalf("DownloadLyrics = %+v, err=%v", dl, err)
	}
	ms, err := p.GetMediaSources(t.Context(), pluginv1.GetMediaSourcesRequest_builder{ExternalIds: map[string]string{"qqmusic": "001abc"}}.Build())
	if err != nil || len(ms.GetSources()) != 1 {
		t.Fatalf("GetMediaSources = %+v, err=%v", ms, err)
	}

	h := p.httpHandler()
	req := httptest.NewRequest(http.MethodPost, "/cookie", strings.NewReader(url.Values{"cookie": {"uin=123; qm_keyst=abc"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Mavio-User-Id", "user-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || p.cookieFor("user-1") == "" || p.cookieFor("user-2") != "" {
		t.Fatalf("cookie isolation failed")
	}
}

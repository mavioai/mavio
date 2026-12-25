package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestNetEaseMetadataLyricsDiscoveryAndUserCookieIsolation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/search/get/web"):
			_, _ = w.Write([]byte(`{"result":{"songs":[{"id":186016,"name":"晴天","duration":269000,"artists":[{"id":6452,"name":"周杰伦"}],"album":{"id":18905,"name":"叶惠美","picUrl":"https://p1.music.126.net/cover.jpg","publishTime":1059609600000}}]}}`))
		case strings.HasPrefix(r.URL.Path, "/api/song/lyric"):
			_, _ = w.Write([]byte(`{"lrc":{"lyric":"[00:12.00]故事的小黄花\n"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/v6/playlist/detail"):
			_, _ = w.Write([]byte(`{"playlist":{"tracks":[{"id":186016,"name":"晴天","ar":[{"id":6452,"name":"周杰伦"}],"al":{"id":18905,"name":"叶惠美","picUrl":"https://p1.music.126.net/cover.jpg"}}]}}`))
		case strings.HasPrefix(r.URL.Path, "/api/song/enhance/player/url"):
			_, _ = w.Write([]byte(`{"data":[{"id":186016,"url":"https://m7.music.126.net/preview.mp3","br":320000}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL

	sr, err := p.Search(t.Context(), pluginv1.SearchRequest_builder{
		Lookup: pluginv1.Lookup_builder{Name: proto.String("晴天")}.Build(),
	}.Build())
	if err != nil || len(sr.GetResults()) != 1 || sr.GetResults()[0].GetExternalIds()["netease"] != "186016" {
		t.Fatalf("Search = %+v, err=%v", sr, err)
	}
	disc, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("netease_hot")}.Build())
	if err != nil || len(disc.GetTitles()) != 1 {
		t.Fatalf("Discover = %+v, err=%v", disc, err)
	}
	dl, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("186016")}.Build())
	if err != nil || !dl.GetSynced() {
		t.Fatalf("DownloadLyrics = %+v, err=%v", dl, err)
	}
	ms, err := p.GetMediaSources(t.Context(), pluginv1.GetMediaSourcesRequest_builder{ExternalIds: map[string]string{"netease": "186016"}}.Build())
	if err != nil || len(ms.GetSources()) != 1 {
		t.Fatalf("GetMediaSources = %+v, err=%v", ms, err)
	}

	// Verify per-user cookie isolation via Mavio-User-Id header.
	h := p.httpHandler()
	form := url.Values{"cookie": {"MUSIC_U=userA-secret"}}
	req := httptest.NewRequest(http.MethodPost, "/cookie", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Mavio-User-Id", "user-A")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /cookie status = %d", rec.Code)
	}
	if p.cookieFor("user-A") != "MUSIC_U=userA-secret" || p.cookieFor("user-B") != "" {
		t.Fatalf("cookie isolation broken: A=%q B=%q", p.cookieFor("user-A"), p.cookieFor("user-B"))
	}
}

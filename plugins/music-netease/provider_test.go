package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestNetEaseMetadataLyricsDiscoveryAndAccountLink(t *testing.T) {
	var qrPolls atomic.Int32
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
		case r.URL.Path == "/api/login/qrcode/unikey" || r.URL.Path == "/weapi/login/qrcode/unikey":
			_, _ = w.Write([]byte(`{"code":200,"unikey":"test-key-123"}`))
		case r.URL.Path == "/api/login/qrcode/client/login" || r.URL.Path == "/weapi/login/qrcode/client/login":
			switch qrPolls.Add(1) {
			case 1:
				_, _ = w.Write([]byte(`{"code":802,"nickname":"JayFan","avatarUrl":"https://p1.music.126.net/a.jpg"}`))
			default:
				http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "vip-token-xyz"})
				_, _ = w.Write([]byte(`{"code":803,"message":"授权登陆成功"}`))
			}
		case r.URL.Path == "/weapi/nuser/account/get":
			if !strings.Contains(r.Header.Get("Cookie"), "MUSIC_U=vip-token-xyz") {
				_, _ = w.Write([]byte(`{"code":200,"profile":null}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"account":{"id":999,"vipType":11},"profile":{"userId":999,"nickname":"JayFan","avatarUrl":"https://p1.music.126.net/a.jpg","vipType":11}}`))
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

	// Test QR login flow: Start -> Poll (802 scanned) -> Poll (803 succeeded) -> Verify.
	startResp, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("netease"),
		Method:   proto.String("qr"),
	}.Build())
	if err != nil || !strings.Contains(startResp.GetStep().GetQr().GetContent(), "test-key-123") {
		t.Fatalf("StartAccountLogin QR = %+v, err=%v", startResp, err)
	}
	poll1, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("netease"),
		Method:   proto.String("qr"),
		State:    proto.String(startResp.GetStep().GetState()),
	}.Build())
	if err != nil || poll1.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SCANNED || poll1.GetStep().GetScannedProfile().GetDisplayName() != "JayFan" {
		t.Fatalf("Poll1 = %+v, err=%v", poll1, err)
	}
	poll2, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("netease"),
		Method:   proto.String("qr"),
		State:    proto.String(poll1.GetStep().GetState()),
	}.Build())
	if err != nil || poll2.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("Poll2 = %+v, err=%v", poll2, err)
	}
	if poll2.GetStep().GetResult().GetProfile().GetTier() != "VIP" {
		t.Fatalf("expected VIP tier, got %+v", poll2.GetStep().GetResult().GetProfile())
	}
	ver, err := p.VerifyAccount(t.Context(), pluginv1.VerifyAccountRequest_builder{
		Provider:       proto.String("netease"),
		CredentialJson: proto.String(poll2.GetStep().GetResult().GetCredentialJson()),
	}.Build())
	if err != nil || ver.GetStatus() != pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED {
		t.Fatalf("VerifyAccount = %+v, err=%v", ver, err)
	}
}

func TestNetEaseDownloadLyricsReturnsYRCAndTranslation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/song/lyric" {
			_, _ = w.Write([]byte(`{
				"lrc":{"lyric":"[00:01.00]Hello world"},
				"yrc":{"lyric":"[1000,2000](1000,1000,0)Hello (2000,1000,0)world"},
				"tlyric":{"lyric":"[00:01.00]你好世界"},
				"romalrc":{"lyric":"[00:01.00]ha luo"}
			}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL

	dl, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("42")}.Build())
	if err != nil {
		t.Fatalf("DownloadLyrics err=%v", err)
	}
	if got, want := dl.GetFormat(), "yrc"; got != want {
		t.Fatalf("got format = %q, want %q", got, want)
	}
	if !strings.Contains(dl.GetTranslation(), "你好世界") {
		t.Fatalf("got translation = %q, want 你好世界", dl.GetTranslation())
	}
	if !strings.Contains(dl.GetRomanization(), "ha luo") {
		t.Fatalf("got romanization = %q, want ha luo", dl.GetRomanization())
	}
}

func TestNetEaseEAPIStreamRejectsTrialAndFetchesDesktopYRC(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/eapi/song/lyric/v1":
			_, _ = w.Write([]byte(`{
				"code":200,
				"lrc":{"lyric":"[00:01.00]天青色"},
				"yrc":{"lyric":"[1000,2000](1000,600,0)天(1600,600,0)青(2200,800,0)色"},
				"ytlrc":{"lyric":"[00:01.00]Sky blue"}
			}`))
		case "/eapi/song/enhance/player/url/v1":
			_, _ = w.Write([]byte(`{
				"code":200,
				"data":[{"id":101,"code":200,"url":"https://m7.music.126.net/trial.mp3","br":128000,"type":"mp3","freeTrialInfo":{"start":0,"end":30}}]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.Cookie = "MUSIC_U=vip-token-test"

	dl, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("101")}.Build())
	if err != nil {
		t.Fatalf("DownloadLyrics EAPI err=%v", err)
	}
	if got, want := dl.GetFormat(), "yrc"; got != want {
		t.Fatalf("got format = %q, want %q", got, want)
	}
	if got, want := dl.GetTranslation(), "[00:01.00]Sky blue"; got != want {
		t.Fatalf("got translation = %q, want %q", got, want)
	}

	if _, err := p.GetMusicStream(t.Context(), pluginv1.GetMusicStreamRequest_builder{TrackId: proto.String("101")}.Build()); err == nil {
		t.Fatal("expected trial preview stream to be rejected, got nil error")
	}
}

func TestNetEaseEAPIQRLogin(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/eapi/login/qrcode/unikey":
			_, _ = w.Write([]byte(`{"code":200,"unikey":"eapi-key-999"}`))
		case "/eapi/login/qrcode/client/login":
			switch polls.Add(1) {
			case 1:
				_, _ = w.Write([]byte(`{"code":802,"nickname":"EAPIUser","avatarUrl":"https://p1.music.126.net/e.jpg"}`))
			default:
				http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "eapi-music-u"})
				_, _ = w.Write([]byte(`{"code":803,"message":"授权登陆成功"}`))
			}
		case "/eapi/nuser/account/get":
			if !strings.Contains(r.Header.Get("Cookie"), "MUSIC_U=eapi-music-u") {
				_, _ = w.Write([]byte(`{"code":200,"profile":null}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"account":{"id":777,"vipType":11},"profile":{"userId":777,"nickname":"EAPIUser","avatarUrl":"https://p1.music.126.net/e.jpg","vipType":11}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL

	start, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("netease"),
		Method:   proto.String("qr"),
	}.Build())
	if err != nil || !strings.Contains(start.GetStep().GetQr().GetContent(), "eapi-key-999") {
		t.Fatalf("StartAccountLogin EAPI QR = %+v, err=%v", start, err)
	}
	p1, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("netease"),
		Method:   proto.String("qr"),
		State:    proto.String(start.GetStep().GetState()),
	}.Build())
	if err != nil || p1.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SCANNED {
		t.Fatalf("Poll1 EAPI = %+v, err=%v", p1, err)
	}
	p2, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("netease"),
		Method:   proto.String("qr"),
		State:    proto.String(p1.GetStep().GetState()),
	}.Build())
	if err != nil || p2.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("Poll2 EAPI = %+v, err=%v", p2, err)
	}
	if got, want := p2.GetStep().GetResult().GetProfile().GetDisplayName(), "EAPIUser"; got != want {
		t.Fatalf("got displayName = %q, want %q", got, want)
	}
}

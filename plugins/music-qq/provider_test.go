package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestQQMusicSearchChartLyricsAndAccountLink(t *testing.T) {
	lrc := base64.StdEncoding.EncodeToString([]byte("[00:10.00]天青色等烟雨\n"))
	var qqPolls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cgi-bin/musicu.fcg":
			_, _ = w.Write([]byte(`{
				"code":0,
				"req":{"data":{"body":{"song":{"list":[{"mid":"001abc","title":"青花瓷","interval":239,"time_public":"2007-11-02","singer":[{"mid":"s1","name":"周杰伦"}],"album":{"mid":"a1","name":"我很忙"}}]}}}},
				"detail":{"data":{"songInfoList":[{"mid":"001abc","title":"青花瓷","singer":[{"mid":"s1","name":"周杰伦"}],"album":{"mid":"a1","name":"我很忙"}}]}},
				"req_0":{"code":0,"data":{"sip":["https://stream.qq/"],"midurlinfo":[{"purl":"C400001abc.m4a?vkey=ok"}],"map_user":{"12345":{"nick":"QQJay","greenvip":1}},"musickey":"refreshed_key_999"}}
			}`))
		case strings.HasPrefix(r.URL.Path, "/lyric/fcgi-bin/fcg_query_lyric_new.fcg"):
			_, _ = w.Write([]byte(`{"lyric":"` + lrc + `"}`))
		case r.URL.Path == "/ptqrshow":
			http.SetCookie(w, &http.Cookie{Name: "qrsig", Value: "sig-test-123"})
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake-png"))
		case r.URL.Path == "/ptqrlogin":
			if qqPolls.Add(1) == 1 {
				_, _ = w.Write([]byte(`ptuiCB('67','0','','0','二维码认证中','QQJay')`))
			} else {
				http.SetCookie(w, &http.Cookie{Name: "uin", Value: "o12345"})
				http.SetCookie(w, &http.Cookie{Name: "qm_keyst", Value: "key-abc"})
				_, _ = w.Write([]byte(`ptuiCB('0','0','','0','登录成功','QQJay')`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.LyricBase = srv.URL
	p.qqLoginEP = srv.URL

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

	// Test QQ QR login -> SCANNED -> SUCCEEDED -> RefreshAccount.
	st, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_qq"),
	}.Build())
	if err != nil || len(st.GetStep().GetQr().GetImagePng()) == 0 {
		t.Fatalf("StartAccountLogin qr_qq = %+v, err=%v", st, err)
	}
	p1, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_qq"),
		State:    proto.String(st.GetStep().GetState()),
	}.Build())
	if err != nil || p1.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SCANNED {
		t.Fatalf("Poll1 = %+v, err=%v", p1, err)
	}
	p2, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_qq"),
		State:    proto.String(p1.GetStep().GetState()),
	}.Build())
	if err != nil || p2.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("Poll2 = %+v, err=%v", p2, err)
	}
	ref, err := p.RefreshAccount(t.Context(), pluginv1.RefreshAccountRequest_builder{
		Provider:       proto.String("qq"),
		CredentialJson: proto.String(p2.GetStep().GetResult().GetCredentialJson()),
	}.Build())
	if err != nil || !strings.Contains(ref.GetCredentialJson(), "refreshed_key_999") {
		t.Fatalf("RefreshAccount = %+v, err=%v", ref, err)
	}
}

func TestQQMusicWeChatQRLoginFlow(t *testing.T) {
	var wxPolls atomic.Int32
	var sawLast404 atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/connect/qrconnect":
			_, _ = w.Write([]byte(`<html><img src="/connect/qrcode/wx-uuid-42"/></html>`))
		case "/connect/qrcode/wx-uuid-42":
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nwx-qr"))
		case "/connect/l/qrconnect":
			if r.URL.Query().Get("uuid") != "wx-uuid-42" {
				http.Error(w, "bad uuid", http.StatusBadRequest)
				return
			}
			switch wxPolls.Add(1) {
			case 1:
				_, _ = w.Write([]byte(`window.wx_errcode=408;window.wx_code='';`))
			case 2:
				_, _ = w.Write([]byte(`window.wx_errcode=404;window.wx_code='';`))
			default:
				if r.URL.Query().Get("last") == "404" {
					sawLast404.Store(true)
				}
				_, _ = w.Write([]byte(`window.wx_errcode=405;window.wx_code='wx_auth_code_999';`))
			}
		case "/cgi-bin/musicu.fcg":
			http.SetCookie(w, &http.Cookie{Name: "qm_keyst", Value: "Q_H_L_wx_key_777"})
			_, _ = w.Write([]byte(`{
				"code": 0,
				"req": {
					"code": 0,
					"data": {
						"str_musicid": "998877",
						"musickey": "Q_H_L_wx_key_777",
						"refresh_key": "rk_1",
						"refresh_token": "rt_1",
						"nick": "WeChatListener",
						"logo": "https://img.example/wx.png",
						"keyExpiresIn": 86400
					}
				},
				"req_0": {"code": 0, "data": {"map_user": {"998877": {"nick": "WeChatListener", "headurl": "https://img.example/wx.png", "greenvip": 1}}}}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.wxOpenEP = srv.URL
	p.wxLpEP = srv.URL

	st, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_wechat"),
	}.Build())
	if err != nil || len(st.GetStep().GetQr().GetImagePng()) == 0 {
		t.Fatalf("StartAccountLogin qr_wechat = %+v, err=%v", st, err)
	}
	// Poll 1: 408 -> PENDING
	p1, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_wechat"),
		State:    proto.String(st.GetStep().GetState()),
	}.Build())
	if err != nil || p1.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING {
		t.Fatalf("Poll1 = %+v, err=%v", p1, err)
	}
	// Poll 2: 404 -> SCANNED (stores last=404 in state)
	p2, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_wechat"),
		State:    proto.String(p1.GetStep().GetState()),
	}.Build())
	if err != nil || p2.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SCANNED {
		t.Fatalf("Poll2 = %+v, err=%v", p2, err)
	}
	// Poll 3: passes &last=404 -> 405 + wx_code -> music.login.LoginServer.Login -> SUCCEEDED
	p3, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_wechat"),
		State:    proto.String(p2.GetStep().GetState()),
	}.Build())
	if err != nil || p3.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("Poll3 = %+v, err=%v", p3, err)
	}
	if !sawLast404.Load() {
		t.Fatalf("expected Poll3 after 404 to include &last=404 query param")
	}
	if got := p3.GetStep().GetResult().GetProfile().GetDisplayName(); got != "WeChatListener" {
		t.Fatalf("got profile name = %q, want = %q", got, "WeChatListener")
	}
	if got := p3.GetStep().GetResult().GetCredentialJson(); !strings.Contains(got, "Q_H_L_wx_key_777") {
		t.Fatalf("got credential = %s, want musickey Q_H_L_wx_key_777", got)
	}
}

func TestQQMusicQQQROAuthExchangeFlow(t *testing.T) {
	var sawCheckSig, sawAuthorize, sawQQLogin atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ptqrshow":
			http.SetCookie(w, &http.Cookie{Name: "qrsig", Value: "sig-oauth-123"})
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nqq-qr"))
		case "/ptqrlogin":
			_, _ = w.Write([]byte(`ptuiCB('0','0','` + srv.URL + `/check_sig?pttype=1','0','登录成功','QQOAuthUser')`))
		case "/check_sig":
			sawCheckSig.Store(true)
			http.SetCookie(w, &http.Cookie{Name: "p_skey", Value: "pskey_test_abc"})
			http.SetCookie(w, &http.Cookie{Name: "uin", Value: "o556677"})
			w.Header().Set("Location", srv.URL+"/oauth2.0/login_jump")
			w.WriteHeader(http.StatusFound)
		case "/oauth2.0/authorize":
			if !strings.Contains(r.Header.Get("Cookie"), "p_skey=pskey_test_abc") {
				http.Error(w, "missing p_skey cookie", http.StatusBadRequest)
				return
			}
			_ = r.ParseForm()
			if r.FormValue("client_id") != "100497308" || r.FormValue("g_tk") == "" {
				http.Error(w, "bad authorize form", http.StatusBadRequest)
				return
			}
			sawAuthorize.Store(true)
			w.Header().Set("Location", "https://y.qq.com/portal/wx_redirect.html?login_type=1&surl=https://y.qq.com/&code=qq_oauth_code_888")
			w.WriteHeader(http.StatusFound)
		case "/cgi-bin/musicu.fcg":
			sawQQLogin.Store(true)
			_, _ = w.Write([]byte(`{
				"code": 0,
				"req": {
					"code": 0,
					"data": {
						"str_musicid": "556677",
						"musickey": "Q_H_L_qq_key_888",
						"refresh_key": "rk_qq",
						"refresh_token": "rt_qq",
						"nick": "QQOAuthUser",
						"logo": "https://img.example/qq.png",
						"keyExpiresIn": 604800
					}
				},
				"req_0": {"code": 0, "data": {"map_user": {"556677": {"nick": "QQOAuthUser", "headurl": "https://img.example/qq.png", "supervip": 1}}}}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.qqLoginEP = srv.URL
	p.qqGraphEP = srv.URL

	st, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_qq"),
	}.Build())
	if err != nil {
		t.Fatalf("StartAccountLogin qr_qq err=%v", err)
	}
	res, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("qq"),
		Method:   proto.String("qr_qq"),
		State:    proto.String(st.GetStep().GetState()),
	}.Build())
	if err != nil || res.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("PollAccountLogin qr_qq = %+v, err=%v", res, err)
	}
	if !sawCheckSig.Load() || !sawAuthorize.Load() || !sawQQLogin.Load() {
		t.Fatalf("expected check_sig=%v authorize=%v qqLogin=%v all true", sawCheckSig.Load(), sawAuthorize.Load(), sawQQLogin.Load())
	}
	if got := res.GetStep().GetResult().GetProfile().GetTier(); got != "SVIP" {
		t.Fatalf("got tier = %q, want SVIP", got)
	}
	if got := res.GetStep().GetResult().GetCredentialJson(); !strings.Contains(got, "Q_H_L_qq_key_888") {
		t.Fatalf("got credential = %s, want Q_H_L_qq_key_888", got)
	}
}

func TestQQMusicVerifyWeChatHomepageProfile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/musicu.fcg":
			// Simulate userInfoServer returning empty map_user for a 64-bit WeChat musicid.
			_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{}},"req_1":{"code":0,"data":{}}}`))
		case "/rsc/fcgi-bin/fcg_get_profile_homepage.fcg":
			_, _ = w.Write([]byte(`{
				"code": 0,
				"data": {
					"creator": {
						"nick": "微信音乐人",
						"headpic": "http://thirdwx.qlogo.cn/mmopen/avatar.jpg",
						"lvinfo": [
							{"iconurl": "https://y.qq.com/music/icon/v1/h5/nsvip6.png"}
						]
					}
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.LyricBase = srv.URL

	resp, err := p.VerifyAccount(t.Context(), pluginv1.VerifyAccountRequest_builder{
		Provider:       proto.String("qq"),
		CredentialJson: proto.String(`{"cookie":"uin=1152921504963077137; qm_keyst=Q_H_L_wx; login_type=2","uin":"1152921504963077137","musickey":"Q_H_L_wx","login_type":"wechat"}`),
	}.Build())
	if err != nil {
		t.Fatalf("VerifyAccount err=%v", err)
	}
	if resp.GetStatus() != pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED {
		t.Fatalf("got status = %v, want CONNECTED", resp.GetStatus())
	}
	if got := resp.GetProfile().GetDisplayName(); got != "微信音乐人" {
		t.Fatalf("got name = %q, want 微信音乐人", got)
	}
	if got := resp.GetProfile().GetAvatarUrl(); got != "https://thirdwx.qlogo.cn/mmopen/avatar.jpg" {
		t.Fatalf("got avatar = %q, want https avatar", got)
	}
	if got := resp.GetProfile().GetTier(); got != "SVIP" {
		t.Fatalf("got tier = %q, want SVIP", got)
	}
}

func TestQQMusicStreamUsesUrlGetVkeyMediaMidAndHTTPS(t *testing.T) {
	var sawDetail, sawURLGetVkey atomic.Bool
	var gotFilename string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cgi-bin/musicu.fcg" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		req0, _ := body["req_0"].(map[string]any)
		method, _ := req0["method"].(string)
		switch method {
		case "get_song_detail_yqq":
			sawDetail.Store(true)
			_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"track_info":{"mid":"song001","file":{"media_mid":"media999"}}}}}`))
		case "UrlGetVkey":
			sawURLGetVkey.Store(true)
			param, _ := req0["param"].(map[string]any)
			if fns, ok := param["filename"].([]any); ok && len(fns) > 0 {
				gotFilename, _ = fns[0].(string)
			}
			_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"sip":["http://ws.stream.qqmusic.qq.com/","http://isure.stream.qqmusic.qq.com/"],"midurlinfo":[{"songmid":"song001","wifiurl":"F000song001media999.flac?vkey=ok","purl":"fallback.flac"}]}}}`))
		default:
			http.Error(w, "unexpected method "+method, http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.Cookie = "uin=12345; qm_keyst=key_abc"

	resp, err := p.GetMusicStream(t.Context(), pluginv1.GetMusicStreamRequest_builder{
		TrackId: proto.String("song001"),
		Quality: proto.String("lossless"),
	}.Build())
	if err != nil {
		t.Fatalf("GetMusicStream err=%v", err)
	}
	if !sawDetail.Load() || !sawURLGetVkey.Load() {
		t.Fatalf("expected get_song_detail_yqq and UrlGetVkey calls, got detail=%v vkey=%v", sawDetail.Load(), sawURLGetVkey.Load())
	}
	if got, want := gotFilename, "F000song001media999.flac"; got != want {
		t.Fatalf("got filename = %q, want %q", got, want)
	}
	if got, want := resp.GetUrl(), "https://isure.stream.qqmusic.qq.com/F000song001media999.flac?vkey=ok"; got != want {
		t.Fatalf("got url = %q, want %q", got, want)
	}
	if got := resp.GetHeaders()["User-Agent"]; got != "Mozilla/5.0" {
		t.Fatalf("got User-Agent = %q, want Mozilla/5.0", got)
	}
}

func TestQQMusicDownloadLyricsIncludesTranslationFallback(t *testing.T) {
	lyricB64 := base64.StdEncoding.EncodeToString([]byte("[00:10.00]Hello world\n[00:15.00]Stay with me"))
	transB64 := base64.StdEncoding.EncodeToString([]byte("[00:10.00]你好世界\n[00:15.00]留在我身边"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lyric/fcgi-bin/fcg_query_lyric_new.fcg":
			_, _ = w.Write([]byte(`{"lyric":"` + lyricB64 + `","trans":""}`))
		case "/cgi-bin/musicu.fcg":
			_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"trans":"` + transB64 + `"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.LyricBase = srv.URL

	dl, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("song001")}.Build())
	if err != nil {
		t.Fatalf("DownloadLyrics err=%v", err)
	}
	if !strings.Contains(dl.GetContent(), "Hello world") {
		t.Fatalf("got content = %q, want Hello world", dl.GetContent())
	}
	if !strings.Contains(dl.GetTranslation(), "你好世界") {
		t.Fatalf("got translation = %q, want 你好世界", dl.GetTranslation())
	}
}

func TestQQMusicSavedPlaylistsParsesNameAndLogoFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rsc/fcgi-bin/fcg_get_profile_homepage.fcg":
			_, _ = w.Write([]byte(`{"code":0,"data":{"creator":{"encrypt_uin":"enc_123"}}}`))
		case "/fav/fcgi-bin/fcg_get_profile_order_asset.fcg":
			_, _ = w.Write([]byte(`{"code":0,"data":{"albumlist":[]}}`))
		case "/cgi-bin/musicu.fcg":
			body := make([]byte, 4096)
			n, _ := r.Body.Read(body)
			reqStr := string(body[:n])
			switch {
			case strings.Contains(reqStr, "GetPlaylistByUin"):
				_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"v_playlist":[]}}}`))
			case strings.Contains(reqStr, "CgiGetPlaylistFavInfo"):
				_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"hasmore":0,"v_list":[{"tid":901,"name":"深夜电台","logo":"http://p.qpic.cn/music_cover/abc/300","song_cnt":42},{"tid":902,"dirName":"粤语精选","picurl":"https://y.gtimg.cn/cover2.jpg","songnum":18}]}}}`))
			default:
				_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{}}}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.LyricBase = srv.URL
	p.cfg.Cookie = "uin=12345; qm_keyst=testkey"

	lib, err := p.GetMusicUserLibrary(t.Context(), &pluginv1.GetMusicUserLibraryRequest{})
	if err != nil {
		t.Fatalf("GetMusicUserLibrary err=%v", err)
	}
	if got, want := len(lib.GetSavedPlaylists()), 2; got != want {
		t.Fatalf("got saved playlists count = %d, want %d", got, want)
	}
	p0 := lib.GetSavedPlaylists()[0]
	if got, want := p0.GetName(), "深夜电台"; got != want {
		t.Fatalf("got p0.Name = %q, want %q", got, want)
	}
	if got, want := p0.GetImageUrl(), "https://p.qpic.cn/music_cover/abc/300"; got != want {
		t.Fatalf("got p0.ImageUrl = %q, want %q", got, want)
	}
	if got, want := p0.GetTrackCount(), int32(42); got != want {
		t.Fatalf("got p0.TrackCount = %d, want %d", got, want)
	}
	p1 := lib.GetSavedPlaylists()[1]
	if got, want := p1.GetName(), "粤语精选"; got != want {
		t.Fatalf("got p1.Name = %q, want %q", got, want)
	}
	if got, want := p1.GetImageUrl(), "https://y.gtimg.cn/cover2.jpg"; got != want {
		t.Fatalf("got p1.ImageUrl = %q, want %q", got, want)
	}
}

func TestQQMusicSearchLyricsSmartboxAndTitleFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/splcloud/fcgi-bin/smartbox_new.fcg" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("key") {
		case "Golden HUNTR/X":
			_, _ = w.Write([]byte(`{"code":0,"data":{"song":{"itemlist":[]}}}`))
		case "Golden":
			_, _ = w.Write([]byte(`{"code":0,"data":{"song":{"itemlist":[{"mid":"0008hVbW4I1Z2G","name":"Golden","singer":"HUNTR/X/EJAE"}]}}}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":{"song":{"itemlist":[]}}}`))
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.cfg.APIBase = srv.URL
	p.cfg.LyricBase = srv.URL

	resp, err := p.SearchLyrics(t.Context(), pluginv1.SearchLyricsRequest_builder{
		Name:    proto.String("Golden"),
		Artists: []string{"HUNTR/X", "EJAE"},
	}.Build())
	if err != nil {
		t.Fatalf("SearchLyrics err = %v", err)
	}
	if got, want := len(resp.GetLyrics()), 1; got != want {
		t.Fatalf("got lyrics count = %d, want %d", got, want)
	}
	if got, want := resp.GetLyrics()[0].GetId(), "0008hVbW4I1Z2G"; got != want {
		t.Fatalf("got mid = %q, want %q", got, want)
	}
}

func TestCheckQQMusicuWriteInnerDataErrors(t *testing.T) {
	if err := checkQQMusicuWrite([]byte(`{"code":0,"req":{"code":0,"data":{"code":0,"ret":0}}}`)); err != nil {
		t.Fatalf("expected nil on success, got %v", err)
	}
	if err := checkQQMusicuWrite([]byte(`{"code":0,"req":{"code":0,"data":{"ret":-100,"msg":"duplicate playlist"}}}`)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("inner data.ret error = %v (code %v), want FailedPrecondition", err, connect.CodeOf(err))
	}
	if err := checkQQMusicuWrite([]byte(`{"code":0,"req":{"code":0,"data":{"subCode":200001}}}`)); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("inner data.subCode auth error = %v (code %v), want Unauthenticated", err, connect.CodeOf(err))
	}
}

package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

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

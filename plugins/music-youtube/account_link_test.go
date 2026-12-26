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

func TestYouTubeAccountLinkDeviceCodeCookiesAndRefresh(t *testing.T) {
	var tokenCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/device/code":
			_, _ = w.Write([]byte(`{"device_code":"dev-1","user_code":"ABCD-EFGH","verification_url":"https://www.google.com/device","interval":5}`))
		case "/token":
			if tokenCalls.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
			} else {
				_, _ = w.Write([]byte(`{"access_token":"ya29.test","refresh_token":"1//ref","expires_in":3600}`))
			}
		case "/account/account_menu":
			_, _ = w.Write([]byte(`{"actions":[{"openPopupAction":{"popup":{"multiPageMenuRenderer":{"header":{"activeAccountHeaderRenderer":{"accountName":{"simpleText":"YT Listener"},"channelHandle":{"simpleText":"@ytlistener"},"accountPhoto":{"thumbnails":[{"url":"https://yt3.ggpht.com/a.jpg"}]}}}}}}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.oauthEP = srv.URL
	p.innertubeEP = srv.URL
	p.bgutilOverride = "http://127.0.0.1:4416"
	p.cfg.OAuthClientID = "test-client-id"
	p.cfg.OAuthClientSecret = "test-client-secret"

	start, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("youtube"),
		Method:   proto.String("device_code"),
	}.Build())
	if err != nil || start.GetStep().GetDeviceCode().GetUserCode() != "ABCD-EFGH" {
		t.Fatalf("StartAccountLogin device_code = %+v, err=%v", start, err)
	}
	p1, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("youtube"),
		Method:   proto.String("device_code"),
		State:    proto.String(start.GetStep().GetState()),
	}.Build())
	if err != nil || p1.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING {
		t.Fatalf("Poll1 = %+v, err=%v", p1, err)
	}
	p2, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("youtube"),
		Method:   proto.String("device_code"),
		State:    proto.String(p1.GetStep().GetState()),
	}.Build())
	if err != nil || p2.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED || p2.GetStep().GetResult().GetProfile().GetDisplayName() != "YT Listener" {
		t.Fatalf("Poll2 = %+v, err=%v", p2, err)
	}

	ver, err := p.VerifyAccount(t.Context(), pluginv1.VerifyAccountRequest_builder{
		Provider:       proto.String("youtube"),
		CredentialJson: proto.String(p2.GetStep().GetResult().GetCredentialJson()),
	}.Build())
	if err != nil || ver.GetStatus() != pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED || len(ver.GetDiagnostics()) < 3 {
		t.Fatalf("VerifyAccount = %+v, err=%v", ver, err)
	}

	// Test cookies.txt import validation.
	cookiesTxt := "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1999999999\tSAPISID\tabc123\n"
	ans, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("youtube"),
		Method:   proto.String("cookies_txt"),
		PromptId: proto.String("cookies_txt"),
		Value:    proto.String(cookiesTxt),
	}.Build())
	if err != nil || ans.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED || !strings.Contains(ans.GetStep().GetResult().GetCredentialJson(), "SAPISID") {
		t.Fatalf("AnswerAccountLogin cookies_txt = %+v, err=%v", ans, err)
	}
}

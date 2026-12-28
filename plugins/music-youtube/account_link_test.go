package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

func TestYouTubeSmartPasteCURLAndCookieHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/account/account_menu" {
			if !strings.HasPrefix(r.Header.Get("Authorization"), "SAPISIDHASH ") {
				t.Errorf("missing SAPISIDHASH header, got %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"actions":[{"openPopupAction":{"popup":{"multiPageMenuRenderer":{"header":{"activeAccountHeaderRenderer":{"accountName":{"simpleText":"CURL User"},"channelHandle":{"simpleText":"@curluser"}}}}}}}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.innertubeEP = srv.URL

	cases := []struct {
		name  string
		input string
	}{
		{
			name: "chrome_curl_b_flag_multiline",
			input: "curl 'https://music.youtube.com/youtubei/v1/browse?prettyPrint=false' \\\n" +
				"  -H 'accept: */*' \\\n" +
				"  -b 'PREF=tz=Asia.Shanghai; SAPISID=abc123; __Secure-3PAPISID=sec999' \\\n" +
				"  -H 'origin: https://music.youtube.com'",
		},
		{
			name:  "firefox_curl_header_cookie",
			input: `curl 'https://music.youtube.com/' -H "Cookie: VISITOR_INFO1_LIVE=xyz; SAPISID=abc123"`,
		},
		{
			name:  "raw_cookie_header",
			input: "Cookie: PREF=hl=zh-CN; __Secure-3PAPISID=sec999; HSID=123",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ans, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
				Provider: proto.String("youtube"),
				Method:   proto.String("cookies_txt"),
				PromptId: proto.String("cookies_txt"),
				Value:    proto.String(tc.input),
			}.Build())
			if err != nil {
				t.Fatalf("AnswerAccountLogin err = %v", err)
			}
			if got, want := ans.GetStep().GetStatus(), pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED; got != want {
				t.Fatalf("got status = %v (err=%q), want %v", got, ans.GetStep().GetError(), want)
			}
			if got, want := ans.GetStep().GetResult().GetProfile().GetDisplayName(), "CURL User"; got != want {
				t.Fatalf("got displayName = %q, want %q", got, want)
			}
			// Normalized output must be valid Netscape cookies.txt for yt-dlp compatibility.
			if !strings.Contains(ans.GetStep().GetResult().GetCredentialJson(), "# Netscape HTTP Cookie File") {
				t.Fatalf("expected normalized Netscape cookies in credential JSON")
			}
		})
	}
}

func TestYouTubeBrowserImport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stub uses /bin/sh")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/account/account_menu" {
			_, _ = w.Write([]byte(`{"actions":[{"openPopupAction":{"popup":{"multiPageMenuRenderer":{"header":{"activeAccountHeaderRenderer":{"accountName":{"simpleText":"Chrome Listener"},"channelHandle":{"simpleText":"@chromelistener"}}}}}}}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	// Fake yt-dlp binary that writes a Netscape cookie jar (including an unrelated domain
	// to verify domain filtering) and exits 2 just like real yt-dlp with no URL.
	fakeYtDlp := filepath.Join(t.TempDir(), "yt-dlp")
	script := `#!/bin/sh
out=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--cookies" ]; then
    shift
    out="$1"
  fi
  shift
done
cat > "$out" <<'EOF'
# Netscape HTTP Cookie File
.bank.example.com	TRUE	/	TRUE	1999999999	SESSION	secret-bank-token
.youtube.com	TRUE	/	TRUE	1999999999	__Secure-3PAPISID	chrome-sap-777
.google.com	TRUE	/	TRUE	1999999999	SID	google-sid-1
EOF
exit 2
`
	if err := os.WriteFile(fakeYtDlp, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	p := newPlugin()
	p.httpClient = srv.Client()
	p.innertubeEP = srv.URL
	p.cfg.YtDlpPath = fakeYtDlp

	start, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("youtube"),
		Method:   proto.String("browser_import"),
	}.Build())
	if err != nil || start.GetStep().GetPrompt().GetId() != "browser" {
		t.Fatalf("StartAccountLogin browser_import = %+v, err=%v", start, err)
	}

	ans, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("youtube"),
		Method:   proto.String("browser_import"),
		PromptId: proto.String("browser"),
		Value:    proto.String("chrome"),
	}.Build())
	if err != nil {
		t.Fatalf("AnswerAccountLogin browser_import err = %v", err)
	}
	if got, want := ans.GetStep().GetStatus(), pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED; got != want {
		t.Fatalf("got status = %v (err=%q), want %v", got, ans.GetStep().GetError(), want)
	}
	credJSON := ans.GetStep().GetResult().GetCredentialJson()
	if strings.Contains(credJSON, "bank.example.com") || strings.Contains(credJSON, "secret-bank-token") {
		t.Fatalf("non-YouTube cookie leaked into credential JSON")
	}
	if !strings.Contains(credJSON, "chrome-sap-777") {
		t.Fatalf("expected YouTube SAPISID cookie in credential JSON")
	}

	// Reject shell injection / unsupported browser names.
	bad, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("youtube"),
		Method:   proto.String("browser_import"),
		PromptId: proto.String("browser"),
		Value:    proto.String("--exec=id"),
	}.Build())
	if err != nil || bad.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED {
		t.Fatalf("expected invalid browser to fail cleanly, got %+v, err=%v", bad, err)
	}
}

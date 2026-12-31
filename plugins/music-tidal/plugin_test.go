package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestTidalDeviceAuthAndLosslessStream(t *testing.T) {
	btsManifest := base64.StdEncoding.EncodeToString([]byte(`{"mimeType":"audio/flac","codecs":"flac","urls":["https://sp-pr-cf.audio.tidal.com/track.flac"]}`))
	dashSegmented := base64.StdEncoding.EncodeToString([]byte(`<MPD><Period><AdaptationSet><Representation codecs="flac"><SegmentTemplate media="seg$Number$.m4s"/></Representation></AdaptationSet></Period></MPD>`))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth2/device_authorization":
			_, _ = w.Write([]byte(`{"deviceCode":"dev-1","userCode":"ABCD-EFGH","verificationUriComplete":"link.tidal.com/ABCD-EFGH","expiresIn":300,"interval":3}`))
		case "/v1/oauth2/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-1","refresh_token":"ref-1","expires_in":3600,"user":{"userId":42,"username":"audiophile","countryCode":"US"}}`))
		case "/v1/search":
			_, _ = w.Write([]byte(`{"tracks":{"items":[{"id":777,"title":"Hotel California","duration":391,"audioQuality":"HI_RES_LOSSLESS","artist":{"id":10,"name":"Eagles"},"album":{"id":20,"title":"Hotel California","cover":"aa-bb-cc","releaseDate":"1976-12-08"}}]}}`))
		case "/v1/tracks/777/playbackinfopostpaywall":
			if r.URL.Query().Get("audioquality") == "HI_RES_LOSSLESS" {
				// Return segmented-only DASH so we test automatic fallback to LOSSLESS BTS FLAC.
				_, _ = w.Write([]byte(`{"trackId":777,"audioQuality":"HI_RES_LOSSLESS","manifestMimeType":"application/dash+xml","manifest":"` + dashSegmented + `"}`))
				return
			}
			_, _ = w.Write([]byte(`{"trackId":777,"audioQuality":"LOSSLESS","manifestMimeType":"application/vnd.tidal.bts","manifest":"` + btsManifest + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.authBase = srv.URL
	p.apiBase = srv.URL
	_, err := p.Configure(t.Context(), pluginv1.ConfigureRequest_builder{
		ConfigJson: proto.String(`{"client_id":"cid","client_secret":"csec","country_code":"US","max_quality":"HI_RES_LOSSLESS"}`),
	}.Build())
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// 1. Device-code OAuth start + poll.
	start, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("tidal"),
		Method:   proto.String("device_code"),
	}.Build())
	if err != nil || start.GetStep().GetDeviceCode().GetUserCode() != "ABCD-EFGH" {
		t.Fatalf("StartAccountLogin = %v (err=%v)", start, err)
	}
	poll, err := p.PollAccountLogin(t.Context(), pluginv1.PollAccountLoginRequest_builder{
		Provider: proto.String("tidal"),
		Method:   proto.String("device_code"),
		State:    proto.String(start.GetStep().GetState()),
	}.Build())
	if err != nil || poll.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("PollAccountLogin = %v (err=%v)", poll, err)
	}
	var cred tidalCredential
	if err := json.Unmarshal([]byte(poll.GetStep().GetResult().GetCredentialJson()), &cred); err != nil {
		t.Fatalf("unmarshal cred: %v", err)
	}
	p.testCred = &cred

	// 2. Search + Lossless stream fallback from segmented DASH to BTS FLAC.
	search, err := p.SearchMusicPlatform(t.Context(), pluginv1.SearchMusicPlatformRequest_builder{
		Query: proto.String("Hotel California"),
		Kind:  proto.String("tracks"),
	}.Build())
	if err != nil || len(search.GetTracks()) != 1 || search.GetTracks()[0].GetQualityHint() != "hires" {
		t.Fatalf("SearchMusicPlatform = %v (err=%v)", search, err)
	}
	stream, err := p.GetMusicStream(t.Context(), pluginv1.GetMusicStreamRequest_builder{
		TrackId: proto.String("777"),
		Quality: proto.String("hires"),
	}.Build())
	if err != nil || stream.GetFormat() != "flac" || stream.GetQuality() != "lossless" {
		t.Fatalf("GetMusicStream = %v (err=%v)", stream, err)
	}
}

func TestTidalBuildTimeDefaultOAuthFallback(t *testing.T) {
	p := newPlugin()
	p.defaultClientID = "build-cid"
	p.defaultClientSecret = "build-csec"

	// Empty plugin config falls back to build-time injected credentials.
	if cid, csec := p.oauthClient(); cid != "build-cid" || csec != "build-csec" {
		t.Fatalf("fallback oauthClient = (%q, %q), want (build-cid, build-csec)", cid, csec)
	}

	// Explicit plugin config overrides build-time defaults.
	_, err := p.Configure(t.Context(), pluginv1.ConfigureRequest_builder{
		ConfigJson: proto.String(`{"client_id":"cfg-cid","client_secret":"cfg-csec"}`),
	}.Build())
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if cid, csec := p.oauthClient(); cid != "cfg-cid" || csec != "cfg-csec" {
		t.Fatalf("override oauthClient = (%q, %q), want (cfg-cid, cfg-csec)", cid, csec)
	}
}

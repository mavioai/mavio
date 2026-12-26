package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestMusicDiscoverAccountLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1/validate-token":
			if r.Header.Get("Authorization") == "Token good-token" {
				_, _ = w.Write([]byte(`{"valid":true,"user_name":"melophile"}`))
			} else {
				_, _ = w.Write([]byte(`{"valid":false}`))
			}
		case "/2.0/":
			switch r.URL.Query().Get("method") {
			case "auth.getToken":
				_, _ = w.Write([]byte(`{"token":"lfm-tok-1"}`))
			case "auth.getSession":
				_, _ = w.Write([]byte(`{"session":{"name":"lfm_user","key":"lfm-sk-999"}}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.lbBase = srv.URL
	p.lastfmBase = srv.URL + "/2.0/"
	p.cfg.LastfmAPIKey = "k"
	p.cfg.LastfmAPISecret = "s"

	ans, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("listenbrainz"),
		Method:   proto.String("token"),
		PromptId: proto.String("token"),
		Value:    proto.String("good-token"),
	}.Build())
	if err != nil || ans.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED || ans.GetStep().GetResult().GetProfile().GetDisplayName() != "melophile" {
		t.Fatalf("ListenBrainz answer = %+v, err=%v", ans, err)
	}

	lfmStart, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("lastfm"),
		Method:   proto.String("oauth_url"),
	}.Build())
	if err != nil || lfmStart.GetStep().GetUrl().GetUrl() == "" {
		t.Fatalf("Last.fm start = %+v, err=%v", lfmStart, err)
	}
	lfmDone, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("lastfm"),
		Method:   proto.String("oauth_url"),
		State:    proto.String(lfmStart.GetStep().GetState()),
		PromptId: proto.String("confirm"),
		Value:    proto.String("ok"),
	}.Build())
	if err != nil || lfmDone.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED || lfmDone.GetStep().GetResult().GetProfile().GetDisplayName() != "lfm_user" {
		t.Fatalf("Last.fm answer = %+v, err=%v", lfmDone, err)
	}
}

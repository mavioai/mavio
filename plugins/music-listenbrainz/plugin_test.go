package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestListenBrainzAccountLinkAndFreshReleases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1/validate-token":
			if r.Header.Get("Authorization") == "Token good-tok" {
				_, _ = w.Write([]byte(`{"valid":true,"user_name":"alice"}`))
				return
			}
			_, _ = w.Write([]byte(`{"valid":false}`))
		case "/1/explore/fresh-releases/":
			_, _ = w.Write([]byte(`{"payload":{"releases":[{"release_mbid":"r1","release_name":"Fresh LP","artist_credit_name":"Artist","release_date":"2026-01-01","total_listen_count":42}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.lbBase = srv.URL

	ans, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("listenbrainz"),
		Method:   proto.String("token"),
		Value:    proto.String("good-tok"),
	}.Build())
	if err != nil {
		t.Fatalf("AnswerAccountLogin: %v", err)
	}
	if ans.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("status = %v, want SUCCEEDED", ans.GetStep().GetStatus())
	}

	disc, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("lb_fresh_releases")}.Build())
	if err != nil || len(disc.GetTitles()) != 1 {
		t.Fatalf("Discover fresh releases: got = %d (%v), want = 1", len(disc.GetTitles()), err)
	}
}

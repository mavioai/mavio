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
		case "/1/stats/sitewide/recordings":
			_, _ = w.Write([]byte(`{"payload":{"recordings":[{"track_name":"SWIM","artist_name":"BTS","recording_mbid":"rec-1","listen_count":1000}]}}`))
		case "/1/explore/fresh-releases/":
			if got := r.URL.Query().Get("sort"); got != "release_date" {
				http.Error(w, `{"code":400,"error":"bad sort"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"payload":{"releases":[{"release_mbid":"r2","release_name":"Quiet LP","artist_credit_name":"Indie","release_date":"2026-01-02","listen_count":1},{"release_mbid":"r1","release_name":"Fresh LP","artist_credit_name":"Artist","release_date":"2026-01-01","listen_count":42}]}}`))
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

	top, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("lb_top_tracks")}.Build())
	if err != nil || len(top.GetTitles()) != 1 || top.GetTitles()[0].GetName() != "BTS - SWIM" {
		t.Fatalf("Discover top tracks: got = %v (%v)", top, err)
	}

	disc, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("lb_fresh_releases")}.Build())
	if err != nil || len(disc.GetTitles()) != 2 {
		t.Fatalf("Discover fresh releases: got = %d (%v), want = 2", len(disc.GetTitles()), err)
	}
	if got, want := disc.GetTitles()[0].GetName(), "Artist - Fresh LP"; got != want {
		t.Fatalf("expected top listened release first, got %q, want %q", got, want)
	}
}

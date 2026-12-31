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
			_, _ = w.Write([]byte(`{"payload":{"recordings":[{"track_name":"SWIM","artist_name":"BTS","recording_mbid":"rec-1","release_mbid":"rel-1","listen_count":1000},{"track_name":"SWIM","artist_name":"BTS","recording_mbid":"rec-1","release_mbid":"rel-2","listen_count":500},{"track_name":"Love is Blind","artist_name":"CODE KUNST","recording_mbid":"","release_mbid":"","listen_count":900}]}}`))
		case "/1/explore/fresh-releases/":
			if got := r.URL.Query().Get("sort"); got != "release_date" {
				http.Error(w, `{"code":400,"error":"bad sort"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"payload":{"releases":[{"release_mbid":"r4","release_name":"Volume 83","artist_credit_name":"Adventures in Odyssey","release_date":"2026-01-04","release_group_primary_type":"Album","release_group_secondary_type":"Audio drama","listen_count":500},{"release_mbid":"r3","release_name":"Radio Drama","artist_credit_name":"Odyssey","release_date":"2026-01-03","release_group_primary_type":"Album","release_group_secondary_type_list":["Audio drama"],"listen_count":999},{"release_mbid":"r2","release_name":"Quiet LP","artist_credit_name":"Indie","release_date":"2026-01-02","release_group_primary_type":"Album","listen_count":1},{"release_mbid":"r1","release_name":"Fresh LP","artist_credit_name":"Artist","release_date":"2026-01-01","release_group_primary_type":"Album","listen_count":42}]}}`))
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
	if err != nil || len(top.GetTitles()) != 2 || top.GetTitles()[0].GetName() != "BTS - SWIM" {
		t.Fatalf("Discover top tracks: got = %d %v (%v), want 2 deduplicated tracks", len(top.GetTitles()), top.GetTitles(), err)
	}
	if top.GetTitles()[1].GetExternalIds()["listenbrainz"] == "" {
		t.Fatalf("expected fallback listenbrainz ID for recording without MBID")
	}

	disc, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("lb_fresh_releases")}.Build())
	if err != nil || len(disc.GetTitles()) != 2 {
		t.Fatalf("Discover fresh releases: got = %d (%v), want = 2 (audio drama filtered)", len(disc.GetTitles()), err)
	}
	if got, want := disc.GetTitles()[0].GetName(), "Artist - Fresh LP"; got != want {
		t.Fatalf("expected top listened release first, got %q, want %q", got, want)
	}
}

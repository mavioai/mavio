package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestLastfmChartAndScrobble(t *testing.T) {
	var scrobbledTrack string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			switch r.URL.Query().Get("method") {
			case "chart.gettopartists":
				_, _ = w.Write([]byte(`{"artists":{"artist":[{"name":"Radiohead","mbid":"mb-1","listeners":"5000000"}]}}`))
			case "auth.getToken":
				_, _ = w.Write([]byte(`{"token":"tok-123"}`))
			case "auth.getSession":
				_, _ = w.Write([]byte(`{"session":{"name":"alice","key":"sk-xyz"}}`))
			}
		case http.MethodPost:
			_ = r.ParseForm()
			scrobbledTrack = r.FormValue("track")
			_, _ = w.Write([]byte(`{"scrobbles":{"@attr":{"accepted":1}}}`))
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.lastfmBase = srv.URL + "/"
	p.httpClient = srv.Client()
	_, err := p.Configure(context.Background(), pluginv1.ConfigureRequest_builder{
		ConfigJson: proto.String(`{"lastfm_api_key":"k1","lastfm_api_secret":"s1","lastfm_session_key":"sk-def"}`),
	}.Build())
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	disc, err := p.Discover(context.Background(), pluginv1.DiscoverRequest_builder{
		Catalog: proto.String("lastfm_top_artists"),
	}.Build())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if got, want := len(disc.GetTitles()), 1; got != want {
		t.Fatalf("got %d titles, want %d", got, want)
	}
	if got, want := disc.GetTitles()[0].GetName(), "Radiohead"; got != want {
		t.Fatalf("got artist = %q, want %q", got, want)
	}

	startResp, err := p.StartAccountLogin(context.Background(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("lastfm"),
		Method:   proto.String("oauth_url"),
	}.Build())
	if err != nil {
		t.Fatalf("StartAccountLogin: %v", err)
	}
	ansResp, err := p.AnswerAccountLogin(context.Background(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("lastfm"),
		Method:   proto.String("oauth_url"),
		State:    proto.String(startResp.GetStep().GetState()),
		PromptId: proto.String("confirm"),
		Value:    proto.String("ok"),
	}.Build())
	if err != nil {
		t.Fatalf("AnswerAccountLogin: %v", err)
	}
	if got, want := ansResp.GetStep().GetResult().GetProfile().GetDisplayName(), "alice"; got != want {
		t.Fatalf("got profile = %q, want %q", got, want)
	}

	_, err = p.Consume(context.Background(), pluginv1.ConsumeRequest_builder{
		Events: []*pluginv1.Event{
			pluginv1.Event_builder{
				Id:   proto.String("ev-1"),
				Type: proto.String("playback.completed"),
				Attributes: map[string]string{
					"kind":          "track",
					"title":         "Creep",
					"artist":        "Radiohead",
					"album":         "Pablo Honey",
					"play_event_id": "pe-1",
				},
			}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if got, want := scrobbledTrack, "Creep"; got != want {
		t.Fatalf("got scrobbled track = %q, want %q", got, want)
	}

	// Transient Last.fm error code 16 returns CodeUnavailable.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"error":16,"message":"Temporarily unavailable"}`))
	}))
	defer failSrv.Close()
	p.lastfmBase = failSrv.URL + "/"
	p.httpClient = failSrv.Client()
	_, err = p.Consume(context.Background(), pluginv1.ConsumeRequest_builder{
		Events: []*pluginv1.Event{
			pluginv1.Event_builder{
				Id:   proto.String("ev-2"),
				Type: proto.String("playback.completed"),
				Attributes: map[string]string{
					"kind":          "track",
					"title":         "No Surprises",
					"artist":        "Radiohead",
					"play_event_id": "pe-2",
				},
			}.Build(),
		},
	}.Build())
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("got code = %v, want CodeUnavailable", connect.CodeOf(err))
	}
}

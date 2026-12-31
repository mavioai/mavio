package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestListenBrainzPersonalEngine(t *testing.T) {
	var (
		submittedListens  atomic.Int32
		submittedNowPlay  atomic.Int32
		submittedFeedback atomic.Int32
	)
	const (
		plJamsID = "11111111-2222-3333-4444-555555555555"
		plExplID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
		recMBID  = "99999999-8888-7777-6666-555555555555"
		relMBID  = "12345678-1234-1234-1234-1234567890ab"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1/validate-token":
			if r.Header.Get("Authorization") == "Token good-tok" {
				_, _ = w.Write([]byte(`{"valid":true,"user_name":"alice"}`))
				return
			}
			_, _ = w.Write([]byte(`{"valid":false}`))
		case "/1/user/alice/playlists/createdfor":
			_, _ = w.Write([]byte(`{"playlists":[
				{"playlist":{"identifier":"https://listenbrainz.org/playlist/` + plJamsID + `","title":"Weekly Jams for alice","date":"2026-12-28T00:00:00Z","extension":{"https://musicbrainz.org/doc/jspf#playlist":{"additional_metadata":{"algorithm_metadata":{"source_patch":"weekly-jams"}}}}}},
				{"playlist":{"identifier":"https://listenbrainz.org/playlist/` + plExplID + `","title":"Weekly Exploration for alice","date":"2026-12-28T00:00:00Z","extension":{"https://musicbrainz.org/doc/jspf#playlist":{"additional_metadata":{"algorithm_metadata":{"source_patch":"weekly-exploration"}}}}}}
			]}`))
		case "/1/user/alice/playlists":
			_, _ = w.Write([]byte(`{"playlists":[]}`))
		case "/1/playlist/" + plJamsID:
			_, _ = w.Write([]byte(`{"playlist":{"identifier":"https://listenbrainz.org/playlist/` + plJamsID + `","title":"Weekly Jams for alice","creator":"listenbrainz","track":[{"identifier":["https://musicbrainz.org/recording/` + recMBID + `"],"title":"Paranoid Android","creator":"Radiohead","album":"OK Computer","duration":383000,"extension":{"https://musicbrainz.org/doc/jspf#track":{"release_identifier":"https://musicbrainz.org/release/` + relMBID + `","additional_metadata":{"caa_id":12345,"caa_release_mbid":"` + relMBID + `"}}}}]}}`))
		case "/1/stats/user/alice/artists":
			_, _ = w.Write([]byte(`{"payload":{"artists":[{"artist_name":"Radiohead","artist_mbid":"a74b1b7f-71a5-4011-9441-d0b5e4122711","listen_count":120}]}}`))
		case "/1/user/alice/similar-users":
			_, _ = w.Write([]byte(`{"payload":[{"user_name":"bob","similarity":0.88}]}`))
		case "/1/stats/user/bob/recordings":
			_, _ = w.Write([]byte(`{"payload":{"recordings":[{"track_name":"Everything In Its Right Place","artist_name":"Radiohead","recording_mbid":"` + recMBID + `","release_mbid":"` + relMBID + `","caa_id":99,"caa_release_mbid":"` + relMBID + `"}]}}`))
		case "/1/feedback/user/alice/get-feedback":
			_, _ = w.Write([]byte(`{"feedback":[{"recording_mbid":"` + recMBID + `","track_metadata":{"track_name":"Paranoid Android","artist_name":"Radiohead","release_name":"OK Computer"}}]}`))
		case "/1/user/alice/listens":
			_, _ = w.Write([]byte(`{"payload":{"listens":[{"track_metadata":{"track_name":"Paranoid Android","artist_name":"Radiohead","mbid_mapping":{"recording_mbid":"` + recMBID + `"}}}]}}`))
		case "/1/metadata/lookup/":
			_, _ = w.Write([]byte(`{"recording_mbid":"` + recMBID + `","release_mbid":"` + relMBID + `"}`))
		case "/1/submit-listens":
			var body struct {
				ListenType string `json:"listen_type"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body.ListenType {
			case "playing_now":
				submittedNowPlay.Add(1)
			case "single":
				submittedListens.Add(1)
			}
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case "/1/feedback/recording-feedback":
			submittedFeedback.Add(1)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.lbBase = srv.URL

	// Configure fallback token + user for direct testing without host metadata headers.
	_, err := p.Configure(t.Context(), pluginv1.ConfigureRequest_builder{
		ConfigJson: proto.String(`{"listenbrainz_token":"good-tok","listenbrainz_user":"alice"}`),
	}.Build())
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// 1. Account link validation.
	ans, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("listenbrainz"),
		Method:   proto.String("token"),
		Value:    proto.String("good-tok"),
	}.Build())
	if err != nil || ans.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("AnswerAccountLogin failed: %v %v", ans, err)
	}

	// 2. Personalized home returns Weekly Mixes, Music Neighbor (@bob), and Top Artists.
	home, err := p.GetMusicHome(t.Context(), pluginv1.GetMusicHomeRequest_builder{Language: proto.String("zh-CN")}.Build())
	if err != nil {
		t.Fatalf("GetMusicHome: %v", err)
	}
	if got, want := len(home.GetSections()), 3; got != want {
		t.Fatalf("home sections = %d, want %d", got, want)
	}
	if got := home.GetSections()[0].GetPlaylists(); len(got) != 2 {
		t.Fatalf("weekly mixes = %d, want 2", len(got))
	}
	if got := home.GetSections()[1].GetTracks(); len(got) != 1 || got[0].GetTitle() != "Everything In Its Right Place" {
		t.Fatalf("music neighbor tracks = %v", got)
	}

	// 3. Playlist detail resolves semantic "weekly-jams" with exact Cover Art Archive URL.
	pl, err := p.GetMusicPlaylist(t.Context(), pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String("weekly-jams")}.Build())
	if err != nil || len(pl.GetTracks()) != 1 {
		t.Fatalf("GetMusicPlaylist: %v (err=%v)", pl, err)
	}
	if want := "https://coverartarchive.org/release/" + relMBID + "/12345-500.jpg"; pl.GetTracks()[0].GetCoverUrl() != want {
		t.Fatalf("cover = %q, want %q", pl.GetTracks()[0].GetCoverUrl(), want)
	}

	// 4. Two-way Consume: playback.started (playing_now), playback.completed (single + MBID lookup), music.favorite (recording-feedback).
	_, err = p.Consume(t.Context(), pluginv1.ConsumeRequest_builder{
		Events: []*pluginv1.Event{
			pluginv1.Event_builder{
				Id:         proto.String("ev-1"),
				Type:       proto.String("playback.started"),
				Attributes: map[string]string{"kind": "track", "artist": "Radiohead", "title": "Paranoid Android"},
			}.Build(),
			pluginv1.Event_builder{
				Id:         proto.String("ev-2"),
				Type:       proto.String("playback.completed"),
				Attributes: map[string]string{"kind": "track", "artist": "Radiohead", "title": "Paranoid Android", "play_event_id": "pe-1"},
			}.Build(),
			pluginv1.Event_builder{
				Id:         proto.String("ev-3"),
				Type:       proto.String("music.favorite"),
				Attributes: map[string]string{"kind": "track", "artist": "Radiohead", "title": "Paranoid Android", "favorite": "true"},
			}.Build(),
		},
	}.Build())
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if submittedNowPlay.Load() != 1 || submittedListens.Load() != 1 || submittedFeedback.Load() != 1 {
		t.Fatalf("counts = (now=%d, single=%d, feedback=%d), want (1, 1, 1)",
			submittedNowPlay.Load(), submittedListens.Load(), submittedFeedback.Load())
	}
}

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestSpotifyOAuthPKCEHomeLibraryAndStreamDisabled(t *testing.T) {
	accountsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			_ = r.ParseForm()
			switch r.FormValue("grant_type") {
			case "authorization_code":
				if r.FormValue("code") != "auth-code-1" || r.FormValue("code_verifier") == "" {
					http.Error(w, "bad code", http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"access_token":"tok-user-1","refresh_token":"ref-1","expires_in":3600}`))
			case "refresh_token":
				_, _ = w.Write([]byte(`{"access_token":"tok-user-2","expires_in":3600}`))
			case "client_credentials":
				_, _ = w.Write([]byte(`{"access_token":"tok-app-1","expires_in":3600}`))
			}
		}
	}))
	defer accountsSrv.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/me":
			_, _ = w.Write([]byte(`{"id":"u1","display_name":"Alex","product":"premium"}`))
		case "/v1/me/playlists":
			_, _ = w.Write([]byte(`{"items":[{"id":"pl1","name":"Discover Weekly","owner":{"id":"spotify","display_name":"Spotify"},"tracks":{"total":30}},{"id":"pl2","name":"My Mix","owner":{"id":"u1","display_name":"Alex"},"tracks":{"total":12}}]}`))
		case "/v1/me/top/tracks":
			_, _ = w.Write([]byte(`{"items":[{"id":"tr1","name":"Starlight","artists":[{"id":"ar1","name":"Muse"}],"album":{"id":"al1","name":"Black Holes","release_date":"2006-07-03","images":[{"url":"https://i.scdn.co/a.jpg"}]},"duration_ms":240000,"external_ids":{"isrc":"GBAHT0600001"}}]}`))
		case "/v1/browse/new-releases":
			_, _ = w.Write([]byte(`{"albums":{"items":[{"id":"al2","name":"Fresh Album","artists":[{"id":"ar2","name":"Daft Punk"}],"release_date":"2026-05-01","total_tracks":10,"images":[{"url":"https://i.scdn.co/b.jpg"}]}]}}`))
		case "/v1/me/tracks":
			_, _ = w.Write([]byte(`{"items":[{"track":{"id":"tr1","name":"Starlight","artists":[{"id":"ar1","name":"Muse"}],"duration_ms":240000}}]}`))
		case "/v1/me/albums":
			_, _ = w.Write([]byte(`{"items":[{"album":{"id":"al2","name":"Fresh Album","artists":[{"id":"ar2","name":"Daft Punk"}]}}]}`))
		case "/v1/me/player/recently-played":
			_, _ = w.Write([]byte(`{"items":[{"track":{"id":"tr1","name":"Starlight","artists":[{"id":"ar1","name":"Muse"}]}}]}`))
		case "/v1/users/u1/playlists":
			_, _ = w.Write([]byte(`{"id":"pl-new","name":"Night Drive","owner":{"id":"u1","display_name":"Alex"},"tracks":{"total":0}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	p := newPlugin()
	p.accountsBase = accountsSrv.URL
	p.apiBase = apiSrv.URL
	p.httpClient = apiSrv.Client()
	_, err := p.Configure(context.Background(), pluginv1.ConfigureRequest_builder{
		ConfigJson: proto.String(`{"client_id":"cid-1","client_secret":"csec-1","market":"US"}`),
	}.Build())
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// 1. Capabilities declare Stream=false (cross-source routing only).
	caps, err := p.GetMusicCapabilities(context.Background(), &pluginv1.GetMusicCapabilitiesRequest{})
	if err != nil {
		t.Fatalf("GetMusicCapabilities: %v", err)
	}
	if caps.GetCapabilities().GetStream() {
		t.Fatalf("got Stream=true, want false")
	}
	if _, err := p.GetMusicStream(context.Background(), pluginv1.GetMusicStreamRequest_builder{TrackId: proto.String("tr1")}.Build()); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("got GetMusicStream code=%v, want Unimplemented", connect.CodeOf(err))
	}

	// 2. OAuth PKCE flow extracts code from full redirect URL.
	start, err := p.StartAccountLogin(context.Background(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("spotify"),
		Method:   proto.String("oauth_pkce"),
	}.Build())
	if err != nil {
		t.Fatalf("StartAccountLogin: %v", err)
	}
	ans, err := p.AnswerAccountLogin(context.Background(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("spotify"),
		Method:   proto.String("oauth_pkce"),
		State:    proto.String(start.GetStep().GetState()),
		PromptId: proto.String("code"),
		Value:    proto.String("http://127.0.0.1:8686/spotify/callback?code=auth-code-1&state=xyz"),
	}.Build())
	if err != nil {
		t.Fatalf("AnswerAccountLogin: %v", err)
	}
	credJSON := ans.GetStep().GetResult().GetCredentialJson()
	if got, want := ans.GetStep().GetResult().GetProfile().GetDisplayName(), "Alex"; got != want {
		t.Fatalf("got profile=%q, want %q", got, want)
	}

	// 3. RefreshAccount returns updated access token.
	ref, err := p.RefreshAccount(context.Background(), pluginv1.RefreshAccountRequest_builder{
		Provider:       proto.String("spotify"),
		CredentialJson: proto.String(credJSON),
	}.Build())
	if err != nil {
		t.Fatalf("RefreshAccount: %v", err)
	}
	var refreshed spotifyCredential
	if err := json.Unmarshal([]byte(ref.GetCredentialJson()), &refreshed); err != nil || refreshed.AccessToken != "tok-user-2" {
		t.Fatalf("unexpected refreshed cred: %s (err=%v)", ref.GetCredentialJson(), err)
	}

	// 4. Signed-in Home & Library split MyPlaylists vs SavedPlaylists.
	var signedCred spotifyCredential
	if err := json.Unmarshal([]byte(credJSON), &signedCred); err != nil {
		t.Fatalf("unmarshal signed cred: %v", err)
	}
	p.credOverride = &signedCred
	uCtx := context.Background()
	home, err := p.GetMusicHome(uCtx, pluginv1.GetMusicHomeRequest_builder{Language: proto.String("zh-CN")}.Build())
	if err != nil {
		t.Fatalf("GetMusicHome: %v", err)
	}
	if len(home.GetSections()) < 3 {
		t.Fatalf("got %d sections, want >= 3", len(home.GetSections()))
	}

	lib, err := p.GetMusicUserLibrary(uCtx, &pluginv1.GetMusicUserLibraryRequest{})
	if err != nil {
		t.Fatalf("GetMusicUserLibrary: %v", err)
	}
	if !lib.GetSignedIn() || len(lib.GetMyPlaylists()) != 1 || len(lib.GetSavedPlaylists()) != 1 {
		t.Fatalf("unexpected library: signedIn=%v mine=%d saved=%d", lib.GetSignedIn(), len(lib.GetMyPlaylists()), len(lib.GetSavedPlaylists()))
	}

	// 5. Playlist creation works for signed-in user.
	created, err := p.ManageMusicPlaylist(uCtx, pluginv1.ManageMusicPlaylistRequest_builder{
		Action: proto.String("create"),
		Name:   proto.String("Night Drive"),
	}.Build())
	if err != nil || created.GetPlaylist().GetId() != "pl-new" {
		t.Fatalf("ManageMusicPlaylist(create): resp=%v err=%v", created, err)
	}

	// 6. Anonymous Home falls back to Client Credentials new releases.
	p.credOverride = nil
	anonHome, err := p.GetMusicHome(context.Background(), &pluginv1.GetMusicHomeRequest{})
	if err != nil {
		t.Fatalf("anonymous GetMusicHome: %v", err)
	}
	if len(anonHome.GetSections()) == 0 {
		t.Fatalf("expected new releases section for anonymous Client Credentials")
	}
}

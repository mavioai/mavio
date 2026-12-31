package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect/v2"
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
	if cred.Mode != "legacy" {
		t.Fatalf("cred.Mode = %q, want legacy", cred.Mode)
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

func TestTidalOpenAPIV2PKCEAndCatalog(t *testing.T) {
	var (
		gotVerifier     string
		gotChallenge    string
		favPostBody     string
		removeTrackBody string
		tokenRefreshes  atomic.Int32
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/oauth2/token":
			body, _ := io.ReadAll(r.Body)
			vals, _ := url.ParseQuery(string(body))
			switch vals.Get("grant_type") {
			case "client_credentials":
				u, pw, ok := r.BasicAuth()
				if !ok || u != "dev-cid" || pw != "dev-csec" {
					http.Error(w, "bad basic auth", http.StatusUnauthorized)
					return
				}
				_, _ = w.Write([]byte(`{"access_token":"app-tok-1","expires_in":3600}`))
			case "authorization_code":
				gotVerifier = vals.Get("code_verifier")
				if vals.Get("code") != "auth-code-99" {
					http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"access_token":"oa-tok-1","refresh_token":"oa-ref-1","expires_in":3600,"scope":"user.read collection.read collection.write playlists.read playlists.write recommendations.read search.read"}`))
			case "refresh_token":
				tokenRefreshes.Add(1)
				_, _ = w.Write([]byte(`{"access_token":"oa-tok-2","refresh_token":"oa-ref-2","expires_in":3600}`))
			default:
				http.Error(w, "bad grant", http.StatusBadRequest)
			}

		case r.Method == http.MethodGet && r.URL.Path == "/v2/users/me":
			if r.Header.Get("Authorization") == "Bearer oa-tok-expired" {
				http.Error(w, "expired", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"data":{"id":"u-888","type":"users","attributes":{"username":"mavio_dev","country":"JP","developerAccessTier":"THIRD_PARTY"}}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/searchResults":
			_, _ = w.Write([]byte(`{
				"data":[{"id":"sr-1","type":"searchResults","relationships":{
					"tracks":{"data":[{"id":"t-101","type":"tracks"}]},
					"albums":{"data":[{"id":"alb-10","type":"albums"}]}
				}}],
				"included":[
					{"id":"t-101","type":"tracks","attributes":{"title":"First Love","duration":"PT4M17S","mediaTags":["HIRES_LOSSLESS"],"availability":["STREAM"]},"relationships":{
						"artists":{"data":[{"id":"art-1","type":"artists"}]},
						"albums":{"data":[{"id":"alb-10","type":"albums"}]}
					}},
					{"id":"alb-10","type":"albums","attributes":{"title":"First Love","releaseDate":"1999-03-10","numberOfTrackItems":12},"relationships":{
						"artists":{"data":[{"id":"art-1","type":"artists"}]},
						"coverArt":{"data":[{"id":"aw-1","type":"artworks"}]}
					}},
					{"id":"art-1","type":"artists","attributes":{"name":"Hikaru Utada"}},
					{"id":"aw-1","type":"artworks","attributes":{"mediaType":"IMAGE","files":[
						{"href":"https://resources.tidal.com/images/a/320x320.jpg","meta":{"width":320,"height":320}},
						{"href":"https://resources.tidal.com/images/a/640x640.jpg","meta":{"width":640,"height":640}},
						{"href":"https://resources.tidal.com/images/a/1280x1280.jpg","meta":{"width":1280,"height":1280}}
					]}}
				]
			}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/userDailyMixes/me":
			_, _ = w.Write([]byte(`{
				"data":{"id":"me","type":"userDailyMixes","relationships":{"items":{"data":[{"id":"pl-mix-1","type":"playlists"}]}}},
				"included":[
					{"id":"pl-mix-1","type":"playlists","attributes":{"name":"My Daily Discovery","description":"Picked for you","numberOfItems":10},"relationships":{"coverArt":{"data":[{"id":"aw-1","type":"artworks"}]}}},
					{"id":"aw-1","type":"artworks","attributes":{"mediaType":"IMAGE","files":[{"href":"https://resources.tidal.com/images/mix/640x640.jpg","meta":{"width":640,"height":640}}]}}
				]
			}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/userDiscoveryMixes/me":
			_, _ = w.Write([]byte(`{"data":{"id":"me","type":"userDiscoveryMixes","relationships":{"items":{"data":[]}}}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/userNewReleaseMixes/me":
			_, _ = w.Write([]byte(`{"data":{"id":"me","type":"userNewReleaseMixes","relationships":{"items":{"data":[]}}}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/userCollectionPlaylists/me/relationships/items":
			_, _ = w.Write([]byte(`{"data":[]}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/userCollectionAlbums/me/relationships/items":
			_, _ = w.Write([]byte(`{"data":[]}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/userCollectionTracks/me/relationships/items":
			_, _ = w.Write([]byte(`{
				"data":[{"id":"t-101","type":"tracks"}],
				"included":[
					{"id":"t-101","type":"tracks","attributes":{"title":"First Love","duration":"PT4M17S","mediaTags":["LOSSLESS"]},"relationships":{"artists":{"data":[{"id":"art-1","type":"artists"}]}}},
					{"id":"art-1","type":"artists","attributes":{"name":"Hikaru Utada"}}
				]
			}`))

		case r.Method == http.MethodPost && r.URL.Path == "/v2/userCollectionTracks/me/relationships/items":
			b, _ := io.ReadAll(r.Body)
			favPostBody = string(b)
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodGet && r.URL.Path == "/v2/playlists":
			_, _ = w.Write([]byte(`{"data":[]}`))

		case r.Method == http.MethodPost && r.URL.Path == "/v2/playlists":
			_, _ = w.Write([]byte(`{"data":{"id":"pl-new-1","type":"playlists","attributes":{"name":"Late Night FLAC","numberOfItems":0}}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/playlists/pl-new-1/relationships/items":
			_, _ = w.Write([]byte(`{"data":[{"id":"t-101","type":"tracks","meta":{"itemId":"item-uuid-1"}}]}`))

		case r.Method == http.MethodDelete && r.URL.Path == "/v2/playlists/pl-new-1/relationships/items":
			b, _ := io.ReadAll(r.Body)
			removeTrackBody = string(b)
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodGet && r.URL.Path == "/v2/tracks/t-101/relationships/radio":
			_, _ = w.Write([]byte(`{"data":[{"id":"pl-radio-1","type":"playlists"}]}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/playlists/pl-radio-1":
			_, _ = w.Write([]byte(`{"data":{"id":"pl-radio-1","type":"playlists","attributes":{"name":"First Love Radio"}}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/playlists/pl-radio-1/relationships/items":
			_, _ = w.Write([]byte(`{
				"data":[{"id":"t-101","type":"tracks"}],
				"included":[
					{"id":"t-101","type":"tracks","attributes":{"title":"First Love","duration":"PT4M17S"}},
					{"id":"art-1","type":"artists","attributes":{"name":"Hikaru Utada"}}
				]
			}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/tracks":
			_, _ = w.Write([]byte(`{"data":[]}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/albums":
			_, _ = w.Write([]byte(`{"data":[]}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/artists":
			_, _ = w.Write([]byte(`{"data":[]}`))

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.loginBase = srv.URL
	p.authBase = srv.URL
	p.openAPIBase = srv.URL + "/v2"
	_, err := p.Configure(t.Context(), pluginv1.ConfigureRequest_builder{
		ConfigJson: proto.String(`{"api_mode":"auto","client_id":"dev-cid","client_secret":"dev-csec","redirect_uri":"http://127.0.0.1:8686/tidal/callback"}`),
	}.Build())
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// 1. Anonymous Client Credentials search works without a linked user.
	anonSearch, err := p.SearchMusicPlatform(t.Context(), pluginv1.SearchMusicPlatformRequest_builder{
		Query: proto.String("First Love"),
		Kind:  proto.String("tracks"),
	}.Build())
	if err != nil || len(anonSearch.GetTracks()) != 1 {
		t.Fatalf("anon SearchMusicPlatform = %v (err=%v)", anonSearch, err)
	}
	tr := anonSearch.GetTracks()[0]
	if tr.GetDurationMs() != 257_000 || tr.GetQualityHint() != "hires" || tr.GetCoverUrl() != "https://resources.tidal.com/images/a/640x640.jpg" {
		t.Fatalf("track fields mismatch: dur=%d qual=%q cover=%q", tr.GetDurationMs(), tr.GetQualityHint(), tr.GetCoverUrl())
	}

	// 2. OAuth 2.1 PKCE start -> answer with redirected URL -> verify S256 challenge.
	start, err := p.StartAccountLogin(t.Context(), pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String("tidal"),
		Method:   proto.String("oauth_pkce"),
	}.Build())
	if err != nil || start.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT {
		t.Fatalf("StartAccountLogin(oauth_pkce) = %v (err=%v)", start, err)
	}
	authURL, err := url.Parse(start.GetStep().GetUrl().GetUrl())
	if err != nil {
		t.Fatalf("parse auth url: %v", err)
	}
	gotChallenge = authURL.Query().Get("code_challenge")
	if authURL.Query().Get("code_challenge_method") != "S256" || gotChallenge == "" {
		t.Fatalf("missing PKCE S256 params in %q", authURL.String())
	}

	ans, err := p.AnswerAccountLogin(t.Context(), pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String("tidal"),
		Method:   proto.String("oauth_pkce"),
		State:    proto.String(start.GetStep().GetState()),
		Value:    proto.String("http://127.0.0.1:8686/tidal/callback?code=auth-code-99&state=xyz"),
	}.Build())
	if err != nil || ans.GetStep().GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		t.Fatalf("AnswerAccountLogin(oauth_pkce) = %v (err=%v)", ans, err)
	}
	sum := sha256.Sum256([]byte(gotVerifier))
	if want := base64.RawURLEncoding.EncodeToString(sum[:]); want != gotChallenge {
		t.Fatalf("PKCE challenge mismatch: got %q, want %q", gotChallenge, want)
	}
	var cred tidalCredential
	if err := json.Unmarshal([]byte(ans.GetStep().GetResult().GetCredentialJson()), &cred); err != nil {
		t.Fatalf("unmarshal cred: %v", err)
	}
	if cred.Mode != "openapi" || cred.UserID != "u-888" || cred.CountryCode != "JP" {
		t.Fatalf("cred = %+v, want mode=openapi user=u-888 country=JP", cred)
	}
	p.testCred = &cred

	// 3. Home mixes + User library + Liked check + Favorite write.
	home, err := p.GetMusicHome(t.Context(), pluginv1.GetMusicHomeRequest_builder{Language: proto.String("zh-CN")}.Build())
	if err != nil || len(home.GetSections()) < 2 {
		t.Fatalf("GetMusicHome = %v (err=%v)", home, err)
	}
	lib, err := p.GetMusicUserLibrary(t.Context(), &pluginv1.GetMusicUserLibraryRequest{})
	if err != nil || !lib.GetSignedIn() || len(lib.GetLikedTracks()) != 1 {
		t.Fatalf("GetMusicUserLibrary = %v (err=%v)", lib, err)
	}
	likedResp, err := p.CheckMusicLiked(t.Context(), pluginv1.CheckMusicLikedRequest_builder{TrackIds: []string{"t-101", "t-999"}}.Build())
	if err != nil || !likedResp.GetLiked()["t-101"] || likedResp.GetLiked()["t-999"] {
		t.Fatalf("CheckMusicLiked = %v (err=%v)", likedResp, err)
	}
	if _, err := p.SetMusicFavorite(t.Context(), pluginv1.SetMusicFavoriteRequest_builder{
		Kind:     proto.String("track"),
		Id:       proto.String("t-101"),
		Favorite: proto.Bool(true),
	}.Build()); err != nil || !strings.Contains(favPostBody, `"tracks"`) {
		t.Fatalf("SetMusicFavorite err=%v body=%q", err, favPostBody)
	}

	// 4. Playlist create & remove_tracks with meta.itemId + Radio station.
	created, err := p.ManageMusicPlaylist(t.Context(), pluginv1.ManageMusicPlaylistRequest_builder{
		Action: proto.String("create"),
		Name:   proto.String("Late Night FLAC"),
	}.Build())
	if err != nil || created.GetPlaylist().GetId() != "pl-new-1" {
		t.Fatalf("ManageMusicPlaylist(create) = %v (err=%v)", created, err)
	}
	if _, err := p.ManageMusicPlaylist(t.Context(), pluginv1.ManageMusicPlaylistRequest_builder{
		Action:     proto.String("remove_tracks"),
		PlaylistId: proto.String("pl-new-1"),
		TrackIds:   []string{"t-101"},
	}.Build()); err != nil || !strings.Contains(removeTrackBody, `"item-uuid-1"`) {
		t.Fatalf("ManageMusicPlaylist(remove_tracks) err=%v body=%q", err, removeTrackBody)
	}
	radio, err := p.GetMusicStationTracks(t.Context(), pluginv1.GetMusicStationTracksRequest_builder{
		StationId: proto.String("track:t-101"),
	}.Build())
	if err != nil || len(radio.GetTracks()) != 1 || radio.GetStation().GetName() != "First Love Radio" {
		t.Fatalf("GetMusicStationTracks = %v (err=%v)", radio, err)
	}

	// 5. OpenAPI catalog mode declines direct stream so cross-source rescue activates immediately.
	if _, err := p.GetMusicStream(t.Context(), pluginv1.GetMusicStreamRequest_builder{TrackId: proto.String("t-101")}.Build()); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("GetMusicStream err = %v, want CodeFailedPrecondition", err)
	}

	// 6. VerifyAccount automatically refreshes an expired OpenAPI token.
	expired := cred
	expired.AccessToken = "oa-tok-expired"
	expiredRaw, _ := json.Marshal(expired)
	ver, err := p.VerifyAccount(t.Context(), pluginv1.VerifyAccountRequest_builder{
		Provider:       proto.String("tidal"),
		CredentialJson: proto.String(string(expiredRaw)),
	}.Build())
	if err != nil || ver.GetStatus() != pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED || ver.GetRefreshedCredentialJson() == "" || tokenRefreshes.Load() != 1 {
		t.Fatalf("VerifyAccount = %v (err=%v, refreshes=%d)", ver, err, tokenRefreshes.Load())
	}
}

func TestParseISO8601DurationMs(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"PT3M45S", 225_000},
		{"PT1H2M3.5S", 3_723_500},
		{"PT42S", 42_000},
		{"PT4M", 240_000},
		{"", 0},
	}
	for _, tc := range cases {
		if got := parseISO8601DurationMs(tc.in); got != tc.want {
			t.Errorf("parseISO8601DurationMs(%q) = %d, want %d", tc.in, got, tc.want)
		}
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

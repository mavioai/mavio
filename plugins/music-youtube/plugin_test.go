package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestYouTubeInnerTubeSearchAndDiscovery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"videoId":"dQw4w9WgXcQ","title":"Never Gonna Give You Up","artist":"Rick Astley"}]}`))
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.innertubeEP = srv.URL

	sr, err := p.Search(t.Context(), pluginv1.SearchRequest_builder{
		Lookup: pluginv1.Lookup_builder{Name: proto.String("Rick Astley")}.Build(),
	}.Build())
	if err != nil || len(sr.GetResults()) != 1 || sr.GetResults()[0].GetExternalIds()["youtube"] != "dQw4w9WgXcQ" {
		t.Fatalf("Search = %+v, err=%v", sr, err)
	}
	disc, err := p.Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("yt_trending_music")}.Build())
	if err != nil || len(disc.GetTitles()) != 1 {
		t.Fatalf("Discover = %+v, err=%v", disc, err)
	}
}

func TestYouTubeVisionOSStreamAndLyrics(t *testing.T) {
	var ytSrv *httptest.Server
	ytSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/visitor_id":
			_, _ = w.Write([]byte(`{"responseContext":{"visitorData":"vis-123"}}`))
		case "/player":
			_, _ = w.Write([]byte(`{
				"playabilityStatus":{"status":"OK"},
				"streamingData":{"adaptiveFormats":[
					{"mimeType":"audio/webm; codecs=\"opus\"","bitrate":145000,"url":"` + ytSrv.URL + `/stream/low.webm"},
					{"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":135000,"url":"` + ytSrv.URL + `/stream/high.m4a"},
					{"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":256000,"isDrc":true,"url":"` + ytSrv.URL + `/stream/drc.m4a"}
				]}
			}`))
		case "/stream/high.m4a":
			w.Header().Set("Content-Type", "audio/mp4")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("x"))
		case "/next":
			_, _ = w.Write([]byte(`{
				"contents":{"singleColumnMusicWatchNextResultsRenderer":{
					"playlistPanelVideoRenderer":{
						"videoId":"abc123",
						"title":{"runs":[{"text":"Cruel Summer"}]},
						"longBylineText":{"runs":[{"text":"Taylor Swift","navigationEndpoint":{"browseEndpoint":{"browseId":"UC123","browseEndpointContextSupportedConfigs":{"browseEndpointContextMusicConfig":{"pageType":"MUSIC_PAGE_TYPE_ARTIST"}}}}}]},
						"lengthText":{"runs":[{"text":"2:58"}]}
					},
					"tabs":[{"tabRenderer":{"endpoint":{"browseEndpoint":{"browseId":"MPLYt_abc123"}}}}]
				}}
			}`))
		case "/browse":
			_, _ = w.Write([]byte(`{"timedLyricsData":[{"lyricLine":"Fever dream high","cueRange":{"startTimeMilliseconds":"5000","endTimeMilliseconds":"9000"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ytSrv.Close()

	blSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ttml":"<tt><body><div><p begin=\"00:05.000\" end=\"00:09.000\"><span begin=\"00:05.000\" end=\"00:06.000\">Fever </span><span begin=\"00:06.000\" end=\"00:09.000\">dream</span></p></div></body></tt>"}`))
	}))
	defer blSrv.Close()

	p := newPlugin()
	p.httpClient = ytSrv.Client()
	p.innertubeEP = ytSrv.URL
	p.betterLyricsEP = blSrv.URL

	// 1. VISIONOS direct audio picks highest non-DRC m4a stream (skipping isDrc=true).
	st, err := p.GetMusicStream(t.Context(), pluginv1.GetMusicStreamRequest_builder{TrackId: proto.String("abc123")}.Build())
	if err != nil {
		t.Fatalf("GetMusicStream err = %v", err)
	}
	if got, want := st.GetUrl(), ytSrv.URL+"/stream/high.m4a"; got != want {
		t.Fatalf("stream url = %q, want %q", got, want)
	}
	if got, want := st.GetFormat(), "m4a"; got != want {
		t.Fatalf("stream format = %q, want %q", got, want)
	}

	// 2. DownloadLyrics prefers Better Lyrics word-timed TTML.
	dl, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("abc123")}.Build())
	if err != nil {
		t.Fatalf("DownloadLyrics err = %v", err)
	}
	if got, want := dl.GetFormat(), "ttml"; got != want {
		t.Fatalf("lyrics format = %q, want %q", got, want)
	}

	// 3. When Better Lyrics returns empty, falls back to ANDROID_MUSIC timed LRC.
	p.betterLyricsEP = ytSrv.URL + "/missing"
	dl2, err := p.DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("abc123")}.Build())
	if err != nil {
		t.Fatalf("DownloadLyrics fallback err = %v", err)
	}
	if got, want := dl2.GetFormat(), "lrc"; got != want {
		t.Fatalf("fallback format = %q, want %q", got, want)
	}
}

func TestYouTubeVisionOSForceRefreshRotatesVisitorData(t *testing.T) {
	visitorCalls := 0
	var ytSrv *httptest.Server
	ytSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/visitor_id":
			visitorCalls++
			if visitorCalls == 1 {
				_, _ = w.Write([]byte(`{"responseContext":{"visitorData":"vis-1"}}`))
			} else {
				_, _ = w.Write([]byte(`{"responseContext":{"visitorData":"vis-2"}}`))
			}
		case "/player":
			vd := r.Header.Get("X-Goog-Visitor-Id")
			streamPath := "/stream/v1.m4a"
			if vd == "vis-2" {
				streamPath = "/stream/v2.m4a"
			}
			_, _ = w.Write([]byte(`{
				"playabilityStatus":{"status":"OK"},
				"streamingData":{"adaptiveFormats":[
					{"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":130000,"url":"` + ytSrv.URL + streamPath + `"}
				]}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ytSrv.Close()

	p := newPlugin()
	p.httpClient = ytSrv.Client()
	p.innertubeEP = ytSrv.URL

	st1, err := p.resolveVisionOSStream(t.Context(), "track1", false)
	if err != nil {
		t.Fatalf("resolveVisionOSStream(false) err = %v", err)
	}
	if got, want := st1.url, ytSrv.URL+"/stream/v1.m4a"; got != want {
		t.Fatalf("first stream url = %q, want %q", got, want)
	}

	st2, err := p.resolveVisionOSStream(t.Context(), "track1", true)
	if err != nil {
		t.Fatalf("resolveVisionOSStream(true) err = %v", err)
	}
	if got, want := st2.url, ytSrv.URL+"/stream/v2.m4a"; got != want {
		t.Fatalf("refreshed stream url = %q, want %q", got, want)
	}
	if got, want := visitorCalls, 2; got != want {
		t.Fatalf("visitor_id calls = %d, want %d", got, want)
	}
}

func TestYouTubeUserLibrarySplitsOwnedAndSavedPlaylists(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/browse" {
			http.NotFound(w, r)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req["browseId"] != "FEmusic_liked_playlists" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"contents": {"sectionListRenderer": {"contents": [{"gridRenderer": {"items": [
				{"musicTwoRowItemRenderer": {
					"title": {"runs": [{"text": "我的工作歌单"}]},
					"subtitle": {"runs": [{"text": "Playlist"}, {"text": " • "}, {"text": "Jason"}]},
					"navigationEndpoint": {"browseEndpoint": {"browseId": "VLPLown123", "browseEndpointContextSupportedConfigs": {"browseEndpointContextMusicConfig": {"pageType": "MUSIC_PAGE_TYPE_PLAYLIST"}}}},
					"menu": {"menuRenderer": {"items": [{"menuServiceItemRenderer": {"icon": {"iconType": "DELETE"}, "serviceEndpoint": {"confirmDialogEndpoint": {"content": {"confirmDialogRenderer": {"confirmButton": {"buttonRenderer": {"serviceEndpoint": {"deletePlaylistEndpoint": {"playlistId": "PLown123"}}}}}}}}}}]}}
				}},
				{"musicTwoRowItemRenderer": {
					"title": {"runs": [{"text": "Lo-Fi Beats"}]},
					"subtitle": {"runs": [{"text": "Playlist"}, {"text": " • "}, {"text": "YouTube Music"}]},
					"navigationEndpoint": {"browseEndpoint": {"browseId": "VLRDCLAK5uy_saved456", "browseEndpointContextSupportedConfigs": {"browseEndpointContextMusicConfig": {"pageType": "MUSIC_PAGE_TYPE_PLAYLIST"}}}},
					"menu": {"menuRenderer": {"items": [{"toggleMenuServiceItemRenderer": {"defaultIcon": {"iconType": "LIBRARY_SAVED"}, "defaultServiceEndpoint": {"likeEndpoint": {"status": "INDIFFERENT"}}}}]}}
				}}
			]}}]}}
		}`))
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.innertubeEP = srv.URL
	p.cfg.CookiesTxt = "SAPISID=test; SID=1"

	lib, err := p.GetMusicUserLibrary(t.Context(), &pluginv1.GetMusicUserLibraryRequest{})
	if err != nil {
		t.Fatalf("GetMusicUserLibrary err = %v", err)
	}
	if got, want := len(lib.GetMyPlaylists()), 1; got != want {
		t.Fatalf("got myPlaylists = %d, want %d", got, want)
	}
	if got, want := lib.GetMyPlaylists()[0].GetId(), "PLown123"; got != want {
		t.Fatalf("got myPlaylist id = %q, want %q", got, want)
	}
	if got, want := len(lib.GetSavedPlaylists()), 1; got != want {
		t.Fatalf("got savedPlaylists = %d, want %d", got, want)
	}
	if got, want := lib.GetSavedPlaylists()[0].GetId(), "RDCLAK5uy_saved456"; got != want {
		t.Fatalf("got savedPlaylist id = %q, want %q", got, want)
	}
}

func TestYouTubeGetMusicTrackComments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/next" {
			http.NotFound(w, r)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req["continuation"] == "tok-page-1" {
			_, _ = w.Write([]byte(`{
				"onResponseReceivedEndpoints": [{"reloadContinuationItemsCommand": {"continuationItems": [
					{"continuationItemRenderer": {"continuationEndpoint": {"continuationCommand": {"token": "tok-page-2"}}}}
				]}}],
				"frameworkUpdates": {"entityBatchUpdate": {"mutations": [
					{"payload": {"commentEntityPayload": {
						"properties": {"commentId": "c1", "content": {"content": "This song is timeless!"}, "publishedTime": "2 years ago"},
						"author": {"displayName": "@MusicLover", "avatarThumbnailUrl": "https://yt3.ggpht.com/a.jpg"},
						"toolbar": {"likeCountNotliked": "1.2K"}
					}}}
				]}}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"engagementPanels": [{"engagementPanelSectionListRenderer": {
				"panelIdentifier": "engagement-panel-comments-section",
				"header": {"engagementPanelTitleHeaderRenderer": {"contextualInfo": {"runs": [{"text": "3.4万"}]}}},
				"content": {"sectionListRenderer": {"contents": [{"itemSectionRenderer": {"contents": [
					{"continuationItemRenderer": {"continuationEndpoint": {"continuationCommand": {"token": "tok-page-1"}}}}
				]}}]}}
			}}]
		}`))
	}))
	defer srv.Close()

	p := newPlugin()
	p.httpClient = srv.Client()
	p.youtubeWebEP = srv.URL

	resp, err := p.GetMusicTrackComments(t.Context(), pluginv1.GetMusicTrackCommentsRequest_builder{
		TrackId: proto.String("ic8j13piAhQ"),
	}.Build())
	if err != nil {
		t.Fatalf("GetMusicTrackComments err = %v", err)
	}
	if got, want := resp.GetTotal(), int32(34000); got != want {
		t.Fatalf("got total = %d, want %d", got, want)
	}
	if got, want := len(resp.GetComments()), 1; got != want {
		t.Fatalf("got comments len = %d, want %d", got, want)
	}
	c0 := resp.GetComments()[0]
	if got, want := c0.GetAuthor(), "MusicLover"; got != want {
		t.Fatalf("got author = %q, want %q", got, want)
	}
	if got, want := c0.GetLikes(), int32(1200); got != want {
		t.Fatalf("got likes = %d, want %d", got, want)
	}
	if got, want := resp.GetNextCursor(), "tok-page-2"; got != want {
		t.Fatalf("got nextCursor = %q, want %q", got, want)
	}
	if !resp.GetHasMore() {
		t.Fatal("expected hasMore = true")
	}
}

package main

import (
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
	ytSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/visitor_id":
			_, _ = w.Write([]byte(`{"responseContext":{"visitorData":"vis-123"}}`))
		case "/player":
			_, _ = w.Write([]byte(`{
				"playabilityStatus":{"status":"OK"},
				"streamingData":{"adaptiveFormats":[
					{"mimeType":"audio/webm; codecs=\"opus\"","bitrate":130000,"url":"https://rr1.googlevideo.com/low.webm"},
					{"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":135000,"url":"https://rr1.googlevideo.com/high.m4a"},
					{"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":256000,"isDrc":true,"url":"https://rr1.googlevideo.com/drc.m4a"}
				]}
			}`))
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

	// 1. VISIONOS direct audio picks highest non-DRC stream (skipping isDrc=true).
	st, err := p.GetMusicStream(t.Context(), pluginv1.GetMusicStreamRequest_builder{TrackId: proto.String("abc123")}.Build())
	if err != nil {
		t.Fatalf("GetMusicStream err = %v", err)
	}
	if got, want := st.GetUrl(), "https://rr1.googlevideo.com/high.m4a"; got != want {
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

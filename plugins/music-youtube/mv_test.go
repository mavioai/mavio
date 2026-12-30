package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestYouTubeMusicVideoHLSAndDashSeparate(t *testing.T) {
	mode := "hls"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/visitor_id"):
			_, _ = w.Write([]byte(`{"responseContext":{"visitorData":"vd123"}}`))
		case strings.HasSuffix(r.URL.Path, "/player"):
			if mode == "hls" {
				_, _ = w.Write([]byte(`{
					"playabilityStatus":{"status":"OK"},
					"videoDetails":{"lengthSeconds":"210"},
					"streamingData":{
						"hlsManifestUrl":"https://manifest.googlevideo.com/api/manifest/hls_variant/id/test.m3u8",
						"adaptiveFormats":[
							{"mimeType":"video/mp4; codecs=\"avc1\"","height":1080,"bitrate":3000000,"url":"https://rr1.googlevideo.com/v1080"},
							{"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":128000,"url":"https://rr1.googlevideo.com/a128"}
						]
					}
				}`))
			} else {
				_, _ = w.Write([]byte(`{
					"playabilityStatus":{"status":"OK"},
					"videoDetails":{"lengthSeconds":"210"},
					"streamingData":{
						"adaptiveFormats":[
							{"mimeType":"video/mp4; codecs=\"avc1\"","height":1080,"bitrate":3000000,"url":"https://rr1.googlevideo.com/v1080"},
							{"mimeType":"video/mp4; codecs=\"avc1\"","height":720,"bitrate":1500000,"url":"https://rr1.googlevideo.com/v720"},
							{"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":128000,"url":"https://rr1.googlevideo.com/a128"}
						]
					}
				}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.innertubeEP = srv.URL
	p.youtubeWebEP = srv.URL
	p.httpClient = srv.Client()

	caps, err := p.GetMusicCapabilities(t.Context(), &pluginv1.GetMusicCapabilitiesRequest{})
	if err != nil || !caps.GetCapabilities().GetMusicVideo() {
		t.Fatalf("expected music_video capability true, got %v %v", caps, err)
	}

	// Pure-Go IOS HLS mode
	resHLS, err := p.GetMusicVideoStream(t.Context(), pluginv1.GetMusicVideoStreamRequest_builder{
		MvId:      proto.String("dQw4w9WgXcQ"),
		MaxHeight: proto.Int32(1080),
	}.Build())
	if err != nil {
		t.Fatalf("GetMusicVideoStream HLS: %v", err)
	}
	if resHLS.GetStreamKind() != pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS ||
		!strings.Contains(resHLS.GetUrl(), "hls_variant") {
		t.Errorf("unexpected HLS response: %+v", resHLS)
	}

	// Pure-Go adaptive split-DASH mode (maxHeight=720)
	mode = "dash"
	resDash, err := p.GetMusicVideoStream(t.Context(), pluginv1.GetMusicVideoStreamRequest_builder{
		MvId:      proto.String("dQw4w9WgXcQ"),
		MaxHeight: proto.Int32(720),
	}.Build())
	if err != nil {
		t.Fatalf("GetMusicVideoStream DASH: %v", err)
	}
	if resDash.GetStreamKind() != pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE ||
		resDash.GetHeight() != 720 || resDash.GetAudioUrl() != "https://rr1.googlevideo.com/a128" {
		t.Errorf("unexpected DASH response: %+v", resDash)
	}
}

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestNetEaseMusicVideosAndStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/mv/all"):
			_, _ = w.Write([]byte(`{"data":[{"id":555,"name":"夜曲 MV","cover":"http://p1.music.126.net/mv.jpg","duration":225000,"playCount":12345,"artistId":6452,"artistName":"周杰伦"}],"hasMore":false}`))
		case strings.HasPrefix(r.URL.Path, "/api/v1/mv/detail"):
			_, _ = w.Write([]byte(`{"data":{"duration":225000,"brs":[{"br":1080},{"br":720},{"br":480}]}}`))
		case strings.HasPrefix(r.URL.Path, "/api/song/enhance/play/mv/url"):
			_, _ = w.Write([]byte(`{"data":{"url":"http://vodkgeyttp8.vod.126.net/mv1080.mp4","r":1080}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newPlugin()
	p.cfg.APIBase = srv.URL
	p.httpClient = srv.Client()

	caps, err := p.GetMusicCapabilities(t.Context(), &pluginv1.GetMusicCapabilitiesRequest{})
	if err != nil || !caps.GetCapabilities().GetMusicVideo() {
		t.Fatalf("expected music_video capability true, got %v %v", caps, err)
	}

	list, err := p.GetMusicVideos(t.Context(), pluginv1.GetMusicVideosRequest_builder{Limit: proto.Int32(10)}.Build())
	if err != nil || len(list.GetVideos()) != 1 || list.GetVideos()[0].GetId() != "555" {
		t.Fatalf("GetMusicVideos: got %v, err=%v", list, err)
	}

	stream, err := p.GetMusicVideoStream(t.Context(), pluginv1.GetMusicVideoStreamRequest_builder{
		MvId:      proto.String("555"),
		MaxHeight: proto.Int32(1080),
	}.Build())
	if err != nil {
		t.Fatalf("GetMusicVideoStream: %v", err)
	}
	if stream.GetStreamKind() != pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE ||
		stream.GetHeight() != 1080 || stream.GetUrl() != "https://vodkgeyttp8.vod.126.net/mv1080.mp4" ||
		len(stream.GetQualities()) != 3 {
		t.Errorf("unexpected stream response: %+v", stream)
	}
}

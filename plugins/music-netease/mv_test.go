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
		case strings.HasPrefix(r.URL.Path, "/api/personalized/mv"):
			_, _ = w.Write([]byte(`{"code":200,"result":[{"id":555,"name":"夜曲 MV","picUrl":"http://p1.music.126.net/mv.jpg","duration":225000,"playCount":12345,"artistId":6452,"artistName":"周杰伦"}]}`))
		case strings.HasPrefix(r.URL.Path, "/api/mv/exclusive/rcmd"):
			_, _ = w.Write([]byte(`{"code":200,"data":[]}`))
		case strings.HasPrefix(r.URL.Path, "/api/mv/toplist"):
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":777,"name":"榜单第一","cover":"http://p1.music.126.net/top.jpg","playCount":99999,"artistName":"林俊杰"}]}`))
		case strings.HasPrefix(r.URL.Path, "/api/mv/first"):
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":888,"name":"首发新曲","cover":"http://p1.music.126.net/new.jpg","playCount":456,"artistName":"许嵩"}]}`))
		case strings.HasPrefix(r.URL.Path, "/api/mv/all"):
			_, _ = w.Write([]byte(`{"data":[{"id":999,"name":"现场版 MV","cover":"http://p1.music.126.net/live.jpg","duration":240000,"playCount":321,"artistId":6452,"artistName":"周杰伦"}],"hasMore":false}`))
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

	list, err := p.GetMusicVideos(t.Context(), pluginv1.GetMusicVideosRequest_builder{BrowseKind: proto.String("featured"), Limit: proto.Int32(10)}.Build())
	if err != nil || len(list.GetVideos()) != 1 || list.GetVideos()[0].GetId() != "555" {
		t.Fatalf("GetMusicVideos(featured): got %v, err=%v", list, err)
	}
	charts, err := p.GetMusicVideos(t.Context(), pluginv1.GetMusicVideosRequest_builder{BrowseKind: proto.String("charts"), Limit: proto.Int32(10)}.Build())
	if err != nil || len(charts.GetVideos()) != 1 || charts.GetVideos()[0].GetId() != "777" {
		t.Fatalf("GetMusicVideos(charts): got %v, err=%v", charts, err)
	}
	newest, err := p.GetMusicVideos(t.Context(), pluginv1.GetMusicVideosRequest_builder{BrowseKind: proto.String("new"), Limit: proto.Int32(10)}.Build())
	if err != nil || len(newest.GetVideos()) != 1 || newest.GetVideos()[0].GetId() != "888" {
		t.Fatalf("GetMusicVideos(new): got %v, err=%v", newest, err)
	}
	live, err := p.GetMusicVideos(t.Context(), pluginv1.GetMusicVideosRequest_builder{BrowseKind: proto.String("live"), Limit: proto.Int32(10)}.Build())
	if err != nil || len(live.GetVideos()) != 1 || live.GetVideos()[0].GetId() != "999" || live.GetVideos()[0].GetKind() != "live" {
		t.Fatalf("GetMusicVideos(live): got %v, err=%v", live, err)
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

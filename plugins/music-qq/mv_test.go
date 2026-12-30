package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestQQMusicVideosAndStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body [4096]byte
		n, _ := r.Body.Read(body[:])
		reqStr := string(body[:n])
		switch {
		case strings.Contains(reqStr, "get_video_rank_list"):
			_, _ = w.Write([]byte(`{"mv_rank":{"data":{"rank_list":[{"rank_data":{"week_play":88888},"video_info":{"vid":"rank1","name":"巅峰 MV","duration":240,"cover_pic":"http://y.gtimg.cn/rank.jpg","singers":[{"mid":"s2","name":"林俊杰"}]}}]}}}`))
		case strings.Contains(reqStr, `"version_id":9`):
			_, _ = w.Write([]byte(`{"mv_list":{"data":{"list":[{"vid":"live1","title":"演唱会现场","duration":310,"playcnt":555,"singers":[{"mid":"s1","name":"周杰伦"}]}]}}}`))
		case strings.Contains(reqStr, "GetAllocMvInfo"):
			_, _ = w.Write([]byte(`{"mv_list":{"data":{"list":[{"vid":"mv123","title":"晴天 MV","duration":269,"playcnt":9999,"singers":[{"mid":"s1","name":"周杰伦"}]}]}}}`))
		case strings.Contains(reqStr, "GetMvUrls"):
			_, _ = w.Write([]byte(`{"getMvUrl":{"data":{"mv123":{"mp4":[{"filetype":30,"freeflow_url":["http://mv.music.tc.qq.com/720.mp4"]},{"filetype":40,"freeflow_url":["http://mv.music.tc.qq.com/1080.mp4"]}]}}}}`))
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
	if err != nil || len(list.GetVideos()) != 1 || list.GetVideos()[0].GetId() != "mv123" {
		t.Fatalf("GetMusicVideos(featured): got %v, err=%v", list, err)
	}

	charts, err := p.GetMusicVideos(t.Context(), pluginv1.GetMusicVideosRequest_builder{BrowseKind: proto.String("charts"), Limit: proto.Int32(10)}.Build())
	if err != nil || len(charts.GetVideos()) != 1 || charts.GetVideos()[0].GetId() != "rank1" || charts.GetVideos()[0].GetPlayCount() != 88888 {
		t.Fatalf("GetMusicVideos(charts): got %v, err=%v", charts, err)
	}

	live, err := p.GetMusicVideos(t.Context(), pluginv1.GetMusicVideosRequest_builder{BrowseKind: proto.String("live"), Limit: proto.Int32(10)}.Build())
	if err != nil || len(live.GetVideos()) != 1 || live.GetVideos()[0].GetId() != "live1" || live.GetVideos()[0].GetKind() != "live" {
		t.Fatalf("GetMusicVideos(live): got %v, err=%v", live, err)
	}

	stream, err := p.GetMusicVideoStream(t.Context(), pluginv1.GetMusicVideoStreamRequest_builder{
		MvId:      proto.String("mv123"),
		MaxHeight: proto.Int32(720),
	}.Build())
	if err != nil {
		t.Fatalf("GetMusicVideoStream: %v", err)
	}
	if stream.GetStreamKind() != pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE ||
		stream.GetHeight() != 720 || stream.GetUrl() != "https://mv.music.tc.qq.com/720.mp4" ||
		len(stream.GetQualities()) != 2 {
		t.Errorf("unexpected stream response: %+v", stream)
	}
}

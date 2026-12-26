package httpserver_test

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/mavioai/mavio/apps/server/internal/playback"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/media/keyframes"
	"github.com/mavioai/mavio/libs/media/probe"
	playbackv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1/playbackv1connect"
)

// TestPlaybackHLS plays a Matroska movie through the API with real
// ffmpeg: remuxed to HLS for a client that takes its codecs but not
// Matroska, and transcoded to a smaller H.264 for one that takes no more
// than 160 pixels wide. Segments are fetched out of order, as seeking
// clients do, and decode with the announced codecs.
func TestPlaybackHLS(t *testing.T) {
	ctx := t.Context()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("integration test: ffmpeg not found on PATH")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("integration test: ffprobe not found on PATH")
	}
	root := t.TempDir()
	path := filepath.Join(root, "Film (2020)", "Film.mkv")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	srt := filepath.Join(t.TempDir(), "subs.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:03,000\nHello there\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gen := exec.CommandContext(ctx, ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440", "-i", srt, "-t", "30", "-map", "0:v", "-map", "1:a", "-map", "2:s",
		"-c:v", "libx264", "-g", "36", "-keyint_min", "36", "-sc_threshold", "0", "-c:a", "aac",
		"-c:s", "srt", "-metadata:s:s:0", "language=eng", path)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("integration test: cannot generate the source: %v\n%s", err, out)
	}

	url, s := startServer(t, func(cfg *playback.Config) {
		if _, err := cfg.UseFFmpeg(ctx, ffmpeg, ffprobe); err != nil {
			t.Fatal(err)
		}
		cfg.SegmentLength = 4 * time.Second
	})
	movie := addMovie(t, s, root, path, ffprobe)
	client := playbackv1connect.NewPlaybackServiceClient(rpcClient(http.DefaultClient, url, withToken(signUp(t, url))))

	video := playbackv1.MediaKind_MEDIA_KIND_VIDEO
	hls := func(subs playbackv1.SubtitleMethod, conditions ...*playbackv1.Condition) *playbackv1.ClientCapabilities {
		return playbackv1.ClientCapabilities_builder{
			Name: new("web"),
			DirectPlay: []*playbackv1.DirectPlayProfile{playbackv1.DirectPlayProfile_builder{
				Kind: &video, Container: new("mp4"), VideoCodec: new("h264"), AudioCodec: new("aac"),
			}.Build()},
			Transcoding: []*playbackv1.TranscodingProfile{playbackv1.TranscodingProfile_builder{
				Kind: &video, Protocol: new(playbackv1.Protocol_PROTOCOL_HLS), Container: new("mp4"),
				VideoCodec: new("h264"), AudioCodec: new("aac"), MaxAudioChannels: new(int32(2)),
				EnableSubtitlesInManifest: new(subs == playbackv1.SubtitleMethod_SUBTITLE_METHOD_HLS),
			}.Build()},
			Subtitles: []*playbackv1.SubtitleProfile{playbackv1.SubtitleProfile_builder{Format: new("vtt"), Method: &subs}.Build()},
			Codecs: []*playbackv1.CodecProfile{playbackv1.CodecProfile_builder{
				Kind: new(playbackv1.CodecKind_CODEC_KIND_VIDEO), Codec: new("h264"), Conditions: conditions,
			}.Build()},
		}.Build()
	}
	external, inManifest := playbackv1.SubtitleMethod_SUBTITLE_METHOD_EXTERNAL, playbackv1.SubtitleMethod_SUBTITLE_METHOD_HLS
	narrow := playbackv1.Condition_builder{
		Property: new(playbackv1.Property_PROPERTY_WIDTH), Op: new(playbackv1.Op_OP_LESS_THAN_EQUAL), Value: new("160"),
	}.Build()

	tests := []struct {
		name   string
		caps   *playbackv1.ClientCapabilities
		method playbackv1.PlayMethod
		reason playbackv1.TranscodeReason
		width  int
	}{
		{"remux", hls(external), playbackv1.PlayMethod_PLAY_METHOD_DIRECT_STREAM, playbackv1.TranscodeReason_TRANSCODE_REASON_CONTAINER_NOT_SUPPORTED, 320},
		{"transcode", hls(inManifest, narrow), playbackv1.PlayMethod_PLAY_METHOD_TRANSCODE, playbackv1.TranscodeReason_TRANSCODE_REASON_VIDEO_RESOLUTION_NOT_SUPPORTED, 160},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := client.StartPlayback(ctx, playbackv1.StartPlaybackRequest_builder{
				ItemId: new(movie.String()), Capabilities: tt.caps,
			}.Build())
			if err != nil {
				t.Fatalf("StartPlayback: %v", err)
			}
			if resp.GetMethod() != tt.method || !slices.Contains(resp.GetTranscodeReasons(), tt.reason) {
				t.Fatalf("StartPlayback = %v %v, want %v for %v", resp.GetMethod(), resp.GetTranscodeReasons(), tt.method, tt.reason)
			}
			base := url + "/" + strings.TrimSuffix(resp.GetUrl(), "master.m3u8")
			master := string(get(t, url+"/"+resp.GetUrl()))
			if !strings.Contains(master, `CODECS="avc1.`) || !strings.Contains(master, "\nmain.m3u8\n") {
				t.Errorf("master playlist:\n%s", master)
			}

			// The embedded subtitle, extracted with ffmpeg.
			subs := resp.GetSubtitles()
			if len(subs) != 1 || subs[0].GetStreamIndex() != 2 || subs[0].GetLanguage() != "eng" {
				t.Fatalf("subtitles = %v", subs)
			}
			vtt, subPlaylist := "", ""
			switch sub := subs[0]; sub.GetMethod() {
			case external:
				if !strings.HasSuffix(sub.GetUrl(), "/subtitles/2.vtt") {
					t.Fatalf("subtitle URL = %q", sub.GetUrl())
				}
				vtt = string(get(t, url+"/"+sub.GetUrl()))
			case inManifest:
				if !strings.Contains(master, `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="eng",LANGUAGE="en"`) ||
					!strings.Contains(master, `URI="subtitles/2.m3u8"`) || !strings.Contains(master, `SUBTITLES="subs"`) {
					t.Errorf("master playlist without the subtitle rendition:\n%s", master)
				}
				subPlaylist = string(get(t, base+"subtitles/2.m3u8"))
				if !strings.Contains(subPlaylist, "\n2-0.vtt\n") || strings.Contains(subPlaylist, "EXT-X-MAP") {
					t.Errorf("subtitle playlist:\n%s", subPlaylist)
				}
				// Segments hold the cues shown during them.
				vtt = string(get(t, base+"subtitles/2-0.vtt"))
				if later := string(get(t, base+"subtitles/2-2.vtt")); later != "WEBVTT\n\n" {
					t.Errorf("subtitle segment 2:\n%s", later)
				}
			default:
				t.Fatalf("subtitle method = %v", sub.GetMethod())
			}
			if !strings.HasPrefix(vtt, "WEBVTT") || !strings.Contains(vtt, "00:00:01.000 --> 00:00:03.000\nHello there") {
				t.Errorf("subtitle:\n%s", vtt)
			}
			media := string(get(t, base+"main.m3u8"))
			segments := strings.Count(media, "#EXTINF:")
			if !strings.Contains(media, `#EXT-X-MAP:URI="init.mp4"`) || segments < 7 {
				t.Fatalf("media playlist:\n%s", media)
			}
			if subPlaylist != "" && !slices.Equal(durations(subPlaylist), durations(media)) {
				t.Errorf("subtitle segments = %v, want the video's %v", durations(subPlaylist), durations(media))
			}
			init := get(t, base+"init.mp4")
			for _, i := range []int{0, segments - 1, 2} {
				data := append(bytes.Clone(init), get(t, base+strconv.Itoa(i)+".mp4")...)
				codec, width, start := videoStream(t, ffprobe, data)
				if codec != "h264" || width != tt.width {
					t.Errorf("segment %d: video %s %dpx wide, want h264 %dpx", i, codec, width, tt.width)
				}
				// The video starts where the subtitle cues are timed from,
				// not delayed by its reordered frames.
				if i == 0 && start != 0 {
					t.Errorf("segment 0: video starts at %v, want 0", start)
				}
			}

			if _, err := client.StopPlayback(ctx, playbackv1.StopPlaybackRequest_builder{
				PlaybackId: new(resp.GetPlaybackId()), Position: durationpb.New(10 * time.Second),
			}.Build()); err != nil {
				t.Fatalf("StopPlayback: %v", err)
			}
			r, err := http.Get(base + "main.m3u8")
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Body.Close()
			if r.StatusCode != http.StatusNotFound {
				t.Errorf("playlist after stop: %d, want 404", r.StatusCode)
			}
		})
	}
}

// addMovie stores a movie in a new library at root, probed from path.
func addMovie(t *testing.T, s interface {
	Libraries() core.LibraryRepository
	Items() core.ItemRepository
	MediaSources() core.MediaSourceRepository
}, root, path, ffprobe string,
) core.ID {
	t.Helper()
	ctx := t.Context()
	lib := core.Library{Name: "Movies", Kind: core.LibraryMovies, Paths: []string{root}}
	if err := s.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	res, err := (&probe.Prober{FFprobe: ffprobe}).Probe(ctx, probe.Request{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	kf, err := (&keyframes.Extractor{FFprobe: ffprobe}).Extract(ctx, "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	item := core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Film", Path: path, Runtime: res.Source.Duration}
	if err := s.Items().Upsert(ctx, item); err != nil {
		t.Fatal(err)
	}
	ms := res.Source
	ms.ID, ms.ItemID, ms.Path, ms.Keyframes = core.NewID(), item.ID, path, kf.Keyframes
	if err := s.MediaSources().Replace(ctx, item.ID, []core.MediaSource{ms}); err != nil {
		t.Fatal(err)
	}
	return item.ID
}

// durations returns the #EXTINF lines of a media playlist.
func durations(playlist string) []string {
	var out []string
	for line := range strings.Lines(playlist) {
		if strings.HasPrefix(line, "#EXTINF:") {
			out = append(out, strings.TrimSpace(line))
		}
	}
	return out
}

func get(t *testing.T, url string) []byte {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d, %v\n%s", url, resp.StatusCode, err, body)
	}
	return body
}

// videoStream returns the codec, width and start time of the video in an
// fMP4 file.
func videoStream(t *testing.T, ffprobe string, data []byte) (string, int, time.Duration) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "segment.mp4")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), ffprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_name,width,start_time", "-of", "csv=p=0", file).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe: %v\n%s", err, out)
	}
	fields := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(fields) != 3 {
		t.Fatalf("ffprobe: %s", out)
	}
	w, _ := strconv.Atoi(fields[1])
	start, err := strconv.ParseFloat(fields[2], 64)
	if err != nil {
		t.Fatalf("ffprobe start time: %s", out)
	}
	return fields[0], w, time.Duration(start * float64(time.Second)).Round(time.Millisecond)
}

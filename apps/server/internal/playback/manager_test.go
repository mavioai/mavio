package playback

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/library/storage"
	"github.com/mavioai/mavio/libs/media/decision"
	"github.com/mavioai/mavio/libs/media/supervisor"
	"github.com/mavioai/mavio/libs/store"
)

// env is a store with one movie, a user signed in and a manager without
// ffmpeg.
type env struct {
	store *store.Store
	m     *Manager
	user  core.User
	sess  core.AuthSession
	movie core.Item
	// source is the movie's media source.
	source core.ID
	file   []byte
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := t.Context()
	s, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mavio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	root := t.TempDir()
	lib := core.Library{Name: "Movies", Kind: core.LibraryMovies, Paths: []string{root}}
	if err := s.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	e := &env{store: s, file: []byte("not really a movie, but bytes to serve")}
	path := filepath.ToSlash(filepath.Join(root, "Film (2020)", "Film.mp4")) // as the scanner records paths
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, e.file, 0o644); err != nil {
		t.Fatal(err)
	}
	srt := filepath.ToSlash(filepath.Join(filepath.Dir(path), "Film.fr.srt"))
	if err := os.WriteFile(srt, []byte("1\r\n00:00:01,000 --> 00:00:02,500\r\nBonjour\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.movie = core.Item{ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindMovie, Name: "Film", Path: path, Runtime: 100 * time.Minute}
	if err := s.Items().Upsert(ctx, e.movie); err != nil {
		t.Fatal(err)
	}
	src := core.MediaSource{
		ID: core.NewID(), ItemID: e.movie.ID, Path: path, Container: "mov,mp4,m4a,3gp,3g2,mj2", Size: int64(len(e.file)),
		Duration: 100 * time.Minute, Bitrate: 4_000_000,
		Streams: []core.MediaStream{
			{
				Index: 0, Kind: core.StreamVideo, Codec: "h264", Profile: "High", Level: 41, Width: 1920, Height: 1080, BitDepth: 8,
				PixelFormat: "yuv420p", FrameRate: core.Rational{Num: 24, Den: 1}, Bitrate: 3_800_000,
			},
			{Index: 1, Kind: core.StreamAudio, Codec: "aac", Language: "eng", Channels: 2, SampleRate: 48000, Default: true},
			{Index: 2, Kind: core.StreamAudio, Codec: "aac", Language: "fre", Channels: 2, SampleRate: 48000},
			{Index: 3, Kind: core.StreamSubtitle, Codec: "subrip", Language: "eng"},
			{Index: 4, Kind: core.StreamSubtitle, Codec: "subrip", Language: "fre", ExternalPath: srt},
		},
	}
	if err := s.MediaSources().Replace(ctx, e.movie.ID, []core.MediaSource{src}); err != nil {
		t.Fatal(err)
	}
	e.source = src.ID
	e.user = core.User{Name: "alice", Kind: core.UserMember, Policy: core.UserPolicy{AllowTranscoding: true}}
	if err := s.Users().Create(ctx, &e.user); err != nil {
		t.Fatal(err)
	}
	e.sess = core.AuthSession{UserID: e.user.ID, DeviceKey: make([]byte, 32), DeviceID: "browser"}
	if err := s.AuthSessions().Create(ctx, &e.sess); err != nil {
		t.Fatal(err)
	}
	e.m = NewManager(Config{Store: s, Dir: t.TempDir(), MetadataDir: t.TempDir()})
	return e
}

// mp4Client plays H.264 and AAC in MP4 directly, with external WebVTT.
var mp4Client = &decision.ClientCapabilities{
	Name:       "test",
	DirectPlay: []decision.DirectPlayProfile{{Kind: decision.Video, Container: "mp4,m4v", VideoCodec: "h264", AudioCodec: "aac"}},
	Subtitles:  []decision.SubtitleProfile{{Format: "vtt", Method: decision.SubtitleExternal}},
}

func (e *env) start(t *testing.T, r Request) *Playback {
	t.Helper()
	if r.User.ID.IsZero() {
		r.User = e.user
	}
	if r.ItemID.IsZero() {
		r.ItemID = e.movie.ID
	}
	if r.Client == nil {
		r.Client = mp4Client
	}
	if r.SessionID.IsZero() {
		r.SessionID = e.sess.ID
	}
	p, err := e.m.Start(t.Context(), r)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return p
}

func (e *env) userData(t *testing.T) core.UserData {
	t.Helper()
	d, err := e.store.UserData().Get(t.Context(), e.user.ID, e.movie.ID)
	if err != nil && !errors.Is(err, core.ErrNotFound) {
		t.Fatal(err)
	}
	return d
}

func TestDirectPlay(t *testing.T) {
	e := newEnv(t)
	p := e.start(t, Request{})
	// The default subtitle mode plays external subtitles.
	if p.Method != decision.DirectPlay || p.HLS() || p.AudioStream != 1 || p.SubtitleStream != 4 {
		t.Fatalf("got = %s, audio %d, subtitle %d; want direct play of audio 1 with subtitle 4", p.Method, p.AudioStream, p.SubtitleStream)
	}
	// Without ffmpeg, only the external file is offered as a file.
	if len(p.Subtitles) != 2 || p.Subtitles[0].Method != decision.SubtitleDrop ||
		p.Subtitles[1].Method != decision.SubtitleExternal || p.Subtitles[1].Format != "vtt" {
		t.Errorf("subtitles = %+v, want the external file as vtt", p.Subtitles)
	}

	srv := httptest.NewServer(e.m.Handler())
	t.Cleanup(srv.Close)
	if p.URL() != "media/"+p.ID+"/stream.mp4" {
		t.Errorf("URL = %q", p.URL())
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/"+p.URL(), nil)
	req.Header.Set("Range", "bytes=4-10")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != string(e.file[4:11]) || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Errorf("range request = %d %q (%s), want 206 %q", resp.StatusCode, body, resp.Header.Get("Content-Type"), e.file[4:11])
	}
	sub := p.SubtitleURL(&p.Subtitles[1])
	if sub != "media/"+p.ID+"/subtitles/4.vtt" {
		t.Fatalf("subtitle URL = %q", sub)
	}
	resp, err = http.Get(srv.URL + "/" + sub)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if want := "WEBVTT\n\n00:00:01.000 --> 00:00:02.500\nBonjour\n\n"; resp.StatusCode != http.StatusOK || string(body) != want || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/vtt") {
		t.Errorf("subtitle = %d %q (%s), want %q", resp.StatusCode, body, resp.Header.Get("Content-Type"), want)
	}
	for _, path := range []string{"/media/unknown/stream.mp4", "/" + strings.TrimSuffix(sub, "vtt") + "srt", "/media/" + p.ID + "/subtitles/3.vtt", "/media/" + p.ID + "/subtitles/04.vtt", "/media/" + p.ID + "/master.m3u8", "/media/" + p.ID + "/stream.mkv"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, resp.StatusCode)
		}
	}
}

// A client drawing ASS itself, as the web UI with JASSUB, gets an ASS file
// as it is, styles kept, and WebVTT for the rest.
func TestStyledSubtitles(t *testing.T) {
	ctx := t.Context()
	e := newEnv(t)
	srcs, err := e.store.MediaSources().ListForItem(ctx, e.movie.ID)
	if err != nil {
		t.Fatal(err)
	}
	src := srcs[0]
	ass := filepath.ToSlash(filepath.Join(filepath.Dir(src.Path), "Film.zh.ass"))
	script := "[Script Info]\nScriptType: v4.00+\nPlayResX: 640\nPlayResY: 360\n\n" +
		"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n" +
		"Style: Sign,Noto Sans SC,48,&H0000FFFF,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,2,0,8,10,10,20,1\n\n" +
		"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:01.00,0:00:02.50,Sign,,0,0,0,,{\\pos(320,40)\\k20}你好\n"
	if err := os.WriteFile(ass, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	src.Streams = append(src.Streams, core.MediaStream{Index: 5, Kind: core.StreamSubtitle, Codec: "ass", Language: "chi", ExternalPath: ass})
	if err := e.store.MediaSources().Replace(ctx, e.movie.ID, []core.MediaSource{src}); err != nil {
		t.Fatal(err)
	}
	client := *mp4Client
	client.Subtitles = []decision.SubtitleProfile{
		{Format: "vtt", Method: decision.SubtitleExternal},
		{Format: "ass", Method: decision.SubtitleExternal},
		{Format: "ssa", Method: decision.SubtitleExternal},
	}
	five := 5
	p := e.start(t, Request{Client: &client, SourceID: src.ID, SubtitleStream: &five})
	if p.Method != decision.DirectPlay || p.SubtitleStream != 5 {
		t.Fatalf("got = %s with subtitle %d, want direct play with subtitle 5", p.Method, p.SubtitleStream)
	}
	formats := map[int]string{}
	for i := range p.Subtitles {
		if s := &p.Subtitles[i]; s.Method == decision.SubtitleExternal {
			formats[s.Stream.Index] = s.Format
		}
	}
	if formats[4] != "vtt" || formats[5] != "ass" {
		t.Fatalf("external formats = %v, want 4 as vtt and 5 as ass", formats)
	}
	var sub string
	for i := range p.Subtitles {
		if p.Subtitles[i].Stream.Index == 5 {
			sub = p.SubtitleURL(&p.Subtitles[i])
		}
	}
	if sub != "media/"+p.ID+"/subtitles/5.ass" {
		t.Fatalf("subtitle URL = %q", sub)
	}
	srv := httptest.NewServer(e.m.Handler())
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/" + sub)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	for _, want := range []string{"Style: Sign,Noto Sans SC,48,", `{\pos(320,40)\k20}你好`, "PlayResX: 640"} {
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), want) {
			t.Errorf("subtitle = %d %q, want it to hold %q", resp.StatusCode, body, want)
		}
	}
	// Every subtitle read as a file is also served whole as WebVTT, for
	// players to draw as the secondary subtitle.
	var text string
	for i := range p.Subtitles {
		if p.Subtitles[i].Stream.Index == 5 {
			text = p.TextURL(&p.Subtitles[i])
		}
	}
	if text != "media/"+p.ID+"/subtitles/5.vtt" {
		t.Fatalf("text URL = %q", text)
	}
	resp, err = http.Get(srv.URL + "/" + text)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "WEBVTT") || !strings.Contains(string(body), "你好") {
		t.Errorf("text = %d %q, want WebVTT holding 你好", resp.StatusCode, body)
	}
}

func TestProgressAndStop(t *testing.T) {
	ctx := t.Context()
	e := newEnv(t)
	var logged []core.Activity
	e.m.cfg.Record = func(_ context.Context, a core.Activity) { logged = append(logged, a) }
	changes := 0
	e.m.cfg.OnChange = func(user, session core.ID) {
		if user != e.user.ID || session != e.sess.ID {
			t.Errorf("change of user %v session %v", user, session)
		}
		changes++
	}
	p := e.start(t, Request{SourceID: e.source, AudioStream: new(2), SubtitleStream: new(3)})
	if changes != 1 || e.m.NowPlaying(e.sess.ID) != p || e.m.NowPlaying(core.NewID()) != nil {
		t.Errorf("after start: %d changes, now playing %v", changes, e.m.NowPlaying(e.sess.ID))
	}
	if d := e.userData(t); d.AudioStream == nil || *d.AudioStream != 2 || d.SubtitleStream == nil || *d.SubtitleStream != 3 {
		t.Errorf("remembered streams = %v, %v; want 2, 3", d.AudioStream, d.SubtitleStream)
	}
	// Pausing is a change, reporting while paused not.
	for range 2 {
		if err := e.m.Progress(ctx, e.user.ID, p.ID, 30*time.Minute, true); err != nil {
			t.Fatal(err)
		}
	}
	if st := p.State(); changes != 2 || !st.Paused || st.Position != 30*time.Minute {
		t.Errorf("after pausing: %d changes, state %+v", changes, st)
	}
	if d := e.userData(t); d.Position != 30*time.Minute || d.Played {
		t.Errorf("after progress: position %v, played %v", d.Position, d.Played)
	}
	if err := e.m.Progress(ctx, core.NewID(), p.ID, time.Minute, false); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("progress of another user's playback: %v, want ErrNotFound", err)
	}
	// Reports past the end count the play once.
	for _, pos := range []time.Duration{95 * time.Minute, 97 * time.Minute} {
		if err := e.m.Progress(ctx, e.user.ID, p.ID, pos, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.m.Stop(ctx, e.user.ID, p.ID, new(98*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if d := e.userData(t); !d.Played || d.PlayCount != 1 || d.Position != 0 || d.LastPlayedAt == nil {
		t.Errorf("after stop: %+v; want played once without a position", d)
	}
	if changes != 4 || e.m.NowPlaying(e.sess.ID) != nil {
		t.Errorf("after stop: %d changes, now playing %v", changes, e.m.NowPlaying(e.sess.ID))
	}
	if err := e.m.Stop(ctx, e.user.ID, p.ID, nil); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("second Stop: %v, want ErrNotFound", err)
	}
	// The log keeps the start and the stop, which played the item.
	if len(logged) != 2 || logged[0].Type != "playback.started" || logged[1].Type != "playback.stopped" {
		t.Fatalf("logged = %+v, want a start and a stop", logged)
	}
	if a := logged[1]; a.UserID != e.user.ID || a.ItemID != e.movie.ID || a.Title != "alice stopped playing Film" ||
		a.Attributes["position"] != "5880000" || a.Attributes["played"] != "true" || a.Attributes["playback"] != p.ID {
		t.Errorf("stop = %+v", a)
	}

	// The next playback starts with the remembered streams.
	next := e.start(t, Request{})
	if next.AudioStream != 2 {
		t.Errorf("next playback audio = %d, want the remembered 2", next.AudioStream)
	}
}

// A JAV work plays as a movie does.
func TestJAVPlays(t *testing.T) {
	e := newEnv(t)
	jav := e.movie
	jav.Kind, jav.Code, jav.CodeKey = core.KindJAV, "SSIS-001", "SSIS00001"
	if err := e.m.cfg.Store.Items().Upsert(t.Context(), jav); err != nil {
		t.Fatal(err)
	}
	if p := e.start(t, Request{}); p.Method != decision.DirectPlay {
		t.Errorf("got = %s, want = direct play", p.Method)
	}
}

func TestStartErrors(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	hevcOnly := &decision.ClientCapabilities{
		Name:        "hevc",
		DirectPlay:  []decision.DirectPlayProfile{{Kind: decision.Video, Container: "mp4", VideoCodec: "hevc", AudioCodec: "aac"}},
		Transcoding: []decision.TranscodingProfile{{Kind: decision.Video, Context: decision.Streaming, Protocol: decision.HTTP, Container: "mkv", VideoCodec: "hevc", AudioCodec: "aac"}},
	}
	tests := []struct {
		name string
		r    Request
		want error
	}{
		{"unknown item", Request{ItemID: core.NewID()}, core.ErrNotFound},
		{"other library", Request{User: core.User{ID: e.user.ID, Access: core.LibraryAccess{Libraries: []core.ID{core.NewID()}}}}, core.ErrNotFound},
		{"rating", Request{User: core.User{ID: e.user.ID, Access: core.LibraryAccess{ContentLimits: core.ContentLimits{MaxParentalRating: new(1), BlockUnrated: true}}}}, core.ErrNotFound},
		{"no ffmpeg", Request{Client: hevcOnly}, ErrNoSource},
		{"stream without source", Request{AudioStream: new(1), SourceID: core.NilID}, core.ErrInvalid},
	}
	for _, tt := range tests {
		r := tt.r
		if r.User.ID.IsZero() {
			r.User = e.user
		}
		if r.ItemID.IsZero() {
			r.ItemID = e.movie.ID
		}
		if r.Client == nil {
			r.Client = mp4Client
		}
		if _, err := e.m.Start(ctx, r); !errors.Is(err, tt.want) {
			t.Errorf("%s: Start = %v, want %v", tt.name, err, tt.want)
		}
	}

	// Progressive transcodes are served as one stream.
	e.m.cfg.FFmpeg = func(_ context.Context, _ []string) (supervisor.Process, error) { return nil, errors.New("unused") }
	if _, err := e.m.Start(ctx, Request{User: e.user, ItemID: e.movie.ID, Client: hevcOnly}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("progressive transcode without an ffmpeg path: Start = %v, want ErrUnsupported", err)
	}
	e.m.cfg.FFmpegPath = "ffmpeg"
	p, err := e.m.Start(ctx, Request{User: e.user, ItemID: e.movie.ID, Client: hevcOnly})
	if err != nil || p.Method != decision.Transcode || p.URL() != "media/"+p.ID+"/stream."+p.progExt || p.HLS() {
		t.Errorf("progressive transcode: Start = %+v, %v", p, err)
	}
	_ = e.m.Stop(ctx, e.user.ID, p.ID, nil)
	// A client without HLS that does not take the source's container gets
	// a remux into its progressive profile's, not into the source's.
	tsOnly := &decision.ClientCapabilities{
		Name:        "ts",
		DirectPlay:  []decision.DirectPlayProfile{{Kind: decision.Video, Container: "ts", VideoCodec: "h264", AudioCodec: "aac"}},
		Transcoding: []decision.TranscodingProfile{{Kind: decision.Video, Context: decision.Streaming, Protocol: decision.HTTP, Container: "ts", VideoCodec: "h264", AudioCodec: "aac"}},
	}
	p, err = e.m.Start(ctx, Request{User: e.user, ItemID: e.movie.ID, SourceID: e.source, SubtitleStream: new(-1), Client: tsOnly})
	if err != nil || p.Method != decision.DirectStream || p.progExt != "ts" || p.URL() != "media/"+p.ID+"/stream.ts" {
		t.Errorf("remux for a client without HLS: Start = %+v, %v; want a direct stream to stream.ts", p, err)
	}
	_ = e.m.Stop(ctx, e.user.ID, p.ID, nil)
	noDownloads := e.user
	noDownloads.Access.AllowDownload = false
	if _, err := e.m.Start(ctx, Request{User: noDownloads, ItemID: e.movie.ID, Client: mp4Client, Download: true}); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("download without permission: Start = %v, want ErrNotAllowed", err)
	}

	limited := e.user
	limited.Policy.MaxSessions = 1
	e.start(t, Request{User: limited})
	if _, err := e.m.Start(ctx, Request{User: limited, ItemID: e.movie.ID, Client: mp4Client}); !errors.Is(err, ErrTooManyPlaybacks) {
		t.Errorf("second playback: Start = %v, want ErrTooManyPlaybacks", err)
	}
}

// A remux of video without keyframes encodes the video instead, and
// queues their extraction.
func TestNoKeyframes(t *testing.T) {
	e := newEnv(t)
	e.m.cfg.FFmpeg = func(context.Context, []string) (supervisor.Process, error) { return nil, errors.New("unused") }
	hls := &decision.ClientCapabilities{
		Name: "hls",
		Transcoding: []decision.TranscodingProfile{{
			Kind: decision.Video, Context: decision.Streaming, Protocol: decision.HLS, Container: "mp4", VideoCodec: "h264", AudioCodec: "aac",
		}},
		// Subtitles that would be burned in force encoding anyway.
		Subtitles: []decision.SubtitleProfile{{Format: "vtt", Method: decision.SubtitleExternal}},
	}
	p := e.start(t, Request{Client: hls})
	if !p.HLS() || p.Method != decision.Transcode || p.variant.Codecs[0] == "" {
		t.Errorf("got = %s, HLS %v; want a transcode", p.Method, p.HLS())
	}
	job := library.KeyframesJob(e.movie.ID, time.Now(), library.KeyframesUrgent)
	if added, err := e.store.Jobs().Enqueue(t.Context(), &job); err != nil || added {
		t.Errorf("keyframe job queued again = %v, %v; want it pending already", added, err)
	}
}

func TestCheck(t *testing.T) {
	ctx := t.Context()
	e := newEnv(t)
	var stopped []string
	e.m.cfg.Record = func(_ context.Context, a core.Activity) {
		if a.Type == "playback.stopped" {
			stopped = append(stopped, a.Attributes["playback"]+" "+a.Attributes["position"])
		}
	}
	idle := e.start(t, Request{Start: 40 * time.Minute})
	active := e.start(t, Request{})
	idle.lastActive = time.Now().Add(-2 * e.m.cfg.IdleTimeout)

	e.m.check(ctx)
	if e.m.Get(idle.ID) != nil || e.m.Get(active.ID) == nil {
		t.Fatalf("after check: idle kept %v, active kept %v; want only the active one", e.m.Get(idle.ID) != nil, e.m.Get(active.ID) != nil)
	}
	if d := e.userData(t); d.Position != 40*time.Minute {
		t.Errorf("expired playback position = %v, want 40m", d.Position)
	}

	// Signing out ends the session's playbacks.
	if err := e.store.AuthSessions().Delete(ctx, e.sess.ID); err != nil {
		t.Fatal(err)
	}
	e.m.check(ctx)
	if e.m.Get(active.ID) != nil {
		t.Error("playback of a signed-out session kept")
	}
	if want := []string{idle.ID + " 2400000", active.ID + " 0"}; !slices.Equal(stopped, want) {
		t.Errorf("logged stops = %q, want %q", stopped, want)
	}
}

func TestCheckDevice(t *testing.T) {
	e := newEnv(t)
	device, listed := core.NewID(), true
	e.m.cfg.Device = func(session core.ID) bool { return listed && session == device }
	p := e.start(t, Request{SessionID: device})
	// A device has no sign-in; its playbacks last while it is listed.
	e.m.check(t.Context())
	if e.m.Get(p.ID) == nil {
		t.Fatal("playback of a listed device ended")
	}
	listed = false
	e.m.check(t.Context())
	if e.m.Get(p.ID) != nil {
		t.Error("playback of a device no longer listed kept")
	}
}

func TestQuietWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t)
		gate := storage.NewQuietGate(3 * time.Second)
		e.m.cfg.QuietGate = gate
		e.start(t, Request{SourceID: e.source})
		// Starting quiets background I/O for a while, not for the whole
		// playback.
		if !gate.Quiet() {
			t.Error("background I/O not quiet after starting a playback")
		}
		time.Sleep(4 * time.Second)
		if gate.Quiet() {
			t.Error("background I/O still quiet without media requests")
		}
	})
}

func TestRemoteSource(t *testing.T) {
	e := newEnv(t)
	remote := core.MediaSource{
		ID: core.NewID(), ItemID: e.movie.ID, Path: "https://media.example/films/Film.MP4?token=1", Name: "Remote",
		Container: "mov,mp4,m4a,3gp,3g2,mj2", Duration: 100 * time.Minute, Bitrate: 4_000_000,
		Streams: []core.MediaStream{
			{Index: 0, Kind: core.StreamVideo, Codec: "h264", Width: 1920, Height: 1080, BitDepth: 8, PixelFormat: "yuv420p"},
			{Index: 1, Kind: core.StreamAudio, Codec: "aac", Channels: 2, SampleRate: 48000},
		},
	}
	var remoteCalls int
	e.m = NewManager(Config{Store: e.store, Dir: t.TempDir(), MetadataDir: t.TempDir(), RemoteSources: func(context.Context, core.Item) []core.MediaSource {
		remoteCalls++
		return []core.MediaSource{remote}
	}})
	// Local sources come first and do not invoke RemoteSources on Start.
	if p := e.start(t, Request{}); p.Remote() || p.Source().ID != e.source {
		t.Errorf("got = %s (remote %v), want the local source %s", p.Source().ID, p.Remote(), e.source)
	}
	if remoteCalls != 0 {
		t.Errorf("remoteCalls after local start = %d, want 0", remoteCalls)
	}
	p := e.start(t, Request{SourceID: remote.ID})
	if remoteCalls != 1 {
		t.Errorf("remoteCalls after remote start = %d, want 1", remoteCalls)
	}
	if !p.Remote() || p.Method != decision.DirectPlay || p.URL() != "media/"+p.ID+"/stream.mp4" {
		t.Fatalf("got = %s %s (remote %v), want direct play of the remote source as stream.mp4", p.Method, p.URL(), p.Remote())
	}
	srv := httptest.NewServer(e.m.Handler())
	t.Cleanup(srv.Close)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(srv.URL + "/" + p.URL())
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != remote.Path {
		t.Errorf("GET = %d %q, want a redirect to %q", resp.StatusCode, resp.Header.Get("Location"), remote.Path)
	}
}

type fakeAudioTranscoder struct{}

func (fakeAudioTranscoder) CanEncodeAudio(string) bool      { return true }
func (fakeAudioTranscoder) CanExtractSubtitles(string) bool { return false }

func TestZeroSessionSurvivesCheckAndCueSlicesProgressive(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	// Create a Music library with a monolithic FLAC image + CUE virtual track.
	musicRoot := t.TempDir()
	lib := core.Library{Name: "Music", Kind: core.LibraryMusic, Paths: []string{musicRoot}}
	if err := e.store.Libraries().Create(ctx, &lib); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.ToSlash(filepath.Join(musicRoot, "Album", "CDImage.flac"))
	if err := os.MkdirAll(filepath.Dir(imgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, []byte("fLaC_FAKE_MONOLITHIC_DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	track := core.Item{
		ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindTrack,
		Name: "Track 2", Path: imgPath + "#track=02", Runtime: 3 * time.Minute,
	}
	if err := e.store.Items().Upsert(ctx, track); err != nil {
		t.Fatal(err)
	}
	src := core.MediaSource{
		ID: core.NewID(), ItemID: track.ID, Path: imgPath, Container: "flac",
		Size: 1024, Duration: 3 * time.Minute, Bitrate: 900_000,
		CueStart: 2 * time.Minute, CueEnd: 5 * time.Minute,
		Streams: []core.MediaStream{
			{Index: 0, Kind: core.StreamAudio, Codec: "flac", Channels: 2, SampleRate: 44100, Default: true},
		},
	}
	if err := e.store.MediaSources().Replace(ctx, track.ID, []core.MediaSource{src}); err != nil {
		t.Fatal(err)
	}

	e.m = NewManager(Config{
		Store: e.store, Dir: t.TempDir(), MetadataDir: t.TempDir(),
		FFmpegPath:  "/usr/bin/ffmpeg",
		FFmpeg:      func(context.Context, []string) (supervisor.Process, error) { return nil, errors.New("unused") },
		Builder:     &decision.Builder{Transcoder: fakeAudioTranscoder{}},
		IdleTimeout: 5 * time.Minute,
	})
	caps := &decision.ClientCapabilities{
		Name: "OpenSubsonic",
		DirectPlay: []decision.DirectPlayProfile{
			{Kind: decision.Audio, Container: "flac,mp3"},
		},
		Transcoding: []decision.TranscodingProfile{
			{Kind: decision.Audio, Context: decision.Streaming, Protocol: decision.HTTP, Container: "flac", AudioCodec: "flac"},
		},
	}
	// Start playback with SessionID = zero UUID (as plugins via Mavio-User do) and Start = 15s.
	p, err := e.m.Start(ctx, Request{
		User: e.user, ItemID: track.ID, Client: caps, Start: 15 * time.Second,
	})
	if err != nil {
		t.Fatalf("Start CUE track: %v", err)
	}
	if p.Method == decision.DirectPlay {
		t.Fatalf("CUE track must not DirectPlay monolithic file")
	}
	if p.progressive == nil {
		t.Fatalf("expected progressive ffmpeg job for CUE track")
	}
	wantStart := 2*time.Minute + 15*time.Second
	wantDur := 2*time.Minute + 45*time.Second
	if p.progressive.Start != wantStart || p.progressive.Duration != wantDur {
		t.Fatalf("progressive CUE slice = (%v, %v), want (%v, %v)", p.progressive.Start, p.progressive.Duration, wantStart, wantDur)
	}

	// check() must NOT kill a zero-SessionID playback while not idle.
	e.m.check(ctx)
	if e.m.Get(p.ID) == nil {
		t.Fatalf("zero-SessionID playback was prematurely killed by check()")
	}

	// Stop(Position=0) must free the playback without incrementing PlayCount.
	zero := time.Duration(0)
	if err := e.m.Stop(ctx, e.user.ID, p.ID, &zero); err != nil {
		t.Fatalf("Stop(pos=0): %v", err)
	}
	if ud, err := e.store.UserData().Get(ctx, e.user.ID, track.ID); err == nil && ud.PlayCount > 0 {
		t.Fatalf("Stop(pos=0) incremented PlayCount = %d, want 0", ud.PlayCount)
	}
}

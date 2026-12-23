package subtitles

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/media/vad"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// AudioPath is the pattern of the route serving videos' audio to plugins
// through the host API: to recognizers transcribing subtitles, and to
// subtitle provider plugins.
const AudioPath = "GET /subtitles/audio/{token}"

// audioBase is the URL of the audio route in the host API.
const audioBase = "http://mavio.host/subtitles/audio/"

// audioTTL is how long an audio URL serves after a search or download
// last gave it.
const audioTTL = 24 * time.Hour

// audioGrant is a video whose audio a URL serves, or the file in a
// transcription's work folder its audio was extracted to.
type audioGrant struct {
	lib     core.Library
	path    string
	file    string
	expires time.Time
}

// audioURL returns the URL serving the audio of the target's video to
// provider plugins, or "" when the server does not read it: on cloud
// drives, whose reads are counted, or without ffmpeg.
func (r *Runtime) audioURL(ctx context.Context, t *target) string {
	if r.FFmpeg == "" || !r.readable(ctx, t.source().Path) {
		return ""
	}
	return r.grantAudio(t)
}

// grantAudio returns the URL serving the audio of the target's video
// wherever it is stored: on cloud drives only for transcriptions asked
// for by hand. The URL's token is unguessable, and kept while searches,
// downloads and transcriptions give it.
func (r *Runtime) grantAudio(t *target) string { return r.grant(t, "") }

// grantFile returns the URL serving the audio of the target's video from
// the file it was extracted to.
func (r *Runtime) grantFile(t *target, file string) string { return r.grant(t, file) }

// revoke stops a URL serving audio.
func (r *Runtime) revoke(audioURL string) {
	r.audioMu.Lock()
	defer r.audioMu.Unlock()
	token := strings.TrimPrefix(audioURL, audioBase)
	if g, ok := r.audioGrants[token]; ok {
		delete(r.audioGrants, token)
		delete(r.audioTokens, g.path+"\x00"+g.file)
	}
}

func (r *Runtime) grant(t *target, file string) string {
	return r.grantPath(t.lib, t.source().Path, file)
}

// grantOf returns what an audio URL serves; false when it is not one of
// the server's, or no longer serves.
func (r *Runtime) grantOf(audioURL string) (audioGrant, bool) {
	token, ok := strings.CutPrefix(audioURL, audioBase)
	if !ok {
		return audioGrant{}, false
	}
	r.audioMu.Lock()
	defer r.audioMu.Unlock()
	g, ok := r.audioGrants[token]
	if !ok || r.now().After(g.expires) {
		return audioGrant{}, false
	}
	return *g, true
}

// grantPath returns the URL serving the audio of a video of a library,
// from the file it was extracted to when file is set.
func (r *Runtime) grantPath(lib core.Library, videoPath, file string) string {
	key := videoPath + "\x00" + file
	now := r.now()
	r.audioMu.Lock()
	defer r.audioMu.Unlock()
	if r.audioGrants == nil {
		r.audioGrants, r.audioTokens = map[string]*audioGrant{}, map[string]string{}
	}
	for token, g := range r.audioGrants {
		if now.After(g.expires) {
			delete(r.audioGrants, token)
			delete(r.audioTokens, g.path+"\x00"+g.file)
		}
	}
	token, ok := r.audioTokens[key]
	if !ok {
		token = rand.Text()
		r.audioTokens[key] = token
	}
	r.audioGrants[token] = &audioGrant{lib: lib, path: videoPath, file: file, expires: now.Add(audioTTL)}
	return audioBase + token
}

// audioStreams returns a video's audio streams as provider plugins take
// them.
func audioStreams(streams []core.MediaStream) []*pluginv1.SubtitleAudioStream {
	var out []*pluginv1.SubtitleAudioStream
	for _, st := range streams {
		if st.Kind != core.StreamAudio || st.ExternalPath != "" {
			continue
		}
		s := &pluginv1.SubtitleAudioStream{}
		s.SetIndex(int32(len(out)))
		s.SetLanguage(st.Language)
		out = append(out, s)
	}
	return out
}

// AudioHandler serves AudioPath: an audio stream of the video a token
// grants, as 16 kHz mono 16-bit little-endian PCM, padded or trimmed at
// its start to begin with the video, as Bazarr's Whisper provider
// encodes it. The query parameter "stream" picks the audio stream, from
// 0; "start" starts it that many seconds in; "seconds" serves only that
// many seconds.
func (r *Runtime) AudioHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.audioMu.Lock()
		g, ok := r.audioGrants[req.PathValue("token")]
		r.audioMu.Unlock()
		if !ok || r.now().After(g.expires) {
			http.NotFound(w, req)
			return
		}
		q := req.URL.Query()
		stream, start, seconds := 0, 0, 0
		for name, v := range map[string]*int{"stream": &stream, "start": &start, "seconds": &seconds} {
			if s := q.Get(name); s != "" {
				n, err := strconv.Atoi(s)
				if err != nil || n < 0 {
					http.Error(w, "invalid "+name, http.StatusBadRequest)
					return
				}
				*v = n
			}
		}
		if err := r.serveAudio(req.Context(), w, g, stream, start, seconds); err != nil {
			r.logger().WarnContext(req.Context(), "serve audio", "path", g.path, "err", err)
		}
	})
}

// headerWriter writes the response's header before its first bytes, so
// that failures before them are answered with an error.
type headerWriter struct {
	w       http.ResponseWriter
	started bool
}

func (h *headerWriter) Write(p []byte) (int, error) {
	if !h.started {
		h.started = true
		h.w.Header().Set("Content-Type", "application/octet-stream")
		h.w.WriteHeader(http.StatusOK)
	}
	return h.w.Write(p)
}

// audioInput returns what ffmpeg reads a video of a library from, and
// closes its storage once ffmpeg is done; the error tells the HTTP
// status of what failed.
func (r *Runtime) audioInput(ctx context.Context, lib core.Library, videoPath string) (string, func(), int, error) {
	root, name, ok := library.RootOf(lib.Paths, videoPath)
	if !ok {
		return "", nil, http.StatusNotFound, fmt.Errorf("%s is outside the library's folders", videoPath)
	}
	st, err := r.Storages.Open(ctx, root)
	if err != nil {
		return "", nil, http.StatusServiceUnavailable, err
	}
	input, err := st.MediaURL(core.WithReadIntent(ctx, core.ReadIntent{Kind: core.ReadBackground}), name)
	if err != nil {
		st.Close()
		return "", nil, http.StatusServiceUnavailable, err
	}
	return input, func() { st.Close() }, 0, nil
}

func (r *Runtime) serveAudio(ctx context.Context, w http.ResponseWriter, g *audioGrant, stream, start, seconds int) error {
	if g.file != "" {
		return serveFile(w, g.file, stream, start, seconds)
	}
	input, done, status, err := r.audioInput(ctx, g.lib, g.path)
	if err != nil {
		http.Error(w, http.StatusText(status), status)
		return err
	}
	defer done()
	cmd := exec.CommandContext(ctx, r.FFmpeg, ffmpegAudioArgs(input, stream, start, seconds, "-")...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	hw := &headerWriter{w: w}
	cmd.Stdout = hw
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		if !hw.started {
			http.Error(w, "audio unavailable", http.StatusUnprocessableEntity)
		}
		return fmt.Errorf("ffmpeg: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	if !hw.started {
		http.Error(w, "no audio", http.StatusUnprocessableEntity)
		return errors.New("no audio")
	}
	return nil
}

// serveFile serves the audio extracted to a file: its only stream, from
// start seconds in, all of it or seconds of it.
func serveFile(w http.ResponseWriter, file string, stream, start, seconds int) error {
	if stream != 0 {
		http.Error(w, "no such audio stream", http.StatusNotFound)
		return fmt.Errorf("%s holds one audio stream, not %d", file, stream)
	}
	f, err := os.Open(file)
	if err != nil {
		http.Error(w, "audio unavailable", http.StatusNotFound)
		return err
	}
	defer f.Close()
	if _, err := f.Seek(int64(start)*vad.SampleRate*2, io.SeekStart); err != nil {
		http.Error(w, "audio unavailable", http.StatusInternalServerError)
		return err
	}
	var rd io.Reader = f
	if seconds > 0 {
		rd = io.LimitReader(f, int64(seconds)*vad.SampleRate*2)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, err = io.Copy(w, rd)
	return err
}

// ffmpegAudioArgs returns the ffmpeg arguments writing to out seconds (all
// when not positive) of the stream'th audio stream of input from start,
// seeking the input there, as 16 kHz mono 16-bit samples; the audio is
// padded at its start to begin with the video, or with start.
func ffmpegAudioArgs(input string, stream, start, seconds int, out string) []string {
	args := []string{"-v", "error", "-nostdin"}
	if start > 0 {
		args = append(args, "-ss", strconv.Itoa(start))
	}
	args = append(args, "-i", input, "-map", "0:a:"+strconv.Itoa(stream), "-vn", "-sn", "-dn",
		"-ac", "1", "-ar", strconv.Itoa(vad.SampleRate),
		"-af", "highpass=f=80,aresample=async=1:first_pts=0:center_mix_level=1.0:surround_mix_level=0.35:lfe_mix_level=0")
	if seconds > 0 {
		args = append(args, "-t", strconv.Itoa(seconds))
	}
	args = append(args, "-c:a", "pcm_s16le", "-f", "s16le")
	if out != "-" {
		args = append(args, "-y")
	}
	return append(args, out)
}

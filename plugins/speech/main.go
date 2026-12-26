// Command speech is Mavio's voice and speech-to-text plugin, a Go process
// plugin built on Pipego: voice sessions of the assistant (VOICE_SESSION),
// subtitle transcription from video audio (SPEECH_TO_TEXT), and local model
// downloads (TASK_RUNNER).
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/mavioai/mavio/libs/plugin/guest"
	"github.com/mavioai/mavio/libs/plugin/guest/process"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// ID is the plugin's ID, as its manifest gives it.
const ID = "dev.mavio.speech"

// Version is the plugin's version; builds set it with
// -ldflags "-X main.Version=…".
var Version = "0.1.0"

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	root := guest.DataDir()
	if root == "" {
		root = "."
	}
	host := guest.HostClient()
	p, err := newPlugin(ctx, pluginOptions{
		modelsDir: filepath.Join(root, "models"),
		host:      host,
		log:       log,
	})
	if err != nil {
		log.Error("open plugin", "err", err)
		os.Exit(1)
	}
	defer p.close(context.Background())

	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterVoiceSessionServiceHandler(guest.Server(), p.sessions)
	pluginv1connect.RegisterSpeechToTextServiceHandler(guest.Server(), p.transcription)
	pluginv1connect.RegisterTaskRunnerServiceHandler(guest.Server(), p.tasks)
	guest.Handle("GET "+voicePrefix+"{session_id}", http.HandlerFunc(p.sessions.handleWebSocket))

	if err := process.Serve(ctx, ID); err != nil {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}

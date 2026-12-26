// Command ai is Mavio's AI plugin, a Go process plugin built on PiG: an AI
// gateway to the providers PiG supports, with their credentials and logins,
// as the AI_GATEWAY capability, and agent sessions kept by PiG's durable
// harness, as AGENT_SESSION.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/mavioai/mavio/libs/plugin/guest"
	"github.com/mavioai/mavio/libs/plugin/guest/process"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// ID is the plugin's ID, as its manifest gives it.
const ID = "dev.mavio.ai"

// Version is the plugin's version; builds set it with
// -ldflags "-X main.Version=…".
var Version = "0.1.0"

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p, err := openPlugin(ctx, pluginOptions{
		dataDir:  guest.DataDir(),
		deviceID: guest.DeviceID(),
		log:      log,
	})
	if err != nil {
		log.Error("open plugin", "err", err)
		os.Exit(1)
	}
	defer func() {
		if err := p.close(context.Background()); err != nil {
			log.Error("close plugin", "err", err)
		}
	}()

	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAiGatewayServiceHandler(guest.Server(), p.gateway)
	pluginv1connect.RegisterAgentSessionServiceHandler(guest.Server(), p.sessions)

	if err := process.Serve(ctx, ID); err != nil {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}

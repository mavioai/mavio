// Command scraper-jav is Mavio's JAV plugin (docs/jav.md §8), a process
// plugin providing metadata, images, genres and lists of JAV works: each
// code's system routes it to a chain of sites, asked stage by stage until
// the required fields are complete, their records settled field by field.
// Providing JAV metadata is the JAV capability: the jav library kind
// appears only while this plugin is installed and enabled.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/mavioai/mavio/libs/plugin/guest"
	"github.com/mavioai/mavio/libs/plugin/guest/process"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// ID is the plugin's ID, as its manifest gives it.
const ID = "dev.mavio.scraper-jav"

// Version is the plugin's version; builds set it with
// -ldflags "-X main.Version=…".
var Version = "0.1.0"

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := newPlugin(log, Version, guest.DataDir(), lazyHost{}, sites())
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMetadataProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterImageProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterGenreProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterListProviderServiceHandler(guest.Server(), p)
	if err := process.Serve(ctx, ID); err != nil {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}

// lazyHost reaches the host API through the client process.Serve sets up.
type lazyHost struct{}

func (lazyHost) client() pluginv1connect.HostServiceClient {
	return pluginv1connect.NewHostServiceClient(guest.HostConnectClient())
}

// ListProxies implements proxy.Lister.
func (h lazyHost) ListProxies(ctx context.Context, req *pluginv1.ListProxiesRequest) (*pluginv1.ListProxiesResponse, error) {
	return h.client().ListProxies(ctx, req)
}

// SolveChallenge implements challenge.Solver.
func (h lazyHost) SolveChallenge(ctx context.Context, req *pluginv1.SolveChallengeRequest) (*pluginv1.SolveChallengeResponse, error) {
	return h.client().SolveChallenge(ctx, req)
}

// Command scraper-bangumi is the metadata provider for Bangumi (bgm.tv):
// the Chinese titles, original titles, aliases, overviews, air dates,
// ratings and posters of anime series and their seasons, each season of
// an anime being a subject of its own, under the external ID "bangumi" on
// the season. Subjects are looked up by a known ID, else matched by the
// title and year, as MoviePilot's Bangumi module matches them; a season
// named only by its number is found among its series' subjects by the
// season each names. It builds
// as plugin.wasm (GOOS=wasip1, -buildmode=c-shared) and, for the process
// runtime, as a native executable. Requests carry Mavio's User-Agent, as
// Bangumi asks of API clients, and an administrator's access token when
// one is configured.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

//go:embed manifest.json
var manifestJSON []byte

// shipped is the manifest shipped next to the plugin, which Describe
// returns as is.
var shipped = func() *pluginv1.Manifest {
	m := &pluginv1.Manifest{}
	if err := protojson.Unmarshal(manifestJSON, m); err != nil {
		panic(fmt.Sprintf("manifest.json: %v", err))
	}
	return m
}()

// defaultBaseURL is Bangumi's API.
const defaultBaseURL = "https://api.bgm.tv"

// userAgent is the User-Agent of requests to Bangumi, which asks API
// clients to name themselves.
func userAgent() string {
	return "mavio/" + shipped.GetVersion() + " (https://github.com/mavioai/mavio)"
}

func init() {
	p := &plugin{baseURL: defaultBaseURL}
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMetadataProviderServiceHandler(guest.Server(), p)
}

// config is the plugin's configuration, as described by the manifest's
// schema.
type config struct {
	AccessToken string `json:"access_token"`
}

// plugin implements the lifecycle and metadata provider services.
type plugin struct {
	baseURL string

	mu  sync.RWMutex
	cfg config
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var cfg config
	if s := req.GetConfigJson(); s != "" {
		if err := json.Unmarshal([]byte(s), &cfg); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "configuration: %v", err).WithCause(err)
		}
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

// Health is always healthy: Bangumi's API needs no key.
func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

func (p *plugin) client() *client {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return &client{http: guest.HTTPClient(), baseURL: p.baseURL, token: p.cfg.AccessToken, userAgent: userAgent()}
}

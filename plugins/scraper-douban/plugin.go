// Command scraper-douban is the provider of Douban's metadata of movies,
// series and their seasons, which are subjects of their own on Douban: the
// Chinese title, the original title, aliases by which releases name them,
// the overview, genres, countries, year, cast and crew and poster; of
// Douban's ratings; and of Douban's collections of movies and series as
// catalogs to discover and import lists. Douban has no public API, so it
// calls the API of Douban's Android app (Frodo), signed as the app signs
// its requests, as MoviePilot's DoubanApi does. It builds as plugin.wasm
// (GOOS=wasip1, -buildmode=c-shared) and, for the process runtime, as a
// native executable.
package main

import (
	"context"
	_ "embed"
	"fmt"
	"time"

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

func init() {
	p := &plugin{frodo: newFrodo(guest.HTTPClient, time.Now)}
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMetadataProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterRatingsProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterDiscoveryProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterListProviderServiceHandler(guest.Server(), p)
}

// plugin implements the lifecycle, metadata provider, ratings provider,
// discovery provider and list provider services. It takes no
// configuration.
type plugin struct {
	frodo *frodo
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(context.Context, *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

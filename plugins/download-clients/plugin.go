package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/download-clients/internal/client"
)

// config is the plugin's configuration.
type config struct {
	Clients []clientConfig `json:"clients"`
	// ContainerClients are the clients of the container dependencies.
	ContainerClients []containerClientConfig `json:"container_clients"`
	// HistoryLimit is how many downloads of the clients' histories are
	// read, as Radarr's DownloadClientHistoryLimit; 60 when 0.
	HistoryLimit int `json:"history_limit"`
}

// clientConfig is a configured download client.
type clientConfig struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Definition string `json:"definition"`
	// Enabled, RemoveCompletedDownloads and RemoveFailedDownloads are
	// true when unset, as Radarr's defaults.
	Enabled                  *bool `json:"enabled"`
	RemoveCompletedDownloads *bool `json:"remove_completed_downloads"`
	RemoveFailedDownloads    *bool `json:"remove_failed_downloads"`
	// Priority orders the clients of a protocol, lower first; 1 when 0.
	Priority int `json:"priority"`
	// Tags limit the client to the media of a tag, as Radarr's
	// download client tags; a client without tags takes the media no
	// tagged client does.
	Tags []string `json:"tags"`
	// Settings are the definition's settings.
	Settings json.RawMessage `json:"settings"`
}

func orTrue(b *bool) bool { return b == nil || *b }

func (c *clientConfig) priority() int {
	if c.Priority == 0 {
		return 1
	}
	return c.Priority
}

// configured is a client of the configuration.
type configured struct {
	cfg    clientConfig
	def    client.Definition
	client client.Client
	// historyLimit is the configuration's.
	historyLimit int
	// container is the container dependency the client runs in, empty
	// for a client the configuration names.
	container string
}

func (c *configured) options() client.Options {
	return client.Options{
		RemoveCompletedDownloads: orTrue(c.cfg.RemoveCompletedDownloads),
		RemoveFailedDownloads:    orTrue(c.cfg.RemoveFailedDownloads),
		HistoryLimit:             c.historyLimit,
	}
}

func (c *configured) name() string { return c.cfg.Name }

// plugin implements the plugin's services.
type plugin struct {
	log      *slog.Logger
	version  string
	http     *http.Client
	statuses *client.Statuses
	seeds    *client.Seeds
	defs     []client.Definition
	byID     map[string]client.Definition
	// now is the clock; time.Now when nil.
	now func() time.Time
	// host returns the client of the host API; nil, or returning nil,
	// when there is none, which leaves the container clients out.
	host func() *http.Client

	mu      sync.RWMutex
	clients []*configured
}

// newPlugin returns the plugin keeping the clients' statuses and the seed
// limits of their torrents in dataDir, reaching them with hc and the host
// with the client host returns.
func newPlugin(log *slog.Logger, version, dataDir string, hc *http.Client, host func() *http.Client) (*plugin, error) {
	statusFile, seedFile := "", ""
	if dataDir != "" {
		statusFile, seedFile = filepath.Join(dataDir, "status.json"), filepath.Join(dataDir, "seeds.json")
	}
	statuses, err := client.NewStatuses(statusFile, time.Now)
	if err != nil {
		return nil, err
	}
	seeds, err := client.NewSeeds(seedFile)
	if err != nil {
		return nil, err
	}
	p := &plugin{log: log, version: version, http: hc, host: host, statuses: statuses, seeds: seeds, byID: map[string]client.Definition{}}
	p.defs = definitions()
	for _, d := range p.defs {
		p.byID[d.ID] = d
	}
	return p, nil
}

func (p *plugin) clock() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// env is what the client of an ID is made with; seed limits are kept in
// memory alone for "", a client being tested before it is saved.
func (p *plugin) env(clientID string) client.Env {
	env := client.Env{HTTP: p.http, Now: p.clock, Log: p.log}
	if clientID != "" {
		env.Seeds = p.seeds.For(clientID)
	}
	return env
}

// Describe implements PluginService.
func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	m := pluginv1.Manifest_builder{Id: proto.String(ID), Version: proto.String(p.version)}.Build()
	return pluginv1.DescribeResponse_builder{Manifest: m}.Build(), nil
}

// Configure takes a configuration, whose clients, and those of the
// container dependencies with an address, replace those configured.
func (p *plugin) Configure(ctx context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var c config
	if err := json.Unmarshal([]byte(req.GetConfigJson()), &c); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := c.validate(); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	clients := append(p.build(c), p.buildContainers(ctx, c)...)
	keep := map[string]bool{}
	for _, cc := range c.Clients {
		keep[cc.ID] = true
	}
	for _, cc := range c.ContainerClients {
		keep[containerClientID(cc.Name)] = true
	}
	p.statuses.Remove(func(id string) bool { return keep[id] })
	p.seeds.Remove(func(id string) bool { return keep[id] })
	p.mu.Lock()
	p.clients = clients
	p.mu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

// validate checks the configuration's clients.
func (c *config) validate() error {
	seen, names := map[string]bool{}, map[string]bool{}
	for i, cc := range c.Clients {
		switch {
		case strings.TrimSpace(cc.ID) == "":
			return fmt.Errorf("clients[%d]: id is required", i)
		case seen[cc.ID]:
			return fmt.Errorf("clients[%d]: id %q is repeated", i, cc.ID)
		case strings.TrimSpace(cc.Name) == "":
			return fmt.Errorf("client %s: name is required", cc.ID)
		case names[strings.ToLower(cc.Name)]:
			return fmt.Errorf("client %s: name %q should be unique", cc.ID, cc.Name)
		case strings.TrimSpace(cc.Definition) == "":
			return fmt.Errorf("client %s: definition is required", cc.ID)
		case cc.Priority < 0 || cc.Priority > 50:
			return fmt.Errorf("client %s: priority must be from 1 to 50", cc.ID)
		}
		seen[cc.ID], names[strings.ToLower(cc.Name)] = true, true
	}
	containers := map[string]bool{}
	for i, cc := range c.ContainerClients {
		switch {
		case containerClients[cc.Name].definition == "":
			return fmt.Errorf("container_clients[%d]: unknown container %q", i, cc.Name)
		case containers[cc.Name]:
			return fmt.Errorf("container_clients[%d]: container %q is repeated", i, cc.Name)
		case cc.Priority < 0 || cc.Priority > 50:
			return fmt.Errorf("container client %s: priority must be from 1 to 50", cc.Name)
		}
		containers[cc.Name] = true
	}
	if c.HistoryLimit < 0 {
		return errors.New("history limit must not be negative")
	}
	return nil
}

// build makes the configured clients. Those whose definition is unknown
// or whose settings are invalid are logged and left out.
func (p *plugin) build(c config) []*configured {
	var out []*configured
	for _, cc := range c.Clients {
		cl, def, err := p.newClient(cc.ID, cc.Definition, cc.Settings)
		if err != nil {
			p.log.Error("configure download client", "client", cc.ID, "err", err)
			continue
		}
		out = append(out, &configured{cfg: cc, def: def, client: cl, historyLimit: c.HistoryLimit})
	}
	return out
}

// newClient makes the client of an ID, "" for none, of a definition.
func (p *plugin) newClient(id, definition string, settings []byte) (client.Client, client.Definition, error) {
	def, ok := p.byID[definition]
	if !ok {
		return nil, def, fmt.Errorf("unknown definition %q", definition)
	}
	if len(settings) == 0 {
		settings = []byte("{}")
	}
	cl, err := def.New(settings, p.env(id))
	if err != nil {
		return nil, def, fmt.Errorf("settings of %s: %w", def.Name, err)
	}
	return cl, def, nil
}

// Health implements PluginService.
func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

// Shutdown implements PluginService.
func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

// client returns a configured client by ID.
func (p *plugin) client(id string) (*configured, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, c := range p.clients {
		if c.cfg.ID == id {
			return c, nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, "unknown download client "+id)
}

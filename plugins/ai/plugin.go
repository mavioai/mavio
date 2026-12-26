// The plugin's state: the AI providers with their credentials, the logins in
// progress and the agent sessions, and the Connect services over them.

package main

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"sync"

	"connectrpc.com/connect/v2"
	"github.com/Pi-in-Go/PiG/ai"
	cm "github.com/Pi-in-Go/PiG/codemode"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
	"github.com/Pi-in-Go/PiG/durable/harness"
	"github.com/Pi-in-Go/PiG/durable/storage"
	"github.com/Pi-in-Go/PiG/durable/storage/sqlite/node"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// pluginOptions configures openPlugin.
type pluginOptions struct {
	// dataDir is the plugin's data folder; nothing is kept without one.
	dataDir string
	// deviceID is the host's ID of the machine (MAVIO_DEVICE_ID), which logins send providers.
	deviceID string
	// providers replaces the built-in providers, for tests.
	providers []*ai.ModelsProvider
	log       *slog.Logger
}

// agentPlugin holds the running plugin's state and implements PluginServiceHandler.
type agentPlugin struct {
	models   *ai.Models
	logins   *logins
	harness  harness.Harness
	sandbox  *cm.InlineSandbox
	gateway  *gatewayService
	sessions *sessionsService
	log      *slog.Logger

	builtIn map[string]bool
	mu      sync.Mutex
	custom  map[string]bool
}

var _ pluginv1connect.PluginServiceHandler = (*agentPlugin)(nil)

func openPlugin(ctx context.Context, o pluginOptions) (*agentPlugin, error) {
	log := o.log
	if log == nil {
		log = slog.Default()
	}

	var credPath, deviceFile, deletedFile string
	if o.dataDir != "" {
		credPath = filepath.Join(o.dataDir, "credentials.json")
		deviceFile = filepath.Join(o.dataDir, "device-id")
		deletedFile = filepath.Join(o.dataDir, "deleted-sessions.json")
	}

	credentials, err := newFileCredentialStore(credPath)
	if err != nil {
		return nil, err
	}

	var models *ai.Models
	if o.providers != nil {
		models = ai.CreateModels(ai.CreateModelsOptions{Credentials: credentials})
		for _, p := range o.providers {
			models.SetProvider(p)
		}
	} else {
		models = ai.BuiltinModels(ai.CreateModelsOptions{Credentials: credentials})
	}

	builtIn := make(map[string]bool)
	for _, p := range models.GetProviders() {
		builtIn[p.ID] = true
	}

	agentName := "Mavio"
	loginMgr := newLogins(models, ai.LoginOptions{
		GetDeviceID: deviceID(o.deviceID, deviceFile),
		AgentName:   &agentName,
	}, nil)

	deleted := newDeletedSessions(deletedFile)
	var store durable.Storage = storage.NewMemoryStorage()
	if o.dataDir != "" {
		dbPath := filepath.Join(o.dataDir, "agent.db")
		if _, err := deleted.purge(dbPath); err != nil {
			return nil, err
		}
		sqlStore, err := node.OpenNodeSqliteStorage(dbPath, node.NodeSqliteStorageOptions{})
		if err != nil {
			return nil, fmt.Errorf("open sqlite storage: %w", err)
		}
		store = sqlStore
	}

	// Conversations offer only the extensions they are created with.
	registry := harness.CreateRegistry()
	memoryExt := memoryExtension(nil)
	if err := registry.Install(memoryExt); err != nil {
		return nil, fmt.Errorf("install memory extension: %w", err)
	}

	var (
		sandbox     *cm.InlineSandbox
		codemodeExt *durable.Extension
	)
	sb, err := cm.NewInlineSandbox(cm.InlineSandboxOptions{})
	if err != nil {
		log.Warn("code mode is not available", "err", err)
	} else {
		sandbox = sb
		codemodeExt = durablecodemode.CreateExtension(durablecodemode.ToolOptions{Sandbox: sb})
		if err := registry.Install(codemodeExt); err != nil {
			log.Warn("install code mode extension", "err", err)
			codemodeExt = nil
		}
	}

	emptyExts := []*durable.Extension{}
	h, err := harness.OpenHarness(ctx, store, harness.HarnessOptions{
		Models:   models,
		Registry: registry,
		Settings: func() *harness.HarnessSettings {
			return &harness.HarnessSettings{Extensions: emptyExts}
		},
		OnReport: func(r durable.Report) {
			log.Error("harness report", "kind", r.Kind, "err", r.Error)
		},
	})
	if err != nil {
		if sandbox != nil {
			_ = sandbox.Close()
		}
		return nil, fmt.Errorf("open harness: %w", err)
	}

	sess := newSessionsService(sessionsOptions{
		harness:  h,
		deleted:  deleted,
		registry: registry,
		models:   models,
		calls:    newHostCalls(nil),
		memory:   memoryExt,
		codemode: codemodeExt,
		log:      log,
	})
	// Install the host's tools before unfinished calls run again.
	if err := sess.restore(ctx); err != nil {
		_ = h.Close(context.Background())
		if sandbox != nil {
			_ = sandbox.Close()
		}
		return nil, fmt.Errorf("restore sessions: %w", err)
	}
	h.Resume()

	p := &agentPlugin{
		models:   models,
		logins:   loginMgr,
		harness:  h,
		sandbox:  sandbox,
		sessions: sess,
		log:      log,
		builtIn:  builtIn,
		custom:   make(map[string]bool),
	}
	p.gateway = &gatewayService{
		models:      models,
		credentials: credentials,
		logins:      loginMgr,
		custom: func() map[string]bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			return maps.Clone(p.custom)
		},
	}
	return p, nil
}

func (p *agentPlugin) Describe(_ context.Context, _ *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{
		Manifest: pluginv1.Manifest_builder{
			Id:      new(ID),
			Version: new(Version),
		}.Build(),
	}.Build(), nil
}

func (p *agentPlugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	cfg, err := parseConfig(req.GetConfigJson(), p.builtIn)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	providers := make([]*ai.ModelsProvider, 0, len(cfg.Providers))
	nextCustom := make(map[string]bool, len(cfg.Providers))
	for _, cp := range cfg.Providers {
		providers = append(providers, customProvider(cp))
		nextCustom[cp.ID] = true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id := range p.custom {
		p.models.DeleteProvider(id)
	}
	for _, prov := range providers {
		p.models.SetProvider(prov)
	}
	p.custom = nextCustom
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *agentPlugin) Health(_ context.Context, _ *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: new(true)}.Build(), nil
}

func (p *agentPlugin) Shutdown(_ context.Context, _ *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

func (p *agentPlugin) idle() {
	p.sessions.idle()
}

func (p *agentPlugin) close(ctx context.Context) error {
	p.sessions.idle()
	p.logins.close()
	err := p.harness.Close(ctx)
	if p.sandbox != nil {
		if sbErr := p.sandbox.Close(); err == nil {
			err = sbErr
		}
	}
	p.models.Close()
	return err
}

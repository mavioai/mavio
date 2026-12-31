// Package host loads plugins and exposes them through one interface,
// whatever runtime they use.
package host

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/libs/plugin/host/process"
	"github.com/mavioai/mavio/libs/plugin/host/wasm"
	"github.com/mavioai/mavio/libs/plugin/internal/abi"
	"github.com/mavioai/mavio/libs/plugin/manifest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// Plugin is a running plugin. Capability clients are nil when the manifest
// does not declare the capability.
type Plugin interface {
	Manifest() *pluginv1.Manifest
	Lifecycle() pluginv1connect.PluginServiceClient
	Metadata() pluginv1connect.MetadataProviderServiceClient
	Auth() pluginv1connect.AuthProviderServiceClient
	Notifier() pluginv1connect.NotifierServiceClient
	Subtitles() pluginv1connect.SubtitleProviderServiceClient
	Segments() pluginv1connect.MediaSegmentProviderServiceClient
	Tasks() pluginv1connect.TaskRunnerServiceClient
	Events() pluginv1connect.EventConsumerServiceClient
	Devices() pluginv1connect.DeviceControllerServiceClient
	Images() pluginv1connect.ImageProviderServiceClient
	LocalMetadata() pluginv1connect.LocalMetadataServiceClient
	Saver() pluginv1connect.MetadataSaverServiceClient
	Processor() pluginv1connect.MetadataProcessorServiceClient
	Lyrics() pluginv1connect.LyricsProviderServiceClient
	Resolver() pluginv1connect.ResolverServiceClient
	Intros() pluginv1connect.IntroProviderServiceClient
	ImageGenerator() pluginv1connect.ImageGeneratorServiceClient
	MediaSources() pluginv1connect.MediaSourceProviderServiceClient
	PasswordReset() pluginv1connect.PasswordResetServiceClient
	Episodes() pluginv1connect.EpisodeListProviderServiceClient
	Discovery() pluginv1connect.DiscoveryProviderServiceClient
	SceneMappings() pluginv1connect.SceneMappingProviderServiceClient
	Indexers() pluginv1connect.IndexerProviderServiceClient
	DownloadClients() pluginv1connect.DownloadClientProviderServiceClient
	Translators() pluginv1connect.SubtitleTranslatorServiceClient
	AI() pluginv1connect.AiGatewayServiceClient
	Agents() pluginv1connect.AgentSessionServiceClient
	Ratings() pluginv1connect.RatingsProviderServiceClient
	Speech() pluginv1connect.SpeechToTextServiceClient
	ChallengeSolver() pluginv1connect.ChallengeSolverServiceClient
	VoiceSessions() pluginv1connect.VoiceSessionServiceClient
	Lists() pluginv1connect.ListProviderServiceClient
	Genres() pluginv1connect.GenreProviderServiceClient
	AccountLink() pluginv1connect.AccountLinkServiceClient
	MusicPlatform() pluginv1connect.MusicPlatformServiceClient
	Vision() pluginv1connect.VisionProviderServiceClient
	// Dial connects to the plugin's socket once it serves, for the
	// WebSockets the host opens on it, such as voice sessions'; Authorize
	// adds the plugin's credentials to the request opening one. WASM
	// plugins have no socket: Dial fails with errors.ErrUnsupported.
	Dial(ctx context.Context) (net.Conn, error)
	Authorize(h http.Header)
	// HTTP returns the handler of the plugin's HTTP routes, or nil without
	// CAPABILITY_HTTP_HANDLER; it expects paths relative to the routes' prefix.
	HTTP() http.Handler
	// Close stops the plugin and releases its resources.
	Close(ctx context.Context) error
}

var (
	_ Plugin = (*wasm.Plugin)(nil)
	_ Plugin = (*process.Plugin)(nil)
)

// Options configures both runtimes.
type Options struct {
	WASM    wasm.Options
	Process process.Options
	// HostAPI returns the handler serving a plugin's host API requests; it
	// is called once per plugin, and nil serves none.
	HostAPI func(m *pluginv1.Manifest) http.Handler
	// Env returns what a process plugin's environment adds to
	// Process.Env, which it wins over; nil adds nothing.
	Env func(m *pluginv1.Manifest) []string
	// DataDir holds a writable data folder per plugin, named by its ID and
	// created when the plugin starts; empty gives plugins none.
	DataDir string
	// DeviceID is the UUID both runtimes pass plugins in MAVIO_DEVICE_ID
	// for the host's machine; empty passes none.
	DeviceID string
	// ClientInterceptors returns Connect client interceptors for calls to the
	// plugin described by m; nil adds none.
	ClientInterceptors func(m *pluginv1.Manifest) []connect.ClientInterceptor
}

// AccountCredentialsInterceptor returns a Connect client interceptor that
// resolves per-user (or shared fallback) external credentials for pluginID and
// attaches them as request headers on capability RPCs.
func AccountCredentialsInterceptor(pluginID string, resolve func(ctx context.Context, pluginID string) (userID string, creds map[string]json.RawMessage)) connect.ClientInterceptor {
	return func(next connect.ClientFunc) connect.ClientFunc {
		return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
			if resolve != nil &&
				!strings.HasPrefix(spec.Procedure, "/"+pluginv1connect.PluginServiceName+"/") &&
				!strings.HasPrefix(spec.Procedure, "/"+pluginv1connect.AccountLinkServiceName+"/") {
				userID, creds := resolve(ctx, pluginID)
				if userID != "" || len(creds) > 0 {
					ci, ok := connect.CallInfoForClientContext(ctx)
					if !ok {
						ctx, ci = connect.NewClientContext(ctx)
					}
					if userID != "" {
						ci.RequestHeader().Set(abi.AccountUserIDHeader, userID)
					}
					if len(creds) > 0 {
						if raw, err := json.Marshal(creds); err == nil {
							ci.RequestHeader().Set(abi.AccountCredentialsHeader, base64.StdEncoding.EncodeToString(raw))
						}
					}
				}
			}
			return next(ctx, spec)
		}
	}
}

// WithCallTimeout returns ctx bounding the calls made with it by d instead
// of the WASM runtime's call timeout; process plugins have no call timeout
// besides ctx's.
func WithCallTimeout(ctx context.Context, d time.Duration) context.Context {
	return wasm.WithCallTimeout(ctx, d)
}

// DataDir returns the data folder of plugin id in base.
func DataDir(base, id string) string { return filepath.Join(base, id) }

// Open starts the plugin in dir and checks that it describes itself as its
// manifest says.
func Open(ctx context.Context, dir string, opts Options) (Plugin, error) {
	m, err := manifest.Load(dir)
	if err != nil {
		return nil, err
	}
	exe := manifest.Executable(dir, m)
	if _, err := os.Stat(exe); err != nil {
		return nil, fmt.Errorf("plugin %s: %w", m.GetId(), err)
	}

	if opts.HostAPI != nil {
		h := opts.HostAPI(m)
		opts.WASM.HostAPI, opts.Process.HostAPI = h, h
	}
	if opts.Env != nil && m.GetRuntime() == pluginv1.Runtime_RUNTIME_PROCESS {
		opts.Process.Env = append(slices.Clip(opts.Process.Env), opts.Env(m)...)
	}
	if opts.DataDir != "" {
		dir := DataDir(opts.DataDir, m.GetId())
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("plugin %s: data folder: %w", m.GetId(), err)
		}
		opts.WASM.DataDir, opts.Process.DataDir = dir, dir
	}
	if opts.DeviceID != "" {
		opts.WASM.DeviceID, opts.Process.DeviceID = opts.DeviceID, opts.DeviceID
	}
	if opts.ClientInterceptors != nil {
		ci := opts.ClientInterceptors(m)
		opts.WASM.ClientInterceptors = append(slices.Clip(opts.WASM.ClientInterceptors), ci...)
		opts.Process.ClientInterceptors = append(slices.Clip(opts.Process.ClientInterceptors), ci...)
	}
	var p Plugin
	switch m.GetRuntime() {
	case pluginv1.Runtime_RUNTIME_WASM:
		p, err = wasm.Open(ctx, exe, m, opts.WASM)
	case pluginv1.Runtime_RUNTIME_PROCESS:
		p, err = process.Start(ctx, exe, m, opts.Process)
	default:
		err = fmt.Errorf("plugin %s: unsupported runtime %v", m.GetId(), m.GetRuntime())
	}
	if err != nil {
		return nil, err
	}

	desc, err := p.Lifecycle().Describe(ctx, &pluginv1.DescribeRequest{})
	if err == nil && (desc.GetManifest().GetId() != m.GetId() || desc.GetManifest().GetVersion() != m.GetVersion()) {
		err = fmt.Errorf("plugin describes itself as %s %s, manifest says %s %s",
			desc.GetManifest().GetId(), desc.GetManifest().GetVersion(), m.GetId(), m.GetVersion())
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("plugin %s: %w", m.GetId(), err), p.Close(ctx))
	}
	return p, nil
}

// Configure validates configJSON against the plugin's schema and delivers
// it.
func Configure(ctx context.Context, p Plugin, configJSON string) error {
	if err := manifest.ValidateConfig(p.Manifest(), configJSON); err != nil {
		return fmt.Errorf("plugin %s: %w", p.Manifest().GetId(), err)
	}
	req := &pluginv1.ConfigureRequest{}
	req.SetConfigJson(configJSON)
	_, err := p.Lifecycle().Configure(ctx, req)
	return err
}

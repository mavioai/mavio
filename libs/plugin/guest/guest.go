// Package guest is the plugin-side SDK. A plugin registers the Connect
// handlers of the services it implements on Server(), and the runtime entry
// point — guest/wasm or guest/process — serves them:
//
//	func init() {
//		pluginv1connect.RegisterPluginServiceHandler(guest.Server(), &lifecycle{})
//		pluginv1connect.RegisterMetadataProviderServiceHandler(guest.Server(), &provider{})
//	}
//
// The same handler code builds for both runtimes. A plugin declaring
// CAPABILITY_HTTP_HANDLER also registers its HTTP routes with HandleHTTP.
package guest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/mavioai/mavio/libs/plugin/internal/abi"
	"github.com/mavioai/mavio/libs/plugin/internal/proc"
)

// HostURL is the base URL of the host API: the server's Connect services and
// its plain HTTP routes, reached with the client HostClient returns.
const HostURL = "http://" + abi.HostName

// Headers of host API requests; see HostClient.
const (
	// UserHeader names the user a request acts as.
	UserHeader = "Mavio-User"
	// DeviceHeader names the device, among a device controller's, that a
	// request acting as a user acts as.
	DeviceHeader = "Mavio-Device"
)

var (
	mu         sync.RWMutex
	server     = connect.NewServer()
	mux        = http.NewServeMux()
	mountOnce  sync.Once
	httpClient = http.DefaultClient
	hostClient = &http.Client{Transport: noHost{}}
)

type noHost struct{}

func (noHost) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("guest: the host API is not available outside a Mavio host")
}

// Server returns the Connect server on which a plugin registers its
// service handlers via the generated Register…ServiceHandler functions.
func Server() *connect.Server {
	return server
}

// Handle registers an HTTP handler for path.
func Handle(path string, h http.Handler) {
	mu.Lock()
	defer mu.Unlock()
	mux.Handle(path, h)
}

// HandleHTTP registers the handler of the plugin's HTTP routes, which the
// server serves under /plugins/{id}/. It sees request paths without that
// prefix, starting with "/". Requests made with a valid access token
// carry the user in the Mavio-User-Id, Mavio-User-Name and
// Mavio-User-Admin headers instead of the token.
func HandleHTTP(h http.Handler) {
	Handle(abi.HTTPPrefix+"/", http.StripPrefix(abi.HTTPPrefix, h))
}

// Handler returns the handler serving all registered services.
func Handler() http.Handler {
	mountOnce.Do(func() {
		mu.Lock()
		defer mu.Unlock()
		connecthttp.Mount(mux, server)
	})
	mu.RLock()
	defer mu.RUnlock()
	return mux
}

// HTTPClient returns the client plugins use for outbound HTTP. In the WASM
// runtime its requests are performed by the host and restricted to the hosts
// the manifest declares; in the process runtime it is http.DefaultClient.
func HTTPClient() *http.Client {
	mu.RLock()
	defer mu.RUnlock()
	return httpClient
}

// HostClient returns the client for the host API at HostURL. The host
// authorizes its requests by the scopes of the manifest's permissions.api;
// a request acts as the plugin itself unless it names a user in
// UserHeader and the manifest sets permissions.act_as_users. A device
// controller's request acting as a user may also name one of its devices
// in DeviceHeader, so that the playbacks it starts belong to the device.
func HostClient() *http.Client {
	mu.RLock()
	defer mu.RUnlock()
	return hostClient
}

// HostConnectClient returns a Connect client targeting HostURL through
// HostClient.
func HostConnectClient(interceptors ...connect.ClientInterceptor) *connect.Client {
	return ConnectClient(HostClient(), HostURL, interceptors...)
}

// ConnectClient returns a Connect client targeting baseURL through c.
func ConnectClient(c connecthttp.HTTPClient, baseURL string, interceptors ...connect.ClientInterceptor) *connect.Client {
	return connect.NewClient(connecthttp.NewTransport(c, baseURL), interceptors...)
}

// SetHostClient replaces the client returned by HostClient. Runtime entry
// points call it; plugins normally do not.
func SetHostClient(c *http.Client) {
	mu.Lock()
	defer mu.Unlock()
	hostClient = c
}

// DataDir returns the plugin's writable data folder, which the host keeps
// across restarts and upgrades, includes in backups and deletes when the
// plugin is uninstalled; it is empty when the host gives none.
func DataDir() string { return os.Getenv(proc.EnvData) }

// HostOS returns the host's operating system and its version, lowercased,
// as Servarr applications name them in their User-Agent, such as
// "ubuntu 22.04" or "macos 14.5"; empty outside a Mavio host.
func HostOS() string { return os.Getenv(proc.EnvHostOS) }

// DeviceID returns a UUID standing for the host's machine, for the
// services the plugin signs in to that tell installations apart, such as
// OpenAI's agent host ID: the same across restarts, upgrades and
// reinstalls, derived from the machine's hardware ID or, where it has none,
// from the server's ID; empty outside a Mavio host.
func DeviceID() string { return os.Getenv(proc.EnvDeviceID) }

// SetHTTPClient replaces the client returned by HTTPClient. Runtime entry
// points call it; plugins normally do not.
func SetHTTPClient(c *http.Client) {
	mu.Lock()
	defer mu.Unlock()
	httpClient = c
}

// AccountUserID returns the Mavio user ID whose external account credentials
// were resolved for this RPC, or empty when using a shared fallback account or
// anonymous mode.
func AccountUserID(ctx context.Context) string {
	ci, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return ""
	}
	return ci.RequestHeader().Get(abi.AccountUserIDHeader)
}

// AccountCredential returns the raw decrypted JSON credential resolved by the
// host for provider on this RPC, or (nil, false) when the caller has no linked
// (or shared fallback) account for that provider.
func AccountCredential(ctx context.Context, provider string) ([]byte, bool) {
	ci, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return nil, false
	}
	enc := ci.RequestHeader().Get(abi.AccountCredentialsHeader)
	if enc == "" {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return nil, false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, false
	}
	v, ok := m[provider]
	if !ok || len(v) == 0 || string(v) == "null" {
		return nil, false
	}
	return v, true
}

// DecodeAccountCredential unmarshals the resolved credential JSON for provider
// into dst. It returns false if no credential was provided or decoding failed.
func DecodeAccountCredential(ctx context.Context, provider string, dst any) bool {
	raw, ok := AccountCredential(ctx, provider)
	if !ok {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

package core

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"time"
)

// PluginConfig is the configuration an administrator gave a plugin: a JSON
// document matching the configuration schema of the plugin's manifest. It
// is kept by plugin ID, so it survives upgrades and reinstalls.
type PluginConfig struct {
	PluginID  string
	JSON      string
	UpdatedAt time.Time
}

// Validate checks the configuration's invariants. Conformance to the
// plugin's schema is checked by whoever knows the manifest.
func (c *PluginConfig) Validate() error {
	switch {
	case c.PluginID == "":
		return fmt.Errorf("%w: plugin configuration requires a plugin ID", ErrInvalid)
	case !json.Valid([]byte(c.JSON)):
		return fmt.Errorf("%w: configuration of plugin %s is not JSON", ErrInvalid, c.PluginID)
	}
	return nil
}

// ContainerMode is how a plugin's container dependency is reached.
type ContainerMode string

const (
	// ContainerUnset is a dependency an administrator has not chosen for.
	ContainerUnset ContainerMode = "unset"
	// ContainerManaged is one the server runs on a container engine.
	ContainerManaged ContainerMode = "managed"
	// ContainerExternal is one running elsewhere, at an address an
	// administrator gave.
	ContainerExternal ContainerMode = "external"
)

// PluginContainer is what the server keeps of a container dependency a
// plugin's manifest declares, by plugin ID and name.
type PluginContainer struct {
	PluginID string
	Name     string
	Mode     ContainerMode
	// Address is the base URL of an external dependency.
	Address string
	// Secrets are the secrets generated for the dependency, by key.
	Secrets map[string]string
	// UseGPU is whether a managed dependency may use a GPU.
	UseGPU bool
	// Proxy is the ID of the proxy a managed dependency reaches sites
	// through: SystemProxyID for the system proxy, empty for none.
	Proxy string
	// Folders are the absolute paths of the server chosen for the
	// dependency's folders, by name.
	Folders map[string]string
	// PeerPort is the port a managed dependency publishes for peers; 0 for
	// none.
	PeerPort  int
	UpdatedAt time.Time
}

// Validate checks the dependency's invariants. Whether the manifest
// declares it is checked by whoever knows the manifest.
func (c *PluginContainer) Validate() error {
	switch {
	case c.PluginID == "":
		return fmt.Errorf("%w: plugin container requires a plugin ID", ErrInvalid)
	case c.Name == "":
		return fmt.Errorf("%w: container of plugin %s requires a name", ErrInvalid, c.PluginID)
	case !validProxyChoice(c.Proxy):
		return fmt.Errorf("%w: proxy %q of container %s of plugin %s", ErrInvalid, c.Proxy, c.Name, c.PluginID)
	case c.PeerPort < 0 || c.PeerPort > 65535:
		return fmt.Errorf("%w: peer port %d of container %s of plugin %s", ErrInvalid, c.PeerPort, c.Name, c.PluginID)
	}
	for name, p := range c.Folders {
		if !filepath.IsAbs(filepath.FromSlash(p)) {
			return fmt.Errorf("%w: folder %s of container %s of plugin %s is not an absolute path: %q", ErrInvalid, name, c.Name, c.PluginID, p)
		}
	}
	switch c.Mode {
	case ContainerUnset, ContainerManaged:
		if c.Address != "" {
			return fmt.Errorf("%w: %s container %s of plugin %s has an address", ErrInvalid, c.Mode, c.Name, c.PluginID)
		}
	case ContainerExternal:
		u, err := url.Parse(c.Address)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%w: address %q of container %s of plugin %s is not an http or https URL", ErrInvalid, c.Address, c.Name, c.PluginID)
		}
	default:
		return fmt.Errorf("%w: container %s of plugin %s has unknown mode %q", ErrInvalid, c.Name, c.PluginID, c.Mode)
	}
	return nil
}

// SharedAccountScope is the scope key used for an administrator-managed family
// shared fallback account; personal accounts use the user's UUID string.
const SharedAccountScope = "shared"

// PluginAccountStatus describes the state of a stored plugin account link.
type PluginAccountStatus string

const (
	// PluginAccountDisconnected means no active credential is stored (e.g., a
	// shared-fallback policy row kept without an active shared credential).
	PluginAccountDisconnected PluginAccountStatus = "disconnected"
	// PluginAccountConnected means the stored credential is valid.
	PluginAccountConnected PluginAccountStatus = "connected"
	// PluginAccountExpiring means the credential is nearing expiry.
	PluginAccountExpiring PluginAccountStatus = "expiring"
	// PluginAccountExpired means the credential expired and requires re-login.
	PluginAccountExpired PluginAccountStatus = "expired"
	// PluginAccountError means verification failed due to an error.
	PluginAccountError PluginAccountStatus = "error"
)

// PluginAccountCredential holds an encrypted external-service credential
// linked through a plugin implementing CAPABILITY_ACCOUNT_LINK.
type PluginAccountCredential struct {
	PluginID string
	Provider string
	// Scope is SharedAccountScope for a family shared account or UserID.String()
	// for a user's personal account.
	Scope  string
	UserID ID
	// SealedCredential is the AES-GCM encrypted credential JSON; empty when
	// storing only a shared-fallback preference.
	SealedCredential string
	// ProfileJSON is cached non-secret display metadata (display name, avatar,
	// tier, subtitle) encoded as JSON.
	ProfileJSON         string
	Status              PluginAccountStatus
	StatusMessage       string
	AllowSharedFallback bool
	Renewable           bool
	ExpiresAt           *time.Time
	CheckedAt           *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Validate checks the stored account credential's invariants.
func (a *PluginAccountCredential) Validate() error {
	switch {
	case a.PluginID == "":
		return fmt.Errorf("%w: plugin account requires a plugin ID", ErrInvalid)
	case a.Provider == "":
		return fmt.Errorf("%w: plugin account requires a provider", ErrInvalid)
	case a.Scope == "":
		return fmt.Errorf("%w: plugin account requires a scope", ErrInvalid)
	case a.Scope != SharedAccountScope && a.UserID.IsZero():
		return fmt.Errorf("%w: personal plugin account requires a user ID", ErrInvalid)
	case a.ProfileJSON != "" && !json.Valid([]byte(a.ProfileJSON)):
		return fmt.Errorf("%w: profile JSON of plugin %s provider %s is invalid", ErrInvalid, a.PluginID, a.Provider)
	}
	if a.Status == "" {
		a.Status = PluginAccountConnected
	}
	return nil
}

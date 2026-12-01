package rpc

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"

	"github.com/mavioai/mavio/apps/server/internal/plugins"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"
)

// javPlugins is a plugin manager whose one plugin provides JAV while it
// is installed and enabled.
type javPlugins struct {
	PluginManager
	installed, enabled bool
}

func (m *javPlugins) info() plugins.Info {
	return plugins.Info{Manifest: pluginv1.Manifest_builder{Id: new("jav")}.Build()}
}

func (m *javPlugins) available() bool { return m.installed && m.enabled }

func (m *javPlugins) Plugins() []plugins.Info { return nil }

func (m *javPlugins) Install(context.Context, string, string) (plugins.Info, error) {
	m.installed, m.enabled = true, true
	return m.info(), nil
}

func (m *javPlugins) Uninstall(context.Context, string) error {
	m.installed = false
	return nil
}

func (m *javPlugins) SetEnabled(_ context.Context, _ string, enabled bool) (plugins.Info, error) {
	m.enabled = enabled
	return m.info(), nil
}

// TestPluginsSwitchJAV tells JAVSwitched each time a plugin's install,
// uninstall or switch makes JAV available or not, and only then.
func TestPluginsSwitchJAV(t *testing.T) {
	ctx := t.Context()
	m := &javPlugins{}
	switched := 0
	url := testHandlers(t, func(opts connect.HandlerOption) (string, http.Handler) {
		return systemv1connect.NewPluginManagementServiceHandler(&PluginManagementService{
			Plugins: m, JAVAvailable: m.available, JAVSwitched: func(context.Context) { switched++ },
		}, opts)
	})
	c := systemv1connect.NewPluginManagementServiceClient(http.DefaultClient, url, as("admin"))
	id := new("jav")
	steps := []struct {
		name string
		do   func() error
		want int
	}{
		{"install", func() error {
			_, err := c.InstallPlugin(ctx, systemv1.InstallPluginRequest_builder{PluginId: id}.Build())
			return err
		}, 1},
		{"enable again", func() error {
			_, err := c.SetPluginEnabled(ctx, systemv1.SetPluginEnabledRequest_builder{PluginId: id, Enabled: new(true)}.Build())
			return err
		}, 1},
		{"disable", func() error {
			_, err := c.SetPluginEnabled(ctx, systemv1.SetPluginEnabledRequest_builder{PluginId: id, Enabled: new(false)}.Build())
			return err
		}, 2},
		{"enable", func() error {
			_, err := c.SetPluginEnabled(ctx, systemv1.SetPluginEnabledRequest_builder{PluginId: id, Enabled: new(true)}.Build())
			return err
		}, 3},
		{"uninstall", func() error {
			_, err := c.UninstallPlugin(ctx, systemv1.UninstallPluginRequest_builder{PluginId: id}.Build())
			return err
		}, 4},
	}
	for _, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if switched != s.want {
			t.Errorf("after %s: switched = %d, want = %d", s.name, switched, s.want)
		}
	}
}

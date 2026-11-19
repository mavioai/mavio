package manifest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func valid() *pluginv1.Manifest {
	return pluginv1.Manifest_builder{
		Id:           proto.String("dev.mavio.scraper-tmdb"),
		Name:         proto.String("TMDB"),
		Version:      proto.String("1.2.3"),
		Runtime:      pluginv1.Runtime_RUNTIME_WASM.Enum(),
		Capabilities: []pluginv1.Capability{pluginv1.Capability_CAPABILITY_METADATA_PROVIDER},
		ApiVersion:   proto.String("1.0"),
		Permissions:  pluginv1.Permissions_builder{HttpHosts: []string{"api.themoviedb.org", "*.tmdb.org"}}.Build(),
		ConfigSchema: proto.String(`{"type":"object","properties":{"api_key":{"type":"string"}},"required":["api_key"]}`),
	}.Build()
}

const digest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// container returns a valid container dependency changed by mut.
func container(name string, mut func(c *pluginv1.ContainerDependency)) *pluginv1.ContainerDependency {
	c := pluginv1.ContainerDependency_builder{
		Name: proto.String(name), Image: proto.String("onerahmet/openai-whisper-asr-webservice:v1.9.1" + digest),
		Port: proto.Uint32(9000), HealthPath: proto.String("/docs"),
		Env:      map[string]string{"ASR_MODEL": "base", "API_KEY": "${secret:api-key}", "SELF": "${address}/x", "PEER": "${peer_port} ${uid}:${gid}"},
		Volumes:  map[string]string{"cache": "/root/.cache"},
		Folders:  []*pluginv1.ContainerFolder{pluginv1.ContainerFolder_builder{Name: proto.String("downloads"), Path: proto.String("/downloads")}.Build()},
		PeerPort: proto.Uint32(6881), Entrypoint: proto.String("/bin/sh"), Command: []string{"-c", "echo ${HOME}; exec /init"},
		Gpu: pluginv1.GpuSupport_GPU_SUPPORT_OPTIONAL.Enum(), GpuImage: proto.String("onerahmet/openai-whisper-asr-webservice:v1.9.1-gpu" + digest),
	}.Build()
	if mut != nil {
		mut(c)
	}
	return c
}

func task(id string, interval, timeout time.Duration) *pluginv1.Task {
	t := pluginv1.Task_builder{Id: proto.String(id), Name: proto.String("Task " + id)}.Build()
	if interval != 0 {
		t.SetInterval(durationpb.New(interval))
	}
	if timeout != 0 {
		t.SetTimeout(durationpb.New(timeout))
	}
	return t
}

func withTasks(m *pluginv1.Manifest, tasks ...*pluginv1.Task) {
	m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_TASK_RUNNER))
	m.SetTasks(tasks)
}

func TestTasks(t *testing.T) {
	m := valid()
	withTasks(m, task("sync", time.Hour, 0), task("rebuild", 0, 2*time.Hour))
	if err := Validate(m); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	if got := TaskTimeout(m.GetTasks()[0]); got != DefaultTaskTimeout {
		t.Errorf("TaskTimeout(sync) = %v, want %v", got, DefaultTaskTimeout)
	}
	if got := TaskTimeout(m.GetTasks()[1]); got != 2*time.Hour {
		t.Errorf("TaskTimeout(rebuild) = %v, want 2h", got)
	}
}

func idKind(key, template string) *pluginv1.ExternalIdKind {
	return pluginv1.ExternalIdKind_builder{
		Key: &key, Name: new("Trakt"), MediaKinds: []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_MOVIE}, UrlTemplate: &template,
	}.Build()
}

func TestValidate(t *testing.T) {
	if err := Validate(valid()); err != nil {
		t.Fatalf("valid manifest: %v", err)
	}
	m := valid()
	m.SetExternalIdKinds([]*pluginv1.ExternalIdKind{idKind("trakt", "https://trakt.tv/movies/{id}"), idKind("simkl", "")})
	if err := Validate(m); err != nil {
		t.Fatalf("manifest with external ID kinds: %v", err)
	}
	m = valid()
	m.SetContainers([]*pluginv1.ContainerDependency{container("whisper", nil), container("whisper-gpu", nil)})
	if err := Validate(m); err != nil {
		t.Fatalf("manifest with containers: %v", err)
	}
	withContainer := func(mut func(c *pluginv1.ContainerDependency)) func(m *pluginv1.Manifest) {
		return func(m *pluginv1.Manifest) {
			m.SetContainers([]*pluginv1.ContainerDependency{container("whisper", mut)})
		}
	}
	tests := []struct {
		name string
		mut  func(m *pluginv1.Manifest)
		want string
	}{
		{"bad id", func(m *pluginv1.Manifest) { m.SetId("TMDB") }, "reverse-DNS"},
		{"bad version", func(m *pluginv1.Manifest) { m.SetVersion("v1") }, "semantic version"},
		{"no runtime", func(m *pluginv1.Manifest) { m.ClearRuntime() }, "runtime"},
		{"no capabilities", func(m *pluginv1.Manifest) { m.SetCapabilities(nil) }, "capability"},
		{"future api", func(m *pluginv1.Manifest) { m.SetApiVersion("2.0") }, "not compatible"},
		{"bad host", func(m *pluginv1.Manifest) { m.GetPermissions().SetHttpHosts([]string{"https://x.org/"}) }, "http host"},
		{"relative path", func(m *pluginv1.Manifest) { m.GetPermissions().SetReadPaths([]string{"media"}) }, "absolute"},
		{"bad scope", func(m *pluginv1.Manifest) { m.GetPermissions().SetApi([]string{"mavio.library.v1.ItemService:write"}) }, "api scope"},
		{"tasks without capability", func(m *pluginv1.Manifest) { m.SetTasks([]*pluginv1.Task{task("a", 0, 0)}) }, "go together"},
		{"capability without tasks", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_TASK_RUNNER))
		}, "go together"},
		{"bad task id", func(m *pluginv1.Manifest) { withTasks(m, task("Sync", 0, 0)) }, "task id"},
		{"duplicate task", func(m *pluginv1.Manifest) { withTasks(m, task("a", 0, 0), task("a", 0, 0)) }, "not unique"},
		{"short interval", func(m *pluginv1.Manifest) { withTasks(m, task("a", time.Second, 0)) }, "interval"},
		{"long timeout", func(m *pluginv1.Manifest) { withTasks(m, task("a", 0, 7*time.Hour)) }, "timeout"},
		{"events without capability", func(m *pluginv1.Manifest) { m.GetPermissions().SetEvents([]string{"item.added"}) }, "go together"},
		{"capability without events", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_EVENT_CONSUMER))
		}, "go together"},
		{"bad event", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_EVENT_CONSUMER))
			m.GetPermissions().SetEvents([]string{"item.*.added"})
		}, "event"},
		{"device controller not acting as users", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_DEVICE_CONTROLLER))
		}, "act_as_users"},
		{"config page without routes", func(m *pluginv1.Manifest) { m.SetConfigPage("settings") }, "requires CAPABILITY_HTTP_HANDLER"},
		{"absolute config page", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_HTTP_HANDLER))
			m.SetConfigPage("/settings")
		}, "config_page"},
		{"config page outside the routes", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_HTTP_HANDLER))
			m.SetConfigPage("a/../../x")
		}, "config_page"},
		{"bad external ID key", func(m *pluginv1.Manifest) { m.SetExternalIdKinds([]*pluginv1.ExternalIdKind{idKind("Trakt", "")}) }, "external ID key"},
		{"duplicate external ID key", func(m *pluginv1.Manifest) {
			m.SetExternalIdKinds([]*pluginv1.ExternalIdKind{idKind("trakt", ""), idKind("trakt", "")})
		}, "not unique"},
		{"external ID kind without media", func(m *pluginv1.Manifest) {
			k := idKind("trakt", "")
			k.SetMediaKinds(nil)
			m.SetExternalIdKinds([]*pluginv1.ExternalIdKind{k})
		}, "needs media kinds"},
		{"relative URL template", func(m *pluginv1.Manifest) {
			m.SetExternalIdKinds([]*pluginv1.ExternalIdKind{idKind("trakt", "/movies/{id}")})
		}, "url_template"},
		{"URL template without ID", func(m *pluginv1.Manifest) {
			m.SetExternalIdKinds([]*pluginv1.ExternalIdKind{idKind("trakt", "https://trakt.tv/")})
		}, "url_template"},
		{"local metadata files without capability", func(m *pluginv1.Manifest) { m.SetLocalMetadataFiles([]string{"*.yaml"}) }, "go together"},
		{"capability without local metadata files", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_LOCAL_METADATA))
		}, "go together"},
		{"local metadata file in a folder", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_LOCAL_METADATA))
			m.SetLocalMetadataFiles([]string{"meta/*.yaml"})
		}, "without /"},
		{"bad local metadata pattern", func(m *pluginv1.Manifest) {
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_LOCAL_METADATA))
			m.SetLocalMetadataFiles([]string{"[a"})
		}, "pattern"},
		{"process resolver", func(m *pluginv1.Manifest) {
			m.SetRuntime(pluginv1.Runtime_RUNTIME_PROCESS)
			m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_RESOLVER))
		}, "requires RUNTIME_WASM"},
		{"bad schema", func(m *pluginv1.Manifest) { m.SetConfigSchema(`{"type":"nope"}`) }, "config_schema"},
		{"bad container name", withContainer(func(c *pluginv1.ContainerDependency) { c.SetName("Whisper") }), "container name"},
		{"duplicate container", func(m *pluginv1.Manifest) {
			m.SetContainers([]*pluginv1.ContainerDependency{container("whisper", nil), container("whisper", nil)})
		}, "not unique"},
		{"image without digest", withContainer(func(c *pluginv1.ContainerDependency) { c.SetImage("busybox:1.37") }), "digest"},
		{"short digest", withContainer(func(c *pluginv1.ContainerDependency) { c.SetImage("busybox@sha256:abc") }), "digest"},
		{"GPU image without digest", withContainer(func(c *pluginv1.ContainerDependency) { c.SetGpuImage("busybox:gpu") }), "gpu_image"},
		{"GPU image without GPU", withContainer(func(c *pluginv1.ContainerDependency) { c.ClearGpu() }), "gpu_image requires gpu"},
		{"no port", withContainer(func(c *pluginv1.ContainerDependency) { c.ClearPort() }), "port"},
		{"port too large", withContainer(func(c *pluginv1.ContainerDependency) { c.SetPort(70000) }), "port"},
		{"relative health path", withContainer(func(c *pluginv1.ContainerDependency) { c.SetHealthPath("health") }), "health_path"},
		{"bad environment variable", withContainer(func(c *pluginv1.ContainerDependency) { c.GetEnv()["A-B"] = "x" }), "environment variable"},
		{"unknown placeholder", withContainer(func(c *pluginv1.ContainerDependency) { c.GetEnv()["HOME"] = "${home}" }), "only ${secret"},
		{"bad secret key", withContainer(func(c *pluginv1.ContainerDependency) { c.GetEnv()["K"] = "${secret:Key}" }), "only ${secret"},
		{"bad volume name", withContainer(func(c *pluginv1.ContainerDependency) { c.GetVolumes()["Cache"] = "/c" }), "volume name"},
		{"relative mount", withContainer(func(c *pluginv1.ContainerDependency) { c.GetVolumes()["cache"] = "cache" }), "mount path"},
		{"root mount", withContainer(func(c *pluginv1.ContainerDependency) { c.GetVolumes()["cache"] = "/" }), "mount path"},
		{"other placeholder", withContainer(func(c *pluginv1.ContainerDependency) { c.GetEnv()["HOME"] = "${home}" }), "may follow"},
		{"bad folder name", withContainer(func(c *pluginv1.ContainerDependency) { c.GetFolders()[0].SetName("Downloads") }), "folder name"},
		{"duplicate folder", withContainer(func(c *pluginv1.ContainerDependency) {
			c.SetFolders(append(c.GetFolders(), c.GetFolders()[0]))
		}), "not unique"},
		{"relative folder", withContainer(func(c *pluginv1.ContainerDependency) { c.GetFolders()[0].SetPath("downloads") }), "mount path"},
		{"folder on a volume", withContainer(func(c *pluginv1.ContainerDependency) { c.GetFolders()[0].SetPath("/root/.cache") }), "mount path"},
		{"peer port out of range", withContainer(func(c *pluginv1.ContainerDependency) { c.SetPeerPort(70000) }), "peer_port"},
		{"negative CPUs", withContainer(func(c *pluginv1.ContainerDependency) { c.SetCpus(-1) }), "cpus"},
	}
	for _, tt := range tests {
		m := valid()
		tt.mut(m)
		if err := Validate(m); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: Validate() = %v, want error mentioning %q", tt.name, err, tt.want)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	doc := `{"id":"org.example.hello","name":"Hello","version":"0.1.0","runtime":"RUNTIME_PROCESS",
		"capabilities":["CAPABILITY_NOTIFIER"],"apiVersion":"1.0"}`
	if err := os.WriteFile(filepath.Join(dir, File), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.GetId() != "org.example.hello" || !HasCapability(m, pluginv1.Capability_CAPABILITY_NOTIFIER) {
		t.Errorf("Load = %v", m)
	}
	if !strings.HasPrefix(filepath.Base(Executable(dir, m)), "plugin") {
		t.Errorf("Executable = %s", Executable(dir, m))
	}
}

func TestAllowsHost(t *testing.T) {
	m := valid()
	for host, want := range map[string]bool{
		"api.themoviedb.org":  true,
		"API.THEMOVIEDB.ORG":  true,
		"image.tmdb.org":      true,
		"tmdb.org":            false,
		"evil.com":            false,
		"api.themoviedb.org.": false,
	} {
		if got := AllowsHost(m, host); got != want {
			t.Errorf("AllowsHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestAllowsProcedure(t *testing.T) {
	m := valid()
	m.GetPermissions().SetApi([]string{"mavio.library.v1.ItemService:read", "mavio.user.v1.UserService"})
	tests := []struct {
		procedure string
		readOnly  bool
		want      bool
	}{
		{"/mavio.library.v1.ItemService/GetItem", true, true},
		{"/mavio.library.v1.ItemService/UpdateItem", false, false},
		{"/mavio.user.v1.UserService/CreateUser", false, true},
		{"/mavio.user.v1.UserService/ListUsers", true, true},
		{"/mavio.library.v1.LibraryService/ListLibraries", true, false},
		{"/mavio.library.v1.ItemServiceX/GetItem", true, false},
		{"mavio.library.v1.ItemService", true, false},
	}
	for _, tt := range tests {
		if got := AllowsProcedure(m, tt.procedure, tt.readOnly); got != tt.want {
			t.Errorf("AllowsProcedure(%q, %v) = %v, want %v", tt.procedure, tt.readOnly, got, tt.want)
		}
	}
	if err := Validate(m); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}

func TestConsumesEvent(t *testing.T) {
	m := valid()
	m.SetCapabilities(append(m.GetCapabilities(), pluginv1.Capability_CAPABILITY_EVENT_CONSUMER))
	m.GetPermissions().SetEvents([]string{"item.*", "user.login_failed"})
	if err := Validate(m); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
	tests := []struct {
		eventType string
		want      bool
	}{
		{"item.added", true},
		{"item.removed", true},
		{"user.login_failed", true},
		{"user.login", false},
		{"items.added", false},
	}
	for _, tt := range tests {
		if got := ConsumesEvent(m, tt.eventType); got != tt.want {
			t.Errorf("ConsumesEvent(%q) = %v, want %v", tt.eventType, got, tt.want)
		}
	}
	m.GetPermissions().SetEvents([]string{"*"})
	if !ConsumesEvent(m, "playback.started") {
		t.Error("ConsumesEvent(playback.started) with * = false, want true")
	}
}

func TestValidateConfig(t *testing.T) {
	m := valid()
	if err := ValidateConfig(m, `{"api_key":"k"}`); err != nil {
		t.Errorf("valid config: %v", err)
	}
	for _, tt := range []struct{ cfg, want string }{
		{`{}`, "invalid config: missing property 'api_key'"},
		{`{"api_key":1}`, "invalid config: got number, want string at /api_key"},
		{`not json`, "config is not valid JSON"},
	} {
		err := ValidateConfig(m, tt.cfg)
		if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
			t.Errorf("ValidateConfig(%s) = %v, want %q", tt.cfg, err, tt.want)
		}
	}
	m.ClearConfigSchema()
	if err := ValidateConfig(m, `{"anything":true}`); err != nil {
		t.Errorf("schemaless object: %v", err)
	}
	if err := ValidateConfig(m, `[1]`); err == nil {
		t.Error("schemaless non-object accepted")
	}
}

func TestContainerSecrets(t *testing.T) {
	c := container("whisper", func(c *pluginv1.ContainerDependency) {
		c.GetEnv()["TOKEN"] = "${secret:token}:${secret:api-key}"
		c.SetCommand([]string{"-c", "echo ${secret:password}"})
	})
	if got, want := ContainerSecrets(c), []string{"api-key", "password", "token"}; !slices.Equal(got, want) {
		t.Errorf("ContainerSecrets = %q, want %q", got, want)
	}
	m := valid()
	m.SetContainers([]*pluginv1.ContainerDependency{c})
	if got, ok := Container(m, "whisper"); !ok || got != c {
		t.Errorf("Container(whisper) = %v, %v, want the dependency", got, ok)
	}
	if _, ok := Container(m, "other"); ok {
		t.Error("Container(other) found a dependency")
	}
}

func TestServesKind(t *testing.T) {
	jav, movie := pluginv1.MediaKind_MEDIA_KIND_JAV, pluginv1.MediaKind_MEDIA_KIND_MOVIE
	tests := []struct {
		name  string
		kinds []pluginv1.MediaKind
		kind  pluginv1.MediaKind
		want  bool
	}{
		{"no kinds, a movie", nil, movie, true},
		{"no kinds, JAV", nil, jav, false},
		{"JAV only, JAV", []pluginv1.MediaKind{jav}, jav, true},
		{"JAV only, a movie", []pluginv1.MediaKind{jav}, movie, false},
	}
	for _, tt := range tests {
		m := pluginv1.Manifest_builder{MetadataKinds: tt.kinds}.Build()
		if got := ServesKind(m, tt.kind); got != tt.want {
			t.Errorf("%s: ServesKind = %v, want = %v", tt.name, got, tt.want)
		}
	}
}

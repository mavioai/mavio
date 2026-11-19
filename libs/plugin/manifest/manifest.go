// Package manifest loads and validates plugin manifests and plugin
// configuration.
//
// A plugin is a directory containing manifest.json (a mavio.plugin.v1.Manifest
// in protobuf JSON form) and the plugin itself: plugin.wasm for the WASM
// runtime, or an executable named "plugin" ("plugin.exe" on Windows) for the
// process runtime.
package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"google.golang.org/protobuf/encoding/protojson"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// File is the manifest's file name within a plugin directory.
const File = "manifest.json"

// APIVersion is the contract version this host implements. Plugins built
// against the same major version are compatible.
const APIVersion = "1.0"

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+(-[a-z0-9]+)*)+$`)
	versionPattern = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
	hostPattern    = regexp.MustCompile(`^(\*\.)?([a-z0-9-]+\.)*[a-z0-9-]+(:\d+)?$`)
	taskPattern    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	scopePattern   = regexp.MustCompile(`^mavio\.[a-z0-9]+\.v[0-9]+\.[A-Z][A-Za-z0-9]*Service(:read)?$`)
	eventPattern   = regexp.MustCompile(`^(\*|[a-z]+(_[a-z]+)*\.(\*|[a-z]+(_[a-z]+)*))$`)
	keyPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	digestPattern  = regexp.MustCompile(`^[^@\s]+@sha256:[0-9a-f]{64}$`)
	envPattern     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// placeholderPattern matches what may follow "${" in a container
	// dependency's environment.
	placeholderPattern = regexp.MustCompile(`^(secret:[a-z0-9]+(-[a-z0-9]+)*|address|peer_port|uid|gid)\}`)
	secretPattern      = regexp.MustCompile(`\$\{secret:([a-z0-9]+(?:-[a-z0-9]+)*)\}`)
)

// Task limits.
const (
	// MaxTaskTimeout bounds a task's run.
	MaxTaskTimeout = 6 * time.Hour
	// DefaultTaskTimeout bounds runs of tasks that declare no timeout.
	DefaultTaskTimeout = time.Hour
	// MinTaskInterval is the shortest interval of scheduled runs.
	MinTaskInterval = time.Minute
)

// TaskTimeout returns the bound of a run of t.
func TaskTimeout(t *pluginv1.Task) time.Duration {
	if !t.HasTimeout() {
		return DefaultTaskTimeout
	}
	return t.GetTimeout().AsDuration()
}

// Load reads and validates the manifest of the plugin in dir.
func Load(dir string) (*pluginv1.Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return nil, err
	}
	m := &pluginv1.Manifest{}
	if err := protojson.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", File, err)
	}
	if err := Validate(m); err != nil {
		return nil, err
	}
	return m, nil
}

// Validate checks a manifest.
func Validate(m *pluginv1.Manifest) error {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if !idPattern.MatchString(m.GetId()) {
		add("id %q must be a reverse-DNS identifier such as org.example.my-plugin", m.GetId())
	}
	if m.GetName() == "" {
		add("name is required")
	}
	if !versionPattern.MatchString(m.GetVersion()) {
		add("version %q must be a semantic version", m.GetVersion())
	}
	switch m.GetRuntime() {
	case pluginv1.Runtime_RUNTIME_WASM, pluginv1.Runtime_RUNTIME_PROCESS:
	default:
		add("runtime must be RUNTIME_WASM or RUNTIME_PROCESS")
	}
	if len(m.GetCapabilities()) == 0 {
		add("at least one capability is required")
	}
	for _, c := range m.GetCapabilities() {
		if c == pluginv1.Capability_CAPABILITY_UNSPECIFIED || pluginv1.Capability_name[int32(c)] == "" {
			add("unknown capability %v", c)
		}
	}
	if major, _, _ := strings.Cut(m.GetApiVersion(), "."); major != strings.Split(APIVersion, ".")[0] {
		add("api_version %q is not compatible with host API %s", m.GetApiVersion(), APIVersion)
	}
	for _, h := range m.GetPermissions().GetHttpHosts() {
		if !hostPattern.MatchString(h) {
			add("http host %q must be a host name, optionally prefixed by *. and suffixed by :port", h)
		}
	}
	for _, p := range m.GetPermissions().GetReadPaths() {
		if !filepath.IsAbs(p) {
			add("read path %q must be absolute", p)
		}
	}
	for _, scope := range m.GetPermissions().GetApi() {
		if !scopePattern.MatchString(scope) {
			add("api scope %q must be <package>.<Service> or <package>.<Service>:read, e.g. mavio.library.v1.ItemService:read", scope)
		}
	}
	consumes := HasCapability(m, pluginv1.Capability_CAPABILITY_EVENT_CONSUMER)
	if consumes != (len(m.GetPermissions().GetEvents()) > 0) {
		add("CAPABILITY_EVENT_CONSUMER and permissions.events go together")
	}
	for _, e := range m.GetPermissions().GetEvents() {
		if !eventPattern.MatchString(e) {
			add("event %q must be a type such as item.added, a category such as item.*, or *", e)
		}
	}
	if HasCapability(m, pluginv1.Capability_CAPABILITY_RESOLVER) && m.GetRuntime() != pluginv1.Runtime_RUNTIME_WASM {
		add("CAPABILITY_RESOLVER requires RUNTIME_WASM")
	}
	if HasCapability(m, pluginv1.Capability_CAPABILITY_DEVICE_CONTROLLER) && !m.GetPermissions().GetActAsUsers() {
		add("CAPABILITY_DEVICE_CONTROLLER requires permissions.act_as_users")
	}
	if page := m.GetConfigPage(); page != "" {
		if !HasCapability(m, pluginv1.Capability_CAPABILITY_HTTP_HANDLER) {
			add("config_page requires CAPABILITY_HTTP_HANDLER")
		}
		if u, err := url.Parse(page); err != nil || u.IsAbs() || u.Host != "" || strings.HasPrefix(page, "/") ||
			slices.Contains(strings.Split(u.Path, "/"), "..") {
			add("config_page %q must be a path relative to the plugin's routes", page)
		}
	}
	runsTasks := HasCapability(m, pluginv1.Capability_CAPABILITY_TASK_RUNNER)
	if runsTasks != (len(m.GetTasks()) > 0) {
		add("CAPABILITY_TASK_RUNNER and tasks go together")
	}
	taskIDs := map[string]bool{}
	for _, t := range m.GetTasks() {
		switch {
		case !taskPattern.MatchString(t.GetId()):
			add("task id %q must be lowercase letters, digits and dashes", t.GetId())
		case taskIDs[t.GetId()]:
			add("task id %q is not unique", t.GetId())
		}
		taskIDs[t.GetId()] = true
		if t.GetName() == "" {
			add("task %q needs a name", t.GetId())
		}
		if t.HasInterval() && t.GetInterval().AsDuration() < MinTaskInterval {
			add("task %q: interval must be at least %s", t.GetId(), MinTaskInterval)
		}
		if t.HasTimeout() && (t.GetTimeout().AsDuration() <= 0 || t.GetTimeout().AsDuration() > MaxTaskTimeout) {
			add("task %q: timeout must be positive and at most %s", t.GetId(), MaxTaskTimeout)
		}
	}
	keys := map[string]bool{}
	for _, k := range m.GetExternalIdKinds() {
		switch {
		case !keyPattern.MatchString(k.GetKey()):
			add("external ID key %q must be lowercase letters, digits and underscores, starting with a letter", k.GetKey())
		case keys[k.GetKey()]:
			add("external ID key %q is not unique", k.GetKey())
		}
		keys[k.GetKey()] = true
		if k.GetName() == "" {
			add("external ID kind %q needs a name", k.GetKey())
		}
		if len(k.GetMediaKinds()) == 0 {
			add("external ID kind %q needs media kinds", k.GetKey())
		}
		for _, mk := range k.GetMediaKinds() {
			if mk == pluginv1.MediaKind_MEDIA_KIND_UNSPECIFIED || pluginv1.MediaKind_name[int32(mk)] == "" {
				add("external ID kind %q: unknown media kind %v", k.GetKey(), mk)
			}
		}
		if t := k.GetUrlTemplate(); t != "" {
			if u, err := url.Parse(strings.ReplaceAll(t, "{id}", "x")); err != nil || (u.Scheme != "http" && u.Scheme != "https") ||
				u.Host == "" || !strings.Contains(t, "{id}") {
				add("external ID kind %q: url_template %q must be an absolute http(s) URL containing {id}", k.GetKey(), t)
			}
		}
	}
	reads := HasCapability(m, pluginv1.Capability_CAPABILITY_LOCAL_METADATA)
	if reads != (len(m.GetLocalMetadataFiles()) > 0) {
		add("CAPABILITY_LOCAL_METADATA and local_metadata_files go together")
	}
	for _, f := range m.GetLocalMetadataFiles() {
		if _, err := path.Match(f, ""); err != nil || f == "" || strings.Contains(f, "/") {
			add("local metadata file %q must be a file name pattern without /", f)
		}
	}
	names := map[string]bool{}
	for _, c := range m.GetContainers() {
		switch {
		case !taskPattern.MatchString(c.GetName()):
			add("container name %q must be lowercase letters, digits and dashes", c.GetName())
		case names[c.GetName()]:
			add("container name %q is not unique", c.GetName())
		}
		names[c.GetName()] = true
		for _, problem := range containerProblems(c) {
			add("container %q: %s", c.GetName(), problem)
		}
	}
	if s := m.GetConfigSchema(); s != "" {
		if _, err := CompileSchema(s); err != nil {
			add("config_schema: %v", err)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid manifest %s: %s", m.GetId(), strings.Join(problems, "; "))
	}
	return nil
}

// containerProblems lists what is wrong with a container dependency's
// declaration, apart from its name.
func containerProblems(c *pluginv1.ContainerDependency) []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	if !digestPattern.MatchString(c.GetImage()) {
		add("image %q must name its digest, as repository:tag@sha256:…", c.GetImage())
	}
	switch c.GetGpu() {
	case pluginv1.GpuSupport_GPU_SUPPORT_UNSPECIFIED:
		if c.GetGpuImage() != "" {
			add("gpu_image requires gpu")
		}
	case pluginv1.GpuSupport_GPU_SUPPORT_OPTIONAL, pluginv1.GpuSupport_GPU_SUPPORT_REQUIRED:
		if c.GetGpuImage() != "" && !digestPattern.MatchString(c.GetGpuImage()) {
			add("gpu_image %q must name its digest, as repository:tag@sha256:…", c.GetGpuImage())
		}
	default:
		add("unknown gpu %v", c.GetGpu())
	}
	if c.GetPort() == 0 || c.GetPort() > 65535 {
		add("port must be 1 to 65535")
	}
	if p := c.GetHealthPath(); p != "" && !strings.HasPrefix(p, "/") {
		add("health_path %q must start with /", p)
	}
	for _, k := range slices.Sorted(maps.Keys(c.GetEnv())) {
		if !envPattern.MatchString(k) {
			add("environment variable %q must be letters, digits and underscores", k)
		}
		v := c.GetEnv()[k]
		for i := strings.Index(v, "${"); i >= 0; i = strings.Index(v, "${") {
			v = v[i+2:]
			if !placeholderPattern.MatchString(v) {
				add("environment variable %q: only ${secret:<key>}, ${address}, ${peer_port}, ${uid} and ${gid} may follow $", k)
				break
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.GetVolumes())) {
		target := c.GetVolumes()[name]
		if !taskPattern.MatchString(name) {
			add("volume name %q must be lowercase letters, digits and dashes", name)
		}
		if !path.IsAbs(target) || path.Clean(target) == "/" {
			add("volume %q: mount path %q must be absolute and not /", name, target)
		}
	}
	folders := map[string]bool{}
	for _, f := range c.GetFolders() {
		switch {
		case !taskPattern.MatchString(f.GetName()):
			add("folder name %q must be lowercase letters, digits and dashes", f.GetName())
		case folders[f.GetName()]:
			add("folder name %q is not unique", f.GetName())
		}
		folders[f.GetName()] = true
		if p := f.GetPath(); !path.IsAbs(p) || path.Clean(p) == "/" || slices.Contains(slices.Collect(maps.Values(c.GetVolumes())), p) {
			add("folder %q: mount path %q must be absolute, not / and no volume's", f.GetName(), p)
		}
	}
	if c.GetPeerPort() > 65535 {
		add("peer_port must be 1 to 65535")
	}
	if c.GetCpus() < 0 {
		add("cpus must not be negative")
	}
	return problems
}

// ContainerSecrets returns the keys of the secrets a container
// dependency's environment and command ask for with ${secret:<key>},
// sorted.
func ContainerSecrets(c *pluginv1.ContainerDependency) []string {
	var keys []string
	for _, v := range slices.Concat(slices.Collect(maps.Values(c.GetEnv())), c.GetCommand()) {
		for _, m := range secretPattern.FindAllStringSubmatch(v, -1) {
			keys = append(keys, m[1])
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// Container returns the plugin's container dependency of a name.
func Container(m *pluginv1.Manifest, name string) (*pluginv1.ContainerDependency, bool) {
	i := slices.IndexFunc(m.GetContainers(), func(c *pluginv1.ContainerDependency) bool { return c.GetName() == name })
	if i < 0 {
		return nil, false
	}
	return m.GetContainers()[i], true
}

// ServesKind reports whether the manifest's metadata provider gives
// metadata for a kind: one of its metadata_kinds, or with none any kind
// but MEDIA_KIND_JAV, which a plugin provides only by declaring it.
func ServesKind(m *pluginv1.Manifest, kind pluginv1.MediaKind) bool {
	if kinds := m.GetMetadataKinds(); len(kinds) > 0 {
		return slices.Contains(kinds, kind)
	}
	return kind != pluginv1.MediaKind_MEDIA_KIND_JAV
}

// HasCapability reports whether the manifest declares c.
func HasCapability(m *pluginv1.Manifest, c pluginv1.Capability) bool {
	return slices.Contains(m.GetCapabilities(), c)
}

// Executable returns the path of the plugin's executable or module in dir.
func Executable(dir string, m *pluginv1.Manifest) string {
	if m.GetRuntime() == pluginv1.Runtime_RUNTIME_WASM {
		return filepath.Join(dir, "plugin.wasm")
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, "plugin.exe")
	}
	return filepath.Join(dir, "plugin")
}

// AllowsHost reports whether a host name (with optional port) matches the
// manifest's HTTP permissions. "*.example.com" matches subdomains of
// example.com but not example.com itself.
func AllowsHost(m *pluginv1.Manifest, host string) bool {
	host = strings.ToLower(host)
	for _, pattern := range m.GetPermissions().GetHttpHosts() {
		pattern = strings.ToLower(pattern)
		if suffix, ok := strings.CutPrefix(pattern, "*"); ok {
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				return true
			}
			continue
		}
		if host == pattern {
			return true
		}
	}
	return false
}

// AllowsProcedure reports whether the manifest's API scopes cover a Connect
// procedure ("/<package>.<Service>/<Method>"); readOnly tells whether the
// method has no side effects, which ":read" scopes require.
func AllowsProcedure(m *pluginv1.Manifest, procedure string, readOnly bool) bool {
	service, _, ok := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
	if !ok {
		return false
	}
	for _, scope := range m.GetPermissions().GetApi() {
		name, read := strings.CutSuffix(scope, ":read")
		if name == service && (!read || readOnly) {
			return true
		}
	}
	return false
}

// ConsumesEvent reports whether the manifest's event patterns match an
// event type.
func ConsumesEvent(m *pluginv1.Manifest, eventType string) bool {
	category, _, _ := strings.Cut(eventType, ".")
	for _, pattern := range m.GetPermissions().GetEvents() {
		if pattern == "*" || pattern == eventType || pattern == category+".*" {
			return true
		}
	}
	return false
}

// Schema validates plugin configuration.
type Schema struct{ s *jsonschema.Schema }

// CompileSchema compiles a JSON Schema document.
func CompileSchema(doc string) (*Schema, error) {
	parsed, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("config.json", parsed); err != nil {
		return nil, err
	}
	s, err := c.Compile("config.json")
	if err != nil {
		return nil, err
	}
	return &Schema{s}, nil
}

// Validate checks a configuration document against the schema.
func (s *Schema) Validate(configJSON string) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader([]byte(configJSON)))
	if err != nil {
		return fmt.Errorf("config is not valid JSON: %w", err)
	}
	err = s.s.Validate(doc)
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return err
	}
	// The default message leads with the schema's URL, which tells a user
	// nothing; name only where the configuration fails and why.
	var problems []string
	for _, u := range ve.BasicOutput().Errors {
		if u.Error == nil || strings.HasPrefix(u.Error.String(), "validation failed") {
			continue
		}
		at := ""
		if u.InstanceLocation != "" {
			at = " at " + u.InstanceLocation
		}
		problems = append(problems, u.Error.String()+at)
	}
	if len(problems) == 0 {
		return err
	}
	return fmt.Errorf("invalid config: %s", strings.Join(problems, "; "))
}

// ValidateConfig checks configJSON against the manifest's schema; a manifest
// without a schema accepts any JSON object.
func ValidateConfig(m *pluginv1.Manifest, configJSON string) error {
	if m.GetConfigSchema() == "" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(configJSON), &obj); err != nil {
			return fmt.Errorf("config must be a JSON object: %w", err)
		}
		return nil
	}
	s, err := CompileSchema(m.GetConfigSchema())
	if err != nil {
		return err
	}
	return s.Validate(configJSON)
}

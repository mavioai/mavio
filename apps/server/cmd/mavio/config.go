package main

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"github.com/mavioai/mavio/apps/server/internal/certs"
	"github.com/mavioai/mavio/apps/server/internal/plugins"
	"github.com/mavioai/mavio/apps/server/internal/server"
	"github.com/mavioai/mavio/libs/containers"
)

// Everything Mavio keeps lives in its home, by default ~/.mavio:
//
//	config.toml   settings, optional
//	mavio.db      the SQLite database
//	identity.key  the server's identity key, which signs its sessions
//	certificates/ the *.<ID>.s.mavio.fyi certificate of a server in
//	              mavio.dev mode, with its key and ACME account keys
//	plugins/      one folder per plugin
//	metadata/     artwork chosen for items
//	backups/      backups
//	rclone/       rclone.conf of the rcd the server runs, and rclone.pass,
//	              the password it is encrypted with
//	cache/        downloaded and resized images, compiled plugins, in
//	              transcodes/ the segments of running transcodes and, in
//	              rclone/blocks/, the files read from cloud storage
//
// A setting comes from, in order, its flag, its MAVIO_* environment
// variable (MAVIO_CACHE_DIR for cache-dir), config.toml and the layout
// above. Paths in config.toml must be absolute; relative paths in flags
// and variables are relative to the working directory.
const (
	homeName   = ".mavio"
	configName = "config.toml"
	envPrefix  = "MAVIO"
)

// setting is a key of config.toml, which is also a flag.
type setting struct {
	key, usage string
	// path settings name a file or directory.
	path bool
	// def is the default, given the home and the settings resolved
	// before it.
	def func(home string, cfg *server.Config) string
}

// settings are the keys of config.toml; defaults may depend on earlier
// settings.
var settings = []setting{
	{key: "addr", usage: "HTTP listen address", def: constant(":8686")},
	{key: "database", usage: "database: sqlite:<path> or postgres://…", def: func(home string, _ *server.Config) string {
		return "sqlite:" + filepath.Join(home, "mavio.db")
	}},
	{key: "identity-key", path: true, usage: "the server's identity key, created when missing; it signs the server's sessions", def: under("identity.key")},
	{key: "ffmpeg", usage: "ffmpeg binary; without it media is only played directly", def: constant("ffmpeg")},
	{key: "ffprobe", usage: "ffprobe binary; without it libraries are not scanned", def: constant("ffprobe")},
	{key: "rclone", usage: "rclone binary run as an rcd for libraries on rclone remotes, the one beside the server's executable as releases ship it, else rclone on PATH; empty runs none", def: bundled("rclone")},
	{key: "rclone-config", path: true, usage: "rclone.conf of the rcd the server runs, created encrypted when missing", def: func(home string, _ *server.Config) string {
		return filepath.Join(home, "rclone", "rclone.conf")
	}},
	{key: "rclone-url", usage: "address of an rclone rcd to reach instead of running one: https://…, http:// on the loopback interface, or unix:///path", def: constant("")},
	{key: "rclone-user", usage: "user of the rcd at rclone-url", def: constant("")},
	{key: "rclone-pass", usage: "password of the rcd at rclone-url", def: constant("")},
	{key: "rclone-cache-size", usage: "disk space the files of libraries on cloud storage are cached in, such as 10GiB; 0 caches none", def: constant("10GiB")},
	{key: "cache-dir", path: true, usage: "directory for downloaded and resized images, compiled plugins and transcodes", def: under("cache")},
	{key: "transcode-dir", path: true, usage: "directory for the segments of running transcodes", def: func(_ string, cfg *server.Config) string {
		return filepath.Join(cfg.CacheDir, "transcodes")
	}},
	{key: "plugin-dir", path: true, usage: "directory holding one folder per plugin; empty runs none", def: under("plugins")},
	{key: "plugin-seed-dir", path: true, usage: "directory of plugin folders installed into plugin-dir once, such as those a container image ships; empty seeds none", def: constant("")},
	{key: "plugin-dev", usage: "plugins under development, run in place and restarted when their files change: a plugin's project, whose dist/dev its dev target builds, or a plugin folder, several separated as in PATH", def: constant("")},
	{key: "plugin-data-dir", path: true, usage: "directory holding the plugins' data folders", def: under("plugin-data")},
	{key: "container-endpoint", usage: "container engine the plugins' container dependencies run on: unix:///path, npipe:////./pipe/name or tcp:// on the loopback interface; empty uses DOCKER_HOST, else the first usual Docker or Podman socket that answers", def: constant("")},
	{key: "container-prefix", usage: "prefix of the names of the containers, volumes and network the server creates, which a second server on the same engine changes: lowercase letters, digits and hyphens", def: constant(containers.DefaultPrefix)},
	{key: "metadata-dir", path: true, usage: "directory for the artwork chosen for items of libraries not saving metadata next to their media", def: under("metadata")},
	{key: "backup-dir", path: true, usage: "directory for backups; empty makes none", def: under("backups")},
	{key: "speech-dir", path: true, usage: "directory for the speech of the assistant's answers, kept with their conversations; empty keeps none", def: under("speech")},
	{key: "advertise-addr", usage: "comma-separated IP addresses clients on the network reach the server at, published to mavio.dev and answered by local discovery instead of the interfaces' own, as for a server in a container; empty uses the interfaces'", def: constant("")},
	{key: "discovery-addr", usage: "UDP address answering discovery requests from clients on the local network; empty answers none", def: constant(":7359")},
	{key: "plugin-catalog", usage: "catalog of the first-party plugins a new server starts with: a URL, or the path of a catalog file, such as the plugins/catalog.json tools/plugindist builds in a checkout; empty starts with none", def: constant(plugins.OfficialCatalog)},
	{key: "mavio-dev-url", usage: "base URL of mavio.dev's API, which servers in mavio.dev mode are claimed at and connect to", def: constant("https://mavio.dev/api")},
	{key: "certificate-dir", path: true, usage: "directory of the server's s.mavio.fyi certificate in mavio.dev mode; empty obtains none", def: under("certificates")},
	{key: "acme-directories", usage: "comma-separated ACME directory URLs the s.mavio.fyi certificate is obtained from, tried in order", def: constant(certs.LetsEncrypt + "," + certs.GoogleTrustServices)},
	{key: "claim-token", usage: "claim code from mavio.dev/claim, which claims an unclaimed server when it starts", def: constant("")},
	{key: "open-browser", usage: "open the setup in the default browser when a new server starts on a desktop", def: constant("true")},
	{key: "dev", usage: "serve the development player at /dev/player", def: constant("false")},
	{key: "dev-library", path: true, usage: "add the Movies and Shows folders of this directory as libraries, e.g. .fixtures/dev-library", def: constant("")},
}

func constant(s string) func(string, *server.Config) string {
	return func(string, *server.Config) string { return s }
}

// bundled is the default of a tool releases ship beside the server's
// executable: that file where it is, else name, looked up on PATH.
func bundled(name string) func(string, *server.Config) string {
	return func(string, *server.Config) string {
		exe, err := os.Executable()
		if err != nil {
			return name
		}
		return beside(exe, name)
	}
}

// beside returns the executable name in the folder of exe, following a
// link to exe, or name when there is none.
func beside(exe, name string) string {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	p := filepath.Join(filepath.Dir(exe), name)
	if runtime.GOOS == "windows" {
		p += ".exe"
	}
	if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
		return p
	}
	return name
}

func under(name string) func(string, *server.Config) string {
	return func(home string, _ *server.Config) string { return filepath.Join(home, name) }
}

// options are the settings of a run.
type options struct {
	// Home is the absolute Mavio home.
	Home string
	// Addr is the HTTP listen address.
	Addr   string
	Server server.Config
}

// defineFlags defines the home flag and a flag per setting.
func defineFlags(flags *pflag.FlagSet) {
	flags.String("home", "", "Mavio home holding "+configName+", the database, plugins, metadata, backups and cache (default ~/"+homeName+")")
	for _, s := range settings {
		if s.key == "dev" || s.key == "open-browser" {
			flags.Bool(s.key, s.def("", &server.Config{}) == "true", s.usage)
			continue
		}
		flags.String(s.key, "", s.usage+defaultHelp(s))
	}
}

// defaultHelp describes a setting's default for its flag's usage.
func defaultHelp(s setting) string {
	switch d := s.def("<home>", &server.Config{CacheDir: "<cache-dir>"}); {
	case d == "":
		return ""
	case strings.Contains(d, "<"):
		return " (default " + filepath.ToSlash(d) + ")"
	default:
		return fmt.Sprintf(" (default %q)", d)
	}
}

// load resolves the settings of a run from flags, MAVIO_* environment
// variables, the home's config.toml and the defaults, and creates the
// directories they name.
func load(flags *pflag.FlagSet) (options, error) {
	v := viper.New()
	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	v.AutomaticEnv()
	// An empty variable empties a setting, such as MAVIO_PLUGIN_DIR= for no plugins.
	v.AllowEmptyEnv(true)
	if err := v.BindPFlags(flags); err != nil {
		return options{}, err
	}
	// fromFile reports whether a setting comes from config.toml, whose
	// paths must be absolute.
	fromFile := func(key string) bool {
		if f := flags.Lookup(key); f != nil && f.Changed {
			return false
		}
		if _, ok := os.LookupEnv(envPrefix + "_" + strings.ToUpper(strings.ReplaceAll(key, "-", "_"))); ok {
			return false
		}
		return v.InConfig(key)
	}

	home := v.GetString("home")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return options{}, fmt.Errorf("locate home: %w; set --home or MAVIO_HOME", err)
		}
		home = filepath.Join(user, homeName)
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return options{}, err
	}
	if err := os.MkdirAll(home, 0o750); err != nil {
		return options{}, fmt.Errorf("create home: %w", err)
	}

	v.SetConfigFile(filepath.Join(home, configName))
	if err := v.ReadInConfig(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return options{}, fmt.Errorf("read %s: %w", v.ConfigFileUsed(), err)
	}
	for _, key := range v.AllKeys() {
		if v.InConfig(key) && !slices.ContainsFunc(settings, func(s setting) bool { return s.key == key }) {
			return options{}, fmt.Errorf("%s: unknown setting %q", v.ConfigFileUsed(), key)
		}
	}

	o := options{Home: home}
	cfg := &o.Server
	for _, s := range settings {
		v.SetDefault(s.key, s.def(home, cfg))
		value := v.GetString(s.key)
		file, isPath := value, s.path
		if s.key == "database" {
			file, isPath = strings.CutPrefix(value, "sqlite:")
		}
		if s.key == "plugin-catalog" {
			isPath = !strings.Contains(value, "://")
		}
		if s.key == "plugin-dev" {
			for p := range strings.SplitSeq(value, string(filepath.ListSeparator)) {
				if p == "" {
					continue
				}
				if fromFile(s.key) && !filepath.IsAbs(p) {
					return options{}, fmt.Errorf("%s: %s %q is not an absolute path", v.ConfigFileUsed(), s.key, p)
				}
				abs, err := filepath.Abs(p)
				if err != nil {
					return options{}, fmt.Errorf("%s: %w", s.key, err)
				}
				cfg.PluginDev = append(cfg.PluginDev, abs)
			}
			continue
		}
		if isPath && file != "" {
			if fromFile(s.key) && !filepath.IsAbs(file) {
				return options{}, fmt.Errorf("%s: %s %q is not an absolute path", v.ConfigFileUsed(), s.key, file)
			}
			if file, err = filepath.Abs(file); err != nil {
				return options{}, fmt.Errorf("%s: %w", s.key, err)
			}
			switch s.key {
			case "database":
				value = "sqlite:" + file
			case "plugin-catalog":
				value = fileURL(file)
			default:
				value = file
			}
		}
		if err := assign(&o, s.key, value); err != nil {
			return options{}, err
		}
	}

	dirs := []string{cfg.CacheDir, cfg.TranscodeDir, cfg.PluginDir, cfg.PluginDataDir, cfg.MetadataDir, cfg.BackupDir, cfg.SpeechDir}
	if file, ok := strings.CutPrefix(cfg.Database, "sqlite:"); ok && file != "" {
		dirs = append(dirs, filepath.Dir(file))
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return options{}, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return o, nil
}

// fileURL returns the file URL of an absolute path.
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		// A Windows path, such as C:/mavio/plugins/catalog.json.
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// assign sets a setting's value.
func assign(o *options, key, value string) error {
	cfg := &o.Server
	targets := map[string]*string{
		"addr": &o.Addr, "database": &cfg.Database, "identity-key": &cfg.IdentityKey, "ffmpeg": &cfg.FFmpeg, "ffprobe": &cfg.FFprobe,
		"rclone": &cfg.Rclone, "rclone-config": &cfg.RcloneConfig, "rclone-url": &cfg.RcloneURL,
		"rclone-user": &cfg.RcloneUser, "rclone-pass": &cfg.RclonePass,
		"cache-dir": &cfg.CacheDir, "transcode-dir": &cfg.TranscodeDir, "plugin-dir": &cfg.PluginDir,
		"plugin-seed-dir": &cfg.PluginSeedDir, "plugin-data-dir": &cfg.PluginDataDir, "container-endpoint": &cfg.ContainerEndpoint, "container-prefix": &cfg.ContainerPrefix,
		"metadata-dir": &cfg.MetadataDir, "backup-dir": &cfg.BackupDir, "speech-dir": &cfg.SpeechDir, "discovery-addr": &cfg.DiscoveryAddr,
		"plugin-catalog": &cfg.PluginCatalog, "mavio-dev-url": &cfg.MavioDevURL, "certificate-dir": &cfg.CertificateDir, "claim-token": &cfg.ClaimToken, "dev-library": &cfg.DevLibrary,
	}
	if key == "container-prefix" {
		if err := (containers.Names{Prefix: value}).Validate(); err != nil {
			return err
		}
	}
	if key == "rclone-cache-size" {
		n, err := parseSize(value)
		if err != nil {
			return fmt.Errorf("rclone-cache-size: %w", err)
		}
		cfg.RcloneCacheSize = n
		return nil
	}
	if key == "advertise-addr" {
		cfg.AdvertiseAddrs = nil
		for a := range strings.SplitSeq(value, ",") {
			if a = strings.TrimSpace(a); a == "" {
				continue
			}
			addr, err := netip.ParseAddr(a)
			if err != nil {
				return fmt.Errorf("advertise-addr: %w", err)
			}
			cfg.AdvertiseAddrs = append(cfg.AdvertiseAddrs, addr.Unmap())
		}
		return nil
	}
	if key == "acme-directories" {
		cfg.ACMEDirectories = nil
		for u := range strings.SplitSeq(value, ",") {
			if u = strings.TrimSpace(u); u != "" {
				cfg.ACMEDirectories = append(cfg.ACMEDirectories, u)
			}
		}
		return nil
	}
	if b := map[string]*bool{"dev": &cfg.Dev, "open-browser": &cfg.OpenBrowser}[key]; b != nil {
		switch strings.ToLower(value) {
		case "true", "1", "yes":
			*b = true
		case "false", "0", "no", "":
			*b = false
		default:
			return fmt.Errorf("%s: %q is not a boolean", key, value)
		}
		return nil
	}
	*targets[key] = value
	return nil
}

// parseSize parses a size in bytes, with an optional binary suffix: K,
// M, G or T, with or without "i" and "B" ("10GiB", "512M", "0").
func parseSize(s string) (int64, error) {
	t := strings.TrimSpace(s)
	shift := 0
	lower := strings.ToLower(t)
	lower = strings.TrimSuffix(lower, "b")
	lower = strings.TrimSuffix(lower, "i")
	if n := len(lower); n > 0 {
		if i := strings.IndexByte("kmgt", lower[n-1]); i >= 0 {
			shift = 10 * (i + 1)
			lower = lower[:n-1]
		}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(lower), 10, 64)
	if err != nil || n < 0 || n > math.MaxInt64>>shift {
		return 0, fmt.Errorf("%q is not a size", s)
	}
	return n << shift, nil
}

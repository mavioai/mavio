package main

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// run loads the settings of a run with args, after writing toml to the
// home's config.toml when not empty.
func run(t *testing.T, home, toml string, args ...string) (options, error) {
	t.Helper()
	if toml != "" {
		if err := os.MkdirAll(home, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, configName), []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	flags := pflag.NewFlagSet("mavio", pflag.ContinueOnError)
	defineFlags(flags)
	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	return load(flags)
}

func TestLoadDefaults(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	o, err := run(t, "", "")
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(user, ".mavio")
	cfg := o.Server
	for _, tc := range []struct{ name, got, want string }{
		{"home", o.Home, home},
		{"addr", o.Addr, ":8686"},
		{"database", cfg.Database, "sqlite:" + filepath.Join(home, "mavio.db")},
		{"ffmpeg", cfg.FFmpeg, "ffmpeg"},
		{"cache-dir", cfg.CacheDir, filepath.Join(home, "cache")},
		{"transcode-dir", cfg.TranscodeDir, filepath.Join(home, "cache", "transcodes")},
		{"plugin-dir", cfg.PluginDir, filepath.Join(home, "plugins")},
		{"plugin-seed-dir", cfg.PluginSeedDir, ""},
		{"plugin-data-dir", cfg.PluginDataDir, filepath.Join(home, "plugin-data")},
		{"metadata-dir", cfg.MetadataDir, filepath.Join(home, "metadata")},
		{"backup-dir", cfg.BackupDir, filepath.Join(home, "backups")},
		{"speech-dir", cfg.SpeechDir, filepath.Join(home, "speech")},
		{"discovery-addr", cfg.DiscoveryAddr, ":7359"},
		{"plugin-catalog", cfg.PluginCatalog, "https://github.com/mavioai/plugins/releases/latest/download/catalog.json"},
		{"mavio-dev-url", cfg.MavioDevURL, "https://mavio.dev/api"},
		{"claim-token", cfg.ClaimToken, ""},
		{"dev-library", cfg.DevLibrary, ""},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
	if cfg.Dev {
		t.Error("dev = true, want false")
	}
	if !cfg.OpenBrowser {
		t.Error("open-browser = false, want true")
	}
	if cfg.RcloneCacheSize != 10<<30 {
		t.Errorf("rclone-cache-size = %d, want %d", cfg.RcloneCacheSize, 10<<30)
	}
	for _, dir := range []string{"cache/transcodes", "plugins", "plugin-data", "metadata", "backups"} {
		if fi, err := os.Stat(filepath.Join(home, dir)); err != nil || !fi.IsDir() {
			t.Errorf("%s not created: %v", dir, err)
		}
	}
}

func TestLoadPrecedence(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	home := filepath.Join(t.TempDir(), "home")
	elsewhere := t.TempDir()
	toml := strings.Join([]string{
		`addr = ":9000"`,
		fmt.Sprintf("database = %q", "sqlite:"+filepath.Join(elsewhere, "db", "library.db")),
		fmt.Sprintf("cache-dir = %q", filepath.Join(elsewhere, "unused")),
		fmt.Sprintf("plugin-dir = %q", filepath.Join(elsewhere, "extensions")),
		`backup-dir = ""`,
		`metadata-dir = "art"`,
		`dev = true`,
	}, "\n")
	t.Setenv("MAVIO_HOME", home)
	t.Setenv("MAVIO_METADATA_DIR", "env-art")
	t.Setenv("MAVIO_ADDR", ":9100")
	t.Setenv("MAVIO_ADVERTISE_ADDR", "192.168.1.10, fd00::10")
	o, err := run(t, home, toml, "--addr", ":9200", "--cache-dir", "cache", "--plugin-catalog", "plugins/catalog.json",
		"--plugin-dev", "plugins/smoke"+string(filepath.ListSeparator)+filepath.Join(elsewhere, "pipecat"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := o.Server
	for _, tc := range []struct{ name, got, want string }{
		{"home from the variable", o.Home, home},
		{"addr: the flag before the variable and file", o.Addr, ":9200"},
		{"database from the file", cfg.Database, "sqlite:" + filepath.Join(elsewhere, "db", "library.db")},
		{"cache-dir: a relative flag is relative to the working directory", cfg.CacheDir, filepath.Join(work, "cache")},
		{"transcode-dir follows cache-dir", cfg.TranscodeDir, filepath.Join(work, "cache", "transcodes")},
		{"plugin-dir from the file", cfg.PluginDir, filepath.Join(elsewhere, "extensions")},
		{"backup-dir: emptied by the file", cfg.BackupDir, ""},
		{"metadata-dir: the variable before the file, whose relative path is then not checked", cfg.MetadataDir, filepath.Join(work, "env-art")},
		{"plugin-catalog: a path becomes a file URL", cfg.PluginCatalog, fileURL(filepath.Join(work, "plugins", "catalog.json"))},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
	if !cfg.Dev {
		t.Error("dev = false, want true from the file")
	}
	if want := []string{filepath.Join(work, "plugins", "smoke"), filepath.Join(elsewhere, "pipecat")}; !slices.Equal(cfg.PluginDev, want) {
		t.Errorf("plugin-dev = %q, want %q", cfg.PluginDev, want)
	}
	if want := []netip.Addr{netip.MustParseAddr("192.168.1.10"), netip.MustParseAddr("fd00::10")}; !slices.Equal(cfg.AdvertiseAddrs, want) {
		t.Errorf("advertise-addr = %v, want %v", cfg.AdvertiseAddrs, want)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "db")); err != nil {
		t.Errorf("database folder not created: %v", err)
	}
}

func TestLoadRejects(t *testing.T) {
	for _, tc := range []struct{ name, toml string }{
		{"unknown setting", `plugins-dir = "x"`},
		{"home in the file", `home = "/elsewhere"`},
		{"nested table", "[server]\naddr = \":1\""},
		{"malformed", `addr = `},
		{"not a boolean", `dev = "maybe"`},
		{"not a size", `rclone-cache-size = "lots"`},
		{"not an address", `advertise-addr = "nas.local"`},
		{"relative folder", `plugin-dir = "plugins"`},
		{"relative database", `database = "sqlite:mavio.db"`},
		{"home-relative folder", `cache-dir = "~/cache"`},
		{"relative catalog", `plugin-catalog = "plugins/catalog.json"`},
		{"relative development plugin", `plugin-dev = "plugins/smoke"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			if _, err := run(t, home, tc.toml, "--home", home); err == nil {
				t.Error("load = nil error, want one")
			}
		})
	}
}

func TestParseSize(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int64
		ok   bool
	}{
		{"0", 0, true},
		{"1234", 1234, true},
		{"10GiB", 10 << 30, true},
		{"10G", 10 << 30, true},
		{"512mb", 512 << 20, true},
		{"64Ki", 64 << 10, true},
		{"2T", 2 << 40, true},
		{" 1 GiB ", 1 << 30, true},
		{"", 0, false},
		{"GiB", 0, false},
		{"-1", 0, false},
		{"1.5G", 0, false},
		{"9000000000T", 0, false},
	} {
		got, err := parseSize(tc.in)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("parseSize(%q) = %d, %v, want = %d, ok %t", tc.in, got, err, tc.want, tc.ok)
		}
	}
}

func TestBesideExecutable(t *testing.T) {
	// The temporary folder may be a link, as on macOS, which beside follows.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "mavio")
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	for _, f := range []string{exe, filepath.Join(dir, "rclone"+ext)} {
		if err := os.WriteFile(f, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct{ name, want string }{
		{"rclone", filepath.Join(dir, "rclone"+ext)},
		// What releases do not ship is looked up on PATH.
		{"ffmpeg", "ffmpeg"},
	}
	for _, c := range cases {
		if got := beside(exe, c.name); got != c.want {
			t.Errorf("beside(%s) = %q, want = %q", c.name, got, c.want)
		}
	}
}

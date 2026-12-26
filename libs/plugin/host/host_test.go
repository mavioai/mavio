package host_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/host"
	"github.com/mavioai/mavio/libs/plugin/host/process"
	"github.com/mavioai/mavio/libs/plugin/host/wasm"
	"github.com/mavioai/mavio/libs/plugin/internal/osinfo"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

var (
	wasmBin, nativeBin string
	buildErr           error
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "mavio-plugin-test-")
	if err != nil {
		panic(err)
	}
	wasmBin = filepath.Join(dir, "plugin.wasm")
	nativeBin = filepath.Join(dir, "plugin")
	if runtime.GOOS == "windows" {
		nativeBin += ".exe"
	}
	pkg := "github.com/mavioai/mavio/libs/plugin/internal/testplugin"
	wasmBuild := exec.Command("go", "build", "-buildmode=c-shared", "-o", wasmBin, pkg)
	wasmBuild.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if out, err := wasmBuild.CombinedOutput(); err != nil {
		buildErr = fmt.Errorf("build wasm test plugin: %w\n%s", err, out)
	} else if out, err := exec.Command("go", "build", "-o", nativeBin, pkg).CombinedOutput(); err != nil {
		buildErr = fmt.Errorf("build native test plugin: %w\n%s", err, out)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

const configSchema = `{"type":"object","properties":{"key":{"type":"string"}},"required":["key"]}`

// pluginDir lays out a plugin directory for the runtime with the given HTTP
// permissions.
func pluginDir(t *testing.T, rt string, hosts ...string) string {
	t.Helper()
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	dir := t.TempDir()
	src, dst := nativeBin, filepath.Join(dir, filepath.Base(nativeBin))
	runtimeName := "RUNTIME_PROCESS"
	if rt == "wasm" {
		src, dst, runtimeName = wasmBin, filepath.Join(dir, "plugin.wasm"), "RUNTIME_WASM"
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatal(err)
	}
	// Only WASM plugins may resolve folders.
	resolver := ""
	if rt == "wasm" {
		resolver = `,"CAPABILITY_RESOLVER"`
	}
	quoted := make([]string, len(hosts))
	for i, h := range hosts {
		quoted[i] = fmt.Sprintf("%q", h)
	}
	manifest := fmt.Sprintf(`{"id":"dev.mavio.testplugin","name":"Test","version":"0.1.0","runtime":%q,
		"capabilities":["CAPABILITY_METADATA_PROVIDER","CAPABILITY_TASK_RUNNER","CAPABILITY_EVENT_CONSUMER","CAPABILITY_HTTP_HANDLER","CAPABILITY_DEVICE_CONTROLLER","CAPABILITY_IMAGE_PROVIDER",
			"CAPABILITY_LOCAL_METADATA","CAPABILITY_METADATA_SAVER","CAPABILITY_METADATA_PROCESSOR","CAPABILITY_LYRICS_PROVIDER",
			"CAPABILITY_INTRO_PROVIDER","CAPABILITY_IMAGE_GENERATOR","CAPABILITY_MEDIA_SOURCE_PROVIDER","CAPABILITY_PASSWORD_RESET","CAPABILITY_EPISODE_LIST_PROVIDER","CAPABILITY_DISCOVERY_PROVIDER","CAPABILITY_SCENE_MAPPING_PROVIDER","CAPABILITY_INDEXER_PROVIDER","CAPABILITY_DOWNLOAD_CLIENT_PROVIDER","CAPABILITY_RATINGS_PROVIDER"%s],"apiVersion":"1.0","configPage":"echo","localMetadataFiles":["*.title"],
		"tasks":[{"id":"write","name":"Write"},{"id":"slow","name":"Slow","timeout":"5s"}],
		"permissions":{"httpHosts":[%s],"events":["item.*"],"actAsUsers":true},"configSchema":%q}`, runtimeName, resolver, strings.Join(quoted, ","), configSchema)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

var (
	cacheOnce sync.Once
	cacheDir  string
)

func open(t *testing.T, rt string, hosts ...string) host.Plugin {
	t.Helper()
	return openWithTimeout(t, rt, 10*time.Second, hosts...)
}

func openWithTimeout(t *testing.T, rt string, callTimeout time.Duration, hosts ...string) host.Plugin {
	t.Helper()
	return openWith(t, rt, func(o *host.Options) { o.WASM.CallTimeout = callTimeout }, hosts...)
}

func openWith(t *testing.T, rt string, configure func(*host.Options), hosts ...string) host.Plugin {
	t.Helper()
	cacheOnce.Do(func() { cacheDir, _ = os.MkdirTemp("", "mavio-wasm-cache-") })
	opts := host.Options{
		WASM:    wasm.Options{CacheDir: cacheDir, CallTimeout: 10 * time.Second, Instances: 3, Logger: slog.New(slog.DiscardHandler)},
		Process: process.Options{HealthInterval: -1, Logger: slog.New(slog.DiscardHandler)},
	}
	if configure != nil {
		configure(&opts)
	}
	p, err := host.Open(t.Context(), pluginDir(t, rt, hosts...), opts)
	if err != nil {
		t.Fatalf("open %s plugin: %v", rt, err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	return p
}

func search(ctx context.Context, p host.Plugin, name string) (string, error) {
	req := pluginv1.SearchRequest_builder{Lookup: pluginv1.Lookup_builder{Name: proto.String(name)}.Build()}.Build()
	resp, err := p.Metadata().Search(ctx, req)
	if err != nil {
		return "", err
	}
	return resp.GetResults()[0].GetOverview(), nil
}

func eachRuntime(t *testing.T, fn func(t *testing.T, rt string)) {
	for _, rt := range []string{"wasm", "process"} {
		t.Run(rt, func(t *testing.T) {
			t.Parallel()
			fn(t, rt)
		})
	}
}

func TestCallsAndConfiguration(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		ctx := t.Context()
		p := open(t, rt)
		if p.Auth() != nil || p.Notifier() != nil || p.Metadata() == nil {
			t.Error("capability clients do not follow the manifest")
		}
		if got, err := search(ctx, p, "hello"); err != nil || got != "hello" {
			t.Fatalf("search = %q, %v", got, err)
		}

		if err := host.Configure(ctx, p, `{"nope":1}`); err == nil {
			t.Error("configuration violating the schema was accepted")
		}
		if err := host.Configure(ctx, p, `{"key":"v1"}`); err != nil {
			t.Fatal(err)
		}
		if err := host.Configure(ctx, p, `{"key":"reject"}`); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("plugin rejection = %v", err)
		}
		// Every instance sees the accepted configuration.
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if got, err := search(ctx, p, "config"); err != nil || got != `{"key":"v1"}` {
					t.Errorf("config seen by plugin = %q, %v", got, err)
				}
			})
		}
		wg.Wait()
	})
}

func TestFetchPermissions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "fetched "+r.URL.Path)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)

	p := open(t, "wasm", u.Hostname())
	ctx := t.Context()
	if got, err := search(ctx, p, "fetch:"+srv.URL+"/a"); err != nil || got != "fetched /a" {
		t.Errorf("allowed fetch = %q, %v", got, err)
	}
	denied := strings.Replace(srv.URL, u.Hostname(), "localhost", 1)
	if _, err := search(ctx, p, "fetch:"+denied+"/b"); connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "not in the plugin's permissions") {
		t.Errorf("denied fetch error = %v", err)
	}
}

func TestFetchingPlugin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "fetched")
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	var plugin atomic.Value
	p := openWith(t, "wasm", func(o *host.Options) {
		o.WASM.FetchClient = &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
			plugin.Store(wasm.FetchingPlugin(r.Context()))
			return http.DefaultTransport.RoundTrip(r)
		})}
	}, u.Hostname())
	if _, err := search(t.Context(), p, "fetch:"+srv.URL+"/a"); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if got := plugin.Load(); got != "dev.mavio.testplugin" {
		t.Errorf("FetchingPlugin() got = %v, want = dev.mavio.testplugin", got)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHostAPI(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		var p host.Plugin
		hostAPI := func(m *pluginv1.Manifest) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/reenter" {
					// The calling plugin is busy in this request; the host
					// may still call it.
					got, err := search(r.Context(), p, "inner")
					fmt.Fprintf(w, "%s %v", got, err)
					return
				}
				w.WriteHeader(http.StatusTeapot)
				fmt.Fprintf(w, "%s %s %s auth=%q", m.GetId(), r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"))
			})
		}
		p = openWith(t, rt, func(o *host.Options) { o.HostAPI = hostAPI })
		ctx := t.Context()
		want := `418 dev.mavio.testplugin GET /a/b?c=d auth=""`
		if got, err := search(ctx, p, "host:/a/b?c=d"); err != nil || got != want {
			t.Errorf("host call = %q, %v; want %q", got, err, want)
		}
		if got, err := search(ctx, p, "host:/reenter"); err != nil || got != "200 inner <nil>" {
			t.Errorf("reentrant host call = %q, %v", got, err)
		}
	})
}

func TestTasksAndDataFolder(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		data := t.TempDir()
		p := openWith(t, rt, func(o *host.Options) { o.DataDir, o.WASM.CallTimeout = data, time.Second })
		ctx := t.Context()
		run := func(ctx context.Context, id string) (string, error) {
			resp, err := p.Tasks().RunTask(ctx, pluginv1.RunTaskRequest_builder{TaskId: proto.String(id)}.Build())
			return resp.GetMessage(), err
		}
		msg, err := run(ctx, "write")
		if err != nil {
			t.Fatalf("write task: %v", err)
		}
		if !strings.HasSuffix(msg, ": kept") {
			t.Errorf("write task = %q", msg)
		}
		if got, err := os.ReadFile(filepath.Join(host.DataDir(data, "dev.mavio.testplugin"), "note.txt")); err != nil || string(got) != "kept" {
			t.Errorf("file in the data folder = %q, %v", got, err)
		}

		// A task's timeout replaces the WASM call timeout.
		if rt == "wasm" {
			if _, err := run(ctx, "slow"); err == nil {
				t.Error("slow task within the call timeout succeeded")
			}
		}
		if msg, err := run(host.WithCallTimeout(ctx, 5*time.Second), "slow"); err != nil || msg != "slept" {
			t.Errorf("slow task with its timeout = %q, %v", msg, err)
		}
	})
}

func TestEvents(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := openWith(t, rt, func(o *host.Options) { o.DataDir = t.TempDir() })
		ctx := t.Context()
		events := []*pluginv1.Event{
			pluginv1.Event_builder{Id: proto.String("1"), Type: proto.String("item.added")}.Build(),
			pluginv1.Event_builder{Id: proto.String("2"), Type: proto.String("item.removed")}.Build(),
		}
		if _, err := p.Events().Consume(ctx, pluginv1.ConsumeRequest_builder{Events: events}.Build()); err != nil {
			t.Fatalf("Consume() = %v", err)
		}
		if got, err := search(ctx, p, "events"); err != nil || got != "item.added item.removed" {
			t.Errorf("consumed events = %q, %v, want item.added item.removed", got, err)
		}
	})
}

func TestDevices(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		send := func(device string) error {
			_, err := p.Devices().SendCommand(t.Context(), pluginv1.SendCommandRequest_builder{
				DeviceId: proto.String(device), UserName: proto.String("ann"),
				Command: pluginv1.Command_builder{Play: pluginv1.Play_builder{ItemIds: []string{"1"}}.Build()}.Build(),
			}.Build())
			return err
		}
		if err := send("tv"); err != nil {
			t.Errorf("SendCommand(tv) = %v", err)
		}
		if err := send("radio"); connect.CodeOf(err) != connect.CodeNotFound || !strings.Contains(err.Error(), "radio cannot do that for ann") {
			t.Errorf("SendCommand(radio) = %v, want not_found naming the device and user", err)
		}
	})
}

func TestImages(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		resp, err := p.Images().GetImages(t.Context(), pluginv1.GetImagesRequest_builder{
			Lookup: pluginv1.Lookup_builder{Name: proto.String("Alien")}.Build(),
		}.Build())
		if err != nil || len(resp.GetImages()) != 1 || resp.GetImages()[0].GetUrl() != "https://images.test/Alien.jpg" {
			t.Errorf("GetImages() = %v, %v, want the Alien poster", resp, err)
		}
	})
}

func TestLocalMetadata(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		read, err := p.LocalMetadata().ReadMetadata(t.Context(), pluginv1.ReadMetadataRequest_builder{
			MediaName: proto.String("Alien.mkv"),
			Files:     []*pluginv1.LocalFile{pluginv1.LocalFile_builder{Name: proto.String("Alien.mkv.title"), Content: []byte("Alien\n")}.Build()},
		}.Build())
		if err != nil || !read.GetFound() || read.GetMetadata().GetName() != "Alien" {
			t.Errorf("ReadMetadata() = %v, %v, want Alien", read, err)
		}
		saved, err := p.Saver().SaveMetadata(t.Context(), pluginv1.SaveMetadataRequest_builder{
			MediaName: proto.String("Alien.mkv"), Metadata: pluginv1.Metadata_builder{Name: proto.String("Alien")}.Build(),
		}.Build())
		if err != nil || len(saved.GetFiles()) != 1 || saved.GetFiles()[0].GetName() != "Alien.mkv.title" || string(saved.GetFiles()[0].GetContent()) != "Alien\n" {
			t.Errorf("SaveMetadata() = %v, %v, want Alien.mkv.title", saved, err)
		}
	})
}

func TestProcessor(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		resp, err := p.Processor().ProcessMetadata(t.Context(), pluginv1.ProcessMetadataRequest_builder{
			Metadata: pluginv1.Metadata_builder{Tags: []string{"heist"}}.Build(),
		}.Build())
		if got := resp.GetMetadata().GetTags(); err != nil || !resp.GetChanged() || !slices.Equal(got, []string{"heist", "processed"}) {
			t.Errorf("ProcessMetadata() = %v, %v, want the tags heist and processed", resp, err)
		}
	})
}

func TestLyrics(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		found, err := p.Lyrics().SearchLyrics(t.Context(), pluginv1.SearchLyricsRequest_builder{Name: proto.String("Song")}.Build())
		if err != nil || len(found.GetLyrics()) != 1 || found.GetLyrics()[0].GetId() != "Song" || !found.GetLyrics()[0].GetSynced() {
			t.Fatalf("SearchLyrics() = %v, %v", found, err)
		}
		got, err := p.Lyrics().DownloadLyrics(t.Context(), pluginv1.DownloadLyricsRequest_builder{Id: proto.String("Song")}.Build())
		if err != nil || got.GetContent() != "[00:01.00]Song\n" || !got.GetSynced() {
			t.Errorf("DownloadLyrics() = %v, %v", got, err)
		}
	})
}

func TestEpisodes(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		lookup := pluginv1.Lookup_builder{Kind: pluginv1.MediaKind_MEDIA_KIND_SERIES.Enum(), DisplayOrder: proto.String("dvd")}.Build()
		got, err := p.Episodes().ListEpisodes(t.Context(), pluginv1.ListEpisodesRequest_builder{Lookup: lookup}.Build())
		if err != nil || !got.GetFound() || len(got.GetEpisodes()) != 2 || got.GetEpisodes()[1].GetMetadata().GetName() != "dvd 2" ||
			!got.GetEpisodes()[1].HasAbsoluteNumber() {
			t.Errorf("ListEpisodes() = %v, %v", got, err)
		}
	})
}

func TestDiscovery(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		catalogs, err := p.Discovery().ListCatalogs(t.Context(), &pluginv1.ListCatalogsRequest{})
		if err != nil || len(catalogs.GetCatalogs()) != 1 || catalogs.GetCatalogs()[0].GetKind() != pluginv1.CatalogKind_CATALOG_KIND_TRENDING {
			t.Errorf("ListCatalogs() = %v, %v", catalogs, err)
		}
		page, err := p.Discovery().Discover(t.Context(), pluginv1.DiscoverRequest_builder{Catalog: proto.String("trending"), Page: proto.Int32(2)}.Build())
		if err != nil || len(page.GetTitles()) != 1 || page.GetTitles()[0].GetName() != "trending 2" {
			t.Errorf("Discover() = %v, %v", page, err)
		}
		values, err := p.Discovery().ListFilterValues(t.Context(), pluginv1.ListFilterValuesRequest_builder{
			Filter: pluginv1.DiscoverFilter_DISCOVER_FILTER_KEYWORD.Enum(), Query: proto.String("heist"),
		}.Build())
		if err != nil || len(values.GetValues()) != 1 || values.GetValues()[0].GetName() != "heist" {
			t.Errorf("ListFilterValues() = %v, %v", values, err)
		}
		found, err := p.Discovery().SearchTitles(t.Context(), pluginv1.SearchTitlesRequest_builder{Query: proto.String("heat")}.Build())
		if err != nil || len(found.GetTitles()) != 1 || found.GetTitles()[0].GetName() != "heat" {
			t.Errorf("SearchTitles() = %v, %v", found, err)
		}
	})
}

func TestSceneMappings(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		mappings, err := p.SceneMappings().ListSceneMappings(t.Context(), &pluginv1.ListSceneMappingsRequest{})
		if err != nil || len(mappings.GetMappings()) != 1 || mappings.GetMappings()[0].GetTitle() != "1 Scene" {
			t.Errorf("ListSceneMappings() = %v, %v", mappings, err)
		}
		daily, err := p.SceneMappings().ListDailySeries(t.Context(), &pluginv1.ListDailySeriesRequest{})
		if err != nil || len(daily.GetSeries()) != 1 || daily.GetSeries()[0].GetExternalIds()["tvdb"] != "1" {
			t.Errorf("ListDailySeries() = %v, %v", daily, err)
		}
		numbering, err := p.SceneMappings().GetSceneNumbering(t.Context(), pluginv1.GetSceneNumberingRequest_builder{
			SeriesExternalIds: map[string]string{"tvdb": "1"},
		}.Build())
		if err != nil || !numbering.GetFound() || numbering.GetEpisodes()[0].GetSceneSeasonNumber() != 2 {
			t.Errorf("GetSceneNumbering() = %v, %v", numbering, err)
		}
	})
}

func TestRatings(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		got, err := p.Ratings().GetRatings(t.Context(), pluginv1.GetRatingsRequest_builder{
			MediaKind: pluginv1.MediaKind_MEDIA_KIND_MOVIE.Enum(), ExternalIds: map[string]string{"imdb": "tt1"},
		}.Build())
		if err != nil || len(got.GetRatings()) != 1 || got.GetRatings()[0].GetUrl() != "https://www.imdb.com/title/tt1" {
			t.Errorf("GetRatings() = %v, %v", got, err)
		}
	})
}

func TestIndexers(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		defs, err := p.Indexers().ListDefinitions(t.Context(), &pluginv1.ListDefinitionsRequest{})
		if err != nil || len(defs.GetDefinitions()) != 1 || !defs.GetDefinitions()[0].GetFields()[0].GetSecret() {
			t.Errorf("ListDefinitions() = %v, %v", defs, err)
		}
		list, err := p.Indexers().ListIndexers(t.Context(), &pluginv1.ListIndexersRequest{})
		if err != nil || len(list.GetIndexers()) != 1 || list.GetIndexers()[0].GetCapabilities().GetTvSearchParams()[1] != "season" {
			t.Errorf("ListIndexers() = %v, %v", list, err)
		}
		test, err := p.Indexers().TestIndexer(t.Context(), pluginv1.TestIndexerRequest_builder{DefinitionId: proto.String("other")}.Build())
		if err != nil || test.GetFailure() == "" {
			t.Errorf("TestIndexer(other) = %v, %v, want a failure", test, err)
		}
		found, err := p.Indexers().SearchReleases(t.Context(), pluginv1.SearchReleasesRequest_builder{Query: proto.String("Show")}.Build())
		if err != nil || len(found.GetReleases()) != 1 || found.GetReleases()[0].GetTitle() != "Show.S01E01" {
			t.Errorf("SearchReleases() = %v, %v", found, err)
		}
		file, err := p.Indexers().GetReleaseFile(t.Context(), pluginv1.GetReleaseFileRequest_builder{
			IndexerId: proto.String("test"), DownloadUrl: proto.String("https://indexer.test/1.torrent"),
		}.Build())
		if err != nil || string(file.GetData()) != "torrent" {
			t.Errorf("GetReleaseFile() = %v, %v", file, err)
		}
	})
}

func TestDownloadClients(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		defs, err := p.DownloadClients().ListDownloadClientDefinitions(t.Context(), &pluginv1.ListDownloadClientDefinitionsRequest{})
		if err != nil || len(defs.GetDefinitions()) != 1 || defs.GetDefinitions()[0].GetProtocol() != pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT {
			t.Errorf("ListDownloadClientDefinitions() = %v, %v", defs, err)
		}
		added, err := p.DownloadClients().AddDownload(t.Context(), pluginv1.AddDownloadRequest_builder{
			ClientId: proto.String("test"), Kind: pluginv1.DownloadKind_DOWNLOAD_KIND_MOVIE.Enum(), MagnetUrl: proto.String("magnet:?xt=urn:btih:ABC"),
		}.Build())
		if err != nil || added.GetDownloadId() != "ABC" {
			t.Errorf("AddDownload() = %v, %v", added, err)
		}
		list, err := p.DownloadClients().ListDownloads(t.Context(), &pluginv1.ListDownloadsRequest{})
		if err != nil || len(list.GetDownloads()) != 1 || list.GetDownloads()[0].GetStatus() != pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED {
			t.Errorf("ListDownloads() = %v, %v", list, err)
		}
	})
}

// TestHostOS checks that plugins of both runtimes learn the host's
// operating system.
func TestHostOS(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		got, err := search(t.Context(), open(t, rt), "os")
		if want := osinfo.String(); err != nil || got != want {
			t.Errorf("HostOS() = %q, %v, want = %q", got, err, want)
		}
	})
}

// TestDeviceID checks that plugins of both runtimes learn the device ID.
func TestDeviceID(t *testing.T) {
	const want = "0b7a9f1e-5c2d-5e8f-9a1b-2c3d4e5f6a7b"
	eachRuntime(t, func(t *testing.T, rt string) {
		p := openWith(t, rt, func(o *host.Options) { o.DeviceID = want })
		if got, err := search(t.Context(), p, "env:MAVIO_DEVICE_ID"); err != nil || got != want {
			t.Errorf("MAVIO_DEVICE_ID got = %q, %v, want = %q", got, err, want)
		}
	})
}

// TestEnv checks that a process plugin's environment gets what Env
// returns for it, over Process.Env.
func TestEnv(t *testing.T) {
	p := openWith(t, "process", func(o *host.Options) {
		o.Process.Env = []string{"HTTPS_PROXY=http://other", "MAVIO_TEST=kept"}
		o.Env = func(m *pluginv1.Manifest) []string { return []string{"HTTPS_PROXY=http://" + m.GetId()} }
	})
	for name, want := range map[string]string{"HTTPS_PROXY": "http://dev.mavio.testplugin", "MAVIO_TEST": "kept"} {
		if got, err := search(t.Context(), p, "env:"+name); err != nil || got != want {
			t.Errorf("%s got = %q, %v, want = %q", name, got, err, want)
		}
	}
}

func TestResolver(t *testing.T) {
	p := open(t, "wasm")
	folder := pluginv1.Folder_builder{
		LibraryKind: pluginv1.LibraryKind_LIBRARY_KIND_MOVIES.Enum(), Root: proto.String("/m"), Path: proto.String("/m/x"),
		Entries: []*pluginv1.FolderEntry{
			pluginv1.FolderEntry_builder{Name: proto.String("claim.me")}.Build(),
			pluginv1.FolderEntry_builder{Name: proto.String("skip.mkv")}.Build(),
			pluginv1.FolderEntry_builder{Name: proto.String("Film.mkv")}.Build(),
		},
	}.Build()
	ignored, err := p.Resolver().Ignore(t.Context(), pluginv1.IgnoreRequest_builder{Folder: folder}.Build())
	if err != nil || !slices.Equal(ignored.GetNames(), []string{"skip.mkv"}) {
		t.Errorf("Ignore() = %v, %v", ignored, err)
	}
	resolved, err := p.Resolver().Resolve(t.Context(), pluginv1.ResolveRequest_builder{Folder: folder}.Build())
	if err != nil || !resolved.GetClaimed() || len(resolved.GetItems()) != 2 || resolved.GetItems()[1].GetEntry() != "Film.mkv" {
		t.Errorf("Resolve() = %v, %v", resolved, err)
	}
	if open(t, "process").Resolver() != nil {
		t.Error("a process plugin resolves folders")
	}
}

func TestDataFileProviders(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		data := t.TempDir()
		p := openWith(t, rt, func(o *host.Options) { o.DataDir = data })
		ctx := t.Context()
		dir := host.DataDir(data, "dev.mavio.testplugin")

		sources, err := p.MediaSources().GetMediaSources(ctx, pluginv1.GetMediaSourcesRequest_builder{ItemId: proto.String("a")}.Build())
		if err != nil || len(sources.GetSources()) != 0 {
			t.Errorf("GetMediaSources() without a source = %v, %v", sources, err)
		}
		for name, content := range map[string]string{"intros": "a\nb\n", "source": "http://media.test/x.mkv\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		intros, err := p.Intros().GetIntros(ctx, pluginv1.GetIntrosRequest_builder{ItemId: proto.String("x")}.Build())
		if err != nil || !slices.Equal(intros.GetItemIds(), []string{"a", "b"}) {
			t.Errorf("GetIntros() = %v, %v, want [a b]", intros, err)
		}
		sources, err = p.MediaSources().GetMediaSources(ctx, pluginv1.GetMediaSourcesRequest_builder{ItemId: proto.String("a")}.Build())
		if err != nil || len(sources.GetSources()) != 1 || sources.GetSources()[0].GetUrl() != "http://media.test/x.mkv" {
			t.Errorf("GetMediaSources() = %v, %v", sources, err)
		}

		images, err := p.ImageGenerator().GenerateImages(ctx, pluginv1.GenerateImagesRequest_builder{
			ItemId: proto.String("x"), ImageKinds: []pluginv1.ImageKind{pluginv1.ImageKind_IMAGE_KIND_BACKDROP, pluginv1.ImageKind_IMAGE_KIND_PRIMARY},
		}.Build())
		if err != nil || len(images.GetImages()) != 1 || !strings.HasPrefix(string(images.GetImages()[0].GetContent()), "\x89PNG") {
			t.Errorf("GenerateImages() = %v, %v", images, err)
		}

		if _, err := p.PasswordReset().StartReset(ctx, pluginv1.StartResetRequest_builder{UserName: proto.String("ann"), Pin: proto.String("1234")}.Build()); err != nil {
			t.Fatalf("StartReset() = %v", err)
		}
		if got, err := os.ReadFile(filepath.Join(dir, "resets")); err != nil || string(got) != "ann 1234\n" {
			t.Errorf("resets = %q, %v", got, err)
		}
	})
}

func TestHTTPRoutes(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		do := func(method, target, auth, body string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
			if auth != "" {
				req.Header.Set("Authorization", auth)
			}
			w := httptest.NewRecorder()
			p.HTTP().ServeHTTP(w, req)
			return w
		}
		// Routes see the method, path, query, the client's Authorization
		// and body, never the host's token.
		w := do(http.MethodPut, "/echo?a=1", "Basic eDp5", "hello")
		want := `PUT /echo a=1 auth="Basic eDp5" token="" body=hello`
		if w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("PUT /echo = %d %q, want %q", w.Code, w.Body, want)
		}
		if w := do(http.MethodGet, "/missing", "", ""); w.Code != http.StatusNotFound {
			t.Errorf("GET /missing = %d, want 404", w.Code)
		}
		// WASM bodies are bounded.
		if rt == "wasm" {
			if w := do(http.MethodGet, "/big", "", ""); w.Code != http.StatusBadGateway {
				t.Errorf("GET /big = %d, want 502", w.Code)
			}
			if w := do(http.MethodPost, "/echo", "", strings.Repeat("x", 17<<20)); w.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("POST of 17 MiB = %d, want 413", w.Code)
			}
		} else if w := do(http.MethodGet, "/big", "", ""); w.Code != http.StatusOK || w.Body.Len() != 17<<20 {
			t.Errorf("GET /big = %d with %d bytes, want 17 MiB", w.Code, w.Body.Len())
		}
	})
}

func TestHostAPIUnavailable(t *testing.T) {
	eachRuntime(t, func(t *testing.T, rt string) {
		p := open(t, rt)
		_, err := search(t.Context(), p, "host:/a")
		if connect.CodeOf(err) != connect.CodeUnavailable {
			t.Errorf("host call without a host API = %v, want unavailable", err)
		}
	})
}

func TestWASMFailuresAreIsolated(t *testing.T) {
	ctx := t.Context()
	// "slow" sleeps for two seconds, exceeding this timeout.
	p := openWithTimeout(t, "wasm", time.Second)
	if err := host.Configure(ctx, p, `{"key":"kept"}`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"panic", "crash", "slow"} {
		if _, err := search(ctx, p, name); err == nil {
			t.Errorf("%s: call succeeded, want an error", name)
		}
		// The broken instance is replaced; later calls work and keep the
		// configuration.
		for range 4 {
			if got, err := search(ctx, p, "config"); err != nil || got != `{"key":"kept"}` {
				t.Errorf("after %s: search = %q, %v", name, got, err)
			}
		}
	}
}

func TestProcessRestartsAfterCrash(t *testing.T) {
	ctx := t.Context()
	p := open(t, "process")
	if _, err := search(ctx, p, "crash"); err == nil {
		t.Fatal("crashing call succeeded")
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		got, err := search(ctx, p, "back")
		if err == nil && got == "back" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("plugin did not come back: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if n := p.(*process.Plugin).Restarts(); n < 1 {
		t.Errorf("Restarts() = %d, want ≥ 1", n)
	}

	if err := p.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := search(ctx, p, "after close"); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("call after Close = %v, want Unavailable", err)
	}
}

func TestOpenRejectsMismatchedManifest(t *testing.T) {
	for _, rt := range []string{"wasm", "process"} {
		dir := pluginDir(t, rt)
		path := filepath.Join(dir, "manifest.json")
		data, _ := os.ReadFile(path)
		_ = os.WriteFile(path, []byte(strings.Replace(string(data), `"version":"0.1.0"`, `"version":"9.9.9"`, 1)), 0o644)
		_, err := host.Open(t.Context(), dir, host.Options{
			WASM:    wasm.Options{Logger: slog.New(slog.DiscardHandler)},
			Process: process.Options{Logger: slog.New(slog.DiscardHandler)},
		})
		if err == nil || !strings.Contains(err.Error(), "9.9.9") {
			t.Errorf("%s: Open with mismatched version = %v", rt, err)
		}
	}
	if _, err := host.Open(t.Context(), t.TempDir(), host.Options{}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Open without manifest = %v", err)
	}
}

package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mavioai/mavio/apps/server/internal/acquisition"
	"github.com/mavioai/mavio/apps/server/internal/activity"
	"github.com/mavioai/mavio/apps/server/internal/assistant"
	"github.com/mavioai/mavio/apps/server/internal/assistant/intent"
	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/backup"
	"github.com/mavioai/mavio/apps/server/internal/certs"
	"github.com/mavioai/mavio/apps/server/internal/cloud"
	"github.com/mavioai/mavio/apps/server/internal/dependencies"
	"github.com/mavioai/mavio/apps/server/internal/downloads"
	"github.com/mavioai/mavio/apps/server/internal/events"
	"github.com/mavioai/mavio/apps/server/internal/httpserver"
	"github.com/mavioai/mavio/apps/server/internal/identity"
	"github.com/mavioai/mavio/apps/server/internal/images"
	"github.com/mavioai/mavio/apps/server/internal/logs"
	"github.com/mavioai/mavio/apps/server/internal/network"
	"github.com/mavioai/mavio/apps/server/internal/photos"
	"github.com/mavioai/mavio/apps/server/internal/playback"
	"github.com/mavioai/mavio/apps/server/internal/plugins"
	"github.com/mavioai/mavio/apps/server/internal/procs"
	"github.com/mavioai/mavio/apps/server/internal/providers"
	"github.com/mavioai/mavio/apps/server/internal/proxies"
	"github.com/mavioai/mavio/apps/server/internal/relay"
	"github.com/mavioai/mavio/apps/server/internal/requests"
	"github.com/mavioai/mavio/apps/server/internal/rpc"
	"github.com/mavioai/mavio/apps/server/internal/settings"
	"github.com/mavioai/mavio/apps/server/internal/speech"
	"github.com/mavioai/mavio/apps/server/internal/subtitles"
	"github.com/mavioai/mavio/apps/server/internal/warming"
	"github.com/mavioai/mavio/libs/containers"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/library/storage"
	"github.com/mavioai/mavio/libs/media/borders"
	"github.com/mavioai/mavio/libs/media/disc"
	"github.com/mavioai/mavio/libs/media/keyframes"
	"github.com/mavioai/mavio/libs/media/probe"
	"github.com/mavioai/mavio/libs/media/thumbnails"
	"github.com/mavioai/mavio/libs/plugin/host/wasm"
	"github.com/mavioai/mavio/libs/plugin/manifest"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/libs/store"
)

// Config configures a server.
type Config struct {
	Version string
	// Database is "sqlite:<path>" or a PostgreSQL URL.
	Database string
	// IdentityKey is the file of the server's identity key, created when
	// missing; empty uses a key of the run only, whose sessions end with
	// it.
	IdentityKey string
	// FFmpeg and FFprobe are the binaries, names on PATH or paths; without
	// ffmpeg media plays directly only, without ffprobe libraries are not
	// scanned.
	FFmpeg, FFprobe string
	// Rclone is the rclone binary the server runs as an rcd for libraries
	// on rclone remotes; empty, or not found, serves no remotes.
	Rclone string
	// RcloneConfig is the rclone.conf file of that rcd.
	RcloneConfig string
	// RcloneURL is the address of an rcd the server reaches instead of
	// running one, and RcloneUser and RclonePass its credentials.
	RcloneURL, RcloneUser, RclonePass string
	// RcloneCacheSize is the disk space, in bytes, the files of libraries
	// on cloud storage are cached in, under CacheDir; zero caches none.
	RcloneCacheSize int64
	// TranscodeDir holds the segments of running transcodes.
	TranscodeDir string
	// CacheDir holds downloaded and resized images and compiled plugins.
	CacheDir string
	// PluginCacheDir holds the compiled WASM plugins, which other servers
	// may share; empty keeps them under CacheDir.
	PluginCacheDir string
	// PluginDir holds one folder per plugin; empty means no plugins.
	PluginDir string
	// PluginDev are the plugins under development, run in place from
	// their projects or folders and restarted when their files change
	// (plugins.Config.Dev).
	PluginDev []string
	// PluginSeedDir holds plugin folders installed into PluginDir once,
	// such as those a container image ships; empty seeds none.
	PluginSeedDir string
	// PluginCatalog is the URL of the catalog a new server lists among its
	// plugin catalogs, such as plugins.OfficialCatalog; empty lists none.
	PluginCatalog string
	// PluginDataDir holds the plugins' data folders; empty gives plugins
	// none.
	PluginDataDir string
	// ContainerEndpoint is the container engine plugins' container
	// dependencies run on; empty finds one (containers.Candidates).
	ContainerEndpoint string
	// ContainerPrefix starts the names of the containers, volumes and
	// network the server creates; empty is containers.DefaultPrefix.
	ContainerPrefix string
	// PluginFetch performs the WASM plugins' outbound HTTP requests, which
	// their manifests allowed; nil uses a client with a 30-second timeout.
	PluginFetch *http.Client
	// MetadataDir holds the artwork chosen for items of libraries that do
	// not save metadata next to their media, and items' subtitles when
	// the subtitle settings keep them there.
	MetadataDir string
	// BackupDir holds backups; empty makes none.
	BackupDir string
	// SpeechDir holds the speech of the assistant's answers kept with
	// their conversations; empty keeps none.
	SpeechDir string
	// Restore, when set, is a backup restored into the empty database
	// before the server starts.
	Restore string
	// DiscoveryAddr is the UDP address local discovery answers on, such
	// as ":7359"; empty answers none.
	DiscoveryAddr string
	// AdvertiseAddrs, when set, are the addresses clients on the network
	// reach the server at, published to mavio.dev and answered by local
	// discovery instead of the interfaces' own, as for a server in a
	// container, whose interfaces are its network's.
	AdvertiseAddrs []netip.Addr
	// HTTPSHost is the host HTTPS listens on; empty means every interface.
	HTTPSHost string
	// MavioDevURL is the base URL of mavio.dev's API.
	MavioDevURL string
	// CertificateDir holds the *.<ID>.s.mavio.fyi certificate a claimed
	// server obtains; empty obtains none.
	CertificateDir string
	// ACMEDirectories are the ACME CAs the certificate is obtained from,
	// in order; empty uses Let's Encrypt, then Google Trust Services.
	ACMEDirectories []string
	// ClaimToken is a claim code from mavio.dev/claim, which claims the
	// server when it starts unclaimed; empty claims nothing.
	ClaimToken string
	// OpenBrowser opens the setup in the default browser when the server
	// starts without a mode or unclaimed, on a desktop.
	OpenBrowser bool
	// Dev serves the development player at /dev/player.
	Dev bool
	// DevLibrary adds the Movies and Shows folders of the sample library
	// in this directory as libraries.
	DevLibrary string
	// Processes records the processes the server starts, and ends those
	// a server before left running; nil records none.
	Processes *procs.Registry
	Logger    *slog.Logger
}

// track records the processes what starts, with nil for none.
func (cfg Config) track(what string) func(pid int) (done func()) {
	if cfg.Processes == nil {
		return nil
	}
	return cfg.Processes.Track(what)
}

// Run serves on ln until ctx ends.
func Run(ctx context.Context, cfg Config, ln net.Listener) error {
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	// Administrators read the recent records through the API.
	ring := logs.NewRing(2000)
	log = slog.New(ring.Handler(log.Handler(), slog.LevelInfo))
	// What a server before left running goes before anything starts.
	if cfg.Processes != nil {
		cfg.Processes.Reap(ctx)
	}
	metadataDir, err := filepath.Abs(cfg.MetadataDir)
	if err != nil {
		return err
	}
	key := identity.Generate()
	if cfg.IdentityKey != "" {
		if key, err = identity.Load(cfg.IdentityKey); err != nil {
			return err
		}
	}
	raw, err := store.Open(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		if err := raw.Close(); err != nil {
			log.ErrorContext(ctx, "close database", "err", err)
		}
	}()
	if cfg.Restore != "" {
		if err := backup.Restore(ctx, cfg.Restore, raw, backup.Folders{
			Metadata: metadataDir, Plugins: cfg.PluginDir, PluginData: cfg.PluginDataDir,
		}); err != nil {
			return fmt.Errorf("restore %s: %w", cfg.Restore, err)
		}
		log.InfoContext(ctx, "restored backup", "backup", cfg.Restore)
	}
	// The activity log comes first: the hub and the plugins record and
	// publish events, which reach the plugins once they started.
	var started atomic.Pointer[plugins.Manager]
	activityLog := activity.New(activity.Config{
		Store: raw, Logger: log,
		Notifiers: func() []activity.Notifier {
			if m := started.Load(); m != nil {
				return m.Notifiers()
			}
			return nil
		},
		Events: func(a core.Activity) {
			if m := started.Load(); m != nil {
				m.Publish(a)
			}
		},
		Wants: func(eventType string) bool {
			m := started.Load()
			return m != nil && m.Wants(eventType)
		},
	})
	// What is written reaches the devices' event streams.
	hub := events.New(events.Config{
		Store: raw, Events: activityLog, Logger: log,
		// Plugins' devices are every user's.
		Shared: func(session core.ID) bool {
			m := started.Load()
			return m != nil && m.IsDevice(session)
		},
	})
	jobNotifier := library.NewJobNotifier()
	db := notifyStore(events.Observe(raw, hub), jobNotifier)
	if cfg.DevLibrary != "" {
		if err := addDevLibraries(ctx, log, db, cfg.DevLibrary); err != nil {
			return err
		}
	}
	set, err := settings.Open(ctx, db)
	if err != nil {
		return err
	}
	if err := seedCatalog(ctx, set, cfg.PluginCatalog); err != nil {
		return err
	}
	// Plugins start before the handler tree exists; their host API calls
	// wait for it, so they are given their configurations, which they may
	// read the host API for, once it is set.
	hostAPI := newLateHandler()
	if cfg.PluginDir != "" && cfg.PluginSeedDir != "" {
		if err := plugins.Seed(ctx, cfg.PluginSeedDir, cfg.PluginDir, log); err != nil {
			log.WarnContext(ctx, "seed plugins", "err", err)
		}
	}
	// The plugins' managed container dependencies run while the plugins
	// do; they stop after the plugins when the server stops.
	// The server's own HTTP requests, and its WASM plugins', go through
	// the proxies the settings choose; its process plugins and managed
	// containers go through the proxy gateway on its listener when their
	// proxy is one.
	proxyService := proxies.New(db.Proxies(), nil, log)
	names := containers.Names{Prefix: cfg.ContainerPrefix}
	gatewayAddr, gatewayPort := gatewayAddress(ln.Addr())
	users := &gatewayUsers{proxies: proxyService, settings: set, names: names, addr: gatewayAddr, port: gatewayPort, log: log, proxied: map[string]bool{}}
	users.gateway = proxies.NewGateway(proxyService, key.Derive("proxy-gateway"), users.choose, log)
	defer users.gateway.Close()
	deps := dependencies.New(dependencies.Config{
		Store: db.PluginContainers(), Jobs: db.Jobs(), Server: key.ID(), Names: names, Logger: log,
		Detect: func(ctx context.Context) (containers.Runtime, error) {
			return containers.Detect(ctx, containers.Options{Endpoint: cfg.ContainerEndpoint})
		},
		ProxyEnv: users.containerEnv,
		CheckProxy: func(ctx context.Context, id string) error {
			return checkProxy(ctx, proxyService, "the container", id)
		},
		ProxyChanged: func(container string) { users.gateway.Reset(container) },
	})
	users.deps = deps
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := deps.Close(closeCtx); err != nil {
			log.ErrorContext(ctx, "stop plugins' containers", "err", err)
		}
	}()
	pluginCache := cfg.PluginCacheDir
	if pluginCache == "" {
		pluginCache = filepath.Join(cfg.CacheDir, "plugins")
	}

	outbound := func(timeout time.Duration, pick func(p *core.OutboundProxies) string) *http.Client {
		return &http.Client{Timeout: timeout, Transport: proxyService.Through(func(*http.Request) string {
			p := set.Get().Network.Proxies
			return pick(&p)
		})}
	}
	if err := set.Register(ctx, func(ctx context.Context, s core.ServerSettings) error {
		return checkProxies(ctx, proxyService, s)
	}); err != nil {
		log.ErrorContext(ctx, "stored settings name proxies deleted since; change them", "err", err)
	}
	pluginFetch := cfg.PluginFetch
	if pluginFetch == nil {
		pluginFetch = &http.Client{Timeout: 30 * time.Second, Transport: proxyService.Through(func(r *http.Request) string {
			return rpc.PluginProxy(set.Get(), wasm.FetchingPlugin(r.Context()))
		})}
	}
	accountLink := &rpc.AccountLinkService{
		Store:    db,
		Sealer:   auth.NewCredentialSealer(key.Derive(auth.PluginAccountKeyPurpose)),
		Activity: activityLog,
		Logger:   log,
	}
	plugs, err := plugins.Open(ctx, plugins.Config{
		Dir: cfg.PluginDir, Dev: cfg.PluginDev, CacheDir: pluginCache, Store: db, Logger: log, HostAPI: hostAPI, ConfigureLater: true,
		Client:  outbound(5*time.Minute, func(p *core.OutboundProxies) string { return p.PluginCatalogs }),
		DataDir: cfg.PluginDataDir, DeviceID: identity.DeviceID(key.ID()), Fetch: pluginFetch, Activity: activityLog, DevicesChanged: hub.SharedSessionsChanged,
		Catalogs: func() []string { return set.Get().PluginCatalogs }, Containers: deps, Env: users.env, Track: cfg.track("plugin"),
		ResolveAccountCredentials: accountLink.ResolveCredentials,
		OnEventsDelivered: func(ctx context.Context, pluginID string, events []core.Activity) {
			if pluginID != "dev.mavio.music-listenbrainz" {
				return
			}
			var ids []core.ID
			for _, ev := range events {
				if ev.Type != "playback.completed" {
					continue
				}
				if rawID := ev.Attributes["play_event_id"]; rawID != "" {
					if id, err := core.ParseID(rawID); err == nil && !id.IsZero() {
						ids = append(ids, id)
					}
				}
			}
			if len(ids) > 0 {
				_ = db.PlayEvents().MarkScrobbled(ctx, ids...)
			}
		},
		Disabled: set.Get().DisabledPlugins,
		SaveDisabled: func(ctx context.Context, ids []string) error {
			_, err := set.Change(ctx, func(s *core.ServerSettings) error {
				s.DisabledPlugins = ids
				return nil
			})
			return err
		},
	})
	if err != nil {
		return err
	}
	accountLink.Plugins = func() []rpc.AccountLinkPlugin {
		raw := plugs.AccountLinkPlugins()
		out := make([]rpc.AccountLinkPlugin, len(raw))
		for i, p := range raw {
			out[i] = rpc.AccountLinkPlugin{ID: p.ID, Name: p.Name, Client: p.Client}
		}
		return out
	}
	accountLink.PluginLocales = func(id string) manifest.Locales {
		for _, p := range plugs.Plugins() {
			if p.Manifest.GetId() == id {
				return p.Locales
			}
		}
		return nil
	}
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				accountLink.RefreshExpiring(ctx)
			}
		}
	}()
	started.Store(plugs)
	deps.Bind(plugs)
	proxyService.Bind(plugs)
	users.plugs = plugs
	proxyService.SetUses(func(ctx context.Context, id string) ([]string, error) {
		return proxyUses(ctx, set.Get(), plugs, db.PluginContainers(), id)
	})
	proxyService.OnChange(func() {
		go users.proxiesChanged(ctx)
	})
	go func() {
		if err := deps.Reconcile(ctx); err != nil {
			log.WarnContext(ctx, "reconcile plugins' containers", "err", err)
		}
	}()
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := plugs.Close(closeCtx); err != nil {
			log.ErrorContext(ctx, "stop plugins", "err", err)
		}
	}()
	quietGate := storage.NewQuietGate(0)
	volumeLedger := storage.NewVolumeLedger()
	devices := &storage.Detector{}
	classifier := storage.NewClassifier(devices)
	growthPolicy := storage.NewGrowthPolicy()
	// Paths are classified by the libraries holding them, whose storage
	// classes decide what the server reads on its own.
	pathClasses := &storage.PathClasses{Classifier: classifier, Libraries: db.Libraries().List}
	keeper := &storage.Keeper{Devices: devices, Class: func(p string) core.StorageClass {
		return pathClasses.Class(context.WithoutCancel(ctx), p)
	}}
	warmer := warming.New(warming.Config{Store: db, Keeper: keeper, Online: hub.OnlineSessions, Logger: log})

	// Library paths are local folders, or folders of rclone remotes.
	rc, rcDown := startRclone(ctx, log, cfg, db.StorageJobs(), pathClasses.Class)
	defer rc.Close()
	storages := &library.Storages{}
	discResolver, err := disc.NewResolver(filepath.Join(metadataDir, "disc"))
	if err != nil {
		log.WarnContext(ctx, "disc image proxy unavailable; .iso files will not play", "err", err)
	} else {
		defer func() { _ = discResolver.Close() }()
		storages.DiscMedia = func(ctx context.Context, p string, open func(context.Context) (core.File, error)) (string, error) {
			u, _, err := discResolver.MediaURL(ctx, p, open)
			return u, err
		}
		storages.DiscOpen = func(ctx context.Context, p string, open func(context.Context) (core.File, error)) (core.File, error) {
			f, _, err := discResolver.OpenTitle(ctx, p, open)
			return f, err
		}
		storages.DiscTitles = func(p string) ([]library.DiscTitle, []library.DiscTitle) {
			l := discResolver.CachedLayout(p)
			if l == nil {
				return nil, nil
			}
			conv := func(in []disc.Title) []library.DiscTitle {
				out := make([]library.DiscTitle, len(in))
				for i, t := range in {
					out[i] = library.DiscTitle{ID: t.ID, Name: t.Name, Container: t.Container, Size: t.Size, Duration: t.Duration}
				}
				return out
			}
			return conv(l.Editions()), conv(l.Extras())
		}
	}
	// Cloud drives of rclone remotes that download magnet links themselves
	// are download clients built into the server.
	offline := &downloads.Offline{Jobs: db.StorageJobs(), Configs: db.PluginConfigs()}
	clients := plugs.DownloadClientProviders
	if rc != nil {
		storages.Remote = rc.Remotes.Open
		offline.Remotes = rc.Remotes
		clients = func() []downloads.Provider {
			return append(plugs.DownloadClientProviders(), downloads.Provider{ID: downloads.OfflineID, Client: offline})
		}
	}
	playbacks, ffmpegVersion := newPlaybacks(ctx, log, db, hub, activityLog, plugs, cfg, quietGate, keeper, pathClasses, storages, discResolver)
	if err := set.Register(ctx, func(_ context.Context, s core.ServerSettings) error {
		return playbacks.SetTranscoding(s.Transcoding)
	}); err != nil {
		log.ErrorContext(ctx, "stored transcoding settings do not apply; change them", "err", err)
	}
	imageServer := images.New(images.Config{
		Store: db, Dir: filepath.Join(cfg.CacheDir, "images"), MetadataDir: metadataDir, Storages: storages, Logger: log,
		Client: outbound(30*time.Second, func(p *core.OutboundProxies) string { return p.Images }),
	})
	lyrics := &library.Lyrics{Store: db, Source: plugs.LyricsProviders, Storages: storages, Logger: log}
	refresher := &library.Refresher{
		Storages: storages, Metadata: func() core.MetadataSettings { return set.Get().Metadata },
		Store: db, Source: plugs.MetadataProviders, Episodes: plugs.EpisodeListers, Images: plugs.ImageProviders, Local: plugs.LocalReaders, Savers: plugs.Savers,
		Processors: plugs.Processors, Generators: plugs.ImageGenerators, Lyrics: lyrics,
		MetadataDir: filepath.ToSlash(metadataDir), Fetch: imageServer.FetchImage, Logger: log,
	}
	var backups *backup.Manager
	if cfg.BackupDir != "" {
		backups = backup.New(backup.Config{
			Store: raw, Dir: cfg.BackupDir, Version: cfg.Version,
			Folders: backup.Folders{Metadata: metadataDir, Plugins: cfg.PluginDir, PluginData: cfg.PluginDataDir},
		})
	}
	port := 0
	if a, ok := ln.Addr().(*net.TCPAddr); ok {
		port = a.Port
	}
	serverID := key.ID()
	serverName := func() string {
		if name := set.Get().Network.ServerName; name != "" {
			return name
		}
		name, _ := os.Hostname()
		return name
	}
	// In mavio.dev mode the server is claimed at mavio.dev and keeps a
	// link to it, which waits while the server is unclaimed.
	mavioDevHTTP := outbound(30*time.Second, func(p *core.OutboundProxies) string { return p.MavioDev })
	mavioDev := cloud.NewClient(cfg.MavioDevURL, key, mavioDevHTTP)
	link := cloud.NewLink(db, mavioDev, log)
	link.Apply = (&cloud.Applier{Requests: func() core.RequestSettings { return set.Get().Requests }}).Apply
	assertions := cloud.NewVerifier(cfg.MavioDevURL, serverID, cloud.NewKeySet(cfg.MavioDevURL, mavioDevHTTP))
	// A claimed server obtains its s.mavio.fyi certificate.
	var certificates *certs.Manager
	if cfg.CertificateDir != "" {
		certificates = certs.NewManager(cfg.CertificateDir, certs.Name(serverID), mavioDev, func(ctx context.Context) (bool, error) {
			s, err := db.Settings().Accounts(ctx)
			return s.Claimed(), err
		}, log)
		if len(cfg.ACMEDirectories) > 0 {
			certificates.CAs = cfg.ACMEDirectories
		}
		certificates.HTTPClient = outbound(time.Minute, func(p *core.OutboundProxies) string { return p.ACME })
	}
	// With its certificate, a claimed server is reachable through the
	// relay unless its settings turn that off.
	var relays *relay.Client
	if certificates != nil {
		relays = relay.NewClient(key, mavioDev, func(ctx context.Context) (bool, error) {
			s, err := db.Settings().Accounts(ctx)
			return s.Claimed() && set.Get().Network.Relay && certificates.Ready(), err
		}, log)
	}
	claimed := func() {
		link.Wake()
		if certificates != nil {
			certificates.Wake()
			relays.Wake()
		}
	}
	claimer := &cloud.Claimer{Store: db, Client: mavioDev, Name: serverName, Version: cfg.Version, Activity: activityLog, Claimed: claimed}
	acq := newAcquisition(log, db, set, plugs, clients, refresher, cfg.FFprobe, quietGate, volumeLedger, devices, discResolver)
	if rc != nil {
		acq.RemoteHosts = rc.Hosts
	}
	acq.ContainerFolders = deps.Folders
	reqs := &requests.Service{
		Store: db, Acquisition: acq, Settings: func() core.RequestSettings { return set.Get().Requests },
		Metadata: plugs.MetadataProviders, Episodes: plugs.EpisodeListers, Discovery: plugs.DiscoveryProviders,
		RatingsProviders: plugs.RatingsProviders,
		Activity:         activityLog, Events: hub.Notify, Logger: log,
		MetadataSettings: func() core.MetadataSettings { return set.Get().Metadata },
		DropBlocklistedTags: func(ctx context.Context, tags []string) error {
			_, err := set.Change(ctx, func(s *core.ServerSettings) error {
				s.Requests.BlocklistedTags = slices.DeleteFunc(s.Requests.BlocklistedTags, func(t string) bool { return slices.Contains(tags, t) })
				return nil
			})
			return err
		},
	}
	subFiles := &library.Subtitles{Store: db, Storages: storages, Folder: subtitleFolder(set, metadataDir)}
	subs := &subtitles.Runtime{
		Store: db, Settings: func() core.SubtitleSettings { return set.Get().Subtitles }, Providers: plugs.SubtitlePlugins,
		Translators: plugs.SubtitleTranslators,
		AI: func() (pluginv1connect.AiGatewayServiceClient, bool) {
			_, c, ok := plugs.AIGateway()
			return c, ok
		},
		AdultModel: func() string { return set.Get().AI.AdultModel },
		Subtitles:  subFiles, Storages: storages, Class: pathClasses.Class, FFmpeg: ffmpegPath(cfg.FFmpeg),
		Extracted: playbacks.ExtractedSubtitle, Activity: activityLog, Logger: log,
		WorkDir: transcriptionDir(cfg.CacheDir),
		Transcribers: func(ctx context.Context) []speech.Transcriber {
			return speech.Transcribers(ctx, plugs.Transcribers(), log)
		},
	}
	// Imports complete the requests of what they import; their scans
	// search for its subtitles once the files are probed.
	acq.Imported = reqs.Imported
	// The network settings decide the base URL, HTTPS and discovery.
	https := &network.HTTPS{Host: cfg.HTTPSHost, Logger: log}
	// mavio.dev gives the accounts that reach the server where it is.
	link.Connections = func() []string {
		addrs := cfg.AdvertiseAddrs
		if len(addrs) == 0 {
			addrs = localAddresses()
		}
		return connections(serverID, addrs, port, https.Port(), certificates != nil && certificates.Ready(), set.Get().Network.BaseURL)
	}
	// The assistant understands what it can without a model on its
	// grammar; a server built without it leaves everything to a model.
	grammar, err := intent.Load(ctx)
	switch {
	case errors.Is(err, intent.ErrMissing):
		log.WarnContext(ctx, "the assistant's grammar is missing; build intent:wasm", "err", err)
	case err != nil:
		return fmt.Errorf("load the assistant's grammar: %w", err)
	default:
		defer func() { _ = grammar.Close(context.WithoutCancel(ctx)) }()
	}
	helper := assistant.New(assistant.Config{
		Users:    db.Users(),
		Settings: func() core.AssistantSettings { return set.Get().Assistant },
		AI:       func() core.AISettings { return set.Get().AI },
		Change: func(ctx context.Context, a core.AssistantSettings) (core.AssistantSettings, error) {
			s, err := set.Change(ctx, func(s *core.ServerSettings) error {
				s.Assistant = a
				return nil
			})
			return s.Assistant, err
		},
		Grammar: grammar, Agents: plugs.AgentSessions,
		VoiceSessions: func() (assistant.VoicePlugin, bool) {
			id, pl, ok := plugs.VoiceSessions()
			if !ok {
				return assistant.VoicePlugin{}, false
			}
			return assistant.VoicePlugin{ID: id, Client: pl.VoiceSessions(), Dial: pl.Dial, Authorize: pl.Authorize}, true
		},
		ServerName: serverName, SpeechDir: cfg.SpeechDir, FFmpeg: ffmpegPath(cfg.FFmpeg), Activity: activityLog, Logger: log,
	})
	defer func() { _ = helper.Close() }()
	musicPlugins := func() []rpc.MusicDiscoverPlugin {
		raw := plugs.MusicPlugins()
		out := make([]rpc.MusicDiscoverPlugin, len(raw))
		for i, p := range raw {
			out[i] = rpc.MusicDiscoverPlugin{
				ID:           p.ID,
				Name:         p.Name,
				Discovery:    p.Discovery,
				MediaSources: p.MediaSources,
				Lyrics:       p.Lyrics,
				Platform:     p.Platform,
			}
		}
		return out
	}
	musicDiscover := rpc.NewMusicDiscoverService(musicPlugins, db)
	musicDiscover.SetStorages(storages)
	musicDiscover.SetFFmpegPath(ffmpegPath(cfg.FFmpeg))
	musicDiscover.SetJobNotifier(func() { jobNotifier.Wake(rpc.JobMusicArchive) })
	musicDiscover.SetProbeNotifier(func() { jobNotifier.Wake(library.JobProbe) })
	musicDiscover.SetProxyTransport(
		func(ctx context.Context, pluginID string) bool {
			return !proxyService.Direct(ctx, rpc.PluginProxy(set.Get(), pluginID))
		},
		proxyService.Through(func(r *http.Request) string {
			return rpc.PluginProxy(set.Get(), rpc.StreamPluginFromRequest(r))
		}),
	)
	if cfg.CacheDir != "" {
		musicDiscover.SetCacheDir(filepath.Join(cfg.CacheDir, "music"), 2<<30)
	}
	defer musicDiscover.Close()
	musicFlows := rpc.NewFlowService(db)
	musicFlows.SetDiscover(musicDiscover)
	musicFlows.SetStorages(storages)
	musicStats := rpc.NewMusicStatsService(db)
	musicStats.SetActivity(activityLog)
	photosSvc := photos.New(photos.Options{
		Store:      db,
		Storages:   storages,
		QuietGate:  quietGate,
		CacheDir:   cfg.CacheDir,
		UploadDir:  filepath.Join(cfg.CacheDir, "photos-uploads"),
		FFmpegPath: ffmpegPath(cfg.FFmpeg),
		GeodataDir: filepath.Join(cfg.MetadataDir, "geodata"),
		Vision:     plugs.VisionProvider,
	})
	h, err := httpserver.Handler(httpserver.Options{
		Assistant: helper, AccountLink: accountLink,
		MusicPlugins:  musicPlugins,
		MusicDiscover: musicDiscover,
		MusicFlows:    musicFlows,
		MusicStats:    musicStats,
		Photos:        photosSvc,
		Version:       cfg.Version, Store: db, Identity: key, Hub: hub, Database: raw.Dialect(), FFmpegVersion: ffmpegVersion, Playbacks: playbacks,
		Images: imageServer, Plugins: plugs, JAVAvailable: plugs.JAVAvailable, Devices: plugs, Containers: deps, Proxies: proxyService, PluginProxyChanged: users.pluginChanged, Refresher: refresher, Storage: classifier, Storages: storages, Remotes: rc.Service(offline, rcDown),
		Subtitles: subFiles, SubtitleRuntime: subs,
		Lyrics:   lyrics,
		Intros:   &library.Intros{Store: db, Source: plugs.IntroProviders, Logger: log},
		Settings: set, Accelerations: playbacks.Accelerations, Logs: ring, Activity: activityLog, Backups: backups,
		ServerInfo: func() rpc.ServerInfo {
			n := set.Get().Network
			return rpc.ServerInfo{ID: serverID, Name: serverName(), Version: cfg.Version, BaseURL: n.BaseURL, HTTPPort: port, HTTPSPort: https.Port()}
		},
		SignIn: claimer, Assertions: assertions, MavioDevURL: cfg.MavioDevURL,
		Authenticate: plugs.Authenticate, ResetPlugin: func() string { return set.Get().PasswordResetPlugin }, StartReset: plugs.StartPasswordReset, PluginRoutes: plugs.Routes, Wake: warmer.Wake, ExternalIDKinds: plugs.ExternalIDKinds, Indexers: plugs.IndexerProviders,
		Downloads: clients, Acquisition: acq, Requests: reqs, Dev: cfg.Dev,
	})
	if err != nil {
		return err
	}
	hostAPI.set(h)
	plugs.ConfigureStarted(ctx)

	prefix := network.NewPrefix(h)
	https.Handler = prefix
	if certificates != nil {
		https.Managed = certificates
		// The first certificate starts HTTPS; later ones are served as
		// they come.
		certificates.Changed = func() {
			if err := https.Apply(ctx, set.Get().Network); err != nil {
				log.ErrorContext(ctx, "serve HTTPS with the s.mavio.fyi certificate", "err", err)
			}
			relays.Wake()
		}
	}
	discovery := &network.Discovery{Addr: cfg.DiscoveryAddr, Port: port, Advertise: cfg.AdvertiseAddrs, Logger: log, Reply: func() network.DiscoveryReply {
		return network.DiscoveryReply{ID: serverID, Name: serverName(), Version: cfg.Version}
	}}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = https.Close(closeCtx)
		_ = discovery.Close()
	}()
	if err := set.Register(ctx, func(ctx context.Context, s core.ServerSettings) error {
		if err := https.Apply(ctx, s.Network); err != nil {
			return err
		}
		prefix.Set(s.Network.BaseURL)
		if relays != nil {
			relays.Wake()
		}
		return discovery.Apply(ctx, s.Network)
	}); err != nil {
		log.ErrorContext(ctx, "stored network settings do not apply; change them", "err", err)
	}

	log.InfoContext(ctx, "starting mavio", "version", cfg.Version, "addr", ln.Addr().String())
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if err := proxyService.Run(ctx); !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	})
	g.Go(func() error { return playbacks.Run(ctx) })
	g.Go(func() error {
		if err := warmer.Run(ctx); !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	})
	g.Go(func() error { return httpserver.Serve(ctx, ln, users.gateway.Wrap(prefix)) })
	g.Go(func() error {
		link.Run(ctx)
		return nil
	})
	g.Go(func() error {
		helper.Run(ctx)
		return nil
	})
	if certificates != nil {
		g.Go(func() error {
			certificates.Run(ctx)
			return nil
		})
		g.Go(func() error {
			relays.Run(ctx)
			return nil
		})
		// Relayed connections carry TLS for the s.mavio.fyi certificate.
		g.Go(func() error {
			cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: certificates.Certificate, NextProtos: []string{"http/1.1"}}
			return httpserver.Serve(ctx, tls.NewListener(relays.Listener(), cfg), prefix)
		})
	}
	if cfg.ClaimToken != "" {
		g.Go(func() error {
			claimOnStart(ctx, log, db, claimer, cfg.ClaimToken)
			return nil
		})
	} else if cfg.OpenBrowser {
		openSetup(ctx, log, db, port)
	}
	g.Go(func() error {
		if err := activityLog.Run(ctx); !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	})
	// Plugin tasks have a worker of their own, so that they neither wait
	// for library jobs nor need ffprobe.
	hostname, _ := os.Hostname()
	runWorker := func(w *library.Worker) {
		g.Go(func() error {
			if err := w.Run(ctx); !errors.Is(err, context.Canceled) {
				return err
			}
			return nil
		})
	}
	runWorker(&library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:plugins", hostname, os.Getpid()),
		Notifier: jobNotifier, Handlers: map[string]library.Handler{plugins.JobTask: plugs.RunTask}, Logger: log,
	})
	// Image pulls have one too, as they take minutes.
	runWorker(&library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:pulls", hostname, os.Getpid()),
		Notifier: jobNotifier, Handlers: map[string]library.Handler{dependencies.JobPull: deps.RunPull}, Logger: log,
	})
	// Acquisition is split into two workers: fast download-queue imports and
	// request availability run independently from slower indexer searches,
	// RSS syncs and import lists.
	acqImportHandlers := acq.ImportHandlers()
	maps.Copy(acqImportHandlers, reqs.AvailabilityHandlers())
	acqSearchHandlers := acq.SearchHandlers()
	maps.Copy(acqSearchHandlers, reqs.MaintenanceHandlers())
	// Subtitles are split into fast search/translation/proofread (2 slots)
	// and heavy local audio transcription (1 slot).
	// The recurring jobs are scheduled now and whenever the settings
	// change, as when RSS sync is turned on.
	if err := set.Register(ctx, func(ctx context.Context, s core.ServerSettings) error {
		if err := acq.Schedule(ctx, s.Acquisition); err != nil {
			return err
		}
		return subs.Schedule(ctx, s.Subtitles)
	}); err != nil {
		log.ErrorContext(ctx, "schedule acquisition jobs", "err", err)
	}
	if err := reqs.Schedule(ctx); err != nil {
		log.ErrorContext(ctx, "schedule request availability job", "err", err)
	}
	if err := subs.QueueSplitBilingual(ctx); err != nil {
		log.ErrorContext(ctx, "queue splitting bilingual translations", "err", err)
	}
	if err := acq.AddDefaultProfiles(ctx); err != nil {
		log.ErrorContext(ctx, "add default quality profiles", "err", err)
	}
	runWorker(&library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:acq-import", hostname, os.Getpid()),
		Notifier: jobNotifier, Handlers: acqImportHandlers, Logger: log,
	})
	runWorker(&library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:acq-search", hostname, os.Getpid()),
		Notifier: jobNotifier, Handlers: acqSearchHandlers, Logger: log,
	})
	runWorker(&library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:sub-fast", hostname, os.Getpid()),
		Concurrency: 2, Notifier: jobNotifier, Handlers: subs.FastHandlers(), Logger: log,
	})
	runWorker(&library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:sub-transcribe", hostname, os.Getpid()),
		Notifier: jobNotifier, Handlers: subs.TranscribeHandlers(), Logger: log,
	})
	runWorker(&library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:music-archive", hostname, os.Getpid()),
		Concurrency: 2, Notifier: jobNotifier,
		Handlers: map[string]library.Handler{
			rpc.JobMusicArchive: func(ctx context.Context, job core.Job) ([]core.Job, error) {
				return nil, musicDiscover.RunArchiveJob(ctx, job)
			},
		},
		Logger: log,
	})
	g.Go(func() error {
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				if n := musicFlows.RotateDueFlows(ctx); n > 0 {
					log.InfoContext(ctx, "rotated due music flows", "count", n)
				}
				if n := musicStats.RetryUnscrobbled(ctx); n > 0 {
					log.InfoContext(ctx, "retried unscrobbled music plays", "count", n)
				}
			}
		}
	})
	g.Go(func() error {
		// Hydrate Vision vector index shortly after startup when plugins are ready.
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(10 * time.Second):
			if n, err := photosSvc.SyncVisionIndex(ctx); err == nil && n > 0 {
				log.InfoContext(ctx, "hydrated photo vision index", "vectors", n)
			}
		}
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				if users, err := db.Users().List(ctx); err == nil {
					for _, u := range users {
						if u.Disabled {
							continue
						}
						if n, merr := photosSvc.GenerateMemories(ctx, u.ID, time.Now().UTC()); merr == nil && n > 0 {
							log.InfoContext(ctx, "generated photo memories", "user", u.Name, "count", n)
						}
						if n, derr := photosSvc.ScanDuplicates(ctx, u.ID); derr == nil && n > 0 {
							log.InfoContext(ctx, "scanned photo duplicates", "user", u.Name, "groups", n)
						}
						if n, ferr := photosSvc.RunFaceClustering(ctx, u.ID); ferr == nil && n > 0 {
							log.InfoContext(ctx, "clustered photo faces", "user", u.Name, "assigned", n)
						}
					}
				}
				cutoff := time.Now().UTC().AddDate(0, 0, -30)
				if purged, err := photosSvc.PurgeExpiredTrash(ctx, cutoff); err == nil && purged > 0 {
					log.InfoContext(ctx, "purged expired trashed photos", "count", purged)
				}
				if stale := photosSvc.CleanupStaleUploads(6 * time.Hour); stale > 0 {
					log.InfoContext(ctx, "cleaned stale photo uploads", "count", stale)
				}
				_ = db.PhotoSync().PurgeTombstonesBefore(ctx, time.Now().UTC().AddDate(0, 0, -90))
			}
		}
	})
	if ingestWorker, mediaWorker, scanner := newLibraryWorkers(ctx, log, db, jobNotifier, cfg.FFprobe, cfg.FFmpeg, imageServer, refresher, plugs.SegmentProviders, plugs.Resolvers, quietGate, volumeLedger, devices, growthPolicy, subs.Probed, func(ctx context.Context, lib core.Library) {
		if lib.Kind == core.LibraryPhotos || lib.Kind == core.LibraryHomeVideos {
			if n, err := photosSvc.SyncScannedLibrary(ctx, lib); err != nil {
				log.WarnContext(ctx, "sync scanned photo library", "library", lib.Name, "err", err)
			} else if n > 0 {
				log.InfoContext(ctx, "ingested scanned photo assets", "library", lib.Name, "count", n)
			}
		}
	}, plugs.JAVAvailable, discResolver); ingestWorker != nil {
		// Seasons and episodes scans find in wanted series are monitored
		// as the series says, and episodes whose files go missing are
		// unmonitored when the settings say to.
		scanner.NewSeasonMonitored, scanner.OnMissing = acq.NewSeasonMonitored, acq.UnmonitorMissing
		scanner.SubtitleFolder = subtitleFolder(set, metadataDir)
		// Subtitle files a scan finds or loses change what is wanted.
		scanner.OnSidecars = subs.Sidecars
		// Administrators follow how far scans have come.
		scanner.OnFolders = hub.ScanFolders
		runWorker(ingestWorker)
		runWorker(mediaWorker)
		g.Go(func() error {
			if err := scanner.RunDeferred(ctx, 0); !errors.Is(err, context.Canceled) {
				return err
			}
			return nil
		})
	}
	return g.Wait()
}

// claimOnStart claims an unclaimed server with the claim code of its
// configuration, logging failures, as nobody waits for the answer.
func claimOnStart(ctx context.Context, log *slog.Logger, db core.Store, claimer *cloud.Claimer, code string) {
	settings, err := db.Settings().Accounts(ctx)
	if err != nil {
		log.ErrorContext(ctx, "read the account settings", "err", err)
		return
	}
	if !cloud.Claimable(settings) {
		return
	}
	if _, err := claimer.Claim(ctx, code); err != nil {
		log.ErrorContext(ctx, "claim the server with claim-token", "err", err)
	}
}

// openSetup opens the web UI's setup in the default browser of a desktop
// when the server needs setting up, as a new server does.
func openSetup(ctx context.Context, log *slog.Logger, db core.Store, port int) {
	settings, err := db.Settings().Accounts(ctx)
	if err != nil || !cloud.Claimable(settings) || port == 0 {
		return
	}
	url := fmt.Sprintf("http://localhost:%d/setup", port)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", url)
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", url)
	default:
		// Only a graphical session has a browser to open.
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return
		}
		cmd = exec.CommandContext(ctx, "xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.DebugContext(ctx, "open the setup in a browser", "err", err)
		return
	}
	log.InfoContext(ctx, "opened the setup in the browser", "url", url)
	go func() { _ = cmd.Wait() }()
}

// addDevLibraries adds the Movies and Shows folders of dir as libraries,
// unless libraries already hold them; the startup scan then scans them.
func addDevLibraries(ctx context.Context, log *slog.Logger, db core.Store, dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	for _, l := range []struct {
		name, folder string
		kind         core.LibraryKind
	}{{"Dev Movies", "Movies", core.LibraryMovies}, {"Dev Shows", "Shows", core.LibraryShows}} {
		path := filepath.Join(dir, l.folder)
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			return fmt.Errorf("dev library: %s is not a folder; generate it with pnpm nx run fixtures:dev-library", path)
		}
		lib := core.Library{Name: l.name, Kind: l.kind, Paths: []string{path}}
		switch err := db.Libraries().Create(ctx, &lib); {
		case errors.Is(err, core.ErrConflict):
		case err != nil:
			return fmt.Errorf("dev library %s: %w", l.name, err)
		default:
			log.InfoContext(ctx, "added dev library", "library", l.name, "path", path)
		}
	}
	return nil
}

// newAcquisition returns the movie and series acquisition runtime: the
// settings' acquisition settings, the plugins' indexers, download clients
// and scene mapping providers, and ffprobe to verify imports with when
// there is one.
func newAcquisition(log *slog.Logger, db core.Store, set *settings.Manager, plugs *plugins.Manager, clients func() []downloads.Provider, refresher *library.Refresher, ffprobe string,
	quietGate *storage.QuietGate, volumeLedger *storage.VolumeLedger, devices *storage.Detector, discResolver *disc.Resolver,
) *acquisition.Runtime {
	rt := &acquisition.Runtime{
		Store: db, Settings: func() core.AcquisitionSettings { return set.Get().Acquisition },
		Indexers: plugs.IndexerProviders, Clients: clients, Identifier: refresher, Storages: refresher.Storages,
		ListProviders: plugs.ListProviders, MetadataProviders: plugs.TitleMetadataProviders,
		VolumeLedger: volumeLedger, QuietGate: quietGate, Devices: devices, Logger: log,
		SceneProviders: func() []acquisition.SceneProvider {
			var out []acquisition.SceneProvider
			for _, p := range plugs.SceneMappingProviders() {
				out = append(out, acquisition.SceneProvider{ID: p.ID, Client: p.Client})
			}
			return out
		},
	}
	// Seasons and episodes refreshes add to wanted series are monitored as
	// the series says.
	refresher.NewSeasonMonitored = rt.NewSeasonMonitored
	if path, err := exec.LookPath(ffprobe); err == nil {
		rt.Prober = providers.FFprobe{Prober: &probe.Prober{FFprobe: path}, Disc: discResolver}
	}
	return rt
}

// newLibraryWorkers returns two isolated workers — ingest (scans, probes,
// refreshes, localization) and media (trickplay, loudness, keyframes, borders,
// placeholders, segments, extras, cleanup) — and the scanner, or nil when
// ffprobe is unavailable.
func newLibraryWorkers(ctx context.Context, log *slog.Logger, db core.Store, notifier *library.JobNotifier, ffprobe, ffmpeg string, analyzer library.ImageAnalyzer,
	refresher *library.Refresher, segments func() []library.SegmentProvider, resolvers func() []library.FolderResolver,
	quietGate *storage.QuietGate, volumeLedger *storage.VolumeLedger, devices *storage.Detector,
	growthPolicy *storage.GrowthPolicy, probed func(ctx context.Context, lib core.Library, it core.Item),
	onScanned func(ctx context.Context, lib core.Library),
	javAvailable func() bool, discResolver *disc.Resolver,
) (*library.Worker, *library.Worker, *library.Scanner) {
	path, err := exec.LookPath(ffprobe)
	if err != nil {
		log.ErrorContext(ctx, "ffprobe unavailable; libraries are not scanned", "ffprobe", ffprobe, "err", err)
		return nil, nil, nil
	}
	jobs := &library.Jobs{
		Store: db, Storages: refresher.Storages, Probed: probed, OnScanned: onScanned,
		// JAV libraries wait for a plugin providing their metadata.
		Paused: func(lib *core.Library) bool { return lib.Kind == core.LibraryJAV && !javAvailable() },
		Scanner: &library.Scanner{
			Store: db, Resolver: library.NewResolver(), Logger: log, Storages: refresher.Storages,
			Resolvers:    resolvers,
			QuietGate:    quietGate,
			VolumeLedger: volumeLedger,
			Devices:      devices,
			Classifier:   storage.NewClassifier(devices),
			GrowthPolicy: growthPolicy,
		},
		Prober:    providers.FFprobe{Prober: &probe.Prober{FFprobe: path}, Disc: discResolver},
		Keyframes: providers.Keyframes{Extractor: &keyframes.Extractor{FFprobe: path}},
		Refresher: refresher,
		Borders:   bordersOf(ffmpeg),
		Segments:  segments, MetadataDir: refresher.MetadataDir,
		Fails:  library.NewFailNotes(24*time.Hour, 4096),
		Images: analyzer,
		Logger: log,
	}
	if ffmpeg, err := exec.LookPath(ffmpeg); err == nil {
		maker := &thumbnails.Maker{FFmpeg: ffmpeg}
		jobs.Thumbnails = providers.Thumbnails{Maker: maker, Options: thumbnails.DefaultOptions()}
		jobs.Loudness = providers.Loudness{Maker: maker}
		jobs.AudioAnalyzer = providers.AudioAnalyzer{FFmpeg: ffmpeg}
	}
	if err := jobs.Schedule(ctx); err != nil {
		log.ErrorContext(ctx, "schedule library scans", "err", err)
	}
	if err := jobs.ScheduleHousekeeping(ctx); err != nil {
		log.ErrorContext(ctx, "schedule housekeeping", "err", err)
	}
	host, _ := os.Hostname()
	ingest := &library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:library-ingest", host, os.Getpid()),
		Concurrency: 2, Notifier: notifier, Handlers: jobs.IngestHandlers(), Logger: log,
	}
	media := &library.Worker{
		Queue: db.Jobs(), Owner: fmt.Sprintf("%s:%d:library-media", host, os.Getpid()),
		Notifier: notifier, Handlers: jobs.MediaHandlers(), Logger: log,
	}
	return ingest, media, jobs.Scanner
}

// newPlaybacks sets up playback with the configured ffmpeg, or for direct
// play only without one. It returns the ffmpeg version, empty without
// ffmpeg.
func newPlaybacks(ctx context.Context, log *slog.Logger, db core.Store, hub *events.Hub, activityLog *activity.Log, plugs *plugins.Manager, cfg Config, quietGate *storage.QuietGate, keeper *storage.Keeper, classes *storage.PathClasses, storages *library.Storages, discResolver *disc.Resolver) (*playback.Manager, string) {
	pc := playback.Config{
		Store: db, Dir: cfg.TranscodeDir, OnChange: hub.SessionsChanged, Record: activityLog.Record, Device: plugs.IsDevice,
		QuietGate: quietGate, Keeper: keeper, Class: classes.Class, Storages: storages, Disc: discResolver, Track: cfg.track("ffmpeg"), Logger: log,
	}
	if dir, err := filepath.Abs(cfg.MetadataDir); err == nil && cfg.MetadataDir != "" {
		pc.MetadataDir = dir
	}
	if path, err := exec.LookPath(cfg.FFprobe); err == nil {
		remote := &library.RemoteSources{
			Source: plugs.MediaSourceProviders, Prober: providers.FFprobe{Prober: &probe.Prober{FFprobe: path}, Disc: discResolver}, Logger: log,
		}
		pc.RemoteSources = remote.For
	}
	v, err := pc.UseFFmpeg(ctx, cfg.FFmpeg, cfg.FFprobe)
	if err != nil {
		log.WarnContext(ctx, "ffmpeg unavailable; media plays directly only", "ffmpeg", cfg.FFmpeg, "err", err)
	} else {
		log.InfoContext(ctx, "ffmpeg found", "version", v)
	}
	return playback.NewManager(pc), v
}

// ffmpegPath returns the path of ffmpeg, "" when it is not found.
func ffmpegPath(ffmpeg string) string {
	if ffmpeg == "" {
		return ""
	}
	p, err := exec.LookPath(ffmpeg)
	if err != nil {
		return ""
	}
	return p
}

// bordersOf returns the black border detector using ffmpeg, nil without
// ffmpeg.
func bordersOf(ffmpeg string) library.BorderDetector {
	path, err := exec.LookPath(ffmpeg)
	if ffmpeg == "" || err != nil {
		return nil
	}
	return providers.Borders{Detector: &borders.Detector{FFmpeg: path}}
}

// lateHandler serves a handler set after it is created; requests wait for
// it.
type lateHandler struct {
	ready chan struct{}
	h     http.Handler
}

func newLateHandler() *lateHandler { return &lateHandler{ready: make(chan struct{})} }

func (l *lateHandler) set(h http.Handler) {
	l.h = h
	close(l.ready)
}

func (l *lateHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	select {
	case <-l.ready:
		l.h.ServeHTTP(w, r)
	case <-r.Context().Done():
		http.Error(w, "server starting", http.StatusServiceUnavailable)
	}
}

// subtitleFolder gives where the settings save subtitle files.
func subtitleFolder(set *settings.Manager, metadataDir string) func() library.SubtitleFolder {
	return func() library.SubtitleFolder {
		s := set.Get().Subtitles
		return library.SubtitleFolder{Kind: s.Folder, Relative: s.CustomFolder, MetadataDir: metadataDir}
	}
}

// seedCatalog gives a new server, whose settings were never stored, the
// catalog of its configuration.
func seedCatalog(ctx context.Context, set *settings.Manager, catalog string) error {
	if !set.Get().UpdatedAt.IsZero() || catalog == "" {
		return nil
	}
	_, err := set.Change(ctx, func(s *core.ServerSettings) error {
		s.PluginCatalogs = []string{catalog}
		return nil
	})
	return err
}

// transcriptionDir is the folder transcriptions asked for by hand keep
// their work in, under the cache folder; "" without one.
func transcriptionDir(cacheDir string) string {
	if cacheDir == "" {
		return ""
	}
	return filepath.Join(cacheDir, "transcriptions")
}

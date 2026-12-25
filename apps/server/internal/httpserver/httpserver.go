// Package httpserver assembles the HTTP handler tree and runs the server.
package httpserver

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"connectrpc.com/grpcreflect"

	"github.com/mavioai/mavio/apps/server/internal/acquisition"
	"github.com/mavioai/mavio/apps/server/internal/activity"
	"github.com/mavioai/mavio/apps/server/internal/apidocs"
	"github.com/mavioai/mavio/apps/server/internal/assistant"
	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/backup"
	"github.com/mavioai/mavio/apps/server/internal/cloud"
	"github.com/mavioai/mavio/apps/server/internal/devplayer"
	"github.com/mavioai/mavio/apps/server/internal/downloads"
	"github.com/mavioai/mavio/apps/server/internal/events"
	"github.com/mavioai/mavio/apps/server/internal/hub"
	"github.com/mavioai/mavio/apps/server/internal/identity"
	"github.com/mavioai/mavio/apps/server/internal/images"
	"github.com/mavioai/mavio/apps/server/internal/load"
	"github.com/mavioai/mavio/apps/server/internal/logs"
	"github.com/mavioai/mavio/apps/server/internal/playback"
	"github.com/mavioai/mavio/apps/server/internal/plugins"
	"github.com/mavioai/mavio/apps/server/internal/proxies"
	"github.com/mavioai/mavio/apps/server/internal/releases"
	"github.com/mavioai/mavio/apps/server/internal/requests"
	"github.com/mavioai/mavio/apps/server/internal/rpc"
	"github.com/mavioai/mavio/apps/server/internal/settings"
	"github.com/mavioai/mavio/apps/server/internal/subtitles"
	"github.com/mavioai/mavio/apps/server/internal/webui"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/library/storage"
	"github.com/mavioai/mavio/libs/metadata"
	"github.com/mavioai/mavio/libs/plugin/manifest"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/assistant/v1/assistantv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/auth/v1/authv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/hub/v1/hubv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1/javv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1/playbackv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1/sessionv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/storage/v1/storagev1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1/systemv1connect"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1/userv1connect"
)

// Options configures the handler tree.
type Options struct {
	Version string
	// Store is observed by Hub (events.Observe).
	Store core.Store
	// Hub keeps the devices' event streams.
	Hub *events.Hub
	// Identity is the server's identity key, from which the keys of access
	// tokens and media URLs derive; nil uses a key of the run only.
	Identity *identity.Key
	// Database is "sqlite" or "postgres".
	Database string
	// FFmpegVersion is the version of the ffmpeg in use, if any.
	FFmpegVersion string
	// Playbacks runs playbacks; their media is served under /media/.
	Playbacks *playback.Manager
	// Images serves artwork under /images/.
	Images *images.Server
	// Plugins runs the server's plugins; nil means none.
	Plugins rpc.PluginManager
	// JAVAvailable reports whether a plugin provides JAV metadata, without
	// which adult content is hidden from every user; nil reports none.
	JAVAvailable func() bool
	// Devices keeps the plugins' remote devices; nil means none.
	Devices rpc.DeviceController
	// Containers keeps the plugins' container dependencies; nil means none.
	Containers rpc.ContainerDependencies
	// Proxies keeps the server's proxies; nil keeps none.
	Proxies *proxies.Service
	// PluginProxyChanged is told of a plugin whose proxy changed; nil
	// tells nobody.
	PluginProxyChanged func(ctx context.Context, pluginID string)
	// Storage classifies the paths of libraries; nil classifies with a
	// device detector of its own.
	Storage *storage.Classifier
	// Storages opens the storage of library paths; nil opens local
	// folders only.
	Storages *library.Storages
	// Remotes configures rclone's remotes; nil reaches no rclone.
	Remotes *rpc.StorageService
	// ServerInfo names the server to clients and tells plugins how it is
	// reached.
	ServerInfo func() rpc.ServerInfo
	// SignIn signs Mavio accounts in to the web UI and claims the server;
	// nil signs no one in with them.
	SignIn rpc.MavioSignIn
	// Assertions checks mavio.dev's sign-in assertions, and MavioDevURL is
	// mavio.dev's API; nil signs no one in with assertions.
	Assertions  *cloud.Verifier
	MavioDevURL string
	// Refresher carries out metadata changes; nil uses one without
	// providers.
	Refresher *library.Refresher
	// Subtitles downloads subtitles; nil uses one without providers.
	Subtitles *library.Subtitles
	// Settings keeps the server settings; nil serves the defaults.
	Settings *settings.Manager
	// Accelerations lists the hardware accelerations available.
	Accelerations func() []core.HardwareAcceleration
	// Logs keeps the recent log records.
	Logs *logs.Ring
	// PluginRoutes returns the handler of a started plugin's HTTP routes, or
	// nil; nil serves none.
	PluginRoutes func(id string) http.Handler
	// Activity records what happens; nil records nothing.
	Activity *activity.Log
	// Backups makes backups; nil makes none.
	Backups *backup.Manager
	// Authenticate checks the credentials of plugin users.
	Authenticate func(ctx context.Context, pluginID, name, password string) (plugins.AuthResult, error)
	// ResetPlugin names the plugin delivering password reset PINs, empty
	// when there is none; StartReset has it deliver one.
	ResetPlugin func() string
	StartReset  func(ctx context.Context, pluginID string, user core.User, pin string, expires time.Time) error
	// Wake is told of the media of each item a client opens; nil tells no
	// one.
	Wake func(sources []core.MediaSource)
	// Lyrics finds lyrics through the lyrics providers; nil finds none.
	Lyrics *library.Lyrics
	// Intros finds the items played before items through the intro
	// providers; nil finds none.
	Intros *library.Intros
	// ExternalIDKinds lists the kinds of external IDs; nil lists the
	// built-in kinds.
	ExternalIDKinds func() []metadata.ExternalIDKind
	// Indexers returns the ready indexer providers, which ReleaseService
	// searches; nil searches none.
	Indexers func() []releases.Provider
	// Downloads returns the ready download client providers; nil has
	// none.
	Downloads func() []downloads.Provider
	// Acquisition acquires the wanted movies for WantedService,
	// DownloadService and the decisions of ReleaseService; nil uses one
	// with the default acquisition settings over Store, Indexers and
	// Downloads.
	Acquisition *acquisition.Runtime
	// Requests serves DiscoverService, RequestService and IssueService;
	// nil uses one over Store and Acquisition without metadata or
	// discovery providers.
	Requests *requests.Service
	// SubtitleRuntime acquires subtitles for SubtitleService and runs its
	// tasks; nil uses one over Store without providers.
	SubtitleRuntime *subtitles.Runtime
	// Assistant serves AssistantService and its listening and speech
	// routes; nil serves none.
	Assistant *assistant.Service
	// Dev serves the development player at /dev/player.
	Dev bool
}

// Handler returns the root handler serving all Connect services.
func Handler(opts Options) (http.Handler, error) {
	validate, err := rpc.NewValidateInterceptor()
	if err != nil {
		return nil, err
	}
	public := append([]string{systemv1connect.SystemServiceGetHealthProcedure}, rpc.AuthPublicProcedures...)
	// Authentication runs first, so that invalid requests from strangers
	// learn nothing about the rules.
	if opts.Identity == nil {
		opts.Identity = identity.Generate()
	}
	tokens := auth.NewAccessTokens(opts.Identity.Derive(auth.TokenKeyPurpose))
	mediaURLs := auth.NewMediaURLs(opts.Store, opts.Identity.Derive(auth.MediaKeyPurpose))
	authn := auth.NewInterceptor(opts.Store, tokens, public...).
		SignMedia(mediaURLs).
		RequireUser(rpc.UserBoundProcedures...).
		RequireSession(rpc.SessionBoundProcedures...).
		AdultContent(func() bool { return opts.JAVAvailable != nil && opts.JAVAvailable() })
	interceptors := connect.WithInterceptors(rpc.NewTextInterceptor(), authn, validate)

	mux := http.NewServeMux()
	mux.Handle(systemv1connect.NewSystemServiceHandler(&rpc.SystemService{
		Version: opts.Version, StartTime: time.Now(), Database: opts.Database, FFmpegVersion: opts.FFmpegVersion,
		Settings: opts.Settings, Logs: opts.Logs, Activity: opts.Activity, Load: load.New(),
	}, interceptors))
	mux.Handle(systemv1connect.NewPluginManagementServiceHandler(&rpc.PluginManagementService{
		Plugins: opts.Plugins, Hub: opts.Hub, Activity: opts.Activity, Containers: opts.Containers, DownloadClients: opts.Downloads,
		Proxies: opts.Proxies, Settings: opts.Settings, ProxyChanged: opts.PluginProxyChanged,
		JAVAvailable: opts.JAVAvailable, JAVSwitched: javSwitched(opts.Store, opts.Hub),
	}, interceptors))
	passkeys := auth.NewPasskeys()
	totp := auth.NewTOTP(opts.Identity.Derive(auth.SecretKeyPurpose))
	requestSettings := func() core.RequestSettings {
		if opts.Settings == nil {
			return core.DefaultRequestSettings()
		}
		return opts.Settings.Get().Requests
	}
	authService := rpc.NewAuthService(opts.Store, tokens)
	authService.Activity, authService.Authenticate, authService.Requests = opts.Activity, opts.Authenticate, requestSettings
	authService.Passkeys, authService.TOTP = passkeys, totp
	authService.ResetPlugin, authService.StartReset = opts.ResetPlugin, opts.StartReset
	authService.Info, authService.SignIn = opts.ServerInfo, opts.SignIn
	authService.Assertions, authService.MavioDevURL = opts.Assertions, opts.MavioDevURL
	mux.Handle(authv1connect.NewAuthServiceHandler(authService, interceptors))
	tasks := rpc.NewTaskService(opts.Store)
	if opts.Plugins != nil {
		tasks.Plugins = opts.Plugins.Tasks
	}
	// Acquisition jobs run only where the server runs their worker.
	tasks.Acquisition = opts.Acquisition
	// Jobs pulling images and plugins' tasks tell how far they have come.
	var progress []func(core.ID) (float64, bool)
	if opts.Containers != nil {
		progress = append(progress, opts.Containers.JobProgress)
	}
	taskProgress, _ := opts.Plugins.(rpc.TaskProgress)
	if taskProgress != nil {
		progress = append(progress, taskProgress.JobProgress)
		tasks.Status = taskProgress.JobStatus
	}
	tasks.Progress = func(id core.ID) (float64, bool) {
		for _, p := range progress {
			if f, ok := p(id); ok {
				return f, true
			}
		}
		return 0, false
	}
	tasks.Requests = opts.Requests != nil
	tasks.Subtitles = opts.SubtitleRuntime
	mux.Handle(systemv1connect.NewTaskServiceHandler(tasks, interceptors))
	mux.Handle(systemv1connect.NewActivityServiceHandler(rpc.NewActivityService(opts.Store), interceptors))
	mux.Handle(systemv1connect.NewBackupServiceHandler(rpc.NewBackupService(opts.Backups, opts.Activity), interceptors))
	mux.Handle(systemv1connect.NewLocalizationServiceHandler(rpc.LocalizationService{}, interceptors))
	aiProviders, aiConversations := &rpc.AiProviderService{Activity: opts.Activity}, &rpc.AiConversationService{Settings: opts.Settings, Activity: opts.Activity}
	if opts.Plugins != nil {
		aiProviders.Gateway = opts.Plugins.AIGateway
		aiConversations.Gateway = opts.Plugins.AIGateway
		aiConversations.Sessions = opts.Plugins.AgentSessions
	}
	mux.Handle(systemv1connect.NewAiProviderServiceHandler(aiProviders, interceptors))
	mux.Handle(systemv1connect.NewAiConversationServiceHandler(aiConversations, interceptors))
	remotes := opts.Remotes
	if remotes == nil {
		remotes = &rpc.StorageService{}
	}
	mux.Handle(storagev1connect.NewStorageServiceHandler(remotes, interceptors))
	mux.Handle("GET /system/backups/{name}", backupDownload(authn, opts.Backups))
	libraries := rpc.NewLibraryService(opts.Store)
	libraries.Storages, libraries.JAVAvailable = opts.Storages, opts.JAVAvailable
	mux.Handle(javv1connect.NewJAVServiceHandler(&rpc.JAVService{
		Available: opts.JAVAvailable, Store: opts.Store, AdultChanged: adultChanged(opts.Store, opts.Hub),
	}, interceptors))
	if opts.Hub != nil {
		libraries.Progress = opts.Hub.ScanProgress
	}
	if libraries.Classes = storage.NewClassifier(nil).Classes; opts.Storage != nil {
		libraries.Classes = opts.Storage.Classes
	}
	mux.Handle(libraryv1connect.NewLibraryServiceHandler(libraries, interceptors))
	items := rpc.NewItemService(opts.Store)
	items.Wake, items.ExternalIDKinds, items.Storages = opts.Wake, opts.ExternalIDKinds, opts.Storages
	if opts.Requests != nil {
		items.PersonDetails = opts.Requests.PersonDetails
	}
	mux.Handle(libraryv1connect.NewItemServiceHandler(items, interceptors))
	mux.Handle(libraryv1connect.NewCollectionServiceHandler(rpc.NewCollectionService(opts.Store), interceptors))
	mux.Handle(libraryv1connect.NewStudioServiceHandler(rpc.NewStudioService(opts.Store), interceptors))
	mux.Handle(libraryv1connect.NewGenreServiceHandler(rpc.NewGenreService(opts.Store), interceptors))
	mux.Handle(libraryv1connect.NewPersonServiceHandler(rpc.NewPersonService(opts.Store), interceptors))
	mux.Handle(libraryv1connect.NewMetadataReviewServiceHandler(rpc.NewMetadataReviewService(opts.Store), interceptors))
	refresher, subFiles := opts.Refresher, opts.Subtitles
	if refresher == nil {
		refresher = &library.Refresher{Store: opts.Store}
	}
	if subFiles == nil {
		subFiles = &library.Subtitles{Store: opts.Store}
	}
	metadataService := rpc.NewMetadataService(opts.Store, refresher, opts.Images.Fetch)
	metadataService.ExternalIDKinds, metadataService.Lyrics = opts.ExternalIDKinds, opts.Lyrics
	mux.Handle(libraryv1connect.NewMetadataServiceHandler(metadataService, interceptors))
	playlists := rpc.NewPlaylistService(opts.Store)
	mux.Handle(libraryv1connect.NewPlaylistServiceHandler(playlists, interceptors))
	mux.Handle(libraryv1connect.NewSmartPlaylistServiceHandler(rpc.NewSmartPlaylistService(opts.Store), interceptors))
	mux.Handle(musicv1connect.NewMusicLibraryServiceHandler(rpc.NewMusicLibraryService(opts.Store), interceptors))
	mux.Handle(musicv1connect.NewFlowServiceHandler(rpc.NewFlowService(opts.Store), interceptors))
	mux.Handle(musicv1connect.NewMusicStatsServiceHandler(rpc.NewMusicStatsService(opts.Store), interceptors))
	users := rpc.NewUserService(opts.Store)
	users.Activity, users.Requests = opts.Activity, requestSettings
	users.Passkeys, users.TOTP = passkeys, totp
	mux.Handle(userv1connect.NewUserServiceHandler(users, interceptors))
	userData := rpc.NewUserDataService(opts.Store)
	mux.Handle(userv1connect.NewUserDataServiceHandler(userData, interceptors))
	mux.Handle(userv1connect.NewDisplayPreferencesServiceHandler(rpc.NewDisplayPreferencesService(opts.Store), interceptors))
	playbackService := rpc.NewPlaybackService(opts.Playbacks, opts.Store)
	playbackService.Intros = opts.Intros
	playbackService.Settings, playbackService.Accelerations, playbackService.Activity = opts.Settings, opts.Accelerations, opts.Activity
	mux.Handle(playbackv1connect.NewPlaybackServiceHandler(playbackService, interceptors))
	mux.Handle(playbackv1connect.NewPlayQueueServiceHandler(rpc.NewPlayQueueService(opts.Store), interceptors))
	mux.Handle(sessionv1connect.NewEventServiceHandler(rpc.NewEventService(opts.Hub), interceptors))
	sessions := rpc.NewSessionService(opts.Store, opts.Hub, opts.Playbacks)
	sessions.Devices = opts.Devices
	mux.Handle(sessionv1connect.NewSessionServiceHandler(sessions, interceptors))
	// Plugins reach the host service through the host API; others are
	// turned away.
	hostService := rpc.NewHostService(opts.Devices, opts.ServerInfo, opts.Containers)
	hostService.Proxies, hostService.Tasks = opts.Proxies, taskProgress
	mux.Handle(pluginv1connect.NewHostServiceHandler(hostService, interceptors))
	mux.Handle(systemv1connect.NewProxyServiceHandler(&rpc.ProxyService{Proxies: opts.Proxies, Activity: opts.Activity, Settings: opts.Settings}, interceptors))
	mux.Handle(sessionv1connect.NewSyncPlayServiceHandler(rpc.NewSyncPlayService(opts.Store, opts.Hub), interceptors))
	acq := opts.Acquisition
	if acq == nil {
		acq = &acquisition.Runtime{Store: opts.Store, Indexers: opts.Indexers, Clients: opts.Downloads}
	}
	mux.Handle(acquisitionv1connect.NewReleaseServiceHandler(rpc.NewReleaseService(opts.Store, opts.Indexers, acq.IndexerCache(), acq), interceptors))
	mux.Handle(acquisitionv1connect.NewWantedServiceHandler(rpc.NewWantedService(acq), interceptors))
	importLists := rpc.NewImportListService(acq)
	if opts.Plugins != nil {
		importLists.PluginName = func(id string) string {
			for _, p := range opts.Plugins.Plugins() {
				if p.Manifest.GetId() == id && p.Manifest.GetName() != "" {
					return p.Manifest.GetName()
				}
			}
			return id
		}
		importLists.PluginLocales = func(id string) manifest.Locales {
			for _, p := range opts.Plugins.Plugins() {
				if p.Manifest.GetId() == id {
					return p.Locales
				}
			}
			return nil
		}
	}
	mux.Handle(acquisitionv1connect.NewImportListServiceHandler(importLists, interceptors))
	mux.Handle(acquisitionv1connect.NewDownloadServiceHandler(rpc.NewDownloadService(opts.Store, acq), interceptors))
	profiles := rpc.NewProfileService(opts.Store)
	profiles.Settings, profiles.Activity = opts.Settings, opts.Activity
	mux.Handle(acquisitionv1connect.NewProfileServiceHandler(profiles, interceptors))
	mux.Handle(acquisitionv1connect.NewTitleRuleServiceHandler(rpc.NewTitleRuleService(opts.Store), interceptors))
	subRuntime := opts.SubtitleRuntime
	if subRuntime == nil {
		subRuntime = &subtitles.Runtime{Store: opts.Store, Subtitles: subFiles}
	}
	subService := rpc.NewSubtitleService(opts.Store, subRuntime)
	subService.Settings = opts.Settings
	if opts.Activity != nil {
		subService.Activity = opts.Activity
	}
	mux.Handle(acquisitionv1connect.NewSubtitleServiceHandler(subService, interceptors))
	// Subtitle provider plugins read videos' audio through the host API.
	mux.Handle(subtitles.AudioPath, auth.PluginOnly(subRuntime.AudioHandler()))
	reqs := opts.Requests
	if reqs == nil {
		reqs = &requests.Service{Store: opts.Store, Acquisition: acq, Settings: requestSettings}
		if opts.Settings != nil {
			reqs.MetadataSettings = func() core.MetadataSettings { return opts.Settings.Get().Metadata }
		}
		if opts.Activity != nil {
			reqs.Activity = opts.Activity
		}
	}
	mux.Handle(acquisitionv1connect.NewLibraryRuleServiceHandler(rpc.NewLibraryRuleService(opts.Store, reqs), interceptors))
	discover, requestService := rpc.NewDiscoverService(reqs), rpc.NewRequestService(reqs)
	if opts.Acquisition != nil {
		discover.Works = opts.Acquisition.FindJAV
	}
	requestService.Settings, requestService.Activity = opts.Settings, opts.Activity
	mux.Handle(acquisitionv1connect.NewDiscoverServiceHandler(discover, interceptors))
	mux.Handle(acquisitionv1connect.NewRequestServiceHandler(requestService, interceptors))
	mux.Handle(acquisitionv1connect.NewIssueServiceHandler(rpc.NewIssueService(reqs), interceptors))
	mux.Handle(hubv1connect.NewHubServiceHandler(rpc.NewHubService(opts.Store, hub.New(opts.Store, reqs)), interceptors))
	if a := opts.Assistant; a != nil {
		a.Bind(assistant.Services{
			Items: items, Libraries: libraries, Playlists: playlists, Sessions: sessions, UserData: userData,
			Discover: discover, Requests: requestService, Subtitles: subRuntime.Read,
		})
		mux.Handle(assistantv1connect.NewAssistantServiceHandler(a, interceptors))
		// A voice session's token authenticates; it acts as its user for
		// the plugin running it.
		mux.Handle("GET "+assistant.VoicePath, a.VoiceHandler())
		authn.VoiceSessions(a.VoiceSession)
		mux.Handle("GET "+assistant.KeptSpeechPath, a.KeptSpeechHandler(func(r *http.Request) (auth.Principal, error) {
			return authn.ResolveRequest(r, assistantv1connect.AssistantServiceGetAssistantConversationProcedure)
		}))
	}
	// Media is fetched through signed URLs, or with credentials.
	media := http.NewServeMux()
	media.Handle("GET /media/", opts.Playbacks.Handler())
	media.Handle("GET /images/", opts.Images.Handler())
	mux.Handle("GET /"+auth.MediaPrefix, mediaURLs.Handler(media))
	mux.Handle("GET /media/", auth.RequireMedia(authn, media))
	mux.Handle("GET /images/", auth.RequireMedia(authn, media))
	mux.Handle("/plugins/{id}/", pluginRoutes(authn, opts.PluginRoutes))
	if opts.Dev {
		mux.Handle("GET /dev/", devplayer.Handler())
	}

	// The API describes itself to anyone: Connect reflection for tools such
	// as buf curl and grpcurl, and the OpenAPI document and its reference.
	reflector := grpcreflect.NewStaticReflector(services...)
	mux.Handle(grpcreflect.NewHandlerV1(reflector))
	mux.Handle(grpcreflect.NewHandlerV1Alpha(reflector))
	docs, err := apidocs.Handler(opts.Version, public)
	if err != nil {
		return nil, err
	}
	mux.Handle("GET /api", docs)
	mux.Handle("GET /api/", docs)
	// Without a method, so that it does not conflict with the services' patterns.
	mux.Handle("/", webui.Handler())
	return cors(mux), nil
}

// connectHTTPStatus maps an authentication error to its HTTP status.
func connectHTTPStatus(err error) int {
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated:
		return http.StatusUnauthorized
	case connect.CodePermissionDenied:
		return http.StatusForbidden
	case connect.CodeFailedPrecondition:
		return http.StatusPreconditionFailed
	default:
		return http.StatusInternalServerError
	}
}

// services are the Connect services the server serves.
var services = []string{
	acquisitionv1connect.DownloadServiceName, acquisitionv1connect.ProfileServiceName, acquisitionv1connect.ReleaseServiceName, acquisitionv1connect.TitleRuleServiceName, acquisitionv1connect.LibraryRuleServiceName,
	acquisitionv1connect.WantedServiceName, acquisitionv1connect.DiscoverServiceName, acquisitionv1connect.RequestServiceName,
	acquisitionv1connect.IssueServiceName, acquisitionv1connect.SubtitleServiceName, acquisitionv1connect.ImportListServiceName,
	assistantv1connect.AssistantServiceName,
	authv1connect.AuthServiceName,
	hubv1connect.HubServiceName,
	javv1connect.JAVServiceName,
	libraryv1connect.LibraryServiceName, libraryv1connect.ItemServiceName, libraryv1connect.CollectionServiceName,
	libraryv1connect.MetadataServiceName, libraryv1connect.PlaylistServiceName, libraryv1connect.StudioServiceName,
	libraryv1connect.GenreServiceName, libraryv1connect.PersonServiceName, libraryv1connect.MetadataReviewServiceName,
	playbackv1connect.PlaybackServiceName,
	sessionv1connect.EventServiceName, sessionv1connect.SessionServiceName, sessionv1connect.SyncPlayServiceName,
	storagev1connect.StorageServiceName,
	systemv1connect.SystemServiceName, systemv1connect.PluginManagementServiceName, systemv1connect.ProxyServiceName, systemv1connect.TaskServiceName, systemv1connect.ActivityServiceName,
	systemv1connect.BackupServiceName, systemv1connect.LocalizationServiceName, systemv1connect.AiProviderServiceName, systemv1connect.AiConversationServiceName,
	userv1connect.UserServiceName, userv1connect.UserDataServiceName, userv1connect.DisplayPreferencesServiceName,
}

// Serve serves h on ln until ctx is canceled, then shuts down gracefully.
func Serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)

	srv := &http.Server{
		Handler:           h,
		Protocols:         &protocols,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	slog.InfoContext(ctx, "listening", "addr", ln.Addr().String())

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// backupDownload serves a backup file to administrators, who send their
// bearer token as for the API, and to plugins with BackupService in their
// scopes.
func backupDownload(authn *auth.Interceptor, backups *backup.Manager) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := authn.ResolveRequest(r, "/"+systemv1connect.BackupServiceName+"/Download")
		if err != nil {
			http.Error(w, err.Error(), connectHTTPStatus(err))
			return
		}
		if !p.User.IsAdmin() {
			http.Error(w, "administrators only", http.StatusForbidden)
			return
		}
		if backups == nil {
			http.NotFound(w, r)
			return
		}
		f, err := backups.Open(r.PathValue("name"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			http.Error(w, "backup unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+info.Name()+`"`)
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	})
}

// javSwitched tells the devices that the JAV libraries changed, once a
// plugin made JAV available or not: each fetches the libraries it shows
// again. Nil without a store or hub.
func javSwitched(store core.Store, hub *events.Hub) func(ctx context.Context) {
	if store == nil || hub == nil {
		return nil
	}
	return func(ctx context.Context) {
		if ids := adultLibraries(ctx, store); len(ids) > 0 {
			hub.ItemsChanged(ids, nil, nil)
		}
	}
}

// adultChanged sends the adult libraries as changed to the online devices
// whose sessions want, once a user's placement or a device's switch
// changed what they see: they fetch what they show again (docs/jav.md
// §10.3).
func adultChanged(store core.Store, hub *events.Hub) func(context.Context, func(core.AuthSession) bool) {
	if store == nil || hub == nil {
		return nil
	}
	return func(ctx context.Context, want func(core.AuthSession) bool) {
		ids := adultLibraries(ctx, store)
		if len(ids) == 0 {
			return
		}
		b := sessionv1.LibraryChanged_builder{}
		for _, id := range ids {
			b.LibraryIds = append(b.LibraryIds, id.String())
		}
		e := sessionv1.Event_builder{LibraryChanged: b.Build()}.Build()
		for _, sessions := range hub.OnlineSessions() {
			for _, id := range sessions {
				if sess, err := store.AuthSessions().Get(ctx, id); err == nil && want(sess) {
					hub.ToSession(id, e)
				}
			}
		}
	}
}

// adultLibraries returns the IDs of the adult libraries.
func adultLibraries(ctx context.Context, store core.Store) []core.ID {
	libs, err := store.Libraries().List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "list the adult libraries", "err", err)
		return nil
	}
	var ids []core.ID
	for _, l := range libs {
		if l.Kind.Adult() {
			ids = append(ids, l.ID)
		}
	}
	return ids
}

// Package clients builds the Connect clients of a plugin's services. Both
// runtimes use it, differing only in the HTTP client that carries calls.
package clients

import (
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/mavioai/mavio/libs/plugin/manifest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// Set holds a plugin's manifest and clients. Capability clients are nil when
// the manifest does not declare the capability.
type Set struct {
	manifest      *pluginv1.Manifest
	lifecycle     pluginv1connect.PluginServiceClient
	metadata      pluginv1connect.MetadataProviderServiceClient
	auth          pluginv1connect.AuthProviderServiceClient
	notifier      pluginv1connect.NotifierServiceClient
	subtitles     pluginv1connect.SubtitleProviderServiceClient
	segments      pluginv1connect.MediaSegmentProviderServiceClient
	tasks         pluginv1connect.TaskRunnerServiceClient
	events        pluginv1connect.EventConsumerServiceClient
	devices       pluginv1connect.DeviceControllerServiceClient
	images        pluginv1connect.ImageProviderServiceClient
	local         pluginv1connect.LocalMetadataServiceClient
	saver         pluginv1connect.MetadataSaverServiceClient
	processor     pluginv1connect.MetadataProcessorServiceClient
	lyrics        pluginv1connect.LyricsProviderServiceClient
	resolver      pluginv1connect.ResolverServiceClient
	intros        pluginv1connect.IntroProviderServiceClient
	generator     pluginv1connect.ImageGeneratorServiceClient
	sources       pluginv1connect.MediaSourceProviderServiceClient
	reset         pluginv1connect.PasswordResetServiceClient
	episodes      pluginv1connect.EpisodeListProviderServiceClient
	discovery     pluginv1connect.DiscoveryProviderServiceClient
	scene         pluginv1connect.SceneMappingProviderServiceClient
	indexers      pluginv1connect.IndexerProviderServiceClient
	downloads     pluginv1connect.DownloadClientProviderServiceClient
	translate     pluginv1connect.SubtitleTranslatorServiceClient
	ai            pluginv1connect.AiGatewayServiceClient
	agents        pluginv1connect.AgentSessionServiceClient
	ratings       pluginv1connect.RatingsProviderServiceClient
	speech        pluginv1connect.SpeechToTextServiceClient
	solvers       pluginv1connect.ChallengeSolverServiceClient
	sessions      pluginv1connect.VoiceSessionServiceClient
	lists         pluginv1connect.ListProviderServiceClient
	genres        pluginv1connect.GenreProviderServiceClient
	accountLink   pluginv1connect.AccountLinkServiceClient
	musicPlatform pluginv1connect.MusicPlatformServiceClient
	vision        pluginv1connect.VisionProviderServiceClient
}

// New builds the clients for m over c.
func New(c connecthttp.HTTPClient, baseURL string, m *pluginv1.Manifest, interceptors ...connect.ClientInterceptor) Set {
	client := connect.NewClient(connecthttp.NewTransport(c, baseURL), interceptors...)
	s := Set{manifest: m, lifecycle: pluginv1connect.NewPluginServiceClient(client)}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_METADATA_PROVIDER) {
		s.metadata = pluginv1connect.NewMetadataProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_AUTH_PROVIDER) {
		s.auth = pluginv1connect.NewAuthProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_NOTIFIER) {
		s.notifier = pluginv1connect.NewNotifierServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_SUBTITLE_PROVIDER) {
		s.subtitles = pluginv1connect.NewSubtitleProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_SEGMENT_PROVIDER) {
		s.segments = pluginv1connect.NewMediaSegmentProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_TASK_RUNNER) {
		s.tasks = pluginv1connect.NewTaskRunnerServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_EVENT_CONSUMER) {
		s.events = pluginv1connect.NewEventConsumerServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_DEVICE_CONTROLLER) {
		s.devices = pluginv1connect.NewDeviceControllerServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_IMAGE_PROVIDER) {
		s.images = pluginv1connect.NewImageProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_LOCAL_METADATA) {
		s.local = pluginv1connect.NewLocalMetadataServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_METADATA_SAVER) {
		s.saver = pluginv1connect.NewMetadataSaverServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_METADATA_PROCESSOR) {
		s.processor = pluginv1connect.NewMetadataProcessorServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_LYRICS_PROVIDER) {
		s.lyrics = pluginv1connect.NewLyricsProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_RESOLVER) {
		s.resolver = pluginv1connect.NewResolverServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_INTRO_PROVIDER) {
		s.intros = pluginv1connect.NewIntroProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_IMAGE_GENERATOR) {
		s.generator = pluginv1connect.NewImageGeneratorServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_MEDIA_SOURCE_PROVIDER) {
		s.sources = pluginv1connect.NewMediaSourceProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_PASSWORD_RESET) {
		s.reset = pluginv1connect.NewPasswordResetServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_EPISODE_LIST_PROVIDER) {
		s.episodes = pluginv1connect.NewEpisodeListProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_DISCOVERY_PROVIDER) {
		s.discovery = pluginv1connect.NewDiscoveryProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_SCENE_MAPPING_PROVIDER) {
		s.scene = pluginv1connect.NewSceneMappingProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_INDEXER_PROVIDER) {
		s.indexers = pluginv1connect.NewIndexerProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_DOWNLOAD_CLIENT_PROVIDER) {
		s.downloads = pluginv1connect.NewDownloadClientProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_SUBTITLE_TRANSLATOR) {
		s.translate = pluginv1connect.NewSubtitleTranslatorServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_AI_GATEWAY) {
		s.ai = pluginv1connect.NewAiGatewayServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_AGENT_SESSION) {
		s.agents = pluginv1connect.NewAgentSessionServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_RATINGS_PROVIDER) {
		s.ratings = pluginv1connect.NewRatingsProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_SPEECH_TO_TEXT) {
		s.speech = pluginv1connect.NewSpeechToTextServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_VOICE_SESSION) {
		s.sessions = pluginv1connect.NewVoiceSessionServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_CHALLENGE_SOLVER) {
		s.solvers = pluginv1connect.NewChallengeSolverServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_LIST_PROVIDER) {
		s.lists = pluginv1connect.NewListProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_GENRE_PROVIDER) {
		s.genres = pluginv1connect.NewGenreProviderServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_ACCOUNT_LINK) {
		s.accountLink = pluginv1connect.NewAccountLinkServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_MUSIC_PLATFORM) {
		s.musicPlatform = pluginv1connect.NewMusicPlatformServiceClient(client)
	}
	if manifest.HasCapability(m, pluginv1.Capability_CAPABILITY_VISION_PROVIDER) {
		s.vision = pluginv1connect.NewVisionProviderServiceClient(client)
	}
	return s
}

// Manifest returns the plugin's manifest.
func (s Set) Manifest() *pluginv1.Manifest { return s.manifest }

// Lifecycle returns the PluginService client.
func (s Set) Lifecycle() pluginv1connect.PluginServiceClient { return s.lifecycle }

// Metadata returns the MetadataProviderService client, or nil.
func (s Set) Metadata() pluginv1connect.MetadataProviderServiceClient { return s.metadata }

// Auth returns the AuthProviderService client, or nil.
func (s Set) Auth() pluginv1connect.AuthProviderServiceClient { return s.auth }

// Notifier returns the NotifierService client, or nil.
func (s Set) Notifier() pluginv1connect.NotifierServiceClient { return s.notifier }

// Subtitles returns the SubtitleProviderService client, or nil.
func (s Set) Subtitles() pluginv1connect.SubtitleProviderServiceClient { return s.subtitles }

// Segments returns the MediaSegmentProviderService client, or nil.
func (s Set) Segments() pluginv1connect.MediaSegmentProviderServiceClient { return s.segments }

// Tasks returns the TaskRunnerService client, or nil.
func (s Set) Tasks() pluginv1connect.TaskRunnerServiceClient { return s.tasks }

// Events returns the EventConsumerService client, or nil.
func (s Set) Events() pluginv1connect.EventConsumerServiceClient { return s.events }

// Devices returns the DeviceControllerService client, or nil.
func (s Set) Devices() pluginv1connect.DeviceControllerServiceClient { return s.devices }

// Images returns the ImageProviderService client, or nil.
func (s Set) Images() pluginv1connect.ImageProviderServiceClient { return s.images }

// LocalMetadata returns the LocalMetadataService client, or nil.
func (s Set) LocalMetadata() pluginv1connect.LocalMetadataServiceClient { return s.local }

// Saver returns the MetadataSaverService client, or nil.
func (s Set) Saver() pluginv1connect.MetadataSaverServiceClient { return s.saver }

// Processor returns the MetadataProcessorService client, or nil.
func (s Set) Processor() pluginv1connect.MetadataProcessorServiceClient { return s.processor }

// Lyrics returns the LyricsProviderService client, or nil.
func (s Set) Lyrics() pluginv1connect.LyricsProviderServiceClient { return s.lyrics }

// Resolver returns the ResolverService client, or nil.
func (s Set) Resolver() pluginv1connect.ResolverServiceClient { return s.resolver }

// Intros returns the IntroProviderService client, or nil.
func (s Set) Intros() pluginv1connect.IntroProviderServiceClient { return s.intros }

// ImageGenerator returns the ImageGeneratorService client, or nil.
func (s Set) ImageGenerator() pluginv1connect.ImageGeneratorServiceClient { return s.generator }

// MediaSources returns the MediaSourceProviderService client, or nil.
func (s Set) MediaSources() pluginv1connect.MediaSourceProviderServiceClient { return s.sources }

// PasswordReset returns the PasswordResetService client, or nil.
func (s Set) PasswordReset() pluginv1connect.PasswordResetServiceClient { return s.reset }

// Episodes returns the EpisodeListProviderService client, or nil.
func (s Set) Episodes() pluginv1connect.EpisodeListProviderServiceClient { return s.episodes }

// Discovery returns the DiscoveryProviderService client, or nil.
func (s Set) Discovery() pluginv1connect.DiscoveryProviderServiceClient { return s.discovery }

// SceneMappings returns the SceneMappingProviderService client, or nil.
func (s Set) SceneMappings() pluginv1connect.SceneMappingProviderServiceClient { return s.scene }

// Indexers returns the IndexerProviderService client, or nil.
func (s Set) Indexers() pluginv1connect.IndexerProviderServiceClient { return s.indexers }

// DownloadClients returns the DownloadClientProviderService client, or nil.
func (s Set) DownloadClients() pluginv1connect.DownloadClientProviderServiceClient {
	return s.downloads
}

// Translators returns the SubtitleTranslatorService client, or nil.
func (s Set) Translators() pluginv1connect.SubtitleTranslatorServiceClient { return s.translate }

// AI returns the AiGatewayService client, or nil.
func (s Set) AI() pluginv1connect.AiGatewayServiceClient { return s.ai }

// Agents returns the AgentSessionService client, or nil.
func (s Set) Agents() pluginv1connect.AgentSessionServiceClient { return s.agents }

// Ratings returns the RatingsProviderService client, or nil.
func (s Set) Ratings() pluginv1connect.RatingsProviderServiceClient { return s.ratings }

// Speech returns the SpeechToTextService client, or nil.
func (s Set) Speech() pluginv1connect.SpeechToTextServiceClient { return s.speech }

// ChallengeSolver returns the ChallengeSolverService client, or nil.
func (s Set) ChallengeSolver() pluginv1connect.ChallengeSolverServiceClient { return s.solvers }

// VoiceSessions returns the VoiceSessionService client, or nil.
func (s Set) VoiceSessions() pluginv1connect.VoiceSessionServiceClient { return s.sessions }

// Lists returns the ListProviderService client, or nil.
func (s Set) Lists() pluginv1connect.ListProviderServiceClient { return s.lists }

// Genres returns the GenreProviderService client, or nil.
func (s Set) Genres() pluginv1connect.GenreProviderServiceClient { return s.genres }

// AccountLink returns the AccountLinkService client, or nil.
func (s Set) AccountLink() pluginv1connect.AccountLinkServiceClient { return s.accountLink }

// MusicPlatform returns the MusicPlatformService client, or nil.
func (s Set) MusicPlatform() pluginv1connect.MusicPlatformServiceClient { return s.musicPlatform }

// Vision returns the VisionProviderService client, or nil.
func (s Set) Vision() pluginv1connect.VisionProviderServiceClient { return s.vision }

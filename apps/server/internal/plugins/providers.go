package plugins

import (
	"context"
	"fmt"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/acquisition"
	"github.com/mavioai/mavio/apps/server/internal/activity"
	"github.com/mavioai/mavio/apps/server/internal/downloads"
	"github.com/mavioai/mavio/apps/server/internal/providers"
	"github.com/mavioai/mavio/apps/server/internal/proxies"
	"github.com/mavioai/mavio/apps/server/internal/releases"
	"github.com/mavioai/mavio/apps/server/internal/requests"
	"github.com/mavioai/mavio/apps/server/internal/speech"
	"github.com/mavioai/mavio/apps/server/internal/subtitles"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/metadata"
	"github.com/mavioai/mavio/libs/plugin/host"
	"github.com/mavioai/mavio/libs/plugin/manifest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// The capabilities of plugins are looked up when they are used, so that a
// plugin installed, upgraded or configured later takes part at once; a
// plugin that is not ready knows nothing.

// MetadataProviders returns the metadata providers among the started
// plugins.
func (m *Manager) MetadataProviders() []library.Provider {
	var out []library.Provider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_METADATA_PROVIDER) {
		out = append(out, &provider{m: m, id: id})
	}
	return out
}

type provider struct {
	m  *Manager
	id string
}

func (p *provider) Name() string { return p.id }

func (p *provider) plugin() (*providers.Plugin, bool) {
	pl, ok := p.m.running(p.id)
	if !ok || pl.Metadata() == nil {
		return nil, false
	}
	return &providers.Plugin{ID: p.id, Client: pl.Metadata()}, true
}

func (p *provider) Metadata(ctx context.Context, l library.Lookup) (*metadata.Result, error) {
	if !p.m.servesKind(p.id, l.Kind) {
		return nil, nil
	}
	pl, ok := p.plugin()
	if !ok {
		// Not configured, or stopped since it was listed: a refresh
		// replacing metadata must not take it for an answer.
		return nil, fmt.Errorf("plugin %s: %w", p.id, library.ErrProviderUnavailable)
	}
	return pl.Metadata(ctx, l)
}

func (p *provider) Search(ctx context.Context, l library.Lookup, limit int) ([]library.SearchResult, error) {
	if !p.m.servesKind(p.id, l.Kind) {
		return nil, nil
	}
	pl, ok := p.plugin()
	if !ok {
		return nil, nil
	}
	return pl.Search(ctx, l, limit)
}

// servesKind reports whether a plugin's metadata provider gives metadata
// for items of a kind: those its manifest's metadata_kinds list, or with
// none every kind but JAV.
func (m *Manager) servesKind(id string, kind core.ItemKind) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, err := m.find(id)
	if err != nil {
		return false
	}
	return manifest.ServesKind(e.manifest, providers.MediaKind(kind))
}

// JAVAvailable reports whether JAV is available: an installed plugin, not
// disabled, provides metadata for JAV. Whether it is running does not
// count, so that JAV stays while the plugin restarts (docs/jav.md §5).
//
// Every request asks, plugins' requests too, which arrive while mu is held
// to configure a plugin: then the answer is the one given last.
func (m *Manager) JAVAvailable() bool {
	if !m.mu.TryLock() {
		return m.jav.Load()
	}
	defer m.mu.Unlock()
	available := false
	for _, e := range m.plugins {
		if e.state != Disabled && manifest.HasCapability(e.manifest, pluginv1.Capability_CAPABILITY_METADATA_PROVIDER) &&
			slices.Contains(e.manifest.GetMetadataKinds(), pluginv1.MediaKind_MEDIA_KIND_JAV) {
			available = true
			break
		}
	}
	m.jav.Store(available)
	return available
}

// EpisodeListers returns the episode list providers among the started
// plugins.
func (m *Manager) EpisodeListers() []library.EpisodeLister {
	var out []library.EpisodeLister
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_EPISODE_LIST_PROVIDER) {
		out = append(out, &episodeLister{m: m, id: id})
	}
	return out
}

type episodeLister struct {
	m  *Manager
	id string
}

func (p *episodeLister) Name() string { return p.id }

func (p *episodeLister) Episodes(ctx context.Context, l library.Lookup) (*library.EpisodeList, error) {
	pl, ok := p.m.running(p.id)
	if !ok || pl.Episodes() == nil {
		return nil, nil
	}
	return (&providers.EpisodeListPlugin{ID: p.id, Client: pl.Episodes()}).Episodes(ctx, l)
}

// ExternalIDKinds returns the built-in kinds of external IDs followed by
// those the started plugins declare.
func (m *Manager) ExternalIDKinds() []metadata.ExternalIDKind {
	m.mu.Lock()
	var declared []metadata.ExternalIDKind
	for _, e := range m.plugins {
		if e.plugin == nil {
			continue
		}
		for _, k := range e.manifest.GetExternalIdKinds() {
			kind := metadata.ExternalIDKind{Provider: core.Provider(k.GetKey()), Name: k.GetName(), Plugin: e.manifest.GetId()}
			for _, mk := range k.GetMediaKinds() {
				if mk == pluginv1.MediaKind_MEDIA_KIND_PERSON {
					kind.Persons, kind.PersonURL = true, k.GetUrlTemplate()
				} else if ik, ok := providers.ItemKind(mk); ok {
					if kind.Items == nil {
						kind.Items = map[core.ItemKind]string{}
					}
					kind.Items[ik] = k.GetUrlTemplate()
				}
			}
			declared = append(declared, kind)
		}
	}
	m.mu.Unlock()
	return metadata.MergeExternalIDKinds(metadata.BuiltinExternalIDKinds(), declared...)
}

// LocalReaders returns the local metadata readers among the started
// plugins.
func (m *Manager) LocalReaders() []library.LocalReader {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []library.LocalReader
	for _, e := range m.plugins {
		if e.plugin != nil && manifest.HasCapability(e.manifest, pluginv1.Capability_CAPABILITY_LOCAL_METADATA) {
			out = append(out, &localReader{m: m, id: e.manifest.GetId(), files: e.manifest.GetLocalMetadataFiles()})
		}
	}
	return out
}

type localReader struct {
	m     *Manager
	id    string
	files []string
}

func (p *localReader) Name() string { return p.id }

func (p *localReader) Patterns() []string { return p.files }

func (p *localReader) ReadLocal(ctx context.Context, l library.Lookup, media string, files []library.LocalFile) (*metadata.Result, error) {
	pl, ok := p.m.running(p.id)
	if !ok || pl.LocalMetadata() == nil {
		return nil, nil
	}
	return (&providers.LocalPlugin{ID: p.id, Files: p.files, Client: pl.LocalMetadata()}).ReadLocal(ctx, l, media, files)
}

// Savers returns the metadata savers among the started plugins.
func (m *Manager) Savers() []library.Saver {
	var out []library.Saver
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_METADATA_SAVER) {
		out = append(out, &saver{m: m, id: id})
	}
	return out
}

type saver struct {
	m  *Manager
	id string
}

func (p *saver) Name() string { return p.id }

func (p *saver) Save(ctx context.Context, media string, res *metadata.Result) ([]library.LocalFile, error) {
	pl, ok := p.m.running(p.id)
	if !ok || pl.Saver() == nil {
		return nil, nil
	}
	return (&providers.SaverPlugin{ID: p.id, Client: pl.Saver()}).Save(ctx, media, res)
}

// Processors returns the metadata processors among the started plugins.
func (m *Manager) Processors() []library.Processor {
	var out []library.Processor
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_METADATA_PROCESSOR) {
		out = append(out, &processor{m: m, id: id})
	}
	return out
}

type processor struct {
	m  *Manager
	id string
}

func (p *processor) Name() string { return p.id }

func (p *processor) Process(ctx context.Context, res *metadata.Result) (*metadata.Result, error) {
	pl, ok := p.m.running(p.id)
	if !ok || pl.Processor() == nil {
		return nil, nil
	}
	return (&providers.ProcessorPlugin{ID: p.id, Client: pl.Processor()}).Process(ctx, res)
}

// LyricsProviders returns the lyrics providers among the started plugins.
func (m *Manager) LyricsProviders() []library.LyricsProvider {
	var out []library.LyricsProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_LYRICS_PROVIDER) {
		out = append(out, &lyricsProvider{m: m, id: id})
	}
	return out
}

type lyricsProvider struct {
	m  *Manager
	id string
}

func (p *lyricsProvider) Name() string { return p.id }

func (p *lyricsProvider) plugin() (*providers.LyricsPlugin, bool) {
	pl, ok := p.m.running(p.id)
	if !ok || pl.Lyrics() == nil {
		return nil, false
	}
	return &providers.LyricsPlugin{ID: p.id, Client: pl.Lyrics()}, true
}

func (p *lyricsProvider) SearchLyrics(ctx context.Context, q library.LyricsQuery) ([]library.RemoteLyrics, error) {
	pl, ok := p.plugin()
	if !ok {
		return nil, nil
	}
	return pl.SearchLyrics(ctx, q)
}

func (p *lyricsProvider) DownloadLyrics(ctx context.Context, id string) (string, bool, error) {
	pl, ok := p.plugin()
	if !ok {
		return "", false, fmt.Errorf("plugin %s is not ready", p.id)
	}
	return pl.DownloadLyrics(ctx, id)
}

// ImageProviders returns the image providers among the started plugins.
func (m *Manager) ImageProviders() []library.ImageProvider {
	var out []library.ImageProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_IMAGE_PROVIDER) {
		out = append(out, &imageProvider{m: m, id: id})
	}
	return out
}

type imageProvider struct {
	m  *Manager
	id string
}

func (p *imageProvider) Name() string { return p.id }

func (p *imageProvider) Images(ctx context.Context, l library.Lookup) ([]metadata.RemoteImage, error) {
	if !p.m.servesKind(p.id, l.Kind) {
		return nil, nil
	}
	pl, ok := p.m.running(p.id)
	if !ok || pl.Images() == nil {
		return nil, nil
	}
	return (&providers.ImagePlugin{ID: p.id, Client: pl.Images()}).Images(ctx, l)
}

// SubtitlePlugins returns the started subtitle provider plugins for
// subtitle acquisition.
func (m *Manager) SubtitlePlugins() []subtitles.Provider {
	var out []subtitles.Provider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_SUBTITLE_PROVIDER) {
		if pl, ok := m.running(id); ok && pl.Subtitles() != nil {
			out = append(out, subtitles.Provider{ID: id, Client: pl.Subtitles()})
		}
	}
	return out
}

// SubtitleTranslators returns the started subtitle translator plugins.
func (m *Manager) SubtitleTranslators() []subtitles.Translator {
	var out []subtitles.Translator
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_SUBTITLE_TRANSLATOR) {
		if pl, ok := m.running(id); ok && pl.Translators() != nil {
			out = append(out, subtitles.Translator{ID: id, Client: pl.Translators()})
		}
	}
	return out
}

// SegmentProviders returns the media segment providers among the started
// plugins.
func (m *Manager) SegmentProviders() []library.SegmentProvider {
	var out []library.SegmentProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_SEGMENT_PROVIDER) {
		out = append(out, &segmentProvider{m: m, id: id})
	}
	return out
}

type segmentProvider struct {
	m  *Manager
	id string
}

func (p *segmentProvider) Name() string { return p.id }

func (p *segmentProvider) Segments(ctx context.Context, q library.SegmentQuery) ([]core.MediaSegment, error) {
	pl, ok := p.m.running(p.id)
	if !ok || pl.Segments() == nil {
		return nil, nil
	}
	return (&providers.SegmentPlugin{ID: p.id, Client: pl.Segments()}).Segments(ctx, q)
}

// Notifiers returns the notification plugins.
func (m *Manager) Notifiers() []activity.Notifier {
	var out []activity.Notifier
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_NOTIFIER) {
		out = append(out, &notifier{m: m, id: id})
	}
	return out
}

type notifier struct {
	m  *Manager
	id string
}

func (n *notifier) Name() string { return n.id }

// Notify sends an activity as an event; a plugin that is not ready is
// skipped.
func (n *notifier) Notify(ctx context.Context, a core.Activity) error {
	pl, ok := n.m.running(n.id)
	if !ok || pl.Notifier() == nil {
		return nil
	}
	_, err := pl.Notifier().Notify(ctx, pluginv1.NotifyRequest_builder{Event: eventToProto(&a)}.Build())
	return err
}

// AuthResult is what an authentication plugin says of a sign-in.
type AuthResult struct {
	Authenticated bool
	DisplayName   string
	Admin         bool
	// Message is why it was rejected, for logs.
	Message string
}

// Authenticate checks a user's credentials with an authentication plugin.
// It fails with core.ErrNotFound when the plugin is not ready.
func (m *Manager) Authenticate(ctx context.Context, pluginID, username, password string) (AuthResult, error) {
	pl, ok := m.running(pluginID)
	if !ok || pl.Auth() == nil {
		return AuthResult{}, fmt.Errorf("authentication plugin %s: %w", pluginID, core.ErrNotFound)
	}
	resp, err := pl.Auth().Authenticate(ctx, pluginv1.AuthenticateRequest_builder{Username: &username, Password: &password}.Build())
	if err != nil {
		return AuthResult{}, fmt.Errorf("authentication plugin %s: %w", pluginID, err)
	}
	return AuthResult{
		Authenticated: resp.GetAuthenticated(), DisplayName: resp.GetDisplayName(), Admin: resp.GetAdmin(), Message: resp.GetMessage(),
	}, nil
}

// Resolvers returns the resolvers among the started plugins.
func (m *Manager) Resolvers() []library.FolderResolver {
	var out []library.FolderResolver
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_RESOLVER) {
		if pl, ok := m.running(id); ok && pl.Resolver() != nil {
			out = append(out, &providers.ResolverPlugin{ID: id, Client: pl.Resolver()})
		}
	}
	return out
}

// IntroProviders returns the intro providers among the started plugins.
func (m *Manager) IntroProviders() []library.IntroProvider {
	var out []library.IntroProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_INTRO_PROVIDER) {
		if pl, ok := m.running(id); ok && pl.Intros() != nil {
			out = append(out, &providers.IntroPlugin{ID: id, Client: pl.Intros()})
		}
	}
	return out
}

// ImageGenerators returns the image generators among the started plugins.
func (m *Manager) ImageGenerators() []library.ImageGenerator {
	var out []library.ImageGenerator
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_IMAGE_GENERATOR) {
		if pl, ok := m.running(id); ok && pl.ImageGenerator() != nil {
			out = append(out, &providers.GeneratorPlugin{ID: id, Client: pl.ImageGenerator()})
		}
	}
	return out
}

// MediaSourceProviders returns the media source providers among the
// started plugins.
func (m *Manager) MediaSourceProviders() []library.MediaSourceProvider {
	var out []library.MediaSourceProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_MEDIA_SOURCE_PROVIDER) {
		if pl, ok := m.running(id); ok && pl.MediaSources() != nil {
			out = append(out, &providers.MediaSourcePlugin{ID: id, Client: pl.MediaSources()})
		}
	}
	return out
}

// StartPasswordReset has a password reset plugin deliver a PIN to a user.
func (m *Manager) StartPasswordReset(ctx context.Context, pluginID string, user core.User, pin string, expires time.Time) error {
	pl, ok := m.running(pluginID)
	if !ok || pl.PasswordReset() == nil {
		return fmt.Errorf("password reset plugin %s: %w", pluginID, core.ErrNotFound)
	}
	_, err := pl.PasswordReset().StartReset(ctx, pluginv1.StartResetRequest_builder{
		UserId: proto.String(user.ID.String()), UserName: proto.String(user.Name), Pin: proto.String(pin), Expires: timestamppb.New(expires),
	}.Build())
	if err != nil {
		return fmt.Errorf("password reset plugin %s: %w", pluginID, err)
	}
	return nil
}

// SceneMappingProvider is a ready scene mapping provider plugin.
type SceneMappingProvider struct {
	ID     string
	Client pluginv1connect.SceneMappingProviderServiceClient
}

// SceneMappingProviders returns the scene mapping providers among the
// ready plugins.
func (m *Manager) SceneMappingProviders() []SceneMappingProvider {
	var out []SceneMappingProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_SCENE_MAPPING_PROVIDER) {
		if pl, ok := m.running(id); ok && pl.SceneMappings() != nil {
			out = append(out, SceneMappingProvider{ID: id, Client: pl.SceneMappings()})
		}
	}
	return out
}

// RatingsProviders returns the ratings providers among the ready plugins.
func (m *Manager) RatingsProviders() []requests.RatingsProvider {
	var out []requests.RatingsProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_RATINGS_PROVIDER) {
		if pl, ok := m.running(id); ok && pl.Ratings() != nil {
			out = append(out, requests.RatingsProvider{ID: id, Client: pl.Ratings()})
		}
	}
	return out
}

// IndexerProviders returns the indexer providers among the ready plugins.
// Their revisions change when they start and are configured.
func (m *Manager) IndexerProviders() []releases.Provider {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []releases.Provider
	for _, e := range m.plugins {
		if e.plugin != nil && e.state == Ready && manifest.HasCapability(e.manifest, pluginv1.Capability_CAPABILITY_INDEXER_PROVIDER) && e.plugin.Indexers() != nil {
			out = append(out, releases.Provider{ID: e.manifest.GetId(), Client: e.plugin.Indexers(), Revision: e.revision})
		}
	}
	return out
}

// DiscoveryProviders returns the video discovery providers among the ready
// plugins. Music discovery plugins (CATEGORY_MUSIC) serve the dedicated
// music surface rather than TMDB-backed movie/series discovery and search.
func (m *Manager) DiscoveryProviders() []requests.DiscoveryProvider {
	var out []requests.DiscoveryProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_DISCOVERY_PROVIDER) {
		if man, ok := m.Manifest(id); ok && man.GetCategory() == pluginv1.Category_CATEGORY_MUSIC {
			continue
		}
		if pl, ok := m.running(id); ok && pl.Discovery() != nil {
			out = append(out, requests.DiscoveryProvider{ID: id, Client: pl.Discovery()})
		}
	}
	return out
}

// DownloadClientProviders returns the download client providers among the
// ready plugins.
func (m *Manager) DownloadClientProviders() []downloads.Provider {
	var out []downloads.Provider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_DOWNLOAD_CLIENT_PROVIDER) {
		if pl, ok := m.running(id); ok && pl.DownloadClients() != nil {
			out = append(out, downloads.Provider{ID: id, Client: pl.DownloadClients()})
		}
	}
	return out
}

// AIGateway returns the ready AI gateway plugin, the first by ID when
// several are, or false when none is.
func (m *Manager) AIGateway() (string, pluginv1connect.AiGatewayServiceClient, bool) {
	ids := m.withCapability(pluginv1.Capability_CAPABILITY_AI_GATEWAY)
	slices.Sort(ids)
	for _, id := range ids {
		if pl, ok := m.running(id); ok && pl.AI() != nil {
			return id, pl.AI(), true
		}
	}
	return "", nil, false
}

// AgentSessions returns the ready plugin keeping conversations with models,
// the first by ID when several are, or false when none is.
func (m *Manager) AgentSessions() (pluginv1connect.AgentSessionServiceClient, bool) {
	ids := m.withCapability(pluginv1.Capability_CAPABILITY_AGENT_SESSION)
	slices.Sort(ids)
	for _, id := range ids {
		if pl, ok := m.running(id); ok && pl.Agents() != nil {
			return pl.Agents(), true
		}
	}
	return nil, false
}

// VoiceSessions returns the ready plugin running voice sessions, the first
// by ID when several are, or false when none is.
func (m *Manager) VoiceSessions() (string, host.Plugin, bool) {
	ids := m.withCapability(pluginv1.Capability_CAPABILITY_VOICE_SESSION)
	slices.Sort(ids)
	for _, id := range ids {
		if pl, ok := m.running(id); ok && pl.VoiceSessions() != nil {
			return id, pl, true
		}
	}
	return "", nil, false
}

// Transcribers returns the started SPEECH_TO_TEXT plugins, by ID.
func (m *Manager) Transcribers() []speech.Plugin {
	ids := m.withCapability(pluginv1.Capability_CAPABILITY_SPEECH_TO_TEXT)
	slices.Sort(ids)
	var out []speech.Plugin
	for _, id := range ids {
		if pl, ok := m.running(id); ok && pl.Speech() != nil {
			out = append(out, speech.Plugin{ID: id, Client: pl.Speech()})
		}
	}
	return out
}

// VisionProvider returns the ready VISION_PROVIDER plugin client, the first by
// ID when several are installed, or nil when none is available.
func (m *Manager) VisionProvider() pluginv1connect.VisionProviderServiceClient {
	ids := m.withCapability(pluginv1.Capability_CAPABILITY_VISION_PROVIDER)
	slices.Sort(ids)
	for _, id := range ids {
		if pl, ok := m.running(id); ok && pl.Vision() != nil {
			return pl.Vision()
		}
	}
	return nil
}

// ChallengeSolvers returns the ready CHALLENGE_SOLVER plugins, by ID.
func (m *Manager) ChallengeSolvers() []proxies.Solver {
	ids := m.withCapability(pluginv1.Capability_CAPABILITY_CHALLENGE_SOLVER)
	slices.Sort(ids)
	var out []proxies.Solver
	for _, id := range ids {
		if pl, ok := m.running(id); ok && pl.ChallengeSolver() != nil {
			out = append(out, proxies.Solver{ID: id, Client: pl.ChallengeSolver()})
		}
	}
	return out
}

// UsesProxies reports whether an installed plugin's configuration takes
// the server's proxies (manifest.OptionsProxies).
func (m *Manager) UsesProxies(id string) bool {
	man, ok := m.Manifest(id)
	return ok && manifest.UsesOptions(man, manifest.OptionsProxies)
}

// ProxyUsers lists the started plugins whose configuration takes the
// server's proxies, by ID.
func (m *Manager) ProxyUsers() []string {
	m.mu.Lock()
	var out []string
	for _, e := range m.plugins {
		if e.plugin != nil && manifest.UsesOptions(e.manifest, manifest.OptionsProxies) {
			out = append(out, e.manifest.GetId())
		}
	}
	m.mu.Unlock()
	slices.Sort(out)
	return out
}

// TitleMetadataProviders returns the metadata providers among the ready
// plugins, for acquisition to find titles by.
func (m *Manager) TitleMetadataProviders() []acquisition.MetadataProvider {
	var out []acquisition.MetadataProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_METADATA_PROVIDER) {
		if pl, ok := m.running(id); ok && pl.Metadata() != nil {
			out = append(out, acquisition.MetadataProvider{ID: id, Client: pl.Metadata(), JAV: m.servesKind(id, core.KindJAV), Images: pl.Images()})
		}
	}
	return out
}

// ListProviders returns the import list providers among the ready
// plugins, with their metadata providers.
func (m *Manager) ListProviders() []acquisition.ListProvider {
	var out []acquisition.ListProvider
	for _, id := range m.withCapability(pluginv1.Capability_CAPABILITY_LIST_PROVIDER) {
		if pl, ok := m.running(id); ok && pl.Lists() != nil {
			out = append(out, acquisition.ListProvider{ID: id, Lists: pl.Lists(), Metadata: pl.Metadata()})
		}
	}
	return out
}

// AccountLinkPlugin is a ready plugin implementing CAPABILITY_ACCOUNT_LINK.
type AccountLinkPlugin struct {
	ID     string
	Name   string
	Client pluginv1connect.AccountLinkServiceClient
}

// AccountLinkPlugins returns the ready plugins implementing CAPABILITY_ACCOUNT_LINK,
// sorted by ID.
func (m *Manager) AccountLinkPlugins() []AccountLinkPlugin {
	ids := m.withCapability(pluginv1.Capability_CAPABILITY_ACCOUNT_LINK)
	slices.Sort(ids)
	var out []AccountLinkPlugin
	for _, id := range ids {
		if pl, ok := m.running(id); ok && pl.AccountLink() != nil {
			name := pl.Manifest().GetName()
			if name == "" {
				name = id
			}
			out = append(out, AccountLinkPlugin{ID: id, Name: name, Client: pl.AccountLink()})
		}
	}
	return out
}

// MusicPlugin is a ready CATEGORY_MUSIC plugin with its online music clients.
type MusicPlugin struct {
	ID           string
	Name         string
	Discovery    pluginv1connect.DiscoveryProviderServiceClient
	MediaSources pluginv1connect.MediaSourceProviderServiceClient
	Lyrics       pluginv1connect.LyricsProviderServiceClient
	Platform     pluginv1connect.MusicPlatformServiceClient
}

// musicPluginOrder puts primary streaming/chart platforms first so charts and
// fallback stream resolution follow a predictable priority.
var musicPluginOrder = map[string]int{
	"dev.mavio.music-qq":           1,
	"dev.mavio.music-netease":      2,
	"dev.mavio.music-youtube":      3,
	"dev.mavio.music-tidal":        4,
	"dev.mavio.music-deezer":       5,
	"dev.mavio.music-apple":        6,
	"dev.mavio.music-spotify":      7,
	"dev.mavio.music-listenbrainz": 8,
	"dev.mavio.music-sources":      9,
	"dev.mavio.lyrics":             10,
}

// MusicPlugins returns the ready CATEGORY_MUSIC plugins (and lyrics plugins)
// ordered by platform priority.
func (m *Manager) MusicPlugins() []MusicPlugin {
	m.mu.Lock()
	var out []MusicPlugin
	for _, e := range m.plugins {
		if e.plugin == nil || e.state != Ready {
			continue
		}
		if e.manifest.GetCategory() != pluginv1.Category_CATEGORY_MUSIC {
			continue
		}
		disc := e.plugin.Discovery()
		media := e.plugin.MediaSources()
		lyr := e.plugin.Lyrics()
		plat := e.plugin.MusicPlatform()
		if disc == nil && media == nil && lyr == nil && plat == nil {
			continue
		}
		id := e.manifest.GetId()
		name := e.manifest.GetName()
		if name == "" {
			name = id
		}
		out = append(out, MusicPlugin{
			ID:           id,
			Name:         name,
			Discovery:    disc,
			MediaSources: media,
			Lyrics:       lyr,
			Platform:     plat,
		})
	}
	m.mu.Unlock()
	slices.SortFunc(out, func(a, b MusicPlugin) int {
		oa, oka := musicPluginOrder[a.ID]
		if !oka {
			oa = 100
		}
		ob, okb := musicPluginOrder[b.ID]
		if !okb {
			ob = 100
		}
		if oa != ob {
			return oa - ob
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return out
}

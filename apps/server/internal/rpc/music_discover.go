package rpc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/music"
	acmusic "github.com/mavioai/mavio/libs/acquire/music"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/metadata"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// MusicDiscoverPlugin is a ready music plugin exposing online discovery,
// playable media source resolution, lyrics lookup, and/or rich platform APIs.
type MusicDiscoverPlugin struct {
	ID           string
	Name         string
	Discovery    pluginv1connect.DiscoveryProviderServiceClient
	MediaSources pluginv1connect.MediaSourceProviderServiceClient
	Lyrics       pluginv1connect.LyricsProviderServiceClient
	Platform     pluginv1connect.MusicPlatformServiceClient
}

// MusicStreamPrefix is the URL prefix of the proxied online music audio stream.
const MusicStreamPrefix = "/music/stream/"

// MusicVideoPrefix is the URL prefix of the proxied online music video stream.
const MusicVideoPrefix = "/music/video/"

const (
	musicStreamGrantTTL         = 2 * time.Hour
	musicPluginCallTimeout      = 10 * time.Second
	musicStreamResolveTimeout   = 35 * time.Second
	musicLyricsCallTimeout      = 10 * time.Second
	musicLyricsPerPluginTimeout = 8 * time.Second
	musicLyricsGraceTimeout     = 600 * time.Millisecond
	musicLyricsBilingualGrace   = 4 * time.Second
	musicLyricsUpgradeGrace     = 900 * time.Millisecond
	musicLyricsCacheTTL         = 30 * time.Minute
	musicLyricsPartialCacheTTL  = 2 * time.Minute
	maxMusicLyricsCache         = 256
	musicCapsCacheTTL           = 5 * time.Minute
	musicDefaultProxyUA         = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	maxMusicStreamGrantsMap     = 512
)

type cachedOnlineLyrics struct {
	resp      *libraryv1.GetLyricsResponse
	expiresAt time.Time
}

type lyricsFlightEntry struct {
	done chan struct{}
	resp *libraryv1.GetLyricsResponse
}

type cachedPluginCaps struct {
	caps      *pluginv1.MusicPlatformCapabilities
	expiresAt time.Time
}

type cachedMVBrowse struct {
	resp      *musicv1.ListOnlineMusicVideosResponse
	expiresAt time.Time
}

type musicStreamGrant struct {
	userKey   string
	pluginID  string
	targetURL string
	userAgent string
	headers   map[string]string
	buffer    *musicStreamBuffer
	expiresAt time.Time
}

type streamPluginContextKey struct{}

func withStreamPlugin(ctx context.Context, pluginID string) context.Context {
	if pluginID == "" {
		return ctx
	}
	return context.WithValue(ctx, streamPluginContextKey{}, pluginID)
}

// StreamPluginFromRequest returns the music plugin ID associated with an
// upstream audio stream request, or "" if none was set.
func StreamPluginFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	pid, _ := r.Context().Value(streamPluginContextKey{}).(string)
	return pid
}

type musicStreamTransport struct {
	base     http.RoundTripper
	mu       sync.RWMutex
	useProxy func(ctx context.Context, pluginID string) bool
	proxyRT  http.RoundTripper
}

func (t *musicStreamTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.mu.RLock()
	useProxy := t.useProxy
	proxyRT := t.proxyRT
	t.mu.RUnlock()
	if proxyRT != nil && useProxy != nil {
		if pid := StreamPluginFromRequest(r); pid != "" && useProxy(r.Context(), pid) {
			return proxyRT.RoundTrip(r)
		}
	}
	return t.base.RoundTrip(r)
}

// MusicDiscoverService implements mavio.music.v1.MusicDiscoverService and
// serves short-lived proxied audio streams for online tracks.
type MusicDiscoverService struct {
	plugins           func() []MusicDiscoverPlugin
	store             core.Store
	storages          *library.Storages
	matcher           *music.LibraryMatcher
	httpClient        *http.Client
	tintClient        *http.Client
	streamRT          *musicStreamTransport
	allowPrivateHosts bool
	now               func() time.Time
	notifyJob         func()
	wakeProbe         func()

	mu                sync.Mutex
	cache             *musicStreamCache
	grants            map[string]musicStreamGrant
	bufOrder          []string
	inFlight          map[string]*musicStreamBuffer // cacheKey -> active download buffer
	activeUserGrant   map[string]string             // userKey -> active play grant token
	prefetchUserGrant map[string]string             // userKey -> next-track prefetch grant token
	userPlaySeq       map[string]uint64             // userKey -> monotonic play ResolveOnlineTrack arrival seq
	userPrefetchSeq   map[string]uint64             // userKey -> monotonic prefetch ResolveOnlineTrack arrival seq
	activeUserSeq     map[string]uint64             // userKey -> seq that registered activeUserGrant
	prefetchUserSeq   map[string]uint64             // userKey -> seq that registered prefetchUserGrant
	caps              map[string]cachedPluginCaps
	homeCache         map[string]cachedMusicHome
	mvBrowseCache     map[string]cachedMVBrowse
	tints             map[string]coverRGB
	lyricsCache       map[string]cachedOnlineLyrics
	lyricsFlight      map[string]*lyricsFlightEntry
	videoGrants       map[string]*musicVideoGrant
	deviceVideoGrants map[string][]string // userDeviceKey -> active video grant tokens (max 3)
	ffmpegPath        string
}

var _ musicv1connect.MusicDiscoverServiceHandler = (*MusicDiscoverService)(nil)

// NewMusicDiscoverService returns a MusicDiscoverService backed by plugins and
// an optional store (used to detect local lossless copies of online tracks).
func NewMusicDiscoverService(plugins func() []MusicDiscoverPlugin, store ...core.Store) *MusicDiscoverService {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 15 * time.Second
	// Force HTTP/1.1 via http.Protocols (and clear any cloned TLSClientConfig
	// whose NextProtos may already include "h2" from http.DefaultTransport) so
	// HTTPS CDNs like m701.music.126.net negotiate HTTP/1.1 cleanly rather than
	// sending an HTTP/2 SETTINGS frame over an HTTP/1.x parser, while still
	// preventing HTTP/2 multiplexing on per-connection throttled CDNs.
	var protos http.Protocols
	protos.SetHTTP1(true)
	transport.Protocols = &protos
	transport.TLSClientConfig = nil
	transport.MaxIdleConnsPerHost = 16
	var st core.Store
	if len(store) > 0 {
		st = store[0]
	}
	svc := &MusicDiscoverService{
		plugins:           plugins,
		store:             st,
		matcher:           music.NewLibraryMatcher(st),
		now:               time.Now,
		grants:            make(map[string]musicStreamGrant),
		inFlight:          make(map[string]*musicStreamBuffer),
		activeUserGrant:   make(map[string]string),
		prefetchUserGrant: make(map[string]string),
		userPlaySeq:       make(map[string]uint64),
		userPrefetchSeq:   make(map[string]uint64),
		activeUserSeq:     make(map[string]uint64),
		prefetchUserSeq:   make(map[string]uint64),
		caps:              make(map[string]cachedPluginCaps),
		homeCache:         make(map[string]cachedMusicHome),
		mvBrowseCache:     make(map[string]cachedMVBrowse),
		videoGrants:       make(map[string]*musicVideoGrant),
		deviceVideoGrants: make(map[string][]string),
		ffmpegPath:        "ffmpeg",
	}
	transport.DialContext = safeMusicDialContext(&svc.allowPrivateHosts)
	streamRT := &musicStreamTransport{base: transport}
	svc.streamRT = streamRT
	svc.httpClient = &http.Client{
		Transport:     streamRT,
		CheckRedirect: safeMusicCheckRedirect(&svc.allowPrivateHosts, 10),
	}
	tintTransport := http.DefaultTransport.(*http.Transport).Clone()
	tintTransport.DialContext = safeMusicDialContext(&svc.allowPrivateHosts)
	svc.tintClient = &http.Client{
		Timeout:       coverTintTimeout,
		Transport:     tintTransport,
		CheckRedirect: safeMusicCheckRedirect(&svc.allowPrivateHosts, 5),
	}
	return svc
}

// allowLoopbackForTest enables connecting to loopback httptest servers in unit tests.
func (s *MusicDiscoverService) allowLoopbackForTest() {
	s.allowPrivateHosts = true
}

// SetProxyTransport routes upstream audio fetches for plugins configured with a
// proxy through proxyRT so IP-locked stream URLs (e.g. YouTube googlevideo.com)
// leave from the same egress IP as the plugin that resolved them.
func (s *MusicDiscoverService) SetProxyTransport(useProxy func(ctx context.Context, pluginID string) bool, proxyRT http.RoundTripper) {
	if s.streamRT == nil {
		return
	}
	s.streamRT.mu.Lock()
	s.streamRT.useProxy = useProxy
	s.streamRT.proxyRT = proxyRT
	s.streamRT.mu.Unlock()
}

// SetFFmpegPath configures the ffmpeg binary used for optional on-demand
// split-DASH remuxing and audio-only demuxing of online MVs.
func (s *MusicDiscoverService) SetFFmpegPath(p string) {
	if strings.TrimSpace(p) == "" {
		return
	}
	s.mu.Lock()
	s.ffmpegPath = strings.TrimSpace(p)
	s.mu.Unlock()
}

// SetJobNotifier registers a callback that wakes background workers when
// ArchiveOnlineMusic enqueues a new music.archive job.
func (s *MusicDiscoverService) SetJobNotifier(fn func()) {
	s.mu.Lock()
	s.notifyJob = fn
	s.mu.Unlock()
}

// SetStorages configures the storage registry used by RunArchiveJob so tracks
// can be archived cleanly to both local folders and rclone cloud remotes.
func (s *MusicDiscoverService) SetStorages(st *library.Storages) {
	s.storages = st
}

// SetProbeNotifier registers a callback waking the media.probe worker after an
// archive finishes writing a new audio file.
func (s *MusicDiscoverService) SetProbeNotifier(fn func()) {
	s.wakeProbe = fn
}

// SetCacheDir enables the persistent LRU audio stream cache (modeled on
// mygo-music) in dir with a limitBytes budget (default 2 GiB when <= 0).
func (s *MusicDiscoverService) SetCacheDir(dir string, limitBytes int64) {
	if limitBytes <= 0 {
		limitBytes = defaultMusicCacheLimit
	}
	cache := newMusicStreamCache(dir, limitBytes)
	s.mu.Lock()
	s.cache = cache
	s.mu.Unlock()
}

// Close cancels any active online audio download buffers and removes their temp files.
func (s *MusicDiscoverService) Close() {
	s.mu.Lock()
	var bufs []*musicStreamBuffer
	for _, g := range s.grants {
		if g.buffer != nil {
			bufs = append(bufs, g.buffer)
		}
	}
	var vGrants []*musicVideoGrant
	for _, vg := range s.videoGrants {
		vGrants = append(vGrants, vg)
	}
	clear(s.grants)
	clear(s.videoGrants)
	clear(s.deviceVideoGrants)
	clear(s.inFlight)
	clear(s.activeUserGrant)
	clear(s.prefetchUserGrant)
	clear(s.userPlaySeq)
	clear(s.userPrefetchSeq)
	clear(s.activeUserSeq)
	clear(s.prefetchUserSeq)
	s.bufOrder = nil
	s.mu.Unlock()
	for _, b := range bufs {
		b.Close()
	}
	for _, vg := range vGrants {
		vg.revoke()
	}
}

func (s *MusicDiscoverService) pluginCaps(ctx context.Context, pl MusicDiscoverPlugin) *pluginv1.MusicPlatformCapabilities {
	if pl.Platform == nil {
		return nil
	}
	now := s.now()
	s.mu.Lock()
	if entry, ok := s.caps[pl.ID]; ok && now.Before(entry.expiresAt) {
		s.mu.Unlock()
		return entry.caps
	}
	s.mu.Unlock()

	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	resp, err := pl.Platform.GetMusicCapabilities(pctx, &pluginv1.GetMusicCapabilitiesRequest{})
	if err != nil || resp == nil {
		return nil
	}
	caps := resp.GetCapabilities()
	s.mu.Lock()
	s.caps[pl.ID] = cachedPluginCaps{caps: caps, expiresAt: now.Add(musicCapsCacheTTL)}
	s.mu.Unlock()
	return caps
}

func (s *MusicDiscoverService) allPlugins() []MusicDiscoverPlugin {
	if s.plugins == nil {
		return nil
	}
	return s.plugins()
}

func (s *MusicDiscoverService) findPlugin(id string) (MusicDiscoverPlugin, bool) {
	for _, pl := range s.allPlugins() {
		if pl.ID == id {
			return pl, true
		}
	}
	return MusicDiscoverPlugin{}, false
}

// ListMusicCatalogs returns whether online music plugins are active and every
// chart/discovery catalog they publish.
func (s *MusicDiscoverService) ListMusicCatalogs(ctx context.Context, req *musicv1.ListMusicCatalogsRequest) (*musicv1.ListMusicCatalogsResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pls := s.allPlugins()
	var discoveryPlugins []MusicDiscoverPlugin
	for _, pl := range pls {
		if pl.Discovery != nil {
			discoveryPlugins = append(discoveryPlugins, pl)
		}
	}
	if len(discoveryPlugins) == 0 {
		return musicv1.ListMusicCatalogsResponse_builder{
			Available: proto.Bool(len(pls) > 0),
		}.Build(), nil
	}

	lang := strings.TrimSpace(req.GetLanguage())
	perPlugin := make([][]*musicv1.MusicCatalog, len(discoveryPlugins))
	var g errgroup.Group
	g.SetLimit(6)
	for i, pl := range discoveryPlugins {
		g.Go(func() error {
			pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
			defer cancel()
			resp, err := pl.Discovery.ListCatalogs(pctx, pluginv1.ListCatalogsRequest_builder{
				Language: proto.String(lang),
			}.Build())
			if err != nil {
				slog.WarnContext(ctx, "list music catalogs", "plugin", pl.ID, "err", err)
				return nil
			}
			cats := make([]*musicv1.MusicCatalog, 0, len(resp.GetCatalogs()))
			for _, c := range resp.GetCatalogs() {
				catID := c.GetId()
				cats = append(cats, musicv1.MusicCatalog_builder{
					Id:         proto.String(pl.ID + ":" + catID),
					PluginId:   proto.String(pl.ID),
					PluginName: proto.String(localizedMusicPluginName(pl.ID, pl.Name, lang)),
					CatalogId:  proto.String(catID),
					Name:       proto.String(localizedMusicCatalogName(catID, c.GetName(), lang)),
				}.Build())
			}
			perPlugin[i] = cats
			return nil
		})
	}
	_ = g.Wait()

	var all []*musicv1.MusicCatalog
	for _, cats := range perPlugin {
		all = append(all, cats...)
	}
	return musicv1.ListMusicCatalogsResponse_builder{
		Available: proto.Bool(true),
		Catalogs:  all,
	}.Build(), nil
}

// BrowseMusicCatalog fetches one chart or discovery catalog from a music plugin.
func (s *MusicDiscoverService) BrowseMusicCatalog(ctx context.Context, req *musicv1.BrowseMusicCatalogRequest) (*musicv1.BrowseMusicCatalogResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Discovery == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q is not available", req.GetPluginId())
	}
	lang := strings.TrimSpace(req.GetLanguage())
	page := max(req.GetPage(), 1)
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Discovery.Discover(pctx, pluginv1.DiscoverRequest_builder{
		Catalog:  proto.String(req.GetCatalogId()),
		Language: proto.String(lang),
		Page:     proto.Int32(page),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pluginName := localizedMusicPluginName(pl.ID, pl.Name, lang)
	tracks := make([]*musicv1.OnlineMusicTrack, 0, len(resp.GetTitles()))
	for _, t := range resp.GetTitles() {
		if tr := discoveredTitleToOnlineTrack(pl.ID, pluginName, t); tr != nil {
			tracks = append(tracks, tr)
		}
	}
	s.annotateLocalMatches(ctx, tracks)
	cat := musicv1.MusicCatalog_builder{
		Id:         proto.String(pl.ID + ":" + req.GetCatalogId()),
		PluginId:   proto.String(pl.ID),
		PluginName: proto.String(pluginName),
		CatalogId:  proto.String(req.GetCatalogId()),
		Name:       proto.String(localizedMusicCatalogName(req.GetCatalogId(), req.GetCatalogId(), lang)),
	}.Build()
	respPage := resp.GetPage()
	if respPage <= 0 {
		respPage = page
	}
	totalPages := resp.GetTotalPages()
	if totalPages <= 0 {
		totalPages = 1
	}
	return musicv1.BrowseMusicCatalogResponse_builder{
		Catalog:    cat,
		Tracks:     tracks,
		Page:       proto.Int32(respPage),
		TotalPages: proto.Int32(totalPages),
	}.Build(), nil
}

// SearchOnlineMusic fans out a live track search across all ready music
// discovery plugins (or one plugin when plugin_id is set) and interleaves hits.
func (s *MusicDiscoverService) SearchOnlineMusic(ctx context.Context, req *musicv1.SearchOnlineMusicRequest) (*musicv1.SearchOnlineMusicResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	query := strings.TrimSpace(req.GetQuery())
	if query == "" {
		return &musicv1.SearchOnlineMusicResponse{}, nil
	}
	filterPlugin := strings.TrimSpace(req.GetPluginId())
	lang := strings.TrimSpace(req.GetLanguage())

	var targets []MusicDiscoverPlugin
	for _, pl := range s.allPlugins() {
		if pl.Discovery == nil {
			continue
		}
		if filterPlugin != "" && pl.ID != filterPlugin {
			continue
		}
		targets = append(targets, pl)
	}
	if len(targets) == 0 {
		return &musicv1.SearchOnlineMusicResponse{}, nil
	}

	perPlugin := make([][]*musicv1.OnlineMusicTrack, len(targets))
	var g errgroup.Group
	g.SetLimit(6)
	for i, pl := range targets {
		g.Go(func() error {
			pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			resp, err := pl.Discovery.SearchTitles(pctx, pluginv1.SearchTitlesRequest_builder{
				Query:    proto.String(query),
				Language: proto.String(lang),
				Page:     proto.Int32(1),
			}.Build())
			if err != nil {
				slog.WarnContext(ctx, "search online music", "plugin", pl.ID, "query", query, "err", err)
				return nil
			}
			pluginName := localizedMusicPluginName(pl.ID, pl.Name, lang)
			var tracks []*musicv1.OnlineMusicTrack
			for _, t := range resp.GetTitles() {
				if tr := discoveredTitleToOnlineTrack(pl.ID, pluginName, t); tr != nil {
					tracks = append(tracks, tr)
				}
			}
			perPlugin[i] = tracks
			return nil
		})
	}
	_ = g.Wait()

	merged := interleaveTracks(perPlugin)
	s.annotateLocalMatches(ctx, merged)
	return musicv1.SearchOnlineMusicResponse_builder{
		Tracks: merged,
	}.Build(), nil
}

// GetOnlineMusicHome aggregates structured Discover sections (daily picks,
// recommended playlists, new albums, radio stations) across ready music
// platform plugins.
type cachedMusicHome struct {
	sections  []*musicv1.OnlineMusicSection
	fetchedAt time.Time
}

const musicHomeCacheTTL = 5 * time.Minute

func cloneMusicSections(in []*musicv1.OnlineMusicSection) []*musicv1.OnlineMusicSection {
	out := make([]*musicv1.OnlineMusicSection, len(in))
	for i, s := range in {
		out[i] = proto.CloneOf(s)
	}
	return out
}

func (s *MusicDiscoverService) GetOnlineMusicHome(ctx context.Context, req *musicv1.GetOnlineMusicHomeRequest) (*musicv1.GetOnlineMusicHomeResponse, error) {
	pr, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pls := s.allPlugins()
	lang := strings.TrimSpace(req.GetLanguage())
	filterPlugin := strings.TrimSpace(req.GetPluginId())

	var activePlugins []MusicDiscoverPlugin
	var targets []MusicDiscoverPlugin
	for _, pl := range pls {
		if pl.Platform == nil {
			continue
		}
		activePlugins = append(activePlugins, pl)
		if filterPlugin == "" || filterPlugin == pl.ID {
			targets = append(targets, pl)
		}
	}

	// Query self-declared capabilities from every active music plugin in parallel.
	platforms := make([]*musicv1.OnlineMusicPlatform, len(activePlugins))
	var cg errgroup.Group
	cg.SetLimit(6)
	for i, pl := range activePlugins {
		cg.Go(func() error {
			caps := s.pluginCaps(ctx, pl)
			b := musicv1.OnlineMusicPlatform_builder{
				PluginId: proto.String(pl.ID),
				Name:     proto.String(localizedMusicPluginName(pl.ID, pl.Name, lang)),
			}
			if caps != nil {
				anyFav := caps.GetLikeTrack() || caps.GetSaveAlbum() || caps.GetFollowArtist() || caps.GetSavePlaylist()
				b.SupportsComments = proto.Bool(caps.GetComments())
				b.SupportsFavorites = proto.Bool(anyFav)
				b.SupportsUserLibrary = proto.Bool(caps.GetUserLibrary())
				b.SupportsBrowse = proto.Bool(caps.GetBrowse())
				b.SupportsLikeTrack = proto.Bool(caps.GetLikeTrack())
				b.SupportsSaveAlbum = proto.Bool(caps.GetSaveAlbum())
				b.SupportsFollowArtist = proto.Bool(caps.GetFollowArtist())
				b.SupportsSavePlaylist = proto.Bool(caps.GetSavePlaylist())
				b.SupportsManagePlaylists = proto.Bool(caps.GetManagePlaylists())
				b.SupportsPostComment = proto.Bool(caps.GetPostComment())
				b.SupportsLikeComment = proto.Bool(caps.GetLikeComment())
				b.SearchKinds = caps.GetSearchKinds()
				b.SupportsDailyPicks = proto.Bool(caps.GetDailyPicks())
				b.SupportsStations = proto.Bool(caps.GetStations())
				b.SupportsAlbum = proto.Bool(caps.GetAlbum())
				b.SupportsArtist = proto.Bool(caps.GetArtist())
				b.SupportsPlaylist = proto.Bool(caps.GetPlaylist())
				b.SupportsMusicVideo = proto.Bool(caps.GetMusicVideo())
			}
			platforms[i] = b.Build()
			return nil
		})
	}
	_ = cg.Wait()

	if len(targets) == 0 {
		return musicv1.GetOnlineMusicHomeResponse_builder{
			Available: proto.Bool(len(pls) > 0),
			Platforms: platforms,
		}.Build(), nil
	}

	perPlugin := make([][]*musicv1.OnlineMusicSection, len(targets))
	userCacheScope := pr.User.ID.String()
	var g errgroup.Group
	g.SetLimit(6)
	for i, pl := range targets {
		g.Go(func() error {
			cacheKey := userCacheScope + "|" + pl.ID + "|" + lang
			s.mu.Lock()
			if hit, ok := s.homeCache[cacheKey]; ok && s.now().Sub(hit.fetchedAt) < musicHomeCacheTTL {
				s.mu.Unlock()
				perPlugin[i] = cloneMusicSections(hit.sections)
				return nil
			}
			s.mu.Unlock()

			pctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			resp, err := pl.Platform.GetMusicHome(pctx, pluginv1.GetMusicHomeRequest_builder{
				Language: proto.String(lang),
			}.Build())
			if err != nil {
				slog.WarnContext(ctx, "get music home", "plugin", pl.ID, "err", err)
				return nil
			}
			plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
			extKey := defaultExtKeyForPlugin(pl.ID)
			var secs []*musicv1.OnlineMusicSection
			for _, sec := range resp.GetSections() {
				secs = append(secs, convertMusicSection(pl.ID, plName, extKey, sec))
			}
			if len(secs) > 0 {
				s.mu.Lock()
				if s.homeCache == nil {
					s.homeCache = make(map[string]cachedMusicHome)
				}
				if len(s.homeCache) >= 256 {
					clear(s.homeCache)
				}
				s.homeCache[cacheKey] = cachedMusicHome{
					sections:  cloneMusicSections(secs),
					fetchedAt: s.now(),
				}
				s.mu.Unlock()
			}
			perPlugin[i] = secs
			return nil
		})
	}
	_ = g.Wait()

	// Hide personal-only platforms (e.g. ListenBrainz) from the platform bar
	// when the user has not linked an account and no personal sections exist.
	hasSections := make(map[string]bool, len(targets))
	for i, pl := range targets {
		if len(perPlugin[i]) > 0 {
			hasSections[pl.ID] = true
		}
	}
	if filterPlugin == "" {
		visiblePlatforms := make([]*musicv1.OnlineMusicPlatform, 0, len(platforms))
		for _, pf := range platforms {
			if pf.GetPluginId() == "dev.mavio.music-listenbrainz" && !hasSections[pf.GetPluginId()] {
				continue
			}
			visiblePlatforms = append(visiblePlatforms, pf)
		}
		platforms = visiblePlatforms
	}

	// Organize sections by kind: daily_picks -> playlists -> albums -> music_videos -> stations -> links -> artists -> tracks.
	kindOrder := []string{"daily_picks", "playlists", "albums", "music_videos", "stations", "links", "artists", "tracks"}
	var ordered []*musicv1.OnlineMusicSection
	for _, wantKind := range kindOrder {
		for _, list := range perPlugin {
			for _, sec := range list {
				if sec.GetKind() == wantKind {
					ordered = append(ordered, sec)
				}
			}
		}
	}
	// Annotate local matches for track sections.
	var allTracks []*musicv1.OnlineMusicTrack
	for _, sec := range ordered {
		allTracks = append(allTracks, sec.GetTracks()...)
	}
	s.annotateLocalMatches(ctx, allTracks)

	return musicv1.GetOnlineMusicHomeResponse_builder{
		Available: proto.Bool(true),
		Platforms: platforms,
		Sections:  ordered,
	}.Build(), nil
}

// SearchOnlineMusicRich runs a multi-kind search (tracks, albums, artists,
// playlists) across all ready music platforms or a specific plugin.
func (s *MusicDiscoverService) SearchOnlineMusicRich(ctx context.Context, req *musicv1.SearchOnlineMusicRichRequest) (*musicv1.SearchOnlineMusicRichResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &musicv1.SearchOnlineMusicRichResponse{}, nil
	}
	filterPlugin := strings.TrimSpace(req.GetPluginId())
	lang := strings.TrimSpace(req.GetLanguage())
	kind := strings.TrimSpace(req.GetKind())
	if kind == "" {
		kind = "all"
	}
	limit := req.GetLimit()
	if limit <= 0 {
		limit = 20
	}

	var targets []MusicDiscoverPlugin
	for _, pl := range s.allPlugins() {
		if pl.Platform == nil {
			continue
		}
		if filterPlugin != "" && pl.ID != filterPlugin {
			continue
		}
		targets = append(targets, pl)
	}
	if len(targets) == 0 {
		return &musicv1.SearchOnlineMusicRichResponse{}, nil
	}

	trackLists := make([][]*musicv1.OnlineMusicTrack, len(targets))
	albumLists := make([][]*musicv1.OnlineMusicAlbum, len(targets))
	artistLists := make([][]*musicv1.OnlineMusicArtist, len(targets))
	playlistLists := make([][]*musicv1.OnlineMusicPlaylist, len(targets))
	videoLists := make([][]*musicv1.OnlineMusicVideo, len(targets))
	var hasMore bool
	var mu sync.Mutex

	var g errgroup.Group
	g.SetLimit(6)
	for i, pl := range targets {
		g.Go(func() error {
			pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			resp, err := pl.Platform.SearchMusicPlatform(pctx, pluginv1.SearchMusicPlatformRequest_builder{
				Query:    proto.String(q),
				Kind:     proto.String(kind),
				Offset:   proto.Int32(req.GetOffset()),
				Limit:    proto.Int32(limit),
				Language: proto.String(lang),
			}.Build())
			if err != nil {
				slog.WarnContext(ctx, "search music platform", "plugin", pl.ID, "query", q, "err", err)
				return nil
			}
			plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
			extKey := defaultExtKeyForPlugin(pl.ID)
			for _, tr := range resp.GetTracks() {
				trackLists[i] = append(trackLists[i], convertMusicTrack(pl.ID, plName, extKey, tr))
			}
			for _, a := range resp.GetAlbums() {
				albumLists[i] = append(albumLists[i], convertMusicAlbum(pl.ID, plName, a))
			}
			for _, ar := range resp.GetArtists() {
				artistLists[i] = append(artistLists[i], convertMusicArtist(pl.ID, plName, ar))
			}
			for _, p := range resp.GetPlaylists() {
				playlistLists[i] = append(playlistLists[i], convertMusicPlaylist(pl.ID, plName, p))
			}
			for _, v := range resp.GetVideos() {
				if cv := convertMusicVideo(pl.ID, plName, v); cv != nil {
					videoLists[i] = append(videoLists[i], cv)
				}
			}
			if resp.GetHasMore() {
				mu.Lock()
				hasMore = true
				mu.Unlock()
			}
			return nil
		})
	}
	_ = g.Wait()

	tracks := interleaveTracks(trackLists)
	s.annotateLocalMatches(ctx, tracks)
	videos := interleaveSlice(videoLists, func(v *musicv1.OnlineMusicVideo) string { return v.GetPluginId() + ":" + v.GetMvId() })
	s.annotateLocalVideoMatches(ctx, videos)

	return musicv1.SearchOnlineMusicRichResponse_builder{
		Tracks:    tracks,
		Albums:    interleaveSlice(albumLists, func(a *musicv1.OnlineMusicAlbum) string { return a.GetPluginId() + ":" + a.GetId() }),
		Artists:   interleaveSlice(artistLists, func(a *musicv1.OnlineMusicArtist) string { return a.GetPluginId() + ":" + a.GetId() }),
		Playlists: interleaveSlice(playlistLists, func(p *musicv1.OnlineMusicPlaylist) string { return p.GetPluginId() + ":" + p.GetId() }),
		Videos:    videos,
		HasMore:   proto.Bool(hasMore),
	}.Build(), nil
}

// GetOnlineAlbum fetches full album details and tracklist from a music plugin.
func (s *MusicDiscoverService) GetOnlineAlbum(ctx context.Context, req *musicv1.GetOnlineAlbumRequest) (*musicv1.GetOnlineAlbumResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support album pages", req.GetPluginId())
	}
	lang := strings.TrimSpace(req.GetLanguage())
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.GetMusicAlbum(pctx, pluginv1.GetMusicAlbumRequest_builder{
		AlbumId:  proto.String(req.GetAlbumId()),
		Language: proto.String(lang),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
	extKey := defaultExtKeyForPlugin(pl.ID)
	tracks := make([]*musicv1.OnlineMusicTrack, 0, len(resp.GetTracks()))
	for _, tr := range resp.GetTracks() {
		tracks = append(tracks, convertMusicTrack(pl.ID, plName, extKey, tr))
	}
	s.annotateLocalMatches(ctx, tracks)
	return musicv1.GetOnlineAlbumResponse_builder{
		Album:  convertMusicAlbum(pl.ID, plName, resp.GetAlbum()),
		Tracks: tracks,
	}.Build(), nil
}

// GetOnlineArtist fetches artist bio, top songs, and albums from a music plugin.
func (s *MusicDiscoverService) GetOnlineArtist(ctx context.Context, req *musicv1.GetOnlineArtistRequest) (*musicv1.GetOnlineArtistResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support artist pages", req.GetPluginId())
	}
	lang := strings.TrimSpace(req.GetLanguage())
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.GetMusicArtist(pctx, pluginv1.GetMusicArtistRequest_builder{
		ArtistId: proto.String(req.GetArtistId()),
		Language: proto.String(lang),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
	extKey := defaultExtKeyForPlugin(pl.ID)
	tracks := make([]*musicv1.OnlineMusicTrack, 0, len(resp.GetTracks()))
	for _, tr := range resp.GetTracks() {
		tracks = append(tracks, convertMusicTrack(pl.ID, plName, extKey, tr))
	}
	s.annotateLocalMatches(ctx, tracks)
	albums := make([]*musicv1.OnlineMusicAlbum, 0, len(resp.GetAlbums()))
	for _, a := range resp.GetAlbums() {
		albums = append(albums, convertMusicAlbum(pl.ID, plName, a))
	}
	var videos []*musicv1.OnlineMusicVideo
	for _, v := range resp.GetVideos() {
		if cv := convertMusicVideo(pl.ID, plName, v); cv != nil {
			videos = append(videos, cv)
		}
	}
	if len(videos) == 0 {
		if caps := s.pluginCaps(ctx, pl); caps != nil && caps.GetMusicVideo() {
			if mvResp, merr := pl.Platform.GetMusicVideos(pctx, pluginv1.GetMusicVideosRequest_builder{
				ArtistId: proto.String(req.GetArtistId()),
				Limit:    proto.Int32(20),
				Language: proto.String(lang),
			}.Build()); merr == nil {
				for _, v := range mvResp.GetVideos() {
					if cv := convertMusicVideo(pl.ID, plName, v); cv != nil {
						videos = append(videos, cv)
					}
				}
			}
		}
	}
	videos = s.mergeLocalArtistVideos(ctx, resp.GetArtist().GetName(), videos)
	return musicv1.GetOnlineArtistResponse_builder{
		Artist: convertMusicArtist(pl.ID, plName, resp.GetArtist()),
		Tracks: tracks,
		Albums: albums,
		Videos: videos,
	}.Build(), nil
}

// GetOnlinePlaylist fetches a playlist and all of its tracks from a music plugin.
func (s *MusicDiscoverService) GetOnlinePlaylist(ctx context.Context, req *musicv1.GetOnlinePlaylistRequest) (*musicv1.GetOnlinePlaylistResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support playlists", req.GetPluginId())
	}
	lang := strings.TrimSpace(req.GetLanguage())
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.GetMusicPlaylist(pctx, pluginv1.GetMusicPlaylistRequest_builder{
		PlaylistId: proto.String(req.GetPlaylistId()),
		Language:   proto.String(lang),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
	extKey := defaultExtKeyForPlugin(pl.ID)
	tracks := make([]*musicv1.OnlineMusicTrack, 0, len(resp.GetTracks()))
	for _, tr := range resp.GetTracks() {
		tracks = append(tracks, convertMusicTrack(pl.ID, plName, extKey, tr))
	}
	s.annotateLocalMatches(ctx, tracks)
	return musicv1.GetOnlinePlaylistResponse_builder{
		Playlist: convertMusicPlaylist(pl.ID, plName, resp.GetPlaylist()),
		Tracks:   tracks,
	}.Build(), nil
}

// GetOnlineUserLibrary aggregates liked tracks, user playlists, saved playlists,
// and saved albums across the user's linked music platform accounts.
func (s *MusicDiscoverService) GetOnlineUserLibrary(ctx context.Context, req *musicv1.GetOnlineUserLibraryRequest) (*musicv1.GetOnlineUserLibraryResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	filterPlugin := strings.TrimSpace(req.GetPluginId())
	lang := strings.TrimSpace(req.GetLanguage())

	var targets []MusicDiscoverPlugin
	for _, pl := range s.allPlugins() {
		if pl.Platform == nil {
			continue
		}
		if filterPlugin != "" && pl.ID != filterPlugin {
			continue
		}
		targets = append(targets, pl)
	}

	type libChunk struct {
		liked  []*musicv1.OnlineMusicTrack
		mine   []*musicv1.OnlineMusicPlaylist
		saved  []*musicv1.OnlineMusicPlaylist
		albums []*musicv1.OnlineMusicAlbum
		recent []*musicv1.OnlineMusicTrack
	}
	chunks := make([]libChunk, len(targets))
	var g errgroup.Group
	g.SetLimit(6)
	for i, pl := range targets {
		g.Go(func() error {
			pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			resp, err := pl.Platform.GetMusicUserLibrary(pctx, pluginv1.GetMusicUserLibraryRequest_builder{
				Language: proto.String(lang),
			}.Build())
			if err != nil || !resp.GetSignedIn() {
				return nil
			}
			plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
			extKey := defaultExtKeyForPlugin(pl.ID)
			var c libChunk
			for _, tr := range resp.GetLikedTracks() {
				c.liked = append(c.liked, convertMusicTrack(pl.ID, plName, extKey, tr))
			}
			for _, p := range resp.GetMyPlaylists() {
				c.mine = append(c.mine, convertMusicPlaylist(pl.ID, plName, p))
			}
			for _, p := range resp.GetSavedPlaylists() {
				c.saved = append(c.saved, convertMusicPlaylist(pl.ID, plName, p))
			}
			for _, a := range resp.GetSavedAlbums() {
				c.albums = append(c.albums, convertMusicAlbum(pl.ID, plName, a))
			}
			for _, tr := range resp.GetRecentTracks() {
				c.recent = append(c.recent, convertMusicTrack(pl.ID, plName, extKey, tr))
			}
			chunks[i] = c
			return nil
		})
	}
	_ = g.Wait()

	out := musicv1.GetOnlineUserLibraryResponse_builder{}
	for _, c := range chunks {
		out.LikedTracks = append(out.LikedTracks, c.liked...)
		out.MyPlaylists = append(out.MyPlaylists, c.mine...)
		out.SavedPlaylists = append(out.SavedPlaylists, c.saved...)
		out.SavedAlbums = append(out.SavedAlbums, c.albums...)
		out.RecentTracks = append(out.RecentTracks, c.recent...)
	}
	s.annotateLocalMatches(ctx, out.LikedTracks)
	s.annotateLocalMatches(ctx, out.RecentTracks)
	return out.Build(), nil
}

// GetOnlineStationTracks fetches the next batch of tracks for a streaming radio
// station or Personal FM.
func (s *MusicDiscoverService) GetOnlineStationTracks(ctx context.Context, req *musicv1.GetOnlineStationTracksRequest) (*musicv1.GetOnlineStationTracksResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support stations", req.GetPluginId())
	}
	lang := strings.TrimSpace(req.GetLanguage())
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.GetMusicStationTracks(pctx, pluginv1.GetMusicStationTracksRequest_builder{
		StationId: proto.String(req.GetStationId()),
		Language:  proto.String(lang),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
	extKey := defaultExtKeyForPlugin(pl.ID)
	tracks := make([]*musicv1.OnlineMusicTrack, 0, len(resp.GetTracks()))
	for _, tr := range resp.GetTracks() {
		tracks = append(tracks, convertMusicTrack(pl.ID, plName, extKey, tr))
	}
	s.annotateLocalMatches(ctx, tracks)
	return musicv1.GetOnlineStationTracksResponse_builder{
		Station: convertMusicStation(pl.ID, plName, resp.GetStation()),
		Tracks:  tracks,
	}.Build(), nil
}

// GetOnlineTrackComments returns hot and recent comments for a track from its
// streaming platform.
func mapPluginComments(in []*pluginv1.MusicComment) []*musicv1.OnlineTrackComment {
	out := make([]*musicv1.OnlineTrackComment, 0, len(in))
	for _, c := range in {
		out = append(out, musicv1.OnlineTrackComment_builder{
			Id:        proto.String(c.GetId()),
			Author:    proto.String(c.GetAuthor()),
			AvatarUrl: proto.String(c.GetAvatarUrl()),
			Text:      proto.String(c.GetText()),
			TimeMs:    proto.Int64(c.GetTimeMs()),
			Likes:     proto.Int32(c.GetLikes()),
			Liked:     proto.Bool(c.GetLiked()),
			Hot:       proto.Bool(c.GetHot()),
			Section:   proto.String(c.GetSection()),
			Location:  proto.String(c.GetLocation()),
			Cursor:    proto.String(c.GetCursor()),
		}.Build())
	}
	return out
}

func (s *MusicDiscoverService) GetOnlineTrackComments(ctx context.Context, req *musicv1.GetOnlineTrackCommentsRequest) (*musicv1.GetOnlineTrackCommentsResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pluginID := strings.TrimSpace(req.GetPluginId())
	trackID := strings.TrimSpace(req.GetTrackId())

	// Cross-platform comment enrichment for local/cloud tracks (plugin_id == "auto"):
	// check persisted TrackSourceMappings first (pinned overrides win), then search
	// enabled comment-capable streaming plugins in parallel by (title, artist).
	var pl MusicDiscoverPlugin
	if pluginID == "auto" {
		var lookupItemID core.ID
		if id, err := core.ParseID(trackID); err == nil {
			lookupItemID = id
		}
		if saved := s.lookupSavedMappings(ctx, lookupItemID, req.GetTitle(), req.GetArtist(), core.TrackMediaTypeAudio); len(saved) > 0 {
			for _, sm := range saved {
				if cand, ok := s.findPlugin(sm.PluginID); ok && cand.Platform != nil {
					if caps := s.pluginCaps(ctx, cand); caps != nil && caps.GetComments() {
						pl = cand
						trackID = sm.ExternalID
						break
					}
				}
			}
		}
	}
	if pluginID == "auto" && pl.Platform == nil {
		query := strings.TrimSpace(strings.Join(nonEmptyStrings(req.GetTitle(), req.GetArtist()), " "))
		if query == "" {
			return &musicv1.GetOnlineTrackCommentsResponse{}, nil
		}
		type commentMatch struct {
			pl      MusicDiscoverPlugin
			trackID string
			score   int
		}
		var (
			mu      sync.Mutex
			matches []commentMatch
			g       errgroup.Group
		)
		g.SetLimit(6)
		for _, cand := range s.allPlugins() {
			if cand.Platform == nil {
				continue
			}
			caps := s.pluginCaps(ctx, cand)
			if caps == nil || !caps.GetComments() {
				continue
			}
			g.Go(func() error {
				sctx, scancel := context.WithTimeout(ctx, 4*time.Second)
				defer scancel()
				sr, serr := cand.Platform.SearchMusicPlatform(sctx, pluginv1.SearchMusicPlatformRequest_builder{
					Query: proto.String(query),
					Kind:  proto.String("tracks"),
					Limit: proto.Int32(5),
				}.Build())
				if serr != nil || len(sr.GetTracks()) == 0 {
					return nil
				}
				if best, sc := pickBestPlatformTrackScored(sr.GetTracks(), req.GetTitle(), req.GetArtist(), 0); best != nil && best.GetId() != "" {
					mu.Lock()
					matches = append(matches, commentMatch{pl: cand, trackID: best.GetId(), score: sc})
					mu.Unlock()
				}
				return nil
			})
		}
		_ = g.Wait()
		if len(matches) == 0 {
			return &musicv1.GetOnlineTrackCommentsResponse{}, nil
		}
		slices.SortStableFunc(matches, func(a, b commentMatch) int { return b.score - a.score })
		pl = matches[0].pl
		trackID = matches[0].trackID
	} else if pluginID != "auto" {
		var ok bool
		pl, ok = s.findPlugin(pluginID)
		if !ok || pl.Platform == nil {
			return &musicv1.GetOnlineTrackCommentsResponse{}, nil
		}
	}

	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.GetMusicTrackComments(pctx, pluginv1.GetMusicTrackCommentsRequest_builder{
		TrackId: proto.String(trackID),
		Offset:  proto.Int32(req.GetOffset()),
		Limit:   proto.Int32(req.GetLimit()),
		Section: proto.String(req.GetSection()),
		Cursor:  proto.String(req.GetCursor()),
	}.Build())
	if err != nil {
		slog.DebugContext(ctx, "get track comments", "plugin", pl.ID, "err", err)
		return &musicv1.GetOnlineTrackCommentsResponse{}, nil
	}
	return musicv1.GetOnlineTrackCommentsResponse_builder{
		Comments:            mapPluginComments(resp.GetComments()),
		Total:               proto.Int32(resp.GetTotal()),
		HasMore:             proto.Bool(resp.GetHasMore()),
		RecentHotComments:   mapPluginComments(resp.GetRecentHotComments()),
		HasMoreRecentHot:    proto.Bool(resp.GetHasMoreRecentHot()),
		HotComments:         mapPluginComments(resp.GetHotComments()),
		HasMoreHot:          proto.Bool(resp.GetHasMoreHot()),
		NextCursor:          proto.String(resp.GetNextCursor()),
		NextHotCursor:       proto.String(resp.GetNextHotCursor()),
		NextRecentHotCursor: proto.String(resp.GetNextRecentHotCursor()),
		ResolvedPluginId:    proto.String(pl.ID),
		ResolvedTrackId:     proto.String(trackID),
	}.Build(), nil
}

// SetOnlineFavorite syncs a like / save / follow toggle back to the streaming
// platform using the caller's linked account.
func (s *MusicDiscoverService) SetOnlineFavorite(ctx context.Context, req *musicv1.SetOnlineFavoriteRequest) (*musicv1.SetOnlineFavoriteResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support favorites", req.GetPluginId())
	}
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.SetMusicFavorite(pctx, pluginv1.SetMusicFavoriteRequest_builder{
		Kind:     proto.String(req.GetKind()),
		Id:       proto.String(req.GetId()),
		Favorite: proto.Bool(req.GetFavorite()),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.SetOnlineFavoriteResponse_builder{
		Favorite: proto.Bool(resp.GetFavorite()),
	}.Build(), nil
}

// GetOnlineMusicBrowse renders a plugin-defined browse channel page.
func (s *MusicDiscoverService) GetOnlineMusicBrowse(ctx context.Context, req *musicv1.GetOnlineMusicBrowseRequest) (*musicv1.GetOnlineMusicBrowseResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support browse pages", req.GetPluginId())
	}
	lang := strings.TrimSpace(req.GetLanguage())
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.GetMusicBrowse(pctx, pluginv1.GetMusicBrowseRequest_builder{
		Page:     proto.String(req.GetPage()),
		Language: proto.String(lang),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
	extKey := defaultExtKeyForPlugin(pl.ID)
	secs := make([]*musicv1.OnlineMusicSection, 0, len(resp.GetSections()))
	var allTracks []*musicv1.OnlineMusicTrack
	for _, sec := range resp.GetSections() {
		converted := convertMusicSection(pl.ID, plName, extKey, sec)
		secs = append(secs, converted)
		allTracks = append(allTracks, converted.GetTracks()...)
	}
	s.annotateLocalMatches(ctx, allTracks)
	return musicv1.GetOnlineMusicBrowseResponse_builder{
		Title:       proto.String(resp.GetTitle()),
		Subtitle:    proto.String(resp.GetSubtitle()),
		ImageUrl:    proto.String(resp.GetImageUrl()),
		Description: proto.String(resp.GetDescription()),
		Sections:    secs,
	}.Build(), nil
}

// CheckOnlineLiked batch-checks which tracks are liked on their respective platforms.
func (s *MusicDiscoverService) CheckOnlineLiked(ctx context.Context, req *musicv1.CheckOnlineLikedRequest) (*musicv1.CheckOnlineLikedResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	byPlugin := make(map[string][]string)
	for _, item := range req.GetTracks() {
		pid := strings.TrimSpace(item.GetPluginId())
		tid := strings.TrimSpace(item.GetTrackId())
		if pid != "" && tid != "" {
			byPlugin[pid] = append(byPlugin[pid], tid)
		}
	}
	if len(byPlugin) == 0 {
		return &musicv1.CheckOnlineLikedResponse{}, nil
	}

	out := make(map[string]bool)
	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(6)
	for pid, ids := range byPlugin {
		pl, ok := s.findPlugin(pid)
		if !ok || pl.Platform == nil {
			continue
		}
		g.Go(func() error {
			if caps := s.pluginCaps(ctx, pl); caps != nil && !caps.GetLikeTrack() {
				return nil
			}
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			resp, err := pl.Platform.CheckMusicLiked(pctx, pluginv1.CheckMusicLikedRequest_builder{
				TrackIds: ids,
			}.Build())
			if err != nil {
				return nil
			}
			mu.Lock()
			for tid, liked := range resp.GetLiked() {
				if liked {
					out[pid+":"+tid] = true
				}
			}
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()
	return musicv1.CheckOnlineLikedResponse_builder{Liked: out}.Build(), nil
}

// ManageOnlinePlaylist creates, renames, deletes, or modifies tracks in a user's
// playlist on a connected music platform.
func (s *MusicDiscoverService) ManageOnlinePlaylist(ctx context.Context, req *musicv1.ManageOnlinePlaylistRequest) (*musicv1.ManageOnlinePlaylistResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support playlist management", req.GetPluginId())
	}
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.ManageMusicPlaylist(pctx, pluginv1.ManageMusicPlaylistRequest_builder{
		Action:     proto.String(req.GetAction()),
		PlaylistId: proto.String(req.GetPlaylistId()),
		Name:       proto.String(req.GetName()),
		TrackIds:   req.GetTrackIds(),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.ManageOnlinePlaylistResponse_builder{
		Playlist: convertMusicPlaylist(pl.ID, pl.Name, resp.GetPlaylist()),
	}.Build(), nil
}

// PostOnlineComment posts a comment on a track on its streaming platform.
func (s *MusicDiscoverService) PostOnlineComment(ctx context.Context, req *musicv1.PostOnlineCommentRequest) (*musicv1.PostOnlineCommentResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support comments", req.GetPluginId())
	}
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.PostMusicComment(pctx, pluginv1.PostMusicCommentRequest_builder{
		TrackId: proto.String(req.GetTrackId()),
		Text:    proto.String(req.GetText()),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	c := resp.GetComment()
	var out *musicv1.OnlineTrackComment
	if c != nil {
		out = musicv1.OnlineTrackComment_builder{
			Id:        proto.String(c.GetId()),
			Author:    proto.String(c.GetAuthor()),
			AvatarUrl: proto.String(c.GetAvatarUrl()),
			Text:      proto.String(c.GetText()),
			TimeMs:    proto.Int64(c.GetTimeMs()),
			Likes:     proto.Int32(c.GetLikes()),
			Liked:     proto.Bool(c.GetLiked()),
			Hot:       proto.Bool(c.GetHot()),
			Section:   proto.String(c.GetSection()),
			Location:  proto.String(c.GetLocation()),
			Cursor:    proto.String(c.GetCursor()),
		}.Build()
	}
	return musicv1.PostOnlineCommentResponse_builder{Comment: out}.Build(), nil
}

// LikeOnlineComment likes or unlikes a comment on a track on its streaming platform.
func (s *MusicDiscoverService) LikeOnlineComment(ctx context.Context, req *musicv1.LikeOnlineCommentRequest) (*musicv1.LikeOnlineCommentResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q does not support comments", req.GetPluginId())
	}
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.LikeMusicComment(pctx, pluginv1.LikeMusicCommentRequest_builder{
		TrackId:   proto.String(req.GetTrackId()),
		CommentId: proto.String(req.GetCommentId()),
		Like:      proto.Bool(req.GetLike()),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.LikeOnlineCommentResponse_builder{Liked: proto.Bool(resp.GetLiked())}.Build(), nil
}

// ResolveOnlineTrack resolves a playable audio stream URL (minting a proxied
// /music/stream/<token> grant) and fetches synced lyrics in parallel.
func (s *MusicDiscoverService) ResolveOnlineTrack(ctx context.Context, req *musicv1.ResolveOnlineTrackRequest) (*musicv1.ResolveOnlineTrackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	userKey := p.User.ID.String()
	if userKey == "" {
		userKey = "anon"
	}
	isPrefetch := false
	lyricsOnly := false
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		isPrefetch = strings.TrimSpace(info.RequestHeader().Get("X-Mavio-Prefetch")) == "1"
		lyricsOnly = strings.TrimSpace(info.RequestHeader().Get("X-Mavio-Lyrics-Only")) == "1"
		if dev := strings.TrimSpace(info.RequestHeader().Get("X-Mavio-Device-Id")); dev != "" {
			userKey += ":" + dev
		} else if !p.Session.ID.IsZero() {
			userKey += ":" + p.Session.ID.String()
		}
	} else if !p.Session.ID.IsZero() {
		userKey += ":" + p.Session.ID.String()
	}

	pluginID := strings.TrimSpace(req.GetPluginId())
	extKey := strings.TrimSpace(req.GetExternalIdKey())
	extID := strings.TrimSpace(req.GetExternalId())
	title := strings.TrimSpace(req.GetTitle())
	artist := strings.TrimSpace(req.GetArtist())
	quality := strings.TrimSpace(req.GetQuality())
	sourcePriority := strings.TrimSpace(req.GetSourcePriority())
	if sourcePriority == "" {
		sourcePriority = "local_first"
	}
	allowRescue := !req.GetDisableRescue()
	durationMs := req.GetDurationMs()

	// Fast hydration path: player already started audio and asynchronously
	// awaits the in-flight/cached lyrics race without touching audio grants.
	if lyricsOnly {
		lyricsDone, getLyrics := s.startOrGetLyrics(ctx, pluginID, extID, title, artist, durationMs)
		select {
		case <-lyricsDone:
			return musicv1.ResolveOnlineTrackResponse_builder{
				Lyrics: getLyrics(),
			}.Build(), nil
		case <-ctx.Done():
			return nil, connectError(ctx, ctx.Err())
		}
	}

	reqSeq := s.allocUserSeq(userKey, isPrefetch)
	cacheKey := musicCacheKey(pluginID, extKey, extID, quality)

	type resolvedStream struct {
		url         string
		sourceName  string
		quality     string
		bitrateKbps int32
		headers     map[string]string
		reusedBuf   *musicStreamBuffer
		rescuedID   string
		rescuedName string
	}
	var (
		stream     resolvedStream
		lyricsResp *libraryv1.GetLyricsResponse
		localID    string
	)

	// Start or join a deduplicated background lyrics race so slow upstream
	// sources never delay audio start AND late arrivals stay cached for the
	// player's async hydration call. Skip during audio prefetch so next-track
	// prefetch never contends with the active track on single-threaded WASM
	// lyrics plugins (e.g. music-qq).
	var (
		lyricsDone <-chan struct{}
		getLyrics  func() *libraryv1.GetLyricsResponse
	)
	ownerPl, ownerOK := s.findPlugin(pluginID)
	ownerHasLyrics := ownerOK && ownerPl.Lyrics != nil
	if !isPrefetch && ownerHasLyrics {
		lyricsDone, getLyrics = s.startOrGetLyrics(ctx, pluginID, extID, title, artist, durationMs)
	}

	// Fast local-first routing: if a matching local/cloud track is owned and the
	// user's source priority favors local (or quality_first with a lossless local
	// copy), skip upstream streaming resolution altogether.
	isrcHint := ""
	if strings.EqualFold(extKey, "isrc") {
		isrcHint = extID
	}
	localID = s.findLocalTrackID(ctx, isrcHint, title, artist, durationMs)
	preferLocal := false
	if localID != "" {
		switch sourcePriority {
		case "streaming_first":
			preferLocal = false
		case "quality_first":
			preferLocal = s.isLocalTrackLossless(ctx, localID)
		default: // "local_first"
			preferLocal = true
		}
	}

	if !preferLocal {
		// Fast path: reuse an already in-flight buffer (e.g. from next-track prefetch)
		// or a completed entry in the persistent LRU disk cache with zero upstream call.
		// Skip cached buffers when the user has pinned a replacement mapping so
		// same-plugin (always) or cross-plugin (when allowRescue) overrides take effect immediately.
		var cachedBuf *musicStreamBuffer
		pinnedOverride := s.hasPinnedOverride(ctx, localID, pluginID, extID, title, artist, durationMs, allowRescue)
		if cacheKey != "" && !pinnedOverride {
			if buf := s.acquireExistingBuffer(cacheKey); buf != nil {
				cachedBuf = buf
			} else if allowRescue {
				if buf := s.acquireExistingBuffer(cacheKey + ":rescued"); buf != nil {
					cachedBuf = buf
				}
			}
		}
		if cachedBuf != nil {
			meta := cachedBuf.MetaSeed()
			stream = resolvedStream{
				sourceName:  meta.SourceName,
				quality:     meta.Quality,
				bitrateKbps: meta.BitrateKbps,
				reusedBuf:   cachedBuf,
			}
		} else {
			u, name, qual, br, hdrs, rID, rName, rTrackID := s.resolveStreamURLWithTarget(ctx, pluginID, extKey, extID, title, artist, quality, durationMs, allowRescue, false)
			stream = resolvedStream{
				url:         u,
				sourceName:  name,
				quality:     qual,
				bitrateKbps: br,
				headers:     hdrs,
				rescuedID:   rID,
				rescuedName: rName,
			}
			if !isPrefetch && lyricsDone == nil {
				lPlugin, lExtID := pluginID, extID
				if rID != "" && rTrackID != "" {
					lPlugin, lExtID = rID, rTrackID
				}
				lyricsDone, getLyrics = s.startOrGetLyrics(ctx, lPlugin, lExtID, title, artist, durationMs)
			}
		}
	}
	if !isPrefetch && lyricsDone == nil {
		lyricsDone, getLyrics = s.startOrGetLyrics(ctx, pluginID, extID, title, artist, durationMs)
	}

	// If the caller already aborted (e.g. rapid track skipping), release any
	// retained buffer and exit without registering grants or canceling newer work.
	if err := ctx.Err(); err != nil {
		if stream.reusedBuf != nil {
			stream.reusedBuf.Close()
		}
		return nil, connectError(ctx, err)
	}

	// Give lyrics a short grace window after the audio stream is ready; fast
	// lyrics (owning plugin) are usually already done, while slow fallbacks
	// won't stall playback start.
	if lyricsDone != nil {
		select {
		case <-lyricsDone:
			lyricsResp = getLyrics()
		default:
			timer := time.NewTimer(musicLyricsGraceTimeout)
			select {
			case <-lyricsDone:
				lyricsResp = getLyrics()
			case <-timer.C:
			case <-ctx.Done():
			}
			timer.Stop()
		}
	}

	if err := ctx.Err(); err != nil {
		if stream.reusedBuf != nil {
			stream.reusedBuf.Close()
		}
		return nil, connectError(ctx, err)
	}

	if stream.reusedBuf == nil && stream.url == "" && localID == "" {
		return nil, connect.Errorf(connect.CodeNotFound, "no playable audio stream found for %q", title)
	}
	var streamPath string
	if stream.reusedBuf != nil {
		token := s.registerBufferGrant(userKey, pluginID, isPrefetch, reqSeq, stream.reusedBuf, "", nil)
		streamPath = MusicStreamPrefix + token
	} else if stream.url != "" {
		effectivePlugin := pluginID
		// Key disk cache by the actual delivered quality (not merely the requested
		// quality) so a downgraded or preview stream for a free user can never
		// poison the lossless cache slot for VIP users or archival jobs.
		actualQuality := strings.ToLower(strings.TrimSpace(stream.quality))
		if actualQuality == "" {
			actualQuality = strings.ToLower(strings.TrimSpace(quality))
		}
		effectiveCacheKey := ""
		if actualQuality != "preview" {
			effectiveCacheKey = musicCacheKey(pluginID, extKey, extID, actualQuality)
		}
		if stream.rescuedID != "" {
			effectivePlugin = stream.rescuedID
			if effectiveCacheKey != "" {
				effectiveCacheKey += ":rescued"
			}
		}
		var minCommitBytes int64
		if durationMs > 90_000 {
			// Guard against caching 30-second VIP preview clips into the global cache:
			// a full track >90s at >=96 kbps is at least ~40% of its expected size.
			kbps := int64(stream.bitrateKbps)
			if kbps <= 0 {
				switch actualQuality {
				case "lossless", "hires":
					kbps = 500
				case "high":
					kbps = 192
				default:
					kbps = 96
				}
			}
			minCommitBytes = (durationMs / 1000) * (kbps * 125) * 4 / 10
		}
		metaSeed := cachedMusicMeta{
			SourceName:     stream.sourceName,
			Quality:        actualQuality,
			BitrateKbps:    stream.bitrateKbps,
			MinCommitBytes: minCommitBytes,
		}
		callerPrincipal, hasCaller := auth.FromContext(ctx)
		refreshFn := func(rctx context.Context) (string, map[string]string, bool) {
			if hasCaller {
				rctx = auth.WithPrincipal(rctx, callerPrincipal)
			}
			u, _, _, _, hdrs, _, _ := s.resolveStreamURL(rctx, pluginID, extKey, extID, title, artist, quality, durationMs, allowRescue, true)
			if u == "" {
				return "", nil, false
			}
			merged := s.headersForStreamURL(rctx, u)
			if len(hdrs) > 0 {
				if merged == nil {
					merged = make(map[string]string, len(hdrs))
				}
				for k, v := range hdrs {
					if k != "" && v != "" {
						merged[k] = v
					}
				}
			}
			return u, merged, true
		}
		token := s.mintGrant(ctx, userKey, effectivePlugin, isPrefetch, reqSeq, effectiveCacheKey, metaSeed, stream.url, stream.headers, refreshFn)
		streamPath = MusicStreamPrefix + token
	}
	return musicv1.ResolveOnlineTrackResponse_builder{
		StreamPath:          proto.String(streamPath),
		SourceName:          proto.String(stream.sourceName),
		Lyrics:              lyricsResp,
		Quality:             proto.String(stream.quality),
		BitrateKbps:         proto.Int32(stream.bitrateKbps),
		LocalItemId:         proto.String(localID),
		RescuedByPluginId:   proto.String(stream.rescuedID),
		RescuedByPluginName: proto.String(stream.rescuedName),
	}.Build(), nil
}

func (s *MusicDiscoverService) resolveStreamURL(
	ctx context.Context,
	pluginID, extKey, extID, title, artist, quality string,
	durationMs int64,
	allowRescue, refresh bool,
) (string, string, string, int32, map[string]string, string, string) {
	u, name, qual, br, hdrs, rID, rName, _ := s.resolveStreamURLWithTarget(ctx, pluginID, extKey, extID, title, artist, quality, durationMs, allowRescue, refresh)
	return u, name, qual, br, hdrs, rID, rName
}

func (s *MusicDiscoverService) resolveStreamURLWithTarget(
	ctx context.Context,
	pluginID, extKey, extID, title, artist, quality string,
	durationMs int64,
	allowRescue, refresh bool,
) (string, string, string, int32, map[string]string, string, string, string) {
	// 0. Check explicit user-pinned TrackSourceMappings FIRST. Always honor
	// same-plugin pinned version overrides (even when cross-platform rescue is
	// disabled), and prioritize pins matching the requested pluginID ahead of
	// cross-plugin pins.
	var itemID core.ID
	if idStr := s.findLocalTrackID(ctx, "", title, artist, durationMs); idStr != "" {
		itemID, _ = core.ParseID(idStr)
	}
	savedMappings := s.lookupSavedMappings(ctx, itemID, title, artist, core.TrackMediaTypeAudio)
	var pinnedOrder []core.TrackSourceMapping
	for _, sm := range savedMappings {
		if sm.Pinned && sm.PluginID == pluginID && sm.ExternalID != "" {
			pinnedOrder = append(pinnedOrder, sm)
		}
	}
	if allowRescue {
		for _, sm := range savedMappings {
			if sm.Pinned && sm.PluginID != "" && sm.PluginID != pluginID && sm.ExternalID != "" {
				pinnedOrder = append(pinnedOrder, sm)
			}
		}
	}
	for _, sm := range pinnedOrder {
		cand, ok := s.findPlugin(sm.PluginID)
		if !ok || cand.Platform == nil {
			continue
		}
		sctx, scancel := context.WithTimeout(ctx, musicStreamResolveTimeout)
		if refresh {
			var ci *connect.CallInfo
			sctx, ci = connect.NewClientContext(sctx)
			ci.RequestHeader().Set("X-Mavio-Refresh-Stream", "1")
		}
		resp, serr := cand.Platform.GetMusicStream(sctx, pluginv1.GetMusicStreamRequest_builder{
			TrackId: proto.String(sm.ExternalID),
			Quality: proto.String(quality),
		}.Build())
		scancel()
		if serr == nil && strings.TrimSpace(resp.GetUrl()) != "" {
			srcName := resp.GetSourceName()
			if srcName == "" {
				srcName = cand.Name
			}
			rID, rName := "", ""
			if cand.ID != pluginID {
				rID, rName = cand.ID, cand.Name
			}
			return strings.TrimSpace(resp.GetUrl()), srcName, resp.GetQuality(), resp.GetBitrateKbps(), resp.GetHeaders(), rID, rName, sm.ExternalID
		}
		if serr != nil {
			slog.WarnContext(ctx, "pinned music stream resolution failed", "plugin", cand.ID, "track_id", sm.ExternalID, "err", serr)
		}
	}

	// 1. Prefer the owning plugin's quality-aware GetMusicStream if available
	// and not explicitly marked stream=false (e.g. Apple Music / Spotify catalog-only plugins).
	if pl, ok := s.findPlugin(pluginID); ok {
		caps := s.pluginCaps(ctx, pl)
		canStream := caps == nil || !caps.HasStream() || caps.GetStream()
		if pl.Platform != nil && extID != "" && canStream {
			pctx, cancel := context.WithTimeout(ctx, musicStreamResolveTimeout)
			if refresh {
				var ci *connect.CallInfo
				pctx, ci = connect.NewClientContext(pctx)
				ci.RequestHeader().Set("X-Mavio-Refresh-Stream", "1")
			}
			resp, err := pl.Platform.GetMusicStream(pctx, pluginv1.GetMusicStreamRequest_builder{
				TrackId: proto.String(extID),
				Quality: proto.String(quality),
			}.Build())
			cancel()
			if err == nil && strings.TrimSpace(resp.GetUrl()) != "" {
				return strings.TrimSpace(resp.GetUrl()), resp.GetSourceName(), resp.GetQuality(), resp.GetBitrateKbps(), resp.GetHeaders(), "", "", extID
			}
			if err != nil {
				slog.WarnContext(ctx, "music stream resolution failed", "plugin", pl.ID, "track_id", extID, "title", title, "err", err)
			}
		} else if pl.MediaSources != nil {
			if u, name := callMediaSources(ctx, pl, title, map[string]string{extKey: extID}); u != "" {
				return u, name, "", 0, nil, "", "", extID
			}
		}
	}

	if !allowRescue {
		return "", "", "", 0, nil, "", "", ""
	}

	// 1b. Check unpinned prior verified TrackSourceMappings before hitting
	// external search APIs (pinned entries were already attempted in step 0).
	for _, sm := range savedMappings {
		if sm.Pinned || sm.PluginID == "" || sm.ExternalID == "" {
			continue
		}
		if sm.PluginID == pluginID && sm.ExternalID == extID {
			continue
		}
		cand, ok := s.findPlugin(sm.PluginID)
		if !ok || cand.Platform == nil {
			continue
		}
		sctx, scancel := context.WithTimeout(ctx, 6*time.Second)
		resp, serr := cand.Platform.GetMusicStream(sctx, pluginv1.GetMusicStreamRequest_builder{
			TrackId: proto.String(sm.ExternalID),
			Quality: proto.String(quality),
		}.Build())
		scancel()
		if serr == nil && strings.TrimSpace(resp.GetUrl()) != "" {
			srcName := resp.GetSourceName()
			if srcName == "" {
				srcName = cand.Name
			}
			rID, rName := "", ""
			if cand.ID != pluginID {
				rID, rName = cand.ID, cand.Name
			}
			return strings.TrimSpace(resp.GetUrl()), srcName, resp.GetQuality(), resp.GetBitrateKbps(), resp.GetHeaders(), rID, rName, sm.ExternalID
		}
	}

	// 2. Cross-platform rescue: search sibling streaming platforms in parallel
	// and start playing as soon as all reply OR 600ms after a strong match
	// (score >= 80) arrives, so one slow/unreachable sibling never stalls playback.
	searchQuery := strings.TrimSpace(strings.Join(nonEmptyStrings(title, artist), " "))
	if searchQuery == "" {
		return "", "", "", 0, nil, "", "", ""
	}
	pls := s.allPlugins()
	type rescueCand struct {
		pl      MusicDiscoverPlugin
		trackID string
		title   string
		extIDs  map[string]string
		score   int
		viaPlat bool
	}
	var targets []MusicDiscoverPlugin
	for _, pl := range pls {
		if pl.ID == pluginID || (pl.MediaSources == nil && pl.Platform == nil) {
			continue
		}
		if pl.Platform != nil && pl.MediaSources == nil {
			if caps := s.pluginCaps(ctx, pl); caps != nil && caps.HasStream() && !caps.GetStream() {
				continue
			}
		}
		targets = append(targets, pl)
	}
	type rescueResult struct {
		cand rescueCand
		ok   bool
	}
	resCh := make(chan rescueResult, len(targets))
	rescueCtx, rescueCancel := context.WithTimeout(ctx, 4*time.Second)
	for _, pl := range targets {
		go func(pl MusicDiscoverPlugin) {
			if pl.Platform != nil {
				pctx, cancel := context.WithTimeout(rescueCtx, 3500*time.Millisecond)
				sr, err := pl.Platform.SearchMusicPlatform(pctx, pluginv1.SearchMusicPlatformRequest_builder{
					Query: proto.String(searchQuery),
					Kind:  proto.String("tracks"),
					Limit: proto.Int32(6),
				}.Build())
				cancel()
				if err == nil && len(sr.GetTracks()) > 0 {
					if best, sc := pickBestPlatformTrackScored(sr.GetTracks(), title, artist, durationMs); best != nil && best.GetId() != "" {
						resCh <- rescueResult{cand: rescueCand{pl: pl, trackID: best.GetId(), score: sc, viaPlat: true}, ok: true}
						return
					}
				}
				resCh <- rescueResult{}
				return
			}
			if pl.Discovery != nil && pl.MediaSources != nil {
				pctx, cancel := context.WithTimeout(rescueCtx, 3500*time.Millisecond)
				sr, err := pl.Discovery.SearchTitles(pctx, pluginv1.SearchTitlesRequest_builder{
					Query: proto.String(searchQuery),
					Page:  proto.Int32(1),
				}.Build())
				cancel()
				if err == nil && len(sr.GetTitles()) > 0 {
					var bestTitle *pluginv1.DiscoveredTitle
					bestScore := 0
					wantId := acmusic.TrackIdentity{
						Title:       title,
						Artist:      artist,
						DurationSec: int(durationMs / 1000),
					}
					prof := acmusic.DefaultProfiles()[0]
					for _, dt := range sr.GetTitles() {
						if len(dt.GetExternalIds()) == 0 {
							continue
						}
						candArtist, candTitle := splitArtistTitle(dt.GetName())
						if candTitle == "" {
							candTitle = dt.GetName()
						}
						acq := acmusic.ScoreCandidate(wantId, acmusic.MusicCandidate{
							Title:       candTitle,
							Artist:      candArtist,
							ReleaseName: dt.GetName(),
						}, prof)
						if acq.Rejected || acq.ReviewHold {
							continue
						}
						if sc := music.ScoreTrackMatch(candTitle, candArtist, 0, false, title, artist, durationMs); sc >= 40 && sc > bestScore {
							bestScore = sc
							bestTitle = dt
						}
					}
					if bestTitle != nil {
						resCh <- rescueResult{cand: rescueCand{pl: pl, title: bestTitle.GetName(), extIDs: bestTitle.GetExternalIds(), score: bestScore}, ok: true}
						return
					}
				}
			}
			resCh <- rescueResult{}
		}(pl)
	}
	var cands []rescueCand
	var graceTimer *time.Timer
	var graceC <-chan time.Time
	for range len(targets) {
		select {
		case r := <-resCh:
			if r.ok {
				cands = append(cands, r.cand)
				if r.cand.score >= 80 && graceTimer == nil {
					graceTimer = time.NewTimer(600 * time.Millisecond)
					graceC = graceTimer.C
				}
			}
		case <-graceC:
			goto doneRescueSearch
		case <-rescueCtx.Done():
			goto doneRescueSearch
		}
	}
doneRescueSearch:
	if graceTimer != nil {
		graceTimer.Stop()
	}
	rescueCancel()
	slices.SortStableFunc(cands, func(a, b rescueCand) int { return b.score - a.score })
	for _, c := range cands {
		if c.viaPlat {
			sctx, scancel := context.WithTimeout(ctx, 6*time.Second)
			resp, serr := c.pl.Platform.GetMusicStream(sctx, pluginv1.GetMusicStreamRequest_builder{
				TrackId: proto.String(c.trackID),
				Quality: proto.String(quality),
			}.Build())
			scancel()
			if serr == nil && strings.TrimSpace(resp.GetUrl()) != "" {
				srcName := resp.GetSourceName()
				if srcName == "" {
					srcName = c.pl.Name
				}
				s.rememberTrackMapping(ctx, core.ID{}, c.pl.ID, defaultExtKeyForPlugin(c.pl.ID), c.trackID, title, artist, "", "", durationMs, 0.85, false)
				return strings.TrimSpace(resp.GetUrl()), srcName, resp.GetQuality(), resp.GetBitrateKbps(), resp.GetHeaders(), c.pl.ID, c.pl.Name, c.trackID
			}
		} else if c.pl.MediaSources != nil {
			if u, name := callMediaSources(ctx, c.pl, c.title, c.extIDs); u != "" {
				return u, name, "", 0, nil, c.pl.ID, c.pl.Name, ""
			}
		}
	}

	// 3. Final fallback: login-free 30s official preview providers (e.g.
	// dev.mavio.music-sources via Deezer / iTunes).
	for _, pl := range pls {
		if pl.ID == pluginID || pl.MediaSources == nil || pl.Discovery != nil {
			continue
		}
		if u, name := callMediaSources(ctx, pl, searchQuery, nil); u != "" {
			return u, name, "preview", 128, nil, pl.ID, pl.Name, ""
		}
	}
	return "", "", "", 0, nil, "", "", ""
}

// ListTrackSources discovers every playable version of a track across the
// local/cloud library and all enabled streaming music plugins.
func (s *MusicDiscoverService) ListTrackSources(ctx context.Context, req *musicv1.ListTrackSourcesRequest) (*musicv1.ListTrackSourcesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.GetTitle())
	artist := strings.TrimSpace(req.GetArtist())
	durationMs := req.GetDurationMs()
	localItemID := strings.TrimSpace(req.GetItemId())

	var (
		mu      sync.Mutex
		sources []*musicv1.TrackSourceOption
	)

	// 1. Resolve local/cloud library match (explicit item_id or canonical match).
	if s.store != nil {
		var localItem *core.Item
		if localItemID != "" {
			if id, err := core.ParseID(localItemID); err == nil {
				if it, err := s.store.Items().Get(ctx, id); err == nil && p.User.CanAccess(&it) {
					localItem = &it
					if title == "" {
						title = it.Name
					}
					if artist == "" && len(it.Artists) > 0 {
						artist = strings.Join(it.Artists, ", ")
					}
					if durationMs == 0 && it.Runtime > 0 {
						durationMs = it.Runtime.Milliseconds()
					}
				}
			}
		}
		if localItem == nil && title != "" {
			if matchedID := s.findLocalTrackID(ctx, "", title, artist, durationMs); matchedID != "" {
				if id, err := core.ParseID(matchedID); err == nil {
					if it, err := s.store.Items().Get(ctx, id); err == nil && p.User.CanAccess(&it) {
						localItem = &it
					}
				}
			}
		}
		if localItem != nil {
			kind := "local"
			qLabel := "Local"
			var bitrateKbps int32
			lossless := false
			if ms, err := s.store.MediaSources().ListForItem(ctx, localItem.ID); err == nil && len(ms) > 0 {
				src := ms[0]
				if strings.Contains(src.Path, ":") && !strings.HasPrefix(src.Path, "/") {
					kind = "cloud"
				}
				if src.Bitrate > 0 {
					bitrateKbps = int32(src.Bitrate / 1000)
				}
				codec := strings.ToUpper(strings.TrimSpace(src.Container))
				for _, st := range src.Streams {
					if st.Kind == core.StreamAudio && st.Codec != "" {
						codec = strings.ToUpper(st.Codec)
						if st.Bitrate > 0 && bitrateKbps == 0 {
							bitrateKbps = int32(st.Bitrate / 1000)
						}
						break
					}
				}
				lossless = isLosslessCodecName(codec)
				if codec != "" && bitrateKbps > 0 {
					qLabel = fmt.Sprintf("%s %d kbps", codec, bitrateKbps)
				} else if codec != "" {
					qLabel = codec
				}
			}
			artName := strings.Join(localItem.Artists, ", ")
			if artName == "" {
				artName = artist
			}
			sources = append(sources, musicv1.TrackSourceOption_builder{
				Kind:         proto.String(kind),
				PluginName:   proto.String(qLabel),
				LocalItemId:  proto.String(localItem.ID.String()),
				Title:        proto.String(localItem.Name),
				Artist:       proto.String(artName),
				Album:        proto.String(localItem.Album),
				QualityLabel: proto.String(qLabel),
				BitrateKbps:  proto.Int32(bitrateKbps),
				Lossless:     proto.Bool(lossless),
				Available:    proto.Bool(true),
				DurationMs:   proto.Int64(localItem.Runtime.Milliseconds()),
			}.Build())
		}
	}

	// 1b. Merge persisted pinned TrackSourceMappings (user corrections) so they
	// always appear at the top, while STILL querying all platforms so users can
	// always re-bind if a pinned track was chosen in error.
	pinnedExtKeys := map[string]bool{}
	var localID core.ID
	if localItemID != "" {
		localID, _ = core.ParseID(localItemID)
	}
	for _, sm := range s.lookupSavedMappings(ctx, localID, title, artist, core.TrackMediaTypeAudio) {
		if !sm.Pinned || sm.PluginID == "" || sm.ExternalID == "" {
			continue
		}
		dedupeKey := sm.PluginID + ":" + sm.ExternalID
		if pinnedExtKeys[dedupeKey] {
			continue
		}
		pl, ok := s.findPlugin(sm.PluginID)
		if !ok || pl.Platform == nil {
			continue
		}
		pinnedExtKeys[dedupeKey] = true
		extKey := sm.ExternalIDKey
		if extKey == "" {
			extKey = defaultExtKeyForPlugin(sm.PluginID)
		}
		sources = append(sources, musicv1.TrackSourceOption_builder{
			Kind:          proto.String("streaming"),
			PluginId:      proto.String(pl.ID),
			PluginName:    proto.String(pl.Name),
			ExternalIdKey: proto.String(extKey),
			ExternalId:    proto.String(sm.ExternalID),
			Title:         proto.String(sm.Title),
			Artist:        proto.String(sm.Artist),
			Album:         proto.String(sm.Album),
			CoverUrl:      proto.String(sm.CoverURL),
			QualityLabel:  proto.String("Pinned"),
			Available:     proto.Bool(true),
			DurationMs:    proto.Int64(sm.DurationMs),
			Pinned:        proto.Bool(true),
		}.Build())
	}

	// 2. Query all enabled streaming music platforms in parallel (deduping pinned entries).
	query := strings.TrimSpace(strings.Join(nonEmptyStrings(title, artist), " "))
	if query != "" {
		var g errgroup.Group
		g.SetLimit(6)
		for _, pl := range s.allPlugins() {
			if pl.Platform == nil {
				continue
			}
			g.Go(func() error {
				pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				sr, err := pl.Platform.SearchMusicPlatform(pctx, pluginv1.SearchMusicPlatformRequest_builder{
					Query: proto.String(query),
					Kind:  proto.String("tracks"),
					Limit: proto.Int32(6),
				}.Build())
				if err != nil || len(sr.GetTracks()) == 0 {
					return nil
				}
				best := pickBestPlatformTrack(sr.GetTracks(), title, artist, durationMs)
				if best == nil || best.GetId() == "" || pinnedExtKeys[pl.ID+":"+best.GetId()] {
					return nil
				}
				converted := convertMusicTrack(pl.ID, pl.Name, defaultExtKeyForPlugin(pl.ID), best)
				opt := musicv1.TrackSourceOption_builder{
					Kind:          proto.String("streaming"),
					PluginId:      proto.String(pl.ID),
					PluginName:    proto.String(pl.Name),
					ExternalIdKey: proto.String(converted.GetExternalIdKey()),
					ExternalId:    proto.String(converted.GetExternalId()),
					Title:         proto.String(converted.GetTitle()),
					Artist:        proto.String(converted.GetArtist()),
					Album:         proto.String(converted.GetAlbum()),
					QualityLabel:  proto.String(converted.GetQualityHint()),
					Lossless:      proto.Bool(strings.Contains(strings.ToLower(converted.GetQualityHint()), "flac") || strings.Contains(strings.ToLower(converted.GetQualityHint()), "lossless")),
					Available:     proto.Bool(!converted.GetUnavailable()),
					CoverUrl:      proto.String(converted.GetCoverUrl()),
					DurationMs:    proto.Int64(converted.GetDurationMs()),
					ArtistId:      proto.String(converted.GetArtistId()),
					AlbumId:       proto.String(converted.GetAlbumId()),
				}.Build()
				mu.Lock()
				sources = append(sources, opt)
				mu.Unlock()
				return nil
			})
		}
		_ = g.Wait()
	}

	// Order cleanly: local lossless > cloud lossless > owning plugin > streaming > local lossy.
	owningPlugin := strings.TrimSpace(req.GetPluginId())
	rankOpt := func(o *musicv1.TrackSourceOption) int {
		switch o.GetKind() {
		case "local":
			if o.GetLossless() {
				return 0
			}
			return 4
		case "cloud":
			if o.GetLossless() {
				return 1
			}
			return 5
		default:
			if !o.GetAvailable() {
				return 9
			}
			if owningPlugin != "" && o.GetPluginId() == owningPlugin {
				return 2
			}
			return 3
		}
	}
	slices.SortStableFunc(sources, func(a, b *musicv1.TrackSourceOption) int {
		return rankOpt(a) - rankOpt(b)
	})
	return musicv1.ListTrackSourcesResponse_builder{Sources: sources}.Build(), nil
}

func (s *MusicDiscoverService) isLocalTrackLossless(ctx context.Context, localID string) bool {
	if s.store == nil || localID == "" {
		return false
	}
	id, err := core.ParseID(localID)
	if err != nil {
		return false
	}
	ms, err := s.store.MediaSources().ListForItem(ctx, id)
	if err != nil || len(ms) == 0 {
		return false
	}
	if isLosslessCodecName(ms[0].Container) {
		return true
	}
	for _, st := range ms[0].Streams {
		if st.Kind == core.StreamAudio && isLosslessCodecName(st.Codec) {
			return true
		}
	}
	return false
}

func isLosslessCodecName(c string) bool {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "flac", "alac", "wav", "pcm", "ape", "wv", "wavpack", "dsf", "dsd", "aiff":
		return true
	}
	return false
}

func pickBestPlatformTrack(tracks []*pluginv1.MusicTrack, wantTitle, wantArtist string, wantDurationMs int64) *pluginv1.MusicTrack {
	best, _ := pickBestPlatformTrackScored(tracks, wantTitle, wantArtist, wantDurationMs)
	return best
}

func pickBestPlatformTrackScored(tracks []*pluginv1.MusicTrack, wantTitle, wantArtist string, wantDurationMs int64) (*pluginv1.MusicTrack, int) {
	if len(tracks) == 0 {
		return nil, -1
	}
	profile := acmusic.DefaultProfiles()[0]
	wantIdentity := acmusic.TrackIdentity{
		Title:       wantTitle,
		Artist:      wantArtist,
		DurationSec: int(wantDurationMs / 1000),
	}
	bestScore := -1000
	var best *pluginv1.MusicTrack
	for _, tr := range tracks {
		if tr == nil || tr.GetId() == "" {
			continue
		}
		var artNames []string
		for _, a := range tr.GetArtists() {
			if n := strings.TrimSpace(a.GetName()); n != "" {
				artNames = append(artNames, n)
			}
		}
		artName := strings.Join(artNames, " / ")
		acq := acmusic.ScoreCandidate(wantIdentity, acmusic.MusicCandidate{
			Title:       tr.GetTitle(),
			Artist:      artName,
			ReleaseName: strings.TrimSpace(tr.GetTitle() + " " + tr.GetQualityHint()),
			DurationSec: int(tr.GetDurationMs() / 1000),
		}, profile)
		if acq.Rejected || acq.ReviewHold {
			continue
		}
		score := music.ScoreTrackMatch(
			tr.GetTitle(), artName, tr.GetDurationMs(), tr.GetUnavailable(),
			wantTitle, wantArtist, wantDurationMs,
		) + int(acq.Score/10)
		if score > bestScore {
			bestScore = score
			best = tr
		}
	}
	if best != nil && bestScore >= 30 {
		return best, bestScore
	}
	return nil, -1
}

func callMediaSources(ctx context.Context, pl MusicDiscoverPlugin, name string, extIDs map[string]string) (string, string) {
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.MediaSources.GetMediaSources(pctx, pluginv1.GetMediaSourcesRequest_builder{
		Kind:        pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
		Name:        proto.String(name),
		ExternalIds: extIDs,
	}.Build())
	if err != nil {
		slog.DebugContext(ctx, "resolve music media source", "plugin", pl.ID, "err", err)
		return "", ""
	}
	for _, src := range resp.GetSources() {
		if u := strings.TrimSpace(src.GetUrl()); u != "" {
			srcName := strings.TrimSpace(src.GetName())
			if srcName == "" {
				srcName = pl.Name
			}
			return u, srcName
		}
	}
	return "", ""
}

func parsePluginLyrics(resp *pluginv1.DownloadLyricsResponse) *libraryv1.GetLyricsResponse {
	if resp == nil || strings.TrimSpace(resp.GetContent()) == "" {
		return nil
	}
	ext := strings.ToLower(strings.TrimSpace(resp.GetFormat()))
	switch ext {
	case "yrc", "qrc", "ttml", "lrc":
	default:
		ext = "lrc"
	}
	parsed, ok := metadata.ParseLyrics("track."+ext, resp.GetContent())
	if (!ok || len(parsed.Lines) == 0) && ext != "lrc" {
		parsed, ok = metadata.ParseLyrics("track.lrc", resp.GetContent())
	}
	if !ok || len(parsed.Lines) == 0 {
		return nil
	}
	var trans, roma *metadata.Lyrics
	parseAux := func(raw string) *metadata.Lyrics {
		if raw == "" {
			return nil
		}
		if strings.Contains(raw, "LyricContent=") || strings.Contains(raw, "<QrcInfos") {
			if ql, ok := metadata.ParseQRC(raw); ok && len(ql.Lines) > 0 {
				return ql
			}
		}
		if ll, ok := metadata.ParseLyrics("track.lrc", raw); ok && len(ll.Lines) > 0 && ll.Metadata.Synced {
			return ll
		}
		if ql, ok := metadata.ParseQRC(raw); ok && len(ql.Lines) > 0 {
			return ql
		}
		return nil
	}
	trans = parseAux(strings.TrimSpace(resp.GetTranslation()))
	roma = parseAux(strings.TrimSpace(resp.GetRomanization()))
	if trans != nil || roma != nil {
		parsed = metadata.MergeLyricTranslations(parsed, trans, roma)
	}
	return lyricsToProto(parsed)
}

func (s *MusicDiscoverService) startOrGetLyrics(ctx context.Context, pluginID, extID, title, artist string, durationMs int64) (<-chan struct{}, func() *libraryv1.GetLyricsResponse) {
	key := pluginID + "\x00" + extID + "\x00" + strings.ToLower(title) + "\x00" + strings.ToLower(artist)
	now := s.now()

	s.mu.Lock()
	if s.lyricsCache == nil {
		s.lyricsCache = make(map[string]cachedOnlineLyrics)
	}
	if s.lyricsFlight == nil {
		s.lyricsFlight = make(map[string]*lyricsFlightEntry)
	}
	if c, ok := s.lyricsCache[key]; ok && now.Before(c.expiresAt) {
		resp := c.resp
		s.mu.Unlock()
		ch := make(chan struct{})
		close(ch)
		return ch, func() *libraryv1.GetLyricsResponse { return resp }
	}
	if fl, ok := s.lyricsFlight[key]; ok {
		s.mu.Unlock()
		return fl.done, func() *libraryv1.GetLyricsResponse { return fl.resp }
	}
	fl := &lyricsFlightEntry{done: make(chan struct{})}
	s.lyricsFlight[key] = fl
	s.mu.Unlock()

	// Preserve auth.Principal from ctx so music plugins (e.g. QQ Music / NetEase)
	// receive the user's linked credentials while detaching from request cancel.
	detached := context.WithoutCancel(ctx)
	go func() {
		bgCtx, cancel := context.WithTimeout(detached, musicLyricsCallTimeout)
		defer cancel()
		onUpgrade := func(better *libraryv1.GetLyricsResponse, betterScore int) {
			if better == nil || len(better.GetLines()) == 0 {
				return
			}
			ttl := musicLyricsPartialCacheTTL
			if betterScore >= 95 {
				ttl = musicLyricsCacheTTL
			}
			s.mu.Lock()
			s.lyricsCache[key] = cachedOnlineLyrics{
				resp:      better,
				expiresAt: s.now().Add(ttl),
			}
			s.mu.Unlock()
		}
		res, score := s.resolveLyrics(bgCtx, pluginID, extID, title, artist, durationMs, onUpgrade)
		fl.resp = res
		s.mu.Lock()
		if res != nil && len(res.GetLines()) > 0 {
			if len(s.lyricsCache) >= maxMusicLyricsCache {
				for k, v := range s.lyricsCache {
					if now.After(v.expiresAt) || len(s.lyricsCache) >= maxMusicLyricsCache {
						delete(s.lyricsCache, k)
						if len(s.lyricsCache) < maxMusicLyricsCache {
							break
						}
					}
				}
			}
			ttl := musicLyricsPartialCacheTTL
			if score >= 95 {
				ttl = musicLyricsCacheTTL
			}
			s.lyricsCache[key] = cachedOnlineLyrics{
				resp:      res,
				expiresAt: s.now().Add(ttl),
			}
		}
		delete(s.lyricsFlight, key)
		s.mu.Unlock()
		close(fl.done)
	}()

	return fl.done, func() *libraryv1.GetLyricsResponse { return fl.resp }
}

func scoreOnlineLyrics(resp *libraryv1.GetLyricsResponse, isOwner bool) int {
	if resp == nil || len(resp.GetLines()) == 0 {
		return 0
	}
	score := 10
	if resp.GetSynced() {
		score += 50
	}
	var hasWords, hasTranslation bool
	for _, line := range resp.GetLines() {
		if len(line.GetCues()) > 0 {
			hasWords = true
		}
		if strings.TrimSpace(line.GetTranslation()) != "" {
			hasTranslation = true
		}
		if hasWords && hasTranslation {
			break
		}
	}
	if hasWords {
		score += 30
	}
	if hasTranslation {
		score += 35
	}
	if isOwner {
		score += 10
	}
	return score
}

func normalizeLyricsTitle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	// Strip parenthetical / bracketed suffixes like "(Official Video)", "[Live]", "(feat. ...)".
	for _, pair := range [][2]string{{"(", ")"}, {"[", "]"}, {"（", "）"}, {"【", "】"}} {
		for {
			i := strings.Index(s, pair[0])
			if i < 0 {
				break
			}
			j := strings.Index(s[i+len(pair[0]):], pair[1])
			if j < 0 {
				s = strings.TrimSpace(s[:i])
				break
			}
			s = strings.TrimSpace(s[:i] + " " + s[i+len(pair[0])+j+len(pair[1]):])
		}
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r >= 0x80 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func splitArtistNames(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	replacer := strings.NewReplacer(" / ", "\n", " & ", "\n", "、", "\n", ", ", "\n")
	parts := strings.Split(replacer.Replace(raw), "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

const crossPlatformLyricsMaxDurationDiffMs = 8_000

func absDurationDiffMs(a, b int64) int64 {
	if a >= b {
		return a - b
	}
	return b - a
}

func lyricsDurationMismatched(wantDurationMs int64, cand *pluginv1.RemoteLyrics, parsed *libraryv1.GetLyricsResponse) bool {
	if wantDurationMs <= 0 {
		return false
	}
	if cand != nil && cand.GetDuration() != nil {
		if candMs := cand.GetDuration().AsDuration().Milliseconds(); candMs > 0 {
			if absDurationDiffMs(candMs, wantDurationMs) > crossPlatformLyricsMaxDurationDiffMs {
				return true
			}
		}
	}
	if parsed != nil && parsed.GetSynced() {
		var lastStartMs int64
		for _, ln := range parsed.GetLines() {
			if ln.GetStart() != nil {
				if ms := ln.GetStart().AsDuration().Milliseconds(); ms > lastStartMs {
					lastStartMs = ms
				}
			}
		}
		if lastStartMs > wantDurationMs+crossPlatformLyricsMaxDurationDiffMs {
			return true
		}
	}
	return false
}

func demoteToUnsyncedLyrics(resp *libraryv1.GetLyricsResponse) *libraryv1.GetLyricsResponse {
	if resp == nil || len(resp.GetLines()) == 0 {
		return resp
	}
	plain := make([]*libraryv1.LyricLine, 0, len(resp.GetLines()))
	for _, ln := range resp.GetLines() {
		b := libraryv1.LyricLine_builder{
			Text: proto.String(ln.GetText()),
		}
		if tr := ln.GetTranslation(); tr != "" {
			b.Translation = proto.String(tr)
		}
		if rom := ln.GetRomanization(); rom != "" {
			b.Romanization = proto.String(rom)
		}
		plain = append(plain, b.Build())
	}
	return libraryv1.GetLyricsResponse_builder{
		Synced: proto.Bool(false),
		Lines:  plain,
	}.Build()
}

func pickLyricsCandidate(cands []*pluginv1.RemoteLyrics, wantTitle, wantArtist string, wantDurationMs int64) *pluginv1.RemoteLyrics {
	if len(cands) == 0 {
		return nil
	}
	normTitle := normalizeLyricsTitle(wantTitle)
	var normArtists []string
	for _, a := range splitArtistNames(wantArtist) {
		if na := normalizeLyricsTitle(a); na != "" {
			normArtists = append(normArtists, na)
		}
	}
	bestIdx := -1
	bestScore := -1
	for i, c := range cands {
		ct := normalizeLyricsTitle(c.GetName())
		titleMatch := normTitle == "" || ct == "" || ct == normTitle
		if !titleMatch {
			short, long := ct, normTitle
			if len([]rune(short)) > len([]rune(long)) {
				short, long = long, short
			}
			sLen := len([]rune(short))
			lLen := len([]rune(long))
			// Allow substring containment only when the shorter normalized title
			// is substantial (>= 4 chars) and covers at least half of the longer
			// title, avoiding short-word false matches on OST / album titles.
			if sLen >= 4 && sLen*2 >= lLen && strings.Contains(long, short) {
				titleMatch = true
			}
		}
		if !titleMatch {
			continue
		}
		sc := 10
		if ct == normTitle {
			sc += 10
		}
		if c.GetSynced() {
			sc += 20
		}
		if len(normArtists) > 0 && len(c.GetArtists()) > 0 {
			matched := 0
			for _, wantA := range normArtists {
				for _, a := range c.GetArtists() {
					na := normalizeLyricsTitle(a)
					if na != "" && (strings.Contains(na, wantA) || strings.Contains(wantA, na)) {
						matched++
						break
					}
				}
			}
			if matched == 0 {
				// Both request and candidate specify artists but share none: reject
				// so another artist's song with a similar title never steals lyrics.
				continue
			}
			sc += matched * 15
		}
		if wantDurationMs > 0 && c.GetDuration() != nil {
			if candMs := c.GetDuration().AsDuration().Milliseconds(); candMs > 0 {
				diff := absDurationDiffMs(candMs, wantDurationMs)
				switch {
				case diff <= 3_000:
					sc += 20
				case diff <= 6_000:
					sc += 10
				case diff > crossPlatformLyricsMaxDurationDiffMs:
					sc -= 40
				}
			}
		}
		if sc > bestScore {
			bestScore = sc
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		return cands[bestIdx]
	}
	return nil
}

func (s *MusicDiscoverService) resolveLyrics(
	ctx context.Context,
	pluginID, extID, title, artist string,
	durationMs int64,
	onLateUpgrade func(*libraryv1.GetLyricsResponse, int),
) (*libraryv1.GetLyricsResponse, int) {
	type candidate struct {
		resp   *libraryv1.GetLyricsResponse
		score  int
		pinned bool
	}

	var tasks []func(context.Context) candidate
	seenLyricSrc := map[string]bool{}
	pinnedTaskCount := 0

	var itemID core.ID
	if idStr := s.findLocalTrackID(ctx, "", title, artist, 0); idStr != "" {
		itemID, _ = core.ParseID(idStr)
	}
	// Honor persisted/pinned TrackSourceMappings first so user-pinned sources
	// (including same-plugin version overrides) decisively outrank unpinned hits.
	for _, sm := range s.lookupSavedMappings(ctx, itemID, title, artist, core.TrackMediaTypeAudio) {
		if sm.PluginID == "" || sm.ExternalID == "" || seenLyricSrc[sm.PluginID+":"+sm.ExternalID] {
			continue
		}
		pl, ok := s.findPlugin(sm.PluginID)
		if !ok || pl.Lyrics == nil {
			continue
		}
		seenLyricSrc[sm.PluginID+":"+sm.ExternalID] = true
		mappedPl := pl
		mappedID := sm.ExternalID
		isPinned := sm.Pinned
		boost := 0
		if isPinned {
			boost = 100
			pinnedTaskCount++
		}
		tasks = append(tasks, func(tctx context.Context) candidate {
			resp, err := mappedPl.Lyrics.DownloadLyrics(tctx, pluginv1.DownloadLyricsRequest_builder{
				Id: proto.String(mappedID),
			}.Build())
			if err != nil {
				return candidate{pinned: isPinned}
			}
			parsed := parsePluginLyrics(resp)
			sc := scoreOnlineLyrics(parsed, true)
			if sc > 0 {
				sc += boost
			}
			return candidate{resp: parsed, score: sc, pinned: isPinned}
		})
	}
	if pl, ok := s.findPlugin(pluginID); ok && pl.Lyrics != nil && extID != "" && !seenLyricSrc[pl.ID+":"+extID] {
		owner := pl
		seenLyricSrc[pl.ID+":"+extID] = true
		tasks = append(tasks, func(tctx context.Context) candidate {
			resp, err := owner.Lyrics.DownloadLyrics(tctx, pluginv1.DownloadLyricsRequest_builder{
				Id: proto.String(extID),
			}.Build())
			if err != nil {
				return candidate{}
			}
			parsed := parsePluginLyrics(resp)
			return candidate{resp: parsed, score: scoreOnlineLyrics(parsed, true)}
		})
	}

	if title != "" {
		artists := splitArtistNames(artist)
		for _, pl := range s.allPlugins() {
			if pl.Lyrics == nil || pl.ID == pluginID {
				continue
			}
			fb := pl
			tasks = append(tasks, func(tctx context.Context) candidate {
				reqBuilder := pluginv1.SearchLyricsRequest_builder{
					Name:    proto.String(title),
					Artists: artists,
				}
				if durationMs > 0 {
					reqBuilder.Duration = durationpb.New(time.Duration(durationMs) * time.Millisecond)
				}
				sr, err := fb.Lyrics.SearchLyrics(tctx, reqBuilder.Build())
				if err != nil || len(sr.GetLyrics()) == 0 {
					return candidate{}
				}
				picked := pickLyricsCandidate(sr.GetLyrics(), title, artist, durationMs)
				if picked == nil {
					return candidate{}
				}
				dl, err := fb.Lyrics.DownloadLyrics(tctx, pluginv1.DownloadLyricsRequest_builder{
					Id: proto.String(picked.GetId()),
				}.Build())
				if err != nil {
					return candidate{}
				}
				parsed := parsePluginLyrics(dl)
				if lyricsDurationMismatched(durationMs, picked, parsed) {
					parsed = demoteToUnsyncedLyrics(parsed)
				}
				return candidate{resp: parsed, score: scoreOnlineLyrics(parsed, false)}
			})
		}
	}

	if len(tasks) == 0 {
		return nil, 0
	}

	ch := make(chan candidate, len(tasks))
	for _, fn := range tasks {
		go func(run func(context.Context) candidate) {
			// Decouple each plugin's timeout from early-return cancellation of
			// ctx so winning the race does not abort WASM plugins mid-call and
			// force wazero to tear down & re-instantiate their modules.
			pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), musicLyricsPerPluginTimeout)
			defer cancel()
			ch <- run(pctx)
		}(fn)
	}

	var best candidate
	var graceTimer *time.Timer
	var graceC <-chan time.Time
	var graceShort bool
	defer func() {
		if graceTimer != nil {
			graceTimer.Stop()
		}
	}()

	received := 0
	drainLate := func() {
		rem := len(tasks) - received
		if rem <= 0 || onLateUpgrade == nil || best.score >= 120 {
			return
		}
		curBest := best
		go func() {
			for range rem {
				c := <-ch
				if c.score > curBest.score {
					curBest = c
					onLateUpgrade(c.resp, c.score)
				}
			}
		}()
	}

	pinnedReceived := 0
	for range len(tasks) {
		select {
		case c := <-ch:
			received++
			if c.pinned {
				pinnedReceived++
			}
			if c.score > best.score {
				best = c
			}
			// Wait for pinned mapping tasks before returning early on an unpinned
			// candidate, so a user-pinned source always wins the race.
			pinnedSettled := pinnedTaskCount == 0 || (best.pinned && best.score > 100) || pinnedReceived >= pinnedTaskCount
			// Synced + word-timed + translated (125+): unbeatable once pinned settled.
			if pinnedSettled && best.score >= 120 {
				return best.resp, best.score
			}
			// Once we already have translated synced lyrics (95+), only wait a
			// brief window for a word-timed upgrade. When we only have
			// single-language synced lyrics (60-90), allow enough time for
			// bilingual QRC/YRC sources (two-step search + download) to finish
			// while playback is already running asynchronously.
			if pinnedSettled && best.score >= 95 {
				if !graceShort {
					if graceTimer != nil {
						graceTimer.Stop()
					}
					graceTimer = time.NewTimer(musicLyricsUpgradeGrace)
					graceC = graceTimer.C
					graceShort = true
				}
			} else if pinnedSettled && best.score >= 60 && graceTimer == nil {
				graceTimer = time.NewTimer(musicLyricsBilingualGrace)
				graceC = graceTimer.C
			}
		case <-graceC:
			drainLate()
			return best.resp, best.score
		case <-ctx.Done():
			drainLate()
			return best.resp, best.score
		}
	}
	return best.resp, best.score
}

// annotateLocalMatches checks whether the user's local/cloud music libraries
// already contain a matching track so the UI can show a "Local" badge and
// prioritize lossless local playback.
// annotateLocalMatches sets local_item_id on online tracks that match a real
// (non-virtual) local/cloud library track via the O(1) cached canonical matcher.
func (s *MusicDiscoverService) annotateLocalMatches(ctx context.Context, tracks []*musicv1.OnlineMusicTrack) {
	if s.matcher == nil || len(tracks) == 0 {
		return
	}
	p, err := principal(ctx)
	if err != nil {
		return
	}
	for _, tr := range tracks {
		if tr == nil {
			continue
		}
		extKey := strings.ToLower(strings.TrimSpace(tr.GetExternalIdKey()))
		var localID string
		if extKey == "musicbrainz_track" || extKey == "musicbrainz" {
			localID = s.matcher.MatchTrackByMBID(ctx, &p.User, tr.GetExternalId())
		}
		if localID == "" {
			var isrc string
			if extKey == "isrc" {
				isrc = tr.GetExternalId()
			}
			localID = s.matcher.MatchTrack(ctx, &p.User, isrc, tr.GetTitle(), tr.GetArtist(), tr.GetDurationMs())
		}
		if localID != "" {
			tr.SetLocalItemId(localID)
		}
		if mvID := s.matcher.MatchMusicVideo(ctx, &p.User, tr.GetTitle(), tr.GetArtist(), tr.GetDurationMs()); mvID != "" {
			tr.SetLocalMvItemId(mvID)
		}
	}
}

func (s *MusicDiscoverService) headersForStreamURL(ctx context.Context, rawURL string) map[string]string {
	return s.headersForResourceURL(ctx, rawURL, "audio")
}

func (s *MusicDiscoverService) headersForVideoURL(ctx context.Context, rawURL string) map[string]string {
	return s.headersForResourceURL(ctx, rawURL, "video")
}

func (s *MusicDiscoverService) headersForResourceURL(ctx context.Context, rawURL, kind string) map[string]string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil
	}
	var matched map[string]string
	for _, pl := range s.allPlugins() {
		caps := s.pluginCaps(ctx, pl)
		if caps == nil {
			continue
		}
		for _, rule := range caps.GetRequestHeaders() {
			if len(rule.GetKinds()) > 0 && !slices.Contains(rule.GetKinds(), kind) {
				continue
			}
			if !musicHostMatches(host, rule.GetHosts()) {
				continue
			}
			if matched == nil {
				matched = make(map[string]string)
			}
			for k, v := range rule.GetHeaders() {
				if k != "" && v != "" {
					matched[k] = v
				}
			}
		}
	}
	return matched
}

func musicHostMatches(host string, patterns []string) bool {
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "*.") {
			suffix := p[1:] // ".example.com"
			if strings.HasSuffix(host, suffix) || host == p[2:] {
				return true
			}
			continue
		}
		if host == p {
			return true
		}
	}
	return false
}

func (s *MusicDiscoverService) acquireExistingBuffer(cacheKey string) *musicStreamBuffer {
	s.mu.Lock()
	if buf, ok := s.inFlight[cacheKey]; ok && buf.Retain() {
		s.mu.Unlock()
		return buf
	}
	cache := s.cache
	s.mu.Unlock()

	if cache != nil {
		if path, meta, ok := cache.Lookup(cacheKey); ok {
			if buf, err := newCachedMusicStreamBuffer(path, meta); err == nil {
				return buf
			}
		}
	}
	return nil
}

func (s *MusicDiscoverService) allocUserSeq(userKey string, isPrefetch bool) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if isPrefetch {
		s.userPrefetchSeq[userKey]++
		return s.userPrefetchSeq[userKey]
	}
	s.userPlaySeq[userKey]++
	return s.userPlaySeq[userKey]
}

func (s *MusicDiscoverService) isStaleSeqLocked(userKey string, isPrefetch bool, reqSeq uint64) bool {
	if isPrefetch {
		return reqSeq < s.userPrefetchSeq[userKey] || reqSeq < s.prefetchUserSeq[userKey]
	}
	return reqSeq < s.userPlaySeq[userKey] || reqSeq < s.activeUserSeq[userKey]
}

func (s *MusicDiscoverService) mintGrant(
	ctx context.Context,
	userKey string,
	pluginID string,
	isPrefetch bool,
	reqSeq uint64,
	cacheKey string,
	metaSeed cachedMusicMeta,
	targetURL string,
	extraHeaders map[string]string,
	refreshFn func(context.Context) (string, map[string]string, bool),
) string {
	mergedHeaders := s.headersForStreamURL(ctx, targetURL)
	if len(extraHeaders) > 0 {
		if mergedHeaders == nil {
			mergedHeaders = make(map[string]string, len(extraHeaders))
		}
		for k, v := range extraHeaders {
			if k != "" && v != "" {
				mergedHeaders[k] = v
			}
		}
	}

	s.mu.Lock()
	cache := s.cache
	stale := s.isStaleSeqLocked(userKey, isPrefetch, reqSeq)
	s.mu.Unlock()

	var buf *musicStreamBuffer
	buf = newMusicStreamBuffer(
		s.httpClient,
		targetURL,
		musicDefaultProxyUA,
		mergedHeaders,
		cache,
		cacheKey,
		metaSeed,
		func() {
			if cacheKey == "" {
				return
			}
			s.mu.Lock()
			if s.inFlight[cacheKey] == buf {
				delete(s.inFlight, cacheKey)
			}
			s.mu.Unlock()
		},
	)
	buf.SetPlugin(pluginID)
	buf.SetRefresh(refreshFn)
	if !stale {
		if cacheKey != "" {
			s.mu.Lock()
			s.inFlight[cacheKey] = buf
			s.mu.Unlock()
		}
		// Start pre-warming the audio stream immediately so bytes are already
		// buffered by the time the browser opens /music/stream/<token>.
		buf.Start()
	}
	return s.registerBufferGrant(userKey, pluginID, isPrefetch, reqSeq, buf, targetURL, mergedHeaders)
}

func (s *MusicDiscoverService) registerBufferGrant(
	userKey string,
	pluginID string,
	isPrefetch bool,
	reqSeq uint64,
	buf *musicStreamBuffer,
	targetURL string,
	mergedHeaders map[string]string,
) string {
	var raw [24]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])

	now := s.now()
	grant := musicStreamGrant{
		userKey:   userKey,
		pluginID:  pluginID,
		targetURL: targetURL,
		userAgent: musicDefaultProxyUA,
		headers:   mergedHeaders,
		buffer:    buf,
		expiresAt: now.Add(musicStreamGrantTTL),
	}

	var toCancel []*musicStreamBuffer
	var toClose []*musicStreamBuffer

	s.mu.Lock()
	if len(s.grants) >= maxMusicStreamGrantsMap {
		for k, g := range s.grants {
			if now.After(g.expiresAt) {
				if g.buffer != nil {
					toClose = append(toClose, g.buffer)
				}
				delete(s.grants, k)
			}
		}
	}

	// Cancel-on-skip: stop abandoned incomplete downloads for this user so rapid
	// skipping never piles up concurrent upstream transfers. Already-completed
	// buffers remain untouched in LRU / disk cache.
	// Guard with per-user arrival sequence (reqSeq) so an earlier slower RPC that
	// finishes out of order NEVER overwrites or cancels a newer track's buffer.
	stale := s.isStaleSeqLocked(userKey, isPrefetch, reqSeq)
	if stale {
		var activeBuf *musicStreamBuffer
		if activeTok := s.activeUserGrant[userKey]; activeTok != "" {
			activeBuf = s.grants[activeTok].buffer
		}
		if buf != nil && buf != activeBuf && !buf.IsDone() && !s.bufferReferencedByOtherUserLocked(buf, userKey) {
			toCancel = append(toCancel, buf)
		}
	} else if isPrefetch {
		var activeBuf *musicStreamBuffer
		if activeTok := s.activeUserGrant[userKey]; activeTok != "" {
			activeBuf = s.grants[activeTok].buffer
		}
		if prevTok := s.prefetchUserGrant[userKey]; prevTok != "" {
			if prev, ok := s.grants[prevTok]; ok && prev.buffer != nil && prev.buffer != buf && prev.buffer != activeBuf && !prev.buffer.IsDone() &&
				!s.bufferReferencedByOtherUserLocked(prev.buffer, userKey) {
				toCancel = append(toCancel, prev.buffer)
			}
		}
		s.prefetchUserGrant[userKey] = token
		s.prefetchUserSeq[userKey] = reqSeq
	} else {
		if prevTok := s.activeUserGrant[userKey]; prevTok != "" {
			if prev, ok := s.grants[prevTok]; ok && prev.buffer != nil && prev.buffer != buf && !prev.buffer.IsDone() &&
				!s.bufferReferencedByOtherUserLocked(prev.buffer, userKey) {
				toCancel = append(toCancel, prev.buffer)
			}
		}
		if prefTok := s.prefetchUserGrant[userKey]; prefTok != "" {
			if pref, ok := s.grants[prefTok]; ok && pref.buffer != nil && pref.buffer != buf && !pref.buffer.IsDone() &&
				!s.bufferReferencedByOtherUserLocked(pref.buffer, userKey) {
				toCancel = append(toCancel, pref.buffer)
			}
			delete(s.prefetchUserGrant, userKey)
		}
		s.activeUserGrant[userKey] = token
		s.activeUserSeq[userKey] = reqSeq
	}

	s.grants[token] = grant
	s.bufOrder = append(s.bufOrder, token)
	for len(s.bufOrder) > maxBufferedMusicStreams {
		evict := s.bufOrder[0]
		s.bufOrder = s.bufOrder[1:]
		if old, ok := s.grants[evict]; ok && old.buffer != nil {
			toClose = append(toClose, old.buffer)
			old.buffer = nil
			s.grants[evict] = old
		}
	}
	s.mu.Unlock()

	for _, b := range toCancel {
		b.CancelDownload()
	}
	for _, b := range toClose {
		b.Close()
	}
	return token
}

// bufferReferencedByOtherUserLocked reports whether any other user/session
// currently holds an active or prefetch grant referencing buf.
// Caller must hold s.mu.
func (s *MusicDiscoverService) bufferReferencedByOtherUserLocked(buf *musicStreamBuffer, excludeUserKey string) bool {
	if buf == nil {
		return false
	}
	for uk, tok := range s.activeUserGrant {
		if uk == excludeUserKey {
			continue
		}
		if g, ok := s.grants[tok]; ok && g.buffer == buf {
			return true
		}
	}
	for uk, tok := range s.prefetchUserGrant {
		if uk == excludeUserKey {
			continue
		}
		if g, ok := s.grants[tok]; ok && g.buffer == buf {
			return true
		}
	}
	return false
}

// promoteGrantIfPrefetch promotes a prefetched stream token to the user's
// active track as soon as the player begins streaming it (e.g. when the client
// consumed its cached prefetch response without another ResolveOnlineTrack RPC),
// preventing a subsequent next-track prefetch from canceling the now-playing track.
func (s *MusicDiscoverService) promoteGrantIfPrefetch(token string) {
	var toCancel *musicStreamBuffer
	s.mu.Lock()
	g, ok := s.grants[token]
	if ok && g.userKey != "" && s.prefetchUserGrant[g.userKey] == token {
		if prevTok := s.activeUserGrant[g.userKey]; prevTok != "" && prevTok != token {
			if prev, pok := s.grants[prevTok]; pok && prev.buffer != nil && prev.buffer != g.buffer && !prev.buffer.IsDone() &&
				!s.bufferReferencedByOtherUserLocked(prev.buffer, g.userKey) {
				toCancel = prev.buffer
			}
		}
		s.userPlaySeq[g.userKey]++
		s.activeUserGrant[g.userKey] = token
		s.activeUserSeq[g.userKey] = s.userPlaySeq[g.userKey]
		delete(s.prefetchUserGrant, g.userKey)
	}
	s.mu.Unlock()
	if toCancel != nil {
		toCancel.CancelDownload()
	}
}

func (s *MusicDiscoverService) lookupGrant(token string) (musicStreamGrant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.grants[token]
	if !ok {
		return musicStreamGrant{}, false
	}
	if s.now().After(g.expiresAt) {
		if g.buffer != nil {
			g.buffer.Close()
		}
		delete(s.grants, token)
		return musicStreamGrant{}, false
	}
	return g, true
}

// StreamHandler serves GET/HEAD /music/stream/{token}, serving Range requests
// from the single-flight download buffer (zero upstream stalls on seek or
// chunked browser reads) with fallback to direct upstream proxying, declarative
// plugin request headers (stripped across cross-host redirects), and CORS
// headers so Web Audio API (crossOrigin="anonymous") can decode cleanly.
func (s *MusicDiscoverService) StreamHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		token := strings.TrimSpace(r.PathValue("token"))
		if token == "" {
			token = strings.TrimPrefix(r.URL.Path, MusicStreamPrefix)
		}
		grant, ok := s.lookupGrant(token)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("progress") == "1" {
			if grant.buffer != nil {
				grant.buffer.ServeProgress(w)
			} else {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Access-Control-Allow-Origin", "*")
				_, _ = io.WriteString(w, `{"written":0,"total":-1,"done":false,"failed":false,"ratio":0}`)
			}
			return
		}
		s.promoteGrantIfPrefetch(token)
		if grant.buffer != nil && grant.buffer.ServeHTTP(w, r) {
			return
		}
		targetURL := grant.targetURL
		reqHeaders := grant.headers
		if grant.buffer != nil {
			if u, hdrs := grant.buffer.Target(); u != "" {
				targetURL = u
				if len(hdrs) > 0 {
					reqHeaders = hdrs
				}
			}
		}
		upReq, err := http.NewRequestWithContext(withStreamPlugin(r.Context(), grant.pluginID), r.Method, targetURL, nil)
		if err != nil {
			http.Error(w, "invalid stream url", http.StatusBadGateway)
			return
		}
		if rng := r.Header.Get("Range"); rng != "" {
			upReq.Header.Set("Range", rng)
		}
		if grant.userAgent != "" {
			upReq.Header.Set("User-Agent", grant.userAgent)
		}
		for k, v := range reqHeaders {
			if k != "" && v != "" {
				upReq.Header.Set(k, v)
			}
		}
		resp, err := s.httpClient.Do(upReq)
		if err != nil {
			if errors.Is(err, context.Canceled) || r.Context().Err() != nil {
				slog.DebugContext(r.Context(), "proxy online music stream canceled", "err", err)
				return
			}
			slog.WarnContext(r.Context(), "proxy online music stream", "err", err)
			http.Error(w, "upstream audio unavailable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()

		dst := w.Header()
		for _, hdr := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Cache-Control"} {
			if v := resp.Header.Get(hdr); v != "" {
				dst.Set(hdr, v)
			}
		}
		if dst.Get("Content-Type") == "" {
			dst.Set("Content-Type", "audio/mpeg")
		}
		if dst.Get("Accept-Ranges") == "" {
			dst.Set("Accept-Ranges", "bytes")
		}
		if dst.Get("Access-Control-Allow-Origin") == "" {
			dst.Set("Access-Control-Allow-Origin", "*")
		}
		w.WriteHeader(resp.StatusCode)
		if r.Method == http.MethodHead {
			return
		}
		_, _ = io.Copy(w, resp.Body)
	})
}

func defaultExtKeyForPlugin(pluginID string) string {
	switch pluginID {
	case "dev.mavio.music-qq":
		return "qqmusic"
	case "dev.mavio.music-netease":
		return "netease"
	case "dev.mavio.music-youtube":
		return "youtube"
	case "dev.mavio.music-tidal":
		return "tidal"
	case "dev.mavio.music-deezer":
		return "deezer"
	case "dev.mavio.music-apple":
		return "apple_music"
	case "dev.mavio.music-spotify":
		return "spotify"
	case "dev.mavio.music-listenbrainz":
		return "musicbrainz"
	default:
		return pluginID
	}
}

func convertMusicTrack(pluginID, pluginName, extKey string, tr *pluginv1.MusicTrack) *musicv1.OnlineMusicTrack {
	if tr == nil {
		return nil
	}
	var artistNames []string
	var artistID string
	for _, a := range tr.GetArtists() {
		if a.GetName() != "" {
			artistNames = append(artistNames, a.GetName())
		}
		if artistID == "" && a.GetId() != "" {
			artistID = a.GetId()
		}
	}
	var albumName, albumID string
	if alb := tr.GetAlbum(); alb != nil {
		albumName = alb.GetName()
		albumID = alb.GetId()
	}
	cover := tr.GetCoverUrl()
	if cover == "" && tr.GetAlbum() != nil {
		cover = tr.GetAlbum().GetImageUrl()
	}
	return musicv1.OnlineMusicTrack_builder{
		PluginId:      proto.String(pluginID),
		PluginName:    proto.String(pluginName),
		ExternalIdKey: proto.String(extKey),
		ExternalId:    proto.String(tr.GetId()),
		Title:         proto.String(tr.GetTitle()),
		Artist:        proto.String(strings.Join(artistNames, " / ")),
		ArtistId:      proto.String(artistID),
		Album:         proto.String(albumName),
		AlbumId:       proto.String(albumID),
		CoverUrl:      proto.String(cover),
		Year:          proto.Int32(tr.GetYear()),
		DurationMs:    proto.Int64(tr.GetDurationMs()),
		Kind:          proto.String("track"),
		Liked:         proto.Bool(tr.GetLiked()),
		QualityHint:   proto.String(tr.GetQualityHint()),
		Unavailable:   proto.Bool(tr.GetUnavailable()),
		MvId:          proto.String(tr.GetMvId()),
		IsVideo:       proto.Bool(tr.GetIsVideo()),
	}.Build()
}

func convertMusicVideo(pluginID, pluginName string, v *pluginv1.MusicVideoRef) *musicv1.OnlineMusicVideo {
	if v == nil || strings.TrimSpace(v.GetId()) == "" {
		return nil
	}
	var artistNames []string
	var artistID string
	for _, a := range v.GetArtists() {
		if a.GetName() != "" {
			artistNames = append(artistNames, a.GetName())
		}
		if artistID == "" && a.GetId() != "" {
			artistID = a.GetId()
		}
	}
	kind := strings.TrimSpace(v.GetKind())
	if kind == "" {
		kind = "mv"
	}
	return musicv1.OnlineMusicVideo_builder{
		PluginId:        proto.String(pluginID),
		PluginName:      proto.String(pluginName),
		MvId:            proto.String(v.GetId()),
		Title:           proto.String(v.GetTitle()),
		Artist:          proto.String(strings.Join(artistNames, " / ")),
		ArtistId:        proto.String(artistID),
		CoverUrl:        proto.String(v.GetCoverUrl()),
		DurationMs:      proto.Int64(v.GetDurationMs()),
		ResolutionLabel: proto.String(v.GetResolutionLabel()),
		VideoKind:       proto.String(kind),
		TrackId:         proto.String(v.GetTrackId()),
		Year:            proto.Int32(v.GetYear()),
		PlayCount:       proto.Int64(v.GetPlayCount()),
	}.Build()
}

func convertMusicAlbum(pluginID, pluginName string, a *pluginv1.MusicAlbumRef) *musicv1.OnlineMusicAlbum {
	if a == nil {
		return nil
	}
	var artistNames []string
	var artistID string
	for _, ar := range a.GetArtists() {
		if ar.GetName() != "" {
			artistNames = append(artistNames, ar.GetName())
		}
		if artistID == "" && ar.GetId() != "" {
			artistID = ar.GetId()
		}
	}
	return musicv1.OnlineMusicAlbum_builder{
		PluginId:    proto.String(pluginID),
		PluginName:  proto.String(pluginName),
		Id:          proto.String(a.GetId()),
		Name:        proto.String(a.GetName()),
		ImageUrl:    proto.String(a.GetImageUrl()),
		Artist:      proto.String(strings.Join(artistNames, " / ")),
		ArtistId:    proto.String(artistID),
		Released:    proto.String(a.GetReleased()),
		Saved:       proto.Bool(a.GetSaved()),
		Description: proto.String(a.GetDescription()),
		TrackCount:  proto.Int32(a.GetTrackCount()),
	}.Build()
}

func convertMusicArtist(pluginID, pluginName string, ar *pluginv1.MusicArtistRef) *musicv1.OnlineMusicArtist {
	if ar == nil {
		return nil
	}
	return musicv1.OnlineMusicArtist_builder{
		PluginId:   proto.String(pluginID),
		PluginName: proto.String(pluginName),
		Id:         proto.String(ar.GetId()),
		Name:       proto.String(ar.GetName()),
		ImageUrl:   proto.String(ar.GetImageUrl()),
		Following:  proto.Bool(ar.GetFollowing()),
		Bio:        proto.String(ar.GetBio()),
	}.Build()
}

func convertMusicPlaylist(pluginID, pluginName string, pl *pluginv1.MusicPlaylistRef) *musicv1.OnlineMusicPlaylist {
	if pl == nil {
		return nil
	}
	return musicv1.OnlineMusicPlaylist_builder{
		PluginId:    proto.String(pluginID),
		PluginName:  proto.String(pluginName),
		Id:          proto.String(pl.GetId()),
		Name:        proto.String(pl.GetName()),
		ImageUrl:    proto.String(pl.GetImageUrl()),
		Description: proto.String(pl.GetDescription()),
		Owner:       proto.String(pl.GetOwner()),
		TrackCount:  proto.Int32(pl.GetTrackCount()),
		PlayCount:   proto.Int64(pl.GetPlayCount()),
		Mine:        proto.Bool(pl.GetMine()),
		Saved:       proto.Bool(pl.GetSaved()),
		Fixed:       proto.Bool(pl.GetFixed()),
	}.Build()
}

func convertMusicStation(pluginID, pluginName string, st *pluginv1.MusicStationRef) *musicv1.OnlineMusicStation {
	if st == nil {
		return nil
	}
	return musicv1.OnlineMusicStation_builder{
		PluginId:    proto.String(pluginID),
		PluginName:  proto.String(pluginName),
		Id:          proto.String(st.GetId()),
		Name:        proto.String(st.GetName()),
		Description: proto.String(st.GetDescription()),
		ImageUrl:    proto.String(st.GetImageUrl()),
	}.Build()
}

func convertMusicSection(pluginID, pluginName, extKey string, sec *pluginv1.MusicSection) *musicv1.OnlineMusicSection {
	out := musicv1.OnlineMusicSection_builder{
		Id:           proto.String(pluginID + ":" + sec.GetId()),
		PluginId:     proto.String(pluginID),
		PluginName:   proto.String(pluginName),
		Title:        proto.String(sec.GetTitle()),
		Subtitle:     proto.String(sec.GetSubtitle()),
		Kind:         proto.String(sec.GetKind()),
		MorePage:     proto.String(sec.GetMorePage()),
		EmptyMessage: proto.String(sec.GetEmptyMessage()),
	}
	for _, tr := range sec.GetTracks() {
		if converted := convertMusicTrack(pluginID, pluginName, extKey, tr); converted != nil {
			out.Tracks = append(out.Tracks, converted)
		}
	}
	for _, a := range sec.GetAlbums() {
		if converted := convertMusicAlbum(pluginID, pluginName, a); converted != nil {
			out.Albums = append(out.Albums, converted)
		}
	}
	for _, ar := range sec.GetArtists() {
		if converted := convertMusicArtist(pluginID, pluginName, ar); converted != nil {
			out.Artists = append(out.Artists, converted)
		}
	}
	for _, pl := range sec.GetPlaylists() {
		if converted := convertMusicPlaylist(pluginID, pluginName, pl); converted != nil {
			out.Playlists = append(out.Playlists, converted)
		}
	}
	for _, st := range sec.GetStations() {
		if converted := convertMusicStation(pluginID, pluginName, st); converted != nil {
			out.Stations = append(out.Stations, converted)
		}
	}
	for _, ln := range sec.GetLinks() {
		if ln == nil || ln.GetPage() == "" {
			continue
		}
		out.Links = append(out.Links, musicv1.OnlineMusicLink_builder{
			PluginId: proto.String(pluginID),
			Title:    proto.String(ln.GetTitle()),
			Subtitle: proto.String(ln.GetSubtitle()),
			ImageUrl: proto.String(ln.GetImageUrl()),
			Page:     proto.String(ln.GetPage()),
		}.Build())
	}
	for _, v := range sec.GetVideos() {
		if cv := convertMusicVideo(pluginID, pluginName, v); cv != nil {
			out.Videos = append(out.Videos, cv)
		}
	}
	return out.Build()
}

func interleaveTracks(lists [][]*musicv1.OnlineMusicTrack) []*musicv1.OnlineMusicTrack {
	return interleaveSlice(lists, func(tr *musicv1.OnlineMusicTrack) string {
		return tr.GetPluginId() + ":" + tr.GetExternalIdKey() + ":" + tr.GetExternalId()
	})
}

func interleaveSlice[T any](lists [][]T, keyFn func(T) string) []T {
	var merged []T
	seen := make(map[string]struct{})
	maxLen := 0
	for _, list := range lists {
		maxLen = max(maxLen, len(list))
	}
	for idx := range maxLen {
		for _, list := range lists {
			if idx >= len(list) {
				continue
			}
			item := list[idx]
			k := keyFn(item)
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			merged = append(merged, item)
		}
	}
	return merged
}

var preferredMusicExtKeys = []string{
	"qqmusic", "netease", "youtube", "spotify", "apple_music", "isrc", "musicbrainz_track", "listenbrainz", "itunes_album", "musicbrainz_release_group", "musicbrainz_album", "musicbrainz_artist",
}

func discoveredTitleToOnlineTrack(pluginID, pluginName string, t *pluginv1.DiscoveredTitle) *musicv1.OnlineMusicTrack {
	if t == nil {
		return nil
	}
	extKey, extID := pickPrimaryExternalID(t.GetExternalIds())
	if extKey == "" || extID == "" {
		return nil
	}
	artist, title := splitArtistTitle(t.GetName())
	kind := "track"
	switch t.GetMediaKind() {
	case pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM:
		kind = "album"
	case pluginv1.MediaKind_MEDIA_KIND_MUSIC_ARTIST:
		kind = "artist"
	}
	return musicv1.OnlineMusicTrack_builder{
		PluginId:      proto.String(pluginID),
		PluginName:    proto.String(pluginName),
		ExternalIdKey: proto.String(extKey),
		ExternalId:    proto.String(extID),
		Title:         proto.String(title),
		Artist:        proto.String(artist),
		CoverUrl:      proto.String(t.GetPosterUrl()),
		Year:          proto.Int32(t.GetYear()),
		Kind:          proto.String(kind),
	}.Build()
}

func pickPrimaryExternalID(ids map[string]string) (string, string) {
	for _, k := range preferredMusicExtKeys {
		if v := strings.TrimSpace(ids[k]); v != "" {
			return k, v
		}
	}
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if v := strings.TrimSpace(ids[k]); v != "" {
			return k, v
		}
	}
	return "", ""
}

func splitArtistTitle(raw string) (artist, title string) {
	raw = strings.TrimSpace(raw)
	if a, t, ok := strings.Cut(raw, " - "); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(t) != "" {
		return strings.TrimSpace(a), strings.TrimSpace(t)
	}
	return "", raw
}

func nonEmptyStrings(parts ...string) []string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func isChineseLocale(lang string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "zh")
}

func localizedMusicPluginName(id, fallback, lang string) string {
	if !isChineseLocale(lang) {
		return fallback
	}
	switch id {
	case "dev.mavio.music-qq":
		return "QQ 音乐"
	case "dev.mavio.music-netease":
		return "网易云音乐"
	case "dev.mavio.music-youtube":
		return "YouTube Music"
	case "dev.mavio.music-tidal":
		return "TIDAL"
	case "dev.mavio.music-deezer":
		return "Deezer"
	case "dev.mavio.music-apple":
		return "Apple Music"
	case "dev.mavio.music-spotify":
		return "Spotify"
	case "dev.mavio.music-listenbrainz":
		return "ListenBrainz"
	default:
		return fallback
	}
}

func localizedMusicCatalogName(catalogID, fallback, lang string) string {
	if !isChineseLocale(lang) {
		return fallback
	}
	switch catalogID {
	case "qq_hot":
		return "QQ 音乐热歌榜"
	case "qq_new":
		return "QQ 音乐新歌榜"
	case "qq_pop":
		return "QQ 音乐流行指数榜"
	case "netease_hot":
		return "网易云热歌榜"
	case "netease_new":
		return "网易云新歌榜"
	case "netease_soaring":
		return "网易云飙升榜"
	case "netease_original":
		return "网易云原创榜"
	case "deezer_top_tracks":
		return "Deezer 全球热歌榜"
	case "deezer_top_albums":
		return "Deezer 热门专辑"
	case "tidal_top_tracks":
		return "TIDAL 热门歌曲"
	case "tidal_new_albums":
		return "TIDAL 新碟发行"
	case "apple_top_songs":
		return "Apple Music 热门歌曲"
	case "apple_top_albums":
		return "Apple Music 热门专辑"
	case "spotify_new_releases":
		return "Spotify 新发行专辑"
	case "spotify_top_tracks":
		return "Spotify 个人热曲"
	case "lb_weekly_jams":
		return "ListenBrainz 每周常听"
	case "lb_weekly_exploration":
		return "ListenBrainz 每周探索"
	case "lb_music_neighbors":
		return "ListenBrainz 音乐邻居"
	case "yt_trending_music":
		return "YouTube Music 热门趋势"
	default:
		return fallback
	}
}

func canonicalTrackMappingKey(title, artist string, itemID core.ID) string {
	nt := music.NormalizeKey(title)
	na := music.NormalizeKey(music.FirstArtist(artist))
	if nt != "" && na != "" {
		return na + "|" + nt
	}
	if !itemID.IsZero() {
		return "item:" + itemID.String()
	}
	if nt != "" {
		return "|" + nt
	}
	return ""
}

func userScopesForCtx(ctx context.Context) []string {
	if p, ok := auth.FromContext(ctx); ok && !p.User.ID.IsZero() {
		return []string{p.User.ID.String(), ""}
	}
	return []string{""}
}

func (s *MusicDiscoverService) lookupSavedMappings(ctx context.Context, itemID core.ID, title, artist, mediaType string) []core.TrackSourceMapping {
	if s.store == nil {
		return nil
	}
	wantMT := ""
	if mediaType != "" {
		wantMT = core.NormalizeTrackMediaType(mediaType)
	}
	scopes := userScopesForCtx(ctx)
	seen := map[core.ID]bool{}
	var out []core.TrackSourceMapping
	appendUnique := func(rows []core.TrackSourceMapping) {
		for _, r := range rows {
			if seen[r.ID] {
				continue
			}
			if wantMT != "" && core.NormalizeTrackMediaType(r.MediaType) != wantMT {
				continue
			}
			seen[r.ID] = true
			out = append(out, r)
		}
	}
	if !itemID.IsZero() {
		if rows, err := s.store.TrackSourceMappings().ListByItemID(ctx, itemID, scopes...); err == nil {
			appendUnique(rows)
		}
	}
	if ck := canonicalTrackMappingKey(title, artist, itemID); ck != "" {
		if rows, err := s.store.TrackSourceMappings().ListByCanonicalKey(ctx, ck, scopes...); err == nil {
			appendUnique(rows)
		}
	}
	return out
}

func (s *MusicDiscoverService) hasPinnedOverride(ctx context.Context, localIDStr, pluginID, extID, title, artist string, _ int64, allowRescue bool) bool {
	if s.store == nil {
		return false
	}
	var itemID core.ID
	if localIDStr != "" {
		itemID, _ = core.ParseID(localIDStr)
	}
	for _, sm := range s.lookupSavedMappings(ctx, itemID, title, artist, core.TrackMediaTypeAudio) {
		if !sm.Pinned || sm.PluginID == "" || sm.ExternalID == "" {
			continue
		}
		if sm.PluginID == pluginID && sm.ExternalID != extID {
			return true
		}
		if allowRescue && sm.PluginID != pluginID {
			return true
		}
	}
	return false
}

func (s *MusicDiscoverService) invalidateLyricsCache(title, pluginID, extID string) {
	normTitle := strings.ToLower(strings.TrimSpace(title))
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.lyricsCache) == 0 {
		return
	}
	for k := range s.lyricsCache {
		parts := strings.Split(k, "\x00")
		if len(parts) < 4 {
			delete(s.lyricsCache, k)
			continue
		}
		if (normTitle != "" && parts[2] == normTitle) ||
			(pluginID != "" && extID != "" && parts[0] == pluginID && parts[1] == extID) ||
			(normTitle == "" && pluginID == "") {
			delete(s.lyricsCache, k)
		}
	}
}

func (s *MusicDiscoverService) rememberTrackMapping(
	ctx context.Context,
	itemID core.ID,
	pluginID, extKey, extID, title, artist, album, coverURL string,
	durationMs int64,
	confidence float64,
	pinned bool,
) {
	if s.store == nil || pluginID == "" || extID == "" {
		return
	}
	ck := canonicalTrackMappingKey(title, artist, itemID)
	if ck == "" {
		return
	}
	if extKey == "" {
		extKey = defaultExtKeyForPlugin(pluginID)
	}
	// Do not downgrade an existing global pinned mapping during automatic rescue memory.
	if !pinned {
		if rows, err := s.store.TrackSourceMappings().ListByCanonicalKey(ctx, ck, ""); err == nil {
			for _, ex := range rows {
				if ex.PluginID == pluginID && ex.ExternalID == extID && ex.Pinned {
					return
				}
			}
		}
	}
	_ = s.store.TrackSourceMappings().Upsert(ctx, &core.TrackSourceMapping{
		CanonicalKey:  ck,
		ItemID:        itemID,
		PluginID:      pluginID,
		ExternalIDKey: extKey,
		ExternalID:    extID,
		Title:         title,
		Artist:        artist,
		Album:         album,
		CoverURL:      coverURL,
		DurationMs:    durationMs,
		Confidence:    confidence,
		Pinned:        pinned,
	})
}

func trackSourceMappingToProto(m core.TrackSourceMapping) *musicv1.TrackSourceMapping {
	var itemStr string
	if !m.ItemID.IsZero() {
		itemStr = m.ItemID.String()
	}
	return musicv1.TrackSourceMapping_builder{
		Id:            proto.String(m.ID.String()),
		CanonicalKey:  proto.String(m.CanonicalKey),
		ItemId:        proto.String(itemStr),
		Isrc:          proto.String(m.ISRC),
		MusicbrainzId: proto.String(m.MusicBrainzID),
		PluginId:      proto.String(m.PluginID),
		ExternalIdKey: proto.String(m.ExternalIDKey),
		ExternalId:    proto.String(m.ExternalID),
		Title:         proto.String(m.Title),
		Artist:        proto.String(m.Artist),
		Album:         proto.String(m.Album),
		CoverUrl:      proto.String(m.CoverURL),
		DurationMs:    proto.Int64(m.DurationMs),
		Confidence:    proto.Float64(m.Confidence),
		Pinned:        proto.Bool(m.Pinned),
		UpdatedAt:     timestamppb.New(m.UpdatedAt),
		MediaType:     proto.String(core.NormalizeTrackMediaType(m.MediaType)),
	}.Build()
}

// BindTrackSource persists a per-user canonical track <-> streaming source
// mapping so explicit source corrections are remembered without overwriting
// other household members' or global archiver mappings.
func (s *MusicDiscoverService) BindTrackSource(ctx context.Context, req *musicv1.BindTrackSourceRequest) (*musicv1.BindTrackSourceResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "store unavailable")
	}
	var itemID core.ID
	if raw := strings.TrimSpace(req.GetItemId()); raw != "" {
		id, err := core.ParseID(raw)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid item_id: %v", err)
		}
		if it, ierr := s.store.Items().Get(ctx, id); ierr == nil {
			if !p.User.CanAccess(&it) {
				return nil, connect.NewError(connect.CodePermissionDenied, "cannot access item")
			}
		} else if !errors.Is(ierr, core.ErrNotFound) {
			return nil, connectError(ctx, ierr)
		}
		itemID = id
	}
	ck := strings.TrimSpace(req.GetCanonicalKey())
	if ck == "" {
		ck = canonicalTrackMappingKey(req.GetTitle(), req.GetArtist(), itemID)
	}
	if ck == "" && req.GetIsrc() != "" {
		ck = "isrc:" + strings.TrimSpace(req.GetIsrc())
	}
	if ck == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "require item_id, canonical_key, isrc, or title+artist")
	}
	extKey := strings.TrimSpace(req.GetExternalIdKey())
	if extKey == "" {
		extKey = defaultExtKeyForPlugin(req.GetPluginId())
	}
	userScope := p.User.ID.String()
	pluginID := strings.TrimSpace(req.GetPluginId())
	mediaType := core.NormalizeTrackMediaType(strings.TrimSpace(req.GetMediaType()))
	if req.GetPinned() {
		_ = s.store.TrackSourceMappings().UnpinForPlugin(ctx, userScope, ck, itemID, mediaType, pluginID)
	}
	m := core.TrackSourceMapping{
		UserScope:     userScope,
		CanonicalKey:  ck,
		MediaType:     mediaType,
		ItemID:        itemID,
		ISRC:          strings.TrimSpace(req.GetIsrc()),
		MusicBrainzID: strings.TrimSpace(req.GetMusicbrainzId()),
		PluginID:      pluginID,
		ExternalIDKey: extKey,
		ExternalID:    strings.TrimSpace(req.GetExternalId()),
		Title:         strings.TrimSpace(req.GetTitle()),
		Artist:        strings.TrimSpace(req.GetArtist()),
		Album:         strings.TrimSpace(req.GetAlbum()),
		CoverURL:      strings.TrimSpace(req.GetCoverUrl()),
		DurationMs:    req.GetDurationMs(),
		Confidence:    1.0,
		Pinned:        req.GetPinned(),
	}
	if err := s.store.TrackSourceMappings().Upsert(ctx, &m); err != nil {
		return nil, connectError(ctx, err)
	}
	if mediaType == core.TrackMediaTypeAudio {
		s.invalidateLyricsCache(m.Title, m.PluginID, m.ExternalID)
	}
	return musicv1.BindTrackSourceResponse_builder{
		Mapping: trackSourceMappingToProto(m),
	}.Build(), nil
}

// ListTrackSourceMappings queries persisted track <-> platform mappings visible
// to the caller (their own personal pins + global mappings).
func (s *MusicDiscoverService) ListTrackSourceMappings(ctx context.Context, req *musicv1.ListTrackSourceMappingsRequest) (*musicv1.ListTrackSourceMappingsResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	if s.store == nil {
		return &musicv1.ListTrackSourceMappingsResponse{}, nil
	}
	scopes := userScopesForCtx(ctx)
	var (
		rows []core.TrackSourceMapping
		err  error
	)
	switch {
	case strings.TrimSpace(req.GetItemId()) != "":
		id, perr := core.ParseID(strings.TrimSpace(req.GetItemId()))
		if perr != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid item_id: %v", perr)
		}
		rows, err = s.store.TrackSourceMappings().ListByItemID(ctx, id, scopes...)
	case strings.TrimSpace(req.GetCanonicalKey()) != "":
		rows, err = s.store.TrackSourceMappings().ListByCanonicalKey(ctx, strings.TrimSpace(req.GetCanonicalKey()), scopes...)
	case strings.TrimSpace(req.GetPluginId()) != "" && strings.TrimSpace(req.GetExternalId()) != "":
		rows, err = s.store.TrackSourceMappings().ListByExternal(ctx, strings.TrimSpace(req.GetPluginId()), strings.TrimSpace(req.GetExternalId()), scopes...)
	default:
		return &musicv1.ListTrackSourceMappingsResponse{}, nil
	}
	if err != nil {
		return nil, connectError(ctx, err)
	}
	filterMT := strings.TrimSpace(req.GetMediaType())
	if filterMT != "" {
		filterMT = core.NormalizeTrackMediaType(filterMT)
	}
	out := make([]*musicv1.TrackSourceMapping, 0, len(rows))
	for _, r := range rows {
		if filterMT != "" && core.NormalizeTrackMediaType(r.MediaType) != filterMT {
			continue
		}
		out = append(out, trackSourceMappingToProto(r))
	}
	return musicv1.ListTrackSourceMappingsResponse_builder{Mappings: out}.Build(), nil
}

// DeleteTrackSourceMapping deletes a persisted track source mapping owned by
// the caller (or any mapping when called by an administrator).
func (s *MusicDiscoverService) DeleteTrackSourceMapping(ctx context.Context, req *musicv1.DeleteTrackSourceMappingRequest) (*musicv1.DeleteTrackSourceMappingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "store unavailable")
	}
	id, err := core.ParseID(strings.TrimSpace(req.GetId()))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid id: %v", err)
	}
	existing, err := s.store.TrackSourceMappings().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if !p.User.IsAdmin() && existing.UserScope != p.User.ID.String() {
		return nil, connect.NewError(connect.CodePermissionDenied, "cannot delete another user's or global track mapping")
	}
	if err := s.store.TrackSourceMappings().Delete(ctx, id); err != nil {
		return nil, connectError(ctx, err)
	}
	s.invalidateLyricsCache(existing.Title, existing.PluginID, existing.ExternalID)
	return &musicv1.DeleteTrackSourceMappingResponse{}, nil
}

package rpc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

	"github.com/mavioai/mavio/libs/core"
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

const (
	musicStreamGrantTTL     = 2 * time.Hour
	musicPluginCallTimeout  = 10 * time.Second
	musicLyricsCallTimeout  = 4 * time.Second
	musicDefaultProxyUA     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	maxMusicStreamGrantsMap = 512
)

type musicStreamGrant struct {
	targetURL string
	referer   string
	userAgent string
	headers   map[string]string
	expiresAt time.Time
}

// MusicDiscoverService implements mavio.music.v1.MusicDiscoverService and
// serves short-lived proxied audio streams for online tracks.
type MusicDiscoverService struct {
	plugins    func() []MusicDiscoverPlugin
	store      core.Store
	httpClient *http.Client
	now        func() time.Time

	mu     sync.Mutex
	grants map[string]musicStreamGrant
}

var _ musicv1connect.MusicDiscoverServiceHandler = (*MusicDiscoverService)(nil)

// NewMusicDiscoverService returns a MusicDiscoverService backed by plugins and
// an optional store (used to detect local lossless copies of online tracks).
func NewMusicDiscoverService(plugins func() []MusicDiscoverPlugin, store ...core.Store) *MusicDiscoverService {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 15 * time.Second
	var st core.Store
	if len(store) > 0 {
		st = store[0]
	}
	return &MusicDiscoverService{
		plugins:    plugins,
		store:      st,
		httpClient: &http.Client{Transport: transport},
		now:        time.Now,
		grants:     make(map[string]musicStreamGrant),
	}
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
func (s *MusicDiscoverService) GetOnlineMusicHome(ctx context.Context, req *musicv1.GetOnlineMusicHomeRequest) (*musicv1.GetOnlineMusicHomeResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pls := s.allPlugins()
	lang := strings.TrimSpace(req.GetLanguage())
	filterPlugin := strings.TrimSpace(req.GetPluginId())

	var platforms []*musicv1.OnlineMusicPlatform
	var targets []MusicDiscoverPlugin
	for _, pl := range pls {
		if pl.Platform == nil && pl.Discovery == nil {
			continue
		}
		platforms = append(platforms, musicv1.OnlineMusicPlatform_builder{
			PluginId:            proto.String(pl.ID),
			Name:                proto.String(localizedMusicPluginName(pl.ID, pl.Name, lang)),
			SupportsComments:    proto.Bool(pl.ID == "dev.mavio.music-qq" || pl.ID == "dev.mavio.music-netease"),
			SupportsFavorites:   proto.Bool(pl.ID == "dev.mavio.music-qq" || pl.ID == "dev.mavio.music-netease"),
			SupportsUserLibrary: proto.Bool(pl.ID == "dev.mavio.music-qq" || pl.ID == "dev.mavio.music-netease"),
		}.Build())
		if pl.Platform != nil && (filterPlugin == "" || filterPlugin == pl.ID) {
			targets = append(targets, pl)
		}
	}
	if len(targets) == 0 {
		return musicv1.GetOnlineMusicHomeResponse_builder{
			Available: proto.Bool(len(pls) > 0),
			Platforms: platforms,
		}.Build(), nil
	}

	perPlugin := make([][]*musicv1.OnlineMusicSection, len(targets))
	var g errgroup.Group
	g.SetLimit(6)
	for i, pl := range targets {
		g.Go(func() error {
			pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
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
			perPlugin[i] = secs
			return nil
		})
	}
	_ = g.Wait()

	// Organize sections by kind: daily_picks -> playlists -> albums -> stations -> tracks.
	kindOrder := []string{"daily_picks", "playlists", "albums", "stations", "artists", "tracks"}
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

	return musicv1.SearchOnlineMusicRichResponse_builder{
		Tracks:    tracks,
		Albums:    interleaveSlice(albumLists, func(a *musicv1.OnlineMusicAlbum) string { return a.GetPluginId() + ":" + a.GetId() }),
		Artists:   interleaveSlice(artistLists, func(a *musicv1.OnlineMusicArtist) string { return a.GetPluginId() + ":" + a.GetId() }),
		Playlists: interleaveSlice(playlistLists, func(p *musicv1.OnlineMusicPlaylist) string { return p.GetPluginId() + ":" + p.GetId() }),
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
	return musicv1.GetOnlineArtistResponse_builder{
		Artist: convertMusicArtist(pl.ID, plName, resp.GetArtist()),
		Tracks: tracks,
		Albums: albums,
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
func (s *MusicDiscoverService) GetOnlineTrackComments(ctx context.Context, req *musicv1.GetOnlineTrackCommentsRequest) (*musicv1.GetOnlineTrackCommentsResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pl, ok := s.findPlugin(req.GetPluginId())
	if !ok || pl.Platform == nil {
		return &musicv1.GetOnlineTrackCommentsResponse{}, nil
	}
	pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
	defer cancel()
	resp, err := pl.Platform.GetMusicTrackComments(pctx, pluginv1.GetMusicTrackCommentsRequest_builder{
		TrackId: proto.String(req.GetTrackId()),
		Offset:  proto.Int32(req.GetOffset()),
		Limit:   proto.Int32(req.GetLimit()),
	}.Build())
	if err != nil {
		slog.DebugContext(ctx, "get track comments", "plugin", pl.ID, "err", err)
		return &musicv1.GetOnlineTrackCommentsResponse{}, nil
	}
	comments := make([]*musicv1.OnlineTrackComment, 0, len(resp.GetComments()))
	for _, c := range resp.GetComments() {
		comments = append(comments, musicv1.OnlineTrackComment_builder{
			Id:        proto.String(c.GetId()),
			Author:    proto.String(c.GetAuthor()),
			AvatarUrl: proto.String(c.GetAvatarUrl()),
			Text:      proto.String(c.GetText()),
			TimeMs:    proto.Int64(c.GetTimeMs()),
			Likes:     proto.Int32(c.GetLikes()),
			Liked:     proto.Bool(c.GetLiked()),
			Hot:       proto.Bool(c.GetHot()),
		}.Build())
	}
	return musicv1.GetOnlineTrackCommentsResponse_builder{
		Comments: comments,
		Total:    proto.Int32(resp.GetTotal()),
		HasMore:  proto.Bool(resp.GetHasMore()),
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

// ResolveOnlineTrack resolves a playable audio stream URL (minting a proxied
// /music/stream/<token> grant) and fetches synced lyrics in parallel.
func (s *MusicDiscoverService) ResolveOnlineTrack(ctx context.Context, req *musicv1.ResolveOnlineTrackRequest) (*musicv1.ResolveOnlineTrackResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	pluginID := strings.TrimSpace(req.GetPluginId())
	extKey := strings.TrimSpace(req.GetExternalIdKey())
	extID := strings.TrimSpace(req.GetExternalId())
	title := strings.TrimSpace(req.GetTitle())
	artist := strings.TrimSpace(req.GetArtist())
	quality := strings.TrimSpace(req.GetQuality())

	type resolvedStream struct {
		url         string
		sourceName  string
		quality     string
		bitrateKbps int32
		headers     map[string]string
	}
	var (
		stream     resolvedStream
		lyricsResp *libraryv1.GetLyricsResponse
		localID    string
	)

	var g errgroup.Group
	g.Go(func() error {
		u, name, qual, br, hdrs := s.resolveStreamURL(ctx, pluginID, extKey, extID, title, artist, quality)
		stream = resolvedStream{url: u, sourceName: name, quality: qual, bitrateKbps: br, headers: hdrs}
		return nil
	})
	g.Go(func() error {
		lyricsResp = s.resolveLyrics(ctx, pluginID, extID, title, artist)
		return nil
	})
	g.Go(func() error {
		localID = s.findLocalTrackID(ctx, title, artist)
		return nil
	})
	_ = g.Wait()

	if stream.url == "" && localID == "" {
		return nil, connect.Errorf(connect.CodeNotFound, "no playable audio stream found for %q", title)
	}
	var streamPath string
	if stream.url != "" {
		token := s.mintGrant(stream.url, stream.headers)
		streamPath = MusicStreamPrefix + token
	}
	return musicv1.ResolveOnlineTrackResponse_builder{
		StreamPath:  proto.String(streamPath),
		SourceName:  proto.String(stream.sourceName),
		Lyrics:      lyricsResp,
		Quality:     proto.String(stream.quality),
		BitrateKbps: proto.Int32(stream.bitrateKbps),
		LocalItemId: proto.String(localID),
	}.Build(), nil
}

func (s *MusicDiscoverService) resolveStreamURL(ctx context.Context, pluginID, extKey, extID, title, artist, quality string) (string, string, string, int32, map[string]string) {
	// 1. Prefer the owning plugin's quality-aware GetMusicStream if available.
	if pl, ok := s.findPlugin(pluginID); ok {
		if pl.Platform != nil && extID != "" {
			pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
			resp, err := pl.Platform.GetMusicStream(pctx, pluginv1.GetMusicStreamRequest_builder{
				TrackId: proto.String(extID),
				Quality: proto.String(quality),
			}.Build())
			cancel()
			if err == nil && strings.TrimSpace(resp.GetUrl()) != "" {
				return strings.TrimSpace(resp.GetUrl()), resp.GetSourceName(), resp.GetQuality(), resp.GetBitrateKbps(), resp.GetHeaders()
			}
		}
		if pl.MediaSources != nil {
			if u, name := callMediaSources(ctx, pl, title, map[string]string{extKey: extID}); u != "" {
				return u, name, "", 0, nil
			}
		}
	}

	// 2. Fallback: search other music plugins that support both Discovery and
	// Platform/MediaSources (e.g. an Apple Music chart track resolved via QQ SVIP
	// or NetEase, or a VIP-locked track resolved on the sibling platform).
	searchQuery := strings.TrimSpace(strings.Join(nonEmptyStrings(artist, title), " "))
	if searchQuery == "" {
		return "", "", "", 0, nil
	}
	pls := s.allPlugins()
	for _, pl := range pls {
		if pl.ID == pluginID || (pl.MediaSources == nil && pl.Platform == nil) || pl.Discovery == nil {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
		sr, err := pl.Discovery.SearchTitles(pctx, pluginv1.SearchTitlesRequest_builder{
			Query: proto.String(searchQuery),
			Page:  proto.Int32(1),
		}.Build())
		cancel()
		if err != nil || len(sr.GetTitles()) == 0 {
			continue
		}
		best := sr.GetTitles()[0]
		if len(best.GetExternalIds()) == 0 {
			continue
		}
		if pl.Platform != nil {
			_, bestID := pickPrimaryExternalID(best.GetExternalIds())
			if bestID != "" {
				sctx, scancel := context.WithTimeout(ctx, musicPluginCallTimeout)
				resp, err := pl.Platform.GetMusicStream(sctx, pluginv1.GetMusicStreamRequest_builder{
					TrackId: proto.String(bestID),
					Quality: proto.String(quality),
				}.Build())
				scancel()
				if err == nil && strings.TrimSpace(resp.GetUrl()) != "" {
					return strings.TrimSpace(resp.GetUrl()), resp.GetSourceName(), resp.GetQuality(), resp.GetBitrateKbps(), resp.GetHeaders()
				}
			}
		}
		if pl.MediaSources != nil {
			if u, name := callMediaSources(ctx, pl, best.GetName(), best.GetExternalIds()); u != "" {
				return u, name, "", 0, nil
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
			return u, name, "preview", 128, nil
		}
	}
	return "", "", "", 0, nil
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

func (s *MusicDiscoverService) resolveLyrics(ctx context.Context, pluginID, extID, title, artist string) *libraryv1.GetLyricsResponse {
	lctx, cancel := context.WithTimeout(ctx, musicLyricsCallTimeout)
	defer cancel()

	// 1. Direct download from the owning plugin when it supports lyrics.
	if pl, ok := s.findPlugin(pluginID); ok && pl.Lyrics != nil && extID != "" {
		if resp, err := pl.Lyrics.DownloadLyrics(lctx, pluginv1.DownloadLyricsRequest_builder{
			Id: proto.String(extID),
		}.Build()); err == nil && strings.TrimSpace(resp.GetContent()) != "" {
			if parsed, ok := metadata.ParseLyrics("track.lrc", resp.GetContent()); ok && len(parsed.Lines) > 0 {
				return lyricsToProto(parsed)
			}
		}
	}

	// 2. Fallback search across other lyrics-capable music plugins.
	if title == "" {
		return nil
	}
	var artists []string
	if artist != "" {
		artists = []string{artist}
	}
	for _, pl := range s.allPlugins() {
		if pl.Lyrics == nil || pl.ID == pluginID {
			continue
		}
		sr, err := pl.Lyrics.SearchLyrics(lctx, pluginv1.SearchLyricsRequest_builder{
			Name:    proto.String(title),
			Artists: artists,
		}.Build())
		if err != nil || len(sr.GetLyrics()) == 0 {
			continue
		}
		dl, err := pl.Lyrics.DownloadLyrics(lctx, pluginv1.DownloadLyricsRequest_builder{
			Id: proto.String(sr.GetLyrics()[0].GetId()),
		}.Build())
		if err != nil || strings.TrimSpace(dl.GetContent()) == "" {
			continue
		}
		if parsed, ok := metadata.ParseLyrics("track.lrc", dl.GetContent()); ok && len(parsed.Lines) > 0 {
			return lyricsToProto(parsed)
		}
	}
	return nil
}

// annotateLocalMatches checks whether the user's local/cloud music libraries
// already contain a matching track so the UI can show a "Local" badge and
// prioritize lossless local playback.
func (s *MusicDiscoverService) annotateLocalMatches(ctx context.Context, tracks []*musicv1.OnlineMusicTrack) {
	if s.store == nil || len(tracks) == 0 {
		return
	}
	p, err := principal(ctx)
	if err != nil {
		return
	}
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return
	}
	var musicLibIDs []core.ID
	for _, l := range libs {
		if l.Kind == core.LibraryMusic {
			musicLibIDs = append(musicLibIDs, l.ID)
		}
	}
	if len(musicLibIDs) == 0 {
		return
	}
	access := p.User.EffectiveAccess()
	page, err := s.store.Items().Query(ctx, core.ItemQuery{
		Kinds:      []core.ItemKind{core.KindTrack},
		LibraryIDs: musicLibIDs,
		Limits:     scopeLimits(&access, nil),
		Limit:      2000,
	})
	if err != nil || len(page.Items) == 0 {
		return
	}
	byKey := make(map[string]string, len(page.Items))
	for _, it := range page.Items {
		title := normalizeMusicKey(it.Name)
		if title == "" {
			continue
		}
		if len(it.Artists) > 0 {
			byKey[title+"|"+normalizeMusicKey(it.Artists[0])] = it.ID.String()
		}
		if _, exists := byKey[title]; !exists {
			byKey[title] = it.ID.String()
		}
	}
	for _, tr := range tracks {
		title := normalizeMusicKey(tr.GetTitle())
		if title == "" {
			continue
		}
		artist := normalizeMusicKey(firstArtist(tr.GetArtist()))
		if artist != "" {
			if id, ok := byKey[title+"|"+artist]; ok {
				tr.SetLocalItemId(id)
				continue
			}
		}
	}
}

func (s *MusicDiscoverService) findLocalTrackID(ctx context.Context, title, artist string) string {
	if s.store == nil || strings.TrimSpace(title) == "" {
		return ""
	}
	tr := musicv1.OnlineMusicTrack_builder{
		Title:  proto.String(title),
		Artist: proto.String(artist),
	}.Build()
	s.annotateLocalMatches(ctx, []*musicv1.OnlineMusicTrack{tr})
	return tr.GetLocalItemId()
}

func normalizeMusicKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if idx := strings.IndexAny(s, "（("); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func firstArtist(s string) string {
	for _, sep := range []string{" / ", "/", ",", "、"} {
		if head, _, ok := strings.Cut(s, sep); ok {
			return strings.TrimSpace(head)
		}
	}
	return strings.TrimSpace(s)
}

func (s *MusicDiscoverService) mintGrant(targetURL string, extraHeaders map[string]string) string {
	var raw [24]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])

	now := s.now()
	grant := musicStreamGrant{
		targetURL: targetURL,
		referer:   refererForStreamURL(targetURL),
		userAgent: musicDefaultProxyUA,
		headers:   extraHeaders,
		expiresAt: now.Add(musicStreamGrantTTL),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.grants) >= maxMusicStreamGrantsMap {
		for k, g := range s.grants {
			if now.After(g.expiresAt) {
				delete(s.grants, k)
			}
		}
	}
	s.grants[token] = grant
	return token
}

func (s *MusicDiscoverService) lookupGrant(token string) (musicStreamGrant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.grants[token]
	if !ok {
		return musicStreamGrant{}, false
	}
	if s.now().After(g.expiresAt) {
		delete(s.grants, token)
		return musicStreamGrant{}, false
	}
	return g, true
}

// StreamHandler serves GET/HEAD /music/stream/{token}, proxying the upstream
// audio stream with Range forwarding, platform Referer, and CORS headers so
// Web Audio API (crossOrigin="anonymous") can decode and analyze it cleanly.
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
		upReq, err := http.NewRequestWithContext(r.Context(), r.Method, grant.targetURL, nil)
		if err != nil {
			http.Error(w, "invalid stream url", http.StatusBadGateway)
			return
		}
		if rng := r.Header.Get("Range"); rng != "" {
			upReq.Header.Set("Range", rng)
		}
		if grant.referer != "" {
			upReq.Header.Set("Referer", grant.referer)
		}
		if grant.userAgent != "" {
			upReq.Header.Set("User-Agent", grant.userAgent)
		}
		for k, v := range grant.headers {
			if k != "" && v != "" {
				upReq.Header.Set(k, v)
			}
		}
		resp, err := s.httpClient.Do(upReq)
		if err != nil {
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
	case "dev.mavio.music-discover":
		return "apple_music"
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
		Id:         proto.String(pluginID + ":" + sec.GetId()),
		PluginId:   proto.String(pluginID),
		PluginName: proto.String(pluginName),
		Title:      proto.String(sec.GetTitle()),
		Subtitle:   proto.String(sec.GetSubtitle()),
		Kind:       proto.String(sec.GetKind()),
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

func refererForStreamURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case strings.HasSuffix(host, "qqmusic.qq.com") || strings.HasSuffix(host, "y.qq.com") || strings.HasSuffix(host, "gtimg.cn"):
		return "https://y.qq.com/"
	case strings.HasSuffix(host, "126.net") || strings.HasSuffix(host, "163.com"):
		return "https://music.163.com/"
	default:
		return ""
	}
}

var preferredMusicExtKeys = []string{
	"qqmusic", "netease", "youtube", "apple_music", "itunes_album", "musicbrainz_release_group", "musicbrainz_artist",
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
	case "dev.mavio.music-discover":
		return "全球音乐发现"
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
	case "apple_top_songs":
		return "Apple Music 热门歌曲"
	case "apple_top_albums":
		return "Apple Music 热门专辑"
	case "lb_fresh_releases":
		return "ListenBrainz 新发行"
	case "lastfm_top_artists":
		return "Last.fm 热门艺人"
	case "yt_trending_music":
		return "YouTube Music 热门趋势"
	default:
		return fallback
	}
}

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

	"github.com/mavioai/mavio/libs/metadata"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// MusicDiscoverPlugin is a ready music plugin exposing online discovery,
// playable media source resolution, and/or lyrics lookup.
type MusicDiscoverPlugin struct {
	ID           string
	Name         string
	Discovery    pluginv1connect.DiscoveryProviderServiceClient
	MediaSources pluginv1connect.MediaSourceProviderServiceClient
	Lyrics       pluginv1connect.LyricsProviderServiceClient
}

// MusicStreamPrefix is the URL prefix of the proxied online music audio stream.
const MusicStreamPrefix = "/music/stream/"

const (
	musicStreamGrantTTL     = 2 * time.Hour
	musicPluginCallTimeout  = 8 * time.Second
	musicLyricsCallTimeout  = 4 * time.Second
	musicDefaultProxyUA     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	maxMusicStreamGrantsMap = 512
)

type musicStreamGrant struct {
	targetURL string
	referer   string
	userAgent string
	expiresAt time.Time
}

// MusicDiscoverService implements mavio.music.v1.MusicDiscoverService and
// serves short-lived proxied audio streams for online tracks.
type MusicDiscoverService struct {
	plugins    func() []MusicDiscoverPlugin
	httpClient *http.Client
	now        func() time.Time

	mu     sync.Mutex
	grants map[string]musicStreamGrant
}

var _ musicv1connect.MusicDiscoverServiceHandler = (*MusicDiscoverService)(nil)

// NewMusicDiscoverService returns a MusicDiscoverService backed by plugins.
func NewMusicDiscoverService(plugins func() []MusicDiscoverPlugin) *MusicDiscoverService {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 15 * time.Second
	return &MusicDiscoverService{
		plugins:    plugins,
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
			pctx, cancel := context.WithTimeout(ctx, musicPluginCallTimeout)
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

	// Interleave tracks across platforms when searching all platforms so top
	// hits from every platform appear immediately.
	var merged []*musicv1.OnlineMusicTrack
	seen := make(map[string]struct{})
	maxLen := 0
	for _, list := range perPlugin {
		maxLen = max(maxLen, len(list))
	}
	for idx := range maxLen {
		for _, list := range perPlugin {
			if idx >= len(list) {
				continue
			}
			tr := list[idx]
			key := tr.GetPluginId() + ":" + tr.GetExternalIdKey() + ":" + tr.GetExternalId()
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			merged = append(merged, tr)
		}
	}
	return musicv1.SearchOnlineMusicResponse_builder{
		Tracks: merged,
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

	var (
		streamURL  string
		sourceName string
		lyricsResp *libraryv1.GetLyricsResponse
	)

	var g errgroup.Group
	g.Go(func() error {
		u, name := s.resolveStreamURL(ctx, pluginID, extKey, extID, title, artist)
		streamURL, sourceName = u, name
		return nil
	})
	g.Go(func() error {
		lyricsResp = s.resolveLyrics(ctx, pluginID, extID, title, artist)
		return nil
	})
	_ = g.Wait()

	if streamURL == "" {
		return nil, connect.Errorf(connect.CodeNotFound, "no playable audio stream found for %q", title)
	}
	token := s.mintGrant(streamURL)
	return musicv1.ResolveOnlineTrackResponse_builder{
		StreamPath: proto.String(MusicStreamPrefix + token),
		SourceName: proto.String(sourceName),
		Lyrics:     lyricsResp,
	}.Build(), nil
}

func (s *MusicDiscoverService) resolveStreamURL(ctx context.Context, pluginID, extKey, extID, title, artist string) (string, string) {
	// 1. Try the owning plugin directly with its native external ID.
	if pl, ok := s.findPlugin(pluginID); ok && pl.MediaSources != nil {
		if u, name := callMediaSources(ctx, pl, title, map[string]string{extKey: extID}); u != "" {
			return u, name
		}
	}

	// 2. Fallback: search other music plugins that support both Discovery and
	// MediaSources (e.g. an Apple Music chart track resolved via QQ Music SVIP
	// or NetEase, or a VIP-locked track resolved on the sibling platform).
	searchQuery := strings.TrimSpace(strings.Join(nonEmptyStrings(artist, title), " "))
	if searchQuery == "" {
		return "", ""
	}
	pls := s.allPlugins()
	for _, pl := range pls {
		if pl.ID == pluginID || pl.Discovery == nil || pl.MediaSources == nil {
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
		if u, name := callMediaSources(ctx, pl, best.GetName(), best.GetExternalIds()); u != "" {
			return u, name
		}
	}

	// 3. Final fallback: login-free 30s official preview providers (e.g.
	// dev.mavio.music-sources via Deezer / iTunes).
	for _, pl := range pls {
		if pl.ID == pluginID || pl.MediaSources == nil || pl.Discovery != nil {
			continue
		}
		if u, name := callMediaSources(ctx, pl, searchQuery, nil); u != "" {
			return u, name
		}
	}
	return "", ""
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

func (s *MusicDiscoverService) mintGrant(targetURL string) string {
	var raw [24]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])

	now := s.now()
	grant := musicStreamGrant{
		targetURL: targetURL,
		referer:   refererForStreamURL(targetURL),
		userAgent: musicDefaultProxyUA,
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

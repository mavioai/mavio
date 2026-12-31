// Command music-listenbrainz is the ListenBrainz personal listening engine
// WASM plugin for Mavio: live-validated User Token linking, two-way scrobbling
// (playing_now + single) and love feedback (recording-feedback), personal
// Weekly Jams & Weekly Exploration playlists, Music Neighbors, user library
// sync, and MBID Mapper enrichment.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

//go:embed manifest.json
var manifestJSON []byte

var shipped = func() *pluginv1.Manifest {
	m := &pluginv1.Manifest{}
	if err := protojson.Unmarshal(manifestJSON, m); err != nil {
		panic(fmt.Sprintf("manifest.json: %v", err))
	}
	return m
}()

const (
	defaultListenBrainzBase = "https://api.listenbrainz.org"
	jspfPlaylistExtKey      = "https://musicbrainz.org/doc/jspf#playlist"
	jspfTrackExtKey         = "https://musicbrainz.org/doc/jspf#track"
	recordingURIPrefix      = "https://musicbrainz.org/recording/"
	artistURIPrefix         = "https://musicbrainz.org/artist/"
	releaseURIPrefix        = "https://musicbrainz.org/release/"
	personalCacheTTL        = 10 * time.Minute
)

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func init() {
	p := newPlugin()
	pluginv1connect.RegisterPluginServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterMusicPlatformServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterListProviderServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterEventConsumerServiceHandler(guest.Server(), p)
	pluginv1connect.RegisterAccountLinkServiceHandler(guest.Server(), p)
}

type config struct {
	ListenBrainzToken string `json:"listenbrainz_token"`
	ListenBrainzUser  string `json:"listenbrainz_user"`
	APIBaseURL        string `json:"api_base_url"`
}

type listenBrainzCredential struct {
	Token    string `json:"token"`
	Username string `json:"username,omitempty"`
	BaseURL  string `json:"base_url,omitempty"`
}

type cachedHome struct {
	sections []*pluginv1.MusicSection
	at       time.Time
}

type plugin struct {
	pluginv1connect.UnimplementedMusicPlatformServiceHandler

	mu            sync.RWMutex
	cfg           config
	httpClient    *http.Client
	lbBase        string
	scrobbleMu    sync.Mutex
	scrobbledKeys map[string]struct{}
	homeMu        sync.Mutex
	homeCache     map[string]cachedHome
}

func newPlugin() *plugin {
	return &plugin{
		lbBase:        defaultListenBrainzBase,
		scrobbledKeys: map[string]struct{}{},
		homeCache:     map[string]cachedHome{},
	}
}

func (p *plugin) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return pluginv1.DescribeResponse_builder{Manifest: shipped}.Build(), nil
}

func (p *plugin) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var cfg config
	if req.GetConfigJson() != "" {
		if err := json.Unmarshal([]byte(req.GetConfigJson()), &cfg); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "configuration: %v", err).WithCause(err)
		}
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
	p.homeMu.Lock()
	clear(p.homeCache)
	p.homeMu.Unlock()
	return &pluginv1.ConfigureResponse{}, nil
}

func (p *plugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return pluginv1.HealthResponse_builder{Healthy: proto.Bool(true)}.Build(), nil
}

func (p *plugin) Shutdown(context.Context, *pluginv1.ShutdownRequest) (*pluginv1.ShutdownResponse, error) {
	return &pluginv1.ShutdownResponse{}, nil
}

func (p *plugin) client() *http.Client {
	if p.httpClient != nil {
		return p.httpClient
	}
	return guest.HTTPClient()
}

func (p *plugin) config() config {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.cfg
}

func normalizeBaseURL(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		s = fallback
	}
	if s == "" {
		s = defaultListenBrainzBase
	}
	s = strings.TrimRight(s, "/")
	s = strings.TrimSuffix(s, "/1")
	return strings.TrimRight(s, "/")
}

func (p *plugin) apiBase(cred listenBrainzCredential) string {
	if cred.BaseURL != "" {
		return normalizeBaseURL(cred.BaseURL, p.lbBase)
	}
	if cfgBase := strings.TrimSpace(p.config().APIBaseURL); cfgBase != "" {
		return normalizeBaseURL(cfgBase, p.lbBase)
	}
	return normalizeBaseURL(p.lbBase, defaultListenBrainzBase)
}

func (p *plugin) resolvedCred(ctx context.Context, allowDefaultFallback bool) listenBrainzCredential {
	var cred listenBrainzCredential
	if guest.DecodeAccountCredential(ctx, "listenbrainz", &cred) && (cred.Token != "" || cred.Username != "") {
		cred.Token = strings.TrimSpace(cred.Token)
		cred.Username = strings.TrimSpace(cred.Username)
		cred.BaseURL = strings.TrimSpace(cred.BaseURL)
		return cred
	}
	if allowDefaultFallback {
		cfg := p.config()
		return listenBrainzCredential{
			Token:    strings.TrimSpace(cfg.ListenBrainzToken),
			Username: strings.TrimSpace(cfg.ListenBrainzUser),
			BaseURL:  strings.TrimSpace(cfg.APIBaseURL),
		}
	}
	return listenBrainzCredential{}
}

func isChinese(lang string) bool {
	l := strings.ToLower(strings.TrimSpace(lang))
	return strings.HasPrefix(l, "zh")
}

func isUUID(s string) bool {
	return uuidRE.MatchString(strings.TrimSpace(s))
}

func coverArtURL(caaReleaseMBID string, caaID int64, fallbackReleaseMBID string) string {
	mbid := strings.ToLower(strings.TrimSpace(caaReleaseMBID))
	if !isUUID(mbid) {
		mbid = strings.ToLower(strings.TrimSpace(fallbackReleaseMBID))
	}
	if !isUUID(mbid) {
		return ""
	}
	if caaID > 0 {
		return fmt.Sprintf("https://coverartarchive.org/release/%s/%d-500.jpg", mbid, caaID)
	}
	return fmt.Sprintf("https://coverartarchive.org/release/%s/front-500", mbid)
}

func syntheticRecordingID(artist, title string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(artist)) + "\x00" + strings.ToLower(strings.TrimSpace(title))))
	return "rec-" + hex.EncodeToString(sum[:8])
}

func (p *plugin) doJSON(ctx context.Context, method, fullURL, token string, reqBody any, out any) (int, error) {
	var body io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Token "+token)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return resp.StatusCode, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

// ============================================================================
// ListenBrainz API helpers (JSPF playlists, Neighbors, Stats, Feedback, Lookup)
// ============================================================================

type jspfPlaylistWrapper struct {
	Playlist jspfPlaylist `json:"playlist"`
}

type jspfPlaylist struct {
	Identifier string                     `json:"identifier"`
	Title      string                     `json:"title"`
	Annotation string                     `json:"annotation"`
	Creator    string                     `json:"creator"`
	Date       string                     `json:"date"`
	Image      string                     `json:"image"`
	Track      []jspfTrack                `json:"track"`
	Extension  map[string]json.RawMessage `json:"extension"`
}

type jspfTrack struct {
	Identifier json.RawMessage            `json:"identifier"`
	Title      string                     `json:"title"`
	Creator    string                     `json:"creator"`
	Album      string                     `json:"album"`
	Duration   int64                      `json:"duration"`
	Extension  map[string]json.RawMessage `json:"extension"`
}

type lbPlaylistMeta struct {
	ID          string
	Name        string
	Description string
	Owner       string
	Image       string
	SourcePatch string // "weekly-jams", "weekly-exploration", or ""
	TrackCount  int
	Timestamp   int64
}

func extractPlaylistUUID(identifier string) string {
	s := strings.TrimRight(strings.TrimSpace(identifier), "/")
	if idx := strings.LastIndex(s, "/playlist/"); idx >= 0 {
		id := s[idx+len("/playlist/"):]
		if isUUID(id) {
			return strings.ToLower(id)
		}
	}
	if isUUID(s) {
		return strings.ToLower(s)
	}
	return ""
}

func parsePlaylistMeta(pl jspfPlaylist) lbPlaylistMeta {
	meta := lbPlaylistMeta{
		ID:          extractPlaylistUUID(pl.Identifier),
		Name:        strings.TrimSpace(pl.Title),
		Description: strings.TrimSpace(pl.Annotation),
		Owner:       strings.TrimSpace(pl.Creator),
		Image:       strings.TrimSpace(pl.Image),
		TrackCount:  len(pl.Track),
	}
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(pl.Date)); err == nil {
		meta.Timestamp = t.Unix()
	}
	if rawExt, ok := pl.Extension[jspfPlaylistExtKey]; ok {
		var ext struct {
			LastModifiedAt     string `json:"last_modified_at"`
			AdditionalMetadata struct {
				AlgorithmMetadata struct {
					SourcePatch string `json:"source_patch"`
				} `json:"algorithm_metadata"`
			} `json:"additional_metadata"`
		}
		if json.Unmarshal(rawExt, &ext) == nil {
			meta.SourcePatch = strings.ToLower(strings.TrimSpace(ext.AdditionalMetadata.AlgorithmMetadata.SourcePatch))
			if meta.Timestamp == 0 && ext.LastModifiedAt != "" {
				if t, err := time.Parse(time.RFC3339, ext.LastModifiedAt); err == nil {
					meta.Timestamp = t.Unix()
				}
			}
		}
	}
	return meta
}

func firstIdentifierURI(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	if raw[0] == '[' {
		var list []string
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
			return strings.TrimSpace(list[0])
		}
		return ""
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return strings.TrimSpace(single)
	}
	return ""
}

func trimMBPrefix(uri, prefix string) string {
	s := strings.TrimSpace(uri)
	if strings.HasPrefix(s, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(s, prefix))
	}
	return s
}

func parseJSPFTracks(tracks []jspfTrack) []*pluginv1.MusicTrack {
	seen := make(map[string]struct{}, len(tracks))
	out := make([]*pluginv1.MusicTrack, 0, len(tracks))
	for _, tr := range tracks {
		title := strings.TrimSpace(tr.Title)
		artist := strings.TrimSpace(tr.Creator)
		if title == "" || artist == "" {
			continue
		}
		recMBID := trimMBPrefix(firstIdentifierURI(tr.Identifier), recordingURIPrefix)
		if !isUUID(recMBID) {
			recMBID = syntheticRecordingID(artist, title)
		}
		if _, dup := seen[recMBID]; dup {
			continue
		}
		seen[recMBID] = struct{}{}

		var artistID, releaseMBID, caaReleaseMBID string
		var caaID int64
		if rawExt, ok := tr.Extension[jspfTrackExtKey]; ok {
			var ext struct {
				ArtistIdentifiers  []string `json:"artist_identifiers"`
				ReleaseIdentifier  string   `json:"release_identifier"`
				AdditionalMetadata struct {
					CAAID          int64  `json:"caa_id"`
					CAAReleaseMBID string `json:"caa_release_mbid"`
				} `json:"additional_metadata"`
			}
			if json.Unmarshal(rawExt, &ext) == nil {
				if len(ext.ArtistIdentifiers) > 0 {
					artistID = trimMBPrefix(ext.ArtistIdentifiers[0], artistURIPrefix)
				}
				releaseMBID = trimMBPrefix(ext.ReleaseIdentifier, releaseURIPrefix)
				caaID = ext.AdditionalMetadata.CAAID
				caaReleaseMBID = ext.AdditionalMetadata.CAAReleaseMBID
			}
		}
		cover := coverArtURL(caaReleaseMBID, caaID, releaseMBID)
		var album *pluginv1.MusicAlbumRef
		if albName := strings.TrimSpace(tr.Album); albName != "" {
			album = pluginv1.MusicAlbumRef_builder{
				Id:       proto.String(releaseMBID),
				Name:     proto.String(albName),
				ImageUrl: proto.String(cover),
			}.Build()
		}
		out = append(out, pluginv1.MusicTrack_builder{
			Id:    proto.String(recMBID),
			Title: proto.String(title),
			Artists: []*pluginv1.MusicArtistRef{
				pluginv1.MusicArtistRef_builder{
					Id:   proto.String(artistID),
					Name: proto.String(artist),
				}.Build(),
			},
			Album:      album,
			DurationMs: proto.Int64(max(tr.Duration, 0)),
			CoverUrl:   proto.String(cover),
		}.Build())
	}
	return out
}

func (p *plugin) fetchUserPlaylists(ctx context.Context, cred listenBrainzCredential, suffix string) ([]lbPlaylistMeta, error) {
	if cred.Username == "" {
		return nil, nil
	}
	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/1/user/%s/playlists%s?count=50&offset=0", p.apiBase(cred), url.PathEscape(cred.Username), suffix)
	var payload struct {
		Playlists []jspfPlaylistWrapper `json:"playlists"`
	}
	if _, err := p.doJSON(fctx, http.MethodGet, u, cred.Token, nil, &payload); err != nil {
		return nil, err
	}
	out := make([]lbPlaylistMeta, 0, len(payload.Playlists))
	for _, w := range payload.Playlists {
		m := parsePlaylistMeta(w.Playlist)
		if m.ID != "" {
			out = append(out, m)
		}
	}
	return out, nil
}

func latestWeeklyPlaylists(items []lbPlaylistMeta, lang string) []lbPlaylistMeta {
	byType := map[string]lbPlaylistMeta{}
	for _, m := range items {
		if m.SourcePatch != "weekly-jams" && m.SourcePatch != "weekly-exploration" {
			continue
		}
		prev, ok := byType[m.SourcePatch]
		if !ok || m.Timestamp > prev.Timestamp {
			byType[m.SourcePatch] = m
		}
	}
	zh := isChinese(lang)
	var out []lbPlaylistMeta
	for _, kind := range []string{"weekly-jams", "weekly-exploration"} {
		m, ok := byType[kind]
		if !ok {
			continue
		}
		if kind == "weekly-jams" {
			if zh {
				m.Name = "每周常听 · Weekly Jams"
				m.Description = "ListenBrainz 基于你的听歌记录每周生成的熟悉好歌"
			} else {
				m.Name = "Weekly Jams"
				m.Description = "Familiar favorites generated weekly by ListenBrainz"
			}
		} else {
			if zh {
				m.Name = "每周探索 · Weekly Exploration"
				m.Description = "ListenBrainz 基于你的听歌品位每周推荐的新歌"
			} else {
				m.Name = "Weekly Exploration"
				m.Description = "Fresh weekly discoveries generated by ListenBrainz"
			}
		}
		out = append(out, m)
	}
	return out
}

func (p *plugin) fetchPlaylistDetail(ctx context.Context, cred listenBrainzCredential, playlistID string) (lbPlaylistMeta, []*pluginv1.MusicTrack, error) {
	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/1/playlist/%s", p.apiBase(cred), url.PathEscape(playlistID))
	var wrapper jspfPlaylistWrapper
	if _, err := p.doJSON(fctx, http.MethodGet, u, cred.Token, nil, &wrapper); err != nil {
		return lbPlaylistMeta{}, nil, err
	}
	meta := parsePlaylistMeta(wrapper.Playlist)
	if meta.ID == "" {
		meta.ID = playlistID
	}
	tracks := parseJSPFTracks(wrapper.Playlist.Track)
	meta.TrackCount = len(tracks)
	if meta.Image == "" {
		for _, tr := range tracks {
			if tr.GetCoverUrl() != "" {
				meta.Image = tr.GetCoverUrl()
				break
			}
		}
	}
	return meta, tracks, nil
}

type lbArtistStat struct {
	ArtistName  string   `json:"artist_name"`
	ArtistMBID  string   `json:"artist_mbid"`
	ArtistMBIDs []string `json:"artist_mbids"`
	ListenCount int      `json:"listen_count"`
}

func (p *plugin) fetchUserTopArtists(ctx context.Context, cred listenBrainzCredential, username string, count int) ([]lbArtistStat, error) {
	if username == "" {
		return nil, nil
	}
	fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for _, rng := range []string{"month", "all_time"} {
		u := fmt.Sprintf("%s/1/stats/user/%s/artists?count=%d&range=%s", p.apiBase(cred), url.PathEscape(username), count, rng)
		var payload struct {
			Payload struct {
				Artists []lbArtistStat `json:"artists"`
			} `json:"payload"`
		}
		status, err := p.doJSON(fctx, http.MethodGet, u, cred.Token, nil, &payload)
		if err != nil {
			if rng == "all_time" {
				return nil, err
			}
			continue
		}
		if status == http.StatusNoContent || len(payload.Payload.Artists) == 0 {
			continue
		}
		return payload.Payload.Artists, nil
	}
	return nil, nil
}

func (p *plugin) fetchUserTopRecordings(ctx context.Context, cred listenBrainzCredential, username string, count int) ([]*pluginv1.MusicTrack, error) {
	fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/1/stats/user/%s/recordings?count=%d&range=month", p.apiBase(cred), url.PathEscape(username), count)
	var payload struct {
		Payload struct {
			Recordings []struct {
				TrackName      string   `json:"track_name"`
				ArtistName     string   `json:"artist_name"`
				ArtistMBIDs    []string `json:"artist_mbids"`
				ReleaseName    string   `json:"release_name"`
				RecordingMBID  string   `json:"recording_mbid"`
				ReleaseMBID    string   `json:"release_mbid"`
				CAAID          int64    `json:"caa_id"`
				CAAReleaseMBID string   `json:"caa_release_mbid"`
			} `json:"recordings"`
		} `json:"payload"`
	}
	status, err := p.doJSON(fctx, http.MethodGet, u, cred.Token, nil, &payload)
	if err != nil || status == http.StatusNoContent {
		return nil, err
	}
	seen := map[string]struct{}{}
	out := make([]*pluginv1.MusicTrack, 0, len(payload.Payload.Recordings))
	for _, r := range payload.Payload.Recordings {
		title := strings.TrimSpace(r.TrackName)
		artist := strings.TrimSpace(r.ArtistName)
		if title == "" || artist == "" {
			continue
		}
		id := strings.TrimSpace(r.RecordingMBID)
		if !isUUID(id) {
			id = syntheticRecordingID(artist, title)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		artistID := ""
		for _, a := range r.ArtistMBIDs {
			if isUUID(a) {
				artistID = a
				break
			}
		}
		cover := coverArtURL(r.CAAReleaseMBID, r.CAAID, r.ReleaseMBID)
		var album *pluginv1.MusicAlbumRef
		if rel := strings.TrimSpace(r.ReleaseName); rel != "" {
			album = pluginv1.MusicAlbumRef_builder{
				Id:       proto.String(r.ReleaseMBID),
				Name:     proto.String(rel),
				ImageUrl: proto.String(cover),
			}.Build()
		}
		out = append(out, pluginv1.MusicTrack_builder{
			Id:    proto.String(id),
			Title: proto.String(title),
			Artists: []*pluginv1.MusicArtistRef{
				pluginv1.MusicArtistRef_builder{
					Id:   proto.String(artistID),
					Name: proto.String(artist),
				}.Build(),
			},
			Album:    album,
			CoverUrl: proto.String(cover),
		}.Build())
	}
	return out, nil
}

type musicNeighborResult struct {
	Username      string
	SharedArtists []string
	Tracks        []*pluginv1.MusicTrack
}

func (p *plugin) fetchMusicNeighbor(ctx context.Context, cred listenBrainzCredential, myArtists []lbArtistStat) (*musicNeighborResult, error) {
	if cred.Username == "" {
		return nil, nil
	}
	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/1/user/%s/similar-users", p.apiBase(cred), url.PathEscape(cred.Username))
	var payload struct {
		Payload []struct {
			UserName   string  `json:"user_name"`
			Similarity float64 `json:"similarity"`
		} `json:"payload"`
	}
	status, err := p.doJSON(fctx, http.MethodGet, u, cred.Token, nil, &payload)
	if err != nil || status == http.StatusNoContent {
		return nil, err
	}
	type cand struct {
		name string
		sim  float64
	}
	cands := make([]cand, 0, len(payload.Payload))
	for _, u := range payload.Payload {
		n := strings.TrimSpace(u.UserName)
		if n == "" || strings.EqualFold(n, cred.Username) || u.Similarity <= 0 {
			continue
		}
		cands = append(cands, cand{name: n, sim: u.Similarity})
	}
	if len(cands) == 0 {
		return nil, nil
	}
	slices.SortFunc(cands, func(a, b cand) int {
		if a.sim > b.sim {
			return -1
		}
		if a.sim < b.sim {
			return 1
		}
		return strings.Compare(a.name, b.name)
	})
	if len(cands) > 7 {
		cands = cands[:7]
	}
	// Rotate daily across top similar listeners so the neighbor shelf stays fresh.
	start := int((time.Now().Unix() / 86400) % int64(len(cands)))
	rotated := append(append([]cand{}, cands[start:]...), cands[:start]...)
	if len(rotated) > 3 {
		rotated = rotated[:3]
	}
	myArtistSet := make(map[string]struct{}, len(myArtists))
	for _, a := range myArtists {
		if k := strings.ToLower(strings.TrimSpace(a.ArtistName)); k != "" {
			myArtistSet[k] = struct{}{}
		}
	}
	for _, c := range rotated {
		tracks, err := p.fetchUserTopRecordings(fctx, cred, c.name, 20)
		if err != nil || len(tracks) == 0 {
			continue
		}
		var shared []string
		seenShared := map[string]struct{}{}
		for _, tr := range tracks {
			for _, a := range tr.GetArtists() {
				k := strings.ToLower(strings.TrimSpace(a.GetName()))
				if _, ok := myArtistSet[k]; ok {
					if _, dup := seenShared[k]; !dup {
						seenShared[k] = struct{}{}
						shared = append(shared, a.GetName())
					}
				}
			}
			if len(shared) >= 3 {
				break
			}
		}
		if len(tracks) > 15 {
			tracks = tracks[:15]
		}
		return &musicNeighborResult{
			Username:      c.name,
			SharedArtists: shared,
			Tracks:        tracks,
		}, nil
	}
	return nil, nil
}

func (p *plugin) lookupRecordingMBID(ctx context.Context, cred listenBrainzCredential, artist, track, album string) (recordingMBID, releaseMBID string) {
	artist = strings.TrimSpace(artist)
	track = strings.TrimSpace(track)
	if artist == "" || track == "" {
		return "", ""
	}
	lctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	q := url.Values{}
	q.Set("artist_name", artist)
	q.Set("recording_name", track)
	if alb := strings.TrimSpace(album); alb != "" {
		q.Set("release_name", alb)
	}
	u := p.apiBase(cred) + "/1/metadata/lookup/?" + q.Encode()
	var payload struct {
		RecordingMBID string `json:"recording_mbid"`
		ReleaseMBID   string `json:"release_mbid"`
	}
	if _, err := p.doJSON(lctx, http.MethodGet, u, "", nil, &payload); err != nil {
		return "", ""
	}
	if isUUID(payload.RecordingMBID) {
		recordingMBID = payload.RecordingMBID
	}
	if isUUID(payload.ReleaseMBID) {
		releaseMBID = payload.ReleaseMBID
	}
	return recordingMBID, releaseMBID
}

// ============================================================================
// MusicPlatformService (Personal ListenBrainz Engine, cross-source playback)
// ============================================================================

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			Browse:      proto.Bool(true),
			Playlist:    proto.Bool(true),
			UserLibrary: proto.Bool(true),
			Stations:    proto.Bool(true),
			LikeTrack:   proto.Bool(true),
			Stream:      proto.Bool(false),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	cred := p.resolvedCred(ctx, true)
	if cred.Username == "" {
		return &pluginv1.GetMusicHomeResponse{}, nil
	}
	lang := req.GetLanguage()
	zh := isChinese(lang)
	cacheKey := p.apiBase(cred) + "\x00" + strings.ToLower(cred.Username) + "\x00" + strconv.FormatBool(zh)
	p.homeMu.Lock()
	if cached, ok := p.homeCache[cacheKey]; ok && time.Since(cached.at) < personalCacheTTL {
		p.homeMu.Unlock()
		return pluginv1.GetMusicHomeResponse_builder{Sections: cached.sections}.Build(), nil
	}
	p.homeMu.Unlock()

	var (
		wg        sync.WaitGroup
		created   []lbPlaylistMeta
		myArtists []lbArtistStat
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		created, _ = p.fetchUserPlaylists(ctx, cred, "/createdfor")
	}()
	go func() {
		defer wg.Done()
		myArtists, _ = p.fetchUserTopArtists(ctx, cred, cred.Username, 20)
	}()
	wg.Wait()

	weekly := latestWeeklyPlaylists(created, lang)
	neighbor, _ := p.fetchMusicNeighbor(ctx, cred, myArtists)

	var sections []*pluginv1.MusicSection
	if len(weekly) > 0 {
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(weekly))
		for _, m := range weekly {
			pls = append(pls, pluginv1.MusicPlaylistRef_builder{
				Id:          proto.String(m.ID),
				Name:        proto.String(m.Name),
				Description: proto.String(m.Description),
				ImageUrl:    proto.String(m.Image),
				Owner:       proto.String("ListenBrainz"),
				TrackCount:  proto.Int32(int32(m.TrackCount)),
				Saved:       proto.Bool(true),
			}.Build())
		}
		title := "ListenBrainz Weekly Mixes"
		if zh {
			title = "ListenBrainz 每周专属歌单"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:        proto.String("lb_weekly_mixes"),
			Title:     proto.String(title),
			Kind:      proto.String("playlists"),
			Playlists: pls,
		}.Build())
	}

	if neighbor != nil && len(neighbor.Tracks) > 0 {
		title := fmt.Sprintf("Music Neighbor · @%s", neighbor.Username)
		sub := "Top tracks from a listener with similar taste on ListenBrainz"
		if zh {
			title = fmt.Sprintf("音乐邻居 · @%s", neighbor.Username)
			sub = "来自 ListenBrainz 品味相近听友的近月常听"
			if len(neighbor.SharedArtists) > 0 {
				sub = fmt.Sprintf("你们都常听 %s", strings.Join(neighbor.SharedArtists, "、"))
			}
		} else if len(neighbor.SharedArtists) > 0 {
			sub = fmt.Sprintf("You and @%s both listen to %s", neighbor.Username, strings.Join(neighbor.SharedArtists, ", "))
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:       proto.String("lb_music_neighbor"),
			Title:    proto.String(title),
			Subtitle: proto.String(sub),
			Kind:     proto.String("tracks"),
			Tracks:   neighbor.Tracks,
		}.Build())
	}

	if len(myArtists) > 0 {
		limit := min(len(myArtists), 12)
		artists := make([]*pluginv1.MusicArtistRef, 0, limit)
		for _, a := range myArtists[:limit] {
			id := strings.TrimSpace(a.ArtistMBID)
			if !isUUID(id) && len(a.ArtistMBIDs) > 0 && isUUID(a.ArtistMBIDs[0]) {
				id = a.ArtistMBIDs[0]
			}
			artists = append(artists, pluginv1.MusicArtistRef_builder{
				Id:   proto.String(id),
				Name: proto.String(a.ArtistName),
			}.Build())
		}
		title := "Your Top Artists (ListenBrainz)"
		if zh {
			title = "你的近月常听艺人（ListenBrainz）"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:      proto.String("lb_top_artists"),
			Title:   proto.String(title),
			Kind:    proto.String("artists"),
			Artists: artists,
		}.Build())
	}

	// For newly linked ListenBrainz accounts whose weekly mixes or monthly
	// stats have not been generated yet, surface their recent listens or
	// loved tracks so the personal space is immediately populated.
	if len(sections) == 0 {
		if recent, err := p.fetchUserRecentListens(ctx, cred, 20); err == nil && len(recent) > 0 {
			title := "Recent Listens (ListenBrainz)"
			if zh {
				title = "最近听歌（ListenBrainz）"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:     proto.String("lb_recent_listens"),
				Title:  proto.String(title),
				Kind:   proto.String("tracks"),
				Tracks: recent,
			}.Build())
		} else if loved, err := p.fetchUserLovedTracks(ctx, cred, 20); err == nil && len(loved) > 0 {
			title := "Loved Tracks (ListenBrainz)"
			if zh {
				title = "红心收藏（ListenBrainz）"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:     proto.String("lb_loved_tracks"),
				Title:  proto.String(title),
				Kind:   proto.String("tracks"),
				Tracks: loved,
			}.Build())
		}
	}

	if len(sections) > 0 {
		p.homeMu.Lock()
		p.homeCache[cacheKey] = cachedHome{sections: sections, at: time.Now()}
		p.homeMu.Unlock()
	}
	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	cred := p.resolvedCred(ctx, true)
	id := strings.TrimSpace(req.GetPlaylistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "playlist_id is required")
	}
	if id == "weekly-jams" || id == "weekly-exploration" {
		if cred.Username == "" {
			return nil, connect.NewError(connect.CodeUnauthenticated, "ListenBrainz account is not linked")
		}
		created, err := p.fetchUserPlaylists(ctx, cred, "/createdfor")
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "fetch createdfor playlists: %v", err).WithCause(err)
		}
		found := ""
		for _, m := range latestWeeklyPlaylists(created, req.GetLanguage()) {
			if m.SourcePatch == id {
				found = m.ID
				break
			}
		}
		if found == "" {
			return nil, connect.Errorf(connect.CodeNotFound, "no current ListenBrainz %s playlist found", id)
		}
		id = found
	}
	meta, tracks, err := p.fetchPlaylistDetail(ctx, cred, id)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "fetch ListenBrainz playlist: %v", err).WithCause(err)
	}
	return pluginv1.GetMusicPlaylistResponse_builder{
		Playlist: pluginv1.MusicPlaylistRef_builder{
			Id:          proto.String(meta.ID),
			Name:        proto.String(meta.Name),
			Description: proto.String(meta.Description),
			ImageUrl:    proto.String(meta.Image),
			Owner:       proto.String(meta.Owner),
			TrackCount:  proto.Int32(int32(len(tracks))),
			Mine:        proto.Bool(strings.EqualFold(meta.Owner, cred.Username)),
		}.Build(),
		Tracks: tracks,
	}.Build(), nil
}

func (p *plugin) GetMusicUserLibrary(ctx context.Context, req *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	cred := p.resolvedCred(ctx, true)
	if cred.Username == "" {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
	}
	var (
		wg      sync.WaitGroup
		mine    []lbPlaylistMeta
		created []lbPlaylistMeta
		liked   []*pluginv1.MusicTrack
		recent  []*pluginv1.MusicTrack
	)
	wg.Add(4)
	go func() {
		defer wg.Done()
		mine, _ = p.fetchUserPlaylists(ctx, cred, "")
	}()
	go func() {
		defer wg.Done()
		created, _ = p.fetchUserPlaylists(ctx, cred, "/createdfor")
	}()
	go func() {
		defer wg.Done()
		liked, _ = p.fetchUserLovedTracks(ctx, cred, 50)
	}()
	go func() {
		defer wg.Done()
		recent, _ = p.fetchUserRecentListens(ctx, cred, 30)
	}()
	wg.Wait()

	myPls := make([]*pluginv1.MusicPlaylistRef, 0, len(mine))
	for _, m := range mine {
		myPls = append(myPls, pluginv1.MusicPlaylistRef_builder{
			Id:          proto.String(m.ID),
			Name:        proto.String(m.Name),
			Description: proto.String(m.Description),
			ImageUrl:    proto.String(m.Image),
			Owner:       proto.String(m.Owner),
			TrackCount:  proto.Int32(int32(m.TrackCount)),
			Mine:        proto.Bool(true),
		}.Build())
	}
	weekly := latestWeeklyPlaylists(created, req.GetLanguage())
	savedPls := make([]*pluginv1.MusicPlaylistRef, 0, len(weekly))
	for _, m := range weekly {
		savedPls = append(savedPls, pluginv1.MusicPlaylistRef_builder{
			Id:          proto.String(m.ID),
			Name:        proto.String(m.Name),
			Description: proto.String(m.Description),
			ImageUrl:    proto.String(m.Image),
			Owner:       proto.String("ListenBrainz"),
			TrackCount:  proto.Int32(int32(m.TrackCount)),
			Saved:       proto.Bool(true),
		}.Build())
	}
	return pluginv1.GetMusicUserLibraryResponse_builder{
		SignedIn:       proto.Bool(true),
		LikedTracks:    liked,
		MyPlaylists:    myPls,
		SavedPlaylists: savedPls,
		RecentTracks:   recent,
	}.Build(), nil
}

func (p *plugin) fetchUserLovedTracks(ctx context.Context, cred listenBrainzCredential, count int) ([]*pluginv1.MusicTrack, error) {
	fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/1/feedback/user/%s/get-feedback?score=1&count=%d&metadata=true", p.apiBase(cred), url.PathEscape(cred.Username), count)
	var payload struct {
		Feedback []struct {
			RecordingMBID string `json:"recording_mbid"`
			TrackMetadata struct {
				TrackName      string `json:"track_name"`
				ArtistName     string `json:"artist_name"`
				ReleaseName    string `json:"release_name"`
				AdditionalInfo struct {
					DurationMs  int64    `json:"duration_ms"`
					ArtistMBIDs []string `json:"artist_mbids"`
					ReleaseMBID string   `json:"release_mbid"`
				} `json:"additional_info"`
			} `json:"track_metadata"`
		} `json:"feedback"`
	}
	if _, err := p.doJSON(fctx, http.MethodGet, u, cred.Token, nil, &payload); err != nil {
		return nil, err
	}
	out := make([]*pluginv1.MusicTrack, 0, len(payload.Feedback))
	for _, f := range payload.Feedback {
		title := strings.TrimSpace(f.TrackMetadata.TrackName)
		artist := strings.TrimSpace(f.TrackMetadata.ArtistName)
		if title == "" || artist == "" {
			continue
		}
		id := strings.TrimSpace(f.RecordingMBID)
		if !isUUID(id) {
			id = syntheticRecordingID(artist, title)
		}
		artistID := ""
		if len(f.TrackMetadata.AdditionalInfo.ArtistMBIDs) > 0 {
			artistID = f.TrackMetadata.AdditionalInfo.ArtistMBIDs[0]
		}
		cover := coverArtURL("", 0, f.TrackMetadata.AdditionalInfo.ReleaseMBID)
		var album *pluginv1.MusicAlbumRef
		if rel := strings.TrimSpace(f.TrackMetadata.ReleaseName); rel != "" {
			album = pluginv1.MusicAlbumRef_builder{
				Id:       proto.String(f.TrackMetadata.AdditionalInfo.ReleaseMBID),
				Name:     proto.String(rel),
				ImageUrl: proto.String(cover),
			}.Build()
		}
		out = append(out, pluginv1.MusicTrack_builder{
			Id:    proto.String(id),
			Title: proto.String(title),
			Artists: []*pluginv1.MusicArtistRef{
				pluginv1.MusicArtistRef_builder{Id: proto.String(artistID), Name: proto.String(artist)}.Build(),
			},
			Album:      album,
			DurationMs: proto.Int64(max(f.TrackMetadata.AdditionalInfo.DurationMs, 0)),
			CoverUrl:   proto.String(cover),
			Liked:      proto.Bool(true),
		}.Build())
	}
	return out, nil
}

func (p *plugin) fetchUserRecentListens(ctx context.Context, cred listenBrainzCredential, count int) ([]*pluginv1.MusicTrack, error) {
	fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/1/user/%s/listens?count=%d", p.apiBase(cred), url.PathEscape(cred.Username), count)
	var payload struct {
		Payload struct {
			Listens []struct {
				TrackMetadata struct {
					TrackName      string `json:"track_name"`
					ArtistName     string `json:"artist_name"`
					ReleaseName    string `json:"release_name"`
					AdditionalInfo struct {
						RecordingMBID string   `json:"recording_mbid"`
						ReleaseMBID   string   `json:"release_mbid"`
						ArtistMBIDs   []string `json:"artist_mbids"`
						DurationMs    int64    `json:"duration_ms"`
					} `json:"additional_info"`
					MBIDMapping struct {
						RecordingMBID  string   `json:"recording_mbid"`
						ReleaseMBID    string   `json:"release_mbid"`
						ArtistMBIDs    []string `json:"artist_mbids"`
						CAAID          int64    `json:"caa_id"`
						CAAReleaseMBID string   `json:"caa_release_mbid"`
					} `json:"mbid_mapping"`
				} `json:"track_metadata"`
			} `json:"listens"`
		} `json:"payload"`
	}
	if _, err := p.doJSON(fctx, http.MethodGet, u, cred.Token, nil, &payload); err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	out := make([]*pluginv1.MusicTrack, 0, len(payload.Payload.Listens))
	for _, l := range payload.Payload.Listens {
		tm := l.TrackMetadata
		title := strings.TrimSpace(tm.TrackName)
		artist := strings.TrimSpace(tm.ArtistName)
		if title == "" || artist == "" {
			continue
		}
		recMBID := tm.MBIDMapping.RecordingMBID
		if !isUUID(recMBID) {
			recMBID = tm.AdditionalInfo.RecordingMBID
		}
		if !isUUID(recMBID) {
			recMBID = syntheticRecordingID(artist, title)
		}
		if _, dup := seen[recMBID]; dup {
			continue
		}
		seen[recMBID] = struct{}{}
		relMBID := tm.MBIDMapping.ReleaseMBID
		if !isUUID(relMBID) {
			relMBID = tm.AdditionalInfo.ReleaseMBID
		}
		artistID := ""
		if len(tm.MBIDMapping.ArtistMBIDs) > 0 {
			artistID = tm.MBIDMapping.ArtistMBIDs[0]
		} else if len(tm.AdditionalInfo.ArtistMBIDs) > 0 {
			artistID = tm.AdditionalInfo.ArtistMBIDs[0]
		}
		cover := coverArtURL(tm.MBIDMapping.CAAReleaseMBID, tm.MBIDMapping.CAAID, relMBID)
		var album *pluginv1.MusicAlbumRef
		if rel := strings.TrimSpace(tm.ReleaseName); rel != "" {
			album = pluginv1.MusicAlbumRef_builder{
				Id:       proto.String(relMBID),
				Name:     proto.String(rel),
				ImageUrl: proto.String(cover),
			}.Build()
		}
		out = append(out, pluginv1.MusicTrack_builder{
			Id:    proto.String(recMBID),
			Title: proto.String(title),
			Artists: []*pluginv1.MusicArtistRef{
				pluginv1.MusicArtistRef_builder{Id: proto.String(artistID), Name: proto.String(artist)}.Build(),
			},
			Album:      album,
			DurationMs: proto.Int64(max(tm.AdditionalInfo.DurationMs, 0)),
			CoverUrl:   proto.String(cover),
		}.Build())
	}
	return out, nil
}

func (p *plugin) GetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	cred := p.resolvedCred(ctx, true)
	if cred.Username == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "ListenBrainz account is not linked")
	}
	sid := strings.TrimSpace(req.GetStationId())
	switch sid {
	case "weekly-jams", "weekly-exploration":
		resp, err := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{
			PlaylistId: proto.String(sid),
			Language:   proto.String(req.GetLanguage()),
		}.Build())
		if err != nil {
			return nil, err
		}
		return pluginv1.GetMusicStationTracksResponse_builder{
			Station: pluginv1.MusicStationRef_builder{
				Id:   proto.String(sid),
				Name: proto.String(resp.GetPlaylist().GetName()),
			}.Build(),
			Tracks: resp.GetTracks(),
		}.Build(), nil
	case "neighbor":
		artists, _ := p.fetchUserTopArtists(ctx, cred, cred.Username, 20)
		nb, err := p.fetchMusicNeighbor(ctx, cred, artists)
		if err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "fetch music neighbor: %v", err).WithCause(err)
		}
		if nb == nil || len(nb.Tracks) == 0 {
			return nil, connect.NewError(connect.CodeNotFound, "no ListenBrainz music neighbor available")
		}
		return pluginv1.GetMusicStationTracksResponse_builder{
			Station: pluginv1.MusicStationRef_builder{
				Id:   proto.String("neighbor"),
				Name: proto.String("@" + nb.Username),
			}.Build(),
			Tracks: nb.Tracks,
		}.Build(), nil
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown ListenBrainz station %q", sid)
	}
}

func (p *plugin) SetMusicFavorite(ctx context.Context, req *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	if req.GetKind() != "track" {
		return nil, connect.NewError(connect.CodeUnimplemented, "ListenBrainz feedback supports tracks only")
	}
	cred := p.resolvedCred(ctx, false)
	if cred.Token == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "ListenBrainz account is not linked")
	}
	recMBID := strings.TrimSpace(req.GetId())
	if !isUUID(recMBID) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "valid recording MBID is required for ListenBrainz feedback")
	}
	score := 0
	if req.GetFavorite() {
		score = 1
	}
	if err := p.submitRecordingFeedback(ctx, cred, recMBID, score); err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "submit ListenBrainz feedback: %v", err).WithCause(err)
	}
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(req.GetFavorite())}.Build(), nil
}

func (p *plugin) CheckMusicLiked(ctx context.Context, req *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	cred := p.resolvedCred(ctx, true)
	if cred.Username == "" || len(req.GetTrackIds()) == 0 {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	var mbids []string
	for _, id := range req.GetTrackIds() {
		if isUUID(id) {
			mbids = append(mbids, strings.TrimSpace(id))
		}
	}
	if len(mbids) == 0 {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	fctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/1/feedback/user/%s/get-feedback-for-recordings?recordings=%s",
		p.apiBase(cred), url.PathEscape(cred.Username), url.QueryEscape(strings.Join(mbids, ",")))
	var payload struct {
		Feedback []struct {
			RecordingMBID string `json:"recording_mbid"`
			Score         int    `json:"score"`
		} `json:"feedback"`
	}
	if _, err := p.doJSON(fctx, http.MethodGet, u, cred.Token, nil, &payload); err != nil {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	liked := make(map[string]bool, len(payload.Feedback))
	for _, f := range payload.Feedback {
		if f.Score > 0 {
			liked[f.RecordingMBID] = true
		}
	}
	return pluginv1.CheckMusicLikedResponse_builder{Liked: liked}.Build(), nil
}

// ============================================================================
// ListProviderService (Personal Weekly Jams & Exploration Import Lists)
// ============================================================================

func (p *plugin) ListSources(context.Context, *pluginv1.ListSourcesRequest) (*pluginv1.ListSourcesResponse, error) {
	return pluginv1.ListSourcesResponse_builder{
		Sources: []*pluginv1.ListSource{
			pluginv1.ListSource_builder{
				Id:          proto.String("lb_weekly_jams"),
				Name:        proto.String("Weekly Jams (ListenBrainz)"),
				Description: proto.String("Personalized weekly playlist of familiar favorites generated by ListenBrainz"),
				Kinds:       []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
				Subject:     pluginv1.ListSubject_LIST_SUBJECT_NONE.Enum(),
			}.Build(),
			pluginv1.ListSource_builder{
				Id:          proto.String("lb_weekly_exploration"),
				Name:        proto.String("Weekly Exploration (ListenBrainz)"),
				Description: proto.String("Personalized weekly discovery playlist generated by ListenBrainz"),
				Kinds:       []pluginv1.MediaKind{pluginv1.MediaKind_MEDIA_KIND_TRACK},
				Subject:     pluginv1.ListSubject_LIST_SUBJECT_NONE.Enum(),
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) FetchList(ctx context.Context, req *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	var kind string
	switch req.GetSource() {
	case "lb_weekly_jams":
		kind = "weekly-jams"
	case "lb_weekly_exploration":
		kind = "weekly-exploration"
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown list source %q", req.GetSource())
	}
	resp, err := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String(kind)}.Build())
	if err != nil {
		return nil, err
	}
	entries := make([]*pluginv1.ListEntry, 0, len(resp.GetTracks()))
	for _, tr := range resp.GetTracks() {
		ids := map[string]string{}
		if isUUID(tr.GetId()) {
			ids["musicbrainz_track"] = tr.GetId()
		}
		name := tr.GetTitle()
		if len(tr.GetArtists()) > 0 && tr.GetArtists()[0].GetName() != "" {
			name = tr.GetArtists()[0].GetName() + " - " + tr.GetTitle()
		}
		entries = append(entries, pluginv1.ListEntry_builder{
			Kind:        pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
			Name:        proto.String(name),
			ExternalIds: ids,
			ImageUrl:    proto.String(tr.GetCoverUrl()),
		}.Build())
	}
	return pluginv1.FetchListResponse_builder{Entries: entries}.Build(), nil
}

// ============================================================================
// EventConsumerService (Two-Way Scrobbling: playing_now, single, recording-feedback)
// ============================================================================

var errTransientScrobble = errors.New("transient scrobble error")

func (p *plugin) wasScrobbled(key string) bool {
	if key == "" {
		return false
	}
	p.scrobbleMu.Lock()
	defer p.scrobbleMu.Unlock()
	_, ok := p.scrobbledKeys[key]
	return ok
}

func (p *plugin) markScrobbledKey(key string) {
	if key == "" {
		return
	}
	p.scrobbleMu.Lock()
	defer p.scrobbleMu.Unlock()
	if p.scrobbledKeys == nil {
		p.scrobbledKeys = map[string]struct{}{}
	}
	if len(p.scrobbledKeys) >= 4096 {
		clear(p.scrobbledKeys)
	}
	p.scrobbledKeys[key] = struct{}{}
}

func (p *plugin) Consume(ctx context.Context, req *pluginv1.ConsumeRequest) (*pluginv1.ConsumeResponse, error) {
	var firstTransient error
	var completedTrackEvents int
	var handledCompleted bool

	for _, ev := range req.GetEvents() {
		attrs := ev.GetAttributes()
		switch ev.GetType() {
		case "playback.started":
			if attrs["kind"] != "track" || attrs["title"] == "" || attrs["artist"] == "" {
				continue
			}
			cred := p.resolvedCred(ctx, strings.TrimSpace(ev.GetUserId()) == "")
			if cred.Token == "" {
				continue
			}
			_ = p.submitListen(ctx, cred, "playing_now", attrs, 0)

		case "music.favorite":
			if attrs["kind"] != "track" {
				continue
			}
			cred := p.resolvedCred(ctx, strings.TrimSpace(ev.GetUserId()) == "")
			if cred.Token == "" {
				continue
			}
			recMBID := strings.TrimSpace(attrs["musicbrainz_track"])
			if !isUUID(recMBID) {
				recMBID, _ = p.lookupRecordingMBID(ctx, cred, attrs["artist"], attrs["title"], attrs["album"])
			}
			if !isUUID(recMBID) {
				continue
			}
			score := 0
			if attrs["favorite"] == "true" || attrs["favorite"] == "1" {
				score = 1
			}
			_ = p.submitRecordingFeedback(ctx, cred, recMBID, score)

		case "playback.completed":
			if attrs["kind"] != "track" || attrs["title"] == "" || attrs["artist"] == "" {
				continue
			}
			completedTrackEvents++
			cred := p.resolvedCred(ctx, strings.TrimSpace(ev.GetUserId()) == "")
			if cred.Token == "" {
				continue
			}
			ts := time.Now().Unix()
			if ev.GetTime() != nil && ev.GetTime().IsValid() {
				if t := ev.GetTime().AsTime().Unix(); t > 0 {
					ts = t
				}
			}
			evKey := attrs["play_event_id"]
			if evKey == "" {
				evKey = ev.GetId()
			}
			lbKey := evKey + ":lb"
			if p.wasScrobbled(lbKey) {
				handledCompleted = true
				continue
			}
			if err := p.submitListen(ctx, cred, "single", attrs, ts); err != nil {
				if errors.Is(err, errTransientScrobble) {
					if firstTransient == nil {
						firstTransient = err
					}
				} else {
					p.markScrobbledKey(lbKey)
					handledCompleted = true
				}
			} else {
				p.markScrobbledKey(lbKey)
				handledCompleted = true
			}
		}
	}
	if firstTransient != nil {
		return nil, connect.NewError(connect.CodeUnavailable, firstTransient.Error())
	}
	if completedTrackEvents > 0 && !handledCompleted {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "no ListenBrainz credentials linked for user")
	}
	return &pluginv1.ConsumeResponse{}, nil
}

func (p *plugin) submitListen(ctx context.Context, cred listenBrainzCredential, listenType string, attrs map[string]string, ts int64) error {
	additional := map[string]any{
		"submission_client": "Mavio",
	}
	if durMs, err := strconv.ParseInt(strings.TrimSpace(attrs["duration_ms"]), 10, 64); err == nil && durMs > 0 {
		additional["duration_ms"] = durMs
	}
	recMBID := strings.TrimSpace(attrs["musicbrainz_track"])
	relMBID := strings.TrimSpace(attrs["musicbrainz_album"])
	if !isUUID(recMBID) && listenType == "single" {
		recMBID, relMBID = p.lookupRecordingMBID(ctx, cred, attrs["artist"], attrs["title"], attrs["album"])
	}
	if isUUID(recMBID) {
		additional["recording_mbid"] = recMBID
	}
	if isUUID(relMBID) {
		additional["release_mbid"] = relMBID
	}
	if rg := strings.TrimSpace(attrs["musicbrainz_release_group"]); isUUID(rg) {
		additional["release_group_mbid"] = rg
	}
	if a := strings.TrimSpace(attrs["musicbrainz_artist"]); isUUID(a) {
		additional["artist_mbids"] = []string{a}
	}
	trackMeta := map[string]any{
		"artist_name":     attrs["artist"],
		"track_name":      attrs["title"],
		"additional_info": additional,
	}
	if alb := strings.TrimSpace(attrs["album"]); alb != "" {
		trackMeta["release_name"] = alb
	}
	item := map[string]any{
		"track_metadata": trackMeta,
	}
	if listenType == "single" {
		item["listened_at"] = ts
	}
	body := map[string]any{
		"listen_type": listenType,
		"payload":     []map[string]any{item},
	}
	status, err := p.doJSON(ctx, http.MethodPost, p.apiBase(cred)+"/1/submit-listens", cred.Token, body, nil)
	if err != nil {
		if status == 0 || status == http.StatusTooManyRequests || status >= 500 {
			return fmt.Errorf("%w: listenbrainz submit-listens: %w", errTransientScrobble, err)
		}
		return fmt.Errorf("listenbrainz submit-listens: %w", err)
	}
	return nil
}

func (p *plugin) submitRecordingFeedback(ctx context.Context, cred listenBrainzCredential, recordingMBID string, score int) error {
	body := map[string]any{
		"recording_mbid": recordingMBID,
		"score":          score,
	}
	status, err := p.doJSON(ctx, http.MethodPost, p.apiBase(cred)+"/1/feedback/recording-feedback", cred.Token, body, nil)
	if err != nil {
		if status == 0 || status == http.StatusTooManyRequests || status >= 500 {
			return fmt.Errorf("%w: listenbrainz recording-feedback: %w", errTransientScrobble, err)
		}
		return err
	}
	return nil
}

// ============================================================================
// AccountLinkService
// ============================================================================

func (p *plugin) validateListenBrainzToken(ctx context.Context, token string) (string, bool, error) {
	cred := listenBrainzCredential{Token: token}
	var payload struct {
		Valid    bool   `json:"valid"`
		UserName string `json:"user_name"`
	}
	_, err := p.doJSON(ctx, http.MethodGet, p.apiBase(cred)+"/1/validate-token", token, nil, &payload)
	if err != nil {
		return "", false, err
	}
	return payload.UserName, payload.Valid, nil
}

func (p *plugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
	return pluginv1.ListAccountProvidersResponse_builder{
		Providers: []*pluginv1.AccountProviderInfo{
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("listenbrainz"),
				Name:           proto.String("ListenBrainz"),
				Description:    proto.String("Link your ListenBrainz User Token for scrobbling, love sync, Weekly Jams/Exploration, and Music Neighbors."),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(false),
				Methods: []*pluginv1.AccountLoginMethod{
					pluginv1.AccountLoginMethod_builder{
						Id:          proto.String("token"),
						Name:        proto.String("User Token"),
						Kind:        pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_TOKEN.Enum(),
						Description: proto.String("Paste your ListenBrainz User Token (verified live)"),
					}.Build(),
				},
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) StartAccountLogin(_ context.Context, req *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	if req.GetProvider() != "listenbrainz" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	return pluginv1.StartAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT.Enum(),
			Url: pluginv1.AccountLoginURL_builder{
				Url:          proto.String("https://listenbrainz.org/settings/"),
				Instructions: proto.String("Open your ListenBrainz settings page to copy your User Token, then paste it below."),
			}.Build(),
			Prompt: pluginv1.AccountLoginPrompt_builder{
				Id:          proto.String("token"),
				Message:     proto.String("ListenBrainz User Token"),
				Placeholder: proto.String("xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"),
				Secret:      proto.Bool(true),
				Help:        proto.String("Mavio validates the token live and automatically detects your ListenBrainz username."),
			}.Build(),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) PollAccountLogin(context.Context, *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	return nil, connect.NewError(connect.CodeInvalidArgument, "polling is not used by this provider")
}

func (p *plugin) AnswerAccountLogin(ctx context.Context, req *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	if req.GetProvider() != "listenbrainz" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	tok := strings.TrimSpace(req.GetValue())
	if tok == "" {
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String("User token cannot be empty"),
			}.Build(),
		}.Build(), nil
	}
	user, valid, err := p.validateListenBrainzToken(ctx, tok)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "validate ListenBrainz token: %v", err).WithCause(err)
	}
	if !valid {
		return pluginv1.AnswerAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED.Enum(),
				Error:  proto.String("ListenBrainz rejected this token — check that you copied the full User Token"),
			}.Build(),
		}.Build(), nil
	}
	credRaw, _ := json.Marshal(listenBrainzCredential{Token: tok, Username: user})
	return pluginv1.AnswerAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status:  pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
			Message: proto.String("Connected to ListenBrainz as " + user),
			Result: pluginv1.AccountCredentialResult_builder{
				CredentialJson: proto.String(string(credRaw)),
				Profile: pluginv1.AccountProfile_builder{
					AccountId:   proto.String(user),
					DisplayName: proto.String(user),
					Tier:        proto.String("Scrobbler"),
					Subtitle:    proto.String("listenbrainz.org/user/" + user),
				}.Build(),
			}.Build(),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) VerifyAccount(ctx context.Context, req *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	if req.GetProvider() != "listenbrainz" {
		return nil, connect.Errorf(connect.CodeNotFound, "unknown provider %q", req.GetProvider())
	}
	var cred listenBrainzCredential
	if req.GetCredentialJson() == "" || json.Unmarshal([]byte(req.GetCredentialJson()), &cred) != nil || cred.Token == "" {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED.Enum(),
			Message: proto.String("Not linked"),
		}.Build(), nil
	}
	user, valid, err := p.validateListenBrainzToken(ctx, cred.Token)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "verify ListenBrainz token: %v", err).WithCause(err)
	}
	if !valid {
		return pluginv1.VerifyAccountResponse_builder{
			Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED.Enum(),
			Message: proto.String("ListenBrainz token is invalid or revoked"),
		}.Build(), nil
	}
	return pluginv1.VerifyAccountResponse_builder{
		Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
		Message: proto.String("Token verified"),
		Profile: pluginv1.AccountProfile_builder{
			AccountId:   proto.String(user),
			DisplayName: proto.String(user),
			Tier:        proto.String("Scrobbler"),
			Subtitle:    proto.String("listenbrainz.org/user/" + user),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) RefreshAccount(context.Context, *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "ListenBrainz tokens do not require refresh")
}

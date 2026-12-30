package rpc

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/music"
	"github.com/mavioai/mavio/libs/core"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

const (
	musicVideoGrantTTL        = 2 * time.Hour
	maxMusicVideoGrantsPerDev = 3
	maxMusicVideoGrantsTotal  = 256
	maxHLSManifestBytes       = 4 << 20 // 4 MiB
)

type musicVideoGrant struct {
	token            string
	deviceKey        string
	pluginID         string
	streamKind       pluginv1.MusicVideoStreamKind
	videoURL         string
	audioURL         string
	contentType      string
	audioContentType string
	durationMs       int64
	headers          map[string]string
	hmacKey          [32]byte
	expiresAt        time.Time

	mu     sync.Mutex
	cancel context.CancelFunc
	ctx    context.Context
}

func (g *musicVideoGrant) revoke() {
	if g == nil {
		return
	}
	g.mu.Lock()
	c := g.cancel
	g.mu.Unlock()
	if c != nil {
		c()
	}
}

func (g *musicVideoGrant) contextFor(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	g.mu.Lock()
	grantCtx := g.ctx
	g.mu.Unlock()
	if grantCtx == nil {
		return ctx, cancel
	}
	stop := context.AfterFunc(grantCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func (g *musicVideoGrant) signHLSURL(raw string) string {
	mac := hmac.New(sha256.New, g.hmacKey[:])
	mac.Write([]byte(raw))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (g *musicVideoGrant) verifyHLSURL(raw, sig string) bool {
	want := g.signHLSURL(raw)
	return hmac.Equal([]byte(want), []byte(sig))
}

func videoDeviceKey(ctx context.Context) string {
	if p, ok := auth.FromContext(ctx); ok && !p.User.ID.IsZero() {
		dev := strings.TrimSpace(p.Session.DeviceID)
		if dev == "" {
			dev = p.Session.ID.String()
		}
		return p.User.ID.String() + ":" + dev
	}
	return "anon"
}

func (s *MusicDiscoverService) mintVideoGrant(
	ctx context.Context,
	pluginID string,
	kind pluginv1.MusicVideoStreamKind,
	videoURL, audioURL, contentType, audioContentType string,
	headers map[string]string,
) *musicVideoGrant {
	var tokBytes [24]byte
	_, _ = rand.Read(tokBytes[:])
	token := hex.EncodeToString(tokBytes[:])

	var hmacKey [32]byte
	_, _ = rand.Read(hmacKey[:])

	grantCtx, cancel := context.WithCancel(context.Background())
	now := s.now()
	g := &musicVideoGrant{
		token:            token,
		deviceKey:        videoDeviceKey(ctx),
		pluginID:         pluginID,
		streamKind:       kind,
		videoURL:         videoURL,
		audioURL:         audioURL,
		contentType:      contentType,
		audioContentType: audioContentType,
		headers:          maps.Clone(headers),
		hmacKey:          hmacKey,
		expiresAt:        now.Add(musicVideoGrantTTL),
		ctx:              grantCtx,
		cancel:           cancel,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.videoGrants == nil {
		s.videoGrants = make(map[string]*musicVideoGrant)
	}
	if s.deviceVideoGrants == nil {
		s.deviceVideoGrants = make(map[string][]string)
	}
	// Prune expired grants.
	for k, existing := range s.videoGrants {
		if now.After(existing.expiresAt) {
			existing.revoke()
			delete(s.videoGrants, k)
		}
	}
	// Enforce per-(user_id, device_id) concurrency cap: evict & cancel oldest
	// active video grants once exceeding maxMusicVideoGrantsPerDev.
	list := slices.DeleteFunc(s.deviceVideoGrants[g.deviceKey], func(tok string) bool {
		_, ok := s.videoGrants[tok]
		return !ok
	})
	for len(list) >= maxMusicVideoGrantsPerDev {
		oldest := list[0]
		list = list[1:]
		if og, ok := s.videoGrants[oldest]; ok {
			og.revoke()
			delete(s.videoGrants, oldest)
		}
	}
	list = append(list, token)
	s.deviceVideoGrants[g.deviceKey] = list

	// Global safety cap.
	if len(s.videoGrants) >= maxMusicVideoGrantsTotal {
		var oldestTok string
		var oldestExp time.Time
		for k, v := range s.videoGrants {
			if oldestTok == "" || v.expiresAt.Before(oldestExp) {
				oldestTok = k
				oldestExp = v.expiresAt
			}
		}
		if oldestTok != "" {
			s.videoGrants[oldestTok].revoke()
			delete(s.videoGrants, oldestTok)
		}
	}
	s.videoGrants[token] = g
	return g
}

func (s *MusicDiscoverService) findLocalTrackID(ctx context.Context, isrc, title, artist string, durationMs int64) string {
	if s.matcher == nil || strings.TrimSpace(title) == "" {
		return ""
	}
	p, err := principal(ctx)
	if err != nil {
		return ""
	}
	return s.matcher.MatchTrack(ctx, &p.User, isrc, title, artist, durationMs)
}

func (s *MusicDiscoverService) annotateLocalVideoMatches(ctx context.Context, videos []*musicv1.OnlineMusicVideo) {
	if s.matcher == nil || len(videos) == 0 {
		return
	}
	p, err := principal(ctx)
	if err != nil {
		return
	}
	for _, v := range videos {
		if v == nil || v.GetLocalItemId() != "" {
			continue
		}
		if id := s.matcher.MatchMusicVideo(ctx, &p.User, v.GetTitle(), v.GetArtist(), v.GetDurationMs()); id != "" {
			v.SetLocalItemId(id)
		}
	}
}

func (s *MusicDiscoverService) localMVToOnlineProto(it core.Item) *musicv1.OnlineMusicVideo {
	artist := ""
	if len(it.Artists) > 0 {
		artist = strings.Join(it.Artists, " / ")
	}
	kind := "mv"
	for _, tag := range it.Tags {
		switch strings.ToLower(strings.TrimSpace(tag)) {
		case "concert", "live", "lyric":
			kind = strings.ToLower(strings.TrimSpace(tag))
		}
	}
	if kind == "mv" && it.Runtime > 15*time.Minute {
		kind = "concert"
	}
	return musicv1.OnlineMusicVideo_builder{
		PluginId:    proto.String(core.LocalMusicVideoPluginID),
		PluginName:  proto.String("Local"),
		MvId:        proto.String(it.ID.String()),
		Title:       proto.String(it.Name),
		Artist:      proto.String(artist),
		DurationMs:  proto.Int64(it.Runtime.Milliseconds()),
		VideoKind:   proto.String(kind),
		LocalItemId: proto.String(it.ID.String()),
		Year:        proto.Int32(int32(it.ProductionYear)),
	}.Build()
}

func (s *MusicDiscoverService) mergeLocalArtistVideos(ctx context.Context, artistName string, online []*musicv1.OnlineMusicVideo) []*musicv1.OnlineMusicVideo {
	s.annotateLocalVideoMatches(ctx, online)
	if s.matcher == nil || strings.TrimSpace(artistName) == "" {
		return online
	}
	p, err := principal(ctx)
	if err != nil {
		return online
	}
	localItems := s.matcher.ListLocalMusicVideos(ctx, &p.User, artistName, "", 40)
	if len(localItems) == 0 {
		return online
	}
	represented := make(map[string]bool, len(online))
	for _, v := range online {
		if lid := v.GetLocalItemId(); lid != "" {
			represented[lid] = true
		}
	}
	out := make([]*musicv1.OnlineMusicVideo, 0, len(localItems)+len(online))
	for _, it := range localItems {
		if represented[it.ID.String()] {
			continue
		}
		out = append(out, s.localMVToOnlineProto(it))
	}
	out = append(out, online...)
	return out
}

// ListOnlineMusicVideos aggregates authorized local/cloud KindMusicVideo items
// and platform MVs across MV-capable streaming plugins.
func (s *MusicDiscoverService) ListOnlineMusicVideos(ctx context.Context, req *musicv1.ListOnlineMusicVideosRequest) (*musicv1.ListOnlineMusicVideosResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	filterPlugin := strings.TrimSpace(req.GetPluginId())
	browseKind := strings.ToLower(strings.TrimSpace(req.GetBrowseKind()))
	lang := strings.TrimSpace(req.GetLanguage())
	limit := req.GetLimit()
	if limit <= 0 {
		limit = 24
	}
	offset := req.GetOffset()
	artistID := strings.TrimSpace(req.GetArtistId())
	trackID := strings.TrimSpace(req.GetTrackId())
	query := strings.TrimSpace(strings.Join(nonEmptyStrings(req.GetTitle(), req.GetArtist()), " "))

	// Cache browse-mode responses (no search/artist/track filter) per user for 5 minutes
	// so switching between Featured / Charts / New / Live and platform pills is instant.
	cacheable := query == "" && artistID == "" && trackID == "" && filterPlugin != core.LocalMusicVideoPluginID
	var cacheKey string
	if cacheable {
		cacheKey = p.User.ID.String() + "|" + filterPlugin + "|" + browseKind + "|" + lang + "|" + strconv.Itoa(int(limit)) + "|" + strconv.Itoa(int(offset))
		now := s.now()
		s.mu.Lock()
		if hit, ok := s.mvBrowseCache[cacheKey]; ok && now.Before(hit.expiresAt) {
			s.mu.Unlock()
			return proto.CloneOf(hit.resp), nil
		}
		s.mu.Unlock()
	}

	// Discover MV-capable streaming platforms up front so we know whether online
	// charts/new releases are available when deciding local MV placement.
	var targets []MusicDiscoverPlugin
	if filterPlugin != core.LocalMusicVideoPluginID {
		for _, pl := range s.allPlugins() {
			if pl.Platform == nil {
				continue
			}
			if filterPlugin != "" && pl.ID != filterPlugin {
				continue
			}
			if caps := s.pluginCaps(ctx, pl); caps != nil && caps.GetMusicVideo() {
				targets = append(targets, pl)
			}
		}
	}

	var out []*musicv1.OnlineMusicVideo
	seenLocal := map[string]bool{}

	// 1. Include authorized local/cloud KindMusicVideo items when requested directly,
	// searching, or browsing Featured / Live (or when no streaming MV platforms exist).
	// On online Charts / New Releases in "All" view, omit prepending old local files
	// so streaming rankings and fresh releases remain at the top.
	includeLocal := filterPlugin == core.LocalMusicVideoPluginID ||
		(filterPlugin == "" && (query != "" || artistID != "" || trackID != "" || len(targets) == 0 || browseKind == "" || browseKind == "featured" || browseKind == "live"))
	if includeLocal && s.matcher != nil {
		localMVs := s.matcher.ListLocalMusicVideos(ctx, &p.User, req.GetArtist(), req.GetTitle(), int(limit))
		if browseKind == "new" {
			slices.SortStableFunc(localMVs, func(a, b core.Item) int {
				if a.ProductionYear != b.ProductionYear {
					return b.ProductionYear - a.ProductionYear
				}
				return b.DateAdded.Compare(a.DateAdded)
			})
		}
		for _, it := range localMVs {
			mv := s.localMVToOnlineProto(it)
			if browseKind == "live" && mv.GetVideoKind() != "live" && mv.GetVideoKind() != "concert" {
				continue
			}
			seenLocal[it.ID.String()] = true
			out = append(out, mv)
		}
	}

	// 2. Query MV-capable streaming platforms in parallel.
	perPlugin := make([][]*musicv1.OnlineMusicVideo, len(targets))
	var hasMore bool
	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(6)
	for i, pl := range targets {
		g.Go(func() error {
			pctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			resp, rerr := pl.Platform.GetMusicVideos(pctx, pluginv1.GetMusicVideosRequest_builder{
				ArtistId:   proto.String(artistID),
				TrackId:    proto.String(trackID),
				BrowseKind: proto.String(browseKind),
				Query:      proto.String(query),
				Offset:     proto.Int32(offset),
				Limit:      proto.Int32(limit),
				Language:   proto.String(lang),
			}.Build())
			if rerr != nil {
				slog.WarnContext(ctx, "get music videos", "plugin", pl.ID, "err", rerr)
				return nil
			}
			plName := localizedMusicPluginName(pl.ID, pl.Name, lang)
			for _, v := range resp.GetVideos() {
				if cv := convertMusicVideo(pl.ID, plName, v); cv != nil {
					perPlugin[i] = append(perPlugin[i], cv)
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

	onlineVideos := interleaveSlice(perPlugin, func(v *musicv1.OnlineMusicVideo) string { return v.GetPluginId() + ":" + v.GetMvId() })
	s.annotateLocalVideoMatches(ctx, onlineVideos)
	for _, v := range onlineVideos {
		if lid := v.GetLocalItemId(); lid != "" && seenLocal[lid] {
			continue
		}
		out = append(out, v)
	}
	result := musicv1.ListOnlineMusicVideosResponse_builder{
		Videos:  out,
		HasMore: proto.Bool(hasMore),
	}.Build()
	if cacheable && len(out) > 0 {
		s.mu.Lock()
		if len(s.mvBrowseCache) >= 128 {
			clear(s.mvBrowseCache)
		}
		s.mvBrowseCache[cacheKey] = cachedMVBrowse{
			resp:      proto.CloneOf(result),
			expiresAt: s.now().Add(musicHomeCacheTTL),
		}
		s.mu.Unlock()
	}
	return result, nil
}

// ResolveOnlineMusicVideo resolves an MV playback target with full user ACL
// checks, optional CarPlay/Android Auto audio-only safety fallback, and
// Progressive / HLS / Split DASH streaming proxy grants.
func (s *MusicDiscoverService) ResolveOnlineMusicVideo(ctx context.Context, req *musicv1.ResolveOnlineMusicVideoRequest) (*musicv1.ResolveOnlineMusicVideoResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pluginID := strings.TrimSpace(req.GetPluginId())
	mvID := strings.TrimSpace(req.GetMvId())
	title := strings.TrimSpace(req.GetTitle())
	artist := strings.TrimSpace(req.GetArtist())
	localTrackIDStr := strings.TrimSpace(req.GetLocalTrackId())
	var localTrackID core.ID
	if localTrackIDStr != "" {
		localTrackID, _ = core.ParseID(localTrackIDStr)
	}

	// CarPlay / Android Auto driving-safety path: strictly return audio-only
	// delivery (linked studio track -> standalone local MV audio-only marker ->
	// YouTube GetMusicStream -> cross-platform audio rescue -> ffmpeg -vn -c:a copy).
	if req.GetPreferAudioOnly() {
		return s.resolveMusicVideoAudioOnly(ctx, &p.User, req)
	}

	// 1. Check explicit user-pinned TrackSourceMapping (media_type = "video").
	var pinnedLocalMV core.ID
	var pinnedPlugin, pinnedExtID string
	for _, sm := range s.lookupSavedMappings(ctx, localTrackID, title, artist, core.TrackMediaTypeVideo) {
		if !sm.Pinned {
			continue
		}
		if sm.PluginID == core.LocalMusicVideoPluginID {
			if id, perr := core.ParseID(sm.ExternalID); perr == nil && s.store != nil {
				if it, ierr := s.store.Items().Get(ctx, id); ierr == nil && p.User.CanAccess(&it) {
					pinnedLocalMV = id
					break
				}
			}
			continue
		}
		if pinnedPlugin == "" && sm.PluginID != "" && sm.ExternalID != "" {
			pinnedPlugin = sm.PluginID
			pinnedExtID = sm.ExternalID
		}
	}
	if !pinnedLocalMV.IsZero() {
		return musicv1.ResolveOnlineMusicVideoResponse_builder{
			LocalItemId: proto.String(pinnedLocalMV.String()),
			StreamKind:  proto.String("local"),
			SourceName:  proto.String("Local"),
		}.Build(), nil
	}

	// 2. Direct local MV request or authorized LibraryMatcher match (always
	// checked through u.CanAccess).
	if pluginID == core.LocalMusicVideoPluginID && mvID != "" {
		if id, perr := core.ParseID(mvID); perr == nil && s.store != nil {
			it, ierr := s.store.Items().Get(ctx, id)
			if ierr != nil || !p.User.CanAccess(&it) {
				return nil, connect.NewError(connect.CodeNotFound, "music video not found")
			}
			return musicv1.ResolveOnlineMusicVideoResponse_builder{
				LocalItemId: proto.String(it.ID.String()),
				StreamKind:  proto.String("local"),
				DurationMs:  proto.Int64(it.Runtime.Milliseconds()),
				SourceName:  proto.String("Local"),
			}.Build(), nil
		}
	}
	if pluginID == "" && mvID == "" && s.matcher != nil && title != "" {
		if lid := s.matcher.MatchMusicVideo(ctx, &p.User, title, artist, 0); lid != "" {
			return musicv1.ResolveOnlineMusicVideoResponse_builder{
				LocalItemId: proto.String(lid),
				StreamKind:  proto.String("local"),
				SourceName:  proto.String("Local"),
			}.Build(), nil
		}
	}

	// 3. Resolve platform MV stream.
	effPlugin := pluginID
	effMvID := mvID
	if pinnedPlugin != "" && (effPlugin == "" || effPlugin == pinnedPlugin) {
		effPlugin = pinnedPlugin
		effMvID = pinnedExtID
	}

	// If no explicit mv_id was provided, search MV-capable plugins by title+artist
	// and require a high-confidence title/artist match (never blindly pick [0]).
	if effMvID == "" && title != "" {
		listResp, lerr := s.ListOnlineMusicVideos(ctx, musicv1.ListOnlineMusicVideosRequest_builder{
			PluginId: proto.String(effPlugin),
			Title:    proto.String(title),
			Artist:   proto.String(artist),
			Limit:    proto.Int32(8),
		}.Build())
		if lerr == nil && len(listResp.GetVideos()) > 0 {
			var best *musicv1.OnlineMusicVideo
			bestScore := 44 // minimum score 45 required
			wantArtistNorm := music.NormalizeKey(music.FirstArtist(artist))
			for _, cand := range listResp.GetVideos() {
				sc := music.ScoreTrackMatch(cand.GetTitle(), cand.GetArtist(), cand.GetDurationMs(), false, title, artist, 0)
				if wantArtistNorm != "" {
					candArtistNorm := music.NormalizeKey(music.FirstArtist(cand.GetArtist()))
					if candArtistNorm != "" && !strings.Contains(candArtistNorm, wantArtistNorm) && !strings.Contains(wantArtistNorm, candArtistNorm) {
						continue
					}
				}
				if sc > bestScore {
					bestScore = sc
					best = cand
				}
			}
			if best != nil {
				if best.GetLocalItemId() != "" {
					return musicv1.ResolveOnlineMusicVideoResponse_builder{
						LocalItemId: proto.String(best.GetLocalItemId()),
						StreamKind:  proto.String("local"),
						DurationMs:  proto.Int64(best.GetDurationMs()),
						SourceName:  proto.String("Local"),
					}.Build(), nil
				}
				effPlugin = best.GetPluginId()
				effMvID = best.GetMvId()
			}
		}
	}
	if effPlugin == "" || effMvID == "" {
		return nil, connect.NewError(connect.CodeNotFound, "no playable music video found")
	}

	pl, ok := s.findPlugin(effPlugin)
	if !ok || pl.Platform == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "music plugin %q unavailable", effPlugin)
	}
	pctx, cancel := context.WithTimeout(ctx, musicStreamResolveTimeout)
	defer cancel()
	streamResp, serr := pl.Platform.GetMusicVideoStream(pctx, pluginv1.GetMusicVideoStreamRequest_builder{
		MvId:      proto.String(effMvID),
		MaxHeight: proto.Int32(req.GetMaxHeight()),
	}.Build())
	if serr != nil {
		return nil, connectError(ctx, serr)
	}
	primaryURL := strings.TrimSpace(streamResp.GetUrl())
	if err := validateUpstreamVideoURL(primaryURL); err != nil {
		return nil, connect.Errorf(connect.CodeUnavailable, "invalid music video stream URL: %v", err)
	}
	audioURL := strings.TrimSpace(streamResp.GetAudioUrl())
	if audioURL != "" {
		if err := validateUpstreamVideoURL(audioURL); err != nil {
			return nil, connect.Errorf(connect.CodeUnavailable, "invalid music video audio URL: %v", err)
		}
	}
	headers := maps.Clone(streamResp.GetHeaders())
	if headers == nil {
		headers = map[string]string{}
	}
	for k, v := range s.headersForVideoURL(ctx, primaryURL) {
		if _, exists := headers[k]; !exists {
			headers[k] = v
		}
	}

	kind := streamResp.GetStreamKind()
	if kind == pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_UNSPECIFIED {
		if strings.Contains(strings.ToLower(primaryURL), ".m3u8") {
			kind = pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS
		} else if audioURL != "" {
			kind = pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE
		} else {
			kind = pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE
		}
	}

	grant := s.mintVideoGrant(
		ctx,
		pl.ID,
		kind,
		primaryURL,
		audioURL,
		streamResp.GetContentType(),
		streamResp.GetAudioContentType(),
		headers,
	)
	grant.durationMs = streamResp.GetDurationMs()

	var streamPath, audioPath, kindStr string
	respCT := streamResp.GetContentType()
	switch kind {
	case pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS:
		streamPath = MusicVideoPrefix + grant.token + "/index.m3u8"
		kindStr = "hls"
		respCT = "application/vnd.apple.mpegurl"
	case pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE:
		// Primary stream_path serves an on-demand ffmpeg -c copy muxed stream
		// (video/mp4 or video/webm matching codecs); native/MSE clients may also
		// consume /manifest.mpd or /video + /audio directly with full HTTP Range.
		streamPath = MusicVideoPrefix + grant.token
		audioPath = MusicVideoPrefix + grant.token + "/audio"
		kindStr = "dash_separate"
		_, respCT, _ = splitDASHOutputContainer(grant.contentType, grant.audioContentType)
	default:
		streamPath = MusicVideoPrefix + grant.token
		kindStr = "progressive"
	}

	quals := make([]*musicv1.OnlineMusicVideoQuality, 0, len(streamResp.GetQualities()))
	for _, q := range streamResp.GetQualities() {
		quals = append(quals, musicv1.OnlineMusicVideoQuality_builder{
			Height:      proto.Int32(q.GetHeight()),
			Label:       proto.String(q.GetLabel()),
			Codec:       proto.String(q.GetCodec()),
			BitrateKbps: proto.Int32(q.GetBitrateKbps()),
		}.Build())
	}

	return musicv1.ResolveOnlineMusicVideoResponse_builder{
		StreamPath:      proto.String(streamPath),
		AudioStreamPath: proto.String(audioPath),
		StreamKind:      proto.String(kindStr),
		ContentType:     proto.String(respCT),
		Height:          proto.Int32(streamResp.GetHeight()),
		ResolutionLabel: proto.String(streamResp.GetResolutionLabel()),
		DurationMs:      proto.Int64(streamResp.GetDurationMs()),
		SourceName:      proto.String(pl.Name),
		Qualities:       quals,
	}.Build(), nil
}

// resolveMusicVideoAudioOnly implements the CarPlay / Android Auto driving
// safety fallback chain for MV selections:
//  1. Linked local/cloud studio track;
//  2. Standalone local/cloud KindMusicVideo (client requests audio-only profile via PlaybackService);
//  3. YouTube native audio-only GetMusicStream(video_id);
//  4. Cross-platform audio rescue;
//  5. On-the-fly ffmpeg -vn -c:a copy audio demux from QQ/NetEase MP4 MV stream.
func (s *MusicDiscoverService) resolveMusicVideoAudioOnly(ctx context.Context, u *core.User, req *musicv1.ResolveOnlineMusicVideoRequest) (*musicv1.ResolveOnlineMusicVideoResponse, error) {
	if raw := strings.TrimSpace(req.GetLocalTrackId()); raw != "" {
		if id, err := core.ParseID(raw); err == nil && s.store != nil {
			if it, err := s.store.Items().Get(ctx, id); err == nil && u.CanAccess(&it) {
				return musicv1.ResolveOnlineMusicVideoResponse_builder{
					LocalItemId: proto.String(it.ID.String()),
					StreamKind:  proto.String("audio_only"),
					DurationMs:  proto.Int64(it.Runtime.Milliseconds()),
					SourceName:  proto.String("Local"),
				}.Build(), nil
			}
		}
	}
	title := strings.TrimSpace(req.GetTitle())
	artist := strings.TrimSpace(req.GetArtist())
	if s.matcher != nil && title != "" {
		if id := s.matcher.MatchTrack(ctx, u, "", title, artist, 0); id != "" {
			return musicv1.ResolveOnlineMusicVideoResponse_builder{
				LocalItemId: proto.String(id),
				StreamKind:  proto.String("audio_only"),
				SourceName:  proto.String("Local"),
			}.Build(), nil
		}
	}
	pluginID := strings.TrimSpace(req.GetPluginId())
	mvID := strings.TrimSpace(req.GetMvId())
	if pluginID == core.LocalMusicVideoPluginID && mvID != "" && s.store != nil {
		if id, err := core.ParseID(mvID); err == nil {
			if it, err := s.store.Items().Get(ctx, id); err == nil && u.CanAccess(&it) {
				return musicv1.ResolveOnlineMusicVideoResponse_builder{
					LocalItemId: proto.String(it.ID.String()),
					StreamKind:  proto.String("audio_only"),
					DurationMs:  proto.Int64(it.Runtime.Milliseconds()),
					SourceName:  proto.String("Local"),
				}.Build(), nil
			}
		}
	}
	// YouTube MV IDs are valid video IDs for GetMusicStream audio-only resolution.
	if pluginID == "dev.mavio.music-youtube" && mvID != "" {
		if aresp, err := s.ResolveOnlineTrack(ctx, musicv1.ResolveOnlineTrackRequest_builder{
			PluginId:      proto.String(pluginID),
			ExternalIdKey: proto.String("youtube"),
			ExternalId:    proto.String(mvID),
			Title:         proto.String(title),
			Artist:        proto.String(artist),
			Quality:       proto.String("high"),
		}.Build()); err == nil && (aresp.GetLocalItemId() != "" || aresp.GetStreamPath() != "") {
			return musicv1.ResolveOnlineMusicVideoResponse_builder{
				LocalItemId: proto.String(aresp.GetLocalItemId()),
				StreamPath:  proto.String(aresp.GetStreamPath()),
				StreamKind:  proto.String("audio_only"),
				SourceName:  proto.String(aresp.GetSourceName()),
			}.Build(), nil
		}
	}
	// Try cross-platform audio rescue when title is known.
	if title != "" && pluginID != "" {
		if aresp, err := s.ResolveOnlineTrack(ctx, musicv1.ResolveOnlineTrackRequest_builder{
			PluginId:      proto.String(pluginID),
			ExternalIdKey: proto.String(defaultExtKeyForPlugin(pluginID)),
			ExternalId:    proto.String(strings.TrimSpace(req.GetTrackId())),
			Title:         proto.String(title),
			Artist:        proto.String(artist),
			Quality:       proto.String("high"),
		}.Build()); err == nil && (aresp.GetLocalItemId() != "" || aresp.GetStreamPath() != "") {
			return musicv1.ResolveOnlineMusicVideoResponse_builder{
				LocalItemId: proto.String(aresp.GetLocalItemId()),
				StreamPath:  proto.String(aresp.GetStreamPath()),
				StreamKind:  proto.String("audio_only"),
				SourceName:  proto.String(aresp.GetSourceName()),
			}.Build(), nil
		}
	}
	// Final fallback for QQ/NetEase standalone MVs: resolve video stream and
	// serve an on-the-fly ffmpeg -vn -c:a copy audio-only stream via /music/video/<grant>/audio-only.
	if pluginID != "" && mvID != "" {
		if pl, ok := s.findPlugin(pluginID); ok && pl.Platform != nil {
			pctx, cancel := context.WithTimeout(ctx, musicStreamResolveTimeout)
			defer cancel()
			if sresp, serr := pl.Platform.GetMusicVideoStream(pctx, pluginv1.GetMusicVideoStreamRequest_builder{
				MvId:      proto.String(mvID),
				MaxHeight: proto.Int32(720),
			}.Build()); serr == nil && validateUpstreamVideoURL(strings.TrimSpace(sresp.GetUrl())) == nil {
				audioU := strings.TrimSpace(sresp.GetAudioUrl())
				if audioU != "" && validateUpstreamVideoURL(audioU) != nil {
					audioU = ""
				}
				headers := maps.Clone(sresp.GetHeaders())
				if headers == nil {
					headers = map[string]string{}
				}
				for k, v := range s.headersForVideoURL(ctx, sresp.GetUrl()) {
					if _, exists := headers[k]; !exists {
						headers[k] = v
					}
				}
				grant := s.mintVideoGrant(
					ctx,
					pl.ID,
					pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE,
					strings.TrimSpace(sresp.GetUrl()),
					audioU,
					"audio/mp4",
					"audio/mp4",
					headers,
				)
				return musicv1.ResolveOnlineMusicVideoResponse_builder{
					StreamPath:  proto.String(MusicVideoPrefix + grant.token + "/audio-only"),
					StreamKind:  proto.String("audio_only"),
					ContentType: proto.String("audio/mp4"),
					DurationMs:  proto.Int64(sresp.GetDurationMs()),
					SourceName:  proto.String(pl.Name),
				}.Build(), nil
			}
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, "no audio-only fallback available for music video")
}

// VideoHandler serves GET/HEAD /music/video/{token}[/{subpath}] with pure
// streaming backpressure (no disk cache, no musicStreamBuffer, no prefetch),
// SSRF protection, plugin proxy routing, HLS playlist URI rewriting, and
// on-demand split-DASH ffmpeg -c copy remuxing.
func (s *MusicDiscoverService) VideoHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		token := r.PathValue("token")
		rest := r.PathValue("rest")
		if token == "" {
			trimmed := strings.TrimPrefix(r.URL.Path, MusicVideoPrefix)
			token, rest, _ = strings.Cut(trimmed, "/")
		}
		s.mu.Lock()
		grant, ok := s.videoGrants[token]
		s.mu.Unlock()
		if !ok || s.now().After(grant.expiresAt) {
			http.Error(w, "music video grant expired", http.StatusNotFound)
			return
		}

		reqCtx, cancel := grant.contextFor(r.Context())
		defer cancel()
		reqCtx = withStreamPlugin(reqCtx, grant.pluginID)

		switch {
		case rest == "index.m3u8":
			s.serveRewrittenHLS(reqCtx, w, r, grant, grant.videoURL)
		case rest == "manifest.mpd":
			s.serveSplitDASHManifest(w, r, grant)
		case rest == "hls":
			rawU := r.URL.Query().Get("u")
			sig := r.URL.Query().Get("sig")
			decoded, derr := base64.RawURLEncoding.DecodeString(rawU)
			if derr != nil || len(decoded) == 0 || !grant.verifyHLSURL(string(decoded), sig) {
				http.Error(w, "invalid HLS segment signature", http.StatusForbidden)
				return
			}
			target := string(decoded)
			if validateUpstreamVideoURL(target) != nil {
				http.Error(w, "invalid HLS target URL", http.StatusBadRequest)
				return
			}
			s.serveHLSOrSegment(reqCtx, w, r, grant, target)
		case rest == "video":
			s.proxyVideoDirect(reqCtx, w, r, grant, grant.videoURL, grant.contentType)
		case rest == "audio":
			if grant.audioURL == "" {
				http.Error(w, "no separate audio stream", http.StatusNotFound)
				return
			}
			s.proxyVideoDirect(reqCtx, w, r, grant, grant.audioURL, grant.audioContentType)
		case rest == "audio-only":
			if grant.audioURL != "" {
				s.proxyVideoDirect(reqCtx, w, r, grant, grant.audioURL, grant.audioContentType)
				return
			}
			s.serveFFmpegAudioOnlyDemux(reqCtx, w, r, grant)
		case grant.streamKind == pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE && grant.audioURL != "":
			s.serveFFmpegSplitDASHRemux(reqCtx, w, r, grant)
		default:
			s.proxyVideoDirect(reqCtx, w, r, grant, grant.videoURL, grant.contentType)
		}
	})
}

func validateUpstreamVideoURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("unsupported URL scheme or empty host")
	}
	return nil
}

func sameUpstreamHost(a, b string) bool {
	ua, ea := url.Parse(a)
	ub, eb := url.Parse(b)
	if ea != nil || eb != nil || ua.Host == "" || ub.Host == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

func isSensitiveHeaderKey(k string) bool {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "cookie", "authorization", "proxy-authorization", "referer", "origin":
		return true
	default:
		return false
	}
}

func (s *MusicDiscoverService) buildUpstreamVideoRequest(ctx context.Context, method, targetURL string, grant *musicVideoGrant, rangeHdr string) (*http.Request, error) {
	if err := validateUpstreamVideoURL(targetURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", musicDefaultProxyUA)
	sameHost := sameUpstreamHost(grant.videoURL, targetURL)
	for k, v := range grant.headers {
		if k == "" || v == "" {
			continue
		}
		// Never leak sensitive credentials or origin headers to third-party CDN hosts.
		if !sameHost && isSensitiveHeaderKey(k) {
			continue
		}
		req.Header.Set(k, v)
	}
	for k, v := range s.headersForVideoURL(ctx, targetURL) {
		if req.Header.Get(k) == "" || !sameHost {
			req.Header.Set(k, v)
		}
	}
	if rangeHdr != "" {
		req.Header.Set("Range", rangeHdr)
	}
	return req, nil
}

func (s *MusicDiscoverService) proxyVideoDirect(ctx context.Context, w http.ResponseWriter, r *http.Request, grant *musicVideoGrant, targetURL, fallbackCT string) {
	upReq, err := s.buildUpstreamVideoRequest(ctx, r.Method, targetURL, grant, r.Header.Get("Range"))
	if err != nil {
		http.Error(w, "invalid upstream URL", http.StatusBadGateway)
		return
	}
	resp, err := s.httpClient.Do(upReq)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		http.Error(w, "upstream music video error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = fallbackCT
	}
	if ct == "" {
		ct = "video/mp4"
	}
	w.Header().Set("Content-Type", ct)
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}
	if ar := resp.Header.Get("Accept-Ranges"); ar != "" {
		w.Header().Set("Accept-Ranges", ar)
	} else {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, resp.Body)
}

func (s *MusicDiscoverService) serveRewrittenHLS(ctx context.Context, w http.ResponseWriter, r *http.Request, grant *musicVideoGrant, manifestURL string) {
	upReq, err := s.buildUpstreamVideoRequest(ctx, http.MethodGet, manifestURL, grant, "")
	if err != nil {
		http.Error(w, "invalid HLS manifest URL", http.StatusBadGateway)
		return
	}
	resp, err := s.httpClient.Do(upReq)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		http.Error(w, "failed to fetch HLS manifest", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		http.Error(w, "upstream HLS error", resp.StatusCode)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxHLSManifestBytes))
	if err != nil {
		http.Error(w, "failed reading HLS manifest", http.StatusBadGateway)
		return
	}
	baseURL := resp.Request.URL
	rewritten := rewriteHLSPlaylist(string(raw), baseURL, grant)
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.WriteString(w, rewritten)
}

// serveHLSOrSegment fetches an HMAC-verified /hls target via s.httpClient and
// rewrites it if the response is an HLS playlist (by Content-Type or #EXTM3U
// magic prefix, even when the URL lacks a ".m3u8" extension); otherwise it
// streams the media segment bytes directly with full Range support.
func (s *MusicDiscoverService) serveHLSOrSegment(ctx context.Context, w http.ResponseWriter, r *http.Request, grant *musicVideoGrant, targetURL string) {
	upReq, err := s.buildUpstreamVideoRequest(ctx, r.Method, targetURL, grant, r.Header.Get("Range"))
	if err != nil {
		http.Error(w, "invalid HLS target URL", http.StatusBadGateway)
		return
	}
	resp, err := s.httpClient.Do(upReq)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		http.Error(w, "upstream HLS error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	ctLow := strings.ToLower(resp.Header.Get("Content-Type"))
	isManifest := strings.Contains(ctLow, "mpegurl") || strings.Contains(strings.ToLower(targetURL), ".m3u8")

	var bodyReader io.Reader = resp.Body
	if !isManifest && r.Method == http.MethodGet && resp.StatusCode == http.StatusOK {
		br := bufio.NewReader(resp.Body)
		if peek, _ := br.Peek(7); strings.HasPrefix(string(peek), "#EXTM3U") {
			isManifest = true
		}
		bodyReader = br
	}

	if isManifest {
		if resp.StatusCode >= 400 {
			http.Error(w, "upstream HLS error", resp.StatusCode)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		raw, rerr := io.ReadAll(io.LimitReader(bodyReader, maxHLSManifestBytes))
		if rerr != nil {
			return
		}
		rewritten := rewriteHLSPlaylist(string(raw), resp.Request.URL, grant)
		_, _ = io.WriteString(w, rewritten)
		return
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "video/mp2t"
	}
	w.Header().Set("Content-Type", ct)
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}
	if ar := resp.Header.Get("Accept-Ranges"); ar != "" {
		w.Header().Set("Accept-Ranges", ar)
	} else {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, bodyReader)
}

func rewriteHLSPlaylist(body string, baseURL *url.URL, grant *musicVideoGrant) string {
	rewriteURI := func(rawURI string) string {
		trimmed := strings.TrimSpace(rawURI)
		if trimmed == "" {
			return rawURI
		}
		resolved := trimmed
		if ref, err := url.Parse(trimmed); err == nil && baseURL != nil {
			resolved = baseURL.ResolveReference(ref).String()
		}
		enc := base64.RawURLEncoding.EncodeToString([]byte(resolved))
		sig := grant.signHLSURL(resolved)
		return MusicVideoPrefix + grant.token + "/hls?u=" + enc + "&sig=" + sig
	}

	rewriteAllQuotedURIs := func(line string) string {
		var b strings.Builder
		rest := line
		for {
			idx := strings.Index(rest, `URI="`)
			if idx < 0 {
				b.WriteString(rest)
				break
			}
			start := idx + len(`URI="`)
			end := strings.Index(rest[start:], `"`)
			if end < 0 {
				b.WriteString(rest)
				break
			}
			b.WriteString(rest[:start])
			b.WriteString(rewriteURI(rest[start : start+end]))
			b.WriteByte('"')
			rest = rest[start+end+1:]
		}
		return b.String()
	}

	var out strings.Builder
	scanner := bufio.NewScanner(strings.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64*1024), maxHLSManifestBytes)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			out.WriteString("\n")
		case strings.HasPrefix(trimmed, "#"):
			out.WriteString(rewriteAllQuotedURIs(line))
			out.WriteByte('\n')
		default:
			out.WriteString(rewriteURI(trimmed))
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func (s *MusicDiscoverService) ffmpegBinary() string {
	s.mu.Lock()
	p := s.ffmpegPath
	s.mu.Unlock()
	if p == "" {
		return "ffmpeg"
	}
	return p
}

// splitDASHOutputContainer chooses a container compatible with the paired
// video/audio codecs (e.g. WebM for VP9/AV1+Opus 4K streams; fragmented MP4
// for H.264+AAC).
func splitDASHOutputContainer(videoCT, audioCT string) (muxer, contentType string, extraArgs []string) {
	vLow := strings.ToLower(videoCT)
	aLow := strings.ToLower(audioCT)
	if strings.Contains(vLow, "webm") || strings.Contains(aLow, "webm") ||
		strings.Contains(vLow, "vp9") || strings.Contains(vLow, "av01") || strings.Contains(aLow, "opus") {
		return "webm", "video/webm", nil
	}
	return "mp4", "video/mp4", []string{"-movflags", "frag_keyframe+empty_moov+delay_moov"}
}

// serveSplitDASHManifest returns a lightweight local DASH MPD pointing at the
// Range-capable /video and /audio sub-routes so MSE/native players can seek 4K
// split-DASH streams arbitrarily without piped remuxing.
func (s *MusicDiscoverService) serveSplitDASHManifest(w http.ResponseWriter, r *http.Request, grant *musicVideoGrant) {
	if grant.audioURL == "" {
		http.Error(w, "no split DASH streams", http.StatusNotFound)
		return
	}
	vMime := grant.contentType
	if vMime == "" {
		vMime = "video/mp4"
	}
	aMime := grant.audioContentType
	if aMime == "" {
		aMime = "audio/mp4"
	}
	durAttr := ""
	if grant.durationMs > 0 {
		durAttr = fmt.Sprintf(` mediaPresentationDuration="PT%.3fS"`, float64(grant.durationMs)/1000.0)
	}
	mpd := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static"%s profiles="urn:mpeg:dash:profile:isoff-on-demand:2011">
  <Period id="0">
    <AdaptationSet mimeType="%s" contentType="video">
      <Representation id="v0" mimeType="%s" bandwidth="4000000">
        <BaseURL>%s%s/video</BaseURL>
      </Representation>
    </AdaptationSet>
    <AdaptationSet mimeType="%s" contentType="audio">
      <Representation id="a0" mimeType="%s" bandwidth="192000">
        <BaseURL>%s%s/audio</BaseURL>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>
`, durAttr, vMime, vMime, MusicVideoPrefix, grant.token, aMime, aMime, MusicVideoPrefix, grant.token)
	w.Header().Set("Content-Type", "application/dash+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.WriteString(w, mpd)
}

// startInternalVideoFeed spins up an ephemeral per-request 127.0.0.1:0 loopback
// HTTP server gated by a random 128-bit path secret. Every request from ffmpeg
// flows through s.proxyVideoDirect -> s.httpClient, preserving safeMusicDialContext
// SSRF protection, redirect validation, cross-origin sensitive header stripping,
// plugin proxy routing, full HTTP Range seeking (critical for trailing-moov MP4s
// and ?start= fast seeking), and full Windows/macOS/Linux portability without
// relying on Unix-only cmd.ExtraFiles.
func (s *MusicDiscoverService) startInternalVideoFeed(ctx context.Context, grant *musicVideoGrant) (videoURL, audioURL string, closeFn func(), err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", nil, err
	}
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	secret := hex.EncodeToString(raw[:])

	mux := http.NewServeMux()
	mux.HandleFunc("/"+secret+"/video", func(w http.ResponseWriter, r *http.Request) {
		feedCtx, cancel := grant.contextFor(r.Context())
		defer cancel()
		feedCtx = withStreamPlugin(feedCtx, grant.pluginID)
		s.proxyVideoDirect(feedCtx, w, r, grant, grant.videoURL, grant.contentType)
	})
	mux.HandleFunc("/"+secret+"/audio", func(w http.ResponseWriter, r *http.Request) {
		if grant.audioURL == "" {
			http.NotFound(w, r)
			return
		}
		feedCtx, cancel := grant.contextFor(r.Context())
		defer cancel()
		feedCtx = withStreamPlugin(feedCtx, grant.pluginID)
		s.proxyVideoDirect(feedCtx, w, r, grant, grant.audioURL, grant.audioContentType)
	})
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	stop := context.AfterFunc(ctx, func() {
		_ = srv.Close()
	})
	base := "http://" + ln.Addr().String() + "/" + secret
	return base + "/video", base + "/audio", func() {
		stop()
		_ = srv.Close()
		_ = ln.Close()
	}, nil
}

func parseStartOffsetSec(raw string) float64 {
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return v
}

// loopbackFFmpegEnv strips ambient proxy environment variables so ffmpeg
// always connects directly to the in-process 127.0.0.1 loopback feed even when
// the host sets HTTP_PROXY without listing 127.0.0.1 in NO_PROXY.
func loopbackFFmpegEnv() []string {
	raw := os.Environ()
	out := make([]string, 0, len(raw)+2)
	for _, kv := range raw {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY":
			continue
		}
		out = append(out, kv)
	}
	return append(out, "NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
}

// serveFFmpegSplitDASHRemux feeds both upstream video and audio streams to a
// zero-transcode (-c copy) ffmpeg remuxer through an ephemeral loopback HTTP
// proxy backed by s.httpClient (enforcing SSRF & plugin proxy controls, HTTP
// Range seeking for ?start=<sec>, and Windows/macOS/Linux portability).
func (s *MusicDiscoverService) serveFFmpegSplitDASHRemux(ctx context.Context, w http.ResponseWriter, r *http.Request, grant *musicVideoGrant) {
	muxer, outCT, extraArgs := splitDASHOutputContainer(grant.contentType, grant.audioContentType)
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", outCT)
		w.Header().Set("Accept-Ranges", "none")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		return
	}

	vFeed, aFeed, closeFeed, err := s.startInternalVideoFeed(ctx, grant)
	if err != nil {
		http.Error(w, "failed to prepare split DASH feed", http.StatusInternalServerError)
		return
	}
	defer closeFeed()

	startSec := parseStartOffsetSec(r.URL.Query().Get("start"))
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if startSec > 0 {
		ss := fmt.Sprintf("%.3f", startSec)
		args = append(args, "-ss", ss, "-i", vFeed, "-ss", ss, "-i", aFeed)
	} else {
		args = append(args, "-i", vFeed, "-i", aFeed)
	}
	args = append(args, "-map", "0:v:0", "-map", "1:a:0", "-c", "copy")
	args = append(args, extraArgs...)
	args = append(args, "-f", muxer, "pipe:1")

	cmd := exec.CommandContext(ctx, s.ffmpegBinary(), args...)
	cmd.Env = loopbackFFmpegEnv()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, "failed to prepare remux", http.StatusInternalServerError)
		return
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, "ffmpeg unavailable for split DASH remux", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", outCT)
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, stdout)
	_ = cmd.Wait()
}

// serveFFmpegAudioOnlyDemux feeds the upstream MV stream through an ephemeral
// loopback HTTP proxy backed by s.httpClient (enforcing SSRF & plugin proxy
// controls plus HTTP Range seeking so non-faststart MP4s with trailing moov
// atoms demux reliably) and strips video (-vn -c:a copy) for CarPlay / Android
// Auto audio-only fallback.
func (s *MusicDiscoverService) serveFFmpegAudioOnlyDemux(ctx context.Context, w http.ResponseWriter, r *http.Request, grant *musicVideoGrant) {
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "audio/mp4")
		w.Header().Set("Accept-Ranges", "none")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		return
	}
	vFeed, _, closeFeed, err := s.startInternalVideoFeed(ctx, grant)
	if err != nil {
		http.Error(w, "failed to prepare audio demux feed", http.StatusInternalServerError)
		return
	}
	defer closeFeed()

	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error",
		"-i", vFeed,
		"-vn",
		"-c:a", "copy",
		"-movflags", "frag_keyframe+empty_moov+delay_moov",
		"-f", "mp4",
		"pipe:1",
	}
	cmd := exec.CommandContext(ctx, s.ffmpegBinary(), args...)
	cmd.Env = loopbackFFmpegEnv()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, "failed to prepare audio demux", http.StatusInternalServerError)
		return
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, "ffmpeg unavailable for audio demux", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "audio/mp4")
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, stdout)
	_ = cmd.Wait()
}

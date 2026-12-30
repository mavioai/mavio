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
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/auth"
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
	lang := strings.TrimSpace(req.GetLanguage())
	limit := req.GetLimit()
	if limit <= 0 {
		limit = 24
	}
	query := strings.TrimSpace(strings.Join(nonEmptyStrings(req.GetTitle(), req.GetArtist()), " "))

	var out []*musicv1.OnlineMusicVideo
	seenLocal := map[string]bool{}

	// 1. Include authorized local/cloud KindMusicVideo items first when not
	// restricted to an external streaming plugin.
	if (filterPlugin == "" || filterPlugin == core.LocalMusicVideoPluginID) && s.matcher != nil {
		localMVs := s.matcher.ListLocalMusicVideos(ctx, &p.User, req.GetArtist(), req.GetTitle(), int(limit))
		for _, it := range localMVs {
			seenLocal[it.ID.String()] = true
			out = append(out, s.localMVToOnlineProto(it))
		}
	}

	// 2. Query MV-capable streaming platforms in parallel.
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
				ArtistId:   proto.String(strings.TrimSpace(req.GetArtistId())),
				TrackId:    proto.String(strings.TrimSpace(req.GetTrackId())),
				BrowseKind: proto.String(strings.TrimSpace(req.GetBrowseKind())),
				Query:      proto.String(query),
				Offset:     proto.Int32(req.GetOffset()),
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
	return musicv1.ListOnlineMusicVideosResponse_builder{
		Videos:  out,
		HasMore: proto.Bool(hasMore),
	}.Build(), nil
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

	// If no explicit mv_id was provided, search MV-capable plugins by title+artist.
	if effMvID == "" && title != "" {
		listResp, lerr := s.ListOnlineMusicVideos(ctx, musicv1.ListOnlineMusicVideosRequest_builder{
			PluginId: proto.String(effPlugin),
			Title:    proto.String(title),
			Artist:   proto.String(artist),
			Limit:    proto.Int32(5),
		}.Build())
		if lerr == nil && len(listResp.GetVideos()) > 0 {
			first := listResp.GetVideos()[0]
			if first.GetLocalItemId() != "" {
				return musicv1.ResolveOnlineMusicVideoResponse_builder{
					LocalItemId: proto.String(first.GetLocalItemId()),
					StreamKind:  proto.String("local"),
					DurationMs:  proto.Int64(first.GetDurationMs()),
					SourceName:  proto.String("Local"),
				}.Build(), nil
			}
			effPlugin = first.GetPluginId()
			effMvID = first.GetMvId()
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
	if primaryURL == "" {
		return nil, connect.NewError(connect.CodeUnavailable, "empty music video stream URL")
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
		} else if strings.TrimSpace(streamResp.GetAudioUrl()) != "" {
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
		strings.TrimSpace(streamResp.GetAudioUrl()),
		streamResp.GetContentType(),
		streamResp.GetAudioContentType(),
		headers,
	)

	var streamPath, audioPath, kindStr string
	switch kind {
	case pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS:
		streamPath = MusicVideoPrefix + grant.token + "/index.m3u8"
		kindStr = "hls"
	case pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE:
		// Primary stream_path serves an on-demand ffmpeg -c copy muxed fMP4 for
		// browser <video>; native clients may also consume /video + /audio directly.
		streamPath = MusicVideoPrefix + grant.token
		audioPath = MusicVideoPrefix + grant.token + "/audio"
		kindStr = "dash_separate"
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
		ContentType:     proto.String(streamResp.GetContentType()),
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
			}.Build()); serr == nil && strings.TrimSpace(sresp.GetUrl()) != "" {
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
					strings.TrimSpace(sresp.GetAudioUrl()),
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
		case rest == "hls":
			rawU := r.URL.Query().Get("u")
			sig := r.URL.Query().Get("sig")
			decoded, derr := base64.RawURLEncoding.DecodeString(rawU)
			if derr != nil || len(decoded) == 0 || !grant.verifyHLSURL(string(decoded), sig) {
				http.Error(w, "invalid HLS segment signature", http.StatusForbidden)
				return
			}
			target := string(decoded)
			if strings.Contains(strings.ToLower(target), ".m3u8") {
				s.serveRewrittenHLS(reqCtx, w, r, grant, target)
			} else {
				s.proxyVideoDirect(reqCtx, w, r, grant, target, "")
			}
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

func (s *MusicDiscoverService) buildUpstreamVideoRequest(ctx context.Context, method, targetURL string, grant *musicVideoGrant, rangeHdr string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", musicDefaultProxyUA)
	for k, v := range grant.headers {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	for k, v := range s.headersForVideoURL(ctx, targetURL) {
		if req.Header.Get(k) == "" {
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
			// Rewrite URI="..." attributes inside #EXT-X-MEDIA, #EXT-X-MAP, #EXT-X-KEY, etc.
			if idx := strings.Index(line, `URI="`); idx >= 0 {
				start := idx + len(`URI="`)
				if end := strings.Index(line[start:], `"`); end >= 0 {
					orig := line[start : start+end]
					line = line[:start] + rewriteURI(orig) + line[start+end:]
				}
			}
			out.WriteString(line)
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

func (s *MusicDiscoverService) ffmpegInputHeaders(ctx context.Context, grant *musicVideoGrant, targetURL string) string {
	hdrs := maps.Clone(grant.headers)
	if hdrs == nil {
		hdrs = map[string]string{}
	}
	if hdrs["User-Agent"] == "" {
		hdrs["User-Agent"] = musicDefaultProxyUA
	}
	for k, v := range s.headersForVideoURL(ctx, targetURL) {
		if hdrs[k] == "" {
			hdrs[k] = v
		}
	}
	var b strings.Builder
	for k, v := range hdrs {
		if strings.ContainsAny(k+v, "\r\n") {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\r\n", k, v)
	}
	return b.String()
}

// serveFFmpegSplitDASHRemux streams an on-demand zero-transcode (-c copy)
// fragmented MP4 remux of YouTube 1080p/4K split video+audio streams directly
// to the HTTP response with immediate cancellation on client disconnect.
func (s *MusicDiscoverService) serveFFmpegSplitDASHRemux(ctx context.Context, w http.ResponseWriter, r *http.Request, grant *musicVideoGrant) {
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		return
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if vh := s.ffmpegInputHeaders(ctx, grant, grant.videoURL); vh != "" {
		args = append(args, "-headers", vh)
	}
	args = append(args, "-i", grant.videoURL)
	if ah := s.ffmpegInputHeaders(ctx, grant, grant.audioURL); ah != "" {
		args = append(args, "-headers", ah)
	}
	args = append(args,
		"-i", grant.audioURL,
		"-map", "0:v:0",
		"-map", "1:a:0",
		"-c", "copy",
		"-movflags", "frag_keyframe+empty_moov+delay_moov",
		"-f", "mp4",
		"pipe:1",
	)
	cmd := exec.CommandContext(ctx, s.ffmpegBinary(), args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, "failed to prepare remux", http.StatusInternalServerError)
		return
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, "ffmpeg unavailable for split DASH remux", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, stdout)
	_ = cmd.Wait()
}

// serveFFmpegAudioOnlyDemux strips the video track (-vn -c:a copy) on the fly
// for CarPlay / Android Auto audio-only playback of standalone QQ/NetEase MVs.
func (s *MusicDiscoverService) serveFFmpegAudioOnlyDemux(ctx context.Context, w http.ResponseWriter, r *http.Request, grant *musicVideoGrant) {
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "audio/mp4")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		return
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if vh := s.ffmpegInputHeaders(ctx, grant, grant.videoURL); vh != "" {
		args = append(args, "-headers", vh)
	}
	args = append(args,
		"-i", grant.videoURL,
		"-vn",
		"-c:a", "copy",
		"-movflags", "frag_keyframe+empty_moov+delay_moov",
		"-f", "mp4",
		"pipe:1",
	)
	cmd := exec.CommandContext(ctx, s.ffmpegBinary(), args...)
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
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, stdout)
	_ = cmd.Wait()
}

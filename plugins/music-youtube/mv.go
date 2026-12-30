package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func ytTrackToMusicVideo(tr *pluginv1.MusicTrack) *pluginv1.MusicVideoRef {
	if tr == nil || tr.GetId() == "" {
		return nil
	}
	thumb := tr.GetCoverUrl()
	// Prefer 16:9 thumbnail for video cards when the cover is a square lh3/ytimg thumbnail.
	if thumb == "" || strings.Contains(thumb, "=w544-h544") {
		thumb = "https://i.ytimg.com/vi/" + tr.GetId() + "/hqdefault.jpg"
	}
	kind := "mv"
	low := strings.ToLower(tr.GetTitle())
	switch {
	case strings.Contains(low, "concert") || strings.Contains(low, "tour") || strings.Contains(low, "演唱会"):
		kind = "concert"
	case strings.Contains(low, "lyric") || strings.Contains(low, "歌词"):
		kind = "lyric"
	case strings.Contains(low, "live") || strings.Contains(low, "现场") || strings.Contains(low, "stage"):
		kind = "live"
	}
	return pluginv1.MusicVideoRef_builder{
		Id:         proto.String(tr.GetId()),
		Title:      proto.String(tr.GetTitle()),
		Artists:    tr.GetArtists(),
		DurationMs: proto.Int64(tr.GetDurationMs()),
		CoverUrl:   proto.String(thumb),
		Kind:       proto.String(kind),
	}.Build()
}

func (p *plugin) GetMusicVideos(ctx context.Context, req *pluginv1.GetMusicVideosRequest) (*pluginv1.GetMusicVideosResponse, error) {
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 40 {
		limit = 20
	}
	lang := req.GetLanguage()

	if aid := strings.TrimSpace(req.GetArtistId()); aid != "" {
		ar, err := p.GetMusicArtist(ctx, pluginv1.GetMusicArtistRequest_builder{
			ArtistId: proto.String(aid),
			Language: proto.String(lang),
		}.Build())
		if err != nil {
			return &pluginv1.GetMusicVideosResponse{}, nil
		}
		vids := ar.GetVideos()
		if len(vids) == 0 && ar.GetArtist().GetName() != "" {
			if tracks, _, serr := p.ytSearchKind(ctx, ar.GetArtist().GetName()+" official music video", "videos", limit, lang); serr == nil {
				for _, tr := range tracks {
					if v := ytTrackToMusicVideo(tr); v != nil {
						vids = append(vids, v)
					}
				}
			}
		}
		if len(vids) > limit {
			vids = vids[:limit]
		}
		return pluginv1.GetMusicVideosResponse_builder{Videos: vids}.Build(), nil
	}

	if q := strings.TrimSpace(req.GetQuery()); q != "" {
		tracks, _, err := p.ytSearchKind(ctx, q, "videos", limit, lang)
		if err != nil {
			return &pluginv1.GetMusicVideosResponse{}, nil
		}
		out := make([]*pluginv1.MusicVideoRef, 0, len(tracks))
		for _, tr := range tracks {
			if v := ytTrackToMusicVideo(tr); v != nil {
				out = append(out, v)
			}
		}
		return pluginv1.GetMusicVideosResponse_builder{Videos: out}.Build(), nil
	}

	kind := strings.ToLower(strings.TrimSpace(req.GetBrowseKind()))
	seen := make(map[string]struct{}, limit)
	var out []*pluginv1.MusicVideoRef
	addVideo := func(v *pluginv1.MusicVideoRef, overrideKind string) {
		if v == nil || v.GetId() == "" {
			return
		}
		if _, dup := seen[v.GetId()]; dup {
			return
		}
		if overrideKind != "" {
			v.SetKind(overrideKind)
		}
		seen[v.GetId()] = struct{}{}
		out = append(out, v)
	}
	collectBrowseVideos := func(browseID string) {
		bctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		ans, err := p.callInnertube(bctx, "browse", map[string]any{"browseId": browseID}, ytClientWebRemix(lang))
		if err != nil {
			return
		}
		for _, sec := range p.ytSectionsOf(bctx, ans) {
			low := strings.ToLower(sec.GetTitle())
			isVideoShelf := strings.Contains(low, "video") || strings.Contains(low, "视频") || strings.Contains(low, "mv")
			for _, tr := range sec.GetTracks() {
				if !isVideoShelf && !tr.GetIsVideo() {
					continue
				}
				addVideo(ytTrackToMusicVideo(tr), "")
			}
		}
	}

	switch kind {
	case "charts":
		collectBrowseVideos("FEmusic_charts")
		if len(out) == 0 {
			if tracks, _, err := p.ytSearchKind(ctx, "top official music video", "videos", limit, lang); err == nil {
				for _, tr := range tracks {
					addVideo(ytTrackToMusicVideo(tr), "")
				}
			}
		}

	case "new":
		collectBrowseVideos("FEmusic_new_releases")
		if len(out) < 6 {
			if tracks, _, err := p.ytSearchKind(ctx, "new official music video", "videos", limit, lang); err == nil {
				for _, tr := range tracks {
					addVideo(ytTrackToMusicVideo(tr), "")
				}
			}
		}

	case "live":
		if tracks, _, err := p.ytSearchKind(ctx, "official live performance concert", "videos", limit, lang); err == nil {
			for _, tr := range tracks {
				addVideo(ytTrackToMusicVideo(tr), "live")
			}
		}

	default: // "featured" or ""
		collectBrowseVideos("FEmusic_home")
		if len(out) < 6 {
			collectBrowseVideos("FEmusic_explore")
		}
		if len(out) < 6 {
			if tracks, _, err := p.ytSearchKind(ctx, "official music video", "videos", limit, lang); err == nil {
				for _, tr := range tracks {
					addVideo(ytTrackToMusicVideo(tr), "")
				}
			}
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return pluginv1.GetMusicVideosResponse_builder{Videos: out}.Build(), nil
}

func ytVideoLabel(h int32) string {
	switch {
	case h >= 2160:
		return "4K"
	case h >= 1440:
		return "1440p"
	case h > 0:
		return fmt.Sprintf("%dp", h)
	default:
		return "HD"
	}
}

func ytBuildQualities(heights []int32) []*pluginv1.MusicVideoQualityOption {
	if len(heights) == 0 {
		return nil
	}
	sorted := slices.Clone(heights)
	slices.SortFunc(sorted, func(a, b int32) int {
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	})
	var out []*pluginv1.MusicVideoQualityOption
	seen := map[int32]bool{}
	for _, h := range sorted {
		if h <= 0 || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, pluginv1.MusicVideoQualityOption_builder{
			Height: proto.Int32(h),
			Label:  proto.String(ytVideoLabel(h)),
		}.Build())
	}
	return out
}

func (p *plugin) resolveYtDlpVideoContainer(ctx context.Context, videoID string, maxHeight int32, forceRefresh bool) (*pluginv1.GetMusicVideoStreamResponse, error) {
	base := p.ytdlpURL(ctx)
	if base == "" {
		return nil, fmt.Errorf("optional yt-dlp container is not enabled")
	}
	cred := p.resolvedCred(ctx)
	payload := map[string]any{
		"video_id":   videoID,
		"mode":       "video",
		"max_height": maxHeight,
	}
	if cred.CookiesTxt != "" {
		payload["cookies_txt"] = cred.CookiesTxt
	}
	binding, _ := p.getVisitorData(ctx)
	if binding == "" {
		binding = videoID
	}
	if pot := p.resolvePOToken(ctx, binding, forceRefresh); pot != "" {
		payload["po_token"] = pot
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, base+"/resolve", bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.localHTTP().Do(req)
	if err != nil {
		return nil, fmt.Errorf("yt-dlp video request: %w", err)
	}
	defer resp.Body.Close()

	var out struct {
		StreamKind       string            `json:"stream_kind"`
		URL              string            `json:"url"`
		AudioURL         string            `json:"audio_url"`
		ContentType      string            `json:"content_type"`
		AudioContentType string            `json:"audio_content_type"`
		VideoCodec       string            `json:"video_codec"`
		AudioCodec       string            `json:"audio_codec"`
		Height           int32             `json:"height"`
		DurationMs       int64             `json:"duration_ms"`
		Headers          map[string]string `json:"headers"`
		Qualities        []int32           `json:"qualities"`
		Error            string            `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("yt-dlp video decode (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(out.URL) == "" {
		msg := strings.TrimSpace(out.Error)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("yt-dlp video: %s", msg)
	}
	kind := pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE
	switch strings.ToLower(strings.TrimSpace(out.StreamKind)) {
	case "dash_separate":
		kind = pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE
	case "hls":
		kind = pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS
	}
	hdrs := make(map[string]string, len(out.Headers)+1)
	for k, v := range out.Headers {
		if k != "" && v != "" {
			hdrs[k] = v
		}
	}
	if hdrs["User-Agent"] == "" {
		hdrs["User-Agent"] = ytWebUA
	}
	return pluginv1.GetMusicVideoStreamResponse_builder{
		StreamKind:       kind.Enum(),
		Url:              proto.String(strings.TrimSpace(out.URL)),
		AudioUrl:         proto.String(strings.TrimSpace(out.AudioURL)),
		ContentType:      proto.String(out.ContentType),
		AudioContentType: proto.String(out.AudioContentType),
		VideoCodec:       proto.String(out.VideoCodec),
		AudioCodec:       proto.String(out.AudioCodec),
		Height:           proto.Int32(out.Height),
		ResolutionLabel:  proto.String(ytVideoLabel(out.Height)),
		DurationMs:       proto.Int64(out.DurationMs),
		Headers:          hdrs,
		Qualities:        ytBuildQualities(out.Qualities),
	}.Build(), nil
}

func pickInnertubeVideoStream(playerResp map[string]any, maxHeight int32, poToken, ua string) *pluginv1.GetMusicVideoStreamResponse {
	sd := ytAsMap(playerResp["streamingData"])
	if sd == nil {
		return nil
	}
	var durMs int64
	if vd := ytAsMap(playerResp["videoDetails"]); vd != nil {
		if secStr := ytAsStr(vd["lengthSeconds"]); secStr != "" {
			var sec int64
			if _, err := fmt.Sscanf(secStr, "%d", &sec); err == nil && sec > 0 {
				durMs = sec * 1000
			}
		}
	}

	// Collect all distinct available video heights from adaptiveFormats + formats.
	var heights []int32
	for _, rawF := range ytAsSlice(sd["adaptiveFormats"]) {
		f := ytAsMap(rawF)
		if f == nil || !strings.HasPrefix(ytAsStr(f["mimeType"]), "video/") {
			continue
		}
		if h, _ := f["height"].(float64); h >= 240 {
			heights = append(heights, int32(h))
		}
	}
	for _, rawF := range ytAsSlice(sd["formats"]) {
		f := ytAsMap(rawF)
		if f == nil {
			continue
		}
		if h, _ := f["height"].(float64); h >= 240 {
			heights = append(heights, int32(h))
		}
	}
	qualities := ytBuildQualities(heights)

	// 1. Prefer HLS manifest when returned by IOS/VISIONOS clients: natively muxed
	// and supports adaptive bitrate up to 1080p/4K without needing ffmpeg remux.
	if hls := strings.TrimSpace(ytAsStr(sd["hlsManifestUrl"])); hls != "" {
		topH := maxHeight
		if len(qualities) > 0 && qualities[0].GetHeight() < topH {
			topH = qualities[0].GetHeight()
		}
		return pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind:      pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS.Enum(),
			Url:             proto.String(hls),
			ContentType:     proto.String("application/vnd.apple.mpegurl"),
			Height:          proto.Int32(topH),
			ResolutionLabel: proto.String(ytVideoLabel(topH)),
			DurationMs:      proto.Int64(durMs),
			Headers:         map[string]string{"User-Agent": ua},
			Qualities:       qualities,
		}.Build()
	}

	// 2. Adaptive split video + audio (DASH_SEPARATE) up to maxHeight (1080p/4K).
	bestAudioURL, bestAudioFmt, _ := pickBestAudioFormat(playerResp)
	if bestAudioURL != "" {
		type vCand struct {
			url    string
			ct     string
			codec  string
			height int32
			isMP4  bool
			br     int32
		}
		var best *vCand
		for _, rawF := range ytAsSlice(sd["adaptiveFormats"]) {
			f := ytAsMap(rawF)
			if f == nil {
				continue
			}
			mime := ytAsStr(f["mimeType"])
			u := ytAsStr(f["url"])
			if !strings.HasPrefix(mime, "video/") || u == "" {
				continue
			}
			hF, _ := f["height"].(float64)
			h := int32(hF)
			if h <= 0 || h > maxHeight {
				continue
			}
			brF, _ := f["bitrate"].(float64)
			br := int32(brF / 1000)
			isMP4 := strings.Contains(mime, "mp4")
			ct := "video/webm"
			if isMP4 {
				ct = "video/mp4"
			}
			c := vCand{url: u, ct: ct, codec: mime, height: h, isMP4: isMP4, br: br}
			if best == nil ||
				c.height > best.height ||
				(c.height == best.height && c.isMP4 && !best.isMP4) ||
				(c.height == best.height && c.isMP4 == best.isMP4 && c.br > best.br) {
				best = &c
			}
		}
		if best != nil {
			act := "audio/webm"
			if bestAudioFmt == "m4a" {
				act = "audio/mp4"
			}
			return pluginv1.GetMusicVideoStreamResponse_builder{
				StreamKind:       pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE.Enum(),
				Url:              proto.String(appendPOTParam(best.url, poToken)),
				AudioUrl:         proto.String(appendPOTParam(bestAudioURL, poToken)),
				ContentType:      proto.String(best.ct),
				AudioContentType: proto.String(act),
				VideoCodec:       proto.String(best.codec),
				Height:           proto.Int32(best.height),
				ResolutionLabel:  proto.String(ytVideoLabel(best.height)),
				DurationMs:       proto.Int64(durMs),
				Headers:          map[string]string{"User-Agent": ua},
				Qualities:        qualities,
			}.Build()
		}
	}

	// 3. Fallback: muxed progressive formats (typically 360p/720p MP4).
	var progURL, progCT string
	var progH int32
	for _, rawF := range ytAsSlice(sd["formats"]) {
		f := ytAsMap(rawF)
		if f == nil {
			continue
		}
		u := ytAsStr(f["url"])
		mime := ytAsStr(f["mimeType"])
		if u == "" || !strings.HasPrefix(mime, "video/") {
			continue
		}
		hF, _ := f["height"].(float64)
		h := int32(hF)
		if h <= maxHeight && h >= progH {
			progH = h
			progURL = u
			if strings.Contains(mime, "webm") {
				progCT = "video/webm"
			} else {
				progCT = "video/mp4"
			}
		}
	}
	if progURL != "" {
		return pluginv1.GetMusicVideoStreamResponse_builder{
			StreamKind:      pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE.Enum(),
			Url:             proto.String(appendPOTParam(progURL, poToken)),
			ContentType:     proto.String(progCT),
			Height:          proto.Int32(progH),
			ResolutionLabel: proto.String(ytVideoLabel(progH)),
			DurationMs:      proto.Int64(durMs),
			Headers:         map[string]string{"User-Agent": ua},
			Qualities:       qualities,
		}.Build()
	}
	return nil
}

func (p *plugin) GetMusicVideoStream(ctx context.Context, req *pluginv1.GetMusicVideoStreamRequest) (*pluginv1.GetMusicVideoStreamResponse, error) {
	vid := strings.TrimSpace(req.GetMvId())
	if vid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing mv_id")
	}
	maxH := req.GetMaxHeight()
	if maxH <= 0 {
		maxH = 1080
	}
	forceRefresh := false
	if ci, ok := connect.CallInfoForServerContext(ctx); ok {
		forceRefresh = strings.TrimSpace(ci.RequestHeader().Get("X-Mavio-Refresh-Stream")) == "1"
	}

	hasContainer := p.ytdlpURL(ctx) != ""
	// If direct InnerTube recently hit IP bot checks and the yt-dlp container is
	// enabled, route straight to yt-dlp for fast 1080p/4K split-DASH resolution.
	p.mu.RLock()
	skipDirect := time.Now().Before(p.directBotGatedUntil)
	p.mu.RUnlock()
	if hasContainer && skipDirect && !forceRefresh {
		if res, err := p.resolveYtDlpVideoContainer(ctx, vid, maxH, false); err == nil && res != nil {
			return res, nil
		}
	}

	// Tier 1: Pure-Go zero-dependency InnerTube (IOS HLS / VISIONOS / ANDROID_VR / TVHTML5).
	vd, _ := p.getVisitorData(ctx)
	binding := vd
	if binding == "" {
		binding = vid
	}
	poToken := p.resolvePOToken(ctx, binding, forceRefresh)
	cred := p.resolvedCred(ctx)

	type attempt struct {
		name string
		prof ytClientProfile
		ua   string
	}
	var attempts []attempt
	if cred.AccessToken != "" {
		attempts = append(attempts,
			attempt{name: "tvhtml5-oauth", prof: ytClientTVHTML5(vd), ua: ytTVUA},
			attempt{name: "android-vr-oauth", prof: ytClientAndroidVR(vd, false), ua: ytAndroidVRUA},
		)
	} else if cred.CookiesTxt != "" {
		attempts = append(attempts, attempt{name: "tvhtml5-cookie", prof: ytClientTVHTML5(vd), ua: ytTVUA})
	}
	// IOS returns HLS manifest (hlsManifestUrl) with adaptive video+audio!
	attempts = append(attempts,
		attempt{name: "ios", prof: ytClientIOS(vd), ua: ytIOSUA},
		attempt{name: "visionos", prof: ytClientVisionOS(vd, true), ua: ytVisionUA},
		attempt{name: "android-vr", prof: ytClientAndroidVR(vd, true), ua: ytAndroidVRUA},
	)

	var lastErr error
	for _, a := range attempts {
		body := map[string]any{
			"videoId":        vid,
			"contentCheckOk": true,
			"racyCheckOk":    true,
		}
		if poToken != "" {
			body["serviceIntegrityDimensions"] = map[string]any{"poToken": poToken}
		}
		actx, acancel := context.WithTimeout(ctx, 5*time.Second)
		r, err := p.callInnertube(actx, "player", body, a.prof)
		acancel()
		if err != nil {
			lastErr = err
			continue
		}
		status := ytAsMap(r["playabilityStatus"])
		st := ytAsStr(status["status"])
		if st != "OK" {
			reason := ytAsStr(status["reason"])
			if isDefinitiveUnavailable(st, reason) {
				return nil, connect.NewError(connect.CodeNotFound, reason)
			}
			lastErr = fmt.Errorf("youtube video %s: %s (%s)", a.name, st, reason)
			continue
		}
		if res := pickInnertubeVideoStream(r, maxH, poToken, a.ua); res != nil {
			return res, nil
		}
	}

	// Tier 2: Optional yt-dlp container fallback (also unlocks 1080p/4K split-DASH when direct clients are bot-gated).
	if hasContainer {
		if res, err := p.resolveYtDlpVideoContainer(ctx, vid, maxH, forceRefresh); err == nil && res != nil {
			return res, nil
		} else if err != nil {
			log.Printf("music-youtube yt-dlp video fallback failed video=%s err=%v", vid, err)
			lastErr = err
		}
	}
	if lastErr != nil {
		return nil, connect.Errorf(connect.CodeNotFound, "no playable video stream for %s: %v", vid, lastErr)
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no playable video stream for %s", vid)
}

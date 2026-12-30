package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

type qqMVItem struct {
	VID        string `json:"vid"`
	VIdAlt     string `json:"v_id"`
	Title      string `json:"title"`
	Name       string `json:"name"`
	MVName     string `json:"mv_name"`
	PicURL     string `json:"picurl"`
	CoverPic   string `json:"cover_pic"`
	Pic        string `json:"pic"`
	Duration   int64  `json:"duration"`
	PlayCount  int64  `json:"playcnt"`
	PlayCount2 int64  `json:"listenCount"`
	PubDate    int64  `json:"pubdate"`
	DateStr    string `json:"date"`
	SingerName string `json:"singer_name"`
	SingerMID  string `json:"singer_mid"`
	Singers    []struct {
		ID   int64  `json:"id"`
		MID  string `json:"mid"`
		Name string `json:"name"`
	} `json:"singers"`
	SingerList []struct {
		ID   int64  `json:"id"`
		MID  string `json:"mid"`
		Name string `json:"name"`
	} `json:"singer_list"`
}

func qqToMusicVideo(m qqMVItem) *pluginv1.MusicVideoRef {
	vid := strings.TrimSpace(m.VID)
	if vid == "" {
		vid = strings.TrimSpace(m.VIdAlt)
	}
	if vid == "" {
		return nil
	}
	title := strings.TrimSpace(m.Title)
	if title == "" {
		title = strings.TrimSpace(m.Name)
	}
	if title == "" {
		title = strings.TrimSpace(m.MVName)
	}
	thumb := qqHTTPS(m.PicURL)
	if thumb == "" {
		thumb = qqHTTPS(m.CoverPic)
	}
	if thumb == "" {
		thumb = qqHTTPS(m.Pic)
	}
	if thumb == "" {
		thumb = "https://y.gtimg.cn/music/photo_new/T015R640x360M101" + vid + ".jpg"
	}
	var artists []*pluginv1.MusicArtistRef
	for _, s := range m.Singers {
		if s.Name != "" {
			artists = append(artists, pluginv1.MusicArtistRef_builder{
				Id:   proto.String(s.MID),
				Name: proto.String(s.Name),
			}.Build())
		}
	}
	if len(artists) == 0 {
		for _, s := range m.SingerList {
			if s.Name != "" {
				artists = append(artists, pluginv1.MusicArtistRef_builder{
					Id:   proto.String(s.MID),
					Name: proto.String(s.Name),
				}.Build())
			}
		}
	}
	if len(artists) == 0 && strings.TrimSpace(m.SingerName) != "" {
		artists = append(artists, pluginv1.MusicArtistRef_builder{
			Id:   proto.String(m.SingerMID),
			Name: proto.String(strings.TrimSpace(m.SingerName)),
		}.Build())
	}
	playCount := m.PlayCount
	if playCount == 0 {
		playCount = m.PlayCount2
	}
	durMs := m.Duration * 1000
	if m.Duration > 100_000 {
		// Already in milliseconds.
		durMs = m.Duration
	}
	return pluginv1.MusicVideoRef_builder{
		Id:         proto.String(vid),
		Title:      proto.String(title),
		Artists:    artists,
		DurationMs: proto.Int64(durMs),
		CoverUrl:   proto.String(thumb),
		PlayCount:  proto.Int64(playCount),
		Kind:       proto.String("mv"),
	}.Build()
}

func (p *plugin) fetchArtistMVs(ctx context.Context, singerMID string, limit, offset int) []*pluginv1.MusicVideoRef {
	if singerMID == "" {
		return nil
	}
	if limit <= 0 {
		limit = 16
	}
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"mvs": map[string]any{
			"module": "music.web_singer_info_svr",
			"method": "get_singer_mv",
			"param": map[string]any{
				"singermid": singerMID,
				"order":     "listen",
				"begin":     offset,
				"num":       limit,
			},
		},
	})
	if err != nil {
		return nil
	}
	var payload struct {
		MVs struct {
			Data struct {
				List []qqMVItem `json:"list"`
			} `json:"data"`
		} `json:"mvs"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	out := make([]*pluginv1.MusicVideoRef, 0, len(payload.MVs.Data.List))
	for _, m := range payload.MVs.Data.List {
		if v := qqToMusicVideo(m); v != nil {
			out = append(out, v)
		}
	}
	return out
}

func (p *plugin) GetMusicVideos(ctx context.Context, req *pluginv1.GetMusicVideosRequest) (*pluginv1.GetMusicVideosResponse, error) {
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 40 {
		limit = 20
	}
	offset := max(int(req.GetOffset()), 0)

	if aid := strings.TrimSpace(req.GetArtistId()); aid != "" {
		vids := p.fetchArtistMVs(ctx, aid, limit, offset)
		return pluginv1.GetMusicVideosResponse_builder{
			Videos:  vids,
			HasMore: proto.Bool(len(vids) >= limit),
		}.Build(), nil
	}

	if q := strings.TrimSpace(req.GetQuery()); q != "" {
		res, err := p.SearchMusicPlatform(ctx, pluginv1.SearchMusicPlatformRequest_builder{
			Query:    proto.String(q),
			Kind:     proto.String("videos"),
			Limit:    proto.Int32(int32(limit)),
			Offset:   proto.Int32(int32(offset)),
			Language: proto.String(req.GetLanguage()),
		}.Build())
		if err != nil {
			return &pluginv1.GetMusicVideosResponse{}, nil
		}
		return pluginv1.GetMusicVideosResponse_builder{
			Videos:  res.GetVideos(),
			HasMore: proto.Bool(len(res.GetVideos()) >= limit),
		}.Build(), nil
	}

	kind := strings.ToLower(strings.TrimSpace(req.GetBrowseKind()))

	// Charts: use QQ Music's dedicated MV rank list (video.VideoRankServer).
	if kind == "charts" {
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"mv_rank": map[string]any{
				"module": "video.VideoRankServer",
				"method": "get_video_rank_list",
				"param": map[string]any{
					"area_type": 0,
					"rank_type": 0,
					"sin":       offset,
					"size":      limit,
					"required":  []string{"vid", "name", "singers", "cover_pic", "pubdate", "playcnt", "duration"},
				},
			},
		})
		if err == nil {
			var rankPayload struct {
				MVRank struct {
					Data struct {
						RankList []struct {
							RankData struct {
								WeekPlay int64 `json:"week_play"`
							} `json:"rank_data"`
							VideoInfo qqMVItem `json:"video_info"`
						} `json:"rank_list"`
					} `json:"data"`
				} `json:"mv_rank"`
			}
			if json.Unmarshal(raw, &rankPayload) == nil && len(rankPayload.MVRank.Data.RankList) > 0 {
				out := make([]*pluginv1.MusicVideoRef, 0, len(rankPayload.MVRank.Data.RankList))
				for _, entry := range rankPayload.MVRank.Data.RankList {
					item := entry.VideoInfo
					if item.PlayCount == 0 && entry.RankData.WeekPlay > 0 {
						item.PlayCount = entry.RankData.WeekPlay
					}
					if v := qqToMusicVideo(item); v != nil {
						out = append(out, v)
					}
				}
				if len(out) > 0 {
					return pluginv1.GetMusicVideosResponse_builder{
						Videos:  out,
						HasMore: proto.Bool(len(out) >= limit),
					}.Build(), nil
				}
			}
		}
	}

	// Featured / new / live (and charts fallback): query QQ Music MV library by version & order.
	versionID := 7 // Official MV
	order := 1     // Hot
	mvKind := ""
	switch kind {
	case "new":
		order = 0 // Newest
	case "live":
		versionID = 9 // Live performances
		mvKind = "live"
	}
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"mv_list": map[string]any{
			"module": "MvService.MvInfoProServer",
			"method": "GetAllocMvInfo",
			"param": map[string]any{
				"start":      offset,
				"size":       limit,
				"version_id": versionID,
				"area_id":    15,
				"order":      order,
			},
		},
	})
	if err != nil {
		return &pluginv1.GetMusicVideosResponse{}, nil
	}
	var payload struct {
		MVList struct {
			Data struct {
				List []qqMVItem `json:"list"`
			} `json:"data"`
		} `json:"mv_list"`
	}
	_ = json.Unmarshal(raw, &payload)
	out := make([]*pluginv1.MusicVideoRef, 0, len(payload.MVList.Data.List))
	for _, m := range payload.MVList.Data.List {
		if v := qqToMusicVideo(m); v != nil {
			if mvKind != "" {
				v.SetKind(mvKind)
			}
			out = append(out, v)
		}
	}
	return pluginv1.GetMusicVideosResponse_builder{
		Videos:  out,
		HasMore: proto.Bool(len(out) >= limit),
	}.Build(), nil
}

func qqMVFileTypeToHeight(fileType int) (int32, string) {
	switch fileType {
	case 50:
		return 2160, "4K"
	case 40:
		return 1080, "1080p"
	case 30:
		return 720, "720p"
	case 20:
		return 480, "480p"
	case 10:
		return 240, "240p"
	default:
		if fileType > 40 {
			return 1080, "1080p"
		}
		return 720, "720p"
	}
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
	cacheKey := fmt.Sprintf("%s:%s:%d", guest.AccountUserID(ctx), vid, maxH)
	if !forceRefresh {
		p.mu.RLock()
		cached, hit := p.mvStreamCache[cacheKey]
		p.mu.RUnlock()
		if hit && cached.resp != nil && time.Since(cached.at) < 10*time.Minute {
			return cached.resp, nil
		}
	}

	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"getMvUrl": map[string]any{
			"module": "gosrf.Stream.MvUrlProxy",
			"method": "GetMvUrls",
			"param": map[string]any{
				"vids":          []string{vid},
				"request_typet": 10001,
				"addrtype":      3,
				"format":        264,
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("qq music video url: %w", err)
	}

	type qqMVFile struct {
		FileType   int      `json:"filetype"`
		FreeFlow   []string `json:"freeflow_url"`
		HLS        []string `json:"hls"`
		FileFormat string   `json:"fileformat"`
	}
	var payload struct {
		GetMvUrl struct {
			Data map[string]struct {
				MP4 []qqMVFile `json:"mp4"`
				HLS []qqMVFile `json:"hls"`
			} `json:"data"`
		} `json:"getMvUrl"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("qq music video parse: %w", err)
	}

	entry, ok := payload.GetMvUrl.Data[vid]
	if !ok {
		for _, v := range payload.GetMvUrl.Data {
			entry = v
			ok = true
			break
		}
	}
	if !ok {
		return nil, connect.Errorf(connect.CodeNotFound, "no QQ Music video stream for %s", vid)
	}

	type cand struct {
		url      string
		height   int32
		label    string
		isHLS    bool
		mimeType string
	}
	var cands []cand
	for _, f := range entry.MP4 {
		u := ""
		for _, rawU := range f.FreeFlow {
			if s := qqHTTPS(rawU); s != "" {
				u = s
				break
			}
		}
		if u == "" {
			continue
		}
		h, lbl := qqMVFileTypeToHeight(f.FileType)
		cands = append(cands, cand{url: u, height: h, label: lbl, mimeType: "video/mp4"})
	}
	if len(cands) == 0 {
		for _, f := range entry.HLS {
			u := ""
			for _, rawU := range f.FreeFlow {
				if s := qqHTTPS(rawU); s != "" {
					u = s
					break
				}
			}
			if u == "" {
				continue
			}
			h, lbl := qqMVFileTypeToHeight(f.FileType)
			cands = append(cands, cand{url: u, height: h, label: lbl, isHLS: true, mimeType: "application/vnd.apple.mpegurl"})
		}
	}
	if len(cands) == 0 {
		return nil, connect.Errorf(connect.CodeNotFound, "no playable QQ Music video URL for %s", vid)
	}

	// Sort descending by height.
	slices.SortFunc(cands, func(a, b cand) int {
		if a.height != b.height {
			if a.height > b.height {
				return -1
			}
			return 1
		}
		return 0
	})

	chosen := cands[len(cands)-1]
	for _, c := range cands {
		if c.height <= maxH {
			chosen = c
			break
		}
	}

	seenH := map[int32]bool{}
	var qualities []*pluginv1.MusicVideoQualityOption
	for _, c := range cands {
		if seenH[c.height] {
			continue
		}
		seenH[c.height] = true
		qualities = append(qualities, pluginv1.MusicVideoQualityOption_builder{
			Height: proto.Int32(c.height),
			Label:  proto.String(c.label),
		}.Build())
	}

	kind := pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE
	if chosen.isHLS {
		kind = pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_HLS
	}
	outResp := pluginv1.GetMusicVideoStreamResponse_builder{
		StreamKind:      kind.Enum(),
		Url:             proto.String(chosen.url),
		ContentType:     proto.String(chosen.mimeType),
		Height:          proto.Int32(chosen.height),
		ResolutionLabel: proto.String(chosen.label),
		Headers: map[string]string{
			"Referer":    "https://y.qq.com/",
			"User-Agent": "Mozilla/5.0",
		},
		Qualities: qualities,
	}.Build()
	p.mu.Lock()
	if p.mvStreamCache == nil {
		p.mvStreamCache = make(map[string]qqCachedMVStream)
	}
	if len(p.mvStreamCache) >= 64 {
		clear(p.mvStreamCache)
	}
	p.mvStreamCache[cacheKey] = qqCachedMVStream{resp: outResp, at: time.Now()}
	p.mu.Unlock()
	return outResp, nil
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

type neteaseMV struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Cover      string `json:"cover"`
	PicURL     string `json:"picUrl"`
	ImgURL     string `json:"imgurl"`
	ImgURL16v9 string `json:"imgurl16v9"`
	Duration   int64  `json:"duration"`
	PlayCount  int64  `json:"playCount"`
	ArtistID   int64  `json:"artistId"`
	ArtistName string `json:"artistName"`
	Artists    []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"artists"`
}

func neteaseMVToProto(m neteaseMV) *pluginv1.MusicVideoRef {
	if m.ID <= 0 {
		return nil
	}
	thumb := neteaseHTTPS(m.ImgURL16v9)
	if thumb == "" {
		thumb = neteaseHTTPS(m.Cover)
	}
	if thumb == "" {
		thumb = neteaseHTTPS(m.PicURL)
	}
	if thumb == "" {
		thumb = neteaseHTTPS(m.ImgURL)
	}
	var artists []*pluginv1.MusicArtistRef
	for _, a := range m.Artists {
		if a.Name != "" {
			artists = append(artists, pluginv1.MusicArtistRef_builder{
				Id:   proto.String(strconv.FormatInt(a.ID, 10)),
				Name: proto.String(a.Name),
			}.Build())
		}
	}
	if len(artists) == 0 && strings.TrimSpace(m.ArtistName) != "" {
		artists = append(artists, pluginv1.MusicArtistRef_builder{
			Id:   proto.String(strconv.FormatInt(m.ArtistID, 10)),
			Name: proto.String(strings.TrimSpace(m.ArtistName)),
		}.Build())
	}
	return pluginv1.MusicVideoRef_builder{
		Id:         proto.String(strconv.FormatInt(m.ID, 10)),
		Title:      proto.String(m.Name),
		Artists:    artists,
		DurationMs: proto.Int64(m.Duration),
		CoverUrl:   proto.String(thumb),
		PlayCount:  proto.Int64(m.PlayCount),
		Kind:       proto.String("mv"),
	}.Build()
}

func (p *plugin) fetchArtistMVs(ctx context.Context, artistID string, limit, offset int) []*pluginv1.MusicVideoRef {
	if artistID == "" {
		return nil
	}
	if limit <= 0 {
		limit = 16
	}
	raw, err := p.doGet(ctx, fmt.Sprintf("/api/artist/mvs?id=%s&limit=%d&offset=%d&total=true", url.QueryEscape(artistID), limit, offset))
	if err != nil {
		return nil
	}
	var payload struct {
		MVs []neteaseMV `json:"mvs"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	out := make([]*pluginv1.MusicVideoRef, 0, len(payload.MVs))
	for _, m := range payload.MVs {
		if v := neteaseMVToProto(m); v != nil {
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
			HasMore: proto.Bool(res.GetHasMore()),
		}.Build(), nil
	}

	kind := strings.ToLower(strings.TrimSpace(req.GetBrowseKind()))

	switch kind {
	case "", "featured":
		seen := make(map[string]struct{}, limit)
		var out []*pluginv1.MusicVideoRef
		if offset == 0 {
			if raw, err := p.doGetFast(ctx, "/api/personalized/mv"); err == nil {
				var payload struct {
					Result []neteaseMV `json:"result"`
				}
				if json.Unmarshal(raw, &payload) == nil {
					for _, m := range payload.Result {
						if v := neteaseMVToProto(m); v != nil {
							if _, dup := seen[v.GetId()]; !dup {
								seen[v.GetId()] = struct{}{}
								out = append(out, v)
							}
						}
					}
				}
			}
		}
		if len(out) < limit {
			if raw, err := p.doGetFast(ctx, fmt.Sprintf("/api/mv/exclusive/rcmd?limit=%d&offset=%d", limit, offset)); err == nil {
				var payload struct {
					Data []neteaseMV `json:"data"`
				}
				if json.Unmarshal(raw, &payload) == nil {
					for _, m := range payload.Data {
						if v := neteaseMVToProto(m); v != nil {
							if _, dup := seen[v.GetId()]; !dup {
								seen[v.GetId()] = struct{}{}
								out = append(out, v)
								if len(out) >= limit {
									break
								}
							}
						}
					}
				}
			}
		}
		if len(out) > 0 {
			return pluginv1.GetMusicVideosResponse_builder{
				Videos:  out,
				HasMore: proto.Bool(len(out) >= limit),
			}.Build(), nil
		}

	case "charts":
		if raw, err := p.doGetFast(ctx, fmt.Sprintf("/api/mv/toplist?limit=%d&offset=%d", limit, offset)); err == nil {
			var payload struct {
				Data    []neteaseMV `json:"data"`
				HasMore bool        `json:"hasMore"`
			}
			if json.Unmarshal(raw, &payload) == nil && len(payload.Data) > 0 {
				out := make([]*pluginv1.MusicVideoRef, 0, len(payload.Data))
				for _, m := range payload.Data {
					if v := neteaseMVToProto(m); v != nil {
						out = append(out, v)
					}
				}
				if len(out) > 0 {
					return pluginv1.GetMusicVideosResponse_builder{
						Videos:  out,
						HasMore: proto.Bool(payload.HasMore || len(out) >= limit),
					}.Build(), nil
				}
			}
		}

	case "new":
		if offset == 0 {
			if raw, err := p.doGetFast(ctx, fmt.Sprintf("/api/mv/first?limit=%d", limit)); err == nil {
				var payload struct {
					Data []neteaseMV `json:"data"`
				}
				if json.Unmarshal(raw, &payload) == nil && len(payload.Data) > 0 {
					out := make([]*pluginv1.MusicVideoRef, 0, len(payload.Data))
					for _, m := range payload.Data {
						if v := neteaseMVToProto(m); v != nil {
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
	}

	mvType := "全部"
	order := "最热"
	mvKind := ""
	switch kind {
	case "new":
		order = "最新"
	case "live":
		mvType = "现场版"
		mvKind = "live"
	}
	params := url.Values{
		"area":   {"全部"},
		"type":   {mvType},
		"order":  {order},
		"limit":  {strconv.Itoa(limit)},
		"offset": {strconv.Itoa(offset)},
		"total":  {"true"},
	}
	raw, err := p.doGet(ctx, "/api/mv/all?"+params.Encode())
	if err != nil {
		return &pluginv1.GetMusicVideosResponse{}, nil
	}
	var payload struct {
		Data    []neteaseMV `json:"data"`
		HasMore bool        `json:"hasMore"`
	}
	_ = json.Unmarshal(raw, &payload)
	out := make([]*pluginv1.MusicVideoRef, 0, len(payload.Data))
	for _, m := range payload.Data {
		if v := neteaseMVToProto(m); v != nil {
			if mvKind != "" {
				v.SetKind(mvKind)
			}
			out = append(out, v)
		}
	}
	return pluginv1.GetMusicVideosResponse_builder{
		Videos:  out,
		HasMore: proto.Bool(payload.HasMore),
	}.Build(), nil
}

func (p *plugin) GetMusicVideoStream(ctx context.Context, req *pluginv1.GetMusicVideoStreamRequest) (*pluginv1.GetMusicVideoStreamResponse, error) {
	mvID := strings.TrimSpace(req.GetMvId())
	if mvID == "" {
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
	cacheKey := fmt.Sprintf("%s:%s:%d", guest.AccountUserID(ctx), mvID, maxH)
	if !forceRefresh {
		p.mu.RLock()
		cached, hit := p.mvStreamCache[cacheKey]
		p.mu.RUnlock()
		if hit && cached.resp != nil && time.Since(cached.at) < 10*time.Minute {
			return cached.resp, nil
		}
	}

	// Best-effort fetch MV detail to discover available resolutions & duration.
	var avail []int32
	var durMs int64
	if detailRaw, err := p.doGet(ctx, "/api/v1/mv/detail?id="+url.QueryEscape(mvID)); err == nil {
		var detail struct {
			Data struct {
				Duration int64 `json:"duration"`
				Brs      []struct {
					Br int32 `json:"br"`
				} `json:"brs"`
			} `json:"data"`
		}
		if json.Unmarshal(detailRaw, &detail) == nil {
			durMs = detail.Data.Duration
			for _, b := range detail.Data.Brs {
				if b.Br > 0 {
					avail = append(avail, b.Br)
				}
			}
		}
	}
	if len(avail) == 0 {
		avail = []int32{1080, 720, 480, 240}
	}
	slices.SortFunc(avail, func(a, b int32) int {
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	})

	target := avail[len(avail)-1]
	for _, r := range avail {
		if r <= maxH {
			target = r
			break
		}
	}

	// Try target resolution, falling back to lower resolutions if needed.
	tryOrder := []int32{target}
	for _, r := range avail {
		if r != target && r < target {
			tryOrder = append(tryOrder, r)
		}
	}

	var streamURL string
	var chosenR int32
	for _, r := range tryOrder {
		raw, err := p.doGet(ctx, fmt.Sprintf("/api/song/enhance/play/mv/url?id=%s&r=%d", url.QueryEscape(mvID), r))
		if err != nil {
			raw, err = p.postEAPI(ctx, "/api/song/enhance/play/mv/url", map[string]any{"id": mvID, "r": r}, false)
			if err != nil {
				continue
			}
		}
		var payload struct {
			Data struct {
				URL string `json:"url"`
				R   int32  `json:"r"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &payload) == nil && strings.TrimSpace(payload.Data.URL) != "" {
			streamURL = neteaseHTTPS(payload.Data.URL)
			chosenR = payload.Data.R
			if chosenR <= 0 {
				chosenR = r
			}
			break
		}
	}
	if streamURL == "" {
		return nil, connect.Errorf(connect.CodeNotFound, "no NetEase MV stream URL for %s", mvID)
	}

	qualities := make([]*pluginv1.MusicVideoQualityOption, 0, len(avail))
	for _, r := range avail {
		lbl := fmt.Sprintf("%dp", r)
		if r >= 2160 {
			lbl = "4K"
		}
		qualities = append(qualities, pluginv1.MusicVideoQualityOption_builder{
			Height: proto.Int32(r),
			Label:  proto.String(lbl),
		}.Build())
	}
	chosenLbl := fmt.Sprintf("%dp", chosenR)
	if chosenR >= 2160 {
		chosenLbl = "4K"
	}

	outResp := pluginv1.GetMusicVideoStreamResponse_builder{
		StreamKind:      pluginv1.MusicVideoStreamKind_MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE.Enum(),
		Url:             proto.String(streamURL),
		ContentType:     proto.String("video/mp4"),
		Height:          proto.Int32(chosenR),
		ResolutionLabel: proto.String(chosenLbl),
		DurationMs:      proto.Int64(durMs),
		Headers: map[string]string{
			"Referer": "https://music.163.com/",
		},
		Qualities: qualities,
	}.Build()
	p.mu.Lock()
	if p.mvStreamCache == nil {
		p.mvStreamCache = make(map[string]neteaseCachedMVStream)
	}
	if len(p.mvStreamCache) >= 64 {
		clear(p.mvStreamCache)
	}
	p.mvStreamCache[cacheKey] = neteaseCachedMVStream{resp: outResp, at: time.Now()}
	p.mu.Unlock()
	return outResp, nil
}

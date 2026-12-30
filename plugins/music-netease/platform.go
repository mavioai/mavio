package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// ============================================================================
// MusicPlatformService (NetEase Cloud Music rich streaming endpoints)
// ============================================================================

func neteaseHTTPS(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

func neteaseCoverTemplate(u string) string {
	u = neteaseHTTPS(u)
	if u == "" {
		return ""
	}
	if idx := strings.Index(u, "?"); idx > 0 {
		u = u[:idx]
	}
	if strings.Contains(u, "126.net") || strings.Contains(u, "163.com") {
		return u + "?param={size}y{size}"
	}
	return u
}

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			DailyPicks:      proto.Bool(true),
			Browse:          proto.Bool(true),
			SearchKinds:     []string{"tracks", "albums", "artists", "playlists", "videos"},
			Album:           proto.Bool(true),
			Artist:          proto.Bool(true),
			Playlist:        proto.Bool(true),
			UserLibrary:     proto.Bool(true),
			Stations:        proto.Bool(true),
			Comments:        proto.Bool(true),
			LikeTrack:       proto.Bool(true),
			SaveAlbum:       proto.Bool(true),
			FollowArtist:    proto.Bool(true),
			SavePlaylist:    proto.Bool(true),
			ManagePlaylists: proto.Bool(true),
			PostComment:     proto.Bool(true),
			LikeComment:     proto.Bool(true),
			Stream:          proto.Bool(true),
			MusicVideo:      proto.Bool(true),
			RequestHeaders: []*pluginv1.MusicHeaderRule{
				pluginv1.MusicHeaderRule_builder{
					Hosts: []string{"*.music.126.net", "*.vod.126.net", "*.music.163.com", "music.163.com"},
					Kinds: []string{"audio", "video"},
					Headers: map[string]string{
						"Referer": "https://music.163.com/",
					},
				}.Build(),
			},
		}.Build(),
	}.Build(), nil
}

func neteaseSongToMusicTrack(s neteaseSong) *pluginv1.MusicTrack {
	var artists []*pluginv1.MusicArtistRef
	for _, a := range s.Artists {
		if a.Name != "" {
			artists = append(artists, pluginv1.MusicArtistRef_builder{
				Id:   proto.String(strconv.FormatInt(a.ID, 10)),
				Name: proto.String(a.Name),
			}.Build())
		}
	}
	if len(artists) == 0 {
		for _, a := range s.AR {
			if a.Name != "" {
				artists = append(artists, pluginv1.MusicArtistRef_builder{
					Id:   proto.String(strconv.FormatInt(a.ID, 10)),
					Name: proto.String(a.Name),
				}.Build())
			}
		}
	}
	albID := s.Album.ID
	if albID == 0 {
		albID = s.AL.ID
	}
	var alb *pluginv1.MusicAlbumRef
	if s.albumName() != "" || albID != 0 {
		alb = pluginv1.MusicAlbumRef_builder{
			Id:       proto.String(strconv.FormatInt(albID, 10)),
			Name:     proto.String(s.albumName()),
			ImageUrl: proto.String(neteaseCoverTemplate(s.picURL())),
		}.Build()
	}
	year := int32(0)
	if s.Album.PublishTime > 0 {
		year = int32(time.UnixMilli(s.Album.PublishTime).UTC().Year())
	}
	tb := pluginv1.MusicTrack_builder{
		Id:          proto.String(strconv.FormatInt(s.ID, 10)),
		Title:       proto.String(s.Name),
		Artists:     artists,
		Album:       alb,
		DurationMs:  proto.Int64(s.durationMS()),
		CoverUrl:    proto.String(neteaseCoverTemplate(s.picURL())),
		Year:        proto.Int32(year),
		Unavailable: proto.Bool(s.isUnavailable()),
	}
	if mvid := s.mvID(); mvid != "" {
		tb.MvId = proto.String(mvid)
	}
	return tb.Build()
}

func (p *plugin) fetchSongDetails(ctx context.Context, ids []int64, originals []neteaseSong) []neteaseSong {
	if len(ids) == 0 {
		return originals
	}
	fallback := make(map[int64]neteaseSong, len(originals))
	for _, s := range originals {
		fallback[s.ID] = s
	}
	byID := make(map[int64]neteaseSong, len(ids))
	for off := 0; off < len(ids); off += 400 {
		end := min(off+400, len(ids))
		batch := ids[off:end]
		type idObj struct {
			ID int64 `json:"id"`
		}
		objs := make([]idObj, len(batch))
		for i, id := range batch {
			objs[i] = idObj{ID: id}
		}
		cJSON, _ := json.Marshal(objs)
		raw, err := p.postEAPI(ctx, "/api/v3/song/detail", map[string]any{"c": string(cJSON)}, false)
		if err != nil {
			continue
		}
		var payload struct {
			Songs      []neteaseSong `json:"songs"`
			Privileges []struct {
				ID int64 `json:"id"`
				ST int   `json:"st"`
				PL int   `json:"pl"`
			} `json:"privileges"`
		}
		if json.Unmarshal(raw, &payload) != nil {
			continue
		}
		privMap := make(map[int64]struct{ ST, PL int }, len(payload.Privileges))
		for _, pr := range payload.Privileges {
			privMap[pr.ID] = struct{ ST, PL int }{ST: pr.ST, PL: pr.PL}
		}
		for _, s := range payload.Songs {
			if pr, ok := privMap[s.ID]; ok {
				s.Privilege = &struct {
					ID int64 `json:"id"`
					ST int   `json:"st"`
					PL int   `json:"pl"`
				}{ID: s.ID, ST: pr.ST, PL: pr.PL}
			}
			byID[s.ID] = s
		}
	}
	out := make([]neteaseSong, 0, len(ids))
	for _, id := range ids {
		if s, ok := byID[id]; ok {
			out = append(out, s)
		} else if orig, ok := fallback[id]; ok {
			out = append(out, orig)
		}
	}
	return out
}

func (p *plugin) doGetFast(ctx context.Context, endpoint string) ([]byte, error) {
	fctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	return p.doGet(fctx, endpoint)
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")

	// Under wasip1 WASM, host HTTP calls run sequentially; fast-fail remaining
	// upstream calls if the first probe times out so we never exceed the RPC
	// deadline and always return the Radio & Explore sections cleanly.
	var (
		dailyTracks []*pluginv1.MusicTrack
		pls         []*pluginv1.MusicPlaylistRef
		albs        []*pluginv1.MusicAlbumRef
		upstreamErr error
	)
	hasCookie := p.resolvedCookie(ctx) != ""
	if hasCookie {
		raw, err := p.doGetFast(ctx, "/api/v3/discovery/recommend/songs")
		if err == nil {
			var payload struct {
				Data struct {
					DailySongs []neteaseSong `json:"dailySongs"`
				} `json:"data"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				for _, s := range payload.Data.DailySongs {
					dailyTracks = append(dailyTracks, neteaseSongToMusicTrack(s))
				}
			}
		} else {
			upstreamErr = err
		}
	}
	if len(dailyTracks) == 0 && upstreamErr == nil {
		fctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		songs, err := p.fetchPlaylistTracks(fctx, "19723756")
		cancel()
		if err == nil {
			for i, s := range songs {
				if i >= 20 {
					break
				}
				dailyTracks = append(dailyTracks, neteaseSongToMusicTrack(s))
			}
		} else {
			upstreamErr = err
		}
	}
	if upstreamErr == nil {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if raw, err := p.doGetFast(ctx, "/api/personalized/playlist?limit=15"); err == nil {
				var payload struct {
					Result []struct {
						ID         int64   `json:"id"`
						Name       string  `json:"name"`
						PicURL     string  `json:"picUrl"`
						Copywriter string  `json:"copywriter"`
						PlayCount  float64 `json:"playCount"`
						TrackCount int32   `json:"trackCount"`
					} `json:"result"`
				}
				if json.Unmarshal(raw, &payload) == nil && len(payload.Result) > 0 {
					pls = make([]*pluginv1.MusicPlaylistRef, 0, len(payload.Result))
					for _, r := range payload.Result {
						pls = append(pls, pluginv1.MusicPlaylistRef_builder{
							Id:          proto.String(strconv.FormatInt(r.ID, 10)),
							Name:        proto.String(r.Name),
							ImageUrl:    proto.String(neteaseCoverTemplate(r.PicURL)),
							Description: proto.String(r.Copywriter),
							PlayCount:   proto.Int64(int64(r.PlayCount)),
							TrackCount:  proto.Int32(r.TrackCount),
						}.Build())
					}
				}
			}
		}()
		go func() {
			defer wg.Done()
			if raw, err := p.doGetFast(ctx, "/api/album/new?area=ALL&limit=15"); err == nil {
				var payload struct {
					Albums []struct {
						ID          int64  `json:"id"`
						Name        string `json:"name"`
						PicURL      string `json:"picUrl"`
						PublishTime int64  `json:"publishTime"`
						Size        int32  `json:"size"`
						Artist      struct {
							ID   int64  `json:"id"`
							Name string `json:"name"`
						} `json:"artist"`
					} `json:"albums"`
				}
				if json.Unmarshal(raw, &payload) == nil && len(payload.Albums) > 0 {
					albs = make([]*pluginv1.MusicAlbumRef, 0, len(payload.Albums))
					for _, a := range payload.Albums {
						released := ""
						if a.PublishTime > 0 {
							released = time.UnixMilli(a.PublishTime).UTC().Format("2006-01-02")
						}
						var arts []*pluginv1.MusicArtistRef
						if a.Artist.Name != "" {
							arts = append(arts, pluginv1.MusicArtistRef_builder{
								Id:   proto.String(strconv.FormatInt(a.Artist.ID, 10)),
								Name: proto.String(a.Artist.Name),
							}.Build())
						}
						albs = append(albs, pluginv1.MusicAlbumRef_builder{
							Id:         proto.String(strconv.FormatInt(a.ID, 10)),
							Name:       proto.String(a.Name),
							ImageUrl:   proto.String(neteaseCoverTemplate(a.PicURL)),
							Artists:    arts,
							Released:   proto.String(released),
							TrackCount: proto.Int32(a.Size),
						}.Build())
					}
				}
			}
		}()
		wg.Wait()
	}

	var sections []*pluginv1.MusicSection
	if len(dailyTracks) > 0 {
		title, sub := "NetEase Daily Picks", "Updated daily from your listening taste"
		if zh {
			title, sub = "网易云每日推荐", "根据你的音乐口味每日生成"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:       proto.String("netease_daily"),
			Title:    proto.String(title),
			Subtitle: proto.String(sub),
			Kind:     proto.String("daily_picks"),
			Tracks:   dailyTracks,
		}.Build())
	}
	if len(pls) > 0 {
		title := "NetEase Featured Playlists"
		if zh {
			title = "网易云推荐歌单"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:        proto.String("netease_playlists"),
			Title:     proto.String(title),
			Kind:      proto.String("playlists"),
			Playlists: pls,
			MorePage:  proto.String("playlists"),
		}.Build())
	}
	if len(albs) > 0 {
		title := "NetEase New Albums"
		if zh {
			title = "网易云新碟上架"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:       proto.String("netease_new_albums"),
			Title:    proto.String(title),
			Kind:     proto.String("albums"),
			Albums:   albs,
			MorePage: proto.String("new_albums"),
		}.Build())
	}

	// 4. Personal Roaming Stations (DEFAULT / FAMILIAR / EXPLORE / HEART)
	fmTitle := "NetEase Personal Roaming"
	stDefName, stDefDesc := "Personal Roaming", "Endless recommendations tailored to your taste"
	stFamName, stFamDesc := "Familiar Melodies", "Return to songs you already love"
	stExpName, stExpDesc := "New Discoveries", "Explore fresh tracks you haven't heard yet"
	stHeartName, stHeartDesc := "Heartbeat Mode", "Smart radio built from your liked songs"
	if zh {
		fmTitle = "网易云私人漫游"
		stDefName, stDefDesc = "私人漫游", "随心听，持续推荐你可能喜欢的歌曲"
		stFamName, stFamDesc = "熟悉的歌", "回到熟悉的旋律"
		stExpName, stExpDesc = "新发现", "探索还没听过的音乐"
		stHeartName, stHeartDesc = "心动模式", "基于「我喜欢的音乐」智能延伸推荐"
	}
	fmCover := ""
	if len(dailyTracks) > 0 {
		fmCover = dailyTracks[0].GetCoverUrl()
	}
	sections = append(sections, pluginv1.MusicSection_builder{
		Id:    proto.String("netease_stations"),
		Title: proto.String(fmTitle),
		Kind:  proto.String("stations"),
		Stations: []*pluginv1.MusicStationRef{
			pluginv1.MusicStationRef_builder{Id: proto.String("DEFAULT"), Name: proto.String(stDefName), Description: proto.String(stDefDesc), ImageUrl: proto.String(fmCover)}.Build(),
			pluginv1.MusicStationRef_builder{Id: proto.String("FAMILIAR"), Name: proto.String(stFamName), Description: proto.String(stFamDesc), ImageUrl: proto.String(fmCover)}.Build(),
			pluginv1.MusicStationRef_builder{Id: proto.String("EXPLORE"), Name: proto.String(stExpName), Description: proto.String(stExpDesc), ImageUrl: proto.String(fmCover)}.Build(),
			pluginv1.MusicStationRef_builder{Id: proto.String("HEART"), Name: proto.String(stHeartName), Description: proto.String(stHeartDesc), ImageUrl: proto.String(fmCover)}.Build(),
		},
	}.Build())

	// 5. Explore Channels (including Radar, Cloud Disk, Play Records, Charts)
	chTitle := "NetEase Channels"
	chRadar, chRadarSub := "Private Radar", "Discover music picked for you"
	chCloud, chCloudSub := "Music Cloud Disk", "Your personal NetEase cloud tracks"
	chRecWeek, chRecWeekSub := "Recent Week Top Plays", "Your most-played tracks this week"
	chCharts, chChartsSub := "Official Charts", "All NetEase toplists & rankings"
	chPl, chPlSub := "Curated Playlists", "Top recommended playlists on NetEase"
	chAlb, chAlbSub := "New Releases", "Chinese & global new albums"
	chArt, chArtSub := "Popular Artists", "Trending artists right now"
	chSoar, chSoarSub := "Soaring Chart", "Fastest rising tracks today"
	if zh {
		chTitle = "网易云精选频道"
		chRadar, chRadarSub = "私人雷达", "发现属于你的音乐"
		chCloud, chCloudSub = "音乐云盘", "我的网易云盘歌曲"
		chRecWeek, chRecWeekSub = "听歌排行", "最近一周常听单曲"
		chCharts, chChartsSub = "官方排行榜", "云音乐全部特色与全球榜单"
		chPl, chPlSub = "精选歌单", "发现高口碑与人气歌单"
		chAlb, chAlbSub = "新碟首发", "华语与欧美新专辑上架"
		chArt, chArtSub = "热门歌手", "人气华语及全球音乐人"
		chSoar, chSoarSub = "云音乐飙升榜", "今日热度飙升最快的单曲"
	}
	sections = append(sections, pluginv1.MusicSection_builder{
		Id:    proto.String("netease_channels"),
		Title: proto.String(chTitle),
		Kind:  proto.String("links"),
		Links: []*pluginv1.MusicLink{
			pluginv1.MusicLink_builder{Title: proto.String(chRadar), Subtitle: proto.String(chRadarSub), ImageUrl: proto.String(fmCover), Page: proto.String("radar")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chCloud), Subtitle: proto.String(chCloudSub), ImageUrl: proto.String(fmCover), Page: proto.String("cloud")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chRecWeek), Subtitle: proto.String(chRecWeekSub), ImageUrl: proto.String(fmCover), Page: proto.String("record:week")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chCharts), Subtitle: proto.String(chChartsSub), ImageUrl: proto.String(fmCover), Page: proto.String("charts")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chPl), Subtitle: proto.String(chPlSub), ImageUrl: proto.String(fmCover), Page: proto.String("playlists")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chAlb), Subtitle: proto.String(chAlbSub), ImageUrl: proto.String(fmCover), Page: proto.String("new_albums")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chArt), Subtitle: proto.String(chArtSub), ImageUrl: proto.String(fmCover), Page: proto.String("hot_artists")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chSoar), Subtitle: proto.String(chSoarSub), ImageUrl: proto.String(fmCover), Page: proto.String("soaring")}.Build(),
		},
	}.Build())

	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) GetMusicBrowse(ctx context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	page := strings.TrimSpace(req.GetPage())
	switch page {
	case "playlists":
		raw, err := p.doGet(ctx, "/api/personalized/playlist?limit=40")
		if err != nil {
			return nil, err
		}
		var payload struct {
			Result []struct {
				ID         int64   `json:"id"`
				Name       string  `json:"name"`
				PicURL     string  `json:"picUrl"`
				Copywriter string  `json:"copywriter"`
				PlayCount  float64 `json:"playCount"`
				TrackCount int32   `json:"trackCount"`
			} `json:"result"`
		}
		_ = json.Unmarshal(raw, &payload)
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(payload.Result))
		for _, r := range payload.Result {
			pls = append(pls, pluginv1.MusicPlaylistRef_builder{
				Id:          proto.String(strconv.FormatInt(r.ID, 10)),
				Name:        proto.String(r.Name),
				ImageUrl:    proto.String(neteaseCoverTemplate(r.PicURL)),
				Description: proto.String(r.Copywriter),
				PlayCount:   proto.Int64(int64(r.PlayCount)),
				TrackCount:  proto.Int32(r.TrackCount),
			}.Build())
		}
		title := "NetEase Curated Playlists"
		if zh {
			title = "网易云精选歌单"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("ne_browse_playlists"), Title: proto.String(title), Kind: proto.String("playlists"), Playlists: pls}.Build(),
			},
		}.Build(), nil

	case "new_albums":
		fetchArea := func(area string) []*pluginv1.MusicAlbumRef {
			raw, err := p.doGetFast(ctx, "/api/album/new?area="+area+"&limit=20")
			if err != nil {
				return nil
			}
			var payload struct {
				Albums []struct {
					ID          int64  `json:"id"`
					Name        string `json:"name"`
					PicURL      string `json:"picUrl"`
					PublishTime int64  `json:"publishTime"`
					Size        int32  `json:"size"`
					Artist      struct {
						ID   int64  `json:"id"`
						Name string `json:"name"`
					} `json:"artist"`
				} `json:"albums"`
			}
			if json.Unmarshal(raw, &payload) != nil {
				return nil
			}
			out := make([]*pluginv1.MusicAlbumRef, 0, len(payload.Albums))
			for _, a := range payload.Albums {
				released := ""
				if a.PublishTime > 0 {
					released = time.UnixMilli(a.PublishTime).UTC().Format("2006-01-02")
				}
				var arts []*pluginv1.MusicArtistRef
				if a.Artist.Name != "" {
					arts = append(arts, pluginv1.MusicArtistRef_builder{Id: proto.String(strconv.FormatInt(a.Artist.ID, 10)), Name: proto.String(a.Artist.Name)}.Build())
				}
				out = append(out, pluginv1.MusicAlbumRef_builder{
					Id:         proto.String(strconv.FormatInt(a.ID, 10)),
					Name:       proto.String(a.Name),
					ImageUrl:   proto.String(neteaseCoverTemplate(a.PicURL)),
					Artists:    arts,
					Released:   proto.String(released),
					TrackCount: proto.Int32(a.Size),
				}.Build())
			}
			return out
		}
		title, zhSec, eaSec := "NetEase New Releases", "Chinese New Albums", "Western New Albums"
		if zh {
			title, zhSec, eaSec = "网易云新碟首发", "华语新碟", "欧美新碟"
		}
		var sections []*pluginv1.MusicSection
		if albs := fetchArea("ZH"); len(albs) > 0 {
			sections = append(sections, pluginv1.MusicSection_builder{Id: proto.String("ne_new_zh"), Title: proto.String(zhSec), Kind: proto.String("albums"), Albums: albs}.Build())
		}
		if albs := fetchArea("EA"); len(albs) > 0 {
			sections = append(sections, pluginv1.MusicSection_builder{Id: proto.String("ne_new_ea"), Title: proto.String(eaSec), Kind: proto.String("albums"), Albums: albs}.Build())
		}
		return pluginv1.GetMusicBrowseResponse_builder{Title: proto.String(title), Sections: sections}.Build(), nil

	case "hot_artists":
		raw, err := p.doGet(ctx, "/api/top/artists?offset=0&limit=30")
		if err != nil {
			return nil, err
		}
		var payload struct {
			Artists []struct {
				ID     int64  `json:"id"`
				Name   string `json:"name"`
				PicURL string `json:"picUrl"`
				Img1v1 string `json:"img1v1Url"`
			} `json:"artists"`
		}
		_ = json.Unmarshal(raw, &payload)
		arts := make([]*pluginv1.MusicArtistRef, 0, len(payload.Artists))
		for _, a := range payload.Artists {
			pic := a.PicURL
			if pic == "" {
				pic = a.Img1v1
			}
			arts = append(arts, pluginv1.MusicArtistRef_builder{
				Id:       proto.String(strconv.FormatInt(a.ID, 10)),
				Name:     proto.String(a.Name),
				ImageUrl: proto.String(neteaseCoverTemplate(pic)),
			}.Build())
		}
		title := "NetEase Popular Artists"
		if zh {
			title = "网易云热门歌手"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("ne_browse_artists"), Title: proto.String(title), Kind: proto.String("artists"), Artists: arts}.Build(),
			},
		}.Build(), nil

	case "soaring":
		songs, err := p.fetchPlaylistTracks(ctx, "19723756")
		if err != nil {
			return nil, err
		}
		tracks := make([]*pluginv1.MusicTrack, 0, len(songs))
		for _, s := range songs {
			tracks = append(tracks, neteaseSongToMusicTrack(s))
		}
		title := "NetEase Soaring Chart"
		if zh {
			title = "云音乐飙升榜"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("ne_browse_soaring"), Title: proto.String(title), Kind: proto.String("tracks"), Tracks: tracks}.Build(),
			},
		}.Build(), nil

	case "radar":
		if p.resolvedCookie(ctx) == "" {
			return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
		}
		plResp, err := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String("3136952023")}.Build())
		if err != nil {
			return nil, err
		}
		title := "Private Radar"
		if zh {
			title = "私人雷达"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title:    proto.String(title),
			Subtitle: proto.String(plResp.GetPlaylist().GetName()),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("ne_browse_radar"), Title: proto.String(title), Kind: proto.String("tracks"), Tracks: plResp.GetTracks()}.Build(),
			},
		}.Build(), nil

	case "charts":
		raw, err := p.doGet(ctx, "/api/toplist/detail")
		if err != nil {
			return nil, err
		}
		var payload struct {
			List []struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				CoverImgURL string `json:"coverImgUrl"`
				Description string `json:"description"`
				TrackCount  int32  `json:"trackCount"`
				PlayCount   int64  `json:"playCount"`
			} `json:"list"`
		}
		_ = json.Unmarshal(raw, &payload)
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(payload.List))
		for _, item := range payload.List {
			pls = append(pls, pluginv1.MusicPlaylistRef_builder{
				Id:          proto.String(strconv.FormatInt(item.ID, 10)),
				Name:        proto.String(item.Name),
				ImageUrl:    proto.String(neteaseCoverTemplate(item.CoverImgURL)),
				Description: proto.String(item.Description),
				TrackCount:  proto.Int32(item.TrackCount),
				PlayCount:   proto.Int64(item.PlayCount),
			}.Build())
		}
		title := "NetEase Charts"
		if zh {
			title = "网易云排行榜"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("ne_browse_charts"), Title: proto.String(title), Kind: proto.String("playlists"), Playlists: pls}.Build(),
			},
		}.Build(), nil

	case "recommendations":
		if p.resolvedCookie(ctx) == "" {
			return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
		}
		raw, err := p.doGet(ctx, "/api/v1/discovery/recommend/resource")
		if err != nil {
			return nil, err
		}
		var payload struct {
			Recommend []struct {
				ID         int64  `json:"id"`
				Name       string `json:"name"`
				PicURL     string `json:"picUrl"`
				Copywriter string `json:"copywriter"`
				PlayCount  int64  `json:"playcount"`
				TrackCount int32  `json:"trackCount"`
			} `json:"recommend"`
		}
		_ = json.Unmarshal(raw, &payload)
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(payload.Recommend))
		for _, r := range payload.Recommend {
			pls = append(pls, pluginv1.MusicPlaylistRef_builder{
				Id:          proto.String(strconv.FormatInt(r.ID, 10)),
				Name:        proto.String(r.Name),
				ImageUrl:    proto.String(neteaseCoverTemplate(r.PicURL)),
				Description: proto.String(r.Copywriter),
				PlayCount:   proto.Int64(r.PlayCount),
				TrackCount:  proto.Int32(r.TrackCount),
			}.Build())
		}
		title := "Personalized Playlists"
		if zh {
			title = "个性化歌单"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("ne_browse_recs"), Title: proto.String(title), Kind: proto.String("playlists"), Playlists: pls}.Build(),
			},
		}.Build(), nil

	case "record:week", "record:all":
		cookie := p.resolvedCookie(ctx)
		if cookie == "" {
			return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
		}
		prof, ok, err := p.fetchNeteaseProfile(ctx, cookie)
		if err != nil || !ok || prof == nil || prof.GetAccountId() == "" {
			return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
		}
		week := page == "record:week"
		recType := "0"
		if week {
			recType = "1"
		}
		raw, err := p.doGet(ctx, "/api/v1/play/record?uid="+url.QueryEscape(prof.GetAccountId())+"&type="+recType)
		if err != nil {
			return nil, err
		}
		var payload struct {
			WeekData []struct {
				Song neteaseSong `json:"song"`
			} `json:"weekData"`
			AllData []struct {
				Song neteaseSong `json:"song"`
			} `json:"allData"`
		}
		_ = json.Unmarshal(raw, &payload)
		entries := payload.AllData
		if week {
			entries = payload.WeekData
		}
		tracks := make([]*pluginv1.MusicTrack, 0, len(entries))
		for _, e := range entries {
			if e.Song.ID > 0 {
				tracks = append(tracks, neteaseSongToMusicTrack(e.Song))
			}
		}
		title := "Top Played (All Time)"
		if week {
			title = "Top Played (This Week)"
		}
		if zh {
			title = "所有时间 · 听歌排行"
			if week {
				title = "最近一周 · 听歌排行"
			}
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("ne_browse_" + page), Title: proto.String(title), Kind: proto.String("tracks"), Tracks: tracks}.Build(),
			},
		}.Build(), nil

	case "cloud":
		if p.resolvedCookie(ctx) == "" {
			return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
		}
		raw, err := p.doGet(ctx, "/api/v1/cloud/get?limit=100&offset=0")
		if err != nil {
			return nil, err
		}
		var payload struct {
			Data []struct {
				SongID     int64       `json:"songId"`
				SongName   string      `json:"songName"`
				SimpleSong neteaseSong `json:"simpleSong"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &payload)
		tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Data))
		for _, item := range payload.Data {
			s := item.SimpleSong
			if item.SongID > 0 {
				s.ID = item.SongID
			}
			if item.SongName != "" && s.Name == "" {
				s.Name = item.SongName
			}
			if s.ID > 0 {
				tr := neteaseSongToMusicTrack(s)
				tr.SetUnavailable(false)
				tracks = append(tracks, tr)
			}
		}
		title := "NetEase Music Cloud"
		if zh {
			title = "音乐云盘"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("ne_browse_cloud"), Title: proto.String(title), Kind: proto.String("tracks"), Tracks: tracks}.Build(),
			},
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown browse page %q", page)
	}
}

func (p *plugin) SearchMusicPlatform(ctx context.Context, req *pluginv1.SearchMusicPlatformRequest) (*pluginv1.SearchMusicPlatformResponse, error) {
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	kind := strings.ToLower(strings.TrimSpace(req.GetKind()))
	if kind == "" {
		kind = "all"
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 40 {
		limit = 20
	}
	offset := int(req.GetOffset())

	resp := pluginv1.SearchMusicPlatformResponse_builder{}

	searchType := func(t int, lim int) []byte {
		params := url.Values{}
		params.Set("s", q)
		params.Set("type", strconv.Itoa(t))
		params.Set("limit", strconv.Itoa(lim))
		params.Set("total", "true")
		if offset > 0 {
			params.Set("offset", strconv.Itoa(offset))
		}
		raw, err := p.doGetFast(ctx, "/api/cloudsearch/pc?"+params.Encode())
		if err != nil {
			if ctx.Err() != nil || strings.Contains(err.Error(), "deadline exceeded") {
				return nil
			}
			raw, err = p.doGetFast(ctx, "/api/search/get/web?"+params.Encode())
			if err != nil {
				return nil
			}
		}
		return raw
	}

	if kind == "all" || kind == "tracks" {
		if raw := searchType(1, limit); len(raw) > 0 {
			var payload struct {
				Result struct {
					Songs     []neteaseSong `json:"songs"`
					SongCount int           `json:"songCount"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				songs := payload.Result.Songs
				if len(songs) > 0 && songs[0].Privilege == nil {
					ids := make([]int64, 0, len(songs))
					for _, s := range songs {
						ids = append(ids, s.ID)
					}
					songs = p.fetchSongDetails(ctx, ids, songs)
				}
				for _, s := range songs {
					resp.Tracks = append(resp.Tracks, neteaseSongToMusicTrack(s))
				}
				if kind == "tracks" && len(payload.Result.Songs) > 0 && offset+len(payload.Result.Songs) < payload.Result.SongCount {
					resp.HasMore = proto.Bool(true)
				}
			}
		}
	}
	if kind == "all" || kind == "albums" {
		lim := limit
		if kind == "all" {
			lim = 8
		}
		if raw := searchType(10, lim); len(raw) > 0 {
			var payload struct {
				Result struct {
					Albums []struct {
						ID          int64  `json:"id"`
						Name        string `json:"name"`
						PicURL      string `json:"picUrl"`
						PublishTime int64  `json:"publishTime"`
						Size        int32  `json:"size"`
						Artist      struct {
							ID   int64  `json:"id"`
							Name string `json:"name"`
						} `json:"artist"`
					} `json:"albums"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				for _, a := range payload.Result.Albums {
					released := ""
					if a.PublishTime > 0 {
						released = time.UnixMilli(a.PublishTime).UTC().Format("2006-01-02")
					}
					var arts []*pluginv1.MusicArtistRef
					if a.Artist.Name != "" {
						arts = append(arts, pluginv1.MusicArtistRef_builder{
							Id:   proto.String(strconv.FormatInt(a.Artist.ID, 10)),
							Name: proto.String(a.Artist.Name),
						}.Build())
					}
					resp.Albums = append(resp.Albums, pluginv1.MusicAlbumRef_builder{
						Id:         proto.String(strconv.FormatInt(a.ID, 10)),
						Name:       proto.String(a.Name),
						ImageUrl:   proto.String(neteaseCoverTemplate(a.PicURL)),
						Artists:    arts,
						Released:   proto.String(released),
						TrackCount: proto.Int32(a.Size),
					}.Build())
				}
			}
		}
	}
	if kind == "all" || kind == "artists" {
		lim := limit
		if kind == "all" {
			lim = 6
		}
		if raw := searchType(100, lim); len(raw) > 0 {
			var payload struct {
				Result struct {
					Artists []struct {
						ID     int64  `json:"id"`
						Name   string `json:"name"`
						PicURL string `json:"picUrl"`
						Img1v1 string `json:"img1v1Url"`
					} `json:"artists"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				for _, ar := range payload.Result.Artists {
					pic := ar.PicURL
					if pic == "" {
						pic = ar.Img1v1
					}
					resp.Artists = append(resp.Artists, pluginv1.MusicArtistRef_builder{
						Id:       proto.String(strconv.FormatInt(ar.ID, 10)),
						Name:     proto.String(ar.Name),
						ImageUrl: proto.String(neteaseCoverTemplate(pic)),
					}.Build())
				}
			}
		}
	}
	if kind == "all" || kind == "playlists" {
		lim := limit
		if kind == "all" {
			lim = 8
		}
		if raw := searchType(1000, lim); len(raw) > 0 {
			var payload struct {
				Result struct {
					Playlists []struct {
						ID          int64  `json:"id"`
						Name        string `json:"name"`
						CoverImgURL string `json:"coverImgUrl"`
						Description string `json:"description"`
						TrackCount  int32  `json:"trackCount"`
						PlayCount   int64  `json:"playCount"`
						Creator     struct {
							Nickname string `json:"nickname"`
						} `json:"creator"`
					} `json:"playlists"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				for _, pl := range payload.Result.Playlists {
					resp.Playlists = append(resp.Playlists, pluginv1.MusicPlaylistRef_builder{
						Id:          proto.String(strconv.FormatInt(pl.ID, 10)),
						Name:        proto.String(pl.Name),
						ImageUrl:    proto.String(neteaseCoverTemplate(pl.CoverImgURL)),
						Description: proto.String(pl.Description),
						Owner:       proto.String(pl.Creator.Nickname),
						TrackCount:  proto.Int32(pl.TrackCount),
						PlayCount:   proto.Int64(pl.PlayCount),
					}.Build())
				}
			}
		}
	}
	if kind == "all" || kind == "videos" {
		lim := limit
		if kind == "all" {
			lim = 8
		}
		if raw := searchType(1004, lim); len(raw) > 0 {
			var payload struct {
				Result struct {
					MVs     []neteaseMV `json:"mvs"`
					MVCount int         `json:"mvCount"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				for _, m := range payload.Result.MVs {
					if v := neteaseMVToProto(m); v != nil {
						resp.Videos = append(resp.Videos, v)
					}
				}
				if kind == "videos" && len(payload.Result.MVs) > 0 && offset+len(payload.Result.MVs) < payload.Result.MVCount {
					resp.HasMore = proto.Bool(true)
				}
			}
		}
	}
	return resp.Build(), nil
}

func (p *plugin) GetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	id := strings.TrimSpace(req.GetAlbumId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing album_id")
	}
	raw, err := p.doGet(ctx, "/api/v1/album/"+url.PathEscape(id))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Album struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			PicURL      string `json:"picUrl"`
			Description string `json:"description"`
			PublishTime int64  `json:"publishTime"`
			Size        int32  `json:"size"`
			Artist      struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"artist"`
		} `json:"album"`
		Songs []neteaseSong `json:"songs"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	released := ""
	if payload.Album.PublishTime > 0 {
		released = time.UnixMilli(payload.Album.PublishTime).UTC().Format("2006-01-02")
	}
	var arts []*pluginv1.MusicArtistRef
	if payload.Album.Artist.Name != "" {
		arts = append(arts, pluginv1.MusicArtistRef_builder{
			Id:   proto.String(strconv.FormatInt(payload.Album.Artist.ID, 10)),
			Name: proto.String(payload.Album.Artist.Name),
		}.Build())
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Songs))
	for _, s := range payload.Songs {
		tr := neteaseSongToMusicTrack(s)
		if tr.GetCoverUrl() == "" {
			tr.SetCoverUrl(neteaseCoverTemplate(payload.Album.PicURL))
		}
		tracks = append(tracks, tr)
	}
	alb := pluginv1.MusicAlbumRef_builder{
		Id:          proto.String(id),
		Name:        proto.String(payload.Album.Name),
		ImageUrl:    proto.String(neteaseCoverTemplate(payload.Album.PicURL)),
		Artists:     arts,
		Released:    proto.String(released),
		Description: proto.String(strings.TrimSpace(payload.Album.Description)),
		TrackCount:  proto.Int32(max(payload.Album.Size, int32(len(tracks)))),
	}.Build()
	return pluginv1.GetMusicAlbumResponse_builder{Album: alb, Tracks: tracks}.Build(), nil
}

func (p *plugin) GetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	id := strings.TrimSpace(req.GetArtistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing artist_id")
	}
	raw, err := p.doGet(ctx, "/api/v1/artist/"+url.PathEscape(id))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Artist struct {
			ID        int64  `json:"id"`
			Name      string `json:"name"`
			PicURL    string `json:"picUrl"`
			BriefDesc string `json:"briefDesc"`
			Followed  bool   `json:"followed"`
		} `json:"artist"`
		HotSongs []neteaseSong `json:"hotSongs"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	artist := pluginv1.MusicArtistRef_builder{
		Id:        proto.String(id),
		Name:      proto.String(payload.Artist.Name),
		ImageUrl:  proto.String(neteaseCoverTemplate(payload.Artist.PicURL)),
		Following: proto.Bool(payload.Artist.Followed),
		Bio:       proto.String(strings.TrimSpace(payload.Artist.BriefDesc)),
	}.Build()

	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.HotSongs))
	for _, s := range payload.HotSongs {
		tracks = append(tracks, neteaseSongToMusicTrack(s))
	}

	var albums []*pluginv1.MusicAlbumRef
	seenAlbums := make(map[int64]struct{})
	for off := 0; off < 100; {
		albRaw, err := p.doGet(ctx, fmt.Sprintf("/api/artist/albums/%s?limit=30&offset=%d", url.PathEscape(id), off))
		if err != nil {
			break
		}
		var albPayload struct {
			More      bool `json:"more"`
			HotAlbums []struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				PicURL      string `json:"picUrl"`
				PublishTime int64  `json:"publishTime"`
				Size        int32  `json:"size"`
			} `json:"hotAlbums"`
		}
		if json.Unmarshal(albRaw, &albPayload) != nil || len(albPayload.HotAlbums) == 0 {
			break
		}
		added := 0
		for _, a := range albPayload.HotAlbums {
			if _, dup := seenAlbums[a.ID]; dup {
				continue
			}
			seenAlbums[a.ID] = struct{}{}
			added++
			released := ""
			if a.PublishTime > 0 {
				released = time.UnixMilli(a.PublishTime).UTC().Format("2006-01-02")
			}
			albums = append(albums, pluginv1.MusicAlbumRef_builder{
				Id:         proto.String(strconv.FormatInt(a.ID, 10)),
				Name:       proto.String(a.Name),
				ImageUrl:   proto.String(neteaseCoverTemplate(a.PicURL)),
				Released:   proto.String(released),
				TrackCount: proto.Int32(a.Size),
				Artists:    []*pluginv1.MusicArtistRef{artist},
			}.Build())
		}
		if !albPayload.More || added == 0 {
			break
		}
		off += len(albPayload.HotAlbums)
	}
	return pluginv1.GetMusicArtistResponse_builder{
		Artist: artist,
		Tracks: tracks,
		Albums: albums,
		Videos: p.fetchArtistMVs(ctx, id, 16, 0),
	}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	id := strings.TrimSpace(req.GetPlaylistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
	}
	raw, err := p.doGet(ctx, "/api/v6/playlist/detail?id="+url.QueryEscape(id)+"&n=1000")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Playlist struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			CoverImgURL string `json:"coverImgUrl"`
			Description string `json:"description"`
			TrackCount  int32  `json:"trackCount"`
			PlayCount   int64  `json:"playCount"`
			Subscribed  bool   `json:"subscribed"`
			Creator     struct {
				Nickname string `json:"nickname"`
			} `json:"creator"`
			Tracks   []neteaseSong `json:"tracks"`
			TrackIDs []struct {
				ID int64 `json:"id"`
			} `json:"trackIds"`
		} `json:"playlist"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	pl := payload.Playlist
	songs := pl.Tracks
	if len(pl.TrackIDs) > len(songs) {
		limit := min(len(pl.TrackIDs), 1000)
		ids := make([]int64, limit)
		for i := range limit {
			ids[i] = pl.TrackIDs[i].ID
		}
		songs = p.fetchSongDetails(ctx, ids, pl.Tracks)
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(songs))
	for _, s := range songs {
		tracks = append(tracks, neteaseSongToMusicTrack(s))
	}
	ref := pluginv1.MusicPlaylistRef_builder{
		Id:          proto.String(id),
		Name:        proto.String(pl.Name),
		ImageUrl:    proto.String(neteaseCoverTemplate(pl.CoverImgURL)),
		Description: proto.String(strings.TrimSpace(pl.Description)),
		Owner:       proto.String(pl.Creator.Nickname),
		TrackCount:  proto.Int32(max(pl.TrackCount, int32(len(tracks)))),
		PlayCount:   proto.Int64(pl.PlayCount),
		Saved:       proto.Bool(pl.Subscribed),
	}.Build()
	return pluginv1.GetMusicPlaylistResponse_builder{Playlist: ref, Tracks: tracks}.Build(), nil
}

func (p *plugin) GetMusicUserLibrary(ctx context.Context, _ *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	cookie := p.resolvedCookie(ctx)
	if cookie == "" {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
	}
	prof, ok, err := p.fetchNeteaseProfile(ctx, cookie)
	if err != nil || !ok || prof == nil || prof.GetAccountId() == "" {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
	}
	uid := prof.GetAccountId()
	resp := pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(true)}

	var likedPlID string
	seenPl := make(map[int64]struct{})
	for off := 0; off < 1000; off += 200 {
		raw, err := p.doGet(ctx, fmt.Sprintf("/api/user/playlist?uid=%s&limit=200&offset=%d", url.QueryEscape(uid), off))
		if err != nil {
			break
		}
		var payload struct {
			More     bool `json:"more"`
			Playlist []struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				CoverImgURL string `json:"coverImgUrl"`
				Description string `json:"description"`
				TrackCount  int32  `json:"trackCount"`
				PlayCount   int64  `json:"playCount"`
				SpecialType int    `json:"specialType"`
				Creator     struct {
					UserID   int64  `json:"userId"`
					Nickname string `json:"nickname"`
				} `json:"creator"`
			} `json:"playlist"`
		}
		if json.Unmarshal(raw, &payload) != nil || len(payload.Playlist) == 0 {
			break
		}
		for _, pl := range payload.Playlist {
			if _, dup := seenPl[pl.ID]; dup {
				continue
			}
			seenPl[pl.ID] = struct{}{}
			idStr := strconv.FormatInt(pl.ID, 10)
			mine := strconv.FormatInt(pl.Creator.UserID, 10) == uid
			fixed := mine && pl.SpecialType == 5
			if fixed && likedPlID == "" {
				likedPlID = idStr
			}
			ref := pluginv1.MusicPlaylistRef_builder{
				Id:          proto.String(idStr),
				Name:        proto.String(pl.Name),
				ImageUrl:    proto.String(neteaseCoverTemplate(pl.CoverImgURL)),
				Description: proto.String(pl.Description),
				Owner:       proto.String(pl.Creator.Nickname),
				TrackCount:  proto.Int32(pl.TrackCount),
				PlayCount:   proto.Int64(pl.PlayCount),
				Mine:        proto.Bool(mine),
				Saved:       proto.Bool(!mine),
				Fixed:       proto.Bool(fixed),
			}.Build()
			if mine {
				resp.MyPlaylists = append(resp.MyPlaylists, ref)
			} else {
				resp.SavedPlaylists = append(resp.SavedPlaylists, ref)
			}
		}
		if !payload.More || len(payload.Playlist) < 200 {
			break
		}
	}
	if likedPlID != "" {
		if plResp, err := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String(likedPlID)}.Build()); err == nil {
			for _, tr := range plResp.GetTracks() {
				tr.SetLiked(true)
				resp.LikedTracks = append(resp.LikedTracks, tr)
			}
		}
	}
	// Recent top played tracks (this week).
	if raw, err := p.doGetFast(ctx, "/api/v1/play/record?uid="+url.QueryEscape(uid)+"&type=1"); err == nil {
		var rec struct {
			WeekData []struct {
				Song neteaseSong `json:"song"`
			} `json:"weekData"`
		}
		if json.Unmarshal(raw, &rec) == nil {
			for i, item := range rec.WeekData {
				if i >= 30 || item.Song.ID == 0 {
					continue
				}
				resp.RecentTracks = append(resp.RecentTracks, neteaseSongToMusicTrack(item.Song))
			}
		}
	}
	return resp.Build(), nil
}

func (p *plugin) fetchNeteaseHeartTracks(ctx context.Context) ([]*pluginv1.MusicTrack, error) {
	cookie := p.resolvedCookie(ctx)
	if cookie == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
	}
	prof, ok, err := p.fetchNeteaseProfile(ctx, cookie)
	if err != nil || !ok || prof == nil || prof.GetAccountId() == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
	}
	uid := prof.GetAccountId()
	raw, err := p.doGet(ctx, "/api/user/playlist?uid="+url.QueryEscape(uid)+"&limit=50&offset=0")
	if err != nil {
		return nil, err
	}
	var plList struct {
		Playlist []struct {
			ID          int64 `json:"id"`
			SpecialType int   `json:"specialType"`
			Creator     struct {
				UserID int64 `json:"userId"`
			} `json:"creator"`
		} `json:"playlist"`
	}
	if json.Unmarshal(raw, &plList) != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "failed to load liked playlist")
	}
	var likedPID int64
	for _, pl := range plList.Playlist {
		if pl.SpecialType == 5 && strconv.FormatInt(pl.Creator.UserID, 10) == uid {
			likedPID = pl.ID
			break
		}
	}
	if likedPID == 0 {
		return nil, connect.NewError(connect.CodeUnavailable, "liked playlist not found")
	}
	plResp, err := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String(strconv.FormatInt(likedPID, 10))}.Build())
	if err != nil || len(plResp.GetTracks()) == 0 {
		return nil, connect.NewError(connect.CodeUnavailable, "add at least one liked song first")
	}
	seed := plResp.GetTracks()[rand.IntN(min(len(plResp.GetTracks()), 20))].GetId()
	intelRaw, err := p.postEAPI(ctx, "/api/playmode/intelligence/list", map[string]any{
		"songId":       seed,
		"startMusicId": seed,
		"playlistId":   strconv.FormatInt(likedPID, 10),
		"type":         "fromPlayOne",
		"count":        1,
	}, true)
	if err != nil {
		return nil, err
	}
	var intel struct {
		Data []struct {
			SongInfo *neteaseSong `json:"songInfo"`
		} `json:"data"`
	}
	if json.Unmarshal(intelRaw, &intel) != nil {
		return nil, nil
	}
	var ids []int64
	var originals []neteaseSong
	for _, item := range intel.Data {
		if item.SongInfo != nil && item.SongInfo.ID > 0 {
			ids = append(ids, item.SongInfo.ID)
			originals = append(originals, *item.SongInfo)
		}
	}
	songs := p.fetchSongDetails(ctx, ids, originals)
	out := make([]*pluginv1.MusicTrack, 0, len(songs))
	for _, s := range songs {
		out = append(out, neteaseSongToMusicTrack(s))
	}
	return out, nil
}

func (p *plugin) GetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	stationID := strings.ToUpper(strings.TrimSpace(req.GetStationId()))
	mode := "DEFAULT"
	name := "私人漫游"
	switch stationID {
	case "FAMILIAR":
		mode, name = "FAMILIAR", "熟悉的歌"
	case "EXPLORE":
		mode, name = "EXPLORE", "新发现"
	case "HEART":
		name = "心动模式"
		if tracks, err := p.fetchNeteaseHeartTracks(ctx); err == nil && len(tracks) > 0 {
			return pluginv1.GetMusicStationTracksResponse_builder{
				Station: pluginv1.MusicStationRef_builder{Id: proto.String("HEART"), Name: proto.String(name)}.Build(),
				Tracks:  tracks,
			}.Build(), nil
		}
	default:
		stationID = "DEFAULT"
	}

	const targetTracks = 15
	seenIDs := make(map[int64]struct{}, targetTracks)
	var tracks []*pluginv1.MusicTrack
	if p.resolvedCookie(ctx) != "" {
		const maxRounds = 4
		var collectedIDs []int64
		var collectedSongs []neteaseSong
		for round := range maxRounds {
			raw, err := p.postEAPI(ctx, "/api/v1/radio/get", map[string]any{"mode": mode, "limit": 5}, true)
			if err != nil {
				raw, err = p.doGet(ctx, "/api/v1/radio/get")
			}
			if err != nil {
				break
			}
			var payload struct {
				Data []neteaseSong `json:"data"`
			}
			if json.Unmarshal(raw, &payload) != nil {
				break
			}
			if len(payload.Data) == 0 {
				if round == 0 {
					// Diagnose whether NetEase personalization service is disabled in the official app.
					if setRaw, sErr := p.doGetFast(ctx, "/api/user/setting"); sErr == nil {
						var pref struct {
							Setting struct {
								PersonalServiceSetting int `json:"personalServiceSetting"`
							} `json:"setting"`
						}
						if json.Unmarshal(setRaw, &pref) == nil && pref.Setting.PersonalServiceSetting == 2 {
							return nil, connect.NewError(connect.CodeFailedPrecondition, "网易云的「个性化服务」已关闭，请在官方 App 的「设置 → 消息和隐私 → 个性化服务」中开启后重试")
						}
					}
				}
				break
			}
			added := 0
			for _, s := range payload.Data {
				if s.ID <= 0 {
					continue
				}
				if _, dup := seenIDs[s.ID]; dup {
					continue
				}
				seenIDs[s.ID] = struct{}{}
				collectedIDs = append(collectedIDs, s.ID)
				collectedSongs = append(collectedSongs, s)
				added++
			}
			if added == 0 || len(collectedIDs) >= targetTracks {
				break
			}
		}
		if len(collectedIDs) > 0 {
			for _, s := range p.fetchSongDetails(ctx, collectedIDs, collectedSongs) {
				tracks = append(tracks, neteaseSongToMusicTrack(s))
			}
		}
	}
	if len(tracks) < targetTracks {
		fallbackPID := "19723756" // 飙升榜 (DEFAULT)
		switch mode {
		case "EXPLORE":
			fallbackPID = "3779629" // 新歌榜
		case "FAMILIAR":
			fallbackPID = "3778678" // 热歌榜
		}
		if songs, err := p.fetchPlaylistTracks(ctx, fallbackPID); err == nil {
			rand.Shuffle(len(songs), func(i, j int) { songs[i], songs[j] = songs[j], songs[i] })
			for _, s := range songs {
				if len(tracks) >= targetTracks {
					break
				}
				if s.ID <= 0 {
					continue
				}
				if _, dup := seenIDs[s.ID]; dup {
					continue
				}
				seenIDs[s.ID] = struct{}{}
				tracks = append(tracks, neteaseSongToMusicTrack(s))
			}
		}
	}
	return pluginv1.GetMusicStationTracksResponse_builder{
		Station: pluginv1.MusicStationRef_builder{
			Id:   proto.String(stationID),
			Name: proto.String(name),
		}.Build(),
		Tracks: tracks,
	}.Build(), nil
}

func (p *plugin) GetMusicTrackComments(ctx context.Context, req *pluginv1.GetMusicTrackCommentsRequest) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	id := strings.TrimSpace(req.GetTrackId())
	if id == "" {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	offset := int(req.GetOffset())
	raw, err := p.doGet(ctx, fmt.Sprintf("/api/v1/resource/comments/R_SO_4_%s?limit=%d&offset=%d", url.PathEscape(id), limit, offset))
	if err != nil {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	type neComment struct {
		CommentID  int64  `json:"commentId"`
		Content    string `json:"content"`
		Time       int64  `json:"time"`
		LikedCount int32  `json:"likedCount"`
		Liked      bool   `json:"liked"`
		User       struct {
			Nickname  string `json:"nickname"`
			AvatarURL string `json:"avatarUrl"`
		} `json:"user"`
		BeReplied []struct {
			Content string `json:"content"`
			User    struct {
				Nickname string `json:"nickname"`
			} `json:"user"`
		} `json:"beReplied"`
	}
	var payload struct {
		Total       int32       `json:"total"`
		More        bool        `json:"more"`
		HotComments []neComment `json:"hotComments"`
		Comments    []neComment `json:"comments"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	seen := make(map[int64]struct{})
	buildList := func(list []neComment, section string) []*pluginv1.MusicComment {
		var res []*pluginv1.MusicComment
		for _, c := range list {
			text := strings.TrimSpace(c.Content)
			if text == "" {
				continue
			}
			if _, ok := seen[c.CommentID]; ok {
				continue
			}
			seen[c.CommentID] = struct{}{}
			if len(c.BeReplied) > 0 {
				var quotes []string
				for _, rep := range c.BeReplied {
					if rc := strings.TrimSpace(rep.Content); rc != "" {
						quotes = append(quotes, strings.TrimSpace(rep.User.Nickname)+"："+rc)
					}
				}
				if len(quotes) > 0 {
					text += "\n\n回复：" + strings.Join(quotes, "\n")
				}
			}
			res = append(res, pluginv1.MusicComment_builder{
				Id:        proto.String(strconv.FormatInt(c.CommentID, 10)),
				Author:    proto.String(c.User.Nickname),
				AvatarUrl: proto.String(neteaseCoverTemplate(c.User.AvatarURL)),
				Text:      proto.String(text),
				TimeMs:    proto.Int64(c.Time),
				Likes:     proto.Int32(c.LikedCount),
				Liked:     proto.Bool(c.Liked),
				Hot:       proto.Bool(section == "hot"),
				Section:   proto.String(section),
			}.Build())
		}
		return res
	}
	section := strings.ToLower(strings.TrimSpace(req.GetSection()))
	if section == "" || section == "overview" || section == "hot" {
		hotList := payload.HotComments
		if len(hotList) == 0 || section == "hot" {
			if hotRaw, hErr := p.doGetFast(ctx, fmt.Sprintf("/api/v1/resource/hotcomments/R_SO_4_%s?rid=%s&limit=%d&offset=%d&beforeTime=0", url.PathEscape(id), url.QueryEscape(id), limit, offset)); hErr == nil {
				var hotPayload struct {
					HotComments []neComment `json:"hotComments"`
					HasMore     bool        `json:"hasMore"`
				}
				if json.Unmarshal(hotRaw, &hotPayload) == nil && len(hotPayload.HotComments) > 0 {
					hotList = hotPayload.HotComments
					if section == "hot" {
						return pluginv1.GetMusicTrackCommentsResponse_builder{
							HotComments: buildList(hotList, "hot"),
							HasMoreHot:  proto.Bool(hotPayload.HasMore),
							Total:       proto.Int32(payload.Total),
						}.Build(), nil
					}
				}
			}
		}
		hot := buildList(hotList, "hot")
		latest := buildList(payload.Comments, "latest")
		return pluginv1.GetMusicTrackCommentsResponse_builder{
			Comments:    latest,
			HotComments: hot,
			Total:       proto.Int32(payload.Total),
			HasMore:     proto.Bool(payload.More),
		}.Build(), nil
	}
	latest := buildList(payload.Comments, "latest")
	return pluginv1.GetMusicTrackCommentsResponse_builder{
		Comments: latest,
		Total:    proto.Int32(payload.Total),
		HasMore:  proto.Bool(payload.More),
	}.Build(), nil
}

func checkNeteaseWriteCode(raw []byte) error {
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil
	}
	if res.Code == 301 || res.Code == 302 {
		return connect.NewError(connect.CodeUnauthenticated, "NetEase Cloud Music sign-in required")
	}
	if res.Code != 0 && res.Code != 200 {
		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = strings.TrimSpace(res.Msg)
		}
		return connect.Errorf(connect.CodeFailedPrecondition, "NetEase rejected request (code=%d %s)", res.Code, msg)
	}
	return nil
}

func (p *plugin) SetMusicFavorite(ctx context.Context, req *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	cookie := p.resolvedCookie(ctx)
	if cookie == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
	}
	kind := strings.ToLower(strings.TrimSpace(req.GetKind()))
	id := strings.TrimSpace(req.GetId())
	fav := req.GetFavorite()

	switch kind {
	case "track":
		likeStr := "false"
		if fav {
			likeStr = "true"
		}
		raw, err := p.postEAPI(ctx, "/api/radio/like", map[string]any{
			"alg":     "itembased",
			"trackId": id,
			"like":    likeStr,
			"time":    "3",
		}, false)
		if err != nil {
			raw, err = p.doGet(ctx, "/api/radio/like?trackId="+url.QueryEscape(id)+"&like="+likeStr)
			if err != nil {
				return nil, err
			}
		}
		if err := checkNeteaseWriteCode(raw); err != nil {
			return nil, err
		}
		p.invalidateLikedCacheForCtx(ctx)
	case "album":
		tVal := "2"
		if fav {
			tVal = "1"
		}
		raw, err := p.doGet(ctx, "/api/album/sub?id="+url.QueryEscape(id)+"&t="+tVal)
		if err != nil {
			return nil, err
		}
		if err := checkNeteaseWriteCode(raw); err != nil {
			return nil, err
		}
	case "artist":
		ep := "/api/artist/unsub?artistId="
		if fav {
			ep = "/api/artist/sub?artistId="
		}
		raw, err := p.doGet(ctx, ep+url.QueryEscape(id))
		if err != nil {
			return nil, err
		}
		if err := checkNeteaseWriteCode(raw); err != nil {
			return nil, err
		}
	case "playlist":
		tVal := "2"
		if fav {
			tVal = "1"
		}
		raw, err := p.doGet(ctx, "/api/playlist/subscribe?id="+url.QueryEscape(id)+"&t="+tVal)
		if err != nil {
			return nil, err
		}
		if err := checkNeteaseWriteCode(raw); err != nil {
			return nil, err
		}
	default:
		return nil, connect.Errorf(connect.CodeUnimplemented, "favoriting %q is not supported on NetEase", kind)
	}
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(fav)}.Build(), nil
}

func (p *plugin) invalidateLikedCacheForCtx(ctx context.Context) {
	cookie := p.resolvedCookie(ctx)
	if cookie != "" {
		if prof, ok, err := p.fetchNeteaseProfile(ctx, cookie); err == nil && ok && prof != nil && prof.GetAccountId() != "" {
			p.mu.Lock()
			delete(p.likedCaches, prof.GetAccountId())
			p.mu.Unlock()
			return
		}
	}
	p.mu.Lock()
	clear(p.likedCaches)
	p.mu.Unlock()
}

func (p *plugin) CheckMusicLiked(ctx context.Context, req *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	if len(req.GetTrackIds()) == 0 {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	cookie := p.resolvedCookie(ctx)
	if cookie == "" {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	prof, ok, err := p.fetchNeteaseProfile(ctx, cookie)
	if err != nil || !ok || prof == nil || prof.GetAccountId() == "" {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	uid := prof.GetAccountId()
	p.mu.RLock()
	cached := p.likedCaches[uid]
	p.mu.RUnlock()

	var likedSet map[string]struct{}
	if cached != nil && cached.uid == uid && time.Since(cached.at) < time.Minute {
		likedSet = cached.set
	} else {
		raw, err := p.postEAPI(ctx, "/api/song/like/get", map[string]any{"uid": uid}, false)
		if err != nil {
			raw, err = p.doGetFast(ctx, "/api/song/like/get?uid="+url.QueryEscape(uid))
		}
		if err != nil {
			return &pluginv1.CheckMusicLikedResponse{}, nil
		}
		var payload struct {
			IDs []int64 `json:"ids"`
		}
		if json.Unmarshal(raw, &payload) != nil {
			return &pluginv1.CheckMusicLikedResponse{}, nil
		}
		ids := make([]string, 0, len(payload.IDs))
		likedSet = make(map[string]struct{}, len(payload.IDs))
		for _, id := range payload.IDs {
			s := strconv.FormatInt(id, 10)
			ids = append(ids, s)
			likedSet[s] = struct{}{}
		}
		p.mu.Lock()
		if p.likedCaches == nil {
			p.likedCaches = make(map[string]*neteaseLikedCache)
		}
		if len(p.likedCaches) >= 64 {
			clear(p.likedCaches)
		}
		p.likedCaches[uid] = &neteaseLikedCache{uid: uid, ids: ids, set: likedSet, at: time.Now()}
		p.mu.Unlock()
	}
	out := make(map[string]bool, len(req.GetTrackIds()))
	for _, tid := range req.GetTrackIds() {
		if _, ok := likedSet[tid]; ok {
			out[tid] = true
		}
	}
	return pluginv1.CheckMusicLikedResponse_builder{Liked: out}.Build(), nil
}

func (p *plugin) ManageMusicPlaylist(ctx context.Context, req *pluginv1.ManageMusicPlaylistRequest) (*pluginv1.ManageMusicPlaylistResponse, error) {
	if p.resolvedCookie(ctx) == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
	}
	action := strings.ToLower(strings.TrimSpace(req.GetAction()))
	switch action {
	case "create":
		name := strings.TrimSpace(req.GetName())
		if name == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist name")
		}
		raw, err := p.doGet(ctx, "/api/playlist/create?name="+url.QueryEscape(name))
		if err != nil {
			return nil, err
		}
		if err := checkNeteaseWriteCode(raw); err != nil {
			return nil, err
		}
		var payload struct {
			ID int64 `json:"id"`
		}
		_ = json.Unmarshal(raw, &payload)
		if payload.ID <= 0 {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "NetEase did not return a created playlist ID")
		}
		return pluginv1.ManageMusicPlaylistResponse_builder{
			Playlist: pluginv1.MusicPlaylistRef_builder{
				Id:   proto.String(strconv.FormatInt(payload.ID, 10)),
				Name: proto.String(name),
				Mine: proto.Bool(true),
			}.Build(),
		}.Build(), nil

	case "rename":
		id := strings.TrimSpace(req.GetPlaylistId())
		name := strings.TrimSpace(req.GetName())
		if id == "" || name == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or name")
		}
		raw, err := p.doGet(ctx, "/api/playlist/update/name?id="+url.QueryEscape(id)+"&name="+url.QueryEscape(name))
		if err != nil {
			return nil, err
		}
		if err := checkNeteaseWriteCode(raw); err != nil {
			return nil, err
		}
		return pluginv1.ManageMusicPlaylistResponse_builder{
			Playlist: pluginv1.MusicPlaylistRef_builder{
				Id:   proto.String(id),
				Name: proto.String(name),
				Mine: proto.Bool(true),
			}.Build(),
		}.Build(), nil

	case "delete":
		id := strings.TrimSpace(req.GetPlaylistId())
		if id == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
		}
		raw, err := p.doGet(ctx, "/api/playlist/remove?ids=["+url.QueryEscape(id)+"]")
		if err != nil {
			return nil, err
		}
		if err := checkNeteaseWriteCode(raw); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	case "add_tracks", "remove_tracks":
		id := strings.TrimSpace(req.GetPlaylistId())
		if id == "" || len(req.GetTrackIds()) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or track_ids")
		}
		op := "add"
		if action == "remove_tracks" {
			op = "del"
		}
		cookie := p.resolvedCookie(ctx)
		csrf := parseCookieMap(cookie)["__csrf"]
		submit := func(trackIDs []string) (int, error) {
			form := url.Values{
				"op":       {op},
				"pid":      {id},
				"imme":     {"true"},
				"trackIds": {"[" + strings.Join(trackIDs, ",") + "]"},
			}
			if csrf != "" {
				form.Set("csrf_token", csrf)
			}
			raw, _, err := p.postAPIForm(ctx, "/api/playlist/manipulate/tracks", form, cookie)
			if err != nil {
				return 0, err
			}
			var res struct {
				Code int `json:"code"`
			}
			_ = json.Unmarshal(raw, &res)
			return res.Code, nil
		}
		code, err := submit(req.GetTrackIds())
		if err != nil {
			return nil, err
		}
		if op == "add" && code == 502 && len(req.GetTrackIds()) > 1 {
			// A duplicate rejects the whole batch; filter out tracks already present and retry missing ones.
			if plResp, perr := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String(id)}.Build()); perr == nil {
				present := make(map[string]struct{}, len(plResp.GetTracks()))
				for _, tr := range plResp.GetTracks() {
					present[tr.GetId()] = struct{}{}
				}
				var missing []string
				for _, tid := range req.GetTrackIds() {
					if _, ok := present[tid]; !ok {
						missing = append(missing, tid)
					}
				}
				if len(missing) > 0 && len(missing) < len(req.GetTrackIds()) {
					code, err = submit(missing)
					if err != nil {
						return nil, err
					}
				}
			}
		}
		if code == 301 || code == 302 {
			return nil, connect.NewError(connect.CodeUnauthenticated, "NetEase Cloud Music sign-in required")
		}
		if code != 0 && code != 200 && code != 502 {
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "NetEase playlist %s failed (code %d)", op, code)
		}
		p.invalidateLikedCacheForCtx(ctx)
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported playlist action %q", action)
	}
}

func (p *plugin) PostMusicComment(ctx context.Context, req *pluginv1.PostMusicCommentRequest) (*pluginv1.PostMusicCommentResponse, error) {
	if p.resolvedCookie(ctx) == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
	}
	id := strings.TrimSpace(req.GetTrackId())
	text := strings.TrimSpace(req.GetText())
	if id == "" || text == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing track_id or text")
	}
	raw, err := p.doGet(ctx, "/api/resource/comments/add?threadId=R_SO_4_"+url.QueryEscape(id)+"&content="+url.QueryEscape(text))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code    int    `json:"code"`
		Message string `json:"msg"`
		Comment struct {
			CommentID int64  `json:"commentId"`
			Content   string `json:"content"`
			Time      int64  `json:"time"`
			User      struct {
				Nickname  string `json:"nickname"`
				AvatarURL string `json:"avatarUrl"`
			} `json:"user"`
		} `json:"comment"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("parse netease comment response: %w", err)
	}
	if payload.Code != 0 && payload.Code != 200 {
		if payload.Code == 301 {
			return nil, connect.NewError(connect.CodeUnauthenticated, "NetEase sign-in required")
		}
		msg := strings.TrimSpace(payload.Message)
		if msg == "" {
			msg = fmt.Sprintf("NetEase rejected comment (code %d)", payload.Code)
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, msg)
	}
	author := payload.Comment.User.Nickname
	if author == "" {
		author = "Me"
	}
	content := payload.Comment.Content
	if content == "" {
		content = text
	}
	return pluginv1.PostMusicCommentResponse_builder{
		Comment: pluginv1.MusicComment_builder{
			Id:        proto.String(strconv.FormatInt(payload.Comment.CommentID, 10)),
			Author:    proto.String(author),
			AvatarUrl: proto.String(neteaseCoverTemplate(payload.Comment.User.AvatarURL)),
			Text:      proto.String(content),
			TimeMs:    proto.Int64(payload.Comment.Time),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) LikeMusicComment(ctx context.Context, req *pluginv1.LikeMusicCommentRequest) (*pluginv1.LikeMusicCommentResponse, error) {
	if p.resolvedCookie(ctx) == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to NetEase Cloud Music first")
	}
	ep := "/api/v1/comment/unlike"
	if req.GetLike() {
		ep = "/api/v1/comment/like"
	}
	raw, err := p.doGet(ctx, ep+"?threadId=R_SO_4_"+url.QueryEscape(req.GetTrackId())+"&cid="+url.QueryEscape(req.GetCommentId()))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code int `json:"code"`
	}
	if json.Unmarshal(raw, &payload) == nil && payload.Code != 0 && payload.Code != 200 {
		if payload.Code == 301 {
			return nil, connect.NewError(connect.CodeUnauthenticated, "NetEase sign-in required")
		}
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "NetEase rejected comment like (code %d)", payload.Code)
	}
	return pluginv1.LikeMusicCommentResponse_builder{Liked: proto.Bool(req.GetLike())}.Build(), nil
}

func isNeteaseAudioHost(rawURL string) (string, bool) {
	u := neteaseHTTPS(rawURL)
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme != "https" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "music.126.net" || strings.HasSuffix(host, ".music.126.net") {
		return parsed.String(), true
	}
	return "", false
}

func (p *plugin) GetMusicStream(ctx context.Context, req *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	id := strings.TrimSpace(req.GetTrackId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing track_id")
	}
	level := "exhigh"
	switch strings.ToLower(strings.TrimSpace(req.GetQuality())) {
	case "standard":
		level = "standard"
	case "high":
		level = "exhigh"
	case "lossless":
		level = "lossless"
	case "hires":
		level = "hires"
	default:
		p.mu.RLock()
		if p.cfg.PreferredQuality != "" {
			level = p.cfg.PreferredQuality
		}
		p.mu.RUnlock()
	}

	encodeType := "mp3"
	if level == "lossless" || level == "hires" {
		encodeType = "flac"
	}

	type neteaseAudioItem struct {
		ID            int64           `json:"id"`
		Code          int             `json:"code"`
		URL           string          `json:"url"`
		BR            int32           `json:"br"`
		Type          string          `json:"type"`
		Level         string          `json:"level"`
		FreeTrialInfo json.RawMessage `json:"freeTrialInfo"`
	}
	parseStream := func(raw []byte) (*pluginv1.GetMusicStreamResponse, bool, bool) {
		var payload struct {
			Data []neteaseAudioItem `json:"data"`
		}
		if json.Unmarshal(raw, &payload) != nil || len(payload.Data) == 0 {
			return nil, false, false
		}
		d := payload.Data[0]
		if d.Code != 0 && d.Code != 200 {
			return nil, false, false
		}
		// Reject 30s VIP trial previews rather than silently playing a clipped preview.
		ft := strings.TrimSpace(string(d.FreeTrialInfo))
		if ft != "" && ft != "null" {
			return nil, false, true
		}
		audioURL, ok := isNeteaseAudioHost(d.URL)
		if !ok {
			return nil, false, false
		}
		ext := strings.ToLower(strings.TrimSpace(d.Type))
		if ext == "" {
			ext = "mp3"
		}
		kbps := d.BR / 1000
		label := fmt.Sprintf("NetEase %dkbps", kbps)
		if ext == "flac" || d.Level == "lossless" || d.Level == "hires" {
			label = "NetEase FLAC"
		}
		q := d.Level
		if q == "" {
			q = "high"
		}
		return pluginv1.GetMusicStreamResponse_builder{
			Url:         proto.String(audioURL),
			Format:      proto.String(ext),
			Quality:     proto.String(q),
			BitrateKbps: proto.Int32(kbps),
			SourceName:  proto.String(label),
			Headers:     map[string]string{"Referer": "https://music.163.com/"},
		}.Build(), true, false
	}

	// 1. Prefer desktop EAPI /api/song/enhance/player/url/v1 with -460 delayed retry.
	var sawTrial bool
	if raw, err := p.postEAPI(ctx, "/api/song/enhance/player/url/v1", map[string]any{
		"ids":        "[" + id + "]",
		"level":      level,
		"encodeType": encodeType,
	}, true); err == nil {
		if resp, ok, trial := parseStream(raw); ok {
			return resp, nil
		} else if trial {
			sawTrial = true
		}
	} else {
		var apiErr *neteaseAPIError
		if errors.As(err, &apiErr) && (apiErr.Code == 460 || apiErr.Code == -460) {
			return nil, connect.Errorf(connect.CodeResourceExhausted, "网易云暂时拒绝了播放请求（%d），请稍后再试", apiErr.Code)
		}
	}
	if sawTrial {
		return nil, connect.NewError(connect.CodePermissionDenied, "当前账号无完整播放权限（仅试听片段），请登录网易云 VIP 账号")
	}

	// 2. Fallback to classic GET /api/song/enhance/player/url (also used by mock tests).
	raw, err := p.doGet(ctx, "/api/song/enhance/player/url?ids=["+url.QueryEscape(id)+"]&br=320000")
	if err != nil {
		return nil, err
	}
	if resp, ok, trial := parseStream(raw); ok {
		return resp, nil
	} else if trial {
		return nil, connect.NewError(connect.CodePermissionDenied, "当前账号无完整播放权限（仅试听片段），请登录网易云 VIP 账号")
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no playable stream for %s", id)
}

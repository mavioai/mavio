package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// ============================================================================
// MusicPlatformService (QQ Music rich streaming endpoints)
// ============================================================================

func qqAlbumCoverTemplate(mid string) string {
	if mid == "" {
		return ""
	}
	return "https://y.gtimg.cn/music/photo_new/T002R{size}x{size}M000" + mid + ".jpg"
}

func qqArtistAvatarTemplate(mid string) string {
	if mid == "" {
		return ""
	}
	return "https://y.gtimg.cn/music/photo_new/T001R{size}x{size}M000" + mid + ".jpg"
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
			SavePlaylist:    proto.Bool(false),
			ManagePlaylists: proto.Bool(true),
			PostComment:     proto.Bool(true),
			LikeComment:     proto.Bool(true),
			Stream:          proto.Bool(true),
			MusicVideo:      proto.Bool(true),
			RequestHeaders: []*pluginv1.MusicHeaderRule{
				pluginv1.MusicHeaderRule_builder{
					Hosts: []string{
						"*.stream.qqmusic.qq.com",
						"stream.qqmusic.qq.com",
						"*.tc.qq.com",
						"*.vod2.myqcloud.com",
						"ugcbsy.qq.com",
						"*.y.qq.com",
						"y.qq.com",
					},
					Kinds: []string{"audio", "video"},
					Headers: map[string]string{
						"Referer":    "https://y.qq.com/",
						"User-Agent": "Mozilla/5.0",
					},
				}.Build(),
			},
		}.Build(),
	}.Build(), nil
}

func qqToMusicTrack(s qqSong) *pluginv1.MusicTrack {
	artists := make([]*pluginv1.MusicArtistRef, 0, len(s.Singer))
	for _, a := range s.Singer {
		if a.Name == "" {
			continue
		}
		artists = append(artists, pluginv1.MusicArtistRef_builder{
			Id:       proto.String(a.MID),
			Name:     proto.String(a.Name),
			ImageUrl: proto.String(qqArtistAvatarTemplate(a.MID)),
		}.Build())
	}
	cov := qqAlbumCoverTemplate(s.Album.MID)
	var alb *pluginv1.MusicAlbumRef
	if s.Album.Name != "" || s.Album.MID != "" {
		alb = pluginv1.MusicAlbumRef_builder{
			Id:       proto.String(s.Album.MID),
			Name:     proto.String(s.Album.Name),
			ImageUrl: proto.String(cov),
		}.Build()
	}
	tb := pluginv1.MusicTrack_builder{
		Id:         proto.String(s.MID),
		Title:      proto.String(s.displayName()),
		Artists:    artists,
		Album:      alb,
		DurationMs: proto.Int64(int64(s.Interval) * 1000),
		CoverUrl:   proto.String(cov),
		Year:       proto.Int32(int32(parseYear(s.TimePub))),
	}
	if vid := s.mvVID(); vid != "" {
		tb.MvId = proto.String(vid)
	}
	return tb.Build()
}

func qqHTTPS(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

func (p *plugin) buildQQComm(cred qqCredential) map[string]any {
	comm := map[string]any{
		"ct":          24,
		"cv":          4747474,
		"format":      "json",
		"platform":    "yqq.json",
		"needNewCode": 1,
	}
	if cred.UIN != "" {
		comm["uin"] = cred.UIN
		comm["qq"] = cred.UIN
	}
	if cred.MusicKey != "" {
		comm["authst"] = cred.MusicKey
		gtk := qqGTK(cred.MusicKey)
		comm["g_tk"] = gtk
		comm["g_tk_new_20200303"] = gtk
	}
	switch cred.LoginType {
	case "wechat":
		comm["tmeLoginType"] = 1
	case "qq":
		comm["tmeLoginType"] = 2
	}
	return comm
}

func (p *plugin) postMusicuAuthed(ctx context.Context, body map[string]any) ([]byte, error) {
	cred := p.resolvedCred(ctx)
	if _, hasComm := body["comm"]; !hasComm {
		body["comm"] = p.buildQQComm(cred)
	}
	return p.postMusicuWithCookie(ctx, body, cred.Cookie)
}

// qqZZCSign computes QQ Music's standard zzc request signature for musics.fcg.
func qqZZCSign(payload []byte) string {
	part1Idx := [...]int{23, 14, 6, 36, 16, 7, 19}
	part2Idx := [...]int{16, 1, 32, 12, 19, 27, 8, 5}
	scramble := [...]byte{89, 39, 179, 150, 218, 82, 58, 252, 177, 52, 186, 123, 120, 64, 242, 133, 143, 161, 121, 179}

	sum := sha1.Sum(payload)
	hexUpper := strings.ToUpper(hex.EncodeToString(sum[:]))

	var b strings.Builder
	b.Grow(64)
	b.WriteString("zzc")
	for _, i := range part1Idx {
		b.WriteByte(hexUpper[i])
	}
	var scrambled [20]byte
	for i, s := range scramble {
		scrambled[i] = s ^ sum[i]
	}
	b64 := base64.StdEncoding.EncodeToString(scrambled[:])
	for i := range len(b64) {
		switch b64[i] {
		case '/', '\\', '+', '=':
		default:
			b.WriteByte(b64[i])
		}
	}
	for _, i := range part2Idx {
		b.WriteByte(hexUpper[i])
	}
	return strings.ToLower(b.String())
}

func (p *plugin) postMusicsSigned(ctx context.Context, body map[string]any) ([]byte, error) {
	cred := p.resolvedCred(ctx)
	if _, hasComm := body["comm"]; !hasComm {
		body["comm"] = p.buildQQComm(cred)
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	sign := qqZZCSign(rawBody)
	apiBase, _ := p.bases()
	endpoint := fmt.Sprintf("%s/cgi-bin/musics.fcg?_=%d&sign=%s", apiBase, time.Now().UnixMilli(), url.QueryEscape(sign))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("Origin", "https://y.qq.com")
	req.Header.Set("User-Agent", qqBrowserUA)
	if cred.Cookie != "" {
		req.Header.Set("Cookie", cred.Cookie)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qqmusic signed status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func (p *plugin) getLyricBase(ctx context.Context, endpoint string) ([]byte, error) {
	_, lyricBase := p.bases()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, lyricBase+endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("User-Agent", qqBrowserUA)
	if c := p.resolvedCred(ctx).Cookie; c != "" {
		req.Header.Set("Cookie", c)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qq status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func (p *plugin) fetchQQPersonalHome(ctx context.Context, cred qqCredential) (daily []*pluginv1.MusicTrack, recPlaylists []*pluginv1.MusicPlaylistRef) {
	if cred.UIN == "" || cred.MusicKey == "" {
		return nil, nil
	}
	loginType := 2
	if cred.LoginType == "wechat" {
		loginType = 1
	}
	fctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	raw, err := p.postMusicuWithCookie(fctx, map[string]any{
		"comm": map[string]any{
			"ct":           20,
			"cv":           13020008,
			"qq":           cred.UIN,
			"authst":       cred.MusicKey,
			"tmeLoginType": loginType,
		},
		"req_0": map[string]any{
			"module": "music.recommend.RecommendFeed",
			"method": "get_recommend_feed",
			"param":  map[string]any{"direction": 0, "page": 1, "s_num": 0, "v_cache": []any{}},
		},
	}, cred.Cookie)
	if err != nil {
		return nil, nil
	}
	var feed struct {
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				RetCode int `json:"retcode"`
				VShelf  []struct {
					VNiche []struct {
						VCard []struct {
							ID       json.RawMessage `json:"id"`
							Title    string          `json:"title"`
							Cover    string          `json:"cover"`
							Type     int             `json:"type"`
							SubType  int             `json:"subtype"`
							JumpType int             `json:"jumptype"`
							Time     int64           `json:"time"`
						} `json:"v_card"`
					} `json:"v_niche"`
				} `json:"v_shelf"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if json.Unmarshal(raw, &feed) != nil || feed.Req0.Code != 0 || feed.Req0.Data.RetCode != 0 {
		return nil, nil
	}
	chinaDay := func(sec int64) int64 { return (sec + 8*3600) / 86400 }
	today := chinaDay(time.Now().Unix())
	seenPl := make(map[string]struct{})
	var dailyID int64
	for _, shelf := range feed.Req0.Data.VShelf {
		for _, niche := range shelf.VNiche {
			for _, card := range niche.VCard {
				idStr := strings.Trim(strings.TrimSpace(string(card.ID)), `"`)
				idNum, err := strconv.ParseInt(idStr, 10, 64)
				if err != nil || idNum <= 0 {
					continue
				}
				if card.Type == 500 && card.SubType == 510 && card.JumpType == 10014 && chinaDay(card.Time) == today {
					dailyID = idNum
				} else if card.Type == 500 && card.SubType == 0 && card.JumpType == 10014 {
					if _, dup := seenPl[idStr]; !dup {
						seenPl[idStr] = struct{}{}
						recPlaylists = append(recPlaylists, pluginv1.MusicPlaylistRef_builder{
							Id:       proto.String(idStr),
							Name:     proto.String(card.Title),
							ImageUrl: proto.String(qqHTTPS(card.Cover)),
						}.Build())
					}
				}
			}
		}
	}
	if dailyID > 0 {
		dRaw, derr := p.postMusicuAuthed(fctx, map[string]any{
			"req_0": map[string]any{
				"module": "music.srfDissInfo.DissInfo",
				"method": "CgiGetDiss",
				"param": map[string]any{
					"disstid":    dailyID,
					"dirid":      0,
					"tag":        1,
					"song_begin": 0,
					"song_num":   50,
				},
			},
		})
		if derr == nil {
			var dp struct {
				Req0 struct {
					Code int `json:"code"`
					Data struct {
						SongList []qqSong `json:"songlist"`
					} `json:"data"`
				} `json:"req_0"`
			}
			if json.Unmarshal(dRaw, &dp) == nil && dp.Req0.Code == 0 {
				for _, s := range dp.Req0.Data.SongList {
					if s.MID != "" {
						daily = append(daily, qqToMusicTrack(s))
					}
				}
			}
		}
	}
	return daily, recPlaylists
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	cred := p.resolvedCred(ctx)
	personalDaily, personalPlaylists := p.fetchQQPersonalHome(ctx, cred)

	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"hotSongs": map[string]any{
			"module": "musicToplist.ToplistInfoServer",
			"method": "GetDetail",
			"param":  map[string]any{"topId": 26, "offset": 0, "num": 20},
		},
		"popSongs": map[string]any{
			"module": "musicToplist.ToplistInfoServer",
			"method": "GetDetail",
			"param":  map[string]any{"topId": 4, "offset": 0, "num": 15},
		},
		"playlists": map[string]any{
			"module": "playlist.HotRecommendServer",
			"method": "get_new_hot_recommend",
			"param":  map[string]any{"cmd": 0, "page": 0, "size": 15},
		},
		"newAlbums": map[string]any{
			"module": "newalbum.NewAlbumServer",
			"method": "get_new_album_info",
			"param":  map[string]any{"area": 1, "sin": 0, "num": 15},
		},
	})
	if err != nil {
		return &pluginv1.GetMusicHomeResponse{}, nil
	}

	var payload struct {
		HotSongs struct {
			Data struct {
				SongInfoList []qqSong `json:"songInfoList"`
			} `json:"data"`
		} `json:"hotSongs"`
		PopSongs struct {
			Data struct {
				SongInfoList []qqSong `json:"songInfoList"`
			} `json:"data"`
		} `json:"popSongs"`
		Playlists struct {
			Data struct {
				VHot []struct {
					ContentID int64  `json:"content_id"`
					Title     string `json:"title"`
					Cover     string `json:"cover"`
					Username  string `json:"username"`
					ListenNum int64  `json:"listen_num"`
				} `json:"v_hot"`
			} `json:"data"`
		} `json:"playlists"`
		NewAlbums struct {
			Data struct {
				Albums []struct {
					MID         string `json:"mid"`
					Name        string `json:"name"`
					ReleaseTime string `json:"release_time"`
					Singers     []struct {
						MID  string `json:"mid"`
						Name string `json:"name"`
					} `json:"singers"`
				} `json:"albums"`
			} `json:"data"`
		} `json:"newAlbums"`
	}
	_ = json.Unmarshal(raw, &payload)

	var sections []*pluginv1.MusicSection

	// 1. Daily Picks: real personalized daily recommendations when signed in, else Pop/Hot picks.
	var dailyTracks []*pluginv1.MusicTrack
	if len(personalDaily) > 0 {
		dailyTracks = personalDaily
	} else {
		dailySrc := payload.PopSongs.Data.SongInfoList
		if len(dailySrc) == 0 {
			dailySrc = payload.HotSongs.Data.SongInfoList
		}
		dailyTracks = make([]*pluginv1.MusicTrack, 0, len(dailySrc))
		for _, s := range dailySrc {
			dailyTracks = append(dailyTracks, qqToMusicTrack(s))
		}
	}
	if len(dailyTracks) > 0 {
		title := "QQ Music Daily Picks"
		sub := "Trending picks refreshed for you"
		if len(personalDaily) > 0 {
			sub = "Today's personalized recommendations"
		}
		if zh {
			title = "QQ 音乐每日精选"
			sub = "结合流行趋势与你的口味精选"
			if len(personalDaily) > 0 {
				title = "QQ 音乐每日推荐"
				sub = "根据你的听歌口味每日更新"
			}
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:       proto.String("qq_daily"),
			Title:    proto.String(title),
			Subtitle: proto.String(sub),
			Kind:     proto.String("daily_picks"),
			Tracks:   dailyTracks,
		}.Build())
	}

	if len(personalPlaylists) > 0 {
		title := "Recommended for You"
		if zh {
			title = "QQ 音乐为你推荐"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:        proto.String("qq_personal_playlists"),
			Title:     proto.String(title),
			Kind:      proto.String("playlists"),
			Playlists: personalPlaylists,
		}.Build())
	}

	// 2. Featured Playlists
	if len(payload.Playlists.Data.VHot) > 0 {
		pls := make([]*pluginv1.MusicPlaylistRef, 0, len(payload.Playlists.Data.VHot))
		for _, pl := range payload.Playlists.Data.VHot {
			if pl.ContentID == 0 {
				continue
			}
			pls = append(pls, pluginv1.MusicPlaylistRef_builder{
				Id:        proto.String(strconv.FormatInt(pl.ContentID, 10)),
				Name:      proto.String(pl.Title),
				ImageUrl:  proto.String(qqHTTPS(pl.Cover)),
				Owner:     proto.String(pl.Username),
				PlayCount: proto.Int64(pl.ListenNum),
			}.Build())
		}
		if len(pls) > 0 {
			title := "QQ Music Featured Playlists"
			if zh {
				title = "QQ 音乐推荐歌单"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:        proto.String("qq_featured_playlists"),
				Title:     proto.String(title),
				Kind:      proto.String("playlists"),
				Playlists: pls,
				MorePage:  proto.String("playlists"),
			}.Build())
		}
	}

	// 3. New Albums
	if len(payload.NewAlbums.Data.Albums) > 0 {
		albs := make([]*pluginv1.MusicAlbumRef, 0, len(payload.NewAlbums.Data.Albums))
		for _, a := range payload.NewAlbums.Data.Albums {
			if a.MID == "" {
				continue
			}
			arts := make([]*pluginv1.MusicArtistRef, 0, len(a.Singers))
			for _, sg := range a.Singers {
				arts = append(arts, pluginv1.MusicArtistRef_builder{
					Id:   proto.String(sg.MID),
					Name: proto.String(sg.Name),
				}.Build())
			}
			albs = append(albs, pluginv1.MusicAlbumRef_builder{
				Id:       proto.String(a.MID),
				Name:     proto.String(a.Name),
				ImageUrl: proto.String(qqAlbumCoverTemplate(a.MID)),
				Artists:  arts,
				Released: proto.String(a.ReleaseTime),
			}.Build())
		}
		if len(albs) > 0 {
			title := "QQ Music New Albums"
			if zh {
				title = "QQ 音乐新碟上架"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:       proto.String("qq_new_albums"),
				Title:    proto.String(title),
				Kind:     proto.String("albums"),
				Albums:   albs,
				MorePage: proto.String("new_albums"),
			}.Build())
		}
	}

	// 4. Radio Stations (including real Personal FM when signed in)
	stTitle := "QQ Music Radio"
	stFMName, stFMDesc := "Personal FM", "Personalized endless radio from QQ Music"
	stHotName, stHotDesc := "Hot Pop Radio", "Non-stop popular hits from QQ Music"
	stNewName, stNewDesc := "Fresh Releases Radio", "Latest trending new songs"
	if zh {
		stTitle = "QQ 音乐电台"
		stFMName, stFMDesc = "QQ 音乐私人 FM", "根据你的听歌口味持续推荐"
		stHotName, stHotDesc = "热歌随心听", "连播 QQ 音乐当下最热单曲"
		stNewName, stNewDesc = "新歌速递电台", "不断发现华语与全球新歌"
	}
	var hotCover, popCover string
	if len(payload.HotSongs.Data.SongInfoList) > 0 {
		hotCover = qqAlbumCoverTemplate(payload.HotSongs.Data.SongInfoList[0].Album.MID)
	}
	if len(payload.PopSongs.Data.SongInfoList) > 0 {
		popCover = qqAlbumCoverTemplate(payload.PopSongs.Data.SongInfoList[0].Album.MID)
	}
	stations := []*pluginv1.MusicStationRef{
		pluginv1.MusicStationRef_builder{Id: proto.String("personal-fm"), Name: proto.String(stFMName), Description: proto.String(stFMDesc), ImageUrl: proto.String(hotCover)}.Build(),
		pluginv1.MusicStationRef_builder{Id: proto.String("qq_radio_hot"), Name: proto.String(stHotName), Description: proto.String(stHotDesc), ImageUrl: proto.String(hotCover)}.Build(),
		pluginv1.MusicStationRef_builder{Id: proto.String("qq_radio_new"), Name: proto.String(stNewName), Description: proto.String(stNewDesc), ImageUrl: proto.String(popCover)}.Build(),
	}
	sections = append(sections, pluginv1.MusicSection_builder{
		Id:       proto.String("qq_stations"),
		Title:    proto.String(stTitle),
		Kind:     proto.String("stations"),
		Stations: stations,
	}.Build())

	// 5. Explore Channels (Browse links)
	chTitle := "QQ Music Channels"
	chCharts, chChartsSub := "Official Charts", "All QQ Music song charts & rankings"
	chPlaylists, chPlaylistsSub := "Playlist Square", "Curated playlists across moods & genres"
	chAlbums, chAlbumsSub := "New Releases", "Latest Chinese & Western album drops"
	chArtists, chArtistsSub := "Popular Artists", "Trending singers on QQ Music"
	chHot, chHotSub := "Top Hits", "Top 50 hottest songs right now"
	if zh {
		chTitle = "QQ 音乐精选频道"
		chCharts, chChartsSub = "官方排行榜", "QQ 音乐全部巅峰榜与地区榜"
		chPlaylists, chPlaylistsSub = "歌单广场", "官方精选与热门主题歌单"
		chAlbums, chAlbumsSub = "新碟首发", "华语与欧美最新发行专辑"
		chArtists, chArtistsSub = "热门歌手", "人气华语及全球音乐人"
		chHot, chHotSub = "热歌精选", "QQ 音乐热歌榜前 50 首"
	}
	sections = append(sections, pluginv1.MusicSection_builder{
		Id:    proto.String("qq_channels"),
		Title: proto.String(chTitle),
		Kind:  proto.String("links"),
		Links: []*pluginv1.MusicLink{
			pluginv1.MusicLink_builder{Title: proto.String(chCharts), Subtitle: proto.String(chChartsSub), ImageUrl: proto.String(hotCover), Page: proto.String("charts")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chPlaylists), Subtitle: proto.String(chPlaylistsSub), ImageUrl: proto.String(hotCover), Page: proto.String("playlists")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chAlbums), Subtitle: proto.String(chAlbumsSub), ImageUrl: proto.String(popCover), Page: proto.String("new_albums")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chArtists), Subtitle: proto.String(chArtistsSub), ImageUrl: proto.String(hotCover), Page: proto.String("hot_artists")}.Build(),
			pluginv1.MusicLink_builder{Title: proto.String(chHot), Subtitle: proto.String(chHotSub), ImageUrl: proto.String(popCover), Page: proto.String("hot_songs")}.Build(),
		},
	}.Build())

	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) GetMusicBrowse(ctx context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	page := strings.TrimSpace(req.GetPage())
	switch page {
	case "charts":
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"comm": map[string]any{"ct": 24, "cv": 0},
			"req_0": map[string]any{
				"module": "musicToplist.ToplistInfoServer",
				"method": "GetAll",
				"param":  map[string]any{},
			},
		})
		if err != nil {
			return nil, err
		}
		var payload struct {
			Req0 struct {
				Data struct {
					Group []struct {
						Toplist []struct {
							TopID           int64  `json:"topId"`
							RecType         int    `json:"recType"`
							Title           string `json:"title"`
							Intro           string `json:"intro"`
							TotalNum        int32  `json:"totalNum"`
							HeadPicURL      string `json:"headPicUrl"`
							FrontPicURL     string `json:"frontPicUrl"`
							MusichallPicURL string `json:"musichallPicUrl"`
						} `json:"toplist"`
					} `json:"group"`
				} `json:"data"`
			} `json:"req_0"`
		}
		_ = json.Unmarshal(raw, &payload)
		var pls []*pluginv1.MusicPlaylistRef
		for _, g := range payload.Req0.Data.Group {
			for _, item := range g.Toplist {
				if item.RecType != 10005 || item.TopID <= 0 {
					continue
				}
				pic := item.HeadPicURL
				if pic == "" {
					pic = item.FrontPicURL
				}
				if pic == "" {
					pic = item.MusichallPicURL
				}
				pls = append(pls, pluginv1.MusicPlaylistRef_builder{
					Id:          proto.String("chart:" + strconv.FormatInt(item.TopID, 10)),
					Name:        proto.String(item.Title),
					ImageUrl:    proto.String(qqHTTPS(pic)),
					Description: proto.String(item.Intro),
					TrackCount:  proto.Int32(item.TotalNum),
				}.Build())
			}
		}
		title := "QQ Music Charts"
		if zh {
			title = "QQ 音乐排行榜"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{
					Id:        proto.String("qq_browse_charts"),
					Title:     proto.String(title),
					Kind:      proto.String("playlists"),
					Playlists: pls,
				}.Build(),
			},
		}.Build(), nil

	case "playlists":
		var pls []*pluginv1.MusicPlaylistRef
		if raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req_0": map[string]any{
				"module": "music.playlist.PlaylistSquare",
				"method": "GetRecommendFeed",
				"param":  map[string]any{"From": 0, "Size": 60},
			},
		}); err == nil {
			var sq struct {
				Req0 struct {
					Code int `json:"code"`
					Data struct {
						List []struct {
							Playlist struct {
								Basic struct {
									TID     int64  `json:"tid"`
									Title   string `json:"title"`
									Desc    string `json:"desc"`
									SongCnt int32  `json:"song_cnt"`
									Cover   struct {
										DefaultURL string `json:"default_url"`
										BigURL     string `json:"big_url"`
										MediumURL  string `json:"medium_url"`
									} `json:"cover"`
									Creator struct {
										Nick string `json:"nick"`
									} `json:"creator"`
								} `json:"basic"`
							} `json:"Playlist"`
						} `json:"List"`
					} `json:"data"`
				} `json:"req_0"`
			}
			if json.Unmarshal(raw, &sq) == nil && sq.Req0.Code == 0 {
				for _, entry := range sq.Req0.Data.List {
					b := entry.Playlist.Basic
					if b.TID <= 0 {
						continue
					}
					cov := b.Cover.DefaultURL
					if cov == "" {
						cov = b.Cover.BigURL
					}
					if cov == "" {
						cov = b.Cover.MediumURL
					}
					pls = append(pls, pluginv1.MusicPlaylistRef_builder{
						Id:          proto.String(strconv.FormatInt(b.TID, 10)),
						Name:        proto.String(b.Title),
						ImageUrl:    proto.String(qqHTTPS(cov)),
						Description: proto.String(b.Desc),
						Owner:       proto.String(b.Creator.Nick),
						TrackCount:  proto.Int32(b.SongCnt),
					}.Build())
				}
			}
		}
		if len(pls) == 0 {
			raw, err := p.postMusicuAuthed(ctx, map[string]any{
				"playlists": map[string]any{
					"module": "playlist.HotRecommendServer",
					"method": "get_new_hot_recommend",
					"param":  map[string]any{"cmd": 0, "page": 0, "size": 40},
				},
			})
			if err != nil {
				return nil, err
			}
			var payload struct {
				Playlists struct {
					Data struct {
						VHot []struct {
							ContentID int64  `json:"content_id"`
							Title     string `json:"title"`
							Cover     string `json:"cover"`
							Username  string `json:"username"`
							ListenNum int64  `json:"listen_num"`
						} `json:"v_hot"`
					} `json:"data"`
				} `json:"playlists"`
			}
			_ = json.Unmarshal(raw, &payload)
			for _, pl := range payload.Playlists.Data.VHot {
				if pl.ContentID == 0 {
					continue
				}
				pls = append(pls, pluginv1.MusicPlaylistRef_builder{
					Id:        proto.String(strconv.FormatInt(pl.ContentID, 10)),
					Name:      proto.String(pl.Title),
					ImageUrl:  proto.String(qqHTTPS(pl.Cover)),
					Owner:     proto.String(pl.Username),
					PlayCount: proto.Int64(pl.ListenNum),
				}.Build())
			}
		}
		title, sub := "QQ Music Playlist Square", "Curated playlists updated daily"
		if zh {
			title, sub = "QQ 音乐歌单广场", "每日更新的精选推荐歌单"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title:    proto.String(title),
			Subtitle: proto.String(sub),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{
					Id:        proto.String("qq_browse_playlists"),
					Title:     proto.String(title),
					Kind:      proto.String("playlists"),
					Playlists: pls,
				}.Build(),
			},
		}.Build(), nil

	case "new_albums":
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"zh": map[string]any{
				"module": "newalbum.NewAlbumServer",
				"method": "get_new_album_info",
				"param":  map[string]any{"area": 1, "sin": 0, "num": 20},
			},
			"en": map[string]any{
				"module": "newalbum.NewAlbumServer",
				"method": "get_new_album_info",
				"param":  map[string]any{"area": 2, "sin": 0, "num": 20},
			},
		})
		if err != nil {
			return nil, err
		}
		type qqAlbItem struct {
			MID         string `json:"mid"`
			Name        string `json:"name"`
			ReleaseTime string `json:"release_time"`
			Singers     []struct {
				MID  string `json:"mid"`
				Name string `json:"name"`
			} `json:"singers"`
		}
		var payload struct {
			ZH struct {
				Data struct {
					Albums []qqAlbItem `json:"albums"`
				} `json:"data"`
			} `json:"zh"`
			EN struct {
				Data struct {
					Albums []qqAlbItem `json:"albums"`
				} `json:"data"`
			} `json:"en"`
		}
		_ = json.Unmarshal(raw, &payload)
		toAlbums := func(items []qqAlbItem) []*pluginv1.MusicAlbumRef {
			out := make([]*pluginv1.MusicAlbumRef, 0, len(items))
			for _, a := range items {
				if a.MID == "" {
					continue
				}
				arts := make([]*pluginv1.MusicArtistRef, 0, len(a.Singers))
				for _, sg := range a.Singers {
					arts = append(arts, pluginv1.MusicArtistRef_builder{Id: proto.String(sg.MID), Name: proto.String(sg.Name)}.Build())
				}
				out = append(out, pluginv1.MusicAlbumRef_builder{
					Id:       proto.String(a.MID),
					Name:     proto.String(a.Name),
					ImageUrl: proto.String(qqAlbumCoverTemplate(a.MID)),
					Artists:  arts,
					Released: proto.String(a.ReleaseTime),
				}.Build())
			}
			return out
		}
		title, zhSec, enSec := "QQ Music New Releases", "Chinese New Albums", "Western New Albums"
		if zh {
			title, zhSec, enSec = "QQ 音乐新碟首发", "华语新碟", "欧美新碟"
		}
		var sections []*pluginv1.MusicSection
		if albs := toAlbums(payload.ZH.Data.Albums); len(albs) > 0 {
			sections = append(sections, pluginv1.MusicSection_builder{Id: proto.String("qq_new_zh"), Title: proto.String(zhSec), Kind: proto.String("albums"), Albums: albs}.Build())
		}
		if albs := toAlbums(payload.EN.Data.Albums); len(albs) > 0 {
			sections = append(sections, pluginv1.MusicSection_builder{Id: proto.String("qq_new_en"), Title: proto.String(enSec), Kind: proto.String("albums"), Albums: albs}.Build())
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title:    proto.String(title),
			Sections: sections,
		}.Build(), nil

	case "hot_artists":
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"singers": map[string]any{
				"module": "music.musichallSinger.SingerList",
				"method": "GetSingerListIndex",
				"param":  map[string]any{"area": -100, "sex": -100, "genre": -100, "index": -100, "sin": 0, "cur_page": 1},
			},
		})
		if err != nil {
			return nil, err
		}
		var payload struct {
			Singers struct {
				Data struct {
					SingerList []struct {
						MID  string `json:"singer_mid"`
						Name string `json:"singer_name"`
					} `json:"singerlist"`
				} `json:"data"`
			} `json:"singers"`
		}
		_ = json.Unmarshal(raw, &payload)
		arts := make([]*pluginv1.MusicArtistRef, 0, len(payload.Singers.Data.SingerList))
		for i, a := range payload.Singers.Data.SingerList {
			if a.MID == "" || i >= 40 {
				continue
			}
			arts = append(arts, pluginv1.MusicArtistRef_builder{
				Id:       proto.String(a.MID),
				Name:     proto.String(a.Name),
				ImageUrl: proto.String(qqArtistAvatarTemplate(a.MID)),
			}.Build())
		}
		title := "QQ Music Popular Artists"
		if zh {
			title = "QQ 音乐热门歌手"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{
					Id:      proto.String("qq_browse_artists"),
					Title:   proto.String(title),
					Kind:    proto.String("artists"),
					Artists: arts,
				}.Build(),
			},
		}.Build(), nil

	case "hot_songs":
		songs, err := p.fetchChart(ctx, 26)
		if err != nil {
			return nil, err
		}
		tracks := make([]*pluginv1.MusicTrack, 0, len(songs))
		for _, s := range songs {
			if s.MID != "" {
				tracks = append(tracks, qqToMusicTrack(s))
			}
		}
		title := "QQ Music Top Hits"
		if zh {
			title = "QQ 音乐热歌精选"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{
					Id:     proto.String("qq_browse_hot_songs"),
					Title:  proto.String(title),
					Kind:   proto.String("tracks"),
					Tracks: tracks,
				}.Build(),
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
	pageNum := 1
	if req.GetOffset() > 0 {
		pageNum = int(req.GetOffset())/limit + 1
	}

	body := map[string]any{}
	addReq := func(key string, searchType, num int) {
		body[key] = map[string]any{
			"module": "music.search.SearchCgiService",
			"method": "DoSearchForQQMusicDesktop",
			"param": map[string]any{
				"query":        q,
				"page_num":     pageNum,
				"num_per_page": num,
				"search_type":  searchType,
			},
		}
	}
	switch kind {
	case "tracks":
		addReq("songs", 0, limit)
	case "albums":
		addReq("albums", 2, limit)
	case "playlists":
		addReq("playlists", 3, limit)
	case "artists":
		addReq("artists", 9, limit)
	case "videos":
		addReq("mvs", 4, limit)
	default:
		addReq("songs", 0, min(limit, 15))
		addReq("albums", 2, 8)
		addReq("artists", 9, 6)
		addReq("playlists", 3, 8)
		addReq("mvs", 4, 8)
	}

	raw, err := p.postMusicuAuthed(ctx, body)
	if err != nil {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}

	var payload struct {
		Songs struct {
			Data struct {
				Body struct {
					Song struct {
						List []qqSong `json:"list"`
					} `json:"song"`
				} `json:"body"`
			} `json:"data"`
		} `json:"songs"`
		Albums struct {
			Data struct {
				Body struct {
					Album struct {
						List []struct {
							AlbumMID   string `json:"albumMID"`
							AlbumName  string `json:"albumName"`
							AlbumPic   string `json:"albumPic"`
							PublicTime string `json:"publicTime"`
							SingerMID  string `json:"singerMID"`
							SingerName string `json:"singerName"`
							SongCount  int32  `json:"song_count"`
						} `json:"list"`
					} `json:"album"`
				} `json:"body"`
			} `json:"data"`
		} `json:"albums"`
		Artists struct {
			Data struct {
				Body struct {
					Singer struct {
						List []struct {
							SingerMID  string `json:"singerMID"`
							SingerName string `json:"singerName"`
							SingerPic  string `json:"singerPic"`
						} `json:"list"`
					} `json:"singer"`
				} `json:"body"`
			} `json:"data"`
		} `json:"artists"`
		Playlists struct {
			Data struct {
				Body struct {
					Songlist struct {
						List []struct {
							DissID      string `json:"dissid"`
							DissName    string `json:"dissname"`
							ImgURL      string `json:"imgurl"`
							Intro       string `json:"introduction"`
							SongCount   int32  `json:"song_count"`
							ListenCount int64  `json:"listennum"`
							Creator     struct {
								Name string `json:"name"`
							} `json:"creator"`
						} `json:"list"`
					} `json:"songlist"`
				} `json:"body"`
			} `json:"data"`
		} `json:"playlists"`
		MVs struct {
			Data struct {
				Body struct {
					MV struct {
						List []qqMVItem `json:"list"`
					} `json:"mv"`
				} `json:"body"`
			} `json:"data"`
		} `json:"mvs"`
	}
	_ = json.Unmarshal(raw, &payload)

	resp := pluginv1.SearchMusicPlatformResponse_builder{}
	for _, s := range payload.Songs.Data.Body.Song.List {
		if s.MID != "" {
			resp.Tracks = append(resp.Tracks, qqToMusicTrack(s))
		}
	}
	for _, a := range payload.Albums.Data.Body.Album.List {
		if a.AlbumMID == "" {
			continue
		}
		pic := qqAlbumCoverTemplate(a.AlbumMID)
		if pic == "" {
			pic = qqHTTPS(a.AlbumPic)
		}
		var arts []*pluginv1.MusicArtistRef
		if a.SingerName != "" {
			arts = append(arts, pluginv1.MusicArtistRef_builder{
				Id:   proto.String(a.SingerMID),
				Name: proto.String(a.SingerName),
			}.Build())
		}
		resp.Albums = append(resp.Albums, pluginv1.MusicAlbumRef_builder{
			Id:         proto.String(a.AlbumMID),
			Name:       proto.String(a.AlbumName),
			ImageUrl:   proto.String(pic),
			Artists:    arts,
			Released:   proto.String(a.PublicTime),
			TrackCount: proto.Int32(a.SongCount),
		}.Build())
	}
	for _, ar := range payload.Artists.Data.Body.Singer.List {
		if ar.SingerMID == "" {
			continue
		}
		pic := qqArtistAvatarTemplate(ar.SingerMID)
		if pic == "" {
			pic = qqHTTPS(ar.SingerPic)
		}
		resp.Artists = append(resp.Artists, pluginv1.MusicArtistRef_builder{
			Id:       proto.String(ar.SingerMID),
			Name:     proto.String(ar.SingerName),
			ImageUrl: proto.String(pic),
		}.Build())
	}
	for _, pl := range payload.Playlists.Data.Body.Songlist.List {
		if pl.DissID == "" {
			continue
		}
		resp.Playlists = append(resp.Playlists, pluginv1.MusicPlaylistRef_builder{
			Id:          proto.String(pl.DissID),
			Name:        proto.String(pl.DissName),
			ImageUrl:    proto.String(qqHTTPS(pl.ImgURL)),
			Description: proto.String(pl.Intro),
			Owner:       proto.String(pl.Creator.Name),
			TrackCount:  proto.Int32(pl.SongCount),
			PlayCount:   proto.Int64(pl.ListenCount),
		}.Build())
	}
	for _, m := range payload.MVs.Data.Body.MV.List {
		if v := qqToMusicVideo(m); v != nil {
			resp.Videos = append(resp.Videos, v)
		}
	}
	if len(resp.Tracks) == 0 && (kind == "all" || kind == "tracks") {
		// Desktop search occasionally rejects anonymous requests (code 2001); fall back to public web search.
		qParams := url.Values{
			"ct":          {"24"},
			"qqmusic_ver": {"1298"},
			"remoteplace": {"txt.yqq.top"},
			"t":           {"0"},
			"aggr":        {"1"},
			"cr":          {"1"},
			"p":           {strconv.Itoa(pageNum)},
			"n":           {strconv.Itoa(limit)},
			"w":           {q},
			"g_tk":        {"5381"},
			"format":      {"json"},
			"outCharset":  {"utf-8"},
		}
		if wRaw, wErr := p.getLyricBase(ctx, "/soso/fcgi-bin/client_search_cp?"+qParams.Encode()); wErr == nil {
			var wp struct {
				Data struct {
					Song struct {
						TotalNum int `json:"totalnum"`
						List     []struct {
							SongMID   string `json:"songmid"`
							SongName  string `json:"songname"`
							AlbumMID  string `json:"albummid"`
							AlbumName string `json:"albumname"`
							Interval  int    `json:"interval"`
							Singer    []struct {
								MID  string `json:"mid"`
								Name string `json:"name"`
							} `json:"singer"`
						} `json:"list"`
					} `json:"song"`
				} `json:"data"`
			}
			if json.Unmarshal(wRaw, &wp) == nil {
				for _, s := range wp.Data.Song.List {
					if s.SongMID == "" {
						continue
					}
					var qq qqSong
					qq.MID = s.SongMID
					qq.Title = s.SongName
					qq.Interval = s.Interval
					qq.Album.MID = s.AlbumMID
					qq.Album.Name = s.AlbumName
					for _, sg := range s.Singer {
						qq.Singer = append(qq.Singer, struct {
							ID   int64  `json:"id"`
							MID  string `json:"mid"`
							Name string `json:"name"`
						}{MID: sg.MID, Name: sg.Name})
					}
					resp.Tracks = append(resp.Tracks, qqToMusicTrack(qq))
				}
				if kind == "tracks" && pageNum*limit < wp.Data.Song.TotalNum {
					resp.HasMore = proto.Bool(true)
				}
			}
		}
	}
	return resp.Build(), nil
}

func (p *plugin) GetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	mid := strings.TrimSpace(req.GetAlbumId())
	if mid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing album_id")
	}
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"detail": map[string]any{
			"module": "music.musichallAlbum.AlbumInfoServer",
			"method": "GetAlbumDetail",
			"param":  map[string]any{"albumMid": mid},
		},
		"songs": map[string]any{
			"module": "music.musichallAlbum.AlbumSongList",
			"method": "GetAlbumSongList",
			"param":  map[string]any{"albumMid": mid, "begin": 0, "num": 100, "order": 2},
		},
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Detail struct {
			Data struct {
				BasicInfo struct {
					AlbumMID    string `json:"albumMid"`
					AlbumName   string `json:"albumName"`
					PublishDate string `json:"publishDate"`
					Desc        string `json:"desc"`
				} `json:"basicInfo"`
				Singer struct {
					SingerList []struct {
						MID  string `json:"pmid"`
						Name string `json:"name"`
					} `json:"singerList"`
				} `json:"singer"`
			} `json:"data"`
		} `json:"detail"`
		Songs struct {
			Data struct {
				SongList []struct {
					SongInfo qqSong `json:"songInfo"`
				} `json:"songList"`
			} `json:"data"`
		} `json:"songs"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	info := payload.Detail.Data.BasicInfo
	arts := make([]*pluginv1.MusicArtistRef, 0, len(payload.Detail.Data.Singer.SingerList))
	for _, s := range payload.Detail.Data.Singer.SingerList {
		arts = append(arts, pluginv1.MusicArtistRef_builder{
			Id:   proto.String(s.MID),
			Name: proto.String(s.Name),
		}.Build())
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Songs.Data.SongList))
	for _, item := range payload.Songs.Data.SongList {
		if item.SongInfo.MID != "" {
			if item.SongInfo.Album.MID == "" {
				item.SongInfo.Album.MID = mid
			}
			if item.SongInfo.Album.Name == "" {
				item.SongInfo.Album.Name = info.AlbumName
			}
			tracks = append(tracks, qqToMusicTrack(item.SongInfo))
		}
	}
	saved := false
	if cred := p.resolvedCred(ctx); cred.UIN != "" && cred.MusicKey != "" {
		var uinAny any = cred.UIN
		if n, perr := strconv.ParseInt(cred.UIN, 10, 64); perr == nil && n > 0 {
			uinAny = n
		}
		if sRaw, serr := p.postMusicuAuthed(ctx, map[string]any{
			"req_0": map[string]any{
				"module": "music.musicasset.AlbumFavRead",
				"method": "IsAlbumFan",
				"param":  map[string]any{"uin": uinAny, "v_albumMid": []string{mid}},
			},
		}); serr == nil {
			var st struct {
				Req0 struct {
					Code int `json:"code"`
					Data struct {
						MFan map[string]bool `json:"m_fan"`
					} `json:"data"`
				} `json:"req_0"`
			}
			if json.Unmarshal(sRaw, &st) == nil && st.Req0.Code == 0 {
				saved = st.Req0.Data.MFan[mid]
			}
		}
	}
	alb := pluginv1.MusicAlbumRef_builder{
		Id:          proto.String(mid),
		Name:        proto.String(info.AlbumName),
		ImageUrl:    proto.String(qqAlbumCoverTemplate(mid)),
		Artists:     arts,
		Released:    proto.String(info.PublishDate),
		Description: proto.String(info.Desc),
		TrackCount:  proto.Int32(int32(len(tracks))),
		Saved:       proto.Bool(saved),
	}.Build()
	return pluginv1.GetMusicAlbumResponse_builder{Album: alb, Tracks: tracks}.Build(), nil
}

func (p *plugin) GetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	mid := strings.TrimSpace(req.GetArtistId())
	if mid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing artist_id")
	}
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"detail": map[string]any{
			"module": "music.web_singer_info_svr",
			"method": "get_singer_detail_info",
			"param":  map[string]any{"singermid": mid, "sin": 0, "num": 30},
		},
		"albums": map[string]any{
			"module": "music.web_singer_info_svr",
			"method": "get_singer_album",
			"param":  map[string]any{"singermid": mid, "order": "time", "begin": 0, "num": 20},
		},
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Detail struct {
			Data struct {
				SingerInfo struct {
					MID  string `json:"mid"`
					Name string `json:"name"`
				} `json:"singer_info"`
				SingerBrief string   `json:"singer_brief"`
				SongList    []qqSong `json:"songlist"`
			} `json:"data"`
		} `json:"detail"`
		Albums struct {
			Data struct {
				List []struct {
					AlbumMID   string `json:"album_mid"`
					AlbumName  string `json:"album_name"`
					PubTime    string `json:"pub_time"`
					SingerMID  string `json:"singer_mid"`
					SingerName string `json:"singer_name"`
				} `json:"list"`
			} `json:"data"`
		} `json:"albums"`
	}
	_ = json.Unmarshal(raw, &payload)

	name := payload.Detail.Data.SingerInfo.Name
	if name == "" && len(payload.Detail.Data.SongList) > 0 && len(payload.Detail.Data.SongList[0].Singer) > 0 {
		name = payload.Detail.Data.SongList[0].Singer[0].Name
	}
	artist := pluginv1.MusicArtistRef_builder{
		Id:       proto.String(mid),
		Name:     proto.String(name),
		ImageUrl: proto.String(qqArtistAvatarTemplate(mid)),
		Bio:      proto.String(strings.TrimSpace(payload.Detail.Data.SingerBrief)),
	}.Build()

	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Detail.Data.SongList))
	for _, s := range payload.Detail.Data.SongList {
		if s.MID != "" {
			tracks = append(tracks, qqToMusicTrack(s))
		}
	}
	albums := make([]*pluginv1.MusicAlbumRef, 0, len(payload.Albums.Data.List))
	for _, a := range payload.Albums.Data.List {
		if a.AlbumMID == "" {
			continue
		}
		albums = append(albums, pluginv1.MusicAlbumRef_builder{
			Id:       proto.String(a.AlbumMID),
			Name:     proto.String(a.AlbumName),
			ImageUrl: proto.String(qqAlbumCoverTemplate(a.AlbumMID)),
			Released: proto.String(a.PubTime),
			Artists: []*pluginv1.MusicArtistRef{
				pluginv1.MusicArtistRef_builder{Id: proto.String(mid), Name: proto.String(name)}.Build(),
			},
		}.Build())
	}
	return pluginv1.GetMusicArtistResponse_builder{
		Artist: artist,
		Tracks: tracks,
		Albums: albums,
		Videos: p.fetchArtistMVs(ctx, mid, 16, 0),
	}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	idStr := strings.TrimSpace(req.GetPlaylistId())
	if idStr == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
	}
	// Support official chart playlists ("chart:<topId>") from GetMusicBrowse("charts").
	if strings.HasPrefix(idStr, "chart:") {
		topID, err := strconv.Atoi(strings.TrimPrefix(idStr, "chart:"))
		if err != nil || topID <= 0 {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid chart playlist_id %q", idStr)
		}
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"comm": map[string]any{"ct": 24, "cv": 0},
			"detail": map[string]any{
				"module": "musicToplist.ToplistInfoServer",
				"method": "GetDetail",
				"param":  map[string]any{"topid": topID, "offset": 0, "num": 100, "period": ""},
			},
		})
		if err != nil {
			return nil, err
		}
		var payload struct {
			Detail struct {
				Data struct {
					Data struct {
						Title       string `json:"title"`
						Intro       string `json:"intro"`
						HeadPicURL  string `json:"headPicUrl"`
						FrontPicURL string `json:"frontPicUrl"`
						TotalNum    int32  `json:"totalNum"`
					} `json:"data"`
					SongInfoList []qqSong `json:"songInfoList"`
				} `json:"data"`
			} `json:"detail"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, err
		}
		info := payload.Detail.Data.Data
		pic := info.HeadPicURL
		if pic == "" {
			pic = info.FrontPicURL
		}
		tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Detail.Data.SongInfoList))
		for _, s := range payload.Detail.Data.SongInfoList {
			if s.MID != "" {
				tracks = append(tracks, qqToMusicTrack(s))
			}
		}
		pl := pluginv1.MusicPlaylistRef_builder{
			Id:          proto.String(idStr),
			Name:        proto.String(info.Title),
			ImageUrl:    proto.String(qqHTTPS(pic)),
			Description: proto.String(strings.TrimSpace(info.Intro)),
			TrackCount:  proto.Int32(max(info.TotalNum, int32(len(tracks)))),
		}.Build()
		return pluginv1.GetMusicPlaylistResponse_builder{Playlist: pl, Tracks: tracks}.Build(), nil
	}

	disstid, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid playlist_id %q", idStr)
	}
	var (
		title, picURL, desc, owner string
		totalNum                   int32
		listenNum                  int64
		tracks                     []*pluginv1.MusicTrack
		seenFirst                  = make(map[string]struct{})
	)
	for offset := 0; offset < 1000; {
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.srfDissInfo.aiDissInfo",
				"method": "uniform_get_Dissinfo",
				"param": map[string]any{
					"disstid":      disstid,
					"userinfo":     1,
					"tag":          1,
					"onlysonglist": 0,
					"song_begin":   offset,
					"song_num":     100,
				},
			},
		})
		if err != nil {
			if offset == 0 {
				return nil, err
			}
			break
		}
		var payload struct {
			Req struct {
				Data struct {
					HasMore      any   `json:"hasmore"`
					TotalSongNum int32 `json:"total_song_num"`
					DirInfo      struct {
						ID      int64  `json:"id"`
						Title   string `json:"title"`
						PicURL  string `json:"picurl"`
						Desc    string `json:"desc"`
						SongNum int32  `json:"songnum"`
						Listen  int64  `json:"listennum"`
						Creator struct {
							Nick string `json:"nick"`
						} `json:"creator"`
					} `json:"dirinfo"`
					SongList []qqSong `json:"songlist"`
				} `json:"data"`
			} `json:"req"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			if offset == 0 {
				return nil, err
			}
			break
		}
		d := payload.Req.Data
		if offset == 0 {
			title = d.DirInfo.Title
			picURL = d.DirInfo.PicURL
			desc = d.DirInfo.Desc
			owner = d.DirInfo.Creator.Nick
			listenNum = d.DirInfo.Listen
			totalNum = max(d.TotalSongNum, d.DirInfo.SongNum)
		}
		if len(d.SongList) == 0 {
			break
		}
		var firstMID string
		for _, s := range d.SongList {
			if s.MID == "" {
				continue
			}
			if firstMID == "" {
				firstMID = s.MID
			}
			tracks = append(tracks, qqToMusicTrack(s))
		}
		if firstMID != "" {
			if _, dup := seenFirst[firstMID]; dup {
				break
			}
			seenFirst[firstMID] = struct{}{}
		}
		offset += len(d.SongList)
		hasMore := false
		switch v := d.HasMore.(type) {
		case bool:
			hasMore = v
		case float64:
			hasMore = v == 1
		}
		if !hasMore && (totalNum == 0 || int32(offset) >= totalNum) {
			break
		}
	}
	pl := pluginv1.MusicPlaylistRef_builder{
		Id:          proto.String(idStr),
		Name:        proto.String(title),
		ImageUrl:    proto.String(qqHTTPS(picURL)),
		Description: proto.String(strings.TrimSpace(desc)),
		Owner:       proto.String(owner),
		TrackCount:  proto.Int32(max(totalNum, int32(len(tracks)))),
		PlayCount:   proto.Int64(listenNum),
	}.Build()
	return pluginv1.GetMusicPlaylistResponse_builder{Playlist: pl, Tracks: tracks}.Build(), nil
}

func (p *plugin) fetchQQEncryptUIN(ctx context.Context, uin string) string {
	raw, err := p.getLyricBase(ctx, "/rsc/fcgi-bin/fcg_get_profile_homepage.fcg?ct=20&cv=4747474&cid=205360838&userid="+url.QueryEscape(uin)+"&format=json")
	if err != nil {
		return ""
	}
	var payload struct {
		Data struct {
			Creator struct {
				EncryptUIN string `json:"encrypt_uin"`
			} `json:"creator"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &payload) == nil {
		return strings.TrimSpace(payload.Data.Creator.EncryptUIN)
	}
	return ""
}

func (p *plugin) GetMusicUserLibrary(ctx context.Context, _ *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	cred := p.resolvedCred(ctx)
	if cred.Cookie == "" && cred.MusicKey == "" {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
	}
	uin := cred.UIN
	if uin == "" {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(true)}.Build(), nil
	}

	resp := pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(true)}
	var likedPlaylistID string

	// 1. Owned playlists via PlaylistBaseRead.GetPlaylistByUin (properly classifies dirId < 200 editable vs 201 system).
	if raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"req_0": map[string]any{
			"module": "music.musicasset.PlaylistBaseRead",
			"method": "GetPlaylistByUin",
			"param":  map[string]any{"uin": uin},
		},
	}); err == nil {
		var owned struct {
			Req0 struct {
				Code int `json:"code"`
				Data struct {
					VPlaylist []struct {
						TID       int64  `json:"tid"`
						DirID     int    `json:"dirId"`
						DirName   string `json:"dirName"`
						PicURL    string `json:"picUrl"`
						BigPicURL string `json:"bigpicUrl"`
						SongNum   int32  `json:"songNum"`
						Invalid   int    `json:"invalid"`
					} `json:"v_playlist"`
				} `json:"data"`
			} `json:"req_0"`
		}
		if json.Unmarshal(raw, &owned) == nil && owned.Req0.Code == 0 {
			for _, pl := range owned.Req0.Data.VPlaylist {
				if pl.TID <= 0 || pl.Invalid != 0 {
					continue
				}
				idStr := strconv.FormatInt(pl.TID, 10)
				editable := pl.DirID > 0 && pl.DirID < 200
				if pl.DirID == 201 && likedPlaylistID == "" {
					likedPlaylistID = idStr
				}
				pic := pl.BigPicURL
				if pic == "" {
					pic = pl.PicURL
				}
				resp.MyPlaylists = append(resp.MyPlaylists, pluginv1.MusicPlaylistRef_builder{
					Id:         proto.String(idStr),
					Name:       proto.String(pl.DirName),
					ImageUrl:   proto.String(qqHTTPS(pic)),
					TrackCount: proto.Int32(pl.SongNum),
					Mine:       proto.Bool(true),
					Fixed:      proto.Bool(!editable),
				}.Build())
			}
		}
	}

	// Fallback to profile homepage when GetPlaylistByUin returned nothing (e.g. legacy cookies/tests).
	euin := p.fetchQQEncryptUIN(ctx, uin)
	if len(resp.MyPlaylists) == 0 {
		if raw, err := p.getLyricBase(ctx, "/rsc/fcgi-bin/fcg_get_profile_homepage.fcg?cid=205360838&userid="+url.QueryEscape(uin)+"&reqfrom=1&format=json"); err == nil {
			var payload struct {
				Data struct {
					MyMusic []struct {
						ID     string `json:"id"`
						Title  string `json:"title"`
						PicURL string `json:"picurl"`
						Num0   int32  `json:"num0"`
					} `json:"mymusic"`
					MyDiss struct {
						List []struct {
							DissID int64  `json:"dissid"`
							Title  string `json:"title"`
							PicURL string `json:"picurl"`
						} `json:"list"`
					} `json:"mydiss"`
				} `json:"data"`
			}
			_ = json.Unmarshal(raw, &payload)
			for i, m := range payload.Data.MyMusic {
				if m.ID == "" || m.ID == "0" {
					continue
				}
				fixed := i == 0
				if fixed && likedPlaylistID == "" {
					likedPlaylistID = m.ID
				}
				resp.MyPlaylists = append(resp.MyPlaylists, pluginv1.MusicPlaylistRef_builder{
					Id:         proto.String(m.ID),
					Name:       proto.String(m.Title),
					ImageUrl:   proto.String(qqHTTPS(m.PicURL)),
					TrackCount: proto.Int32(m.Num0),
					Mine:       proto.Bool(true),
					Fixed:      proto.Bool(fixed),
				}.Build())
			}
			for _, d := range payload.Data.MyDiss.List {
				if d.DissID == 0 {
					continue
				}
				resp.MyPlaylists = append(resp.MyPlaylists, pluginv1.MusicPlaylistRef_builder{
					Id:       proto.String(strconv.FormatInt(d.DissID, 10)),
					Name:     proto.String(d.Title),
					ImageUrl: proto.String(qqHTTPS(d.PicURL)),
					Mine:     proto.Bool(true),
				}.Build())
			}
		}
	}

	// 2. Saved (collected) playlists via PlaylistFavRead.CgiGetPlaylistFavInfo.
	if euin != "" {
		seenSaved := map[int64]struct{}{}
		for offset := 0; offset < 500; {
			raw, err := p.postMusicuAuthed(ctx, map[string]any{
				"req_0": map[string]any{
					"module": "music.musicasset.PlaylistFavRead",
					"method": "CgiGetPlaylistFavInfo",
					"param":  map[string]any{"uin": euin, "offset": offset, "size": 100},
				},
			})
			if err != nil {
				break
			}
			var fav struct {
				Req0 struct {
					Code int `json:"code"`
					Data struct {
						HasMore any `json:"hasmore"`
						VList   []struct {
							TID          int64  `json:"tid"`
							DissID       int64  `json:"dissid"`
							ID           int64  `json:"id"`
							DirName      string `json:"dirName"`
							Name         string `json:"name"`
							Title        string `json:"title"`
							DissName     string `json:"dissname"`
							Desc         string `json:"desc"`
							BigPicURL    string `json:"bigpicUrl"`
							PicURL       string `json:"picUrl"`
							PicURLLower  string `json:"picurl"`
							PicURLSnake  string `json:"pic_url"`
							CoverURL     string `json:"coverUrl"`
							CoverURLSnk  string `json:"cover_url"`
							Logo         string `json:"logo"`
							AlbumPicURL  string `json:"albumPicUrl"`
							Pic          string `json:"pic"`
							SongNum      int32  `json:"songNum"`
							SongNumLow   int32  `json:"songnum"`
							SongCnt      int32  `json:"song_cnt"`
							TotalSongNum int32  `json:"total_song_num"`
							SongNumSnake int32  `json:"song_num"`
						} `json:"v_list"`
					} `json:"data"`
				} `json:"req_0"`
			}
			if json.Unmarshal(raw, &fav) != nil || fav.Req0.Code != 0 || len(fav.Req0.Data.VList) == 0 {
				break
			}
			added := 0
			for _, item := range fav.Req0.Data.VList {
				tid := item.TID
				if tid <= 0 {
					tid = item.DissID
				}
				if tid <= 0 {
					tid = item.ID
				}
				if tid <= 0 {
					continue
				}
				if _, dup := seenSaved[tid]; dup {
					continue
				}
				seenSaved[tid] = struct{}{}
				name := firstNonEmpty(item.DirName, item.Name, item.Title, item.DissName)
				pic := firstNonEmpty(item.BigPicURL, item.PicURL, item.PicURLLower, item.PicURLSnake, item.CoverURL, item.CoverURLSnk, item.Logo, item.AlbumPicURL, item.Pic)
				count := item.SongNum
				if count == 0 {
					count = item.SongNumLow
				}
				if count == 0 {
					count = item.SongCnt
				}
				if count == 0 {
					count = item.TotalSongNum
				}
				if count == 0 {
					count = item.SongNumSnake
				}
				resp.SavedPlaylists = append(resp.SavedPlaylists, pluginv1.MusicPlaylistRef_builder{
					Id:          proto.String(strconv.FormatInt(tid, 10)),
					Name:        proto.String(name),
					Description: proto.String(item.Desc),
					ImageUrl:    proto.String(qqHTTPS(pic)),
					TrackCount:  proto.Int32(count),
					Saved:       proto.Bool(true),
				}.Build())
				added++
			}
			hasMore := false
			switch hm := fav.Req0.Data.HasMore.(type) {
			case bool:
				hasMore = hm
			case float64:
				hasMore = hm != 0
			}
			if !hasMore || added == 0 {
				break
			}
			offset += len(fav.Req0.Data.VList)
		}
	}

	// 3. Saved albums via fcg_get_profile_order_asset.fcg?reqtype=2.
	if raw, err := p.getLyricBase(ctx, "/fav/fcgi-bin/fcg_get_profile_order_asset.fcg?ct=20&cid=205360956&userid="+url.QueryEscape(uin)+"&reqtype=2&sin=0&ein=39&format=json&outCharset=utf-8"); err == nil {
		var savedAlb struct {
			Data struct {
				AlbumList []struct {
					AlbumMID    string `json:"albummid"`
					AlbumName   string `json:"albumname"`
					PicURL      string `json:"picurl"`
					ReleaseTime any    `json:"release_time"`
					SingerName  string `json:"singername"`
					SingerMID   string `json:"singermid"`
					Singers     []struct {
						MID  string `json:"mid"`
						Name string `json:"name"`
					} `json:"singers"`
				} `json:"albumlist"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &savedAlb) == nil {
			for _, a := range savedAlb.Data.AlbumList {
				if a.AlbumMID == "" {
					continue
				}
				var arts []*pluginv1.MusicArtistRef
				for _, sg := range a.Singers {
					if sg.Name != "" {
						arts = append(arts, pluginv1.MusicArtistRef_builder{Id: proto.String(sg.MID), Name: proto.String(sg.Name)}.Build())
					}
				}
				if len(arts) == 0 && a.SingerName != "" {
					arts = append(arts, pluginv1.MusicArtistRef_builder{Id: proto.String(a.SingerMID), Name: proto.String(a.SingerName)}.Build())
				}
				released := ""
				switch v := a.ReleaseTime.(type) {
				case string:
					released = v
				case float64:
					if v > 10000 {
						sec := int64(v)
						if sec > 1e11 {
							sec /= 1000
						}
						released = time.Unix(sec+8*3600, 0).UTC().Format("2006-01-02")
					}
				}
				resp.SavedAlbums = append(resp.SavedAlbums, pluginv1.MusicAlbumRef_builder{
					Id:       proto.String(a.AlbumMID),
					Name:     proto.String(a.AlbumName),
					ImageUrl: proto.String(qqAlbumCoverTemplate(a.AlbumMID)),
					Artists:  arts,
					Released: proto.String(released),
					Saved:    proto.Bool(true),
				}.Build())
			}
		}
	}

	// 4. Liked tracks from dirid 201 (via CgiGetDiss with enc_host_uin, else fallback to likedPlaylistID).
	if euin != "" {
		if raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req_0": map[string]any{
				"module": "music.srfDissInfo.DissInfo",
				"method": "CgiGetDiss",
				"param": map[string]any{
					"disstid":      0,
					"dirid":        201,
					"tag":          true,
					"song_begin":   0,
					"song_num":     60,
					"userinfo":     true,
					"orderlist":    true,
					"enc_host_uin": euin,
				},
			},
		}); err == nil {
			var liked struct {
				Req0 struct {
					Code int `json:"code"`
					Data struct {
						SongList []qqSong `json:"songlist"`
					} `json:"data"`
				} `json:"req_0"`
			}
			if json.Unmarshal(raw, &liked) == nil && liked.Req0.Code == 0 {
				for _, s := range liked.Req0.Data.SongList {
					if s.MID != "" {
						tr := qqToMusicTrack(s)
						tr.SetLiked(true)
						resp.LikedTracks = append(resp.LikedTracks, tr)
					}
				}
			}
		}
	}
	if len(resp.LikedTracks) == 0 && likedPlaylistID != "" {
		if plResp, err := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String(likedPlaylistID)}.Build()); err == nil {
			for _, tr := range plResp.GetTracks() {
				tr.SetLiked(true)
				resp.LikedTracks = append(resp.LikedTracks, tr)
			}
		}
	}
	return resp.Build(), nil
}

func (p *plugin) GetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	stationID := strings.TrimSpace(req.GetStationId())
	if stationID == "personal-fm" {
		if cred := p.resolvedCred(ctx); cred.MusicKey != "" || cred.Cookie != "" {
			const (
				targetTracks = 15
				maxRounds    = 3
			)
			seen := make(map[string]struct{}, targetTracks)
			tracks := make([]*pluginv1.MusicTrack, 0, targetTracks)
			for round := range maxRounds {
				firstplay := 0
				if round == 0 {
					firstplay = 1
				}
				raw, err := p.postMusicuAuthed(ctx, map[string]any{
					"req_0": map[string]any{
						"module": "music.radioProxy.MbTrackRadioSvr",
						"method": "get_radio_track",
						"param":  map[string]any{"id": 99, "firstplay": firstplay, "num": targetTracks},
					},
				})
				if err != nil {
					break
				}
				var radio struct {
					Req0 struct {
						Code int `json:"code"`
						Data struct {
							Tracks []qqSong `json:"tracks"`
						} `json:"data"`
					} `json:"req_0"`
				}
				if json.Unmarshal(raw, &radio) != nil || radio.Req0.Code != 0 || len(radio.Req0.Data.Tracks) == 0 {
					break
				}
				added := 0
				for _, s := range radio.Req0.Data.Tracks {
					if s.MID == "" {
						continue
					}
					if _, dup := seen[s.MID]; dup {
						continue
					}
					seen[s.MID] = struct{}{}
					tracks = append(tracks, qqToMusicTrack(s))
					added++
				}
				if added == 0 || len(tracks) >= targetTracks {
					break
				}
			}
			if len(tracks) > 0 {
				return pluginv1.GetMusicStationTracksResponse_builder{
					Station: pluginv1.MusicStationRef_builder{Id: proto.String("personal-fm"), Name: proto.String("QQ 音乐私人 FM")}.Build(),
					Tracks:  tracks,
				}.Build(), nil
			}
		}
	}
	topID := 26
	name := "QQ Music Radio"
	if stationID == "qq_radio_new" {
		topID = 27
		name = "Fresh Releases Radio"
	}
	songs, err := p.fetchChart(ctx, topID)
	if err != nil {
		return &pluginv1.GetMusicStationTracksResponse{}, nil
	}
	rand.Shuffle(len(songs), func(i, j int) { songs[i], songs[j] = songs[j], songs[i] })
	if len(songs) > 20 {
		songs = songs[:20]
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(songs))
	for _, s := range songs {
		tracks = append(tracks, qqToMusicTrack(s))
	}
	return pluginv1.GetMusicStationTracksResponse_builder{
		Station: pluginv1.MusicStationRef_builder{Id: proto.String(stationID), Name: proto.String(name)}.Build(),
		Tracks:  tracks,
	}.Build(), nil
}

func (p *plugin) resolveQQSongID(ctx context.Context, songMID string) int64 {
	if n, err := strconv.ParseInt(songMID, 10, 64); err == nil && n > 0 {
		return n
	}
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"songinfo": map[string]any{
			"module": "music.pf_song_detail_svr",
			"method": "get_song_detail_yqq",
			"param":  map[string]any{"song_mid": songMID, "song_type": 0},
		},
	})
	if err != nil {
		return 0
	}
	var resp struct {
		Songinfo struct {
			Data struct {
				TrackInfo struct {
					ID int64 `json:"id"`
				} `json:"track_info"`
			} `json:"data"`
		} `json:"songinfo"`
	}
	if json.Unmarshal(raw, &resp) == nil {
		return resp.Songinfo.Data.TrackInfo.ID
	}
	return 0
}

type qqGlobalCommentItem struct {
	CmID      string `json:"CmId"`
	SeqNo     string `json:"SeqNo"`
	Nick      string `json:"Nick"`
	Avatar    string `json:"Avatar"`
	Content   string `json:"Content"`
	PubTime   int64  `json:"PubTime"`
	PraiseNum int32  `json:"PraiseNum"`
	IsPraised int32  `json:"IsPraised"`
	Location  string `json:"Location"`
}

type qqGlobalCommentList struct {
	Total    int32                 `json:"Total"`
	HasMore  int32                 `json:"HasMore"`
	Comments []qqGlobalCommentItem `json:"Comments"`
}

func mapQQCommentList(list []qqGlobalCommentItem, section string) ([]*pluginv1.MusicComment, string) {
	seen := make(map[string]struct{}, len(list))
	out := make([]*pluginv1.MusicComment, 0, len(list))
	var lastSeq string
	for _, c := range list {
		if c.SeqNo != "" {
			lastSeq = c.SeqNo
		}
		text := strings.TrimSpace(strings.ReplaceAll(c.Content, `\n`, "\n"))
		if text == "" || c.CmID == "" {
			continue
		}
		if _, dup := seen[c.CmID]; dup {
			continue
		}
		seen[c.CmID] = struct{}{}
		out = append(out, pluginv1.MusicComment_builder{
			Id:        proto.String(c.CmID),
			Author:    proto.String(c.Nick),
			AvatarUrl: proto.String(qqHTTPS(c.Avatar)),
			Text:      proto.String(text),
			TimeMs:    proto.Int64(c.PubTime * 1000),
			Likes:     proto.Int32(c.PraiseNum),
			Liked:     proto.Bool(c.IsPraised == 1),
			Hot:       proto.Bool(section == "hot" || section == "recent_hot"),
			Section:   proto.String(section),
			Location:  proto.String(strings.TrimSpace(c.Location)),
			Cursor:    proto.String(c.SeqNo),
		}.Build())
	}
	return out, lastSeq
}

func (p *plugin) GetMusicTrackComments(ctx context.Context, req *pluginv1.GetMusicTrackCommentsRequest) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	songID := p.resolveQQSongID(ctx, strings.TrimSpace(req.GetTrackId()))
	if songID == 0 {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 20
	} else if limit > 25 {
		// QQ Music CommentRead rejects PageSize > 25 with code 10000.
		limit = 25
	}
	pageNum := int(req.GetOffset()) / limit
	cursor := strings.TrimSpace(req.GetCursor())
	section := strings.ToLower(strings.TrimSpace(req.GetSection()))
	bizID := strconv.FormatInt(songID, 10)

	var method string
	var param map[string]any
	switch section {
	case "recent_hot":
		method = "GetRecCommentList"
		param = map[string]any{
			"BizType":          1,
			"BizId":            bizID,
			"PageSize":         limit,
			"PageNum":          pageNum,
			"LastCommentSeqNo": cursor,
			"Flag":             1,
			"CmListUIVer":      1,
			"PicEnable":        1,
		}
	case "hot":
		method = "GetHotCommentList"
		param = map[string]any{
			"BizType":          1,
			"BizId":            bizID,
			"PageSize":         limit,
			"PageNum":          pageNum,
			"LastCommentSeqNo": cursor,
			"HotType":          1,
			"WithAirborne":     0,
			"PicEnable":        1,
		}
	case "latest":
		method = "GetNewCommentList"
		param = map[string]any{
			"BizType":          1,
			"BizId":            bizID,
			"PageSize":         limit,
			"PageNum":          pageNum,
			"LastCommentSeqNo": cursor,
			"HashTagID":        "",
			"WithHot":          0,
			"PicEnable":        1,
		}
	default:
		// Initial overview: one request returns 近期热评 (CommentList3), 精彩热评 (CommentList2), and 全部评论 (CommentList).
		section = "overview"
		method = "GetNewCommentList"
		param = map[string]any{
			"BizType":          1,
			"BizId":            bizID,
			"PageSize":         limit,
			"PageNum":          pageNum,
			"LastCommentSeqNo": cursor,
			"HashTagID":        "",
			"WithHot":          1,
			"PicEnable":        1,
		}
	}

	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"req": map[string]any{
			"module": "music.globalComment.CommentRead",
			"method": method,
			"param":  param,
		},
	})
	if err != nil {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	var payload struct {
		Req struct {
			Code int `json:"code"`
			Data struct {
				TotalCmNum   int32               `json:"TotalCmNum"`
				CommentList  qqGlobalCommentList `json:"CommentList"`
				CommentList2 qqGlobalCommentList `json:"CommentList2"`
				CommentList3 qqGlobalCommentList `json:"CommentList3"`
			} `json:"data"`
		} `json:"req"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Req.Code != 0 {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	d := payload.Req.Data
	total := d.CommentList.Total
	if total <= 0 {
		total = d.TotalCmNum
	}

	if section == "overview" {
		latest, latestCur := mapQQCommentList(d.CommentList.Comments, "latest")
		hot, hotCur := mapQQCommentList(d.CommentList2.Comments, "hot")
		recentHot, recentCur := mapQQCommentList(d.CommentList3.Comments, "recent_hot")
		return pluginv1.GetMusicTrackCommentsResponse_builder{
			Comments:            latest,
			Total:               proto.Int32(total),
			HasMore:             proto.Bool(d.CommentList.HasMore == 1),
			RecentHotComments:   recentHot,
			HasMoreRecentHot:    proto.Bool(d.CommentList3.HasMore == 1),
			HotComments:         hot,
			HasMoreHot:          proto.Bool(d.CommentList2.HasMore == 1),
			NextCursor:          proto.String(latestCur),
			NextHotCursor:       proto.String(hotCur),
			NextRecentHotCursor: proto.String(recentCur),
		}.Build(), nil
	}

	items, nextCur := mapQQCommentList(d.CommentList.Comments, section)
	return pluginv1.GetMusicTrackCommentsResponse_builder{
		Comments:   items,
		Total:      proto.Int32(total),
		HasMore:    proto.Bool(d.CommentList.HasMore == 1 && len(items) > 0),
		NextCursor: proto.String(nextCur),
	}.Build(), nil
}

func checkQQMusicuWrite(raw []byte) error {
	var res struct {
		Code int `json:"code"`
		Req  struct {
			Code    int    `json:"code"`
			Subcode int    `json:"subcode"`
			Msg     string `json:"msg"`
			Data    struct {
				Code    int    `json:"code"`
				Subcode int    `json:"subcode"`
				SubCode int    `json:"subCode"`
				Ret     int    `json:"ret"`
				RetCode int    `json:"retcode"`
				Msg     string `json:"msg"`
			} `json:"data"`
		} `json:"req"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil
	}
	isAuthErr := func(c int) bool { return c == 1000 || c == 200001 }
	if isAuthErr(res.Code) || isAuthErr(res.Req.Code) || isAuthErr(res.Req.Subcode) ||
		isAuthErr(res.Req.Data.Code) || isAuthErr(res.Req.Data.Subcode) || isAuthErr(res.Req.Data.SubCode) ||
		isAuthErr(res.Req.Data.Ret) || isAuthErr(res.Req.Data.RetCode) {
		return connect.NewError(connect.CodeUnauthenticated, "QQ Music session expired; please sign in again")
	}
	if res.Code != 0 || res.Req.Code != 0 || res.Req.Subcode != 0 ||
		res.Req.Data.Code != 0 || res.Req.Data.Subcode != 0 || res.Req.Data.SubCode != 0 ||
		res.Req.Data.Ret != 0 || res.Req.Data.RetCode != 0 {
		msg := strings.TrimSpace(res.Req.Data.Msg)
		if msg == "" {
			msg = strings.TrimSpace(res.Req.Msg)
		}
		return connect.Errorf(
			connect.CodeFailedPrecondition,
			"QQ Music rejected request (code=%d req=%d sub=%d data=%d/%d/%d/%d/%d %s)",
			res.Code, res.Req.Code, res.Req.Subcode,
			res.Req.Data.Code, res.Req.Data.Subcode, res.Req.Data.SubCode,
			res.Req.Data.Ret, res.Req.Data.RetCode, msg,
		)
	}
	return nil
}

func (p *plugin) SetMusicFavorite(ctx context.Context, req *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	cred := p.resolvedCred(ctx)
	if cred.Cookie == "" && cred.MusicKey == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to QQ Music first")
	}
	kind := strings.ToLower(strings.TrimSpace(req.GetKind()))
	id := strings.TrimSpace(req.GetId())
	fav := req.GetFavorite()

	switch kind {
	case "track":
		songID := p.resolveQQSongID(ctx, id)
		if songID == 0 {
			return nil, connect.NewError(connect.CodeNotFound, "track not found")
		}
		method := "DelSonglist"
		if fav {
			method = "AddSonglist"
		}
		// dirId 201 is QQ Music's standard "我喜欢" directory ID.
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.musicasset.PlaylistDetailWrite",
				"method": method,
				"param": map[string]any{
					"dirId": 201,
					"v_songInfo": []map[string]any{
						{"songType": 0, "songId": songID},
					},
				},
			},
		})
		if err != nil {
			return nil, err
		}
		if err := checkQQMusicuWrite(raw); err != nil {
			return nil, err
		}
	case "album":
		method := "CancelFavAlbum"
		if fav {
			method = "FavAlbum"
		}
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.musicasset.AlbumFavWrite",
				"method": method,
				"param":  map[string]any{"uin": cred.UIN, "v_albumMid": []string{id}},
			},
		})
		if err != nil {
			return nil, err
		}
		if err := checkQQMusicuWrite(raw); err != nil {
			return nil, err
		}
	case "artist":
		method := "CancelFollowArtist"
		if fav {
			method = "FollowArtist"
		}
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.musicasset.ArtistFollow",
				"method": method,
				"param":  map[string]any{"singerMid": id},
			},
		})
		if err != nil {
			return nil, err
		}
		if err := checkQQMusicuWrite(raw); err != nil {
			return nil, err
		}
	default:
		return nil, connect.Errorf(connect.CodeUnimplemented, "favoriting %q is not supported on QQ Music", kind)
	}
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(fav)}.Build(), nil
}

func (p *plugin) CheckMusicLiked(ctx context.Context, req *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	ids := req.GetTrackIds()
	if len(ids) == 0 {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	cred := p.resolvedCred(ctx)
	if cred.Cookie == "" && cred.MusicKey == "" {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	// Fast direct lookup via SongFavRead.IsSongFanByMid (handles unlimited liked library size in 1 RPC).
	if raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"req_0": map[string]any{
			"module": "music.musicasset.SongFavRead",
			"method": "IsSongFanByMid",
			"param":  map[string]any{"v_songMid": ids},
		},
	}); err == nil {
		var payload struct {
			Req0 struct {
				Code int `json:"code"`
				Data struct {
					MFan map[string]bool `json:"m_fan"`
				} `json:"data"`
			} `json:"req_0"`
		}
		if json.Unmarshal(raw, &payload) == nil && payload.Req0.Code == 0 && len(payload.Req0.Data.MFan) > 0 {
			out := make(map[string]bool, len(ids))
			for _, tid := range ids {
				if payload.Req0.Data.MFan[tid] {
					out[tid] = true
				}
			}
			return pluginv1.CheckMusicLikedResponse_builder{Liked: out}.Build(), nil
		}
	}
	return &pluginv1.CheckMusicLikedResponse{}, nil
}

func (p *plugin) resolveQQPlaylistDirID(ctx context.Context, playlistID string) int64 {
	disstid, err := strconv.ParseInt(strings.TrimSpace(playlistID), 10, 64)
	if err != nil || disstid == 0 {
		return 0
	}
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"req": map[string]any{
			"module": "music.srfDissInfo.aiDissInfo",
			"method": "uniform_get_Dissinfo",
			"param": map[string]any{
				"disstid":      disstid,
				"userinfo":     0,
				"tag":          0,
				"onlysonglist": 0,
				"song_begin":   0,
				"song_num":     1,
			},
		},
	})
	if err == nil {
		var payload struct {
			Req struct {
				Data struct {
					DirInfo struct {
						DirID int64 `json:"dirid"`
					} `json:"dirinfo"`
				} `json:"data"`
			} `json:"req"`
		}
		if json.Unmarshal(raw, &payload) == nil && payload.Req.Data.DirInfo.DirID > 0 {
			return payload.Req.Data.DirInfo.DirID
		}
	}
	return disstid
}

func (p *plugin) ManageMusicPlaylist(ctx context.Context, req *pluginv1.ManageMusicPlaylistRequest) (*pluginv1.ManageMusicPlaylistResponse, error) {
	cred := p.resolvedCred(ctx)
	if cred.Cookie == "" && cred.MusicKey == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to QQ Music first")
	}
	action := strings.ToLower(strings.TrimSpace(req.GetAction()))
	switch action {
	case "create":
		name := strings.TrimSpace(req.GetName())
		if name == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist name")
		}
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.musicasset.PlaylistBaseWrite",
				"method": "AddPlaylist",
				"param":  map[string]any{"dirName": name},
			},
		})
		if err != nil {
			return nil, err
		}
		if err := checkQQMusicuWrite(raw); err != nil {
			return nil, err
		}
		var payload struct {
			Req struct {
				Data struct {
					TID   int64 `json:"tid"`
					DirID int64 `json:"dirId"`
				} `json:"data"`
			} `json:"req"`
		}
		_ = json.Unmarshal(raw, &payload)
		idVal := payload.Req.Data.TID
		if idVal == 0 {
			idVal = payload.Req.Data.DirID
		}
		if idVal <= 0 {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "QQ Music did not return a created playlist ID")
		}
		return pluginv1.ManageMusicPlaylistResponse_builder{
			Playlist: pluginv1.MusicPlaylistRef_builder{
				Id:   proto.String(strconv.FormatInt(idVal, 10)),
				Name: proto.String(name),
				Mine: proto.Bool(true),
			}.Build(),
		}.Build(), nil

	case "rename":
		name := strings.TrimSpace(req.GetName())
		dirID := p.resolveQQPlaylistDirID(ctx, req.GetPlaylistId())
		if dirID == 0 || name == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or name")
		}
		// Read existing metadata so EditPlaylist with mask=95 preserves description, cover, tags, and visibility.
		var desc, picURL, tagList string
		dirShow := 1
		if curRaw, cerr := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.srfDissInfo.aiDissInfo",
				"method": "uniform_get_Dissinfo",
				"param":  map[string]any{"dirid": dirID, "optype": 3, "tag": 1, "userinfo": 0, "pic_dpi": 300},
			},
		}); cerr == nil {
			var cur struct {
				Req struct {
					Data struct {
						DirInfo struct {
							Desc    string `json:"desc"`
							PicURL  string `json:"picurl"`
							DirShow int    `json:"dir_show"`
							Tag     []struct {
								ID int64 `json:"id"`
							} `json:"tag"`
						} `json:"dirinfo"`
					} `json:"data"`
				} `json:"req"`
			}
			if json.Unmarshal(curRaw, &cur) == nil {
				desc = cur.Req.Data.DirInfo.Desc
				picURL = cur.Req.Data.DirInfo.PicURL
				if cur.Req.Data.DirInfo.DirShow == 1 || cur.Req.Data.DirInfo.DirShow == 2 {
					dirShow = cur.Req.Data.DirInfo.DirShow
				}
				var tags []string
				for _, t := range cur.Req.Data.DirInfo.Tag {
					if t.ID > 0 {
						tags = append(tags, strconv.FormatInt(t.ID, 10))
					}
				}
				tagList = strings.Join(tags, ",")
			}
		}
		if raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.musicasset.PlaylistBaseWrite",
				"method": "EditPlaylist",
				"param": map[string]any{
					"dirId":         dirID,
					"mask":          95,
					"dirNewName":    name,
					"dirNewDesc":    desc,
					"dirNewPicUrl":  picURL,
					"dirNewPicUrl2": "",
					"dirNewtaglist": tagList,
					"dirShow":       dirShow,
				},
			},
		}); err != nil {
			return nil, err
		} else if err := checkQQMusicuWrite(raw); err != nil {
			return nil, err
		}
		return pluginv1.ManageMusicPlaylistResponse_builder{
			Playlist: pluginv1.MusicPlaylistRef_builder{
				Id:   proto.String(req.GetPlaylistId()),
				Name: proto.String(name),
				Mine: proto.Bool(true),
			}.Build(),
		}.Build(), nil

	case "delete":
		dirID := p.resolveQQPlaylistDirID(ctx, req.GetPlaylistId())
		if dirID == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
		}
		if raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.musicasset.PlaylistBaseWrite",
				"method": "DelPlaylist",
				"param":  map[string]any{"dirId": dirID},
			},
		}); err != nil {
			return nil, err
		} else if err := checkQQMusicuWrite(raw); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	case "add_tracks", "remove_tracks":
		dirID := p.resolveQQPlaylistDirID(ctx, req.GetPlaylistId())
		if dirID == 0 || len(req.GetTrackIds()) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id or track_ids")
		}
		songs := make([]map[string]any, 0, len(req.GetTrackIds()))
		for _, mid := range req.GetTrackIds() {
			if sid := p.resolveQQSongID(ctx, strings.TrimSpace(mid)); sid > 0 {
				songs = append(songs, map[string]any{"songType": 0, "songId": sid})
			}
		}
		if len(songs) == 0 {
			return nil, connect.NewError(connect.CodeNotFound, "no valid tracks resolved")
		}
		method := "AddSonglist"
		if action == "remove_tracks" {
			method = "DelSonglist"
		}
		if raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.musicasset.PlaylistDetailWrite",
				"method": method,
				"param": map[string]any{
					"dirId":      dirID,
					"v_songInfo": songs,
				},
			},
		}); err != nil {
			return nil, err
		} else if err := checkQQMusicuWrite(raw); err != nil {
			return nil, err
		}
		return &pluginv1.ManageMusicPlaylistResponse{}, nil

	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported playlist action %q", action)
	}
}

func (p *plugin) PostMusicComment(ctx context.Context, req *pluginv1.PostMusicCommentRequest) (*pluginv1.PostMusicCommentResponse, error) {
	cred := p.resolvedCred(ctx)
	if cred.Cookie == "" && cred.MusicKey == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to QQ Music first")
	}
	text := strings.TrimSpace(req.GetText())
	if text == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "comment text is empty")
	}
	if len([]rune(text)) > 300 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "comment exceeds 300 characters")
	}
	songID := p.resolveQQSongID(ctx, strings.TrimSpace(req.GetTrackId()))
	if songID == 0 {
		return nil, connect.NewError(connect.CodeNotFound, "track not found")
	}
	raw, err := p.postMusicsSigned(ctx, map[string]any{
		"req_0": map[string]any{
			"module": "music.globalComment.CommentWriteServer",
			"method": "AddComment",
			"param": map[string]any{
				"BizType": 1,
				"BizId":   strconv.FormatInt(songID, 10),
				"Content": text,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code int `json:"code"`
		Req  struct {
			Code int `json:"code"`
			Data struct {
				SubCode   int    `json:"SubCode"`
				Msg       string `json:"Msg"`
				AddedCmID string `json:"AddedCmId"`
				VerifyURL string `json:"VerifyUrl"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("parse qq comment response: %w", err)
	}
	if payload.Code != 0 || payload.Req.Code != 0 || payload.Req.Data.SubCode != 0 {
		code := payload.Req.Data.SubCode
		if code == 0 {
			code = payload.Req.Code
		}
		if code == 0 {
			code = payload.Code
		}
		if code == 1000 || code == 200001 || payload.Req.Code == 1000 {
			return nil, connect.NewError(connect.CodeUnauthenticated, "QQ Music sign-in expired")
		}
		if payload.Req.Data.VerifyURL != "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "QQ Music requires verification before posting comments")
		}
		msg := strings.TrimSpace(payload.Req.Data.Msg)
		if msg == "" {
			msg = fmt.Sprintf("QQ Music rejected comment (code %d)", code)
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, msg)
	}
	cmID := strings.TrimSpace(payload.Req.Data.AddedCmID)
	if cmID == "" {
		cmID = fmt.Sprintf("local-%d", time.Now().UnixNano())
	}
	author := strings.TrimSpace(cred.Nick)
	if author == "" {
		author = "我"
	}
	return pluginv1.PostMusicCommentResponse_builder{
		Comment: pluginv1.MusicComment_builder{
			Id:        proto.String(cmID),
			Author:    proto.String(author),
			AvatarUrl: proto.String(qqHTTPS(cred.AvatarURL)),
			Text:      proto.String(text),
			TimeMs:    proto.Int64(time.Now().UnixMilli()),
			Hot:       proto.Bool(true),
			Section:   proto.String("recent_hot"),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) LikeMusicComment(ctx context.Context, req *pluginv1.LikeMusicCommentRequest) (*pluginv1.LikeMusicCommentResponse, error) {
	cred := p.resolvedCred(ctx)
	if cred.Cookie == "" && cred.MusicKey == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to QQ Music first")
	}
	cmID := strings.TrimSpace(req.GetCommentId())
	if cmID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "comment_id is empty")
	}
	cmd := 2
	if req.GetLike() {
		cmd = 1
	}
	q := url.Values{
		"cmd":        {strconv.Itoa(cmd)},
		"reqtype":    {"2"},
		"format":     {"json"},
		"inCharset":  {"utf8"},
		"outCharset": {"utf8"},
		"commentid":  {cmID},
		"g_tk":       {strconv.FormatInt(qqGTK(cred.MusicKey), 10)},
	}
	if cred.UIN != "" {
		q.Set("loginUin", cred.UIN)
	}
	raw, err := p.getLyricBase(ctx, "/base/fcgi-bin/fcg_global_comment_praise_h5.fcg?"+q.Encode())
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("parse qq praise response: %w", err)
	}
	if payload.Code != 0 {
		if payload.Code == 1000 || payload.Code == 200001 {
			return nil, connect.NewError(connect.CodeUnauthenticated, "QQ Music sign-in expired")
		}
		msg := strings.TrimSpace(payload.Msg)
		if msg == "" {
			msg = fmt.Sprintf("QQ Music rejected comment like (code %d)", payload.Code)
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, msg)
	}
	return pluginv1.LikeMusicCommentResponse_builder{Liked: proto.Bool(req.GetLike())}.Build(), nil
}

type qqResolvedStream struct {
	URL         string
	Format      string
	Quality     string
	BitrateKbps int32
	SourceName  string
	Headers     map[string]string
}

func (p *plugin) fetchQQMediaMID(ctx context.Context, mid string) string {
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"req_0": map[string]any{
			"module": "music.pf_song_detail_svr",
			"method": "get_song_detail_yqq",
			"param": map[string]any{
				"song_type": 0,
				"song_mid":  mid,
				"song_id":   "0",
			},
		},
	})
	if err != nil {
		return mid
	}
	var detail struct {
		Req0 struct {
			Data struct {
				TrackInfo struct {
					MID         string `json:"mid"`
					SongMID     string `json:"songmid"`
					StrMediaMID string `json:"strMediaMid"`
					MediaMID    string `json:"media_mid"`
					File        struct {
						MediaMID string `json:"media_mid"`
					} `json:"file"`
				} `json:"track_info"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if json.Unmarshal(raw, &detail) != nil {
		return mid
	}
	ti := detail.Req0.Data.TrackInfo
	for _, cand := range []string{ti.File.MediaMID, ti.StrMediaMID, ti.MediaMID} {
		if c := strings.TrimSpace(cand); c != "" {
			return c
		}
	}
	return mid
}

func isQQStreamHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "qq.com" || strings.HasSuffix(h, ".qq.com")
}

func selectQQStreamBase(sips []string) string {
	const fallback = "https://isure.stream.qqmusic.qq.com/"
	var httpFallback string
	for _, raw := range sips {
		u := strings.TrimSpace(raw)
		if u == "" || strings.HasPrefix(strings.ToLower(u), "http://ws") {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil || !isQQStreamHost(parsed.Hostname()) {
			continue
		}
		if strings.EqualFold(parsed.Scheme, "https") {
			return u
		}
		if strings.EqualFold(parsed.Scheme, "http") {
			if strings.EqualFold(parsed.Hostname(), "isure.stream.qqmusic.qq.com") {
				return fallback
			}
			if httpFallback == "" {
				httpFallback = u
			}
		}
	}
	if httpFallback != "" {
		return httpFallback
	}
	return fallback
}

func (p *plugin) resolveQQStream(ctx context.Context, mid, wantQuality string) (*qqResolvedStream, error) {
	mid = strings.TrimSpace(mid)
	if mid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing track_id")
	}
	cred := p.resolvedCred(ctx)
	hasSession := cred.MusicKey != "" || cred.Cookie != ""
	uin := cred.UIN
	if uin == "" {
		uin = "0"
	}
	mediaMID := p.fetchQQMediaMID(ctx, mid)
	guid := strconv.FormatInt(rand.Int64N(9_000_000_000)+1_000_000_000, 10)

	type qqQualityTier struct {
		prefix  string
		ext     string
		quality string
		bitrate int32
		label   string
	}
	allTiers := []qqQualityTier{
		{prefix: "F000", ext: ".flac", quality: "lossless", bitrate: 1000, label: "QQ Music FLAC"},
		{prefix: "M800", ext: ".mp3", quality: "high", bitrate: 320, label: "QQ Music 320k"},
		{prefix: "M500", ext: ".mp3", quality: "standard", bitrate: 128, label: "QQ Music 128k"},
		{prefix: "", ext: "", quality: "standard", bitrate: 128, label: "QQ Music Stream"},
	}
	want := strings.ToLower(strings.TrimSpace(wantQuality))
	startIdx := 0
	switch want {
	case "standard":
		startIdx = 2
	case "high":
		startIdx = 1
	case "lossless", "hires", "":
		startIdx = 0
	}

	type vkeyCall struct {
		module string
		method string
		authed bool
	}
	calls := []vkeyCall{{module: "vkey.GetVkeyServer", method: "CgiGetVkey", authed: false}}
	if hasSession {
		calls = []vkeyCall{
			{module: "music.vkey.GetVkey", method: "UrlGetVkey", authed: true},
			{module: "vkey.GetVkeyServer", method: "CgiGetVkey", authed: false},
		}
	}

	for _, tier := range allTiers[startIdx:] {
		for _, call := range calls {
			param := map[string]any{
				"guid":     guid,
				"songmid":  []string{mid},
				"songtype": []int{0},
				"uin":      uin,
			}
			if call.authed {
				param["ctx"] = 0
			} else {
				param["loginflag"] = 1
				param["platform"] = "20"
			}
			if tier.prefix != "" {
				param["filename"] = []string{tier.prefix + mid + mediaMID + tier.ext}
			}
			raw, err := p.postMusicuAuthed(ctx, map[string]any{
				"req_0": map[string]any{
					"module": call.module,
					"method": call.method,
					"param":  param,
				},
			})
			if err != nil {
				continue
			}
			var payload struct {
				Req0 struct {
					Data struct {
						SIP        []string `json:"sip"`
						MidURLInfo []struct {
							SongMID   string `json:"songmid"`
							Filename  string `json:"filename"`
							WifiURL   string `json:"wifiurl"`
							PURL      string `json:"purl"`
							Result    int    `json:"result"`
							IfPreview int    `json:"ifpreview"`
						} `json:"midurlinfo"`
					} `json:"data"`
				} `json:"req_0"`
			}
			if json.Unmarshal(raw, &payload) != nil {
				continue
			}
			baseURL, err := url.Parse(selectQQStreamBase(payload.Req0.Data.SIP))
			if err != nil {
				continue
			}
			for _, info := range payload.Req0.Data.MidURLInfo {
				if info.SongMID != "" && info.SongMID != mid {
					continue
				}
				// Reject explicit 30-second VIP preview clips so they never mask
				// cross-platform rescue or pollute the lossless cache / archive.
				if info.IfPreview != 0 {
					continue
				}
				rel := strings.TrimSpace(info.WifiURL)
				if rel == "" {
					rel = strings.TrimSpace(info.PURL)
				}
				if rel == "" {
					continue
				}
				lowRel := strings.ToLower(rel)
				if strings.Contains(lowRel, "rs02") || strings.Contains(lowRel, "try=1") || strings.Contains(lowRel, "preview=1") {
					continue
				}
				relURL, err := url.Parse(rel)
				if err != nil {
					continue
				}
				resolved := baseURL.ResolveReference(relURL)
				if (resolved.Scheme != "http" && resolved.Scheme != "https") || !isQQStreamHost(resolved.Hostname()) {
					continue
				}
				// Derive actual quality from the returned filename when QQ Music
				// silently downgrades an unauthenticated F000/M800 request.
				actualQuality := tier.quality
				actualBitrate := tier.bitrate
				actualLabel := tier.label
				fnUpper := strings.ToUpper(strings.TrimSpace(info.Filename))
				if fnUpper == "" {
					fnUpper = strings.ToUpper(path.Base(resolved.Path))
				}
				switch {
				case strings.HasPrefix(fnUpper, "F000") || strings.HasPrefix(fnUpper, "RS01") || strings.HasSuffix(fnUpper, ".FLAC"):
					actualQuality, actualBitrate, actualLabel = "lossless", 1000, "QQ Music FLAC"
				case strings.HasPrefix(fnUpper, "M800"):
					actualQuality, actualBitrate, actualLabel = "high", 320, "QQ Music 320k"
				case strings.HasPrefix(fnUpper, "M500") || strings.HasPrefix(fnUpper, "C400"):
					actualQuality, actualBitrate, actualLabel = "standard", 128, "QQ Music 128k"
				}
				format := strings.TrimPrefix(strings.ToLower(path.Ext(resolved.Path)), ".")
				if format == "" {
					format = strings.TrimPrefix(tier.ext, ".")
				}
				if format == "" {
					format = "m4a"
				}
				return &qqResolvedStream{
					URL:         resolved.String(),
					Format:      format,
					Quality:     actualQuality,
					BitrateKbps: actualBitrate,
					SourceName:  actualLabel,
					Headers: map[string]string{
						"Referer":    "https://y.qq.com/",
						"User-Agent": "Mozilla/5.0",
					},
				}, nil
			}
		}
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no playable stream for %s", mid)
}

func (p *plugin) GetMusicStream(ctx context.Context, req *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	st, err := p.resolveQQStream(ctx, req.GetTrackId(), req.GetQuality())
	if err != nil {
		return nil, err
	}
	return pluginv1.GetMusicStreamResponse_builder{
		Url:         proto.String(st.URL),
		Format:      proto.String(st.Format),
		Quality:     proto.String(st.Quality),
		BitrateKbps: proto.Int32(st.BitrateKbps),
		SourceName:  proto.String(st.SourceName),
		Headers:     st.Headers,
	}.Build(), nil
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// ============================================================================
// MusicPlatformService (QQ Music rich streaming endpoints)
// ============================================================================

func qqToMusicTrack(s qqSong) *pluginv1.MusicTrack {
	artists := make([]*pluginv1.MusicArtistRef, 0, len(s.Singer))
	for _, a := range s.Singer {
		if a.Name == "" {
			continue
		}
		img := ""
		if a.MID != "" {
			img = "https://y.gtimg.cn/music/photo_new/T001R300x300M000" + a.MID + ".jpg"
		}
		artists = append(artists, pluginv1.MusicArtistRef_builder{
			Id:       proto.String(a.MID),
			Name:     proto.String(a.Name),
			ImageUrl: proto.String(img),
		}.Build())
	}
	var alb *pluginv1.MusicAlbumRef
	if s.Album.Name != "" || s.Album.MID != "" {
		alb = pluginv1.MusicAlbumRef_builder{
			Id:       proto.String(s.Album.MID),
			Name:     proto.String(s.Album.Name),
			ImageUrl: proto.String(s.coverURL()),
		}.Build()
	}
	return pluginv1.MusicTrack_builder{
		Id:         proto.String(s.MID),
		Title:      proto.String(s.displayName()),
		Artists:    artists,
		Album:      alb,
		DurationMs: proto.Int64(int64(s.Interval) * 1000),
		CoverUrl:   proto.String(s.coverURL()),
		Year:       proto.Int32(int32(parseYear(s.TimePub))),
	}.Build()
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

func (p *plugin) postMusicuAuthed(ctx context.Context, body map[string]any) ([]byte, error) {
	cred := p.resolvedCred(ctx)
	if _, hasComm := body["comm"]; !hasComm {
		comm := map[string]any{
			"ct":     24,
			"cv":     0,
			"format": "json",
		}
		if cred.UIN != "" {
			comm["uin"] = cred.UIN
		}
		if cred.MusicKey != "" {
			comm["authst"] = cred.MusicKey
		}
		if cred.LoginType == "wechat" {
			comm["tmeLoginType"] = 1
		}
		body["comm"] = comm
	}
	return p.postMusicuWithCookie(ctx, body, cred.Cookie)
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

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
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

	// 1. Daily Picks / Pop picks
	dailySrc := payload.PopSongs.Data.SongInfoList
	if len(dailySrc) == 0 {
		dailySrc = payload.HotSongs.Data.SongInfoList
	}
	if len(dailySrc) > 0 {
		tracks := make([]*pluginv1.MusicTrack, 0, len(dailySrc))
		for _, s := range dailySrc {
			tracks = append(tracks, qqToMusicTrack(s))
		}
		title := "QQ Music Daily Picks"
		sub := "Trending picks refreshed for you"
		if zh {
			title = "QQ 音乐每日精选"
			sub = "结合流行趋势与你的口味精选"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:       proto.String("qq_daily"),
			Title:    proto.String(title),
			Subtitle: proto.String(sub),
			Kind:     proto.String("daily_picks"),
			Tracks:   tracks,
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
				ImageUrl: proto.String("https://y.gtimg.cn/music/photo_new/T002R500x500M000" + a.MID + ".jpg"),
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
				Id:     proto.String("qq_new_albums"),
				Title:  proto.String(title),
				Kind:   proto.String("albums"),
				Albums: albs,
			}.Build())
		}
	}

	// 4. Radio Stations
	stTitle := "QQ Music Radio"
	stHotName, stHotDesc := "Hot Pop Radio", "Non-stop popular hits from QQ Music"
	stNewName, stNewDesc := "Fresh Releases Radio", "Latest trending new songs"
	if zh {
		stTitle = "QQ 音乐电台"
		stHotName, stHotDesc = "热歌随心听", "连播 QQ 音乐当下最热单曲"
		stNewName, stNewDesc = "新歌速递电台", "不断发现华语与全球新歌"
	}
	var hotCover, popCover string
	if len(payload.HotSongs.Data.SongInfoList) > 0 {
		hotCover = payload.HotSongs.Data.SongInfoList[0].coverURL()
	}
	if len(payload.PopSongs.Data.SongInfoList) > 0 {
		popCover = payload.PopSongs.Data.SongInfoList[0].coverURL()
	}
	sections = append(sections, pluginv1.MusicSection_builder{
		Id:    proto.String("qq_stations"),
		Title: proto.String(stTitle),
		Kind:  proto.String("stations"),
		Stations: []*pluginv1.MusicStationRef{
			pluginv1.MusicStationRef_builder{Id: proto.String("qq_radio_hot"), Name: proto.String(stHotName), Description: proto.String(stHotDesc), ImageUrl: proto.String(hotCover)}.Build(),
			pluginv1.MusicStationRef_builder{Id: proto.String("qq_radio_new"), Name: proto.String(stNewName), Description: proto.String(stNewDesc), ImageUrl: proto.String(popCover)}.Build(),
		},
	}.Build())

	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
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
	default:
		addReq("songs", 0, min(limit, 15))
		addReq("albums", 2, 8)
		addReq("artists", 9, 6)
		addReq("playlists", 3, 8)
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
		pic := qqHTTPS(a.AlbumPic)
		if pic == "" {
			pic = "https://y.gtimg.cn/music/photo_new/T002R500x500M000" + a.AlbumMID + ".jpg"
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
		pic := qqHTTPS(ar.SingerPic)
		if pic == "" {
			pic = "https://y.gtimg.cn/music/photo_new/T001R500x500M000" + ar.SingerMID + ".jpg"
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
	alb := pluginv1.MusicAlbumRef_builder{
		Id:          proto.String(mid),
		Name:        proto.String(info.AlbumName),
		ImageUrl:    proto.String("https://y.gtimg.cn/music/photo_new/T002R500x500M000" + mid + ".jpg"),
		Artists:     arts,
		Released:    proto.String(info.PublishDate),
		Description: proto.String(info.Desc),
		TrackCount:  proto.Int32(int32(len(tracks))),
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
		ImageUrl: proto.String("https://y.gtimg.cn/music/photo_new/T001R500x500M000" + mid + ".jpg"),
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
			ImageUrl: proto.String("https://y.gtimg.cn/music/photo_new/T002R500x500M000" + a.AlbumMID + ".jpg"),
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
	}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	idStr := strings.TrimSpace(req.GetPlaylistId())
	if idStr == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
	}
	disstid, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid playlist_id %q", idStr)
	}
	raw, err := p.postMusicuAuthed(ctx, map[string]any{
		"req": map[string]any{
			"module": "music.srfDissInfo.aiDissInfo",
			"method": "uniform_get_Dissinfo",
			"param": map[string]any{
				"disstid":      disstid,
				"userinfo":     1,
				"tag":          1,
				"onlysonglist": 0,
				"song_begin":   0,
				"song_num":     100,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Req struct {
			Data struct {
				DirInfo struct {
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
		return nil, err
	}
	di := payload.Req.Data.DirInfo
	tracks := make([]*pluginv1.MusicTrack, 0, len(payload.Req.Data.SongList))
	for _, s := range payload.Req.Data.SongList {
		if s.MID != "" {
			tracks = append(tracks, qqToMusicTrack(s))
		}
	}
	pl := pluginv1.MusicPlaylistRef_builder{
		Id:          proto.String(idStr),
		Name:        proto.String(di.Title),
		ImageUrl:    proto.String(qqHTTPS(di.PicURL)),
		Description: proto.String(strings.TrimSpace(di.Desc)),
		Owner:       proto.String(di.Creator.Nick),
		TrackCount:  proto.Int32(max(di.SongNum, int32(len(tracks)))),
		PlayCount:   proto.Int64(di.Listen),
	}.Build()
	return pluginv1.GetMusicPlaylistResponse_builder{Playlist: pl, Tracks: tracks}.Build(), nil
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
	raw, err := p.getLyricBase(ctx, "/rsc/fcgi-bin/fcg_get_profile_homepage.fcg?cid=205360838&userid="+url.QueryEscape(uin)+"&reqfrom=1&format=json")
	if err != nil {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(true)}.Build(), nil
	}
	var payload struct {
		Data struct {
			MyMusic []struct {
				ID       string `json:"id"`
				Title    string `json:"title"`
				PicURL   string `json:"picurl"`
				Subtitle string `json:"subtitle"`
				Num0     int32  `json:"num0"`
			} `json:"mymusic"`
			MyDiss struct {
				List []struct {
					DissID   int64  `json:"dissid"`
					Title    string `json:"title"`
					PicURL   string `json:"picurl"`
					Subtitle string `json:"subtitle"`
				} `json:"list"`
			} `json:"mydiss"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &payload)

	resp := pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(true)}
	var likedPlaylistID string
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
		idStr := strconv.FormatInt(d.DissID, 10)
		resp.MyPlaylists = append(resp.MyPlaylists, pluginv1.MusicPlaylistRef_builder{
			Id:       proto.String(idStr),
			Name:     proto.String(d.Title),
			ImageUrl: proto.String(qqHTTPS(d.PicURL)),
			Mine:     proto.Bool(true),
		}.Build())
	}

	// Fetch liked tracks from the user's "我喜欢" playlist if found.
	if likedPlaylistID != "" {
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
	topID := 26
	name := "QQ Music Radio"
	if req.GetStationId() == "qq_radio_new" {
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
		Station: pluginv1.MusicStationRef_builder{Id: proto.String(req.GetStationId()), Name: proto.String(name)}.Build(),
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

func (p *plugin) GetMusicTrackComments(ctx context.Context, req *pluginv1.GetMusicTrackCommentsRequest) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	songID := p.resolveQQSongID(ctx, strings.TrimSpace(req.GetTrackId()))
	if songID == 0 {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	pageNum := int(req.GetOffset()) / limit
	u := fmt.Sprintf("/base/fcgi-bin/fcg_global_comment_h5.fcg?biztype=1&topid=%d&cmd=8&pagenum=%d&pagesize=%d&needmusiccrit=0&format=json", songID, pageNum, limit)
	raw, err := p.getLyricBase(ctx, u)
	if err != nil {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	type qqCommentItem struct {
		CommentID string `json:"commentid"`
		Nick      string `json:"nick"`
		AvatarURL string `json:"avatarurl"`
		Content   string `json:"rootcommentcontent"`
		Time      int64  `json:"time"`
		PraiseNum int32  `json:"praisenum"`
	}
	var payload struct {
		Comment struct {
			CommentTotal int32           `json:"commenttotal"`
			CommentList  []qqCommentItem `json:"commentlist"`
		} `json:"comment"`
		HotComment struct {
			CommentList []qqCommentItem `json:"commentlist"`
		} `json:"hot_comment"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	seen := make(map[string]struct{})
	var out []*pluginv1.MusicComment
	appendList := func(list []qqCommentItem, hot bool) {
		for _, c := range list {
			text := strings.TrimSpace(c.Content)
			if text == "" {
				continue
			}
			if _, ok := seen[c.CommentID]; ok {
				continue
			}
			seen[c.CommentID] = struct{}{}
			out = append(out, pluginv1.MusicComment_builder{
				Id:        proto.String(c.CommentID),
				Author:    proto.String(c.Nick),
				AvatarUrl: proto.String(qqHTTPS(c.AvatarURL)),
				Text:      proto.String(text),
				TimeMs:    proto.Int64(c.Time * 1000),
				Likes:     proto.Int32(c.PraiseNum),
				Hot:       proto.Bool(hot),
			}.Build())
		}
	}
	if pageNum == 0 {
		appendList(payload.HotComment.CommentList, true)
	}
	appendList(payload.Comment.CommentList, false)
	return pluginv1.GetMusicTrackCommentsResponse_builder{
		Comments: out,
		Total:    proto.Int32(payload.Comment.CommentTotal),
		HasMore:  proto.Bool(len(payload.Comment.CommentList) >= limit),
	}.Build(), nil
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
		_, err := p.postMusicuAuthed(ctx, map[string]any{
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
	case "artist":
		method := "CancelFollowArtist"
		if fav {
			method = "FollowArtist"
		}
		_, err := p.postMusicuAuthed(ctx, map[string]any{
			"req": map[string]any{
				"module": "music.musicasset.ArtistFollow",
				"method": method,
				"param":  map[string]any{"singerMid": id},
			},
		})
		if err != nil {
			return nil, err
		}
	default:
		// Best-effort acceptance for album/playlist bookmarking.
	}
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(fav)}.Build(), nil
}

func (p *plugin) GetMusicStream(ctx context.Context, req *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	mid := strings.TrimSpace(req.GetTrackId())
	if mid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing track_id")
	}
	cred := p.resolvedCred(ctx)
	uin := cred.UIN
	if uin == "" {
		uin = "0"
	}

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
	want := strings.ToLower(strings.TrimSpace(req.GetQuality()))
	startIdx := 0
	switch want {
	case "standard":
		startIdx = 2
	case "high":
		startIdx = 1
	case "lossless", "hires", "":
		startIdx = 0
	}

	for _, tier := range allTiers[startIdx:] {
		param := map[string]any{
			"guid":      "mavio",
			"songmid":   []string{mid},
			"songtype":  []int{0},
			"uin":       uin,
			"loginflag": 1,
			"platform":  "20",
		}
		if tier.prefix != "" {
			param["filename"] = []string{tier.prefix + mid + mid + tier.ext}
		}
		raw, err := p.postMusicuAuthed(ctx, map[string]any{
			"req_0": map[string]any{
				"module": "vkey.GetVkeyServer",
				"method": "CgiGetVkey",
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
						PURL string `json:"purl"`
					} `json:"midurlinfo"`
				} `json:"data"`
			} `json:"req_0"`
		}
		if json.Unmarshal(raw, &payload) != nil {
			continue
		}
		sip := "https://isure.stream.qqmusic.qq.com/"
		if len(payload.Req0.Data.SIP) > 0 && payload.Req0.Data.SIP[0] != "" {
			sip = payload.Req0.Data.SIP[0]
		}
		for _, info := range payload.Req0.Data.MidURLInfo {
			if info.PURL == "" {
				continue
			}
			format := strings.TrimPrefix(tier.ext, ".")
			if format == "" {
				format = "m4a"
			}
			return pluginv1.GetMusicStreamResponse_builder{
				Url:         proto.String(sip + info.PURL),
				Format:      proto.String(format),
				Quality:     proto.String(tier.quality),
				BitrateKbps: proto.Int32(tier.bitrate),
				SourceName:  proto.String(tier.label),
				Headers:     map[string]string{"Referer": "https://y.qq.com/"},
			}.Build(), nil
		}
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no playable stream for %s", mid)
}

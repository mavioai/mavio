package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strconv"
	"strings"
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
			SearchKinds:     []string{"tracks", "albums", "artists", "playlists"},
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
			PostComment:     proto.Bool(false),
			LikeComment:     proto.Bool(true),
			Stream:          proto.Bool(true),
			RequestHeaders: []*pluginv1.MusicHeaderRule{
				pluginv1.MusicHeaderRule_builder{
					Hosts: []string{"*.music.126.net", "*.music.163.com", "music.163.com"},
					Kinds: []string{"audio"},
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
	return pluginv1.MusicTrack_builder{
		Id:         proto.String(strconv.FormatInt(s.ID, 10)),
		Title:      proto.String(s.Name),
		Artists:    artists,
		Album:      alb,
		DurationMs: proto.Int64(s.durationMS()),
		CoverUrl:   proto.String(neteaseCoverTemplate(s.picURL())),
		Year:       proto.Int32(year),
	}.Build()
}

func (p *plugin) doGetFast(ctx context.Context, endpoint string) ([]byte, error) {
	fctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return p.doGet(fctx, endpoint)
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	var sections []*pluginv1.MusicSection

	// 1. Daily Picks: personalized daily songs if signed in, else Soaring chart.
	var dailyTracks []*pluginv1.MusicTrack
	if p.resolvedCookie(ctx) != "" {
		if raw, err := p.doGetFast(ctx, "/api/v3/discovery/recommend/songs"); err == nil {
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
		}
	}
	if len(dailyTracks) == 0 {
		fctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		songs, err := p.fetchPlaylistTracks(fctx, "19723756")
		cancel()
		if err == nil {
			for i, s := range songs {
				if i >= 20 {
					break
				}
				dailyTracks = append(dailyTracks, neteaseSongToMusicTrack(s))
			}
		}
	}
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

	// 2. Recommended Playlists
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
	}

	// 3. New Albums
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
			albs := make([]*pluginv1.MusicAlbumRef, 0, len(payload.Albums))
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
	}

	// 4. Personal FM Station
	fmTitle, fmName, fmDesc := "NetEase Radio", "Personal FM", "Endless personalized music stream"
	if zh {
		fmTitle, fmName, fmDesc = "网易云电台", "私人 FM", "懂你口味的无限连播电台"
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
			pluginv1.MusicStationRef_builder{
				Id:          proto.String("netease_personal_fm"),
				Name:        proto.String(fmName),
				Description: proto.String(fmDesc),
				ImageUrl:    proto.String(fmCover),
			}.Build(),
		},
	}.Build())

	// 5. Explore Channels
	chTitle := "NetEase Channels"
	chPl, chPlSub := "Curated Playlists", "Top recommended playlists on NetEase"
	chAlb, chAlbSub := "New Releases", "Chinese & global new albums"
	chArt, chArtSub := "Popular Artists", "Trending artists right now"
	chSoar, chSoarSub := "Soaring Chart", "Fastest rising tracks today"
	if zh {
		chTitle = "网易云精选频道"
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
		if offset > 0 {
			params.Set("offset", strconv.Itoa(offset))
		}
		raw, err := p.doGet(ctx, "/api/search/get/web?"+params.Encode())
		if err != nil {
			return nil
		}
		return raw
	}

	if kind == "all" || kind == "tracks" {
		if raw := searchType(1, limit); len(raw) > 0 {
			var payload struct {
				Result struct {
					Songs []neteaseSong `json:"songs"`
				} `json:"result"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				for _, s := range payload.Result.Songs {
					resp.Tracks = append(resp.Tracks, neteaseSongToMusicTrack(s))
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
	if albRaw, err := p.doGet(ctx, "/api/artist/albums/"+url.PathEscape(id)+"?limit=20"); err == nil {
		var albPayload struct {
			HotAlbums []struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				PicURL      string `json:"picUrl"`
				PublishTime int64  `json:"publishTime"`
				Size        int32  `json:"size"`
			} `json:"hotAlbums"`
		}
		if json.Unmarshal(albRaw, &albPayload) == nil {
			for _, a := range albPayload.HotAlbums {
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
		}
	}
	return pluginv1.GetMusicArtistResponse_builder{
		Artist: artist,
		Tracks: tracks,
		Albums: albums,
	}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	id := strings.TrimSpace(req.GetPlaylistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
	}
	raw, err := p.doGet(ctx, "/api/v6/playlist/detail?id="+url.QueryEscape(id)+"&n=100")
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
			Tracks []neteaseSong `json:"tracks"`
		} `json:"playlist"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	pl := payload.Playlist
	tracks := make([]*pluginv1.MusicTrack, 0, len(pl.Tracks))
	for _, s := range pl.Tracks {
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

	if raw, err := p.doGet(ctx, "/api/user/playlist?uid="+url.QueryEscape(uid)+"&limit=50"); err == nil {
		var payload struct {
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
		if json.Unmarshal(raw, &payload) == nil {
			var likedPlID string
			for _, pl := range payload.Playlist {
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
			if likedPlID != "" {
				if plResp, err := p.GetMusicPlaylist(ctx, pluginv1.GetMusicPlaylistRequest_builder{PlaylistId: proto.String(likedPlID)}.Build()); err == nil {
					for _, tr := range plResp.GetTracks() {
						tr.SetLiked(true)
						resp.LikedTracks = append(resp.LikedTracks, tr)
					}
				}
			}
		}
	}
	return resp.Build(), nil
}

func (p *plugin) GetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	var tracks []*pluginv1.MusicTrack
	if p.resolvedCookie(ctx) != "" {
		if raw, err := p.doGet(ctx, "/api/v1/radio/get"); err == nil {
			var payload struct {
				Data []neteaseSong `json:"data"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				for _, s := range payload.Data {
					tracks = append(tracks, neteaseSongToMusicTrack(s))
				}
			}
		}
	}
	if len(tracks) == 0 {
		if songs, err := p.fetchPlaylistTracks(ctx, "19723756"); err == nil {
			rand.Shuffle(len(songs), func(i, j int) { songs[i], songs[j] = songs[j], songs[i] })
			for i, s := range songs {
				if i >= 15 {
					break
				}
				tracks = append(tracks, neteaseSongToMusicTrack(s))
			}
		}
	}
	return pluginv1.GetMusicStationTracksResponse_builder{
		Station: pluginv1.MusicStationRef_builder{
			Id:   proto.String(req.GetStationId()),
			Name: proto.String("Personal FM"),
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
	if section == "" || section == "overview" {
		hot := buildList(payload.HotComments, "hot")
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
		_, err := p.doGet(ctx, "/api/radio/like?trackId="+url.QueryEscape(id)+"&like="+likeStr)
		if err != nil {
			return nil, err
		}
	case "album":
		tVal := "2"
		if fav {
			tVal = "1"
		}
		_, err := p.doGet(ctx, "/api/album/sub?id="+url.QueryEscape(id)+"&t="+tVal)
		if err != nil {
			return nil, err
		}
	case "artist":
		ep := "/api/artist/unsub?artistId="
		if fav {
			ep = "/api/artist/sub?artistId="
		}
		_, err := p.doGet(ctx, ep+url.QueryEscape(id))
		if err != nil {
			return nil, err
		}
	case "playlist":
		tVal := "2"
		if fav {
			tVal = "1"
		}
		_, err := p.doGet(ctx, "/api/playlist/subscribe?id="+url.QueryEscape(id)+"&t="+tVal)
		if err != nil {
			return nil, err
		}
	}
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(fav)}.Build(), nil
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
	raw, err := p.doGetFast(ctx, "/api/song/like/get?uid="+url.QueryEscape(prof.GetAccountId()))
	if err != nil {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	var payload struct {
		IDs []int64 `json:"ids"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	likedSet := make(map[string]struct{}, len(payload.IDs))
	for _, id := range payload.IDs {
		likedSet[strconv.FormatInt(id, 10)] = struct{}{}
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
		var payload struct {
			ID int64 `json:"id"`
		}
		_ = json.Unmarshal(raw, &payload)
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
		if _, err := p.doGet(ctx, "/api/playlist/update/name?id="+url.QueryEscape(id)+"&name="+url.QueryEscape(name)); err != nil {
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
		if _, err := p.doGet(ctx, "/api/playlist/remove?ids=["+url.QueryEscape(id)+"]"); err != nil {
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
		trackIDs := "[" + strings.Join(req.GetTrackIds(), ",") + "]"
		if _, err := p.doGet(ctx, "/api/playlist/manipulate/tracks?op="+op+"&pid="+url.QueryEscape(id)+"&trackIds="+url.QueryEscape(trackIDs)); err != nil {
			return nil, err
		}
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

	// Try v1 quality-aware endpoint first, fall back to classic player/url.
	if raw, err := p.doGet(ctx, "/api/song/enhance/player/url/v1?ids=["+url.QueryEscape(id)+"]&level="+url.QueryEscape(level)+"&encodeType=flac"); err == nil {
		var payload struct {
			Data []struct {
				URL   string `json:"url"`
				BR    int32  `json:"br"`
				Type  string `json:"type"`
				Level string `json:"level"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &payload) == nil && len(payload.Data) > 0 && payload.Data[0].URL != "" {
			d := payload.Data[0]
			kbps := d.BR / 1000
			label := fmt.Sprintf("NetEase %dkbps", kbps)
			if strings.EqualFold(d.Type, "flac") || d.Level == "lossless" || d.Level == "hires" {
				label = "NetEase FLAC"
			}
			return pluginv1.GetMusicStreamResponse_builder{
				Url:         proto.String(d.URL),
				Format:      proto.String(strings.ToLower(d.Type)),
				Quality:     proto.String(d.Level),
				BitrateKbps: proto.Int32(kbps),
				SourceName:  proto.String(label),
				Headers:     map[string]string{"Referer": "https://music.163.com/"},
			}.Build(), nil
		}
	}

	raw, err := p.doGet(ctx, "/api/song/enhance/player/url?ids=["+url.QueryEscape(id)+"]&br=320000")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			URL  string `json:"url"`
			BR   int32  `json:"br"`
			Type string `json:"type"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || len(payload.Data) == 0 || payload.Data[0].URL == "" {
		return nil, connect.Errorf(connect.CodeNotFound, "no playable stream for %s", id)
	}
	d := payload.Data[0]
	return pluginv1.GetMusicStreamResponse_builder{
		Url:         proto.String(d.URL),
		Format:      proto.String(strings.ToLower(d.Type)),
		Quality:     proto.String("high"),
		BitrateKbps: proto.Int32(d.BR / 1000),
		SourceName:  proto.String(fmt.Sprintf("NetEase %dkbps", d.BR/1000)),
		Headers:     map[string]string{"Referer": "https://music.163.com/"},
	}.Build(), nil
}

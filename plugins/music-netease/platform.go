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
			ImageUrl: proto.String(neteaseHTTPS(s.picURL())),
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
		CoverUrl:   proto.String(neteaseHTTPS(s.picURL())),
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
					ImageUrl:    proto.String(neteaseHTTPS(r.PicURL)),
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
					ImageUrl:   proto.String(neteaseHTTPS(a.PicURL)),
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
				Id:     proto.String("netease_new_albums"),
				Title:  proto.String(title),
				Kind:   proto.String("albums"),
				Albums: albs,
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
						ImageUrl:   proto.String(neteaseHTTPS(a.PicURL)),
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
						ImageUrl: proto.String(neteaseHTTPS(pic)),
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
						ImageUrl:    proto.String(neteaseHTTPS(pl.CoverImgURL)),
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
			tr.SetCoverUrl(neteaseHTTPS(payload.Album.PicURL))
		}
		tracks = append(tracks, tr)
	}
	alb := pluginv1.MusicAlbumRef_builder{
		Id:          proto.String(id),
		Name:        proto.String(payload.Album.Name),
		ImageUrl:    proto.String(neteaseHTTPS(payload.Album.PicURL)),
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
		ImageUrl:  proto.String(neteaseHTTPS(payload.Artist.PicURL)),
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
					ImageUrl:   proto.String(neteaseHTTPS(a.PicURL)),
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
		ImageUrl:    proto.String(neteaseHTTPS(pl.CoverImgURL)),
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
					ImageUrl:    proto.String(neteaseHTTPS(pl.CoverImgURL)),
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
	var out []*pluginv1.MusicComment
	add := func(list []neComment, hot bool) {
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
				Id:        proto.String(strconv.FormatInt(c.CommentID, 10)),
				Author:    proto.String(c.User.Nickname),
				AvatarUrl: proto.String(neteaseHTTPS(c.User.AvatarURL)),
				Text:      proto.String(text),
				TimeMs:    proto.Int64(c.Time),
				Likes:     proto.Int32(c.LikedCount),
				Liked:     proto.Bool(c.Liked),
				Hot:       proto.Bool(hot),
			}.Build())
		}
	}
	if offset == 0 {
		add(payload.HotComments, true)
	}
	add(payload.Comments, false)
	return pluginv1.GetMusicTrackCommentsResponse_builder{
		Comments: out,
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

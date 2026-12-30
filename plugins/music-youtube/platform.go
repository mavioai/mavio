package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/plugin/guest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func (p *plugin) userCacheKey(ctx context.Context) string {
	uid := strings.TrimSpace(guest.AccountUserID(ctx))
	c := p.resolvedCred(ctx)
	cred := strings.TrimSpace(c.AccessToken) + "|" + strings.TrimSpace(c.CookiesTxt)
	if cred == "|" {
		if uid != "" {
			return "u:" + uid
		}
		return "anon"
	}
	sum := sha256.Sum256([]byte(cred))
	return "u:" + uid + ":" + hex.EncodeToString(sum[:8])
}

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			DailyPicks:      proto.Bool(false),
			Browse:          proto.Bool(true),
			SearchKinds:     []string{"tracks", "albums", "artists", "playlists", "videos"},
			Album:           proto.Bool(true),
			Artist:          proto.Bool(true),
			Playlist:        proto.Bool(true),
			UserLibrary:     proto.Bool(true),
			Stations:        proto.Bool(true),
			Comments:        proto.Bool(true),
			LikeTrack:       proto.Bool(true),
			SaveAlbum:       proto.Bool(false),
			FollowArtist:    proto.Bool(false),
			SavePlaylist:    proto.Bool(false),
			ManagePlaylists: proto.Bool(false),
			PostComment:     proto.Bool(false),
			LikeComment:     proto.Bool(false),
			Stream:          proto.Bool(true),
			MusicVideo:      proto.Bool(true),
			RequestHeaders: []*pluginv1.MusicHeaderRule{
				pluginv1.MusicHeaderRule_builder{
					Hosts:   []string{"*.googlevideo.com", "googlevideo.com"},
					Kinds:   []string{"audio", "video"},
					Headers: map[string]string{"User-Agent": ytVisionUA},
				}.Build(),
			},
		}.Build(),
	}.Build(), nil
}

func ytItemToMusicTrack(it ytSearchItem) *pluginv1.MusicTrack {
	var arts []*pluginv1.MusicArtistRef
	if it.Artist != "" {
		arts = append(arts, pluginv1.MusicArtistRef_builder{Name: proto.String(it.Artist)}.Build())
	}
	return pluginv1.MusicTrack_builder{
		Id:       proto.String(it.VideoID),
		Title:    proto.String(it.Title),
		Artists:  arts,
		CoverUrl: proto.String(it.Thumbnail),
		MvId:     proto.String(it.VideoID),
	}.Build()
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	prof := ytClientWebRemix(req.GetLanguage())
	started := time.Now()

	var sections []*pluginv1.MusicSection
	page1Ctx, cancel1 := context.WithTimeout(ctx, 5*time.Second)
	ans, err := p.callInnertube(page1Ctx, "browse", map[string]any{"browseId": "FEmusic_home"}, prof)
	cancel1()
	if err == nil {
		sections = append(sections, p.ytSectionsOf(ctx, ans)...)
		tok := ytNextToken(ytFindOne(ans, "sectionListRenderer"))
		// Bound continuation fetches so slow proxy responses never eat the RPC
		// deadline and drop already-loaded home shelves + stations/explore links.
		for i := 0; tok != "" && i < 2 && time.Since(started) < 4*time.Second; i++ {
			contCtx, cancelCont := context.WithTimeout(ctx, 2500*time.Millisecond)
			more, merr := p.callInnertube(contCtx, "browse", map[string]any{"continuation": tok}, prof)
			cancelCont()
			if merr != nil {
				break
			}
			sections = append(sections, p.ytSectionsOf(ctx, more)...)
			tok = ytNextToken(ytFindOne(more, "sectionListContinuation"))
		}
	}

	if len(sections) == 0 && time.Since(started) < 6*time.Second {
		searchCtx, cancelSearch := context.WithTimeout(ctx, 3*time.Second)
		items, serr := p.innertubeSearch(searchCtx, "top music hits")
		cancelSearch()
		if serr == nil && len(items) > 0 {
			tracks := make([]*pluginv1.MusicTrack, 0, min(len(items), 15))
			for i, it := range items {
				if i >= 15 {
					break
				}
				tracks = append(tracks, ytItemToMusicTrack(it))
			}
			title := "YouTube Music Trending"
			if zh {
				title = "YouTube Music 热门趋势"
			}
			sections = append(sections, pluginv1.MusicSection_builder{
				Id:       proto.String("yt_trending"),
				Title:    proto.String(title),
				Kind:     proto.String("tracks"),
				Tracks:   tracks,
				MorePage: proto.String("charts"),
			}.Build())
		}
	}

	// Add Radio & Browse channels.
	radTitle, radName, radDesc := "YouTube Music Radio", "AutoMix Radio", "Songs like the one you played last"
	chTitle, chCharts, chChartsSub, chNew, chNewSub := "YouTube Music Explore", "Charts", "Top songs & trending charts", "New Releases", "Latest albums & singles"
	if zh {
		radTitle, radName, radDesc = "YouTube Music 电台", "随心听电台", "根据你最近听过的歌曲自动延展"
		chTitle, chCharts, chChartsSub, chNew, chNewSub = "YouTube Music 探索", "排行榜", "全球与地区热门音乐榜单", "新歌速递", "最新发行专辑与单曲"
	}
	var cover string
	for _, s := range sections {
		if len(s.GetTracks()) > 0 {
			cover = s.GetTracks()[0].GetCoverUrl()
			break
		}
		if len(s.GetAlbums()) > 0 {
			cover = s.GetAlbums()[0].GetImageUrl()
			break
		}
	}
	sections = append(sections,
		pluginv1.MusicSection_builder{
			Id:    proto.String("yt_stations"),
			Title: proto.String(radTitle),
			Kind:  proto.String("stations"),
			Stations: []*pluginv1.MusicStationRef{
				pluginv1.MusicStationRef_builder{
					Id:          proto.String("radio"),
					Name:        proto.String(radName),
					Description: proto.String(radDesc),
					ImageUrl:    proto.String(cover),
				}.Build(),
			},
		}.Build(),
		pluginv1.MusicSection_builder{
			Id:    proto.String("yt_channels"),
			Title: proto.String(chTitle),
			Kind:  proto.String("links"),
			Links: []*pluginv1.MusicLink{
				pluginv1.MusicLink_builder{Title: proto.String(chCharts), Subtitle: proto.String(chChartsSub), ImageUrl: proto.String(cover), Page: proto.String("charts")}.Build(),
				pluginv1.MusicLink_builder{Title: proto.String(chNew), Subtitle: proto.String(chNewSub), ImageUrl: proto.String(cover), Page: proto.String("new")}.Build(),
			},
		}.Build(),
	)

	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) GetMusicBrowse(ctx context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	page := strings.TrimSpace(req.GetPage())
	var browseID, title string
	switch page {
	case "charts", "trending":
		browseID = "FEmusic_charts"
		title = "YouTube Music Charts"
		if zh {
			title = "YouTube Music 排行榜"
		}
	case "new", "new_releases":
		browseID = "FEmusic_new_releases"
		title = "YouTube Music New Releases"
		if zh {
			title = "YouTube Music 新歌速递"
		}
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown browse page %q", page)
	}
	ans, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": browseID}, ytClientWebRemix(req.GetLanguage()))
	if err != nil {
		return nil, err
	}
	sections := p.ytSectionsOf(ctx, ans)
	fallbackTitle := "Featured"
	if zh {
		fallbackTitle = "精选"
	}
	for _, s := range sections {
		if strings.TrimSpace(s.GetTitle()) == "" {
			s.SetTitle(fallbackTitle)
		}
	}
	return pluginv1.GetMusicBrowseResponse_builder{
		Title:    proto.String(title),
		Sections: sections,
	}.Build(), nil
}

var ytSearchFilters = map[string]string{
	"tracks":    "EgWKAQIIAWoMEA4QChADEAQQCRAF",
	"videos":    "EgWKAQIQAWoMEA4QChADEAQQCRAF",
	"albums":    "EgWKAQIYAWoMEA4QChADEAQQCRAF",
	"artists":   "EgWKAQIgAWoMEA4QChADEAQQCRAF",
	"playlists": "EgeKAQQoAEABagwQDhAKEAMQBBAJEAU=",
}

func (p *plugin) ytSearchKind(ctx context.Context, query, kind string, limit int, lang string) ([]*pluginv1.MusicTrack, []*ytParsedItem, error) {
	filter := ytSearchFilters[kind]
	body := map[string]any{"query": query}
	if filter != "" {
		body["params"] = filter
	}
	// Run public catalog searches anonymously so account-level personalization
	// or region filters do not omit #1 exact-match tracks (e.g. UMG/Sony catalog).
	prof := ytClientWebRemix(lang)
	prof.anonymous = true
	ans, err := p.callInnertube(ctx, "search", body, prof)
	if err != nil {
		return nil, nil, err
	}
	items, _ := ytRowsOf(ans)
	if len(items) == 0 {
		for _, sec := range p.ytSectionsOf(ctx, ans) {
			for _, tr := range sec.GetTracks() {
				items = append(items, &ytParsedItem{kind: "track", track: tr})
			}
			for _, al := range sec.GetAlbums() {
				items = append(items, &ytParsedItem{kind: "album", album: al})
			}
			for _, ar := range sec.GetArtists() {
				items = append(items, &ytParsedItem{kind: "artist", artist: ar})
			}
			for _, pl := range sec.GetPlaylists() {
				items = append(items, &ytParsedItem{kind: "playlist", playlist: pl})
			}
		}
	}
	var tracks []*pluginv1.MusicTrack
	for _, it := range items {
		if it.kind == "track" && it.track != nil {
			tracks = append(tracks, it.track)
			if limit > 0 && len(tracks) >= limit {
				break
			}
		}
	}
	if len(tracks) > 0 {
		p.ytEnrichDurations(ctx, tracks)
	}
	return tracks, items, nil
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
	lang := req.GetLanguage()

	resp := pluginv1.SearchMusicPlatformResponse_builder{}
	if kind == "all" || kind == "tracks" {
		tracks, _, err := p.ytSearchKind(ctx, q, "tracks", limit, lang)
		if err == nil && len(tracks) > 0 {
			resp.Tracks = tracks
		} else if items, serr := p.innertubeSearch(ctx, q); serr == nil {
			for _, it := range items {
				resp.Tracks = append(resp.Tracks, ytItemToMusicTrack(it))
			}
		}
	}
	if kind == "all" || kind == "albums" {
		lim := limit
		if kind == "all" {
			lim = 8
		}
		if _, items, err := p.ytSearchKind(ctx, q, "albums", 0, lang); err == nil {
			for _, it := range items {
				if it.kind == "album" && it.album != nil {
					resp.Albums = append(resp.Albums, it.album)
					if len(resp.Albums) >= lim {
						break
					}
				}
			}
		}
	}
	if kind == "all" || kind == "artists" {
		lim := limit
		if kind == "all" {
			lim = 6
		}
		if _, items, err := p.ytSearchKind(ctx, q, "artists", 0, lang); err == nil {
			for _, it := range items {
				if it.kind == "artist" && it.artist != nil {
					resp.Artists = append(resp.Artists, it.artist)
					if len(resp.Artists) >= lim {
						break
					}
				}
			}
		}
	}
	if kind == "all" || kind == "playlists" {
		lim := limit
		if kind == "all" {
			lim = 8
		}
		if _, items, err := p.ytSearchKind(ctx, q, "playlists", 0, lang); err == nil {
			for _, it := range items {
				if it.kind == "playlist" && it.playlist != nil {
					resp.Playlists = append(resp.Playlists, it.playlist)
					if len(resp.Playlists) >= lim {
						break
					}
				}
			}
		}
	}
	if kind == "all" || kind == "videos" {
		lim := limit
		if kind == "all" {
			lim = 8
		}
		if tracks, _, err := p.ytSearchKind(ctx, q, "videos", lim, lang); err == nil {
			for _, tr := range tracks {
				resp.Videos = append(resp.Videos, ytTrackToMusicVideo(tr))
			}
		}
	}
	// Search suggestions
	if sug, err := p.callInnertube(ctx, "music/get_search_suggestions", map[string]any{"input": q}, ytClientWebRemix(lang)); err == nil {
		for _, raw := range ytFindAll(sug, "searchSuggestionRenderer") {
			if txt := strings.TrimSpace(ytTextOf(ytAsMap(raw)["suggestion"])); txt != "" {
				resp.Suggestions = append(resp.Suggestions, txt)
			}
		}
	}
	return resp.Build(), nil
}

var ytYearFindRE = regexp.MustCompile(`\b\d{4}\b`)

func ytHeaderOf(answer map[string]any) map[string]any {
	if h := ytAsMap(ytFindOne(answer, "musicResponsiveHeaderRenderer")); h != nil {
		return h
	}
	return ytAsMap(ytFindOne(answer, "musicDetailHeaderRenderer"))
}

func (p *plugin) GetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	id := strings.TrimSpace(req.GetAlbumId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing album_id")
	}
	ans, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": id}, ytClientWebRemix(req.GetLanguage()))
	if err != nil {
		return nil, err
	}
	hdr := ytHeaderOf(ans)
	runs := append(ytAsSlice(ytAsMap(hdr["straplineTextOne"])["runs"]), ytAsSlice(ytAsMap(hdr["subtitle"])["runs"])...)
	credits := ytCreditsOf(runs)
	name := ytTextOf(hdr["title"])
	img := ytImageOf(hdr["thumbnail"])
	released := ytYearFindRE.FindString(ytTextOf(hdr["subtitle"]))

	shelf := ytAsMap(ytFindOne(ans, "musicShelfRenderer"))
	var tracks []*pluginv1.MusicTrack
	for _, it := range ytItemsOf(ytAsSlice(shelf["contents"])) {
		if it.kind != "track" || it.track == nil {
			continue
		}
		tr := it.track
		if len(tr.GetArtists()) == 0 {
			tr.SetArtists(credits.artists)
		}
		tr.SetAlbum(pluginv1.MusicAlbumRef_builder{
			Id:       proto.String(id),
			Name:     proto.String(name),
			ImageUrl: proto.String(img),
		}.Build())
		if tr.GetCoverUrl() == "" || strings.Contains(tr.GetCoverUrl(), "hqdefault.jpg") {
			if img != "" {
				tr.SetCoverUrl(img)
			}
		}
		tracks = append(tracks, tr)
	}
	p.ytEnrichDurations(ctx, tracks)

	alb := pluginv1.MusicAlbumRef_builder{
		Id:         proto.String(id),
		Name:       proto.String(name),
		ImageUrl:   proto.String(img),
		Artists:    credits.artists,
		Released:   proto.String(released),
		TrackCount: proto.Int32(int32(len(tracks))),
	}.Build()
	return pluginv1.GetMusicAlbumResponse_builder{Album: alb, Tracks: tracks}.Build(), nil
}

func (p *plugin) GetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	id := strings.TrimSpace(req.GetArtistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing artist_id")
	}
	ans, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": id}, ytClientWebRemix(req.GetLanguage()))
	if err != nil {
		return nil, err
	}
	hdr := ytAsMap(ytFindOne(ans, "musicImmersiveHeaderRenderer"))
	if hdr == nil {
		hdr = ytAsMap(ytFindOne(ans, "musicVisualHeaderRenderer"))
	}
	img := ytImageOf(hdr["thumbnail"])
	if img == "" {
		img = ytImageOf(hdr["foregroundThumbnail"])
	}
	artist := pluginv1.MusicArtistRef_builder{
		Id:       proto.String(id),
		Name:     proto.String(ytTextOf(hdr["title"])),
		ImageUrl: proto.String(img),
		Bio:      proto.String(strings.TrimSpace(ytTextOf(hdr["description"]))),
	}.Build()
	sections := p.ytSectionsOf(ctx, ans)
	var tracks []*pluginv1.MusicTrack
	var albums []*pluginv1.MusicAlbumRef
	var videos []*pluginv1.MusicVideoRef
	for _, s := range sections {
		lowTitle := strings.ToLower(s.GetTitle())
		if strings.Contains(lowTitle, "video") || strings.Contains(lowTitle, "视频") || strings.Contains(lowTitle, "mv") {
			for _, tr := range s.GetTracks() {
				videos = append(videos, ytTrackToMusicVideo(tr))
			}
			continue
		}
		tracks = append(tracks, s.GetTracks()...)
		albums = append(albums, s.GetAlbums()...)
	}
	if len(tracks) > 30 {
		tracks = tracks[:30]
	}
	if len(videos) > 20 {
		videos = videos[:20]
	}
	return pluginv1.GetMusicArtistResponse_builder{
		Artist: artist,
		Tracks: tracks,
		Albums: albums,
		Videos: videos,
	}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(ctx context.Context, req *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	id := strings.TrimSpace(req.GetPlaylistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing playlist_id")
	}
	browseID := id
	if !strings.HasPrefix(browseID, "VL") {
		browseID = "VL" + browseID
	}
	prof := ytClientWebRemix(req.GetLanguage())
	ans, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": browseID}, prof)
	if err != nil {
		return nil, err
	}
	hdr := ytHeaderOf(ans)
	items, tok := ytRowsOf(ans)
	var tracks []*pluginv1.MusicTrack
	appendTracks := func(list []*ytParsedItem) {
		for _, it := range list {
			if it.kind == "track" && it.track != nil {
				tracks = append(tracks, it.track)
			}
		}
	}
	appendTracks(items)
	for i := 0; tok != "" && i < 10; i++ {
		more, merr := p.callInnertube(ctx, "browse", map[string]any{"continuation": tok}, prof)
		if merr != nil {
			break
		}
		var page []*ytParsedItem
		page, tok = ytRowsOf(more)
		appendTracks(page)
	}
	p.ytEnrichDurations(ctx, tracks)

	desc := ytTextOf(ytFindOne(hdr["description"], "description"))
	if desc == "" {
		desc = ytTextOf(hdr["description"])
	}
	pl := pluginv1.MusicPlaylistRef_builder{
		Id:          proto.String(strings.TrimPrefix(id, "VL")),
		Name:        proto.String(ytTextOf(hdr["title"])),
		ImageUrl:    proto.String(ytImageOf(hdr["thumbnail"])),
		Description: proto.String(strings.TrimSpace(desc)),
		Owner:       proto.String(ytTextOf(hdr["straplineTextOne"])),
		TrackCount:  proto.Int32(int32(len(tracks))),
	}.Build()
	return pluginv1.GetMusicPlaylistResponse_builder{Playlist: pl, Tracks: tracks}.Build(), nil
}

func (p *plugin) hasSession(ctx context.Context) bool {
	c := p.resolvedCred(ctx)
	return c.AccessToken != "" || c.CookiesTxt != ""
}

func (p *plugin) GetMusicUserLibrary(ctx context.Context, req *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	if !p.hasSession(ctx) {
		return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
	}
	prof := ytClientWebRemix(req.GetLanguage())
	cred := p.resolvedCred(ctx)
	resp := pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(true)}

	// 1. Owned & saved playlists (excluding LM Liked Music and SE Episodes for Later).
	// YouTube Music returns both in FEmusic_liked_playlists; owned playlists carry
	// DELETE/EDIT menu actions (or match the signed-in account name).
	if ans, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": "FEmusic_liked_playlists"}, prof); err == nil {
		for _, s := range p.ytSectionsOf(ctx, ans) {
			for _, pl := range s.GetPlaylists() {
				if pl.GetId() == "LM" || pl.GetId() == "SE" {
					continue
				}
				isMine := pl.GetMine()
				if !isMine && !pl.GetSaved() && cred.AccountName != "" && pl.GetOwner() != "" && strings.EqualFold(strings.TrimSpace(pl.GetOwner()), strings.TrimSpace(cred.AccountName)) {
					isMine = true
				}
				if isMine {
					pl.SetMine(true)
					pl.SetSaved(false)
					resp.MyPlaylists = append(resp.MyPlaylists, pl)
				} else {
					pl.SetSaved(true)
					resp.SavedPlaylists = append(resp.SavedPlaylists, pl)
				}
			}
		}
	}

	// 2. Liked tracks (VLLM).
	if ans, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": "VLLM"}, prof); err == nil {
		items, _ := ytRowsOf(ans)
		for _, it := range items {
			if it.kind == "track" && it.track != nil {
				it.track.SetLiked(true)
				resp.LikedTracks = append(resp.LikedTracks, it.track)
			}
		}
		p.ytEnrichDurations(ctx, resp.LikedTracks)
	}

	// 3. Recently played (FEmusic_history).
	if ans, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": "FEmusic_history"}, prof); err == nil {
		for _, s := range p.ytSectionsOf(ctx, ans) {
			for _, tr := range s.GetTracks() {
				resp.RecentTracks = append(resp.RecentTracks, tr)
				if len(resp.RecentTracks) >= 40 {
					break
				}
			}
			if len(resp.RecentTracks) >= 40 {
				break
			}
		}
	}

	return resp.Build(), nil
}

func (p *plugin) GetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	prof := ytClientWebRemix(req.GetLanguage())
	uKey := p.userCacheKey(ctx)
	p.mu.RLock()
	seed := p.lastPlayedByUser[uKey]
	p.mu.RUnlock()

	if seed == "" {
		// Fetch only page 1 of FEmusic_home with a tight timeout so we quickly
		// pick a personalized seed without burning the RPC budget on continuations.
		seedCtx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
		ans, err := p.callInnertube(seedCtx, "browse", map[string]any{"browseId": "FEmusic_home"}, prof)
		cancel()
		if err == nil {
			for _, s := range p.ytSectionsOf(ctx, ans) {
				if len(s.GetTracks()) > 0 && s.GetTracks()[0].GetId() != "" {
					seed = s.GetTracks()[0].GetId()
					break
				}
			}
		}
	}

	var tracks []*pluginv1.MusicTrack
	seen := make(map[string]struct{}, 25)
	if seed != "" {
		nextCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ans, err := p.callInnertube(nextCtx, "next", map[string]any{
			"videoId":                       seed,
			"playlistId":                    "RDAMVM" + seed,
			"isAudioOnly":                   true,
			"enablePersistentPlaylistPanel": true,
			"tunerSettingValue":             "AUTOMIX_SETTING_NORMAL",
		}, prof)
		cancel()
		if err == nil {
			for _, raw := range ytFindAll(ans, "playlistPanelVideoRenderer") {
				vm := ytAsMap(raw)
				vid := ytAsStr(vm["videoId"])
				if vm == nil || vid == "" || vid == seed {
					continue
				}
				if _, dup := seen[vid]; dup {
					continue
				}
				seen[vid] = struct{}{}
				tracks = append(tracks, ytPanelTrack(vm))
			}
		}
	}
	if len(tracks) == 0 {
		fbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		fb, _, err := p.ytSearchKind(fbCtx, "popular music mix", "tracks", 20, req.GetLanguage())
		cancel()
		if err == nil {
			tracks = fb
		}
	}
	if len(tracks) > 20 {
		tracks = tracks[:20]
	}
	// Advance the per-user radio seed to the tail track so subsequent silent
	// queue refills fetch fresh continuation tracks instead of repeating.
	if len(tracks) > 0 {
		if tailID := tracks[len(tracks)-1].GetId(); tailID != "" {
			p.mu.Lock()
			p.lastPlayedByUser[uKey] = tailID
			p.mu.Unlock()
		}
	}
	return pluginv1.GetMusicStationTracksResponse_builder{
		Station: pluginv1.MusicStationRef_builder{
			Id:   proto.String(req.GetStationId()),
			Name: proto.String("YouTube Music Radio"),
		}.Build(),
		Tracks: tracks,
	}.Build(), nil
}

func (p *plugin) GetMusicTrackComments(ctx context.Context, req *pluginv1.GetMusicTrackCommentsRequest) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	videoID := strings.TrimSpace(req.GetTrackId())
	if videoID == "" {
		return &pluginv1.GetMusicTrackCommentsResponse{}, nil
	}
	return p.fetchYouTubeComments(ctx, videoID, req.GetCursor())
}

func (p *plugin) SetMusicFavorite(ctx context.Context, req *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	if !p.hasSession(ctx) {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to YouTube Music first")
	}
	if strings.ToLower(strings.TrimSpace(req.GetKind())) != "track" {
		return nil, connect.NewError(connect.CodeUnimplemented, "only track likes are supported on YouTube Music")
	}
	id := strings.TrimSpace(req.GetId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing track id")
	}
	ep := "like/removelike"
	if req.GetFavorite() {
		ep = "like/like"
	}
	if _, err := p.callInnertube(ctx, ep, map[string]any{"target": map[string]any{"videoId": id}}, ytClientWebRemix("en")); err != nil {
		return nil, err
	}
	uKey := p.userCacheKey(ctx)
	p.mu.Lock()
	if entry := p.likedByUser[uKey]; entry != nil && entry.set != nil {
		if req.GetFavorite() {
			entry.set[id] = struct{}{}
		} else {
			delete(entry.set, id)
		}
	}
	p.mu.Unlock()
	return pluginv1.SetMusicFavoriteResponse_builder{Favorite: proto.Bool(req.GetFavorite())}.Build(), nil
}

func (p *plugin) CheckMusicLiked(ctx context.Context, req *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	if len(req.GetTrackIds()) == 0 || !p.hasSession(ctx) {
		return &pluginv1.CheckMusicLikedResponse{}, nil
	}
	uKey := p.userCacheKey(ctx)
	p.mu.RLock()
	entry := p.likedByUser[uKey]
	var cached map[string]struct{}
	fresh := false
	if entry != nil && entry.set != nil && time.Since(entry.at) < 5*time.Minute {
		cached = entry.set
		fresh = true
	}
	p.mu.RUnlock()

	if !fresh {
		set := make(map[string]struct{})
		prof := ytClientWebRemix("en")
		if ans, err := p.callInnertube(ctx, "browse", map[string]any{"browseId": "VLLM"}, prof); err == nil {
			items, tok := ytRowsOf(ans)
			for page := 0; ; page++ {
				for _, it := range items {
					if it.kind == "track" && it.track != nil && it.track.GetId() != "" {
						set[it.track.GetId()] = struct{}{}
					}
				}
				if tok == "" || page >= 5 {
					break
				}
				more, merr := p.callInnertube(ctx, "browse", map[string]any{"continuation": tok}, prof)
				if merr != nil {
					break
				}
				items, tok = ytRowsOf(more)
			}
		}
		p.mu.Lock()
		if p.likedByUser == nil {
			p.likedByUser = make(map[string]*ytLikedCache)
		}
		if len(p.likedByUser) >= 64 {
			clear(p.likedByUser)
		}
		p.likedByUser[uKey] = &ytLikedCache{set: set, at: time.Now()}
		p.mu.Unlock()
		cached = set
	}

	out := make(map[string]bool, len(req.GetTrackIds()))
	for _, id := range req.GetTrackIds() {
		if _, ok := cached[id]; ok {
			out[id] = true
		}
	}
	return pluginv1.CheckMusicLikedResponse_builder{Liked: out}.Build(), nil
}

func (p *plugin) ManageMusicPlaylist(context.Context, *pluginv1.ManageMusicPlaylistRequest) (*pluginv1.ManageMusicPlaylistResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "playlist management not supported")
}

func (p *plugin) PostMusicComment(context.Context, *pluginv1.PostMusicCommentRequest) (*pluginv1.PostMusicCommentResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "comments not supported")
}

func (p *plugin) LikeMusicComment(context.Context, *pluginv1.LikeMusicCommentRequest) (*pluginv1.LikeMusicCommentResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "comments not supported")
}

func (p *plugin) GetMusicStream(ctx context.Context, req *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	vid := strings.TrimSpace(req.GetTrackId())
	if vid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing track_id")
	}
	forceRefresh := false
	if ci, ok := connect.CallInfoForServerContext(ctx); ok {
		forceRefresh = strings.TrimSpace(ci.RequestHeader().Get("X-Mavio-Refresh-Stream")) == "1"
	}
	uKey := p.userCacheKey(ctx)
	p.mu.Lock()
	if p.lastPlayedByUser == nil {
		p.lastPlayedByUser = make(map[string]string)
	}
	if len(p.lastPlayedByUser) >= 128 {
		clear(p.lastPlayedByUser)
	}
	p.lastPlayedByUser[uKey] = vid
	p.mu.Unlock()

	// 1. Tier 1: pure-Go multi-client InnerTube (with optional bgutil-pot PO Token).
	// 2. Tier 2: optional yt-dlp container HTTP fallback when direct InnerTube is blocked.
	st, err := p.resolveBestAudioStream(ctx, vid, forceRefresh)
	if err == nil && st != nil && st.url != "" {
		hdrs := st.headers
		if len(hdrs) == 0 {
			hdrs = map[string]string{"User-Agent": ytVisionUA}
		}
		srcName := st.sourceName
		if srcName == "" {
			srcName = "YouTube Music"
		}
		return pluginv1.GetMusicStreamResponse_builder{
			Url:         proto.String(st.url),
			Format:      proto.String(st.format),
			Quality:     proto.String("high"),
			BitrateKbps: proto.Int32(st.bitrate),
			SourceName:  proto.String(srcName),
			Headers:     hdrs,
		}.Build(), nil
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no playable stream for %s: %v", vid, err)
}

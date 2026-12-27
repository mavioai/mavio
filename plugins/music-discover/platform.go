package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// ============================================================================
// MusicPlatformService (Apple Music RSS / iTunes Search & Lookup)
// ============================================================================

func itunesArtwork(u string) string {
	u = strings.ReplaceAll(u, "100x100bb", "{size}x{size}bb")
	u = strings.ReplaceAll(u, "60x60bb", "{size}x{size}bb")
	u = strings.ReplaceAll(u, "600x600bb", "{size}x{size}bb")
	return u
}

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			DailyPicks:      proto.Bool(false),
			Browse:          proto.Bool(true),
			SearchKinds:     []string{"tracks", "albums"},
			Album:           proto.Bool(true),
			Artist:          proto.Bool(true),
			Playlist:        proto.Bool(false),
			UserLibrary:     proto.Bool(false),
			Stations:        proto.Bool(false),
			Comments:        proto.Bool(false),
			LikeTrack:       proto.Bool(false),
			SaveAlbum:       proto.Bool(false),
			FollowArtist:    proto.Bool(false),
			SavePlaylist:    proto.Bool(false),
			ManagePlaylists: proto.Bool(false),
			PostComment:     proto.Bool(false),
			LikeComment:     proto.Bool(false),
			Stream:          proto.Bool(false),
		}.Build(),
	}.Build(), nil
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	region := p.config().Region
	if region == "" {
		region = "us"
	}
	var sections []*pluginv1.MusicSection

	// Apple Music Top Albums
	if resp, err := p.appleFeed(ctx, region, "most-played", "albums", pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM); err == nil && len(resp.GetTitles()) > 0 {
		albs := make([]*pluginv1.MusicAlbumRef, 0, len(resp.GetTitles()))
		for _, t := range resp.GetTitles() {
			artist, title := "", t.GetName()
			if a, b, ok := strings.Cut(t.GetName(), " - "); ok {
				artist, title = a, b
			}
			var arts []*pluginv1.MusicArtistRef
			if artist != "" {
				arts = append(arts, pluginv1.MusicArtistRef_builder{Name: proto.String(artist)}.Build())
			}
			albs = append(albs, pluginv1.MusicAlbumRef_builder{
				Id:       proto.String(t.GetExternalIds()["apple_music"]),
				Name:     proto.String(title),
				ImageUrl: proto.String(itunesArtwork(t.GetPosterUrl())),
				Artists:  arts,
				Released: proto.String(t.GetPremiereDate()),
			}.Build())
		}
		title := "Apple Music Top Albums"
		if zh {
			title = "Apple Music 热门专辑"
		}
		sections = append(sections, pluginv1.MusicSection_builder{
			Id:       proto.String("apple_top_albums"),
			Title:    proto.String(title),
			Kind:     proto.String("albums"),
			Albums:   albs,
			MorePage: proto.String("top_albums"),
		}.Build())
	}

	return pluginv1.GetMusicHomeResponse_builder{Sections: sections}.Build(), nil
}

func (p *plugin) GetMusicBrowse(ctx context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	region := p.config().Region
	if region == "" {
		region = "us"
	}
	switch strings.TrimSpace(req.GetPage()) {
	case "top_albums":
		resp, err := p.appleFeed(ctx, region, "most-played", "albums", pluginv1.MediaKind_MEDIA_KIND_MUSIC_ALBUM)
		if err != nil {
			return nil, err
		}
		albs := make([]*pluginv1.MusicAlbumRef, 0, len(resp.GetTitles()))
		for _, t := range resp.GetTitles() {
			artist, title := "", t.GetName()
			if a, b, ok := strings.Cut(t.GetName(), " - "); ok {
				artist, title = a, b
			}
			var arts []*pluginv1.MusicArtistRef
			if artist != "" {
				arts = append(arts, pluginv1.MusicArtistRef_builder{Name: proto.String(artist)}.Build())
			}
			albs = append(albs, pluginv1.MusicAlbumRef_builder{
				Id:       proto.String(t.GetExternalIds()["apple_music"]),
				Name:     proto.String(title),
				ImageUrl: proto.String(itunesArtwork(t.GetPosterUrl())),
				Artists:  arts,
				Released: proto.String(t.GetPremiereDate()),
			}.Build())
		}
		title := "Apple Music Top Albums"
		if zh {
			title = "Apple Music 热门专辑"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("apple_browse_albums"), Title: proto.String(title), Kind: proto.String("albums"), Albums: albs}.Build(),
			},
		}.Build(), nil

	case "top_songs":
		resp, err := p.appleFeed(ctx, region, "most-played", "songs", pluginv1.MediaKind_MEDIA_KIND_TRACK)
		if err != nil {
			return nil, err
		}
		tracks := make([]*pluginv1.MusicTrack, 0, len(resp.GetTitles()))
		for _, t := range resp.GetTitles() {
			artist, title := "", t.GetName()
			if a, b, ok := strings.Cut(t.GetName(), " - "); ok {
				artist, title = a, b
			}
			var arts []*pluginv1.MusicArtistRef
			if artist != "" {
				arts = append(arts, pluginv1.MusicArtistRef_builder{Name: proto.String(artist)}.Build())
			}
			tracks = append(tracks, pluginv1.MusicTrack_builder{
				Id:       proto.String(t.GetExternalIds()["apple_music"]),
				Title:    proto.String(title),
				Artists:  arts,
				CoverUrl: proto.String(itunesArtwork(t.GetPosterUrl())),
				Year:     proto.Int32(int32(parseYear(t.GetPremiereDate()))),
			}.Build())
		}
		title := "Apple Music Top Songs"
		if zh {
			title = "Apple Music 热门单曲"
		}
		return pluginv1.GetMusicBrowseResponse_builder{
			Title: proto.String(title),
			Sections: []*pluginv1.MusicSection{
				pluginv1.MusicSection_builder{Id: proto.String("apple_browse_songs"), Title: proto.String(title), Kind: proto.String("tracks"), Tracks: tracks}.Build(),
			},
		}.Build(), nil

	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown browse page %q", req.GetPage())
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
	if limit <= 0 || limit > 30 {
		limit = 15
	}
	resp := pluginv1.SearchMusicPlatformResponse_builder{}

	fetchItunes := func(entity string, lim int) []map[string]any {
		u := p.itunesBase + "/search?media=music&entity=" + url.QueryEscape(entity) + "&limit=" + strconv.Itoa(lim) + "&term=" + url.QueryEscape(q)
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil
		}
		r, err := p.client().Do(httpReq)
		if err != nil {
			return nil
		}
		defer r.Body.Close()
		var payload struct {
			Results []map[string]any `json:"results"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&payload)
		return payload.Results
	}

	strVal := func(m map[string]any, k string) string {
		v, _ := m[k].(string)
		return v
	}
	int64Val := func(m map[string]any, k string) int64 {
		v, _ := m[k].(float64)
		return int64(v)
	}

	if kind == "all" || kind == "tracks" {
		for _, r := range fetchItunes("song", min(limit, 12)) {
			tid := strconv.FormatInt(int64Val(r, "trackId"), 10)
			if tid == "0" {
				continue
			}
			artID := strconv.FormatInt(int64Val(r, "artistId"), 10)
			albID := strconv.FormatInt(int64Val(r, "collectionId"), 10)
			art := strVal(r, "artistName")
			cov := itunesArtwork(strVal(r, "artworkUrl100"))
			var arts []*pluginv1.MusicArtistRef
			if art != "" {
				arts = append(arts, pluginv1.MusicArtistRef_builder{Id: proto.String(artID), Name: proto.String(art)}.Build())
			}
			var alb *pluginv1.MusicAlbumRef
			if name := strVal(r, "collectionName"); name != "" {
				alb = pluginv1.MusicAlbumRef_builder{Id: proto.String(albID), Name: proto.String(name), ImageUrl: proto.String(cov)}.Build()
			}
			resp.Tracks = append(resp.Tracks, pluginv1.MusicTrack_builder{
				Id:         proto.String(tid),
				Title:      proto.String(strVal(r, "trackName")),
				Artists:    arts,
				Album:      alb,
				DurationMs: proto.Int64(int64Val(r, "trackTimeMillis")),
				CoverUrl:   proto.String(cov),
				Year:       proto.Int32(int32(parseYear(strVal(r, "releaseDate")))),
			}.Build())
		}
	}
	if kind == "all" || kind == "albums" {
		for _, r := range fetchItunes("album", min(limit, 8)) {
			aid := strconv.FormatInt(int64Val(r, "collectionId"), 10)
			if aid == "0" {
				continue
			}
			artID := strconv.FormatInt(int64Val(r, "artistId"), 10)
			art := strVal(r, "artistName")
			var arts []*pluginv1.MusicArtistRef
			if art != "" {
				arts = append(arts, pluginv1.MusicArtistRef_builder{Id: proto.String(artID), Name: proto.String(art)}.Build())
			}
			rel := strVal(r, "releaseDate")
			if len(rel) >= 10 {
				rel = rel[:10]
			}
			resp.Albums = append(resp.Albums, pluginv1.MusicAlbumRef_builder{
				Id:         proto.String(aid),
				Name:       proto.String(strVal(r, "collectionName")),
				ImageUrl:   proto.String(itunesArtwork(strVal(r, "artworkUrl100"))),
				Artists:    arts,
				Released:   proto.String(rel),
				TrackCount: proto.Int32(int32(int64Val(r, "trackCount"))),
			}.Build())
		}
	}
	return resp.Build(), nil
}

func (p *plugin) GetMusicAlbum(ctx context.Context, req *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	id := strings.TrimSpace(req.GetAlbumId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing album_id")
	}
	u := p.itunesBase + "/lookup?id=" + url.QueryEscape(id) + "&entity=song"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	r, err := p.client().Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var payload struct {
		Results []struct {
			WrapperType     string `json:"wrapperType"`
			CollectionID    int64  `json:"collectionId"`
			CollectionName  string `json:"collectionName"`
			ArtistID        int64  `json:"artistId"`
			ArtistName      string `json:"artistName"`
			ArtworkURL100   string `json:"artworkUrl100"`
			ReleaseDate     string `json:"releaseDate"`
			TrackCount      int32  `json:"trackCount"`
			TrackID         int64  `json:"trackId"`
			TrackName       string `json:"trackName"`
			TrackTimeMillis int64  `json:"trackTimeMillis"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	var alb *pluginv1.MusicAlbumRef
	var tracks []*pluginv1.MusicTrack
	for _, it := range payload.Results {
		cov := itunesArtwork(it.ArtworkURL100)
		artRef := pluginv1.MusicArtistRef_builder{
			Id:   proto.String(strconv.FormatInt(it.ArtistID, 10)),
			Name: proto.String(it.ArtistName),
		}.Build()
		if it.WrapperType == "collection" {
			rel := it.ReleaseDate
			if len(rel) >= 10 {
				rel = rel[:10]
			}
			alb = pluginv1.MusicAlbumRef_builder{
				Id:         proto.String(strconv.FormatInt(it.CollectionID, 10)),
				Name:       proto.String(it.CollectionName),
				ImageUrl:   proto.String(cov),
				Artists:    []*pluginv1.MusicArtistRef{artRef},
				Released:   proto.String(rel),
				TrackCount: proto.Int32(it.TrackCount),
			}.Build()
		} else if it.WrapperType == "track" && it.TrackID > 0 {
			tracks = append(tracks, pluginv1.MusicTrack_builder{
				Id:         proto.String(strconv.FormatInt(it.TrackID, 10)),
				Title:      proto.String(it.TrackName),
				Artists:    []*pluginv1.MusicArtistRef{artRef},
				Album:      alb,
				DurationMs: proto.Int64(it.TrackTimeMillis),
				CoverUrl:   proto.String(cov),
				Year:       proto.Int32(int32(parseYear(it.ReleaseDate))),
			}.Build())
		}
	}
	if alb == nil {
		return nil, connect.NewError(connect.CodeNotFound, "album not found")
	}
	return pluginv1.GetMusicAlbumResponse_builder{Album: alb, Tracks: tracks}.Build(), nil
}

func (p *plugin) GetMusicArtist(ctx context.Context, req *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	id := strings.TrimSpace(req.GetArtistId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing artist_id")
	}
	u := p.itunesBase + "/lookup?id=" + url.QueryEscape(id) + "&entity=album&limit=20"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	r, err := p.client().Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var payload struct {
		Results []struct {
			WrapperType    string `json:"wrapperType"`
			ArtistID       int64  `json:"artistId"`
			ArtistName     string `json:"artistName"`
			CollectionID   int64  `json:"collectionId"`
			CollectionName string `json:"collectionName"`
			ArtworkURL100  string `json:"artworkUrl100"`
			ReleaseDate    string `json:"releaseDate"`
			TrackCount     int32  `json:"trackCount"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	var artist *pluginv1.MusicArtistRef
	var albums []*pluginv1.MusicAlbumRef
	for _, it := range payload.Results {
		if it.WrapperType == "artist" {
			artist = pluginv1.MusicArtistRef_builder{
				Id:   proto.String(strconv.FormatInt(it.ArtistID, 10)),
				Name: proto.String(it.ArtistName),
			}.Build()
		} else if it.WrapperType == "collection" && it.CollectionID > 0 {
			rel := it.ReleaseDate
			if len(rel) >= 10 {
				rel = rel[:10]
			}
			cov := itunesArtwork(it.ArtworkURL100)
			if artist != nil && artist.GetImageUrl() == "" {
				artist.SetImageUrl(cov)
			}
			albums = append(albums, pluginv1.MusicAlbumRef_builder{
				Id:         proto.String(strconv.FormatInt(it.CollectionID, 10)),
				Name:       proto.String(it.CollectionName),
				ImageUrl:   proto.String(cov),
				Released:   proto.String(rel),
				TrackCount: proto.Int32(it.TrackCount),
			}.Build())
		}
	}
	if artist == nil {
		return nil, connect.NewError(connect.CodeNotFound, "artist not found")
	}
	return pluginv1.GetMusicArtistResponse_builder{Artist: artist, Albums: albums}.Build(), nil
}

func (p *plugin) GetMusicPlaylist(context.Context, *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "playlists not supported")
}

func (p *plugin) GetMusicUserLibrary(context.Context, *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
}

func (p *plugin) GetMusicStationTracks(context.Context, *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "stations not supported")
}

func (p *plugin) GetMusicTrackComments(context.Context, *pluginv1.GetMusicTrackCommentsRequest) (*pluginv1.GetMusicTrackCommentsResponse, error) {
	return &pluginv1.GetMusicTrackCommentsResponse{}, nil
}

func (p *plugin) SetMusicFavorite(context.Context, *pluginv1.SetMusicFavoriteRequest) (*pluginv1.SetMusicFavoriteResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "favorites not supported")
}

func (p *plugin) CheckMusicLiked(context.Context, *pluginv1.CheckMusicLikedRequest) (*pluginv1.CheckMusicLikedResponse, error) {
	return &pluginv1.CheckMusicLikedResponse{}, nil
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

func (p *plugin) GetMusicStream(context.Context, *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "streams not supported")
}

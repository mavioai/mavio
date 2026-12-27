package main

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func (p *plugin) GetMusicCapabilities(context.Context, *pluginv1.GetMusicCapabilitiesRequest) (*pluginv1.GetMusicCapabilitiesResponse, error) {
	return pluginv1.GetMusicCapabilitiesResponse_builder{
		Capabilities: pluginv1.MusicPlatformCapabilities_builder{
			DailyPicks:      proto.Bool(false),
			Browse:          proto.Bool(true),
			SearchKinds:     []string{"tracks"},
			Album:           proto.Bool(false),
			Artist:          proto.Bool(false),
			Playlist:        proto.Bool(false),
			UserLibrary:     proto.Bool(false),
			Stations:        proto.Bool(true),
			Comments:        proto.Bool(false),
			LikeTrack:       proto.Bool(false),
			SaveAlbum:       proto.Bool(false),
			FollowArtist:    proto.Bool(false),
			SavePlaylist:    proto.Bool(false),
			ManagePlaylists: proto.Bool(false),
			PostComment:     proto.Bool(false),
			LikeComment:     proto.Bool(false),
			Stream:          proto.Bool(true),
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
	}.Build()
}

func (p *plugin) GetMusicHome(ctx context.Context, req *pluginv1.GetMusicHomeRequest) (*pluginv1.GetMusicHomeResponse, error) {
	items, err := p.innertubeSearch(ctx, "top music hits")
	if err != nil || len(items) == 0 {
		return &pluginv1.GetMusicHomeResponse{}, nil
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(items))
	for i, it := range items {
		if i >= 15 {
			break
		}
		tracks = append(tracks, ytItemToMusicTrack(it))
	}
	title := "YouTube Music Trending"
	if strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh") {
		title = "YouTube Music 热门趋势"
	}
	return pluginv1.GetMusicHomeResponse_builder{
		Sections: []*pluginv1.MusicSection{
			pluginv1.MusicSection_builder{
				Id:       proto.String("yt_trending"),
				Title:    proto.String(title),
				Kind:     proto.String("tracks"),
				Tracks:   tracks,
				MorePage: proto.String("trending"),
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) GetMusicBrowse(ctx context.Context, req *pluginv1.GetMusicBrowseRequest) (*pluginv1.GetMusicBrowseResponse, error) {
	zh := strings.HasPrefix(strings.ToLower(req.GetLanguage()), "zh")
	var query, title string
	switch strings.TrimSpace(req.GetPage()) {
	case "trending":
		query = "top music hits"
		title = "YouTube Music Trending"
		if zh {
			title = "YouTube Music 热门趋势"
		}
	case "chill":
		query = "lofi chill music mix"
		title = "YouTube Music Chill Mix"
		if zh {
			title = "YouTube Music 轻松氛围"
		}
	default:
		return nil, connect.Errorf(connect.CodeNotFound, "unknown browse page %q", req.GetPage())
	}
	items, err := p.innertubeSearch(ctx, query)
	if err != nil {
		return nil, err
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(items))
	for _, it := range items {
		tracks = append(tracks, ytItemToMusicTrack(it))
	}
	return pluginv1.GetMusicBrowseResponse_builder{
		Title: proto.String(title),
		Sections: []*pluginv1.MusicSection{
			pluginv1.MusicSection_builder{
				Id:     proto.String("yt_browse_" + req.GetPage()),
				Title:  proto.String(title),
				Kind:   proto.String("tracks"),
				Tracks: tracks,
			}.Build(),
		},
	}.Build(), nil
}

func (p *plugin) SearchMusicPlatform(ctx context.Context, req *pluginv1.SearchMusicPlatformRequest) (*pluginv1.SearchMusicPlatformResponse, error) {
	q := strings.TrimSpace(req.GetQuery())
	if q == "" {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	if kind := strings.ToLower(strings.TrimSpace(req.GetKind())); kind != "" && kind != "all" && kind != "tracks" {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	items, err := p.innertubeSearch(ctx, q)
	if err != nil {
		return &pluginv1.SearchMusicPlatformResponse{}, nil
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(items))
	for _, it := range items {
		tracks = append(tracks, ytItemToMusicTrack(it))
	}
	return pluginv1.SearchMusicPlatformResponse_builder{Tracks: tracks}.Build(), nil
}

func (p *plugin) GetMusicAlbum(context.Context, *pluginv1.GetMusicAlbumRequest) (*pluginv1.GetMusicAlbumResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "albums not supported")
}

func (p *plugin) GetMusicArtist(context.Context, *pluginv1.GetMusicArtistRequest) (*pluginv1.GetMusicArtistResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "artists not supported")
}

func (p *plugin) GetMusicPlaylist(context.Context, *pluginv1.GetMusicPlaylistRequest) (*pluginv1.GetMusicPlaylistResponse, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "playlists not supported")
}

func (p *plugin) GetMusicUserLibrary(context.Context, *pluginv1.GetMusicUserLibraryRequest) (*pluginv1.GetMusicUserLibraryResponse, error) {
	return pluginv1.GetMusicUserLibraryResponse_builder{SignedIn: proto.Bool(false)}.Build(), nil
}

func (p *plugin) GetMusicStationTracks(ctx context.Context, req *pluginv1.GetMusicStationTracksRequest) (*pluginv1.GetMusicStationTracksResponse, error) {
	items, err := p.innertubeSearch(ctx, "popular music mix")
	if err != nil {
		return &pluginv1.GetMusicStationTracksResponse{}, nil
	}
	tracks := make([]*pluginv1.MusicTrack, 0, len(items))
	for _, it := range items {
		tracks = append(tracks, ytItemToMusicTrack(it))
	}
	return pluginv1.GetMusicStationTracksResponse_builder{
		Station: pluginv1.MusicStationRef_builder{Id: proto.String(req.GetStationId()), Name: proto.String("YouTube Music Mix")}.Build(),
		Tracks:  tracks,
	}.Build(), nil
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

func (p *plugin) GetMusicStream(ctx context.Context, req *pluginv1.GetMusicStreamRequest) (*pluginv1.GetMusicStreamResponse, error) {
	vid := strings.TrimSpace(req.GetTrackId())
	if vid == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing track_id")
	}
	resp, err := p.GetMediaSources(ctx, pluginv1.GetMediaSourcesRequest_builder{
		Kind:        pluginv1.MediaKind_MEDIA_KIND_TRACK.Enum(),
		ExternalIds: map[string]string{"youtube": vid},
	}.Build())
	if err != nil {
		return nil, err
	}
	for _, s := range resp.GetSources() {
		if u := strings.TrimSpace(s.GetUrl()); u != "" {
			return pluginv1.GetMusicStreamResponse_builder{
				Url:        proto.String(u),
				Format:     proto.String("m4a"),
				Quality:    proto.String("high"),
				SourceName: proto.String("YouTube Music"),
			}.Build(), nil
		}
	}
	return nil, connect.Errorf(connect.CodeNotFound, "no playable stream for %s", vid)
}

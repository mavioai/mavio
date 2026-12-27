package main

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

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
				Id:     proto.String("yt_trending"),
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

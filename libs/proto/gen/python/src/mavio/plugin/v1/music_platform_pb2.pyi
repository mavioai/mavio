from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class MusicVideoStreamKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    MUSIC_VIDEO_STREAM_KIND_UNSPECIFIED: _ClassVar[MusicVideoStreamKind]
    MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE: _ClassVar[MusicVideoStreamKind]
    MUSIC_VIDEO_STREAM_KIND_HLS: _ClassVar[MusicVideoStreamKind]
    MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE: _ClassVar[MusicVideoStreamKind]
MUSIC_VIDEO_STREAM_KIND_UNSPECIFIED: MusicVideoStreamKind
MUSIC_VIDEO_STREAM_KIND_PROGRESSIVE: MusicVideoStreamKind
MUSIC_VIDEO_STREAM_KIND_HLS: MusicVideoStreamKind
MUSIC_VIDEO_STREAM_KIND_DASH_SEPARATE: MusicVideoStreamKind

class MusicHeaderRule(_message.Message):
    __slots__ = ("hosts", "kinds", "headers")
    class HeadersEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    HOSTS_FIELD_NUMBER: _ClassVar[int]
    KINDS_FIELD_NUMBER: _ClassVar[int]
    HEADERS_FIELD_NUMBER: _ClassVar[int]
    hosts: _containers.RepeatedScalarFieldContainer[str]
    kinds: _containers.RepeatedScalarFieldContainer[str]
    headers: _containers.ScalarMap[str, str]
    def __init__(self, hosts: _Optional[_Iterable[str]] = ..., kinds: _Optional[_Iterable[str]] = ..., headers: _Optional[_Mapping[str, str]] = ...) -> None: ...

class MusicPlatformCapabilities(_message.Message):
    __slots__ = ("daily_picks", "browse", "search_kinds", "album", "artist", "playlist", "user_library", "stations", "comments", "like_track", "save_album", "follow_artist", "save_playlist", "manage_playlists", "post_comment", "like_comment", "stream", "request_headers", "music_video")
    DAILY_PICKS_FIELD_NUMBER: _ClassVar[int]
    BROWSE_FIELD_NUMBER: _ClassVar[int]
    SEARCH_KINDS_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    USER_LIBRARY_FIELD_NUMBER: _ClassVar[int]
    STATIONS_FIELD_NUMBER: _ClassVar[int]
    COMMENTS_FIELD_NUMBER: _ClassVar[int]
    LIKE_TRACK_FIELD_NUMBER: _ClassVar[int]
    SAVE_ALBUM_FIELD_NUMBER: _ClassVar[int]
    FOLLOW_ARTIST_FIELD_NUMBER: _ClassVar[int]
    SAVE_PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    MANAGE_PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    POST_COMMENT_FIELD_NUMBER: _ClassVar[int]
    LIKE_COMMENT_FIELD_NUMBER: _ClassVar[int]
    STREAM_FIELD_NUMBER: _ClassVar[int]
    REQUEST_HEADERS_FIELD_NUMBER: _ClassVar[int]
    MUSIC_VIDEO_FIELD_NUMBER: _ClassVar[int]
    daily_picks: bool
    browse: bool
    search_kinds: _containers.RepeatedScalarFieldContainer[str]
    album: bool
    artist: bool
    playlist: bool
    user_library: bool
    stations: bool
    comments: bool
    like_track: bool
    save_album: bool
    follow_artist: bool
    save_playlist: bool
    manage_playlists: bool
    post_comment: bool
    like_comment: bool
    stream: bool
    request_headers: _containers.RepeatedCompositeFieldContainer[MusicHeaderRule]
    music_video: bool
    def __init__(self, daily_picks: _Optional[bool] = ..., browse: _Optional[bool] = ..., search_kinds: _Optional[_Iterable[str]] = ..., album: _Optional[bool] = ..., artist: _Optional[bool] = ..., playlist: _Optional[bool] = ..., user_library: _Optional[bool] = ..., stations: _Optional[bool] = ..., comments: _Optional[bool] = ..., like_track: _Optional[bool] = ..., save_album: _Optional[bool] = ..., follow_artist: _Optional[bool] = ..., save_playlist: _Optional[bool] = ..., manage_playlists: _Optional[bool] = ..., post_comment: _Optional[bool] = ..., like_comment: _Optional[bool] = ..., stream: _Optional[bool] = ..., request_headers: _Optional[_Iterable[_Union[MusicHeaderRule, _Mapping]]] = ..., music_video: _Optional[bool] = ...) -> None: ...

class MusicLink(_message.Message):
    __slots__ = ("title", "subtitle", "image_url", "page")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    title: str
    subtitle: str
    image_url: str
    page: str
    def __init__(self, title: _Optional[str] = ..., subtitle: _Optional[str] = ..., image_url: _Optional[str] = ..., page: _Optional[str] = ...) -> None: ...

class MusicArtistRef(_message.Message):
    __slots__ = ("id", "name", "image_url", "following", "bio")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    FOLLOWING_FIELD_NUMBER: _ClassVar[int]
    BIO_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    image_url: str
    following: bool
    bio: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., image_url: _Optional[str] = ..., following: _Optional[bool] = ..., bio: _Optional[str] = ...) -> None: ...

class MusicAlbumRef(_message.Message):
    __slots__ = ("id", "name", "image_url", "artists", "released", "saved", "description", "track_count")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    ARTISTS_FIELD_NUMBER: _ClassVar[int]
    RELEASED_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    TRACK_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    image_url: str
    artists: _containers.RepeatedCompositeFieldContainer[MusicArtistRef]
    released: str
    saved: bool
    description: str
    track_count: int
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., image_url: _Optional[str] = ..., artists: _Optional[_Iterable[_Union[MusicArtistRef, _Mapping]]] = ..., released: _Optional[str] = ..., saved: _Optional[bool] = ..., description: _Optional[str] = ..., track_count: _Optional[int] = ...) -> None: ...

class MusicTrack(_message.Message):
    __slots__ = ("id", "title", "artists", "album", "duration_ms", "cover_url", "year", "unavailable", "quality_hint", "liked", "mv_id", "is_video")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTISTS_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    COVER_URL_FIELD_NUMBER: _ClassVar[int]
    YEAR_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    QUALITY_HINT_FIELD_NUMBER: _ClassVar[int]
    LIKED_FIELD_NUMBER: _ClassVar[int]
    MV_ID_FIELD_NUMBER: _ClassVar[int]
    IS_VIDEO_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    artists: _containers.RepeatedCompositeFieldContainer[MusicArtistRef]
    album: MusicAlbumRef
    duration_ms: int
    cover_url: str
    year: int
    unavailable: bool
    quality_hint: str
    liked: bool
    mv_id: str
    is_video: bool
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., artists: _Optional[_Iterable[_Union[MusicArtistRef, _Mapping]]] = ..., album: _Optional[_Union[MusicAlbumRef, _Mapping]] = ..., duration_ms: _Optional[int] = ..., cover_url: _Optional[str] = ..., year: _Optional[int] = ..., unavailable: _Optional[bool] = ..., quality_hint: _Optional[str] = ..., liked: _Optional[bool] = ..., mv_id: _Optional[str] = ..., is_video: _Optional[bool] = ...) -> None: ...

class MusicVideoRef(_message.Message):
    __slots__ = ("id", "title", "artists", "cover_url", "duration_ms", "resolution_label", "kind", "track_id", "year", "play_count")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTISTS_FIELD_NUMBER: _ClassVar[int]
    COVER_URL_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    RESOLUTION_LABEL_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    YEAR_FIELD_NUMBER: _ClassVar[int]
    PLAY_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    artists: _containers.RepeatedCompositeFieldContainer[MusicArtistRef]
    cover_url: str
    duration_ms: int
    resolution_label: str
    kind: str
    track_id: str
    year: int
    play_count: int
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., artists: _Optional[_Iterable[_Union[MusicArtistRef, _Mapping]]] = ..., cover_url: _Optional[str] = ..., duration_ms: _Optional[int] = ..., resolution_label: _Optional[str] = ..., kind: _Optional[str] = ..., track_id: _Optional[str] = ..., year: _Optional[int] = ..., play_count: _Optional[int] = ...) -> None: ...

class MusicPlaylistRef(_message.Message):
    __slots__ = ("id", "name", "image_url", "description", "owner", "track_count", "play_count", "mine", "saved", "fixed")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    TRACK_COUNT_FIELD_NUMBER: _ClassVar[int]
    PLAY_COUNT_FIELD_NUMBER: _ClassVar[int]
    MINE_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    FIXED_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    image_url: str
    description: str
    owner: str
    track_count: int
    play_count: int
    mine: bool
    saved: bool
    fixed: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., image_url: _Optional[str] = ..., description: _Optional[str] = ..., owner: _Optional[str] = ..., track_count: _Optional[int] = ..., play_count: _Optional[int] = ..., mine: _Optional[bool] = ..., saved: _Optional[bool] = ..., fixed: _Optional[bool] = ...) -> None: ...

class MusicStationRef(_message.Message):
    __slots__ = ("id", "name", "description", "image_url")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    image_url: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., image_url: _Optional[str] = ...) -> None: ...

class MusicSection(_message.Message):
    __slots__ = ("id", "title", "subtitle", "kind", "tracks", "albums", "artists", "playlists", "stations", "more_page", "links", "empty_message", "videos")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    ALBUMS_FIELD_NUMBER: _ClassVar[int]
    ARTISTS_FIELD_NUMBER: _ClassVar[int]
    PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    STATIONS_FIELD_NUMBER: _ClassVar[int]
    MORE_PAGE_FIELD_NUMBER: _ClassVar[int]
    LINKS_FIELD_NUMBER: _ClassVar[int]
    EMPTY_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    VIDEOS_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    subtitle: str
    kind: str
    tracks: _containers.RepeatedCompositeFieldContainer[MusicTrack]
    albums: _containers.RepeatedCompositeFieldContainer[MusicAlbumRef]
    artists: _containers.RepeatedCompositeFieldContainer[MusicArtistRef]
    playlists: _containers.RepeatedCompositeFieldContainer[MusicPlaylistRef]
    stations: _containers.RepeatedCompositeFieldContainer[MusicStationRef]
    more_page: str
    links: _containers.RepeatedCompositeFieldContainer[MusicLink]
    empty_message: str
    videos: _containers.RepeatedCompositeFieldContainer[MusicVideoRef]
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., subtitle: _Optional[str] = ..., kind: _Optional[str] = ..., tracks: _Optional[_Iterable[_Union[MusicTrack, _Mapping]]] = ..., albums: _Optional[_Iterable[_Union[MusicAlbumRef, _Mapping]]] = ..., artists: _Optional[_Iterable[_Union[MusicArtistRef, _Mapping]]] = ..., playlists: _Optional[_Iterable[_Union[MusicPlaylistRef, _Mapping]]] = ..., stations: _Optional[_Iterable[_Union[MusicStationRef, _Mapping]]] = ..., more_page: _Optional[str] = ..., links: _Optional[_Iterable[_Union[MusicLink, _Mapping]]] = ..., empty_message: _Optional[str] = ..., videos: _Optional[_Iterable[_Union[MusicVideoRef, _Mapping]]] = ...) -> None: ...

class MusicComment(_message.Message):
    __slots__ = ("id", "author", "avatar_url", "text", "time_ms", "likes", "liked", "hot", "section", "location", "cursor")
    ID_FIELD_NUMBER: _ClassVar[int]
    AUTHOR_FIELD_NUMBER: _ClassVar[int]
    AVATAR_URL_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    TIME_MS_FIELD_NUMBER: _ClassVar[int]
    LIKES_FIELD_NUMBER: _ClassVar[int]
    LIKED_FIELD_NUMBER: _ClassVar[int]
    HOT_FIELD_NUMBER: _ClassVar[int]
    SECTION_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    id: str
    author: str
    avatar_url: str
    text: str
    time_ms: int
    likes: int
    liked: bool
    hot: bool
    section: str
    location: str
    cursor: str
    def __init__(self, id: _Optional[str] = ..., author: _Optional[str] = ..., avatar_url: _Optional[str] = ..., text: _Optional[str] = ..., time_ms: _Optional[int] = ..., likes: _Optional[int] = ..., liked: _Optional[bool] = ..., hot: _Optional[bool] = ..., section: _Optional[str] = ..., location: _Optional[str] = ..., cursor: _Optional[str] = ...) -> None: ...

class GetMusicCapabilitiesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetMusicCapabilitiesResponse(_message.Message):
    __slots__ = ("capabilities",)
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    capabilities: MusicPlatformCapabilities
    def __init__(self, capabilities: _Optional[_Union[MusicPlatformCapabilities, _Mapping]] = ...) -> None: ...

class GetMusicHomeRequest(_message.Message):
    __slots__ = ("language",)
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    language: str
    def __init__(self, language: _Optional[str] = ...) -> None: ...

class GetMusicHomeResponse(_message.Message):
    __slots__ = ("sections",)
    SECTIONS_FIELD_NUMBER: _ClassVar[int]
    sections: _containers.RepeatedCompositeFieldContainer[MusicSection]
    def __init__(self, sections: _Optional[_Iterable[_Union[MusicSection, _Mapping]]] = ...) -> None: ...

class GetMusicBrowseRequest(_message.Message):
    __slots__ = ("page", "language")
    PAGE_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    page: str
    language: str
    def __init__(self, page: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetMusicBrowseResponse(_message.Message):
    __slots__ = ("title", "subtitle", "image_url", "description", "sections")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    SECTIONS_FIELD_NUMBER: _ClassVar[int]
    title: str
    subtitle: str
    image_url: str
    description: str
    sections: _containers.RepeatedCompositeFieldContainer[MusicSection]
    def __init__(self, title: _Optional[str] = ..., subtitle: _Optional[str] = ..., image_url: _Optional[str] = ..., description: _Optional[str] = ..., sections: _Optional[_Iterable[_Union[MusicSection, _Mapping]]] = ...) -> None: ...

class SearchMusicPlatformRequest(_message.Message):
    __slots__ = ("query", "kind", "offset", "limit", "language")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    query: str
    kind: str
    offset: int
    limit: int
    language: str
    def __init__(self, query: _Optional[str] = ..., kind: _Optional[str] = ..., offset: _Optional[int] = ..., limit: _Optional[int] = ..., language: _Optional[str] = ...) -> None: ...

class SearchMusicPlatformResponse(_message.Message):
    __slots__ = ("tracks", "albums", "artists", "playlists", "suggestions", "has_more", "videos")
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    ALBUMS_FIELD_NUMBER: _ClassVar[int]
    ARTISTS_FIELD_NUMBER: _ClassVar[int]
    PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    SUGGESTIONS_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    VIDEOS_FIELD_NUMBER: _ClassVar[int]
    tracks: _containers.RepeatedCompositeFieldContainer[MusicTrack]
    albums: _containers.RepeatedCompositeFieldContainer[MusicAlbumRef]
    artists: _containers.RepeatedCompositeFieldContainer[MusicArtistRef]
    playlists: _containers.RepeatedCompositeFieldContainer[MusicPlaylistRef]
    suggestions: _containers.RepeatedScalarFieldContainer[str]
    has_more: bool
    videos: _containers.RepeatedCompositeFieldContainer[MusicVideoRef]
    def __init__(self, tracks: _Optional[_Iterable[_Union[MusicTrack, _Mapping]]] = ..., albums: _Optional[_Iterable[_Union[MusicAlbumRef, _Mapping]]] = ..., artists: _Optional[_Iterable[_Union[MusicArtistRef, _Mapping]]] = ..., playlists: _Optional[_Iterable[_Union[MusicPlaylistRef, _Mapping]]] = ..., suggestions: _Optional[_Iterable[str]] = ..., has_more: _Optional[bool] = ..., videos: _Optional[_Iterable[_Union[MusicVideoRef, _Mapping]]] = ...) -> None: ...

class GetMusicAlbumRequest(_message.Message):
    __slots__ = ("album_id", "language")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    language: str
    def __init__(self, album_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetMusicAlbumResponse(_message.Message):
    __slots__ = ("album", "tracks")
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    album: MusicAlbumRef
    tracks: _containers.RepeatedCompositeFieldContainer[MusicTrack]
    def __init__(self, album: _Optional[_Union[MusicAlbumRef, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[MusicTrack, _Mapping]]] = ...) -> None: ...

class GetMusicArtistRequest(_message.Message):
    __slots__ = ("artist_id", "language")
    ARTIST_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    artist_id: str
    language: str
    def __init__(self, artist_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetMusicArtistResponse(_message.Message):
    __slots__ = ("artist", "tracks", "albums", "videos")
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    ALBUMS_FIELD_NUMBER: _ClassVar[int]
    VIDEOS_FIELD_NUMBER: _ClassVar[int]
    artist: MusicArtistRef
    tracks: _containers.RepeatedCompositeFieldContainer[MusicTrack]
    albums: _containers.RepeatedCompositeFieldContainer[MusicAlbumRef]
    videos: _containers.RepeatedCompositeFieldContainer[MusicVideoRef]
    def __init__(self, artist: _Optional[_Union[MusicArtistRef, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[MusicTrack, _Mapping]]] = ..., albums: _Optional[_Iterable[_Union[MusicAlbumRef, _Mapping]]] = ..., videos: _Optional[_Iterable[_Union[MusicVideoRef, _Mapping]]] = ...) -> None: ...

class GetMusicPlaylistRequest(_message.Message):
    __slots__ = ("playlist_id", "language")
    PLAYLIST_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    playlist_id: str
    language: str
    def __init__(self, playlist_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetMusicPlaylistResponse(_message.Message):
    __slots__ = ("playlist", "tracks")
    PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    playlist: MusicPlaylistRef
    tracks: _containers.RepeatedCompositeFieldContainer[MusicTrack]
    def __init__(self, playlist: _Optional[_Union[MusicPlaylistRef, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[MusicTrack, _Mapping]]] = ...) -> None: ...

class GetMusicUserLibraryRequest(_message.Message):
    __slots__ = ("language",)
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    language: str
    def __init__(self, language: _Optional[str] = ...) -> None: ...

class GetMusicUserLibraryResponse(_message.Message):
    __slots__ = ("signed_in", "liked_tracks", "my_playlists", "saved_playlists", "saved_albums", "recent_tracks")
    SIGNED_IN_FIELD_NUMBER: _ClassVar[int]
    LIKED_TRACKS_FIELD_NUMBER: _ClassVar[int]
    MY_PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    SAVED_PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    SAVED_ALBUMS_FIELD_NUMBER: _ClassVar[int]
    RECENT_TRACKS_FIELD_NUMBER: _ClassVar[int]
    signed_in: bool
    liked_tracks: _containers.RepeatedCompositeFieldContainer[MusicTrack]
    my_playlists: _containers.RepeatedCompositeFieldContainer[MusicPlaylistRef]
    saved_playlists: _containers.RepeatedCompositeFieldContainer[MusicPlaylistRef]
    saved_albums: _containers.RepeatedCompositeFieldContainer[MusicAlbumRef]
    recent_tracks: _containers.RepeatedCompositeFieldContainer[MusicTrack]
    def __init__(self, signed_in: _Optional[bool] = ..., liked_tracks: _Optional[_Iterable[_Union[MusicTrack, _Mapping]]] = ..., my_playlists: _Optional[_Iterable[_Union[MusicPlaylistRef, _Mapping]]] = ..., saved_playlists: _Optional[_Iterable[_Union[MusicPlaylistRef, _Mapping]]] = ..., saved_albums: _Optional[_Iterable[_Union[MusicAlbumRef, _Mapping]]] = ..., recent_tracks: _Optional[_Iterable[_Union[MusicTrack, _Mapping]]] = ...) -> None: ...

class GetMusicStationTracksRequest(_message.Message):
    __slots__ = ("station_id", "language")
    STATION_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    station_id: str
    language: str
    def __init__(self, station_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetMusicStationTracksResponse(_message.Message):
    __slots__ = ("station", "tracks")
    STATION_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    station: MusicStationRef
    tracks: _containers.RepeatedCompositeFieldContainer[MusicTrack]
    def __init__(self, station: _Optional[_Union[MusicStationRef, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[MusicTrack, _Mapping]]] = ...) -> None: ...

class GetMusicTrackCommentsRequest(_message.Message):
    __slots__ = ("track_id", "offset", "limit", "section", "cursor")
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    SECTION_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    track_id: str
    offset: int
    limit: int
    section: str
    cursor: str
    def __init__(self, track_id: _Optional[str] = ..., offset: _Optional[int] = ..., limit: _Optional[int] = ..., section: _Optional[str] = ..., cursor: _Optional[str] = ...) -> None: ...

class GetMusicTrackCommentsResponse(_message.Message):
    __slots__ = ("comments", "total", "has_more", "recent_hot_comments", "has_more_recent_hot", "hot_comments", "has_more_hot", "next_cursor", "next_hot_cursor", "next_recent_hot_cursor")
    COMMENTS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    RECENT_HOT_COMMENTS_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_RECENT_HOT_FIELD_NUMBER: _ClassVar[int]
    HOT_COMMENTS_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_HOT_FIELD_NUMBER: _ClassVar[int]
    NEXT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    NEXT_HOT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    NEXT_RECENT_HOT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    comments: _containers.RepeatedCompositeFieldContainer[MusicComment]
    total: int
    has_more: bool
    recent_hot_comments: _containers.RepeatedCompositeFieldContainer[MusicComment]
    has_more_recent_hot: bool
    hot_comments: _containers.RepeatedCompositeFieldContainer[MusicComment]
    has_more_hot: bool
    next_cursor: str
    next_hot_cursor: str
    next_recent_hot_cursor: str
    def __init__(self, comments: _Optional[_Iterable[_Union[MusicComment, _Mapping]]] = ..., total: _Optional[int] = ..., has_more: _Optional[bool] = ..., recent_hot_comments: _Optional[_Iterable[_Union[MusicComment, _Mapping]]] = ..., has_more_recent_hot: _Optional[bool] = ..., hot_comments: _Optional[_Iterable[_Union[MusicComment, _Mapping]]] = ..., has_more_hot: _Optional[bool] = ..., next_cursor: _Optional[str] = ..., next_hot_cursor: _Optional[str] = ..., next_recent_hot_cursor: _Optional[str] = ...) -> None: ...

class SetMusicFavoriteRequest(_message.Message):
    __slots__ = ("kind", "id", "favorite")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    favorite: bool
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., favorite: _Optional[bool] = ...) -> None: ...

class SetMusicFavoriteResponse(_message.Message):
    __slots__ = ("favorite",)
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    favorite: bool
    def __init__(self, favorite: _Optional[bool] = ...) -> None: ...

class CheckMusicLikedRequest(_message.Message):
    __slots__ = ("track_ids",)
    TRACK_IDS_FIELD_NUMBER: _ClassVar[int]
    track_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, track_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class CheckMusicLikedResponse(_message.Message):
    __slots__ = ("liked",)
    class LikedEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: bool
        def __init__(self, key: _Optional[str] = ..., value: _Optional[bool] = ...) -> None: ...
    LIKED_FIELD_NUMBER: _ClassVar[int]
    liked: _containers.ScalarMap[str, bool]
    def __init__(self, liked: _Optional[_Mapping[str, bool]] = ...) -> None: ...

class ManageMusicPlaylistRequest(_message.Message):
    __slots__ = ("action", "playlist_id", "name", "track_ids")
    ACTION_FIELD_NUMBER: _ClassVar[int]
    PLAYLIST_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TRACK_IDS_FIELD_NUMBER: _ClassVar[int]
    action: str
    playlist_id: str
    name: str
    track_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, action: _Optional[str] = ..., playlist_id: _Optional[str] = ..., name: _Optional[str] = ..., track_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ManageMusicPlaylistResponse(_message.Message):
    __slots__ = ("playlist",)
    PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    playlist: MusicPlaylistRef
    def __init__(self, playlist: _Optional[_Union[MusicPlaylistRef, _Mapping]] = ...) -> None: ...

class PostMusicCommentRequest(_message.Message):
    __slots__ = ("track_id", "text")
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    track_id: str
    text: str
    def __init__(self, track_id: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class PostMusicCommentResponse(_message.Message):
    __slots__ = ("comment",)
    COMMENT_FIELD_NUMBER: _ClassVar[int]
    comment: MusicComment
    def __init__(self, comment: _Optional[_Union[MusicComment, _Mapping]] = ...) -> None: ...

class LikeMusicCommentRequest(_message.Message):
    __slots__ = ("track_id", "comment_id", "like")
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    COMMENT_ID_FIELD_NUMBER: _ClassVar[int]
    LIKE_FIELD_NUMBER: _ClassVar[int]
    track_id: str
    comment_id: str
    like: bool
    def __init__(self, track_id: _Optional[str] = ..., comment_id: _Optional[str] = ..., like: _Optional[bool] = ...) -> None: ...

class LikeMusicCommentResponse(_message.Message):
    __slots__ = ("liked",)
    LIKED_FIELD_NUMBER: _ClassVar[int]
    liked: bool
    def __init__(self, liked: _Optional[bool] = ...) -> None: ...

class GetMusicStreamRequest(_message.Message):
    __slots__ = ("track_id", "quality")
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    QUALITY_FIELD_NUMBER: _ClassVar[int]
    track_id: str
    quality: str
    def __init__(self, track_id: _Optional[str] = ..., quality: _Optional[str] = ...) -> None: ...

class GetMusicStreamResponse(_message.Message):
    __slots__ = ("url", "format", "quality", "bitrate_kbps", "source_name", "headers")
    class HeadersEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    URL_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    QUALITY_FIELD_NUMBER: _ClassVar[int]
    BITRATE_KBPS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_NAME_FIELD_NUMBER: _ClassVar[int]
    HEADERS_FIELD_NUMBER: _ClassVar[int]
    url: str
    format: str
    quality: str
    bitrate_kbps: int
    source_name: str
    headers: _containers.ScalarMap[str, str]
    def __init__(self, url: _Optional[str] = ..., format: _Optional[str] = ..., quality: _Optional[str] = ..., bitrate_kbps: _Optional[int] = ..., source_name: _Optional[str] = ..., headers: _Optional[_Mapping[str, str]] = ...) -> None: ...

class MusicVideoQualityOption(_message.Message):
    __slots__ = ("height", "label", "codec", "bitrate_kbps")
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    CODEC_FIELD_NUMBER: _ClassVar[int]
    BITRATE_KBPS_FIELD_NUMBER: _ClassVar[int]
    height: int
    label: str
    codec: str
    bitrate_kbps: int
    def __init__(self, height: _Optional[int] = ..., label: _Optional[str] = ..., codec: _Optional[str] = ..., bitrate_kbps: _Optional[int] = ...) -> None: ...

class GetMusicVideosRequest(_message.Message):
    __slots__ = ("artist_id", "track_id", "browse_kind", "query", "offset", "limit", "language")
    ARTIST_ID_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    BROWSE_KIND_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    artist_id: str
    track_id: str
    browse_kind: str
    query: str
    offset: int
    limit: int
    language: str
    def __init__(self, artist_id: _Optional[str] = ..., track_id: _Optional[str] = ..., browse_kind: _Optional[str] = ..., query: _Optional[str] = ..., offset: _Optional[int] = ..., limit: _Optional[int] = ..., language: _Optional[str] = ...) -> None: ...

class GetMusicVideosResponse(_message.Message):
    __slots__ = ("videos", "has_more")
    VIDEOS_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    videos: _containers.RepeatedCompositeFieldContainer[MusicVideoRef]
    has_more: bool
    def __init__(self, videos: _Optional[_Iterable[_Union[MusicVideoRef, _Mapping]]] = ..., has_more: _Optional[bool] = ...) -> None: ...

class GetMusicVideoStreamRequest(_message.Message):
    __slots__ = ("mv_id", "max_height")
    MV_ID_FIELD_NUMBER: _ClassVar[int]
    MAX_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    mv_id: str
    max_height: int
    def __init__(self, mv_id: _Optional[str] = ..., max_height: _Optional[int] = ...) -> None: ...

class GetMusicVideoStreamResponse(_message.Message):
    __slots__ = ("stream_kind", "url", "audio_url", "content_type", "audio_content_type", "video_codec", "audio_codec", "height", "resolution_label", "duration_ms", "expires_at_unix", "headers", "qualities")
    class HeadersEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    STREAM_KIND_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    AUDIO_URL_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    AUDIO_CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    VIDEO_CODEC_FIELD_NUMBER: _ClassVar[int]
    AUDIO_CODEC_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    RESOLUTION_LABEL_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    HEADERS_FIELD_NUMBER: _ClassVar[int]
    QUALITIES_FIELD_NUMBER: _ClassVar[int]
    stream_kind: MusicVideoStreamKind
    url: str
    audio_url: str
    content_type: str
    audio_content_type: str
    video_codec: str
    audio_codec: str
    height: int
    resolution_label: str
    duration_ms: int
    expires_at_unix: int
    headers: _containers.ScalarMap[str, str]
    qualities: _containers.RepeatedCompositeFieldContainer[MusicVideoQualityOption]
    def __init__(self, stream_kind: _Optional[_Union[MusicVideoStreamKind, str]] = ..., url: _Optional[str] = ..., audio_url: _Optional[str] = ..., content_type: _Optional[str] = ..., audio_content_type: _Optional[str] = ..., video_codec: _Optional[str] = ..., audio_codec: _Optional[str] = ..., height: _Optional[int] = ..., resolution_label: _Optional[str] = ..., duration_ms: _Optional[int] = ..., expires_at_unix: _Optional[int] = ..., headers: _Optional[_Mapping[str, str]] = ..., qualities: _Optional[_Iterable[_Union[MusicVideoQualityOption, _Mapping]]] = ...) -> None: ...

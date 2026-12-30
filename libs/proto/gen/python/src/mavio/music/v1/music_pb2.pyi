import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf import duration_pb2 as _duration_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from mavio.library.v1 import item_pb2 as _item_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class MusicLibraryScope(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    MUSIC_LIBRARY_SCOPE_UNSPECIFIED: _ClassVar[MusicLibraryScope]
    MUSIC_LIBRARY_SCOPE_SERVER: _ClassVar[MusicLibraryScope]
    MUSIC_LIBRARY_SCOPE_PERSONAL: _ClassVar[MusicLibraryScope]
MUSIC_LIBRARY_SCOPE_UNSPECIFIED: MusicLibraryScope
MUSIC_LIBRARY_SCOPE_SERVER: MusicLibraryScope
MUSIC_LIBRARY_SCOPE_PERSONAL: MusicLibraryScope

class UserLibraryEntry(_message.Message):
    __slots__ = ("id", "item_id", "item", "pinned", "added_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    ADDED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    item_id: str
    item: _item_pb2.Item
    pinned: bool
    added_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., item_id: _Optional[str] = ..., item: _Optional[_Union[_item_pb2.Item, _Mapping]] = ..., pinned: _Optional[bool] = ..., added_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetMyMusicLibraryRequest(_message.Message):
    __slots__ = ("kind", "limit", "offset")
    KIND_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    kind: _item_pb2.ItemKind
    limit: int
    offset: int
    def __init__(self, kind: _Optional[_Union[_item_pb2.ItemKind, str]] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class GetMyMusicLibraryResponse(_message.Message):
    __slots__ = ("entries", "total", "scope")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[UserLibraryEntry]
    total: int
    scope: MusicLibraryScope
    def __init__(self, entries: _Optional[_Iterable[_Union[UserLibraryEntry, _Mapping]]] = ..., total: _Optional[int] = ..., scope: _Optional[_Union[MusicLibraryScope, str]] = ...) -> None: ...

class AddToMyMusicLibraryRequest(_message.Message):
    __slots__ = ("item_id", "pinned")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    pinned: bool
    def __init__(self, item_id: _Optional[str] = ..., pinned: _Optional[bool] = ...) -> None: ...

class AddToMyMusicLibraryResponse(_message.Message):
    __slots__ = ("entry",)
    ENTRY_FIELD_NUMBER: _ClassVar[int]
    entry: UserLibraryEntry
    def __init__(self, entry: _Optional[_Union[UserLibraryEntry, _Mapping]] = ...) -> None: ...

class RemoveFromMyMusicLibraryRequest(_message.Message):
    __slots__ = ("item_id",)
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    def __init__(self, item_id: _Optional[str] = ...) -> None: ...

class RemoveFromMyMusicLibraryResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SetMusicLibraryScopeRequest(_message.Message):
    __slots__ = ("scope",)
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scope: MusicLibraryScope
    def __init__(self, scope: _Optional[_Union[MusicLibraryScope, str]] = ...) -> None: ...

class SetMusicLibraryScopeResponse(_message.Message):
    __slots__ = ("scope",)
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scope: MusicLibraryScope
    def __init__(self, scope: _Optional[_Union[MusicLibraryScope, str]] = ...) -> None: ...

class TrackAnalysis(_message.Message):
    __slots__ = ("item_id", "loudness_lufs", "true_peak_dbtp", "fade_in", "fade_out", "bpm", "bpm_confidence", "musical_key", "key_confidence", "energy", "danceability", "valence", "acousticness", "waveform_peaks", "embedding_model", "analyzed_at")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LOUDNESS_LUFS_FIELD_NUMBER: _ClassVar[int]
    TRUE_PEAK_DBTP_FIELD_NUMBER: _ClassVar[int]
    FADE_IN_FIELD_NUMBER: _ClassVar[int]
    FADE_OUT_FIELD_NUMBER: _ClassVar[int]
    BPM_FIELD_NUMBER: _ClassVar[int]
    BPM_CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    MUSICAL_KEY_FIELD_NUMBER: _ClassVar[int]
    KEY_CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    ENERGY_FIELD_NUMBER: _ClassVar[int]
    DANCEABILITY_FIELD_NUMBER: _ClassVar[int]
    VALENCE_FIELD_NUMBER: _ClassVar[int]
    ACOUSTICNESS_FIELD_NUMBER: _ClassVar[int]
    WAVEFORM_PEAKS_FIELD_NUMBER: _ClassVar[int]
    EMBEDDING_MODEL_FIELD_NUMBER: _ClassVar[int]
    ANALYZED_AT_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    loudness_lufs: float
    true_peak_dbtp: float
    fade_in: _duration_pb2.Duration
    fade_out: _duration_pb2.Duration
    bpm: float
    bpm_confidence: float
    musical_key: str
    key_confidence: float
    energy: float
    danceability: float
    valence: float
    acousticness: float
    waveform_peaks: bytes
    embedding_model: str
    analyzed_at: _timestamp_pb2.Timestamp
    def __init__(self, item_id: _Optional[str] = ..., loudness_lufs: _Optional[float] = ..., true_peak_dbtp: _Optional[float] = ..., fade_in: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., fade_out: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., bpm: _Optional[float] = ..., bpm_confidence: _Optional[float] = ..., musical_key: _Optional[str] = ..., key_confidence: _Optional[float] = ..., energy: _Optional[float] = ..., danceability: _Optional[float] = ..., valence: _Optional[float] = ..., acousticness: _Optional[float] = ..., waveform_peaks: _Optional[bytes] = ..., embedding_model: _Optional[str] = ..., analyzed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetTrackAnalysisRequest(_message.Message):
    __slots__ = ("item_id",)
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    def __init__(self, item_id: _Optional[str] = ...) -> None: ...

class GetTrackAnalysisResponse(_message.Message):
    __slots__ = ("analysis",)
    ANALYSIS_FIELD_NUMBER: _ClassVar[int]
    analysis: TrackAnalysis
    def __init__(self, analysis: _Optional[_Union[TrackAnalysis, _Mapping]] = ...) -> None: ...

class UpsertAudioEmbeddingRequest(_message.Message):
    __slots__ = ("item_id", "model", "embedding")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    EMBEDDING_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    model: str
    embedding: _containers.RepeatedScalarFieldContainer[float]
    def __init__(self, item_id: _Optional[str] = ..., model: _Optional[str] = ..., embedding: _Optional[_Iterable[float]] = ...) -> None: ...

class UpsertAudioEmbeddingResponse(_message.Message):
    __slots__ = ("analysis",)
    ANALYSIS_FIELD_NUMBER: _ClassVar[int]
    analysis: TrackAnalysis
    def __init__(self, analysis: _Optional[_Union[TrackAnalysis, _Mapping]] = ...) -> None: ...

class GetSongRadioRequest(_message.Message):
    __slots__ = ("seed_item_id", "limit")
    SEED_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    seed_item_id: str
    limit: int
    def __init__(self, seed_item_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class GetSongRadioResponse(_message.Message):
    __slots__ = ("tracks",)
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    tracks: _containers.RepeatedCompositeFieldContainer[_item_pb2.Item]
    def __init__(self, tracks: _Optional[_Iterable[_Union[_item_pb2.Item, _Mapping]]] = ...) -> None: ...

class BridgeTwoSongsRequest(_message.Message):
    __slots__ = ("start_item_id", "end_item_id", "steps")
    START_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    END_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    start_item_id: str
    end_item_id: str
    steps: int
    def __init__(self, start_item_id: _Optional[str] = ..., end_item_id: _Optional[str] = ..., steps: _Optional[int] = ...) -> None: ...

class BridgeTwoSongsResponse(_message.Message):
    __slots__ = ("tracks",)
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    tracks: _containers.RepeatedCompositeFieldContainer[_item_pb2.Item]
    def __init__(self, tracks: _Optional[_Iterable[_Union[_item_pb2.Item, _Mapping]]] = ...) -> None: ...

class FindSimilarByEarRequest(_message.Message):
    __slots__ = ("seed_item_id", "limit")
    SEED_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    seed_item_id: str
    limit: int
    def __init__(self, seed_item_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class SimilarTrack(_message.Message):
    __slots__ = ("track", "similarity", "reason")
    TRACK_FIELD_NUMBER: _ClassVar[int]
    SIMILARITY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    track: _item_pb2.Item
    similarity: float
    reason: str
    def __init__(self, track: _Optional[_Union[_item_pb2.Item, _Mapping]] = ..., similarity: _Optional[float] = ..., reason: _Optional[str] = ...) -> None: ...

class FindSimilarByEarResponse(_message.Message):
    __slots__ = ("tracks",)
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    tracks: _containers.RepeatedCompositeFieldContainer[SimilarTrack]
    def __init__(self, tracks: _Optional[_Iterable[_Union[SimilarTrack, _Mapping]]] = ...) -> None: ...

class TagFieldDiff(_message.Message):
    __slots__ = ("field", "before", "after")
    FIELD_FIELD_NUMBER: _ClassVar[int]
    BEFORE_FIELD_NUMBER: _ClassVar[int]
    AFTER_FIELD_NUMBER: _ClassVar[int]
    field: str
    before: str
    after: str
    def __init__(self, field: _Optional[str] = ..., before: _Optional[str] = ..., after: _Optional[str] = ...) -> None: ...

class LibraryManagementItemDiff(_message.Message):
    __slots__ = ("item_id", "path", "new_path", "tag_diffs")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    NEW_PATH_FIELD_NUMBER: _ClassVar[int]
    TAG_DIFFS_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    path: str
    new_path: str
    tag_diffs: _containers.RepeatedCompositeFieldContainer[TagFieldDiff]
    def __init__(self, item_id: _Optional[str] = ..., path: _Optional[str] = ..., new_path: _Optional[str] = ..., tag_diffs: _Optional[_Iterable[_Union[TagFieldDiff, _Mapping]]] = ...) -> None: ...

class PreviewLibraryManagementRequest(_message.Message):
    __slots__ = ("item_ids", "write_tags", "organize_files")
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    WRITE_TAGS_FIELD_NUMBER: _ClassVar[int]
    ORGANIZE_FILES_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    write_tags: bool
    organize_files: bool
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ..., write_tags: _Optional[bool] = ..., organize_files: _Optional[bool] = ...) -> None: ...

class PreviewLibraryManagementResponse(_message.Message):
    __slots__ = ("plan_id", "diffs")
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    DIFFS_FIELD_NUMBER: _ClassVar[int]
    plan_id: str
    diffs: _containers.RepeatedCompositeFieldContainer[LibraryManagementItemDiff]
    def __init__(self, plan_id: _Optional[str] = ..., diffs: _Optional[_Iterable[_Union[LibraryManagementItemDiff, _Mapping]]] = ...) -> None: ...

class ApplyLibraryManagementRequest(_message.Message):
    __slots__ = ("plan_id",)
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    plan_id: str
    def __init__(self, plan_id: _Optional[str] = ...) -> None: ...

class ApplyLibraryManagementResponse(_message.Message):
    __slots__ = ("undo_id", "updated_count")
    UNDO_ID_FIELD_NUMBER: _ClassVar[int]
    UPDATED_COUNT_FIELD_NUMBER: _ClassVar[int]
    undo_id: str
    updated_count: int
    def __init__(self, undo_id: _Optional[str] = ..., updated_count: _Optional[int] = ...) -> None: ...

class UndoLibraryManagementRequest(_message.Message):
    __slots__ = ("undo_id",)
    UNDO_ID_FIELD_NUMBER: _ClassVar[int]
    undo_id: str
    def __init__(self, undo_id: _Optional[str] = ...) -> None: ...

class UndoLibraryManagementResponse(_message.Message):
    __slots__ = ("restored_count",)
    RESTORED_COUNT_FIELD_NUMBER: _ClassVar[int]
    restored_count: int
    def __init__(self, restored_count: _Optional[int] = ...) -> None: ...

class Flow(_message.Message):
    __slots__ = ("id", "library_id", "name", "seed_kind", "seed_value", "target_count", "rotate_every_hours", "download_budget_mb", "playlist_id", "enabled", "last_rotated_at", "next_rotate_at", "created_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SEED_KIND_FIELD_NUMBER: _ClassVar[int]
    SEED_VALUE_FIELD_NUMBER: _ClassVar[int]
    TARGET_COUNT_FIELD_NUMBER: _ClassVar[int]
    ROTATE_EVERY_HOURS_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BUDGET_MB_FIELD_NUMBER: _ClassVar[int]
    PLAYLIST_ID_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    LAST_ROTATED_AT_FIELD_NUMBER: _ClassVar[int]
    NEXT_ROTATE_AT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    library_id: str
    name: str
    seed_kind: str
    seed_value: str
    target_count: int
    rotate_every_hours: int
    download_budget_mb: int
    playlist_id: str
    enabled: bool
    last_rotated_at: _timestamp_pb2.Timestamp
    next_rotate_at: _timestamp_pb2.Timestamp
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., library_id: _Optional[str] = ..., name: _Optional[str] = ..., seed_kind: _Optional[str] = ..., seed_value: _Optional[str] = ..., target_count: _Optional[int] = ..., rotate_every_hours: _Optional[int] = ..., download_budget_mb: _Optional[int] = ..., playlist_id: _Optional[str] = ..., enabled: _Optional[bool] = ..., last_rotated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., next_rotate_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListFlowsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListFlowsResponse(_message.Message):
    __slots__ = ("flows",)
    FLOWS_FIELD_NUMBER: _ClassVar[int]
    flows: _containers.RepeatedCompositeFieldContainer[Flow]
    def __init__(self, flows: _Optional[_Iterable[_Union[Flow, _Mapping]]] = ...) -> None: ...

class CreateFlowRequest(_message.Message):
    __slots__ = ("library_id", "name", "seed_kind", "seed_value", "target_count", "rotate_every_hours", "download_budget_mb")
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SEED_KIND_FIELD_NUMBER: _ClassVar[int]
    SEED_VALUE_FIELD_NUMBER: _ClassVar[int]
    TARGET_COUNT_FIELD_NUMBER: _ClassVar[int]
    ROTATE_EVERY_HOURS_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BUDGET_MB_FIELD_NUMBER: _ClassVar[int]
    library_id: str
    name: str
    seed_kind: str
    seed_value: str
    target_count: int
    rotate_every_hours: int
    download_budget_mb: int
    def __init__(self, library_id: _Optional[str] = ..., name: _Optional[str] = ..., seed_kind: _Optional[str] = ..., seed_value: _Optional[str] = ..., target_count: _Optional[int] = ..., rotate_every_hours: _Optional[int] = ..., download_budget_mb: _Optional[int] = ...) -> None: ...

class CreateFlowResponse(_message.Message):
    __slots__ = ("flow",)
    FLOW_FIELD_NUMBER: _ClassVar[int]
    flow: Flow
    def __init__(self, flow: _Optional[_Union[Flow, _Mapping]] = ...) -> None: ...

class UpdateFlowRequest(_message.Message):
    __slots__ = ("id", "name", "seed_kind", "seed_value", "target_count", "rotate_every_hours", "download_budget_mb", "enabled")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SEED_KIND_FIELD_NUMBER: _ClassVar[int]
    SEED_VALUE_FIELD_NUMBER: _ClassVar[int]
    TARGET_COUNT_FIELD_NUMBER: _ClassVar[int]
    ROTATE_EVERY_HOURS_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BUDGET_MB_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    seed_kind: str
    seed_value: str
    target_count: int
    rotate_every_hours: int
    download_budget_mb: int
    enabled: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., seed_kind: _Optional[str] = ..., seed_value: _Optional[str] = ..., target_count: _Optional[int] = ..., rotate_every_hours: _Optional[int] = ..., download_budget_mb: _Optional[int] = ..., enabled: _Optional[bool] = ...) -> None: ...

class UpdateFlowResponse(_message.Message):
    __slots__ = ("flow",)
    FLOW_FIELD_NUMBER: _ClassVar[int]
    flow: Flow
    def __init__(self, flow: _Optional[_Union[Flow, _Mapping]] = ...) -> None: ...

class DeleteFlowRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteFlowResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RotateFlowNowRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class RotateFlowNowResponse(_message.Message):
    __slots__ = ("flow", "tracks")
    FLOW_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    flow: Flow
    tracks: _containers.RepeatedCompositeFieldContainer[_item_pb2.Item]
    def __init__(self, flow: _Optional[_Union[Flow, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[_item_pb2.Item, _Mapping]]] = ...) -> None: ...

class PromoteFlowTrackRequest(_message.Message):
    __slots__ = ("flow_id", "item_id")
    FLOW_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    flow_id: str
    item_id: str
    def __init__(self, flow_id: _Optional[str] = ..., item_id: _Optional[str] = ...) -> None: ...

class PromoteFlowTrackResponse(_message.Message):
    __slots__ = ("track",)
    TRACK_FIELD_NUMBER: _ClassVar[int]
    track: _item_pb2.Item
    def __init__(self, track: _Optional[_Union[_item_pb2.Item, _Mapping]] = ...) -> None: ...

class RecordPlayEventRequest(_message.Message):
    __slots__ = ("item_id", "duration_played", "completed", "source", "content_kind")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    DURATION_PLAYED_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_KIND_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    duration_played: _duration_pb2.Duration
    completed: bool
    source: str
    content_kind: str
    def __init__(self, item_id: _Optional[str] = ..., duration_played: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., completed: _Optional[bool] = ..., source: _Optional[str] = ..., content_kind: _Optional[str] = ...) -> None: ...

class RecordPlayEventResponse(_message.Message):
    __slots__ = ("event_id",)
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    def __init__(self, event_id: _Optional[str] = ...) -> None: ...

class RecordOnlinePlayEventRequest(_message.Message):
    __slots__ = ("track", "duration_played", "completed", "source", "content_kind")
    TRACK_FIELD_NUMBER: _ClassVar[int]
    DURATION_PLAYED_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_KIND_FIELD_NUMBER: _ClassVar[int]
    track: OnlineMusicTrack
    duration_played: _duration_pb2.Duration
    completed: bool
    source: str
    content_kind: str
    def __init__(self, track: _Optional[_Union[OnlineMusicTrack, _Mapping]] = ..., duration_played: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., completed: _Optional[bool] = ..., source: _Optional[str] = ..., content_kind: _Optional[str] = ...) -> None: ...

class RecordOnlinePlayEventResponse(_message.Message):
    __slots__ = ("event_id",)
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    def __init__(self, event_id: _Optional[str] = ...) -> None: ...

class UnifiedPlayRecord(_message.Message):
    __slots__ = ("is_local", "item", "online_track", "played_at", "play_count")
    IS_LOCAL_FIELD_NUMBER: _ClassVar[int]
    ITEM_FIELD_NUMBER: _ClassVar[int]
    ONLINE_TRACK_FIELD_NUMBER: _ClassVar[int]
    PLAYED_AT_FIELD_NUMBER: _ClassVar[int]
    PLAY_COUNT_FIELD_NUMBER: _ClassVar[int]
    is_local: bool
    item: _item_pb2.Item
    online_track: OnlineMusicTrack
    played_at: _timestamp_pb2.Timestamp
    play_count: int
    def __init__(self, is_local: _Optional[bool] = ..., item: _Optional[_Union[_item_pb2.Item, _Mapping]] = ..., online_track: _Optional[_Union[OnlineMusicTrack, _Mapping]] = ..., played_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., play_count: _Optional[int] = ...) -> None: ...

class RankedPlayItem(_message.Message):
    __slots__ = ("item", "play_count", "total_duration")
    ITEM_FIELD_NUMBER: _ClassVar[int]
    PLAY_COUNT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_DURATION_FIELD_NUMBER: _ClassVar[int]
    item: _item_pb2.Item
    play_count: int
    total_duration: _duration_pb2.Duration
    def __init__(self, item: _Optional[_Union[_item_pb2.Item, _Mapping]] = ..., play_count: _Optional[int] = ..., total_duration: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ...) -> None: ...

class RankedArtistPlay(_message.Message):
    __slots__ = ("artist_name", "play_count", "total_duration")
    ARTIST_NAME_FIELD_NUMBER: _ClassVar[int]
    PLAY_COUNT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_DURATION_FIELD_NUMBER: _ClassVar[int]
    artist_name: str
    play_count: int
    total_duration: _duration_pb2.Duration
    def __init__(self, artist_name: _Optional[str] = ..., play_count: _Optional[int] = ..., total_duration: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ...) -> None: ...

class GetMusicStatsRequest(_message.Message):
    __slots__ = ("days", "limit")
    DAYS_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    days: int
    limit: int
    def __init__(self, days: _Optional[int] = ..., limit: _Optional[int] = ...) -> None: ...

class GetMusicStatsResponse(_message.Message):
    __slots__ = ("total_plays", "total_listening_time", "top_tracks", "on_repeat", "top_artists", "recent_plays", "recent_unified_plays", "unified_on_repeat")
    TOTAL_PLAYS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_LISTENING_TIME_FIELD_NUMBER: _ClassVar[int]
    TOP_TRACKS_FIELD_NUMBER: _ClassVar[int]
    ON_REPEAT_FIELD_NUMBER: _ClassVar[int]
    TOP_ARTISTS_FIELD_NUMBER: _ClassVar[int]
    RECENT_PLAYS_FIELD_NUMBER: _ClassVar[int]
    RECENT_UNIFIED_PLAYS_FIELD_NUMBER: _ClassVar[int]
    UNIFIED_ON_REPEAT_FIELD_NUMBER: _ClassVar[int]
    total_plays: int
    total_listening_time: _duration_pb2.Duration
    top_tracks: _containers.RepeatedCompositeFieldContainer[RankedPlayItem]
    on_repeat: _containers.RepeatedCompositeFieldContainer[RankedPlayItem]
    top_artists: _containers.RepeatedCompositeFieldContainer[RankedArtistPlay]
    recent_plays: _containers.RepeatedCompositeFieldContainer[RankedPlayItem]
    recent_unified_plays: _containers.RepeatedCompositeFieldContainer[UnifiedPlayRecord]
    unified_on_repeat: _containers.RepeatedCompositeFieldContainer[UnifiedPlayRecord]
    def __init__(self, total_plays: _Optional[int] = ..., total_listening_time: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., top_tracks: _Optional[_Iterable[_Union[RankedPlayItem, _Mapping]]] = ..., on_repeat: _Optional[_Iterable[_Union[RankedPlayItem, _Mapping]]] = ..., top_artists: _Optional[_Iterable[_Union[RankedArtistPlay, _Mapping]]] = ..., recent_plays: _Optional[_Iterable[_Union[RankedPlayItem, _Mapping]]] = ..., recent_unified_plays: _Optional[_Iterable[_Union[UnifiedPlayRecord, _Mapping]]] = ..., unified_on_repeat: _Optional[_Iterable[_Union[UnifiedPlayRecord, _Mapping]]] = ...) -> None: ...

class TasteGroup(_message.Message):
    __slots__ = ("id", "name", "description", "seed_tags", "tracks", "mean_bpm", "mean_energy", "mean_valence")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    SEED_TAGS_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    MEAN_BPM_FIELD_NUMBER: _ClassVar[int]
    MEAN_ENERGY_FIELD_NUMBER: _ClassVar[int]
    MEAN_VALENCE_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    seed_tags: _containers.RepeatedScalarFieldContainer[str]
    tracks: _containers.RepeatedCompositeFieldContainer[_item_pb2.Item]
    mean_bpm: float
    mean_energy: float
    mean_valence: float
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., seed_tags: _Optional[_Iterable[str]] = ..., tracks: _Optional[_Iterable[_Union[_item_pb2.Item, _Mapping]]] = ..., mean_bpm: _Optional[float] = ..., mean_energy: _Optional[float] = ..., mean_valence: _Optional[float] = ...) -> None: ...

class GetTasteProfileRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetTasteProfileResponse(_message.Message):
    __slots__ = ("top_genres", "groups", "computed_at")
    TOP_GENRES_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    COMPUTED_AT_FIELD_NUMBER: _ClassVar[int]
    top_genres: _containers.RepeatedScalarFieldContainer[str]
    groups: _containers.RepeatedCompositeFieldContainer[TasteGroup]
    computed_at: _timestamp_pb2.Timestamp
    def __init__(self, top_genres: _Optional[_Iterable[str]] = ..., groups: _Optional[_Iterable[_Union[TasteGroup, _Mapping]]] = ..., computed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RebuildTasteProfileRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RebuildTasteProfileResponse(_message.Message):
    __slots__ = ("top_genres", "groups", "computed_at")
    TOP_GENRES_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    COMPUTED_AT_FIELD_NUMBER: _ClassVar[int]
    top_genres: _containers.RepeatedScalarFieldContainer[str]
    groups: _containers.RepeatedCompositeFieldContainer[TasteGroup]
    computed_at: _timestamp_pb2.Timestamp
    def __init__(self, top_genres: _Optional[_Iterable[str]] = ..., groups: _Optional[_Iterable[_Union[TasteGroup, _Mapping]]] = ..., computed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ImportListeningHistoryRequest(_message.Message):
    __slots__ = ("format", "payload")
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    format: str
    payload: bytes
    def __init__(self, format: _Optional[str] = ..., payload: _Optional[bytes] = ...) -> None: ...

class ImportListeningHistoryResponse(_message.Message):
    __slots__ = ("imported_count", "unmatched_count")
    IMPORTED_COUNT_FIELD_NUMBER: _ClassVar[int]
    UNMATCHED_COUNT_FIELD_NUMBER: _ClassVar[int]
    imported_count: int
    unmatched_count: int
    def __init__(self, imported_count: _Optional[int] = ..., unmatched_count: _Optional[int] = ...) -> None: ...

class MusicCatalog(_message.Message):
    __slots__ = ("id", "plugin_id", "plugin_name", "catalog_id", "name", "description")
    ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    CATALOG_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    id: str
    plugin_id: str
    plugin_name: str
    catalog_id: str
    name: str
    description: str
    def __init__(self, id: _Optional[str] = ..., plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., catalog_id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ...) -> None: ...

class OnlineMusicTrack(_message.Message):
    __slots__ = ("plugin_id", "plugin_name", "external_id_key", "external_id", "title", "artist", "album", "cover_url", "year", "duration_ms", "kind", "artist_id", "album_id", "liked", "local_item_id", "quality_hint", "unavailable", "mv_id", "is_video", "local_mv_item_id")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_KEY_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    COVER_URL_FIELD_NUMBER: _ClassVar[int]
    YEAR_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ARTIST_ID_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    LIKED_FIELD_NUMBER: _ClassVar[int]
    LOCAL_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    QUALITY_HINT_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    MV_ID_FIELD_NUMBER: _ClassVar[int]
    IS_VIDEO_FIELD_NUMBER: _ClassVar[int]
    LOCAL_MV_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    plugin_name: str
    external_id_key: str
    external_id: str
    title: str
    artist: str
    album: str
    cover_url: str
    year: int
    duration_ms: int
    kind: str
    artist_id: str
    album_id: str
    liked: bool
    local_item_id: str
    quality_hint: str
    unavailable: bool
    mv_id: str
    is_video: bool
    local_mv_item_id: str
    def __init__(self, plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., external_id_key: _Optional[str] = ..., external_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., album: _Optional[str] = ..., cover_url: _Optional[str] = ..., year: _Optional[int] = ..., duration_ms: _Optional[int] = ..., kind: _Optional[str] = ..., artist_id: _Optional[str] = ..., album_id: _Optional[str] = ..., liked: _Optional[bool] = ..., local_item_id: _Optional[str] = ..., quality_hint: _Optional[str] = ..., unavailable: _Optional[bool] = ..., mv_id: _Optional[str] = ..., is_video: _Optional[bool] = ..., local_mv_item_id: _Optional[str] = ...) -> None: ...

class ListMusicCatalogsRequest(_message.Message):
    __slots__ = ("language",)
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    language: str
    def __init__(self, language: _Optional[str] = ...) -> None: ...

class ListMusicCatalogsResponse(_message.Message):
    __slots__ = ("available", "catalogs")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    CATALOGS_FIELD_NUMBER: _ClassVar[int]
    available: bool
    catalogs: _containers.RepeatedCompositeFieldContainer[MusicCatalog]
    def __init__(self, available: _Optional[bool] = ..., catalogs: _Optional[_Iterable[_Union[MusicCatalog, _Mapping]]] = ...) -> None: ...

class BrowseMusicCatalogRequest(_message.Message):
    __slots__ = ("plugin_id", "catalog_id", "language", "page")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    CATALOG_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    catalog_id: str
    language: str
    page: int
    def __init__(self, plugin_id: _Optional[str] = ..., catalog_id: _Optional[str] = ..., language: _Optional[str] = ..., page: _Optional[int] = ...) -> None: ...

class BrowseMusicCatalogResponse(_message.Message):
    __slots__ = ("catalog", "tracks", "page", "total_pages")
    CATALOG_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    TOTAL_PAGES_FIELD_NUMBER: _ClassVar[int]
    catalog: MusicCatalog
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    page: int
    total_pages: int
    def __init__(self, catalog: _Optional[_Union[MusicCatalog, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ..., page: _Optional[int] = ..., total_pages: _Optional[int] = ...) -> None: ...

class SearchOnlineMusicRequest(_message.Message):
    __slots__ = ("query", "plugin_id", "language")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    query: str
    plugin_id: str
    language: str
    def __init__(self, query: _Optional[str] = ..., plugin_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class SearchOnlineMusicResponse(_message.Message):
    __slots__ = ("tracks",)
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    def __init__(self, tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ...) -> None: ...

class ResolveOnlineTrackRequest(_message.Message):
    __slots__ = ("plugin_id", "external_id_key", "external_id", "title", "artist", "quality", "source_priority", "disable_rescue", "duration_ms")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_KEY_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    QUALITY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_PRIORITY_FIELD_NUMBER: _ClassVar[int]
    DISABLE_RESCUE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    external_id_key: str
    external_id: str
    title: str
    artist: str
    quality: str
    source_priority: str
    disable_rescue: bool
    duration_ms: int
    def __init__(self, plugin_id: _Optional[str] = ..., external_id_key: _Optional[str] = ..., external_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., quality: _Optional[str] = ..., source_priority: _Optional[str] = ..., disable_rescue: _Optional[bool] = ..., duration_ms: _Optional[int] = ...) -> None: ...

class ResolveOnlineTrackResponse(_message.Message):
    __slots__ = ("stream_path", "source_name", "lyrics", "quality", "bitrate_kbps", "local_item_id", "rescued_by_plugin_id", "rescued_by_plugin_name")
    STREAM_PATH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_NAME_FIELD_NUMBER: _ClassVar[int]
    LYRICS_FIELD_NUMBER: _ClassVar[int]
    QUALITY_FIELD_NUMBER: _ClassVar[int]
    BITRATE_KBPS_FIELD_NUMBER: _ClassVar[int]
    LOCAL_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    RESCUED_BY_PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    RESCUED_BY_PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    stream_path: str
    source_name: str
    lyrics: _item_pb2.GetLyricsResponse
    quality: str
    bitrate_kbps: int
    local_item_id: str
    rescued_by_plugin_id: str
    rescued_by_plugin_name: str
    def __init__(self, stream_path: _Optional[str] = ..., source_name: _Optional[str] = ..., lyrics: _Optional[_Union[_item_pb2.GetLyricsResponse, _Mapping]] = ..., quality: _Optional[str] = ..., bitrate_kbps: _Optional[int] = ..., local_item_id: _Optional[str] = ..., rescued_by_plugin_id: _Optional[str] = ..., rescued_by_plugin_name: _Optional[str] = ...) -> None: ...

class OnlineMusicPlatform(_message.Message):
    __slots__ = ("plugin_id", "name", "signed_in", "supports_comments", "supports_favorites", "supports_user_library", "supports_browse", "supports_like_track", "supports_save_album", "supports_follow_artist", "supports_save_playlist", "supports_manage_playlists", "supports_post_comment", "supports_like_comment", "search_kinds", "supports_daily_picks", "supports_stations", "supports_album", "supports_artist", "supports_playlist", "supports_music_video")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SIGNED_IN_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_COMMENTS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_FAVORITES_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_USER_LIBRARY_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_BROWSE_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_LIKE_TRACK_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_SAVE_ALBUM_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_FOLLOW_ARTIST_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_SAVE_PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_MANAGE_PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_POST_COMMENT_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_LIKE_COMMENT_FIELD_NUMBER: _ClassVar[int]
    SEARCH_KINDS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_DAILY_PICKS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_STATIONS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_ALBUM_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_ARTIST_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_MUSIC_VIDEO_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    name: str
    signed_in: bool
    supports_comments: bool
    supports_favorites: bool
    supports_user_library: bool
    supports_browse: bool
    supports_like_track: bool
    supports_save_album: bool
    supports_follow_artist: bool
    supports_save_playlist: bool
    supports_manage_playlists: bool
    supports_post_comment: bool
    supports_like_comment: bool
    search_kinds: _containers.RepeatedScalarFieldContainer[str]
    supports_daily_picks: bool
    supports_stations: bool
    supports_album: bool
    supports_artist: bool
    supports_playlist: bool
    supports_music_video: bool
    def __init__(self, plugin_id: _Optional[str] = ..., name: _Optional[str] = ..., signed_in: _Optional[bool] = ..., supports_comments: _Optional[bool] = ..., supports_favorites: _Optional[bool] = ..., supports_user_library: _Optional[bool] = ..., supports_browse: _Optional[bool] = ..., supports_like_track: _Optional[bool] = ..., supports_save_album: _Optional[bool] = ..., supports_follow_artist: _Optional[bool] = ..., supports_save_playlist: _Optional[bool] = ..., supports_manage_playlists: _Optional[bool] = ..., supports_post_comment: _Optional[bool] = ..., supports_like_comment: _Optional[bool] = ..., search_kinds: _Optional[_Iterable[str]] = ..., supports_daily_picks: _Optional[bool] = ..., supports_stations: _Optional[bool] = ..., supports_album: _Optional[bool] = ..., supports_artist: _Optional[bool] = ..., supports_playlist: _Optional[bool] = ..., supports_music_video: _Optional[bool] = ...) -> None: ...

class OnlineMusicVideo(_message.Message):
    __slots__ = ("plugin_id", "plugin_name", "mv_id", "title", "artist", "artist_id", "cover_url", "duration_ms", "resolution_label", "video_kind", "local_item_id", "track_id", "year", "play_count")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    MV_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    ARTIST_ID_FIELD_NUMBER: _ClassVar[int]
    COVER_URL_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    RESOLUTION_LABEL_FIELD_NUMBER: _ClassVar[int]
    VIDEO_KIND_FIELD_NUMBER: _ClassVar[int]
    LOCAL_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    YEAR_FIELD_NUMBER: _ClassVar[int]
    PLAY_COUNT_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    plugin_name: str
    mv_id: str
    title: str
    artist: str
    artist_id: str
    cover_url: str
    duration_ms: int
    resolution_label: str
    video_kind: str
    local_item_id: str
    track_id: str
    year: int
    play_count: int
    def __init__(self, plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., mv_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., artist_id: _Optional[str] = ..., cover_url: _Optional[str] = ..., duration_ms: _Optional[int] = ..., resolution_label: _Optional[str] = ..., video_kind: _Optional[str] = ..., local_item_id: _Optional[str] = ..., track_id: _Optional[str] = ..., year: _Optional[int] = ..., play_count: _Optional[int] = ...) -> None: ...

class OnlineMusicArtist(_message.Message):
    __slots__ = ("plugin_id", "plugin_name", "id", "name", "image_url", "following", "bio")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    FOLLOWING_FIELD_NUMBER: _ClassVar[int]
    BIO_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    plugin_name: str
    id: str
    name: str
    image_url: str
    following: bool
    bio: str
    def __init__(self, plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., id: _Optional[str] = ..., name: _Optional[str] = ..., image_url: _Optional[str] = ..., following: _Optional[bool] = ..., bio: _Optional[str] = ...) -> None: ...

class OnlineMusicAlbum(_message.Message):
    __slots__ = ("plugin_id", "plugin_name", "id", "name", "image_url", "artist", "artist_id", "released", "saved", "description", "track_count")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    ARTIST_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASED_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    TRACK_COUNT_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    plugin_name: str
    id: str
    name: str
    image_url: str
    artist: str
    artist_id: str
    released: str
    saved: bool
    description: str
    track_count: int
    def __init__(self, plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., id: _Optional[str] = ..., name: _Optional[str] = ..., image_url: _Optional[str] = ..., artist: _Optional[str] = ..., artist_id: _Optional[str] = ..., released: _Optional[str] = ..., saved: _Optional[bool] = ..., description: _Optional[str] = ..., track_count: _Optional[int] = ...) -> None: ...

class OnlineMusicPlaylist(_message.Message):
    __slots__ = ("plugin_id", "plugin_name", "id", "name", "image_url", "description", "owner", "track_count", "play_count", "mine", "saved", "fixed")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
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
    plugin_id: str
    plugin_name: str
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
    def __init__(self, plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., id: _Optional[str] = ..., name: _Optional[str] = ..., image_url: _Optional[str] = ..., description: _Optional[str] = ..., owner: _Optional[str] = ..., track_count: _Optional[int] = ..., play_count: _Optional[int] = ..., mine: _Optional[bool] = ..., saved: _Optional[bool] = ..., fixed: _Optional[bool] = ...) -> None: ...

class OnlineMusicStation(_message.Message):
    __slots__ = ("plugin_id", "plugin_name", "id", "name", "description", "image_url")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    plugin_name: str
    id: str
    name: str
    description: str
    image_url: str
    def __init__(self, plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., image_url: _Optional[str] = ...) -> None: ...

class OnlineMusicLink(_message.Message):
    __slots__ = ("plugin_id", "title", "subtitle", "image_url", "page")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    title: str
    subtitle: str
    image_url: str
    page: str
    def __init__(self, plugin_id: _Optional[str] = ..., title: _Optional[str] = ..., subtitle: _Optional[str] = ..., image_url: _Optional[str] = ..., page: _Optional[str] = ...) -> None: ...

class OnlineMusicSection(_message.Message):
    __slots__ = ("id", "plugin_id", "plugin_name", "title", "subtitle", "kind", "tracks", "albums", "artists", "playlists", "stations", "more_page", "links", "empty_message", "videos")
    ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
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
    plugin_id: str
    plugin_name: str
    title: str
    subtitle: str
    kind: str
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    albums: _containers.RepeatedCompositeFieldContainer[OnlineMusicAlbum]
    artists: _containers.RepeatedCompositeFieldContainer[OnlineMusicArtist]
    playlists: _containers.RepeatedCompositeFieldContainer[OnlineMusicPlaylist]
    stations: _containers.RepeatedCompositeFieldContainer[OnlineMusicStation]
    more_page: str
    links: _containers.RepeatedCompositeFieldContainer[OnlineMusicLink]
    empty_message: str
    videos: _containers.RepeatedCompositeFieldContainer[OnlineMusicVideo]
    def __init__(self, id: _Optional[str] = ..., plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., title: _Optional[str] = ..., subtitle: _Optional[str] = ..., kind: _Optional[str] = ..., tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ..., albums: _Optional[_Iterable[_Union[OnlineMusicAlbum, _Mapping]]] = ..., artists: _Optional[_Iterable[_Union[OnlineMusicArtist, _Mapping]]] = ..., playlists: _Optional[_Iterable[_Union[OnlineMusicPlaylist, _Mapping]]] = ..., stations: _Optional[_Iterable[_Union[OnlineMusicStation, _Mapping]]] = ..., more_page: _Optional[str] = ..., links: _Optional[_Iterable[_Union[OnlineMusicLink, _Mapping]]] = ..., empty_message: _Optional[str] = ..., videos: _Optional[_Iterable[_Union[OnlineMusicVideo, _Mapping]]] = ...) -> None: ...

class OnlineTrackComment(_message.Message):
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

class GetOnlineMusicHomeRequest(_message.Message):
    __slots__ = ("plugin_id", "language")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    language: str
    def __init__(self, plugin_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetOnlineMusicHomeResponse(_message.Message):
    __slots__ = ("available", "platforms", "sections")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    PLATFORMS_FIELD_NUMBER: _ClassVar[int]
    SECTIONS_FIELD_NUMBER: _ClassVar[int]
    available: bool
    platforms: _containers.RepeatedCompositeFieldContainer[OnlineMusicPlatform]
    sections: _containers.RepeatedCompositeFieldContainer[OnlineMusicSection]
    def __init__(self, available: _Optional[bool] = ..., platforms: _Optional[_Iterable[_Union[OnlineMusicPlatform, _Mapping]]] = ..., sections: _Optional[_Iterable[_Union[OnlineMusicSection, _Mapping]]] = ...) -> None: ...

class SearchOnlineMusicRichRequest(_message.Message):
    __slots__ = ("query", "kind", "plugin_id", "offset", "limit", "language")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    query: str
    kind: str
    plugin_id: str
    offset: int
    limit: int
    language: str
    def __init__(self, query: _Optional[str] = ..., kind: _Optional[str] = ..., plugin_id: _Optional[str] = ..., offset: _Optional[int] = ..., limit: _Optional[int] = ..., language: _Optional[str] = ...) -> None: ...

class SearchOnlineMusicRichResponse(_message.Message):
    __slots__ = ("tracks", "albums", "artists", "playlists", "suggestions", "has_more", "videos")
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    ALBUMS_FIELD_NUMBER: _ClassVar[int]
    ARTISTS_FIELD_NUMBER: _ClassVar[int]
    PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    SUGGESTIONS_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    VIDEOS_FIELD_NUMBER: _ClassVar[int]
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    albums: _containers.RepeatedCompositeFieldContainer[OnlineMusicAlbum]
    artists: _containers.RepeatedCompositeFieldContainer[OnlineMusicArtist]
    playlists: _containers.RepeatedCompositeFieldContainer[OnlineMusicPlaylist]
    suggestions: _containers.RepeatedScalarFieldContainer[str]
    has_more: bool
    videos: _containers.RepeatedCompositeFieldContainer[OnlineMusicVideo]
    def __init__(self, tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ..., albums: _Optional[_Iterable[_Union[OnlineMusicAlbum, _Mapping]]] = ..., artists: _Optional[_Iterable[_Union[OnlineMusicArtist, _Mapping]]] = ..., playlists: _Optional[_Iterable[_Union[OnlineMusicPlaylist, _Mapping]]] = ..., suggestions: _Optional[_Iterable[str]] = ..., has_more: _Optional[bool] = ..., videos: _Optional[_Iterable[_Union[OnlineMusicVideo, _Mapping]]] = ...) -> None: ...

class GetOnlineAlbumRequest(_message.Message):
    __slots__ = ("plugin_id", "album_id", "language")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    album_id: str
    language: str
    def __init__(self, plugin_id: _Optional[str] = ..., album_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetOnlineAlbumResponse(_message.Message):
    __slots__ = ("album", "tracks")
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    album: OnlineMusicAlbum
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    def __init__(self, album: _Optional[_Union[OnlineMusicAlbum, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ...) -> None: ...

class GetOnlineArtistRequest(_message.Message):
    __slots__ = ("plugin_id", "artist_id", "language")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIST_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    artist_id: str
    language: str
    def __init__(self, plugin_id: _Optional[str] = ..., artist_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetOnlineArtistResponse(_message.Message):
    __slots__ = ("artist", "tracks", "albums", "videos")
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    ALBUMS_FIELD_NUMBER: _ClassVar[int]
    VIDEOS_FIELD_NUMBER: _ClassVar[int]
    artist: OnlineMusicArtist
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    albums: _containers.RepeatedCompositeFieldContainer[OnlineMusicAlbum]
    videos: _containers.RepeatedCompositeFieldContainer[OnlineMusicVideo]
    def __init__(self, artist: _Optional[_Union[OnlineMusicArtist, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ..., albums: _Optional[_Iterable[_Union[OnlineMusicAlbum, _Mapping]]] = ..., videos: _Optional[_Iterable[_Union[OnlineMusicVideo, _Mapping]]] = ...) -> None: ...

class GetOnlinePlaylistRequest(_message.Message):
    __slots__ = ("plugin_id", "playlist_id", "language")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAYLIST_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    playlist_id: str
    language: str
    def __init__(self, plugin_id: _Optional[str] = ..., playlist_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetOnlinePlaylistResponse(_message.Message):
    __slots__ = ("playlist", "tracks")
    PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    playlist: OnlineMusicPlaylist
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    def __init__(self, playlist: _Optional[_Union[OnlineMusicPlaylist, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ...) -> None: ...

class GetOnlineUserLibraryRequest(_message.Message):
    __slots__ = ("plugin_id", "language")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    language: str
    def __init__(self, plugin_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetOnlineUserLibraryResponse(_message.Message):
    __slots__ = ("liked_tracks", "my_playlists", "saved_playlists", "saved_albums", "recent_tracks")
    LIKED_TRACKS_FIELD_NUMBER: _ClassVar[int]
    MY_PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    SAVED_PLAYLISTS_FIELD_NUMBER: _ClassVar[int]
    SAVED_ALBUMS_FIELD_NUMBER: _ClassVar[int]
    RECENT_TRACKS_FIELD_NUMBER: _ClassVar[int]
    liked_tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    my_playlists: _containers.RepeatedCompositeFieldContainer[OnlineMusicPlaylist]
    saved_playlists: _containers.RepeatedCompositeFieldContainer[OnlineMusicPlaylist]
    saved_albums: _containers.RepeatedCompositeFieldContainer[OnlineMusicAlbum]
    recent_tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    def __init__(self, liked_tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ..., my_playlists: _Optional[_Iterable[_Union[OnlineMusicPlaylist, _Mapping]]] = ..., saved_playlists: _Optional[_Iterable[_Union[OnlineMusicPlaylist, _Mapping]]] = ..., saved_albums: _Optional[_Iterable[_Union[OnlineMusicAlbum, _Mapping]]] = ..., recent_tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ...) -> None: ...

class GetOnlineStationTracksRequest(_message.Message):
    __slots__ = ("plugin_id", "station_id", "language")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    STATION_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    station_id: str
    language: str
    def __init__(self, plugin_id: _Optional[str] = ..., station_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetOnlineStationTracksResponse(_message.Message):
    __slots__ = ("station", "tracks")
    STATION_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    station: OnlineMusicStation
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    def __init__(self, station: _Optional[_Union[OnlineMusicStation, _Mapping]] = ..., tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ...) -> None: ...

class GetOnlineTrackCommentsRequest(_message.Message):
    __slots__ = ("plugin_id", "track_id", "offset", "limit", "section", "cursor", "title", "artist")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    SECTION_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    track_id: str
    offset: int
    limit: int
    section: str
    cursor: str
    title: str
    artist: str
    def __init__(self, plugin_id: _Optional[str] = ..., track_id: _Optional[str] = ..., offset: _Optional[int] = ..., limit: _Optional[int] = ..., section: _Optional[str] = ..., cursor: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ...) -> None: ...

class GetOnlineTrackCommentsResponse(_message.Message):
    __slots__ = ("comments", "total", "has_more", "recent_hot_comments", "has_more_recent_hot", "hot_comments", "has_more_hot", "next_cursor", "next_hot_cursor", "next_recent_hot_cursor", "resolved_plugin_id", "resolved_track_id")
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
    RESOLVED_PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    comments: _containers.RepeatedCompositeFieldContainer[OnlineTrackComment]
    total: int
    has_more: bool
    recent_hot_comments: _containers.RepeatedCompositeFieldContainer[OnlineTrackComment]
    has_more_recent_hot: bool
    hot_comments: _containers.RepeatedCompositeFieldContainer[OnlineTrackComment]
    has_more_hot: bool
    next_cursor: str
    next_hot_cursor: str
    next_recent_hot_cursor: str
    resolved_plugin_id: str
    resolved_track_id: str
    def __init__(self, comments: _Optional[_Iterable[_Union[OnlineTrackComment, _Mapping]]] = ..., total: _Optional[int] = ..., has_more: _Optional[bool] = ..., recent_hot_comments: _Optional[_Iterable[_Union[OnlineTrackComment, _Mapping]]] = ..., has_more_recent_hot: _Optional[bool] = ..., hot_comments: _Optional[_Iterable[_Union[OnlineTrackComment, _Mapping]]] = ..., has_more_hot: _Optional[bool] = ..., next_cursor: _Optional[str] = ..., next_hot_cursor: _Optional[str] = ..., next_recent_hot_cursor: _Optional[str] = ..., resolved_plugin_id: _Optional[str] = ..., resolved_track_id: _Optional[str] = ...) -> None: ...

class SetOnlineFavoriteRequest(_message.Message):
    __slots__ = ("plugin_id", "kind", "id", "favorite")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    kind: str
    id: str
    favorite: bool
    def __init__(self, plugin_id: _Optional[str] = ..., kind: _Optional[str] = ..., id: _Optional[str] = ..., favorite: _Optional[bool] = ...) -> None: ...

class SetOnlineFavoriteResponse(_message.Message):
    __slots__ = ("favorite",)
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    favorite: bool
    def __init__(self, favorite: _Optional[bool] = ...) -> None: ...

class GetOnlineMusicBrowseRequest(_message.Message):
    __slots__ = ("plugin_id", "page", "language")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    page: str
    language: str
    def __init__(self, plugin_id: _Optional[str] = ..., page: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class GetOnlineMusicBrowseResponse(_message.Message):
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
    sections: _containers.RepeatedCompositeFieldContainer[OnlineMusicSection]
    def __init__(self, title: _Optional[str] = ..., subtitle: _Optional[str] = ..., image_url: _Optional[str] = ..., description: _Optional[str] = ..., sections: _Optional[_Iterable[_Union[OnlineMusicSection, _Mapping]]] = ...) -> None: ...

class OnlineLikedTrackQuery(_message.Message):
    __slots__ = ("plugin_id", "track_id")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    track_id: str
    def __init__(self, plugin_id: _Optional[str] = ..., track_id: _Optional[str] = ...) -> None: ...

class CheckOnlineLikedRequest(_message.Message):
    __slots__ = ("tracks",)
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineLikedTrackQuery]
    def __init__(self, tracks: _Optional[_Iterable[_Union[OnlineLikedTrackQuery, _Mapping]]] = ...) -> None: ...

class CheckOnlineLikedResponse(_message.Message):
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

class ManageOnlinePlaylistRequest(_message.Message):
    __slots__ = ("plugin_id", "action", "playlist_id", "name", "track_ids")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    PLAYLIST_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TRACK_IDS_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    action: str
    playlist_id: str
    name: str
    track_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, plugin_id: _Optional[str] = ..., action: _Optional[str] = ..., playlist_id: _Optional[str] = ..., name: _Optional[str] = ..., track_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ManageOnlinePlaylistResponse(_message.Message):
    __slots__ = ("playlist",)
    PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    playlist: OnlineMusicPlaylist
    def __init__(self, playlist: _Optional[_Union[OnlineMusicPlaylist, _Mapping]] = ...) -> None: ...

class PostOnlineCommentRequest(_message.Message):
    __slots__ = ("plugin_id", "track_id", "text")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    track_id: str
    text: str
    def __init__(self, plugin_id: _Optional[str] = ..., track_id: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class PostOnlineCommentResponse(_message.Message):
    __slots__ = ("comment",)
    COMMENT_FIELD_NUMBER: _ClassVar[int]
    comment: OnlineTrackComment
    def __init__(self, comment: _Optional[_Union[OnlineTrackComment, _Mapping]] = ...) -> None: ...

class LikeOnlineCommentRequest(_message.Message):
    __slots__ = ("plugin_id", "track_id", "comment_id", "like")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    COMMENT_ID_FIELD_NUMBER: _ClassVar[int]
    LIKE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    track_id: str
    comment_id: str
    like: bool
    def __init__(self, plugin_id: _Optional[str] = ..., track_id: _Optional[str] = ..., comment_id: _Optional[str] = ..., like: _Optional[bool] = ...) -> None: ...

class LikeOnlineCommentResponse(_message.Message):
    __slots__ = ("liked",)
    LIKED_FIELD_NUMBER: _ClassVar[int]
    liked: bool
    def __init__(self, liked: _Optional[bool] = ...) -> None: ...

class TrackSourceOption(_message.Message):
    __slots__ = ("kind", "plugin_id", "plugin_name", "external_id_key", "external_id", "local_item_id", "title", "artist", "album", "quality_label", "bitrate_kbps", "lossless", "available", "cover_url", "duration_ms", "artist_id", "album_id", "pinned", "media_type")
    KIND_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_KEY_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    QUALITY_LABEL_FIELD_NUMBER: _ClassVar[int]
    BITRATE_KBPS_FIELD_NUMBER: _ClassVar[int]
    LOSSLESS_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    COVER_URL_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    ARTIST_ID_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    plugin_id: str
    plugin_name: str
    external_id_key: str
    external_id: str
    local_item_id: str
    title: str
    artist: str
    album: str
    quality_label: str
    bitrate_kbps: int
    lossless: bool
    available: bool
    cover_url: str
    duration_ms: int
    artist_id: str
    album_id: str
    pinned: bool
    media_type: str
    def __init__(self, kind: _Optional[str] = ..., plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., external_id_key: _Optional[str] = ..., external_id: _Optional[str] = ..., local_item_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., album: _Optional[str] = ..., quality_label: _Optional[str] = ..., bitrate_kbps: _Optional[int] = ..., lossless: _Optional[bool] = ..., available: _Optional[bool] = ..., cover_url: _Optional[str] = ..., duration_ms: _Optional[int] = ..., artist_id: _Optional[str] = ..., album_id: _Optional[str] = ..., pinned: _Optional[bool] = ..., media_type: _Optional[str] = ...) -> None: ...

class ListTrackSourcesRequest(_message.Message):
    __slots__ = ("item_id", "plugin_id", "external_id", "title", "artist", "album", "duration_ms", "quality", "media_type")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    QUALITY_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    plugin_id: str
    external_id: str
    title: str
    artist: str
    album: str
    duration_ms: int
    quality: str
    media_type: str
    def __init__(self, item_id: _Optional[str] = ..., plugin_id: _Optional[str] = ..., external_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., album: _Optional[str] = ..., duration_ms: _Optional[int] = ..., quality: _Optional[str] = ..., media_type: _Optional[str] = ...) -> None: ...

class ListTrackSourcesResponse(_message.Message):
    __slots__ = ("sources",)
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    sources: _containers.RepeatedCompositeFieldContainer[TrackSourceOption]
    def __init__(self, sources: _Optional[_Iterable[_Union[TrackSourceOption, _Mapping]]] = ...) -> None: ...

class ArchiveOnlineMusicRequest(_message.Message):
    __slots__ = ("kind", "tracks", "title", "artist", "library_id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    TRACKS_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    kind: str
    tracks: _containers.RepeatedCompositeFieldContainer[OnlineMusicTrack]
    title: str
    artist: str
    library_id: str
    def __init__(self, kind: _Optional[str] = ..., tracks: _Optional[_Iterable[_Union[OnlineMusicTrack, _Mapping]]] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., library_id: _Optional[str] = ...) -> None: ...

class ArchiveOnlineMusicResponse(_message.Message):
    __slots__ = ("queued_count", "already_local_count", "status_message", "request_ids")
    QUEUED_COUNT_FIELD_NUMBER: _ClassVar[int]
    ALREADY_LOCAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    STATUS_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    REQUEST_IDS_FIELD_NUMBER: _ClassVar[int]
    queued_count: int
    already_local_count: int
    status_message: str
    request_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, queued_count: _Optional[int] = ..., already_local_count: _Optional[int] = ..., status_message: _Optional[str] = ..., request_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class MixedPlaylistEntry(_message.Message):
    __slots__ = ("id", "position", "is_local", "item", "online_track", "added_at", "media_type", "mv_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    IS_LOCAL_FIELD_NUMBER: _ClassVar[int]
    ITEM_FIELD_NUMBER: _ClassVar[int]
    ONLINE_TRACK_FIELD_NUMBER: _ClassVar[int]
    ADDED_AT_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    MV_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    position: int
    is_local: bool
    item: _item_pb2.Item
    online_track: OnlineMusicTrack
    added_at: _timestamp_pb2.Timestamp
    media_type: str
    mv_id: str
    def __init__(self, id: _Optional[str] = ..., position: _Optional[int] = ..., is_local: _Optional[bool] = ..., item: _Optional[_Union[_item_pb2.Item, _Mapping]] = ..., online_track: _Optional[_Union[OnlineMusicTrack, _Mapping]] = ..., added_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., media_type: _Optional[str] = ..., mv_id: _Optional[str] = ...) -> None: ...

class MixedPlaylistEntryInput(_message.Message):
    __slots__ = ("item_id", "online_track", "media_type", "mv_id")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ONLINE_TRACK_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    MV_ID_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    online_track: OnlineMusicTrack
    media_type: str
    mv_id: str
    def __init__(self, item_id: _Optional[str] = ..., online_track: _Optional[_Union[OnlineMusicTrack, _Mapping]] = ..., media_type: _Optional[str] = ..., mv_id: _Optional[str] = ...) -> None: ...

class ListMixedPlaylistEntriesRequest(_message.Message):
    __slots__ = ("playlist_id",)
    PLAYLIST_ID_FIELD_NUMBER: _ClassVar[int]
    playlist_id: str
    def __init__(self, playlist_id: _Optional[str] = ...) -> None: ...

class ListMixedPlaylistEntriesResponse(_message.Message):
    __slots__ = ("playlist", "entries")
    PLAYLIST_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    playlist: _item_pb2.Item
    entries: _containers.RepeatedCompositeFieldContainer[MixedPlaylistEntry]
    def __init__(self, playlist: _Optional[_Union[_item_pb2.Item, _Mapping]] = ..., entries: _Optional[_Iterable[_Union[MixedPlaylistEntry, _Mapping]]] = ...) -> None: ...

class AddMixedPlaylistEntriesRequest(_message.Message):
    __slots__ = ("playlist_id", "entries")
    PLAYLIST_ID_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    playlist_id: str
    entries: _containers.RepeatedCompositeFieldContainer[MixedPlaylistEntryInput]
    def __init__(self, playlist_id: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[MixedPlaylistEntryInput, _Mapping]]] = ...) -> None: ...

class AddMixedPlaylistEntriesResponse(_message.Message):
    __slots__ = ("entries",)
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[MixedPlaylistEntry]
    def __init__(self, entries: _Optional[_Iterable[_Union[MixedPlaylistEntry, _Mapping]]] = ...) -> None: ...

class RemoveMixedPlaylistEntriesRequest(_message.Message):
    __slots__ = ("playlist_id", "entry_ids")
    PLAYLIST_ID_FIELD_NUMBER: _ClassVar[int]
    ENTRY_IDS_FIELD_NUMBER: _ClassVar[int]
    playlist_id: str
    entry_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, playlist_id: _Optional[str] = ..., entry_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class RemoveMixedPlaylistEntriesResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PrefetchLocalTrackRequest(_message.Message):
    __slots__ = ("item_id",)
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    def __init__(self, item_id: _Optional[str] = ...) -> None: ...

class PrefetchLocalTrackResponse(_message.Message):
    __slots__ = ("warmed",)
    WARMED_FIELD_NUMBER: _ClassVar[int]
    warmed: bool
    def __init__(self, warmed: _Optional[bool] = ...) -> None: ...

class MusicPreferences(_message.Message):
    __slots__ = ("source_priority", "cross_platform_rescue", "auto_archive_liked", "archive_library_id")
    SOURCE_PRIORITY_FIELD_NUMBER: _ClassVar[int]
    CROSS_PLATFORM_RESCUE_FIELD_NUMBER: _ClassVar[int]
    AUTO_ARCHIVE_LIKED_FIELD_NUMBER: _ClassVar[int]
    ARCHIVE_LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    source_priority: str
    cross_platform_rescue: bool
    auto_archive_liked: bool
    archive_library_id: str
    def __init__(self, source_priority: _Optional[str] = ..., cross_platform_rescue: _Optional[bool] = ..., auto_archive_liked: _Optional[bool] = ..., archive_library_id: _Optional[str] = ...) -> None: ...

class GetMusicPreferencesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetMusicPreferencesResponse(_message.Message):
    __slots__ = ("preferences",)
    PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    preferences: MusicPreferences
    def __init__(self, preferences: _Optional[_Union[MusicPreferences, _Mapping]] = ...) -> None: ...

class UpdateMusicPreferencesRequest(_message.Message):
    __slots__ = ("preferences",)
    PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    preferences: MusicPreferences
    def __init__(self, preferences: _Optional[_Union[MusicPreferences, _Mapping]] = ...) -> None: ...

class UpdateMusicPreferencesResponse(_message.Message):
    __slots__ = ("preferences",)
    PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    preferences: MusicPreferences
    def __init__(self, preferences: _Optional[_Union[MusicPreferences, _Mapping]] = ...) -> None: ...

class MixedPlayQueue(_message.Message):
    __slots__ = ("id", "device_id", "entries", "current_index", "position", "shuffle", "repeat_mode", "updated_at", "playback_mode")
    ID_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    CURRENT_INDEX_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    SHUFFLE_FIELD_NUMBER: _ClassVar[int]
    REPEAT_MODE_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    PLAYBACK_MODE_FIELD_NUMBER: _ClassVar[int]
    id: str
    device_id: str
    entries: _containers.RepeatedCompositeFieldContainer[MixedPlaylistEntry]
    current_index: int
    position: _duration_pb2.Duration
    shuffle: bool
    repeat_mode: str
    updated_at: _timestamp_pb2.Timestamp
    playback_mode: str
    def __init__(self, id: _Optional[str] = ..., device_id: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[MixedPlaylistEntry, _Mapping]]] = ..., current_index: _Optional[int] = ..., position: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., shuffle: _Optional[bool] = ..., repeat_mode: _Optional[str] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., playback_mode: _Optional[str] = ...) -> None: ...

class GetMixedPlayQueueRequest(_message.Message):
    __slots__ = ("device_id",)
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    def __init__(self, device_id: _Optional[str] = ...) -> None: ...

class GetMixedPlayQueueResponse(_message.Message):
    __slots__ = ("queue",)
    QUEUE_FIELD_NUMBER: _ClassVar[int]
    queue: MixedPlayQueue
    def __init__(self, queue: _Optional[_Union[MixedPlayQueue, _Mapping]] = ...) -> None: ...

class SaveMixedPlayQueueRequest(_message.Message):
    __slots__ = ("device_id", "entries", "current_index", "position", "shuffle", "repeat_mode", "playback_mode")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    CURRENT_INDEX_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    SHUFFLE_FIELD_NUMBER: _ClassVar[int]
    REPEAT_MODE_FIELD_NUMBER: _ClassVar[int]
    PLAYBACK_MODE_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    entries: _containers.RepeatedCompositeFieldContainer[MixedPlaylistEntryInput]
    current_index: int
    position: _duration_pb2.Duration
    shuffle: bool
    repeat_mode: str
    playback_mode: str
    def __init__(self, device_id: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[MixedPlaylistEntryInput, _Mapping]]] = ..., current_index: _Optional[int] = ..., position: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., shuffle: _Optional[bool] = ..., repeat_mode: _Optional[str] = ..., playback_mode: _Optional[str] = ...) -> None: ...

class SaveMixedPlayQueueResponse(_message.Message):
    __slots__ = ("queue",)
    QUEUE_FIELD_NUMBER: _ClassVar[int]
    queue: MixedPlayQueue
    def __init__(self, queue: _Optional[_Union[MixedPlayQueue, _Mapping]] = ...) -> None: ...

class ArchiveJobStatus(_message.Message):
    __slots__ = ("job_id", "item_id", "title", "artist", "album", "plugin_id", "state", "last_error", "attempts", "max_attempts", "created_at", "finished_at")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    LAST_ERROR_FIELD_NUMBER: _ClassVar[int]
    ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    MAX_ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    item_id: str
    title: str
    artist: str
    album: str
    plugin_id: str
    state: str
    last_error: str
    attempts: int
    max_attempts: int
    created_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    def __init__(self, job_id: _Optional[str] = ..., item_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., album: _Optional[str] = ..., plugin_id: _Optional[str] = ..., state: _Optional[str] = ..., last_error: _Optional[str] = ..., attempts: _Optional[int] = ..., max_attempts: _Optional[int] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListArchiveJobsRequest(_message.Message):
    __slots__ = ("limit",)
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    limit: int
    def __init__(self, limit: _Optional[int] = ...) -> None: ...

class ListArchiveJobsResponse(_message.Message):
    __slots__ = ("jobs",)
    JOBS_FIELD_NUMBER: _ClassVar[int]
    jobs: _containers.RepeatedCompositeFieldContainer[ArchiveJobStatus]
    def __init__(self, jobs: _Optional[_Iterable[_Union[ArchiveJobStatus, _Mapping]]] = ...) -> None: ...

class RetryArchiveJobRequest(_message.Message):
    __slots__ = ("job_id",)
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    def __init__(self, job_id: _Optional[str] = ...) -> None: ...

class RetryArchiveJobResponse(_message.Message):
    __slots__ = ("job",)
    JOB_FIELD_NUMBER: _ClassVar[int]
    job: ArchiveJobStatus
    def __init__(self, job: _Optional[_Union[ArchiveJobStatus, _Mapping]] = ...) -> None: ...

class TrackSourceMapping(_message.Message):
    __slots__ = ("id", "canonical_key", "item_id", "isrc", "musicbrainz_id", "plugin_id", "external_id_key", "external_id", "title", "artist", "album", "cover_url", "duration_ms", "confidence", "pinned", "updated_at", "media_type")
    ID_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_KEY_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ISRC_FIELD_NUMBER: _ClassVar[int]
    MUSICBRAINZ_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_KEY_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    COVER_URL_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    id: str
    canonical_key: str
    item_id: str
    isrc: str
    musicbrainz_id: str
    plugin_id: str
    external_id_key: str
    external_id: str
    title: str
    artist: str
    album: str
    cover_url: str
    duration_ms: int
    confidence: float
    pinned: bool
    updated_at: _timestamp_pb2.Timestamp
    media_type: str
    def __init__(self, id: _Optional[str] = ..., canonical_key: _Optional[str] = ..., item_id: _Optional[str] = ..., isrc: _Optional[str] = ..., musicbrainz_id: _Optional[str] = ..., plugin_id: _Optional[str] = ..., external_id_key: _Optional[str] = ..., external_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., album: _Optional[str] = ..., cover_url: _Optional[str] = ..., duration_ms: _Optional[int] = ..., confidence: _Optional[float] = ..., pinned: _Optional[bool] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., media_type: _Optional[str] = ...) -> None: ...

class BindTrackSourceRequest(_message.Message):
    __slots__ = ("item_id", "canonical_key", "isrc", "musicbrainz_id", "plugin_id", "external_id_key", "external_id", "title", "artist", "album", "cover_url", "duration_ms", "pinned", "media_type")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_KEY_FIELD_NUMBER: _ClassVar[int]
    ISRC_FIELD_NUMBER: _ClassVar[int]
    MUSICBRAINZ_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_KEY_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    COVER_URL_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    canonical_key: str
    isrc: str
    musicbrainz_id: str
    plugin_id: str
    external_id_key: str
    external_id: str
    title: str
    artist: str
    album: str
    cover_url: str
    duration_ms: int
    pinned: bool
    media_type: str
    def __init__(self, item_id: _Optional[str] = ..., canonical_key: _Optional[str] = ..., isrc: _Optional[str] = ..., musicbrainz_id: _Optional[str] = ..., plugin_id: _Optional[str] = ..., external_id_key: _Optional[str] = ..., external_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., album: _Optional[str] = ..., cover_url: _Optional[str] = ..., duration_ms: _Optional[int] = ..., pinned: _Optional[bool] = ..., media_type: _Optional[str] = ...) -> None: ...

class BindTrackSourceResponse(_message.Message):
    __slots__ = ("mapping",)
    MAPPING_FIELD_NUMBER: _ClassVar[int]
    mapping: TrackSourceMapping
    def __init__(self, mapping: _Optional[_Union[TrackSourceMapping, _Mapping]] = ...) -> None: ...

class ListTrackSourceMappingsRequest(_message.Message):
    __slots__ = ("item_id", "canonical_key", "plugin_id", "external_id", "media_type")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_KEY_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    canonical_key: str
    plugin_id: str
    external_id: str
    media_type: str
    def __init__(self, item_id: _Optional[str] = ..., canonical_key: _Optional[str] = ..., plugin_id: _Optional[str] = ..., external_id: _Optional[str] = ..., media_type: _Optional[str] = ...) -> None: ...

class ListTrackSourceMappingsResponse(_message.Message):
    __slots__ = ("mappings",)
    MAPPINGS_FIELD_NUMBER: _ClassVar[int]
    mappings: _containers.RepeatedCompositeFieldContainer[TrackSourceMapping]
    def __init__(self, mappings: _Optional[_Iterable[_Union[TrackSourceMapping, _Mapping]]] = ...) -> None: ...

class DeleteTrackSourceMappingRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteTrackSourceMappingResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class JamParticipant(_message.Message):
    __slots__ = ("user_id", "user_name", "is_host", "joined_at")
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    USER_NAME_FIELD_NUMBER: _ClassVar[int]
    IS_HOST_FIELD_NUMBER: _ClassVar[int]
    JOINED_AT_FIELD_NUMBER: _ClassVar[int]
    user_id: str
    user_name: str
    is_host: bool
    joined_at: _timestamp_pb2.Timestamp
    def __init__(self, user_id: _Optional[str] = ..., user_name: _Optional[str] = ..., is_host: _Optional[bool] = ..., joined_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class JamQueueEntry(_message.Message):
    __slots__ = ("id", "added_by_user_id", "added_by_name", "item_id", "online_track", "added_at", "item", "media_type", "mv_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    ADDED_BY_USER_ID_FIELD_NUMBER: _ClassVar[int]
    ADDED_BY_NAME_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ONLINE_TRACK_FIELD_NUMBER: _ClassVar[int]
    ADDED_AT_FIELD_NUMBER: _ClassVar[int]
    ITEM_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    MV_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    added_by_user_id: str
    added_by_name: str
    item_id: str
    online_track: OnlineMusicTrack
    added_at: _timestamp_pb2.Timestamp
    item: _item_pb2.Item
    media_type: str
    mv_id: str
    def __init__(self, id: _Optional[str] = ..., added_by_user_id: _Optional[str] = ..., added_by_name: _Optional[str] = ..., item_id: _Optional[str] = ..., online_track: _Optional[_Union[OnlineMusicTrack, _Mapping]] = ..., added_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., item: _Optional[_Union[_item_pb2.Item, _Mapping]] = ..., media_type: _Optional[str] = ..., mv_id: _Optional[str] = ...) -> None: ...

class JamSession(_message.Message):
    __slots__ = ("code", "name", "host_user_id", "host_name", "participants", "queue", "current_index", "playing", "position_ms", "updated_at")
    CODE_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    HOST_USER_ID_FIELD_NUMBER: _ClassVar[int]
    HOST_NAME_FIELD_NUMBER: _ClassVar[int]
    PARTICIPANTS_FIELD_NUMBER: _ClassVar[int]
    QUEUE_FIELD_NUMBER: _ClassVar[int]
    CURRENT_INDEX_FIELD_NUMBER: _ClassVar[int]
    PLAYING_FIELD_NUMBER: _ClassVar[int]
    POSITION_MS_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    code: str
    name: str
    host_user_id: str
    host_name: str
    participants: _containers.RepeatedCompositeFieldContainer[JamParticipant]
    queue: _containers.RepeatedCompositeFieldContainer[JamQueueEntry]
    current_index: int
    playing: bool
    position_ms: int
    updated_at: _timestamp_pb2.Timestamp
    def __init__(self, code: _Optional[str] = ..., name: _Optional[str] = ..., host_user_id: _Optional[str] = ..., host_name: _Optional[str] = ..., participants: _Optional[_Iterable[_Union[JamParticipant, _Mapping]]] = ..., queue: _Optional[_Iterable[_Union[JamQueueEntry, _Mapping]]] = ..., current_index: _Optional[int] = ..., playing: _Optional[bool] = ..., position_ms: _Optional[int] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class CreateJamSessionRequest(_message.Message):
    __slots__ = ("name", "initial_queue")
    NAME_FIELD_NUMBER: _ClassVar[int]
    INITIAL_QUEUE_FIELD_NUMBER: _ClassVar[int]
    name: str
    initial_queue: _containers.RepeatedCompositeFieldContainer[MixedPlaylistEntryInput]
    def __init__(self, name: _Optional[str] = ..., initial_queue: _Optional[_Iterable[_Union[MixedPlaylistEntryInput, _Mapping]]] = ...) -> None: ...

class CreateJamSessionResponse(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: JamSession
    def __init__(self, session: _Optional[_Union[JamSession, _Mapping]] = ...) -> None: ...

class ListJamSessionsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListJamSessionsResponse(_message.Message):
    __slots__ = ("sessions",)
    SESSIONS_FIELD_NUMBER: _ClassVar[int]
    sessions: _containers.RepeatedCompositeFieldContainer[JamSession]
    def __init__(self, sessions: _Optional[_Iterable[_Union[JamSession, _Mapping]]] = ...) -> None: ...

class GetJamSessionRequest(_message.Message):
    __slots__ = ("code",)
    CODE_FIELD_NUMBER: _ClassVar[int]
    code: str
    def __init__(self, code: _Optional[str] = ...) -> None: ...

class GetJamSessionResponse(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: JamSession
    def __init__(self, session: _Optional[_Union[JamSession, _Mapping]] = ...) -> None: ...

class JoinJamSessionRequest(_message.Message):
    __slots__ = ("code",)
    CODE_FIELD_NUMBER: _ClassVar[int]
    code: str
    def __init__(self, code: _Optional[str] = ...) -> None: ...

class JoinJamSessionResponse(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: JamSession
    def __init__(self, session: _Optional[_Union[JamSession, _Mapping]] = ...) -> None: ...

class LeaveJamSessionRequest(_message.Message):
    __slots__ = ("code",)
    CODE_FIELD_NUMBER: _ClassVar[int]
    code: str
    def __init__(self, code: _Optional[str] = ...) -> None: ...

class LeaveJamSessionResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class UpdateJamPlaybackRequest(_message.Message):
    __slots__ = ("code", "current_index", "playing", "position_ms")
    CODE_FIELD_NUMBER: _ClassVar[int]
    CURRENT_INDEX_FIELD_NUMBER: _ClassVar[int]
    PLAYING_FIELD_NUMBER: _ClassVar[int]
    POSITION_MS_FIELD_NUMBER: _ClassVar[int]
    code: str
    current_index: int
    playing: bool
    position_ms: int
    def __init__(self, code: _Optional[str] = ..., current_index: _Optional[int] = ..., playing: _Optional[bool] = ..., position_ms: _Optional[int] = ...) -> None: ...

class UpdateJamPlaybackResponse(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: JamSession
    def __init__(self, session: _Optional[_Union[JamSession, _Mapping]] = ...) -> None: ...

class AddJamQueueTrackRequest(_message.Message):
    __slots__ = ("code", "entry")
    CODE_FIELD_NUMBER: _ClassVar[int]
    ENTRY_FIELD_NUMBER: _ClassVar[int]
    code: str
    entry: MixedPlaylistEntryInput
    def __init__(self, code: _Optional[str] = ..., entry: _Optional[_Union[MixedPlaylistEntryInput, _Mapping]] = ...) -> None: ...

class AddJamQueueTrackResponse(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: JamSession
    def __init__(self, session: _Optional[_Union[JamSession, _Mapping]] = ...) -> None: ...

class RemoveJamQueueTrackRequest(_message.Message):
    __slots__ = ("code", "entry_id")
    CODE_FIELD_NUMBER: _ClassVar[int]
    ENTRY_ID_FIELD_NUMBER: _ClassVar[int]
    code: str
    entry_id: str
    def __init__(self, code: _Optional[str] = ..., entry_id: _Optional[str] = ...) -> None: ...

class RemoveJamQueueTrackResponse(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: JamSession
    def __init__(self, session: _Optional[_Union[JamSession, _Mapping]] = ...) -> None: ...

class OnlineMusicVideoQuality(_message.Message):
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

class ListOnlineMusicVideosRequest(_message.Message):
    __slots__ = ("plugin_id", "artist_id", "track_id", "title", "artist", "browse_kind", "offset", "limit", "language")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIST_ID_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    BROWSE_KIND_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    artist_id: str
    track_id: str
    title: str
    artist: str
    browse_kind: str
    offset: int
    limit: int
    language: str
    def __init__(self, plugin_id: _Optional[str] = ..., artist_id: _Optional[str] = ..., track_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., browse_kind: _Optional[str] = ..., offset: _Optional[int] = ..., limit: _Optional[int] = ..., language: _Optional[str] = ...) -> None: ...

class ListOnlineMusicVideosResponse(_message.Message):
    __slots__ = ("videos", "has_more")
    VIDEOS_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    videos: _containers.RepeatedCompositeFieldContainer[OnlineMusicVideo]
    has_more: bool
    def __init__(self, videos: _Optional[_Iterable[_Union[OnlineMusicVideo, _Mapping]]] = ..., has_more: _Optional[bool] = ...) -> None: ...

class ResolveOnlineMusicVideoRequest(_message.Message):
    __slots__ = ("plugin_id", "mv_id", "track_id", "local_track_id", "title", "artist", "max_height", "prefer_audio_only")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    MV_ID_FIELD_NUMBER: _ClassVar[int]
    TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_TRACK_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ARTIST_FIELD_NUMBER: _ClassVar[int]
    MAX_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    PREFER_AUDIO_ONLY_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    mv_id: str
    track_id: str
    local_track_id: str
    title: str
    artist: str
    max_height: int
    prefer_audio_only: bool
    def __init__(self, plugin_id: _Optional[str] = ..., mv_id: _Optional[str] = ..., track_id: _Optional[str] = ..., local_track_id: _Optional[str] = ..., title: _Optional[str] = ..., artist: _Optional[str] = ..., max_height: _Optional[int] = ..., prefer_audio_only: _Optional[bool] = ...) -> None: ...

class ResolveOnlineMusicVideoResponse(_message.Message):
    __slots__ = ("local_item_id", "stream_path", "stream_kind", "content_type", "height", "resolution_label", "duration_ms", "source_name", "qualities", "audio_stream_path")
    LOCAL_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    STREAM_PATH_FIELD_NUMBER: _ClassVar[int]
    STREAM_KIND_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    RESOLUTION_LABEL_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_NAME_FIELD_NUMBER: _ClassVar[int]
    QUALITIES_FIELD_NUMBER: _ClassVar[int]
    AUDIO_STREAM_PATH_FIELD_NUMBER: _ClassVar[int]
    local_item_id: str
    stream_path: str
    stream_kind: str
    content_type: str
    height: int
    resolution_label: str
    duration_ms: int
    source_name: str
    qualities: _containers.RepeatedCompositeFieldContainer[OnlineMusicVideoQuality]
    audio_stream_path: str
    def __init__(self, local_item_id: _Optional[str] = ..., stream_path: _Optional[str] = ..., stream_kind: _Optional[str] = ..., content_type: _Optional[str] = ..., height: _Optional[int] = ..., resolution_label: _Optional[str] = ..., duration_ms: _Optional[int] = ..., source_name: _Optional[str] = ..., qualities: _Optional[_Iterable[_Union[OnlineMusicVideoQuality, _Mapping]]] = ..., audio_stream_path: _Optional[str] = ...) -> None: ...

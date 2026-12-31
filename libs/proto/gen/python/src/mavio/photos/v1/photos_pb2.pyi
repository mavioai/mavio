import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PhotoMediaType(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PHOTO_MEDIA_TYPE_UNSPECIFIED: _ClassVar[PhotoMediaType]
    PHOTO_MEDIA_TYPE_IMAGE: _ClassVar[PhotoMediaType]
    PHOTO_MEDIA_TYPE_VIDEO: _ClassVar[PhotoMediaType]

class PhotoVisibility(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PHOTO_VISIBILITY_UNSPECIFIED: _ClassVar[PhotoVisibility]
    PHOTO_VISIBILITY_TIMELINE: _ClassVar[PhotoVisibility]
    PHOTO_VISIBILITY_ARCHIVE: _ClassVar[PhotoVisibility]
    PHOTO_VISIBILITY_HIDDEN: _ClassVar[PhotoVisibility]
    PHOTO_VISIBILITY_LOCKED: _ClassVar[PhotoVisibility]

class PhotoEditAction(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PHOTO_EDIT_ACTION_UNSPECIFIED: _ClassVar[PhotoEditAction]
    PHOTO_EDIT_ACTION_CROP: _ClassVar[PhotoEditAction]
    PHOTO_EDIT_ACTION_ROTATE: _ClassVar[PhotoEditAction]
    PHOTO_EDIT_ACTION_MIRROR: _ClassVar[PhotoEditAction]

class PhotoMirrorAxis(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PHOTO_MIRROR_AXIS_UNSPECIFIED: _ClassVar[PhotoMirrorAxis]
    PHOTO_MIRROR_AXIS_HORIZONTAL: _ClassVar[PhotoMirrorAxis]
    PHOTO_MIRROR_AXIS_VERTICAL: _ClassVar[PhotoMirrorAxis]

class PhotoAlbumSort(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PHOTO_ALBUM_SORT_UNSPECIFIED: _ClassVar[PhotoAlbumSort]
    PHOTO_ALBUM_SORT_TAKEN_DESC: _ClassVar[PhotoAlbumSort]
    PHOTO_ALBUM_SORT_TAKEN_ASC: _ClassVar[PhotoAlbumSort]
    PHOTO_ALBUM_SORT_CUSTOM: _ClassVar[PhotoAlbumSort]

class PhotoAlbumRole(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PHOTO_ALBUM_ROLE_UNSPECIFIED: _ClassVar[PhotoAlbumRole]
    PHOTO_ALBUM_ROLE_OWNER: _ClassVar[PhotoAlbumRole]
    PHOTO_ALBUM_ROLE_EDITOR: _ClassVar[PhotoAlbumRole]
    PHOTO_ALBUM_ROLE_VIEWER: _ClassVar[PhotoAlbumRole]

class PhotoActivityKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PHOTO_ACTIVITY_KIND_UNSPECIFIED: _ClassVar[PhotoActivityKind]
    PHOTO_ACTIVITY_KIND_LIKE: _ClassVar[PhotoActivityKind]
    PHOTO_ACTIVITY_KIND_COMMENT: _ClassVar[PhotoActivityKind]

class PhotoMemoryKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PHOTO_MEMORY_KIND_UNSPECIFIED: _ClassVar[PhotoMemoryKind]
    PHOTO_MEMORY_KIND_ON_THIS_DAY: _ClassVar[PhotoMemoryKind]
    PHOTO_MEMORY_KIND_BIRTHDAY: _ClassVar[PhotoMemoryKind]
    PHOTO_MEMORY_KIND_TRIP: _ClassVar[PhotoMemoryKind]
    PHOTO_MEMORY_KIND_YEAR_IN_REVIEW: _ClassVar[PhotoMemoryKind]
    PHOTO_MEMORY_KIND_CUSTOM: _ClassVar[PhotoMemoryKind]

class SharedLinkKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SHARED_LINK_KIND_UNSPECIFIED: _ClassVar[SharedLinkKind]
    SHARED_LINK_KIND_ALBUM: _ClassVar[SharedLinkKind]
    SHARED_LINK_KIND_SELECTION: _ClassVar[SharedLinkKind]
PHOTO_MEDIA_TYPE_UNSPECIFIED: PhotoMediaType
PHOTO_MEDIA_TYPE_IMAGE: PhotoMediaType
PHOTO_MEDIA_TYPE_VIDEO: PhotoMediaType
PHOTO_VISIBILITY_UNSPECIFIED: PhotoVisibility
PHOTO_VISIBILITY_TIMELINE: PhotoVisibility
PHOTO_VISIBILITY_ARCHIVE: PhotoVisibility
PHOTO_VISIBILITY_HIDDEN: PhotoVisibility
PHOTO_VISIBILITY_LOCKED: PhotoVisibility
PHOTO_EDIT_ACTION_UNSPECIFIED: PhotoEditAction
PHOTO_EDIT_ACTION_CROP: PhotoEditAction
PHOTO_EDIT_ACTION_ROTATE: PhotoEditAction
PHOTO_EDIT_ACTION_MIRROR: PhotoEditAction
PHOTO_MIRROR_AXIS_UNSPECIFIED: PhotoMirrorAxis
PHOTO_MIRROR_AXIS_HORIZONTAL: PhotoMirrorAxis
PHOTO_MIRROR_AXIS_VERTICAL: PhotoMirrorAxis
PHOTO_ALBUM_SORT_UNSPECIFIED: PhotoAlbumSort
PHOTO_ALBUM_SORT_TAKEN_DESC: PhotoAlbumSort
PHOTO_ALBUM_SORT_TAKEN_ASC: PhotoAlbumSort
PHOTO_ALBUM_SORT_CUSTOM: PhotoAlbumSort
PHOTO_ALBUM_ROLE_UNSPECIFIED: PhotoAlbumRole
PHOTO_ALBUM_ROLE_OWNER: PhotoAlbumRole
PHOTO_ALBUM_ROLE_EDITOR: PhotoAlbumRole
PHOTO_ALBUM_ROLE_VIEWER: PhotoAlbumRole
PHOTO_ACTIVITY_KIND_UNSPECIFIED: PhotoActivityKind
PHOTO_ACTIVITY_KIND_LIKE: PhotoActivityKind
PHOTO_ACTIVITY_KIND_COMMENT: PhotoActivityKind
PHOTO_MEMORY_KIND_UNSPECIFIED: PhotoMemoryKind
PHOTO_MEMORY_KIND_ON_THIS_DAY: PhotoMemoryKind
PHOTO_MEMORY_KIND_BIRTHDAY: PhotoMemoryKind
PHOTO_MEMORY_KIND_TRIP: PhotoMemoryKind
PHOTO_MEMORY_KIND_YEAR_IN_REVIEW: PhotoMemoryKind
PHOTO_MEMORY_KIND_CUSTOM: PhotoMemoryKind
SHARED_LINK_KIND_UNSPECIFIED: SharedLinkKind
SHARED_LINK_KIND_ALBUM: SharedLinkKind
SHARED_LINK_KIND_SELECTION: SharedLinkKind

class AssetExif(_message.Message):
    __slots__ = ("make", "model", "lens_model", "focal_length", "f_number", "exposure_time", "iso", "orientation", "colorspace", "is_hdr", "projection_type", "latitude", "longitude", "has_coords", "country", "state", "city", "description", "rating", "tags", "time_zone", "fps", "bits_per_sample", "profile_description")
    MAKE_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    LENS_MODEL_FIELD_NUMBER: _ClassVar[int]
    FOCAL_LENGTH_FIELD_NUMBER: _ClassVar[int]
    F_NUMBER_FIELD_NUMBER: _ClassVar[int]
    EXPOSURE_TIME_FIELD_NUMBER: _ClassVar[int]
    ISO_FIELD_NUMBER: _ClassVar[int]
    ORIENTATION_FIELD_NUMBER: _ClassVar[int]
    COLORSPACE_FIELD_NUMBER: _ClassVar[int]
    IS_HDR_FIELD_NUMBER: _ClassVar[int]
    PROJECTION_TYPE_FIELD_NUMBER: _ClassVar[int]
    LATITUDE_FIELD_NUMBER: _ClassVar[int]
    LONGITUDE_FIELD_NUMBER: _ClassVar[int]
    HAS_COORDS_FIELD_NUMBER: _ClassVar[int]
    COUNTRY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CITY_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    RATING_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    FPS_FIELD_NUMBER: _ClassVar[int]
    BITS_PER_SAMPLE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    make: str
    model: str
    lens_model: str
    focal_length: float
    f_number: float
    exposure_time: str
    iso: int
    orientation: int
    colorspace: str
    is_hdr: bool
    projection_type: str
    latitude: float
    longitude: float
    has_coords: bool
    country: str
    state: str
    city: str
    description: str
    rating: int
    tags: _containers.RepeatedScalarFieldContainer[str]
    time_zone: str
    fps: float
    bits_per_sample: int
    profile_description: str
    def __init__(self, make: _Optional[str] = ..., model: _Optional[str] = ..., lens_model: _Optional[str] = ..., focal_length: _Optional[float] = ..., f_number: _Optional[float] = ..., exposure_time: _Optional[str] = ..., iso: _Optional[int] = ..., orientation: _Optional[int] = ..., colorspace: _Optional[str] = ..., is_hdr: _Optional[bool] = ..., projection_type: _Optional[str] = ..., latitude: _Optional[float] = ..., longitude: _Optional[float] = ..., has_coords: _Optional[bool] = ..., country: _Optional[str] = ..., state: _Optional[str] = ..., city: _Optional[str] = ..., description: _Optional[str] = ..., rating: _Optional[int] = ..., tags: _Optional[_Iterable[str]] = ..., time_zone: _Optional[str] = ..., fps: _Optional[float] = ..., bits_per_sample: _Optional[int] = ..., profile_description: _Optional[str] = ...) -> None: ...

class AssetEdit(_message.Message):
    __slots__ = ("sequence", "action", "crop_x", "crop_y", "crop_w", "crop_h", "angle", "axis")
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    CROP_X_FIELD_NUMBER: _ClassVar[int]
    CROP_Y_FIELD_NUMBER: _ClassVar[int]
    CROP_W_FIELD_NUMBER: _ClassVar[int]
    CROP_H_FIELD_NUMBER: _ClassVar[int]
    ANGLE_FIELD_NUMBER: _ClassVar[int]
    AXIS_FIELD_NUMBER: _ClassVar[int]
    sequence: int
    action: PhotoEditAction
    crop_x: int
    crop_y: int
    crop_w: int
    crop_h: int
    angle: int
    axis: PhotoMirrorAxis
    def __init__(self, sequence: _Optional[int] = ..., action: _Optional[_Union[PhotoEditAction, str]] = ..., crop_x: _Optional[int] = ..., crop_y: _Optional[int] = ..., crop_w: _Optional[int] = ..., crop_h: _Optional[int] = ..., angle: _Optional[int] = ..., axis: _Optional[_Union[PhotoMirrorAxis, str]] = ...) -> None: ...

class PhotoFace(_message.Message):
    __slots__ = ("id", "item_id", "person_id", "person_name", "x1", "y1", "x2", "y2", "manual", "hidden", "age_label")
    ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    PERSON_NAME_FIELD_NUMBER: _ClassVar[int]
    X1_FIELD_NUMBER: _ClassVar[int]
    Y1_FIELD_NUMBER: _ClassVar[int]
    X2_FIELD_NUMBER: _ClassVar[int]
    Y2_FIELD_NUMBER: _ClassVar[int]
    MANUAL_FIELD_NUMBER: _ClassVar[int]
    HIDDEN_FIELD_NUMBER: _ClassVar[int]
    AGE_LABEL_FIELD_NUMBER: _ClassVar[int]
    id: str
    item_id: str
    person_id: str
    person_name: str
    x1: float
    y1: float
    x2: float
    y2: float
    manual: bool
    hidden: bool
    age_label: str
    def __init__(self, id: _Optional[str] = ..., item_id: _Optional[str] = ..., person_id: _Optional[str] = ..., person_name: _Optional[str] = ..., x1: _Optional[float] = ..., y1: _Optional[float] = ..., x2: _Optional[float] = ..., y2: _Optional[float] = ..., manual: _Optional[bool] = ..., hidden: _Optional[bool] = ..., age_label: _Optional[str] = ...) -> None: ...

class AssetOcr(_message.Message):
    __slots__ = ("id", "x1", "y1", "x2", "y2", "x3", "y3", "x4", "y4", "text", "score")
    ID_FIELD_NUMBER: _ClassVar[int]
    X1_FIELD_NUMBER: _ClassVar[int]
    Y1_FIELD_NUMBER: _ClassVar[int]
    X2_FIELD_NUMBER: _ClassVar[int]
    Y2_FIELD_NUMBER: _ClassVar[int]
    X3_FIELD_NUMBER: _ClassVar[int]
    Y3_FIELD_NUMBER: _ClassVar[int]
    X4_FIELD_NUMBER: _ClassVar[int]
    Y4_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    id: str
    x1: float
    y1: float
    x2: float
    y2: float
    x3: float
    y3: float
    x4: float
    y4: float
    text: str
    score: float
    def __init__(self, id: _Optional[str] = ..., x1: _Optional[float] = ..., y1: _Optional[float] = ..., x2: _Optional[float] = ..., y2: _Optional[float] = ..., x3: _Optional[float] = ..., y3: _Optional[float] = ..., x4: _Optional[float] = ..., y4: _Optional[float] = ..., text: _Optional[str] = ..., score: _Optional[float] = ...) -> None: ...

class PhotoAsset(_message.Message):
    __slots__ = ("item_id", "library_id", "owner_id", "media_type", "original_file_name", "taken_at", "local_offset_minutes", "local_taken_date", "taken_month", "width", "height", "aspect_ratio", "duration_ms", "file_size", "thumbhash", "palette", "visibility", "favorite", "trashed", "live_photo_video_id", "is_motion_photo", "stack_id", "stack_count", "is_edited", "thumb_url", "preview_url", "fullsize_url", "original_url", "motion_url", "exif", "edits", "faces", "ocr_boxes", "album_ids", "update_seq", "original_width", "original_height", "is_offline", "stream_url", "photo_tags", "original_preview_url")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_FILE_NAME_FIELD_NUMBER: _ClassVar[int]
    TAKEN_AT_FIELD_NUMBER: _ClassVar[int]
    LOCAL_OFFSET_MINUTES_FIELD_NUMBER: _ClassVar[int]
    LOCAL_TAKEN_DATE_FIELD_NUMBER: _ClassVar[int]
    TAKEN_MONTH_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    ASPECT_RATIO_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    FILE_SIZE_FIELD_NUMBER: _ClassVar[int]
    THUMBHASH_FIELD_NUMBER: _ClassVar[int]
    PALETTE_FIELD_NUMBER: _ClassVar[int]
    VISIBILITY_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    TRASHED_FIELD_NUMBER: _ClassVar[int]
    LIVE_PHOTO_VIDEO_ID_FIELD_NUMBER: _ClassVar[int]
    IS_MOTION_PHOTO_FIELD_NUMBER: _ClassVar[int]
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    STACK_COUNT_FIELD_NUMBER: _ClassVar[int]
    IS_EDITED_FIELD_NUMBER: _ClassVar[int]
    THUMB_URL_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_URL_FIELD_NUMBER: _ClassVar[int]
    FULLSIZE_URL_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_URL_FIELD_NUMBER: _ClassVar[int]
    MOTION_URL_FIELD_NUMBER: _ClassVar[int]
    EXIF_FIELD_NUMBER: _ClassVar[int]
    EDITS_FIELD_NUMBER: _ClassVar[int]
    FACES_FIELD_NUMBER: _ClassVar[int]
    OCR_BOXES_FIELD_NUMBER: _ClassVar[int]
    ALBUM_IDS_FIELD_NUMBER: _ClassVar[int]
    UPDATE_SEQ_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_WIDTH_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    IS_OFFLINE_FIELD_NUMBER: _ClassVar[int]
    STREAM_URL_FIELD_NUMBER: _ClassVar[int]
    PHOTO_TAGS_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_PREVIEW_URL_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    library_id: str
    owner_id: str
    media_type: PhotoMediaType
    original_file_name: str
    taken_at: _timestamp_pb2.Timestamp
    local_offset_minutes: int
    local_taken_date: int
    taken_month: int
    width: int
    height: int
    aspect_ratio: float
    duration_ms: int
    file_size: int
    thumbhash: bytes
    palette: _containers.RepeatedScalarFieldContainer[str]
    visibility: PhotoVisibility
    favorite: bool
    trashed: bool
    live_photo_video_id: str
    is_motion_photo: bool
    stack_id: str
    stack_count: int
    is_edited: bool
    thumb_url: str
    preview_url: str
    fullsize_url: str
    original_url: str
    motion_url: str
    exif: AssetExif
    edits: _containers.RepeatedCompositeFieldContainer[AssetEdit]
    faces: _containers.RepeatedCompositeFieldContainer[PhotoFace]
    ocr_boxes: _containers.RepeatedCompositeFieldContainer[AssetOcr]
    album_ids: _containers.RepeatedScalarFieldContainer[str]
    update_seq: int
    original_width: int
    original_height: int
    is_offline: bool
    stream_url: str
    photo_tags: _containers.RepeatedCompositeFieldContainer[PhotoTag]
    original_preview_url: str
    def __init__(self, item_id: _Optional[str] = ..., library_id: _Optional[str] = ..., owner_id: _Optional[str] = ..., media_type: _Optional[_Union[PhotoMediaType, str]] = ..., original_file_name: _Optional[str] = ..., taken_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., local_offset_minutes: _Optional[int] = ..., local_taken_date: _Optional[int] = ..., taken_month: _Optional[int] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., aspect_ratio: _Optional[float] = ..., duration_ms: _Optional[int] = ..., file_size: _Optional[int] = ..., thumbhash: _Optional[bytes] = ..., palette: _Optional[_Iterable[str]] = ..., visibility: _Optional[_Union[PhotoVisibility, str]] = ..., favorite: _Optional[bool] = ..., trashed: _Optional[bool] = ..., live_photo_video_id: _Optional[str] = ..., is_motion_photo: _Optional[bool] = ..., stack_id: _Optional[str] = ..., stack_count: _Optional[int] = ..., is_edited: _Optional[bool] = ..., thumb_url: _Optional[str] = ..., preview_url: _Optional[str] = ..., fullsize_url: _Optional[str] = ..., original_url: _Optional[str] = ..., motion_url: _Optional[str] = ..., exif: _Optional[_Union[AssetExif, _Mapping]] = ..., edits: _Optional[_Iterable[_Union[AssetEdit, _Mapping]]] = ..., faces: _Optional[_Iterable[_Union[PhotoFace, _Mapping]]] = ..., ocr_boxes: _Optional[_Iterable[_Union[AssetOcr, _Mapping]]] = ..., album_ids: _Optional[_Iterable[str]] = ..., update_seq: _Optional[int] = ..., original_width: _Optional[int] = ..., original_height: _Optional[int] = ..., is_offline: _Optional[bool] = ..., stream_url: _Optional[str] = ..., photo_tags: _Optional[_Iterable[_Union[PhotoTag, _Mapping]]] = ..., original_preview_url: _Optional[str] = ...) -> None: ...

class TimeBucketSummary(_message.Message):
    __slots__ = ("month", "count")
    MONTH_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    month: int
    count: int
    def __init__(self, month: _Optional[int] = ..., count: _Optional[int] = ...) -> None: ...

class GetTimeBucketsRequest(_message.Message):
    __slots__ = ("library_ids", "album_id", "person_id", "media_type", "visibility", "favorite_only", "trashed", "with_partners", "with_stacks", "order_asc", "locked_token", "partner_user_id")
    LIBRARY_IDS_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    VISIBILITY_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_ONLY_FIELD_NUMBER: _ClassVar[int]
    TRASHED_FIELD_NUMBER: _ClassVar[int]
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    WITH_STACKS_FIELD_NUMBER: _ClassVar[int]
    ORDER_ASC_FIELD_NUMBER: _ClassVar[int]
    LOCKED_TOKEN_FIELD_NUMBER: _ClassVar[int]
    PARTNER_USER_ID_FIELD_NUMBER: _ClassVar[int]
    library_ids: _containers.RepeatedScalarFieldContainer[str]
    album_id: str
    person_id: str
    media_type: PhotoMediaType
    visibility: PhotoVisibility
    favorite_only: bool
    trashed: bool
    with_partners: bool
    with_stacks: bool
    order_asc: bool
    locked_token: str
    partner_user_id: str
    def __init__(self, library_ids: _Optional[_Iterable[str]] = ..., album_id: _Optional[str] = ..., person_id: _Optional[str] = ..., media_type: _Optional[_Union[PhotoMediaType, str]] = ..., visibility: _Optional[_Union[PhotoVisibility, str]] = ..., favorite_only: _Optional[bool] = ..., trashed: _Optional[bool] = ..., with_partners: _Optional[bool] = ..., with_stacks: _Optional[bool] = ..., order_asc: _Optional[bool] = ..., locked_token: _Optional[str] = ..., partner_user_id: _Optional[str] = ...) -> None: ...

class GetTimeBucketsResponse(_message.Message):
    __slots__ = ("buckets",)
    BUCKETS_FIELD_NUMBER: _ClassVar[int]
    buckets: _containers.RepeatedCompositeFieldContainer[TimeBucketSummary]
    def __init__(self, buckets: _Optional[_Iterable[_Union[TimeBucketSummary, _Mapping]]] = ...) -> None: ...

class GetTimeBucketRequest(_message.Message):
    __slots__ = ("month", "library_ids", "album_id", "person_id", "media_type", "visibility", "favorite_only", "trashed", "with_partners", "with_stacks", "order_asc", "locked_token", "partner_user_id")
    MONTH_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_IDS_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    VISIBILITY_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_ONLY_FIELD_NUMBER: _ClassVar[int]
    TRASHED_FIELD_NUMBER: _ClassVar[int]
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    WITH_STACKS_FIELD_NUMBER: _ClassVar[int]
    ORDER_ASC_FIELD_NUMBER: _ClassVar[int]
    LOCKED_TOKEN_FIELD_NUMBER: _ClassVar[int]
    PARTNER_USER_ID_FIELD_NUMBER: _ClassVar[int]
    month: int
    library_ids: _containers.RepeatedScalarFieldContainer[str]
    album_id: str
    person_id: str
    media_type: PhotoMediaType
    visibility: PhotoVisibility
    favorite_only: bool
    trashed: bool
    with_partners: bool
    with_stacks: bool
    order_asc: bool
    locked_token: str
    partner_user_id: str
    def __init__(self, month: _Optional[int] = ..., library_ids: _Optional[_Iterable[str]] = ..., album_id: _Optional[str] = ..., person_id: _Optional[str] = ..., media_type: _Optional[_Union[PhotoMediaType, str]] = ..., visibility: _Optional[_Union[PhotoVisibility, str]] = ..., favorite_only: _Optional[bool] = ..., trashed: _Optional[bool] = ..., with_partners: _Optional[bool] = ..., with_stacks: _Optional[bool] = ..., order_asc: _Optional[bool] = ..., locked_token: _Optional[str] = ..., partner_user_id: _Optional[str] = ...) -> None: ...

class GetTimeBucketResponse(_message.Message):
    __slots__ = ("month", "item_ids", "owner_ids", "ratios", "thumbhashes", "local_taken_unix", "local_offset_minutes", "flags", "duration_ms", "stack_ids", "stack_counts", "live_photo_video_ids", "cities", "countries", "thumb_urls", "preview_urls")
    MONTH_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    OWNER_IDS_FIELD_NUMBER: _ClassVar[int]
    RATIOS_FIELD_NUMBER: _ClassVar[int]
    THUMBHASHES_FIELD_NUMBER: _ClassVar[int]
    LOCAL_TAKEN_UNIX_FIELD_NUMBER: _ClassVar[int]
    LOCAL_OFFSET_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FLAGS_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    STACK_IDS_FIELD_NUMBER: _ClassVar[int]
    STACK_COUNTS_FIELD_NUMBER: _ClassVar[int]
    LIVE_PHOTO_VIDEO_IDS_FIELD_NUMBER: _ClassVar[int]
    CITIES_FIELD_NUMBER: _ClassVar[int]
    COUNTRIES_FIELD_NUMBER: _ClassVar[int]
    THUMB_URLS_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_URLS_FIELD_NUMBER: _ClassVar[int]
    month: int
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    owner_ids: _containers.RepeatedScalarFieldContainer[str]
    ratios: _containers.RepeatedScalarFieldContainer[float]
    thumbhashes: _containers.RepeatedScalarFieldContainer[bytes]
    local_taken_unix: _containers.RepeatedScalarFieldContainer[int]
    local_offset_minutes: _containers.RepeatedScalarFieldContainer[int]
    flags: _containers.RepeatedScalarFieldContainer[int]
    duration_ms: _containers.RepeatedScalarFieldContainer[int]
    stack_ids: _containers.RepeatedScalarFieldContainer[str]
    stack_counts: _containers.RepeatedScalarFieldContainer[int]
    live_photo_video_ids: _containers.RepeatedScalarFieldContainer[str]
    cities: _containers.RepeatedScalarFieldContainer[str]
    countries: _containers.RepeatedScalarFieldContainer[str]
    thumb_urls: _containers.RepeatedScalarFieldContainer[str]
    preview_urls: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, month: _Optional[int] = ..., item_ids: _Optional[_Iterable[str]] = ..., owner_ids: _Optional[_Iterable[str]] = ..., ratios: _Optional[_Iterable[float]] = ..., thumbhashes: _Optional[_Iterable[bytes]] = ..., local_taken_unix: _Optional[_Iterable[int]] = ..., local_offset_minutes: _Optional[_Iterable[int]] = ..., flags: _Optional[_Iterable[int]] = ..., duration_ms: _Optional[_Iterable[int]] = ..., stack_ids: _Optional[_Iterable[str]] = ..., stack_counts: _Optional[_Iterable[int]] = ..., live_photo_video_ids: _Optional[_Iterable[str]] = ..., cities: _Optional[_Iterable[str]] = ..., countries: _Optional[_Iterable[str]] = ..., thumb_urls: _Optional[_Iterable[str]] = ..., preview_urls: _Optional[_Iterable[str]] = ...) -> None: ...

class GetMapClustersRequest(_message.Message):
    __slots__ = ("west", "south", "east", "north", "zoom", "with_partners", "favorite_only", "include_archived", "with_shared_albums", "taken_after", "taken_before")
    WEST_FIELD_NUMBER: _ClassVar[int]
    SOUTH_FIELD_NUMBER: _ClassVar[int]
    EAST_FIELD_NUMBER: _ClassVar[int]
    NORTH_FIELD_NUMBER: _ClassVar[int]
    ZOOM_FIELD_NUMBER: _ClassVar[int]
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_ONLY_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_ARCHIVED_FIELD_NUMBER: _ClassVar[int]
    WITH_SHARED_ALBUMS_FIELD_NUMBER: _ClassVar[int]
    TAKEN_AFTER_FIELD_NUMBER: _ClassVar[int]
    TAKEN_BEFORE_FIELD_NUMBER: _ClassVar[int]
    west: float
    south: float
    east: float
    north: float
    zoom: int
    with_partners: bool
    favorite_only: bool
    include_archived: bool
    with_shared_albums: bool
    taken_after: _timestamp_pb2.Timestamp
    taken_before: _timestamp_pb2.Timestamp
    def __init__(self, west: _Optional[float] = ..., south: _Optional[float] = ..., east: _Optional[float] = ..., north: _Optional[float] = ..., zoom: _Optional[int] = ..., with_partners: _Optional[bool] = ..., favorite_only: _Optional[bool] = ..., include_archived: _Optional[bool] = ..., with_shared_albums: _Optional[bool] = ..., taken_after: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., taken_before: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class MapCluster(_message.Message):
    __slots__ = ("geohash", "latitude", "longitude", "count", "cover_item_id", "thumbhash", "cover_thumb_url", "city", "country")
    GEOHASH_FIELD_NUMBER: _ClassVar[int]
    LATITUDE_FIELD_NUMBER: _ClassVar[int]
    LONGITUDE_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    COVER_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    THUMBHASH_FIELD_NUMBER: _ClassVar[int]
    COVER_THUMB_URL_FIELD_NUMBER: _ClassVar[int]
    CITY_FIELD_NUMBER: _ClassVar[int]
    COUNTRY_FIELD_NUMBER: _ClassVar[int]
    geohash: str
    latitude: float
    longitude: float
    count: int
    cover_item_id: str
    thumbhash: bytes
    cover_thumb_url: str
    city: str
    country: str
    def __init__(self, geohash: _Optional[str] = ..., latitude: _Optional[float] = ..., longitude: _Optional[float] = ..., count: _Optional[int] = ..., cover_item_id: _Optional[str] = ..., thumbhash: _Optional[bytes] = ..., cover_thumb_url: _Optional[str] = ..., city: _Optional[str] = ..., country: _Optional[str] = ...) -> None: ...

class GetMapClustersResponse(_message.Message):
    __slots__ = ("clusters",)
    CLUSTERS_FIELD_NUMBER: _ClassVar[int]
    clusters: _containers.RepeatedCompositeFieldContainer[MapCluster]
    def __init__(self, clusters: _Optional[_Iterable[_Union[MapCluster, _Mapping]]] = ...) -> None: ...

class PhotoMemory(_message.Message):
    __slots__ = ("id", "kind", "title", "subtitle", "memory_date", "seen", "saved", "assets")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    MEMORY_DATE_FIELD_NUMBER: _ClassVar[int]
    SEEN_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: PhotoMemoryKind
    title: str
    subtitle: str
    memory_date: _timestamp_pb2.Timestamp
    seen: bool
    saved: bool
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[PhotoMemoryKind, str]] = ..., title: _Optional[str] = ..., subtitle: _Optional[str] = ..., memory_date: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., seen: _Optional[bool] = ..., saved: _Optional[bool] = ..., assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ...) -> None: ...

class ListMemoriesRequest(_message.Message):
    __slots__ = ("include_all",)
    INCLUDE_ALL_FIELD_NUMBER: _ClassVar[int]
    include_all: bool
    def __init__(self, include_all: _Optional[bool] = ...) -> None: ...

class ListMemoriesResponse(_message.Message):
    __slots__ = ("memories",)
    MEMORIES_FIELD_NUMBER: _ClassVar[int]
    memories: _containers.RepeatedCompositeFieldContainer[PhotoMemory]
    def __init__(self, memories: _Optional[_Iterable[_Union[PhotoMemory, _Mapping]]] = ...) -> None: ...

class UpdateMemoryRequest(_message.Message):
    __slots__ = ("id", "seen", "saved")
    ID_FIELD_NUMBER: _ClassVar[int]
    SEEN_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    id: str
    seen: bool
    saved: bool
    def __init__(self, id: _Optional[str] = ..., seen: _Optional[bool] = ..., saved: _Optional[bool] = ...) -> None: ...

class UpdateMemoryResponse(_message.Message):
    __slots__ = ("memory",)
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    memory: PhotoMemory
    def __init__(self, memory: _Optional[_Union[PhotoMemory, _Mapping]] = ...) -> None: ...

class GenerateMemoriesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GenerateMemoriesResponse(_message.Message):
    __slots__ = ("created",)
    CREATED_FIELD_NUMBER: _ClassVar[int]
    created: int
    def __init__(self, created: _Optional[int] = ...) -> None: ...

class GetAssetDetailRequest(_message.Message):
    __slots__ = ("item_id", "locked_token")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LOCKED_TOKEN_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    locked_token: str
    def __init__(self, item_id: _Optional[str] = ..., locked_token: _Optional[str] = ...) -> None: ...

class GetAssetDetailResponse(_message.Message):
    __slots__ = ("asset", "stack_members")
    ASSET_FIELD_NUMBER: _ClassVar[int]
    STACK_MEMBERS_FIELD_NUMBER: _ClassVar[int]
    asset: PhotoAsset
    stack_members: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    def __init__(self, asset: _Optional[_Union[PhotoAsset, _Mapping]] = ..., stack_members: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ...) -> None: ...

class UpdateAssetsRequest(_message.Message):
    __slots__ = ("item_ids", "taken_at", "local_offset_minutes", "description", "rating", "latitude", "longitude", "set_coords", "visibility", "set_favorite", "favorite", "tags", "set_tags", "set_live_photo_video_id", "live_photo_video_id", "time_zone", "locked_token")
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    TAKEN_AT_FIELD_NUMBER: _ClassVar[int]
    LOCAL_OFFSET_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    RATING_FIELD_NUMBER: _ClassVar[int]
    LATITUDE_FIELD_NUMBER: _ClassVar[int]
    LONGITUDE_FIELD_NUMBER: _ClassVar[int]
    SET_COORDS_FIELD_NUMBER: _ClassVar[int]
    VISIBILITY_FIELD_NUMBER: _ClassVar[int]
    SET_FAVORITE_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    SET_TAGS_FIELD_NUMBER: _ClassVar[int]
    SET_LIVE_PHOTO_VIDEO_ID_FIELD_NUMBER: _ClassVar[int]
    LIVE_PHOTO_VIDEO_ID_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    LOCKED_TOKEN_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    taken_at: _timestamp_pb2.Timestamp
    local_offset_minutes: int
    description: str
    rating: int
    latitude: float
    longitude: float
    set_coords: bool
    visibility: PhotoVisibility
    set_favorite: bool
    favorite: bool
    tags: _containers.RepeatedScalarFieldContainer[str]
    set_tags: bool
    set_live_photo_video_id: bool
    live_photo_video_id: str
    time_zone: str
    locked_token: str
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ..., taken_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., local_offset_minutes: _Optional[int] = ..., description: _Optional[str] = ..., rating: _Optional[int] = ..., latitude: _Optional[float] = ..., longitude: _Optional[float] = ..., set_coords: _Optional[bool] = ..., visibility: _Optional[_Union[PhotoVisibility, str]] = ..., set_favorite: _Optional[bool] = ..., favorite: _Optional[bool] = ..., tags: _Optional[_Iterable[str]] = ..., set_tags: _Optional[bool] = ..., set_live_photo_video_id: _Optional[bool] = ..., live_photo_video_id: _Optional[str] = ..., time_zone: _Optional[str] = ..., locked_token: _Optional[str] = ...) -> None: ...

class UpdateAssetsResponse(_message.Message):
    __slots__ = ("updated",)
    UPDATED_FIELD_NUMBER: _ClassVar[int]
    updated: int
    def __init__(self, updated: _Optional[int] = ...) -> None: ...

class SetAssetEditsRequest(_message.Message):
    __slots__ = ("item_id", "edits")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    EDITS_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    edits: _containers.RepeatedCompositeFieldContainer[AssetEdit]
    def __init__(self, item_id: _Optional[str] = ..., edits: _Optional[_Iterable[_Union[AssetEdit, _Mapping]]] = ...) -> None: ...

class SetAssetEditsResponse(_message.Message):
    __slots__ = ("asset",)
    ASSET_FIELD_NUMBER: _ClassVar[int]
    asset: PhotoAsset
    def __init__(self, asset: _Optional[_Union[PhotoAsset, _Mapping]] = ...) -> None: ...

class TrashAssetsRequest(_message.Message):
    __slots__ = ("item_ids",)
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class TrashAssetsResponse(_message.Message):
    __slots__ = ("trashed",)
    TRASHED_FIELD_NUMBER: _ClassVar[int]
    trashed: int
    def __init__(self, trashed: _Optional[int] = ...) -> None: ...

class RestoreAssetsRequest(_message.Message):
    __slots__ = ("item_ids",)
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class RestoreAssetsResponse(_message.Message):
    __slots__ = ("restored",)
    RESTORED_FIELD_NUMBER: _ClassVar[int]
    restored: int
    def __init__(self, restored: _Optional[int] = ...) -> None: ...

class DeleteAssetsPermanentlyRequest(_message.Message):
    __slots__ = ("item_ids",)
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class DeleteAssetsPermanentlyResponse(_message.Message):
    __slots__ = ("deleted",)
    DELETED_FIELD_NUMBER: _ClassVar[int]
    deleted: int
    def __init__(self, deleted: _Optional[int] = ...) -> None: ...

class EmptyTrashRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class EmptyTrashResponse(_message.Message):
    __slots__ = ("deleted",)
    DELETED_FIELD_NUMBER: _ClassVar[int]
    deleted: int
    def __init__(self, deleted: _Optional[int] = ...) -> None: ...

class UnlockLockedFolderRequest(_message.Message):
    __slots__ = ("pin",)
    PIN_FIELD_NUMBER: _ClassVar[int]
    pin: str
    def __init__(self, pin: _Optional[str] = ...) -> None: ...

class UnlockLockedFolderResponse(_message.Message):
    __slots__ = ("locked_token", "expires_at")
    LOCKED_TOKEN_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    locked_token: str
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, locked_token: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class CheckAssetEntry(_message.Message):
    __slots__ = ("device_asset_id", "sha256_hex")
    DEVICE_ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    SHA256_HEX_FIELD_NUMBER: _ClassVar[int]
    device_asset_id: str
    sha256_hex: str
    def __init__(self, device_asset_id: _Optional[str] = ..., sha256_hex: _Optional[str] = ...) -> None: ...

class CheckAssetsBulkRequest(_message.Message):
    __slots__ = ("library_id", "entries")
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    library_id: str
    entries: _containers.RepeatedCompositeFieldContainer[CheckAssetEntry]
    def __init__(self, library_id: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[CheckAssetEntry, _Mapping]]] = ...) -> None: ...

class CheckAssetResult(_message.Message):
    __slots__ = ("device_asset_id", "status", "item_id", "upload_offset", "upload_id")
    DEVICE_ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    UPLOAD_OFFSET_FIELD_NUMBER: _ClassVar[int]
    UPLOAD_ID_FIELD_NUMBER: _ClassVar[int]
    device_asset_id: str
    status: str
    item_id: str
    upload_offset: int
    upload_id: str
    def __init__(self, device_asset_id: _Optional[str] = ..., status: _Optional[str] = ..., item_id: _Optional[str] = ..., upload_offset: _Optional[int] = ..., upload_id: _Optional[str] = ...) -> None: ...

class CheckAssetsBulkResponse(_message.Message):
    __slots__ = ("results",)
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    results: _containers.RepeatedCompositeFieldContainer[CheckAssetResult]
    def __init__(self, results: _Optional[_Iterable[_Union[CheckAssetResult, _Mapping]]] = ...) -> None: ...

class VerifyBackupEntry(_message.Message):
    __slots__ = ("item_id", "sha256_hex")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    SHA256_HEX_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    sha256_hex: str
    def __init__(self, item_id: _Optional[str] = ..., sha256_hex: _Optional[str] = ...) -> None: ...

class VerifyBackedUpAssetsRequest(_message.Message):
    __slots__ = ("entries",)
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[VerifyBackupEntry]
    def __init__(self, entries: _Optional[_Iterable[_Union[VerifyBackupEntry, _Mapping]]] = ...) -> None: ...

class VerifyBackedUpAssetsResponse(_message.Message):
    __slots__ = ("verified_item_ids",)
    VERIFIED_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    verified_item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, verified_item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class GetStackRequest(_message.Message):
    __slots__ = ("stack_id",)
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    stack_id: str
    def __init__(self, stack_id: _Optional[str] = ...) -> None: ...

class GetStackResponse(_message.Message):
    __slots__ = ("stack_id", "primary_item_id", "assets")
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    stack_id: str
    primary_item_id: str
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    def __init__(self, stack_id: _Optional[str] = ..., primary_item_id: _Optional[str] = ..., assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ...) -> None: ...

class CreateStackRequest(_message.Message):
    __slots__ = ("item_ids",)
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class CreateStackResponse(_message.Message):
    __slots__ = ("stack_id", "primary_item_id")
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    stack_id: str
    primary_item_id: str
    def __init__(self, stack_id: _Optional[str] = ..., primary_item_id: _Optional[str] = ...) -> None: ...

class UpdateStackRequest(_message.Message):
    __slots__ = ("stack_id", "primary_item_id")
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    stack_id: str
    primary_item_id: str
    def __init__(self, stack_id: _Optional[str] = ..., primary_item_id: _Optional[str] = ...) -> None: ...

class UpdateStackResponse(_message.Message):
    __slots__ = ("stack_id", "primary_item_id")
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    stack_id: str
    primary_item_id: str
    def __init__(self, stack_id: _Optional[str] = ..., primary_item_id: _Optional[str] = ...) -> None: ...

class UnstackRequest(_message.Message):
    __slots__ = ("stack_id",)
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    stack_id: str
    def __init__(self, stack_id: _Optional[str] = ...) -> None: ...

class UnstackResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class DuplicateGroup(_message.Message):
    __slots__ = ("group_id", "assets", "suggested_keep_item_id")
    GROUP_ID_FIELD_NUMBER: _ClassVar[int]
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_KEEP_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    group_id: str
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    suggested_keep_item_id: str
    def __init__(self, group_id: _Optional[str] = ..., assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ..., suggested_keep_item_id: _Optional[str] = ...) -> None: ...

class ListDuplicatesRequest(_message.Message):
    __slots__ = ("rescan",)
    RESCAN_FIELD_NUMBER: _ClassVar[int]
    rescan: bool
    def __init__(self, rescan: _Optional[bool] = ...) -> None: ...

class ListDuplicatesResponse(_message.Message):
    __slots__ = ("groups",)
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    groups: _containers.RepeatedCompositeFieldContainer[DuplicateGroup]
    def __init__(self, groups: _Optional[_Iterable[_Union[DuplicateGroup, _Mapping]]] = ...) -> None: ...

class DuplicateResolution(_message.Message):
    __slots__ = ("group_id", "keep_item_ids", "trash_item_ids")
    GROUP_ID_FIELD_NUMBER: _ClassVar[int]
    KEEP_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    TRASH_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    group_id: str
    keep_item_ids: _containers.RepeatedScalarFieldContainer[str]
    trash_item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, group_id: _Optional[str] = ..., keep_item_ids: _Optional[_Iterable[str]] = ..., trash_item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ResolveDuplicatesRequest(_message.Message):
    __slots__ = ("resolutions",)
    RESOLUTIONS_FIELD_NUMBER: _ClassVar[int]
    resolutions: _containers.RepeatedCompositeFieldContainer[DuplicateResolution]
    def __init__(self, resolutions: _Optional[_Iterable[_Union[DuplicateResolution, _Mapping]]] = ...) -> None: ...

class ResolveDuplicatesResponse(_message.Message):
    __slots__ = ("resolved",)
    RESOLVED_FIELD_NUMBER: _ClassVar[int]
    resolved: int
    def __init__(self, resolved: _Optional[int] = ...) -> None: ...

class GetStorageStatsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetStorageStatsResponse(_message.Message):
    __slots__ = ("total_photos", "total_videos", "photo_bytes", "video_bytes", "trashed_count", "locked_count")
    TOTAL_PHOTOS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_VIDEOS_FIELD_NUMBER: _ClassVar[int]
    PHOTO_BYTES_FIELD_NUMBER: _ClassVar[int]
    VIDEO_BYTES_FIELD_NUMBER: _ClassVar[int]
    TRASHED_COUNT_FIELD_NUMBER: _ClassVar[int]
    LOCKED_COUNT_FIELD_NUMBER: _ClassVar[int]
    total_photos: int
    total_videos: int
    photo_bytes: int
    video_bytes: int
    trashed_count: int
    locked_count: int
    def __init__(self, total_photos: _Optional[int] = ..., total_videos: _Optional[int] = ..., photo_bytes: _Optional[int] = ..., video_bytes: _Optional[int] = ..., trashed_count: _Optional[int] = ..., locked_count: _Optional[int] = ...) -> None: ...

class PhotoAlbumMember(_message.Message):
    __slots__ = ("user_id", "user_name", "role")
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    USER_NAME_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    user_id: str
    user_name: str
    role: PhotoAlbumRole
    def __init__(self, user_id: _Optional[str] = ..., user_name: _Optional[str] = ..., role: _Optional[_Union[PhotoAlbumRole, str]] = ...) -> None: ...

class PhotoAlbum(_message.Message):
    __slots__ = ("id", "owner_id", "owner_name", "name", "description", "cover_item_id", "cover_thumb_url", "cover_thumbhash", "sort_order", "pinned", "activity_enabled", "is_smart", "smart_rule_json", "auto_home", "start_date", "end_date", "asset_count", "members", "create_time", "update_time")
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_NAME_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    COVER_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    COVER_THUMB_URL_FIELD_NUMBER: _ClassVar[int]
    COVER_THUMBHASH_FIELD_NUMBER: _ClassVar[int]
    SORT_ORDER_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_ENABLED_FIELD_NUMBER: _ClassVar[int]
    IS_SMART_FIELD_NUMBER: _ClassVar[int]
    SMART_RULE_JSON_FIELD_NUMBER: _ClassVar[int]
    AUTO_HOME_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    ASSET_COUNT_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    UPDATE_TIME_FIELD_NUMBER: _ClassVar[int]
    id: str
    owner_id: str
    owner_name: str
    name: str
    description: str
    cover_item_id: str
    cover_thumb_url: str
    cover_thumbhash: bytes
    sort_order: PhotoAlbumSort
    pinned: bool
    activity_enabled: bool
    is_smart: bool
    smart_rule_json: str
    auto_home: bool
    start_date: _timestamp_pb2.Timestamp
    end_date: _timestamp_pb2.Timestamp
    asset_count: int
    members: _containers.RepeatedCompositeFieldContainer[PhotoAlbumMember]
    create_time: _timestamp_pb2.Timestamp
    update_time: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., owner_id: _Optional[str] = ..., owner_name: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., cover_item_id: _Optional[str] = ..., cover_thumb_url: _Optional[str] = ..., cover_thumbhash: _Optional[bytes] = ..., sort_order: _Optional[_Union[PhotoAlbumSort, str]] = ..., pinned: _Optional[bool] = ..., activity_enabled: _Optional[bool] = ..., is_smart: _Optional[bool] = ..., smart_rule_json: _Optional[str] = ..., auto_home: _Optional[bool] = ..., start_date: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., end_date: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., asset_count: _Optional[int] = ..., members: _Optional[_Iterable[_Union[PhotoAlbumMember, _Mapping]]] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., update_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListAlbumsRequest(_message.Message):
    __slots__ = ("shared_only",)
    SHARED_ONLY_FIELD_NUMBER: _ClassVar[int]
    shared_only: bool
    def __init__(self, shared_only: _Optional[bool] = ...) -> None: ...

class ListAlbumsResponse(_message.Message):
    __slots__ = ("albums",)
    ALBUMS_FIELD_NUMBER: _ClassVar[int]
    albums: _containers.RepeatedCompositeFieldContainer[PhotoAlbum]
    def __init__(self, albums: _Optional[_Iterable[_Union[PhotoAlbum, _Mapping]]] = ...) -> None: ...

class GetAlbumRequest(_message.Message):
    __slots__ = ("album_id",)
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    def __init__(self, album_id: _Optional[str] = ...) -> None: ...

class GetAlbumResponse(_message.Message):
    __slots__ = ("album", "assets")
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    album: PhotoAlbum
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    def __init__(self, album: _Optional[_Union[PhotoAlbum, _Mapping]] = ..., assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ...) -> None: ...

class CreateAlbumRequest(_message.Message):
    __slots__ = ("name", "description", "item_ids", "auto_home", "activity_enabled", "is_smart", "smart_rule_json")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    AUTO_HOME_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_ENABLED_FIELD_NUMBER: _ClassVar[int]
    IS_SMART_FIELD_NUMBER: _ClassVar[int]
    SMART_RULE_JSON_FIELD_NUMBER: _ClassVar[int]
    name: str
    description: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    auto_home: bool
    activity_enabled: bool
    is_smart: bool
    smart_rule_json: str
    def __init__(self, name: _Optional[str] = ..., description: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ..., auto_home: _Optional[bool] = ..., activity_enabled: _Optional[bool] = ..., is_smart: _Optional[bool] = ..., smart_rule_json: _Optional[str] = ...) -> None: ...

class CreateAlbumResponse(_message.Message):
    __slots__ = ("album",)
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    album: PhotoAlbum
    def __init__(self, album: _Optional[_Union[PhotoAlbum, _Mapping]] = ...) -> None: ...

class UpdateAlbumRequest(_message.Message):
    __slots__ = ("album_id", "name", "description", "cover_item_id", "sort_order", "set_pinned", "pinned", "set_activity_enabled", "activity_enabled", "set_auto_home", "auto_home")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    COVER_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    SORT_ORDER_FIELD_NUMBER: _ClassVar[int]
    SET_PINNED_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    SET_ACTIVITY_ENABLED_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_ENABLED_FIELD_NUMBER: _ClassVar[int]
    SET_AUTO_HOME_FIELD_NUMBER: _ClassVar[int]
    AUTO_HOME_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    name: str
    description: str
    cover_item_id: str
    sort_order: PhotoAlbumSort
    set_pinned: bool
    pinned: bool
    set_activity_enabled: bool
    activity_enabled: bool
    set_auto_home: bool
    auto_home: bool
    def __init__(self, album_id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., cover_item_id: _Optional[str] = ..., sort_order: _Optional[_Union[PhotoAlbumSort, str]] = ..., set_pinned: _Optional[bool] = ..., pinned: _Optional[bool] = ..., set_activity_enabled: _Optional[bool] = ..., activity_enabled: _Optional[bool] = ..., set_auto_home: _Optional[bool] = ..., auto_home: _Optional[bool] = ...) -> None: ...

class UpdateAlbumResponse(_message.Message):
    __slots__ = ("album",)
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    album: PhotoAlbum
    def __init__(self, album: _Optional[_Union[PhotoAlbum, _Mapping]] = ...) -> None: ...

class DeleteAlbumRequest(_message.Message):
    __slots__ = ("album_id",)
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    def __init__(self, album_id: _Optional[str] = ...) -> None: ...

class DeleteAlbumResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class AddAlbumAssetsRequest(_message.Message):
    __slots__ = ("album_id", "item_ids")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, album_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class AddAlbumAssetsResponse(_message.Message):
    __slots__ = ("added",)
    ADDED_FIELD_NUMBER: _ClassVar[int]
    added: int
    def __init__(self, added: _Optional[int] = ...) -> None: ...

class RemoveAlbumAssetsRequest(_message.Message):
    __slots__ = ("album_id", "item_ids")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, album_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class RemoveAlbumAssetsResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ReorderAlbumAssetsRequest(_message.Message):
    __slots__ = ("album_id", "ordered_item_ids")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ORDERED_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    ordered_item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, album_id: _Optional[str] = ..., ordered_item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ReorderAlbumAssetsResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class AlbumMemberInput(_message.Message):
    __slots__ = ("user_id", "role")
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    user_id: str
    role: PhotoAlbumRole
    def __init__(self, user_id: _Optional[str] = ..., role: _Optional[_Union[PhotoAlbumRole, str]] = ...) -> None: ...

class UpdateAlbumMembersRequest(_message.Message):
    __slots__ = ("album_id", "members", "remove_user_ids")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    REMOVE_USER_IDS_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    members: _containers.RepeatedCompositeFieldContainer[AlbumMemberInput]
    remove_user_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, album_id: _Optional[str] = ..., members: _Optional[_Iterable[_Union[AlbumMemberInput, _Mapping]]] = ..., remove_user_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class UpdateAlbumMembersResponse(_message.Message):
    __slots__ = ("members",)
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    members: _containers.RepeatedCompositeFieldContainer[PhotoAlbumMember]
    def __init__(self, members: _Optional[_Iterable[_Union[PhotoAlbumMember, _Mapping]]] = ...) -> None: ...

class PhotoActivity(_message.Message):
    __slots__ = ("id", "album_id", "item_id", "user_id", "user_name", "kind", "comment", "create_time")
    ID_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    USER_NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    COMMENT_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    id: str
    album_id: str
    item_id: str
    user_id: str
    user_name: str
    kind: PhotoActivityKind
    comment: str
    create_time: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., album_id: _Optional[str] = ..., item_id: _Optional[str] = ..., user_id: _Optional[str] = ..., user_name: _Optional[str] = ..., kind: _Optional[_Union[PhotoActivityKind, str]] = ..., comment: _Optional[str] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListAlbumActivitiesRequest(_message.Message):
    __slots__ = ("album_id", "item_id")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    item_id: str
    def __init__(self, album_id: _Optional[str] = ..., item_id: _Optional[str] = ...) -> None: ...

class ListAlbumActivitiesResponse(_message.Message):
    __slots__ = ("activities",)
    ACTIVITIES_FIELD_NUMBER: _ClassVar[int]
    activities: _containers.RepeatedCompositeFieldContainer[PhotoActivity]
    def __init__(self, activities: _Optional[_Iterable[_Union[PhotoActivity, _Mapping]]] = ...) -> None: ...

class AddAlbumActivityRequest(_message.Message):
    __slots__ = ("album_id", "item_id", "kind", "comment")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    COMMENT_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    item_id: str
    kind: PhotoActivityKind
    comment: str
    def __init__(self, album_id: _Optional[str] = ..., item_id: _Optional[str] = ..., kind: _Optional[_Union[PhotoActivityKind, str]] = ..., comment: _Optional[str] = ...) -> None: ...

class AddAlbumActivityResponse(_message.Message):
    __slots__ = ("activity",)
    ACTIVITY_FIELD_NUMBER: _ClassVar[int]
    activity: PhotoActivity
    def __init__(self, activity: _Optional[_Union[PhotoActivity, _Mapping]] = ...) -> None: ...

class DeleteAlbumActivityRequest(_message.Message):
    __slots__ = ("album_id", "activity_id")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_ID_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    activity_id: str
    def __init__(self, album_id: _Optional[str] = ..., activity_id: _Optional[str] = ...) -> None: ...

class DeleteAlbumActivityResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PhotoPerson(_message.Message):
    __slots__ = ("id", "name", "birth_date", "cover_face_id", "cover_thumb_url", "linked_user_id", "hidden", "favorite", "is_pet", "asset_count")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    BIRTH_DATE_FIELD_NUMBER: _ClassVar[int]
    COVER_FACE_ID_FIELD_NUMBER: _ClassVar[int]
    COVER_THUMB_URL_FIELD_NUMBER: _ClassVar[int]
    LINKED_USER_ID_FIELD_NUMBER: _ClassVar[int]
    HIDDEN_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    IS_PET_FIELD_NUMBER: _ClassVar[int]
    ASSET_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    birth_date: _timestamp_pb2.Timestamp
    cover_face_id: str
    cover_thumb_url: str
    linked_user_id: str
    hidden: bool
    favorite: bool
    is_pet: bool
    asset_count: int
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., birth_date: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cover_face_id: _Optional[str] = ..., cover_thumb_url: _Optional[str] = ..., linked_user_id: _Optional[str] = ..., hidden: _Optional[bool] = ..., favorite: _Optional[bool] = ..., is_pet: _Optional[bool] = ..., asset_count: _Optional[int] = ...) -> None: ...

class ListPeopleRequest(_message.Message):
    __slots__ = ("include_hidden",)
    INCLUDE_HIDDEN_FIELD_NUMBER: _ClassVar[int]
    include_hidden: bool
    def __init__(self, include_hidden: _Optional[bool] = ...) -> None: ...

class ListPeopleResponse(_message.Message):
    __slots__ = ("people",)
    PEOPLE_FIELD_NUMBER: _ClassVar[int]
    people: _containers.RepeatedCompositeFieldContainer[PhotoPerson]
    def __init__(self, people: _Optional[_Iterable[_Union[PhotoPerson, _Mapping]]] = ...) -> None: ...

class GetPersonRequest(_message.Message):
    __slots__ = ("person_id",)
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    person_id: str
    def __init__(self, person_id: _Optional[str] = ...) -> None: ...

class GetPersonResponse(_message.Message):
    __slots__ = ("person",)
    PERSON_FIELD_NUMBER: _ClassVar[int]
    person: PhotoPerson
    def __init__(self, person: _Optional[_Union[PhotoPerson, _Mapping]] = ...) -> None: ...

class UpdatePersonRequest(_message.Message):
    __slots__ = ("person_id", "name", "set_name", "birth_date", "set_birth_date", "cover_face_id", "linked_user_id", "set_hidden", "hidden", "set_favorite", "favorite", "set_is_pet", "is_pet")
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SET_NAME_FIELD_NUMBER: _ClassVar[int]
    BIRTH_DATE_FIELD_NUMBER: _ClassVar[int]
    SET_BIRTH_DATE_FIELD_NUMBER: _ClassVar[int]
    COVER_FACE_ID_FIELD_NUMBER: _ClassVar[int]
    LINKED_USER_ID_FIELD_NUMBER: _ClassVar[int]
    SET_HIDDEN_FIELD_NUMBER: _ClassVar[int]
    HIDDEN_FIELD_NUMBER: _ClassVar[int]
    SET_FAVORITE_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    SET_IS_PET_FIELD_NUMBER: _ClassVar[int]
    IS_PET_FIELD_NUMBER: _ClassVar[int]
    person_id: str
    name: str
    set_name: bool
    birth_date: _timestamp_pb2.Timestamp
    set_birth_date: bool
    cover_face_id: str
    linked_user_id: str
    set_hidden: bool
    hidden: bool
    set_favorite: bool
    favorite: bool
    set_is_pet: bool
    is_pet: bool
    def __init__(self, person_id: _Optional[str] = ..., name: _Optional[str] = ..., set_name: _Optional[bool] = ..., birth_date: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., set_birth_date: _Optional[bool] = ..., cover_face_id: _Optional[str] = ..., linked_user_id: _Optional[str] = ..., set_hidden: _Optional[bool] = ..., hidden: _Optional[bool] = ..., set_favorite: _Optional[bool] = ..., favorite: _Optional[bool] = ..., set_is_pet: _Optional[bool] = ..., is_pet: _Optional[bool] = ...) -> None: ...

class UpdatePersonResponse(_message.Message):
    __slots__ = ("person",)
    PERSON_FIELD_NUMBER: _ClassVar[int]
    person: PhotoPerson
    def __init__(self, person: _Optional[_Union[PhotoPerson, _Mapping]] = ...) -> None: ...

class MergePeopleRequest(_message.Message):
    __slots__ = ("target_person_id", "source_person_ids")
    TARGET_PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_PERSON_IDS_FIELD_NUMBER: _ClassVar[int]
    target_person_id: str
    source_person_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, target_person_id: _Optional[str] = ..., source_person_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class MergePeopleResponse(_message.Message):
    __slots__ = ("person",)
    PERSON_FIELD_NUMBER: _ClassVar[int]
    person: PhotoPerson
    def __init__(self, person: _Optional[_Union[PhotoPerson, _Mapping]] = ...) -> None: ...

class ReassignFaceRequest(_message.Message):
    __slots__ = ("face_id", "person_id", "new_person_name")
    FACE_ID_FIELD_NUMBER: _ClassVar[int]
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    NEW_PERSON_NAME_FIELD_NUMBER: _ClassVar[int]
    face_id: str
    person_id: str
    new_person_name: str
    def __init__(self, face_id: _Optional[str] = ..., person_id: _Optional[str] = ..., new_person_name: _Optional[str] = ...) -> None: ...

class ReassignFaceResponse(_message.Message):
    __slots__ = ("person",)
    PERSON_FIELD_NUMBER: _ClassVar[int]
    person: PhotoPerson
    def __init__(self, person: _Optional[_Union[PhotoPerson, _Mapping]] = ...) -> None: ...

class CreateManualFaceRequest(_message.Message):
    __slots__ = ("item_id", "person_id", "new_person_name", "x1", "y1", "x2", "y2")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    NEW_PERSON_NAME_FIELD_NUMBER: _ClassVar[int]
    X1_FIELD_NUMBER: _ClassVar[int]
    Y1_FIELD_NUMBER: _ClassVar[int]
    X2_FIELD_NUMBER: _ClassVar[int]
    Y2_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    person_id: str
    new_person_name: str
    x1: float
    y1: float
    x2: float
    y2: float
    def __init__(self, item_id: _Optional[str] = ..., person_id: _Optional[str] = ..., new_person_name: _Optional[str] = ..., x1: _Optional[float] = ..., y1: _Optional[float] = ..., x2: _Optional[float] = ..., y2: _Optional[float] = ...) -> None: ...

class CreateManualFaceResponse(_message.Message):
    __slots__ = ("face",)
    FACE_FIELD_NUMBER: _ClassVar[int]
    face: PhotoFace
    def __init__(self, face: _Optional[_Union[PhotoFace, _Mapping]] = ...) -> None: ...

class DeleteFaceRequest(_message.Message):
    __slots__ = ("face_id",)
    FACE_ID_FIELD_NUMBER: _ClassVar[int]
    face_id: str
    def __init__(self, face_id: _Optional[str] = ...) -> None: ...

class DeleteFaceResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PhotoPartner(_message.Message):
    __slots__ = ("user_id", "user_name", "direction", "in_timeline")
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    USER_NAME_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    IN_TIMELINE_FIELD_NUMBER: _ClassVar[int]
    user_id: str
    user_name: str
    direction: str
    in_timeline: bool
    def __init__(self, user_id: _Optional[str] = ..., user_name: _Optional[str] = ..., direction: _Optional[str] = ..., in_timeline: _Optional[bool] = ...) -> None: ...

class ListPartnersRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListPartnersResponse(_message.Message):
    __slots__ = ("partners",)
    PARTNERS_FIELD_NUMBER: _ClassVar[int]
    partners: _containers.RepeatedCompositeFieldContainer[PhotoPartner]
    def __init__(self, partners: _Optional[_Iterable[_Union[PhotoPartner, _Mapping]]] = ...) -> None: ...

class AddPartnerRequest(_message.Message):
    __slots__ = ("partner_user_id",)
    PARTNER_USER_ID_FIELD_NUMBER: _ClassVar[int]
    partner_user_id: str
    def __init__(self, partner_user_id: _Optional[str] = ...) -> None: ...

class AddPartnerResponse(_message.Message):
    __slots__ = ("partner",)
    PARTNER_FIELD_NUMBER: _ClassVar[int]
    partner: PhotoPartner
    def __init__(self, partner: _Optional[_Union[PhotoPartner, _Mapping]] = ...) -> None: ...

class UpdatePartnerRequest(_message.Message):
    __slots__ = ("partner_user_id", "in_timeline")
    PARTNER_USER_ID_FIELD_NUMBER: _ClassVar[int]
    IN_TIMELINE_FIELD_NUMBER: _ClassVar[int]
    partner_user_id: str
    in_timeline: bool
    def __init__(self, partner_user_id: _Optional[str] = ..., in_timeline: _Optional[bool] = ...) -> None: ...

class UpdatePartnerResponse(_message.Message):
    __slots__ = ("partner",)
    PARTNER_FIELD_NUMBER: _ClassVar[int]
    partner: PhotoPartner
    def __init__(self, partner: _Optional[_Union[PhotoPartner, _Mapping]] = ...) -> None: ...

class RemovePartnerRequest(_message.Message):
    __slots__ = ("partner_user_id",)
    PARTNER_USER_ID_FIELD_NUMBER: _ClassVar[int]
    partner_user_id: str
    def __init__(self, partner_user_id: _Optional[str] = ...) -> None: ...

class RemovePartnerResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SharedLink(_message.Message):
    __slots__ = ("id", "slug", "token", "kind", "album_id", "item_ids", "title", "description", "has_password", "expires_at", "allow_download", "show_exif", "allow_upload", "create_time")
    ID_FIELD_NUMBER: _ClassVar[int]
    SLUG_FIELD_NUMBER: _ClassVar[int]
    TOKEN_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    HAS_PASSWORD_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    ALLOW_DOWNLOAD_FIELD_NUMBER: _ClassVar[int]
    SHOW_EXIF_FIELD_NUMBER: _ClassVar[int]
    ALLOW_UPLOAD_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    id: str
    slug: str
    token: str
    kind: SharedLinkKind
    album_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    title: str
    description: str
    has_password: bool
    expires_at: _timestamp_pb2.Timestamp
    allow_download: bool
    show_exif: bool
    allow_upload: bool
    create_time: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., slug: _Optional[str] = ..., token: _Optional[str] = ..., kind: _Optional[_Union[SharedLinkKind, str]] = ..., album_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., has_password: _Optional[bool] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., allow_download: _Optional[bool] = ..., show_exif: _Optional[bool] = ..., allow_upload: _Optional[bool] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListSharedLinksRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListSharedLinksResponse(_message.Message):
    __slots__ = ("links",)
    LINKS_FIELD_NUMBER: _ClassVar[int]
    links: _containers.RepeatedCompositeFieldContainer[SharedLink]
    def __init__(self, links: _Optional[_Iterable[_Union[SharedLink, _Mapping]]] = ...) -> None: ...

class CreateSharedLinkRequest(_message.Message):
    __slots__ = ("kind", "album_id", "item_ids", "title", "description", "slug", "password", "expires_at", "allow_download", "show_exif", "allow_upload")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    SLUG_FIELD_NUMBER: _ClassVar[int]
    PASSWORD_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    ALLOW_DOWNLOAD_FIELD_NUMBER: _ClassVar[int]
    SHOW_EXIF_FIELD_NUMBER: _ClassVar[int]
    ALLOW_UPLOAD_FIELD_NUMBER: _ClassVar[int]
    kind: SharedLinkKind
    album_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    title: str
    description: str
    slug: str
    password: str
    expires_at: _timestamp_pb2.Timestamp
    allow_download: bool
    show_exif: bool
    allow_upload: bool
    def __init__(self, kind: _Optional[_Union[SharedLinkKind, str]] = ..., album_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., slug: _Optional[str] = ..., password: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., allow_download: _Optional[bool] = ..., show_exif: _Optional[bool] = ..., allow_upload: _Optional[bool] = ...) -> None: ...

class CreateSharedLinkResponse(_message.Message):
    __slots__ = ("link",)
    LINK_FIELD_NUMBER: _ClassVar[int]
    link: SharedLink
    def __init__(self, link: _Optional[_Union[SharedLink, _Mapping]] = ...) -> None: ...

class UpdateSharedLinkRequest(_message.Message):
    __slots__ = ("link_id", "title", "description", "password", "clear_password", "expires_at", "set_allow_download", "allow_download", "set_show_exif", "show_exif", "set_allow_upload", "allow_upload")
    LINK_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    PASSWORD_FIELD_NUMBER: _ClassVar[int]
    CLEAR_PASSWORD_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    SET_ALLOW_DOWNLOAD_FIELD_NUMBER: _ClassVar[int]
    ALLOW_DOWNLOAD_FIELD_NUMBER: _ClassVar[int]
    SET_SHOW_EXIF_FIELD_NUMBER: _ClassVar[int]
    SHOW_EXIF_FIELD_NUMBER: _ClassVar[int]
    SET_ALLOW_UPLOAD_FIELD_NUMBER: _ClassVar[int]
    ALLOW_UPLOAD_FIELD_NUMBER: _ClassVar[int]
    link_id: str
    title: str
    description: str
    password: str
    clear_password: bool
    expires_at: _timestamp_pb2.Timestamp
    set_allow_download: bool
    allow_download: bool
    set_show_exif: bool
    show_exif: bool
    set_allow_upload: bool
    allow_upload: bool
    def __init__(self, link_id: _Optional[str] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., password: _Optional[str] = ..., clear_password: _Optional[bool] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., set_allow_download: _Optional[bool] = ..., allow_download: _Optional[bool] = ..., set_show_exif: _Optional[bool] = ..., show_exif: _Optional[bool] = ..., set_allow_upload: _Optional[bool] = ..., allow_upload: _Optional[bool] = ...) -> None: ...

class UpdateSharedLinkResponse(_message.Message):
    __slots__ = ("link",)
    LINK_FIELD_NUMBER: _ClassVar[int]
    link: SharedLink
    def __init__(self, link: _Optional[_Union[SharedLink, _Mapping]] = ...) -> None: ...

class DeleteSharedLinkRequest(_message.Message):
    __slots__ = ("link_id",)
    LINK_ID_FIELD_NUMBER: _ClassVar[int]
    link_id: str
    def __init__(self, link_id: _Optional[str] = ...) -> None: ...

class DeleteSharedLinkResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class VerifySharedLinkRequest(_message.Message):
    __slots__ = ("slug", "token", "password")
    SLUG_FIELD_NUMBER: _ClassVar[int]
    TOKEN_FIELD_NUMBER: _ClassVar[int]
    PASSWORD_FIELD_NUMBER: _ClassVar[int]
    slug: str
    token: str
    password: str
    def __init__(self, slug: _Optional[str] = ..., token: _Optional[str] = ..., password: _Optional[str] = ...) -> None: ...

class VerifySharedLinkResponse(_message.Message):
    __slots__ = ("link", "assets", "password_required")
    LINK_FIELD_NUMBER: _ClassVar[int]
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    PASSWORD_REQUIRED_FIELD_NUMBER: _ClassVar[int]
    link: SharedLink
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    password_required: bool
    def __init__(self, link: _Optional[_Union[SharedLink, _Mapping]] = ..., assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ..., password_required: _Optional[bool] = ...) -> None: ...

class SyncCursor(_message.Message):
    __slots__ = ("entity", "last_seq")
    ENTITY_FIELD_NUMBER: _ClassVar[int]
    LAST_SEQ_FIELD_NUMBER: _ClassVar[int]
    entity: str
    last_seq: int
    def __init__(self, entity: _Optional[str] = ..., last_seq: _Optional[int] = ...) -> None: ...

class StreamDeltaRequest(_message.Message):
    __slots__ = ("cursors", "batch_limit", "reset")
    CURSORS_FIELD_NUMBER: _ClassVar[int]
    BATCH_LIMIT_FIELD_NUMBER: _ClassVar[int]
    RESET_FIELD_NUMBER: _ClassVar[int]
    cursors: _containers.RepeatedCompositeFieldContainer[SyncCursor]
    batch_limit: int
    reset: bool
    def __init__(self, cursors: _Optional[_Iterable[_Union[SyncCursor, _Mapping]]] = ..., batch_limit: _Optional[int] = ..., reset: _Optional[bool] = ...) -> None: ...

class StreamDeltaResponse(_message.Message):
    __slots__ = ("seq", "entity", "deleted", "entity_id", "asset", "album", "person", "memory", "exif", "edit", "stack", "album_asset", "album_member", "partner", "face", "ocr", "tag", "metadata")
    SEQ_FIELD_NUMBER: _ClassVar[int]
    ENTITY_FIELD_NUMBER: _ClassVar[int]
    DELETED_FIELD_NUMBER: _ClassVar[int]
    ENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIELD_NUMBER: _ClassVar[int]
    ALBUM_FIELD_NUMBER: _ClassVar[int]
    PERSON_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    EXIF_FIELD_NUMBER: _ClassVar[int]
    EDIT_FIELD_NUMBER: _ClassVar[int]
    STACK_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ASSET_FIELD_NUMBER: _ClassVar[int]
    ALBUM_MEMBER_FIELD_NUMBER: _ClassVar[int]
    PARTNER_FIELD_NUMBER: _ClassVar[int]
    FACE_FIELD_NUMBER: _ClassVar[int]
    OCR_FIELD_NUMBER: _ClassVar[int]
    TAG_FIELD_NUMBER: _ClassVar[int]
    METADATA_FIELD_NUMBER: _ClassVar[int]
    seq: int
    entity: str
    deleted: bool
    entity_id: str
    asset: PhotoAsset
    album: PhotoAlbum
    person: PhotoPerson
    memory: PhotoMemory
    exif: AssetExif
    edit: AssetEdit
    stack: PhotoStackInfo
    album_asset: PhotoAlbumAssetDelta
    album_member: PhotoAlbumMember
    partner: PhotoPartner
    face: PhotoFace
    ocr: AssetOcr
    tag: PhotoTag
    metadata: PhotoAssetMetadataEntry
    def __init__(self, seq: _Optional[int] = ..., entity: _Optional[str] = ..., deleted: _Optional[bool] = ..., entity_id: _Optional[str] = ..., asset: _Optional[_Union[PhotoAsset, _Mapping]] = ..., album: _Optional[_Union[PhotoAlbum, _Mapping]] = ..., person: _Optional[_Union[PhotoPerson, _Mapping]] = ..., memory: _Optional[_Union[PhotoMemory, _Mapping]] = ..., exif: _Optional[_Union[AssetExif, _Mapping]] = ..., edit: _Optional[_Union[AssetEdit, _Mapping]] = ..., stack: _Optional[_Union[PhotoStackInfo, _Mapping]] = ..., album_asset: _Optional[_Union[PhotoAlbumAssetDelta, _Mapping]] = ..., album_member: _Optional[_Union[PhotoAlbumMember, _Mapping]] = ..., partner: _Optional[_Union[PhotoPartner, _Mapping]] = ..., face: _Optional[_Union[PhotoFace, _Mapping]] = ..., ocr: _Optional[_Union[AssetOcr, _Mapping]] = ..., tag: _Optional[_Union[PhotoTag, _Mapping]] = ..., metadata: _Optional[_Union[PhotoAssetMetadataEntry, _Mapping]] = ...) -> None: ...

class GetSyncCursorsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetSyncCursorsResponse(_message.Message):
    __slots__ = ("cursors",)
    CURSORS_FIELD_NUMBER: _ClassVar[int]
    cursors: _containers.RepeatedCompositeFieldContainer[SyncCursor]
    def __init__(self, cursors: _Optional[_Iterable[_Union[SyncCursor, _Mapping]]] = ...) -> None: ...

class AckSyncCursorsRequest(_message.Message):
    __slots__ = ("cursors",)
    CURSORS_FIELD_NUMBER: _ClassVar[int]
    cursors: _containers.RepeatedCompositeFieldContainer[SyncCursor]
    def __init__(self, cursors: _Optional[_Iterable[_Union[SyncCursor, _Mapping]]] = ...) -> None: ...

class AckSyncCursorsResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SearchPhotosRequest(_message.Message):
    __slots__ = ("query", "library_ids", "media_type", "person_ids", "album_id", "make", "model", "lens_model", "country", "state", "city", "tag", "taken_after", "taken_before", "favorite_only", "has_location_only", "live_photo_only", "motion_photo_only", "hdr_only", "panorama_only", "min_rating", "with_partners", "order_asc", "limit", "offset", "order_by", "tag_id", "not_in_album", "without_location", "min_file_size", "offline_only", "geohash_prefix", "partner_user_id", "has_bbox", "west", "south", "east", "north", "include_archived", "with_shared_albums")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_IDS_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    PERSON_IDS_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    MAKE_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    LENS_MODEL_FIELD_NUMBER: _ClassVar[int]
    COUNTRY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CITY_FIELD_NUMBER: _ClassVar[int]
    TAG_FIELD_NUMBER: _ClassVar[int]
    TAKEN_AFTER_FIELD_NUMBER: _ClassVar[int]
    TAKEN_BEFORE_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_ONLY_FIELD_NUMBER: _ClassVar[int]
    HAS_LOCATION_ONLY_FIELD_NUMBER: _ClassVar[int]
    LIVE_PHOTO_ONLY_FIELD_NUMBER: _ClassVar[int]
    MOTION_PHOTO_ONLY_FIELD_NUMBER: _ClassVar[int]
    HDR_ONLY_FIELD_NUMBER: _ClassVar[int]
    PANORAMA_ONLY_FIELD_NUMBER: _ClassVar[int]
    MIN_RATING_FIELD_NUMBER: _ClassVar[int]
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    ORDER_ASC_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    ORDER_BY_FIELD_NUMBER: _ClassVar[int]
    TAG_ID_FIELD_NUMBER: _ClassVar[int]
    NOT_IN_ALBUM_FIELD_NUMBER: _ClassVar[int]
    WITHOUT_LOCATION_FIELD_NUMBER: _ClassVar[int]
    MIN_FILE_SIZE_FIELD_NUMBER: _ClassVar[int]
    OFFLINE_ONLY_FIELD_NUMBER: _ClassVar[int]
    GEOHASH_PREFIX_FIELD_NUMBER: _ClassVar[int]
    PARTNER_USER_ID_FIELD_NUMBER: _ClassVar[int]
    HAS_BBOX_FIELD_NUMBER: _ClassVar[int]
    WEST_FIELD_NUMBER: _ClassVar[int]
    SOUTH_FIELD_NUMBER: _ClassVar[int]
    EAST_FIELD_NUMBER: _ClassVar[int]
    NORTH_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_ARCHIVED_FIELD_NUMBER: _ClassVar[int]
    WITH_SHARED_ALBUMS_FIELD_NUMBER: _ClassVar[int]
    query: str
    library_ids: _containers.RepeatedScalarFieldContainer[str]
    media_type: PhotoMediaType
    person_ids: _containers.RepeatedScalarFieldContainer[str]
    album_id: str
    make: str
    model: str
    lens_model: str
    country: str
    state: str
    city: str
    tag: str
    taken_after: _timestamp_pb2.Timestamp
    taken_before: _timestamp_pb2.Timestamp
    favorite_only: bool
    has_location_only: bool
    live_photo_only: bool
    motion_photo_only: bool
    hdr_only: bool
    panorama_only: bool
    min_rating: int
    with_partners: bool
    order_asc: bool
    limit: int
    offset: int
    order_by: str
    tag_id: str
    not_in_album: bool
    without_location: bool
    min_file_size: int
    offline_only: bool
    geohash_prefix: str
    partner_user_id: str
    has_bbox: bool
    west: float
    south: float
    east: float
    north: float
    include_archived: bool
    with_shared_albums: bool
    def __init__(self, query: _Optional[str] = ..., library_ids: _Optional[_Iterable[str]] = ..., media_type: _Optional[_Union[PhotoMediaType, str]] = ..., person_ids: _Optional[_Iterable[str]] = ..., album_id: _Optional[str] = ..., make: _Optional[str] = ..., model: _Optional[str] = ..., lens_model: _Optional[str] = ..., country: _Optional[str] = ..., state: _Optional[str] = ..., city: _Optional[str] = ..., tag: _Optional[str] = ..., taken_after: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., taken_before: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., favorite_only: _Optional[bool] = ..., has_location_only: _Optional[bool] = ..., live_photo_only: _Optional[bool] = ..., motion_photo_only: _Optional[bool] = ..., hdr_only: _Optional[bool] = ..., panorama_only: _Optional[bool] = ..., min_rating: _Optional[int] = ..., with_partners: _Optional[bool] = ..., order_asc: _Optional[bool] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ..., order_by: _Optional[str] = ..., tag_id: _Optional[str] = ..., not_in_album: _Optional[bool] = ..., without_location: _Optional[bool] = ..., min_file_size: _Optional[int] = ..., offline_only: _Optional[bool] = ..., geohash_prefix: _Optional[str] = ..., partner_user_id: _Optional[str] = ..., has_bbox: _Optional[bool] = ..., west: _Optional[float] = ..., south: _Optional[float] = ..., east: _Optional[float] = ..., north: _Optional[float] = ..., include_archived: _Optional[bool] = ..., with_shared_albums: _Optional[bool] = ...) -> None: ...

class SearchPhotosResponse(_message.Message):
    __slots__ = ("assets", "total", "used_semantic")
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    USED_SEMANTIC_FIELD_NUMBER: _ClassVar[int]
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    total: int
    used_semantic: bool
    def __init__(self, assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ..., total: _Optional[int] = ..., used_semantic: _Optional[bool] = ...) -> None: ...

class SearchSimilarRequest(_message.Message):
    __slots__ = ("item_id", "limit", "with_partners")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    limit: int
    with_partners: bool
    def __init__(self, item_id: _Optional[str] = ..., limit: _Optional[int] = ..., with_partners: _Optional[bool] = ...) -> None: ...

class SearchSimilarResponse(_message.Message):
    __slots__ = ("assets", "scores")
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    SCORES_FIELD_NUMBER: _ClassVar[int]
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    scores: _containers.RepeatedScalarFieldContainer[float]
    def __init__(self, assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ..., scores: _Optional[_Iterable[float]] = ...) -> None: ...

class GetSearchFiltersRequest(_message.Message):
    __slots__ = ("with_partners",)
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    with_partners: bool
    def __init__(self, with_partners: _Optional[bool] = ...) -> None: ...

class GetSearchFiltersResponse(_message.Message):
    __slots__ = ("makes", "models", "lenses", "countries", "cities", "years")
    MAKES_FIELD_NUMBER: _ClassVar[int]
    MODELS_FIELD_NUMBER: _ClassVar[int]
    LENSES_FIELD_NUMBER: _ClassVar[int]
    COUNTRIES_FIELD_NUMBER: _ClassVar[int]
    CITIES_FIELD_NUMBER: _ClassVar[int]
    YEARS_FIELD_NUMBER: _ClassVar[int]
    makes: _containers.RepeatedScalarFieldContainer[str]
    models: _containers.RepeatedScalarFieldContainer[str]
    lenses: _containers.RepeatedScalarFieldContainer[str]
    countries: _containers.RepeatedScalarFieldContainer[str]
    cities: _containers.RepeatedScalarFieldContainer[str]
    years: _containers.RepeatedScalarFieldContainer[int]
    def __init__(self, makes: _Optional[_Iterable[str]] = ..., models: _Optional[_Iterable[str]] = ..., lenses: _Optional[_Iterable[str]] = ..., countries: _Optional[_Iterable[str]] = ..., cities: _Optional[_Iterable[str]] = ..., years: _Optional[_Iterable[int]] = ...) -> None: ...

class PhotoFolder(_message.Message):
    __slots__ = ("item_id", "library_id", "library_name", "library_kind", "name", "path", "item_count", "cover_thumb_url", "cover_thumbhash")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_NAME_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    ITEM_COUNT_FIELD_NUMBER: _ClassVar[int]
    COVER_THUMB_URL_FIELD_NUMBER: _ClassVar[int]
    COVER_THUMBHASH_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    library_id: str
    library_name: str
    library_kind: str
    name: str
    path: str
    item_count: int
    cover_thumb_url: str
    cover_thumbhash: bytes
    def __init__(self, item_id: _Optional[str] = ..., library_id: _Optional[str] = ..., library_name: _Optional[str] = ..., library_kind: _Optional[str] = ..., name: _Optional[str] = ..., path: _Optional[str] = ..., item_count: _Optional[int] = ..., cover_thumb_url: _Optional[str] = ..., cover_thumbhash: _Optional[bytes] = ...) -> None: ...

class ListPhotoFoldersRequest(_message.Message):
    __slots__ = ("library_id", "parent_id")
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    PARENT_ID_FIELD_NUMBER: _ClassVar[int]
    library_id: str
    parent_id: str
    def __init__(self, library_id: _Optional[str] = ..., parent_id: _Optional[str] = ...) -> None: ...

class ListPhotoFoldersResponse(_message.Message):
    __slots__ = ("folders", "assets")
    FOLDERS_FIELD_NUMBER: _ClassVar[int]
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    folders: _containers.RepeatedCompositeFieldContainer[PhotoFolder]
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    def __init__(self, folders: _Optional[_Iterable[_Union[PhotoFolder, _Mapping]]] = ..., assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ...) -> None: ...

class PhotoTag(_message.Message):
    __slots__ = ("id", "name", "value", "parent_id", "color", "asset_count", "create_time")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    PARENT_ID_FIELD_NUMBER: _ClassVar[int]
    COLOR_FIELD_NUMBER: _ClassVar[int]
    ASSET_COUNT_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    value: str
    parent_id: str
    color: str
    asset_count: int
    create_time: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., value: _Optional[str] = ..., parent_id: _Optional[str] = ..., color: _Optional[str] = ..., asset_count: _Optional[int] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListTagsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListTagsResponse(_message.Message):
    __slots__ = ("tags",)
    TAGS_FIELD_NUMBER: _ClassVar[int]
    tags: _containers.RepeatedCompositeFieldContainer[PhotoTag]
    def __init__(self, tags: _Optional[_Iterable[_Union[PhotoTag, _Mapping]]] = ...) -> None: ...

class CreateTagRequest(_message.Message):
    __slots__ = ("value", "color")
    VALUE_FIELD_NUMBER: _ClassVar[int]
    COLOR_FIELD_NUMBER: _ClassVar[int]
    value: str
    color: str
    def __init__(self, value: _Optional[str] = ..., color: _Optional[str] = ...) -> None: ...

class CreateTagResponse(_message.Message):
    __slots__ = ("tag",)
    TAG_FIELD_NUMBER: _ClassVar[int]
    tag: PhotoTag
    def __init__(self, tag: _Optional[_Union[PhotoTag, _Mapping]] = ...) -> None: ...

class UpdateTagRequest(_message.Message):
    __slots__ = ("tag_id", "value", "set_value", "color", "set_color")
    TAG_ID_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    SET_VALUE_FIELD_NUMBER: _ClassVar[int]
    COLOR_FIELD_NUMBER: _ClassVar[int]
    SET_COLOR_FIELD_NUMBER: _ClassVar[int]
    tag_id: str
    value: str
    set_value: bool
    color: str
    set_color: bool
    def __init__(self, tag_id: _Optional[str] = ..., value: _Optional[str] = ..., set_value: _Optional[bool] = ..., color: _Optional[str] = ..., set_color: _Optional[bool] = ...) -> None: ...

class UpdateTagResponse(_message.Message):
    __slots__ = ("tag",)
    TAG_FIELD_NUMBER: _ClassVar[int]
    tag: PhotoTag
    def __init__(self, tag: _Optional[_Union[PhotoTag, _Mapping]] = ...) -> None: ...

class DeleteTagRequest(_message.Message):
    __slots__ = ("tag_id",)
    TAG_ID_FIELD_NUMBER: _ClassVar[int]
    tag_id: str
    def __init__(self, tag_id: _Optional[str] = ...) -> None: ...

class DeleteTagResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class TagAssetsRequest(_message.Message):
    __slots__ = ("tag_id", "item_ids")
    TAG_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    tag_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, tag_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class TagAssetsResponse(_message.Message):
    __slots__ = ("tagged",)
    TAGGED_FIELD_NUMBER: _ClassVar[int]
    tagged: int
    def __init__(self, tagged: _Optional[int] = ...) -> None: ...

class UntagAssetsRequest(_message.Message):
    __slots__ = ("tag_id", "item_ids")
    TAG_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    tag_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, tag_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class UntagAssetsResponse(_message.Message):
    __slots__ = ("untagged",)
    UNTAGGED_FIELD_NUMBER: _ClassVar[int]
    untagged: int
    def __init__(self, untagged: _Optional[int] = ...) -> None: ...

class CreateMemoryRequest(_message.Message):
    __slots__ = ("kind", "title", "subtitle", "memory_date", "item_ids", "saved")
    KIND_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    MEMORY_DATE_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    kind: PhotoMemoryKind
    title: str
    subtitle: str
    memory_date: _timestamp_pb2.Timestamp
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    saved: bool
    def __init__(self, kind: _Optional[_Union[PhotoMemoryKind, str]] = ..., title: _Optional[str] = ..., subtitle: _Optional[str] = ..., memory_date: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., item_ids: _Optional[_Iterable[str]] = ..., saved: _Optional[bool] = ...) -> None: ...

class CreateMemoryResponse(_message.Message):
    __slots__ = ("memory",)
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    memory: PhotoMemory
    def __init__(self, memory: _Optional[_Union[PhotoMemory, _Mapping]] = ...) -> None: ...

class DeleteMemoryRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteMemoryResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class UpdateMemoryAssetsRequest(_message.Message):
    __slots__ = ("id", "add_item_ids", "remove_item_ids")
    ID_FIELD_NUMBER: _ClassVar[int]
    ADD_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    REMOVE_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    id: str
    add_item_ids: _containers.RepeatedScalarFieldContainer[str]
    remove_item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., add_item_ids: _Optional[_Iterable[str]] = ..., remove_item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class UpdateMemoryAssetsResponse(_message.Message):
    __slots__ = ("memory",)
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    memory: PhotoMemory
    def __init__(self, memory: _Optional[_Union[PhotoMemory, _Mapping]] = ...) -> None: ...

class CalendarHeatmapDay(_message.Message):
    __slots__ = ("date", "count")
    DATE_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    date: str
    count: int
    def __init__(self, date: _Optional[str] = ..., count: _Optional[int] = ...) -> None: ...

class GetCalendarHeatmapRequest(_message.Message):
    __slots__ = ("after", "before")
    AFTER_FIELD_NUMBER: _ClassVar[int]
    BEFORE_FIELD_NUMBER: _ClassVar[int]
    after: _timestamp_pb2.Timestamp
    before: _timestamp_pb2.Timestamp
    def __init__(self, after: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., before: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetCalendarHeatmapResponse(_message.Message):
    __slots__ = ("days",)
    DAYS_FIELD_NUMBER: _ClassVar[int]
    days: _containers.RepeatedCompositeFieldContainer[CalendarHeatmapDay]
    def __init__(self, days: _Optional[_Iterable[_Union[CalendarHeatmapDay, _Mapping]]] = ...) -> None: ...

class ShiftAssetsTakenAtRequest(_message.Message):
    __slots__ = ("item_ids", "delta_minutes", "time_zone")
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    DELTA_MINUTES_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    delta_minutes: int
    time_zone: str
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ..., delta_minutes: _Optional[int] = ..., time_zone: _Optional[str] = ...) -> None: ...

class ShiftAssetsTakenAtResponse(_message.Message):
    __slots__ = ("updated",)
    UPDATED_FIELD_NUMBER: _ClassVar[int]
    updated: int
    def __init__(self, updated: _Optional[int] = ...) -> None: ...

class CopyAssetMetaRequest(_message.Message):
    __slots__ = ("source_item_id", "target_item_id", "copy_albums", "copy_favorite", "copy_shared_links", "copy_stack", "copy_tags")
    SOURCE_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    COPY_ALBUMS_FIELD_NUMBER: _ClassVar[int]
    COPY_FAVORITE_FIELD_NUMBER: _ClassVar[int]
    COPY_SHARED_LINKS_FIELD_NUMBER: _ClassVar[int]
    COPY_STACK_FIELD_NUMBER: _ClassVar[int]
    COPY_TAGS_FIELD_NUMBER: _ClassVar[int]
    source_item_id: str
    target_item_id: str
    copy_albums: bool
    copy_favorite: bool
    copy_shared_links: bool
    copy_stack: bool
    copy_tags: bool
    def __init__(self, source_item_id: _Optional[str] = ..., target_item_id: _Optional[str] = ..., copy_albums: _Optional[bool] = ..., copy_favorite: _Optional[bool] = ..., copy_shared_links: _Optional[bool] = ..., copy_stack: _Optional[bool] = ..., copy_tags: _Optional[bool] = ...) -> None: ...

class CopyAssetMetaResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RunAssetJobsRequest(_message.Message):
    __slots__ = ("item_ids", "job_kind")
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    JOB_KIND_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    job_kind: str
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ..., job_kind: _Optional[str] = ...) -> None: ...

class RunAssetJobsResponse(_message.Message):
    __slots__ = ("processed",)
    PROCESSED_FIELD_NUMBER: _ClassVar[int]
    processed: int
    def __init__(self, processed: _Optional[int] = ...) -> None: ...

class PhotoStackInfo(_message.Message):
    __slots__ = ("stack_id", "primary_item_id", "kind", "asset_count")
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ASSET_COUNT_FIELD_NUMBER: _ClassVar[int]
    stack_id: str
    primary_item_id: str
    kind: str
    asset_count: int
    def __init__(self, stack_id: _Optional[str] = ..., primary_item_id: _Optional[str] = ..., kind: _Optional[str] = ..., asset_count: _Optional[int] = ...) -> None: ...

class PhotoAlbumAssetDelta(_message.Message):
    __slots__ = ("album_id", "item_id", "position")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    item_id: str
    position: int
    def __init__(self, album_id: _Optional[str] = ..., item_id: _Optional[str] = ..., position: _Optional[int] = ...) -> None: ...

class ListStacksRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListStacksResponse(_message.Message):
    __slots__ = ("stacks",)
    STACKS_FIELD_NUMBER: _ClassVar[int]
    stacks: _containers.RepeatedCompositeFieldContainer[PhotoStackInfo]
    def __init__(self, stacks: _Optional[_Iterable[_Union[PhotoStackInfo, _Mapping]]] = ...) -> None: ...

class RemoveStackAssetRequest(_message.Message):
    __slots__ = ("stack_id", "item_id")
    STACK_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    stack_id: str
    item_id: str
    def __init__(self, stack_id: _Optional[str] = ..., item_id: _Optional[str] = ...) -> None: ...

class RemoveStackAssetResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class BulkUnstackRequest(_message.Message):
    __slots__ = ("stack_ids",)
    STACK_IDS_FIELD_NUMBER: _ClassVar[int]
    stack_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, stack_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class BulkUnstackResponse(_message.Message):
    __slots__ = ("removed",)
    REMOVED_FIELD_NUMBER: _ClassVar[int]
    removed: int
    def __init__(self, removed: _Optional[int] = ...) -> None: ...

class DismissDuplicateGroupRequest(_message.Message):
    __slots__ = ("group_id",)
    GROUP_ID_FIELD_NUMBER: _ClassVar[int]
    group_id: str
    def __init__(self, group_id: _Optional[str] = ...) -> None: ...

class DismissDuplicateGroupResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class DownloadArchivePart(_message.Message):
    __slots__ = ("item_ids", "total_bytes")
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    total_bytes: int
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ..., total_bytes: _Optional[int] = ...) -> None: ...

class GetDownloadInfoRequest(_message.Message):
    __slots__ = ("item_ids", "album_id", "archive_size_mb", "include_motion")
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ARCHIVE_SIZE_MB_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_MOTION_FIELD_NUMBER: _ClassVar[int]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    album_id: str
    archive_size_mb: int
    include_motion: bool
    def __init__(self, item_ids: _Optional[_Iterable[str]] = ..., album_id: _Optional[str] = ..., archive_size_mb: _Optional[int] = ..., include_motion: _Optional[bool] = ...) -> None: ...

class GetDownloadInfoResponse(_message.Message):
    __slots__ = ("total_bytes", "archives")
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    ARCHIVES_FIELD_NUMBER: _ClassVar[int]
    total_bytes: int
    archives: _containers.RepeatedCompositeFieldContainer[DownloadArchivePart]
    def __init__(self, total_bytes: _Optional[int] = ..., archives: _Optional[_Iterable[_Union[DownloadArchivePart, _Mapping]]] = ...) -> None: ...

class PhotoAssetMetadataEntry(_message.Message):
    __slots__ = ("item_id", "key", "value_json")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    VALUE_JSON_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    key: str
    value_json: str
    def __init__(self, item_id: _Optional[str] = ..., key: _Optional[str] = ..., value_json: _Optional[str] = ...) -> None: ...

class ListAssetMetadataRequest(_message.Message):
    __slots__ = ("item_id",)
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    def __init__(self, item_id: _Optional[str] = ...) -> None: ...

class ListAssetMetadataResponse(_message.Message):
    __slots__ = ("entries",)
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[PhotoAssetMetadataEntry]
    def __init__(self, entries: _Optional[_Iterable[_Union[PhotoAssetMetadataEntry, _Mapping]]] = ...) -> None: ...

class SetAssetMetadataRequest(_message.Message):
    __slots__ = ("item_id", "key", "value_json")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    VALUE_JSON_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    key: str
    value_json: str
    def __init__(self, item_id: _Optional[str] = ..., key: _Optional[str] = ..., value_json: _Optional[str] = ...) -> None: ...

class SetAssetMetadataResponse(_message.Message):
    __slots__ = ("entry",)
    ENTRY_FIELD_NUMBER: _ClassVar[int]
    entry: PhotoAssetMetadataEntry
    def __init__(self, entry: _Optional[_Union[PhotoAssetMetadataEntry, _Mapping]] = ...) -> None: ...

class DeleteAssetMetadataRequest(_message.Message):
    __slots__ = ("item_id", "key")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    key: str
    def __init__(self, item_id: _Optional[str] = ..., key: _Optional[str] = ...) -> None: ...

class DeleteAssetMetadataResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PhotoUserSettings(_message.Message):
    __slots__ = ("quota_bytes", "used_bytes", "storage_label", "memories_enabled", "memory_slide_ms", "archive_split_mb", "include_motion_in_download", "hover_play_live", "show_original_in_lightbox", "confirm_permanent_delete", "people_min_faces", "has_pin")
    QUOTA_BYTES_FIELD_NUMBER: _ClassVar[int]
    USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    STORAGE_LABEL_FIELD_NUMBER: _ClassVar[int]
    MEMORIES_ENABLED_FIELD_NUMBER: _ClassVar[int]
    MEMORY_SLIDE_MS_FIELD_NUMBER: _ClassVar[int]
    ARCHIVE_SPLIT_MB_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_MOTION_IN_DOWNLOAD_FIELD_NUMBER: _ClassVar[int]
    HOVER_PLAY_LIVE_FIELD_NUMBER: _ClassVar[int]
    SHOW_ORIGINAL_IN_LIGHTBOX_FIELD_NUMBER: _ClassVar[int]
    CONFIRM_PERMANENT_DELETE_FIELD_NUMBER: _ClassVar[int]
    PEOPLE_MIN_FACES_FIELD_NUMBER: _ClassVar[int]
    HAS_PIN_FIELD_NUMBER: _ClassVar[int]
    quota_bytes: int
    used_bytes: int
    storage_label: str
    memories_enabled: bool
    memory_slide_ms: int
    archive_split_mb: int
    include_motion_in_download: bool
    hover_play_live: bool
    show_original_in_lightbox: bool
    confirm_permanent_delete: bool
    people_min_faces: int
    has_pin: bool
    def __init__(self, quota_bytes: _Optional[int] = ..., used_bytes: _Optional[int] = ..., storage_label: _Optional[str] = ..., memories_enabled: _Optional[bool] = ..., memory_slide_ms: _Optional[int] = ..., archive_split_mb: _Optional[int] = ..., include_motion_in_download: _Optional[bool] = ..., hover_play_live: _Optional[bool] = ..., show_original_in_lightbox: _Optional[bool] = ..., confirm_permanent_delete: _Optional[bool] = ..., people_min_faces: _Optional[int] = ..., has_pin: _Optional[bool] = ...) -> None: ...

class GetPhotoUserSettingsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetPhotoUserSettingsResponse(_message.Message):
    __slots__ = ("settings",)
    SETTINGS_FIELD_NUMBER: _ClassVar[int]
    settings: PhotoUserSettings
    def __init__(self, settings: _Optional[_Union[PhotoUserSettings, _Mapping]] = ...) -> None: ...

class UpdatePhotoUserSettingsRequest(_message.Message):
    __slots__ = ("storage_label", "set_storage_label", "memories_enabled", "set_memories_enabled", "memory_slide_ms", "archive_split_mb", "include_motion_in_download", "set_include_motion_in_download", "hover_play_live", "set_hover_play_live", "show_original_in_lightbox", "set_show_original_in_lightbox", "confirm_permanent_delete", "set_confirm_permanent_delete", "people_min_faces")
    STORAGE_LABEL_FIELD_NUMBER: _ClassVar[int]
    SET_STORAGE_LABEL_FIELD_NUMBER: _ClassVar[int]
    MEMORIES_ENABLED_FIELD_NUMBER: _ClassVar[int]
    SET_MEMORIES_ENABLED_FIELD_NUMBER: _ClassVar[int]
    MEMORY_SLIDE_MS_FIELD_NUMBER: _ClassVar[int]
    ARCHIVE_SPLIT_MB_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_MOTION_IN_DOWNLOAD_FIELD_NUMBER: _ClassVar[int]
    SET_INCLUDE_MOTION_IN_DOWNLOAD_FIELD_NUMBER: _ClassVar[int]
    HOVER_PLAY_LIVE_FIELD_NUMBER: _ClassVar[int]
    SET_HOVER_PLAY_LIVE_FIELD_NUMBER: _ClassVar[int]
    SHOW_ORIGINAL_IN_LIGHTBOX_FIELD_NUMBER: _ClassVar[int]
    SET_SHOW_ORIGINAL_IN_LIGHTBOX_FIELD_NUMBER: _ClassVar[int]
    CONFIRM_PERMANENT_DELETE_FIELD_NUMBER: _ClassVar[int]
    SET_CONFIRM_PERMANENT_DELETE_FIELD_NUMBER: _ClassVar[int]
    PEOPLE_MIN_FACES_FIELD_NUMBER: _ClassVar[int]
    storage_label: str
    set_storage_label: bool
    memories_enabled: bool
    set_memories_enabled: bool
    memory_slide_ms: int
    archive_split_mb: int
    include_motion_in_download: bool
    set_include_motion_in_download: bool
    hover_play_live: bool
    set_hover_play_live: bool
    show_original_in_lightbox: bool
    set_show_original_in_lightbox: bool
    confirm_permanent_delete: bool
    set_confirm_permanent_delete: bool
    people_min_faces: int
    def __init__(self, storage_label: _Optional[str] = ..., set_storage_label: _Optional[bool] = ..., memories_enabled: _Optional[bool] = ..., set_memories_enabled: _Optional[bool] = ..., memory_slide_ms: _Optional[int] = ..., archive_split_mb: _Optional[int] = ..., include_motion_in_download: _Optional[bool] = ..., set_include_motion_in_download: _Optional[bool] = ..., hover_play_live: _Optional[bool] = ..., set_hover_play_live: _Optional[bool] = ..., show_original_in_lightbox: _Optional[bool] = ..., set_show_original_in_lightbox: _Optional[bool] = ..., confirm_permanent_delete: _Optional[bool] = ..., set_confirm_permanent_delete: _Optional[bool] = ..., people_min_faces: _Optional[int] = ...) -> None: ...

class UpdatePhotoUserSettingsResponse(_message.Message):
    __slots__ = ("settings",)
    SETTINGS_FIELD_NUMBER: _ClassVar[int]
    settings: PhotoUserSettings
    def __init__(self, settings: _Optional[_Union[PhotoUserSettings, _Mapping]] = ...) -> None: ...

class SetLockedFolderPinRequest(_message.Message):
    __slots__ = ("current_password", "new_pin", "clear_pin")
    CURRENT_PASSWORD_FIELD_NUMBER: _ClassVar[int]
    NEW_PIN_FIELD_NUMBER: _ClassVar[int]
    CLEAR_PIN_FIELD_NUMBER: _ClassVar[int]
    current_password: str
    new_pin: str
    clear_pin: bool
    def __init__(self, current_password: _Optional[str] = ..., new_pin: _Optional[str] = ..., clear_pin: _Optional[bool] = ...) -> None: ...

class SetLockedFolderPinResponse(_message.Message):
    __slots__ = ("has_pin",)
    HAS_PIN_FIELD_NUMBER: _ClassVar[int]
    has_pin: bool
    def __init__(self, has_pin: _Optional[bool] = ...) -> None: ...

class LeaveAlbumRequest(_message.Message):
    __slots__ = ("album_id",)
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    def __init__(self, album_id: _Optional[str] = ...) -> None: ...

class LeaveAlbumResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class AddAssetsToAlbumsRequest(_message.Message):
    __slots__ = ("album_ids", "item_ids")
    ALBUM_IDS_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    album_ids: _containers.RepeatedScalarFieldContainer[str]
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, album_ids: _Optional[_Iterable[str]] = ..., item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class AddAssetsToAlbumsResponse(_message.Message):
    __slots__ = ("added",)
    ADDED_FIELD_NUMBER: _ClassVar[int]
    added: int
    def __init__(self, added: _Optional[int] = ...) -> None: ...

class GetAlbumMapClustersRequest(_message.Message):
    __slots__ = ("album_id", "zoom")
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    ZOOM_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    zoom: int
    def __init__(self, album_id: _Optional[str] = ..., zoom: _Optional[int] = ...) -> None: ...

class GetAlbumMapClustersResponse(_message.Message):
    __slots__ = ("clusters",)
    CLUSTERS_FIELD_NUMBER: _ClassVar[int]
    clusters: _containers.RepeatedCompositeFieldContainer[MapCluster]
    def __init__(self, clusters: _Optional[_Iterable[_Union[MapCluster, _Mapping]]] = ...) -> None: ...

class GetAlbumStatsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetAlbumStatsResponse(_message.Message):
    __slots__ = ("owned", "shared", "not_shared")
    OWNED_FIELD_NUMBER: _ClassVar[int]
    SHARED_FIELD_NUMBER: _ClassVar[int]
    NOT_SHARED_FIELD_NUMBER: _ClassVar[int]
    owned: int
    shared: int
    not_shared: int
    def __init__(self, owned: _Optional[int] = ..., shared: _Optional[int] = ..., not_shared: _Optional[int] = ...) -> None: ...

class AlbumContribution(_message.Message):
    __slots__ = ("user_id", "user_name", "asset_count")
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    USER_NAME_FIELD_NUMBER: _ClassVar[int]
    ASSET_COUNT_FIELD_NUMBER: _ClassVar[int]
    user_id: str
    user_name: str
    asset_count: int
    def __init__(self, user_id: _Optional[str] = ..., user_name: _Optional[str] = ..., asset_count: _Optional[int] = ...) -> None: ...

class GetAlbumContributionsRequest(_message.Message):
    __slots__ = ("album_id",)
    ALBUM_ID_FIELD_NUMBER: _ClassVar[int]
    album_id: str
    def __init__(self, album_id: _Optional[str] = ...) -> None: ...

class GetAlbumContributionsResponse(_message.Message):
    __slots__ = ("contributions",)
    CONTRIBUTIONS_FIELD_NUMBER: _ClassVar[int]
    contributions: _containers.RepeatedCompositeFieldContainer[AlbumContribution]
    def __init__(self, contributions: _Optional[_Iterable[_Union[AlbumContribution, _Mapping]]] = ...) -> None: ...

class ListClosestPeopleRequest(_message.Message):
    __slots__ = ("person_id", "limit")
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    person_id: str
    limit: int
    def __init__(self, person_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListClosestPeopleResponse(_message.Message):
    __slots__ = ("people", "scores")
    PEOPLE_FIELD_NUMBER: _ClassVar[int]
    SCORES_FIELD_NUMBER: _ClassVar[int]
    people: _containers.RepeatedCompositeFieldContainer[PhotoPerson]
    scores: _containers.RepeatedScalarFieldContainer[float]
    def __init__(self, people: _Optional[_Iterable[_Union[PhotoPerson, _Mapping]]] = ..., scores: _Optional[_Iterable[float]] = ...) -> None: ...

class SharePersonRequest(_message.Message):
    __slots__ = ("person_id", "user_id")
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    person_id: str
    user_id: str
    def __init__(self, person_id: _Optional[str] = ..., user_id: _Optional[str] = ...) -> None: ...

class SharePersonResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class UnsharePersonRequest(_message.Message):
    __slots__ = ("person_id", "user_id")
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    person_id: str
    user_id: str
    def __init__(self, person_id: _Optional[str] = ..., user_id: _Optional[str] = ...) -> None: ...

class UnsharePersonResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PhotoClusterGroupMember(_message.Message):
    __slots__ = ("user_id", "user_name", "status")
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    USER_NAME_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    user_id: str
    user_name: str
    status: str
    def __init__(self, user_id: _Optional[str] = ..., user_name: _Optional[str] = ..., status: _Optional[str] = ...) -> None: ...

class PhotoClusterGroup(_message.Message):
    __slots__ = ("id", "name", "owner_id", "members")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    owner_id: str
    members: _containers.RepeatedCompositeFieldContainer[PhotoClusterGroupMember]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., owner_id: _Optional[str] = ..., members: _Optional[_Iterable[_Union[PhotoClusterGroupMember, _Mapping]]] = ...) -> None: ...

class ListClusterGroupsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListClusterGroupsResponse(_message.Message):
    __slots__ = ("groups",)
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    groups: _containers.RepeatedCompositeFieldContainer[PhotoClusterGroup]
    def __init__(self, groups: _Optional[_Iterable[_Union[PhotoClusterGroup, _Mapping]]] = ...) -> None: ...

class CreateClusterGroupRequest(_message.Message):
    __slots__ = ("name", "member_user_ids")
    NAME_FIELD_NUMBER: _ClassVar[int]
    MEMBER_USER_IDS_FIELD_NUMBER: _ClassVar[int]
    name: str
    member_user_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, name: _Optional[str] = ..., member_user_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class CreateClusterGroupResponse(_message.Message):
    __slots__ = ("group",)
    GROUP_FIELD_NUMBER: _ClassVar[int]
    group: PhotoClusterGroup
    def __init__(self, group: _Optional[_Union[PhotoClusterGroup, _Mapping]] = ...) -> None: ...

class JoinClusterGroupRequest(_message.Message):
    __slots__ = ("group_id",)
    GROUP_ID_FIELD_NUMBER: _ClassVar[int]
    group_id: str
    def __init__(self, group_id: _Optional[str] = ...) -> None: ...

class JoinClusterGroupResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class LeaveClusterGroupRequest(_message.Message):
    __slots__ = ("group_id",)
    GROUP_ID_FIELD_NUMBER: _ClassVar[int]
    group_id: str
    def __init__(self, group_id: _Optional[str] = ...) -> None: ...

class LeaveClusterGroupResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class AddSharedLinkAssetsRequest(_message.Message):
    __slots__ = ("link_id", "item_ids")
    LINK_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    link_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, link_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class AddSharedLinkAssetsResponse(_message.Message):
    __slots__ = ("link",)
    LINK_FIELD_NUMBER: _ClassVar[int]
    link: SharedLink
    def __init__(self, link: _Optional[_Union[SharedLink, _Mapping]] = ...) -> None: ...

class RemoveSharedLinkAssetsRequest(_message.Message):
    __slots__ = ("link_id", "item_ids")
    LINK_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    link_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, link_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class RemoveSharedLinkAssetsResponse(_message.Message):
    __slots__ = ("link",)
    LINK_FIELD_NUMBER: _ClassVar[int]
    link: SharedLink
    def __init__(self, link: _Optional[_Union[SharedLink, _Mapping]] = ...) -> None: ...

class GetRandomPhotosRequest(_message.Message):
    __slots__ = ("count", "with_partners", "favorite_only")
    COUNT_FIELD_NUMBER: _ClassVar[int]
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_ONLY_FIELD_NUMBER: _ClassVar[int]
    count: int
    with_partners: bool
    favorite_only: bool
    def __init__(self, count: _Optional[int] = ..., with_partners: _Optional[bool] = ..., favorite_only: _Optional[bool] = ...) -> None: ...

class GetRandomPhotosResponse(_message.Message):
    __slots__ = ("assets",)
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    def __init__(self, assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ...) -> None: ...

class ListLargeAssetsRequest(_message.Message):
    __slots__ = ("min_bytes", "media_type", "limit", "offset")
    MIN_BYTES_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    min_bytes: int
    media_type: PhotoMediaType
    limit: int
    offset: int
    def __init__(self, min_bytes: _Optional[int] = ..., media_type: _Optional[_Union[PhotoMediaType, str]] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListLargeAssetsResponse(_message.Message):
    __slots__ = ("assets", "total")
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    assets: _containers.RepeatedCompositeFieldContainer[PhotoAsset]
    total: int
    def __init__(self, assets: _Optional[_Iterable[_Union[PhotoAsset, _Mapping]]] = ..., total: _Optional[int] = ...) -> None: ...

class PhotoPlace(_message.Message):
    __slots__ = ("city", "state", "country", "count", "cover_item_id", "cover_thumb_url", "cover_thumbhash")
    CITY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    COUNTRY_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    COVER_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    COVER_THUMB_URL_FIELD_NUMBER: _ClassVar[int]
    COVER_THUMBHASH_FIELD_NUMBER: _ClassVar[int]
    city: str
    state: str
    country: str
    count: int
    cover_item_id: str
    cover_thumb_url: str
    cover_thumbhash: bytes
    def __init__(self, city: _Optional[str] = ..., state: _Optional[str] = ..., country: _Optional[str] = ..., count: _Optional[int] = ..., cover_item_id: _Optional[str] = ..., cover_thumb_url: _Optional[str] = ..., cover_thumbhash: _Optional[bytes] = ...) -> None: ...

class ListPlacesRequest(_message.Message):
    __slots__ = ("with_partners",)
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    with_partners: bool
    def __init__(self, with_partners: _Optional[bool] = ...) -> None: ...

class ListPlacesResponse(_message.Message):
    __slots__ = ("places",)
    PLACES_FIELD_NUMBER: _ClassVar[int]
    places: _containers.RepeatedCompositeFieldContainer[PhotoPlace]
    def __init__(self, places: _Optional[_Iterable[_Union[PhotoPlace, _Mapping]]] = ...) -> None: ...

class ReverseGeocodeRequest(_message.Message):
    __slots__ = ("latitude", "longitude", "language")
    LATITUDE_FIELD_NUMBER: _ClassVar[int]
    LONGITUDE_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    latitude: float
    longitude: float
    language: str
    def __init__(self, latitude: _Optional[float] = ..., longitude: _Optional[float] = ..., language: _Optional[str] = ...) -> None: ...

class ReverseGeocodeResponse(_message.Message):
    __slots__ = ("city", "state", "country", "found")
    CITY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    COUNTRY_FIELD_NUMBER: _ClassVar[int]
    FOUND_FIELD_NUMBER: _ClassVar[int]
    city: str
    state: str
    country: str
    found: bool
    def __init__(self, city: _Optional[str] = ..., state: _Optional[str] = ..., country: _Optional[str] = ..., found: _Optional[bool] = ...) -> None: ...

class PhotoWorkflow(_message.Message):
    __slots__ = ("id", "name", "description", "enabled", "trigger", "filters_json", "actions_json", "create_time", "update_time")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_FIELD_NUMBER: _ClassVar[int]
    FILTERS_JSON_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_JSON_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    UPDATE_TIME_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    enabled: bool
    trigger: str
    filters_json: str
    actions_json: str
    create_time: _timestamp_pb2.Timestamp
    update_time: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., enabled: _Optional[bool] = ..., trigger: _Optional[str] = ..., filters_json: _Optional[str] = ..., actions_json: _Optional[str] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., update_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class PhotoWorkflowLog(_message.Message):
    __slots__ = ("id", "workflow_id", "item_id", "status", "message", "create_time")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    id: str
    workflow_id: str
    item_id: str
    status: str
    message: str
    create_time: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., workflow_id: _Optional[str] = ..., item_id: _Optional[str] = ..., status: _Optional[str] = ..., message: _Optional[str] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListWorkflowsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListWorkflowsResponse(_message.Message):
    __slots__ = ("workflows",)
    WORKFLOWS_FIELD_NUMBER: _ClassVar[int]
    workflows: _containers.RepeatedCompositeFieldContainer[PhotoWorkflow]
    def __init__(self, workflows: _Optional[_Iterable[_Union[PhotoWorkflow, _Mapping]]] = ...) -> None: ...

class CreateWorkflowRequest(_message.Message):
    __slots__ = ("name", "description", "enabled", "trigger", "filters_json", "actions_json")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_FIELD_NUMBER: _ClassVar[int]
    FILTERS_JSON_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_JSON_FIELD_NUMBER: _ClassVar[int]
    name: str
    description: str
    enabled: bool
    trigger: str
    filters_json: str
    actions_json: str
    def __init__(self, name: _Optional[str] = ..., description: _Optional[str] = ..., enabled: _Optional[bool] = ..., trigger: _Optional[str] = ..., filters_json: _Optional[str] = ..., actions_json: _Optional[str] = ...) -> None: ...

class CreateWorkflowResponse(_message.Message):
    __slots__ = ("workflow",)
    WORKFLOW_FIELD_NUMBER: _ClassVar[int]
    workflow: PhotoWorkflow
    def __init__(self, workflow: _Optional[_Union[PhotoWorkflow, _Mapping]] = ...) -> None: ...

class UpdateWorkflowRequest(_message.Message):
    __slots__ = ("workflow_id", "name", "description", "enabled", "set_enabled", "trigger", "filters_json", "actions_json")
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    SET_ENABLED_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_FIELD_NUMBER: _ClassVar[int]
    FILTERS_JSON_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_JSON_FIELD_NUMBER: _ClassVar[int]
    workflow_id: str
    name: str
    description: str
    enabled: bool
    set_enabled: bool
    trigger: str
    filters_json: str
    actions_json: str
    def __init__(self, workflow_id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., enabled: _Optional[bool] = ..., set_enabled: _Optional[bool] = ..., trigger: _Optional[str] = ..., filters_json: _Optional[str] = ..., actions_json: _Optional[str] = ...) -> None: ...

class UpdateWorkflowResponse(_message.Message):
    __slots__ = ("workflow",)
    WORKFLOW_FIELD_NUMBER: _ClassVar[int]
    workflow: PhotoWorkflow
    def __init__(self, workflow: _Optional[_Union[PhotoWorkflow, _Mapping]] = ...) -> None: ...

class DeleteWorkflowRequest(_message.Message):
    __slots__ = ("workflow_id",)
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    workflow_id: str
    def __init__(self, workflow_id: _Optional[str] = ...) -> None: ...

class DeleteWorkflowResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RunWorkflowRequest(_message.Message):
    __slots__ = ("workflow_id", "item_ids")
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    workflow_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, workflow_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class RunWorkflowResponse(_message.Message):
    __slots__ = ("matched", "executed")
    MATCHED_FIELD_NUMBER: _ClassVar[int]
    EXECUTED_FIELD_NUMBER: _ClassVar[int]
    matched: int
    executed: int
    def __init__(self, matched: _Optional[int] = ..., executed: _Optional[int] = ...) -> None: ...

class ListWorkflowLogsRequest(_message.Message):
    __slots__ = ("workflow_id", "limit")
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    workflow_id: str
    limit: int
    def __init__(self, workflow_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListWorkflowLogsResponse(_message.Message):
    __slots__ = ("logs",)
    LOGS_FIELD_NUMBER: _ClassVar[int]
    logs: _containers.RepeatedCompositeFieldContainer[PhotoWorkflowLog]
    def __init__(self, logs: _Optional[_Iterable[_Union[PhotoWorkflowLog, _Mapping]]] = ...) -> None: ...

class PreviewStorageTemplateRequest(_message.Message):
    __slots__ = ("template", "storage_label", "album_name")
    TEMPLATE_FIELD_NUMBER: _ClassVar[int]
    STORAGE_LABEL_FIELD_NUMBER: _ClassVar[int]
    ALBUM_NAME_FIELD_NUMBER: _ClassVar[int]
    template: str
    storage_label: str
    album_name: str
    def __init__(self, template: _Optional[str] = ..., storage_label: _Optional[str] = ..., album_name: _Optional[str] = ...) -> None: ...

class PreviewStorageTemplateResponse(_message.Message):
    __slots__ = ("rendered_path", "valid", "error_message")
    RENDERED_PATH_FIELD_NUMBER: _ClassVar[int]
    VALID_FIELD_NUMBER: _ClassVar[int]
    ERROR_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    rendered_path: str
    valid: bool
    error_message: str
    def __init__(self, rendered_path: _Optional[str] = ..., valid: _Optional[bool] = ..., error_message: _Optional[str] = ...) -> None: ...

class RunStorageTemplateMigrationRequest(_message.Message):
    __slots__ = ("library_id", "dry_run")
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    library_id: str
    dry_run: bool
    def __init__(self, library_id: _Optional[str] = ..., dry_run: _Optional[bool] = ...) -> None: ...

class RunStorageTemplateMigrationResponse(_message.Message):
    __slots__ = ("scanned", "moved", "failed")
    SCANNED_FIELD_NUMBER: _ClassVar[int]
    MOVED_FIELD_NUMBER: _ClassVar[int]
    FAILED_FIELD_NUMBER: _ClassVar[int]
    scanned: int
    moved: int
    failed: int
    def __init__(self, scanned: _Optional[int] = ..., moved: _Optional[int] = ..., failed: _Optional[int] = ...) -> None: ...

class PhotoJobQueueStat(_message.Message):
    __slots__ = ("name", "total_assets", "missing_count")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TOTAL_ASSETS_FIELD_NUMBER: _ClassVar[int]
    MISSING_COUNT_FIELD_NUMBER: _ClassVar[int]
    name: str
    total_assets: int
    missing_count: int
    def __init__(self, name: _Optional[str] = ..., total_assets: _Optional[int] = ..., missing_count: _Optional[int] = ...) -> None: ...

class GetPhotoJobStatsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetPhotoJobStatsResponse(_message.Message):
    __slots__ = ("queues",)
    QUEUES_FIELD_NUMBER: _ClassVar[int]
    queues: _containers.RepeatedCompositeFieldContainer[PhotoJobQueueStat]
    def __init__(self, queues: _Optional[_Iterable[_Union[PhotoJobQueueStat, _Mapping]]] = ...) -> None: ...

class RunPhotoJobRequest(_message.Message):
    __slots__ = ("job_kind", "all")
    JOB_KIND_FIELD_NUMBER: _ClassVar[int]
    ALL_FIELD_NUMBER: _ClassVar[int]
    job_kind: str
    all: bool
    def __init__(self, job_kind: _Optional[str] = ..., all: _Optional[bool] = ...) -> None: ...

class RunPhotoJobResponse(_message.Message):
    __slots__ = ("processed",)
    PROCESSED_FIELD_NUMBER: _ClassVar[int]
    processed: int
    def __init__(self, processed: _Optional[int] = ...) -> None: ...

class PhotoIntegrityReport(_message.Message):
    __slots__ = ("id", "kind", "library_id", "item_id", "path", "expected_hash", "actual_hash", "file_size", "resolved", "create_time")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_HASH_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_HASH_FIELD_NUMBER: _ClassVar[int]
    FILE_SIZE_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    library_id: str
    item_id: str
    path: str
    expected_hash: str
    actual_hash: str
    file_size: int
    resolved: bool
    create_time: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., library_id: _Optional[str] = ..., item_id: _Optional[str] = ..., path: _Optional[str] = ..., expected_hash: _Optional[str] = ..., actual_hash: _Optional[str] = ..., file_size: _Optional[int] = ..., resolved: _Optional[bool] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RunIntegrityCheckRequest(_message.Message):
    __slots__ = ("kind", "library_id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    kind: str
    library_id: str
    def __init__(self, kind: _Optional[str] = ..., library_id: _Optional[str] = ...) -> None: ...

class RunIntegrityCheckResponse(_message.Message):
    __slots__ = ("untracked_count", "missing_count", "mismatch_count")
    UNTRACKED_COUNT_FIELD_NUMBER: _ClassVar[int]
    MISSING_COUNT_FIELD_NUMBER: _ClassVar[int]
    MISMATCH_COUNT_FIELD_NUMBER: _ClassVar[int]
    untracked_count: int
    missing_count: int
    mismatch_count: int
    def __init__(self, untracked_count: _Optional[int] = ..., missing_count: _Optional[int] = ..., mismatch_count: _Optional[int] = ...) -> None: ...

class ListIntegrityReportsRequest(_message.Message):
    __slots__ = ("kind", "include_resolved", "limit", "offset")
    KIND_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_RESOLVED_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    kind: str
    include_resolved: bool
    limit: int
    offset: int
    def __init__(self, kind: _Optional[str] = ..., include_resolved: _Optional[bool] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListIntegrityReportsResponse(_message.Message):
    __slots__ = ("reports", "total", "untracked_total", "missing_total", "mismatch_total")
    REPORTS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    UNTRACKED_TOTAL_FIELD_NUMBER: _ClassVar[int]
    MISSING_TOTAL_FIELD_NUMBER: _ClassVar[int]
    MISMATCH_TOTAL_FIELD_NUMBER: _ClassVar[int]
    reports: _containers.RepeatedCompositeFieldContainer[PhotoIntegrityReport]
    total: int
    untracked_total: int
    missing_total: int
    mismatch_total: int
    def __init__(self, reports: _Optional[_Iterable[_Union[PhotoIntegrityReport, _Mapping]]] = ..., total: _Optional[int] = ..., untracked_total: _Optional[int] = ..., missing_total: _Optional[int] = ..., mismatch_total: _Optional[int] = ...) -> None: ...

class ResolveIntegrityReportRequest(_message.Message):
    __slots__ = ("report_id", "action")
    REPORT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    report_id: str
    action: str
    def __init__(self, report_id: _Optional[str] = ..., action: _Optional[str] = ...) -> None: ...

class ResolveIntegrityReportResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class AdminUpdateUserPhotoQuotaRequest(_message.Message):
    __slots__ = ("user_id", "quota_bytes", "storage_label")
    USER_ID_FIELD_NUMBER: _ClassVar[int]
    QUOTA_BYTES_FIELD_NUMBER: _ClassVar[int]
    STORAGE_LABEL_FIELD_NUMBER: _ClassVar[int]
    user_id: str
    quota_bytes: int
    storage_label: str
    def __init__(self, user_id: _Optional[str] = ..., quota_bytes: _Optional[int] = ..., storage_label: _Optional[str] = ...) -> None: ...

class AdminUpdateUserPhotoQuotaResponse(_message.Message):
    __slots__ = ("settings",)
    SETTINGS_FIELD_NUMBER: _ClassVar[int]
    settings: PhotoUserSettings
    def __init__(self, settings: _Optional[_Union[PhotoUserSettings, _Mapping]] = ...) -> None: ...

class RestoreAllTrashRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RestoreAllTrashResponse(_message.Message):
    __slots__ = ("restored",)
    RESTORED_FIELD_NUMBER: _ClassVar[int]
    restored: int
    def __init__(self, restored: _Optional[int] = ...) -> None: ...

class PhotoAssetFile(_message.Message):
    __slots__ = ("kind", "filename", "size_bytes", "modified_at", "download_url")
    KIND_FIELD_NUMBER: _ClassVar[int]
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    MODIFIED_AT_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_URL_FIELD_NUMBER: _ClassVar[int]
    kind: str
    filename: str
    size_bytes: int
    modified_at: _timestamp_pb2.Timestamp
    download_url: str
    def __init__(self, kind: _Optional[str] = ..., filename: _Optional[str] = ..., size_bytes: _Optional[int] = ..., modified_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., download_url: _Optional[str] = ...) -> None: ...

class ListAssetFilesRequest(_message.Message):
    __slots__ = ("item_id", "locked_token")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LOCKED_TOKEN_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    locked_token: str
    def __init__(self, item_id: _Optional[str] = ..., locked_token: _Optional[str] = ...) -> None: ...

class ListAssetFilesResponse(_message.Message):
    __slots__ = ("files",)
    FILES_FIELD_NUMBER: _ClassVar[int]
    files: _containers.RepeatedCompositeFieldContainer[PhotoAssetFile]
    def __init__(self, files: _Optional[_Iterable[_Union[PhotoAssetFile, _Mapping]]] = ...) -> None: ...

class DeleteAssetFileRequest(_message.Message):
    __slots__ = ("item_id", "kind", "locked_token")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    LOCKED_TOKEN_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    kind: str
    locked_token: str
    def __init__(self, item_id: _Optional[str] = ..., kind: _Optional[str] = ..., locked_token: _Optional[str] = ...) -> None: ...

class DeleteAssetFileResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class DeletePersonRequest(_message.Message):
    __slots__ = ("person_id",)
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    person_id: str
    def __init__(self, person_id: _Optional[str] = ...) -> None: ...

class DeletePersonResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class DeletePeopleRequest(_message.Message):
    __slots__ = ("person_ids",)
    PERSON_IDS_FIELD_NUMBER: _ClassVar[int]
    person_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, person_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class DeletePeopleResponse(_message.Message):
    __slots__ = ("deleted",)
    DELETED_FIELD_NUMBER: _ClassVar[int]
    deleted: int
    def __init__(self, deleted: _Optional[int] = ...) -> None: ...

class BulkUpdatePeopleRequest(_message.Message):
    __slots__ = ("person_ids", "set_hidden", "hidden", "set_favorite", "favorite")
    PERSON_IDS_FIELD_NUMBER: _ClassVar[int]
    SET_HIDDEN_FIELD_NUMBER: _ClassVar[int]
    HIDDEN_FIELD_NUMBER: _ClassVar[int]
    SET_FAVORITE_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    person_ids: _containers.RepeatedScalarFieldContainer[str]
    set_hidden: bool
    hidden: bool
    set_favorite: bool
    favorite: bool
    def __init__(self, person_ids: _Optional[_Iterable[str]] = ..., set_hidden: _Optional[bool] = ..., hidden: _Optional[bool] = ..., set_favorite: _Optional[bool] = ..., favorite: _Optional[bool] = ...) -> None: ...

class BulkUpdatePeopleResponse(_message.Message):
    __slots__ = ("updated",)
    UPDATED_FIELD_NUMBER: _ClassVar[int]
    updated: int
    def __init__(self, updated: _Optional[int] = ...) -> None: ...

class ReassignFacesRequest(_message.Message):
    __slots__ = ("face_ids", "source_person_id", "item_ids", "target_person_id", "new_person_name", "detach")
    FACE_IDS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    TARGET_PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    NEW_PERSON_NAME_FIELD_NUMBER: _ClassVar[int]
    DETACH_FIELD_NUMBER: _ClassVar[int]
    face_ids: _containers.RepeatedScalarFieldContainer[str]
    source_person_id: str
    item_ids: _containers.RepeatedScalarFieldContainer[str]
    target_person_id: str
    new_person_name: str
    detach: bool
    def __init__(self, face_ids: _Optional[_Iterable[str]] = ..., source_person_id: _Optional[str] = ..., item_ids: _Optional[_Iterable[str]] = ..., target_person_id: _Optional[str] = ..., new_person_name: _Optional[str] = ..., detach: _Optional[bool] = ...) -> None: ...

class ReassignFacesResponse(_message.Message):
    __slots__ = ("reassigned", "person")
    REASSIGNED_FIELD_NUMBER: _ClassVar[int]
    PERSON_FIELD_NUMBER: _ClassVar[int]
    reassigned: int
    person: PhotoPerson
    def __init__(self, reassigned: _Optional[int] = ..., person: _Optional[_Union[PhotoPerson, _Mapping]] = ...) -> None: ...

class GetPersonStatsRequest(_message.Message):
    __slots__ = ("person_id",)
    PERSON_ID_FIELD_NUMBER: _ClassVar[int]
    person_id: str
    def __init__(self, person_id: _Optional[str] = ...) -> None: ...

class GetPersonStatsResponse(_message.Message):
    __slots__ = ("photo_count", "video_count", "total_count")
    PHOTO_COUNT_FIELD_NUMBER: _ClassVar[int]
    VIDEO_COUNT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    photo_count: int
    video_count: int
    total_count: int
    def __init__(self, photo_count: _Optional[int] = ..., video_count: _Optional[int] = ..., total_count: _Optional[int] = ...) -> None: ...

class BulkSharePeopleRequest(_message.Message):
    __slots__ = ("person_ids", "user_ids", "revoke")
    PERSON_IDS_FIELD_NUMBER: _ClassVar[int]
    USER_IDS_FIELD_NUMBER: _ClassVar[int]
    REVOKE_FIELD_NUMBER: _ClassVar[int]
    person_ids: _containers.RepeatedScalarFieldContainer[str]
    user_ids: _containers.RepeatedScalarFieldContainer[str]
    revoke: bool
    def __init__(self, person_ids: _Optional[_Iterable[str]] = ..., user_ids: _Optional[_Iterable[str]] = ..., revoke: _Optional[bool] = ...) -> None: ...

class BulkSharePeopleResponse(_message.Message):
    __slots__ = ("updated",)
    UPDATED_FIELD_NUMBER: _ClassVar[int]
    updated: int
    def __init__(self, updated: _Optional[int] = ...) -> None: ...

class GetSearchSuggestionsRequest(_message.Message):
    __slots__ = ("field", "prefix", "limit", "with_partners")
    FIELD_FIELD_NUMBER: _ClassVar[int]
    PREFIX_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    WITH_PARTNERS_FIELD_NUMBER: _ClassVar[int]
    field: str
    prefix: str
    limit: int
    with_partners: bool
    def __init__(self, field: _Optional[str] = ..., prefix: _Optional[str] = ..., limit: _Optional[int] = ..., with_partners: _Optional[bool] = ...) -> None: ...

class GetSearchSuggestionsResponse(_message.Message):
    __slots__ = ("values",)
    VALUES_FIELD_NUMBER: _ClassVar[int]
    values: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, values: _Optional[_Iterable[str]] = ...) -> None: ...

class GetSearchStatsRequest(_message.Message):
    __slots__ = ("filter",)
    FILTER_FIELD_NUMBER: _ClassVar[int]
    filter: SearchPhotosRequest
    def __init__(self, filter: _Optional[_Union[SearchPhotosRequest, _Mapping]] = ...) -> None: ...

class GetSearchStatsResponse(_message.Message):
    __slots__ = ("total", "photo_count", "video_count")
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    PHOTO_COUNT_FIELD_NUMBER: _ClassVar[int]
    VIDEO_COUNT_FIELD_NUMBER: _ClassVar[int]
    total: int
    photo_count: int
    video_count: int
    def __init__(self, total: _Optional[int] = ..., photo_count: _Optional[int] = ..., video_count: _Optional[int] = ...) -> None: ...

class DuplicateWorkflowRequest(_message.Message):
    __slots__ = ("workflow_id",)
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    workflow_id: str
    def __init__(self, workflow_id: _Optional[str] = ...) -> None: ...

class DuplicateWorkflowResponse(_message.Message):
    __slots__ = ("workflow",)
    WORKFLOW_FIELD_NUMBER: _ClassVar[int]
    workflow: PhotoWorkflow
    def __init__(self, workflow: _Optional[_Union[PhotoWorkflow, _Mapping]] = ...) -> None: ...

class PhotoWorkflowTemplate(_message.Message):
    __slots__ = ("key", "name", "description", "trigger", "filters_json", "actions_json")
    KEY_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_FIELD_NUMBER: _ClassVar[int]
    FILTERS_JSON_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_JSON_FIELD_NUMBER: _ClassVar[int]
    key: str
    name: str
    description: str
    trigger: str
    filters_json: str
    actions_json: str
    def __init__(self, key: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., trigger: _Optional[str] = ..., filters_json: _Optional[str] = ..., actions_json: _Optional[str] = ...) -> None: ...

class ListWorkflowTemplatesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListWorkflowTemplatesResponse(_message.Message):
    __slots__ = ("templates",)
    TEMPLATES_FIELD_NUMBER: _ClassVar[int]
    templates: _containers.RepeatedCompositeFieldContainer[PhotoWorkflowTemplate]
    def __init__(self, templates: _Optional[_Iterable[_Union[PhotoWorkflowTemplate, _Mapping]]] = ...) -> None: ...

class PhotoSystemConfig(_message.Message):
    __slots__ = ("thumbnail_size", "preview_size", "fullsize_size", "image_quality", "extract_raw_embed", "video_codec", "video_crf", "video_max_resolution", "video_hwaccel", "video_tone_mapping", "ml_clip_model", "ml_face_model", "ml_ocr_model", "ml_min_face_score", "ml_max_face_distance", "ml_default_min_faces", "ml_clip_min_score", "ml_ocr_max_resolution", "ml_model_ttl_seconds", "ml_prefer_hardware_ep", "trash_retention_days", "default_storage_template", "map_light_tile_url", "map_dark_tile_url")
    THUMBNAIL_SIZE_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_SIZE_FIELD_NUMBER: _ClassVar[int]
    FULLSIZE_SIZE_FIELD_NUMBER: _ClassVar[int]
    IMAGE_QUALITY_FIELD_NUMBER: _ClassVar[int]
    EXTRACT_RAW_EMBED_FIELD_NUMBER: _ClassVar[int]
    VIDEO_CODEC_FIELD_NUMBER: _ClassVar[int]
    VIDEO_CRF_FIELD_NUMBER: _ClassVar[int]
    VIDEO_MAX_RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    VIDEO_HWACCEL_FIELD_NUMBER: _ClassVar[int]
    VIDEO_TONE_MAPPING_FIELD_NUMBER: _ClassVar[int]
    ML_CLIP_MODEL_FIELD_NUMBER: _ClassVar[int]
    ML_FACE_MODEL_FIELD_NUMBER: _ClassVar[int]
    ML_OCR_MODEL_FIELD_NUMBER: _ClassVar[int]
    ML_MIN_FACE_SCORE_FIELD_NUMBER: _ClassVar[int]
    ML_MAX_FACE_DISTANCE_FIELD_NUMBER: _ClassVar[int]
    ML_DEFAULT_MIN_FACES_FIELD_NUMBER: _ClassVar[int]
    ML_CLIP_MIN_SCORE_FIELD_NUMBER: _ClassVar[int]
    ML_OCR_MAX_RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    ML_MODEL_TTL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    ML_PREFER_HARDWARE_EP_FIELD_NUMBER: _ClassVar[int]
    TRASH_RETENTION_DAYS_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_STORAGE_TEMPLATE_FIELD_NUMBER: _ClassVar[int]
    MAP_LIGHT_TILE_URL_FIELD_NUMBER: _ClassVar[int]
    MAP_DARK_TILE_URL_FIELD_NUMBER: _ClassVar[int]
    thumbnail_size: int
    preview_size: int
    fullsize_size: int
    image_quality: int
    extract_raw_embed: bool
    video_codec: str
    video_crf: int
    video_max_resolution: int
    video_hwaccel: bool
    video_tone_mapping: str
    ml_clip_model: str
    ml_face_model: str
    ml_ocr_model: str
    ml_min_face_score: float
    ml_max_face_distance: float
    ml_default_min_faces: int
    ml_clip_min_score: float
    ml_ocr_max_resolution: int
    ml_model_ttl_seconds: int
    ml_prefer_hardware_ep: bool
    trash_retention_days: int
    default_storage_template: str
    map_light_tile_url: str
    map_dark_tile_url: str
    def __init__(self, thumbnail_size: _Optional[int] = ..., preview_size: _Optional[int] = ..., fullsize_size: _Optional[int] = ..., image_quality: _Optional[int] = ..., extract_raw_embed: _Optional[bool] = ..., video_codec: _Optional[str] = ..., video_crf: _Optional[int] = ..., video_max_resolution: _Optional[int] = ..., video_hwaccel: _Optional[bool] = ..., video_tone_mapping: _Optional[str] = ..., ml_clip_model: _Optional[str] = ..., ml_face_model: _Optional[str] = ..., ml_ocr_model: _Optional[str] = ..., ml_min_face_score: _Optional[float] = ..., ml_max_face_distance: _Optional[float] = ..., ml_default_min_faces: _Optional[int] = ..., ml_clip_min_score: _Optional[float] = ..., ml_ocr_max_resolution: _Optional[int] = ..., ml_model_ttl_seconds: _Optional[int] = ..., ml_prefer_hardware_ep: _Optional[bool] = ..., trash_retention_days: _Optional[int] = ..., default_storage_template: _Optional[str] = ..., map_light_tile_url: _Optional[str] = ..., map_dark_tile_url: _Optional[str] = ...) -> None: ...

class GetPhotoSystemConfigRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetPhotoSystemConfigResponse(_message.Message):
    __slots__ = ("config",)
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    config: PhotoSystemConfig
    def __init__(self, config: _Optional[_Union[PhotoSystemConfig, _Mapping]] = ...) -> None: ...

class UpdatePhotoSystemConfigRequest(_message.Message):
    __slots__ = ("config",)
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    config: PhotoSystemConfig
    def __init__(self, config: _Optional[_Union[PhotoSystemConfig, _Mapping]] = ...) -> None: ...

class UpdatePhotoSystemConfigResponse(_message.Message):
    __slots__ = ("config",)
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    config: PhotoSystemConfig
    def __init__(self, config: _Optional[_Union[PhotoSystemConfig, _Mapping]] = ...) -> None: ...

class PhotoFailedJob(_message.Message):
    __slots__ = ("id", "queue", "item_id", "error_message", "failed_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    QUEUE_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ERROR_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    FAILED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    queue: str
    item_id: str
    error_message: str
    failed_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., queue: _Optional[str] = ..., item_id: _Optional[str] = ..., error_message: _Optional[str] = ..., failed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class PhotoQueueStatus(_message.Message):
    __slots__ = ("name", "waiting", "active", "completed", "failed", "paused", "concurrency", "recent_failures")
    NAME_FIELD_NUMBER: _ClassVar[int]
    WAITING_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    FAILED_FIELD_NUMBER: _ClassVar[int]
    PAUSED_FIELD_NUMBER: _ClassVar[int]
    CONCURRENCY_FIELD_NUMBER: _ClassVar[int]
    RECENT_FAILURES_FIELD_NUMBER: _ClassVar[int]
    name: str
    waiting: int
    active: int
    completed: int
    failed: int
    paused: bool
    concurrency: int
    recent_failures: _containers.RepeatedCompositeFieldContainer[PhotoFailedJob]
    def __init__(self, name: _Optional[str] = ..., waiting: _Optional[int] = ..., active: _Optional[int] = ..., completed: _Optional[int] = ..., failed: _Optional[int] = ..., paused: _Optional[bool] = ..., concurrency: _Optional[int] = ..., recent_failures: _Optional[_Iterable[_Union[PhotoFailedJob, _Mapping]]] = ...) -> None: ...

class GetPhotoQueuesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetPhotoQueuesResponse(_message.Message):
    __slots__ = ("queues",)
    QUEUES_FIELD_NUMBER: _ClassVar[int]
    queues: _containers.RepeatedCompositeFieldContainer[PhotoQueueStatus]
    def __init__(self, queues: _Optional[_Iterable[_Union[PhotoQueueStatus, _Mapping]]] = ...) -> None: ...

class UpdatePhotoQueueRequest(_message.Message):
    __slots__ = ("name", "set_paused", "paused", "concurrency")
    NAME_FIELD_NUMBER: _ClassVar[int]
    SET_PAUSED_FIELD_NUMBER: _ClassVar[int]
    PAUSED_FIELD_NUMBER: _ClassVar[int]
    CONCURRENCY_FIELD_NUMBER: _ClassVar[int]
    name: str
    set_paused: bool
    paused: bool
    concurrency: int
    def __init__(self, name: _Optional[str] = ..., set_paused: _Optional[bool] = ..., paused: _Optional[bool] = ..., concurrency: _Optional[int] = ...) -> None: ...

class UpdatePhotoQueueResponse(_message.Message):
    __slots__ = ("queue",)
    QUEUE_FIELD_NUMBER: _ClassVar[int]
    queue: PhotoQueueStatus
    def __init__(self, queue: _Optional[_Union[PhotoQueueStatus, _Mapping]] = ...) -> None: ...

class EmptyPhotoQueueRequest(_message.Message):
    __slots__ = ("name",)
    NAME_FIELD_NUMBER: _ClassVar[int]
    name: str
    def __init__(self, name: _Optional[str] = ...) -> None: ...

class EmptyPhotoQueueResponse(_message.Message):
    __slots__ = ("cleared",)
    CLEARED_FIELD_NUMBER: _ClassVar[int]
    cleared: int
    def __init__(self, cleared: _Optional[int] = ...) -> None: ...

class ValidatePhotoLibraryPathsRequest(_message.Message):
    __slots__ = ("paths", "exclusion_patterns")
    PATHS_FIELD_NUMBER: _ClassVar[int]
    EXCLUSION_PATTERNS_FIELD_NUMBER: _ClassVar[int]
    paths: _containers.RepeatedScalarFieldContainer[str]
    exclusion_patterns: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, paths: _Optional[_Iterable[str]] = ..., exclusion_patterns: _Optional[_Iterable[str]] = ...) -> None: ...

class PhotoLibraryPathValidation(_message.Message):
    __slots__ = ("path", "valid", "message", "sample_files")
    PATH_FIELD_NUMBER: _ClassVar[int]
    VALID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_FILES_FIELD_NUMBER: _ClassVar[int]
    path: str
    valid: bool
    message: str
    sample_files: int
    def __init__(self, path: _Optional[str] = ..., valid: _Optional[bool] = ..., message: _Optional[str] = ..., sample_files: _Optional[int] = ...) -> None: ...

class ValidatePhotoLibraryPathsResponse(_message.Message):
    __slots__ = ("results", "invalid_patterns")
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    INVALID_PATTERNS_FIELD_NUMBER: _ClassVar[int]
    results: _containers.RepeatedCompositeFieldContainer[PhotoLibraryPathValidation]
    invalid_patterns: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, results: _Optional[_Iterable[_Union[PhotoLibraryPathValidation, _Mapping]]] = ..., invalid_patterns: _Optional[_Iterable[str]] = ...) -> None: ...

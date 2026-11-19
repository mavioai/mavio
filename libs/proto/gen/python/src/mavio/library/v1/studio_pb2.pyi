import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from mavio.library.v1 import item_pb2 as _item_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class StudioKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    STUDIO_KIND_UNSPECIFIED: _ClassVar[StudioKind]
    STUDIO_KIND_STUDIO: _ClassVar[StudioKind]
    STUDIO_KIND_NETWORK: _ClassVar[StudioKind]
    STUDIO_KIND_MAKER: _ClassVar[StudioKind]
    STUDIO_KIND_LABEL: _ClassVar[StudioKind]
STUDIO_KIND_UNSPECIFIED: StudioKind
STUDIO_KIND_STUDIO: StudioKind
STUDIO_KIND_NETWORK: StudioKind
STUDIO_KIND_MAKER: StudioKind
STUDIO_KIND_LABEL: StudioKind

class Studio(_message.Message):
    __slots__ = ("id", "kind", "name", "original_name", "aliases", "external_ids", "images", "create_time", "item_count")
    class ExternalIdsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_NAME_FIELD_NUMBER: _ClassVar[int]
    ALIASES_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_IDS_FIELD_NUMBER: _ClassVar[int]
    IMAGES_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    ITEM_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: StudioKind
    name: str
    original_name: str
    aliases: _containers.RepeatedScalarFieldContainer[str]
    external_ids: _containers.ScalarMap[str, str]
    images: _containers.RepeatedCompositeFieldContainer[_item_pb2.Image]
    create_time: _timestamp_pb2.Timestamp
    item_count: int
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[StudioKind, str]] = ..., name: _Optional[str] = ..., original_name: _Optional[str] = ..., aliases: _Optional[_Iterable[str]] = ..., external_ids: _Optional[_Mapping[str, str]] = ..., images: _Optional[_Iterable[_Union[_item_pb2.Image, _Mapping]]] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., item_count: _Optional[int] = ...) -> None: ...

class ListStudiosRequest(_message.Message):
    __slots__ = ("kinds", "search", "limit", "offset")
    KINDS_FIELD_NUMBER: _ClassVar[int]
    SEARCH_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    kinds: _containers.RepeatedScalarFieldContainer[StudioKind]
    search: str
    limit: int
    offset: int
    def __init__(self, kinds: _Optional[_Iterable[_Union[StudioKind, str]]] = ..., search: _Optional[str] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListStudiosResponse(_message.Message):
    __slots__ = ("studios", "total")
    STUDIOS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    studios: _containers.RepeatedCompositeFieldContainer[Studio]
    total: int
    def __init__(self, studios: _Optional[_Iterable[_Union[Studio, _Mapping]]] = ..., total: _Optional[int] = ...) -> None: ...

class GetStudioRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetStudioResponse(_message.Message):
    __slots__ = ("studio",)
    STUDIO_FIELD_NUMBER: _ClassVar[int]
    studio: Studio
    def __init__(self, studio: _Optional[_Union[Studio, _Mapping]] = ...) -> None: ...

class UpdateStudioRequest(_message.Message):
    __slots__ = ("studio",)
    STUDIO_FIELD_NUMBER: _ClassVar[int]
    studio: Studio
    def __init__(self, studio: _Optional[_Union[Studio, _Mapping]] = ...) -> None: ...

class UpdateStudioResponse(_message.Message):
    __slots__ = ("studio",)
    STUDIO_FIELD_NUMBER: _ClassVar[int]
    studio: Studio
    def __init__(self, studio: _Optional[_Union[Studio, _Mapping]] = ...) -> None: ...

class MergeStudiosRequest(_message.Message):
    __slots__ = ("source_id", "target_id")
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    source_id: str
    target_id: str
    def __init__(self, source_id: _Optional[str] = ..., target_id: _Optional[str] = ...) -> None: ...

class MergeStudiosResponse(_message.Message):
    __slots__ = ("studio",)
    STUDIO_FIELD_NUMBER: _ClassVar[int]
    studio: Studio
    def __init__(self, studio: _Optional[_Union[Studio, _Mapping]] = ...) -> None: ...

class DeleteStudioRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteStudioResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

from mavio.plugin.v1 import metadata_pb2 as _metadata_pb2
from mavio.plugin.v1 import settings_pb2 as _settings_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListSubject(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LIST_SUBJECT_UNSPECIFIED: _ClassVar[ListSubject]
    LIST_SUBJECT_NONE: _ClassVar[ListSubject]
    LIST_SUBJECT_PERSON: _ClassVar[ListSubject]
    LIST_SUBJECT_STUDIO: _ClassVar[ListSubject]
    LIST_SUBJECT_COLLECTION: _ClassVar[ListSubject]
LIST_SUBJECT_UNSPECIFIED: ListSubject
LIST_SUBJECT_NONE: ListSubject
LIST_SUBJECT_PERSON: ListSubject
LIST_SUBJECT_STUDIO: ListSubject
LIST_SUBJECT_COLLECTION: ListSubject

class ListSourcesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListSourcesResponse(_message.Message):
    __slots__ = ("sources",)
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    sources: _containers.RepeatedCompositeFieldContainer[ListSource]
    def __init__(self, sources: _Optional[_Iterable[_Union[ListSource, _Mapping]]] = ...) -> None: ...

class ListSource(_message.Message):
    __slots__ = ("id", "name", "description", "kinds", "subject", "subject_provider", "params")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    KINDS_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PARAMS_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    kinds: _containers.RepeatedScalarFieldContainer[_metadata_pb2.MediaKind]
    subject: ListSubject
    subject_provider: str
    params: _containers.RepeatedCompositeFieldContainer[_settings_pb2.SettingField]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., kinds: _Optional[_Iterable[_Union[_metadata_pb2.MediaKind, str]]] = ..., subject: _Optional[_Union[ListSubject, str]] = ..., subject_provider: _Optional[str] = ..., params: _Optional[_Iterable[_Union[_settings_pb2.SettingField, _Mapping]]] = ...) -> None: ...

class FetchListRequest(_message.Message):
    __slots__ = ("source", "params_json", "page", "language", "country")
    class ParamsJsonEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    PARAMS_JSON_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    COUNTRY_FIELD_NUMBER: _ClassVar[int]
    source: str
    params_json: _containers.ScalarMap[str, str]
    page: str
    language: str
    country: str
    def __init__(self, source: _Optional[str] = ..., params_json: _Optional[_Mapping[str, str]] = ..., page: _Optional[str] = ..., language: _Optional[str] = ..., country: _Optional[str] = ...) -> None: ...

class FetchListResponse(_message.Message):
    __slots__ = ("entries", "next_page")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[ListEntry]
    next_page: str
    def __init__(self, entries: _Optional[_Iterable[_Union[ListEntry, _Mapping]]] = ..., next_page: _Optional[str] = ...) -> None: ...

class ListEntry(_message.Message):
    __slots__ = ("kind", "name", "original_name", "year", "release_date", "external_ids", "image_url", "role")
    class ExternalIdsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_NAME_FIELD_NUMBER: _ClassVar[int]
    YEAR_FIELD_NUMBER: _ClassVar[int]
    RELEASE_DATE_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_IDS_FIELD_NUMBER: _ClassVar[int]
    IMAGE_URL_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    kind: _metadata_pb2.MediaKind
    name: str
    original_name: str
    year: int
    release_date: str
    external_ids: _containers.ScalarMap[str, str]
    image_url: str
    role: str
    def __init__(self, kind: _Optional[_Union[_metadata_pb2.MediaKind, str]] = ..., name: _Optional[str] = ..., original_name: _Optional[str] = ..., year: _Optional[int] = ..., release_date: _Optional[str] = ..., external_ids: _Optional[_Mapping[str, str]] = ..., image_url: _Optional[str] = ..., role: _Optional[str] = ...) -> None: ...

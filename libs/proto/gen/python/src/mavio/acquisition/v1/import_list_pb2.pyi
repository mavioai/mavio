import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from mavio.library.v1 import item_pb2 as _item_pb2
from mavio.plugin.v1 import list_pb2 as _list_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ImportListMonitor(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    IMPORT_LIST_MONITOR_UNSPECIFIED: _ClassVar[ImportListMonitor]
    IMPORT_LIST_MONITOR_NONE: _ClassVar[ImportListMonitor]
    IMPORT_LIST_MONITOR_WANTED: _ClassVar[ImportListMonitor]
IMPORT_LIST_MONITOR_UNSPECIFIED: ImportListMonitor
IMPORT_LIST_MONITOR_NONE: ImportListMonitor
IMPORT_LIST_MONITOR_WANTED: ImportListMonitor

class ImportListSource(_message.Message):
    __slots__ = ("plugin_id", "plugin_name", "source")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    plugin_name: str
    source: _list_pb2.ListSource
    def __init__(self, plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., source: _Optional[_Union[_list_pb2.ListSource, _Mapping]] = ...) -> None: ...

class ListImportListSourcesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListImportListSourcesResponse(_message.Message):
    __slots__ = ("sources",)
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    sources: _containers.RepeatedCompositeFieldContainer[ImportListSource]
    def __init__(self, sources: _Optional[_Iterable[_Union[ImportListSource, _Mapping]]] = ...) -> None: ...

class ImportList(_message.Message):
    __slots__ = ("id", "kind", "name", "plugin_id", "source", "params_json", "subject_id", "library_id", "quality_profile_id", "tags", "monitor", "search_on_add", "after", "enabled", "last_sync_time", "last_error", "create_time")
    class ParamsJsonEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    PARAMS_JSON_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    QUALITY_PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    MONITOR_FIELD_NUMBER: _ClassVar[int]
    SEARCH_ON_ADD_FIELD_NUMBER: _ClassVar[int]
    AFTER_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    LAST_SYNC_TIME_FIELD_NUMBER: _ClassVar[int]
    LAST_ERROR_FIELD_NUMBER: _ClassVar[int]
    CREATE_TIME_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: _item_pb2.ItemKind
    name: str
    plugin_id: str
    source: str
    params_json: _containers.ScalarMap[str, str]
    subject_id: str
    library_id: str
    quality_profile_id: str
    tags: _containers.RepeatedScalarFieldContainer[str]
    monitor: ImportListMonitor
    search_on_add: bool
    after: _timestamp_pb2.Timestamp
    enabled: bool
    last_sync_time: _timestamp_pb2.Timestamp
    last_error: str
    create_time: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[_item_pb2.ItemKind, str]] = ..., name: _Optional[str] = ..., plugin_id: _Optional[str] = ..., source: _Optional[str] = ..., params_json: _Optional[_Mapping[str, str]] = ..., subject_id: _Optional[str] = ..., library_id: _Optional[str] = ..., quality_profile_id: _Optional[str] = ..., tags: _Optional[_Iterable[str]] = ..., monitor: _Optional[_Union[ImportListMonitor, str]] = ..., search_on_add: _Optional[bool] = ..., after: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., enabled: _Optional[bool] = ..., last_sync_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_error: _Optional[str] = ..., create_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListImportListsRequest(_message.Message):
    __slots__ = ("subject_id", "follows")
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    FOLLOWS_FIELD_NUMBER: _ClassVar[int]
    subject_id: str
    follows: bool
    def __init__(self, subject_id: _Optional[str] = ..., follows: _Optional[bool] = ...) -> None: ...

class ListImportListsResponse(_message.Message):
    __slots__ = ("import_lists",)
    IMPORT_LISTS_FIELD_NUMBER: _ClassVar[int]
    import_lists: _containers.RepeatedCompositeFieldContainer[ImportList]
    def __init__(self, import_lists: _Optional[_Iterable[_Union[ImportList, _Mapping]]] = ...) -> None: ...

class CreateImportListRequest(_message.Message):
    __slots__ = ("import_list",)
    IMPORT_LIST_FIELD_NUMBER: _ClassVar[int]
    import_list: ImportList
    def __init__(self, import_list: _Optional[_Union[ImportList, _Mapping]] = ...) -> None: ...

class CreateImportListResponse(_message.Message):
    __slots__ = ("import_list",)
    IMPORT_LIST_FIELD_NUMBER: _ClassVar[int]
    import_list: ImportList
    def __init__(self, import_list: _Optional[_Union[ImportList, _Mapping]] = ...) -> None: ...

class UpdateImportListRequest(_message.Message):
    __slots__ = ("import_list",)
    IMPORT_LIST_FIELD_NUMBER: _ClassVar[int]
    import_list: ImportList
    def __init__(self, import_list: _Optional[_Union[ImportList, _Mapping]] = ...) -> None: ...

class UpdateImportListResponse(_message.Message):
    __slots__ = ("import_list",)
    IMPORT_LIST_FIELD_NUMBER: _ClassVar[int]
    import_list: ImportList
    def __init__(self, import_list: _Optional[_Union[ImportList, _Mapping]] = ...) -> None: ...

class DeleteImportListRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteImportListResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SyncImportListRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class SyncImportListResponse(_message.Message):
    __slots__ = ("added",)
    ADDED_FIELD_NUMBER: _ClassVar[int]
    added: int
    def __init__(self, added: _Optional[int] = ...) -> None: ...

class FetchImportListPageRequest(_message.Message):
    __slots__ = ("plugin_id", "source", "params_json", "page")
    class ParamsJsonEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    PARAMS_JSON_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    source: str
    params_json: _containers.ScalarMap[str, str]
    page: str
    def __init__(self, plugin_id: _Optional[str] = ..., source: _Optional[str] = ..., params_json: _Optional[_Mapping[str, str]] = ..., page: _Optional[str] = ...) -> None: ...

class ImportListEntry(_message.Message):
    __slots__ = ("entry", "item_id", "wanted", "blocked")
    ENTRY_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    WANTED_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_FIELD_NUMBER: _ClassVar[int]
    entry: _list_pb2.ListEntry
    item_id: str
    wanted: bool
    blocked: bool
    def __init__(self, entry: _Optional[_Union[_list_pb2.ListEntry, _Mapping]] = ..., item_id: _Optional[str] = ..., wanted: _Optional[bool] = ..., blocked: _Optional[bool] = ...) -> None: ...

class FetchImportListPageResponse(_message.Message):
    __slots__ = ("entries", "next_page")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[ImportListEntry]
    next_page: str
    def __init__(self, entries: _Optional[_Iterable[_Union[ImportListEntry, _Mapping]]] = ..., next_page: _Optional[str] = ...) -> None: ...

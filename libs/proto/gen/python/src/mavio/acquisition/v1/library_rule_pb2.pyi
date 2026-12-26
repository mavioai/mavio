from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from mavio.library.v1 import item_pb2 as _item_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class LibraryRule(_message.Message):
    __slots__ = ("id", "name", "kind", "enabled", "languages", "countries", "genres", "year_from", "year_to", "library_id", "quality_profile_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    LANGUAGES_FIELD_NUMBER: _ClassVar[int]
    COUNTRIES_FIELD_NUMBER: _ClassVar[int]
    GENRES_FIELD_NUMBER: _ClassVar[int]
    YEAR_FROM_FIELD_NUMBER: _ClassVar[int]
    YEAR_TO_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    QUALITY_PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    kind: _item_pb2.ItemKind
    enabled: bool
    languages: _containers.RepeatedScalarFieldContainer[str]
    countries: _containers.RepeatedScalarFieldContainer[str]
    genres: _containers.RepeatedScalarFieldContainer[str]
    year_from: int
    year_to: int
    library_id: str
    quality_profile_id: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[_Union[_item_pb2.ItemKind, str]] = ..., enabled: _Optional[bool] = ..., languages: _Optional[_Iterable[str]] = ..., countries: _Optional[_Iterable[str]] = ..., genres: _Optional[_Iterable[str]] = ..., year_from: _Optional[int] = ..., year_to: _Optional[int] = ..., library_id: _Optional[str] = ..., quality_profile_id: _Optional[str] = ...) -> None: ...

class LibraryRulePreset(_message.Message):
    __slots__ = ("name", "kind", "languages", "countries", "genres")
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    LANGUAGES_FIELD_NUMBER: _ClassVar[int]
    COUNTRIES_FIELD_NUMBER: _ClassVar[int]
    GENRES_FIELD_NUMBER: _ClassVar[int]
    name: str
    kind: _item_pb2.ItemKind
    languages: _containers.RepeatedScalarFieldContainer[str]
    countries: _containers.RepeatedScalarFieldContainer[str]
    genres: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, name: _Optional[str] = ..., kind: _Optional[_Union[_item_pb2.ItemKind, str]] = ..., languages: _Optional[_Iterable[str]] = ..., countries: _Optional[_Iterable[str]] = ..., genres: _Optional[_Iterable[str]] = ...) -> None: ...

class ListLibraryRulesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListLibraryRulesResponse(_message.Message):
    __slots__ = ("rules", "presets")
    RULES_FIELD_NUMBER: _ClassVar[int]
    PRESETS_FIELD_NUMBER: _ClassVar[int]
    rules: _containers.RepeatedCompositeFieldContainer[LibraryRule]
    presets: _containers.RepeatedCompositeFieldContainer[LibraryRulePreset]
    def __init__(self, rules: _Optional[_Iterable[_Union[LibraryRule, _Mapping]]] = ..., presets: _Optional[_Iterable[_Union[LibraryRulePreset, _Mapping]]] = ...) -> None: ...

class CreateLibraryRuleRequest(_message.Message):
    __slots__ = ("rule",)
    RULE_FIELD_NUMBER: _ClassVar[int]
    rule: LibraryRule
    def __init__(self, rule: _Optional[_Union[LibraryRule, _Mapping]] = ...) -> None: ...

class CreateLibraryRuleResponse(_message.Message):
    __slots__ = ("rule",)
    RULE_FIELD_NUMBER: _ClassVar[int]
    rule: LibraryRule
    def __init__(self, rule: _Optional[_Union[LibraryRule, _Mapping]] = ...) -> None: ...

class UpdateLibraryRuleRequest(_message.Message):
    __slots__ = ("rule",)
    RULE_FIELD_NUMBER: _ClassVar[int]
    rule: LibraryRule
    def __init__(self, rule: _Optional[_Union[LibraryRule, _Mapping]] = ...) -> None: ...

class UpdateLibraryRuleResponse(_message.Message):
    __slots__ = ("rule",)
    RULE_FIELD_NUMBER: _ClassVar[int]
    rule: LibraryRule
    def __init__(self, rule: _Optional[_Union[LibraryRule, _Mapping]] = ...) -> None: ...

class DeleteLibraryRuleRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteLibraryRuleResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ReorderLibraryRulesRequest(_message.Message):
    __slots__ = ("kind", "ids")
    KIND_FIELD_NUMBER: _ClassVar[int]
    IDS_FIELD_NUMBER: _ClassVar[int]
    kind: _item_pb2.ItemKind
    ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, kind: _Optional[_Union[_item_pb2.ItemKind, str]] = ..., ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ReorderLibraryRulesResponse(_message.Message):
    __slots__ = ("rules",)
    RULES_FIELD_NUMBER: _ClassVar[int]
    rules: _containers.RepeatedCompositeFieldContainer[LibraryRule]
    def __init__(self, rules: _Optional[_Iterable[_Union[LibraryRule, _Mapping]]] = ...) -> None: ...

class MatchLibraryRuleRequest(_message.Message):
    __slots__ = ("kind", "tmdb_id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    TMDB_ID_FIELD_NUMBER: _ClassVar[int]
    kind: _item_pb2.ItemKind
    tmdb_id: int
    def __init__(self, kind: _Optional[_Union[_item_pb2.ItemKind, str]] = ..., tmdb_id: _Optional[int] = ...) -> None: ...

class MatchLibraryRuleResponse(_message.Message):
    __slots__ = ("rule_id", "library_id", "quality_profile_id")
    RULE_ID_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_ID_FIELD_NUMBER: _ClassVar[int]
    QUALITY_PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    rule_id: str
    library_id: str
    quality_profile_id: str
    def __init__(self, rule_id: _Optional[str] = ..., library_id: _Optional[str] = ..., quality_profile_id: _Optional[str] = ...) -> None: ...

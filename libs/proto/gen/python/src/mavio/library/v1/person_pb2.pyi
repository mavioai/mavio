from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from mavio.library.v1 import item_pb2 as _item_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class UpdatePersonRequest(_message.Message):
    __slots__ = ("id", "name", "overview", "gender", "aliases", "external_ids")
    class ExternalIdsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    OVERVIEW_FIELD_NUMBER: _ClassVar[int]
    GENDER_FIELD_NUMBER: _ClassVar[int]
    ALIASES_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_IDS_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    overview: str
    gender: _item_pb2.Gender
    aliases: _containers.RepeatedCompositeFieldContainer[_item_pb2.PersonAlias]
    external_ids: _containers.ScalarMap[str, str]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., overview: _Optional[str] = ..., gender: _Optional[_Union[_item_pb2.Gender, str]] = ..., aliases: _Optional[_Iterable[_Union[_item_pb2.PersonAlias, _Mapping]]] = ..., external_ids: _Optional[_Mapping[str, str]] = ...) -> None: ...

class UpdatePersonResponse(_message.Message):
    __slots__ = ("person",)
    PERSON_FIELD_NUMBER: _ClassVar[int]
    person: _item_pb2.Person
    def __init__(self, person: _Optional[_Union[_item_pb2.Person, _Mapping]] = ...) -> None: ...

class MergePeopleRequest(_message.Message):
    __slots__ = ("source_id", "target_id")
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    source_id: str
    target_id: str
    def __init__(self, source_id: _Optional[str] = ..., target_id: _Optional[str] = ...) -> None: ...

class MergePeopleResponse(_message.Message):
    __slots__ = ("person",)
    PERSON_FIELD_NUMBER: _ClassVar[int]
    person: _item_pb2.Person
    def __init__(self, person: _Optional[_Union[_item_pb2.Person, _Mapping]] = ...) -> None: ...

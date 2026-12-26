from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Genre(_message.Message):
    __slots__ = ("key", "names", "aliases", "name")
    class NamesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    KEY_FIELD_NUMBER: _ClassVar[int]
    NAMES_FIELD_NUMBER: _ClassVar[int]
    ALIASES_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    key: str
    names: _containers.ScalarMap[str, str]
    aliases: _containers.RepeatedScalarFieldContainer[str]
    name: str
    def __init__(self, key: _Optional[str] = ..., names: _Optional[_Mapping[str, str]] = ..., aliases: _Optional[_Iterable[str]] = ..., name: _Optional[str] = ...) -> None: ...

class ListGenresRequest(_message.Message):
    __slots__ = ("prefix",)
    PREFIX_FIELD_NUMBER: _ClassVar[int]
    prefix: str
    def __init__(self, prefix: _Optional[str] = ...) -> None: ...

class ListGenresResponse(_message.Message):
    __slots__ = ("genres",)
    GENRES_FIELD_NUMBER: _ClassVar[int]
    genres: _containers.RepeatedCompositeFieldContainer[Genre]
    def __init__(self, genres: _Optional[_Iterable[_Union[Genre, _Mapping]]] = ...) -> None: ...

class UpdateGenreRequest(_message.Message):
    __slots__ = ("genre",)
    GENRE_FIELD_NUMBER: _ClassVar[int]
    genre: Genre
    def __init__(self, genre: _Optional[_Union[Genre, _Mapping]] = ...) -> None: ...

class UpdateGenreResponse(_message.Message):
    __slots__ = ("genre",)
    GENRE_FIELD_NUMBER: _ClassVar[int]
    genre: Genre
    def __init__(self, genre: _Optional[_Union[Genre, _Mapping]] = ...) -> None: ...

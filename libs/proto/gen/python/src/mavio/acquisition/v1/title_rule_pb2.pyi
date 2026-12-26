from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from mavio.acquisition.v1 import release_pb2 as _release_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class TitleRuleKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TITLE_RULE_KIND_UNSPECIFIED: _ClassVar[TitleRuleKind]
    TITLE_RULE_KIND_BLOCK: _ClassVar[TitleRuleKind]
    TITLE_RULE_KIND_REPLACE: _ClassVar[TitleRuleKind]
    TITLE_RULE_KIND_OFFSET: _ClassVar[TitleRuleKind]
    TITLE_RULE_KIND_REPLACE_OFFSET: _ClassVar[TitleRuleKind]
TITLE_RULE_KIND_UNSPECIFIED: TitleRuleKind
TITLE_RULE_KIND_BLOCK: TitleRuleKind
TITLE_RULE_KIND_REPLACE: TitleRuleKind
TITLE_RULE_KIND_OFFSET: TitleRuleKind
TITLE_RULE_KIND_REPLACE_OFFSET: TitleRuleKind

class TitleRule(_message.Message):
    __slots__ = ("id", "line", "kind", "enabled", "item_id", "comment")
    ID_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    COMMENT_FIELD_NUMBER: _ClassVar[int]
    id: str
    line: str
    kind: TitleRuleKind
    enabled: bool
    item_id: str
    comment: str
    def __init__(self, id: _Optional[str] = ..., line: _Optional[str] = ..., kind: _Optional[_Union[TitleRuleKind, str]] = ..., enabled: _Optional[bool] = ..., item_id: _Optional[str] = ..., comment: _Optional[str] = ...) -> None: ...

class ListTitleRulesRequest(_message.Message):
    __slots__ = ("item_id",)
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    def __init__(self, item_id: _Optional[str] = ...) -> None: ...

class ListTitleRulesResponse(_message.Message):
    __slots__ = ("rules",)
    RULES_FIELD_NUMBER: _ClassVar[int]
    rules: _containers.RepeatedCompositeFieldContainer[TitleRule]
    def __init__(self, rules: _Optional[_Iterable[_Union[TitleRule, _Mapping]]] = ...) -> None: ...

class CreateTitleRuleRequest(_message.Message):
    __slots__ = ("rule",)
    RULE_FIELD_NUMBER: _ClassVar[int]
    rule: TitleRule
    def __init__(self, rule: _Optional[_Union[TitleRule, _Mapping]] = ...) -> None: ...

class CreateTitleRuleResponse(_message.Message):
    __slots__ = ("rule",)
    RULE_FIELD_NUMBER: _ClassVar[int]
    rule: TitleRule
    def __init__(self, rule: _Optional[_Union[TitleRule, _Mapping]] = ...) -> None: ...

class UpdateTitleRuleRequest(_message.Message):
    __slots__ = ("rule",)
    RULE_FIELD_NUMBER: _ClassVar[int]
    rule: TitleRule
    def __init__(self, rule: _Optional[_Union[TitleRule, _Mapping]] = ...) -> None: ...

class UpdateTitleRuleResponse(_message.Message):
    __slots__ = ("rule",)
    RULE_FIELD_NUMBER: _ClassVar[int]
    rule: TitleRule
    def __init__(self, rule: _Optional[_Union[TitleRule, _Mapping]] = ...) -> None: ...

class DeleteTitleRuleRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteTitleRuleResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ReorderTitleRulesRequest(_message.Message):
    __slots__ = ("item_id", "ids")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    IDS_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, item_id: _Optional[str] = ..., ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ReorderTitleRulesResponse(_message.Message):
    __slots__ = ("rules",)
    RULES_FIELD_NUMBER: _ClassVar[int]
    rules: _containers.RepeatedCompositeFieldContainer[TitleRule]
    def __init__(self, rules: _Optional[_Iterable[_Union[TitleRule, _Mapping]]] = ...) -> None: ...

class TestTitleRulesRequest(_message.Message):
    __slots__ = ("title", "description", "item_id", "lines")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    title: str
    description: str
    item_id: str
    lines: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, title: _Optional[str] = ..., description: _Optional[str] = ..., item_id: _Optional[str] = ..., lines: _Optional[_Iterable[str]] = ...) -> None: ...

class TestTitleRulesResponse(_message.Message):
    __slots__ = ("title", "description", "applied", "parsed", "explicit_ids", "invalid")
    class ExplicitIdsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    APPLIED_FIELD_NUMBER: _ClassVar[int]
    PARSED_FIELD_NUMBER: _ClassVar[int]
    EXPLICIT_IDS_FIELD_NUMBER: _ClassVar[int]
    INVALID_FIELD_NUMBER: _ClassVar[int]
    title: str
    description: str
    applied: _containers.RepeatedScalarFieldContainer[str]
    parsed: _release_pb2.ParsedRelease
    explicit_ids: _containers.ScalarMap[str, str]
    invalid: _containers.RepeatedCompositeFieldContainer[InvalidTitleRule]
    def __init__(self, title: _Optional[str] = ..., description: _Optional[str] = ..., applied: _Optional[_Iterable[str]] = ..., parsed: _Optional[_Union[_release_pb2.ParsedRelease, _Mapping]] = ..., explicit_ids: _Optional[_Mapping[str, str]] = ..., invalid: _Optional[_Iterable[_Union[InvalidTitleRule, _Mapping]]] = ...) -> None: ...

class InvalidTitleRule(_message.Message):
    __slots__ = ("line", "message")
    LINE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    line: str
    message: str
    def __init__(self, line: _Optional[str] = ..., message: _Optional[str] = ...) -> None: ...

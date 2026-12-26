from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AdultPlacement(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ADULT_PLACEMENT_UNSPECIFIED: _ClassVar[AdultPlacement]
    ADULT_PLACEMENT_HIDDEN: _ClassVar[AdultPlacement]
    ADULT_PLACEMENT_MIXED: _ClassVar[AdultPlacement]
ADULT_PLACEMENT_UNSPECIFIED: AdultPlacement
ADULT_PLACEMENT_HIDDEN: AdultPlacement
ADULT_PLACEMENT_MIXED: AdultPlacement

class GetStateRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetStateResponse(_message.Message):
    __slots__ = ("available", "allowed", "placement", "device_hidden", "visible")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    ALLOWED_FIELD_NUMBER: _ClassVar[int]
    PLACEMENT_FIELD_NUMBER: _ClassVar[int]
    DEVICE_HIDDEN_FIELD_NUMBER: _ClassVar[int]
    VISIBLE_FIELD_NUMBER: _ClassVar[int]
    available: bool
    allowed: bool
    placement: AdultPlacement
    device_hidden: bool
    visible: bool
    def __init__(self, available: _Optional[bool] = ..., allowed: _Optional[bool] = ..., placement: _Optional[_Union[AdultPlacement, str]] = ..., device_hidden: _Optional[bool] = ..., visible: _Optional[bool] = ...) -> None: ...

class SetAdultPlacementRequest(_message.Message):
    __slots__ = ("placement",)
    PLACEMENT_FIELD_NUMBER: _ClassVar[int]
    placement: AdultPlacement
    def __init__(self, placement: _Optional[_Union[AdultPlacement, str]] = ...) -> None: ...

class SetAdultPlacementResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SetDeviceHiddenRequest(_message.Message):
    __slots__ = ("session_id", "hidden")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    HIDDEN_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    hidden: bool
    def __init__(self, session_id: _Optional[str] = ..., hidden: _Optional[bool] = ...) -> None: ...

class SetDeviceHiddenResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

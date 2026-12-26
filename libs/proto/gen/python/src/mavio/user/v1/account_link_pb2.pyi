import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from mavio.plugin.v1 import account_link_pb2 as _account_link_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class LinkedAccount(_message.Message):
    __slots__ = ("plugin_id", "plugin_name", "provider", "status", "profile", "expires_at", "checked_at", "status_message", "diagnostics", "using_shared_fallback", "shared_status", "shared_profile", "allow_shared_fallback", "shared_expires_at")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_NAME_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    STATUS_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    USING_SHARED_FALLBACK_FIELD_NUMBER: _ClassVar[int]
    SHARED_STATUS_FIELD_NUMBER: _ClassVar[int]
    SHARED_PROFILE_FIELD_NUMBER: _ClassVar[int]
    ALLOW_SHARED_FALLBACK_FIELD_NUMBER: _ClassVar[int]
    SHARED_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    plugin_name: str
    provider: _account_link_pb2.AccountProviderInfo
    status: _account_link_pb2.AccountStatus
    profile: _account_link_pb2.AccountProfile
    expires_at: _timestamp_pb2.Timestamp
    checked_at: _timestamp_pb2.Timestamp
    status_message: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[_account_link_pb2.AccountDiagnostic]
    using_shared_fallback: bool
    shared_status: _account_link_pb2.AccountStatus
    shared_profile: _account_link_pb2.AccountProfile
    allow_shared_fallback: bool
    shared_expires_at: _timestamp_pb2.Timestamp
    def __init__(self, plugin_id: _Optional[str] = ..., plugin_name: _Optional[str] = ..., provider: _Optional[_Union[_account_link_pb2.AccountProviderInfo, _Mapping]] = ..., status: _Optional[_Union[_account_link_pb2.AccountStatus, str]] = ..., profile: _Optional[_Union[_account_link_pb2.AccountProfile, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., status_message: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[_account_link_pb2.AccountDiagnostic, _Mapping]]] = ..., using_shared_fallback: _Optional[bool] = ..., shared_status: _Optional[_Union[_account_link_pb2.AccountStatus, str]] = ..., shared_profile: _Optional[_Union[_account_link_pb2.AccountProfile, _Mapping]] = ..., allow_shared_fallback: _Optional[bool] = ..., shared_expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class LinkedAccountLoginState(_message.Message):
    __slots__ = ("login_id", "plugin_id", "provider", "method", "shared", "status", "qr", "device_code", "url", "prompt", "scanned_profile", "connected_profile", "message", "error")
    LOGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    SHARED_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    QR_FIELD_NUMBER: _ClassVar[int]
    DEVICE_CODE_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    PROMPT_FIELD_NUMBER: _ClassVar[int]
    SCANNED_PROFILE_FIELD_NUMBER: _ClassVar[int]
    CONNECTED_PROFILE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    login_id: str
    plugin_id: str
    provider: str
    method: str
    shared: bool
    status: _account_link_pb2.AccountLoginStepStatus
    qr: _account_link_pb2.AccountLoginQR
    device_code: _account_link_pb2.AccountLoginDeviceCode
    url: _account_link_pb2.AccountLoginURL
    prompt: _account_link_pb2.AccountLoginPrompt
    scanned_profile: _account_link_pb2.AccountProfile
    connected_profile: _account_link_pb2.AccountProfile
    message: str
    error: str
    def __init__(self, login_id: _Optional[str] = ..., plugin_id: _Optional[str] = ..., provider: _Optional[str] = ..., method: _Optional[str] = ..., shared: _Optional[bool] = ..., status: _Optional[_Union[_account_link_pb2.AccountLoginStepStatus, str]] = ..., qr: _Optional[_Union[_account_link_pb2.AccountLoginQR, _Mapping]] = ..., device_code: _Optional[_Union[_account_link_pb2.AccountLoginDeviceCode, _Mapping]] = ..., url: _Optional[_Union[_account_link_pb2.AccountLoginURL, _Mapping]] = ..., prompt: _Optional[_Union[_account_link_pb2.AccountLoginPrompt, _Mapping]] = ..., scanned_profile: _Optional[_Union[_account_link_pb2.AccountProfile, _Mapping]] = ..., connected_profile: _Optional[_Union[_account_link_pb2.AccountProfile, _Mapping]] = ..., message: _Optional[str] = ..., error: _Optional[str] = ...) -> None: ...

class ListLinkedAccountsRequest(_message.Message):
    __slots__ = ("category",)
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    category: str
    def __init__(self, category: _Optional[str] = ...) -> None: ...

class ListLinkedAccountsResponse(_message.Message):
    __slots__ = ("accounts",)
    ACCOUNTS_FIELD_NUMBER: _ClassVar[int]
    accounts: _containers.RepeatedCompositeFieldContainer[LinkedAccount]
    def __init__(self, accounts: _Optional[_Iterable[_Union[LinkedAccount, _Mapping]]] = ...) -> None: ...

class StartLinkedAccountLoginRequest(_message.Message):
    __slots__ = ("plugin_id", "provider", "method", "shared")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    SHARED_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    provider: str
    method: str
    shared: bool
    def __init__(self, plugin_id: _Optional[str] = ..., provider: _Optional[str] = ..., method: _Optional[str] = ..., shared: _Optional[bool] = ...) -> None: ...

class StartLinkedAccountLoginResponse(_message.Message):
    __slots__ = ("login_id", "state")
    LOGIN_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    login_id: str
    state: LinkedAccountLoginState
    def __init__(self, login_id: _Optional[str] = ..., state: _Optional[_Union[LinkedAccountLoginState, _Mapping]] = ...) -> None: ...

class GetLinkedAccountLoginRequest(_message.Message):
    __slots__ = ("login_id",)
    LOGIN_ID_FIELD_NUMBER: _ClassVar[int]
    login_id: str
    def __init__(self, login_id: _Optional[str] = ...) -> None: ...

class GetLinkedAccountLoginResponse(_message.Message):
    __slots__ = ("state",)
    STATE_FIELD_NUMBER: _ClassVar[int]
    state: LinkedAccountLoginState
    def __init__(self, state: _Optional[_Union[LinkedAccountLoginState, _Mapping]] = ...) -> None: ...

class WatchLinkedAccountLoginRequest(_message.Message):
    __slots__ = ("login_id",)
    LOGIN_ID_FIELD_NUMBER: _ClassVar[int]
    login_id: str
    def __init__(self, login_id: _Optional[str] = ...) -> None: ...

class WatchLinkedAccountLoginResponse(_message.Message):
    __slots__ = ("state",)
    STATE_FIELD_NUMBER: _ClassVar[int]
    state: LinkedAccountLoginState
    def __init__(self, state: _Optional[_Union[LinkedAccountLoginState, _Mapping]] = ...) -> None: ...

class AnswerLinkedAccountLoginRequest(_message.Message):
    __slots__ = ("login_id", "prompt_id", "value")
    LOGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PROMPT_ID_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    login_id: str
    prompt_id: str
    value: str
    def __init__(self, login_id: _Optional[str] = ..., prompt_id: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class AnswerLinkedAccountLoginResponse(_message.Message):
    __slots__ = ("state",)
    STATE_FIELD_NUMBER: _ClassVar[int]
    state: LinkedAccountLoginState
    def __init__(self, state: _Optional[_Union[LinkedAccountLoginState, _Mapping]] = ...) -> None: ...

class CancelLinkedAccountLoginRequest(_message.Message):
    __slots__ = ("login_id",)
    LOGIN_ID_FIELD_NUMBER: _ClassVar[int]
    login_id: str
    def __init__(self, login_id: _Optional[str] = ...) -> None: ...

class CancelLinkedAccountLoginResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class DisconnectLinkedAccountRequest(_message.Message):
    __slots__ = ("plugin_id", "provider", "shared")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    SHARED_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    provider: str
    shared: bool
    def __init__(self, plugin_id: _Optional[str] = ..., provider: _Optional[str] = ..., shared: _Optional[bool] = ...) -> None: ...

class DisconnectLinkedAccountResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class VerifyLinkedAccountRequest(_message.Message):
    __slots__ = ("plugin_id", "provider", "shared")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    SHARED_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    provider: str
    shared: bool
    def __init__(self, plugin_id: _Optional[str] = ..., provider: _Optional[str] = ..., shared: _Optional[bool] = ...) -> None: ...

class VerifyLinkedAccountResponse(_message.Message):
    __slots__ = ("account",)
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    account: LinkedAccount
    def __init__(self, account: _Optional[_Union[LinkedAccount, _Mapping]] = ...) -> None: ...

class SetSharedAccountFallbackRequest(_message.Message):
    __slots__ = ("plugin_id", "provider", "allow_shared_fallback")
    PLUGIN_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    ALLOW_SHARED_FALLBACK_FIELD_NUMBER: _ClassVar[int]
    plugin_id: str
    provider: str
    allow_shared_fallback: bool
    def __init__(self, plugin_id: _Optional[str] = ..., provider: _Optional[str] = ..., allow_shared_fallback: _Optional[bool] = ...) -> None: ...

class SetSharedAccountFallbackResponse(_message.Message):
    __slots__ = ("account",)
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    account: LinkedAccount
    def __init__(self, account: _Optional[_Union[LinkedAccount, _Mapping]] = ...) -> None: ...

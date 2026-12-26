import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AccountLoginMethodKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ACCOUNT_LOGIN_METHOD_KIND_UNSPECIFIED: _ClassVar[AccountLoginMethodKind]
    ACCOUNT_LOGIN_METHOD_KIND_QR: _ClassVar[AccountLoginMethodKind]
    ACCOUNT_LOGIN_METHOD_KIND_DEVICE_CODE: _ClassVar[AccountLoginMethodKind]
    ACCOUNT_LOGIN_METHOD_KIND_OAUTH_URL: _ClassVar[AccountLoginMethodKind]
    ACCOUNT_LOGIN_METHOD_KIND_SMS: _ClassVar[AccountLoginMethodKind]
    ACCOUNT_LOGIN_METHOD_KIND_TOKEN: _ClassVar[AccountLoginMethodKind]
    ACCOUNT_LOGIN_METHOD_KIND_COOKIE: _ClassVar[AccountLoginMethodKind]
    ACCOUNT_LOGIN_METHOD_KIND_COOKIES_FILE: _ClassVar[AccountLoginMethodKind]

class AccountStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ACCOUNT_STATUS_UNSPECIFIED: _ClassVar[AccountStatus]
    ACCOUNT_STATUS_DISCONNECTED: _ClassVar[AccountStatus]
    ACCOUNT_STATUS_CONNECTED: _ClassVar[AccountStatus]
    ACCOUNT_STATUS_EXPIRING: _ClassVar[AccountStatus]
    ACCOUNT_STATUS_EXPIRED: _ClassVar[AccountStatus]
    ACCOUNT_STATUS_ERROR: _ClassVar[AccountStatus]

class AccountLoginStepStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ACCOUNT_LOGIN_STEP_STATUS_UNSPECIFIED: _ClassVar[AccountLoginStepStatus]
    ACCOUNT_LOGIN_STEP_STATUS_PENDING: _ClassVar[AccountLoginStepStatus]
    ACCOUNT_LOGIN_STEP_STATUS_SCANNED: _ClassVar[AccountLoginStepStatus]
    ACCOUNT_LOGIN_STEP_STATUS_PROMPT: _ClassVar[AccountLoginStepStatus]
    ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED: _ClassVar[AccountLoginStepStatus]
    ACCOUNT_LOGIN_STEP_STATUS_EXPIRED: _ClassVar[AccountLoginStepStatus]
    ACCOUNT_LOGIN_STEP_STATUS_FAILED: _ClassVar[AccountLoginStepStatus]
ACCOUNT_LOGIN_METHOD_KIND_UNSPECIFIED: AccountLoginMethodKind
ACCOUNT_LOGIN_METHOD_KIND_QR: AccountLoginMethodKind
ACCOUNT_LOGIN_METHOD_KIND_DEVICE_CODE: AccountLoginMethodKind
ACCOUNT_LOGIN_METHOD_KIND_OAUTH_URL: AccountLoginMethodKind
ACCOUNT_LOGIN_METHOD_KIND_SMS: AccountLoginMethodKind
ACCOUNT_LOGIN_METHOD_KIND_TOKEN: AccountLoginMethodKind
ACCOUNT_LOGIN_METHOD_KIND_COOKIE: AccountLoginMethodKind
ACCOUNT_LOGIN_METHOD_KIND_COOKIES_FILE: AccountLoginMethodKind
ACCOUNT_STATUS_UNSPECIFIED: AccountStatus
ACCOUNT_STATUS_DISCONNECTED: AccountStatus
ACCOUNT_STATUS_CONNECTED: AccountStatus
ACCOUNT_STATUS_EXPIRING: AccountStatus
ACCOUNT_STATUS_EXPIRED: AccountStatus
ACCOUNT_STATUS_ERROR: AccountStatus
ACCOUNT_LOGIN_STEP_STATUS_UNSPECIFIED: AccountLoginStepStatus
ACCOUNT_LOGIN_STEP_STATUS_PENDING: AccountLoginStepStatus
ACCOUNT_LOGIN_STEP_STATUS_SCANNED: AccountLoginStepStatus
ACCOUNT_LOGIN_STEP_STATUS_PROMPT: AccountLoginStepStatus
ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED: AccountLoginStepStatus
ACCOUNT_LOGIN_STEP_STATUS_EXPIRED: AccountLoginStepStatus
ACCOUNT_LOGIN_STEP_STATUS_FAILED: AccountLoginStepStatus

class AccountLoginMethod(_message.Message):
    __slots__ = ("id", "name", "kind", "description", "advanced")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ADVANCED_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    kind: AccountLoginMethodKind
    description: str
    advanced: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[_Union[AccountLoginMethodKind, str]] = ..., description: _Optional[str] = ..., advanced: _Optional[bool] = ...) -> None: ...

class AccountProviderInfo(_message.Message):
    __slots__ = ("id", "name", "description", "methods", "supports_shared", "category")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    METHODS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_SHARED_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    methods: _containers.RepeatedCompositeFieldContainer[AccountLoginMethod]
    supports_shared: bool
    category: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., methods: _Optional[_Iterable[_Union[AccountLoginMethod, _Mapping]]] = ..., supports_shared: _Optional[bool] = ..., category: _Optional[str] = ...) -> None: ...

class AccountProfile(_message.Message):
    __slots__ = ("account_id", "display_name", "avatar_url", "tier", "subtitle")
    ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    AVATAR_URL_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    account_id: str
    display_name: str
    avatar_url: str
    tier: str
    subtitle: str
    def __init__(self, account_id: _Optional[str] = ..., display_name: _Optional[str] = ..., avatar_url: _Optional[str] = ..., tier: _Optional[str] = ..., subtitle: _Optional[str] = ...) -> None: ...

class AccountDiagnostic(_message.Message):
    __slots__ = ("key", "label", "value", "ok")
    KEY_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    OK_FIELD_NUMBER: _ClassVar[int]
    key: str
    label: str
    value: str
    ok: bool
    def __init__(self, key: _Optional[str] = ..., label: _Optional[str] = ..., value: _Optional[str] = ..., ok: _Optional[bool] = ...) -> None: ...

class AccountLoginQR(_message.Message):
    __slots__ = ("content", "image_png", "hint")
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    IMAGE_PNG_FIELD_NUMBER: _ClassVar[int]
    HINT_FIELD_NUMBER: _ClassVar[int]
    content: str
    image_png: bytes
    hint: str
    def __init__(self, content: _Optional[str] = ..., image_png: _Optional[bytes] = ..., hint: _Optional[str] = ...) -> None: ...

class AccountLoginDeviceCode(_message.Message):
    __slots__ = ("verification_url", "user_code", "qr_content")
    VERIFICATION_URL_FIELD_NUMBER: _ClassVar[int]
    USER_CODE_FIELD_NUMBER: _ClassVar[int]
    QR_CONTENT_FIELD_NUMBER: _ClassVar[int]
    verification_url: str
    user_code: str
    qr_content: str
    def __init__(self, verification_url: _Optional[str] = ..., user_code: _Optional[str] = ..., qr_content: _Optional[str] = ...) -> None: ...

class AccountLoginURL(_message.Message):
    __slots__ = ("url", "instructions")
    URL_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTIONS_FIELD_NUMBER: _ClassVar[int]
    url: str
    instructions: str
    def __init__(self, url: _Optional[str] = ..., instructions: _Optional[str] = ...) -> None: ...

class AccountLoginPrompt(_message.Message):
    __slots__ = ("id", "message", "placeholder", "secret", "multiline", "accept_file", "help")
    ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    PLACEHOLDER_FIELD_NUMBER: _ClassVar[int]
    SECRET_FIELD_NUMBER: _ClassVar[int]
    MULTILINE_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_FILE_FIELD_NUMBER: _ClassVar[int]
    HELP_FIELD_NUMBER: _ClassVar[int]
    id: str
    message: str
    placeholder: str
    secret: bool
    multiline: bool
    accept_file: str
    help: str
    def __init__(self, id: _Optional[str] = ..., message: _Optional[str] = ..., placeholder: _Optional[str] = ..., secret: _Optional[bool] = ..., multiline: _Optional[bool] = ..., accept_file: _Optional[str] = ..., help: _Optional[str] = ...) -> None: ...

class AccountCredentialResult(_message.Message):
    __slots__ = ("credential_json", "profile", "expires_at", "renewable")
    CREDENTIAL_JSON_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    RENEWABLE_FIELD_NUMBER: _ClassVar[int]
    credential_json: str
    profile: AccountProfile
    expires_at: _timestamp_pb2.Timestamp
    renewable: bool
    def __init__(self, credential_json: _Optional[str] = ..., profile: _Optional[_Union[AccountProfile, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., renewable: _Optional[bool] = ...) -> None: ...

class AccountLoginStep(_message.Message):
    __slots__ = ("status", "state", "qr", "device_code", "url", "prompt", "scanned_profile", "message", "error", "poll_after_ms", "result")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    QR_FIELD_NUMBER: _ClassVar[int]
    DEVICE_CODE_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    PROMPT_FIELD_NUMBER: _ClassVar[int]
    SCANNED_PROFILE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    POLL_AFTER_MS_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    status: AccountLoginStepStatus
    state: str
    qr: AccountLoginQR
    device_code: AccountLoginDeviceCode
    url: AccountLoginURL
    prompt: AccountLoginPrompt
    scanned_profile: AccountProfile
    message: str
    error: str
    poll_after_ms: int
    result: AccountCredentialResult
    def __init__(self, status: _Optional[_Union[AccountLoginStepStatus, str]] = ..., state: _Optional[str] = ..., qr: _Optional[_Union[AccountLoginQR, _Mapping]] = ..., device_code: _Optional[_Union[AccountLoginDeviceCode, _Mapping]] = ..., url: _Optional[_Union[AccountLoginURL, _Mapping]] = ..., prompt: _Optional[_Union[AccountLoginPrompt, _Mapping]] = ..., scanned_profile: _Optional[_Union[AccountProfile, _Mapping]] = ..., message: _Optional[str] = ..., error: _Optional[str] = ..., poll_after_ms: _Optional[int] = ..., result: _Optional[_Union[AccountCredentialResult, _Mapping]] = ...) -> None: ...

class ListAccountProvidersRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAccountProvidersResponse(_message.Message):
    __slots__ = ("providers",)
    PROVIDERS_FIELD_NUMBER: _ClassVar[int]
    providers: _containers.RepeatedCompositeFieldContainer[AccountProviderInfo]
    def __init__(self, providers: _Optional[_Iterable[_Union[AccountProviderInfo, _Mapping]]] = ...) -> None: ...

class StartAccountLoginRequest(_message.Message):
    __slots__ = ("provider", "method")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    provider: str
    method: str
    def __init__(self, provider: _Optional[str] = ..., method: _Optional[str] = ...) -> None: ...

class StartAccountLoginResponse(_message.Message):
    __slots__ = ("step",)
    STEP_FIELD_NUMBER: _ClassVar[int]
    step: AccountLoginStep
    def __init__(self, step: _Optional[_Union[AccountLoginStep, _Mapping]] = ...) -> None: ...

class PollAccountLoginRequest(_message.Message):
    __slots__ = ("provider", "method", "state")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    provider: str
    method: str
    state: str
    def __init__(self, provider: _Optional[str] = ..., method: _Optional[str] = ..., state: _Optional[str] = ...) -> None: ...

class PollAccountLoginResponse(_message.Message):
    __slots__ = ("step",)
    STEP_FIELD_NUMBER: _ClassVar[int]
    step: AccountLoginStep
    def __init__(self, step: _Optional[_Union[AccountLoginStep, _Mapping]] = ...) -> None: ...

class AnswerAccountLoginRequest(_message.Message):
    __slots__ = ("provider", "method", "state", "prompt_id", "value")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PROMPT_ID_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    provider: str
    method: str
    state: str
    prompt_id: str
    value: str
    def __init__(self, provider: _Optional[str] = ..., method: _Optional[str] = ..., state: _Optional[str] = ..., prompt_id: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class AnswerAccountLoginResponse(_message.Message):
    __slots__ = ("step",)
    STEP_FIELD_NUMBER: _ClassVar[int]
    step: AccountLoginStep
    def __init__(self, step: _Optional[_Union[AccountLoginStep, _Mapping]] = ...) -> None: ...

class VerifyAccountRequest(_message.Message):
    __slots__ = ("provider", "credential_json")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_JSON_FIELD_NUMBER: _ClassVar[int]
    provider: str
    credential_json: str
    def __init__(self, provider: _Optional[str] = ..., credential_json: _Optional[str] = ...) -> None: ...

class VerifyAccountResponse(_message.Message):
    __slots__ = ("status", "profile", "message", "refreshed_credential_json", "expires_at", "diagnostics")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    REFRESHED_CREDENTIAL_JSON_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    status: AccountStatus
    profile: AccountProfile
    message: str
    refreshed_credential_json: str
    expires_at: _timestamp_pb2.Timestamp
    diagnostics: _containers.RepeatedCompositeFieldContainer[AccountDiagnostic]
    def __init__(self, status: _Optional[_Union[AccountStatus, str]] = ..., profile: _Optional[_Union[AccountProfile, _Mapping]] = ..., message: _Optional[str] = ..., refreshed_credential_json: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., diagnostics: _Optional[_Iterable[_Union[AccountDiagnostic, _Mapping]]] = ...) -> None: ...

class RefreshAccountRequest(_message.Message):
    __slots__ = ("provider", "credential_json")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_JSON_FIELD_NUMBER: _ClassVar[int]
    provider: str
    credential_json: str
    def __init__(self, provider: _Optional[str] = ..., credential_json: _Optional[str] = ...) -> None: ...

class RefreshAccountResponse(_message.Message):
    __slots__ = ("credential_json", "profile", "expires_at")
    CREDENTIAL_JSON_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    credential_json: str
    profile: AccountProfile
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, credential_json: _Optional[str] = ..., profile: _Optional[_Union[AccountProfile, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

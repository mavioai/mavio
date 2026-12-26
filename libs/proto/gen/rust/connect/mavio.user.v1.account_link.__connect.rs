///Shorthand for `OwnedView<ListLinkedAccountsRequestView<'static>>`.
pub type OwnedListLinkedAccountsRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::ListLinkedAccountsRequestView<'static>,
>;
///Shorthand for `OwnedView<ListLinkedAccountsResponseView<'static>>`.
pub type OwnedListLinkedAccountsResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::ListLinkedAccountsResponseView<'static>,
>;
///Shorthand for `OwnedView<StartLinkedAccountLoginRequestView<'static>>`.
pub type OwnedStartLinkedAccountLoginRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::StartLinkedAccountLoginRequestView<
        'static,
    >,
>;
///Shorthand for `OwnedView<StartLinkedAccountLoginResponseView<'static>>`.
pub type OwnedStartLinkedAccountLoginResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::StartLinkedAccountLoginResponseView<
        'static,
    >,
>;
///Shorthand for `OwnedView<GetLinkedAccountLoginRequestView<'static>>`.
pub type OwnedGetLinkedAccountLoginRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::GetLinkedAccountLoginRequestView<
        'static,
    >,
>;
///Shorthand for `OwnedView<GetLinkedAccountLoginResponseView<'static>>`.
pub type OwnedGetLinkedAccountLoginResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::GetLinkedAccountLoginResponseView<
        'static,
    >,
>;
///Shorthand for `OwnedView<WatchLinkedAccountLoginRequestView<'static>>`.
pub type OwnedWatchLinkedAccountLoginRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::WatchLinkedAccountLoginRequestView<
        'static,
    >,
>;
///Shorthand for `OwnedView<WatchLinkedAccountLoginResponseView<'static>>`.
pub type OwnedWatchLinkedAccountLoginResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::WatchLinkedAccountLoginResponseView<
        'static,
    >,
>;
///Shorthand for `OwnedView<AnswerLinkedAccountLoginRequestView<'static>>`.
pub type OwnedAnswerLinkedAccountLoginRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::AnswerLinkedAccountLoginRequestView<
        'static,
    >,
>;
///Shorthand for `OwnedView<AnswerLinkedAccountLoginResponseView<'static>>`.
pub type OwnedAnswerLinkedAccountLoginResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::AnswerLinkedAccountLoginResponseView<
        'static,
    >,
>;
///Shorthand for `OwnedView<CancelLinkedAccountLoginRequestView<'static>>`.
pub type OwnedCancelLinkedAccountLoginRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::CancelLinkedAccountLoginRequestView<
        'static,
    >,
>;
///Shorthand for `OwnedView<CancelLinkedAccountLoginResponseView<'static>>`.
pub type OwnedCancelLinkedAccountLoginResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::CancelLinkedAccountLoginResponseView<
        'static,
    >,
>;
///Shorthand for `OwnedView<DisconnectLinkedAccountRequestView<'static>>`.
pub type OwnedDisconnectLinkedAccountRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::DisconnectLinkedAccountRequestView<
        'static,
    >,
>;
///Shorthand for `OwnedView<DisconnectLinkedAccountResponseView<'static>>`.
pub type OwnedDisconnectLinkedAccountResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::DisconnectLinkedAccountResponseView<
        'static,
    >,
>;
///Shorthand for `OwnedView<VerifyLinkedAccountRequestView<'static>>`.
pub type OwnedVerifyLinkedAccountRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::VerifyLinkedAccountRequestView<'static>,
>;
///Shorthand for `OwnedView<VerifyLinkedAccountResponseView<'static>>`.
pub type OwnedVerifyLinkedAccountResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::VerifyLinkedAccountResponseView<
        'static,
    >,
>;
///Shorthand for `OwnedView<SetSharedAccountFallbackRequestView<'static>>`.
pub type OwnedSetSharedAccountFallbackRequestView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::SetSharedAccountFallbackRequestView<
        'static,
    >,
>;
///Shorthand for `OwnedView<SetSharedAccountFallbackResponseView<'static>>`.
pub type OwnedSetSharedAccountFallbackResponseView = ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::SetSharedAccountFallbackResponseView<
        'static,
    >,
>;
impl ::connectrpc::Encodable<crate::proto::mavio::user::v1::ListLinkedAccountsResponse>
for crate::proto::mavio::user::v1::__buffa::view::ListLinkedAccountsResponseView<'_> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<crate::proto::mavio::user::v1::ListLinkedAccountsResponse>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::ListLinkedAccountsResponseView<'static>,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::StartLinkedAccountLoginResponse,
>
for crate::proto::mavio::user::v1::__buffa::view::StartLinkedAccountLoginResponseView<
    '_,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::StartLinkedAccountLoginResponse,
>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::StartLinkedAccountLoginResponseView<
        'static,
    >,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::GetLinkedAccountLoginResponse,
>
for crate::proto::mavio::user::v1::__buffa::view::GetLinkedAccountLoginResponseView<'_> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::GetLinkedAccountLoginResponse,
>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::GetLinkedAccountLoginResponseView<
        'static,
    >,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::WatchLinkedAccountLoginResponse,
>
for crate::proto::mavio::user::v1::__buffa::view::WatchLinkedAccountLoginResponseView<
    '_,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::WatchLinkedAccountLoginResponse,
>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::WatchLinkedAccountLoginResponseView<
        'static,
    >,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::AnswerLinkedAccountLoginResponse,
>
for crate::proto::mavio::user::v1::__buffa::view::AnswerLinkedAccountLoginResponseView<
    '_,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::AnswerLinkedAccountLoginResponse,
>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::AnswerLinkedAccountLoginResponseView<
        'static,
    >,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::CancelLinkedAccountLoginResponse,
>
for crate::proto::mavio::user::v1::__buffa::view::CancelLinkedAccountLoginResponseView<
    '_,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::CancelLinkedAccountLoginResponse,
>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::CancelLinkedAccountLoginResponseView<
        'static,
    >,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::DisconnectLinkedAccountResponse,
>
for crate::proto::mavio::user::v1::__buffa::view::DisconnectLinkedAccountResponseView<
    '_,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::DisconnectLinkedAccountResponse,
>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::DisconnectLinkedAccountResponseView<
        'static,
    >,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
impl ::connectrpc::Encodable<crate::proto::mavio::user::v1::VerifyLinkedAccountResponse>
for crate::proto::mavio::user::v1::__buffa::view::VerifyLinkedAccountResponseView<'_> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<crate::proto::mavio::user::v1::VerifyLinkedAccountResponse>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::VerifyLinkedAccountResponseView<
        'static,
    >,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::SetSharedAccountFallbackResponse,
>
for crate::proto::mavio::user::v1::__buffa::view::SetSharedAccountFallbackResponseView<
    '_,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self, codec)
    }
}
impl ::connectrpc::Encodable<
    crate::proto::mavio::user::v1::SetSharedAccountFallbackResponse,
>
for ::buffa::view::OwnedView<
    crate::proto::mavio::user::v1::__buffa::view::SetSharedAccountFallbackResponseView<
        'static,
    >,
> {
    fn encode(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::buffa::bytes::Bytes, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body(self.reborrow(), codec)
    }
    /// An `OwnedView` still holds the buffer it was decoded from, so
    /// its large fields can be handed to the response body by
    /// reference count instead of copied. The bare view impl above
    /// cannot do this: it has borrows but no buffer to name.
    fn encode_segments(
        &self,
        codec: ::connectrpc::CodecFormat,
    ) -> ::std::result::Result<::connectrpc::EncodedBody, ::connectrpc::ConnectError> {
        ::connectrpc::__codegen::encode_view_body_segments(
            self.reborrow(),
            self.bytes(),
            codec,
        )
    }
}
/// Full service name for this service.
pub const ACCOUNT_LINK_SERVICE_SERVICE_NAME: &str = "mavio.user.v1.AccountLinkService";
/// Static [`Spec`](::connectrpc::Spec) for the `ListLinkedAccounts` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_LIST_LINKED_ACCOUNTS_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/ListLinkedAccounts",
        ::connectrpc::StreamType::Unary,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::NoSideEffects);
/// Static [`Spec`](::connectrpc::Spec) for the `StartLinkedAccountLogin` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_START_LINKED_ACCOUNT_LOGIN_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/StartLinkedAccountLogin",
        ::connectrpc::StreamType::Unary,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::Unknown);
/// Static [`Spec`](::connectrpc::Spec) for the `GetLinkedAccountLogin` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_GET_LINKED_ACCOUNT_LOGIN_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/GetLinkedAccountLogin",
        ::connectrpc::StreamType::Unary,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::NoSideEffects);
/// Static [`Spec`](::connectrpc::Spec) for the `WatchLinkedAccountLogin` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_WATCH_LINKED_ACCOUNT_LOGIN_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/WatchLinkedAccountLogin",
        ::connectrpc::StreamType::ServerStream,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::NoSideEffects);
/// Static [`Spec`](::connectrpc::Spec) for the `AnswerLinkedAccountLogin` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_ANSWER_LINKED_ACCOUNT_LOGIN_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/AnswerLinkedAccountLogin",
        ::connectrpc::StreamType::Unary,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::Unknown);
/// Static [`Spec`](::connectrpc::Spec) for the `CancelLinkedAccountLogin` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_CANCEL_LINKED_ACCOUNT_LOGIN_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/CancelLinkedAccountLogin",
        ::connectrpc::StreamType::Unary,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::Unknown);
/// Static [`Spec`](::connectrpc::Spec) for the `DisconnectLinkedAccount` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_DISCONNECT_LINKED_ACCOUNT_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/DisconnectLinkedAccount",
        ::connectrpc::StreamType::Unary,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::Unknown);
/// Static [`Spec`](::connectrpc::Spec) for the `VerifyLinkedAccount` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_VERIFY_LINKED_ACCOUNT_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/VerifyLinkedAccount",
        ::connectrpc::StreamType::Unary,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::Unknown);
/// Static [`Spec`](::connectrpc::Spec) for the `SetSharedAccountFallback` RPC, as seen by the server; the generated client passes it with [`origin`](::connectrpc::Spec::origin) `Client` (compare across sides with [`Spec::same_method`](::connectrpc::Spec::same_method)).
pub const ACCOUNT_LINK_SERVICE_SET_SHARED_ACCOUNT_FALLBACK_SPEC: ::connectrpc::Spec = ::connectrpc::Spec::server(
        "/mavio.user.v1.AccountLinkService/SetSharedAccountFallback",
        ::connectrpc::StreamType::Unary,
    )
    .with_idempotency_level(::connectrpc::IdempotencyLevel::Unknown);
/// AccountLinkService lets every signed-in user connect and manage external
/// service accounts exposed by plugins with CAPABILITY_ACCOUNT_LINK (such as
/// music platforms and scrobblers). Administrators may additionally bind a
/// family shared fallback account per provider.
///
/// # Implementing handlers
///
/// Implement methods with plain `async fn`; the returned future satisfies
/// the `Send` bound automatically.
///
/// **Unary and server-streaming requests** arrive as
/// [`ServiceRequest<'_, Req>`](::connectrpc::ServiceRequest): a zero-copy
/// view of the request plus its body, valid for the duration of the call.
/// Fields are read directly (`request.name` is a `&str` into the decoded
/// buffer) and the borrow may be held across `.await` points. Anything
/// that must outlive the call — `tokio::spawn`, channels, server state,
/// or data captured by a returned response stream — takes owned data:
/// call `request.to_owned_message()` (or copy the specific fields)
/// first.
///
/// **Client-streaming and bidi requests** arrive as
/// [`InboundStream<Req>`](::connectrpc::InboundStream) — a
/// `ServiceStream` of [`StreamMessage`](::connectrpc::StreamMessage)s.
/// Each item owns its decoded buffer and is `Send + 'static`, so items
/// can be buffered or moved into spawned tasks; read fields zero-copy
/// through the generated accessor methods (`item.name()`) or `.view()`,
/// convert with `.to_owned_message()`, or yield an item back unchanged —
/// `StreamMessage<M>` implements `Encodable<M>`.
///
/// Request types resolved through `extern_path` (e.g. well-known types
/// from another crate) use the same wrappers; the crate that owns the
/// type must be generated with buffa ≥ 0.9.0 and views enabled so the
/// backing `HasMessageView` impl exists.
///
/// The `impl Encodable<Out>` return bound accepts the owned `Out`, the
/// generated `OutView<'_>` / `OwnedOutView`,
/// [`MaybeBorrowed`](::connectrpc::MaybeBorrowed), or
/// [`PreEncoded`](::connectrpc::PreEncoded) for handlers that encode a
/// non-`'static` view internally and pass the bytes across the handler
/// boundary. View bodies are not emitted for output types mapped via
/// `extern_path` (the impl would be an orphan); return owned for
/// WKT/extern outputs.
///
/// Server-streaming and bidi-streaming methods return
/// `ServiceStream<impl Encodable<Out> + Send + use<Self>>`. The
/// `use<Self>` precise-capturing clause excludes `&self`'s lifetime and
/// the request's lifetime (unary methods use `use<'a, Self>` and may
/// borrow from `&self`), so stream items must be `'static` and cannot
/// borrow from the request. To stream view-encoded data, encode each
/// item inside the stream body and yield
/// [`PreEncoded`](::connectrpc::PreEncoded) — see its `# Streaming
/// example` doc.
#[allow(clippy::type_complexity)]
pub trait AccountLinkService: Send + Sync + 'static {
    /// ListLinkedAccounts lists all linkable plugin providers along with the
    /// calling user's connection status and shared fallback status.
    ///
    /// `'a` lets the response body borrow from `&self` (e.g. server-resident state).
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call; message fields are read directly on it
    /// (zero-copy). The response cannot borrow from `request` — use
    /// `.to_owned_message()` (or copy the specific fields) for anything
    /// returned, stored, or moved into `tokio::spawn`.
    fn list_linked_accounts<'a>(
        &'a self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::ListLinkedAccountsRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            impl ::connectrpc::Encodable<
                crate::proto::mavio::user::v1::ListLinkedAccountsResponse,
            > + Send + use<'a, Self>,
        >,
    > + Send;
    /// StartLinkedAccountLogin begins an interactive login flow (QR code, device
    /// code, OAuth URL, SMS, token or cookie import) for a plugin provider.
    ///
    /// `'a` lets the response body borrow from `&self` (e.g. server-resident state).
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call; message fields are read directly on it
    /// (zero-copy). The response cannot borrow from `request` — use
    /// `.to_owned_message()` (or copy the specific fields) for anything
    /// returned, stored, or moved into `tokio::spawn`.
    fn start_linked_account_login<'a>(
        &'a self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::StartLinkedAccountLoginRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            impl ::connectrpc::Encodable<
                crate::proto::mavio::user::v1::StartLinkedAccountLoginResponse,
            > + Send + use<'a, Self>,
        >,
    > + Send;
    /// GetLinkedAccountLogin returns the current sanitized snapshot of an active
    /// or recently finished login session.
    ///
    /// `'a` lets the response body borrow from `&self` (e.g. server-resident state).
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call; message fields are read directly on it
    /// (zero-copy). The response cannot borrow from `request` — use
    /// `.to_owned_message()` (or copy the specific fields) for anything
    /// returned, stored, or moved into `tokio::spawn`.
    fn get_linked_account_login<'a>(
        &'a self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::GetLinkedAccountLoginRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            impl ::connectrpc::Encodable<
                crate::proto::mavio::user::v1::GetLinkedAccountLoginResponse,
            > + Send + use<'a, Self>,
        >,
    > + Send;
    /// WatchLinkedAccountLogin streams sanitized login state updates until the
    /// session completes, expires, fails or is canceled.
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call (until the response stream is returned);
    /// message fields are read directly on it (zero-copy). Data the
    /// returned stream needs must be copied out or converted via
    /// `.to_owned_message()`.
    fn watch_linked_account_login(
        &self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::WatchLinkedAccountLoginRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            ::connectrpc::ServiceStream<
                impl ::connectrpc::Encodable<
                    crate::proto::mavio::user::v1::WatchLinkedAccountLoginResponse,
                > + Send + use<Self>,
            >,
        >,
    > + Send;
    /// AnswerLinkedAccountLogin submits the user's answer to a prompt emitted by
    /// an active login session.
    ///
    /// `'a` lets the response body borrow from `&self` (e.g. server-resident state).
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call; message fields are read directly on it
    /// (zero-copy). The response cannot borrow from `request` — use
    /// `.to_owned_message()` (or copy the specific fields) for anything
    /// returned, stored, or moved into `tokio::spawn`.
    fn answer_linked_account_login<'a>(
        &'a self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::AnswerLinkedAccountLoginRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            impl ::connectrpc::Encodable<
                crate::proto::mavio::user::v1::AnswerLinkedAccountLoginResponse,
            > + Send + use<'a, Self>,
        >,
    > + Send;
    /// CancelLinkedAccountLogin cancels an active login session.
    ///
    /// `'a` lets the response body borrow from `&self` (e.g. server-resident state).
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call; message fields are read directly on it
    /// (zero-copy). The response cannot borrow from `request` — use
    /// `.to_owned_message()` (or copy the specific fields) for anything
    /// returned, stored, or moved into `tokio::spawn`.
    fn cancel_linked_account_login<'a>(
        &'a self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::CancelLinkedAccountLoginRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            impl ::connectrpc::Encodable<
                crate::proto::mavio::user::v1::CancelLinkedAccountLoginResponse,
            > + Send + use<'a, Self>,
        >,
    > + Send;
    /// DisconnectLinkedAccount removes the calling user's stored credential (or
    /// the family shared credential when shared=true by an administrator).
    ///
    /// `'a` lets the response body borrow from `&self` (e.g. server-resident state).
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call; message fields are read directly on it
    /// (zero-copy). The response cannot borrow from `request` — use
    /// `.to_owned_message()` (or copy the specific fields) for anything
    /// returned, stored, or moved into `tokio::spawn`.
    fn disconnect_linked_account<'a>(
        &'a self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::DisconnectLinkedAccountRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            impl ::connectrpc::Encodable<
                crate::proto::mavio::user::v1::DisconnectLinkedAccountResponse,
            > + Send + use<'a, Self>,
        >,
    > + Send;
    /// VerifyLinkedAccount validates the stored credential (or plugin environment
    /// diagnostics when unlinked) and refreshes cached profile/VIP metadata.
    ///
    /// `'a` lets the response body borrow from `&self` (e.g. server-resident state).
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call; message fields are read directly on it
    /// (zero-copy). The response cannot borrow from `request` — use
    /// `.to_owned_message()` (or copy the specific fields) for anything
    /// returned, stored, or moved into `tokio::spawn`.
    fn verify_linked_account<'a>(
        &'a self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::VerifyLinkedAccountRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            impl ::connectrpc::Encodable<
                crate::proto::mavio::user::v1::VerifyLinkedAccountResponse,
            > + Send + use<'a, Self>,
        >,
    > + Send;
    /// SetSharedAccountFallback toggles whether household members without a
    /// personal account fall back to the shared account (administrator only).
    ///
    /// `'a` lets the response body borrow from `&self` (e.g. server-resident state).
    ///
    /// `request` is borrowed from the request body and is valid for the
    /// duration of the call; message fields are read directly on it
    /// (zero-copy). The response cannot borrow from `request` — use
    /// `.to_owned_message()` (or copy the specific fields) for anything
    /// returned, stored, or moved into `tokio::spawn`.
    fn set_shared_account_fallback<'a>(
        &'a self,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::ServiceRequest<
            '_,
            crate::proto::mavio::user::v1::SetSharedAccountFallbackRequest,
        >,
    ) -> impl ::std::future::Future<
        Output = ::connectrpc::ServiceResult<
            impl ::connectrpc::Encodable<
                crate::proto::mavio::user::v1::SetSharedAccountFallbackResponse,
            > + Send + use<'a, Self>,
        >,
    > + Send;
}
/// Extension trait for registering a service implementation with a Router.
///
/// This trait is automatically implemented for all types that implement the service trait.
/// Prefer [`Router::add_service`](::connectrpc::Router::add_service) for
/// top-down registration; `register` remains available for compatibility
/// and cases where the service-first call shape is more convenient.
///
/// # Example
///
/// ```rust,ignore
/// use std::sync::Arc;
///
/// let service = Arc::new(MyServiceImpl);
/// let router = service.register(Router::new());
/// ```
pub trait AccountLinkServiceExt: AccountLinkService {
    /// Register this service implementation with a Router.
    ///
    /// Takes ownership of the `Arc<Self>` and returns a new Router with
    /// this service's methods registered.
    fn register(
        self: ::std::sync::Arc<Self>,
        router: ::connectrpc::Router,
    ) -> ::connectrpc::Router;
}
impl<S: AccountLinkService> AccountLinkServiceExt for S {
    fn register(
        self: ::std::sync::Arc<Self>,
        router: ::connectrpc::Router,
    ) -> ::connectrpc::Router {
        router
            .route_view_idempotent(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "ListLinkedAccounts",
                {
                    let svc = ::std::sync::Arc::clone(&self);
                    ::connectrpc::view_handler_fn(move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::ListLinkedAccountsRequestView<
                                'static,
                            >,
                        >,
                        format|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::ListLinkedAccountsRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.list_linked_accounts(ctx, sreq)
                                .await?
                                .encode::<
                                    crate::proto::mavio::user::v1::ListLinkedAccountsResponse,
                                >(format)
                        }
                    })
                },
            )
            .with_spec(ACCOUNT_LINK_SERVICE_LIST_LINKED_ACCOUNTS_SPEC)
            .route_view(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "StartLinkedAccountLogin",
                {
                    let svc = ::std::sync::Arc::clone(&self);
                    ::connectrpc::view_handler_fn(move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::StartLinkedAccountLoginRequestView<
                                'static,
                            >,
                        >,
                        format|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::StartLinkedAccountLoginRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.start_linked_account_login(ctx, sreq)
                                .await?
                                .encode::<
                                    crate::proto::mavio::user::v1::StartLinkedAccountLoginResponse,
                                >(format)
                        }
                    })
                },
            )
            .with_spec(ACCOUNT_LINK_SERVICE_START_LINKED_ACCOUNT_LOGIN_SPEC)
            .route_view_idempotent(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "GetLinkedAccountLogin",
                {
                    let svc = ::std::sync::Arc::clone(&self);
                    ::connectrpc::view_handler_fn(move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::GetLinkedAccountLoginRequestView<
                                'static,
                            >,
                        >,
                        format|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::GetLinkedAccountLoginRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.get_linked_account_login(ctx, sreq)
                                .await?
                                .encode::<
                                    crate::proto::mavio::user::v1::GetLinkedAccountLoginResponse,
                                >(format)
                        }
                    })
                },
            )
            .with_spec(ACCOUNT_LINK_SERVICE_GET_LINKED_ACCOUNT_LOGIN_SPEC)
            .route_view_server_stream::<
                _,
                _,
                crate::proto::mavio::user::v1::WatchLinkedAccountLoginResponse,
            >(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "WatchLinkedAccountLogin",
                ::connectrpc::view_streaming_handler_fn({
                    let svc = ::std::sync::Arc::clone(&self);
                    move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::WatchLinkedAccountLoginRequestView<
                                'static,
                            >,
                        >|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::WatchLinkedAccountLoginRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.watch_linked_account_login(ctx, sreq).await
                        }
                    }
                }),
            )
            .with_spec(ACCOUNT_LINK_SERVICE_WATCH_LINKED_ACCOUNT_LOGIN_SPEC)
            .route_view(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "AnswerLinkedAccountLogin",
                {
                    let svc = ::std::sync::Arc::clone(&self);
                    ::connectrpc::view_handler_fn(move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::AnswerLinkedAccountLoginRequestView<
                                'static,
                            >,
                        >,
                        format|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::AnswerLinkedAccountLoginRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.answer_linked_account_login(ctx, sreq)
                                .await?
                                .encode::<
                                    crate::proto::mavio::user::v1::AnswerLinkedAccountLoginResponse,
                                >(format)
                        }
                    })
                },
            )
            .with_spec(ACCOUNT_LINK_SERVICE_ANSWER_LINKED_ACCOUNT_LOGIN_SPEC)
            .route_view(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "CancelLinkedAccountLogin",
                {
                    let svc = ::std::sync::Arc::clone(&self);
                    ::connectrpc::view_handler_fn(move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::CancelLinkedAccountLoginRequestView<
                                'static,
                            >,
                        >,
                        format|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::CancelLinkedAccountLoginRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.cancel_linked_account_login(ctx, sreq)
                                .await?
                                .encode::<
                                    crate::proto::mavio::user::v1::CancelLinkedAccountLoginResponse,
                                >(format)
                        }
                    })
                },
            )
            .with_spec(ACCOUNT_LINK_SERVICE_CANCEL_LINKED_ACCOUNT_LOGIN_SPEC)
            .route_view(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "DisconnectLinkedAccount",
                {
                    let svc = ::std::sync::Arc::clone(&self);
                    ::connectrpc::view_handler_fn(move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::DisconnectLinkedAccountRequestView<
                                'static,
                            >,
                        >,
                        format|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::DisconnectLinkedAccountRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.disconnect_linked_account(ctx, sreq)
                                .await?
                                .encode::<
                                    crate::proto::mavio::user::v1::DisconnectLinkedAccountResponse,
                                >(format)
                        }
                    })
                },
            )
            .with_spec(ACCOUNT_LINK_SERVICE_DISCONNECT_LINKED_ACCOUNT_SPEC)
            .route_view(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "VerifyLinkedAccount",
                {
                    let svc = ::std::sync::Arc::clone(&self);
                    ::connectrpc::view_handler_fn(move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::VerifyLinkedAccountRequestView<
                                'static,
                            >,
                        >,
                        format|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::VerifyLinkedAccountRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.verify_linked_account(ctx, sreq)
                                .await?
                                .encode::<
                                    crate::proto::mavio::user::v1::VerifyLinkedAccountResponse,
                                >(format)
                        }
                    })
                },
            )
            .with_spec(ACCOUNT_LINK_SERVICE_VERIFY_LINKED_ACCOUNT_SPEC)
            .route_view(
                ACCOUNT_LINK_SERVICE_SERVICE_NAME,
                "SetSharedAccountFallback",
                {
                    let svc = ::std::sync::Arc::clone(&self);
                    ::connectrpc::view_handler_fn(move |
                        ctx,
                        req: ::buffa::view::OwnedView<
                            crate::proto::mavio::user::v1::__buffa::view::SetSharedAccountFallbackRequestView<
                                'static,
                            >,
                        >,
                        format|
                    {
                        let svc = ::std::sync::Arc::clone(&svc);
                        async move {
                            let sreq = ::connectrpc::ServiceRequest::<
                                crate::proto::mavio::user::v1::SetSharedAccountFallbackRequest,
                            >::from_parts(req.reborrow(), req.bytes());
                            svc.set_shared_account_fallback(ctx, sreq)
                                .await?
                                .encode::<
                                    crate::proto::mavio::user::v1::SetSharedAccountFallbackResponse,
                                >(format)
                        }
                    })
                },
            )
            .with_spec(ACCOUNT_LINK_SERVICE_SET_SHARED_ACCOUNT_FALLBACK_SPEC)
    }
}
/// Type-inference marker used by [`Router::add_service`](::connectrpc::Router::add_service).
#[doc(hidden)]
pub struct AccountLinkServiceRegisterMarker;
impl<
    S: AccountLinkService,
> ::connectrpc::ServiceRegister<AccountLinkServiceRegisterMarker>
for ::std::sync::Arc<S> {
    fn register_service(self, router: ::connectrpc::Router) -> ::connectrpc::Router {
        <S as AccountLinkServiceExt>::register(self, router)
    }
}
/// Monomorphic dispatcher for `AccountLinkService`.
///
/// Unlike `.register(Router)` which type-erases each method into an `Arc<dyn ErasedHandler>` stored in a `HashMap`, this struct dispatches via a compile-time `match` on method name: no vtable, no hash lookup.
///
/// # Example
///
/// ```rust,ignore
/// use connectrpc::ConnectRpcService;
///
/// let server = AccountLinkServiceServer::new(MyImpl);
/// let service = ConnectRpcService::new(server);
/// // hand `service` to axum/hyper as a fallback_service
/// ```
pub struct AccountLinkServiceServer<T> {
    inner: ::std::sync::Arc<T>,
}
impl<T: AccountLinkService> AccountLinkServiceServer<T> {
    /// Wrap a service implementation in a monomorphic dispatcher.
    pub fn new(service: T) -> Self {
        Self {
            inner: ::std::sync::Arc::new(service),
        }
    }
    /// Wrap an already-`Arc`'d service implementation.
    pub fn from_arc(inner: ::std::sync::Arc<T>) -> Self {
        Self { inner }
    }
}
impl<T> Clone for AccountLinkServiceServer<T> {
    fn clone(&self) -> Self {
        Self {
            inner: ::std::sync::Arc::clone(&self.inner),
        }
    }
}
impl<T: AccountLinkService> ::connectrpc::Dispatcher for AccountLinkServiceServer<T> {
    #[inline]
    fn lookup(
        &self,
        path: &str,
    ) -> Option<::connectrpc::dispatcher::codegen::MethodDescriptor> {
        let method = path.strip_prefix("mavio.user.v1.AccountLinkService/")?;
        match method {
            "ListLinkedAccounts" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::unary(true)
                        .with_spec(ACCOUNT_LINK_SERVICE_LIST_LINKED_ACCOUNTS_SPEC),
                )
            }
            "StartLinkedAccountLogin" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::unary(false)
                        .with_spec(ACCOUNT_LINK_SERVICE_START_LINKED_ACCOUNT_LOGIN_SPEC),
                )
            }
            "GetLinkedAccountLogin" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::unary(true)
                        .with_spec(ACCOUNT_LINK_SERVICE_GET_LINKED_ACCOUNT_LOGIN_SPEC),
                )
            }
            "WatchLinkedAccountLogin" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::server_streaming()
                        .with_spec(ACCOUNT_LINK_SERVICE_WATCH_LINKED_ACCOUNT_LOGIN_SPEC),
                )
            }
            "AnswerLinkedAccountLogin" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::unary(false)
                        .with_spec(ACCOUNT_LINK_SERVICE_ANSWER_LINKED_ACCOUNT_LOGIN_SPEC),
                )
            }
            "CancelLinkedAccountLogin" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::unary(false)
                        .with_spec(ACCOUNT_LINK_SERVICE_CANCEL_LINKED_ACCOUNT_LOGIN_SPEC),
                )
            }
            "DisconnectLinkedAccount" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::unary(false)
                        .with_spec(ACCOUNT_LINK_SERVICE_DISCONNECT_LINKED_ACCOUNT_SPEC),
                )
            }
            "VerifyLinkedAccount" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::unary(false)
                        .with_spec(ACCOUNT_LINK_SERVICE_VERIFY_LINKED_ACCOUNT_SPEC),
                )
            }
            "SetSharedAccountFallback" => {
                Some(
                    ::connectrpc::dispatcher::codegen::MethodDescriptor::unary(false)
                        .with_spec(ACCOUNT_LINK_SERVICE_SET_SHARED_ACCOUNT_FALLBACK_SPEC),
                )
            }
            _ => None,
        }
    }
    fn call_unary(
        &self,
        path: &str,
        ctx: ::connectrpc::RequestContext,
        request: ::connectrpc::Payload,
        format: ::connectrpc::CodecFormat,
    ) -> ::connectrpc::dispatcher::codegen::UnaryResult {
        let Some(method) = path.strip_prefix("mavio.user.v1.AccountLinkService/") else {
            return ::connectrpc::dispatcher::codegen::unimplemented_unary(path);
        };
        let _ = (&ctx, &request, &format);
        match method {
            "ListLinkedAccounts" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::ListLinkedAccountsRequest,
                    >(request.encoded()?, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::ListLinkedAccountsRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::ListLinkedAccountsRequest,
                    >::from_parts(&req, &body);
                    svc.list_linked_accounts(ctx, req)
                        .await?
                        .encode::<
                            crate::proto::mavio::user::v1::ListLinkedAccountsResponse,
                        >(format)
                })
            }
            "StartLinkedAccountLogin" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::StartLinkedAccountLoginRequest,
                    >(request.encoded()?, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::StartLinkedAccountLoginRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::StartLinkedAccountLoginRequest,
                    >::from_parts(&req, &body);
                    svc.start_linked_account_login(ctx, req)
                        .await?
                        .encode::<
                            crate::proto::mavio::user::v1::StartLinkedAccountLoginResponse,
                        >(format)
                })
            }
            "GetLinkedAccountLogin" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::GetLinkedAccountLoginRequest,
                    >(request.encoded()?, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::GetLinkedAccountLoginRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::GetLinkedAccountLoginRequest,
                    >::from_parts(&req, &body);
                    svc.get_linked_account_login(ctx, req)
                        .await?
                        .encode::<
                            crate::proto::mavio::user::v1::GetLinkedAccountLoginResponse,
                        >(format)
                })
            }
            "AnswerLinkedAccountLogin" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::AnswerLinkedAccountLoginRequest,
                    >(request.encoded()?, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::AnswerLinkedAccountLoginRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::AnswerLinkedAccountLoginRequest,
                    >::from_parts(&req, &body);
                    svc.answer_linked_account_login(ctx, req)
                        .await?
                        .encode::<
                            crate::proto::mavio::user::v1::AnswerLinkedAccountLoginResponse,
                        >(format)
                })
            }
            "CancelLinkedAccountLogin" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::CancelLinkedAccountLoginRequest,
                    >(request.encoded()?, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::CancelLinkedAccountLoginRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::CancelLinkedAccountLoginRequest,
                    >::from_parts(&req, &body);
                    svc.cancel_linked_account_login(ctx, req)
                        .await?
                        .encode::<
                            crate::proto::mavio::user::v1::CancelLinkedAccountLoginResponse,
                        >(format)
                })
            }
            "DisconnectLinkedAccount" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::DisconnectLinkedAccountRequest,
                    >(request.encoded()?, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::DisconnectLinkedAccountRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::DisconnectLinkedAccountRequest,
                    >::from_parts(&req, &body);
                    svc.disconnect_linked_account(ctx, req)
                        .await?
                        .encode::<
                            crate::proto::mavio::user::v1::DisconnectLinkedAccountResponse,
                        >(format)
                })
            }
            "VerifyLinkedAccount" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::VerifyLinkedAccountRequest,
                    >(request.encoded()?, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::VerifyLinkedAccountRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::VerifyLinkedAccountRequest,
                    >::from_parts(&req, &body);
                    svc.verify_linked_account(ctx, req)
                        .await?
                        .encode::<
                            crate::proto::mavio::user::v1::VerifyLinkedAccountResponse,
                        >(format)
                })
            }
            "SetSharedAccountFallback" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::SetSharedAccountFallbackRequest,
                    >(request.encoded()?, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::SetSharedAccountFallbackRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::SetSharedAccountFallbackRequest,
                    >::from_parts(&req, &body);
                    svc.set_shared_account_fallback(ctx, req)
                        .await?
                        .encode::<
                            crate::proto::mavio::user::v1::SetSharedAccountFallbackResponse,
                        >(format)
                })
            }
            _ => ::connectrpc::dispatcher::codegen::unimplemented_unary(path),
        }
    }
    fn call_server_streaming(
        &self,
        path: &str,
        ctx: ::connectrpc::RequestContext,
        request: ::buffa::bytes::Bytes,
        format: ::connectrpc::CodecFormat,
    ) -> ::connectrpc::dispatcher::codegen::StreamingResult {
        let Some(method) = path.strip_prefix("mavio.user.v1.AccountLinkService/") else {
            return ::connectrpc::dispatcher::codegen::unimplemented_streaming(path);
        };
        let _ = (&ctx, &request, &format);
        match method {
            "WatchLinkedAccountLogin" => {
                let svc = ::std::sync::Arc::clone(&self.inner);
                Box::pin(async move {
                    let body = ::connectrpc::dispatcher::codegen::request_proto_bytes::<
                        crate::proto::mavio::user::v1::WatchLinkedAccountLoginRequest,
                    >(request, format)?;
                    let req: crate::proto::mavio::user::v1::__buffa::view::WatchLinkedAccountLoginRequestView<
                        '_,
                    > = ::connectrpc::dispatcher::codegen::decode_borrowed_request_view(
                        &body,
                        ctx.decode_options(),
                    )?;
                    let req = ::connectrpc::ServiceRequest::<
                        crate::proto::mavio::user::v1::WatchLinkedAccountLoginRequest,
                    >::from_parts(&req, &body);
                    let resp = svc.watch_linked_account_login(ctx, req).await?;
                    Ok(
                        resp
                            .map_body(|s| ::connectrpc::dispatcher::codegen::encode_response_stream::<
                                crate::proto::mavio::user::v1::WatchLinkedAccountLoginResponse,
                                _,
                                _,
                            >(s, format)),
                    )
                })
            }
            _ => ::connectrpc::dispatcher::codegen::unimplemented_streaming(path),
        }
    }
    fn call_client_streaming(
        &self,
        path: &str,
        ctx: ::connectrpc::RequestContext,
        requests: ::connectrpc::dispatcher::codegen::RequestStream,
        format: ::connectrpc::CodecFormat,
    ) -> ::connectrpc::dispatcher::codegen::UnaryResult {
        let Some(method) = path.strip_prefix("mavio.user.v1.AccountLinkService/") else {
            return ::connectrpc::dispatcher::codegen::unimplemented_unary(path);
        };
        let _ = (&ctx, &requests, &format);
        match method {
            _ => ::connectrpc::dispatcher::codegen::unimplemented_unary(path),
        }
    }
    fn call_bidi_streaming(
        &self,
        path: &str,
        ctx: ::connectrpc::RequestContext,
        requests: ::connectrpc::dispatcher::codegen::RequestStream,
        format: ::connectrpc::CodecFormat,
    ) -> ::connectrpc::dispatcher::codegen::StreamingResult {
        let Some(method) = path.strip_prefix("mavio.user.v1.AccountLinkService/") else {
            return ::connectrpc::dispatcher::codegen::unimplemented_streaming(path);
        };
        let _ = (&ctx, &requests, &format);
        match method {
            _ => ::connectrpc::dispatcher::codegen::unimplemented_streaming(path),
        }
    }
}
/// Client for this service.
///
/// Generic over `T: ClientTransport`. For **gRPC** (HTTP/2), use
/// `Http2Connection` — it has honest `poll_ready` and composes with
/// `tower::balance` for multi-connection load balancing. For **Connect
/// over HTTP/1.1** (or unknown protocol), use `HttpClient`.
///
/// # Example (gRPC / HTTP/2)
///
/// ```rust,ignore
/// use connectrpc::client::{Http2Connection, ClientConfig};
/// use connectrpc::Protocol;
///
/// let uri: http::Uri = "http://localhost:8080".parse()?;
/// let conn = Http2Connection::connect_plaintext(uri.clone()).await?.shared(1024);
/// let config = ClientConfig::new(uri).with_protocol(Protocol::Grpc);
///
/// let client = AccountLinkServiceClient::new(conn, config);
/// let response = client.list_linked_accounts(request).await?;
/// ```
///
/// # Example (Connect / HTTP/1.1 or ALPN)
///
/// ```rust,ignore
/// use connectrpc::client::{HttpClient, ClientConfig};
///
/// let http = HttpClient::plaintext();  // cleartext http:// only
/// let config = ClientConfig::new("http://localhost:8080".parse()?);
///
/// let client = AccountLinkServiceClient::new(http, config);
/// let response = client.list_linked_accounts(request).await?;
/// ```
///
/// # Working with the response
///
/// Unary calls return [`UnaryResponse<OwnedView<FooView>>`](::connectrpc::client::UnaryResponse).
/// [`view()`](::connectrpc::client::UnaryResponse::view) borrows the response
/// message, so field access is zero-copy:
///
/// ```rust,ignore
/// let resp = client.list_linked_accounts(request).await?;
/// let name: &str = resp.view().name;  // borrow into the response buffer
/// ```
///
/// If you need the owned struct (e.g. to store or pass by value), use
/// [`into_owned()`](::connectrpc::client::UnaryResponse::into_owned):
///
/// ```rust,ignore
/// let owned = client.list_linked_accounts(request).await?.into_owned();
/// ```
///
/// [`into_view()`](::connectrpc::client::UnaryResponse::into_view) keeps the
/// zero-copy decoded body (an `OwnedView`) without copying; field access on it
/// goes through `.reborrow()`. Streaming responses yield one
/// [`StreamMessage`](::connectrpc::StreamMessage) per received message from
/// `.message().await` — read fields zero-copy through the generated accessor
/// methods (`msg.name()`) or `.view()`, or convert with `.to_owned_message()`.
#[derive(Clone)]
pub struct AccountLinkServiceClient<T> {
    transport: T,
    config: ::connectrpc::client::ClientConfig,
}
impl<T> AccountLinkServiceClient<T>
where
    T: ::connectrpc::client::ClientTransport,
    <T::ResponseBody as ::connectrpc::http_body::Body>::Error: ::std::fmt::Display,
{
    /// Create a new client with the given transport and configuration.
    pub fn new(transport: T, config: ::connectrpc::client::ClientConfig) -> Self {
        Self { transport, config }
    }
    /// Get the client configuration.
    pub fn config(&self) -> &::connectrpc::client::ClientConfig {
        &self.config
    }
    /// Get a mutable reference to the client configuration.
    pub fn config_mut(&mut self) -> &mut ::connectrpc::client::ClientConfig {
        &mut self.config
    }
    /// Call the ListLinkedAccounts RPC. Sends a request to /mavio.user.v1.AccountLinkService/ListLinkedAccounts.
    pub async fn list_linked_accounts(
        &self,
        request: crate::proto::mavio::user::v1::ListLinkedAccountsRequest,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::ListLinkedAccountsResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.list_linked_accounts_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the ListLinkedAccounts RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn list_linked_accounts_with_options(
        &self,
        request: crate::proto::mavio::user::v1::ListLinkedAccountsRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::ListLinkedAccountsResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_unary(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_LIST_LINKED_ACCOUNTS_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
    /// Call the StartLinkedAccountLogin RPC. Sends a request to /mavio.user.v1.AccountLinkService/StartLinkedAccountLogin.
    pub async fn start_linked_account_login(
        &self,
        request: crate::proto::mavio::user::v1::StartLinkedAccountLoginRequest,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::StartLinkedAccountLoginResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.start_linked_account_login_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the StartLinkedAccountLogin RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn start_linked_account_login_with_options(
        &self,
        request: crate::proto::mavio::user::v1::StartLinkedAccountLoginRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::StartLinkedAccountLoginResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_unary(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_START_LINKED_ACCOUNT_LOGIN_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
    /// Call the GetLinkedAccountLogin RPC. Sends a request to /mavio.user.v1.AccountLinkService/GetLinkedAccountLogin.
    pub async fn get_linked_account_login(
        &self,
        request: crate::proto::mavio::user::v1::GetLinkedAccountLoginRequest,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::GetLinkedAccountLoginResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.get_linked_account_login_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the GetLinkedAccountLogin RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn get_linked_account_login_with_options(
        &self,
        request: crate::proto::mavio::user::v1::GetLinkedAccountLoginRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::GetLinkedAccountLoginResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_unary(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_GET_LINKED_ACCOUNT_LOGIN_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
    /// Call the WatchLinkedAccountLogin RPC. Sends a request to /mavio.user.v1.AccountLinkService/WatchLinkedAccountLogin.
    pub async fn watch_linked_account_login(
        &self,
        request: crate::proto::mavio::user::v1::WatchLinkedAccountLoginRequest,
    ) -> Result<
        ::connectrpc::client::ServerStream<
            T::ResponseBody,
            crate::proto::mavio::user::v1::__buffa::view::WatchLinkedAccountLoginResponseView<
                'static,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.watch_linked_account_login_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the WatchLinkedAccountLogin RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn watch_linked_account_login_with_options(
        &self,
        request: crate::proto::mavio::user::v1::WatchLinkedAccountLoginRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::ServerStream<
            T::ResponseBody,
            crate::proto::mavio::user::v1::__buffa::view::WatchLinkedAccountLoginResponseView<
                'static,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_server_stream(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_WATCH_LINKED_ACCOUNT_LOGIN_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
    /// Call the AnswerLinkedAccountLogin RPC. Sends a request to /mavio.user.v1.AccountLinkService/AnswerLinkedAccountLogin.
    pub async fn answer_linked_account_login(
        &self,
        request: crate::proto::mavio::user::v1::AnswerLinkedAccountLoginRequest,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::AnswerLinkedAccountLoginResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.answer_linked_account_login_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the AnswerLinkedAccountLogin RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn answer_linked_account_login_with_options(
        &self,
        request: crate::proto::mavio::user::v1::AnswerLinkedAccountLoginRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::AnswerLinkedAccountLoginResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_unary(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_ANSWER_LINKED_ACCOUNT_LOGIN_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
    /// Call the CancelLinkedAccountLogin RPC. Sends a request to /mavio.user.v1.AccountLinkService/CancelLinkedAccountLogin.
    pub async fn cancel_linked_account_login(
        &self,
        request: crate::proto::mavio::user::v1::CancelLinkedAccountLoginRequest,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::CancelLinkedAccountLoginResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.cancel_linked_account_login_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the CancelLinkedAccountLogin RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn cancel_linked_account_login_with_options(
        &self,
        request: crate::proto::mavio::user::v1::CancelLinkedAccountLoginRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::CancelLinkedAccountLoginResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_unary(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_CANCEL_LINKED_ACCOUNT_LOGIN_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
    /// Call the DisconnectLinkedAccount RPC. Sends a request to /mavio.user.v1.AccountLinkService/DisconnectLinkedAccount.
    pub async fn disconnect_linked_account(
        &self,
        request: crate::proto::mavio::user::v1::DisconnectLinkedAccountRequest,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::DisconnectLinkedAccountResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.disconnect_linked_account_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the DisconnectLinkedAccount RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn disconnect_linked_account_with_options(
        &self,
        request: crate::proto::mavio::user::v1::DisconnectLinkedAccountRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::DisconnectLinkedAccountResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_unary(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_DISCONNECT_LINKED_ACCOUNT_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
    /// Call the VerifyLinkedAccount RPC. Sends a request to /mavio.user.v1.AccountLinkService/VerifyLinkedAccount.
    pub async fn verify_linked_account(
        &self,
        request: crate::proto::mavio::user::v1::VerifyLinkedAccountRequest,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::VerifyLinkedAccountResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.verify_linked_account_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the VerifyLinkedAccount RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn verify_linked_account_with_options(
        &self,
        request: crate::proto::mavio::user::v1::VerifyLinkedAccountRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::VerifyLinkedAccountResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_unary(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_VERIFY_LINKED_ACCOUNT_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
    /// Call the SetSharedAccountFallback RPC. Sends a request to /mavio.user.v1.AccountLinkService/SetSharedAccountFallback.
    pub async fn set_shared_account_fallback(
        &self,
        request: crate::proto::mavio::user::v1::SetSharedAccountFallbackRequest,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::SetSharedAccountFallbackResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        self.set_shared_account_fallback_with_options(
                request,
                ::connectrpc::client::CallOptions::default(),
            )
            .await
    }
    /// Call the SetSharedAccountFallback RPC with explicit per-call options. Options override [`ClientConfig`](::connectrpc::client::ClientConfig) defaults.
    pub async fn set_shared_account_fallback_with_options(
        &self,
        request: crate::proto::mavio::user::v1::SetSharedAccountFallbackRequest,
        options: ::connectrpc::client::CallOptions,
    ) -> Result<
        ::connectrpc::client::UnaryResponse<
            ::buffa::view::OwnedView<
                crate::proto::mavio::user::v1::__buffa::view::SetSharedAccountFallbackResponseView<
                    'static,
                >,
            >,
        >,
        ::connectrpc::ConnectError,
    > {
        ::connectrpc::client::call_unary(
                &self.transport,
                &self.config,
                ACCOUNT_LINK_SERVICE_SET_SHARED_ACCOUNT_FALLBACK_SPEC
                    .with_origin(::connectrpc::SpecOrigin::Client),
                request,
                options,
            )
            .await
    }
}

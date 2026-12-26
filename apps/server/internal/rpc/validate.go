package rpc

import (
	"context"
	"fmt"

	"buf.build/go/protovalidate"
	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
)

// NewValidateInterceptor rejects incoming requests that break their
// protovalidate rules with INVALID_ARGUMENT.
func NewValidateInterceptor() (connect.ServerInterceptor, error) {
	v, err := protovalidate.New()
	if err != nil {
		return nil, fmt.Errorf("protovalidate: %w", err)
	}
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			return next(ctx, spec, validatingStream{ServerStream: stream, v: v})
		}
	}, nil
}

type validatingStream struct {
	connect.ServerStream
	v protovalidate.Validator
}

func (s validatingStream) Receive(msg any) error {
	if err := s.ServerStream.Receive(msg); err != nil {
		return err
	}
	if m, ok := msg.(proto.Message); ok {
		if err := s.v.Validate(m); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
	}
	return nil
}

package rpc

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/libs/core"
	design "github.com/mavioai/mavio/libs/design/gen/go"
	"github.com/mavioai/mavio/libs/library"
)

// connectError maps domain errors to Connect codes. Unexpected errors are
// logged and hidden from the client, but for the text people read that
// explains them (core.ExplainedError).
func connectError(ctx context.Context, err error) error {
	var ce *connect.Error
	switch {
	case errors.As(err, &ce):
		if ce.IsRemote() {
			out := connect.NewError(ce.Code(), ce.Message()).WithCause(ce)
			for _, d := range ce.Details() {
				out = out.WithDetail(d)
			}
			return out
		}
		return ce
	case errors.Is(err, core.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err.Error()).WithCause(err)
	case errors.Is(err, core.ErrConflict):
		return connect.NewError(connect.CodeAlreadyExists, err.Error()).WithCause(err)
	case errors.Is(err, core.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	case errors.Is(err, core.ErrForbidden):
		return connect.NewError(connect.CodePermissionDenied, err.Error()).WithCause(err)
	case errors.Is(err, library.ErrNoProvider):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err.Error()).WithCause(err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err.Error()).WithCause(err)
	}
	slog.ErrorContext(ctx, "request failed", "err", err)
	if t, ok := core.TextOf(err); ok {
		hidden := &core.ExplainedError{Err: errors.New(formatText(design.SourceLocale, t, "internal error")), Text: t}
		return connect.NewError(connect.CodeInternal, hidden.Error()).WithCause(hidden)
	}
	return connect.NewError(connect.CodeInternal, "internal error")
}

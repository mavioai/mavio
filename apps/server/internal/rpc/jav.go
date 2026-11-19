package rpc

import (
	"context"

	javv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1/javv1connect"
)

// JAVService tells whether JAV is available on the server and to the
// caller (docs/jav.md §5).
type JAVService struct {
	// Available reports whether a plugin provides JAV metadata; nil
	// reports none.
	Available func() bool
}

var _ javv1connect.JAVServiceHandler = (*JAVService)(nil)

// GetState reports whether JAV is available and whether the caller may see
// adult content.
func (s *JAVService) GetState(ctx context.Context, _ *javv1.GetStateRequest) (*javv1.GetStateResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	available := s.Available != nil && s.Available()
	u := p.User
	u.NoAdult = false
	access := u.EffectiveAccess()
	return javv1.GetStateResponse_builder{Available: &available, Allowed: new(!access.HideAdult)}.Build(), nil
}

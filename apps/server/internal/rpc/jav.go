package rpc

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	javv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1/javv1connect"
)

// JAVService tells whether JAV is available on the server and to the
// caller, and sets where the caller sees adult content (docs/jav.md §5,
// §10).
type JAVService struct {
	// Available reports whether a plugin provides JAV metadata; nil
	// reports none.
	Available func() bool
	Store     core.Store
	// AdultChanged tells the devices whose sessions want that the adult
	// content they see changed; nil tells none.
	AdultChanged func(ctx context.Context, want func(core.AuthSession) bool)
}

var _ javv1connect.JAVServiceHandler = (*JAVService)(nil)

// adultPlacements maps the placements of the API.
var adultPlacements = map[core.AdultPlacement]javv1.AdultPlacement{
	core.AdultSeparate: javv1.AdultPlacement_ADULT_PLACEMENT_UNSPECIFIED,
	core.AdultHidden:   javv1.AdultPlacement_ADULT_PLACEMENT_HIDDEN,
	core.AdultMixed:    javv1.AdultPlacement_ADULT_PLACEMENT_MIXED,
}

func (s *JAVService) available() bool { return s.Available != nil && s.Available() }

// GetState reports whether JAV is available, whether the caller may see
// adult content, where, whether the caller's device hides it, and whether,
// all of these taken, the caller sees it.
func (s *JAVService) GetState(ctx context.Context, _ *javv1.GetStateRequest) (*javv1.GetStateResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	available := s.available()
	// The interceptor hides adult content from the principal while JAV is
	// unavailable or the device hides it.
	access := p.User.EffectiveAccess()
	return javv1.GetStateResponse_builder{
		Available:    &available,
		Allowed:      new(p.User.MayAdult()),
		Placement:    new(adultPlacements[p.User.AdultPlacement]),
		DeviceHidden: &p.Session.HideAdult,
		Visible:      new(available && !access.HideAdult),
	}.Build(), nil
}

// SetAdultPlacement sets where the caller sees adult content.
func (s *JAVService) SetAdultPlacement(ctx context.Context, req *javv1.SetAdultPlacementRequest) (*javv1.SetAdultPlacementResponse, error) {
	p, err := s.principal(ctx)
	if err != nil {
		return nil, err
	}
	if p.User.ID.IsZero() || !p.User.MayAdult() {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("adult content is not allowed"))
	}
	var placement core.AdultPlacement
	for cp, pp := range adultPlacements {
		if pp == req.GetPlacement() {
			placement = cp
		}
	}
	err = s.Store.InTx(ctx, func(tx core.Store) error {
		u, err := tx.Users().Get(ctx, p.User.ID)
		if err != nil {
			return err
		}
		u.AdultPlacement = placement
		return tx.Users().Update(ctx, &u)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	s.changed(ctx, func(sess core.AuthSession) bool { return sess.UserID == p.User.ID })
	return &javv1.SetAdultPlacementResponse{}, nil
}

// SetDeviceHidden hides or shows adult content on a device: the device's
// own user or an administrator hides it, an administrator alone shows it.
func (s *JAVService) SetDeviceHidden(ctx context.Context, req *javv1.SetDeviceHiddenRequest) (*javv1.SetDeviceHiddenResponse, error) {
	p, err := s.principal(ctx)
	if err != nil {
		return nil, err
	}
	target := p.Session
	if req.HasSessionId() {
		target, err = s.Store.AuthSessions().Get(ctx, core.MustParseID(req.GetSessionId()))
		if errors.Is(err, core.ErrNotFound) || err == nil && !p.User.IsAdmin() && target.UserID != p.User.ID {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("no such session"))
		} else if err != nil {
			return nil, connectError(ctx, err)
		}
	}
	switch {
	case target.ID.IsZero() || target.DeviceID == "":
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("the request names no device"))
	case !req.GetHidden() && !p.User.IsAdmin():
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only an administrator shows adult content on a device again"))
	}
	if err := s.Store.AuthSessions().SetHideAdult(ctx, target.DeviceID, req.GetHidden()); err != nil {
		return nil, connectError(ctx, err)
	}
	s.changed(ctx, func(sess core.AuthSession) bool { return sess.DeviceID == target.DeviceID })
	return &javv1.SetDeviceHiddenResponse{}, nil
}

// principal returns the caller while JAV is available.
func (s *JAVService) principal(ctx context.Context) (p auth.Principal, err error) {
	if p, err = principal(ctx); err != nil {
		return p, err
	}
	if !s.available() {
		return p, connect.NewError(connect.CodeFailedPrecondition, errors.New("JAV is not available"))
	}
	return p, nil
}

func (s *JAVService) changed(ctx context.Context, want func(core.AuthSession) bool) {
	if s.AdultChanged != nil {
		s.AdultChanged(ctx, want)
	}
}

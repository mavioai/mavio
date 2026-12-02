package app

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"connectrpc.com/connect"

	javv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1/javv1connect"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"
)

// fakeJAV serves the server's JAV state: without JAV unless a test makes
// it available, the user allowed adult content and placing it separately.
// Hiding adult content on a device marks the device's session.
type fakeJAV struct {
	javv1connect.UnimplementedJAVServiceHandler
	f *fakeCore

	available, notAllowed bool
	placement             javv1.AdultPlacement
	// placements are the placements set, in order.
	placements []javv1.AdultPlacement
}

func (f *fakeCore) handleJAV(mux *http.ServeMux) {
	f.jav = &fakeJAV{f: f}
	mux.Handle(javv1connect.NewJAVServiceHandler(f.jav))
}

// session returns the session of id, or this device's when id is empty.
func (j *fakeJAV) session(id string) *sessionv1.Session {
	i := slices.IndexFunc(j.f.sessions, func(s *sessionv1.Session) bool {
		return id == "" && s.GetCurrent() || id != "" && s.GetId() == id
	})
	if i < 0 {
		return nil
	}
	return j.f.sessions[i]
}

func (j *fakeJAV) GetState(context.Context, *javv1.GetStateRequest) (*javv1.GetStateResponse, error) {
	j.f.mu.Lock()
	defer j.f.mu.Unlock()
	allowed := j.available && !j.notAllowed
	hidden := j.session("").GetHideAdult()
	return javv1.GetStateResponse_builder{
		Available: new(j.available), Allowed: new(allowed), Placement: new(j.placement), DeviceHidden: new(hidden),
		Visible: new(allowed && !hidden && j.placement != javv1.AdultPlacement_ADULT_PLACEMENT_HIDDEN),
	}.Build(), nil
}

func (j *fakeJAV) SetAdultPlacement(_ context.Context, r *javv1.SetAdultPlacementRequest) (*javv1.SetAdultPlacementResponse, error) {
	j.f.mu.Lock()
	defer j.f.mu.Unlock()
	j.placement = r.GetPlacement()
	j.placements = append(j.placements, r.GetPlacement())
	return &javv1.SetAdultPlacementResponse{}, nil
}

func (j *fakeJAV) SetDeviceHidden(_ context.Context, r *javv1.SetDeviceHiddenRequest) (*javv1.SetDeviceHiddenResponse, error) {
	j.f.mu.Lock()
	defer j.f.mu.Unlock()
	if !j.available {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("JAV is not available"))
	}
	s := j.session(r.GetSessionId())
	if s == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such session"))
	}
	admin := !j.f.notAdmin
	switch {
	case !r.GetHidden() && !admin:
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only an administrator shows adult content again"))
	case r.HasSessionId() && !s.GetCurrent() && !admin:
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("not your device"))
	}
	s.SetHideAdult(r.GetHidden())
	return &javv1.SetDeviceHiddenResponse{}, nil
}

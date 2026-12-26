package rpc

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	javv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1/javv1connect"
)

// TestJAVAdultSwitches sets a user's placement and a device's switch, and
// checks who may change them and what the state then reads.
func TestJAVAdultSwitches(t *testing.T) {
	ctx := t.Context()
	db := openStore(t)
	admin := core.User{Name: "admin", Kind: core.UserAdmin}
	alice := core.User{Name: "alice", Kind: core.UserMember, Access: core.LibraryAccess{AllowAdult: true}}
	bob := core.User{Name: "bob", Kind: core.UserMember}
	sessions := map[string]core.AuthSession{}
	for _, u := range []*core.User{&admin, &alice, &bob} {
		if err := db.Users().Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		sess := core.AuthSession{UserID: u.ID, DeviceKey: deviceKey(t), DeviceID: u.Name + "-device"}
		if err := db.AuthSessions().Create(ctx, &sess); err != nil {
			t.Fatal(err)
		}
		sessions[u.Name] = sess
	}
	// bob also signs in on alice's device.
	shared := core.AuthSession{UserID: bob.ID, DeviceKey: deviceKey(t), DeviceID: "alice-device"}
	if err := db.AuthSessions().Create(ctx, &shared); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var notified []core.ID
	available := true
	svc := &JAVService{
		Available: func() bool { return available },
		Store:     db,
		AdultChanged: func(ctx context.Context, want func(core.AuthSession) bool) {
			mu.Lock()
			defer mu.Unlock()
			notified = nil
			for _, id := range []core.ID{sessions["admin"].ID, sessions["alice"].ID, sessions["bob"].ID, shared.ID} {
				if sess, err := db.AuthSessions().Get(ctx, id); err == nil && want(sess) {
					notified = append(notified, id)
				}
			}
		},
	}
	// Requests carry their session's ID; the user and the device's switch
	// are those the store holds, as the auth interceptor resolves them.
	authn := func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			var sessID string
			if ci, ok := connect.CallInfoForServerContext(ctx); ok {
				sessID = ci.RequestHeader().Get("Session")
			}
			sess, err := db.AuthSessions().Get(ctx, core.MustParseID(sessID))
			if err != nil {
				return connect.NewError(connect.CodeUnauthenticated, err.Error()).WithCause(err)
			}
			u, err := db.Users().Get(ctx, sess.UserID)
			if err != nil {
				return err
			}
			u.NoAdult = !available || sess.HideAdult
			return next(auth.WithPrincipal(ctx, auth.Principal{User: u, Session: sess}), spec, stream)
		}
	}
	validate, err := NewValidateInterceptor()
	if err != nil {
		t.Fatal(err)
	}
	cs := connect.NewServer(authn, validate)
	javv1connect.RegisterJAVServiceHandler(cs, svc)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, cs)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	client := func(sess core.AuthSession) javv1connect.JAVServiceClient {
		return javv1connect.NewJAVServiceClient(rpcClient(http.DefaultClient, srv.URL, func(next connect.ClientFunc) connect.ClientFunc {
			return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
				ci, ok := connect.CallInfoForClientContext(ctx)
				if !ok {
					ctx, ci = connect.NewClientContext(ctx)
				}
				ci.RequestHeader().Set("Session", sess.ID.String())
				return next(ctx, spec)
			}
		}))
	}
	state := func(sess core.AuthSession) *javv1.GetStateResponse {
		t.Helper()
		res, err := client(sess).GetState(ctx, &javv1.GetStateRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	// Permission and visibility.
	for name, want := range map[string]bool{"admin": true, "alice": true, "bob": false} {
		if got := state(sessions[name]); got.GetAllowed() != want || got.GetVisible() != want {
			t.Errorf("GetState as %s: allowed, visible = %v, %v, want = %v", name, got.GetAllowed(), got.GetVisible(), want)
		}
	}

	// Placement: only a user allowed adult content sets it.
	hidden := javv1.SetAdultPlacementRequest_builder{Placement: javv1.AdultPlacement_ADULT_PLACEMENT_HIDDEN.Enum()}.Build()
	_, err = client(sessions["bob"]).SetAdultPlacement(ctx, hidden)
	wantCode(t, "SetAdultPlacement as bob", err, connect.CodePermissionDenied)
	if _, err := client(sessions["alice"]).SetAdultPlacement(ctx, hidden); err != nil {
		t.Fatal(err)
	}
	if got := state(sessions["alice"]); got.GetPlacement() != javv1.AdultPlacement_ADULT_PLACEMENT_HIDDEN || got.GetVisible() || !got.GetAllowed() {
		t.Errorf("GetState after hiding: placement, visible, allowed = %v, %v, %v, want = hidden, false, true", got.GetPlacement(), got.GetVisible(), got.GetAllowed())
	}
	if len(notified) != 1 || notified[0] != sessions["alice"].ID {
		t.Errorf("devices told of alice's placement = %v, want = alice's", notified)
	}
	if _, err := client(sessions["alice"]).SetAdultPlacement(ctx, javv1.SetAdultPlacementRequest_builder{Placement: javv1.AdultPlacement_ADULT_PLACEMENT_MIXED.Enum()}.Build()); err != nil {
		t.Fatal(err)
	}

	// The device's switch: its user hides adult content on it, for every
	// user signed in on it; only an administrator shows it again.
	hide := func(hidden bool, session *core.AuthSession) *javv1.SetDeviceHiddenRequest {
		b := javv1.SetDeviceHiddenRequest_builder{Hidden: &hidden}
		if session != nil {
			b.SessionId = new(session.ID.String())
		}
		return b.Build()
	}
	if _, err := client(sessions["alice"]).SetDeviceHidden(ctx, hide(true, nil)); err != nil {
		t.Fatal(err)
	}
	if got := state(sessions["alice"]); !got.GetDeviceHidden() || got.GetVisible() {
		t.Errorf("GetState on a hiding device: device hidden, visible = %v, %v, want = true, false", got.GetDeviceHidden(), got.GetVisible())
	}
	if got := state(shared); !got.GetDeviceHidden() {
		t.Error("GetState of another user on the hiding device: device hidden = false, want = true")
	}
	if len(notified) != 2 {
		t.Errorf("devices told of the switch = %v, want = both sessions of alice's device", notified)
	}
	_, err = client(sessions["alice"]).SetDeviceHidden(ctx, hide(false, nil))
	wantCode(t, "SetDeviceHidden off as alice", err, connect.CodePermissionDenied)
	adminSession := sessions["admin"]
	_, err = client(sessions["bob"]).SetDeviceHidden(ctx, hide(true, &adminSession))
	wantCode(t, "SetDeviceHidden of another's device as bob", err, connect.CodeNotFound)
	if _, err := client(sessions["admin"]).SetDeviceHidden(ctx, hide(false, &shared)); err != nil {
		t.Fatal(err)
	}
	if got := state(sessions["alice"]); got.GetDeviceHidden() || !got.GetVisible() || got.GetPlacement() != javv1.AdultPlacement_ADULT_PLACEMENT_MIXED {
		t.Errorf("GetState once shown again: device hidden, visible, placement = %v, %v, %v, want = false, true, mixed", got.GetDeviceHidden(), got.GetVisible(), got.GetPlacement())
	}

	// Without JAV, nothing is visible and nothing can be set.
	available = false
	if got := state(sessions["admin"]); got.GetAvailable() || got.GetVisible() || !got.GetAllowed() {
		t.Errorf("GetState without JAV: available, visible, allowed = %v, %v, %v, want = false, false, true", got.GetAvailable(), got.GetVisible(), got.GetAllowed())
	}
	_, err = client(sessions["admin"]).SetDeviceHidden(ctx, hide(true, nil))
	wantCode(t, "SetDeviceHidden without JAV", err, connect.CodeFailedPrecondition)
}

// deviceKey returns a new device's public key.
func deviceKey(t *testing.T) []byte {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

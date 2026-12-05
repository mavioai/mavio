package app

import (
	"context"

	"github.com/mavioai/mavio/libs/client-rust/capi"
	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	authv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/auth/v1"
)

// switchPin is the PIN of Kids, whom the session switches to with it.
const switchPin = "1234"

// ListSwitchableUsers lists the user signed in and the server's enabled
// users.
func (a *fakeAuth) ListSwitchableUsers(context.Context, *authv1.ListSwitchableUsersRequest) (*authv1.ListSwitchableUsersResponse, error) {
	a.f.mu.Lock()
	defer a.f.mu.Unlock()
	me := a.f.record()
	users := []*authv1.SwitchableUser{authv1.SwitchableUser_builder{Id: new(me.GetUserId()), Name: new(me.GetUserName()), Admin: new(true), Current: new(true)}.Build()}
	for _, u := range a.f.users {
		if u.GetDisabled() || u.GetId() == me.GetUserId() {
			continue
		}
		users = append(users, authv1.SwitchableUser_builder{
			Id: new(u.GetId()), Name: new(u.GetName()), Admin: new(u.GetAdmin()), Managed: new(u.GetManaged()), HasPin: new(u.GetHasPin()),
		}.Build())
	}
	return authv1.ListSwitchableUsersResponse_builder{Users: users}.Build(), nil
}

// fakeHome is the Mavio account's Home: Ann signed in, Kid with the PIN
// switchPin and the password homePassword, and the member switched to.
type fakeHome struct {
	current string
	// attempts counts Kid's wrong PINs: the second asks for a wait, the
	// third for the password.
	attempts int
}

// homePassword is Kid's password, which mavio.dev asks for after too many
// wrong PINs.
const homePassword = "pw"

// homeMembers lists the Home's members.
func (f *fakeCore) homeMembers() *capiv1.SwitchableUsers {
	var users []*capiv1.SwitchableUser
	if f.home == nil {
		return &capiv1.SwitchableUsers{}
	}
	for _, u := range []struct {
		id, name   string
		admin, pin bool
	}{{"ann", "Ann", true, false}, {"kid", "Kid", false, true}} {
		users = append(users, capiv1.SwitchableUser_builder{
			Id: u.id, Name: u.name, Admin: u.admin, Managed: !u.admin, HasPin: u.pin, Current: u.id == f.home.current,
		}.Build())
	}
	return capiv1.SwitchableUsers_builder{Users: users}.Build()
}

// switchHomeMember switches to a member of the Home as mavio.dev would:
// Kid's wrong PIN is refused, the second time with a wait and from the
// third on with a request for the password.
func (f *fakeCore) switchHomeMember(r *capiv1.SwitchHomeMember) (*capiv1.Account, error) {
	h := f.home
	if h == nil {
		return nil, &capi.Error{Code: capiv1.Error_CODE_UNAUTHENTICATED}
	}
	if r.GetAccountId() == "kid" && r.GetPin() != switchPin && r.GetPassword() != homePassword {
		h.attempts++
		switch {
		case h.attempts >= 3:
			return nil, &capi.Error{Code: capiv1.Error_CODE_PASSWORD_REQUIRED, Reason: "password_required"}
		case h.attempts == 2:
			return nil, &capi.Error{Code: capiv1.Error_CODE_WAIT, Reason: "slow_down"}
		}
		return nil, &capi.Error{Code: capiv1.Error_CODE_WRONG_PIN, Reason: "access_denied"}
	}
	h.current = r.GetAccountId()
	return capiv1.Account_builder{Id: h.current, Name: map[string]string{"ann": "Ann", "kid": "Kid"}[h.current], Api: "https://mavio.dev/api"}.Build(), nil
}

package app

import (
	"context"
	"slices"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"

	javv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1/javv1connect"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// javService returns the JAVService client of the server with id.
func (a *App) javService(id string) javv1connect.JAVServiceClient {
	return javv1connect.NewJAVServiceClient(a.connectHTTP(), serverURL(id))
}

// adultState is the state of the Adult Content section and of the
// devices' switches of adult content (docs/clients.md §6.3.35).
type adultState struct {
	// states are the JAV state of each server, for the user signed in to
	// it and this device.
	states map[string]*task[*javv1.GetStateResponse]
	saving bool  // while a change is saved
	err    error // of the last change
}

// adultPlacements are the choices of where adult content appears, in
// their order, with their strings' keys and the lines under them.
var adultPlacements = []struct {
	placement   javv1.AdultPlacement
	key, detail string
}{
	{javv1.AdultPlacement_ADULT_PLACEMENT_HIDDEN, "settings.adultHidden", ""},
	{javv1.AdultPlacement_ADULT_PLACEMENT_UNSPECIFIED, "settings.adultSeparate", "settings.adultSeparateDetail"},
	{javv1.AdultPlacement_ADULT_PLACEMENT_MIXED, "settings.adultMixed", "settings.adultMixedDetail"},
}

// javState loads the JAV state of a server, again as its content changes.
func (a *App) javState(server string) *task[*javv1.GetStateResponse] {
	st := &a.settingsState.adult
	if st.states == nil {
		st.states = map[string]*task[*javv1.GetStateResponse]{}
	}
	t := st.states[server]
	if t == nil {
		t = &task[*javv1.GetStateResponse]{}
		st.states[server] = t
	}
	return load(a, t, key("jav", server, a.generation), func(ctx context.Context) (*javv1.GetStateResponse, error) {
		return a.javService(server).GetState(ctx, &javv1.GetStateRequest{})
	})
}

// adultOffered reports whether the server chosen offers the user the
// Adult Content section: it has JAV and allows the user adult content.
// known tells whether that is known yet.
func (a *App) adultOffered() (offered, known bool) {
	s := a.chosenServer()
	if s == nil {
		return false, true
	}
	t := a.javState(s.GetId())
	if !t.loaded {
		return false, false
	}
	return t.err == nil && t.value.GetAvailable() && t.value.GetAllowed(), true
}

// entryShown reports whether the settings list an entry of a group: the
// Adult Content section only while the server offers it.
func (a *App) entryShown(id string) bool {
	if id != "adult" {
		return true
	}
	offered, _ := a.adultOffered()
	return offered
}

// adultChanged takes a change of what adult content the user sees: it
// keeps state as the server now has it and fetches again what the app
// shows, as LibraryChanged does.
func (a *App) adultChanged(server string, state *javv1.GetStateResponse) {
	if t := a.settingsState.adult.states[server]; t != nil && state != nil {
		t.value = state
	}
	a.generation++
}

// adultSection builds where adult content appears for the user on the
// server chosen, and the switch hiding it on this device.
func (a *App) adultSection() {
	colors := style.Colors()
	st := &a.settingsState.adult
	sectionHeader(style.T("settings.adult"), style.T("settings.adultMessage"))
	server := a.chosenServer()
	if server == nil {
		return
	}
	id := server.GetId()
	t := a.javState(id)
	if taskStatus(t, func() { t.key = "" }, nil) {
		return
	}
	state := t.value
	admin, _ := a.admin()
	hidden := state.GetDeviceHidden()
	group("placement", "", "", func(g *settingsGroup) {
		i := slices.IndexFunc(adultPlacements, func(p struct {
			placement   javv1.AdultPlacement
			key, detail string
		},
		) bool {
			return p.placement == state.GetPlacement()
		})
		i = max(i, 0)
		detail := ""
		if d := adultPlacements[i].detail; d != "" {
			detail = style.T(d)
		}
		if hidden {
			detail = style.T("settings.adultHiddenOnDevice")
		}
		g.row(style.T("settings.adultPlacement"), detail, nil, func() {
			labels := make([]string, len(adultPlacements))
			for j, p := range adultPlacements {
				labels[j] = style.T(p.key)
			}
			chosen := labels[i]
			selectOf(&chosen, labels, func(v string) {
				if j := slices.Index(labels, v); j >= 0 && j != i && !hidden {
					a.setAdultPlacement(id, adultPlacements[j].placement)
				}
			}).Style(mygostyle.MinWidth(200)).Label(style.T("settings.adultPlacement")).Disabled(hidden || st.saving)
		})
	})
	group("device", "", "", func(g *settingsGroup) {
		detail := style.T("settings.hideAdultOnDeviceDetail")
		if admin {
			detail = style.T("settings.hideAdultOnDeviceAdminDetail")
		}
		on := hidden
		// One who does not administer the server turns it on alone.
		g.switchRowOf(style.T("settings.hideAdultOnDevice"), detail, &on, st.saving || hidden && !admin, func(v bool) {
			if v != hidden {
				a.setDeviceHidden(id, "", v)
			}
		})
	})
	if st.err != nil {
		style.Text(ui.Text(errorMessage(st.err)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.Danger)))
	}
}

// setAdultPlacement saves where adult content appears for the user.
func (a *App) setAdultPlacement(server string, p javv1.AdultPlacement) {
	st := &a.settingsState.adult
	st.saving, st.err = true, nil
	go func() {
		_, err := a.javService(server).SetAdultPlacement(a.ctx, javv1.SetAdultPlacementRequest_builder{Placement: &p}.Build())
		a.opts.Update(func() {
			st.saving, st.err = false, err
			if err != nil {
				return
			}
			var state *javv1.GetStateResponse
			if t := st.states[server]; t != nil && t.value != nil {
				state = proto.CloneOf(t.value)
				state.SetPlacement(p)
			}
			a.adultChanged(server, state)
		})
	}()
}

// setDeviceHidden hides or shows adult content on a device: this one when
// session is empty.
func (a *App) setDeviceHidden(server, session string, hidden bool) {
	st := &a.settingsState.adult
	st.saving, st.err = true, nil
	req := javv1.SetDeviceHiddenRequest_builder{Hidden: &hidden}
	if session != "" {
		req.SessionId = &session
	}
	go func() {
		_, err := a.javService(server).SetDeviceHidden(a.ctx, req.Build())
		a.opts.Update(func() {
			st.saving, st.err = false, err
			if err != nil {
				return
			}
			a.settingsState.reload++
			if session != "" {
				// Another device fetches again what it shows itself.
				return
			}
			var state *javv1.GetStateResponse
			if t := st.states[server]; t != nil && t.value != nil {
				state = proto.CloneOf(t.value)
				state.SetDeviceHidden(hidden)
			}
			a.adultChanged(server, state)
		})
	}()
}

// deviceAdultAction builds an administrator's action hiding or showing
// adult content on a device of the devices' list, while the server has
// JAV.
func (a *App) deviceAdultAction(server string, s *sessionv1.Session) {
	if admin, _ := a.admin(); !admin {
		return
	}
	if t := a.javState(server); !t.loaded || !t.value.GetAvailable() {
		return
	}
	colors := style.Colors()
	st := &a.settingsState.adult
	label := style.T("settings.deviceHideAdult")
	if s.GetHideAdult() {
		label = style.T("settings.deviceShowAdult")
	}
	b := ui.ButtonBase().Key("adult-"+s.GetId()).Style(
		mygostyle.Padding(6, 10),
		mygostyle.Radius(8),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
	).Label(label).Disabled(st.saving)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.Accent)))
	})
	b.OnClick(func() {
		if st.saving {
			return
		}
		if s.GetCurrent() {
			// This device's switch is the section's, whose state changes.
			a.setDeviceHidden(server, "", !s.GetHideAdult())
		} else {
			a.setDeviceHidden(server, s.GetId(), !s.GetHideAdult())
		}
		a.dirty()
	})
}

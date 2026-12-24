package app

import (
	"context"
	"slices"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	authv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/auth/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// switchState is the state of switching the user signed in: the
// standalone server's session to another of its users (docs/accounts.md
// §4.4), or the Mavio account to another member of its Home (§3.6).
type switchState struct {
	users task[[]*authv1.SwitchableUser]
	// asking is the user whose PIN the pad asks for; pin the digits
	// entered. password is whether mavio.dev asked for the Home member's
	// password instead, after too many wrong PINs, and secret what was
	// typed of it.
	asking   *authv1.SwitchableUser
	pin      string
	password bool
	secret   string
	busy     bool
	err      error
}

// switchServer returns the standalone server whose session switches
// users, or nil signed in with a Mavio account.
func (a *App) switchServer() *capiv1.ServerRecord {
	if a.account != nil || len(a.servers) == 0 {
		return nil
	}
	return a.servers[0]
}

// switchableUsers loads the users the sign-in may switch to: the
// standalone server's, or the members of the Mavio account's Home; none
// when it is the only one.
func (a *App) switchableUsers() []*authv1.SwitchableUser {
	st := &a.switching
	var users []*authv1.SwitchableUser
	if acc := a.account; acc != nil {
		users = load(a, &st.users, key("home-members", acc.GetId(), a.generation), func(ctx context.Context) ([]*authv1.SwitchableUser, error) {
			m, err := a.opts.Core.Call(ctx, capiv1.Request_builder{ListHomeMembers: &capiv1.ListHomeMembers{}}.Build())
			if err != nil {
				return nil, err
			}
			var users []*authv1.SwitchableUser
			for _, u := range m.GetSwitchableUsers().GetUsers() {
				users = append(users, authv1.SwitchableUser_builder{
					Id: new(u.GetId()), Name: new(u.GetName()), Admin: new(u.GetAdmin()), Managed: new(u.GetManaged()),
					HasPin: new(u.GetHasPin()), Current: new(u.GetCurrent()),
				}.Build())
			}
			return users, nil
		}).value
	} else if s := a.switchServer(); s != nil {
		id := s.GetId()
		users = load(a, &st.users, key("switchable", id, s.GetUserId(), a.generation), func(ctx context.Context) ([]*authv1.SwitchableUser, error) {
			res, err := a.authService(id).ListSwitchableUsers(ctx, &authv1.ListSwitchableUsersRequest{})
			return res.GetUsers(), err
		}).value
	}
	if len(users) < 2 {
		return nil
	}
	return users
}

// chooseUser switches to a user, or asks for its PIN first.
func (a *App) chooseUser(u *authv1.SwitchableUser) {
	st := &a.switching
	if u.GetCurrent() || st.busy {
		return
	}
	if u.GetHasPin() {
		st.asking, st.pin, st.password, st.secret, st.err = u, "", false, "", nil
		return
	}
	a.switchUser(u, "", "")
}

// cancelSwitch stops asking for a PIN or password.
func (a *App) cancelSwitch() {
	st := &a.switching
	st.asking, st.pin, st.password, st.secret, st.err = nil, "", false, "", nil
}

// switchUser switches to a user, with its PIN when it has one, or a Home
// member's password once mavio.dev asks for it; everything shown was the
// previous user's, so it all loads again.
func (a *App) switchUser(u *authv1.SwitchableUser, pin, password string) {
	if a.account != nil {
		a.switchHomeMember(u, pin, password)
		return
	}
	s := a.switchServer()
	if s == nil {
		return
	}
	st := &a.switching
	st.busy, st.err = true, nil
	server := s.GetId()
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{SwitchUser: capiv1.SwitchUser_builder{
			ServerId: server, UserId: u.GetId(), Pin: pin,
		}.Build()}.Build())
		a.opts.Update(func() {
			st.busy, st.err = false, err
			if err != nil {
				// A wrong PIN clears the dots for another try.
				st.pin = ""
				return
			}
			a.cancelSwitch()
			a.userMenuOpen = false
			for i, x := range a.servers {
				if x.GetId() == server && m.HasServer() {
					a.servers[i] = m.GetServer()
				}
			}
			a.generation++
		})
	}()
}

// switchHomeMember switches the Mavio account to another member of its
// Home: the previous account's servers are signed out of and the member's
// signed in to, so the app starts again at Home with them. mavio.dev's
// asking for the password turns the pad into a password field.
func (a *App) switchHomeMember(u *authv1.SwitchableUser, pin, password string) {
	st := &a.switching
	st.busy, st.err = true, nil
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{SwitchHomeMember: capiv1.SwitchHomeMember_builder{
			AccountId: u.GetId(), Pin: pin, Password: password,
		}.Build()}.Build())
		a.opts.Update(func() {
			st.busy = false
			if err != nil {
				st.pin = ""
				if e := coreError(err); e != nil && e.Code == capiv1.Error_CODE_PASSWORD_REQUIRED {
					st.password, st.err = true, nil
					return
				}
				st.err = err
				return
			}
			a.cancelSwitch()
			a.userMenuOpen = false
			a.account = m.GetAccount()
			for _, p := range slices.Clone(a.players) {
				a.closePlayer(p, true)
			}
			clear(a.libraries)
			a.generation++
			a.replace("/home")
			a.listServers()
		})
	}()
}

// switchError tells why switching failed, as the web UI does: a wrong PIN,
// a wait after too many, or the failure.
func switchError(err error) string {
	if e := coreError(err); e != nil {
		switch e.Code {
		case capiv1.Error_CODE_WRONG_PIN:
			return style.T("auth.wrongPin")
		case capiv1.Error_CODE_WAIT:
			return style.T("auth.tooManyPins")
		case capiv1.Error_CODE_PERMISSION_DENIED:
			// The server refuses a wrong PIN.
			return style.T("auth.wrongCode")
		}
	}
	return errorMessage(err)
}

// switchMenu builds the user menu's users to switch to, as the web UI's:
// each with its avatar, the current one checked and those with a PIN
// locked.
func (a *App) switchMenu() {
	users := a.switchableUsers()
	if len(users) == 0 {
		return
	}
	colors := style.Colors()
	menuSeparator()
	style.Text(ui.Text(style.T("auth.switchUser")), style.Type().Footnote).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(4, 8))
	for _, u := range users {
		b := ui.ButtonBase().Key("switch-"+u.GetId()).Style(mygostyle.MinHeight(32), mygostyle.Padding(4, 8), mygostyle.Gap(10), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center)).Label(u.GetName()).
			Disabled(u.GetCurrent() || a.switching.busy)
		if !u.GetCurrent() {
			b.Style(mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))))
			if a.tvFocus(b, false) {
				b.Style(mygostyle.Background(style.Color(colors.Fill)))
			}
		}
		b.Children(func() {
			avatar(u.GetName(), 24)
			style.Text(ui.Text(u.GetName()), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.SingleLine(true), mygostyle.Grow(1))
			switch {
			case u.GetCurrent():
				ui.Icon(style.Icon("check", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.AccentText)))
			case u.GetHasPin():
				ui.Icon(style.Icon("lock", false)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(colors.TextTertiary)))
			}
		})
		b.OnClick(func() {
			if u.GetHasPin() {
				a.userMenuOpen = false
			}
			a.chooseUser(u)
			a.dirty()
		})
	}
}

// tvMembers builds the users to switch to on the television's settings,
// as avatars (docs/tv.md §6.6).
func (a *App) tvMembers() {
	users := a.switchableUsers()
	if len(users) == 0 {
		return
	}
	colors := style.Colors()
	group("members", style.T("auth.switchUser"), "", func(g *settingsGroup) {
		g.block(func() {
			ui.Row().Style(mygostyle.Padding(16), mygostyle.Gap(24), mygostyle.Wrap(true)).Children(func() {
				for _, u := range users {
					b := ui.ButtonBase().Key("member-"+u.GetId()).Style(mygostyle.Direction(mygostyle.Vertical), mygostyle.Width(96), mygostyle.Padding(8), mygostyle.Gap(8), mygostyle.Radius(14), mygostyle.Align(mygostyle.Center)).Label(u.GetName())
					lit := a.tvFocusLit(b, false)
					fg := style.Color(colors.TextPrimary)
					if lit {
						fg = mygostyle.RGB(0, 0, 0)
					}
					b.Children(func() {
						ui.Box().Children(func() {
							// Every avatar has the ring's room, so that the names line up.
							ringColor := mygostyle.RGBA(0, 0, 0, 0)
							if u.GetCurrent() {
								ringColor = style.Color(colors.Accent)
							}
							ui.Box().Style(mygostyle.Padding(3), mygostyle.Radius(999), mygostyle.BorderWidth(2), mygostyle.BorderColor(ringColor)).Children(func() { avatar(u.GetName(), 64) })
							if u.GetHasPin() {
								ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Padding(4), mygostyle.Radius(999), mygostyle.Background(style.Color(colors.SurfaceOverlay))).Children(func() {
									ui.Icon(style.Icon("lock", true)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(style.Color(colors.TextPrimary)))
								})
							}
						})
						style.Text(ui.Text(u.GetName()), style.Type().Callout).Style(mygostyle.TextColor(fg), mygostyle.SingleLine(true))
					})
					b.OnClick(func() {
						a.chooseUser(u)
						a.dirty()
					})
				}
			})
		})
	})
}

// pinPad builds the dialog asking for the PIN of the user to switch to,
// as the web UI's: four dots and a keypad, the digits typed too; the PIN
// is sent once four are entered.
func (a *App) pinPad() {
	st := &a.switching
	if st.asking == nil {
		return
	}
	if st.password {
		a.passwordDialog()
		return
	}
	colors := style.Colors()
	u := st.asking
	press := func(k string) {
		if st.busy {
			return
		}
		before := len(st.pin)
		if k == "⌫" {
			if before > 0 {
				st.pin = st.pin[:before-1]
			}
			return
		}
		if before < 4 {
			st.pin += k
		}
		if len(st.pin) == 4 && before < 4 {
			a.switchUser(u, st.pin, "")
		}
	}
	cancel := a.cancelSwitch
	open := true
	openSig := bindBoolChange(&open, func(v bool) {
		if !v {
			cancel()
		}
	})
	title := style.T("auth.enterPin", "name", u.GetName())
	ui.Dialog(openSig, func(_ ui.Element) {
		// The keys count only inside the dialog, which they are not behind.
		for d := range 10 {
			ui.Shortcut(0, ui.Key0+ui.Key(d), func() {
				press(string(rune('0' + d)))
				a.dirty()
			})
		}
		ui.Shortcut(0, ui.KeyBackspace, func() {
			// On the television Back with no digit entered leaves, as Escape.
			if st.pin == "" && style.TV() {
				cancel()
			} else {
				press("⌫")
			}
			a.dirty()
		})
		ui.Column().Style(mygostyle.Width(288), mygostyle.Gap(0), mygostyle.Align(mygostyle.Center)).Label(title).Children(func() {
			avatar(u.GetName(), 56)
			style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Margin(12, 0, 0))
			ui.Row().Style(mygostyle.Gap(16), mygostyle.Margin(20, 0)).Children(func() {
				for i := range 4 {
					dotStyle := []mygostyle.Attr{mygostyle.Width(12), mygostyle.Height(12), mygostyle.Radius(999), mygostyle.BorderWidth(2), mygostyle.BorderColor(style.Color(colors.TextPrimary))}
					if i < len(st.pin) {
						dotStyle = append(dotStyle, mygostyle.Background(style.Color(colors.TextPrimary)))
					}
					ui.Box().Key(key("dot", i)).Style(dotStyle...)
				}
			})
			if st.err != nil {
				footnote(switchError(st.err), true)
				ui.Box().Style(mygostyle.Height(12))
			}
			ui.Column().Style(mygostyle.Gap(12)).Children(func() {
				for _, row := range [][]string{{"1", "2", "3"}, {"4", "5", "6"}, {"7", "8", "9"}, {"", "0", "⌫"}} {
					ui.Row().Key(row[1]).Style(mygostyle.Gap(12)).Children(func() {
						for _, k := range row {
							label := k
							switch k {
							case "":
								// Cancel takes the keypad's empty corner, as on a phone's.
								label = style.T("action.cancel")
							case "⌫":
								label = style.T("action.delete")
							}
							b := ui.ButtonBase().Key("key-"+label).Style(mygostyle.Width(64), mygostyle.Height(64), mygostyle.Radius(999), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(style.Color(colors.Fill)), mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected)))).Label(label)
							if a.tvFocusLit(b, false) {
								b.Style(mygostyle.Background(style.Color(colors.FillSelected)))
							}
							b.Children(func() {
								switch k {
								case "":
									style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
								case "⌫":
									ui.Icon(style.Icon("backspace", false)).Style(mygostyle.Width(24), mygostyle.Height(24), mygostyle.TextColor(style.Color(colors.TextPrimary)))
								default:
									style.Text(ui.Text(k), style.Type().Title2).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
								}
							})
							b.OnClick(func() {
								if k == "" {
									cancel()
								} else {
									press(k)
								}
								a.dirty()
							})
						}
					})
				}
			})
		})
	})
}

// passwordDialog builds the dialog asking for the password of the Home
// member to switch to, once mavio.dev asks for it after too many wrong
// PINs, as the web UI's: the member's avatar, why, the field, and Cancel
// and Switch User.
func (a *App) passwordDialog() {
	st := &a.switching
	u := st.asking
	colors := style.Colors()
	open := true
	openSig := bindBoolChange(&open, func(v bool) {
		if !v {
			a.cancelSwitch()
		}
	})
	secretSig := bindString(&st.secret)
	submit := func() {
		if st.secret != "" && !st.busy {
			a.switchUser(u, "", st.secret)
			a.dirty()
		}
	}
	title := style.T("auth.enterPassword", "name", u.GetName())
	ui.Dialog(openSig, func(_ ui.Element) {
		ui.Column().Style(mygostyle.Width(320), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Label(title).Children(func() {
			avatar(u.GetName(), 56)
			style.Text(ui.Text(title), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			style.Text(ui.Text(style.T("auth.tooManyPinsPassword")), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.TextAlign(mygostyle.Center))
			ui.TextInput(secretSig).Password(true).OnSubmit(submit).AutoFocus().Style(mygostyle.AlignSelf(mygostyle.Stretch), mygostyle.Height(44), mygostyle.Padding(0, 12), mygostyle.Radius(8), mygostyle.Background(style.Color(colors.Surface)), mygostyle.BorderWidth(1), mygostyle.BorderColor(style.Color(colors.Border))).Label(style.T("auth.password"))
			if st.err != nil {
				footnote(switchError(st.err), true)
			}
			ui.Row().Style(mygostyle.Gap(12), mygostyle.AlignSelf(mygostyle.Stretch)).Children(func() {
				secondaryButton("", style.T("action.cancel")).Style(mygostyle.Grow(1)).OnClick(func() {
					a.cancelSwitch()
					a.dirty()
				})
				ui.PrimaryButton(style.T("auth.switchUser")).Style(mygostyle.Grow(1)).Disabled(func() bool {
					return secretSig.Get() == "" || st.busy
				}).OnClick(submit)
			})
		})
	})
}

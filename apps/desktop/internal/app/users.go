package app

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/types/known/durationpb"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	sessionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/session/v1"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1/userv1connect"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// usersState is the state of the settings' Users: the user added, the
// user edited and the invitation links.
type usersState struct {
	ratings     task[[]*systemv1.Rating]
	invitations task[[]*userv1.Invitation]
	fresh       newUserForm
	form        userForm
	invites     invitesForm
	devices     task[[]*sessionv1.Session]
	busy        string // the change being made
	copied      string // the link copied last
	revoking    string // the session being signed out
	devicesErr  error  // of the last change of a device
}

// newUserForm is the form of a user being added.
type newUserForm struct {
	managed             bool
	name, password, pin string
	restriction         int
	err                 error
}

// quota is a user's own quota of requests.
type quota struct{ limit, days float64 }

// userDraft is a user as edited: its name, state, restriction profile
// and policy.
type userDraft struct {
	name         string
	disabled     bool
	restriction  int
	allLibraries bool
	libraryIDs   []string
	// maxRating is the highest rating score allowed, when hasMax.
	hasMax                  bool
	maxRating               int32
	blockUnrated            bool
	allowedLabels           string
	blockedLabels           string
	allowDownload           bool
	allowTranscoding        bool
	maxBitrate              int64
	maxSessions             float64
	requestMovies           bool
	requestSeries           bool
	autoApproveMovies       bool
	autoApproveSeries       bool
	reportIssues            bool
	archiveMusic            bool
	movieQuota, seriesQuota *quota
}

// userForm is the page of a user: the draft of the user as loaded and as
// edited, and its sign-ins' fields.
type userForm struct {
	id               string
	draft, saved     userDraft
	err              error
	notice           string
	confirming       bool
	password, pin    string
	signNotice, link string
	signErr          error
}

// invitesForm is the form of an invitation link being made, and the
// link made last.
type invitesForm struct {
	making        bool
	uses, days    float64
	all, download bool
	ids           []string
	madeID, link  string
	err           error
}

// restrictions are the restriction profiles, by their number.
var restrictions = []string{"users.restrictionNone", "users.restrictionYoungerChild", "users.restrictionOlderChild", "users.restrictionTeen"}

// bitrates are the streaming limits offered, in Mbps; 0 for no limit.
var bitrates = []int64{0, 120, 80, 40, 20, 10, 8, 4, 2, 1}

// adultScore is the rating score of adult content.
const adultScore = 1000

func bitrateTitle(b int64) string {
	if b == 0 {
		return style.T("users.unlimited")
	}
	return style.T("users.mbps", "mbps", b/1_000_000)
}

// accessible tells the libraries access is given to: not those of
// collections and playlists.
func accessible(l *libraryv1.Library) bool {
	k := l.GetKind()
	return k != libraryv1.LibraryKind_LIBRARY_KIND_COLLECTIONS && k != libraryv1.LibraryKind_LIBRARY_KIND_PLAYLISTS
}

// mediumDate formats a date as the web UI's medium date.
func mediumDate(t time.Time) string { return t.Local().Format("Jan 2, 2006") }

func usersPath(user string) string {
	if user == "" {
		return "/settings/users"
	}
	return "/settings/users?user=" + url.QueryEscape(user)
}

// userName is what a user of a server is shown as: its display name, else
// its user name; empty for no user.
func userName(u *userv1.User) string {
	return cmpOr(u.GetDisplayName(), u.GetName())
}

func draftOf(u *userv1.User) userDraft {
	p := u.GetPolicy()
	d := userDraft{
		name: u.GetName(), disabled: u.GetDisabled(), restriction: int(u.GetRestriction()),
		allLibraries: p.GetAllLibraries(), libraryIDs: slices.Clone(p.GetLibraryIds()),
		hasMax: p.HasMaxParentalRating(), maxRating: p.GetMaxParentalRating(), blockUnrated: p.GetBlockUnrated(),
		allowedLabels: strings.Join(p.GetAllowedLabels(), ", "), blockedLabels: strings.Join(p.GetBlockedLabels(), ", "),
		allowDownload: p.GetAllowDownload(), allowTranscoding: p.GetAllowTranscoding(),
		maxBitrate: p.GetMaxStreamingBitrate(), maxSessions: float64(p.GetMaxSessions()),
		requestMovies: p.GetRequestMovies(), requestSeries: p.GetRequestSeries(),
		autoApproveMovies: p.GetAutoApproveMovies(), autoApproveSeries: p.GetAutoApproveSeries(), reportIssues: p.GetReportIssues(),
		archiveMusic: p.GetArchiveMusic(),
	}
	if q := p.GetMovieQuota(); q != nil {
		d.movieQuota = &quota{float64(q.GetLimit()), float64(q.GetDays())}
	}
	if q := p.GetSeriesQuota(); q != nil {
		d.seriesQuota = &quota{float64(q.GetLimit()), float64(q.GetDays())}
	}
	if len(d.libraryIDs) == 0 {
		d.libraryIDs = nil
	}
	return d
}

func (d userDraft) equal(e userDraft) bool {
	if len(d.libraryIDs) == 0 {
		d.libraryIDs = nil
	}
	if len(e.libraryIDs) == 0 {
		e.libraryIDs = nil
	}
	return reflect.DeepEqual(d, e)
}

// labelsOf splits labels separated by commas.
func labelsOf(s string) []string {
	var labels []string
	for l := range strings.SplitSeq(s, ",") {
		if l = strings.TrimSpace(l); l != "" && !slices.Contains(labels, l) {
			labels = append(labels, l)
		}
	}
	return labels
}

func quotaOf(q *quota) *userv1.RequestQuota {
	if q == nil {
		return nil
	}
	return userv1.RequestQuota_builder{Limit: new(int32(q.limit)), Days: new(int32(q.days))}.Build()
}

func (d userDraft) policy() *userv1.UserPolicy {
	b := userv1.UserPolicy_builder{
		AllLibraries: new(d.allLibraries), BlockUnrated: new(d.blockUnrated),
		AllowedLabels: labelsOf(d.allowedLabels), BlockedLabels: labelsOf(d.blockedLabels),
		AllowDownload: new(d.allowDownload), AllowTranscoding: new(d.allowTranscoding),
		MaxStreamingBitrate: new(d.maxBitrate), MaxSessions: new(int32(d.maxSessions)),
		RequestMovies: new(d.requestMovies), RequestSeries: new(d.requestSeries),
		AutoApproveMovies: new(d.autoApproveMovies), AutoApproveSeries: new(d.autoApproveSeries), ReportIssues: new(d.reportIssues),
		ArchiveMusic: new(d.archiveMusic),
		MovieQuota:   quotaOf(d.movieQuota), SeriesQuota: quotaOf(d.seriesQuota),
	}
	if !d.allLibraries {
		b.LibraryIds = d.libraryIDs
	}
	if d.hasMax {
		b.MaxParentalRating = new(d.maxRating)
	}
	return b.Build()
}

// checkRow adds a row of a checkbox.
func (g *settingsGroup) checkRow(label string, on *bool, disabled bool, onChange ...func(bool)) {
	g.divider()
	var cb func(bool)
	if len(onChange) > 0 {
		cb = onChange[0]
	}
	ui.Checkbox(bindBoolChange(on, cb), label).Key(g.rows).Style(mygostyle.MinHeight(44), mygostyle.Padding(8, 16)).Disabled(disabled)
}

// toggleRow adds a row of a switch, or of its state when readOnly.
func (g *settingsGroup) toggleRow(label, detail string, on *bool, readOnly bool) {
	if !readOnly {
		g.switchRow(label, detail, on)
		return
	}
	state := style.T("users.off")
	if *on {
		state = style.T("users.on")
	}
	g.row(label, detail, nil, func() {
		secondaryText(state)
	})
}

// addRow adds the last row of a group, adding to what it lists.
func (g *settingsGroup) addRow(label string, onClick ...func()) ui.Element {
	g.divider()
	colors := style.Colors()
	dirty := currentDirty()
	b := ui.ButtonBase().Key(g.rows).Style(
		mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start),
		mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
	).Label(label)
	b.Children(func() {
		ui.Icon(style.Icon("add", false)).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.TextColor(style.Color(colors.AccentText)))
		style.Text(ui.Text(label), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.AccentText)))
	})
	if len(onClick) > 0 && onClick[0] != nil {
		fn := onClick[0]
		b.OnClick(func() {
			fn()
			dirty()
		})
	}
	return b
}

func secondaryText(text string) {
	style.Text(ui.Text(text), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().TextSecondary)))
}

func dangerText(text string) {
	style.Text(ui.Text(text), style.Type().Callout).Style(mygostyle.TextColor(style.Color(style.Colors().Danger))).Selectable()
}

// dangerButton builds a small button of the secondary look whose label
// is of the danger color.
func dangerButton(label string, disabled bool, onClick ...func()) ui.Element {
	colors := style.Colors()
	dirty := currentDirty()
	attrs := []mygostyle.Attr{
		mygostyle.Height(28),
		mygostyle.Padding(0, 12),
		mygostyle.Radius(8),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Background(style.Color(colors.Fill)),
	}
	if disabled {
		attrs = append(attrs, mygostyle.Opacity(0.5))
	} else {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(style.Color(colors.FillSelected))))
	}
	b := ui.ButtonBase().Style(attrs...).Label(label).Disabled(disabled)
	b.Children(func() {
		style.Text(ui.Text(label), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.Danger)))
	})
	if !disabled && len(onClick) > 0 && onClick[0] != nil {
		fn := onClick[0]
		b.OnClick(func() {
			fn()
			dirty()
		})
	}
	return b
}

// backTo builds the trail of a page within a section up to it, as the
// web UI's breadcrumb: the menu holding the section, then the section's
// page at path as a link; on the television the settings and the menu
// are links too.
func (a *App) backTo(label, path string) {
	colors := style.Colors()
	tv := style.TV()
	id, _, _ := strings.Cut(strings.TrimPrefix(path, "/settings/"), "?")
	type step struct{ label, path string }
	var steps []step
	if tv {
		steps = append(steps, step{style.T("nav.settings"), "/settings"})
	}
	admin, _ := a.admin()
	for _, m := range settingsMenus {
		if slices.Contains(m.sections, id) && len(shownSections(m.sections, admin)) > 1 {
			s := step{label: style.T(m.title)}
			if tv {
				s.path = "/settings/" + m.id
			}
			steps = append(steps, s)
		}
	}
	steps = append(steps, step{label, path})
	ui.Row().Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		for i, s := range steps {
			if i > 0 {
				ui.Icon(style.Icon("forward", false)).Key(key("chevron", i)).Style(mygostyle.Width(12), mygostyle.Height(12), mygostyle.TextColor(style.Color(colors.TextTertiary)))
			}
			if s.path == "" {
				style.Text(ui.Text(s.label).Key(key("step", i)), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				continue
			}
			hovered := ui.NewSignal(false)
			b := ui.ButtonBase().Key(key("step", i)).Label(s.label)
			b.OnHover(hovered.Set)
			b.Children(func() {
				style.Text(ui.Text(s.label), style.Type().Callout).Style(
					mygostyle.TextColor(style.Color(colors.AccentText)),
					mygostyle.Dynamic(func() mygostyle.Attr {
						if a.tvFocus(b, false) || hovered.Get() {
							return mygostyle.Underline(true)
						}
						return mygostyle.Attr{}
					}),
				)
			})
			b.OnClick(func() {
				a.router.Push(s.path)
				a.dirty()
			})
		}
	})
}

func badges(u *userv1.User) {
	colors := style.Colors()
	var list []string
	if u.GetAdmin() {
		list = append(list, style.T("users.admin"))
	}
	if u.GetManaged() {
		list = append(list, style.T("users.managed"))
	}
	if u.GetDisabled() {
		list = append(list, style.T("users.disabled"))
	}
	ui.Row().Key(u.GetId()).Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
		for _, b := range list {
			style.Text(ui.Text(b).Key(b), style.Type().Caption).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)), mygostyle.Padding(1, 6), mygostyle.Radius(4), mygostyle.Background(style.Color(colors.Fill)))
		}
	})
}

// userAction runs a change of the users in the background, keyed what;
// done takes its error on the main thread.
func (a *App) userAction(what string, fn func(ctx context.Context, s userv1connect.UserServiceClient) error, done func(err error)) {
	us := &a.settingsState.admin.people
	us.busy = what
	client := a.userService(a.chosenServer().GetId())
	go func() {
		err := fn(a.ctx, client)
		a.opts.Update(func() {
			us.busy = ""
			if err == nil {
				a.settingsState.admin.reload++
			}
			done(err)
		})
	}()
}

func (a *App) usersSection(r *ui.Route) {
	switch user := r.Query("user"); user {
	case "":
		a.userList()
	case "new":
		a.newUser()
	default:
		a.userPage(user)
	}
}

func (a *App) users() *task[[]*userv1.User] {
	st := &a.settingsState.admin
	return adminTask(a, &st.users, "users", func(ctx context.Context, s string) ([]*userv1.User, error) {
		res, err := a.userService(s).ListUsers(ctx, &userv1.ListUsersRequest{})
		return res.GetUsers(), err
	})
}

func (a *App) adminLibraries() *task[[]*libraryv1.Library] {
	st := &a.settingsState.admin
	return adminTask(a, &st.libs, "libraries", func(ctx context.Context, s string) ([]*libraryv1.Library, error) {
		res, err := a.libraryService(s).ListLibraries(ctx, &libraryv1.ListLibrariesRequest{})
		if err == nil {
			a.opts.Update(func() { a.listedScans(s, res.GetLibraries()) })
		}
		return res.GetLibraries(), err
	})
}

func (a *App) userList() {
	st := &a.settingsState.admin
	standalone := a.account == nil
	message := style.T("users.message")
	if !standalone {
		message = style.T("users.messageMavioDev")
	}
	sectionHeader(style.T("settings.users"), message)
	t := a.users()
	if taskStatus(t, func() { st.users.key = "" }, nil) {
		return
	}
	users := slices.Clone(t.value)
	slices.SortFunc(users, func(x, y *userv1.User) int {
		if x.GetAdmin() != y.GetAdmin() {
			if x.GetAdmin() {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(userName(x)), strings.ToLower(userName(y)))
	})
	colors := style.Colors()
	group("users", "", "", func(g *settingsGroup) {
		for _, u := range users {
			g.divider()
			b := ui.ButtonBase().Key(u.GetId()).Style(
				mygostyle.MinHeight(52), mygostyle.Padding(10, 16), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center),
				mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
			).Label(userName(u))
			b.Children(func() {
				avatar(userName(u), 32)
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
						style.Text(ui.Text(userName(u)), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
						if shown := u.GetDisplayName(); shown != "" && shown != u.GetName() {
							style.Text(ui.Text(u.GetName()), style.Type().Callout).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
						}
						badges(u)
					})
					detail := style.T("users.neverSignedIn")
					if u.HasLastLoginTime() {
						detail = style.T("users.lastSignIn", "date", mediumDate(u.GetLastLoginTime().AsTime()))
					}
					style.Text(ui.Text(detail), style.Type().Footnote).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
				})
				ui.Icon(style.Icon("forward", false)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(style.Color(colors.TextTertiary)))
			})
			b.OnClick(func() {
				a.router.Push(usersPath(u.GetId()))
				a.dirty()
			})
		}
		if standalone {
			g.addRow(style.T("users.add"), func() {
				a.settingsState.admin.people.fresh = newUserForm{}
				a.router.Push(usersPath("new"))
			})
		}
	})
	if standalone {
		a.invitationsGroup(users)
	}
}

// newUser adds a member with a password, or a managed user with a PIN
// and a restriction profile.
func (a *App) newUser() {
	us := &a.settingsState.admin.people
	f := &us.fresh
	a.backTo(style.T("settings.users"), usersPath(""))
	sectionHeader(style.T("users.add"), "")
	footer := style.T("users.memberFooter")
	if f.managed {
		footer = style.T("users.managedFooter")
	}
	group("new", "", footer, func(g *settingsGroup) {
		g.row(style.T("users.kind"), "", nil, func() {
			kind := 0
			if f.managed {
				kind = 1
			}
			choose(style.T("users.kind"), &kind, []string{style.T("users.member"), style.T("users.managed")}, func(kind int) {
				f.managed = kind == 1
			})
		})
		g.row(style.T("users.name"), "", nil, func() {
			ui.TextInput(bindStringDirty(&f.name)).Style(mygostyle.Width(288)).Label(style.T("users.name"))
		})
		if f.managed {
			g.row(style.T("users.pin"), style.T("users.pinDetail"), nil, func() { pinInput(&f.pin, "") })
			g.row(style.T("users.restriction"), style.T("users.restrictionDetail"), nil, func() {
				choose(style.T("users.restriction"), &f.restriction, translated(restrictions))
			})
		} else {
			g.row(style.T("auth.password"), "", nil, func() {
				ui.TextInput(bindStringDirty(&f.password)).Password(true).Style(mygostyle.Width(288)).Label(style.T("auth.password"))
			})
		}
	})
	name := strings.TrimSpace(f.name)
	valid := name != "" && (f.managed && (f.pin == "" || len(f.pin) == 4) || !f.managed && f.password != "")
	a.guardUnsaved(name != "" || f.password != "" || f.pin != "", func() { us.fresh = newUserForm{} })
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("users.create")
		if us.busy == "create" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!valid || us.busy != "").OnClick(func() {
			b := userv1.CreateUserRequest_builder{Name: &name}
			if f.managed {
				b.Managed, b.Restriction = new(true), new(userv1.RestrictionProfile(f.restriction))
				if f.pin != "" {
					b.Pin = new(f.pin)
				}
			} else {
				b.Password = new(f.password)
			}
			var created string
			f.err = nil
			a.userAction("create", func(ctx context.Context, s userv1connect.UserServiceClient) error {
				res, err := s.CreateUser(ctx, b.Build())
				created = res.GetUser().GetId()
				return err
			}, func(err error) {
				f.err = err
				if err == nil {
					a.replace(usersPath(created))
				}
			})
			a.dirty()
		})
		if f.err != nil {
			dangerText(errorMessage(f.err))
		}
	})
}

// pinInput builds the field of a four-digit PIN.
func pinInput(pin *string, placeholder string) {
	dirty := currentDirty()
	sig := bindSignal(pin, func(v string) {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, v)
		*pin = digits[:min(len(digits), 4)]
		dirty()
	})
	in := ui.TextInput(sig)
	if placeholder != "" {
		in = in.Placeholder(placeholder)
	}
	in.Style(mygostyle.Width(112)).Label(style.T("users.pin"))
}

func translated(keys []string) []string {
	labels := make([]string, len(keys))
	for i, k := range keys {
		labels[i] = style.T(k)
	}
	return labels
}

func (a *App) userPage(id string) {
	st := &a.settingsState.admin
	a.backTo(style.T("settings.users"), usersPath(""))
	t := a.users()
	if taskStatus(t, func() { st.users.key = "" }, nil) {
		return
	}
	i := slices.IndexFunc(t.value, func(u *userv1.User) bool { return u.GetId() == id })
	if i < 0 {
		secondaryText(style.T("users.notFound"))
		return
	}
	a.userForm(t.value[i])
}

func (a *App) userForm(user *userv1.User) {
	us := &a.settingsState.admin.people
	f := &us.form
	if f.id != user.GetId() {
		*f = userForm{id: user.GetId(), draft: draftOf(user)}
		f.saved = draftOf(user)
	}
	colors := style.Colors()
	d := &f.draft
	standalone := a.account == nil
	own := standalone
	ui.Column().Style(mygostyle.Gap(4)).Children(func() {
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			avatar(userName(user), 40)
			style.Text(ui.Text(userName(user)), style.Type().Title1).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)))
			badges(user)
		})
		if !standalone {
			style.Text(ui.Text(style.T("users.mavioDevNote")), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		}
	})
	group("user", "", "", func(g *settingsGroup) {
		g.row(style.T("users.name"), "", nil, func() {
			if own {
				ui.TextInput(bindStringDirty(&d.name)).Style(mygostyle.Width(288)).Label(style.T("users.name"))
			} else {
				secondaryText(user.GetName())
			}
		})
		if !user.GetAdmin() {
			g.toggleRow(style.T("users.disable"), style.T("users.disableDetail"), &d.disabled, !own)
		}
		if user.GetManaged() {
			g.row(style.T("users.restriction"), style.T("users.restrictionDetail"), nil, func() {
				choose(style.T("users.restriction"), &d.restriction, translated(restrictions))
			})
		}
	})
	if !user.GetAdmin() {
		a.accessGroup(d, own)
	}
	group("playback", style.T("users.playback"), "", func(g *settingsGroup) {
		g.switchRow(style.T("users.allowTranscoding"), style.T("users.allowTranscodingDetail"), &d.allowTranscoding)
		g.row(style.T("users.maxBitrate"), "", nil, func() {
			values := slices.Clone(bitrates)
			for j := range values {
				values[j] *= 1_000_000
			}
			if !slices.Contains(values, d.maxBitrate) {
				values = append(values, d.maxBitrate)
			}
			labels := make([]string, len(values))
			for j, v := range values {
				labels[j] = bitrateTitle(v)
			}
			j := slices.Index(values, d.maxBitrate)
			choose(style.T("users.maxBitrate"), &j, labels, func(j int) {
				d.maxBitrate = values[j]
			})
		})
		g.row(style.T("users.maxSessions"), style.T("users.maxSessionsDetail"), nil, func() {
			ui.NumberInput(bindFloat(&d.maxSessions), 0, 100, 1).Label(style.T("users.maxSessions"))
		})
	})
	if !user.GetAdmin() {
		group("requests", style.T("users.requests"), "", func(g *settingsGroup) {
			g.switchRow(style.T("users.requestMovies"), "", &d.requestMovies)
			if d.requestMovies {
				g.switchRow(style.T("users.autoApproveMovies"), "", &d.autoApproveMovies)
				quotaRow(g, "movie", style.T("users.movieQuota"), &d.movieQuota)
			}
			g.switchRow(style.T("users.requestSeries"), "", &d.requestSeries)
			if d.requestSeries {
				g.switchRow(style.T("users.autoApproveSeries"), "", &d.autoApproveSeries)
				quotaRow(g, "series", style.T("users.seriesQuota"), &d.seriesQuota)
			}
			g.switchRow(style.T("users.reportIssues"), "", &d.reportIssues)
			g.switchRow(style.T("users.archiveMusic"), style.T("users.archiveMusicDetail"), &d.archiveMusic)
		})
	}
	changed := !d.equal(f.saved)
	if changed {
		f.notice = ""
	}
	a.guardUnsaved(changed, func() { f.id = "" })
	ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
		label := style.T("action.save")
		if us.busy == "save" {
			label = "…"
		}
		ui.PrimaryButton(label).Disabled(!changed || strings.TrimSpace(d.name) == "" || us.busy != "").OnClick(func() {
			draft := *d
			name := strings.TrimSpace(draft.name)
			req := userv1.UpdateUserRequest_builder{
				Id: new(user.GetId()), Name: &name, Disabled: new(draft.disabled),
				Restriction: new(userv1.RestrictionProfile(draft.restriction)), Policy: draft.policy(),
			}.Build()
			f.err = nil
			a.userAction("save", func(ctx context.Context, s userv1connect.UserServiceClient) error {
				_, err := s.UpdateUser(ctx, req)
				return err
			}, func(err error) {
				f.err = err
				if err == nil {
					f.saved, f.notice = draft, style.T("users.saved")
				}
			})
			a.dirty()
		})
		if f.notice != "" && !changed {
			secondaryText(f.notice)
		}
		if f.err != nil {
			dangerText(errorMessage(f.err))
		}
	})
	if standalone {
		a.signIns(user)
	}
	a.userDevices(user)
	if !user.GetAdmin() && (standalone || user.GetDisabled()) {
		ui.Row().Children(func() {
			dangerButton(style.T("action.delete"), us.busy != "", func() {
				f.confirming = true
			})
		})
	}
	title := style.T("users.deleteTitle", "name", userName(user))
	ui.AlertDialog(bindBool(&f.confirming), title, style.T("users.deleteMessage"),
		ui.AlertButton{Label: style.T("action.cancel")},
		ui.AlertButton{Label: style.T("action.delete"), OnClick: func() {
			id := user.GetId()
			a.userAction("delete", func(ctx context.Context, s userv1connect.UserServiceClient) error {
				_, err := s.DeleteUser(ctx, userv1.DeleteUserRequest_builder{Id: &id}.Build())
				return err
			}, func(err error) {
				f.err = err
				if err == nil {
					a.replace(usersPath(""))
				}
			})
			a.dirty()
		}},
	)
}

// userDevices builds the devices a user is signed in on, to sign them out
// and, while the server has JAV, to hide or show adult content on them.
func (a *App) userDevices(user *userv1.User) {
	colors := style.Colors()
	us := &a.settingsState.admin.people
	server := a.chosenServer().GetId()
	t := adminTask(a, &us.devices, "userDevices", func(ctx context.Context, s string) ([]*sessionv1.Session, error) {
		res, err := a.sessionService(s).ListSessions(ctx, sessionv1.ListSessionsRequest_builder{AllUsers: new(true)}.Build())
		return res.GetSessions(), err
	}, a.settingsState.reload)
	var list []*sessionv1.Session
	for _, s := range t.value {
		if s.GetUserId() == user.GetId() {
			list = append(list, s)
		}
	}
	jav := false
	if j := a.javState(server); j.loaded && j.err == nil {
		jav = j.value.GetAvailable()
	}
	footer := ""
	if jav && len(list) > 0 {
		footer = style.T("users.devicesFooter")
	}
	group("devices", style.T("users.devices"), footer, func(g *settingsGroup) {
		if t.loaded && t.err == nil && len(list) == 0 {
			g.row(style.T("users.noDevices"), "", nil, nil)
		}
		for _, s := range list {
			var detail []string
			if s.GetClient() != "" {
				detail = append(detail, s.GetClient())
			}
			switch {
			case s.GetOnline():
				detail = append(detail, style.T("remote.online"))
			case s.HasLastSeenTime():
				detail = append(detail, mediumDateTime(s.GetLastSeenTime().AsTime()))
			}
			if jav && s.GetHideAdult() {
				detail = append(detail, style.T("settings.deviceHidesAdult"))
			}
			g.row(cmp.Or(s.GetDeviceName(), s.GetClient(), "—"), strings.Join(detail, " · "), nil, func() {
				a.deviceAdultAction(server, s)
				if s.GetCurrent() {
					secondaryText(style.T("settings.thisDevice"))
					return
				}
				if s.GetPluginId() != "" {
					return
				}
				b := ui.ButtonBase().Key("signout-"+s.GetId()).Style(
					mygostyle.Padding(6, 10), mygostyle.Radius(8),
					mygostyle.Hover(mygostyle.Background(style.Color(colors.Fill))),
				).Label(style.T("auth.signOut")).Disabled(us.revoking != "")
				b.Children(func() {
					style.Text(ui.Text(style.T("auth.signOut")), style.Type().Body).Style(mygostyle.TextColor(style.Color(colors.Danger)))
				})
				b.OnClick(func() {
					if us.revoking != "" {
						return
					}
					us.revoking, us.devicesErr = s.GetId(), nil
					sid := s.GetId()
					go func() {
						_, err := a.sessionService(server).RevokeSession(a.ctx, sessionv1.RevokeSessionRequest_builder{Id: &sid}.Build())
						a.opts.Update(func() {
							us.revoking, us.devicesErr = "", err
							a.settingsState.reload++
						})
					}()
					a.dirty()
				})
			})
		}
	})
	for _, err := range []error{t.err, us.devicesErr, a.settingsState.adult.err} {
		if err != nil {
			dangerText(errorMessage(err))
			break
		}
	}
}

// accessGroup builds what a user may see: the libraries, the ratings and
// labels, and downloads.
func (a *App) accessGroup(d *userDraft, own bool) {
	us := &a.settingsState.admin.people
	footer := ""
	if !own {
		footer = style.T("users.accessMavioDev")
	}
	libs := a.adminLibraries()
	ratings := adminTask(a, &us.ratings, "ratings", func(ctx context.Context, s string) ([]*systemv1.Rating, error) {
		res, err := a.localizationService(s).ListRatings(ctx, &systemv1.ListRatingsRequest{})
		return res.GetRatings(), err
	})
	group("access", style.T("users.access"), footer, func(g *settingsGroup) {
		g.toggleRow(style.T("users.allLibraries"), "", &d.allLibraries, !own)
		if !d.allLibraries {
			for _, l := range libs.value {
				if !accessible(l) {
					continue
				}
				on := slices.Contains(d.libraryIDs, l.GetId())
				g.checkRow(l.GetName(), &on, !own, func(v bool) {
					if v {
						d.libraryIDs = append(d.libraryIDs, l.GetId())
					} else {
						d.libraryIDs = slices.DeleteFunc(slices.Clone(d.libraryIDs), func(x string) bool { return x == l.GetId() })
					}
				})
			}
		}
		g.row(style.T("users.maxRating"), style.T("users.maxRatingDetail"), nil, func() {
			// Ratings by the age they stand for, a few of their names
			// beside it; those above adult content are left to no limit.
			var scores []int32
			for _, r := range ratings.value {
				if r.GetScore() <= adultScore && !slices.Contains(scores, r.GetScore()) {
					scores = append(scores, r.GetScore())
				}
			}
			if d.hasMax && !slices.Contains(scores, d.maxRating) {
				scores = append(scores, d.maxRating)
			}
			slices.Sort(scores)
			labels := []string{style.T("users.noLimit")}
			for _, s := range scores {
				var names []string
				for _, r := range ratings.value {
					if r.GetScore() == s {
						names = append(names, r.GetName())
					}
				}
				age := style.T("users.ratingAge", "age", s)
				switch {
				case s == 0:
					age = style.T("users.ratingAll")
				case s >= adultScore:
					age = style.T("users.ratingAdult")
				}
				if len(names) > 0 && len(names) <= 3 {
					age = fmt.Sprintf("%s (%s)", age, strings.Join(names, ", "))
				}
				labels = append(labels, age)
			}
			i := 0
			if d.hasMax {
				i = slices.Index(scores, d.maxRating) + 1
			}
			choose(style.T("users.maxRating"), &i, labels, func(i int) {
				if !own {
					return
				}
				d.hasMax = i > 0
				if d.hasMax {
					d.maxRating = scores[i-1]
				}
			})
		})
		g.toggleRow(style.T("users.blockUnrated"), "", &d.blockUnrated, !own)
		g.row(style.T("users.allowedLabels"), style.T("users.allowedLabelsDetail"), nil, func() {
			ui.TextInput(bindStringDirty(&d.allowedLabels)).Style(mygostyle.Width(288)).Disabled(!own).Label(style.T("users.allowedLabels"))
		})
		g.row(style.T("users.blockedLabels"), style.T("users.blockedLabelsDetail"), nil, func() {
			ui.TextInput(bindStringDirty(&d.blockedLabels)).Style(mygostyle.Width(288)).Disabled(!own).Label(style.T("users.blockedLabels"))
		})
		g.toggleRow(style.T("users.allowDownload"), "", &d.allowDownload, !own)
	})
}

// quotaRow adds a row of a user's quota of requests: the server's, or
// its own, of a number of requests every so many days.
func quotaRow(g *settingsGroup, name, label string, q **quota) {
	detail := ""
	if *q == nil {
		detail = style.T("users.quotaServer")
	}
	g.row(label, detail, nil, func() {
		ui.Row().Key(name).Style(mygostyle.NoShrink(true), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			if v := *q; v != nil {
				ui.NumberInput(bindFloat(&v.limit), 0, 1000, 1).Key("limit").Label(style.T("users.quotaLimit"))
				secondaryText(style.T("users.quotaEvery"))
				ui.NumberInput(bindFloat(&v.days), 0, 1000, 1).Key("days").Label(style.T("users.quotaDays"))
				secondaryText(style.T("users.quotaDaysUnit"))
			}
			on := *q != nil
			ui.Switch(bindBoolChange(&on, func(v bool) {
				*q = nil
				if v {
					*q = &quota{limit: 10, days: 7}
				}
			}), style.T("users.quotaCustom"))
		})
	})
}

// signIns builds a user's sign-ins: its password, PIN, authenticator and
// passkeys, and an invitation that converts a managed user.
func (a *App) signIns(user *userv1.User) {
	us := &a.settingsState.admin.people
	f := &us.form
	id := user.GetId()
	self := id == a.chosenServer().GetUserId()
	done := func(notice string) func(err error) {
		return func(err error) {
			f.signErr = err
			if err == nil {
				f.signNotice = style.T(notice)
			}
		}
	}
	footer := f.signNotice
	if f.signErr != nil {
		footer = errorMessage(f.signErr)
	}
	settable := user.GetAuthProvider() == "" && !self
	if !settable && !user.GetManaged() && !user.GetHasTotp() && len(user.GetPasskeys()) == 0 {
		return
	}
	group("signIns", style.T("users.signIns"), footer, func(g *settingsGroup) {
		// Users change their own password, with the current one, in
		// their account's settings.
		if settable {
			label, detail, notice := style.T("users.setPassword"), style.T("users.setPasswordDetail"), "users.passwordSet"
			if user.GetManaged() {
				label, detail, notice = style.T("users.givePassword"), style.T("users.givePasswordDetail"), "users.converted"
			}
			g.row(label, detail, nil, func() {
				ui.Row().Key("password").Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					ui.TextInput(bindStringDirty(&f.password)).Password(true).Placeholder(style.T("auth.password")).Style(mygostyle.Width(224)).Label(style.T("auth.password"))
					smallButton(style.T("users.set"), f.password == "" || us.busy != "", func() {
						password := f.password
						a.userAction("password", func(ctx context.Context, s userv1connect.UserServiceClient) error {
							_, err := s.SetPassword(ctx, userv1.SetPasswordRequest_builder{UserId: &id, NewPassword: &password}.Build())
							return err
						}, func(err error) {
							if err == nil {
								f.password = ""
							}
							done(notice)(err)
						})
					})
				})
			})
		}
		if user.GetManaged() {
			detail := style.T("users.pinOff")
			if user.GetHasPin() {
				detail = style.T("users.pinOn")
			}
			setPin := func(pin string) {
				notice := "users.pinCleared"
				if pin != "" {
					notice = "users.pinSet"
				}
				a.userAction("pin", func(ctx context.Context, s userv1connect.UserServiceClient) error {
					_, err := s.SetPin(ctx, userv1.SetPinRequest_builder{UserId: &id, Pin: &pin}.Build())
					return err
				}, func(err error) {
					if err == nil {
						f.pin = ""
					}
					done(notice)(err)
				})
			}
			g.row(style.T("users.pin"), detail, nil, func() {
				ui.Row().Key("pin").Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					pinInput(&f.pin, "0000")
					smallButton(style.T("users.set"), len(f.pin) != 4 || us.busy != "", func() {
						setPin(f.pin)
					})
					if user.GetHasPin() {
						linkButton(style.T("users.clear")).OnClick(func() {
							if us.busy == "" {
								setPin("")
								a.dirty()
							}
						})
					}
				})
			})
			detail = style.T("users.inviteManagedDetail")
			if f.link != "" {
				detail = f.link
			}
			g.row(style.T("users.inviteManaged"), detail, nil, func() {
				if f.link != "" {
					a.copyButton(f.link)
					return
				}
				smallButton(style.T("users.createLink"), us.busy != "", func() {
					var token string
					a.userAction("invite", func(ctx context.Context, s userv1connect.UserServiceClient) error {
						res, err := s.CreateInvitation(ctx, userv1.CreateInvitationRequest_builder{
							UserId: &id, MaxUses: new(int32(1)), ValidFor: durationpb.New(7 * 24 * time.Hour),
						}.Build())
						token = res.GetToken()
						return err
					}, func(err error) {
						f.signErr = err
						if err == nil {
							f.link = a.invitationLink(token)
						}
					})
				})
			})
		}
		if user.GetHasTotp() {
			g.row(style.T("users.totp"), style.T("users.totpDetail"), nil, func() {
				dangerButton(style.T("users.turnOff"), us.busy != "", func() {
					a.userAction("totp", func(ctx context.Context, s userv1connect.UserServiceClient) error {
						_, err := s.DeleteTotp(ctx, userv1.DeleteTotpRequest_builder{UserId: &id}.Build())
						return err
					}, func(err error) { f.signErr = err })
				})
			})
		}
		for _, k := range user.GetPasskeys() {
			var detail []string
			if k.GetRpId() != "" {
				detail = append(detail, k.GetRpId())
			}
			if k.HasLastUseTime() {
				detail = append(detail, style.T("users.lastUsed", "date", mediumDate(k.GetLastUseTime().AsTime())))
			}
			name := k.GetName()
			if name == "" {
				name = style.T("users.passkey")
			}
			g.row(name, strings.Join(detail, " · "), nil, func() {
				dangerButton(style.T("action.delete"), us.busy != "", func() {
					key := k.GetId()
					a.userAction("passkey", func(ctx context.Context, s userv1connect.UserServiceClient) error {
						_, err := s.DeletePasskey(ctx, userv1.DeletePasskeyRequest_builder{UserId: &id, Id: &key}.Build())
						return err
					}, func(err error) { f.signErr = err })
				}).Key(k.GetId())
			})
		}
	})
}

// invitationLink returns the link of an invitation's token on the server
// chosen.
func (a *App) invitationLink(token string) string {
	return strings.TrimSuffix(a.chosenServer().GetAddress(), "/") + "/invite#" + url.PathEscape(token)
}

// copyButton builds a button copying a link.
func (a *App) copyButton(link string) {
	c := ui.Current()
	us := &a.settingsState.admin.people
	label := style.T("users.copyLink")
	if us.copied == link {
		label = style.T("users.copied")
	}
	smallButton(label, false, func() {
		c.WriteClipboard(link)
		us.copied = link
	})
}

// invitationsGroup builds the server's invitation links: making one,
// which shows its link once, and revoking them; and the links made for
// managed users.
func (a *App) invitationsGroup(users []*userv1.User) {
	us := &a.settingsState.admin.people
	f := &us.invites
	t := adminTask(a, &us.invitations, "invitations", func(ctx context.Context, s string) ([]*userv1.Invitation, error) {
		res, err := a.userService(s).ListInvitations(ctx, &userv1.ListInvitationsRequest{})
		return res.GetInvitations(), err
	})
	// Links used up can no longer be accepted.
	var list, conversions []*userv1.Invitation
	for _, i := range t.value {
		switch {
		case i.GetUses() >= i.GetMaxUses():
		case i.GetUserId() != "":
			conversions = append(conversions, i)
		default:
			list = append(list, i)
		}
	}
	// The link made is shown until its invitation is revoked or used up.
	link := ""
	if f.link != "" && slices.ContainsFunc(list, func(i *userv1.Invitation) bool { return i.GetId() == f.madeID }) {
		link = f.link
	}
	footer := style.T("users.invitationsFooter")
	if err := cmp.Or(t.err, f.err); err != nil {
		footer = errorMessage(err)
	}
	control := func() {
		if f.making {
			return
		}
		b := ui.ButtonBase().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Label(style.T("users.invite"))
		colors := style.Colors()
		b.Children(func() {
			ui.Icon(style.Icon("add", false)).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(style.Color(colors.AccentText)))
			style.Text(ui.Text(style.T("users.invite")), style.Type().Callout).Style(mygostyle.FontWeight(600), mygostyle.TextColor(style.Color(colors.AccentText)))
		})
		b.OnClick(func() {
			*f = invitesForm{making: true, uses: 1, days: 7, all: true, download: true}
			a.dirty()
		})
	}
	revoke := func(id string) {
		a.userAction("revoke", func(ctx context.Context, s userv1connect.UserServiceClient) error {
			_, err := s.DeleteInvitation(ctx, userv1.DeleteInvitationRequest_builder{Id: &id}.Build())
			return err
		}, func(err error) { f.err = err })
	}
	groupWith("invitations", style.T("users.invitations"), control, footer, func(g *settingsGroup) {
		if link != "" {
			g.row(style.T("users.linkMade"), link, nil, func() { a.copyButton(link) })
		}
		if f.making {
			g.row(style.T("users.maxUses"), "", nil, func() {
				ui.NumberInput(bindFloat(&f.uses), 1, 100, 1).Label(style.T("users.maxUses"))
			})
			g.row(style.T("users.validDays"), "", nil, func() {
				ui.NumberInput(bindFloat(&f.days), 1, 30, 1).Label(style.T("users.validDays"))
			})
			g.switchRow(style.T("users.allLibraries"), "", &f.all)
			if !f.all {
				for _, l := range a.adminLibraries().value {
					if !accessible(l) {
						continue
					}
					on := slices.Contains(f.ids, l.GetId())
					g.checkRow(l.GetName(), &on, false, func(v bool) {
						if v {
							f.ids = append(f.ids, l.GetId())
						} else {
							f.ids = slices.DeleteFunc(f.ids, func(x string) bool { return x == l.GetId() })
						}
					})
				}
			}
			g.switchRow(style.T("users.allowDownload"), "", &f.download)
			g.block(func() {
				ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
					ui.PrimaryButton(style.T("users.createLink")).Disabled(us.busy != "").OnClick(func() {
						access := userv1.UserPolicy_builder{AllLibraries: new(f.all), AllowDownload: new(f.download)}
						if !f.all {
							access.LibraryIds = slices.Clone(f.ids)
						}
						req := userv1.CreateInvitationRequest_builder{
							MaxUses: new(int32(f.uses)), ValidFor: durationpb.New(time.Duration(f.days) * 24 * time.Hour), Access: access.Build(),
						}.Build()
						var res *userv1.CreateInvitationResponse
						a.userAction("invite", func(ctx context.Context, s userv1connect.UserServiceClient) (err error) {
							res, err = s.CreateInvitation(ctx, req)
							return err
						}, func(err error) {
							f.err = err
							if err == nil {
								f.making, f.madeID, f.link = false, res.GetInvitation().GetId(), a.invitationLink(res.GetToken())
							}
						})
						a.dirty()
					})
					linkButton(style.T("action.cancel")).OnClick(func() {
						f.making = false
						a.dirty()
					})
				})
			})
		}
		for _, i := range list {
			label := style.T("users.invitationUses", "uses", i.GetUses(), "max", i.GetMaxUses())
			a.invitationRow(g, i, label, revoke)
		}
		if t.loaded && t.err == nil && len(list) == 0 && !f.making && link == "" {
			g.note(style.T("users.noInvitations"), false)
		}
	})
	if len(conversions) > 0 {
		group("conversions", style.T("users.conversionLinks"), "", func(g *settingsGroup) {
			for _, i := range conversions {
				label := i.GetUserId()
				if j := slices.IndexFunc(users, func(u *userv1.User) bool { return u.GetId() == i.GetUserId() }); j >= 0 {
					label = userName(users[j])
				}
				a.invitationRow(g, i, label, revoke)
			}
		})
	}
}

func (a *App) invitationRow(g *settingsGroup, i *userv1.Invitation, label string, revoke func(id string)) {
	detail := style.T("users.expires", "date", mediumDate(i.GetExpireTime().AsTime()))
	if i.HasCreateTime() {
		detail += " · " + style.T("users.created", "date", mediumDate(i.GetCreateTime().AsTime()))
	}
	g.row(label, detail, nil, func() {
		dangerButton(style.T("users.revoke"), a.settingsState.admin.people.busy != "", func() {
			revoke(i.GetId())
		}).Key(i.GetId())
	})
}

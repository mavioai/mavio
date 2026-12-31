package rpc

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/mavioai/mavio/apps/server/internal/activity"
	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/events"
	"github.com/mavioai/mavio/libs/core"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1/userv1connect"
)

// UserService implements mavio.user.v1.UserService.
type UserService struct {
	store core.Store
	// Activity records account changes; nil records none.
	Activity *activity.Log
	// Passkeys creates users' passkeys; nil creates none.
	Passkeys *auth.Passkeys
	// TOTP sets up users' TOTP; nil sets up none.
	TOTP *auth.TOTP
	// Requests returns the request settings, whose default permissions new
	// users get; nil uses the defaults.
	Requests func() core.RequestSettings
}

// defaultRequestPermissions returns the request permissions new users
// get.
func (s *UserService) defaultRequestPermissions() core.RequestPermissions {
	if s.Requests == nil {
		return core.DefaultRequestSettings().DefaultPermissions
	}
	return s.Requests().DefaultPermissions
}

var _ userv1connect.UserServiceHandler = (*UserService)(nil)

// NewUserService returns a UserService backed by store.
func NewUserService(store core.Store) *UserService { return &UserService{store: store} }

// admin returns the caller when they are an administrator.
func admin(ctx context.Context) (auth.Principal, error) {
	p, err := principal(ctx)
	if err != nil {
		return p, err
	}
	if !p.User.IsAdmin() {
		return p, connect.NewError(connect.CodePermissionDenied, "administrator required")
	}
	return p, nil
}

// ListUsers lists all users.
func (s *UserService) ListUsers(ctx context.Context, _ *userv1.ListUsersRequest) (*userv1.ListUsersResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	users, err := s.store.Users().List(ctx)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*userv1.User, len(users))
	for i := range users {
		if out[i], err = describeUser(ctx, s.store, &users[i]); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	return userv1.ListUsersResponse_builder{Users: out}.Build(), nil
}

// GetUser returns one user.
func (s *UserService) GetUser(ctx context.Context, req *userv1.GetUserRequest) (*userv1.GetUserResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	u, err := s.store.Users().Get(ctx, core.MustParseID(req.GetId()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := describeUser(ctx, s.store, &u)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return userv1.GetUserResponse_builder{User: out}.Build(), nil
}

// GetCurrentUser returns the caller.
func (s *UserService) GetCurrentUser(ctx context.Context, _ *userv1.GetCurrentUserRequest) (*userv1.GetCurrentUserResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out, err := describeUser(ctx, s.store, &p.User)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return userv1.GetCurrentUserResponse_builder{User: out}.Build(), nil
}

// CreateUser creates a member or a managed user; the administrator is
// created at setup.
func (s *UserService) CreateUser(ctx context.Context, req *userv1.CreateUserRequest) (*userv1.CreateUserResponse, error) {
	if err := standaloneOnly(ctx, s.store); err != nil {
		return nil, err
	}
	p, err := admin(ctx)
	if err != nil {
		return nil, err
	}
	kind := core.UserMember
	if req.GetManaged() {
		kind = core.UserManaged
	}
	u := core.User{
		Name:         req.GetName(),
		Kind:         kind,
		AuthProvider: req.GetAuthProvider(),
		Restriction:  restrictionFromProto(req.GetRestriction()),
		Access:       core.LibraryAccess{AllowDownload: true},
		Policy:       core.UserPolicy{AllowTranscoding: true, Requests: s.defaultRequestPermissions()},
	}
	switch {
	case req.GetAdmin():
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the server has one administrator")
	case kind == core.UserManaged && (u.AuthProvider != "" || req.GetPassword() != ""):
		return nil, connect.NewError(connect.CodeInvalidArgument, "managed users have no credentials")
	case kind != core.UserManaged && (req.GetRestriction() != userv1.RestrictionProfile_RESTRICTION_PROFILE_UNSPECIFIED || req.HasPin()):
		return nil, connect.NewError(connect.CodeInvalidArgument, "members set their own PINs and have no restriction profile")
	case kind == core.UserMember && u.AuthProvider == "" && req.GetPassword() == "":
		return nil, connect.NewError(connect.CodeInvalidArgument, "a password is required")
	}
	if req.HasPolicy() {
		u.Policy, u.Access = policyFromProto(req.GetPolicy(), u.Policy.Requests)
	}
	if req.HasPlaybackPreferences() {
		u.Preferences = preferencesFromProto(req.GetPlaybackPreferences(), u.Preferences)
	}
	var creds []core.Credential
	err = s.store.InTx(ctx, func(tx core.Store) error {
		if err := tx.Users().Create(ctx, &u); err != nil {
			return err
		}
		for kind, secret := range map[core.CredentialKind]string{core.CredentialPassword: req.GetPassword(), core.CredentialPIN: req.GetPin()} {
			if secret != "" && (kind != core.CredentialPassword || u.AuthProvider == "") {
				if err := putSecret(ctx, tx, u.ID, kind, secret); err != nil {
					return err
				}
			}
		}
		var err error
		creds, err = tx.Credentials().List(ctx, u.ID)
		return err
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	s.accountChanged(ctx, p, "user.created", "created", u)
	return userv1.CreateUserResponse_builder{User: userToProto(&u, creds)}.Build(), nil
}

// UpdateUser changes a user's name, state, policy and restriction
// profile; the administrator stays the administrator and enabled.
func (s *UserService) UpdateUser(ctx context.Context, req *userv1.UpdateUserRequest) (*userv1.UpdateUserResponse, error) {
	p, err := admin(ctx)
	if err != nil {
		return nil, err
	}
	var u core.User
	err = s.store.InTx(ctx, func(tx core.Store) error {
		var err error
		if u, err = tx.Users().Get(ctx, core.MustParseID(req.GetId())); err != nil {
			return err
		}
		mavioDev, err := inMavioDevMode(ctx, tx)
		if err != nil {
			return err
		}
		// In mavio.dev mode the account's names, access and restriction
		// are mavio.dev's; the server's own policy stays the server's.
		if mavioDev && (req.GetName() != u.Name || req.GetDisabled() != u.Disabled || restrictionFromProto(req.GetRestriction()) != u.Restriction) {
			return errMavioDevMode
		}
		access := u.Access
		switch {
		case req.HasAdmin() && req.GetAdmin() != u.IsAdmin():
			return connect.NewError(connect.CodeFailedPrecondition, "the server has one administrator")
		case u.IsAdmin() && req.GetDisabled():
			return connect.NewError(connect.CodeFailedPrecondition, "the administrator cannot be disabled")
		case u.Kind != core.UserManaged && req.GetRestriction() != userv1.RestrictionProfile_RESTRICTION_PROFILE_UNSPECIFIED:
			return connect.NewError(connect.CodeInvalidArgument, "only managed users have restriction profiles")
		}
		u.Name, u.Disabled = req.GetName(), req.GetDisabled()
		u.Restriction = restrictionFromProto(req.GetRestriction())
		if req.HasPolicy() {
			u.Policy, u.Access = policyFromProto(req.GetPolicy(), u.Policy.Requests)
		}
		if mavioDev {
			u.Access = access
		}
		return tx.Users().Update(ctx, &u)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	s.accountChanged(ctx, p, "user.updated", "changed", u)
	out, err := describeUser(ctx, s.store, &u)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return userv1.UpdateUserResponse_builder{User: out}.Build(), nil
}

// DeleteUser removes an account with its state and sessions; the
// administrator cannot be removed, nor, in mavio.dev mode, an account
// with access.
func (s *UserService) DeleteUser(ctx context.Context, req *userv1.DeleteUserRequest) (*userv1.DeleteUserResponse, error) {
	p, err := admin(ctx)
	if err != nil {
		return nil, err
	}
	var u core.User
	err = s.store.InTx(ctx, func(tx core.Store) error {
		var err error
		if u, err = tx.Users().Get(ctx, core.MustParseID(req.GetId())); err != nil {
			return err
		}
		if u.IsAdmin() {
			return connect.NewError(connect.CodeFailedPrecondition, "the administrator cannot be deleted")
		}
		// In mavio.dev mode only accounts without access are purged.
		mavioDev, err := inMavioDevMode(ctx, tx)
		if err != nil {
			return err
		}
		if mavioDev && !u.Disabled {
			return connect.NewError(connect.CodeFailedPrecondition, "the account has access to the server; revoke it at mavio.dev first")
		}
		if err := tx.PluginAccounts().DeleteByUser(ctx, u.ID); err != nil {
			return err
		}
		return tx.Users().Delete(ctx, u.ID)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	s.accountChanged(ctx, p, "user.deleted", "deleted", u)
	return &userv1.DeleteUserResponse{}, nil
}

// SetPassword sets a user's password: the administrator sets anyone's,
// users change their own with the current one. A managed user given a
// password becomes a member, without its restriction profile. The user's
// other sessions end.
func (s *UserService) SetPassword(ctx context.Context, req *userv1.SetPasswordRequest) (*userv1.SetPasswordResponse, error) {
	if err := standaloneOnly(ctx, s.store); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id := core.MustParseID(req.GetUserId())
	self := id == p.User.ID
	if !self && !p.User.IsAdmin() {
		return nil, connect.NewError(connect.CodePermissionDenied, "administrator required")
	}
	var u core.User
	err = s.store.InTx(ctx, func(tx core.Store) error {
		var err error
		if u, err = tx.Users().Get(ctx, id); err != nil {
			return err
		}
		if u.AuthProvider != "" {
			return connect.NewError(connect.CodeFailedPrecondition, "the user signs in through "+u.AuthProvider)
		}
		if u.Kind == core.UserManaged && self {
			return connect.NewError(connect.CodePermissionDenied, "the administrator makes a managed user a member")
		}
		if self {
			current, err := tx.Credentials().Get(ctx, id, core.CredentialPassword)
			if err != nil && !errors.Is(err, core.ErrNotFound) {
				return err
			}
			if ok, _, err := auth.VerifyPassword(current.Data, req.GetCurrentPassword()); err != nil || !ok {
				return connect.NewError(connect.CodePermissionDenied, "wrong current password")
			}
		}
		if err := putSecret(ctx, tx, id, core.CredentialPassword, req.GetNewPassword()); err != nil {
			return err
		}
		if u.Kind == core.UserManaged {
			u.Kind, u.Restriction = core.UserMember, core.RestrictionNone
			if err := tx.Users().Update(ctx, &u); err != nil {
				return err
			}
		}
		sessions, err := tx.AuthSessions().ListForUser(ctx, id)
		if err != nil {
			return err
		}
		for _, sess := range sessions {
			if sess.ID != p.Session.ID {
				if err := tx.AuthSessions().Delete(ctx, sess.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	s.accountChanged(ctx, p, "user.password_changed", "changed the password of", u)
	return &userv1.SetPasswordResponse{}, nil
}

// SetPin sets or clears a PIN: the administrator sets managed users',
// other users their own.
func (s *UserService) SetPin(ctx context.Context, req *userv1.SetPinRequest) (*userv1.SetPinResponse, error) {
	if err := standaloneOnly(ctx, s.store); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id := core.MustParseID(req.GetUserId())
	var u core.User
	err = s.store.InTx(ctx, func(tx core.Store) error {
		var err error
		if u, err = tx.Users().Get(ctx, id); err != nil {
			return err
		}
		managed := u.Kind == core.UserManaged
		switch {
		case managed && !p.User.IsAdmin(), !managed && id != p.User.ID:
			return connect.NewError(connect.CodePermissionDenied, "the administrator sets managed users' PINs, and users their own")
		case req.GetPin() == "":
			return tx.Credentials().Delete(ctx, id, core.CredentialPIN)
		default:
			return putSecret(ctx, tx, id, core.CredentialPIN, req.GetPin())
		}
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	s.accountChanged(ctx, p, "user.pin_changed", "changed the PIN of", u)
	return &userv1.SetPinResponse{}, nil
}

// accountChanged records a change of u's account by p; the activity
// concerns u, and its "by" attribute names p.
func (s *UserService) accountChanged(ctx context.Context, p auth.Principal, eventType, verb string, u core.User) {
	a := core.Activity{Type: eventType, UserID: u.ID, Title: fmt.Sprintf("%s %s user %s", p.User.Name, verb, u.Name)}
	if !p.User.ID.IsZero() {
		a.Attributes = map[string]string{"by": p.User.ID.String()}
	}
	a = activity.Titled(a, activity.KindKey(eventType), map[string]string{"user": p.User.Name, "target": u.Name})
	s.Activity.Record(ctx, a)
}

// UpdatePlaybackPreferences changes the caller's playback preferences.
func (s *UserService) UpdatePlaybackPreferences(ctx context.Context, req *userv1.UpdatePlaybackPreferencesRequest) (*userv1.UpdatePlaybackPreferencesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var u core.User
	err = s.store.InTx(ctx, func(tx core.Store) error {
		if u, err = tx.Users().Get(ctx, p.User.ID); err != nil {
			return err
		}
		u.Preferences = preferencesFromProto(req.GetPlaybackPreferences(), u.Preferences)
		return tx.Users().Update(ctx, &u)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return userv1.UpdatePlaybackPreferencesResponse_builder{PlaybackPreferences: userToProto(&u, nil).GetPlaybackPreferences()}.Build(), nil
}

// UpdateSubtitleAppearance gives kinds of the calling user's devices a
// subtitle appearance, or takes them back to their defaults.
func (s *UserService) UpdateSubtitleAppearance(ctx context.Context, req *userv1.UpdateSubtitleAppearanceRequest) (*userv1.UpdateSubtitleAppearanceResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var u core.User
	err = s.store.InTx(ctx, func(tx core.Store) error {
		if u, err = tx.Users().Get(ctx, p.User.ID); err != nil {
			return err
		}
		looks := maps.Clone(u.Preferences.SubtitleAppearances)
		if looks == nil {
			looks = map[core.DeviceKind]core.SubtitleAppearance{}
		}
		for _, k := range req.GetDeviceKinds() {
			kind := key(deviceKinds, k)
			if !req.HasAppearance() {
				delete(looks, kind)
				continue
			}
			old, _ := u.Preferences.SubtitleAppearance(kind)
			looks[kind] = appearanceFromProto(req.GetAppearance(), old)
		}
		u.Preferences.SubtitleAppearances = looks
		return tx.Users().Update(ctx, &u)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return userv1.UpdateSubtitleAppearanceResponse_builder{PlaybackPreferences: userToProto(&u, nil).GetPlaybackPreferences()}.Build(), nil
}

// UserDataService implements mavio.user.v1.UserDataService.
type UserDataService struct {
	store    core.Store
	now      func() time.Time
	activity interface{ Publish(core.Activity) }
}

var _ userv1connect.UserDataServiceHandler = (*UserDataService)(nil)

// NewUserDataService returns a UserDataService backed by store.
func NewUserDataService(store core.Store) *UserDataService {
	return &UserDataService{store: store, now: time.Now}
}

// SetActivity connects the server activity bus so track favorite toggles emit
// music.favorite events (e.g. for two-way ListenBrainz recording feedback).
func (s *UserDataService) SetActivity(pub interface{ Publish(core.Activity) }) {
	s.activity = pub
}

// GetUserData returns the caller's state of the items that have some.
func (s *UserDataService) GetUserData(ctx context.Context, req *userv1.GetUserDataRequest) (*userv1.GetUserDataResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]core.ID, len(req.GetItemIds()))
	for i, id := range req.GetItemIds() {
		ids[i] = core.MustParseID(id)
	}
	data, err := s.store.UserData().GetMany(ctx, p.User.ID, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*userv1.UserData, 0, len(data))
	for _, id := range ids {
		if d, ok := data[id]; ok {
			out = append(out, events.UserDataToProto(&d))
		}
	}
	return userv1.GetUserDataResponse_builder{UserData: out}.Build(), nil
}

// UpdateUserData changes the set fields of the caller's state of an item.
// Marking a folder such as a series played or unplayed marks its playable
// descendants.
func (s *UserDataService) UpdateUserData(ctx context.Context, req *userv1.UpdateUserDataRequest) (*userv1.UpdateUserDataResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var data core.UserData
	var favoredTrack *core.Item
	err = s.store.InTx(ctx, func(tx core.Store) error {
		item, err := tx.Items().Get(ctx, core.MustParseID(req.GetItemId()))
		if err != nil {
			return err
		}
		if !p.User.CanAccess(&item) {
			return core.ErrNotFound
		}
		if req.HasFavorite() && item.Kind == core.KindTrack {
			cp := item
			favoredTrack = &cp
		}
		update := func(it *core.Item, fields bool) (core.UserData, error) {
			d, err := tx.UserData().Get(ctx, p.User.ID, it.ID)
			if errors.Is(err, core.ErrNotFound) {
				d = core.UserData{UserID: p.User.ID, ItemID: it.ID}
			} else if err != nil {
				return d, err
			}
			if req.HasPlayed() && it.Kind.SupportsPlayed() {
				s.setPlayed(&d, req.GetPlayed())
			}
			if fields {
				if req.HasFavorite() {
					d.Favorite = req.GetFavorite()
				}
				if req.HasPosition() && it.Kind.SupportsResume() {
					d.Position = req.GetPosition().AsDuration()
				}
				if req.HasRating() {
					d.Rating = new(req.GetRating())
				}
			}
			return d, tx.UserData().Put(ctx, &d)
		}
		if data, err = update(&item, true); err != nil {
			return err
		}
		if !req.HasPlayed() || item.Kind.SupportsPlayed() {
			return nil
		}
		// Read the descendants before writing within the transaction.
		var children []core.Item
		for child, err := range tx.Items().Walk(ctx, core.ItemQuery{ParentID: item.ID, Recursive: true}) {
			if err != nil {
				return err
			}
			if child.Kind.SupportsPlayed() {
				children = append(children, child)
			}
		}
		for i := range children {
			if _, err := update(&children[i], false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if s.activity != nil && favoredTrack != nil {
		artist := ""
		if len(favoredTrack.Artists) > 0 {
			artist = favoredTrack.Artists[0]
		}
		attrs := map[string]string{
			"kind":     "track",
			"title":    favoredTrack.Name,
			"artist":   artist,
			"album":    favoredTrack.Album,
			"favorite": strconv.FormatBool(data.Favorite),
		}
		if favoredTrack.ExternalIDs != nil {
			if mbid := strings.TrimSpace(favoredTrack.ExternalIDs[core.ProviderMusicBrainzTrack]); mbid != "" {
				attrs["musicbrainz_track"] = mbid
			}
		}
		s.activity.Publish(core.Activity{
			ID:         core.NewID(),
			Type:       "music.favorite",
			UserID:     p.User.ID,
			Time:       s.now(),
			Title:      artist + " - " + favoredTrack.Name,
			Attributes: attrs,
		})
	}
	return userv1.UpdateUserDataResponse_builder{UserData: events.UserDataToProto(&data)}.Build(), nil
}

// setPlayed marks an item played or unplayed as Jellyfin does: played
// counts at least one play and clears the resume position; unplayed
// resets the play state.
func (s *UserDataService) setPlayed(d *core.UserData, played bool) {
	if played {
		d.Played, d.Position, d.PlayCount = true, 0, max(d.PlayCount, 1)
		if d.LastPlayedAt == nil {
			d.LastPlayedAt = new(s.now())
		}
		return
	}
	d.Played, d.Position, d.PlayCount, d.LastPlayedAt = false, 0, 0, nil
}

// policyFromProto converts a policy into the user's policy and library
// access record; request permissions it leaves unset are those of
// requests.
func policyFromProto(p *userv1.UserPolicy, requests core.RequestPermissions) (core.UserPolicy, core.LibraryAccess) {
	access := core.LibraryAccess{
		ContentLimits: core.ContentLimits{
			BlockUnrated:  p.GetBlockUnrated(),
			AllowedLabels: p.GetAllowedLabels(),
			BlockedLabels: p.GetBlockedLabels(),
		},
		AllowDownload: p.GetAllowDownload(),
		AllowAdult:    p.GetAllowAdult(),
	}
	out := core.UserPolicy{
		AllowTranscoding:    p.GetAllowTranscoding(),
		MaxStreamingBitrate: p.GetMaxStreamingBitrate(),
		MaxSessions:         int(p.GetMaxSessions()),
		Requests:            requests,
		ArchiveMusic:        p.GetArchiveMusic(),
	}
	r := &out.Requests
	for _, f := range []struct {
		has bool
		v   bool
		to  *bool
	}{
		{p.HasRequestMovies(), p.GetRequestMovies(), &r.Movies},
		{p.HasRequestSeries(), p.GetRequestSeries(), &r.Series},
		{p.HasAutoApproveMovies(), p.GetAutoApproveMovies(), &r.AutoApproveMovies},
		{p.HasAutoApproveSeries(), p.GetAutoApproveSeries(), &r.AutoApproveSeries},
		{p.HasReportIssues(), p.GetReportIssues(), &r.ReportIssues},
	} {
		if f.has {
			*f.to = f.v
		}
	}
	if p.HasMovieQuota() {
		out.MovieQuota = &core.Quota{Limit: int(p.GetMovieQuota().GetLimit()), Days: int(p.GetMovieQuota().GetDays())}
	}
	if p.HasSeriesQuota() {
		out.SeriesQuota = &core.Quota{Limit: int(p.GetSeriesQuota().GetLimit()), Days: int(p.GetSeriesQuota().GetDays())}
	}
	if p.HasMaxParentalRating() {
		access.MaxParentalRating = new(int(p.GetMaxParentalRating()))
	}
	if !p.GetAllLibraries() {
		// Non-nil: only the listed libraries, possibly none.
		access.Libraries = make([]core.ID, 0, len(p.GetLibraryIds()))
		for _, id := range p.GetLibraryIds() {
			access.Libraries = append(access.Libraries, core.MustParseID(id))
		}
	}
	return out, access
}

// preferencesFromProto converts preferences; the subtitle appearances
// stay as old has them, UpdateSubtitleAppearance changing them.
func preferencesFromProto(p *userv1.PlaybackPreferences, old core.PlaybackPreferences) core.PlaybackPreferences {
	out := core.PlaybackPreferences{
		AudioLanguages:             p.GetAudioLanguages(),
		SubtitleLanguages:          p.GetSubtitleLanguages(),
		SecondarySubtitleLanguages: p.GetSecondarySubtitleLanguages(),
		PlayDefaultAudioTrack:      p.GetPlayDefaultAudioTrack(),
		SubtitleAppearances:        old.SubtitleAppearances,
	}
	for mode, v := range subtitleModes {
		if v == p.GetSubtitleMode() {
			out.SubtitleMode = mode
		}
	}
	return out
}

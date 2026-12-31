package core

import (
	"fmt"
	"slices"
	"strconv"
	"time"
)

// User is an account that can sign in and play media: the server's one
// administrator, a member, or a managed user (docs/accounts.md §4.1). Its
// credentials are kept apart, as Credentials.
type User struct {
	ID   ID
	Name string // unique, case-insensitive
	// DisplayName is what the user is shown as: in mavio.dev mode its
	// account's display name; empty shows Name.
	DisplayName string
	Kind        UserKind
	// AuthProvider names the plugin that authenticates the user, such as
	// LDAP; empty means the server's own credentials.
	AuthProvider string
	// AccountID is the Mavio account of a user of a server in mavio.dev
	// mode, unique; empty in standalone mode.
	AccountID string
	// Restriction is a managed user's restriction profile, applied on top
	// of its library access.
	Restriction RestrictionProfile
	Disabled    bool
	Access      LibraryAccess
	Policy      UserPolicy
	Preferences PlaybackPreferences
	Home        HomeLayout
	// AdultPlacement is where the adult content the user may see appears
	// (docs/jav.md §10).
	AdultPlacement AdultPlacement
	// MusicLibraryScope controls whether the user's Music Library defaults
	// to their personal shelf or the whole server catalog.
	MusicLibraryScope MusicLibraryScope
	CreatedAt         time.Time
	LastLoginAt       *time.Time
	// NoAdult hides adult content from the user whatever its access,
	// administrators included; the server sets it while no plugin provides
	// JAV metadata and while the device's session hides adult content. It
	// is never stored.
	NoAdult bool `json:"-"`
}

// UserKind is what a user is to the server.
type UserKind string

// User kinds.
const (
	// UserMember signs in with its own credentials.
	UserMember UserKind = "member"
	// UserAdmin is the server's one administrator, a member that manages
	// it.
	UserAdmin UserKind = "administrator"
	// UserManaged has no credentials and is reached only by switching to
	// it; giving it a credential makes it a member that keeps its data.
	UserManaged UserKind = "managed"
)

// Valid reports whether k is a known user kind.
func (k UserKind) Valid() bool {
	return slices.Contains([]UserKind{UserMember, UserAdmin, UserManaged}, k)
}

// IsAdmin reports whether u is the server's administrator.
func (u *User) IsAdmin() bool { return u.Kind == UserAdmin }

// Validate checks the user's invariants.
func (u *User) Validate() error {
	switch {
	case u.ID.IsZero() || u.Name == "":
		return fmt.Errorf("%w: user requires ID and name", ErrInvalid)
	case !u.Kind.Valid():
		return fmt.Errorf("%w: user %q has unknown kind %q", ErrInvalid, u.Name, u.Kind)
	case u.Kind == UserManaged && u.AuthProvider != "":
		return fmt.Errorf("%w: managed user %q has an auth provider", ErrInvalid, u.Name)
	case u.AccountID != "" && u.AuthProvider != "":
		return fmt.Errorf("%w: user %q of a Mavio account has an auth provider", ErrInvalid, u.Name)
	case !u.Restriction.Valid():
		return fmt.Errorf("%w: user %q has unknown restriction profile %q", ErrInvalid, u.Name, u.Restriction)
	case u.Restriction != RestrictionNone && u.Kind != UserManaged:
		return fmt.Errorf("%w: user %q has a restriction profile but is not managed", ErrInvalid, u.Name)
	case !u.AdultPlacement.Valid():
		return fmt.Errorf("%w: user %q has unknown adult placement %q", ErrInvalid, u.Name, u.AdultPlacement)
	case !u.MusicLibraryScope.Valid():
		return fmt.Errorf("%w: user %q has unknown music library scope %q", ErrInvalid, u.Name, u.MusicLibraryScope)
	case !u.Preferences.SubtitleMode.Valid():
		return fmt.Errorf("%w: user %q has unknown subtitle mode %q", ErrInvalid, u.Name, u.Preferences.SubtitleMode)
	case u.Preferences.validateAppearances() != nil:
		return fmt.Errorf("user %q: %w", u.Name, u.Preferences.validateAppearances())
	case u.Policy.MovieQuota != nil && u.Policy.MovieQuota.Validate() != nil,
		u.Policy.SeriesQuota != nil && u.Policy.SeriesQuota.Validate() != nil:
		return fmt.Errorf("%w: user %q has a negative request quota", ErrInvalid, u.Name)
	}
	return u.Access.Validate()
}

// Credential is what a user signs in or switches with in standalone mode:
// a password, a PIN, a TOTP secret or a passkey. What is stored lets
// nobody sign in from a copy of the database: hashes, public keys, and
// TOTP secrets sealed with a key derived from the server's identity key.
type Credential struct {
	ID     ID
	UserID ID
	Kind   CredentialKind
	// Name tells a user's passkeys apart; empty for other kinds.
	Name string
	// Data is a PHC-format hash (e.g. "$argon2id$v=19$…") for passwords
	// and PINs, the sealed secret for TOTP, and the public key credential
	// for passkeys.
	Data       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// CredentialKind is the kind of a credential.
type CredentialKind string

// Credential kinds.
const (
	// CredentialPassword signs a member in.
	CredentialPassword CredentialKind = "password"
	// CredentialPIN is four digits guarding switching to the user; never a
	// credential for signing in.
	CredentialPIN CredentialKind = "pin"
	// CredentialTOTP is the secret of time-based one-time passwords (RFC
	// 6238), a second factor to a password.
	CredentialTOTP CredentialKind = "totp"
	// CredentialPasskey is a WebAuthn credential, which signs a member in
	// alone; a user may have several.
	CredentialPasskey CredentialKind = "passkey"
)

// Valid reports whether k is a known credential kind.
func (k CredentialKind) Valid() bool {
	return slices.Contains([]CredentialKind{CredentialPassword, CredentialPIN, CredentialTOTP, CredentialPasskey}, k)
}

// Single reports whether a user has at most one credential of kind k:
// every kind but passkeys.
func (k CredentialKind) Single() bool { return k != CredentialPasskey }

// Validate checks the credential's invariants.
func (c *Credential) Validate() error {
	switch {
	case c.ID.IsZero() || c.UserID.IsZero():
		return fmt.Errorf("%w: credential requires ID and user", ErrInvalid)
	case !c.Kind.Valid():
		return fmt.Errorf("%w: unknown credential kind %q", ErrInvalid, c.Kind)
	case c.Data == "":
		return fmt.Errorf("%w: %s credential without data", ErrInvalid, c.Kind)
	}
	return nil
}

// UserPolicy is what a user may do on the server beyond its library
// access: transcoding, streaming and requests.
type UserPolicy struct {
	AllowTranscoding bool
	// MaxStreamingBitrate caps remote streaming, in bits per second; zero
	// means unlimited.
	MaxStreamingBitrate int64
	// MaxSessions limits concurrent playback sessions; zero means unlimited.
	MaxSessions int
	// Requests are what the user may request and report; administrators
	// may do all.
	Requests RequestPermissions
	// MovieQuota and SeriesQuota bound the user's requests; nil uses the
	// server's RequestSettings.
	MovieQuota, SeriesQuota *Quota
	// ArchiveMusic lets a non-administrator archive streaming tracks into
	// accessible music libraries on server storage; off by default.
	ArchiveMusic bool
}

// CanAccess reports whether the user may see the item: their own
// playlists, and other items as their access allows.
func (u *User) CanAccess(it *Item) bool {
	if it.Kind == KindPlaylist {
		return it.UserID == u.ID
	}
	access := u.EffectiveAccess()
	return access.CanAccess(it)
}

// EffectiveAccess returns the user's library access record with its
// restriction profile's rating limit applied; adult content hidden from
// users without AllowAdult, from users who chose to hide it and from every
// user with NoAdult; and adult content let into the places across
// libraries for users who chose to mix it.
func (u *User) EffectiveAccess() LibraryAccess {
	a := u.Access
	a.UserID = u.ID
	a.IsAdmin = u.IsAdmin()
	if limit, ok := u.Restriction.MaxRating(); ok {
		if a.MaxParentalRating == nil || *a.MaxParentalRating > limit {
			a.MaxParentalRating = &limit
		}
		a.BlockUnrated = true
	}
	a.HideAdult = u.NoAdult || u.AdultPlacement == AdultHidden ||
		!u.IsAdmin() && (!a.AllowAdult || u.Restriction != RestrictionNone)
	a.MixAdult = !a.HideAdult && u.AdultPlacement == AdultMixed
	return a
}

// MayAdult reports whether the user may see adult content at all: an
// administrator, or a user with AllowAdult and no restriction profile,
// whatever the placement chosen and the device.
func (u *User) MayAdult() bool {
	return u.IsAdmin() || u.Access.AllowAdult && u.Restriction == RestrictionNone
}

// AdultPlacement is a user's choice where the adult content they may see
// appears (docs/jav.md §10).
type AdultPlacement string

// Adult placements.
const (
	// AdultSeparate, the default, shows adult content only where the user
	// goes to it: its libraries, an adult library's hubs pinned to Home,
	// people's and studios' pages, and a search for a code.
	AdultSeparate AdultPlacement = ""
	// AdultHidden shows it nowhere, as without permission.
	AdultHidden AdultPlacement = "hidden"
	// AdultMixed shows it across libraries too, as any other content.
	AdultMixed AdultPlacement = "mixed"
)

// Valid reports whether p is a known placement.
func (p AdultPlacement) Valid() bool {
	return p == AdultSeparate || p == AdultHidden || p == AdultMixed
}

// RestrictionProfile limits what a managed user sees by content rating,
// after Plex's profiles.
type RestrictionProfile string

// Restriction profiles.
const (
	RestrictionNone         RestrictionProfile = ""
	RestrictionYoungerChild RestrictionProfile = "younger_child"
	RestrictionOlderChild   RestrictionProfile = "older_child"
	RestrictionTeen         RestrictionProfile = "teen"
)

// Valid reports whether r is a known restriction profile.
func (r RestrictionProfile) Valid() bool {
	return slices.Contains([]RestrictionProfile{RestrictionNone, RestrictionYoungerChild, RestrictionOlderChild, RestrictionTeen}, r)
}

// MaxRating returns the highest rating score, an age, the profile allows;
// false for none. Rated items within it alone are shown: up to G and TV-G
// for younger children, PG and TV-PG for older children, PG-13 and TV-14
// for teenagers.
func (r RestrictionProfile) MaxRating() (int, bool) {
	switch r {
	case RestrictionYoungerChild:
		return 6, true
	case RestrictionOlderChild:
		return 12, true
	case RestrictionTeen:
		return 16, true
	}
	return 0, false
}

// SubtitleMode controls automatic subtitle selection.
type SubtitleMode string

// Subtitle modes.
const (
	SubtitlesDefault    SubtitleMode = ""        // follow stream flags
	SubtitlesAlways     SubtitleMode = "always"  // pick a subtitle in the preferred language
	SubtitlesForeign    SubtitleMode = "foreign" // only when the audio is not in the preferred language
	SubtitlesForcedOnly SubtitleMode = "forced"  // only forced subtitles
	SubtitlesNone       SubtitleMode = "none"    // never
	SubtitlesSmart      SubtitleMode = "smart"   // foreign, plus forced in the preferred language
)

// Valid reports whether m is a known subtitle mode.
func (m SubtitleMode) Valid() bool {
	return slices.Contains([]SubtitleMode{SubtitlesDefault, SubtitlesAlways, SubtitlesForeign, SubtitlesForcedOnly, SubtitlesNone, SubtitlesSmart}, m)
}

// PlaybackPreferences are playback defaults chosen by the user.
type PlaybackPreferences struct {
	// AudioLanguages and SubtitleLanguages are ISO 639-2/B codes in order of
	// preference; without SubtitleLanguages the client's language stands in.
	AudioLanguages    []string
	SubtitleLanguages []string
	// SecondarySubtitleLanguages are the languages of a secondary subtitle
	// shown under the primary, in order of preference; none show none.
	SecondarySubtitleLanguages []string
	SubtitleMode               SubtitleMode
	// PlayDefaultAudioTrack prefers the stream flagged default over the
	// preferred language.
	PlayDefaultAudioTrack bool
	// SubtitleAppearances are how the user's devices of each kind draw
	// subtitles, for the kinds the user chose a look for; the others draw
	// their kind's DefaultSubtitleAppearance.
	SubtitleAppearances map[DeviceKind]SubtitleAppearance
}

// SubtitleAppearance is how the user's devices of a kind draw subtitles:
// the look the user chose for it, else the kind's default.
func (p PlaybackPreferences) SubtitleAppearance(kind DeviceKind) (a SubtitleAppearance, chosen bool) {
	if a, ok := p.SubtitleAppearances[kind]; ok {
		return a, true
	}
	return DefaultSubtitleAppearance(kind), false
}

// validateAppearances checks the kinds and looks of SubtitleAppearances.
func (p PlaybackPreferences) validateAppearances() error {
	for kind, a := range p.SubtitleAppearances {
		if !kind.Valid() {
			return fmt.Errorf("%w: unknown device kind %q", ErrInvalid, kind)
		}
		if err := a.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// DeviceKind is a kind of device, which subtitles look alike on.
type DeviceKind string

// Device kinds.
const (
	DevicePhone    DeviceKind = "phone"
	DeviceTablet   DeviceKind = "tablet"
	DeviceComputer DeviceKind = "computer" // the Mac and desktop apps, the web UI elsewhere
	DeviceTV       DeviceKind = "tv"       // television mode included
)

// DeviceKinds are the device kinds, smallest screen first.
var DeviceKinds = []DeviceKind{DevicePhone, DeviceTablet, DeviceComputer, DeviceTV}

// Valid reports whether k is a known device kind.
func (k DeviceKind) Valid() bool { return slices.Contains(DeviceKinds, k) }

// SubtitleAppearance is how the clients draw subtitles. Sizes are shares:
// Size of the default size (a picture's height over 18), SecondarySize of
// the primary's, BottomMargin of the picture's height. Colors are
// "#RRGGBBAA".
type SubtitleAppearance struct {
	// FollowSystem takes the font, colors, edge and background from the
	// device's caption style, and scales Size by its size, where the
	// device has one.
	FollowSystem    bool
	Size            float64
	Font            SubtitleFont
	Bold            bool
	TextColor       string
	Edge            SubtitleEdge
	EdgeColor       string
	BackgroundColor string
	BottomMargin    float64
	// SecondarySize and SecondaryColor draw the secondary subtitle, under
	// the primary; stored by their former names.
	SecondarySize  float64 `json:"OriginalSize"`
	SecondaryColor string  `json:"OriginalColor"`
	ASSOverride    ASSOverride
}

// DefaultSubtitleAppearance is the appearance of a kind of device the
// user chose none for: the device's caption style, white text with a soft
// shadow otherwise, the secondary subtitle smaller and dimmer, sized and placed for how far from its screen the kind is
// watched.
//   - A phone's screen is small and held close: the text is larger, 115 %,
//     its line under it near the bottom (5 %), and the secondary subtitle
//     80 % of the primary's, so that it stays legible.
//   - A tablet's is larger, its text 105 %.
//   - A computer's fills more of the view from up close: 90 %, 7 % above
//     the bottom, clear of a window's edge, the secondary subtitle at 70 %.
//   - A television's is watched from across a room and may lose its edges
//     to overscan: 100 %, 8 % above the bottom, inside the title-safe
//     area, outlined rather than shadowed where the system's caption style
//     is not followed, and the secondary subtitle less dim.
func DefaultSubtitleAppearance(kind DeviceKind) SubtitleAppearance {
	a := SubtitleAppearance{
		FollowSystem: true, Size: 1, TextColor: "#FFFFFFFF", EdgeColor: "#000000FF", BackgroundColor: "#00000000",
		BottomMargin: 0.06, SecondarySize: 0.75, SecondaryColor: "#FFFFFFB8",
	}
	switch kind {
	case DevicePhone:
		a.Size, a.BottomMargin, a.SecondarySize = 1.15, 0.05, 0.8
	case DeviceTablet:
		a.Size = 1.05
	case DeviceComputer:
		a.Size, a.BottomMargin, a.SecondarySize = 0.9, 0.07, 0.7
	case DeviceTV:
		a.BottomMargin, a.Edge, a.SecondaryColor = 0.08, SubtitleEdgeOutline, "#FFFFFFCC"
	}
	return a
}

// Validate checks the appearance's ranges, colors and kinds.
func (a SubtitleAppearance) Validate() error {
	switch {
	case a.Size < 0.5 || a.Size > 2:
		return fmt.Errorf("%w: subtitle size %v is not between 0.5 and 2", ErrInvalid, a.Size)
	case a.SecondarySize < 0.5 || a.SecondarySize > 1:
		return fmt.Errorf("%w: secondary subtitle size %v is not between 0.5 and 1", ErrInvalid, a.SecondarySize)
	case a.BottomMargin < 0 || a.BottomMargin > 0.3:
		return fmt.Errorf("%w: subtitle margin %v is not between 0 and 0.3", ErrInvalid, a.BottomMargin)
	case !slices.Contains([]SubtitleFont{SubtitleFontSystem, SubtitleFontSans, SubtitleFontSerif, SubtitleFontRounded, SubtitleFontMonospace}, a.Font):
		return fmt.Errorf("%w: unknown subtitle font %q", ErrInvalid, a.Font)
	case !slices.Contains([]SubtitleEdge{SubtitleEdgeShadow, SubtitleEdgeNone, SubtitleEdgeOutline, SubtitleEdgeDropShadow, SubtitleEdgeRaised, SubtitleEdgeDepressed}, a.Edge):
		return fmt.Errorf("%w: unknown subtitle edge %q", ErrInvalid, a.Edge)
	case !slices.Contains([]ASSOverride{ASSKeep, ASSScale, ASSForce}, a.ASSOverride):
		return fmt.Errorf("%w: unknown ASS override %q", ErrInvalid, a.ASSOverride)
	}
	for _, c := range []string{a.TextColor, a.EdgeColor, a.BackgroundColor, a.SecondaryColor} {
		if !rgba(c) {
			return fmt.Errorf("%w: subtitle color %q is not #RRGGBBAA", ErrInvalid, c)
		}
	}
	return nil
}

// rgba reports whether c is "#RRGGBBAA".
func rgba(c string) bool {
	if len(c) != 9 || c[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(c[1:], 16, 32)
	return err == nil
}

// SubtitleFont is the family subtitles are drawn in.
type SubtitleFont string

// Subtitle fonts.
const (
	SubtitleFontSystem    SubtitleFont = "" // the platform's interface font
	SubtitleFontSans      SubtitleFont = "sans"
	SubtitleFontSerif     SubtitleFont = "serif"
	SubtitleFontRounded   SubtitleFont = "rounded"
	SubtitleFontMonospace SubtitleFont = "monospace"
)

// SubtitleEdge is what sets subtitles' letters off from the picture.
type SubtitleEdge string

// Subtitle edges.
const (
	SubtitleEdgeShadow     SubtitleEdge = "" // a soft shadow
	SubtitleEdgeNone       SubtitleEdge = "none"
	SubtitleEdgeOutline    SubtitleEdge = "outline"
	SubtitleEdgeDropShadow SubtitleEdge = "drop-shadow"
	SubtitleEdgeRaised     SubtitleEdge = "raised"
	SubtitleEdgeDepressed  SubtitleEdge = "depressed"
)

// ASSOverride is how much of an SSA or ASS subtitle's styling gives way
// to the user's appearance.
type ASSOverride string

// ASS overrides.
const (
	ASSKeep  ASSOverride = ""      // drawn as styled
	ASSScale ASSOverride = "scale" // scaled by Size
	// ASSForce draws dialogue in the user's style; events placed, moved
	// or drawn keep theirs.
	ASSForce ASSOverride = "force"
)

// HomeLayout is a user's choice of what Home shows.
type HomeLayout struct {
	// Pinned reports whether the user chose Home's libraries; when not,
	// Home shows every library the user may access, in name order.
	Pinned bool
	// Libraries are the pinned libraries, in the order Home shows them.
	Libraries []ID
	// HiddenHubs are the IDs of the hubs the user hid.
	HiddenHubs []string
}

// UserData is one user's state for one item.
type UserData struct {
	UserID ID
	ItemID ID
	Played bool
	// PlayCount counts completed playbacks.
	PlayCount int
	// Position is the resume position; zero means start from the beginning.
	Position time.Duration
	// AudioStream, SubtitleStream and SecondarySubtitleStream remember the
	// last selected stream indexes; nil means no remembered choice, -1 for
	// subtitles means off and for the secondary none.
	AudioStream             *int
	SubtitleStream          *int
	SecondarySubtitleStream *int
	Favorite                bool
	Rating                  *float64 // user rating, 0–10
	LastPlayedAt            *time.Time
	UpdatedAt               time.Time
}

// Validate checks the user data's invariants.
func (d *UserData) Validate() error {
	switch {
	case d.UserID.IsZero() || d.ItemID.IsZero():
		return fmt.Errorf("%w: user data requires user and item", ErrInvalid)
	case d.PlayCount < 0 || d.Position < 0:
		return fmt.Errorf("%w: negative play count or position", ErrInvalid)
	case d.Rating != nil && (*d.Rating < 0 || *d.Rating > 10):
		return fmt.Errorf("%w: user rating %v out of range", ErrInvalid, *d.Rating)
	}
	return nil
}

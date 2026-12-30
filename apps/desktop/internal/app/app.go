package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync/atomic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/images"
	"github.com/mavioai/mavio/apps/desktop/internal/mpv"
	"github.com/mavioai/mavio/apps/desktop/internal/style"
	"github.com/mavioai/mavio/apps/desktop/internal/voice"
)

// Core is the shared core, as capi.Client calls it.
type Core interface {
	// Call sends a request and returns its answer.
	Call(ctx context.Context, request *capiv1.Request) (*capiv1.Message, error)
	// Stream is Call for a request answered in parts, given to part in
	// order.
	Stream(ctx context.Context, request *capiv1.Request, part func(*capiv1.Message)) (*capiv1.Message, error)
}

// Appearance is the user's choice of the light or dark theme.
type Appearance string

// The appearances.
const (
	AppearanceSystem Appearance = "system"
	AppearanceLight  Appearance = "light"
	AppearanceDark   Appearance = "dark"
)

// Options are what an App runs with.
type Options struct {
	Core Core
	// Images loads artwork.
	Images *images.Loader
	// Update runs a function on the main thread and draws the window
	// again; it is safe from any goroutine.
	Update func(func())
	// Preferences is the file of the user's preferences of this device.
	Preferences string
	// SetAppearance applies the appearance to the windows.
	SetAppearance func(Appearance)
	// SetLocale shows the app in a language, a BCP 47 tag, or in the
	// system's when empty.
	SetLocale func(string)
	// OpenURL opens a URL in the browser.
	OpenURL func(string) error
	// ChooseFile asks the user for a file of a kind, given by its name
	// and extensions, and returns its path, empty when none was chosen;
	// it blocks until the user answers. Nil chooses none.
	ChooseFile func(kind string, extensions []string) (string, error)
	// MavioDev is the API of the mavio.dev Mavio accounts sign in at.
	MavioDev string
	// NewWindow opens a window of the player's, which view builds, and
	// calls closed once it closes; nil plays in the app's window.
	NewWindow func(view func(), closed func()) Window
	// NewVideo makes a video to play in, in win, the app's window when
	// nil, which tells of its changes from its own goroutine; nil plays
	// nothing.
	NewVideo func(win Window, changed func(mpv.State)) (Video, error)
	// KeepAwake keeps the display awake, for a reason the system shows,
	// until release is called.
	KeepAwake func(reason string) (release func())
	// ToggleFullScreen enters or leaves full screen; IsFullScreen tells
	// which.
	ToggleFullScreen func()
	IsFullScreen     func() bool
	// NextWindow brings the app's next window to the front, the one
	// before when back.
	NextWindow func(back bool)
	// Voice is the audio of the assistant's voice sessions; nil where the
	// platform has no capture, whose assistant takes typed requests.
	Voice voice.Audio
	// Device is this device, as the servers know it.
	Device *capiv1.Device
	// System tells the system's version and the device's maker and
	// model, as far as the system tells them; nil tells none.
	System func(ctx context.Context) System
}

// System is what the system tells of itself and of the device.
type System struct {
	// Version is the system's name and version, as "macOS 26.1".
	Version string
	// Manufacturer and Model are the device's maker and model.
	Manufacturer, Model string
}

// phase is where the app is: starting, signing in, or showing the
// servers.
type phase int

const (
	phaseStarting phase = iota
	phaseSignIn
	phaseReady
)

// preferences are the user's choices on this device.
type preferences struct {
	Appearance Appearance `json:"appearance,omitempty"`
	// SidebarWidth is the width the sidebar's edge was dragged to, shared
	// by the app's sidebar and the settings'; the layout's when zero.
	SidebarWidth float32 `json:"sidebarWidth,omitempty"`
	// TV is the TV mode (docs/tv.md).
	TV bool `json:"tv,omitempty"`
	// Quality is the key of the quality played, of qualities.
	Quality string `json:"quality,omitempty"`
	// NoAutoplayNext stops playing the next episode as one ends.
	NoAutoplayNext bool `json:"noAutoplayNext,omitempty"`
	// PlayerWindows opens a player's window for each video played, else
	// they play one at a time in one.
	PlayerWindows bool `json:"playerWindows,omitempty"`
	// Language is the language the app shows, a tag of design.Locales; the
	// system's when empty.
	Language string `json:"language,omitempty"`
	// Pinned are the advanced tools pinned to the sidebar's Features
	// group, in the order pinned.
	Pinned []string `json:"pinned,omitempty"`
	// Microphone is the ID of the microphone voice sessions capture,
	// empty for the system's default input.
	Microphone string `json:"microphone,omitempty"`
	// Volume is the player's volume as the last video left it, from 0 to
	// 100; full when nil.
	Volume *int `json:"volume,omitempty"`
	// AudioDevice is the name of mpv's device the player's sound plays
	// to, empty for the system's.
	AudioDevice string `json:"audioDevice,omitempty"`
	// AudioDelay shifts the player's sound later by as many seconds, or
	// earlier when negative.
	AudioDelay float64 `json:"audioDelay,omitempty"`
	// TVKeyboard is the mode of the TV mode search's keyboard: "chinese"
	// types pinyin (docs/tv.md §6.4), else letters.
	TVKeyboard string `json:"tvKeyboard,omitempty"`
	// SubtitleStyle is the look of subtitles this device keeps as its
	// own, a SubtitleAppearance in protojson; the account's when empty
	// (docs/clients.md §6.3.36).
	SubtitleStyle json.RawMessage `json:"subtitleStyle,omitempty"`
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// App is the app's state, owned by the main thread.
type App struct {
	ctx  context.Context
	opts Options
	// rev is bumped whenever state changes so the reactive view rebuilds.
	rev *ui.Signal[uint64]
	// loads counts the tasks loading whose result has not reached the
	// main thread yet.
	loads  atomic.Int64
	prefs  preferences
	router *ui.Router
	// inSettings is whether the last frame showed the settings' layout;
	// instantPage shows the next page at once, not fading in, as one
	// going between the layouts.
	inSettings, instantPage bool

	phase phase
	// players are what play: in windows of their own, or one in the
	// app's window.
	players []*player
	// musicMV coordinates Desktop audio vs inline MV surfaces and Concert routing.
	musicMV *MusicVideoCoordinator
	// supportsMusicSpace gates Video Home/Hero Music Video exclusion (false until
	// Desktop ships its dedicated Music Space UI).
	supportsMusicSpace bool
	// subtitleLooks are the playback preferences of the accounts on the
	// servers, with their subtitle appearances, by server, once read.
	subtitleLooks map[string]*userv1.PlaybackPreferences
	// account is the Mavio account signed in, if any.
	account *capiv1.Account
	// userMenuOpen tells whether the user menu is open.
	userMenuOpen bool
	// tvMenuOpen is the key of the TV mode's menu open other than the
	// user menu, "" for none (tvChoiceMenu).
	tvMenuOpen string
	servers    []*capiv1.ServerRecord
	// state is the state of each server's stream.
	state map[string]capiv1.StreamState_State
	// scans are how far the libraries' scans have come, by server and
	// library, as the servers tell administrators.
	scans map[string]map[string]*capiv1.ScanProgress
	// generation counts the changes of the servers' content, so that what
	// shows them loads again.
	generation int
	// locale is the language the core last asked the servers for.
	locale    string
	libraries map[string]*task[*capiv1.Libraries]
	// sessionsChanged counts the changes of the user's devices, so that
	// the remote control shows them again.
	sessionsChanged int
	// itemServer, while set, is the server the downloads' rows act on in
	// place of the one chosen in the settings: an item's details'.
	itemServer string
	// issues are the issues reported with items, and their dialogs.
	issues issuesState
	// switching switches the standalone server's session to another user.
	switching switchState
	assistant assistantState

	places places
	// focus moves focus with the arrow keys in the TV mode.
	focus focusEngine
	// tvKeys is the TV mode's keyboard for fields.
	tvKeys tvKeyboard
	// pagePath is the path of the page being built.
	pagePath string
	// sidebarResizing tells that the sidebar's edge is being dragged, to
	// keep the width it ends at.
	sidebarResizing   bool
	sidebarDragStartX float32
	// contentWidth is the width of the page beside the sidebar.
	contentWidth    float32
	signIn          signIn
	homeState       homeState
	searchState     searchState
	scrolls         map[string]*ui.ScrollState
	grids           map[string]*grid
	libraryStates   map[string]*libraryState
	detailStates    map[string]*detailsState
	personStates    map[string]*personState
	creditStates    map[string]*creditsState
	settingsState   settingsState
	discoverState   discoverState
	discoveredState discoveredState
	// bases are the servers' base URLs, for the Connect clients' responses.
	bases bases
	// unsaved guards the page whose form has unsaved changes.
	unsaved unsavedGuard
}

// New returns the App of opts, which runs until ctx ends.
func New(ctx context.Context, opts Options) *App {
	a := &App{
		ctx:           ctx,
		opts:          opts,
		rev:           ui.NewSignal[uint64](0),
		router:        ui.NewRouter("/home"),
		musicMV:       NewMusicVideoCoordinator(),
		state:         map[string]capiv1.StreamState_State{},
		libraries:     map[string]*task[*capiv1.Libraries]{},
		scrolls:       map[string]*ui.ScrollState{},
		grids:         map[string]*grid{},
		libraryStates: map[string]*libraryState{},
		detailStates:  map[string]*detailsState{},
		personStates:  map[string]*personState{},
		creditStates:  map[string]*creditsState{},
	}
	origUpdate := opts.Update
	a.opts.Update = func(fn func()) {
		wrapped := func() {
			fn()
			a.dirty()
		}
		if origUpdate != nil {
			origUpdate(wrapped)
		} else {
			wrapped()
		}
	}
	a.loadPreferences()
	return a
}

// Start lists the Mavio account and the servers signed in to, showing
// them or the sign-in.
func (a *App) Start() {
	go func() {
		acc, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{GetAccount: &capiv1.GetAccount{}}.Build())
		if err != nil {
			slog.ErrorContext(a.ctx, "get the Mavio account", "error", err)
		}
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{ListServers: &capiv1.ListServers{}}.Build())
		a.opts.Update(func() {
			if err != nil {
				slog.ErrorContext(a.ctx, "list the servers", "error", err)
			}
			// Without a Mavio account, the core answers with an empty one.
			if acc.GetAccount().GetId() != "" {
				a.account = acc.GetAccount()
			}
			a.setServers(m.GetServers().GetServers())
		})
		if _, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{Start: &capiv1.Start{}}.Build()); err != nil {
			slog.ErrorContext(a.ctx, "start the event streams", "error", err)
		}
	}()
}

// Resume follows the servers again as the app comes to the front: their
// event streams, and the Mavio account's servers, among them those it could
// not reach before.
func (a *App) Resume() {
	go func() {
		if _, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{Start: &capiv1.Start{}}.Build()); err != nil {
			slog.ErrorContext(a.ctx, "follow the servers", "error", err)
		}
	}()
}

// setServers shows servers, or the sign-in when there are none and no
// Mavio account brings any.
func (a *App) setServers(servers []*capiv1.ServerRecord) {
	a.servers = servers
	if len(servers) == 0 && a.account == nil {
		a.phase = phaseSignIn
		a.signIn = signIn{}
		return
	}
	a.phase = phaseReady
	a.generation++
}

// Event takes an event of the core, from any goroutine.
func (a *App) Event(e *capiv1.Event) {
	if e.HasTokenChanged() {
		return
	}
	if e.HasServersChanged() {
		a.listServers()
		return
	}
	a.opts.Update(func() {
		id := e.GetServerId()
		switch {
		case e.HasState():
			a.state[id] = e.GetState().GetState()
		case e.HasConnected(), e.HasLibraryChanged(), e.HasUserDataChanged():
			a.generation++
		case e.HasSessionsChanged():
			a.sessionsChanged++
		case e.HasScanProgressChanged():
			a.scanChanged(id, e.GetScanProgressChanged())
		}
	})
}

// listServers lists the servers again, as the Mavio account's change.
func (a *App) listServers() {
	go func() {
		m, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{ListServers: &capiv1.ListServers{}}.Build())
		if err != nil {
			slog.ErrorContext(a.ctx, "list the servers", "error", err)
			return
		}
		a.opts.Update(func() {
			if a.phase == phaseReady {
				a.setServers(m.GetServers().GetServers())
			}
		})
	}()
}

// signOut signs out of the Mavio account, or of every server.
func (a *App) signOut() {
	go func() {
		_, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{SignOut: &capiv1.SignOut{}}.Build())
		if err != nil {
			slog.ErrorContext(a.ctx, "sign out", "error", err)
			return
		}
		a.opts.Update(func() {
			a.account = nil
			for _, p := range slices.Clone(a.players) {
				a.closePlayer(p, true)
			}
			clear(a.libraries)
			a.setServers(nil)
			a.replace("/home")
		})
	}()
}

// windowKeys moves between the app's windows with ⌘` and ⇧⌘` on the Mac.
func (a *App) windowKeys() {
	if goruntime.GOOS != "darwin" || a.opts.NextWindow == nil {
		return
	}
	ui.Shortcut(ui.Cmd, ui.KeyBackquote, func() {
		a.opts.NextWindow(false)
	})
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyBackquote, func() {
		a.opts.NextWindow(true)
	})
}

// registerTVShortcut toggles TV mode with ⌃⌘T on the Mac, Shift+F11 elsewhere.
func (a *App) registerTVShortcut() {
	toggle := func() {
		a.setTV(!a.prefs.TV)
		a.dirty()
	}
	if goruntime.GOOS == "darwin" {
		ui.Shortcut(ui.Ctrl|ui.Super, ui.KeyT, toggle)
		return
	}
	ui.Shortcut(ui.Shift, ui.KeyF11, toggle)
}

// setTV turns the TV mode on or off and keeps it.
func (a *App) setTV(on bool) {
	a.prefs.TV = on
	a.tvKeys = tvKeyboard{}
	a.searchState.pinyin = ""
	a.savePreferences()
	// A television's subtitles look as the television's look says.
	a.restyleSubtitles()
}

// setAppearance applies and keeps the appearance.
func (a *App) setAppearance(appearance Appearance) {
	a.prefs.Appearance = appearance
	if a.opts.SetAppearance != nil {
		a.opts.SetAppearance(appearance)
	}
	a.savePreferences()
}

// setLanguage shows the app in a language and keeps it.
func (a *App) setLanguage(tag string) {
	a.prefs.Language = tag
	if a.opts.SetLocale != nil {
		a.opts.SetLocale(tag)
	}
	a.savePreferences()
}

// askLocale has the core ask the servers for the language the app shows
// in, as the web UI does, so that they name what they send in it, such
// as the metadata of items following their clients' languages; what
// shows the servers' content loads again in it.
func (a *App) askLocale(tag string) {
	if tag == a.locale {
		return
	}
	a.locale = tag
	go func() {
		if _, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{SetLanguages: capiv1.SetLanguages_builder{Tags: []string{tag}}.Build()}.Build()); err != nil {
			slog.ErrorContext(a.ctx, "set the core's languages", "tag", tag, "error", err)
			return
		}
		a.opts.Update(func() { a.generation++ })
	}()
}

// autoplayNext reports whether the next episode plays as one ends.
func (a *App) autoplayNext() bool { return !a.prefs.NoAutoplayNext }

// Appearance returns the appearance the user chose.
func (a *App) Appearance() Appearance {
	if a.prefs.Appearance == "" {
		return AppearanceSystem
	}
	return a.prefs.Appearance
}

func (a *App) loadPreferences() {
	if a.opts.Preferences == "" {
		return
	}
	b, err := os.ReadFile(a.opts.Preferences)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(b, &a.prefs)
	}
	if err != nil {
		slog.WarnContext(a.ctx, "read the preferences", "error", err)
	}
}

func (a *App) savePreferences() {
	if a.opts.Preferences == "" {
		return
	}
	b, err := json.MarshalIndent(a.prefs, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(a.opts.Preferences), 0o755)
	}
	if err == nil {
		err = os.WriteFile(a.opts.Preferences, b, 0o644)
	}
	if err != nil {
		slog.WarnContext(a.ctx, "write the preferences", "error", err)
	}
}

// View builds the window.
func (a *App) View() {
	c := ui.Current()
	a.windowKeys()
	a.registerTVShortcut()
	ui.Dynamic(func() {
		prev := viewApp
		viewApp = a
		defer func() { viewApp = prev }()
		_ = a.rev.Get()
		_ = c.Size().Get()
		_ = a.router.Path()
		curTheme := ui.Untrack(func() *ui.Theme { return c.Theme() })
		dark := curTheme.Dark || a.playerOf(nil) != nil
		if want := style.Theme(dark, a.prefs.TV && a.phase == phaseReady); want != curTheme {
			c.SetTheme(want)
		}
		_ = c.Theme()
		loc := c.Locale()
		style.SetLocale(loc)
		a.askLocale(loc)
		ui.Untrack(func() struct{} {
			a.viewBody()
			return struct{}{}
		})
	})
}

func (a *App) viewBody() {
	switch a.phase {
	case phaseStarting:
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).DragWindow()
	case phaseSignIn:
		a.signInView()
	default:
		a.followUnsaved()
		// The PIN pad of the user switched to shows over every page.
		defer a.pinPad()
		defer a.assistantPanel(nil)
		defer a.unsavedDialog()
		if p := a.playerOf(nil); p != nil {
			a.playerView(p)
			return
		}
		ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
			if !strings.HasPrefix(a.router.Path(), "/settings") {
				a.router.Push("/settings")
				a.dirty()
			}
		})
		// The settings have a layout of their own, as in the web UI. Going
		// between it and the app's, the page shows at once: fading in, it
		// would show through what the other layout left.
		settings := strings.HasPrefix(a.router.Path(), "/settings")
		if settings != a.inSettings {
			a.inSettings, a.instantPage = settings, true
		}
		if a.instantPage {
			a.instantPage = false
			transition := a.router.Transition
			a.router.Transition = ui.PageNone
			defer func() { a.router.Transition = transition }()
		}
		if settings {
			if a.prefs.TV {
				a.tvSettingsView()
				return
			}
			a.router.View(func(r *ui.Route) { a.settings(r) })
			return
		}
		a.shell()
	}
}

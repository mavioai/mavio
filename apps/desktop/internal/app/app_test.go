package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/mavioai/mavio/libs/client-rust/capi"
	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	design "github.com/mavioai/mavio/libs/design/gen/go"
)

// shots is where the screens tests write their frames, when set.
var shots = os.Getenv("MAVIO_SHOTS")

func TestSignIn(t *testing.T) {
	h := newHarness(t, false, 1280, 800)
	if h.app.phase != phaseSignIn {
		t.Fatalf("phase = %v, want = sign-in", h.app.phase)
	}
	h.save(shots, "sign-in")
	h.tt.SetDark(true)
	h.settle()
	h.save(shots, "sign-in-dark")
	h.tt.SetDark(false)
	if err := h.tt.Click("Connect to a Server"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.save(shots, "sign-in-address")
	h.tt.Type("mavio.test")
	if err := h.tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.signIn.step != stepCredentials {
		t.Fatalf("step = %v, want = credentials", h.app.signIn.step)
	}
	h.save(shots, "sign-in-credentials")
}

// A server in the Mavio account mode sends its address back to the Mavio
// account's sign-in, at its mavio.dev.
func TestSignInMavioServer(t *testing.T) {
	h := newHarness(t, false, 1280, 800)
	if err := h.tt.Click("Connect to a Server"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.tt.Type("account.test")
	if err := h.tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.signIn.step != stepMavio {
		t.Fatalf("step = %v, want = the Mavio account's", h.app.signIn.step)
	}
	if h.tt.HasText("Connect to a Server") {
		t.Errorf("texts = %q, want no Connect to a Server", h.tt.Texts())
	}
	if got, want := h.app.mavioAPI(), "https://mavio.dev/api"; got != want {
		t.Errorf("mavioAPI() = %q, want = %q", got, want)
	}
	h.save(shots, "sign-in-mavio-server")
}

// Declined at mavio.dev, the browser's sign-in starts over as cancelled,
// with no error; another failure says why.
func TestSignInBrowserDeclined(t *testing.T) {
	for _, tt := range []struct {
		name  string
		err   error
		shown bool
	}{
		{"declined", &capi.Error{Code: capiv1.Error_CODE_NOT_FOUND, Reason: "the sign-in was cancelled"}, false},
		{"failed", &capi.Error{Code: capiv1.Error_CODE_SERVER, Reason: "mavio.dev failed"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, false, 1280, 800)
			h.core.finishSignInErr = tt.err
			if err := h.tt.Click("Sign In with Mavio"); err != nil {
				t.Fatal(err)
			}
			for range 10 {
				h.settle()
			}
			if len(h.opened) != 1 || h.opened[0] != "https://mavio.dev/authorize?request_uri=r1" {
				t.Errorf("opened = %q, want = mavio.dev's sign-in", h.opened)
			}
			if h.app.signIn.step == stepBrowser || h.app.signIn.browser != nil {
				t.Errorf("step = %v, want = back from the browser", h.app.signIn.step)
			}
			if got := h.app.signIn.err != nil; got != tt.shown {
				t.Errorf("error shown = %v, want = %v (err = %v)", got, tt.shown, h.app.signIn.err)
			}
		})
	}
}

func TestSignInLink(t *testing.T) {
	h := newHarness(t, false, 1280, 900)
	if err := h.tt.Click("Use a Link Code"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.signIn.link.GetUserCode() != "BDWP-HQPK" || h.app.signIn.linkQR == nil {
		t.Fatalf("link = %v, want = the code and its QR code", h.app.signIn.link)
	}
	h.save(shots, "sign-in-link")
}

func TestSignInTV(t *testing.T) {
	h := newHarness(t, false, 1920, 1080)
	h.app.prefs.TV = true
	h.app.dirty()
	h.tt.Frame()
	h.settle()
	if h.app.signIn.step != stepLink || h.app.signIn.link == nil {
		t.Fatalf("step = %v, want = the link code", h.app.signIn.step)
	}
	h.tt.SetDark(true)
	h.settle()
	h.save(shots, "sign-in-tv")
}

func TestHome(t *testing.T) {
	h := newHarness(t, true, 1280, 800)
	if h.app.phase != phaseReady {
		t.Fatalf("phase = %v, want = ready", h.app.phase)
	}
	if !h.tt.HasText("Continue Watching") {
		t.Errorf("texts = %q, want Continue Watching", h.tt.Texts())
	}
	h.save(shots, "home")
	h.tt.SetDark(true)
	h.settle()
	h.save(shots, "home-dark")
}

func TestHomeHero(t *testing.T) {
	h := newHarness(t, true, 1280, 800)
	// The titles come from Home's rows, Continue Watching aside, each with
	// the row's title above it.
	for i := range 5 {
		if h.tt.HasText("A crew drifts beyond the last station.") {
			break
		}
		h.app.homeState.heroAt = i
		h.settle()
	}
	for _, want := range []string{"A crew drifts beyond the last station.", "PG-13", "Science Fiction · Drama", "Details"} {
		if !slices.ContainsFunc(h.tt.Texts(), func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("hero has no %q; texts = %q", want, h.tt.Texts())
		}
	}
	if slices.Contains(h.tt.Texts(), "Thriller") {
		t.Errorf("hero shows a third genre")
	}
	h.save(shots, "home-hero")

	// The pointer over the hero pauses it; away, the next title follows.
	at := h.app.homeState.heroAt
	h.tt.MoveTo(ui.Point{X: 640, Y: 300})
	h.tt.Frame()
	h.tt.Advance(20 * time.Second)
	h.settle()
	if got := h.app.homeState.heroAt; got != at {
		t.Errorf("paused hero moved from %d to %d", at, got)
	}
	h.tt.MoveTo(ui.Point{X: 640, Y: 700})
	h.tt.Frame()
	h.tt.Advance(10 * time.Second)
	h.settle()
	if got := h.app.homeState.heroAt; got == at {
		t.Errorf("hero stayed at %d", got)
	}
}

func TestScreens(t *testing.T) {
	for _, tc := range []struct{ name, route string }{
		{"library", "/library/%s/lib-movies"},
		{"details", "/item/%s/orbit"},
		{"search", "/search"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, true, 1280, 800)
			route := tc.route
			if strings.Contains(route, "%s") {
				route = fmt.Sprintf(route, h.core.s.Server.ID)
			}
			h.app.router.Push(route)
			h.settle()
			h.save(shots, tc.name)
		})
	}
}

func TestSidebarResize(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	edge := func() float32 { return h.app.sidebarWidth() - 3 }
	drag := func(dx float32) {
		x := edge()
		h.tt.MoveTo(ui.Point{X: x, Y: 400})
		h.tt.Press(ui.Point{X: x, Y: 400}, 0)
		h.tt.Frame()
		h.tt.MoveTo(ui.Point{X: x + dx/2, Y: 400})
		h.tt.Frame()
		h.tt.MoveTo(ui.Point{X: x + dx, Y: 400})
		h.tt.Frame()
		h.tt.Release(ui.Point{X: x + dx, Y: 400})
		h.settle()
	}
	want := design.DesktopLayout.Sidebar + 60
	drag(60)
	if got := h.app.sidebarWidth(); got != want {
		t.Fatalf("dragged 60 to the right: width = %v, want = %v", got, want)
	}
	if got := h.app.prefs.SidebarWidth; got != want {
		t.Errorf("kept width = %v, want = %v", got, want)
	}
	drag(500)
	if got := h.app.sidebarWidth(); got != sidebarWidths.max {
		t.Errorf("dragged past the widest: width = %v, want = %v", got, sidebarWidths.max)
	}
	// The settings' sidebar is as wide, and its edge resizes both.
	h.app.router.Push("/settings/appearance")
	h.settle()
	drag(-300)
	if got := h.app.sidebarWidth(); got != sidebarWidths.min {
		t.Errorf("dragged past the narrowest in the settings: width = %v, want = %v", got, sidebarWidths.min)
	}
	h.tt.Key(0, ui.KeyRight)
	h.settle()
	if got := h.app.sidebarWidth(); got != sidebarWidths.min+10 {
		t.Errorf("after the right arrow: width = %v, want = %v", got, sidebarWidths.min+10)
	}
	h.tt.ClickCount(ui.Point{X: edge(), Y: 400}, 1)
	h.tt.ClickCount(ui.Point{X: edge(), Y: 400}, 2)
	h.settle()
	if got := h.app.sidebarWidth(); got != design.DesktopLayout.Sidebar {
		t.Errorf("double-clicked: width = %v, want = %v", got, design.DesktopLayout.Sidebar)
	}
}

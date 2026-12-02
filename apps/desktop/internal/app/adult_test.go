package app

import (
	"slices"
	"testing"

	javv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/jav/v1"
)

// hidesAdult reports whether the fake server's session of a device hides
// adult content.
func (h *harness) hidesAdult(device string) bool {
	h.core.mu.Lock()
	defer h.core.mu.Unlock()
	for _, s := range h.core.sessions {
		if s.GetDeviceName() == device {
			return s.GetHideAdult()
		}
	}
	return false
}

// TestSettingsAdult checks that an administrator chooses where adult
// content appears, hides it on this device and shows it again, and that
// each change fetches again what the app shows.
func TestSettingsAdult(t *testing.T) {
	h := newHarness(t, true, 1280, 1000)
	h.core.jav.available = true
	h.app.generation++
	h.app.router.Push("/settings/devices")
	h.settle()
	// The sidebar lists the section in the server's group.
	if err := h.tt.Click("Adult Content"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got, want := h.app.router.Path(), "/settings/adult"; got != want {
		t.Fatalf("path = %q, want = %q", got, want)
	}
	for _, want := range []string{"Adult Content", "Where adult content appears for you on this server.", "Separately", "In its own libraries, and when searching for a code", "Hide on This Device", "For whoever uses this device"} {
		if !h.tt.HasText(want) {
			t.Errorf("section has no %q; texts = %q", want, h.tt.Texts())
		}
	}

	gen := h.app.generation
	if err := h.tt.Click("Separately"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if err := h.tt.Click("With Everything Else"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got, want := h.core.jav.placements, []javv1.AdultPlacement{javv1.AdultPlacement_ADULT_PLACEMENT_MIXED}; !slices.Equal(got, want) {
		t.Errorf("placements = %v, want = %v", got, want)
	}
	if !h.tt.HasText("Also on Home and in every search") {
		t.Errorf("texts = %q, want = the mixed placement's line", h.tt.Texts())
	}
	if h.app.generation == gen {
		t.Errorf("generation = %d, want = the content fetched again", h.app.generation)
	}

	gen = h.app.generation
	if err := h.tt.Click("Hide on This Device"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.hidesAdult("MacBook Pro") || h.app.generation == gen {
		t.Errorf("hides = %v, generation = %d after %d, want = hidden and the content fetched again", h.hidesAdult("MacBook Pro"), h.app.generation, gen)
	}
	if !h.tt.HasText("This device hides adult content.") {
		t.Errorf("texts = %q, want = the placement shown as the device's", h.tt.Texts())
	}
	// The placement is not chosen while the device hides adult content.
	if err := h.tt.Click("With Everything Else"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.tt.HasText("Hidden") {
		t.Errorf("texts = %q, want = the placement not opened", h.tt.Texts())
	}

	// An administrator shows it again.
	if err := h.tt.Click("Hide on This Device"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.hidesAdult("MacBook Pro") {
		t.Errorf("hides = true, want = shown again by an administrator")
	}
}

// TestSettingsAdultNotAdmin checks that one who does not administer the
// server turns the switch on alone.
func TestSettingsAdultNotAdmin(t *testing.T) {
	h := newHarness(t, true, 1280, 1000)
	h.core.notAdmin = true
	h.core.jav.available = true
	h.app.settingsState.users = nil
	h.app.generation++
	h.app.router.Push("/settings/adult")
	h.settle()
	if !h.tt.HasText("Only an administrator turns this off") {
		t.Fatalf("texts = %q, want = the switch's line for one who does not administer", h.tt.Texts())
	}
	if err := h.tt.Click("Hide on This Device"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.hidesAdult("MacBook Pro") {
		t.Fatalf("hides = false, want = hidden")
	}
	if err := h.tt.Click("Hide on This Device"); err == nil {
		h.settle()
	}
	if !h.hidesAdult("MacBook Pro") {
		t.Errorf("hides = false, want = kept by one who does not administer")
	}
	if e := h.app.settingsState.adult.err; e != nil {
		t.Errorf("err = %v, want = none, the switch disabled", e)
	}

	// The devices mark this one, and offer no switch to one who does not
	// administer the server.
	h.app.router.Push("/settings/devices")
	h.settle()
	if !h.tt.HasText("Mavio for Mac · Online · Hides adult content") {
		t.Errorf("texts = %q, want = this device marked", h.tt.Texts())
	}
	if h.tt.HasText("Hide Adult Content") || h.tt.HasText("Show Adult Content") {
		t.Errorf("texts = %q, want = no device's switch", h.tt.Texts())
	}
}

// TestSettingsAdultDevices checks that an administrator hides and shows
// adult content on the server's devices.
func TestSettingsAdultDevices(t *testing.T) {
	h := newHarness(t, true, 1280, 1000)
	h.core.jav.available = true
	h.app.generation++
	h.app.router.Push("/settings/devices")
	h.settle()
	// This device's comes first.
	if err := h.tt.Click("Hide Adult Content"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.hidesAdult("MacBook Pro") || h.hidesAdult("Living Room TV") {
		t.Fatalf("hides = %v, %v, want = this device alone", h.hidesAdult("MacBook Pro"), h.hidesAdult("Living Room TV"))
	}
	if err := h.tt.Click("Hide Adult Content"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.hidesAdult("Living Room TV") {
		t.Fatalf("hides = false, want = the television hidden")
	}
	if !h.tt.HasText("Mavio for Android TV · Playing The Long Orbit · Hides adult content") {
		t.Errorf("texts = %q, want = the television marked", h.tt.Texts())
	}
	if h.tt.HasText("Hide Adult Content") {
		t.Errorf("texts = %q, want = every device's switch showing", h.tt.Texts())
	}
	if err := h.tt.Click("Show Adult Content"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.hidesAdult("MacBook Pro") {
		t.Errorf("hides = true, want = this device shown again")
	}
}

// TestSettingsAdultUnavailable checks that the section is not there while
// the server has no JAV, or does not allow the user adult content.
func TestSettingsAdultUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		available, notAllowed bool
	}{
		{"no JAV", false, false},
		{"not allowed", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, true, 1280, 1000)
			h.core.jav.available, h.core.jav.notAllowed = tc.available, tc.notAllowed
			h.app.generation++
			h.app.router.Push("/settings/adult")
			h.settle()
			if texts := h.tt.Texts(); slices.Contains(texts, "Adult Content") || !slices.Contains(texts, "Living Room TV") {
				t.Errorf("texts = %q, want = the devices in its place", h.tt.Texts())
			}
		})
	}
}

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
)

func TestSwitchUser(t *testing.T) {
	h := newHarness(t, true, 1280, 800)
	user := func() string {
		h.core.mu.Lock()
		defer h.core.mu.Unlock()
		return h.app.servers[0].GetUserName()
	}
	me := user()
	h.app.userMenuOpen = true
	h.app.dirty()
	h.settle()
	for _, want := range []string{"Switch User", "Anna", "Kids"} {
		if !h.tt.HasText(want) {
			t.Errorf("the user menu has no %q; texts = %q", want, h.tt.Texts())
		}
	}
	if h.tt.HasText("Guest") {
		t.Errorf("the user menu offers a disabled user")
	}
	h.save(shots, "switch-menu")

	// Kids has a PIN: the pad asks for it, a wrong one is refused.
	h.click("Kids")
	h.settle()
	if !h.tt.HasText("Enter Kids's PIN") {
		t.Fatalf("no PIN pad; texts = %q", h.tt.Texts())
	}
	for _, k := range "9999" {
		h.click(string(k))
		h.settle()
	}
	if !h.tt.HasText("The code is incorrect.") {
		t.Errorf("a wrong PIN shows no error; texts = %q", h.tt.Texts())
	}
	if got := user(); got != me {
		t.Errorf("user = %q after a wrong PIN, want = %q", got, me)
	}
	h.save(shots, "switch-pin")
	for _, k := range switchPin {
		h.tt.Key(0, ui.Key0+ui.Key(k-'0'))
		h.settle()
	}
	if got := user(); got != "Kids" {
		t.Errorf("user = %q, want = Kids", got)
	}
	if h.app.switching.asking != nil {
		t.Errorf("the PIN pad stayed open")
	}

	// Anna has none: choosing her switches at once.
	h.app.userMenuOpen = true
	h.app.dirty()
	h.settle()
	h.click("Anna")
	h.settle()
	if got := user(); got != "Anna" {
		t.Errorf("user = %q, want = Anna", got)
	}
	if h.app.userMenuOpen {
		t.Errorf("the user menu stayed open")
	}
}

func TestTVMembers(t *testing.T) {
	h := newHarness(t, true, 1920, 1080)
	h.app.setTV(true)
	h.app.router.Push("/settings")
	h.settle()
	for _, want := range []string{"Switch User", "Anna", "Kids"} {
		if !h.tt.HasText(want) {
			t.Errorf("the TV settings have no %q; texts = %q", want, h.tt.Texts())
		}
	}
	h.save(shots, "tv-members")
	h.click("Kids")
	h.settle()
	if !h.tt.HasText("Enter Kids's PIN") {
		t.Fatalf("no PIN pad; texts = %q", h.tt.Texts())
	}
	h.save(shots, "tv-pin")
	// Back with no digit leaves the pad.
	h.tt.Key(0, ui.KeyBackspace)
	h.settle()
	if h.app.switching.asking != nil {
		t.Errorf("back left the PIN pad open")
	}
}

func TestSwitchHomeMember(t *testing.T) {
	h := newHarness(t, true, 1280, 800)
	h.core.home = &fakeHome{current: "ann"}
	h.app.account = capiv1.Account_builder{Id: "ann", Name: "Ann"}.Build()
	h.app.generation++
	h.app.userMenuOpen = true
	h.app.dirty()
	h.settle()
	for _, want := range []string{"Switch User", "Ann", "Kid"} {
		if !h.tt.HasText(want) {
			t.Errorf("the user menu has no %q; texts = %q", want, h.tt.Texts())
		}
	}
	if h.tt.HasText("Anna") {
		t.Errorf("the user menu lists the standalone server's users with a Mavio account")
	}

	// Kid has a PIN: a wrong one is refused, then a wait asked for, then
	// the password.
	h.click("Kid")
	h.settle()
	if !h.tt.HasText("Enter Kid's PIN") {
		t.Fatalf("no PIN pad; texts = %q", h.tt.Texts())
	}
	pin := func(digits string) {
		for _, k := range digits {
			h.tt.Key(0, ui.Key0+ui.Key(k-'0'))
			h.settle()
		}
	}
	pin("9999")
	if !h.tt.HasText("The PIN is incorrect.") {
		t.Errorf("a wrong PIN shows no error; texts = %q", h.tt.Texts())
	}
	pin("9999")
	if !h.tt.HasText("Too many wrong PINs. Try again later.") {
		t.Errorf("a wait shows no error; texts = %q", h.tt.Texts())
	}
	pin("9999")
	if !h.app.switching.password || !h.tt.HasText("Enter Kid's password") {
		t.Fatalf("no password asked for; texts = %q", h.tt.Texts())
	}
	h.save(shots, "switch-password")
	h.app.switching.secret = homePassword
	h.app.dirty()
	h.settle()
	h.click("Switch User")
	h.settle()
	if got := h.app.account.GetId(); got != "kid" {
		t.Errorf("account = %q, want = kid", got)
	}
	if h.app.switching.asking != nil || h.app.userMenuOpen {
		t.Errorf("the dialog or the user menu stayed open")
	}
	var sent *capiv1.SwitchHomeMember
	h.core.mu.Lock()
	for _, r := range h.core.requests {
		if r.HasSwitchHomeMember() {
			sent = r.GetSwitchHomeMember()
		}
	}
	h.core.mu.Unlock()
	if sent.GetPassword() != homePassword || sent.GetPin() != "" {
		t.Errorf("switched with pin = %q, password = %q, want = the password alone", sent.GetPin(), sent.GetPassword())
	}
}

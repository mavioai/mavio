package app

import (
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// tvKeyboard is the TV mode's keyboard for fields (docs/tv.md §5), open
// on a field Return was pressed on: what it types goes into the field as
// it is typed, Done keeps it and Back puts back what the field held.
type tvKeyboard struct {
	open  bool
	field ui.TextField
	// original is what the field held, text what the keyboard typed.
	original, text string
	// upper types capitals, more the symbols.
	upper, more bool
	// typed is what a computer's keyboard typed into it since the last
	// frame (tvTyping).
	typed string
}

const (
	tvLetters = "abcdefghijklmnopqrstuvwxyz"
	tvDigits  = "1234567890"
	tvSymbols = "-_.@/:;,?!#$%&*+=()[]{}<>'\"~|\\"
)

// tvKeyboardKeys opens the keyboard with Return on a field no keyboard
// typed into, as a remote's OK, but one whose suggestions show, where it
// chooses one, and builds it while open.
func (a *App) tvKeyboardKeys() {
	k := &a.tvKeys
	if !k.open {
		ui.Shortcut(0, ui.KeyEnter, func() {
			f, ok := ui.Current().FocusedTextField()
			if !ok || f.Expanded {
				return
			}
			*k = tvKeyboard{open: true, field: f, original: f.Text, text: f.Text}
			a.dirty()
		})
		return
	}
	if t := k.typed; t != "" {
		k.typed = ""
		if k.field.Number {
			t = strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' || r == '-' && k.field.Signed || r == '.' && k.field.Decimal {
					return r
				}
				return -1
			}, t)
		}
		a.tvType(func(s string) string { return s + t })
	}
	open := true
	openSig := bindBoolChange(&open, func(v bool) {
		if !v {
			// Escape, and Backspace with it (ui.Context.SetSpatialFocus), is the
			// keyboard's Back.
			a.tvBackKey()
		}
	})
	ui.DialogBase(openSig, func(back, panel ui.Element) {
		back.Style(mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.5)))
		a.tvKeyboardPanel(panel)
	})
}

// tvKeyboardPanel builds the keyboard's panel: the field's label, what is
// typed, the keys, and the keys of what they type, Delete, Clear and Done.
func (a *App) tvKeyboardPanel(panel ui.Element) {
	c := ui.Current()
	k := &a.tvKeys
	colors := style.Colors()
	width := float32(820)
	if k.field.Number {
		width = 440
	}
	w, _ := windowSize(c)
	panel.Style(
		mygostyle.Width(min(width, w-32)),
		mygostyle.Padding(24),
		mygostyle.Gap(16),
		mygostyle.Radius(design.RadiusLg*2),
		mygostyle.Background(style.Color(colors.SurfaceRaised)),
		mygostyle.Shadow(mygostyle.BoxShadow{Y: 10, Blur: 30, Color: mygostyle.RGBA(0, 0, 0, 0.3)}),
	).Label(k.field.Label).OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods == 0 && ev.Key == ui.KeyBackspace {
			a.tvBackKey()
			a.dirty()
			return true
		}
		return false
	})
	panel.Children(func() {
		if k.field.Label != "" {
			style.Text(ui.Text(k.field.Label), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextSecondary)))
		}
		shown := k.text
		if k.field.Password {
			shown = strings.Repeat("•", len([]rune(k.text)))
		}
		ui.Row().Style(mygostyle.MinHeight(64), mygostyle.Padding(0, 20), mygostyle.Radius(12), mygostyle.Align(mygostyle.Center), mygostyle.Background(style.Color(colors.Surface))).Children(func() {
			t := style.Text(ui.Text(shown), style.Type().Title3).Style(mygostyle.TextColor(style.Color(colors.TextPrimary)), mygostyle.Shrink(1), mygostyle.MinWidth(0))
			if !k.field.Multiline {
				t.Style(mygostyle.SingleLine(true))
			}
			ui.Box().Style(mygostyle.Width(2), mygostyle.Height(28), mygostyle.Margin(0, 1), mygostyle.Radius(1), mygostyle.NoShrink(true), mygostyle.Background(style.Color(colors.Accent)))
		})
		var chars []string
		cols := 10
		switch {
		case k.field.Number:
			cols = 3
			chars = strings.Split("123456789", "")
			if k.field.Signed {
				chars = append(chars, "-")
			}
			chars = append(chars, "0")
			if k.field.Decimal {
				chars = append(chars, ".")
			}
		case k.more:
			chars = strings.Split(tvSymbols, "")
		default:
			chars = strings.Split(tvDigits+tvLetters+"-_.@", "")
		}
		ui.Column().Style(mygostyle.Gap(8)).Children(func() {
			for i := 0; i < len(chars); i += cols {
				ui.Row().Key(i).Style(mygostyle.Gap(8)).Children(func() {
					for j := i; j < i+cols; j++ {
						if j >= len(chars) {
							ui.Box().Key(j).Style(mygostyle.Grow(1), mygostyle.Basis(0))
							continue
						}
						ch := chars[j]
						if k.upper {
							ch = strings.ToUpper(ch)
						}
						a.tvTyping(tvKey("k"+chars[j], ch, false, j == 0)).Style(mygostyle.Grow(1), mygostyle.Basis(0)).OnClick(a.act(func() {
							a.tvType(func(s string) string { return s + ch })
						}))
					}
				})
			}
		})
		ui.Row().Style(mygostyle.Gap(8)).Children(func() {
			if !k.field.Number {
				label := "ABC"
				if k.upper {
					label = "abc"
				}
				a.tvTyping(tvKey("upper", label, false, false)).Style(mygostyle.Width(96)).Disabled(k.more).OnClick(a.act(func() {
					k.upper = !k.upper
				}))
				label = "#+="
				if k.more {
					label = "abc"
				}
				a.tvTyping(tvKey("more", label, false, false)).Style(mygostyle.Width(96)).OnClick(a.act(func() {
					k.more = !k.more
				}))
				a.tvTyping(tvKey("space", style.T("search.space"), false, false)).Style(mygostyle.Grow(1), mygostyle.Basis(0)).OnClick(a.act(func() {
					a.tvType(func(s string) string { return s + " " })
				}))
				if k.field.Multiline {
					a.tvTyping(tvKey("newline", "↵", false, false)).Style(mygostyle.Width(80)).OnClick(a.act(func() {
						a.tvType(func(s string) string { return s + "\n" })
					}))
				}
			}
			a.tvTyping(tvKey("delete", style.T("search.backspace"), false, false)).Style(mygostyle.Grow(1), mygostyle.Basis(0)).OnClick(a.act(func() {
				a.tvType(dropLast)
			}))
			a.tvTyping(tvKey("clear", style.T("search.clear"), false, false)).Style(mygostyle.Grow(1), mygostyle.Basis(0)).OnClick(a.act(func() {
				a.tvType(func(string) string { return "" })
			}))
			a.tvTyping(tvKey("done", style.T("action.done"), true, false)).Style(mygostyle.Grow(1), mygostyle.Basis(0)).OnClick(a.act(func() {
				a.tvKeyboardClose()
			}))
		})
	})
}

// tvTyping has key b take what a computer's keyboard types into the
// keyboard while it has focus (docs/tv.md §4), the characters of the
// keyboard's layout, Space typing a space rather than pressing the key;
// Return still presses it, and Backspace is Back.
func (a *App) tvTyping(b ui.Element) ui.Element {
	k := &a.tvKeys
	return b.OnKey(func(ev ui.KeyEvent) bool {
		return ev.Key == ui.KeySpace && ev.Mods == 0
	}).ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputText && ev.Text != "" {
			k.typed += ev.Text
			a.dirty()
		}
	})
}

// tvKey builds a key of the keyboard, the accent's when primary, white
// with focus, with focus as the keyboard opens when first.
func tvKey(key, label string, primary, first bool) ui.Element {
	colors := style.Colors()
	b := ui.ButtonBase().Key(key).Style(mygostyle.Height(56), mygostyle.Radius(10), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Label(label).FocusRing(false)
	if first {
		b.AutoFocus()
	}
	bg, fg := style.Color(colors.Fill), style.Color(colors.TextPrimary)
	if primary {
		bg, fg = style.Color(colors.Button), style.Color(colors.OnButton)
	}
	focused := ui.NewSignal(b.Focused())
	b.OnFocus(focused.Set)
	if focused.Peek() {
		bg, fg = mygostyle.RGB(255, 255, 255), mygostyle.RGB(0, 0, 0)
	}
	b.Style(
		mygostyle.Background(bg),
		mygostyle.Focused(
			mygostyle.Background(mygostyle.RGB(255, 255, 255)),
			mygostyle.Shadow(mygostyle.BoxShadow{Y: 8, Blur: 24, Color: style.Color(colors.TvFocusShadow)}),
		),
	).Children(func() {
		style.Text(ui.Text(label), style.Type().Headline).Style(mygostyle.TextColor(func() mygostyle.Color {
			if focused.Get() {
				return mygostyle.RGB(0, 0, 0)
			}
			return fg
		}))
	})
	return b
}

// tvType changes what the keyboard typed by f, into the field too.
func (a *App) tvType(f func(string) string) {
	c := ui.Current()
	k := &a.tvKeys
	k.text = f(k.text)
	c.SetFieldText(k.field, k.text)
}

// tvBackKey is Back on the keyboard: it deletes a character, and closes
// the keyboard once there is none, putting back what the field held.
func (a *App) tvBackKey() {
	c := ui.Current()
	k := &a.tvKeys
	if k.text != "" {
		a.tvType(dropLast)
		return
	}
	c.SetFieldText(k.field, k.original)
	a.tvKeyboardClose()
}

// tvKeyboardClose closes the keyboard, focus back on the field, to move
// on from or type into again.
func (a *App) tvKeyboardClose() {
	c := ui.Current()
	c.FocusField(a.tvKeys.field)
	a.tvKeys = tvKeyboard{}
	if len(a.focus.items) == 0 {
		a.focus.want = focusFirst
		a.focus.spatialSeed = true
	}
}

// dropLast returns s without its last character.
func dropLast(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(r[:len(r)-1])
}

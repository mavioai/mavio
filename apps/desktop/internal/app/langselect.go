package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	design "github.com/mavioai/mavio/libs/design/gen/go"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// languageOption is a language offered by its ISO 639-2 code, as streams
// carry it, and its name.
type languageOption struct{ code, name string }

// languageOptions are a server's languages by their ISO 639-2 codes, named
// in the app's language where it can, by name, each language once.
func languageOptions(list []*systemv1.Language) []languageOption {
	c := ui.Current()
	var out []languageOption
	for _, l := range list {
		code := l.GetThreeLetterCode()
		if code == "" {
			continue
		}
		name := l.GetName()
		if n := languageName(cmpOr(l.GetCode(), code)); n != "" && n != l.GetCode() && n != code {
			name = n
		}
		// Codes of one language, as a macrolanguage's, are offered once.
		if slices.ContainsFunc(out, func(o languageOption) bool { return o.code == code || o.name == name }) {
			continue
		}
		out = append(out, languageOption{code, name})
	}
	col := collate.New(language.Make(c.Locale()))
	slices.SortFunc(out, func(a, b languageOption) int { return col.CompareString(a.name, b.name) })
	return out
}

// languagesSelect builds a select of several languages, codes in the order
// they were checked, named on it in that order, or none while there are
// none; its first option, none, clears them, and the others check and
// uncheck a language, keeping it open. It reports the codes changed.
func languagesSelect(label, none string, codes []string, options []languageOption, disabled bool, onChange func([]string)) {
	colors := style.Colors()
	dirty := currentDirty()
	nameOf := func(code string) string {
		if i := slices.IndexFunc(options, func(o languageOption) bool { return o.code == code }); i >= 0 {
			return options[i].name
		}
		return code
	}
	names := make([]string, len(codes))
	for i, code := range codes {
		names[i] = nameOf(code)
	}
	shown := none
	if len(names) > 0 {
		shown = strings.Join(names, ", ")
	}
	picked := ui.NewSignal("")
	open := ui.NewSignal(false)
	first := true
	ui.Watch(picked.Get, func(v, _ string) {
		if first {
			first = false
			return
		}
		if v == "" {
			return
		}
		picked.Set("")
		if v == "\x00none" {
			if len(codes) > 0 && onChange != nil {
				onChange(nil)
				dirty()
			}
			return
		}
		open.Set(true)
		var next []string
		if i := slices.Index(codes, v); i >= 0 {
			next = slices.Delete(slices.Clone(codes), i, i+1)
		} else {
			next = append(slices.Clone(codes), v)
		}
		if onChange != nil {
			onChange(next)
			dirty()
		}
	})
	box := ui.Box().Key("languages:" + label)
	var sp *ui.SelectParts[string]
	box.Children(func() {
		sp = ui.SelectBaseOpen(picked, open)
	})
	b := sp.Trigger.Style(
		s.MinHeight(28),
		s.MinWidth(200),
		s.MaxWidth(256),
		s.Padding(0, 6, 0, 8),
		s.Gap(6),
		s.Radius(6),
		s.Align(s.Center),
		s.Background(style.Color(colors.Fill)),
		s.Hover(s.Background(style.Color(colors.FillSelected))),
	).Label(label)
	if disabled {
		b.Disabled(true)
	}
	b.Children(func() {
		fg := colors.TextPrimary
		if len(names) == 0 {
			fg = colors.TextSecondary
		}
		style.Text(ui.Text(shown), style.Type().Callout).Style(s.TextColor(style.Color(fg)), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Icon(style.Icon("expand", false)).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(style.Color(colors.TextSecondary)))
	})
	width := b.Bounds().W
	shadow := design.ElevationLevel3
	sp.Popup(func(panel ui.Element) {
		query := ui.NewSignal("")
		panel.Style(
			s.Margin(4, 0, 0, 0),
			s.MinWidth(max(width, 256)),
			s.Radius(14),
			s.Align(s.Stretch),
			s.Background(style.Color(colors.SurfaceOverlay)),
			s.BorderWidth(1),
			s.BorderColor(style.Color(colors.Border)),
			s.Shadow(s.BoxShadow{X: shadow.X, Y: shadow.Y, Blur: shadow.Blur, Spread: shadow.Spread, Color: style.Color(shadow.Color)}),
		)
		if len(options) >= selectSearchFrom {
			ui.SearchField(query).Placeholder(style.T("nav.search")).AutoFocus().Style(s.Margin(6, 6, 0))
		}
		ui.Dynamic(func() {
			list := options
			if len(options) >= selectSearchFrom {
				q := strings.ToLower(strings.TrimSpace(query.Get()))
				list = slices.DeleteFunc(slices.Clone(options), func(o languageOption) bool {
					return !strings.Contains(strings.ToLower(o.name), q) && !strings.Contains(o.code, q)
				})
			}
			ui.ScrollView().Style(s.MaxHeight(384), s.Radius(14)).Children(func() {
				ui.Column().Style(s.Padding(6), s.Align(s.Stretch)).Children(func() {
					item := func(value, name string, checked bool) {
						it := sp.Item(value).Style(
							s.MinHeight(28),
							s.Padding(0, 8),
							s.Gap(8),
							s.Radius(6),
							s.Align(s.Center),
							s.Hover(s.Background(style.Color(colors.Fill))),
							s.Focused(s.Background(style.Color(colors.Fill))),
						)
						it.Children(func() {
							check := ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true))
							if checked {
								check.Children(func() {
									ui.Icon(style.Icon("check", false)).Style(s.Width(16), s.Height(16), s.TextColor(style.Color(colors.Accent)))
								})
							}
							style.Text(ui.Text(name), style.Type().Body).Style(s.TextColor(style.Color(colors.TextPrimary)), s.SingleLine(true))
						})
					}
					item("\x00none", none, len(codes) == 0)
					for _, o := range list {
						item(o.code, o.name, slices.Contains(codes, o.code))
					}
				})
			})
		})
	})
}

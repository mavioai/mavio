package app

import (
	"slices"
	"strings"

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
func languageOptions(c *ui.Context, list []*systemv1.Language) []languageOption {
	var out []languageOption
	for _, l := range list {
		code := l.GetThreeLetterCode()
		if code == "" {
			continue
		}
		name := l.GetName()
		if n := languageName(c, cmpOr(l.GetCode(), code)); n != "" && n != l.GetCode() && n != code {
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
func languagesSelect(c *ui.Context, label, none string, codes []string, options []languageOption, disabled bool) ([]string, bool) {
	colors := style.Colors(c)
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
	// The value picked, which the select sets and this takes at once.
	picked := ""
	box := ui.Box(c.Key("languages:" + label))
	open := ui.Local(box, "open", func() bool { return false })
	var sp ui.SelectParts[string]
	box.Children(func() { sp = ui.SelectBaseOpen(c, &picked, open) })
	b := sp.Trigger.MinHeight(28).MinWidth(200).MaxWidth(256).Padding(0, 6, 0, 8).Gap(6).Radius(6).AlignItems(ui.Center).
		Background(style.Color(colors.Fill)).Label(label)
	if disabled {
		b.Disabled(true)
	}
	if b.Hovered() || sp.Open() {
		b.Background(style.Color(colors.FillSelected))
	}
	b.Children(func() {
		fg := colors.TextPrimary
		if len(names) == 0 {
			fg = colors.TextSecondary
		}
		style.Text(ui.Text(c, shown), style.Type(c).Callout).TextColor(style.Color(fg)).SingleLine().Grow(1).MinWidth(0)
		ui.Icon(c, style.Icon("expand", false)).Size(14, 14).Shrink(0).TextColor(style.Color(colors.TextSecondary))
	})
	width := b.Bounds().W
	query := ui.Local(b, "query", func() string { return "" })
	if !sp.Open() {
		*query = ""
	}
	shadow := design.ElevationLevel3
	sp.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).MinWidth(max(width, 256)).Radius(14).AlignItems(ui.Stretch).
			Background(style.Color(colors.SurfaceOverlay)).Border(1, style.Color(colors.Border)).
			Shadow(shadow.X, shadow.Y, shadow.Blur, shadow.Spread, style.Color(shadow.Color))
		list := options
		if len(options) >= selectSearchFrom {
			ui.SearchField(c, query).Placeholder(style.T(c, "nav.search")).AutoFocus().Margin(6, 6, 0)
			q := strings.ToLower(strings.TrimSpace(*query))
			list = slices.DeleteFunc(slices.Clone(options), func(o languageOption) bool {
				return !strings.Contains(strings.ToLower(o.name), q) && !strings.Contains(o.code, q)
			})
		}
		ui.Scroll(c).MaxHeight(384).Radius(14).Children(func() {
			ui.Column(c).Padding(6).AlignItems(ui.Stretch).Children(func() {
				item := func(value, name string, checked bool) {
					it := sp.Item(value).MinHeight(28).Padding(0, 8).Gap(8).Radius(6).AlignItems(ui.Center)
					if it.Highlighted() {
						it.Background(style.Color(colors.Fill))
					}
					it.Children(func() {
						check := ui.Box(c).Size(16, 16).Shrink(0)
						if checked {
							check.Children(func() {
								ui.Icon(c, style.Icon("check", false)).Size(16, 16).TextColor(style.Color(colors.Accent))
							})
						}
						style.Text(ui.Text(c, name), style.Type(c).Body).TextColor(style.Color(colors.TextPrimary)).SingleLine()
					})
				}
				item("\x00none", none, len(codes) == 0)
				for _, o := range list {
					item(o.code, o.name, slices.Contains(codes, o.code))
				}
			})
		})
	})
	if !b.Changed() || picked == "" {
		return codes, false
	}
	if picked == "\x00none" {
		return nil, len(codes) > 0
	}
	// Checking another language keeps the select open for more.
	*open = true
	if i := slices.Index(codes, picked); i >= 0 {
		return slices.Delete(slices.Clone(codes), i, i+1), true
	}
	return append(slices.Clone(codes), picked), true
}

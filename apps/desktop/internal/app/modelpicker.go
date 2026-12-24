package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// modelOption is a model to choose, as the web UI's model picker lists
// it: its value, its name, a line of its details, and its provider's ID
// and name; no provider for a choice of none.
type modelOption struct {
	value, label, detail   string
	provider, providerName string
}

// modelOptions are the models of the providers that can be used, by
// prefix + "provider/model", the providers named as names has them.
func modelOptions(prefix string, models []*pluginv1.AiModel, names map[string]string) []modelOption {
	out := make([]modelOption, 0, len(models))
	for _, m := range models {
		out = append(out, modelOption{
			value:        prefix + m.GetProvider() + "/" + m.GetId(),
			label:        cmpOr(m.GetName(), m.GetId()),
			detail:       modelDetail(m),
			provider:     m.GetProvider(),
			providerName: cmpOr(names[m.GetProvider()], m.GetProvider()),
		})
	}
	return out
}

// modelsShown is how many matching models the picker lists at most; more
// are found by typing.
const modelsShown = 200

// providerLogo builds an AI provider's logo, in its own colors or the
// text's for a monochrome one; a chip for a provider without.
func providerLogo(provider string, size float32) {
	colors := style.Colors()
	svg, mono := style.ProviderLogo(provider)
	switch {
	case svg == nil:
		ui.Icon(style.Icon("cpu", false)).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(style.Color(colors.TextTertiary)))
	case mono:
		ui.Icon(svg).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(style.Color(colors.TextPrimary)))
	default:
		ui.Image(svg).Style(s.Width(size), s.Height(size), s.NoShrink(true))
	}
}

// modelLabel builds a model as the picker's rows show it first: its
// provider's logo, its name and, smaller and quieter, its provider's.
func modelLabel(o modelOption, fg s.Color) {
	colors := style.Colors()
	if o.provider != "" {
		providerLogo(o.provider, 16)
	}
	style.Text(ui.Text(o.label), style.Type().Callout).Style(s.TextColor(fg), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	if o.providerName != "" {
		ui.Text(o.providerName).Style(s.FontSize(11), s.TextColor(style.Color(colors.TextTertiary)), s.Opacity(0.75), s.SingleLine(true), s.NoShrink(true))
	}
}

// modelMatches reports whether a model's name, value or provider holds
// what was typed.
func modelMatches(o modelOption, q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	return q == "" || strings.Contains(strings.ToLower(o.label), q) || strings.Contains(strings.ToLower(o.value), q) ||
		strings.Contains(strings.ToLower(o.providerName), q)
}

// modelPicker builds a choice of *value among options, as the web UI's:
// a button showing the model chosen, or placeholder, whose popup searches
// them, in rows of the provider's logo, the model's name and its
// provider's, and the model's details under them.
func modelPicker(label, placeholder string, value *string, options []modelOption, disabled bool, width float32, onChange ...func(string)) ui.Element {
	colors := style.Colors()
	dirty := currentDirty()
	open := ui.NewSignal(false)
	attrs := []s.Attr{
		s.MinHeight(28), s.Width(width), s.Padding(0, 6, 0, 8), s.Gap(6), s.Radius(6), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			if open.Get() {
				return s.Background(style.Color(colors.FillSelected))
			}
			return s.Background(style.Color(colors.Fill))
		}),
	}
	if disabled {
		attrs = append(attrs, s.Opacity(0.5))
	} else {
		attrs = append(attrs, s.Hover(s.Background(style.Color(colors.FillSelected))))
	}
	b := ui.ButtonBase().Key("model-" + label).Style(attrs...).Label(label).Disabled(disabled)
	var chosen *modelOption
	for i := range options {
		if options[i].value == *value {
			chosen = &options[i]
		}
	}
	b.Children(func() {
		if chosen != nil {
			modelLabel(*chosen, style.Color(colors.TextPrimary))
		} else {
			style.Text(ui.Text(placeholder), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		}
		ui.Box().Style(s.Grow(1))
		ui.Icon(style.Icon("expand", false)).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(style.Color(colors.TextSecondary)))
	})
	b.OnClick(func() {
		open.Set(!open.Peek())
	})
	ui.PopoverBase(b, open, func(panel ui.Element) {
		menuPanel(panel, max(width, 256), 0.9, 24, func() {
			query := ui.NewSignal("")
			highlight := ui.NewSignal(0)
			moved := ui.NewSignal(false)
			filtered := func(q string) ([]modelOption, int) {
				var shown []modelOption
				for _, o := range options {
					if modelMatches(o, q) {
						shown = append(shown, o)
					}
				}
				found := len(shown)
				return shown[:min(len(shown), modelsShown)], found
			}
			choose := func(o modelOption) {
				open.Set(false)
				if o.value != *value {
					*value = o.value
					if len(onChange) > 0 && onChange[0] != nil {
						onChange[0](o.value)
					}
					dirty()
				}
			}
			ui.Watch(query.Get, func(_, _ string) {
				highlight.Set(0)
			})
			ui.SearchField(query).Placeholder(style.T("nav.search")).OnSubmit(func() {
				shown, _ := filtered(query.Peek())
				if len(shown) > 0 {
					h := max(0, min(highlight.Peek(), len(shown)-1))
					choose(shown[h])
				}
			}).AutoFocus().Label(label).Style(s.Margin(0, 0, 4, 0))
			ui.Shortcut(0, ui.KeyDown, func() {
				shown, _ := filtered(query.Peek())
				if len(shown) > 0 {
					highlight.Set(min(highlight.Peek()+1, len(shown)-1))
					moved.Set(true)
				}
			})
			ui.Shortcut(0, ui.KeyUp, func() {
				highlight.Set(max(highlight.Peek()-1, 0))
				moved.Set(true)
			})
			ui.Dynamic(func() {
				shown, found := filtered(query.Get())
				hi := max(0, min(highlight.Get(), len(shown)-1))
				wasMoved := moved.Get()
				if len(shown) == 0 {
					style.Text(ui.Text(style.T("schema.noMatches")), style.Type().Callout).Style(s.TextColor(style.Color(colors.TextSecondary)), s.Padding(8, 10))
					return
				}
				ui.ScrollView().Style(s.MaxHeight(384)).Children(func() {
					ui.Column().Style(s.Align(s.Stretch)).Children(func() {
						for i, o := range shown {
							rowAttrs := []s.Attr{s.Direction(s.Vertical), s.MinHeight(32), s.Padding(4, 10), s.Radius(8), s.Align(s.Start), s.Justify(s.Center)}
							switch {
							case i == hi:
								rowAttrs = append(rowAttrs, s.Background(style.Color(colors.Fill)))
							case o.value == *value:
								rowAttrs = append(rowAttrs, s.Background(style.Color(colors.FillSelected)))
							}
							row := ui.ButtonBase().Key("model-" + o.value).Style(rowAttrs...).Label(o.label)
							row.OnHover(func(in bool) {
								if in {
									highlight.Set(i)
									moved.Set(false)
								}
							})
							if i == hi && wasMoved {
								row.ScrollIntoView(ui.ScrollIntoViewOptions{})
							}
							row.Children(func() {
								ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MaxWidth(s.Percent(100))).Children(func() {
									modelLabel(o, style.Color(colors.TextPrimary))
								})
								if o.detail != "" {
									style.Text(ui.Text(o.detail), style.Type().Caption).Style(s.TextColor(style.Color(colors.TextTertiary)), s.SingleLine(true), s.Padding(0, 0, 0, 24), s.MaxWidth(s.Percent(
										100)))
								}
							})
							row.OnClick(func() {
								choose(o)
							})
						}
					})
				})
				if found > len(shown) {
					style.Text(ui.Text(style.T("schema.matchesFirst", "shown", len(shown), "count", found)), style.Type().Caption).
						Style(s.TextColor(style.Color(colors.TextTertiary)), s.Padding(6, 10, 2))
				}
			})
		})
	})
	return b
}

package editor

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func hexColor(s string) style.Color {
	if !doc.ValidColor(s) {
		return style.Color{}
	}
	return style.Hex(s)
}

func colorHex(c style.Color) string {
	switch c.A {
	case 0:
		return ""
	case 255:
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
}

func (e *Editor) SetColor(hex string) {
	e.Format(func(a doc.Attrs) bool { return a.Color == hex }, func(a *doc.Attrs, _ bool) { a.Color = hex })
}

func (e *Editor) SetHighlight(hex string) {
	e.Format(func(a doc.Attrs) bool { return a.Background == hex }, func(a *doc.Attrs, _ bool) { a.Background = hex })
}

func (e *Editor) selectionAttrs() doc.Attrs {
	a, _ := e.ordered()
	n := e.node(a.ID)
	if n == nil || !n.IsText() {
		return doc.Attrs{}
	}
	return n.Delta().AttrsAt(a.Off + 1)
}

type SelectionView struct {
	Start, End       Pos
	Text             string
	Color, Highlight string
	Mixed            bool
}

func (e *Editor) SelectionView() SelectionView {
	var v SelectionView
	e.indexed(func() {
		v.Start, v.End = e.ordered()
		attrs := e.selectionAttrs()
		if e.Collapsed() {
			attrs = doc.Attrs{}
			if e.hasTyping {
				attrs = e.typing
			} else if n := e.node(e.focus.ID); n != nil && n.IsText() {
				attrs = n.Delta().AttrsAt(e.focus.Off)
			}
		} else {
			_, v.Text = e.SelectedText()
			v.Mixed = v.Text != "" && !e.Has(func(a doc.Attrs) bool { return a.Color == attrs.Color && a.Background == attrs.Background })
		}
		v.Color, v.Highlight = attrs.Color, attrs.Background
	})
	return v
}

func (e *Editor) colored() bool {
	return !e.Collapsed() && !e.Has(func(a doc.Attrs) bool { return a.Color == "" && a.Background == "" })
}

var colors = []struct {
	key, hex, dark string
	name           func() string
}{
	{"red", "#ef4444", "#f87171", locales.EditorColorRed}, {"orange", "#f97316", "#fb923c", locales.EditorColorOrange},
	{"yellow", "#eab308", "#facc15", locales.EditorColorYellow}, {"green", "#22c55e", "#4ade80", locales.EditorColorGreen},
	{"teal", "#14b8a6", "#2dd4bf", locales.EditorColorTeal}, {"blue", "#3b82f6", "#60a5fa", locales.EditorColorBlue},
	{"indigo", "#6366f1", "#818cf8", locales.EditorColorIndigo}, {"purple", "#a855f7", "#c084fc", locales.EditorColorPurple},
	{"pink", "#ec4899", "#f472b6", locales.EditorColorPink}, {"brown", "#92400e", "#b98a5e", locales.EditorColorBrown},
	{"gray", "#71717a", "#a1a1aa", locales.EditorColorGray},
}

func textColor(hex string, pal *theme.Palette) style.Color {
	c := hexColor(hex)
	if !pal.Dark || c.A == 0 {
		return c
	}
	for _, col := range colors {
		if light := style.Hex(col.hex); light.R == c.R && light.G == c.G && light.B == c.B {
			return style.Hex(col.dark).Alpha(float32(c.A) / 255)
		}
	}
	return c
}

const highlightAlpha = "40"

func (e *Editor) colorButton() {
	b := ui.Button("").Key("color").Label(locales.EditorColor()).Tooltip(locales.EditorColor()).KeepFocus()
	b.Children(func() {
		ui.Box().Style(
			style.Width(12), style.Height(12), style.Radius(999),
			style.Background(func() style.Color {
				e.overlaySig.Get()
				e.revSig.Get()
				pal := theme.Of()
				if col := e.selectionAttrs().Color; col != "" {
					return textColor(col, pal)
				}
				return pal.Text
			}),
			style.BorderWidth(func() float32 {
				e.overlaySig.Get()
				e.revSig.Get()
				if e.selectionAttrs().Background != "" {
					return 2
				}
				return 0
			}),
			style.BorderColor(func() style.Color {
				e.overlaySig.Get()
				e.revSig.Get()
				if bg := e.selectionAttrs().Background; bg != "" {
					return hexColor(bg).Alpha(1)
				}
				return style.Transparent
			}),
		)
	})
	b.OnClick(func() {
		e.colorOpenSig.Set(!e.colorOpenSig.Peek())
	})
	ui.Popover(b, e.colorOpenSig, func(_ ui.Element) {
		ui.Column().Style(style.Gap(6)).Children(func() {
			e.colorDots("text", locales.EditorColorText(), locales.EditorNoTextColor(),
				func() string { e.overlaySig.Get(); e.revSig.Get(); return e.selectionAttrs().Color },
				"", textColor, e.SetColor)
			e.colorDots("highlight", locales.EditorColorHighlight(), locales.EditorNoHighlight(),
				func() string { e.overlaySig.Get(); e.revSig.Get(); return e.selectionAttrs().Background },
				highlightAlpha,
				func(hex string, _ *theme.Palette) style.Color { return hexColor(hex) }, e.SetHighlight)
		})
	})
}

func (e *Editor) colorDots(key, label, none string, value func() string, alpha string,
	show func(string, *theme.Palette) style.Color, set func(string)) {
	ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(theme.C.TextMuted))
	ui.Row().Key("dots:" + key).Style(style.Gap(6)).Children(func() {
		dot := func(key, name, hex string) {
			selected := func() bool {
				v := value()
				return v == hex || hexColor(v) == hexColor(hex) && hex != ""
			}
			attrs := []style.Attr{
				style.Width(18), style.Height(18), style.Radius(999),
			}
			if hex == "" {
				attrs = append(attrs,
					style.BorderWidth(func() float32 {
						if selected() {
							return 2
						}
						return 1.5
					}),
					style.BorderColor(func() style.Color {
						if selected() {
							return theme.Of().Text
						}
						return theme.Of().Border
					}),
				)
			} else {
				attrs = append(attrs,
					style.Background(func() style.Color { return show(hex, theme.Of()) }),
					style.BorderWidth(func() float32 {
						if selected() {
							return 2
						}
						return 0
					}),
					style.BorderColor(func() style.Color {
						if selected() {
							return theme.Of().Text
						}
						return style.Transparent
					}),
					style.Hover(style.BorderWidth(2), style.BorderColor(style.Palette.Border)),
				)
			}
			d := ui.ButtonBase().Key(key).Style(attrs...).KeepFocus().Label(name).Tooltip(name)
			d.OnClick(func() {
				set(hex)
			})
		}
		dot("none", none, "")
		for _, col := range colors {
			hex := col.hex + "ff"
			if alpha != "" {
				hex = col.hex + alpha
			}
			dot(col.key, col.name(), hex)
		}
	})
}

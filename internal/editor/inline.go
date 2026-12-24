package editor

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
)

// InlineSpans are the spans that show md, inline Markdown, as text size
// DIPs large, of weight and ink, with its marks as a page shows them: as
// a fact card's values and note show it, outside the editor. A link is
// colored and underlined; a formula in the line shows its TeX as code.
func InlineSpans(md string, size float32, weight int, ink style.Color, pal *theme.Palette) []ui.Span {
	d := doc.FromMarkdown(md)
	code := theme.CodeFamily(d.Plain())
	out := make([]ui.Span, 0, len(d))
	for _, r := range d {
		a := r.Attrs
		w, font, fs, fg := weight, "", size, ink
		var bg style.Color
		var radius float32
		under := a.Under
		if a.Bold {
			w = max(weight, 700)
		}
		if a.Code || a.Math {
			font, fs, bg, radius = code, size*0.9, pal.Ground, 3
		}
		if a.Href != "" {
			fg, under = pal.AccentText, true
		}
		if a.Color != "" {
			fg = textColor(a.Color, pal)
		}
		if a.Background != "" {
			bg = hexColor(a.Background)
		}
		attrs := []style.Attr{style.FontSize(fs), style.FontWeight(style.Weight(w)), style.TextColor(fg),
			style.Italic(a.Italic), style.Underline(under), style.Strikethrough(a.Strike)}
		if font != "" {
			attrs = append(attrs, style.Font(font))
		}
		if bg.IsSet() {
			attrs = append(attrs, style.Background(bg))
		}
		if radius > 0 {
			attrs = append(attrs, style.Radius(radius))
		}
		out = append(out, ui.Span{Text: r.Text, Style: style.Of(attrs...)})
	}
	return out
}

package app

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func tools(c *ui.Context, fn func()) {
	ui.Toolbar(c, fn).Padding(0).Gap(2).Shrink(0)
}

func iconButton(c *ui.Context, key, icon, label string) ui.Element {
	b := ui.Button(c.Key(key), "").Label(label).Tooltip(label).Padding(6)
	b.Children(func() { ui.Icon(c, theme.Icon(icon)).FontSize(16) })
	return b
}

func withIcon(c *ui.Context, b ui.Element, icon, label string) ui.Element {
	b.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if icon != "" {
				ui.Icon(c, theme.Icon(icon)).FontSize(14)
			}
			if label != "" {
				ui.Text(c, label).SingleLine()
			}
		})
	})
	return b.Label(label)
}

func button(c *ui.Context, key, icon, label string) ui.Element {
	return withIcon(c, ui.Button(c.Key(key), ""), icon, label)
}

func primary(c *ui.Context, key, icon, label string) ui.Element {
	return withIcon(c, ui.PrimaryButton(c.Key(key), ""), icon, label)
}

func danger(c *ui.Context, key, label string) ui.Element {
	pal := theme.Of(c)
	return ui.Button(c.Key(key), label).TextColor(pal.DangerText)
}

func field(c *ui.Context, key string, value *string, placeholder string) ui.Element {
	return fieldBox(c, key, value, placeholder, false)
}

func growField(c *ui.Context, key string, value *string, placeholder string) ui.Element {
	return fieldBox(c, key, value, placeholder, true)
}

func fieldBox(c *ui.Context, key string, value *string, placeholder string, grow bool) ui.Element {
	in := ui.TextInput(c.Key(key), value).Placeholder(placeholder)
	if grow {
		in.Grow(1)
	}
	return in
}

func password(c *ui.Context, key string, value *string, placeholder string) ui.Element {
	return passwordBox(c, key, value, placeholder, false)
}

func growPassword(c *ui.Context, key string, value *string, placeholder string) ui.Element {
	return passwordBox(c, key, value, placeholder, true)
}

func passwordBox(c *ui.Context, key string, value *string, placeholder string, grow bool) ui.Element {
	return fieldBox(c, key, value, placeholder, grow).Password()
}

func label(c *ui.Context, text string) {
	pal := theme.Of(c)
	ui.Text(c, text).FontSize(12).FontWeight(600).TextColor(pal.TextMuted)
}

const (
	shimmerBand  = 0.3
	shimmerCycle = 2 * time.Second
)

func shimmer(c *ui.Context, text string, size float32) {
	pal := theme.Of(c)
	t := ui.Text(c, text).FontSize(size).TextColor(pal.TextMuted)
	if c.Preferences().ReduceMotion {
		return
	}
	runes := []rune(text)
	spans := make([]ui.Span, len(runes))
	t.TextColor(pal.TextMuted.Alpha(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		at := shimmerAt(p.Now())
		for i, ch := range runes {
			x := (float32(i) + 0.5) / float32(len(runes))
			spans[i] = ui.Span{Text: string(ch), Size: size, Color: pal.TextMuted.Mix(pal.Text, shimmerGlow(x, at))}
		}
		p.RichText(r.X, r.Y, r.W, spans...)
		p.AnimationFrameRate(30)
	})
}

func shimmerAt(now time.Time) float32 {
	cycle := shimmerCycle.Milliseconds()
	t := float32(now.UnixMilli()%cycle) / float32(cycle)
	return -shimmerBand + (1+2*shimmerBand)*t
}

func shimmerGlow(x, at float32) float32 {
	d := math.Abs(float64(x-at)) / shimmerBand
	if d >= 1 {
		return 0
	}
	return float32(0.5 + 0.5*math.Cos(math.Pi*d))
}

func notice(c *ui.Context, kind, icon, text string, children func()) {
	closableNotice(c, kind, icon, text, children, nil)
}

func closableNotice(c *ui.Context, kind, icon, text string, children, close func()) {
	pal := theme.Of(c)
	bg, border, fg := pal.AccentSoft, pal.AccentSoftBorder, pal.AccentText
	switch kind {
	case "warn":
		bg, border, fg = pal.WarnBg, pal.WarnBorder, pal.WarnText
	case "ok":
		bg, border, fg = pal.OkBg, pal.OkBorder, pal.OkText
	case "danger":
		bg, border, fg = pal.DangerBg, pal.DangerBorder, pal.DangerText
	}
	ui.Row(c).Padding(10, 12).Gap(10).Radius(8).Background(bg).Border(1, border).AlignItems(ui.Start).Children(func() {
		if icon != "" {
			ui.Icon(c, theme.Icon(icon)).FontSize(15).TextColor(fg).Margin(1, 0, 0, 0)
		}
		ui.Column(c).Grow(1).Gap(8).Children(func() {
			ui.Text(c, text).FontSize(13).TextColor(fg)
			if children != nil {
				children()
			}
		})
		if close != nil {
			x := ui.ButtonBase(c.Key("close")).Size(20, 20).Center().Radius(5).Shrink(0).Label(locales.PageDismiss()).Tooltip(locales.PageDismiss())
			if x.Hovered() {
				x.Background(fg.Alpha(0.1))
			}
			x.Children(func() { ui.Icon(c, theme.Icon("x")).FontSize(13).TextColor(fg) })
			if x.Clicked() {
				close()
			}
		}
	})
}

func card(c *ui.Context, key string, fn func()) ui.Element {
	pal := theme.Of(c)
	return ui.Column(c.Key(key)).Radius(10).Border(1, pal.Divider).Background(pal.Surface).Children(fn)
}

func tipped(c *ui.Context, key, tip string, control func()) {
	if tip == "" {
		control()
		return
	}
	ui.Row(c.Key(key)).Tooltip(tip).Children(control)
}

func settingRow(c *ui.Context, key, title, desc string, first bool, control func()) {
	pal := theme.Of(c)
	row := ui.Row(c.Key(key)).Padding(12, 16).Gap(16).AlignItems(ui.Center).FillWidth()
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Divider)
	}
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(14).FontWeight(500).TextColor(pal.Text)
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(pal.TextMuted)
			}
		})
		if control != nil {
			control()
		}
	})
}

func avatar(c *ui.Context, name string, size float32, agent bool) {
	if agent {
		pal := theme.Of(c)
		ui.Box(c).Size(size, size).Radius(999).Background(pal.Accent).Center().Children(func() {
			ui.Icon(c, theme.Icon("sparkles")).FontSize(size * 0.55).TextColor(pal.OnAccent)
		})
		return
	}
	saved := c.Theme()
	t := *saved
	t.FontSize = size / 2.25
	c.SetTheme(&t)
	ui.Avatar(c, name, nil)
	c.SetTheme(saved)
}

func dialog(c *ui.Context, open *bool, width float32, fn func()) ui.Element {
	pal := theme.Of(c)
	return ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(10, 12, 16, 0.32))
		w, _ := c.Size()
		panel.Width(min(width, max(w-32, 240))).MaxHeightPercent(86).Radius(12).Background(pal.Surface).Border(1, pal.Border).
			Shadow(0, 24, 60, 0, pal.Shadow).Clip()
		fn()
	})
}

func opaqueSidebar(c *ui.Context, pal *theme.Palette) bool {
	return !c.Vibrancy() || pal.Opaque
}

var endMenu = ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}

func dialogHeader(c *ui.Context, title, subtitle string, open *bool) {
	pal := theme.Of(c)
	ui.Row(c).Padding(16, 16, 12, 20).Gap(12).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(16).FontWeight(650).TextColor(pal.Text)
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(13).TextColor(pal.TextMuted)
			}
		})
		tools(c, func() {
			if iconButton(c, "close", "x", locales.CommonClose()).Clicked() {
				*open = false
			}
		})
	})
}

func selectBox(c *ui.Context, key string, value *string, options []string, display func(string) string, width float32) ui.Element {
	if display == nil {
		display = func(s string) string { return s }
	}
	names := make([]string, len(options))
	for i, o := range options {
		names[i] = display(o)
	}
	was := display(*value)
	name := was
	sel := ui.Select(c.Key(key), &name, names).Width(width)
	if name != was {
		if i := slices.Index(names, name); i >= 0 {
			*value = options[i]
		}
	}
	return sel
}

// confirmDestructive asks, while *open is true, whether to go on with
// action, which deletes what can't be brought back, and reports whether
// it was clicked: action shows in red, and Enter cancels.
func confirmDestructive(c *ui.Context, open *bool, title, message, action string) bool {
	return ui.AlertDialogWith(c, open, title, message,
		ui.AlertButton{Label: locales.CommonCancel()}, ui.AlertButton{Label: action, Destructive: true}) == 1
}

// cutTip gives e, which shows text, text as its tooltip once a frame cut
// it short with an ellipsis: whole, it says it already.
func cutTip(e ui.Element, text string) ui.Element {
	if e.Truncated() {
		e.Tooltip(text)
	}
	return e
}

func accentBadge(c *ui.Context, text string) ui.Element {
	pal := theme.Of(c)
	return ui.Badge(c, text).Background(pal.AccentSoft).TextColor(pal.AccentText)
}

func tagColor(name string) ui.Color { return ui.Hex(doc.TagColor(name)) }

func tagLook(c *ui.Context, e ui.Element, name string) ui.Element {
	pal := theme.Of(c)
	col := tagColor(name)
	e.Padding(1, 7).Radius(999).Background(col.Alpha(0.16)).AlignItems(ui.Center).Shrink(0).Label(name)
	e.Children(func() {
		ui.Text(c, name).FontSize(12).FontWeight(550).TextColor(col.Mix(pal.Text, 0.35)).SingleLine()
	})
	return e
}

func tagChip(c *ui.Context, name string) ui.Element {
	return tagLook(c, ui.Row(c.Key("tag:"+name)), name)
}

func tagChipOnAccent(c *ui.Context, name string) ui.Element {
	pal := theme.Of(c)
	e := ui.Row(c.Key("tag:"+name)).Padding(1, 7).Radius(999).Background(pal.OnAccent.Alpha(0.2)).AlignItems(ui.Center).Shrink(0).Label(name)
	e.Children(func() {
		ui.Text(c, name).FontSize(12).FontWeight(550).TextColor(pal.OnAccent).SingleLine()
	})
	return e
}

func tagButton(c *ui.Context, name string) ui.Element {
	b := cutTip(tagLook(c, ui.ButtonBase(c.Key("tag:"+name)), name), name)
	if b.Hovered() {
		b.Background(tagColor(name).Alpha(0.26))
	}
	return b
}

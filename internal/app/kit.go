package app

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
	"leaflet/locales"
)

var (
	appCtxMu sync.RWMutex
	appByCtx = map[*ui.Context]*App{}
)

func registerApp(c *ui.Context, a *App) {
	if c == nil || a == nil {
		return
	}
	appCtxMu.Lock()
	appByCtx[c] = a
	appCtxMu.Unlock()
}

func unregisterApp(c *ui.Context, a *App) {
	if c == nil {
		return
	}
	appCtxMu.Lock()
	if appByCtx[c] == a {
		delete(appByCtx, c)
	}
	appCtxMu.Unlock()
}

func currentApp() *App {
	c := ui.Current()
	appCtxMu.RLock()
	a := appByCtx[c]
	appCtxMu.RUnlock()
	return a
}

// bindPtr creates a signal synced two-way with *ptr: external mutations
// followed through a.track() update the signal without triggering onEdit,
// and user/widget edits to the signal update *ptr, call onEdit, and call
// a.touch().
func bindPtr[T comparable](a *App, ptr *T, onEdit ...func(T)) *ui.Signal[T] {
	sig := ui.NewSignal(*ptr)
	if a != nil {
		ui.Watch(func() T {
			a.track()
			return *ptr
		}, func(v, _ T) {
			if sig.Peek() != v {
				sig.Set(v)
			}
		})
	}
	ui.Watch(sig.Get, func(v, _ T) {
		if *ptr != v {
			*ptr = v
			for _, fn := range onEdit {
				if fn != nil {
					fn(v)
				}
			}
			if a != nil {
				a.touch()
			}
		}
	})
	return sig
}

// every runs fn every d while the enclosing component, Show branch or For
// row remains mounted.
func every(c *ui.Context, d time.Duration, fn func()) {
	var stop func()
	var tick func()
	tick = func() {
		fn()
		stop = c.After(d, tick)
	}
	stop = c.After(d, tick)
	ui.OnCleanup(func() {
		if stop != nil {
			stop()
		}
	})
}

func tools(fn func()) {
	ui.Toolbar(fn).Style(style.Padding(0), style.Gap(2), style.NoShrink(true))
}

func iconButton[V ui.StringValue](key, icon string, label V) ui.Element {
	b := ui.Button("").Key(key).Label(label).Tooltip(label).Style(style.Padding(6))
	b.Children(func() { ui.Icon(theme.Icon(icon)).Style(style.FontSize(16)) })
	return b
}

func iconButtonDynamic(key string, icon func() string, label func() string) ui.Element {
	b := ui.Button("").Key(key).Label(label).Tooltip(label).Style(style.Padding(6))
	b.Children(func() {
		ui.Icon(func() *ui.SVG { return theme.Icon(icon()) }).Style(style.FontSize(16))
	})
	return b
}

func withIcon[V ui.StringValue](b ui.Element, icon string, label V) ui.Element {
	b.Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			if icon != "" {
				ui.Icon(theme.Icon(icon)).Style(style.FontSize(14))
			}
			if s, ok := any(label).(string); !ok || s != "" {
				ui.Text(label).Style(style.SingleLine(true))
			}
		})
	})
	return b.Label(label)
}

func button[V ui.StringValue](key, icon string, label V) ui.Element {
	return withIcon(ui.Button("").Key(key), icon, label)
}

func primary[V ui.StringValue](key, icon string, label V) ui.Element {
	return withIcon(ui.PrimaryButton("").Key(key), icon, label)
}

func danger[V ui.StringValue](key string, label V) ui.Element {
	return ui.Button(label).Key(key).Style(style.TextColor(theme.C.DangerText))
}

func field(key string, value *string, placeholder string, onEdit ...func(string)) *ui.TextInputElement {
	return fieldBox(key, value, placeholder, false, onEdit...)
}

func growField(key string, value *string, placeholder string, onEdit ...func(string)) *ui.TextInputElement {
	return fieldBox(key, value, placeholder, true, onEdit...)
}

func fieldBox(key string, value *string, placeholder string, grow bool, onEdit ...func(string)) *ui.TextInputElement {
	sig := bindPtr(currentApp(), value, onEdit...)
	in := ui.TextInput(sig).Placeholder(placeholder)
	in.Key(key)
	if grow {
		in.Style(style.Grow(1))
	}
	return in
}

func password(key string, value *string, placeholder string, onEdit ...func(string)) *ui.TextInputElement {
	return passwordBox(key, value, placeholder, false, onEdit...)
}

func growPassword(key string, value *string, placeholder string, onEdit ...func(string)) *ui.TextInputElement {
	return passwordBox(key, value, placeholder, true, onEdit...)
}

func passwordBox(key string, value *string, placeholder string, grow bool, onEdit ...func(string)) *ui.TextInputElement {
	return fieldBox(key, value, placeholder, grow, onEdit...).Password(true)
}

func toggleSwitch(key, label string, value *bool, onEdit ...func(bool)) ui.Element {
	sig := bindPtr(currentApp(), value, onEdit...)
	return ui.Switch(sig, "").Key(key).Label(label)
}

func label[V ui.StringValue](text V) {
	ui.Text(text).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(theme.C.TextMuted))
}

const (
	shimmerBand  = 0.3
	shimmerCycle = 2 * time.Second
)

func shimmer(text string, size float32) {
	c := ui.Current()
	runes := []rune(text)
	spans := make([]ui.Span, len(runes))
	t := ui.Text(text).Style(
		style.FontSize(size),
		style.TextColor(func() style.Color {
			if c.Preferences().ReduceMotion {
				return theme.Of().TextMuted
			}
			return theme.Of().TextMuted.Alpha(0)
		}),
	)
	t.Draw(func(p *ui.Painter, r ui.Rect) {
		if ui.Untrack(func() bool { return c.Preferences().ReduceMotion }) || len(runes) == 0 {
			return
		}
		pal := theme.Peek()
		at := shimmerAt(p.Now())
		for i, ch := range runes {
			x := (float32(i) + 0.5) / float32(len(runes))
			spans[i] = ui.Span{Text: string(ch), Style: style.Of(style.FontSize(size), style.TextColor(pal.TextMuted.Mix(pal.Text, shimmerGlow(x, at))))}
		}
		p.RichText(r.X, r.Y, r.W, spans...)
		p.AnimationFrameRate(30)
		p.RepaintNext()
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

func noticeColors(kind string, pal *theme.Palette) (bg, border, fg style.Color) {
	bg, border, fg = pal.AccentSoft, pal.AccentSoftBorder, pal.AccentText
	switch kind {
	case "warn":
		bg, border, fg = pal.WarnBg, pal.WarnBorder, pal.WarnText
	case "ok":
		bg, border, fg = pal.OkBg, pal.OkBorder, pal.OkText
	case "danger":
		bg, border, fg = pal.DangerBg, pal.DangerBorder, pal.DangerText
	}
	return bg, border, fg
}

func notice[V ui.StringValue](kind, icon string, text V, children func()) {
	closableNotice(kind, icon, text, children, nil)
}

func closableNotice[V ui.StringValue](kind, icon string, text V, children, close func()) {
	fg := func() style.Color {
		_, _, c := noticeColors(kind, theme.Of())
		return c
	}
	ui.Row().Style(
		style.Padding(10, 12), style.Gap(10), style.Radius(8), style.BorderWidth(1), style.Align(style.Start),
		style.Dynamic(func() style.Attr {
			bg, border, _ := noticeColors(kind, theme.Of())
			return style.Of(style.Background(bg), style.BorderColor(border))
		}),
	).Children(func() {
		if icon != "" {
			ui.Icon(theme.Icon(icon)).Style(style.FontSize(15), style.TextColor(fg), style.Margin(1, 0, 0, 0))
		}
		ui.Column().Style(style.Grow(1), style.Gap(8)).Children(func() {
			ui.Text(text).Style(style.FontSize(13), style.TextColor(fg))
			if children != nil {
				children()
			}
		})
		if close != nil {
			x := ui.ButtonBase().Key("close").Style(
				style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center),
				style.Radius(5), style.NoShrink(true),
				style.Dynamic(func() style.Attr {
					c := fg()
					return style.Hover(style.Background(c.Alpha(0.1)))
				}),
			).Label(locales.PageDismiss()).Tooltip(locales.PageDismiss())
			x.Children(func() {
				ui.Icon(theme.Icon("x")).Style(style.FontSize(13), style.TextColor(fg))
			})
			x.OnClick(func() {
				close()
				if a := currentApp(); a != nil {
					a.touch()
				}
			})
		}
	})
}

func card(key string, fn func()) ui.Element {
	return ui.Column().Key(key).Style(
		style.Radius(10), style.BorderWidth(1),
		style.BorderColor(theme.C.Divider), style.Background(theme.C.Surface),
	).Children(fn)
}

func tipped[V ui.StringValue](key string, tip V, control func()) {
	if s, ok := any(tip).(string); ok && s == "" {
		control()
		return
	}
	ui.Row().Key(key).Tooltip(tip).Children(control)
}

func settingRow[T, D ui.StringValue](key string, title T, desc D, first bool, control func()) {
	row := ui.Row().Key(key).Style(style.Padding(12, 16), style.Gap(16), style.Align(style.Center), style.Width(style.Fill))
	if !first {
		row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(theme.C.Divider))
	}
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			ui.Text(title).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(theme.C.Text))
			if s, ok := any(desc).(string); !ok || s != "" {
				ui.Text(desc).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
			}
		})
		if control != nil {
			control()
		}
	})
}

func avatar(name string, size float32, agent bool) {
	if agent {
		ui.Box().Style(style.Width(size), style.Height(size), style.Radius(999), style.Background(theme.C.Accent), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(theme.Icon("sparkles")).Style(style.FontSize(size*0.55), style.TextColor(theme.C.OnAccent))
		})
		return
	}
	c := ui.Current()
	ui.Themed(func() *ui.Theme {
		t := *c.Theme()
		t.FontSize = size / 2.25
		return &t
	}).Style(style.Background(style.Transparent)).Children(func() {
		ui.Avatar(name, nil)
	})
}

func dialog(open *bool, width float32, fn func(), extra ...style.Attr) {
	dialogOnClose(open, func() float32 { return width }, nil, fn, extra...)
}

func dialogOnClose(open *bool, width func() float32, onClose func(), fn func(), extra ...style.Attr) {
	a := currentApp()
	openSig := bindPtr(a, open, func(on bool) {
		if !on && onClose != nil {
			onClose()
		}
	})
	c := ui.Current()
	ui.DialogBase(openSig, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(10, 12, 16, 0.32)))
		panel.Style(
			style.Dynamic(func() style.Attr {
				pal := theme.Of()
				w := c.Size().Get().Width
				return style.Of(
					style.Width(min(width(), max(w-32, 240))),
					style.MaxHeight(style.Percent(86)),
					style.Radius(12),
					style.Background(pal.Surface),
					style.BorderWidth(1),
					style.BorderColor(pal.Border),
					style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Color: pal.Shadow}),
					style.Overflow(style.Clip),
				)
			}),
			style.Of(extra...),
		)
		fn()
	})
}

func opaqueSidebar() bool {
	c := ui.Current()
	return !c.Vibrancy().Get() || theme.Of().Opaque
}

var endMenu = ui.PopoverMenuButtonOptions{Placement: ui.Placement{Align: style.End}}

func dialogHeader[T, S ui.StringValue](title T, subtitle S, open *bool) {
	ui.Row().Style(style.Padding(16, 16, 12, 20), style.Gap(12), style.Align(style.Start)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
			ui.Text(title).Style(style.FontSize(16), style.FontWeight(650), style.TextColor(theme.C.Text))
			if s, ok := any(subtitle).(string); !ok || s != "" {
				ui.Text(subtitle).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
			}
		})
		tools(func() {
			iconButton("close", "x", locales.CommonClose()).OnClick(func() {
				*open = false
				if a := currentApp(); a != nil {
					a.touch()
				}
			})
		})
	})
}

func selectBox(key string, value *string, options []string, display func(string) string, width float32, onEdit ...func(string)) ui.Element {
	return selectBoxFunc(key, value, func() []string { return options }, display, width, onEdit...)
}

func selectBoxFunc(key string, value *string, options func() []string, display func(string) string, width float32, onEdit ...func(string)) ui.Element {
	sig := bindPtr(currentApp(), value, onEdit...)
	var sel ui.Element
	if display == nil {
		sel = ui.Select(sig, options)
	} else {
		sel = ui.SelectNamed(sig, options, display)
	}
	return sel.Key(key).Style(style.Width(width))
}

// confirmDestructive asks, while *open is true, whether to go on with
// action, which deletes what can't be brought back, running onConfirm if
// clicked: action shows in red, and Enter cancels.
func confirmDestructive[T, M ui.StringValue](open *bool, title T, message M, action string, onConfirm func()) {
	a := currentApp()
	openSig := bindPtr(a, open)
	ui.AlertDialog(openSig, title, message,
		ui.AlertButton{Label: locales.CommonCancel()},
		ui.AlertButton{Label: action, Destructive: true, OnClick: func() {
			*open = false
			if onConfirm != nil {
				onConfirm()
			}
			if a != nil {
				a.touch()
			}
		}},
	)
}

// confirmAlert shows a destructive AlertDialog driven by a computed isOpen
// predicate, calling onConfirm when confirmed or onCancel when dismissed.
func confirmAlert[T, M ui.StringValue](isOpen func() bool, title T, message M, action string, onConfirm, onCancel func()) {
	a := currentApp()
	openSig := ui.NewSignal(false)
	confirmed := false
	ui.Watch(func() bool {
		if a != nil {
			a.track()
		}
		return isOpen()
	}, func(v, _ bool) {
		if openSig.Peek() != v {
			confirmed = false
			openSig.Set(v)
		}
	})
	ui.Watch(openSig.Get, func(v, prev bool) {
		if prev && !v && !confirmed {
			if onCancel != nil {
				onCancel()
			}
			if a != nil {
				a.touch()
			}
		}
	})
	ui.AlertDialog(openSig, title, message,
		ui.AlertButton{Label: locales.CommonCancel()},
		ui.AlertButton{Label: action, Destructive: true, OnClick: func() {
			confirmed = true
			if onConfirm != nil {
				onConfirm()
			}
			if a != nil {
				a.touch()
			}
		}},
	)
}

// cutTip gives e, which shows text, text as its tooltip once a frame cut
// it short with an ellipsis: whole, it says it already.
func cutTip(e ui.Element, text string) ui.Element {
	e.Style(style.Shrink(1), style.MinWidth(0))
	trunc := e.Truncated()
	return e.Tooltip(func() string {
		if trunc.Get() {
			return text
		}
		return ""
	})
}

func cutTipFunc(e ui.Element, text func() string) ui.Element {
	e.Style(style.Shrink(1), style.MinWidth(0))
	trunc := e.Truncated()
	return e.Tooltip(func() string {
		if trunc.Get() {
			return text()
		}
		return ""
	})
}

func accentBadge[V ui.StringValue](text V) ui.Element {
	return ui.Badge(text).Style(style.Background(theme.C.AccentSoft), style.TextColor(theme.C.AccentText))
}

func tagColor(name string) style.Color { return style.Hex(doc.TagColor(name)) }

func tagLook(e ui.Element, name string) ui.Element {
	col := tagColor(name)
	e.Style(style.Padding(1, 7), style.Radius(999), style.Background(col.Alpha(0.16)), style.Align(style.Center), style.NoShrink(true)).Label(name)
	e.Children(func() {
		ui.Text(name).Style(style.FontSize(12), style.FontWeight(550), style.TextColor(func() style.Color {
			return col.Mix(theme.Of().Text, 0.35)
		}), style.SingleLine(true))
	})
	return e
}

func tagChip(name string) ui.Element {
	return tagLook(ui.Row().Key("tag:"+name), name)
}

func tagChipOnAccent(name string) ui.Element {
	e := ui.Row().Key("tag:"+name).Style(
		style.Padding(1, 7), style.Radius(999),
		style.Background(func() style.Color { return theme.Of().OnAccent.Alpha(0.2) }),
		style.Align(style.Center), style.NoShrink(true),
	).Label(name)
	e.Children(func() {
		ui.Text(name).Style(style.FontSize(12), style.FontWeight(550), style.TextColor(theme.C.OnAccent), style.SingleLine(true))
	})
	return e
}

func tagButton(name string) ui.Element {
	b := cutTip(tagLook(ui.ButtonBase().Key("tag:"+name), name), name)
	b.Style(style.Hover(style.Background(tagColor(name).Alpha(0.26))))
	return b
}

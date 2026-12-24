package app

import (
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func timeColumn(times []string, size float32) float32 {
	widest := ""
	for _, t := range times {
		if len(t) > len(widest) {
			widest = t
		}
	}
	widest = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '0'
		}
		return r
	}, widest)
	lay := ui.ShapeRichText([]ui.Span{{Text: widest, Style: s.Of(s.FontSize(size), s.FontFeatures("tnum"))}}, s.Of(), 0)
	return float32(math.Ceil(float64(lay.Width)))
}

const timeGap = 10

func timedRow(key any, label string, col, size float32, body func() (took bool), play func()) ui.Element {
	row := ui.Row().Key(key).Style(s.Gap(timeGap), s.Align(s.Baseline))
	row.Children(func() {
		ts := ui.ButtonBase().Key("ts").Style(s.Width(col), s.Justify(s.Start))
		ts.Children(func() {
			ui.Text(label).Style(s.FontSize(size), s.TextColor(theme.C.Accent), s.FontFeatures("tnum"))
		})
		ts.OnClick(func() {
			if play != nil {
				play()
			}
		})
		line := ui.Column().Key("line").Style(
			s.Grow(1), s.Padding(0, 6), s.Margin(0, -6), s.Radius(6),
			s.Dynamic(func() s.Attr {
				return s.Hover(s.Background(theme.Of().Hover))
			}),
		)
		line.Children(func() { _ = body() })
		if play != nil {
			line.OnClick(func() {
				play()
			})
		}
	})
	return row
}

func timedText(parts []doc.NotePart, size float32, color s.Color, play func(at int)) (took bool) {
	text := ""
	for _, p := range parts {
		text += p.Text
	}
	ui.RichText(func() {
		for i, p := range parts {
			if p.At < 0 {
				ui.Text(p.Text).Key(i)
				continue
			}
			at := p.At
			t := ui.Text(p.Text).Key(i).Style(
				s.TextColor(theme.C.Accent),
				s.FontFeatures("tnum"),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Underline(true)),
			)
			t.OnClick(func() {
				if play != nil {
					play(at)
				}
			})
		}
	}).Style(s.FontSize(size), s.Font(func() string { return theme.PageFamily(text) }), s.TextColor(color))
	return false
}

const (
	rollHeight = 168
	rollRows   = 10
	rollNear   = 3
	rollGlide  = 350 * time.Millisecond
	rollBefore = 1
	rollAfter  = 3
	rollFade   = 0.1
)

type roll struct {
	top, next       int
	topRow, nextRow ui.Element
}

func rollTop(current, count int) int {
	return max(min(current-rollBefore, count-rollAfter), 0)
}

func (a *App) rollingLines(block string, current, count int, line func(i int) ui.Element) {
	c := ui.Current()
	if a.rolls == nil || len(a.rolls) > 64 {
		a.rolls = map[string]*roll{}
	}
	r := a.rolls[block]
	if r == nil {
		r = &roll{}
		a.rolls[block] = r
	}
	if want := rollTop(current, count); want != r.next {
		r.top, r.next = r.next, want
		if want < r.top || want-r.top > rollNear {
			r.top = want
		}
	}
	black, first := s.RGB(0, 0, 0), s.RGB(0, 0, 0)
	if r.top > 0 || r.next > 0 {
		first = s.Transparent
	}
	fade := []ui.GradientStop{{Color: first, At: 0}, {Color: black, At: rollFade}, {Color: black, At: 1 - rollFade}, {Color: s.Transparent, At: 1}}
	anim := ui.NewAnimated(0, ui.Animation{Duration: rollGlide, Ease: ui.EaseOut})
	start, end := r.top, min(max(r.top, r.next)+rollRows, count)
	if r.top != r.next {
		measured := false
		var settleCancel func()
		ui.OnCleanup(func() {
			if settleCancel != nil {
				settleCancel()
			}
		})
		ui.AfterFrame(func() {
			if measured {
				return
			}
			measured = true
			from, to := r.topRow.Bounds(), r.nextRow.Bounds()
			if to.H > 0 && to.Y > from.Y {
				anim.Set(-(to.Y - from.Y))
				target := r.next
				settleCancel = c.After(rollGlide, func() {
					if r.next == target {
						r.top = target
					}
				})
			} else {
				r.top = r.next
			}
		})
	}
	ui.Column().Key("roll").Style(
		s.Height(rollHeight+2*lineLift),
		s.Padding(lineLift, lineInset),
		s.Margin(-lineLift, -lineInset),
		s.Overflow(s.Clip),
	).Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: fade}}).Children(func() {
		lines := ui.Column().Key("roll-lines").Style(s.Gap(8), ui.LivePose(ui.AnimatedPose{Y: anim}))
		lines.Children(func() {
			for i := start; i < end; i++ {
				row := line(i)
				if i == r.top {
					row.Ref(&r.topRow)
				}
				if i == r.next {
					row.Ref(&r.nextRow)
				}
			}
		})
	})
}

func foldButton(total int, open bool, col float32) ui.Element {
	label, turn := locales.RecShowAll(total), float32(0)
	if open {
		label, turn = locales.RecShowLess(), 180
	}
	fold := ui.ButtonBase().Key("fold").Style(
		s.Margin(0, 0, 0, col+timeGap-6),
		s.Padding(2, 6),
		s.Radius(6),
		s.AlignSelf(s.Start),
		s.Dynamic(func() s.Attr {
			return s.Hover(s.Background(theme.Of().Hover))
		}),
	)
	fold.Children(func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(theme.C.Accent))
			ui.Icon(theme.Icon("chevron-down")).Style(s.FontSize(13), s.TextColor(theme.C.Accent), s.Rotate(turn))
		})
	})
	return fold
}

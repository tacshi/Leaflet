package editor

import (
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func (e *Editor) SetDue(id string, t time.Time, timed bool) {
	n := e.node(id)
	if n == nil || n.Type != "todo_list" || e.ReadOnly {
		return
	}
	e.pushUndo(false)
	n.SetDue(t, timed)
	e.invalidate(id)
	e.changed()
}

func DueLabel(due time.Time, timed bool, now time.Time) string {
	return doc.DueLabel(locales.In(i18n.Locale()), due, timed, now)
}

func Overdue(due time.Time, timed bool, now time.Time) bool { return doc.Overdue(due, timed, now) }

func DueToday(due, now time.Time) bool { return doc.DueToday(due, now) }

var clock = time.Now

const dueHour = 9

type dueDraft struct {
	at     *ui.Signal[time.Time]
	timed  *ui.Signal[bool]
	edited bool
}

func (e *Editor) dueChip(id string, pos func() (left, top float32), active func() bool) {
	els := e.els[id]
	track := func() {
		e.revSig.Get()
		if els != nil {
			els.rev.Get()
		}
	}
	open := ui.NewSignal(false)
	d := &dueDraft{
		at:    ui.NewSignal(time.Time{}),
		timed: ui.NewSignal(false),
	}
	wasOpen := false
	ui.Watch(func() bool { return open.Get() }, func(isOpen, _ bool) {
		if wasOpen && !isOpen {
			if e.dueOpenSig.Peek() == id {
				e.dueOpenSig.Set("")
				e.dueOpen = ""
			}
			if d.edited {
				d.edited = false
				e.SetDue(id, d.at.Peek(), d.timed.Peek())
			}
		}
		wasOpen = isOpen
	})
	ui.OnCleanup(func() {
		delete(e.chips, id)
		if e.dues[id] == d {
			delete(e.dues, id)
		}
	})
	if e.dues == nil {
		e.dues = map[string]*dueDraft{}
	}
	e.dues[id] = d

	shown := func() bool {
		track()
		n := e.viewNode(id)
		if n == nil {
			return false
		}
		_, _, has := n.Due()
		return has || (!e.ReadOnly && (active() || open.Get()))
	}

	ui.Show(shown, func() {
		dueInfo := func() (label string, fg, bg s.Color, has bool) {
			track()
			pal := theme.Of()
			n := e.viewNode(id)
			if n == nil {
				return locales.EditorAddDate(), pal.TextMuted, pal.Ground, false
			}
			due, timed, ok := n.Due()
			if !ok {
				return locales.EditorAddDate(), pal.TextMuted, pal.Ground, false
			}
			now := clock()
			label, fg, bg = DueLabel(due, timed, now), pal.TextMuted, pal.Ground
			switch {
			case Overdue(due, timed, now):
				fg, bg = pal.DangerText, pal.DangerBg
			case DueToday(due, now):
				fg, bg = pal.AccentText, pal.AccentSoft
			}
			return label, fg, bg, true
		}
		chip := ui.ButtonBase().Key("due:"+id).Style(
			s.Position(s.Absolute),
			s.Left(func() s.Length { l, _ := pos(); return s.Px(l) }),
			s.Top(func() s.Length { _, t := pos(); return s.Px(t) }),
			s.Height(20), s.Padding(0, 7), s.Gap(4), s.Radius(6),
			s.Background(func() s.Color { _, _, bg, _ := dueInfo(); return bg }),
			s.TextColor(func() s.Color { _, fg, _, _ := dueInfo(); return fg }),
			s.Align(s.Center), s.Cursor(s.CursorPointer),
		).Label(func() string {
			label, _, _, _ := dueInfo()
			return locales.EditorDueDateLabel(label)
		})
		chip.Draw(func(_ *ui.Painter, r ui.Rect) { e.chips[id] = r })
		chip.Children(func() {
			ui.Icon(theme.Icon("calendar")).Style(s.FontSize(11))
			ui.Text(func() string {
				label, _, _, _ := dueInfo()
				return label
			}).Style(s.FontSize(12), s.FontWeight(550))
		})
		chip.OnClick(func() {
			if e.ReadOnly {
				return
			}
			if open.Peek() {
				open.Set(false)
				return
			}
			n := e.node(id)
			if n == nil {
				return
			}
			due, timed, has := n.Due()
			at := due
			if !has {
				now := clock()
				at = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
			}
			d.at.Set(at)
			d.timed.Set(timed)
			d.edited = false
			e.dueOpen = id
			e.dueOpenSig.Set(id)
			open.Set(true)
		})
		ui.Popover(chip, open, func(_ ui.Element) {
			ui.Calendar(d.at).Browse().OnChoose(func(time.Time) {
				d.edited = true
			}).Key("due-calendar")
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return !d.timed.Get() }, func() {
					ui.Button(locales.EditorAddTime()).Key("add-time").Style(s.Grow(1)).OnClick(func() {
						y, m, day := d.at.Peek().Date()
						d.at.Set(time.Date(y, m, day, dueHour, 0, 0, 0, time.Local))
						d.timed.Set(true)
						d.edited = true
					})
				}, func() {
					ui.TimeInput(d.at).Key("due-time").Label(locales.EditorDueTime()).Style(s.Grow(1)).OnChange(func() {
						d.edited = true
					})
					x := ui.Button("").Key("remove-time").Label(locales.EditorRemoveTime()).Tooltip(locales.EditorRemoveTime())
					x.Children(func() { ui.Icon(theme.Icon("x")).Style(s.FontSize(13)) })
					x.OnClick(func() {
						d.timed.Set(false)
						d.edited = true
					})
				})
			})
			ui.Show(func() bool {
				_, _, _, has := dueInfo()
				return has
			}, func() {
				ui.Button(locales.EditorRemoveDate()).Key("remove-date").Style(s.Width(s.Fill)).OnClick(func() {
					d.edited = false
					e.SetDue(id, time.Time{}, false)
					open.Set(false)
					e.Focus()
				})
			})
		})
	})
}

func (e *Editor) onChip(wx, wy float32) bool {
	for _, r := range e.chips {
		if wx >= r.X && wx < r.X+r.W && wy >= r.Y && wy < r.Y+r.H {
			return true
		}
	}
	return false
}

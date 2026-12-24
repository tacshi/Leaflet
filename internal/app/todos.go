package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/core"
	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

type todoDay = doc.TodoDay[store.PageTodo]

// todoDays lists the to-dos of every page a day at a time.
func todoDays(todos []store.PageTodo, now time.Time) []todoDay {
	return doc.TodoDays(todos, func(t store.PageTodo) doc.Todo { return t.Todo }, now)
}

// todoDayCache is the to-dos a day at a time as last made, and the date they were made on, as
// 2026-11-20: empty until they are made, and again once the to-dos change.
type todoDayCache struct {
	on   string
	days []todoDay
}

// todoDayTitle names a day of to-dos, as Today, Tomorrow or Nov 20.
func todoDayTitle(d todoDay, now time.Time) string {
	if d.Day.IsZero() {
		return locales.TodosSectionNoDate()
	}
	return editor.DueLabel(d.Day, false, now)
}

func (a *App) todoList() []store.PageTodo {
	if a.todosStale || a.todos == nil {
		reread(&a.todos, a.st.Todos)
		if a.todos == nil {
			a.todos = []store.PageTodo{}
		}
		a.todosStale = false
		a.dayCache = todoDayCache{}
	}
	return a.todos
}

// todoDayList is the to-dos of every page a day at a time, made again only once the to-dos
// change or the day turns, so the To-dos tab, a day's view and the window's title share them.
func (a *App) todoDayList(now time.Time) []todoDay {
	todos := a.todoList()
	if on := now.Format(time.DateOnly); a.dayCache.on != on {
		a.dayCache = todoDayCache{on: on, days: todoDays(todos, now)}
	}
	return a.dayCache.days
}

// todoDay is the day key names, with the to-dos left on it, if any.
func (a *App) todoDay(key string, now time.Time) todoDay {
	return doc.TodoDayAt(a.todoDayList(now), key, now)
}

// openDay shows the to-dos due on the day key names, from every page.
func (a *App) openDay(key string) {
	a.closePreview()
	if a.route.Kind == "day" && a.route.ID == key {
		a.closeSettings()
		return
	}
	a.navigate(Route{Kind: "day", ID: key})
}

// todosList is the To-dos tab: the days with to-dos left on them, with how many, a click on one
// showing its to-dos.
func (a *App) todosList() {
	a.mountUI()
	syncSel := func() {
		want := ""
		if a.route.Kind == "day" {
			want = a.route.ID
		}
		if a.todoSel.Peek() != want {
			a.todoSel.Set(want)
		}
	}
	ui.Watch(func() Route {
		a.track()
		return a.route
	}, func(_, _ Route) {
		syncSel()
	})

	ui.Show(func() bool {
		a.track()
		return len(a.todoDayList(time.Now())) == 0
	}, func() {
		ui.Column().Style(s.Grow(1), s.Padding(2, 18), s.Gap(4)).Children(func() {
			ui.Text(locales.TodosEmptyTitle()).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(theme.C.Text))
			ui.Text(locales.TodosEmptyBody()).Style(s.FontSize(13), s.TextColor(theme.C.TextMuted), s.Pretty(true))
		})
	}, func() {
		daysFn := func() []todoDay {
			a.track()
			return a.todoDayList(time.Now())
		}
		list := ui.List(daysFn, func(d todoDay) string { return d.Key() }, func(d todoDay, r ui.ListRow) {
			a.todoDayItem(d, r)
		}).Select(a.todoSel).KeepAccent(). // as the Pages tab's tree
							RowLabel(func(d todoDay) string { return todoDayTitle(d, time.Now()) }).
							Style(s.Grow(1), s.Padding(0, 8, 12))

		a.todoIn.observe(list.Element, syncSel)
		list.OnChange(func() {
			if key := a.todoSel.Peek(); key != "" {
				a.openDay(key)
			}
		})
		list.OnActivate(func(d todoDay) {
			a.openDay(d.Key())
		})
	})
}

// todoDayItem is a day in the To-dos tab, with how many to-dos are left on it, in red for a day
// gone by, unless it shows on the accent.
func (a *App) todoDayItem(d todoDay, r ui.ListRow) {
	title := todoDayTitle(d, time.Now())
	ui.Row().Key("day:"+d.Key()).Style(s.Grow(1), s.Height(26), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Icon(theme.Icon("calendar")).Style(s.FontSize(15))
		cutTip(ui.Text(title).Style(s.FontSize(13.5), s.Grow(1), s.SingleLine(true)), title)
		ui.Text(strconv.Itoa(len(d.Todos))).Style(
			s.FontSize(12), s.FontWeight(600), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				if r.Selected() {
					return s.Attr{}
				}
				if d.Section == doc.TodoOverdue {
					return s.TextColor(theme.Of().DangerText)
				}
				return s.TextColor(theme.Of().TextMuted)
			}),
		).Label(locales.TodosDayLeft(len(d.Todos)))
	})
}

// dayView is a day's to-dos, from every page, under their pages: a click on a page opens it, and
// one on a to-do opens its page at it.
func (a *App) dayView() {
	a.mountUI()
	key := a.route.ID
	titleFn := func() string {
		a.track()
		now := time.Now()
		return todoDayTitle(a.todoDay(key, now), now)
	}
	a.titleBar(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Margin(0, 0, 0, 6), s.Shrink(1), s.Overflow(s.ClipX)).Children(func() {
			ui.Icon(theme.Icon("calendar")).Style(s.FontSize(14), s.TextColor(theme.C.TextMuted), s.NoShrink(true))
			ui.Text(titleFn).Style(s.FontSize(13), s.TextColor(theme.C.Text), s.SingleLine(true), s.Shrink(1))
		})
		ui.Spacer()
		a.syncStatus()
		ui.Show(func() bool {
			a.track()
			return a.rec != nil && a.rec.Active()
		}, func() {
			a.recordingPill()
		})
		tools(func() { a.panelToggle() })
	})
	ui.ScrollView().Key("day-scroll:"+key).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(40, pagePadX, 160)).Children(func() {
			ui.Column().Style(s.Width(func() float32 { return a.contentWidth() })).Children(func() {
				ui.Text(titleFn).Style(
					s.Dynamic(func() s.Attr {
						a.track()
						_ = theme.FontsChosen()
						t := titleFn()
						sz := float32(a.settings.TextSize)
						return s.Of(s.Font(theme.PageFamily(t)), s.FontSize(sz*2.15))
					}),
					s.FontWeight(700), s.TextColor(theme.C.Text), s.Margin(0, 0, 6),
				)
				ui.Dynamic(func() {
					a.track()
					now := time.Now()
					d := a.todoDay(key, now)
					size := float32(a.settings.TextSize)
					ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Margin(0, 0, 18)).Children(func() {
						if !d.Day.IsZero() {
							ui.Text(locales.TodosDayDate(d.Day)).Style(s.FontSize(13), s.TextColor(theme.C.TextMuted))
						}
						if len(d.Todos) > 0 {
							col := theme.C.TextMuted
							if d.Section == doc.TodoOverdue {
								col = theme.C.DangerText
							}
							ui.Text(locales.TodosDayLeft(len(d.Todos))).Style(s.FontSize(13), s.TextColor(col))
						}
					})
					if len(d.Todos) == 0 {
						ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(48, 0), s.Gap(10)).Children(func() {
							ui.Icon(theme.Icon("square-check")).Style(s.FontSize(32), s.TextColor(theme.C.ChartMuted))
							ui.Text(locales.TodosDayDoneTitle()).Style(s.FontSize(16), s.FontWeight(650), s.TextColor(theme.C.Text))
							ui.Text(locales.TodosDayDoneBody()).Style(s.TextColor(theme.C.TextMuted), s.Balance(true))
						})
						return
					}
					for _, todos := range d.ByPage(func(t store.PageTodo) string { return t.PageID }) {
						a.dayPageHeader(todos[0].PageID, todos[0].PageTitle, size)
						for _, t := range todos {
							a.dayTodoRow(t, size, now)
						}
					}
				})
			})
		})
	})
}

// dayPageHeader names a page over its to-dos on a day: a click on it opens the page.
func (a *App) dayPageHeader(id, title string, size float32) {
	if strings.TrimSpace(title) == "" {
		title = locales.CommonUntitled()
	}
	h := cutTip(ui.ButtonBase().Key("day-page:"+id).Label(title), title).Style(
		s.Padding(4, 6), s.Gap(6), s.Radius(6), s.Align(s.Center), s.Justify(s.Start), s.Margin(14, 0, 2),
		s.Dynamic(func() s.Attr {
			pal := theme.Of()
			return s.Of(s.TextColor(pal.TextMuted), s.Hover(s.Background(pal.Hover), s.TextColor(pal.Text)))
		}),
	)
	h.Children(func() {
		ui.Icon(theme.Icon("file-text")).Style(s.FontSize(14), s.NoShrink(true))
		ui.Text(title).Style(s.FontSize(size*0.8), s.FontWeight(650), s.SingleLine(true), s.Shrink(1))
	})
	h.OnClick(func() { a.openPage(id) })
}

// dayTodoRow is a to-do on its day's page of to-dos, with its owner and its time of day if it
// has them.
func (a *App) dayTodoRow(t store.PageTodo, size float32, now time.Time) {
	row := ui.ButtonBase().Key("day-todo:"+t.PageID+"#"+t.BlockID).Style(
		s.Padding(6, 6), s.Gap(10), s.Radius(6), s.Align(s.Start), s.Justify(s.Start), s.Width(s.Fill),
		s.Dynamic(func() s.Attr {
			pal := theme.Of()
			return s.Hover(s.Background(pal.Hover))
		}),
	)
	row.Children(func() {
		done := ui.NewSignal(false)
		ui.Checkbox(done, "").Label(locales.CommonDone()).Style(s.Margin(size*0.15, 0, 0)).Disabled(!a.canEdit(t.PageID)).OnChange(func() {
			if done.Peek() {
				a.finishTodo(t)
			}
		})
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
			ui.Text(todoText(t)).Style(s.FontSize(size), s.TextColor(theme.C.Text))
			if t.Owner != "" {
				ui.Text(t.Owner).Style(s.FontSize(12), s.TextColor(theme.C.TextMuted), s.SingleLine(true))
			}
		})
		if t.Timed && !t.Due.IsZero() {
			due := ui.Badge(locales.TodosDueTime(t.Due)).Style(s.FontSize(11), s.NoShrink(true))
			if editor.Overdue(t.Due, t.Timed, now) {
				due.Style(s.Background(theme.C.DangerBg), s.TextColor(theme.C.DangerText))
			}
		}
	})
	row.OnClick(func() {
		a.openBlock(t.PageID, t.BlockID)
	})
}

// todoText is a to-do's text as the app shows it, an empty one's saying so.
func todoText(t store.PageTodo) string {
	if strings.TrimSpace(t.Text) == "" {
		return locales.TodosUntitled()
	}
	return t.Text
}

func (a *App) finishTodo(t store.PageTodo) {
	if !a.canEdit(t.PageID) {
		return
	}
	set := func(checked bool) {
		if ed := a.openEditor(t.PageID); ed != nil {
			if n := ed.Content.Find(t.BlockID); n != nil && n.Bool("checked") != checked {
				ed.ToggleChecked(t.BlockID)
				a.savePage()
			}
			return
		}
		err := a.pageCore().EditPage(t.PageID, func(c *doc.Content) bool {
			n := c.Find(t.BlockID)
			if n == nil {
				return false
			}
			n.Set("checked", checked)
			return true
		})
		if err != nil {
			a.toast(locales.SidebarCouldNotSave(err.Error()))
		}
	}
	set(true)
	a.todosStale = true
	a.toastAction(locales.TodosFinished(todoText(t)), locales.CommonUndo(), func() {
		set(false)
		a.todosStale = true
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) remindsOf(t store.PageTodo) bool {
	return core.RemindsOf(t, a.session.UserID, a.ownsPage(t.PageID))
}

func (a *App) reminders(now time.Time) []store.PageTodo {
	var todos []store.PageTodo
	for _, t := range a.todoList() {
		if a.remindsOf(t) {
			todos = append(todos, t)
		}
	}
	return core.DueReminders(todos, now, func(t store.PageTodo) bool {
		v, ok := a.st.Value(core.ReminderKey(t.PageID, t.BlockID))
		return ok && v == core.ReminderValue(t)
	})
}

func (a *App) remind() {
	if !mygo.NotificationsSupported() {
		return
	}
	now := time.Now()
	for _, t := range a.reminders(now) {
		n := mygo.NewNotification(mygo.NotificationOptions{ID: core.ReminderID(t.PageID, t.BlockID),
			Title: core.ReminderTitle(locales.In(i18n.Locale()), t, now), Subtitle: t.PageTitle, Body: todoText(t), Group: "todos"})
		if err := n.Show(); err == nil {
			_ = a.st.SetValue(core.ReminderKey(t.PageID, t.BlockID), core.ReminderValue(t))
		}
	}
}

func (a *App) notificationClicked(id string) {
	target, ok := strings.CutPrefix(id, "todo:")
	if !ok {
		return
	}
	page, block, _ := strings.Cut(target, "#")
	open := func() {
		a.showWindow()
		a.openBlock(page, block)
	}
	a.winMu.Lock()
	if a.win == nil {
		a.early = append(a.early, open)
		a.winMu.Unlock()
		return
	}
	a.winMu.Unlock()
	a.update(open)
}

func (a *App) startReminders() {
	var tick func()
	tick = func() {
		a.update(a.remind)
		time.AfterFunc(time.Minute, tick)
	}
	time.AfterFunc(5*time.Second, tick)
}

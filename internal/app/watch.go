package app

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/mcp"
	"leaflet/internal/theme"
	"leaflet/locales"
)

// agentWatch is the small window in a corner of the screen that shows the
// page an agent outside the app is changing, as it changes it, while the app
// runs, in front or not: the part of the page it is changing, with a few
// lines before and after, where the blocks it changes light up and those it
// adds come in one by one.
type agentWatch struct {
	// seen is when each agent's last change taken in was, by key, so that
	// only what comes after shows; nil until the app first reads them.
	seen map[string]int64
	win  *mygo.Window
	// shown is whether the window shows, or would without one, as in tests.
	shown bool
	idle  *time.Timer
	rev   *ui.Signal[uint64]

	act    mcp.Activity
	at     time.Time    // when act came in
	target *doc.Content // the page as act left it
	ed     *editor.Editor
	tinted map[string]bool
	// lit is when each tinted block was lit, zero until it is drawn.
	lit map[string]time.Time
	// pending is the blocks the agent added that don't show yet, in the
	// page's order, the first at next, each after it step later.
	pending []string
	next    time.Time
	step    time.Duration
	// follow is the block to show, as it shows; jump is whether to go there
	// at once, as for a page the window takes up, which shows no page until.
	// The editor guesses where a block it has not laid out is: settle is how
	// many frames more to go on placing it, as it lays it out, and aim where
	// it was last placed.
	follow     string
	followWait int
	jump       bool
	settle     int
	aim        float32
	scroll     *ui.ScrollState
	view       ui.Element
	hovered    bool
	// hushed is whether the user closed the window, which then stays away
	// until the agents pause for watchHush.
	hushed bool
}

func (w *agentWatch) ensureUI() {
	if w.rev == nil {
		w.rev = ui.NewSignal(uint64(0))
	}
	if w.scroll == nil {
		w.scroll = ui.NewScrollState()
	}
}

func (w *agentWatch) track() {
	w.ensureUI()
	w.rev.Get()
}

func (w *agentWatch) touch() {
	w.ensureUI()
	w.rev.Set(w.rev.Peek() + 1)
}

const (
	watchStale    = 30 * time.Second // an activity older than this as it is read doesn't show
	watchBusy     = 3 * time.Second  // after an edit, the agent shows as editing this long
	watchIdle     = 12 * time.Second // after an edit, the window goes this long after, unless the pointer is on it
	watchHush     = 90 * time.Second // closed, the window shows again after the agents pause this long
	watchLit      = 2 * time.Second  // how long a changed block stays lit
	watchReveal   = 1500 * time.Millisecond
	watchStepMax  = 150 * time.Millisecond
	watchW        = 360
	watchH        = 300
	watchGap      = 16
	watchTextSize = 13
	watchPadX     = 16
)

// appInFront is whether the app's window is the one the user works in.
var appInFront = func(a *App) bool {
	return a.win != nil && mygo.App.IsActive() && a.win.IsVisible() && a.win.IsFocused()
}

// startWatch takes in the agents' last changes as the app starts, which
// were before it and don't show.
func (a *App) startWatch() {
	a.watch.seen = map[string]int64{}
	a.newAgentEdits()
}

// agentsEdited shows what agents outside the app changed since the app last
// looked, as another process wrote to the database.
func (a *App) agentsEdited() {
	if a.watch.seen == nil {
		a.startWatch()
		return
	}
	for _, act := range a.newAgentEdits() {
		a.agentEdited(act)
	}
}

// newAgentEdits is the agents' changes since those taken in, the oldest
// first, but those from too long ago to show.
func (a *App) newAgentEdits() []mcp.Activity {
	w := &a.watch
	var fresh []mcp.Activity
	now := time.Now()
	for key, raw := range mcp.Activities(a.st) {
		last := w.seen[key]
		if time.UnixMilli(last).Sub(now) > watchStale {
			last = 0 // taken in before the clock went back
		}
		for _, act := range mcp.ParseActivities(raw) {
			if act.At <= last {
				continue
			}
			last, w.seen[key] = act.At, act.At
			if now.Sub(time.UnixMilli(act.At)).Abs() < watchStale {
				fresh = append(fresh, act)
			}
		}
	}
	slices.SortStableFunc(fresh, func(x, y mcp.Activity) int { return cmp.Compare(x.At, y.At) })
	return fresh
}

// agentEdited shows an agent's edit: it lights up the blocks it changed in
// the open page, and shows the page in the corner window unless the page is
// in front already.
func (a *App) agentEdited(act mcp.Activity) {
	open := a.page != nil && a.page.id == act.PageID
	if open {
		a.lightBlocks(slices.Concat(act.Added, act.Changed))
	}
	w := &a.watch
	if !a.settings.LiveAgentEdits || a.pageByID(act.PageID) == nil {
		return
	}
	if open && appInFront(a) {
		if w.act.PageID == act.PageID {
			a.hideWatch()
		}
		return
	}
	c := a.st.Content(act.PageID)
	if c == nil {
		return
	}
	now := time.Now()
	if w.hushed && now.Sub(w.at) < watchHush {
		w.at = now
		return
	}
	w.hushed = false
	w.take(act, c, now, watchHost{a})
	a.showWatch()
}

// lightBlocks lights the blocks of the open page up for a moment, as a block
// gone to does.
func (a *App) lightBlocks(ids []string) {
	ps := a.page
	if ps == nil || len(ids) == 0 {
		return
	}
	if ps.lit == nil {
		ps.lit = map[string]time.Time{}
	}
	for _, id := range ids {
		light(ps.tinted, ps.lit, id)
	}
	if ps.editor != nil {
		ps.editor.Refresh()
	}
	if a.revSig != nil {
		a.touch()
	}
}

// take shows the page as act left it: what it changed lit, and what it added
// to come in one by one, after those of an edit before still to come.
func (w *agentWatch) take(act mcp.Activity, c *doc.Content, now time.Time, host editor.Host) {
	same := w.shown && w.ed != nil && w.act.PageID == act.PageID
	wait := map[string]bool{}
	if same {
		for _, id := range w.pending {
			wait[id] = true
		}
	}
	for _, id := range act.Added {
		wait[id] = true
	}
	var pending []string
	c.Walk(func(n, _ *doc.Node) {
		if wait[n.ID] {
			pending = append(pending, n.ID)
		}
	})
	if same {
		w.ed.Replace(without(c, pending))
	} else {
		w.tinted, w.lit = map[string]bool{}, map[string]time.Time{}
		w.ed = editor.New(without(c, pending), host)
		w.ed.ReadOnly = true
		w.ed.Tinted = w.tinted
		w.scroll, w.follow, w.jump = ui.NewScrollState(), "", true
	}
	for _, id := range act.Changed {
		light(w.tinted, w.lit, id)
	}
	if len(w.pending) == 0 || !same || w.next.Before(now) {
		w.next = now
	}
	if n := len(pending); n > 0 {
		w.step = min(watchReveal/time.Duration(n), watchStepMax)
	}
	switch {
	case len(act.Changed) > 0:
		w.followTo(act.Changed[0])
	case len(act.Added) == 0 && act.Near != "":
		w.followTo(act.Near)
	}
	w.pending, w.act, w.target, w.at = pending, act, c, now
	if w.rev != nil {
		w.touch()
	}
}

// without is c without the blocks hidden names, each with what is in it.
func without(c *doc.Content, hidden []string) *doc.Content {
	out := c.Copy()
	for _, id := range hidden {
		out.Remove(id)
	}
	return out
}

// advance shows the added blocks whose time has come, and puts out the lights
// that were on long enough, and returns how soon it has more to do, or zero.
func (w *agentWatch) advance(now time.Time) time.Duration {
	var wake time.Duration
	soon := func(d time.Duration) {
		if d > 0 && (wake == 0 || d < wake) {
			wake = d
		}
	}
	shown := 0
	for shown < len(w.pending) && !now.Before(w.next) {
		id := w.pending[shown]
		light(w.tinted, w.lit, id)
		w.followTo(id)
		w.next = w.next.Add(w.step)
		shown++
	}
	if shown > 0 {
		w.pending = w.pending[shown:]
		w.ed.Replace(without(w.target, w.pending))
	}
	if len(w.pending) > 0 {
		soon(max(w.next.Sub(now), time.Millisecond))
	}
	if dimWake := dim(w.tinted, w.lit, now, watchLit); w.ed != nil {
		w.ed.Refresh()
		soon(dimWake)
	}
	return wake
}

// left is how long the added blocks still to come take to show.
func (w *agentWatch) left() time.Duration {
	return time.Duration(len(w.pending)) * w.step
}

// firstEdit is the first block of the page the last edit added or changed,
// or where it took blocks out.
func (w *agentWatch) firstEdit() string {
	edited := map[string]bool{}
	for _, id := range slices.Concat(w.act.Added, w.act.Changed) {
		edited[id] = true
	}
	first := ""
	if w.target != nil {
		w.target.Walk(func(n, _ *doc.Node) {
			if first == "" && edited[n.ID] {
				first = n.ID
			}
		})
	}
	if first == "" {
		return w.act.Near
	}
	return first
}

func (a *App) showWatch() {
	w := &a.watch
	w.shown = true
	if a.headless() || a.quitting {
		return
	}
	a.watchIdleIn(watchIdle + w.left())
	if w.win == nil || w.win.IsDestroyed() {
		w.win = a.newWatchWindow()
	}
	if !w.win.IsVisible() {
		w.win.ShowInactive()
	}
	w.win.Update(func() { w.touch() })
}

func (a *App) newWatchWindow() *mygo.Window {
	wa := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           locales.ExternalLiveEditsTitle(),
		Panel:           true,
		Hidden:          true,
		Frameless:       true,
		CornerRadius:    12,
		Width:           watchW,
		Height:          watchH,
		MinWidth:        280,
		MinHeight:       200,
		X:               wa.X + wa.Width - watchW - watchGap,
		Y:               wa.Y + wa.Height - watchH - watchGap,
		BackgroundColor: "light-dark(#ffffff, #1e1e1e)",
		StateKey:        "live-edits",
		Content:         ui.View(a.watchView),
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		// Escape, or the system's close, closes it as its close button does.
		e.PreventDefault()
		a.update(a.hushWatch)
	})
	return win
}

// watchIdleIn hides the window in d, unless the pointer is on it or an agent
// edited again since.
func (a *App) watchIdleIn(d time.Duration) {
	w := &a.watch
	if w.idle != nil {
		w.idle.Stop()
	}
	w.idle = time.AfterFunc(d, func() { a.update(a.watchIdled) })
}

func (a *App) watchIdled() {
	w := &a.watch
	if !w.shown {
		return
	}
	if left := watchIdle + w.left() - time.Since(w.at); left > 0 || w.hovered {
		a.watchIdleIn(max(left, 2*time.Second))
		return
	}
	a.hideWatch()
}

func (a *App) hideWatch() {
	w := &a.watch
	w.shown = false
	w.pending = nil
	if w.idle != nil {
		w.idle.Stop()
		w.idle = nil
	}
	if w.win != nil && !w.win.IsDestroyed() {
		w.win.Hide()
	}
}

// resetWatch hides the corner window and drops what it held, as when leaving
// or switching accounts, and takes in the agents' changes so far, which were
// before and don't show.
func (a *App) resetWatch() {
	a.hideWatch()
	w := &a.watch
	w.act, w.at, w.target, w.ed = mcp.Activity{}, time.Time{}, nil, nil
	w.tinted, w.lit, w.pending = nil, nil, nil
	w.scroll, w.follow, w.jump, w.hushed = nil, "", false, false
	a.startWatch()
	if w.rev != nil {
		w.touch()
	}
}

// hushWatch hides the window as the user closed it: it stays away until the
// agents pause.
func (a *App) hushWatch() {
	a.watch.hushed, a.watch.at = true, time.Now()
	a.hideWatch()
}

// closeWatch closes the window for good, as the app's window closes, so the
// app quits as it would without it.
func (a *App) closeWatch() {
	w := &a.watch
	a.hideWatch()
	if w.win != nil {
		win := w.win
		w.win = nil
		win.Destroy()
	}
}

// watchFront hides the window as the app's window comes in front with the
// page it shows.
func (a *App) watchFront() {
	if a.watch.shown && a.page != nil && a.page.id == a.watch.act.PageID {
		a.hideWatch()
	}
}

// openWatched opens the page in the app's window, at its first edit.
func (a *App) openWatched() {
	w := &a.watch
	id, block := w.act.PageID, w.firstEdit()
	a.hideWatch()
	a.showWindow()
	a.openLink(id, block, -1)
}

func (a *App) redrawWatch() {
	if win := a.watch.win; win != nil {
		win.Update(func() { a.watch.touch() })
	} else if a.watch.rev != nil {
		a.watch.touch()
	}
}

func (a *App) watchView() {
	c := ui.Current()
	theme.Apply()
	a.ensureMounted()
	w := &a.watch
	w.ensureUI()
	root := ui.Column().Key("live-edits").Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.C.Surface),
	).OnHover(func(in bool) {
		w.hovered = in
	})
	root.Children(func() {
		ui.DynamicOn(func() *editor.Editor {
			w.track()
			return w.ed
		}, func(ed *editor.Editor) {
			if ed == nil {
				return
			}
			pageID := w.act.PageID
			sc := w.scroll
			if sc == nil {
				sc = ui.NewScrollState()
				w.scroll = sc
			}
			busySig := ui.NewSignal(false)
			var stopAdvance, stopBusy func()
			cancelTimers := func() {
				if stopAdvance != nil {
					stopAdvance()
					stopAdvance = nil
				}
				if stopBusy != nil {
					stopBusy()
					stopBusy = nil
				}
			}
			ui.OnCleanup(cancelTimers)
			ui.Watch(w.rev.Get, func(uint64, uint64) {
				cancelTimers()
				now := c.Now()
				if d := w.advance(now); d > 0 {
					stopAdvance = c.After(d, func() {
						stopAdvance = nil
						w.touch()
					})
				}
				busy := len(w.pending) > 0 || now.Sub(w.at) < watchBusy
				busySig.Set(busy)
				if busy && len(w.pending) == 0 {
					if left := watchBusy - now.Sub(w.at); left > 0 {
						stopBusy = c.After(left, func() {
							stopBusy = nil
							w.touch()
						})
					}
				}
			})

			title := func() string {
				w.track()
				a.track()
				return a.pageTitleOf(w.act.PageID)
			}
			agentName := func() string {
				w.track()
				return w.act.ShownAgent()
			}

			ui.Row().Key("head").Style(s.Width(s.Fill), s.Padding(10, 8, 10, 14), s.Gap(10), s.Align(s.Center)).DragWindow().Children(func() {
				ui.DynamicOn(agentName, func(name string) {
					avatar(name, 26, true)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					ui.Show(busySig.Get, func() {
						ui.DynamicOn(agentName, func(name string) {
							shimmer(locales.ExternalLiveEditsEditing(name), 12)
						})
					}, func() {
						ui.Text(func() string {
							return locales.ExternalLiveEditsEdited(agentName())
						}).Style(s.FontSize(12), s.TextColor(theme.C.TextMuted), s.SingleLine(true))
					})
					ui.Text(title).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(theme.C.Text), s.SingleLine(true))
				})
				iconButton("open", "external-link", locales.ExternalLiveEditsOpen()).OnClick(func() {
					a.update(a.openWatched)
				})
				iconButton("close", "x", locales.CommonClose()).OnClick(func() {
					a.update(a.hushWatch)
				})
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(theme.C.Divider))

			// The part being changed, without a scroll bar, its edges fading
			// into what is above and below.
			body := ui.Box().Key("body").Style(s.Grow(1), s.Width(s.Fill), s.Overflow(s.Clip))
			body.DrawOver(func(p *ui.Painter, r ui.Rect) {
				pal := theme.Peek()
				if w.jump {
					// Covered rather than hidden: the editor places its blocks
					// where it last drew them.
					p.Fill(r, pal.Surface, 0)
					return
				}
				const fade = 20
				y := ui.Untrack(sc.Y)
				maxY := ui.Untrack(sc.MaxY)
				if y > 1 {
					p.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: fade}, ui.LinearGradient{From: pal.Surface, To: pal.Surface.Alpha(0), Angle: 180}, 0)
				}
				if y < maxY-1 {
					p.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H - fade, W: r.W, H: fade}, ui.LinearGradient{From: pal.Surface.Alpha(0), To: pal.Surface, Angle: 180}, 0)
				}
			})
			ui.Effect(func() {
				theme.Of()
				sc.Y()
				sc.MaxY()
				body.Repaint()
			})

			tailSig := ui.NewSignal(float32(max(watchH*(1-watchAt), 28)))
			var stopFollow func()
			ui.OnCleanup(func() {
				if stopFollow != nil {
					stopFollow()
					stopFollow = nil
				}
			})
			ui.AfterFrame(func() {
				if w.ed != ed {
					return
				}
				if vh := w.view.Bounds().H; vh > 0 {
					if next := max(vh*(1-watchAt), 28); math.Abs(float64(next-tailSig.Peek())) > 0.5 {
						tailSig.Set(next)
					}
				}
				if stopFollow != nil {
					stopFollow()
					stopFollow = nil
				}
				if w.followEdit(body) {
					stopFollow = c.After(16*time.Millisecond, func() {
						stopFollow = nil
						w.touch()
					})
				}
			})

			body.Children(func() {
				// Room after the page, for its last block to show where any other
				// would, with what comes before it.
				ui.ScrollView().Key("body:"+pageID).TrackScroll(sc).Scrollbars(false).
					Style(s.Width(s.Fill), s.Height(s.Fill)).Ref(&w.view).Children(func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Dynamic(func() s.Attr {
							return s.Padding(12, watchPadX, tailSig.Get())
						}),
					).Children(func() {
						ed.Size = watchTextSize
						ui.Watch(func() float32 {
							return c.Size().Get().Width
						}, func(width, _ float32) {
							ed.SetWidth(max(width-2*watchPadX, 160))
						})
						ed.View()
					})
				})
			})
			ui.Row().Key("foot").Style(s.Width(s.Fill), s.Padding(8, 14), s.BorderColor(theme.C.Divider), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(func() string {
					w.track()
					return editSummary(w.act, title())
				}).Style(s.FontSize(12), s.TextColor(theme.C.TextMuted), s.SingleLine(true))
			})
		})
	})
}

// watchAt is how far down the window's view the block being changed shows,
// with the lines before it above and those after it below.
const watchAt = 0.4

const watchSettle = 4

func (w *agentWatch) followTo(id string) {
	w.follow, w.followWait, w.settle = id, 0, watchSettle
}

func (w *agentWatch) reveal(id string) {
	if w.ed == nil || id == "" {
		return
	}
	for loc := w.ed.Content.Locate(id); loc != nil && loc.Parent != nil; loc = w.ed.Content.Locate(loc.Parent.ID) {
		if p := loc.Parent; p.Type == "toggle_list" && p.Bool("collapsed") {
			w.ed.ToggleCollapsed(p.ID)
		}
	}
	w.ed.Reveal(id)
}

// followEdit scrolls the block to follow to watchAt of the view: at once for
// a page the window has just taken up, smoothly after, and again as the
// editor lays it out and knows better where it is. It reports whether it
// needs another frame in 16 ms to finish settling.
func (w *agentWatch) followEdit(body ui.Element) bool {
	if w.ed == nil || w.scroll == nil {
		return false
	}
	wasJump := w.jump
	defer func() {
		if wasJump && !w.jump && body.Valid() {
			body.Repaint()
		}
	}()
	if w.follow == "" {
		if len(w.pending) == 0 {
			w.jump = false
		}
		return false
	}
	w.reveal(w.follow)
	top, ok := w.ed.BlockTop(w.follow)
	view := w.view.Bounds()
	if !ok || view.H == 0 {
		if w.followWait++; w.followWait > 30 {
			w.follow, w.jump = "", false
			return false
		}
		return true
	}
	curY := ui.Untrack(w.scroll.Y)
	y := max(curY+top-view.Y-view.H*watchAt, 0)
	switch {
	case w.jump:
		w.scroll.ScrollTo(0, y)
	case w.settle == watchSettle || math.Abs(float64(y-w.aim)) > 2:
		w.scroll.ScrollTo(0, y, ui.Smooth)
	}
	w.aim = y
	if !w.jump && ui.Untrack(w.scroll.Scrolling) {
		return false // the glide draws the frames that follow it
	}
	if w.settle--; w.settle > 0 {
		return true
	}
	w.follow, w.jump = "", false
	return false
}

// editSummary says what an agent's edit did, as an in-app agent's edits say.
func editSummary(act mcp.Activity, title string) string {
	n := len(act.Added) + len(act.Changed)
	switch {
	case act.Tool == "create_page":
		return locales.AgentEditCreatedPage(title)
	case act.Tool == "move_block":
		return locales.AgentEditMoved()
	case act.Tool == "delete_blocks" || n == 0 && act.Removed > 0:
		return locales.AgentEditDeleted(max(act.Removed, 1))
	case act.Tool == "replace_block":
		return locales.AgentEditRewrote(locales.AgentEditBlocks(max(n, 1)))
	case act.Tool == "write_markdown":
		return locales.AgentEditWrote(locales.AgentEditBlocks(max(n, 1)))
	}
	return locales.AgentEditInserted(locales.AgentEditBlocks(max(n, 1)))
}

// watchHost shows a page in the corner window, read-only: what plays or runs
// in a web view in the app's window, as a video or an embed, shows as a card
// naming it, and a link opens in the app's window.
type watchHost struct{ a *App }

func (h watchHost) PageTitle(id string) string { return h.a.pageTitleOf(id) }

func (h watchHost) OpenPage(id string) {
	h.a.update(func() {
		h.a.showWindow()
		h.a.openPage(id)
	})
}

func (h watchHost) Image(n *doc.Node) (ui.ImageSource, *ui.VideoPlayer, bool) {
	pic, _, failed := h.a.blockImage(n, h.a.redrawWatch)
	return pic, nil, failed
}

func (h watchHost) Embed(n *doc.Node, _ float32) {
	_, source := doc.BlockSource(n)
	switch n.Type {
	case "math_equation":
		blockCard(n, "sigma", locales.HostSlashMath(), source)
	case "diagram":
		blockCard(n, "workflow", locales.HostSlashDiagram(), source)
	default:
		blockCard(n, "code", cmp.Or(embedTitle(n), locales.HostSlashEmbed()), "")
	}
}

func (h watchHost) Video(n *doc.Node, _ float32) {
	blockCard(n, "play", cmp.Or(n.Str("title"), locales.HostSlashVideo()), n.Str("url"))
}

func (h watchHost) Card(n *doc.Node) {
	h.a.linkPreviewBlockFor(n, h.a.watch.act.PageID, h.a.redrawWatch)
}

func (h watchHost) FactCard(n *doc.Node, width float32) {
	h.a.factCard(doc.CardOf(n), width)
}

// Map shows a map an agent changes by its words alone in the corner
// window, which loads no map's tiles.
func (h watchHost) Map(n *doc.Node, _ float32) {
	ui.Column().Style(
		s.Width(s.Fill), s.Radius(10), s.BorderWidth(1),
		s.BorderColor(theme.C.Divider), s.Background(theme.C.Surface),
	).Children(func() {
		h.a.mapCaption(doc.MapOf(n))
	})
}

func (h watchHost) File(n *doc.Node, _ float32) {
	blockCard(n, "file", cmp.Or(n.Str("name"), locales.HostSlashFile()), "")
}

func (h watchHost) Recording(n *doc.Node) {
	blockCard(n, "mic", cmp.Or(n.Str("title"), locales.CommonRecording()), "")
}

func (watchHost) CommentCount(string) int                    { return 0 }
func (watchHost) OpenComments(string)                        {}
func (watchHost) CommentPreview(string)                      {}
func (watchHost) SlashItems(string) []editor.MenuItem        { return nil }
func (watchHost) MentionItems(string) []editor.MenuItem      { return nil }
func (watchHost) Pick(editor.Trigger, editor.MenuItem)       {}
func (watchHost) Comment(string, string)                     {}
func (watchHost) AskAgent(string, string)                    {}
func (watchHost) EditBlock(string)                           {}
func (watchHost) VideoMenu(*ui.Menu, *doc.Node)              {}
func (watchHost) FileMenu(*ui.Menu, *doc.Node)               {}
func (watchHost) FollowVideoLink(string, func(video string)) {}
func (h watchHost) BlockLink(blockID string) string {
	return doc.BlockLink(h.a.watch.act.PageID, blockID)
}
func (h watchHost) OpenBlock(pageID, blockID string, at int) {
	h.a.update(func() {
		h.a.showWindow()
		h.a.openLink(pageID, blockID, at)
	})
}

// blockCard is a block the corner window names rather than shows: its kind
// or title, and the first line of what it holds.
func blockCard(n *doc.Node, icon, name, detail string) {
	detail, _, _ = strings.Cut(strings.TrimSpace(detail), "\n")
	ui.Row().Key("card:"+n.ID).Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Radius(8),
		s.BorderWidth(1), s.BorderColor(theme.C.Divider), s.Background(theme.C.Ground), s.Align(s.Center),
	).Children(func() {
		ui.Icon(theme.Icon(icon)).Style(s.FontSize(15), s.TextColor(theme.C.TextMuted))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(name).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(theme.C.Text), s.SingleLine(true))
			if detail != "" {
				ui.Text(detail).Style(s.FontSize(12), s.TextColor(theme.C.TextMuted), s.SingleLine(true))
			}
		})
	})
}

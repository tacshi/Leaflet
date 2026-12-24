package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/rendered"
	"leaflet/internal/theme"
	"leaflet/locales"
)

type nowPlaying struct {
	block, rec string
}

type lineKey struct {
	block string
	line  int
}

type fileStatus struct {
	at, length, rate float64
	paused           bool
}

const playerHead = 110

func headGone(top, viewTop, viewBottom float32) bool {
	return top+playerHead <= viewTop || top >= viewBottom
}

func (a *App) setNowPlaying(video, rec string) {
	a.watchSystemAudio()
	if video != "" && a.now == (nowPlaying{block: video}) {
		return
	}
	prev := a.now
	a.now = nowPlaying{}
	if a.page != nil {
		switch {
		case rec != "":
			a.page.editor.Content.Walk(func(n, _ *doc.Node) {
				if n.Type == "recording" && n.Str("recording_id") == rec && a.now.block == "" {
					a.now = nowPlaying{block: n.ID, rec: rec}
				}
			})
		case a.fileMedia[video] != "":
			n := a.page.editor.Content.Find(video)
			if n != nil && doc.FilePreviewKind(n.Str("name"), n.Str("mime")) == doc.FileAudio {
				a.now, a.fileNow, a.fileNowAt = nowPlaying{block: video}, fileStatus{}, time.Now()
			}
		}
	}
	if a.revSig != nil && (a.now != prev || a.now.block != "") {
		a.touch()
	}
}

func (a *App) miniPlayer() {
	a.ensureMounted()
	c := ui.Current()
	goneSig := ui.NewSignal(false)
	ui.AfterFrame(func() {
		ps := a.page
		id := a.now.block
		if ps == nil || id == "" {
			goneSig.Set(false)
			return
		}
		if ps.editor.Content.Find(id) == nil {
			a.now = nowPlaying{}
			goneSig.Set(false)
			return
		}
		view := ps.view.Bounds()
		if top, ok := ps.editor.BlockTop(id); ok && (view.H == 0 || !headGone(top, view.Y, view.Y+view.H)) {
			goneSig.Set(false)
			return
		}
		goneSig.Set(true)
	})

	tick := ui.NewSignal(0)
	ui.Show(func() bool {
		a.track()
		tick.Get()
		if !goneSig.Get() {
			return false
		}
		h, ok := a.heardAudio()
		return ok && h.playing
	}, func() {
		every(c, lineTick, func() {
			tick.Set(tick.Peek() + 1)
		})
	})

	ui.Show(func() bool {
		a.track()
		tick.Get()
		if !goneSig.Get() || a.page == nil || a.now.block == "" {
			return false
		}
		if a.page.editor.Content.Find(a.now.block) == nil {
			return false
		}
		_, ok := a.heardAudio()
		return ok
	}, func() {
		ui.Row().Key("mini-player").Style(
			style.Height(48), style.Padding(0, 14), style.Gap(10), style.Align(style.Center),
			style.Background(theme.C.Surface), style.BorderColor(theme.C.Divider), style.BorderWidth(1, 0, 0, 0),
		).Children(func() {
			toggleLabel := func() string {
				a.track()
				tick.Get()
				if h, ok := a.heardAudio(); ok && h.playing {
					return locales.CommonPause()
				}
				return locales.RecPlay()
			}
			toggleBtn := ui.Button("").Key("toggle").Label(toggleLabel).Tooltip(toggleLabel).Style(style.Padding(6))
			toggleBtn.Children(func() {
				ui.Icon(func() *ui.SVG {
					a.track()
					tick.Get()
					if h, ok := a.heardAudio(); ok && h.playing {
						return theme.Icon("pause")
					}
					return theme.Icon("play")
				}).Style(style.FontSize(16))
			})
			toggleBtn.OnClick(func() {
				if h, ok := a.heardAudio(); ok && h.toggle != nil {
					h.toggle()
				}
			})

			back := ui.ButtonBase().Key("back").Style(
				style.MaxWidth(240), style.Shrink(1), style.Height(30), style.Padding(0, 6),
				style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer),
				style.Dynamic(func() style.Attr {
					return style.Hover(style.Background(theme.Of().Hover))
				}),
			).Label(func() string {
				a.track()
				h, _ := a.heardAudio()
				return locales.CardGoToPlayer(h.title)
			})
			back.Children(func() {
				ui.Text(func() string {
					a.track()
					h, _ := a.heardAudio()
					return strings.TrimSpace(h.title)
				}).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(theme.C.Text), style.SingleLine(true))
			})
			back.OnClick(func() {
				if a.now.block != "" {
					a.goToBlock(a.now.block, false)
				}
			})

			ui.Box().Style(style.Grow(1)).Children(func() {
				a.playerBarFunc(
					func() time.Duration {
						a.track()
						tick.Get()
						h, _ := a.heardAudio()
						return h.pos
					},
					func() time.Duration {
						a.track()
						tick.Get()
						h, _ := a.heardAudio()
						return h.length
					},
					func(t time.Duration) {
						if h, ok := a.heardAudio(); ok && h.seek != nil {
							h.seek(t)
						}
					},
				)
			})

			follow := iconButton("follow", "list", locales.CardFollowAlong()).Style(
				style.Dynamic(func() style.Attr {
					a.track()
					if !a.followOn() {
						return style.Attr{}
					}
					pal := theme.Of()
					return style.Of(style.Background(pal.AccentSoft), style.TextColor(pal.Accent))
				}),
			)
			follow.OnClick(func() {
				a.setFollow(!a.followOn())
			})
			iconButton("stop", "x", locales.CommonClose()).OnClick(func() {
				if h, ok := a.heardAudio(); ok && h.stop != nil {
					h.stop()
				}
			})
		})
	})
}

type heard struct {
	title        string
	pos, length  time.Duration
	playing      bool
	toggle, stop func()
	seek         func(time.Duration)
}

func (a *App) heardAudio() (heard, bool) {
	id := a.now.block
	if a.page == nil || id == "" {
		return heard{}, false
	}
	n := a.page.editor.Content.Find(id)
	if n == nil {
		return heard{}, false
	}
	if a.now.rec != "" {
		pl := a.players[a.now.rec]
		if pl == nil || pl.p == nil {
			return heard{}, false
		}
		v := a.recordingView(a.now.rec)
		rec := v.rec
		return heard{
			title: a.recordingTitle(n, rec, v.err == nil),
			pos:   pl.p.Position(), length: pl.p.Duration(), playing: pl.p.Playing(),
			toggle: func() { a.play(rec) },
			seek: func(t time.Duration) {
				pl.p.Seek(t)
				a.watchSystemAudio()
				if a.revSig != nil {
					a.touch()
				}
			},
			stop: func() {
				pl.p.Pause()
				a.now = nowPlaying{}
				if a.revSig != nil {
					a.touch()
				}
			},
		}, true
	}
	if a.videos[id] == nil {
		return heard{}, false
	}
	return heard{
		title: n.Str("name"),
		pos:   seconds(a.fileAt()), length: seconds(a.fileNow.length), playing: !a.fileNow.paused,
		toggle: func() { a.toggleFile(n) },
		seek:   func(t time.Duration) { a.seekFile(id, t) },
		stop:   func() { a.closePlayer(id) },
	}, true
}

const lineTick = 250 * time.Millisecond

func (a *App) playhead(id string) (sec, length float64, ok bool) {
	if a.now.block != id {
		return 0, 0, false
	}
	if a.now.rec != "" {
		pl := a.players[a.now.rec]
		if pl == nil || pl.p == nil {
			return 0, 0, false
		}
		return pl.p.Position().Seconds(), pl.p.Duration().Seconds(), true
	}
	return a.fileAt(), a.fileNow.length, true
}

func (a *App) fileAt() float64 {
	st := a.fileNow
	if st.paused || st.length <= 0 {
		return st.at
	}
	return min(st.at+time.Since(a.fileNowAt).Seconds()*a.speed(), st.length)
}

func (a *App) toggleFile(n *doc.Node) {
	wv := a.videos[n.ID]
	if wv == nil {
		a.playFile(n, 0)
		return
	}
	on := true
	if a.now.block == n.ID {
		a.fileNow.at, a.fileNowAt = a.fileAt(), time.Now()
		a.fileNow.paused = !a.fileNow.paused
		on = !a.fileNow.paused
	} else {
		a.playAlone(n.ID, "")
	}
	if a.revSig != nil {
		a.touch()
	}
	page := wv.Page()
	go func() { _, _ = page.Eval(rendered.FilePlaying(on)) }()
}

func (a *App) seekFile(id string, t time.Duration) {
	wv := a.videos[id]
	if wv == nil {
		return
	}
	a.fileNow.at, a.fileNowAt = t.Seconds(), time.Now()
	if a.revSig != nil {
		a.touch()
	}
	page := wv.Page()
	go func() { _, _ = page.Eval(rendered.FileSeekTo(t.Seconds())) }()
}

const skipBy = 15 * time.Second

func skipped(pos, by, dur time.Duration) time.Duration {
	if dur <= 0 {
		return pos
	}
	return min(max(pos+by, 0), dur)
}

func (a *App) playerBar(pos, dur time.Duration, seek func(time.Duration)) {
	a.playerBarFunc(func() time.Duration { return pos }, func() time.Duration { return dur }, seek)
}

func (a *App) playerBarFunc(pos, dur func() time.Duration, seek func(time.Duration)) {
	a.ensureMounted()
	ui.Row().Key("player-bar").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		tools(func() {
			skipButton("back", "rotate-ccw", locales.CardSkipBack()).OnClick(func() {
				seek(skipped(ui.Untrack(pos), -skipBy, ui.Untrack(dur)))
			})
			skipButton("forward", "rotate-cw", locales.CardSkipForward()).OnClick(func() {
				seek(skipped(ui.Untrack(pos), skipBy, ui.Untrack(dur)))
			})
		})
		ui.Box().Style(style.Grow(1)).Children(func() { a.scrubBarFunc(pos, dur, seek) })
		var speed ui.Element
		tools(func() {
			speed = ui.Button(func() string {
				a.track()
				return speedLabel(a.speed())
			}).Key("speed").Label(locales.CardSpeed()).Tooltip(locales.CardSpeed()).
				Style(style.Padding(4, 6), style.FontSize(12), style.FontFeatures("tnum"))
		})
		speed.PopoverMenuButton(func(m *ui.Menu) {
			cur := a.speed()
			for _, s := range playSpeeds {
				m.Item(speedLabel(s)).Checked(s == cur).OnClick(func() {
					a.setSpeed(s)
				})
			}
		}, endMenu)
	})
}

func skipButton(key, icon, label string) ui.Element {
	b := ui.Button("").Key(key).Label(label).Tooltip(label).Style(style.Padding(6))
	b.Children(func() {
		ui.Box().Style(style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(theme.Icon(icon)).Style(style.FontSize(20))
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(strconv.Itoa(int(skipBy.Seconds()))).Style(style.FontSize(7.5), style.FontWeight(600))
			})
		})
	})
	return b
}

var playSpeeds = []float64{0.75, 1, 1.25, 1.5, 1.75, 2}

const speedKey = "player.speed"

func speedLabel(s float64) string { return strconv.FormatFloat(s, 'f', -1, 64) + "×" }

func (a *App) speed() float64 {
	if a.playSpeed == 0 {
		v, _ := a.st.Value(speedKey)
		s, _ := strconv.ParseFloat(v, 64)
		if !slices.Contains(playSpeeds, s) {
			s = 1
		}
		a.playSpeed = s
	}
	return a.playSpeed
}

func (a *App) setSpeed(s float64) {
	a.fileNow.at, a.fileNowAt = a.fileAt(), time.Now()
	a.playSpeed = s
	if err := a.st.SetValue(speedKey, strconv.FormatFloat(s, 'f', -1, 64)); err != nil {
		a.toast(err.Error())
	}
	a.watchSystemAudio()
	for _, pl := range a.players {
		if pl.p != nil {
			pl.p.SetSpeed(s)
		}
	}
	if a.revSig != nil {
		a.touch()
	}
	if a.page == nil {
		return
	}
	for id := range a.fileMedia {
		if n := a.page.editor.Content.Find(id); n != nil && audioFile(n) && a.videos[id] != nil {
			a.tellSpeed(a.videos[id])
		}
	}
}

func (a *App) tellSpeed(wv *mygo.WebView) {
	page, script := wv.Page(), rendered.FileSpeed(a.speed())
	go func() { _, _ = page.Eval(script) }()
}

const followKey = "player.follow"

func (a *App) followOn() bool {
	if !a.followRead {
		v, _ := a.st.Value(followKey)
		a.followLines, a.followRead, a.followAt = v == "1", true, -1
	}
	return a.followLines
}

func (a *App) setFollow(on bool) {
	a.followLines, a.followRead, a.followAt = on, true, -1
	v := ""
	if on {
		v = "1"
	}
	if err := a.st.SetValue(followKey, v); err != nil {
		a.toast(err.Error())
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) markLine(row ui.Element, block string, line int) {
	lightLine(row).Ref(&a.lineRow)
	key := lineKey{block, line}
	if a.line != key {
		a.line, a.lineMoved = key, true
	}
	ui.AfterFrame(func() {
		if a.line == key && a.lineMoved {
			a.lineMoved = false
			a.followLine()
		}
	})
}

const (
	lineInset = 6
	lineLift  = 3
)

func lightLine(row ui.Element) ui.Element {
	return row.Style(
		style.Background(theme.C.AccentSoft),
		style.Radius(6),
		style.Padding(lineLift, lineInset),
		style.Margin(-lineLift, -lineInset),
	)
}

func (a *App) followLine() {
	ps := a.page
	if ps == nil || !a.followOn() {
		return
	}
	sc := ps.scrollState()
	curY, maxY, scrolling := ui.Untrack(sc.Y), ui.Untrack(sc.MaxY), ui.Untrack(sc.Scrolling)
	if a.followAt >= 0 && curY != a.followAt && !scrolling {
		a.followAt = -1
		return
	}
	line, view := a.lineRow.Bounds(), ps.view.Bounds()
	if line.H == 0 || view.H == 0 {
		return
	}
	y := min(max(curY+line.Y-view.Y-view.H/3, 0), maxY)
	sc.ScrollTo(0, y, ui.Smooth)
	a.followAt = y
}

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

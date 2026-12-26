package app

import (
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/theme"
	"leaflet/locales"
)

const (
	pageMaxWidth = 720
	pagePadX     = 56
)

func (a *App) view() {
	a.mountUI()
	c := ui.Current()
	theme.Apply()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if c.Vibrancy().Get() {
			return s.Background(s.Transparent)
		}
		return s.Attr{}
	}))
	every(c, playerIdle/2, func() {
		if a.images != nil {
			a.images.release(c.Now())
		}
	})
	ui.Effect(func() {
		a.track()
		a.refreshTray()
	})
	if a.router != nil {
		ui.Watch(func() string {
			a.track()
			return a.router.Location()
		}, func(_, _ string) {
			a.follow()
		})
	}

	mainPane := func() {
		main := ui.Column().Key("main").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.C.Surface))
		if a.router == nil {
			main.Children(func() { a.main() })
		} else {
			main.Children(func() {
				a.router.View(func(r *ui.Route) {
					r.Title(func() string {
						a.track()
						return a.routeTitle()
					})
					a.main()
				}).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		}
	}

	pagePane := func() {
		panelSplit := ui.Split(a.panelWSig, mainPane, func() {
			ui.Column().Key("panel").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.C.Panel)).Children(func() {
				ui.Show(func() bool {
					a.track()
					return a.panelShown()
				}, func() {
					a.panel()
				})
			})
		}).Second().Label(locales.ShellPanelWidth()).Collapsed(func() bool {
			a.track()
			return !a.panelShown()
		})
		panelSplit.Style(s.Width(s.Fill), s.Height(s.Fill))
		ui.Effect(func() {
			a.track()
			minW := a.panelMinW()
			panelSplit.Limits(ui.SplitLimits{FirstMin: pageMin, SecondMin: minW, SecondMax: panelMax})
		})
		panelSplit.OnChange(func() {
			minW := ui.Untrack(a.panelMinW)
			a.panelW = min(max(a.panelWSig.Peek(), minW), panelMax)
			a.saveWidthsSoon()
			a.touch()
		})
	}

	ui.Show(func() bool {
		a.track()
		return a.preview != nil
	}, func() {
		a.previewView()
	}, func() {
		sidebarSplit := ui.Split(a.sidebarWSig, func() {
			ui.Column().Key("sidebar").Style(
				s.Width(s.Fill), s.Height(s.Fill),
				s.Dynamic(func() s.Attr {
					if opaqueSidebar() {
						return s.Background(theme.Of().Sidebar)
					}
					return s.Attr{}
				}),
			).Children(func() {
				ui.Show(func() bool {
					a.track()
					return a.settings.SidebarOpen
				}, func() {
					a.sidebar()
				})
			})
		}, pagePane).Label(locales.ShellSidebarWidth()).Collapsed(func() bool {
			a.track()
			return !a.settings.SidebarOpen
		})
		sidebarSplit.Style(s.Width(s.Fill), s.Height(s.Fill))
		ui.Effect(func() {
			a.track()
			keep := float32(pageMin)
			if a.panelShown() {
				keep += a.panelMinW() + 1
			}
			sidebarSplit.Limits(ui.SplitLimits{FirstMin: sidebarMin, FirstMax: sidebarMax, SecondMin: keep})
		})
		sidebarSplit.OnChange(func() {
			a.sidebarW = min(max(a.sidebarWSig.Peek(), sidebarMin), sidebarMax)
			a.saveWidthsSoon()
			a.touch()
		})
	})

	ui.DynamicOn(func() *mygo.WebView {
		a.track()
		return a.recView()
	}, func(v *mygo.WebView) {
		if v != nil {
			ui.WebView(v).Key("rec-capture").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(1), s.Height(1), s.Opacity(0.01)).PassThrough(true)
		}
	})
	a.dialogs.view(a)
	a.replaceNotesAlert()
	a.settingsDialog()
	a.signInAlert()
	a.signOutAlert()
	a.toastView()
}

const headerHeight = 46

const (
	sidebarMin, sidebarMax = 200, 420
	panelMin, panelMax     = 280, 640
	pageMin                = 320
	windowMinW             = sidebarMin + panelMin + pageMin + 2
)

func (a *App) sidebarWidth() float32 {
	a.track()
	c := ui.Current()
	w := c.Size().Get().Width
	sw := a.sidebarWSig.Get()
	if a.sidebarW > 0 {
		sw = a.sidebarW
	}
	keep := float32(pageMin)
	if a.panelShown() {
		keep += a.panelMinW() + 1
	}
	return max(min(sw, w-keep-1), sidebarMin)
}

func (a *App) panelWidth() float32 {
	a.track()
	pw := a.panelWSig.Get()
	if a.panelW > 0 {
		pw = a.panelW
	}
	return max(min(pw, a.pageRoom()-pageMin-1), a.panelMinW())
}

const panelTopPadL, panelTopPadR = 12, 10

func (a *App) panelMinW() float32 {
	a.track()
	c := ui.Current()
	top := panelTopPadL + a.panelTabsW + c.TitleBar().Get().Right + panelTopPadR
	return min(max(panelMin, top), panelMax)
}

func (a *App) saveWidthsSoon() {
	if a.widthsTimer != nil {
		a.widthsTimer.Stop()
	}
	a.widthsTimer = a.later(400*time.Millisecond, func() {
		a.settings.SidebarWidth = a.sidebarW
		a.settings.PanelWidth = a.panelW
		a.saveSettings()
	})
}

func (a *App) panelShown() bool {
	return a.panelOpen && a.route.Kind != "signin"
}

func (a *App) pageRoom() float32 {
	a.track()
	c := ui.Current()
	w := c.Size().Get().Width
	if a.settings.SidebarOpen {
		w -= a.sidebarWidth() + 1
	}
	return w
}

func (a *App) contentWidth() float32 {
	a.track()
	w := a.pageRoom()
	if a.panelShown() {
		w -= a.panelWidth() + 1
	}
	return max(min(w-2*pagePadX, pageMaxWidth), 280)
}

type mainRouteKey struct {
	kind   string
	id     string
	pageOK bool
}

func (a *App) main() {
	a.mountUI()
	ui.DynamicOn(func() mainRouteKey {
		a.track()
		k := mainRouteKey{kind: a.route.Kind, id: a.route.ID}
		if k.kind == "page" {
			k.pageOK = a.page != nil && a.page.id == k.id && a.pageByID(k.id) != nil
		}
		return k
	}, func(k mainRouteKey) {
		switch k.kind {
		case "page":
			if k.pageOK && a.page != nil {
				a.pageView()
				return
			}
		case "day":
			a.dayView()
			return
		case "signin":
			a.signInView()
			return
		case "bin":
			a.binView()
			return
		}
		a.homeView()
	})
}

func (a *App) titleBar(fn func()) {
	a.mountUI()
	c := ui.Current()
	ui.Row().Key("titlebar").Style(
		s.Gap(4), s.Align(s.Center), s.BorderColor(theme.C.Divider), s.BorderWidth(0, 0, 1, 0),
		s.Dynamic(func() s.Attr {
			a.track()
			bar := c.TitleBar().Get()
			left, right := float32(12), float32(12)
			if !a.settings.SidebarOpen {
				left = bar.Left + 12
			}
			if !a.panelShown() {
				right = bar.Right + 12
			}
			return s.Of(s.Height(max(bar.Height, headerHeight)), s.Padding(0, right, 0, left))
		}),
	).DragWindow().Children(func() {
		tools(func() {
			ui.Show(func() bool {
				a.track()
				return !a.settings.SidebarOpen
			}, func() {
				iconButton("show-sidebar", "panel-left", locales.ShellShowSidebar()).OnClick(func() {
					a.toggleSidebar()
				})
			})
			if a.router != nil {
				back, forward := locales.ShellHistoryBack(), locales.ShellHistoryForward()
				ui.BackButton(a.router).Label(back).Tooltip(back)
				ui.ForwardButton(a.router).Label(forward).Tooltip(forward)
			}
		})
		fn()
	})
}

func (a *App) homeView() {
	a.mountUI()
	a.titleBar(func() {
		ui.Spacer()
		tools(func() {
			ui.Show(func() bool {
				a.track()
				return a.rec != nil && !a.rec.Active()
			}, func() {
				iconButton("record", "record", locales.TrayNewRecording()).OnClick(func() {
					a.newRecordingPage()
				})
			})
			a.panelToggle()
		})
	})
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(14)).Children(func() {
		ui.Icon(theme.Icon("file-text")).Style(s.FontSize(36), s.TextColor(theme.C.ChartMuted))
		ui.Text(locales.ShellNoPageOpen()).Style(s.FontSize(18), s.FontWeight(650), s.TextColor(theme.C.Text))
		ui.Text(locales.ShellNoPageHint()).Style(s.TextColor(theme.C.TextMuted), s.Balance(true))
		ui.Row().Style(s.Gap(8)).Children(func() {
			primary("new", "plus", locales.ShellNewPage()).OnClick(func() {
				a.newPage("", "")
			})
			button("ask-agent", "sparkles", locales.ShellAskAgent()).OnClick(func() {
				a.openWorkspace()
			})
		})
	})
}

func (a *App) toastView() {
	a.mountUI()
	c := ui.Current()
	ui.Watch(func() uint64 {
		a.ensureUI()
		return a.toastSig.Get()
	}, func(_, _ uint64) {
		toasts := a.toasts
		a.toasts = nil
		for _, t := range toasts {
			if t.action != "" {
				c.AddToast(ui.Toast{Title: t.text, Timeout: actionToastTime, Action: t.action, OnAction: t.fn})
			} else {
				c.Toast(t.text)
			}
		}
	})
}

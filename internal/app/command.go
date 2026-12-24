package app

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/cli"
	"leaflet/internal/theme"
	"leaflet/locales"
)

type commandStatus struct {
	supported        bool
	installed, other bool
	taken            string
	newTerminal      bool
}

type commandUI struct {
	status         commandStatus
	checked        time.Time
	checking       bool
	busy, removing bool
}

func commandName() string { return cli.CommandName(mygo.App.Name()) }

func (a *App) commandSettings(exe string, moved bool) {
	a.mountUI()
	st := &a.external.command
	if !st.checking && !st.busy && time.Since(st.checked) > 3*time.Second {
		a.checkCommand(exe)
	}
	ui.Show(func() bool {
		a.track()
		return st.status.supported
	}, func() {
		name := commandName()
		label(locales.ExternalCommandLine())
		card("command", func() {
			statusInfo := func() (icon, text string, color style.Color) {
				a.track()
				pal := theme.Of()
				s := st.status
				icon, text, color = "", locales.ExternalCommandDesc(), pal.TextMuted
				switch {
				case s.taken != "":
					icon, text, color = "circle-alert", locales.ExternalCommandTaken(s.taken), pal.WarnText
				case s.other:
					icon, text, color = "circle-alert", locales.ExternalCommandOther(), pal.WarnText
				case s.installed && s.newTerminal:
					icon, text, color = "check", locales.ExternalCommandOnPath(name), pal.OkText
				case s.installed:
					icon, text, color = "check", locales.ExternalCommandInstalled(name), pal.OkText
				}
				return icon, text, color
			}
			ui.Row().Style(style.Padding(12, 16), style.Gap(16), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
					ui.Text(locales.ExternalCommandTitle(name)).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(theme.C.Text))
					ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
						ui.DynamicOn(func() string {
							ic, _, _ := statusInfo()
							return ic
						}, func(ic string) {
							if ic != "" {
								ui.Icon(theme.Icon(ic)).Style(style.FontSize(13), style.TextColor(func() style.Color {
									_, _, c := statusInfo()
									return c
								}))
							}
						})
						ui.Text(func() string {
							_, txt, _ := statusInfo()
							return txt
						}).Style(style.FontSize(12), style.TextColor(func() style.Color {
							_, _, c := statusInfo()
							return c
						}))
					})
				})
				type actionKey struct {
					busy, removing, installed, other, hasTaken bool
				}
				ui.DynamicOn(func() actionKey {
					a.track()
					s := st.status
					return actionKey{st.busy, st.removing, s.installed, s.other, s.taken != ""}
				}, func(k actionKey) {
					switch {
					case k.busy:
						lbl := locales.ExternalCommandInstalling()
						if k.removing {
							lbl = locales.ExternalCommandRemoving()
						}
						ui.Button("").Key("busy").Label(lbl).Disabled(true).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Spinner().Style(style.Width(13), style.Height(13))
								ui.Text(lbl).Style(style.SingleLine(true))
							})
						})
					case k.installed && !k.other:
						button("remove", "", locales.ExternalCommandRemove()).OnClick(func() {
							a.changeCommand(exe, true)
						})
					case k.hasTaken:
					default:
						lbl := locales.ExternalCommandInstall()
						if k.other {
							lbl = locales.ExternalUpdate()
						}
						primary("install", "", lbl).Disabled(moved).OnClick(func() {
							a.changeCommand(exe, false)
						})
					}
				})
			})
		})
	})
}

var commandExts = []string{".com", ".exe", ".bat", ".cmd"}

func onPath(s commandStatus, dirs []string, name, exe, bin string, same func(d, bin string) bool, isFile func(string) bool) commandStatus {
	for _, d := range dirs {
		if same(d, bin) {
			break
		}
		for _, ext := range commandExts {
			f := filepath.Join(d, name+ext)
			switch {
			case !isFile(f):
				continue
			case isCopyBin(d, name, exe, isFile):
				s.other = true
			default:
				s.taken = f
			}
			return s
		}
	}
	return s
}

func isCopyBin(d, name, exe string, isFile func(string) bool) bool {
	return strings.EqualFold(filepath.Base(d), "bin") && isFile(filepath.Join(d, name+".exe")) &&
		isFile(filepath.Join(filepath.Dir(d), filepath.Base(exe)))
}

func (a *App) checkCommand(exe string) {
	a.external.command.checking = true
	name := commandName()
	go func() {
		s := commandState(name, exe)
		a.update(func() {
			st := &a.external.command
			st.status, st.checked, st.checking = s, time.Now(), false
		})
	}()
}

func (a *App) changeCommand(exe string, remove bool) {
	st := &a.external.command
	st.busy, st.removing = true, remove
	if a.revSig != nil {
		a.touch()
	}
	name := commandName()
	prompt := locales.ExternalCommandPrompt(name)
	go func() {
		var err error
		if remove {
			err = removeCommand(name, exe, prompt)
		} else {
			err = installCommand(name, exe, prompt)
		}
		s := commandState(name, exe)
		a.update(func() {
			st.busy, st.status, st.checked = false, s, time.Now()
			switch {
			case err != nil && remove:
				a.toast(locales.ExternalCommandRemoveFailed(name, err.Error()))
			case err != nil:
				a.toast(locales.ExternalCommandFailed(name, err.Error()))
			}
		})
	}()
}

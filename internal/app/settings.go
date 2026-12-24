package app

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/agents"
	"leaflet/internal/agents/endpoint"
	"leaflet/internal/core"
	"leaflet/internal/export"
	"leaflet/internal/icloud"
	"leaflet/internal/store"
	"leaflet/internal/supabaseapi"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func settingsSections() []struct{ id, icon, label string } {
	return []struct{ id, icon, label string }{
		{"account", "user", locales.SettingsSectionAccount()},
		{"general", "settings", locales.SettingsSectionGeneral()},
		{"appearance", "palette", locales.SettingsSectionAppearance()},
		{"providers", "sparkles", locales.SettingsSectionProviders()},
		{"external", "bot", locales.SettingsSectionExternal()},
		{"speech", "mic", locales.SettingsSectionSpeech()},
		{"offline", "refresh-cw", locales.SettingsSectionOffline()},
	}
}

func (a *App) settingsNav() ui.Element {
	a.ensureMountedUI()
	secSig := bindPtr(a, &a.settingsSection)
	return ui.Sidebar(secSig, func() {
		for _, s := range settingsSections() {
			ui.SidebarItem(s.id, theme.Icon(s.icon), s.label)
		}
	}).Key("settings-nav").
		Style(style.Width(settingsNavW), style.BorderColor(theme.C.Divider), style.BorderWidth(0, 1, 0, 0)).Label(locales.SettingsTitle())
}

const settingsNavW, settingsPadX = 200, 28

func settingsSize() (w, h float32) {
	c := ui.Current()
	sz := c.Size().Get()
	ww, wh := sz.Width, sz.Height
	return max(min(880, ww-64), 320), max(min(640, wh*0.86), 240)
}

func (a *App) settingsDialog() {
	a.ensureMountedUI()
	dialogOnClose(&a.settingsOpen, func() float32 {
		w, _ := settingsSize()
		return w
	}, a.closeSettings, func() {
		ui.OnCleanup(func() {
			if !a.settingsOpen {
				a.closeSettings()
			}
		})
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
			a.settingsNav().Style(style.Height(style.Fill)).AutoFocus()
			ui.Column().Style(style.Grow(1), style.Shrink(1)).Children(func() {
				ui.Row().Style(
					style.Padding(14, 14, 10, settingsPadX), style.Gap(12), style.Align(style.Center),
					style.BorderColor(theme.C.Divider), style.BorderWidth(0, 0, 1, 0),
				).Children(func() {
					ui.Text(locales.SettingsTitle()).Style(style.FontSize(15), style.FontWeight(650), style.TextColor(theme.C.Text), style.Grow(1))
					tools(func() {
						iconButton("close", "x", locales.CommonClose()).OnClick(func() {
							a.closeSettings()
						})
					})
				})
				a.settingsBody()
			})
		})
	}, style.Dynamic(func() style.Attr {
		_, h := settingsSize()
		return style.Height(h)
	}))
}

func (a *App) settingsBody() {
	a.ensureMountedUI()
	ui.DynamicOn(func() string {
		a.track()
		return a.settingsSection
	}, func(sec string) {
		ui.ScrollView().Key("settings:" + sec).Style(style.Grow(1)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(24, settingsPadX, 40)).Children(func() {
				ui.Column().Style(style.Width(a.settingsWidth), style.Gap(18)).Children(func() {
					switch sec {
					case "general":
						a.generalSettings()
					case "appearance":
						a.appearanceSettings()
					case "providers":
						a.modelsSettings()
					case "external":
						a.externalSettings()
					case "speech":
						a.speechSettings()
					case "offline":
						a.offlineSettings()
					default:
						a.accountSettings()
					}
				})
			})
		})
	})
}

func (a *App) settingsWidth() float32 {
	w, _ := settingsSize()
	return max(min(w-settingsNavW-1-2*settingsPadX, 640), 200)
}

func heading(title, desc string) {
	headingWith(title, desc, nil)
}

func headingWith(title, desc string, action func()) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Start)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(4)).Children(func() {
			ui.Text(title).Style(style.FontSize(22), style.FontWeight(700), style.TextColor(theme.C.Text))
			if desc != "" {
				ui.Text(desc).Style(style.FontSize(13.5), style.TextColor(theme.C.TextMuted))
			}
		})
		if action != nil {
			action()
		}
	})
}

type accountState struct {
	name          string
	renewing      bool
	renewRun      int
	stopRenew     context.CancelFunc
	nameEdited    bool
	nameShown     bool
	shownBefore   bool
	devices       []core.Device
	devicesOf     string
	devicesLoaded bool
	loadingFor    string
	devicesErr    string
	deleteOpen    bool
	confirm       string
	busy          bool
	signingOut    bool
	unsynced      int
}

func (a *App) generalSettings() {
	a.ensureMountedUI()
	heading(locales.SettingsSectionGeneral(), locales.SettingsGeneralDesc())
	card("general", func() {
		settingRow("language", locales.SettingsLanguage(), "", true, func() {
			tags := append([]string{""}, mygo.App.Languages()...)
			selectBox("language", &a.settings.Language, tags, func(tag string) string {
				if tag == "" {
					return locales.SettingsLanguageSystem()
				}
				return i18n.Autonym(tag)
			}, 180, func(lang string) {
				a.saveSettings()
				mygo.App.SetLocale(lang)
			})
		})
		settingRow("links", locales.SettingsOpenLinks(), "", false, func() {
			key := "Ctrl"
			if runtime.GOOS == "darwin" {
				key = "⌘"
			}
			howOf := func() int {
				if a.settings.ModClickLinks {
					return 1
				}
				return 0
			}
			howSig := ui.NewSignal(howOf())
			ui.Watch(func() int {
				a.track()
				return howOf()
			}, func(v, _ int) {
				if howSig.Peek() != v {
					howSig.Set(v)
				}
			})
			ui.Segmented(howSig, locales.SettingsOpenLinksClick(), locales.SettingsOpenLinksModClick(key)).Key("links").OnChange(func() {
				want := howSig.Peek() == 1
				if want != a.settings.ModClickLinks {
					a.settings.ModClickLinks = want
					a.saveSettings()
					if a.page != nil && a.page.editor != nil {
						a.page.editor.ModClickLinks = want
						a.page.editor.Refresh()
					}
					a.touch()
				}
			})
		})
	})
}

func (a *App) appearanceSettings() {
	a.ensureMountedUI()
	heading(locales.SettingsSectionAppearance(), locales.SettingsAppearanceDesc())
	themes := []string{"system", "light", "sepia", "dark"}
	themeIdxOf := func() int {
		if i := slices.Index(themes, a.settings.Theme); i >= 0 {
			return i
		}
		return 0
	}
	card("appearance", func() {
		settingRow("theme", locales.SettingsTheme(), "", true, func() {
			themeSig := ui.NewSignal(themeIdxOf())
			ui.Watch(func() int {
				a.track()
				return themeIdxOf()
			}, func(v, _ int) {
				if themeSig.Peek() != v {
					themeSig.Set(v)
				}
			})
			ui.Segmented(themeSig, locales.SettingsSystem(), locales.SettingsThemeLight(), locales.SettingsThemeSepia(), locales.SettingsThemeDark()).Key("theme").OnChange(func() {
				idx := themeSig.Peek()
				if idx >= 0 && idx < len(themes) && themes[idx] != a.settings.Theme {
					a.settings.Theme = themes[idx]
					a.saveSettings()
					a.applyTheme()
					a.touch()
				}
			})
		})
		settingRow("accent", locales.SettingsAccent(), "", false, func() { a.accentDots() })
		settingRow("size", locales.SettingsTextSize(), "", false, func() {
			sizes := []float64{15, 17, 19, 21}
			sizeIdxOf := func() int {
				for k, v := range sizes {
					if v == a.settings.TextSize {
						return k
					}
				}
				return 1
			}
			sizeSig := ui.NewSignal(sizeIdxOf())
			ui.Watch(func() int {
				a.track()
				return sizeIdxOf()
			}, func(v, _ int) {
				if sizeSig.Peek() != v {
					sizeSig.Set(v)
				}
			})
			ui.Segmented(sizeSig, locales.SettingsTextSizeSmall(), locales.SettingsTextSizeDefault(), locales.SettingsTextSizeLarge(), locales.SettingsTextSizeLarger()).Key("size").OnChange(func() {
				idx := sizeSig.Peek()
				if idx >= 0 && idx < len(sizes) && sizes[idx] != a.settings.TextSize {
					a.settings.TextSize = sizes[idx]
					a.saveSettings()
					if a.page != nil && a.page.editor != nil {
						a.page.editor.Size = float32(a.settings.TextSize)
						a.page.editor.Refresh()
					}
					a.touch()
				}
			})
		})
	})
	label(locales.SettingsFonts())
	card("fonts", func() {
		f := &a.settings.Fonts
		a.fontRow("latin", locales.SettingsFontLatin(), &f.Latin, false, true)
		a.fontRow("chinese", locales.SettingsFontChinese(), &f.Chinese, false, false)
		a.fontRow("japanese", locales.SettingsFontJapanese(), &f.Japanese, false, false)
		a.fontRow("code", locales.SettingsFontCode(), &f.Code, true, false)
	})
}

var fontFamilies struct {
	once      sync.Once
	all, mono []string
}

func (a *App) fontRow(key, title string, family *string, mono, first bool) {
	fontFamilies.once.Do(func() {
		for _, f := range ui.FontFamilies() {
			fontFamilies.all = append(fontFamilies.all, f.Name)
			if f.Monospaced {
				fontFamilies.mono = append(fontFamilies.mono, f.Name)
			}
		}
	})
	names := fontFamilies.all
	if mono {
		names = fontFamilies.mono
	}
	settingRow(key, title, "", first, func() {
		valOf := func() string {
			if *family == "" {
				return locales.SettingsFontDefault()
			}
			return *family
		}
		chosenSig := ui.NewSignal(valOf())
		ui.Watch(func() string {
			a.track()
			return valOf()
		}, func(v, _ string) {
			if chosenSig.Peek() != v {
				chosenSig.Set(v)
			}
		})
		ui.Combobox(chosenSig, func() []string {
			return append([]string{locales.SettingsFontDefault()}, names...)
		}).Label(title).Key(key).Style(style.Width(220)).OnChange(func() {
			v := chosenSig.Peek()
			if v == locales.SettingsFontDefault() {
				v = ""
			}
			if v != *family {
				*family = v
				a.saveSettings()
				a.applyTheme()
				a.touch()
			}
		})
	})
}

func (a *App) accentDots() {
	c := ui.Current()
	ui.Row().Key("accents").Style(style.Gap(8)).Children(func() {
		dot := func(name, dotLabel string, colorFn func() style.Color) {
			isChosen := func() bool {
				a.track()
				def := "Blue"
				if c.Preferences().Accent.A > 0 {
					def = "system"
				}
				return a.settings.Accent == name || a.settings.Accent == "" && name == def
			}
			d := ui.ButtonBase().Key(name).Style(
				style.Width(20), style.Height(20), style.Radius(999),
				style.Background(colorFn),
				style.Dynamic(func() style.Attr {
					pal := theme.Of()
					if isChosen() {
						return style.Of(style.BorderWidth(2), style.BorderColor(pal.Text))
					}
					return style.Hover(style.BorderWidth(2), style.BorderColor(pal.Border))
				}),
			).Label(dotLabel).Tooltip(dotLabel)
			d.OnClick(func() {
				if !ui.Untrack(isChosen) {
					a.settings.Accent = name
					a.saveSettings()
					a.applyTheme()
					a.touch()
				}
			})
		}
		ui.Show(func() bool {
			return c.Preferences().Accent.A > 0
		}, func() {
			dot("system", locales.SettingsSystem(), func() style.Color {
				sys, _ := theme.Accent("system", c.Theme().Dark, c.Preferences().Accent)
				return sys
			})
		})
		for _, acc := range theme.Accents {
			acc := acc
			dot(acc.Name, locales.SettingsAccentName(acc.Name), func() style.Color {
				if c.Theme().Dark {
					return acc.Dark
				}
				return acc.Light
			})
		}
	})
}

// supabaseSignIn waits for the sign-in to Supabase in the browser that the
// project's update in Settings asks for.
var supabaseSignIn = func(ctx context.Context, cr *core.Core) (*supabaseapi.Client, error) {
	return cr.SignInWithSupabase(ctx, nil)
}

func (a *App) renewProject() {
	s := &a.account
	if s.renewing {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.renewRun++
	s.renewing, s.stopRenew = true, cancel
	if a.revSig != nil {
		a.touch()
	}
	run, cr := s.renewRun, a.core()
	go func() {
		defer cancel()
		wait, stop := context.WithTimeout(ctx, 5*time.Minute)
		api, err := supabaseSignIn(wait, cr)
		stop()
		if err == nil {
			setup, done := context.WithTimeout(ctx, 10*time.Minute)
			err = cr.RenewProject(setup, api)
			done()
		}
		a.update(func() {
			if s.renewRun != run {
				return
			}
			s.renewing, s.stopRenew = false, nil
			if err != nil {
				a.toast(err.Error())
				return
			}
			a.toast(locales.SettingsProjectUpdated())
		})
	}()
}

// cancelRenewal ends the project's sign-in under way: for its Cancel, as
// Settings closes and as the account is left. The browser's sign-in, which
// may never come back, and the project's update are no longer waited for,
// and what they come to is dropped.
func (s *accountState) cancelRenewal() {
	if s.stopRenew != nil {
		s.stopRenew()
	}
	s.renewRun++
	s.renewing, s.stopRenew = false, nil
}

func (a *App) accountSettings() {
	a.ensureMountedUI()
	s := &a.account
	if !s.nameEdited {
		s.name = a.session.DisplayName
	}
	s.nameShown, s.shownBefore = true, true
	ui.Watch(func() string {
		a.track()
		return a.session.DisplayName
	}, func(displayName, _ string) {
		if !s.nameEdited && s.name != displayName {
			s.name = displayName
			a.touch()
		}
	})
	var loadedOnMount bool
	ui.Watch(func() string {
		a.track()
		if !a.session.SignedIn {
			return ""
		}
		return a.session.UserID
	}, func(uid, _ string) {
		if uid == "" {
			return
		}
		if !loadedOnMount || s.devicesOf != uid {
			loadedOnMount = true
			a.loadDevices()
		}
	})
	ui.OnCleanup(func() {
		s.nameShown, s.shownBefore = false, false
		if s.nameEdited {
			a.saveName(s.name)
			s.nameEdited = false
		}
	})

	heading(locales.SettingsSectionAccount(), locales.SettingsAccountDesc())
	card("profile", func() {
		settingRow("name", locales.SettingsName(), locales.SettingsNameDesc(), true, func() {
			commitName := func() {
				if s.nameEdited {
					a.saveName(s.name)
					s.nameEdited = false
					a.touch()
				}
			}
			in := field("name", &s.name, locales.SettingsYourName(), func(string) {
				s.nameEdited = true
			}).OnSubmit(commitName)
			in.Style(style.Width(220)).OnFocus(func(focused bool) {
				if !focused {
					commitName()
				}
			})
			ui.Watch(func() bool {
				a.track()
				return s.nameEdited && !in.Focused()
			}, func(ready, _ bool) {
				if ready {
					commitName()
				}
			})
		})
		ui.Show(func() bool {
			a.track()
			return a.hasServer()
		}, func() {
			titleFn := func() string {
				a.track()
				if a.session.SignedIn {
					return locales.SettingsSignedIn()
				}
				return locales.SettingsSync()
			}
			descFn := func() string {
				a.track()
				if a.session.SignedIn {
					project := a.backend.Project()
					if project.Ref != "" {
						return locales.SettingsSignedInProject(a.session.Email, project.Name)
					}
					return a.session.Email
				}
				return locales.SettingsSyncDesc()
			}
			settingRow("email", titleFn, descFn, false, func() {
				ui.Show(func() bool {
					a.track()
					return a.session.SignedIn && a.backend != nil && a.backend.Project().Ref != ""
				}, func() {
					iconButton("dashboard", "external-link", locales.SettingsOpenSupabase()).OnClick(func() {
						ref := a.backend.Project().Ref
						if ref != "" {
							u := dashboardURL(ref)
							go func() { _ = mygo.Shell.OpenExternal(u) }()
						}
					})
				})
				ui.Show(func() bool {
					a.track()
					return a.session.SignedIn
				}, func() {
					button("signout", "log-out", locales.CommonSignOut()).Disabled(func() bool {
						a.track()
						return s.signingOut
					}).OnClick(func() {
						a.signOut()
					})
				}, func() {
					ui.Show(func() bool {
						a.track()
						return a.hasServer()
					}, func() {
						a.signInButton()
					})
				})
			})
			ui.Show(func() bool {
				a.track()
				return a.session.SignedIn && (s.renewing || a.core().ProjectNeedsSignIn())
			}, func() {
				settingRow("project", locales.SettingsProjectSignIn(), locales.SettingsProjectSignInDesc(), false, func() {
					ui.Show(func() bool {
						a.track()
						return s.renewing
					}, func() {
						button("cancel-renew", "", locales.CommonCancel()).OnClick(func() {
							s.cancelRenewal()
							a.touch()
						})
					})
					renewLabel := func() string {
						a.track()
						if s.renewing {
							return locales.SettingsProjectSigningIn()
						}
						return locales.CommonSignIn()
					}
					primary("renew", "", renewLabel).Disabled(func() bool {
						a.track()
						return s.renewing
					}).OnClick(func() {
						a.renewProject()
					})
				})
			})
		})
	})

	ui.Show(func() bool {
		a.track()
		return a.session.SignedIn
	}, func() {
		label(locales.SettingsDevices())
		card("devices", func() {
			ui.Dynamic(func() {
				a.track()
				switch {
				case s.devicesErr != "":
					settingRow("failed", locales.SettingsDevicesFailed(s.devicesErr), "", true, func() {
						button("retry", "refresh-cw", locales.CommonRetry()).OnClick(func() {
							s.devicesErr = ""
							a.loadDevices()
							a.touch()
						})
					})
					return
				case !s.devicesLoaded:
					settingRow("loading", locales.SettingsDevicesLoading(), "", true, nil)
				case len(s.devices) == 0:
					settingRow("none", locales.SettingsDevicesNone(), "", true, nil)
				}
				for i, d := range s.devices {
					d := d
					desc := locales.SettingsDeviceLastActive(humanTime(d.LastActive))
					if d.This {
						desc = locales.SettingsDeviceThis()
					}
					if d.Revoked {
						desc = locales.SettingsDeviceSignedOut()
					}
					settingRow("dev:"+d.ID, d.Name, desc, i == 0, func() {
						if !d.This && !d.Revoked {
							button("revoke", "", locales.CommonSignOut()).OnClick(func() {
								a.revokeDevice(d.ID)
							})
						}
					})
				}
			})
		})
	})

	label(locales.SettingsYourData())
	card("data", func() {
		settingRow("export", locales.SettingsExportAll(), locales.SettingsExportAllDesc(), true, func() {
			button("export", "download", locales.SettingsExportButton()).OnClick(func() {
				a.exportAll()
			})
		})
		ui.Show(func() bool {
			a.track()
			return a.session.SignedIn
		}, func() {
			settingRow("delete", locales.SettingsDeleteAccount(), locales.SettingsDeleteAccountDesc(), false, func() {
				danger("delete", locales.SettingsDeleteButton()).OnClick(func() {
					s.deleteOpen, s.confirm = true, ""
					a.touch()
				})
			})
		})
	})
	a.deleteAccountDialog()
}

func (a *App) deleteAccountDialog() {
	a.ensureMountedUI()
	s := &a.account
	dialog(&s.deleteOpen, 420, func() {
		dialogHeader(locales.SettingsDeleteAccountTitle(), locales.SettingsCannotUndo(), &s.deleteOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(12)).Children(func() {
			ui.Text(locales.SettingsTypeDelete()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
			ready := func() bool {
				return strings.TrimSpace(s.confirm) == "DELETE" && !s.busy
			}
			submit := func() {
				if ready() {
					a.deleteAccount()
				}
			}
			in := field("confirm", &s.confirm, "DELETE").OnSubmit(submit)
			in.Disabled(func() bool {
				a.track()
				return s.busy
			}).AutoFocus()
			ui.Row().Style(style.Justify(style.End), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Show(func() bool {
					a.track()
					return s.busy
				}, func() {
					ui.Spinner().Style(style.Width(14), style.Height(14))
				})
				button("cancel", "", locales.CommonCancel()).Disabled(func() bool {
					a.track()
					return s.busy
				}).OnClick(func() {
					s.deleteOpen = false
					a.touch()
				})
				btnLabel := func() string {
					a.track()
					if s.busy {
						return locales.SettingsDeletingAccount()
					}
					return locales.SettingsDeleteAccount()
				}
				danger("go", btnLabel).Disabled(func() bool {
					a.track()
					return !ready()
				}).OnClick(submit)
			})
		})
	})
}

func (a *App) deleteAccount() {
	s := &a.account
	s.busy = true
	if a.revSig != nil {
		a.touch()
	}
	c := a.core()
	var err error
	a.offMain(func() { err = c.DeleteAccount() }, func() {
		s.busy = false
		if err != nil {
			a.toast(err.Error())
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		s.deleteOpen = false
		a.leave(a.st.ForgetAll, false)
		a.toast(locales.SettingsAccountDeleted())
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) signOutAlert() {
	a.ensureMountedUI()
	s := &a.account
	confirmAlert(
		func() bool { return s.unsynced > 0 },
		func() string { return locales.SettingsSignOutAnyway() },
		func() string {
			a.track()
			return locales.SettingsSignOutUnsynced(s.unsynced)
		},
		locales.CommonSignOut(),
		func() {
			s.unsynced = 0
			a.leave(a.st.ForgetAccount, false)
		},
		func() {
			s.unsynced = 0
		},
	)
}

func (a *App) keepName() {
	s := &a.account
	if s.nameEdited && !s.nameShown {
		a.saveName(s.name)
		s.nameEdited = false
	}
}

func (a *App) saveName(name string) {
	c := a.core()
	changed, err := c.SetDisplayName(name)
	if err != nil {
		a.account.name = a.session.DisplayName
		a.toast(err.Error())
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	if !changed {
		return
	}
	a.session = a.st.Session()
	if a.revSig != nil {
		a.touch()
	}
	go func() {
		if err := c.SendDisplayName(); err != nil {
			a.update(func() { a.toast(err.Error()) })
		}
	}()
}

func (a *App) loadDevices() {
	s := &a.account
	user := a.session.UserID
	if s.devicesOf != user {
		s.devices, s.devicesOf, s.devicesLoaded, s.devicesErr = nil, user, false, ""
	}
	if s.loadingFor == user {
		return
	}
	s.loadingFor = user
	c := a.core()
	var devices []core.Device
	var err error
	a.offMain(func() { devices, err = c.Devices() }, func() {
		if s.loadingFor == user {
			s.loadingFor = ""
		}
		if s.devicesOf != user {
			return
		}
		if err != nil {
			s.devicesErr = err.Error()
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		s.devices, s.devicesLoaded, s.devicesErr = devices, true, ""
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) revokeDevice(id string) {
	c := a.core()
	var err error
	a.offMain(func() { err = c.SignOutDevice(id) }, func() {
		if err != nil {
			a.toast(err.Error())
			return
		}
		a.loadDevices()
	})
}

func (a *App) exportAll() {
	if !a.flush() {
		return
	}
	folders, files, kept := slices.Clone(a.folders), slices.Clone(a.files), a.keeper()
	go func() {
		path, _ := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: locales.SettingsExportAll(), DefaultPath: locales.SettingsExportFileName()})
		if path == "" {
			return
		}
		report, err := a.writeExport(path, kept, folders, files)
		a.update(func() { a.exported(path, report, err) })
	}()
}

func (a *App) exported(path string, report export.Report, err error) {
	switch {
	case err != nil:
		a.toast(locales.SettingsExportFailed(err.Error()))
		return
	case report.Missing > 0:
		a.toast(locales.SettingsExportedMissing(report.Missing, filepath.Base(path)))
	default:
		a.toast(locales.SettingsExported(filepath.Base(path)))
	}
	if report.Stale > 0 {
		a.toast(locales.SettingsExportedStale(report.Stale))
	}
}

func (a *App) signOut() {
	if !a.flush() {
		return
	}
	a.account.signingOut = true
	if a.revSig != nil {
		a.touch()
	}
	go func() {
		_ = a.sync.Drain()
		a.update(func() {
			a.account.signingOut = false
			a.leave(a.st.ForgetSyncedAccount, true)
		})
	}()
}

func (a *App) leave(clear func() error, synced bool) {
	if !a.flush() && synced {
		return
	}
	// The project's sign-in under way is of the account leaving.
	a.account.cancelRenewal()
	a.leaving = true
	a.pageEditable()
	if a.revSig != nil {
		a.touch()
	}
	c := a.core()
	go func() {
		unsynced, err := c.Leave(clear, synced)
		a.update(func() {
			a.leaving = false
			a.pageEditable()
			if unsynced > 0 {
				a.account.unsynced = unsynced
				return
			}
			// The pictures of the account's pages go with them.
			a.images.clear()
			a.resetWatch()
			if err != nil {
				a.toast(locales.SettingsRemovePagesFailed(err.Error()))
			}
			if _, err := a.st.LoadSession(nil); err != nil {
				a.toast(err.Error())
			}
			if _, kept := a.st.Value("settings"); !kept {
				was := a.settings
				a.settings = a.st.Settings()
				a.sidebarW, a.panelW = a.settings.SidebarWidth, a.settings.PanelWidth
				if a.settings.Theme != was.Theme || a.settings.Accent != was.Accent || a.settings.Fonts != was.Fonts {
					a.applyTheme()
				}
				if a.settings.Language != was.Language {
					mygo.App.SetLocale(a.settings.Language)
				}
				if a.page != nil && a.page.editor != nil {
					if a.settings.TextSize != was.TextSize || a.settings.ModClickLinks != was.ModClickLinks {
						a.page.editor.Size = float32(a.settings.TextSize)
						a.page.editor.ModClickLinks = a.settings.ModClickLinks
						a.page.editor.Refresh()
					}
				}
			}
			a.session = a.st.Session()
			delete(a.drafts, agents.WorkspaceID)
			s := &a.account
			s.devices, s.devicesOf, s.devicesLoaded, s.devicesErr, s.nameEdited = nil, "", false, "", false
		})
	}()
}

type providerForm struct {
	open                    bool
	id                      string
	preset                  string
	name                    string
	baseURL                 string
	apiKey                  string
	model                   string
	models                  []string
	custom                  bool
	tools                   *bool
	fetching                bool
	fetchedAt               string
	testing                 bool
	result                  string
	resultOK                bool
	saving                  bool
	errorText               string
	confirmRemove, removing bool
	signingIn               bool
	stopSignIn              context.CancelFunc
	chatgpt                 *agents.ChatGPT
	email                   string
	keyTimer                *time.Timer
	reading                 bool
	keptKey, keptURL        string
	keyTyped                bool
	gen                     int
}

func (a *App) openForm(f providerForm) {
	a.form.end()
	a.formGen++
	f.gen = a.formGen
	a.form = f
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) formIs(gen int) bool { return a.form.open && a.form.gen == gen }

// end stops what a form left running: its sign-in, and the models it
// would list once the key or the address stopped changing.
func (f *providerForm) end() {
	f.cancelSignIn()
	if f.keyTimer != nil {
		f.keyTimer.Stop()
		f.keyTimer = nil
	}
}

func (f *providerForm) cancelSignIn() {
	if f.stopSignIn != nil {
		f.stopSignIn()
		f.stopSignIn = nil
	}
}

func (a *App) modelsSettings() {
	a.ensureMountedUI()
	headingWith(locales.SettingsSectionProviders(), locales.SettingsProvidersDesc(), func() {
		add := primary("add", "plus", locales.SettingsAddProvider())
		add.Menu(func(m *ui.Menu) {
			signedIn := false
			for _, p := range a.providers {
				signedIn = signedIn || p.AuthKind == "account"
			}
			group := ""
			for _, p := range agents.Presets {
				p := p
				if p.Auth == "account" && signedIn {
					continue
				}
				if p.Group != group {
					if group != "" {
						m.Separator()
					}
					group = p.Group
				}
				itemLabel := p.Name
				if p.Auth == "account" {
					itemLabel = locales.SettingsSignInWith(p.Name)
				}
				m.Item(itemLabel).OnClick(func() {
					a.newProvider(p)
				})
			}
		})
	})
	card("providers", func() {
		ui.Dynamic(func() {
			a.track()
			if len(a.providers) == 0 {
				settingRow("none", locales.SettingsNoProviders(), locales.SettingsNoProvidersDesc(), true, nil)
				return
			}
			for i, p := range a.providers {
				i, p := i, p
				where := locales.SettingsProviderCloud()
				switch {
				case p.AuthKind == "account":
					where = locales.SettingsProviderPlan()
					if g := a.chatgptOf(p.ID); g != nil && g.Account().Email != "" {
						where = locales.SettingsProviderPlanEmail(g.Account().Email)
					}
				case (agents.Option{Provider: p}).Offline():
					where = locales.SettingsProviderLocal(p.BaseURL)
				}
				if p.SupportsTools != nil && !*p.SupportsTools && p.AuthKind != "account" {
					where = locales.SettingsProviderChatOnly(where)
				}
				row := ui.ButtonBase().Key("p:"+p.ID).Style(
					style.Justify(style.Start),
					style.Dynamic(func() style.Attr {
						pal := theme.Of()
						if i > 0 {
							return style.Of(
								style.BorderWidth(1, 0, 0, 0),
								style.BorderColor(pal.Divider),
								style.Hover(style.Background(pal.Hover)),
							)
						}
						return style.Hover(style.Background(pal.Hover))
					}),
				).Label(locales.SettingsProviderEdit(p.Name))
				row.Children(func() {
					settingRow("row", p.Name+" · "+p.DefaultModel, where, true, func() {
						ui.Icon(theme.Icon("chevron-right")).Style(style.FontSize(14), style.TextColor(theme.C.TextMuted))
					})
				})
				row.OnClick(func() {
					a.editProvider(&p)
				})
			}
		})
		ui.Show(func() bool {
			a.track()
			return len(a.providers) > 0
		}, func() {
			settingRow("cross", locales.SettingsReadOtherPages(), locales.SettingsReadOtherPagesDesc(), false, func() {
				toggleSwitch("cross", locales.SettingsReadOtherPages(), &a.settings.AgentsReadOtherPages, func(bool) {
					a.saveSettings()
				})
			})
			settingRow("web", locales.SettingsUseWeb(), locales.SettingsUseWebDesc(), false, func() {
				toggleSwitch("web", locales.SettingsUseWeb(), &a.settings.AgentsUseWeb, func(bool) {
					a.saveSettings()
				})
			})
		})
	})
	a.providerDialog()
	a.removeAlert()
}

func (a *App) newProvider(p agents.Preset) {
	a.openForm(providerForm{open: true, preset: p.ID, name: p.Name, baseURL: p.BaseURL, models: p.Suggested})
	if len(p.Suggested) > 0 {
		a.form.model = p.Suggested[0]
	}
	if p.Auth == "none" {
		a.fetchModels()
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) editProvider(p *store.Provider) {
	a.openForm(providerForm{open: true, id: p.ID, preset: p.Preset, name: p.Name, baseURL: p.BaseURL, model: p.DefaultModel,
		models: agents.Models(*p), tools: p.SupportsTools, reading: true})
	id, base, gen := p.ID, p.BaseURL, a.form.gen
	local, account := p.AuthKind != "account", p.AuthKind == "account"
	var key string
	var g *agents.ChatGPT
	a.offMain(func() {
		if local {
			key = agents.LocalKey(id)
		}
		if account {
			g, _ = a.hub.ChatGPT(id)
		}
	}, func() {
		if !a.formIs(gen) {
			return
		}
		a.form.reading = false
		a.form.keptKey, a.form.keptURL = key, base
		a.keyFollowsAddress()
		if g != nil && a.form.chatgpt == nil {
			a.form.chatgpt, a.form.email = g, g.Account().Email
		}
		a.fetchModels()
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) keyFollowsAddress() {
	f := &a.form
	if f.keptKey == "" || f.keyTyped {
		return
	}
	f.apiKey = ""
	if endpoint.SameOrigin(f.keptURL, f.baseURL) {
		f.apiKey = f.keptKey
	}
}

func (a *App) chatgptOf(id string) *agents.ChatGPT {
	if g := a.hub.KnownChatGPT(id); g != nil {
		return g
	}
	if !a.chatgptRead[id] {
		if a.chatgptRead == nil {
			a.chatgptRead = map[string]bool{}
		}
		a.chatgptRead[id] = true
		a.offMain(func() { _, _ = a.hub.ChatGPT(id) }, func() {})
	}
	return nil
}

func (a *App) providerDialog() {
	a.ensureMountedUI()
	dialogOnClose(&a.form.open, func() float32 { return 500 }, func() {
		a.form.end()
	}, func() {
		ui.OnCleanup(func() {
			if !a.form.open {
				a.form.end()
			}
		})
		ui.DynamicOn(func() int {
			a.track()
			return a.form.gen
		}, func(int) {
			preset := agents.PresetByID(a.form.preset)
			account := preset.Auth == "account"
			local := preset.Local
			title := func() string {
				a.track()
				if a.form.id != "" {
					return locales.SettingsProviderEdit(a.form.name)
				}
				return locales.SettingsConnectProvider(preset.Name)
			}
			desc := locales.SettingsProviderDescDevice()
			switch {
			case account:
				desc = locales.SettingsProviderDescAccount()
			case local:
				desc = locales.SettingsProviderDescLocal()
			}
			if preset.ID == "claude" {
				desc = locales.SettingsProviderClaudeNote(desc)
			}
			dialogHeader(title, desc, &a.form.open)
			ui.Column().Style(style.Padding(0, 20, 20), style.Gap(12)).Children(func() {
				if account {
					a.chatgptRow()
				} else {
					ui.Field(locales.SettingsName(), func() { field("name", &a.form.name, preset.Name) })
					ui.Field(locales.SettingsBaseURL(), func() {
						ph := preset.Placeholder
						if ph == "" {
							ph = preset.BaseURL
						}
						field("url", &a.form.baseURL, ph, func(string) {
							a.keyFollowsAddress()
							a.fetchModelsSoon()
						})
					})
				}
				testButton := func() {
					testLabel := func() string {
						a.track()
						if a.form.testing {
							return locales.SettingsTesting()
						}
						return locales.SettingsTest()
					}
					button("test", "", testLabel).Style(style.MinWidth(82), style.Justify(style.Center)).Disabled(func() bool {
						a.track()
						return a.form.testing || (account && a.form.chatgpt == nil)
					}).OnClick(func() {
						a.testProvider()
					})
				}
				if !account {
					ui.Field(locales.SettingsAPIKey(), func() {
						ph := locales.SettingsPasteKey()
						if local {
							ph = locales.SettingsOptional()
						}
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Box().Style(style.Grow(1)).Children(func() {
								password("key", &a.form.apiKey, ph, func(string) {
									a.form.keyTyped = true
									a.fetchModelsSoon()
								})
							})
							testButton()
						})
					})
				}
				ui.Dynamic(func() {
					a.track()
					if a.form.result == "" {
						return
					}
					kind, icon := "danger", "circle-alert"
					if a.form.resultOK {
						kind, icon = "ok", "check"
					}
					notice(kind, icon, a.form.result, nil)
				})
				ui.Show(func() bool {
					a.track()
					return !account || a.form.chatgpt != nil
				}, func() {
					ui.Field(locales.CommonModel(), func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							a.modelPicker()
							if account {
								testButton()
							}
						})
					}).Error(func() string {
						a.track()
						return a.form.errorText
					})
				})
				ui.Show(func() bool {
					a.track()
					signedOut := account && a.form.chatgpt == nil
					return !signedOut || a.form.id != ""
				}, func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Show(func() bool {
							a.track()
							return a.form.id != ""
						}, func() {
							danger("remove", locales.CommonRemove()).Disabled(func() bool {
								a.track()
								return a.form.removing
							}).OnClick(func() {
								a.form.confirmRemove = true
								a.touch()
							})
						})
						ui.Spacer()
						ui.Show(func() bool {
							a.track()
							return !account || a.form.chatgpt != nil
						}, func() {
							primary("save", "", locales.CommonSave()).Disabled(func() bool {
								a.track()
								return a.form.saving || a.form.reading || (account && a.form.chatgpt == nil) || strings.TrimSpace(a.form.model) == ""
							}).OnClick(func() {
								a.saveProvider()
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) chatgptRow() {
	a.ensureMountedUI()
	ui.Show(func() bool {
		a.track()
		return a.form.chatgpt != nil
	}, func() {
		ui.Row().Style(
			style.Padding(10, 12), style.Gap(10), style.Radius(8),
			style.Background(theme.C.OkBg), style.BorderWidth(1), style.BorderColor(theme.C.OkBorder),
			style.Align(style.Center),
		).Children(func() {
			ui.Icon(theme.Icon("check")).Style(style.FontSize(15), style.TextColor(theme.C.OkText))
			who := func() string {
				a.track()
				if a.form.email != "" {
					return locales.SettingsSignedInAs(a.form.email)
				}
				return locales.SettingsSignedInAccount()
			}
			ui.Text(who).Style(style.FontSize(13.5), style.TextColor(theme.C.OkText), style.Grow(1))
			button("again", "", locales.SettingsSignInAgain()).Disabled(func() bool {
				a.track()
				return a.form.signingIn
			}).OnClick(func() {
				a.chatgptSignIn(a.form.chatgpt)
			})
			button("switch", "", locales.SettingsSwitchAccount()).Disabled(func() bool {
				a.track()
				return a.form.signingIn
			}).OnClick(func() {
				a.chatgptSignIn(nil)
			})
		})
	}, func() {
		signInLabel := func() string {
			a.track()
			if a.form.signingIn {
				return locales.SettingsWaitingBrowser()
			}
			return locales.SettingsChatGPTSignIn()
		}
		ui.Column().Style(style.Gap(8)).Children(func() {
			primary("signin", "user", signInLabel).Style(style.Height(36)).Disabled(func() bool {
				a.track()
				return a.form.signingIn
			}).OnClick(func() {
				a.chatgptSignIn(nil)
			})
			ui.Text(locales.SettingsChatGPTNote()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
		})
	})
}

// chatgptSignIn signs in with ChatGPT in the browser: as again's account,
// when again is given, or as whichever account the person picks there.
func (a *App) chatgptSignIn(again *agents.ChatGPT) {
	a.form.signingIn, a.form.result = true, ""
	if a.revSig != nil {
		a.touch()
	}
	hub, had, gen := a.hub, again, a.form.gen
	ctx, cancel := context.WithCancel(context.Background())
	a.form.cancelSignIn()
	a.form.stopSignIn = cancel
	go func() {
		defer cancel()
		g, err := hub.SignInWithChatGPT(ctx, had, func(u string) { _ = mygo.Shell.OpenExternal(u) })
		a.update(func() {
			if !a.formIs(gen) {
				return
			}
			a.form.stopSignIn = nil
			a.form.signingIn = false
			if err != nil {
				a.form.result, a.form.resultOK = err.Error(), false
				return
			}
			a.form.chatgpt, a.form.email = g, g.Account().Email
			a.form.name = "ChatGPT"
			a.fetchModels()
		})
	}()
}

func (a *App) modelPicker() {
	const other = "\x00other"
	ui.Box().Style(style.Grow(1)).Children(func() {
		ui.Show(func() bool {
			a.track()
			return a.form.custom || len(a.form.models) == 0
		}, func() {
			ph := func() string {
				a.track()
				if a.form.fetching {
					return locales.SettingsFetchingModels()
				}
				return locales.SettingsModelID()
			}
			field("model-id", &a.form.model, locales.SettingsModelID()).Placeholder(ph)
		}, func() {
			optionsFn := func() []string {
				a.track()
				options := append([]string{}, a.form.models...)
				if a.form.model != "" && !slices.Contains(options, a.form.model) {
					options = append([]string{a.form.model}, options...)
				}
				return append(options, other)
			}
			choiceSig := ui.NewSignal(a.form.model)
			ui.Watch(func() string {
				a.track()
				return a.form.model
			}, func(v, _ string) {
				if choiceSig.Peek() != v {
					choiceSig.Set(v)
				}
			})
			ui.SelectNamed(choiceSig, optionsFn, func(s string) string {
				if s == other {
					return locales.SettingsOtherModel()
				}
				if s == "" {
					return locales.SettingsChooseModel()
				}
				return s
			}).Key("model").Style(style.Width(style.Fill)).OnChange(func() {
				v := choiceSig.Peek()
				if v == other {
					a.form.custom, a.form.model = true, ""
				} else {
					a.form.model = v
				}
				a.touch()
			})
		})
	})
	ui.Show(func() bool {
		a.track()
		return a.form.custom && len(a.form.models) > 0
	}, func() {
		button("list", "", locales.SettingsFromList()).OnClick(func() {
			a.form.custom = false
			if len(a.form.models) > 0 {
				a.form.model = a.form.models[0]
			}
			a.touch()
		})
	})
}

func (a *App) fetchModelsSoon() {
	if a.form.keyTimer != nil {
		a.form.keyTimer.Stop()
	}
	gen := a.form.gen
	a.form.keyTimer = a.later(700*time.Millisecond, func() {
		if a.formIs(gen) {
			a.fetchModels()
		}
	})
}

func (a *App) fetchModels() {
	preset := agents.PresetByID(a.form.preset)
	base, key, g := a.form.baseURL, strings.TrimSpace(a.form.apiKey), a.form.chatgpt
	switch {
	case preset.Auth == "account" && g == nil:
		return
	case preset.Auth == "key" && key == "":
		return
	}
	at, gen := base+"|"+key, a.form.gen
	a.form.fetching, a.form.fetchedAt = true, at
	if a.revSig != nil {
		a.touch()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var models []string
		var err error
		switch {
		case g != nil:
			models, err = g.ListModels(ctx)
		default:
			models, err = agents.NewClient(base, key).ListModels(ctx)
		}
		a.update(func() {
			if !a.formIs(gen) || a.form.fetchedAt != at {
				return
			}
			a.form.fetching = false
			if a.form.baseURL+"|"+strings.TrimSpace(a.form.apiKey) != at {
				return
			}
			if err != nil {
				if !preset.Local || a.form.id != "" {
					a.form.result, a.form.resultOK = locales.SettingsListModelsFailed(err.Error()), false
				}
				return
			}
			models = agents.ChatModels(models, preset.Suggested)
			if len(models) == 0 {
				return
			}
			a.form.models = models
			// A new provider starts at the first model listed. One being edited
			// keeps its model, which the picker shows above the list: a server
			// can serve a model it does not list, as an Azure deployment, a
			// model's variant or one since unloaded is.
			if a.form.model == "" || a.form.id == "" && !a.form.custom && !slices.Contains(models, a.form.model) {
				a.form.model = models[0]
			}
			if a.form.result != "" && !a.form.resultOK {
				a.form.result = ""
			}
		})
	}()
}

func (a *App) providerForm() agents.Form {
	f := &a.form
	return agents.Form{
		ID: f.id, Preset: f.preset, Name: f.name, BaseURL: f.baseURL, APIKey: f.apiKey, KeyTyped: f.keyTyped || f.keptKey != "" && f.apiKey == "", Model: f.model,
		Models: f.models, SupportsTools: f.tools, ChatGPT: f.chatgpt,
	}
}

func (a *App) testProvider() {
	f := a.providerForm()
	a.form.testing, a.form.result = true, ""
	if a.revSig != nil {
		a.touch()
	}
	hub, gen := a.hub, a.form.gen
	go func() {
		res := hub.TestProvider(f)
		a.update(func() {
			if !a.formIs(gen) {
				return
			}
			a.form.testing = false
			a.form.result, a.form.resultOK = res.Message, res.OK
			if res.OK {
				t := res.SupportsTools
				a.form.tools = &t
				if len(res.Models) > 0 {
					a.form.models = res.Models
				}
			}
		})
	}()
}

func (a *App) saveProvider() {
	f := a.providerForm()
	a.form.saving, a.form.errorText = true, ""
	if a.revSig != nil {
		a.touch()
	}
	hub, gen := a.hub, a.form.gen
	var p store.Provider
	var err error
	a.offMain(func() { p, err = hub.SaveProvider(f) }, func() {
		if err != nil {
			if a.formIs(gen) {
				a.form.saving, a.form.errorText = false, err.Error()
			}
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		if a.settings.DefaultModel == "" {
			a.settings.DefaultModel = store.ModelChoice{ProviderID: p.ID}.Encode()
			a.saveSettings()
		}
		if a.formIs(gen) {
			a.form.saving, a.form.open = false, false
		}
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) removeAlert() {
	a.ensureMountedUI()
	providerOf := func() (store.Provider, bool) {
		for _, cur := range a.providers {
			if cur.ID == a.form.id {
				return cur, true
			}
		}
		return store.Provider{}, false
	}
	ui.Watch(func() bool {
		a.track()
		_, ok := providerOf()
		return a.form.confirmRemove && !ok
	}, func(missing, _ bool) {
		if missing {
			a.form.confirmRemove = false
			a.touch()
		}
	})
	confirmDestructive(
		&a.form.confirmRemove,
		func() string {
			a.track()
			p, _ := providerOf()
			return locales.SettingsRemoveProviderTitle(p.Name)
		},
		func() string {
			a.track()
			p, _ := providerOf()
			if p.AuthKind == "account" {
				return locales.SettingsRemoveProviderAccount()
			}
			return locales.SettingsRemoveProviderLocal()
		},
		locales.CommonRemove(),
		func() {
			if p, ok := providerOf(); ok {
				a.removeProvider(p.ID)
			}
		},
	)
}

func (a *App) removeProvider(id string) {
	a.form.removing, a.form.errorText = true, ""
	if a.revSig != nil {
		a.touch()
	}
	hub, gen := a.hub, a.form.gen
	var err error
	a.offMain(func() { err = hub.RemoveProvider(id) }, func() {
		if a.formIs(gen) {
			a.form.removing = false
		}
		if err != nil {
			if a.formIs(gen) {
				a.form.errorText = err.Error()
			} else {
				a.toast(err.Error())
			}
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		if ch, ok := a.settings.Default(); ok && ch.ProviderID == id {
			a.settings.DefaultModel = ""
			a.saveSettings()
		}
		if a.form.id == id {
			a.form.open = false
		}
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) offlineSettings() {
	a.ensureMountedUI()
	c := ui.Current()
	heading(locales.SettingsSectionOffline(), locales.SettingsOfflineDesc())
	ui.Show(func() bool {
		a.track()
		return a.hasServer() || a.session.SignedIn || icloud.Available() || a.settings.ICloudSync
	}, func() {
		a.syncSettings()
	}, func() {
		card("status", func() {
			settingRow("local", locales.SettingsLocalOnly(), locales.SettingsLocalOnlyDesc(), true, nil)
		})
	})

	ui.Show(func() bool {
		a.track()
		return len(a.conflicts) > 0
	}, func() {
		label(locales.SettingsConflicts())
		card("conflicts", func() {
			ui.Dynamic(func() {
				a.track()
				for i, cf := range a.conflicts {
					cf := cf
					s := core.SidesOf(cf)
					deleted := s.Deleted != ""
					var desc string
					switch s.Deleted {
					case "here":
						desc = locales.SettingsConflictDeletedHere(s.Kept)
					case "there":
						desc = locales.SettingsConflictDeletedThere(s.Kept)
					default:
						desc = locales.SettingsConflictKeptOver(s.Kept, s.Other)
					}
					settingRow(cf.ID, a.pageTitleOf(cf.PageID), desc, i == 0, func() {
						ui.MenuButton(locales.SettingsResolve(), func(m *ui.Menu) {
							if deleted {
								m.Item(locales.SettingsDeleteIt()).Danger().OnClick(func() {
									a.resolveConflict(cf.ID, core.DeleteBlock)
								})
								m.Item(locales.SettingsKeepIt()).OnClick(func() {
									a.resolveConflict(cf.ID, core.KeepMerged)
								})
							} else {
								if !s.KeptHere {
									m.Item(locales.SettingsUseThisDevice()).OnClick(func() {
										a.resolveConflict(cf.ID, core.UseThisDevice)
									})
								}
								if s.KeptHere {
									m.Item(locales.SettingsUseOtherDevice()).OnClick(func() {
										a.resolveConflict(cf.ID, core.UseOtherDevice)
									})
								}
								m.Item(locales.SettingsKeepNewer()).OnClick(func() {
									a.resolveConflict(cf.ID, core.KeepMerged)
								})
							}
							m.Item(locales.SettingsOpenPage()).OnClick(func() {
								a.openPage(cf.PageID)
							})
						}).Key("act")
					})
				}
			})
		})
	})

	label(locales.SettingsStorage())
	card("storage", func() {
		settingRow("where", locales.SettingsDataFolder(), locales.SettingsDataFolderDesc(), true, func() {
			button("reveal", "folder-open", locales.SettingsShow()).OnClick(func() {
				dir := a.st.Dir
				go func() { mygo.Shell.ShowItemInFolder(dir) }()
			})
		})
		settingRow("images", locales.SettingsImageCache(), locales.SettingsImageCacheDesc(), false, func() {
			button("clear", "trash", locales.SettingsClear()).OnClick(func() {
				a.images.clear()
				c.Toast(locales.SettingsImageCacheCleared())
			})
		})
	})
}

func (a *App) syncSettings() {
	card("status", func() {
		ui.DynamicOn(func() bool {
			a.track()
			return icloud.Available() || a.settings.ICloudSync
		}, func(hasICloud bool) {
			if hasICloud {
				icloudDesc := func() string {
					a.track()
					if a.settings.ICloudSync {
						return locales.SettingsICloudOnDesc()
					}
					return locales.SettingsICloudDesc()
				}
				settingRow("icloud", locales.SettingsICloud(), icloudDesc, true, func() {
					tipFn := func() string {
						a.track()
						if a.session.SignedIn {
							return locales.SettingsICloudSupabaseOn()
						}
						return ""
					}
					icloudSig := ui.NewSignal(a.settings.ICloudSync)
					ui.Watch(func() bool {
						a.track()
						return a.settings.ICloudSync
					}, func(on, _ bool) {
						if icloudSig.Peek() != on {
							icloudSig.Set(on)
						}
					})
					tipped("icloud-tip", tipFn, func() {
						ui.Switch(icloudSig, "").Key("icloud").Label(locales.SettingsICloud()).Disabled(func() bool {
							a.track()
							return a.icloudBusy || a.session.SignedIn
						}).OnChange(func() {
							a.setICloud(icloudSig.Peek())
							if icloudSig.Peek() != a.settings.ICloudSync {
								icloudSig.Set(a.settings.ICloudSync)
							}
							a.touch()
						})
					})
				})
			}

			first := !hasICloud
			ui.Show(func() bool {
				a.track()
				return a.syncOn()
			}, func() {
				titleFn := func() string {
					a.track()
					if n := a.pending; n > 0 {
						return locales.SettingsChangesWaiting(n)
					}
					return locales.SettingsSynced()
				}
				statusFn := func() string {
					a.track()
					switch {
					case a.settings.WorkOffline:
						return locales.SettingsOfflineByChoice()
					case a.offlineNow():
						return locales.SettingsNoConnection()
					case a.syncing:
						return locales.SettingsSyncing()
					case a.syncError != "":
						return locales.SettingsSyncFailed(a.syncError)
					default:
						return locales.SettingsUpToDate()
					}
				}
				settingRow("sync", titleFn, statusFn, first, func() {
					ui.Show(func() bool {
						a.track()
						return errors.Is(a.syncErr, icloud.ErrNoAccess) && runtime.GOOS == "darwin"
					}, func() {
						button("privacy", "settings", locales.SettingsICloudOpenPrivacy()).OnClick(func() {
							openPrivacySettings()
						})
					})
					button("sync-now", "refresh-cw", locales.SettingsSyncNow()).Disabled(func() bool {
						a.track()
						return a.syncing
					}).OnClick(func() {
						go func() { _ = a.sync.SyncNow() }()
					})
				})
				settingRow("work-offline", locales.SettingsWorkOffline(), locales.SettingsWorkOfflineDesc(), false, func() {
					toggleSwitch("wo", locales.SettingsWorkOffline(), &a.settings.WorkOffline, func(wo bool) {
						a.saveSettings()
						if !wo {
							a.sync.Kick()
						}
					})
				})
				settingRow("all", locales.SettingsAllPagesOffline(), locales.SettingsAllPagesOfflineDesc(), false, func() {
					allSig := ui.NewSignal(a.settings.AllPagesOffline)
					ui.Watch(func() bool {
						a.track()
						return a.settings.AllPagesOffline
					}, func(on, _ bool) {
						if allSig.Peek() != on {
							allSig.Set(on)
						}
					})
					ui.Switch(allSig, "").Key("all").Label(locales.SettingsAllPagesOffline()).OnChange(func() {
						a.core().SetAllPagesOffline(allSig.Peek())
						if allSig.Peek() != a.settings.AllPagesOffline {
							allSig.Set(a.settings.AllPagesOffline)
						}
						a.touch()
					})
				})
				settingRow("audio", locales.SettingsKeepAudio(), "", false, func() {
					selectBox("audio", &a.settings.KeepAudioOnDevice, []string{"until_uploaded", "30_days", "always"}, func(s string) string {
						return map[string]string{"until_uploaded": locales.SettingsKeepAudioUntilUploaded(), "30_days": locales.SettingsKeepAudio30Days(), "always": locales.SettingsKeepAudioAlways()}[s]
					}, 170, func(string) {
						a.saveSettings()
					})
				})
			}, func() {
				ui.Show(func() bool {
					a.track()
					return a.hasServer()
				}, func() {
					settingRow("sync", locales.SettingsNotSyncing(), locales.SettingsNotSyncingDesc(), first, func() {
						a.signInButton()
					})
				})
			})
		})
	})
}

func (a *App) resolveConflict(id string, how core.Resolution) {
	if err := a.pageCore().ResolveConflict(id, how); err != nil {
		a.toast(locales.SettingsResolveFailed(err.Error()))
	}
	if a.revSig != nil {
		a.touch()
	}
}

package app

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/agents"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

type signInState struct {
	email  string
	code   string
	sent   bool
	busy   bool
	err    string
	info   string
	asking *store.User
	lost   int
	run    int
}

// leave ends what the screen was waiting for: an answer that comes later
// is one the user no longer asked for.
func (s *signInState) leave() {
	s.run++
	s.busy = false
}

func (a *App) signInView() {
	a.mountUI()
	s := &a.signIn
	a.titleBar(func() { ui.Spacer() })
	ui.ScrollView().Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(64, 24)).Children(func() {
			ui.Column().Style(style.Width(380), style.Gap(16)).Children(func() {
				ui.Column().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Image(supabaseLogo()).Style(style.Width(42), style.Height(44))
					ui.Text(locales.SigninTitle()).Style(style.FontSize(22), style.FontWeight(700), style.TextColor(theme.C.Text), style.Margin(10, 0, 0))
					ui.Text(locales.SigninSubtitle()).Style(style.FontSize(13.5), style.TextColor(theme.C.TextMuted), style.TextAlign(style.Center))
				})
				ui.Show(func() bool {
					a.track()
					return a.session.SignedIn
				}, func() {
					// Signed in, there is nothing to sign in to here: a sign-in would replace the account in use.
					notice("ok", "check", func() string {
						a.track()
						if a.session.Email != "" {
							return locales.SettingsSignedInAs(a.session.Email)
						}
						return locales.SettingsSignedIn()
					}, nil)
				}, func() {
					ui.Show(func() bool {
						a.track()
						return !a.hasServer()
					}, func() {
						notice("info", "info", locales.SigninNoServer(), nil)
					}, func() {
						if a.backend.Fixed() {
							a.emailCodeForm()
						} else {
							a.supabaseSignIn()
						}
						ui.Show(func() bool {
							a.track()
							return s.err != ""
						}, func() {
							notice("danger", "circle-alert", func() string {
								a.track()
								return s.err
							}, nil)
						})
						ui.Show(func() bool {
							a.track()
							return s.info != ""
						}, func() {
							notice("ok", "check", func() string {
								a.track()
								return s.info
							}, nil)
						})
						ui.Divider()
						button("local", "laptop", locales.SigninContinueLocal()).OnClick(func() {
							a.cancelSupabase()
							s.leave()
							a.back()
							if a.route.Kind == "signin" {
								a.show(Route{Kind: "home"})
							}
							a.touch()
						})
					})
				})
			})
		})
	})
}

func (a *App) runAuth(fn func() (*store.User, error)) {
	s := &a.signIn
	s.busy, s.err, s.info = true, "", ""
	s.run++
	run := s.run
	if a.revSig != nil {
		a.touch()
	}
	go func() {
		user, err := fn()
		a.update(func() {
			if s.run != run {
				if err == nil {
					go a.backend.SignOut()
				}
				return
			}
			s.busy = false
			if err != nil {
				s.err = err.Error()
				return
			}
			a.signedIn(user)
		})
	}()
}

func (a *App) supabaseSignIn() {
	busy := func(text func() string) {
		ui.Row().Key("busy").Style(style.Gap(10), style.Align(style.Center), style.Justify(style.Center), style.Padding(8, 0)).Children(func() {
			ui.Spinner().Style(style.Width(16), style.Height(16))
			ui.Text(text).Style(style.FontSize(13.5), style.TextColor(theme.C.TextMuted))
		})
		ui.Row().Key("cancel-row").Style(style.Justify(style.Center)).Children(func() {
			button("cancel", "", locales.CommonCancel()).OnClick(func() {
				a.cancelSupabase()
			})
		})
	}
	ui.DynamicOn(func() string {
		a.track()
		return a.supa.step
	}, func(step string) {
		switch step {
		case "":
			ui.DynamicOn(func() string {
				a.track()
				return a.supabaseTip()
			}, func(tip string) {
				if tip != "" {
					ui.Column().Key("supabase-tip").Style(style.Width(style.Fill)).Tooltip(tip).Children(func() {
						primary("supabase", "", locales.SigninContinueSupabase()).Style(style.Width(style.Fill)).Disabled(true)
					})
				} else {
					primary("supabase", "", locales.SigninContinueSupabase()).Style(style.Width(style.Fill)).OnClick(func() {
						a.signInWithSupabase()
					})
				}
			})
			ui.Row().Style(style.Gap(6), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				ui.Text(locales.SigninNoSupabase()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
				ui.Link(locales.SigninCreateSupabase(), supabaseSignUp).Style(style.FontSize(13))
			})
		case stepBrowser:
			busy(func() string { return locales.SigninWaitingBrowser() })
			ui.DynamicOn(func() string {
				a.track()
				return a.supa.link
			}, func(link string) {
				if link != "" {
					ui.Row().Style(style.Gap(6), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
						ui.Text(locales.SigninNewOrg()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
						ui.Link(locales.SigninReopenBrowser(), link).Style(style.FontSize(13))
					})
				}
			})
		case stepFinding:
			busy(func() string { return locales.SigninFindingProject() })
		case stepChoose:
			a.projectChoice()
		case stepCreating:
			busy(func() string { return locales.SigninCreatingProject() })
		case stepStarting:
			busy(func() string { return locales.SigninStartingProject() })
		case stepSetup:
			busy(func() string {
				a.track()
				if a.supa.all > 0 {
					return locales.SigninSettingUpSteps(a.supa.done, a.supa.all)
				}
				return locales.SigninSettingUp()
			})
		case stepSigning:
			busy(func() string { return locales.SigninSigningIn() })
		}
	})
}

const supabaseSignUp = "https://supabase.com/dashboard/sign-up"

func (a *App) projectChoice() {
	f := &a.supa.found
	label(locales.SigninChooseProject())
	card("projects", func() {
		row := 0
		for _, p := range f.Projects {
			proj := p
			settingRow("p-"+proj.Ref, proj.Name, proj.Ref+" · "+proj.Region, row == 0, func() {
				button("use", "", locales.SigninUseProject()).OnClick(func() {
					a.chooseProject(&proj)
				})
			})
			row++
		}
		for _, p := range f.Unfinished {
			proj := p
			desc := locales.SigninProjectNotSetUp()
			if proj.Status == "INACTIVE" {
				desc = locales.SigninProjectPaused()
			}
			settingRow("u-"+proj.Ref, proj.Name, desc, row == 0, func() {
				button("setup", "", locales.SigninSetUpProject()).OnClick(func() {
					a.chooseProject(&proj)
				})
			})
			row++
		}
		desc := locales.SigninNewProjectDesc()
		settingRow("new", locales.SigninNewProject(), desc, row == 0, func() {
			if len(f.Orgs) > 1 {
				slugs := make([]string, len(f.Orgs))
				for i, o := range f.Orgs {
					slugs[i] = o.Slug
				}
				selectBox("org", &a.supa.org, slugs, func(slug string) string {
					for _, o := range f.Orgs {
						if o.Slug == slug {
							return o.Name
						}
					}
					return slug
				}, 160)
			}
			primary("create", "", locales.SigninCreateProject()).Disabled(func() bool {
				a.track()
				return a.supa.org == ""
			}).OnClick(func() {
				a.chooseProject(nil)
			})
		})
	})
}

func (a *App) emailCodeForm() {
	a.mountUI()
	s := &a.signIn
	field("email", &s.email, locales.CommonEmail()).Disabled(func() bool {
		a.track()
		return s.sent
	}).AutoFocus()
	ui.Show(func() bool {
		a.track()
		return !s.sent
	}, func() {
		primary("send", "", locales.SigninSendCode()).Disabled(func() bool {
			a.track()
			return s.busy
		}).OnClick(func() {
			a.doSendCode()
		})
	}, func() {
		codeIn := field("code", &s.code, locales.SigninCode())
		codeIn.OnSubmit(func() {
			if !s.busy {
				a.doVerify()
			}
		})
		codeIn.AutoFocus()
		primary("verify", "", locales.CommonSignIn()).Disabled(func() bool {
			a.track()
			return s.busy
		}).OnClick(func() {
			a.doVerify()
		})
		ui.Row().Style(style.Gap(6), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			button("resend", "", locales.SigninResendCode()).Disabled(func() bool {
				a.track()
				return s.busy
			}).OnClick(func() {
				a.doSendCode()
			})
			ui.Text("·").Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
			button("change", "", locales.SigninChangeEmail()).Disabled(func() bool {
				a.track()
				return s.busy
			}).OnClick(func() {
				s.leave()
				s.sent, s.code, s.err, s.info = false, "", "", ""
				a.touch()
			})
		})
	})
}

func (a *App) doSendCode() {
	s := &a.signIn
	email := strings.TrimSpace(s.email)
	s.busy, s.err, s.info = true, "", ""
	s.run++
	run := s.run
	if a.revSig != nil {
		a.touch()
	}
	var err error
	a.offMain(func() { err = a.backend.SendCode(email) }, func() {
		if s.run != run {
			return
		}
		s.busy = false
		if err != nil {
			s.err = err.Error()
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		s.sent, s.code = true, ""
		s.info = locales.SigninCodeSent()
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) doVerify() {
	email, code := strings.TrimSpace(a.signIn.email), a.signIn.code
	a.runAuth(func() (*store.User, error) { return a.backend.VerifyCode(email, code) })
}

func (a *App) signedIn(user *store.User) {
	if !a.flush() && a.replacesAccount(user) {
		go a.backend.SignOut()
		return
	}
	if n := a.lostBySigningIn(user); n > 0 {
		a.signIn.asking, a.signIn.lost = user, n
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	a.useAccount(user, false)
}

func (a *App) replacesAccount(user *store.User) bool { return a.core().ReplacesAccount(user) }

func (a *App) lostBySigningIn(user *store.User) int { return a.core().LostBySigningIn(user) }

func (a *App) useAccount(user *store.User, drop bool) {
	replaces := a.replacesAccount(user)
	if replaces && !a.flush() {
		go a.backend.SignOut()
		return
	}
	if a.leaving {
		return
	}
	// The switch waits for the sync to let go of the store, which an export may hold a while: it runs off the main
	// thread, the page read-only meanwhile, as when signing out. It leaves the settings to the main thread, which
	// keeps the iCloud sync it turned off once it is done.
	a.leaving = true
	a.pageEditable()
	if a.revSig != nil {
		a.touch()
	}
	c := a.core()
	var err error
	a.offMain(func() { err = c.UseAccount(user, drop) }, func() {
		a.leaving = false
		a.pageEditable()
		c.KeepICloud(c.Sync.ICloudOn())
		a.usedAccount(user, replaces, err)
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) usedAccount(user *store.User, replaces bool, err error) {
	if err != nil {
		if errors.Is(err, store.ErrUnsynced) {
			a.signIn.asking, a.signIn.lost = user, a.st.PendingCount()
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		go a.backend.SignOut()
		a.toast(err.Error())
		return
	}
	a.session = a.st.Session()
	if replaces {
		delete(a.drafts, agents.WorkspaceID)
		a.images.clear()
		a.resetWatch()
	}
	a.signIn = signInState{}
	a.account.nameEdited = false
	a.toast(locales.SettingsSignedInAs(user.Email))
	if a.route.Kind == "signin" {
		a.back()
		if a.route.Kind == "signin" {
			a.show(Route{Kind: "home"})
		}
	}
	a.sync.Kick()
}

func (a *App) signInAlert() {
	a.mountUI()
	s := &a.signIn
	confirmAlert(
		func() bool { return s.asking != nil },
		locales.SigninAnyway(),
		func() string {
			a.track()
			if s.asking == nil {
				return ""
			}
			return locales.SigninRemovesUnsynced(s.lost, s.asking.Email)
		},
		locales.CommonSignIn(),
		func() {
			if user := s.asking; user != nil {
				s.asking = nil
				a.useAccount(user, true)
			}
		},
		func() {
			if s.asking != nil {
				s.asking, s.lost = nil, 0
				go a.backend.SignOut()
			}
		},
	)
}

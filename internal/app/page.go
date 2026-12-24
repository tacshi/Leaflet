package app

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/agents"
	"leaflet/internal/doc"
	"leaflet/internal/recording"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

type pageFullMode struct {
	diagram string
	fullMap string
}

type recordToolMode struct {
	shown   bool
	popover bool
}

type runBarKey struct {
	running  bool
	runID    string
	status   string
	undone   bool
	activity string
	edits    int
	blocks   int
	errorStr string
	hidden   bool
}

func (a *App) pageView() {
	a.mountUI()
	ps := a.page
	if ps == nil {
		a.homeView()
		return
	}
	p0 := a.pageByID(ps.id)
	if p0 == nil {
		a.homeView()
		return
	}
	type editorConfig struct {
		width float32
		size  float32
		mod   bool
	}
	ui.Watch(func() editorConfig {
		a.track()
		return editorConfig{
			width: a.contentWidth(),
			size:  float32(a.settings.TextSize),
			mod:   a.settings.ModClickLinks,
		}
	}, func(cfg, _ editorConfig) {
		ps.editor.SetWidth(cfg.width)
		if ps.editor.Size != cfg.size || ps.editor.ModClickLinks != cfg.mod {
			ps.editor.Size = cfg.size
			ps.editor.ModClickLinks = cfg.mod
			ps.editor.Refresh()
		}
	})
	a.titleBar(func() {
		type crumbKey struct {
			id, title, parent, folder string
			tmpl, ro                  bool
		}
		ui.DynamicOn(func() crumbKey {
			a.track()
			cur := a.pageByID(ps.id)
			if cur == nil {
				return crumbKey{id: ps.id}
			}
			return crumbKey{id: cur.ID, title: cur.Title, parent: cur.ParentID, folder: cur.FolderID, tmpl: cur.Template, ro: ps.editor.ReadOnly}
		}, func(crumbKey) {
			if cur := a.pageByID(ps.id); cur != nil {
				a.breadcrumbs(*cur)
			}
		})
		ui.Spacer()
		a.syncStatus()
		ui.Show(func() bool {
			a.track()
			return a.rec != nil && a.rec.Active()
		}, func() {
			a.recordingPill()
		})
		tools(func() {
			ui.DynamicOn(func() recordToolMode {
				a.track()
				if a.rec == nil || a.rec.Active() || ps.editor.ReadOnly {
					return recordToolMode{}
				}
				return recordToolMode{
					shown:   true,
					popover: len(recording.Choices(a.settings.Stt, a.speechKeys())) > 1,
				}
			}, func(m recordToolMode) {
				if !m.shown {
					return
				}
				record := iconButton("record", "record", locales.PageRecord())
				if m.popover {
					record.PopoverMenuButton(func(menu *ui.Menu) {
						a.transcribeItems(menu, ps.id, func(provider string) { a.startRecording(ps.id, provider) })
					}, endMenu)
				} else {
					record.OnClick(func() {
						a.startRecording(ps.id, "")
					})
				}
			})
			ui.Show(func() bool {
				a.track()
				cur := a.pageByID(ps.id)
				return cur != nil && !cur.Template
			}, func() {
				isLive := func() bool {
					a.track()
					return a.pub != nil && a.pub.page == ps.id && a.pub.state == "live"
				}
				share := iconButtonDynamic("share", func() string {
					if isLive() {
						return "globe"
					}
					return "share"
				}, func() string {
					if isLive() {
						return locales.PageSharedPublicly()
					}
					return locales.PageShare()
				})
				share.Style(style.Dynamic(func() style.Attr {
					if isLive() {
						return style.TextColor(theme.Of().Accent)
					}
					return style.Attr{}
				}))
				share.OnClick(func() {
					a.openShare(ps.id)
				})
			})
			more := iconButton("page-more", "ellipsis", locales.PageActions())
			more.Menu(func(m *ui.Menu) {
				if cur := a.pageByID(ps.id); cur != nil {
					a.pageMenu(m, *cur, true)
				}
			})
			a.panelToggle()
		})
	})

	sess := a.hub.Session(ps.id)
	ui.Box().Key("page-body").Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
		ui.DynamicOn(func() pageFullMode {
			a.track()
			return pageFullMode{diagram: ps.fullDiagram, fullMap: ps.fullMap}
		}, func(mode pageFullMode) {
			if mode.diagram != "" {
				if n := ps.editor.Content.Find(mode.diagram); n != nil && n.Type == "diagram" {
					a.fullDiagram(n)
					return
				}
				ps.fullDiagram = ""
			}
			if mode.fullMap != "" {
				if n := ps.editor.Content.Find(mode.fullMap); n != nil && n.Type == "map" {
					a.fullMap(n)
					return
				}
				ps.fullMap = ""
			}
			a.scrollToBlock()
			a.scrollByEmbeds(ps)
			scroll := ui.ScrollView().Key("page-scroll:"+ps.id).TrackScroll(ps.scrollState()).
				Style(style.Width(style.Fill), style.Height(style.Fill)).Ref(&ps.view)
			scroll.Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(40, pagePadX, 160)).Ref(&ps.content).Children(func() {
					col := ui.Column().Style(
						style.Width(func() style.Length { return style.Length(a.contentWidth()) }),
						style.Gap(0),
					)
					col.Children(func() {
						a.pageTitle(*p0)
						a.byline(*p0)
						a.pageNotices(ps.id)
						a.dimLit()
						ps.editor.View()
						ui.Effect(func() {
							a.track()
							if ps.editor.Focused() {
								ps.caretSet = true
							}
						})
						ui.Show(func() bool {
							a.track()
							return ps.editor.Content.IsEmpty() && !ps.editor.ReadOnly && a.dialogs.inline == nil
						}, func() {
							a.emptyActions()
						})
						a.inlinePrompt()
						tail := ui.Box().Key("page-tail").Style(style.Height(220), style.Width(style.Fill), style.Cursor(style.CursorText))
						tail.OnClick(func() {
							if !ps.editor.ReadOnly {
								a.caretAtEnd()
								a.touch()
							}
						})
					})
				})
			})
		})

		ui.DynamicOn(func() runBarKey {
			a.track()
			if sess.Running {
				var run *agents.Run
				for _, r := range sess.Runs {
					if r.Status == "running" || r.Status == "queued" {
						run = r
					}
				}
				ip := a.dialogs.inline
				hidden := run == nil || (ip != nil && ip.runID == run.ID) ||
					(run.Surface == "sidebar" && a.panelOpen && a.panelTab == 0 && a.agentScope == 0)
				if hidden {
					return runBarKey{running: true, hidden: true}
				}
				return runBarKey{
					running:  true,
					runID:    run.ID,
					status:   run.Status,
					activity: run.Activity,
					edits:    len(run.Edits),
				}
			}
			run := sess.Latest()
			if run == nil || time.Since(run.At) >= 10*time.Minute || run.Status == "running" || !time.Now().After(a.toastUntil) ||
				run.Error != "" || a.dialogs.hideRun == run.ID {
				return runBarKey{hidden: true}
			}
			return runBarKey{
				runID:    run.ID,
				status:   run.Status,
				undone:   run.Undone,
				edits:    len(run.Edits),
				blocks:   len(run.BlockIDs()),
				errorStr: run.Error,
			}
		}, func(k runBarKey) {
			if k.hidden {
				return
			}
			if k.running {
				a.runningBar(sess)
			} else if run := sess.Latest(); run != nil {
				a.runBar(run)
			}
		})
	})
	a.miniPlayer()
}

func (a *App) breadcrumbs(p store.Page) {
	a.mountUI()
	var path []string
	var open []func()
	ancestors := a.ancestors(p.ID)
	top := p
	if len(ancestors) > 0 {
		top = ancestors[0]
	}
	for _, f := range a.library().FolderPath(top.FolderID) {
		fID := f.ID
		path = append(path, f.Name)
		open = append(open, func() { a.showInTree("folder", fID) })
	}
	for _, anc := range ancestors {
		ancID := anc.ID
		path = append(path, anc.DisplayTitle())
		open = append(open, func() { a.openPage(ancID) })
	}
	path = append(path, p.DisplayTitle())
	ui.Row().Key("crumbs").Style(style.Gap(6), style.Align(style.Center), style.Margin(0, 0, 0, 6), style.Shrink(1), style.Overflow(style.ClipX)).Children(func() {
		ui.Breadcrumbs(path, func(chosen int) {
			if chosen >= 0 && chosen < len(open) {
				open[chosen]()
				a.touch()
			}
		}).Label(locales.PageBreadcrumbsLabel()).Style(style.FontSize(13), style.Shrink(1))
		mark := func(icon, label string) {
			ui.Icon(theme.Icon(icon)).Style(style.FontSize(14), style.TextColor(theme.C.TextMuted), style.NoShrink(true)).Label(label).Tooltip(label)
		}
		if p.Template {
			mark("layout-template", locales.TemplatePill())
		}
		if a.page != nil && a.page.editor != nil && a.page.editor.ReadOnly {
			mark("eye", locales.PageViewOnly())
		}
	})
}

type syncStatusKey struct {
	shown bool
	icon  string
	tip   string
}

func (a *App) syncStatusState() syncStatusKey {
	if !a.syncOn() {
		return syncStatusKey{}
	}
	switch {
	case a.offlineNow():
		tip := locales.PageSyncOffline()
		if a.pending > 0 {
			tip = locales.PageSyncOfflineQueued(a.pending)
		}
		if a.settings.WorkOffline {
			tip = locales.PageSyncGoOnline(tip)
		}
		return syncStatusKey{shown: true, icon: "cloud-off", tip: tip}
	case a.syncError != "":
		return syncStatusKey{shown: true, icon: "circle-alert", tip: locales.PageSyncFailed(a.syncError)}
	default:
		return syncStatusKey{}
	}
}

func (a *App) syncStatus() {
	ui.DynamicOn(func() syncStatusKey {
		a.track()
		return a.syncStatusState()
	}, func(st syncStatusKey) {
		if !st.shown {
			return
		}
		b := ui.ButtonBase().Key("sync-status").Style(
			style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(7),
			style.Dynamic(func() style.Attr {
				pal := theme.Of()
				return style.Of(style.TextColor(pal.WarnText), style.Hover(style.Background(pal.Hover)))
			}),
		).Label(st.tip).Tooltip(st.tip)
		b.Children(func() { ui.Icon(theme.Icon(st.icon)).Style(style.FontSize(15)) })
		b.OnClick(func() {
			if a.settings.WorkOffline {
				a.settings.WorkOffline = false
				a.saveSettings()
			}
			a.sync.Kick()
			a.touch()
		})
	})
}

func (a *App) pageTitle(p store.Page) {
	ps := a.page
	var in *ui.TextAreaElement
	titleSig := bindPtr(a, &ps.title, func(v string) {
		if strings.ContainsAny(v, "\r\n") {
			clean := strings.Join(strings.Fields(v), " ")
			ps.title = clean
		}
		a.saveTitleSoon()
	})
	leaveToEditor := func() {
		a.saveTitle()
		if ch := ps.editor.Content.Children; len(ch) > 0 {
			ps.editor.PlaceCaret(ch[0].ID, 0)
			ps.editor.Focus()
		} else {
			a.caretAtEnd()
		}
		a.touch()
	}
	in = ui.TextAreaBase(titleSig).Lines(1, 8).
		Placeholder(locales.CommonUntitled()).
		ReadOnly(func() bool {
			a.track()
			return ps.editor.ReadOnly
		}).
		OnTextKey(func(k ui.TextKey) bool {
			start, end := in.TextSelection()
			atEnd := start == end && end == utf8.RuneCountInString(k.Text())
			ps.titleAtEnd = atEnd
			leave := k.Mods == 0 && (k.Key == ui.KeyEnter || (k.Key == ui.KeyDown && atEnd))
			if leave {
				leaveToEditor()
			}
			return leave || k.Key == ui.KeyEnter
		})
	in.Element.Key("title:"+p.ID).Ref(&ps.titleIn).Style(
		style.Width(style.Fill),
		style.FontWeight(700),
		style.TextColor(theme.C.Text),
		style.Margin(0, 0, 6),
		style.Dynamic(func() style.Attr {
			a.track()
			size := float32(a.settings.TextSize) * 2.15
			return style.Of(style.Font(theme.PageFamily(titleSig.Get())), style.FontSize(size))
		}),
	).Label(locales.PageTitleLabel())

	ui.AfterFrame(func() {
		if ps.focusTitle <= 0 {
			return
		}
		if ui.Untrack(ps.titleIn.Focused) {
			ps.focusTitle = 0
			return
		}
		ps.focusTitle--
		ps.titleIn.Focus()
		if ps.selectTitle {
			in.SetTextSelection(0, utf8.RuneCountInString(ps.title))
		}
	})
}

func (a *App) saveTitleSoon() {
	ps := a.page
	if ps == nil {
		return
	}
	if ps.titleTimer != nil {
		ps.titleTimer.Stop()
	}
	ps.titleTimer = a.later(600*time.Millisecond, func() {
		if a.page == ps {
			a.saveTitle()
		}
	})
}

func (a *App) byline(p store.Page) {
	a.mountUI()
	hovered := ui.NewSignal(false)
	row := ui.Row().Key("byline").Style(style.Gap(8), style.Align(style.Center), style.Wrap(true), style.Margin(0, 0, 22))
	row.OnHover(func(in bool) { hovered.Set(in) })
	curPage := func() store.Page {
		if cur := a.pageByID(p.ID); cur != nil {
			return *cur
		}
		return p
	}
	row.Children(func() {
		ui.Text(func() string {
			a.track()
			cp := curPage()
			who := ""
			if cp.CreatedBy == "" || cp.CreatedBy == a.session.UserID {
				who = a.session.DisplayName
			}
			if who == "" {
				who = locales.PageBylineSomeone()
			}
			return locales.PageBylineCreated(who)
		}).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
		ui.Text("·").Style(style.TextColor(theme.C.ChartMuted))
		ui.Text(func() string {
			a.track()
			if a.page != nil && a.page.live != nil && a.page.live.Dirty() {
				return locales.PageBylineSaving()
			}
			return locales.PageBylineEditedAt(humanTime(curPage().UpdatedAt))
		}).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))

		type shareKind struct {
			shared bool
			count  int
		}
		ui.DynamicOn(func() shareKind {
			a.track()
			cp := curPage()
			if a.isShared(cp) {
				return shareKind{shared: true}
			}
			return shareKind{count: a.sharedWith()}
		}, func(sk shareKind) {
			switch {
			case sk.shared:
				ui.Text("·").Style(style.TextColor(theme.C.ChartMuted))
				ui.Text(locales.PageBylineSharedWithYou()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
			case sk.count > 0:
				ui.Text("·").Style(style.TextColor(theme.C.ChartMuted))
				ui.Text(locales.PageBylineSharedWith(sk.count)).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
			}
		})
		a.bylineTags(p, hovered)
	})
}

func (a *App) sharedWith() int {
	if a.page == nil {
		return 0
	}
	n := 0
	for _, m := range a.page.members {
		if m.UserID != a.session.UserID {
			n++
		}
	}
	return n
}

func (a *App) bylineTags(p store.Page, hovered *ui.Signal[bool]) {
	ps := a.page
	ui.Show(func() bool {
		a.track()
		return ps != nil && ps.tagsEditing
	}, func() {
		tagsSig := ui.NewSignalFunc(slices.Clone(ps.tags), slices.Equal)
		in := ui.TokenField(tagsSig, func() []string {
			a.track()
			return a.tagNames()
		}).Label(locales.PageTagsLabel()).AutoFocus()
		in.Element.Key("tags").
			Style(style.FontSize(13), style.MinWidth(220))
		ui.WatchFunc(tagsSig.Get, func(v, _ []string) {
			if slices.Equal(ps.tags, v) {
				return
			}
			ps.tags = slices.Clone(v)
			if err := a.st.SetPageTags(ps.id, ps.tags); err != nil {
				a.toast(locales.SidebarCouldNotSave(err.Error()))
			}
			if q, err := a.st.Page(ps.id); err == nil {
				ps.tags = slices.Clone(q.Tags)
				if !slices.Equal(tagsSig.Peek(), ps.tags) {
					tagsSig.Set(slices.Clone(ps.tags))
				}
			}
			a.reload(store.Change{Table: "pages", PageID: ps.id})
		}, slices.Equal)
		ui.Watch(in.FocusWithin, func(focused, _ bool) {
			if focused {
				ps.tagsFocused = true
			} else if ps.tagsFocused {
				ps.tagsEditing, ps.tagsFocused = false, false
				a.touch()
			}
		})
		in.OnShortcut(0, ui.KeyEscape, func() {
			ps.tagsEditing, ps.tagsFocused = false, false
			a.touch()
		})
	}, func() {
		tagsList := func() []string {
			a.track()
			if cur := a.pageByID(p.ID); cur != nil {
				return cur.Tags
			}
			return p.Tags
		}
		ui.Show(func() bool { return len(tagsList()) > 0 }, func() {
			ui.Text("·").Style(style.TextColor(theme.C.ChartMuted))
			ui.For(tagsList, func(t string) string { return t }, func(t string) {
				tag := t
				tagButton(tag).OnClick(func() {
					a.showTag(tag)
				})
			})
		})
		ui.Show(func() bool {
			a.track()
			return ps != nil && a.canEdit(p.ID)
		}, func() {
			tools(func() {
				bFocused := ui.NewSignal(false)
				b := iconButton("add-tag", "tag", locales.PageAddTag())
				b.Style(
					style.Width(24), style.Height(24), style.Padding(4),
					style.Opacity(func() float32 {
						if hovered.Get() || bFocused.Get() {
							return 1
						}
						return 0
					}),
				)
				b.OnFocus(func(in bool) { bFocused.Set(in) })
				b.OnClick(func() {
					curTags := p.Tags
					if cur := a.pageByID(p.ID); cur != nil {
						curTags = cur.Tags
					}
					ps.tags, ps.tagsEditing, ps.tagsFocused = slices.Clone(curTags), true, false
					a.touch()
				})
			})
		})
	})
}

func humanTime(t time.Time) string { return locales.When(t, time.Now()) }

func (a *App) caretAtEnd() {
	ed := a.page.editor
	var last *doc.Node
	if children := ed.Content.Children; len(children) > 0 {
		last = children[len(children)-1]
		for len(last.Children) > 0 && last.Type != "table" {
			last = last.Children[len(last.Children)-1]
		}
	}
	if last == nil || !last.IsText() {
		p := &doc.Node{ID: doc.NewBlockID(), Type: "paragraph"}
		p.SetDelta(nil)
		ed.Edit(func(c *doc.Content) { c.Children = append(c.Children, p) })
		last = p
	}
	ed.PlaceCaret(last.ID, -1)
	ed.Focus()
}

func (a *App) emptyActions() {
	a.mountUI()
	ui.Column().Key("empty").Style(style.Gap(6), style.Align(style.Start), style.Margin(18, 0, 0)).Children(func() {
		ui.Text(locales.PageStartWith()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(theme.C.TextMuted), style.Margin(0, 0, 4, 2))
		row := func(key, icon, label, hint string, fn func(), menu func(m *ui.Menu)) {
			hovered := ui.NewSignal(false)
			b := ui.ButtonBase().Key(key).Style(
				style.Padding(8, 10), style.Gap(12), style.Radius(8), style.Align(style.Center),
				style.Justify(style.Start), style.Width(style.Fill), style.MaxWidth(420),
				style.Dynamic(func() style.Attr {
					return style.Hover(style.Background(theme.Of().Hover))
				}),
			)
			b.OnHover(func(in bool) { hovered.Set(in) })
			b.Children(func() {
				ui.Box().Style(
					style.Width(30), style.Height(30), style.Radius(8),
					style.Align(style.Center), style.Justify(style.Center),
					style.Background(theme.C.Ground), style.BorderWidth(1), style.BorderColor(theme.C.Divider),
				).Children(func() {
					ui.Icon(theme.Icon(icon)).Style(style.FontSize(15), style.TextColor(theme.C.Icon))
				})
				ui.Column().Style(style.Grow(1), style.Shrink(1)).Children(func() {
					ui.Text(label).Style(style.FontSize(14), style.FontWeight(550), style.TextColor(theme.C.Text), style.SingleLine(true))
					ui.Text(hint).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.SingleLine(true))
				})
				if menu != nil {
					tools(func() {
						more := iconButton("more", "ellipsis", locales.PageTemplateActions()).Style(
							style.Width(24), style.Height(24), style.Padding(4),
							style.Opacity(func() float32 {
								if hovered.Get() {
									return 1
								}
								return 0
							}),
						).IgnoreInput(func() bool { return !hovered.Get() })
						more.Menu(menu)
					})
				}
			})
			if menu != nil {
				b.PopoverMenu(menu)
			}
			b.OnClick(func() {
				fn()
				a.touch()
			})
		}
		row("draft", "sparkles", locales.PageDraftWithAgent(), locales.PageDraftWithAgentHint(), func() {
			a.openPageAgent()
			a.dialogs.focusChat = true
		}, nil)
		row("subpage", "file-plus", locales.PageAddSubpage(), locales.PageAddSubpageHint(), func() { a.addSubpageBlock() }, nil)
		row("upload", "upload", locales.PageUpload(), locales.PageUploadHint(), func() { a.uploadIntoPage() }, nil)
		ui.Show(func() bool {
			a.track()
			if a.page == nil {
				return false
			}
			p := a.pageByID(a.page.id)
			return p != nil && !p.Template
		}, func() {
			a.templateActions(row)
		})
	})
}

func (a *App) panelToggle() {
	a.mountUI()
	lbl := func() string {
		a.track()
		if a.panelOpen {
			return locales.PanelHide()
		}
		return locales.PageShowPanel()
	}
	toggle := iconButton("toggle-panel", "panel-right", lbl)
	toggle.Style(style.Dynamic(func() style.Attr {
		a.track()
		if a.panelOpen {
			pal := theme.Of()
			return style.Of(style.Background(pal.NavSelected), style.TextColor(pal.Text))
		}
		return style.Attr{}
	}))
	toggle.OnClick(func() {
		a.panelOpen = !a.panelOpen
		a.touch()
	})
}

func (a *App) undoRun(sessID string, run *agents.Run) {
	if err := a.hub.UndoRun(sessID, run.ID); err != nil {
		a.toast(locales.PageUndoRunFailed(run.AgentName, err.Error()))
	}
	a.touch()
}

func (a *App) redoRun(sessID string, run *agents.Run) {
	if err := a.hub.RedoRun(sessID, run.ID); err != nil {
		a.toast(locales.PageRedoRunFailed(run.AgentName, err.Error()))
	}
	a.touch()
}

func (a *App) runBar(run *agents.Run) {
	a.mountUI()
	if run.Error != "" || a.dialogs.hideRun == run.ID {
		return
	}
	ui.Row().Key("run-bar").Style(
		style.Attach(style.AnchorBottom, style.AnchorBottom),
		style.Bottom(18), style.Padding(6, 6, 6, 14), style.Gap(10), style.Radius(10),
		style.Align(style.Center),
		style.Dynamic(func() style.Attr {
			pal := theme.Of()
			return style.Of(
				style.Background(pal.Inverse),
				style.TextColor(pal.OnInverse),
				style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: pal.Shadow}),
			)
		}),
	).Children(func() {
		ui.Icon(theme.Icon("sparkles")).Style(style.FontSize(14))
		text := locales.PageRunEdited(run.AgentName, len(uniq(run.BlockIDs())))
		if len(run.BlockIDs()) == 0 && len(run.Edits) > 0 {
			text = locales.PageRunDid(run.AgentName, run.Edits[len(run.Edits)-1].Summary)
		}
		if run.Undone {
			text = locales.PageRunUndone(run.AgentName)
		}
		ui.Text(text).Style(style.FontSize(13), style.FontWeight(500))
		btn := func(key, label string, onClick func()) {
			b := ui.ButtonBase().Key(key).Style(
				style.Height(26), style.Padding(0, 10), style.Radius(7),
				style.Dynamic(func() style.Attr {
					pal := theme.Of()
					return style.Of(
						style.Background(pal.OnInverse.Alpha(0.12)),
						style.Hover(style.Background(pal.OnInverse.Alpha(0.2))),
					)
				}),
			)
			b.Children(func() {
				ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(theme.C.OnInverse))
			})
			b.OnClick(onClick)
		}
		if !run.Undone {
			btn("undo-run", locales.CommonUndo(), func() { a.undoRun(a.page.id, run) })
		} else {
			btn("redo-run", locales.PageRedo(), func() { a.redoRun(a.page.id, run) })
		}
		x := ui.ButtonBase().Key("hide-run").Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(6)).Label(locales.PageDismiss())
		x.Children(func() {
			ui.Icon(theme.Icon("x")).Style(style.FontSize(13), style.TextColor(func() style.Color {
				return theme.Of().OnInverse.Alpha(0.7)
			}))
		})
		x.OnClick(func() {
			a.dialogs.hideRun = run.ID
			clear(a.page.tinted)
			a.page.editor.Refresh()
			a.touch()
		})
	})
}

func (a *App) runningBar(s *agents.Session) {
	a.mountUI()
	var run *agents.Run
	for _, r := range s.Runs {
		if r.Status == "running" || r.Status == "queued" {
			run = r
		}
	}
	ip := a.dialogs.inline
	switch {
	case run == nil, ip != nil && ip.runID == run.ID:
		return
	case run.Surface == "sidebar" && a.panelOpen && a.panelTab == 0 && a.agentScope == 0:
		return
	}
	stoppable := run.Stoppable()
	pad := style.Padding(8, 14)
	if stoppable {
		pad = style.Padding(6, 6, 6, 14)
	}
	bar := ui.Row().Key("running-bar").Style(
		style.Attach(style.AnchorBottom, style.AnchorBottom),
		style.Bottom(18), pad, style.Gap(10), style.Radius(10),
		style.BorderWidth(1), style.Align(style.Center),
		style.Dynamic(func() style.Attr {
			pal := theme.Of()
			return style.Of(
				style.Background(pal.Surface),
				style.BorderColor(pal.AccentSoftBorder),
				style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: pal.Shadow}),
			)
		}),
	)
	bar.Children(func() {
		ui.Spinner().Style(style.Width(14), style.Height(14))
		ui.Text(runProgress(run, locales.PageAgentWorking(run.AgentName))).Style(style.FontSize(13), style.TextColor(theme.C.Text))
		if stoppable {
			rID := run.ID
			button("stop-run", "square-stop", locales.PageStopRun()).Style(style.Height(26)).OnClick(func() {
				a.hub.Stop(a.page.id, rID)
				a.touch()
			})
		}
	})
}

func runProgress(run *agents.Run, working string) string {
	if run.Activity != "" {
		return run.Activity
	}
	if n := len(run.Edits); n > 0 {
		return run.Edits[n-1].Summary + "…"
	}
	return working
}

func uniq(ids []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

type pageNoticeState struct {
	unreadable bool
	conflicts  int
}

func (a *App) pageNotices(pageID string) {
	a.mountUI()
	ui.DynamicOn(func() pageNoticeState {
		a.track()
		if a.page != nil && a.page.live != nil && a.page.live.Unreadable() {
			return pageNoticeState{unreadable: true}
		}
		n := 0
		for _, cf := range a.conflicts {
			if cf.PageID == pageID {
				n++
			}
		}
		return pageNoticeState{conflicts: n}
	}, func(st pageNoticeState) {
		switch {
		case st.unreadable:
			ui.Column().Style(style.Margin(0, 0, 8)).Children(func() {
				notice("warn", "triangle-alert", locales.PageUnreadable(), nil)
			})
		case st.conflicts > 0:
			ui.Column().Style(style.Margin(0, 0, 8)).Children(func() {
				notice("warn", "git-compare", locales.PageConflicts(st.conflicts), func() {
					button("review", "", locales.PageReview()).OnClick(func() {
						a.openSettings("offline")
					})
				})
			})
		}
	})
}

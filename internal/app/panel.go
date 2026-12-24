package app

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"leaflet/internal/agents"
	"leaflet/internal/core"
	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

type panelBodyKey struct {
	pageOpen bool
	pageID   string
	tab      int
}

func (a *App) panel() {
	a.ensureMounted()
	c := ui.Current()
	tabSig := bindPtr(a, &a.panelTab)
	ui.Row().Key("panel-top").Style(
		style.Align(style.Center),
		style.BorderColor(theme.C.Divider),
		style.BorderWidth(0, 0, 1, 0),
		style.Dynamic(func() style.Attr {
			bar := c.TitleBar().Get()
			return style.Of(
				style.Height(max(bar.Height, headerHeight)),
				style.Padding(0, bar.Right+panelTopPadR, 0, panelTopPadL),
			)
		}),
	).DragWindow().Children(func() {
		var tabs ui.Element
		ui.Show(func() bool {
			a.track()
			return a.pageOpen()
		}, func() {
			tabs = ui.Tabs(tabSig, locales.CommonAgent(), locales.PanelTabComments(), locales.PanelTabOutline()).
				Key("panel-tab").
				Style(style.Height(style.Fill), style.Align(style.Stretch), style.NoShrink(true))
		}, func() {
			onlyZero := ui.NewSignal(0)
			tabs = ui.Tabs(onlyZero, locales.CommonAgent()).
				Key("panel-tab").
				Style(style.Height(style.Fill), style.Align(style.Stretch), style.NoShrink(true))
		})
		ui.AfterFrame(func() {
			if tabs.Valid() {
				if w := tabs.Bounds().W; w > 0 && w != a.panelTabsW {
					a.panelTabsW = w
					a.touch()
				}
			}
		})
		ui.Spacer()
	})
	ui.DynamicOn(func() panelBodyKey {
		a.track()
		open := a.pageOpen()
		id := ""
		if open && a.page != nil {
			id = a.page.id
		}
		return panelBodyKey{pageOpen: open, pageID: id, tab: a.panelTab}
	}, func(k panelBodyKey) {
		if !k.pageOpen {
			a.workspacePanel()
			return
		}
		switch k.tab {
		case 0:
			a.agentTab()
		case 1:
			a.commentsPanel()
		default:
			a.outlinePanel()
		}
	})
}

type chatState struct {
	draft string
	input ui.Element
	end   *ui.ScrollState
}

func (cs *chatState) scrollState() *ui.ScrollState {
	if cs.end == nil {
		cs.end = ui.NewScrollState()
	}
	return cs.end
}

type pageDrafts struct {
	chat    chatState
	replies map[string]*threadDraft
}

func (a *App) draftsOf(pageID string) *pageDrafts {
	d := a.drafts[pageID]
	if d == nil {
		if a.drafts == nil {
			a.drafts = map[string]*pageDrafts{}
		}
		d = &pageDrafts{replies: map[string]*threadDraft{}}
		a.drafts[pageID] = d
	}
	return d
}

func sends(k ui.TextKey) bool {
	return k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods == ui.Cmd)
}

func (a *App) agentPanel() {
	ps := a.page
	if ps == nil {
		return
	}
	a.chatView(a.hub.Session(ps.id), &a.draftsOf(ps.id).chat, chatOptions{
		empty: locales.PanelChatEmpty(), placeholder: locales.PanelAskPlaceholder(),
		suggestions: []string{locales.PanelSuggestSummarize(), locales.PanelSuggestStructure(), locales.PanelSuggestGaps(), locales.PanelSuggestChart()},
		send:        func(text string) { a.hub.Chat(ps.id, text, a.focusBlocks()) },
		focus:       &a.dialogs.focusChat,
		scope:       true,
	})
}

type chatOptions struct {
	empty, placeholder string
	suggestions        []string
	send               func(text string)
	focus              *bool
	scope              bool
}

func (a *App) chatView(sess *agents.Session, cs *chatState, o chatOptions) {
	a.ensureMounted()
	ui.Show(func() bool {
		a.track()
		return a.hub == nil || len(a.hub.Options()) == 0
	}, func() {
		ui.Column().Style(style.Grow(1), style.Padding(24), style.Gap(12), style.Justify(style.Center)).Children(func() {
			avatar("", 40, true)
			ui.Text(locales.PanelNoProviderTitle()).Style(style.FontSize(16), style.FontWeight(650), style.TextColor(theme.C.Text))
			ui.Text(locales.PanelNoProviderBody()).
				Style(style.FontSize(13), style.TextColor(theme.C.TextMuted), style.Pretty(true))
			primary("connect", "sparkles", locales.PanelOpenProviders()).OnClick(func() {
				a.openSettings("providers")
			})
		})
	}, func() {
		ui.Column().Key("chat-view:" + sess.PageID).Style(style.Grow(1)).Children(func() {
			a.chatBody(sess, cs, o)
		})
	})
}

type indexedChatMsg struct {
	idx int
	msg *agents.Message
}

func (a *App) chatBody(sess *agents.Session, cs *chatState, o chatOptions) {
	sc := cs.scrollState()
	var prevMaxY float32
	wasNearEnd := true
	ui.AfterFrame(func() {
		y, maxY := ui.Untrack(sc.Y), ui.Untrack(sc.MaxY)
		if maxY != prevMaxY {
			if wasNearEnd {
				sc.ScrollTo(0, math.MaxFloat32)
				y = maxY
			}
			prevMaxY = maxY
		}
		wasNearEnd = y >= maxY-4
	})

	ui.ScrollView().Key("chat:"+sess.PageID).Style(style.Grow(1), style.Padding(14)).TrackScroll(sc).Children(func() {
		ui.Column().Style(style.Gap(14)).Children(func() {
			ui.Show(func() bool {
				a.track()
				return len(sess.Messages) == 0
			}, func() {
				ui.Column().Style(style.Gap(10), style.Padding(12, 2)).Children(func() {
					ui.Text(o.empty).Style(style.FontSize(13.5), style.TextColor(theme.C.TextMuted))
					for i, sug := range o.suggestions {
						sug := sug
						button(fmt.Sprintf("suggest:%d", i), "sparkles", sug).
							Style(style.BorderWidth(1), style.BorderColor(theme.C.Divider), style.Justify(style.Start), style.Height(32)).
							OnClick(func() {
								o.send(sug)
								a.touch()
							})
					}
				})
			})
			ui.For(func() []indexedChatMsg {
				a.track()
				out := make([]indexedChatMsg, len(sess.Messages))
				for i, m := range sess.Messages {
					out[i] = indexedChatMsg{idx: i, msg: m}
				}
				return out
			}, func(it indexedChatMsg) indexedChatMsg {
				return it
			}, func(it indexedChatMsg) {
				a.chatMessage(it.idx, it.msg, sess)
			})
		})
	})

	draftSig := bindPtr(a, &cs.draft)
	send := func() {
		raw := draftSig.Peek()
		if strings.TrimSpace(raw) == "" || sess.Running {
			return
		}
		cs.draft = ""
		draftSig.Set("")
		o.send(raw)
		wasNearEnd = true
		sc.ScrollTo(0, math.MaxFloat32)
		a.touch()
	}

	ui.Column().Key("composer").Style(
		style.Padding(10, 12, 12), style.Gap(8),
		style.BorderColor(theme.C.Divider), style.BorderWidth(1, 0, 0, 0),
	).Children(func() {
		ui.Column().Style(style.Gap(8)).Children(func() {
			in := ui.TextArea(draftSig).Placeholder(o.placeholder).
				OnTextKey(func(k ui.TextKey) bool {
					if !sends(k) {
						return false
					}
					send()
					return true
				})
			in.Element.Key("draft").Ref(&cs.input).Style(style.MinHeight(64), style.MaxHeight(180))

			ui.AfterFrame(func() {
				if o.focus != nil && *o.focus && cs.input.Valid() {
					*o.focus = false
					cs.input.Focus()
				}
			})

			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if o.scope {
					a.scopePicker()
				}
				a.agentPicker(sess)
				tools(func() {
					iconButton("new-chat", "message-square-plus", locales.PanelNewConversation()).
						Disabled(func() bool {
							a.track()
							return sess.Running
						}).
						OnClick(func() {
							a.hub.NewConversation(sess.PageID)
							a.touch()
						})
					ui.Show(func() bool {
						a.track()
						return len(sess.Past) > 0
					}, func() {
						a.pastConversations(sess)
					})
				})
				ui.Spacer()
				ui.Show(func() bool {
					a.track()
					run := chatRun(sess)
					return run != nil && run.Stoppable()
				}, func() {
					stop := primary("stop", "square-stop", "").
						Style(style.Width(28), style.Height(28), style.Padding(0)).
						Label(locales.PageStopRun()).Tooltip(locales.PageStopRun())
					stop.OnClick(func() {
						if run := chatRun(sess); run != nil {
							a.hub.Stop(sess.PageID, run.ID)
						}
						a.touch()
					})
				}, func() {
					b := primary("send", "arrow-up", "").
						Style(style.Width(28), style.Height(28), style.Padding(0)).
						Label(locales.PanelSend())
					b.Disabled(func() bool {
						a.track()
						return strings.TrimSpace(draftSig.Get()) == "" || sess.Running
					})
					b.OnClick(func() {
						send()
					})
				})
			})
		})
	})
}

func chatRun(sess *agents.Session) *agents.Run {
	for i := len(sess.Messages) - 1; i >= 0; i-- {
		if m := sess.Messages[i]; m.Pending {
			return sess.Run(m.RunID)
		}
	}
	return nil
}

func (a *App) focusBlocks() []string {
	if a.page == nil || !ui.Untrack(a.page.editor.Focused) && !a.page.caretSet {
		return nil
	}
	return []string{a.page.editor.FocusBlock()}
}

func (a *App) agentPicker(sess *agents.Session) {
	name := func() string {
		a.track()
		if current, err := a.hub.Resolve(sess.Selected); err == nil {
			return current.Name()
		}
		return locales.PanelNoAgent()
	}
	menuChip("agent-picker", nil, name, locales.CommonAgent(), func(m *ui.Menu) {
		current, err := a.hub.Resolve(sess.Selected)
		for _, o := range a.hub.Options() {
			pID := o.Provider.ID
			m.Item(o.Label()).Radio(err == nil && current.Provider.ID == pID).OnClick(func() {
				sess.Selected = &store.ModelChoice{ProviderID: pID}
				a.settings.DefaultModel = store.ModelChoice{ProviderID: pID}.Encode()
				a.saveSettings()
				a.touch()
			})
		}
		m.Separator()
		m.Item(locales.PanelManageProviders()).OnClick(func() {
			a.openSettings("providers")
		})
	})
}

func (a *App) scopePicker() {
	icon := func() string {
		a.track()
		if a.agentScope == 1 {
			return "layout-grid"
		}
		return "file-text"
	}
	lbl := func() string {
		a.track()
		if a.agentScope == 1 {
			return locales.PanelScopeAll()
		}
		return locales.PanelScopePage()
	}
	menuChip("agent-scope", icon, lbl, locales.PanelScope(), func(m *ui.Menu) {
		for i, choice := range []string{locales.PanelScopePage(), locales.PanelScopeAll()} {
			idx := i
			m.Item(choice).Radio(a.agentScope == idx).OnClick(func() {
				a.agentScope, a.dialogs.focusChat = idx, true
				a.touch()
			})
		}
	}).Style(style.NoShrink(true))
}

func menuChip(key string, icon, label func() string, name string, build func(m *ui.Menu)) ui.Element {
	b := ui.Button("").Key(key).Label(name).Tooltip(label).Style(style.Padding(4, 7), style.Shrink(1), style.MinWidth(0))
	b.Children(func() {
		ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
			if icon != nil {
				ui.Show(func() bool { return icon() != "" }, func() {
					ui.Icon(func() *ui.SVG { return theme.Icon(icon()) }).Style(style.FontSize(13), style.NoShrink(true))
				})
			}
			ui.Text(label).Style(style.FontSize(12), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
			ui.Icon(theme.Icon("chevron-down")).Style(style.FontSize(11), style.NoShrink(true))
		})
	})
	b.Menu(build)
	return b
}

func (a *App) pastConversations(sess *agents.Session) {
	b := iconButton("past-chats", "history", locales.PanelPastConversations()).Disabled(func() bool {
		a.track()
		return sess.Running
	})
	b.Menu(func(m *ui.Menu) {
		for _, p := range sess.Past {
			pID := p.ID
			m.Item(p.Title()).OnClick(func() {
				a.hub.OpenConversation(sess.PageID, pID)
				a.touch()
			})
		}
	})
}

type chatMsgMode uint8

const (
	chatMsgNormal chatMsgMode = iota
	chatMsgStreamed
	chatMsgPending
	chatMsgError
)

type runEditsKey struct {
	show   bool
	runID  string
	edits  int
	undone bool
}

func (a *App) chatMessage(i int, m *agents.Message, sess *agents.Session) {
	ui.Column().Key(fmt.Sprintf("msg:%d", i)).Style(style.Gap(6)).Children(func() {
		if m.Mine {
			ui.Row().Style(style.Justify(style.End)).Children(func() {
				ui.Text(func() string {
					a.track()
					return m.Text
				}).Style(
					style.FontSize(13.5), style.Padding(8, 12), style.Radius(12), style.MaxWidth(280),
					style.Dynamic(func() style.Attr {
						pal := theme.Of()
						return style.Of(
							style.TextColor(pal.OnInverse),
							style.Background(pal.Inverse),
							style.SelectionColor(pal.OnInverse.Alpha(0.3)),
						)
					}),
				).Selectable()
			})
			return
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			avatar("", 20, true)
			ui.Text(func() string {
				a.track()
				if m.AgentName != "" {
					return m.AgentName
				}
				return locales.CommonAgent()
			}).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(theme.C.TextSecondary))
		})
		body := ui.Column().Style(style.PaddingStart(28), style.Gap(8))
		body.Children(func() {
			ui.DynamicOn(func() chatMsgMode {
				a.track()
				switch {
				case m.Streamed:
					return chatMsgStreamed
				case m.Pending:
					return chatMsgPending
				case m.Error:
					return chatMsgError
				default:
					return chatMsgNormal
				}
			}, func(mode chatMsgMode) {
				switch mode {
				case chatMsgStreamed:
					markdownView(func() string {
						a.track()
						return m.Text
					}, &a.md).Style(style.FontSize(13.5))
					ui.Spinner().Style(style.Width(11), style.Height(11))
				case chatMsgPending:
					ui.DynamicOn(func() string {
						a.track()
						return m.Text
					}, func(txt string) {
						shimmer(txt, 13)
					})
				case chatMsgError:
					ui.Text(func() string {
						a.track()
						return m.Text
					}).Style(style.FontSize(13), style.TextColor(theme.C.DangerText)).Selectable()
				default:
					markdownView(func() string {
						a.track()
						return m.Text
					}, &a.md).Style(style.FontSize(13.5))
				}
			})
			ui.DynamicOn(func() runEditsKey {
				a.track()
				run := sess.Run(m.RunID)
				if run == nil || m.Pending || len(run.Edits) == 0 {
					return runEditsKey{}
				}
				return runEditsKey{show: true, runID: run.ID, edits: len(run.Edits), undone: run.Undone}
			}, func(rk runEditsKey) {
				if rk.show {
					if run := sess.Run(rk.runID); run != nil {
						a.runEdits(sess.PageID, run)
					}
				}
			})
		})
	})
}

func (a *App) runEdits(sessID string, run *agents.Run) {
	ui.Row().Style(
		style.Width(style.Fill), style.Gap(4), style.Padding(4),
		style.Radius(8), style.Background(theme.C.AgentSection), style.Align(style.Start),
	).Children(func() {
		ui.Column().Style(style.Grow(1), style.Shrink(1)).Children(func() {
			for j, e := range run.Edits {
				j, e := j, e
				opens := func() bool {
					a.track()
					return !run.Undone && e.PageID != "" && a.pageByID(e.PageID) != nil
				}
				goes := func() bool {
					return opens() || (!run.Undone && len(e.BlockIDs) > 0 && a.page != nil)
				}
				row := ui.ButtonBase().Key(fmt.Sprintf("edit:%d", j)).Style(
					style.Width(style.Fill), style.Height(26), style.Padding(0, 8), style.Gap(6),
					style.Radius(6), style.Justify(style.Start), style.Align(style.Center),
					style.Dynamic(func() style.Attr {
						pal := theme.Of()
						if run.Undone {
							return style.TextColor(pal.TextMuted)
						}
						if goes() {
							return style.Of(
								style.TextColor(pal.AccentText),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(pal.Accent.Alpha(0.08))),
							)
						}
						return style.TextColor(pal.AccentText)
					}),
				).Label(e.Summary)
				row.Children(func() {
					ui.Icon(theme.Icon("check")).Style(style.FontSize(12))
					t := ui.Text(e.Summary).Style(style.FontSize(12.5), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
					if run.Undone {
						t.Style(style.Strikethrough(true))
					}
				})
				row.OnClick(func() {
					switch {
					case opens():
						if sessID == agents.WorkspaceID {
							a.fromWorkspace()
						}
						a.openPage(e.PageID)
						a.touch()
					case goes():
						a.page.editor.PlaceCaret(e.BlockIDs[0], 0)
						a.touch()
					}
				})
			}
		})
		lbl, icon := locales.CommonUndo(), "undo-2"
		if run.Undone {
			lbl, icon = locales.PageRedo(), "redo-2"
		}
		b := ui.ButtonBase().Key("undo").Style(
			style.Height(26), style.Padding(0, 8), style.Gap(5), style.Radius(6), style.Align(style.Center),
			style.Dynamic(func() style.Attr {
				pal := theme.Of()
				return style.Of(
					style.TextColor(pal.TextSecondary),
					style.Hover(style.Background(pal.Accent.Alpha(0.08)), style.TextColor(pal.Text)),
				)
			}),
		).Label(lbl)
		b.Children(func() {
			ui.Icon(theme.Icon(icon)).Style(style.FontSize(13))
			ui.Text(lbl).Style(style.FontSize(12.5), style.FontWeight(500))
		})
		b.OnClick(func() {
			if run.Undone {
				a.redoRun(sessID, run)
			} else {
				a.undoRun(sessID, run)
			}
		})
	})
}

type threadDraft struct {
	text   string
	agents agentPicker
}

const commentLit = 1500 * time.Millisecond

func (a *App) showComments(blockID string) {
	a.panelOpen, a.panelTab = true, 1
	d := &a.dialogs
	d.commentFocus, d.commentAt, d.commentShown = blockID, time.Time{}, false
	if a.revSig != nil {
		a.touch()
	}
}

type commentFocusKey struct {
	focus string
	at    time.Time
}

func (a *App) commentsPanel() {
	a.ensureMounted()
	ps := a.page
	if ps == nil {
		return
	}
	c := ui.Current()
	d := &a.dialogs

	litSig := ui.NewSignal("")
	var stopLit func()
	ui.OnCleanup(func() {
		if stopLit != nil {
			stopLit()
			stopLit = nil
		}
	})
	ui.Watch(func() commentFocusKey {
		a.track()
		return commentFocusKey{focus: d.commentFocus, at: d.commentAt}
	}, func(k, _ commentFocusKey) {
		if stopLit != nil {
			stopLit()
			stopLit = nil
		}
		if k.focus == "" {
			litSig.Set("")
			return
		}
		now := c.Now()
		if d.commentAt.IsZero() {
			d.commentAt = now
		}
		left := commentLit - now.Sub(d.commentAt)
		if left <= 0 {
			d.commentFocus = ""
			litSig.Set("")
			return
		}
		litSig.Set(k.focus)
		stopLit = c.After(left, func() {
			stopLit = nil
			d.commentFocus = ""
			litSig.Set("")
			a.touch()
		})
	})

	ui.ScrollView().Key("comments:"+ps.id).Style(style.Grow(1), style.Padding(12)).Children(func() {
		ui.Column().Style(style.Gap(10)).Children(func() {
			ui.DynamicOn(func() *newComment {
				a.track()
				return a.dialogs.newComment
			}, func(nc *newComment) {
				if nc != nil {
					a.newCommentCard(nc)
				}
			})

			ui.Show(func() bool {
				a.track()
				if a.dialogs.newComment != nil {
					return false
				}
				for _, t := range ps.threads {
					if !t.Root.Resolved {
						return false
					}
				}
				return true
			}, func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(48, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Icon(theme.Icon("message-square")).Style(style.FontSize(26), style.TextColor(theme.C.ChartMuted), style.Margin(0, 0, 4, 0))
					ui.Text(locales.PanelCommentsEmpty()).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(theme.C.Text))
					ui.Text(locales.PanelCommentsEmptyHint()).
						Style(style.FontSize(13), style.TextColor(theme.C.TextMuted), style.TextAlign(style.Center), style.MaxWidth(260), style.Balance(true))
				})
			})

			ui.For(func() []store.Thread {
				a.track()
				var vis []store.Thread
				for _, t := range ps.threads {
					if !t.Root.Resolved || a.dialogs.showResolved {
						vis = append(vis, t)
					}
				}
				return vis
			}, func(t store.Thread) string {
				return t.Root.ID
			}, func(t store.Thread) {
				a.threadCard(t.Root.ID, t, litSig)
			})

			resolvedCount := func() int {
				a.track()
				n := 0
				for _, t := range ps.threads {
					if t.Root.Resolved {
						n++
					}
				}
				return n
			}
			ui.Show(func() bool {
				return resolvedCount() > 0
			}, func() {
				button("toggle-resolved", "", func() string {
					a.track()
					if a.dialogs.showResolved {
						return locales.PanelHideResolved()
					}
					return locales.PanelShowResolved(resolvedCount())
				}).OnClick(func() {
					a.dialogs.showResolved = !a.dialogs.showResolved
					a.touch()
				})
			})
		})
	})
}

func (a *App) refreshComments(ps *pageState) {
	if ps == nil || a.st == nil {
		return
	}
	ps.setThreads(a.st.Threads(ps.id))
	if ps.editor != nil {
		ps.editor.Refresh()
	}
	a.touch()
}

func (a *App) newCommentCard(nc *newComment) {
	ps := a.page
	if ps == nil {
		return
	}
	textSig := bindPtr(a, &nc.text)
	post := func() {
		body := strings.TrimSpace(textSig.Peek())
		if body == "" {
			return
		}
		root, err := a.st.AddComment(ps.id, nc.blockID, body, "", nc.quote, "", "")
		if err != nil {
			a.toast(locales.PanelCouldNotPost(err.Error()))
			return
		}
		a.dialogs.newComment = nil
		a.refreshComments(ps)
		a.agentInComment(root, body)
	}
	card("new-comment", func() {
		ui.Column().Style(style.Padding(12), style.Gap(10)).Children(func() {
			if nc.quote != "" {
				quoteChip(nc.quote)
			}
			in := ui.TextArea(textSig).Placeholder(locales.PanelCommentPlaceholder()).
				OnTextKey(func(k ui.TextKey) bool {
					if nc.agents.key(k) {
						return true
					}
					if !sends(k) {
						return false
					}
					post()
					return true
				})
			in.Element.Key("text").Style(style.MinHeight(64)).AutoFocus()

			a.agentMenu(in, textSig, &nc.agents, &nc.text)
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					a.dialogs.newComment = nil
					a.touch()
				})
				primary("post", "", locales.CommonComment()).
					Disabled(func() bool { return strings.TrimSpace(textSig.Get()) == "" }).
					OnClick(func() {
						post()
					})
			})
		})
	})
}

func quoteChip(quote string) {
	ui.Text(locales.PanelQuote(short(quote, 120))).Style(
		style.FontSize(12.5), style.Italic(true), style.TextColor(theme.C.TextMuted),
		style.Padding(4, 8), style.BorderColor(theme.C.WarnBorder), style.Background(theme.C.WarnBg),
		style.Radius(4), style.BorderWidth(0, 0, 0, 3),
	)
}

type agentPicker struct {
	open    bool
	at      int
	query   string
	n       int
	index   int
	closed  int
	selAt   [2]int
	focused bool
	rev     *ui.Signal[uint64]
	choose  func()
}

func (p *agentPicker) ensureUI() {
	if p.rev == nil {
		p.rev = ui.NewSignal(uint64(0))
	}
}

func (p *agentPicker) touch() {
	p.ensureUI()
	p.rev.Set(p.rev.Peek() + 1)
}

func (p *agentPicker) key(k ui.TextKey) bool {
	if !p.open || k.Mods != 0 {
		return false
	}
	switch k.Key {
	case ui.KeyDown:
		p.index = min(p.index+1, p.n-1)
		p.touch()
	case ui.KeyUp:
		p.index = max(p.index-1, 0)
		p.touch()
	case ui.KeyEnter, ui.KeyTab:
		if p.choose != nil {
			p.choose()
		}
	case ui.KeyEscape:
		p.open, p.closed = false, p.at+1
		p.touch()
	default:
		return false
	}
	return true
}

func mentionAt(in *ui.TextAreaElement, text string) (at int, query string, ok bool) {
	start, end := in.TextSelection()
	if start != end || !ui.Untrack(in.Focused) {
		return 0, "", false
	}
	r := []rune(text)
	caret := min(end, len(r))
	for i := caret - 1; i >= 0 && caret-i <= 25; i-- {
		if unicode.IsSpace(r[i]) {
			return 0, "", false
		}
		if r[i] == '@' {
			if i > 0 && !unicode.IsSpace(r[i-1]) {
				return 0, "", false
			}
			return i, string(r[i+1 : caret]), true
		}
	}
	return 0, "", false
}

type agentMenuWatchKey struct {
	appRev uint64
	rev    uint64
	text   string
	focus  bool
}

type agentMenuState struct {
	connect bool
	at      int
	query   string
	index   int
	count   int
}

func (a *App) agentMenu(in *ui.TextAreaElement, textSig *ui.Signal[string], p *agentPicker, text *string) {
	p.ensureUI()
	openSig := ui.NewSignal(false)
	stateSig := ui.NewSignal(agentMenuState{})
	var curOptions []agents.Option
	var chooseIdx func(int)

	write := func(at int, query, s string) {
		r := []rune(*text)
		end := min(at+1+len([]rune(query)), len(r))
		in.ReplaceText(at, end, s)
		*text = textSig.Peek()
		p.open = false
		p.choose = nil
		openSig.Set(false)
		p.touch()
		a.touch()
	}

	ui.AfterFrame(func() {
		s, e := in.TextSelection()
		f := ui.Untrack(in.Focused)
		if [2]int{s, e} != p.selAt || f != p.focused {
			p.selAt = [2]int{s, e}
			p.focused = f
			p.touch()
		}
	})

	ui.Watch(func() agentMenuWatchKey {
		a.ensureUI()
		return agentMenuWatchKey{
			appRev: a.revSig.Get(),
			rev:    p.rev.Get(),
			text:   textSig.Get(),
			focus:  in.Focused(),
		}
	}, func(k, _ agentMenuWatchKey) {
		at, query, ok := mentionAt(in, k.text)
		if !ok || p.closed != at+1 {
			p.closed = 0
		}
		var options []agents.Option
		var all []agents.Option
		if a.hub != nil {
			all = a.hub.Options()
		}
		if ok {
			q := strings.ToLower(query)
			for _, o := range all {
				if strings.Contains(strings.ToLower(o.Name()), q) {
					options = append(options, o)
				}
			}
		}
		connect := ok && len(all) == 0 && query == ""
		p.n = len(options)
		if connect {
			p.n = 1
		}
		p.open = ok && p.closed == 0 && p.n > 0
		if !p.open {
			p.choose = nil
			curOptions = nil
			if openSig.Peek() {
				openSig.Set(false)
			}
			return
		}
		if at != p.at || query != p.query {
			p.at, p.query, p.index = at, query, 0
		}
		p.index = min(p.index, p.n-1)
		curOptions = options
		chooseIdx = func(i int) {
			if connect {
				write(at, query, "")
				a.openSettings("providers")
				return
			}
			if i >= 0 && i < len(options) {
				write(at, query, "@"+options[i].Name()+" ")
			}
		}
		p.choose = func() { chooseIdx(p.index) }
		stateSig.Set(agentMenuState{
			connect: connect,
			at:      at,
			query:   query,
			index:   p.index,
			count:   p.n,
		})
		if !openSig.Peek() {
			openSig.Set(true)
		}
	})

	ui.Watch(openSig.Get, func(open, was bool) {
		if was && !open && p.open {
			p.open = false
			p.closed = p.at + 1
			p.choose = nil
		}
	})

	ui.PopoverBase(in.Element, openSig, func(panel ui.Element) {
		panel.Style(style.Dynamic(func() style.Attr {
			pal := theme.Of()
			return style.Of(
				style.Width(max(in.Bounds().W, 240)),
				style.Padding(6), style.Gap(1), style.Radius(10),
				style.Background(pal.Surface),
				style.BorderWidth(1), style.BorderColor(pal.Border),
				style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: pal.Shadow}),
			)
		}))
		panel.Children(func() {
			ui.Text(locales.CommonAgents()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(theme.C.TextMuted), style.Padding(8, 10, 4))
			ui.DynamicOn(stateSig.Get, func(ms agentMenuState) {
				row := func(i int, key, icon, lbl, hint string) {
					b := ui.ButtonBase().Key(key).Style(
						style.Gap(10), style.Padding(6, 10), style.Radius(6), style.Align(style.Center),
						style.Dynamic(func() style.Attr {
							pal := theme.Of()
							if i == ms.index {
								return style.Background(pal.NavSelected)
							}
							return style.Hover(style.Background(pal.Hover))
						}),
					).KeepFocus()
					b.Children(func() {
						ui.Box().Style(
							style.Width(26), style.Height(26), style.Align(style.Center), style.Justify(style.Center),
							style.Radius(6), style.Background(theme.C.Ground), style.BorderWidth(1), style.BorderColor(theme.C.Divider),
						).Children(func() {
							ui.Icon(theme.Icon(icon)).Style(style.FontSize(14), style.TextColor(theme.C.Icon))
						})
						ui.Column().Style(style.Grow(1)).Children(func() {
							ui.Text(lbl).Style(style.TextColor(theme.C.Text), style.SingleLine(true))
							if hint != "" {
								ui.Text(hint).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.SingleLine(true))
							}
						})
					})
					b.OnClick(func() {
						if chooseIdx != nil {
							chooseIdx(i)
						}
					})
				}
				if ms.connect {
					row(0, "connect", "sparkles", locales.HostAddAgentProvider(), locales.HostAddAgentProviderHint())
					return
				}
				for i, o := range curOptions {
					row(i, "agent:"+o.Provider.ID, "sparkles", o.Name(), o.Model)
				}
			})
		})
	})
}

func (a *App) threadCard(rootID string, initial store.Thread, litSig *ui.Signal[string]) {
	ps := a.page
	if ps == nil {
		return
	}
	curThread := func() store.Thread {
		for _, th := range ps.threads {
			if th.Root.ID == rootID {
				return th
			}
		}
		return initial
	}
	replies := a.draftsOf(ps.id).replies
	draft := replies[rootID]
	if draft == nil {
		draft = &threadDraft{}
		replies[rootID] = draft
	}
	k := card("thread:"+rootID, func() {
		ui.Column().Style(style.Padding(12), style.Gap(10)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				jump := ui.ButtonBase().Key("jump").Style(style.Grow(1), style.Justify(style.Start))
				jump.Children(func() {
					if initial.Root.Quote != "" {
						quoteChip(initial.Root.Quote)
					} else {
						ui.Text(locales.PanelOnBlock()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
					}
				})
				jump.OnClick(func() {
					ps.editor.PlaceCaret(curThread().Root.BlockID, 0)
					a.touch()
				})
				tools(func() {
					ui.DynamicOn(func() int {
						a.track()
						root := curThread().Root
						mayResolve := a.canEdit(ps.id) || root.AuthorKind == "user" && (root.AuthorID == "" || root.AuthorID == a.session.UserID)
						if !mayResolve {
							return 0
						}
						if root.Resolved {
							return 2
						}
						return 1
					}, func(mode int) {
						switch mode {
						case 2:
							iconButton("reopen", "rotate-ccw", locales.PanelReopen()).OnClick(func() {
								if err := a.st.SetResolved(rootID, false); err != nil {
									a.toast(locales.PanelCouldNotReopen(err.Error()))
									return
								}
								a.refreshComments(ps)
							})
						case 1:
							iconButton("resolve", "check", locales.PanelResolve()).OnClick(func() {
								if err := a.st.SetResolved(rootID, true); err != nil {
									a.toast(locales.PanelCouldNotResolve(err.Error()))
									return
								}
								a.refreshComments(ps)
							})
						}
					})
				})
			})

			ui.For(func() []store.Comment {
				a.track()
				return curThread().All()
			}, func(cm store.Comment) string {
				return cm.ID + ":" + strconv.FormatBool(!cm.DeletedAt.IsZero())
			}, func(cm store.Comment) {
				a.commentRow(cm)
			})

			ui.Show(func() bool {
				a.track()
				return !curThread().Root.Resolved
			}, func() {
				replySig := bindPtr(a, &draft.text)
				send := func() {
					body := strings.TrimSpace(replySig.Peek())
					if body == "" {
						return
					}
					root := curThread().Root
					if _, err := a.st.AddComment(ps.id, root.BlockID, body, root.ID, "", "", ""); err != nil {
						a.toast(locales.PanelCouldNotPost(err.Error()))
						return
					}
					draft.text = ""
					replySig.Set("")
					a.refreshComments(ps)
					a.agentInComment(root, body)
				}
				ui.Row().Style(style.Gap(6), style.Align(style.End)).Children(func() {
					in := ui.TextArea(replySig).Lines(1, 8).Placeholder(locales.PanelReplyPlaceholder()).
						OnTextKey(func(k ui.TextKey) bool {
							if draft.agents.key(k) {
								return true
							}
							if !sends(k) {
								return false
							}
							send()
							return true
						})
					in.Element.Key("reply").Style(style.Grow(1), style.MinHeight(34))

					a.agentMenu(in, replySig, &draft.agents, &draft.text)
					ui.Show(func() bool {
						return strings.TrimSpace(replySig.Get()) != ""
					}, func() {
						tools(func() {
							iconButton("send", "arrow-up", locales.PanelReply()).OnClick(func() {
								send()
							})
						})
					})
				})
			})
		})
	})
	k.Style(style.Dynamic(func() style.Attr {
		pal := theme.Of()
		if lit := litSig.Get(); lit != "" && initial.Root.BlockID == lit {
			return style.Of(style.BorderWidth(1.5), style.BorderColor(pal.WarnBorder))
		}
		return style.Of(style.BorderWidth(1), style.BorderColor(pal.Divider))
	}))
	ui.Watch(litSig.Get, func(lit, _ string) {
		if lit != "" && initial.Root.BlockID == lit && !a.dialogs.commentShown {
			a.dialogs.commentShown = true
			k.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
}

func (a *App) commentRow(cm store.Comment) {
	a.ensureMounted()
	ui.Column().Key(cm.ID).Style(style.Gap(4)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			avatar(cm.AuthorName, 20, cm.AuthorKind == "agent")
			cutTip(ui.Text(cm.AuthorName).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(theme.C.Text), style.SingleLine(true), style.MinWidth(0)), cm.AuthorName)
			ui.Show(func() bool {
				a.track()
				return a.askedBy(cm) != ""
			}, func() {
				ui.Text(func() string {
					a.track()
					return a.askedBy(cm)
				}).Style(style.FontSize(11.5), style.TextColor(theme.C.TextMuted), style.SingleLine(true), style.MinWidth(0))
			})
			if cm.AuthorKind == "guest" {
				ui.Text(locales.PanelViaPublicLink()).Style(style.FontSize(11.5), style.TextColor(theme.C.TextMuted), style.SingleLine(true), style.MinWidth(0))
			}
			ui.Text(humanTime(cm.CreatedAt)).Style(style.FontSize(11.5), style.TextColor(theme.C.TextMuted), style.SingleLine(true), style.NoShrink(true))
			ui.Spacer()
			ui.Show(func() bool {
				a.track()
				mine := cm.AuthorKind == "user" && (cm.AuthorID == "" || cm.AuthorID == a.session.UserID)
				guest := cm.AuthorKind == "guest" && a.page != nil && a.ownsPage(a.page.id)
				return (mine || guest) && cm.DeletedAt.IsZero()
			}, func() {
				tools(func() {
					more := iconButton("more", "ellipsis", locales.PanelCommentActions()).Style(style.Width(20), style.Height(20), style.Padding(2))
					more.PopoverMenuButton(func(m *ui.Menu) {
						m.Item(locales.PanelDeleteComment()).Danger().OnClick(func() {
							if err := a.st.DeleteComment(cm.ID); err != nil {
								a.toast(locales.PanelCouldNotDelete(err.Error()))
								return
							}
							a.refreshComments(a.page)
						})
					}, endMenu)
				})
			})
		})
		if !cm.DeletedAt.IsZero() {
			ui.Text(commentBody(cm)).Style(style.FontSize(13.5), style.TextColor(theme.C.TextMuted), style.PaddingStart(28))
			return
		}
		a.commentText(cm.Body).Style(style.FontSize(13.5), style.PaddingStart(28))
	})
}

var alertTones = [5]string{"info", "tip", "info", "warning", "danger"}

func applyAlertTheme(o *markdown.Options, pal *theme.Palette) {
	if o.Theme == nil {
		o.Theme = &markdown.Theme{}
	}
	for i, tone := range alertTones {
		_, _, o.Theme.Alerts[i], _ = editor.CalloutLook(tone, pal)
	}
}

func markdownView[V ui.StringValue](md V, o *markdown.Options) ui.Element {
	if o == nil {
		o = &markdown.Options{}
	}
	applyAlertTheme(o, theme.Peek())
	ui.Effect(func() {
		applyAlertTheme(o, theme.Of())
	})
	return markdown.View(md, o).Element
}

// codeLink makes code in an agent's answer or a comment a link where it
// names something to open: a page of this workspace, by its link or its
// ID, as an agent may quote one, or a web address.
func (a *App) codeLink(code string) (string, bool) {
	if id, ok := doc.PageLinkID(code); ok {
		return code, a.pageByID(id) != nil
	}
	if a.pageByID(code) != nil {
		return doc.PageLink(code), true
	}
	u, err := url.Parse(code)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" || strings.ContainsFunc(code, unicode.IsSpace) {
		return "", false
	}
	return code, true
}

func (a *App) commentText(body string) ui.Element {
	setMark := func(pal *theme.Palette) {
		if a.commentMD.Theme == nil {
			a.commentMD.Theme = &markdown.Theme{}
		}
		a.commentMD.Theme.Mark = pal.AccentSoft
	}
	setMark(theme.Peek())
	ui.Effect(func() {
		setMark(theme.Of())
	})
	names := []string{"agent"}
	if a.hub != nil {
		for _, o := range a.hub.Options() {
			names = append(names, o.Name())
		}
	}
	md := core.MarkMentions(body, names, func(m string) string { return "<mark><b>" + m + "</b></mark>" })
	return markdownView(md, &a.commentMD)
}

func commentBody(cm store.Comment) string {
	if !cm.DeletedAt.IsZero() {
		return locales.PanelCommentDeleted()
	}
	return cm.Body
}

func (a *App) askedBy(cm store.Comment) string {
	if cm.AuthorKind != "agent" || cm.AuthorID == "" || cm.AuthorID == a.session.UserID {
		return ""
	}
	if a.page != nil {
		for _, m := range a.page.members {
			if m.UserID == cm.AuthorID && m.Name() != "" {
				return locales.PanelAskedBy(m.Name())
			}
		}
	}
	return locales.PanelAskedBySomeone()
}

func (a *App) agentInComment(root store.Comment, body string) {
	agent, mentioned, err := core.CommentAgent(a.hub, body)
	if err != nil {
		a.toast(err.Error())
		return
	}
	if !mentioned {
		return
	}
	a.hub.Start(a.page.id, agents.RunOptions{
		Surface: "comment", Instruction: body, Focus: []string{root.BlockID}, Selection: root.Quote,
		CommentID: root.ID, Agent: &agent,
		Done: func(r *agents.Run) {
			if r.Error != "" {
				a.toast(locales.PanelAgentFailed(r.AgentName, r.Error))
			}
		},
	})
}

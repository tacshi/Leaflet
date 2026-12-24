package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	codeeditor "github.com/egoist/mygo/ui/editor"

	"leaflet/internal/agents"
	"leaflet/internal/core"
	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/menu"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/internal/web"
	"leaflet/locales"
)

type inlinePrompt struct {
	blockID   string
	blocks    []string
	quote     string
	selection bool
	agent     store.ModelChoice
	agentName string
	text      string
	runID     string
	reply     string
	working   bool
	from, to  editor.Pos
	shown     bool
	panel     ui.Element
}

type newComment struct {
	blockID string
	quote   string
	text    string
	agents  agentPicker
}

type dialogs struct {
	app *App

	searchOpen bool
	query      string
	hits       []store.SearchHit
	hitIndex   int
	searches   int
	searched   int
	submitted  bool

	folderOpen   bool
	folder       *store.Folder
	folderParent string
	folderName   string
	folderSelect bool

	tagOpen   bool
	tagOld    string
	tagName   string
	tagSelect bool

	recOpen   bool
	recBlock  string
	recName   string
	recSelect bool

	notesOpen  bool
	notesBlock string
	notesText  string
	notesFile  bool

	speakerOpen  bool
	speakerBlock string
	speakerFrom  string
	speakerLine  int
	speakerName  string

	moveOpen   bool
	movePage   string
	moveFolder string
	moveQuery  string

	historyOpen        bool
	historyPage        string
	historyTitle       string
	history            []store.HistoryEntry
	historyGen         int
	historyPick        int
	historyView        int
	historyDiff        codeeditor.DiffState
	historyDiffOf      string
	historyDiffLoading string
	versionOf          string
	version            *doc.Content
	versionMD          string
	versionErr         error
	sideBySide         bool
	naming             bool
	versionName        string

	shareOpen   bool
	sharePage   string
	pubEmails   string
	pubComments bool

	chartOpen   bool
	chartID     string
	chartEditor *editor.Editor
	chartTitle  string
	chartKind   int
	chartCSV    string
	chartCap    string
	chartError  string

	mapOpen   bool
	mapID     string
	mapEditor *editor.Editor
	mapWas    doc.Map
	mapTitle  string
	mapPlaces string
	mapMode   int
	mapBusy   bool
	mapError  string
	// mapRun counts the map dialog's searches: one that ends after another
	// began, or after the dialog closed, is let go.
	mapRun    int
	mapCancel context.CancelFunc

	cardOpen    bool
	cardID      string
	cardEditor  *editor.Editor
	cardLayout  int
	cardIcon    string
	cardTitle   string
	cardImage   string
	cardFacts   string
	cardNote    string
	cardSources string
	cardError   string

	embedOpen   bool
	embedID     string
	embedTitle  string
	embedHTML   string
	embedHeight string
	embedError  string

	linkOpen      bool
	linkKind      string
	linkID        string
	linkURL       string
	linkError     string
	linkFollowing bool
	linkOpens     int

	sourceOpen bool
	sourceID   string
	sourceKind string
	sourceText string

	inline       *inlinePrompt
	newComment   *newComment
	commentFocus string
	commentAt    time.Time
	commentShown bool
	showResolved bool
	focusChat    bool
	hideRun      string
}

func (d *dialogs) touch() {
	if d.app != nil && d.app.revSig != nil {
		d.app.touch()
	}
}

func (a *App) ensureMountedUI() {
	if currentApp() != a {
		a.mountUI()
	}
}

// canSaveIn reports whether a dialog that edits a block can still save in ed, the open page's editor: not once the page
// can no longer be changed, as when sync takes away the right to edit it while the dialog is open, when the edit would
// show but never be saved. It then says so, and the dialog stays open with what was written in it.
func (a *App) canSaveIn(ed *editor.Editor) bool {
	if ed != nil && !ed.ReadOnly {
		return true
	}
	a.toast(locales.DialogPageReadOnly())
	return false
}

func (d *dialogs) view(a *App) {
	a.ensureMountedUI()
	d.app = a
	a.searchDialog()
	a.folderDialog()
	a.tagDialog()
	a.speakerDialog()
	a.recordingDialog()
	a.videoNotesDialog()
	a.moveDialog()
	a.historyDialog()
	a.shareDialog()
	a.chartDialog()
	a.cardDialog()
	a.mapDialog()
	a.embedDialog()
	a.linkDialog()
	a.sourceDialog()
	ui.Watch(func() bool {
		a.track()
		return d.mapOpen
	}, func(open, _ bool) {
		if !open && d.mapCancel != nil {
			// Closed while it searched, by its ✕, Escape or a click outside.
			d.stopMap()
		}
	})
}

func (a *App) openSearch() {
	a.flush()
	a.dialogs.searchOpen = true
	a.dialogs.query = ""
	a.dialogs.hitIndex = 0
	a.search("")
	if a.revSig != nil {
		a.touch()
	}
}

// submitSearch opens the chosen hit of the query typed: once its results
// are in, when the search is still under way.
func (a *App) submitSearch() {
	d := &a.dialogs
	if d.searched != d.searches {
		d.submitted = true
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	if d.hitIndex >= 0 && d.hitIndex < len(d.hits) {
		a.openHit(d.hits[d.hitIndex])
	}
}

type searchHitItem struct {
	index int
	query string
	hit   store.SearchHit
}

func (a *App) searchDialog() {
	a.ensureMountedUI()
	d := &a.dialogs
	d.app = a
	openSig := bindPtr(a, &d.searchOpen)
	c := ui.Current()
	ui.DialogBase(openSig, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(10, 12, 16, 0.28)), style.Justify(style.Start), style.Padding(90, 0))
		panel.Style(style.Dynamic(func() style.Attr {
			pal := theme.Of()
			w := c.Size().Get().Width
			return style.Of(
				style.Width(min(600, max(w-32, 240))),
				style.Radius(12),
				style.Background(pal.Surface),
				style.BorderWidth(1),
				style.BorderColor(pal.Border),
				style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Color: pal.Shadow}),
				style.Overflow(style.Clip),
			)
		}))

		hitSel := bindPtr(a, &d.hitIndex)
		var hitList *ui.ListElement[searchHitItem, int]

		ui.Row().Style(
			style.Height(52), style.Padding(0, 16), style.Gap(10), style.Align(style.Center),
			style.BorderColor(theme.C.Divider), style.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			qSig := bindPtr(a, &d.query, func(q string) {
				a.search(q)
			})
			in := ui.SearchField(qSig).Placeholder(locales.DialogSearchPlaceholder()).OnSubmit(func() {
				a.submitSearch()
			}).OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != 0 || len(d.hits) == 0 {
					return false
				}
				switch k.Key {
				case ui.KeyDown:
					d.hitIndex = (d.hitIndex + 1) % len(d.hits)
					hitSel.Set(d.hitIndex)
					if hitList != nil {
						hitList.ScrollTo(d.hitIndex, 0)
					}
					a.touch()
					return true
				case ui.KeyUp:
					d.hitIndex = (d.hitIndex - 1 + len(d.hits)) % len(d.hits)
					hitSel.Set(d.hitIndex)
					if hitList != nil {
						hitList.ScrollTo(d.hitIndex, 0)
					}
					a.touch()
					return true
				}
				return false
			})
			in.Key("q").Style(
				style.FontSize(16), style.Grow(1), style.Padding(0),
				style.BorderWidth(0), style.Background(style.Transparent),
			).AutoFocus()

			ui.Text(locales.DialogSearchEscKey()).Style(
				style.FontSize(11), style.TextColor(theme.C.TextMuted),
				style.Padding(2, 6), style.Radius(4),
				style.BorderWidth(1), style.BorderColor(theme.C.Divider),
			)
		})

		ui.Show(func() bool {
			a.track()
			return d.query == "" && len(d.hits) > 0
		}, func() {
			ui.Box().Style(style.Padding(6, 6, 0)).Children(func() {
				label(locales.DialogSearchRecent())
			})
		})

		ui.Show(func() bool {
			a.track()
			return len(d.hits) > 0
		}, func() {
			// KeepFocus keeps the chosen row in the accent while the search field takes the keys that move the choice.
			hitList = ui.List(func() []searchHitItem {
				a.track()
				out := make([]searchHitItem, len(d.hits))
				for i, h := range d.hits {
					out[i] = searchHitItem{index: i, query: d.query, hit: h}
				}
				return out
			}, func(it searchHitItem) int {
				return it.index
			}, func(it searchHitItem, r ui.ListRow) {
				h := it.hit
				r.Element().OnClick(func() {
					a.openHit(h)
				})
				ui.Row().Style(style.Padding(8, 10), style.Gap(12), style.Align(style.Center)).Children(func() {
					icon := map[string]string{"page": "file-text", "template": "layout-template", "recording": "audio-lines", "comment": "message-square"}[h.Kind]
					ui.Icon(theme.Icon(icon)).Style(style.FontSize(15))
					ui.Column().Style(style.Grow(1), style.Shrink(1)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Text(h.Title).Style(style.FontSize(14), style.SingleLine(true), style.Shrink(1))
							if h.Kind == "template" {
								templatePill()
							}
							if h.Kind == "page" {
								ui.Dynamic(func() {
									a.track()
									pg := a.pageByID(h.PageID)
									if pg == nil {
										return
									}
									sel := r.Selected()
									for _, t := range pg.Tags {
										if sel {
											tagChipOnAccent(t)
										} else {
											tagChip(t)
										}
									}
								})
							}
						})
						if h.Snippet != "" {
							ui.Spans(func() []ui.Span {
								pal := theme.Of()
								match := pal.Text
								if r.Selected() {
									match = pal.OnAccent
								}
								return matchSpans(h.Snippet, it.query, match)
							}).Style(style.FontSize(12), style.TextColor(func() style.Color {
								pal := theme.Of()
								if r.Selected() {
									return pal.OnAccent.Alpha(0.75)
								}
								return pal.TextMuted
							}), style.SingleLine(true))
						}
					})
				})
			}).Select(hitSel).KeepFocus().RowLabel(func(it searchHitItem) string {
				return it.hit.Title
			}).OnActivate(func(it searchHitItem) {
				a.openHit(it.hit)
			}).Style(style.MaxHeight(420), style.Padding(6))
			ui.OnCleanup(func() { hitList = nil })
		})

		ui.Dynamic(func() {
			a.track()
			if !d.searchOpen || d.hitIndex < 0 || d.hitIndex >= len(d.hits) {
				return
			}
			t, ok := a.hitTemplate(d.hits[d.hitIndex])
			if !ok {
				return
			}
			ui.Row().Key("template-bar").Style(
				style.Padding(6, 10, 6, 16), style.Gap(10), style.Align(style.Center),
				style.BorderColor(theme.C.Divider), style.BorderWidth(1, 0, 0, 0),
			).Children(func() {
				ui.Text(locales.DialogSearchTemplateEnter()).Style(
					style.FontSize(12), style.TextColor(theme.C.TextMuted),
					style.Grow(1), style.SingleLine(true),
				)
				button("edit-template", "pencil", locales.TemplateEdit()).Style(style.Height(26)).OnClick(func() {
					d.searchOpen = false
					a.editTemplate(t)
					a.touch()
				})
			})
		})

		ui.Box().Children(func() {
			ui.Show(func() bool {
				a.track()
				return d.query != "" && len(d.hits) == 0
			}, func() {
				ui.Column().Style(style.Padding(24), style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Text(func() string {
						a.track()
						return locales.DialogSearchNoMatch(d.query)
					}).Style(style.TextColor(theme.C.TextMuted))
					ui.Show(func() bool {
						a.track()
						return a.hub != nil && a.hub.Available()
					}, func() {
						button("ask", "sparkles", locales.DialogSearchAskAgent()).OnClick(func() {
							q := d.query
							d.searchOpen = false
							sess := agents.WorkspaceID
							if a.page != nil {
								sess = a.page.id
								a.openPageAgent()
							} else {
								a.openWorkspace()
							}
							switch {
							case a.hub.Session(sess).Running:
								a.draftsOf(sess).chat.draft = q
							case a.page != nil:
								a.hub.Chat(a.page.id, q, nil)
							default:
								a.askWorkspace(q)
							}
							a.touch()
						})
					})
				})
			})
		})
	})
}

func matchSpans(text, query string, color style.Color) []ui.Span {
	q := strings.ToLower(strings.TrimSpace(query))
	lower := strings.ToLower(text)
	i := strings.Index(lower, q)
	if q == "" || i < 0 || len(lower) != len(text) {
		return []ui.Span{{Text: text}}
	}
	return []ui.Span{
		{Text: text[:i]},
		{Text: text[i : i+len(q)], Style: style.Of(style.TextColor(color), style.FontWeight(600))},
		{Text: text[i+len(q):]},
	}
}

func (a *App) openHit(h store.SearchHit) {
	a.dialogs.searchOpen = false
	if t, ok := a.hitTemplate(h); ok {
		a.newPageFrom("", "", &t)
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	a.openPage(h.PageID)
	if h.BlockID != "" && a.page != nil && a.page.id == h.PageID {
		a.page.editor.PlaceCaret(h.BlockID, 0)
	}
	if h.Kind == "comment" {
		a.showComments(h.BlockID)
		if a.page != nil && slices.ContainsFunc(a.page.threads, func(t store.Thread) bool { return t.Root.BlockID == h.BlockID && t.Root.Resolved }) {
			a.dialogs.showResolved = true
		}
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (d *dialogs) openRenameFolder(f *store.Folder) {
	d.folderOpen, d.folder, d.folderParent = true, f, ""
	d.folderName = ""
	if f != nil {
		d.folderName, d.folderSelect = f.Name, true
	}
	d.touch()
}

func (d *dialogs) openNewFolder(parentID string) {
	d.folderOpen, d.folder, d.folderParent = true, nil, parentID
	d.folderName = ""
	d.touch()
}

func (a *App) folderDialog() {
	a.ensureMountedUI()
	d := &a.dialogs
	d.app = a
	dialog(&d.folderOpen, 380, func() {
		title := func() string {
			a.track()
			if d.folder != nil {
				return locales.DialogFolderRename()
			}
			return locales.DialogFolderNew()
		}
		dialogHeader(title, locales.DialogFolderSubtitle(), &d.folderOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(14)).Children(func() {
			in := field("name", &d.folderName, locales.DialogFolderName())
			if d.folderSelect {
				d.folderSelect = false
				in.SetTextSelection(0, utf8.RuneCountInString(d.folderName))
			}
			save := func() {
				name := strings.TrimSpace(d.folderName)
				if name == "" {
					return
				}
				if d.folder == nil {
					if _, err := a.st.CreateFolderIn(name, d.folderParent); err != nil {
						a.toast(locales.DialogFolderCreateFailed(err.Error()))
					} else {
						a.showSidebar(tabPages)
					}
				} else {
					if err := a.st.RenameFolder(*d.folder, name); err != nil {
						a.toast(locales.DialogFolderRenameFailed(err.Error()))
					}
				}
				d.folderOpen = false
				a.touch()
			}
			in.OnSubmit(save).AutoFocus()
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.folderOpen = false
					a.touch()
				})
				saveLabel := func() string {
					a.track()
					if d.folder != nil {
						return locales.CommonRename()
					}
					return locales.DialogFolderCreate()
				}
				primary("save", "", saveLabel).OnClick(save)
			})
		})
	})
}

func (d *dialogs) openMove(id string) {
	d.moveOpen, d.movePage, d.moveFolder, d.moveQuery = true, id, "", ""
	d.touch()
}

func (d *dialogs) openMoveFolder(id string) {
	d.moveOpen, d.movePage, d.moveFolder, d.moveQuery = true, "", id, ""
	d.touch()
}

func (a *App) moveDialog() {
	a.ensureMountedUI()
	d := &a.dialogs
	d.app = a
	dialog(&d.moveOpen, 440, func() {
		ui.Watch(func() bool {
			a.track()
			if d.moveFolder == "" {
				return false
			}
			_, ok := a.library().Folder(d.moveFolder)
			return !ok
		}, func(missing, _ bool) {
			if missing {
				d.moveOpen = false
				a.touch()
			}
		})

		title := func() string {
			a.track()
			name := a.pageTitleOf(d.movePage)
			if d.moveFolder != "" {
				if f, ok := a.library().Folder(d.moveFolder); ok {
					name = f.Name
				}
			}
			return locales.DialogMoveTitle(name)
		}
		searchPlaceholder := func() string {
			a.track()
			if d.moveFolder != "" {
				return locales.DialogMoveSearchFolders()
			}
			return locales.DialogMoveSearch()
		}
		dialogHeader(title, locales.DialogMoveSubtitle(), &d.moveOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(10)).Children(func() {
			field("q", &d.moveQuery, locales.DialogMoveSearch()).Placeholder(searchPlaceholder).AutoFocus()
			ui.ScrollView().Style(style.MaxHeight(320)).Children(func() {
				ui.Dynamic(func() {
					a.track()
					lib := a.library()
					if d.moveFolder != "" {
						if _, ok := lib.Folder(d.moveFolder); !ok {
							return
						}
					}
					target := func(key, icon, itemTitle string, depth int, move func() error) {
						row := ui.ButtonBase().Key(key).Style(
							style.Padding(7, 10), style.PaddingStart(10+float32(depth)*16),
							style.Gap(10), style.Radius(7),
							style.Align(style.Center), style.Justify(style.Start), style.Width(style.Fill),
							style.Dynamic(func() style.Attr {
								return style.Hover(style.Background(theme.Of().Hover))
							}),
						)
						row.Children(func() {
							ui.Icon(theme.Icon(icon)).Style(style.FontSize(14), style.TextColor(theme.C.Icon))
							ui.Text(itemTitle).Style(style.FontSize(13.5), style.TextColor(theme.C.Text), style.SingleLine(true))
						})
						row.OnClick(func() {
							if err := move(); err != nil {
								a.toast(locales.SidebarCouldNotMove(err.Error()))
							} else {
								d.moveOpen = false
								a.touch()
							}
						})
					}
					q := strings.ToLower(d.moveQuery)
					folders, depths := lib.FolderOrder()
					if id := d.moveFolder; id != "" {
						if q == "" {
							target("top", "file-text", locales.DialogMoveTopLevel(), 0, func() error { return a.st.MoveFolder(id, "", "") })
						}
						for i, f := range folders {
							if lib.FolderUnder(f.ID, id) || q != "" && !strings.Contains(strings.ToLower(f.Name), q) {
								continue
							}
							depth := depths[i]
							if q != "" {
								depth = 0
							}
							folderID := f.ID
							target("folder:"+folderID, "folder", f.Name, depth, func() error {
								return a.st.MoveFolder(id, folderID, "")
							})
						}
						return
					}
					movePage := func(parent, folder string) func() error {
						return func() error {
							err := a.pageCore().MovePage(d.movePage, parent, func() error {
								return a.st.MovePage(d.movePage, parent, folder, "")
							})
							switch {
							case err != nil:
							case parent != "":
								a.treeOpen("page", parent)
							}
							return err
						}
					}
					if q == "" && a.canMoveInside(d.movePage, "") {
						target("top", "file-text", locales.DialogMoveTopLevel(), 0, movePage("", ""))
						for i, f := range folders {
							target("folder:"+f.ID, "folder", f.Name, depths[i], movePage("", f.ID))
						}
					}
					for _, p := range a.pages {
						if !a.canMoveInside(d.movePage, "page:"+p.ID) {
							continue
						}
						if q != "" && !strings.Contains(strings.ToLower(p.DisplayTitle()), q) {
							continue
						}
						target("page:"+p.ID, "file-text", p.DisplayTitle(), 0, movePage(p.ID, ""))
					}
				})
			})
		})
	})
}

func (a *App) openHistory(id string) {
	if a.page != nil && a.page.id == id {
		a.savePage()
	}
	d := &a.dialogs
	d.historyGen++
	gen := d.historyGen
	d.historyOpen, d.historyPage, d.historyPick, d.historyDiffOf, d.historyDiffLoading, d.versionOf, d.naming = true, id, 0, "", "", "", false
	d.historyTitle = a.pageTitleOf(id)
	d.history = nil
	st, needTitle := a.st, d.historyTitle == ""
	var title string
	var history []store.HistoryEntry
	a.offMain(func() {
		if needTitle {
			if p, err := st.Page(id); err == nil && p.PurgedAt.IsZero() {
				title = p.DisplayTitle()
			}
		}
		history, _ = st.History(id)
	}, func() {
		if d.historyGen != gen || !d.historyOpen || d.historyPage != id {
			return
		}
		if title != "" && d.historyTitle == "" {
			d.historyTitle = title
		}
		d.history = history
		d.historyDiffOf, d.historyDiffLoading = "", ""
		if a.revSig != nil {
			a.touch()
		}
	})
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) nameVersion(name string) {
	d := &a.dialogs
	if strings.TrimSpace(name) == "" {
		return
	}
	if err := a.pageCore().NameVersion(d.historyPage, name); err != nil {
		a.toast(locales.DialogHistoryKeepFailed(err.Error()))
		return
	}
	reread(&d.history, func() ([]store.HistoryEntry, error) { return a.st.History(d.historyPage) })
	d.historyPick, d.historyDiffOf, d.historyDiffLoading, d.versionOf, d.naming, d.versionName = 0, "", "", "", false, ""
	if a.revSig != nil {
		a.touch()
	}
}

func historyDays(history []store.HistoryEntry) [][]int {
	var days [][]int
	for i, h := range history {
		if i > 0 {
			y, m, d := h.CreatedAt.Local().Date()
			py, pm, pd := history[i-1].CreatedAt.Local().Date()
			if y == py && m == pm && d == pd {
				days[len(days)-1] = append(days[len(days)-1], i)
				continue
			}
		}
		days = append(days, []int{i})
	}
	return days
}

func (a *App) historyRow(i int) {
	d := &a.dialogs
	h := d.history[i]
	named := h.Reason == "manual"
	row := ui.ButtonBase().Key(h.ID).Style(
		style.Padding(8, 10), style.Radius(7), style.Justify(style.Start), style.Gap(8), style.Align(style.Start),
		style.Dynamic(func() style.Attr {
			a.track()
			pal := theme.Of()
			if i == d.historyPick {
				return style.Background(pal.NavSelected)
			}
			return style.Hover(style.Background(pal.Hover))
		}),
	)
	row.Children(func() {
		ui.Column().Style(style.Gap(2), style.Grow(1)).Children(func() {
			ui.Text(locales.DialogHistoryTime(h.CreatedAt)).Style(style.FontSize(13.5), style.FontWeight(550), style.TextColor(theme.C.Text))
			if named {
				ui.Text(core.HistoryLabel(h)).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(theme.C.AccentText), style.MaxLines(2))
			} else {
				ui.Text(core.HistoryLabel(h)).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.MaxLines(2))
			}
		})
		if named {
			ui.Icon(theme.Icon("bookmark")).Style(style.FontSize(13), style.TextColor(theme.C.AccentText))
		}
	})
	row.OnClick(func() {
		d.historyPick = i
		a.touch()
	})
}

type historySyncKey struct {
	entryID    string
	pageID     string
	gen        int
	view       int
	sideBySide bool
}

type historyListKey struct {
	gen   int
	count int
	first string
}

type historyDiffMountKey struct {
	of    string
	split bool
}

func (a *App) pickedHistory() (store.HistoryEntry, bool) {
	d := &a.dialogs
	if len(d.history) == 0 {
		return store.HistoryEntry{}, false
	}
	idx := min(max(d.historyPick, 0), len(d.history)-1)
	return d.history[idx], true
}

func (a *App) historyDialog() {
	a.ensureMountedUI()
	d := &a.dialogs
	d.app = a
	dialog(&d.historyOpen, 860, func() {
		ui.Watch(func() historySyncKey {
			a.track()
			h, ok := a.pickedHistory()
			if !ok {
				return historySyncKey{}
			}
			return historySyncKey{
				entryID:    h.ID,
				pageID:     d.historyPage,
				gen:        d.historyGen,
				view:       d.historyView,
				sideBySide: d.sideBySide,
			}
		}, func(k, _ historySyncKey) {
			if k.entryID == "" {
				return
			}
			h, ok := a.pickedHistory()
			if !ok {
				return
			}
			content, _, err := a.historyVersion(h)
			if err == nil && k.view == 1 {
				a.historyDiff(h, content)
			}
		})

		dialogHeader(locales.DialogHistoryTitle(), func() string {
			a.track()
			return d.historyTitle
		}, &d.historyOpen)
		ui.Row().Style(
			style.Height(500), style.Align(style.Stretch),
			style.BorderColor(theme.C.Divider), style.BorderWidth(1, 0, 0, 0),
		).Children(func() {
			ui.Column().Style(style.Width(250), style.BorderColor(theme.C.Divider), style.BorderWidth(0, 1, 0, 0)).Children(func() {
				ui.Show(func() bool {
					a.track()
					return a.canEdit(d.historyPage)
				}, func() {
					ui.Column().Style(style.Padding(8, 8, 4)).Children(func() {
						ui.Show(func() bool {
							a.track()
							return !d.naming
						}, func() {
							button("name-version", "bookmark", locales.DialogHistoryNameVersion()).Style(style.Justify(style.Start), style.Width(style.Fill)).OnClick(func() {
								d.naming = true
								a.touch()
							})
						}, func() {
							in := field("version-name", &d.versionName, locales.DialogHistoryNamePlaceholder())
							in.OnSubmit(func() {
								a.nameVersion(d.versionName)
							}).OnTextKey(func(k ui.TextKey) bool {
								if k.Mods == 0 && k.Key == ui.KeyEscape {
									d.naming, d.versionName = false, ""
									a.touch()
									return true
								}
								return false
							}).AutoFocus()
						})
					})
				})
				ui.ScrollView().Style(style.Grow(1), style.Padding(0, 6, 6)).Children(func() {
					ui.Show(func() bool {
						a.track()
						return len(d.history) == 0
					}, func() {
						ui.Text(locales.DialogHistoryEmpty()).Style(
							style.FontSize(12.5), style.TextColor(theme.C.TextMuted), style.Padding(8, 10),
						)
					})
					ui.DynamicOn(func() historyListKey {
						a.track()
						first := ""
						if len(d.history) > 0 {
							first = d.history[0].ID + ":" + d.history[0].Label
						}
						return historyListKey{gen: d.historyGen, count: len(d.history), first: first}
					}, func(k historyListKey) {
						if k.count == 0 {
							return
						}
						for _, day := range historyDays(d.history) {
							if len(day) == 0 || day[0] >= len(d.history) {
								continue
							}
							dayIndices := day
							firstEntry := d.history[dayIndices[0]]
							ui.Column().Key(firstEntry.ID + ":day").Children(func() {
								ui.Text(locales.Day(firstEntry.CreatedAt, time.Now())).Style(
									style.FontSize(11.5), style.FontWeight(650),
									style.TextColor(theme.C.TextMuted), style.Width(style.Fill),
									style.Background(theme.C.Surface),
									style.Position(style.Sticky), style.Top(0),
									style.Padding(10, 10, 4),
								)
								for _, idx := range dayIndices {
									if idx < len(d.history) {
										a.historyRow(idx)
									}
								}
							})
						}
					})
				})
			})

			ui.Show(func() bool {
				a.track()
				return len(d.history) > 0
			}, func() {
				ui.Column().Style(style.Grow(1)).Children(func() {
					ui.Show(func() bool {
						a.track()
						h, ok := a.pickedHistory()
						if !ok {
							return false
						}
						if d.versionOf == h.ID {
							return d.versionErr != nil
						}
						_, err := doc.Decode(h.Content)
						return err != nil
					}, func() {
						ui.Text(locales.DialogHistoryUnreadable()).Style(
							style.FontSize(13), style.TextColor(theme.C.TextMuted),
							style.Padding(18, 24), style.Grow(1),
						)
						ui.Row().Style(
							style.Padding(12, 16), style.Justify(style.End),
							style.BorderColor(theme.C.Divider), style.BorderWidth(1, 0, 0, 0),
						).Children(func() {
							button("close", "", locales.CommonClose()).OnClick(func() {
								d.historyOpen = false
								a.touch()
							})
						})
					}, func() {
						ui.Row().Style(
							style.Padding(10, 16), style.Gap(10), style.Align(style.Center),
							style.BorderColor(theme.C.Divider), style.BorderWidth(0, 0, 1, 0),
						).Children(func() {
							viewSig := bindPtr(a, &d.historyView)
							ui.Segmented(viewSig, locales.DialogHistoryThisVersion(), locales.DialogHistoryChangesSince()).Key("history-view")
							ui.Spacer()
							ui.Show(func() bool {
								a.track()
								return d.historyView == 1
							}, func() {
								a.historyStats()
								a.historySteps()
								tools(func() {
									sideSig := bindPtr(a, &d.sideBySide)
									side := ui.Toggle(sideSig, "").Key("side-by-side").Label(locales.DialogHistorySideBySide()).Tooltip(locales.DialogHistorySideBySide())
									side.Children(func() { ui.Icon(theme.Icon("columns-2")).Style(style.FontSize(16)) })
								})
							})
						})

						ui.Show(func() bool {
							a.track()
							return d.historyView == 1
						}, func() {
							a.historyChanges()
						}, func() {
							ui.ScrollView().Style(style.Grow(1), style.Padding(18, 24)).Children(func() {
								ui.DynamicOn(func() string {
									a.track()
									h, ok := a.pickedHistory()
									if !ok {
										return ""
									}
									if d.versionOf == h.ID {
										return d.versionMD
									}
									if content, err := doc.Decode(h.Content); err == nil {
										return doc.PageMarkdown("", content, a.markdownOptions())
									}
									return ""
								}, func(md string) {
									markdownView(md, &a.pageMD).Style(
										style.Font(func() string {
											theme.FontsChosen()
											return theme.PageFamily(md)
										}),
										style.FontSize(15),
									)
								})
							})
						})

						ui.Row().Style(
							style.Padding(12, 16), style.Justify(style.End), style.Gap(8),
							style.BorderColor(theme.C.Divider), style.BorderWidth(1, 0, 0, 0),
						).Children(func() {
							button("close", "", locales.CommonClose()).OnClick(func() {
								d.historyOpen = false
								a.touch()
							})
							primary("restore", "history", locales.DialogHistoryRestore()).Disabled(func() bool {
								a.track()
								return !a.canEdit(d.historyPage)
							}).OnClick(func() {
								h, ok := a.pickedHistory()
								if !ok {
									return
								}
								a.restoreVersion(d.historyPage, h.ID)
								d.historyOpen = false
								a.touch()
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) historyVersion(h store.HistoryEntry) (*doc.Content, string, error) {
	d := &a.dialogs
	if d.versionOf != h.ID {
		d.versionOf, d.versionMD = h.ID, ""
		if d.version, d.versionErr = doc.Decode(h.Content); d.versionErr == nil {
			d.versionMD = doc.PageMarkdown("", d.version, a.markdownOptions())
		}
	}
	return d.version, d.versionMD, d.versionErr
}

func (a *App) historyDiff(h store.HistoryEntry, content *doc.Content) *codeeditor.DiffState {
	d := &a.dialogs
	wantLayout := codeeditor.DiffUnified
	if d.sideBySide {
		wantLayout = codeeditor.DiffSplit
	}
	if d.historyDiffOf != h.ID && d.historyDiffLoading != h.ID {
		d.historyDiffLoading = h.ID
		gen, pageID, entryID := d.historyGen, d.historyPage, h.ID
		st := a.st
		old := doc.PageMarkdown("", content, a.markdownOptions())
		mdOpts := a.markdownOptions()
		var cur string
		a.offMain(func() {
			now := st.Content(pageID)
			if now == nil {
				now = doc.Empty()
			}
			cur = doc.PageMarkdown("", now, mdOpts)
		}, func() {
			if d.historyGen != gen || d.historyPage != pageID {
				return
			}
			if d.historyDiffLoading == entryID {
				d.historyDiffLoading = ""
			}
			layout := codeeditor.DiffUnified
			if d.sideBySide {
				layout = codeeditor.DiffSplit
			}
			d.historyDiff.Old = codeeditor.NewBuffer(old)
			d.historyDiff.New = codeeditor.NewBuffer(cur)
			d.historyDiff.Wrap = true
			d.historyDiff.NoLineNumbers = true
			// So stepping to the last change brings it to the middle too.
			d.historyDiff.ScrollPastEnd = true
			d.historyDiff.Font = codeeditor.Font{Family: theme.PageFamily(old + cur), Size: 14}
			d.historyDiff.Layout = layout
			d.historyDiff.CollapseAll()
			d.historyDiffOf = entryID
			if a.revSig != nil {
				a.touch()
			}
		})
	} else if d.historyDiff.Layout != wantLayout {
		d.historyDiff.Layout = wantLayout
		d.historyDiff.Refresh()
	}
	return &d.historyDiff
}

func (a *App) historyStats() {
	d := &a.dialogs
	ui.Show(func() bool {
		a.track()
		if d.historyDiffOf == "" {
			return false
		}
		added, deleted := d.historyDiff.Stats()
		return added != 0 || deleted != 0
	}, func() {
		ui.Row().Style(style.Gap(8)).Children(func() {
			ui.Text(func() string {
				a.track()
				added, _ := d.historyDiff.Stats()
				return "+" + strconv.Itoa(added)
			}).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(theme.C.OkText))
			ui.Text(func() string {
				a.track()
				_, deleted := d.historyDiff.Stats()
				return "−" + strconv.Itoa(deleted)
			}).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(theme.C.DangerText))
			ui.Text(func() string {
				a.track()
				added, deleted := d.historyDiff.Stats()
				return locales.DialogHistoryLines(added + deleted)
			}).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
		})
	})
}

// historySteps goes from one change to the next, and says which one the
// caret is at, as "2 of 5". The buttons give the keyboard back to the diff,
// where ⌘F8 and ⇧⌘F8 step on.
func (a *App) historySteps() {
	d := &a.dialogs
	ui.Show(func() bool {
		a.track()
		return d.historyDiffOf != "" && len(d.historyDiff.Hunks()) > 0
	}, func() {
		ui.Box().Style(style.Width(1), style.Height(16), style.Background(theme.C.Divider))
		ui.Show(func() bool {
			a.track()
			if len(d.historyDiff.Hunks()) == 0 {
				return false
			}
			i, _ := d.historyDiff.CurrentHunk()
			return i >= 0
		}, func() {
			ui.Text(func() string {
				a.track()
				n := len(d.historyDiff.Hunks())
				i, _ := d.historyDiff.CurrentHunk()
				if i < 0 || n == 0 {
					return ""
				}
				return locales.DialogHistoryChangeOf(i+1, n)
			}).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted), style.SingleLine(true))
		})
		step := func(to int) {
			d.historyDiff.GoToHunk(to)
			d.historyDiff.Focus()
			a.touch()
		}
		tools(func() {
			up := iconButton("previous-change", "chevron-up", locales.DialogHistoryPreviousChange()).KeepFocus().Disabled(func() bool {
				a.track()
				_ = d.historyDiff.Hunks()
				i, inside := d.historyDiff.CurrentHunk()
				prev := i - 1
				if !inside {
					prev = i
				}
				return prev < 0
			})
			up.OnClick(func() {
				i, inside := d.historyDiff.CurrentHunk()
				prev := i - 1
				if !inside {
					prev = i
				}
				step(prev)
			})
			down := iconButton("next-change", "chevron-down", locales.DialogHistoryNextChange()).KeepFocus().Disabled(func() bool {
				a.track()
				n := len(d.historyDiff.Hunks())
				i, _ := d.historyDiff.CurrentHunk()
				return i+1 >= n
			})
			down.OnClick(func() {
				i, _ := d.historyDiff.CurrentHunk()
				step(i + 1)
			})
		})
	})
}

func (a *App) historyChanges() {
	d := &a.dialogs
	ui.Show(func() bool {
		a.track()
		if d.historyDiffOf == "" {
			return true
		}
		added, deleted := d.historyDiff.Stats()
		return added == 0 && deleted == 0
	}, func() {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(locales.DialogHistoryNoChanges()).Style(style.TextColor(theme.C.TextMuted))
		})
	}, func() {
		ui.Box().Style(style.Grow(1), style.Padding(8, 0, 0, 8)).Children(func() {
			ui.DynamicOn(func() historyDiffMountKey {
				a.track()
				return historyDiffMountKey{of: d.historyDiffOf, split: d.sideBySide}
			}, func(k historyDiffMountKey) {
				if k.of == "" {
					return
				}
				codeeditor.DiffView(&d.historyDiff).Style(style.Width(style.Fill), style.Height(style.Fill))
			})
		})
	})
}

func (a *App) restoreVersion(pageID, id string) {
	kept, ok := a.putBackVersion(pageID, id)
	if !ok {
		return
	}
	if kept == "" {
		a.toast(locales.DialogHistoryRestored())
		return
	}
	a.toastAction(locales.DialogHistoryRestored(), locales.CommonUndo(), func() { a.putBackVersion(pageID, kept) })
}

func (a *App) putBackVersion(pageID, id string) (kept string, ok bool) {
	kept, run, err := a.pageCore().RestoreVersion(pageID, id)
	if err != nil {
		a.toast(locales.DialogHistoryRestoreFailed(err.Error()))
		return "", false
	}
	if ed := a.openEditor(pageID); ed != nil {
		if run != "" {
			a.dialogs.hideRun = run
		}
		clear(a.page.tinted)
		ed.Select(ed.Caret(), ed.Caret())
	}
	if a.revSig != nil {
		a.touch()
	}
	return kept, true
}

func (a *App) openShare(id string) {
	d := &a.dialogs
	d.shareOpen, d.sharePage = true, id
	d.pubEmails, d.pubComments = "", false
	if p := a.pub; p != nil && p.page == id {
		p.mu.Lock()
		d.pubEmails, d.pubComments = strings.Join(p.emails, ", "), p.comments
		p.mu.Unlock()
	}
	a.checkCloudflared()
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) shareDialog() {
	a.ensureMountedUI()
	d := &a.dialogs
	d.app = a
	dialog(&d.shareOpen, 480, func() {
		dialogHeader(func() string {
			a.track()
			return locales.DialogShareTitle(a.pageTitleOf(d.sharePage))
		}, "", &d.shareOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(14)).Children(func() {
			ui.Show(func() bool {
				a.track()
				return a.ownsPage(d.sharePage)
			}, func() {
				a.publicLink()
				ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(theme.C.Divider))
			}, func() {
				notice("info", "info", locales.DialogShareOwnerOnly(), nil)
			})
			a.appLink()
		})
	})
}

// appLink is the Share dialog's section of the page's link in the app,
// leaflet://page/…, apart from its public link on the web: it opens the
// page for those who can see it already.
func (a *App) appLink() {
	c := ui.Current()
	ui.Column().Style(style.Gap(6), style.Width(style.Fill)).Children(func() {
		label(locales.DialogShareAppLink())
		ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			ui.Text(locales.DialogShareAppLinkHint()).Style(
				style.FontSize(12), style.TextColor(theme.C.TextMuted),
				style.Grow(1), style.Shrink(1),
			)
			button("copy", "link", locales.DialogShareCopyLink()).Style(style.NoShrink(true)).OnClick(func() {
				c.WriteClipboard(doc.PageLink(a.dialogs.sharePage))
				c.Toast(locales.DialogShareLinkCopied())
			})
		})
	})
}

const cloudflaredDownloads = "https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/"

func (a *App) publicLink() {
	d := &a.dialogs
	label(locales.PubTitle())
	ui.DynamicOn(func() string {
		a.track()
		p := a.pub
		cf := a.cloudflared
		switch {
		case p == nil && !cf.checked:
			return "checking"
		case p == nil && cf.path == "":
			return "install"
		case p != nil && p.page != d.sharePage:
			return "other:" + p.page
		default:
			return "ready"
		}
	}, func(mode string) {
		switch {
		case mode == "checking":
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spinner().Style(style.Width(14), style.Height(14))
				ui.Text(locales.PubChecking()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
			})
		case mode == "install":
			a.installCloudflared()
		case strings.HasPrefix(mode, "other:"):
			notice("info", "globe", func() string {
				a.track()
				if a.pub == nil {
					return ""
				}
				return locales.PubOtherPage(a.pageTitleOf(a.pub.page))
			}, func() {
				button("stop-other", "", locales.PubStop()).OnClick(func() {
					a.stopPub()
					a.touch()
				})
			})
		default:
			a.publicLinkReady()
		}
	})
}

func (a *App) publicLinkReady() {
	c := ui.Current()
	d := &a.dialogs
	start := func() {
		emails := splitEmails(d.pubEmails)
		if validEmails(emails) {
			a.startPub(d.sharePage, emails, d.pubComments)
		}
	}

	pubOn := ui.NewSignal(a.pub != nil)
	ui.Watch(func() bool {
		a.track()
		return a.pub != nil
	}, func(on, _ bool) {
		if pubOn.Peek() != on {
			pubOn.Set(on)
		}
	})

	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			ui.Text(locales.PubShare()).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(theme.C.Text))
			ui.Text(locales.PubShareDesc()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
		})
		ui.Switch(pubOn, "").Key("pub").Label(locales.PubShare()).Disabled(func() bool {
			a.track()
			return a.pub == nil && !validEmails(splitEmails(d.pubEmails))
		}).OnChange(func() {
			if pubOn.Peek() {
				start()
			} else {
				a.stopPub()
			}
			a.touch()
		})
	})

	ui.DynamicOn(func() string {
		a.track()
		if a.pub == nil {
			return ""
		}
		return a.pub.state
	}, func(state string) {
		switch state {
		case "starting":
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spinner().Style(style.Width(14), style.Height(14))
				ui.Text(locales.PubStartingLink()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
			})
		case "live":
			ui.Row().Style(style.Gap(14), style.Align(style.Start), style.Width(style.Fill)).Children(func() {
				ui.DynamicOn(func() *ui.Bitmap {
					a.track()
					if a.pub != nil {
						return a.pub.qr
					}
					return nil
				}, func(qr *ui.Bitmap) {
					if qr != nil {
						ui.Image(qr).Style(
							style.Width(112), style.Height(112), style.Radius(8),
							style.BorderWidth(1), style.BorderColor(theme.C.Divider),
						).Label(locales.PubQRCode())
					}
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(8)).Children(func() {
					ui.Row().Style(
						style.Padding(6, 6, 6, 10), style.Gap(8), style.Radius(8),
						style.BorderWidth(1), style.BorderColor(theme.C.Divider),
						style.Background(theme.C.Ground), style.Align(style.Center),
					).Children(func() {
						ui.Text(func() string {
							a.track()
							if a.pub != nil {
								return a.pub.url
							}
							return ""
						}).Selectable().Style(style.FontSize(12.5), style.TextColor(theme.C.Text), style.Grow(1), style.MinWidth(0))
						tools(func() {
							iconButton("copy-link", "copy", locales.CommonCopy()).OnClick(func() {
								if a.pub != nil {
									c.WriteClipboard(a.pub.url)
									c.Toast(locales.PubLinkCopied())
								}
							})
						})
					})
					ui.Text(func() string {
						a.track()
						if a.pub != nil && len(a.pub.emails) > 0 {
							return locales.PubOnlyEmails()
						}
						return locales.PubAnyone()
					}).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
				})
			})
		case "failed":
			notice("danger", "triangle-alert", locales.PubStopped(), func() {
				ui.Show(func() bool {
					a.track()
					return a.pub != nil && a.pub.err != ""
				}, func() {
					ui.Text(func() string {
						a.track()
						if a.pub != nil {
							return a.pub.err
						}
						return ""
					}).Selectable().Style(style.Font("monospace"), style.FontSize(11.5), style.TextColor(theme.C.DangerText))
				})
				button("retry", "", locales.CommonRetry()).Disabled(func() bool {
					a.track()
					return !validEmails(splitEmails(d.pubEmails))
				}).OnClick(func() {
					start()
					a.touch()
				})
			})
		}
	})

	ui.Column().Style(style.Gap(6), style.Width(style.Fill)).Children(func() {
		ui.Show(func() bool {
			a.track()
			cf := a.cloudflared
			return !cf.canRestrict() && cf.path != ""
		}, func() {
			ui.Text(locales.PubEmailsUpdate(cloudflaredMailVersion)).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
		}, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
				growField("emails", &d.pubEmails, locales.PubEmails())
				ui.Show(func() bool {
					a.track()
					p := a.pub
					return p != nil && p.state != "failed" && !slices.Equal(splitEmails(d.pubEmails), p.emails)
				}, func() {
					primary("apply", "", locales.PubApply()).Disabled(func() bool {
						a.track()
						return !validEmails(splitEmails(d.pubEmails))
					}).OnClick(func() {
						start()
						a.touch()
					})
				})
			})
			ui.Show(func() bool {
				a.track()
				return !validEmails(splitEmails(d.pubEmails))
			}, func() {
				ui.Text(locales.PubEmailsInvalid()).Style(style.FontSize(12), style.TextColor(theme.C.DangerText))
			}, func() {
				ui.Text(locales.PubEmailsHint()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
			})
		})
	})

	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			ui.Text(locales.PubComments()).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(theme.C.Text))
			ui.Text(locales.PubCommentsDesc()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
		})
		toggleSwitch("pub-comments", locales.PubComments(), &d.pubComments, func(on bool) {
			a.setPubComments(on)
		})
	})
}

func (a *App) installCloudflared() {
	c := ui.Current()
	if cf := a.cloudflared; !cf.busy && time.Since(cf.at) > 3*time.Second {
		a.checkCloudflared()
	}
	every(c, 3*time.Second, func() {
		if cf := a.cloudflared; !cf.busy {
			a.checkCloudflared()
		}
	})
	copyBox := func(key, text string, mono bool) {
		ui.Row().Style(
			style.Padding(6, 6, 6, 10), style.Gap(8), style.Radius(6),
			style.BorderWidth(1), style.BorderColor(theme.C.Divider),
			style.Background(theme.C.Ground), style.Align(style.Start),
		).Children(func() {
			st := []style.Attr{style.FontSize(12), style.TextColor(theme.C.Text), style.Grow(1), style.MinWidth(0)}
			if mono {
				st = append(st, style.Font("monospace"))
			}
			ui.Text(text).Selectable().Style(st...)
			tools(func() {
				iconButton(key, "copy", locales.CommonCopy()).OnClick(func() {
					c.WriteClipboard(text)
					c.Toast(locales.CommonCopied())
				})
			})
		})
	}
	notice("info", "info", locales.PubNeedsCloudflared(), func() {
		if cmd := cloudflaredCommand(); cmd != "" {
			ui.Text(locales.PubInstallCommand()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
			copyBox("copy-command", cmd, true)
		}
		ui.Text(locales.PubInstallAgent()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
		copyBox("copy-prompt", cloudflaredPrompt(), false)
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Spinner().Style(style.Width(12), style.Height(12))
			ui.Text(locales.PubWaiting()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.Grow(1))
			button("guide", "", locales.PubInstallGuide()).OnClick(func() {
				go func() { _ = mygo.Shell.OpenExternal(cloudflaredDownloads) }()
			})
		})
	})
}

var chartKinds = []string{"bar", "line", "pie"}

func (d *dialogs) openChart(id string, ed *editor.Editor) {
	n := ed.Content.Find(id)
	if n == nil {
		return
	}
	kind, title, caption, _, _ := editor.ChartOf(n)
	d.chartOpen, d.chartID, d.chartEditor, d.chartTitle, d.chartCap, d.chartError = true, id, ed, title, caption, ""
	d.chartKind = 0
	for i, k := range chartKinds {
		if k == kind {
			d.chartKind = i
		}
	}
	d.chartCSV = doc.ChartCSV(n, locales.DialogChartLabelColumn())
	d.touch()
}

func (a *App) chartDialog() {
	a.ensureMountedUI()
	d := &a.dialogs
	d.app = a
	dialog(&d.chartOpen, 520, func() {
		dialogHeader(locales.DialogChartTitle(), locales.DialogChartSubtitle(), &d.chartOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(12)).Children(func() {
			field("title", &d.chartTitle, locales.DialogFieldTitle())
			kindSig := bindPtr(a, &d.chartKind)
			ui.Segmented(kindSig, locales.DialogChartBar(), locales.DialogChartLine(), locales.DialogChartPie()).Key("kind")
			csvSig := bindPtr(a, &d.chartCSV)
			ui.TextArea(csvSig).Key("csv").Style(style.Height(180), style.Font("monospace"), style.FontSize(13))
			field("caption", &d.chartCap, locales.DialogChartCaption())
			ui.Show(func() bool {
				a.track()
				return d.chartError != ""
			}, func() {
				ui.Text(func() string {
					a.track()
					return d.chartError
				}).Style(style.FontSize(12.5), style.TextColor(theme.C.DangerText))
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.chartOpen = false
					a.touch()
				})
				primary("save", "", locales.DialogChartSave()).OnClick(func() {
					if !a.canSaveIn(d.chartEditor) {
						return
					}
					kindIdx := min(max(d.chartKind, 0), len(chartKinds)-1)
					data, err := menu.ChartData(chartKinds[kindIdx], d.chartTitle, d.chartCap, d.chartCSV)
					if err != nil {
						d.chartError = err.Error()
						a.touch()
						return
					}
					id := d.chartID
					d.chartEditor.Edit(func(content *doc.Content) {
						if n := content.Find(id); n != nil {
							if author, ok := n.Data["author"]; ok {
								data["author"] = author
							}
							n.Data = data
						}
					})
					d.chartOpen = false
					a.touch()
				})
			})
		})
	})
}

func (d *dialogs) openEmbed() {
	d.embedOpen, d.embedID, d.embedTitle, d.embedHeight = true, "", locales.DialogEmbedTitle(), "320"
	d.embedHTML, d.embedError = menu.EmbedStart, ""
	d.touch()
}

func (d *dialogs) editEmbed(n *doc.Node) {
	d.embedOpen, d.embedID, d.embedError = true, n.ID, ""
	d.embedTitle, d.embedHTML = embedTitle(n), n.Str("html")
	d.embedHeight = strconv.Itoa(n.Int("height", 320))
	d.touch()
}

func (a *App) embedDialog() {
	a.ensureMountedUI()
	d := &a.dialogs
	d.app = a
	dialog(&d.embedOpen, 600, func() {
		dialogHeader(locales.DialogEmbedTitle(), locales.DialogEmbedSubtitle(), &d.embedOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(12)).Children(func() {
			field("title", &d.embedTitle, locales.DialogFieldTitle())
			htmlSig := bindPtr(a, &d.embedHTML)
			ui.TextArea(htmlSig).Key("html").Style(style.Height(240), style.Font("monospace"), style.FontSize(12.5))
			ui.Show(func() bool {
				a.track()
				return d.embedError != ""
			}, func() {
				ui.Text(func() string {
					a.track()
					return d.embedError
				}).Style(style.FontSize(12.5), style.TextColor(theme.C.DangerText))
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(locales.DialogEmbedHeight()).Style(style.FontSize(13))
				field("height", &d.embedHeight, "320").Style(style.Width(80))
				ui.Spacer()
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.embedOpen = false
					a.touch()
				})
				saveLabel := func() string {
					a.track()
					if d.embedID != "" {
						return locales.CommonSave()
					}
					return locales.DialogInsert()
				}
				primary("insert", "", saveLabel).Disabled(func() bool {
					a.track()
					return strings.TrimSpace(d.embedHTML) == ""
				}).OnClick(func() {
					if a.page == nil || !a.canSaveIn(a.page.editor) {
						return
					}
					h, _ := strconv.Atoi(d.embedHeight)
					n, err := menu.EmbedBlock(d.embedTitle, d.embedHTML, h, a.session.DisplayName)
					if err != nil {
						d.embedError = locales.DialogEmbedFailed(err.Error())
						a.touch()
						return
					}
					if id := d.embedID; id != "" {
						a.page.editor.Edit(func(content *doc.Content) {
							if old := content.Find(id); old != nil {
								if author, ok := old.Data["author"]; ok {
									n.Data["author"] = author
								} else {
									delete(n.Data, "author")
								}
								old.Data = n.Data
							}
						})
					} else {
						a.page.editor.InsertBlocks(n)
					}
					d.embedOpen = false
					a.touch()
				})
			})
		})
	})
}

func (d *dialogs) openLinkDialog(kind string) {
	d.linkOpens++
	d.linkFollowing = false
	d.linkOpen, d.linkKind, d.linkID, d.linkURL, d.linkError = true, kind, "", "", ""
	d.touch()
}

func (d *dialogs) editLink(n *doc.Node) {
	d.linkOpens++
	d.linkFollowing = false
	d.linkOpen, d.linkKind, d.linkID, d.linkURL, d.linkError = true, n.Type, n.ID, n.Str("url"), ""
	d.touch()
}

func (a *App) linkDialog() {
	a.ensureMountedUI()
	d := &a.dialogs
	d.app = a
	dialog(&d.linkOpen, 480, func() {
		title := func() string {
			a.track()
			switch d.linkKind {
			case "video":
				return locales.DialogLinkVideoTitle()
			case "image":
				return locales.DialogLinkImageTitle()
			default:
				return locales.DialogLinkCardTitle()
			}
		}
		subtitle := func() string {
			a.track()
			switch d.linkKind {
			case "video":
				return locales.DialogLinkVideoSubtitle()
			case "image":
				return locales.DialogLinkImageSubtitle()
			default:
				return locales.DialogLinkCardSubtitle()
			}
		}
		example := func() string {
			a.track()
			if d.linkKind == "video" {
				return "https://www.youtube.com/watch?v=…"
			}
			return "https://"
		}
		dialogHeader(title, subtitle, &d.linkOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(14)).Children(func() {
			in := field("url", &d.linkURL, "https://").Placeholder(example).OnSubmit(func() {
				a.submitLink()
			})
			in.AutoFocus()
			ui.Show(func() bool {
				a.track()
				return d.linkError != ""
			}, func() {
				ui.Text(func() string {
					a.track()
					return d.linkError
				}).Style(style.FontSize(12.5), style.TextColor(theme.C.DangerText))
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				ui.Show(func() bool {
					a.track()
					return d.linkKind == "image"
				}, func() {
					button("upload", "upload", locales.DialogLinkImageUpload()).OnClick(func() {
						d.linkOpen = false
						a.uploadImage(d.linkID)
						a.touch()
					})
					ui.Spacer()
				})
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.linkOpen = false
					a.touch()
				})
				saveLabel := func() string {
					a.track()
					if d.linkID != "" {
						return locales.CommonSave()
					}
					return locales.DialogInsert()
				}
				primary("insert", "", saveLabel).Disabled(func() bool {
					a.track()
					return d.linkFollowing
				}).OnClick(func() {
					a.submitLink()
				})
			})
		})
	})
}

var followVideoLink = web.VideoLink

func (a *App) submitLink() {
	d := &a.dialogs
	link := strings.TrimSpace(d.linkURL)
	if d.linkFollowing {
		return
	}
	if d.linkKind != "video" || !doc.ShortVideoLink(link) {
		a.insertLink(link)
		return
	}
	d.linkFollowing, d.linkError = true, ""
	if a.revSig != nil {
		a.touch()
	}
	n := d.linkOpens
	var to string
	a.offMain(func() { to = followVideoLink(link) }, func() {
		if n != d.linkOpens {
			return
		}
		d.linkFollowing = false
		if d.linkOpen && strings.TrimSpace(d.linkURL) == link {
			a.insertLink(to)
		}
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) insertLink(link string) {
	d := &a.dialogs
	n, err := menu.LinkBlock(d.linkKind, link)
	if err != nil {
		d.linkError = err.Error()
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	switch {
	case a.page == nil:
	case !a.canSaveIn(a.page.editor):
		return
	case d.linkID != "":
		a.setMediaLink(d.linkID, n.Str("url"))
	default:
		a.page.editor.InsertBlocks(n)
	}
	d.linkOpen = false
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) setMediaLink(id, link string) {
	ed := a.page.editor
	if n := ed.Content.Find(id); n == nil || n.Str("url") == link {
		return
	}
	ed.Edit(func(content *doc.Content) {
		n := content.Find(id)
		if n == nil {
			return
		}
		n.Set("url", link)
		if n.Type == "video" {
			n.Set("title", "")
		}
	})
	a.closePlayer(id)
}

func (a *App) inlineAnchorRect(ip *inlinePrompt) (ui.Rect, bool) {
	ps := a.page
	if ip == nil || ps == nil || ps.editor == nil {
		return ui.Rect{}, false
	}
	at, ok := ps.editor.RangeRect(ip.from, ip.to)
	if !ok {
		return ui.Rect{}, false
	}
	if a.hub != nil {
		if run := a.hub.Session(ps.id).Run(ip.runID); run != nil {
			for _, id := range run.BlockIDs() {
				if r, ok := ps.editor.BlockRect(id); ok && r.Y+r.H > at.Y+at.H {
					at.H = r.Y + r.H - at.Y
				}
			}
		}
	}
	if view := ps.view.Bounds(); ip.working && view.H > 0 {
		const gap = 8 + 24
		end := view.Y + view.H
		if room := end - ip.panel.Bounds().H - gap - at.Y; room > 0 && at.H > room {
			at.H = room
		}
	}
	return at, true
}

func (a *App) inlinePrompt() {
	a.ensureMountedUI()
	a.dialogs.app = a
	c := ui.Current()
	ui.DynamicOn(func() *inlinePrompt {
		a.track()
		if a.page == nil {
			return nil
		}
		return a.dialogs.inline
	}, func(ip *inlinePrompt) {
		if ip == nil || a.page == nil {
			return
		}
		ps := a.page
		rectFn := func() (ui.Rect, bool) {
			a.track()
			_ = c.Size().Get()
			_ = ps.scrollState().Y()
			if ps.view.Valid() {
				_ = ps.view.Size().Get()
			}
			return a.inlineAnchorRect(ip)
		}
		ui.Overlay(func() {
			anchor := ui.Box().Key("inline-anchor").Style(style.Dynamic(func() style.Attr {
				at, ok := rectFn()
				if !ok {
					return style.Of(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(0), style.Height(0))
				}
				return style.Of(
					style.Position(style.Absolute),
					style.Left(at.X), style.Top(at.Y),
					style.Width(at.W), style.Height(max(at.H, 1)),
				)
			})).PassThrough(true)
			ui.AttachTo(anchor, ui.Placement{Side: ui.SideBottom, Align: style.Start, Offset: 8}, func(ui.Element) {
				panel := ui.Column().Key("inline-prompt").Style(
					style.Padding(inlinePad), style.Gap(10), style.Radius(10),
					style.Background(theme.C.AgentSection),
					style.BorderWidth(1), style.BorderColor(theme.C.AccentSoftBorder),
					style.Dynamic(func() style.Attr {
						pal := theme.Of()
						at, ok := rectFn()
						w := style.Attr{}
						if ok && at.W > 0 {
							w = style.Width(at.W)
						}
						return style.Of(
							w,
							style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 30, Spread: 0, Color: pal.Shadow}),
						)
					}),
				).Hidden(func() bool {
					_, ok := rectFn()
					return !ok
				}).OnPressOutside(func() {
					if ip.shown && strings.TrimSpace(ip.text) == "" && !ip.working && ip.reply == "" && a.dialogs.inline == ip {
						a.dialogs.inline = nil
						a.touch()
					}
				}).Ref(&ip.panel)
				ip.shown = true
				a.inlinePanel(panel, ip)
			})
		})
	})
}

// inlinePad is the inline prompt's padding, on each side.
const inlinePad = 12

// inlineWidth is how wide the inline prompt's answer shows: its panel's
// width as last laid out, less its padding, or the page's while it has
// none yet.
func (a *App) inlineWidth() float32 {
	if ip := a.dialogs.inline; ip != nil {
		if w := ip.panel.Bounds().W - 2*inlinePad; w > 0 {
			return w
		}
	}
	if a.page != nil {
		return a.page.view.Bounds().W
	}
	return 0
}

func (a *App) inlinePanel(panel ui.Element, ip *inlinePrompt) {
	ps := a.page
	panel.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			avatar("", 22, true)
			titleFn := func() string {
				a.track()
				name := ip.agentName
				if name == "" {
					if a.hub != nil {
						if o, err := a.hub.Resolve(nil); err == nil {
							name = o.Name()
						}
					}
					if name == "" {
						name = locales.CommonAgent()
					}
				}
				if ip.quote != "" {
					return locales.DialogInlineAskAbout(name, short(ip.quote, 48))
				}
				return locales.DialogInlineAsk(name)
			}
			ui.Text(titleFn).Style(
				style.FontSize(13), style.FontWeight(600),
				style.TextColor(theme.C.AccentText), style.Grow(1), style.SingleLine(true),
			)
			tools(func() {
				iconButton("close", "x", locales.CommonClose()).OnClick(func() {
					if a.dialogs.inline == ip {
						a.dialogs.inline = nil
					}
					if ps != nil && ps.editor != nil {
						ps.editor.Focus()
					}
					a.touch()
				})
			})
		})

		ui.Show(func() bool {
			a.track()
			return ip.reply != "" || ip.working
		}, func() {
			ui.Show(func() bool {
				a.track()
				return ip.working
			}, func() {
				ui.Show(func() bool {
					a.track()
					if a.hub == nil || ps == nil {
						return false
					}
					run := a.hub.Session(ps.id).Run(ip.runID)
					return run != nil && run.Answer != ""
				}, func() {
					ui.ScrollView().Style(style.MaxHeight(320)).Children(func() {
						ui.DynamicOn(func() string {
							a.track()
							if a.hub == nil || ps == nil {
								return ""
							}
							if run := a.hub.Session(ps.id).Run(ip.runID); run != nil {
								return run.Answer
							}
							return ""
						}, func(ans string) {
							if ans != "" {
								markdownView(ans, &a.inlineMD).Style(style.FontSize(13.5))
							}
						})
					})
				})
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(14), style.Height(14))
					ui.Text(func() string {
						a.track()
						lbl := locales.DialogInlineWorking()
						if a.hub != nil && ps != nil {
							if run := a.hub.Session(ps.id).Run(ip.runID); run != nil {
								lbl = runProgress(run, lbl)
							}
						}
						return lbl
					}).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted), style.Grow(1))
					ui.Show(func() bool {
						a.track()
						if a.hub == nil || ps == nil {
							return false
						}
						run := a.hub.Session(ps.id).Run(ip.runID)
						return run != nil && run.Stoppable()
					}, func() {
						button("stop", "square-stop", locales.PageStopRun()).OnClick(func() {
							if a.hub != nil && ps != nil {
								if run := a.hub.Session(ps.id).Run(ip.runID); run != nil {
									a.hub.Stop(ps.id, run.ID)
								}
							}
							a.touch()
						})
					})
				})
			}, func() {
				ui.ScrollView().Style(style.MaxHeight(320)).Children(func() {
					ui.DynamicOn(func() string {
						a.track()
						return ip.reply
					}, func(rep string) {
						if rep != "" {
							markdownView(rep, &a.inlineMD).Style(style.FontSize(13.5))
						}
					})
				})
				ui.Show(func() bool {
					a.track()
					if a.hub == nil || ps == nil {
						return false
					}
					run := a.hub.Session(ps.id).Run(ip.runID)
					return run != nil && run.Error == "" && run.Reply != "" && len(run.Ops) == 0
				}, func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						button("insert", "plus", locales.DialogInlineInsert()).OnClick(func() {
							if a.hub != nil && ps != nil {
								if run := a.hub.Session(ps.id).Run(ip.runID); run != nil {
									foc := ip.focus()
									a.insertReply(foc[len(foc)-1], run.Reply)
								}
							}
							if a.dialogs.inline == ip {
								a.dialogs.inline = nil
							}
							a.touch()
						})
					})
				})
			})
		}, func() {
			ui.Show(func() bool {
				a.track()
				return ip.selection && ip.text == ""
			}, func() {
				ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					chips := []string{locales.DialogInlineExplain(), locales.DialogInlineShorter(), locales.DialogInlineGrammar()}
					for i, chip := range chips {
						s := chip
						button("chip:"+strconv.Itoa(i), "", s).Style(style.BorderWidth(1), style.BorderColor(theme.C.AccentSoftBorder)).OnClick(func() {
							ip.text = s
							a.sendInline(ip)
						})
					}
				})
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				in := growField("ask", &ip.text, locales.DialogInlinePlaceholder())
				in.OnSubmit(func() {
					a.sendInline(ip)
				})
				in.AutoFocus().OverlayShortcut(0, ui.KeyEscape, func() {
					if a.dialogs.inline == ip {
						a.dialogs.inline = nil
					}
					if ps != nil && ps.editor != nil {
						ps.editor.Focus()
					}
					a.touch()
				})
				primary("send", "arrow-up", locales.DialogInlineSend()).Disabled(func() bool {
					a.track()
					return strings.TrimSpace(ip.text) == ""
				}).OnClick(func() {
					a.sendInline(ip)
				})
			})
		})
	})
}

func (a *App) insertReply(after, reply string) {
	if a.page == nil {
		return
	}
	var run *agents.Run
	if ip := a.dialogs.inline; ip != nil && ip.runID != "" && a.hub != nil {
		if r := a.hub.Session(a.page.id).Run(ip.runID); r != nil && r.Reply == reply {
			run = r
		}
	}
	nodes := agents.ReplyBlocks(reply, run)
	if len(nodes) == 0 {
		return
	}
	a.page.editor.Edit(func(c *doc.Content) {
		if c.Find(after) == nil {
			after = ""
		}
		if after == "" {
			_ = c.Insert(doc.Position{}, nodes...)
			return
		}
		_ = c.Insert(doc.Position{After: after}, nodes...)
	})
}

func short(s string, n int) string {
	rs := []rune(strings.Join(strings.Fields(s), " "))
	if len(rs) > n {
		return string(rs[:n-1]) + "…"
	}
	return string(rs)
}

func (ip *inlinePrompt) focus() []string {
	if len(ip.blocks) > 0 {
		return ip.blocks
	}
	return []string{ip.blockID}
}

func (a *App) sendInline(ip *inlinePrompt) {
	if strings.TrimSpace(ip.text) == "" || a.page == nil {
		return
	}
	surface := "inline"
	if ip.selection {
		surface = "selection"
	}
	var agent *store.ModelChoice
	if ip.agent.ProviderID != "" {
		ch := ip.agent
		agent = &ch
	}
	ip.working = true
	run := a.hub.Start(a.page.id, agents.RunOptions{
		Surface: surface, Instruction: ip.text, Focus: ip.focus(), Selection: ip.quote, Agent: agent,
		Done: func(r *agents.Run) {
			ip.working = false
			ip.reply = agents.Describe(r)
			if r.Error == "" && len(r.Ops) > 0 && a.dialogs.inline == ip {
				a.dialogs.inline = nil
			}
			if a.revSig != nil {
				a.touch()
			}
		},
	})
	ip.runID = run.ID
	if a.revSig != nil {
		a.touch()
	}
}

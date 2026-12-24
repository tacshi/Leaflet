package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

const (
	tabPages = iota
	tabTags
	tabTodos
)

func (a *App) sidebar() {
	a.mountUI()
	c := ui.Current()
	ui.Row().Key("sidebar-top").Style(
		style.Dynamic(func() style.Attr {
			bar := c.TitleBar().Get()
			return style.Of(style.Height(max(bar.Height, headerHeight)), style.Padding(0, 8, 0, bar.Left+8))
		}),
		style.Gap(2), style.Align(style.Center),
	).DragWindow().Children(func() {
		ui.Spacer()
		tools(func() {
			iconButton("search", "search", locales.SidebarSearch()).OnClick(func() {
				a.openSearch()
			})
			iconButton("new-page", "square-pen", locales.SidebarNewPage()).OnClick(func() {
				a.newPage("", "")
			})
			iconButton("new-folder", "folder-plus", locales.SidebarNewFolder()).OnClick(func() {
				a.dialogs.openRenameFolder(nil)
				a.touch()
			})
			iconButton("hide-sidebar", "panel-left", locales.SidebarHide()).OnClick(func() {
				a.toggleSidebar()
			})
		})
	})
	tabSig := bindPtr(a, &a.settings.SidebarTab, func(int) {
		a.saveSettings()
	})
	ui.Row().Key("sidebar-tabs").Style(style.Padding(0, 12), style.NoShrink(true), style.Margin(0, 0, 10)).Children(func() {
		ui.Tabs(tabSig, locales.SidebarTabPages(), locales.SidebarTabTags(), locales.TodosTitle()).Key("sidebar-tab").
			Label(locales.SidebarTabsLabel())
	})
	ui.DynamicOn(func() int {
		a.track()
		return a.settings.SidebarTab
	}, func(tab int) {
		switch tab {
		case tabTags:
			a.tagsTree()
		case tabTodos:
			a.todosList()
		default:
			a.tree()
			ui.Show(func() bool {
				a.track()
				return len(a.pages) == 0
			}, func() {
				ui.Text(locales.SidebarNoPages()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted), style.Padding(0, 18, 12))
			})
		}
	})
	a.sidebarFooter()
}

func (a *App) sidebarTab(tab int) {
	if a.settings.SidebarTab != tab {
		a.settings.SidebarTab = tab
		a.saveSettings()
		if a.revSig != nil {
			a.touch()
		}
	}
}

func (a *App) showSidebar(tab int) {
	a.sidebarTab(tab)
	if !a.settings.SidebarOpen {
		a.toggleSidebar()
	}
}

func (a *App) sectionHeader(key, title string) {
	c := ui.Current()
	ui.Row().Key("section:"+key).Style(
		style.Height(28), style.Padding(0, 4, 0, 0),
		style.Dynamic(func() style.Attr {
			t := c.Theme()
			return style.MarginStart(-(t.Space(4) + t.Space(1)))
		}),
		style.Grow(1), style.Align(style.Center), style.Margin(10, 0, 2),
	).Children(func() {
		ui.Text(title).Style(style.FontSize(11.5), style.FontWeight(650), style.TextColor(theme.C.TextMuted), style.Grow(1), style.LetterSpacing(0.2))
	})
}

func (a *App) folderMenu(m *ui.Menu, f store.Folder) {
	m.Item(locales.SidebarNewPageInFolder()).OnClick(func() {
		a.newPage("", f.ID)
	})
	a.defaultTemplateMenu(m, locales.TemplateDefaultForFolder(), f.Name, f.DefaultTemplateID, false, func(id string) error {
		return a.st.SetFolderDefaultTemplate(f, id)
	})
	m.Item(locales.SidebarNewFolderInFolder()).OnClick(func() {
		a.dialogs.openNewFolder(f.ID)
		a.touch()
	})
	m.Item(locales.SidebarUploadFile()).OnClick(func() {
		a.uploadFile(f.ID)
	})
	m.Item(locales.SidebarRenameEllipsis()).OnClick(func() {
		ff := f
		a.dialogs.openRenameFolder(&ff)
		a.touch()
	})
	m.Item(locales.SidebarMoveTo()).OnClick(func() {
		a.dialogs.openMoveFolder(f.ID)
		a.touch()
	})
	m.Separator()
	m.Item(locales.SidebarDeleteFolder()).Danger().OnClick(func() {
		if err := a.st.DeleteFolder(f); err != nil {
			a.toast(locales.SidebarCouldNotDelete(err.Error()))
			return
		}
		a.toast(locales.SidebarFolderDeleted(f.Name))
	})
}

func (a *App) treeOpen(kind, id string) {
	a.ensureUI()
	a.treeExpanded.Add(kind + ":" + id)
	a.saveTree()
	a.touch()
}

// saveTree keeps the folders and pages open in the sidebar in the settings
// when they changed, for the next launch.
func (a *App) saveTree() {
	a.ensureUI()
	open := a.treeExpanded
	if open.PeekLen() == len(a.settings.TreeOpen) && !slices.ContainsFunc(a.settings.TreeOpen, func(key string) bool { return !open.PeekHas(key) }) {
		return
	}
	keys := open.PeekKeys()
	slices.Sort(keys)
	a.settings.TreeOpen = keys
	a.saveSettings()
}

func (a *App) showInTree(kind, id string) {
	if kind == "folder" {
		a.openFolders(id)
	} else {
		a.treeOpen(kind, id)
	}
	a.showSidebar(tabPages)
}

// openFolders opens the folder and every folder it is in.
func (a *App) openFolders(id string) {
	a.treeOpen("folder", id)
	for _, f := range a.library().FolderPath(id) {
		a.treeOpen("folder", f.ID)
	}
}

func (a *App) syncTreeSel() {
	a.ensureUI()
	want := ""
	if a.route.Kind == "page" {
		want = "page:" + a.route.ID
	}
	if a.treeSel.Peek() != want {
		a.treeSel.Set(want)
	}
}

func (a *App) tree() {
	a.mountUI()
	if a.treeRows == nil {
		a.treeRows = map[string]ui.Element{}
	} else {
		clear(a.treeRows)
	}
	roots := func() []string {
		a.track()
		var out []string
		lib := a.library()
		for _, f := range lib.RootFolders {
			out = append(out, "folder:"+f.ID)
		}
		for _, p := range lib.Top {
			out = append(out, "page:"+p.ID)
		}
		for _, f := range a.files {
			if !lib.HasFolder(f.FolderID) && f.PageID == "" {
				out = append(out, "file:"+f.ID)
			}
		}
		if len(lib.Shared) > 0 {
			out = append(out, "section:shared")
			for _, p := range lib.Shared {
				out = append(out, "page:"+p.ID)
			}
		}
		return out
	}
	children := func(key string) []string {
		a.track()
		lib := a.library()
		kind, id, _ := strings.Cut(key, ":")
		switch kind {
		case "folder":
			out := []string{}
			for _, f := range lib.SubFolders[id] {
				out = append(out, "folder:"+f.ID)
			}
			for _, p := range lib.InFolder[id] {
				out = append(out, "page:"+p.ID)
			}
			for _, f := range a.files {
				if f.FolderID == id {
					out = append(out, "file:"+f.ID)
				}
			}
			return out
		case "page":
			var out []string
			for _, p := range lib.Children[id] {
				out = append(out, "page:"+p.ID)
			}
			return out
		}
		return nil
	}
	ui.Watch(func() Route {
		a.track()
		return a.route
	}, func(_, _ Route) {
		a.syncTreeSel()
	})
	ui.WatchFunc(func() []string {
		return a.treeExpanded.Keys()
	}, func(_, _ []string) {
		a.saveTree()
	}, slices.Equal)

	// The open page stays in the accent while the editor has the keys: the
	// gray of a list without them hardly shows on the sidebar.
	list := ui.Tree(roots, func(k string) string { return k }, children, func(key string, r ui.TreeRow) {
		a.treeItem(key, r)
	}).Expanded(a.treeExpanded).Select(a.treeSel).Indent(a.treeIndent()).
		RowLabel(func(k string) string {
			a.track()
			return a.treeLabel(k)
		}).Style(style.Grow(1), style.Padding(0, 8, 12))
	list.KeepAccent()

	a.treeIn.observe(list.Element, a.syncTreeSel)
	a.bindTreeDrops(list.Element)

	list.OnChange(func() {
		key := a.treeSel.Peek()
		kind, id, _ := strings.Cut(key, ":")
		switch kind {
		case "section":
			a.syncTreeSel()
		case "page":
			a.openPage(id)
		case "folder":
			if a.treeIn.byPointer {
				a.treeExpanded.Toggle(key)
				a.syncTreeSel()
			}
		case "file":
			if f, ok := a.fileByID(id); ok {
				a.previewFile(f)
			}
			if a.treeIn.byPointer {
				a.syncTreeSel()
			}
		}
	})
	list.OnActivate(func(key string) {
		kind, id, _ := strings.Cut(key, ":")
		switch kind {
		case "page":
			a.openPage(id)
		case "folder":
			if !a.treeIn.byPointer {
				a.treeExpanded.Toggle(key)
			}
		case "file":
			if f, ok := a.fileByID(id); ok {
				a.previewFile(f)
			}
		}
	})
}

type treeInput struct {
	focused   bool
	byPointer bool
}

func (in *treeInput) observe(list ui.Element, onBlur func()) {
	list.OnFocus(func(focused bool) {
		in.focused = focused
		if !focused && onBlur != nil {
			onBlur()
		}
	})
	list.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			in.byPointer = ev.Button == 0
		case ui.InputKeyDown:
			in.byPointer = false
		}
	})
}

func (a *App) folderByID(id string) (store.Folder, bool) {
	for _, f := range a.folders {
		if f.ID == id {
			return f, true
		}
	}
	return store.Folder{}, false
}

func (a *App) treeLabel(key string) string {
	kind, id, _ := strings.Cut(key, ":")
	switch kind {
	case "section":
		if id == "shared" {
			return locales.SidebarSharedWithMe()
		}
	case "folder":
		if f, ok := a.folderByID(id); ok {
			return f.Name
		}
	case "page":
		if p := a.pageByID(id); p != nil {
			return p.DisplayTitle()
		}
	case "file":
		if f, ok := a.fileByID(id); ok {
			return f.Name
		}
	}
	return ""
}

func (a *App) treeItem(key string, r ui.TreeRow) {
	kind, id, _ := strings.Cut(key, ":")
	if kind == "section" {
		r.Element().IgnoreInput(true)
		a.sectionHeader(id, locales.SidebarSharedWithMe())
		return
	}
	hovered := ui.NewSignal(false)
	dragging := ui.NewSignal(false)
	row := ui.Row().Key("item:"+key).Style(
		style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(26), style.Gap(6), style.Align(style.Center),
		style.Opacity(func() float32 {
			if dragging.Get() {
				return 0.4
			}
			return 1
		}),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	if kind != "file" {
		if a.treeRows == nil {
			a.treeRows = map[string]ui.Element{}
		}
		a.treeRows[key] = row
		ui.OnCleanup(func() {
			if a.treeRows[key] == row {
				delete(a.treeRows, key)
			}
		})
	}
	accent := func() bool { return r.Selected() }
	actionButton := func(name, icon, label string) ui.Element {
		return iconButton(name, icon, label).Style(
			style.Width(22), style.Height(22), style.Padding(3),
			style.TextColor(func() style.Color {
				if accent() {
					return theme.Of().OnAccent
				}
				return theme.Of().Icon
			}),
			style.Opacity(func() float32 {
				if hovered.Get() {
					return 1
				}
				return 0
			}),
		).IgnoreInput(func() bool { return !hovered.Get() })
	}
	switch kind {
	case "folder":
		folderName := func() string {
			a.track()
			if f, ok := a.folderByID(id); ok {
				return f.Name
			}
			return ""
		}
		row.Children(func() {
			ui.Icon(func() *ui.SVG {
				if r.Expanded() {
					return theme.Icon("folder-open")
				}
				return theme.Icon("folder")
			}).Style(style.FontSize(15))
			cutTipFunc(ui.Text(folderName).Style(style.FontSize(13.5), style.Grow(1), style.SingleLine(true)), folderName)
			tools(func() {
				actionButton("more", "ellipsis", locales.SidebarFolderActions()).PopoverMenuButton(func(m *ui.Menu) {
					if f, ok := a.folderByID(id); ok {
						a.folderMenu(m, f)
					}
				})
			})
		})
		row.PopoverMenu(func(m *ui.Menu) {
			if f, ok := a.folderByID(id); ok {
				a.folderMenu(m, f)
			}
		})
		row.Drag(folderDrag{id}).OnDragging(func(on bool) { dragging.Set(on) })
		row.OnClick(func() {
			a.treeExpanded.Toggle(key)
			a.syncTreeSel()
		})
		r.Element().OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Mods == 0 && a.treeSel.Peek() == key {
				a.treeExpanded.Toggle(key)
				a.syncTreeSel()
			}
		})
	case "page":
		pageTitle := func() string {
			a.track()
			if p := a.pageByID(id); p != nil {
				return p.DisplayTitle()
			}
			return ""
		}
		row.Children(func() {
			ui.Icon(theme.Icon("file-text")).Style(style.FontSize(15))
			cutTipFunc(ui.Text(pageTitle).Style(
				style.FontSize(13.5), style.Grow(1), style.SingleLine(true),
				style.Dynamic(func() style.Attr {
					a.track()
					p := a.pageByID(id)
					if p != nil && p.Title == "" && !accent() {
						return style.TextColor(theme.Of().TextMuted)
					}
					return style.Attr{}
				}),
			), pageTitle)
			tools(func() {
				ui.Show(func() bool {
					a.track()
					return hovered.Get() && a.canEdit(id)
				}, func() {
					actionButton("add", "plus", locales.PageAddSubpage()).OnClick(func() {
						a.newPage(id, "")
					})
				})
				actionButton("more", "ellipsis", locales.PageActions()).PopoverMenuButton(func(m *ui.Menu) {
					if p := a.pageByID(id); p != nil {
						a.pageMenu(m, *p, false)
					}
				})
			})
		})
		row.PopoverMenu(func(m *ui.Menu) {
			if p := a.pageByID(id); p != nil {
				a.pageMenu(m, *p, false)
			}
		})
		row.DragFrom(func() any {
			if a.canEdit(id) {
				return pageDrag{id}
			}
			return nil
		}).OnDragging(func(on bool) { dragging.Set(on) })
		row.OnClick(func() {
			a.openPage(id)
		})
	case "file":
		fileName := func() string {
			a.track()
			if f, ok := a.fileByID(id); ok {
				return f.Name
			}
			return ""
		}
		row.Children(func() {
			ui.Icon(theme.Icon("file")).Style(style.FontSize(15))
			cutTipFunc(ui.Text(fileName).Style(style.FontSize(13.5), style.Grow(1), style.SingleLine(true)), fileName)
		})
		row.PopoverMenu(func(m *ui.Menu) {
			f, ok := a.fileByID(id)
			if !ok {
				return
			}
			m.Item(locales.CommonOpen()).OnClick(func() {
				a.previewFile(f)
			})
			m.Item(locales.CardOpenExternally()).OnClick(func() {
				a.openFile(f)
			})
			m.Item(locales.SidebarDeleteFile()).Danger().OnClick(func() {
				a.trashFile(f)
			})
		})
		r.Element().OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Mods == 0 && a.treeSel.Peek() == key {
				if f, ok := a.fileByID(id); ok {
					a.previewFile(f)
				}
				a.syncTreeSel()
			}
		})
	}
}

// trashFile puts a file in the bin, with Undo.
func (a *App) trashFile(f store.File) {
	if err := a.pageCore().TrashFile(f.ID); err != nil {
		a.toast(locales.SidebarCouldNotDelete(err.Error()))
		return
	}
	reread(&a.files, a.st.Files)
	a.toastAction(locales.AppDeleted(f.Name), locales.CommonUndo(), func() {
		if err := a.pageCore().RestoreFile(f.ID); err != nil {
			a.toast(locales.AppErrorRestore(err.Error()))
			return
		}
		reread(&a.files, a.st.Files)
		if a.revSig != nil {
			a.touch()
		}
	})
}

type pageDrag struct{ id string }

type folderDrag struct{ id string }

const (
	dropBefore = iota
	dropAfter
	dropInside
	dropFirst
	dropLevel
)

func (a *App) dropSpot(d pageDrag, key string, x, y, h float32) (at int, target string, out int, ok bool) {
	kind, id, _ := strings.Cut(key, ":")
	p := a.pageByID(d.id)
	if p == nil {
		return 0, "", 0, false
	}
	if kind == "folder" {
		return dropInside, key, 0, a.canMoveInside(d.id, key)
	}
	t := a.pageByID(id)
	if t == nil || t.SpaceID != p.SpaceID || id != d.id && a.isUnder(id, d.id) {
		return 0, "", 0, false
	}
	top := a.canMoveInside(d.id, "")
	under := func(t *store.Page) bool {
		parent, _ := a.shownIn(*t)
		return parent != ""
	}
	switch {
	case y < h/4 && id != d.id:
		return dropBefore, key, 0, under(t) || top
	case y > h*3/4:
		indent := a.treeIndent()
		for levels := int(-x/indent) + 1; x < 0 && levels > 0 && under(t) && a.lastSibling(t, d.id); levels-- {
			if t, out = a.pageByID(t.ParentID), out+1; t == nil {
				return 0, "", 0, false
			}
		}
		key = "page:" + t.ID
		first := out == 0 && a.treeExpanded != nil && a.treeExpanded.PeekHas(key) && len(a.children(t.ID)) > 0
		return dropAfter, key, out, t.ID != d.id && (under(t) || top || first && a.canMoveInside(d.id, key))
	case id != d.id:
		return dropInside, key, 0, a.canMoveInside(d.id, key)
	}
	return 0, "", 0, false
}

func (a *App) canMoveInside(id, key string) bool {
	p := a.pageByID(id)
	if p == nil {
		return false
	}
	kind, target, _ := strings.Cut(key, ":")
	if kind == "" || kind == "folder" {
		return !a.isShared(*p)
	}
	t := a.pageByID(target)
	return t != nil && target != id && t.SpaceID == p.SpaceID && !a.isUnder(target, id) && a.canEdit(target)
}

func (a *App) treeIndent() float32 {
	if a.treeIndentPx > 0 {
		return a.treeIndentPx
	}
	return 16
}

func (a *App) pageDropSpot(lb ui.Rect, d pageDrag, x, y float32) (at int, target string, out int, row ui.Rect, ok bool) {
	end, left := float32(0), lb.X+lb.W
	for rKey, el := range a.treeRows {
		if !el.Valid() {
			continue
		}
		box := el.Bounds()
		if box.W <= 0 || box.H <= 0 {
			continue
		}
		end, left = max(end, box.Y+box.H), min(left, box.X)
		if y >= box.Y && y < box.Y+box.H {
			at, target, out, ok = a.dropSpot(d, rKey, x-box.X, y-box.Y, box.H)
			return at, target, out, box, ok
		}
	}
	if y >= end && end > 0 && a.canMoveInside(d.id, "") {
		return dropAfter, "", 0, ui.Rect{X: left, Y: end, W: lb.X + lb.W - 8 - left}, true
	}
	return 0, "", 0, ui.Rect{}, false
}

func (a *App) folderDropSpot(lb ui.Rect, d folderDrag, y float32) (at int, target string, row ui.Rect, ok bool) {
	end, left := float32(0), lb.X+lb.W
	for rKey, el := range a.treeRows {
		if !el.Valid() {
			continue
		}
		box := el.Bounds()
		if box.W <= 0 || box.H <= 0 {
			continue
		}
		end, left = max(end, box.Y+box.H), min(left, box.X)
		if y >= box.Y && y < box.Y+box.H {
			var mark string
			at, target, mark, ok = a.folderSpot(d, rKey, y-box.Y, box.H)
			if mark != "" {
				if mel, exists := a.treeRows[mark]; exists && mel.Valid() {
					if mb := mel.Bounds(); mb.H > 0 {
						box = mb
					}
				}
			}
			return at, target, box, ok
		}
	}
	if y >= end && end > 0 && a.library().HasFolder(d.id) {
		return dropAfter, "", ui.Rect{X: left, Y: end, W: lb.X + lb.W - 8 - left}, true
	}
	return 0, "", ui.Rect{}, false
}

func (a *App) bindTreeDrops(list ui.Element) {
	var overPage *pageDrag
	var overFolder *folderDrag
	var dragAt ui.Point

	list.OnDragOver(func(d pageDrag, over bool) {
		if over {
			dd := d
			overPage = &dd
		} else {
			overPage = nil
		}
		list.Repaint()
	})
	list.OnDragMove(func(d pageDrag, at ui.Point) {
		dd := d
		overPage = &dd
		dragAt = at
		list.Repaint()
	})
	list.OnDrop(func(d pageDrag, pt ui.Point) {
		overPage = nil
		list.Repaint()
		if at, target, out, _, ok := a.pageDropSpot(list.Bounds(), d, pt.X, pt.Y); ok {
			if target == "" {
				if err := a.pageCore().MovePage(d.id, "", func() error { return a.st.MovePage(d.id, "", "", "") }); err != nil {
					a.toast(locales.SidebarCouldNotMove(err.Error()))
				}
				if a.revSig != nil {
					a.touch()
				}
				return
			}
			a.dropPage(d.id, target, at, out > 0)
		}
	})

	list.OnDragOver(func(d folderDrag, over bool) {
		if over {
			dd := d
			overFolder = &dd
		} else {
			overFolder = nil
		}
		list.Repaint()
	})
	list.OnDragMove(func(d folderDrag, at ui.Point) {
		dd := d
		overFolder = &dd
		dragAt = at
		list.Repaint()
	})
	list.OnDrop(func(d folderDrag, pt ui.Point) {
		overFolder = nil
		list.Repaint()
		if at, target, _, ok := a.folderDropSpot(list.Bounds(), d, pt.Y); ok {
			if target == "" {
				if err := a.st.MoveFolder(d.id, "", ""); err != nil {
					a.toast(locales.SidebarCouldNotMove(err.Error()))
				}
				if a.revSig != nil {
					a.touch()
				}
				return
			}
			a.dropFolder(d.id, target, at)
		}
	})

	list.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if overPage == nil && overFolder == nil {
			return
		}
		pal := theme.Peek()
		lb := list.Bounds()
		if overPage != nil {
			if at, target, out, row, ok := a.pageDropSpot(lb, *overPage, dragAt.X, dragAt.Y); ok {
				x, y := r.X+row.X-lb.X, r.Y+row.Y-lb.Y
				switch {
				case target == "":
					dropLine(p, x, y, x+row.W, pal)
				case at == dropInside:
					p.Fill(ui.Rect{X: x, Y: y, W: row.W, H: row.H}, a.dropTint(target, pal), 6)
				default:
					if at == dropAfter {
						y += row.H
					}
					dropLine(p, x-float32(out)*a.treeIndent(), y, x+row.W, pal)
				}
			}
		}
		if overFolder != nil {
			if at, target, row, ok := a.folderDropSpot(lb, *overFolder, dragAt.Y); ok {
				x, y := r.X+row.X-lb.X, r.Y+row.Y-lb.Y
				switch {
				case target == "" || at == dropBefore || at == dropLevel:
					dropLine(p, x, y, x+row.W, pal)
				case at == dropInside:
					p.Fill(ui.Rect{X: x, Y: y, W: row.W, H: row.H}, a.dropTint("folder:"+target, pal), 6)
				case at == dropFirst:
					dropLine(p, x+a.treeIndent(), y+row.H, x+row.W, pal)
				default:
					dropLine(p, x, y+row.H, x+row.W, pal)
				}
			}
		}
	})
}

// folderSpot is where a folder dragged over the row of key, at y in its height h, would go:
// before or after that folder, inside it, or first in it when it is open with folders in it.
// Over a page it goes where that page is, last among the folders of the page's folder or of
// the top level: mark is then the first page there, which it lands above.
func (a *App) folderSpot(d folderDrag, key string, y, h float32) (at int, target, mark string, ok bool) {
	kind, id, _ := strings.Cut(key, ":")
	lib := a.library()
	if !lib.HasFolder(d.id) {
		return 0, "", "", false
	}
	if kind == "page" {
		p := a.pageByID(id)
		if p == nil {
			return 0, "", "", false
		}
		top := *p
		if anc := a.ancestors(id); len(anc) > 0 {
			top = anc[0]
		}
		if a.isShared(top) || top.Template {
			return 0, "", "", false
		}
		first := lib.Top
		if lib.HasFolder(top.FolderID) {
			target, first = top.FolderID, lib.InFolder[top.FolderID]
		}
		if len(first) == 0 || lib.FolderUnder(target, d.id) {
			return 0, "", "", false
		}
		return dropLevel, target, "page:" + first[0].ID, true
	}
	if kind != "folder" || lib.FolderUnder(id, d.id) {
		return 0, "", "", false
	}
	switch {
	case y < h/4:
		return dropBefore, id, "", true
	case y > h*3/4:
		if a.treeExpanded != nil && a.treeExpanded.PeekHas(key) && len(lib.SubFolders[id]) > 0 {
			return dropFirst, id, "", true
		}
		return dropAfter, id, "", true
	}
	return dropInside, id, "", true
}

func (a *App) dropFolder(id, target string, at int) {
	lib := a.library()
	var err error
	switch at {
	case dropBefore:
		err = a.st.MoveFolderBefore(id, lib.FolderParent(target), target)
	case dropAfter:
		err = a.st.MoveFolder(id, lib.FolderParent(target), target)
	case dropFirst:
		err = a.st.MoveFolderBefore(id, target, lib.SubFolders[target][0].ID)
	case dropInside, dropLevel:
		err = a.st.MoveFolder(id, target, "")
	}
	if err != nil {
		a.toast(locales.SidebarCouldNotMove(err.Error()))
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) shownIn(p store.Page) (parent, folder string) {
	if p.ParentID != "" && a.pageByID(p.ParentID) == nil && !p.Template && !a.isShared(p) {
		return "", p.FolderID
	}
	return p.ParentID, p.FolderID
}

func (a *App) dropTint(key string, pal *theme.Palette) style.Color {
	if a.treeSel != nil && a.treeSel.Peek() == key || a.route.Kind == "page" && key == "page:"+a.route.ID {
		return pal.OnAccent.Alpha(0.25)
	}
	return pal.Accent.Alpha(0.12)
}

func dropLine(p *ui.Painter, x, y, right float32, pal *theme.Palette) {
	p.Fill(ui.Rect{X: x + 4, Y: y - 1, W: right - x - 4, H: 2}, pal.Accent, 1)
	p.Fill(ui.Rect{X: x, Y: y - 4, W: 8, H: 8}, pal.Accent, 4)
}

func (a *App) lastSibling(p *store.Page, skip string) bool {
	siblings := a.library().Siblings(*p)
	for k := len(siblings) - 1; k >= 0; k-- {
		if siblings[k].ID != skip || skip == p.ID {
			return siblings[k].ID == p.ID
		}
	}
	return false
}

func (a *App) dropPage(id, key string, at int, out bool) {
	kind, target, _ := strings.Cut(key, ":")
	var parent string
	var move func() error
	switch {
	case kind == "folder":
		move = func() error { return a.st.MovePage(id, "", target, "") }
	case at == dropInside:
		parent, move = target, func() error { return a.st.MovePage(id, target, "", "") }
		a.treeOpen("page", target)
	default:
		t := a.pageByID(target)
		if t == nil {
			return
		}
		var folder string
		parent, folder = a.shownIn(*t)
		switch {
		case at == dropBefore:
			move = func() error { return a.st.MovePageBefore(id, parent, folder, t.ID) }
		case !out && a.treeExpanded != nil && a.treeExpanded.PeekHas(key) && len(a.children(t.ID)) > 0:
			parent, move = t.ID, func() error { return a.st.MovePageBefore(id, t.ID, "", "") }
		default:
			move = func() error { return a.st.MovePage(id, parent, folder, t.ID) }
		}
	}
	if err := a.pageCore().MovePage(id, parent, move); err != nil {
		a.toast(locales.SidebarCouldNotMove(err.Error()))
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) pageMenu(m *ui.Menu, p store.Page, header bool) {
	editable := a.canEdit(p.ID)
	if header {
		m.Item(locales.SidebarAddSubpage()).Disabled(!editable).OnClick(func() {
			a.newPage(p.ID, "")
		})
	}
	if !p.Template {
		a.defaultTemplateMenu(m, locales.TemplateDefaultForPage(), p.DisplayTitle(), p.DefaultTemplateID, !editable, func(id string) error {
			return a.st.SetPageDefaultTemplate(p.ID, id)
		})
	}
	m.Item(locales.CommonRename()).Disabled(!editable).OnClick(func() {
		a.openPage(p.ID)
		if a.page != nil && a.page.id == p.ID {
			a.focusTitle(true)
		}
	})
	if !p.Template {
		m.Item(locales.SidebarMoveTo()).Disabled(!editable).OnClick(func() {
			a.dialogs.openMove(p.ID)
			a.touch()
		})
		m.Item(locales.SidebarDuplicate()).OnClick(func() {
			a.duplicatePage(p)
		})
		m.Item(locales.SidebarSaveAsTemplate()).OnClick(func() {
			a.saveAsTemplate(p)
		})
	}
	m.Separator()
	m.Item(locales.SidebarPageHistory()).OnClick(func() {
		a.openHistory(p.ID)
	})
	server := a.hasServer()
	if !header && server && !p.Template {
		m.Item(locales.SidebarShareEllipsis()).OnClick(func() {
			a.openShare(p.ID)
		})
	}
	m.Submenu(locales.SidebarExport(), func(m *ui.Menu) {
		m.Item(locales.SidebarExportMarkdown()).OnClick(func() {
			a.exportMarkdown(p.ID)
		})
		m.Item(locales.SidebarExportPDF()).OnClick(func() {
			a.exportPDF(p.ID)
		})
	})
	if (server || a.sync.ICloudOn()) && !p.Template {
		m.Item(locales.SidebarKeepOnDevice()).Checked(p.KeepOffline || a.settings.AllPagesOffline).Disabled(a.settings.AllPagesOffline).OnClick(func() {
			if err := a.core().SetKeepOffline(p.ID, !p.KeepOffline); err != nil {
				a.toast(locales.SidebarCouldNotSave(err.Error()))
			}
			if a.revSig != nil {
				a.touch()
			}
		})
	}
	m.Separator()
	m.Item(locales.CommonDelete()).Danger().Disabled(!editable).OnClick(func() {
		a.deletePage(p.ID)
	})
}

func (a *App) sidebarFooter() {
	accountBody := func() {
		ui.DynamicOn(func() string {
			a.track()
			return a.session.DisplayName
		}, func(name string) {
			avatar(name, 26, false)
		})
		ui.Column().Style(style.Grow(1)).Children(func() {
			ui.Text(func() string {
				a.track()
				return a.session.DisplayName
			}).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(theme.C.Text), style.SingleLine(true))
			ui.Show(func() bool {
				a.track()
				return a.accountStatus() != ""
			}, func() {
				ui.Text(func() string {
					a.track()
					return a.accountStatus()
				}).Style(style.FontSize(11.5), style.TextColor(theme.C.TextMuted), style.SingleLine(true))
			})
		})
	}
	ui.Row().Key("sidebar-footer").Style(
		style.Padding(8, 8, 8, 12), style.Gap(10), style.Align(style.Center),
		style.BorderColor(theme.C.Separator), style.BorderWidth(1, 0, 0, 0),
	).Children(func() {
		ui.Show(func() bool {
			a.track()
			return !a.syncOn() && a.hasServer()
		}, func() {
			account := ui.ButtonBase().Key("account").Style(
				style.Grow(1), style.Gap(10), style.Padding(4), style.Margin(-4), style.Radius(7),
				style.Align(style.Center), style.Justify(style.Start),
				style.Dynamic(func() style.Attr {
					pal := theme.Of()
					return style.Hover(style.Background(pal.Hover))
				}),
			).Label(locales.SidebarSignInToSync()).Tooltip(locales.SidebarSignInToSync())
			account.Children(accountBody)
			account.OnClick(func() {
				a.navigate(Route{Kind: "signin"})
			})
		}, func() {
			ui.Row().Key("account").Style(style.Grow(1), style.Gap(10), style.Align(style.Center)).Children(accountBody)
		})
		tools(func() {
			type updateState struct{ ready, busy string }
			ui.DynamicOn(func() updateState {
				a.track()
				return updateState{a.updateReady, a.updateBusy}
			}, func(u updateState) {
				switch {
				case u.ready != "":
					tip := locales.SidebarRestartToUpdate(u.ready)
					iconButton("update", "circle-fading-arrow-up", tip).Style(style.TextColor(theme.C.Accent)).OnClick(func() {
						a.restartToUpdate()
					})
				case u.busy != "":
					b := ui.Button("").Key("update").Label(u.busy).Tooltip(u.busy).Style(style.Padding(6)).Disabled(true)
					b.Children(func() { ui.Spinner().Style(style.Width(16), style.Height(16)) })
				}
			})
			iconButton("bin", "trash", binName()).Style(style.Dynamic(func() style.Attr {
				a.track()
				if a.route.Kind == "bin" {
					pal := theme.Of()
					return style.Of(style.Background(pal.NavSelected), style.TextColor(pal.Text))
				}
				return style.Attr{}
			})).OnClick(func() {
				a.toggleBin()
			})
			iconButton("settings", "settings", locales.SidebarSettings()).Style(style.Dynamic(func() style.Attr {
				a.track()
				if a.settingsOpen {
					pal := theme.Of()
					return style.Of(style.Background(pal.NavSelected), style.TextColor(pal.Text))
				}
				return style.Attr{}
			})).OnClick(func() {
				a.openSettings("account")
			})
		})
	})
}

func (a *App) accountStatus() string {
	switch {
	case !a.syncOn():
		return locales.SidebarOnDevice()
	case a.syncing:
		return locales.SidebarSyncing()
	case a.offlineNow():
		return locales.PageSyncOffline()
	case a.pending > 0:
		return locales.SidebarToSync(a.pending)
	}
	return locales.SidebarSynced()
}

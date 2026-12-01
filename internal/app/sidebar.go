package app

import (
	"slices"
	"strings"
	"time"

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

func (a *App) sidebar(c *ui.Context) {
	pal := theme.Of(c)
	bar := c.TitleBar()
	ui.Row(c.Key("sidebar-top")).Height(max(bar.Height, headerHeight)).Padding(0, 8, 0, bar.Left+8).Gap(2).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Spacer(c)
		tools(c, func() {
			if iconButton(c, "search", "search", locales.SidebarSearch()).Clicked() {
				a.openSearch()
			}
			if iconButton(c, "new-page", "square-pen", locales.SidebarNewPage()).Clicked() {
				a.newPage("", "")
			}
			if iconButton(c, "new-folder", "folder-plus", locales.SidebarNewFolder()).Clicked() {
				a.dialogs.openRenameFolder(nil)
			}
			if iconButton(c, "hide-sidebar", "panel-left", locales.SidebarHide()).Clicked() {
				a.toggleSidebar()
			}
		})
	})
	ui.Row(c.Key("sidebar-tabs")).Padding(0, 12).Margin(0, 0, 10).Shrink(0).Children(func() {
		tab := a.settings.SidebarTab
		if ui.Tabs(c.Key("sidebar-tab"), &tab, locales.SidebarTabPages(), locales.SidebarTabTags(), locales.TodosTitle()).
			Label(locales.SidebarTabsLabel()).Changed() {
			a.sidebarTab(tab)
		}
	})
	switch a.settings.SidebarTab {
	case tabTags:
		a.tagsTree(c)
	case tabTodos:
		a.todosList(c)
	default:
		a.tree(c)
		if len(a.pages) == 0 {
			ui.Text(c, locales.SidebarNoPages()).FontSize(13).TextColor(pal.TextMuted).Padding(0, 18, 12)
		}
	}
	a.sidebarFooter(c)
}

func (a *App) sidebarTab(tab int) {
	if a.settings.SidebarTab != tab {
		a.settings.SidebarTab = tab
		a.saveSettings()
	}
}

func (a *App) showSidebar(tab int) {
	a.sidebarTab(tab)
	if !a.settings.SidebarOpen {
		a.toggleSidebar()
	}
}

func (a *App) sectionHeader(c *ui.Context, key, title string) {
	pal := theme.Of(c)
	t := c.Theme()
	ui.Row(c.Key("section:"+key)).Height(28).Padding(0, 4, 0, 0).Margin(10, 0, 2).
		MarginStart(-(t.Space(4) + t.Space(1))).Grow(1).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(11.5).FontWeight(650).TextColor(pal.TextMuted).Grow(1).LetterSpacing(0.2)
	})
}

func (a *App) folderMenu(m *ui.Menu, f store.Folder) {
	if m.Item(locales.SidebarNewPageInFolder()).Chosen() {
		a.newPage("", f.ID)
	}
	a.defaultTemplateMenu(m, locales.TemplateDefaultForFolder(), f.Name, f.DefaultTemplateID, false, func(id string) error {
		return a.st.SetFolderDefaultTemplate(f, id)
	})
	if m.Item(locales.SidebarNewFolderInFolder()).Chosen() {
		a.dialogs.openNewFolder(f.ID)
	}
	if m.Item(locales.SidebarUploadFile()).Chosen() {
		a.uploadFile(f.ID)
	}
	if m.Item(locales.SidebarRenameEllipsis()).Chosen() {
		ff := f
		a.dialogs.openRenameFolder(&ff)
	}
	if m.Item(locales.SidebarMoveTo()).Chosen() {
		a.dialogs.openMoveFolder(f.ID)
	}
	m.Separator()
	if m.Item(locales.SidebarDeleteFolder()).Danger().Chosen() {
		if err := a.st.DeleteFolder(f); err != nil {
			a.toast(locales.SidebarCouldNotDelete(err.Error()))
			return
		}
		a.toast(locales.SidebarFolderDeleted(f.Name))
	}
}

func (a *App) treeOpen(kind, id string) {
	a.treeState.Open.Add(kind + ":" + id)
	a.saveTree()
}

// saveTree keeps the folders and pages open in the sidebar in the settings
// when they changed, for the next launch.
func (a *App) saveTree() {
	open := &a.treeState.Open
	if open.Len() == len(a.settings.TreeOpen) && !slices.ContainsFunc(a.settings.TreeOpen, func(key string) bool { return !open.Has(key) }) {
		return
	}
	a.settings.TreeOpen = slices.Sorted(open.All())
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

func (a *App) tree(c *ui.Context) {
	var roots []string
	lib := a.library()
	for _, f := range lib.RootFolders {
		roots = append(roots, "folder:"+f.ID)
	}
	for _, p := range lib.Top {
		roots = append(roots, "page:"+p.ID)
	}
	for _, f := range a.files {
		if !lib.HasFolder(f.FolderID) && f.PageID == "" {
			roots = append(roots, "file:"+f.ID)
		}
	}
	if len(lib.Shared) > 0 {
		roots = append(roots, "section:shared")
		for _, p := range lib.Shared {
			roots = append(roots, "page:"+p.ID)
		}
	}
	children := func(key string) []string {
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
	s := &a.treeState
	if a.treeIn.follows(a.route.Kind + ":" + a.route.ID) {
		a.treeRow = -1
		if a.route.Kind == "page" {
			open := "page:" + a.route.ID
			for i := 0; i < s.Rows(); i++ {
				if s.Item(i) == open {
					a.treeRow = i
				}
			}
		}
	}
	s.List.Selected = &a.treeRow
	// The open page stays in the accent while the editor has the keys: the
	// gray of a list without them hardly shows on the sidebar.
	s.List.KeepAccent = true
	s.List.Header = func(i int) bool { return strings.HasPrefix(s.Item(i), "section:") }
	s.List.Label = func(i int) string { return a.treeLabel(s.Item(i)) }
	a.treeRows = a.treeRows[:0]
	opened := s.Open.Len()
	list := ui.Outline(c, s, roots, children, func(key string) { a.treeItem(c, key) }).Grow(1).Padding(0, 8, 12)
	if d, ok := ui.DragOver[pageDrag](list); ok {
		a.treeDrop(c, list, &d, nil)
	}
	if d, ok := ui.DragOver[folderDrag](list); ok {
		a.treeFolderDrop(c, list, &d, nil)
	}
	if d, ok := ui.Drop[pageDrag](list); ok {
		a.treeDrop(c, list, nil, &d)
	}
	if d, ok := ui.Drop[folderDrag](list); ok {
		a.treeFolderDrop(c, list, nil, &d)
	}
	pressed, clicked := a.treeIn.after(list)
	submitted := list.Submitted()
	if (list.Changed() || submitted) && s.Open.Len() == opened && a.treeRow >= 0 && a.treeRow < s.Rows() {
		key := s.Item(a.treeRow)
		kind, id, _ := strings.Cut(key, ":")
		switch kind {
		case "page":
			a.openPage(id)
		case "folder":
			if !pressed && !submitted {
				break
			}
			if s.Open.Has(key) {
				s.Open.Remove(key)
			} else {
				s.Open.Add(key)
			}
		case "file":
			for _, f := range a.files {
				if f.ID == id {
					a.previewFile(f)
				}
			}
		}
	}
	a.saveTree()
	if clicked && clickedOff(s, a.treeRow, func(key string) bool { return strings.HasPrefix(key, "page:") }) {
		a.treeRow = openRow(s, roots, children, func(key string) bool { return a.route.Kind == "page" && key == "page:"+a.route.ID })
	}
}

type treeInput struct {
	focused bool
	// pressedAt is when the pointer pressed the list, since the choice last
	// changed or was submitted, and clickedAt since it last changed: a
	// double click submits as it presses, and changes the choice as it
	// lets go.
	pressedAt, clickedAt time.Time
	open                 string
	wait                 int
}

// handled forgets the press of a click that a row took for itself.
func (in *treeInput) handled() { in.pressedAt, in.clickedAt = time.Time{}, time.Time{} }

// clickedOff reports whether row, which a click chose, is not a page: a
// click on a folder or a tag opens or closes it, and on a file previews
// it, leaving the page open chosen, as a click on their menu button does.
// The keys still move the choice to them.
func clickedOff(s *ui.OutlineState[string], row int, page func(key string) bool) bool {
	return row >= 0 && row < s.Rows() && !page(s.Item(row))
}

// onAccent reports whether key is the item of row, the outline's chosen
// row, and shows in the accent: what in it has a color of its own takes
// OnAccent then.
func onAccent(c *ui.Context, s *ui.OutlineState[string], row int, key string) bool {
	return row >= 0 && row < s.Rows() && s.Item(row) == key && s.List.Emphasized(c)
}

// openRow returns the row of the first item is matches, with the items
// open now: -1 when none shows.
func openRow(s *ui.OutlineState[string], roots []string, children func(string) []string, is func(key string) bool) int {
	row := 0
	var walk func(items []string) int
	walk = func(items []string) int {
		for _, item := range items {
			if is(item) {
				return row
			}
			row++
			if kids := children(item); kids != nil && s.Open.Has(item) {
				if r := walk(kids); r >= 0 {
					return r
				}
			}
		}
		return -1
	}
	return walk(roots)
}

const clickChooses = time.Second

func (in *treeInput) follows(id string) bool {
	if id != in.open {
		in.open, in.wait = id, 3
	}
	if in.wait > 0 {
		in.wait--
		return true
	}
	return !in.focused
}

// after reports whether the pointer pressed the list since its choice
// last changed or was submitted, and whether a click chose the row chosen
// now, not a key.
func (in *treeInput) after(list ui.Element) (pressed, clicked bool) {
	in.focused = list.Focused()
	list.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown {
			in.pressedAt, in.clickedAt = time.Now(), time.Now()
		}
		return false
	})
	recent := func(t time.Time) bool { return !t.IsZero() && time.Since(t) < clickChooses }
	pressed, clicked = recent(in.pressedAt), list.Changed() && recent(in.clickedAt)
	if list.Changed() || list.Submitted() {
		in.pressedAt = time.Time{}
	}
	if list.Changed() {
		in.clickedAt = time.Time{}
	}
	return pressed, clicked
}

func (a *App) treeLabel(key string) string {
	kind, id, _ := strings.Cut(key, ":")
	switch kind {
	case "section":
		if id == "shared" {
			return locales.SidebarSharedWithMe()
		}
	case "folder":
		for _, f := range a.folders {
			if f.ID == id {
				return f.Name
			}
		}
	case "page":
		if p := a.pageByID(id); p != nil {
			return p.DisplayTitle()
		}
	case "file":
		for _, f := range a.files {
			if f.ID == id {
				return f.Name
			}
		}
	}
	return ""
}

func (a *App) treeItem(c *ui.Context, key string) {
	pal := theme.Of(c)
	kind, id, _ := strings.Cut(key, ":")
	if kind == "section" {
		a.sectionHeader(c, id, locales.SidebarSharedWithMe())
		return
	}
	row := ui.Row(c.Key("item:" + key)).Grow(1).Height(26).Gap(6).AlignItems(ui.Center)
	if kind != "file" {
		a.treeRows = append(a.treeRows, treeRow{key, row.Bounds()})
	}
	hovered := row.Hovered()
	accent := onAccent(c, &a.treeState, a.treeRow, key)
	color := pal.Icon
	if accent {
		color = pal.OnAccent
	}
	button := func(name, icon, label string) ui.Element {
		b := iconButton(c, name, icon, label).Size(22, 22).Padding(3).TextColor(color).IgnoreInput(!hovered)
		if !hovered {
			b.Opacity(0)
		}
		return b
	}
	switch kind {
	case "folder":
		var f store.Folder
		for _, x := range a.folders {
			if x.ID == id {
				f = x
			}
		}
		row.Children(func() {
			icon := "folder"
			if a.treeState.Open.Has(key) {
				icon = "folder-open"
			}
			ui.Icon(c, theme.Icon(icon)).FontSize(15)
			cutTip(ui.Text(c, f.Name).FontSize(13.5).Grow(1).SingleLine(), f.Name)
			tools(c, func() {
				button("more", "ellipsis", locales.SidebarFolderActions()).PopoverMenuButton(func(m *ui.Menu) { a.folderMenu(m, f) })
			})
		})
		row.PopoverMenu(func(m *ui.Menu) { a.folderMenu(m, f) })
		row.Drag(folderDrag{id})
		if row.Dragging() {
			row.Opacity(0.4)
		}
		if row.Clicked() {
			if a.treeState.Open.Has(key) {
				a.treeState.Open.Remove(key)
			} else {
				a.treeState.Open.Add(key)
			}
			a.treeIn.handled()
		}
		a.pageDrop(c, row, key)
	case "page":
		p := a.pageByID(id)
		if p == nil {
			return
		}
		row.Children(func() {
			ui.Icon(c, theme.Icon("file-text")).FontSize(15)
			title := cutTip(ui.Text(c, p.DisplayTitle()).FontSize(13.5).Grow(1).SingleLine(), p.DisplayTitle())
			if p.Title == "" && !accent {
				title.TextColor(pal.TextMuted)
			}
			tools(c, func() {
				if hovered && a.canEdit(p.ID) && button("add", "plus", locales.PageAddSubpage()).Clicked() {
					a.newPage(p.ID, "")
				}
				button("more", "ellipsis", locales.PageActions()).PopoverMenuButton(func(m *ui.Menu) { a.pageMenu(m, *p, false) })
			})
		})
		row.PopoverMenu(func(m *ui.Menu) { a.pageMenu(m, *p, false) })
		if a.canEdit(id) {
			row.Drag(pageDrag{id})
			if row.Dragging() {
				row.Opacity(0.4)
			}
			if row.Clicked() {
				a.openPage(id)
				a.treeIn.handled()
			}
		}
		a.pageDrop(c, row, key)
	case "file":
		var f store.File
		for _, x := range a.files {
			if x.ID == id {
				f = x
			}
		}
		row.Children(func() {
			ui.Icon(c, theme.Icon("file")).FontSize(15)
			cutTip(ui.Text(c, f.Name).FontSize(13.5).Grow(1).SingleLine(), f.Name)
		})
		row.PopoverMenu(func(m *ui.Menu) {
			if m.Item(locales.CommonOpen()).Chosen() {
				a.previewFile(f)
			}
			if m.Item(locales.CardOpenExternally()).Chosen() {
				a.openFile(f)
			}
			if m.Item(locales.SidebarDeleteFile()).Danger().Chosen() {
				a.trashFile(f)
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

type treeRow struct {
	key string
	box ui.Rect
}

func (a *App) dropSpot(c *ui.Context, d pageDrag, key string, x, y, h float32) (at int, target string, out int, ok bool) {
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
		indent := a.treeIndent(c)
		for levels := int(-x/indent) + 1; x < 0 && levels > 0 && under(t) && a.lastSibling(t, d.id); levels-- {
			if t, out = a.pageByID(t.ParentID), out+1; t == nil {
				return 0, "", 0, false
			}
		}
		key = "page:" + t.ID
		first := out == 0 && a.treeState.Open.Has(key) && len(a.children(t.ID)) > 0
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

func (a *App) treeIndent(c *ui.Context) float32 {
	if a.treeState.Indent > 0 {
		return a.treeState.Indent
	}
	return c.Theme().Space(4)
}

func (a *App) pageDrop(c *ui.Context, row ui.Element, key string) {
	pal := theme.Of(c)
	spot := func(d pageDrag) (int, string, int, bool) {
		x, y, _ := row.PointerPosition()
		return a.dropSpot(c, d, key, x, y, row.Bounds().H)
	}
	if d, ok := ui.DragOver[pageDrag](row); ok {
		if at, _, _, ok := spot(d); ok {
			if at == dropInside {
				row.Background(a.dropTint(key, pal)).Radius(6)
			} else {
				row.DrawOver(func(p *ui.Painter, r ui.Rect) {
					y := r.Y
					if at == dropAfter {
						y += r.H
					}
					dropLine(p, r.X, y, r.X+r.W, pal)
				})
			}
		}
	}
	if d, ok := ui.Drop[pageDrag](row); ok {
		if at, target, out, ok := spot(d); ok {
			a.dropPage(d.id, target, at, out > 0)
		}
	}
}

func (a *App) treeDrop(c *ui.Context, list ui.Element, over, dropped *pageDrag) {
	pal := theme.Of(c)
	spot := func(d pageDrag) (at int, target string, out int, row ui.Rect, ok bool) {
		lb := list.Bounds()
		lx, ly, _ := list.PointerPosition()
		x, y := lb.X+lx, lb.Y+ly
		end, left := float32(0), lb.X+lb.W
		for _, r := range a.treeRows {
			end, left = max(end, r.box.Y+r.box.H), min(left, r.box.X)
			if y >= r.box.Y && y < r.box.Y+r.box.H {
				at, target, out, ok = a.dropSpot(c, d, r.key, x-r.box.X, y-r.box.Y, r.box.H)
				return at, target, out, r.box, ok
			}
		}
		if y >= end && end > 0 && a.canMoveInside(d.id, "") {
			return dropAfter, "", 0, ui.Rect{X: left, Y: end, W: lb.X + lb.W - 8 - left}, true
		}
		return 0, "", 0, ui.Rect{}, false
	}
	if over != nil {
		if at, target, out, row, ok := spot(*over); ok {
			lb := list.Bounds()
			list.DrawOver(func(p *ui.Painter, r ui.Rect) {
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
					dropLine(p, x-float32(out)*a.treeIndent(c), y, x+row.W, pal)
				}
			})
		}
	}
	if d := dropped; d != nil {
		if at, target, out, _, ok := spot(*d); ok {
			if target == "" {
				if err := a.pageCore().MovePage(d.id, "", func() error { return a.st.MovePage(d.id, "", "", "") }); err != nil {
					a.toast(locales.SidebarCouldNotMove(err.Error()))
				}
				return
			}
			a.dropPage(d.id, target, at, out > 0)
		}
	}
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
		if a.treeState.Open.Has(key) && len(lib.SubFolders[id]) > 0 {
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
}

func (a *App) treeFolderDrop(c *ui.Context, list ui.Element, over, dropped *folderDrag) {
	pal := theme.Of(c)
	spot := func(d folderDrag) (at int, target string, row ui.Rect, ok bool) {
		lb := list.Bounds()
		_, ly, _ := list.PointerPosition()
		y := lb.Y + ly
		end, left := float32(0), lb.X+lb.W
		for _, r := range a.treeRows {
			end, left = max(end, r.box.Y+r.box.H), min(left, r.box.X)
			if y >= r.box.Y && y < r.box.Y+r.box.H {
				var mark string
				at, target, mark, ok = a.folderSpot(d, r.key, y-r.box.Y, r.box.H)
				box := r.box
				for _, m := range a.treeRows {
					if mark != "" && m.key == mark {
						box = m.box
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
	if over != nil {
		if at, target, row, ok := spot(*over); ok {
			lb := list.Bounds()
			list.DrawOver(func(p *ui.Painter, r ui.Rect) {
				x, y := r.X+row.X-lb.X, r.Y+row.Y-lb.Y
				switch {
				case target == "" || at == dropBefore || at == dropLevel:
					dropLine(p, x, y, x+row.W, pal)
				case at == dropInside:
					p.Fill(ui.Rect{X: x, Y: y, W: row.W, H: row.H}, a.dropTint("folder:"+target, pal), 6)
				case at == dropFirst:
					dropLine(p, x+a.treeIndent(c), y+row.H, x+row.W, pal)
				default:
					dropLine(p, x, y+row.H, x+row.W, pal)
				}
			})
		}
	}
	if d := dropped; d != nil {
		if at, target, _, ok := spot(*d); ok {
			if target == "" {
				if err := a.st.MoveFolder(d.id, "", ""); err != nil {
					a.toast(locales.SidebarCouldNotMove(err.Error()))
				}
				return
			}
			a.dropFolder(d.id, target, at)
		}
	}
}

func (a *App) shownIn(p store.Page) (parent, folder string) {
	if p.ParentID != "" && a.pageByID(p.ParentID) == nil && !p.Template && !a.isShared(p) {
		return "", p.FolderID
	}
	return p.ParentID, p.FolderID
}

func (a *App) dropTint(key string, pal *theme.Palette) ui.Color {
	if a.route.Kind == "page" && key == "page:"+a.route.ID {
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
		case !out && a.treeState.Open.Has(key) && len(a.children(t.ID)) > 0:
			parent, move = t.ID, func() error { return a.st.MovePageBefore(id, t.ID, "", "") }
		default:
			move = func() error { return a.st.MovePage(id, parent, folder, t.ID) }
		}
	}
	if err := a.pageCore().MovePage(id, parent, move); err != nil {
		a.toast(locales.SidebarCouldNotMove(err.Error()))
	}
}

func (a *App) pageMenu(m *ui.Menu, p store.Page, header bool) {
	editable := a.canEdit(p.ID)
	if header && m.Item(locales.SidebarAddSubpage()).Disabled(!editable).Chosen() {
		a.newPage(p.ID, "")
	}
	if !p.Template {
		a.defaultTemplateMenu(m, locales.TemplateDefaultForPage(), p.DisplayTitle(), p.DefaultTemplateID, !editable, func(id string) error {
			return a.st.SetPageDefaultTemplate(p.ID, id)
		})
	}
	if m.Item(locales.CommonRename()).Disabled(!editable).Chosen() {
		a.openPage(p.ID)
		if a.page != nil && a.page.id == p.ID {
			a.focusTitle(true)
		}
	}
	if !p.Template {
		if m.Item(locales.SidebarMoveTo()).Disabled(!editable).Chosen() {
			a.dialogs.openMove(p.ID)
		}
		if m.Item(locales.SidebarDuplicate()).Chosen() {
			a.duplicatePage(p)
		}
		if m.Item(locales.SidebarSaveAsTemplate()).Chosen() {
			a.saveAsTemplate(p)
		}
	}
	m.Separator()
	if m.Item(locales.SidebarPageHistory()).Chosen() {
		a.openHistory(p.ID)
	}
	server := a.hasServer()
	if !header && server && !p.Template && m.Item(locales.SidebarShareEllipsis()).Chosen() {
		a.openShare(p.ID)
	}
	m.Submenu(locales.SidebarExport(), func(m *ui.Menu) {
		if m.Item(locales.SidebarExportMarkdown()).Chosen() {
			a.exportMarkdown(p.ID)
		}
		if m.Item(locales.SidebarExportPDF()).Chosen() {
			a.exportPDF(p.ID)
		}
	})
	if (server || a.sync.ICloudOn()) && !p.Template && m.Item(locales.SidebarKeepOnDevice()).Checked(p.KeepOffline || a.settings.AllPagesOffline).Disabled(a.settings.AllPagesOffline).Chosen() {
		if err := a.core().SetKeepOffline(p.ID, !p.KeepOffline); err != nil {
			a.toast(locales.SidebarCouldNotSave(err.Error()))
		}
	}
	m.Separator()
	if m.Item(locales.CommonDelete()).Danger().Disabled(!editable).Chosen() {
		a.deletePage(p.ID)
	}
}

func (a *App) sidebarFooter(c *ui.Context) {
	pal := theme.Of(c)
	ui.Row(c.Key("sidebar-footer")).Padding(8, 8, 8, 12).Gap(10).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Separator).Children(func() {
		signIn := !a.syncOn() && a.hasServer()
		var account ui.Element
		if signIn {
			account = ui.ButtonBase(c.Key("account")).Grow(1).Gap(10).Padding(4).Margin(-4).Radius(7).AlignItems(ui.Center).Justify(ui.Start).
				Label(locales.SidebarSignInToSync()).Tooltip(locales.SidebarSignInToSync())
			if account.Hovered() {
				account.Background(pal.Hover)
			}
		} else {
			account = ui.Row(c.Key("account")).Grow(1).Gap(10).AlignItems(ui.Center)
		}
		account.Children(func() {
			avatar(c, a.session.DisplayName, 26, false)
			ui.Column(c).Grow(1).Children(func() {
				ui.Text(c, a.session.DisplayName).FontSize(13).FontWeight(600).TextColor(pal.Text).SingleLine()
				if status := a.accountStatus(); status != "" {
					ui.Text(c, status).FontSize(11.5).TextColor(pal.TextMuted).SingleLine()
				}
			})
		})
		if signIn && account.Clicked() {
			a.navigate(Route{Kind: "signin"})
		}
		tools(c, func() {
			switch {
			case a.updateReady != "":
				tip := locales.SidebarRestartToUpdate(a.updateReady)
				if iconButton(c, "update", "circle-fading-arrow-up", tip).TextColor(pal.Accent).Clicked() {
					a.restartToUpdate()
				}
			case a.updateBusy != "":
				b := ui.Button(c.Key("update"), "").Label(a.updateBusy).Tooltip(a.updateBusy).Padding(6).Disabled(true)
				b.Children(func() { ui.Spinner(c).Size(16, 16) })
			}
			bin := iconButton(c, "bin", "trash", binName())
			if a.route.Kind == "bin" {
				bin.Background(pal.NavSelected).TextColor(pal.Text)
			}
			if bin.Clicked() {
				a.toggleBin()
			}
			settings := iconButton(c, "settings", "settings", locales.SidebarSettings())
			if a.settingsOpen {
				settings.Background(pal.NavSelected).TextColor(pal.Text)
			}
			if settings.Clicked() {
				a.openSettings("account")
			}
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

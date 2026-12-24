package app

import (
	"context"
	"io"
	"log"
	"maps"
	"mime"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/agents"
	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/export"
	"leaflet/internal/menu"
	"leaflet/internal/recording"
	"leaflet/internal/rendered"
	"leaflet/internal/store"
	"leaflet/internal/templates"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func (a *App) Update(_ string, fn func()) { a.update(fn) }

func (a *App) Live(pageID string) agents.LiveDoc {
	if a.openEditor(pageID) != nil {
		return a.page.live
	}
	return nil
}

func (a *App) openEditor(pageID string) *editor.Editor {
	if a.page != nil && a.page.id == pageID && !a.page.live.Unreadable() {
		return a.page.editor
	}
	return nil
}

func (a *App) SaveNow(pageID string) {
	if a.page != nil && a.page.id == pageID {
		a.savePage()
	}
}

func (a *App) Online() bool { return a.online }

func (a *App) Settings() store.Settings { return a.settings }

func (a *App) Pages() agents.Pages { return a.pageCore() }

func (a *App) Tint(pageID string, ids []string) {
	if a.page == nil || a.page.id != pageID {
		return
	}
	clear(a.page.tinted)
	clear(a.page.lit)
	for _, id := range ids {
		a.page.tinted[id] = true
	}
	if a.dialogs.hideRun = ""; a.page.editor != nil {
		a.page.editor.Refresh()
	}
	if a.revSig != nil {
		a.touch()
	}
}

type host struct{ a *App }

func (h *host) PageTitle(id string) string { return h.a.pageTitleOf(id) }
func (h *host) OpenPage(id string)         { h.a.openPage(id) }
func (h *host) Image(n *doc.Node) (ui.ImageSource, *ui.VideoPlayer, bool) {
	redraw := func() {
		h.a.update(func() {
			if h.a.page != nil && h.a.page.editor != nil {
				h.a.page.editor.Refresh()
			}
		})
	}
	pic, url, failed := h.a.blockImage(n, redraw)
	if pic != nil {
		return pic, h.a.images.player(url, n.ID, redraw), false
	}
	return nil, nil, failed
}

func (h *host) HoldImage(n *doc.Node, p *ui.VideoPlayer) {
	if h.a.images == nil || n == nil || p == nil {
		return
	}
	id := n.ID
	h.a.images.holdPlayer(id, p)
	ui.OnCleanup(func() { h.a.images.releasePlayer(id, p) })
}

// blockImage is the picture an image block shows and the link it is read
// by, or failed when there is none to show; redraw is called once a file it
// waits for has downloaded.
func (a *App) blockImage(n *doc.Node, redraw func()) (pic ui.ImageSource, url string, failed bool) {
	downloaded := func(ok bool) {
		if ok {
			redraw()
		}
	}
	url = n.Str("url")
	if p, ok := strings.CutPrefix(url, "file://"); ok {
		url = fileURL(p) // as a path, which may hold a # or a space
	}
	path := ""
	if f, ok := a.fileByID(n.Str("file_id")); ok {
		done := downloaded
		if _, busy := a.downloads[f.ID]; busy {
			done = nil
		}
		fetching := false
		if path, fetching = a.localFile(f, done); path == "" {
			return nil, url, !fetching
		}
		url = fileURL(path)
	}
	b, failed := a.images.get(url, 0)
	if b != nil {
		return b, url, false
	}
	failed = failed || url == ""
	if failed && path != "" {
		a.lost(path)
	}
	return nil, url, failed
}
func (h *host) Embed(n *doc.Node, width float32)  { h.a.embedBlock(n, width) }
func (h *host) Video(n *doc.Node, width float32)  { h.a.videoBlock(n, width) }
func (h *host) VideoMenu(m *ui.Menu, n *doc.Node) { h.a.videoMenu(m, n) }
func (h *host) Card(n *doc.Node)                  { h.a.linkPreviewBlock(n) }
func (h *host) FactCard(n *doc.Node, w float32)   { h.a.factCardBlock(n, w) }
func (h *host) Map(n *doc.Node, _ float32)        { h.a.mapBlock(n) }
func (h *host) File(n *doc.Node, width float32)   { h.a.fileBlock(n, width) }
func (h *host) FileMenu(m *ui.Menu, n *doc.Node)  { h.a.fileMenu(m, n) }
func (h *host) Recording(n *doc.Node)             { h.a.recordingBlock(n) }

func (h *host) CommentCount(blockID string) int {
	if h.a.page == nil {
		return 0
	}
	return h.a.page.open[blockID]
}

func (h *host) OpenComments(blockID string) { h.a.showComments(blockID) }

func (h *host) CommentPreview(blockID string) {
	a := h.a
	if a.page == nil {
		return
	}
	a.ensureMounted()
	ui.ScrollView().Style(style.MaxHeight(316)).Children(func() {
		ui.Column().Style(style.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				a.track()
				if a.page == nil {
					return
				}
				for _, t := range a.page.threads {
					if t.Root.BlockID != blockID || t.Root.Resolved {
						continue
					}
					t := t
					ui.Column().Key(t.Root.ID).Style(style.Gap(8)).Children(func() {
						if t.Root.Quote != "" {
							quoteChip(t.Root.Quote)
						}
						for _, cm := range t.All() {
							cm := cm
							ui.Column().Key(cm.ID).Style(style.Gap(3)).Children(func() {
								ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									avatar(cm.AuthorName, 18, cm.AuthorKind == "agent")
									ui.Text(cm.AuthorName).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(theme.C.Text), style.SingleLine(true))
									if cm.AuthorKind == "guest" {
										ui.Text(locales.PanelViaPublicLink()).Style(style.FontSize(11.5), style.TextColor(theme.C.TextMuted), style.SingleLine(true))
									}
									ui.Text(humanTime(cm.CreatedAt)).Style(style.FontSize(11.5), style.TextColor(theme.C.TextMuted), style.SingleLine(true))
								})
								if !cm.DeletedAt.IsZero() {
									ui.Text(commentBody(cm)).Style(style.FontSize(13), style.TextColor(theme.C.Text), style.PaddingStart(24))
								} else {
									a.commentText(cm.Body).Style(style.FontSize(13), style.PaddingStart(24))
								}
							})
						}
					})
				}
			})
		})
	})
}

func (h *host) SlashItems(query string) []editor.MenuItem {
	id := ""
	if h.a.page != nil {
		id = h.a.page.id
	}
	return menu.Filter(menu.Slash(templates.Items(h.a.templateChoices(), id, h.a.templateHint)), query)
}

type mentionMenu struct {
	from     mentionsFrom
	agents   []menu.Agent
	items    *menu.Folded
	query    string
	out      []menu.Item
	filtered bool
}

type mentionsFrom struct {
	pages            *store.Page
	folders          *store.Folder
	members          *store.Member
	nPages, nFolders int
	nMembers         int
	user, page       string
}

func (h *host) MentionItems(query string) []editor.MenuItem {
	a := h.a
	m := menu.Mentions{Pages: a.pages, Folders: a.folders, UserID: a.session.UserID}
	for _, o := range a.hub.Options() {
		m.Agents = append(m.Agents, menu.Agent{ProviderID: o.Provider.ID, Name: o.Name(), Model: o.Model})
	}
	if a.page != nil {
		m.PageID, m.Members = a.page.id, a.page.members
	}
	from := mentionsFrom{pages: firstOf(m.Pages), folders: firstOf(m.Folders), members: firstOf(m.Members),
		nPages: len(m.Pages), nFolders: len(m.Folders), nMembers: len(m.Members), user: m.UserID, page: m.PageID}
	mm := &a.mentions
	if mm.items == nil || from != mm.from || !slices.Equal(m.Agents, mm.agents) {
		*mm = mentionMenu{from: from, agents: m.Agents, items: menu.Fold(menu.Mention(m))}
	}
	if !mm.filtered || query != mm.query {
		mm.out, mm.query, mm.filtered = mm.items.Filter(query), query, true
	}
	return mm.out
}

func (h *host) Pick(t editor.Trigger, item editor.MenuItem) {
	a := h.a
	ps := a.page
	if ps == nil {
		return
	}
	ed := ps.editor
	if t.Kind == '@' {
		switch {
		case item.Key == "connect":
			ed.RemoveTrigger(t)
			a.openSettings("providers")
		case strings.HasPrefix(item.Key, "agent:"):
			ed.RemoveTrigger(t)
			choice := store.ModelChoice{ProviderID: strings.TrimPrefix(item.Key, "agent:")}
			at := editor.Pos{ID: t.ID, Off: t.Off}
			a.dialogs.inline = &inlinePrompt{blockID: t.ID, agent: choice, agentName: item.Label, from: at, to: at}
			if a.revSig != nil {
				a.touch()
			}
		case strings.HasPrefix(item.Key, "page:"):
			ed.InsertPageMention(t, strings.TrimPrefix(item.Key, "page:"), item.Label)
		case strings.HasPrefix(item.Key, "user:"):
			ed.InsertMention(t, doc.Mention{Kind: "user", ID: strings.TrimPrefix(item.Key, "user:"), Name: item.Label})
		}
		return
	}
	ed.RemoveTrigger(t)
	if tc, ok := a.templateByKey(item.Key); ok {
		a.insertTemplate(tc)
		return
	}
	if typ, level, ok := menu.Turn(item.Key); ok {
		ed.SetType(typ, level)
		return
	}
	if n, ok := menu.Block(item.Key, a.session.DisplayName); ok {
		ed.InsertBlocks(n)
		switch n.Type {
		case "chart":
			a.dialogs.openChart(n.ID, ed)
		case "card":
			a.dialogs.openCard(n.ID, ed)
		case "math_equation", "diagram":
			a.dialogs.openSource(n)
		}
		return
	}
	switch item.Key {
	case "embed":
		a.dialogs.openEmbed()
	case "subpage":
		a.addSubpageBlock()
	case "video", "link_preview", "image":
		a.dialogs.openLinkDialog(item.Key)
	case "map":
		a.dialogs.openMap("", ed)
	case "file":
		a.uploadIntoPage()
	case "recording":
		a.startRecording(ps.id, "")
	}
}

func (h *host) Comment(blockID, quote string) {
	h.a.panelOpen, h.a.panelTab = true, 1
	h.a.dialogs.newComment = &newComment{blockID: blockID, quote: quote}
	if h.a.revSig != nil {
		h.a.touch()
	}
}

func (h *host) AskAgent(blockID, quote string) {
	ip := &inlinePrompt{blockID: blockID, quote: quote, selection: true}
	ip.from, ip.to = editor.Pos{ID: blockID}, editor.Pos{ID: blockID}
	if from, to := h.a.page.editor.Range(); from.ID == blockID {
		ip.from, ip.to = from, to
		ip.blocks = h.a.page.editor.SelectedBlocks()
	}
	h.a.dialogs.inline = ip
	if h.a.revSig != nil {
		h.a.touch()
	}
}

func (h *host) EditBlock(blockID string) {
	ps := h.a.page
	if ps == nil {
		return
	}
	n := ps.editor.Content.Find(blockID)
	switch {
	case n == nil:
	case n.Type == "chart":
		h.a.dialogs.openChart(blockID, ps.editor)
	case n.Type == "card":
		h.a.dialogs.openCard(blockID, ps.editor)
	case n.Type == "map":
		h.a.dialogs.openMap(blockID, ps.editor)
	case n.Type == "math_equation" || n.Type == "diagram":
		h.a.dialogs.openSource(n)
	case n.Type == "image" && n.Str("file_id") != "":
		h.a.uploadImage(blockID)
	case n.Type == "image" || n.Type == "video":
		h.a.dialogs.editLink(n)
	}
}

func (a *App) addSubpageBlock() {
	ps := a.page
	if ps == nil {
		return
	}
	t := a.defaultTemplate(ps.id, "")
	if !a.flush() {
		return
	}
	p, err := a.st.CreatePage(store.NewPageOptions{ParentID: ps.id})
	if err != nil {
		a.toast(locales.HostErrorCreateSubpage(err.Error()))
		return
	}
	reread(&a.pages, a.st.Pages)
	n := &doc.Node{ID: doc.NewBlockID(), Type: "subpage", Data: map[string]any{"page_id": p.ID}}
	ps.editor.InsertBlocks(n)
	a.treeOpen("page", ps.id)
	a.savePage()
	a.openPage(p.ID)
	if a.page != nil && a.page.id == p.ID {
		a.startFrom(t)
	}
}

func (a *App) uploadImage(blockID string) {
	ps := a.page
	if ps == nil {
		return
	}
	pageID := ps.id
	var exts []string
	for ext := range doc.ImageExts {
		exts = append(exts, strings.TrimPrefix(ext, "."))
	}
	slices.Sort(exts)
	go func() {
		paths, _ := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.HostReplaceImageTitle(),
			Filters: []mygo.FileFilter{{Name: locales.HostImageFiles(), Extensions: exts}}})
		if len(paths) == 0 || !doc.ImageExts[strings.ToLower(filepath.Ext(paths[0]))] {
			return
		}
		a.addFiles(paths[:1], "", pageID, func(f store.File) { a.placeUpload(pageID, blockID, f) })
	}()
}

func (a *App) addFiles(paths []string, folderID, pageID string, added func(f store.File)) {
	for _, path := range paths {
		f, err := a.st.AddFile(path, folderID, pageID, mime.TypeByExtension(strings.ToLower(filepath.Ext(path))))
		a.update(func() {
			if err != nil {
				a.toast(locales.HostErrorAddFile(err.Error()))
				return
			}
			added(f)
		})
	}
}

// placeUpload puts a file added for a page into it: over the picture of the
// block replaced when there is one, as a new block otherwise. The user may
// have left the page while the file was copied, and it then goes to the end
// of the page as stored; a file with no page left to hold it is removed.
func (a *App) placeUpload(pageID, replaced string, f store.File) {
	swap := func(c *doc.Content) bool {
		n := c.Find(replaced)
		if replaced == "" || n == nil || n.Type != "image" {
			return false
		}
		n.Set("url", store.FileURL(f.ID, f.Name))
		n.Set("file_id", f.ID)
		n.Set("alt", f.Name)
		return true
	}
	if ed := a.openEditor(pageID); ed != nil && !ed.ReadOnly {
		if n := ed.Content.Find(replaced); replaced != "" && n != nil && n.Type == "image" {
			ed.Edit(func(c *doc.Content) { swap(c) })
		} else {
			ed.InsertBlocks(store.FileBlock(f))
		}
		return
	}
	placed := false
	err := a.pageCore().EditPage(pageID, func(c *doc.Content) bool {
		placed = swap(c) || c.Insert(doc.Position{At: "end"}, store.FileBlock(f)) == nil
		return placed
	})
	if err == nil && placed {
		title := locales.CommonUntitled()
		if p, err := a.st.Page(pageID); err == nil {
			title = p.DisplayTitle()
		}
		a.toast(locales.HostAddedToPage(f.Name, title))
		return
	}
	if err := a.st.DeleteFile(f); err != nil {
		log.Printf("file %s: %v", f.Name, err)
	}
	a.toast(locales.HostFileNotAdded(f.Name))
}

func (a *App) uploadIntoPage() {
	ps := a.page
	if ps == nil {
		return
	}
	pageID := ps.id
	go func() {
		paths, _ := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.HostUploadTitle()})
		a.addFiles(paths, "", pageID, func(f store.File) { a.placeUpload(pageID, "", f) })
	}()
}

func (a *App) uploadFile(folderID string) {
	go func() {
		paths, _ := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.HostUploadTitle()})
		if len(paths) == 0 {
			return
		}
		a.addFiles(paths, folderID, "", func(store.File) {})
	}()
}

func (a *App) openFile(f store.File) {
	delete(a.downloadFails, f.ID)
	a.lost(f.LocalPath)
	path, fetching := a.localFile(f, func(ok bool) {
		if here, found := a.fileByID(f.ID); ok && found && here.LocalPath != "" {
			openSafely(here.LocalPath)
		} else {
			a.toast(locales.HostDownloadFailed(f.Name))
		}
	})
	if path == "" {
		a.notHere(f, fetching)
		return
	}
	openSafely(path)
}

// notHere says why a file asked for is not shown: it is on its way, or it
// cannot be had now.
func (a *App) notHere(f store.File, fetching bool) {
	if fetching {
		a.toast(locales.HostDownloading(f.Name))
		return
	}
	a.toast(locales.HostNotOnDevice(f.Name))
}

func openSafely(path string) {
	go func() {
		markDownloaded(path)
		if runsAsProgram(path) {
			mygo.Shell.ShowItemInFolder(path)
			return
		}
		_ = mygo.Shell.OpenPath(path)
	}()
}

var programExts = map[string]bool{
	".app": true, ".command": true, ".tool": true, ".terminal": true, ".sh": true, ".bash": true, ".zsh": true, ".csh": true,
	".ksh": true, ".fish": true, ".pkg": true, ".mpkg": true, ".dmg": true, ".scpt": true, ".scptd": true, ".applescript": true,
	".workflow": true, ".action": true, ".fileloc": true, ".webloc": true, ".inetloc": true, ".afploc": true, ".ftploc": true,
	".mobileconfig": true, ".jar": true, ".jnlp": true, ".py": true, ".pyw": true, ".pl": true, ".rb": true, ".php": true,
	".exe": true, ".com": true, ".bat": true, ".cmd": true, ".msi": true, ".msp": true, ".msix": true, ".msixbundle": true,
	".appx": true, ".appxbundle": true, ".appinstaller": true, ".application": true, ".gadget": true, ".ps1": true,
	".psm1": true, ".psd1": true, ".vb": true, ".vbs": true, ".vbe": true, ".js": true, ".jse": true, ".wsf": true,
	".wsh": true, ".wsc": true, ".sct": true, ".hta": true, ".scr": true, ".cpl": true, ".msc": true, ".inf": true,
	".lnk": true, ".pif": true, ".reg": true, ".appref-ms": true, ".url": true, ".website": true, ".scf": true,
	".library-ms": true, ".search-ms": true, ".searchconnector-ms": true, ".settingcontent-ms": true, ".chm": true,
	".hlp": true, ".diagcab": true, ".xbap": true, ".desktop": true, ".appimage": true, ".run": true, ".deb": true,
	".rpm": true, ".flatpakref": true, ".snap": true, ".iso": true, ".img": true, ".cdr": true, ".sparseimage": true,
	".sparsebundle": true, ".vhd": true, ".vhdx": true, ".pyz": true, ".pyzw": true, ".prefpane": true, ".saver": true,
}

func runsAsProgram(path string) bool {
	if programExts[strings.ToLower(filepath.Ext(path))] {
		return true
	}
	info, err := os.Stat(path)
	return err == nil && runtime.GOOS != "windows" && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func (a *App) fileByID(id string) (store.File, bool) {
	if id == "" {
		return store.File{}, false
	}
	from := listsFrom{files: firstOf(a.files), nFiles: len(a.files)}
	if a.fileIndex == nil || from != a.fileIndexFrom {
		a.fileIndex, a.fileIndexFrom = make(map[string]int, len(a.files)), from
		for i, f := range a.files {
			if _, ok := a.fileIndex[f.ID]; !ok {
				a.fileIndex[f.ID] = i
			}
		}
	}
	i, ok := a.fileIndex[id]
	if !ok {
		return store.File{}, false
	}
	return a.files[i], true
}

type presence struct {
	there bool
	at    time.Time
}

func (a *App) onDevice(path string) bool {
	if p, ok := a.present[path]; ok && (p.there || time.Since(p.at) < imageRetry) {
		return p.there
	}
	_, err := os.Stat(path)
	if a.present == nil {
		a.present = map[string]presence{}
	}
	a.present[path] = presence{there: err == nil, at: time.Now()}
	return err == nil
}

func (a *App) lost(path string) { delete(a.present, path) }

// localFile is where a file is on this device. When it is not here, it is
// downloaded if it can be: fetching reports that a download is under way,
// and done is told how it ended.
func (a *App) localFile(f store.File, done func(ok bool)) (path string, fetching bool) {
	if f.LocalPath != "" && a.onDevice(f.LocalPath) {
		return f.LocalPath, false
	}
	if waiting, ok := a.downloads[f.ID]; ok {
		if done != nil {
			a.downloads[f.ID] = append(waiting, done)
		}
		return "", true
	}
	if f.StoragePath == "" || !a.sync.CanFetch() || a.downloadFailed(f.ID) {
		return "", false
	}
	if a.downloads == nil {
		a.downloads = map[string][]func(bool){}
	}
	a.downloads[f.ID] = []func(bool){done}
	var err error
	a.offMain(func() {
		ctx, cancel := context.WithTimeout(context.Background(), recording.DownloadWait(f.SizeBytes))
		defer cancel()
		var r io.ReadCloser
		r, err = a.sync.FetchReader(ctx, "files", f.StoragePath)
		if err == nil {
			_, err = a.st.DownloadedFileFrom(f.ID, r)
			_ = r.Close()
		}
	}, func() {
		waiting := a.downloads[f.ID]
		delete(a.downloads, f.ID)
		if err != nil {
			log.Printf("download %s: %v", f.Name, err)
			if a.downloadFails == nil {
				a.downloadFails = map[string]time.Time{}
			}
			a.downloadFails[f.ID] = time.Now()
			a.later(imageRetry, func() {})
		} else {
			delete(a.downloadFails, f.ID)
			a.reload(store.Change{Table: "files"})
		}
		for _, done := range waiting {
			if done != nil {
				done(err == nil)
			}
		}
	})
	return "", true
}

func (a *App) downloadFailed(id string) bool {
	at, ok := a.downloadFails[id]
	return ok && time.Since(at) < imageRetry
}

func (a *App) exportMarkdown(id string) {
	if a.page != nil && a.page.id == id && !a.savePage() {
		return
	}
	a.exportContent(id, func(c *doc.Content) {
		p := a.pageByID(id)
		if p == nil {
			return
		}
		opts := a.markdownOptions()
		opts.Link = export.Moments(c)
		md := doc.PageMarkdown(p.DisplayTitle(), a.withTranscripts(id, c), opts)
		name := safeName(p.DisplayTitle()) + ".md"
		go func() {
			path, _ := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: locales.HostExportTitle(), DefaultPath: name})
			if path == "" {
				return
			}
			err := export.Save(path, strings.NewReader(md))
			a.update(func() {
				if err != nil {
					a.toast(locales.HostErrorExport(err.Error()))
				} else {
					a.toast(locales.HostExported(filepath.Base(path)))
				}
			})
		}()
	})
}

func (a *App) keptHere(p store.Page) bool { return a.keeper().Keeps(p) }

func (a *App) keeper() export.Keeper {
	k := export.Keeper{SyncOn: a.syncOn(), AllOffline: a.settings.AllPagesOffline}
	if a.page != nil {
		k.Pulled = append(k.Pulled, a.page.id)
	}
	if a.pub != nil && a.pulled(a.pub.page) {
		k.Pulled = append(k.Pulled, a.pub.page)
	}
	return k
}

func (a *App) exportContent(id string, use func(c *doc.Content)) {
	p := a.pageByID(id)
	if p == nil {
		return
	}
	if a.keptHere(*p) {
		if c := a.st.Content(id); c != nil {
			use(c)
			return
		}
	}
	if a.sync.CanSync() {
		a.toast(locales.HostDownloading(p.DisplayTitle()))
	}
	var c *doc.Content
	var err error
	a.offMain(func() {
		a.sync.Hold(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			c, err = a.sync.RefreshContent(ctx, id)
		})
	}, func() {
		if err != nil {
			log.Printf("export %s: %v", id, err)
			c = a.st.Content(id)
		}
		switch {
		case c != nil:
			use(c)
		case err != nil:
			a.toast(locales.HostErrorExport(err.Error()))
		default:
			a.toast(locales.HostErrorExport(locales.CardNotOnDevice()))
		}
	})
}

func safeName(s string) string { return export.SafeName(s) }

func (a *App) loadMembers(pageID string) {
	if p, err := a.st.Page(pageID); err == nil && p.SpaceID == a.st.Session().SpaceID && !a.sync.ICloudOn() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = a.sync.LoadMembers(ctx, pageID)
}

// imageRetry is how long a failed lookup waits before it is tried again.
const imageRetry = time.Minute

func inFolder(dir, path string) bool { return export.InFolder(dir, path) }

var embedURL = map[bool]string{true: "https://embed.app.capyvibe.leaflet/", false: "about:blank"}[runtime.GOOS == "windows"]

func hexOf(c style.Color) string {
	const digits = "0123456789abcdef"
	out := []byte{'#'}
	for _, v := range []uint8{c.R, c.G, c.B} {
		out = append(out, digits[v>>4], digits[v&15])
	}
	return string(out)
}

type embedScroll struct{ a *App }

type embedSize struct {
	h, w float32
	kept bool
}

func (s *embedScroll) Size(id string, h, w float64) {
	s.a.update(func() {
		s.a.embedSizes[id] = embedSize{h: float32(min(max(h, 0), 4000)), w: float32(w)}
	})
}

func (s *embedScroll) Zoomed(id string, zoomed bool) {
	s.a.update(func() {
		if zoomed {
			s.a.embedZoomed[id] = true
		} else {
			delete(s.a.embedZoomed, id)
		}
	})
}

func (s *embedScroll) Exit(id string) {
	s.a.update(func() {
		if ps := s.a.page; ps != nil && ps.fullDiagram != "" && fullView(ps.fullDiagram) == id {
			s.a.leaveFullDiagram()
		}
	})
}

func (a *App) zoomEmbed(key, how string) {
	v := a.embeds[key]
	if v == nil {
		return
	}
	page := v.Page()
	script := `document.getElementById("f").contentWindow.postMessage({leafletZoom: ` + strconv.Quote(how) + `}, "*")`
	go func() { _, _ = page.Eval(script) }()
}

const maxEmbedWheel = 2000

func (s *embedScroll) Scroll(id string, dy float64) {
	dy = max(min(dy, maxEmbedWheel), -maxEmbedWheel)
	s.a.update(func() {
		if a := s.a; a.embedOver == id && a.embeds[id] != nil {
			a.embedWheel += float32(dy)
		}
	})
}

type embedWheelKey struct {
	rev uint64
	dy  float32
}

func (a *App) scrollByEmbeds(ps *pageState) {
	a.ensureMounted()
	sc := ps.scrollState()
	ui.Watch(func() embedWheelKey {
		a.ensureUI()
		return embedWheelKey{rev: a.revSig.Get(), dy: a.embedWheel}
	}, func(k, _ embedWheelKey) {
		if k.dy == 0 {
			return
		}
		a.embedWheel = 0
		y := ui.Untrack(sc.Y)
		maxY := ui.Untrack(sc.MaxY)
		step := max(min(k.dy, maxEmbedWheel), -maxEmbedWheel)
		sc.ScrollTo(0, max(min(y+step, maxY), 0))
	})
}

// embedTitle is an embed's title as it shows: the one an embed gets without
// one, as an agent's, in the app's language.
func embedTitle(n *doc.Node) string {
	if title := n.Str("title"); !doc.IsDefaultEmbedTitle(title) {
		return title
	}
	return locales.DialogEmbedTitle()
}

func (a *App) embedBlock(n *doc.Node, width float32) {
	switch n.Type {
	case "math_equation", "diagram":
		a.renderedBlock(n, width)
		return
	}
	a.ensureMounted()
	key, id := blockView(n.ID), n.ID
	ui.OnCleanup(func() {
		if a.page == nil || !a.page.editor.HasBlock(id) {
			a.letGoEmbed(key)
			delete(a.embedIn, key)
			delete(a.embedSizes, key)
			delete(a.embedFailed, key)
			delete(a.embedToPage, key)
		}
	})
	height := float32(min(max(n.Int("height", 320), 120), 1200))
	const pad = 14
	hovered := ui.NewSignal(false)
	box := ui.Column().Key("embed:"+n.ID).Style(
		style.Padding(12, pad, pad), style.Gap(10), style.Radius(10),
		style.BorderWidth(1), style.BorderColor(theme.C.Divider), style.Background(theme.C.Surface),
	).OnHover(func(in bool) { hovered.Set(in) })
	box.Children(func() {
		ui.Row().Style(style.Height(24), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(func() string {
				a.track()
				return embedTitle(a.liveNode(n))
			}).Style(style.FontWeight(650), style.FontSize(15), style.TextColor(theme.C.Text), style.Grow(1), style.SingleLine(true))
			ui.Show(func() bool {
				a.track()
				return a.page != nil && !a.page.editor.ReadOnly
			}, func() {
				b := ui.ButtonBase().Key("edit").Style(
					style.Height(24), style.Padding(0, 8), style.Gap(4), style.Radius(6), style.Align(style.Center),
					style.Opacity(func() float32 {
						if hovered.Get() {
							return 1
						}
						return 0
					}),
					style.Dynamic(func() style.Attr {
						pal := theme.Of()
						return style.Of(
							style.TextColor(pal.TextMuted),
							style.Hover(style.Background(pal.Hover)),
						)
					}),
				).IgnoreInput(func() bool { return !hovered.Get() }).Label(locales.HostEditEmbed())
				b.Children(func() {
					ui.Icon(theme.Icon("pencil")).Style(style.FontSize(12))
					ui.Text(locales.CommonEdit()).Style(style.FontSize(12))
				})
				b.OnClick(func() {
					a.dialogs.editEmbed(a.liveNode(n))
					a.touch()
				})
			})
		})
		html := n.Str("html")
		a.sandbox(key, embedInput{src: html, kind: n.Type}, func() string { return html }, width-2-2*pad, embedFrame, height)
	})
}

// embedFrame is the height of an embed's frame for its content's: the
// content's own, from 120 to 1200, so that the frame neither scrolls nor
// leaves space under what it holds. The block's stored height sizes the
// frame only until its content says how tall it is.
func embedFrame(content float32) float32 { return min(max(content, 120), 1200) }

type embedInput struct {
	src, kind string
	bg        style.Color
	dark      bool
	toPage    bool
}

type embedZone uint8

const (
	embedMidZone embedZone = iota
	embedNearZone
	embedFarZone
)

type sandboxWatchKey struct {
	rev  uint64
	zone embedZone
	bg   style.Color
	dark bool
}

type sandboxView struct {
	v   *mygo.WebView
	err string
}

func (a *App) sandbox(key string, in embedInput, page func() string, w float32, fit func(float32) float32, height float32) {
	a.ensureMounted()
	if a.embedBuilt == nil {
		a.embedBuilt = map[string]bool{}
	}
	a.embedBuilt[key] = true

	initZone := embedMidZone
	if fit == nil {
		initZone = embedNearZone
	}
	zone := ui.NewSignal(initZone)
	var holder ui.Element
	if fit != nil {
		holder = ui.Column().Key("frame:" + key).Style(style.Width(style.Fill))
		ui.AfterFrame(func() {
			near, far := embedNear(holder.Bounds())
			switch {
			case near:
				zone.Set(embedNearZone)
			case far:
				zone.Set(embedFarZone)
			default:
				zone.Set(embedMidZone)
			}
		})
	}

	viewSig := ui.NewSignal(sandboxView{})
	heightSig := ui.NewSignal(height)
	readySig := ui.NewSignal(false)

	ui.Watch(func() sandboxWatchKey {
		pal := theme.Of()
		a.ensureUI()
		return sandboxWatchKey{
			rev:  a.revSig.Get(),
			zone: zone.Get(),
			bg:   pal.Surface,
			dark: pal.Dark,
		}
	}, func(k, _ sandboxWatchKey) {
		curIn := in
		curIn.bg, curIn.dark = k.bg, k.dark
		size, sized := a.embedSizes[key]
		curH := height
		if sized && fit != nil && abs32(size.w-w) < 4 {
			curH = fit(size.h)
		}
		ready := sized && !size.kept
		v := a.embeds[key]
		if v != nil && a.embedToPage[key] != curIn.toPage {
			a.letGoEmbed(key)
			delete(a.embedIn, key)
			v = nil
		}
		if why, failed := a.embedFailed[key]; v == nil && failed {
			heightSig.Set(curH)
			readySig.Set(false)
			viewSig.Set(sandboxView{err: why})
			return
		}
		if fit != nil && v != nil && k.zone == embedFarZone {
			a.letGoEmbed(key)
			v = nil
		}
		made := false
		if v == nil && k.zone == embedNearZone && a.win != nil {
			wv, err := a.win.NewWebView(embedViewOptions(k.bg, curIn.toPage))
			if err != nil {
				log.Printf("embed %s: %v", key, err)
				a.embedFailed[key] = err.Error()
				heightSig.Set(curH)
				readySig.Set(false)
				viewSig.Set(sandboxView{err: err.Error()})
				return
			}
			p := wv.Page()
			p.OnWillNavigate(func(e *mygo.NavigateEvent) {
				if !strings.HasPrefix(e.URL, "about:") && !strings.HasPrefix(e.URL, "data:") {
					e.PreventDefault()
				}
			})
			p.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
			a.embeds[key] = wv
			if curIn.toPage {
				a.embedToPage[key] = true
			} else {
				delete(a.embedToPage, key)
			}
			v, made = wv, true
		}
		if v != nil && (made || a.embedIn[key] != curIn) {
			if was, ok := a.embedIn[key]; ok && was == curIn && sized {
				size.kept = true
				a.embedSizes[key] = size
			} else {
				delete(a.embedSizes, key)
			}
			v.Page().LoadHTML(rendered.EmbedPage(key, page(), hexOf(curIn.bg), curIn.dark, !curIn.toPage), embedURL)
			a.embedIn[key] = curIn
			delete(a.embedZoomed, key)
			ready = false
		}
		heightSig.Set(curH)
		readySig.Set(ready)
		viewSig.Set(sandboxView{v: v})
	})

	show := func() {
		ui.DynamicOn(viewSig.Get, func(sv sandboxView) {
			if sv.err != "" {
				ui.Text(locales.HostEmbedError(sv.err)).Style(style.TextColor(theme.C.TextMuted))
				return
			}
			if sv.v == nil {
				ui.Box().Style(style.Height(heightSig), style.Width(style.Fill), style.Radius(6), style.Background(theme.C.Ground))
				return
			}
			wv := ui.WebView(sv.v).Style(style.Width(style.Fill), style.Radius(6))
			wv.OnHover(func(over bool) {
				if over {
					a.embedOver = key
				} else if a.embedOver == key {
					a.embedOver = ""
				}
			})
			ui.OnCleanup(func() {
				if a.embedOver == key {
					a.embedOver = ""
				}
			})
			opacity := func() float32 {
				if readySig.Get() {
					return 1
				}
				return 0
			}
			if fit == nil {
				wv.Style(style.Grow(1), style.Opacity(opacity))
				return
			}
			wv.Style(style.Height(heightSig), style.Opacity(opacity))
			ui.Show(func() bool { return !readySig.Get() }, func() {
				ui.Box().Style(
					style.Width(style.Fill), style.Radius(6), style.Background(theme.C.Ground),
					style.Dynamic(func() style.Attr {
						h := heightSig.Get()
						return style.Of(style.Height(h), style.Margin(-h, 0, 0, 0))
					}),
				)
			})
		})
	}
	if fit == nil {
		show()
		return
	}
	holder.Children(show)
}

func embedViewOptions(bg style.Color, toPage bool) mygo.WebViewOptions {
	return mygo.WebViewOptions{BackgroundColor: hexOf(bg), ScrollToContainer: toPage,
		Page: mygo.PageOptions{TrustedOrigins: []string{strings.TrimSuffix(embedURL, "/")},
			PreloadScript: rendered.NoRTC, PreloadAllFrames: true}}
}

func embedNear(r ui.Rect) (near, far bool) {
	c := ui.Current()
	wh := ui.Untrack(func() float32 { return c.Size().Get().Height })
	if wh <= 0 {
		return true, false
	}
	if r.W <= 0 && r.H <= 0 {
		return false, false
	}
	var away float32
	switch {
	case r.Y+r.H < 0:
		away = -(r.Y + r.H)
	case r.Y > wh:
		away = r.Y - wh
	}
	return away <= wh, away > 3*wh
}

func blockView(id string) string { return "block:" + id }

func fullView(id string) string { return "full:" + id }

func viewBlock(key string) (id string, full bool) {
	kind, id, _ := strings.Cut(key, ":")
	return id, kind == "full"
}

func (a *App) letGoEmbed(key string) {
	if v := a.embeds[key]; v != nil {
		v.Destroy()
	}
	delete(a.embeds, key)
	delete(a.embedZoomed, key)
	if a.embedOver == key {
		a.embedOver = ""
	}
}

func (a *App) dropEmbeds() {
	gone := func(key string) bool {
		id, _ := viewBlock(key)
		return a.page == nil || !a.page.editor.HasBlock(id)
	}
	for key := range a.embeds {
		if _, full := viewBlock(key); gone(key) || !a.embedBuilt[key] && !full {
			a.letGoEmbed(key)
		}
	}
	clear(a.embedBuilt)
	maps.DeleteFunc(a.embedIn, func(key string, _ embedInput) bool { return gone(key) })
	maps.DeleteFunc(a.embedSizes, func(key string, _ embedSize) bool { return gone(key) })
	maps.DeleteFunc(a.embedZoomed, func(key string, _ bool) bool { return gone(key) })
	maps.DeleteFunc(a.embedToPage, func(key string, _ bool) bool { return gone(key) })
	maps.DeleteFunc(a.embedFailed, func(key, _ string) bool { return gone(key) })
}

func abs32(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

var _ agents.Host = (*App)(nil)

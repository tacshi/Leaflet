package app

import (
	"cmp"
	"context"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"leaflet/internal/agents"
	"leaflet/internal/core"
	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/guard"
	"leaflet/internal/library"
	"leaflet/internal/live"
	mapsvc "leaflet/internal/maps"
	"leaflet/internal/mediaserver"
	"leaflet/internal/recording"
	"leaflet/internal/remote"
	"leaflet/internal/store"
	syncsvc "leaflet/internal/sync"
	"leaflet/internal/templates"
	"leaflet/internal/theme"
	"leaflet/internal/web"
	"leaflet/locales"
)

type Route struct {
	Kind string
	ID   string
}

type App struct {
	st       *store.Store
	win      *mygo.Window
	post     func(func())
	uiPost   func(func())
	backend  *remote.Client
	sync     *syncsvc.Service
	hub      *agents.Hub
	rec      *recording.Controller
	cr       *core.Core
	capture  *webCapture
	winMu    sync.Mutex
	starting bool
	early    []func()

	revSig      *ui.Signal[uint64]
	toastSig    *ui.Signal[uint64]
	sidebarWSig *ui.Signal[float32]
	panelWSig   *ui.Signal[float32]

	settings      store.Settings
	endpointKeyMu sync.Mutex
	endpointKeys  atomic.Int64
	session       store.Session
	online        bool

	pages                []store.Page
	templates            []store.Page
	templateHints        map[string]templateHint // by template ID
	goneStarters         map[string]bool
	todos                []store.PageTodo
	todosStale           bool
	dayCache             todoDayCache
	todoSel              *ui.Signal[string]
	todoIn               treeInput
	folders              []store.Folder
	files                []store.File
	providers            []store.Provider
	lib                  *library.Tree
	libFrom              arrangedFrom
	pageIndex            map[string]*store.Page
	pageIndexFrom        listsFrom
	fileIndex            map[string]int
	fileIndexFrom        listsFrom
	present              map[string]presence
	mentions             mentionMenu
	editable             map[string]bool // whether each page can be edited, as last read; main thread only
	recs                 map[string]recView
	recsLoading          map[string]bool
	recsGen              int
	recOpen              map[string]bool
	templateHintsLoading map[string]string
	pending              int
	conflicts            []store.ConflictRow
	syncing              bool
	syncError            string
	syncErr              error
	icloudStop           context.CancelFunc
	icloudBusy           bool

	route    Route
	router   *ui.Router
	routerAt string
	visits   int
	page     *pageState

	sidebarW        float32
	treeExpanded    *ui.Set[string]
	treeSel         *ui.Signal[string]
	treeIndentPx    float32
	treeIn          treeInput
	treeRows        map[string]ui.Element
	tagOpen         *ui.Set[string]
	tagSel          *ui.Signal[string]
	tagIn           treeInput
	panelOpen       bool
	panelW          float32
	panelTab        int
	agentScope      int
	panelTabsW      float32
	settingsOpen    bool
	settingsSection string
	toasts          []toast
	toastUntil      time.Time
	account         accountState
	form            providerForm
	formGen         int
	chatgptRead     map[string]bool
	speech          speechState
	external        externalState
	signIn          signInState
	supa            supabaseState
	supaRuns        int
	players         map[string]*player

	dialogs                  dialogs
	bin                      binState
	md                       markdown.Options // agents' answers, their tables drawn with simple lines
	inlineMD                 markdown.Options // agents' answers in the inline prompt, as md
	commentMD                markdown.Options // comments, as agents' answers, but cards without pictures
	cellMD                   markdown.Options // a cell of a table of md, inlineMD or commentMD
	mapViews                 mapViews
	pageMD                   markdown.Options // a page as Markdown, as its history and the Trash show it
	images                   *imageCache
	downloads                map[string][]func(bool)
	downloadFails            map[string]time.Time
	fetchingCopy             bool
	fetchedAudio             []string
	leaving                  bool
	embeds                   map[string]*mygo.WebView
	embedIn                  map[string]embedInput
	embedSizes               map[string]embedSize
	embedZoomed              map[string]bool
	embedToPage              map[string]bool
	embedFailed              map[string]string
	embedOver                string
	embedWheel               float32
	embedBuilt               map[string]bool
	videos                   map[string]*mygo.WebView
	media                    mediaserver.Server
	fileMedia                map[string]string
	fileFailed               map[string]bool
	now                      nowPlaying
	fileNow                  fileStatus
	fileNowAt                time.Time
	fileWatch                map[string]chan struct{}
	followLines, followRead  bool
	followAt                 float32
	sitePlayers              bool
	playSpeed                float64
	systemAudio              systemAudio
	systemWatch, systemHeard bool
	line                     lineKey
	lineRow                  ui.Element
	lineMoved                bool
	rolls                    map[string]*roll
	fileToTranscribe         string
	fileTranscribeWith       string
	preview                  *filePreview
	videoInfo                webAnswers[videoInfo]
	notesRead                map[string]readNotes
	notesOpen                map[string]bool
	linkInfo                 webAnswers[web.LinkInfo]
	drafts                   map[string]*pageDrafts
	widthsTimer              *time.Timer

	tray          *mygo.Tray
	trayShown     trayState
	trayBuilt     bool
	updatable     bool
	updateLooking bool
	updateBusy    string
	updateReady   string
	updateFailed  string
	quitting      bool
	recKeeping    bool
	relaunching   bool
	recKeptAt     time.Time
	running       func() // releases holdRunning's hold on App Nap
	openView      store.OpenView
	viewTimer     *time.Timer

	// watch is the corner window showing the edits of agents outside the app.
	watch agentWatch

	pub         *pubLink
	cloudflared cloudflaredInfo
	pubPage     struct {
		sync.Mutex
		id     string
		served bool
	}
}

func (a *App) ensureUI() {
	if a.revSig == nil {
		a.revSig = ui.NewSignal(uint64(0))
	}
	if a.toastSig == nil {
		a.toastSig = ui.NewSignal(uint64(0))
	}
	if a.sidebarWSig == nil {
		sw := a.sidebarW
		if sw <= 0 {
			sw = 240
		}
		a.sidebarWSig = ui.NewSignal(sw)
	}
	if a.panelWSig == nil {
		pw := a.panelW
		if pw <= 0 {
			pw = 340
		}
		a.panelWSig = ui.NewSignal(pw)
	}
	if a.treeExpanded == nil {
		a.treeExpanded = ui.NewSet(a.settings.TreeOpen...)
	}
	if a.treeSel == nil {
		a.treeSel = ui.NewSignal("")
	}
	if a.tagOpen == nil {
		a.tagOpen = ui.NewSet[string]()
	}
	if a.tagSel == nil {
		a.tagSel = ui.NewSignal("")
	}
	if a.todoSel == nil {
		a.todoSel = ui.NewSignal("")
	}
}

func (a *App) mountUI() {
	a.ensureUI()
	c := ui.Current()
	if c != nil {
		post := c.Post
		a.winMu.Lock()
		a.uiPost = post
		a.winMu.Unlock()
	}
	if currentApp() == a {
		return
	}
	registerApp(c, a)
	ui.OnCleanup(func() { unregisterApp(c, a) })
}

func (a *App) track() {
	a.ensureUI()
	a.revSig.Get()
}

func (a *App) touch() {
	a.ensureUI()
	if a.sidebarW > 0 && a.sidebarWSig.Peek() != a.sidebarW {
		a.sidebarWSig.Set(a.sidebarW)
	}
	if a.panelW > 0 && a.panelWSig.Peek() != a.panelW {
		a.panelWSig.Set(a.panelW)
	}
	a.revSig.Set(a.revSig.Peek() + 1)
}

func (a *App) setPub(p *pubLink) {
	a.pub = p
	a.pubPage.Lock()
	a.pubPage.id, a.pubPage.served = "", false
	if p != nil {
		a.pubPage.id, a.pubPage.served = p.page, p.serving()
	}
	a.pubPage.Unlock()
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) publiclyLinked(pageID string) bool {
	a.pubPage.Lock()
	defer a.pubPage.Unlock()
	return a.pubPage.id != "" && a.pubPage.id == pageID
}

func (a *App) publiclyServed(pageID string) bool {
	a.pubPage.Lock()
	defer a.pubPage.Unlock()
	return a.pubPage.served && a.pubPage.id == pageID
}

type toast struct {
	text, action string
	fn           func()
}

type pageState struct {
	app                      *App
	id                       string
	editor                   *editor.Editor
	title                    string
	titleIn                  ui.Element
	savedTitle               string
	focusTitle               int
	selectTitle              bool
	titleTimer               *time.Timer
	titleAtEnd, titleLeave   bool
	tags                     []string
	tagsEditing, tagsFocused bool
	live                     *live.Page
	threads                  []store.Thread
	open                     map[string]int
	members                  []store.Member
	tinted                   map[string]bool
	lit                      map[string]time.Time
	caretSet                 bool
	scroll                   *ui.ScrollState
	view                     ui.Element
	content                  ui.Element
	scrollTo                 string
	scrollWait               int
	held                     string
	heldUntil                time.Time
	heldAt                   float32
	fullDiagram              string
	fullMap                  string
	outlineOpen              *ui.Set[string]
	outlineSel               *ui.Signal[string]
	outlineSeen              map[string]bool
	outlineKeys              bool
}

func (ps *pageState) scrollState() *ui.ScrollState {
	if ps.scroll == nil {
		ps.scroll = ui.NewScrollState()
	}
	return ps.scroll
}

func (ps *pageState) ensureOutline() (*ui.Set[string], *ui.Signal[string]) {
	if ps.outlineOpen == nil {
		ps.outlineOpen = ui.NewSet[string]()
	}
	if ps.outlineSel == nil {
		ps.outlineSel = ui.NewSignal("")
	}
	return ps.outlineOpen, ps.outlineSel
}

func Run() {
	a := &App{embeds: map[string]*mygo.WebView{}, embedIn: map[string]embedInput{}, embedSizes: map[string]embedSize{},
		embedZoomed: map[string]bool{}, embedToPage: map[string]bool{}, embedFailed: map[string]string{}, videos: map[string]*mygo.WebView{}}
	if a.firstInstance() {
		launch(a)
	}
}

var singleInstance = func() bool { return mygo.App.RequestSingleInstanceLock() }

var launch = (*App).launch

func (a *App) firstInstance() bool {
	if os.Getenv("LEAFLET_DATA_DIR") != "" {
		return true
	}
	if !singleInstance() {
		return false
	}
	mygo.App.OnSecondInstance(func([]string, string) { a.update(a.showWindow) })
	return true
}

func (a *App) launch() {
	theme.RegisterFonts()
	registerCapture()
	mygo.BindAs("Embeds", &embedScroll{a: a})
	mygo.BindAs("Maps", &mapService{a: a})
	mapsvc.SetVersion(mygo.App.Version())
	mygo.Use(updater.New(updater.Options{DisableAutomaticChecks: true}))
	mygo.App.OnNotificationClick(a.notificationClicked)
	a.keepDevState()
	mygo.App.WhenReady(func() {
		if err := a.start(); err != nil {
			mygo.Dialog.Error(locales.AppStartFailed(), err.Error())
			mygo.App.Quit()
			return
		}
		a.restoreDevState(mygo.App.RestoredState())
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func DataDir() string {
	if d := os.Getenv("LEAFLET_DATA_DIR"); d != "" {
		return d
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".leaflet")
	}
	return dir
}

func (a *App) start() error {
	a.winMu.Lock()
	a.starting = true
	a.winMu.Unlock()
	c, err := core.Open(core.Config{
		Platform: core.Platform{
			DataDir:     DataDir(),
			Online:      func() bool { return mygo.Network.Status().Online },
			OpenURL:     func(u string) { go func() { _ = mygo.Shell.OpenExternal(u) }() },
			WatchICloud: a.watchICloud,
			Watched:     a.watched,
		},
		Agents: a,
		OnSyncState: func(running bool, err error) {
			a.update(func() {
				a.syncing = running
				a.syncErr, a.syncError = err, a.syncMessage(err)
			})
		},
		OnPageContent: func(pageID string) {
			a.update(func() { a.externalContent(pageID) })
		},
		OnChange: func(ch store.Change) { a.update(func() { a.reload(ch) }) },
	})
	if err != nil {
		return err
	}
	st := c.Store
	a.st, a.backend, a.sync, a.hub, a.rec = st, c.Remote, c.Sync, c.Hub, c.Rec
	a.keepCore(c)
	a.settings = st.Settings()
	a.sidebarW = a.settings.SidebarWidth
	a.panelW = a.settings.PanelWidth
	a.panelOpen = false
	a.ensureUI()
	for _, key := range a.settings.TreeOpen {
		a.treeExpanded.Add(key)
	}
	a.applyTheme()
	a.session = st.Session()
	a.images = newImageCache(st.Dir)
	a.loadSpeechKeys()
	a.md.OnLink = func(url string) bool {
		if id, ok := doc.PageLinkID(url); ok {
			at, moment := doc.LinkMoment(url)
			if !moment {
				at = -1
			}
			a.update(func() {
				if !a.pageOpen() && a.panelShown() {
					a.fromWorkspace()
				}
				a.openLink(id, doc.LinkBlock(url), at)
			})
			return true
		}
		if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "mailto:") {
			u := url
			go func() { _ = mygo.Shell.OpenExternal(u) }()
			return true
		}
		return false
	}
	for _, o := range []*markdown.Options{&a.inlineMD, &a.commentMD, &a.cellMD, &a.pageMD} {
		o.OnLink = a.md.OnLink
	}
	for _, o := range []*markdown.Options{&a.md, &a.inlineMD, &a.commentMD, &a.cellMD, &a.pageMD} {
		o.CodeLink = a.codeLink
	}
	linesTables(&a.md, &a.cellMD)
	linesTables(&a.inlineMD, &a.cellMD)
	linesTables(&a.commentMD, &a.cellMD)
	a.md.Code = map[string]func(*markdown.CodeBlockView){"card": a.chatCard(a.panelWidth, true), "map": a.chatMap}
	a.inlineMD.Code = map[string]func(*markdown.CodeBlockView){"card": a.chatCard(a.inlineWidth, true), "map": a.chatMap}
	a.commentMD.Code = map[string]func(*markdown.CodeBlockView){"card": a.chatCard(nil, false), "map": a.chatMap}
	a.hub.PublicLink = a.publiclyLinked
	go func() {
		defer guard.Recover()
		a.hub.WatchPublicLinks(context.Background(), a.sync.CanSync)
	}()
	a.online = mygo.Network.Status().Online
	mygo.Network.OnChanged(func(s mygo.NetworkStatus) {
		a.update(func() {
			a.online = s.Online
			if s.Online {
				a.sync.Kick()
				a.hub.KickPublicLinks()
			}
		})
	})
	a.startWatch()
	go st.WatchOthers(time.Second, nil, func() { a.update(a.outsideChange) })
	a.reloadAll()
	a.route = Route{Kind: "home"}
	_ = st.SetOpenView(nil)
	if last, ok := st.Value(store.LastPageKey); ok && a.pageByID(last) != nil {
		a.openPage(last)
	} else if len(a.pages) > 0 {
		a.openPage(a.pages[0].ID)
	}
	a.router = ui.NewRouter(a.route.path())
	a.router.Transition = ui.PageNone
	a.router.MaxKeepAlive = -1
	a.routerAt = a.router.Path()
	a.setMenu()
	mygo.App.OnLocaleChanged(func(string) {
		a.update(func() {
			a.setMenu()
			a.trayBuilt = false
			a.refreshTray()
		})
	})
	a.startReminders()
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:                "Leaflet",
		Width:                1240,
		Height:               820,
		MinWidth:             windowMinW,
		MinHeight:            480,
		StateKey:             "main",
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 9, Y: 16},
		TitleBarHeight:       headerHeight,
		Vibrancy:             mygo.VibrancySidebar,
		Content:              ui.View(a.view),
	})
	a.winMu.Lock()
	a.win, a.starting = win, false
	for _, fn := range a.early {
		win.Update(fn)
	}
	a.early = nil
	a.winMu.Unlock()
	a.startTray()
	a.win.OnClose(a.closing)
	a.win.OnFocus(func() { a.update(a.watchFront) })
	mygo.App.OnBeforeQuit(a.beforeQuit)
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			a.update(a.showWindow)
		}
	})
	a.updatable = mygo.Updater.Enabled()
	go a.checkForUpdate()
	a.capture = &webCapture{win: a.win}
	a.rec.Attach(a.capture, func(fn func()) { a.update(func() { fn(); a.refreshTray(); a.holdRunning() }) })
	go a.findSpeech()
	a.loadSpeechKeys()
	a.core().Start()
	return nil
}

func (a *App) closing(e *mygo.CloseEvent) {
	saved := a.flush()
	if a.tray != nil && !a.quitting {
		e.PreventDefault()
		a.win.Hide()
		return
	}
	if !saved {
		e.PreventDefault()
		a.quitting, a.relaunching = false, false
		return
	}
	if a.keepRecording() {
		e.PreventDefault()
		return
	}
	a.rec.Stop()
	a.stopPub()
	a.endView()
	a.closeWatch()
}

func (a *App) beforeQuit(e *mygo.QuitEvent) {
	if e.SessionEnding {
		// Logout or shutdown: the quit can't wait, and the process may end
		// once this returns. The page is saved here; a recording under way
		// is cut off and RecoverInterrupted repairs it at the next start. A
		// transcription is cut short: what it uploaded and could not delete
		// before the process ends is deleted at the next start.
		a.quitting = true
		a.flush()
		a.rec.CutShort()
		a.stopPub()
		a.endView()
		return
	}
	if !a.flush() {
		e.PreventDefault()
		a.relaunching = false
		a.showWindow()
		return
	}
	if a.keepRecording() {
		e.PreventDefault()
		return
	}
	a.quitting = true
	a.rec.CutShort()
	a.stopPub()
	a.endView()
}

// quitWait is the longest a quit waits for a recording to be saved and its
// live transcript to end, and for the transcriptions under way to end.
var quitWait = 20 * time.Second

// cutShortWait is how long a quit then waits for the transcriptions it cut
// short to delete what they put on a provider's side. What they could not
// delete by then is deleted at the next start.
var cutShortWait = 5 * time.Second

var (
	quitApp     = func() { mygo.App.Quit() }
	relaunchApp = func() { mygo.App.Relaunch() }
	keepRunning = func(reason string) func() { return mygo.Power.KeepRunning(reason) }
)

// holdRunning keeps macOS from putting Leaflet into App Nap while it
// records or transcribes, which would throttle the capture and the live
// transcript's streaming when its window is hidden or covered.
func (a *App) holdRunning() {
	busy := a.rec.Active() || len(a.rec.Transcribing) > 0 || len(a.rec.TranscribingFiles) > 0
	switch {
	case busy && a.running == nil:
		a.running = keepRunning("Recording and transcribing")
	case !busy && a.running != nil:
		a.running()
		a.running = nil
	}
}

// keepRecording reports whether a quit has to wait for a recording, or for
// an audio file's transcription: it stops the recording under way, and
// quits again once the audio and the transcripts are stored, or once
// quitWait has passed and what still runs is cut short, so that it deletes
// what it uploaded rather than leaving it with the provider. The quit that
// follows the wait is let through whatever is left unsaved.
func (a *App) keepRecording() bool {
	if a.recKeeping {
		return true
	}
	if time.Since(a.recKeptAt) < keptFor || !a.rec.Active() && a.rec.Saving() == 0 {
		return false
	}
	// Each file being transcribed holds the quit once.
	files := !a.rec.Active() && a.rec.Saving() <= len(a.rec.TranscribingFiles)
	a.rec.Stop()
	a.recKeeping = true
	a.showWindow()
	if files {
		a.toast(locales.AppFinishingTranscription())
	} else {
		a.toast(locales.AppSavingRecording())
	}
	a.offMain(func() {
		if !a.rec.Settle(quitWait) {
			a.rec.CutShort()
			a.rec.Settle(cutShortWait)
		}
	}, func() {
		a.recKeeping, a.recKeptAt = false, time.Now()
		if relaunch := a.relaunching; relaunch {
			a.relaunching = false
			relaunchApp()
			return
		}
		quitApp()
	})
	return true
}

const keptFor = 5 * time.Second

func (a *App) watched(id string) bool {
	if a.publiclyServed(id) {
		return true
	}
	a.winMu.Lock()
	win := a.win
	a.winMu.Unlock()
	return win != nil && win.IsVisible() && !win.IsMinimized() && !mygo.App.IsHidden()
}

func (a *App) core() *core.Core {
	if c := a.cr; c != nil && c.Store == a.st && c.Remote == a.backend && c.Sync == a.sync && c.Hub == a.hub && c.Rec == a.rec {
		return c
	}
	return a.keepCore(&core.Core{Store: a.st, Remote: a.backend, Sync: a.sync, Hub: a.hub, Rec: a.rec})
}

func (a *App) keepCore(c *core.Core) *core.Core {
	c.OpenURL = func(u string) { go func() { _ = mygo.Shell.OpenExternal(u) }() }
	c.WatchICloud = a.watchICloud
	c.Settings = func() store.Settings { return a.settings }
	c.SaveSettings = func(s store.Settings) { a.settings = s; a.saveSettings() }
	a.cr = c
	return c
}

func (a *App) headless() bool {
	a.winMu.Lock()
	defer a.winMu.Unlock()
	return a.win == nil && a.post == nil && !a.starting
}

func (a *App) offMain(work, then func()) {
	if a.headless() {
		work()
		then()
		return
	}
	go func() {
		defer guard.Recover()
		work()
		a.update(then)
	}()
}

func (a *App) later(d time.Duration, fn func()) *time.Timer {
	if a.headless() {
		fn()
		return nil
	}
	return time.AfterFunc(d, func() { a.update(fn) })
}

func (a *App) update(fn func()) {
	run := func() {
		fn()
		if a.revSig != nil {
			a.touch()
		}
	}
	a.winMu.Lock()
	w := a.win
	uiPost := a.uiPost
	if w == nil && a.starting {
		a.early = append(a.early, run)
		a.winMu.Unlock()
		return
	}
	a.winMu.Unlock()
	if w == nil {
		if a.post != nil {
			a.post(run)
			return
		}
		if uiPost != nil {
			uiPost(run)
			return
		}
		run()
		return
	}
	w.Update(run)
}

func (a *App) applyTheme() {
	theme.Look(a.settings.Theme == "sepia", a.settings.Accent)
	f := a.settings.Fonts
	theme.SetFonts(f.Latin, f.Chinese, f.Japanese, f.Code)
	switch a.settings.Theme {
	case "light", "sepia":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (a *App) saveSettings() {
	if err := a.st.SaveSettings(a.settings); err != nil {
		log.Printf("settings: %v", err)
	}
}

func (ps *pageState) setThreads(ts []store.Thread, _ error) {
	ps.threads, ps.open = ts, map[string]int{}
	for _, t := range ts {
		if !t.Root.Resolved {
			ps.open[t.Root.BlockID]++
		}
	}
	if ps.app != nil && ps.app.revSig != nil {
		ps.app.touch()
	}
}

func (a *App) reloadAll() {
	for _, t := range []string{"pages", "folders", "files", "model_providers", "outbox", "conflicts", "session"} {
		a.reload(store.Change{Table: t})
	}
}

func reread[T any](list *[]T, read func() ([]T, error)) {
	l, err := read()
	if err != nil {
		log.Printf("read: %v", err)
		return
	}
	*list = l
}

func (a *App) reload(ch store.Change) {
	all := ch.Table == "*"
	switch ch.Table {
	case "*", "pages", "page_members", "session":
		a.editable = nil
	}
	if all || ch.Table == "recordings" {
		a.recsGen++
		a.recsLoading = nil
	}
	if all || ch.Table == "pages" || ch.Table == "page_contents" {
		if a.watch.shown && (all || ch.Table == "pages") {
			a.redrawWatch()
		}
		reread(&a.pages, a.st.Pages)
		reread(&a.templates, a.st.Templates)
		a.dropTemplateHints()
		maps.DeleteFunc(a.drafts, func(id string, _ *pageDrafts) bool { return id != agents.WorkspaceID && a.pageByID(id) == nil })
		a.todosStale = true
		if a.page != nil {
			if p := a.pageByID(a.page.id); p == nil {
				if _, err := a.st.Page(a.page.id); err == nil && !a.flush() {
					if err := a.st.AddHistory(a.page.id, a.page.editor.Doc(), "autosave", "", "Autosave"); err != nil {
						log.Printf("page %s: %v", a.page.id, err)
					}
				}
				a.discardPage()
				a.route = Route{Kind: "home"}
			} else if ps := a.page; p.Title != ps.savedTitle {
				if ps.title == ps.savedTitle {
					ps.title = p.Title
				}
				ps.savedTitle = p.Title
			}
		}
	}
	if all || ch.Table == "folders" {
		reread(&a.folders, a.st.Folders)
	}
	if all || ch.Table == "key_values" {
		a.goneStarters = nil
	}
	if all || ch.Table == "files" {
		reread(&a.files, a.st.Files)
		clear(a.present)
	}
	if (all || ch.Table == "pages" || ch.Table == "files") && a.route.Kind == "bin" {
		a.loadBin()
	}
	if all || ch.Table == "model_providers" {
		if providers, err := a.st.Providers(); err == nil {
			a.providers = providers
			if c, ok := a.settings.Default(); ok && !slices.ContainsFunc(providers, func(p store.Provider) bool { return p.ID == c.ProviderID }) {
				a.settings.DefaultModel = ""
			}
		}
	}
	if all || ch.Table == "outbox" {
		a.pending = a.st.PendingCount()
	}
	if all || ch.Table == "conflicts" || ch.Table == "pages" {
		reread(&a.conflicts, a.st.Conflicts)
	}
	if all || ch.Table == "session" {
		a.session = a.st.Session()
		a.leasePub()
		a.hub.KickPublicLinks()
	}
	if a.page != nil && (all || ch.Table == "comments" && (ch.PageID == "" || ch.PageID == a.page.id)) {
		a.page.setThreads(a.st.Threads(a.page.id))
	}
	if a.page != nil && (all || ch.Table == "page_members") {
		reread(&a.page.members, func() ([]store.Member, error) { return a.st.Members(a.page.id) })
	}
	if all || ch.Table == "page_members" || ch.Table == "pages" || ch.Table == "session" {
		a.pageEditable()
	}
	a.pubChanged(ch)
	if a.page != nil && (all || ch.Table == "comments" || ch.Table == "pages") {
		a.page.editor.Refresh()
	}
	if a.revSig != nil {
		a.touch()
	}
}

type listsFrom struct {
	pages, templates   *store.Page
	files              *store.File
	nPages, nTemplates int
	nFiles             int
}

func (a *App) pageByID(id string) *store.Page {
	from := listsFrom{pages: firstOf(a.pages), templates: firstOf(a.templates), nPages: len(a.pages), nTemplates: len(a.templates)}
	if a.pageIndex == nil || from != a.pageIndexFrom {
		a.pageIndex, a.pageIndexFrom = make(map[string]*store.Page, len(a.pages)+len(a.templates)), from
		for _, list := range [][]store.Page{a.pages, a.templates} {
			for i := range list {
				if _, ok := a.pageIndex[list[i].ID]; !ok {
					a.pageIndex[list[i].ID] = &list[i]
				}
			}
		}
	}
	return a.pageIndex[id]
}

type arrangedFrom struct {
	pages, templates   *store.Page
	nPages, nTemplates int
	folders            *store.Folder
	nFolders           int
	space              string
}

func (a *App) library() *library.Tree {
	from := arrangedFrom{firstOf(a.pages), firstOf(a.templates), len(a.pages), len(a.templates), firstOf(a.folders), len(a.folders), a.session.SpaceID}
	if a.lib == nil || from != a.libFrom {
		a.lib, a.libFrom = library.Arrange(a.session.SpaceID, slices.Concat(a.pages, a.templates), a.folders), from
	}
	return a.lib
}

func (a *App) children(id string) []store.Page { return a.library().Children[id] }

func firstOf[T any](list []T) *T {
	if len(list) == 0 {
		return nil
	}
	return &list[0]
}

func (a *App) isShared(p store.Page) bool { return p.SpaceID != a.session.SpaceID }

func (a *App) ancestors(id string) []store.Page {
	var out []store.Page
	seen := map[string]bool{}
	for p := a.pageByID(id); p != nil && p.ParentID != "" && !seen[p.ID]; {
		seen[p.ID] = true
		parent := a.pageByID(p.ParentID)
		if parent == nil {
			break
		}
		out = append([]store.Page{*parent}, out...)
		p = parent
	}
	return out
}

func (a *App) isUnder(id, other string) bool {
	return id == other || slices.ContainsFunc(a.ancestors(id), func(p store.Page) bool { return p.ID == other })
}

// routeKinds is each kind of route but home, which is at "/", and whether it names what it shows in its path: a page
// by its id, a day of to-dos by its key.
var routeKinds = map[string]bool{"page": true, "day": true, "signin": false, "bin": false}

func (r Route) path() string {
	named, ok := routeKinds[r.Kind]
	switch {
	case !ok:
		return "/"
	case named:
		return "/" + r.Kind + "/" + r.ID
	}
	return "/" + r.Kind
}

func routeAt(path string) Route {
	kind, rest, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	named, ok := routeKinds[kind]
	switch {
	case !ok:
		return Route{Kind: "home"}
	case named:
		return Route{Kind: kind, ID: rest}
	}
	return Route{Kind: kind}
}

func (a *App) routeTitle() string {
	switch a.route.Kind {
	case "page":
		return a.pageTitleOf(a.route.ID)
	case "day":
		now := time.Now()
		return todoDayTitle(a.todoDay(a.route.ID, now), now)
	case "signin":
		return locales.CommonSignIn()
	case "bin":
		return binName()
	}
	return "Leaflet"
}

func (a *App) openSettings(section string) {
	a.flush()
	if section == "" {
		section = "account"
	}
	a.settingsSection, a.settingsOpen = section, true
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) toggleSettings() {
	if a.settingsOpen {
		a.closeSettings()
		return
	}
	a.openSettings("account")
}

// closeSettings also ends what Settings had open, so a dialog half filled
// in, as the one that deletes the account, is not there waiting the next
// time, and a sign-in started there, which only Settings shows, does not
// go on waiting out of sight.
func (a *App) closeSettings() {
	a.settingsOpen = false
	a.account.deleteOpen, a.account.confirm = false, ""
	a.account.cancelRenewal()
	a.form.end()
	a.form = providerForm{}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) navigate(r Route) {
	a.closeSettings()
	if r == a.route {
		return
	}
	if a.show(r) {
		a.follow()
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) show(r Route) bool {
	if !a.closePage() {
		return false
	}
	a.route = r
	switch r.Kind {
	case "page":
		a.loadPage(r.ID)
	case "bin":
		a.loadBin()
	}
	if a.revSig != nil {
		a.touch()
	}
	return true
}

func (a *App) back() { a.step(-1) }

func (a *App) forward() { a.step(1) }

// step goes back or forward past the pages that are gone, so a deleted
// page in the history does not stand between the user and the one before:
// follow goes on past them the way the router moved.
func (a *App) step(by int) {
	if a.router == nil {
		return
	}
	a.router.Go(by)
	a.follow()
}

// gone reports whether a route of the history has nothing left to show: a
// page deleted, or the sign-in screen once this device syncs, signed in or
// through iCloud, whose forms would sign in over the account in use.
func (a *App) gone(r Route) bool {
	switch r.Kind {
	case "page":
		return a.pageByID(r.ID) == nil
	case "signin":
		return a.syncOn()
	}
	return false
}

// visitKey numbers the router's entries in the order they were made, in
// their locations' query: as Push drops the entries after the one shown,
// the history is always in that order, so follow tells by the numbers
// which way the router moved when it moves on its own, as the title bar's
// Back and Forward and the pages they list move it.
const visitKey = "visit"

// location is where the router keeps route r in the entry made in visit
// n: its path, with the number, but for the router's first entry.
func location(r Route, n int) string {
	if n == 0 {
		return r.path()
	}
	return r.path() + "?" + visitKey + "=" + strconv.Itoa(n)
}

// visitOf is the number of the visit a location was made in.
func visitOf(loc string) int {
	u, err := url.Parse(loc)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(u.Query().Get(visitKey))
	return n
}

// push adds route r to the router's history, after the entry shown.
func (a *App) push(r Route) {
	a.visits++
	a.router.Push(location(r, a.visits))
	a.routerAt = a.router.Location()
}

// follow keeps the route shown and the router's history together. When the
// router moved, as Back and Forward move it, the route it shows follows,
// past the entries that are gone the same way it moved, or home in the
// place of the last of them when there is nothing beyond. A route shown
// otherwise, as navigate shows one, is added to the history.
func (a *App) follow() {
	if a.router == nil {
		return
	}
	at := a.router.Location()
	if at == a.routerAt {
		if a.route.path() != a.router.Path() {
			a.push(a.route)
		}
		return
	}
	way := cmp.Compare(visitOf(at), visitOf(a.routerAt))
	further := a.router.CanGoBack
	if way > 0 {
		further = a.router.CanGoForward
	}
	for way != 0 && a.gone(routeAt(a.router.Path())) && further() {
		a.router.Go(way)
	}
	r := routeAt(a.router.Path())
	if a.gone(r) {
		r = Route{Kind: "home"}
		a.router.Replace(location(r, visitOf(a.router.Location())))
	}
	a.routerAt = a.router.Location()
	if r != a.route && !a.show(r) {
		a.push(a.route)
	}
}

func (a *App) openPage(id string) {
	if !a.pageExists(id) {
		a.toast(locales.EditorPageNotFound())
		return
	}
	a.closePreview()
	if a.route.Kind == "page" && a.route.ID == id {
		a.closeSettings()
		if appInFront(a) {
			a.watchFront()
		}
		return
	}
	for _, p := range a.ancestors(id) {
		a.treeOpen("page", p.ID)
	}
	if a.win == nil && a.router == nil {
		if a.closePage() {
			a.route = Route{Kind: "page", ID: id}
			a.loadPage(id)
			if a.revSig != nil {
				a.touch()
			}
		}
		return
	}
	a.navigate(Route{Kind: "page", ID: id})
}

// pageExists reports whether there is a page to open, reading the pages
// again for one made since they were last read.
func (a *App) pageExists(id string) bool {
	if a.pageByID(id) != nil {
		return true
	}
	if p, err := a.st.Page(id); err != nil || !p.DeletedAt.IsZero() {
		return false
	}
	reread(&a.pages, a.st.Pages)
	reread(&a.templates, a.st.Templates)
	return a.pageByID(id) != nil
}

func (a *App) loadPage(id string) {
	if !a.closePage() {
		return
	}
	p := a.pageByID(id)
	if p == nil {
		a.route = Route{Kind: "home"}
		return
	}
	lp, content := live.Open(a.st, id, live.Options{
		Post:    a.update,
		CanEdit: func() bool { return a.canEdit(id) && !a.leaving },
		Notify:  a.toast,
		Saved:   func() { a.sync.KickPush(); a.update(func() {}) },
	})
	ps := &pageState{app: a, id: id, title: p.Title, savedTitle: p.Title, live: lp, tinted: map[string]bool{}, scroll: ui.NewScrollState()}
	ed := editor.New(content, &host{a: a})
	ed.Size = float32(a.settings.TextSize)
	ed.ModClickLinks = a.settings.ModClickLinks
	ed.Tinted = ps.tinted
	ed.OnChange = func() {
		a.scheduleSave()
		a.viewChanged()
		if a.revSig != nil {
			a.touch()
		}
	}
	ed.OnSelect = a.viewChanged
	ps.editor = ed
	lp.Attach(pageEditor{ed})
	ps.setThreads(a.st.Threads(id))
	ps.members, _ = a.st.Members(id)
	a.page = ps
	if appInFront(a) {
		a.watchFront()
	}
	a.pageEditable()
	a.sync.SetOpen(id, true)
	_ = a.st.SetValue(store.LastPageKey, id)
	a.viewChanged()
	if a.backend.SignedIn() {
		go a.loadMembers(id)
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) closePage() bool {
	if a.page == nil {
		return true
	}
	if !a.flush() {
		return false
	}
	a.discardPage()
	return true
}

func (a *App) discardPage() {
	id := a.page.id
	a.page.live.Close()
	if t := a.page.titleTimer; t != nil {
		t.Stop()
	}
	a.page = nil
	a.viewChanged()
	a.pullStops(id)
	d := &a.dialogs
	d.newComment, d.inline = nil, nil
	d.chartOpen, d.chartEditor = false, nil
	d.cardOpen, d.cardEditor = false, nil
	d.mapOpen, d.mapEditor = false, nil
	d.stopMap()
	d.embedOpen, d.linkOpen, d.sourceOpen = false, false, false
	d.recOpen, d.notesOpen, d.speakerOpen = false, false, false
	a.fileToTranscribe = ""
	a.dropEmbeds()
	a.dropVideos()
	a.dropPlayers()
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) pageEditable() {
	if a.page != nil {
		a.page.live.SetReadOnly(!a.canEdit(a.page.id) || a.page.live.Unreadable() || a.leaving)
	}
}

func (a *App) canEdit(id string) bool {
	if v, ok := a.editable[id]; ok {
		return v
	}
	p := a.pageByID(id)
	v := p != nil && a.st.CanEdit(*p)
	if a.editable == nil {
		a.editable = map[string]bool{}
	}
	a.editable[id] = v
	return v
}

func (a *App) ownsPage(id string) bool {
	p := a.pageByID(id)
	return p != nil && !a.isShared(*p)
}

func (a *App) scheduleSave() {
	if a.page != nil {
		a.page.live.Edited()
	}
}

func (a *App) savePage() bool {
	if a.page == nil {
		return true
	}
	return a.page.live.Save()
}

func (a *App) flush() bool {
	if a.page == nil {
		return true
	}
	title := true
	if a.page.title != "" || a.pageByID(a.page.id) != nil {
		title = a.saveTitle()
	}
	return a.savePage() && title
}

func (a *App) saveTitle() bool {
	ps := a.page
	if ps == nil {
		return true
	}
	p := a.pageByID(ps.id)
	if p == nil || p.Title != ps.title {
		// The pages listed may be a change behind the one stored.
		q, err := a.st.Page(ps.id)
		if err != nil {
			return true
		}
		p = &q
	}
	switch {
	case p.Title == ps.title:
		ps.savedTitle = ps.title
	case ps.title == ps.savedTitle:
		// Renamed elsewhere, not here: the stored title is the newer one.
		ps.title, ps.savedTitle = p.Title, p.Title
	case a.st.CanEdit(*p):
		if err := a.st.RenamePage(ps.id, ps.title); err != nil {
			a.toast(locales.AppErrorRename(err.Error()))
			return false
		}
		ps.savedTitle = ps.title
	}
	return true
}

func (a *App) externalContent(pageID string) {
	if a.page != nil && a.page.id == pageID {
		a.page.live.External()
	}
}

type pageEditor struct{ *editor.Editor }

func (e pageEditor) SetReadOnly(readOnly bool) {
	if e.ReadOnly != readOnly {
		e.ReadOnly = readOnly
		e.Refresh()
	}
}

func (a *App) outsideChange() {
	a.reload(store.Change{Table: "*"})
	if a.page != nil {
		a.externalContent(a.page.id)
	}
	a.agentsEdited()
	a.sync.Kick()
}

func (a *App) notifyToasts() {
	if a.toastSig != nil {
		a.toastSig.Set(a.toastSig.Peek() + 1)
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) toast(text string) {
	a.toasts = append(a.toasts, toast{text: text})
	a.holdRunBar(4 * time.Second)
	a.notifyToasts()
}

const actionToastTime = 8 * time.Second

func (a *App) toastAction(text, action string, fn func()) {
	a.toasts = append(a.toasts, toast{text: text, action: action, fn: fn})
	a.holdRunBar(actionToastTime)
	a.notifyToasts()
}

func (a *App) holdRunBar(d time.Duration) {
	if until := time.Now().Add(d); until.After(a.toastUntil) {
		a.toastUntil = until
		a.later(d+50*time.Millisecond, func() {})
	}
}

func (a *App) newPage(parent, folder string) {
	a.newPageFrom(parent, folder, a.defaultTemplate(parent, folder))
}

func (a *App) newPageFrom(parent, folder string, t *templates.Choice) {
	if parent != "" && !a.canEdit(parent) {
		return
	}
	if !a.flush() {
		return
	}
	p, err := a.st.CreatePage(store.NewPageOptions{ParentID: parent, FolderID: folder})
	if err != nil {
		a.toast(locales.AppErrorCreatePage(err.Error()))
		return
	}
	reread(&a.pages, a.st.Pages)
	if parent != "" {
		a.treeOpen("page", parent)
	}
	a.openPage(p.ID)
	if a.page == nil || a.page.id != p.ID {
		if err := a.core().DropNewPage(p.ID); err != nil {
			log.Printf("page %s: %v", p.ID, err)
		}
		reread(&a.pages, a.st.Pages)
		return
	}
	if parent != "" {
		a.linkSubpage(parent, p.ID, "")
	}
	a.startFrom(t)
}

func (a *App) linkSubpage(parent, id, after string) {
	if err := a.pageCore().LinkSubpage(parent, id, after); err != nil {
		a.toast(locales.AppErrorLinkSubpage(err.Error()))
	}
}

func (a *App) pageCore() core.Pages {
	return core.Pages{Core: a.core(), Open: a.openLive, Notify: a.toast}
}

func (a *App) openLive(id string) *live.Page {
	if a.page != nil && a.page.id == id {
		return a.page.live
	}
	return nil
}

func (a *App) focusTitle(selectAll bool) {
	if a.page != nil {
		a.page.focusTitle, a.page.selectTitle = 3, selectAll
		if a.revSig != nil {
			a.touch()
		}
	}
}

func (a *App) deletePage(id string) {
	title := locales.CommonUntitled()
	if p := a.pageByID(id); p != nil {
		title = p.DisplayTitle()
	}
	if a.page != nil && a.isUnder(a.page.id, id) && !a.flush() {
		return
	}
	ids, card, err := a.pageCore().DeletePage(id)
	if err != nil {
		a.toast(locales.AppErrorDelete(err.Error()))
		return
	}
	reread(&a.pages, a.st.Pages)
	if a.route.Kind == "page" {
		for _, d := range ids {
			if d == a.route.ID {
				a.discardPage()
				a.route = Route{Kind: "home"}
			}
		}
	}
	a.toastAction(locales.AppDeleted(title), locales.CommonUndo(), func() {
		if err := a.pageCore().RestorePages(ids, card); err != nil {
			a.toast(locales.AppErrorRestore(err.Error()))
			return
		}
		reread(&a.pages, a.st.Pages)
	})
}

func (a *App) setMenu() { mygo.App.SetMenu(mygo.NewMenu(a.menu(updater.MenuItem()))) }

func (a *App) menu(update *mygo.MenuItem) []*mygo.MenuItem {
	return []*mygo.MenuItem{
		{Label: "Leaflet", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			update,
			mygo.Separator(),
			{Label: locales.AppMenuSettings(), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.update(a.toggleSettings)
			}},
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: locales.AppMenuFile(), Submenu: []*mygo.MenuItem{
			{Label: locales.AppMenuNewPage(), Accelerator: "CmdOrCtrl+N", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.update(func() { a.newPage("", "") })
			}},
			{Label: locales.AppMenuNewFolder(), Accelerator: "CmdOrCtrl+Shift+N", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.update(func() { a.dialogs.openRenameFolder(nil) })
			}},
			{Type: mygo.MenuItemSeparator},
			{Label: locales.AppMenuSearch(), Accelerator: "CmdOrCtrl+P", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.update(func() { a.openSearch() })
			}},
			{Label: locales.AppMenuExport(), Submenu: []*mygo.MenuItem{
				{Label: locales.AppMenuExportMarkdown(), Click: func(*mygo.MenuItem, *mygo.Window) {
					a.update(func() {
						if a.page != nil {
							a.exportMarkdown(a.page.id)
						}
					})
				}},
				{Label: locales.AppMenuExportPDF(), Click: func(*mygo.MenuItem, *mygo.Window) {
					a.update(func() {
						if a.page != nil {
							a.exportPDF(a.page.id)
						}
					})
				}},
			}},
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu, Submenu: a.editMenu()},
		{Label: locales.AppMenuView(), Submenu: []*mygo.MenuItem{
			{Label: locales.AppMenuToggleSidebar(), Accelerator: "CmdOrCtrl+\\", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.update(func() { a.toggleSidebar() })
			}},
			{Label: locales.AppMenuToggleAgentPanel(), Accelerator: "CmdOrCtrl+J", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.update(func() { a.togglePanel(0) })
			}},
			{Label: locales.AppMenuComments(), Accelerator: "CmdOrCtrl+Shift+M", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.update(func() { a.togglePanel(1) })
			}},
			{Type: mygo.MenuItemSeparator},
			{Label: locales.CommonBack(), Accelerator: "CmdOrCtrl+[", Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.back) }},
			{Label: locales.AppMenuForward(), Accelerator: "CmdOrCtrl+]", Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.forward) }},
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	}
}

func (a *App) editMenu() []*mygo.MenuItem {
	mac := runtime.GOOS == "darwin"
	accel := "Shift+CmdOrCtrl+C"
	if mac {
		accel = "Shift+Alt+CmdOrCtrl+C"
	}
	items := []*mygo.MenuItem{
		{Role: mygo.RoleUndo},
		{Role: mygo.RoleRedo},
		mygo.Separator(),
		{Role: mygo.RoleCut},
		{Role: mygo.RoleCopy},
		{Label: locales.EditorCopyPlainText(), Accelerator: accel, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.update(func() {
				if a.page != nil && a.page.editor.Focused() {
					a.page.editor.CopyPlainText()
				}
			})
		}},
		{Role: mygo.RolePaste},
	}
	if !mac {
		return append(items, &mygo.MenuItem{Role: mygo.RoleDelete}, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleSelectAll})
	}
	return append(items,
		&mygo.MenuItem{Role: mygo.RolePasteAndMatchStyle},
		&mygo.MenuItem{Role: mygo.RoleDelete},
		&mygo.MenuItem{Role: mygo.RoleSelectAll},
		mygo.Separator(),
		&mygo.MenuItem{Label: locales.AppMenuSpeech(), Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleStartSpeaking},
			{Role: mygo.RoleStopSpeaking},
		}},
	)
}

func (a *App) toggleSidebar() {
	a.settings.SidebarOpen = !a.settings.SidebarOpen
	a.saveSettings()
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) togglePanel(tab int) {
	if !a.pageOpen() {
		if tab == 0 {
			a.panelOpen = !a.panelOpen
		}
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	if a.panelOpen && a.panelTab == tab {
		a.panelOpen = false
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	a.panelOpen, a.panelTab = true, tab
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) pageTitleOf(id string) string {
	if p := a.pageByID(id); p != nil {
		return p.DisplayTitle()
	}
	return ""
}

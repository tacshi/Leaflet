package app

import (
	"context"
	"hash/fnv"
	"log"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/maps"
	"leaflet/internal/rendered"
	"leaflet/internal/theme"
	"leaflet/locales"
)

// mapHeight is how tall a map block's map is, in a page or a chat.
const mapHeight = 300

// mapViews are the web views that show map blocks, by their keys: a
// block's (blockView), the map of a chat's answer ("chat:" and its hash),
// and the one filling the page (fullView). Each is made as its map comes
// near the window's view, let go once far, and loaded again when its map
// or the theme changes.
type mapViews struct {
	views map[string]*mygo.WebView
	// pages are the pages of the maps near the window's view, each made
	// once for as long as what it shows stays the same: a page is
	// megabytes, MapLibre's, which a frame would build again. loaded are
	// the ones the views show.
	pages, loaded map[string]*mapPage
	built         map[string]bool
	mounted       map[string]bool
	failed        map[string]string
	// chats are the ```map fences of chats currently shown, by their code,
	// read once each.
	chats    map[string]*chatMap
	chatRefs map[string]int
}

// mapPage is the page that shows a map, as it looks.
type mapPage struct {
	look mapLook
	html string
}

// mapLook is what a map's page shows: the map, in a language, dark or
// light, as a block or filling the page, on a ground, its route and pins
// in an accent.
type mapLook struct {
	m              doc.Map
	lang           string
	dark, full     bool
	ground, accent string
}

func (l mapLook) same(o mapLook) bool {
	return l.m.Equal(o.m) && l.lang == o.lang && l.dark == o.dark && l.full == o.full && l.ground == o.ground && l.accent == o.accent
}

// chatMap is a chat's ```map fence as read: the map it holds, if it is
// one, and the key of its view.
type chatMap struct {
	m   doc.Map
	ok  bool
	key string
}

// mapService takes what a map's page asks of the app: to leave the map
// that fills the page, on Escape.
type mapService struct{ a *App }

func (s *mapService) Exit(key string) {
	s.a.update(func() {
		if ps := s.a.page; ps != nil && ps.fullMap != "" && fullView(ps.fullMap) == key {
			s.a.leaveFullMap()
		}
	})
}

// mapBlock is a map block of the open page: its map, its title and its
// route in words, and while the pointer is on it, buttons to fill the page
// with it, open it in a maps app and edit it.
func (a *App) mapBlock(n *doc.Node) {
	a.ensureMounted()
	m := doc.MapOf(n)
	hovered := ui.NewSignal(false)
	box := ui.Column().Key("mapblock:" + n.ID).Style(style.Width(style.Fill)).
		OnHover(func(in bool) { hovered.Set(in) })
	box.Children(func() {
		a.mapCard(m, blockView(n.ID), false, func() {
			ui.Row().Style(
				style.Position(style.Absolute), style.Top(8), style.Left(8),
				style.Gap(2), style.Padding(2), style.Radius(8),
				style.Background(theme.C.Surface),
				style.Opacity(func() float32 {
					if hovered.Get() {
						return 1
					}
					return 0
				}),
			).IgnoreInput(func() bool { return !hovered.Get() }).Children(func() {
				barButton("full", "maximize-2", locales.RenderedFullScreen(), hovered).OnClick(func() {
					if a.page != nil {
						a.page.fullMap = n.ID
						a.touch()
					}
				})
				a.openMapButton(m, hovered)
				ui.Show(func() bool {
					a.track()
					return a.page != nil && !a.page.editor.ReadOnly
				}, func() {
					barButton("edit", "pencil", locales.EditorEditMap(), hovered).OnClick(func() {
						if a.page != nil {
							a.dialogs.openMap(n.ID, a.page.editor)
							a.touch()
						}
					})
				})
			})
		})
	})
}

// openMapButton opens m in Apple's Maps on a Mac, and on openstreetmap.org
// elsewhere.
func (a *App) openMapButton(m doc.Map, hovered *ui.Signal[bool]) {
	if len(m.Places) == 0 && m.Route == nil {
		return
	}
	link, label := maps.OSMURL, locales.MapOpenInOSM()
	if runtime.GOOS == "darwin" {
		link, label = maps.AppleMapsURL, locales.MapOpenInMaps()
	}
	// The link is made as the button is clicked: a map of a route alone
	// reads all of the route's paths for its ends.
	barButton("open", "external-link", label, hovered).OnClick(func() {
		if to := link(m); to != "" {
			openLink(to)
		}
	})
}

// mapCard draws a map: on its tiles in a web view keyed key, as wide as
// it is given, then its title and its route in words; tools, when given,
// float over the map's corner.
func (a *App) mapCard(m doc.Map, key string, full bool, tools func()) {
	card := ui.Column().Style(
		style.Width(style.Fill), style.Padding(5), style.Radius(10),
		style.BorderWidth(1), style.BorderColor(theme.C.Divider), style.Background(theme.C.Surface),
	).Role(ui.RoleGroup).Label(m.Title)
	card.Children(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(mapHeight), style.Radius(7), style.Overflow(style.Clip)).Children(func() {
			a.mapView(m, key, full)
			if tools != nil {
				tools()
			}
		})
		a.mapCaption(m)
	})
}

// mapCaption is a map's title, its route in a line and its legs in
// another, in the app's language, then whose data it shows, a link to
// the page that credits it.
func (a *App) mapCaption(m doc.Map) {
	ui.Column().Style(style.Width(style.Fill), style.Gap(3), style.Padding(9, 9, 6)).Children(func() {
		if m.Title != "" {
			ui.Text(m.Title).Style(style.FontSize(14.5), style.FontWeight(600), style.TextColor(theme.C.Text))
		}
		if r := m.Route; r != nil {
			ui.Text(func() string {
				return doc.RouteSummary(locales.In(i18n.Locale()), r)
			}).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(theme.C.TextSecondary))
			ui.Text(func() string {
				return doc.RouteSteps(locales.In(i18n.Locale()), r)
			}).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
		}
		by := func() string { return doc.MapCredit(locales.In(i18n.Locale()), m) }
		credit := ui.ButtonBase().Key("credit").Style(style.AlignSelf(style.Start), style.Cursor(style.CursorPointer)).
			Label(by).Tooltip(doc.MapCreditLink(m))
		credit.Children(func() {
			ui.Text(by).Style(style.FontSize(11), style.TextColor(theme.C.TextMuted))
		})
		credit.OnClick(func() {
			openLink(doc.MapCreditLink(m))
		})
	})
}

type mapZone uint8

const (
	mapMid mapZone = iota
	mapNear
	mapFar
)

type mapWatchKey struct {
	zone           mapZone
	lang           string
	dark           bool
	ground, accent string
}

type mapRender struct {
	v   *mygo.WebView
	err string
}

// mapView is the web view of the map keyed key, made while it is near the
// window's view.
func (a *App) mapView(m doc.Map, key string, full bool) {
	mv := &a.mapViews
	if mv.views == nil {
		mv.views, mv.pages, mv.loaded = map[string]*mygo.WebView{}, map[string]*mapPage{}, map[string]*mapPage{}
		mv.built, mv.mounted, mv.failed = map[string]bool{}, map[string]bool{}, map[string]string{}
	}
	// The same map twice in a view, as an answer repeated, takes a view
	// each: the second's key numbered.
	for base, n := key, 2; mv.mounted[key] || mv.built[key]; n++ {
		key = base + "#" + strconv.Itoa(n)
	}
	mv.mounted[key] = true
	mv.built[key] = true
	ui.OnCleanup(func() {
		a.letGoMap(key)
		delete(mv.pages, key)
		delete(mv.failed, key)
		delete(mv.built, key)
		delete(mv.mounted, key)
	})

	holder := ui.Box().Key("map:"+key).Style(style.Width(style.Fill), style.Height(style.Fill))
	initZone := mapMid
	if full {
		initZone = mapNear
	}
	zone := ui.NewSignal(initZone)
	if !full {
		ui.AfterFrame(func() {
			near, far := embedNear(holder.Bounds())
			switch {
			case near:
				zone.Set(mapNear)
			case far:
				zone.Set(mapFar)
			default:
				zone.Set(mapMid)
			}
		})
	}

	renderSig := ui.NewSignal(mapRender{})
	ui.Watch(func() mapWatchKey {
		pal := theme.Of()
		return mapWatchKey{
			zone:   zone.Get(),
			lang:   i18n.Locale(),
			dark:   pal.Dark,
			ground: hexOf(pal.Ground),
			accent: hexOf(pal.Accent),
		}
	}, func(k, _ mapWatchKey) {
		v := mv.views[key]
		if k.zone == mapFar {
			if v != nil {
				a.letGoMap(key)
				v = nil
			}
			delete(mv.pages, key)
			renderSig.Set(mapRender{})
			return
		}
		var page *mapPage
		if k.zone == mapNear || v != nil {
			page = a.mapPage(key, mapLook{
				m: m, lang: k.lang, dark: k.dark, full: full,
				ground: k.ground, accent: k.accent,
			})
		}
		if page == nil || page.html == "" {
			if v != nil {
				a.letGoMap(key)
			}
			renderSig.Set(mapRender{})
			return
		}
		if _, failed := mv.failed[key]; v == nil && !failed && k.zone == mapNear && a.win != nil {
			v = a.newMapView(key, full, theme.Peek())
		}
		if why, failed := mv.failed[key]; v == nil && failed {
			renderSig.Set(mapRender{err: why})
			return
		}
		if v != nil && mv.loaded[key] != page {
			v.Page().LoadHTML(page.html, rendered.MapOrigin)
			mv.loaded[key] = page
		}
		renderSig.Set(mapRender{v: v})
	})

	holder.Children(func() {
		ui.DynamicOn(renderSig.Get, func(r mapRender) {
			if r.err != "" {
				ui.Box().Style(
					style.Width(style.Fill), style.Height(style.Fill),
					style.Align(style.Center), style.Justify(style.Center),
					style.Background(theme.C.Ground),
				).Children(func() {
					ui.Text(locales.HostEmbedError(r.err)).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
				})
				return
			}
			if r.v == nil {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(theme.C.Ground))
				return
			}
			ui.WebView(r.v).Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(7))
		})
	})
}

// newMapView makes the web view of the map keyed key, or nil, keeping
// why, when it cannot be made.
func (a *App) newMapView(key string, full bool, pal *theme.Palette) *mygo.WebView {
	mv := &a.mapViews
	wv, err := a.win.NewWebView(mygo.WebViewOptions{BackgroundColor: hexOf(pal.Ground), ScrollToContainer: !full,
		Page: mygo.PageOptions{TrustedOrigins: []string{strings.TrimSuffix(rendered.MapOrigin, "/")}}})
	if err != nil {
		log.Printf("map %s: %v", key, err)
		mv.failed[key] = err.Error()
		return nil
	}
	p := wv.Page()
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if strings.HasPrefix(e.URL, rendered.MapOrigin) || strings.HasPrefix(e.URL, "about:") {
			return
		}
		e.PreventDefault()
		if e.UserInitiated && (strings.HasPrefix(e.URL, "https://") || strings.HasPrefix(e.URL, "http://")) {
			openLink(e.URL)
		}
	})
	p.SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
		if r.UserInitiated && (strings.HasPrefix(r.URL, "https://") || strings.HasPrefix(r.URL, "http://")) {
			openLink(r.URL)
		}
		return nil
	})
	mv.views[key] = wv
	return wv
}

// mapPage is the page of the map keyed key as look shows it: the one made
// before while look is the same, so that a map is read and its page built
// as it or the app's look changes, not each frame.
func (a *App) mapPage(key string, look mapLook) *mapPage {
	mv := &a.mapViews
	if p := mv.pages[key]; p != nil && p.look.same(look) {
		return p
	}
	p := &mapPage{look: look, html: rendered.MapPage(locales.In(look.lang), look.m, key, look.dark, look.full, look.ground, look.accent)}
	mv.pages[key] = p
	return p
}

func pageSum(page string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(page))
	return h.Sum64()
}

func (a *App) letGoMap(key string) {
	mv := &a.mapViews
	if v := mv.views[key]; v != nil {
		v.Destroy()
	}
	delete(mv.views, key)
	delete(mv.loaded, key)
}

// fullMap fills the page with a map block's map, which zooms and pans
// freely there, until its button or Escape leaves it.
func (a *App) fullMap(n *doc.Node) {
	a.ensureMounted()
	m := doc.MapOf(n)
	key := fullView(n.ID)
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, pagePadX, 16)).Children(func() {
		ui.Row().Style(style.Height(40), style.Gap(2), style.Align(style.Center)).Children(func() {
			title := m.Title
			if title == "" {
				title = locales.HostSlashMap()
			}
			ui.Text(title).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted), style.Grow(1), style.SingleLine(true))
			a.openMapButton(m, nil)
			barButton("exit-full", "minimize-2", locales.RenderedExitFullScreen(), nil).OnClick(func() {
				a.leaveFullMap()
			})
		})
		ui.Box().Style(style.Grow(1), style.Width(style.Fill), style.Radius(8), style.Overflow(style.Clip)).Children(func() {
			a.mapView(m, key, true)
		})
		a.mapCaption(m)
	})
	ui.Shortcut(0, ui.KeyEscape, a.leaveFullMap)
}

func (a *App) leaveFullMap() {
	ps := a.page
	if ps == nil || ps.fullMap == "" {
		return
	}
	key := fullView(ps.fullMap)
	ps.fullMap = ""
	a.letGoMap(key)
	if a.revSig != nil {
		a.touch()
	}
}

type chatMapState struct {
	open bool
	code string
}

// chatMap draws a ```map fence of an agent's answer or a comment as the
// map it holds, once its fence closes; one that holds none shows as the
// code it is.
func (a *App) chatMap(b *markdown.CodeBlockView) {
	a.ensureMounted()
	ui.DynamicOn(func() chatMapState {
		if b.Open() {
			return chatMapState{open: true}
		}
		return chatMapState{code: b.Code()}
	}, func(st chatMapState) {
		if st.open {
			shimmer(locales.HostSlashMap(), 13)
			return
		}
		ch := a.chatMapOf(st.code)
		a.retainChatMap(st.code)
		ui.OnCleanup(func() { a.releaseChatMap(st.code) })
		if !ch.ok {
			markdown.DefaultCodeBlock(b)
			return
		}
		a.mapCard(ch.m, ch.key, false, func() {
			ui.Row().Style(
				style.Position(style.Absolute), style.Top(8), style.Left(8),
				style.Gap(2), style.Padding(2), style.Radius(8),
				style.Background(theme.C.Surface),
			).Children(func() {
				a.openMapButton(ch.m, nil)
			})
		})
	})
}

// chatMapOf is the map a chat's ```map fence of code holds, read once while
// shown: its JSON may hold a route of thousands of points, which reading it
// checks.
func (a *App) chatMapOf(code string) *chatMap {
	mv := &a.mapViews
	if mv.chats == nil {
		mv.chats, mv.chatRefs = map[string]*chatMap{}, map[string]int{}
	}
	if ch := mv.chats[code]; ch != nil {
		return ch
	}
	ch := &chatMap{key: "chat:" + strconv.FormatUint(pageSum(code), 36)}
	if n, ok := doc.MapNodeFromJSON(code); ok {
		ch.m, ch.ok = doc.MapOf(n), true
	}
	mv.chats[code] = ch
	return ch
}

func (a *App) retainChatMap(code string) {
	mv := &a.mapViews
	if mv.chatRefs == nil {
		mv.chatRefs = map[string]int{}
	}
	mv.chatRefs[code]++
}

func (a *App) releaseChatMap(code string) {
	mv := &a.mapViews
	if mv.chatRefs[code] <= 1 {
		delete(mv.chatRefs, code)
		delete(mv.chats, code)
		return
	}
	mv.chatRefs[code]--
}

func (d *dialogs) openMap(id string, ed *editor.Editor) {
	d.stopMap()
	d.mapOpen, d.mapID, d.mapEditor, d.mapError = true, id, ed, ""
	d.mapTitle, d.mapPlaces, d.mapMode, d.mapWas = "", "", 0, doc.Map{}
	if id == "" {
		d.touch()
		return
	}
	n := ed.Content.Find(id)
	if n == nil {
		d.mapOpen = false
		d.touch()
		return
	}
	m := doc.MapOf(n)
	d.mapWas, d.mapTitle, d.mapPlaces = m, m.Title, maps.PlacesText(m.Places)
	for i, mode := range mapModes {
		if mode == maps.RouteMode(m) {
			d.mapMode = i
		}
	}
	d.touch()
}

// mapModes are the map dialog's ways a route goes, "" for none.
var mapModes = []string{"", doc.RouteWalk, doc.RouteCycle, doc.RouteDrive, doc.RouteTransit}

func (a *App) mapDialog() {
	a.ensureMounted()
	d := &a.dialogs
	ui.Watch(func() bool {
		a.track()
		return d.mapOpen
	}, func(open, _ bool) {
		if !open && (d.mapCancel != nil || d.mapBusy) {
			d.stopMap()
		}
	})
	dialogOnClose(&d.mapOpen, func() float32 { return 560 }, d.stopMap, func() {
		dialogHeader(locales.DialogMapTitle(), locales.DialogMapSubtitle(), &d.mapOpen)
		placesSig := bindPtr(a, &d.mapPlaces)
		modeSig := bindPtr(a, &d.mapMode)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(12)).Children(func() {
			field("title", &d.mapTitle, locales.DialogFieldTitle())
			ui.TextArea(placesSig).Placeholder(locales.DialogMapPlaces()).Key("places").Style(style.Height(130), style.FontSize(13))
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text(locales.DialogMapRoute()).Style(style.FontSize(13), style.TextColor(theme.C.TextSecondary))
				ui.Segmented(modeSig, locales.DialogMapNoRoute(), locales.MapModeWalk(), locales.MapModeCycle(),
					locales.MapModeDrive(), locales.MapModeTransit()).Key("mode")
			})
			ui.Text(locales.DialogMapPrivacy()).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
			ui.Show(func() bool {
				a.track()
				return d.mapBusy
			}, func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(13), style.Height(13))
					ui.Text(locales.DialogMapFinding()).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
				})
			}, func() {
				ui.Show(func() bool {
					a.track()
					return d.mapError != ""
				}, func() {
					ui.Text(func() string {
						a.track()
						return d.mapError
					}).Style(style.FontSize(12.5), style.TextColor(theme.C.DangerText))
				})
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.mapOpen = false
					d.stopMap()
					a.touch()
				})
				primary("save", "", locales.DialogMapSave()).Disabled(func() bool {
					a.track()
					return d.mapBusy
				}).OnClick(func() {
					if !d.mapBusy {
						a.saveMap()
					}
				})
			})
		})
	})
}

// saveMap finds the map dialog's places and route, off the main thread,
// then puts the map in the page: in place of the map it edits, or where
// the caret is. A search the dialog let go of, closing or opening again,
// is stopped, and what it finds goes nowhere.
func (a *App) saveMap() {
	d := &a.dialogs
	d.stopMap()
	mode := ""
	if d.mapMode >= 0 && d.mapMode < len(mapModes) {
		mode = mapModes[d.mapMode]
	}
	title, places, was, id, ed := d.mapTitle, d.mapPlaces, d.mapWas, d.mapID, d.mapEditor
	ctx, cancel := context.WithCancel(context.Background())
	run := d.mapRun
	d.mapBusy, d.mapError, d.mapCancel = true, "", cancel
	if a.revSig != nil {
		a.touch()
	}
	var made doc.Map
	var err error
	a.offMain(func() { made, err = maps.Build(ctx, title, places, mode, was) }, func() {
		if run != d.mapRun {
			return
		}
		cancel()
		d.mapBusy, d.mapCancel = false, nil
		defer func() {
			if a.revSig != nil {
				a.touch()
			}
		}()
		switch {
		case !d.mapOpen:
			return
		case err != nil:
			d.mapError = mapError(err)
			return
		case !a.canSaveIn(ed):
			return
		}
		data := made.Data()
		if id == "" {
			data["author"] = a.session.DisplayName
			ed.InsertBlocks(&doc.Node{ID: doc.NewBlockID(), Type: "map", Data: data})
		} else {
			ed.Edit(func(content *doc.Content) {
				if n := content.Find(id); n != nil {
					if author, ok := n.Data["author"]; ok {
						data["author"] = author
					}
					n.Data = data
				}
			})
		}
		d.mapOpen = false
	})
}

// stopMap lets go of the map dialog's search, if one goes on.
func (d *dialogs) stopMap() {
	d.mapRun++
	if d.mapCancel != nil {
		d.mapCancel()
	}
	d.mapBusy, d.mapCancel = false, nil
}

// mapError is why a map could not be made, for a person to read.
func mapError(err error) string { return maps.Message(locales.In(i18n.Locale()), err) }

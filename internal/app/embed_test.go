package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/rendered"
	"leaflet/internal/store"
	"leaflet/locales"
)

func TestEmbedPageQuotesID(t *testing.T) {
	page := rendered.EmbedPage("x</script><script>window.mygo.call(1)//\u2028", "<p>hi</p>", "#ffffff", false, true)
	if n := strings.Count(page, "<script>"); n != 1 {
		t.Errorf("%d scripts in the wrapper: %s", n, page)
	}
	if !strings.Contains(page, `var id = "x\u003c/script\u003e\u003cscript\u003ewindow.mygo.call(1)//\u2028";`) {
		t.Errorf("id not escaped: %s", page)
	}
	if !strings.Contains(page, `; frame-src about:">`) {
		t.Errorf("the wrapper lets frames load data URLs: %s", page)
	}
}

func TestEmbedFrameLeadsWithPolicy(t *testing.T) {
	csp := `<meta http-equiv="Content-Security-Policy" content="` + rendered.EmbedCSP + `">`
	got := rendered.EmbedFrame(`<!-- <head> --><script>new RTCPeerConnection()</script>`, "dark", true)
	if !strings.HasPrefix(got, csp+rendered.EmbedNoRTC) {
		t.Errorf("frame starts %q", got[:min(len(got), 120)])
	}
	if !strings.Contains(got, `dataset.theme = "dark"`) || !strings.Contains(got, "leafletWheel") || !strings.Contains(got, "leafletSize") {
		t.Error("frame lacks its theme, wheel or fit script")
	}
	if !strings.HasSuffix(got, `<!-- <head> --><script>new RTCPeerConnection()</script>`) {
		t.Errorf("embed's HTML not last: %q", got)
	}
	got = rendered.EmbedFrame("\n<!DOCTYPE html><html><head><title>t</title></head><body>b</body></html>", "light", true)
	if !strings.HasPrefix(got, "<!DOCTYPE html>"+csp+rendered.EmbedNoRTC) || !strings.HasSuffix(got, "<html><head><title>t</title></head><body>b</body></html>") {
		t.Errorf("frame with doctype: %q", got)
	}
	if !strings.Contains(rendered.EmbedCSP, "webrtc 'block'") {
		t.Error("policy does not block WebRTC")
	}
}

func TestEmbedPageWithoutWheel(t *testing.T) {
	page := rendered.EmbedPage("m", "<p>x</p>", "#000000", true, false)
	if strings.Contains(page, `addEventListener("wheel"`) || strings.Contains(page, "deltaMode") {
		t.Errorf("a wheel script in %s", page)
	}
	frame := rendered.EmbedFrame("<p>x</p>", "dark", false)
	csp := `<meta http-equiv="Content-Security-Policy" content="` + rendered.EmbedCSP + `">`
	if !strings.HasPrefix(frame, csp+rendered.EmbedNoRTC) || !strings.Contains(frame, `dataset.theme = "dark"`) ||
		!strings.Contains(frame, "leafletSize") || strings.Contains(frame, "leafletWheel") {
		t.Errorf("frame %q", frame)
	}
	if !strings.Contains(page, `"Embeds.Size"`) {
		t.Errorf("the wrapper passes no size: %s", page)
	}
}

func TestDropEmbedsForgetsDeletedBlocks(t *testing.T) {
	ed := editor.New(doc.Empty(), nil)
	ed.Edit(func(c *doc.Content) {
		c.Children = []*doc.Node{{ID: "kept", Type: "embed", Data: map[string]any{"html": "<p>a</p>"}}}
	})
	kept, gone := blockView("kept"), blockView("gone")
	a := &App{page: &pageState{editor: ed}, embeds: map[string]*mygo.WebView{},
		embedIn:     map[string]embedInput{kept: {src: "a"}, gone: {src: "b"}, fullView("gone"): {src: "c"}},
		embedSizes:  map[string]embedSize{kept: {h: 1}, gone: {h: 2}},
		embedZoomed: map[string]bool{fullView("kept"): true, fullView("gone"): true},
		embedToPage: map[string]bool{kept: true, gone: true},
		embedFailed: map[string]string{kept: "no view", gone: "no view"}}
	a.dropEmbeds()
	if len(a.embedIn) != 1 || a.embedIn[kept].src != "a" || len(a.embedSizes) != 1 || a.embedSizes[kept].h != 1 ||
		len(a.embedZoomed) != 1 || !a.embedZoomed[fullView("kept")] || len(a.embedToPage) != 1 || !a.embedToPage[kept] ||
		len(a.embedFailed) != 1 || a.embedFailed[kept] == "" {
		t.Errorf("after dropping: %v %v %v %v %v", a.embedIn, a.embedSizes, a.embedZoomed, a.embedToPage, a.embedFailed)
	}
	a.page = nil
	a.dropEmbeds()
	if len(a.embedIn)+len(a.embedSizes)+len(a.embedZoomed)+len(a.embedToPage)+len(a.embedFailed) != 0 {
		t.Errorf("with no page: %v %v %v %v", a.embedIn, a.embedSizes, a.embedZoomed, a.embedFailed)
	}
}

func TestEmbedViewKeysNameOneBlockEach(t *testing.T) {
	if blockView("full:x") == fullView("x") {
		t.Fatal("a block's view and another's full screen view have one key")
	}
	for key, want := range map[string]struct {
		id   string
		full bool
	}{blockView("full:x"): {"full:x", false}, fullView("x"): {"x", true}, blockView("block:y"): {"block:y", false}} {
		if id, full := viewBlock(key); id != want.id || full != want.full {
			t.Errorf("viewBlock(%q) = %q, %v; want %q, %v", key, id, full, want.id, want.full)
		}
	}
	ed := editor.New(doc.Empty(), nil)
	ed.Edit(func(c *doc.Content) {
		c.Children = []*doc.Node{
			{ID: "full:x", Type: "embed", Data: map[string]any{"html": "<p>a</p>"}},
			{ID: "x", Type: "diagram", Data: map[string]any{"source": "graph TD; a-->b"}},
			{ID: "full:y", Type: "embed", Data: map[string]any{"html": "<p>b</p>"}},
		}
	})
	a := &App{page: &pageState{editor: ed, fullDiagram: "x"},
		embeds:     map[string]*mygo.WebView{blockView("full:x"): {}, fullView("x"): {}, blockView("full:y"): {}},
		embedBuilt: map[string]bool{blockView("full:x"): true, blockView("full:y"): true},
		embedSizes: map[string]embedSize{blockView("full:x"): {h: 1}, blockView("full:y"): {h: 2}}}
	a.dropEmbeds()
	if len(a.embeds) != 3 || a.embedSizes[blockView("full:x")].h != 1 || a.embedSizes[blockView("full:y")].h != 2 {
		t.Errorf("after dropping: views %v, sizes %v", a.embeds, a.embedSizes)
	}
}

func TestEmbedViewNotMadeSaysWhy(t *testing.T) {
	a := &App{embeds: map[string]*mygo.WebView{}, embedFailed: map[string]string{"e1": "no WebView2"}}
	tt := newTester(t, func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			a.sandbox("e1", embedInput{src: "<p>hi</p>", kind: "embed"}, func() string { return "<p>hi</p>" }, 400, nil, 200)
		})
	}, 500, 300)
	tt.Frame()
	if !tt.HasText(locales.HostEmbedError("no WebView2")) {
		t.Errorf("shows %q", tt.Texts())
	}
}

func TestEmbedDialogSaysWhatIsWrong(t *testing.T) {
	a := templatesApp(t)
	p, err := a.st.CreatePage(store.NewPageOptions{Title: "Demo"})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadAll()
	a.openPage(p.ID)
	blocks := len(a.page.editor.Content.Children)
	a.dialogs.openEmbed()
	a.dialogs.embedHTML = "  "
	tt := newTester(t, a.embedDialog, 800, 600)
	tt.Frame()
	_ = tt.Click(locales.DialogInsert())
	tt.Frame()
	if !a.dialogs.embedOpen || len(a.page.editor.Content.Children) != blocks {
		t.Fatal("an embed with no HTML was inserted")
	}
	a.dialogs.embedHTML = strings.Repeat("<p>long</p>", 20_000)
	a.touch()
	tt.Frame()
	if err := tt.Click(locales.DialogInsert()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	want := strings.TrimSuffix(locales.DialogEmbedFailed(""), " ")
	if !a.dialogs.embedOpen || !strings.HasPrefix(a.dialogs.embedError, want) || !tt.HasText(a.dialogs.embedError) || len(a.toasts) != 0 {
		t.Errorf("open %v, error %q, toasts %+v", a.dialogs.embedOpen, a.dialogs.embedError, a.toasts)
	}
	a.dialogs.openEmbed()
	if a.dialogs.embedError != "" {
		t.Errorf("the dialog opens again with %q", a.dialogs.embedError)
	}
}

func TestEmbedScrollsOnlyUnderThePointer(t *testing.T) {
	ps := &pageState{}
	a := &App{page: ps, embeds: map[string]*mygo.WebView{"e1": {}, "e2": {}}}
	tt := newTester(t, func() {
		a.mountUI()
		a.scrollByEmbeds(ps)
		ui.ScrollView().TrackScroll(ps.scrollState()).Style(style.Width(200), style.Height(200)).Children(func() {
			ui.Box().Style(style.Width(200), style.Height(10_200))
		})
	}, 200, 200)
	tt.Frame()
	s := &embedScroll{a: a}
	s.Scroll("e1", 300)
	a.touch()
	tt.Frame()
	if y := ps.scrollState().Y(); y != 0 {
		t.Errorf("an embed not under the pointer scrolled the page to %v", y)
	}
	a.embedOver = "e1"
	s.Scroll("e2", 300)
	for range 100 {
		s.Scroll("e1", 1e6)
	}
	a.touch()
	tt.Frame()
	if y := ps.scrollState().Y(); y != maxEmbedWheel {
		t.Errorf("a frame scrolled the page to %v, want %v", y, float32(maxEmbedWheel))
	}
	a.touch()
	tt.Frame()
	if y := ps.scrollState().Y(); y != maxEmbedWheel {
		t.Errorf("the wheel passed on scrolled the page again, to %v", y)
	}
	s.Scroll("e1", -50)
	a.touch()
	tt.Frame()
	if y := ps.scrollState().Y(); y != maxEmbedWheel-50 {
		t.Errorf("the page at %v, want %v", y, float32(maxEmbedWheel-50))
	}
}

func TestEmbedViewsNearTheWindow(t *testing.T) {
	for _, tc := range []struct {
		r         ui.Rect
		near, far bool
	}{
		{ui.Rect{Y: 100, W: 500, H: 200}, true, false},
		{ui.Rect{Y: -500, W: 500, H: 200}, true, false},
		{ui.Rect{Y: 700, W: 500, H: 200}, true, false},
		{ui.Rect{Y: 900, W: 500, H: 200}, false, false},
		{ui.Rect{Y: -1000, W: 500, H: 200}, false, false},
		{ui.Rect{Y: 1700, W: 500, H: 200}, false, true},
		{ui.Rect{Y: -1500, W: 500, H: 200}, false, true},
		{ui.Rect{}, false, false},
	} {
		var near, far bool
		newTester(t, func() {
			ui.AfterFrame(func() { near, far = embedNear(tc.r) })
		}, 500, 400).Frame()
		if near != tc.near || far != tc.far {
			t.Errorf("%v: near %v, far %v; want %v, %v", tc.r, near, far, tc.near, tc.far)
		}
	}
}

func TestEmbedViewsTakeWebRTCFromEveryFrame(t *testing.T) {
	o := embedViewOptions(style.RGBA(1, 2, 3, 1), true)
	if o.Page.PreloadScript != rendered.NoRTC || !o.Page.PreloadAllFrames || !o.ScrollToContainer || o.BackgroundColor != "#010203" {
		t.Errorf("options %+v", o)
	}
}

// An embed made without a title, as by an agent or by the dialog in
// another language, shows its title in the app's language, in the page and
// in the corner window.
func TestDefaultEmbedTitleShowsInTheAppsLanguage(t *testing.T) {
	embed := func(title string) *doc.Node {
		return &doc.Node{ID: "e", Type: "embed", Data: map[string]any{"title": title, "html": "<p>hi</p>"}}
	}
	for _, title := range []string{doc.DefaultEmbedTitle, locales.In("zh-Hans").DialogEmbedTitle(), locales.In("ja").DialogEmbedTitle()} {
		if got := embedTitle(embed(title)); got != locales.DialogEmbedTitle() {
			t.Errorf("%q shows as %q", title, got)
		}
	}
	if got := embedTitle(embed("Fares")); got != "Fares" {
		t.Errorf("a title of its own shows as %q", got)
	}
	n := embed(locales.In("ja").DialogEmbedTitle())
	tt := newTester(t, func() { watchHost{&App{}}.Embed(n, 300) }, 400, 200)
	tt.Frame()
	if !tt.HasText(locales.DialogEmbedTitle()) || tt.HasText(n.Str("title")) {
		t.Errorf("the corner window shows %v", tt.Texts())
	}
}

// An embed's frame fits its content, shorter than its stored height too,
// so no space is left under what it holds, between 120 and 1200 tall.
func TestEmbedFrameFitsItsContent(t *testing.T) {
	for content, want := range map[float32]float32{700: 700, 40: 120, 5000: 1200} {
		if got := embedFrame(content); got != want {
			t.Errorf("content %v: frame %v, want %v", content, got, want)
		}
	}
	if strings.Contains(embedScript, "dataset.height") {
		t.Error("a public page's embed keeps its stored height as the least it shows")
	}
}

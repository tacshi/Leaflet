package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/store"
	"leaflet/internal/theme"
)

func TestSearchList(t *testing.T) {
	a := templatesApp(t)
	var ids []string
	for _, title := range []string{"Plan A", "Plan B", "Plan C"} {
		p, err := a.st.CreatePage(store.NewPageOptions{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	a.reloadAll()
	a.openSearch()
	tt := newTester(t, func() { a.searchDialog() }, 900, 700)
	tt.Frame()
	tt.Type("plan")
	tt.Frame()
	if len(a.dialogs.hits) != 3 || a.dialogs.hitIndex != 0 {
		t.Fatalf("hits %+v, chosen %d", a.dialogs.hits, a.dialogs.hitIndex)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.dialogs.searchOpen || a.route.ID != a.dialogs.hits[1].PageID {
		t.Fatalf("Enter opened %v, search open %v", a.route, a.dialogs.searchOpen)
	}
	a.openSearch()
	tt.Frame()
	tt.Type("plan")
	tt.Frame()
	if err := tt.Click("Plan C"); err != nil {
		t.Fatal(err)
	}
	if a.route.ID != ids[2] {
		t.Errorf("a click opened %v", a.route)
	}
}

// The chosen hit stays in the accent while the search field, not the
// list, has the keys that move it.
func TestSearchHitStaysInTheAccent(t *testing.T) {
	a := templatesApp(t)
	for _, title := range []string{"Plan A", "Plan B"} {
		if _, err := a.st.CreatePage(store.NewPageOptions{Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	a.reloadAll()
	a.openSearch()
	var accent style.Color
	tt := newTester(t, func() {
		theme.Apply()
		accent = theme.Peek().Accent
		a.searchDialog()
	}, 900, 700)
	tt.Frame()
	tt.Type("plan")
	tt.Frame()
	if len(a.dialogs.hits) != 2 {
		t.Fatalf("hits %+v", a.dialogs.hits)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	chosen := a.dialogs.hits[a.dialogs.hitIndex].Title
	if chosen != "Plan B" {
		t.Fatalf("Down chose %q", chosen)
	}
	if n := accentAcross(t, tt, 900, chosen, accent); n < 100 {
		t.Errorf("the chosen hit has %d pixels of the accent", n)
	}
}

func TestSearchByTag(t *testing.T) {
	a := templatesApp(t)
	plan, _ := a.st.CreatePage(store.NewPageOptions{Title: "Plan", Tags: []string{"work"}})
	_, _ = a.st.CreatePage(store.NewPageOptions{Title: "Plan at home"})
	a.reloadAll()
	a.openSearch()
	tt := newTester(t, func() { a.searchDialog() }, 900, 700)
	tt.Frame()
	tt.Type("#work plan")
	tt.Frame()
	if len(a.dialogs.hits) != 1 || a.dialogs.hits[0].PageID != plan.ID {
		t.Fatalf("hits %+v", a.dialogs.hits)
	}
	if !tt.HasText("work") {
		t.Errorf("the hit shows no tag: %v", tt.Texts())
	}
}

func TestSelectBox(t *testing.T) {
	value := "en"
	names := map[string]string{"en": "English", "fr": "French"}
	tt := newTester(t, func() {
		selectBox("lang", &value, []string{"en", "fr"}, func(s string) string { return names[s] }, 200)
	}, 400, 300)
	tt.Frame()
	if err := tt.Click("English"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("French"); err != nil {
		t.Fatalf("%v in %v", err, tt.Texts())
	}
	tt.Frame()
	if value != "fr" {
		t.Errorf("value %q", value)
	}
}

func TestSelectBoxKeepsOneOfTwoAlike(t *testing.T) {
	value := "p1"
	tt := newTester(t, func() {
		selectBox("provider", &value, []string{"p1", "p2"}, func(string) string { return "OpenRouter" }, 200)
	}, 400, 300)
	tt.Frame()
	tt.Frame()
	if value != "p1" {
		t.Errorf("value %q", value)
	}
}

func TestMatchSpansFoldCase(t *testing.T) {
	color := style.RGB(200, 0, 0)
	for _, tc := range []struct{ text, query, want string }{
		{"Café au lait", "CAFÉ", "Café"},
		{"ΣΟΦΙΑ notes", "σοφια", "ΣΟΦΙΑ"},
		{"Привет мир", "МИР", "мир"},
		{"日本語のメモ", "メモ", "メモ"},
		{"İstanbul trip", "trip", ""},
		{"Plan", "  ", ""},
		{"Plan", "budget", ""},
	} {
		spans := matchSpans(tc.text, tc.query, color)
		whole, marked := "", ""
		for _, s := range spans {
			whole += s.Text
			res := style.Resolve(s.Style)
			if res.FontWeight() == 600 && res.TextColor() == color {
				marked += s.Text
			}
		}
		if whole != tc.text || marked != tc.want {
			t.Errorf("%q in %q: shows %q, marks %q, want %q", tc.query, tc.text, whole, marked, tc.want)
		}
	}
}

func TestEnterWaitsForTheSearch(t *testing.T) {
	a := templatesApp(t)
	wanted, _ := a.st.CreatePage(store.NewPageOptions{Title: "Quarterly plan"})
	time.Sleep(5 * time.Millisecond)
	recent, _ := a.st.CreatePage(store.NewPageOptions{Title: "Recent"})
	a.reloadAll()
	a.openSearch()
	if len(a.dialogs.hits) == 0 || a.dialogs.hits[0].PageID != recent.ID {
		t.Fatalf("recent pages %+v", a.dialogs.hits)
	}
	posted := make(chan func(), 1)
	a.post = func(fn func()) { posted <- fn }
	tt := newTester(t, func() { a.searchDialog() }, 900, 700)
	tt.Frame()
	tt.Type("quarterly")
	tt.Key(0, ui.KeyEnter)
	if a.route.Kind == "page" || !a.dialogs.searchOpen {
		t.Fatalf("Enter opened %+v before the results were in", a.route)
	}
	(<-posted)()
	if a.dialogs.searchOpen || a.route.ID != wanted.ID {
		t.Errorf("opened %+v, search open %v", a.route, a.dialogs.searchOpen)
	}
}

func TestLinkLookupOfAClosedDialog(t *testing.T) {
	a := templatesApp(t)
	release := make(chan struct{})
	follow := followVideoLink
	followVideoLink = func(string) string { <-release; return "https://www.bilibili.com/video/BV1GJ411x7h7" }
	defer func() { followVideoLink = follow }()
	posted := make(chan func(), 1)
	a.post = func(fn func()) { posted <- fn }
	d := &a.dialogs
	d.openLinkDialog("video")
	d.linkURL = "https://b23.tv/abc123"
	a.submitLink()
	if !d.linkFollowing {
		t.Fatal("the short link is not looked up")
	}
	d.linkOpen = false
	d.openLinkDialog("video")
	if d.linkFollowing {
		t.Error("a new dialog waits for the lookup of the one closed")
	}
	d.linkURL = "https://b23.tv/abc123"
	close(release)
	(<-posted)()
	if !d.linkOpen || d.linkFollowing {
		t.Errorf("the lookup of the dialog closed acted on the new one: open %v, following %v", d.linkOpen, d.linkFollowing)
	}
}

package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"leaflet/internal/doc"
	"leaflet/internal/store"
	"leaflet/locales"
)

func TestWelcomePage(t *testing.T) {
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if _, err := st.LoadSession(nil); err != nil {
		t.Fatal(err)
	}
	co := &Core{Store: st}
	if err := co.createWelcome(); err != nil {
		t.Fatal(err)
	}
	pages, _ := st.Pages()
	if len(pages) != 2 {
		t.Fatalf("%d pages", len(pages))
	}
	welcome, _ := st.Value("welcome.page")
	c := st.Content(welcome)
	kinds := map[string]int{}
	var sub string
	var image *doc.Node
	for _, n := range c.All() {
		kinds[n.Type]++
		switch n.Type {
		case "subpage":
			sub = n.Str("page_id")
		case "image":
			image = n
		}
	}
	for typ, want := range map[string]int{"embed": 1, "chart": 1, "table": 2, "image": 1, "subpage": 1, "code": 1, "video": 1,
		"callout": 1, "toggle_list": 1, "math_equation": 1, "diagram": 1, "card": 1, "map": 1} {
		if kinds[typ] != want {
			t.Errorf("%d %s blocks, want %d", kinds[typ], typ, want)
		}
	}
	if got := strings.Join(headings(c), ", "); got != "Try it, Writing, Blocks, Media, charts and embeds, Cards and maps, To-dos and recordings, Agents, Organizing pages, Sharing, comments and sync, Shortcuts" {
		t.Errorf("sections %s", got)
	}
	kept, err := st.File(image.Str("file_id"))
	if err != nil || image.Str("url") != store.FileURL(kept.ID, kept.Name) {
		t.Errorf("image url %q of file %+v: %v", image.Str("url"), kept, err)
	}
	if data, err := os.ReadFile(kept.LocalPath); err != nil || len(data) != len(welcomeImage) { // #nosec G304
		t.Errorf("image file %s: %v", kept.LocalPath, err)
	}
	if p, err := st.Page(sub); err != nil || p.ParentID != welcome {
		t.Errorf("subpage %q: parent %q, %v", sub, p.ParentID, err)
	}
	if got := linkedPage(c); got != sub {
		t.Errorf("the guide links to %q, want the subpage %q", got, sub)
	}
	threads, _ := st.Threads(welcome)
	if len(threads) != 1 || threads[0].Root.AuthorKind != "agent" || threads[0].Root.AuthorName != "Leaflet" {
		t.Fatalf("threads %+v", threads)
	}
	if b := c.Find(threads[0].Root.BlockID); b == nil || !strings.HasPrefix(b.Delta().Plain(), "Select text and choose Comment") {
		t.Errorf("the comment is on %v", b)
	}
	if p, _ := st.Page(welcome); !slices.Equal(p.Tags, []string{"guide"}) {
		t.Errorf("the guide's tags %q", p.Tags)
	}
	if p, _ := st.Page(sub); !slices.Equal(p.Tags, []string{"meetings"}) {
		t.Errorf("the subpage's tags %q", p.Tags)
	}
	plain := c.PlainText()
	for _, says := range []string{
		"#meetings in search keeps to the pages tagged meetings", "a color or a highlight", "go inside folders",
		"Markdown or PDF", "leaflet command line", "temporary public link", "Transcribe writes what is said",
	} {
		if !strings.Contains(plain, says) {
			t.Errorf("the guide does not say %q", says)
		}
	}
	var formula, colored, highlit, notes bool
	var inline int
	var section, mathIn string
	var tables []*doc.Node
	for _, n := range c.All() {
		for _, r := range n.Delta() {
			formula = formula || r.Attrs.Math && r.Text == "E = mc^2"
			if r.Attrs.Math {
				inline++
			}
			colored = colored || r.Attrs.Color != ""
			highlit = highlit || r.Attrs.Background != ""
		}
		notes = notes || n.Type == "video" && strings.HasPrefix(n.Str("notes"), "0:00 ")
		switch n.Type {
		case "heading":
			section = n.Delta().Plain()
		case "math_equation":
			mathIn = section
		case "table":
			tables = append(tables, n)
		case "card":
			if card := doc.CardOf(n); card.Layout != doc.CardFigures || len(card.Facts) != 3 || len(card.Sources) != 1 {
				t.Errorf("the card %+v", card)
			}
		case "map":
			m := doc.MapOf(n)
			if paths := m.Paths(); m.Route == nil || len(m.Places) != 2 || len(paths) != 1 || len(paths[0]) < 20 {
				t.Errorf("the map %+v", m)
			}
		}
	}
	if !formula || !colored || !highlit || !notes {
		t.Errorf("the guide shows a formula %v, a color %v, a highlight %v, a video's notes %v", formula, colored, highlit, notes)
	}
	if inline != 1 || mathIn != "Writing" {
		t.Errorf("%d formulas in lines, want 1; the Math block is under %q, want Writing", inline, mathIn)
	}
	if len(tables) != 2 || doc.TableStyle(tables[0]) != doc.TableLines || !slices.Equal(doc.TableAligns(tables[0], 4), []string{"", "", "", "right"}) || doc.TableStyle(tables[1]) != "" {
		t.Errorf("the guide's tables do not show both looks and a column aligned right")
	}
	templates, _ := st.Templates()
	if len(templates) != 1 || templates[0].Title != "Weekly team sync" || !slices.Equal(templates[0].Tags, []string{"meetings"}) {
		t.Fatalf("templates %+v", templates)
	}
	if first := st.Content(templates[0].ID).Children[0]; first.Delta().Plain() != "Agenda" {
		t.Errorf("the template starts with %q", first.Delta().Plain())
	}
	if err := co.createWelcome(); err != nil {
		t.Fatal(err)
	}
	if pages, _ := st.Pages(); len(pages) != 2 {
		t.Errorf("%d pages after a second start", len(pages))
	}
	if err := st.SettleStarterPages(true); err != nil {
		t.Fatal(err)
	}
	pages, _ = st.Pages()
	templates, _ = st.Templates()
	if len(pages)+len(templates) != 0 {
		t.Errorf("%d pages and %d templates stay after joining a library", len(pages), len(templates))
	}
}

func TestWelcomeHalfMadeGoes(t *testing.T) {
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if _, err := st.LoadSession(nil); err != nil {
		t.Fatal(err)
	}
	co := &Core{Store: st}
	setTemp := func(dir string) {
		for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
			t.Setenv(name, dir)
		}
	}
	setTemp(filepath.Join(t.TempDir(), "gone"))
	if err := co.createWelcome(); err == nil {
		t.Fatal("the guide was made without its picture")
	}
	pages, _ := st.Pages()
	files, _ := st.Files()
	if pending := st.PendingCount(); len(pages) != 0 || len(files) != 0 || pending != 0 {
		t.Errorf("%d pages, %d files and %d changes to go up stay", len(pages), len(files), pending)
	}
	setTemp(t.TempDir())
	if err := co.createWelcome(); err != nil {
		t.Fatal(err)
	}
	if pages, _ := st.Pages(); len(pages) != 2 {
		t.Errorf("%d pages after the next start", len(pages))
	}
}

func TestWelcomeTranslated(t *testing.T) {
	build := func(m locales.Messages) []*doc.Node {
		blocks, _, err := welcomeBlocks(m, store.File{ID: "image", LocalPath: "/dawn.jpg"}, "sub")
		if err != nil {
			t.Fatal(err)
		}
		return append(doc.FromBlocks(blocks).All(), welcomeSubpage(m).All()...)
	}
	en := build(locales.In("en"))
	for _, lang := range []string{"zh-Hans", "zh-Hant", "ja"} {
		m := locales.In(lang)
		if m.WelcomeTitle() == locales.In("en").WelcomeTitle() || m.WelcomeImageName() == locales.In("en").WelcomeImageName() {
			t.Errorf("%s: the title or the picture's name is in English", lang)
		}
		got := build(m)
		if len(got) != len(en) {
			t.Fatalf("%s: %d blocks, want %d", lang, len(got), len(en))
		}
		for i, n := range got {
			e := en[i]
			if n.Type != e.Type {
				t.Fatalf("%s: block %d is %s, want %s", lang, i, n.Type, e.Type)
			}
			for _, r := range n.Delta() {
				if strings.Contains(r.Text, "**") {
					t.Errorf("%s: unformatted Markdown in %q", lang, n.Delta().Plain())
				}
			}
			text, english := n.Delta().Plain(), e.Delta().Plain()
			// Keys and figures, as ⌘J or 1.5, read the same in every language.
			if text != "" && text == english && !strings.ContainsAny(text, "⌘⇧") && strings.ContainsFunc(text, unicode.IsLetter) {
				t.Errorf("%s: %s block %q is in English", lang, n.Type, text)
			}
			var data, englishData []byte
			for _, k := range []string{"title", "labels", "series", "caption", "html", "alt", "source"} {
				if n.Type == "video" {
					break
				}
				if v, ok := n.Data[k]; ok {
					data, _ = json.Marshal(v)
					englishData, _ = json.Marshal(e.Data[k])
					if string(data) == string(englishData) && string(data) != `""` {
						t.Errorf("%s: the %s of a %s block is in English", lang, k, n.Type)
					}
				}
			}
		}
	}
}

func linkedPage(c *doc.Content) string {
	for _, n := range c.All() {
		for _, r := range n.Delta() {
			if id, ok := doc.PageLinkID(r.Attrs.Href); ok {
				return id
			}
		}
	}
	return ""
}

func headings(c *doc.Content) []string {
	var out []string
	for _, n := range c.Children {
		if n.Type == "heading" {
			out = append(out, n.Delta().Plain())
		}
	}
	return out
}

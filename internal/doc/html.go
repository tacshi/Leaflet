package doc

import (
	"fmt"
	"html"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/i18n"
	"leaflet/internal/mathtex"
	"leaflet/locales"
)

type HTMLOptions struct {
	Lang         string
	Head         string
	Image        func(n *Node) string
	Script       func(name string) string
	Embed        func(n *Node) string
	Tail         string
	PageTitle    func(id string) string
	Code         func(code, language string) string
	CalloutIcon  func(tone string) string
	Icon         func(name string) string
	Chart        func(n *Node) string
	Due          func(n *Node) string
	File         func(n *Node) (href, name, detail string)
	Recording    func(n *Node) RecordingView
	Print        bool
	Region       string
	Video        func(v Video) Video
	ScriptSource func(name string) string
	// Picture gives the src of a picture at a web link, "" to leave it out.
	// Without it a page shows the link itself, and a printed page, which
	// loads nothing from the web, leaves the picture out.
	Picture func(link string) string
	// Map gives the src of a page that shows a map block on its tiles, in
	// a frame over the map's plain drawing, "" for none. A printed page
	// shows none.
	Map func(n *Node) string
	// MapData gives what the script a printed page has as "map" draws a
	// map block on its tiles from, in place of its plain drawing, "" for
	// the drawing alone.
	MapData func(n *Node) string
}

type RecordingView struct {
	Title, Length, Audio string
	Lines                []TranscriptLine
}

type TranscriptLine struct {
	Start               float64
	Time, Speaker, Text string
}

// pageTextSize is the size formulas are laid out at for a web page: their
// pictures are in ems, so they follow the text they are in at any size.
const pageTextSize = 16

func PageHTML(title string, c *Content, opts HTMLOptions) string {
	var body strings.Builder
	diagram, embed, recording, mapped := false, false, false, false
	videos := map[string]Video{}
	media := map[string]bool{}
	files := map[string]servedFile{}
	c.Walk(func(n, _ *Node) {
		diagram = diagram || n.Type == "diagram"
		embed = embed || n.Type == "embed" && opts.Embed != nil
		mapped = mapped || n.Type == "map" && opts.Print && opts.MapData != nil
		if n.Type == "recording" {
			recording, media[n.ID] = true, true
		}
		if n.Type == "file" && opts.File != nil {
			var f servedFile
			f.href, f.name, f.detail = opts.File(n)
			files[n.ID] = f
			if f.href != "" && playable(n) && !opts.Print {
				recording, media[n.ID] = true, true
			}
		}
		if v, ok := ParseVideoURL(n.Str("url")); ok && n.Type == "video" {
			if opts.Video != nil && !opts.Print {
				v = opts.Video(v)
			}
			videos[n.ID] = v
		}
	})
	video := len(videos) > 0 && !opts.Print
	script := func(name string) string {
		if opts.Script == nil {
			return ""
		}
		return opts.Script(name)
	}
	source := func(name string) string {
		if opts.ScriptSource == nil {
			return ""
		}
		return opts.ScriptSource(name)
	}
	served := func(name string) bool { return source(name) != "" || script(name) != "" }
	if !diagram || !served("diagram") {
		diagram = false
	}
	mapped = mapped && served("map")
	w := htmlWriter{b: &body, opts: opts, diagram: diagram, mapped: mapped, videos: videos, media: media, files: files}
	w.blocks(c.Children)

	var b strings.Builder
	b.WriteString("<!doctype html>\n<html")
	if opts.Lang != "" {
		b.WriteString(` lang="` + html.EscapeString(opts.Lang) + `"`)
	}
	b.WriteString(`><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`)
	css := pageCSS
	if opts.Print {
		css = printCSS + printFontCSS(opts.Lang, opts.Region, c.PlainText())
	}
	b.WriteString(`<meta name="robots" content="noindex"><title>` + html.EscapeString(title) + `</title><style>` + css + `</style>` + opts.Head)
	var inline strings.Builder
	for _, name := range []string{"diagram", "map", "embed", "recording", "video", "comments"} {
		if name == "diagram" && !diagram || name == "map" && !mapped || name == "embed" && !embed || name == "recording" && !recording || name == "video" && !video {
			continue
		}
		kind := " defer"
		if name == "diagram" || name == "map" {
			kind = ` type="module"`
		}
		if src := source(name); src != "" {
			inline.WriteString(`<script` + strings.TrimPrefix(kind, " defer") + `>` + src + "</script>\n")
		} else if src := script(name); src != "" {
			b.WriteString(`<script src="` + html.EscapeString(src) + `"` + kind + `></script>`)
		}
	}
	b.WriteString("</head><body><main>\n<h1 class=\"title\">" + html.EscapeString(title) + "</h1>\n")
	b.WriteString(body.String())
	b.WriteString("</main>" + opts.Tail + inline.String() + "</body></html>\n")
	return b.String()
}

type htmlWriter struct {
	b       *strings.Builder
	opts    HTMLOptions
	diagram bool
	videos  map[string]Video
	media   map[string]bool
	files   map[string]servedFile
	// mapped is whether a printed page's script draws its maps on their
	// tiles (HTMLOptions.MapData).
	mapped bool
}

type servedFile struct{ href, name, detail string }

func (w htmlWriter) text(d Delta) string {
	return d.html(func(href string) (string, string) {
		at, ok := LinkMoment(href)
		if block := LinkBlock(href); ok && w.media[block] && !w.opts.Print {
			return "#b-" + block, ` data-media="` + html.EscapeString(block) + `" data-t="` + strconv.Itoa(at) + `"`
		}
		v, found := w.videos[LinkBlock(href)]
		if !ok || !found || w.opts.Print {
			if ok && found {
				return v.At(at).WatchURL(), ""
			}
			return "", ""
		}
		return v.At(at).WatchURL(), ` data-video="` + html.EscapeString(LinkBlock(href)) + `"` + momentData(v, at)
	})
}

func momentData(v Video, at int) string {
	return ` data-t="` + strconv.Itoa(at) + `" data-src="` + html.EscapeString(v.At(at).PlayerURL(true)) + `"`
}

func (w htmlWriter) icon(name string) string {
	if w.opts.Icon == nil {
		return ""
	}
	return w.opts.Icon(name)
}

func (w htmlWriter) write(s ...string) {
	for _, p := range s {
		w.b.WriteString(p)
	}
}

func (w htmlWriter) attrs(n *Node, class string) string {
	id := html.EscapeString(n.ID)
	s := ` id="b-` + id + `" data-block="` + id + `"`
	if class != "" {
		s += ` class="` + class + `"`
	}
	return s
}

func listTag(typ string) string {
	switch typ {
	case "bulleted_list":
		return "ul"
	case "numbered_list":
		return "ol"
	case "todo_list":
		return `ul class="todos"`
	}
	return ""
}

func (w htmlWriter) blocks(nodes []*Node) {
	for i := 0; i < len(nodes); {
		if h := nodes[i]; h.Type == "heading" && h.Bool("collapsed") && !w.opts.Print {
			end := i + 1
			for end < len(nodes) && (nodes[end].Type != "heading" || nodes[end].Int("level", 1) > h.Int("level", 1)) {
				end++
			}
			w.write(`<details class="fold"><summary>`)
			w.block(h)
			w.write("</summary>\n")
			w.blocks(nodes[i+1 : end])
			w.write("</details>\n")
			i = end
			continue
		}
		if w.opts.Print && nodes[i].Type == "heading" && i+1 < len(nodes) && whole[nodes[i+1].Type] {
			w.write(`<div class="keep">`)
			w.block(nodes[i])
			w.block(nodes[i+1])
			w.write("</div>\n")
			i += 2
			continue
		}
		typ := nodes[i].Type
		tag := listTag(typ)
		if tag == "" {
			w.block(nodes[i])
			i++
			continue
		}
		w.write("<" + tag + ">\n")
		for ; i < len(nodes) && nodes[i].Type == typ; i++ {
			w.item(nodes[i])
		}
		w.write("</" + strings.Fields(tag)[0] + ">\n")
	}
}

var whole = map[string]bool{"code": true, "quote": true, "callout": true, "image": true, "chart": true, "video": true, "link_preview": true, "card": true, "map": true,
	"file": true, "subpage": true, "embed": true, "math_equation": true, "diagram": true}

func (w htmlWriter) item(n *Node) {
	w.write("<li", w.attrs(n, ""), ">")
	if n.Type == "todo_list" {
		checked := ""
		if n.Bool("checked") {
			checked = " checked"
		}
		w.write(`<input type="checkbox" disabled` + checked + `> `)
	}
	w.write(w.text(n.Delta()))
	if n.Type == "todo_list" && w.opts.Due != nil {
		if due := w.opts.Due(n); due != "" {
			w.write(` <span class="due">`, w.icon("calendar"), html.EscapeString(due), "</span>")
		}
	}
	if len(n.Children) > 0 {
		w.write("\n")
		w.blocks(n.Children)
	}
	w.write("</li>\n")
}

func (w htmlWriter) block(n *Node) {
	switch n.Type {
	case "paragraph":
		w.write("<p", w.attrs(n, ""), ">", w.text(n.Delta()), "</p>\n")
	case "heading":
		h := "h" + strconv.Itoa(min(max(n.Int("level", 1), 1), 6))
		w.write("<", h, w.attrs(n, ""), ">", w.text(n.Delta()), "</", h, ">\n")
	case "quote":
		w.write("<blockquote", w.attrs(n, ""), ">", w.text(n.Delta()), "</blockquote>\n")
	case "callout":
		tone := CalloutTone(n.Str("tone"))
		icon := ""
		if w.opts.CalloutIcon != nil {
			icon = `<span class="icon">` + w.opts.CalloutIcon(tone) + `</span>`
		}
		w.write("<div", w.attrs(n, "callout "+tone), ">", icon, "<div>", w.text(n.Delta()), "</div></div>\n")
	case "code":
		lang := n.Str("language")
		class := ""
		if lang != "" {
			class = ` class="language-` + html.EscapeString(lang) + `"`
		}
		code := html.EscapeString(n.Delta().Plain())
		if w.opts.Code != nil {
			code = w.opts.Code(n.Delta().Plain(), lang)
		}
		w.write("<pre", w.attrs(n, ""), "><code", class, ">", code, "</code></pre>\n")
	case "toggle_list":
		open := " open"
		if n.Bool("collapsed") && !w.opts.Print {
			open = ""
		}
		w.write("<details", w.attrs(n, ""), open, "><summary>", w.text(n.Delta()), "</summary>\n")
		w.blocks(n.Children)
		w.write("</details>\n")
	case "divider":
		w.write("<hr", w.attrs(n, ""), ">\n")
	case "image":
		src := ""
		if WebURL(n.Str("url")) {
			src = w.picture(n)
		} else if w.opts.Image != nil {
			src = w.opts.Image(n)
		}
		if src == "" {
			return
		}
		style := ""
		if width := n.Int("width", 0); width > 0 {
			style = fmt.Sprintf(` style="max-width:min(100%%,%dpx)"`, width)
		}
		class := "image"
		if n.Str("align") == "left" {
			class += " left"
		}
		w.write("<figure", w.attrs(n, class), `><img src="`, html.EscapeString(src), `" alt="`, html.EscapeString(n.Str("alt")), `"`, style, w.lazy(), `></figure>`+"\n")
	case "table":
		class := "table"
		if TableStyle(n) == TableLines {
			class += " lines"
		}
		w.write("<div", w.attrs(n, class), "><table>\n")
		grid := tableCells(n)
		_, cols := TableSize(n)
		aligns := TableAligns(n, cols)
		short := map[int]bool{}
		if len(grid) > 0 {
			for c := range grid[0] {
				short[c] = true
				for _, row := range grid {
					if utf8.RuneCountInString(row[c].Plain()) > shortCell {
						short[c] = false
						break
					}
				}
			}
		}
		for r, row := range grid {
			cell := "td"
			if r == 0 {
				cell = "th"
			}
			w.write("<tr>")
			for c, d := range row {
				attrs := ""
				if short[c] {
					attrs = ` class="nowrap"`
				}
				if c < len(aligns) && aligns[c] != "" {
					attrs += ` style="text-align:` + aligns[c] + `"`
				}
				w.write("<", cell, attrs, ">", w.text(d), "</", cell, ">")
			}
			w.write("</tr>\n")
		}
		w.write("</table></div>\n")
	case "chart":
		w.write("<figure", w.attrs(n, "chart"), ">")
		if t := n.Str("title"); t != "" {
			w.write("<figcaption><strong>", html.EscapeString(t), "</strong></figcaption>")
		}
		if w.opts.Chart != nil {
			if plot := w.opts.Chart(n); plot != "" {
				w.write(plot)
				if cap := n.Str("caption"); cap != "" {
					w.write("<figcaption>", html.EscapeString(cap), "</figcaption>")
				}
				w.write("</figure>\n")
				break
			}
		}
		chart := ChartOf(n)
		w.write("<div class=\"table\"><table><tr><th></th>")
		for _, l := range chart.Labels {
			w.write("<th>", html.EscapeString(l), "</th>")
		}
		w.write("</tr>")
		for i, s := range chart.Series {
			w.write("<tr><th>", html.EscapeString(SeriesName(locales.In(w.opts.Lang), i, s)), "</th>")
			for _, v := range s.Values {
				w.write("<td>", trimFloat(v), "</td>")
			}
			w.write("</tr>")
		}
		w.write("</table></div>")
		if cap := n.Str("caption"); cap != "" {
			w.write("<figcaption>", html.EscapeString(cap), "</figcaption>")
		}
		w.write("</figure>\n")
	case "embed":
		title := n.Str("title")
		if title == "" {
			title = locales.In(w.opts.Lang).ExportEmbed()
		}
		src := ""
		if w.opts.Embed != nil {
			src = w.opts.Embed(n)
		}
		if src == "" {
			w.write("<p", w.attrs(n, "muted"), "><em>", html.EscapeString(title), "</em></p>\n")
			break
		}
		height := min(max(n.Int("height", 320), 120), 1200)
		w.write("<figure", w.attrs(n, "embed"), "><figcaption>", html.EscapeString(title), `</figcaption><iframe sandbox="allow-scripts" src="`,
			html.EscapeString(src), `" title="`, html.EscapeString(title), `" data-height="`, strconv.Itoa(height), `" style="height:`, strconv.Itoa(height),
			`px" loading="lazy"></iframe></figure>`+"\n")
	case "video":
		v, ok := w.videos[n.ID]
		if !ok {
			w.card(n)
			break
		}
		if w.opts.Print {
			w.videoCard(n, v)
			w.notes(n, w.videoMoment(v))
			break
		}
		src := v.PlayerURL(false)
		w.write("<figure", w.attrs(n, "video"), ` data-provider="`, html.EscapeString(v.Provider), `">`)
		if v.Provider == "file" {
			w.write(`<video controls preload="metadata" src="`, html.EscapeString(src), `"></video>`)
		} else {
			w.write(`<div class="frame"><iframe src="`, html.EscapeString(src), `" title="`, html.EscapeString(cardTitle(n)),
				`" allow="autoplay; fullscreen; picture-in-picture; encrypted-media" allowfullscreen loading="lazy" referrerpolicy="strict-origin-when-cross-origin"></iframe></div>`)
		}
		if t := n.Str("title"); t != "" {
			w.write(`<figcaption><a href="`, html.EscapeString(v.WatchURL()), `" rel="noopener noreferrer">`, html.EscapeString(t), "</a></figcaption>")
		}
		w.notes(n, w.videoMoment(v))
		w.write("</figure>\n")
	case "link_preview":
		w.card(n)
	case "card":
		w.factCard(n)
	case "map":
		w.mapFigure(n)
	case "file":
		w.file(n)
	case "recording":
		w.recording(n)
	case "subpage":
		name := n.Str("page_id")
		if w.opts.PageTitle != nil {
			name = w.opts.PageTitle(name)
		}
		w.write("<p", w.attrs(n, "card"), ">", html.EscapeString(name), "</p>\n")
	case "math_equation":
		tex := n.Str("formula")
		if f, ok := mathtex.Display(tex, pageTextSize, 0); ok {
			w.write("<div", w.attrs(n, "math"), ` title="`, html.EscapeString(tex), `">`, f.SVG(pageTextSize), "</div>\n")
		} else {
			w.write("<pre", w.attrs(n, ""), "><code>", html.EscapeString(tex), "</code></pre>\n")
		}
	case "diagram":
		src := html.EscapeString(n.Str("source"))
		if w.diagram {
			w.write("<div", w.attrs(n, "diagram"), ` data-source="`, src, `"><pre>`, src, "</pre></div>\n")
		} else {
			w.write("<pre", w.attrs(n, ""), "><code>", src, "</code></pre>\n")
		}
	default:
		if n.IsText() {
			w.write("<p", w.attrs(n, ""), ">", w.text(n.Delta()), "</p>\n")
		}
	}
}

func (w htmlWriter) card(n *Node) {
	link := n.Str("url")
	title := cardTitle(n)
	if !WebURL(link) {
		w.write("<p", w.attrs(n, ""), ">", html.EscapeString(title), "</p>\n")
		return
	}
	site := n.Str("site")
	if u, err := url.Parse(link); err == nil && site == "" {
		site = strings.TrimPrefix(u.Hostname(), "www.")
	}
	w.write("<a", w.attrs(n, "card link"), ` href="`, html.EscapeString(link), `" rel="noopener noreferrer"><span class="text"><strong>`, html.EscapeString(title), "</strong>")
	if d := n.Str("description"); d != "" {
		w.write(`<span class="desc">`, html.EscapeString(d), "</span>")
	}
	w.write(`<span class="site">`, w.icon("globe"), html.EscapeString(site), "</span></span>")
	if img := w.picture(n); img != "" {
		w.write(`<img src="`, html.EscapeString(img), `" alt=""`, w.lazy(), `>`)
	}
	w.write("</a>\n")
}

func (w htmlWriter) videoCard(n *Node, v Video) {
	link := v.WatchURL()
	site := ""
	if u, err := url.Parse(link); err == nil {
		site = strings.TrimPrefix(u.Hostname(), "www.")
	}
	w.write("<a", w.attrs(n, "card link"), ` href="`, html.EscapeString(link), `" rel="noopener noreferrer"><span class="text"><strong>`, html.EscapeString(cardTitle(n)), "</strong>")
	w.write(`<span class="site">`, w.icon("play"), html.EscapeString(site), "</span></span>")
	if img := w.picture(n); img != "" {
		w.write(`<img src="`, html.EscapeString(img), `" alt="">`)
	}
	w.write("</a>\n")
}

// picture is the src of the picture from the web that n shows, "" for none,
// as opts.Picture gives it.
func (w htmlWriter) picture(n *Node) string {
	link := shownPicture(n)
	switch {
	case !WebURL(link):
		return ""
	case w.opts.Picture != nil:
		return w.opts.Picture(link)
	case w.opts.Print:
		return ""
	}
	return link
}

// shownPicture is the link of the picture from the web a block shows in a
// printed page: an image block's own, a link card's, a video card's, its
// thumbnail without one, and a fact card's beside its details.
func shownPicture(n *Node) string {
	switch n.Type {
	case "image":
		return n.Str("url")
	case "link_preview":
		if WebURL(n.Str("url")) {
			return n.Str("image")
		}
	case "video":
		v, ok := ParseVideoURL(n.Str("url"))
		switch img := n.Str("image"); {
		case ok && !WebURL(img):
			return v.Thumbnail()
		case ok || WebURL(n.Str("url")):
			return img
		}
	case "card":
		if c := CardOf(n); c.Layout == CardDetails {
			return c.Image
		}
	}
	return ""
}

// WebPictures lists, each once, the links of the pictures from the web a
// printed page of c shows, so they can all be fetched before it's written.
func WebPictures(c *Content) []string {
	var links []string
	c.Walk(func(n, _ *Node) {
		if link := shownPicture(n); WebURL(link) && !slices.Contains(links, link) {
			links = append(links, link)
		}
	})
	return links
}

func (w htmlWriter) videoMoment(v Video) func(class, text string, at int) string {
	return func(class, text string, at int) string {
		data := ""
		if !w.opts.Print {
			data = momentData(v, at)
		}
		return `<a class="` + class + `" href="` + html.EscapeString(v.At(at).WatchURL()) + `" rel="noopener noreferrer"` + data + `>` + html.EscapeString(text) + "</a>"
	}
}

func (w htmlWriter) notes(n *Node, moment func(class, text string, at int) string) {
	lines := NoteLines(ShownNotes(n))
	if len(lines) == 0 {
		return
	}
	widest := 0
	for _, l := range lines {
		if l.At >= 0 {
			widest = max(widest, len(Clock(l.At)))
		}
	}
	w.write(`<div class="transcript notes" style="--ts:`, strconv.Itoa(widest), `ch">`)
	folds := FoldsTranscript(len(lines)) && !w.opts.Print
	for i, l := range lines {
		if folds && i == FoldedLines {
			w.write("<details><summary>", html.EscapeString(locales.In(w.opts.Lang).RecShowAll(len(lines))), w.icon("chevron-down"), "</summary>")
		}
		w.write("<p>")
		if l.At >= 0 {
			w.write(moment("ts", Clock(l.At), l.At))
		}
		w.write(`<span class="line">`)
		for _, p := range l.Parts {
			if p.At >= 0 {
				w.write(moment("at", p.Text, p.At))
			} else {
				w.write(html.EscapeString(p.Text))
			}
		}
		w.write("</span></p>")
	}
	if folds {
		w.write("</details>")
	}
	w.write("</div>")
}

func (w htmlWriter) lazy() string {
	if w.opts.Print {
		return ""
	}
	return ` loading="lazy"`
}

func (w htmlWriter) file(n *Node) {
	id := n.ID
	notes := n.Str("notes") != ""
	if w.media[id] || notes {
		w.write("<figure", w.attrs(n, "file"), ">")
		w.fileCard(n, "")
		_, href, _ := w.fileInfo(n)
		if w.media[id] {
			tag := "audio"
			if FilePreviewKind(n.Str("name"), n.Str("mime")) == FileVideo {
				tag = "video"
			}
			w.write("<", tag, ` controls preload="metadata" src="`, html.EscapeString(href), `"></`, tag, ">")
		}
		w.notes(n, func(class, text string, at int) string {
			if !w.media[id] {
				return `<span class="` + class + `">` + html.EscapeString(text) + "</span>"
			}
			return `<a class="` + class + `" href="#b-` + html.EscapeString(id) + `" data-media="` + html.EscapeString(id) + `" data-t="` + strconv.Itoa(at) + `">` + html.EscapeString(text) + "</a>"
		})
		w.write("</figure>\n")
		return
	}
	w.fileCard(n, w.attrs(n, "card file"))
}

func (w htmlWriter) fileInfo(n *Node) (name, href, detail string) {
	name = cardTitle(n)
	if f, ok := w.files[n.ID]; ok {
		href, detail = f.href, f.detail
		if f.name != "" {
			name = f.name
		}
	}
	return name, href, detail
}

func playable(n *Node) bool {
	kind := FilePreviewKind(n.Str("name"), n.Str("mime"))
	return kind == FileAudio || kind == FileVideo
}

func (w htmlWriter) fileCard(n *Node, attrs string) {
	name, href, detail := w.fileInfo(n)
	if attrs == "" {
		attrs = ` class="card file"`
	}
	tag := "div"
	if href != "" {
		tag = "a"
	}
	w.write("<", tag, attrs)
	if href != "" {
		w.write(` href="`, html.EscapeString(href), `" download="`, html.EscapeString(name), `"`)
	}
	w.write(`><span class="ficon">`, w.icon("paperclip"), `</span><span class="text"><strong>`, html.EscapeString(name), "</strong>")
	if detail != "" {
		w.write(`<span class="muted">`, html.EscapeString(detail), "</span>")
	}
	w.write("</span></", tag, ">\n")
}

func (w htmlWriter) recording(n *Node) {
	v := RecordingView{Title: n.Str("title")}
	if w.opts.Recording != nil {
		v = w.opts.Recording(n)
	}
	w.write("<figure", w.attrs(n, "recording"), `><div class="head"><span class="ricon">`, w.icon("audio-lines"), `</span><span class="text"><strong>`, html.EscapeString(v.Title), "</strong>")
	if v.Length != "" {
		w.write(`<span class="muted">`, html.EscapeString(v.Length), "</span>")
	}
	w.write("</span></div>")
	if v.Audio != "" {
		w.write(`<audio controls preload="metadata" src="`, html.EscapeString(v.Audio), `"></audio>`)
	}
	if len(v.Lines) > 0 {
		w.write(`<div class="transcript">`)
		folds := FoldsTranscript(len(v.Lines)) && !w.opts.Print
		for i, l := range v.Lines {
			if folds && i == FoldedLines {
				w.write("<details><summary>", html.EscapeString(locales.In(w.opts.Lang).RecShowAll(len(v.Lines))), w.icon("chevron-down"), "</summary>")
			}
			if v.Audio != "" {
				w.write(`<p data-start="`, strconv.FormatFloat(l.Start, 'f', -1, 64), `">`)
			} else {
				w.write("<p>")
			}
			w.write(`<span class="ts">`, html.EscapeString(l.Time), `</span><span class="line">`)
			if l.Speaker != "" {
				w.write(`<span class="speaker">`, html.EscapeString(l.Speaker), "</span>")
			}
			w.write(html.EscapeString(l.Text), "</span></p>")
		}
		if folds {
			w.write("</details>")
		}
		w.write("</div>")
	}
	w.write("</figure>\n")
}

const FoldedLines = 6

func FoldsTranscript(n int) bool { return n > FoldedLines+2 }

const shortCell = 20

func tableCells(n *Node) [][]Delta {
	cells := TableCells(n)
	grid := make([][]Delta, len(cells))
	for r, row := range cells {
		grid[r] = make([]Delta, len(row))
		for c, cell := range row {
			if cell == nil {
				continue
			}
			for i, k := range cell.Children {
				if i > 0 {
					grid[r][c] = append(grid[r][c], Run{Text: " "})
				}
				grid[r][c] = append(grid[r][c], k.Delta()...)
			}
		}
	}
	return grid
}

func (d Delta) HTML() string { return d.html(nil) }

func (d Delta) html(link func(href string) (to, attrs string)) string {
	var b strings.Builder
	for _, r := range d {
		text := strings.ReplaceAll(html.EscapeString(r.Text), "\n", "<br>")
		a := r.Attrs
		if a.Mention != nil && a.Mention.Kind != "page" {
			text = "@" + html.EscapeString(a.Mention.Name)
		}
		var open, close []string
		wrap := func(o, c string) {
			open = append(open, o)
			close = append([]string{c}, close...)
		}
		href, attrs := SafeHref(a.Href), ""
		if link != nil {
			if to, more := link(a.Href); to != "" {
				if !strings.HasPrefix(to, "#") {
					to = SafeHref(to)
				}
				href, attrs = to, more
			}
		}
		if href != "" {
			wrap(`<a href="`+html.EscapeString(href)+`" rel="noopener noreferrer"`+attrs+`>`, "</a>")
		}
		if a.Bold {
			wrap("<strong>", "</strong>")
		}
		if a.Italic {
			wrap("<em>", "</em>")
		}
		if a.Under {
			wrap("<u>", "</u>")
		}
		if a.Strike {
			wrap("<s>", "</s>")
		}
		if a.Code {
			wrap("<code>", "</code>")
		}
		if a.Math {
			if f, ok := mathtex.Layout(r.Text, pageTextSize); ok {
				text = `<span class="tex" title="` + text + `">` + f.SVG(pageTextSize) + "</span>"
			} else {
				// What is no formula yet reads as its source.
				wrap("<code>", "</code>")
			}
		}
		var style []string
		if ValidColor(a.Color) {
			style = append(style, "color:"+a.Color)
		}
		if ValidColor(a.Background) {
			style = append(style, "background:"+a.Background)
		}
		if len(style) > 0 {
			wrap(`<span style="`+strings.Join(style, ";")+`">`, "</span>")
		}
		b.WriteString(strings.Join(open, "") + text + strings.Join(close, ""))
	}
	return b.String()
}

func SafeHref(s string) string {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		return s
	}
	return ""
}

const pageCSS = pageVarsCSS + pageDarkCSS + pageRulesCSS + cardCSS + mapCSS + peleDarkCSS

const printCSS = pageVarsCSS + pageRulesCSS + cardCSS + mapCSS + `:root{color-scheme:light}
body{font-size:15px}
main{max-width:none;padding:0}
pre{white-space:pre-wrap}
.table,.math,.diagram{overflow:visible}
h1,h2,h3,h4,h5,h6,summary{break-inside:avoid}
h1::after,h2::after,h3::after,h4::after,h5::after,h6::after,summary::after{content:"";display:block;height:5em;margin-bottom:-5em}
pre,blockquote,.callout,.card,tr,figure:not(.recording),.math,.diagram,.keep,.recording .head,.transcript p{break-inside:avoid}
figure.recording,.transcript{display:block}
.recording .head{margin-bottom:12px}
.transcript p+p{margin-top:8px}
`

const cjkRange = "U+2E80-2FDF,U+3000-30FF,U+3190-31FF,U+3200-33FF,U+3400-4DBF,U+4E00-9FFF,U+F900-FAFF,U+FE30-FE4F,U+FF00-FFEF,U+20000-2FA1F"

func printFontCSS(lang, region, text string) string {
	regular, bold := "PingFangSC-Regular", "PingFangSC-Semibold"
	switch {
	case strings.HasPrefix(lang, "ja") || strings.ContainsFunc(text, func(r rune) bool { return unicode.In(r, unicode.Hiragana, unicode.Katakana) }):
		regular, bold = "HiraginoSans-W3", "HiraginoSans-W6"
	case region == "TW":
		regular, bold = "PingFangTC-Regular", "PingFangTC-Semibold"
	case region == "HK" || region == "MO":
		regular, bold = "PingFangHK-Regular", "PingFangHK-Semibold"
	case i18n.Match([]string{lang}, []string{"zh-Hant"}) != "":
		regular, bold = "PingFangTC-Regular", "PingFangTC-Semibold"
	}
	face := func(name, weight string) string {
		return `@font-face{font-family:"Leaflet CJK";src:local("` + name + `");font-weight:` + weight + `;unicode-range:` + cjkRange + "}\n"
	}
	return face(regular, "100 500") + face(bold, "600 900") +
		`body{font-family:"Leaflet CJK",-apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif}
code{font-family:"Leaflet CJK",ui-monospace,SFMono-Regular,Menlo,monospace}
`
}

const pageVarsCSS = `:root{color-scheme:light dark;--fg:#16181d;--muted:#565c67;--bg:#fff;--line:#e3e6eb;--code:#f3f4f6;--link:#3446c9;
--info:#eef1ff;--tip:#e9f7ef;--warning:#fff6e0;--danger:#fdecec;--th:#f5f6f8;
--info-line:transparent;--tip-line:transparent;--warning-line:transparent;--danger-line:transparent;
--info-icon:currentColor;--tip-icon:currentColor;--warning-icon:currentColor;--danger-icon:currentColor;
--fg2:#3d424c;--accent:#3446c9;--chart-muted:#9aa1ad;--hover:rgba(22,24,29,.05);--due:#f0f1f4}
`

const pageDarkCSS = `@media (prefers-color-scheme:dark){:root{--fg:#e9ebef;--muted:#9ea4af;--bg:#16181d;--line:#2f343c;--code:#23272e;--link:#8a97ff;
--info:#22264a;--tip:#1c3326;--warning:#3a2f14;--danger:#3d1d1d;--th:#101216;
--fg2:#c0c5ce;--accent:#4f5fd9;--chart-muted:#6b7280;--hover:rgba(233,235,239,.06);--due:#23272e}}
`

const pageRulesCSS = `html{background:var(--bg);color:var(--fg)}
body{margin:0;font:17px/1.65 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;-webkit-text-size-adjust:100%}
main{max-width:720px;margin:0 auto;padding:48px 16px 120px;overflow-wrap:anywhere}
h1.title{font-size:2.2em;line-height:1.2;margin:0 0 .8em}
h1,h2,h3,h4,h5,h6{line-height:1.3;margin:1.4em 0 .4em}
p,ul,ol,blockquote,pre,figure,details,.callout,.table{margin:.5em 0}
a{color:var(--link)}
code{font:.88em ui-monospace,SFMono-Regular,Menlo,monospace;background:var(--code);padding:.1em .3em;border-radius:4px}
pre{background:var(--code);padding:12px 14px;border-radius:8px;overflow-x:auto}
pre code{background:none;padding:0}
blockquote{border-left:3px solid var(--line);padding-left:14px;color:var(--muted)}
hr{border:0;border-top:1px solid var(--line);margin:1.5em 0}
ul.todos{list-style:none;padding-left:4px}
ul.todos>li{padding-left:1.5em;text-indent:-1.5em}
ul.todos>li>*{text-indent:0}
ul.todos ul.todos{padding-left:24px}
.callout{display:flex;gap:10px;align-items:flex-start;padding:12px 14px;border-radius:8px;
background:var(--info);border:1px solid var(--info-line);--icon:var(--info-icon)}
.callout.tip{background:var(--tip);border-color:var(--tip-line);--icon:var(--tip-icon)}
.callout.warning{background:var(--warning);border-color:var(--warning-line);--icon:var(--warning-icon)}
.callout.danger{background:var(--danger);border-color:var(--danger-line);--icon:var(--danger-icon)}
.callout .icon{flex:none;display:flex;height:1.65em;align-items:center;color:var(--icon)}
.callout .icon svg{width:18px;height:18px}
.callout>div{min-width:0}
figure{margin:1em 0}
figure.image{text-align:center}figure.image.left{text-align:left}
figure.image img{max-width:100%;height:auto;border-radius:6px}
figcaption{color:var(--muted);font-size:.9em;margin:.3em 0}
.table{overflow-x:auto}
table{border-collapse:collapse;font-size:.95em;overflow-wrap:break-word}
table a,table code{overflow-wrap:anywhere}
.nowrap{white-space:nowrap}
th,td{border:1px solid var(--line);padding:6px 10px;text-align:left;vertical-align:top}
th{background:var(--th);font-weight:600}
.lines table{width:100%}
.lines th,.lines td{border:0;border-bottom:1px solid var(--line);background:none;padding:8px 12px 8px 0}
.lines th:last-child,.lines td:last-child{padding-right:0}
.lines tr:last-child td{border-bottom:0}
.muted{color:var(--muted)}
.card{border:1px solid var(--line);border-radius:8px;padding:10px 14px}
a.card,div.card{display:flex;align-items:center;gap:12px;margin:.5em 0;color:inherit;text-decoration:none;overflow:hidden}
a.card:hover{background:var(--hover)}
.card .text{display:flex;flex-direction:column;gap:2px;min-width:0;flex:1}
.card strong{font-size:15px;font-weight:600}
.card .text>span{font-size:13px;line-height:1.45}
.card.link{padding:0 0 0 14px;align-items:stretch}
.card.link .text{padding:12px 14px 12px 0}
.card.link .desc{color:var(--muted);display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.card.link .site,.due{display:inline-flex;align-items:center;gap:5px;color:var(--muted);font-size:12px}
.card svg,.due svg,.recording .ricon svg{width:12px;height:12px;flex:none}
.card.link img{flex:none;width:150px;min-height:96px;object-fit:cover;align-self:stretch}
.card .ficon{flex:none;display:flex;width:36px;height:36px;border-radius:8px;background:var(--code);align-items:center;justify-content:center}
.card .ficon svg{width:17px;height:17px}
.due{margin-left:.3em;padding:0 7px;line-height:20px;border-radius:6px;background:var(--due);font-weight:550;text-indent:0;vertical-align:.1em}
details.fold>summary{list-style:none;cursor:pointer;display:flex;align-items:baseline}
details.fold>summary::-webkit-details-marker{display:none}
details.fold>summary::before{content:"";flex:none;width:.38em;height:.38em;margin:0 .45em 0 -.05em;border:solid var(--muted);border-width:0 2px 2px 0;transform:translateY(-.15em) rotate(-45deg)}
details.fold[open]>summary::before{transform:translateY(-.25em) rotate(45deg)}
figure.chart{border:1px solid var(--line);border-radius:10px;padding:16px 18px}
figure.chart>figcaption:first-child{margin:0 0 10px;color:var(--fg);font-size:15px}
figure.chart>figcaption:first-child strong{font-weight:650}
figure.chart>figcaption:last-child:not(:first-child){font-size:12px;margin:10px 0 0}
.plot{position:relative;height:220px;box-sizing:border-box;padding:18px 0 24px;font-size:12px;line-height:1;color:var(--muted)}
.plot.line{padding:8px 0 24px}
.plot .area{position:relative;height:100%}
.plot .area>*{position:absolute;white-space:nowrap}
.plot .g{left:0;right:0;height:1px;background:var(--line)}
.plot .b{border-radius:4px}
.plot .v{transform:translate(-50%,-3px);color:var(--fg2)}
.plot .x{top:calc(100% + 8px);transform:translateX(-50%)}
.plot .y{right:calc(100% + 8px);transform:translateY(50%)}
.plot svg{inset:0;width:100%;height:100%;overflow:visible}
.plot .d{width:7px;height:7px;border-radius:50%;transform:translate(-50%,50%)}
svg.pie{display:block;height:200px;width:100%}
.legend{display:flex;flex-wrap:wrap;gap:4px 14px;margin-top:10px;font-size:12px;color:var(--muted)}
.legend span{display:inline-flex;align-items:center;gap:6px}
.legend i{width:9px;height:9px;border-radius:2px}
figure.recording{border:1px solid var(--line);border-radius:10px;padding:14px 16px;display:flex;flex-direction:column;gap:12px}
.recording .head{display:flex;align-items:center;gap:10px}
.recording .head .text{display:flex;flex-direction:column}
.recording .head strong{font-size:14px;font-weight:600}
.recording .head .muted{font-size:12px}
.recording .ricon{flex:none;display:flex;width:30px;height:30px;border-radius:50%;background:var(--info);color:var(--link);align-items:center;justify-content:center}
.recording .ricon svg{width:15px;height:15px}
.recording audio{width:100%}
.transcript{display:flex;flex-direction:column;gap:8px}
.transcript p{display:flex;gap:12px;align-items:baseline;margin:0;font-size:14px;line-height:1.5}
.transcript p[data-start]{cursor:pointer}
.transcript .ts{flex:none;width:46px;font-size:12px;color:var(--link);font-variant-numeric:tabular-nums}
.transcript .line{flex:1;min-width:0;padding:0 6px;margin:0 -6px;border-radius:6px}
.transcript p[data-start]:hover .line{background:var(--hover)}
.transcript .speaker{display:block;font-size:11.5px;font-weight:600;color:var(--muted)}
.transcript details>p{margin-top:8px}
.transcript summary{display:block;width:fit-content;list-style:none;cursor:pointer;margin-left:52px;padding:2px 6px;border-radius:6px;font-size:12.5px;font-weight:500;color:var(--link)}
.transcript summary svg{width:13px;height:13px;margin-left:4px;vertical-align:-2px}
.transcript summary::-webkit-details-marker{display:none}
.transcript summary:hover{background:var(--hover)}
.transcript details[open]>summary{display:none}
.transcript details[open]>summary+p{margin-top:0}
figure.embed{border:1px solid var(--line);border-radius:10px;padding:12px 14px 14px}
figure.embed figcaption{margin:0 0 10px;color:var(--fg);font-weight:650;font-size:15px}
figure.embed iframe{display:block;width:100%;border:0}
figure.video video{width:100%;border-radius:8px;background:#000}
figure.file{display:flex;flex-direction:column;gap:12px}
figure.file audio,figure.file video{width:100%;border-radius:8px}
figure.video .frame{position:relative;aspect-ratio:16/9;border-radius:8px;overflow:hidden;background:#000}
figure.video iframe{position:absolute;inset:0;width:100%;height:100%;border:0}
.notes{margin-top:12px;padding:10px 12px;border-radius:10px;background:var(--code);gap:4px}
.notes p{font-size:1em}
.notes p{gap:10px}
.notes .ts{font-size:13px;width:var(--ts)}
.notes summary{margin-left:calc(var(--ts) + 4px)}
.notes .ts,.notes .at{text-decoration:none}
.notes .ts:hover,.notes .at:hover{text-decoration:underline}
.notes .at{color:var(--link);font-variant-numeric:tabular-nums}
.math,.diagram{text-align:center;overflow-x:auto}
.tex{white-space:nowrap}
.diagram svg{max-width:100%;height:auto}
@media (max-width:600px){main{padding:28px 16px 96px}h1.title{font-size:1.8em}pre{font-size:.92em}
th:not(.nowrap),td:not(.nowrap){min-width:9em}.card.link img{width:96px}}
.pele{--pele-bg:var(--bg);--pele-fg:#16181d;--pele-muted:#565c67;--pele-line:#3d424c;--pele-surface:#f5f6f8;--pele-surface-alt:#eceef2;--pele-border:#c9ced8;--pele-accent:#3446c9;--pele-fg-on-light:#16181d;--pele-fg-on-dark:#e9ebef;--pele-font:-apple-system,system-ui,sans-serif}
`

const peleDarkCSS = `@media (prefers-color-scheme:dark){.pele{--pele-fg:#e9ebef;--pele-muted:#9ea4af;--pele-line:#c0c5ce;--pele-surface:#23272e;--pele-surface-alt:#2b3038;--pele-border:#3a404a;--pele-accent:#8a97ff}}`

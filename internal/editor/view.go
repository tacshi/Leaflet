package editor

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
	"leaflet/locales"
)

const blinkPeriod = 530 * time.Millisecond

func (e *Editor) View(c *ui.Context) ui.Element {
	pal := theme.Of(c)
	e.pal = pal
	e.services = c.Services()
	root := ui.Column(c.Key("page-editor")).Bind(&e.handle).Label(locales.EditorPage()).Cursor(ui.CursorText).FillWidth().FocusRing(false)
	if !e.ReadOnly {
		root.HandleTextInput(e).Role(ui.RoleTextField)
	} else {
		root.Focusable()
	}
	root.HandleInput(e.HandleInput)
	e.focused = root.Focused()
	root.Draw(func(_ *ui.Painter, r ui.Rect) { e.root = r })
	root.PopoverMenu(func(m *ui.Menu) {
		some := !e.Collapsed() || e.blockSelected()
		if m.Item(locales.EditorCut()).Disabled(!some || e.ReadOnly).Chosen() {
			e.command("cut")
		}
		if m.Item(locales.CommonCopy()).Disabled(!some).Chosen() {
			e.command("copy")
		}
		if m.Item(locales.EditorPaste()).Disabled(e.ReadOnly).Chosen() {
			e.command("paste")
		}
		block := e.menuBlock != "" && e.node(e.menuBlock) != nil
		if e.colored() || block {
			m.Separator()
		}
		if e.colored() && m.Item(locales.EditorRemoveColor()).Chosen() {
			e.SetColor("")
			e.SetHighlight("")
		}
		if block {
			if m.Item(locales.EditorCopyBlockLink()).Chosen() {
				e.services.WriteClipboard(e.Host.BlockLink(e.menuBlock))
				c.Toast(locales.EditorCopiedBlockLink())
			}
			if label := mediaEdit(e.node(e.menuBlock)); label != "" && !e.ReadOnly && m.Item(label).Chosen() {
				e.Host.EditBlock(e.menuBlock)
			}
			switch n := e.node(e.menuBlock); n.Type {
			case "table":
				if !e.ReadOnly && m.Item(locales.EditorTableSimpleLines()).Checked(doc.TableStyle(n) == doc.TableLines).Chosen() {
					e.ToggleTableLines(n.ID)
				}
			case "video":
				e.Host.VideoMenu(m, n)
			case "file":
				e.Host.FileMenu(c, m, n)
			}
			if label := mediaLink(e.linkAtPos(e.menuAt)); label != "" && !e.ReadOnly && m.Item(label).Chosen() {
				e.LinkToMedia(e.menuAt)
			}
		}
	})
	e.reshape()
	clear(e.chips)
	clear(e.laid)
	rb := root.Bounds()
	e.laidLeft, e.laidTop = rb.X, rb.Y
	e.building = true
	root.Children(func() {
		e.blocks(c, e.Content.Children, pal)
	})
	e.building, e.order = false, nil
	e.forgetUnbuilt()
	e.reveal = ""
	e.overlays(c, pal)
	return root
}

type shapeEntry struct {
	n       *doc.Node
	id, typ string
	depth   int
	level   int
	folded  bool
}

type shaped struct {
	entries []shapeEntry
	hid     map[string]bool
	order   map[string]int
	depths  map[string]int
	at      uint64
}

func entryOf(n *doc.Node, depth int) shapeEntry {
	en := shapeEntry{n: n, id: n.ID, typ: n.Type, depth: depth}
	if n.Type == "heading" || n.Type == "toggle_list" {
		en.level, en.folded = headingLevel(n), n.Bool("collapsed")
	}
	return en
}

func (e *Editor) reshape() {
	s := &e.shaped
	i := 0
	var same func([]*doc.Node, int) bool
	same = func(nodes []*doc.Node, depth int) bool {
		for _, n := range nodes {
			if i >= len(s.entries) || s.entries[i] != entryOf(n, depth) {
				return false
			}
			i++
			if !same(n.Children, depth+1) {
				return false
			}
		}
		return true
	}
	if s.hid == nil || !same(e.Content.Children, 0) || i != len(s.entries) {
		s.entries = s.entries[:0]
		var walk func([]*doc.Node, int)
		walk = func(nodes []*doc.Node, depth int) {
			for _, n := range nodes {
				s.entries = append(s.entries, entryOf(n, depth))
				walk(n.Children, depth+1)
			}
		}
		walk(e.Content.Children, 0)
		s.hid = e.hidden()
		s.order, s.depths = unitOrder(e.walkUnits(s.hid)), e.blockDepths()
	}
	s.at = e.gen
	e.hid, e.order, e.depths, e.hidAt = s.hid, s.order, s.depths, e.gen
}

func (e *Editor) HasBlock(id string) bool {
	if s := &e.shaped; s.depths != nil && s.at == e.gen {
		_, ok := s.depths[id]
		return ok
	}
	return e.node(id) != nil
}

func (e *Editor) forgetUnbuilt() {
	for id := range e.rel {
		if _, ok := e.laid[id]; !ok {
			delete(e.rel, id)
		}
	}
	for id := range e.layouts {
		if _, ok := e.laid[id]; !ok {
			delete(e.layouts, id)
		}
	}
	for id := range e.looks {
		if _, ok := e.laid[id]; !ok {
			delete(e.looks, id)
		}
	}
}

func (e *Editor) blocks(c *ui.Context, nodes []*doc.Node, pal *theme.Palette) {
	number := 0
	for _, n := range nodes {
		if e.hid[n.ID] {
			continue
		}
		if n.Type == "numbered_list" {
			number++
		} else {
			number = 0
		}
		if n.IsText() {
			e.textBlock(c, n, number, pal)
		} else {
			e.atomicBlock(c, n, pal)
		}
		if n.Type != "table" && !collapsed(n) && len(n.Children) > 0 {
			e.blocks(c, n.Children, pal)
		}
	}
}

func (e *Editor) inSelection(n *doc.Node) (int, int, bool) {
	if e.Collapsed() {
		return 0, 0, false
	}
	a, b := e.ordered()
	i, ia, ib := e.index(n.ID), e.index(a.ID), e.index(b.ID)
	if i < ia || i > ib {
		return 0, 0, false
	}
	from, to := 0, textLen(n)
	if i == ia {
		from = a.Off
	}
	if i == ib {
		to = b.Off
	}
	if i == ib && i != ia && to == 0 && n.IsText() {
		return 0, 0, false
	}
	return from, to, true
}

func (l *blockLayout) placeholderSpan(n *doc.Node, only bool, pal *theme.Palette) ui.Span {
	return ui.Span{Text: placeholder(n, only), Font: l.font.Family, Size: l.font.Size,
		Weight: l.font.Weight, Italic: l.font.Italic, Color: pal.Placeholder}
}

func placeholder(n *doc.Node, only bool) string {
	switch n.Type {
	case "heading":
		return locales.EditorPhHeading(n.Int("level", 1))
	case "bulleted_list", "numbered_list":
		return locales.EditorPhList()
	case "todo_list":
		return locales.EditorPhTodo()
	case "quote":
		return locales.EditorPhQuote()
	case "code":
		return locales.EditorPhCode()
	case "callout":
		return locales.EditorPhCallout()
	case "toggle_list":
		return locales.EditorPhToggle()
	}
	if only {
		return locales.EditorPhFirst()
	}
	return locales.EditorPhEmpty()
}

func (e *Editor) textBlock(c *ui.Context, n *doc.Node, number int, pal *theme.Palette) {
	l := e.layout(n, pal)
	depth := e.depth(n.ID)
	box := ui.Box(c.Key(n.ID)).Height(l.h).FillWidth()
	e.laid[n.ID] = box.Bounds()
	tinted := e.Tinted[n.ID]
	plain := e.lookOf(n).plain
	empty := plain == ""
	isFocus := e.focus.ID == n.ID
	only := len(e.Content.Children) == 1 && len(n.Children) == 0
	showPlaceholder := empty && !e.ReadOnly && ((isFocus && e.focused) || only) && !e.marked
	selFrom, selTo, selected := e.inSelection(n)
	focused := e.focused
	var caret ui.TextCaretPosition
	if isFocus {
		caret = e.caretPosition(n, e.focus)
	}
	marked, mStart, mEnd := e.marked && isFocus, e.markStart, e.markEnd
	blink := e.blink
	collapsed := e.Collapsed()
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		e.place(n.ID, r)
		ox, oy := r.X+l.x, r.Y+l.y
		if tinted {
			p.Fill(ui.Rect{X: r.X - 8, Y: r.Y, W: r.W + 16, H: r.H}, pal.AgentSection, 6)
		}
		first := l.layout.Caret(0)
		mx := r.X + float32(depth)*indentStep
		switch n.Type {
		case "bulleted_list":
			cy := oy + first.Y + first.H/2
			s := float32(5.5)
			switch depth % 3 {
			case 0:
				p.Fill(ui.Rect{X: mx + 9, Y: cy - s/2, W: s, H: s}, pal.Text, s/2)
			case 1:
				p.Stroke(ui.Rect{X: mx + 9, Y: cy - s/2, W: s, H: s}, pal.Text, s/2, 1.2)
			default:
				p.Fill(ui.Rect{X: mx + 9, Y: cy - s/2, W: s, H: s}, pal.Text, 1)
			}
		case "numbered_list":
			label := ui.Span{Text: fmt.Sprintf("%d.", number), Font: l.font.Family, Size: l.font.Size, Color: pal.TextMuted, Features: "tnum"}
			w, h := p.MeasureText(0, label)
			p.RichText(mx+markerWidth(n)-w-6, oy+first.Y+(first.H-h)/2, 0, label)
		case "todo_list":
			cy := oy + first.Y + first.H/2
			box := ui.Rect{X: mx + 3, Y: cy - 8, W: 16, H: 16}
			if n.Bool("checked") {
				p.Fill(box, pal.Accent, 4)
				p.Icon(theme.Icon("check"), ui.Rect{X: box.X + 2, Y: box.Y + 2, W: 12, H: 12}, pal.OnAccent)
			} else {
				p.Stroke(box, pal.TextMuted, 4, 1.4)
			}
		case "quote":
			p.Fill(ui.Rect{X: mx + 2, Y: r.Y + 4, W: 3, H: r.H - 8}, pal.AccentSoftBorder, 1.5)
		case "code":
			p.Fill(ui.Rect{X: mx, Y: r.Y + codeMargin, W: r.X + r.W - mx, H: r.H - 2*codeMargin}, pal.Code, 8)
		case "callout":
			bg, border, fg, icon := CalloutLook(n.Str("tone"), pal)
			card := ui.Rect{X: mx, Y: r.Y + calloutMargin, W: r.X + r.W - mx, H: r.H - 2*calloutMargin}
			p.Fill(card, bg, 8)
			p.Stroke(card, border, 8, 1)
			cy := oy + first.Y + first.H/2
			p.Icon(theme.Icon(icon), ui.Rect{X: mx + 14, Y: cy - 9, W: 18, H: 18}, fg)
		case "toggle_list":
			cy := oy + first.Y + first.H/2
			icon := "chevron-down"
			if n.Bool("collapsed") {
				icon = "chevron-right"
			}
			p.Icon(theme.Icon(icon), ui.Rect{X: mx + 4, Y: cy - 8, W: 16, H: 16}, pal.TextMuted)
		}
		if selected {
			a, b := utf16Off(n, selFrom), utf16Off(n, selTo)
			if a == b || empty {
				p.Fill(ui.Rect{X: ox, Y: oy + first.Y, W: 6, H: first.H}, pal.Selection, 0)
			}
			for _, s := range l.layout.SelectionRects(ui.TextInputRange{Start: a, End: b}) {
				s.X += ox
				s.Y += oy
				p.Fill(s, pal.Selection, 2)
			}
		}
		if showPlaceholder {
			hint := l.placeholderSpan(n, only, pal)
			_, h := p.MeasureText(r.W-l.x, hint)
			p.RichText(ox, oy+first.Y+(first.H-h)/2, r.W-l.x, hint)
		}
		p.TextLayout(l.layout, ox, oy, pal.Text)
		if len(l.maths) > 0 {
			for _, o := range l.layout.Objects() {
				if m, ok := l.maths[o.Index]; ok {
					paintMath(p, m, ox+o.Rect.X, oy+o.Rect.Y+m.formula.Ascent)
				}
			}
		}
		if marked {
			a, b := utf16Off(n, mStart), utf16Off(n, mEnd)
			for _, s := range l.layout.SelectionRects(ui.TextInputRange{Start: a, End: b}) {
				p.Fill(ui.Rect{X: ox + s.X, Y: oy + s.Y + s.H - 2, W: s.W, H: 1.5}, pal.Accent, 0)
			}
		}
		if focused && isFocus && collapsed {
			since := p.Now().Sub(blink)
			if since < 0 || (since/blinkPeriod)%2 == 0 {
				cr := textCaret(l.layout, caret)
				p.Fill(ui.Rect{X: ox + cr.X - 0.5, Y: oy + cr.Y, W: 2, H: cr.H}, pal.Accent, 1)
			}
			if since >= 0 {
				p.After(blinkPeriod - since%blinkPeriod)
			}
		}
	})
	hovered := box.Hovered()
	box.Children(func() {
		if e.reveal == n.ID {
			if isFocus {
				cr := textCaret(l.layout, caret)
				revealSpan(c, l.y+cr.Y-revealAbove, cr.H+revealAbove)
			} else {
				revealSpan(c, 0, l.h)
			}
		}
		if n.Type == "code" {
			e.codeBarView(c, n, float32(depth)*indentStep, hovered || isFocus && focused, pal)
		}
		if n.Type == "todo_list" || n.Type == "toggle_list" {
			first := l.layout.Caret(0)
			label := plain
			if empty {
				label = placeholder(n, only)
			}
			e.markerControl(c, n, label, float32(depth)*indentStep, l.y+first.Y+first.H/2)
		}
		if n.Type == "heading" {
			first := l.layout.Caret(0)
			e.headingGutter(c, n, l.y+first.Y+first.H/2-11, hovered, pal)
		}
		if n.Type == "todo_list" {
			end := l.layout.Caret(utf16Off(n, textLen(n)))
			x := end.X
			if empty {
				x, _ = c.MeasureText(0, l.placeholderSpan(n, only, pal))
			}
			e.dueChip(c, n, l.x+x+8, l.y+end.Y+(end.H-20)/2, hovered || isFocus && focused, pal)
		}
		if count := e.Host.CommentCount(n.ID); count > 0 {
			e.commentBadge(c, n.ID, count, l.y, pal)
		}
	})
}

const peekGrace = 250 * time.Millisecond

func (e *Editor) commentBadge(c *ui.Context, id string, count int, top float32, pal *theme.Palette) {
	b := ui.ButtonBase(c.Key("comments:"+id)).Absolute().Top(top).Right(-52).Padding(2, 7).Radius(999).
		Gap(4).Background(pal.WarnBg).Border(1, pal.WarnBorder).TextColor(pal.WarnText).Cursor(ui.CursorPointer).
		Label(locales.EditorCommentCount(count))
	b.Draw(func(_ *ui.Painter, r ui.Rect) { e.chips["comments:"+id] = r })
	hovered := b.Hovered()
	if hovered {
		b.Background(pal.WarnBorder)
	}
	if !hovered && e.peekShut == id {
		e.peekShut = ""
	}
	switch over := hovered && e.peekShut != id || e.peek == id && e.peekOver; {
	case over:
		e.peek, e.peekLeft = id, time.Time{}
	case e.peek != id:
	case e.peekLeft.IsZero():
		e.peekLeft = time.Now()
		c.After(peekGrace)
	case time.Since(e.peekLeft) >= peekGrace:
		e.peek, e.peekOver = "", false
	default:
		c.After(peekGrace - time.Since(e.peekLeft))
	}
	if e.peek == id {
		ui.Overlay(c, func() {
			panel := ui.Column(c.Key("comment-peek")).AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(6, 0, 0).
				Width(300).MaxHeight(340).Padding(12).Gap(12).Radius(10).Background(pal.Surface).Border(1, pal.Border).
				Shadow(0, 10, 30, 0, pal.Shadow)
			e.peekOver = panel.Hovered()
			panel.Children(func() { e.Host.CommentPreview(c, id) })
		})
	}
	b.Children(func() {
		ui.Icon(c, theme.Icon("message-square")).FontSize(12)
		ui.Textf(c, "%d", count).FontSize(12).Bold()
	})
	if b.Clicked() {
		e.peek, e.peekOver, e.peekShut = "", false, id
		e.Host.OpenComments(id)
	}
}

func (e *Editor) atomicBlock(c *ui.Context, n *doc.Node, pal *theme.Palette) {
	_, _, inSel := e.inSelection(n)
	selected := (e.focus.ID == n.ID && e.Collapsed() && e.focused) || inSel
	depth := e.depth(n.ID)
	wrap := ui.Column(c.Key(n.ID)).FillWidth().Padding(6, 0).PaddingStart(float32(depth) * indentStep).Cursor(ui.CursorDefault)
	e.laid[n.ID] = wrap.Bounds()
	if e.reveal == n.ID {
		wrap.ScrollIntoView()
	}
	tinted := e.Tinted[n.ID]
	wrap.Draw(func(p *ui.Painter, r ui.Rect) {
		e.place(n.ID, r)
		if tinted {
			p.Fill(ui.Rect{X: r.X - 8, Y: r.Y, W: r.W + 16, H: r.H}, pal.AgentSection, 6)
		}
	})
	if selected {
		wrap.DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Stroke(ui.Rect{X: r.X - 4, Y: r.Y + 2, W: r.W + 8, H: r.H - 4}, pal.Accent, 8, 2)
		})
	}
	wrap.Children(func() {
		switch n.Type {
		case "divider":
			ui.Box(c).Height(20).FillWidth().Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2, W: r.W, H: 1}, pal.Border, 0)
			})
		case "image":
			e.imageBlock(c, n, pal)
		case "table":
			e.tableBlock(c, n, pal)
		case "chart":
			e.chartBlock(c, n, pal)
		case "embed", "math_equation", "diagram":
			e.Host.Embed(c, n, e.width-float32(depth)*indentStep)
		case "video":
			e.Host.Video(c, n, e.width-float32(depth)*indentStep)
		case "link_preview":
			e.Host.Card(c, n)
		case "card":
			e.Host.FactCard(c, n, e.width-float32(depth)*indentStep)
		case "map":
			e.Host.Map(c, n, e.width-float32(depth)*indentStep)
		case "file":
			e.Host.File(c, n, e.width-float32(depth)*indentStep)
		case "recording":
			e.Host.Recording(c, n)
		case "subpage":
			e.subpageBlock(c, n, pal)
		default:
			ui.Text(c, locales.EditorUnsupported(n.Type)).TextColor(pal.TextMuted)
		}
		if count := e.Host.CommentCount(n.ID); count > 0 {
			e.commentBadge(c, n.ID, count, 8, pal)
		}
	})
}

func (e *Editor) markerControl(c *ui.Context, n *doc.Node, label string, left, middle float32) {
	m := ui.ButtonBase(c.Key("marker")).Absolute().Left(left+3).Top(middle-8).Size(16, 16).Label(label).IgnoreInput(true)
	if n.Type == "todo_list" {
		m.Role(ui.RoleCheckBox).Checked(n.Bool("checked")).Disabled(e.ReadOnly)
	} else {
		m.Role(ui.RoleDisclosure).Expanded(!collapsed(n))
	}
	if m.Clicked() {
		if n.Type == "todo_list" {
			e.ToggleChecked(n.ID)
		} else {
			e.ToggleCollapsed(n.ID)
		}
	}
}

func textCaret(l *ui.TextLayout, at ui.TextCaretPosition) ui.Rect {
	cr := l.CaretAt(at)
	for _, line := range l.Lines() {
		if line.Rect.Y == cr.Y && line.Ascent+line.Descent > 0 {
			cr.Y, cr.H = line.Baseline-line.Ascent, line.Ascent+line.Descent
			break
		}
	}
	return cr
}

func mediaEdit(n *doc.Node) string {
	switch {
	case n.Type == "image" && n.Str("file_id") != "":
		return locales.EditorReplaceImage()
	case n.Type == "image" || n.Type == "video":
		return locales.EditorEditMediaLink()
	case n.Type == "card":
		return locales.EditorEditCard()
	case n.Type == "map":
		return locales.EditorEditMap()
	}
	return ""
}

func mediaLink(href string) string {
	if _, ok := doc.ParseVideoURL(href); ok {
		return locales.EditorShowAsVideo()
	}
	if doc.ImageLink(href) {
		return locales.EditorShowAsImage()
	}
	return ""
}

func (e *Editor) imageBlock(c *ui.Context, n *doc.Node, pal *theme.Palette) {
	pic, video, failed := e.Host.Image(c, n)
	if pic == nil {
		label := locales.EditorLoadingImage()
		if failed {
			label = locales.EditorImageFailed()
		}
		ui.Row(c).Height(160).FillWidth().Center().Radius(8).Background(pal.Ground).Border(1, pal.Divider).Children(func() {
			ui.Icon(c, theme.Icon("image")).TextColor(pal.TextMuted)
			ui.Text(c, label).TextColor(pal.TextMuted).Margin(0, 0, 0, 8)
		})
		return
	}
	w, h := ui.ImageSize(pic)
	maxW := e.width - float32(e.depth(n.ID))*indentStep
	dw := min(w, maxW)
	dh := dw * h / max(w, 1)
	if mw := n.Int("width", 0); mw > 0 && float32(mw) < dw {
		dw, dh = float32(mw), float32(mw)*h/max(w, 1)
	}
	row := ui.Row(c).FillWidth()
	if n.Str("align") != "left" {
		row.Justify(ui.Center)
	}
	row.Children(func() {
		if video != nil {
			ui.Video(c.Key("video"), video).Size(dw, dh).Fit(ui.Contain).Radius(6).Label(n.Str("alt"))
			return
		}
		ui.Image(c.Key("image"), pic).Size(dw, dh).Fit(ui.Contain).Radius(6).Label(n.Str("alt"))
	})
}

func (e *Editor) subpageBlock(c *ui.Context, n *doc.Node, pal *theme.Palette) {
	id := n.Str("page_id")
	title := e.Host.PageTitle(id)
	card := ui.ButtonBase(c.Key("sub:"+n.ID)).Gap(10).Padding(9, 12).Radius(8).Border(1, pal.Divider).
		Background(pal.Surface).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	if card.Hovered() {
		card.Background(pal.Hover.Over(pal.Surface))
	}
	card.Children(func() {
		ui.Icon(c, theme.Icon("file-text")).TextColor(pal.Icon).FontSize(16)
		if title == "" {
			ui.Text(c, locales.EditorPageNotFound()).TextColor(pal.TextMuted)
		} else {
			ui.Text(c, title).FontWeight(600).TextColor(pal.Text)
		}
		ui.Spacer(c)
		ui.Icon(c, theme.Icon("chevron-right")).TextColor(pal.TextMuted).FontSize(14)
	})
	if card.Clicked() && title != "" {
		e.Host.OpenPage(id)
	}
}

func (e *Editor) overlays(c *ui.Context, pal *theme.Palette) {
	if e.trigger != nil {
		t := *e.trigger
		e.findMenuItems()
		if cr, ok := e.caretRect(Pos{t.ID, t.Off}); ok {
			e.menu(c, cr, pal)
		}
		return
	}
	if e.linkOpen {
		a, _ := e.ordered()
		if cr, ok := e.caretRect(a); ok {
			e.linkEditor(c, cr, pal)
		}
		return
	}
	if !e.Collapsed() && (e.focused || e.colorOpen || e.bar.FocusWithin(c)) && !e.dragging && !e.ReadOnly {
		a, _ := e.ordered()
		if n := e.node(a.ID); n != nil && n.IsText() {
			if cr, ok := e.caretRect(a); ok {
				e.toolbar(c, cr, pal)
				return
			}
		}
	}
	e.colorOpen = false
}

type menuChoice struct {
	trigger Trigger
	key     string
}

func (e *Editor) findMenuItems() {
	t := *e.trigger
	if t.Kind == '/' {
		e.menuItems = e.Host.SlashItems(t.Query)
	} else {
		e.menuItems = e.Host.MentionItems(t.Query)
	}
	e.menuFor = t
	if e.menuIndex >= len(e.menuItems) {
		e.menuIndex = 0
	}
}

func (e *Editor) menu(c *ui.Context, at ui.Rect, pal *theme.Palette) {
	_, wh := c.Size()
	ui.Overlay(c, func() {
		panel := ui.Column(c.Key("block-menu")).Absolute().Left(at.X-6).Width(300).Padding(6).Gap(1).
			Radius(10).Background(pal.Surface).Border(1, pal.Border).Shadow(0, 10, 30, 0, pal.Shadow)
		h := float32(min(len(e.menuItems), 9))*34 + 16
		if at.Y+at.H+6+h > wh-revealMargin {
			panel.Top(max(at.Y-6-h, 8))
		} else {
			panel.Top(at.Y + at.H + 6)
		}
		if panel.PressedOutside() {
			e.trigger = nil
		}
		panel.Children(func() {
			if len(e.menuItems) == 0 {
				ui.Text(c, locales.EditorNoMatches()).TextColor(pal.TextMuted).Padding(8, 10)
				return
			}
			ui.Scroll(c).MaxHeight(320).Children(func() {
				group := ""
				for i, item := range e.menuItems {
					if item.Group != "" && item.Group != group {
						group = item.Group
						ui.Text(c, group).FontSize(11).FontWeight(600).TextColor(pal.TextMuted).Padding(8, 10, 4)
					}
					row := ui.ButtonBase(c.Key("item:"+item.Key)).Gap(10).Padding(6, 10).Radius(6).AlignItems(ui.Center).KeepFocus()
					if i == e.menuIndex {
						row.Background(pal.NavSelected)
						if at := (menuChoice{e.menuFor, item.Key}); e.menuShown != at {
							e.menuShown = at
							row.ScrollIntoView()
						}
					} else if row.Hovered() {
						row.Background(pal.Hover)
					}
					row.Children(func() {
						if item.Icon != "" {
							ui.Box(c).Size(26, 26).Center().Radius(6).Background(pal.Ground).Border(1, pal.Divider).Children(func() {
								ui.Icon(c, theme.Icon(item.Icon)).FontSize(14).TextColor(pal.Icon)
							})
						}
						ui.Column(c).Grow(1).Children(func() {
							ui.Text(c, item.Label).TextColor(pal.Text).SingleLine()
							if item.Hint != "" {
								ui.Text(c, item.Hint).FontSize(12).TextColor(pal.TextMuted).SingleLine()
							}
						})
					})
					if row.Clicked() {
						t := *e.trigger
						e.trigger = nil
						e.Host.Pick(t, item)
					}
				}
			})
		})
	})
}

func (e *Editor) toolbar(c *ui.Context, at ui.Rect, pal *theme.Palette) {
	ui.Overlay(c, func() {
		t := c.Theme()
		panel := ui.Row(c.Key("selection-toolbar")).Bind(&e.bar).Absolute().Left(max(at.X-8, 8)).Top(max(at.Y-50, 8)).
			Radius(t.Radius+2).Background(t.Background).Border(1, t.Border).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18))
		panel.Children(func() {
			ui.Toolbar(c, func() {
				toggle := func(icon, label string, on bool, fn func()) {
					v := on
					tg := ui.Toggle(c.Key(icon), &v, "").Label(label).Tooltip(label).KeepFocus()
					tg.Children(func() { ui.Icon(c, theme.Icon(icon)).FontSize(15) })
					if tg.Changed() {
						fn()
					}
				}
				copied := time.Since(e.plainCopiedAt) < 1500*time.Millisecond
				icon, label := "clipboard-type", locales.EditorCopyPlainText()
				if copied {
					icon, label = "check", locales.CommonCopied()
				}
				plain := ui.Button(c.Key("copy-plain"), "").Label(label).Tooltip(label).KeepFocus()
				plain.Children(func() { ui.Icon(c, theme.Icon(icon)).FontSize(15) })
				if copied {
					wait := 1500*time.Millisecond - time.Since(e.plainCopiedAt)
					plain.Draw(func(p *ui.Painter, _ ui.Rect) { p.After(wait) })
				}
				if plain.Clicked() {
					e.CopyPlainText()
					e.plainCopiedAt = time.Now()
				}
				if !e.inCode() {
					ui.Divider(c.Key("formats"))
					toggle("bold", locales.EditorBold(), e.Has(func(a doc.Attrs) bool { return a.Bold }), e.ToggleBold)
					toggle("italic", locales.EditorItalic(), e.Has(func(a doc.Attrs) bool { return a.Italic }), e.ToggleItalic)
					toggle("code", locales.EditorInlineCode(), e.Has(func(a doc.Attrs) bool { return a.Code }), e.ToggleCode)
					toggle("sigma", locales.EditorInlineMath(), e.Has(func(a doc.Attrs) bool { return a.Math }), e.ToggleMath)
					toggle("link", locales.EditorLink(), e.LinkAt() != "", func() { e.linkDraft, e.linkOpen = e.LinkAt(), true })
					e.colorButton(c, pal)
				}
				ui.Divider(c.Key("actions"))
				comment := ui.Button(c.Key("comment"), "").Label(locales.CommonComment()).Tooltip(locales.CommonComment()).KeepFocus()
				comment.Children(func() { ui.Icon(c, theme.Icon("message-square")).FontSize(15) })
				if comment.Clicked() {
					id, quote := e.SelectedText()
					e.Host.Comment(id, quote)
				}
				action := func(icon, label string, fn func()) {
					b := ui.Button(c.Key(icon), "").Label(label).KeepFocus()
					b.Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, theme.Icon(icon)).FontSize(14)
							ui.Text(c, label)
						})
					})
					if b.Clicked() {
						fn()
					}
				}
				action("sparkles", locales.EditorAskAgent(), func() {
					id, quote := e.SelectedText()
					e.Host.AskAgent(id, quote)
				})
			}).Label(locales.EditorFormat())
		})
	})
}

func (e *Editor) linkEditor(c *ui.Context, at ui.Rect, pal *theme.Palette) {
	ui.Overlay(c, func() {
		panel := ui.Row(c.Key("link-editor")).Absolute().Left(max(at.X-8, 8)).Top(at.Y+at.H+8).Width(340).Padding(6).Gap(6).
			Radius(10).Background(pal.Surface).Border(1, pal.Border).Shadow(0, 10, 30, 0, pal.Shadow).AlignItems(ui.Center)
		if panel.PressedOutside() || panel.OverlayShortcut(0, ui.KeyEscape) {
			e.linkOpen = false
			e.Focus()
		}
		panel.Children(func() {
			ui.Icon(c, theme.Icon("link")).TextColor(pal.TextMuted).Margin(0, 2, 0, 6)
			in := ui.TextInputBase(c.Key("link-url"), &e.linkDraft).Placeholder(locales.EditorPasteLink()).Grow(1).AutoFocus()
			href, ok := doc.LinkHref(e.linkDraft)
			apply := func() {
				e.SetLink(href)
				e.linkOpen = false
				e.Focus()
			}
			if in.Submitted() && ok {
				apply()
			}
			if ui.PrimaryButton(c.Key("apply"), locales.EditorLink()).Disabled(!ok).Clicked() && ok {
				apply()
			}
			if e.LinkAt() != "" && ui.Button(c.Key("remove"), locales.CommonRemove()).Clicked() {
				e.SetLink("")
				e.linkOpen = false
				e.Focus()
			}
		})
	})
}

const revealMargin = 80

const revealAbove = 8

func revealSpan(c *ui.Context, top, h float32) {
	ui.Box(c.Key("reveal")).Absolute().Left(0).Top(top).Width(1).Height(h + revealMargin).ScrollIntoView()
}

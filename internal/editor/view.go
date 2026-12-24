package editor

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
	"leaflet/locales"
)

const blinkPeriod = 530 * time.Millisecond

// blockEls are the elements a block's row keeps, which handlers read the
// geometry of (Bounds) and effects scroll into view.
type blockEls struct {
	box    ui.Element
	reveal ui.Element
	rev    *ui.Signal[uint64]
}

// palette is the palette the view last showed, for Draw callbacks and
// handlers, which follow no signal.
func (e *Editor) palette() *theme.Palette {
	if e.pal != nil {
		return e.pal
	}
	return theme.For(false)
}

// View makes the editor. It runs once: the blocks follow the editor's
// signals (revSig for the document and the selection, focusSig, and the
// signals of its popovers), and paint from its plain state as they repaint.
func (e *Editor) View() ui.Element {
	c := ui.Current()
	e.ctx = c
	ui.Effect(func() { e.pal = theme.Of() })
	root := ui.Column().Key("page-editor").Ref(&e.rootEl).Label(locales.EditorPage()).
		Style(style.Cursor(style.CursorText), style.Width(style.Fill)).FocusRing(false)
	root.TextInputClient(editorClient{e}).Role(ui.RoleTextField)
	root.OnKey(func(ev ui.KeyEvent) bool { return e.key(ev) })
	root.OnPointer(e.handlePointer)
	root.OnFocus(func(in bool) {
		e.focused = in
		e.focusSig.Set(in)
		e.blink = e.now()
		e.touchRange(e.anchor, e.focus)
		e.syncOverlay()
	})
	overlaySel := ui.NewSelector(e.overlayBlockSig)
	root.Draw(func(_ *ui.Painter, r ui.Rect) {
		e.root = r
		e.laidLeft, e.laidTop = r.X, r.Y
	})
	root.OnMenuPress(func(at ui.Point) {
		e.menuPressed = true
		e.menuBlock, e.menuAt = "", Pos{}
		if p, _, ok := e.hit(at.X, at.Y); ok {
			e.menuBlock, e.menuAt = p.ID, p
		}
	})
	root.PopoverMenu(e.contextMenu)
	ui.Watch(e.toolbarShown, func(shown, _ bool) {
		if !shown && e.colorOpenSig.Peek() {
			e.colorOpenSig.Set(false)
		}
	})
	ui.Watch(func() uint64 { return e.revealSig.Get() }, func(_, _ uint64) {
		id := e.reveal
		e.reveal = ""
		if id == "" {
			return
		}
		if b := e.els[id]; b != nil {
			if b.reveal.Valid() {
				b.reveal.ScrollIntoView(ui.ScrollIntoViewOptions{})
			} else if b.box.Valid() {
				b.box.ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
		}
	})
	root.Children(func() {
		ui.For(e.blocksSig, func(b blockItem) string { return b.id + "|" + b.typ }, func(b blockItem) {
			n := e.viewNode(b.id)
			if n == nil {
				return
			}
			if n.IsText() {
				e.textBlock(b.id, b.typ, overlaySel)
			} else {
				e.atomicBlock(b.id, b.typ)
			}
		})
	})
	return root
}

func (e *Editor) rootRect() ui.Rect {
	if e.rootEl.Valid() {
		if r := e.rootEl.Bounds(); r.W > 0 || r.H > 0 {
			return r
		}
	}
	return e.root
}

func (e *Editor) contextMenu(m *ui.Menu) {
	if e.menuPressed {
		e.menuPressed = false
	} else {
		e.menuBlock, e.menuAt = e.focus.ID, e.focus
	}
	some := !e.Collapsed() || e.blockSelected()
	m.Item(locales.EditorCut()).Disabled(!some || e.ReadOnly).OnClick(func() { e.command("cut") })
	m.Item(locales.CommonCopy()).Disabled(!some).OnClick(func() { e.command("copy") })
	m.Item(locales.EditorPaste()).Disabled(e.ReadOnly).OnClick(func() { e.command("paste") })
	block := e.menuBlock != "" && e.node(e.menuBlock) != nil
	if e.colored() || block {
		m.Separator()
	}
	if e.colored() {
		m.Item(locales.EditorRemoveColor()).OnClick(func() {
			e.SetColor("")
			e.SetHighlight("")
		})
	}
	if !block {
		return
	}
	id, at := e.menuBlock, e.menuAt
	m.Item(locales.EditorCopyBlockLink()).OnClick(func() {
		e.writeClipboard(e.Host.BlockLink(id))
		if e.ctx != nil {
			e.ctx.Toast(locales.EditorCopiedBlockLink())
		}
	})
	if label := mediaEdit(e.node(id)); label != "" && !e.ReadOnly {
		m.Item(label).OnClick(func() { e.Host.EditBlock(id) })
	}
	switch n := e.node(id); n.Type {
	case "table":
		if !e.ReadOnly {
			m.Item(locales.EditorTableSimpleLines()).Checked(doc.TableStyle(n) == doc.TableLines).OnClick(func() {
				e.ToggleTableLines(id)
			})
		}
	case "video":
		e.Host.VideoMenu(m, n)
	case "file":
		e.Host.FileMenu(m, n)
	}
	if label := mediaLink(e.linkAtPos(at)); label != "" && !e.ReadOnly {
		m.Item(label).OnClick(func() { e.LinkToMedia(at) })
	}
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
	nodes   map[string]*doc.Node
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

func (e *Editor) reshape() bool {
	s := &e.shaped
	i := 0
	var same func([]*doc.Node, int) bool
	same = func(nodes []*doc.Node, depth int) bool {
		for _, n := range nodes {
			if i >= len(s.entries) || s.entries[i] != entryOf(n, depth) {
				return false
			}
			i++
			if n.Type != "table" && !same(n.Children, depth+1) {
				return false
			}
		}
		return true
	}
	changed := false
	if s.hid == nil || !same(e.Content.Children, 0) || i != len(s.entries) {
		changed = true
		s.entries = s.entries[:0]
		if s.nodes == nil {
			s.nodes = map[string]*doc.Node{}
		}
		clear(s.nodes)
		var walk func([]*doc.Node, int)
		walk = func(nodes []*doc.Node, depth int) {
			for _, n := range nodes {
				s.entries = append(s.entries, entryOf(n, depth))
				s.nodes[n.ID] = n
				if n.Type != "table" {
					walk(n.Children, depth+1)
				}
			}
		}
		walk(e.Content.Children, 0)
		s.hid = e.hidden()
		s.order, s.depths = unitOrder(e.walkUnits(s.hid)), e.blockDepths()
	}
	s.at = e.gen
	e.hid, e.hidAt = s.hid, e.gen
	return changed
}

// syncBlocks sets the blocks the view shows, in order, from the document:
// those no fold hides, with the numbers of numbered lists.
func (e *Editor) syncBlocks() bool {
	if e.Content == nil {
		return false
	}
	changed := e.reshape()
	if !changed && e.blocksSig != nil && len(e.blocksSig.Peek()) > 0 {
		return false
	}
	var items []blockItem
	if e.numbers == nil {
		e.numbers = map[string]int{}
	}
	clear(e.numbers)
	var walk func([]*doc.Node)
	walk = func(nodes []*doc.Node) {
		number := 0
		for _, n := range nodes {
			if e.hid[n.ID] {
				continue
			}
			if n.Type == "numbered_list" {
				number++
				e.numbers[n.ID] = number
			} else {
				number = 0
			}
			items = append(items, blockItem{id: n.ID, typ: n.Type})
			if n.Type != "table" && !collapsed(n) && len(n.Children) > 0 {
				walk(n.Children)
			}
		}
	}
	walk(e.Content.Children)
	if e.blocksSig != nil {
		e.blocksSig.Set(items)
	}
	return changed
}

func (e *Editor) HasBlock(id string) bool {
	if s := &e.shaped; s.depths != nil && s.at == e.gen {
		_, ok := s.depths[id]
		return ok
	}
	return e.node(id) != nil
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
	return ui.Span{Text: placeholder(n, only), Style: style.Of(l.font.attr(), style.TextColor(pal.Placeholder))}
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

// keep registers the elements of a block's row, and forgets them, its
// layout and its look as the row goes.
func (e *Editor) keep(id string) *blockEls {
	b := &blockEls{rev: ui.NewSignal(uint64(0))}
	if e.els == nil {
		e.els = map[string]*blockEls{}
	}
	e.els[id] = b
	ui.OnCleanup(func() {
		if e.els[id] == b {
			delete(e.els, id)
			delete(e.layouts, id)
			delete(e.looks, id)
			delete(e.rel, id)
			delete(e.laid, id)
		}
	})
	return b
}

func (e *Editor) only(n *doc.Node) bool {
	return len(e.Content.Children) == 1 && len(n.Children) == 0
}

func (e *Editor) textBlock(id, typ string, overlaySel *ui.Selector[string]) {
	hovered := ui.NewSignal(false)
	els := e.keep(id)
	track := func() {
		e.revSig.Get()
		els.rev.Get()
	}
	lay := func() *blockLayout {
		track()
		pal := theme.Of()
		theme.FontsChosen()
		n := e.viewNode(id)
		if n == nil || !n.IsText() {
			return nil
		}
		var l *blockLayout
		e.viewing(func() { l = e.layout(n, pal) })
		return l
	}
	box := ui.Box().Key(id).Style(style.Width(style.Fill), style.Height(func() float32 {
		if l := lay(); l != nil {
			return l.h
		}
		return 0
	})).OnHover(func(in bool) { hovered.Set(in) })
	els.box = box
	ui.Effect(func() {
		track()
		theme.Of()
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) { e.viewing(func() { e.paintText(p, id, r) }) })
	box.Children(func() {
		els.reveal = ui.Box().Key("reveal").Style(style.Position(style.Absolute), style.Left(0), style.Width(1),
			style.Top(func() float32 { t, _ := e.revealSpan(id, lay); return t }),
			style.Height(func() float32 { _, h := e.revealSpan(id, lay); return h }))
		depthX := func() float32 {
			track()
			return float32(e.viewDepth(id)) * indentStep
		}
		firstMiddle := func() float32 {
			l := lay()
			if l == nil {
				return 0
			}
			_, fy, fh := l.layout.Caret(0)
			return l.y + fy + fh/2
		}
		active := func() bool {
			track()
			return hovered.Get() || e.focus.ID == id && e.focusSig.Get()
		}
		if typ == "code" {
			e.codeBarView(id, hovered)
		}
		if typ == "todo_list" || typ == "toggle_list" {
			e.markerControl(id, typ, depthX, firstMiddle)
		}
		if typ == "heading" {
			e.headingGutter(id, func() float32 { return firstMiddle() - 11 }, hovered)
		}
		if typ == "todo_list" {
			e.dueChip(id, func() (float32, float32) {
				l := lay()
				n := e.viewNode(id)
				if l == nil || n == nil {
					return 0, 0
				}
				ex, ey, eh := l.layout.Caret(textLen(n))
				if textLen(n) == 0 {
					hint := l.placeholderSpan(n, e.only(n), e.palette())
					ex = ui.ShapeRichText([]ui.Span{hint}, style.Of(), 0).Width
				}
				return l.x + ex + 8, l.y + ey + (eh-20)/2
			}, active)
		}
		e.commentSlot(id, func() float32 {
			if l := lay(); l != nil {
				return l.y
			}
			return 0
		})
		e.textOverlays(id, lay, overlaySel)
	})
}

// revealSpan is the room to scroll into view in a block as the caret or
// the selection moves to it: the caret's line, or the whole block.
func (e *Editor) revealSpan(id string, lay func() *blockLayout) (top, h float32) {
	l := lay()
	if l == nil {
		return 0, 0
	}
	if e.focus.ID == id {
		cr := textCaret(l.layout, e.caretPosition(nil, e.focus))
		return l.y + cr.Y - revealAbove, cr.H + revealAbove + revealMargin
	}
	return 0, l.h + revealMargin
}

func (e *Editor) paintText(p *ui.Painter, id string, r ui.Rect) {
	n := e.viewNode(id)
	if n == nil || !n.IsText() {
		return
	}
	pal := e.palette()
	l := e.layout(n, pal)
	e.place(id, r)
	e.laid[id] = r
	depth := e.depth(id)
	plain := e.lookOf(n).plain
	empty := plain == ""
	isFocus := e.focus.ID == id
	only := e.only(n)
	showPlaceholder := empty && !e.ReadOnly && ((isFocus && e.focused) || only) && !e.marked
	selFrom, selTo, selected := e.inSelection(n)
	ox, oy := r.X+l.x, r.Y+l.y
	if e.Tinted[id] {
		p.Fill(ui.Rect{X: r.X - 8, Y: r.Y, W: r.W + 16, H: r.H}, pal.AgentSection, 6)
	}
	fx, fy, fh := l.layout.Caret(0)
	_ = fx
	mx := r.X + float32(depth)*indentStep
	switch n.Type {
	case "bulleted_list":
		cy := oy + fy + fh/2
		s := float32(5.5)
		switch depth % 3 {
		case 0:
			p.Fill(ui.Rect{X: mx + 9, Y: cy - s/2, W: s, H: s}, pal.Text, s/2)
		case 1:
			p.Border(ui.Rect{X: mx + 9, Y: cy - s/2, W: s, H: s}, pal.Text, 1.2, s/2)
		default:
			p.Fill(ui.Rect{X: mx + 9, Y: cy - s/2, W: s, H: s}, pal.Text, 1)
		}
	case "numbered_list":
		label := []ui.Span{{Text: fmt.Sprintf("%d.", e.numbers[id]), Style: style.Of(style.Font(l.font.family), style.FontSize(l.font.size), style.TextColor(pal.TextMuted), style.FontFeatures("tnum"))}}
		ll := ui.ShapeRichText(label, style.Of(), 0)
		p.TextSpans(ll, label, mx+markerWidth(n)-ll.Width-6, oy+fy+(fh-ll.Height)/2, pal.TextMuted)
	case "todo_list":
		cy := oy + fy + fh/2
		box := ui.Rect{X: mx + 3, Y: cy - 8, W: 16, H: 16}
		if n.Bool("checked") {
			p.Fill(box, pal.Accent, 4)
			p.Icon(theme.Icon("check"), ui.Rect{X: box.X + 2, Y: box.Y + 2, W: 12, H: 12}, pal.OnAccent)
		} else {
			p.Border(box, pal.TextMuted, 1.4, 4)
		}
	case "quote":
		p.Fill(ui.Rect{X: mx + 2, Y: r.Y + 4, W: 3, H: r.H - 8}, pal.AccentSoftBorder, 1.5)
	case "code":
		p.Fill(ui.Rect{X: mx, Y: r.Y + codeMargin, W: r.X + r.W - mx, H: r.H - 2*codeMargin}, pal.Code, 8)
	case "callout":
		bg, border, fg, icon := CalloutLook(n.Str("tone"), pal)
		card := ui.Rect{X: mx, Y: r.Y + calloutMargin, W: r.X + r.W - mx, H: r.H - 2*calloutMargin}
		p.Fill(card, bg, 8)
		p.Border(card, border, 1, 8)
		cy := oy + fy + fh/2
		p.Icon(theme.Icon(icon), ui.Rect{X: mx + 14, Y: cy - 9, W: 18, H: 18}, fg)
	case "toggle_list":
		cy := oy + fy + fh/2
		icon := "chevron-down"
		if n.Bool("collapsed") {
			icon = "chevron-right"
		}
		p.Icon(theme.Icon(icon), ui.Rect{X: mx + 4, Y: cy - 8, W: 16, H: 16}, pal.TextMuted)
	}
	if selected {
		if selFrom == selTo || empty {
			p.Fill(ui.Rect{X: ox, Y: oy + fy, W: 6, H: fh}, pal.Selection, 0)
		}
		for _, s := range l.layout.Selection(selFrom, selTo) {
			p.Fill(ui.Rect{X: ox + s.X, Y: oy + s.Y, W: s.W, H: s.H}, pal.Selection, 2)
		}
	}
	if showPlaceholder {
		hint := []ui.Span{l.placeholderSpan(n, only, pal)}
		hl := ui.ShapeRichText(hint, style.Of(), r.W-l.x)
		p.TextSpans(hl, hint, ox, oy+fy+(fh-hl.Height)/2, pal.Placeholder)
	}
	p.TextSpans(l.layout, l.spans, ox, oy, pal.Text)
	if len(l.maths) > 0 {
		for _, line := range l.layout.Lines {
			for _, g := range line.Glyphs {
				if m, ok := l.maths[g.Cluster]; ok && g.Object {
					paintMath(p, m, ox+g.X, oy+g.Y)
				}
			}
		}
	}
	if e.marked && isFocus {
		for _, s := range l.layout.Selection(e.markStart, e.markEnd) {
			p.Fill(ui.Rect{X: ox + s.X, Y: oy + s.Y + s.H - 2, W: s.W, H: 1.5}, pal.Accent, 0)
		}
	}
	if e.focused && isFocus && e.Collapsed() {
		since := p.Now().Sub(e.blink)
		if since < 0 || (since/blinkPeriod)%2 == 0 {
			cr := textCaret(l.layout, e.caretPosition(n, e.focus))
			p.Fill(ui.Rect{X: ox + cr.X - 0.5, Y: oy + cr.Y, W: 2, H: cr.H}, pal.Accent, 1)
		}
		if since >= 0 {
			p.RepaintAfter(blinkPeriod - since%blinkPeriod)
		}
	}
}

const peekGrace = 250 * time.Millisecond

// commentSlot shows a block's comment badge while it has comments.
func (e *Editor) commentSlot(id string, top func() float32) {
	ui.DynamicOn(func() int {
		e.trackBlock(id)
		return e.Host.CommentCount(id)
	}, func(count int) {
		if count > 0 {
			e.commentBadge(id, count, top)
		}
	})
}

func (e *Editor) commentBadge(id string, count int, top func() float32) {
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("comments:"+id).Style(
		style.Position(style.Absolute), style.Top(top), style.Right(-52),
		style.Padding(2, 7), style.Radius(999), style.Gap(4), style.BorderWidth(1), style.Cursor(style.CursorPointer),
		style.Dynamic(func() style.Attr {
			pal := theme.Of()
			return style.Of(style.Background(pal.WarnBg), style.BorderColor(pal.WarnBorder), style.TextColor(pal.WarnText),
				style.Hover(style.Background(pal.WarnBorder)))
		}),
	).Label(locales.EditorCommentCount(count))
	b.Draw(func(_ *ui.Painter, r ui.Rect) { e.chips["comments:"+id] = r })
	ui.OnCleanup(func() {
		delete(e.chips, "comments:"+id)
		if e.peekCancel != nil && e.peekSig.Peek() == id {
			e.peekCancel()
			e.peekCancel = nil
		}
	})
	leave := func() {
		if e.peekCancel != nil {
			e.peekCancel()
			e.peekCancel = nil
		}
		if e.ctx == nil {
			e.peekSig.Set("")
			return
		}
		e.peekCancel = e.ctx.After(peekGrace, func() {
			e.peekCancel = nil
			if !e.peekOver && !hovered.Peek() && e.peekSig.Peek() == id {
				e.peekSig.Set("")
			}
		})
	}
	b.OnHover(func(in bool) {
		hovered.Set(in)
		if in {
			if e.peekShut == id {
				return
			}
			if e.peekCancel != nil {
				e.peekCancel()
				e.peekCancel = nil
			}
			e.peekSig.Set(id)
			return
		}
		if e.peekShut == id {
			e.peekShut = ""
		}
		leave()
	})
	ui.Show(func() bool { return e.peekSig.Get() == id }, func() {
		ui.AttachTo(b, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 6}, func(panel ui.Element) {
			panel.Key("comment-peek").Style(style.Width(300), style.MaxHeight(340), style.Padding(12), style.Gap(12), style.Radius(10),
				style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
				style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: style.RGBA(0, 0, 0, 0.18)}))
			panel.OnHover(func(in bool) {
				e.peekOver = in
				if !in {
					leave()
				}
			})
			ui.OnCleanup(func() { e.peekOver = false })
			e.Host.CommentPreview(id)
		})
	})
	b.Children(func() {
		ui.Icon(theme.Icon("message-square")).Style(style.FontSize(12))
		ui.Textf("%d", count).Style(style.FontSize(12), style.FontWeight(style.Bold))
	})
	b.OnClick(func() {
		e.peekOver, e.peekShut = false, id
		e.peekSig.Set("")
		e.Host.OpenComments(id)
	})
}

type atomicKey struct {
	data  string
	width float32
	ro    bool
	pal   *theme.Palette
}

func (e *Editor) atomicKeyOf(id string, withData bool) atomicKey {
	e.trackBlock(id)
	pal := theme.Of()
	n := e.viewNode(id)
	if n == nil {
		return atomicKey{}
	}
	k := atomicKey{width: e.width - float32(e.viewDepth(id))*indentStep, ro: e.ReadOnly, pal: pal}
	if withData {
		k.data = fmt.Sprint(n.Data)
	}
	return k
}

func (e *Editor) atomicBlock(id, typ string) {
	els := e.keep(id)
	wrap := ui.Column().Key(id).Style(style.Width(style.Fill), style.Padding(6, 0), style.Cursor(style.CursorDefault),
		style.PaddingStart(func() float32 {
			e.trackBlock(id)
			return float32(e.viewDepth(id)) * indentStep
		}))
	els.box = wrap
	ui.Effect(func() {
		e.trackBlock(id)
		theme.Of()
		wrap.Repaint()
	})
	wrap.Draw(func(p *ui.Painter, r ui.Rect) {
		e.place(id, r)
		e.laid[id] = r
		if e.Tinted[id] {
			p.Fill(ui.Rect{X: r.X - 8, Y: r.Y, W: r.W + 16, H: r.H}, e.palette().AgentSection, 6)
		}
	})
	wrap.DrawOver(func(p *ui.Painter, r ui.Rect) {
		n := e.viewNode(id)
		if n == nil {
			return
		}
		var inSel bool
		e.viewing(func() { _, _, inSel = e.inSelection(n) })
		if (e.focus.ID == id && e.Collapsed() && e.focused) || inSel {
			p.Border(ui.Rect{X: r.X - 4, Y: r.Y + 2, W: r.W + 8, H: r.H - 4}, e.palette().Accent, 2, 8)
		}
	})
	wrap.Children(func() {
		switch typ {
		case "divider":
			ui.Column().Style(style.Height(20), style.Width(style.Fill), style.Justify(style.Center)).Children(func() {
				ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(style.Palette.Border))
			})
		case "image":
			type imageKey struct {
				pic    ui.ImageSource
				video  *ui.VideoPlayer
				failed bool
				atomicKey
			}
			ui.DynamicOn(func() imageKey {
				k := imageKey{atomicKey: e.atomicKeyOf(id, true)}
				if n := e.node(id); n != nil {
					k.pic, k.video, k.failed = e.Host.Image(n)
				}
				return k
			}, func(k imageKey) { e.imageBlock(id, k.pic, k.video, k.failed, k.width) })
		case "table":
			e.tableBlock(id)
		case "chart":
			ui.DynamicOn(func() atomicKey { return e.atomicKeyOf(id, true) }, func(atomicKey) { e.chartBlock(id) })
		case "subpage":
			type subKey struct {
				title string
				atomicKey
			}
			ui.DynamicOn(func() subKey {
				k := subKey{atomicKey: e.atomicKeyOf(id, true)}
				if n := e.node(id); n != nil {
					k.title = e.Host.PageTitle(n.Str("page_id"))
				}
				return k
			}, func(k subKey) { e.subpageBlock(id, k.title) })
		default:
			ui.DynamicOn(func() atomicKey { return e.atomicKeyOf(id, true) }, func(k atomicKey) {
				n := e.node(id)
				if n == nil {
					return
				}
				switch typ {
				case "embed", "math_equation", "diagram":
					e.Host.Embed(n, k.width)
				case "video":
					e.Host.Video(n, k.width)
				case "link_preview":
					e.Host.Card(n)
				case "card":
					e.Host.FactCard(n, k.width)
				case "map":
					e.Host.Map(n, k.width)
				case "file":
					e.Host.File(n, k.width)
				case "recording":
					e.Host.Recording(n)
				default:
					ui.Text(locales.EditorUnsupported(typ)).Style(style.TextColor(theme.C.TextMuted))
				}
			})
		}
		e.commentSlot(id, func() float32 { return 8 })
	})
}

func (e *Editor) markerControl(id, typ string, left, middle func() float32) {
	label := func() string {
		e.trackBlock(id)
		n := e.viewNode(id)
		if n == nil {
			return ""
		}
		if plain := e.lookOf(n).plain; plain != "" {
			return plain
		}
		return placeholder(n, e.only(n))
	}
	m := ui.ButtonBase().Key("marker").Style(style.Position(style.Absolute),
		style.Left(func() float32 { return left() + 3 }), style.Top(func() float32 { return middle() - 8 }),
		style.Width(16), style.Height(16)).Label(label).IgnoreInput(true)
	if typ == "todo_list" {
		m.Role(ui.RoleCheckBox).Checked(func() bool {
			e.trackBlock(id)
			n := e.viewNode(id)
			return n != nil && n.Bool("checked")
		}).Disabled(func() bool { e.trackBlock(id); return e.ReadOnly })
	} else {
		m.Role(ui.RoleDisclosure).Expanded(func() bool {
			e.trackBlock(id)
			n := e.viewNode(id)
			return n != nil && !collapsed(n)
		})
	}
	m.OnClick(func() {
		if typ == "todo_list" {
			e.ToggleChecked(id)
		} else {
			e.ToggleCollapsed(id)
		}
	})
}

func textCaret(l *ui.TextLayout, at ui.TextCaretPosition) ui.Rect {
	x, y, h := l.CaretAt(at)
	cr := ui.Rect{X: x, Y: y, W: 1, H: h}
	for _, line := range l.Lines {
		if line.Y == cr.Y && line.Ascent+line.Descent > 0 {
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

func (e *Editor) imageBlock(id string, pic ui.ImageSource, video *ui.VideoPlayer, failed bool, maxW float32) {
	n := e.node(id)
	if n == nil {
		return
	}
	if pic == nil {
		label := locales.EditorLoadingImage()
		if failed {
			label = locales.EditorImageFailed()
		}
		ui.Row().Style(style.Height(160), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Radius(8),
			style.Background(theme.C.Ground), style.BorderWidth(1), style.BorderColor(theme.C.Divider)).Children(func() {
			ui.Icon(theme.Icon("image")).Style(style.TextColor(theme.C.TextMuted))
			ui.Text(label).Style(style.TextColor(theme.C.TextMuted), style.Margin(0, 0, 0, 8))
		})
		return
	}
	w, h := ui.ImageSize(pic)
	dw := min(w, maxW)
	dh := dw * h / max(w, 1)
	if mw := n.Int("width", 0); mw > 0 && float32(mw) < dw {
		dw, dh = float32(mw), float32(mw)*h/max(w, 1)
	}
	justify := style.Center
	if n.Str("align") == "left" {
		justify = style.Start
	}
	alt := n.Str("alt")
	ui.Row().Style(style.Width(style.Fill), style.Justify(justify)).Children(func() {
		if video != nil {
			if h, ok := e.Host.(interface {
				HoldImage(*doc.Node, *ui.VideoPlayer)
			}); ok {
				h.HoldImage(n, video)
			}
			ui.Video(video).Fit(ui.Contain).Key("video").Style(style.Width(dw), style.Height(dh), style.Radius(6)).Label(alt)
			return
		}
		ui.Image(func() ui.ImageSource { return pic }).Fit(ui.Contain).Key("image").Style(style.Width(dw), style.Height(dh), style.Radius(6)).Label(alt)
	})
}

func (e *Editor) subpageBlock(id, title string) {
	n := e.node(id)
	if n == nil {
		return
	}
	page := n.Str("page_id")
	card := ui.ButtonBase().Key("sub:"+id).Style(style.Gap(10), style.Padding(9, 12), style.Radius(8), style.BorderWidth(1),
		style.Cursor(style.CursorPointer), style.Align(style.Center),
		style.Dynamic(func() style.Attr {
			p := theme.Of()
			return style.Of(style.BorderColor(p.Divider), style.Background(p.Surface), style.Hover(style.Background(p.Hover.Over(p.Surface))))
		}))
	card.Children(func() {
		ui.Icon(theme.Icon("file-text")).Style(style.TextColor(theme.C.Icon), style.FontSize(16))
		if title == "" {
			ui.Text(locales.EditorPageNotFound()).Style(style.TextColor(theme.C.TextMuted))
		} else {
			ui.Text(title).Style(style.FontWeight(600), style.TextColor(theme.C.Text))
		}
		ui.Spacer()
		ui.Icon(theme.Icon("chevron-right")).Style(style.TextColor(theme.C.TextMuted), style.FontSize(14))
	})
	card.OnClick(func() {
		if title != "" {
			e.Host.OpenPage(page)
		}
	})
}

// overlayAt is where a block's popovers attach: the trigger of the slash
// or mention menu, or else the start of the selection.
func (e *Editor) overlayAt() Pos {
	if e.trigger != nil {
		return Pos{e.trigger.ID, e.trigger.Off}
	}
	a, _ := e.ordered()
	return a
}

func (e *Editor) toolbarShown() bool {
	e.overlaySig.Get()
	e.revSig.Get()
	e.triggerSig.Get()
	e.linkOpenSig.Get()
	focused := e.focusSig.Get()
	colorOpen := e.colorOpenSig.Get()
	barFocus := e.barEl.Valid() && e.barEl.FocusWithin()
	if e.trigger != nil || e.linkOpen || e.Collapsed() || e.dragging || e.ReadOnly || (!focused && !colorOpen && !barFocus) {
		return false
	}
	a, _ := e.ordered()
	n := e.viewNode(a.ID)
	return n != nil && n.IsText()
}

// textOverlays makes the popovers of a text block, attached to a box at
// where they show in it: the slash or mention menu, the link editor and the
// selection's toolbar.
func (e *Editor) textOverlays(id string, lay func() *blockLayout, overlaySel *ui.Selector[string]) {
	ui.Show(func() bool { return overlaySel.Is(id) }, func() {
		caret := func() ui.Rect {
			e.overlaySig.Get()
			e.trackBlock(id)
			e.triggerSig.Get()
			at := e.overlayAt()
			l := lay()
			n := e.viewNode(id)
			if at.ID != id || l == nil || n == nil {
				return ui.Rect{}
			}
			x, y, h := l.layout.CaretAt(ui.TextCaretPosition{Index: min(at.Off, textLen(n))})
			return ui.Rect{X: l.x + x, Y: l.y + y, W: 1, H: h}
		}
		anchor := ui.Box().Key("overlay-anchor").Style(style.Position(style.Absolute),
			style.Left(func() float32 { return caret().X }), style.Top(func() float32 { return caret().Y }),
			style.Width(1), style.Height(func() float32 { return caret().H })).IgnoreInput(true)
		here := func() bool { return e.overlayAt().ID == id }
		ui.Show(func() bool {
			e.overlaySig.Get()
			e.triggerSig.Get()
			return e.trigger != nil && e.trigger.ID == id
		}, func() {
			ui.AttachTo(anchor, ui.Placement{Side: ui.SideBottom, Offset: 6}, e.menu)
		})
		ui.Show(func() bool {
			e.overlaySig.Get()
			e.linkOpenSig.Get()
			e.triggerSig.Get()
			return e.linkOpen && e.trigger == nil && here()
		}, func() {
			ui.AttachTo(anchor, ui.Placement{Side: ui.SideBottom, Offset: 8}, e.linkEditor)
		})
		ui.Show(func() bool { return e.toolbarShown() && here() }, func() {
			ui.AttachTo(anchor, ui.Placement{Side: ui.SideTop, Offset: 8}, e.toolbar)
		})
	})
}

type menuChoice struct {
	trigger Trigger
	key     string
}

func (e *Editor) findMenuItems() {
	if e.trigger == nil {
		e.menuItems = nil
		return
	}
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

func (e *Editor) menu(panel ui.Element) {
	panel.Key("block-menu").Style(style.Width(300), style.MaxHeight(332), style.Padding(6), style.Gap(1), style.Radius(10),
		style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: style.RGBA(0, 0, 0, 0.18)}))
	panel.OnPressOutside(func() { e.setTrigger(nil) })
	ui.ScrollView().Style(style.MaxHeight(320), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		ui.DynamicOn(func() uint64 { return e.triggerSig.Get() }, func(uint64) {
			e.findMenuItems()
			if len(e.menuItems) == 0 {
				ui.Text(locales.EditorNoMatches()).Style(style.TextColor(theme.C.TextMuted), style.Padding(8, 10))
				return
			}
			group := ""
			var chosen ui.Element
			for i, item := range e.menuItems {
				if item.Group != "" && item.Group != group {
					group = item.Group
					ui.Text(group).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(theme.C.TextMuted), style.Padding(8, 10, 4))
				}
				attrs := []style.Attr{style.Gap(10), style.Padding(6, 10), style.Radius(6), style.Align(style.Center)}
				if i == e.menuIndex {
					attrs = append(attrs, style.Background(theme.C.NavSelected))
				} else {
					attrs = append(attrs, style.Hover(style.Background(style.Palette.SurfaceHover)))
				}
				row := ui.ButtonBase().Key("item:" + item.Key).Style(attrs...).KeepFocus()
				if i == e.menuIndex {
					chosen = row
				}
				row.Children(func() {
					if item.Icon != "" {
						ui.Box().Style(style.Width(26), style.Height(26), style.Align(style.Center), style.Justify(style.Center), style.Radius(6),
							style.Background(theme.C.Ground), style.BorderWidth(1), style.BorderColor(theme.C.Divider)).Children(func() {
							ui.Icon(theme.Icon(item.Icon)).Style(style.FontSize(14), style.TextColor(theme.C.Icon))
						})
					}
					ui.Column().Style(style.Grow(1)).Children(func() {
						ui.Text(item.Label).Style(style.TextColor(theme.C.Text), style.SingleLine(true))
						if item.Hint != "" {
							ui.Text(item.Hint).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.SingleLine(true))
						}
					})
				})
				row.OnClick(func() {
					if e.trigger == nil {
						return
					}
					t := *e.trigger
					e.setTrigger(nil)
					e.Host.Pick(t, item)
				})
			}
			if at := (menuChoice{e.menuFor, e.menuItems[min(e.menuIndex, len(e.menuItems)-1)].Key}); chosen.Valid() && e.menuShown != at {
				e.menuShown = at
				chosen.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
			}
		})
	})
}

func (e *Editor) toolbar(panel ui.Element) {
	panel.Key("selection-toolbar").Ref(&e.barEl).Style(style.Radius(10), style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.Shadow(style.BoxShadow{Y: 6, Blur: 20, Color: style.RGBA(0, 0, 0, 0.18)}))
	ui.Toolbar(func() {
		toggle := func(icon, label string, has func() bool, fn func()) {
			on := ui.NewSignal(false)
			ui.Watch(func() bool { e.overlaySig.Get(); e.revSig.Get(); return has() }, func(v, _ bool) { on.Set(v) })
			tg := ui.Toggle(on, "").Key(icon).Label(label).Tooltip(label).KeepFocus()
			tg.Children(func() { ui.Icon(theme.Icon(icon)).Style(style.FontSize(15)) })
			tg.OnChange(fn)
		}
		copied := func() bool { return e.plainCopiedSig.Get() }
		label := func() string {
			if copied() {
				return locales.CommonCopied()
			}
			return locales.EditorCopyPlainText()
		}
		plain := ui.Button("").Key("copy-plain").Label(label).Tooltip(label).KeepFocus()
		plain.Children(func() {
			ui.Show(copied, func() {
				ui.Icon(theme.Icon("check")).Style(style.FontSize(15))
			}, func() {
				ui.Icon(theme.Icon("clipboard-type")).Style(style.FontSize(15))
			})
		})
		plain.OnClick(func() {
			e.CopyPlainText()
			e.markPlainCopied()
		})
		ui.Show(func() bool { e.overlaySig.Get(); e.revSig.Get(); return !e.inCode() }, func() {
			ui.Divider().Key("formats")
			toggle("bold", locales.EditorBold(), func() bool { return e.Has(func(a doc.Attrs) bool { return a.Bold }) }, e.ToggleBold)
			toggle("italic", locales.EditorItalic(), func() bool { return e.Has(func(a doc.Attrs) bool { return a.Italic }) }, e.ToggleItalic)
			toggle("code", locales.EditorInlineCode(), func() bool { return e.Has(func(a doc.Attrs) bool { return a.Code }) }, e.ToggleCode)
			toggle("sigma", locales.EditorInlineMath(), func() bool { return e.Has(func(a doc.Attrs) bool { return a.Math }) }, e.ToggleMath)
			toggle("link", locales.EditorLink(), func() bool { return e.LinkAt() != "" }, func() { e.setLinkOpen(true, e.LinkAt()) })
			e.colorButton()
		})
		ui.Divider().Key("actions")
		comment := ui.Button("").Key("comment").Label(locales.CommonComment()).Tooltip(locales.CommonComment()).KeepFocus()
		comment.Children(func() { ui.Icon(theme.Icon("message-square")).Style(style.FontSize(15)) })
		comment.OnClick(func() {
			id, quote := e.SelectedText()
			e.Host.Comment(id, quote)
		})
		ask := ui.Button("").Key("sparkles").Label(locales.EditorAskAgent()).KeepFocus()
		ask.Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Icon(theme.Icon("sparkles")).Style(style.FontSize(14))
				ui.Text(locales.EditorAskAgent())
			})
		})
		ask.OnClick(func() {
			id, quote := e.SelectedText()
			e.Host.AskAgent(id, quote)
		})
	}).Label(locales.EditorFormat())
}

func (e *Editor) linkEditor(panel ui.Element) {
	panel.Key("link-editor").Style(style.Width(340), style.Padding(6), style.Gap(6), style.Radius(10),
		style.Direction(style.Horizontal), style.Align(style.Center),
		style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: style.RGBA(0, 0, 0, 0.18)}))
	closeLink := func() {
		e.setLinkOpen(false, "")
		e.Focus()
	}
	panel.OnPressOutside(closeLink)
	panel.OverlayShortcut(0, ui.KeyEscape, closeLink)
	href := func() (string, bool) { return doc.LinkHref(e.linkDraftSig.Get()) }
	apply := func() {
		h, ok := doc.LinkHref(e.linkDraftSig.Peek())
		if !ok {
			return
		}
		e.SetLink(h)
		closeLink()
	}
	ui.Icon(theme.Icon("link")).Style(style.TextColor(theme.C.TextMuted), style.Margin(0, 2, 0, 6))
	ui.TextInputBase(e.linkDraftSig).Placeholder(locales.EditorPasteLink()).OnSubmit(apply).
		Key("link-url").Style(style.Grow(1)).AutoFocus()
	ui.PrimaryButton(locales.EditorLink()).Key("apply").Disabled(func() bool { _, ok := href(); return !ok }).OnClick(apply)
	ui.Show(func() bool { e.overlaySig.Get(); e.revSig.Get(); return e.LinkAt() != "" }, func() {
		ui.Button(locales.CommonRemove()).Key("remove").OnClick(func() {
			e.SetLink("")
			closeLink()
		})
	})
}

const revealMargin = 80

const revealAbove = 8

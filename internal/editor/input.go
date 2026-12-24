package editor

import (
	"runtime"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
)

func (e *Editor) focusNode() *doc.Node {
	n := e.node(e.focus.ID)
	if n == nil || !n.IsText() {
		return nil
	}
	return n
}

func (e *Editor) TextForRange(r ui.TextInputRange) (string, ui.TextInputRange) {
	n := e.focusNode()
	if n == nil {
		return "", ui.TextInputRange{}
	}
	s := n.Delta().Plain()
	total := ui.UTF16Len(s)
	r.Start, r.End = min(max(r.Start, 0), total), min(max(r.End, 0), total)
	if r.End < r.Start {
		r.End = r.Start
	}
	a, z := ui.UTF16ByteOffset(s, r.Start), ui.UTF16ByteOffset(s, r.End)
	rStart, rEnd := runeOff(n, r.Start), runeOff(n, r.End)
	return s[a:z], ui.TextInputRange{Start: utf16Off(n, rStart), End: utf16Off(n, rEnd)}
}

func (e *Editor) Selection() ui.TextInputSelection {
	n := e.focusNode()
	if n == nil {
		return ui.TextInputSelection{}
	}
	caret := utf16Off(n, e.focus.Off)
	if e.anchor.ID != e.focus.ID {
		return ui.TextInputSelection{Range: ui.TextInputRange{Start: caret, End: caret}}
	}
	anchor := utf16Off(n, e.anchor.Off)
	return ui.TextInputSelection{Range: ui.TextInputRange{Start: min(anchor, caret), End: max(anchor, caret)}, Reversed: caret < anchor}
}

func (e *Editor) MarkedRange() (ui.TextInputRange, bool) {
	n := e.focusNode()
	if !e.marked || n == nil {
		return ui.TextInputRange{}, false
	}
	return ui.TextInputRange{Start: utf16Off(n, e.markStart), End: utf16Off(n, e.markEnd)}, true
}

func (e *Editor) target(r *ui.TextInputRange) (int, int, bool) {
	n := e.focusNode()
	if n == nil {
		return 0, 0, false
	}
	switch {
	case r != nil:
		from, to := runeOff(n, r.Start), runeOff(n, r.End)
		if from >= to {
			at := e.clamp(Pos{n.ID, from}).Off
			return at, at, true
		}
		from, to = n.Delta().Widen(from, to)
		return from, to, true
	case e.marked:
		end := textLen(n)
		return min(e.markStart, end), min(e.markEnd, end), true
	}
	return 0, 0, false
}

func (e *Editor) ReplaceText(r *ui.TextInputRange, text string) {
	if e.ReadOnly {
		return
	}
	from, to, ok := e.target(r)
	wasMarked := e.marked
	e.marked = false
	if text == "\n" || text == "\r" {
		if ok && from != to {
			n := e.focusNode()
			if wasMarked {
				n.SetDelta(n.Delta().Delete(from, to))
				e.focus, e.anchor = Pos{n.ID, from}, Pos{n.ID, from}
			} else {
				e.anchor, e.focus = Pos{n.ID, from}, Pos{n.ID, to}
			}
		}
		if wasMarked && e.markStep {
			e.dropStep()
		}
		e.Enter()
		return
	}
	if text == "\t" {
		e.marked = wasMarked
		return
	}
	if ok {
		n := e.focusNode()
		if wasMarked {
			n.SetDelta(n.Delta().Delete(from, to))
			e.invalidate(n.ID)
			e.anchor, e.focus = Pos{n.ID, from}, Pos{n.ID, from}
			if e.markStep {
				e.dropStep()
			} else {
				e.coalescing, e.coalesceIn, e.lastEdit = true, n.ID, time.Now()
			}
			if text == "" {
				e.changed()
				return
			}
		} else {
			e.anchor, e.focus = Pos{n.ID, from}, Pos{n.ID, to}
		}
	}
	if text == "" {
		if !e.Collapsed() {
			e.pushUndo(false)
			e.deleteSelection()
			e.Select(e.focus, e.focus)
			e.changed()
		}
		return
	}
	e.InsertText(text)
}

func (e *Editor) SetMarkedText(r *ui.TextInputRange, text string, selected ui.TextInputRange) {
	if e.ReadOnly || e.node(e.focus.ID) == nil {
		return
	}
	if !e.marked {
		redo := e.redo
		e.pushUndo(false)
		e.markStep, e.markRedo = e.Collapsed() && (r == nil || r.Start == r.End), redo
		e.markID, e.markOut = compositions.Add(1), false
		if e.focusNode() == nil {
			e.markStep = false
			e.deleteSelection()
			if n := e.node(e.focus.ID); n != nil && !n.IsText() {
				p := newText("paragraph", nil)
				_ = e.Content.Insert(doc.Position{After: n.ID}, p)
				e.anchor, e.focus = Pos{p.ID, 0}, Pos{p.ID, 0}
			}
			r = nil
		}
	}
	n := e.focusNode()
	if n == nil {
		return
	}
	from, to, ok := e.target(r)
	if !ok {
		e.deleteSelection()
		from, to = e.focus.Off, e.focus.Off
		n = e.focusNode()
	}
	attrs := n.Delta().AttrsAt(from)
	if e.hasTyping {
		attrs = e.typing
	}
	if n.Type == "code" {
		attrs = doc.Attrs{}
	}
	n.SetDelta(n.Delta().Delete(from, to).Insert(from, text, attrs))
	e.invalidate(n.ID)
	runes := len([]rune(text))
	if runes == 0 {
		e.marked = false
		if e.markStep {
			e.dropStep()
		}
	} else {
		e.marked, e.markStart, e.markEnd = true, from, from+runes
	}
	sel := []rune(text)
	toRune := func(units int) int {
		for i, r := range sel {
			w := utf16.RuneLen(r)
			if units < w {
				return i
			}
			units -= w
		}
		return len(sel)
	}
	e.anchor = Pos{n.ID, from + toRune(selected.Start)}
	e.focus = Pos{n.ID, from + toRune(selected.End)}
	e.blink = e.now()
	e.reveal = n.ID
	e.notifyLocal()
	if runes == 0 {
		// A composition that ends with nothing is an edit like one that
		// ends with text: what it replaced is gone.
		e.changed()
	}
}

func (e *Editor) UnmarkText() {
	if e.marked {
		e.marked = false
		e.changed()
	}
}

type lifted struct {
	id               string
	text, full, rest doc.Delta
	start            int
	anchor, focus    Pos
	holds            bool
}

func (e *Editor) liftComposition(holds bool) *lifted {
	n := e.focusNode()
	if !e.marked || n == nil {
		e.marked = false
		return nil
	}
	d := n.Delta()
	l := &lifted{id: n.ID, text: d.Slice(e.markStart, e.markEnd), full: d, start: e.markStart, anchor: e.anchor, focus: e.focus, holds: holds}
	n.SetDelta(d.Delete(e.markStart, e.markEnd))
	l.rest = n.Delta()
	e.invalidate(n.ID)
	if e.markStep {
		e.dropStep()
	}
	e.marked, e.markStep = false, false
	e.anchor, e.focus = Pos{n.ID, l.start}, Pos{n.ID, l.start}
	return l
}

func (e *Editor) putBack(l *lifted) {
	if l == nil {
		return
	}
	n := e.node(l.id)
	if n == nil || !n.IsText() {
		return
	}
	d, end := n.Delta(), l.start+l.text.Len()
	held := sameDelta(d, l.full)
	if e.focus.ID != l.id || !held && !sameDelta(d, l.rest) {
		if l.holds && end <= d.Len() && sameDelta(d.Slice(l.start, end), l.text) {
			n.SetDelta(d.Delete(l.start, end))
			e.invalidate(n.ID)
			e.Select(e.anchor, e.focus)
		}
		return
	}
	redo := e.redo
	n.SetDelta(l.rest)
	e.pushUndo(false)
	n.SetDelta(l.full)
	e.invalidate(n.ID)
	e.markStep, e.markRedo = true, redo
	e.anchor, e.focus = l.anchor, l.focus
	e.marked, e.markStart, e.markEnd = true, l.start, end
}

func sameDelta(a, b doc.Delta) bool {
	a, b = a.Compact(), b.Compact()
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Text != b[i].Text || !a[i].Attrs.Equal(b[i].Attrs) {
			return false
		}
	}
	return true
}

func (e *Editor) knownRel(id string) (ui.Rect, bool) {
	if r, ok := e.rel[id]; ok {
		return r, true
	}
	if r := e.laid[id]; r.H > 0 {
		return ui.Rect{X: r.X - e.laidLeft, Y: r.Y - e.laidTop, W: r.W, H: r.H}, true
	}
	return ui.Rect{}, false
}

func (e *Editor) blockRel(n *doc.Node, h float32) (ui.Rect, bool) {
	if r, ok := e.knownRel(n.ID); ok {
		return r, true
	}
	us := e.units()
	idx := indexIn(us, n.ID)
	if idx >= 0 {
		for i := idx - 1; i >= 0; i-- {
			if prev, ok := e.knownRel(us[i].ID); ok {
				y := prev.Y + prev.H
				for j := i + 1; j < idx; j++ {
					if jl := e.ensureLayout(us[j]); jl != nil {
						y += jl.h
					}
				}
				return ui.Rect{X: prev.X, Y: y, W: prev.W, H: h}, true
			}
		}
		for i := idx + 1; i < len(us); i++ {
			if next, ok := e.knownRel(us[i].ID); ok {
				y := next.Y - h
				for j := i - 1; j > idx; j-- {
					if jl := e.ensureLayout(us[j]); jl != nil {
						y -= jl.h
					}
				}
				return ui.Rect{X: next.X, Y: max(y, 0), W: next.W, H: h}, true
			}
		}
	}
	if e.root.W > 0 || e.root.H > 0 {
		return ui.Rect{X: 0, Y: 0, W: e.root.W, H: h}, true
	}
	return ui.Rect{}, false
}

func (e *Editor) BoundsForRange(r ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	n := e.focusNode()
	if n == nil {
		return ui.Rect{}, r, false
	}
	l := e.ensureLayout(n)
	if l == nil {
		return ui.Rect{}, r, false
	}
	rel, ok := e.blockRel(n, l.h)
	if !ok {
		return ui.Rect{}, r, false
	}
	total := ui.UTF16Len(e.lookOf(n).plain)
	if r.Start > r.End {
		r.Start, r.End = r.End, r.Start
	}
	r.Start = min(max(r.Start, 0), total)
	r.End = min(max(r.End, r.Start), total)
	rStart, rEnd := runeOff(n, r.Start), runeOff(n, r.End)
	actual := ui.TextInputRange{Start: utf16Off(n, rStart), End: utf16Off(n, rEnd)}
	at := ui.TextCaretPosition{Index: rStart}
	if rStart == rEnd && rStart == e.focus.Off {
		at.Affinity = e.affinity
	}
	cx, cy, ch := l.layout.CaretAt(at)
	b := ui.Rect{X: cx, Y: cy, W: 1, H: ch}
	if rEnd > rStart {
		if rects := l.layout.Selection(rStart, rEnd); len(rects) > 0 {
			sr := rects[0]
			b = ui.Rect{X: sr.X, Y: sr.Y, W: sr.W, H: sr.H}
			if len(rects) > 1 {
				for _, line := range l.layout.Lines {
					if rStart < line.End {
						endU16 := utf16Off(n, line.End)
						if actual.End > endU16 {
							actual.End = endU16
						}
						break
					}
				}
			}
		}
	}
	b.X += rel.X + l.x
	b.Y += rel.Y + l.y
	return b, actual, true
}

func (e *Editor) IndexForPoint(p ui.Point) (int, bool) {
	n := e.focusNode()
	if n == nil {
		return 0, false
	}
	l := e.ensureLayout(n)
	if l == nil {
		return 0, false
	}
	rel, ok := e.blockRel(n, l.h)
	if !ok {
		return 0, false
	}
	runeIdx := l.layout.IndexAt(p.X-rel.X-l.x, p.Y-rel.Y-l.y)
	return utf16Off(n, runeIdx), true
}

func (e *Editor) hit(wx, wy float32) (Pos, ui.TextAffinity, bool) {
	var best *doc.Node
	bestDist := float32(1e9)
	for _, n := range e.units() {
		r, ok := e.box(n.ID)
		if !ok {
			continue
		}
		var d float32
		switch {
		case wy < r.Y:
			d = r.Y - wy
		case wy > r.Y+r.H:
			d = wy - r.Y - r.H
		}
		if d < bestDist {
			best, bestDist = n, d
		}
		if d == 0 {
			break
		}
	}
	if best == nil {
		return Pos{}, ui.TextDownstream, false
	}
	if !best.IsText() {
		return Pos{best.ID, 0}, ui.TextDownstream, true
	}
	l := e.layoutOf(best)
	r, _ := e.box(best.ID)
	if l == nil {
		return Pos{best.ID, 0}, ui.TextDownstream, true
	}
	h := l.layout.Height
	y := min(max(wy-r.Y-l.y, 0), max(h-1, 0))
	at := l.layout.PositionAt(wx-r.X-l.x, y)
	return Pos{best.ID, at.Index}, at.Affinity, true
}

func (e *Editor) caretRect(p Pos) (ui.Rect, bool) {
	n := e.node(p.ID)
	box, ok := e.box(p.ID)
	if n == nil || !ok {
		return ui.Rect{}, false
	}
	if !n.IsText() {
		return ui.Rect{X: box.X, Y: box.Y, W: 1, H: box.H}, true
	}
	l := e.layoutOf(n)
	if l == nil {
		return ui.Rect{}, false
	}
	cx, cy, ch := l.layout.CaretAt(e.caretPosition(n, p))
	return ui.Rect{X: cx + box.X + l.x, Y: cy + box.Y + l.y, W: 1, H: ch}, true
}

func (e *Editor) caretPosition(_ *doc.Node, p Pos) ui.TextCaretPosition {
	at := ui.TextCaretPosition{Index: p.Off}
	if p == e.focus {
		at.Affinity = e.affinity
	}
	return at
}

func (e *Editor) RangeRect(from, to Pos) (ui.Rect, bool) {
	box, ok := e.box(from.ID)
	if !ok {
		return ui.Rect{}, false
	}
	a, okA := e.caretRect(from)
	b, okB := e.caretRect(to)
	if !okA || !okB {
		return box, true
	}
	if n := e.node(from.ID); n == nil || !n.IsText() {
		a = box
	}
	if n := e.node(to.ID); n == nil || !n.IsText() {
		b, _ = e.box(to.ID)
	}
	return ui.Rect{X: box.X, Y: a.Y, W: box.W, H: b.Y + b.H - a.Y}, true
}

func (e *Editor) moveTo(p Pos, extend bool) { e.moveToSide(p, ui.TextDownstream, extend) }

func (e *Editor) moveToSide(p Pos, side ui.TextAffinity, extend bool) {
	e.BreakUndo()
	desired, has := e.desiredX, e.hasDesired
	if extend {
		e.Select(e.anchor, p)
	} else {
		e.Select(p, p)
	}
	e.affinity = side
	e.desiredX, e.hasDesired = desired, has
}

func (e *Editor) rtl(n *doc.Node) bool {
	l := e.layoutOf(n)
	if l == nil {
		return false
	}
	lines := l.layout.Lines
	return len(lines) > 0 && lines[0].RTL
}

func (e *Editor) lineEdges(n *doc.Node, off int, side ui.TextAffinity) (start, end int, wraps bool) {
	l := e.layoutOf(n)
	if l == nil {
		return 0, textLen(n), false
	}
	lines := l.layout.Lines
	for i, line := range lines {
		wraps = i+1 < len(lines) && lines[i+1].Start == line.End
		if off < line.End || off == line.End && (!wraps || side == ui.TextUpstream) || i == len(lines)-1 {
			return line.Start, line.End, wraps
		}
	}
	return 0, textLen(n), false
}

func (e *Editor) horizontal(dir int, word, line, extend bool) {
	n := e.node(e.focus.ID)
	if n == nil {
		return
	}
	forward := dir
	if e.rtl(n) {
		forward = -dir
	}
	if !extend && !e.Collapsed() && !word && !line {
		a, b := e.ordered()
		back := dir < 0
		if a.ID == b.ID {
			back = forward < 0
		}
		if back {
			e.moveTo(a, false)
		} else {
			e.moveTo(b, false)
		}
		return
	}
	if line {
		e.lineEdge(forward, extend)
		return
	}
	p, side := e.focus, ui.TextDownstream
	us := e.units()
	i := e.index(p.ID)
	edge := forward < 0 && p.Off == 0 || forward > 0 && p.Off == textLen(n)
	switch {
	case word && !edge:
		if forward < 0 {
			p.Off = wordStart([]rune(n.Delta().Plain()), p.Off)
		} else {
			p.Off = wordEnd([]rune(n.Delta().Plain()), p.Off)
		}
	case !word && e.layoutOf(n) != nil:
		l := e.layoutOf(n).layout
		from := e.caretPosition(n, p)
		to := l.MoveCaret(from, dir)
		if edge = to == from; !edge {
			p.Off, side = to.Index, to.Affinity
		}
	case !word && !edge && forward < 0:
		p.Off = e.prevStop(n, p.Off)
	case !word && !edge:
		p.Off = e.nextStop(n, p.Off)
	}
	switch {
	case !edge:
	case forward < 0 && i > 0:
		prev := us[i-1]
		p = Pos{prev.ID, textLen(prev)}
	case forward > 0 && i+1 < len(us):
		p = Pos{us[i+1].ID, 0}
	}
	if m := e.node(p.ID); m != nil && m.IsText() && p.ID == e.focus.ID {
		if start, end, ok := m.Delta().MentionAround(p.Off); ok {
			if p.Off < e.focus.Off {
				p.Off = start
			} else {
				p.Off = end
			}
		}
	}
	e.hasDesired = false
	e.moveToSide(p, side, extend)
	e.hasDesired = false
}

func (e *Editor) lineEdge(forward int, extend bool) {
	n := e.node(e.focus.ID)
	if n == nil {
		return
	}
	p, side := e.focus, ui.TextDownstream
	start, end, wraps := e.lineEdges(n, p.Off, e.affinity)
	if forward < 0 {
		p.Off = start
	} else if p.Off = end; wraps {
		side = ui.TextUpstream
	}
	e.hasDesired = false
	e.moveToSide(p, side, extend)
}

func (e *Editor) blockEdge(dir int, further, extend bool) {
	n := e.node(e.focus.ID)
	if n == nil {
		return
	}
	p := e.focus
	us := e.units()
	i := e.index(p.ID)
	switch {
	case dir < 0 && (p.Off > 0 || !further || i <= 0):
		p.Off = 0
	case dir < 0:
		p = Pos{us[i-1].ID, 0}
	case p.Off < textLen(n) || !further || i+1 >= len(us):
		p.Off = textLen(n)
	default:
		next := us[i+1]
		p = Pos{next.ID, textLen(next)}
	}
	e.hasDesired = false
	e.moveTo(p, extend)
}

func (e *Editor) vertical(dir int, extend bool) {
	if !extend && !e.Collapsed() {
		a, b := e.ordered()
		if dir < 0 {
			e.moveTo(a, false)
		} else {
			e.moveTo(b, false)
		}
		return
	}
	caret, ok := e.caretRect(e.focus)
	if !ok {
		if e.rtl(e.node(e.focus.ID)) {
			dir = -dir
		}
		e.horizontal(dir, false, false, extend)
		return
	}
	if !e.hasDesired {
		e.desiredX, e.hasDesired = caret.X, true
	}
	x := e.desiredX
	n := e.node(e.focus.ID)
	if n.IsText() {
		if l := e.layoutOf(n); l != nil {
			box, _ := e.box(n.ID)
			h := l.layout.Height
			y := caret.Y - box.Y - l.y + caret.H/2 + float32(dir)*caret.H
			if y >= 0 && y < h {
				at := l.layout.PositionAt(x-box.X-l.x, y)
				e.moveToSide(Pos{n.ID, at.Index}, at.Affinity, extend)
				return
			}
		}
	}
	us := e.units()
	i := e.index(n.ID) + dir
	if i < 0 {
		e.moveTo(Pos{n.ID, 0}, extend)
		return
	}
	if i >= len(us) {
		e.moveTo(Pos{n.ID, textLen(n)}, extend)
		return
	}
	next := us[i]
	if !next.IsText() {
		e.moveTo(Pos{next.ID, 0}, extend)
		return
	}
	l := e.layoutOf(next)
	box, ok := e.box(next.ID)
	if l == nil || !ok {
		off := 0
		if dir < 0 {
			off = textLen(next)
		}
		e.moveTo(Pos{next.ID, off}, extend)
		return
	}
	h := l.layout.Height
	y := float32(1)
	if dir < 0 {
		y = max(h-2, 0)
	}
	at := l.layout.PositionAt(x-box.X-l.x, y)
	e.moveToSide(Pos{next.ID, at.Index}, at.Affinity, extend)
}

func (e *Editor) menuKey(ev ui.KeyEvent) bool {
	if e.trigger == nil {
		return false
	}
	if k := ev.Key; (k == ui.KeyDown || k == ui.KeyUp || k == ui.KeyEnter || k == ui.KeyTab) && e.menuFor != *e.trigger {
		e.findMenuItems()
	}
	switch ev.Key {
	case ui.KeyDown:
		if len(e.menuItems) > 0 {
			e.menuIndex = (e.menuIndex + 1) % len(e.menuItems)
			e.setTrigger(e.trigger)
		}
		return true
	case ui.KeyUp:
		if len(e.menuItems) > 0 {
			e.menuIndex = (e.menuIndex - 1 + len(e.menuItems)) % len(e.menuItems)
			e.setTrigger(e.trigger)
		}
		return true
	case ui.KeyEnter, ui.KeyTab:
		if e.menuIndex < len(e.menuItems) {
			t, item := *e.trigger, e.menuItems[e.menuIndex]
			e.setTrigger(nil)
			e.Host.Pick(t, item)
			return true
		}
		e.setTrigger(nil)
		return false
	case ui.KeyEscape:
		e.setTrigger(nil)
		return true
	}
	return false
}

type editorClient struct{ *Editor }

func (c editorClient) NoInputMethod() bool { return false }
func (c editorClient) ReadOnly() bool      { return c.Editor.ReadOnly }

func (c editorClient) Command(name string, run bool) bool {
	e := c.Editor
	switch name {
	case "copy", "selectAll":
		if !run {
			return name == "selectAll" || !e.Collapsed() || e.blockSelected()
		}
	case "cut", "delete":
		if e.ReadOnly {
			return false
		}
		if !run {
			return !e.Collapsed() || e.blockSelected()
		}
	case "paste", "pasteAndMatchStyle":
		if e.ReadOnly {
			return false
		}
		if !run {
			return true
		}
	case "undo":
		if e.ReadOnly {
			return false
		}
		if !run {
			return len(e.undo) > 0
		}
	case "redo":
		if e.ReadOnly {
			return false
		}
		if !run {
			return len(e.redo) > 0
		}
	default:
		return false
	}
	return e.command(name)
}

func (e *Editor) handlePointer(ev ui.PointerEvent) {
	switch ev.Kind {
	case ui.PointerPress:
		wx, wy := ev.X+e.root.X, ev.Y+e.root.Y
		if ev.Button != 0 {
			return
		}
		p, side, ok := e.hit(wx, wy)
		if !ok {
			return
		}
		e.setTrigger(nil)
		e.setLinkOpen(false, "")
		if n := e.node(p.ID); n != nil && (e.inCodeBar(n, wy) || e.inGutter(n, wx, wy)) || e.onChip(wx, wy) {
			return
		}
		if n := e.node(p.ID); n != nil && e.marker(n, wx, wy) {
			switch n.Type {
			case "todo_list":
				e.ToggleChecked(n.ID)
				return
			case "callout":
				e.CycleTone(n.ID)
				return
			case "toggle_list":
				e.ToggleCollapsed(n.ID)
				return
			}
		}
		if n := e.node(p.ID); n != nil && !n.IsText() && ev.Mods&ui.Shift == 0 {
			if box, ok := e.box(n.ID); ok && wy >= box.Y && wy < box.Y+box.H {
				e.Select(p, p)
				e.reveal = ""
				e.BreakUndo()
				return
			}
		}
		e.pressed = ""
		if ev.Clicks == 1 {
			if link := e.linkUnder(p.ID, wx, wy); followable(link) {
				if ev.Mods&ui.Cmd != 0 {
					e.follow(link)
					return
				}
				if ev.Mods == 0 && (!e.ModClickLinks || e.ReadOnly) {
					e.pressed = link
				}
			}
		}
		switch {
		case ev.Clicks >= 3:
			n := e.node(p.ID)
			e.Select(Pos{p.ID, 0}, Pos{p.ID, textLen(n)})
		case ev.Clicks == 2:
			n := e.node(p.ID)
			if n.IsText() {
				a, b := wordAt([]rune(n.Delta().Plain()), p.Off)
				e.Select(Pos{p.ID, a}, Pos{p.ID, b})
			}
		case ev.Mods&ui.Shift != 0:
			e.Select(e.anchor, p)
			e.affinity = side
		default:
			e.Select(p, p)
			e.affinity = side
		}
		e.BreakUndo()
		e.dragging = ev.Clicks < 2
		e.notify()
	case ui.PointerMove:
		if !e.dragging {
			return
		}
		if p, side, ok := e.hit(ev.X+e.root.X, ev.Y+e.root.Y); ok && (p != e.focus || side != e.affinity) {
			e.pressed = ""
			e.Select(e.anchor, p)
			e.affinity = side
		}
	case ui.PointerRelease, ui.PointerCancel:
		canceled := ev.Kind == ui.PointerCancel
		if link := e.pressed; link != "" {
			e.pressed, e.dragging = "", false
			if !canceled {
				e.follow(link)
			}
			e.notify()
			return
		}
		if e.dragging {
			e.dragging = false
			e.notify()
		}
	}
}

// followable says whether a click can follow link: a link to a page or
// to a block of one, or a web or mail address.
func followable(link string) bool {
	_, page := doc.PageLinkID(link)
	return page || doc.SafeHref(link) != ""
}

func (e *Editor) follow(link string) {
	if id, ok := doc.PageLinkID(link); ok {
		if block := doc.LinkBlock(link); block != "" {
			at, moment := doc.LinkMoment(link)
			if !moment {
				at = -1
			}
			e.Host.OpenBlock(id, block, at)
		} else {
			e.Host.OpenPage(id)
		}
		return
	}
	if url := doc.SafeHref(link); url != "" {
		e.openURL(url)
	}
}

func (e *Editor) linkUnder(id string, wx, wy float32) string {
	n := e.node(id)
	l := e.layoutOf(n)
	r, ok := e.box(id)
	if n == nil || !n.IsText() || l == nil || !ok {
		return ""
	}
	x, y := wx-r.X-l.x, wy-r.Y-l.y
	at := 0
	for _, run := range n.Delta() {
		k := len([]rune(run.Text))
		if run.Attrs.Href != "" {
			for _, b := range l.layout.Selection(at, at+k) {
				if ui.Rect(b).Contains(ui.Point{X: x, Y: y}) {
					return run.Attrs.Href
				}
			}
		}
		at += k
	}
	return ""
}

func (e *Editor) linkAtPos(p Pos) string {
	n := e.node(p.ID)
	if n == nil || !n.IsText() {
		return ""
	}
	at := 0
	for _, r := range n.Delta() {
		l := len([]rune(r.Text))
		if p.Off >= at && p.Off < at+l {
			return r.Attrs.Href
		}
		at += l
	}
	return ""
}

func (e *Editor) command(name string) bool {
	switch name {
	case "copy", "cut":
		e.copySelection()
		if name == "cut" && (!e.Collapsed() || e.blockSelected()) {
			e.Backspace(false)
		}
		return true
	case "paste", "pasteAndMatchStyle":
		e.pasteClipboard(name == "pasteAndMatchStyle")
		return true
	case "selectAll":
		e.SelectAll()
		return true
	case "undo":
		e.Undo()
		return true
	case "redo":
		e.Redo()
		return true
	case "delete":
		e.Backspace(false)
		return true
	}
	return false
}

var emacsKeys = map[ui.Key]ui.Key{ui.KeyB: ui.KeyLeft, ui.KeyF: ui.KeyRight, ui.KeyP: ui.KeyUp, ui.KeyN: ui.KeyDown,
	ui.KeyH: ui.KeyBackspace, ui.KeyD: ui.KeyDelete, ui.KeyJ: ui.KeyEnter}

func (e *Editor) emacsKey(key ui.Key, shift bool) bool {
	switch key {
	case ui.KeyA:
		e.blockEdge(-1, false, shift)
	case ui.KeyE:
		e.blockEdge(1, false, shift)
	case ui.KeyK:
		n := e.focusNode()
		if e.ReadOnly || n == nil {
			break
		}
		e.Select(e.focus, e.focus)
		if off := e.focus.Off; off < textLen(n) {
			e.killed = string([]rune(n.Delta().Plain())[off:])
			e.Select(e.focus, Pos{n.ID, textLen(n)})
			e.Backspace(false)
		} else {
			e.Delete(false)
		}
	case ui.KeyY:
		e.insertInline(e.killed, "")
	case ui.KeyL:
		e.reveal = e.focus.ID
	default:
		return false
	}
	e.notify()
	return true
}

func ctrlKeys(ev ui.KeyEvent) ui.KeyEvent {
	if ev.Mods&^ui.Shift != ui.Ctrl {
		return ev
	}
	shift := ev.Mods & ui.Shift
	switch ev.Key {
	case ui.KeyLeft, ui.KeyRight, ui.KeyBackspace, ui.KeyDelete, ui.KeyUp, ui.KeyDown:
		ev.Mods = shift | ui.Alt
	case ui.KeyHome:
		ev.Key, ev.Mods = ui.KeyUp, shift|ui.Cmd
	case ui.KeyEnd:
		ev.Key, ev.Mods = ui.KeyDown, shift|ui.Cmd
	}
	return ev
}

func (e *Editor) key(ev ui.KeyEvent) bool {
	if runtime.GOOS != "darwin" {
		ev = ctrlKeys(ev)
	}
	if runtime.GOOS == "darwin" && ev.Mods&^ui.Shift == ui.Ctrl {
		if to, ok := emacsKeys[ev.Key]; ok {
			ev.Key, ev.Mods = to, ev.Mods&ui.Shift
		} else if e.emacsKey(ev.Key, ev.Mods&ui.Shift != 0) {
			return true
		}
	}
	if e.menuKey(ev) {
		return true
	}
	shift := ev.Mods&ui.Shift != 0
	cmd := ev.Mods&ui.Cmd != 0
	alt := ev.Mods&ui.Alt != 0
	switch ev.Key {
	case ui.KeyEnter:
		if cmd {
			return !shift && !alt && e.checkOrFold()
		}
		if shift {
			e.SoftBreak()
		} else {
			e.Enter()
		}
		return true
	case ui.KeyBackspace:
		if cmd {
			if n := e.focusNode(); n != nil && e.Collapsed() {
				start, _, _ := e.lineEdges(n, e.focus.Off, e.affinity)
				e.Select(Pos{n.ID, start}, e.focus)
			}
		}
		e.Backspace(alt)
		return true
	case ui.KeyDelete:
		e.Delete(alt)
		return true
	case ui.KeyTab:
		if ev.Mods&^ui.Shift != 0 {
			return false
		}
		if e.inCode() && !e.ReadOnly {
			e.indentCode(e.focusNode(), shift)
			return true
		}
		if shift {
			e.Outdent()
		} else {
			e.Indent()
		}
		return true
	case ui.KeyLeft, ui.KeyRight:
		dir := -1
		if ev.Key == ui.KeyRight {
			dir = 1
		}
		e.horizontal(dir, alt, cmd, shift)
		return true
	case ui.KeyUp, ui.KeyDown:
		dir := -1
		if ev.Key == ui.KeyDown {
			dir = 1
		}
		switch {
		case cmd:
			us := e.units()
			if dir < 0 {
				e.moveTo(Pos{us[0].ID, 0}, shift)
			} else {
				last := us[len(us)-1]
				e.moveTo(Pos{last.ID, textLen(last)}, shift)
			}
		case alt:
			e.blockEdge(dir, true, shift)
		default:
			e.vertical(dir, shift)
		}
		return true
	case ui.KeyHome:
		e.lineEdge(-1, shift)
		return true
	case ui.KeyEnd:
		e.lineEdge(1, shift)
		return true
	case ui.KeyEscape:
		if e.linkOpen {
			e.setLinkOpen(false, "")
			return true
		}
		if !e.Collapsed() {
			e.Select(e.focus, e.focus)
			return true
		}
		return false
	}
	if !cmd || alt {
		return false
	}
	switch ev.Key {
	case ui.KeyB:
		e.ToggleBold()
	case ui.KeyI:
		e.ToggleItalic()
	case ui.KeyU:
		e.ToggleUnderline()
	case ui.KeyE:
		e.ToggleCode()
	case ui.KeyX:
		if !shift {
			return false
		}
		e.ToggleStrike()
	case ui.KeyK:
		if e.Collapsed() || e.ReadOnly {
			return false
		}
		e.setLinkOpen(true, e.LinkAt())
	case ui.KeyZ:
		if shift {
			e.Redo()
		} else {
			e.Undo()
		}
	case ui.KeyA:
		e.SelectAll()
	default:
		return false
	}
	e.notify()
	return true
}

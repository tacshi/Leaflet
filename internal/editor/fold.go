package editor

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/rules"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func foldedHeading(n *doc.Node) bool { return n.Type == "heading" && n.Bool("collapsed") }

func headingLevel(n *doc.Node) int { return n.Int("level", 1) }

func ends(n, h *doc.Node) bool { return n.Type == "heading" && headingLevel(n) <= headingLevel(h) }

func (e *Editor) hidden() map[string]bool {
	size := len(e.shaped.entries)
	nodes := make([]*doc.Node, 0, size)
	folds := make([]rules.Fold, 0, size)
	var visit func(nodes []*doc.Node, depth int)
	visit = func(ns []*doc.Node, depth int) {
		for _, n := range ns {
			nodes = append(nodes, n)
			folds = append(folds, rules.Fold{Type: n.Type, Depth: depth, Level: headingLevel(n), Collapsed: n.Bool("collapsed")})
			if n.Type != "table" {
				visit(n.Children, depth+1)
			}
		}
	}
	visit(e.Content.Children, 0)
	hidden := rules.Hidden(folds)
	count := 0
	for _, h := range hidden {
		if h {
			count++
		}
	}
	out := make(map[string]bool, count)
	for i, h := range hidden {
		if h {
			out[nodes[i].ID] = true
		}
	}
	return out
}

func (e *Editor) folder(id string) *doc.Node {
	for loc := e.Content.Locate(id); loc != nil; {
		var by *doc.Node
		for _, n := range loc.Siblings[:loc.Index] {
			if by != nil && ends(n, by) {
				by = nil
			}
			if by == nil && foldedHeading(n) {
				by = n
			}
		}
		if by != nil && !ends(loc.Node, by) {
			return by
		}
		if loc.Parent == nil {
			return nil
		}
		loc = e.Content.Locate(loc.Parent.ID)
	}
	return nil
}

func (e *Editor) ToggleFold(id string) {
	n := e.node(id)
	if n == nil || n.Type != "heading" {
		return
	}
	n.Set("collapsed", !n.Bool("collapsed"))
	e.invalidate(id)
	if foldedHeading(n) {
		hid := e.hidden()
		if hid[e.anchor.ID] || hid[e.focus.ID] || e.folder(e.anchor.ID) != nil || e.folder(e.focus.ID) != nil {
			e.Select(Pos{id, textLen(n)}, Pos{id, textLen(n)})
		}
	}
	e.keepFold(n)
	e.changed()
}

func (e *Editor) keepFold(n *doc.Node) {
	folded := n.Bool("collapsed")
	for _, steps := range [][]snapshot{e.undo, e.redo, e.markRedo} {
		for _, s := range steps {
			for _, c := range []*doc.Content{s.content, s.after} {
				if c == nil {
					continue
				}
				if m := c.Find(n.ID); m != nil && m.Type == n.Type && m.Bool("collapsed") != folded {
					m.Set("collapsed", folded)
				}
			}
		}
	}
}

func (e *Editor) Reveal(id string) {
	opened := e.unfold(id)
	for _, h := range opened {
		e.keepFold(h)
	}
	if len(opened) > 0 {
		e.changed()
	}
}

func (e *Editor) unfold(id string) []*doc.Node {
	var opened []*doc.Node
	for h := e.folder(id); h != nil; h = e.folder(id) {
		h.Set("collapsed", false)
		e.invalidate(h.ID)
		opened = append(opened, h)
	}
	return opened
}

func (e *Editor) section(h *doc.Node) map[string]bool {
	out := map[string]bool{}
	loc := e.Content.Locate(h.ID)
	if loc == nil {
		return out
	}
	var add func(n *doc.Node)
	add = func(n *doc.Node) {
		out[n.ID] = true
		for _, k := range n.Children {
			add(k)
		}
	}
	for _, n := range loc.Siblings[loc.Index+1:] {
		if ends(n, h) {
			break
		}
		add(n)
	}
	return out
}

func (e *Editor) selectedUnits(a Pos) []*doc.Node {
	us := e.withSections()
	h := e.node(a.ID)
	if h == nil || !foldedHeading(h) || a.Off == 0 {
		return us
	}
	keep := e.section(h)
	out := make([]*doc.Node, 0, len(us))
	for _, n := range us {
		if !keep[n.ID] {
			out = append(out, n)
		}
	}
	return out
}

func (e *Editor) selectedEnd(us []*doc.Node, b Pos) int {
	ib := indexIn(us, b.ID)
	if ib < 0 || !foldedHeading(us[ib]) || b.Off == 0 || b.Off < textLen(us[ib]) {
		return ib
	}
	sec := e.section(us[ib])
	for ib+1 < len(us) && sec[us[ib+1].ID] {
		ib++
	}
	return ib
}

func (e *Editor) Headings() []*doc.Node {
	var out []*doc.Node
	e.Content.Walk(func(n, _ *doc.Node) {
		if n.Type == "heading" {
			out = append(out, n)
		}
	})
	return out
}

func (e *Editor) BlockTop(id string) (float32, bool) {
	if e.foldedAway(id) {
		return 0, false
	}
	if r, ok := e.box(id); ok {
		return r.Y, true
	}
	if r := e.laid[id]; r.H > 0 {
		return e.rootRect().Y + r.Y - e.laidTop, true
	}
	return 0, false
}

func (e *Editor) foldedAway(id string) bool {
	if e.hid[id] {
		return true
	}
	return (e.hidAt != e.gen || e.hid == nil) && e.folder(id) != nil
}

func (e *Editor) BlockRect(id string) (ui.Rect, bool) {
	r, ok := e.box(id)
	if !ok {
		r = e.laid[id]
		ok = r.H > 0
	}
	return r, ok && e.HasBlock(id) && !e.foldedAway(id)
}

const gutterWidth = 52

func (e *Editor) inGutter(n *doc.Node, wx, wy float32) bool {
	box, ok := e.box(n.ID)
	return ok && n.Type == "heading" && wx < box.X && wx >= box.X-gutterWidth && wy >= box.Y && wy < box.Y+box.H
}

func (e *Editor) headingGutter(id string, top func() float32, hovered *ui.Signal[bool]) {
	button := func(key string, iconName, label func() string, left float32, always func() bool, onClick func()) {
		btnHover := ui.NewSignal(false)
		b := ui.ButtonBase().Key(key).Style(
			style.Position(style.Absolute), style.Top(top), style.Left(left),
			style.Width(22), style.Height(22),
			style.Align(style.Center), style.Justify(style.Center),
			style.Radius(6),
			style.TextColor(style.Palette.TextMuted),
			style.Cursor(style.CursorPointer),
			style.Opacity(func() float32 {
				if btnHover.Get() || hovered.Get() || always() {
					return 1
				}
				return 0
			}),
			style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)),
		).Label(label).Tooltip(label).OnHover(func(in bool) { btnHover.Set(in) })
		b.Children(func() {
			ui.DynamicOn(iconName, func(name string) {
				ui.Icon(theme.Icon(name)).Style(style.FontSize(13))
			})
		})
		b.OnClick(func() {
			e.Focus()
			onClick()
		})
	}
	copied := func() bool { return e.copiedSig.Get() == id }
	button(
		"link:"+id,
		func() string {
			if copied() {
				return "check"
			}
			return "link"
		},
		func() string {
			if copied() {
				return locales.CommonCopied()
			}
			return locales.EditorCopyHeadingLink()
		},
		-gutterWidth,
		copied,
		func() {
			e.writeClipboard(e.Host.BlockLink(id))
			e.markCopied(id)
		},
	)
	folded := func() bool {
		e.trackBlock(id)
		n := e.viewNode(id)
		return n != nil && foldedHeading(n)
	}
	button(
		"fold:"+id,
		func() string {
			if folded() {
				return "chevron-right"
			}
			return "chevron-down"
		},
		func() string {
			if folded() {
				return locales.EditorUnfoldSection()
			}
			return locales.EditorFoldSection()
		},
		-26,
		folded,
		func() { e.ToggleFold(id) },
	)
}

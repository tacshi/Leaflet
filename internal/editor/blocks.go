package editor

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/i18n"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
	"leaflet/locales"
)

type tableKey struct {
	shape string
	edit  string
	ro    bool
	pal   *theme.Palette
	width float32
}

// tableBlock shows a table, made again as its shape, its look or the cell
// being edited change; the cells' text follows the document in place.
func (e *Editor) tableBlock(id string) {
	ui.DynamicOn(func() tableKey {
		e.trackBlock(id)
		e.cellEditSig.Get()
		pal := theme.Of()
		n := e.viewNode(id)
		if n == nil {
			return tableKey{}
		}
		rows, cols := doc.TableSize(n)
		edit := ""
		if strings.HasPrefix(e.cellEdit, id+":") {
			edit = e.cellEdit
		}
		return tableKey{
			shape: fmt.Sprint(rows, cols, doc.TableStyle(n), doc.TableAligns(n, cols)),
			edit:  edit, ro: e.ReadOnly, pal: pal,
			width: e.width - float32(e.viewDepth(id))*indentStep,
		}
	}, func(k tableKey) { e.tableView(id, k) })
}

func (e *Editor) tableView(id string, k tableKey) {
	n := e.node(id)
	if n == nil {
		return
	}
	rows, cols := doc.TableSize(n)
	if rows == 0 || cols == 0 {
		return
	}
	pal := k.pal
	colW := max((k.width-2)/float32(cols), 80)
	look := tableLook{lines: doc.TableStyle(n) == doc.TableLines, aligns: doc.TableAligns(n, cols), cols: cols}
	wrap := ui.Column().Key("table:" + id).Style(mygostyle.Gap(6))
	wrap.Children(func() {
		ui.ScrollView().Style(mygostyle.Direction(mygostyle.Horizontal), mygostyle.Overflow(mygostyle.ScrollX), mygostyle.Width(mygostyle.Fill)).Children(func() {
			var gridAttrs []mygostyle.Attr
			if !look.lines {
				gridAttrs = append(gridAttrs, mygostyle.Radius(8), mygostyle.BorderWidth(1), mygostyle.BorderColor(pal.Border), mygostyle.Overflow(mygostyle.Clip))
			}
			ui.Column().Style(gridAttrs...).Children(func() {
				for r := 0; r < rows; r++ {
					rowAttrs := []mygostyle.Attr{mygostyle.Align(mygostyle.Stretch)}
					if r > 0 {
						rowAttrs = append(rowAttrs, mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(look.rule(pal)))
					}
					if r == 0 && !look.lines {
						rowAttrs = append(rowAttrs, mygostyle.Background(pal.Ground))
					}
					ui.Row().Key(r).Style(rowAttrs...).Children(func() {
						for col := 0; col < cols; col++ {
							e.tableCell(id, r, col, colW, look, pal, k.edit)
						}
					})
				}
			})
		})
		if k.ro || k.edit == "" {
			return
		}
		r, col, ok := e.editedCell(n)
		if !ok {
			return
		}
		ui.Show(func() bool { return wrap.FocusWithin() }, func() {
			ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				small("add-row", "plus", locales.EditorTableRow(), locales.EditorTableRowBelow(), pal, func() {
					e.Edit(func(*doc.Content) { insertTableRow(e.node(id), r+1) })
				})
				small("add-col", "plus", locales.EditorTableColumn(), locales.EditorTableColumnAfter(), pal, func() {
					e.Edit(func(*doc.Content) { insertTableColumn(e.node(id), col+1) })
				})
				if rows > 1 {
					small("del-row", "minus", locales.EditorTableRow(), locales.EditorTableRemoveThisRow(), pal, func() {
						e.Edit(func(*doc.Content) { removeTableRow(e.node(id), r) })
						e.setCellEdit(cellKey(id, min(r, rows-2), col))
					})
				}
				if cols > 1 {
					small("del-col", "minus", locales.EditorTableColumn(), locales.EditorTableRemoveThisColumn(), pal, func() {
						e.Edit(func(*doc.Content) { removeTableColumn(e.node(id), col) })
						e.setCellEdit(cellKey(id, r, min(col, cols-2)))
					})
				}
				ui.Box().Style(mygostyle.Width(1), mygostyle.Height(16), mygostyle.Background(pal.Divider))
				for _, a := range tableAlignTools {
					align := a.align
					toggle("align-"+align, a.icon, "", a.hint(), look.align(col) == align, pal, func() {
						// Left is where a column's text starts anyway: the column goes back to aligning as Markdown's "---" does.
						to := align
						if to == doc.AlignLeft {
							to = ""
						}
						e.Edit(func(*doc.Content) { doc.SetTableAlign(e.node(id), col, to) })
					})
				}
				toggle("lines", "rows-3", locales.EditorTableSimpleLines(), locales.EditorTableSimpleLines(), look.lines, pal, func() {
					e.ToggleTableLines(id)
				})
			})
		})
	})
}

// tableLook is how a table draws: as a grid or with simple lines, and how
// each of its columns aligns.
type tableLook struct {
	lines  bool
	aligns []string
	cols   int
}

// rule colors the lines between a table's rows.
func (l tableLook) rule(pal *theme.Palette) mygostyle.Color {
	if l.lines {
		return pal.Divider
	}
	return pal.Border
}

// align is how column col aligns: left unless the table says otherwise.
func (l tableLook) align(col int) string {
	if col >= 0 && col < len(l.aligns) && l.aligns[col] != "" {
		return l.aligns[col]
	}
	return doc.AlignLeft
}

// textAlign is the alignment of column col's text.
func (l tableLook) textAlign(col int) mygostyle.Alignment {
	switch l.align(col) {
	case doc.AlignCenter:
		return mygostyle.Center
	case doc.AlignRight:
		return mygostyle.End
	}
	return mygostyle.Start
}

// padding is the room in a cell of column col: with simple lines, the
// outer columns' text lines up with the page's.
func (l tableLook) padding(col int) (start, end float32) {
	start, end = 10, 10
	if l.lines && col == 0 {
		start = 0
	}
	if l.lines && col == l.cols-1 {
		end = 0
	}
	return start, end
}

var tableAlignTools = []struct {
	align, icon string
	hint        func() string
}{
	{doc.AlignLeft, "text-align-start", locales.EditorTableAlignLeft},
	{doc.AlignCenter, "text-align-center", locales.EditorTableAlignCenter},
	{doc.AlignRight, "text-align-end", locales.EditorTableAlignRight},
}

// ToggleTableLines switches the table between a grid and simple lines, as
// one step to undo.
func (e *Editor) ToggleTableLines(id string) {
	n := e.node(id)
	if n == nil || n.Type != "table" || e.ReadOnly {
		return
	}
	e.Edit(func(*doc.Content) {
		style := doc.TableLines
		if doc.TableStyle(n) == doc.TableLines {
			style = ""
		}
		doc.SetTableStyle(n, style)
	})
}

func smallLook(pal *theme.Palette) []mygostyle.Attr {
	return []mygostyle.Attr{mygostyle.Height(24), mygostyle.Padding(0, 8), mygostyle.Gap(4), mygostyle.Radius(6), mygostyle.BorderWidth(1),
		mygostyle.BorderColor(pal.Divider), mygostyle.Background(pal.Surface), mygostyle.TextColor(pal.TextMuted), mygostyle.Align(mygostyle.Center),
		mygostyle.Hover(mygostyle.TextColor(pal.Text))}
}

func small(key, icon, label, hint string, pal *theme.Palette, onClick func()) {
	b := ui.ButtonBase().Key(key).Style(smallLook(pal)...).Label(hint).Tooltip(hint).KeepFocus()
	b.Children(func() {
		ui.Icon(theme.Icon(icon)).Style(mygostyle.FontSize(12))
		ui.Text(label).Style(mygostyle.FontSize(12))
	})
	b.OnClick(onClick)
}

// toggle is a small button like small's, lit while on; with no label, it
// shows its icon alone and says its hint.
func toggle(key, icon, label, hint string, on bool, pal *theme.Palette, onClick func()) {
	attrs := smallLook(pal)
	if label == "" {
		attrs = append(attrs, mygostyle.Padding(0, 6))
	}
	if on {
		attrs = append(attrs, mygostyle.Background(pal.AccentSoft), mygostyle.BorderColor(pal.AccentSoft), mygostyle.TextColor(pal.Text))
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(hint).Tooltip(hint).KeepFocus().Selected(on)
	b.Children(func() {
		ui.Icon(theme.Icon(icon)).Style(mygostyle.FontSize(12))
		if label != "" {
			ui.Text(label).Style(mygostyle.FontSize(12))
		}
	})
	b.OnClick(onClick)
}

const (
	cellNext = 1 + iota
	cellPrev
	cellDown
)

func cellKey(table string, r, col int) string { return fmt.Sprintf("%s:%d:%d", table, r, col) }

func (e *Editor) editedCell(n *doc.Node) (r, col int, ok bool) {
	rest, in := strings.CutPrefix(e.cellEdit, n.ID+":")
	if !in {
		return 0, 0, false
	}
	_, err := fmt.Sscanf(rest, "%d:%d", &r, &col)
	return r, col, err == nil
}

func (e *Editor) moveCell(n *doc.Node) {
	move := e.cellMove
	e.cellMove = 0
	r, col, ok := e.editedCell(n)
	if !ok {
		return
	}
	rows, cols := doc.TableSize(n)
	switch move {
	case cellNext:
		if col++; col == cols {
			col, r = 0, r+1
		}
		if r == rows {
			e.Edit(func(*doc.Content) { insertTableRow(n, rows) })
		}
	case cellPrev:
		if col--; col < 0 {
			col, r = cols-1, r-1
		}
		if r < 0 {
			r, col = 0, 0
		}
	case cellDown:
		if r++; r == rows {
			e.setCellEdit("")
			next := e.unitAfter(n.ID)
			if next == "" {
				p := newText("paragraph", nil)
				e.Edit(func(c *doc.Content) { _ = c.Insert(doc.Position{After: n.ID}, p) })
				next = p.ID
			}
			e.PlaceCaret(next, 0)
			e.Focus()
			return
		}
	}
	e.cellFocused = false
	e.setCellEdit(cellKey(n.ID, r, col))
}

// cellOf returns the cell at r, col of table id, and its paragraph.
func (e *Editor) cellOf(id string, r, col int) (cell, para *doc.Node) {
	n := e.viewNode(id)
	if n == nil {
		return nil, nil
	}
	cells := doc.TableCells(n)
	if r < len(cells) && col < len(cells[r]) {
		cell = cells[r][col]
	}
	if cell != nil && len(cell.Children) > 0 {
		para = cell.Children[0]
	}
	return cell, para
}

func (e *Editor) cellFont(para *doc.Node, r int) textFont {
	font := textFont{family: theme.PageFamily(""), size: e.Size * 0.88}
	if para != nil {
		font.family = theme.PageFamily(para.Delta().Plain())
	}
	if r == 0 {
		font.weight = 600
	}
	return font
}

func (e *Editor) tableCell(table string, r, col int, w float32, look tableLook, pal *theme.Palette, edit string) {
	key := fmt.Sprintf("cell:%d:%d", r, col)
	start, end := look.padding(col)
	attrs := []mygostyle.Attr{mygostyle.Width(w), mygostyle.Padding(8, end, 8, start)}
	if col > 0 && !look.lines {
		attrs = append(attrs, mygostyle.BorderWidth(0, 0, 0, 1), mygostyle.BorderColor(pal.Border))
	}
	box := ui.Box().Key(key).Style(attrs...)
	align := look.textAlign(col)
	id := cellKey(table, r, col)
	inner := w - start - end
	box.Children(func() {
		if e.ReadOnly || edit != id {
			e.cellView(table, r, col, inner, align, pal)
			return
		}
		e.cellEditor(table, r, col, align, pal)
	})
}

// cellShape lays a cell's text out at width.
func (e *Editor) cellShape(table string, r, col int, width float32, align mygostyle.Alignment, pal *theme.Palette) (*ui.TextLayout, []ui.Span, map[int]typeset, textFont) {
	_, para := e.cellOf(table, r, col)
	font := e.cellFont(para, r)
	if para == nil || para.Delta().Len() == 0 {
		return nil, nil, nil, font
	}
	spans, maths := e.spans(para, pal, font)
	return ui.ShapeRichTextWith(spans, font.attr(), ui.TextShape{Width: width, Align: align}), spans, maths, font
}

func (e *Editor) cellView(table string, r, col int, width float32, align mygostyle.Alignment, pal *theme.Palette) {
	height := func() float32 {
		e.trackBlock(table)
		l, _, _, font := e.cellShape(table, r, col, width, align, pal)
		h := font.size * 1.3
		if l != nil {
			h = max(h, l.Height)
		}
		return h
	}
	view := ui.Box().Key("view").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(height), mygostyle.Cursor(mygostyle.CursorText)).
		Label(func() string {
			e.trackBlock(table)
			if _, para := e.cellOf(table, r, col); para != nil {
				return para.Delta().Plain()
			}
			return ""
		})
	ui.Effect(func() {
		e.trackBlock(table)
		view.Repaint()
	})
	view.Draw(func(p *ui.Painter, rect ui.Rect) {
		l, spans, maths, _ := e.cellShape(table, r, col, width, align, pal)
		if l == nil {
			return
		}
		p.TextSpans(l, spans, rect.X, rect.Y, pal.Text)
		for _, line := range l.Lines {
			for _, g := range line.Glyphs {
				if m, ok := maths[g.Cluster]; ok && g.Object {
					paintMath(p, m, rect.X+g.X, rect.Y+g.Y)
				}
			}
		}
	})
	if !e.ReadOnly {
		view.OnClick(func() {
			e.cellFocused = false
			e.setCellEdit(cellKey(table, r, col))
		})
	}
}

func (e *Editor) cellEditor(table string, r, col int, align mygostyle.Alignment, pal *theme.Palette) {
	id := cellKey(table, r, col)
	_, para := e.cellOf(table, r, col)
	stored := ""
	if para != nil {
		stored = para.Delta().ToMarkdown()
	}
	e.cellFor, e.cellText, e.cellSaved = id, stored, stored
	text := ui.NewSignal(stored)
	font := e.cellFont(para, r)
	in := ui.TextAreaBase(text).
		OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyTab && k.Mods == 0:
				e.cellMove = cellNext
			case k.Key == ui.KeyTab && k.Mods == ui.Shift:
				e.cellMove = cellPrev
			case k.Key == ui.KeyEnter && k.Mods == 0:
				e.cellMove = cellDown
			default:
				return false
			}
			if n := e.node(table); n != nil {
				e.moveCell(n)
			}
			return true
		})
	in.Key("in").Style(font.attr(), mygostyle.TextColor(pal.Text), mygostyle.Width(mygostyle.Fill), mygostyle.TextAlign(align)).AutoFocus()
	in.OnFocus(func(on bool) {
		if on {
			e.cellFocused = true
		}
	})
	in.OnFocusLeave(func() {
		if e.cellMove == 0 && e.cellEdit == id {
			e.cellFocused = false
			e.setCellEdit("")
		}
	})
	last := stored
	// What the document holds of the cell, changed by others (an undo), shows.
	ui.Watch(func() string {
		e.trackBlock(table)
		if _, p := e.cellOf(table, r, col); p != nil {
			return p.Delta().ToMarkdown()
		}
		return ""
	}, func(md, _ string) {
		if md != e.cellSaved {
			e.cellSaved, e.cellText, last = md, md, md
			text.Set(md)
		}
	})
	ui.Watch(func() string { return text.Get() }, func(t, _ string) {
		if t == last {
			return
		}
		last = t
		n := e.viewNode(table)
		if n == nil {
			return
		}
		e.pushUndo(true)
		cell, _ := e.cellOf(table, r, col)
		if cell == nil {
			cell = doc.TableCellNode(r, col, nil)
			n.Children = append(n.Children, cell)
			doc.SortTableCells(n)
		}
		if len(cell.Children) == 0 {
			cell.Children = []*doc.Node{newText("paragraph", nil)}
		}
		cell.Children[0].SetDelta(doc.FromMarkdown(t))
		e.cellText = t
		e.cellSaved = cell.Children[0].Delta().ToMarkdown()
		e.changedCell(table)
	})
	selected := ui.NewSignal([2]int{})
	readSel := func() {
		from, to := in.TextSelection()
		selected.Set([2]int{from, to})
	}
	in.OnKeyUp(func(ui.KeyEvent) bool { readSel(); return false })
	in.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerRelease {
			readSel()
		}
	})
	ui.Show(func() bool {
		s := selected.Get()
		return s[0] != s[1] && in.Focused()
	}, func() {
		e.cellTools(in.Element, table, func() string {
			s := selected.Peek()
			runes := []rune(text.Peek())
			from, to := max(min(s[0], s[1], len(runes)), 0), min(max(s[0], s[1]), len(runes))
			return string(runes[from:to])
		}, pal)
	})
}

func (e *Editor) cellTools(in ui.Element, table string, quote func() string, pal *theme.Palette) {
	ui.AttachTo(in, ui.Placement{Side: ui.SideTop, Offset: 8}, func(bar ui.Element) {
		bar.Key("cell-tools").Style(mygostyle.Direction(mygostyle.Horizontal), mygostyle.Padding(4), mygostyle.Gap(2), mygostyle.Radius(9),
			mygostyle.Background(pal.Inverse), mygostyle.Shadow(mygostyle.BoxShadow{Y: 8, Blur: 24, Color: pal.Shadow}), mygostyle.Align(mygostyle.Center))
		text := func(key, icon, label string, iconOnly bool, fn func()) {
			b := ui.ButtonBase().Key(key).Style(mygostyle.Height(28), mygostyle.Padding(0, 9), mygostyle.Gap(6), mygostyle.Radius(6),
				mygostyle.TextColor(pal.OnInverse), mygostyle.Align(mygostyle.Center),
				mygostyle.Hover(mygostyle.Background(pal.OnInverse.Alpha(0.1)))).KeepFocus()
			b.Children(func() {
				ui.Icon(theme.Icon(icon)).Style(mygostyle.FontSize(14))
				if !iconOnly {
					ui.Text(label).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500))
				}
			})
			if iconOnly {
				b.Label(label).Tooltip(label)
			}
			b.OnClick(fn)
		}
		text("comment", "message-square", locales.CommonComment(), true, func() { e.Host.Comment(table, quote()) })
		text("ask", "sparkles", locales.EditorAskAgent(), false, func() { e.Host.AskAgent(table, quote()) })
	})
}

func shiftCells(n *doc.Node, key string, at, by int) {
	kept := n.Children[:0]
	for _, cell := range n.Children {
		switch p := cell.Int(key, 0); {
		case by < 0 && p == at:
			continue
		case p >= at:
			cell.Set(key, p+by)
		}
		kept = append(kept, cell)
	}
	n.Children = kept
}

func insertTableRow(n *doc.Node, at int) {
	rows, cols := doc.TableSize(n)
	at = min(max(at, 0), rows)
	shiftCells(n, "rowPosition", at, 1)
	for col := 0; col < cols; col++ {
		n.Children = append(n.Children, doc.TableCellNode(at, col, nil))
	}
	n.Set("rowsLen", rows+1)
	doc.SortTableCells(n)
}

func insertTableColumn(n *doc.Node, at int) {
	rows, cols := doc.TableSize(n)
	at = min(max(at, 0), cols)
	shiftCells(n, "colPosition", at, 1)
	for r := 0; r < rows; r++ {
		n.Children = append(n.Children, doc.TableCellNode(r, at, nil))
	}
	doc.ShiftTableAligns(n, at, 1)
	n.Set("colsLen", cols+1)
	doc.SortTableCells(n)
}

func removeTableRow(n *doc.Node, at int) {
	rows, _ := doc.TableSize(n)
	shiftCells(n, "rowPosition", at, -1)
	n.Set("rowsLen", rows-1)
}

func removeTableColumn(n *doc.Node, at int) {
	_, cols := doc.TableSize(n)
	shiftCells(n, "colPosition", at, -1)
	doc.ShiftTableAligns(n, at, -1)
	n.Set("colsLen", cols-1)
}

type ChartSeries = doc.ChartSeries

// ChartOf is the chart block n as a chart draws it: each series named, one
// without a name by its number in the app's language.
func ChartOf(n *doc.Node) (kind, title, caption string, labels []string, series []ChartSeries) {
	ch := doc.ChartOf(n)
	msgs := locales.In(i18n.Locale())
	for i := range ch.Series {
		ch.Series[i].Name = doc.SeriesName(msgs, i, ch.Series[i])
	}
	return ch.Kind, ch.Title, ch.Caption, ch.Labels, ch.Series
}

func FormatValue(v float64) string {
	if v == math.Trunc(v) && math.Abs(v) < 1e12 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func (e *Editor) chartBlock(id string) {
	n := e.node(id)
	if n == nil {
		return
	}
	pal := theme.Peek()
	kind, title, caption, labels, series := ChartOf(n)
	hovered := ui.NewSignal(false)
	card := ui.Column().Key("chart:"+id).Style(mygostyle.Padding(16, 18), mygostyle.Gap(10), mygostyle.Radius(10), mygostyle.BorderWidth(1),
		mygostyle.BorderColor(pal.Divider), mygostyle.Background(pal.Surface)).OnHover(func(in bool) { hovered.Set(in) })
	card.Children(func() {
		ui.Row().Style(mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Text(title).Style(mygostyle.FontWeight(650), mygostyle.FontSize(15), mygostyle.TextColor(pal.Text), mygostyle.Grow(1))
			if !e.ReadOnly {
				b := ui.ButtonBase().Key("edit").Style(mygostyle.Height(24), mygostyle.Padding(0, 8), mygostyle.Gap(4), mygostyle.Radius(6),
					mygostyle.TextColor(pal.TextMuted), mygostyle.Align(mygostyle.Center),
					mygostyle.Opacity(func() float32 {
						if hovered.Get() {
							return 1
						}
						return 0
					}),
					mygostyle.Hover(mygostyle.Background(pal.Hover)))
				b.Children(func() {
					ui.Icon(theme.Icon("pencil")).Style(mygostyle.FontSize(12))
					ui.Text(locales.EditorEditData()).Style(mygostyle.FontSize(12))
				})
				b.OnClick(func() { e.Host.EditBlock(id) })
			}
		})
		if len(labels) > 0 && len(series) > 0 {
			switch kind {
			case "line":
				lineChart(labels, series, pal)
			case "pie":
				pieChart(series, pal)
			default:
				barChart(labels, series, pal)
			}
		}
		if len(series) > 1 || kind == "pie" {
			legend(kind, labels, series, pal)
		}
		if caption != "" {
			ui.Text(caption).Style(mygostyle.FontSize(12), mygostyle.TextColor(pal.TextMuted))
		}
	})
}

var ChartColors = []string{"#2F9E8F", "#D9822B", "#B04A9A", "#5B8DEF", "#8C6D46"}

func seriesColors(pal *theme.Palette, n int) []mygostyle.Color {
	base := []mygostyle.Color{pal.Accent}
	for _, h := range ChartColors {
		base = append(base, mygostyle.Hex(h))
	}
	out := make([]mygostyle.Color, n)
	for i := range out {
		out[i] = base[i%len(base)]
	}
	return out
}

func sliceColors(pal *theme.Palette, n int) []mygostyle.Color {
	base := seriesColors(pal, 1+len(ChartColors))
	out := make([]mygostyle.Color, n)
	for i := range out {
		out[i] = base[SliceColor(i, n, len(base))]
	}
	return out
}

func SliceColor(i, n, k int) int {
	if i == n-1 && i > 0 && i%k == 0 {
		return 1 % k
	}
	return i % k
}

func legend(kind string, labels []string, series []ChartSeries, pal *theme.Palette) {
	names := []string{}
	if kind == "pie" {
		names = labels
	} else {
		for _, s := range series {
			names = append(names, s.Name)
		}
	}
	colors := seriesColors(pal, len(names))
	if kind == "pie" {
		colors = sliceColors(pal, len(names))
	}
	ui.Row().Style(mygostyle.Wrap(true), mygostyle.GapX(14), mygostyle.GapY(4)).Children(func() {
		for i, name := range names {
			ui.Row().Key(i).Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Box().Style(mygostyle.Width(9), mygostyle.Height(9), mygostyle.Radius(2), mygostyle.Background(colors[i]))
				ui.Text(name).Style(mygostyle.FontSize(12), mygostyle.TextColor(pal.TextMuted))
			})
		}
	})
}

func values(series []ChartSeries) []float64 {
	var out []float64
	for _, s := range series {
		out = append(out, s.Values...)
	}
	return out
}

func axisLabel(pal *theme.Palette) func(chart.Side, chart.Tick) {
	return func(_ chart.Side, t chart.Tick) {
		ui.Text(t.Label).Style(mygostyle.FontSize(12), mygostyle.TextColor(pal.TextMuted), mygostyle.NoWrap(true))
	}
}

func barChart(labels []string, series []ChartSeries, pal *theme.Palette) {
	lo, hi := chart.Extent(append(values(series), 0)...)
	y := chart.NewLinear(lo, hi).Nice(4)
	x := chart.NewBand(labels...).Padding(0.38, 0.1)
	ns := len(series)
	colors := seriesColors(pal, ns)
	tallest := -1
	if ns == 1 {
		for i, v := range series[0].Values {
			if tallest < 0 || v > series[0].Values[tallest] {
				tallest = i
			}
		}
	}
	chart.Plot(chart.Axes{Bottom: x.Ticks(), Label: axisLabel(pal), Gap: 6}, func(area ui.Element) {
		chart.RuleY(y.At(0), 1).Style(mygostyle.Background(pal.Divider))
		for i := range labels {
			band := x.Band(i)
			w := (band.Hi - band.Lo) / float32(ns)
			for si, s := range series {
				if i >= len(s.Values) {
					continue
				}
				v := s.Values[i]
				color := colors[si]
				if ns == 1 {
					color = pal.ChartMuted
					if i == tallest {
						color = pal.Accent
					}
				}
				span := chart.Span{Lo: band.Lo + w*float32(si) + w*0.06, Hi: band.Lo + w*float32(si+1) - w*0.06}
				chart.Rect(span, y.Span(0, v)).Style(mygostyle.Background(color), mygostyle.Radius(4))
				chart.Anchor(span.Mid(), y.At(max(v, 0)), mygostyle.Center, mygostyle.End, func() {
					ui.Text(FormatValue(v)).Style(mygostyle.FontSize(12), mygostyle.TextColor(pal.TextSecondary), mygostyle.NoWrap(true), mygostyle.Margin(0, 0, 3, 0))
				})
			}
		}
	}).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(220), mygostyle.Padding(18, 0, 0))
}

func lineChart(labels []string, series []ChartSeries, pal *theme.Palette) {
	lo, hi := chart.Extent(values(series)...)
	y := chart.NewLinear(lo, hi).Nice(3)
	x := chart.NewBand(labels...)
	ticks := y.Ticks(3)
	colors := seriesColors(pal, len(series))
	chart.Plot(chart.Axes{Left: ticks, Bottom: x.Ticks(), Label: axisLabel(pal), Gap: 8}, func(area ui.Element) {
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, t := range ticks {
				p.Line(r.X, chart.Y(r, t.At), r.X+r.W, chart.Y(r, t.At), 1, pal.Divider)
			}
			for si, s := range series {
				var xs, ys []float32
				for i, v := range s.Values {
					if i < len(labels) {
						xs, ys = append(xs, x.At(i)), append(ys, y.At(v))
					}
				}
				p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2.2, colors[si])
			}
		})
		for si, s := range series {
			for i, v := range s.Values {
				if i < len(labels) {
					chart.Point(x.At(i), y.At(v), 7, 7).Style(mygostyle.Radius(3.5), mygostyle.Background(colors[si]))
				}
			}
		}
	}).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(220))
}

func pieChart(series []ChartSeries, pal *theme.Palette) {
	vals := series[0].Values
	total := 0.0
	for _, v := range vals {
		total += max(v, 0)
	}
	if total == 0 {
		return
	}
	slices := chart.Pie(vals, 0.015)
	colors := sliceColors(pal, len(vals))
	ui.Box().Style(mygostyle.Height(200), mygostyle.Width(mygostyle.Fill)).Role(ui.RoleImage).Label(locales.EditorPieChart()).Draw(func(p *ui.Painter, r ui.Rect) {
		radius := min(r.H, r.W) / 2 * 0.9
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		for i, s := range slices {
			p.FillPath(chart.Sector(cx, cy, 0, radius, s), colors[i])
			if s.End-s.Start > 0.35 {
				lx, ly := chart.Polar(cx, cy, radius*0.62, s.Mid())
				share := []ui.Span{{Text: locales.EditorPieShare(max(vals[i], 0) / total), Style: mygostyle.Of(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Hex("#FFFFFF")), mygostyle.Font("Figtree"), mygostyle.FontFeatures("tnum"))}}
				l := ui.ShapeRichText(share, mygostyle.Of(), 0)
				p.TextSpans(l, share, lx-l.Width/2, ly-l.Height/2, mygostyle.Hex("#FFFFFF"))
			}
		}
	})
}

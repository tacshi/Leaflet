package editor

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/theme"
)

func page(e *Editor, texts ...string) []*doc.Node {
	var nodes []*doc.Node
	for _, s := range texts {
		nodes = append(nodes, newText("paragraph", doc.Delta{{Text: s}}))
	}
	e.Edit(func(c *doc.Content) { c.Children = nodes })
	return nodes
}

func TestUndoOnAReadOnlyPage(t *testing.T) {
	e, tt, _ := setup(t)
	tt.Type("hello")
	tt.Key(0, ui.KeyEnter)
	tt.Type("world")
	before := texts(e)
	e.ReadOnly = true
	tt.Key(ui.Cmd, ui.KeyZ)
	e.Undo()
	e.Redo()
	tt.Command("undo")
	if got := texts(e); !slices.Equal(got, before) {
		t.Errorf("read-only page went to %v", got)
	}
	e.ReadOnly = false
	e.Undo()
	if got := texts(e); slices.Equal(got, before) {
		t.Error("the steps were lost")
	}
}

func TestReplaceTextWithALineBreakIsOneStep(t *testing.T) {
	e, tt, _ := setup(t)
	tt.Type("hello")
	e.BreakUndo()
	e.ReplaceText(&ui.TextInputRange{Start: 1, End: 3}, "\n")
	if got := texts(e); !slices.Equal(got, []string{"paragraph:h", "paragraph:lo"}) {
		t.Fatalf("replaced as %v", got)
	}
	e.Undo()
	if got := texts(e); !slices.Equal(got, []string{"paragraph:hello"}) {
		t.Errorf("undone as %v", got)
	}
}

func TestReplacingASelectionIsOneStep(t *testing.T) {
	e, tt, _ := setup(t)
	tt.Type("hello world")
	e.BreakUndo()
	n := e.Content.Children[0]
	e.Select(Pos{n.ID, 6}, Pos{n.ID, 11})
	e.InsertText("there")
	if got := n.Delta().Plain(); got != "hello there" {
		t.Fatalf("replaced as %q", got)
	}
	e.Undo()
	if got := e.Content.Children[0].Delta().Plain(); got != "hello world" {
		t.Errorf("undone as %q", got)
	}
}

func TestPasteOnAnEmptyLineTakesOnlyItsKind(t *testing.T) {
	for _, tc := range []struct {
		typ  string
		data map[string]any
		text string
		want string
	}{
		{"heading", map[string]any{"level": 1}, "- a\n- b", "bulleted_list"},
		{"toggle_list", map[string]any{"collapsed": true}, "# T\nnext", "heading"},
		{"todo_list", map[string]any{"checked": true, "due": "2026-11-02"}, "1. a\n2. b", "numbered_list"},
	} {
		e, _, _ := setup(t)
		n := newText(tc.typ, nil)
		for k, v := range tc.data {
			n.Set(k, v)
		}
		e.Edit(func(c *doc.Content) { c.Children = []*doc.Node{n} })
		e.PlaceCaret(n.ID, 0)
		e.paste(tc.text)
		first := e.Content.Children[0]
		if first.Type != tc.want {
			t.Fatalf("%s: pasted as %v", tc.typ, texts(e))
		}
		for _, k := range doc.TypedKeys {
			if _, has := first.Data[k]; has != (tc.want == "heading" && k == "level") {
				t.Errorf("%s: pasted as %s with data %v", tc.typ, first.Type, first.Data)
			}
		}
		if len(e.units()) < 2 {
			t.Errorf("%s: what followed is hidden: %v", tc.typ, texts(e))
		}
	}
}

func TestStepsWithoutALayoutKeepClusters(t *testing.T) {
	for _, cluster := range []string{"👩‍👩‍👧", "🇯🇵", "e\u0301", "👍🏽"} {
		e, _, _ := setup(t)
		n := page(e, "a"+cluster+"b")[0]
		end := textLen(n)
		e.PlaceCaret(n.ID, end-1)
		e.Backspace(false)
		if got := n.Delta().Plain(); got != "ab" {
			t.Errorf("backspace over %q left %q", cluster, got)
		}
		n = page(e, "a"+cluster+"b")[0]
		e.PlaceCaret(n.ID, 1)
		e.Delete(false)
		if got := n.Delta().Plain(); got != "ab" {
			t.Errorf("delete of %q left %q", cluster, got)
		}
		n = page(e, "a"+cluster+"b")[0]
		e.PlaceCaret(n.ID, 1)
		e.layouts = map[string]*blockLayout{}
		e.horizontal(1, false, false, false)
		if p := e.Caret(); p.Off != end-1 {
			t.Errorf("right over %q went to %d, want %d", cluster, p.Off, end-1)
		}
		e.layouts = map[string]*blockLayout{}
		e.horizontal(-1, false, false, false)
		if p := e.Caret(); p.Off != 1 {
			t.Errorf("left over %q went to %d", cluster, p.Off)
		}
	}
}

func TestPasteOfTheSameTextFromAnotherApp(t *testing.T) {
	e, tt, _ := setup(t)
	nodes := page(e, "one", "two")
	nodes[1].Type = "quote"
	e.Select(Pos{nodes[0].ID, 0}, Pos{nodes[1].ID, 3})
	tt.Command("copy")
	text := tt.Clipboard()
	end := newText("paragraph", nil)
	e.Edit(func(c *doc.Content) { c.Children = append(c.Children, end) })
	e.PlaceCaret(end.ID, 0)
	tt.Command("paste")
	if got := texts(e); !slices.Equal(got, []string{"paragraph:one", "quote:two", "paragraph:one", "quote:two"}) {
		t.Fatalf("own copy pasted as %v", got)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(text)))))
	clip.blocks[0].SetDelta(doc.Delta{{Text: "stale"}})
	end = newText("paragraph", nil)
	e.Edit(func(c *doc.Content) { c.Children = []*doc.Node{end} })
	e.PlaceCaret(end.ID, 0)
	tt.Command("paste")
	if got := texts(e); slices.Contains(got, "paragraph:stale") {
		t.Errorf("another app's copy pasted Leaflet's blocks: %v", got)
	}
}

func TestEditThatEmptiesThePage(t *testing.T) {
	e, tt, _ := setup(t)
	sub := &doc.Node{ID: doc.NewBlockID(), Type: "subpage", Data: map[string]any{"page_id": "P"}}
	e.Edit(func(c *doc.Content) { c.Children = []*doc.Node{sub} })
	e.PlaceCaret(sub.ID, 0)
	e.Edit(func(c *doc.Content) { c.Remove(sub.ID) })
	tt.Frame()
	tt.Type("x")
	if got := texts(e); !slices.Equal(got, []string{"paragraph:x"}) {
		t.Errorf("page %v", got)
	}
}

func bigPage(b testing.TB, n int) *Editor {
	b.Helper()
	e := New(doc.Empty(), &fakeHost{})
	var nodes []*doc.Node
	for i := range n {
		p := newText("bulleted_list", doc.Delta{{Text: fmt.Sprintf("line %d", i)}})
		if i%4 == 0 {
			p.Children = []*doc.Node{newText("bulleted_list", doc.Delta{{Text: "nested"}})}
		}
		nodes = append(nodes, p)
	}
	e.Content.Children = nodes
	e.SelectAll()
	return e
}

func BenchmarkSelectedText(b *testing.B) {
	for _, n := range []int{2000, 8000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			e := bigPage(b, n)
			for b.Loop() {
				e.SelectedText()
				e.SelectedBlocks()
			}
		})
	}
}

func BenchmarkCopyAndDeleteSelection(b *testing.B) {
	for _, n := range []int{2000, 8000} {
		b.Run(fmt.Sprint("copy/", n), func(b *testing.B) {
			e := bigPage(b, n)
			for b.Loop() {
				e.copyText()
				e.copyBlocks()
			}
		})
		b.Run(fmt.Sprint("delete/", n), func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				e := bigPage(b, n)
				b.StartTimer()
				e.deleteSelection()
			}
		})
	}
}

func TestTabOverASelectionIsLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("times keys")
	}
	tab := func(n int) time.Duration {
		e := bigPage(t, n)
		best := time.Duration(math.MaxInt64)
		for range 3 {
			runtime.GC()
			start := time.Now()
			for runs := 1; ; runs++ {
				e.Indent()
				e.Outdent()
				if took := time.Since(start); took >= 32*time.Millisecond {
					best = min(best, took/time.Duration(runs))
					break
				}
			}
		}
		return best
	}
	small, large := tab(500), tab(4000)
	if large > 24*small {
		t.Errorf("Tab over 500 blocks takes %v, over 4000 %v", small, large)
	}
}

func BenchmarkTypeOnLongPage(b *testing.B) {
	for _, n := range []int{1000, 3000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			e := New(doc.Empty(), &fakeHost{})
			e.SetWidth(500)
			var nodes []*doc.Node
			for i := range n {
				nodes = append(nodes, newText("paragraph", doc.Delta{{Text: fmt.Sprintf("%d ", i) + strings.Repeat("words of a line ", 12)}}))
			}
			e.Content.Children = nodes
			tt := newTester(b, func() {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20)).Children(func() { e.View() })
			}, 600, 400)
			tt.Frame()
			e.PlaceCaret(nodes[n/2].ID, 3)
			tt.Frame()
			for b.Loop() {
				e.InsertText("x")
				tt.Frame()
			}
		})
	}
}

func TestChangeWhileBuildingKeepsOrder(t *testing.T) {
	e := bigPage(t, 8)
	e.building = true
	e.order, e.depths = unitOrder(e.walkUnits(e.hid)), e.blockDepths()
	item := newText("bulleted_list", doc.Delta{{Text: "new"}})
	last := e.Content.Children[len(e.Content.Children)-1]
	last.Children = append(last.Children, item)
	e.changed()
	if e.order == nil || e.depths == nil {
		t.Fatal("the change dropped the blocks' places")
	}
	if d := e.depth(item.ID); d != 1 || e.index(item.ID) != len(e.units())-1 {
		t.Errorf("the new item at depth %d, place %d", d, e.index(item.ID))
	}
	e.building = false
	e.changed()
	if e.order != nil {
		t.Error("a change after the build kept the places of the one before")
	}
}

func TestLookChangesTheLayout(t *testing.T) {
	t.Cleanup(func() { theme.Look(false, "") })
	e, tt, _ := setup(t)
	tt.Type("a link")
	n := e.Content.Children[0]
	e.Select(Pos{n.ID, 2}, Pos{n.ID, 6})
	e.SetLink("https://example.com")
	tt.Frame()
	before := e.layoutOf(n)
	for _, look := range []struct {
		sepia  bool
		accent string
	}{{false, "Green"}, {true, "Green"}} {
		theme.Look(look.sepia, look.accent)
		tt.Frame()
		after := e.layoutOf(n)
		if after == before || after.pal == before.pal || after.pal.Accent != theme.Accents[5].Light {
			t.Errorf("sepia %v, %s: the layout is of the palette before", look.sepia, look.accent)
		}
		before = after
	}
}

func TestLineKeysTakeTheLineShown(t *testing.T) {
	e, tt, _ := setup(t)
	e.SetWidth(120)
	tt.Type("alpha beta gamma delta epsilon")
	tt.Frame()
	n := e.Content.Children[0]
	lines := e.layoutOf(n).layout.Lines
	if len(lines) != 3 || lines[1].Start != 11 || lines[1].End != 23 {
		t.Fatalf("lines %+v", lines)
	}
	at := func(want int, line int) {
		t.Helper()
		if e.focus.Off != want {
			t.Errorf("caret at %d, want %d", e.focus.Off, want)
		}
		cr, _ := e.caretRect(e.focus)
		box, _ := e.box(n.ID)
		if y := cr.Y - box.Y - e.layoutOf(n).y; y != lines[line].Y {
			t.Errorf("caret at %d shows on the line at %v, want %v", want, y, lines[line].Y)
		}
	}
	tt.Key(0, ui.KeyHome)
	at(23, 2)
	e.PlaceCaret(n.ID, 14)
	tt.Key(0, ui.KeyEnd)
	at(23, 1)
	tt.Key(0, ui.KeyHome)
	at(11, 1)
	tt.Key(ui.Alt, ui.KeyDown)
	at(30, 2)
	tt.Key(ui.Alt, ui.KeyUp)
	at(0, 0)
	if runtime.GOOS != "darwin" {
		return
	}
	e.PlaceCaret(n.ID, 14)
	tt.Key(ui.Cmd, ui.KeyRight)
	at(23, 1)
	tt.Key(ui.Cmd, ui.KeyLeft)
	at(11, 1)
	e.PlaceCaret(n.ID, 14)
	tt.Key(ui.Cmd, ui.KeyBackspace)
	if got := n.Delta().Plain(); got != "alpha beta ma delta epsilon" {
		t.Errorf("after Cmd-Backspace %q", got)
	}
}

func TestArrowsInRightToLeftText(t *testing.T) {
	e, tt, _ := setup(t)
	tt.Type("שלום עולם")
	tt.Frame()
	n := e.Content.Children[0]
	if !e.rtl(n) {
		t.Fatal("the paragraph reads left to right")
	}
	e.PlaceCaret(n.ID, 0)
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyLeft)
	if e.focus.Off != 2 {
		t.Errorf("after Left twice, the caret is at %d", e.focus.Off)
	}
	tt.Key(0, ui.KeyRight)
	if e.focus.Off != 1 {
		t.Errorf("after Right, the caret is at %d", e.focus.Off)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	if e.focus.Off != 4 {
		t.Errorf("after Alt-Left, the caret is at %d, the end of the word", e.focus.Off)
	}
}

func TestCompositionOnABlockSelectedWhole(t *testing.T) {
	e, tt, _ := setup(t)
	nodes := page(e, "first")
	div := &doc.Node{ID: doc.NewBlockID(), Type: "divider"}
	e.Edit(func(c *doc.Content) { c.Children = append(c.Children, div) })
	e.PlaceCaret(div.ID, 0)
	tt.Frame()
	tt.Compose("ni", 2)
	if got := texts(e); !e.marked || !slices.Equal(got, []string{"paragraph:first", "divider:", "paragraph:ni"}) {
		t.Errorf("composing on the divider: %v, marked %v", got, e.marked)
	}
	tt.Type("你")
	if got := texts(e); !slices.Equal(got, []string{"paragraph:first", "divider:", "paragraph:你"}) {
		t.Errorf("composed on the divider: %v", got)
	}
	e.Undo()
	if got := texts(e); !slices.Equal(got, []string{"paragraph:first", "divider:"}) {
		t.Errorf("after undo %v", got)
	}
	e.Select(Pos{nodes[0].ID, 2}, Pos{div.ID, 0})
	tt.Frame()
	tt.Compose("a", 1)
	if got := texts(e); !e.marked || !slices.Equal(got, []string{"paragraph:fia"}) {
		t.Errorf("composing over the selection: %v, marked %v", got, e.marked)
	}
	tt.Type("啊")
	if got := texts(e); !slices.Equal(got, []string{"paragraph:fi啊"}) {
		t.Errorf("composed over a selection ending on the divider: %v", got)
	}
}

func TestBoundsForRangeDuringComposition(t *testing.T) {
	e, tt, _ := setup(t)
	nodes := page(e, "first paragraph", "转述不冒充已读原表。")
	n := nodes[1]
	e.PlaceCaret(n.ID, textLen(n))
	tt.Frame()
	before, _, ok := e.BoundsForRange(ui.TextInputRange{Start: utf16Off(n, textLen(n)), End: utf16Off(n, textLen(n))})
	if !ok || before.X <= 0 || before.Y <= 0 {
		t.Fatalf("before compose: ok=%v rect=%+v", ok, before)
	}

	// Simulate macOS NSTextInputClient calling firstRectForCharacterRange:
	// synchronously right after setMarkedText:, before the next frame runs View.
	e.SetMarkedText(nil, "d", ui.TextInputRange{Start: 1, End: 1})
	mr, marked := e.MarkedRange()
	if !marked {
		t.Fatal("expected marked range after SetMarkedText")
	}
	b1, actual1, ok := e.BoundsForRange(mr)
	if !ok || actual1 != mr {
		t.Fatalf("BoundsForRange(%+v) after SetMarkedText(d) before frame: ok=%v actual=%+v rect=%+v", mr, ok, actual1, b1)
	}
	if b1.X < before.X-2 || b1.Y < before.Y-4 || b1.Y > before.Y+4 || b1.W <= 0 || b1.H <= 0 {
		t.Errorf("bounds after SetMarkedText(d) = %+v, before = %+v", b1, before)
	}

	e.SetMarkedText(nil, "d h s", ui.TextInputRange{Start: 5, End: 5})
	mr, _ = e.MarkedRange()
	b2, actual2, ok := e.BoundsForRange(mr)
	if !ok || actual2 != mr {
		t.Fatalf("BoundsForRange(%+v) after SetMarkedText(d h s) before frame: ok=%v actual=%+v rect=%+v", mr, ok, actual2, b2)
	}
	if b2.W <= b1.W || b2.Y < before.Y-4 || b2.Y > before.Y+4 {
		t.Errorf("bounds after SetMarkedText(d h s) = %+v, want wider than %+v on same line", b2, b1)
	}
	if idx, ok := e.IndexForPoint(ui.Point{X: b2.X + b2.W/2, Y: b2.Y + b2.H/2}); !ok || idx < mr.Start || idx > mr.End {
		t.Errorf("IndexForPoint inside marked text before frame: ok=%v idx=%d want in [%d,%d]", ok, idx, mr.Start, mr.End)
	}

	// Verify Tester's IME caret stays at the focused block rather than falling
	// back to the root editor column during composition.
	tt.Compose("d h s", 5)
	caret, active := tt.TextCaret()
	if !active {
		t.Fatal("expected active text input during composition")
	}
	if caret.X < e.root.X+before.X-2 || caret.Y < e.root.Y+before.Y-4 || caret.H > 60 {
		t.Errorf("IME caret during compose = %+v, root=%+v before=%+v", caret, e.root, before)
	}
}

func TestEmojiUTF16CompositionBoundsAndHitTesting(t *testing.T) {
	e, tt, _ := setup(t)
	// 3 supplementary-plane emojis = 3 runes, 6 UTF-16 units; " Launch " = 8 runes, 8 UTF-16 units.
	// Total prefix: 11 runes, 14 UTF-16 units.
	nodes := page(e, "🚀🧪🎨 Launch ")
	n := nodes[0]
	e.PlaceCaret(n.ID, textLen(n))
	tt.Frame()

	if sel := e.Selection(); sel.Range.Start != 14 || sel.Range.End != 14 {
		t.Fatalf("caret after emoji prefix: UTF-16 selection = %+v, want {14 14}", sel)
	}
	if got, actual := e.TextForRange(ui.TextInputRange{Start: 0, End: 4}); got != "🚀🧪" || actual != (ui.TextInputRange{Start: 0, End: 4}) {
		t.Fatalf("TextForRange({0,4}) = %q, %+v; want %q, {0,4}", got, actual, "🚀🧪")
	}
	// Mid-surrogate query (offset 1 inside 🚀) snaps consistently to start of 🚀 (offset 0).
	if got, actual := e.TextForRange(ui.TextInputRange{Start: 1, End: 4}); got != "🚀🧪" || actual != (ui.TextInputRange{Start: 0, End: 4}) {
		t.Fatalf("mid-surrogate TextForRange({1,4}) = %q, %+v; want %q, {0,4}", got, actual, "🚀🧪")
	}

	bEmojiPrefix, actualEmoji, ok := e.BoundsForRange(ui.TextInputRange{Start: 0, End: 6})
	if !ok || actualEmoji != (ui.TextInputRange{Start: 0, End: 6}) || bEmojiPrefix.W <= 0 {
		t.Fatalf("emoji prefix bounds = %+v actual=%+v ok=%v", bEmojiPrefix, actualEmoji, ok)
	}
	bBefore, _, ok := e.BoundsForRange(ui.TextInputRange{Start: 14, End: 14})
	if !ok || bBefore.X <= bEmojiPrefix.X {
		t.Fatalf("caret bounds after prefix = %+v, emoji prefix = %+v", bBefore, bEmojiPrefix)
	}

	// Compose preedit containing both BMP ("火", 1 UTF-16 unit) and surrogate-pair ("🔥", 2 UTF-16 units),
	// with caret first placed between them (selected UTF-16 offset 1 -> document UTF-16 offset 15, rune 12).
	e.SetMarkedText(nil, "火🔥", ui.TextInputRange{Start: 1, End: 1})
	mr, marked := e.MarkedRange()
	if !marked || mr != (ui.TextInputRange{Start: 14, End: 17}) {
		t.Fatalf("MarkedRange = %+v (marked=%v), want {14 17}", mr, marked)
	}
	if e.focus.Off != 12 {
		t.Fatalf("rune caret during composition = %d, want 12", e.focus.Off)
	}
	if sel := e.Selection(); sel.Range != (ui.TextInputRange{Start: 15, End: 15}) {
		t.Fatalf("Selection between BMP and emoji in preedit = %+v, want {15 15}", sel)
	}
	if got, actual := e.TextForRange(mr); got != "火🔥" || actual != mr {
		t.Fatalf("TextForRange(marked) = %q, %+v", got, actual)
	}

	bMarked, actualMarked, ok := e.BoundsForRange(mr)
	if !ok || actualMarked != mr {
		t.Fatalf("BoundsForRange(marked) = %+v actual=%+v ok=%v", bMarked, actualMarked, ok)
	}
	if bMarked.X < bBefore.X-2 || bMarked.Y < bBefore.Y-4 || bMarked.Y > bBefore.Y+4 || bMarked.W <= 0 || bMarked.H <= 0 {
		t.Errorf("marked bounds after emojis = %+v, before = %+v", bMarked, bBefore)
	}
	bMidCaret, _, ok := e.BoundsForRange(ui.TextInputRange{Start: 15, End: 15})
	if !ok || bMidCaret.X <= bMarked.X || bMidCaret.X >= bMarked.X+bMarked.W {
		t.Errorf("caret between 火 and 🔥 at X=%v, expected strictly inside [%v, %v]", bMidCaret.X, bMarked.X, bMarked.X+bMarked.W)
	}

	// Hit-testing returns UTF-16 code-unit offsets across surrogate pairs and marked text.
	if idx, ok := e.IndexForPoint(ui.Point{X: bEmojiPrefix.X + 1, Y: bEmojiPrefix.Y + bEmojiPrefix.H/2}); !ok || idx != 0 {
		t.Errorf("IndexForPoint at start of first emoji = %d (ok=%v), want 0", idx, ok)
	}
	if idx, ok := e.IndexForPoint(ui.Point{X: bEmojiPrefix.X + bEmojiPrefix.W - 1, Y: bEmojiPrefix.Y + bEmojiPrefix.H/2}); !ok || (idx != 4 && idx != 6) {
		t.Errorf("IndexForPoint near end of 3-emoji run = %d (ok=%v), want UTF-16 boundary 4 or 6", idx, ok)
	}
	if idx, ok := e.IndexForPoint(ui.Point{X: bMidCaret.X, Y: bMarked.Y + bMarked.H/2}); !ok || idx != 15 {
		t.Errorf("IndexForPoint at mid-preedit caret = %d (ok=%v), want UTF-16 offset 15", idx, ok)
	}

	// Drive full Tester IME composition and commit with surrogate pairs.
	tt.Compose("火🔥", 3)
	caret, active := tt.TextCaret()
	if !active || caret.X < e.root.X+bBefore.X-2 {
		t.Errorf("TextCaret after emoji composition = %+v (active=%v), root=%+v before=%+v", caret, active, e.root, bBefore)
	}
	e.ReplaceText(nil, "火箭✨")
	tt.Frame()
	if got := n.Delta().Plain(); got != "🚀🧪🎨 Launch 火箭✨" {
		t.Fatalf("after commit plain = %q", got)
	}
	// "🚀🧪🎨 Launch " (14) + "火箭" (2) + "✨" (1, U+2728 BMP) = 17 UTF-16 units; append 🚀 (2) -> 19.
	if sel := e.Selection(); sel.Range != (ui.TextInputRange{Start: 17, End: 17}) {
		t.Errorf("selection after commit = %+v, want {17 17}", sel)
	}
}

func TestBoundsForRangeNewBlockAndWrapBeforeFrame(t *testing.T) {
	e, tt, _ := setup(t)
	page(e, "first")
	div := &doc.Node{ID: doc.NewBlockID(), Type: "divider"}
	e.Edit(func(c *doc.Content) { c.Children = append(c.Children, div) })
	e.PlaceCaret(div.ID, 0)
	tt.Frame()
	divRel, ok := e.knownRel(div.ID)
	if !ok {
		t.Fatal("expected divider geometry after frame")
	}

	// Composing on a divider inserts a brand-new paragraph before any frame builds it.
	e.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
	mr, marked := e.MarkedRange()
	if !marked {
		t.Fatal("expected marked range on newly created paragraph")
	}
	b, actual, ok := e.BoundsForRange(mr)
	if !ok || actual != mr {
		t.Fatalf("BoundsForRange on new block before frame: ok=%v actual=%+v rect=%+v", ok, actual, b)
	}
	if b.Y < divRel.Y+divRel.H || b.W <= 0 || b.H <= 0 {
		t.Errorf("new block bounds = %+v, want below divider %+v", b, divRel)
	}

	// Narrow width so marked text wraps onto a second line; first-line rect and actual range should match line 1.
	tt.Frame()
	e.SetWidth(120)
	e.SetMarkedText(nil, "alpha beta gamma delta epsilon", ui.TextInputRange{Start: 30, End: 30})
	mr, _ = e.MarkedRange()
	wrapped, actual, ok := e.BoundsForRange(mr)
	if !ok || actual.Start != mr.Start || actual.End >= mr.End || wrapped.W <= 0 || wrapped.H <= 0 {
		t.Errorf("wrapped BoundsForRange(%+v) = rect:%+v actual:%+v ok:%v", mr, wrapped, actual, ok)
	}
}

func TestBoundsForRangeScrolledComposition(t *testing.T) {
	freshClipboard(t)
	e := New(doc.Empty(), &fakeHost{})
	e.SetWidth(500)
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("第%d段：转述不冒充已读原表。", i))
	}
	nodes := page(e, lines...)
	tt := newTester(t, func() {
		ui.ScrollView().Key("page-scroll").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(40, 200, 160)).Children(func() {
				e.View()
			})
		})
	}, 1000, 400)
	e.Focus()
	tt.Frame()
	n := nodes[35]
	e.PlaceCaret(n.ID, textLen(n))
	tt.Frame()
	tt.Frame()
	if e.root.Y >= 0 {
		t.Fatalf("expected page to scroll so root.Y < 0, got root=%+v", e.root)
	}
	box, ok := e.box(n.ID)
	if !ok || box.Y < 0 || box.Y > 400 {
		t.Fatalf("expected focused block visible in viewport [0,400], got ok=%v box=%+v", ok, box)
	}

	tt.Compose("d h s", 5)
	caret, active := tt.TextCaret()
	if !active {
		t.Fatal("expected active text input while composing in scrolled page")
	}
	if caret.X < box.X+40 || caret.Y < box.Y || caret.Y > box.Y+box.H || caret.H <= 0 || caret.H > 60 {
		t.Errorf("scrolled IME caret = %+v, want inside visible block %+v (root=%+v)", caret, box, e.root)
	}
}

func TestWordAtTakesClusters(t *testing.T) {
	rs := []rune("café au lait 🇯🇵!")
	for _, tc := range []struct{ off, from, to int }{
		{2, 0, 5}, {5, 0, 5}, {6, 6, 8}, {13, 9, 13}, {14, 14, 16}, {16, 16, 17},
	} {
		if a, b := wordAt(rs, tc.off); a != tc.from || b != tc.to {
			t.Errorf("at %d: %q, want %q", tc.off, string(rs[a:b]), string(rs[tc.from:tc.to]))
		}
	}
}

func TestWordStepsTakeClusters(t *testing.T) {
	rs := []rune("a ‼️ #️⃣ x")
	for _, tc := range []struct{ off, start, end int }{
		{0, 0, 1}, {1, 0, 2}, {2, 0, 4}, {4, 2, 5}, {5, 4, 8}, {8, 5, 10}, {9, 8, 10}, {10, 9, 10},
	} {
		if got := wordStart(rs, tc.off); got != tc.start {
			t.Errorf("word start from %d: %d, %q", tc.off, got, string(rs[got:tc.off]))
		}
		if got := wordEnd(rs, tc.off); got != tc.end {
			t.Errorf("word end from %d: %d, %q", tc.off, got, string(rs[tc.off:got]))
		}
	}
}

func TestCopyNestsAsMarkdown(t *testing.T) {
	e := New(doc.Empty(), &fakeHost{})
	parent := newText("numbered_list", doc.Delta{{Text: "Parent"}})
	child := newText("bulleted_list", doc.Delta{{Text: "child"}})
	parent.Children = []*doc.Node{child}
	tg := newText("toggle_list", doc.Delta{{Text: "More"}})
	inner := newText("paragraph", doc.Delta{{Text: "inside"}})
	tg.Children = []*doc.Node{inner}
	e.Edit(func(c *doc.Content) { c.Children = []*doc.Node{parent, tg} })
	e.Select(Pos{parent.ID, 0}, Pos{inner.ID, 6})
	got := e.copyText()
	if !strings.Contains(got, "1. Parent\n   - child") || !strings.Contains(got, "<summary>More</summary>") {
		t.Errorf("copied %q", got)
	}
	back := doc.MarkdownBlocks(got)
	if len(back) != 2 || len(back[0].Children) != 1 || back[0].Children[0].Type != "bulleted_list" ||
		back[1].Type != "toggle_list" || len(back[1].Children) != 1 || back[1].Children[0].Delta().Plain() != "inside" {
		t.Errorf("%q reads back as %+v", got, back)
	}
}

func TestLinkEditorMakesLinksThatOpen(t *testing.T) {
	e, tt, _ := setup(t)
	nodes := page(e, "see the site")
	e.Select(Pos{nodes[0].ID, 8}, Pos{nodes[0].ID, 12})
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("example.com")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d := nodes[0].Delta(); len(d) != 2 || d[1].Attrs.Href != "https://example.com" || e.linkOpen {
		t.Errorf("linked %+v, editor open %v", d, e.linkOpen)
	}
}

func TestMenuKeysChooseFromTheMenuOpen(t *testing.T) {
	e, tt, host := setup(t)
	tt.Type("/")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Type(" ")
	e.InsertText("@")
	e.key(ui.KeyEvent{Key: ui.KeyEnter})
	if len(host.picked) != 0 {
		t.Errorf("Enter in the @ menu picked %+v, of the / menu", host.picked)
	}
}

func TestFullWidthShortcuts(t *testing.T) {
	for _, tc := range []struct {
		typed string
		opens bool
	}{
		{"／", true}, {"＠", true}, {"会議は＠", true}, {"、", true}, {"苹果、", false}, {"a／", false},
	} {
		e, tt, _ := setup(t)
		tt.Type(tc.typed)
		if got := e.Trigger() != nil; got != tc.opens {
			t.Errorf("%q opens a menu: %v", tc.typed, got)
		}
	}
	e, tt, host := setup(t)
	tt.Type("、he")
	if tr := e.Trigger(); tr == nil || tr.Kind != '/' || tr.Query != "he" {
		t.Fatalf("trigger %+v", tr)
	}
	tt.Key(0, ui.KeyEnter)
	if len(host.picked) != 1 {
		t.Errorf("picked %v", host.picked)
	}
	for typed, want := range map[string]string{"＃　标题": "heading:标题", "１．　一": "numbered_list:一", "－－－": "divider:"} {
		e, tt, _ := setup(t)
		tt.Type(typed)
		if got := texts(e); got[0] != want {
			t.Errorf("%q made %v", typed, got)
		}
	}
}

func TestTableButtonsActOnTheEditedCell(t *testing.T) {
	e, tt, _ := setup(t)
	table, _ := doc.TableNode([][]string{{"A", "B", "C"}, {"a1", "b1", "c1"}, {"a2", "b2", "c2"}}, "")
	e.Edit(func(c *doc.Content) { c.Children = []*doc.Node{table, newText("paragraph", nil)} })
	tt.Frame()
	if err := tt.Click("b1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if e.cellEdit != cellKey(table.ID, 1, 1) {
		t.Fatalf("editing %q", e.cellEdit)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v in %v", err, tt.Texts())
		}
		tt.Frame()
	}
	click("Add a row below")
	click("Add a column to the right")
	want := [][]string{{"A", "B", "", "C"}, {"a1", "b1", "", "c1"}, {"", "", "", ""}, {"a2", "b2", "", "c2"}}
	if rows := doc.TableRows(table); !slices.EqualFunc(rows, want, slices.Equal) {
		t.Errorf("after adding, rows %q", rows)
	}
	if e.cellEdit != cellKey(table.ID, 1, 1) {
		t.Errorf("after adding, editing %q", e.cellEdit)
	}
	click("Remove this row")
	click("Remove this column")
	want = [][]string{{"A", "", "C"}, {"", "", ""}, {"a2", "", "c2"}}
	if rows := doc.TableRows(table); !slices.EqualFunc(rows, want, slices.Equal) {
		t.Errorf("after removing, rows %q", rows)
	}
}

func TestTableLookButtons(t *testing.T) {
	e, tt, _ := setup(t)
	table, _ := doc.TableNode([][]string{{"Time", "Price", "Note"}, {"8am", "$400", "x"}}, "")
	e.Edit(func(c *doc.Content) { c.Children = []*doc.Node{table, newText("paragraph", nil)} })
	tt.Frame()
	if err := tt.Click("$400"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v in %v", err, tt.Texts())
		}
		tt.Frame()
	}
	click("Align column right")
	if got := doc.TableAligns(table, 3); !slices.Equal(got, []string{"", "right", ""}) {
		t.Errorf("after aligning right, aligns %q", got)
	}
	click("Simple lines")
	if doc.TableStyle(table) != doc.TableLines {
		t.Errorf("style %q after Simple lines", doc.TableStyle(table))
	}
	click("Add a column to the right")
	if got := doc.TableAligns(table, 4); !slices.Equal(got, []string{"", "right", "", ""}) {
		t.Errorf("after adding a column, aligns %q", got)
	}
	click("Align column left")
	if _, ok := table.Data["aligns"]; ok {
		t.Errorf("aligning left keeps aligns %v", table.Data["aligns"])
	}
	e.Undo()
	if got := doc.TableAligns(e.node(table.ID), 4); !slices.Equal(got, []string{"", "right", "", ""}) {
		t.Errorf("after undo, aligns %q", got)
	}
	e.ToggleTableLines(table.ID)
	if doc.TableStyle(e.node(table.ID)) != "" {
		t.Errorf("style %q after toggling it off", doc.TableStyle(e.node(table.ID)))
	}
}

func TestEnterLeavesATableThatEndsThePage(t *testing.T) {
	e, tt, _ := setup(t)
	table, _ := doc.TableNode([][]string{{"A"}, {"a1"}}, "")
	e.Edit(func(c *doc.Content) { c.Children = []*doc.Node{table} })
	tt.Frame()
	if err := tt.Click("a1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := texts(e); len(got) != 2 || got[1] != "paragraph:" || e.cellEdit != "" || e.Caret().ID != e.Content.Children[1].ID {
		t.Errorf("after Enter %v, editing %q, caret in %s", got, e.cellEdit, e.Caret().ID)
	}
}

func TestTypingStepsEndAtWords(t *testing.T) {
	e, tt, _ := setup(t)
	tt.Type("one two three")
	e.Undo()
	if got := texts(e); got[0] != "paragraph:one two " {
		t.Errorf("after undo %v", got)
	}
	e.Undo()
	if got := texts(e); got[0] != "paragraph:one " {
		t.Errorf("after undo twice %v", got)
	}
	f, ft, _ := setup(t)
	ft.Type(strings.Repeat("字", maxTyped+5))
	f.Undo()
	if got := texts(f); got[0] != "paragraph:"+strings.Repeat("字", maxTyped) {
		t.Errorf("after undo %v", got)
	}
}

func TestUndoKeepsLaterFolds(t *testing.T) {
	e, tt, _ := setup(t)
	tt.Type("# Head")
	tt.Key(0, ui.KeyEnter)
	tt.Type("body")
	e.ToggleFold(e.Content.Children[0].ID)
	e.Undo()
	if !foldedHeading(e.Content.Children[0]) {
		t.Errorf("undoing the typing unfolded the heading: %v", texts(e))
	}
	e.Redo()
	if h := e.Content.Children[0]; !foldedHeading(h) {
		t.Error("redo unfolded the heading")
	}
}

func TestDeletedBlocksLeaveNothingBehind(t *testing.T) {
	e, tt, _ := setup(t)
	nodes := page(e, "one", "two", "three")
	tt.Frame()
	if _, ok := e.box(nodes[1].ID); !ok || e.layouts[nodes[1].ID] == nil {
		t.Fatal("the block was not drawn")
	}
	e.Edit(func(c *doc.Content) { c.Remove(nodes[1].ID) })
	tt.Frame()
	_, drawn := e.box(nodes[1].ID)
	if _, laid := e.laid[nodes[1].ID]; drawn || laid || e.layouts[nodes[1].ID] != nil || e.looks[nodes[1].ID] != nil {
		t.Errorf("the deleted block kept: box %v, laid %v, layout %v, look %v", drawn, laid, e.layouts[nodes[1].ID] != nil, e.looks[nodes[1].ID] != nil)
	}
}

func TestCmdEnterChecksAndFolds(t *testing.T) {
	e, tt, _ := setup(t)
	tt.Type("[] one")
	tt.Key(0, ui.KeyEnter)
	tt.Type("two")
	one, two := e.Content.Children[0], e.Content.Children[1]
	tt.Key(ui.Cmd, ui.KeyEnter)
	if one.Bool("checked") || !two.Bool("checked") {
		t.Errorf("checked %v, %v", one.Bool("checked"), two.Bool("checked"))
	}
	e.Select(Pos{one.ID, 1}, Pos{two.ID, 1})
	tt.Key(ui.Cmd, ui.KeyEnter)
	if !one.Bool("checked") || !two.Bool("checked") {
		t.Errorf("checked both: %v, %v", one.Bool("checked"), two.Bool("checked"))
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if one.Bool("checked") || two.Bool("checked") {
		t.Errorf("unchecked both: %v, %v", one.Bool("checked"), two.Bool("checked"))
	}
	e.Undo()
	if top := e.Content.Children; !top[0].Bool("checked") || !top[1].Bool("checked") {
		t.Error("checking was no step of undo")
	}
	f, ft, _ := setup(t)
	f.SetType("toggle_list", 0)
	ft.Type("More")
	tg := f.Content.Children[0]
	ft.Key(ui.Cmd, ui.KeyEnter)
	if !collapsed(tg) {
		t.Error("Cmd-Enter left the toggle open")
	}
	ft.Key(ui.Cmd, ui.KeyEnter)
	if collapsed(tg) {
		t.Error("Cmd-Enter left the toggle folded")
	}
}

func TestTodoBoxIsACheckBox(t *testing.T) {
	e, tt, _ := setup(t)
	tt.Type("[] Call Ann")
	tt.Frame()
	if _, ok := tt.Find("Call Ann"); !ok {
		t.Fatalf("no control named for the to-do in %v", tt.Texts())
	}
	n := e.Content.Children[0]
	r, _ := e.box(n.ID)
	tt.ClickAt(ui.Point{X: r.X + 11, Y: r.Y + r.H/2})
	tt.Frame()
	if !n.Bool("checked") {
		t.Error("the click left the to-do unchecked")
	}
}

func TestContextMenuCutsCopiesAndPastes(t *testing.T) {
	e, tt, _ := setup(t)
	nodes := page(e, "", "", "hello world")
	e.Select(Pos{nodes[2].ID, 0}, Pos{nodes[2].ID, 6})
	tt.Frame()
	r, _ := e.box(nodes[2].ID)
	tt.RightClickAt(ui.Point{X: r.X + 100, Y: r.Y + r.H/2})
	if err := chooseDrawn(tt, "Cut"); err != nil {
		t.Fatalf("%v; shown %v", err, tt.Texts())
	}
	if got := texts(e); got[2] != "paragraph:world" || tt.Clipboard() != "hello " {
		t.Errorf("after Cut %v, clipboard %q", got, tt.Clipboard())
	}
	e.PlaceCaret(nodes[2].ID, -1)
	tt.RightClickAt(ui.Point{X: r.X + 100, Y: r.Y + r.H/2})
	if err := chooseDrawn(tt, "Paste"); err != nil {
		t.Fatalf("%v; shown %v", err, tt.Texts())
	}
	if got := texts(e); got[2] != "paragraph:worldhello " {
		t.Errorf("after Paste %v", got)
	}
}

func TestBackspaceAndEnterLeaveAToggle(t *testing.T) {
	e, _, _ := setup(t)
	e.SetType("toggle_list", 0)
	e.InsertText("More")
	tg := e.Content.Children[0]
	e.Enter()
	e.InsertText("inside")
	e.Enter()
	e.Enter()
	if len(tg.Children) != 1 || len(e.Content.Children) != 2 || e.Caret().ID != e.Content.Children[1].ID {
		t.Fatalf("after Enter on an empty last line, %v", texts(e))
	}
	e.InsertText("after")
	kid := tg.Children[0]
	e.PlaceCaret(kid.ID, 0)
	e.Backspace(false)
	if len(tg.Children) != 0 || len(e.Content.Children) != 3 || e.Content.Children[1].ID != kid.ID {
		t.Errorf("after Backspace, %v, %d in the toggle", texts(e), len(tg.Children))
	}
}

func TestPieSlicesBesideDiffer(t *testing.T) {
	pal := theme.For(false)
	for n := 2; n <= 20; n++ {
		colors := sliceColors(pal, n)
		for i := range colors {
			if next := colors[(i+1)%n]; next == colors[i] {
				t.Errorf("a pie of %d: slices %d and %d share a color", n, i, (i+1)%n)
			}
		}
	}
}

func TestEditWhileBuildingIsLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("times frames")
	}
	page := func(n int) (table *doc.Node, key func() time.Duration) {
		table, _ = doc.TableNode([][]string{{"A"}, {"a1"}}, "")
		kids := []*doc.Node{table}
		for i := range n {
			kids = append(kids, newText("paragraph", doc.Delta{{Text: fmt.Sprintf("line %d with some words", i)}}))
		}
		e := New(doc.FromBlocks(kids), &fakeHost{})
		e.SetWidth(500)
		tt := newTester(t, func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20)).Children(func() { e.View() })
		}, 600, 400)
		if err := tt.Click("a1"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		return table, func() time.Duration {
			runtime.GC()
			start := time.Now()
			tt.Type("x")
			return time.Since(start)
		}
	}
	smallTable, smallKey := page(1000)
	largeTable, largeKey := page(8000)
	const attempts, keys = 3, 9
	var small, large time.Duration
	for range attempts {
		small, large = time.Duration(math.MaxInt64), time.Duration(math.MaxInt64)
		for range keys {
			small, large = min(small, smallKey()), min(large, largeKey())
		}
		if large <= 24*small {
			break
		}
	}
	for _, table := range []*doc.Node{smallTable, largeTable} {
		if got := doc.TableRows(table)[1][0]; got == "a1" || strings.TrimRight(got, "x") != "a1" {
			t.Fatalf("the cell took %q", got)
		}
	}
	if large > 24*small {
		t.Errorf("a key in a cell over 1000 blocks takes %v, over 8000 %v", small, large)
	}
}

func TestPasteOfSeveralBlocksKeepsTheirOrder(t *testing.T) {
	code := func(text string) *doc.Node { return doc.CodeNode(text, "go") }
	item := func(text string, kids ...*doc.Node) *doc.Node {
		n := newText("bulleted_list", doc.Delta{{Text: text}})
		n.Children = kids
		return n
	}
	for _, tc := range []struct {
		name   string
		page   *doc.Node
		at     int
		blocks []*doc.Node
		want   []string
		caret  string
	}{
		{
			"before the block", item("abcd", item("kid")), 0,
			[]*doc.Node{code("1"), para("", "2"), code("3"), para("", "4")},
			[]string{"code:1", "paragraph:2", "code:3", "paragraph:4", "bulleted_list:abcd", "  bulleted_list:kid"},
			"abcd",
		},
		{
			"after its text", item("abcd", item("kid")), 2,
			[]*doc.Node{code("1"), para("", "2"), code("3"), para("", "4")},
			[]string{"bulleted_list:ab", "code:1", "paragraph:2", "code:3", "paragraph:4", "bulleted_list:cd", "  bulleted_list:kid"},
			"cd",
		},
		{
			"joined to it", item("abcd", item("kid")), 2,
			[]*doc.Node{para("", "1"), para("", "2"), code("3"), para("", "4"), para("", "5")},
			[]string{"bulleted_list:ab1", "paragraph:2", "code:3", "paragraph:4", "bulleted_list:5cd", "  bulleted_list:kid"},
			"5cd",
		},
		{
			"joined, with children of its own", para("", "abcd"), 2,
			[]*doc.Node{item("1", item("x"), item("y"), item("z")), para("", "2"), para("", "3")},
			[]string{"paragraph:ab1", "bulleted_list:x", "bulleted_list:y", "bulleted_list:z", "paragraph:2", "paragraph:3cd"},
			"3cd",
		},
		{
			"children after a heading", func() *doc.Node {
				h := newText("heading", doc.Delta{{Text: "abcd"}})
				h.Children = []*doc.Node{para("", "k1"), para("", "k2"), para("", "k3")}
				return h
			}(), 2,
			[]*doc.Node{para("", "1"), para("", "2")},
			[]string{"heading:ab1", "heading:2cd", "paragraph:k1", "paragraph:k2", "paragraph:k3"},
			"2cd",
		},
	} {
		e := New(doc.FromBlocks(freshBlocks([]*doc.Node{para("", "first"), tc.page, para("", "last")})), &fakeHost{})
		outline := func() []string {
			var out []string
			for _, n := range e.units() {
				out = append(out, strings.Repeat("  ", e.depth(n.ID))+n.Type+":"+n.Delta().Plain())
			}
			return out
		}
		before := outline()
		e.PlaceCaret(e.Content.Children[1].ID, tc.at)
		e.pasteBlocks(freshBlocks(tc.blocks))
		want := slices.Concat([]string{"paragraph:first"}, tc.want, []string{"paragraph:last"})
		if got := outline(); !slices.Equal(got, want) {
			t.Errorf("%s: pasted %q, want %q", tc.name, got, want)
		}
		c := e.Caret()
		if text := e.node(c.ID).Delta().Plain(); text != tc.caret || c.Off != len(tc.caret)-len(strings.TrimLeft(tc.caret, "12345")) || e.anchor != e.focus {
			t.Errorf("%s: caret at %d of %q, want in %q", tc.name, c.Off, text, tc.caret)
		}
		e.Undo()
		if got := outline(); !slices.Equal(got, before) || len(e.undo) > 0 {
			t.Errorf("%s: after undo %q, %d steps", tc.name, got, len(e.undo))
		}
	}
}

func TestPasteOfManyBlocksIsLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("times pastes")
	}
	paste := func(n int) time.Duration {
		blocks := make([]*doc.Node, n)
		for i := range blocks {
			blocks[i] = newText("paragraph", doc.Delta{{Text: fmt.Sprintf("line %d", i)}})
		}
		best := time.Duration(math.MaxInt64)
		for range 3 {
			runtime.GC()
			start := time.Now()
			for runs := 1; ; runs++ {
				e := New(doc.FromBlocks([]*doc.Node{newText("paragraph", doc.Delta{{Text: "abcd"}})}), &fakeHost{})
				e.PlaceCaret(e.Content.Children[0].ID, 2)
				e.pasteBlocks(blocks)
				if took := time.Since(start); took >= 32*time.Millisecond {
					best = min(best, took/time.Duration(runs))
					break
				}
			}
		}
		return best
	}
	small, large := paste(2000), paste(32000)
	if large > 64*small {
		t.Errorf("pasting 2000 blocks takes %v, 32000 %v", small, large)
	}
}

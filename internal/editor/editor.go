package editor

import (
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/menu"
	"leaflet/internal/shortcut"
	"leaflet/internal/theme"
)

type Pos struct {
	ID  string
	Off int
}

type MenuItem = menu.Item

type Trigger struct {
	Kind  rune
	ID    string
	Off   int
	Query string
}

type Host interface {
	PageTitle(id string) string
	OpenPage(id string)
	Image(n *doc.Node) (pic ui.ImageSource, video *ui.VideoPlayer, failed bool)
	Embed(n *doc.Node, width float32)
	Video(n *doc.Node, width float32)
	Card(n *doc.Node)
	FactCard(n *doc.Node, width float32)
	Map(n *doc.Node, width float32)
	File(n *doc.Node, width float32)
	Recording(n *doc.Node)
	CommentCount(blockID string) int
	OpenComments(blockID string)
	CommentPreview(blockID string)
	SlashItems(query string) []MenuItem
	MentionItems(query string) []MenuItem
	Pick(t Trigger, item MenuItem)
	Comment(blockID, quote string)
	AskAgent(blockID, quote string)
	EditBlock(blockID string)
	VideoMenu(m *ui.Menu, n *doc.Node)
	FileMenu(m *ui.Menu, n *doc.Node)
	OpenBlock(pageID, blockID string, at int)
	BlockLink(blockID string) string
	FollowVideoLink(link string, done func(video string))
}

type snapshot struct {
	content *doc.Content
	anchor  Pos
	focus   Pos
	after   *doc.Content
	size    int
}

type blockItem struct {
	id, typ string
}

type Editor struct {
	Content  *doc.Content
	Host     Host
	Size     float32
	ReadOnly bool
	Tinted   map[string]bool
	OnChange func()
	OnSelect func()
	// ModClickLinks has a link open on a Cmd-click (Ctrl-click) only, a
	// click placing the caret in it. Off, a click opens it. A page that
	// can't be edited opens a link on a click either way.
	ModClickLinks bool

	anchor, focus Pos
	affinity      ui.TextAffinity
	typing        doc.Attrs
	hasTyping     bool
	marked        bool
	markStart     int
	markEnd       int
	markStep      bool
	markRedo      []snapshot
	markID        uint64
	markOut       bool
	undo, redo    []snapshot
	runStep       *doc.Content
	kept          map[string]*doc.Node
	frozen        *doc.Content
	lastEdit      time.Time
	coalescing    bool
	coalesceIn    string
	typed         int

	layouts  map[string]*blockLayout
	looks    map[string]*look
	pal      *theme.Palette
	rel      map[string]ui.Rect
	laid     map[string]ui.Rect
	laidLeft float32
	laidTop  float32
	root     ui.Rect
	width    float32
	focused  bool

	dragging   bool
	pressed    string
	killed     string
	desiredX   float32
	hasDesired bool
	reveal     string
	blink      time.Time

	trigger       *Trigger
	menuIndex     int
	menuShown     menuChoice
	menuItems     []MenuItem
	menuFor       Trigger
	linkOpen      bool
	linkDraft     string
	copied        string
	copiedAt      time.Time
	plainCopiedAt time.Time

	cellEdit                     string
	cellFocused                  bool
	cellMove                     int
	cellText, cellFor, cellSaved string

	hid         map[string]bool
	hidAt       uint64
	order       map[string]int
	depths      map[string]int
	numbers     map[string]int
	building    bool
	gen         uint64
	shaped      shaped
	menuBlock   string
	menuAt      Pos
	menuPressed bool
	barEl       ui.Element
	dueOpen     string
	dues        map[string]*dueDraft
	chips       map[string]ui.Rect
	peekOver    bool
	peekShut    string

	rootEl ui.Element
	ctx    *ui.Context
	els    map[string]*blockEls

	revSig          *ui.Signal[uint64]
	overlayBlockSig *ui.Signal[string]
	overlaySig      *ui.Signal[uint64]
	blocksSig       *ui.Signal[[]blockItem]
	focusSig        *ui.Signal[bool]
	linkOpenSig     *ui.Signal[bool]
	linkDraftSig    *ui.Signal[string]
	colorOpenSig    *ui.Signal[bool]
	triggerSig      *ui.Signal[uint64]
	cellEditSig     *ui.Signal[string]
	cellTextSig     *ui.Signal[string]
	dueOpenSig      *ui.Signal[string]
	peekSig         *ui.Signal[string]
	copiedSig       *ui.Signal[string]
	plainCopiedSig  *ui.Signal[bool]
	revealSig       *ui.Signal[uint64]
	dirtyBlocks     map[string]bool

	peekCancel        func()
	copiedCancel      func()
	plainCopiedCancel func()
}

func New(content *doc.Content, host Host) *Editor {
	e := &Editor{
		Content: content, Host: host, Size: 17,
		layouts: map[string]*blockLayout{}, looks: map[string]*look{},
		rel: map[string]ui.Rect{}, laid: map[string]ui.Rect{},
		chips: map[string]ui.Rect{}, numbers: map[string]int{},
		dirtyBlocks: map[string]bool{}, width: 680,
		revSig:          ui.NewSignal(uint64(0)),
		overlayBlockSig: ui.NewSignal(""),
		overlaySig:      ui.NewSignal(uint64(0)),
		blocksSig:       ui.NewSignalFunc([]blockItem(nil), slices.Equal),
		focusSig:        ui.NewSignal(false),
		linkOpenSig:     ui.NewSignal(false),
		linkDraftSig:    ui.NewSignal(""),
		colorOpenSig:    ui.NewSignal(false),
		triggerSig:      ui.NewSignal(uint64(0)),
		cellEditSig:     ui.NewSignal(""),
		cellTextSig:     ui.NewSignal(""),
		dueOpenSig:      ui.NewSignal(""),
		peekSig:         ui.NewSignal(""),
		copiedSig:       ui.NewSignal(""),
		plainCopiedSig:  ui.NewSignal(false),
		revealSig:       ui.NewSignal(uint64(0)),
	}
	refill(content)
	first := e.units()[0]
	e.anchor, e.focus = Pos{first.ID, 0}, Pos{first.ID, 0}
	e.syncBlocks()
	e.syncOverlay()
	return e
}

func refill(c *doc.Content) {
	if len(c.Children) == 0 {
		p := &doc.Node{ID: doc.NewBlockID(), Type: "paragraph"}
		p.SetDelta(nil)
		c.Children = []*doc.Node{p}
	}
}

func (e *Editor) Focus() { e.rootEl.Focus() }

func (e *Editor) Focused() bool { return e.focused }

func (e *Editor) SetWidth(w float32) {
	if w > 0 && w != e.width {
		e.width = w
		e.notify()
	}
}

// Refresh notifies the editor's reactive views after external fields (such as
// Size, ReadOnly, Tinted, or host state) change.
func (e *Editor) Refresh() {
	e.notify()
}

func (e *Editor) now() time.Time {
	if e.ctx != nil {
		return e.ctx.Now()
	}
	return time.Now()
}

func (e *Editor) writeClipboard(s string) {
	if e.ctx != nil {
		e.ctx.WriteClipboard(s)
	}
}

func (e *Editor) writeClipboardData(d transfer.Data) {
	if e.ctx != nil {
		e.ctx.Clipboard().SetData(d)
	}
}

func (e *Editor) readClipboardData(formats ...transfer.Format) transfer.Data {
	if e.ctx == nil {
		return transfer.Data{}
	}
	return e.ctx.Clipboard().Data(formats...)
}

func (e *Editor) openURL(u string) {
	if e.ctx != nil {
		e.ctx.OpenURL(u)
	}
}

func (e *Editor) viewNode(id string) *doc.Node {
	if s := &e.shaped; s.nodes != nil && s.at == e.gen {
		return s.nodes[id]
	}
	return e.node(id)
}

func (e *Editor) trackBlock(id string) {
	if e.revSig != nil {
		e.revSig.Get()
	}
	if b := e.els[id]; b != nil && b.rev != nil {
		b.rev.Get()
	}
}

func (e *Editor) touchBlock(id string) {
	if b := e.els[id]; b != nil && b.rev != nil {
		b.rev.Set(b.rev.Peek() + 1)
	}
}

func (e *Editor) touchRange(a, b Pos) {
	if a.ID == "" && b.ID == "" {
		return
	}
	if a.ID == b.ID {
		e.touchBlock(a.ID)
		return
	}
	if s := &e.shaped; s.order == nil || s.at != e.gen {
		e.reshape()
	}
	ia, okA := e.shaped.order[a.ID]
	ib, okB := e.shaped.order[b.ID]
	if !okA || !okB {
		e.touchBlock(a.ID)
		e.touchBlock(b.ID)
		return
	}
	if ia > ib {
		ia, ib = ib, ia
	}
	for _, en := range e.shaped.entries {
		if idx, ok := e.shaped.order[en.id]; ok && idx >= ia && idx <= ib {
			e.touchBlock(en.id)
		}
	}
}

func (e *Editor) syncOverlay() {
	if e.overlayBlockSig != nil {
		e.overlayBlockSig.Set(e.overlayAt().ID)
	}
	if e.overlaySig != nil {
		e.overlaySig.Set(e.overlaySig.Peek() + 1)
	}
}

func (e *Editor) notify() {
	clear(e.dirtyBlocks)
	e.syncBlocks()
	e.syncOverlay()
	if e.revSig != nil {
		e.revSig.Set(e.revSig.Peek() + 1)
	}
	if e.reveal != "" && e.revealSig != nil {
		e.revealSig.Set(e.revealSig.Peek() + 1)
	}
}

func (e *Editor) notifyLocal() {
	if e.syncBlocks() {
		clear(e.dirtyBlocks)
		e.syncOverlay()
		if e.revSig != nil {
			e.revSig.Set(e.revSig.Peek() + 1)
		}
	} else {
		for id := range e.dirtyBlocks {
			e.touchBlock(id)
		}
		clear(e.dirtyBlocks)
		e.touchRange(e.anchor, e.focus)
		e.syncOverlay()
	}
	if e.reveal != "" && e.revealSig != nil {
		e.revealSig.Set(e.revealSig.Peek() + 1)
	}
}

func (e *Editor) setTrigger(t *Trigger) {
	e.trigger = t
	if e.triggerSig != nil {
		e.triggerSig.Set(e.triggerSig.Peek() + 1)
	}
	e.syncOverlay()
}

func (e *Editor) setLinkOpen(open bool, draft string) {
	e.linkOpen = open
	if open {
		e.linkDraft = draft
		if e.linkDraftSig != nil {
			e.linkDraftSig.Set(draft)
		}
	}
	if e.linkOpenSig != nil {
		e.linkOpenSig.Set(open)
	}
	e.syncOverlay()
}

func (e *Editor) setCellEdit(id string) {
	e.cellEdit = id
	if e.cellEditSig != nil {
		e.cellEditSig.Set(id)
	}
}

func (e *Editor) markCopied(id string) {
	e.copied = id
	e.copiedAt = e.now()
	if e.copiedCancel != nil {
		e.copiedCancel()
		e.copiedCancel = nil
	}
	if e.copiedSig != nil {
		e.copiedSig.Set(id)
	}
	if e.ctx != nil && id != "" {
		e.copiedCancel = e.ctx.After(1500*time.Millisecond, func() {
			e.copiedCancel = nil
			if e.copied == id {
				e.copied = ""
				if e.copiedSig != nil {
					e.copiedSig.Set("")
				}
			}
		})
	}
}

func (e *Editor) markPlainCopied() {
	e.plainCopiedAt = e.now()
	if e.plainCopiedCancel != nil {
		e.plainCopiedCancel()
		e.plainCopiedCancel = nil
	}
	if e.plainCopiedSig != nil {
		e.plainCopiedSig.Set(true)
	}
	if e.ctx != nil {
		e.plainCopiedCancel = e.ctx.After(1500*time.Millisecond, func() {
			e.plainCopiedCancel = nil
			if e.plainCopiedSig != nil {
				e.plainCopiedSig.Set(false)
			}
		})
	}
}

func (e *Editor) units() []*doc.Node { return e.walkUnits(e.hidden()) }

func (e *Editor) withSections() []*doc.Node { return e.walkUnits(nil) }

func (e *Editor) walkUnits(hidden map[string]bool) []*doc.Node {
	var out []*doc.Node
	var visit func([]*doc.Node)
	visit = func(nodes []*doc.Node) {
		for _, n := range nodes {
			if hidden[n.ID] {
				continue
			}
			out = append(out, n)
			if n.Type != "table" && !collapsed(n) {
				visit(n.Children)
			}
		}
	}
	visit(e.Content.Children)
	return out
}

func (e *Editor) index(id string) int {
	if e.order != nil {
		if i, ok := e.order[id]; ok {
			return i
		}
		return -1
	}
	return indexIn(e.units(), id)
}

func unitOrder(units []*doc.Node) map[string]int {
	order := make(map[string]int, len(units))
	for i, n := range units {
		order[n.ID] = i
	}
	return order
}

// viewing runs fn, a binding or a Draw callback, with the order and the
// depths of the blocks the view last shaped: the document changes only in
// handlers, each ending with changed (syncBlocks), so between them they are
// the document's.
func (e *Editor) viewing(fn func()) {
	if e.order != nil {
		fn()
		return
	}
	if s := &e.shaped; s.order == nil || s.at != e.gen {
		e.reshape()
	}
	e.order, e.depths = e.shaped.order, e.shaped.depths
	defer func() { e.order, e.depths = nil, nil }()
	fn()
}

// viewDepth is a block's depth, for bindings (viewing).
func (e *Editor) viewDepth(id string) int {
	if s := &e.shaped; s.depths != nil && s.at == e.gen {
		if d, ok := s.depths[id]; ok {
			return d
		}
	}
	return e.depth(id)
}

func (e *Editor) indexed(fn func()) {
	if e.order != nil {
		fn()
		return
	}
	e.order, e.depths = unitOrder(e.units()), nil
	defer func() { e.order = nil }()
	fn()
}

func indexIn(nodes []*doc.Node, id string) int {
	for i, n := range nodes {
		if n.ID == id {
			return i
		}
	}
	return -1
}

func (e *Editor) node(id string) *doc.Node { return e.Content.Find(id) }

func textLen(n *doc.Node) int {
	if n == nil || !n.IsText() {
		return 0
	}
	return n.Delta().Len()
}

func (e *Editor) before(a, b Pos) bool {
	if a.ID == b.ID {
		return a.Off < b.Off
	}
	return e.index(a.ID) < e.index(b.ID)
}

func (e *Editor) ordered() (Pos, Pos) {
	if e.before(e.focus, e.anchor) {
		return e.focus, e.anchor
	}
	return e.anchor, e.focus
}

func (e *Editor) Collapsed() bool { return e.anchor == e.focus }

func (e *Editor) blockSelected() bool {
	n := e.node(e.focus.ID)
	return e.Collapsed() && n != nil && !n.IsText()
}

func (e *Editor) Range() (Pos, Pos) { return e.ordered() }

func (e *Editor) Caret() Pos { return e.focus }

func (e *Editor) place(id string, r ui.Rect) {
	e.rel[id] = ui.Rect{X: r.X - e.root.X, Y: r.Y - e.root.Y, W: r.W, H: r.H}
}

func (e *Editor) box(id string) (ui.Rect, bool) {
	if b := e.els[id]; b != nil && b.box.Valid() {
		if r := b.box.Bounds(); r.W > 0 || r.H > 0 {
			return r, true
		}
	}
	r, ok := e.rel[id]
	root := e.rootRect()
	return ui.Rect{X: root.X + r.X, Y: root.Y + r.Y, W: r.W, H: r.H}, ok
}

func (e *Editor) FocusBlock() string { return e.focus.ID }

func (e *Editor) Select(anchor, focus Pos) {
	if anchor, focus = e.clampRange(anchor, focus); anchor != e.anchor || focus != e.focus {
		e.BreakUndo()
	}
	e.setSelection(anchor, focus)
}

// clampRange collapses a selection one of whose blocks is gone onto the end
// that is left, so it never grows over blocks that were not selected.
func (e *Editor) clampRange(anchor, focus Pos) (Pos, Pos) {
	switch held, kept := e.node(anchor.ID) != nil, e.node(focus.ID) != nil; {
	case held && !kept:
		focus = anchor
	case kept && !held:
		anchor = focus
	}
	return e.clamp(anchor), e.clamp(focus)
}

func (e *Editor) setSelection(anchor, focus Pos) {
	if e.marked {
		e.marked, e.markStep = false, false
		e.changed()
	}
	oldA, oldF := e.anchor, e.focus
	e.anchor, e.focus = e.clampRange(anchor, focus)
	e.affinity = ui.TextDownstream
	e.hasTyping = false
	e.hasDesired = false
	e.blink = e.now()
	e.reveal = e.focus.ID
	e.updateTrigger()
	e.selected()
	e.touchRange(oldA, oldF)
	e.notifyLocal()
}

func (e *Editor) selected() {
	if e.OnSelect != nil {
		e.OnSelect()
	}
}

func (e *Editor) PlaceCaret(id string, off int) {
	n := e.node(id)
	if n == nil {
		return
	}
	if off < 0 {
		off = textLen(n)
	}
	e.Select(Pos{id, off}, Pos{id, off})
}

func (e *Editor) clamp(p Pos) Pos {
	n := e.node(p.ID)
	if n == nil {
		us := e.units()
		if len(us) == 0 {
			return Pos{}
		}
		last := us[len(us)-1]
		return Pos{last.ID, textLen(last)}
	}
	if t := e.tableOf(p.ID); t != nil {
		return Pos{t.ID, 0}
	}
	if h := e.folding(p.ID); h != nil {
		return Pos{h.ID, textLen(h)}
	}
	p.Off = min(max(p.Off, 0), textLen(n))
	if n.IsText() {
		if start, end, ok := n.Delta().MentionAround(p.Off); ok {
			if p.Off-start <= end-p.Off {
				p.Off = start
			} else {
				p.Off = end
			}
		}
	}
	return p
}

func (e *Editor) folding(id string) *doc.Node {
	var out *doc.Node
	for loc := e.Content.Locate(id); loc != nil; {
		if h := e.folder(loc.Node.ID); h != nil {
			out = h
			loc = e.Content.Locate(h.ID)
			continue
		}
		if loc.Parent == nil {
			break
		}
		if collapsed(loc.Parent) {
			out = loc.Parent
		}
		loc = e.Content.Locate(loc.Parent.ID)
	}
	return out
}

func (e *Editor) SelectedText() (first, text string) {
	a, _ := e.ordered()
	var lines []string
	for _, s := range e.selectedParts() {
		if s.n.IsText() {
			lines = append(lines, s.n.Delta().Slice(s.from, s.to).Plain())
		}
	}
	return a.ID, strings.Join(lines, "\n")
}

func (e *Editor) SelectedBlocks() []string {
	if e.Collapsed() {
		return []string{e.focus.ID}
	}
	var out []string
	for _, s := range e.selectedParts() {
		out = append(out, s.n.ID)
	}
	return out
}

type span struct {
	n        *doc.Node
	from, to int
}

// selectedSpans lists what the selection covers, with the blocks a folded
// heading or a collapsed toggle hides inside it, as copying and deleting take
// them.
func (e *Editor) selectedSpans() []span {
	a, b := e.ordered()
	if a.ID == b.ID {
		if n := e.node(a.ID); n != nil {
			return []span{{n, a.Off, b.Off}}
		}
		return nil
	}
	us := e.selectedUnits(a)
	ia, ib := indexIn(us, a.ID), e.selectedEnd(us, b)
	if ia < 0 || ib < ia {
		return nil
	}
	var out []span
	var whole func(nodes []*doc.Node)
	whole = func(nodes []*doc.Node) {
		for _, n := range nodes {
			out = append(out, span{n, 0, textLen(n)})
			if n.Type != "table" {
				whole(n.Children)
			}
		}
	}
	for i, n := range us[ia : ib+1] {
		s := span{n, 0, textLen(n)}
		if n.ID == a.ID {
			s.from = a.Off
		}
		if n.ID == b.ID {
			s.to = b.Off
		}
		out = append(out, s)
		if collapsed(n) && i > 0 && ia+i < ib {
			whole(n.Children)
		}
	}
	return out
}

// selectedParts is selectedSpans without a last block the selection only
// reaches the start of.
func (e *Editor) selectedParts() []span {
	out := e.selectedSpans()
	_, b := e.ordered()
	if k := len(out) - 1; k > 0 && out[k].n.ID == b.ID && b.Off == 0 && out[k].n.IsText() {
		out = out[:k]
	}
	return out
}

func (e *Editor) selectedNodes() []*doc.Node {
	if e.Collapsed() {
		if n := e.node(e.focus.ID); n != nil {
			return []*doc.Node{n}
		}
		return nil
	}
	var out []*doc.Node
	for _, n := range e.units() {
		if _, _, ok := e.inSelection(n); ok {
			out = append(out, n)
		}
	}
	return out
}

const maxTyped = 40

func (e *Editor) pushUndo(typing bool) {
	e.markStep = false
	now := time.Now()
	if typing && e.coalescing && e.coalesceIn == e.focus.ID && now.Sub(e.lastEdit) < 1500*time.Millisecond && e.typed < maxTyped {
		e.lastEdit = now
		return
	}
	c, size := e.freeze()
	e.undo = append(e.undo, snapshot{content: c, anchor: e.anchor, focus: e.focus, size: size})
	e.redo = nil
	e.trimHistory()
	e.coalescing, e.coalesceIn, e.typed = typing, e.focus.ID, 0
	e.lastEdit = now
}

func (e *Editor) dropStep() {
	if n := len(e.undo); n > 0 {
		e.undo = e.undo[:n-1]
	}
	e.redo, e.markStep, e.markRedo = e.markRedo, false, nil
}

func (e *Editor) BreakUndo() { e.coalescing = false }

func (e *Editor) Undo() {
	if !e.ReadOnly {
		e.step(&e.undo, &e.redo)
	}
}

func (e *Editor) Redo() {
	if !e.ReadOnly {
		e.step(&e.redo, &e.undo)
	}
}

func (e *Editor) step(from, to *[]snapshot) {
	pop := func() (snapshot, bool) {
		if len(*from) == 0 {
			return snapshot{}, false
		}
		s := (*from)[len(*from)-1]
		*from = (*from)[:len(*from)-1]
		return s, true
	}
	s, ok := pop()
	after := s.after
	if after != nil {
		s, ok = pop()
	}
	if !ok {
		return
	}
	c, size := e.freeze()
	*to = append(*to, snapshot{content: c, anchor: e.anchor, focus: e.focus, size: size})
	if after != nil {
		old := s.content
		s.content = doc.Rebase(old, after, e.Content)
		mark(from, old, 0)
	}
	e.restore(s)
	e.trimHistory()
}

func mark(steps *[]snapshot, after *doc.Content, size int) {
	if markable(*steps) {
		*steps = append(*steps, snapshot{after: after, size: size})
	}
}

func (e *Editor) markOutside() {
	if markable(e.undo) || markable(e.redo) {
		before, size := e.freeze()
		if markable(e.undo) {
			mark(&e.undo, before, size)
			size = 0
		}
		mark(&e.redo, before, size)
		e.trimHistory()
	}
}

func markable(steps []snapshot) bool {
	n := len(steps)
	return n > 0 && steps[n-1].after == nil
}

func (e *Editor) restore(s snapshot) {
	e.Content.Children = e.adopt(s.content.Children, false)
	refill(e.Content)
	e.coalescing = false
	e.marked = false
	e.Select(s.anchor, s.focus)
	e.changed()
}

func (e *Editor) changed() {
	e.gen++
	if e.building {
		e.hid, e.hidAt = e.hidden(), e.gen
		e.order, e.depths = unitOrder(e.walkUnits(e.hid)), e.blockDepths()
	} else {
		e.order = nil
	}
	e.blink = e.now()
	if e.OnChange != nil {
		e.OnChange()
	}
	if len(e.dirtyBlocks) > 0 {
		e.notifyLocal()
	} else {
		e.notify()
	}
}

func (e *Editor) changedCell(tableID string) {
	e.gen++
	if e.shaped.nodes != nil {
		e.shaped.at = e.gen
		e.hidAt = e.gen
	}
	e.order = nil
	e.blink = e.now()
	delete(e.layouts, tableID)
	delete(e.dirtyBlocks, tableID)
	if e.OnChange != nil {
		e.OnChange()
	}
	e.touchBlock(tableID)
}

func (e *Editor) Doc() *doc.Content {
	if e.marked {
		e.markOut = true
	}
	return e.Content
}

func (e *Editor) Peek() *doc.Content { return e.Content }

var compositions atomic.Uint64

func (e *Editor) Composition() (id uint64, out bool) {
	if !e.marked {
		return 0, false
	}
	return e.markID, e.markOut
}

func (e *Editor) Replace(c *doc.Content) {
	l := e.liftComposition(e.markOut)
	e.markOutside()
	was := e.units()
	e.Content.Children = e.adopt(c.Children, true)
	e.Content.Blocks, e.Content.Deleted = c.Blocks, c.Deleted
	e.order = nil
	e.gen++
	e.coalescing = false
	refill(e.Content)
	e.keepSelection(was)
	e.putBack(l)
	e.notify()
}

func (e *Editor) ApplyOps(ops []doc.Op) error {
	l := e.liftComposition(false)
	e.pushUndo(false)
	e.coalescing = false
	was := e.units()
	var first error
	for _, o := range ops {
		if err := e.Content.Apply(o); err != nil && first == nil {
			first = err
		}
	}
	refill(e.Content)
	e.keepSelection(was)
	e.putBack(l)
	e.changed()
	return first
}

func (e *Editor) keepSelection(was []*doc.Node) {
	reveal := e.reveal
	e.Select(e.surviving(was))
	e.reveal = reveal
}

// surviving is the selection after a change that may have removed its blocks,
// was being the blocks in order before the change: with both ends gone the
// caret goes next to where the focus was.
func (e *Editor) surviving(was []*doc.Node) (anchor, focus Pos) {
	i := indexIn(was, e.focus.ID)
	if i < 0 || e.node(e.anchor.ID) != nil || e.node(e.focus.ID) != nil {
		return e.anchor, e.focus
	}
	for _, n := range slices.Backward(was[:i]) {
		if e.node(n.ID) != nil {
			p := Pos{n.ID, textLen(n)}
			return p, p
		}
	}
	for _, n := range was[i+1:] {
		if e.node(n.ID) != nil {
			p := Pos{n.ID, 0}
			return p, p
		}
	}
	return e.anchor, e.focus
}

func (e *Editor) ApplyOp(o doc.Op, newStep bool) error { return e.ApplyOpFrom(o, newStep, 0) }

func (e *Editor) ApplyOpFrom(o doc.Op, newStep bool, read uint64) error {
	l := e.liftComposition(read != 0 && read == e.markID)
	if newStep {
		e.pushUndo(false)
		e.coalescing = false
		e.runStep = e.undo[len(e.undo)-1].content
	} else if !e.inRun() {
		e.markOutside()
		e.coalescing = false
	}
	was := e.units()
	err := e.Content.Apply(o)
	refill(e.Content)
	e.keepSelection(was)
	e.putBack(l)
	e.changed()
	return err
}

// inRun reports whether the run's step is still the one an op belongs to. A
// change from outside that landed on top of it is folded into the step, as an
// undo would, so the rest of the run is undone with its start.
func (e *Editor) inRun() bool {
	n := len(e.undo)
	if e.runStep == nil || n == 0 {
		return false
	}
	if e.undo[n-1].content == e.runStep {
		return true
	}
	if n < 2 || e.undo[n-1].after == nil || e.undo[n-2].content != e.runStep {
		return false
	}
	outside, step := e.undo[n-1], e.undo[n-2]
	step.content = doc.Rebase(e.runStep, outside.after, e.Content).Copy()
	e.undo = e.undo[:n-2]
	mark(&e.undo, e.runStep, outside.size)
	e.undo = append(e.undo, step)
	e.runStep = step.content
	return true
}

func (e *Editor) Edit(fn func(c *doc.Content)) {
	l := e.liftComposition(false)
	e.pushUndo(false)
	e.coalescing = false
	was := e.units()
	fn(e.Content)
	refill(e.Content)
	e.Select(e.surviving(was))
	e.putBack(l)
	e.changed()
}

func (e *Editor) SetData(id, key string, v any) {
	n := e.node(id)
	if n == nil || e.ReadOnly {
		return
	}
	l := e.liftComposition(e.markOut)
	e.markOutside()
	e.coalescing = false
	n.Set(key, v)
	e.invalidate(id)
	e.putBack(l)
	e.changed()
}

func (e *Editor) Trigger() *Trigger { return e.trigger }

func (e *Editor) RemoveTrigger(t Trigger) {
	n := e.node(t.ID)
	if n == nil {
		return
	}
	end := min(t.Off+1+utf8.RuneCountInString(t.Query), textLen(n))
	n.SetDelta(n.Delta().Delete(t.Off, end))
	e.invalidate(t.ID)
	e.setTrigger(nil)
	e.Select(Pos{t.ID, t.Off}, Pos{t.ID, t.Off})
	e.changed()
}

func (e *Editor) invalidate(id string) {
	delete(e.layouts, id)
	if e.dirtyBlocks == nil {
		e.dirtyBlocks = map[string]bool{}
	}
	e.dirtyBlocks[id] = true
}

func (e *Editor) updateTrigger() {
	if e.trigger == nil {
		return
	}
	t := e.trigger
	n := e.node(t.ID)
	if n == nil || !e.Collapsed() || e.focus.ID != t.ID || e.focus.Off <= t.Off {
		e.setTrigger(nil)
		return
	}
	runes := []rune(n.Delta().Plain())
	if t.Off >= len(runes) || shortcut.MenuKind(runes[t.Off]) != t.Kind {
		e.setTrigger(nil)
		return
	}
	q := string(runes[t.Off+1 : min(e.focus.Off, len(runes))])
	first, _ := utf8.DecodeRuneInString(q)
	if q != "" && unicode.IsSpace(first) || utf8.RuneCountInString(q) > 40 || (t.Kind == '@' && len(q) > 0 && q[len(q)-1] == ' ' && utf8.RuneCountInString(q) > 24) {
		e.setTrigger(nil)
		return
	}
	if q != t.Query {
		t.Query = q
		e.menuIndex = 0
		e.setTrigger(t)
	}
}

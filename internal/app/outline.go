package app

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/guard"
	"leaflet/internal/theme"
	"leaflet/internal/web"
	"leaflet/locales"
)

func (h *host) OpenBlock(pageID, blockID string, at int) { h.a.openLink(pageID, blockID, at) }
func (h *host) BlockLink(blockID string) string {
	if h.a.page == nil {
		return ""
	}
	return doc.BlockLink(h.a.page.id, blockID)
}

func (h *host) FollowVideoLink(link string, done func(video string)) {
	a := h.a
	if a.page == nil {
		return
	}
	ed := a.page.editor
	go func() {
		defer guard.Recover()
		video := web.VideoLink(link)
		a.update(func() {
			if a.page != nil && a.page.editor == ed {
				done(video)
			}
		})
	}()
}

func (a *App) openBlock(pageID, blockID string) {
	a.openPage(pageID)
	if a.page == nil || a.page.id != pageID || blockID == "" {
		return
	}
	if a.page.editor.Content.Find(blockID) == nil {
		a.toast(locales.OutlineBlockGone())
		return
	}
	a.goToBlock(blockID, true)
}

func (a *App) openLink(pageID, blockID string, at int) {
	a.closePreview()
	a.openBlock(pageID, blockID)
	if at < 0 || a.page == nil || a.page.id != pageID {
		return
	}
	switch n := a.page.editor.Content.Find(blockID); {
	case n == nil:
	case n.Type == "video", n.Type == "file":
		a.seekVideo(blockID, at)
	case n.Type == "recording":
		if rec, err := a.st.Recording(n.Str("recording_id")); err == nil {
			a.seek(rec, time.Duration(at)*time.Second)
		}
	}
}

func (a *App) goToBlock(id string, focus bool) {
	ps := a.page
	for loc := ps.editor.Content.Locate(id); loc != nil && loc.Parent != nil; loc = ps.editor.Content.Locate(loc.Parent.ID) {
		if p := loc.Parent; p.Type == "toggle_list" && p.Bool("collapsed") {
			ps.editor.ToggleCollapsed(p.ID)
		}
	}
	ps.editor.Reveal(id)
	ps.editor.PlaceCaret(id, 0)
	if focus {
		ps.editor.Focus()
	}
	ps.scrollTo, ps.scrollWait, ps.held = id, 0, ""
	a.lightBlocks([]string{id})
	ps.editor.Refresh()
	if a.revSig != nil {
		a.touch()
	}
}

const blockLit = 1500 * time.Millisecond

// light tints block id of a view for a moment, which dim puts out, from when
// it is first drawn; one lit already is lit anew. A block tinted otherwise,
// as an agent's run tints those it changed while its bar shows, stays so.
func light(tinted map[string]bool, lit map[string]time.Time, id string) {
	if _, lighting := lit[id]; tinted[id] && !lighting {
		return
	}
	tinted[id], lit[id] = true, time.Time{}
}

// dim puts out the blocks lit d ago or longer, counting from when each was
// first drawn, now if not yet, and returns how soon the next goes out, or
// zero for none.
func dim(tinted map[string]bool, lit map[string]time.Time, now time.Time, d time.Duration) time.Duration {
	var next time.Duration
	for id, at := range lit {
		if at.IsZero() {
			lit[id], at = now, now
		}
		left := d - now.Sub(at)
		if left <= 0 {
			delete(lit, id)
			delete(tinted, id)
			continue
		}
		if next == 0 || left < next {
			next = left
		}
	}
	return next
}

func (a *App) dimLit() {
	a.mountUI()
	c := ui.Current()
	ps := a.page
	if ps == nil {
		return
	}
	var stop func()
	var step func()
	step = func() {
		stop = nil
		if a.page != ps {
			return
		}
		had := len(ps.lit) > 0
		next := dim(ps.tinted, ps.lit, c.Now(), blockLit)
		if had {
			ps.editor.Refresh()
			a.touch()
		}
		if next > 0 {
			stop = c.After(next, step)
		}
	}
	ui.Effect(func() {
		a.track()
		if stop != nil {
			stop()
			stop = nil
		}
		if a.page != ps || len(ps.lit) == 0 {
			return
		}
		if next := dim(ps.tinted, ps.lit, c.Now(), blockLit); next > 0 {
			stop = c.After(next, step)
		}
	})
	ui.OnCleanup(func() {
		if stop != nil {
			stop()
			stop = nil
		}
	})
}

type outlineHeadingItem struct {
	id, parent, text string
}

func (a *App) outlinePanel() {
	a.mountUI()
	ps := a.page
	if ps == nil {
		return
	}
	openSet, selSig := ps.ensureOutline()
	if ps.outlineSeen == nil {
		ps.outlineSeen = map[string]bool{}
	}
	readItems := func() []outlineHeadingItem {
		heads := ps.editor.Headings()
		if len(heads) == 0 {
			return nil
		}
		texts := make(map[string]string, len(heads))
		for _, h := range heads {
			texts[h.ID] = h.Delta().Plain()
		}
		entries := doc.Outline(heads)
		out := make([]outlineHeadingItem, len(entries))
		for i, e := range entries {
			out[i] = outlineHeadingItem{id: e.ID, parent: e.Parent, text: texts[e.ID]}
		}
		return out
	}
	seedOpen := func(items []outlineHeadingItem) {
		for _, it := range items {
			if it.parent != "" && !ps.outlineSeen[it.parent] {
				ps.outlineSeen[it.parent] = true
				openSet.Add(it.parent)
			}
		}
	}
	itemsSig := ui.NewSignalFunc(readItems(), slices.Equal)

	syncCurrent := func() {
		if ps.outlineKeys {
			return
		}
		heads := ps.editor.Headings()
		if len(heads) == 0 {
			if selSig.Peek() != "" {
				selSig.Set("")
			}
			return
		}
		current := currentHeading(heads, ps.editor.BlockTop, ps.view.Bounds().Y+2*scrollMargin)
		if selSig.Peek() != current {
			selSig.Set(current)
		}
	}
	ui.Watch(func() string {
		a.track()
		return ps.id
	}, func(_, _ string) {
		seedOpen(itemsSig.Peek())
		syncCurrent()
	})

	ui.AfterFrame(func() {
		if a.page != ps {
			return
		}
		next := readItems()
		seedOpen(next)
		itemsSig.Set(next)
		syncCurrent()
	})

	ui.Show(func() bool {
		a.track()
		return len(itemsSig.Get()) == 0
	}, func() {
		ui.Text(locales.OutlineEmpty()).Style(s.FontSize(13), s.TextColor(theme.C.TextMuted), s.Padding(22, 18))
	}, func() {
		roots := func() []string {
			a.track()
			var out []string
			for _, it := range itemsSig.Get() {
				if it.parent == "" {
					out = append(out, it.id)
				}
			}
			return out
		}
		children := func(id string) []string {
			var out []string
			for _, it := range itemsSig.Get() {
				if it.parent == id {
					out = append(out, it.id)
				}
			}
			return out
		}
		textOf := func(id string) string {
			for _, it := range itemsSig.Get() {
				if it.id == id {
					return it.text
				}
			}
			return ""
		}
		list := ui.Tree(roots, func(id string) string { return id }, children, func(id string, r ui.TreeRow) {
			ui.Show(func() bool {
				return textOf(id) == ""
			}, func() {
				ui.Text(locales.OutlineUntitledHeading()).Style(
					s.FontSize(13.5), s.SingleLine(true),
					s.TextColor(func() s.Color {
						pal := theme.Of()
						if r.Selected() {
							return pal.OnAccent.Alpha(0.75)
						}
						return pal.TextMuted
					}),
				)
			}, func() {
				ui.Text(func() string { return textOf(id) }).Style(s.FontSize(13.5), s.SingleLine(true))
			})
		}).Expanded(openSet).Select(selSig).
			RowLabel(func(id string) string { return textOf(id) }).
			Style(s.Grow(1), s.Padding(8))
		list.KeepAccent() // the heading read stays marked while the editor has the keys

		list.OnFocus(func(in bool) {
			ps.outlineKeys = in
		})
		list.OnChange(func() {
			if id := selSig.Peek(); id != "" {
				a.goToBlock(id, false)
			}
		})
		list.OnActivate(func(id string) {
			if id != "" {
				a.goToBlock(id, true)
			}
		})
	})
}

const scrollMargin = 24

const scrollWaitMax = 10

const scrollHold = 5 * time.Second

func (a *App) scrollToBlock() {
	a.mountUI()
	c := ui.Current()
	ps := a.page
	if ps == nil {
		return
	}
	ui.AfterFrame(func() {
		if a.page != ps {
			return
		}
		if ps.scrollTo == "" {
			a.holdBlock()
			return
		}
		y, ok := ps.scrollFor(ps.scrollTo)
		if !ok {
			if ps.scrollWait++; ps.scrollWait > scrollWaitMax {
				ps.scrollTo = ""
				return
			}
			ps.view.Repaint()
			a.touch()
			return
		}
		ps.scrollState().ScrollTo(0, y)
		ps.held, ps.heldUntil, ps.heldAt = ps.scrollTo, c.Now().Add(scrollHold), y
		ps.scrollTo = ""
	})
}

func (a *App) holdBlock() {
	c := ui.Current()
	ps := a.page
	if ps == nil || ps.held == "" {
		return
	}
	scroll := ps.scrollState()
	scrollY := ps.liveScrollY()
	maxY := ps.liveMaxY()
	atEnd := scrollY >= maxY-0.5
	if c.Now().After(ps.heldUntil) || abs32(scrollY-ps.heldAt) > 1 && !(atEnd && ps.heldAt > maxY) {
		ps.held = ""
		return
	}
	y, ok := ps.scrollFor(ps.held)
	if !ok {
		return
	}
	if d := y - scrollY; d > -1 && d < 1 || atEnd && y > maxY {
		ps.heldAt = scrollY
		return
	}
	scroll.ScrollTo(0, y)
	ps.heldAt = y
}

func (ps *pageState) liveScrollY() float32 {
	if ps.view.Valid() && ps.content.Valid() {
		v, c := ps.view.Bounds(), ps.content.Bounds()
		if v.H > 0 && c.H > 0 {
			return max(v.Y-c.Y, 0)
		}
	}
	return ui.Untrack(ps.scrollState().Y)
}

func (ps *pageState) liveMaxY() float32 {
	if ps.view.Valid() && ps.content.Valid() {
		v, c := ps.view.Bounds(), ps.content.Bounds()
		if v.H > 0 && c.H > 0 {
			return max(c.H-v.H, 0)
		}
	}
	return ui.Untrack(ps.scrollState().MaxY)
}

func (ps *pageState) scrollFor(id string) (float32, bool) {
	top, ok := ps.editor.BlockTop(id)
	view := ps.view.Bounds()
	if !ok || view.H == 0 {
		return 0, false
	}
	scrollY := ps.liveScrollY()
	return max(scrollY+top-view.Y-scrollMargin, 0), true
}

func currentHeading(heads []*doc.Node, top func(id string) (float32, bool), line float32) string {
	current := ""
	for _, h := range heads {
		y, ok := top(h.ID)
		if !ok {
			continue
		}
		if current == "" || y <= line {
			current = h.ID
		}
		if y > line {
			break
		}
	}
	return current
}

package app

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func (a *App) tagCounts() []store.TagCount { return a.library().Tags }

func (a *App) tagNames() []string {
	var out []string
	for _, t := range a.tagCounts() {
		out = append(out, t.Name)
	}
	return out
}

func (a *App) showTag(tag string) {
	a.ensureUI()
	for _, t := range a.tagCounts() {
		if strings.EqualFold(t.Name, tag) {
			a.tagOpen.Add("tag:" + t.Name)
		}
	}
	a.showSidebar(tabTags)
	a.touch()
}

func (a *App) tagsTree() {
	a.mountUI()
	openTagPageKey := func() string {
		if a.route.Kind != "page" {
			return ""
		}
		if cur := a.tagSel.Peek(); cur != "" {
			if id, ok := taggedPage(cur); ok && id == a.route.ID {
				_, tag, _ := strings.Cut(cur, "|")
				if a.tagOpen.PeekHas("tag:" + tag) {
					return cur
				}
			}
		}
		for _, t := range a.tagCounts() {
			if !a.tagOpen.PeekHas("tag:" + t.Name) {
				continue
			}
			for _, p := range a.library().Tagged(t.Name) {
				if p.ID == a.route.ID {
					return "tagged:" + p.ID + "|" + t.Name
				}
			}
		}
		return ""
	}
	syncSel := func() {
		want := openTagPageKey()
		if a.tagSel.Peek() != want {
			a.tagSel.Set(want)
		}
	}
	ui.Watch(func() Route {
		a.track()
		return a.route
	}, func(_, _ Route) {
		syncSel()
	})
	ui.WatchFunc(func() []string {
		return a.tagOpen.Keys()
	}, func(_, _ []string) {
		if !a.tagIn.focused {
			syncSel()
		}
	}, slices.Equal)

	ui.Show(func() bool {
		a.track()
		return len(a.tagCounts()) == 0
	}, func() {
		ui.Text(locales.SidebarNoTags()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted), style.Padding(2, 18), style.Grow(1))
	}, func() {
		roots := func() []string {
			a.track()
			tags := a.tagCounts()
			out := make([]string, 0, len(tags))
			for _, t := range tags {
				out = append(out, "tag:"+t.Name)
			}
			return out
		}
		children := func(key string) []string {
			tag, ok := strings.CutPrefix(key, "tag:")
			if !ok {
				return nil
			}
			a.track()
			tagged := a.library().Tagged(tag)
			out := make([]string, 0, len(tagged))
			for _, p := range tagged {
				out = append(out, "tagged:"+p.ID+"|"+tag)
			}
			return out
		}
		list := ui.Tree(roots, func(k string) string { return k }, children, func(key string, r ui.TreeRow) {
			a.tagItem(key, r, syncSel)
		}).Expanded(a.tagOpen).Select(a.tagSel).
			RowLabel(func(key string) string {
				a.track()
				if tag, ok := strings.CutPrefix(key, "tag:"); ok {
					return tag
				}
				id, _ := taggedPage(key)
				return a.pageTitleOf(id)
			}).Style(style.Grow(1), style.Padding(0, 8, 12))
		list.KeepAccent() // as the Pages tab's tree

		a.tagIn.observe(list.Element, syncSel)
		list.OnChange(func() {
			key := a.tagSel.Peek()
			if id, ok := taggedPage(key); ok {
				a.openPage(id)
			} else if strings.HasPrefix(key, "tag:") && a.tagIn.byPointer {
				a.tagOpen.Toggle(key)
				syncSel()
			}
		})
		list.OnActivate(func(key string) {
			if id, ok := taggedPage(key); ok {
				a.openPage(id)
			} else if strings.HasPrefix(key, "tag:") && !a.tagIn.byPointer {
				a.tagOpen.Toggle(key)
			}
		})
	})
}

func taggedPage(key string) (string, bool) {
	rest, ok := strings.CutPrefix(key, "tagged:")
	id, _, _ := strings.Cut(rest, "|")
	return id, ok
}

func (a *App) tagCountOf(tag string) int {
	for _, t := range a.tagCounts() {
		if t.Name == tag {
			return t.Count
		}
	}
	return 0
}

func (a *App) tagItem(key string, r ui.TreeRow, syncSel func()) {
	c := ui.Current()
	hovered := ui.NewSignal(false)
	row := ui.Row().Key("item:"+key).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(26), style.Gap(6), style.Align(style.Center))
	row.OnHover(func(in bool) { hovered.Set(in) })
	accent := func() bool { return r.Selected() }

	if tag, ok := strings.CutPrefix(key, "tag:"); ok {
		band := tagColor(tag).Alpha(0.1)
		row.Draw(func(p *ui.Painter, rc ui.Rect) {
			t := ui.Untrack(c.Theme)
			lead, pad := t.Space(2)+t.Space(4)+t.Space(1), t.Space(1)
			p.Fill(ui.Rect{X: rc.X - lead, Y: rc.Y - pad + 1, W: rc.W + lead + t.Space(2), H: rc.H + 2*pad - 2}, band, t.Radius)
		})
		row.Children(func() {
			ui.Text(tag).Style(
				style.FontSize(13.5), style.FontWeight(600), style.SingleLine(true),
				style.TextColor(func() style.Color {
					pal := theme.Of()
					if accent() {
						return pal.OnAccent
					}
					return tagColor(tag).Mix(pal.Text, 0.35)
				}),
			)
			ui.Spacer()
			tools(func() {
				b := iconButton("more", "ellipsis", locales.TagActions()).Style(
					style.Width(22), style.Height(22), style.Padding(3),
					style.Dynamic(func() style.Attr {
						if accent() {
							return style.TextColor(theme.Of().OnAccent)
						}
						return style.Attr{}
					}),
					style.Opacity(func() float32 {
						if hovered.Get() {
							return 1
						}
						return 0
					}),
				).IgnoreInput(func() bool { return !hovered.Get() })
				b.PopoverMenuButton(func(m *ui.Menu) { a.tagMenu(m, tag) })
			})
			ui.Text(func() string {
				a.track()
				return strconv.Itoa(a.tagCountOf(tag))
			}).Style(
				style.FontSize(12), style.Padding(0, 4),
				style.TextColor(func() style.Color {
					pal := theme.Of()
					if accent() {
						return pal.OnAccent.Alpha(0.75)
					}
					return pal.TextMuted
				}),
			)
		})
		row.PopoverMenu(func(m *ui.Menu) { a.tagMenu(m, tag) })
		r.Element().OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Mods == 0 && a.tagSel.Peek() == key {
				a.tagOpen.Toggle(key)
				syncSel()
			}
		})
		return
	}
	id, _ := taggedPage(key)
	pageTitle := func() string {
		a.track()
		if p := a.pageByID(id); p != nil {
			return p.DisplayTitle()
		}
		return ""
	}
	row.Children(func() {
		ui.Icon(theme.Icon("file-text")).Style(style.FontSize(15))
		cutTipFunc(ui.Text(pageTitle).Style(
			style.FontSize(13.5), style.Grow(1), style.SingleLine(true),
			style.Dynamic(func() style.Attr {
				a.track()
				p := a.pageByID(id)
				if p != nil && p.Title == "" && !accent() {
					return style.TextColor(theme.Of().TextMuted)
				}
				return style.Attr{}
			}),
		), pageTitle)
	})
	row.PopoverMenu(func(m *ui.Menu) {
		if p := a.pageByID(id); p != nil {
			a.pageMenu(m, *p, false)
		}
	})
}

func (a *App) tagMenu(m *ui.Menu, tag string) {
	m.Item(locales.TagRenameEllipsis()).OnClick(func() {
		a.dialogs.openRenameTag(tag)
		a.touch()
	})
	m.Separator()
	m.Item(locales.TagDelete()).Danger().OnClick(func() {
		a.deleteTag(tag)
	})
}

func (a *App) deleteTag(tag string) {
	before, err := a.st.DeleteTag(tag)
	if err != nil {
		a.toast(locales.SidebarCouldNotSave(err.Error()))
		return
	}
	a.toastAction(locales.TagDeleted(tag), locales.CommonUndo(), func() {
		for id, tags := range before {
			if err := a.st.SetPageTags(id, tags); err != nil {
				a.toast(locales.SidebarCouldNotSave(err.Error()))
				return
			}
		}
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (d *dialogs) openRenameTag(tag string) {
	d.tagOpen, d.tagOld, d.tagName, d.tagSelect = true, tag, tag, true
}

func (a *App) tagDialog() {
	a.mountUI()
	d := &a.dialogs
	dialog(&d.tagOpen, 380, func() {
		dialogHeader(locales.DialogTagRename(), locales.DialogTagRenameSubtitle(), &d.tagOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(14)).Children(func() {
			in := field("name", &d.tagName, locales.DialogTagName())
			in.AutoFocus()
			if d.tagSelect {
				d.tagSelect = false
				in.SetTextSelection(0, utf8.RuneCountInString(d.tagName))
			}
			save := func() {
				tags := store.NormalizeTags([]string{d.tagName})
				if len(tags) == 0 {
					return
				}
				if _, err := a.st.RenameTag(d.tagOld, tags[0]); err != nil {
					a.toast(locales.SidebarCouldNotSave(err.Error()))
				}
				a.tagOpen.Add("tag:" + tags[0])
				d.tagOpen = false
				a.touch()
			}
			in.OnSubmit(func() {
				save()
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.tagOpen = false
					a.touch()
				})
				primary("save", "", locales.CommonRename()).OnClick(func() {
					save()
				})
			})
		})
	})
}

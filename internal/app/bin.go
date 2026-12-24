package app

import (
	"runtime"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/core"
	"leaflet/internal/doc"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

// binState is the bin as the app shows it: what is in it, read as it is opened and again as pages and files change
// while it shows, whether it has been read yet, or why it could not be; the item chosen and its page as Markdown; and the alert asking before
// something goes for good, while it is open. The bin and the page chosen are read off the main thread, as the bin may
// hold many pages: a read that a later one has followed is not shown.
type binState struct {
	items      []store.BinItem
	read       bool
	readErr    error
	pick       store.BinRef
	shown      binShownPage
	purging    *store.BinItem
	emptying   bool
	listReads  int
	shownReads int
}

// binShownPage is a page of the bin as Markdown.
type binShownPage struct {
	of store.BinRef
	md string
}

// binName is the bin as the system names it: the Trash on a Mac, the Recycle Bin on Windows.
func binName() string {
	if runtime.GOOS == "windows" {
		return locales.BinNameWindows()
	}
	return locales.BinName()
}

func binKey(ref store.BinRef) string { return string(ref.Kind) + ":" + ref.ID }

func (a *App) openBin() { a.navigate(Route{Kind: "bin"}) }

// toggleBin opens the bin, or, while it shows, goes back to what showed before it, as Back does, or home when nothing
// did.
func (a *App) toggleBin() {
	switch {
	case a.route.Kind != "bin":
		a.openBin()
	case a.router != nil && a.router.CanGoBack():
		a.back()
	default:
		a.navigate(Route{Kind: "home"})
	}
}

// loadBin reads what is in the bin, and then the page chosen, if one still is. A read that fails keeps what an earlier
// one listed, with why.
func (a *App) loadBin() {
	a.bin.listReads++
	read, st := a.bin.listReads, a.st
	var items []store.BinItem
	var err error
	a.offMain(func() { items, err = st.Bin() }, func() {
		if read != a.bin.listReads {
			return
		}
		if a.bin.readErr = err; err == nil {
			a.bin.items, a.bin.read = items, true
		}
		a.loadBinShown()
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) pickBin(it store.BinItem) {
	a.bin.pick = it.BinRef
	a.loadBinShown()
	if a.revSig != nil {
		a.touch()
	}
}

// loadBinShown reads the page chosen as Markdown, its links to other pages by their titles as the sidebar has them.
func (a *App) loadBinShown() {
	a.bin.shownReads++
	it := a.binPicked()
	if it == nil || it.Kind != store.BinPage {
		a.bin.shown = binShownPage{}
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	read, st, ref := a.bin.shownReads, a.st, it.BinRef
	titles := map[string]string{}
	for _, list := range [][]store.Page{a.pages, a.templates} {
		for _, p := range list {
			titles[p.ID] = p.DisplayTitle()
		}
	}
	opts := a.markdownOptions()
	opts.PageTitle = func(id string) string { return titles[id] }
	var md string
	a.offMain(func() {
		if content := st.Content(ref.ID); content != nil {
			md = doc.PageMarkdown("", content, opts)
		}
	}, func() {
		if read == a.bin.shownReads {
			a.bin.shown = binShownPage{of: ref, md: md}
			if a.revSig != nil {
				a.touch()
			}
		}
	})
}

func (a *App) binPicked() *store.BinItem {
	for i, it := range a.bin.items {
		if it.BinRef == a.bin.pick {
			return &a.bin.items[i]
		}
	}
	return nil
}

func (a *App) binView() {
	a.mountUI()
	a.titleBar(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Margin(0, 0, 0, 6), s.Shrink(1), s.Overflow(s.ClipX)).Children(func() {
			ui.Icon(theme.Icon("trash")).Style(s.FontSize(14), s.TextColor(theme.C.TextMuted), s.NoShrink(true))
			ui.Text(binName()).Style(s.FontSize(13), s.TextColor(theme.C.Text), s.SingleLine(true), s.Shrink(1))
		})
		ui.Spacer()
		a.syncStatus()
		tools(func() {
			ui.Show(func() bool {
				a.track()
				return len(a.bin.items) > 0
			}, func() {
				button("empty-bin", "trash", locales.BinEmptyButton(binName())).OnClick(func() {
					a.bin.emptying = true
					a.touch()
				})
			})
			a.panelToggle()
		})
	})
	ui.Row().Key("bin").Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
		ui.Column().Key("bin-list").Style(s.Width(340), s.NoShrink(true), s.BorderColor(theme.C.Divider), s.BorderWidth(0, 1, 0, 0)).Children(func() {
			ui.Column().Style(s.Padding(18, 18, 12), s.Gap(4)).Children(func() {
				ui.Text(binName()).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(theme.C.Text))
				ui.Text(locales.BinHint(store.BinDays)).Style(s.FontSize(12.5), s.TextColor(theme.C.TextMuted))
			})
			ui.Show(func() bool {
				a.track()
				return a.bin.readErr != nil
			}, func() {
				ui.Text(func() string {
					a.track()
					if a.bin.readErr == nil {
						return ""
					}
					return locales.BinCouldNotRead(binName(), a.bin.readErr.Error())
				}).Style(s.FontSize(12.5), s.TextColor(theme.C.Danger), s.Padding(0, 18, 12))
			})
			// The bin shows as empty only as its last read found it so.
			ui.Show(func() bool {
				a.track()
				return len(a.bin.items) == 0 && a.bin.read && a.bin.readErr == nil
			}, func() {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
					ui.Icon(theme.Icon("trash")).Style(s.FontSize(30), s.TextColor(theme.C.ChartMuted))
					ui.Text(locales.BinNothing(binName())).Style(s.FontSize(14), s.TextColor(theme.C.TextMuted))
				})
			})
			ui.Show(func() bool {
				a.track()
				return len(a.bin.items) > 0
			}, func() {
				ui.ScrollView().Key("bin-scroll").Style(s.Grow(1), s.Padding(0, 8, 12)).Children(func() {
					ui.For(func() []store.BinItem {
						a.track()
						return a.bin.items
					}, func(it store.BinItem) string {
						return binKey(it.BinRef)
					}, func(it store.BinItem) {
						a.binRow(it)
					})
				})
			})
		})
		ui.Column().Key("bin-shown").Style(s.Grow(1)).Children(func() {
			type shownKey struct {
				hasPick bool
				ref     store.BinRef
				title   string
				pages   int
				hasList bool
			}
			ui.DynamicOn(func() shownKey {
				a.track()
				if it := a.binPicked(); it != nil {
					return shownKey{hasPick: true, ref: it.BinRef, title: it.Title, pages: it.Pages}
				}
				return shownKey{hasList: len(a.bin.items) > 0}
			}, func(k shownKey) {
				if k.hasPick {
					if it := ui.Untrack(a.binPicked); it != nil {
						a.binShown(*it)
						return
					}
				}
				if k.hasList {
					ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
						ui.Text(locales.BinChoose()).Style(s.TextColor(theme.C.TextMuted), s.Balance(true))
					})
				}
			})
		})
	})
	a.binAlerts()
}

func binIcon(it store.BinItem) string {
	switch {
	case it.Kind == store.BinFile:
		return "file"
	case it.Template:
		return "layout-template"
	}
	return "file-text"
}

func (a *App) binRow(it store.BinItem) {
	row := cutTip(ui.ButtonBase().Key("bin-row:"+binKey(it.BinRef)).Label(it.Title), it.Title).Style(
		s.Padding(8, 10), s.Radius(7), s.Gap(10), s.Align(s.Center), s.Justify(s.Start), s.Width(s.Fill),
		s.Dynamic(func() s.Attr {
			a.track()
			pal := theme.Of()
			if a.bin.pick == it.BinRef {
				return s.Background(pal.NavSelected)
			}
			return s.Hover(s.Background(pal.Hover))
		}),
	)
	row.Children(func() {
		if it.Icon != "" {
			ui.Text(it.Icon).Style(s.FontSize(15), s.NoShrink(true))
		} else {
			ui.Icon(theme.Icon(binIcon(it))).Style(s.FontSize(15), s.TextColor(theme.C.TextMuted), s.NoShrink(true))
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
			ui.Text(it.Title).Style(s.FontSize(13.5), s.FontWeight(550), s.TextColor(theme.C.Text), s.SingleLine(true))
			ui.Text(core.BinWhen(it, time.Now())).Style(s.FontSize(11.5), s.TextColor(theme.C.TextMuted), s.SingleLine(true))
		})
	})
	row.PopoverMenu(func(m *ui.Menu) { a.binMenu(m, it) })
	row.OnClick(func() { a.pickBin(it) })
}

func (a *App) binMenu(m *ui.Menu, it store.BinItem) {
	m.Item(locales.BinRestore()).OnClick(func() {
		a.restoreFromBin(it)
	})
	if it.Kind == store.BinPage {
		m.Item(locales.BinHistory()).OnClick(func() {
			a.openHistory(it.ID)
		})
	}
	m.Separator()
	m.Item(locales.BinDeleteForever()).Danger().OnClick(func() {
		item := it
		a.bin.purging = &item
		a.touch()
	})
}

// binShown shows the item chosen: a page as it was, which can only be read, and its history.
func (a *App) binShown(it store.BinItem) {
	ui.Row().Key("bin-actions").Style(s.Padding(10, 16), s.Gap(8), s.Align(s.Center), s.BorderColor(theme.C.Divider), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Icon(theme.Icon("trash")).Style(s.FontSize(13), s.TextColor(theme.C.TextMuted), s.NoShrink(true))
		ui.Text(locales.BinInBin(binName())).Style(s.FontSize(12.5), s.TextColor(theme.C.TextMuted), s.SingleLine(true), s.Shrink(1))
		ui.Spacer()
		if it.Kind == store.BinPage {
			button("bin-history", "history", locales.BinHistory()).OnClick(func() {
				a.openHistory(it.ID)
			})
		}
		danger("bin-purge", locales.BinDeleteForever()).OnClick(func() {
			item := it
			a.bin.purging = &item
			a.touch()
		})
		primary("bin-restore", "rotate-ccw", locales.BinRestore()).OnClick(func() {
			a.restoreFromBin(it)
		})
	})
	ui.ScrollView().Key("bin-shown-scroll:" + binKey(it.BinRef)).Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(32, 40, 120)).Children(func() {
			ui.Text(it.Title).Style(
				s.Dynamic(func() s.Attr {
					a.track()
					_ = theme.FontsChosen()
					sz := float32(max(a.settings.TextSize, 12))
					return s.Of(s.Font(theme.PageFamily(it.Title)), s.FontSize(sz*2.15))
				}),
				s.FontWeight(700), s.TextColor(theme.C.Text),
			)
			notes := []string{core.BinWhen(it, time.Now())}
			switch {
			case it.Kind == store.BinFile:
				notes = append(notes, locales.BinFile(), locales.CardSizeBytes(int(it.File.SizeBytes)))
			case it.Template:
				notes = append(notes, locales.BinTemplate())
			}
			if it.Pages > 1 {
				notes = append(notes, locales.BinPages(it.Pages))
			}
			for _, n := range notes {
				ui.Text(n).Style(s.FontSize(13), s.TextColor(theme.C.TextMuted))
			}
			if it.Kind != store.BinPage {
				return
			}
			ui.Box().Style(s.Height(10))
			ui.DynamicOn(func() string {
				a.track()
				if shown := a.bin.shown; shown.of == it.BinRef {
					return shown.md
				}
				return ""
			}, func(md string) {
				if md != "" {
					markdownView(md, &a.pageMD).Style(s.Dynamic(func() s.Attr {
						a.track()
						_ = theme.FontsChosen()
						sz := float32(max(a.settings.TextSize, 12))
						return s.Of(s.Font(theme.PageFamily(md)), s.FontSize(sz))
					}))
				}
			})
		})
	})
}

func (a *App) binAlerts() {
	confirmAlert(
		func() bool { return a.bin.purging != nil },
		func() string {
			a.track()
			if a.bin.purging == nil {
				return ""
			}
			return locales.BinDeleteForeverTitle(a.bin.purging.Title)
		},
		locales.BinDeleteForeverMessage(),
		locales.BinDeleteForever(),
		func() {
			if it := a.bin.purging; it != nil {
				item := *it
				a.bin.purging = nil
				a.purgeFromBin(func(cr *core.Core) error { return cr.PurgeBin(item.BinRef) }, locales.BinDeletedForever(item.Title))
			}
		},
		func() {
			a.bin.purging = nil
		},
	)
	confirmAlert(
		func() bool { return a.bin.emptying },
		locales.BinEmptyTitle(binName()),
		locales.BinEmptyMessage(),
		locales.BinEmptyButton(binName()),
		func() {
			a.bin.emptying = false
			a.purgeFromBin((*core.Core).EmptyBin, locales.BinEmptied(binName()))
		},
		func() {
			a.bin.emptying = false
		},
	)
}

// purgeFromBin deletes for good off the main thread, as the whole bin may hold many pages and files. The bin shows anew
// as the store tells what changed (reload).
func (a *App) purgeFromBin(purge func(*core.Core) error, done string) {
	cr := a.core()
	var err error
	a.offMain(func() { err = purge(cr) }, func() {
		if err != nil {
			a.toast(locales.SidebarCouldNotDelete(err.Error()))
		} else {
			a.toast(done)
		}
		if a.revSig != nil {
			a.touch()
		}
	})
}

// restoreFromBin takes an item out of the bin on the main thread, as a page coming back is linked in its parent, which
// may be open in the editor. Its page is listed at once, for the toast's Open; the bin shows anew as the store tells
// what changed (reload).
func (a *App) restoreFromBin(it store.BinItem) {
	if err := a.pageCore().RestoreFromBin(it.BinRef); err != nil {
		a.toast(locales.AppErrorRestore(err.Error()))
		return
	}
	reread(&a.pages, a.st.Pages)
	reread(&a.templates, a.st.Templates)
	reread(&a.files, a.st.Files)
	if a.bin.pick == it.BinRef {
		a.bin.pick = store.BinRef{}
	}
	if it.Kind == store.BinFile || it.Template {
		a.toast(locales.BinRestored(it.Title))
		return
	}
	id := it.ID
	a.toastAction(locales.BinRestored(it.Title), locales.CommonOpen(), func() { a.openPage(id) })
}

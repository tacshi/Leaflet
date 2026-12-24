package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/mathtex"
	"leaflet/internal/rendered"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func (a *App) renderedBlock(n *doc.Node, width float32) {
	a.ensureMounted()
	_, source := doc.BlockSource(n)
	name, empty, edit := locales.RenderedMath(), locales.RenderedWriteFormula(), locales.RenderedEditMath()
	var page func() string
	if n.Type == "diagram" {
		name, empty, edit = locales.RenderedDiagram(), locales.RenderedWriteDiagram(), locales.RenderedEditDiagram()
		page = func() string { return rendered.DiagramPage(source, hexOf(theme.Peek().Surface), false) }
		key, id := blockView(n.ID), n.ID
		ui.OnCleanup(func() {
			if a.page == nil || !a.page.editor.HasBlock(id) {
				a.letGoEmbed(key)
				delete(a.embedIn, key)
				delete(a.embedSizes, key)
				delete(a.embedFailed, key)
				delete(a.embedToPage, key)
			}
		})
	}
	const pad = 12
	hovered := ui.NewSignal(false)
	box := ui.Column().Key("rendered:"+n.ID).Style(
		s.Padding(4, pad, pad), s.Gap(4), s.Radius(8), s.BorderWidth(1),
		s.Background(theme.C.Surface),
		s.BorderColor(func() s.Color {
			if hovered.Get() {
				return theme.Of().Divider
			}
			return s.Transparent
		}),
	).OnHover(func(in bool) { hovered.Set(in) })
	box.Children(func() {
		ui.Row().Style(s.Height(26), s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Text(name).Style(
				s.FontSize(12), s.TextColor(theme.C.TextMuted), s.Grow(1),
				s.Opacity(func() float32 {
					if hovered.Get() {
						return 1
					}
					return 0
				}),
			)
			if n.Type == "diagram" && strings.TrimSpace(source) != "" {
				a.zoomTools(blockView(n.ID), hovered)
				barButton("full", "maximize-2", locales.RenderedFullScreen(), hovered).OnClick(func() {
					if a.page != nil {
						a.page.fullDiagram = n.ID
						a.touch()
					}
				})
			}
			ui.Show(func() bool {
				a.track()
				return a.page != nil && !a.page.editor.ReadOnly && strings.TrimSpace(source) != ""
			}, func() {
				b := ui.ButtonBase().Key("edit").Style(
					s.Height(24), s.Padding(0, 8), s.Gap(4), s.Radius(6), s.Align(s.Center),
					s.Opacity(func() float32 {
						if hovered.Get() {
							return 1
						}
						return 0
					}),
					s.Dynamic(func() s.Attr {
						pal := theme.Of()
						return s.Of(
							s.TextColor(pal.TextMuted),
							s.Hover(s.Background(pal.Hover), s.TextColor(pal.Text)),
						)
					}),
				).IgnoreInput(func() bool { return !hovered.Get() }).Label(edit)
				b.Children(func() {
					ui.Icon(theme.Icon("pencil")).Style(s.FontSize(12))
					ui.Text(locales.CommonEdit()).Style(s.FontSize(12))
				})
				b.OnClick(func() {
					a.dialogs.openSource(a.liveNode(n))
					a.touch()
				})
			})
		})
		if strings.TrimSpace(source) == "" {
			b := ui.ButtonBase().Key("write").Style(
				s.Height(56), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center),
				s.Gap(6), s.Radius(6), s.Background(theme.C.Ground),
				s.Dynamic(func() s.Attr {
					pal := theme.Of()
					return s.Of(
						s.TextColor(pal.TextMuted),
						s.Hover(s.TextColor(pal.Text)),
					)
				}),
			).Label(empty)
			b.Children(func() {
				icon := "sigma"
				if n.Type == "diagram" {
					icon = "workflow"
				}
				ui.Icon(theme.Icon(icon)).Style(s.FontSize(15))
				ui.Text(empty).Style(s.FontSize(13))
			})
			b.OnClick(func() {
				if a.page != nil && !a.page.editor.ReadOnly {
					a.dialogs.openSource(a.liveNode(n))
					a.touch()
				}
			})
			return
		}
		if n.Type == "math_equation" {
			a.formula(source, width-2-2*pad)
			return
		}
		in := embedInput{src: source, kind: n.Type}
		a.sandbox(blockView(n.ID), in, page, width-2-2*pad, func(content float32) float32 {
			return min(max(content, 32), 1600)
		}, 220)
	})
}

// formula draws a formula block's formula on lines of its own, in the
// middle of the block: broken where it is wider than the block and has
// places to break, and as its source where it is no formula.
func (a *App) formula(tex string, width float32) {
	ui.DynamicOn(func() float64 {
		a.track()
		return a.settings.TextSize
	}, func(ts float64) {
		size := float32(ts)
		f, ok := mathtex.Display(tex, size, 0)
		if ok && f.Width > width {
			f, ok = mathtex.Display(tex, size, width)
		}
		if !ok {
			ui.Text(tex).Key("source").Style(s.Font("monospace"), s.FontSize(12.5), s.TextColor(theme.C.Danger)).Selectable()
			return
		}
		const pad = 8
		box := ui.Box().Key("formula").Style(s.Width(s.Fill), s.Height(f.Ascent+f.Descent+2*pad)).Label(tex)
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			editor.PaintFormula(p, f, theme.Peek().Text, r.X+max((r.W-f.Width)/2, 0), r.Y+pad+f.Ascent)
		})
		ui.Effect(func() {
			theme.Of()
			box.Repaint()
		})
	})
}

func barButton(key, icon, label string, hovered *ui.Signal[bool]) ui.Element {
	b := ui.ButtonBase().Key(key).Style(
		s.Width(24), s.Height(24), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
		s.Dynamic(func() s.Attr {
			pal := theme.Of()
			return s.Of(
				s.TextColor(pal.TextMuted),
				s.Hover(s.Background(pal.Hover), s.TextColor(pal.Text)),
			)
		}),
	).Label(label).Tooltip(label)
	if hovered != nil {
		b.Style(s.Opacity(func() float32 {
			if hovered.Get() {
				return 1
			}
			return 0
		})).IgnoreInput(func() bool { return !hovered.Get() })
	}
	b.Children(func() { ui.Icon(theme.Icon(icon)).Style(s.FontSize(13)) })
	return b
}

func (a *App) zoomTools(key string, hovered *ui.Signal[bool]) {
	ui.Show(func() bool {
		a.track()
		return a.embedZoomed[key]
	}, func() {
		barButton("zoom-fit", "rotate-ccw", locales.RenderedZoomFit(), hovered).OnClick(func() {
			a.zoomEmbed(key, "fit")
		})
	})
	barButton("zoom-out", "zoom-out", locales.RenderedZoomOut(), hovered).OnClick(func() {
		a.zoomEmbed(key, "out")
	})
	barButton("zoom-in", "zoom-in", locales.RenderedZoomIn(), hovered).OnClick(func() {
		a.zoomEmbed(key, "in")
	})
}

func (a *App) fullDiagram(n *doc.Node) {
	a.ensureMounted()
	key := fullView(n.ID)
	_, source := doc.BlockSource(n)
	ui.OnCleanup(func() {
		a.letGoEmbed(key)
		delete(a.embedIn, key)
		delete(a.embedSizes, key)
	})
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, pagePadX, 16)).Children(func() {
		ui.Row().Style(s.Height(40), s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Text(locales.RenderedDiagram()).Style(s.FontSize(12), s.TextColor(theme.C.TextMuted), s.Grow(1))
			a.zoomTools(key, nil)
			barButton("exit-full", "minimize-2", locales.RenderedExitFullScreen(), nil).OnClick(func() {
				a.leaveFullDiagram()
			})
		})
		a.sandbox(key, embedInput{src: source, kind: "full"}, func() string {
			return rendered.DiagramPage(source, hexOf(theme.Peek().Surface), true)
		}, 0, nil, 0)
	})
	ui.Shortcut(0, ui.KeyEscape, a.leaveFullDiagram)
}

func (a *App) leaveFullDiagram() {
	ps := a.page
	if ps == nil || ps.fullDiagram == "" {
		return
	}
	key := fullView(ps.fullDiagram)
	ps.fullDiagram = ""
	a.letGoEmbed(key)
	delete(a.embedIn, key)
	delete(a.embedSizes, key)
	if a.revSig != nil {
		a.touch()
	}
}

func (d *dialogs) openSource(n *doc.Node) {
	d.sourceOpen, d.sourceID, d.sourceKind = true, n.ID, n.Type
	_, d.sourceText = doc.BlockSource(n)
	d.touch()
}

func (a *App) sourceDialog() {
	a.ensureMounted()
	d := &a.dialogs
	dialog(&d.sourceOpen, 600, func() {
		dialogHeader(
			func() string {
				a.track()
				if d.sourceKind == "diagram" {
					return locales.RenderedDiagram()
				}
				return locales.RenderedMath()
			},
			func() string {
				a.track()
				if d.sourceKind == "diagram" {
					return locales.RenderedDiagramHelp()
				}
				return locales.RenderedMathHelp()
			},
			&d.sourceOpen,
		)
		srcSig := bindPtr(a, &d.sourceText)
		ui.Column().Style(s.Padding(0, 20, 20), s.Gap(12)).Children(func() {
			ui.TextArea(srcSig).Key("source").Style(s.Height(220), s.Font("monospace"), s.FontSize(12.5)).AutoFocus()
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.sourceOpen = false
					a.touch()
				})
				primary("save", "", locales.CommonSave()).OnClick(func() {
					if a.page != nil && a.canSaveIn(a.page.editor) {
						id, text := d.sourceID, d.sourceText
						a.page.editor.Edit(func(content *doc.Content) {
							if n := content.Find(id); n != nil {
								key, _ := doc.BlockSource(n)
								n.Set(key, strings.Trim(text, "\n"))
							}
						})
						d.sourceOpen = false
						a.touch()
					}
				})
			})
		})
	})
}

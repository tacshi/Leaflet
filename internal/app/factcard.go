package app

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/netimage"

	"leaflet/internal/doc"
	"leaflet/internal/editor"
	"leaflet/internal/menu"
	"leaflet/internal/theme"
	"leaflet/locales"
)

// factCardBlock is a card block of the open page: the card, and while the
// pointer is on it, a button to edit it where the page can be edited.
func (a *App) factCardBlock(n *doc.Node, width float32) {
	a.ensureMounted()
	hovered := ui.NewSignal(false)
	wrap := ui.Box().Key("factcard:" + n.ID).Style(style.Width(style.Fill)).
		OnHover(func(in bool) { hovered.Set(in) })
	wrap.Children(func() {
		a.factCard(doc.CardOf(n), width)
		ui.Show(func() bool {
			a.track()
			return a.page != nil && !a.page.editor.ReadOnly
		}, func() {
			barButton("edit", "pencil", locales.EditorEditCard(), hovered).
				Style(style.Position(style.Absolute), style.Top(8), style.Right(8)).
				OnClick(func() {
					if a.page != nil {
						a.dialogs.openCard(n.ID, a.page.editor)
						a.touch()
					}
				})
		})
	})
}

// factCard draws a card width wide: as figures, its values large side by
// side, or as details, a line each beside its picture.
func (a *App) factCard(card doc.Card, width float32) {
	a.ensureMounted()
	box := ui.Column().Style(
		style.Width(style.Fill), style.Padding(14, 16), style.Gap(10), style.Radius(10),
		style.BorderWidth(1), style.BorderColor(theme.C.Divider), style.Background(theme.C.Surface),
	).Role(ui.RoleGroup).Label(card.Title)
	box.Children(func() {
		if card.Title != "" || card.Icon != "" {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.PaddingEnd(28)).Children(func() {
				if card.Icon != "" {
					ui.Icon(theme.Icon(card.Icon)).Style(style.FontSize(17), style.TextColor(theme.C.TextSecondary))
				}
				ui.Text(card.Title).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(theme.C.Text), style.Grow(1), style.Shrink(1))
			})
		}
		if card.Layout == doc.CardFigures {
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Justify(style.SpaceBetween), style.Gap(28)).Children(func() {
				for i, f := range card.Facts {
					val := f.Value
					ui.Column().Key(i).Style(style.Gap(2), style.MinWidth(96)).Children(func() {
						if f.Label != "" {
							ui.Text(f.Label).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
						}
						ui.Spans(func() []ui.Span {
							theme.FontsChosen()
							pal := theme.Of()
							return editor.InlineSpans(val, 24, 700, pal.Text, pal)
						}).Style(style.LineHeight(1.25))
					})
				}
			})
			a.cardNote(card)
			return
		}
		side := min(max(width*0.26, 96), 190)
		ui.Row().Style(style.Width(style.Fill), style.Gap(16), style.Align(style.Start)).Children(func() {
			if card.Image != "" {
				imgURL := card.Image
				ui.Show(func() bool {
					_, failed := a.images.get(imgURL, factSide)
					return !failed
				}, func() {
					netimage.Image(imgURL, netimage.Options{MaxSide: factSide, Placeholder: style.Palette.Surface}).
						Key("img:"+imgURL).
						Style(style.Width(side), style.Height(side*5/4), style.Radius(12), style.NoShrink(true))
				})
			}
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(6)).Children(func() {
				for i, f := range card.Facts {
					line := f.Value
					if f.Label != "" {
						line = doc.EscapeInline(f.Label) + doc.FactSeparator(f.Label) + f.Value
					}
					ui.Spans(func() []ui.Span {
						theme.FontsChosen()
						pal := theme.Of()
						return editor.InlineSpans(line, 14, 400, pal.Text, pal)
					}).Key(i).Style(style.Width(style.Fill), style.LineHeight(1.5))
				}
				a.cardNote(card)
			})
		})
	})
}

// cardNote is a card's note, muted, and a chip for its sources.
func (a *App) cardNote(card doc.Card) {
	if card.Note == "" && len(card.Sources) == 0 {
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
		if card.Note != "" {
			note := card.Note
			ui.Spans(func() []ui.Span {
				theme.FontsChosen()
				pal := theme.Of()
				return editor.InlineSpans(note, 12.5, 400, pal.TextMuted, pal)
			}).Key("note").Style(style.Shrink(1))
		}
		sourceChip(card.Sources)
	})
}

// sourceChip names a card's first source, and how many more there are:
// a click opens the one, or a menu of them all.
func sourceChip(sources []doc.CardSource) {
	if len(sources) == 0 {
		return
	}
	names := make([]string, len(sources))
	for i, s := range sources {
		names[i] = doc.SourceName(s)
	}
	chip := ui.ButtonBase().Key("sources").Style(
		style.Height(20), style.Padding(0, 8), style.Gap(4), style.Radius(999),
		style.Align(style.Center), style.Cursor(style.CursorPointer),
		style.Dynamic(func() style.Attr {
			pal := theme.Of()
			return style.Of(
				style.Background(pal.Ground),
				style.TextColor(pal.TextMuted),
				style.Hover(style.Background(pal.Hover.Over(pal.Ground)), style.TextColor(pal.Text)),
			)
		}),
	).Label(func() string {
		return locales.CardSourcesLabel(strings.Join(names, locales.CardSourcesSeparator()))
	}).Tooltip(strings.Join(names, "\n"))
	chip.Children(func() {
		ui.Text(names[0]).Style(style.FontSize(11.5), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(150))
		if len(sources) > 1 {
			ui.Textf("+%d", len(sources)-1).Style(style.FontSize(11.5))
		}
	})
	if len(sources) == 1 {
		chip.OnClick(func() {
			openLink(sources[0].URL)
		})
		return
	}
	chip.PopoverMenuButton(func(m *ui.Menu) {
		for i, s := range sources {
			m.Item(names[i]).Subtitle(doc.SiteName(s.URL)).OnClick(func() {
				openLink(s.URL)
			})
		}
	})
}

type chatCardState struct {
	open bool
	code string
	w    float32
}

// chatCard draws a ```card fence of an agent's answer or a comment as the
// card it holds, once its fence closes, width() wide; one that holds none
// shows as the code it is. Without picture the card leaves its picture out,
// as a comment's does: anyone the page's public link reaches can write one,
// and its picture would be fetched from where they say as the thread shows.
// A card without its picture takes no width, so width may then be nil.
func (a *App) chatCard(width func() float32, picture bool) func(*markdown.CodeBlockView) {
	return func(b *markdown.CodeBlockView) {
		a.ensureMounted()
		ui.DynamicOn(func() chatCardState {
			if b.Open() {
				return chatCardState{open: true}
			}
			st := chatCardState{code: b.Code()}
			if picture && width != nil {
				st.w = width()
			}
			return st
		}, func(st chatCardState) {
			if st.open {
				shimmer(locales.HostSlashCard(), 13)
				return
			}
			n, ok := doc.CardNodeFromJSON(st.code)
			if !ok {
				markdown.DefaultCodeBlock(b)
				return
			}
			card := doc.CardOf(n)
			if !picture {
				card.Image = ""
			}
			a.factCard(card, st.w)
		})
	}
}

// cardIcons are the card icons as menu items show them, each made once.
var cardIcons = map[string]ui.MenuIcon{}

func cardMenuIcon(name string) ui.MenuIcon {
	icon, ok := cardIcons[name]
	if !ok {
		if made, err := mygo.NewMenuIconSVG(theme.Icon(name), true); err == nil {
			icon = made
		}
		cardIcons[name] = icon
	}
	return icon
}

// cardIconLabel names a card icon, one of doc.CardIcons, in the app's
// language; an icon it does not know keeps its Lucide name.
func cardIconLabel(name string) string {
	switch name {
	case "bus":
		return locales.CardIconBus()
	case "train-front":
		return locales.CardIconTrainFront()
	case "tram-front":
		return locales.CardIconTramFront()
	case "car":
		return locales.CardIconCar()
	case "bike":
		return locales.CardIconBike()
	case "footprints":
		return locales.CardIconFootprints()
	case "plane":
		return locales.CardIconPlane()
	case "ship":
		return locales.CardIconShip()
	case "map-pin":
		return locales.CardIconMapPin()
	case "clock":
		return locales.CardIconClock()
	case "calendar":
		return locales.CardIconCalendar()
	case "ticket":
		return locales.CardIconTicket()
	case "banknote":
		return locales.CardIconBanknote()
	case "wallet":
		return locales.CardIconWallet()
	case "phone":
		return locales.CardIconPhone()
	case "hospital":
		return locales.CardIconHospital()
	case "utensils":
		return locales.CardIconUtensils()
	case "bed-double":
		return locales.CardIconBedDouble()
	case "building-2":
		return locales.CardIconBuilding2()
	case "graduation-cap":
		return locales.CardIconGraduationCap()
	case "shopping-bag":
		return locales.CardIconShoppingBag()
	case "info":
		return locales.CardIconInfo()
	case "star":
		return locales.CardIconStar()
	case "sun":
		return locales.CardIconSun()
	case "cloud-rain":
		return locales.CardIconCloudRain()
	case "thermometer":
		return locales.CardIconThermometer()
	case "globe":
		return locales.CardIconGlobe()
	case "user":
		return locales.CardIconUser()
	case "package":
		return locales.CardIconPackage()
	case "trending-up":
		return locales.CardIconTrendingUp()
	}
	return name
}

func (d *dialogs) openCard(id string, ed *editor.Editor) {
	n := ed.Content.Find(id)
	if n == nil {
		return
	}
	card := doc.CardOf(n)
	d.cardOpen, d.cardID, d.cardEditor, d.cardError = true, id, ed, ""
	d.cardLayout = 1
	if card.Layout == doc.CardFigures {
		d.cardLayout = 0
	}
	d.cardIcon, d.cardTitle, d.cardImage, d.cardNote = card.Icon, card.Title, card.Image, card.Note
	d.cardFacts, d.cardSources = menu.CardFactsText(card), menu.CardSourcesText(card)
	d.touch()
}

func (a *App) cardDialog() {
	a.ensureMounted()
	d := &a.dialogs
	dialog(&d.cardOpen, 560, func() {
		dialogHeader(locales.DialogCardTitle(), locales.DialogCardSubtitle(), &d.cardOpen)
		layoutSig := bindPtr(a, &d.cardLayout)
		factsSig := bindPtr(a, &d.cardFacts)
		sourcesSig := bindPtr(a, &d.cardSources)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(12)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Segmented(layoutSig, locales.DialogCardFigures(), locales.DialogCardDetails()).Key("layout")
				ui.Spacer()
				iconText := func() string {
					a.track()
					if d.cardIcon != "" {
						return locales.DialogCardIcon()
					}
					return locales.DialogCardNoIcon()
				}
				iconBtn := ui.Button("").Key("icon").Label(iconText)
				iconBtn.Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Show(func() bool {
							a.track()
							return d.cardIcon != ""
						}, func() {
							ui.Icon(func() *ui.SVG {
								a.track()
								if d.cardIcon == "" {
									return theme.Icon("info")
								}
								return theme.Icon(d.cardIcon)
							}).Style(style.FontSize(14))
						})
						ui.Text(iconText).Style(style.SingleLine(true))
					})
				})
				iconBtn.Menu(func(m *ui.Menu) {
					cur := d.cardIcon
					m.Item(locales.DialogCardNoIcon()).Radio(cur == "").OnClick(func() {
						d.cardIcon = ""
						a.touch()
					})
					m.Separator()
					for _, name := range doc.CardIcons {
						m.Item(cardIconLabel(name)).Icon(cardMenuIcon(name)).Radio(cur == name).OnClick(func() {
							d.cardIcon = name
							a.touch()
						})
					}
				})
			})
			field("title", &d.cardTitle, locales.DialogFieldTitle())
			ui.Show(func() bool {
				return layoutSig.Get() == 1
			}, func() {
				field("image", &d.cardImage, locales.DialogCardPicture())
			})
			ui.TextArea(factsSig).Placeholder(locales.DialogCardFacts()).Key("facts").Style(style.Height(140), style.FontSize(13))
			field("note", &d.cardNote, locales.DialogCardNote())
			ui.TextArea(sourcesSig).Placeholder(locales.DialogCardSources()).Key("sources").Style(style.Height(70), style.FontSize(12.5))
			ui.Show(func() bool {
				a.track()
				return d.cardError != ""
			}, func() {
				ui.Text(func() string {
					a.track()
					return d.cardError
				}).Style(style.FontSize(12.5), style.TextColor(theme.C.DangerText))
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.cardOpen = false
					a.touch()
				})
				primary("save", "", locales.DialogCardSave()).OnClick(func() {
					if !a.canSaveIn(d.cardEditor) {
						return
					}
					layout := doc.CardDetails
					if d.cardLayout == 0 {
						layout = doc.CardFigures
					}
					image := d.cardImage
					if layout == doc.CardFigures {
						image = ""
					}
					data, err := menu.CardFromText(layout, d.cardIcon, d.cardTitle, image, d.cardFacts, d.cardNote, d.cardSources)
					if err != nil {
						d.cardError = err.Error()
						a.touch()
						return
					}
					id := d.cardID
					d.cardEditor.Edit(func(content *doc.Content) {
						if n := content.Find(id); n != nil {
							if author, ok := n.Data["author"]; ok {
								data["author"] = author
							}
							n.Data = data
						}
					})
					d.cardOpen = false
					a.touch()
				})
			})
		})
	})
}

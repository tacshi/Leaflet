package app

import (
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"

	"leaflet/internal/doc"
	"leaflet/internal/recording"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/internal/web"
	"leaflet/internal/webpage"
	"leaflet/locales"
)

func (a *App) ensureMounted() {
	if currentApp() == a {
		a.ensureUI()
		return
	}
	a.mountUI()
}

func (a *App) liveNode(n *doc.Node) *doc.Node {
	if a.page != nil && a.page.editor != nil && n != nil {
		if f := a.page.editor.Content.Find(n.ID); f != nil {
			return f
		}
	}
	return n
}

type webAnswers[T any] struct {
	answers map[string]T
	asking  map[string]bool
	failed  map[string]time.Time
}

func (w *webAnswers[T]) get(a *App, key string, ask func() (T, error), got func(T)) T {
	var zero T
	if v, ok := w.answers[key]; ok {
		return v
	}
	if w.asking[key] || time.Since(w.failed[key]) < imageRetry {
		return zero
	}
	if w.answers == nil {
		w.answers, w.asking, w.failed = map[string]T{}, map[string]bool{}, map[string]time.Time{}
	}
	w.asking[key] = true
	var v T
	var err error
	a.offMain(func() { v, err = ask() }, func() {
		delete(w.asking, key)
		if err != nil {
			w.failed[key] = time.Now()
			a.later(imageRetry, func() {})
			return
		}
		delete(w.failed, key)
		w.answers[key] = v
		got(v)
	})
	if ans, ok := w.answers[key]; ok {
		return ans
	}
	return zero
}

func (w *webAnswers[T]) settled(key string) bool {
	_, answered := w.answers[key]
	_, failed := w.failed[key]
	return answered || failed
}

func (a *App) linkInfoFor(pageID, link string, redraw func()) web.LinkInfo {
	return a.linkInfo.get(a, link, func() (web.LinkInfo, error) {
		info, err := web.LookUp(link)
		if err != nil {
			log.Printf("link %s: %v", link, err)
		}
		return info, err
	}, func(info web.LinkInfo) {
		a.keepLinkInfo(pageID, link, info)
		if redraw != nil {
			redraw()
		}
	})
}

func (a *App) keepLinkInfo(pageID, link string, info web.LinkInfo) {
	if info.Title == "" || !a.canEdit(pageID) {
		return
	}
	if ed := a.openEditor(pageID); ed != nil {
		if ed.ReadOnly {
			return
		}
		var ids []string
		ed.Content.Walk(func(n, _ *doc.Node) {
			if web.Lacking(n, link) {
				ids = append(ids, n.ID)
			}
		})
		for _, id := range ids {
			for k, v := range info.Data() {
				ed.SetData(id, k, v)
			}
		}
		return
	}
	err := a.pageCore().EditPage(pageID, func(c *doc.Content) bool { return info.Fill(c, link) })
	if err != nil {
		log.Printf("link %s: %v", link, err)
	}
}

func cardButton[V ui.StringValue](key string, label V) ui.Element {
	return ui.ButtonBase().Key(key).Style(
		style.Width(style.Fill), style.Radius(8), style.BorderWidth(1),
		style.Cursor(style.CursorPointer), style.Align(style.Center), style.Overflow(style.Clip),
		style.Dynamic(func() style.Attr {
			pal := theme.Of()
			return style.Of(
				style.BorderColor(pal.Divider),
				style.Background(pal.Surface),
				style.Hover(style.Background(pal.Hover.Over(pal.Surface))),
			)
		}),
	).Label(label)
}

func (a *App) linkPreviewBlock(n *doc.Node) {
	a.ensureMounted()
	pageID := ""
	if a.page != nil {
		pageID = a.page.id
	}
	a.linkPreviewBlockFor(n, pageID, nil)
}

type linkPreviewState struct {
	link, title, desc, image, site string
	height                         float32
}

func (a *App) linkPreviewBlockFor(n *doc.Node, pageID string, redraw func()) {
	a.ensureMounted()
	if n == nil {
		return
	}
	id := n.ID
	ui.DynamicOn(func() linkPreviewState {
		a.track()
		cur := a.liveNode(n)
		link := cur.Str("url")
		info := web.LinkInfo{
			Title:       cur.Str("title"),
			Description: cur.Str("description"),
			Image:       cur.Str("image"),
			Site:        cur.Str("site"),
		}
		if info.Title == "" {
			info = a.linkInfoFor(pageID, link, redraw)
		}
		site := info.Site
		if u, err := url.Parse(link); err == nil && site == "" {
			site = strings.TrimPrefix(u.Hostname(), "www.")
		}
		title := info.Title
		if title == "" {
			title = link
		}
		height := float32(64)
		if info.Description != "" || info.Image != "" {
			height = 96
		}
		return linkPreviewState{
			link:   link,
			title:  title,
			desc:   info.Description,
			image:  info.Image,
			site:   site,
			height: height,
		}
	}, func(st linkPreviewState) {
		b := cardButton("link:"+id, st.title).Style(style.Height(st.height))
		b.Children(func() {
			ui.Column().Style(style.Grow(1), style.Height(style.Fill), style.Padding(12, 14), style.Gap(4)).Children(func() {
				ui.Text(st.title).Style(style.FontWeight(600), style.FontSize(14.5), style.TextColor(theme.C.Text), style.SingleLine(true))
				if st.desc != "" {
					ui.Text(st.desc).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted), style.MaxLines(2))
				}
				ui.Spacer()
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Icon(theme.Icon("globe")).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
					ui.Text(st.site).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.SingleLine(true))
				})
			})
			if st.image != "" {
				imgURL := st.image
				ui.Show(func() bool {
					_, failed := a.images.get(imgURL, cardSide)
					return !failed
				}, func() {
					netimage.Image(imgURL, netimage.Options{MaxSide: cardSide, Placeholder: style.Palette.Surface}).
						Key("img:"+imgURL).
						Style(style.Width(150), style.Height(96), style.NoShrink(true))
				})
			}
		})
		b.OnClick(func() {
			openLink(st.link)
		})
	})
}

func humanSize(n int64) string { return webpage.FileSize(n) }

func audioFile(n *doc.Node) bool {
	return n != nil && n.Type == "file" && doc.FilePreviewKind(n.Str("name"), n.Str("mime")) == doc.FileAudio
}

func (a *App) audioBlock(n *doc.Node) {
	a.ensureMounted()
	if n == nil {
		return
	}
	c := ui.Current()
	id := n.ID
	ui.OnCleanup(func() {
		if a.page == nil || !a.page.editor.HasBlock(id) {
			a.closePlayer(id)
		}
	})

	tick := ui.NewSignal(0)
	ui.Show(func() bool {
		a.track()
		tick.Get()
		return a.now.block == id && a.videos[id] != nil && !a.fileNow.paused && a.fileNow.length > 0
	}, func() {
		every(c, lineTick, func() {
			tick.Set(tick.Peek() + 1)
		})
	})

	nameOf := func() string {
		cur := a.liveNode(n)
		name := cur.Str("name")
		if name == "" {
			return locales.CardFile()
		}
		return name
	}

	ui.Column().Key("file-block:"+id).Style(
		style.Width(style.Fill), style.Padding(14, 16), style.Gap(12), style.Radius(10),
		style.BorderWidth(1), style.BorderColor(theme.C.Divider), style.Background(theme.C.Surface),
	).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Box().Style(
				style.Width(30), style.Height(30), style.Radius(999),
				style.Align(style.Center), style.Justify(style.Center),
				style.Background(theme.C.AccentSoft),
			).Children(func() {
				ui.Icon(theme.Icon("audio-lines")).Style(style.FontSize(15), style.TextColor(theme.C.AccentText))
			})
			ui.Column().Style(style.Grow(1)).Children(func() {
				ui.Text(func() string {
					a.track()
					return nameOf()
				}).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(theme.C.Text), style.SingleLine(true))
				ui.Text(func() string {
					a.track()
					cur := a.liveNode(n)
					file, found := a.fileByID(cur.Str("file_id"))
					switch {
					case a.rec != nil && a.rec.TranscribingFiles[id] != "":
						return locales.RecTranscribing()
					case found:
						status := webpage.FileDetail(file.Name, file.SizeBytes)
						if engine := recording.EngineName(cur.Str(doc.TranscribedBy)); engine != "" && strings.TrimSpace(cur.Str("notes")) != "" {
							status = locales.CardTranscribedBy(status, engine)
						}
						return status
					default:
						return locales.CardNotOnDevice()
					}
				}).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
			})
			var more ui.Element
			tools(func() {
				playLabel := func() string {
					a.track()
					tick.Get()
					name := nameOf()
					switch {
					case a.fileFailed[id]:
						return locales.CardOpenFile(name)
					case a.now.block == id && a.videos[id] != nil && !a.fileNow.paused:
						return locales.CommonPause()
					default:
						return locales.CardPlayFile(name)
					}
				}
				play := ui.Button("").Key("play").Label(playLabel).Tooltip(playLabel).Style(style.Padding(6)).
					Disabled(func() bool {
						a.track()
						_, found := a.fileByID(a.liveNode(n).Str("file_id"))
						return !found
					})
				play.Children(func() {
					ui.Icon(func() *ui.SVG {
						a.track()
						tick.Get()
						switch {
						case a.fileFailed[id]:
							return theme.Icon("paperclip")
						case a.now.block == id && a.videos[id] != nil && !a.fileNow.paused:
							return theme.Icon("pause")
						default:
							return theme.Icon("play")
						}
					}).Style(style.FontSize(16))
				})
				play.OnClick(func() {
					cur := a.liveNode(n)
					if a.fileFailed[id] {
						if file, found := a.fileByID(cur.Str("file_id")); found {
							a.openFile(file)
						}
					} else {
						a.toggleFile(cur)
					}
				})
				more = iconButton("more", "ellipsis", locales.CardActions())
			})
			more.PopoverMenuButton(func(m *ui.Menu) { a.fileMenu(m, a.liveNode(n)) }, endMenu)
		})
		ui.Show(func() bool {
			a.track()
			return a.fileFailed[id]
		}, func() {
			ui.Text(locales.CardCannotPlay()).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
		})
		ui.Show(func() bool {
			a.track()
			return a.now.block == id && a.videos[id] != nil
		}, func() {
			a.playerBarFunc(
				func() time.Duration {
					a.track()
					tick.Get()
					sec, _, _ := a.playhead(id)
					return seconds(sec)
				},
				func() time.Duration {
					a.track()
					tick.Get()
					_, length, _ := a.playhead(id)
					return seconds(length)
				},
				func(t time.Duration) { a.seekFile(id, t) },
			)
		})
		a.videoNotes(n, false)
	})
}

func (a *App) fileBlock(n *doc.Node, width float32) {
	a.ensureMounted()
	if n == nil {
		return
	}
	if audioFile(n) {
		a.audioBlock(n)
		return
	}
	id := n.ID
	ui.OnCleanup(func() {
		if a.page == nil || !a.page.editor.HasBlock(id) {
			a.closePlayer(id)
		}
	})
	hovered := ui.NewSignal(false)
	block := ui.Column().Key("file-block:"+n.ID).Style(style.Gap(12), style.Width(style.Fill)).
		OnHover(func(in bool) { hovered.Set(in) })
	block.Children(func() {
		a.fileHead(n, width, hovered)
		a.videoNotesView(n, hovered.Get)
	})
}

type fileHeadCardState struct {
	found  bool
	file   store.File
	name   string
	failed bool
	show   bool
}

func (a *App) fileHead(n *doc.Node, width float32, hovered *ui.Signal[bool]) {
	id := n.ID
	ui.DynamicOn(func() fileHeadCardState {
		a.track()
		cur := a.liveNode(n)
		file, found := a.fileByID(cur.Str("file_id"))
		if !found {
			name := cur.Str("name")
			if name == "" {
				name = locales.CardFile()
			}
			return fileHeadCardState{name: name, show: true}
		}
		kind := doc.FilePreviewKind(file.Name, file.MimeType)
		show := a.videos[id] == nil || kind != doc.FileVideo
		return fileHeadCardState{
			found:  true,
			file:   file,
			failed: a.fileFailed[id],
			show:   show,
		}
	}, func(st fileHeadCardState) {
		if !st.found {
			a.fileCard(cardButton("file:"+id, st.name).Style(style.Opacity(0.7)), "paperclip", st.name, -1)
			return
		}
		if !st.show {
			return
		}
		kind := doc.FilePreviewKind(st.file.Name, st.file.MimeType)
		media := kind == doc.FileAudio || kind == doc.FileVideo
		icon, label := "paperclip", locales.CardOpenFile(st.file.Name)
		if media && !st.failed {
			icon, label = "play", locales.CardPlayFile(st.file.Name)
		}
		ui.Row().Key("file-head").Style(style.Width(style.Fill)).Children(func() {
			b := cardButton("file:"+id, label)
			a.fileCard(b, icon, st.file.Name, st.file.SizeBytes)
			b.OnClick(func() {
				switch {
				case st.failed:
					a.openFile(st.file)
				case media:
					a.playFile(a.liveNode(n), 0)
				default:
					a.previewFile(st.file)
				}
			})
			more := iconButton("more", "ellipsis", locales.CardActions()).Style(
				style.Position(style.Absolute), style.Top(10), style.Right(10),
				style.Opacity(func() float32 {
					if hovered.Get() {
						return 1
					}
					return 0
				}),
			).IgnoreInput(func() bool { return !hovered.Get() })
			more.PopoverMenuButton(func(m *ui.Menu) { a.fileMenu(m, a.liveNode(n)) }, endMenu)
		})
	})

	ui.Show(func() bool {
		a.track()
		_, found := a.fileByID(a.liveNode(n).Str("file_id"))
		return found && a.fileFailed[id]
	}, func() {
		ui.Text(locales.CardCannotPlay()).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
	})

	ui.Show(func() bool {
		a.track()
		_, found := a.fileByID(a.liveNode(n).Str("file_id"))
		return found && a.rec != nil && a.rec.TranscribingFiles[id] != ""
	}, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Spinner().Style(style.Width(12), style.Height(12))
			ui.Text(locales.RecTranscribing()).Style(style.FontSize(12.5), style.TextColor(theme.C.TextMuted))
		})
	})

	ui.DynamicOn(func() *mygo.WebView {
		a.track()
		_, found := a.fileByID(a.liveNode(n).Str("file_id"))
		if !found {
			return nil
		}
		return a.videos[id]
	}, func(wv *mygo.WebView) {
		if wv != nil {
			ui.WebView(wv).Style(style.Height(width*9/16), style.Width(style.Fill), style.Radius(8))
		}
	})
}

func (a *App) fileMenu(m *ui.Menu, n *doc.Node) {
	if n == nil {
		return
	}
	file, found := a.fileByID(n.Str("file_id"))
	m.Item(locales.CardOpenExternally()).Disabled(!found).OnClick(func() {
		a.openFile(file)
	})
	label := locales.VideoAddNotes()
	if strings.TrimSpace(n.Str("notes")) != "" {
		label = locales.VideoEditNotes()
	}
	m.Item(label).Disabled(!a.canChangePage()).OnClick(func() {
		a.dialogs.openVideoNotes(n)
		if a.revSig != nil {
			a.touch()
		}
	})
	if doc.HasSpeakers(n.Str("notes"), doc.SpeakerNamesOf(n)) {
		hidden := n.Bool(doc.SpeakersHidden)
		label := locales.CardHideSpeakers()
		if hidden {
			label = locales.CardShowSpeakers()
		}
		m.Item(label).Disabled(!a.canChangePage()).OnClick(func() {
			a.setSpeakersHidden(n.ID, !hidden)
		})
	}
	if found && strings.TrimSpace(n.Str("notes")) != "" {
		if kind := doc.FilePreviewKind(file.Name, file.MimeType); kind == doc.FileAudio || kind == doc.FileVideo {
			a.transcriptMenu(m, n, file.Name)
		}
	}
	if !found || !doc.Transcribable(file.Name, file.MimeType) {
		return
	}
	notes := strings.TrimSpace(n.Str("notes")) != ""
	label = locales.RecTranscribe()
	if notes {
		label = locales.RecTranscribeAgain()
	}
	busy := a.rec != nil && a.rec.TranscribingFiles[n.ID] != ""
	a.transcribeItem(m, a.openPageID(), label, !a.canChangePage() || busy, func(provider string) {
		if notes {
			a.fileToTranscribe, a.fileTranscribeWith = n.ID, provider
			if a.revSig != nil {
				a.touch()
			}
		} else {
			a.transcribeFile(n.ID, provider)
		}
	})
}

func (a *App) setSpeakersHidden(id string, hidden bool) {
	if !a.canChangePage() {
		return
	}
	a.page.editor.Edit(func(content *doc.Content) {
		if n := content.Find(id); n != nil {
			if hidden {
				n.Set(doc.SpeakersHidden, true)
			} else {
				delete(n.Data, doc.SpeakersHidden)
			}
		}
	})
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) transcriptMenu(m *ui.Menu, n *doc.Node, name string) {
	c := ui.Current()
	notes, names, hidden := n.Str("notes"), doc.SpeakerNamesOf(n), n.Bool(doc.SpeakersHidden)
	m.Item(locales.RecCopyTranscript()).OnClick(func() {
		c.WriteClipboard(doc.NotesText(notes, names, hidden))
		c.Toast(locales.CommonCopied())
	})
	edit := a.canChangePage()
	m.Item(locales.RecInsertTranscript()).Disabled(!edit).OnClick(func() {
		nodes := doc.NotesBlocks(notes, names, hidden)
		a.page.editor.Edit(func(content *doc.Content) { _ = content.Insert(doc.Position{After: n.ID}, nodes...) })
		if a.revSig != nil {
			a.touch()
		}
	})
	m.Item(locales.RecSummarize()).Disabled(!edit || a.hub == nil || !a.hub.Available()).OnClick(func() {
		a.openPageAgent()
		a.hub.Chat(a.page.id, locales.RecSummarizePrompt(name), []string{n.ID})
		if a.revSig != nil {
			a.touch()
		}
	})
	m.Item(locales.CardFollowAlong()).Checked(a.followOn()).OnClick(func() {
		a.setFollow(!a.followOn())
	})
}

func (a *App) speakerMenu(m *ui.Menu, n *doc.Node, l doc.NoteLine) {
	speakers := doc.NoteSpeakers(n.Str("notes"), doc.SpeakerNamesOf(n))
	if len(speakers) == 0 || !a.canChangePage() {
		return
	}
	m.Submenu(locales.CardChangeSpeaker(), func(m *ui.Menu) {
		for _, s := range speakers {
			m.Item(s).Checked(s == l.Speaker).OnClick(func() {
				a.editSpeakers(n.ID, func(notes string, names []string) (string, []string) {
					return doc.SetLineSpeaker(notes, names, l.Line, s)
				})
			})
		}
		m.Separator()
		m.Item(locales.CardNewSpeaker()).OnClick(func() {
			a.dialogs.openSpeaker(n.ID, "", l.Line)
			if a.revSig != nil {
				a.touch()
			}
		})
	})
	if l.Speaker != "" {
		m.Item(locales.CardRenameSpeaker(l.Speaker)).OnClick(func() {
			a.dialogs.openSpeaker(n.ID, l.Speaker, l.Line)
			if a.revSig != nil {
				a.touch()
			}
		})
	}
	m.Separator()
}

func (a *App) editSpeakers(id string, edit func(notes string, names []string) (string, []string)) {
	if !a.canChangePage() {
		return
	}
	a.page.editor.Edit(func(content *doc.Content) {
		if n := content.Find(id); n != nil && n.Type == "file" {
			notes, names := edit(n.Str("notes"), doc.SpeakerNamesOf(n))
			n.Set("notes", notes)
			doc.SetSpeakerNames(n, names)
		}
	})
	if a.revSig != nil {
		a.touch()
	}
}

func (d *dialogs) openSpeaker(block, from string, line int) {
	d.speakerOpen, d.speakerBlock, d.speakerFrom, d.speakerLine, d.speakerName = true, block, from, line, from
	d.touch()
}

func (a *App) speakerDialog() {
	a.ensureMounted()
	d := &a.dialogs
	dialog(&d.speakerOpen, 380, func() {
		dialogHeader(func() string {
			a.track()
			if d.speakerFrom != "" {
				return locales.CardRenameSpeaker(d.speakerFrom)
			}
			return locales.CardNewSpeaker()
		}, "", &d.speakerOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(12)).Children(func() {
			save := func() {
				if doc.CleanSpeakerName(d.speakerName) == "" {
					return
				}
				d.speakerOpen = false
				block, from, line, name := d.speakerBlock, d.speakerFrom, d.speakerLine, d.speakerName
				a.editSpeakers(block, func(notes string, names []string) (string, []string) {
					if from != "" {
						return doc.RenameSpeaker(notes, names, from, name)
					}
					return doc.SetLineSpeaker(notes, names, line, name)
				})
				a.touch()
			}
			in := field("speaker", &d.speakerName, locales.CardSpeakerName())
			in.OnSubmit(func() {
				save()
			})
			in.AutoFocus()
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spacer()
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.speakerOpen = false
					a.touch()
				})
				primary("save", "", locales.CommonSave()).Disabled(func() bool {
					a.track()
					return doc.CleanSpeakerName(d.speakerName) == ""
				}).OnClick(func() {
					save()
				})
			})
		})
	})
}

func (a *App) transcribeFile(id, provider string) {
	if a.page == nil {
		return
	}
	if err := a.pageCore().TranscribeFile(a.page.id, id, a.sttFor(a.page.id, provider), a.online && !a.settings.WorkOffline); err != nil {
		a.toast(err.Error())
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) replaceNotesAlert() {
	a.ensureMounted()
	confirmAlert(
		func() bool { return a.fileToTranscribe != "" },
		locales.RecReplaceNotesTitle(),
		locales.RecReplaceNotesMessage(),
		locales.RecReplaceNotesAction(),
		func() {
			id, provider := a.fileToTranscribe, a.fileTranscribeWith
			a.fileToTranscribe, a.fileTranscribeWith = "", ""
			if id != "" {
				a.transcribeFile(id, provider)
			}
		},
		func() {
			a.fileToTranscribe, a.fileTranscribeWith = "", ""
		},
	)
}

func (a *App) fileCard(b ui.Element, icon, name string, size int64) {
	b.Style(style.Padding(10, 14), style.Gap(12)).Children(func() {
		ui.Row().Style(
			style.Width(36), style.Height(36),
			style.Align(style.Center), style.Justify(style.Center),
			style.Radius(8), style.Background(theme.C.Ground),
		).Children(func() {
			ui.Icon(theme.Icon(icon)).Style(style.FontSize(17), style.TextColor(theme.C.Icon))
		})
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			ui.Text(name).Style(style.FontWeight(600), style.FontSize(14), style.TextColor(theme.C.Text), style.SingleLine(true))
			detail := locales.CardNotOnDevice()
			if size >= 0 {
				detail = webpage.FileDetail(name, size)
			}
			ui.Text(detail).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
		})
	})
}

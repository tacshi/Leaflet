package app

import (
	"context"
	"errors"
	"log"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"

	"leaflet/internal/doc"
	"leaflet/internal/guard"
	"leaflet/internal/mediaserver"
	"leaflet/internal/rendered"
	"leaflet/internal/theme"
	"leaflet/internal/web"
	"leaflet/locales"
)

var videoSession = sync.OnceValue(func() *mygo.Session {
	s := mygo.NewSession("video-player")
	clearVideoData(s)
	return s
})

func clearVideoData(s *mygo.Session) {
	if err := s.ClearData(mygo.SiteDataAll); err != nil {
		log.Printf("video players' data: %v", err)
	}
}

var fileSession = sync.OnceValue(func() *mygo.Session { return mygo.NewSession("file-player") })

type videoInfo struct{ title, thumbnail string }

func videoKey(v doc.Video) string { return v.Provider + ":" + v.ID }

func (a *App) videoInfoOf(v doc.Video) videoInfo {
	if v.Provider == "file" {
		return videoInfo{title: v.FileName()}
	}
	key := videoKey(v)
	return a.videoInfo.get(a, key, func() (videoInfo, error) {
		var info videoInfo
		if v.Provider == "bilibili" {
			_, p := web.VideoPart(v)
			if p.CID == 0 {
				return info, errors.New("bilibili did not list it")
			}
			return videoInfo{title: p.Title, thumbnail: p.Picture}, nil
		}
		data, err := web.Fetch(v.InfoURL())
		if err == nil {
			info.title, info.thumbnail, err = v.ReadInfo(data)
		}
		if err != nil {
			log.Printf("video %s: %v", v.WatchURL(), err)
		}
		return info, err
	}, func(info videoInfo) { a.nameVideos(key, info.title) })
}

func (a *App) nameVideos(key, title string) {
	if title == "" || a.page == nil || a.page.editor.ReadOnly {
		return
	}
	var ids []string
	a.page.editor.Content.Walk(func(n, _ *doc.Node) {
		if v, ok := doc.ParseVideoURL(n.Str("url")); ok && n.Type == "video" && n.Str("title") == "" && videoKey(v) == key {
			ids = append(ids, n.ID)
		}
	})
	for _, id := range ids {
		a.page.editor.SetData(id, "title", title)
	}
}

func (a *App) videoBlock(n *doc.Node, width float32) {
	a.ensureMounted()
	if n == nil {
		return
	}
	v, ok := doc.ParseVideoURL(n.Str("url"))
	if !ok {
		ui.Text(locales.VideoNotALink(n.Str("url"))).Style(style.TextColor(theme.C.TextMuted))
		return
	}
	id := n.ID
	ui.OnCleanup(func() {
		if a.page == nil || !a.page.editor.HasBlock(id) {
			a.closePlayer(id)
		}
	})
	hovered := ui.NewSignal(false)
	block := ui.Column().Key("video-block:"+n.ID).Style(style.Gap(12), style.Width(style.Fill)).
		OnHover(func(in bool) { hovered.Set(in) })
	block.Children(func() {
		a.videoPlayer(n, v, width)
		a.videoNotesView(n, hovered.Get)
	})
}

type videoPlayerState struct {
	wv           *mygo.WebView
	title, thumb string
}

func (a *App) videoPlayer(n *doc.Node, v doc.Video, width float32) {
	height := width * 9 / 16
	id := n.ID
	ui.DynamicOn(func() videoPlayerState {
		a.track()
		if wv := a.videos[id]; wv != nil {
			return videoPlayerState{wv: wv}
		}
		cur := a.liveNode(n)
		info := a.videoInfoOf(v)
		title := cur.Str("title")
		if title == "" {
			title = info.title
		}
		if key := videoKey(v); title == "" && a.videoInfo.settled(key) {
			title = cur.Str("url")
		}
		thumb := v.Thumbnail()
		if thumb == "" {
			thumb = info.thumbnail
		}
		return videoPlayerState{title: title, thumb: thumb}
	}, func(st videoPlayerState) {
		if st.wv != nil {
			ui.WebView(st.wv).Style(style.Height(height), style.Width(style.Fill), style.Radius(8))
			return
		}
		white := style.RGB(255, 255, 255)
		poster := ui.ButtonBase().Key("video:"+id).Style(
			style.Height(height), style.Width(style.Fill), style.Radius(8),
			style.Overflow(style.Clip), style.Background(style.RGB(0, 0, 0)),
			style.Cursor(style.CursorPointer),
		).Group().Label(locales.VideoPlay(st.title))
		poster.Children(func() {
			if st.thumb != "" {
				imgURL := st.thumb
				ui.Show(func() bool {
					_, failed := a.images.get(imgURL, 0)
					return !failed
				}, func() {
					netimage.Image(imgURL, netimage.Options{Placeholder: style.RGB(0, 0, 0)}).
						Key("img:"+imgURL).
						Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Width(width), style.Height(height))
				})
			}
			if st.title != "" {
				ui.Row().Style(
					style.Position(style.Absolute), style.Top(0), style.Left(0), style.Width(width),
					style.Padding(14, 16, 32),
					ui.GradientFill(ui.LinearGradient{From: style.RGBA(0, 0, 0, 0.6), To: style.RGBA(0, 0, 0, 0), Angle: 180}),
				).Children(func() {
					ui.Text(st.title).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(white), style.SingleLine(true), style.Grow(1))
				})
			}
			const play = 64
			ui.Row().Style(
				style.Position(style.Absolute), style.Top((height-play)/2), style.Left((width-play)/2),
				style.Width(play), style.Height(play), style.Radius(play/2),
				style.Background(style.RGBA(0, 0, 0, 0.55)),
				style.GroupHover(style.Background(style.RGBA(0, 0, 0, 0.8))),
				style.Align(style.Center), style.Justify(style.Center),
			).Children(func() {
				ui.Icon(theme.Icon("play")).Style(style.FontSize(26), style.TextColor(white), style.Margin(0, 0, 0, 3))
			})
		})
		poster.OnClick(func() {
			a.playVideo(id, v)
		})
	})
}

func (a *App) playVideo(id string, v doc.Video) {
	if a.win == nil {
		return
	}
	wv, err := a.win.NewWebView(mygo.WebViewOptions{BackgroundColor: "#000000", ScrollToContainer: true,
		Page: mygo.PageOptions{Session: videoSession(), PictureInPicture: true, UserAgentSuffix: videoAgent()}})
	if err != nil {
		a.toast(locales.VideoCannotPlay(err.Error()))
		return
	}
	page := wv.Page()
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		e.PreventDefault()
		if e.UserInitiated {
			openLink(e.URL)
		}
	})
	page.SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
		if r.UserInitiated {
			openLink(r.URL)
		}
		return nil
	})
	page.LoadHTML(rendered.VideoPage(web.KnownVideoPart(v)), rendered.VideoOrigin)
	if a.videos == nil {
		a.videos = map[string]*mygo.WebView{}
	}
	a.videos[id] = wv
	a.sitePlayers = true
	a.playAlone(id, "")
	if a.revSig != nil {
		a.touch()
	}
	page.OnAudibleChanged(func(audible bool) {
		if !audible {
			return
		}
		a.update(func() {
			if a.videos[id] == wv {
				a.playAlone(id, "")
			}
		})
	})
}

var fileVideo = doc.Video{Provider: "file"}

func (a *App) playFile(n *doc.Node, at int) {
	if n == nil {
		return
	}
	file, ok := a.fileByID(n.Str("file_id"))
	if !ok || a.win == nil {
		return
	}
	id := n.ID
	kind := doc.FilePreviewKind(file.Name, file.MimeType)
	if kind != doc.FileAudio && kind != doc.FileVideo {
		return
	}
	delete(a.downloadFails, file.ID)
	a.lost(file.LocalPath)
	path, fetching := a.localFile(file, func(ok bool) {
		if !ok {
			a.toast(locales.HostDownloadFailed(file.Name))
			return
		}
		if a.page != nil && a.page.editor.HasBlock(id) && a.videos[id] == nil {
			if n := a.page.editor.Content.Find(id); n != nil {
				a.playFile(n, at)
			}
		}
	})
	if path == "" {
		a.notHere(file, fetching)
		return
	}
	address, err := a.media.Register(mediaserver.Item{Path: path, Type: doc.FileMediaType(file.Name, file.MimeType),
		Page: rendered.FilePlayerPage(kind == doc.FileVideo, at), Policy: rendered.FilePlayerCSP,
		Cover: leafletCover, CoverType: "image/png"})
	if err != nil {
		a.toast(locales.VideoCannotPlay(err.Error()))
		return
	}
	wv, err := a.win.NewWebView(mygo.WebViewOptions{BackgroundColor: mediaBackground(kind), ScrollToContainer: true,
		Page: mygo.PageOptions{Session: fileSession(), PictureInPicture: true, Untrusted: true, Autoplay: mygo.AutoplayAllow}})
	if err != nil {
		a.media.Revoke(address)
		a.toast(locales.VideoCannotPlay(err.Error()))
		return
	}
	page := wv.Page()
	page.OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
	page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	nameFile(page, file.Name)
	if err := page.LoadURL(address); err != nil {
		wv.Destroy()
		a.media.Revoke(address)
		a.toast(locales.VideoCannotPlay(err.Error()))
		return
	}
	if a.videos == nil {
		a.videos = map[string]*mygo.WebView{}
	}
	a.videos[id] = wv
	if a.fileMedia == nil {
		a.fileMedia = map[string]string{}
	}
	a.fileMedia[id] = address
	delete(a.fileFailed, id)
	a.playAlone(id, "")
	if a.revSig != nil {
		a.touch()
	}
	page.OnAudibleChanged(func(audible bool) {
		if !audible {
			return
		}
		a.update(func() {
			if a.videos[id] == wv {
				a.playAlone(id, "")
			}
		})
	})
	a.watchPlayer(id, wv, kind == doc.FileAudio)
}

func nameFile(page *mygo.Page, name string) {
	page.OnDidFinishLoad(func() {
		go func() { _, _ = page.Eval(rendered.FileMetadata(name)) }()
	})
}

func mediaBackground(kind string) string {
	if kind == doc.FileVideo {
		return "#000000"
	}
	return "#00000000"
}

const playerPoll = 500 * time.Millisecond

func (a *App) watchPlayer(id string, wv *mygo.WebView, audio bool) {
	page := wv.Page()
	stop := make(chan struct{})
	if a.fileWatch == nil {
		a.fileWatch = map[string]chan struct{}{}
	}
	a.fileWatch[id] = stop
	guard.Go(func() {
		var last fileStatus
		for {
			select {
			case <-stop:
				return
			case <-time.After(playerPoll):
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			raw, err := page.EvalContext(ctx, rendered.FilePlayerStatus)
			cancel()
			said, ok := raw.(map[string]any)
			if err != nil || !ok {
				continue
			}
			if failed, _ := said["failed"].(bool); failed {
				a.update(func() {
					if a.videos[id] != wv {
						return
					}
					a.closePlayer(id)
					if a.fileFailed == nil {
						a.fileFailed = map[string]bool{}
					}
					a.fileFailed[id] = true
				})
				return
			}
			if !audio {
				continue
			}
			var st fileStatus
			st.at, _ = said["at"].(float64)
			st.length, _ = said["length"].(float64)
			st.paused, _ = said["paused"].(bool)
			st.rate, _ = said["rate"].(float64)
			if st != last {
				last = st
				a.update(func() {
					if a.now.block == id {
						a.fileNow, a.fileNowAt = st, time.Now()
					}
					if st.rate != a.speed() {
						a.tellSpeed(wv)
					}
				})
			}
		}
	})
}

func (a *App) playAlone(video, rec string) {
	a.setNowPlaying(video, rec)
	for id := range a.videos {
		if id != video {
			a.pauseVideo(id)
		}
	}
	for id, pl := range a.players {
		if id != rec && pl.p != nil && pl.p.Playing() {
			pl.p.Pause()
		}
	}
}

func (a *App) pauseVideo(id string) {
	wv := a.videos[id]
	if wv == nil {
		return
	}
	var v doc.Video
	if a.page != nil {
		if n := a.page.editor.Content.Find(id); n != nil && n.Type == "file" {
			v = fileVideo
		} else if n != nil {
			v, _ = doc.ParseVideoURL(n.Str("url"))
		}
	}
	if script := rendered.VideoPause(v); script != "" {
		page := wv.Page()
		go func() { _, _ = page.Eval(script) }()
		return
	}
	a.closePlayer(id)
}

func (a *App) closePlayer(id string) {
	changed := false
	if wv := a.videos[id]; wv != nil {
		wv.Destroy()
		delete(a.videos, id)
		changed = true
	}
	if address, ok := a.fileMedia[id]; ok {
		a.media.Revoke(address)
		delete(a.fileMedia, id)
		changed = true
	}
	if stop := a.fileWatch[id]; stop != nil {
		close(stop)
		delete(a.fileWatch, id)
	}
	if a.now.block == id {
		a.now = nowPlaying{}
		changed = true
	}
	a.clearSitePlayers()
	if changed && a.revSig != nil {
		a.touch()
	}
}

func (a *App) clearSitePlayers() {
	if !a.sitePlayers {
		return
	}
	for id := range a.videos {
		if a.fileMedia[id] == "" {
			return
		}
	}
	a.sitePlayers = false
	go clearVideoData(videoSession())
}

func (a *App) seekVideo(id string, sec int) {
	if a.page == nil {
		return
	}
	n := a.page.editor.Content.Find(id)
	if n == nil {
		return
	}
	var v doc.Video
	ok := false
	switch n.Type {
	case "video":
		v, ok = doc.ParseVideoURL(n.Str("url"))
	case "file":
		v, ok = fileVideo, true
	}
	if !ok {
		return
	}
	wv := a.videos[id]
	if wv == nil {
		if n.Type == "file" {
			a.playFile(n, sec)
		} else {
			a.playVideo(id, v.At(sec))
		}
		return
	}
	a.playAlone(id, "")
	page := wv.Page()
	if script := rendered.VideoSeek(v, sec); script != "" {
		go func() { _, _ = page.Eval(script) }()
		return
	}
	page.LoadHTML(rendered.VideoPage(web.KnownVideoPart(v.At(sec))), rendered.VideoOrigin)
}

type readNotes struct {
	notes  string
	hidden bool
	names  []string
	lines  []doc.NoteLine
	widest string
}

func (a *App) noteLines(n *doc.Node) readNotes {
	notes, hidden := n.Str("notes"), n.Bool(doc.SpeakersHidden)
	if r, ok := a.notesRead[n.ID]; ok && r.notes == notes && r.hidden == hidden && slices.Equal(r.names, doc.SpeakerNamesOf(n)) {
		return r
	}
	r := readNotes{notes: notes, hidden: hidden, names: doc.SpeakerNamesOf(n)}
	r.lines = doc.SpokenLines(notes, r.names, hidden || audioFile(n))
	for _, l := range r.lines {
		if t := doc.Clock(max(l.At, 0)); l.At >= 0 && len(t) > len(r.widest) {
			r.widest = t
		}
	}
	if a.notesRead == nil || len(a.notesRead) > 64 {
		a.notesRead = map[string]readNotes{}
	}
	a.notesRead[n.ID] = r
	return r
}

func (a *App) videoNotes(n *doc.Node, hovered bool) {
	a.videoNotesView(n, func() bool { return hovered })
}

type videoNotesState struct {
	id       string
	audio    bool
	notes    string
	hidden   bool
	speakers string
	open     bool
	current  int
	textSize float64
	canEdit  bool
}

func (a *App) videoNotesView(n *doc.Node, hovered func() bool) {
	a.ensureMounted()
	if n == nil {
		return
	}
	c := ui.Current()
	id := n.ID
	tick := ui.NewSignal(0)
	ui.Show(func() bool {
		a.track()
		tick.Get()
		if a.now.block != id {
			return false
		}
		if a.now.rec != "" {
			pl := a.players[a.now.rec]
			return pl != nil && pl.p != nil && pl.p.Playing()
		}
		return a.videos[id] != nil && !a.fileNow.paused && a.fileNow.length > 0
	}, func() {
		every(c, lineTick, func() {
			tick.Set(tick.Peek() + 1)
		})
	})

	ui.DynamicOn(func() videoNotesState {
		a.track()
		tick.Get()
		cur := a.liveNode(n)
		if cur == nil {
			return videoNotesState{}
		}
		read := a.noteLines(cur)
		if len(read.lines) == 0 {
			return videoNotesState{}
		}
		current := -1
		if sec, _, heard := a.playhead(cur.ID); heard {
			current = doc.CurrentLine(read.lines, sec)
		}
		return videoNotesState{
			id:       cur.ID,
			audio:    audioFile(cur),
			notes:    read.notes,
			hidden:   read.hidden,
			speakers: strings.Join(read.names, "\x00"),
			open:     a.notesOpen[cur.ID],
			current:  current,
			textSize: a.settings.TextSize,
			canEdit:  a.canChangePage(),
		}
	}, func(st videoNotesState) {
		if st.id == "" {
			return
		}
		cur := a.liveNode(n)
		if cur == nil {
			return
		}
		read := a.noteLines(cur)
		lines := read.lines
		if len(lines) == 0 {
			return
		}
		long := doc.FoldsTranscript(len(lines))
		shown := lines
		if long && !st.open {
			shown = lines[:doc.FoldedLines]
		}
		timeSize := float32(13)
		if st.audio {
			timeSize = 12
		}
		col := timeColumn([]string{read.widest}, timeSize)
		play := func(at int) { a.seekVideo(cur.ID, at) }
		size := float32(st.textSize)
		if st.audio {
			size = 14
		}
		speakers := st.audio && !st.hidden
		text := func(l doc.NoteLine) bool {
			if speakers && l.Speaker != "" {
				ui.Text(l.Speaker).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(theme.C.TextMuted))
			}
			return timedText(l.Parts, size, style.Palette.Text, play)
		}
		panel := ui.Column().Key("notes:" + cur.ID)
		if st.audio {
			panel.Style(style.Gap(8))
		} else {
			panel.Style(style.Gap(4), style.Padding(10, 12), style.Radius(10), style.Background(theme.C.Code))
		}
		panel.Children(func() {
			line := func(i int, l doc.NoteLine) ui.Element {
				var row ui.Element
				if l.At < 0 {
					row = ui.Column().Key(i).Children(func() { text(l) })
				} else {
					row = timedRow(i, doc.Clock(l.At), col, timeSize, func() bool { return text(l) }, func() { play(l.At) })
				}
				row.PopoverMenu(func(m *ui.Menu) { a.noteMenu(m, a.liveNode(n), l) })
				return row
			}
			if st.audio && long && !st.open {
				a.rollingLines(cur.ID, st.current, len(lines), func(i int) ui.Element {
					row := line(i, lines[i])
					if i == st.current {
						lightLine(row)
					}
					return row
				})
			} else {
				for i, l := range shown {
					row := line(i, l)
					if i == st.current {
						a.markLine(row, cur.ID, i)
					}
				}
			}
			if long {
				foldButton(len(lines), st.open, col).OnClick(func() {
					if a.notesOpen == nil {
						a.notesOpen = map[string]bool{}
					}
					a.notesOpen[cur.ID] = !st.open
					a.touch()
				})
			}
			if st.audio || !st.canEdit {
				return
			}
			edit := ui.ButtonBase().Key("edit").Style(
				style.Position(style.Absolute), style.Top(8), style.Right(8),
				style.Height(24), style.Padding(0, 8), style.Radius(6), style.BorderWidth(1),
				style.Opacity(func() float32 {
					if hovered() {
						return 1
					}
					return 0
				}),
				style.Dynamic(func() style.Attr {
					pal := theme.Of()
					return style.Of(
						style.Background(pal.Surface),
						style.BorderColor(pal.Divider),
						style.TextColor(pal.TextMuted),
						style.Hover(style.Background(pal.Hover)),
					)
				}),
			).IgnoreInput(func() bool { return !hovered() }).Label(locales.VideoEditNotes())
			edit.Children(func() {
				ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					ui.Icon(theme.Icon("pencil")).Style(style.FontSize(12))
					ui.Text(locales.VideoEditNotes()).Style(style.FontSize(12))
				})
			})
			edit.OnClick(func() {
				a.dialogs.openVideoNotes(a.liveNode(n))
				a.touch()
			})
		})
	})
}

func (a *App) canChangePage() bool {
	return a.page != nil && !a.page.editor.ReadOnly && a.canEdit(a.page.id)
}

func (a *App) noteMenu(m *ui.Menu, n *doc.Node, l doc.NoteLine) {
	if n == nil {
		return
	}
	c := ui.Current()
	at := l.At
	for _, p := range l.Parts {
		if at < 0 && p.At >= 0 {
			at = p.At
		}
	}
	if at >= 0 && a.page != nil {
		m.Item(locales.VideoCopyMoment(doc.Clock(at))).OnClick(func() {
			c.WriteClipboard(doc.MomentLink(a.page.id, n.ID, at))
			c.Toast(locales.EditorCopiedBlockLink())
		})
		m.Separator()
	}
	if n.Type == "file" {
		a.speakerMenu(m, n, l)
		a.fileMenu(m, n)
		return
	}
	a.videoMenu(m, n)
}

func (a *App) videoMenu(m *ui.Menu, n *doc.Node) {
	if n == nil {
		return
	}
	edit := a.canChangePage()
	label := locales.VideoAddNotes()
	if strings.TrimSpace(n.Str("notes")) != "" {
		label = locales.VideoEditNotes()
	}
	m.Item(label).Disabled(!edit).OnClick(func() {
		a.dialogs.openVideoNotes(n)
		if a.revSig != nil {
			a.touch()
		}
	})
	v, ok := doc.ParseVideoURL(n.Str("url"))
	if ok && web.HasCaptions(v) {
		m.Item(locales.VideoSummarize()).Disabled(!edit || a.hub == nil || !a.hub.Available()).OnClick(func() {
			title := n.Str("title")
			if title == "" {
				title = a.videoInfoOf(v).title
			}
			if title == "" {
				title = n.Str("url")
			}
			a.openPageAgent()
			a.hub.Chat(a.page.id, locales.VideoSummarizePrompt(title), []string{n.ID})
			if a.revSig != nil {
				a.touch()
			}
		})
	}
}

func (d *dialogs) openVideoNotes(n *doc.Node) {
	if n == nil {
		return
	}
	d.notesOpen, d.notesBlock, d.notesText, d.notesFile = true, n.ID, n.Str("notes"), n.Type == "file"
	d.touch()
}

func (a *App) videoNotesDialog() {
	a.ensureMounted()
	d := &a.dialogs
	dialog(&d.notesOpen, 560, func() {
		dialogHeader(
			func() string {
				a.track()
				if d.notesFile {
					return locales.CardNotesTitle()
				}
				return locales.VideoNotesTitle()
			},
			func() string {
				a.track()
				if d.notesFile {
					return locales.CardNotesHint()
				}
				return locales.VideoNotesHint()
			},
			&d.notesOpen,
		)
		notesSig := bindPtr(a, &d.notesText)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(12)).Children(func() {
			ui.TextArea(notesSig).
				Placeholder(locales.VideoNotesPlaceholder()).Key("notes").
				Style(
					style.Height(260), style.FontSize(14),
					style.Font(func() string {
						theme.FontsChosen()
						return theme.PageFamily(notesSig.Get())
					}),
				).
				AutoFocus()
			ui.Show(func() bool {
				return utf8.RuneCountInString(doc.NormalizeNotes(notesSig.Get())) > doc.MaxNotes
			}, func() {
				ui.Text(locales.VideoNotesTooLong(doc.MaxNotes)).Style(style.FontSize(12.5), style.TextColor(theme.C.DangerText))
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spacer()
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.notesOpen = false
					a.touch()
				})
				primary("save", "", locales.CommonSave()).Disabled(func() bool {
					return utf8.RuneCountInString(doc.NormalizeNotes(notesSig.Get())) > doc.MaxNotes
				}).OnClick(func() {
					notes := doc.NormalizeNotes(d.notesText)
					if utf8.RuneCountInString(notes) > doc.MaxNotes {
						return
					}
					if a.page != nil && a.canSaveIn(a.page.editor) {
						d.notesOpen = false
						a.setVideoNotes(d.notesBlock, notes)
						a.touch()
					}
				})
			})
		})
	})
}

func (a *App) setVideoNotes(id, notes string) {
	if !a.canChangePage() {
		return
	}
	n := a.page.editor.Content.Find(id)
	if n == nil || n.Type != "video" && n.Type != "file" || n.Str("notes") == notes {
		return
	}
	a.page.editor.Edit(func(content *doc.Content) {
		if n := content.Find(id); n != nil {
			if notes == "" {
				delete(n.Data, "notes")
			} else {
				n.Set("notes", notes)
			}
		}
	})
	if a.revSig != nil {
		a.touch()
	}
}

func videoAgent() string {
	if runtime.GOOS == "darwin" {
		return rendered.SafariAgent
	}
	return ""
}

func (a *App) dropVideos() {
	for id := range a.videos {
		if a.page == nil || !a.page.editor.HasBlock(id) {
			a.closePlayer(id)
		}
	}
}

func openLink(u string) {
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		go func() { _ = mygo.Shell.OpenExternal(u) }()
	}
}

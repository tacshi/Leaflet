package app

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	codeeditor "github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"leaflet/internal/doc"
	"leaflet/internal/filepreview"
	"leaflet/internal/mediaserver"
	"leaflet/internal/rendered"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

type filePreview struct {
	file    store.File
	kind    string
	path    string
	loading bool
	failed  bool
	notice  string

	code *codeeditor.State
	md   string
	mdo  markdown.Options
	rows [][]string

	wv      *mygo.WebView
	address string
}

func (a *App) previewFile(f store.File) {
	kind := doc.FilePreviewKind(f.Name, f.MimeType)
	if kind == "" {
		a.openFile(f)
		return
	}
	a.closePreview()
	a.playAlone("", "")
	p := &filePreview{file: f, kind: kind, loading: true}
	a.preview = p
	delete(a.downloadFails, f.ID)
	a.lost(f.LocalPath)
	path, fetching := a.localFile(f, func(ok bool) {
		if a.preview != p {
			return
		}
		if f, found := a.fileByID(f.ID); ok && found && f.LocalPath != "" {
			a.loadPreview(p, f.LocalPath)
		} else {
			p.loading, p.failed = false, true
		}
		if a.revSig != nil {
			a.touch()
		}
	})
	if path != "" {
		a.loadPreview(p, path)
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	a.notHere(f, fetching)
	if _, downloading := a.downloads[f.ID]; !downloading {
		p.loading, p.failed = false, true
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) loadPreview(p *filePreview, path string) {
	p.path = path
	switch p.kind {
	case doc.FileImage:
		p.loading = false
	case doc.FilePDF, doc.FileAudio, doc.FileVideo:
		a.previewPage(p)
	default:
		var text filepreview.Text
		var err error
		limit := int64(filepreview.MaxText)
		if p.kind == doc.FileMarkdown {
			limit = filepreview.MaxMarkdown
		}
		var rows [][]string
		var rowsCut bool
		a.offMain(func() {
			text, err = filepreview.Read(path, limit, i18n.Locale())
			if err == nil && p.kind == doc.FileTable {
				rows, rowsCut = filepreview.ParseCSV(text.Text, separator(p.file.Name))
			}
		}, func() {
			if a.preview == p {
				a.showPreview(p, text, rows, rowsCut, limit, err)
				if a.revSig != nil {
					a.touch()
				}
			}
		})
	}
}

func separator(name string) rune {
	if strings.EqualFold(filepath.Ext(name), ".tsv") {
		return '\t'
	}
	return ','
}

func (a *App) showPreview(p *filePreview, text filepreview.Text, rows [][]string, rowsCut bool, limit int64, err error) {
	p.loading = false
	if err != nil {
		p.failed = true
		if !errors.Is(err, filepreview.ErrBinary) {
			p.notice = err.Error()
		}
		return
	}
	var words []string
	if text.Cut {
		words = append(words, locales.PreviewTruncated(humanSize(limit)))
	}
	if rowsCut {
		words = append(words, locales.PreviewRowsCut(len(rows)))
	}
	if text.Encoding != "" {
		words = append(words, locales.PreviewEncoding(text.Encoding))
	}
	p.notice = strings.Join(words, " ")
	switch p.kind {
	case doc.FileMarkdown:
		p.md = text.Text
		p.mdo.OnLink = func(url string) bool {
			if ui.SafeToOpen(url) {
				openLink(url)
				return true
			}
			return false
		}
	case doc.FileTable:
		p.rows = rows
	default:
		buffer := codeeditor.NewBuffer(text.Text)
		buffer.SetLanguage(codeeditor.LanguageFor(p.file.Name))
		p.code = &codeeditor.State{Buffer: buffer, ReadOnly: true, SoftWrap: true}
	}
}

func (a *App) previewPage(p *filePreview) {
	p.loading = false
	if a.win == nil {
		p.failed = true
		return
	}
	item := mediaserver.Item{Path: p.path, Type: doc.FileMediaType(p.file.Name, p.file.MimeType)}
	if p.kind != doc.FilePDF {
		item.Page, item.Policy = rendered.FilePlayerPage(p.kind == doc.FileVideo, 0), rendered.FilePlayerCSP
		item.Cover, item.CoverType = leafletCover, "image/png"
	}
	address, err := a.media.Register(item)
	if err != nil {
		p.failed, p.notice = true, err.Error()
		return
	}
	wv, err := a.win.NewWebView(mygo.WebViewOptions{BackgroundColor: mediaBackground(p.kind),
		Page: mygo.PageOptions{Session: fileSession(), Untrusted: true, Autoplay: mygo.AutoplayAllow}})
	if err != nil {
		a.media.Revoke(address)
		p.failed, p.notice = true, err.Error()
		return
	}
	page := wv.Page()
	page.OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
	page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	if p.kind != doc.FilePDF {
		nameFile(page, p.file.Name)
	}
	if err := page.LoadURL(address); err != nil {
		wv.Destroy()
		a.media.Revoke(address)
		p.failed, p.notice = true, err.Error()
		return
	}
	p.wv, p.address = wv, address
}

func (a *App) closePreview() {
	p := a.preview
	if p == nil {
		return
	}
	a.preview = nil
	if p.wv != nil {
		p.wv.Destroy()
		a.media.Revoke(p.address)
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) previewView() {
	a.mountUI()
	c := ui.Current()
	ui.DynamicOn(func() *filePreview {
		a.track()
		return a.preview
	}, func(p *filePreview) {
		if p == nil {
			return
		}
		ui.Column().Key("preview").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.C.Surface)).Children(func() {
			ui.Row().Key("preview-bar").Style(
				s.Gap(8), s.Align(s.Center), s.BorderColor(theme.C.Divider), s.BorderWidth(0, 0, 1, 0),
				s.Dynamic(func() s.Attr {
					bar := c.TitleBar().Get()
					return s.Of(s.Height(max(bar.Height, headerHeight)), s.Padding(0, bar.Right+12, 0, bar.Left+12))
				}),
			).DragWindow().Children(func() {
				ui.Text(p.file.Name).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(theme.C.Text), s.SingleLine(true), s.Grow(1))
				tools(func() {
					iconButton("open", "external-link", locales.CardOpenExternally()).OnClick(func() {
						a.openFile(p.file)
					})
					iconButton("close", "x", locales.CommonClose()).OnClick(func() {
						a.closePreview()
					})
				})
			})
			ui.Show(func() bool {
				a.track()
				return p.notice != ""
			}, func() {
				ui.Text(func() string {
					a.track()
					return p.notice
				}).Style(s.FontSize(12.5), s.TextColor(theme.C.TextMuted), s.Padding(8, 16))
			})
			ui.Column().Key("preview-body").Style(s.Grow(1), s.Width(s.Fill)).Children(func() { a.previewBody(p) })
		})
	})
	ui.Shortcut(0, ui.KeyEscape, a.closePreview)
}

type previewBodyKey struct {
	failed  bool
	loading bool
	wv      *mygo.WebView
	kind    string
	path    string
	code    *codeeditor.State
	rowsLen int
	mdLen   int
}

func (a *App) previewBody(p *filePreview) {
	message := func(text string) {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
			ui.Icon(theme.Icon("file")).Style(s.FontSize(30), s.TextColor(theme.C.ChartMuted))
			ui.Text(text).Style(s.TextColor(theme.C.TextMuted))
		})
	}
	ui.DynamicOn(func() previewBodyKey {
		a.track()
		return previewBodyKey{
			failed:  p.failed,
			loading: p.loading,
			wv:      p.wv,
			kind:    p.kind,
			path:    p.path,
			code:    p.code,
			rowsLen: len(p.rows),
			mdLen:   len(p.md),
		}
	}, func(k previewBodyKey) {
		switch {
		case k.failed:
			message(locales.PreviewCannotShow())
		case k.loading:
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner().Style(s.Width(18), s.Height(18)) })
		case k.wv != nil:
			height := float32(0)
			if k.kind == doc.FileAudio {
				height = audioBarHeight
			}
			a.previewWeb(p, height)
		case k.kind == doc.FileImage:
			a.previewImage(p, message)
		case k.kind == doc.FileMarkdown:
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(20, pagePadX)).Children(func() {
				markdownView(p.md, &p.mdo).Style(s.Font(func() string { return theme.PageFamily(p.md) }), s.FontSize(15))
			})
		case k.kind == doc.FileTable:
			a.previewTable(p)
		case k.code != nil:
			codeeditor.View(k.code).Style(s.Width(s.Fill), s.Height(s.Fill))
		}
	})
}

func (a *App) previewWeb(p *filePreview, height float32) {
	if height == 0 {
		ui.WebView(p.wv).Key("preview-web").Style(s.Width(s.Fill), s.Height(s.Fill))
		return
	}
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(0, pagePadX)).Children(func() {
		ui.WebView(p.wv).Key("preview-web").Style(s.Height(height), s.Width(s.Fill), s.Radius(8))
	})
}

type previewImageState struct {
	bmp    ui.ImageSource
	failed bool
}

func (a *App) previewImage(p *filePreview, message func(string)) {
	ui.DynamicOn(func() previewImageState {
		bmp, failed := a.images.get(fileURL(p.path), previewSide)
		return previewImageState{bmp: bmp, failed: failed}
	}, func(st previewImageState) {
		switch {
		case st.bmp != nil:
			ui.Image(func() ui.ImageSource { return st.bmp }).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).Label(p.file.Name)
		case st.failed:
			message(locales.PreviewCannotShow())
		default:
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner().Style(s.Width(18), s.Height(18)) })
		}
	})
}

type previewTableRow struct {
	index int
	cells []string
}

func (a *App) previewTable(p *filePreview) {
	if len(p.rows) == 0 {
		return
	}
	head, rawRows := p.rows[0], p.rows[1:]
	columns := make([]ui.TableColumn, 0, len(head))
	for i, title := range head {
		columns = append(columns, ui.TableColumn{Title: title, ID: strconv.Itoa(i), Width: 180, MinWidth: 60})
	}
	rows := make([]previewTableRow, len(rawRows))
	for i, r := range rawRows {
		rows[i] = previewTableRow{index: i, cells: r}
	}
	ui.Table(rows, func(r previewTableRow) int { return r.index }, columns, func(r previewTableRow, col int) {
		if col < len(r.cells) {
			ui.Text(r.cells[col]).Style(s.FontSize(13), s.TextColor(theme.C.Text), s.SingleLine(true))
		}
	}).Key("preview-table").Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 16))
}

const audioBarHeight = 54

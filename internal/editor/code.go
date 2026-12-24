package editor

import (
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	codeeditor "github.com/egoist/mygo/ui/editor"

	"leaflet/internal/doc"
	"leaflet/internal/rules"
	"leaflet/internal/theme"
	"leaflet/locales"
)

const (
	codeMargin = 6
	codeBar    = 32
	codePad    = 14
)

func codeSpans(code, language string, font textFont, pal *theme.Palette) []ui.Span {
	plain := []ui.Span{{Text: code, Style: style.Of(style.Font(font.family), style.FontSize(font.size))}}
	lang := codeeditor.LanguageNamed(language)
	if lang == nil || lang.Tokenizer == nil || code == "" {
		return plain
	}
	ct := CodeTheme(pal)
	var out []ui.Span
	add := func(text string, k codeeditor.TokenKind, colored bool) {
		if text == "" {
			return
		}
		attrs := []style.Attr{style.Font(font.family), style.FontSize(font.size)}
		if colored {
			st := ct.Tokens[k]
			if col := ct.TokenColor(k); col.IsSet() {
				attrs = append(attrs, style.TextColor(col))
			}
			if st.Italic {
				attrs = append(attrs, style.Italic(true))
			}
			if st.Bold {
				attrs = append(attrs, style.FontWeight(style.Bold))
			}
		}
		out = append(out, ui.Span{Text: text, Style: style.Of(attrs...)})
	}
	var state uint64
	var tokens []codeeditor.Token
	lines := strings.Split(code, "\n")
	for i, line := range lines {
		tokens, state = lang.Tokenizer.Tokenize(line, state, tokens[:0])
		at := 0
		for _, t := range tokens {
			end := min(max(t.End, at), len(line))
			add(line[at:end], t.Kind, true)
			at = end
		}
		add(line[at:], 0, false)
		if i < len(lines)-1 {
			add("\n", 0, false)
		}
	}
	return out
}

var (
	codeThemesMu sync.RWMutex
	codeThemes   = map[*theme.Palette]*codeeditor.Theme{}
)

func CodeTheme(pal *theme.Palette) *codeeditor.Theme {
	codeThemesMu.RLock()
	ct, ok := codeThemes[pal]
	codeThemesMu.RUnlock()
	if ok {
		return ct
	}
	ct = codeeditor.DefaultTheme(&ui.Theme{Dark: pal.Dark, Background: pal.Code, Text: pal.Text,
		TextMuted: pal.TextMuted, Selection: pal.Selection, Accent: pal.Accent, Border: pal.Border})
	codeThemesMu.Lock()
	if existing, ok := codeThemes[pal]; ok {
		codeThemesMu.Unlock()
		return existing
	}
	codeThemes[pal] = ct
	codeThemesMu.Unlock()
	return ct
}

func (e *Editor) codeBarView(id string, hovered *ui.Signal[bool]) {
	left := func() style.Length {
		e.trackBlock(id)
		return style.Px(float32(e.viewDepth(id))*indentStep + codePad - 6)
	}
	ui.Toolbar(func() {
		ui.DynamicOn(func() struct {
			ro   bool
			lang string
		} {
			e.trackBlock(id)
			n := e.viewNode(id)
			if n == nil {
				return struct {
					ro   bool
					lang string
				}{e.ReadOnly, ""}
			}
			return struct {
				ro   bool
				lang string
			}{e.ReadOnly, n.Str("language")}
		}, func(st struct {
			ro   bool
			lang string
		}) {
			name := codeLanguageName(st.lang)
			if st.ro {
				ui.Text(name).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.Padding(0, 6))
				return
			}
			ui.MenuButton(name, func(m *ui.Menu) {
				cur := ""
				if n := e.node(id); n != nil {
					cur = n.Str("language")
				}
				for _, l := range doc.CodeLanguages {
					langID := l.ID
					m.Item(codeLanguageName(langID)).Radio(langID == cur).OnClick(func() {
						e.SetCodeLanguage(id, langID)
					})
				}
			}).Key("language").Label(locales.EditorCodeLanguage(name)).Style(
				style.FontSize(12), style.Padding(4, 6),
				style.TextColor(style.Palette.TextMuted),
				style.Hover(style.TextColor(style.Palette.Text)),
			)
		})
		ui.Spacer()
		copied := func() bool { return e.copiedSig.Get() == id }
		visible := func() float32 {
			e.trackBlock(id)
			isFocus := e.focus.ID == id && e.focusSig.Get()
			if hovered.Get() || isFocus || copied() {
				return 1
			}
			return 0
		}
		label := func() string {
			if copied() {
				return locales.CommonCopied()
			}
			return locales.EditorCopyCode()
		}
		b := ui.ButtonBase().Key("copy").Style(
			style.Width(26), style.Height(24),
			style.Align(style.Center), style.Justify(style.Center),
			style.Radius(6),
			style.TextColor(style.Palette.TextMuted),
			style.Opacity(visible),
			style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)),
		).Label(label).Tooltip(label)
		b.Children(func() {
			ui.Show(copied, func() {
				ui.Icon(theme.Icon("check")).Style(style.FontSize(13))
			}, func() {
				ui.Icon(theme.Icon("copy")).Style(style.FontSize(13))
			})
		})
		b.OnClick(func() {
			if n := e.node(id); n != nil {
				e.writeClipboard(n.Delta().Plain())
				e.markCopied(id)
			}
		})
	}).Key("code-bar").
		Label(locales.HostSlashCode()).Style(
		style.Position(style.Absolute), style.Top(codeMargin),
		style.Left(left), style.Right(codePad-6),
		style.Height(codeBar), style.Padding(0), style.Gap(2),
	)
}

func (e *Editor) inCodeBar(n *doc.Node, wy float32) bool {
	box, ok := e.box(n.ID)
	return ok && n.Type == "code" && wy >= box.Y && wy < box.Y+codeMargin+codeBar
}

func (e *Editor) SetCodeLanguage(id, language string) {
	n := e.node(id)
	if n == nil || n.Type != "code" || e.ReadOnly {
		return
	}
	e.pushUndo(false)
	n.Set("language", language)
	e.invalidate(id)
	e.changed()
}

func (e *Editor) inCode() bool {
	a, b := e.ordered()
	n := e.node(a.ID)
	return a.ID == b.ID && n != nil && n.Type == "code"
}

func (e *Editor) codeEnter(n *doc.Node) {
	runes := []rune(n.Delta().Plain())
	off := e.focus.Off
	leave, keep, ins := rules.CodeEnter(string(runes), off)
	if leave {
		n.SetDelta(doc.Delta{{Text: string(runes[:keep])}}.Compact())
		e.invalidate(n.ID)
		var p *doc.Node
		if loc := e.Content.Locate(n.ID); loc != nil && loc.Index+1 < len(loc.Siblings) {
			if next := loc.Siblings[loc.Index+1]; next.Type == "paragraph" && textLen(next) == 0 {
				p = next
			}
		}
		if p == nil {
			p = newText("paragraph", nil)
			_ = e.Content.Insert(doc.Position{After: n.ID}, p)
		}
		e.Select(Pos{p.ID, 0}, Pos{p.ID, 0})
		e.changed()
		return
	}
	n.SetDelta(n.Delta().Insert(off, ins, doc.Attrs{}))
	e.invalidate(n.ID)
	at := off + utf8.RuneCountInString(ins)
	e.Select(Pos{n.ID, at}, Pos{n.ID, at})
	e.changed()
}

func (e *Editor) fenceEnter(n *doc.Node) bool {
	text := n.Delta().Plain()
	language, ok := doc.CodeFence(text)
	if n.Type != "paragraph" || e.focus.Off != utf8.RuneCountInString(text) || !ok && strings.TrimSpace(text) != "$$" {
		return false
	}
	if !ok || language == "mermaid" {
		b := doc.MathNode("")
		if ok {
			b = doc.DiagramNode("")
		}
		_ = e.Content.Insert(doc.Position{Before: n.ID}, b)
		n.SetDelta(nil)
		e.invalidate(n.ID)
		e.Select(Pos{n.ID, 0}, Pos{n.ID, 0})
		e.changed()
		e.Host.EditBlock(b.ID)
		return true
	}
	n.Type = "code"
	n.SetDelta(nil)
	n.Set("language", language)
	e.invalidate(n.ID)
	e.roomAfterCode(n)
	e.Select(Pos{n.ID, 0}, Pos{n.ID, 0})
	e.changed()
	return true
}

func (e *Editor) roomAfterCode(n *doc.Node) {
	if us := e.units(); len(us) > 0 && us[len(us)-1].ID == n.ID {
		_ = e.Content.Insert(doc.Position{After: n.ID}, newText("paragraph", nil))
	}
}

func (e *Editor) indentCode(n *doc.Node, out bool) {
	code, anchor, focus, ok := rules.IndentCode(n.Delta().Plain(), e.anchor.Off, e.focus.Off, out)
	if !ok {
		return
	}
	e.pushUndo(false)
	e.coalescing = false
	n.SetDelta(doc.Delta{{Text: code}}.Compact())
	e.invalidate(n.ID)
	e.Select(Pos{n.ID, anchor}, Pos{n.ID, focus})
	e.changed()
}

func codeLanguageName(id string) string {
	if id == "" {
		return locales.EditorCodePlainText()
	}
	return doc.CodeLanguageName(id)
}

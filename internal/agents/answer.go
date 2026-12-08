package agents

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"

	"leaflet/internal/doc"
)

// unloadedCards is md with the picture, unapproved sources, and unapproved
// links of each card it shows taken out where the run's URL guard is on: the
// app draws a ```card fence of an answer as its card, loading the picture by
// itself and making its sources and inline links clickable. The cards are
// found as each of the app's views finds them: the Markdown view of the Mac
// and PC app, and the blocks the phone's answer is made of.
func (x *Executor) unloadedCards(md string) string {
	if !x.Guarded() || !strings.Contains(md, "```") && !strings.Contains(md, "~~~") {
		return md
	}
	x.begin()
	if !x.hasRefusedCard(md) {
		return md
	}
	md = editCardFences(md, func(body string) string {
		n, ok := doc.CardNodeFromJSON(body)
		if !ok || !x.cardHasRefused(n) {
			return body
		}
		cleaned := x.cleanCard(doc.CardOf(n))
		raw, err := json.Marshal(cleaned.Data())
		if err != nil {
			return body
		}
		return string(raw)
	})
	for range 3 {
		refused := x.refusedPictures(md)
		if len(refused) == 0 {
			break
		}
		md = blankStrings(md, refused)
	}
	if !x.hasRefusedCard(md) {
		return md
	}
	// A card that still holds an unapproved picture, source, or link (for
	// example inside a quoted, list-nested, or entity-encoded fence) is
	// unfenced so it renders as plain text and defangedLinks strips its URLs.
	return unfenced.Replace(md)
}

var unfenced = strings.NewReplacer("```", "``\u200b`", "~~~", "~~\u200b~")

func (x *Executor) forEachCard(md string, fn func(*doc.Node)) {
	d := parser.New(parser.Default)
	d.Set(md)
	for i := range d.Len() {
		if b := d.Block(i); b.Kind == parser.CodeBlock && b.Fenced && b.Language() == "card" {
			if n, ok := doc.CardNodeFromJSON(d.Lines(i)); ok {
				fn(n)
			}
		}
	}
	var cards func([]*doc.Node)
	cards = func(nodes []*doc.Node) {
		for _, n := range nodes {
			if n.Type == "card" {
				fn(n)
			}
			cards(n.Children)
		}
	}
	cards(doc.MarkdownBlocks(md))
}

// refusedPictures is the pictures of the cards md shows that the run may not
// load.
func (x *Executor) refusedPictures(md string) map[string]bool {
	refused := map[string]bool{}
	x.forEachCard(md, func(n *doc.Node) {
		if pic := n.Str("image"); pic != "" && !x.mayLoad(pic) {
			refused[pic] = true
		}
	})
	return refused
}

func (x *Executor) hasRefusedCard(md string) bool {
	found := false
	x.forEachCard(md, func(n *doc.Node) {
		if !found && x.cardHasRefused(n) {
			found = true
		}
	})
	return found
}

func (x *Executor) cardHasRefused(n *doc.Node) bool {
	c := doc.CardOf(n)
	if c.Image != "" && !x.mayLoad(c.Image) {
		return true
	}
	for _, s := range c.Sources {
		if !x.given(s.URL) {
			return true
		}
	}
	if x.markdownHasRefused(c.Note) {
		return true
	}
	for _, f := range c.Facts {
		if x.markdownHasRefused(f.Value) {
			return true
		}
	}
	return false
}

func (x *Executor) markdownHasRefused(s string) bool {
	if s == "" {
		return false
	}
	if x.defangChunk(s) != s {
		return true
	}
	urls := map[string]bool{}
	seeMarkdown(urls, s)
	for u := range urls {
		if !x.given(u) {
			return true
		}
	}
	return false
}

func (x *Executor) cleanCardText(s string) string {
	if s == "" {
		return ""
	}
	s = x.defangChunk(s)
	if !x.markdownHasRefused(s) {
		return s
	}
	d := doc.FromMarkdown(s)
	for i := range d {
		if d[i].Attrs.Href != "" && doc.WebURL(d[i].Attrs.Href) && !x.given(d[i].Attrs.Href) {
			d[i].Attrs.Href = ""
		}
		if d[i].Text != "" {
			d[i].Text = x.defangBareURLs(d[i].Text)
		}
	}
	return d.ReadableMarkdown()
}

func (x *Executor) cleanCard(c doc.Card) doc.Card {
	if c.Image != "" && !x.mayLoad(c.Image) {
		c.Image = ""
	}
	if len(c.Sources) > 0 {
		var kept []doc.CardSource
		for _, s := range c.Sources {
			if x.given(s.URL) {
				kept = append(kept, s)
			}
		}
		c.Sources = kept
	}
	c.Note = x.cleanCardText(c.Note)
	for i, f := range c.Facts {
		c.Facts[i].Value = x.cleanCardText(f.Value)
	}
	return c
}

func editCardFences(md string, edit func(body string) string) string {
	lines := strings.SplitAfter(md, "\n")
	var b strings.Builder
	changed := false
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " \t")
		fc, fl, ok := openingFence(trimmed)
		if !ok {
			b.WriteString(lines[i])
			continue
		}
		info := strings.TrimSpace(strings.TrimRight(trimmed[fl:], "\r\n"))
		end := i + 1
		for end < len(lines) && !isClosingFence(strings.TrimLeft(lines[end], " \t"), fc, fl) {
			end++
		}
		if info != "card" {
			for _, l := range lines[i:min(end+1, len(lines))] {
				b.WriteString(l)
			}
			i = end
			continue
		}
		body := strings.TrimSuffix(strings.Join(lines[i+1:end], ""), "\n")
		edited := edit(body)
		if edited != body {
			changed = true
		}
		b.WriteString(lines[i])
		if edited != "" {
			b.WriteString(edited)
			if end < len(lines) || strings.HasSuffix(md, "\n") {
				b.WriteByte('\n')
			}
		}
		if end < len(lines) {
			b.WriteString(lines[end])
		}
		i = end
	}
	if !changed {
		return md
	}
	return b.String()
}

// blankStrings is md with each JSON string in it that spells one of values,
// space around it or not, made empty. A string of a fence's JSON is on one
// line, a newline in it being escaped, so each quote of a line may start one.
func blankStrings(md string, values map[string]bool) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(md); i++ {
		if md[i] != '"' {
			continue
		}
		end := i + 1
		for end < len(md) && md[end] != '"' && md[end] != '\n' {
			if md[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(md) || md[end] != '"' {
			continue
		}
		var s string
		if json.Unmarshal([]byte(md[i:end+1]), &s) != nil || !values[strings.TrimSpace(s)] {
			continue
		}
		b.WriteString(md[last:i])
		b.WriteString(`""`)
		last, i = end+1, end
	}
	if last == 0 {
		return md
	}
	return b.String() + md[last:]
}

// defangedLinks removes clickable web links and images in md whose URLs this
// guarded run may not write or load, preventing chat/comment exfiltration.
func (x *Executor) defangedLinks(md string) string {
	if !x.Guarded() {
		return md
	}
	x.begin()
	var out, chunk strings.Builder
	flush := func() {
		if chunk.Len() > 0 {
			out.WriteString(x.defangChunk(chunk.String()))
			chunk.Reset()
		}
	}
	var fenceChar byte
	var fenceLen int
	for line := range strings.Lines(md) {
		trimmed := strings.TrimLeft(line, " \t")
		if fenceLen > 0 {
			if isClosingFence(trimmed, fenceChar, fenceLen) {
				fenceLen = 0
			}
			out.WriteString(line)
			continue
		}
		if fc, fl, ok := openingFence(trimmed); ok {
			flush()
			fenceChar, fenceLen = fc, fl
			out.WriteString(line)
			continue
		}
		chunk.WriteString(line)
	}
	flush()
	return out.String()
}

func (x *Executor) defangChunk(s string) string {
	return x.defangInline(x.defangRefDefs(s))
}

func (x *Executor) defangRefDefs(s string) string {
	var b strings.Builder
	changed := false
	last := 0
	for pos := 0; pos < len(s); {
		lineEnd := strings.IndexByte(s[pos:], '\n')
		if lineEnd < 0 {
			lineEnd = len(s)
		} else {
			lineEnd += pos + 1
		}
		p := pos
		for p < lineEnd && (s[p] == ' ' || s[p] == '\t' || s[p] == '>') {
			p++
		}
		if p < lineEnd && s[p] == '[' {
			if labelEnd, ok := scanBracket(s, p); ok && labelEnd+1 < len(s) && s[labelEnd+1] == ':' {
				dest, defEnd, ok := scanRefDefDest(s, labelEnd+2)
				if ok {
					u := canonURL(unescapeMarkdownDest(dest))
					if (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && !x.given(u) {
						b.WriteString(s[last:pos])
						changed = true
						last, pos = defEnd, defEnd
						continue
					}
				}
			}
		}
		pos = lineEnd
	}
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

func scanRefDefDest(s string, start int) (string, int, bool) {
	i := start
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i < len(s) && (s[i] == '\r' || s[i] == '\n') {
		if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			i += 2
		} else {
			i++
		}
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '>') {
			i++
		}
	}
	if i >= len(s) || s[i] == '\r' || s[i] == '\n' {
		return "", 0, false
	}
	var dest string
	if s[i] == '<' {
		dStart := i + 1
		i++
		for i < len(s) && s[i] != '>' && s[i] != '\n' && s[i] != '\r' {
			if s[i] == '\\' && i+1 < len(s) {
				i++
			}
			i++
		}
		if i >= len(s) || s[i] != '>' {
			return "", 0, false
		}
		dest = s[dStart:i]
		i++
	} else {
		dStart := i
		for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' && s[i] != '\n' {
			if s[i] == '\\' && i+1 < len(s) {
				i += 2
				continue
			}
			i++
		}
		dest = s[dStart:i]
	}
	if dest == "" {
		return "", 0, false
	}
	for i < len(s) && s[i] != '\n' {
		i++
	}
	if i < len(s) && s[i] == '\n' {
		i++
	}
	return dest, i, true
}

func (x *Executor) defangBareURLs(s string) string {
	return urlRe.ReplaceAllStringFunc(s, func(m string) string {
		cand := strings.TrimRight(m, ".,;:!?")
		if x.given(canonURL(m)) || (cand != "" && x.given(canonURL(cand))) {
			return m
		}
		return m[len(cand):]
	})
}

func openingFence(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, false
	}
	c := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if c == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0, false
	}
	return c, n, true
}

func isClosingFence(trimmed string, c byte, minLen int) bool {
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < minLen {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

func (x *Executor) defangInline(s string) string {
	var b strings.Builder
	changed := false
	last := 0
	for i := 0; i < len(s); {
		switch s[i] {
		case '\\':
			i += 2
		case '`':
			n := 0
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			end := i + n
			found := false
			for end < len(s) {
				if s[end] == '`' {
					m := 0
					for end+m < len(s) && s[end+m] == '`' {
						m++
					}
					end += m
					if m == n {
						found = true
						break
					}
					continue
				}
				end++
			}
			if found {
				inner := s[i+n : end-n]
				cleaned := x.defangBareURLs(inner)
				if trimmed := strings.TrimSpace(cleaned); trimmed != "" {
					if u := canonURL(trimmed); (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && !x.given(u) {
						cleaned = ""
					}
				}
				if cleaned != inner {
					b.WriteString(s[last:i])
					if strings.TrimSpace(cleaned) != "" {
						b.WriteString(s[i : i+n])
						b.WriteString(cleaned)
						b.WriteString(s[end-n : end])
					}
					changed = true
					last, i = end, end
					continue
				}
				i = end
			} else {
				i += n
			}
		case '<':
			if end := strings.IndexByte(s[i+1:], '>'); end > 0 {
				raw := s[i+1 : i+1+end]
				if !strings.ContainsAny(raw, " \t\r\n<>") {
					if u := canonURL(raw); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
						if !x.given(u) {
							b.WriteString(s[last:i])
							changed = true
							last, i = i+1+end+1, i+1+end+1
							continue
						}
						i = i + 1 + end + 1
						continue
					}
				}
			}
			i++
		case '!', '[':
			isImg := s[i] == '!'
			start := i
			if isImg {
				if i+1 >= len(s) || s[i+1] != '[' {
					i++
					continue
				}
				start = i + 1
			}
			labelEnd, ok := scanBracket(s, start)
			if !ok || labelEnd+1 >= len(s) || s[labelEnd+1] != '(' {
				i++
				continue
			}
			dest, closeParen, ok := scanLinkDest(s, labelEnd+1)
			if !ok {
				i++
				continue
			}
			u := canonURL(unescapeMarkdownDest(dest))
			origLabel := s[start+1 : labelEnd]
			label := x.defangInline(origLabel)
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				allowed := x.given(u)
				if isImg {
					allowed = allowed && x.mayLoad(u)
				}
				if !allowed {
					b.WriteString(s[last:i])
					b.WriteString(label)
					changed = true
					last, i = closeParen+1, closeParen+1
					continue
				}
			}
			if label != origLabel {
				b.WriteString(s[last : start+1])
				b.WriteString(label)
				b.WriteString(s[labelEnd : closeParen+1])
				changed = true
				last, i = closeParen+1, closeParen+1
				continue
			}
			i = closeParen + 1
		case 'h', 'H':
			if loc := urlRe.FindStringIndex(s[i:]); loc != nil && loc[0] == 0 {
				raw := s[i : i+loc[1]]
				cand := strings.TrimRight(raw, ".,;:!?")
				if x.given(canonURL(raw)) || (cand != "" && x.given(canonURL(cand))) {
					i += len(raw)
					continue
				}
				b.WriteString(s[last:i])
				changed = true
				last, i = i+len(cand), i+len(cand)
				continue
			}
			i++
		default:
			i++
		}
	}
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

func isBlankLineAt(s string, i int) bool {
	if s[i] != '\n' {
		return false
	}
	j := i + 1
	for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r') {
		j++
	}
	return j < len(s) && s[j] == '\n'
}

func scanBracket(s string, open int) (int, bool) {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '\n':
			if isBlankLineAt(s, i) {
				return 0, false
			}
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

func scanLinkDest(s string, open int) (string, int, bool) {
	i := open + 1
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		if isBlankLineAt(s, i) {
			return "", 0, false
		}
		i++
	}
	if i >= len(s) {
		return "", 0, false
	}
	var dest string
	if s[i] == '<' {
		start := i + 1
		i++
		for i < len(s) && s[i] != '>' && s[i] != '\n' {
			if s[i] == '\\' && i+1 < len(s) {
				i++
			}
			i++
		}
		if i >= len(s) || s[i] != '>' {
			return "", 0, false
		}
		dest = s[start:i]
		i++
	} else {
		start := i
		parens := 0
		for i < len(s) {
			c := s[i]
			if c == '\\' && i+1 < len(s) {
				i += 2
				continue
			}
			if c == '(' {
				parens++
			} else if c == ')' {
				if parens == 0 {
					break
				}
				parens--
			} else if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			i++
		}
		dest = s[start:i]
	}
	for i < len(s) && s[i] != ')' {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == '"' || s[i] == '\'' {
			q := s[i]
			i++
			for i < len(s) && s[i] != q {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				if isBlankLineAt(s, i) {
					return "", 0, false
				}
				i++
			}
			if i < len(s) {
				i++
			}
			continue
		}
		if isBlankLineAt(s, i) {
			return "", 0, false
		}
		i++
	}
	if i >= len(s) || s[i] != ')' {
		return "", 0, false
	}
	return dest, i, true
}

func unescapeMarkdownDest(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isASCIIPunct(c byte) bool {
	return (c >= '!' && c <= '/') || (c >= ':' && c <= '@') || (c >= '[' && c <= '`') || (c >= '{' && c <= '~')
}

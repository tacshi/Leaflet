package agents

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"

	"leaflet/internal/doc"
)

// unloadedCards is md with the picture of each card it shows taken out where
// the run may not load it, as its URL guard says: the app draws a ```card
// fence of an answer as its card, loading the picture by itself, and a
// picture's address could carry what the run read to whoever runs its site.
// The cards are found as each of the app's views finds them: the Markdown
// view of the Mac and PC app, and the blocks the phone's answer is made of.
func (x *Executor) unloadedCards(md string) string {
	if !x.Guarded() || !strings.Contains(md, "```") && !strings.Contains(md, "~~~") {
		return md
	}
	for range 3 {
		refused := x.refusedPictures(md)
		if len(refused) == 0 {
			return md
		}
		md = blankStrings(md, refused)
	}
	if len(x.refusedPictures(md)) == 0 {
		return md
	}
	// A picture no string of md spells out is past finding: no fence is left
	// to show a card at all.
	return unfenced.Replace(md)
}

var unfenced = strings.NewReplacer("```", "``\u200b`", "~~~", "~~\u200b~")

// refusedPictures is the pictures of the cards md shows that the run may not
// load.
func (x *Executor) refusedPictures(md string) map[string]bool {
	refused := map[string]bool{}
	check := func(n *doc.Node) {
		if pic := n.Str("image"); pic != "" && !x.mayLoad(pic) {
			refused[pic] = true
		}
	}
	d := parser.New(parser.Default)
	d.Set(md)
	for i := range d.Len() {
		if b := d.Block(i); b.Kind == parser.CodeBlock && b.Fenced && b.Language() == "card" {
			if n, ok := doc.CardNodeFromJSON(d.Lines(i)); ok {
				check(n)
			}
		}
	}
	var cards func([]*doc.Node)
	cards = func(nodes []*doc.Node) {
		for _, n := range nodes {
			if n.Type == "card" {
				check(n)
			}
			cards(n.Children)
		}
	}
	cards(doc.MarkdownBlocks(md))
	return refused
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
	var out strings.Builder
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
			fenceChar, fenceLen = fc, fl
			out.WriteString(line)
			continue
		}
		out.WriteString(x.defangInline(line))
	}
	return out.String()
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
				i = end
			} else {
				i += n
			}
		case '<':
			if end := strings.IndexByte(s[i+1:], '>'); end > 0 {
				raw := s[i+1 : i+1+end]
				if !strings.ContainsAny(raw, " \t\r\n<>") {
					if u := canonURL(raw); (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && !x.given(u) {
						b.WriteString(s[last:i])
						changed = true
						last, i = i+1+end+1, i+1+end+1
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
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				allowed := x.given(u)
				if isImg {
					allowed = allowed && x.mayLoad(u)
				}
				if !allowed {
					label := x.defangInline(s[start+1 : labelEnd])
					b.WriteString(s[last:i])
					b.WriteString(label)
					changed = true
					last, i = closeParen+1, closeParen+1
					continue
				}
			}
			i = closeParen + 1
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

func scanBracket(s string, open int) (int, bool) {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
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
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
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
				i++
			}
			if i < len(s) {
				i++
			}
			continue
		}
		if s[i] == '\n' {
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

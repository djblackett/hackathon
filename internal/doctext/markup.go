package doctext

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
)

// inline elements do not end a paragraph.
var inline = map[atom.Atom]bool{
	atom.A: true, atom.Abbr: true, atom.B: true, atom.Bdi: true, atom.Bdo: true, atom.Cite: true, atom.Code: true, atom.Data: true, atom.Del: true, atom.Dfn: true, atom.Em: true, atom.Font: true, atom.I: true, atom.Ins: true, atom.Kbd: true, atom.Mark: true, atom.Q: true, atom.S: true, atom.Samp: true, atom.Small: true, atom.Span: true, atom.Strong: true, atom.Sub: true, atom.Sup: true, atom.Time: true, atom.U: true, atom.Var: true, atom.Wbr: true, atom.Tt: true, atom.Big: true, atom.Label: true,
}

const deepest = 512

// whiteSpace makes line breaks of the source plain, so that none of them is
// taken for the end of a printed line.
var whiteSpace = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ")

var errCut = errors.New("the file ends too early")

func (s *sink) html(text string) error {
	root, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return err
	}
	var b strings.Builder
	heading := false
	var margin *strings.Builder // set inside navigation, headers and footers
	flush := func() error {
		t := b.String()
		b.Reset()
		if margin != nil {
			margin.WriteString(t + " ")
			return nil
		}
		return s.add(t, heading)
	}
	var walk func(n *html.Node, depth int, inArticle bool) error
	walk = func(n *html.Node, depth int, inArticle bool) error {
		if depth > deepest {
			s.partial("it is nested too deeply")
			return nil
		}
		switch n.Type {
		case html.TextNode:
			b.WriteString(whiteSpace.Replace(n.Data))
			return nil
		case html.CommentNode, html.DoctypeNode:
			return nil
		}
		for _, a := range n.Attr {
			// The marks of footnotes. Other formats number notes by themselves.
			if (a.Key == "role" || a.Key == "epub:type") && (a.Val == "doc-noteref" || a.Val == "noteref" || a.Val == "doc-backlink") {
				return nil
			}
		}
		switch n.DataAtom {
		case atom.Head, atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Svg, atom.Iframe:
			return nil
		case atom.Br:
			b.WriteByte(' ')
			return nil
		case atom.Td, atom.Th:
			b.WriteByte(' ')
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if err := walk(c, depth+1, inArticle); err != nil {
					return err
				}
			}
			b.WriteByte(' ')
			return nil
		}
		block := n.Type == html.ElementNode && !inline[n.DataAtom]
		if block {
			if err := flush(); err != nil {
				return err
			}
		}
		switch n.DataAtom {
		case atom.Article, atom.Main:
			inArticle = true
		case atom.Nav, atom.Footer, atom.Header:
			if margin == nil && (n.DataAtom == atom.Nav || !inArticle) {
				margin = &strings.Builder{}
				defer func() {
					s.running(margin.String())
					margin = nil
				}()
			}
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			heading = true
			defer func() { heading = false }()
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := walk(c, depth+1, inArticle); err != nil {
				return err
			}
		}
		if block {
			return flush()
		}
		return nil
	}
	if err := walk(root, 0, false); err != nil {
		return err
	}
	return flush()
}

var markdownMarks = []struct {
	find *regexp.Regexp
	put  string
}{
	{regexp.MustCompile(`\[\^[^\]\s]+\]:?`), ""}, // the mark of a footnote, and the start of its text
	{regexp.MustCompile(`!?\[([^\[\]]*)\]\([^()\s]*(?:\s+"[^"]*")?\)`), "$1"},
	{regexp.MustCompile(`\[([^\[\]]+)\]\[[^\[\]]*\]`), "$1"},
	{regexp.MustCompile(`<((?:https?|mailto):[^<>\s]+)>`), "$1"},
	{regexp.MustCompile("`+([^`]+)`+"), "$1"},
	{regexp.MustCompile(`(\*\*|__)(\S(?:.*?\S)?)(\*\*|__)`), "$2"},
	{regexp.MustCompile(`\*([^\s*\d](?:[^*]*[^\s*])?)\*`), "$1"},
	{regexp.MustCompile(`(^|\W)_(\S(?:[^_]*\S)?)_(\W|$)`), "$1$2$3"},
	{regexp.MustCompile("\\\\([\\\\`*_{}\\[\\]()#+.!|<>~$'\"-])"), "$1"},
}

var (
	markdownHead   = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.*?)\s*#*\s*$`)
	markdownRule   = regexp.MustCompile(`^\s*(?:[-*_=]\s*){3,}$|^\s*\|?(?:\s*:?-{2,}:?\s*\|?)+\s*$`)
	markdownBullet = regexp.MustCompile(`^\s*[-*+]\s+(?:\[[ xX]\]\s+)?`)
	markdownDef    = regexp.MustCompile(`^\s{0,3}\[[^\]^][^\]]*\]:\s+\S`)
)

// markdown takes the marks away. What is left of rarer syntax counts as text.
func (s *sink) markdown(text string) error {
	fenced, front := false, false
	n := 0
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\r\n")
		n++
		if n == 1 && l == "---" {
			front = true
			continue
		}
		if front {
			if l == "---" || l == "..." {
				front = false
			} else {
				s.running(l)
			}
			continue
		}
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		heading := false
		if !fenced {
			if markdownRule.MatchString(l) || markdownDef.MatchString(l) {
				continue
			}
			if m := markdownHead.FindStringSubmatch(l); m != nil {
				l, heading = m[1], true
			}
			for strings.HasPrefix(strings.TrimLeft(l, " "), ">") {
				l = strings.TrimPrefix(strings.TrimLeft(l, " "), ">")
			}
			l = markdownBullet.ReplaceAllString(l, "")
			if strings.HasPrefix(strings.TrimSpace(l), "|") {
				l = strings.ReplaceAll(l, "|", " ")
			}
			for _, m := range markdownMarks {
				l = m.find.ReplaceAllString(l, m.put)
			}
		}
		if err := s.add(l, heading); err != nil {
			return err
		}
	}
	return nil
}

var codePages = map[int]encoding.Encoding{
	1250: charmap.Windows1250, 1251: charmap.Windows1251, 1252: charmap.Windows1252, 1253: charmap.Windows1253, 1254: charmap.Windows1254, 1255: charmap.Windows1255, 1256: charmap.Windows1256, 1257: charmap.Windows1257, 1258: charmap.Windows1258, 437: charmap.CodePage437, 850: charmap.CodePage850,
}

var rtfSkip = map[string]bool{
	"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true, "pict": true, "listtext": true, "pntext": true, "fldinst": true, "listtable": true, "listoverridetable": true, "generator": true, "themedata": true, "datastore": true, "nonshppict": true, "object": true, "annotation": true, "xe": true, "tc": true, "filetbl": true, "revtbl": true, "deleted": true,
}

// rtf follows groups and control words. Characters above 127 come as numbers of
// a code page or of UTF-16.
func (s *sink) rtf(text string) error {
	type state struct {
		skip, margin, note bool
		unicode            int // characters that stand in for one \u
	}
	now := state{unicode: 1}
	var stack []state
	page := charmap.Windows1252.NewDecoder()
	var body, margin, note strings.Builder
	var notes []string
	put := func(t string) {
		switch {
		case now.skip:
		case now.margin:
			margin.WriteString(t)
		case now.note:
			note.WriteString(t)
		default:
			body.WriteString(t)
		}
	}
	var wide []uint16
	settle := func() {
		if len(wide) > 0 {
			put(string(utf16.Decode(wide)))
			wide = wide[:0]
		}
	}
	end := func() error {
		if now.margin || now.note || now.skip {
			put(" ")
			return nil
		}
		t := body.String()
		body.Reset()
		return s.add(t, false)
	}
	standIns := 0
	for i := 0; i < len(text); {
		c := text[i]
		if c != '\\' && c != '\r' && c != '\n' && standIns > 0 && c != '{' && c != '}' {
			standIns--
			i++
			continue
		}
		switch c {
		case '{':
			settle()
			if len(stack) > 4096 {
				return errFull
			}
			stack = append(stack, now)
			standIns = 0
			i++
		case '}':
			settle()
			if len(stack) == 0 {
				return end() // what follows is not part of the document
			}
			was := now
			now = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			standIns = 0
			if was.margin && !now.margin {
				s.running(margin.String())
				margin.Reset()
			}
			if was.note && !now.note {
				notes = append(notes, note.String())
				note.Reset()
			}
			i++
		case '\r', '\n':
			i++
		case '\\':
			i++
			if i >= len(text) {
				break
			}
			c := text[i]
			if c == '\'' {
				if i+2 < len(text) {
					if n, err := strconv.ParseUint(text[i+1:i+3], 16, 8); err == nil {
						if standIns > 0 {
							standIns--
						} else {
							settle()
							out, _ := page.Bytes([]byte{byte(n)})
							put(string(out))
						}
					}
				}
				i += 3
				continue
			}
			if c < 'A' || c > 'z' || c > 'Z' && c < 'a' {
				settle()
				i++
				switch c {
				case '~':
					put(" ")
				case '_':
					put("-")
				case '*':
					now.skip = true
				case '\\', '{', '}':
					if standIns > 0 {
						standIns--
					} else {
						put(string(c))
					}
				case '\n', '\r':
					if err := end(); err != nil {
						return err
					}
				}
				continue
			}
			from := i
			for i < len(text) && (text[i] >= 'a' && text[i] <= 'z' || text[i] >= 'A' && text[i] <= 'Z') {
				i++
			}
			word := text[from:i]
			from = i
			if i < len(text) && text[i] == '-' {
				i++
			}
			for i < len(text) && i < from+11 && text[i] >= '0' && text[i] <= '9' {
				i++
			}
			n, err := strconv.Atoi(text[from:i])
			given := err == nil
			if i < len(text) && text[i] == ' ' {
				i++
			}
			if word == "u" && given {
				if !now.skip {
					wide = append(wide, uint16(n))
				}
				standIns = now.unicode
				continue
			}
			settle()
			switch word {
			case "ansicpg":
				if e := codePages[n]; e != nil {
					page = e.NewDecoder()
				}
			case "uc":
				now.unicode = min(max(n, 0), 8)
			case "bin":
				i += max(n, 0)
			case "par", "sect", "page", "row":
				if err := end(); err != nil {
					return err
				}
			case "line", "tab", "cell", "emspace", "enspace", "qmspace":
				put(" ")
			case "emdash":
				put("—")
			case "endash":
				put("–")
			case "lquote", "rquote":
				put("'")
			case "ldblquote", "rdblquote":
				put(`"`)
			case "bullet":
				put("•")
			case "header", "headerl", "headerr", "headerf", "footer", "footerl", "footerr", "footerf":
				now.margin = true
			case "footnote":
				// It follows a mark that hides it from programs that know no notes.
				now.note = true
				now.skip = len(stack) > 0 && stack[len(stack)-1].skip
			case "deleted":
				now.skip = now.skip || !given || n != 0
			default:
				if rtfSkip[word] {
					now.skip = true
				}
			}
		default:
			settle()
			from := i
			for i < len(text) && text[i] != '\\' && text[i] != '{' && text[i] != '}' && text[i] != '\r' && text[i] != '\n' {
				i++
			}
			put(text[from:i])
		}
	}
	if err := end(); err != nil {
		return err
	}
	for _, t := range notes {
		if err := s.add(t, false); err != nil {
			return err
		}
	}
	if len(stack) > 0 {
		return errCut
	}
	return nil
}

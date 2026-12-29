// Package textprint turns the text of a document into a signature: keyed hashes
// from which the relation engine can tell equal and overlapping texts, and
// nobody without the key can tell the words. It opens no file and uses no
// network.
package textprint

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Document is the text of one file, in reading order.
type Document struct {
	Format  string // docx, pdf and so on
	Class   string
	Blocks  []Block
	Running []string // lines that every page repeats, left out of Blocks
	// PageTexts are whole pages with all their lines, for formats that have
	// pages. Signatures do not use them.
	PageTexts []string
	// Stored is what the file says beside its text.
	Stored     Stored
	Pages      int
	Outcome    relate.Outcome
	Why        string
	Recognised bool // read from a picture
}

// Stored is what a file keeps about its own history.
type Stored struct {
	Saved   int64    // seconds since 1970, by the clock of whoever saved it
	Edits   int      // how often it was saved
	Marks   []string // ids that a program gave to editing sessions
	Earlier []string // SHA-256 of earlier states of a PDF, which the file begins with
}

// Block is a paragraph, a heading, a table row, or one line where the format
// stores only lines.
type Block struct {
	Text    string
	Heading bool
	Page    int
}

// Classes of documents. A table is compared only with tables, except for
// complete equality.
const (
	Prose  = "prose"
	Slides = "slides"
	Table  = "table"
)

var sameSign = strings.NewReplacer(
	"\u201c", `"`, "\u201d", `"`, "\u201e", `"`, "\u2018", "'", "\u2019", "'", "\u201a", "'",
	"\u2010", "-", "\u2011", "-", "\u2212", "-", "\u2026", "...",
	"\ufb00", "ff", "\ufb01", "fi", "\ufb02", "fl", "\ufb03", "ffi", "\ufb04", "ffl", "\ufb05", "st", "\ufb06", "st",
)

// unsegmented scripts write no spaces between words.
func unsegmented(r rune) bool {
	return r >= 0x0e00 && unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

func invisible(r rune) bool {
	return r == '\u00ad' || r >= '\u200b' && r <= '\u200f' || r >= '\ufe00' && r <= '\ufe0f' || r >= '\u202a' && r <= '\u202e' || r == '\u2060' || r == '\ufeff'
}

// tidy brings text into the strict form. It changes how characters are stored
// and where lines break, and nothing that a reader would call a difference in
// wording, case, punctuation or numbers.
func tidy(s string) string {
	s = sameSign.Replace(norm.NFC.String(strings.ReplaceAll(s, "\u00ad\n", "\u00ad")))
	var b strings.Builder
	b.Grow(len(s))
	var last rune
	gap, broken := false, false
	for _, r := range s {
		switch {
		case invisible(r):
			continue
		case unicode.IsSpace(r) || unicode.IsControl(r):
			gap = true
			broken = broken || r == '\n'
			continue
		}
		if gap && last != 0 {
			switch {
			case broken && last == '-' && (unicode.IsLetter(r) || unicode.IsDigit(r)) && glued(b.String()):
				// A word broken at its hyphen. Whether the hyphen belongs to the
				// word cannot be known, so the strict form keeps it.
			case broken && unsegmented(last) && unsegmented(r):
			default:
				b.WriteByte(' ')
			}
		}
		b.WriteRune(r)
		last, gap, broken = r, false, false
	}
	return b.String()
}

// glued reports a hyphen at the end that follows a letter or digit.
func glued(s string) bool {
	r := []rune(s[max(0, len(s)-9):])
	return len(r) > 1 && (unicode.IsLetter(r[len(r)-2]) || unicode.IsDigit(r[len(r)-2]))
}

// Tidy is the strict form of one line.
func Tidy(s string) string { return tidy(s) }

// Strict is the text in the strict form.
func Strict(d Document) string {
	var b strings.Builder
	for _, x := range d.Blocks {
		b.WriteString(x.Text)
		b.WriteByte('\n')
	}
	return tidy(b.String())
}

// word is one token of the tolerant form.
type word struct {
	text  string
	digit bool // it holds a digit
	upper bool // it starts with a capital
	first bool // of a sentence
	apart bool // a comma, a colon or a bracket stands before it
}

var marker = regexp.MustCompile(`^\s*\(?([0-9]{1,3})[.)]\s+`)

// Words is the text in the tolerant form: words, numbers and a few signs,
// without case, punctuation, hyphens inside words, or counted list markers.
func Words(d Document) []string {
	all := tokens(d)
	out := make([]string, len(all))
	for i, w := range all {
		out[i] = w.text
	}
	return out
}

// tokens joins the blocks, because formats disagree about where they end.
func tokens(d Document) []word {
	texts := unnumbered(d.Blocks)
	var out []word
	var open strings.Builder
	first := true
	flush := func() {
		out, first = split(out, tidy(open.String()), first)
		open.Reset()
	}
	for _, t := range texts {
		open.WriteString(t)
		open.WriteByte('\n')
		if s := strings.TrimRightFunc(t, unicode.IsSpace); s != "" && (strings.HasSuffix(s, "-") || strings.HasSuffix(s, "\u00ad") || strings.HasSuffix(s, "\u2010")) {
			continue // the word may go on in the next block
		}
		flush()
	}
	flush()
	return out
}

// unnumbered drops the markers of numbered lists, which some formats store as
// text and others do not. Only a series 1, 2, 3 is taken for one, so a number
// that happens to begin a line stays.
func unnumbered(blocks []Block) []string {
	out := make([]string, 0, len(blocks))
	type found struct{ at, end, n int }
	var all []found
	for _, b := range blocks {
		for line := range strings.Lines(b.Text) {
			if m := marker.FindStringSubmatchIndex(line); m != nil {
				n, _ := strconv.Atoi(line[m[2]:m[3]])
				all = append(all, found{len(out), m[1], n})
			}
			out = append(out, line)
		}
	}
	last := -1
	for i, f := range all {
		if f.n == last+1 && last > 0 || f.n == 1 && i+1 < len(all) && all[i+1].n == 2 {
			out[f.at] = out[f.at][f.end:]
			last = f.n
		}
	}
	return out
}

func raised(r rune) bool {
	return r == '\u00b2' || r == '\u00b3' || r == '\u00b9' || r >= '\u2070' && r <= '\u2099'
}

// split appends the words of tidy text. first says whether the next word begins
// a sentence. The end of a line does not say so, because formats disagree about
// where lines end.
func split(out []word, text string, first bool) ([]word, bool) {
	r := []rune(text)
	at := func(i int) rune {
		if i < 0 || i >= len(r) {
			return ' '
		}
		return r[i]
	}
	letter := func(c rune) bool { return (unicode.IsLetter(c) || unicode.IsMark(c)) && !unsegmented(c) }
	digit := func(c rune) bool { return unicode.IsDigit(c) && !raised(c) }
	apart := false
	add := func(w word) {
		w.first, w.apart = first, apart
		out = append(out, w)
		first, apart = false, false
	}
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case raised(c):
			add(word{text: "^" + norm.NFKC.String(string(c)), digit: true})
			i++
		case unsegmented(c):
			add(word{text: string(c)})
			i++
		case unicode.Is(unicode.Sc, c) || c == '%':
			add(word{text: string(c)})
			i++
		case letter(c) || digit(c) || c == '-' && digit(at(i+1)) && !letter(at(i-1)) && !digit(at(i-1)):
			var b strings.Builder
			w := word{upper: unicode.IsUpper(c)}
			for ; i < len(r); i++ {
				c := r[i]
				before, after := at(i-1), at(i+1)
				switch {
				case letter(c), digit(c):
					w.digit = w.digit || digit(c)
					b.WriteRune(c)
					continue
				case b.Len() == 0: // the sign of a number
					b.WriteRune(c)
					continue
				case c == '-' && letter(before) && letter(after):
					if w.digit { // part of an identifier such as 12-AB-C
						b.WriteRune(c)
					}
					continue
				case (c == '-' || c == '_') && (letter(before) || digit(before)) && (letter(after) || digit(after)):
					b.WriteRune(c)
					continue
				case c == '\u2013' && digit(before) && digit(after):
					b.WriteByte('-')
					continue
				case strings.ContainsRune(".,:/", c) && digit(before) && digit(after):
					b.WriteRune(c)
					continue
				case c == '\'' && letter(before) && letter(after):
					b.WriteRune(c)
					continue
				}
				break
			}
			w.text = strings.ToLower(norm.NFKC.String(b.String()))
			add(w)
		default:
			if strings.ContainsRune(".!?", c) {
				first = true
			}
			apart = apart || strings.ContainsRune(",;:()", c)
			i++
		}
	}
	return out, first
}

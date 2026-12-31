package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Section says where lines of a derived text come from. The text can imitate
// the marks between its sections, so only the manifest is to be relied on.
type Section struct {
	From    int              `json:"from"` // first line, counted from 1
	To      int              `json:"to"`   // last line
	Page    int              `json:"page,omitempty"`
	Part    string           `json:"part"`
	Letters evidence.Letters `json:"letters"`
	Cut     bool             `json:"cut,omitempty"` // it breaks off, so words may be missing
	Old     bool             `json:"old,omitempty"` // replaced later in the source
	Unclear bool             `json:"unclear,omitempty"`
}

// derivedText lays out the text that was read, with marks where something is
// missing or uncertain. Text that was replaced later comes last.
func derivedText(r evidence.Recovered) (string, []Section) {
	var b strings.Builder
	line := 0
	put := func(s string) {
		b.WriteString(s)
		b.WriteByte('\n')
		line++
	}
	put("[Text read from a damaged file. It is derived from the parts that survive and is no copy of the original.]")
	put("[Words, lines and pages may be missing without a mark. Marks in brackets were added.]")
	if r.Outdated {
		put("[A later version of some part is broken, so this can be older than the document last was.]")
	}
	for _, p := range r.Unclear {
		put(fmt.Sprintf("[Page %d: most of its letters could not be read.]", p))
	}
	var out []Section
	end := func() {
		if n := len(out); n > 0 {
			if out[n-1].To = line; out[n-1].Cut {
				put("[The part breaks off here.]")
			}
		}
	}
	runs := slices.Clone(r.Text)
	slices.SortStableFunc(runs, func(a, b evidence.RecoveredText) int {
		switch {
		case a.Old == b.Old:
			return 0
		case b.Old:
			return -1
		}
		return 1
	})
	for _, t := range runs {
		s := Section{Page: t.Page, Part: t.Part, Letters: t.Letters, Cut: t.Cut, Old: t.Old, Unclear: t.Page > 0 && slices.Contains(r.Unclear, t.Page)}
		if n := len(out); n > 0 {
			s.From, s.To = out[n-1].From, out[n-1].To
		}
		if len(out) == 0 || out[len(out)-1] != s {
			end()
			put("")
			head := printable(t.Part)
			if t.Page > 0 {
				head = fmt.Sprintf("Page %d, %s", t.Page, head)
			}
			if t.Letters == evidence.LettersAssumed {
				head += "; the table of its letters is lost, so they are assumed"
			}
			if t.Old {
				head += "; replaced later in the source"
			}
			put("[" + head + "]")
			s.From, s.To = line+1, 0
			out = append(out, s)
		}
		put(printable(t.Text))
	}
	end()
	return b.String(), out
}

// printable keeps a text from steering a terminal or turning its own order.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return ' '
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\ufffd"))
}

package salvage

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Contents reads the titles and the text of a document whose archive is whole.
// The caller has opened it with an ordinary parser, which also checks the
// checksums. Rules for headings are therefore the same for whole and for
// damaged documents. An error means that a part it needs is corrupt.
func Contents(ctx context.Context, files []*zip.File, l Limits) (evidence.Recovered, error) {
	ctx, cancel := context.WithTimeout(ctx, l.Time)
	defer cancel()
	a := &archive{work: &work{ctx: ctx, limit: l}}
	var broken error
	for _, f := range files[:min(len(files), l.Parts)] {
		e := &entry{name: f.Name, id: shown(f.Name), whole: true}
		e.load = func() ([]byte, error) {
			r, err := f.Open()
			if err != nil {
				broken = errors.Join(broken, err)
				return nil, err
			}
			defer r.Close()
			b, err := io.ReadAll(io.LimitReader(r, l.Part+1))
			if err != nil {
				broken = errors.Join(broken, err)
				return nil, err
			}
			if int64(len(b)) > l.Part {
				a.limitNote(fmt.Sprintf("only the first %d MB of large parts were read", l.Part>>20))
				b = b[:l.Part]
			}
			return b, nil
		}
		a.entries = append(a.entries, e)
	}
	r := evidence.Recovered{Version: Version, Outcome: evidence.RecoveredSome}
	r.Text = a.document(&r)
	if a.stop != "" {
		a.limitNote(a.stop)
	}
	r.Limits = a.limits
	return r, broken
}

// ForContents bounds the reading of a whole document.
var ForContents = Limits{Part: 16 << 20, Parts: 200_000, Text: 64 << 10, Time: 10 * time.Second}

// opening is how many lines of a text document count as its beginning.
const opening = 12

// Opening picks the lines that say what an Office document is about by its
// structure. Sizes would mislead: few paragraphs state one. enough means that
// page layout has nothing to add.
func Opening(format string, text []evidence.RecoveredText) (out []evidence.RecoveredText, enough bool) {
	var lines []evidence.RecoveredText
	for _, t := range text {
		if !t.Old && t.Role != evidence.RoleTitle {
			lines = append(lines, t)
		}
	}
	heading := func(t evidence.RecoveredText) bool { return t.Role == evidence.RoleHeading }
	switch format {
	case "docx", "odt":
		first := lines[:min(len(lines), opening)]
		if n := slices.IndexFunc(first, heading); n >= 0 {
			out = append(out, first[n])
		}
		if len(first) > 0 && !heading(first[0]) && utf8.RuneCountInString(first[0].Text) <= 200 {
			line := first[0]
			line.Role = evidence.RoleLine
			out = append(out, line)
		}
		return out, true
	case "xlsx", "ods":
		for _, t := range lines {
			switch {
			case heading(t) && len(out) < 8: // the name of a sheet
				out = append(out, t)
			case t.Role == evidence.RoleHeader && t.Page == 1:
				out = append(out, t)
			}
		}
		return out, true
	case "pptx", "odp":
		if n := slices.IndexFunc(lines, func(t evidence.RecoveredText) bool { return heading(t) && t.Page == 1 }); n >= 0 {
			return lines[n : n+1], true
		}
	}
	return nil, false
}

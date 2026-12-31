package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/salvage"
)

// StageRecover reads single parts of a file that ordinary reading could not
// use. It runs on request only.
const StageRecover Stage = "recover"

// producerRecovered begins the producer of every fact from a damaged file, so
// that such a fact can never pass for one from a whole file.
const producerRecovered = "recovered:"

// Recovery sums up what was read from a damaged file. The text itself is only
// in the complete evidence.
type Recovery struct {
	Format  string                    `json:"format,omitempty"`
	Outcome evidence.RecoveredOutcome `json:"outcome"`
	Why     string                    `json:"why"`
	Lost    []string                  `json:"lost,omitempty"`
	Limits  []string                  `json:"limits,omitempty"`
	Parts   int                       `json:"parts"`
	Whole   int                       `json:"whole"`   // parts that are complete
	Checked int                       `json:"checked"` // parts that agree with a stored checksum
	Lines   int                       `json:"lines"`   // of text
	Old     int                       `json:"old"`     // lines that were replaced later in the file
}

func recovery(r *evidence.Recovered) *Recovery {
	if r == nil {
		return nil
	}
	out := &Recovery{Format: r.Format, Outcome: r.Outcome, Why: r.Why, Lost: r.Lost, Limits: r.Limits, Parts: r.Count, Lines: len(r.Text)}
	for _, p := range r.Parts {
		if p.Whole {
			out.Whole++
		}
		if p.Check == evidence.CheckSum {
			out.Checked++
		}
	}
	for _, t := range r.Text {
		if t.Old {
			out.Old++
		}
	}
	return out
}

// broken says why the ordinary reading of a file was not enough, or nothing if
// it was. Healthy files are never read a second time.
func (u *unit) broken() string {
	o := u.Observations
	if !u.reached || !u.open || u.picture != nil || o == nil {
		return ""
	}
	switch {
	case len(u.Errors) > 0 && slices.Contains([]string{"pdf", "office", "opendocument"}, o.Format):
		return "the ordinary parser could not read the file"
	case o.Format == "pdf" && o.Status == "partial" && !evidence.Meaningful(u.TextPreview):
		return "the ordinary parser found no text in a file that is damaged"
	case o.Format == "unknown" && u.SizeBytes > 0:
		return "the file is not recognised as a whole"
	}
	return ""
}

const mistaken = "the directory at its end belongs to a file inside it"

// borrowedDirectory reports a ZIP-based file that lost its own directory right
// behind an embedded archive. Ordinary parsers look for a directory from the
// end, so they take the embedded file for the whole. It reads the last bytes
// only, and no number in them decides how much.
func borrowedDirectory(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 30+22 {
		return false
	}
	head := make([]byte, 4)
	tail := make([]byte, min(st.Size(), 22+1<<16))
	if _, err := f.ReadAt(head, 0); err != nil || string(head) != "PK\x03\x04" {
		return false
	}
	if _, err := f.ReadAt(tail, st.Size()-int64(len(tail))); err != nil && err != io.EOF {
		return false
	}
	at := bytes.LastIndex(tail[:len(tail)-18], []byte("PK\x05\x06"))
	if at < 0 {
		return false
	}
	size, offset := int64(binary.LittleEndian.Uint32(tail[at+12:])), int64(binary.LittleEndian.Uint32(tail[at+16:]))
	return offset != 1<<32-1 && size != 1<<32-1 && st.Size()-int64(len(tail))+int64(at)-size-offset > 0
}

// recover looks for surviving parts in files that ordinary reading failed on.
func (p *pipeline) recover(ctx context.Context) {
	var which, copies []int
	for i := range p.files {
		u := &p.files[i]
		if u.asked = u.broken(); u.asked == "" && u.same != i {
			u.asked = p.files[u.same].asked // the first of equal files comes first
		}
		if u.asked == "" && u.reached && u.open && u.Observations != nil && slices.Contains([]string{"office", "opendocument", "archive"}, u.Observations.Format) && borrowedDirectory(u.Path) {
			u.asked = mistaken
		}
		if u.asked == "" {
			continue
		}
		if u.same == i {
			which = append(which, i)
		} else {
			copies = append(copies, i)
		}
	}
	cause, rest := p.each(ctx, StageRecover, which, false, func() (func(int), func()) {
		r := salvage.NewReader()
		return func(i int) {
			u := &p.files[i]
			begin := time.Now()
			found, err := r.Read(ctx, u.Path, salvage.Defaults)
			if err != nil {
				u.limited(StageRecover, CauseCancelled)
				return
			}
			u.takeRecovered(found)
			did := DidRun
			switch found.Outcome {
			case evidence.RecoveredFailed:
				did = DidFail
			case evidence.RecoveredNone:
				did = DidSkip
			case evidence.RecoveredNothing, evidence.RecoveredLocked, evidence.RecoveredLimited:
				did = DidAbandon
			}
			u.log(StageRecover, did, found.Why, time.Since(begin))
		}, r.Close
	})
	for _, i := range rest {
		p.files[i].limited(StageRecover, cause)
	}
	for _, i := range copies {
		u, first := &p.files[i], &p.files[p.files[i].same]
		if first.Recovered == nil {
			if n := slices.IndexFunc(first.runs, func(r StageRun) bool { return r.Stage == StageRecover }); n >= 0 {
				u.runs = append(u.runs, first.runs[n])
			}
			continue
		}
		u.takeRecovered(*first.Recovered)
		u.log(StageRecover, DidReuse, sharedContent, 0)
	}
}

// takeRecovered turns what was found into evidence for a name.
func (u *unit) takeRecovered(r evidence.Recovered) {
	if r.Outcome == evidence.RecoveredNone {
		return
	}
	u.Recovered = &r
	if u.asked == mistaken {
		// Everything that was read so far describes the file inside.
		u.Observations = &evidence.Observations{Format: "unknown", Basis: "signature", Status: "damaged", Validation: "incomplete", Warning: mistaken}
		u.TextPreview, u.TextSignals, u.Metadata, u.Facts = "", nil, map[string]string{}, nil
		u.DetectedMIME, u.Extension = "application/octet-stream", ""
	}
	// Without its beginning, a file isn't one of its format any more.
	if kind := recoveredKinds[r.Format]; kind != "" && !slices.Contains(r.Lost, "beginning") {
		u.DetectedMIME, u.Extension = kind, "."+r.Format
	}
	u.Facts = addFacts(slices.Clone(u.Facts), recoveredFacts(r))
	u.native = len(u.Facts)
}

var recoveredKinds = map[string]string{
	"pdf":  "application/pdf",
	"zip":  "application/zip",
	"epub": "application/epub+zip",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"odt":  "application/vnd.oasis.opendocument.text",
	"ods":  "application/vnd.oasis.opendocument.spreadsheet",
	"odp":  "application/vnd.oasis.opendocument.presentation",
}

// opening is how many lines of a text document count as its beginning.
const opening = 12

// officeFacts reads titles from the structure of an Office document, as the
// ordinary reading does. Sizes would mislead: few paragraphs state one. enough
// means that page layout has nothing to add.
func officeFacts(r evidence.Recovered) (out []evidence.Fact, enough bool) {
	add := func(t evidence.RecoveredText, role evidence.Role, reliability float64) {
		out = append(out, evidence.Fact{Producer: producerRecovered + string(role), Role: role, Origin: evidence.OriginExtracted, Text: t.Text, Reliability: reliability, Partial: true, Note: t.Part})
	}
	var lines []evidence.RecoveredText
	for _, t := range r.Text {
		if !t.Old && t.Role != evidence.RoleTitle {
			lines = append(lines, t)
		}
	}
	heading := func(t evidence.RecoveredText) bool { return t.Role == evidence.RoleHeading }
	switch r.Format {
	case "docx", "odt":
		first := lines[:min(len(lines), opening)]
		if n := slices.IndexFunc(first, heading); n >= 0 {
			add(first[n], evidence.RoleHeading, 1)
		}
		if len(first) > 0 && !heading(first[0]) && utf8.RuneCountInString(first[0].Text) <= 200 {
			add(first[0], evidence.RoleLine, .75)
		}
		return out, true
	case "xlsx", "ods":
		for _, t := range lines {
			switch {
			case heading(t) && len(out) < 8:
				add(t, evidence.RoleHeading, 1) // the name of a sheet
			case t.Role == evidence.RoleHeader && t.Page == 1:
				add(t, evidence.RoleHeader, .7)
			}
		}
		return out, true
	case "pptx", "odp":
		if n := slices.IndexFunc(lines, func(t evidence.RecoveredText) bool { return heading(t) && t.Page == 1 }); n >= 0 {
			add(lines[n], evidence.RoleHeading, 1)
			return out, true
		}
	}
	return nil, false
}

// recoveredFacts passes the surviving text through the same rules that choose
// titles in whole files. Text that was replaced later is left out, and so is
// text of which nobody knows whether it stands at the beginning.
func recoveredFacts(r evidence.Recovered) []evidence.Fact {
	page := evidence.FileEvidence{DetectedMIME: recoveredKinds[r.Format], Metadata: map[string]string{}, Observations: &evidence.Observations{Format: r.Format, Status: "partial"}}
	var from []evidence.RecoveredText
	var body strings.Builder
	var out []evidence.Fact
	headers := runningHeaders(r.Text)
	structure, enough := officeFacts(r)
	for _, t := range r.Text {
		switch {
		case t.Old, headers[lineKey(t)], t.Role == evidence.RoleTitle && (r.Outdated || !borneOut(t.Text, r.Text)):
		case t.Role == evidence.RoleTitle:
			out = append(out, evidence.Fact{Producer: producerRecovered + "stored title", Role: evidence.RoleTitle, Origin: evidence.OriginEmbedded, Text: t.Text, Reliability: 1, Partial: true, Note: t.Part})
		case enough || t.Page != 1 || slices.Contains(r.Unclear, 1):
		case len(page.Observations.Blocks) < 64:
			page.Observations.Blocks = append(page.Observations.Blocks, evidence.Block{Source: "recovered", Page: 1, Line: len(page.Observations.Blocks) + 1, FontSize: t.Size, X: t.X, Y: t.Y, Text: t.Text})
			from = append(from, t)
			body.WriteString(t.Text + "\n")
		}
	}
	if out = append(out, structure...); enough {
		return out
	}
	page.TextPreview = evidence.Clip(body.String(), 2000)
	for _, f := range naming.FromRecovery(page).Facts {
		note, weight := "", 1.0
		for _, t := range from { // a heading of several lines begins with the first
			if strings.HasPrefix(f.Text, t.Text) || strings.HasPrefix(t.Text, f.Text) {
				if note = t.Part; t.Letters == evidence.LettersAssumed {
					note, weight = note+", with an assumed letter table", .7
				}
				break
			}
		}
		f.Producer, f.Partial, f.Note = producerRecovered+f.Producer, true, note
		if f.Reliability == 0 {
			f.Reliability = 1
		}
		f.Reliability *= weight
		out = append(out, f)
	}
	return out
}

type sizedLine struct {
	text string
	size float64
}

func lineKey(t evidence.RecoveredText) sizedLine {
	return sizedLine{strings.ToLower(t.Text), math.Round(t.Size)}
}

// runningHeaders finds lines that at least three pages show alike, such as the
// name of a journal. A title that later pages repeat is larger on its own page.
func runningHeaders(lines []evidence.RecoveredText) map[sizedLine]bool {
	last, count, out := map[sizedLine]int{}, map[sizedLine]int{}, map[sizedLine]bool{}
	for _, t := range lines {
		if k := lineKey(t); !t.Old && t.Page > 0 && last[k] != t.Page {
			last[k] = t.Page
			count[k]++
			out[k] = count[k] >= 3
		}
	}
	return out
}

// borneOut reports whether the surviving text uses the words of a stored title.
// Programs often store the title of a template or a file name instead, and in a
// damaged file the page that would show the difference may be lost.
func borneOut(title string, lines []evidence.RecoveredText) bool {
	var b strings.Builder
	for _, t := range lines {
		if !t.Old && t.Role != evidence.RoleTitle {
			b.WriteString(strings.ToLower(t.Text) + "\n")
		}
	}
	body := b.String()
	all, found := 0, 0
	for _, w := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) }) {
		if first, n := utf8.DecodeRuneInString(w); utf8.RuneCountInString(w) < 4 && (n < 3 || first < 0x2e80) { // short words prove little, except in Chinese or Japanese
			continue
		}
		if all++; strings.Contains(body, w) {
			found++
		}
	}
	return all > 0 && found*4 >= all*3
}

// fromRecovered reports whether a name rests on parts of a damaged file.
func fromRecovered(n naming.FusedName) (where string, yes bool) {
	for _, i := range n.Support() {
		if strings.HasPrefix(i.Producer, producerRecovered) {
			return i.Note, true
		}
	}
	return "", false
}

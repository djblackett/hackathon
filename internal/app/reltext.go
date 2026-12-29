package app

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"os"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/doctext"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

const StageTexts Stage = "texts" // signatures of the text of documents

// TextScan says where the text of documents came from and which of it is
// missing.
type TextScan struct {
	Read       int `json:"read"`                 // contents read in this run
	Reused     int `json:"reused"`               // signatures from the journal
	Recognised int `json:"recognised,omitempty"` // recognised text from the journal of analyze
	// OtherRules counts signatures in the journal that other rules made. They
	// were not used, because the two kinds share nothing.
	OtherRules int `json:"otherRules,omitempty"`
	// Sampled is set when signatures were made smaller to fit the memory limit.
	// It is the most word sequences that were kept of one text.
	Sampled int          `json:"sampled,omitempty"`
	Gaps    []relate.Gap `json:"gaps,omitempty"` // text that is missing or incomplete, and why
}

// texts signs the text of every document, once for each content.
func (s *relater) texts(ctx context.Context) {
	scan := &TextScan{}
	s.out.TextScan, s.untold = scan, map[string]int{}
	scheme := textprint.Scheme + "|" + s.TextLimits.Identity()
	s.out.Versions["text"] = scheme + "|" + relate.TextVersion
	limits := s.TextLimits
	base := s.key()
	stated := s.startFacts(base)
	sealed := sha256.Sum256(append([]byte("text|"), base...))
	key := sealed[:]

	readings := map[string]string{} // by content
	if s.Journal != nil {
		for _, k := range s.Journal.Stored("text|") {
			if !strings.HasPrefix(k, "text|"+scheme+"|") {
				scan.OtherRules++
			}
		}
		for _, stage := range []Stage{StageRead, StageReread} {
			for _, k := range s.Journal.Stored(string(stage) + "|") {
				readings[k[strings.LastIndexByte(k, '|')+1:]] = k
			}
		}
	}

	var which []int
	for i := range s.files {
		if u := &s.files[i]; u.Problem == "" && u.st != nil && u.Bytes > 0 && (mayHoldText(u.Path) || len(readings) > 0) {
			which = append(which, i)
		}
	}
	// A key for the journal, and proof that two files are not one content.
	changed := make([]bool, len(s.files))
	bare := slices.DeleteFunc(slices.Clone(which), func(i int) bool { return s.files[i].Content != "" })
	cause, rest := s.pool.each(ctx, StageTexts, bare, false, func() (func(int), func()) {
		return func(i int) {
			u := &s.files[i]
			sum, err := utils.Digest(ctx, u.Path)
			if err != nil || !u.still() {
				changed[i] = true
				return
			}
			u.Content, u.Alone = sum, false
		}, func() {}
	})
	if len(rest) > 0 {
		s.untold[cause.String()] += len(rest)
	}
	seen := map[string]bool{}
	which = slices.DeleteFunc(which, func(i int) bool {
		c := s.files[i].Content
		if changed[i] {
			s.untold["changed or could not be read"]++
		}
		if c == "" || seen[c] {
			return true
		}
		seen[c] = true
		return false
	})

	most, room := relate.TextSize(stated.leave(int64(s.out.Memory.MB)<<20/s.shares()), len(which))
	room = min(room, stated.room())
	if room < len(which) {
		s.untold["limit on memory for texts"] += len(which) - room
		which = which[:room]
	}
	stated.divide(len(which))
	if most < textprint.MostPrints {
		scan.Sampled = most
	}
	recalled := make([]bool, len(s.files))
	fresh := slices.DeleteFunc(slices.Clone(which), func(i int) bool {
		u := &s.files[i]
		var t relate.Text
		if s.Journal == nil || !s.Journal.Recall("text|"+scheme+"|"+u.Content, &t) || t.Scheme != textprint.Scheme || t.Key != textprint.KeyID(key) || len(t.At) != len(t.Prints) {
			return false
		}
		scan.Reused++
		recalled[i] = true
		u.Text = &t
		t.Thin(most)
		return stated.recall(u)
	})
	cause, rest = s.pool.each(ctx, StageTexts, fresh, false, func() (func(int), func()) {
		reader := doctext.NewReader()
		return func(i int) {
			u := &s.files[i]
			t, facts, err := reader.Read(ctx, u.Path, limits, key, stated.key)
			if err != nil || !u.still() {
				changed[i] = true
				return
			}
			// What ran out of time may get further next time.
			if s.Journal != nil && u.Text == nil && t.Outcome != relate.Failed && !(t.Outcome == relate.Limited && strings.Contains(t.Why, "time")) && !noDocument(&t) {
				// A journal that cannot be written only costs a later run some time.
				_ = s.Journal.Keep("text|"+scheme+"|"+u.Content, t)
			}
			stated.take(u, facts, t.Outcome)
			if u.Text == nil {
				t.Thin(most)
				u.Text = &t
			}
		}, reader.Close
	})
	if len(rest) > 0 {
		s.untold[cause.String()] += len(rest)
	}
	unread := make([]bool, len(s.files)) // before this run
	for _, i := range fresh {
		unread[i] = !recalled[i]
		if changed[i] {
			why := "changed or could not be read"
			if ctx.Err() != nil {
				why = CauseCancelled.String()
			}
			s.untold[why]++
		}
	}

	for _, i := range which {
		u := &s.files[i]
		if u.Text == nil {
			continue
		}
		if k := readings[u.Content]; k != "" && u.Text.Words == 0 {
			if d, ok := s.recognised(k, u.Text); ok {
				t := textprint.Sign(d, key)
				t.Thin(most)
				u.Text = &t
				stated.recognised(u, d)
				scan.Recognised++
				continue
			}
		}
		if noDocument(u.Text) {
			u.Text = nil
			continue
		}
		if unread[i] {
			scan.Read++
		}
		if t := u.Text; t.Outcome != relate.Whole {
			scan.Gaps = append(scan.Gaps, relate.Gap{File: u.ID, Outcome: t.Outcome, Why: t.Why})
			if t.Outcome == relate.Limited || t.Outcome == relate.Failed {
				s.untold["not read completely"]++
			}
		}
	}
}

// noDocument is a file that nobody would expect to hold text.
func noDocument(t *relate.Text) bool { return t.Outcome == relate.Unsupported && t.Why == "" }

// recognised is the text that analyze recognised in a picture or a scan.
func (s *relater) recognised(k string, was *relate.Text) (textprint.Document, bool) {
	var found kept
	if !s.Journal.Recall(k, &found) || found.Reading == nil || found.Reading.Outcome != evidence.ReadText || len(found.Reading.Regions) == 0 {
		return textprint.Document{}, false
	}
	r := found.Reading
	regions := slices.Clone(r.Regions)
	slices.SortStableFunc(regions, func(a, b evidence.TextRegion) int {
		return cmp.Or(cmp.Compare(a.Page, b.Page), cmp.Compare(a.Order, b.Order))
	})
	d := textprint.Document{Format: was.Format, Class: textprint.Prose, Outcome: relate.Whole, Pages: max(1, r.Pages), Recognised: true}
	pages := map[int]bool{}
	for _, l := range regions {
		pages[l.Page] = true
		d.Blocks = append(d.Blocks, textprint.Block{Text: l.Text, Page: l.Page})
	}
	if len(pages) < r.Pages {
		d.Outcome, d.Why = relate.Partly, "only some pages were recognised"
	}
	return d, true
}

// mayHoldText looks at the first bytes, so that pictures, films and programs
// are neither read nor parsed.
func mayHoldText(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 512)
	n, _ := f.Read(b)
	b = b[:n]
	for _, known := range []string{"%PDF", "PK\x03\x04", "PK\x05\x06", "\xd0\xcf\x11\xe0", "\xff\xfe", "\xfe\xff"} {
		if bytes.HasPrefix(b, []byte(known)) {
			return true
		}
	}
	return n > 0 && !bytes.Contains(b, []byte{0}) && !bytes.HasPrefix(b, []byte("\xff\xd8\xff")) && !bytes.HasPrefix(b, []byte("ID3"))
}

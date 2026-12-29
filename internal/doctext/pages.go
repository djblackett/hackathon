package doctext

import (
	"cmp"
	"errors"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ledongthuc/pdf"

	"github.com/djblackett/bootdev-hackathon/internal/extractors"
)

var errLocked = errors.New("encrypted")

// line is one line of a page. y grows upwards and is 0 where it is unknown.
type line struct {
	text string
	y    float64
}

// pages adds the lines of all pages, without those that repeat at the top or
// the bottom of most pages and without page numbers. Other formats store those
// apart from the text or not at all.
func (s *sink) pages(all [][]line) error {
	const edge = 2 // lines looked at on each side
	if s.more {
		for _, lines := range all {
			var b strings.Builder
			for _, l := range lines {
				b.WriteString(l.text + "\n")
			}
			s.doc.PageTexts = append(s.doc.PageTexts, b.String())
		}
	}
	type place struct {
		page, line int
	}
	edges := make([][]place, 0, len(all))
	seen := map[string]int{}
	heights := map[string]float64{}
	level := map[string]bool{} // at the same height on two pages
	for p, lines := range all {
		var order []int
		for i, l := range lines {
			if strings.TrimSpace(l.text) != "" {
				order = append(order, i)
			}
		}
		// Drawing order is not always top to bottom.
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(lines[b].y, lines[a].y) })
		if len(order) > 2*edge {
			order = append(order[:edge:edge], order[len(order)-edge:]...)
		}
		var mine []place
		counted := map[string]bool{}
		for _, i := range order {
			mine = append(mine, place{p, i})
			if k := masked(lines[i].text); !counted[k] {
				counted[k] = true
				seen[k]++
				if y, ok := heights[k]; ok && lines[i].y != 0 && math.Abs(y-lines[i].y) < 1 {
					level[k] = true
				}
				heights[k] = lines[i].y
			}
		}
		edges = append(edges, mine)
	}
	drop := map[place]bool{}
	told := map[string]bool{}
	for p, mine := range edges {
		for _, at := range mine {
			text := all[p][at.line].text
			repeats := len(all) >= 3 && seen[masked(text)] >= max(3, (len(all)+1)/2) || len(all) == 2 && level[masked(text)]
			if !repeats && !pageNumber(text, p+1, len(all)) {
				continue
			}
			drop[at] = true
			if k := masked(text); repeats && !pageNumber(text, p+1, len(all)) && !told[k] && strings.IndexFunc(k, unicode.IsLetter) >= 0 {
				told[k] = true
				s.running(text)
			}
		}
	}
	for p, lines := range all {
		s.doc.Pages = p + 1
		for i, l := range lines {
			if drop[place{p, i}] {
				continue
			}
			if err := s.add(l.text, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// masked makes "Page 3" and "Page 4" equal.
func masked(s string) string {
	var b strings.Builder
	digits := false
	for _, r := range strings.ToLower(strings.Join(strings.Fields(s), " ")) {
		if unicode.IsDigit(r) {
			if !digits {
				b.WriteByte('#')
			}
			digits = true
			continue
		}
		digits = false
		b.WriteRune(r)
	}
	return b.String()
}

var pageLine = regexp.MustCompile(`(?i)^\W*(?:page|p\.|seite|página|pagina|pág\.)?\s*([0-9]{1,4})(?:\s*(?:/|of|von|de|sur|di)\s*([0-9]{1,4}))?\W*$`)

// pageNumber recognises the number of this very page and no other number.
func pageNumber(s string, page, pages int) bool {
	m := pageLine.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return false
	}
	n, _ := strconv.Atoi(m[1])
	if m[2] != "" {
		of, _ := strconv.Atoi(m[2])
		return n == page && of == pages
	}
	return n == page
}

func (s *sink) pdf(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	r, err := pdf.NewReader(f, st.Size())
	if errors.Is(err, pdf.ErrInvalidPassword) || err != nil && strings.Contains(err.Error(), "encrypt") {
		return errLocked
	}
	if err != nil {
		return err
	}
	if s.more {
		s.storedPDF(f, st.Size(), r)
	}
	n := r.NumPage()
	if n <= 0 {
		return errors.New("no pages")
	}
	var all [][]line
	var stop error
	pictures, failed := 0, 0
	left := s.left
	for i := 1; i <= n; i++ {
		if s.ctx.Err() != nil {
			stop = errTime
			break
		}
		if i > mostPages {
			stop = errFull
			break
		}
		lines, ok := pdfLines(r.Page(i))
		if !ok {
			failed++
		}
		letters := 0
		for _, l := range lines {
			letters += len(l.text)
		}
		if letters < 20 && extractors.PageHasPicture(r.Page(i)) {
			pictures++
		}
		all = append(all, lines)
		if left -= int64(letters); left < 0 {
			stop = errFull
			break
		}
	}
	if err := s.pages(all); err != nil {
		return err
	}
	s.doc.Pages = n
	switch {
	case stop != nil:
		return stop
	case failed > 0:
		return errors.New("damaged pages")
	case pictures > 0:
		s.partial(strconv.Itoa(pictures) + " of " + strconv.Itoa(n) + " pages are pictures without stored text")
	}
	return nil
}

// pdfLines puts the letters of a page together in the order in which they are
// drawn, which is the reading order for most programs.
func pdfLines(page pdf.Page) (out []line, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return assemble(withoutEnds(page.Content().Text, func() int { return operators(page) })), true
}

// withoutEnds drops the characters that the library adds after each operator
// that shows text. In fonts with two bytes for a letter they look like letters
// that cannot be read. When there are more of these than operators, letters are
// missing, and all are kept so that the text is not called complete.
func withoutEnds(letters []pdf.Text, ends func() int) []pdf.Text {
	const lost = string(unicode.ReplacementChar)
	single := func(i int) bool {
		return letters[i].S == lost && (i == 0 || letters[i-1].S != lost) && (i+1 == len(letters) || letters[i+1].S != lost)
	}
	n := 0
	for i := range letters {
		if single(i) {
			n++
		} else if letters[i].S == lost {
			return letters
		}
	}
	if n == 0 || n > ends() {
		return letters
	}
	out := make([]pdf.Text, 0, len(letters)-n)
	for _, g := range letters {
		if g.S != lost {
			out = append(out, g)
		}
	}
	return out
}

// operators counts the instructions of a page that show text in pieces.
func operators(page pdf.Page) (n int) {
	pdf.Interpret(page.V.Key("Contents"), func(s *pdf.Stack, op string) {
		if op == "TJ" {
			n++
		}
		for s.Len() > 0 {
			s.Pop()
		}
	})
	return n
}

func assemble(letters []pdf.Text) (out []line) {
	// Composite fonts come without widths. Some programs place each of their
	// letters, others only words and corrections between letters, so that most
	// letters seem to stand on one spot.
	type habit struct{ still, moved int }
	habits := map[string]*habit{}
	for i, g := range letters {
		if i == 0 || g.W != 0 || letters[i-1].W != 0 || g.Font != letters[i-1].Font || g.Y != letters[i-1].Y {
			continue
		}
		h := habits[g.Font]
		if h == nil {
			h = &habit{}
			habits[g.Font] = h
		}
		if g.X == letters[i-1].X {
			h.still++
		} else {
			h.moved++
		}
	}
	// width is what a letter takes up, and slack the gap that makes a space.
	width := func(g pdf.Text) (width, slack float64) {
		slack = math.Max(1, g.FontSize*.18)
		if h := habits[g.Font]; g.W == 0 && h != nil && h.moved > h.still {
			return g.FontSize, g.FontSize * .3 // letters are narrower than this
		}
		return g.W, slack
	}
	var b strings.Builder
	var first, prev pdf.Text
	flush := func() {
		if t := strings.Join(strings.Fields(b.String()), " "); t != "" {
			out = append(out, line{t, first.Y})
		}
		b.Reset()
	}
	for _, g := range letters {
		if v := g.X + g.Y + g.FontSize + g.W; math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		size := math.Max(prev.FontSize, 1)
		if b.Len() > 0 && (math.Abs(g.Y-prev.Y) > size*.5 || g.X < prev.X-size) {
			flush()
		}
		if b.Len() == 0 {
			first = g
		} else if w, slack := width(prev); g.X-prev.X-w > slack {
			b.WriteByte(' ')
		}
		b.WriteString(g.S)
		prev = g
	}
	flush()
	return out
}

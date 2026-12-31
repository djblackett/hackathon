package salvage

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func compose(c, mark rune) rune {
	r := []rune(norm.NFC.String(string(c) + string(mark)))
	if len(r) == 1 {
		return r[0]
	}
	return 0
}

type matrix [6]float64

func (a matrix) times(b matrix) matrix {
	return matrix{a[0]*b[0] + a[1]*b[2], a[0]*b[1] + a[1]*b[3], a[2]*b[0] + a[3]*b[2], a[2]*b[1] + a[3]*b[3], a[4]*b[0] + a[5]*b[2] + b[4], a[4]*b[1] + a[5]*b[3] + b[5]}
}

var upright = matrix{1, 0, 0, 1, 0, 0}

// piece is one line as it was written.
type piece struct {
	evidence.RecoveredText
	part *object
	font int
}

type state struct {
	ctm                                   matrix
	font                                  *font
	size, chars, words, leading, up, wide float64
}

// painter follows the operators of a page that place text.
type painter struct {
	d         *document
	state     state
	kept      []state
	tm, start matrix
	page      int
	old       bool
	forms     int // drawn so far

	part *object
	cut  bool

	line        strings.Builder
	first       piece
	x, y        float64 // the end of the last letter, along and across the line
	way         [2]float64
	accent      string // the last letter, which may be an accent for the next
	blank, lost int    // letters of the line without a meaning, and all of them
	out         []piece
}

const (
	maxForms = 400 // drawn for one page
	maxLines = 20_000
)

func (d *document) painter(page int, old bool) *painter {
	return &painter{d: d, page: page, old: old, state: state{ctm: upright, wide: 1, font: &lostFont}, tm: upright, start: upright}
}

// draw runs the operators of one stream. Resources may be nil if they are lost.
func (p *painter) draw(o *object, resources dict, depth int) {
	b, err := p.d.data(o)
	if len(b) == 0 {
		return
	}
	o.used = o.used || !p.old
	partBefore, cutBefore := p.part, p.cut
	p.part, p.cut = o, err != nil || !o.ended
	p.d.torn = p.d.torn || p.cut
	defer func() { p.flush(); p.part, p.cut = partBefore, cutBefore }()
	in := p.d.parser(b, 0)
	var args []any
	for in.i < len(b) && !p.d.over() && len(p.out) < maxLines {
		v, ok := in.next(0)
		if p.d.nodes < 0 {
			p.d.stop = "it holds too many values"
			return
		}
		if !ok {
			args = args[:0]
			continue
		}
		op, bare := v.(word)
		if !bare {
			if len(args) < 64 {
				args = append(args, v)
			}
			continue
		}
		if op == "ID" { // a picture inside the stream
			if n := inlineEnd(b[in.i:]); n >= 0 {
				in.i += n
			} else {
				in.i = len(b)
			}
		} else {
			p.do(op, args, resources, depth)
		}
		args = args[:0]
	}
}

func inlineEnd(b []byte) int {
	for i := 0; ; {
		n := bytes.Index(b[i:], []byte("EI"))
		if n < 0 {
			return -1
		}
		at := i + n
		if i = at + 2; at > 0 && space(b[at-1]) && (i == len(b) || space(b[i])) {
			return i
		}
	}
}

func numbers(args []any, n int) ([]float64, bool) {
	if len(args) < n {
		return nil, false
	}
	out := make([]float64, n)
	for i, v := range args[len(args)-n:] {
		f, ok := v.(float64)
		if !ok || math.Abs(f) > 1e9 {
			return nil, false
		}
		out[i] = f
	}
	return out, true
}

func (p *painter) do(op word, args []any, resources dict, depth int) {
	s := &p.state
	one := func(to *float64, scale float64) {
		if n, ok := numbers(args, 1); ok {
			*to = n[0] * scale
		}
	}
	str := func() text {
		if len(args) == 0 {
			return ""
		}
		t, _ := args[len(args)-1].(text)
		return t
	}
	move := func(x, y float64) {
		p.start = matrix{1, 0, 0, 1, x, y}.times(p.start)
		p.tm = p.start
	}
	switch op {
	case "q":
		if len(p.kept) < 256 {
			p.kept = append(p.kept, *s)
		}
	case "Q":
		if n := len(p.kept); n > 0 {
			*s, p.kept = p.kept[n-1], p.kept[:n-1]
		}
	case "cm":
		if n, ok := numbers(args, 6); ok {
			s.ctm = matrix(n).times(s.ctm)
		}
	case "BT":
		p.tm, p.start = upright, upright
	case "Tf":
		if len(args) >= 2 {
			n, _ := args[len(args)-2].(name)
			s.font = p.font(n, resources)
			one(&s.size, 1)
		}
	case "Tc":
		one(&s.chars, 1)
	case "Tw":
		one(&s.words, 1)
	case "Tz":
		one(&s.wide, .01)
	case "TL":
		one(&s.leading, 1)
	case "Ts":
		one(&s.up, 1)
	case "Td", "TD":
		if n, ok := numbers(args, 2); ok {
			if op == "TD" {
				s.leading = -n[1]
			}
			move(n[0], n[1])
		}
	case "Tm":
		if n, ok := numbers(args, 6); ok {
			p.tm, p.start = matrix(n), matrix(n)
		}
	case "T*":
		move(0, -s.leading)
	case "Tj":
		p.show(str())
	case "'":
		move(0, -s.leading)
		p.show(str())
	case "\"":
		if n, ok := numbers(args[:max(0, len(args)-1)], 2); ok {
			s.words, s.chars = n[0], n[1]
		}
		move(0, -s.leading)
		p.show(str())
	case "TJ":
		if len(args) == 0 {
			return
		}
		run, _ := args[len(args)-1].(list)
		for _, v := range run {
			switch v := v.(type) {
			case text:
				p.show(v)
			case float64:
				p.tm = matrix{1, 0, 0, 1, -v / 1000 * s.size * s.wide, 0}.times(p.tm)
			}
		}
	case "Do":
		if len(args) == 0 || resources == nil {
			return
		}
		n, _ := args[len(args)-1].(name)
		o := p.d.object(p.d.dictOf(resources["XObject"])[n])
		if o == nil || !o.stream {
			return
		}
		if !p.old && o.page == 0 {
			o.page = p.page
		}
		t := o.dict()
		if t["Subtype"] != name("Form") || depth >= 6 || p.forms >= maxForms {
			return
		}
		p.forms++
		was, stack := *s, p.kept
		p.kept = nil
		if m, ok := numbers(p.d.listOf(t["Matrix"]), 6); ok {
			s.ctm = matrix(m).times(s.ctm)
		}
		inner := p.d.dictOf(t["Resources"])
		if inner == nil {
			inner = resources
		}
		p.draw(o, inner, depth+1)
		*s, p.kept = was, stack
	}
}

// font looks a name up in the page's resources. If those are lost and all
// other pages give the name to one font, that font is assumed.
func (p *painter) font(n name, resources dict) *font {
	if v, ok := p.d.dictOf(resources["Font"])[n]; ok {
		return p.d.font(v)
	}
	if known := p.d.byName[n]; len(known) == 1 {
		f := *p.d.font(known[0])
		f.letters = evidence.LettersAssumed
		return &f
	}
	return &lostFont
}

func (p *painter) show(s text) {
	st := &p.state
	st.font.read(s, func(code int, says string, width float64) {
		at := matrix{1, 0, 0, 1, 0, st.up}.times(p.tm).times(st.ctm)
		advance := (width/1000*st.size + st.chars) * st.wide
		if code == ' ' && !st.font.wide {
			advance += st.words * st.wide
		}
		p.tm = matrix{1, 0, 0, 1, advance, 0}.times(p.tm)
		scale := math.Hypot(at[0], at[1])
		if scale == 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
			return
		}
		p.letter(says, at, scale, math.Abs(advance)*scale, math.Abs(st.size)*math.Hypot(at[2], at[3]))
	})
}

// letter adds one letter to the line, or begins a new line. The rules are
// those of the ordinary PDF reading, along the direction of the text.
func (p *painter) letter(says string, at matrix, scale, width, size float64) {
	way := [2]float64{at[0] / scale, at[1] / scale}
	x, y := at[4]*way[0]+at[5]*way[1], at[5]*way[0]-at[4]*way[1]
	same := p.line.Len() > 0 || p.lost > 0
	if same {
		gap := x - p.x
		if math.Abs(way[0]-p.way[0])+math.Abs(way[1]-p.way[1]) > .01 || math.Abs(y-p.y) > 1 || gap < -max(1, size) || gap > max(24, size*3) {
			p.flush()
			same = false
		} else if gap > size*.18 {
			p.line.WriteByte(' ')
		}
	}
	if !same {
		p.first = piece{RecoveredText: evidence.RecoveredText{Page: p.page, Size: math.Round(size*100) / 100, X: math.Round(at[4]*100) / 100, Y: math.Round(at[5]*100) / 100, Letters: evidence.LettersStated, Cut: p.cut, Old: p.old}, part: p.part, font: p.state.font.key}
	}
	if p.state.font.letters == evidence.LettersAssumed && says != "" {
		p.first.Letters, p.first.font = evidence.LettersAssumed, p.state.font.key
	}
	p.lost++
	if mark := floating[p.accent]; same && mark != 0 && x-p.x < -size*.2 && utf8.RuneCountInString(says) == 1 {
		if whole := compose([]rune(says)[0], mark); whole != 0 {
			before := p.line.String()
			p.line.Reset()
			p.line.WriteString(strings.TrimSuffix(before, p.accent))
			says = string(whole)
		}
	}
	p.accent = says
	if says == "" {
		p.blank++
		says = "\ufffd"
	}
	if p.line.Len() < 2048 {
		p.line.WriteString(says)
	}
	p.x, p.y, p.way = x+width, y, way
}

// floating accents take a place of their own. Older programs print one and then
// the letter over it.
var floating = map[string]rune{"\u00b4": 0x301, "`": 0x300, "\u02c6": 0x302, "^": 0x302, "\u00a8": 0x308, "\u02dc": 0x303, "~": 0x303, "\u02c7": 0x30c, "\u02d8": 0x306, "\u02da": 0x30a, "\u00b8": 0x327, "\u02d9": 0x307, "\u02dd": 0x30b}

// flush ends the line. A line in which more than a letter in ten is unknown
// says nothing reliable and is only counted.
func (p *painter) flush() {
	s := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, p.line.String())), " ")
	p.d.unread += p.blank
	p.d.read += p.lost - p.blank
	if s != "" && p.blank*10 <= p.lost {
		p.first.Text = strings.Join(strings.Fields(norm.NFKC.String(s)), " ")
		p.out = append(p.out, p.first)
		if !p.old {
			p.d.clear[p.page] += p.lost
		}
	} else if !p.old {
		p.d.clear[p.page] -= p.lost
	}
	p.line.Reset()
	p.blank, p.lost = 0, 0
}

// ---- pages

type placed struct {
	*object
	number int // 0 if unknown
}

// pages reads the text of all surviving pages, then that of streams which no
// page shows, then replaced versions.
func (d *document) pages(r *evidence.Recovered) {
	order, stated := d.order()
	noStart := slices.Contains(r.Lost, "beginning")
	switch {
	case len(order) == 0:
		d.limit("no page survives, so the order of the text is that in the file")
	case !stated:
		d.limit("the list of pages is lost, so their order is that in the file")
	}
	d.names()
	for _, p := range order {
		if noStart && !stated {
			p.number = 0 // the first page found need not be the first page
		}
		d.page(p.object, p.number, false)
	}
	for _, o := range d.all {
		if o.old && o.dict()["Type"] == name("Page") {
			d.page(o, 0, true)
		}
	}
	loose := false
	for _, o := range d.all {
		if d.over() || !o.stream || o.used || !d.mayShow(o) {
			continue
		}
		if slices.ContainsFunc(d.text, func(t piece) bool { return t.part == o }) {
			continue // a replaced page showed it
		}
		p := d.painter(0, o.old)
		p.draw(o, d.dictOf(o.dict()["Resources"]), 0)
		loose = loose || len(p.out) > 0 && !o.old
		d.keep(p)
	}
	if loose {
		d.limit("some text belongs to no surviving page. It may be from a lost page or from an earlier version")
	}
}

func (d *document) page(o *object, number int, old bool) {
	p := d.painter(number, old)
	resources := d.inherited(o)
	contents := d.get(o.dict()["Contents"])
	streams, _ := contents.(list)
	if streams == nil {
		streams = list{o.dict()["Contents"]}
	}
	for _, v := range streams[:min(len(streams), 4096)] {
		if s := d.object(v); s != nil && s.stream && !(old && s.used) {
			p.draw(s, resources, 0)
		}
	}
	d.clip(p, o)
	d.keep(p)
}

func (d *document) keep(p *painter) {
	for _, x := range p.out {
		if d.written += len(x.Text); d.written > d.work.limit.Text {
			d.limit(fmt.Sprintf("only the first %d KB of text are kept", d.work.limit.Text>>10))
			return
		}
		x.Part = x.part.id()
		d.text = append(d.text, x)
	}
}

// clip takes text that lies outside the visible part of a page away from it.
func (d *document) clip(p *painter, o *object) {
	left, low, right, high := math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)
	for _, key := range []name{"MediaBox", "CropBox"} { // readers show what lies in both
		if box, ok := numbers(d.listOf(d.attribute(o, key)), 4); ok {
			left, right = max(left, min(box[0], box[2])-1), min(right, max(box[0], box[2])+1)
			low, high = max(low, min(box[1], box[3])-1), min(high, max(box[1], box[3])+1)
		}
	}
	for i := range p.out {
		if x := &p.out[i]; x.Page > 0 && (x.X < left || x.X > right || x.Y < low || x.Y > high) {
			x.Page = 0
			d.limit("some text lies outside the visible part of its page")
		}
	}
}

func (d *document) inherited(o *object) dict { return d.dictOf(d.attribute(o, "Resources")) }

// attribute looks up what a page states itself or takes over from the list of
// pages above it.
func (d *document) attribute(o *object, key name) any {
	t := o.dict()
	for range deepest {
		if v := d.get(t[key]); v != nil {
			return v
		}
		if t = d.dictOf(t["Parent"]); t == nil {
			return nil
		}
	}
	return nil
}

// names collects which font each name stands for on the surviving pages.
func (d *document) names() {
	d.byName = map[name][]any{}
	for _, o := range d.all {
		t := o.dict()
		if t["Type"] != name("Page") && t["Subtype"] != name("Form") {
			continue
		}
		for n, v := range d.dictOf(d.dictOf(t["Resources"])["Font"]) {
			known := d.byName[n]
			if len(known) < 2 && !slices.ContainsFunc(known, func(x any) bool { a, ok1 := x.(ref); b, ok2 := v.(ref); return ok1 && ok2 && a == b || !ok1 && !ok2 }) {
				d.byName[n] = append(known, v)
			}
		}
	}
}

// mayShow picks streams that could be the content of a page.
func (d *document) mayShow(o *object) bool {
	t := o.dict()
	if t["Subtype"] != nil && t["Subtype"] != name("Form") || t["Type"] != nil && t["Type"] != name("XObject") {
		return false
	}
	for _, k := range []name{"Length1", "Length2", "FunctionType", "ShadingType", "PatternType", "N", "CMapName", "Width"} {
		if t[k] != nil {
			return false
		}
	}
	b, _ := d.data(o)
	return bytes.Contains(b, []byte("BT")) && (bytes.Contains(b, []byte("Tj")) || bytes.Contains(b, []byte("TJ")))
}

// order lists the current pages. stated means that the document's own list of
// pages survives and leads to all of them.
func (d *document) order() (out []placed, stated bool) {
	var pages, roots []*object
	place := map[*object]int{}
	var catalog *object
	for i, o := range d.all {
		place[o] = i
		if o.old {
			continue
		}
		switch t := o.dict(); t["Type"] {
		case name("Page"):
			pages = append(pages, o)
		case name("Pages"):
			if d.dictOf(t["Parent"]) == nil {
				roots = append(roots, o)
			}
		case name("Catalog"):
			catalog = o
		}
	}
	seen := map[*object]bool{}
	missing := false
	var walk func(v any, depth int, to *[]placed)
	number := 0
	walk = func(v any, depth int, to *[]placed) {
		o := d.object(v)
		if o == nil {
			missing = true
			number++
			return
		}
		if seen[o] || depth > deepest {
			return
		}
		seen[o] = true
		t := o.dict()
		if t["Type"] == name("Page") || t["Kids"] == nil {
			number++
			*to = append(*to, placed{o, number})
			return
		}
		for _, k := range d.listOf(t["Kids"]) {
			walk(k, depth+1, to)
		}
	}
	if catalog != nil {
		if root := d.object(catalog.dict()["Pages"]); root != nil {
			walk(catalog.dict()["Pages"], 0, &out)
			stated = len(out) > 0
		}
	}
	if missing && stated {
		d.limit("some pages are lost, so page numbers may be too low")
	}
	if !stated {
		// Parts of the list and single pages, each where its first page stands.
		var groups [][]placed
		for _, r := range roots {
			var g []placed
			for _, k := range d.listOf(r.dict()["Kids"]) {
				walk(k, 1, &g)
			}
			if len(g) > 0 {
				groups = append(groups, g)
			}
		}
		for _, p := range pages {
			if !seen[p] {
				groups = append(groups, []placed{{p, 0}})
			}
		}
		slices.SortStableFunc(groups, func(a, b []placed) int { return place[a[0].object] - place[b[0].object] })
		whole := len(groups) == 1 && len(roots) == 1 && len(groups[0]) > 0 && groups[0][0].number > 0
		for _, g := range groups {
			out = append(out, g...)
		}
		if !whole {
			// A file made for the web states its first page near the beginning.
			for _, o := range d.all[:min(len(d.all), 4)] {
				if n, ok := integer(o.dict()["O"]); ok && o.dict()["Linearized"] != nil {
					if i := slices.IndexFunc(out, func(p placed) bool { return p.num == n }); i > 0 {
						first := out[i]
						out = slices.Insert(slices.Delete(out, i, i+1), 0, first)
					}
				}
			}
			for i := range out {
				out[i].number = i + 1
			}
		}
		stated = whole
		return out, stated
	}
	for _, p := range pages {
		if !seen[p] {
			out = append(out, placed{p, 0}) // not in the list, so perhaps not in the document
		}
	}
	return out, stated
}

// ---- judging letters

var common = func() map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(`the of and to in is for with that on are this by be as at from was were or an it not have which has
 le la les de des du et en un une est pour que qui dans sur par au aux avec ce cette sont ou
 der die das und ist von den zu mit im dem ein eine für auf des sich nicht auch als wird bei
 el los las del y se con por para una como más su al lo no
 di il che per non sono con della delle dei nel alla
 o os da do dos das em um uma não com ao na no mais
 het een van op te zijn voor met niet aan
 och att som för den på av med till är
 na je se za od do ve že jsou w z nie jest i oraz`) {
		out[w] = true
	}
	return out
}()

func plainWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
}

// lines returns the text whose letters can be relied on. Text with assumed
// letters is judged font by font, because each font may number them its own way.
func (d *document) lines() (out []evidence.RecoveredText) {
	type sample struct{ words, common int }
	count := map[int]*sample{}
	known := map[string]bool{}
	for _, t := range d.text {
		words := plainWords(t.Text)
		if t.Letters == evidence.LettersStated {
			for _, w := range words {
				known[w] = true
			}
			continue
		}
		s := count[t.font]
		if s == nil {
			s = &sample{}
			count[t.font] = s
		}
		for _, w := range words {
			if s.words++; common[w] && utf8.RuneCountInString(w) > 1 {
				s.common++
			}
		}
	}
	sound := func(t piece) bool { s := count[t.font]; return s.words >= 20 && s.common*8 >= s.words }
	for _, t := range d.text {
		if t.Letters == evidence.LettersAssumed && sound(t) {
			for _, w := range plainWords(t.Text) {
				known[w] = true
			}
		}
	}
	for _, t := range d.text {
		if t.Letters == evidence.LettersAssumed && !sound(t) && (count[t.font].words >= 20 || !vouched(t.Text, known)) {
			d.unread += utf8.RuneCountInString(t.Text)
			d.read -= utf8.RuneCountInString(t.Text)
			if !t.Old {
				d.clear[t.Page] -= 2 * utf8.RuneCountInString(t.Text) // it was counted as read
			}
			continue
		}
		out = append(out, t.RecoveredText)
	}
	return out
}

// vouched accepts a short text in a font of its own if most of its words are
// also in text that is known to be right, or are common ones.
func vouched(s string, known map[string]bool) bool {
	n, good := 0, 0
	for _, w := range plainWords(s) {
		if utf8.RuneCountInString(w) < 2 {
			continue
		}
		if n++; known[w] || common[w] {
			good++
		}
	}
	return n > 0 && good*5 >= n*3
}

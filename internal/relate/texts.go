package relate

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"maps"
	"math"
	"slices"
	"strconv"
)

// TextVersion names the rules for equal and overlapping texts.
const TextVersion = "texts-1"

const (
	fewWords     = 20        // below that, texts are not compared
	telling      = 50        // words from which equal text is worth a reading
	mostSharing  = 20        // texts that may hold a fingerprint before it counts as common
	mostCompared = 32        // counterparts checked for one text
	mostPairs    = 1_000_000 // checked pairs kept, at about 100 bytes each
	mostListed   = 5         // closest counterparts of one text that are listed
	mostSets     = 300_000   // sets of texts that are followed to find passages
	mostTold     = 100_000   // relations of texts in a report, at about 800 bytes each
	fewHits      = 2         // common fingerprints that make a pair worth checking

	overlapShare = 0.30  // of either text, to call it an overlap
	withinShare  = 0.80  // of the shorter text, to say that the other holds it
	withinSize   = 0.80  // and how long it may be beside the other
	nearlyAll    = 0.98  // of both texts, for a conversion that kept nearly all
	allOfOne     = 0.995 // and of one of them, because an edit changes both
	manyHold     = 5     // texts from which a passage is told once instead of for each pair
	halfShare    = 0.50  // of both texts, to say more than that they overlap
	reviseShare  = 0.70  // of both texts, for a revision
	fewCommon    = 30    // words in common, for any of these
	passageWords = 40    // in one stretch, for a passage

	// Values at equal places decide between a revision and a filled-in form.
	otherValues = 0.25 // of them differ: a form
	sameValues  = 0.10 // at most this many differ: a revision
	fewValues   = 3

	familyShare  = 0.40 // of both texts, to join a family by common text
	familyKeys   = 4
	familyTries  = 4   // leaders kept for one key
	leastSampled = 12  // of each text, to compare them at all
	sureSampled  = 128 // of each text, for a share that is more than possible
)

const (
	SameText      Type = "same-text"      // equal words in equal order; mostly groups in Texts
	TextWithin    Type = "text-within"    // most of the text of one is in the other
	OverlapsText  Type = "overlaps-text"  // the texts have much in common
	SharesPassage Type = "shares-passage" // they have one stretch in common and little else
)

var textLimits = map[Type]string{
	SameText:      "Equal text does not mean equal pictures, layout, formatting or comments, and does not say which file came first. White space, line breaks, repeated page headers and counted list numbers were left out; with \"words\" also case, punctuation and hyphens inside words.",
	TextWithin:    "One text can be in another because it was cut off or taken from it, because it was an earlier draft of it, or because both quote a third.",
	OverlapsText:  "The measure counts equal sequences of four words. It says how much is equal, not why.",
	SharesPassage: "Quotations, standard clauses and notices stand in many unrelated documents.",
}

// TextOverlap measures what two texts have in common.
type TextOverlap struct {
	// From and To are the shares of each text's word sequences that the other
	// has too.
	From float64 `json:"from"`
	To   float64 `json:"to"`
	// Rare are the same shares without sequences that many texts here hold. They
	// are missing where there are no such sequences.
	Rare    *[2]float64 `json:"rare,omitempty"`
	Words   [2]int      `json:"words"` // of each text
	Common  int         `json:"common"`
	Longest int         `json:"longest"` // words of the longest equal stretch, roughly
	// Where and In say between which parts of each text nearly all of the common
	// text lies, as fractions of its length.
	Where     [2]float64 `json:"where"`
	In        [2]float64 `json:"in"`
	SameOrder bool       `json:"sameOrder"`
	// Equal and Differ count numbers, dates, ids and names that follow the same
	// words in both texts.
	Equal  int `json:"equalValues"`
	Differ int `json:"differentValues"`
	// Estimated is set when only a sample of the sequences was compared.
	Estimated bool `json:"estimated,omitempty"`
}

// TextGroup is a set of contents with the same text. Equality chains, so a
// group can have any size.
type TextGroup struct {
	ID        string   `json:"id"`
	Same      string   `json:"same"`  // characters or words
	Files     []string `json:"files"` // the first file of each content
	Words     int      `json:"words"`
	Formats   []string `json:"formats"`
	Strength  Strength `json:"strength"`
	Evidence  Evidence `json:"evidence"`
	Conflicts []string `json:"conflicts,omitempty"`
	Reading   *Reading `json:"reading,omitempty"`
}

// TemplateGroup is a set of texts that share most of their wording and differ
// in what is filled in. Each was compared with the first one. It never means
// that the documents belong together.
type TemplateGroup struct {
	ID    string   `json:"id"`
	Files []string `json:"files"`
	// Least and Most are the smallest and the largest share of a text that the
	// first text has too.
	Least   float64 `json:"least"`
	Most    float64 `json:"most"`
	Reading Reading `json:"reading"`
}

// PassageGroup is a stretch of text that many otherwise different texts hold,
// such as a notice. Each of the files was seen to hold it.
type PassageGroup struct {
	ID       string   `json:"id"`
	Files    []string `json:"files"`
	Words    int      `json:"words"` // roughly
	Strength Strength `json:"strength"`
	Evidence Evidence `json:"evidence"`
	Reading  Reading  `json:"reading"`
}

// TextSummary says what the comparison of texts covered.
type TextSummary struct {
	Compared  int             `json:"compared"`  // different texts
	Outcomes  map[Outcome]int `json:"outcomes"`  // of contents
	Same      int             `json:"same"`      // groups of equal text
	Templates int             `json:"templates"` // families
	Passages  int             `json:"passages"`  // in many texts
	// Common counts pairs that are not listed, because what they share is short
	// and stands in several other texts too.
	Common int `json:"common,omitempty"`
	// Further counts pairs that are not listed, because both texts have closer
	// counterparts that are. Unlisted counts those beyond the limit of a report.
	Further  int `json:"further,omitempty"`
	Unlisted int `json:"unlisted,omitempty"`
	Pairs    int `json:"pairs"` // checked in detail
	// Crowded counts texts that had more counterparts than were checked, and
	// that no family accounts for.
	Crowded int `json:"crowded,omitempty"`
}

const (
	// What one text costs while texts are compared: a fixed part, and for each
	// fingerprint its hash, its place, its share of the details and its index.
	textMemory  = 1000
	printMemory = 42
	mostPrints  = 2048 // what a signature holds at most
	leastPrints = 32
)

// TextSize divides a memory limit among texts. It returns how many fingerprints
// each may keep and how many texts can be compared, because beyond some number
// even small signatures do not fit.
func TextSize(limit int64, files int) (most, read int) {
	if files == 0 {
		return mostPrints, 0
	}
	if fit := int(limit / (textMemory + leastPrints*printMemory)); files > fit {
		return leastPrints, fit
	}
	return max(leastPrints, min(mostPrints, int(limit/int64(files)-textMemory)/printMemory)), files
}

// Thin lowers the size of a signature. What is left is what a smaller limit
// would have kept, so thinned signatures still agree with each other.
func (t *Text) Thin(most int) {
	if len(t.Prints) > most {
		for l := t.Level + 1; l < 64; l++ {
			if n := below(t.Prints, l); n <= most {
				t.Prints, t.At, t.Level = slices.Clone(t.Prints[:n]), slices.Clone(t.At[:n]), l
				break
			}
		}
	}
	if most /= 4; len(t.Details) > most {
		for l := t.DetailLevel + 1; l < 64; l++ {
			if n := slotsBelow(t.Details, l); n <= most {
				t.Details, t.DetailLevel = slices.Clone(t.Details[:n]), l
				break
			}
		}
	}
}

func below(ascending []uint64, level uint8) int {
	if level == 0 {
		return len(ascending)
	}
	n, _ := slices.BinarySearch(ascending, uint64(math.MaxUint64)>>level+1)
	return n
}

func slotsBelow(d []Detail, level uint8) int {
	if level == 0 {
		return len(d)
	}
	n, _ := slices.BinarySearchFunc(d, uint64(math.MaxUint64)>>level+1, func(d Detail, h uint64) int { return cmp.Compare(d.Slot, h) })
	return n
}

// complete text is all that the file stores, read without recognition.
func (t *Text) complete() bool { return t.Outcome == Whole && !t.Recognised }

// texter holds one comparison of texts. A node is one text, however many
// contents have it.
type texter struct {
	*engine
	nodes []int // content that stands for each text
	// spread says for each fingerprint of each node how many texts hold it: few,
	// manyHold or more, or more than mostSharing.
	spread [][]uint8
	held   map[string]*held
	pairs  map[[2]int32]likeness
	family []int // of each node, -1 for none
	groups []*family
	// members are the contents with the text of a node, by the node's own.
	members map[int][]int
	shown   map[int][]view // of each picture, see pictures
}

// likeness is a checked pair of nodes, the first one lower. It is kept for
// every pair, so it only holds what decides. common is 0 when the two have
// nothing to do with each other.
type likeness struct {
	a, b     int32
	from, to float32
	// The same shares without what more than mostSharing texts hold, or -1.
	rareFrom, rareTo float32
	common           int32 // words
	seen             int32 // sequences of the smaller sample
	rare             int32 // common words that at most mostSharing texts hold
	own              int32 // and those that fewer than manyHold do
	equal, differ    int32
	level            uint8
}

func (m *likeness) least() float64 { return float64(min(m.from, m.to)) }

// held is the text that exactly the same texts hold.
type held struct {
	nodes  []int32
	prints int
}

type family struct {
	leader      int
	members     []int
	least, most float64
	common      bool // found by text that many hold
}

func (e *engine) text(c int) *Text {
	for _, i := range e.contents[c].files {
		if t := e.files[i].Text; t != nil {
			return t
		}
	}
	return nil
}

func (e *engine) texts() {
	if !slices.ContainsFunc(e.files, func(f File) bool { return f.Text != nil }) {
		return
	}
	e.out.Limits = maps.Clone(e.out.Limits)
	maps.Copy(e.out.Limits, textLimits)
	s := &TextSummary{Outcomes: map[Outcome]int{}}
	e.out.Summary.Texts = s
	x := &texter{engine: e, pairs: map[[2]int32]likeness{}, members: map[int][]int{}}
	x.equal(s)
	s.Compared = len(x.nodes)
	x.family = slices.Repeat([]int{-1}, len(x.nodes))
	x.overlapping(s)
	if e.opt.Versions {
		x.pictures()
	}
	x.describe(s)
	if e.opt.Versions {
		x.versions()
	}
	s.Pairs = len(x.pairs)
}

// equal groups contents by their words and leaves one node for each text.
func (x *texter) equal(s *TextSummary) {
	scheme, by := "", map[string][]int{}
	var order []string
	for c := range x.contents {
		t := x.text(c)
		if t == nil {
			continue
		}
		if scheme == "" {
			scheme = t.Scheme + t.Key
		}
		switch {
		case t.Scheme+t.Key != scheme:
			x.out.Unread = append(x.out.Unread, Gap{File: x.first(c), Why: "its text signature was made by other rules or with another key"})
			continue
		case t.Same == "":
			s.Outcomes[t.Outcome]++
			continue
		case t.Words < fewWords:
			s.Outcomes[Short]++
			continue
		}
		s.Outcomes[t.Outcome]++
		if by[t.Same] == nil {
			order = append(order, t.Same)
		}
		by[t.Same] = append(by[t.Same], c)
	}
	for _, same := range order {
		var sure, others []int
		for _, c := range by[same] {
			if x.text(c).complete() {
				sure = append(sure, c)
			} else {
				others = append(others, c)
			}
		}
		if len(sure) > 1 {
			x.sameText(sure, s)
		}
		all := append(sure, others...)
		x.nodes = append(x.nodes, all[0])
		x.members[all[0]] = all
		for _, c := range all[max(1, len(sure)):] {
			why := "not all of the text could be read, and what was read is equal"
			if x.text(c).Recognised || x.text(all[0]).Recognised {
				why = "at least one text was recognised from a picture, and recognition makes errors"
			}
			x.relate(Relation{Type: SameText, Strength: Possible, Undirected: true, Limits: []string{why},
				Evidence: []Evidence{{What: "equal checksums of all words in order", Origin: Compared, At: "the text", By: TextVersion, Check: "keyed sha-256/128 of the words"}}}, c, all[0])
		}
	}
	// Texts keep the order of the files, whichever content stands for them.
	slices.Sort(x.nodes)
}

func (x *texter) sameText(which []int, s *TextSummary) {
	first := x.text(which[0])
	g := TextGroup{ID: "text-" + strconv.Itoa(len(x.out.Texts)+1), Same: "characters", Words: first.Words, Strength: Proven,
		Evidence: Evidence{Origin: Compared, At: "the text", By: TextVersion}}
	running := map[string]bool{}
	for _, c := range which {
		t := x.text(c)
		g.Files = append(g.Files, x.first(c))
		if t.Strict != first.Strict {
			g.Same = "words"
		}
		if !slices.Contains(g.Formats, t.Format) {
			g.Formats = append(g.Formats, t.Format)
		}
		if len(t.Running) > 0 {
			k := ""
			for _, h := range t.Running {
				k += strconv.FormatUint(h, 36) + " "
			}
			running[k] = true
		}
	}
	slices.Sort(g.Formats)
	g.Evidence.What, g.Evidence.Check = "equal checksums of all "+g.Same+" in order", "keyed sha-256/128 of the "+g.Same
	if len(running) > 1 {
		g.Conflicts = []string{"the lines repeated on every page, such as headers, differ"}
	}
	if len(g.Formats) > 1 && g.Words >= telling && len(g.Conflicts) == 0 {
		g.Reading = x.reading("converted", Possible, "the same text is stored in different formats, as after saving in another format")
	}
	x.out.Texts = append(x.out.Texts, g)
	s.Same++
}

func (e *engine) reading(what string, s Strength, because ...string) *Reading {
	if e.out.Summary.Readings == nil {
		e.out.Summary.Readings = map[Strength]int{}
	}
	e.out.Summary.Readings[s]++
	return &Reading{What: what, Strength: s, Because: because}
}

const (
	few = iota
	many
	common
)

// posting is a fingerprint, the node that has it, and where in its signature.
type posting struct {
	h     uint64
	n, at int32
}

// overlapping finds pairs worth checking through an index of fingerprints. One
// that many texts hold leads to no pair. It leads to a family instead, where
// each text is compared with few others.
func (x *texter) overlapping(s *TextSummary) {
	total := 0
	for _, c := range x.nodes {
		total += len(x.text(c).Prints)
	}
	index := make([]posting, 0, total)
	for n, c := range x.nodes {
		for i, h := range x.text(c).Prints {
			index = append(index, posting{h, int32(n), int32(i)})
		}
	}
	slices.SortFunc(index, func(a, b posting) int { return cmp.Or(cmp.Compare(a.h, b.h), cmp.Compare(a.n, b.n)) })
	if x.ctx.Err() != nil {
		return
	}
	x.held, x.spread = map[string]*held{}, make([][]uint8, len(x.nodes))
	every := make([]uint8, total)
	for n, c := range x.nodes {
		k := len(x.text(c).Prints)
		x.spread[n], every = every[:k:k], every[k:]
	}
	// runs lists for each node where the entries of its shared fingerprints begin.
	type run struct{ from, to int32 }
	var shared []run
	start := make([]int32, len(x.nodes)+1)
	for i := 0; i < len(index); {
		j := i + 1
		for j < len(index) && index[j].h == index[i].h {
			j++
		}
		if j-i >= manyHold {
			x.hold(index[i:j], s)
			class := uint8(many)
			if j-i > mostSharing {
				class = common
			}
			for _, p := range index[i:j] {
				x.spread[p.n][p.at] = class
			}
		}
		if n := j - i; n > 1 && n <= mostSharing {
			shared = append(shared, run{int32(i), int32(j)})
			for _, p := range index[i:j] {
				start[p.n+1]++
			}
		}
		i = j
	}
	for n := range x.nodes {
		start[n+1] += start[n]
	}
	of := make([]int32, start[len(x.nodes)])
	at := slices.Clone(start)
	for r, run := range shared {
		for _, p := range index[run.from:run.to] {
			of[at[p.n]] = int32(r)
			at[p.n]++
		}
	}
	hits := make([]int32, len(x.nodes))
	var met []int32
	for n := range x.nodes {
		if x.stopped(n) {
			return
		}
		met = met[:0]
		for _, r := range of[start[n]:start[n+1]] {
			for _, p := range index[shared[r].from:shared[r].to] {
				if p.n != int32(n) {
					if hits[p.n]++; hits[p.n] == 1 {
						met = append(met, p.n)
					}
				}
			}
		}
		slices.SortFunc(met, func(a, b int32) int { return cmp.Or(cmp.Compare(hits[b], hits[a]), cmp.Compare(a, b)) })
		for i, m := range met {
			if hits[m] < fewHits {
				break
			}
			if i >= mostCompared {
				if int(hits[m])<<x.text(x.nodes[n]).Level >= passageWords {
					s.Crowded++ // taken back below when a family explains it
					x.family[n] = -2
				}
				break
			}
			if len(x.pairs) >= mostPairs {
				s.Crowded++
				break
			}
			x.check(n, int(m))
		}
		for _, m := range met {
			hits[m] = 0
		}
	}
	x.families(s)
}

// hold counts a sequence for the set of texts that have it.
func (x *texter) hold(p []posting, s *TextSummary) {
	b := make([]byte, 0, 4*len(p))
	for _, q := range p {
		b = binary.LittleEndian.AppendUint32(b, uint32(q.n))
	}
	sum := sha256.Sum256(b) // a set can have many thousand members
	k := string(sum[:16])
	h := x.held[k]
	if h == nil {
		if len(x.held) >= mostSets {
			s.Unlisted++
			return
		}
		h = &held{}
		x.held[k] = h
	}
	if h.prints++; h.prints == 2 { // most sets come once
		for _, q := range p {
			h.nodes = append(h.nodes, q.n)
		}
	}
}

// passages tells a notice once, with all the texts that hold it. Texts of one
// family are left out, because a form is the same text in many documents.
func (x *texter) passages(s *TextSummary) {
	type found struct {
		*held
		level uint8
		words int
	}
	var all []found
	for _, h := range x.held {
		if h.prints < 2 {
			continue
		}
		f := found{held: h}
		apart := map[int]bool{}
		for i, n := range h.nodes {
			f.level = max(f.level, x.text(x.nodes[n]).Level)
			if g := x.family[n]; g >= 0 && len(x.groups[g].members) > 2 {
				apart[-g-1] = true
			} else {
				apart[i] = true
			}
		}
		if f.words = h.prints<<f.level + 3; f.words >= passageWords && len(apart) >= manyHold && (f.level == 0 || h.prints >= leastSampled/2) {
			all = append(all, f)
		}
	}
	slices.SortFunc(all, func(a, b found) int {
		return cmp.Or(cmp.Compare(len(b.nodes), len(a.nodes)), cmp.Compare(b.words, a.words), slices.Compare(a.nodes, b.nodes))
	})
	by := map[int32][]found{}
	for _, f := range all {
		// Signatures of long texts hold a sample, so the rest of a passage seems
		// to stand in the shorter texts only.
		if slices.ContainsFunc(by[f.nodes[0]], func(g found) bool { return g.level > f.level && within(f.nodes, g.nodes) }) {
			continue
		}
		for _, n := range f.nodes {
			by[n] = append(by[n], f)
		}
		g := PassageGroup{ID: "passage-" + strconv.Itoa(len(x.out.Passages)+1), Words: f.words, Strength: Proven,
			Evidence: Evidence{What: "the same 4-word sequences stand in each of these texts", Origin: Compared, At: "the text", By: TextVersion, Check: "all sequences by keyed 64-bit hashes"}}
		if f.level > 0 {
			if g.Strength = Likely; f.prints < leastSampled {
				g.Strength = Possible
			}
			g.Evidence.Check = "one in " + strconv.Itoa(1<<f.level) + " sequences by keyed 64-bit hashes"
		}
		for _, n := range f.nodes {
			g.Files = append(g.Files, x.first(x.nodes[n]))
			if x.text(x.nodes[n]).Recognised {
				g.Strength = Possible
			}
		}
		g.Reading = *x.reading("quotation", Possible, "a notice, a standard clause or a quotation stands in many unrelated documents")
		x.out.Passages = append(x.out.Passages, g)
		s.Passages++
	}
}

// within says that a sorted set is part of another.
func within(a, b []int32) bool {
	for _, n := range a {
		if _, ok := slices.BinarySearch(b, n); !ok {
			return false
		}
	}
	return true
}

// check compares two nodes once.
func (x *texter) check(a, b int) likeness {
	if a > b {
		a, b = b, a
	}
	k := [2]int32{int32(a), int32(b)}
	m, ok := x.pairs[k]
	if !ok {
		m = x.measure(a, b)
		x.pairs[k] = m
	}
	return m
}

func (x *texter) measure(a, b int) (m likeness) {
	s, t := x.text(x.nodes[a]), x.text(x.nodes[b])
	if (s.Class == "table") != (t.Class == "table") {
		return m
	}
	m = likeness{a: int32(a), b: int32(b), level: max(s.Level, t.Level), rareFrom: -1, rareTo: -1}
	p, q := s.Prints[:below(s.Prints, m.level)], t.Prints[:below(t.Prints, m.level)]
	if len(p) == 0 || len(q) == 0 || m.level > 0 && min(len(p), len(q)) < leastSampled {
		return m
	}
	c, d := x.spread[a], x.spread[b]
	both, rare, own, shared := 0, 0, 0, [2]int{}
	for i, j := 0, 0; i < len(p) || j < len(q); {
		switch {
		case j == len(q) || i < len(p) && p[i] < q[j]:
			if c[i] == common {
				shared[0]++
			}
			i++
		case i == len(p) || q[j] < p[i]:
			if d[j] == common {
				shared[1]++
			}
			j++
		default:
			both++
			switch c[i] {
			case common:
				shared[0]++
				shared[1]++
			case few:
				own++
				fallthrough
			default:
				rare++
			}
			i++
			j++
		}
	}
	m.seen = int32(min(len(p), len(q)))
	m.from, m.to = float32(both)/float32(len(p)), float32(both)/float32(len(q))
	m.common, m.rare, m.own = int32(both<<m.level), int32(rare<<m.level), int32(own<<m.level)
	if from, to := len(p)-shared[0], len(q)-shared[1]; shared[0]+shared[1] > 0 && from > 0 && to > 0 {
		m.rareFrom, m.rareTo = float32(rare)/float32(from), float32(rare)/float32(to)
	}
	if m.common > 0 {
		equal, differ := values(s, t)
		m.equal, m.differ = int32(equal), int32(differ)
	}
	return m
}

func round2(f float64) float64 { return math.Round(f*1000) / 1000 }

// values compares what follows equal words in both texts.
func values(s, t *Text) (equal, differ int) {
	level := max(s.DetailLevel, t.DetailLevel)
	p, q := s.Details[:slotsBelow(s.Details, level)], t.Details[:slotsBelow(t.Details, level)]
	for i, j := 0, 0; i < len(p) && j < len(q); {
		switch {
		case p[i].Slot < q[j].Slot:
			i++
		case q[j].Slot < p[i].Slot:
			j++
		default:
			slot, any := p[i].Slot, false
			from := j
			for ; i < len(p) && p[i].Slot == slot; i++ {
				for j = from; j < len(q) && q[j].Slot == slot; j++ {
					any = any || p[i].Value == q[j].Value
				}
			}
			if any {
				equal++
			} else {
				differ++
			}
		}
	}
	return equal, differ
}

// form says that values at equal places differ too often for one document.
func (m *likeness) form() bool {
	return m.differ >= fewValues && float64(m.differ) >= otherValues*float64(m.equal+m.differ) && m.least() >= overlapShare && m.common >= fewCommon
}

// revision says that hardly any do.
func (m *likeness) revision() bool {
	return float64(m.differ) <= sameValues*float64(m.equal+m.differ)
}

func (f *family) join(n int, m *likeness) {
	f.members = append(f.members, n)
	f.least, f.most = min(f.least, m.least()), max(f.most, float64(max(m.from, m.to)))
}

// families collects texts that share a template. A text joins only by being
// compared with the first member, so nothing is passed along.
func (x *texter) families(s *TextSummary) {
	crowded := map[int]bool{}
	for n, f := range x.family {
		if f == -2 {
			x.family[n], crowded[n] = -1, true
		}
	}
	begin := func(n int, common bool) int {
		x.groups = append(x.groups, &family{leader: n, members: []int{n}, least: 1, common: common})
		x.family[n] = len(x.groups) - 1
		return x.family[n]
	}
	// By text that many hold.
	leaders := map[uint64][]int{}
	for n, c := range x.nodes {
		if x.stopped(n) {
			return
		}
		prints := x.text(c).Prints
		var keys []uint64
		held := 0
		for i, h := range prints {
			if x.spread[n][i] == common {
				if held++; len(keys) < familyKeys {
					keys = append(keys, h)
				}
			}
		}
		if held < 10 || float64(held) < familyShare*float64(len(prints)) {
			continue
		}
		var best likeness
		to := -1
		for _, k := range keys {
			for _, l := range leaders[k] {
				if l == to {
					continue
				}
				if m := x.check(l, n); m.least() >= familyShare && m.least() > best.least() {
					best, to = m, l
				}
			}
		}
		if to >= 0 {
			x.family[n] = x.family[to]
			x.groups[x.family[to]].join(n, &best)
			continue
		}
		begin(n, true)
		for _, k := range keys {
			if len(leaders[k]) < familyTries {
				leaders[k] = append(leaders[k], n)
			}
		}
	}
	// By filled-in values, for families too small for that.
	for _, k := range x.sorted() {
		m := x.pairs[k]
		if !m.form() {
			continue
		}
		a, b := int(m.a), int(m.b)
		f, g := x.family[a], x.family[b]
		switch {
		case f < 0 && g < 0:
			f = begin(a, false)
			x.family[b] = f
			x.groups[f].join(b, &m)
		case f >= 0 && g >= 0:
		default:
			n := b
			if f < 0 {
				f, n = g, a
			}
			if l := x.check(x.groups[f].leader, n); l.least() >= overlapShare && l.common >= fewCommon && !l.revision() {
				x.family[n] = f
				x.groups[f].join(n, &l)
			}
		}
	}
	for n := range crowded {
		if f := x.family[n]; f >= 0 && len(x.groups[f].members) > 2 {
			s.Crowded--
		}
	}
}

func (x *texter) sorted() [][2]int32 {
	return slices.SortedFunc(maps.Keys(x.pairs), func(a, b [2]int32) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
}

// describe writes families of three and more as groups and every other pair
// that has enough in common as a relation.
func (x *texter) describe(s *TextSummary) {
	for _, f := range x.groups {
		if len(f.members) < 3 {
			continue
		}
		slices.Sort(f.members)
		g := TemplateGroup{ID: "template-" + strconv.Itoa(len(x.out.Templates)+1), Least: round2(f.least), Most: round2(f.most)}
		for _, n := range f.members {
			g.Files = append(g.Files, x.first(x.nodes[n]))
		}
		why := "numbers, dates or names differ at places where the wording is the same"
		if f.common {
			why = "more than " + strconv.Itoa(mostSharing) + " different texts hold the same wording"
		}
		g.Reading = *x.reading("same-template", Possible, why, "they need not belong together, and several versions of one document can look the same")
		x.out.Templates = append(x.out.Templates, g)
		s.Templates++
	}
	x.passages(s)
	x.list(s)
}

// list writes the pairs that have enough in common, for each text those with
// its closest counterparts.
func (x *texter) list(s *TextSummary) {
	type entry struct {
		pair         [2]int32
		share, other float32
	}
	var all []entry
	for _, k := range x.sorted() {
		m := x.pairs[k]
		if share, other, ok := x.worth(&m, s); ok {
			all = append(all, entry{k, float32(share), float32(other)})
		}
	}
	order := make([]int32, len(all))
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, b int32) int {
		return cmp.Or(cmp.Compare(all[b].other, all[a].other), cmp.Compare(all[b].share, all[a].share), cmp.Compare(a, b))
	})
	listed, keep, n := make([]uint8, len(x.nodes)), make([]bool, len(all)), 0
	for _, i := range order {
		a, b := all[i].pair[0], all[i].pair[1]
		switch {
		case listed[a] >= mostListed && listed[b] >= mostListed:
			s.Further++
			continue
		case n == mostTold:
			s.Unlisted++
			continue
		}
		listed[a], listed[b] = min(listed[a]+1, mostListed), min(listed[b]+1, mostListed)
		keep[i] = true
		n++
	}
	for i, k := range keep {
		if k {
			m := x.pairs[all[i].pair]
			share, other, _ := x.worth(&m, &TextSummary{})
			x.tell(&m, share, other)
		}
	}
}

// worth returns the larger and the smaller share of a pair, and whether there
// is anything to say about it.
func (x *texter) worth(m *likeness, s *TextSummary) (share, other float64, ok bool) {
	f := x.family[m.a]
	related := f >= 0 && f == x.family[m.b] && len(x.groups[f].members) > 2
	share, other = float64(max(m.from, m.to)), m.least()
	if related {
		// Only what goes beyond the template counts.
		if m.rareFrom < 0 && x.groups[f].common || m.form() || !m.revision() || m.rare < fewCommon/2 {
			return 0, 0, false
		}
		if m.rareFrom >= 0 {
			share, other = float64(max(m.rareFrom, m.rareTo)), float64(min(m.rareFrom, m.rareTo))
		}
		if other < reviseShare {
			return 0, 0, false
		}
	}
	if m.common < fewCommon || share < overlapShare && m.common < passageWords-3 {
		return 0, 0, false
	}
	if other < halfShare && m.own < fewCommon && !m.form() && (share < withinShare || m.own == 0) {
		s.Common++
		return 0, 0, false
	}
	return share, other, true
}

// tell writes the relation of a pair.
func (x *texter) tell(m *likeness, share, other float64) {
	s, t := x.text(x.nodes[m.a]), x.text(x.nodes[m.b])
	o := TextOverlap{From: round2(float64(m.from)), To: round2(float64(m.to)), Words: [2]int{s.Words, t.Words}, Common: int(m.common),
		Equal: int(m.equal), Differ: int(m.differ), Estimated: m.level > 0}
	if m.rareFrom >= 0 {
		o.Rare = &[2]float64{round2(float64(m.rareFrom)), round2(float64(m.rareTo))}
	}
	o.locate(s, t, m.level)
	shorter, longer := o.Words[0], o.Words[1]
	small := m.from
	flip := shorter > longer
	if flip {
		shorter, longer, small = longer, shorter, m.to
	}
	r := Relation{Type: OverlapsText, Undirected: true}
	table := s.Class == "table"
	switch {
	case float64(small) >= withinShare && float64(shorter) <= withinSize*float64(longer) && !m.form():
		r.Type, r.Undirected = TextWithin, false
		if !table {
			r.Reading = x.partOf(&o, flip)
		}
	case share >= overlapShare:
		switch {
		case m.form():
			r.Reading = x.reading("same-template", Possible, strconv.Itoa(o.Differ)+" of "+strconv.Itoa(o.Differ+o.Equal)+" numbers, dates or names differ at places where the wording is the same")
		case table:
		case other >= nearlyAll && share >= allOfOne && o.Differ == 0 && s.Format != t.Format && o.SameOrder:
			r.Reading = x.reading("converted", Possible, "nearly all of the text is the same, no value at the same place differs, and the formats differ", "the rest can come from how a format stores text, or from an edit")
		case other >= reviseShare && m.revision():
			r.Reading = x.reading("revised", Possible, "most of the wording is the same, and values at the same places hardly differ", "which of the two is the later one is not known", "two copies of one form with other free text can look the same")
		case other >= halfShare && m.revision():
			r.Reading = x.reading("unclear", Insufficient, "about half of the text is the same, which fits a heavily changed version as well as two documents with common parts")
		case other >= halfShare:
			r.Reading = x.reading("unclear", Insufficient, strconv.Itoa(o.Differ)+" of "+strconv.Itoa(o.Differ+o.Equal)+" values at the same places differ, which fits a revision as well as a form that was filled in twice")
		}
	case o.Longest >= passageWords:
		r.Type = SharesPassage
		if !table {
			r.Reading = x.reading("quotation", Possible, "one stretch is the same and the rest is not, as with a quotation or a standard clause")
		}
	default:
		return
	}
	what, check := "4-word sequences counted in both texts", "all sequences by keyed 64-bit hashes"
	r.Strength = Proven
	if o.Estimated {
		if r.Strength = Likely; m.seen < sureSampled {
			r.Strength = Possible
		}
		what, check = "4-word sequences counted in a sample of both texts, so the shares are estimates", "one in "+strconv.Itoa(1<<m.level)+" sequences by keyed 64-bit hashes"
	}
	if s.Recognised || t.Recognised {
		r.Strength = Possible
		r.Limits = append(r.Limits, "text recognised from a picture holds errors, so the texts may have more in common")
	}
	if s.Outcome != Whole || t.Outcome != Whole {
		r.Limits = append(r.Limits, "not all of the text could be read, so the shares are of what was read")
	}
	if !o.SameOrder {
		r.Limits = append(r.Limits, "the common text stands in another order")
	}
	r.Evidence = []Evidence{{What: what, Origin: Compared, At: "the text", By: TextVersion, Check: check}}
	if x.opt.Versions && s.Class != "table" && t.Class != "table" {
		x.refine(&r, m, &o)
	}
	from, to := x.nodes[m.a], x.nodes[m.b]
	if !r.Undirected && flip {
		from, to = to, from
		o.From, o.To, o.Where, o.In = o.To, o.From, o.In, o.Where
		o.Words[0], o.Words[1] = o.Words[1], o.Words[0]
		if o.Rare != nil {
			o.Rare = &[2]float64{o.Rare[1], o.Rare[0]}
		}
	}
	r.Text = &o
	x.relate(r, from, to)
}

func (x *texter) partOf(m *TextOverlap, flip bool) *Reading {
	in := m.In
	if flip {
		in = m.Where
	}
	where := "it is spread over the longer text"
	size := float64(min(m.Words[0], m.Words[1])) / float64(max(m.Words[0], m.Words[1]))
	if in[1]-in[0] <= 1.5*size+.05 {
		where = "it lies in one stretch of the longer text"
		if in[0] < .02 {
			where = "it is the beginning of the longer text"
		}
	}
	return x.reading("part-of", Possible, where, "it may be a part, an earlier draft, or a text that was cut off, which the words do not tell")
}

// locate finds where the common text stands. Positions are rough: 65,536 steps
// over each text.
func (m *TextOverlap) locate(s, t *Text, level uint8) {
	p, q := s.Prints[:below(s.Prints, level)], t.Prints[:below(t.Prints, level)]
	type spot struct {
		at, in uint16
		both   bool
	}
	spots := make([]spot, len(p))
	for i, j := 0, 0; i < len(p); i++ {
		for j < len(q) && q[j] < p[i] {
			j++
		}
		spots[i].at = s.At[i]
		if j < len(q) && q[j] == p[i] {
			spots[i].in, spots[i].both = t.At[j], true
		}
	}
	slices.SortFunc(spots, func(a, b spot) int { return cmp.Compare(a.at, b.at) })
	var at, in, tails []uint16
	var begin, last uint16
	run, longest := 0, 0
	words := func(n uint16) int { return int(n) * m.Words[0] >> 16 }
	for _, k := range spots {
		if !k.both {
			run = 0
			continue
		}
		if run == 0 {
			begin = k.at
		}
		run++
		last = k.at
		longest = max(longest, words(last-begin)+4)
		at, in = append(at, k.at), append(in, k.in)
		// The longest part in the same order.
		if i, _ := slices.BinarySearch(tails, k.in); i == len(tails) {
			tails = append(tails, k.in)
		} else {
			tails[i] = k.in
		}
	}
	slices.Sort(in)
	span := func(v []uint16) [2]float64 {
		trim := len(v) / 20
		return [2]float64{round2(float64(v[trim]) / 65536), round2(float64(v[len(v)-1-trim]) / 65536)}
	}
	m.Where, m.In = span(at), span(in)
	m.SameOrder = 10*len(tails) >= 9*len(at)
	m.Longest = longest
}

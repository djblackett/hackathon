package relate

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
)

// VersionsVersion names the rules for versions, their order, and pages and
// pictures of documents.
const VersionsVersion = "versions-1"

const (
	mostOrdered = 64  // members of a family that are put in order
	movedWords  = 8   // in one stretch, to call it moved
	movedInPDF  = 40  // the same where a PDF is involved, which stores tables in its own order
	pictureText = 0.5 // of the words of a picture that a document has to hold
	pictureLead = 0.15
	pictureOwn  = 20 // words that few other texts here hold
	pagesHeld   = 5  // documents that may hold a page before it says nothing
)

const (
	PagesOf Type = "pages-of" // every page of one is, word by word, a page of the other
)

var versionLimits = map[Type]string{
	PagesOf: "Equal pages do not say that they were taken out of this file. Both can come from a third.",
}

// Family is a set of documents that seem to be versions of one another. Each
// was compared with the first one, so nothing is passed along.
type Family struct {
	ID    string   `json:"id"`
	Files []string `json:"files"`
	// Order says how far the documents themselves settle which came first:
	// complete, partial or none.
	Order string `json:"order"`
	// Steps leave out what follows from others that are listed.
	Steps []Step `json:"steps,omitempty"`
	// Ordered of the Pairs have statements of their own about their order. Two
	// formats of one version are no pair.
	Ordered   int      `json:"ordered"`
	Pairs     int      `json:"pairs"`
	Conflicts []string `json:"conflicts,omitempty"`
	Reading   Reading  `json:"reading"`
	// Stated is what members say about their own version, on request.
	Stated []StatedVersion `json:"stated,omitempty"`
}

// StatedVersion is the version or date that a document gives for itself. It is
// missing for one that states two, and for one with possibly sensitive numbers.
type StatedVersion struct {
	File    string `json:"file"`
	Version string `json:"version,omitempty"` // such as "version 3.2" or "revision C"
	Date    string `json:"date,omitempty"`    // of issue or revision, such as 2024-03-05
}

// stated reads the version of a document from its facts.
func stated(file string, f *Facts) (v StatedVersion, ok bool) {
	if f == nil || f.Withheld {
		return v, false
	}
	v.File = file
	if len(f.Versions) > 0 && !slices.ContainsFunc(f.Versions, func(s Stamp) bool { return s.String() != f.Versions[0].String() }) {
		v.Version = f.Versions[0].String()
	}
	if len(f.Dates) > 0 && !slices.ContainsFunc(f.Dates, func(d Day) bool { return d.String() != f.Dates[0].String() }) {
		v.Date = f.Dates[0].String()
	}
	return v, v.Version != "" || v.Date != ""
}

// Step says that one document is an earlier version than another.
type Step struct {
	Earlier string   `json:"earlier"`
	Later   string   `json:"later"`
	Because []string `json:"because"`
}

// VersionSummary counts.
type VersionSummary struct {
	Families int            `json:"families"`
	Orders   map[string]int `json:"orders,omitempty"`
	// Contradictory counts families in which statements exclude each other.
	Contradictory int `json:"contradictory,omitempty"`
	// Large counts families with too many members to be put in order.
	Large int `json:"large,omitempty"`
	// CommonPages counts pages that so many documents hold that they were not
	// followed.
	CommonPages int `json:"commonPages,omitempty"`
}

func (e *engine) facts(c int) *Facts {
	for _, i := range e.contents[c].files {
		if f := e.files[i].Facts; f != nil {
			return f
		}
	}
	return nil
}

type verdict uint8

const (
	noVerdict verdict = iota
	converted
	version
	otherDocument
	partOnly
	editOrFormat
)

// ownIDs compares the ids that two documents state as their own.
func ownIDs(f, g *Facts) (same, differ bool) {
	if f.Rivals || g.Rivals {
		return false, false
	}
	for _, a := range f.IDs {
		for _, b := range g.IDs {
			if b.Role != Own {
				break // they come first
			}
			if a.Role == Own && a.Type == b.Type {
				if a.Value == b.Value {
					same = same || f.Issuer == 0 || g.Issuer == 0 || f.Issuer == g.Issuer
				} else {
					differ = true
				}
			}
		}
		if a.Role != Own {
			break
		}
	}
	return same && !differ, differ
}

// otherStamp says that two documents state different versions.
func otherStamp(f, g *Facts) bool {
	for _, a := range f.Versions {
		for _, b := range g.Versions {
			if a.comparable(b) && a.compare(b) != 0 {
				return true
			}
		}
	}
	return false
}

// explained counts stated versions and dates that differ.
func explained(f, g *Facts) (n int32) {
	for _, a := range f.Versions {
		for _, b := range g.Versions {
			if a.comparable(b) && a.compare(b) != 0 {
				n++
			}
		}
	}
	for _, a := range f.Dates {
		for _, b := range g.Dates {
			if a.Label == b.Label && a.compare(b) != 0 {
				n += 3 // day, month and year are values of their own
			}
		}
	}
	return n
}

// sameLetters says that two texts have the same letters and numbers, whatever
// their order. One of them may have more numbers of one digit, because some
// formats store the numbers of lists.
func sameLetters(f, g *Facts) bool {
	if !f.Whole || !g.Whole || f.Recognised || g.Recognised || f.Numbers != g.Numbers {
		return false
	}
	if !slices.ContainsFunc(f.Letters, func(l uint64) bool { return slices.Contains(g.Letters, l) }) {
		return false
	}
	less, more := false, false
	for i := range f.Small {
		less, more = less || f.Small[i] < g.Small[i], more || f.Small[i] > g.Small[i]
	}
	return !less || !more
}

// pair compares two documents by everything that is known about them.
func (x *texter) pair(m *likeness) (v verdict, because []string) {
	s, t := x.text(x.nodes[m.a]), x.text(x.nodes[m.b])
	if m.common < fewCommon || s.Recognised || t.Recognised || s.Class == "table" || t.Class == "table" {
		return noVerdict, nil
	}
	f, g := x.facts(x.nodes[m.a]), x.facts(x.nodes[m.b])
	if f == nil || g == nil || !f.Comparable(g) {
		f, g = &Facts{}, &Facts{}
	}
	same, differ := ownIDs(f, g)
	stamps := otherStamp(f, g)
	// A new version number or date is what a revision changes, and no sign of a
	// form that was filled in twice.
	known := *m
	known.differ = max(0, m.differ-explained(f, g))
	least, most := m.least(), float64(max(m.from, m.to))
	size := float64(min(s.Words, t.Words)) / float64(max(s.Words, t.Words))
	enough := least >= halfShare || same && least >= overlapShare
	if enough && (declares(f, g) || declares(g, f)) {
		return version, []string{"one says that it replaces the other"}
	}
	if differ {
		return otherDocument, []string{"each states another id as its own"}
	}
	if stamps && enough && !known.form() {
		return version, []string{"they state different versions"}
	}
	if same && enough {
		if s.Format != t.Format && sameLetters(f, g) && !x.moved(m) {
			return converted, sameLetterReason
		}
		return version, []string{"both state the same id as their own"}
	}
	if least >= reviseShare && sameLetters(f, g) {
		if x.moved(m) {
			return version, []string{"all letters and numbers are the same, and a longer passage stands in another place"}
		}
		if s.Format != t.Format {
			return converted, sameLetterReason
		}
	}
	small := float64(m.from)
	if s.Words > t.Words {
		small = float64(m.to)
	}
	switch {
	case small >= withinShare && size <= withinSize && !known.form():
		return partOnly, nil
	case most < overlapShare || known.form():
		return noVerdict, nil
	case least >= nearlyAll && most >= allOfOne && m.differ == 0 && s.Format != t.Format:
		if x.sameOrder(m) {
			return editOrFormat, []string{"nearly all of the text is the same, and the formats differ", "the few letters that differ can come from how a format stores text, or from an edit"}
		}
	}
	if least >= reviseShare && known.revision() {
		return version, []string{"most of the wording is the same, and values at the same places hardly differ"}
	}
	return noVerdict, nil
}

var sameLetterReason = []string{"all letters and all numbers of both texts are the same, and only word breaks, list numbers or the order of short pieces differ", "the formats differ, and a format can store a text that way; so can someone who moved a short piece"}

// spot is a sequence that two texts share, with its place in each.
type spot struct{ at, in int }

func (x *texter) spots(m *likeness) (out []spot) {
	s, t := x.text(x.nodes[m.a]), x.text(x.nodes[m.b])
	p, q := s.Prints[:below(s.Prints, m.level)], t.Prints[:below(t.Prints, m.level)]
	for i, j := 0, 0; i < len(p) && j < len(q); {
		switch {
		case p[i] < q[j]:
			i++
		case q[j] < p[i]:
			j++
		default:
			out = append(out, spot{int(s.At[i]) * s.Words >> 16, int(t.At[j]) * t.Words >> 16})
			i++
			j++
		}
	}
	slices.SortFunc(out, func(a, b spot) int { return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.in, b.in)) })
	return out
}

func (x *texter) sameOrder(m *likeness) bool {
	all := x.spots(m)
	var tails []int
	for _, k := range all {
		if i, _ := slices.BinarySearch(tails, k.in); i == len(tails) {
			tails = append(tails, k.in)
		} else {
			tails[i] = k.in
		}
	}
	return 10*len(tails) >= 9*len(all)
}

// moved looks for stretches that stand in another order. A PDF keeps the order
// in which a page was drawn, so short ones mean nothing there.
func (x *texter) moved(m *likeness) bool {
	least := movedWords
	if x.text(x.nodes[m.a]).Format == "pdf" || x.text(x.nodes[m.b]).Format == "pdf" {
		least = movedInPDF
	}
	slack := 6 << m.level
	var last, begin spot
	most := -1
	long := func() bool {
		if last.at-begin.at+4 < least {
			return false
		}
		if begin.in < most {
			return true
		}
		most = begin.in
		return false
	}
	for i, k := range x.spots(m) {
		if i > 0 {
			d := (k.in - last.in) - (k.at - last.at)
			if max(d, -d) <= slack {
				last = k
				continue
			}
			if long() {
				return true
			}
		}
		begin, last = k, k
	}
	return long()
}

// refine replaces the reading of a pair by one that uses what the documents
// state. The measured shares stay as they are.
func (x *texter) refine(r *Relation, m *likeness, o *TextOverlap) {
	set := func(what string, s Strength, because ...string) {
		if r.Reading != nil {
			n := x.out.Summary.Readings
			if n[r.Reading.Strength]--; n[r.Reading.Strength] == 0 {
				delete(n, r.Reading.Strength)
			}
		}
		r.Reading = x.reading(what, s, because...)
	}
	s, t := x.text(x.nodes[m.a]), x.text(x.nodes[m.b])
	if s.Recognised != t.Recognised {
		picture, document, share := int(m.a), int(m.b), float64(m.from)
		if t.Recognised {
			picture, document, share = document, picture, float64(m.to)
		}
		if share < pictureText {
			return
		}
		switch views := x.shown[picture]; {
		case len(views) > 1 && float64(views[1].share) >= float64(views[0].share)-pictureLead:
			set("unclear", Insufficient, "several documents hold the text of this picture about equally well")
		case len(views) == 0 || views[0].node != document:
		case views[0].own < pictureOwn:
			set("unclear", Insufficient, "the text they share stands in many documents, as with a form")
		default:
			set("picture-of", Possible, strconv.Itoa(int(100*share))+" % of the recognised text stands in this document, and in no other nearly as much", "the picture may show another copy or version that is not here")
		}
		return
	}
	switch v, because := x.pair(m); v {
	case converted:
		set("converted", Possible, because...)
	case version:
		set("revised", Possible, append(because, "what they state about their order stands with the family")...)
	case editOrFormat:
		set("unclear", Insufficient, because...)
	case otherDocument:
		set("other-document", Possible, append(because, "so they are two documents, however much of the text is the same")...)
	}
}

// view is one document that holds text of a picture.
type view struct {
	node  int
	share float32
	own   int32
}

// pictures lists for each recognised text the documents that hold most of it.
func (x *texter) pictures() {
	x.shown = map[int][]view{}
	for _, m := range x.pairs {
		a, b := int(m.a), int(m.b)
		s, t := x.text(x.nodes[a]).Recognised, x.text(x.nodes[b]).Recognised
		switch {
		case s && !t:
			x.shown[a] = append(x.shown[a], view{b, m.from, m.own})
		case t && !s:
			x.shown[b] = append(x.shown[b], view{a, m.to, m.own})
		}
	}
	for _, v := range x.shown {
		slices.SortFunc(v, func(a, b view) int { return cmp.Or(cmp.Compare(b.share, a.share), cmp.Compare(a.node, b.node)) })
	}
}

// versions collects families. A text joins one by being compared with its first
// member, or none.
func (x *texter) versions() {
	s := &VersionSummary{Orders: map[string]int{}}
	x.out.Summary.Versions = s
	near := make([][]int32, len(x.nodes))
	for _, k := range x.sorted() {
		m := x.pairs[k]
		if v, _ := x.pair(&m); v == version || v == converted {
			near[k[1]] = append(near[k[1]], k[0])
		}
	}
	family := slices.Repeat([]int{-1}, len(x.nodes))
	var all [][]int
	for n := range x.nodes {
		if x.stopped(n) {
			return
		}
		best, to, tried := -1.0, -1, map[int]bool{}
		for _, o := range near[n] {
			f := family[o]
			if f < 0 {
				f = len(all)
				all = append(all, []int{int(o)})
				family[o] = f
			}
			if tried[f] || len(tried) >= familyTries {
				continue
			}
			tried[f] = true
			m := x.check(all[f][0], n)
			switch v, _ := x.pair(&m); v {
			case converted:
				if _, second := x.alias[x.nodes[all[f][0]]]; !second {
					x.alias[x.nodes[n]] = x.nodes[all[f][0]]
				}
				fallthrough
			case version:
				if m.least() > best {
					best, to = m.least(), f
				}
			}
		}
		if to >= 0 {
			family[n] = to
			all[to] = append(all[to], n)
		}
	}
	for _, f := range all {
		if len(f) > 1 {
			x.describeFamily(f, s)
		}
	}
	x.out.Summary.Versions.Families = len(x.out.Families)
}

type signal struct {
	what   string
	dir    int // -1: the first is earlier
	strong bool
}

// declares says that f states that it replaces g.
func declares(f, g *Facts) bool {
	for _, a := range f.IDs {
		if a.Role == Refers && (a.Verb == Replaces) && owns(g, a) {
			return true
		}
	}
	for _, a := range g.IDs {
		if a.Role == Refers && a.Verb == ReplacedBy && owns(f, a) {
			return true
		}
	}
	for _, a := range f.Replaces {
		for _, b := range g.Versions {
			if a.Class == b.Class && a.comparable(b) && a.compare(b) == 0 {
				return true
			}
		}
	}
	return false
}

func owns(g *Facts, id StatedID) bool {
	return slices.ContainsFunc(g.IDs, func(b StatedID) bool { return b.Role == Own && b.Type == id.Type && b.Value == id.Value })
}

// within says that a sorted set is a real part of another.
func partOf[T cmp.Ordered](a, b []T) bool {
	if len(a) == 0 || len(a) >= len(b) {
		return false
	}
	for _, v := range a {
		if _, ok := slices.BinarySearch(b, v); !ok {
			return false
		}
	}
	return true
}

func historyWithin(a, b []Stamp) bool {
	if len(a) == 0 || len(a) >= len(b) {
		return false
	}
	for _, s := range a {
		if !slices.ContainsFunc(b, func(t Stamp) bool { return s.comparable(t) && s.compare(t) == 0 }) {
			return false
		}
	}
	return true
}

// signals lists what two documents say about which of them came first. Times
// of the file system, names, and the amount of text are no signals.
func (x *texter) signals(a, b int) (out []signal) {
	add := func(what string, dir int, strong bool) {
		if dir != 0 {
			out = append(out, signal{what, dir, strong})
		}
	}
	either := func(what string, first, second bool, strong bool) {
		if first != second {
			add(what, map[bool]int{true: -1, false: 1}[first], strong)
		}
	}
	// What a file stores counts for each file with this text.
	earlier, sessions := [2]bool{}, [2]bool{}
	for _, c := range x.members[x.nodes[a]] {
		for _, d := range x.members[x.nodes[b]] {
			f, g := x.facts(c), x.facts(d)
			if f == nil || g == nil || !f.Comparable(g) {
				continue
			}
			earlier[0] = earlier[0] || slices.Contains(g.Earlier, x.files[x.contents[c].files[0]].Content)
			earlier[1] = earlier[1] || slices.Contains(f.Earlier, x.files[x.contents[d].files[0]].Content)
			sessions[0] = sessions[0] || partOf(f.Marks, g.Marks)
			sessions[1] = sessions[1] || partOf(g.Marks, f.Marks)
		}
	}
	either("one file is an exact earlier state of the other, which was saved on top of it", earlier[0], earlier[1], true)
	either("one file has all editing sessions of the other and more", sessions[0], sessions[1], true)
	f, g := x.facts(x.nodes[a]), x.facts(x.nodes[b])
	if f == nil || g == nil || !f.Comparable(g) {
		return out
	}
	either("one says that it replaces the other", declares(g, f), declares(f, g), true)
	for _, s := range f.Versions {
		for _, t := range g.Versions {
			if s.comparable(t) {
				add("the stated "+s.Class+" is a higher one", s.compare(t), true)
			}
		}
	}
	either("its table of versions goes on where that of the other ends", historyWithin(f.History, g.History), historyWithin(g.History, f.History), true)
	for _, d := range f.Dates {
		for _, e := range g.Dates {
			if d.Label == e.Label {
				add("the stated date is a later one", d.compare(e), false)
			}
		}
	}
	if f.Status != 0 && g.Status != 0 {
		add("one calls itself a draft and the other a later state", cmp.Compare(f.Status, g.Status), false)
	}
	if n := cmp.Compare(f.Edits, g.Edits); f.Edits > 0 && g.Edits > 0 && f.Saved > 0 && g.Saved > 0 && n == cmp.Compare(f.Saved, g.Saved) {
		add("it was saved more often and later, as the files say", n, false)
	}
	return out
}

// decide weighs signals. Any contradiction leaves the pair without an order.
func decide(all []signal) (dir int, against bool) {
	weight, sum := 0, 0
	for _, s := range all {
		sum += s.dir
		if weight++; s.strong {
			weight++
		}
	}
	if max(sum, -sum) != len(all) {
		return 0, true
	}
	if weight < 2 {
		return 0, false
	}
	return cmp.Compare(sum, 0), false
}

func (x *texter) describeFamily(f []int, s *VersionSummary) {
	name := func(i int) string { return x.first(x.nodes[f[i]]) }
	out := Family{ID: "versions-" + strconv.Itoa(len(x.out.Families)+1), Order: "none"}
	for i, n := range f {
		out.Files = append(out.Files, name(i))
		x.kin[x.nodes[n]] = len(x.out.Families) + 1
		if x.opt.Stated {
			if v, ok := stated(name(i), x.facts(x.nodes[n])); ok {
				out.Stated = append(out.Stated, v)
			}
		}
	}
	if len(f) > mostOrdered {
		s.Large++
	} else {
		// after[i] has a bit for each member that is later than i.
		var direct, after [mostOrdered]uint64
		why := map[[2]int][]string{}
		contradict, apart := 0, 0
		for i := range f {
			for j := i + 1; j < len(f); j++ {
				a, b := x.facts(x.nodes[f[i]]), x.facts(x.nodes[f[j]])
				if a != nil && b != nil && a.Comparable(b) {
					if sameLetters(a, b) && !otherStamp(a, b) {
						continue // one version in two formats
					}
					if _, differ := ownIDs(a, b); differ && !declares(a, b) && !declares(b, a) {
						apart++
					}
				}
				out.Pairs++
				all := x.signals(f[i], f[j])
				dir, against := decide(all)
				if against {
					contradict++
				}
				p, q := i, j
				if dir > 0 {
					p, q = j, i
				}
				if dir == 0 {
					continue
				}
				direct[p] |= 1 << q
				for _, k := range all {
					why[[2]int{p, q}] = append(why[[2]int{p, q}], k.what)
				}
			}
		}
		closure := func() {
			after = direct
			for k := range f {
				for i := range f {
					if after[i]>>k&1 != 0 {
						after[i] |= after[k]
					}
				}
			}
		}
		closure()
		circle := uint64(0)
		for i := range f {
			circle |= after[i] & (1 << i)
		}
		if circle != 0 {
			for i := range f {
				if circle>>i&1 != 0 {
					// Only what leads out of the circle can still be right.
					for j := range f {
						if after[i]>>j&1 != 0 && after[j]>>i&1 != 0 {
							direct[i] &^= 1 << j
						}
					}
				}
			}
			closure()
			out.Conflicts = append(out.Conflicts, "the statements about "+strconv.Itoa(ones(circle))+" of them form a circle, so none of those was used")
		}
		if contradict > 0 {
			out.Conflicts = append(out.Conflicts, strconv.Itoa(contradict)+" pairs state contradictory things about their order")
		}
		if apart > 0 {
			out.Conflicts = append(out.Conflicts, strconv.Itoa(apart)+" pairs state different ids as their own")
		}
		for i := range f {
			out.Ordered += ones(direct[i])
			for j := range f {
				if direct[i]>>j&1 == 0 {
					continue
				}
				follows := false
				for k := range f {
					follows = follows || after[i]>>k&1 != 0 && after[k]>>j&1 != 0
				}
				if !follows {
					out.Steps = append(out.Steps, Step{name(i), name(j), why[[2]int{i, j}]})
				}
			}
		}
		switch {
		case out.Pairs == 0:
			return // formats of one version
		case out.Ordered == out.Pairs:
			out.Order = "complete"
		case out.Ordered > 0:
			out.Order = "partial"
		}
	}
	because := []string{"most of the text is the same, or they state one id or replace each other"}
	if len(f) > mostOrdered {
		because = append(because, "it has more than "+strconv.Itoa(mostOrdered)+" members, so no order was looked for")
	} else if out.Ordered > 0 {
		because = append(because, "the order rests on what the documents and files state, which can be wrong or forged")
	} else {
		because = append(because, "nothing in them settles which came first")
	}
	out.Reading = *x.reading("versions", Possible, because...)
	s.Orders[out.Order]++
	if len(out.Conflicts) > 0 {
		s.Contradictory++
	}
	x.out.Families = append(x.out.Families, out)
}

// pages finds documents whose pages are all pages of a longer one.
func (e *engine) pages() {
	if !e.opt.Versions {
		return
	}
	if e.out.Summary.Versions == nil {
		e.out.Summary.Versions = &VersionSummary{}
	}
	e.out.Limits = maps.Clone(e.out.Limits)
	maps.Copy(e.out.Limits, versionLimits)
	type place struct{ c, page int }
	held := map[uint64][]place{}
	usable := func(c int) *Facts {
		if f := e.facts(c); f != nil && f.Whole && !f.Recognised {
			return f
		}
		return nil
	}
	common := map[uint64]bool{}
	for c := range e.contents {
		if f := usable(c); f != nil {
			for p, h := range f.Pages {
				if l := held[h]; h != 0 && (len(l) == 0 || l[len(l)-1].c != c) {
					if len(l) > pagesHeld {
						common[h] = true
						continue
					}
					held[h] = append(l, place{c, p + 1})
				}
			}
		}
	}
	e.out.Summary.Versions.CommonPages = len(common)
	for c := range e.contents {
		f := usable(c)
		if f == nil || e.stopped(c) {
			continue
		}
		mine := slices.DeleteFunc(slices.Clone(f.Pages), func(h uint64) bool { return h == 0 })
		if len(mine) == 0 || common[mine[0]] {
			continue
		}
		var fit []place
		seen := map[int]bool{}
		for _, p := range held[mine[0]] {
			k := e.canonical(p.c)
			g := usable(p.c)
			if p.c == c || seen[k] || len(g.Pages) <= len(f.Pages) || f.Key != g.Key || f.Scheme != g.Scheme {
				continue
			}
			if !slices.ContainsFunc(mine, func(h uint64) bool { return !slices.Contains(g.Pages, h) }) {
				seen[k] = true
				fit = append(fit, p)
			}
		}
		if len(fit) == 0 {
			continue
		}
		at := "its " + strconv.Itoa(len(mine)) + " pages"
		if len(mine) == 1 {
			at = "its only page with 20 words or more"
		}
		r := Relation{Type: PagesOf, Strength: Proven, Evidence: []Evidence{{What: "all words of each page are those of a page of the other, the first of them page " + strconv.Itoa(fit[0].page), Origin: Compared, At: at, By: VersionsVersion, Check: "keyed 64-bit hashes of whole pages"}}}
		if len(fit) == 1 {
			r.Reading = e.reading("extracted", Possible, "pages taken out of the longer document, or both made from a third")
			e.relate(r, c, fit[0].c)
			continue
		}
		r.Strength, r.Fits = Insufficient, len(fit)
		r.Evidence[0].What = "all words of each page are those of a page of several others"
		for _, p := range fit[:min(len(fit), mostCandidates)] {
			r.Candidates = append(r.Candidates, e.first(p.c))
		}
		e.relate(r, c, -1)
	}
}

func ones(set uint64) (n int) {
	for ; set != 0; set &= set - 1 {
		n++
	}
	return n
}

// canonical is the content that stands for a document in all its formats.
func (e *engine) canonical(c int) int {
	if t, ok := e.alias[c]; ok {
		return t
	}
	return c
}

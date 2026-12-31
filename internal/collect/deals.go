package collect

import (
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// deal is a set of documents that name one order, invoice or delivery which is
// not among the files.
type deal struct {
	contents []int
	from     string
	because  []string
}

// transactions follows references between trade papers to the document that
// refers to no other, usually the order. Each step needs an organisation that
// both papers name. A paper that leads to two such documents, such as a
// statement of account, joins neither and connects nothing.
func (b *builder) transactions(r relate.Result) {
	type step struct {
		to  int
		rel *relate.Relation
	}
	out := map[int][]step{}
	// loose papers name a number that could not be followed. They may belong to
	// an order that is not known, so they are never taken for the first paper.
	loose := map[int]bool{}
	var order []int
	for i := range r.Relations {
		x := &r.Relations[i]
		if x.Type == relate.RefersTo && strength(x.Strength) == 0 {
			if c, ok := b.at[x.From]; ok {
				loose[c] = true
			}
		}
		if x.Reading == nil || x.Reading.What != "same-transaction" || x.To == "" {
			continue
		}
		from, a := b.at[x.From]
		to, c := b.at[x.To]
		if !a || !c || from == to {
			continue
		}
		if b.first(from).Table || b.first(to).Table {
			b.unused["number in a list or table"]++
			loose[from] = true
			continue
		}
		if x.Strength != relate.Possible || !slices.ContainsFunc(x.Evidence, func(e relate.Evidence) bool { return e.What == relate.SameOrganisation }) {
			b.unused["a trade number without a common organisation"]++
			loose[from] = true
			continue
		}
		if out[from] == nil {
			order = append(order, from)
		}
		out[from] = append(out[from], step{to, x})
	}
	// roots of a paper, at most two steps away: a receipt names the invoice,
	// and the invoice names the order.
	const unknown = -1
	roots := func(c int) (found []int) {
		add := func(r int) {
			if !slices.Contains(found, r) {
				found = append(found, r)
			}
		}
		for _, s := range out[c] {
			next := out[s.to]
			switch {
			case loose[s.to]:
				add(unknown)
				continue
			case len(next) == 0:
				add(s.to)
				continue
			}
			for _, t := range next {
				if len(out[t.to]) > 0 || loose[t.to] {
					add(unknown) // longer than any order with its papers, or a circle
				} else {
					add(t.to)
				}
			}
		}
		return found
	}
	groups, tops := map[int][]int{}, []int(nil)
	for _, c := range order {
		found := roots(c)
		if len(found) == 1 && found[0] != unknown {
			if groups[found[0]] == nil {
				tops = append(tops, found[0])
			}
			groups[found[0]] = append(groups[found[0]], c)
			continue
		}
		o := Open{File: b.first(c).ID, How: "same-transaction", Fits: len(found), Why: "it names papers of more than one transaction, or its references lead to one that is not clear"}
		for _, r := range found {
			if r != unknown {
				o.Candidates = append(o.Candidates, b.first(r).ID)
			}
		}
		o.Candidates = o.Candidates[:min(len(o.Candidates), 5)]
		b.open = append(b.open, o)
	}
	var made []*Collection
	slices.Sort(tops)
	for _, top := range tops {
		cs := append([]int{top}, groups[top]...)
		if len(cs) > mostInDeal {
			b.shared("trade number", "so many documents name it that it says little", cs)
			continue
		}
		x := b.add(Transaction, b.first(top).SHA256)
		x.Center = b.first(top).ID
		b.join(x, top, Member{How: "center"})
		for _, c := range groups[top] {
			m := Member{How: "names its number", Strength: relate.Possible}
			if !slices.ContainsFunc(out[c], func(s step) bool { return s.to == top }) {
				m.How = "names the number of a paper that names it"
			}
			for _, e := range out[c][0].rel.Evidence {
				m.Evidence = append(m.Evidence, e.What)
			}
			b.join(x, c, m)
		}
		made = append(made, x)
	}
	has := map[int][]*Collection{} // transactions with a content
	for _, x := range made {
		for _, c := range x.contents {
			has[c] = append(has[c], x)
		}
	}
	inside := func(a, b []int) bool {
		return !slices.ContainsFunc(a, func(c int) bool { return !slices.Contains(b, c) })
	}
	for _, d := range b.deals {
		if len(d.contents) > mostInDeal {
			b.shared("trade number", "so many documents name it that it says little", d.contents)
			continue
		}
		if slices.ContainsFunc(has[d.contents[0]], func(x *Collection) bool { return inside(d.contents, x.contents) }) {
			continue
		}
		// The number names papers of a transaction that is known only in part.
		for _, c := range d.contents {
			for _, x := range has[c] {
				if inside(x.contents, d.contents) {
					x.Members, x.contents = nil, nil // contradict drops it
				}
			}
		}
		x := b.add(Transaction, b.smallest(d.contents))
		x.From, x.Evidence = d.from, d.because
		for _, c := range d.contents {
			b.join(x, c, Member{Strength: relate.Possible})
			has[c] = append(has[c], x)
		}
		made = append(made, x)
	}
	for _, x := range made {
		for _, c := range x.contents {
			b.deal[c] = x.ID
		}
	}
}

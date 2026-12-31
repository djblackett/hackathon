package relate

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
)

// ReferencesVersion names the rules for ids and references.
const ReferencesVersion = "references-1"

// SameOrganisation is the evidence that both sides of a reference name a firm
// in common.
const SameOrganisation = "both name the same organisation"

const (
	RefersTo  Type = "refers-to"        // one document names an id that the other states as its own
	SaysNewer Type = "says-it-replaces" // and says that it replaces that document
	SaysAmend Type = "says-it-amends"   // or changes it
)

var referenceLimits = map[Type]string{
	RefersTo:  "Fixed rules decide whose id it is. Ids can be mistyped, forged, or used twice. A reference says nothing about who owns what, what came first, or whether a payment is due.",
	SaysNewer: "One document says so. Whether it is true, and whether it replaces all of the other, was not checked.",
	SaysAmend: "One document says so. Whether it is true was not checked.",
}

// SharedID is an id that several documents state or mention. It never makes a
// project out of them: a document with two ids is in two groups, and the groups
// are not joined.
type SharedID struct {
	ID    string   `json:"id"`
	Type  IDType   `json:"type"`
	Files []string `json:"files"`
	// Strength is that of the equality alone.
	Strength Strength `json:"strength"`
	Evidence Evidence `json:"evidence"`
	Reading  *Reading `json:"reading,omitempty"`
}

// ReferenceSummary counts.
type ReferenceSummary struct {
	Documents int            `json:"documents"` // with at least one id
	IDs       map[IDType]int `json:"ids,omitempty"`
	Groups    int            `json:"groups"`
	// Unmatched counts references to ids that no document here states as its own.
	Unmatched int `json:"unmatched,omitempty"`
	// Apart counts ids that documents share without being linked, because they
	// name different organisations or the id is too short.
	Apart int `json:"apart,omitempty"`
	// Dropped counts ids beyond the limit for one document, Unlisted relations
	// and groups beyond the limit of a report.
	Dropped    int `json:"dropped,omitempty"`
	Unlisted   int `json:"unlisted,omitempty"`
	OtherRules int `json:"otherRules,omitempty"` // records made by other rules or with another key
	Rivals     int `json:"rivals,omitempty"`     // documents that state two ids as their own
}

var trade = map[IDType]bool{IDInvoice: true, IDPurchase: true, IDOrder: true, IDDelivery: true, IDQuote: true, IDReceipt: true, IDCredit: true, IDTransaction: true}

// mention is one id in one document.
type mention struct {
	value uint64
	doc   int32 // in docs
	at    int32 // in its ids
	t     uint8 // in types
	own   bool
}

// run is the places of one id in the sorted index. Those who state it as their
// own come first.
type run struct{ from, own, to, first int32 }

type referrer struct {
	*engine
	docs  []int // contents, one for each document
	types []IDType
	index []mention
	sum   *ReferenceSummary
	told  int
}

func (r *referrer) of(d int32) *Facts      { return r.facts(r.docs[d]) }
func (r *referrer) id(m mention) *StatedID { return &r.of(m.doc).IDs[m.at] }
func (r *referrer) name(d int32) string    { return r.first(r.docs[d]) }
func (r *referrer) orgs(d int32) []uint64  { return r.of(d).Orgs }
func (r *referrer) related(a, b int32) bool {
	k := r.kin[r.docs[a]]
	return k > 0 && k == r.kin[r.docs[b]]
}
func common2(a, b []uint64) bool {
	return slices.ContainsFunc(a, func(h uint64) bool { return slices.Contains(b, h) })
}
func (r *referrer) strength(all ...int32) Strength {
	if slices.ContainsFunc(all, func(d int32) bool { return r.of(d).Recognised }) {
		return Possible
	}
	return Proven
}

// references groups equal ids and links those who name one to the document
// that states it as its own. Everything goes through a sorted list, so work
// grows with the number of ids.
func (e *engine) references() {
	if !e.opt.References {
		return
	}
	e.out.Limits = maps.Clone(e.out.Limits)
	maps.Copy(e.out.Limits, referenceLimits)
	r := &referrer{engine: e, sum: &ReferenceSummary{IDs: map[IDType]int{}}}
	e.out.Summary.References = r.sum
	r.collect()
	n := 0
	for d := range r.docs {
		n += len(r.of(int32(d)).IDs)
	}
	r.index = make([]mention, 0, n)
	for d := range r.docs {
		for i, id := range r.of(int32(d)).IDs {
			t := slices.Index(r.types, id.Type)
			if t < 0 {
				t = len(r.types)
				r.types = append(r.types, id.Type)
			}
			r.index = append(r.index, mention{id.Value, int32(d), int32(i), uint8(t), id.Role == Own})
		}
	}
	slices.SortFunc(r.index, func(a, b mention) int {
		if a.own != b.own && a.t == b.t && a.value == b.value {
			if a.own {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.t, b.t), cmp.Compare(a.value, b.value), cmp.Compare(a.doc, b.doc), cmp.Compare(a.at, b.at))
	})
	// A label that only says "reference" can mean an id of any type.
	loose := map[uint64][]mention{}
	for _, m := range r.index {
		if id := r.id(m); id.Type == IDReference && id.Role == Refers && !id.Weak {
			loose[m.value] = nil
		}
	}
	if len(loose) > 0 {
		for _, m := range r.index {
			if _, wanted := loose[m.value]; wanted && m.own && r.types[m.t] != IDReference {
				loose[m.value] = append(loose[m.value], m)
			}
		}
		for _, l := range loose {
			slices.SortFunc(l, func(a, b mention) int { return cmp.Compare(a.doc, b.doc) })
		}
	}
	// Hashes depend on the key, so results are ordered by the first document.
	var runs []run
	for i := 0; i < len(r.index); {
		u, first := run{from: int32(i), own: int32(i)}, r.index[i]
		j := i
		for ; j < len(r.index) && r.index[j].t == r.index[i].t && r.index[j].value == r.index[i].value; j++ {
			m := r.index[j]
			if m.own {
				u.own++
			}
			if cmp.Or(cmp.Compare(m.doc, first.doc), cmp.Compare(m.at, first.at)) <= 0 {
				first, u.first = m, int32(j)
			}
		}
		u.to = int32(j)
		runs = append(runs, u)
		i = j
	}
	slices.SortFunc(runs, func(a, b run) int {
		x, y := r.index[a.first], r.index[b.first]
		return cmp.Or(cmp.Compare(x.doc, y.doc), cmp.Compare(x.at, y.at))
	})
	type reference struct{ m, run int32 }
	var refs []reference
	for i, u := range runs {
		if e.stopped(i) {
			return
		}
		all, own := r.index[u.from:u.to], r.index[u.from:u.own]
		t := r.types[all[0].t]
		r.sum.IDs[t]++
		for k, m := range all[len(own):] {
			if r.id(m).Role != Refers {
				continue
			}
			if len(own) == 0 && (t != IDReference || len(loose[m.value]) == 0) {
				r.sum.Unmatched++
				continue
			}
			refs = append(refs, reference{u.own + int32(k), int32(i)})
		}
		if len(all) > 1 {
			r.group(all, own)
		}
	}
	r.sum.Groups = len(e.out.SharedIDs)
	slices.SortFunc(refs, func(a, b reference) int {
		x, y := r.index[a.m], r.index[b.m]
		return cmp.Or(cmp.Compare(x.doc, y.doc), cmp.Compare(x.at, y.at))
	})
	// byOrg is made once for each id with several owners.
	byOrg := map[int32]map[uint64][]mention{}
	for i, f := range refs {
		if e.stopped(i) {
			return
		}
		m, u := r.index[f.m], runs[f.run]
		to := r.index[u.from:u.own]
		if len(to) == 0 {
			to = loose[m.value]
		}
		var orgs map[uint64][]mention
		if len(to) > 1 {
			if orgs = byOrg[f.run]; orgs == nil {
				orgs = map[uint64][]mention{}
				for _, o := range to {
					for _, h := range r.orgs(o.doc) {
						orgs[h] = append(orgs[h], o)
					}
				}
				byOrg[f.run] = orgs
			}
		}
		r.link(m, to, orgs)
	}
}

// collect leaves one content for each document, whatever its formats and
// copies, so that two formats of an invoice are one answer and not two.
func (r *referrer) collect() {
	same := map[string]int{}
	var first *Facts
	for c := range r.contents {
		f := r.facts(c)
		if f == nil {
			continue
		}
		if first == nil {
			first = f
		}
		if !f.Comparable(first) {
			r.sum.OtherRules++
			continue
		}
		if t := r.text(c); t != nil && t.Same != "" {
			if _, again := same[t.Same]; again {
				continue
			}
			same[t.Same] = c
		}
		if r.canonical(c) != c || len(f.IDs) == 0 {
			continue
		}
		r.sum.Documents++
		r.sum.Dropped += f.Dropped
		if f.Rivals {
			r.sum.Rivals++
		}
		r.docs = append(r.docs, c)
	}
}

// link relates a reference to the documents that state the id as their own.
func (r *referrer) link(m mention, to []mention, orgs map[uint64][]mention) {
	id, mine := r.id(m), r.orgs(m.doc)
	n := len(to)
	some := to[:min(n, mostCandidates+1)]
	if n > 1 && len(mine) > 0 {
		// An organisation that both name decides between them.
		var fit []mention
		seen := map[int32]bool{}
		count := 0
		for _, h := range mine {
			for _, o := range orgs[h] {
				if len(seen) > mostCandidates {
					count = max(count, len(orgs[h]))
					break
				}
				if !seen[o.doc] {
					seen[o.doc] = true
					fit = append(fit, o)
				}
			}
		}
		if len(fit) > 0 {
			slices.SortFunc(fit, func(a, b mention) int { return cmp.Compare(a.doc, b.doc) })
			some, n = fit, max(count, len(fit))
		} else if id.Weak {
			r.sum.Apart++
			return
		}
	}
	some = slices.DeleteFunc(slices.Clone(some), func(o mention) bool { return o.doc == m.doc })
	if _, itself := slices.BinarySearchFunc(to, m.doc, func(o mention, d int32) int { return cmp.Compare(o.doc, d) }); itself {
		n--
	}
	if len(some) == 0 || n <= 0 {
		return
	}
	if r.told >= mostTold {
		r.sum.Unlisted++
		return
	}
	x := Relation{Type: RefersTo, Strength: Possible, Evidence: []Evidence{{Origin: Stated, At: id.At, By: ReferencesVersion,
		What: "it names " + article(r.types[some[0].t]) + " number that the other states as its own"}}}
	switch id.Verb {
	case Replaces, ReplacedBy:
		x.Type = SaysNewer
	case Amends:
		x.Type = SaysAmend
	}
	if n > 1 {
		x.Strength, x.Fits = Insufficient, n
		kin := true
		for _, o := range some[:min(len(some), mostCandidates)] {
			x.Candidates = append(x.Candidates, r.name(o.doc))
			kin = kin && r.related(some[0].doc, o.doc)
		}
		if kin && n <= mostCandidates {
			x.Limits = append(x.Limits, "these are versions of one document, and the reference does not say which one is meant")
		} else {
			x.Limits = append(x.Limits, "several documents state this id as their own")
		}
		r.told++
		r.relate(x, r.docs[m.doc], -1)
		return
	}
	o := some[0]
	theirs := r.orgs(o.doc)
	shared := common2(mine, theirs)
	switch {
	case shared:
		x.Evidence = append(x.Evidence, Evidence{What: SameOrganisation, Origin: Compared, At: "the text", By: ReferencesVersion})
	case len(mine) > 0 && len(theirs) > 0 && r.types[m.t] != IDPublication:
		if id.Weak {
			r.sum.Apart++
			return
		}
		x.Strength = Insufficient
		x.Conflicts = append(x.Conflicts, "they name different organisations and none in common")
	case id.Weak:
		x.Strength = Insufficient
		x.Limits = append(x.Limits, "the id is short, and nothing else connects the two")
	}
	if r.strength(m.doc, o.doc) != Proven {
		x.Limits = append(x.Limits, "at least one of the texts was recognised from a picture")
	}
	if x.Type == RefersTo && x.Strength == Possible && trade[r.types[m.t]] {
		x.Reading = r.reading("same-transaction", Possible, "orders, invoices and deliveries that name each other often belong to one transaction")
	}
	r.told++
	if id.Verb == ReplacedBy {
		x.Evidence[0].What = "the other says that it was replaced by it"
		x.Evidence[0].At = "the other document"
		r.relate(x, r.docs[o.doc], r.docs[m.doc])
		return
	}
	r.relate(x, r.docs[m.doc], r.docs[o.doc])
}

func article(t IDType) string {
	switch t {
	case IDInvoice, IDOrder:
		return "an " + string(t)
	}
	return "a " + string(t)
}

// group writes down who shares an id, where no reference says it already.
func (r *referrer) group(run, own []mention) {
	t := r.types[run[0].t]
	weak := r.id(run[0]).Weak
	all := func(ms []mention) (out []int32) {
		for _, m := range ms {
			out = append(out, m.doc)
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	if len(own) == 0 {
		if t == IDPublication {
			return // two texts with one source in common need not have more
		}
		what := map[bool]string{true: "same-transaction", false: "same-reference"}[trade[t]]
		switch t {
		case IDProject:
			what = "same-project"
		case IDProduct:
			what = "same-subject"
		}
		r.byOrganisation(t, what, weak, all(run))
		return
	}
	// The same number of two issuers means two documents.
	by := map[uint64][]int32{}
	var order []uint64
	for _, m := range own {
		k := r.of(m.doc).Issuer
		if by[k] == nil {
			order = append(order, k)
		}
		by[k] = append(by[k], m.doc)
	}
	if len(order) > 1 {
		r.sum.Apart++
	}
	for _, k := range order {
		docs := by[k]
		if len(docs) < 2 || r.oneFamily(docs) {
			continue
		}
		if k == 0 && weak {
			r.sum.Apart++
			continue
		}
		strength, why := Possible, "one issuer gave two different documents the same number, as with a corrected, repeated or forged one"
		if k == 0 {
			strength, why = Insufficient, "who issued them is not known, so they may have nothing to do with each other"
		}
		r.tell(t, docs, r.reading("same-id", strength, why))
	}
	unsure := slices.DeleteFunc(slices.Clone(run), func(m mention) bool { return r.id(m).Role != Unsure })
	if len(unsure) > 0 && !weak {
		r.tell(t, all(slices.DeleteFunc(slices.Clone(run), func(m mention) bool { return r.id(m).Role == Refers })), r.reading("same-id", Insufficient, "not all of them show whether the id is their own"))
	}
}

func (r *referrer) oneFamily(docs []int32) bool {
	return !slices.ContainsFunc(docs, func(d int32) bool { return !r.related(docs[0], d) })
}

func (r *referrer) byOrganisation(t IDType, what string, weak bool, docs []int32) {
	if len(docs) < 2 || r.oneFamily(docs) {
		return
	}
	because := map[string]string{"same-project": "they name one project", "same-transaction": "they name one " + string(t) + ", which is not here itself", "same-subject": "they name one product, which many unrelated documents can do", "same-reference": "they name one " + string(t) + ", which is not here itself"}[what]
	// How many of them name each organisation.
	count := map[uint64]int{}
	var order []uint64
	for _, d := range docs {
		for _, h := range r.orgs(d) {
			if count[h]++; count[h] == 1 {
				order = append(order, h)
			}
		}
	}
	best := 0
	for _, h := range order {
		best = max(best, count[h])
	}
	switch {
	case best == len(docs):
		r.tell(t, docs, r.reading(what, Possible, because, "one organisation is named in all of them"))
	case !weak:
		r.tell(t, docs, r.reading(what, Insufficient, because, "no organisation is named in all of them"))
	default:
		// A short number means something only within one organisation.
		r.sum.Apart++
		left := docs
		for range 8 {
			best, pick := 1, []int32(nil)
			counts := map[uint64][]int32{}
			for _, d := range left {
				for _, h := range r.orgs(d) {
					counts[h] = append(counts[h], d)
				}
			}
			for _, d := range left {
				for _, h := range r.orgs(d) {
					// Hashes differ from run to run, so they must not break a tie.
					if c := counts[h]; len(c) > best || len(c) == best && best > 1 && slices.Compare(c, pick) < 0 {
						best, pick = len(c), c
					}
				}
			}
			if best < 2 {
				break
			}
			r.tell(t, pick, r.reading(what, Possible, because, "one organisation is named in all of them"))
			left = slices.DeleteFunc(slices.Clone(left), func(d int32) bool { _, in := slices.BinarySearch(pick, d); return in })
		}
	}
}

func (r *referrer) tell(t IDType, docs []int32, reading *Reading) {
	if r.told >= mostTold {
		r.sum.Unlisted++
		return
	}
	r.told++
	g := SharedID{ID: "id-" + strconv.Itoa(len(r.out.SharedIDs)+1), Type: t, Strength: r.strength(docs...), Reading: reading,
		Evidence: Evidence{What: "the same value stands beside a label for " + article(t) + " number in each of these texts", Origin: Compared, At: "the text", By: ReferencesVersion, Check: "keyed 64-bit hashes of the ids"}}
	for _, d := range docs {
		g.Files = append(g.Files, r.name(d))
	}
	r.out.SharedIDs = append(r.out.SharedIDs, g)
}

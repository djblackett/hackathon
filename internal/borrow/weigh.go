package borrow

import (
	"slices"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// stand is how a borrowed name relates to what the file says itself.
type stand uint8

const (
	fills    stand = iota // the file has no name
	adds                  // it says more and contradicts nothing
	repeats               // the file says as much already
	differs               // it says something else
	disputes              // both name a thing, and not the same
)

func covers(name, other string) bool {
	have := naming.KeyWords(name)
	return !slices.ContainsFunc(naming.KeyWords(other), func(w string) bool { return !slices.Contains(have, w) })
}

func (e *engine) compare(own Name, base string) stand {
	switch {
	case covers(own.Base, base):
		return repeats
	case covers(base, own.Base):
		return adds
	}
	if own.Basis == basisFile {
		if own.Level == naming.Category && naming.Bare(strings.ReplaceAll(own.Base, "-", " ")) {
			return adds // "report" speaks against nothing
		}
		return differs
	}
	switch e.meets(own.Base, base) {
	case yes:
		return adds
	case broader:
		return repeats
	case no:
		return disputes
	}
	if shares(own.Base, base) {
		return adds
	}
	return differs
}

func shares(a, b string) bool {
	have := naming.KeyWords(a)
	return slices.ContainsFunc(naming.KeyWords(b), func(w string) bool { return slices.Contains(have, w) })
}

type answer uint8

const (
	unknown answer = iota
	yes
	broader // both mean one thing, and the second name says less about it
	no
)

// meets compares the recognisable things that two names mention.
func (e *engine) meets(a, b string) answer {
	if e.opt.Mentions == nil {
		return unknown
	}
	kin := func(i evidence.Inference) []string {
		out := []string{i.Label}
		for _, x := range i.Basis {
			out = append(out, strings.TrimPrefix(x, "is "))
		}
		return out
	}
	verdict := unknown
	theirs := e.opt.Mentions(strings.ReplaceAll(b, "-", " "))
	for _, x := range e.opt.Mentions(strings.ReplaceAll(a, "-", " ")) {
		for _, y := range theirs {
			if slices.Contains(kin(y), x.Label) {
				return yes
			}
			if slices.Contains(kin(x), y.Label) {
				verdict = broader
				continue
			}
			if x.Kind == y.Kind && x.Kind != evidence.InferCategory && verdict == unknown {
				verdict = no
			}
		}
	}
	return verdict
}

// visible says whether something recognised in the file itself shows the
// subject of a name.
func (e *engine) visible(f *File, base string) bool {
	return slices.ContainsFunc(f.Names, func(n Name) bool {
		looked := n.Basis != basisFile || slices.ContainsFunc(n.Parts, func(p naming.Part) bool { return p.Channel == seen || p.Channel == recognised })
		return looked && (shares(n.Base, base) || slices.Contains([]answer{yes, broader}, e.meets(n.Base, base)))
	})
}

// weigh decides about one offer. The file's own evidence comes first: nothing
// here changes it, and an uncertain relation never comes before it.
func (e *engine) weigh(f *File, o offer) (b evidence.Borrowed, s stand) {
	b = evidence.Borrowed{Source: e.files[e.contents[o.source][0]].ID, Link: o.link, Relation: o.relation, Reading: o.reading, Strength: o.strength,
		Verified: o.verified, LeftOut: o.leftOut, Basis: o.from.Basis, Reliability: o.from.Confidence, Origin: e.origin(o), Limits: []string{o.rule.limit}}
	for _, p := range o.parts {
		b.Claims = append(b.Claims, evidence.Claim{Is: p.Is, Text: p.Text, From: p.Channel})
	}
	b.Name = o.base
	if !o.verified {
		b.Name = naming.Compose(append(slices.Clone(o.parts), naming.Part{Is: "relation", Text: "possible " + o.rule.word}), e.opt.Limit, e.opt.ASCII)
	}
	if o.from.Basis != basisFile {
		b.Limits = append(b.Limits, "a picture model vouches for this name, and some of its names are wrong")
	}
	if o.weak {
		b.Limits = append(b.Limits, "the other file supports this name only weakly itself")
	}
	if f.Undone != "" {
		b.Limits = append(b.Limits, "the file itself may say more: "+f.Undone)
	}
	s = fills
	if f.Named {
		s = e.compare(f.Names[0], o.base)
	}
	reject := func(why string) { b.Use, b.Why = evidence.UseRejected, why }
	b.Use = evidence.UseAlternative
	if o.verified && !o.weak {
		b.Use = evidence.UseProposed
	}
	against := "the file's own evidence says something else"
	own := f.Named && sound(f.Names[0])
	switch {
	case o.rule.shown && !e.visible(f, o.base):
		reject("nothing that was recognised in the file itself shows this subject")
	case s == fills:
		b.Why = "the file's own evidence gives no name"
	case s == repeats:
		reject("the file's own name says as much already")
	case o.weak && f.Names[0].Basis == basisFile && f.Names[0].Level >= naming.Descriptive:
		reject("the file's own name is as well supported")
	case own && s == adds:
		reject("the file's own name is well supported, so it stays; this one would only be longer")
		if o.verified {
			b.Use = evidence.UseAlternative
		}
	case own || s != adds && f.Names[0].Basis == basisFile && !o.verified, s == disputes && !o.verified:
		b.Conflicts = []string{against}
		reject(against + ", and that comes first")
		if o.verified {
			b.Use, b.Why = evidence.UseAlternative, against+", so both are shown"
		}
	case !o.verified && f.Names[0].Basis != basisFile && o.from.Basis != basisFile && s != adds:
		b.Conflicts = []string{against}
		reject("a picture model said something else about the file itself")
	case s == adds:
		b.Why = "it says more than the file's own name and does not contradict it"
	default:
		b.Conflicts = []string{against}
		b.Use, b.Why = evidence.UseAlternative, "the file's own name is weak and says something else, so both are shown"
	}
	return b, s
}

// origin names the evidence behind an offer. Files with equal text or equal
// pixels do not state the same thing independently.
func (e *engine) origin(o offer) string {
	channel := o.parts[0].Channel
	for _, g := range e.groups[o.source] {
		if g.kind == relate.SameText && channel == content || g.kind == relate.SamePixels && (channel == seen || channel == recognised) {
			return g.origin
		}
	}
	return e.files[e.contents[o.source][0]].ID
}

// outcome gathers everything that was offered to a file.
func (e *engine) outcome(i int) (out Outcome, told bool) {
	f, c := &e.files[i], e.of[i]
	if !e.touched[c] {
		return out, false
	}
	e.sum.Considered++
	out.File = f.ID
	var all []offer
	agreed, contradicted := false, false
	for _, g := range e.groups[c] {
		if g.mute && !f.Named {
			out.Refused = append(out.Refused, Refusal{Link: g.id, Relation: string(g.kind), Strength: string(relate.Proven), Why: whyWeak})
		}
		for _, l := range g.lent {
			agreed = agreed || l.also && l.source == c && l.verified
			// The same bytes can have been named by another analysis. Otherwise a
			// file does not learn from itself.
			if l.source != c || g.kind == relate.SameContent && !slices.ContainsFunc(f.Names, func(n Name) bool { return n.Base == l.from.Base }) {
				strength := relate.Proven
				all = append(all, offer{loan: l, link: g.id, relation: string(g.kind), strength: string(strength)})
			}
		}
	}
	all = append(all, e.offers[c]...)
	if e.opt.VerifiedOnly {
		all = slices.DeleteFunc(all, func(o offer) bool { return !o.verified })
	}
	var offered, rejected []evidence.Borrowed
	base := map[string]string{} // of a marked name
	origins := map[string][]string{}
	for _, o := range all {
		b, s := e.weigh(f, o)
		if s == repeats {
			agreed = true
			continue
		}
		if b.Use == evidence.UseRejected {
			if len(b.Conflicts) > 0 {
				contradicted = true
			}
			rejected = append(rejected, b)
			continue
		}
		if k := slices.IndexFunc(offered, func(x evidence.Borrowed) bool { return base[x.Name] == o.base }); k >= 0 {
			if name := offered[k].Name; !slices.Contains(origins[name], b.Origin) {
				origins[name] = append(origins[name], b.Origin)
			}
			continue
		}
		base[b.Name], origins[b.Name] = o.base, []string{b.Origin}
		offered = append(offered, b)
	}
	for k := range offered {
		if n := len(origins[offered[k].Name]) - 1; n > 0 {
			offered[k].Limits = append(offered[k].Limits, strconv.Itoa(n)+" more of its relations offer the same name, which does not make it more certain")
		}
	}
	e.choose(offered, func(b evidence.Borrowed) string { return base[b.Name] })
	slices.SortStableFunc(offered, func(a, b evidence.Borrowed) int { return rank(a) - rank(b) })
	if n := len(offered); n > mostOffered {
		offered = offered[:mostOffered]
		offered[0].Limits = append(offered[0].Limits, strconv.Itoa(n-mostOffered)+" more names are not listed")
	}
	split := slices.ContainsFunc(offered, func(b evidence.Borrowed) bool { return slices.Contains(b.Conflicts, whySplit) })
	good := f.Named && f.Names[0].Level >= naming.Descriptive
	switch {
	case split:
		out.Decision = Ambiguous
	case len(offered) > 0 && offered[0].Use == evidence.UseProposed:
		if out.Decision = New; f.Named {
			out.Decision = Refined
		}
	case len(offered) > 0:
		out.Decision = Alternates
	case agreed || len(rejected) > 0 && f.Named || good:
		out.Decision = Kept
	default:
		out.Decision = Unresolved
	}
	if agreed && len(offered) == 0 {
		e.sum.Agree++
	}
	if contradicted {
		e.sum.Contradicted++
	}
	if e.several[c] {
		e.sum.Several++
	}
	for _, b := range offered {
		k := b.Reading
		if k == "" || b.Verified {
			k = b.Relation
		}
		if e.sum.By[k] == nil {
			e.sum.By[k] = map[evidence.Use]int{}
		}
		e.sum.By[k][b.Use]++
		if len(b.Conflicts) > 0 {
			e.sum.Doubtful++
		}
	}
	e.sum.Decisions[out.Decision]++
	for _, b := range append(offered, rejected[:min(len(rejected), mostOffered)]...) {
		if e.opt.Filename != nil && b.Use != evidence.UseRejected {
			b.Filename = e.opt.Filename(f.ID, b.Name)
		}
		out.Borrowed = append(out.Borrowed, e.once(b))
	}
	if !e.opt.VerifiedOnly {
		if out.Apart = e.apart[c]; out.Apart != nil {
			e.sum.Apart++
		}
	}
	if good {
		out.Refused = nil
	} else {
		out.Refused = append(out.Refused, e.refused[c]...)
	}
	// Nothing worth telling is only counted.
	return out, len(out.Borrowed) > 0 || out.Apart != nil || len(out.Refused) > 0
}

// once returns the entry that says exactly this. Thousands of files with equal
// text are offered the same few names.
func (e *engine) once(b evidence.Borrowed) *evidence.Borrowed {
	key := sameness(b)
	if have := e.told[key]; have != nil {
		return have
	}
	e.told[key] = &b
	return &b
}

// sameness is a text that differs between any two different entries.
func sameness(b evidence.Borrowed) string {
	var key strings.Builder
	list := func(all ...string) {
		key.WriteString(strconv.Itoa(len(all)))
		for _, s := range all {
			key.WriteString(strconv.Quote(s))
		}
	}
	list(b.Source, b.Link, b.Relation, b.Reading, b.Strength, strconv.FormatBool(b.Verified), b.Name, b.Filename, b.Basis, b.Reliability, b.Origin, string(b.Use), b.Why)
	for _, c := range b.Claims {
		list(c.Is, c.Text, string(c.From))
	}
	list(b.LeftOut...)
	list(b.Conflicts...)
	list(b.Limits...)
	return key.String()
}

const whySplit = "another counterpart offers another name, and nothing decides between them"

func rank(b evidence.Borrowed) int {
	switch {
	case b.Use == evidence.UseProposed:
		return 0
	case len(b.Conflicts) == 0:
		return 1
	}
	return 2
}

// choose leaves at most one proposed name. Different names of equal standing
// are all shown as alternatives.
func (e *engine) choose(offered []evidence.Borrowed, base func(evidence.Borrowed) string) {
	alike := func(a, b evidence.Borrowed) bool { return covers(base(a), base(b)) || covers(base(b), base(a)) }
	for _, use := range []evidence.Use{evidence.UseProposed, evidence.UseAlternative} {
		var which []int
		for k, b := range offered {
			if b.Use == use && len(b.Conflicts) == 0 {
				which = append(which, k)
			}
		}
		if len(which) == 1 && use == evidence.UseProposed {
			return
		}
		if len(which) < 2 {
			continue
		}
		lead := &offered[which[0]]
		split := slices.ContainsFunc(which[1:], func(k int) bool {
			b := &offered[k]
			// The members of an equality come in the order of their support.
			equal := use == evidence.UseAlternative || b.Basis == lead.Basis && b.Reliability == lead.Reliability
			return equal && !alike(*lead, *b)
		})
		for n, k := range which {
			if split {
				offered[k].Conflicts = append(offered[k].Conflicts, whySplit)
			}
			if use == evidence.UseProposed && (split || n > 0) {
				offered[k].Use = evidence.UseAlternative
				offered[k].Why = "a name that a better supported one comes before"
				if split {
					offered[k].Why = "equally well supported names contradict each other"
				}
			}
		}
		if use == evidence.UseProposed {
			return // what else is offered stands behind these
		}
	}
}

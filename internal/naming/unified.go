package naming

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"golang.org/x/text/unicode/norm"
)

// NameClass keeps "accurate" apart from "useful for finding this file".
type NameClass string

const (
	Informative  NameClass = "informative"
	Generic      NameClass = "generic"
	Unidentified NameClass = "unidentified"
)

// Proposal is one distinct name with every fact that supports it.
type Proposal struct {
	Candidate // Score uses the frozen M2 weights
	Class     NameClass
	// Rank orders proposals within one file. It is not a confidence.
	Rank                float64
	Support             []evidence.Fact
	Variants, Conflicts []string
}

type Result struct {
	Assessment
	Identity NameClass
	Pool     []Proposal
}

// roleWeight reuses M2's structure scale, where a visible heading is 1.
var roleWeight = map[evidence.Role]float64{
	evidence.RoleTitle: 1, evidence.RoleHeading: 1, evidence.RoleHeader: 1, evidence.RoleLine: .6, evidence.RoleName: .6,
	evidence.RoleEntity: .45, evidence.RoleLabel: .4, evidence.RoleProposal: .4,
}

// Adjustments apply to the order only. M2's weights are unchanged.
const (
	corroboratedBonus = 2.0
	genericPenalty    = 6.0
	labelPenalty      = 2.0 // licence text and file kinds come last of all
	inferredPenalty   = 1.0
	partialPenalty    = .25
)

// Unify turns facts from any number of producers into one ranked pool.
func Unify(in Input, limit int, ascii bool) Result {
	counts := map[string]int{}
	for _, w := range terms(evidence.Clip(in.Text, textWindow)) {
		counts[w]++
	}
	var pool []Proposal
	for _, f := range in.Facts[:min(maxFacts, len(in.Facts))] {
		if p, ok := propose(f, in.Text, counts, limit, ascii); ok {
			pool = append(pool, p)
		}
	}
	order(pool)
	pool = merge(pool)
	order(pool)
	pool = qualify(pool, in.Facts, limit, ascii)
	order(pool)
	return assess(in, pool)
}

func propose(f evidence.Fact, body string, counts map[string]int, limit int, ascii bool) (Proposal, bool) {
	weight, named := roleWeight[f.Role]
	if !named || f.Origin == evidence.OriginFilesystem || f.Origin == evidence.OriginComponent {
		return Proposal{}, false
	}
	if len(f.Text) > maxFactBytes {
		f.Text, f.Partial = evidence.Clip(f.Text, maxFactBytes), true
	}
	text := norm.NFKC.String(strings.TrimSpace(f.Text))
	// Declared names such as "io" are short but exact, and so is a recognised
	// "cat". Generic labels rank last either way.
	declared := (f.Role == evidence.RoleName || f.Role == evidence.RoleLabel && f.Origin == evidence.OriginInferred) && declaredName.MatchString(text)
	if !declared && !usable(text) {
		return Proposal{}, false
	}
	base := wholeBase(text, limit, ascii)
	if base == "" {
		return Proposal{}, false
	}
	if f.Reliability > 0 && f.Reliability < 1 {
		weight *= f.Reliability
	}
	p := Proposal{Class: classify(f.Role, text), Support: []evidence.Fact{f}}
	p.Candidate = Candidate{Phrase: text, Base: base, Source: f.Producer, Group: string(f.Origin), Features: map[string]float64{"structure": weight}}
	words := terms(text)
	// An initial and a surname are not a phrase.
	n := len(slices.DeleteFunc(terms(base), func(w string) bool { return utf8.RuneCountInString(w) == 1 && !unicode.IsDigit(rune(w[0])) }))
	if n >= 2 && (n <= 10 || f.Role != evidence.RoleLine) {
		p.Features["phrase"] = 1
	}
	hits, overlap := 0, 0
	for _, w := range words {
		if counts[w] > 1 {
			hits++
		}
		if counts[w] > 0 {
			overlap++
		}
	}
	if f.Role != evidence.RoleProposal {
		// A composed name repeats body words by construction.
		p.Features["recurrence"] = float64(hits) / float64(len(words))
	}
	switch {
	case f.Origin == evidence.OriginEmbedded:
		p.Features["metadata"] = 1
		p.Features["coverage"] = float64(overlap) / float64(len(words))
		if len(counts) >= 2 && overlap*2 < len(words) {
			p.Features["conflict"] = 1
			p.Conflicts = append(p.Conflicts, "embedded property disagrees with the text")
		} else if len(keyTerms(text)) >= 2 && containsPhrase(body, text) {
			p.Features["corroborated"] = 1
		}
	case f.Origin == evidence.OriginExtracted && f.Role == evidence.RoleTitle:
		p.Features["field"] = 1
	}
	p.score()
	return p, true
}

func (p *Proposal) score() {
	p.Score = 0
	for _, key := range []string{"structure", "field", "phrase", "metadata", "conflict", "recurrence"} {
		p.Score += weights[key] * p.Features[key]
	}
	p.Rank = p.Score + corroboratedBonus*p.Features["corroborated"]
	if p.Class == Generic {
		p.Rank -= genericPenalty
		if p.Support[0].Role == evidence.RoleLabel || boilerplate.MatchString(p.Phrase) {
			p.Rank -= labelPenalty
		}
	}
	if p.inferred() {
		p.Rank -= inferredPenalty
	}
	if p.Support[0].Partial {
		p.Rank -= partialPenalty
	}
}

// inferred reports that no supporting fact was read from the file itself.
func (p Proposal) inferred() bool {
	return !slices.ContainsFunc(p.Support, func(f evidence.Fact) bool { return f.Origin != evidence.OriginInferred })
}

func order(pool []Proposal) {
	slices.SortStableFunc(pool, func(a, b Proposal) int {
		if a.Rank > b.Rank {
			return -1
		}
		if a.Rank < b.Rank {
			return 1
		}
		return 0
	})
}

// merge folds equivalent spellings and truncations together, keeping all
// supporting facts. Agreement between a stored title and the visible content
// counts once as corroboration. Inferred facts read the same text, so they
// never do.
func merge(pool []Proposal) []Proposal {
	var out []Proposal
next:
	for _, p := range pool {
		for i := range out {
			q := &out[i]
			longer, same := equivalent(*q, p)
			if !same {
				continue
			}
			if longer {
				p, *q = *q, p
			}
			q.Support = append(q.Support, p.Support...)
			if p.Base != q.Base && !slices.Contains(q.Variants, p.Base) {
				q.Variants = append(q.Variants, p.Base)
			}
			for _, v := range p.Variants {
				if v != q.Base && !slices.Contains(q.Variants, v) {
					q.Variants = append(q.Variants, v)
				}
			}
			embedded, extracted := false, false
			for _, f := range q.Support {
				embedded = embedded || f.Origin == evidence.OriginEmbedded
				extracted = extracted || f.Origin == evidence.OriginExtracted
			}
			if embedded && extracted || p.Features["corroborated"] == 1 {
				q.Features["corroborated"] = 1
			}
			// Keep the strongest structural reading of the same words.
			if p.Class == q.Class && p.Features["conflict"] == 0 && !p.inferred() {
				for _, key := range []string{"structure", "field", "recurrence"} {
					q.Features[key] = max(q.Features[key], p.Features[key])
				}
			}
			q.score()
			continue next
		}
		out = append(out, p)
	}
	return out
}

// equivalent reports whether two proposals name the same thing, and whether
// the second one should represent both.
func equivalent(q, p Proposal) (replace, same bool) {
	a, b := nameKey(q.Base), nameKey(p.Base)
	if a == b {
		return q.inferred() && !p.inferred(), true
	}
	if p.inferred() && !q.inferred() && subsequence(terms(p.Base), terms(q.Phrase)) {
		return false, true // the M1 heuristic shortened this phrase
	}
	short, long, extend := q, p, true
	if len(a) > len(b) {
		short, long, a, b, extend = p, q, b, a, false
	}
	if len(keyTerms(short.Base)) < 2 || !strings.HasPrefix(b, a) || b[len(a)] != '-' && !short.Support[0].Partial {
		return false, false
	}
	// A sentence that begins with the heading's words is not a better heading.
	prose := long.Support[0].Role == evidence.RoleLine && short.Support[0].Role != evidence.RoleLine
	// A stored title may add a site or template name the content never uses.
	unseen := long.Support[0].Origin == evidence.OriginEmbedded && long.Features["coverage"] < 1
	if prose || unseen || long.inferred() && !short.inferred() || long.Class != Informative || long.Features["conflict"] > 0 {
		return !extend, true
	}
	return extend, true
}

func subsequence(short, long []string) bool {
	i := 0
	for _, w := range long {
		if i < len(short) && short[i] == w {
			i++
		}
	}
	return len(short) > 0 && i == len(short)
}

// qualify attaches a labelled number or date to a bare document type.
func qualify(pool []Proposal, facts []evidence.Fact, limit int, ascii bool) []Proposal {
	if len(pool) == 0 || pool[0].Class != Generic || pool[0].Support[0].Role == evidence.RoleLabel || boilerplate.MatchString(pool[0].Phrase) {
		return pool
	}
	for _, role := range []evidence.Role{evidence.RoleIdentifier, evidence.RoleDate} {
		for _, f := range facts[:min(maxFacts, len(facts))] {
			if f.Role != role || f.Origin == evidence.OriginFilesystem || f.Origin == evidence.OriginComponent || strings.ContainsFunc(pool[0].Base, unicode.IsDigit) || invalidDate(f.Text) {
				continue
			}
			p := pool[0]
			p.Phrase += " " + f.Text
			if p.Base = Base(p.Phrase, limit, ascii); p.Base == "" || p.Base == pool[0].Base {
				continue
			}
			p.Source = "qualified"
			p.Support = append(slices.Clone(p.Support), f)
			if role == evidence.RoleIdentifier {
				p.Class = Informative
			}
			p.Features = map[string]float64{"structure": p.Features["structure"], "phrase": 1}
			p.score()
			p.Rank++
			return append(pool, p)
		}
	}
	return pool
}

// assess never recommends more than M2 would. A simulated acceptance needs
// the frozen M2 policy to accept the same name, plus the checks below.
func assess(in Input, pool []Proposal) Result {
	eligible := in.Eligible()
	if len(pool) == 0 {
		return Result{Assess(in.Document, nil, eligible), Unidentified, nil}
	}
	best := &pool[0]
	old := Rank(in.Document, in.Document.Candidates(80, false))
	frozen := Assess(in.Document, old, eligible)
	r := Result{Assessment{Type: frozen.Type, Subject: "medium", Name: "medium", Action: "review", Reason: "single source"}, best.Class, pool}
	if best.Features["corroborated"] == 1 {
		r.Subject, r.Reason = "high", "title and content agree"
	}
	incomplete := in.Failed
	if o := in.Observations; o != nil {
		incomplete = incomplete || o.NeedsMore() || o.Truncated || o.Status == "damaged"
	}
	if best.Support[0].Partial {
		best.Conflicts = append(best.Conflicts, clippedText)
	}
	for _, p := range pool[1:] {
		if len(r.Alternatives) < 2 {
			r.Alternatives = append(r.Alternatives, p.Base)
		}
		if p.Class == Informative && !p.inferred() && best.Rank-p.Rank < .5 && !related(best.Base, p.Base) {
			best.Conflicts = append(best.Conflicts, tied)
			break
		}
	}
	weak := best.Class == Generic || best.inferred() || best.Score < 2
	if weak {
		r.Subject, r.Name = "low", "low"
	}
	switch {
	case incomplete:
		r.Action, r.Reason = "extract", "partial or failed parser"
	case in.OCR != "":
		r.Reason = "OCR requires review"
	case frozen.Type == "low":
		r.Action, r.Reason = "extract", "unknown format"
	case weak:
		r.Reason = "weak phrase"
		if best.Class == Generic {
			r.Reason = "accurate at best, does not distinguish this file"
		} else if best.inferred() {
			r.Reason = "inferred without direct evidence"
		}
		if eligible && len(terms(evidence.Clip(in.Text, textWindow))) >= 10 {
			r.Action, r.Eligible = "consider-llm", true
		}
	case len(best.Conflicts) > 0:
		r.Reason = best.Conflicts[0]
	case slices.ContainsFunc(pool, func(p Proposal) bool { return p.Features["conflict"] > 0 }):
		r.Reason = "conflicting property"
	case frozen.Action == "accept" && nameKey(old[0].Base) == nameKey(best.Base):
		r.Action, r.Subject, r.Name, r.Reason = "accept", "high", "high", frozen.Reason
	}
	return r
}

func related(a, b string) bool { return strings.Contains(a, b) || strings.Contains(b, a) }

var connectors = map[string]bool{"the": true, "a": true, "an": true, "of": true, "and": true, "for": true, "to": true, "in": true, "on": true, "by": true, "with": true, "at": true, "from": true, "or": true, "as": true, "is": true, "are": true, "de": true, "la": true, "le": true, "les": true, "et": true, "des": true, "du": true, "e": true, "do": true, "da": true, "y": true, "el": true}

// keyTerms drops connecting words so that spelling differences do not matter.
func keyTerms(s string) []string {
	return slices.DeleteFunc(terms(s), func(w string) bool { return connectors[w] })
}

func nameKey(base string) string {
	if key := strings.Join(keyTerms(base), "-"); key != "" {
		return key
	}
	return base
}

func containsPhrase(body, phrase string) bool {
	normal := func(s string) string { return " " + strings.Join(terms(norm.NFKC.String(s)), " ") + " " }
	return strings.Contains(normal(evidence.Clip(body, 64<<10)), normal(phrase))
}

var clause = regexp.MustCompile(`\s*[:;(]|\s[–—/]\s`)

// wholeBase shortens a long title at a clause where it can and never leaves a
// dangling connecting word.
func wholeBase(text string, limit int, ascii bool) string {
	base := Base(text, limit, ascii)
	if len(terms(base)) >= len(terms(text)) {
		return base
	}
	cuts := clause.FindAllStringIndex(text, -1)
	for _, cut := range slices.Backward(cuts) {
		short := Base(text[:cut[0]], limit, ascii)
		if len(terms(short)) == len(terms(text[:cut[0]])) && len(keyTerms(short)) >= 4 {
			return short
		}
	}
	parts := strings.Split(base, "-")
	for len(parts) > 1 && connectors[parts[len(parts)-1]] {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "-")
}

var pathLike = regexp.MustCompile(`^[A-Za-z]:|^[./~]*/\w|(?:[\w.-]+/){2,}`)
var declaredName = regexp.MustCompile(`^\pL[\pL\pN]+(?: [\pL\pN]+)*$`)
var linkLike = regexp.MustCompile(`(?i)\bhttps?\b|\bwww\b|\bdoi\b`)

// technical text describes software or containers, not content.
var technical = regexp.MustCompile(`(?i)microsoft (?:office|word|excel|powerpoint)|^(?:word|excel|powerpoint) (?:document|presentation)$|normal\.dot|python-docx|^doctype\b|^begin:?\s?v[a-z]+$|^(?:\w+ image )?\d+ ?x ?\d+$`)
var boilerplate = regexp.MustCompile(`(?i)copyright|all rights reserved|©|licen[cs]ed? under|governed by|\bissn\b|\bvol(?:ume)?\b.*\b(?:issue|no|pages?)\b|^old draft`)

// usable rejects text that cannot support a name at all.
func usable(text string) bool {
	if !evidence.Meaningful(text) || strings.ContainsAny(text, "@\\") || pathLike.MatchString(text) || linkLike.MatchString(text) ||
		technical.MatchString(text) || IsGenericTitle(text) || invalidDate(text) {
		return false
	}
	words, single, content := terms(text), 0, false
	for _, w := range words {
		if utf8.RuneCountInString(w) == 1 {
			single++
		}
		content = content || !placeholder[w] && !connectors[w] && strings.ContainsFunc(w, unicode.IsLetter)
	}
	// Letter-spaced headings arrive as single characters without word breaks.
	return content && single < len(words) && (len(words) < 6 || single*10 < len(words)*6)
}

func invalidDate(text string) bool {
	return slices.ContainsFunc(day.FindAllString(text, -1), func(s string) bool {
		_, err := time.Parse(time.DateOnly, s)
		return err != nil
	})
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

var placeholder = wordSet("copyright all rights reserved confidential template draft page slide sheet untitled document scan image photo file blank none unknown")
var kindWords = wordSet(`invoice receipt statement minutes report memo memorandum letter agenda notes form application contract agreement schedule
 summary introduction contents background title subject matter date time venue abstract author authors section chapter appendix annex information
 data table list documents files version revised copy annual monthly weekly daily number pages article page document
 january february march april may june july august september october november december`)

// classify marks names that are true of many files.
func classify(role evidence.Role, text string) NameClass {
	words := keyTerms(text)
	if role == evidence.RoleLabel || len(words) < 2 || boilerplate.MatchString(text) {
		return Generic
	}
	for _, w := range words {
		if !kindWords[w] && !placeholder[w] && strings.ContainsFunc(w, unicode.IsLetter) {
			return Informative
		}
	}
	return Generic
}

// ExplainUnified prints private evidence for deliberate local review.
func ExplainUnified(w io.Writer, in Input, limit int, ascii bool) {
	r := Unify(in, limit, ascii)
	fmt.Fprintf(w, "M3.5 identity=%s type=%s subject=%s name=%s action=%s reason=%q eligible=%t\n", r.Identity, r.Type, r.Subject, r.Name, r.Action, r.Reason, r.Eligible)
	for _, p := range r.Pool[:min(3, len(r.Pool))] {
		fmt.Fprintf(w, "  %s class=%s rank=%.2f\n", p.Base, p.Class, p.Rank)
		for _, f := range p.Support[:min(6, len(p.Support))] {
			fmt.Fprintf(w, "    %q %s %s partial=%t %q\n", f.Producer, f.Origin, f.Role, f.Partial, evidence.Clip(f.Text, 100))
		}
		if len(p.Variants) > 0 {
			fmt.Fprintf(w, "    also: %s\n", strings.Join(p.Variants[:min(3, len(p.Variants))], ", "))
		}
		for _, c := range p.Conflicts {
			fmt.Fprintf(w, "    conflict: %s\n", c)
		}
	}
}

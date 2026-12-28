package ocr

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// layout is M4c's reading of one page: which words are its subject, who issued
// it, what kind of document it is, and what identifies it. The M4b.1 selection
// in facts.go is frozen for comparison and still feeds the older previews.
//
// A line earns or loses Merit for a few visible reasons, all of them listed in
// Why. The amounts were set by hand on the tuning pages.
func layout(lines []line, engine string, page int, back affine, partial bool) []evidence.Item {
	body := bodyHeight(lines)
	if body == 0 {
		return nil
	}
	p := newPage(lines, body)
	var out []evidence.Item
	add := func(role evidence.Role, b block, text string, merit float64, strength evidence.Strength, why ...string) {
		if text = clean(text); text == "" || slices.ContainsFunc(out, func(i evidence.Item) bool { return i.Role == role && strings.EqualFold(i.Text, text) }) {
			return
		}
		box := back.box(b.x0, b.y0, b.x1, b.y1)
		out = append(out, evidence.Item{
			Fact:    evidence.Fact{Producer: "ocr:" + engine, Role: role, Origin: evidence.OriginInferred, Text: text, Reliability: round(b.trust()), Partial: partial},
			Channel: evidence.ChannelRecognised, Strength: strength, Measure: fmt.Sprintf("%d of %d telling words reliable, confidence %.2f", b.trusted, max(1, b.words-b.small), b.confidence),
			Merit: round(merit), Method: Version, Place: &evidence.Place{Page: page, Box: &box}, Why: why,
		})
	}
	taken := map[int]bool{}
	for _, b := range p.subjects() {
		overlaps := false
		for i := b.from; i < b.to; i++ {
			overlaps = overlaps || taken[i]
		}
		if overlaps || len(taken) > 0 && b.merit < 0 {
			continue
		}
		for i := b.from; i < b.to; i++ {
			taken[i] = true
		}
		strength := evidence.Weak
		if b.trust() >= .6 && b.trusted >= 2 && b.merit >= 1 {
			strength = evidence.Fair
			if b.trust() >= .8 && b.merit >= 2.5 && !partial {
				strength = evidence.Strong
			}
		}
		role := evidence.RoleHeading
		if len(out) == 0 && b.merit >= 1.5 {
			role = evidence.RoleTitle
		}
		add(role, b.block, b.text, b.merit, strength, b.why...)
		if len(out) == maxSubjects {
			break
		}
	}
	p.details(add)
	return out
}

const maxSubjects = 5

// block is a run of adjacent lines read as one phrase.
type block struct {
	line
	from, to int
}

type subject struct {
	block
	merit float64
	why   []string
}

type pageView struct {
	lines          []line
	body           float64
	x0, y0, x1, y1 float64
	shouting       bool // most of the page is in capitals
	repeated       map[string]int
}

func newPage(lines []line, body float64) *pageView {
	lines = slices.Clone(lines)
	for i := range lines {
		// A clear number is neither a reliable word nor a doubtful one.
		if l := &lines[i]; l.confidence >= trust {
			for _, w := range strings.Fields(l.text) {
				if strings.ContainsFunc(w, unicode.IsDigit) && !strings.ContainsFunc(w, unicode.IsLetter) {
					l.small++
				}
			}
			l.small = min(l.small, l.words-l.trusted)
		}
	}
	p := &pageView{lines: lines, body: body, x0: lines[0].x0, y0: lines[0].y0, x1: lines[0].x1, y1: lines[0].y1, repeated: map[string]int{}}
	loud, sure := 0, 0
	for _, l := range lines {
		p.x0, p.y0, p.x1, p.y1 = min(p.x0, l.x0), min(p.y0, l.y0), max(p.x1, l.x1), max(p.y1, l.y1)
		p.repeated[strings.ToLower(clean(l.text))]++
		if l.trusted > 0 {
			sure++
			if capitals(l.text) {
				loud++
			}
		}
	}
	p.shouting = loud*2 > sure
	return p
}

// capitals reports text set in upper case throughout.
func capitals(text string) bool {
	upper, lower := 0, 0
	for _, r := range text {
		if unicode.IsUpper(r) {
			upper++
		} else if unicode.IsLower(r) {
			lower++
		}
	}
	return upper >= 4 && lower*8 <= upper
}

var (
	fieldName   = regexp.MustCompile(`^[^:]{2,40}:\s*$|^[^:]{2,28}:\s+\S`)
	fieldWord   = regexp.MustCompile(`(?i)^(?:project (?:code|name|leader|no|number)|authors?|date|division|region|brand name|initiation date|from|to|cc|copies|attention|attn|adresse|address|telephone|téléphone|signature|approved by)\b`)
	subjectLine = regexp.MustCompile(`(?i)^(?:re|subject|title|objet|titre|project title|sujet)\s*[:.]\s*(\S.{5,})$`)
	bullet      = regexp.MustCompile(`^(?:[-•*·▪☐□○]|\(?[0-9]{1,2}[.)]|\(?[a-zA-Z][.)])\s`)
	address     = regexp.MustCompile(`(?i)\b(?:street|avenue|road|suite|floor|p\.?\s?o\.? box|jalan|jln|taman|lorong|lot|kawasan|seksyen|rue|boulevard|bd|cedex|bp|allée|impasse|chaussée)\b|\b(?:tel|fax|gst|sst|tva|siret|ssm|co\.? ?reg|reg\.? ?no)\b|\b\d{5}\b`)
	instruction = regexp.MustCompile(`(?i)\b(?:please|see reverse|read (?:reverse|carefully|before)|return (?:this|to)|use separate|note|fill(?:ed)? (?:in|out)|attach|check (?:one|box)|cocher|veuillez|merci de|à remplir|a remplir|à retourner|à compléter|réservé|remplir|joindre|click|sign in|sign up|subscribe|learn more|read more|thank)\b`)
	documentish = regexp.MustCompile(`(?i)\b(?:report|form|plan|study|review|agenda|minutes|request|application|agreement|contract|proposal|summary|programme?|specifications?|survey|inventory|schedule|certificate|manual|guide|policy|statement|budget|query|amendment|registration|initiation|analysis|strategy|newsletter|menu|catalogue|catalog|sheet|formulaire|demande|dossier|fiche|rapport|attestation|inscription|candidature|contrat|convention|déclaration|declaration|autorisation|questionnaire|bulletin|étude|bilan|enquête|programme|résultats|calendrier|règlement)\b`)
	registered  = regexp.MustCompile(`\s*\(?\s*\b\d{5,7}\s*[-–]\s*[A-Z]\b\s*\)?|\s*\(\s*[A-Z]{0,2}\d{6,}[^)]*\)?|\s*\(?\b(?:19|20)\d{10}\b\)?`)
	school      = regexp.MustCompile(`(?i)\b(?:universit(?:y|é|e|ies)|[ée]cole|school|college|coll[èe]ge|lyc[ée]e|commune|mairie|ville|clinic|clinique|h[ôo]pital|hospital|bank|banque|office)\b`)
	greeting    = regexp.MustCompile(`(?i)^(?:dear|cher|chère|madame|monsieur|hello|hi)\b`)
	person      = regexp.MustCompile(`(?i)^(?:nom|prénom|prenom|name|first name|surname|mr|mrs|ms|dr|m\.|mme)\b`)
)

// subjects rates every phrase that could be the subject, best first.
func (p *pageView) subjects() []subject {
	var out []subject
	for i := range p.lines {
		l := p.lines[i]
		if s, ok := p.rate(block{l, i, i + 1}); ok {
			out = append(out, s)
		}
		joined := l
		for j := i + 1; j < len(p.lines) && j < i+4; j++ {
			prev, next := p.lines[j-1], p.lines[j]
			if !p.continues(l, prev, next) {
				break
			}
			total := float64(joined.words + next.words)
			joined.confidence = (joined.confidence*float64(joined.words) + next.confidence*float64(next.words)) / max(1, total)
			joined.text += " " + next.text
			joined.x0, joined.y0, joined.x1, joined.y1 = min(joined.x0, next.x0), min(joined.y0, next.y0), max(joined.x1, next.x1), max(joined.y1, next.y1)
			joined.words, joined.trusted, joined.small = joined.words+next.words, joined.trusted+next.trusted, joined.small+next.small
			joined.height = min(joined.height, next.height)
			if s, ok := p.rate(block{joined, i, j + 1}); ok {
				// The whole of a wrapped heading beats its parts.
				s.merit += .3
				s.why = append(s.why, "wrapped lines")
				out = append(out, s)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b subject) int {
		if c := cmp.Compare(b.merit, a.merit); c != 0 {
			return c
		}
		return cmp.Compare(a.from, b.from)
	})
	return out
}

// continues reports that next carries on the phrase that began with first.
func (p *pageView) continues(first, prev, next line) bool {
	h := first.height
	if next.height < .8*h || next.height > 1.25*h || next.y0-prev.y1 > 1.1*h || next.y0 < prev.y0 {
		return false
	}
	left, middle := next.x0-first.x0, (next.x0+next.x1-first.x0-first.x1)/2
	if max(left, -left) > 2*h && max(middle, -middle) > 2*h {
		return false
	}
	if h >= 1.2*p.body {
		return true
	}
	// At the size of ordinary text only a centred block in capitals is safe.
	return capitals(first.text) && capitals(next.text) && !p.shouting && max(middle, -middle) <= 2*h && !strings.Contains(first.text, ":") && next.words > 1
}

func (p *pageView) rate(b block) (subject, bool) {
	s := subject{block: b}
	if m := subjectLine.FindStringSubmatch(s.text); m != nil {
		s.text = m[1]
		s.merit += 1
		s.why = append(s.why, "labelled as the subject")
	}
	s.text = clean(registered.ReplaceAllString(s.text, " "))
	if !presentable(s.text) || s.trusted == 0 || justKind(s.text) {
		return s, false
	}
	give := func(points float64, why string) {
		s.merit += points
		s.why = append(s.why, why)
	}
	words := strings.Fields(s.text)
	n := len(words)
	size := s.height / p.body
	if size >= 1.15 {
		give(min(3, 2.4*(size-1)+.4), fmt.Sprintf("letters %.1f times the usual size", size))
	} else if size < .85 {
		give(-.6, "small print")
	}
	if height := p.y1 - p.y0; height > 0 {
		if top := (s.y0 - p.y0) / height; top < .12 {
			give(1, evidence.WhyTop)
		} else if top < .3 {
			give(.6, evidence.WhyNearTop)
		} else if top > .8 {
			give(-.6, "at the bottom")
		}
	}
	if capitals(s.text) && !p.shouting && n >= 2 {
		give(.7, "capitals")
	}
	if width := p.x1 - p.x0; width > 0 && n >= 2 {
		middle := ((s.x0+s.x1)/2 - (p.x0+p.x1)/2) / width
		if max(middle, -middle) < .06 && s.x1-s.x0 < .8*width {
			give(.4, "centred")
		}
	}
	if p.alone(b) && n >= 2 {
		give(.4, "set apart")
	}
	if documentish.MatchString(s.text) && n >= 2 && n <= 14 {
		give(.8, "reads like a title")
	}
	first, _ := utf8.DecodeRuneInString(s.text)
	common := 0
	for _, w := range words {
		if w = strings.ToLower(w); english[w] || french[w] {
			common++
		}
	}
	switch {
	case unicode.IsLower(first):
		give(-1.4, "starts mid-sentence")
	case strings.HasSuffix(s.text, ".") && n > 3, n >= 9 && size < 1.3 && common*4 >= n:
		give(-1.2, "a sentence")
	}
	if colon := fieldName.MatchString(b.text) && (size < 1.6 || strings.HasSuffix(b.text, ":")); (colon || fieldWord.MatchString(s.text)) && !slices.Contains(s.why, "labelled as the subject") {
		give(-1.6, "a field of a form")
	}
	if bullet.MatchString(s.text) {
		give(-.6, "an item of a list")
	}
	if address.MatchString(s.text) {
		give(-1.8, "an address or registration")
	}
	if instruction.MatchString(s.text) {
		give(-1.2, "an instruction")
	}
	if !documentish.MatchString(s.text) && (company.MatchString(s.text) || school.MatchString(s.text)) {
		give(-.7, "the name of an organisation")
	}
	if greeting.MatchString(s.text) || person.MatchString(s.text) {
		give(-1, "a person")
	}
	if n == 1 {
		give(-.8, "a single word")
	}
	if digits := strings.Count(strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return '0'
		}
		return r
	}, s.text), "0"); digits*3 > utf8.RuneCountInString(s.text) {
		give(-1, "mostly digits")
	}
	if p.repeated[strings.ToLower(s.text)] > 1 {
		give(-.5, "repeated on the page")
	}
	if t := s.trust(); t < .8 {
		give(-3.5*(.8-t), "unreliable letters")
	}
	return s, true
}

// alone reports space above and below a block.
func (p *pageView) alone(b block) bool {
	above := b.from == 0 || b.y0-p.lines[b.from-1].y1 > .9*b.height || p.lines[b.from-1].y0 > b.y0
	below := b.to == len(p.lines) || p.lines[b.to].y0-b.y1 > .9*b.height || p.lines[b.to].y0 < b.y0
	return above && below
}

// details finds what identifies a page: issuer, kind, date, reference, model.
func (p *pageView) details(add func(role evidence.Role, b block, text string, merit float64, strength evidence.Strength, why ...string)) {
	owner, kind, when, ref := false, false, "", false
	dates := map[string]block{}
	for i, l := range p.lines {
		b := block{l, i, i + 1}
		sure := l.confidence >= trust
		if d := day(l.text); d != "" && sure && !sensitive(l.text) {
			dates[d] = b
			if when == "" && labelDay.MatchString(l.text) {
				when = d
			}
		}
		if m := labelRef.FindStringSubmatch(l.text); m != nil && !ref && sure && !sensitive(l.text) && strings.ContainsFunc(m[1], unicode.IsDigit) && day(m[1]) == "" {
			ref = true
			add(evidence.RoleIdentifier, b, m[1], 1, evidence.Fair, "labelled reference")
		}
		if !owner && i < 12 && l.words <= 9 && 2*l.trusted >= l.words && company.MatchString(l.text) {
			if name := clean(registered.ReplaceAllString(l.text, " ")); presentable(name) && !fieldName.MatchString(name) && !address.MatchString(name) {
				owner = true
				strength := evidence.Fair
				if l.trust() >= .8 {
					strength = evidence.Strong
				}
				add(evidence.RoleEntity, b, name, 1, strength, "names an organisation")
			}
		}
		for _, k := range kinds {
			if !kind && l.words <= 6 && sure && k.pattern.MatchString(l.text) {
				kind = true
				strength := evidence.Fair
				if justKind(l.text) {
					strength = evidence.Strong
				}
				add(evidence.RoleLabel, b, k.label, 1, strength, "names the kind of document")
			}
		}
	}
	switch {
	case when != "":
		add(evidence.RoleDate, dates[when], when, 1, evidence.Strong, "labelled date")
	case len(dates) == 1:
		for d, b := range dates {
			add(evidence.RoleDate, b, d, .5, evidence.Fair, "the only date")
		}
	}
	if !ref {
		p.models(add)
	}
}

var (
	modelMark = regexp.MustCompile(`^(?:[A-Z]{1,5}-?\d{2,5}[A-Z]{0,3}|[A-Z]{1,3}-\d{1,5}[A-Z]{0,3}|\d{1,4}[A-Z]{1,3}\d{0,3})$`)
	measure   = regexp.MustCompile(`(?i)^\d+(?:ml|cl|l|g|kg|mg|oz|lb|cm|mm|m|km|w|v|a|hz|mhz|ghz|gb|mb|tb|k|p|x\d*|am|pm|th|st|nd|rd|d|s|c|f|pc|pcs)$|^(?:a[0-9]|q[1-4]|h[1-6]|no\d+|rm\d+|p\d+|co2|h2o|covid-?19)$`)
)

// models finds a maker beside a model number, as printed on a device or box.
// The number alone is never enough, because plates and serials look the same.
func (p *pageView) models(add func(role evidence.Role, b block, text string, merit float64, strength evidence.Strength, why ...string)) {
	if len(p.lines) > 14 {
		return // a page of text, not a label
	}
	for i, l := range p.lines {
		if l.confidence < trust || sensitive(l.text) || contact.MatchString(l.text) || money.MatchString(l.text) || day(l.text) != "" {
			continue
		}
		mark := ""
		for _, w := range strings.Fields(l.text) {
			w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
			if modelMark.MatchString(w) && !measure.MatchString(w) {
				mark = w
				break
			}
		}
		if mark == "" {
			continue
		}
		b := block{l, i, i + 1}
		if l.words <= 5 && l.trusted > 0 {
			add(evidence.RoleIdentifier, b, l.text, 1, evidence.Fair, "a name beside a model number")
			return
		}
		for _, j := range []int{i - 1, i + 1} {
			if j < 0 || j >= len(p.lines) || l.words > 3 {
				continue
			}
			if o := p.lines[j]; o.trusted > 0 && o.trusted == o.words-o.small && o.words <= 3 && max(o.y0-l.y1, l.y0-o.y1) < 2*max(o.height, l.height) {
				add(evidence.RoleIdentifier, b, o.text+" "+mark, 1, evidence.Fair, "a name above or below a model number")
				return
			}
		}
	}
}

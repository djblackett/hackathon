package ocr

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

const maxFacts = 14

var (
	contact  = regexp.MustCompile(`(?i)@|\bwww\b|https?:|\b(?:tel|t[ée]l[ée]phone|phone|fax|mobile|courriel|e-?mail)\b`)
	private  = regexp.MustCompile(`(?i)\b(?:account|compte|card|carte|visa|mastercard|iban|swift|passport|passeport|licen[cs]e no|ssn|sin|nas|password|mot de passe|pin|birth|naissance|patient)\b`)
	money    = regexp.MustCompile(`(?i)(?:\b(?:rm|usd|cad|eur)\s?|[$€£]\s?)\d|\d[.,]\d\d\s*[$€£]?$|^(?:total|subtotal|sous-total|montant|amount|balance|change|cash)\b\PL*$`)
	longRun  = regexp.MustCompile(`\d[\d\s-]{7,}\d`)
	menu     = regexp.MustCompile(`(?i)^(?:home|file|edit|view|help|settings|search|menu|login|log in|sign in|cancel|ok|save|back|next|share|download|accueil|fichier|fichiers|aide|paramètres|rechercher|connexion|annuler|enregistrer|suivant|retour)\b`)
	columns  = regexp.MustCompile(`(?i)\b(?:qty|quantity|description|price|amount|total|tax|disc|uom|item|qté|quantité|désignation|prix|montant)\b`)
	courtesy = regexp.MustCompile(`(?i)\b(?:thank you|please come again|goods sold|not returnable|merci|à bientôt|all rights reserved|copyright|page \d+)\b|©`)
	company  = regexp.MustCompile(`(?i)\b(?:sdn\.?\s*bhd|bhd|ltd|limited|inc|incorporated|llc|plc|corp|corporation|company|gmbh|sarl|lt[ée]e|enterprises?|trading|restaurant|association|universit[yé]|department|d[ée]partement|minist[èe]re|ministry|committee|comit[ée]|council|conseil|institute?|agency|agence|society|soci[ée]t[ée]|laborator(?:y|ies)|laboratoires?|foundation|fondation|commission)\b`)
	labelRef = regexp.MustCompile(`(?i)\b(?:invoice|receipt|order|reference|r[ée]f[ée]rence|ref|facture|commande|bill|document|report|rapport|case|dossier|project|projet)\s*(?:number|num[ée]ro|no|n°|nº|id)?\s*[.:#]+\s*([a-z0-9][a-z0-9/-]{2,23})\b`)
	labelDay = regexp.MustCompile(`(?i)\b(?:date|dated|issued|le)\b`)
	isoDay   = regexp.MustCompile(`\b(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})\b`)
	shortDay = regexp.MustCompile(`\b(\d{1,2})[-/.](\d{1,2})[-/.](\d{4})\b`)
	nameDay  = regexp.MustCompile(`(?i)\b(?:(\d{1,2})(?:st|nd|rd|th|er)?\s+(?:of\s+)?(\pL{3,9})\.?|(\pL{3,9})\.?\s+(\d{1,2})(?:st|nd|rd|th)?),?\s+(\d{4})\b`)
)

// kinds of document that are announced in a short line of their own.
var kinds = []struct {
	pattern *regexp.Regexp
	label   string
}{
	{regexp.MustCompile(`(?i)\b(?:tax |sales )?invoice\b`), "invoice"},
	{regexp.MustCompile(`(?i)\bfacture\b`), "facture"},
	{regexp.MustCompile(`(?i)\breceipt\b`), "receipt"},
	{regexp.MustCompile(`(?i)\breçu\b`), "reçu"},
	{regexp.MustCompile(`(?i)\bpurchase order\b`), "purchase order"},
	{regexp.MustCompile(`(?i)\bstatement\b`), "statement"},
	{regexp.MustCompile(`(?i)\bmemo(?:randum)?\b`), "memorandum"},
	{regexp.MustCompile(`(?i)\bminutes of\b`), "minutes"},
	{regexp.MustCompile(`(?i)\bagenda\b`), "agenda"},
	{regexp.MustCompile(`(?i)\bquestionnaire\b`), "questionnaire"},
	{regexp.MustCompile(`(?i)\bcertificate?\b`), "certificate"},
	{regexp.MustCompile(`(?i)\bcontrat\b`), "contrat"},
	{regexp.MustCompile(`(?i)\bcontract\b`), "contract"},
}

// justKind reports a line that only announces the type of document. It becomes
// a label and part of a composed title, never a title.
func justKind(text string) bool {
	for _, k := range kinds {
		if rest := k.pattern.ReplaceAllString(text, ""); rest != text && !strings.ContainsFunc(cashOnly.ReplaceAllString(rest, ""), unicode.IsLetter) {
			return true
		}
	}
	return false
}

var cashOnly = regexp.MustCompile(`(?i)\b(?:tax|simplified|cash|official|no|number|copy)\b`)

var months = map[string]time.Month{}

func init() {
	for i, names := range []string{"january janvier jan janv", "february février fevrier feb févr", "march mars mar", "april avril apr avr", "may mai", "june juin jun", "july juillet jul juil", "august août aout aug", "september septembre sep sept", "october octobre oct", "november novembre nov", "december décembre decembre dec déc"} {
		for _, n := range strings.Fields(names) {
			months[n] = time.Month(i + 1)
		}
	}
}

// day returns an ISO date. Numeric dates whose day and month could be swapped
// are ignored, because a wrong date is worse than none.
func day(s string) string {
	valid := func(y, m, d int) string {
		t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if y < 1900 || y > time.Now().Year()+1 || int(t.Month()) != m || t.Day() != d {
			return ""
		}
		return t.Format(time.DateOnly)
	}
	number := func(s string) (n int) { fmt.Sscan(strings.TrimLeft(s, "0"), &n); return n }
	if m := isoDay.FindStringSubmatch(s); m != nil {
		return valid(number(m[1]), number(m[2]), number(m[3]))
	}
	if m := nameDay.FindStringSubmatch(s); m != nil {
		return valid(number(m[5]), int(months[strings.ToLower(m[2]+m[3])]), number(m[1]+m[4]))
	}
	if m := shortDay.FindStringSubmatch(s); m != nil {
		a, b, y := number(m[1]), number(m[2]), number(m[3])
		switch {
		case a > 12 || a == b:
			return valid(y, b, a)
		case b > 12:
			return valid(y, a, b)
		}
	}
	return ""
}

// heading is one or more adjacent lines set in similar letters.
type heading struct {
	text       string
	prominence float64
	trust      float64
	top        float64
	order      int
}

func (h heading) strong() bool { return h.prominence >= 1.25 && h.trust >= .6 }

// headings joins wrapped lines, then orders them by prominence.
func headings(lines []line) []heading {
	body := bodyHeight(lines)
	if body == 0 {
		return nil
	}
	top, bottom := lines[0].y0, lines[0].y1
	for _, l := range lines {
		top, bottom = min(top, l.y0), max(bottom, l.y1)
	}
	var out []heading
	for i := 0; i < len(lines); {
		l := lines[i]
		text, words, small, sure, tall := l.text, l.words, l.small, l.trusted, l.height
		j := i + 1
		for ; j < len(lines) && j < i+4 && l.height >= 1.2*body; j++ {
			prev, next := lines[j-1], lines[j]
			if next.height < .8*l.height || next.height > 1.25*l.height || next.y0-prev.y1 > 1.1*l.height || next.y0 < prev.y0 {
				break
			}
			if left, middle := next.x0-l.x0, (next.x0+next.x1-l.x0-l.x1)/2; max(left, -left) > 2*l.height && max(middle, -middle) > 2*l.height {
				break
			}
			text, words, small, sure = text+" "+next.text, words+next.words, small+next.small, sure+next.trusted
		}
		i = j
		if !presentable(text) || sure == 0 || justKind(text) {
			continue
		}
		if first, _ := utf8.DecodeRuneInString(text); unicode.IsLower(first) || strings.HasSuffix(text, ".") && words > 3 {
			tall = min(tall, body) // the middle or the end of a sentence
		}
		out = append(out, heading{text: text, prominence: tall / body, trust: float64(sure) / float64(max(1, words-small)), top: (l.y0 - top) / max(1, bottom-top), order: len(out)})
	}
	slices.SortStableFunc(out, func(a, b heading) int {
		if a.strong() != b.strong() {
			if a.strong() {
				return -1
			}
			return 1
		}
		if a.strong() {
			// Prefer clearly larger letters, then the higher position.
			if d := a.prominence - b.prominence; max(d, -d) > .15 {
				return cmp.Compare(b.prominence, a.prominence)
			}
		}
		return cmp.Compare(a.order, b.order)
	})
	return out
}

// presentable rejects lines that are private, incidental or unreadable.
func presentable(text string) bool {
	if n := len(strings.Fields(text)); n == 0 || n > 16 || utf8.RuneCountInString(text) > 140 {
		return false
	}
	if sensitive(text) {
		return false
	}
	if n := len(strings.Fields(text)); n <= 8 && 3*len(columns.FindAllString(text, 4)) >= 2*n || len(columns.FindAllString(text, 4)) >= 3 {
		return false // the head of a table
	}
	for _, re := range []*regexp.Regexp{contact, money, longRun, menu, courtesy} {
		if re.MatchString(text) {
			return false
		}
	}
	return true
}

// sensitive finds a value beside a private label. The label alone may be part
// of a title, as in "Patient Safety Review".
func sensitive(text string) bool {
	return private.MatchString(text) && strings.ContainsAny(text, ":#0123456789")
}

// clean drops leading and trailing words that are only noise.
func clean(text string) string {
	words := strings.Fields(text)
	noise := func(w string) bool {
		return !strings.ContainsFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	}
	for len(words) > 0 && noise(words[0]) {
		words = words[1:]
	}
	for len(words) > 0 && noise(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

// facts turns one page into bounded naming evidence. Everything is marked as
// inferred, so a name built only from recognised text always needs review.
func facts(lines []line, engine string, page int, partial bool) []evidence.Fact {
	producer := "ocr:" + engine
	if page > 0 {
		producer += fmt.Sprintf(" page %d", page)
	}
	var out []evidence.Fact
	add := func(role evidence.Role, text string, reliability float64, note string) {
		text = clean(text)
		if slices.ContainsFunc(out, func(f evidence.Fact) bool { return f.Text == text && f.Role != evidence.RoleLabel }) {
			return
		}
		if text != "" && len(out) < maxFacts {
			out = append(out, evidence.Fact{Producer: producer, Role: role, Origin: evidence.OriginInferred, Text: text, Reliability: round(reliability), Partial: partial, Note: note})
		}
	}
	ranked := headings(lines)
	owner, kind, when, ref := "", "", "", ""
	dates := map[string]bool{}
	for i, l := range lines {
		sure := l.confidence >= trust
		if d := day(l.text); d != "" && sure && !sensitive(l.text) {
			dates[d] = true
			if when == "" && labelDay.MatchString(l.text) {
				when = d
			}
		}
		if m := labelRef.FindStringSubmatch(l.text); m != nil && ref == "" && sure && !sensitive(l.text) && strings.ContainsFunc(m[1], unicode.IsDigit) && day(m[1]) == "" {
			ref = m[1]
		}
		if owner == "" && i < 12 && l.words <= 8 && 2*l.trusted >= l.words && company.MatchString(l.text) && presentable(l.text) {
			owner = clean(l.text)
		}
		for _, k := range kinds {
			if kind == "" && l.words <= 6 && sure && k.pattern.MatchString(l.text) {
				kind = k.label
			}
		}
	}
	if when == "" && len(dates) == 1 {
		for d := range dates {
			when = d
		}
	}
	subject := owner
	if subject == "" && len(ranked) > 0 && (ranked[0].strong() || ranked[0].top < .15) && ranked[0].trust >= .6 {
		subject = clean(ranked[0].text)
	}
	if subject != "" && kind != "" {
		name := subject
		if !strings.Contains(strings.ToLower(subject), kind) {
			name += " " + kind
		}
		if when != "" {
			name += " " + when
		} else if ref != "" {
			name += " " + ref
		}
		if name != subject {
			add(evidence.RoleTitle, name, .75, "composed from the issuer or heading, document type and date")
		}
	}
	for i, h := range ranked[:min(6, len(ranked))] {
		switch {
		case h.strong() && i == 0:
			add(evidence.RoleTitle, h.text, .85*h.trust, "largest text")
		case h.strong():
			add(evidence.RoleHeading, h.text, .6*h.trust, "large text")
		case h.trust >= .5:
			add(evidence.RoleLine, h.text, .8*h.trust*(1-.08*float64(i)), "")
		}
	}
	if owner != "" {
		add(evidence.RoleEntity, owner, .8, "organisation name")
	}
	if kind != "" {
		add(evidence.RoleLabel, kind, .8, "document type")
	}
	if ref != "" {
		add(evidence.RoleIdentifier, ref, .7, "labelled reference")
	}
	if when != "" {
		add(evidence.RoleDate, when, .7, "")
	}
	return out
}

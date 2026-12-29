// Package docfacts reads what a document says about itself and about others:
// labelled ids, stated versions and dates, and the organisations it names. It
// works by fixed rules on text that was read already, uses no model, opens no
// file and starts no program.
//
// Ids of accounts, cards and persons are never taken. The rules cannot know
// every such number, so whatever might be one is used for a single run and
// marked as not to be kept.
package docfacts

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

// Scheme names the rules. Records of different schemes are never compared.
const Scheme = "facts-1"

const (
	// MostIDs bounds one record. Ids of its own come first.
	MostIDs   = 256
	mostOrgs  = 32
	mostPages = 512
	titleSize = 40 // cells at the beginning that may describe the document
	fewWords  = 20 // on a page, for its hash
)

// Seal is the hash of an id.
func Seal(id string, key []byte) uint64 { return textprint.Hash(key, 'I', normal(id)) }

// normal makes ways of writing one id equal, and nothing else: leading zeros
// and separators can be all that differs between two ids.
func normal(id string) string { return strings.ToUpper(norm.NFKC.String(textprint.Tidy(id))) }

type reader struct {
	key   []byte
	out   relate.Facts
	kind  int // in kinds, or -1
	seen  map[string]int
	ids   []found
	orgs  map[uint64]bool
	when  map[relate.Day]bool
	plain map[relate.Day]bool // dates that stand alone
}

type found struct {
	relate.StatedID
	value string
}

// Read returns the facts of a document.
func Read(d textprint.Document, key []byte) relate.Facts {
	r := &reader{key: key, kind: -1, seen: map[string]int{}, orgs: map[uint64]bool{}, when: map[relate.Day]bool{}, plain: map[relate.Day]bool{}}
	r.out = relate.Facts{Scheme: Scheme, Key: textprint.KeyID(key), Recognised: d.Recognised, Whole: d.Outcome == relate.Whole || d.Outcome == ""}
	cells := split(d)
	head := cells[:min(len(cells), titleSize)]
	r.findKind(head, d.Running)
	r.findOrgs(cells, head)
	for i, c := range cells {
		next := ""
		if i+1 < len(cells) {
			next = cells[i+1]
		}
		r.findIDs(c, next, i < titleSize)
		if !r.out.Withheld && personal.MatchString(c) {
			r.out.Withheld = true
		}
	}
	r.settleIDs()
	r.findVersions(head, d.Running)
	r.findHistory(cells)
	r.findDates(head)
	r.sums(d)
	r.pages(d)
	r.stored(d.Stored)
	return r.out
}

// split cuts lines at wide gaps, because title blocks often have two columns.
func split(d textprint.Document) (out []string) {
	for _, b := range d.Blocks {
		for line := range strings.Lines(b.Text) {
			for _, part := range columns.Split(strings.TrimSpace(untabbed(line)), -1) {
				if part = textprint.Tidy(part); part != "" {
					out = append(out, part)
				}
			}
		}
	}
	return out
}

var columns = regexp.MustCompile(` {3,}`)

// untabbed puts spaces for tabs, up to every eighth place.
func untabbed(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	n := 0
	for _, c := range s {
		if c == '\t' {
			for ok := true; ok; ok = n%8 != 0 {
				b.WriteByte(' ')
				n++
			}
			continue
		}
		b.WriteRune(c)
		n++
	}
	return b.String()
}

func words(s string) int { return len(strings.Fields(s)) }

func (r *reader) findKind(head, running []string) {
	for _, c := range slices.Concat(head[:min(len(head), 16)], running) {
		if words(c) > 8 || strings.HasSuffix(c, ".") {
			continue
		}
		if before, _, field := strings.Cut(c, ":"); field && !strings.EqualFold(before, "subject") {
			continue // a label with a value says nothing about the document
		}
		if bare.MatchString(c) && words(c) > 1 {
			continue
		}
		for i, k := range kinds {
			if k.pattern.MatchString(c) {
				r.kind, r.out.Kind = i, k.name
				return
			}
		}
	}
}

func (r *reader) own() relate.IDType {
	if r.kind < 0 {
		return ""
	}
	return kinds[r.kind].own
}

// organisation returns the hash of a name that is certainly not a person's.
func (r *reader) organisation(name string) uint64 {
	name = strings.ReplaceAll(norm.NFKC.String(name), ".", "")
	var out []string
	sure := false
	for _, w := range strings.FieldsFunc(name, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '&' && c != '\'' && c != '-'
	}) {
		w = strings.ToLower(w)
		switch form, ok := legal[w]; {
		case w == "the" && len(out) == 0:
			continue
		case w == "and" || w == "&" || w == "et":
			w = "&"
		case ok:
			sure = true
			if form != "" {
				w = form
			}
		}
		out = append(out, w)
	}
	if !sure || len(out) < 2 || len(out) > 9 {
		return 0
	}
	return textprint.Hash(r.key, 'O', out...)
}

func (r *reader) findOrgs(cells, head []string) {
	add := func(h uint64) {
		if h != 0 && len(r.orgs) < mostOrgs {
			r.orgs[h] = true
		}
	}
	buys := r.out.Kind == "purchase order"
	var first uint64
	for i, c := range head {
		if m := orgLabel.FindStringSubmatch(c); m != nil {
			name, _, _ := strings.Cut(m[2], ",")
			h := r.organisation(name)
			add(h)
			// Whoever sells issues invoices, and whoever buys issues orders.
			switch strings.ToLower(m[1]) {
			case "buyer", "purchaser", "ordered by", "acheteur":
				if buys && r.out.Issuer == 0 {
					r.out.Issuer = h
				}
			case "supplier", "vendor", "seller", "fournisseur", "vendeur":
				if !buys && r.out.Issuer == 0 {
					r.out.Issuer = h
				}
			case "issued by", "issuer", "from", "publisher", "published by", "émetteur":
				if r.out.Issuer == 0 {
					r.out.Issuer = h
				}
			}
			continue
		}
		if i < 6 && first == 0 && words(c) <= 8 && !strings.ContainsAny(c, ":") && capital.MatchString(c) && !strings.HasSuffix(c, "?") {
			if first = r.organisation(c); first != 0 {
				add(first)
			}
		}
	}
	if r.out.Issuer == 0 {
		r.out.Issuer = first
	}
	for _, c := range cells {
		if len(r.orgs) >= mostOrgs {
			break
		}
		if !capital.MatchString(c) && !strings.ContainsAny(c, "LICPGSBA") {
			continue
		}
		for _, name := range inText.FindAllString(c, 4) {
			// Only such words go, because two firms can share the end of a name.
			for {
				w, rest, _ := strings.Cut(name, " ")
				if !opening[strings.ToLower(w)] {
					break
				}
				name = strings.TrimSpace(rest)
			}
			add(r.organisation(name))
		}
	}
	for h := range r.orgs {
		r.out.Orgs = append(r.out.Orgs, h)
	}
	slices.Sort(r.out.Orgs)
}

var (
	date   = regexp.MustCompile(`^(?:\d{4}[-/.]\d{1,2}(?:[-/.]\d{1,2})?|\d{1,2}[-/.]\d{1,2}[-/.]\d{2,4}|\d{1,2}[/]\d{4})$`)
	amount = regexp.MustCompile(`^\d{1,3}(?:[.,]\d{3})*[.,]\d{1,3}$`)
	iban   = regexp.MustCompile(`^[A-Z]{2}\d{2}[A-Z\d]{11,30}$`)
	social = regexp.MustCompile(`^\d{3}-\d{2}-\d{4}$|^\d{2}-\d{7}$`)
	// phone numbers as written in North America, and with the 0 that begins them elsewhere
	phone   = regexp.MustCompile(`^(?:1[-.])?\d{3}[-.]\d{3}[-.]\d{4}$|^0\d{1,4}(?:[-.]\d{1,4}){2,6}$`)
	uuid    = regexp.MustCompile(`(?i)^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
	hexes   = regexp.MustCompile(`(?i)^[0-9a-f]{24,}$`)
	digits  = regexp.MustCompile(`\d`)
	letters = regexp.MustCompile(`\p{L}`)
)

// fit checks a value. A plain one follows a label that announces it. Others
// stand in a sentence and must look like an id by themselves.
func fit(v string, plain bool) bool {
	n := len(digits.FindAllString(v, -1))
	switch {
	case n == 0 || len(v) < 3 || len(v) > 40 && !uuid.MatchString(v), date.MatchString(v), amount.MatchString(v):
		return false
	case plain:
		return true
	}
	return n >= 2 && len(v) >= 5 && (letters.MatchString(v) || strings.ContainsAny(v, "-/")) && !ordinalWord.MatchString(v)
}

var ordinalWord = regexp.MustCompile(`(?i)^\d+(?:st|nd|rd|th|kg|km|mm|cm|ml|mb|gb|kb|am|pm|er|e|s|x\d+)$|^\d+-\p{L}+$`)

// secret values are never taken, whatever stands before them.
func secret(v string) bool {
	u := strings.ToUpper(v)
	if iban.MatchString(u) || social.MatchString(v) || phone.MatchString(v) || hexes.MatchString(v) || strings.Contains(v, "@") {
		return true
	}
	if n := len(v); n >= 20 && !uuid.MatchString(v) && strings.ToUpper(v) != v && strings.ToLower(v) != v {
		return true // mixed letters without a pattern, as in keys
	} else if n >= 24 && !uuid.MatchString(v) && strings.Contains(v, "_") {
		return true
	}
	return luhn(v)
}

// luhn recognises numbers of payment cards by their check digit.
func luhn(v string) bool {
	sum, n := 0, 0
	for i := len(v) - 1; i >= 0; i-- {
		c := v[i]
		if c == '-' || c == ' ' {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
		d := int(c - '0')
		if n%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		n++
	}
	return n >= 13 && n <= 19 && sum%10 == 0
}

func (r *reader) add(t relate.IDType, v string, role relate.Role, verb relate.Verb, title bool) {
	if secret(v) {
		return
	}
	if m := reviseID.FindStringSubmatch(v); m != nil && role == relate.Own && fit(m[1], true) {
		n, _ := strconv.Atoi(m[2])
		r.out.Versions = append(r.out.Versions, relate.Stamp{Class: "revision", Number: []int{n}})
		v = m[1]
	}
	v = normal(v)
	at := "text"
	if title {
		at = "title block"
	}
	n := len(digits.FindAllString(v, -1))
	f := found{relate.StatedID{Type: t, Value: textprint.Hash(r.key, 'I', v), Role: role, Verb: verb, At: at, Weak: len(v) <= 3 || !letters.MatchString(v) && len(v) <= 5}, v}
	if t == relate.IDCase || t == relate.IDTransaction || uuid.MatchString(v) || n >= 9 && !letters.MatchString(v) && t != relate.IDPublication {
		r.out.Withheld = true
	}
	k := string(t) + "\x00" + v
	if i, ok := r.seen[k]; ok {
		old := &r.ids[i]
		// What it says of itself counts more than a mention further down.
		if old.Role != relate.Own && (role == relate.Own || old.Role == relate.Unsure && role == relate.Refers || verb != relate.Names && old.Verb == relate.Names) {
			f.At = old.At
			r.ids[i] = f
		}
		return
	}
	if len(r.ids) >= 4*MostIDs {
		r.out.Dropped++
		return
	}
	r.seen[k] = len(r.ids)
	r.ids = append(r.ids, f)
}

func (r *reader) findIDs(c, next string, title bool) {
	if m := draftID.FindAllStringSubmatch(c, -1); m != nil {
		for _, m := range m {
			role := relate.Refers
			if n, _ := strconv.Atoi(m[2]); title && words(c) <= 3 && !strings.ContainsAny(c, "[") {
				role = relate.Own
				r.out.Versions = append(r.out.Versions, relate.Stamp{Class: "draft", Number: []int{n}})
			}
			r.add(relate.IDPublication, m[1], role, relate.Names, title)
		}
		return
	}
	verb := relate.Names
	from := len(c)
	for _, v := range verbs {
		if at := v.pattern.FindStringIndex(c); at != nil && speaker.MatchString(c[:at[0]]) {
			verb, from = v.verb, at[0]
			break
		}
	}
	verbAt := func(at int) relate.Verb {
		if at >= from {
			return verb
		}
		return relate.Names
	}
	if title && verb != relate.Names {
		if m := numbersOnly.FindStringSubmatchIndex(c); m != nil {
			r.add(relate.IDPublication, "RFC"+c[m[2]:m[3]], relate.Refers, verb, title)
			for rest := c[m[3]:]; ; {
				f := further.FindStringSubmatchIndex(rest)
				if f == nil || !onlyDigits(rest[f[2]:f[3]]) {
					return
				}
				r.add(relate.IDPublication, "RFC"+rest[f[2]:f[3]], relate.Refers, verb, title)
				rest = rest[f[3]:]
			}
		}
	}
	for _, m := range written.FindAllStringSubmatchIndex(c, -1) {
		r.add(relate.IDPublication, "RFC"+c[m[2]:m[3]], relate.Refers, verbAt(m[2]), title)
	}
	text := c
	joined := false
	if bare.MatchString(c) && oneValue.MatchString(next) && !strings.Contains(next, " ") && digits.MatchString(next) {
		text, joined = strings.TrimRight(c, ":# ")+": "+next, true
	}
	if !digits.MatchString(text) {
		return
	}
	last := 0
	for pos := 0; pos < len(text); {
		m := labelled.FindStringSubmatchIndex(text[pos:])
		if m == nil {
			return
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += pos
			}
		}
		which := 0
		for m[2+2*which] < 0 {
			which++
		}
		g := 2 + 2*len(labels)
		start := m[2+2*which]
		name := strings.ToLower(text[start:m[3+2*which]])
		said, sep, v := strings.TrimSpace(text[m[g]:m[g+1]]), text[m[g+2]:m[g+3]], text[m[g+4]:m[g+5]]
		plain := said != "" || strings.ContainsAny(sep, ":#") || strings.HasPrefix(name, "request")
		before := text[last:start]
		pos, last = m[g+1], m[g+1]
		if pos <= start {
			pos = start + 1
		}
		if private.MatchString(before) || private.MatchString(said) {
			pos = max(pos, m[g+5])
			continue
		}
		t := labels[which].id
		if !fit(v, plain) || plain && said == "" && !strings.ContainsAny(v, "-/_") && !letters.MatchString(v) && len(v) < 4 {
			continue
		}
		end := m[g+5]
		if strings.HasPrefix(text[end:], "%") || strings.HasPrefix(text[end:], " %") {
			continue
		}
		if strings.HasPrefix(name, "request") {
			name = "rfc"
		}
		switch name {
		case "rfc":
			if !onlyDigits(v) {
				continue
			}
			v = "RFC" + v
		case "part":
			if !plain {
				continue
			}
		}
		if t == relate.IDCase && !plain {
			continue // cases and applications are ordinary words
		}
		role := r.role(t, name, text, before, start, title, plain)
		if joined && role == relate.Refers && start == 0 && t == r.own() && title {
			role = relate.Own
		}
		vb := verbAt(start)
		if vb != relate.Names {
			role = relate.Refers
		}
		r.add(t, v, role, vb, title)
		pos, last = end, end
		for role != relate.Own {
			f := further.FindStringSubmatchIndex(text[end:])
			if f == nil || !fit(text[end+f[2]:end+f[3]], false) || shape(text[end+f[2]:end+f[3]]) != shape(v) {
				break
			}
			r.add(t, text[end+f[2]:end+f[3]], role, vb, title)
			end += f[3]
			pos, last = end, end
		}
	}
}

// shape is the pattern of an id, for values of one list.
func shape(v string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case unicode.IsDigit(c):
			return -1
		case unicode.IsLetter(c):
			return 'a'
		}
		return c
	}, v)
}

func onlyDigits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// role decides whose id it is. Only the title block can state the own one.
func (r *reader) role(t relate.IDType, name, text, before string, start int, title, plain bool) relate.Role {
	switch {
	case t.Context():
		return relate.Unsure
	case backward.MatchString(before):
		return relate.Refers
	case !title:
		return relate.Refers
	}
	// A field begins its line or follows another field.
	field := plain && words(before) <= 1 || start <= 1
	if !field && words(text) > 8 {
		return relate.Refers
	}
	own := r.own()
	switch {
	case t == own:
		return relate.Own
	case name == "rfc" && start <= 1 && plain, t == relate.IDDocument && field, t == relate.IDReference && field:
		return relate.Own
	case t == relate.IDReport && field && own == "":
		return relate.Own
	case own != "" || r.kind >= 0 || !field:
		return relate.Refers
	}
	return relate.Unsure
}

func (r *reader) settleIDs() {
	first := map[relate.IDType]int{}
	for i := range r.ids {
		if f := &r.ids[i]; f.Role == relate.Own {
			j, twice := first[f.Type]
			if !twice {
				first[f.Type] = i
				continue
			}
			// Two answers are none.
			r.out.Rivals = true
			f.Role, r.ids[j].Role = relate.Unsure, relate.Unsure
		}
	}
	slices.SortStableFunc(r.ids, func(a, b found) int { return rank(a.StatedID) - rank(b.StatedID) })
	if n := len(r.ids) - MostIDs; n > 0 {
		r.out.Dropped += n
		r.ids = r.ids[:MostIDs]
	}
	for _, f := range r.ids {
		r.out.IDs = append(r.out.IDs, f.StatedID)
	}
}

func rank(i relate.StatedID) int {
	switch {
	case i.Role == relate.Own:
		return 0
	case i.Verb != relate.Names:
		return 1
	case i.At != "text":
		return 2
	}
	return 3
}

func stamp(class, number string) (relate.Stamp, bool) {
	s := relate.Stamp{Class: classes[strings.ToLower(class)]}
	if s.Class == "" {
		return s, false
	}
	if letters.MatchString(number) {
		if s.Class != "revision" && s.Class != "edition" || number != strings.ToUpper(number) {
			return s, false
		}
		s.Number = []int{-int(number[0]-'A') - 1}
		return s, true
	}
	for p := range strings.SplitSeq(number, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return s, false
		}
		s.Number = append(s.Number, n)
	}
	return s, true
}

func (r *reader) findVersions(head, running []string) {
	for _, c := range slices.Concat(head, running) {
		n := words(c)
		for _, m := range oldOne.FindAllStringSubmatch(c, -1) {
			if s, ok := stamp(m[1], m[2]); ok {
				r.out.Replaces = append(r.out.Replaces, s)
			}
		}
		if m := status.FindStringSubmatch(c); m != nil {
			switch strings.ToLower(m[1])[:2] {
			case "dr", "br", "pr":
				r.out.Status = relate.Draft
			case "re", "r\xc3":
				r.out.Status = relate.Revised
			default:
				r.out.Status = relate.Final
			}
		}
		if n > 10 || oldOne.MatchString(c) || strings.HasSuffix(c, ".") {
			continue
		}
		if m := stampAt.FindStringSubmatch(c); m != nil && !(strings.EqualFold(m[2], "v") && !strings.Contains(m[3], ".") && n == 1 && m[3] != strings.Trim(m[3], "0123456789")) {
			if s, ok := stamp(m[2], m[3]); ok {
				r.out.Versions = append(r.out.Versions, s)
			}
		} else if m := ordinal.FindStringSubmatch(c); m != nil {
			k, _ := strconv.Atoi(m[2])
			if m[1] != "" {
				k = slices.Index(places, strings.ToLower(m[1])) + 1
			}
			r.out.Versions = append(r.out.Versions, relate.Stamp{Class: "edition", Number: []int{k}})
		}
	}
	r.out.Versions = one(r.out.Versions)
	r.out.Replaces = distinct(r.out.Replaces)
}

func distinct(all []relate.Stamp) (out []relate.Stamp) {
	for _, s := range all {
		if !slices.ContainsFunc(out, func(t relate.Stamp) bool { return s.Class == t.Class && slices.Equal(s.Number, t.Number) }) {
			out = append(out, s)
		}
	}
	return out
}

// one keeps a class only if the document states one version of it.
func one(all []relate.Stamp) []relate.Stamp {
	all = distinct(all)
	n := map[string]int{}
	for _, s := range all {
		n[s.Class]++
	}
	return slices.DeleteFunc(all, func(s relate.Stamp) bool { return n[s.Class] > 1 })
}

func (r *reader) findHistory(cells []string) {
	for i, c := range cells {
		if !history.MatchString(c) {
			continue
		}
		var out []relate.Stamp
		for _, row := range cells[i+1 : min(len(cells), i+121)] {
			m := inTable.FindStringSubmatch(row)
			if m == nil || onlyDay.MatchString(row) {
				if words(row) > 40 {
					break
				}
				continue
			}
			// A plain number needs a word before it, or a row to itself.
			if m[1] == "" && !strings.Contains(m[2], ".") && words(row) > 1 {
				continue
			}
			class := "version"
			if strings.HasPrefix(strings.ToLower(m[1]), "rev") || strings.HasPrefix(strings.ToLower(c), "rev") && !strings.Contains(m[2], ".") {
				class = "revision"
			}
			if s, ok := stamp(class, m[2]); ok {
				out = append(out, s)
			}
		}
		if out = distinct(out); len(out) > 0 && len(out) <= 100 {
			r.out.History = out
		}
		return
	}
}

func day(m []string) (d relate.Day, ok bool) {
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
	month := func(s string) int {
		s = strings.ToLower(s)
		for i, p := range []string{"jan", "fe|fé", "mar", "ap|av", "may|mai", "jun|juin", "jul|juil", "aug|aoû", "sep", "oct", "nov", "dec|déc"} {
			for q := range strings.SplitSeq(p, "|") {
				if strings.HasPrefix(s, q) {
					return i + 1
				}
			}
		}
		return 0
	}
	switch {
	case m[0] != "":
		d = relate.Day{Year: n(m[0]), Month: n(m[1]), Day: n(m[2])}
	case m[3] != "":
		d = relate.Day{Year: n(m[5]), Month: month(m[4]), Day: n(m[3])}
	case m[6] != "":
		d = relate.Day{Year: n(m[8]), Month: month(m[6]), Day: n(m[7])}
	case m[9] != "":
		return relate.Day{Year: n(m[10]), Month: month(m[9])}, n(m[10]) > 1900
	default:
		a, b := n(m[11]), n(m[12])
		if a <= 12 && b <= 12 && a != b {
			return d, false // day and month cannot be told apart
		}
		d = relate.Day{Year: n(m[13]), Month: min(a, b), Day: max(a, b)}
	}
	return d, d.Year > 1900 && d.Year < 2200 && d.Month >= 1 && d.Month <= 12 && d.Day >= 1 && d.Day <= 31
}

// findDates takes the dates of issue. One that stands alone counts if no other
// does, and two different ones under one label cancel each other.
func (r *reader) findDates(head []string) {
	by := map[string][]relate.Day{}
	add := func(label string, d relate.Day) {
		if d.Label = label; !slices.Contains(by[label], d) {
			by[label] = append(by[label], d)
		}
	}
	var alone []relate.Day
	for _, c := range head {
		if m := labelDay.FindStringSubmatch(c); m != nil {
			if d, ok := day(m[2:]); ok {
				label := "issued"
				if renewed.MatchString(m[1]) {
					label = "revised"
				}
				add(label, d)
			}
		} else if m := onlyDay.FindStringSubmatch(c); m != nil {
			if d, ok := day(m[1:]); ok && !slices.Contains(alone, d) {
				alone = append(alone, d)
			}
		}
	}
	if len(alone) == 1 && len(by["issued"]) == 0 {
		add("issued", alone[0])
	}
	for _, label := range []string{"issued", "revised"} {
		if len(by[label]) == 1 {
			r.out.Dates = append(r.out.Dates, by[label][0])
		}
	}
}

// sums adds up keyed values of all letters and of all longer numbers.
func (r *reader) sums(d textprint.Document) {
	weight := map[rune]uint64{}
	sum := func(blocks []textprint.Block) (total uint64) {
		for _, b := range blocks {
			for _, c := range norm.NFKC.String(b.Text) {
				if !unicode.IsLetter(c) {
					continue
				}
				c = unicode.ToLower(c)
				w, ok := weight[c]
				if !ok {
					w = textprint.Hash(r.key, 'L', string(c))
					weight[c] = w
				}
				total += w
			}
		}
		return total
	}
	r.out.Letters = []uint64{sum(d.Blocks)}
	if d.Format == "epub" && len(d.Blocks) > 1 {
		n := 0
		for n < len(d.Blocks) && d.Blocks[n].Page == d.Blocks[0].Page {
			n++
		}
		if n < len(d.Blocks) && n <= 3 {
			r.out.Letters = append(r.out.Letters, sum(d.Blocks[n:]))
		}
	}
	for _, w := range textprint.Words(d) {
		switch {
		case !digits.MatchString(w) || strings.HasPrefix(w, "^"):
		case len(w) == 1:
			if i := w[0] - '0'; r.out.Small[i] < math.MaxUint16 {
				r.out.Small[i]++
			}
		default:
			r.out.Numbers += textprint.Hash(r.key, 'N', w)
		}
	}
}

func (r *reader) pages(d textprint.Document) {
	texts := d.PageTexts
	if len(texts) == 0 && d.Pages <= 1 && d.Class == textprint.Prose { // a page saved as text
		var b strings.Builder
		for _, x := range d.Blocks {
			b.WriteString(x.Text + "\n")
		}
		texts = []string{b.String()}
	}
	if len(texts) > mostPages {
		return
	}
	for _, p := range texts {
		w := textprint.Words(textprint.Document{Blocks: []textprint.Block{{Text: p}}})
		h := uint64(0)
		if len(w) >= fewWords {
			h = textprint.Hash(r.key, 'P', w...)
		}
		r.out.Pages = append(r.out.Pages, h)
	}
}

func (r *reader) stored(s textprint.Stored) {
	r.out.Saved, r.out.Edits, r.out.Earlier = s.Saved, s.Edits, s.Earlier
	for _, m := range s.Marks {
		r.out.Marks = append(r.out.Marks, textprint.Hash(r.key, 'M', m))
	}
	slices.Sort(r.out.Marks)
	r.out.Marks = slices.Compact(r.out.Marks)
}

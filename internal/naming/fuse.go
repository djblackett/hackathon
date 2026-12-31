package naming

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

// Level is how far a name narrows a file down. It says nothing about whether
// the name is right: that is Confidence.
type Level int

const (
	Unnamed     Level = 0
	Category    Level = 1 // true of many files: "castle", "invoice"
	Descriptive Level = 2 // says what this file is about
	Specific    Level = 3 // carries the file's own title, number, maker or date
)

func (l Level) String() string {
	return [...]string{"unidentified", "category", "descriptive", "specific"}[max(0, min(3, int(l)))]
}

// Goal chooses a naming policy. It never changes what counts as supported.
type Goal string

const (
	// GoalRecovery suggests the best supported name, even a plain category,
	// because "castle" is easier to find than "f0038271".
	GoalRecovery Goal = "recovery"
	// GoalDescriptive stays silent rather than suggest a bare category.
	GoalDescriptive Goal = "descriptive"
	// GoalSpecific also adds stored dates and other supported details.
	GoalSpecific Goal = "specific"
)

// ParseGoal accepts an empty string as the default.
func ParseGoal(s string) (Goal, error) {
	switch g := Goal(cmp.Or(s, string(GoalRecovery))); g {
	case GoalRecovery, GoalDescriptive, GoalSpecific:
		return g, nil
	}
	return "", fmt.Errorf("the naming goal must be recovery, descriptive or specific, not %q", s)
}

// Confidence bands describe the evidence. They are not probabilities.
const (
	High   = "high"   // independent sources agree
	Medium = "medium" // one good source, nothing against it
	Low    = "low"    // weak, damaged or disputed
)

// FuseOptions configures Fuse. The zero value is usable.
type FuseOptions struct {
	Goal  Goal
	Limit int
	ASCII bool
	// Mentions lists the recognisable things a phrase names. Without it, text
	// and pictures are not compared.
	Mentions func(string) []evidence.Inference
}

// Part is one claim inside a name. Every part has its own support, so nothing
// in a name rests on the combination alone.
type Part struct {
	Is      string           `json:"is"` // title, thing, place, kind, owner, identifier, date or description
	Text    string           `json:"text"`
	Channel evidence.Channel `json:"channel"`
}

// FusedName is one candidate.
type FusedName struct {
	Base       string  `json:"base"`
	Level      Level   `json:"level"`
	LevelName  string  `json:"levelName"`
	Confidence string  `json:"confidence"`
	Merit      float64 `json:"merit"` // orders candidates of one file only
	Parts      []Part  `json:"parts"`
	// Agreed lists channels that independently confirm a part.
	Agreed    []evidence.Channel `json:"agreed,omitempty"`
	Reasons   []string           `json:"reasons,omitempty"`
	Conflicts []string           `json:"conflicts,omitempty"`

	support []evidence.Item
}

// Support lists the evidence behind the name, the main one first.
func (n FusedName) Support() []evidence.Item { return n.support }

func (n FusedName) has(is string) bool {
	return slices.ContainsFunc(n.Parts, func(p Part) bool { return p.Is == is })
}

// Fused keeps five decisions apart: what could be said (Names), what is
// preferred (the first), whether to suggest it (Suggested), whether a person
// should look (Review, always in this version) and whether more evidence is
// worth its cost (More).
type Fused struct {
	Goal      Goal        `json:"goal"`
	Names     []FusedName `json:"names,omitempty"`
	Suggested string      `json:"suggested,omitempty"` // empty means abstain
	Level     Level       `json:"level"`
	LevelName string      `json:"levelName"`
	Review    string      `json:"review,omitempty"`  // what a person should check
	Abstain   string      `json:"abstain,omitempty"` // why nothing is suggested
	More      Request     `json:"more"`
	Withheld  []string    `json:"withheld,omitempty"` // policy reasons, without the text
	// Shares counts other files in the same run with this name. Set by the caller.
	Shares int `json:"shares,omitempty"`

	Items []evidence.Item `json:"items,omitempty"`
}

// Merits. A native title scores 4 to 7.5 under the frozen M3.5 rules, and an
// ordinary line of text at most about 3.9. Everything else is placed on that
// scale by hand, so that better kinds of evidence win without any arithmetic
// between OCR confidence, label scores and producer weights.
const (
	meritLabelled   = 5.0 // a thing with its maker and model, or an issuer with kind and date
	meritReadStrong = 4.6
	meritNamedThing = 4.2 // a thing with a legible name on it
	meritSeenTwo    = 3.4
	meritReadFair   = 3.0
	meritSeenOne    = 2.0
	meritReadPlain  = 1.9 // legible, but nothing marks it as the subject
	meritKindAlone  = 1.4
	meritReadWeak   = 0.4

	meritStoredOnPicture = 2.0 // somebody typed it, and a picture has no text to compete
	meritAgreed          = 1.0
	meritKind            = 0.4
	meritDetail          = 0.5
	meritDisputed        = -1.5
	meritIncidental      = -2.6 // words that merely appear in a photo

	closeMerit = 0.3 // a smaller lead does not decide between two names
)

// Fuse combines everything known about a file into ranked names. It reads no
// file and runs no model.
func Fuse(s Seen, o FuseOptions) Fused {
	if o.Limit <= 0 || o.Limit > 80 {
		o.Limit = 80
	}
	if o.Goal == "" {
		o.Goal = GoalRecovery
	}
	f := &fuser{seen: s, o: o, items: s.items()}
	for _, i := range f.items {
		if i.Unfit != "" && i.Channel != evidence.ChannelOutside {
			f.hold(i.Unfit)
		}
	}
	f.sight = f.look()
	f.fromText()
	f.fromLayout()
	f.fromPicture()
	f.details()
	f.settle()
	return f.decide()
}

type fuser struct {
	seen  Seen
	o     FuseOptions
	items []evidence.Item
	sight sight
	names []FusedName
	held  []string
}

func (f *fuser) hold(reason string) {
	if !slices.Contains(f.held, reason) {
		f.held = append(f.held, reason)
	}
}

func part(is string, i evidence.Item) Part { return Part{Is: is, Text: i.Text, Channel: i.Channel} }

// add composes a name from parts in order, skipping words already said.
func (f *fuser) add(level Level, merit float64, reasons []string, support []evidence.Item, parts ...Part) {
	for _, i := range support {
		if i.Unfit != "" {
			f.hold(i.Unfit)
			return
		}
	}
	base := f.compose(parts)
	if base == "" {
		return
	}
	n := FusedName{Base: base, Level: level, Merit: merit, Parts: parts, Reasons: reasons, support: support}
	n.Confidence = Medium
	for _, i := range support {
		if i.Strength <= evidence.Weak {
			n.Confidence = Low
		}
	}
	f.keep(n)
}

func (f *fuser) keep(n FusedName) {
	for i, old := range f.names {
		if nameKey(old.Base) == nameKey(n.Base) {
			if n.Merit > old.Merit {
				n.support = append(n.support, old.support...)
				f.names[i] = n
			} else {
				f.names[i].support = append(old.support, n.support...)
			}
			return
		}
	}
	f.names = append(f.names, n)
}

// compose shortens the leading text rather than lose what identifies it.
func (f *fuser) compose(parts []Part) string {
	said := map[string]bool{}
	var texts []string
	for _, p := range parts {
		var fresh []string
		words := strings.Fields(separator.ReplaceAllString(p.Text, " "))
		repeated := len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !said[strings.ToLower(w)] })
		if repeated {
			continue
		}
		last := ""
		for _, w := range words {
			if low := strings.ToLower(w); low != last { // "effect effect"
				fresh = append(fresh, w)
				last = low
				said[low] = true
			}
		}
		texts = append(texts, strings.Join(fresh, " "))
	}
	if len(texts) == 0 {
		return ""
	}
	tail := Base(strings.Join(texts[1:], " "), f.o.Limit, f.o.ASCII)
	room := f.o.Limit
	if tail != "" {
		room -= len(tail) + 1
	}
	if room < 12 {
		return wholeBase(strings.Join(texts, " "), f.o.Limit, f.o.ASCII)
	}
	head := parts[0].Text
	if len(texts[0]) != len(strings.Join(strings.Fields(separator.ReplaceAllString(head, " ")), " ")) {
		head = texts[0]
	}
	return strings.Trim(wholeBase(head, room, f.o.ASCII)+"-"+tail, "-")
}

// sight is what recognition says, reduced to the few parts a name can use.
type sight struct {
	parts              []evidence.Item // what the recogniser was sure enough to say
	thing, place, kind *evidence.Item
	photo              bool // shows a scene or thing
	page               bool // is mostly text, a drawing of data or a screen
}

var (
	// Kinds of picture whose words are the subject.
	pageKinds = wordSetOf("document page|letter|form|receipt|invoice|handwritten page|newspaper page|printed article|resume|presentation slide|printed table|screenshot|website screenshot|app screenshot|spreadsheet screenshot|software screenshot|source code screenshot|video game screenshot|graphic|diagram|chart|map|floor plan|logo|poster|advertisement|book cover")
	// The kinds worth adding to a title. On a page of text, a guess between
	// letter, form and receipt adds little and is wrong more often.
	drawnKinds = wordSetOf("presentation slide|printed table|newspaper page|website screenshot|app screenshot|spreadsheet screenshot|software screenshot|source code screenshot|video game screenshot|diagram|chart|map|floor plan|logo|poster|advertisement|book cover")
	paperKinds = wordSetOf("letter|form|receipt|invoice|resume")
	sayKind    = map[string]string{"presentation slide": "slide", "printed table": "table", "newspaper page": "newspaper"}
	broadSeen  = wordSetOf("natural landscape|urban scene|indoor scene|garden or park|animal|plant|people|electronics|vehicle|food|clothing|toy|sport")
	// Things that commonly carry their own name in print.
	named   = wordSetOf("musical equipment|electronics|toy|bottle|cardboard box|books|drink|clock|tools|cookware|washing machine|refrigerator|oven|sign|aircraft|ship|train|excavator|tractor|chocolate|biscuits|coins or banknotes|pens")
	wrapper = regexp.MustCompile(`(?i)^(?:cover(?:ing)? ?(?:note|letter|page|sheet)|fax(?: cover)?(?: sheet)?|attachments?|enclosures?|annexe?s?|appendix|table of contents|contents|page de garde|lettre d'accompagnement|sommaire)$`)
	// titled words show that a phrase already says what kind of document it is.
	titled = regexp.MustCompile(`(?i)\b(?:report|form|plan|study|review|agenda|minutes|request|application|agreement|contract|proposal|summary|programme?|specifications?|survey|inventory|schedule|certificate|manual|guide|policy|statement|budget|query|registration|newsletter|menu|catalogue?|sheet|chart|map|diagram|letter|invoice|receipt|memorandum|memo|questionnaire|formulaire|demande|dossier|fiche|rapport|attestation|inscription|candidature|contrat|convention|d[ée]claration|autorisation|bulletin|[ée]tude|bilan|enqu[êe]te|r[ée]sultats|calendrier|r[èe]glement|facture|reçu)\b`)
)

func wordSetOf(list string) map[string]bool {
	out := map[string]bool{}
	for w := range strings.SplitSeq(list, "|") {
		out[w] = true
	}
	return out
}

// kin returns a label and everything it is a kind of.
func (f *fuser) kin(label string) []string {
	out := []string{label}
	if f.seen.Visual != nil {
		for _, i := range f.seen.Visual.Inferences {
			if i.Label == label {
				for _, b := range i.Basis {
					out = append(out, strings.TrimPrefix(b, "is "))
				}
			}
		}
	}
	return out
}

func (f *fuser) look() (s sight) {
	v := f.seen.Visual
	if v == nil {
		return s
	}
	page, photo := 0.0, 0.0
	for _, i := range v.Inferences {
		switch {
		case i.Kind != evidence.InferCategory:
			photo = max(photo, .5)
		case pageKinds[i.Label]:
			page = max(page, i.Score)
		default:
			photo = max(photo, i.Score)
		}
	}
	s.parts = f.said(v)
	for n := range s.parts {
		switch i := &s.parts[n]; i.Note {
		case evidence.InferObject:
			s.thing = i
		case evidence.InferScene:
			s.place = i
		case evidence.InferCategory:
			s.kind = i
		}
	}
	s.page = page >= .8 || page >= .6 && page > photo
	s.photo = !s.page && photo > 0
	if s.photo && f.seen.Reading != nil && f.seen.Reading.Trusted >= 40 {
		s.photo, s.page = false, true // a photo of a page
	}
	return s
}

// said splits the description into its labels. A broad label may be said while
// only a narrower, doubtful one is listed, so ancestors are searched too.
func (f *fuser) said(v *evidence.Visual) []evidence.Item {
	strength := evidence.Fair
	if v.Certainty >= .9 {
		strength = evidence.Strong
	}
	var out []evidence.Item
	rest := v.Description
	for rest != "" {
		best := evidence.Inference{}
		for _, i := range v.Inferences {
			for _, label := range append([]string{i.Label}, i.Basis...) {
				label = strings.TrimPrefix(label, "is ")
				if (rest == label || strings.HasPrefix(rest, label+" ")) && len(label) > len(best.Label) {
					best = evidence.Inference{Kind: i.Kind, Label: label}
				}
			}
		}
		if best.Label == "" {
			return out
		}
		out = append(out, evidence.Item{
			Fact:    evidence.Fact{Producer: v.Producer, Role: evidence.RoleEntity, Origin: evidence.OriginInferred, Text: best.Label, Note: best.Kind},
			Channel: evidence.ChannelSeen, Strength: strength, Measure: fmt.Sprintf("calibrated label score at least %.2f", v.Certainty), Method: v.Model + " " + v.Vocabulary,
		})
		rest = strings.TrimSpace(rest[len(best.Label):])
	}
	return out
}

// fromText takes the frozen M3.5 candidates from everything that was decoded
// or stored, so documents keep the names they had.
func (f *fuser) fromText() {
	in := f.seen.Input
	in.Facts = slices.DeleteFunc(slices.Clone(in.Facts), func(x evidence.Fact) bool {
		return strings.HasPrefix(x.Producer, "vision") || x.Role == evidence.RoleLabel && isoStart.MatchString(x.Text) || strings.HasPrefix(x.Producer, "ocr:") && f.seen.Reading != nil && f.seen.Reading.Layout != nil
	})
	for _, p := range Unify(in, f.o.Limit, f.o.ASCII).Pool {
		n := FusedName{Base: p.Base, Merit: p.Rank, Level: Descriptive, Confidence: Low, Conflicts: slices.Clone(p.Conflicts)}
		is := "title"
		for k, x := range p.Support {
			i := itemOf(x)
			said := i
			if x.Role == evidence.RoleLine && !strings.Contains(x.Text, "@") {
				said.Text = p.Base // a long line may hold a number the name leaves out
			}
			if i.Unfit = f.seen.unfit(said); i.Unfit != "" {
				f.hold(i.Unfit)
				n.Base = ""
			}
			n.support = append(n.support, i)
			if k == 0 {
				if x.Role == evidence.RoleLine || x.Role == evidence.RoleProposal {
					is = "description"
				}
				n.Parts = []Part{{Is: is, Text: p.Phrase, Channel: i.Channel}}
				if i.Strength >= evidence.Fair {
					n.Confidence = Medium
				}
				if x.Role == evidence.RoleLine && i.Channel == evidence.ChannelContent {
					n.Confidence = Low
				}
				if (x.Role == evidence.RoleTitle || x.Role == evidence.RoleHeading && i.Strength == evidence.Strong) && !x.Partial {
					n.Level = Specific
				}
				if i.Channel == evidence.ChannelStored && f.seen.Picture && x.Role == evidence.RoleTitle {
					n.Merit += meritStoredOnPicture
				}
			}
			if x.Role == evidence.RoleIdentifier || x.Role == evidence.RoleDate {
				n.Level = Specific
				n.Parts = append(n.Parts, part(string(x.Role), i))
			}
		}
		if n.Base == "" {
			continue
		}
		if p.Class == Generic {
			n.Level = Category
		}
		if wrapper.MatchString(p.Phrase) {
			n.Level, n.Merit = Category, min(n.Merit, meritReadFair)
			n.Reasons = append(n.Reasons, "titles a page that only introduces the rest")
		}
		if p.Features["corroborated"] == 1 {
			n.Agreed = append(n.Agreed, evidence.ChannelStored)
			n.Confidence = High
		}
		if p.Features["conflict"] == 1 {
			n.Confidence = Low
		}
		f.keep(n)
	}
}

func (f *fuser) layout(role evidence.Role) *evidence.Item {
	for n := range f.items {
		if i := &f.items[n]; i.Channel == evidence.ChannelRecognised && i.Role == role && i.Method != "" {
			return i
		}
	}
	return nil
}

// transactional kinds are named by who issued them and when.
var transactional = wordSetOf("invoice|facture|receipt|reçu|statement|purchase order")

// fromLayout names a file by the text on it. In a photo that text may only be
// scenery, so fromPicture decides what to do with it there.
func (f *fuser) fromLayout() {
	owner, label, day, ref := f.layout(evidence.RoleEntity), f.layout(evidence.RoleLabel), f.layout(evidence.RoleDate), f.layout(evidence.RoleIdentifier)
	kind := f.sight.kind
	if label != nil {
		kind = label // the page says so itself
	}
	var texts []*evidence.Item
	for n := range f.items {
		if i := &f.items[n]; i.Channel == evidence.ChannelRecognised && i.Method != "" && (i.Role == evidence.RoleTitle || i.Role == evidence.RoleHeading) {
			texts = append(texts, i)
		}
	}
	if label != nil && transactional[label.Text] && !f.sight.photo {
		who := owner
		if who == nil && len(texts) > 0 && texts[0].Strength >= evidence.Fair {
			who = texts[0]
		}
		if who != nil {
			parts, support := []Part{part("owner", *who), part("kind", *label)}, []evidence.Item{*who, *label}
			level := Descriptive
			for _, d := range []*evidence.Item{day, ref} {
				if d != nil && d.Unfit == "" && level < Specific {
					parts, support, level = append(parts, part(string(d.Role), *d)), append(support, *d), Specific
				}
			}
			f.add(level, meritLabelled, []string{"issuer, kind and what tells it apart, each printed on the page"}, support, parts...)
		}
	}
	for _, t := range texts {
		level, merit := Descriptive, meritReadWeak
		switch {
		case t.Strength == evidence.Strong:
			merit = meritReadStrong
			if t.Role == evidence.RoleTitle {
				level = Specific
			}
		case t.Strength == evidence.Fair:
			merit = meritReadFair
		case t.Reliability >= .6 && len(keyTerms(t.Text)) >= 2:
			merit = meritReadPlain
		}
		merit += min(1, max(-.5, t.Merit*.15))
		if len(keyTerms(t.Text)) < 2 || classify(t.Role, t.Text) == Generic && !titled.MatchString(t.Text) {
			level = Category
			if !usable(t.Text) && !(t.Strength >= evidence.Fair && declaredName.MatchString(t.Text)) && !f.oneWord(*t) {
				continue
			}
			merit = min(merit, meritReadPlain) - .5
		} else if !usable(t.Text) {
			continue
		}
		if f.sight.photo || f.seen.unmarked(*t) && (f.sight.thing != nil || f.sight.place != nil) {
			merit += meritIncidental
		}
		word := f.kindWord(kind)
		if word != "" {
			merit += meritKind // for every heading alike, so their order stays
		}
		f.add(level, merit, append([]string{"read from the page"}, t.Why...), []evidence.Item{*t}, part("title", *t))
		if word != "" && !f.sight.photo && !titled.MatchString(t.Text) {
			k := part("kind", *kind)
			k.Text = word
			reason := "the text says what it is about, recognition says what it is"
			if kind.Channel == evidence.ChannelRecognised {
				reason = "both are printed on the page"
			}
			f.add(max(level, Descriptive), merit+.05, []string{reason}, []evidence.Item{*t, *kind}, part("title", *t), k)
		}
	}
	if owner != nil && !f.sight.photo {
		f.add(Descriptive, 2.4, []string{"the organisation named on the page"}, []evidence.Item{*owner}, part("owner", *owner))
	}
}

// kindWord is how a kind appears after a title, or empty when it should not.
func (f *fuser) kindWord(kind *evidence.Item) string {
	switch {
	case kind == nil:
		return ""
	case kind.Channel == evidence.ChannelRecognised, drawnKinds[kind.Text], paperKinds[kind.Text] && kind.Strength == evidence.Strong:
		return cmp.Or(sayKind[kind.Text], kind.Text)
	}
	return ""
}

// oneWord accepts a single word only when nothing about it is doubtful.
func (f *fuser) oneWord(i evidence.Item) bool {
	w := strings.TrimSpace(i.Text)
	return !strings.Contains(w, " ") && utf8.RuneCountInString(w) >= 4 && i.Reliability >= .99 && i.Strength >= evidence.Weak && !placeholder[strings.ToLower(w)] && !strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsLetter(r) })
}

// fromPicture names a picture by what it shows, and joins words printed on a
// thing to the thing itself.
func (f *fuser) fromPicture() {
	s, v := f.sight, f.seen.Visual
	if mark := f.mark(); mark != nil {
		f.add(Specific, meritReadFair, []string{"a maker and model, printed on something that was not recognised"}, []evidence.Item{*mark}, part("identifier", *mark))
	}
	if v == nil || v.Description == "" {
		return
	}
	var parts []Part
	for _, i := range s.parts {
		parts = append(parts, part(map[string]string{evidence.InferObject: "thing", evidence.InferScene: "place", evidence.InferCategory: "kind"}[i.Note], i))
	}
	if len(parts) == 0 {
		return
	}
	level, merit, why := Category, meritSeenOne, "one convincing label"
	switch {
	case s.page:
		merit = meritKindAlone
	case len(parts) > 1:
		level, merit, why = Descriptive, meritSeenTwo, "independent labels, each convincing alone"
	}
	if s.parts[0].Strength == evidence.Strong {
		merit += .4
	}
	f.add(level, merit, []string{why}, s.parts, parts...)
	if !s.photo || s.thing == nil || !f.carriesName(s.thing.Text) {
		return
	}
	thing := part("thing", *s.thing)
	if mark := f.mark(); mark != nil {
		f.add(Specific, meritLabelled, []string{"a maker and model printed on the thing that was recognised"}, []evidence.Item{*mark, *s.thing}, part("identifier", *mark), thing)
	}
	// Few words on the picture are probably on the thing. Many are a leaflet.
	if t := f.layout(evidence.RoleTitle); t != nil && f.seen.Reading.Trusted <= 12 {
		f.join(*t, thing)
	} else if t := f.layout(evidence.RoleHeading); t != nil && f.seen.Reading.Trusted <= 12 {
		f.join(*t, thing)
	}
}

// mark is a maker with a model number, on a picture with few other words.
func (f *fuser) mark() *evidence.Item {
	i := f.layout(evidence.RoleIdentifier)
	if i == nil || !f.seen.Picture || f.seen.Reading.Trusted > 12 || !strings.Contains(i.Text, " ") {
		return nil
	}
	return i
}

func (f *fuser) join(t evidence.Item, thing Part) {
	switch {
	case t.Strength >= evidence.Fair && usable(t.Text):
		f.add(Specific, meritNamedThing, []string{"a legible name on the thing that was recognised"}, []evidence.Item{t, *f.sight.thing}, part("title", t), thing)
	case f.oneWord(t):
		f.add(Descriptive, meritSeenTwo+.3, []string{"one clear word on the thing that was recognised"}, []evidence.Item{t, *f.sight.thing}, part("title", t), thing)
	}
}

func (f *fuser) carriesName(label string) bool {
	return slices.ContainsFunc(f.kin(label), func(l string) bool { return named[l] })
}

// details adds stored dates. Only the specific goal wants them, because a
// date narrows a name down without making it any truer.
func (f *fuser) details() {
	// A single stored word, such as "Summer", gains from what the picture shows.
	if f.sight.photo {
		for _, n := range slices.Clone(f.names) {
			if n.Level == Category && n.has("title") && n.Parts[0].Channel == evidence.ChannelStored && f.sight.thing != nil {
				f.add(Descriptive, n.Merit+3, []string{"a stored word with what the picture shows"}, append(slices.Clone(n.support[:1]), *f.sight.thing), n.Parts[0], part("thing", *f.sight.thing))
			}
		}
	}
	for _, x := range f.seen.Facts {
		if x.Role == evidence.RoleLabel && strings.HasSuffix(x.Producer, "camera") {
			f.add(Category, 0, []string{"only the camera and day are known"}, []evidence.Item{itemOf(x)}, part("description", itemOf(x)))
			break
		}
	}
	if f.o.Goal != GoalSpecific || len(f.names) == 0 {
		return
	}
	f.sort()
	best := f.names[0]
	if best.has("date") || strings.ContainsFunc(best.Base, unicode.IsDigit) {
		return
	}
	var when *evidence.Item
	for n := range f.items {
		i := &f.items[n]
		if i.Role != evidence.RoleDate || i.Strength < evidence.Fair || i.Unfit != "" || f.seen.Picture && i.Channel == evidence.ChannelContent {
			continue
		}
		if when == nil {
			when = i
		} else if len(when.Text) >= 4 && len(i.Text) >= 4 && when.Text[:4] != i.Text[:4] {
			f.names[0].Conflicts = append(f.names[0].Conflicts, "the dates in and on the file differ, so none was used")
			return
		}
	}
	if when != nil {
		f.add(Specific, best.Merit+meritDetail, append(slices.Clone(best.Reasons), "with a date the file states"), append(slices.Clone(best.support), *when), append(slices.Clone(best.Parts), part("date", *when))...)
	}
}

func (f *fuser) sort() {
	slices.SortStableFunc(f.names, func(a, b FusedName) int {
		return cmp.Compare(b.Merit, a.Merit) // ties keep the order of the page
	})
}

// settle looks for agreement and contradiction between channels, then orders.
func (f *fuser) settle() {
	damaged := f.seen.Failed
	if o := f.seen.Observations; o != nil {
		damaged = damaged || o.Status == "damaged" || o.Status == "partial"
	}
	if v := f.seen.Visual; v != nil {
		damaged = damaged || slices.Contains(v.Notes, "only part of the picture could be read")
	}
	for k := range f.names {
		n := &f.names[k]
		used := map[evidence.Channel]bool{}
		for _, p := range n.Parts {
			used[p.Channel] = true
		}
		for _, c := range f.agreeing(*n, used) {
			if !slices.Contains(n.Agreed, c) {
				n.Agreed = append(n.Agreed, c)
				n.Merit += meritAgreed
				n.Reasons = append(n.Reasons, "confirmed by another source: "+string(c))
			}
		}
		if len(n.Agreed) > 0 && n.Confidence != High && len(n.Conflicts) == 0 {
			n.Confidence = map[string]string{Low: Medium, Medium: High}[n.Confidence]
		}
		if c, sure := f.contradicted(*n); c != "" {
			n.Conflicts = append(n.Conflicts, c)
			n.Confidence = Low
			if sure == evidence.Strong { // otherwise the typed title stays first, marked as doubtful
				n.Merit += meritDisputed
			}
		}
		first := n.support[:min(1, len(n.support))]
		switch {
		case damaged || slices.ContainsFunc(first, fromPart):
			n.Confidence = Low
			n.Conflicts = append(n.Conflicts, missingPart)
		case slices.ContainsFunc(first, func(i evidence.Item) bool { return i.Partial }):
			n.Confidence = Low // the file is whole, but this text was shortened
			if !slices.Contains(n.Conflicts, clippedText) {
				n.Conflicts = append(n.Conflicts, clippedText)
			}
		}
		n.LevelName = n.Level.String()
	}
	f.sort()
}

// fromPart reports evidence that is incomplete because the file or picture is.
// Whole files have shortened lines too, which says nothing against them.
func fromPart(i evidence.Item) bool {
	return i.Partial && (i.Origin == evidence.OriginInferred || strings.HasPrefix(i.Producer, "recovered:"))
}

// agreeing finds other channels that make the same claim in the same words.
func (f *fuser) agreeing(n FusedName, used map[evidence.Channel]bool) (out []evidence.Channel) {
	var claim []string
	for _, p := range n.Parts {
		if p.Is == "title" || p.Is == "identifier" || p.Is == "owner" || p.Is == "description" {
			claim = append(claim, keyTerms(p.Text)...)
		}
	}
	for _, i := range f.items {
		if used[i.Channel] || slices.Contains(out, i.Channel) || i.Strength < evidence.Fair || i.Unfit != "" || len(claim) < 2 {
			continue
		}
		if i.Channel != evidence.ChannelSeen && i.Role != evidence.RoleDate && i.Role != evidence.RoleLabel {
			shared := 0
			theirs := terms(i.Text)
			for _, w := range claim {
				if slices.Contains(theirs, w) {
					shared++
				}
			}
			if shared >= 2 && shared*5 >= len(claim)*3 {
				out = append(out, i.Channel)
			}
		}
	}
	if f.o.Mentions == nil || used[evidence.ChannelSeen] || f.seen.Visual == nil {
		return out
	}
	for _, m := range f.o.Mentions(strings.Join(claim, " ")) {
		if broadSeen[m.Label] || m.Kind == evidence.InferCategory && !drawnKinds[m.Label] {
			continue
		}
		// Image models read large words, so on a page a label that repeats
		// them is the same evidence twice.
		if m.Kind != evidence.InferCategory && used[evidence.ChannelRecognised] && !f.sight.photo {
			continue
		}
		for _, i := range f.items {
			// Agreement lets a label count that would be too doubtful alone.
			if i.Channel == evidence.ChannelSeen && slices.Contains(f.kin(i.Text), m.Label) {
				return append(out, evidence.ChannelSeen)
			}
		}
	}
	return out
}

// contradicted compares a stored title with a confident look at the picture.
// Words on a picture may name something it does not show, so only stored
// titles are judged.
func (f *fuser) contradicted(n FusedName) (string, evidence.Strength) {
	if f.o.Mentions == nil || !f.sight.photo || n.Parts[0].Channel != evidence.ChannelStored || slices.Contains(n.Agreed, evidence.ChannelSeen) {
		return "", 0
	}
	for _, m := range f.o.Mentions(n.Parts[0].Text) {
		for _, i := range []*evidence.Item{f.sight.thing, f.sight.place} {
			if i != nil && i.Note == m.Kind && !broadSeen[i.Text] {
				return fmt.Sprintf("the stored text says %s but the picture seems to show %s", m.Label, i.Text), i.Strength
			}
		}
	}
	return "", 0
}

func (f *fuser) decide() Fused {
	r := Fused{Goal: f.o.Goal, Names: f.names, Withheld: f.held, Items: f.items}
	if len(f.names) > 0 {
		best := f.names[0]
		r.Level = best.Level
		switch {
		case f.o.Goal == GoalDescriptive && best.Level < Descriptive:
			r.Abstain = "only a category is supported, and this goal wants more"
		case best.Merit < -1:
			r.Abstain = "the only words found are weak or generic"
		default:
			r.Suggested = best.Base
		}
		switch {
		case len(best.Conflicts) > 0:
			r.Review = best.Conflicts[0]
		case best.Confidence == Low:
			r.Review = "the evidence is weak"
		case closeCall(r):
			r.Review = "another name is about as well supported"
		case best.Level == Category:
			r.Review = "accurate at best, and true of many files"
		default:
			r.Review = "new names always need a person's approval"
		}
	} else {
		r.Abstain = "no usable evidence"
	}
	if r.Suggested == "" {
		r.Review = ""
		r.Level = Unnamed
	}
	r.LevelName = r.Level.String()
	r.More = Next(f.seen, r)
	return r
}

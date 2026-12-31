package borrow

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

const (
	mostLent    = 5 // different names kept for the members of one equality
	mostSources = 8 // counterparts asked for one file
	mostOffered = 3 // names offered for one file
	mostRefused = 3 // relations without a loan told for one file
	fewWords    = 50
)

// What a name of the source rests on, as in a report of analyze.
const (
	basisFile   = "file"
	basisLabels = "labels"
	basisModel  = "model"
)

// File is what an analysis found out about one file by itself.
type File struct {
	ID      string
	Content string // SHA-256
	// Names are its own, the preferred one first. Named says that the first was
	// proposed and not merely found.
	Names []Name
	Named bool
	// Undone says that some of the analysis did not happen, so that the file may
	// say more than Names.
	Undone string
	// Guarded files hold details that were kept out of names. The filter knows
	// some patterns only, so they lend nothing where equality was not verified.
	Guarded bool
}

// Name is one of a file's own names.
type Name struct {
	Base       string
	Level      naming.Level
	Basis      string
	Confidence string
	Disputed   bool          // something speaks against it
	Parts      []naming.Part // empty when the report does not tell them
	// InText says that the text of the file confirms the title. It may be
	// confirmed in most of its words only.
	InText bool
}

// Options configures Combine. The zero value is usable.
type Options struct {
	Limit        int
	ASCII        bool
	VerifiedOnly bool
	// Mentions lists the recognisable things a phrase names.
	Mentions func(string) []evidence.Inference
	// Filename gives an offered name the ending that suits a file, by id.
	Filename func(file, name string) string
}

// Decision is what the relations changed for one file. The file's own name is
// never changed, only accompanied.
type Decision string

const (
	New        Decision = "new"         // it had no name and has a verified one now
	Refined    Decision = "refined"     // a verified name says more than its generic one
	Alternates Decision = "alternative" // only uncertain names, listed beside its own or none
	Ambiguous  Decision = "ambiguous"   // several names that contradict each other
	Kept       Decision = "kept"        // something was considered, and its own name stands
	Unresolved Decision = "unresolved"  // it has no good name, and its relations lend none
)

// Outcome is one file for which relations were considered.
type Outcome struct {
	File     string   `json:"-"`
	Decision Decision `json:"decision"`
	// Borrowed lists the best first. Files share an entry that says the same
	// about each of them, so none may be changed.
	Borrowed []*evidence.Borrowed `json:"borrowed,omitempty"`
	// Apart is the file's own name with the version it states about itself. It
	// tells versions of one document apart.
	Apart   *Apart    `json:"apart,omitempty"`
	Refused []Refusal `json:"refused,omitempty"`
}

// Apart is a name made of the file's own evidence alone.
type Apart struct {
	Name     string `json:"name"`
	Filename string `json:"filename,omitempty"` // set by the caller
	Adds     string `json:"adds"`
	Link     string `json:"link"` // the versions that it is told apart from
	Why      string `json:"why"`
}

// Refusal is a relation that lends nothing.
type Refusal struct {
	Link     string `json:"link"`
	Relation string `json:"relation"`
	Reading  string `json:"reading,omitempty"`
	Strength string `json:"strength,omitempty"`
	Files    int    `json:"files,omitempty"` // that fit
	Why      string `json:"why"`
}

// Summary counts files, except where it says relations.
type Summary struct {
	Considered int              `json:"considered"` // files with a relation that could lend
	Decisions  map[Decision]int `json:"decisions"`
	// By says how many offered names each relation gave, by use.
	By map[string]map[evidence.Use]int `json:"by"`
	// Agree counts files whose own name says at least as much as what a relation
	// offers. That is no confirmation.
	Agree int `json:"agree"`
	// Contradicted counts names that were not offered because the file's own
	// evidence says something else.
	Contradicted int `json:"contradicted"`
	Doubtful     int `json:"doubtful"` // offered names with something against them
	Several      int `json:"several"`  // files that several others fit equally well
	Apart        int `json:"apart"`
	// Refused counts relations that lent nothing, by reading or type.
	Refused map[string]int `json:"refused"`
	Unknown int            `json:"unknown,omitempty"` // relations with a file that no analysis describes
	// Unasked counts relations that were not followed, because a file has more
	// counterparts than are asked.
	Unasked int `json:"unasked,omitempty"`
}

// Result is in the order of the files.
type Result struct {
	Files   []Outcome
	Summary Summary
}

// loan is a name as one content may lend it.
type loan struct {
	source   int // content
	verified bool
	rule     *rule
	parts    []naming.Part
	base     string // without a mark
	level    naming.Level
	from     Name
	leftOut  []string
	weak     bool // its own file supports it weakly
	also     bool // other contents of the group say the same
}

// offer is a loan on its way over one relation.
type offer struct {
	loan
	link, relation, reading, strength string
}

// group is an equality with the loans of its members, collected once.
type group struct {
	id     string
	kind   relate.Type
	mute   bool // it has names, and none may cross
	lent   []loan
	origin string
}

type engine struct {
	files    []File
	opt      Options
	at       map[string]int // files by id
	contents [][]int        // files of each content
	of       []int          // content of each file
	groups   [][]*group     // of each content
	offers   [][]offer      // to each content
	refused  [][]Refusal
	several  []bool
	apart    []*Apart
	touched  []bool
	names    map[int][]Name // of a content, over all analyses
	sum      Summary
	told     map[string]*evidence.Borrowed // each different entry of the result
}

// Combine proposes names from relations. Files with the same content may occur
// more than once, also with the same id when two analyses describe one file.
// The work grows with the number of files and relations, never with pairs.
func Combine(files []File, r relate.Result, opt Options) Result {
	e := &engine{files: files, opt: opt, at: map[string]int{}, names: map[int][]Name{}, told: map[string]*evidence.Borrowed{}}
	e.sum = Summary{Decisions: map[Decision]int{}, By: map[string]map[evidence.Use]int{}, Refused: map[string]int{}}
	e.collect()
	e.equal(r)
	e.uncertain(r)
	e.refuseGroups(r)
	out := Result{}
	done := map[string]bool{}
	for i := range files {
		if done[files[i].ID] {
			continue
		}
		done[files[i].ID] = true
		if o, ok := e.outcome(i); ok {
			out.Files = append(out.Files, o)
		}
	}
	out.Summary = e.sum
	return out
}

func (e *engine) collect() {
	by := map[string]int{}
	e.of = make([]int, len(e.files))
	for i, f := range e.files {
		if _, again := e.at[f.ID]; !again {
			e.at[f.ID] = i
		}
		c, ok := by[f.Content]
		if !ok || f.Content == "" {
			c = len(e.contents)
			by[f.Content] = c
			e.contents = append(e.contents, nil)
		}
		e.contents[c] = append(e.contents[c], i)
		e.of[i] = c
	}
	n := len(e.contents)
	e.groups, e.offers, e.refused = make([][]*group, n), make([][]offer, n), make([][]Refusal, n)
	e.several, e.apart, e.touched = make([]bool, n), make([]*Apart, n), make([]bool, n)
}

// content finds what a file id of the relations stands for.
func (e *engine) content(id string) (int, bool) {
	i, ok := e.at[id]
	if !ok {
		e.sum.Unknown++
		return 0, false
	}
	return e.of[i], true
}

func (e *engine) contentsOf(ids []string) (out []int) {
	for _, id := range ids {
		if c, ok := e.content(id); ok {
			out = append(out, c)
		}
	}
	return out
}

// ---- what a file can lend

// better orders names by how much they say and how well that is supported.
func better(a, b Name) int {
	basis := map[string]int{basisFile: 0, basisModel: 1, basisLabels: 2}
	sure := map[string]int{naming.High: 0, naming.Medium: 1, "": 2, naming.Low: 3}
	return cmp.Or(cmp.Compare(b.Level, a.Level), cmp.Compare(basis[a.Basis], basis[b.Basis]), cmp.Compare(sure[a.Confidence], sure[b.Confidence]))
}

// own returns the names of a content over all its analyses, each once.
func (e *engine) own(c int) []Name {
	if have, ok := e.names[c]; ok {
		return have
	}
	var out []Name
	for _, i := range e.contents[c] {
		for _, n := range e.files[i].Names {
			if !slices.ContainsFunc(out, func(o Name) bool { return o.Base == n.Base }) {
				out = append(out, n)
			}
		}
	}
	e.names[c] = out
	return out
}

func (e *engine) guarded(c int) bool {
	return slices.ContainsFunc(e.contents[c], func(i int) bool { return e.files[i].Guarded })
}

var stamp = regexp.MustCompile(`(?i)\b(?:(?:version|revision|rev|edition|issue|draft)\b\.? *(?:no\.? *)?(?:\d[\w.]*|[a-z]\b)|v\d[\w.]*|(?:draft|final)\b)`)

// Plain leaves out of a title what tells versions apart, and all numbers.
func Plain(text string) string {
	out, _ := plain(text)
	return out
}

// plain leaves out numbers and what tells one version from another.
func plain(text string) (out string, changed bool) {
	out = stamp.ReplaceAllString(text, " ")
	words := strings.Fields(out)
	kept := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return strings.ContainsFunc(w, unicode.IsDigit) })
	out = strings.Trim(strings.Join(kept, " "), " -–—:;,(")
	return out, out != strings.Join(strings.Fields(text), " ")
}

// lend applies a rule to one name of a content. It returns false when nothing
// that names a subject may cross.
func (e *engine) lend(c int, n Name, r *rule, channels []evidence.Channel) (l loan, ok bool) {
	weak := n.Confidence == naming.Low
	if n.Disputed || weak && n.Basis != basisFile {
		return l, false
	}
	parts := n.Parts
	if len(parts) == 0 {
		p := naming.Part{Is: "description", Text: strings.ReplaceAll(n.Base, "-", " "), Channel: seen}
		if n.Basis == basisFile {
			if len(channels) < len(everything) {
				return l, false // the report does not say whether this was only stored
			}
			p.Channel = ""
		}
		parts = []naming.Part{p}
	}
	l = loan{source: c, verified: r.verified, rule: r, from: n, level: n.Level, weak: weak}
	out := func(what string) {
		if !slices.Contains(l.leftOut, what) {
			l.leftOut = append(l.leftOut, what)
		}
	}
	// A stored title that the text confirms holds wherever the text is the same,
	// but a number in it may be stored only.
	inText := func(p naming.Part) bool {
		_, changed := plain(p.Text)
		return n.InText && p.Is == "title" && p.Channel == stored && !changed && slices.Contains(channels, content)
	}
	subject := false
	for _, p := range parts {
		switch {
		case p.Channel != "" && !slices.Contains(channels, p.Channel) && !inText(p):
			out(map[evidence.Channel]string{stored: "stored details", seen: "what the picture shows", recognised: "text read from a picture or page", content: "text"}[p.Channel])
			continue
		case !r.exact && (p.Is == "identifier" || p.Is == "date"):
			out("numbers and dates")
			continue
		case !r.exact && p.Is == "owner":
			out("people and organisations")
			continue
		}
		if !r.exact {
			text, changed := plain(p.Text)
			if changed {
				out("numbers and dates")
			}
			if p.Text = text; text == "" {
				continue
			}
		}
		if naming.Private(p.Text) != "" {
			return l, false
		}
		subject = subject || p.Is != "kind"
		l.parts = append(l.parts, p)
	}
	if !subject {
		return l, false
	}
	if len(l.leftOut) > 0 {
		l.level = min(l.level, naming.Descriptive)
	}
	if l.base = n.Base; len(l.leftOut) > 0 {
		l.base = naming.Compose(l.parts, e.opt.Limit, e.opt.ASCII)
	}
	if words := naming.KeyWords(l.base); l.base == "" || len(words) == 0 {
		return l, false
	} else if len(words) < 2 || naming.Bare(strings.ReplaceAll(l.base, "-", " ")) {
		l.level = naming.Category
	}
	return l, l.level >= r.least
}

// first returns what a content can lend by a rule: its first name that fits.
func (e *engine) first(c int, r *rule) (loan, bool) {
	if !r.verified && e.guarded(c) {
		return loan{}, false
	}
	for _, n := range e.own(c) {
		if l, ok := e.lend(c, n, r, r.from); ok {
			return l, true
		}
	}
	return loan{}, false
}

// ---- relations

// equal collects the equalities. Each member may use what the others say, and
// all of them together are one source.
func (e *engine) equal(r relate.Result) {
	add := func(id string, kind relate.Type, members []int, verified bool) {
		slices.Sort(members)
		members = slices.Compact(members)
		base := equalities[kind]
		base.verified = verified
		g := &group{id: id, kind: kind, origin: id}
		if len(members) == 0 || len(members) == 1 && kind != relate.SameContent {
			return
		}
		weak := base
		weak.verified = false
		// Members that say the same are one voice, so only different names count.
		some := false
		for _, c := range members {
			for _, n := range e.own(c) {
				some = true
				l, ok := e.lend(c, n, &base, base.from)
				if !ok {
					l, ok = e.lend(c, n, &weak, slices.Concat(base.from, base.maybe))
				}
				if !ok || !l.verified && e.guarded(c) {
					continue
				}
				if k := slices.IndexFunc(g.lent, func(o loan) bool { return o.base == l.base }); k >= 0 {
					also := g.lent[k].also || g.lent[k].source != c
					if l.verified && !g.lent[k].verified {
						g.lent[k] = l
					}
					g.lent[k].also = also
					continue
				}
				g.lent = append(g.lent, l)
			}
			if len(g.lent) > 4*mostLent {
				g.trim()
			}
		}
		g.trim()
		g.mute = some && len(g.lent) == 0
		for _, c := range members {
			e.groups[c] = append(e.groups[c], g)
			e.touched[c] = true
		}
	}
	// Equal checksums need no report of relate.
	for c, files := range e.contents {
		if len(files) > 1 && e.files[files[0]].Content != "" {
			add("content-"+e.files[files[0]].ID, relate.SameContent, []int{c}, true)
		}
	}
	for _, g := range r.Pictures {
		if g.Same == "pixels" {
			if slices.Contains(g.Notes, relate.NotePlain) {
				e.refuseAll(g.ID, string(relate.SamePixels), "", string(g.Strength), whyShort, g.Files)
				continue
			}
			add(g.ID, relate.SamePixels, e.contentsOf(g.Files), !slices.Contains(g.Notes, relate.NoteTurned))
		}
	}
	for _, g := range r.Texts {
		add(g.ID, relate.SameText, e.contentsOf(g.Files), g.Strength == relate.Proven && g.Words >= fewWords && len(g.Conflicts) == 0)
	}
}

func (g *group) trim() {
	slices.SortStableFunc(g.lent, func(a, b loan) int {
		order := func(l loan) (n int) {
			if !l.verified {
				n = 2
			}
			if l.weak {
				n++
			}
			return n
		}
		if d := order(a) - order(b); d != 0 {
			return d
		}
		x, y := a.from, b.from
		x.Level, y.Level = a.level, b.level
		return better(x, y)
	})
	g.lent = g.lent[:min(len(g.lent), mostLent)]
}

// uncertain walks over all other relations. Each lends along itself only.
func (e *engine) uncertain(r relate.Result) {
	for n, x := range r.Relations {
		e.relation("relation-"+strconv.Itoa(n+1), &x)
	}
	for _, g := range r.Pictures {
		if g.Same != "pixels" && g.Reading != nil {
			e.star(g.ID, string(relate.LooksLike), g.Reading, g.Files)
		}
	}
	for _, g := range r.Families {
		if len(g.Conflicts) > 0 {
			e.refuseAll(g.ID, "versions", g.Reading.What, string(g.Reading.Strength), whyContra, g.Files)
			continue
		}
		e.star(g.ID, "versions", &g.Reading, g.Files)
		e.tellApart(&g)
	}
}

// star links the members of a group with the first, which is the only one that
// they were compared with.
func (e *engine) star(link, relation string, x *relate.Reading, files []string) {
	if _, known := e.at[files[0]]; !known {
		e.sum.Unknown++
		return // nothing else links the others
	}
	all := e.contentsOf(files)
	rule, ok := readings[x.What]
	if !ok || x.Strength != relate.Possible && x.Strength != relate.Likely {
		e.refuseAll(link, relation, x.What, string(x.Strength), cmp.Or(refusals[x.What], refusals["unclear"]), files)
		return
	}
	lead := all[0]
	for _, c := range all[1:] {
		e.pass(lead, c, &rule, offer{link: link, relation: relation, reading: x.What, strength: string(x.Strength)})
		e.pass(c, lead, &rule, offer{link: link, relation: relation, reading: x.What, strength: string(x.Strength)})
	}
}

// pass offers the name of one content to another.
func (e *engine) pass(from, to int, r *rule, o offer) {
	if from == to {
		return
	}
	if len(e.offers[to]) >= mostSources {
		e.sum.Unasked++
		return
	}
	e.touched[to] = true
	l, ok := e.first(from, r)
	if !ok {
		e.refuse(to, Refusal{Link: o.link, Relation: o.relation, Reading: o.reading, Strength: o.strength, Why: whyWeak})
		return
	}
	o.loan = l
	if !slices.ContainsFunc(e.offers[to], func(p offer) bool { return p.source == from && p.base == l.base }) {
		e.offers[to] = append(e.offers[to], o)
	}
}

func (e *engine) relation(link string, x *relate.Relation) {
	from, ok := e.content(x.From)
	if !ok {
		return
	}
	no := Refusal{Link: link, Relation: string(x.Type), Strength: string(x.Strength)}
	reading := ""
	if x.Reading != nil {
		reading = x.Reading.What
		no.Reading, no.Strength = reading, string(x.Reading.Strength)
	}
	if x.Fits > 1 {
		e.several[from] = true
		no.Files, no.Why = x.Fits, whySeveral
		e.refuse(from, no)
		return
	}
	to, ok := e.content(x.To)
	if !ok {
		return
	}
	r, lends := readings[reading]
	if x.Type == relate.SameText { // one of the texts was recognised or is not complete
		r, lends = rule{from: []evidence.Channel{content, recognised}, least: naming.Descriptive, word: "copy", limit: "recognition makes errors, so the texts may differ"}, true
	}
	switch {
	case !lends || x.Strength == relate.Insufficient || x.Reading != nil && x.Reading.Strength == relate.Insufficient || len(x.Conflicts) > 0:
		no.Why = cmp.Or(refusals[reading], refusals[string(x.Type)], refusals["unclear"])
		e.refuse(from, no)
		e.refuse(to, no)
		e.sum.Refused[cmp.Or(reading, string(x.Type))]-- // one relation, told twice
		return
	case reading == "part-of" && (x.Text == nil || x.Text.In[0] >= .02):
		no.Why = whyBody
		e.refuse(from, no)
		return
	}
	o := offer{link: link, relation: string(x.Type), reading: reading, strength: string(x.Strength)}
	if x.Reading != nil {
		o.strength = string(x.Reading.Strength)
	}
	if reading == "picture-of" && x.Text != nil && x.Text.From < x.Text.To {
		from, to = to, from // the picture is the longer text here
	}
	e.pass(to, from, &r, o)
	if x.Undirected {
		e.pass(from, to, &r, o)
	}
}

func (e *engine) refuse(c int, r Refusal) {
	e.touched[c] = true
	if r.Why != whyWeak {
		e.sum.Refused[cmp.Or(r.Reading, r.Relation)]++
	}
	if len(e.refused[c]) < mostRefused {
		e.refused[c] = append(e.refused[c], r)
	}
}

func (e *engine) refuseAll(link, relation, reading, strength, why string, files []string) {
	all := e.contentsOf(files)
	for _, c := range all {
		e.refuse(c, Refusal{Link: link, Relation: relation, Reading: reading, Strength: strength, Files: len(files), Why: why})
	}
	if len(all) > 1 {
		e.sum.Refused[cmp.Or(reading, relation)] -= len(all) - 1
	}
}

// refuseGroups tells about groups that tempt to share a name.
func (e *engine) refuseGroups(r relate.Result) {
	for _, g := range r.Templates {
		e.refuseAll(g.ID, "same form", g.Reading.What, string(g.Reading.Strength), refusals["same-template"], g.Files)
	}
	for _, g := range r.Passages {
		e.refuseAll(g.ID, "same passage", g.Reading.What, string(g.Reading.Strength), refusals["quotation"], g.Files)
	}
	for _, g := range r.SharedIDs {
		reading := ""
		if g.Reading != nil {
			reading = g.Reading.What
		}
		e.refuseAll(g.ID, "shared number", reading, string(g.Strength), refusals[string(relate.RefersTo)], g.Files)
	}
}

// tellApart adds to equal names of versions what each states about itself.
func (e *engine) tellApart(g *relate.Family) {
	says := map[int]string{}
	different := map[string]map[string]bool{}
	for _, s := range g.Stated {
		c, ok := e.content(s.File)
		if !ok {
			continue
		}
		if says[c] = cmp.Or(s.Version, s.Date); says[c] == "" {
			continue
		}
		if n, ok := e.stated(c); ok {
			if different[n.Base] == nil {
				different[n.Base] = map[string]bool{}
			}
			different[n.Base][says[c]] = true
		}
	}
	for c, text := range says {
		n, ok := e.stated(c)
		if !ok || len(different[n.Base]) < 2 {
			continue
		}
		have := naming.Words(n.Base)
		if !slices.ContainsFunc(naming.Words(text), func(w string) bool { return !slices.Contains(have, w) }) {
			continue
		}
		parts := []naming.Part{{Is: "title", Text: strings.ReplaceAll(n.Base, "-", " ")}, {Is: "version", Text: text}}
		e.touched[c] = true
		e.apart[c] = &Apart{Name: naming.Compose(parts, e.opt.Limit, e.opt.ASCII), Adds: text, Link: g.ID,
			Why: "other versions here have the same name, and the document states this about itself"}
	}
}

// stated returns the own name of a content if its own words gave it. It may be
// weak, because only something that the file says itself is added to it.
func (e *engine) stated(c int) (Name, bool) {
	for _, i := range e.contents[c] {
		if f := &e.files[i]; f.Named && f.Names[0].Basis == basisFile && f.Names[0].Level >= naming.Descriptive && !f.Names[0].Disputed {
			return f.Names[0], true
		}
	}
	return Name{}, false
}

// sound names stay in front of anything borrowed.
func sound(n Name) bool {
	return n.Basis == basisFile && n.Level >= naming.Descriptive && n.Confidence != naming.Low && !n.Disputed
}

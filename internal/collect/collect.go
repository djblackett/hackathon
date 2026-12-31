package collect

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/borrow"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// File is what the reports say about one file.
type File struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
	// Filename is the name that analyze or, with Borrowed, combine proposed.
	Filename string `json:"filename,omitempty"`
	Borrowed bool   `json:"borrowed,omitempty"`
	Area     string `json:"area"` // documents, images and so on, from the content

	// Exported is the kind of part that recover took out of another file.
	Exported string `json:"exported,omitempty"`

	Names   []borrow.Name `json:"-"`
	Table   bool          `json:"-"` // rows of data, whose numbers are not about the file
	Guarded bool          `json:"-"` // sensitive details were kept out of its name
	Undone  string        `json:"-"` // part of the analysis that did not run
}

// Options configures Build. The zero value is the careful one.
type Options struct {
	Transactions bool // also suggest transactions
	// Identifying allows titles with numbers, and those that seem to name a
	// person or an organisation, in names of collections.
	Identifying bool
	ASCII       bool
}

// Collection is a list of files with one stated reason.
type Collection struct {
	// ID follows from the kind and from the content that the members were
	// compared with, so it stays when members come and go.
	ID   string `json:"id"`
	Kind Kind   `json:"kind"`
	// Name is a title, or the id when nothing supports one.
	Name      string  `json:"name"`
	NameWhy   string  `json:"nameWhy"`
	Neutral   bool    `json:"neutral,omitempty"`
	OtherName []Title `json:"otherNames,omitempty"` // not chosen

	// Strength is that of the weakest member. There is no score.
	Strength relate.Strength `json:"strength"`
	Center   string          `json:"center,omitempty"` // the file that others were compared with
	Look     string          `json:"look,omitempty"`   // open this one first
	From     string          `json:"from,omitempty"`   // group in the report of relate
	Evidence []string        `json:"evidence,omitempty"`
	Order    string          `json:"order,omitempty"` // of versions: complete, partial or none
	Steps    []relate.Step   `json:"steps,omitempty"`

	Members   []Member `json:"members"`
	Files     int      `json:"files"` // with all copies of the members
	Conflicts []string `json:"conflicts,omitempty"`
	Review    []string `json:"review,omitempty"` // what to look at

	contents []int
}

// Member is one content. When it has copies, it stands for all of them.
// What is the same for all members is told by the collection alone.
type Member struct {
	File     string          `json:"file"`
	Copies   int             `json:"copies,omitempty"` // further files with this content
	How      string          `json:"how,omitempty"`    // reading or type of the relation with the center
	Strength relate.Strength `json:"strength,omitempty"`
	Evidence []string        `json:"evidence,omitempty"`
	States   string          `json:"states,omitempty"` // its own version or date
	Against  []string        `json:"against,omitempty"`
	Notes    []string        `json:"notes,omitempty"`
	// Undecided members fit another collection of this kind as well.
	Undecided bool `json:"undecided,omitempty"`
	Also      int  `json:"also,omitempty"` // other collections with this content
}

// Open is a file that fits several others, so that it joined none of them.
type Open struct {
	File        string   `json:"file"`
	How         string   `json:"how"`
	Fits        int      `json:"fits"`
	Candidates  []string `json:"candidates,omitempty"` // the first of them
	Collections []string `json:"collections,omitempty"`
	Why         string   `json:"why"`
}

// Common is material that many files share. It connects nothing.
type Common struct {
	What  string   `json:"what"`
	Why   string   `json:"why"`
	Files []string `json:"files"` // the first of them
	Count int      `json:"count"`
}

// Summary counts.
type Summary struct {
	Files       int          `json:"files"`
	Contents    int          `json:"contents"`
	Collections map[Kind]int `json:"collections"`
	Members     int          `json:"members"` // over all collections
	Unassigned  int          `json:"unassigned"`
	Several     int          `json:"inSeveral"` // files in more than one collection
	Undecided   int          `json:"undecided"`
	Named       int          `json:"named"` // collections with a title
	// Unused counts relations that make no collection, by reading or type.
	Unused map[string]int `json:"unused,omitempty"`
}

// Result is in a fixed order.
type Result struct {
	Summary     Summary       `json:"summary"`
	Collections []*Collection `json:"collections"`
	Open        []Open        `json:"undecided,omitempty"`
	Common      []Common      `json:"common,omitempty"`
}

type place struct {
	x *Collection
	c int
}

type builder struct {
	opt      Options
	files    []File
	at       map[string]int // content by file id
	contents [][]int        // files
	stars    map[string]*Collection
	all      []*Collection
	joined   map[place]int  // number of a member
	family   map[int]string // id of the versions that a content belongs to
	deal     map[int]string // and of its transaction
	open     []Open
	common   []Common
	unused   map[string]int
	unit     []int // which contents come from one source
	deals    []deal
	out      map[int]int     // how many files of a content were exported from damaged ones
	outs     map[string]bool // and which
}

// Build makes collections from files, which have to be sorted by path, and the
// relations between them. Work grows with files, relations and members of
// groups, and never with pairs.
func Build(files []File, r relate.Result, opt Options) Result {
	b := &builder{opt: opt, files: files, at: make(map[string]int, len(files)), stars: map[string]*Collection{}, joined: map[place]int{}, family: map[int]string{}, deal: map[int]string{}, unused: map[string]int{}, out: map[int]int{}, outs: map[string]bool{}}
	b.index()
	b.equal(r)
	b.families(r)
	b.numbers(r)
	if opt.Transactions {
		b.transactions(r)
	}
	b.relations(r)
	b.materials(r)
	b.holders()
	b.contradict()
	return b.finish()
}

func (b *builder) index() {
	by := map[string]int{}
	for i, f := range b.files {
		c, ok := by[f.SHA256]
		if !ok {
			c = len(b.contents)
			by[f.SHA256] = c
			b.contents = append(b.contents, nil)
			b.unit = append(b.unit, c)
		}
		b.contents[c] = append(b.contents[c], i)
		b.at[f.ID] = c
		if f.Exported != "" {
			b.out[c]++
			b.outs[f.ID] = true
		}
	}
}

// exported tells a member that came out of another file from a separate find.
// alone looks at this file only, and not at its copies.
func (b *builder) exported(id string, alone bool) string {
	c, ok := b.at[id]
	n := b.out[c] // counted once, because copies can be many
	switch {
	case !ok, n == 0:
		return ""
	case alone && b.outs[id], !alone && n == len(b.contents[c]):
		return "it was exported from a damaged file, so it is no separate find"
	case alone:
		return ""
	}
	return "one of its copies was exported from a damaged file, so that copy is no separate find"
}

func (b *builder) first(c int) *File { return &b.files[b.contents[c][0]] }

// find turns file ids into contents, each once.
func (b *builder) find(ids []string) (out []int) {
	seen := map[int]bool{}
	for _, id := range ids {
		if c, ok := b.at[id]; ok && !seen[c] {
			seen[c] = true
			out = append(out, c)
		} else if !ok {
			b.unused["file not in the analysis"]++
		}
	}
	return out
}

func identify(k Kind, anchor string) string {
	sum := sha256.Sum256([]byte(string(k) + "\x00" + anchor))
	return string(k) + "-" + hex.EncodeToString(sum[:6])
}

// add starts a collection. Its anchor has to be the same in a later run.
func (b *builder) add(k Kind, anchor string) *Collection {
	x := &Collection{ID: identify(k, anchor), Kind: k, Strength: relate.Proven}
	b.all = append(b.all, x)
	return x
}

func (b *builder) join(x *Collection, c int, m Member) {
	m.File = b.first(c).ID
	m.Copies = len(b.contents[c]) - 1
	b.joined[place{x, c}] = len(x.Members)
	x.contents = append(x.contents, c)
	x.Members = append(x.Members, m)
}

// smallest is an anchor that does not depend on paths.
func (b *builder) smallest(cs []int) string {
	least := b.first(cs[0]).SHA256
	for _, c := range cs {
		least = min(least, b.first(c).SHA256)
	}
	return least
}

// group is a collection whose members were all compared with the first one.
func (b *builder) group(k Kind, cs []int, from string) *Collection {
	x := b.add(k, b.smallest(cs))
	x.From = from
	for _, c := range cs {
		b.join(x, c, Member{})
	}
	return x
}

func (b *builder) equal(r relate.Result) {
	look := map[string]*relate.Group{}
	for i := range r.Copies {
		for _, id := range r.Copies[i].Files {
			look[id] = &r.Copies[i]
		}
	}
	for c, files := range b.contents {
		f := b.first(c)
		if len(files) < 2 || f.Bytes == 0 {
			continue
		}
		x := b.add(Files, f.SHA256)
		x.contents = []int{c}
		x.Look = f.ID
		// Members are the files here, because the content is one.
		for _, i := range files {
			x.Members = append(x.Members, Member{File: b.files[i].ID})
		}
		x.Evidence = []string{"equal SHA-256"}
		if f.Bytes < fewBytes {
			x.Review = append(x.Review, "so few bytes can be equal by chance")
		}
		if g := look[f.ID]; g != nil {
			x.From, x.Look = g.ID, g.Look
			x.Evidence = append(x.Evidence, "open "+g.LookWhy)
		}
	}
	for _, g := range r.Texts {
		cs := b.find(g.Files)
		if len(cs) < 2 {
			continue
		}
		if b.standard(cs) {
			b.shared("standard text", "a licence or notice that unrelated projects share", cs)
			continue
		}
		x := b.group(Text, cs, g.ID)
		x.Strength, x.Conflicts, x.Evidence = g.Strength, g.Conflicts, []string{g.Evidence.What, strconv.Itoa(g.Words) + " words, as " + strings.Join(g.Formats, ", ")}
		b.same(cs)
	}
	for _, g := range r.Pictures {
		cs := b.find(g.Files)
		if len(cs) < 2 {
			continue
		}
		if g.Same == "pixels" {
			x := b.group(Pixels, cs, g.ID)
			x.Strength, x.Evidence, x.Review = g.Strength, []string{g.Evidence.What}, g.Notes
			b.same(cs)
			continue
		}
		how := ""
		if g.Reading != nil {
			how = g.Reading.What
		}
		for _, m := range g.Members {
			if c, ok := b.at[m.File]; ok {
				b.star(Pictures, cs[0], c, Member{How: how, Strength: g.Strength, Evidence: append([]string{g.Evidence.What}, m.Overlap.Changes...), Notes: m.Notes})
			}
		}
	}
}

// same notes that contents have one source, so that they count once when a
// title needs independent support.
func (b *builder) same(cs []int) {
	for _, c := range cs[1:] {
		b.unit[c] = b.unit[cs[0]]
	}
}

func (b *builder) families(r relate.Result) {
	for _, g := range r.Families {
		cs := b.find(g.Files)
		if len(cs) < 2 {
			continue
		}
		if b.standard(cs) {
			b.shared("standard text", "forms of a licence or notice that unrelated projects share", cs)
			continue
		}
		x := b.group(Versions, cs, g.ID)
		x.Strength, x.Order, x.Steps, x.Conflicts, x.Evidence = g.Reading.Strength, g.Order, g.Steps, g.Conflicts, g.Reading.Because
		x.Center = b.first(cs[0]).ID
		states := map[int]string{}
		for _, s := range g.Stated {
			if c, ok := b.at[s.File]; ok {
				states[c] = strings.TrimSpace(s.Version + " " + s.Date)
			}
		}
		for i, c := range cs {
			x.Members[i].States = states[c]
			b.family[c] = x.ID
		}
	}
}

// star puts a content beside the one that it was compared with. There is one
// collection for every center, and a member of one never leads to another.
func (b *builder) star(k Kind, center, c int, m Member) {
	if center == c {
		return
	}
	key := string(k) + " " + strconv.Itoa(center)
	x := b.stars[key]
	if x == nil {
		x = b.add(k, b.first(center).SHA256)
		x.Center = b.first(center).ID
		b.stars[key] = x
		b.join(x, center, Member{How: "center"})
	} else if i, again := b.joined[place{x, c}]; again {
		x.Members[i].Evidence = append(x.Members[i].Evidence, m.Evidence...)
		return
	}
	b.join(x, c, m)
}

func (b *builder) relations(r relate.Result) {
	told := map[[2]int]bool{}
	for i := range r.Relations {
		x := &r.Relations[i]
		from, ok := b.at[x.From]
		if !ok {
			b.unused["file not in the analysis"]++
			continue
		}
		what, sure := string(x.Type), x.Strength
		kind, known := types[x.Type]
		if x.Type == relate.Holds {
			kind, known = Embedded, true
		}
		if x.Reading != nil {
			what, sure = x.Reading.What, x.Reading.Strength
			if k, ok := readings[what]; ok {
				kind, known = k, true
			} else if what != "same-transaction" {
				known = false
			}
		}
		if x.To == "" {
			o := Open{File: b.first(from).ID, How: what, Fits: x.Fits, Why: "several files fit equally well, and nothing decides between them"}
			for _, c := range b.find(x.Candidates) {
				o.Candidates = append(o.Candidates, b.first(c).ID)
			}
			b.open = append(b.open, o)
			continue
		}
		to, ok := b.at[x.To]
		if !ok {
			b.unused["file not in the analysis"]++
			continue
		}
		if !known || strength(sure) == 0 {
			b.unused[what]++
			continue
		}
		m := Member{How: what, Strength: sure, Against: x.Conflicts, Notes: x.Limits}
		for _, e := range x.Evidence {
			m.Evidence = append(m.Evidence, e.What)
		}
		if x.Reading != nil {
			m.Evidence = append(m.Evidence, x.Reading.Because...)
		}
		switch kind {
		case References:
			if d := b.deal[from]; what == "same-transaction" && d != "" && d == b.deal[to] {
				continue // the transaction says it already
			}
		case Embedded: // the holder comes first in the relation
			if b.first(to).Bytes < fewBytes {
				b.unused["holds a file of a few bytes"]++
				continue
			}
			if len(x.Evidence) > 0 {
				m.Notes = append(m.Notes, "at "+x.Evidence[0].At)
			}
			b.star(kind, from, to, m)
			continue
		case Versions:
			if f := b.family[from]; f != "" && f == b.family[to] {
				continue
			}
		case Siblings:
			// Neither is the center, so one direction is enough.
			if told[[2]int{to, from}] {
				continue
			}
			told[[2]int{from, to}] = true
			if b.stars[string(kind)+" "+strconv.Itoa(from)] != nil && b.stars[string(kind)+" "+strconv.Itoa(to)] == nil {
				from, to = to, from
			}
		}
		if kind == Damaged || kind == Renditions || kind == Pictures {
			b.unit[from] = b.unit[to]
		}
		b.star(kind, to, from, m)
	}
}

func (b *builder) shared(what, why string, cs []int) {
	c := Common{What: what, Why: why, Count: len(cs)}
	for _, i := range cs[:min(len(cs), mostListed)] {
		c.Files = append(c.Files, b.first(i).ID)
	}
	b.common = append(b.common, c)
}

// numbers uses the ids that several documents state. relate groups them only
// where they are labelled alike.
func (b *builder) numbers(r relate.Result) {
	// A file that shares many numbers with others lists them. It does not state
	// what it is itself about.
	many := map[int]int{}
	for _, g := range r.SharedIDs {
		for _, c := range b.find(g.Files) {
			many[c]++
		}
	}
	for _, g := range r.SharedIDs {
		all := b.find(g.Files)
		if len(all) < 2 || g.Reading == nil {
			continue
		}
		cs := slices.DeleteFunc(slices.Clone(all), func(c int) bool { return many[c] > mostNumbers || b.first(c).Table })
		if len(cs) < len(all) {
			b.unused["number in a list or table"]++
		}
		if len(cs) < 2 {
			continue
		}
		switch {
		case g.Reading.What == "same-project" && g.Reading.Strength == relate.Possible:
			var all []string
			for _, c := range cs {
				all = append(all, b.first(c).SHA256)
			}
			slices.Sort(all)
			x := b.add(Project, strings.Join(all, " "))
			x.From, x.Strength, x.Evidence = g.ID, relate.Possible, append([]string{g.Evidence.What}, g.Reading.Because...)
			for _, c := range cs {
				b.join(x, c, Member{})
			}
		case g.Reading.What == "same-transaction" && g.Reading.Strength == relate.Possible:
			if b.opt.Transactions {
				b.deals = append(b.deals, deal{contents: cs, from: g.ID, because: g.Reading.Because})
			} else {
				b.unused["same-transaction"]++
			}
		default:
			b.shared("shared "+string(g.Type)+" number", strings.Join(g.Reading.Because, "; "), cs)
		}
	}
}

// materials lists what many files have in common without belonging together.
func (b *builder) materials(r relate.Result) {
	for _, g := range r.Templates {
		if cs := b.find(g.Files); len(cs) > 1 {
			b.shared("form", "one form filled in differently, so each is about something else", cs)
		}
	}
	for _, g := range r.Passages {
		if cs := b.find(g.Files); len(cs) > 1 {
			b.shared("passage", "about "+strconv.Itoa(g.Words)+" common words, as in a notice or a quotation", cs)
		}
	}
	for _, s := range r.Shared {
		var ids []string
		for _, w := range s.In {
			ids = append(ids, w.File)
		}
		if cs := b.find(ids); len(cs) > 1 {
			b.shared("component", "a stored part such as a logo or a font, which is no file here", cs)
		}
	}
}

// holders takes out what so many files hold or refer to that it says nothing
// about any of them.
func (b *builder) holders() {
	holders := map[int]map[string]bool{} // sources of the files that hold a content
	for _, x := range b.all {
		if x.Kind == Embedded {
			for _, c := range x.contents[1:] {
				if holders[c] == nil {
					holders[c] = map[string]bool{}
				}
				holders[c][b.source(x.contents[0])] = true
			}
		}
	}
	var drop []int
	for c, h := range holders {
		if len(h) > mostHolders || b.standard([]int{c}) {
			drop = append(drop, c)
		}
	}
	slices.Sort(drop)
	for _, c := range drop {
		why := fmt.Sprintf("%d unrelated files hold it, as with a logo", len(holders[c]))
		if b.standard([]int{c}) {
			why = "a licence or notice, which many files hold"
		}
		b.shared("embedded file", why, []int{c})
	}
	for _, x := range b.all {
		switch {
		case x.Kind == Embedded:
			var ms []Member
			var cs []int
			for i, c := range x.contents {
				if _, out := slices.BinarySearch(drop, c); i == 0 || !out {
					ms, cs = append(ms, x.Members[i]), append(cs, c)
				}
			}
			x.Members, x.contents = ms, cs
		case (x.Kind == Renditions || x.Kind == Versions) && b.standard(x.contents):
			b.shared("standard text", "parts or forms of a licence or notice that unrelated projects share", x.contents)
			x.Members, x.contents = nil, nil
		case x.Kind == References && len(x.Members) > mostReferrers+1:
			b.shared("much cited document", fmt.Sprintf("%d documents refer to the first one", len(x.Members)-1), x.contents)
			x.Members, x.contents = nil, nil
		}
	}
}

// contradict compares versions with transactions. Papers of two transactions are
// not versions of one paper, however much of their form is equal.
func (b *builder) contradict() {
	for _, x := range b.all {
		if x.Kind != Versions {
			continue
		}
		deals := map[string]bool{}
		for _, c := range x.contents {
			if d := b.deal[c]; d != "" {
				deals[d] = true
			}
		}
		if len(deals) > 1 && len(deals) == len(x.contents) {
			b.shared("form", "papers of different transactions with much text in common", x.contents)
			x.Members, x.contents = nil, nil
			continue
		}
		if len(deals) > 1 {
			x.Conflicts = append(slices.Clone(x.Conflicts), fmt.Sprintf("they belong to %d different transactions, so they may be papers of one form", len(deals)))
		}
	}
	b.all = slices.DeleteFunc(b.all, func(x *Collection) bool { return len(x.Members) < 2 })
}

// source joins versions of one document, which hold the same pictures.
func (b *builder) source(c int) string {
	return cmp.Or(b.family[c], strconv.Itoa(b.unit[c]))
}

func (b *builder) finish() Result {
	r := Result{Collections: b.all, Open: b.open, Common: b.common}
	if r.Collections == nil {
		r.Collections = []*Collection{}
	}
	s := &r.Summary
	*s = Summary{Files: len(b.files), Contents: len(b.contents), Collections: map[Kind]int{}, Undecided: len(b.open), Unused: b.unused}
	in := make([]int, len(b.contents))
	part := map[string]int{} // of an exclusive kind and content, without centers
	centers := map[string][]string{}
	pair := func(k Kind, c int) string { return string(k) + " " + strconv.Itoa(c) }
	for _, x := range b.all {
		for i, c := range x.contents {
			in[c]++
			if rules[x.Kind].exclusive && (i > 0 || x.Members[0].How != "center") {
				part[pair(x.Kind, c)]++
			}
		}
		if x.Center != "" {
			c := b.at[x.Center]
			centers[pair(x.Kind, c)] = append(centers[pair(x.Kind, c)], x.ID)
		}
	}
	for i := range b.open {
		o := &b.open[i]
		if k, ok := readings[o.How]; ok {
			for _, id := range o.Candidates {
				o.Collections = append(o.Collections, centers[pair(k, b.at[id])]...)
			}
		}
	}
	ids := map[string]int{}
	for _, x := range b.all {
		if ids[x.ID]++; ids[x.ID] > 1 {
			x.ID += "-" + strconv.Itoa(ids[x.ID])
		}
		b.describe(x, in, func(c int) bool { return part[pair(x.Kind, c)] > 1 })
		b.name(x)
	}
	b.distinct()
	for _, x := range b.all {
		s.Collections[x.Kind]++
		s.Members += len(x.Members)
		if !x.Neutral {
			s.Named++
		}
	}
	for c, n := range in {
		switch {
		case n == 0:
			s.Unassigned += len(b.contents[c])
		case n > 1:
			s.Several += len(b.contents[c])
		}
	}
	rank := map[Kind]int{}
	for i, k := range Kinds {
		rank[k] = i
	}
	slices.SortStableFunc(r.Collections, func(p, q *Collection) int {
		return cmp.Or(cmp.Compare(rank[p.Kind], rank[q.Kind]), cmp.Compare(b.at[p.Members[0].File], b.at[q.Members[0].File]), strings.Compare(p.ID, q.ID))
	})
	return r
}

// describe fills in what follows from the members.
func (b *builder) describe(x *Collection, in []int, twice func(int) bool) {
	undecided, against := 0, 0
	for i := range x.Members {
		m := &x.Members[i]
		if note := b.exported(m.File, x.Kind == Files); note != "" {
			m.Notes = append(slices.Clone(m.Notes), note)
		}
		if x.Kind == Files {
			x.Files++
			continue
		}
		c := x.contents[i]
		x.Files += len(b.contents[c])
		m.Also = in[c] - 1
		m.Undecided = m.How != "center" && twice(c)
		if m.Undecided {
			undecided++
		}
		if len(m.Against) > 0 {
			against++
		}
		if m.Strength != "" && strength(m.Strength) < strength(x.Strength) {
			x.Strength = m.Strength
		}
		if why := b.first(c).Undone; why != "" {
			m.Notes = append(slices.Clone(m.Notes), "its analysis is incomplete: "+why)
		}
		if m.How == "center" && x.Kind == Damaged && twice(c) {
			m.Notes = append(slices.Clone(m.Notes), "it fits other files as a damaged copy itself")
		}
	}
	if x.Look == "" {
		x.Look = cmp.Or(x.Center, x.Members[0].File)
	}
	if undecided > 0 {
		x.Review = append(x.Review, fmt.Sprintf("%d members fit another collection of this kind as well", undecided))
	}
	if against > 0 {
		x.Review = append(x.Review, fmt.Sprintf("something speaks against %d members", against))
	}
	if len(x.Conflicts) > 0 {
		x.Review = append(x.Review, "the members contradict each other")
	}
	if x.Kind == Versions && x.Order == "none" {
		x.Review = append(x.Review, "nothing says which came first")
	}
	if n := len(x.Members); strength(x.Strength) < 3 && n > 100 {
		x.Review = append(x.Review, fmt.Sprintf("%d members are many for an uncertain relation", n))
	}
}

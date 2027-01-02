package engine

import (
	"cmp"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// What a row takes part in. It is noted once, because every query asks again.
const (
	markRelated uint8 = 1 << iota
	markVersions
	markSeveral
	markUnsettled
)

// mark notes for every row what relations and collections say about it.
func (c *Catalog) mark() {
	for i := range c.rows {
		r, k := &c.rows[i], c.same(i)
		for _, l := range c.links[k] {
			r.marks |= markRelated
			if l.in == inFamilies {
				r.marks |= markVersions
			}
		}
		if len(c.groups[k]) > 1 {
			r.marks |= markSeveral
		}
		if len(c.open[k]) > 0 {
			r.marks |= markUnsettled
		}
	}
}

// Reason is why some files were not read completely.
type Reason struct {
	Why   string `json:"why"`
	Files int    `json:"files"`
}

// Gap is something that a report says it left out.
type Gap struct {
	Report string `json:"report"` // names, relations, combined or collections
	What   string `json:"what"`
	// Chosen means that the scan was not asked for it. That is no fault.
	Chosen bool `json:"chosen,omitempty"`
}

// EqualCount is about files with the same checksum.
type EqualCount struct {
	Groups int `json:"groups"`
	Files  int `json:"files"` // in these groups
	// Extra is the size of all copies but one of each group. It says nothing
	// about what may be deleted. Stored leaves out paths that share their
	// storage, and covers only the groups in which somebody looked.
	Extra    int64 `json:"extra"`
	Stored   int64 `json:"stored"`
	Unlooked int   `json:"unlooked"` // groups without that information
}

// RelatedCount is about relations other than equal bytes.
type RelatedCount struct {
	Files    int            `json:"files"` // with at least one
	Links    map[Kin]int    `json:"links"`
	Families int            `json:"families"`
	Versions int            `json:"versions"` // files in a family, with their copies
	Orders   map[string]int `json:"orders"`
	// Contradictory families hold statements that exclude each other.
	Contradictory int `json:"contradictory"`
}

// CollectionCount is about groups that were proposed or made by a person.
type CollectionCount struct {
	All       int                     `json:"all"`
	Kinds     map[collect.Kind]int    `json:"kinds"`
	Strength  map[relate.Strength]int `json:"strength"`
	Named     int                     `json:"named"`
	Doubtful  int                     `json:"doubtful"`
	Several   int                     `json:"several"`   // files in more than one
	Unsettled int                     `json:"unsettled"` // files that fit several others and joined none
	Without   int                     `json:"without"`   // files in none that is not rejected
	Progress  Progress                `json:"progress"`
}

// Overview counts what the reports of a workspace say. It measures nothing
// itself: Own, Borrowed and Unnamed tell how many files have a proposal, and
// nobody knows from them how many proposals are right.
type Overview struct {
	Files int            `json:"files"`
	Types map[string]int `json:"types"`

	Own      int              `json:"own"` // named from their own evidence
	Borrowed int              `json:"borrowed"`
	Unnamed  int              `json:"unnamed"`
	Review   map[app.Care]int `json:"review"`

	// Damaged files miss something. NotRead files met a limit or have no
	// reader, and nothing is known to be wrong with them. Unreadable ones could
	// not be processed, whatever the cause. A file can count in several.
	Damaged     int      `json:"damaged"`
	NotRead     int      `json:"notRead"`
	Unreadable  int      `json:"unreadable"`
	NotExamined int      `json:"notExamined"`
	Reasons     []Reason `json:"reasons,omitempty"` // of NotRead, the most frequent first
	// Refusals say why files count as Unreadable, the most frequent first.
	Refusals []Reason `json:"refusals,omitempty"`

	Equal       EqualCount       `json:"equal"`
	Related     *RelatedCount    `json:"related,omitempty"`     // nil without a report of relate
	Collections *CollectionCount `json:"collections,omitempty"` // nil without collections

	Gaps []Gap `json:"gaps,omitempty"`
	// Parts are the optional parts that the scan did not have or that broke.
	Parts []app.Component `json:"parts,omitempty"`
}

const (
	mostReasons = 12
	mostGaps    = 50 // of one report
)

func frequent(all map[string]int) (out []Reason) {
	for text, n := range all {
		out = append(out, Reason{text, n})
	}
	slices.SortFunc(out, func(a, b Reason) int { return cmp.Or(b.Files-a.Files, strings.Compare(a.Why, b.Why)) })
	return out[:min(len(out), mostReasons)]
}

// Overview counts everything once. That takes some milliseconds for a hundred
// thousand files.
func (c *Catalog) Overview() Overview {
	o := Overview{Files: len(c.rows), Types: map[string]int{}, Review: map[app.Care]int{}}
	why, no := map[string]int{}, map[string]int{}
	related, versions, several, unsettled := 0, 0, 0, 0
	for i := range c.rows {
		f := &c.rows[i]
		o.Types[f.Type]++
		o.Review[f.Review]++
		switch {
		case f.Proposed == "":
			o.Unnamed++
		case f.Borrowed:
			o.Borrowed++
		default:
			o.Own++
		}
		for _, x := range []struct {
			n   *int
			yes bool
		}{
			{&o.Damaged, f.Damage != ""}, {&o.NotRead, f.NotRead != ""}, {&o.Unreadable, f.Finding == app.Unreadable}, {&o.NotExamined, f.Finding == app.NotExamined},
			{&related, f.marks&markRelated != 0}, {&versions, f.marks&markVersions != 0}, {&several, f.marks&markSeveral != 0}, {&unsettled, f.marks&markUnsettled != 0},
		} {
			if x.yes {
				*x.n++
			}
		}
		if f.NotRead != "" {
			why[f.NotRead]++
		}
		if f.refusal != "" {
			no[f.refusal]++
		}
	}
	o.Reasons, o.Refusals = frequent(why), frequent(no)

	for _, files := range c.copies {
		if len(files) < 2 {
			continue
		}
		g := c.copyRow(files)
		o.Equal.Groups++
		o.Equal.Files += g.Files
		o.Equal.Extra += g.Extra
		if g.Reclaimable != nil {
			o.Equal.Stored += *g.Reclaimable
		} else {
			o.Equal.Unlooked++
		}
	}
	gaps := func(report string, chosen bool, texts []string) {
		for _, s := range texts[:min(len(texts), mostGaps)] {
			o.Gaps = append(o.Gaps, Gap{report, s, chosen})
		}
	}
	gaps("names", false, c.names.Head.Incomplete)
	for _, p := range c.names.Head.Components {
		if p.Missing() {
			o.Parts = append(o.Parts, p)
		}
	}
	if c.rel != nil {
		o.Related = &RelatedCount{Files: related, Links: map[Kin]int{}, Families: len(c.rel.Families), Versions: versions, Orders: map[string]int{}}
		for n := range c.rel.Relations {
			r := &c.rel.Relations[n]
			o.Related.Links[kinOf(string(r.Type), r.Strength, r.Reading)]++
		}
		for _, l := range c.named {
			f := c.found(l)
			o.Related.Links[kinOf(f.kind, f.strength, f.reading)]++
		}
		for i := range c.rel.Families {
			o.Related.Orders[c.rel.Families[i].Order]++
			if len(c.rel.Families[i].Conflicts) > 0 {
				o.Related.Contradictory++
			}
		}
		gaps("relations", false, c.rel.Incomplete)
		gaps("relations", true, c.rel.NotLooked)
	}
	if c.combined != nil {
		gaps("combined", false, c.combined.Head.Incomplete)
	}
	if c.review != nil {
		v := c.review.View()
		n := &CollectionCount{All: len(v.Items), Kinds: map[collect.Kind]int{}, Strength: map[relate.Strength]int{}, Several: several, Unsettled: unsettled, Without: len(v.Unassigned()), Progress: c.review.Progress()}
		for _, i := range v.Items {
			n.Kinds[i.Kind]++
			n.Strength[i.Strength]++
			if !i.Neutral {
				n.Named++
			}
			if doubtful(i) {
				n.Doubtful++
			}
		}
		o.Collections = n
		gaps("collections", false, v.Report.Incomplete)
	}
	// A later report passes on what an earlier one said, with a word before it.
	var told []Gap
	for _, g := range o.Gaps {
		if !slices.ContainsFunc(told, func(old Gap) bool { return strings.HasSuffix(g.What, old.What) }) {
			told = append(told, g)
		}
	}
	o.Gaps = told
	return o
}

// ---- families of versions

// FamilyQuery chooses families of versions. The zero value means all, in the
// order of the report.
type FamilyQuery struct {
	Text string `json:"text,omitempty"` // in a path or proposed name of a member, or in the title
	// Orders are complete, partial and none.
	Orders        []string `json:"orders,omitempty"`
	Contradictory *bool    `json:"contradictory,omitempty"`
	Sort          Sort     `json:"sort,omitempty"` // see familyOrders
	Descending    bool     `json:"descending,omitempty"`
	Window
}

// ByFiles orders groups by their size.
const ByFiles Sort = "files"

// FamilyRow is a set of documents that seem to be versions of one another.
type FamilyRow struct {
	ID        string         `json:"id"`
	Title     string         `json:"title,omitempty"` // that its collection found in the text of members
	Label     string         `json:"label,omitempty"` // of one without a title, see shared
	First     string         `json:"first"`           // path of the one that the others were compared with
	Proposed  string         `json:"proposed,omitempty"`
	Files     int            `json:"files"` // different contents
	Order     string         `json:"order"` // as the documents state it: complete, partial or none
	Reading   relate.Reading `json:"reading"`
	Conflicts []string       `json:"conflicts,omitempty"`
}

func (c *Catalog) familyRow(f *relate.Family) FamilyRow {
	x := FamilyRow{ID: f.ID, Files: len(f.Files), Order: f.Order, Reading: f.Reading, Conflicts: f.Conflicts[:min(len(f.Conflicts), mostTold)]}
	if len(f.Files) > 0 {
		r, _ := c.Row(f.Files[0])
		x.First, x.Proposed = r.Path, r.Proposed
	}
	if x.Title = c.titleOf(f); x.Title == "" {
		x.Label = c.shared(f.Files)
	}
	return x
}

// mentions says whether a text is in the path or the proposed name of a file.
func (c *Catalog) mentions(id, text string) bool {
	i, ok := c.at[id]
	return ok && c.rows[i].says(text)
}

// Families lists families of versions.
func (c *Catalog) Families(q FamilyQuery) (Page[FamilyRow], error) {
	order, ok := familyOrders[q.Sort]
	if q.Sort != "" && !ok {
		return Page[FamilyRow]{}, wrongSort(q.Sort, familyOrders)
	}
	for _, o := range q.Orders {
		if o != "complete" && o != "partial" && o != "none" {
			return Page[FamilyRow]{}, SettingError{"orders", "can be complete, partial or none"}
		}
	}
	text := wanted(q.Text)
	var all []*relate.Family
	if c.rel != nil {
		for i := range c.rel.Families {
			f := &c.rel.Families[i]
			if !among(q.Orders, f.Order) || !agrees(q.Contradictory, len(f.Conflicts) > 0) ||
				text != "" && !slug(c.titleOf(f), text) && !slices.ContainsFunc(f.Files, func(id string) bool { return c.mentions(id, text) }) {
				continue
			}
			all = append(all, f)
		}
	}
	if order != nil {
		all = stand(all, q.Descending, func(f *relate.Family) standing[*relate.Family] {
			title := c.titleOf(f)
			label := strings.ToLower(cmp.Or(title, c.shared(f.Files), c.familyRow(f).Proposed))
			s := standing[*relate.Family]{files: len(f.Files), title: label, untitled: label == "", id: f.ID}
			order(c, f, &s)
			return s
		})
	} else if q.Descending {
		slices.Reverse(all)
	}
	return cutTo(all, q.Window, c.familyRow)
}

// familyOrders are the columns of a list of families.
var familyOrders = map[Sort]func(*Catalog, *relate.Family, *standing[*relate.Family]){
	ByFiles: func(_ *Catalog, f *relate.Family, s *standing[*relate.Family]) { s.number = int64(len(f.Files)) },
	ByPath:  func(c *Catalog, f *relate.Family, s *standing[*relate.Family]) { s.text = c.familyRow(f).First },
	ByName: func(_ *Catalog, _ *relate.Family, s *standing[*relate.Family]) {
		s.text, s.nameless = s.title, s.untitled
	},
	ByFirm: func(_ *Catalog, f *relate.Family, s *standing[*relate.Family]) {
		s.number = int64(firm(f.Reading.Strength))
	},
	ByStated: func(_ *Catalog, f *relate.Family, s *standing[*relate.Family]) {
		s.number = int64(slices.Index([]string{"none", "partial", "complete"}, f.Order))
	},
	ByConflict: func(_ *Catalog, f *relate.Family, s *standing[*relate.Family]) { s.number = int64(len(f.Conflicts)) },
}

// titleOf is the title that the collection of a family found in the text of
// members.
func (c *Catalog) titleOf(f *relate.Family) string {
	if i := c.from[f.ID]; i != nil && !i.Neutral {
		return i.Name
	}
	return ""
}

// slug says whether a title holds a text. Titles have hyphens between their
// words, and a person may type spaces.
func slug(title, text string) bool {
	title = strings.ToLower(title)
	return title != "" && (strings.Contains(title, text) || strings.Contains(strings.ReplaceAll(title, "-", " "), text))
}

// VersionRow is one member of a family.
type VersionRow struct {
	File     FileRow `json:"file"`
	Unlisted bool    `json:"unlisted,omitempty"`
	// Says is the version and date that the document states about itself.
	Says string `json:"says,omitempty"`
	// Place is set only in a complete order: 1 is the earliest. Two formats of
	// one version have the same.
	Place int `json:"place,omitempty"`
	Steps int `json:"steps"` // statements about its order that are listed
	// With are the relations with the first one that made it a member.
	With []LinkRow `json:"with,omitempty"`
}

// FamilyDetail is everything about one family.
type FamilyDetail struct {
	Family     FamilyRow        `json:"family"`
	First      FileRow          `json:"first"`
	Collection string           `json:"collection,omitempty"` // that rests on it
	Limits     []string         `json:"limits,omitempty"`
	Places     int              `json:"places,omitempty"`   // in a complete order
	Ordered    int              `json:"ordered"`            // pairs whose order is stated
	Pairs      int              `json:"pairs"`              // that could have one
	Steps      int              `json:"steps"`              // see FamilySteps
	Silent     int              `json:"silent"`             // members that no listed statement places
	Members    Page[VersionRow] `json:"members"`            // in their stated order if that is complete
	Unlisted   int              `json:"unlisted,omitempty"` // members that the analysis doesn't list
}

// mostWith is how many relations between two files are told.
const mostWith = 3

func (c *Catalog) family(id string) (*relate.Family, error) {
	l, ok := c.named[id]
	if !ok || l.in != inFamilies {
		return nil, ErrNotFound
	}
	return &c.rel.Families[l.n], nil
}

// Family reads one family with a page of its members.
func (c *Catalog) Family(id string, w Window) (FamilyDetail, error) {
	f, err := c.family(id)
	if err != nil {
		return FamilyDetail{}, err
	}
	d := FamilyDetail{Family: c.familyRow(f), Limits: []string{collect.Versions.Limit()}, Ordered: f.Ordered, Pairs: f.Pairs, Steps: len(f.Steps)}
	if i := c.from[id]; i != nil {
		d.Collection = i.ID
	}
	first := ""
	if len(f.Files) > 0 {
		first = f.Files[0]
		d.First, _ = c.Row(first)
	}
	steps := map[string]int{}
	for _, s := range f.Steps {
		steps[s.Earlier]++
		steps[s.Later]++
	}
	for _, id := range f.Files {
		if steps[id] == 0 {
			d.Silent++
		}
		if _, ok := c.at[id]; !ok {
			d.Unlisted++
		}
	}
	files, place := f.Files, map[string]int{}
	if f.Order == "complete" {
		if place, d.Places = places(f); place != nil {
			files = slices.Clone(files)
			slices.SortStableFunc(files, func(a, b string) int { return place[a] - place[b] })
		}
	}
	says := map[string]string{}
	for _, v := range f.Stated {
		says[v.File] = strings.Trim(v.Version+", "+v.Date, ", ")
	}
	d.Members, err = cutTo(files, w, func(id string) VersionRow {
		x := VersionRow{Says: says[id], Place: place[id], Steps: steps[id]}
		row, ok := c.Row(id)
		x.File, x.Unlisted = row, !ok
		if ok && id != first {
			x.With = c.between(id, first)
		}
		return x
	})
	return d, err
}

// places numbers the members of a complete order. It returns nil when the steps
// go round in a circle, which relate never writes but a report could hold.
func places(f *relate.Family) (at map[string]int, n int) {
	before, next := map[string]int{}, map[string][]string{}
	for _, s := range f.Steps {
		before[s.Later]++
		next[s.Earlier] = append(next[s.Earlier], s.Later)
	}
	at = map[string]int{}
	var ready []string
	for _, id := range f.Files {
		if before[id] == 0 {
			at[id] = 1
			ready = append(ready, id)
		}
	}
	for ; len(ready) > 0; ready = ready[1:] {
		id := ready[0]
		n = max(n, at[id])
		for _, later := range next[id] {
			at[later] = max(at[later], at[id]+1)
			if before[later]--; before[later] == 0 {
				ready = append(ready, later)
			}
		}
	}
	for _, left := range before {
		if left > 0 {
			return nil, 0
		}
	}
	return at, n
}

// FamilySteps lists what the documents state about their order.
func (c *Catalog) FamilySteps(id string, w Window) (Page[StepRow], error) {
	f, err := c.family(id)
	if err != nil {
		return Page[StepRow]{}, err
	}
	return cutTo(f.Steps, w, func(s relate.Step) StepRow {
		earlier, _ := c.Row(s.Earlier)
		later, _ := c.Row(s.Later)
		return StepRow{earlier, later, s.Because}
	})
}

// between lists the relations that join two files, or copies of them.
func (c *Catalog) between(file, other string) (out []LinkRow) {
	i, ok := c.at[file]
	n, known := c.at[other]
	if !ok || !known || c.same(i) == c.same(n) {
		return nil
	}
	content := c.same(n)
	for _, l := range c.links[c.same(i)] {
		if l.in == inFamilies {
			continue // it rests on the others
		}
		f := c.found(l)
		if r := f.relation; r != nil {
			if !c.is(r.From, content) && !c.is(r.To, content) {
				continue
			}
		} else if !slices.ContainsFunc(f.files, func(id string) bool { return c.is(id, content) }) {
			continue
		}
		if out = append(out, c.linkRow(l, file)); len(out) == mostWith {
			break
		}
	}
	return out
}

// ---- collections

// CollectionDetail is everything about one collection.
type CollectionDetail struct {
	CollectionRow
	NameWhy    string          `json:"nameWhy,omitempty"`
	OtherNames []collect.Title `json:"otherNames,omitempty"`
	Evidence   []string        `json:"evidence,omitempty"`
	Conflicts  []string        `json:"conflicts,omitempty"`
	Order      string          `json:"order,omitempty"`
	// Center is what the others were compared with, OpenFirst the one to look at
	// first. Neither is said to be the original.
	Center    *FileRow `json:"center,omitempty"`
	OpenFirst *FileRow `json:"openFirst,omitempty"`
	// Link is the group of relations that it rests on, where there is one.
	Link      string          `json:"link,omitempty"`
	Undecided int             `json:"undecided"` // members that fit another collection of this kind too
	Overlap   int             `json:"overlap"`   // members that are in other collections as well
	Removed   int             `json:"removed,omitempty"`
	Page      Page[MemberRow] `json:"page"` // of members
}

// Collection reads one collection with a page of its members.
func (c *Catalog) Collection(id string, w Window) (CollectionDetail, error) {
	if c.review == nil {
		return CollectionDetail{}, ErrNotFound
	}
	i, err := c.review.View().Find(id)
	if err != nil || i.ID != id {
		return CollectionDetail{}, ErrNotFound
	}
	d := CollectionDetail{CollectionRow: c.collectionRow(i), NameWhy: i.NameWhy, OtherNames: i.OtherName[:min(len(i.OtherName), mostTold)], Evidence: i.Evidence[:min(len(i.Evidence), mostTold)], Conflicts: i.Conflicts[:min(len(i.Conflicts), mostTold)], Order: i.Order, Removed: i.Removed}
	d.Look = d.Look[:min(len(d.Look), mostTold)]
	known := func(id string) *FileRow {
		if r, ok := c.Row(id); ok {
			return &r
		}
		return nil
	}
	d.Center, d.OpenFirst = known(i.Center), known(cmp.Or(i.Prefer, i.Look))
	if _, ok := c.named[i.From]; ok {
		d.Link = i.From
	} else if i.Kind == collect.Files && len(i.Members) > 0 {
		d.Link = contentLink + i.Members[0].File
	}
	for _, m := range i.Members {
		if m.Undecided {
			d.Undecided++
		}
		if m.Also > 0 {
			d.Overlap++
		}
	}
	if d.Page, err = c.Members(id, w); err != nil {
		return d, err
	}
	for n := range d.Page.Items {
		if m := &d.Page.Items[n]; i.Center != "" && m.Member.File != i.Center {
			m.With = c.between(m.Member.File, i.Center)
		}
	}
	return d, nil
}

// OpenRow says that a file fits several others, so that it joined none.
type OpenRow struct {
	How        string    `json:"how"`
	Why        string    `json:"why"`
	Fits       int       `json:"fits"`
	Candidates []FileRow `json:"candidates"` // the first of them
}

func (c *Catalog) unsettled(i int) (out []OpenRow) {
	for _, n := range c.open[c.same(i)] {
		o := &c.review.View().Report.Open[n]
		x := OpenRow{How: o.How, Why: o.Why, Fits: o.Fits}
		for _, id := range o.Candidates[:min(len(o.Candidates), mostWith*4)] {
			if r, ok := c.Row(id); ok {
				x.Candidates = append(x.Candidates, r)
			}
		}
		out = append(out, x)
	}
	return out
}

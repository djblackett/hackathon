package engine

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Catalog answers questions about the reports of a workspace. It keeps one
// small row for each file and reads everything else when asked. It may be used
// by several goroutines, and it writes nothing.
type Catalog struct {
	w        Workspace
	names    *app.AnalysisIndex
	combined *app.CombinedIndex // nil without a report of combine
	rel      *app.Relations     // nil without a report of relate
	review   *Review            // nil without collections

	rows   []FileRow
	at     map[string]int    // rows by id
	copies map[string][]int  // rows by content
	links  map[string][]link // relations and groups by content, see same
	named  map[string]link   // groups by their id
	equal  map[string]*relate.Group
	groups map[string][]string      // collections by content, because a member stands for its copies
	from   map[string]*collect.Item // collections by the group of relations behind them
	open   map[string][]int         // undecided files by content, by their place in the report
}

// FileRow is one line of a table of files.
type FileRow struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Type     string `json:"type"` // images, documents, data, archives, audio, video or other
	Format   string `json:"format,omitempty"`
	Proposed string `json:"proposed,omitempty"` // filename
	// Borrowed means that the name comes from a related file.
	Borrowed   bool        `json:"borrowed,omitempty"`
	Level      string      `json:"level"`
	Confidence string      `json:"confidence,omitempty"`
	Basis      app.Basis   `json:"basis,omitempty"`
	Review     app.Care    `json:"review"`
	Finding    app.Finding `json:"finding"`
	Damage     string      `json:"damage,omitempty"`
	NotRead    string      `json:"notRead,omitempty"` // a limit or a missing reader, which is no damage
	Copies     int         `json:"copies,omitempty"`  // other files with the same bytes

	content string
	refusal string // why it is unreadable
	marks   uint8
}

// says looks for a text in the present path and the proposed name.
func (f *FileRow) says(text string) bool {
	return strings.Contains(strings.ToLower(filepath.ToSlash(f.Path)), text) || strings.Contains(strings.ToLower(f.Proposed), text)
}

// wanted prepares a text to search for. Either separator finds a folder on
// Windows.
func wanted(text string) string { return strings.ToLower(filepath.ToSlash(text)) }

// OpenCatalog reads the reports of a finished scan. Only the names are needed.
func (w Workspace) OpenCatalog() (*Catalog, error) { return w.catalog(true) }

// OpenUnfinished reads what a cancelled or failed scan had finished.
func (w Workspace) OpenUnfinished() (*Catalog, error) { return w.unfinished().catalog(false) }

func (w Workspace) catalog(review bool) (*Catalog, error) {
	c := &Catalog{w: w, at: map[string]int{}, copies: map[string][]int{}, links: map[string][]link{}, named: map[string]link{}, equal: map[string]*relate.Group{}, groups: map[string][]string{}, from: map[string]*collect.Item{}, open: map[string][]int{}}
	missing := func(err error) bool { return errors.Is(err, os.ErrNotExist) }
	var err error
	if c.names, err = app.IndexAnalysis(w.File(app.NamesFile), c.add); err != nil {
		if missing(err) {
			return nil, fmt.Errorf("there is no analysis in %q: %w", w.Dir, ErrNotFound)
		}
		return nil, err
	}
	for i := range c.rows {
		if n := len(c.copies[c.rows[i].content]); c.rows[i].content != "" {
			c.rows[i].Copies = n - 1
		}
	}
	if c.combined, err = app.IndexCombined(w.File(app.CombinedFileIn), c.borrow); err != nil && !missing(err) {
		return nil, err
	}
	r, err := app.ReadRelations(w.File(app.RelationsFile))
	switch {
	case err == nil:
		c.rel = &r
		c.index()
	case !missing(err):
		return nil, err
	}
	if !review || !w.Scanned() {
		c.mark()
		return c, nil
	}
	if c.review, err = w.OpenReview(); err != nil {
		return nil, err
	}
	v := c.review.View()
	for _, x := range v.Items {
		for _, m := range x.Members {
			if i, ok := c.at[m.File]; ok {
				k := c.same(i)
				if have := c.groups[k]; len(have) == 0 || have[len(have)-1] != x.ID {
					c.groups[k] = append(have, x.ID)
				}
			}
		}
		if x.From != "" && c.from[x.From] == nil {
			c.from[x.From] = x
		}
	}
	for n := range v.Report.Open {
		if i, ok := c.at[v.Report.Open[n].File]; ok {
			c.open[c.same(i)] = append(c.open[c.same(i)], n)
		}
	}
	c.mark()
	return c, nil
}

func (c *Catalog) add(f *app.Analyzed) {
	p := &f.Proposal
	refusal := ""
	if f.Finding == app.Unreadable {
		refusal = f.FindingWhy
	}
	c.at[f.ID] = len(c.rows)
	if f.SHA256 != "" {
		c.copies[f.SHA256] = append(c.copies[f.SHA256], len(c.rows))
	}
	c.rows = append(c.rows, FileRow{ID: f.ID, Path: f.Path, Bytes: f.Bytes, Type: app.Area(f.Format, f.Extension), Format: f.Format, Proposed: p.Filename, Level: p.Level, Confidence: p.Confidence,
		Basis: p.Basis, Review: p.Review, Finding: f.Finding, Damage: f.Damage, NotRead: f.NotRead, content: f.SHA256, refusal: refusal})
}

func (c *Catalog) borrow(f *app.CombinedFile) {
	i, ok := c.at[f.ID]
	if !ok || c.rows[i].Proposed != "" {
		return
	}
	for _, b := range f.Borrowed {
		if b.Use != evidence.UseRejected && b.Filename != "" {
			c.rows[i].Proposed, c.rows[i].Borrowed, c.rows[i].Review = b.Filename, true, f.Review
			return
		}
	}
}

// Head is the report of analyze without its files: settings, parts, counts
// and what is incomplete.
func (c *Catalog) Head() app.Analysis { return c.names.Head }

// Review returns the collections and decisions, or nil without any.
func (c *Catalog) Review() *Review { return c.review }

// ---- files

// Sort orders files.
type Sort string

const (
	ByPath     Sort = "path"
	ByName     Sort = "name" // proposed
	BySize     Sort = "size"
	ByType     Sort = "type"
	ByCopies   Sort = "copies"
	ByStrength Sort = "confidence"
)

// FileQuery chooses files. A list means any of its values, and an empty field
// means all.
type FileQuery struct {
	Text       string        `json:"text,omitempty"` // in the present path or the proposed name
	Types      []string      `json:"types,omitempty"`
	Formats    []string      `json:"formats,omitempty"`
	Levels     []string      `json:"levels,omitempty"`
	Confidence []string      `json:"confidence,omitempty"`
	Review     []app.Care    `json:"review,omitempty"`
	Findings   []app.Finding `json:"findings,omitempty"`
	Named      *bool         `json:"named,omitempty"`
	Damaged    *bool         `json:"damaged,omitempty"`
	NotRead    *bool         `json:"notRead,omitempty"`
	Copied     *bool         `json:"copied,omitempty"`
	Borrowed   *bool         `json:"borrowed,omitempty"`
	Collected  *bool         `json:"collected,omitempty"`  // in some collection that was not rejected
	Collection string        `json:"collection,omitempty"` // a member of this one
	Family     string        `json:"family,omitempty"`     // a member of this family of versions
	Reasons    []string      `json:"reasons,omitempty"`    // why a file was not read completely, or not at all
	// A file takes part in these with its content, so copies count as well.
	Related    *bool `json:"related,omitempty"`   // some relation besides equal bytes
	Versioned  *bool `json:"versioned,omitempty"` // some family of versions
	Several    *bool `json:"several,omitempty"`   // more than one collection
	Unsettled  *bool `json:"unsettled,omitempty"` // fits several others and joined none
	Sort       Sort  `json:"sort,omitempty"`
	Descending bool  `json:"descending,omitempty"`
	Window
}

func among[T comparable](wanted []T, have T) bool {
	return len(wanted) == 0 || slices.Contains(wanted, have)
}

func agrees(wanted *bool, have bool) bool { return wanted == nil || *wanted == have }

var sure = []string{"", "low", "medium", "high"}

var orders = map[Sort]func(a, b *FileRow) int{
	ByPath: func(a, b *FileRow) int { return 0 },
	ByName: func(a, b *FileRow) int { return strings.Compare(a.Proposed, b.Proposed) },
	BySize: func(a, b *FileRow) int { return cmp.Compare(a.Bytes, b.Bytes) },
	ByType: func(a, b *FileRow) int {
		return cmp.Or(strings.Compare(a.Type, b.Type), strings.Compare(a.Format, b.Format))
	},
	ByCopies:   func(a, b *FileRow) int { return cmp.Compare(a.Copies, b.Copies) },
	ByStrength: func(a, b *FileRow) int { return slices.Index(sure, a.Confidence) - slices.Index(sure, b.Confidence) },
	ByCare:     func(a, b *FileRow) int { return slices.Index(cares, a.Review) - slices.Index(cares, b.Review) },
}

// Files returns one page of files.
func (c *Catalog) Files(q FileQuery) (Page[FileRow], error) {
	order, ok := orders[cmp.Or(q.Sort, ByPath)]
	if !ok {
		return Page[FileRow]{}, SettingError{"sort", fmt.Sprintf("knows no order %q", q.Sort)}
	}
	if err := q.valid(); err != nil {
		return Page[FileRow]{}, err
	}
	var in map[string]bool
	if q.Collection != "" {
		if c.review == nil {
			return Page[FileRow]{}, ErrNotFound
		}
		i, err := c.review.View().Find(q.Collection)
		if err != nil {
			return Page[FileRow]{}, err
		}
		in = map[string]bool{}
		for _, m := range i.Members {
			in[m.File] = true
		}
	}
	if q.Family != "" {
		f, err := c.family(q.Family)
		if err != nil {
			return Page[FileRow]{}, err
		}
		both := map[string]bool{}
		for _, id := range f.Files {
			if in == nil || in[id] {
				both[id] = true
			}
		}
		in = both
	}
	var alone map[string]bool
	if q.Collected != nil {
		alone = map[string]bool{}
		if c.review == nil {
			return Page[FileRow]{}, ErrNotFound
		}
		for _, f := range c.review.View().Unassigned() {
			alone[f.ID] = true
		}
	}
	text := wanted(q.Text)
	var found []*FileRow
	for i := range c.rows {
		f := &c.rows[i]
		if in != nil && !in[f.ID] || alone != nil && alone[f.ID] == *q.Collected ||
			!among(q.Types, f.Type) || !among(q.Formats, f.Format) || !among(q.Levels, f.Level) || !among(q.Confidence, f.Confidence) || !among(q.Review, f.Review) || !among(q.Findings, f.Finding) ||
			!agrees(q.Named, f.Proposed != "") || !agrees(q.Damaged, f.Damage != "") || !agrees(q.NotRead, f.NotRead != "") || !agrees(q.Copied, f.Copies > 0) || !agrees(q.Borrowed, f.Borrowed) || !among(q.Reasons, f.NotRead) && (f.refusal == "" || !among(q.Reasons, f.refusal)) ||
			!agrees(q.Related, f.marks&markRelated != 0) || !agrees(q.Versioned, f.marks&markVersions != 0) || !agrees(q.Several, f.marks&markSeveral != 0) || !agrees(q.Unsettled, f.marks&markUnsettled != 0) ||
			text != "" && !f.says(text) {
			continue
		}
		found = append(found, f)
	}
	slices.SortStableFunc(found, func(a, b *FileRow) int {
		n := order(a, b)
		if n == 0 {
			n = strings.Compare(a.Path, b.Path)
		}
		if q.Descending {
			return -n
		}
		return n
	})
	return cutTo(found, q.Window, func(f *FileRow) FileRow { return *f })
}

// Facet counts the values that files have, for a list of filters.
type Facet struct {
	Types   map[string]int      `json:"types"`
	Formats map[string]int      `json:"formats"`
	Levels  map[string]int      `json:"levels"`
	Review  map[app.Care]int    `json:"review"`
	Finding map[app.Finding]int `json:"findings"`
	Damaged int                 `json:"damaged"`
	NotRead int                 `json:"notRead"`
	Copied  int                 `json:"copied"`
	Files   int                 `json:"files"`
}

func (c *Catalog) Facets() Facet {
	out := Facet{Types: map[string]int{}, Formats: map[string]int{}, Levels: map[string]int{}, Review: map[app.Care]int{}, Finding: map[app.Finding]int{}, Files: len(c.rows)}
	for i := range c.rows {
		f := &c.rows[i]
		out.Types[f.Type]++
		out.Formats[f.Format]++
		out.Levels[f.Level]++
		out.Review[f.Review]++
		out.Finding[f.Finding]++
		for _, x := range []struct {
			n   *int
			yes bool
		}{{&out.Damaged, f.Damage != ""}, {&out.NotRead, f.NotRead != ""}, {&out.Copied, f.Copies > 0}} {
			if x.yes {
				*x.n++
			}
		}
	}
	return out
}

// mostTold is how many relations of one file are told at once.
const mostTold = 200

// Detail is everything about one file.
type Detail struct {
	Row      FileRow      `json:"row"`
	Analysis app.Analyzed `json:"analysis"`
	// Offers is what related files lend, with the reasons.
	Offers *app.CombinedFile `json:"offers,omitempty"`
	// Relations are the first of Related.
	Relations   []relate.Relation `json:"relations,omitempty"`
	Related     int               `json:"related"`
	Collections []CollectionRow   `json:"collections,omitempty"` // that hold it or an equal copy
	// Unsettled says where the file fits several others, so that it joined none.
	Unsettled []OpenRow `json:"unsettled,omitempty"`
}

// File reads the evidence of one file.
func (c *Catalog) File(id string) (d Detail, err error) {
	i, ok := c.at[id]
	if !ok {
		return d, fmt.Errorf("the file %q: %w", id, ErrNotFound)
	}
	d.Row = c.rows[i]
	if d.Analysis, err = c.names.File(id); err != nil {
		return d, changed(err)
	}
	if c.combined != nil {
		f, ok, err := c.combined.File(id)
		if err != nil {
			return d, changed(err)
		}
		if ok {
			d.Offers = &f
		}
	}
	for _, l := range c.links[c.same(i)] {
		if l.in != inRelations {
			continue
		}
		if x := &c.rel.Relations[l.n]; x.From == id || x.To == id {
			if d.Related++; d.Related <= mostTold {
				d.Relations = append(d.Relations, *x)
			}
		}
	}
	if c.review != nil {
		v := c.review.View()
		for _, id := range c.groups[c.same(i)] {
			if i, err := v.Find(id); err == nil {
				d.Collections = append(d.Collections, c.collectionRow(i))
			}
		}
		d.Unsettled = c.unsettled(i)
	}
	return d, nil
}

func changed(err error) error {
	if errors.Is(err, app.ErrReportChanged) {
		return ErrChanged
	}
	return err
}

// Copies lists the other files with the bytes of one.
func (c *Catalog) Copies(id string, w Window) (Page[FileRow], error) {
	i, ok := c.at[id]
	if !ok {
		return Page[FileRow]{}, ErrNotFound
	}
	var others []int
	if have := c.rows[i].content; have != "" {
		for _, n := range c.copies[have] {
			if n != i {
				others = append(others, n)
			}
		}
	}
	return cutTo(others, w, func(n int) FileRow { return c.rows[n] })
}

// ---- groups

// CopyRow is one group of files with equal bytes. It doesn't say which one is
// the original or which one to keep.
type CopyRow struct {
	ID      string `json:"id"` // of one of the files; Copies lists the others
	Path    string `json:"path"`
	LookWhy string `json:"lookWhy,omitempty"` // why this one is shown first
	Files   int    `json:"files"`
	Named   int    `json:"named"` // files with a name from their own evidence
	Bytes   int64  `json:"bytes"` // of one copy
	Total   int64  `json:"total"` // of all copies
	// Extra is the size of all copies but one. It doesn't say that they are
	// needless, or that deleting them would free that much. Reclaimable leaves
	// out Linked paths, which share their storage with another one. It is
	// missing when nobody looked at the storage, and still only an estimate.
	Extra       int64    `json:"extra"`
	Reclaimable *int64   `json:"reclaimable,omitempty"`
	Linked      int      `json:"linked,omitempty"`
	Notes       []string `json:"notes,omitempty"`
}

// CopyQuery chooses groups of equal files. The zero value means all, those with
// the most extra bytes first.
type CopyQuery struct {
	Text       string `json:"text,omitempty"` // in a path or proposed name of one of the files
	Sort       Sort   `json:"sort,omitempty"`
	Descending bool   `json:"descending,omitempty"`
	Window
}

var copyOrders = map[Sort]func(*CopyRow, *standing[CopyRow]){
	ByPath:  func(x *CopyRow, s *standing[CopyRow]) { s.text = x.Path },
	ByFiles: func(x *CopyRow, s *standing[CopyRow]) { s.number = int64(x.Files) },
	BySize:  func(x *CopyRow, s *standing[CopyRow]) { s.number = x.Bytes },
	ByTotal: func(x *CopyRow, s *standing[CopyRow]) { s.number = x.Total },
	ByExtra: func(x *CopyRow, s *standing[CopyRow]) { s.number = x.Extra },
	ByNamed: func(x *CopyRow, s *standing[CopyRow]) { s.number = int64(x.Named) },
}

// Duplicates lists groups of equal files.
func (c *Catalog) Duplicates(q CopyQuery) (Page[CopyRow], error) {
	order, ok := copyOrders[q.Sort]
	if q.Sort != "" && !ok {
		return Page[CopyRow]{}, wrongSort(q.Sort, copyOrders)
	}
	if err := q.valid(); err != nil {
		return Page[CopyRow]{}, err
	}
	text := wanted(q.Text)
	var out []CopyRow
	for _, files := range c.copies {
		if len(files) > 1 && (text == "" || slices.ContainsFunc(files, func(i int) bool { return c.rows[i].says(text) })) {
			out = append(out, c.copyRow(files))
		}
	}
	if order == nil {
		slices.SortFunc(out, func(a, b CopyRow) int { return cmp.Or(cmp.Compare(b.Extra, a.Extra), strings.Compare(a.Path, b.Path)) })
		if q.Descending {
			slices.Reverse(out)
		}
		return Cut(out, q.Window)
	}
	return Cut(stand(out, q.Descending, func(x CopyRow) standing[CopyRow] {
		s := standing[CopyRow]{files: x.Files, title: x.Path, id: x.ID}
		order(&x, &s)
		return s
	}), q.Window)
}

// CollectionRow is one line of a list of collections.
type CollectionRow struct {
	ID       string          `json:"id"`
	Kind     collect.Kind    `json:"kind"`
	Name     string          `json:"name,omitempty"`  // empty without a title
	First    string          `json:"first,omitempty"` // path of the member to open first, to tell untitled ones apart
	Why      string          `json:"why"`
	Limit    string          `json:"limit,omitempty"` // what the reason does not prove
	Strength relate.Strength `json:"strength"`
	Label    string          `json:"label,omitempty"` // of one without a title, see shared
	Members  int             `json:"members"`
	Files    int             `json:"files"` // with all copies
	State    collect.State   `json:"state,omitempty"`
	Reviewed bool            `json:"reviewed,omitempty"`
	Edited   bool            `json:"edited,omitempty"`
	Into     string          `json:"into,omitempty"` // the collection it was put into
	Doubtful bool            `json:"doubtful,omitempty"`
	Look     []string        `json:"look,omitempty"` // what to look at
}

func (c *Catalog) collectionRow(i *collect.Item) CollectionRow {
	x := CollectionRow{ID: i.ID, Kind: i.Kind, Why: i.Kind.Why(), Limit: i.Kind.Limit(), Strength: i.Strength, Members: len(i.Members), Files: i.Files, State: i.State, Reviewed: i.Reviewed, Edited: i.Edited, Into: i.Into, Doubtful: doubtful(i), Look: i.Collection.Review}
	if !i.Neutral {
		x.Name = i.Name
	} else {
		x.Label = c.shared(membersOf(i))
	}
	if r, ok := c.Row(cmp.Or(i.Prefer, i.Collection.Look)); ok {
		x.First = r.Path
	}
	return x
}

// Collections returns one page of collections.
func (c *Catalog) Collections(q CollectionQuery, w Window) (Page[CollectionRow], error) {
	if c.review == nil {
		return Page[CollectionRow]{}, ErrNotFound
	}
	all, err := c.review.Items(q)
	if err != nil {
		return Page[CollectionRow]{}, err
	}
	return cutTo(all, w, c.collectionRow)
}

// MemberRow is a member with its reasons.
type MemberRow struct {
	File FileRow `json:"file"`
	collect.Member
	// With are its relations with the center, in the details of a collection.
	With []LinkRow `json:"with,omitempty"`
}

// Members returns one page of the members of a collection.
func (c *Catalog) Members(id string, w Window) (Page[MemberRow], error) {
	if c.review == nil {
		return Page[MemberRow]{}, ErrNotFound
	}
	i, err := c.review.View().Find(id)
	if err != nil {
		return Page[MemberRow]{}, err
	}
	return cutTo(i.Members, w, func(m collect.Member) MemberRow {
		x := MemberRow{Member: m}
		if n, ok := c.at[m.File]; ok {
			x.File = c.rows[n]
		} else if f := c.review.View().File(m.File); f != nil {
			x.File = FileRow{ID: f.ID, Path: f.Path, Bytes: f.Bytes, Type: f.Area, Proposed: f.Filename, Borrowed: f.Borrowed}
		}
		return x
	})
}

// path returns the source of a file that the catalog knows. Nothing else can
// be opened through a catalog.
func (c *Catalog) path(id string) (*FileRow, error) {
	i, ok := c.at[id]
	if !ok {
		return nil, fmt.Errorf("the file %q: %w", id, ErrNotFound)
	}
	if !filepath.IsAbs(c.rows[i].Path) {
		return nil, errors.New("the scan used relative paths; scan again to look at files")
	}
	return &c.rows[i], nil
}

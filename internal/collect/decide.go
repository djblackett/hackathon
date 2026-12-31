package collect

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// ReportSchema and BookSchema change when a field changes its meaning.
const (
	ReportSchema = "collections-1"
	BookSchema   = "collection-decisions-1"
)

// Report is what Build found, with the files it is about.
type Report struct {
	Schema string `json:"schema"`
	Note   string `json:"note"`
	Rules  string `json:"rules"`
	// Options that shaped the result.
	Transactions bool `json:"transactions"`
	Identifying  bool `json:"identifying"`

	Complete   bool     `json:"complete"`
	Incomplete []string `json:"incomplete,omitempty"`
	Result
	Files []File `json:"files"`
	// Left lists files that changed since the reports, or are gone.
	Left []relate.Gap `json:"left,omitempty"`
}

// State is what a person decided about a collection.
type State string

const (
	Undecided State = ""
	Accepted  State = "accepted"
	Rejected  State = "rejected"
	Left      State = "left" // open on purpose
)

// Decision is what a person said about one collection. It approves a grouping
// and nothing else: no file is deleted, changed or named because of it.
type Decision struct {
	Collection string `json:"collection"`
	Kind       Kind   `json:"kind"`
	State      State  `json:"state,omitempty"`
	Reviewed   bool   `json:"reviewed,omitempty"`
	At         string `json:"at"`
	// Seen identifies the files, relations and strengths that the person saw.
	// When it does not fit any more, the decision no longer counts.
	Seen    string   `json:"seen"`
	Name    string   `json:"name,omitempty"`
	Prefer  string   `json:"prefer,omitempty"` // file to open first
	Removed []string `json:"removed,omitempty"`
	Parts   []Part   `json:"parts,omitempty"`
	// Of makes this a collection that a person put together.
	Of    []Source `json:"of,omitempty"`
	Files []string `json:"files,omitempty"`
}

// Part was split off by a person.
type Part struct {
	Name  string   `json:"name,omitempty"`
	Files []string `json:"files"`
}

// Source is a collection that went into another one.
type Source struct {
	Collection string `json:"collection"`
	Seen       string `json:"seen"`
}

// Book holds all decisions, apart from everything that was found.
type Book struct {
	Schema    string     `json:"schema"`
	Note      string     `json:"note"`
	Decisions []Decision `json:"decisions"`
}

// Item is a collection as a person left it.
type Item struct {
	*Collection
	State    State
	Reviewed bool
	Prefer   string
	Edited   bool
	Into     string // the collection that a person put it into
	Removed  int
}

// Stale is a decision that does not count any more.
type Stale struct {
	Collection string `json:"collection"`
	State      State  `json:"state,omitempty"`
	Name       string `json:"name,omitempty"`
	Why        string `json:"why"`
}

// View joins a report with decisions.
type View struct {
	Report *Report
	Items  []*Item
	Stale  []Stale
	files  map[string]*File
	copies map[string][]string // by content
	byID   map[string]*Collection
	seen   map[string]string
	gone   map[string]string
}

// Look applies decisions. Gone holds files that changed since the report, with
// the reason; every decision about them is stale.
func Look(r *Report, b *Book, gone map[string]string) *View {
	v := &View{Report: r, files: make(map[string]*File, len(r.Files)), copies: map[string][]string{}, byID: map[string]*Collection{}, seen: map[string]string{}, gone: gone}
	for i := range r.Files {
		f := &r.Files[i]
		v.files[f.ID] = f
		v.copies[f.SHA256] = append(v.copies[f.SHA256], f.ID)
	}
	for _, x := range r.Collections {
		v.byID[x.ID] = x
	}
	by := map[string]*Decision{}
	into := map[string]string{}
	var made []*Item
	for i := range b.Decisions {
		d := &b.Decisions[i]
		why := v.stale(d)
		if why == "" {
			by[d.Collection] = d
		} else {
			v.Stale = append(v.Stale, Stale{d.Collection, d.State, d.Name, why})
		}
		if why != "" || d.Kind != Manual {
			continue
		}
		x := &Collection{ID: d.Collection, Kind: Manual, Name: d.Name, NameWhy: "chosen by a person", Strength: relate.Proven}
		for _, s := range d.Of {
			o := v.byID[s.Collection]
			x.Evidence = append(x.Evidence, "all of "+s.Collection)
			into[s.Collection] = d.Collection
			if strength(o.Strength) < strength(x.Strength) {
				x.Strength = o.Strength
			}
		}
		for _, id := range d.Files {
			x.Members = append(x.Members, Member{File: id, Copies: len(v.copies[v.files[id].SHA256]) - 1})
		}
		if x.Name == "" {
			x.Name, x.Neutral, x.NameWhy = x.ID, true, "nobody chose a name"
		}
		made = append(made, v.edit(x, d)...)
	}
	v.Items = made
	for _, x := range r.Collections {
		items := v.edit(x, by[x.ID])
		for _, i := range items {
			i.Into = into[x.ID]
		}
		v.Items = append(v.Items, items...)
	}
	return v
}

// edit applies one decision to one collection, whose report stays unchanged.
func (v *View) edit(x *Collection, d *Decision) []*Item {
	if d == nil {
		return []*Item{{Collection: x}}
	}
	out := map[string]bool{}
	for _, id := range d.Removed {
		out[id] = true
	}
	for _, p := range d.Parts {
		for _, id := range p.Files {
			out[id] = true
		}
	}
	keep := func(y *Collection, in func(string) bool) *Item {
		c := *y
		c.Members, c.Files = nil, 0
		for _, m := range y.Members {
			if in(m.File) {
				c.Members = append(c.Members, m)
				c.Files += 1 + m.Copies
			}
		}
		if len(c.Members) > 0 && !slices.ContainsFunc(c.Members, func(m Member) bool { return m.File == c.Look }) {
			c.Look = c.Members[0].File
		}
		return &Item{Collection: &c, State: d.State, Reviewed: d.Reviewed}
	}
	name := func(i *Item, n string) {
		if n != "" {
			i.Name, i.Neutral, i.NameWhy = n, false, "chosen by a person"
		}
	}
	main := keep(x, func(id string) bool { return !out[id] })
	name(main, d.Name)
	main.Prefer, main.Removed = d.Prefer, len(d.Removed)
	main.Edited = d.Name != "" || len(out) > 0 || d.Prefer != ""
	items := []*Item{main}
	for n, p := range d.Parts {
		in := map[string]bool{}
		for _, id := range p.Files {
			in[id] = true
		}
		i := keep(x, func(id string) bool { return in[id] })
		i.ID = x.ID + "/" + strconv.Itoa(n+1)
		i.Name, i.Neutral, i.NameWhy, i.Edited = i.ID, true, "split off by a person, without a name", true
		name(i, p.Name)
		items = append(items, i)
	}
	return items
}

func (v *View) stale(d *Decision) string {
	if d.Kind == Manual {
		if slices.ContainsFunc(d.Files, func(id string) bool { return v.files[id] == nil || v.gone[id] != "" }) {
			return "some of its files changed or are gone"
		}
		for _, s := range d.Of {
			if x := v.byID[s.Collection]; x == nil || v.Seen(x) != s.Seen {
				return s.Collection + ", which it was made from, changed"
			}
		}
		return ""
	}
	x := v.byID[d.Collection]
	switch {
	case x == nil:
		return "this collection is not found any more"
	case v.Seen(x) != d.Seen:
		return "its files or the relations between them changed"
	}
	for _, m := range x.Members {
		if v.gone[m.File] != "" || m.Copies > 0 && slices.ContainsFunc(v.copies[v.files[m.File].SHA256], func(id string) bool { return v.gone[id] != "" }) {
			return "some of its files changed or are gone"
		}
	}
	return ""
}

// Seen identifies what a person sees of a collection: every file by path and
// content, how it belongs and how surely, and what speaks against it.
func (v *View) Seen(x *Collection) string {
	if have := v.seen[x.ID]; have != "" {
		return have
	}
	h := sha256.New()
	fmt.Fprintln(h, x.Kind, x.Strength, x.Order, x.Conflicts)
	var lines []string
	for _, m := range x.Members {
		lines = append(lines, fmt.Sprintln(m.File, m.How, m.Strength, m.Against, m.States, m.Undecided))
		if m.Copies > 0 {
			for _, id := range v.copies[v.files[m.File].SHA256] {
				lines = append(lines, id)
			}
		}
	}
	slices.Sort(lines)
	for _, l := range lines {
		_, _ = io.WriteString(h, l+"\n")
	}
	sum := hex.EncodeToString(h.Sum(nil)[:16])
	v.seen[x.ID] = sum
	return sum
}

// File returns a file of the report, or nil.
func (v *View) File(id string) *File { return v.files[id] }

// Copies lists all files with the content of one, itself included.
func (v *View) Copies(id string) []string { return v.copies[v.files[id].SHA256] }

// Find accepts an id or an unambiguous beginning of one.
func (v *View) Find(id string) (*Item, error) {
	var found []*Item
	for _, i := range v.Items {
		if i.ID == id {
			return i, nil
		}
		if id != "" && strings.HasPrefix(i.ID, id) {
			found = append(found, i)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, fmt.Errorf("there is no collection %q", id)
	}
	return nil, fmt.Errorf("%q is the beginning of %d collections", id, len(found))
}

// Unassigned lists files without a collection that a person did not reject.
func (v *View) Unassigned() (out []*File) {
	in := map[string]bool{}
	for _, i := range v.Items {
		if i.State == Rejected {
			continue
		}
		for _, m := range i.Members {
			in[v.files[m.File].SHA256] = true
		}
	}
	for i := range v.Report.Files {
		if f := &v.Report.Files[i]; !in[f.SHA256] {
			out = append(out, f)
		}
	}
	return out
}

// ---- changing the book

// Edit changes the decision about one collection. A stale one is dropped first,
// because it was about other files. Dropped tells so.
func (v *View) Edit(b *Book, id, at string, change func(x *Item, d *Decision) error) (dropped bool, err error) {
	item, err := v.Find(id)
	if err != nil {
		return false, err
	}
	base, _, isPart := strings.Cut(item.ID, "/")
	if isPart {
		return false, fmt.Errorf("%s was split off; decide about %s, or reset it first", item.ID, base)
	}
	n := slices.IndexFunc(b.Decisions, func(d Decision) bool { return d.Collection == item.ID })
	d := Decision{Collection: item.ID, Kind: item.Kind}
	if n >= 0 {
		if v.stale(&b.Decisions[n]) == "" {
			d = b.Decisions[n]
			d.Removed, d.Parts = slices.Clone(d.Removed), slices.Clone(d.Parts)
		} else {
			dropped = true
		}
	}
	if item.Kind != Manual {
		d.Seen = v.Seen(v.byID[item.ID])
	}
	if err := change(item, &d); err != nil {
		return false, err
	}
	d.At = at
	if n >= 0 {
		b.Decisions[n] = d
	} else {
		b.Decisions = append(b.Decisions, d)
	}
	return dropped, nil
}

// Reset forgets the decision about a collection, also about one that is not
// found any more.
func (b *Book) Reset(id string) bool {
	n := len(b.Decisions)
	b.Decisions = slices.DeleteFunc(b.Decisions, func(d Decision) bool { return d.Collection == id })
	return len(b.Decisions) < n
}

// Decide sets the state. Accepting and rejecting count as a review.
func Decide(s State) func(*Item, *Decision) error {
	return func(_ *Item, d *Decision) error {
		d.State, d.Reviewed = s, s != Undecided
		return nil
	}
}

// Rename sets a name that is safe as a folder.
func Rename(name string) func(*Item, *Decision) error {
	return func(_ *Item, d *Decision) error {
		if err := checkFolder(name); err != nil {
			return err
		}
		d.Name = name
		return nil
	}
}

// Prefer sets the file to open first. It does not say that others can go.
func Prefer(file string) func(*Item, *Decision) error {
	return func(x *Item, d *Decision) error {
		if err := inside(x, []string{file}); err != nil {
			return err
		}
		d.Prefer = file
		return nil
	}
}

func inside(x *Item, files []string) error {
	seen := map[string]bool{}
	for _, m := range x.Members {
		seen[m.File] = true
	}
	for _, id := range files {
		if !seen[id] {
			return fmt.Errorf("the file %s is not a member of %s", id, x.ID)
		}
	}
	return nil
}

// Remove takes members out, and Split moves them into a collection of their own.
func Remove(files []string) func(*Item, *Decision) error {
	return func(x *Item, d *Decision) error {
		if err := without(x, d, files); err != nil {
			return err
		}
		d.Removed = append(d.Removed, files...)
		return nil
	}
}

func Split(files []string, name string) func(*Item, *Decision) error {
	return func(x *Item, d *Decision) error {
		if err := without(x, d, files); err != nil {
			return err
		}
		if name != "" {
			if err := checkFolder(name); err != nil {
				return err
			}
		}
		d.Parts = append(d.Parts, Part{Name: name, Files: files})
		return nil
	}
}

func without(x *Item, d *Decision, files []string) error {
	if len(files) == 0 {
		return errors.New("no member was named")
	}
	if err := inside(x, files); err != nil {
		return err
	}
	if len(files) >= len(x.Members) {
		return errors.New("nothing would be left; reject the collection instead")
	}
	if slices.Contains(files, d.Prefer) {
		d.Prefer = ""
	}
	return nil
}

// Merge makes a collection of others, as they are after a person's edits. Only
// a person can do that: no relation of different kinds ever does.
func (v *View) Merge(b *Book, ids []string, name, at string) (string, error) {
	if name != "" {
		if err := checkFolder(name); err != nil {
			return "", err
		}
	}
	d := Decision{Kind: Manual, State: Accepted, Reviewed: true, Name: name, At: at}
	have := map[string]bool{}
	for _, id := range ids {
		x, err := v.Find(id)
		switch {
		case err != nil:
			return "", err
		case x.Kind == Manual || strings.Contains(x.ID, "/"):
			return "", fmt.Errorf("%s was made by a person already; combine the original collections", x.ID)
		case x.State == Rejected || x.Into != "":
			return "", fmt.Errorf("%s was rejected, or is part of another one", x.ID)
		case slices.ContainsFunc(d.Of, func(s Source) bool { return s.Collection == x.ID }):
			return "", fmt.Errorf("%s was named twice", x.ID)
		}
		d.Of = append(d.Of, Source{x.ID, v.Seen(v.byID[x.ID])})
		for _, m := range x.Members {
			// Copies are members of their own in a collection of equal files.
			first := v.Copies(m.File)[0]
			if !have[first] {
				have[first] = true
				d.Files = append(d.Files, first)
			}
		}
	}
	if len(d.Of) < 2 {
		return "", errors.New("two collections are needed")
	}
	all := make([]string, len(d.Of))
	for i, s := range d.Of {
		all[i] = s.Collection
	}
	slices.Sort(all)
	d.Collection = identify(Manual, strings.Join(all, " "))
	b.Reset(d.Collection)
	b.Decisions = append(b.Decisions, d)
	return d.Collection, nil
}

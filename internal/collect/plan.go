package collect

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// PlanSchema changes when a field changes its meaning.
const PlanSchema = "organization-1"

const (
	pathBytes = 200 // of folder and name, which leaves room for where they go
	fileBytes = 120
	partBytes = 80
	extBytes  = 16
	mostDeep  = 4

	folderCopies  = "review/duplicates"
	folderDamaged = "review/possible-damaged-copies"
	folderOpen    = "review/undecided"
)

// Action is what a plan proposes for a file. Nothing here carries it out.
type Action string

const (
	Place  Action = "place"  // into the folder, under the filename
	Choose Action = "choose" // several folders fit; a person has to decide
	Keep   Action = "keep"   // leave the file where it is
)

// Plan proposes a new order. It does not claim to restore the old one.
type Plan struct {
	Schema      string        `json:"schema"`
	Note        string        `json:"note"`
	Collections []PlannedSet  `json:"collections"`
	Items       []PlannedFile `json:"items"`
	// Left are files that changed, are gone, or could not be read. They stay
	// where they are.
	Left []Problem `json:"left,omitempty"`
}

// PlannedSet is what an item refers to by id.
type PlannedSet struct {
	ID        string   `json:"id"`
	Kind      Kind     `json:"kind"`
	Name      string   `json:"name"`
	Strength  string   `json:"strength"`
	Decision  State    `json:"decision,omitempty"`
	Because   string   `json:"because"`
	Evidence  []string `json:"evidence,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
}

// PlannedFile is one source file. A person may change Action, Folder and
// Filename. Everything else identifies the source or explains the proposal.
type PlannedFile struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`

	Action   Action `json:"action"`
	Folder   string `json:"folder"`
	Filename string `json:"filename"`

	Reviewed   bool     `json:"reviewed"` // a person accepted the collection behind the folder
	Collection string   `json:"collection,omitempty"`
	AlsoIn     []string `json:"alsoIn,omitempty"`
	Choices    []string `json:"choices,omitempty"`
	Ambiguous  bool     `json:"ambiguous,omitempty"`
	Why        string   `json:"why"`
	NameFrom   string   `json:"nameFrom"`           // analysis, related file, or the present name
	Collided   string   `json:"collided,omitempty"` // the filename that was taken already
}

const mostAlso = 10

func checkPart(s string) error {
	switch {
	case !utils.ValidName(s) || strings.HasPrefix(s, ".") || strings.TrimSpace(s) != s:
		return fmt.Errorf("%q cannot be used as a name on every system", s)
	case strings.ContainsFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Cf, r) || unicode.IsControl(r) || r == unicode.ReplacementChar
	}):
		return fmt.Errorf("%q holds invisible characters", s)
	case !norm.NFC.IsNormalString(s):
		return fmt.Errorf("%q is written in a way that some systems change", s)
	}
	return nil
}

func checkFolder(s string) error {
	if len(s) > partBytes {
		return fmt.Errorf("a name must have at most %d bytes", partBytes)
	}
	return checkPart(s)
}

// keyOf compares paths as the strictest file system does.
func keyOf(p string) string { return strings.ToLower(norm.NFC.String(p)) }

type claim struct {
	folder string
	item   *Item
	member *Member
	rank   int
}

// Organize proposes a folder and a name for every file of the report. With
// acceptedOnly, collections that nobody accepted suggest no folder.
func Organize(v *View, acceptedOnly bool) Plan {
	p := Plan{Schema: PlanSchema, Collections: []PlannedSet{}, Items: make([]PlannedFile, 0, len(v.Report.Files))}
	claims := map[string][]claim{} // by content
	also := map[string][]string{}
	extra := map[string]string{} // copies, with the one that gets the place
	taken := map[string]string{} // folders of collections, by key
	folders := map[*Item]string{}
	damaged := map[string]*Item{}
	for _, i := range v.Items {
		if i.State == Rejected || i.Into != "" {
			continue
		}
		p.Collections = append(p.Collections, PlannedSet{ID: i.ID, Kind: i.Kind, Name: i.Name, Strength: string(i.Strength), Decision: i.State, Because: rules[i.Kind].why, Evidence: i.Evidence, Conflicts: i.Conflicts})
		if i.Kind == Files {
			sum := v.files[i.Members[0].File].SHA256
			also[sum] = append(also[sum], i.ID)
			best := cmp.Or(i.Prefer, i.Look)
			for _, m := range i.Members {
				if m.File != best {
					extra[m.File] = best
				}
			}
			continue
		}
		r := rules[i.Kind]
		usable := i.State != Left && (i.State == Accepted || !acceptedOnly)
		if r.rank > 0 && usable && len(i.Members) > 1 {
			folders[i] = folderOf(v, i, taken)
		}
		for n := range i.Members {
			m := &i.Members[n]
			sum := v.files[m.File].SHA256
			also[sum] = append(also[sum], i.ID)
			switch {
			case usable && (i.Kind == Damaged && m.How != "center" || i.Kind == Siblings):
				if damaged[sum] == nil {
					damaged[sum] = i
				}
			case folders[i] != "":
				claims[sum] = append(claims[sum], claim{folders[i], i, m, r.rank})
			}
		}
	}
	open := map[string]string{}
	for _, o := range v.Report.Open {
		open[v.files[o.File].SHA256] = o.Why
	}
	for k := range v.Report.Files {
		f := &v.Report.Files[k]
		x := PlannedFile{ID: f.ID, Source: f.Path, SHA256: f.SHA256, Bytes: f.Bytes, Action: Place}
		x.Filename, x.NameFrom = filename(f)
		x.AlsoIn = also[f.SHA256]
		x.settle(claims[f.SHA256], damaged[f.SHA256], open[f.SHA256], f)
		if why := v.gone[f.ID]; why != "" {
			x.Action, x.Folder, x.Reviewed, x.Why = Keep, "", false, why
		} else if best := extra[f.ID]; best != "" {
			x.Action, x.Folder, x.Choices, x.Ambiguous, x.Reviewed = Place, folderCopies, nil, false, false
			x.Why = "has the same bytes as " + strconv.Quote(v.files[best].Path) + "; it is kept, and nothing says that it can go"
		}
		x.AlsoIn = slices.DeleteFunc(slices.Clone(x.AlsoIn), func(id string) bool { return id == x.Collection })
		x.AlsoIn = x.AlsoIn[:min(len(x.AlsoIn), mostAlso)]
		p.Items = append(p.Items, x)
	}
	// A folder for one file helps nobody, unless a person asked for it.
	alone := map[string]int{}
	for _, x := range p.Items {
		if x.Action == Place {
			alone[x.Folder]++
		}
	}
	names := newNames()
	for k := range p.Items {
		x := &p.Items[k]
		if x.Action != Place {
			continue
		}
		if x.Collection != "" && !x.Reviewed && alone[x.Folder] == 1 && !strings.HasPrefix(x.Folder, "review/") {
			x.Folder = "unsorted/" + v.Report.Files[k].Area
			x.Why += "; the other members have their place elsewhere"
		}
		names.reserve(x)
	}
	for _, g := range v.Report.Left {
		p.Left = append(p.Left, Problem{g.File, g.Why})
	}
	return p
}

// settle chooses among the folders that collections suggest. A person's
// decision comes first, then the kind in a fixed order. Two folders of equal
// standing are never decided here.
func (x *PlannedFile) settle(cs []claim, damaged *Item, open string, f *File) {
	accepted := slices.DeleteFunc(slices.Clone(cs), func(c claim) bool { return c.item.State != Accepted })
	switch {
	case len(accepted) > 0:
		if made := slices.DeleteFunc(slices.Clone(accepted), func(c claim) bool { return c.item.Kind != Manual }); len(made) > 0 {
			accepted = made
		}
		cs = accepted
	case damaged != nil:
		x.Folder, x.Collection, x.Reviewed = folderDamaged, damaged.ID, damaged.State == Accepted
		x.Why = damaged.Kind.Why() + "; " + damaged.Kind.Limit()
		return
	case open != "":
		x.Folder, x.Why, x.Ambiguous = folderOpen, open, true
		return
	default:
		least := 0
		for _, c := range cs {
			if least == 0 || c.rank < least {
				least = c.rank
			}
		}
		cs = slices.DeleteFunc(slices.Clone(cs), func(c claim) bool { return c.rank != least })
	}
	for _, c := range cs {
		if !slices.Contains(x.Choices, c.folder) {
			x.Choices = append(x.Choices, c.folder)
		}
	}
	switch len(x.Choices) {
	case 0:
		x.Folder, x.Why = "unsorted/"+f.Area, "in no collection that suggests a folder"
	case 1:
		c := cs[0]
		x.Folder, x.Choices, x.Collection, x.Reviewed = c.folder, nil, c.item.ID, c.item.State == Accepted
		x.Ambiguous = c.member.Undecided
		x.Why = c.item.Kind.Why()
		if c.member.How != "" && c.member.How != "center" {
			x.Why = string(c.item.Kind) + ", as " + c.member.How + ", " + string(cmp.Or(c.member.Strength, c.item.Strength))
		}
	default:
		x.Action, x.Ambiguous = Choose, true
		x.Why = fmt.Sprintf("%d collections of equal standing suggest different folders", len(x.Choices))
		x.Choices = x.Choices[:min(len(x.Choices), mostAlso)]
	}
}

// folderOf makes a folder with two levels. Two collections with one title get
// different folders, because nothing says that they belong together.
func folderOf(v *View, i *Item, taken map[string]string) string {
	top := v.files[i.Members[0].File].Area
	switch i.Kind {
	case Manual, Project:
		top = "projects"
	case Transaction:
		top = "transactions"
	}
	name := strings.ReplaceAll(i.Name, "/", "-") // of a part without a name
	if checkFolder(name) != nil {
		name = i.Kind.plain()
	}
	folder := top + "/" + name
	for n := 2; taken[keyOf(folder)] != ""; n++ {
		folder = top + "/" + name + "-" + strconv.Itoa(n)
	}
	taken[keyOf(folder)] = i.ID
	return folder
}

func (k Kind) plain() string { return string(k) + "-collection" }

// filename takes the proposal of the analysis, or keeps the present name as far
// as every system allows it.
func filename(f *File) (name, from string) {
	if f.Filename != "" && checkPart(f.Filename) == nil && len(f.Filename) <= fileBytes {
		if f.Borrowed {
			return f.Filename, "related file"
		}
		return f.Filename, "analysis"
	}
	name = f.Path[strings.LastIndexAny(f.Path, `/\`)+1:]
	if checkPart(name) == nil && len(name) <= fileBytes {
		return name, "present name"
	}
	ext := path.Ext(name)
	if e := naming.Base(strings.TrimPrefix(ext, "."), 10, true); ext != "" && e != "" {
		ext = "." + e
	} else {
		ext = ""
	}
	base := naming.Base(strings.TrimSuffix(name, path.Ext(name)), 80, false)
	if base == "" || checkPart(base+ext) != nil {
		return "file-" + f.ID, "present name, which cannot be used"
	}
	return base + ext, "present name, made safe"
}

// names hands out filenames. A counter for each name keeps 100,000 files with
// one name from being tried one by one.
type names struct {
	used map[string]bool
	next map[string]int
}

func newNames() *names { return &names{map[string]bool{}, map[string]int{}} }

func (n *names) reserve(x *PlannedFile) {
	ext := path.Ext(x.Filename)
	if len(ext) > extBytes {
		ext = "" // a dot in a sentence
	}
	base := strings.TrimSuffix(x.Filename, ext)
	if room := pathBytes - len(x.Folder) - 1 - len(ext) - 8; len(base) > room {
		base = strings.TrimRight(strings.ToValidUTF8(base[:room], ""), " .-_")
	}
	if base == "" {
		base = "file"
	}
	name := base + ext
	key := keyOf(x.Folder + "/" + name)
	if n.used[key] {
		x.Collided = name
		for k := max(2, n.next[key]); ; k++ {
			name = base + "-" + strconv.Itoa(k) + ext
			if !n.used[keyOf(x.Folder+"/"+name)] {
				n.next[key] = k + 1
				break
			}
		}
	}
	n.used[keyOf(x.Folder+"/"+name)] = true
	x.Filename = name
}

// Problem is something in a plan that has to be put right.
type Problem struct {
	Source string `json:"source"`
	Why    string `json:"why"`
}

// Check tests a plan that a person may have edited against the report. Open
// lists files that still need a choice. The caller checks the files themselves.
func Check(p *Plan, r *Report) (wrong, open []Problem) {
	bad := func(source, why string, a ...any) {
		wrong = append(wrong, Problem{source, fmt.Sprintf(why, a...)})
	}
	if p.Schema != PlanSchema {
		bad("", "this is not a plan in the form %s", PlanSchema)
		return
	}
	known := make(map[string]*File, len(r.Files))
	for i := range r.Files {
		known[r.Files[i].ID] = &r.Files[i]
	}
	seen := map[string]bool{}
	used := map[string]string{}  // files
	dirs := map[string]string{}  // folders with all that they are in
	names := map[string]string{} // one spelling of every folder
	for _, x := range p.Items {
		f := known[x.ID]
		switch {
		case f == nil || f.Path != x.Source:
			bad(x.Source, "this file was not part of the analysis")
			continue
		case seen[x.ID]:
			bad(x.Source, "the file is listed twice")
			continue
		case f.SHA256 != x.SHA256 || f.Bytes != x.Bytes:
			bad(x.Source, "the plan states another content than the analysis")
		}
		seen[x.ID] = true
		switch x.Action {
		case Keep:
			continue
		case Choose:
			open = append(open, Problem{x.Source, "choose a folder and set the action to place, or to keep: " + strings.Join(x.Choices, ", ")})
			continue
		case Place:
		default:
			bad(x.Source, "%q is no action; use place, choose or keep", x.Action)
			continue
		}
		if err := checkPath(x.Folder, x.Filename); err != nil {
			bad(x.Source, "%s", err)
			continue
		}
		full := x.Folder + "/" + x.Filename
		if o, again := used[keyOf(full)]; again {
			bad(x.Source, "goes to the same place as %q: %s", o, full)
			continue
		}
		used[keyOf(full)] = x.Source
		for d := x.Folder; d != "."; d = path.Dir(d) {
			dirs[keyOf(d)] = x.Source
			if other := names[keyOf(d)]; other != "" && other != d {
				bad(x.Source, "the folders %q and %q are one folder on some systems", other, d)
			}
			names[keyOf(d)] = d
		}
	}
	for _, x := range p.Items {
		if o := dirs[keyOf(x.Folder+"/"+x.Filename)]; x.Action == Place && o != "" {
			bad(x.Source, "its place is a folder for %q", o)
		}
	}
	for i := range r.Files {
		if f := &r.Files[i]; !seen[f.ID] {
			bad(f.Path, "the file is missing from the plan; use the action keep to leave it where it is")
		}
	}
	return wrong, open
}

func checkPath(folder, name string) error {
	if folder == "" {
		return errors.New("the folder is missing")
	}
	if strings.HasPrefix(folder, "/") || strings.ContainsAny(folder, `\:`) {
		return fmt.Errorf("the folder %q is not a relative path with /", folder)
	}
	parts := strings.Split(folder, "/")
	if len(parts) > mostDeep {
		return fmt.Errorf("the folder has more than %d levels", mostDeep)
	}
	for _, s := range append(parts, name) {
		if s == "." || s == ".." {
			return errors.New("the path leads out of the output folder")
		}
		if err := checkPart(s); err != nil {
			return err
		}
	}
	if n := len(folder) + 1 + len(name); n > pathBytes {
		return fmt.Errorf("the path has %d bytes, more than %d", n, pathBytes)
	}
	return nil
}

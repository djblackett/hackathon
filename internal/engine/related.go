package engine

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Kin groups relations the way a person asks about them. It only sorts what
// relate found. Type, strength and reading stay beside it and say how much it
// means.
type Kin string

const (
	KinEqual   Kin = "equal"   // the same bytes
	KinCopy    Kin = "copy"    // one is probably a copy of the other, whole or not, or both show one thing
	KinSimilar Kin = "similar" // much in common, and nothing that says why
	KinPart    Kin = "part"    // one is in the other
	KinRelated Kin = "related" // versions, references and statements about another file
)

// Kins lists all of them, the closest first.
var Kins = []Kin{KinEqual, KinCopy, KinPart, KinSimilar, KinRelated}

var kinOfReading = map[string]Kin{
	"cut-off": KinCopy, "damaged-copy": KinCopy, "converted": KinCopy, "saved-again": KinCopy, "same-page": KinCopy, "damaged-picture": KinCopy,
	"fragment": KinPart, "part-of": KinPart, "extracted": KinPart, "picture-of": KinPart, "cropped": KinPart,
	"revised": KinRelated, "versions": KinRelated, "same-transaction": KinRelated,
}

var kinOfType = map[string]Kin{
	string(relate.SameContent): KinEqual,
	string(relate.SamePixels):  KinCopy, string(relate.SameText): KinCopy,
	string(relate.Holds): KinPart, string(relate.PrefixOf): KinPart, string(relate.PaddedOf): KinPart, string(relate.TextWithin): KinPart, string(relate.PagesOf): KinPart, string(relate.ShowsPart): KinPart,
	string(relate.LooksLike): KinSimilar, string(relate.OverlapsText): KinSimilar, string(relate.SharesPassage): KinSimilar, string(relate.SharesSegments): KinSimilar, typeTemplate: KinSimilar,
}

// Types of groups that relate has no Type for.
const (
	typeTemplate = "same-template"
	typeVersions = "versions"
	typeSharedID = "shares-id"
)

// kinOf never makes a relation closer than it is: one that settles nothing is
// not called a copy or a part.
func kinOf(kind string, s relate.Strength, r *relate.Reading) Kin {
	k := cmp.Or(kinOfType[kind], KinRelated)
	if r != nil && r.Strength != relate.Insufficient {
		k = cmp.Or(kinOfReading[r.What], k)
	}
	if (k == KinCopy || k == KinPart) && (s == relate.Insufficient || r != nil && r.Strength == relate.Insufficient) {
		return KinSimilar
	}
	return k
}

// link is a relation or a group of the report, seen from one content. N is its
// place in the list that In names.
type link struct {
	in byte
	n  int32
}

const (
	inRelations byte = iota
	inTexts
	inTemplates
	inPassages
	inFamilies
	inIDs
	inPictures
)

// found is what all lists of the report have in common.
type found struct {
	id, kind  string
	strength  relate.Strength
	reading   *relate.Reading
	evidence  []relate.Evidence
	conflicts []string
	files     []string // of a group
	relation  *relate.Relation
	family    *relate.Family
}

func (c *Catalog) found(l link) found {
	r := &c.rel.Result
	switch l.in {
	case inTexts:
		g := &r.Texts[l.n]
		return found{id: g.ID, kind: string(relate.SameText), strength: g.Strength, reading: g.Reading, evidence: []relate.Evidence{g.Evidence}, conflicts: g.Conflicts, files: g.Files}
	case inTemplates:
		g := &r.Templates[l.n]
		return found{id: g.ID, kind: typeTemplate, strength: g.Reading.Strength, reading: &g.Reading, files: g.Files}
	case inPassages:
		g := &r.Passages[l.n]
		return found{id: g.ID, kind: string(relate.SharesPassage), strength: g.Strength, reading: &g.Reading, evidence: []relate.Evidence{g.Evidence}, files: g.Files}
	case inFamilies:
		g := &r.Families[l.n]
		return found{id: g.ID, kind: typeVersions, strength: g.Reading.Strength, reading: &g.Reading, conflicts: g.Conflicts, files: g.Files, family: g}
	case inIDs:
		g := &r.SharedIDs[l.n]
		return found{id: g.ID, kind: typeSharedID, strength: g.Strength, reading: g.Reading, evidence: []relate.Evidence{g.Evidence}, files: g.Files}
	case inPictures:
		g := &r.Pictures[l.n]
		kind := string(relate.LooksLike)
		if g.Same == "pixels" {
			kind = string(relate.SamePixels)
		}
		return found{id: g.ID, kind: kind, strength: g.Strength, reading: g.Reading, evidence: []relate.Evidence{g.Evidence}, files: g.Files}
	}
	x := &r.Relations[l.n]
	// Offers of combine name a relation by its place, see borrow.
	return found{id: "relation-" + strconv.Itoa(int(l.n)+1), kind: string(x.Type), strength: x.Strength, reading: x.Reading, evidence: x.Evidence, conflicts: x.Conflicts, relation: x}
}

// same identifies the content of a file, so that copies share their links.
func (c *Catalog) same(i int) string { return cmp.Or(c.rows[i].content, "file "+c.rows[i].ID) }

// index notes for each content where the report speaks of it.
func (c *Catalog) index() {
	add := func(l link, files ...string) {
		for _, id := range files {
			i, ok := c.at[id]
			if !ok {
				continue
			}
			k := c.same(i)
			if have := c.links[k]; len(have) == 0 || have[len(have)-1] != l { // both sides can be one content
				c.links[k] = append(have, l)
			}
		}
	}
	for n := range c.rel.Relations {
		x := &c.rel.Relations[n]
		add(link{inRelations, int32(n)}, x.From)
		add(link{inRelations, int32(n)}, x.To)
		add(link{inRelations, int32(n)}, x.Candidates...)
	}
	for in, groups := range map[byte]int{inTexts: len(c.rel.Texts), inTemplates: len(c.rel.Templates), inPassages: len(c.rel.Passages), inFamilies: len(c.rel.Families), inIDs: len(c.rel.SharedIDs), inPictures: len(c.rel.Pictures)} {
		for n := range groups {
			l := link{in, int32(n)}
			f := c.found(l)
			add(l, f.files...)
			c.named[f.id] = l
		}
	}
	for i := range c.rel.Copies {
		if g := &c.rel.Copies[i]; len(g.Files) > 0 {
			if n, ok := c.at[g.Files[0]]; ok && c.rows[n].content != "" {
				c.equal[c.rows[n].content] = g
			}
		}
	}
}

// ---- links of one file

// Roles of a file in a relation.
const (
	RoleFrom      = "from"
	RoleTo        = "to"
	RoleEither    = "either"    // the relation says the same of both
	RoleCandidate = "candidate" // one of several that fit, and none was chosen
	RoleMember    = "member"
)

// LinkRow is one relation or group, seen from one file.
type LinkRow struct {
	ID  string `json:"id"` // the same as in evidence.Borrowed.Link
	Kin Kin    `json:"kin"`
	// Type and Reading are the words of relate. Strength is that of what was
	// compared or stated, and ReadingStrength that of the reading.
	Type            string          `json:"type"`
	Strength        relate.Strength `json:"strength"`
	Reading         string          `json:"reading,omitempty"`
	ReadingStrength relate.Strength `json:"readingStrength,omitempty"`
	Role            string          `json:"role"`
	// Other is the other file, where there is exactly one. Files counts others,
	// and Missing those that the analysis doesn't list.
	Other     *FileRow `json:"other,omitempty"`
	Files     int      `json:"files"`
	Missing   int      `json:"missing,omitempty"`
	Conflicts int      `json:"conflicts,omitempty"`
	// Through is the copy of this file that was compared.
	Through string `json:"through,omitempty"`
}

func (c *Catalog) is(id, content string) bool {
	i, ok := c.at[id]
	return ok && c.same(i) == content
}

func (c *Catalog) linkRow(l link, file string) LinkRow {
	f := c.found(l)
	x := LinkRow{ID: f.id, Kin: kinOf(f.kind, f.strength, f.reading), Type: f.kind, Strength: f.strength, Role: RoleMember, Conflicts: len(f.conflicts)}
	if f.reading != nil {
		x.Reading, x.ReadingStrength = f.reading.What, f.reading.Strength
	}
	content := c.same(c.at[file])
	compared := ""
	note := func(id string) {
		if compared == "" || id == file {
			compared = id
		}
	}
	var others []string
	if r := f.relation; r != nil {
		switch {
		case c.is(r.From, content):
			x.Role = RoleFrom
			note(r.From)
			if others = r.Candidates; r.To != "" {
				others = []string{r.To}
			}
		case c.is(r.To, content):
			x.Role, others = RoleTo, []string{r.From}
			note(r.To)
		default:
			x.Role, others = RoleCandidate, []string{r.From}
			for _, id := range r.Candidates {
				if c.is(id, content) {
					note(id)
				}
			}
		}
		if r.Undirected {
			x.Role = RoleEither
		}
		if x.Files = len(others); x.Role == RoleFrom {
			x.Files = max(x.Files, r.Fits) // the report names only some of many
		}
	} else {
		for _, id := range f.files {
			if c.is(id, content) {
				note(id)
			} else {
				others = append(others, id)
			}
		}
		x.Files = len(others)
	}
	if compared != file {
		x.Through = compared
	}
	for _, id := range others {
		i, ok := c.at[id]
		if !ok {
			x.Missing++
		} else if x.Files == 1 {
			row := c.rows[i]
			x.Other = &row
		}
	}
	return x
}

// Kins counts the links of a file by kind. Equal files are counted, and not
// their group.
func (c *Catalog) Kins(id string) (map[Kin]int, error) {
	i, ok := c.at[id]
	if !ok {
		return nil, ErrNotFound
	}
	out := map[Kin]int{KinEqual: c.rows[i].Copies}
	for _, l := range c.links[c.same(i)] {
		f := c.found(l)
		out[kinOf(f.kind, f.strength, f.reading)]++
	}
	return out, nil
}

var firmness = []relate.Strength{relate.Proven, relate.Likely, relate.Possible, relate.Insufficient}

// Related lists the links of one file of one kind, the firmest first. Equal
// files come from CopyGroup.
func (c *Catalog) Related(id string, kin Kin, w Window) (Page[LinkRow], error) {
	i, ok := c.at[id]
	if !ok {
		return Page[LinkRow]{}, ErrNotFound
	}
	if kin == KinEqual || !slices.Contains(Kins, kin) {
		return Page[LinkRow]{}, SettingError{"kin", fmt.Sprintf("knows no links of the kind %q", kin)}
	}
	type ranked struct {
		link
		rank int
	}
	var all []ranked
	for _, l := range c.links[c.same(i)] {
		if f := c.found(l); kinOf(f.kind, f.strength, f.reading) == kin {
			s := f.strength
			if f.reading != nil {
				s = f.reading.Strength
			}
			all = append(all, ranked{l, slices.Index(firmness, f.strength)*len(firmness) + slices.Index(firmness, s)})
		}
	}
	slices.SortStableFunc(all, func(a, b ranked) int { return a.rank - b.rank })
	return cutTo(all, w, func(r ranked) LinkRow { return c.linkRow(r.link, id) })
}

// ---- one link

// contentLink begins the id of a group of equal files, followed by one of them.
const contentLink = "content-"

// LinkMember is a file of a relation or group.
type LinkMember struct {
	File FileRow `json:"file"`
	Role string  `json:"role"`
	// Says is the version and date that a document states about itself.
	Says string `json:"says,omitempty"`
	// Unlisted files are not in the analysis, so only their id is known.
	Unlisted bool `json:"unlisted,omitempty"`
}

// StepRow is an order that the documents state.
type StepRow struct {
	Earlier FileRow  `json:"earlier"`
	Later   FileRow  `json:"later"`
	Because []string `json:"because"`
}

// LinkDetail is everything about one relation or group.
type LinkDetail struct {
	ID         string                 `json:"id"`
	Kin        Kin                    `json:"kin"`
	Type       string                 `json:"type"`
	Strength   relate.Strength        `json:"strength"`
	Reading    *relate.Reading        `json:"reading,omitempty"`
	Evidence   []relate.Evidence      `json:"evidence,omitempty"`
	Conflicts  []string               `json:"conflicts,omitempty"`
	Limits     []string               `json:"limits,omitempty"` // what it does not mean
	Text       *relate.TextOverlap    `json:"text,omitempty"`
	Picture    *relate.PictureOverlap `json:"picture,omitempty"`
	Shared     int64                  `json:"sharedBytes,omitempty"`
	Order      string                 `json:"order,omitempty"` // of versions: complete, partial or none
	Steps      []StepRow              `json:"steps,omitempty"` // the first of StepsInAll
	StepsInAll int                    `json:"stepsInAll,omitempty"`
	Members    Page[LinkMember]       `json:"members"`
}

const mostSteps = 50

// Row returns the line of one file, and false with only the id for a file that
// the analysis doesn't list.
func (c *Catalog) Row(id string) (FileRow, bool) {
	if i, ok := c.at[id]; ok {
		return c.rows[i], true
	}
	return FileRow{ID: id}, false
}

// Link reads one relation or group by the id of a LinkRow or of an offer.
func (c *Catalog) Link(id string, w Window) (LinkDetail, error) {
	if file, ok := strings.CutPrefix(id, contentLink); ok {
		return c.equalLink(id, file, w)
	}
	l, ok := c.named[id]
	if text, is := strings.CutPrefix(id, "relation-"); is && c.rel != nil {
		n, err := strconv.Atoi(text)
		if ok = err == nil && n >= 1 && n <= len(c.rel.Relations) && strconv.Itoa(n) == text; ok {
			l = link{inRelations, int32(n - 1)}
		}
	}
	if !ok {
		return LinkDetail{}, fmt.Errorf("the relation %q: %w", id, ErrNotFound)
	}
	f := c.found(l)
	x := LinkDetail{ID: f.id, Kin: kinOf(f.kind, f.strength, f.reading), Type: f.kind, Strength: f.strength, Reading: f.reading, Evidence: f.evidence[:min(len(f.evidence), mostTold)], Conflicts: f.conflicts[:min(len(f.conflicts), mostTold)]}
	type member struct{ id, role string }
	var all []member
	says := map[string]string{}
	if r := f.relation; r != nil {
		x.Limits, x.Text, x.Picture, x.Shared = slices.Clone(r.Limits), r.Text, r.Picture, r.SharedBytes
		from, to := RoleFrom, RoleTo
		if r.Undirected {
			from, to = RoleEither, RoleEither
		}
		all = append(all, member{r.From, from})
		if r.To != "" {
			all = append(all, member{r.To, to})
		}
		for _, id := range r.Candidates {
			all = append(all, member{id, RoleCandidate})
		}
	}
	for _, id := range f.files {
		all = append(all, member{id, RoleMember})
	}
	if limit := c.rel.Limits[relate.Type(f.kind)]; limit != "" {
		x.Limits = append(x.Limits, limit)
	}
	if g := f.family; g != nil {
		x.Order, x.StepsInAll = g.Order, len(g.Steps)
		for _, s := range g.Steps[:min(len(g.Steps), mostSteps)] {
			earlier, _ := c.Row(s.Earlier)
			later, _ := c.Row(s.Later)
			x.Steps = append(x.Steps, StepRow{earlier, later, s.Because})
		}
		for _, v := range g.Stated {
			says[v.File] = strings.Trim(v.Version+", "+v.Date, ", ")
		}
	}
	var err error
	x.Members, err = cutTo(all, w, func(m member) LinkMember {
		row, listed := c.Row(m.id)
		return LinkMember{File: row, Role: m.role, Says: says[m.id], Unlisted: !listed}
	})
	return x, err
}

// equalLink tells equal checksums, which need no report of relate.
func (c *Catalog) equalLink(id, file string, w Window) (LinkDetail, error) {
	g, err := c.CopyGroup(file, w)
	if err != nil {
		return LinkDetail{}, err
	}
	x := LinkDetail{ID: id, Kin: KinEqual, Type: string(relate.SameContent), Strength: relate.Proven, Evidence: []relate.Evidence{{What: "the same SHA-256", Origin: relate.Compared, At: "the whole file"}},
		Members: Page[LinkMember]{Total: g.Members.Total, Offset: g.Members.Offset, Items: make([]LinkMember, len(g.Members.Items))}}
	if c.rel != nil && c.rel.Limits[relate.SameContent] != "" {
		x.Limits = []string{c.rel.Limits[relate.SameContent]}
	}
	for i, f := range g.Members.Items {
		x.Members.Items[i] = LinkMember{File: f, Role: RoleMember}
	}
	return x, nil
}

// CopyGroup is one group of equal files with a page of its members. The member
// that is shown first comes first.
type CopyGroup struct {
	Group   CopyRow       `json:"group"`
	Members Page[FileRow] `json:"members"`
}

// CopyGroup finds the group by any of its members.
func (c *Catalog) CopyGroup(id string, w Window) (CopyGroup, error) {
	i, ok := c.at[id]
	if !ok || c.rows[i].Copies == 0 {
		return CopyGroup{}, fmt.Errorf("copies of the file %q: %w", id, ErrNotFound)
	}
	files := c.copies[c.rows[i].content]
	g := CopyGroup{Group: c.copyRow(files)}
	first := c.at[g.Group.ID]
	ordered := append(make([]int, 0, len(files)), first)
	for _, n := range files {
		if n != first {
			ordered = append(ordered, n)
		}
	}
	var err error
	g.Members, err = cutTo(ordered, w, func(n int) FileRow { return c.rows[n] })
	return g, err
}

func (c *Catalog) copyRow(files []int) CopyRow {
	f := &c.rows[files[0]]
	n := int64(len(files))
	x := CopyRow{ID: f.ID, Path: f.Path, Files: len(files), Bytes: f.Bytes, Total: f.Bytes * n, Extra: f.Bytes * (n - 1)}
	for _, i := range files {
		if c.rows[i].Proposed != "" && !c.rows[i].Borrowed {
			x.Named++
		}
	}
	g := c.equal[f.content]
	if g == nil {
		return x
	}
	if n, ok := c.at[g.Look]; ok && c.rows[n].content == f.content {
		x.ID, x.Path, x.LookWhy = g.Look, c.rows[n].Path, g.LookWhy
	}
	if len(g.Files) == len(files) { // else it speaks of other files
		x.Reclaimable, x.Notes = g.Reclaimable, g.Notes
		for _, l := range g.Linked {
			x.Linked += len(l) - 1
		}
	}
	return x
}

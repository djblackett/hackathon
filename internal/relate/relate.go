package relate

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
)

// fewBytes is a length below which equal content may be chance.
const fewBytes = 32

// mostCandidates bounds a list of files that fit equally well.
const mostCandidates = 5

var contextNever = context.Background()

var limits = map[Type]string{
	SameContent: "Equal bytes do not say which file is the original, which is newer or which one to keep.",
	Holds:       "The component and the file have the same bytes. That does not say which came first, or that one was taken from the other.",
	Lists:       "The checksum fits the content. Any name beside it is only a statement.",
	Describes:   "Stored ids can be copied, forged or left behind by an earlier version.",
	PreviewOf:   "A stored name and size can fit another file by chance.",
	DerivedFrom: "The file says so itself. Stored ids can be copied or forged.",
	Mentions:    "Only a name fits. Recovery changes names, and different files often share one.",
}

// content is everything known about one sequence of bytes, however many files
// hold it. Relations are between contents, so copies never multiply them.
type content struct {
	files  []int
	inside *Inside
	group  string
}

type engine struct {
	ctx      context.Context
	files    []File
	contents []content
	byHash   map[string]int
	keys     map[string][]int // contents by what a claim can refer to
	lengths  map[string][]int64
	opt      Options
	// alias leads from a content to the one that stands for the same document in
	// another format, and kin tells which contents are versions of one another.
	alias map[int]int
	kin   map[int]int
	out   Result
}

// Options add comparisons that need File.Facts. Without them, facts are
// ignored and the result is the same as before there were any.
type Options struct {
	Versions   bool // versions of documents and their order, pages and pictures of them
	References bool // ids that documents share or refer to
	Stated     bool // also list the versions that members of a family state
	// Sight turns on the comparison of pictures, which need File.Picture. Crops
	// also looks for pictures that are part of another.
	Sight Sight
	Crops bool
}

// Relate finds the relations of a collection. The result depends on the order
// of the files and on nothing else, so pass them sorted by path. Work and
// memory grow with the number of files and components, never with their pairs.
func Relate(ctx context.Context, files []File) (Result, error) {
	return With(ctx, files, Options{})
}

// With is Relate with further comparisons.
func With(ctx context.Context, files []File, opt Options) (Result, error) {
	e := &engine{ctx: ctx, files: files, opt: opt, alias: map[int]int{}, kin: map[int]int{}, byHash: make(map[string]int, len(files))}
	e.out = Result{Copies: []Group{}, Relations: []Relation{}, Limits: limits}
	e.out.Summary = Summary{Files: len(files), Outcomes: map[Outcome]int{}, Relations: map[Type]map[Strength]int{}, Unmatched: map[Type]int{}}
	e.out.Took = map[string]time.Duration{}
	for _, step := range []struct {
		phase string
		do    func()
	}{{"index", e.collect}, {"group", e.copies}, {"index", e.look}, {"match", e.holds}, {"match", e.shared}, {"match", e.claims}, {"match", e.prefixes}, {"match", e.segments}, {"text", e.texts}, {"pages", e.pages}, {"references", e.references}, {"pictures", e.pictures}} {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		begin := time.Now()
		step.do()
		e.out.Took[step.phase] += time.Since(begin)
	}
	return e.out, ctx.Err()
}

// stopped is asked now and then inside long loops.
func (e *engine) stopped(i int) bool { return i%4096 == 0 && e.ctx.Err() != nil }

func checksum(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range []byte(s) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// key of a content. Equal checksums with different sizes mean that a report is
// wrong, and then nothing is equal.
func key(hash string, bytes int64) string { return hash + strconv.FormatInt(bytes, 10) }

func (e *engine) collect() {
	s := &e.out.Summary
	for i := range e.files {
		if e.stopped(i) {
			return
		}
		f := &e.files[i]
		switch {
		case f.Bytes == 0 && f.Problem == "":
			e.out.Empty = append(e.out.Empty, f.ID)
			s.Empty++
			continue
		case f.Problem == "" && f.Alone && f.Content == "":
			s.Unique++
			continue
		case !checksum(f.Content) || f.Problem != "":
			why := f.Problem
			if why == "" {
				why = "no checksum is known"
			}
			e.out.Unread = append(e.out.Unread, Gap{File: f.ID, Why: why})
			s.Unread++
			continue
		}
		k := key(f.Content, f.Bytes)
		c, ok := e.byHash[k]
		if !ok {
			c = len(e.contents)
			e.byHash[k] = c
			e.contents = append(e.contents, content{})
		}
		x := &e.contents[c]
		x.files = append(x.files, i)
		if x.inside == nil {
			x.inside = f.Inside
		}
	}
}

// first is the file that stands for a content in a relation.
func (e *engine) first(c int) string { return e.files[e.contents[c].files[0]].ID }

func (e *engine) copies() {
	s := &e.out.Summary
	var free int64
	known := true
	for c := range e.contents {
		x := &e.contents[c]
		if len(x.files) == 1 {
			s.Unique++
			continue
		}
		g := e.group(x.files)
		g.ID = "copies-" + strconv.Itoa(len(e.out.Copies)+1)
		x.group = g.ID
		e.out.Copies = append(e.out.Copies, g)
		s.Instances += len(g.Files)
		s.Extra += len(g.Files) - 1
		s.Spare += g.Spare
		for _, l := range g.Linked {
			s.Linked += len(l) - 1
		}
		if g.Reclaimable == nil {
			known = false
		} else {
			free += *g.Reclaimable
		}
	}
	if s.Groups = len(e.out.Copies); s.Groups > 0 && known {
		s.Reclaimable = &free
	}
}

func (e *engine) group(which []int) Group {
	first := e.files[which[0]]
	g := Group{Bytes: first.Bytes, Look: first.ID, LookWhy: "the first by path", Spare: int64(len(which)-1) * first.Bytes}
	names, extensions, folders := map[string]bool{}, map[string]bool{}, map[string]bool{}
	places, order := map[string][]string{}, []string{}
	unknown, suited := false, false
	unsuited, bare := 0, 0
	for _, i := range which {
		f := &e.files[i]
		g.Files = append(g.Files, f.ID)
		ext := extension(f.Name)
		names[f.Name], extensions[ext], folders[f.Folder] = true, true, true
		g.Times = g.Times || f.Modified.Sub(first.Modified).Abs() > 2*time.Second // as coarse as FAT
		switch fits, sure := suits(ext, f.Usual); {
		case ext == "":
			bare++
		case !sure:
		case !fits:
			unsuited++
		case !suited:
			suited = true
			if i != which[0] {
				g.Look, g.LookWhy = f.ID, "the first by path whose extension suits the content"
			}
		}
		if f.Place == "" {
			unknown = true
			continue
		}
		if places[f.Place] == nil {
			order = append(order, f.Place)
		}
		places[f.Place] = append(places[f.Place], f.ID)
	}
	g.Names, g.Extensions, g.Folders = len(names), len(extensions), len(folders)
	for _, p := range order {
		if len(places[p]) > 1 {
			g.Linked = append(g.Linked, places[p])
		}
	}
	if !unknown {
		free := int64(len(order)-1) * g.Bytes
		g.Stored, g.Reclaimable = len(order), &free
	}
	if unsuited > 0 {
		g.Notes = append(g.Notes, strconv.Itoa(unsuited)+" with an extension that does not suit the content")
	}
	if bare > 0 {
		g.Notes = append(g.Notes, strconv.Itoa(bare)+" without an extension")
	}
	if g.Bytes < fewBytes {
		g.Notes = append(g.Notes, "so few bytes can be equal by chance")
	}
	return g
}

func extension(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i < 1 || i == len(name)-1 {
		return ""
	}
	return strings.ToLower(name[i+1:])
}

var alias = map[string]string{"jpeg": "jpg", "jpe": "jpg", "jfif": "jpg", "tif": "tiff", "htm": "html", "yml": "yaml", "tgz": "tar.gz", "gz": "tar.gz", "heif": "heic", "markdown": "md", "m4v": "mp4"}

// suits compares an extension with the usual one for the content. Text can
// have any extension, so that is never held against a file.
func suits(ext, usual string) (fits, sure bool) {
	if usual == "" || usual == "txt" {
		return false, false
	}
	if a := alias[ext]; a != "" {
		ext = a
	}
	if a := alias[usual]; a != "" {
		usual = a
	}
	return ext == usual, true
}

// look counts how far the looks inside went.
func (e *engine) look() {
	for c := range e.contents {
		in := e.contents[c].inside
		if in == nil {
			continue
		}
		s := &e.out.Summary
		s.Looked++
		s.Outcomes[in.Outcome]++
		s.Parts += len(in.Parts)
		if in.Outcome != Plain && in.Outcome != Whole {
			e.out.Partly = append(e.out.Partly, Gap{File: e.first(c), Outcome: in.Outcome, Why: in.Why, Skipped: in.Skipped})
		}
	}
}

func (e *engine) relate(r Relation, from, to int) {
	r.From, r.FromCopies = e.first(from), e.contents[from].group
	if to >= 0 {
		r.To, r.ToCopies = e.first(to), e.contents[to].group
	}
	if e.out.Summary.Relations[r.Type] == nil {
		e.out.Summary.Relations[r.Type] = map[Strength]int{}
	}
	e.out.Summary.Relations[r.Type][r.Strength]++
	e.out.Relations = append(e.out.Relations, r)
}

// holds looks every component up among the files.
func (e *engine) holds() {
	for c := range e.contents {
		if e.stopped(c) {
			return
		}
		in := e.contents[c].inside
		if in == nil {
			continue
		}
		var found []int
		seen := map[int]*Evidence{}
		for _, p := range in.Parts {
			to, ok := e.byHash[key(p.Content, p.Bytes)]
			if !ok || to == c || p.Bytes == 0 {
				continue
			}
			if x := seen[to]; x != nil {
				x.More++
				continue
			}
			seen[to] = &Evidence{What: "the same SHA-256 and size", Origin: Compared, At: p.At, By: in.Version}
			found = append(found, to)
		}
		slices.Sort(found)
		for _, to := range found {
			r := Relation{Type: Holds, Strength: Proven, Evidence: []Evidence{*seen[to]}}
			if e.files[e.contents[to].files[0]].Bytes < fewBytes {
				r.Limits = []string{"so few bytes can be equal by chance"}
			}
			e.relate(r, c, to)
		}
	}
}

// shared groups components that several contents hold and that are no file
// here. Those that are files already have a relation with each holder.
func (e *engine) shared() {
	type holders struct {
		last, n, at int
	}
	seen := map[string]*holders{}
	each := func(visit func(c int, p Part, h *holders)) {
		for c := range e.contents {
			in := e.contents[c].inside
			if in == nil || e.stopped(c) {
				continue
			}
			for _, p := range in.Parts {
				if p.Bytes < fewBytes {
					continue
				}
				k := key(p.Content, p.Bytes)
				if _, file := e.byHash[k]; file {
					continue
				}
				if p.Within > 0 && p.Within <= len(in.Parts) {
					if o := in.Parts[p.Within-1]; e.is(o) {
						continue // it follows from the relation with that file
					}
				}
				h := seen[k]
				if h == nil {
					h = &holders{last: -1, at: -1}
					seen[k] = h
				}
				visit(c, p, h)
			}
		}
	}
	each(func(c int, _ Part, h *holders) {
		if h.last != c {
			h.last, h.n = c, h.n+1
		}
	})
	for _, h := range seen {
		h.last = -1
	}
	each(func(c int, p Part, h *holders) {
		if h.n < 2 || h.last == c {
			return
		}
		h.last = c
		if h.at < 0 {
			h.at = len(e.out.Shared)
			e.out.Shared = append(e.out.Shared, Shared{Bytes: p.Bytes})
		}
		x := &e.out.Shared[h.at]
		x.In = append(x.In, Where{File: e.first(c), Copies: e.contents[c].group, At: p.At})
	})
	e.out.Summary.Shared = len(e.out.Shared)
}

func (e *engine) is(p Part) bool {
	_, ok := e.byHash[key(p.Content, p.Bytes)]
	return ok
}

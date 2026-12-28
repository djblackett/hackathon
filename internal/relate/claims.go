package relate

import (
	"slices"
	"strconv"
	"strings"
)

// claims checks what files say about others. A checksum settles the matter. An
// id or a name counts only if it fits one content, because an id that several
// files share says nothing about which of them is meant.
func (e *engine) claims() {
	e.index()
	for c := range e.contents {
		in := e.contents[c].inside
		if in == nil {
			continue
		}
		if e.stopped(c) {
			return
		}
		done := map[string]int{} // relations of this content, by type and target
		for _, claim := range in.Claims {
			r, to, ok := e.settle(c, claim, in)
			if !ok {
				e.out.Summary.Unmatched[claim.Type]++
				continue
			}
			k := string(r.Type) + strconv.Itoa(to) + strings.Join(r.Candidates, " ")
			if at, again := done[k]; again {
				e.out.Relations[at].Evidence[0].More++
				continue
			}
			done[k] = len(e.out.Relations)
			e.relate(r, c, to)
		}
	}
}

// refer builds the key of one way to refer to a content.
func refer(kind string, value ...string) string { return kind + "\x00" + strings.Join(value, "\x00") }

func fold(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return strings.ToLower(strings.TrimSpace(name))
}

// ways lists how a claim can refer to a content, the most telling first. Those
// with two parts only decide between contents that fit one part equally well.
func ways(c Claim) (out [][]string) {
	name, size := fold(c.Name), ""
	if c.Bytes > 0 {
		size = strconv.FormatInt(c.Bytes, 10)
	}
	for _, id := range [][2]string{{"instance", c.Instance}, {"document", c.Document}, {"name", name}} {
		if id[1] == "" {
			continue
		}
		way := []string{refer(id[0], id[1])}
		if name != "" && id[0] != "name" {
			way = append(way, refer(id[0]+"+name", id[1], name))
		}
		if size != "" {
			way = append(way, refer(id[0]+"+size", id[1], size))
		}
		out = append(out, way)
	}
	return out
}

// index lists contents under every key that some claim uses, and no others.
func (e *engine) index() {
	e.keys = map[string][]int{}
	for c := range e.contents {
		if in := e.contents[c].inside; in != nil {
			for _, claim := range in.Claims {
				if claim.Content != "" {
					continue
				}
				for _, way := range ways(claim) {
					for _, k := range way {
						e.keys[k] = nil
					}
				}
			}
		}
	}
	if len(e.keys) == 0 {
		return
	}
	add := func(k string, c int) {
		if have, wanted := e.keys[k]; wanted && (len(have) == 0 || have[len(have)-1] != c) {
			e.keys[k] = append(have, c)
		}
	}
	for c := range e.contents {
		if e.stopped(c) {
			return
		}
		x := &e.contents[c]
		in := x.inside
		if in == nil {
			in = &Inside{}
		}
		if slices.ContainsFunc(in.Claims, func(c Claim) bool { return c.Type == Describes }) {
			continue // a sidecar repeats the ids of its file
		}
		size := strconv.FormatInt(e.files[x.files[0]].Bytes, 10)
		ids := [][2]string{{"instance", in.Instance}, {"document", in.Document}}
		for _, id := range ids {
			if id[1] != "" {
				add(refer(id[0], id[1]), c)
				add(refer(id[0]+"+size", id[1], size), c)
			}
		}
		for _, i := range x.files {
			name := fold(e.files[i].Name)
			add(refer("name", name), c)
			add(refer("name+size", name, size), c)
			for _, id := range ids {
				if id[1] != "" {
					add(refer(id[0]+"+name", id[1], name), c)
				}
			}
		}
	}
}

// fits returns the contents under a key except the one that makes the claim.
// Only the start of a long list is copied.
func (e *engine) fits(k string, except int) (some []int, n int) {
	all := e.keys[k]
	n = len(all)
	if _, own := slices.BinarySearch(all, except); own {
		n--
	}
	for _, c := range all {
		if c != except {
			if some = append(some, c); len(some) == mostCandidates {
				break
			}
		}
	}
	return some, n
}

func (e *engine) settle(from int, c Claim, in *Inside) (r Relation, to int, ok bool) {
	stated := func(what string) Evidence {
		return Evidence{What: what, Origin: Stated, At: c.At, By: in.Version, Name: c.Name}
	}
	if c.Content != "" {
		for _, bytes := range e.sizes(c.Content) {
			if to, ok := e.byHash[key(c.Content, bytes)]; ok && to != from {
				x := stated("the file states the SHA-256 of the other, and it fits")
				x.Origin = Compared
				return Relation{Type: c.Type, Strength: Proven, Evidence: []Evidence{x}}, to, true
			}
		}
		return r, 0, false
	}
	// An id that a file shares with its own source says nothing new.
	if c.Document == in.Document {
		c.Document = ""
	}
	if c.Instance == in.Instance {
		c.Instance = ""
	}
	for _, way := range ways(c) {
		some, n := e.fits(way[0], from)
		if n == 0 {
			continue
		}
		kind, _, _ := strings.Cut(way[0], "\x00")
		x := stated(map[string]string{"instance": "the stored instance id fits", "document": "the stored document id fits", "name": "the stored name fits"}[kind])
		for _, k := range way[1:] {
			if n == 1 {
				break
			}
			if one, few := e.fits(k, from); few == 1 {
				some, n = one, 1
			}
		}
		if n > 1 {
			r = Relation{Type: c.Type, Strength: Insufficient, Evidence: []Evidence{x}, Fits: n}
			for _, s := range some {
				r.Candidates = append(r.Candidates, e.first(s))
			}
			return r, -1, true
		}
		r = Relation{Type: c.Type, Strength: Possible, Evidence: []Evidence{x}}
		agrees := e.judge(&r, c, some[0], kind, stated)
		if len(r.Conflicts) == 0 && (kind != "name" || agrees) {
			r.Strength = Likely
		}
		return r, some[0], true
	}
	return r, 0, false
}

// judge adds what else the claim says about the content it seems to mean.
func (e *engine) judge(r *Relation, c Claim, to int, kind string, stated func(string) Evidence) (agrees bool) {
	x := &e.contents[to]
	in := x.inside
	if in == nil {
		in = &Inside{}
	}
	if c.Instance != "" && in.Instance != "" && c.Instance != in.Instance {
		r.Conflicts = append(r.Conflicts, "the instance ids differ, so one of the files was saved again")
	}
	if c.Document != "" && in.Document != "" && c.Document != in.Document {
		r.Conflicts = append(r.Conflicts, "the document ids differ")
	}
	if c.Bytes > 0 {
		if c.Bytes == e.files[x.files[0]].Bytes {
			r.Evidence, agrees = append(r.Evidence, stated("the stored size fits")), true
		} else {
			r.Conflicts = append(r.Conflicts, "the stored size is another one")
		}
	}
	if name := fold(c.Name); name != "" && kind != "name" {
		if slices.ContainsFunc(x.files, func(i int) bool { return fold(e.files[i].Name) == name }) {
			r.Evidence = append(r.Evidence, stated("the stored name fits"))
		} else if _, n := e.fits(refer("name", name), to); n > 0 {
			r.Conflicts = append(r.Conflicts, "the stored name belongs to another file here")
		}
	}
	return agrees
}

// sizes returns the lengths of the files with a checksum, normally one.
func (e *engine) sizes(hash string) []int64 {
	if e.lengths == nil {
		e.lengths = make(map[string][]int64, len(e.contents))
		for c := range e.contents {
			f := &e.files[e.contents[c].files[0]]
			e.lengths[f.Content] = append(e.lengths[f.Content], f.Bytes)
		}
	}
	return e.lengths[hash]
}

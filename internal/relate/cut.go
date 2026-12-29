package relate

import (
	"maps"
	"slices"
	"strconv"
)

// CutVersion names the rules for cut-off copies.
const CutVersion = "cut-2"

const (
	// MinCut is the shortest beginning worth looking for, counted without the
	// zeros at its end.
	MinCut = 4096
	// LongHead is the length of the second, longer beginning that is compared.
	LongHead = 65536
	// pictureData is how far past its header a picture has to reach. Files from
	// one camera or program can share everything before it.
	pictureData = 4096
	// minPadding is the fewest zeros that are taken for padding.
	minPadding    = 16
	mostLengths   = 1000      // checked against one beginning
	mostAsked     = 2_000_000 // over the whole collection
	mostPadded    = 100       // contents that differ only in their padding
	mostLongEnded = 64        // counterparts that are still sorted out
)

const (
	PrefixOf Type = "prefix-of"        // all bytes of one are the first bytes of the other
	PaddedOf Type = "padded-prefix-of" // the same, leaving out zeros at the end of the shorter
)

var cutLimits = map[Type]string{
	PrefixOf: "That one file is the beginning of another does not say that it was cut from it. Some formats and logs grow by appending.",
	PaddedOf: "The files match only without the zeros at the end of the shorter one. Those may be padding, or part of its content.",
}

// Cut is what was read about a file to find beginnings of other files. Hashes
// are SHA-256.
type Cut struct {
	Head4     string `json:"head4,omitempty"`  // of the first MinCut bytes
	Head64    string `json:"head64,omitempty"` // of the first LongHead bytes
	Filled    int64  `json:"filled"`           // length without the zeros at the end
	FilledSHA string `json:"filledSha,omitempty"`
	// At holds the hashes of the first n bytes, for the lengths Plan asked for.
	At  map[int64]string `json:"at,omitempty"`
	End *End             `json:"end,omitempty"`
}

// Reading is an interpretation of compared bytes. It is never proven.
type Reading struct {
	What     string   `json:"what"` // such as cut-off, damaged-copy or fragment
	Strength Strength `json:"strength"`
	Because  []string `json:"because"`
}

func shortEnough(f *File) bool {
	return f.Problem == "" && f.Cut != nil && f.Cut.Filled >= MinCut
}

// Padded says whether a file of this many bytes ends in enough zeros to be
// compared without them as well.
func (c *Cut) Padded(bytes int64) bool { return bytes-c.Filled >= minPadding }

func beginning(filled int64, c *Cut) string {
	if filled >= LongHead {
		return "l" + c.Head64
	}
	return "s" + c.Head4
}

// Plan says which files have to be read, and the hashes of which of their
// beginnings are needed. Skipped counts files that a limit left out. Files are
// listed only when some other file shares their beginning.
func Plan(files []File) (asks map[int][]int64, skipped int) {
	longest := map[string]int64{}
	members := map[string][]int{}
	for i := range files {
		f := &files[i]
		if f.Problem != "" || f.Cut == nil {
			continue
		}
		for _, k := range []string{"s" + f.Cut.Head4, "l" + f.Cut.Head64} {
			if len(k) > 1 {
				members[k] = append(members[k], i)
				longest[k] = max(longest[k], f.Bytes)
			}
		}
	}
	wanted := map[string][]int64{}
	shorter := map[string][]int{}
	for i := range files {
		f := &files[i]
		if !shortEnough(f) {
			continue
		}
		k := beginning(f.Cut.Filled, f.Cut)
		if longest[k] <= f.Cut.Filled {
			continue
		}
		shorter[k] = append(shorter[k], i)
		if longest[k] > f.Bytes {
			wanted[k] = append(wanted[k], f.Bytes)
		}
		if f.Cut.Padded(f.Bytes) {
			wanted[k] = append(wanted[k], f.Cut.Filled)
		}
	}
	for k, lengths := range wanted {
		slices.Sort(lengths)
		wanted[k] = slices.Compact(lengths)
	}
	left := map[int]bool{}
	for _, k := range slices.Sorted(maps.Keys(wanted)) {
		if lengths := wanted[k]; len(lengths) > mostLengths {
			for _, i := range shorter[k] {
				if files[i].Cut.Filled > lengths[mostLengths-1] {
					left[i] = true
				}
			}
			wanted[k] = lengths[:mostLengths]
		}
	}
	asks = map[int][]int64{}
	asked := 0
	for _, k := range slices.Sorted(maps.Keys(wanted)) {
		lengths := wanted[k]
		for _, i := range members[k] {
			n, _ := slices.BinarySearch(lengths, files[i].Bytes)
			if n == 0 {
				continue
			}
			if asked+n > mostAsked {
				left[i] = true
				continue
			}
			asked += n
			if have := asks[i]; have == nil {
				asks[i] = lengths[:n:n]
			} else {
				both := slices.Concat(have, lengths[:n])
				slices.Sort(both)
				asks[i] = slices.Compact(both)
			}
		}
	}
	// A shorter file has to be read too, for the hash of all of it.
	for _, which := range shorter {
		for _, i := range which {
			if _, ok := asks[i]; !ok {
				asks[i] = nil
			}
		}
	}
	return asks, len(left)
}

// match is one shorter content with the longer ones that begin with it.
type match struct {
	short   int
	long    []int // all that begin with it
	longest []int // those that are not themselves beginnings of another
	padded  bool
}

type prefixKey struct {
	n    int64
	hash string
}

// match compares the hashes of beginnings. Work grows with the number of
// hashes that were asked for.
func (e *engine) match() []match {
	exact, padded := map[prefixKey][]int{}, map[prefixKey][]int{}
	cut := func(c int) (*Cut, *File) {
		for _, i := range e.contents[c].files {
			if f := &e.files[i]; f.Cut != nil && f.Cut.At != nil {
				return f.Cut, f
			}
		}
		f := &e.files[e.contents[c].files[0]]
		return f.Cut, f
	}
	for c := range e.contents {
		x, f := cut(c)
		if x == nil || !shortEnough(f) {
			continue
		}
		exact[prefixKey{f.Bytes, f.Content}] = append(exact[prefixKey{f.Bytes, f.Content}], c)
		if k := (prefixKey{x.Filled, x.FilledSHA}); x.Padded(f.Bytes) && x.FilledSHA != "" && len(padded[k]) < mostPadded {
			padded[k] = append(padded[k], c)
		}
	}
	found, zeros := map[int][]int{}, map[int][]int{}
	add := func(to map[int][]int, short, long int) {
		if have := to[short]; short != long && len(have) <= mostLongEnded && (len(have) == 0 || have[len(have)-1] != long) {
			to[short] = append(have, long)
		}
	}
	for c := range e.contents {
		if e.stopped(c) {
			return nil
		}
		x, _ := cut(c)
		if x == nil {
			continue
		}
		for _, n := range slices.Sorted(maps.Keys(x.At)) {
			k := prefixKey{n, x.At[n]}
			for _, s := range exact[k] {
				add(found, s, c)
			}
			for _, s := range padded[k] {
				add(zeros, s, c)
			}
		}
	}
	var out []match
	for s := range e.contents {
		m := match{short: s, long: found[s]}
		if m.long == nil {
			m.long, m.padded = zeros[s], true
		}
		if m.long == nil {
			continue
		}
		if len(m.long) > mostLongEnded {
			m.longest = m.long
		} else {
			for _, k := range m.long {
				if !slices.ContainsFunc(m.long, func(j int) bool { return j != k && slices.Contains(found[k], j) }) {
					m.longest = append(m.longest, k)
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// Matched lists the files that take part in a relation between beginnings or
// parts, so that only their structure has to be checked.
func Matched(files []File) []int {
	e := &engine{ctx: contextNever, files: files, byHash: make(map[string]int, len(files))}
	e.out.Summary = Summary{Outcomes: map[Outcome]int{}}
	e.collect()
	seen := map[int]bool{}
	var out []int
	add := func(contents ...int) {
		for _, c := range contents {
			if !seen[c] {
				seen[c] = true
				out = append(out, e.contents[c].files...)
			}
		}
	}
	beginnings := e.match()
	for _, m := range beginnings {
		add(m.short)
		add(m.longest...)
	}
	for _, o := range e.overlaps(beginnings) {
		add(o.small, o.large)
	}
	slices.Sort(out)
	return out
}

func (e *engine) prefixes() {
	if !slices.ContainsFunc(e.files, func(f File) bool { return f.Cut != nil || f.Pieces != nil }) {
		return
	}
	e.out.Limits = maps.Clone(e.out.Limits)
	maps.Copy(e.out.Limits, cutLimits)
	maps.Copy(e.out.Limits, segmentLimits)
	for _, m := range e.match() {
		short := &e.files[e.contents[m.short].files[0]]
		r := Relation{Type: PrefixOf, Strength: Proven}
		what := "the first " + number(short.Bytes) + " bytes of the longer file have the SHA-256 of the whole shorter file"
		if m.padded {
			r.Type = PaddedOf
			what = "the first " + number(short.Cut.Filled) + " bytes of both have the same SHA-256; the rest of the shorter file is " + number(short.Bytes-short.Cut.Filled) + " zero bytes, which were not compared"
		}
		r.Evidence = []Evidence{{What: what, Origin: Compared, At: "the beginning", By: CutVersion, Check: "sha-256 of the whole beginning"}}
		to := -1
		if len(m.longest) == 1 {
			to = m.longest[0]
			if more := len(m.long) - 1; more > 0 {
				r.Limits = append(r.Limits, "it is also the beginning of "+strconv.Itoa(more)+" shorter files here, and from which it may have been cut is not known")
			}
		} else {
			r.Fits = len(m.longest)
			for _, c := range m.longest[:min(len(m.longest), mostCandidates)] {
				r.Candidates = append(r.Candidates, e.first(c))
			}
		}
		e.read(&r, short, m, to)
		e.relate(r, m.short, to)
	}
}

// read says whether the shorter file looks like a cut-off copy. It looks only
// at this file and its counterpart: nothing is inherited from other relations.
func (e *engine) read(r *Relation, short *File, m match, to int) {
	end := End{State: EndUnchecked}
	if short.Cut.End != nil {
		end = *short.Cut.End
	}
	switch {
	case end.State == EndWhole:
		r.Limits = append(r.Limits, "the shorter file is complete in itself, so it is not read as cut off")
		return
	case end.State == EndUnchecked && end.Why != "":
		r.Limits = append(r.Limits, "it is not read as cut off because "+end.Why)
		return
	case end.Header < 0 || end.Header > 0 && short.Cut.Filled-end.Header < pictureData || end.Header == 0 && short.Cut.Filled < LongHead:
		r.Limits = append(r.Limits, "too little beyond what files of one source share, so it is not read as cut off")
		return
	}
	// Never more than possible. Pictures and PDFs that were edited and saved
	// again often keep their beginning byte for byte, so the longer file can be
	// such an edit in any format. See evaluation/relate/edits.py.
	x := &Reading{What: "cut-off", Strength: Possible}
	if end.State == EndBroken {
		x.Because = []string{"the shorter file has " + end.Why + ", which suggests but does not prove that its end is missing"}
	} else {
		x.Because = []string{"there is no structural check for this format, and a file that grows by appending looks the same"}
	}
	if m.padded {
		x.Because = append(x.Because, "zeros at its end can be padding added by a recovery tool")
	}
	if to < 0 {
		x.Strength = Insufficient
		x.Because = append(x.Because, "several different files continue it")
	} else if long := e.files[e.contents[to].files[0]].Cut; long != nil && long.End != nil && long.End.State == EndBroken {
		r.Limits = append(r.Limits, "the longer file is not complete either: it has "+long.End.Why)
	}
	if to >= 0 {
		x.Because = append(x.Because, "the longer file may also be a later edit or extension that begins the same way, which the bytes cannot show")
	}
	r.Reading = x
	if e.out.Summary.Readings == nil {
		e.out.Summary.Readings = map[Strength]int{}
	}
	e.out.Summary.Readings[x.Strength]++
}

func number(n int64) string { return strconv.FormatInt(n, 10) }

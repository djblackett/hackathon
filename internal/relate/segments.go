package relate

import (
	"cmp"
	"slices"
	"strconv"
)

// SegmentsVersion names the rules for damaged copies and fragments.
const SegmentsVersion = "parts-of-2"

const (
	// MinPieced is the size below which files are not compared by their parts.
	MinPieced = 64 << 10
	// A part that more contents hold is common to them and selects none.
	mostHolders = 20

	leastShare  = 0.25 // of the smaller file, to say anything
	leastShared = 32 << 10
	copyShare   = 0.50 // for a damaged copy
	pieceShare  = 0.80 // for a fragment
	likelyBytes = 64 << 10
	rivalWithin = 0.10

	mostPerFile  = 8 // counterparts looked at for one file
	mostSegments = 16
	// reach is how far from a run of zeros matching bytes still line it up.
	reach = 64 << 10
)

const SharesSegments Type = "shares-segments"

var segmentLimits = map[Type]string{
	SharesSegments: "Files can hold equal parts because one was damaged or cut from the other, because one was made from the other, or because both took them from somewhere else.",
}

// Segment is a range of equal bytes, in "from" and in "to".
type Segment struct {
	At    int64 `json:"at"`
	In    int64 `json:"in"`
	Bytes int64 `json:"bytes"`
}

// overlap is two contents with equal parts. Segments are seen from small.
type overlap struct {
	small, large int
	shared       int64
	share        float64 // of the smaller file
	ordered      bool    // the parts follow the same order in both
	segments     []Segment
}

func (e *engine) file(c int) *File { return &e.files[e.contents[c].files[0]] }

func (e *engine) pieces(c int) *Pieces {
	for _, i := range e.contents[c].files {
		if p := e.files[i].Pieces; p != nil {
			return p
		}
	}
	return nil
}

func (e *engine) end(c int) End {
	for _, i := range e.contents[c].files {
		if x := e.files[i].Cut; x != nil && x.End != nil {
			return *x.End
		}
	}
	return End{State: EndUnchecked}
}

// overlaps finds contents with equal parts. Work grows with the number of
// parts, because a part that many contents hold is left out.
func (e *engine) overlaps(beginnings []match) []overlap {
	// A file that is the beginning of another has been described already.
	told := map[int]bool{}
	for _, m := range beginnings {
		told[m.short] = true
	}
	var which []int
	holders := map[[16]byte][]int{}
	for c := range e.contents {
		p := e.pieces(c)
		if p == nil || told[c] || e.file(c).Bytes < MinPieced {
			continue
		}
		which = append(which, c)
		for _, x := range p.Chunks {
			if have := holders[x.Sum]; x.Telling && len(have) <= mostHolders && (len(have) == 0 || have[len(have)-1] != c) {
				holders[x.Sum] = append(have, c)
			}
		}
	}
	selects := func(x Piece) []int {
		if h := holders[x.Sum]; x.Telling && len(h) <= mostHolders {
			return h
		}
		return nil
	}
	places := map[int]map[[16]byte][]int64{} // of a content, built when first needed
	placesOf := func(c int) map[[16]byte][]int64 {
		if m := places[c]; m != nil {
			return m
		}
		m := map[[16]byte][]int64{}
		var at int64
		for _, x := range e.pieces(c).Chunks {
			m[x.Sum] = append(m[x.Sum], at)
			at += int64(x.Bytes)
		}
		places[c] = m
		return m
	}
	var out []overlap
	shared := map[int]int64{}
	for i, s := range which {
		if e.stopped(i) {
			return nil
		}
		size := e.file(s).Bytes
		clear(shared)
		for _, x := range e.pieces(s).Chunks {
			for _, l := range selects(x) {
				// Each pair once, seen from the smaller of the two.
				if n := e.file(l).Bytes; n > size || n == size && l > s {
					shared[l] += int64(x.Bytes)
				}
			}
		}
		var found []overlap
		for l, n := range shared {
			if share := float64(n) / float64(size); n >= leastShared && share >= leastShare {
				found = append(found, overlap{small: s, large: l, shared: n, share: share})
			}
		}
		slices.SortFunc(found, func(a, b overlap) int { return cmp.Or(cmp.Compare(b.shared, a.shared), cmp.Compare(a.large, b.large)) })
		found = found[:min(len(found), mostPerFile)]
		for i := range found {
			o := &found[i]
			theirs := placesOf(o.large)
			var at, past int64
			o.ordered = true
			for _, x := range e.pieces(s).Chunks {
				n := int64(x.Bytes)
				if in := theirs[x.Sum]; len(in) > 0 && selects(x) != nil {
					j, _ := slices.BinarySearch(in, past)
					if j == len(in) {
						j, o.ordered = 0, false
					}
					past = in[j] + n
					if last := len(o.segments) - 1; last >= 0 && o.segments[last].At+o.segments[last].Bytes == at && o.segments[last].In+o.segments[last].Bytes == in[j] {
						o.segments[last].Bytes += n
					} else {
						o.segments = append(o.segments, Segment{at, in[j], n})
					}
				}
				at += n
			}
		}
		out = append(out, found...)
	}
	return out
}

// hole reports a run of zeros in one file where the other has other bytes,
// lined up by the equal parts around it.
func (e *engine) hole(of, other int, segments []Segment) bool {
	size, limit := e.file(of).Bytes, e.file(other).Bytes
	filled := e.pieces(other).Zeros
	for _, z := range e.pieces(of).Zeros {
		var before, after *Segment
		for i := range segments {
			s := &segments[i]
			switch {
			case s.At < z.At && z.At-(s.At+s.Bytes) <= reach:
				before = s
			case after == nil && s.At >= z.At && s.At-(z.At+z.Bytes) <= reach:
				after = s
			}
		}
		var shift int64
		switch {
		case before != nil && after != nil:
			if shift = before.In - before.At; shift != after.In-after.At {
				continue
			}
		case before != nil && z.At+z.Bytes >= size-reach:
			shift = before.In - before.At
		case after != nil && z.At <= reach:
			shift = after.In - after.At
		default:
			continue
		}
		from, to := z.At+shift, z.At+shift+z.Bytes
		if from < 0 || to > limit {
			continue
		}
		if !slices.ContainsFunc(filled, func(f Run) bool { return 2*(min(to, f.At+f.Bytes)-max(from, f.At)) >= z.Bytes }) {
			return true
		}
	}
	return false
}

// pair is an overlap seen from the file that is being described.
type pair struct {
	overlap
	from, to             int
	covered              float64 // of "from"
	fromBroken, toBroken string  // what is wrong with each side
}

// intact says whether one file can stand for the undamaged form of another: a
// file of a checked format needs a counterpart that passes the check.
func (e *engine) intact(of, by int) bool {
	a, b := e.end(of).State, e.end(by).State
	return b == EndWhole || a == EndUnchecked && b == EndUnchecked
}

// damage says what shows that a file is damaged, or nothing.
func (e *engine) damage(c, other int, segments []Segment) string {
	if x := e.end(c); x.State == EndBroken {
		return x.Why
	}
	if e.hole(c, other, segments) {
		return "a run of zeros where the other file has other bytes"
	}
	return ""
}

func swapped(segments []Segment) []Segment {
	out := make([]Segment, len(segments))
	for i, s := range segments {
		out[i] = Segment{s.In, s.At, s.Bytes}
	}
	slices.SortFunc(out, func(a, b Segment) int { return cmp.Compare(a.At, b.At) })
	return out
}

// segments describes each file by its closest counterpart, once.
func (e *engine) segments() {
	if !slices.ContainsFunc(e.files, func(f File) bool { return f.Pieces != nil }) {
		return
	}
	found := e.overlaps(e.match())
	if len(found) == 0 {
		return
	}
	// A file that shows damage beside one counterpart is damaged beside all.
	damaged := map[int]string{}
	note := func(c, other int, segments []Segment) {
		if damaged[c] == "" {
			if why := e.damage(c, other, segments); why != "" {
				damaged[c] = why
			}
		}
	}
	for _, o := range found {
		note(o.small, o.large, o.segments)
		note(o.large, o.small, swapped(o.segments))
	}
	of := map[int][]pair{}
	for _, o := range found {
		p := pair{overlap: o, from: o.small, to: o.large, fromBroken: damaged[o.small], toBroken: damaged[o.large]}
		// The damaged side is described, whichever is larger.
		if p.fromBroken == "" && p.toBroken != "" {
			p.from, p.to, p.fromBroken, p.toBroken, p.segments = o.large, o.small, p.toBroken, "", swapped(o.segments)
		}
		p.covered = float64(p.shared) / float64(e.file(p.from).Bytes)
		of[p.from] = append(of[p.from], p)
	}
	for c := range e.contents {
		if of[c] != nil {
			e.describe(of[c])
		}
	}
}

func (e *engine) describe(all []pair) {
	slices.SortFunc(all, func(a, b pair) int { return cmp.Or(cmp.Compare(b.covered, a.covered), cmp.Compare(a.to, b.to)) })
	consider, siblings := all, 0
	// A damaged file does not compete with one that shows no damage.
	var sound []pair
	for _, p := range all {
		if p.toBroken == "" {
			sound = append(sound, p)
		}
	}
	if len(sound) > 0 {
		consider, siblings = sound, len(all)-len(sound)
	}
	best := consider[0]
	fits := 1
	for fits < len(consider) && best.covered-consider[fits].covered <= rivalWithin {
		fits++
	}
	small, large := e.file(best.small), e.file(best.large)
	r := Relation{Type: SharesSegments, Strength: Proven, SharedBytes: best.shared}
	what := number(best.shared) + " of the " + number(small.Bytes) + " bytes of the smaller file are in both, in parts with equal checksums"
	r.Evidence = []Evidence{{What: what, Origin: Compared, At: "parts cut by content", By: SegmentsVersion, Check: "sha-256/128 of each part"}}
	x := &Reading{What: "related", Strength: Possible}
	to := best.to
	switch {
	case fits > 1:
		to, x.Strength, r.SharedBytes = -1, Insufficient, 0
		r.Fits = fits
		for _, p := range consider[:min(fits, mostCandidates)] {
			r.Candidates = append(r.Candidates, e.first(p.to))
		}
		r.Evidence[0].What = "each of these shares nearly as much as the others"
		x.Because = []string{"several files hold these parts about equally"}
	// Never more than possible: a whole file of an unchecked format that was
	// packed into a larger one looks the same.
	case best.from == best.small && best.share >= pieceShare && best.shared >= likelyBytes && 2*small.Bytes <= large.Bytes && e.end(best.from).State == EndUnchecked:
		x.What = "fragment"
		x.Because = []string{"nearly all of the smaller file is in the larger one, and it does not start like a file of a checked format", "a whole file packed into a larger one looks the same"}
	case float64(best.shared) >= copyShare*float64(large.Bytes) && best.shared >= likelyBytes && best.ordered && best.fromBroken != "" && best.toBroken == "" && e.intact(best.from, best.to):
		// Only possible: on files held out from tuning, more than 1 in 100 such
		// readings were wrong, mostly between two damaged copies of an absent file.
		x.What = "damaged-copy"
		x.Because = []string{"it has " + best.fromBroken + ", and the other file shows no damage", "the other file may be damaged too where no check can see it, or a later edit of the original"}
	// Two damaged files cannot stand for each other's source. That both came from
	// one file is a guess about something nobody has seen.
	case float64(best.shared) >= copyShare*float64(large.Bytes) && best.shared >= likelyBytes && best.ordered && best.fromBroken != "" && best.toBroken != "":
		x.What, r.Undirected = "common-source", true
		x.Because = []string{"both files show damage, so neither stands for the undamaged form of the other", "they may come from one file that is not among these, which is not established"}
	default:
		switch {
		case best.fromBroken == "":
			x.Because = []string{"neither file shows damage, as with two versions of one file"}
		case best.toBroken != "":
			x.Because = []string{"both files show damage"}
		case !e.intact(best.from, best.to):
			x.Because = []string{"the other file does not pass the check of this format"}
		case !best.ordered:
			x.Because = []string{"the parts are in another order"}
		default:
			x.Because = []string{"too little of the file is in both"}
		}
	}
	if to >= 0 {
		slices.SortStableFunc(best.segments, func(a, b Segment) int { return cmp.Compare(b.Bytes, a.Bytes) })
		if n := len(best.segments); n > mostSegments {
			best.segments = best.segments[:mostSegments]
			r.Limits = append(r.Limits, "only the "+strconv.Itoa(mostSegments)+" longest of "+strconv.Itoa(n)+" equal ranges are listed")
		}
		slices.SortFunc(best.segments, func(a, b Segment) int { return cmp.Compare(a.At, b.At) })
		r.Segments = best.segments
	}
	if siblings > 0 {
		r.Limits = append(r.Limits, strconv.Itoa(siblings)+" other damaged files share parts with it")
	}
	r.Reading = x
	if e.out.Summary.Readings == nil {
		e.out.Summary.Readings = map[Strength]int{}
	}
	e.out.Summary.Readings[x.Strength]++
	e.relate(r, best.from, to)
}

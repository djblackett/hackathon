package relate

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
)

// PicturesVersion names the rules for pictures that look alike.
const PicturesVersion = "looks-2"

const (
	SamePixels Type = "same-pixels" // every decoded pixel at full size is equal
	LooksLike  Type = "looks-like"  // equal as far as reduced pictures show it
	ShowsPart  Type = "shows-part-of"
)

var pictureLimits = map[Type]string{
	SamePixels: "Equal pixels were compared as this program decodes them, in the stored position, without colour profiles, metadata and later frames. That does not say which file is the original, and the files themselves differ.",
	LooksLike:  "Only reduced pictures were compared. That is no proof that the originals are equal, and does not say which came first. Photographs taken from one spot without moving can look the same as copies.",
	ShowsPart:  "One picture fits into the other. It may have been cut out of it, or the larger one may have been put together around it.",
}

// Notes of a group with equal pixels that others have to act on.
const (
	NoteTurned = "the files state different orientations, so programs may show them turned"
	NotePlain  = "the picture is so small or plain that equal pixels can be chance"
)

// Sight gives access to the pictures behind File.Picture while they are
// compared. The engine opens nothing itself. Files are named by their place in
// the list that it was given.
type Sight interface {
	// Raster returns the small picture of a file, or nil.
	Raster(file int) *Raster
	// Fetch says which rasters are needed next.
	Fetch(files []int)
	// Detail returns a view of a picture in w×h cells, or nil.
	Detail(file int, v View, w, h int) *Plane
	// Each calls do for 0 to n-1, several at once, and returns for how many a
	// limit came first. It skips the last ones.
	Each(n int, do func(k int)) (skipped int)
}

const (
	mostTried    = 24    // rasters compared with one picture
	mostScanned  = 20000 // entries of the index looked at for one picture
	mostHits     = 256   // of them that are near enough to choose from
	mostRounds   = 12
	mostCloseups = 4    // for one picture in one round
	closeupSide  = 1024 // longer side of the views in a closer look
	fetchAtOnce  = 512
	sameTile     = 1.3 // a tile of the raster that differs more is changed
	readableSide = 1000
	mostOthers   = 3  // relations of one picture, other than being a copy
	mostTotal    = 12 // closer looks at one picture in all
)

// PictureGroup is a set of pictures that seem to be one. With "pixels" they
// are equal at full size. With "look" each was compared with the first, which
// is the one with the most pixels and not claimed to be the original.
type PictureGroup struct {
	ID       string          `json:"id"`
	Same     string          `json:"same"` // pixels or look
	Files    []string        `json:"files"`
	Strength Strength        `json:"strength"`
	Evidence Evidence        `json:"evidence"`
	Reading  *Reading        `json:"reading,omitempty"`
	Members  []PictureMember `json:"members,omitempty"` // all but the first, of a group by look
	Notes    []string        `json:"notes,omitempty"`
}

// PictureMember tells how one picture of a group differs from the first.
type PictureMember struct {
	File    string         `json:"file"`
	Overlap PictureOverlap `json:"overlap"`
	Notes   []string       `json:"notes,omitempty"`
}

// PictureOverlap measures what two pictures have in common.
type PictureOverlap struct {
	From [2]int `json:"from"` // width and height, as shown
	To   [2]int `json:"to"`
	// At is the longer side of the reduced pictures that were compared.
	At int `json:"comparedAt"`
	// Changes name what was allowed for, such as resized or mirrored.
	Changes []string `json:"changes,omitempty"`
	// Differs is the share of the picture that differs, and Where a box around
	// all of it: left, top, right, bottom, as shares of "to".
	Differs float64     `json:"differs"`
	Where   *[4]float64 `json:"where,omitempty"`
	// Part is the place of "from" in "to", and Seen the share of a damaged
	// picture that could be read.
	Part *[4]float64 `json:"part,omitempty"`
	Seen float64     `json:"seen,omitempty"`
}

// PictureSummary counts pictures by content.
type PictureSummary struct {
	Pictures int             `json:"pictures"`
	Outcomes map[Outcome]int `json:"outcomes"`
	Plain    int             `json:"plain"` // too little in them to compare by look
	Pixels   int             `json:"samePixels"`
	Looks    int             `json:"sameLook"`
	Rasters  int             `json:"rastersCompared"`
	Closeups int             `json:"closerLooks"`
	// Crowded counts pictures with more counterparts than were tried, Skipped
	// those that a limit left out, Unread those that could not be read again.
	Crowded int `json:"crowded,omitempty"`
	Skipped int `json:"skipped,omitempty"`
	Unread  int `json:"unread,omitempty"`
	// Further counts relations that are not listed, because the picture has
	// closer counterparts that are.
	Further int `json:"further,omitempty"`
}

// shown is a picture that stands for all contents with the same pixels.
type shown struct {
	c, file int
	p       *Picture
	group   string // of equal pixels
}

type gallery struct {
	e   *engine
	s   *PictureSummary
	all []shown // undamaged ones first, and then the largest
	// member tells which of them a picture was found to be a copy of, or -1.
	member []int
	own    map[int]likePair // the comparison that made a picture a member
	index  lookIndex
	tried  map[[2]int]bool
	looked map[int]int
	others map[int][]opinion     // what else was found about a picture
	groups map[int]*PictureGroup // by the first
	order  []int
	skip   map[int]bool // pictures that a limit left out
	crowd  map[int]bool
	// rasters counts comparisons, which run in parallel.
	rasters atomic.Int64
}

func (e *engine) pictures() {
	if e.opt.Sight == nil {
		return
	}
	g := &gallery{e: e, own: map[int]likePair{}, tried: map[[2]int]bool{}, looked: map[int]int{}, others: map[int][]opinion{}, groups: map[int]*PictureGroup{}, skip: map[int]bool{}, crowd: map[int]bool{}}
	e.out.Summary.Pictures = &PictureSummary{Outcomes: map[Outcome]int{}}
	g.s = e.out.Summary.Pictures
	e.out.Limits = maps.Clone(e.out.Limits)
	maps.Copy(e.out.Limits, pictureLimits)
	g.collect()
	g.looks()
	g.doubt()
	g.damaged()
	if e.opt.Crops {
		g.places()
	}
	g.report()
	for _, r := range g.order {
		x := g.groups[r]
		x.ID = "looks-" + strconv.Itoa(len(e.out.Pictures)+1)
		e.out.Pictures = append(e.out.Pictures, *x)
		g.s.Looks++
		g.count(x.Reading)
	}
	g.s.Rasters += int(g.rasters.Load())
	g.s.Crowded, g.s.Skipped = len(g.crowd), len(g.skip)
}

func (g *gallery) count(r *Reading) {
	if r == nil {
		return
	}
	if g.e.out.Summary.Readings == nil {
		g.e.out.Summary.Readings = map[Strength]int{}
	}
	g.e.out.Summary.Readings[r.Strength]++
}

// collect groups contents whose pixels are equal. That is the only relation of
// pictures that holds along a chain.
func (g *gallery) collect() {
	e := g.e
	at := map[string]int{}
	var equal [][]int
	for c := range e.contents {
		var p *Picture
		file := 0
		for _, i := range e.contents[c].files {
			if p = e.files[i].Picture; p != nil {
				file = i
				break
			}
		}
		if p == nil || p.Outcome == Plain {
			continue
		}
		g.s.Pictures++
		g.s.Outcomes[p.Outcome]++
		if p.Outcome == Whole && p.Looks == nil {
			g.s.Plain++
		}
		// Later frames were not decoded, so nothing is claimed about them.
		if p.Pixels != "" && p.Frames <= 1 {
			if k, ok := at[p.Pixels]; ok {
				equal[k] = append(equal[k], c)
				continue
			}
			at[p.Pixels] = len(equal)
			equal = append(equal, []int{c})
		} else {
			equal = append(equal, []int{c})
		}
		g.all = append(g.all, shown{c: c, file: file, p: p})
	}
	for k, cs := range equal {
		if len(cs) > 1 {
			g.all[k].group = g.pixels(cs)
		}
	}
	slices.SortStableFunc(g.all, func(a, b shown) int {
		if (a.p.Outcome == Whole) != (b.p.Outcome == Whole) {
			return map[bool]int{true: -1, false: 1}[a.p.Outcome == Whole]
		}
		return cmp.Or(cmp.Compare(b.p.Width*b.p.Height, a.p.Width*a.p.Height), cmp.Compare(e.files[a.file].Path, e.files[b.file].Path))
	})
	g.member = make([]int, len(g.all))
	for i := range g.member {
		g.member[i] = -1
	}
}

func (g *gallery) picture(c int) *Picture {
	for _, i := range g.e.contents[c].files {
		if p := g.e.files[i].Picture; p != nil {
			return p
		}
	}
	return nil
}

func (g *gallery) pixels(cs []int) string {
	e := g.e
	p := g.picture(cs[0])
	x := PictureGroup{ID: "pixels-" + strconv.Itoa(g.s.Pixels+1), Same: "pixels", Strength: Proven}
	x.Evidence = Evidence{What: "all " + strconv.Itoa(p.Width*p.Height) + " decoded pixels are equal, at full size", Origin: Compared, At: "the whole picture", By: p.Scheme, Check: "sha-256 of the pixels"}
	profiles, turns := map[string]bool{}, map[int]bool{}
	for _, c := range cs {
		x.Files = append(x.Files, e.first(c))
		q := g.picture(c)
		profiles[q.Profile] = true
		turns[max(1, q.Turned)] = true
	}
	if len(profiles) > 1 {
		x.Notes = append(x.Notes, "the files do not state the same colour profile or gamma, so programs may show the same pixels in different colours")
	}
	if len(turns) > 1 {
		x.Notes = append(x.Notes, NoteTurned)
	}
	if p.Looks == nil {
		x.Notes = append(x.Notes, NotePlain)
	}
	g.s.Pixels++
	e.out.Pictures = append(e.out.Pictures, x)
	return x.ID
}

// ---- finding pictures that look alike

// lookIndex finds hashes that differ in few bits. A hash is cut into four
// parts. Of two hashes that differ in up to seven bits, one part differs in at
// most one.
type lookIndex struct {
	p, d [4][][]int32
	size int // slots
}

// scratch is what one search needs. Searches run in parallel.
type scratch struct {
	seen []int32 // by slot: the last search that met it
	turn int32
}

var scratches = sync.Pool{New: func() any { return &scratch{} }}

type near struct {
	slot, far int
	turn      Turn
}

func (x *lookIndex) add(slot int, l Look) {
	if x.p[0] == nil {
		for k := range 4 {
			x.p[k], x.d[k] = make([][]int32, 1<<16), make([][]int32, 1<<16)
		}
	}
	for k := range 4 {
		a, b := uint16(l.P>>(16*k)), uint16(l.D>>(16*k))
		x.p[k][a] = append(x.p[k][a], int32(slot))
		x.d[k][b] = append(x.d[k][b], int32(slot))
	}
	x.size = max(x.size, slot+1)
}

// alike says whether two hashes are near enough to compare the pictures.
func (a Look) alike(b Look) (far int, ok bool) {
	p, d := a.far(b)
	return p + d, p <= 10 && d <= 16 || p <= 20 && d <= 8
}

// nearest finds the position in which a picture is nearest to another.
func nearest(looks *[8]Look, to Look) (n near, ok bool) {
	for t, l := range looks {
		if far, near := l.alike(to); near && (!ok || far < n.far) {
			n.far, n.turn, ok = far, Turn(t+1), true
		}
	}
	return n, ok
}

// find returns the nearest slots in any position. crowded tells that some were
// not looked at.
func (x *lookIndex) find(looks *[8]Look, of func(slot int) Look) (out []near, crowded bool) {
	if x.p[0] == nil {
		return nil, false
	}
	z := scratches.Get().(*scratch)
	defer scratches.Put(z)
	if len(z.seen) < x.size || z.turn > 1<<30 {
		z.seen, z.turn = make([]int32, x.size+x.size/4), 0
	}
	left := mostScanned
	at := map[int]int{}
	for t, l := range looks {
		z.turn++
		for k := range 4 {
			for side, table := range [2][][]int32{x.p[k], x.d[k]} {
				h := l.P
				if side == 1 {
					h = l.D
				}
				key := uint16(h >> (16 * k))
				for flip := -1; flip < 16; flip++ {
					q := key
					if flip >= 0 {
						q ^= 1 << flip
					}
					for _, slot := range table[q] {
						if left--; left < 0 || len(out) == mostHits {
							crowded = true
							break
						}
						if z.seen[slot] == z.turn {
							continue
						}
						z.seen[slot] = z.turn
						far, ok := l.alike(of(int(slot)))
						if !ok {
							continue
						}
						n := near{int(slot), far, Turn(t + 1)}
						if i, met := at[int(slot)]; !met {
							at[int(slot)] = len(out)
							out = append(out, n)
						} else if far < out[i].far {
							out[i] = n
						}
					}
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b near) int {
		return cmp.Or(cmp.Compare(a.far, b.far), cmp.Compare(a.slot, b.slot))
	})
	if len(out) > mostTried {
		out, crowded = out[:mostTried], true
	}
	return out, crowded
}

// framed says whether two sizes are those of one picture, allowing for a
// rounded pixel in the smaller one.
func framed(w, h, ww, wh int) bool {
	x, y := float64(w)*float64(wh), float64(ww)*float64(h)
	least := float64(min(w, h, ww, wh))
	return max(x, y) <= min(x, y)*(1.012+1.2/least)
}

func (s *shown) size(t Turn) (w, h int) {
	if t >= 5 {
		return s.p.Height, s.p.Width
	}
	return s.p.Width, s.p.Height
}

// likePair is a picture with one that it may be a copy of.
type likePair struct {
	a, b   int // slots; b is turned by turn to look like a
	turn   Turn
	view   View // of a, that b shows
	part   View // of b, that is compared
	coarse tint
	close  closeup
	most   int // longer side of a closer look, if less than closeupSide
	at     int
	loose  bool
}

func (g *gallery) raster(slot int) *Raster { return g.e.opt.Sight.Raster(g.all[slot].file) }

// sideFor is the size at which two pictures of these sizes both have detail.
// Half of the raster is enough to choose what to look at closely.
func sideFor(sizes ...int) int {
	side := RasterSide / 2
	for side > 32 && side > slices.Min(sizes) {
		side /= 2
	}
	return side
}

func everything(int) bool { return true }

var whole = View{Right: 1, Bottom: 1}

// span is how many pixels lie between two shares of a side.
func span(from, to float64, side int) int { return max(1, int((to-from)*float64(side)+.5)) }

// glance compares two rasters and says whether a closer look is worthwhile.
func (g *gallery) glance(a, b int, t Turn) (_ tint, seen, ok bool) {
	w, h := g.all[a].size(1)
	ww, wh := g.all[b].size(t)
	if !framed(w, h, ww, wh) {
		return tint{}, true, false
	}
	ra, rb := g.raster(a), g.raster(b)
	if ra == nil || rb == nil {
		return tint{}, false, false
	}
	g.rasters.Add(1)
	l := compareLooks(ra, rb.turned(t), sideFor(w, h, ww, wh), everything)
	return l.tint, true, l.plausible()
}

// without drops the last pictures of a block, which a limit left out.
func (g *gallery) without(block []int, left int) []int {
	for _, i := range block[len(block)-left:] {
		g.skip[i] = true
	}
	return block[:len(block)-left]
}

func pairOf(n near, b int, l tint) likePair {
	return likePair{a: n.slot, b: b, turn: n.turn, view: whole, part: View{Right: 1, Bottom: 1, Turn: n.turn}, coarse: l}
}

// plausible is met by copies, and by pictures that differ in some places only.
func (l *resemblance) plausible() bool {
	changed := 0
	var rest []float32
	for _, d := range l.off {
		if d >= sameTile {
			changed++
		} else if d >= 0 {
			rest = append(rest, d)
		}
	}
	if changed*100 > 45*l.known || len(rest) == 0 {
		return false
	}
	slices.Sort(rest)
	return rest[len(rest)/2] <= .3
}

// closer decodes both pictures again and compares them at a larger size.
func (g *gallery) closer(x *likePair) {
	b := &g.all[x.b]
	a := &g.all[x.a]
	w, h := b.size(x.turn)
	aw, ah := a.size(1)
	w, h = span(x.part.Left, x.part.Right, w), span(x.part.Top, x.part.Bottom, h)
	w, h = min(w, span(x.view.Left, x.view.Right, aw)), min(h, span(x.view.Top, x.view.Bottom, ah))
	most := closeupSide
	if x.most > 0 {
		most = x.most
	}
	if long := max(w, h); long > most {
		w, h = max(1, (w*most+long/2)/long), max(1, (h*most+long/2)/long)
	}
	if x.at = max(w, h); min(w, h) < closeTile {
		return
	}
	pa := g.e.opt.Sight.Detail(a.file, x.view, w, h)
	if pa == nil {
		return
	}
	pb := g.e.opt.Sight.Detail(b.file, x.part, w, h)
	if pb == nil {
		return
	}
	x.close = compareCloseup(pa, pb, x.loose)
}

// looks finds copies in rounds. In each, a picture either has no counterpart
// among those before it and becomes one that others are compared with, or it is
// looked at closely beside its counterparts. If that finds no copy, it takes
// part in the next round.
func (g *gallery) looks() {
	of := func(slot int) Look { return g.all[slot].p.Looks[0] }
	var waiting []int
	for i := range g.all {
		if g.all[i].p.Looks != nil && g.all[i].p.Outcome == Whole {
			waiting = append(waiting, i)
		}
	}
	for round := 0; len(waiting) > 0; round++ {
		if round == mostRounds {
			for _, i := range waiting {
				g.crowd[i] = true
				g.index.add(i, of(i))
			}
			return
		}
		var pairs []likePair
		var again []int
		for start := 0; start < len(waiting); start += fetchAtOnce {
			block := waiting[start:min(start+fetchAtOnce, len(waiting))]
			// Pictures of this block can match each other too, and hashes
			// decide which rasters are needed.
			found, within := make([][]near, len(block)), make([][]near, len(block))
			crowded := make([]bool, len(block))
			if g.e.stopped(0) {
				return
			}
			left := g.e.opt.Sight.Each(len(block), func(k int) {
				i := block[k]
				found[k], crowded[k] = g.index.find(g.all[i].p.Looks, of)
				for _, j := range block[:k] {
					if n, ok := nearest(g.all[i].p.Looks, of(j)); ok {
						n.slot = j
						within[k] = append(within[k], n)
					}
				}
				slices.SortStableFunc(within[k], func(a, b near) int { return cmp.Compare(a.far, b.far) })
			})
			block = g.without(block, left)
			need := map[int]bool{}
			for k, i := range block {
				if crowded[k] {
					g.crowd[i] = true
				}
				for _, n := range slices.Concat(found[k], within[k]) {
					need[g.all[i].file], need[g.all[n.slot].file] = true, true
				}
			}
			g.e.opt.Sight.Fetch(slices.Sorted(maps.Keys(need)))
			fresh := map[int]bool{}
			glances := make([][]likePair, len(block))
			missing := make([]int, len(block))
			left = g.e.opt.Sight.Each(len(block), func(k int) {
				i := block[k]
				most := min(mostCloseups, mostTotal-g.looked[i])
				for _, n := range found[k] {
					if g.tried[[2]int{n.slot, i}] {
						continue
					}
					if len(glances[k]) > most {
						break // one more than is used, to know that there are more
					}
					l, seen, ok := g.glance(n.slot, i, n.turn)
					if !seen {
						missing[k]++
					}
					if ok {
						glances[k] = append(glances[k], pairOf(n, i, l))
					}
				}
			})
			block = g.without(block, left)
			for k, i := range block {
				g.s.Unread += missing[k]
				within[k] = slices.DeleteFunc(within[k], func(n near) bool { return !fresh[n.slot] })
				if len(within[k]) > mostTried {
					within[k], g.crowd[i] = within[k][:mostTried], true
				}
				mine, most := glances[k], min(mostCloseups, mostTotal-g.looked[i])
				for _, n := range within[k] {
					if len(mine) > most {
						break
					}
					if !g.tried[[2]int{n.slot, i}] {
						l, seen, ok := g.glance(n.slot, i, n.turn)
						if !seen {
							g.s.Unread++
						}
						if ok {
							mine = append(mine, pairOf(n, i, l))
						}
					}
				}
				if len(mine) > most {
					// The rest is for the next round, unless this was the last.
					mine = mine[:most]
					if g.looked[i]+most == mostTotal {
						g.crowd[i] = true
					}
				}
				g.looked[i] += len(mine)
				if len(mine) == 0 {
					fresh[i] = true
					continue
				}
				pairs = append(pairs, mine...)
				again = append(again, i)
			}
			for _, i := range block {
				if fresh[i] {
					g.index.add(i, of(i))
				}
			}
		}
		waiting = g.settle(pairs, again)
	}
}

// settle looks closely at pairs and returns the pictures without an original.
func (g *gallery) settle(pairs []likePair, of []int) (rest []int) {
	skipped := g.e.opt.Sight.Each(len(pairs), func(k int) { g.closer(&pairs[k]) })
	g.s.Closeups += len(pairs) - skipped
	for _, x := range pairs[len(pairs)-skipped:] {
		g.skip[x.b] = true
	}
	byPicture := map[int][]likePair{}
	for _, x := range pairs[:len(pairs)-skipped] {
		g.tried[[2]int{x.a, x.b}] = true
		byPicture[x.b] = append(byPicture[x.b], x)
	}
	for _, i := range of {
		if g.skip[i] {
			continue
		}
		var copies, others []opinion
		for _, x := range byPicture[i] {
			switch v := g.judge(&x); {
			case v.copy:
				copies = append(copies, v)
			case v.what != "":
				others = append(others, v)
			}
		}
		g.others[i] = append(g.others[i], others...)
		switch len(copies) {
		case 0:
			rest = append(rest, i)
		case 1:
			g.join(copies[0])
		default:
			g.undecided(copies)
		}
	}
	return rest
}

// opinion is what a closer look says about a pair.
type opinion struct {
	x       likePair
	copy    bool // the picture is one with the other, as far as can be seen
	what    string
	sure    Strength
	because []string
	notes   []string
}

const (
	// Two exposures have noise of the same strength that is not the same noise.
	noiseApart = .25
	noiseEven  = .6
	leastNoisy = 12
	// otherHue is by how much the colour of copies never differs.
	otherHue = 16
	// otherTone is the mean change of brightness that is mentioned.
	otherTone = 6
	// mostOfPage is the share of tiles with detail that differs in two versions
	// of a page or two copies of a form. Other forms on the same grid differ in
	// more than .4 of them.
	mostOfPage = .36
)

func percent(f float64) string { return strconv.Itoa(int(100*f+.5)) + " %" }

// judge reads a comparison. A reading is never more than possible.
func (g *gallery) judge(x *likePair) opinion {
	a, b, c := g.all[x.a].p, g.all[x.b].p, &x.close
	v := opinion{x: *x, sure: Possible}
	// A small copy of a page may not look like one by itself.
	page, drawn := a.Page || b.Page, a.Drawn && b.Drawn
	if !c.ok {
		if x.at >= closeTile {
			g.s.Unread++
		}
		v.what, v.sure = "unclear", Insufficient
		v.because = []string{"the pictures look the same when they are small, and were not compared more closely"}
		return v
	}
	tiles := len(c.changed)
	share := float64(c.total) / float64(tiles)
	apart := !drawn && c.noisy >= leastNoisy && c.alike < noiseApart && c.even > noiseEven
	at := strconv.Itoa(x.at) + " pixels"
	switch {
	case c.total == 0 && !x.coarse.grey[0] && !x.coarse.grey[1] && x.coarse.hue > otherHue:
		v.what, v.sure = "variant", Insufficient
		v.because = []string{"the shapes are the same and the colours are not"}
	case apart && share <= .5:
		// Copies saved with little quality lose their noise and look like this too.
		v.what, v.sure = "separate-shots", Insufficient
		v.because = []string{"both have fine noise of about the same strength, and it is not the same noise, as in two exposures of one scene; a copy that lost its fine structure can look like that too"}
	case c.total == 0 && page:
		v.copy, v.what = true, "same-page"
		v.because = []string{"no difference can be seen at " + at + ", but another revision of the document can have the same page, or one that differs in too small a detail"}
		aw, ah := g.all[x.a].size(1)
		bw, bh := g.all[x.b].size(1)
		if x.at < max(readableSide, min(max(aw, ah), max(bw, bh))) {
			v.notes = append(v.notes, "at "+at+" a changed word or number may not be visible, so this does not say which revision it shows")
		}
	case c.total == 0:
		v.copy, v.what = true, "saved-again"
		if c.noisy >= leastNoisy && c.alike >= .6 {
			v.because = []string{"no part differs at " + at + ", and the finest structure is the same, as in one exposure"}
		} else {
			v.because = []string{"no part differs at " + at + ", but too little fine structure is left to rule out a second picture of an unmoved scene"}
		}
	case (page || drawn) && float64(c.busyChanged) > mostOfPage*float64(c.busy):
		// Pages of one kind have their lines and margins in common.
	case float64(c.busyChanged) > .6*float64(c.busy):
		// Most of what there is to see differs.
	case page || drawn:
		// A copy at half the size can lose thin lines and small letters.
		v.what, v.sure = "same-layout", Insufficient
		v.because = []string{percent(share) + " of the picture differs and the rest is the same, as in two versions of one page, one form filled in twice, two views of one program, or a copy that lost small details"}
	case share <= .35:
		v.what, v.sure = "changed", Insufficient
		// Few colours, and light or dark places that a change of tone cut off,
		// differ in spots without any edit.
		spoiled := a.Format == "gif" || b.Format == "gif" || x.coarse.tone > otherTone
		box, filled := c.place()
		if !spoiled && c.noisy >= leastNoisy && c.alike >= .8 && filled >= .4 && (box[2]-box[0])*(box[3]-box[1]) <= .4 {
			v.what = "one-place"
			v.because = []string{"one place differs, and the finest structure of the rest is the same, as in one exposure", "the place may have been edited, or something moved in front of a camera that did not; that cannot be told apart"}
			break
		}
		v.because = []string{"some places differ and the rest is the same; one may be edited, or both may show one scene at two times"}
	}
	return v
}

func (g *gallery) overlap(x *likePair) PictureOverlap {
	a, b := &g.all[x.a], &g.all[x.b]
	o := PictureOverlap{At: x.at}
	o.To[0], o.To[1] = a.size(1)
	o.From[0], o.From[1] = b.size(1)
	w, h := b.size(x.turn)
	if x.view == whole && [2]int{w, h} != o.To {
		o.Changes = append(o.Changes, "resized")
	}
	if name := map[Turn]string{2: "mirrored", 3: "turned by 180 degrees", 4: "mirrored", 5: "mirrored and turned", 6: "turned by 90 degrees", 7: "mirrored and turned", 8: "turned by 90 degrees"}[x.turn]; name != "" {
		o.Changes = append(o.Changes, name)
	}
	if x.coarse.tone > otherTone {
		o.Changes = append(o.Changes, "other brightness or contrast")
	}
	if x.coarse.grey[0] != x.coarse.grey[1] {
		o.Changes = append(o.Changes, "colour in one only")
	}
	if n := len(x.close.changed); n > 0 && x.close.total > 0 {
		o.Differs = float64(x.close.total) / float64(n)
		box, _ := x.close.place()
		v := x.view
		o.Where = &[4]float64{v.Left + box[0]*(v.Right-v.Left), v.Top + box[1]*(v.Bottom-v.Top), v.Left + box[2]*(v.Right-v.Left), v.Top + box[3]*(v.Bottom-v.Top)}
	}
	return o
}

// join puts a picture into the group of the one that it was compared with.
func (g *gallery) join(v opinion) {
	a, b := &g.all[v.x.a], &g.all[v.x.b]
	x := g.groups[v.x.a]
	if x == nil {
		x = &PictureGroup{Same: "look", Files: []string{g.e.first(a.c)}, Strength: Possible, Reading: &Reading{What: v.what, Strength: Possible}}
		x.Evidence = Evidence{What: "no part differs in reduced pictures, each compared with the first", Origin: Compared, At: "the whole picture", By: PicturesVersion, Check: "brightness of cells, after a common change of tone"}
		if v.what == "same-page" {
			x.Reading.Because = []string{"nothing differs that can be seen, but that does not say which revision of a document a page belongs to"}
		} else {
			x.Reading.Because = []string{"they look like one picture that was saved again, but a second photograph from the same spot can look like that too"}
		}
		if a.group != "" {
			x.Notes = append(x.Notes, "the first stands for all of "+a.group)
		}
		g.groups[v.x.a] = x
		g.order = append(g.order, v.x.a)
	}
	m := PictureMember{File: g.e.first(b.c), Overlap: g.overlap(&v.x), Notes: v.notes}
	if v.what == "saved-again" {
		m.Notes = append(m.Notes, v.because...)
	}
	if b.group != "" {
		m.Notes = append(m.Notes, "it stands for all of "+b.group)
	}
	x.Files = append(x.Files, m.File)
	x.Members = append(x.Members, m)
	g.member[v.x.b], g.own[v.x.b] = v.x.a, v.x
}

// undecided is told when several pictures that differ from one another fit
// equally well.
func (g *gallery) undecided(vs []opinion) {
	b := &g.all[vs[0].x.b]
	slices.SortStableFunc(vs, func(p, q opinion) int { return cmp.Compare(p.x.a, q.x.a) })
	r := g.relation(&vs[0])
	r.Strength, r.Fits = Insufficient, len(vs)
	for _, v := range vs[:min(len(vs), mostCandidates)] {
		r.Candidates = append(r.Candidates, g.e.first(g.all[v.x.a].c))
	}
	r.Reading = &Reading{What: "unclear", Strength: Insufficient, Because: []string{"it looks like each of several pictures that are not the same, and what tells them apart is not visible in it"}}
	r.Picture.Changes, r.Picture.Differs, r.Picture.Where = nil, 0, nil
	g.count(r.Reading)
	g.e.relate(r, b.c, -1)
	g.member[vs[0].x.b] = vs[0].x.a
}

func (g *gallery) relation(v *opinion) Relation {
	o := g.overlap(&v.x)
	return Relation{Type: LooksLike, Strength: v.sure, Undirected: true, Picture: &o, Limits: v.notes,
		Evidence: []Evidence{{What: "reduced pictures of " + strconv.Itoa(o.At) + " pixels agree in " + percent(1-o.Differs) + " of their area", Origin: Compared, At: "the whole picture", By: PicturesVersion, Check: "brightness of cells, after a common change of tone"}},
		Reading:  &Reading{What: v.what, Strength: v.sure, Because: v.because}}
}

// report lists what else was found about pictures that are no copies.
func (g *gallery) report() {
	for i := range g.all {
		if g.member[i] >= 0 {
			continue // its group says more
		}
		vs := g.others[i]
		slices.SortStableFunc(vs, func(a, b opinion) int {
			return cmp.Or(cmp.Compare(weight(a.sure), weight(b.sure)), cmp.Compare(a.x.close.total, b.x.close.total), cmp.Compare(a.x.a, b.x.a))
		})
		for k, v := range vs {
			if k == mostOthers {
				g.s.Further += len(vs) - k
				break
			}
			r := g.relation(&v)
			g.count(r.Reading)
			g.e.relate(r, g.all[i].c, g.all[v.x.a].c)
		}
	}
}

func weight(s Strength) int {
	return slices.Index([]Strength{Proven, Likely, Possible, Insufficient}, s)
}

// ---- small copies of several pictures

// doubt looks again at pictures that were found to be copies. The one that a
// picture was compared with may have a near twin, such as another revision of
// a page, and a small copy fits both.
func (g *gallery) doubt() {
	twins := map[int][]opinion{} // by picture: others that differ from it in a few places
	for i, vs := range g.others {
		if g.member[i] >= 0 {
			continue
		}
		for _, v := range vs {
			if v.x.close.ok {
				twins[v.x.a] = append(twins[v.x.a], v)
				v.x.a, v.x.b, v.x.turn = i, v.x.a, back(v.x.turn)
				twins[i] = append(twins[i], v)
			}
		}
	}
	var pairs []likePair
	for i, a := range g.member {
		if a < 0 {
			continue
		}
		own := g.own[i]
		n := 0
		slices.SortStableFunc(twins[a], func(p, q opinion) int {
			return cmp.Or(cmp.Compare(p.x.close.total, q.x.close.total), cmp.Compare(p.x.b, q.x.b))
		})
		for _, v := range twins[a] {
			// What tells the two apart is visible at the size where they were
			// compared, so a copy of that size was told apart already.
			if own.at >= v.x.at {
				continue
			}
			if n++; n > mostCloseups {
				g.crowd[i] = true
				break
			}
			t := after(own.turn, back(v.x.turn))
			pairs = append(pairs, likePair{a: v.x.b, b: i, turn: t, view: whole, part: View{Right: 1, Bottom: 1, Turn: t}})
		}
	}
	skipped := g.e.opt.Sight.Each(len(pairs), func(k int) { g.closer(&pairs[k]) })
	g.s.Closeups += len(pairs) - skipped
	fits := map[int][]opinion{}
	for k := range pairs {
		x := &pairs[k]
		if k >= len(pairs)-skipped {
			g.skip[x.b] = true
		} else if v := g.judge(x); v.copy {
			fits[x.b] = append(fits[x.b], v)
		}
	}
	for _, i := range slices.Sorted(maps.Keys(fits)) {
		g.leave(i)
		g.undecided(append(fits[i], opinion{x: g.own[i]}))
	}
	g.order = slices.DeleteFunc(g.order, func(a int) bool { return len(g.groups[a].Members) == 0 })
}

// leave takes a picture out of its group.
func (g *gallery) leave(i int) {
	x, id := g.groups[g.member[i]], g.e.first(g.all[i].c)
	x.Files = slices.DeleteFunc(x.Files, func(f string) bool { return f == id })
	x.Members = slices.DeleteFunc(x.Members, func(m PictureMember) bool { return m.File == id })
}

// after is the position that comes from turning by t and then by u.
func after(t, u Turn) Turn {
	mark := []uint8{0, 1, 2, 3}
	want := turnedSquare(turnedSquare(mark, 2, t), 2, u)
	for v := Turn(1); v <= 8; v++ {
		if slices.Equal(turnedSquare(mark, 2, v), want) {
			return v
		}
	}
	return 1
}

// back undoes a turn.
func back(t Turn) Turn {
	switch t {
	case 6:
		return 8
	case 8:
		return 6
	}
	return max(1, t)
}

// upright picks who stands for a group where only one position is compared:
// the first picture, and for each other position the first copy in it.
func (g *gallery) upright() []bool {
	out := make([]bool, len(g.all))
	type side struct {
		group int
		turn  Turn
	}
	met := map[side]bool{}
	for i, a := range g.member {
		if a < 0 {
			out[i] = true
		} else if x, ok := g.own[i]; ok && x.turn > 1 && !met[side{a, x.turn}] {
			met[side{a, x.turn}], out[i] = true, true
		}
	}
	return out
}

// group is the picture that stands for this one.
func (g *gallery) group(i int) int {
	if a := g.member[i]; a >= 0 {
		return a
	}
	return i
}

// ---- damaged pictures

const (
	leastKnown = .25 // of the height
	// leastAlike of the height has to be the same if what follows differs.
	leastAlike = .4
	// coarser is by how much the first scan of a progressive file is smaller.
	coarser = 8
)

// damaged compares what could be read of a damaged picture with undamaged
// ones. A decoder that lost its place gives wrong rows from there on, without
// saying so. So the rows from the top are compared as far as they are equal.
// Of a file that is stored in passes, all rows may be there and not be sharp.
func (g *gallery) damaged() {
	var broken []int
	for i := range g.all {
		if p := g.all[i].p; p.Outcome == Partly && len(p.Strips) > 0 && p.Turned <= 1 {
			broken = append(broken, i)
		}
	}
	if len(broken) == 0 {
		return
	}
	upright := g.upright()
	var strips [3]lookIndex
	of := func(k int) func(int) Look { return func(slot int) Look { return g.all[slot].p.Strips[k] } }
	for i := range g.all {
		if p := g.all[i].p; p.Outcome == Whole && upright[i] && p.Turned <= 1 {
			for k := range p.Strips {
				if p.Strips[k] != (Look{}) {
					strips[k].add(i, p.Strips[k])
				}
			}
		}
	}
	var sharp, coarse []likePair
	for start := 0; start < len(broken); start += fetchAtOnce {
		block := broken[start:min(start+fetchAtOnce, len(broken))]
		found := make([][]near, len(block))
		need := map[int]bool{}
		for n, i := range block {
			met := map[int]bool{}
			p := g.all[i].p
			for k := len(p.Strips) - 1; k >= 0; k-- {
				if p.Strips[k] == (Look{}) {
					continue
				}
				list, crowded := strips[k].find(&[8]Look{p.Strips[k]}, of(k))
				if crowded {
					g.crowd[i] = true
				}
				for _, x := range list {
					w, h := g.all[x.slot].size(1)
					ww, wh := g.all[i].size(1)
					if x.turn == 1 && !met[x.slot] && framed(w, h, ww, wh) {
						met[x.slot] = true
						found[n] = append(found[n], x)
						need[g.all[i].file], need[g.all[x.slot].file] = true, true
					}
				}
			}
			if len(found[n]) > mostTried {
				found[n], g.crowd[i] = found[n][:mostTried], true
			}
		}
		g.e.opt.Sight.Fetch(slices.Sorted(maps.Keys(need)))
		for n, i := range block {
			clear, rough := 0, 0
			for _, x := range found[n] {
				ra, rb := g.raster(x.slot), g.raster(i)
				if ra == nil || rb == nil {
					g.s.Unread++
					continue
				}
				g.s.Rasters++
				w, h := g.all[x.slot].size(1)
				ww, wh := g.all[i].size(1)
				if rows := rowsAlike(ra, rb, sideFor(w, h, ww, wh), int(float64(g.all[i].p.Known[3])*tilesAcross+1e-6)); rows > 0 {
					if clear++; clear > mostCloseups {
						g.crowd[i] = true
						break
					}
					v := View{Right: 1, Bottom: float64(rows) / tilesAcross}
					part := v
					part.Turn = 1
					sharp = append(sharp, likePair{a: x.slot, b: i, turn: 1, view: v, part: part})
				}
				if g.all[i].p.Looks == nil {
					continue
				}
				// Every row is there, so it may be one that is not sharp.
				most := max(ww, wh) / coarser
				if l := compareLooks(ra, rb, sideFor(w/coarser, h/coarser, ww/coarser, wh/coarser), everything); slices.Max(l.off[:]) < sameTile && rough < mostCloseups {
					rough++
					coarse = append(coarse, likePair{a: x.slot, b: i, turn: 1, view: whole, part: View{Right: 1, Bottom: 1, Turn: 1}, coarse: l.tint, most: min(closeupSide, most)})
				}
			}
		}
	}
	done := g.broken(sharp, func(x *likePair) float64 {
		if seen := x.close.above() * x.view.Bottom; seen >= leastKnown {
			return seen
		}
		return 0
	})
	coarse = slices.DeleteFunc(coarse, func(x likePair) bool { return done[x.b] })
	g.broken(coarse, func(x *likePair) float64 {
		if x.close.total == 0 {
			return 1
		}
		return 0
	})
}

// rowsAlike is how many rows of tiles are the same from the top, or 0 when
// those are too few.
func rowsAlike(a, b *Raster, side, rows int) int {
	for rows >= leastKnown*tilesAcross {
		l := compareLooks(a, b, side, func(t int) bool { return t/tilesAcross < rows })
		first := slices.IndexFunc(l.off[:rows*tilesAcross], func(d float32) bool { return d >= sameTile })
		if first < 0 {
			return rows
		}
		// Wrong rows also spoil the common change of tone, so begin again
		// without the last ones rather than trust the first difference.
		rows = min(rows-1, max(first/tilesAcross, rows*3/4))
	}
	return 0
}

// broken looks closely at damaged pictures and tells which others they fit.
func (g *gallery) broken(pairs []likePair, alike func(*likePair) float64) (done map[int]bool) {
	skipped := g.e.opt.Sight.Each(len(pairs), func(k int) { g.closer(&pairs[k]) })
	g.s.Closeups += len(pairs) - skipped
	type fit struct {
		x    likePair
		seen float64
	}
	fits := map[int][]fit{}
	done = map[int]bool{}
	for k, x := range pairs {
		if k >= len(pairs)-skipped {
			g.skip[x.b] = true
		} else if x.close.ok {
			if seen := alike(&x); seen > 0 {
				fits[x.b] = append(fits[x.b], fit{x, seen})
			}
		}
	}
	for _, i := range slices.Sorted(maps.Keys(fits)) {
		if g.skip[i] {
			continue
		}
		xs := fits[i]
		slices.SortStableFunc(xs, func(a, b fit) int { return cmp.Or(cmp.Compare(b.seen, a.seen), cmp.Compare(a.x.a, b.x.a)) })
		met := map[int]bool{}
		xs = slices.DeleteFunc(xs, func(f fit) bool {
			again := met[g.group(f.x.a)] // copies of one picture are one answer
			met[g.group(f.x.a)] = true
			return again
		})
		// Those that fit clearly less far are not in question.
		xs = slices.DeleteFunc(xs, func(f fit) bool { return f.seen < xs[0].seen-1.5/tilesAcross })
		a, b, seen := g.all[xs[0].x.a].p, g.all[i].p, xs[0].seen
		known := float64(b.Known[3])
		page := a.Page || b.Page || a.Drawn && b.Drawn
		v := opinion{x: xs[0].x, what: "damaged-picture", sure: Possible}
		switch at := strconv.Itoa(v.x.at) + " pixels"; {
		case v.x.most > 0:
			v.because = []string{"only a coarse form of this damaged picture could be read, and at " + at + " nothing differs"}
			if page {
				v.sure = Insufficient
				v.because = append(v.because, "at that size another page can look the same")
			}
		case seen >= known-1.5/tilesAcross:
			v.because = []string{"the " + percent(seen) + " of the picture that could be read look the same; the rest was not seen, and may have been different"}
		default:
			v.because = []string{"the first " + percent(seen) + " of the picture look the same; what follows differs, as it does when a decoder goes on behind a damaged place"}
			if page || seen < leastAlike {
				v.sure = Insufficient
				v.because = append(v.because, "pages and pictures of one kind can begin in the same way")
			}
		}
		done[i] = true
		v.x.close.changed, v.x.close.total = nil, 0
		r := g.relation(&v)
		r.Undirected = false
		r.Picture.Seen = seen
		if v.x.most > 0 {
			r.Picture.Seen = 0
			r.Picture.Changes = append(r.Picture.Changes, "less sharp")
		}
		r.Evidence[0].At = "the part that could be read"
		to := g.all[v.x.a].c
		if len(xs) > 1 {
			to = -1
			r.Strength, r.Reading.Strength, r.Fits = Insufficient, Insufficient, len(xs)
			for _, x := range xs[:min(len(xs), mostCandidates)] {
				r.Candidates = append(r.Candidates, g.e.first(g.all[x.x.a].c))
			}
			r.Reading.Because = append(r.Reading.Because, "several pictures look like this as far as it could be read")
		}
		g.count(r.Reading)
		g.e.relate(r, g.all[i].c, to)
	}
	return done
}

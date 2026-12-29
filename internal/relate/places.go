package relate

import (
	"cmp"
	"math"
	"slices"
	"strconv"
)

// Finding a picture inside another. Places with detail are looked up by their
// description. Several that agree on one size and position suggest a place, and
// the pictures themselves decide.

const (
	mostPerKey   = 64   // places with one description; more say nothing
	leastVotes   = 4    // that agree on a position
	placeSlack   = .015 // of the longer side, between marks that agree
	mostVotes    = 200  // looked at for one pair
	mostPlaces   = 6    // pictures tried for one
	leastInside  = .93  // of the smaller picture has to lie in the larger one
	leastPart    = .02  // of the area of the larger picture
	sameFrame    = .985 // of both, and nothing was cut off
	placeSlots   = 1 << 24
	markBits     = 8
	mostVoteWork = 40000 // entries looked at for one picture
)

type vote struct{ mine, theirs *Mark }

// unit is the size of the detail behind a mark, against the longer side.
func (p *Picture) unit(m *Mark) float64 {
	return math.Pow(2, float64(m.Level)/2) / float64(min(512, max(p.Width, p.Height)))
}

// placing says where a picture lies in another: x' = scale·x + dx, in shares
// of the longer sides.
type placing struct {
	scale, dx, dy float64
	votes         int
}

func spotOf(m *Mark) (x, y float64) { return float64(m.X) / 65535, float64(m.Y) / 65535 }

// place finds the position that most votes agree on.
func place(p, q *Picture, votes []vote) (best placing) {
	type spot struct{ x, y, u, w, size float64 }
	at := make([]spot, len(votes))
	for i, v := range votes {
		x, y := spotOf(v.mine)
		u, w := spotOf(v.theirs)
		at[i] = spot{x, y, u, w, q.unit(v.theirs) / p.unit(v.mine)}
	}
	agree := func(o placing, v *spot) bool {
		slack := placeSlack * max(o.scale, .5)
		return math.Abs(o.scale*v.x+o.dx-v.u) < slack && math.Abs(o.scale*v.y+o.dy-v.w) < slack && v.size > .6*o.scale && v.size < 1.67*o.scale
	}
	// Each mark counts once, or a repeated detail would agree with itself.
	fits := func(o placing) (in []vote) {
		used := map[*Mark]bool{}
		for i, v := range votes {
			if agree(o, &at[i]) && !used[v.mine] && !used[v.theirs] {
				used[v.mine], used[v.theirs] = true, true
				in = append(in, v)
			}
		}
		return in
	}
	for i := range at {
		// A second vote gives the scale more exactly than the sizes do.
		for j := i + 1; j < min(len(at), i+40); j++ {
			a, b := &at[i], &at[j]
			far, there := math.Hypot(b.x-a.x, b.y-a.y), math.Hypot(b.u-a.u, b.w-a.w)
			if far < .08 || there < .02 {
				continue
			}
			s := there / far
			if s < .1 || s > 10 || a.size < .6*s || a.size > 1.67*s {
				continue
			}
			// The direction has to stay, because nothing was turned.
			if math.Abs((b.x-a.x)*s-(b.u-a.u))+math.Abs((b.y-a.y)*s-(b.w-a.w)) > .03 {
				continue
			}
			o := placing{scale: s, dx: a.u - s*a.x, dy: a.w - s*a.y}
			n := 0
			for k := range at {
				if agree(o, &at[k]) {
					n++
				}
			}
			// The fit below seldom doubles the number.
			if n < leastVotes || 2*n <= best.votes {
				continue
			}
			var in []vote
			// Two marks give the size roughly, all that agree give it well.
			for range 3 {
				next := fits(o)
				if len(next) <= len(in) || len(next) < leastVotes {
					break
				}
				better, ok := settled(next)
				if !ok {
					break // all in one spot, which says nothing about the size
				}
				o, in = better, next
			}
			if o.votes > best.votes {
				best = o
			}
			if best.votes >= 3*leastVotes && 2*best.votes > len(votes) {
				return best
			}
		}
	}
	return best
}

// settled is the position that fits all of these votes best.
func settled(in []vote) (at placing, ok bool) {
	var mx, my, mu, mw float64
	n := float64(len(in))
	for _, v := range in {
		x, y := spotOf(v.mine)
		u, w := spotOf(v.theirs)
		mx, my, mu, mw = mx+x/n, my+y/n, mu+u/n, mw+w/n
	}
	var top, bottom float64
	for _, v := range in {
		x, y := spotOf(v.mine)
		u, w := spotOf(v.theirs)
		top += (x-mx)*(u-mu) + (y-my)*(w-mw)
		bottom += (x-mx)*(x-mx) + (y-my)*(y-my)
	}
	if bottom < .004*n || top <= 0 {
		return at, false
	}
	s := top / bottom
	return placing{s, mu - s*mx, mw - s*my, len(in)}, true
}

func (g *gallery) places() {
	var who []int
	total := 0
	upright := g.upright()
	for i := range g.all {
		if upright[i] && g.all[i].p.Outcome == Whole && len(g.all[i].p.Marks) >= leastVotes && len(who) < placeSlots {
			who = append(who, i)
			total += len(g.all[i].p.Marks)
		}
	}
	index := make([]uint64, 0, total) // description, picture, mark
	for n, i := range who {
		for k := range g.all[i].p.Marks[:min(len(g.all[i].p.Marks), 1<<markBits)] {
			index = append(index, uint64(g.all[i].p.Marks[k].Key)<<32|uint64(n)<<markBits|uint64(k))
		}
	}
	slices.Sort(index)
	// The first two bytes of a description lead to its part of the index.
	starts := make([]int32, 1<<16+1)
	for i, k := 0, 0; k <= 1<<16; k++ {
		for i < len(index) && index[i]>>48 < uint64(k) {
			i++
		}
		starts[k] = int32(i)
	}

	type found struct {
		p, q  int // slots; p may lie in q
		place placing
	}
	for start := 0; start < len(who); start += fetchAtOnce {
		block := who[start:min(start+fetchAtOnce, len(who))]
		lists := make([][]found, len(block))
		left := g.e.opt.Sight.Each(len(block), func(k int) {
			if g.e.ctx.Err() != nil {
				return
			}
			n, i := start+k, block[k]
			p := g.all[i].p
			votes, work := map[int][]vote{}, 0
			for m := range p.Marks {
				mark := &p.Marks[m]
				for flips := range 1 << len(mark.Weak) {
					key := mark.Key
					for b, bit := range mark.Weak {
						if flips>>b&1 == 1 {
							key ^= 1 << bit
						}
					}
					part := index[starts[key>>16]:starts[key>>16+1]]
					from, _ := slices.BinarySearch(part, uint64(key)<<32)
					to := from
					for to < len(part) && uint32(part[to]>>32) == key && to-from <= mostPerKey {
						to++
					}
					if to-from > mostPerKey {
						continue // so common that it tells nothing
					}
					for _, x := range part[from:to] {
						// Each pair once: with those before this one.
						if o := int(uint32(x) >> markBits); o < n && work < mostVoteWork && g.group(who[o]) != g.group(i) {
							work++
							if len(votes[o]) < mostVotes {
								votes[o] = append(votes[o], vote{mark, &g.all[who[o]].p.Marks[x&(1<<markBits-1)]})
							}
						}
					}
				}
			}
			type many struct{ other, votes int }
			var order []many
			for o, v := range votes {
				if len(v) >= leastVotes {
					order = append(order, many{o, len(v)})
				}
			}
			slices.SortFunc(order, func(a, b many) int {
				return cmp.Or(cmp.Compare(b.votes, a.votes), cmp.Compare(a.other, b.other))
			})
			for _, x := range order[:min(len(order), 4*mostPlaces)] {
				j := who[x.other]
				if at := place(p, g.all[j].p, votes[x.other]); at.votes >= leastVotes && len(lists[k]) < mostPlaces {
					lists[k] = append(lists[k], found{i, j, at})
				}
			}
		})
		for _, i := range block[len(block)-left:] {
			g.skip[i] = true
		}
		need := map[int]bool{}
		for _, l := range lists {
			for _, f := range l {
				need[f.p], need[f.q] = true, true
			}
		}
		var files []int
		for s := range need {
			files = append(files, g.all[s].file)
		}
		slices.Sort(files)
		g.e.opt.Sight.Fetch(files)
		var pairs []likePair
		for _, l := range lists {
			for _, f := range l {
				if x, ok := g.fit(f.p, f.q, f.place); ok {
					pairs = append(pairs, x)
				}
			}
		}
		skipped := g.e.opt.Sight.Each(len(pairs), func(k int) { g.closer(&pairs[k]) })
		g.s.Closeups += len(pairs) - skipped
		for k := range pairs {
			if k >= len(pairs)-skipped {
				g.skip[pairs[k].b] = true
				continue
			}
			g.placed(&pairs[k])
		}
	}
}

// frame is the region of q that p covers, in shares of the size of q.
func frame(p, q *Picture, at placing) View {
	lp, lq := float64(max(p.Width, p.Height)), float64(max(q.Width, q.Height))
	return View{
		Left:   at.dx * lq / float64(q.Width),
		Top:    at.dy * lq / float64(q.Height),
		Right:  (at.scale*float64(p.Width)/lp + at.dx) * lq / float64(q.Width),
		Bottom: (at.scale*float64(p.Height)/lp + at.dy) * lq / float64(q.Height),
	}
}

// clip cuts a region to the picture and tells which part of it that leaves.
func clip(v View) (in, part View, share float64) {
	in = View{Left: max(0, v.Left), Top: max(0, v.Top), Right: min(1, v.Right), Bottom: min(1, v.Bottom)}
	w, h := v.Right-v.Left, v.Bottom-v.Top
	if in.Right <= in.Left || in.Bottom <= in.Top || w <= 0 || h <= 0 {
		return in, part, 0
	}
	part = View{Left: (in.Left - v.Left) / w, Top: (in.Top - v.Top) / h, Right: (in.Right - v.Left) / w, Bottom: (in.Bottom - v.Top) / h}
	return in, part, (in.Right - in.Left) * (in.Bottom - in.Top) / (w * h)
}

// fit checks a place with the small rasters. The picture that lies in the
// other becomes b of the pair.
func (g *gallery) fit(p, q int, at placing) (x likePair, ok bool) {
	a, b := q, p
	in, part, share := clip(frame(g.all[p].p, g.all[q].p, at))
	if share < leastInside {
		// Perhaps the other one lies in this one.
		back := placing{scale: 1 / at.scale, dx: -at.dx / at.scale, dy: -at.dy / at.scale}
		if in, part, share = clip(frame(g.all[q].p, g.all[p].p, back)); share < leastInside {
			return x, false
		}
		a, b = p, q
	}
	area := (in.Right - in.Left) * (in.Bottom - in.Top)
	if area < leastPart || g.tried[[2]int{min(a, b), max(a, b)}] {
		return x, false
	}
	ra, rb := g.raster(a), g.raster(b)
	if ra == nil || rb == nil {
		g.s.Unread++
		return x, false
	}
	w, h := g.all[a].size(1)
	ww, wh := g.all[b].size(1)
	side := sideFor(int((in.Right-in.Left)*RasterSide), int((in.Bottom-in.Top)*RasterSide), int((in.Right-in.Left)*float64(w)), int((in.Bottom-in.Top)*float64(h)), ww, wh)
	g.s.Rasters++
	l := compareLooks(ra.region(in, side), rb.region(part, side), side, everything)
	if !l.plausible() {
		return x, false
	}
	part.Turn = 1
	return likePair{a: a, b: b, turn: 1, view: in, part: part, coarse: l.tint, loose: true}, true
}

// region enlarges a part of a raster to a raster of its own, of which only the
// given side is meant to be used.
func (r *Raster) region(v View, side int) *Raster {
	return &Raster{Luma: stretch(r.Luma, RasterSide, v, RasterSide), Cb: stretch(r.Cb, ChromaSide, v, ChromaSide), Cr: stretch(r.Cr, ChromaSide, v, ChromaSide)}
}

// stretch reads a region at the centres of n×n cells, between pixels.
func stretch(p []uint8, side int, v View, n int) []uint8 {
	if v.Left <= 0 && v.Top <= 0 && v.Right >= 1 && v.Bottom >= 1 && n == side {
		return p
	}
	out := make([]uint8, n*n)
	type spot struct {
		i, j int
		f    float32
	}
	spots := func(from, to float64) []spot {
		s := make([]spot, n)
		for k := range s {
			x := (from+(to-from)*(float64(k)+.5)/float64(n))*float64(side) - .5
			x = max(0, min(float64(side-1), x))
			i := int(x)
			s[k] = spot{i, min(i+1, side-1), float32(x - float64(i))}
		}
		return s
	}
	xs, ys := spots(v.Left, v.Right), spots(v.Top, v.Bottom)
	for y, sy := range ys {
		up, down := p[sy.i*side:][:side], p[sy.j*side:][:side]
		for x, sx := range xs {
			t := float32(up[sx.i])*(1-sx.f) + float32(up[sx.j])*sx.f
			b := float32(down[sx.i])*(1-sx.f) + float32(down[sx.j])*sx.f
			out[y*n+x] = uint8(t*(1-sy.f) + b*sy.f + .5)
		}
	}
	return out
}

// placed tells about a picture that was found in another.
func (g *gallery) placed(x *likePair) {
	v := g.judge(x)
	if v.what == "" {
		return
	}
	area := (x.view.Right - x.view.Left) * (x.view.Bottom - x.view.Top)
	if area >= sameFrame {
		// Nothing is missing, so this is no part.
		g.tried[[2]int{x.a, x.b}] = true
		g.others[x.b] = append(g.others[x.b], v)
		return
	}
	switch v.what {
	case "saved-again", "same-page":
		v.what, v.because = "cropped", []string{"all of the smaller picture is in " + percent(area) + " of the larger one; it may have been cut out, or the larger one may have been put together or given a border"}
	case "unclear", "separate-shots":
	default:
		v.sure = Insufficient
		v.because = append(v.because, "the frames differ too")
	}
	o := g.overlap(x)
	o.Changes = slices.DeleteFunc(o.Changes, func(s string) bool { return s == "resized" })
	o.Part = &[4]float64{x.view.Left, x.view.Top, x.view.Right, x.view.Bottom}
	r := Relation{Type: ShowsPart, Strength: v.sure, Picture: &o, Limits: v.notes,
		Evidence: []Evidence{{What: "reduced pictures of " + strconv.Itoa(o.At) + " pixels" + " agree in " + percent(1-o.Differs) + " of the common area", Origin: Compared, At: "the whole smaller picture", By: PicturesVersion, Check: "brightness of cells, after a common change of tone"}},
		Reading:  &Reading{What: v.what, Strength: v.sure, Because: v.because}}
	g.count(r.Reading)
	g.e.relate(r, g.all[x.b].c, g.all[x.a].c)
}

package relate

import (
	"cmp"
	"math"
	"slices"
)

// tilesAcross is into how many tiles a side is divided for a comparison. A
// picture is a copy only if no tile differs, so a local change cannot hide.
const tilesAcross = 16

const tileCount = tilesAcross * tilesAcross

// resemblance compares two pictures of the same framing, as far as both are known.
type resemblance struct {
	side  int                // cells of the comparison on a side
	off   [tileCount]float32 // by how much each tile differs, allowing for its detail; below 0 when not known
	known int                // tiles
	tint
}

// tint is how the brightness and the colour of two pictures differ.
type tint struct {
	tone float64 // mean change of brightness that was allowed for
	grey [2]bool // which of the two has no colour
	hue  float64 // the most by which colour differs in a tile, when both have some
}

// reduce averages a square of brightness to a side that divides its own.
func reduce(p []uint8, from, to int) []uint8 {
	if from == to {
		return p
	}
	k := from / to
	out := make([]uint8, to*to)
	for y := range to {
		for x := range to {
			s := 0
			for j := range k {
				for _, v := range p[(y*k+j)*from+x*k:][:k] {
					s += int(v)
				}
			}
			out[y*to+x] = uint8((s + k*k/2) / (k * k))
		}
	}
	return out
}

// turnedSquare gives a square in another position.
func turnedSquare(p []uint8, n int, t Turn) []uint8 {
	if t <= 1 {
		return p
	}
	out := make([]uint8, len(p))
	for y := range n {
		for x := range n {
			sx, sy := x, y
			if t >= 5 {
				sx, sy = y, x
			}
			switch t {
			case 2, 7, 8:
				sx = n - 1 - sx
			case 4, 6:
				sy = n - 1 - sy
			case 3:
				sx, sy = n-1-sx, n-1-sy
			}
			if t == 7 {
				sy = n - 1 - sy
			}
			out[y*n+x] = p[sy*n+sx]
		}
	}
	return out
}

func (r *Raster) turned(t Turn) *Raster {
	if t <= 1 {
		return r
	}
	return &Raster{Luma: turnedSquare(r.Luma, RasterSide, t), Cb: turnedSquare(r.Cb, ChromaSide, t), Cr: turnedSquare(r.Cr, ChromaSide, t)}
}

// tone is the change of brightness between two pictures, one value for each
// level of the first. It never falls.
type tone [256]float32

const (
	toneBins   = 32
	widestTone = 40 // between the quartiles of one bin
)

// toneOf finds the change of brightness from a to b. It takes medians, so a
// place that was painted over does not count.
func toneOf(a, b []uint8, use func(i int) bool) tone {
	var in [toneBins][256]uint32
	var n [toneBins]uint32
	for i, v := range a {
		if use == nil || use(i) {
			in[v>>3][b[i]]++
			n[v>>3]++
		}
	}
	type knot struct{ at, to float32 }
	var knots []knot
	enough := uint32(max(8, len(a)/2000))
	for k := range in {
		if n[k] < enough {
			continue
		}
		seen := uint32(0)
		low, at, high := -1, -1, -1 // the quartiles
		for v, c := range in[k] {
			seen += c
			if low < 0 && seen*4 >= n[k] {
				low = v
			}
			if at < 0 && seen*2 >= n[k] {
				at = v
			}
			if seen*4 >= 3*n[k] {
				high = v
				break
			}
		}
		// A change of tone leads from one level to about one level. If it does
		// not, most of these cells lie where the pictures differ.
		if high-low > widestTone {
			continue
		}
		to := float32(at)
		if len(knots) > 0 {
			to = max(to, knots[len(knots)-1].to)
		}
		knots = append(knots, knot{float32(k)*8 + 3.5, to})
	}
	var t tone
	for v := range t {
		x := float32(v)
		i, _ := slices.BinarySearchFunc(knots, x, func(k knot, x float32) int { return cmp.Compare(k.at, x) })
		switch {
		case len(knots) == 0:
			t[v] = x
		case i == 0:
			t[v] = max(0, knots[0].to-(knots[0].at-x)*min(1, knots[0].to/knots[0].at))
		case i == len(knots):
			last := knots[i-1]
			t[v] = min(255, last.to+(x-last.at)*min(1, (255-last.to)/(255-last.at)))
		default:
			p, q := knots[i-1], knots[i]
			t[v] = p.to + (x-p.at)/(q.at-p.at)*(q.to-p.to)
		}
	}
	return t
}

// change is how much brightness was changed, on average over the levels.
func (t *tone) change() float64 {
	sum := 0.0
	for v, to := range t {
		sum += math.Abs(float64(to) - float64(v))
	}
	return sum / 256
}

// compareLooks compares pictures whose frames cover each other. side is the
// largest size at which both have real detail, a power of two.
func compareLooks(a, b *Raster, side int, known func(tile int) bool) resemblance {
	l := resemblance{side: side}
	pa, pb := reduce(a.Luma, RasterSide, side), reduce(b.Luma, RasterSide, side)
	k := side / tilesAcross
	use := make([]bool, tileCount)
	for t := range use {
		if use[t] = known(t); use[t] {
			l.known++
		}
	}
	l.tiles(pa, pb, k, use, use)
	// What differs should not decide which change of tone the rest had.
	same, differ := make([]bool, tileCount), 0
	for t, d := range l.off {
		if same[t] = use[t] && d < sameTile; use[t] && !same[t] {
			differ++
		}
	}
	if differ > 0 && 2*differ < l.known {
		l.tiles(pa, pb, k, use, same)
	}
	l.colour(a, b, use)
	return l
}

// tiles compares the brightness of the tiles in use. The change of tone is that
// of the others in from.
func (l *resemblance) tiles(pa, pb []uint8, k int, use, from []bool) {
	side := l.side
	table := toneOf(pa, pb, func(i int) bool { return from[i/side/k*tilesAcross+i%side/k] })
	l.tone = table.change()
	for t := range l.off {
		if !use[t] {
			l.off[t] = -1
			continue
		}
		tx, ty := t%tilesAcross*k, t/tilesAcross*k
		var diff, rise float32
		for y := ty; y < ty+k; y++ {
			for x := tx; x < tx+k; x++ {
				i := y*side + x
				diff += abs(table[pa[i]] - float32(pb[i]))
				right, down := min(x+1, side-1)-x, (min(y+1, side-1)-y)*side
				rise += max(abs(float32(pb[i+right])-float32(pb[i]))+abs(float32(pb[i+down])-float32(pb[i])), abs(table[pa[i+right]]-table[pa[i]])+abs(table[pa[i+down]]-table[pa[i]]))
			}
		}
		n := float32(k * k)
		l.off[t] = diff / n / (4 + rise/n/2)
	}
}

func abs(v float32) float32 { return max(v, -v) }

// colour compares hue and saturation, allowing for a common change of both.
func (l *resemblance) colour(a, b *Raster, use []bool) {
	var strong [2]float64
	const k = ChromaSide / tilesAcross
	var at [2][2][tileCount]float64
	for n, r := range []*Raster{a, b} {
		for c, p := range [][]uint8{r.Cb, r.Cr} {
			for t := range tileCount {
				s := 0
				for y := range k {
					for x := range k {
						s += int(p[(t/tilesAcross*k+y)*ChromaSide+t%tilesAcross*k+x])
					}
				}
				v := float64(s)/(k*k) - 128
				at[n][c][t] = v
				if use[t] {
					strong[n] = max(strong[n], math.Abs(v))
				}
			}
		}
	}
	l.grey = [2]bool{strong[0] < 3, strong[1] < 3}
	if l.grey[0] || l.grey[1] {
		return
	}
	// One gain for both, since that is what "more colourful" does.
	var ab, aa float64
	for c := range 2 {
		for t := range tileCount {
			if use[t] {
				ab += at[0][c][t] * at[1][c][t]
				aa += at[0][c][t] * at[0][c][t]
			}
		}
	}
	gain := max(.2, min(3, ab/max(aa, 1)))
	var off []float64
	for t := range tileCount {
		if use[t] {
			off = append(off, math.Hypot(gain*at[0][0][t]-at[1][0][t], gain*at[0][1][t]-at[1][1][t]))
		}
	}
	slices.Sort(off)
	if len(off) > 0 {
		l.hue = off[len(off)*9/10]
	}
}

// closeup compares two views of the same size, cell by cell. It sees what the
// small rasters cannot: a changed word, and whether two pictures share their
// noise. Copies of one exposure do, unless saving them again removed it. Two
// photographs of an unmoved scene share only its edges.
type closeup struct {
	w, h         int
	across, down int
	changed      []bool  // tiles with a cell that differs by more than its detail explains
	busy         int     // tiles with detail
	busyChanged  int     // of those
	total        int     // changed tiles
	worst        float32 // the greatest difference of a cell, against the detail there
	// noisy is how many tiles have enough of a fine structure in both. alike is
	// its correlation in the plainest of them, and even how equal its strength is.
	noisy       int
	alike, even float32
	ok          bool
}

const (
	closeTile = 32
	// changedCell is the difference from which a cell counts as changed. Copies
	// saved again stay below .5 of this measure, one changed word is above .85.
	changedCell = .6
	closeReach  = 2
)

// shiftOf finds the whole-pixel shift between two views that fits best.
func shiftOf(a, b *Plane, x0, y0, x1, y1, reach, step int) (dx, dy int) {
	best := math.MaxFloat64
	for y := -reach; y <= reach; y++ {
		for x := -reach; x <= reach; x++ {
			sum, n := 0, 0
			for j := max(y0, -y); j < min(y1, a.H-y); j += step {
				for i := max(x0, -x) + j%step; i < min(x1, a.W-x); i += step {
					d := int(a.Luma[j*a.W+i]) - int(b.Luma[(j+y)*b.W+i+x])
					sum += d * d
					n++
				}
			}
			// Without detail, no shift is better than the smallest.
			if v := float64(sum)/float64(max(n, 1)) + .01*float64(x*x+y*y); n > 0 && v < best {
				best, dx, dy = v, x, y
			}
		}
	}
	return dx, dy
}

// residue is what a 3×3 average leaves.
func residue(p []uint8, w, h int) []float32 {
	out := make([]float32, w*h)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*w + x
			s := int(p[i-w-1]) + int(p[i-w]) + int(p[i-w+1]) + int(p[i-1]) + int(p[i]) + int(p[i+1]) + int(p[i+w-1]) + int(p[i+w]) + int(p[i+w+1])
			out[i] = float32(9*int(p[i])-s) / 9
		}
	}
	return out
}

// compareCloseup compares a with b. With loose, every tile may be shifted by a
// few pixels of its own, because the place of a crop is only known roughly.
func compareCloseup(a, b *Plane, loose bool) closeup {
	c := closeup{w: a.W, h: a.H, across: (a.W + closeTile - 1) / closeTile, down: (a.H + closeTile - 1) / closeTile}
	if a.W != b.W || a.H != b.H || min(a.W, a.H) < closeTile {
		return c
	}
	c.ok = true
	reach := closeReach
	if loose {
		reach = 8
	}
	dx, dy := shiftOf(a, b, 0, 0, a.W, a.H, reach, max(1, int(math.Sqrt(float64(a.W*a.H)/16000))))
	ra, rb := residue(a.Luma, a.W, a.H), residue(b.Luma, b.W, b.H)
	table := toneBetween(a, b, dx, dy, nil)
	c.tiles(a, b, ra, rb, dx, dy, loose, &table)
	if c.total > 0 && 2*c.total < len(c.changed) {
		// What differs should not decide which change of tone the rest had.
		table = toneBetween(a, b, dx, dy, &c)
		again := closeup{w: c.w, h: c.h, across: c.across, down: c.down, ok: true}
		again.tiles(a, b, ra, rb, dx, dy, loose, &table)
		if again.total < c.total {
			return again
		}
	}
	return c
}

// tiles compares all tiles, given the shift and the change of tone.
func (c *closeup) tiles(a, b *Plane, ra, rb []float32, dx, dy int, loose bool, table *tone) {
	c.changed = make([]bool, c.across*c.down)
	type fine struct{ edge, like, even float32 }
	var noisy []fine
	for t := range c.changed {
		// The last tiles of a row and column overlap the ones before, so that
		// nothing at the edge is left out.
		tx, ty := min(t%c.across*closeTile, a.W-closeTile), min(t/c.across*closeTile, a.H-closeTile)
		sx, sy := dx, dy
		if loose {
			sx, sy = nudge(a, b, tx, ty, dx, dy)
		}
		var ab, aa, bb, edge, n float32
		var cells, rough, count [64]float32
		for y := ty; y < ty+closeTile; y++ {
			for x := tx; x < tx+closeTile; x++ {
				u, v := x+sx, y+sy
				if x < 1 || y < 1 || u < 1 || v < 1 || x >= a.W-1 || y >= a.H-1 || u >= b.W-1 || v >= b.H-1 {
					continue
				}
				i, j := y*a.W+x, v*b.W+u
				p, q := ra[i], rb[j]
				ab, aa, bb, n = ab+p*q, aa+p*p, bb+q*q, n+1
				cell := (y-ty)/4*8 + (x-tx)/4
				cells[cell] += table[a.Luma[i]] - float32(b.Luma[j])
				count[cell]++
				e := max(abs(table[a.Luma[i+1]]-table[a.Luma[i-1]])+abs(table[a.Luma[i+a.W]]-table[a.Luma[i-a.W]]), abs(float32(b.Luma[j+1])-float32(b.Luma[j-1]))+abs(float32(b.Luma[j+b.W])-float32(b.Luma[j-b.W])))
				edge += e
				rough[cell] += e
			}
		}
		if n == 0 {
			continue
		}
		aa, bb, edge = aa/n, bb/n, edge/n
		var most float32
		for i, d := range cells {
			if count[i] >= 8 {
				most = max(most, abs(d)/count[i]/(12+rough[i]/count[i]/2))
			}
		}
		c.worst = max(c.worst, most)
		busy := edge >= 4
		if busy {
			c.busy++
		}
		if most >= changedCell {
			c.changed[t] = true
			c.total++
			if busy {
				c.busyChanged++
			}
		} else if aa > .5 && bb > .5 {
			noisy = append(noisy, fine{edge, ab / n / float32(math.Sqrt(float64(aa)*float64(bb))), min(aa, bb) / max(aa, bb)})
		}
	}
	if c.noisy = len(noisy); c.noisy >= 8 {
		slices.SortFunc(noisy, func(p, q fine) int { return cmp.Compare(p.edge, q.edge) })
		plain := noisy[:max(4, len(noisy)*3/10)]
		var like, even []float32
		for _, f := range plain {
			like, even = append(like, f.like), append(even, f.even)
		}
		slices.Sort(like)
		slices.Sort(even)
		c.alike, c.even = like[len(like)/2], even[len(even)/2]
	}
}

// toneBetween finds the change of tone between shifted views, outside of the
// tiles that an earlier comparison found changed.
func toneBetween(a, b *Plane, dx, dy int, before *closeup) tone {
	if dx == 0 && dy == 0 && before == nil {
		return toneOf(a.Luma, b.Luma, nil)
	}
	var pa, pb []uint8
	for y := max(0, -dy); y < min(a.H, a.H-dy); y++ {
		x0, x1 := max(0, -dx), min(a.W, a.W-dx)
		for x := x0; x < x1; {
			to := x1
			if before != nil {
				to = min(x1, (x/closeTile+1)*closeTile)
				if before.changed[y/closeTile*before.across+x/closeTile] {
					x = to
					continue
				}
			}
			pa = append(pa, a.Luma[y*a.W+x:y*a.W+to]...)
			pb = append(pb, b.Luma[(y+dy)*b.W+x+dx:(y+dy)*b.W+to+dx]...)
			x = to
		}
	}
	return toneOf(pa, pb, nil)
}

// nudge finds the best shift of one tile near that of the whole view.
func nudge(a, b *Plane, tx, ty, dx, dy int) (int, int) {
	best, bx, by := math.MaxFloat64, dx, dy
	const reach = 3
	for y := dy - reach; y <= dy+reach; y++ {
		for x := dx - reach; x <= dx+reach; x++ {
			sum, n := 0, 0
			for j := max(ty, -y); j < min(ty+closeTile, a.H-y); j += 2 {
				for i := max(tx, -x) + j/2%2; i < min(tx+closeTile, a.W-x); i += 2 {
					d := int(a.Luma[j*a.W+i]) - int(b.Luma[(j+y)*b.W+i+x])
					sum += d * d
					n++
				}
			}
			if n < 100 {
				continue
			}
			if v := float64(sum)/float64(n) + .5*float64((x-dx)*(x-dx)+(y-dy)*(y-dy)); v < best {
				best, bx, by = v, x, y
			}
		}
	}
	return bx, by
}

// place is the box around all changed tiles, in shares of the view, and how
// much of that box they fill.
func (c *closeup) place() (box [4]float64, filled float64) {
	x0, y0, x1, y1 := c.across, c.down, 0, 0
	for t, yes := range c.changed {
		if yes {
			x, y := t%c.across, t/c.across
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
		}
	}
	if x1 == 0 {
		return box, 0
	}
	// The last tiles overlap the ones before them.
	at := func(tile, side int) float64 {
		return float64(max(0, min(tile*closeTile, side-closeTile))) / float64(side)
	}
	to := func(tile, side int) float64 { return float64(min(tile*closeTile, side)) / float64(side) }
	return [4]float64{at(x0, c.w), at(y0, c.h), to(x1, c.w), to(y1, c.h)}, float64(c.total) / float64((x1-x0)*(y1-y0))
}

// above is the share of the height, from the top, in which no tile differs.
func (c *closeup) above() float64 {
	for t, yes := range c.changed {
		if yes {
			return float64(max(0, min(t/c.across*closeTile, c.h-closeTile))) / float64(c.h)
		}
	}
	return 1
}

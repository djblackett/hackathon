package picprint

import (
	"cmp"
	"math"
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

const (
	marksVersion = "marks-1"
	markSide     = 512 // longer side of the largest level
	levels       = 6   // each smaller by the square root of two
	patch        = 24  // side of the square around a corner, in pixels of its level
	MostMarks    = 256
	border       = patch/2 + 1
)

// waves are the cosines of an 8×8 transform.
var waves = func() (t [8][8]float32) {
	for u := range t {
		for x := range t[u] {
			t[u][x] = float32(math.Cos(float64((2*x+1)*u) * math.Pi / 16))
		}
	}
	return t
}()

// lowest are the 24 lowest frequencies of that transform, without the mean.
var lowest = func() (out [24][2]int) {
	var all [][2]int
	for v := range 8 {
		for u := range 8 {
			if u+v > 0 {
				all = append(all, [2]int{u, v})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b [2]int) int {
		return cmp.Or(cmp.Compare(a[0]*a[0]+a[1]*a[1], b[0]*b[0]+b[1]*b[1]), cmp.Compare(a[1], b[1]))
	})
	copy(out[:], all)
	return out
}()

type corner struct {
	x, y int
	// fx and fy are how far the corner is from the middle of that pixel.
	fx, fy float32
	level  int
	r      float32
}

// marks finds corners at several sizes and describes what is around them. The
// strongest are taken from every part of the picture, so that a crop keeps its
// share of them.
func marks(luma []uint8, w, h int) []relate.Mark {
	type size struct {
		p    []uint8
		w, h int
	}
	var all []size
	var found []corner
	for l := range levels {
		f := math.Pow(2, -float64(l)/2)
		lw, lh := int(math.Round(float64(w)*f)), int(math.Round(float64(h)*f))
		if min(lw, lh) < 2*border+8 {
			break
		}
		p := luma
		if l > 0 {
			p = shrink(luma, w, h, lw, lh)
		}
		all = append(all, size{p, lw, lh})
		found = append(found, corners(p, lw, lh, l)...)
	}
	slices.SortStableFunc(found, func(a, b corner) int {
		return cmp.Or(cmp.Compare(b.r, a.r), cmp.Compare(a.level, b.level), cmp.Compare(a.y, b.y), cmp.Compare(a.x, b.x))
	})
	// A quota for each of 5×5 areas and for each level.
	quota, perLevel := map[[2]int]int{}, map[int]int{}
	var out []relate.Mark
	for pass := range 2 {
		for i := range found {
			c := &found[i]
			if c.r < 0 || len(out) == MostMarks {
				continue
			}
			s := all[c.level]
			area := [2]int{5 * c.x / s.w, 5 * c.y / s.h}
			if pass == 0 && (quota[area] >= MostMarks/16 || perLevel[c.level] >= MostMarks/3) {
				continue
			}
			quota[area]++
			perLevel[c.level]++
			if m, ok := describe(s.p, s.w, *c); ok {
				long := float64(max(s.w, s.h))
				m.X, m.Y = uint16((float64(c.x)+float64(c.fx)+.5)/long*65535), uint16((float64(c.y)+float64(c.fy)+.5)/long*65535)
				out = append(out, m)
			}
			c.r = -1
		}
	}
	return out
}

func shrink(p []uint8, w, h, ww, wh int) []uint8 {
	b := newBoxes(0, 0, float64(w), float64(h), ww, wh, 1)
	for y := range h {
		b.add(y, p[y*w:][:w])
	}
	return b.out(float64(w) / float64(ww) * float64(h) / float64(wh))
}

// corners finds places where brightness changes in every direction.
func corners(p []uint8, w, h, level int) []corner {
	xx, yy, xy := make([]float32, w*h), make([]float32, w*h), make([]float32, w*h)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*w + x
			gx := float32(int(p[i+1-w])+2*int(p[i+1])+int(p[i+1+w])-int(p[i-1-w])-2*int(p[i-1])-int(p[i-1+w])) / 8
			gy := float32(int(p[i+w-1])+2*int(p[i+w])+int(p[i+w+1])-int(p[i-w-1])-2*int(p[i-w])-int(p[i-w+1])) / 8
			xx[i], yy[i], xy[i] = gx*gx, gy*gy, gx*gy
		}
	}
	tmp := make([]float32, w*h)
	for _, a := range [][]float32{xx, yy, xy} {
		blur(a, tmp, w, h)
	}
	r := tmp
	for i := range r {
		d := xx[i] - yy[i]
		r[i] = (xx[i] + yy[i] - float32(math.Sqrt(float64(d*d+4*xy[i]*xy[i])))) / 2
	}
	var out []corner
	for y := border; y < h-border; y++ {
		for x := border; x < w-border; x++ {
			v := r[y*w+x]
			if v < 4 {
				continue
			}
			best := true
		around:
			for dy := -3; dy <= 3; dy++ {
				for dx := -3; dx <= 3; dx++ {
					if u := r[(y+dy)*w+x+dx]; u > v || u == v && (dy < 0 || dy == 0 && dx < 0) {
						best = false
						break around
					}
				}
			}
			if best {
				i := y*w + x
				out = append(out, corner{x, y, peak(r[i-1], v, r[i+1]), peak(r[i-w], v, r[i+w]), level, v})
			}
		}
	}
	return out
}

// peak is where a parabola through three values has its top, from -½ to ½.
func peak(before, at, after float32) float32 {
	bend := 2*at - before - after
	if bend <= 0 {
		return 0
	}
	return max(-.5, min(.5, (after-before)/(2*bend)))
}

// blur is a binomial filter over five pixels each way.
func blur(a, tmp []float32, w, h int) {
	clear(tmp)
	for y := range h {
		for x := 2; x < w-2; x++ {
			i := y*w + x
			tmp[i] = (a[i-2] + a[i+2] + 4*(a[i-1]+a[i+1]) + 6*a[i]) / 16
		}
	}
	clear(a)
	for y := 2; y < h-2; y++ {
		for x := range w {
			i := y*w + x
			a[i] = (tmp[i-2*w] + tmp[i+2*w] + 4*(tmp[i-w]+tmp[i+w]) + 6*tmp[i]) / 16
		}
	}
}

// describe keeps the signs of the lowest frequencies around a corner. Those
// near zero are the first to flip, so they are named as weak.
func describe(p []uint8, w int, c corner) (relate.Mark, bool) {
	const cell = patch / 8
	var grid [8][8]float32
	for j := range 8 {
		for i := range 8 {
			sum := 0
			for dy := range cell {
				row := p[(c.y-patch/2+j*cell+dy)*w+c.x-patch/2+i*cell:][:cell]
				for _, v := range row {
					sum += int(v)
				}
			}
			grid[j][i] = float32(sum)
		}
	}
	var half [8][8]float32
	for j := range 8 {
		for u := range 8 {
			for x := range 8 {
				half[j][u] += grid[j][x] * waves[u][x]
			}
		}
	}
	m := relate.Mark{Level: uint8(c.level)}
	type size struct {
		bit uint8
		by  float32
	}
	var sizes [24]size
	var all float32
	for k, uv := range lowest {
		var s float32
		for j := range 8 {
			s += half[j][uv[0]] * waves[uv[1]][j]
		}
		if s > 0 {
			m.Key |= 1 << k
		}
		sizes[k] = size{uint8(k), max(s, -s)}
		all += sizes[k].by
	}
	if all < 2000 {
		return m, false
	}
	slices.SortStableFunc(sizes[:], func(a, b size) int { return cmp.Compare(a.by, b.by) })
	for i := range m.Weak {
		m.Weak[i] = sizes[i].bit
	}
	return m, true
}

package ocr

import (
	"cmp"
	"slices"
)

// Presence describes character-like shapes that sit side by side in rows. It
// locates likely text without reading it.
type Presence struct {
	Lines  int     `json:"lines"`
	Shapes int     `json:"shapes"` // shapes that belong to a line
	Height float64 `json:"height"` // median shape height, as a share of the longest side
}

type shape struct{ x0, y0, x1, y1, area, tone int }

// screen looks for rows of at least three similar shapes, dark on light or
// light on dark. The input is a reduced picture, so tiny text is invisible to
// it, and to an engine reading the same picture.
func screen(r Raster) Presence {
	if min(r.W, r.H) < 16 {
		return Presence{}
	}
	var p Presence
	var heights []int
	mean := localMean(r, 12)
	for _, dark := range []bool{true, false} {
		shapes := components(r, mean, dark)
		slices.SortStableFunc(shapes, func(a, b shape) int { return cmp.Compare(a.x0, b.x0) })
		used := make([]bool, len(shapes))
		for i := range shapes {
			if used[i] {
				continue
			}
			line := []int{i}
			last := shapes[i]
			for j := i + 1; j < len(shapes); j++ {
				s := shapes[j]
				h := min(last.y1-last.y0, s.y1-s.y0)
				if s.x0-last.x1 > 2*max(last.y1-last.y0, s.y1-s.y0) && s.x0-shapes[i].x0 > r.W/2 {
					break
				}
				if used[j] || s.x0 < last.x1-h/4 || s.x0-last.x1 > h*3/2 || 10*max(last.y1-last.y0, s.y1-s.y0) > 18*h {
					continue
				}
				if overlap := min(last.y1, s.y1) - max(last.y0, s.y0); 10*overlap < 6*h || s.tone-last.tone > 40 || last.tone-s.tone > 40 {
					continue
				}
				line = append(line, j)
				last = s
			}
			if len(line) < 4 {
				continue
			}
			p.Lines++
			p.Shapes += len(line)
			for _, k := range line {
				used[k] = true
				heights = append(heights, shapes[k].y1-shapes[k].y0)
			}
		}
	}
	if len(heights) > 0 {
		slices.Sort(heights)
		p.Height = float64(heights[len(heights)/2]) / float64(max(r.W, r.H))
	}
	return p
}

// localMean averages a square around each pixel using a summed table.
func localMean(r Raster, radius int) []uint8 {
	w := r.W + 1
	sums := make([]uint32, w*(r.H+1))
	for y := range r.H {
		var row uint32
		for x, v := range r.Pix[y*r.W:][:r.W] {
			row += uint32(v)
			sums[(y+1)*w+x+1] = sums[y*w+x+1] + row
		}
	}
	out := make([]uint8, len(r.Pix))
	for y := range r.H {
		y0, y1 := max(0, y-radius), min(r.H, y+radius+1)
		for x := range r.W {
			x0, x1 := max(0, x-radius), min(r.W, x+radius+1)
			sum := sums[y1*w+x1] - sums[y0*w+x1] - sums[y1*w+x0] + sums[y0*w+x0]
			out[y*r.W+x] = uint8(sum / uint32((y1-y0)*(x1-x0)))
		}
	}
	return out
}

// components joins touching ink pixels and keeps character-sized results.
func components(r Raster, mean []uint8, dark bool) []shape {
	const step = 20
	type run struct{ x0, x1, y, sum, id int }
	var parent []int
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	var all, above, here []run
	for y := range r.H {
		here = here[:0]
		row, avg := r.Pix[y*r.W:][:r.W], mean[y*r.W:][:r.W]
		for x := 0; x < r.W; x++ {
			start, sum := x, 0
			for x < r.W && (dark && int(row[x]) < int(avg[x])-step || !dark && int(row[x]) > int(avg[x])+step) {
				sum += int(row[x])
				x++
			}
			if x == start {
				continue
			}
			parent = append(parent, len(parent))
			here = append(here, run{start, x, y, sum, len(parent) - 1})
		}
		i := 0
		for _, h := range here {
			for i > 0 && above[i-1].x1 >= h.x0 {
				i--
			}
			for ; i < len(above) && above[i].x0 <= h.x1; i++ {
				if above[i].x1 >= h.x0 {
					parent[find(h.id)] = find(above[i].id)
				}
			}
		}
		all = append(all, here...)
		above = append(above[:0], here...)
	}
	found := map[int]*shape{}
	for _, v := range all {
		root := find(v.id)
		s := found[root]
		if s == nil {
			s = &shape{x0: v.x0, y0: v.y, x1: v.x1, y1: v.y + 1}
			found[root] = s
		}
		s.x0, s.x1, s.y1 = min(s.x0, v.x0), max(s.x1, v.x1), max(s.y1, v.y+1)
		s.area += v.x1 - v.x0
		s.tone += v.sum
	}
	var out []shape
	for _, s := range found {
		w, h := s.x1-s.x0, s.y1-s.y0
		if h < 6 || h > r.H/3 || w < 2 || w > 5*h || s.area*100 < 12*w*h || s.area*100 > 95*w*h {
			continue
		}
		s.tone /= s.area
		out = append(out, *s)
	}
	// Map order is random, so give equal left edges a fixed order.
	slices.SortFunc(out, func(a, b shape) int { return cmp.Or(cmp.Compare(a.y0, b.y0), cmp.Compare(a.x0, b.x0)) })
	return out
}

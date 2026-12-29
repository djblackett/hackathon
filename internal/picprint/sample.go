package picprint

import (
	"image"
	"math"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// boxes averages a region of a picture into w×h cells. Every source pixel
// counts with the share of it that lies in a cell, so that two copies of one
// picture in different sizes give the same cells. Rows are added from the top.
type boxes struct {
	w, h, channels int
	left           []int // first source pixel of each cell
	first, last    []uint32
	top, bottom    []float64 // of each cell, in rows
	cell           int       // the first one that may still get rows
	sums           []float64
	line           []uint64
}

const one = 1 << 16

func newBoxes(x0, y0, x1, y1 float64, w, h, channels int) *boxes {
	b := &boxes{w: w, h: h, channels: channels, left: make([]int, w+1), first: make([]uint32, w), last: make([]uint32, w), top: make([]float64, h), bottom: make([]float64, h), sums: make([]float64, w*h*channels), line: make([]uint64, w*channels)}
	right := make([]int, w)
	for i := range w {
		a, z := x0+(x1-x0)*float64(i)/float64(w), x0+(x1-x0)*float64(i+1)/float64(w)
		from, to := int(a), max(int(a)+1, int(math.Ceil(z-1e-9)))
		b.left[i], right[i] = from, to
		if to-from == 1 {
			b.first[i], b.last[i] = uint32(math.Round((z-a)*one)), 0
		} else {
			b.first[i], b.last[i] = uint32(math.Round((float64(from+1)-a)*one)), uint32(math.Round((z-float64(to-1))*one))
		}
	}
	b.left = append(b.left[:w], right...)
	for j := range h {
		b.top[j], b.bottom[j] = y0+(y1-y0)*float64(j)/float64(h), y0+(y1-y0)*float64(j+1)/float64(h)
	}
	return b
}

// add takes source row y.
func (b *boxes) add(y int, row []uint8) {
	lo, hi := float64(y), float64(y+1)
	for b.cell < b.h && b.bottom[b.cell] <= lo+1e-9 {
		b.cell++
	}
	if b.cell == b.h || b.top[b.cell] >= hi {
		return
	}
	n := b.channels
	clear(b.line)
	for i := range b.w {
		from, to := b.left[i], b.left[b.w+i]
		for c := range n {
			s := uint64(row[from*n+c]) * uint64(b.first[i])
			if to-from > 1 {
				var full uint64
				for k := (from+1)*n + c; k < (to-1)*n; k += n {
					full += uint64(row[k])
				}
				s += full<<16 + uint64(row[(to-1)*n+c])*uint64(b.last[i])
			}
			b.line[i*n+c] = s
		}
	}
	for j := b.cell; j < b.h && b.top[j] < hi; j++ {
		share := min(hi, b.bottom[j]) - max(lo, b.top[j])
		out := b.sums[j*b.w*n:][:b.w*n]
		for i, v := range b.line {
			out[i] += share * float64(v)
		}
	}
}

// out returns the averages, given the size of a cell in source pixels.
func (b *boxes) out(cell float64) []uint8 {
	out := make([]uint8, len(b.sums))
	k := 1 / (cell * one)
	for i, v := range b.sums {
		out[i] = uint8(min(255, v*k+.5))
	}
	return out
}

// Turned gives a picture of w×h cells in another position.
func Turned(p []uint8, w, h int, t relate.Turn) ([]uint8, int, int) {
	if t <= 1 {
		return p, w, h
	}
	ww, wh := w, h
	if t >= 5 {
		ww, wh = h, w
	}
	out := make([]uint8, len(p))
	for y := range wh {
		for x := range ww {
			sx, sy := source(x, y, w, h, t)
			out[y*ww+x] = p[sy*w+sx]
		}
	}
	return out, ww, wh
}

// source is the stored place of a pixel that is shown at x, y.
func source(x, y, w, h int, t relate.Turn) (int, int) {
	switch t {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return y, h - 1 - x
	case 7:
		return w - 1 - y, h - 1 - x
	case 8:
		return w - 1 - y, x
	}
	return x, y
}

// stored is the region of the stored picture that a view shows, as shares.
func stored(v relate.View, t relate.Turn) (x0, y0, x1, y1 float64) {
	at := func(x, y float64) (float64, float64) {
		switch t {
		case 2:
			return 1 - x, y
		case 3:
			return 1 - x, 1 - y
		case 4:
			return x, 1 - y
		case 5:
			return y, x
		case 6:
			return y, 1 - x
		case 7:
			return 1 - y, 1 - x
		case 8:
			return 1 - y, x
		}
		return x, y
	}
	ax, ay := at(v.Left, v.Top)
	bx, by := at(v.Right, v.Bottom)
	return min(ax, bx), min(ay, by), max(ax, bx), max(ay, by)
}

// lumaRows returns a function that gives the brightness of row y.
func lumaRows(m image.Image, rows func(int, []uint8) int) func(y int) []uint8 {
	b := m.Bounds()
	w := b.Dx()
	switch m := m.(type) {
	case *image.YCbCr:
		return func(y int) []uint8 { return m.Y[m.YOffset(b.Min.X, y+b.Min.Y):][:w] }
	case *image.Gray:
		return func(y int) []uint8 { return m.Pix[m.PixOffset(b.Min.X, y+b.Min.Y):][:w] }
	}
	rgb, out := make([]uint8, 3*w), make([]uint8, w)
	return func(y int) []uint8 {
		rows(y, rgb)
		for i := range out {
			p := rgb[3*i:][:3]
			out[i] = uint8((77*uint32(p[0]) + 150*uint32(p[1]) + 29*uint32(p[2]) + 128) >> 8)
		}
		return out
	}
}

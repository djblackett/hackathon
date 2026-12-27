package pixel

import (
	"math"
	"slices"
)

// Luma converts RGB to 8-bit brightness.
func Luma(rgb []uint8) []uint8 {
	out := make([]uint8, len(rgb)/3)
	for i := range out {
		p := rgb[3*i:][:3]
		out[i] = uint8((77*uint32(p[0]) + 150*uint32(p[1]) + 29*uint32(p[2]) + 128) >> 8)
	}
	return out
}

func Histogram(luma []uint8) (h [256]uint32) {
	for _, v := range luma {
		h[v]++
	}
	return h
}

// Tones summarises brightness. Low and High are the 5th and 95th percentiles.
type Tones struct {
	Mean, Deviation float64
	Low, High       uint8
}

func Tone(h [256]uint32) Tones {
	var n, sum, square uint64
	for v, c := range h {
		n += uint64(c)
		sum += uint64(c) * uint64(v)
		square += uint64(c) * uint64(v*v)
	}
	if n == 0 {
		return Tones{}
	}
	t := Tones{Mean: float64(sum) / float64(n), Deviation: math.Sqrt(float64(n*square-sum*sum)) / float64(n)}
	var seen uint64
	low := false
	for v, c := range h {
		seen += uint64(c)
		if !low && seen*20 > n {
			t.Low, low = uint8(v), true
		}
		if seen*20 >= n*19 {
			t.High = uint8(v)
			break
		}
	}
	return t
}

// ColourCounts is a histogram over 4 bits per channel. Sums hold up to 16
// million pixels per cell, far more than a reduced picture contains.
type ColourCounts struct {
	Bins      [4096]uint32
	Sums      [4096][3]uint32
	Chromatic int // pixels whose channels differ by more than 16
	Total     int
}

func Colours(rgb []uint8) *ColourCounts {
	c := &ColourCounts{Total: len(rgb) / 3}
	for ; len(rgb) >= 3; rgb = rgb[3:] {
		r, g, b := rgb[0], rgb[1], rgb[2]
		i := uint(r>>4)<<8 | uint(g>>4)<<4 | uint(b>>4)
		c.Bins[i]++
		s := &c.Sums[i]
		s[0] += uint32(r)
		s[1] += uint32(g)
		s[2] += uint32(b)
		if max(r, g, b)-min(r, g, b) > 16 {
			c.Chromatic++
		}
	}
	return c
}

// Occupied counts histogram cells holding at least one pixel in 10,000.
func (c *ColourCounts) Occupied() int {
	n := 0
	for _, v := range c.Bins {
		if v > 0 && uint64(v)*10000 >= uint64(c.Total) {
			n++
		}
	}
	return n
}

type Swatch struct {
	RGB   [3]uint8
	Share float64
}

// Dominant repeatedly takes the fullest cell with its neighbours up to two
// steps away. It stops below 2% of the picture.
func Dominant(c *ColourCounts, limit int) []Swatch {
	bins := c.Bins
	var out []Swatch
	for len(out) < limit {
		best := 0
		for i, v := range bins {
			if v > bins[best] {
				best = i
			}
		}
		if bins[best] == 0 {
			break
		}
		var n uint64
		var sum [3]uint64
		r, g, b := best>>8, best>>4&15, best&15
		for i := max(0, r-2); i <= min(15, r+2); i++ {
			for j := max(0, g-2); j <= min(15, g+2); j++ {
				for k := max(0, b-2); k <= min(15, b+2); k++ {
					at := i<<8 | j<<4 | k
					if bins[at] == 0 {
						continue
					}
					n += uint64(bins[at])
					for ch := range 3 {
						sum[ch] += uint64(c.Sums[at][ch])
					}
					bins[at] = 0
				}
			}
		}
		if n*50 < uint64(c.Total) {
			break
		}
		s := Swatch{Share: float64(n) / float64(c.Total)}
		for ch := range 3 {
			s.RGB[ch] = uint8((sum[ch] + n/2) / n)
		}
		out = append(out, s)
	}
	return out
}

// box resizes luma by averaging, or by repeating pixels where it must enlarge.
func box(luma []uint8, w, h, ww, wh int) []int64 {
	out := make([]int64, ww*wh)
	for dy := range wh {
		y0 := dy * h / wh
		y1 := max(y0+1, (dy+1)*h/wh)
		for dx := range ww {
			x0 := dx * w / ww
			x1 := max(x0+1, (dx+1)*w/ww)
			var sum int64
			for y := y0; y < y1; y++ {
				for _, v := range luma[y*w+x0 : y*w+x1] {
					sum += int64(v)
				}
			}
			n := int64((y1 - y0) * (x1 - x0))
			out[dy*ww+dx] = (sum + n/2) / n
		}
	}
	return out
}

// cosine[u][x] = round(16384 * cos((2x+1)uπ/64))
var cosine = func() (t [8][32]int64) {
	for u := range t {
		for x := range t[u] {
			t[u][x] = int64(math.Round(16384 * math.Cos(float64((2*x+1)*u)*math.Pi/64)))
		}
	}
	return t
}()

// PHash compares the 63 lowest frequencies of a 32×32 thumbnail with their
// median. Bit 0 (the average brightness) is always clear.
func PHash(luma []uint8, w, h int) uint64 {
	if w == 0 || h == 0 {
		return 0
	}
	px := box(luma, w, h, 32, 32)
	var rows [32][8]int64
	for y := range rows {
		for u := range 8 {
			var s int64
			for x, c := range cosine[u] {
				s += px[y*32+x] * c
			}
			rows[y][u] = s
		}
	}
	var freq [64]int64
	for v := range 8 {
		for u := range 8 {
			var s int64
			for y := range rows {
				s += rows[y][u] * cosine[v][y]
			}
			freq[v*8+u] = s
		}
	}
	order := slices.Clone(freq[1:])
	slices.Sort(order)
	var hash uint64
	for i, v := range freq {
		if i > 0 && v > order[31] {
			hash |= 1 << i
		}
	}
	return hash
}

// DHash records whether brightness rises between horizontal neighbours.
func DHash(luma []uint8, w, h int) uint64 {
	if w == 0 || h == 0 {
		return 0
	}
	px := box(luma, w, h, 9, 8)
	var hash uint64
	for y := range 8 {
		for x := range 8 {
			if px[y*9+x] < px[y*9+x+1] {
				hash |= 1 << (y*8 + x)
			}
		}
	}
	return hash
}

// EdgeCounts covers interior pixels only.
type EdgeCounts struct{ Strong, Flat, Total int }

// Edges applies a Sobel operator. Strong means |gx|+|gy| >= 128. Flat means the
// neighbourhood has no gradient at all, which is rare in camera pictures.
func Edges(luma []uint8, w, h int) EdgeCounts {
	var e EdgeCounts
	if w < 3 || h < 3 {
		return e
	}
	e.Total = (w - 2) * (h - 2)
	for y := 1; y < h-1; y++ {
		a, b, c := luma[(y-1)*w:][:w], luma[y*w:][:w], luma[(y+1)*w:][:w]
		for x := 2; x < w; x++ {
			a0, a1, a2 := int32(a[x-2]), int32(a[x-1]), int32(a[x])
			c0, c1, c2 := int32(c[x-2]), int32(c[x-1]), int32(c[x])
			gx := a2 + 2*int32(b[x]) + c2 - a0 - 2*int32(b[x-2]) - c0
			gy := c0 + 2*c1 + c2 - a0 - 2*a1 - a2
			switch g := max(gx, -gx) + max(gy, -gy); {
			case g == 0:
				e.Flat++
			case g >= 128:
				e.Strong++
			}
		}
	}
	return e
}

// Sharpness is the variance of a 4-neighbour Laplacian. It depends on scale and
// content, so compare it only between pictures reduced the same way.
func Sharpness(luma []uint8, w, h int) float64 {
	if w < 3 || h < 3 {
		return 0
	}
	var sum, square int64
	for y := 1; y < h-1; y++ {
		a, b, c := luma[(y-1)*w:][:w], luma[y*w:][:w], luma[(y+1)*w:][:w]
		for x := 2; x < w; x++ {
			v := int64(4*int32(b[x-1]) - int32(a[x-1]) - int32(c[x-1]) - int32(b[x-2]) - int32(b[x]))
			sum += v
			square += v * v
		}
	}
	n := int64((w - 2) * (h - 2))
	return float64(n*square-sum*sum) / (float64(n) * float64(n))
}

// TextTiles counts 16×16 tiles whose pixels look like strokes on a plain
// ground. Box bounds them in reduced coordinates: left, top, right, bottom.
type TextTiles struct {
	TextLike, Tiles int
	Box             [4]int
}

// Text looks for high contrast, two-tone tiles with many abrupt horizontal
// changes. It finds text-like texture. It does not recognise characters.
func Text(luma []uint8, w, h int) TextTiles {
	const side = 16
	t := TextTiles{Box: [4]int{w, h, 0, 0}}
	for y := 0; y+side <= h; y += side {
		for x := 0; x+side <= w; x += side {
			t.Tiles++
			low, high := uint8(255), uint8(0)
			for j := range side {
				for _, v := range luma[(y+j)*w+x:][:side] {
					low, high = min(low, v), max(high, v)
				}
			}
			if high-low < 96 {
				continue
			}
			quarter := (high - low) / 4
			dark, light, steps := 0, 0, 0
			for j := range side {
				row := luma[(y+j)*w+x:][:side]
				prev := row[0]
				for _, v := range row {
					if v <= low+quarter {
						dark++
					}
					if v >= high-quarter {
						light++
					}
					if max(v, prev)-min(v, prev) >= 48 {
						steps++
					}
					prev = v
				}
			}
			// Strokes cover little of the tile, whichever tone is the ground.
			if steps < 16 || steps > 160 || (dark+light)*10 < side*side*6 || max(dark, light)*10 < side*side*4 {
				continue
			}
			t.TextLike++
			t.Box = [4]int{min(t.Box[0], x), min(t.Box[1], y), max(t.Box[2], x+side), max(t.Box[3], y+side)}
		}
	}
	if t.TextLike == 0 {
		t.Box = [4]int{}
	}
	return t
}

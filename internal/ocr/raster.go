package ocr

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
	"golang.org/x/image/draw"
)

// maxSide bounds every raster that reaches an engine. An A4 page at 300 dpi
// is 3508 pixels long.
const maxSide = 3600

// Raster is an 8-bit gray picture. Pix has exactly W*H bytes.
type Raster struct {
	W, H int
	Pix  []uint8
}

func (r Raster) valid() bool {
	return r.W > 0 && r.H > 0 && r.W <= maxSide && r.H <= maxSide && len(r.Pix) == r.W*r.H
}

// affine maps a point in a prepared raster back to the stored picture:
// x' = a*x + b*y + c, y' = d*x + e*y + f, both as fractions of its size.
type affine [6]float64

func (m affine) point(x, y float64) (float64, float64) {
	return m[0]*x + m[1]*y + m[2], m[3]*x + m[4]*y + m[5]
}

// after returns the map that applies n first and then m.
func (m affine) after(n affine) affine {
	return affine{
		m[0]*n[0] + m[1]*n[3], m[0]*n[1] + m[1]*n[4], m[0]*n[2] + m[1]*n[5] + m[2],
		m[3]*n[0] + m[4]*n[3], m[3]*n[1] + m[4]*n[4], m[3]*n[2] + m[4]*n[5] + m[5],
	}
}

// box maps a pixel rectangle to left, top, right, bottom fractions.
func (m affine) box(x0, y0, x1, y1 float64) [4]float64 {
	out := [4]float64{1, 1, 0, 0}
	for _, p := range [][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
		x, y := m.point(p[0], p[1])
		x, y = min(1, max(0, x)), min(1, max(0, y))
		out = [4]float64{min(out[0], x), min(out[1], y), max(out[2], x), max(out[3], y)}
	}
	for i, v := range out {
		out[i] = math.Round(v*1e4) / 1e4
	}
	return out
}

// sheet is a raster together with its way back to the stored picture.
type sheet struct {
	Raster
	back affine
}

func newSheet(r Raster) sheet {
	return sheet{r, affine{1 / float64(max(1, r.W)), 0, 0, 0, 1 / float64(max(1, r.H)), 0}}
}

// grayscale converts a decoded picture, shrinking it to at most side pixels.
func grayscale(m image.Image, side int) Raster {
	r := pixel.Reduce(m, min(side, maxSide))
	return Raster{r.W, r.H, pixel.Luma(r.RGB)}
}

// orient applies an EXIF orientation, 1 to 8.
func (s sheet) orient(o int) sheet {
	switch o {
	case 2:
		return s.mirror()
	case 3:
		return s.turn(2)
	case 4:
		return s.turn(2).mirror()
	case 5:
		return s.turn(1).mirror()
	case 6:
		return s.turn(1)
	case 7:
		return s.turn(3).mirror()
	case 8:
		return s.turn(3)
	}
	return s
}

func (s sheet) mirror() sheet {
	out := Raster{s.W, s.H, make([]uint8, len(s.Pix))}
	for y := range s.H {
		row, dst := s.Pix[y*s.W:][:s.W], out.Pix[y*s.W:][:s.W]
		for x, v := range row {
			dst[s.W-1-x] = v
		}
	}
	return sheet{out, s.back.after(affine{-1, 0, float64(s.W), 0, 1, 0})}
}

// turn rotates clockwise by quarter turns.
func (s sheet) turn(quarters int) sheet {
	w, h := s.W, s.H
	out := Raster{w, h, make([]uint8, len(s.Pix))}
	var m affine
	switch quarters & 3 {
	case 0:
		return s
	case 1:
		out.W, out.H = h, w
		m = affine{0, 1, 0, -1, 0, float64(h)}
	case 2:
		m = affine{-1, 0, float64(w), 0, -1, float64(h)}
	case 3:
		out.W, out.H = h, w
		m = affine{0, -1, float64(w), 1, 0, 0}
	}
	for y := range h {
		for x, v := range s.Pix[y*w:][:w] {
			switch quarters & 3 {
			case 1:
				out.Pix[x*h+h-1-y] = v
			case 2:
				out.Pix[(h-1-y)*w+w-1-x] = v
			case 3:
				out.Pix[(w-1-x)*h+y] = v
			}
		}
	}
	return sheet{out, s.back.after(m)}
}

// scale resizes by a factor, within maxSide.
func (s sheet) scale(f float64) sheet {
	f = min(f, maxSide/float64(max(s.W, s.H)))
	w, h := max(1, int(math.Round(float64(s.W)*f))), max(1, int(math.Round(float64(s.H)*f)))
	if w == s.W && h == s.H {
		return s
	}
	return sheet{s.resample(w, h), s.back.after(affine{float64(s.W) / float64(w), 0, 0, 0, float64(s.H) / float64(h), 0})}
}

// resample is Catmull-Rom scaling for one gray channel. The general scaler in
// x/image needs 32 bytes of scratch space per pixel, which is enough on a full
// page to exceed the worker's memory limit.
func (r Raster) resample(w, h int) Raster {
	wide := make([]int16, w*r.H) // eighths of a tone, columns already scaled
	for x, k := range kernels(r.W, w) {
		for y := range r.H {
			sum := float32(0)
			row := r.Pix[y*r.W+k.first:]
			for i, f := range k.weights {
				sum += f * float32(row[i])
			}
			wide[y*w+x] = int16(sum * 8)
		}
	}
	out := Raster{w, h, make([]uint8, w*h)}
	sums := make([]float32, w)
	for y, k := range kernels(r.H, h) {
		clear(sums)
		for i, f := range k.weights {
			for x, v := range wide[(k.first+i)*w:][:w] {
				sums[x] += f * float32(v)
			}
		}
		for x, v := range sums {
			out.Pix[y*w+x] = uint8(min(255, max(0, v/8+.5)))
		}
	}
	return out
}

type kernel struct {
	first   int
	weights []float32
}

// kernels gives the source pixels and weights for each output position.
func kernels(from, to int) []kernel {
	step := float64(from) / float64(to)
	spread := max(1, step)
	out := make([]kernel, to)
	for i := range out {
		centre := (float64(i)+.5)*step - .5
		first := max(0, int(math.Ceil(centre-2*spread)))
		last := min(from-1, int(math.Floor(centre+2*spread)))
		k := kernel{first, make([]float32, last-first+1)}
		total := 0.0
		weigh := func(j int) float64 {
			t := math.Abs(float64(j)-centre) / spread
			if t < 1 {
				return (1.5*t-2.5)*t*t + 1
			}
			return max(0, 2-t) * -.5 * (t - 1) * (2 - t)
		}
		for j := first; j <= last; j++ {
			total += weigh(j)
		}
		for j := range k.weights {
			k.weights[j] = float32(weigh(first+j) / total)
		}
		out[i] = k
	}
	return out
}

func (r Raster) gray() *image.Gray {
	return &image.Gray{Pix: r.Pix, Stride: r.W, Rect: image.Rect(0, 0, r.W, r.H)}
}

// rotate straightens a page by a small angle in degrees, counterclockwise,
// keeping every pixel. New corners take the page's median tone.
func (s sheet) rotate(degrees float64) sheet {
	sin, cos := math.Sincos(degrees * math.Pi / 180)
	w, h := float64(s.W), float64(s.H)
	ww := min(maxSide, int(math.Ceil(w*math.Abs(cos)+h*math.Abs(sin))))
	hh := min(maxSide, int(math.Ceil(w*math.Abs(sin)+h*math.Abs(cos))))
	// Output to input: turn clockwise about the centres.
	m := affine{cos, -sin, w/2 - cos*float64(ww)/2 + sin*float64(hh)/2, sin, cos, h/2 - sin*float64(ww)/2 - cos*float64(hh)/2}
	fill := s.median()
	out := Raster{ww, hh, make([]uint8, ww*hh)}
	at := func(x, y int) int32 {
		if x < 0 || y < 0 || x >= s.W || y >= s.H {
			return int32(fill)
		}
		return int32(s.Pix[y*s.W+x])
	}
	for y := range hh {
		for x := range ww {
			fx, fy := m.point(float64(x)+.5, float64(y)+.5)
			fx, fy = fx-.5, fy-.5
			x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
			if x0 < -1 || y0 < -1 || x0 >= s.W || y0 >= s.H {
				out.Pix[y*ww+x] = fill
				continue
			}
			ax, ay := int32((fx-float64(x0))*256), int32((fy-float64(y0))*256)
			top := at(x0, y0)*(256-ax) + at(x0+1, y0)*ax
			low := at(x0, y0+1)*(256-ax) + at(x0+1, y0+1)*ax
			out.Pix[y*ww+x] = uint8((top*(256-ay) + low*ay + 1<<15) >> 16)
		}
	}
	return sheet{out, s.back.after(m)}
}

func (r Raster) median() uint8 {
	hist := pixel.Histogram(r.Pix)
	seen := 0
	for v, n := range hist {
		if seen += int(n); seen*2 >= len(r.Pix) {
			return uint8(v)
		}
	}
	return 255
}

// skew estimates how far text lines slope, in degrees, by finding the angle at
// which horizontal edges pile up into the fewest rows. Zero means no clear
// answer or nothing worth correcting.
func (r Raster) skew() float64 {
	s := newSheet(r)
	if long := max(r.W, r.H); long > 800 {
		s = sheet{Raster: shrink(r, 800)}
	}
	var xs, ys []float64
	for y := 1; y < s.H; y++ {
		for x := range s.W {
			if a, b := s.Pix[y*s.W+x], s.Pix[(y-1)*s.W+x]; max(a, b)-min(a, b) > 40 {
				xs, ys = append(xs, float64(x)), append(ys, float64(y))
			}
		}
	}
	if len(xs) < 200 {
		return 0
	}
	// A fixed stride keeps photographs, which have edges everywhere, cheap.
	step := 1 + len(xs)/40000
	bins := make([]int32, s.H+2*s.W+4)
	score := func(d float64) float64 {
		clear(bins)
		t := math.Tan(d * math.Pi / 180)
		for i := 0; i < len(xs); i += step {
			bins[int(ys[i]-xs[i]*t+float64(s.W))+1]++
		}
		sum := 0.0
		for _, n := range bins {
			sum += float64(n) * float64(n)
		}
		return sum
	}
	flat := score(0)
	best, angle := flat, 0.0
	for d := -15.0; d <= 15; d++ {
		if v := score(d); v > best {
			best, angle = v, d
		}
	}
	for d, centre := angle-.8, angle; d <= centre+.81; d += .2 {
		if v := score(d); v > best {
			best, angle = v, d
		}
	}
	if math.Abs(angle) < .5 || best < flat*1.05 {
		return 0
	}
	return angle
}

func shrink(r Raster, side int) Raster {
	out := pixel.Reduce(r.gray(), side)
	pix := make([]uint8, out.W*out.H)
	for i := range pix {
		pix[i] = out.RGB[3*i]
	}
	return Raster{out.W, out.H, pix}
}

// flatten divides by the local paper tone, which removes shadows and tints.
func (r Raster) flatten() Raster {
	// Each cell keeps its lighter tones, so ink does not darken the estimate.
	const cell = 16
	gw, gh := (r.W+cell-1)/cell, (r.H+cell-1)/cell
	ground := make([]uint8, gw*gh)
	for gy := range gh {
		for gx := range gw {
			var hist [256]uint16
			n := 0
			for y := gy * cell; y < min(r.H, (gy+1)*cell); y++ {
				for _, v := range r.Pix[y*r.W+gx*cell : y*r.W+min(r.W, (gx+1)*cell)] {
					hist[v]++
					n++
				}
			}
			seen := 0
			for v := 255; v >= 0; v-- {
				if seen += int(hist[v]); seen*10 >= n {
					ground[gy*gw+gx] = uint8(max(v, 1))
					break
				}
			}
		}
	}
	// Large letters and pictures can fill a cell. Take the neighbourhood's
	// lightest estimate, then smooth it.
	wide := make([]uint8, len(ground))
	each := func(dst, src []uint8, radius int, merge func([]uint8) uint8) {
		var near []uint8
		for gy := range gh {
			for gx := range gw {
				near = near[:0]
				for y := max(0, gy-radius); y <= min(gh-1, gy+radius); y++ {
					near = append(near, src[y*gw+max(0, gx-radius):y*gw+min(gw-1, gx+radius)+1]...)
				}
				dst[gy*gw+gx] = merge(near)
			}
		}
	}
	each(wide, ground, 1, func(v []uint8) uint8 { return slices.Max(v) })
	each(ground, wide, 2, func(v []uint8) uint8 {
		sum := 0
		for _, x := range v {
			sum += int(x)
		}
		return uint8(sum / len(v))
	})
	full := image.NewGray(image.Rect(0, 0, r.W, r.H))
	small := &image.Gray{Pix: ground, Stride: gw, Rect: image.Rect(0, 0, gw, gh)}
	draw.ApproxBiLinear.Scale(full, full.Rect, small, small.Rect, draw.Src, nil)
	out := Raster{r.W, r.H, full.Pix}
	for i, v := range r.Pix {
		out.Pix[i] = uint8(min(255, int(v)*255/max(1, int(out.Pix[i]))))
	}
	return out
}

// uneven reports whether the paper tone changes strongly across the page.
func (r Raster) uneven() bool {
	const n = 6
	var light []uint8
	for gy := range n {
		for gx := range n {
			var hist [256]int
			count := 0
			for y := gy * r.H / n; y < (gy+1)*r.H/n; y += 2 {
				for x := gx * r.W / n; x < (gx+1)*r.W/n; x += 2 {
					hist[r.Pix[y*r.W+x]]++
					count++
				}
			}
			seen := 0
			for v := 255; v >= 0; v-- {
				if seen += hist[v]; seen*5 >= count {
					light = append(light, uint8(v))
					break
				}
			}
		}
	}
	if len(light) < n*n {
		return false
	}
	slices.Sort(light)
	return int(light[n*n*8/10])-int(light[n*n*2/10]) >= 40
}

// speckled reports isolated extreme pixels all over the picture. Printed dots
// and thin strokes always touch at least one similar neighbour.
func (r Raster) speckled() bool {
	if r.W < 16 || r.H < 16 {
		return false
	}
	lone, seen := 0, 0
	for y := 1; y < r.H-1; y += 2 {
		a, b, c := r.Pix[(y-1)*r.W:][:r.W], r.Pix[y*r.W:][:r.W], r.Pix[(y+1)*r.W:][:r.W]
		for x := 1; x < r.W-1; x += 2 {
			seen++
			v := int(b[x])
			far := true
			for _, o := range [8]uint8{a[x-1], a[x], a[x+1], b[x-1], b[x+1], c[x-1], c[x], c[x+1]} {
				if d := int(o) - v; d < 80 && d > -80 {
					far = false
					break
				}
			}
			if far {
				lone++
			}
		}
	}
	return lone*200 >= seen // 0.5%
}

// despeckle is a 3x3 median.
func (r Raster) despeckle() Raster {
	out := Raster{r.W, r.H, slices.Clone(r.Pix)}
	for y := 1; y < r.H-1; y++ {
		a, b, c := r.Pix[(y-1)*r.W:][:r.W], r.Pix[y*r.W:][:r.W], r.Pix[(y+1)*r.W:][:r.W]
		for x := 1; x < r.W-1; x++ {
			v := [9]uint8{a[x-1], a[x], a[x+1], b[x-1], b[x], b[x+1], c[x-1], c[x], c[x+1]}
			for i := 1; i < 9; i++ {
				for j := i; j > 0 && v[j] < v[j-1]; j-- {
					v[j], v[j-1] = v[j-1], v[j]
				}
			}
			out.Pix[y*r.W+x] = v[4]
		}
	}
	return out
}

// PGM encodes the raster for an engine's standard input.
func (r Raster) PGM() []byte {
	head := fmt.Sprintf("P5\n%d %d\n255\n", r.W, r.H)
	return append([]byte(head), r.Pix...)
}

// parsePGM reads the renderer's output. It accepts only that exact layout.
func parsePGM(b []byte) (Raster, error) {
	var w, h, top int
	n, err := fmt.Sscanf(string(b[:min(len(b), 64)]), "P5\n%d %d\n%d\n", &w, &h, &top)
	if err != nil || n != 3 || top != 255 || w <= 0 || h <= 0 || w > maxSide || h > maxSide {
		return Raster{}, errors.New("unexpected page raster")
	}
	at := 0
	for range 3 {
		i := bytes.IndexByte(b[at:], '\n')
		if i < 0 {
			return Raster{}, errors.New("unexpected page raster")
		}
		at += i + 1
	}
	if len(b)-at != w*h {
		return Raster{}, errors.New("unexpected page raster")
	}
	return Raster{w, h, b[at:]}, nil
}

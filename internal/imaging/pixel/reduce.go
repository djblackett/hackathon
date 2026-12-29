// Package pixel holds the deterministic image kernels.
//
// Every kernel is defined in integer arithmetic, so any two implementations
// can be compared bit for bit. evaluation/image/rust mirrors these definitions.
// Change both together and bump imaging.Version.
package pixel

import (
	"image"
	"image/color"
)

// Reduced is an opaque RGB picture small enough for repeated analysis.
type Reduced struct {
	W, H int
	RGB  []uint8 // three bytes per pixel, composited over white
	// Transparent counts source pixels that are not fully opaque.
	Transparent int
}

// Reduce shrinks an image to a longest side of at most limit pixels. Output
// pixel i averages source pixels [i*w/ww, (i+1)*w/ww) in each direction. It
// converts one row at a time, so a large source is never copied whole.
func Reduce(m image.Image, limit int) Reduced {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return Reduced{}
	}
	ww, wh := w, h
	if long := max(w, h); long > limit {
		ww, wh = max(1, w*limit/long), max(1, h*limit/long)
	}
	out := Reduced{W: ww, H: wh, RGB: make([]uint8, 3*ww*wh)}
	read := reader(m)
	row := make([]uint8, 3*w)
	if ww == w && wh == h {
		for y := range h {
			out.Transparent += read(y, out.RGB[3*w*y:][:3*w])
		}
		return out
	}
	edge := make([]int, ww+1)
	for i := range edge {
		edge[i] = i * w / ww
	}
	sums := make([]uint32, 3*ww)
	y := 0
	for dy := range wh {
		clear(sums)
		top, end := y, (dy+1)*h/wh
		for ; y < end; y++ {
			out.Transparent += read(y, row)
			for i := range ww {
				var r, g, b uint32
				part := row[3*edge[i] : 3*edge[i+1]]
				for ; len(part) >= 3; part = part[3:] {
					r += uint32(part[0])
					g += uint32(part[1])
					b += uint32(part[2])
				}
				s := sums[3*i:][:3]
				s[0] += r
				s[1] += g
				s[2] += b
			}
		}
		dst := out.RGB[3*ww*dy:][:3*ww]
		for i := range ww {
			n := uint32((edge[i+1] - edge[i]) * (end - top))
			for c := range 3 {
				dst[3*i+c] = uint8((sums[3*i+c] + n/2) / n)
			}
		}
	}
	return out
}

// Rows returns a function that converts row y, counted from the top, to RGB
// over white and counts its pixels that are not fully opaque.
func Rows(m image.Image) func(y int, dst []uint8) int { return reader(m) }

// reader returns a function that converts row y to RGB over white and counts
// its transparent pixels.
func reader(m image.Image) func(y int, dst []uint8) int {
	b := m.Bounds()
	switch m := m.(type) {
	case *image.YCbCr:
		return func(y int, dst []uint8) int { yccRow(m, y+b.Min.Y, dst); return 0 }
	case *image.NYCbCrA:
		return func(y int, dst []uint8) int {
			yccRow(&m.YCbCr, y+b.Min.Y, dst)
			clear := 0
			for x, a := range m.A[m.AOffset(b.Min.X, y+b.Min.Y):][:b.Dx()] {
				if a != 255 {
					clear++
					d := dst[3*x:][:3]
					d[0], d[1], d[2] = over(d[0], a), over(d[1], a), over(d[2], a)
				}
			}
			return clear
		}
	case *image.Gray:
		return func(y int, dst []uint8) int {
			for x, v := range m.Pix[m.PixOffset(b.Min.X, y+b.Min.Y):][:b.Dx()] {
				d := dst[3*x:][:3]
				d[0], d[1], d[2] = v, v, v
			}
			return 0
		}
	case *image.NRGBA:
		return func(y int, dst []uint8) int {
			return rgbaRow(m.Pix[m.PixOffset(b.Min.X, y+b.Min.Y):][:4*b.Dx()], dst, false)
		}
	case *image.RGBA:
		return func(y int, dst []uint8) int {
			return rgbaRow(m.Pix[m.PixOffset(b.Min.X, y+b.Min.Y):][:4*b.Dx()], dst, true)
		}
	case *image.Paletted:
		var table [256][4]uint8
		for i, c := range m.Palette[:min(256, len(m.Palette))] {
			n := color.NRGBAModel.Convert(c).(color.NRGBA)
			table[i] = [4]uint8{over(n.R, n.A), over(n.G, n.A), over(n.B, n.A), n.A}
		}
		return func(y int, dst []uint8) int {
			clear := 0
			for x, i := range m.Pix[m.PixOffset(b.Min.X, y+b.Min.Y):][:b.Dx()] {
				c := &table[i]
				d := dst[3*x:][:3]
				d[0], d[1], d[2] = c[0], c[1], c[2]
				if c[3] != 255 {
					clear++
				}
			}
			return clear
		}
	}
	return func(y int, dst []uint8) int {
		clear := 0
		for x := range b.Dx() {
			n := color.NRGBAModel.Convert(m.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			d := dst[3*x:][:3]
			d[0], d[1], d[2] = over(n.R, n.A), over(n.G, n.A), over(n.B, n.A)
			if n.A != 255 {
				clear++
			}
		}
		return clear
	}
}

// over composites one straight-alpha channel over white.
func over(v, a uint8) uint8 {
	return uint8((uint32(v)*uint32(a) + 255*(255-uint32(a)) + 127) / 255)
}

func rgbaRow(src, dst []uint8, premultiplied bool) int {
	clear := 0
	for ; len(src) >= 4 && len(dst) >= 3; src, dst = src[4:], dst[3:] {
		r, g, b, a := src[0], src[1], src[2], src[3]
		if a != 255 {
			clear++
			if premultiplied {
				r, g, b = r+255-a, g+255-a, b+255-a
			} else {
				r, g, b = over(r, a), over(g, a), over(b, a)
			}
		}
		dst[0], dst[1], dst[2] = r, g, b
	}
	return clear
}

func yccRow(m *image.YCbCr, y int, dst []uint8) {
	left, right := m.Rect.Min.X, m.Rect.Max.X
	luma := m.Y[m.YOffset(left, y):][:right-left]
	shift := 0 // horizontal chroma subsampling
	switch m.SubsampleRatio {
	case image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420:
		shift = 1
	case image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410:
		shift = 2
	}
	first := m.COffset(left, y)
	last := m.COffset(right-1, y)
	cbs, crs := m.Cb[first:last+1], m.Cr[first:last+1]
	base := left >> shift
	var dr, dg, db int32
	prev := -1
	for x, v := range luma {
		if c := (left+x)>>shift - base; c != prev {
			prev = c
			cb, cr := int32(cbs[c])-128, int32(crs[c])-128
			// The same fixed-point weights as image/color.
			dr, dg, db = 91881*cr, -22554*cb-46802*cr, 116130*cb
		}
		yy := int32(v) * 0x10101
		d := dst[3*x:][:3]
		d[0], d[1], d[2] = clamp(yy+dr), clamp(yy+dg), clamp(yy+db)
	}
}

func clamp(v int32) uint8 {
	if uint32(v)&0xff000000 == 0 {
		return uint8(v >> 16)
	}
	return uint8(^(v >> 31))
}

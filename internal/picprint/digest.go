// Package picprint turns a decoded picture into what relate compares: a digest
// of all its pixels, perceptual hashes, a small raster and places with detail.
// Files are decoded in a disposable worker.
package picprint

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"image"
	"image/color"

	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
)

// DigestVersion names the conditions under which equal digests mean equal
// pixels. The digest covers width, height and every pixel of the first frame,
// row by row, as red, green, blue and opacity:
//
//   - as the decoders of this program return them. Another decoder can round
//     the colours of a JPEG or lossy WebP differently;
//   - in the stored position, before a stored orientation is applied;
//   - with 8 bits a channel, or 16 if any sample needs them. Grey is written as
//     three equal channels and a palette as its colours;
//   - without colour profiles, gamma, metadata and later frames;
//   - with the colour that is stored under a transparent pixel, unless the
//     format stores colours already multiplied, which loses it.
const DigestVersion = "pixels-1"

// digester takes rows from the top.
type digester struct {
	m      image.Image
	w, h   int
	deep   bool // 16 bits a sample
	narrow bool // so far, 8 bits would do

	narrowColour, wideColour, narrowAlpha, wideAlpha hash.Hash
	opaque                                           []uint8
	rgb, alpha                                       []uint8
	rgb16, alpha16                                   []uint8
}

func newDigester(m image.Image) *digester {
	b := m.Bounds()
	d := &digester{m: m, w: b.Dx(), h: b.Dy(), narrow: true, narrowColour: sha256.New(), narrowAlpha: sha256.New(), opaque: make([]uint8, b.Dx())}
	for i := range d.opaque {
		d.opaque[i] = 255
	}
	switch m.(type) {
	case *image.YCbCr, *image.NYCbCrA, *image.Gray, *image.NRGBA, *image.RGBA, *image.Paletted, *image.CMYK:
	default:
		d.deep = true // or not known, which costs time and nothing else
		d.wideColour, d.wideAlpha = sha256.New(), sha256.New()
		d.rgb16, d.alpha16 = make([]uint8, 6*d.w), make([]uint8, 2*d.w)
	}
	d.rgb, d.alpha = make([]uint8, 3*d.w), make([]uint8, d.w)
	return d
}

// row adds row y. shown is that row over white, and clear how many of its
// pixels are not opaque.
func (d *digester) row(y int, shown []uint8, clear int) {
	if !d.deep && clear == 0 {
		d.narrowColour.Write(shown)
		d.narrowAlpha.Write(d.opaque)
		return
	}
	b := d.m.Bounds()
	y += b.Min.Y
	for x := range d.w {
		var r, g, bl, a uint8
		switch m := d.m.(type) {
		case *image.NRGBA:
			p := m.Pix[m.PixOffset(b.Min.X+x, y):][:4]
			r, g, bl, a = p[0], p[1], p[2], p[3]
		case *image.NYCbCrA:
			c := m.YCbCrAt(b.Min.X+x, y)
			r, g, bl = color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
			a = m.A[m.AOffset(b.Min.X+x, y)]
		default:
			if d.deep {
				c := straight(m.At(b.Min.X+x, y))
				r, g, bl, a = uint8(c.R>>8), uint8(c.G>>8), uint8(c.B>>8), uint8(c.A>>8)
				for k, v := range [3]uint16{c.R, c.G, c.B} {
					d.rgb16[6*x+2*k], d.rgb16[6*x+2*k+1] = uint8(v>>8), uint8(v)
					d.narrow = d.narrow && v>>8 == v&255
				}
				d.alpha16[2*x], d.alpha16[2*x+1] = uint8(c.A>>8), uint8(c.A)
				d.narrow = d.narrow && c.A>>8 == c.A&255
				break
			}
			c := color.NRGBAModel.Convert(m.At(b.Min.X+x, y)).(color.NRGBA)
			r, g, bl, a = c.R, c.G, c.B, c.A
		}
		p := d.rgb[3*x:][:3]
		p[0], p[1], p[2] = r, g, bl
		d.alpha[x] = a
	}
	d.narrowColour.Write(d.rgb)
	d.narrowAlpha.Write(d.alpha)
	if d.deep {
		d.wideColour.Write(d.rgb16)
		d.wideAlpha.Write(d.alpha16)
	}
}

// straight keeps the samples of types that are not multiplied by opacity.
func straight(c color.Color) color.NRGBA64 {
	if n, ok := c.(color.NRGBA); ok {
		return color.NRGBA64{R: uint16(n.R) * 0x101, G: uint16(n.G) * 0x101, B: uint16(n.B) * 0x101, A: uint16(n.A) * 0x101}
	}
	return color.NRGBA64Model.Convert(c).(color.NRGBA64)
}

func (d *digester) sum() string {
	bits, c, a := 8, d.narrowColour, d.narrowAlpha
	if !d.narrow {
		bits, c, a = 16, d.wideColour, d.wideAlpha
	}
	all := sha256.Sum256(fmt.Appendf(nil, "%s %d %d %d %x %x", DigestVersion, d.w, d.h, bits, c.Sum(nil), a.Sum(nil)))
	return hex.EncodeToString(all[:])
}

// Digest identifies the pixels of a picture under the conditions of
// DigestVersion.
func Digest(m image.Image) string {
	d := newDigester(m)
	rows, shown := pixel.Rows(m), make([]uint8, 3*d.w)
	for y := range d.h {
		d.row(y, shown, rows(y, shown))
	}
	return d.sum()
}

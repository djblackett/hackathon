package picprint

import (
	"context"
	"image"
	"math"
	"strconv"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Scheme changes when any value in relate.Picture changes its meaning.
const Scheme = "pictures-1"

const (
	// leastSide is the shorter side below which a picture is compared by its
	// exact pixels only.
	leastSide = 32
	// leastDeviation of brightness gives a picture enough to compare.
	leastDeviation = 6
	mostDetail     = 1 << 20 // cells of one Plane
)

// Limits are those of the image worker.
var Limits = imaging.Defaults

// Print is everything about one picture. The raster and the marks show what is
// in it, so they stay in memory.
type Print struct {
	Picture relate.Picture
	Raster  *relate.Raster
	Marks   []relate.Mark
}

func outcome(a evidence.ImageAnalysis) (relate.Outcome, string) {
	switch a.Status {
	case evidence.ImageDecoded:
		return relate.Whole, ""
	case evidence.ImagePartial:
		return relate.Partly, a.Problem
	case evidence.ImageLimited:
		return relate.Limited, a.Problem
	case evidence.ImageUnsupported:
		return relate.Unsupported, a.Problem
	case evidence.ImageUnknown:
		return relate.Plain, ""
	}
	return relate.Damaged, a.Problem
}

// Read decodes a file and describes it.
func Read(ctx context.Context, path string, withMarks bool) Print {
	o, err := imaging.Open(ctx, path, Limits)
	if err != nil {
		return Print{Picture: relate.Picture{Scheme: Scheme, Outcome: relate.Failed, Why: "the file could not be read"}}
	}
	return Of(o, withMarks)
}

// Of describes an opened picture.
func Of(o imaging.Opened, withMarks bool) Print {
	p := Print{Picture: relate.Picture{Scheme: Scheme, Format: o.Format}}
	r := &p.Picture
	r.Outcome, r.Why = outcome(o.ImageAnalysis)
	if o.Observed == nil {
		return p
	}
	r.Width, r.Height, r.Turned, r.Frames, r.Profile = o.Observed.Width, o.Observed.Height, max(1, o.Observed.Orientation), max(1, o.Observed.Frames), o.Profile
	w, h := r.Width, r.Height // as stored
	turn := relate.Turn(r.Turned)
	if turn >= 5 {
		r.Width, r.Height = h, w
	}
	m := o.Picture
	if m == nil || w < 1 || h < 1 {
		return p
	}
	b := m.Bounds()
	if b.Min.X < 0 || b.Min.Y < 0 || b.Max.X > w || b.Max.Y > h {
		r.Outcome, r.Why = relate.Damaged, "the picture is larger than it states"
		return p
	}
	whole := b == image.Rect(0, 0, w, h)
	known := [4]float64{float64(b.Min.X) / float64(w), float64(b.Min.Y) / float64(h), float64(b.Max.X) / float64(w), float64(b.Max.Y) / float64(h)}

	long := float64(max(w, h))
	f := min(1, markSide/long)
	mw, mh := max(1, int(math.Round(float64(w)*f))), max(1, int(math.Round(float64(h)*f)))
	colour := newBoxes(0, 0, float64(w), float64(h), relate.RasterSide, relate.RasterSide, 3)
	detail := newBoxes(0, 0, float64(w), float64(h), mw, mh, 1)
	var d *digester
	if r.Outcome == relate.Whole && whole {
		d = newDigester(m)
	}
	rows := pixel.Rows(m)
	shown, padded, lum := make([]uint8, 3*b.Dx()), []uint8(nil), make([]uint8, w)
	if b.Dx() < w {
		padded = make([]uint8, 3*w)
	}
	opaque := 0
	for y := range b.Dy() {
		clear := rows(y, shown)
		opaque += b.Dx() - clear
		if d != nil {
			d.row(y, shown, clear)
		}
		line := shown
		if padded != nil {
			copy(padded[3*b.Min.X:], shown)
			line = padded
		}
		for i := range lum {
			q := line[3*i:][:3]
			lum[i] = uint8((77*uint32(q[0]) + 150*uint32(q[1]) + 29*uint32(q[2]) + 128) >> 8)
		}
		colour.add(y+b.Min.Y, line)
		detail.add(y+b.Min.Y, lum)
	}
	if d != nil {
		r.Pixels = d.sum()
	}

	const n = relate.RasterSide
	rgb := colour.out(float64(w) / n * float64(h) / n)
	luma := pixel.Luma(rgb)
	fine := detail.out(float64(w) / float64(mw) * float64(h) / float64(mh))
	luma, _, _ = Turned(luma, n, n, turn)
	fine, mw, mh = Turned(fine, mw, mh, turn)
	box := upright(known, turn)
	for i := range r.Known {
		r.Known[i] = float32(box[i])
	}
	if min(w, h) < leastSide {
		return p
	}
	seen := inside(luma, box)
	if pixel.Tone(pixel.Histogram(seen)).Deviation < leastDeviation {
		return p
	}

	ras := &relate.Raster{Luma: luma}
	cb, cr := chroma(rgb)
	ras.Cb, _, _ = Turned(cb, relate.ChromaSide, relate.ChromaSide, turn)
	ras.Cr, _, _ = Turned(cr, relate.ChromaSide, relate.ChromaSide, turn)
	p.Raster = ras
	if whole {
		var looks [8]relate.Look
		for t := range looks {
			q, _, _ := Turned(luma, n, n, relate.Turn(t+1))
			looks[t] = look(q, n, n)
		}
		r.Looks = &looks
	}
	if known[0] == 0 && known[2] == 1 && known[1] == 0 {
		plain := pixel.Luma(rgb) // as stored
		for q := 1; q <= 3 && known[3] >= float64(q)/4; q++ {
			strip := plain[:n*n*q/4]
			if pixel.Tone(pixel.Histogram(strip)).Deviation < leastDeviation {
				r.Strips = append(r.Strips, relate.Look{})
				continue
			}
			r.Strips = append(r.Strips, look(strip, n, n*q/4))
		}
	}
	hist := pixel.Histogram(fine)
	light, dark, total := 0, 0, len(fine)
	for v, c := range hist {
		if v >= 200 {
			light += int(c)
		}
		if v < 128 {
			dark += int(c)
		}
	}
	edges, text := pixel.Edges(fine, mw, mh), pixel.Text(fine, mw, mh)
	r.Drawn = whole && edges.Total > 0 && edges.Flat*10 >= 3*edges.Total
	r.Page = light*10 >= 6*total && dark*100 >= total/2 && (text.TextLike*100 >= 5*text.Tiles || edges.Strong*100 >= 5*edges.Total)
	if withMarks && whole {
		p.Marks = marks(fine, mw, mh)
	}
	return p
}

func look(luma []uint8, w, h int) relate.Look {
	return relate.Look{P: pixel.PHash(luma, w, h), D: pixel.DHash(luma, w, h)}
}

// chroma averages the colour of a square raster.
func chroma(rgb []uint8) (cb, cr []uint8) {
	const n, c = relate.RasterSide, relate.ChromaSide
	cb, cr = make([]uint8, c*c), make([]uint8, c*c)
	for j := range c {
		for i := range c {
			var s [3]int
			for y := j * n / c; y < (j+1)*n/c; y++ {
				for x := i * n / c; x < (i+1)*n/c; x++ {
					q := rgb[3*(y*n+x):][:3]
					s[0], s[1], s[2] = s[0]+int(q[0]), s[1]+int(q[1]), s[2]+int(q[2])
				}
			}
			const area = (n / c) * (n / c)
			r, g, b := float64(s[0])/area, float64(s[1])/area, float64(s[2])/area
			cb[j*c+i] = uint8(max(0, min(255, 128.5-.168736*r-.331264*g+.5*b)))
			cr[j*c+i] = uint8(max(0, min(255, 128.5+.5*r-.418688*g-.081312*b)))
		}
	}
	return cb, cr
}

// upright turns a region of the stored picture into one of the shown picture.
func upright(k [4]float64, t relate.Turn) [4]float64 {
	back := t
	switch t { // the inverse of a quarter turn is the other one
	case 6:
		back = 8
	case 8:
		back = 6
	}
	x0, y0, x1, y1 := stored(relate.View{Left: k[0], Top: k[1], Right: k[2], Bottom: k[3]}, back)
	return [4]float64{x0, y0, x1, y1}
}

// inside is the part of a square raster that lies in a region.
func inside(luma []uint8, k [4]float64) []uint8 {
	const n = relate.RasterSide
	x0, x1 := int(math.Ceil(k[0]*n)), int(k[2]*n)
	if x1 <= x0 {
		return nil
	}
	var out []uint8
	for y := int(math.Ceil(k[1] * n)); y < int(k[3]*n); y++ {
		out = append(out, luma[y*n+x0:y*n+x1]...)
	}
	return out
}

// Detail decodes a file again and returns one view of it in w×h cells.
func Detail(ctx context.Context, path string, v relate.View, w, h int) *relate.Plane {
	if w < 1 || h < 1 || w*h > mostDetail || !(v.Left >= 0 && v.Top >= 0 && v.Left < v.Right && v.Top < v.Bottom && v.Right <= 1 && v.Bottom <= 1) || v.Turn > 8 {
		return nil
	}
	o, err := imaging.Open(ctx, path, Limits)
	if err != nil || o.Picture == nil || o.Observed == nil {
		return nil
	}
	return DetailOf(o, v, w, h)
}

// DetailOf is Detail for an opened picture. The view is one of the picture as
// it is shown, and is turned after that. What a damaged file lacks is black.
func DetailOf(o imaging.Opened, v relate.View, w, h int) *relate.Plane {
	m, b := o.Picture, o.Picture.Bounds()
	sw, sh := float64(o.Observed.Width), float64(o.Observed.Height)
	shown := relate.Turn(max(1, o.Observed.Orientation))
	x0, y0, x1, y1 := stored(v, shown)
	cw, ch := w, h // cells of the stored region
	if (v.Turn >= 5) != (shown >= 5) {
		cw, ch = h, w
	}
	out := newBoxes(max(0, x0*sw-float64(b.Min.X)), y0*sh, min(float64(b.Dx()), x1*sw-float64(b.Min.X)), y1*sh, cw, ch, 1)
	luma := lumaRows(m, pixel.Rows(m))
	from, to := max(int(y0*sh), b.Min.Y), min(int(math.Ceil(y1*sh)), b.Max.Y)
	for y := from; y < to; y++ {
		out.add(y, luma(y-b.Min.Y))
	}
	p := out.out((x1 - x0) * sw / float64(cw) * (y1 - y0) * sh / float64(ch))
	p, cw, ch = Turned(p, cw, ch, shown)
	p, cw, ch = Turned(p, cw, ch, v.Turn)
	return &relate.Plane{W: cw, H: ch, Luma: p}
}

// Identity names the settings behind a Picture.
func Identity() string {
	return Scheme + "|" + DigestVersion + "|" + imaging.Version + "|" + strconv.FormatInt(Limits.Pixels, 10) + "|" + strconv.FormatInt(Limits.DecodeBytes>>20, 10)
}

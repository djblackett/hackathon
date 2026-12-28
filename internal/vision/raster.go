package vision

import (
	"context"
	"encoding/json"
	"image"
	"math"
	"os"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

const workerFlag = "--internal-vision"

// smallest is the shortest side worth recognising. Icons say little.
const smallest = 48

type job struct {
	Path string `json:"path"`
	Side int    `json:"side"`
}

// raster is a decoded picture stretched to Side by Side RGB bytes.
type raster struct {
	Problem  string                  `json:"problem,omitempty"`
	Skip     string                  `json:"skip,omitempty"`
	Analysis *evidence.ImageAnalysis `json:"analysis,omitempty"` // nil for other files
	Pixels   []byte                  `json:"pixels,omitempty"`
}

// WorkerMain turns the process into a picture decoder when asked to. Call it
// first in main. The parent can kill it without losing the batch.
func WorkerMain() {
	if len(os.Args) != 2 || os.Args[1] != workerFlag {
		return
	}
	tools.WatchParserMemory()
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var j job
		if in.Decode(&j) != nil {
			os.Exit(0)
		}
		if out.Encode(rasterise(j)) != nil {
			os.Exit(2)
		}
	}
}

func rasterise(j job) raster {
	if j.Side < 16 || j.Side > 1024 {
		return raster{Problem: "invalid raster size"}
	}
	a, picture, err := imaging.InspectFile(context.Background(), j.Path, imaging.Defaults)
	if err != nil {
		return raster{Problem: "file could not be read"}
	}
	if a.Format == "" {
		return raster{}
	}
	r := raster{Analysis: &a}
	r.Skip, r.Problem = Usable(a, picture)
	if r.Skip == "" && r.Problem == "" {
		m := pixel.Reduce(picture, 4*j.Side)
		r.Pixels = orient(stretch(m.RGB, m.W, m.H, j.Side), j.Side, a.Observed.Orientation)
	}
	return r
}

// Usable says why a decoded file is not worth recognising, as a reason to skip
// it or as a problem with the file. Both are empty for a usable picture.
func Usable(a evidence.ImageAnalysis, picture image.Image) (skip, problem string) {
	if picture == nil {
		switch a.Status {
		case evidence.ImageUnsupported:
			return "no local decoder for this format", ""
		case evidence.ImageLimited:
			return "picture exceeds the decoding budget", ""
		}
		return "", "damaged picture with nothing recovered"
	}
	size := picture.Bounds()
	switch p := a.Observed.Pixels; {
	case min(size.Dx(), size.Dy()) < smallest:
		return "too small to recognise", ""
	case p != nil && p.RecoveredRows > 0 && p.RecoveredRows*3 < a.Observed.Height:
		// With a fifth of the rows, 4 of 13 checkable tuning labels were wrong.
		return "less than a third of the picture could be read", ""
	case p != nil && p.Blank:
		return "the picture is blank", ""
	}
	return "", ""
}

// stretch resizes to a square with a triangle filter that widens when it
// shrinks. This is what the model's published preparation does.
func stretch(rgb []byte, w, h, side int) []byte {
	return transposed(transposed(rgb, w, h, side), h, side, side)
}

// transposed resizes each row to side pixels and swaps the axes.
func transposed(rgb []byte, w, h, side int) []byte {
	out := make([]byte, 3*side*h)
	scale := float64(w) / float64(side)
	reach := max(scale, 1)
	weights := make([]float64, 0, 2*int(reach)+3)
	for x := range side {
		centre := (float64(x) + .5) * scale
		from, to := max(0, int(centre-reach+.5)), min(w, int(centre+reach+.5))
		weights = weights[:0]
		sum := 0.0
		for i := from; i < to; i++ {
			k := max(0, 1-math.Abs(float64(i)+.5-centre)/reach)
			weights = append(weights, k)
			sum += k
		}
		for y := range h {
			var r, g, b float64
			row := rgb[3*(y*w+from):]
			for i, k := range weights {
				p := row[3*i:][:3]
				r += k * float64(p[0])
				g += k * float64(p[1])
				b += k * float64(p[2])
			}
			dst := out[3*(x*h+y):][:3]
			dst[0], dst[1], dst[2] = uint8(r/sum+.5), uint8(g/sum+.5), uint8(b/sum+.5)
		}
	}
	return out
}

// orient applies an EXIF orientation to a square raster.
func orient(rgb []byte, side, orientation int) []byte {
	if orientation < 2 || orientation > 8 {
		return rgb
	}
	last := side - 1
	out := make([]byte, len(rgb))
	for y := range side {
		for x := range side {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx = last - x
			case 3:
				sx, sy = last-x, last-y
			case 4:
				sy = last - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, last-x
			case 7:
				sx, sy = last-y, last-x
			case 8:
				sx, sy = last-y, x
			}
			copy(out[3*(y*side+x):][:3], rgb[3*(sy*side+sx):])
		}
	}
	return out
}

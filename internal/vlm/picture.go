package vlm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

const workerFlag = "--internal-vlm"

type job struct {
	Path string `json:"path"`
	Side int    `json:"side"`
}

type shrunk struct {
	Skip string `json:"skip,omitempty"` // why the picture is not worth asking about
	JPEG []byte `json:"jpeg,omitempty"`
}

// WorkerMain turns the process into a picture decoder when asked to. Call it
// first in main. The model server never sees a file, only what this makes.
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
		if out.Encode(shrink(j)) != nil {
			os.Exit(2)
		}
	}
}

func shrink(j job) shrunk {
	if j.Side < 64 || j.Side > 2048 {
		return shrunk{Skip: "invalid picture size"}
	}
	a, picture, err := imaging.InspectFile(context.Background(), j.Path, imaging.Defaults)
	if err != nil {
		return shrunk{Skip: "file could not be read"}
	}
	if a.Format == "" {
		return shrunk{Skip: "not a picture this program can decode"}
	}
	if skip, problem := vision.Usable(a, picture); skip+problem != "" {
		return shrunk{Skip: skip + problem}
	}
	m := pixel.Reduce(picture, j.Side)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, upright(m, a.Observed.Orientation), &jpeg.Options{Quality: 90}); err != nil {
		return shrunk{Skip: "picture could not be prepared"}
	}
	return shrunk{JPEG: b.Bytes()}
}

// upright applies an EXIF orientation. Metadata is not passed on.
func upright(m pixel.Reduced, orientation int) image.Image {
	w, h := m.W, m.H
	if orientation >= 5 && orientation <= 8 {
		w, h = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, w-1-x
			case 7:
				sx, sy = h-1-y, w-1-x
			case 8:
				sx, sy = h-1-y, x
			}
			p := m.RGB[3*(sy*m.W+sx):][:3]
			q := out.Pix[out.PixOffset(x, y):][:4]
			q[0], q[1], q[2], q[3] = p[0], p[1], p[2], 255
		}
	}
	return out
}

// Preparer decodes pictures in a process of its own. One goroutine at a time.
type Preparer struct {
	parser  tools.Parser
	side    int
	timeout time.Duration
}

// ErrSkipped wraps the reason why a picture was not worth asking about.
var ErrSkipped = errors.New("the picture was not shown to the model")

func NewPreparer(side int) *Preparer {
	return &Preparer{parser: tools.Parser{Flag: workerFlag}, side: side, timeout: time.Minute}
}

func (p *Preparer) Close() { p.parser.Close() }

// Prepare returns a small upright JPEG without metadata.
func (p *Preparer) Prepare(ctx context.Context, path string) ([]byte, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, errors.New("path cannot be resolved")
	}
	var out shrunk
	if err := p.parser.Call(ctx, p.timeout, job{path, p.side}, &out); err != nil {
		return nil, err
	}
	if out.Skip != "" {
		return nil, skipped(out.Skip)
	}
	return out.JPEG, nil
}

type skipped string

func (s skipped) Error() string { return ErrSkipped.Error() + ": " + string(s) }
func (s skipped) Unwrap() error { return ErrSkipped }

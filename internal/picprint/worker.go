package picprint

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

const workerFlag = "--internal-pictures"

// working is what describing a picture takes besides its pixels: sums for the
// small copies, the levels in which marks are looked for, and the answer. It
// was measured with evaluation/relate/decoding.
const working = 12 << 20

type request struct {
	Path  string
	Need  bool // only estimate the memory
	Marks bool
	View  *relate.View // a detail instead of the whole picture
	W, H  int
}

type answer struct {
	Need  int64
	Print Print
	Plane *relate.Plane
}

// Need estimates the memory for reading and describing a file, in bytes. It is
// 0 for files that will not be decoded.
func Need(path string) int64 {
	n := imaging.Need(path, Limits)
	if n > 0 {
		n += working
	}
	return n
}

// WorkerMain turns the process into an image parser when asked to. Call it
// first in main. The parent can kill it without losing the batch.
func WorkerMain() {
	if len(os.Args) != 2 || os.Args[1] != workerFlag {
		return
	}
	tools.WatchParserMemory()
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var r request
		if in.Decode(&r) != nil {
			os.Exit(0)
		}
		var a answer
		switch {
		case r.Need:
			a.Need = Need(r.Path)
		case r.View != nil:
			a.Plane = Detail(context.Background(), r.Path, *r.View, r.W, r.H)
		default:
			a.Print = Read(context.Background(), r.Path, r.Marks)
		}
		if out.Encode(a) != nil {
			os.Exit(2)
		}
	}
}

// Reader asks a process of its own about one picture at a time. Give each
// goroutine its own.
type Reader struct{ parser tools.Parser }

func NewReader() *Reader { return &Reader{tools.Parser{Flag: workerFlag}} }

func (r *Reader) Close() { r.parser.Close() }

func (r *Reader) ask(ctx context.Context, timeout time.Duration, q request) (a answer, ok bool, err error) {
	if q.Path, err = filepath.Abs(q.Path); err != nil {
		return a, false, nil
	}
	if err := r.parser.Call(ctx, timeout, q, &a); err != nil {
		return answer{}, false, ctx.Err()
	}
	return a, true, nil
}

// Need estimates the memory for reading and describing a file, see imaging.Need.
func (r *Reader) Need(ctx context.Context, path string, timeout time.Duration) int64 {
	a, _, _ := r.ask(ctx, timeout, request{Path: path, Need: true})
	return a.Need
}

// Read describes a file, also when the worker had to be stopped. Only
// cancellation is an error.
func (r *Reader) Read(ctx context.Context, path string, timeout time.Duration, marks bool) (Print, error) {
	a, ok, err := r.ask(ctx, timeout, request{Path: path, Marks: marks})
	if !ok {
		a.Print = Print{Picture: relate.Picture{Scheme: Scheme, Outcome: relate.Failed, Why: "the parser had to be stopped"}}
	}
	p := a.Print
	if x := p.Raster; x != nil && (len(x.Luma) != relate.RasterSide*relate.RasterSide || len(x.Cb) != relate.ChromaSide*relate.ChromaSide || len(x.Cr) != len(x.Cb)) || len(p.Marks) > MostMarks {
		return Print{Picture: relate.Picture{Scheme: Scheme, Outcome: relate.Failed, Why: "the parser gave a wrong answer"}}, err
	}
	return p, err
}

// Detail returns a view of a file, or nil.
func (r *Reader) Detail(ctx context.Context, path string, timeout time.Duration, v relate.View, w, h int) *relate.Plane {
	a, _, _ := r.ask(ctx, timeout, request{Path: path, View: &v, W: w, H: h})
	if a.Plane == nil || a.Plane.W*a.Plane.H != len(a.Plane.Luma) || a.Plane.W != w || a.Plane.H != h {
		return nil
	}
	return a.Plane
}

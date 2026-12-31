// Package preview makes small pictures of untrusted files for a screen. Files
// are decoded in a disposable process. Only pixels leave it, encoded anew, so
// nothing that a file holds besides them can reach a browser: no scripts, no
// links, no metadata.
package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
	"os"
	"path/filepath"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

const (
	workerFlag = "--internal-preview"
	timeout    = 30 * time.Second

	LeastSide = 16
	MostSide  = 2048
)

// Status says how much of a picture can be seen.
type Status string

const (
	Whole   Status = "whole"   // everything was decoded, which is no proof that nothing was changed
	Partial Status = "partial" // the rest is left out, or shown as one flat area
	None    Status = "none"
)

// Picture is a small upright JPEG.
type Picture struct {
	Status Status `json:"status"`
	Why    string `json:"why,omitempty"` // of a partial or missing picture
	Format string `json:"format,omitempty"`
	Width  int    `json:"width,omitempty"` // of the preview
	Height int    `json:"height,omitempty"`
	JPEG   []byte `json:"jpeg,omitempty"`
}

type job struct {
	Path string `json:"path"`
	Side int    `json:"side"`
}

// WorkerMain turns the process into a decoder when asked to.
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
		if out.Encode(draw(j)) != nil {
			os.Exit(2)
		}
	}
}

func draw(j job) Picture {
	a, picture, err := imaging.InspectFile(context.Background(), j.Path, imaging.Defaults)
	if err != nil {
		return Picture{Status: None, Why: "the file could not be read"}
	}
	out := Picture{Status: Whole, Format: a.Format}
	switch {
	case a.Format == "":
		out.Status, out.Why = None, "this is no picture that this program can decode"
	case a.Status == evidence.ImageUnsupported:
		out.Status, out.Why = None, "there is no local decoder for this format"
	case a.Status == evidence.ImageLimited:
		out.Status, out.Why = None, "the picture is too large to decode safely"
	case picture == nil:
		out.Status, out.Why = None, "nothing of the picture could be recovered"
	case a.Status != evidence.ImageDecoded:
		out.Status, out.Why = Partial, "part of the picture is missing"
	}
	if out.Status == None {
		return out
	}
	m := pixel.Upright(pixel.Reduce(picture, j.Side), a.Observed.Orientation)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 85}); err != nil {
		return Picture{Status: None, Why: "the preview could not be made"}
	}
	out.Width, out.Height, out.JPEG = m.Bounds().Dx(), m.Bounds().Dy(), b.Bytes()
	return out
}

// Reader keeps one decoder process. One goroutine at a time may use it.
type Reader struct{ parser tools.Parser }

func NewReader() *Reader { return &Reader{tools.Parser{Flag: workerFlag}} }

func (r *Reader) Close() { r.parser.Close() }

// Picture returns a preview whose longer side has at most this many pixels. An
// error means that the decoder stopped, which a hostile file can cause.
func (r *Reader) Picture(ctx context.Context, path string, side int) (Picture, error) {
	if side < LeastSide || side > MostSide {
		return Picture{}, errors.New("a preview must have 16 to 2048 pixels")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return Picture{}, err
	}
	var out Picture
	if err := r.parser.Call(ctx, timeout, job{path, side}, &out); err != nil {
		return Picture{}, err
	}
	return out, nil
}

// Package preview makes small pictures of untrusted files for a screen. Files
// are decoded in a disposable process. Only pixels leave it, encoded anew, so
// nothing that a file holds besides them can reach a browser: no scripts, no
// links, no metadata.
//
// Catalog callers can require OS containment. Historical readers still use
// the ordinary self-dispatch process with the user's rights.
package preview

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

	"github.com/djblackett/bootdev-hackathon/internal/contain"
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

	// mostBytes is more than a JPEG of MostSide needs.
	mostBytes = 8 << 20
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
	// StoredWidth and StoredHeight are those of the picture in the file, before
	// it is turned upright.
	StoredWidth  int `json:"storedWidth,omitempty"`
	StoredHeight int `json:"storedHeight,omitempty"`
	// Frames is how many pictures the file says it holds. Only one is shown.
	Frames int `json:"frames,omitempty"`
	// Page is set for a page of a document, and Pages if their number is known.
	Page  int    `json:"page,omitempty"`
	Pages int    `json:"pages,omitempty"`
	JPEG  []byte `json:"jpeg,omitempty"`
}

type job struct {
	Path string `json:"path"`
	Side int    `json:"side"`
	Page int    `json:"page,omitempty"` // of a PDF, counted from 1
	// Drawn means that the path holds what the contained renderer answered, and
	// not the document.
	Drawn bool `json:"drawn,omitempty"`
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
		made := draw
		switch {
		case j.Drawn:
			made = redraw
		case j.Page > 0:
			made = drawPage
		}
		if out.Encode(made(j)) != nil {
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
	out.StoredWidth, out.StoredHeight, out.Frames = a.Observed.Width, a.Observed.Height, a.Observed.Frames
	return out.encode(pixel.Upright(pixel.Reduce(picture, j.Side), a.Observed.Orientation))
}

func (p Picture) encode(m image.Image) Picture {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 85}); err != nil {
		return Picture{Status: None, Why: "the preview could not be made"}
	}
	p.Width, p.Height, p.JPEG = m.Bounds().Dx(), m.Bounds().Dy(), b.Bytes()
	return p
}

// Reader keeps one decoder process. One goroutine at a time may use it.
type Reader struct {
	parser    tools.Parser
	digest    string
	contained bool
}

func NewReader() *Reader {
	return &Reader{parser: tools.Parser{Flag: workerFlag, Answer: 2 * mostBytes}}
}

// RequireContainer binds all requests from this reader to one expected digest.
func (r *Reader) RequireContainer(digest string) { r.contained = true; r.digest = digest }

func (r *Reader) Close() { r.parser.Close() }

// Picture returns a preview whose longer side has at most this many pixels. An
// error means that the decoder stopped, which a hostile file can cause.
func (r *Reader) Picture(ctx context.Context, path string, side int) (Picture, error) {
	return r.make(ctx, job{Path: path, Side: side})
}

// Page draws one page of a PDF, if a renderer is installed.
func (r *Reader) Page(ctx context.Context, path string, page, side int) (Picture, error) {
	if page < 1 || page > MostPage {
		return Picture{}, errors.New("there is no such page")
	}
	return r.make(ctx, job{Path: path, Side: side, Page: page})
}

func (r *Reader) make(ctx context.Context, j job) (Picture, error) {
	if j.Side < LeastSide || j.Side > MostSide {
		return Picture{}, errors.New("a preview must have 16 to 2048 pixels")
	}
	var err error
	if j.Path, err = filepath.Abs(j.Path); err != nil {
		return Picture{}, err
	}
	var out Picture
	if r.contained {
		if len(r.digest) != 64 {
			return Picture{}, contain.ErrUnsupported
		}
		capability := contain.Image
		if j.Page > 0 {
			capability = contain.PDF
		}
		data, e := contain.Read(ctx, contain.Request{Capability: capability, Source: j.Path, SHA256: r.digest, Page: j.Page, Side: j.Side})
		if errors.Is(e, contain.ErrPage) {
			return Picture{Status: None, Why: undrawn}, nil
		}
		if e != nil {
			return Picture{}, e
		}
		err = json.Unmarshal(data, &out)
	} else {
		err = r.parser.Call(ctx, timeout, j, &out)
	}
	if err != nil {
		return Picture{}, err
	}
	if !out.sound(j.Side) {
		return Picture{}, errors.New("the decoder gave no valid picture")
	}
	return out, nil
}

// sound checks an answer before it is passed on. The decoder read an untrusted
// file, so what it says is not taken for granted.
func (p Picture) sound(side int) bool {
	if len(p.Why) > 300 || len(p.Format) > 40 || min(p.Width, p.Height, p.StoredWidth, p.StoredHeight, p.Frames, p.Page, p.Pages) < 0 {
		return false
	}
	if p.Status == None {
		return len(p.JPEG) == 0
	}
	if p.Status != Whole && p.Status != Partial || len(p.JPEG) > mostBytes {
		return false
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(p.JPEG))
	return err == nil && c.Width == p.Width && c.Height == p.Height && c.Width > 0 && c.Height > 0 && max(c.Width, c.Height) <= side
}

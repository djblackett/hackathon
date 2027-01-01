package preview

import (
	"bytes"
	"context"
	"image"
	"runtime"
	"strconv"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

// MostPage is the last page that can be asked for.
const MostPage = 100_000

const (
	pageTime  = 20 * time.Second
	countTime = 5 * time.Second
)

// renderMemory is for the renderer alone. It is a program of its own that this
// process starts, and it ends with this process. Windows counts memory, and
// Linux addresses, of which a program with threads reserves gigabytes.
func renderMemory() uint64 {
	if runtime.GOOS == "windows" {
		return 768 << 20
	}
	return 4 << 30
}

// popplerPage has one page drawn by pdftoppm of Poppler. That program draws and does
// not run what a PDF can hold, such as scripts, and it gives plain pixels. It
// reads the file itself, outside the limits of Go, so it has its own.
func popplerPage(j job) Picture {
	if !tools.Available("pdftoppm") {
		return Picture{Status: None, Why: "pages are drawn by pdftoppm of Poppler, which is not installed"}
	}
	out := Picture{Status: Whole, Format: "pdf", Page: j.Page, Pages: countPages(j.Path)}
	if out.Pages > 0 && j.Page > out.Pages {
		return Picture{Status: None, Why: "there is no such page", Pages: out.Pages}
	}
	n := strconv.Itoa(j.Page)
	// Scale-to applies to the pixels, so a page that claims to be enormous costs
	// no more than any other.
	r, err := tools.Command{Name: "pdftoppm", Args: []string{"-f", n, "-l", n, "-singlefile", "-scale-to", strconv.Itoa(j.Side), j.Path},
		Limit: 3*j.Side*j.Side + 64, Memory: renderMemory()}.Run(context.Background(), pageTime)
	if err != nil {
		return Picture{Status: None, Why: "the page could not be drawn within its limits", Pages: out.Pages}
	}
	m := pixels(r.Stdout, j.Side)
	if m == nil || m.Bounds().Dx() == 1 && m.Bounds().Dy() == 1 { // a page without a size
		return Picture{Status: None, Why: "the page could not be drawn", Pages: out.Pages}
	}
	if r.Warned {
		out.Status, out.Why = Partial, "the renderer reported faults in the file, so something may be missing"
	}
	return out.encode(m)
}

// countPages returns 0 if the number is unknown.
func countPages(path string) int {
	if !tools.Available("pdfinfo") {
		return 0
	}
	r, err := tools.Command{Name: "pdfinfo", Args: []string{path}, Limit: 1 << 20, Memory: renderMemory()}.Run(context.Background(), countTime)
	if err != nil {
		return 0
	}
	// A title can hold a line break in some versions. The real line comes after it.
	pages := 0
	for l := range bytes.Lines(r.Stdout) {
		if n, ok := bytes.CutPrefix(l, []byte("Pages:")); ok {
			pages, _ = strconv.Atoi(string(bytes.TrimSpace(n)))
		}
	}
	return max(0, pages)
}

// pixels reads a binary PPM with 8 bits per colour, as pdftoppm writes it, and
// returns nil for anything else.
func pixels(b []byte, side int) image.Image {
	b, ok := bytes.CutPrefix(b, []byte("P6\n"))
	if !ok {
		return nil
	}
	var size [3]int
	for i := range size {
		end := bytes.IndexAny(b, " \n")
		if end < 1 || end > 5 {
			return nil
		}
		n, err := strconv.Atoi(string(b[:end]))
		if err != nil || n < 1 {
			return nil
		}
		size[i], b = n, b[end+1:]
	}
	w, h := size[0], size[1]
	if w > side || h > side || size[2] != 255 || len(b) != 3*w*h {
		return nil
	}
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		copy(m.Pix[4*i:], b[3*i:3*i+3])
		m.Pix[4*i+3] = 255
	}
	return m
}

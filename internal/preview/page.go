package preview

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"io"
	"runtime"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/source"
)

// MostPage is the last page that can be asked for.
const MostPage = 100_000

const (
	pageTime = 20 * time.Second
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

// mostDrawn is what the Windows renderer may answer: a number and a PNG.
const mostDrawn = 20<<20 + 4

// undrawn is told when the renderer of Windows gives up on a page.
const undrawn = "Windows could not draw this page. Try the text layer."

// redraw makes a new picture from the answer of a renderer, which had the
// document in its hands and is not trusted either.
func redraw(j job) Picture {
	f, err := source.Open(j.Path)
	if err != nil {
		return rendered(nil, j)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, mostDrawn))
	if err != nil {
		b = nil
	}
	return rendered(b, j)
}

func rendered(data []byte, j job) Picture {
	bad := Picture{Status: None, Why: "the renderer returned an invalid page"}
	if len(data) < 4 {
		return bad
	}
	pages := int(binary.LittleEndian.Uint32(data))
	if pages < j.Page || pages > 10_000_000 {
		return bad
	}
	data = data[4:]
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || max(config.Width, config.Height) > j.Side {
		return bad
	}
	m, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return bad
	}
	return Picture{Status: Whole, Format: "pdf", Page: j.Page, Pages: pages}.encode(m)
}

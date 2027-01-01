package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"strconv"

	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

func drawPage(j job) Picture {
	if len(j.Raster) > 0 {
		return rendered(j.Raster, j)
	}
	exe, err := os.Executable()
	if err != nil {
		return Picture{Status: None, Why: "the Windows page reader is unavailable"}
	}
	helper := filepath.Join(filepath.Dir(exe), "ReviewPdf.exe")
	bad := Picture{Status: None, Why: "Windows could not draw this page. Try the text layer."}
	result, err := (tools.Command{Name: helper, Args: []string{j.Path, strconv.Itoa(j.Page), strconv.Itoa(j.Side)}, Limit: 20<<20 + 4, Memory: renderMemory()}).Run(context.Background(), pageTime)
	if err != nil {
		return bad
	}
	return rendered(result.Stdout, j)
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

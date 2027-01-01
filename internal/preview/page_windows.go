package preview

import (
	"context"
	"os"
	"path/filepath"
	"strconv"

	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

func drawPage(j job) Picture {
	exe, err := os.Executable()
	if err != nil {
		return Picture{Status: None, Why: "the Windows page reader is unavailable"}
	}
	helper := filepath.Join(filepath.Dir(exe), "ReviewPdf.exe")
	bad := Picture{Status: None, Why: "Windows could not draw this page. Try the text layer."}
	result, err := (tools.Command{Name: helper, Args: []string{j.Path, strconv.Itoa(j.Page), strconv.Itoa(j.Side)}, Limit: mostDrawn, Memory: renderMemory()}).Run(context.Background(), pageTime)
	if err != nil {
		return bad
	}
	return rendered(result.Stdout, j)
}

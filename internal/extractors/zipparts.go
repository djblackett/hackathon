package extractors

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

const (
	partLimit  = 2 << 20  // bytes of one part after unpacking
	partsLimit = 12 << 20 // bytes of all parts of one document
)

// ErrBudget marks a file that is larger than local extraction reads. It says
// nothing against the file.
var ErrBudget = errors.New("beyond the limits of local extraction")

// zipParts reads the parts of a document within fixed limits. Of a part that
// is too large it gives the beginning, which is where titles stand. What the
// archive claims about sizes is never relied on.
type zipParts struct {
	files   []*zip.File
	known   map[string]string
	cut     map[string]bool // parts of which only the beginning was read
	used    int
	limit   string
	corrupt string
}

func (z *zipParts) read(name string) string {
	if text, ok := z.known[name]; ok {
		return text
	}
	if z.known == nil {
		z.known, z.cut = map[string]string{}, map[string]bool{}
	}
	text := ""
	for _, file := range z.files {
		if file.Name == name {
			text = z.open(file)
			break
		}
	}
	z.known[name] = text
	return text
}

func (z *zipParts) open(file *zip.File) string {
	limit := min(partLimit, partsLimit-z.used)
	if limit <= 0 {
		z.cut[file.Name], z.limit = true, fmt.Sprintf("only %d MB of its parts were read", partsLimit>>20)
		return ""
	}
	rc, err := file.Open()
	if err != nil {
		z.fail(file, err)
		return ""
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, int64(limit)+1))
	switch {
	case err != nil:
		z.fail(file, err)
		return ""
	case len(b) > limit:
		b = b[:limit]
		z.cut[file.Name], z.limit = true, fmt.Sprintf("only the first %d MB of large parts were read", partLimit>>20)
	case uint64(len(b)) != file.UncompressedSize64:
		z.fail(file, zip.ErrFormat)
		return ""
	}
	z.used += len(b)
	return string(b)
}

func (z *zipParts) fail(file *zip.File, err error) {
	if !errors.Is(err, zip.ErrAlgorithm) { // else it is merely packed in an unusual way
		z.corrupt = evidence.Clip(file.Name, 200)
	}
}

// report says what kept the document from being read completely.
func (z *zipParts) report(info *ExtractedFileInfo) {
	if z.limit == "" && z.corrupt == "" {
		return
	}
	if info.Observations == nil {
		info.Observations = &evidence.Observations{}
	}
	if o := info.Observations; z.limit != "" {
		o.Truncated, o.Limit = true, z.limit
	}
	if z.corrupt != "" {
		info.Observations.Status, info.Observations.Validation = "partial", "corrupt"
		info.Warnings = append(info.Warnings, "a part of the document is damaged: "+z.corrupt)
	}
}

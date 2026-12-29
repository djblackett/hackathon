package app

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// StageCompare finds copies before the files are opened. It is no stage of a
// file and appears in progress only.
const StageCompare Stage = "compare"

// twin is what is known about a file before it is opened.
type twin struct {
	hash  string // empty when no other file has this size
	stat  fs.FileInfo
	first int // the first file with the same content, or this one
}

// unchanged says whether the checksum still belongs to the file.
func (t *twin) unchanged(path string) bool {
	st, err := os.Lstat(path)
	return t.hash != "" && err == nil && os.SameFile(st, t.stat) && st.Size() == t.stat.Size() && st.ModTime().Equal(t.stat.ModTime())
}

// twins compares files of equal size. Only those can be copies, so a file with
// a size of its own is read once, as always.
func (p *pipeline) twins(ctx context.Context) []twin {
	out := make([]twin, len(p.paths))
	sizes := map[int64][]int{}
	for i, path := range p.paths {
		out[i].first = i
		if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() && st.Size() > 0 && utils.CheckPath(path) == nil {
			out[i].stat = st
			sizes[st.Size()] = append(sizes[st.Size()], i)
		}
	}
	var which []int
	for _, same := range sizes {
		if len(same) > 1 {
			which = append(which, same...)
		}
	}
	slices.Sort(which)
	p.each(ctx, StageCompare, which, false, func() (func(int), func()) {
		return func(i int) {
			if h, err := utils.Digest(ctx, p.paths[i]); err == nil {
				out[i].hash = h
			}
		}, func() {}
	})
	first := map[string]int{}
	for _, i := range which {
		if h := out[i].hash; h != "" {
			if at, ok := first[h]; ok {
				out[i].first = at
			} else {
				first[h] = i
			}
		}
	}
	return out
}

// takeOver gives a copy what opening the first file with its content found. It
// refuses where the result could differ: the parser looks at the extension,
// and an attempt that failed deserves another.
func (u *unit) takeOver(o *unit) bool {
	if !o.reached || !o.open || len(o.Errors) > 0 || !strings.EqualFold(filepath.Ext(u.Path), filepath.Ext(o.Path)) {
		return false
	}
	path := u.Path
	u.FileEvidence, u.open, u.picture, u.native = o.FileEvidence, true, o.picture, o.native
	u.Path = path
	u.Metadata, u.Facts = maps.Clone(o.Metadata), slices.Clone(o.Facts)
	u.runs = nil
	for _, r := range o.runs {
		if r.Did == DidRun {
			r.Did, r.Why = DidReuse, sharedContent
		}
		r.Millis = 0
		u.runs = append(u.runs, r)
	}
	u.reached, u.began = true, time.Now()
	return true
}

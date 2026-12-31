package salvage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Want names a part that Read listed, by its place and by what was said about
// it.
type Want struct {
	Index    int
	ID       string
	From, To int64
}

// Extracted is a part that was written to the folder given to Extract.
type Extracted struct {
	Index  int
	File   string // in that folder
	Bytes  int64
	SHA256 string
	Err    string // why there is no file
}

type sink interface {
	io.WriteCloser
	Sync() error
}

// create is replaced in tests, to stand for a disk that is full.
var create = func(path string) (sink, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

// Extract searches the same bytes again and writes parts to a private folder.
// Only parts that are whole are written, under names that say nothing about
// what the file calls them. The source has to have the given SHA-256.
func Extract(ctx context.Context, path, digest, dir string, l Limits, want []Want) ([]Extracted, error) {
	b, why := load(ctx, path, l)
	if why != "" {
		return nil, errors.New(why)
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != digest {
		return nil, errors.New("the source changed")
	}
	ctx, cancel := context.WithTimeout(ctx, l.Time)
	defer cancel()
	l.Listed, l.Pixels = l.Parts, 0 // pictures were checked when they were found
	r, open := search(ctx, b, l)
	var out []Extracted
	for _, w := range want {
		x := Extracted{Index: w.Index}
		if err := func() error {
			if w.Index < 0 || w.Index >= len(r.Parts) || w.Index >= len(open) {
				return errors.New("the part was not found again")
			}
			p := r.Parts[w.Index]
			switch {
			case p.ID != w.ID || p.From != w.From || p.To != w.To:
				return errors.New("the part was not found again")
			case !p.Whole || p.Check == evidence.CheckFailed:
				return errors.New("the part is not whole")
			case ctx.Err() != nil:
				return errors.New("the time for one file was used up")
			}
			data, err := open[w.Index]()
			if err != nil {
				return err
			}
			if int64(len(data)) != p.Bytes {
				return errors.New("the part has another size than before")
			}
			x.File, x.Bytes = fmt.Sprintf("part-%06d", w.Index), p.Bytes
			x.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
			return write(filepath.Join(dir, x.File), data)
		}(); err != nil {
			x = Extracted{Index: w.Index, Err: err.Error()}
		}
		out = append(out, x)
	}
	return out, nil
}

// write leaves no unfinished file behind.
func write(path string, data []byte) error {
	f, err := create(path)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// Extract does the same in the parser process. An error means that nothing can
// be said about any part, for example because the process had to be stopped.
func (r *Reader) Extract(ctx context.Context, path, digest, dir string, l Limits, want []Want) ([]Extracted, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return nil, err
	}
	var out struct {
		Parts []Extracted
		Err   string
	}
	if err := r.parser.Call(ctx, l.Time+5*time.Second, request{Path: path, Limits: l, Digest: digest, Dir: dir, Want: want}, &out); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("the parser had to be stopped")
	}
	if out.Err != "" {
		return nil, errors.New(out.Err)
	}
	return out.Parts, nil
}

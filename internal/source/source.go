// Package source opens the file that a parser reads. Normally that is a path.
// A contained worker holds one input in memory instead, and can open nothing
// else: its broker checked these bytes, so what was checked is what is parsed.
package source

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os"
	"time"
)

// File is what the parsers need of an open file.
type File interface {
	io.Reader
	io.ReaderAt
	io.Seeker
	io.Closer
	Stat() (fs.FileInfo, error)
}

type held struct {
	name string
	data []byte
}

var only *held

// Hold makes these bytes the only file of this process, for good. The name
// says how the file ends and is no path. Call it before any parser runs.
func Hold(name string, data []byte) { only = &held{name, data} }

// Held says whether Hold was called.
func Held() bool { return only != nil }

// Open opens a file for reading.
func Open(path string) (File, error) {
	if only == nil {
		f, err := os.Open(path)
		if err != nil {
			return nil, err // not a File that holds a nil *os.File
		}
		return f, nil
	}
	if path != only.name {
		return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}
	}
	return memory{bytes.NewReader(only.data), only}, nil
}

// Stat describes what Open would open.
func Stat(path string) (fs.FileInfo, error) {
	if only == nil {
		return os.Stat(path)
	}
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	return f.Stat()
}

// Zip is an open ZIP archive.
type Zip struct {
	*zip.Reader
	io.Closer
}

// OpenZip is zip.OpenReader for a File.
func OpenZip(path string) (*Zip, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil {
		var r *zip.Reader
		if r, err = zip.NewReader(f, st.Size()); err == nil {
			return &Zip{r, f}, nil
		}
	}
	f.Close()
	return nil, err
}

type memory struct {
	*bytes.Reader
	of *held
}

func (memory) Close() error                 { return nil }
func (m memory) Stat() (fs.FileInfo, error) { return info{m.of}, nil }

type info struct{ of *held }

func (i info) Name() string     { return i.of.name }
func (i info) Size() int64      { return int64(len(i.of.data)) }
func (info) Mode() fs.FileMode  { return 0o400 }
func (info) ModTime() time.Time { return time.Time{} }
func (info) IsDir() bool        { return false }
func (info) Sys() any           { return nil }

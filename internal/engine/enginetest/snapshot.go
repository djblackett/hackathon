package enginetest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A Snapshot says what a folder held at one moment, by path below it.
//
// It asks each open file or folder for its data, and not the folder above it.
// Windows keeps a second copy of sizes and times in the folder above, which can
// be some milliseconds old until somebody opens the file. A comparison of two
// such listings reported a change in M8b.2a that never took place.
type Snapshot map[string]Entry

// Entry is what a snapshot keeps of one file, folder or link. The time of the
// last access is left out, because reading changes it.
type Entry struct {
	Kind     string      `json:"kind"` // file, folder, link or other
	Size     int64       `json:"size,omitempty"`
	Mode     fs.FileMode `json:"mode"`
	Modified time.Time   `json:"modified"`
	SHA256   string      `json:"sha256,omitempty"`
	To       string      `json:"to,omitempty"` // of a link, which isn't followed

	same fs.FileInfo // lost in JSON
}

// What a Change is about.
const (
	Added    = "added"
	Removed  = "removed"
	Content  = "content"
	Metadata = "metadata"
	Replaced = "replaced" // another file with the same contents took its place
)

// Change is one difference between two snapshots.
type Change struct {
	Stage  string `json:"stage,omitempty"`
	What   string `json:"what"`
	Path   string `json:"path"`
	Detail string `json:"detail,omitempty"`
}

func (c Change) String() string {
	s := c.What + " " + c.Path
	if c.Detail != "" {
		s += " (" + c.Detail + ")"
	}
	if c.Stage != "" {
		s = "after " + c.Stage + ": " + s
	}
	return s
}

// Take reads a folder and everything in it.
func Take(dir string) (Snapshot, error) {
	all := Snapshot{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		e, err := entry(path)
		all[filepath.ToSlash(name)] = e
		return err
	})
	return all, err
}

func entry(path string) (e Entry, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return e, err
	}
	kind := "other"
	switch {
	case info.Mode().IsRegular():
		kind = "file"
	case info.Mode()&fs.ModeSymlink != 0:
		kind = "link"
		e.To, err = os.Readlink(path)
	case info.IsDir():
		kind = "folder"
	}
	if kind == "file" || kind == "folder" {
		f, err := os.Open(path)
		if err != nil {
			return e, err
		}
		defer f.Close()
		if info, err = f.Stat(); err != nil {
			return e, err
		}
		if kind == "file" {
			sum := sha256.New()
			if _, err := io.Copy(sum, f); err != nil {
				return e, err
			}
			e.SHA256 = hex.EncodeToString(sum.Sum(nil))
			e.Size = info.Size()
		}
	}
	e.Kind, e.Mode, e.Modified, e.same = kind, info.Mode(), info.ModTime().UTC(), info
	return e, err
}

// Compare lists what is different later, in the order of the paths.
func (s Snapshot) Compare(later Snapshot) []Change {
	var out []Change
	add := func(what, path, detail string) { out = append(out, Change{What: what, Path: path, Detail: detail}) }
	for path, a := range s {
		b, ok := later[path]
		if !ok {
			add(Removed, path, a.Kind)
			continue
		}
		if a.Kind != b.Kind || a.SHA256 != b.SHA256 || a.To != b.To {
			add(Content, path, fmt.Sprintf("%s of %d bytes, now %s of %d bytes", a.Kind, a.Size, b.Kind, b.Size))
		} else if a.same != nil && b.same != nil && !os.SameFile(a.same, b.same) {
			add(Replaced, path, "")
		}
		var about []string
		if a.Mode != b.Mode {
			about = append(about, fmt.Sprintf("mode %s, now %s", a.Mode, b.Mode))
		}
		if !a.Modified.Equal(b.Modified) {
			about = append(about, fmt.Sprintf("modified %s, now %s", a.Modified.Format(time.RFC3339Nano), b.Modified.Format(time.RFC3339Nano)))
		}
		if len(about) > 0 {
			add(Metadata, path, strings.Join(about, "; "))
		}
	}
	for path, b := range later {
		if _, ok := s[path]; !ok {
			add(Added, path, b.Kind)
		}
	}
	slices.SortFunc(out, func(a, b Change) int { return strings.Compare(a.Path+"\x00"+a.What, b.Path+"\x00"+b.What) })
	return out
}

// Settled takes snapshots until two in a row are equal. Unrest is what changed
// meanwhile: it comes from whoever made the folder, as the program that is
// tested hasn't started yet, and it belongs in the log of the test.
func Settled(dir string) (s Snapshot, unrest []Change, err error) {
	s, err = Take(dir)
	for range 20 {
		if err != nil {
			return nil, unrest, err
		}
		time.Sleep(50 * time.Millisecond)
		var next Snapshot
		if next, err = Take(dir); err != nil {
			continue
		}
		some := s.Compare(next)
		if s = next; len(some) == 0 {
			return s, unrest, nil
		}
		for i := range some {
			some[i].Stage = "preparation"
		}
		unrest = append(unrest, some...)
	}
	return nil, unrest, errors.New("the folder keeps changing, so nothing can be compared with it")
}

// Watch compares folders after every stage of a test.
type Watch struct {
	dirs []string
	last []Snapshot
	// Unrest is what changed before the first stage.
	Unrest []Change
}

// NewWatch waits until the folders are at rest.
func NewWatch(dirs ...string) (*Watch, error) {
	w := &Watch{dirs: dirs}
	for _, dir := range dirs {
		s, unrest, err := Settled(dir)
		if err != nil {
			return nil, err
		}
		w.last, w.Unrest = append(w.last, s), append(w.Unrest, unrest...)
	}
	return w, nil
}

// After lists what changed since the last stage. Every change is told once, at
// the stage that was the first to show it.
func (w *Watch) After(stage string) ([]Change, error) {
	var out []Change
	for i, dir := range w.dirs {
		now, err := Take(dir)
		if err != nil {
			return out, err
		}
		for _, c := range w.last[i].Compare(now) {
			c.Stage = stage
			if len(w.dirs) > 1 {
				c.Path = filepath.Base(dir) + "/" + c.Path
			}
			out = append(out, c)
		}
		w.last[i] = now
	}
	return out, nil
}

package engine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Place is a folder that a person chose, before anything in it is read.
type Place struct {
	Path   string       `json:"path"`
	Volume utils.Volume `json:"volume"`
	// Problem is why it can't be analysed. It is empty for a usable folder.
	Problem string `json:"problem,omitempty"`
}

// Look judges a folder. It lists nothing and opens no file.
func Look(path string) Place {
	p := Place{Path: path, Volume: utils.VolumeOf(path)}
	if !filepath.IsAbs(path) {
		p.Problem = "This is not a complete path."
		return p
	}
	if !straight(path) {
		p.Problem = "A link leads to this folder. Choose the folder itself, as links are never followed."
		return p
	}
	st, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrPermission):
		p.Problem = "You have no access to this folder."
	case err != nil:
		p.Problem = "This folder cannot be reached. Is its drive connected?"
	case st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0:
		p.Problem = "This is a link. Choose the folder itself, as links are never followed."
	case !st.IsDir():
		p.Problem = "This is not a folder."
	}
	return p
}

// Survey is what the names and sizes in some folders say. No file was opened.
type Survey struct {
	Files   int   `json:"files"` // that a scan would open
	Folders int   `json:"folders"`
	Bytes   int64 `json:"bytes"`
	Largest int64 `json:"largest"`

	// What a scan lists and doesn't open.
	Links      int   `json:"links"`
	Special    int   `json:"special"`
	Cloud      int   `json:"cloud"`
	CloudBytes int64 `json:"cloudBytes"`
	Closed     int   `json:"closed"` // folders and files that can't be accessed

	// Reviews are folders with results of this program. They would be analysed
	// like any other files.
	Reviews int `json:"reviews"`
}

// Survey counts what a scan would meet, by names and sizes alone. It is a job,
// as a large or slow folder takes a while, and its total is not known before
// the end. What it found so far is returned with an error as well.
func (e *Engine) Survey(ctx context.Context, roots []string) (Task[Survey], error) {
	roots, err := selected(roots)
	if err != nil {
		return Task[Survey]{}, err
	}
	return start(ctx, e, "survey", []string{"count"}, app.StageList, func(ctx context.Context, j *Job) (out Survey, err error) {
		err = j.step("count", func() error {
			seen := 0
			for n, root := range roots {
				if slices.ContainsFunc(roots[:n], func(r string) bool { return inside(root, r) }) {
					continue // listed already
				}
				err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					if seen++; seen%200 == 0 {
						j.progress(app.StageList, seen, 0)
					}
					if err != nil {
						if path == root {
							return err
						}
						out.Closed++
						return nil
					}
					out.add(path, d)
					return nil
				})
				if err != nil {
					return err
				}
			}
			return nil
		})
		return out, err
	}), nil
}

func inside(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

func (s *Survey) add(path string, d fs.DirEntry) {
	if d.IsDir() {
		s.Folders++
		return
	}
	if d.Name() == JobFile {
		if _, err := os.Lstat(filepath.Join(filepath.Dir(path), JournalFile)); err == nil {
			s.Reviews++
		}
	}
	st, err := d.Info()
	switch {
	case err != nil:
		s.Closed++
	case st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0:
		s.Links++
	case !st.Mode().IsRegular():
		s.Special++
	case utils.InCloud(st):
		s.Cloud++
		s.CloudBytes += st.Size()
	default:
		s.Files++
		s.Bytes += st.Size()
		s.Largest = max(s.Largest, st.Size())
	}
}

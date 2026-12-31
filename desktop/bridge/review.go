// Package bridge exposes only the reports chosen by the native picker.
package bridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

var invalid = errors.New("Cannot read this review. Check access, report versions and names.json. Links are refused.")
var stale = errors.New("Review changed or closed. Reopen the folder.")

type Review struct {
	pick       func() (string, error)
	mu         sync.RWMutex
	generation int
	dir        string
	catalog    *engine.Catalog
}

func New(pick func() (string, error)) *Review { return &Review{pick: pick} }

type Summary struct {
	Session  int
	Roots    []string
	State    engine.State
	Complete bool
	Warnings []string
}

func (r *Review) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.generation++
	r.catalog = nil
	r.dir = ""
}

// Check every report that Catalog can open, including the lazy detail reads.
func check(dir string) error {
	if !filepath.IsAbs(dir) {
		return invalid
	}
	for _, name := range []string{"names.json", "combined.json", "relations.json", "collections.json", "decisions.json", "job.json"} {
		path := filepath.Join(dir, name)
		if utils.CheckPath(path) != nil {
			return invalid
		}
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) && name != "names.json" {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return invalid
		}
	}
	return nil
}

func (r *Review) Open() (*Summary, error) {
	r.Close()
	r.mu.RLock()
	session := r.generation
	r.mu.RUnlock()
	dir, err := r.pick()
	if err != nil {
		return nil, errors.New("Folder selection failed. Check permissions.")
	}
	if dir == "" {
		return nil, nil
	}
	if check(dir) != nil {
		return nil, invalid
	}
	// Workspace.Record may acquire a writable job lock. Read only the stored state.
	var job engine.Record
	data, err := os.ReadFile(filepath.Join(dir, engine.JobFile))
	if err == nil {
		if json.Unmarshal(data, &job) != nil || job.Schema != engine.JobSchema {
			return nil, errors.New("Invalid or unsupported job.json.")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, invalid
	}
	c, err := engine.At(dir).OpenCatalog()
	if errors.Is(err, engine.ErrNotFound) {
		return nil, errors.New("Missing analysis. Choose a finished review containing names.json.")
	}
	if err != nil || c.Head().Estimate != nil {
		return nil, invalid
	}
	head := c.Head()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.generation != session {
		return nil, stale
	}
	r.catalog = c
	r.dir = dir
	return &Summary{session, job.Roots, job.Status.State, head.Complete, head.Incomplete}, nil
}

func (r *Review) Files(session int, q engine.FileQuery) (engine.Page[engine.FileRow], error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.catalog == nil || session != r.generation {
		return engine.Page[engine.FileRow]{}, stale
	}
	if q.Limit > 100 || len(q.Text) > 2048 || q.Offset < 0 || q.Offset > 1<<30 {
		return engine.Page[engine.FileRow]{}, errors.New("Invalid search or page size.")
	}
	page, err := r.catalog.Files(q)
	if err != nil {
		return page, errors.New("Invalid filter or sort.")
	}
	return page, nil
}

type Evidence struct {
	Why, Check, Abstain            string
	Support, Conflicts, Unverified []string
}

func (r *Review) Inspect(session int, id string) (Evidence, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.catalog == nil || session != r.generation || check(r.dir) != nil {
		return Evidence{}, stale
	}
	d, err := r.catalog.File(id)
	if err != nil || d.Analysis.ID != id {
		return Evidence{}, stale
	}
	p := d.Analysis.Proposal
	return Evidence{d.Analysis.FindingWhy, p.Check, p.Abstain, p.Support, p.Conflicts, p.Unverified}, nil
}

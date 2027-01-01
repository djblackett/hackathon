// Package bridge exposes only the reports chosen by the native picker.
package bridge

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

var invalid = errors.New("Cannot read this review. Check access, report versions and names.json. Links are refused.")
var tooLarge = errors.New("Too large to show here.")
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
	if r.catalog != nil {
		r.catalog = nil
		release()
	}
	r.dir = ""
}

// release gives memory back that is no longer used. Reading the reports of
// 100,000 files leaves about 200 MB behind, and closing them another 200, and
// nothing else here makes Go collect it.
func release() { go debug.FreeOSMemory() }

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
	release()
	return &Summary{session, job.Roots, job.Status.State, head.Complete, head.Incomplete}, nil
}

// Observe is called when a query begins, and what it returns when that ends.
// Only the measurement build changes it, before the program starts.
var Observe = func() (end func()) { return func() {} }

const (
	mostRows = 100     // of a page
	mostID   = 200     // bytes; ids of reports have up to 30
	mostSent = 4 << 20 // bytes of JSON for the window
)

// ask runs one query on the review of a session. Its errors say nothing about
// what was asked, and a report can't flood the window with an endless text.
func ask[T any](r *Review, session int, w engine.Window, id string, query func(*engine.Catalog) (T, error)) (T, error) {
	defer Observe()()
	r.mu.RLock()
	defer r.mu.RUnlock()
	var none T
	if r.catalog == nil || session != r.generation {
		return none, stale
	}
	if w.Limit < 1 || w.Limit > mostRows || w.Offset < 0 || w.Offset > 1<<30 || len(id) > mostID {
		return none, errors.New("Invalid search or page size.")
	}
	out, err := query(r.catalog)
	switch {
	case errors.Is(err, engine.ErrNotFound):
		return none, errors.New("Not in this review.")
	case errors.Is(err, engine.ErrChanged):
		return none, stale
	case err != nil:
		return none, errors.New("Invalid filter or sort.")
	}
	var n counter
	if json.NewEncoder(&n).Encode(out) != nil || n > mostSent {
		return none, tooLarge
	}
	return out, nil
}

// counter counts bytes and keeps none.
type counter int

func (c *counter) Write(b []byte) (int, error) { *c += counter(len(b)); return len(b), nil }

// one is the window of a query without pages.
var one = engine.Window{Limit: 1}

// Files lists one page of files.
func (r *Review) Files(session int, q engine.FileQuery) (engine.Page[engine.FileRow], error) {
	if len(q.Text) > 2048 {
		q.Limit = 0 // refused below
	}
	return ask(r, session, q.Window, "", func(c *engine.Catalog) (engine.Page[engine.FileRow], error) { return c.Files(q) })
}

// Duplicates lists groups of equal files.
func (r *Review) Duplicates(session int, w engine.Window) (engine.Page[engine.CopyRow], error) {
	return ask(r, session, w, "", func(c *engine.Catalog) (engine.Page[engine.CopyRow], error) { return c.Duplicates(w) })
}

// Copies returns the group of a file with a page of its members.
func (r *Review) Copies(session int, id string, w engine.Window) (engine.CopyGroup, error) {
	return ask(r, session, w, id, func(c *engine.Catalog) (engine.CopyGroup, error) { return c.CopyGroup(id, w) })
}

// Related lists relations of a file of one kind.
func (r *Review) Related(session int, id string, kin engine.Kin, w engine.Window) (engine.Page[engine.LinkRow], error) {
	return ask(r, session, w, id, func(c *engine.Catalog) (engine.Page[engine.LinkRow], error) { return c.Related(id, kin, w) })
}

// Link returns the evidence of one relation with a page of its files.
func (r *Review) Link(session int, id string, w engine.Window) (engine.LinkDetail, error) {
	return ask(r, session, w, id, func(c *engine.Catalog) (engine.LinkDetail, error) { return c.Link(id, w) })
}

// Evidence is what the reports say about one file.
type Evidence struct {
	Row                            engine.FileRow
	Why, Check, Abstain            string
	Support, Conflicts, Unverified []string
	Alternatives                   []app.Alternative
	Kins                           map[engine.Kin]int
	Offers                         []Offer // the first of OffersInAll
	OffersInAll                    int
}

// Offer is a name that a related file lends, with the way back to it.
type Offer struct {
	Name                              string
	Use                               evidence.Use
	Source                            engine.FileRow
	Link, Relation, Reading, Strength string
	Verified                          bool
	Why                               string
	Claims                            []evidence.Claim
	LeftOut, Conflicts, Limits        []string
}

const mostOffers = 20

// Inspect reads the evidence of one file.
func (r *Review) Inspect(session int, id string) (Evidence, error) {
	return ask(r, session, one, id, func(c *engine.Catalog) (Evidence, error) {
		if check(r.dir) != nil { // the detail is read from disk only now
			return Evidence{}, engine.ErrChanged
		}
		d, err := c.File(id)
		if err != nil {
			return Evidence{}, err
		}
		if d.Analysis.ID != id {
			return Evidence{}, engine.ErrChanged
		}
		kins, err := c.Kins(id)
		if err != nil {
			return Evidence{}, err
		}
		p := d.Analysis.Proposal
		out := Evidence{Row: d.Row, Why: d.Analysis.FindingWhy, Check: p.Check, Abstain: p.Abstain, Support: p.Support, Conflicts: p.Conflicts, Unverified: p.Unverified, Alternatives: p.Alternatives, Kins: kins}
		if d.Offers == nil {
			return out, nil
		}
		out.OffersInAll = len(d.Offers.Borrowed)
		for _, b := range d.Offers.Borrowed[:min(out.OffersInAll, mostOffers)] {
			source, ok := c.Row(b.Source)
			if !ok {
				source = engine.FileRow{} // it can't be opened, so it gets no id
			}
			out.Offers = append(out.Offers, Offer{cmp.Or(b.Filename, b.Name), b.Use, source, b.Link, b.Relation, b.Reading, b.Strength, b.Verified, b.Why, b.Claims, b.LeftOut, b.Conflicts, b.Limits})
		}
		return out, nil
	})
}

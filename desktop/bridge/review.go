// Package bridge exposes only the reports chosen by the native picker.
package bridge

//lint:file-ignore ST1005 a person reads these errors in the window

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

var errInvalid = errors.New("Cannot read this review. Check access, report versions and names.json. Links are refused.")
var errTooLarge = errors.New("Too large to show here.")
var errStale = errors.New("Review changed or closed. Reopen the folder.")

type Review struct {
	pick       func() (string, error)
	mu         sync.RWMutex
	generation int
	dir        string
	catalog    *engine.Catalog
	looks      looks
	opened     func(dir string) // hears of every review that was opened, may be nil
}

func New(pick func() (string, error)) *Review {
	return &Review{pick: pick, looks: looks{turn: make(chan struct{}, 1)}}
}

type Summary struct {
	Session  int
	Roots    []string
	State    engine.State
	Complete bool
	Warnings []string
	// Partial means that the scan didn't finish. Only the analysis of its files
	// is there, as far as it got.
	Partial bool
	Place   string // where the results are kept
}

func (r *Review) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.generation++
	r.looks.reset()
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
		return errInvalid
	}
	for _, name := range []string{"names.json", "combined.json", "relations.json", "collections.json", "decisions.json", "job.json"} {
		path := filepath.Join(dir, name)
		if utils.CheckPath(path) != nil {
			return errInvalid
		}
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) && name != "names.json" {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return errInvalid
		}
	}
	return nil
}

func (r *Review) Open() (_ *Summary, err error) {
	defer caught(&err)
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
	return r.show(session, dir, false)
}

// show opens the results in a folder, or with part those of a scan that did not
// finish. Nothing else was opened since the session began.
func (r *Review) show(session int, dir string, part bool) (_ *Summary, err error) {
	defer caught(&err)
	from, open := dir, engine.At(dir).OpenCatalog
	if part {
		from, open = filepath.Join(dir, engine.UnfinishedDir), engine.At(dir).OpenUnfinished
	}
	if check(from) != nil {
		return nil, errInvalid
	}
	// Workspace.Record may acquire a writable job lock. Read only the stored state.
	var job engine.Record
	data, err := os.ReadFile(filepath.Join(dir, engine.JobFile))
	if err == nil {
		if json.Unmarshal(data, &job) != nil || job.Schema != engine.JobSchema {
			return nil, errors.New("Invalid or unsupported job.json.")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, errInvalid
	}
	if !part && job.Status.Kind == "scan" && !engine.At(dir).Scanned() {
		return nil, errors.New("These results were not fully saved. Return to the start page and resume the analysis or start a new one.")
	}
	c, err := open()
	if errors.Is(err, engine.ErrNotFound) {
		return nil, errors.New("Missing analysis. Choose a finished review containing names.json.")
	}
	if err != nil || c.Head().Estimate != nil {
		return nil, errInvalid
	}
	head := c.Head()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.generation != session {
		return nil, errStale
	}
	r.catalog = c
	r.dir = from
	release()
	if r.opened != nil {
		r.opened(dir)
	}
	return &Summary{Session: session, Roots: job.Roots, State: job.Status.State, Complete: head.Complete && !part, Warnings: head.Incomplete, Partial: part, Place: dir}, nil
}

// turnTo closes what is open and shows the results in a folder.
func (r *Review) turnTo(dir string, part bool) (*Summary, error) {
	r.Close()
	r.mu.RLock()
	session := r.generation
	r.mu.RUnlock()
	return r.show(session, dir, part)
}

// Observe is called when a query begins, and what it returns when that ends.
// Only the measurement build changes it, before the program starts.
var Observe = func() (end func()) { return func() {} }

const (
	mostRows = 100     // of a page
	mostID   = 200     // bytes; ids of reports have up to 30
	mostSent = 4 << 20 // bytes of JSON for the window
)

// caught turns a crash into a refusal. A report that contradicts itself may find
// a fault that no test found, and the window must survive it. Nothing of the
// report gets into the message.
func caught(err *error) {
	if why := recover(); why != nil {
		*err = errInvalid
		crashed(why)
	}
}

// crashed lets a test know of a fault that the window survived.
var crashed = func(why any) {}

// short says whether texts of a query are of a size that a person could mean.
func short(all ...string) bool {
	n := 0
	for _, s := range all {
		n += len(s) + 1
	}
	return n <= 4096
}

// ask runs one query on the review of a session. Its errors say nothing about
// what was asked, and a report can't flood the window with an endless text.
func ask[T any](r *Review, session int, w engine.Window, id string, query func(*engine.Catalog) (T, error)) (_ T, err error) {
	defer Observe()()
	r.mu.RLock()
	defer r.mu.RUnlock()
	defer caught(&err)
	var none T
	if r.catalog == nil || session != r.generation {
		return none, errStale
	}
	if w.Limit < 1 || w.Limit > mostRows || w.Offset < 0 || w.Offset > 1<<30 || len(id) > mostID {
		return none, errors.New("Invalid search or page size.")
	}
	out, err := query(r.catalog)
	switch {
	case errors.Is(err, engine.ErrNotFound):
		return none, errors.New("Not in this review.")
	case errors.Is(err, engine.ErrChanged):
		return none, errStale
	case err != nil:
		return none, errors.New("Invalid filter or sort.")
	}
	var n counter
	if json.NewEncoder(&n).Encode(out) != nil || n > mostSent {
		return none, errTooLarge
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
	if !short(slices.Concat([]string{q.Text, q.Collection, q.Family}, q.Types, q.Formats, q.Levels, q.Confidence, q.Reasons)...) || len(q.Review)+len(q.Findings) > 50 {
		q.Limit = 0 // refused below
	}
	return ask(r, session, q.Window, "", func(c *engine.Catalog) (engine.Page[engine.FileRow], error) { return c.Files(q) })
}

// Overview counts what the reports say.
func (r *Review) Overview(session int) (engine.Overview, error) {
	return ask(r, session, one, "", func(c *engine.Catalog) (engine.Overview, error) { return c.Overview(), nil })
}

// Families lists families of versions.
func (r *Review) Families(session int, q engine.FamilyQuery) (engine.Page[engine.FamilyRow], error) {
	if !short(append(q.Orders, q.Text)...) {
		q.Limit = 0
	}
	return ask(r, session, q.Window, "", func(c *engine.Catalog) (engine.Page[engine.FamilyRow], error) { return c.Families(q) })
}

// Family returns one family with a page of its members.
func (r *Review) Family(session int, id string, w engine.Window) (engine.FamilyDetail, error) {
	return ask(r, session, w, id, func(c *engine.Catalog) (engine.FamilyDetail, error) { return c.Family(id, w) })
}

// FamilySteps lists what the documents state about their order.
func (r *Review) FamilySteps(session int, id string, w engine.Window) (engine.Page[engine.StepRow], error) {
	return ask(r, session, w, id, func(c *engine.Catalog) (engine.Page[engine.StepRow], error) { return c.FamilySteps(id, w) })
}

// Collections lists proposed groups.
func (r *Review) Collections(session int, q engine.CollectionQuery, w engine.Window) (engine.Page[engine.CollectionRow], error) {
	if !short(q.Text, q.State, q.Strength) || len(q.Kinds) > 50 {
		w.Limit = 0
	}
	return ask(r, session, w, "", func(c *engine.Catalog) (engine.Page[engine.CollectionRow], error) { return c.Collections(q, w) })
}

// Collection returns one proposed group with a page of its members.
func (r *Review) Collection(session int, id string, w engine.Window) (engine.CollectionDetail, error) {
	return ask(r, session, w, id, func(c *engine.Catalog) (engine.CollectionDetail, error) { return c.Collection(id, w) })
}

// Duplicates lists groups of equal files.
func (r *Review) Duplicates(session int, q engine.CopyQuery) (engine.Page[engine.CopyRow], error) {
	if !short(q.Text) {
		q.Limit = 0
	}
	return ask(r, session, q.Window, "", func(c *engine.Catalog) (engine.Page[engine.CopyRow], error) { return c.Duplicates(q) })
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
	Collections                    []engine.CollectionRow // the first of CollectionsInAll
	CollectionsInAll               int
	Unsettled                      []engine.OpenRow
	Previews                       []string // kinds worth asking for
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
		out := Evidence{Row: d.Row, Why: d.Analysis.FindingWhy, Check: p.Check, Abstain: p.Abstain, Support: p.Support, Conflicts: p.Conflicts, Unverified: p.Unverified, Alternatives: p.Alternatives, Kins: kins,
			Collections: d.Collections[:min(len(d.Collections), mostOffers)], CollectionsInAll: len(d.Collections), Unsettled: d.Unsettled[:min(len(d.Unsettled), mostOffers)]}
		if out.Previews, err = c.Previews(id); err != nil {
			return Evidence{}, err
		}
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

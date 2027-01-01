package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Names of files in a workspace besides those of app.Review.
const (
	JobFile     = "job.json"
	JournalFile = "journal"
	// UnfinishedDir holds reports of a scan that did not get to its end. A scan
	// that does moves them to their places together, so the reports of a
	// workspace always belong to one scan.
	UnfinishedDir = "unfinished"

	jobLock       = "job.lock"
	decisionsLock = "decisions.lock"
)

// JobSchema changes when a field changes its meaning.
const JobSchema = "job-1"

const recordNote = "The last scan of this folder and its settings. Private, because it holds paths."

// Record is what a workspace remembers of its last scan.
type Record struct {
	Schema string   `json:"schema"`
	Note   string   `json:"note"`
	Roots  []string `json:"roots"`
	Config Config   `json:"config"`
	Status Status   `json:"status"`
	// Parts were ready when the scan began. Without one of them, going on gives
	// less than the scan would have given.
	Parts []app.Part `json:"parts,omitempty"`
}

// Workspace is one private folder with the reports, the journal, the decisions
// and the plan for one collection of files.
type Workspace struct {
	app.Review
}

// At names a workspace. It creates nothing.
func At(dir string) Workspace { return Workspace{app.Review{Dir: dir}} }

// Record returns the last scan. A scan whose program ended before it did is
// Interrupted: run it again with the same settings to go on. ErrNotFound means
// that there was none, or that it was made before M8a.
func (w Workspace) Record() (Record, error) {
	r, err := w.stored()
	if err != nil {
		return r, err
	}
	if !r.Status.State.Final() {
		release, err := w.hold(jobLock)
		if errors.Is(err, ErrBusy) {
			return r, nil // it goes on, here or in another program
		}
		if err != nil {
			return r, err
		}
		release()
		r.Status.State = Interrupted
	}
	return r, nil
}

// stored is the record as it was written last.
func (w Workspace) stored() (Record, error) {
	var r Record
	b, err := os.ReadFile(w.File(JobFile))
	if errors.Is(err, os.ErrNotExist) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Schema != JobSchema {
		return r, fmt.Errorf("%q does not have the form %s", w.File(JobFile), JobSchema)
	}
	return r, nil
}

// held says whether a program works here, without writing anything. A scan
// makes the lock before its record, so a missing lock means that none does.
func (w Workspace) held() bool {
	f, err := os.OpenFile(w.File(jobLock), os.O_RDONLY, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	if utils.Lock(f) != nil {
		return true
	}
	utils.Unlock(f)
	return false
}

func (w Workspace) keep(r Record) error {
	r.Schema, r.Note = JobSchema, recordNote
	return utils.PrivateJSON(w.File(JobFile), r, true)
}

// Scanned says whether a scan or a build finished here.
func (w Workspace) Scanned() bool {
	_, err := os.Lstat(w.File(app.CollectionsFile))
	return err == nil
}

// hold makes sure that only one program does something at a time. The lock ends
// with the program, however that ends.
func (w Workspace) hold(name string) (release func(), err error) {
	path := w.File(name)
	if err := utils.CheckPath(path); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if utils.Lock(f) != nil {
		f.Close()
		return nil, ErrBusy
	}
	return func() { utils.Unlock(f); f.Close() }, nil
}

// patiently waits for a lock that others hold for moments only.
func (w Workspace) patiently(name string) (release func(), err error) {
	for range 50 {
		if release, err = w.hold(name); !errors.Is(err, ErrBusy) {
			return release, err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil, err
}

// unfinished is where a scan works.
func (w Workspace) unfinished() Workspace { return At(w.File(UnfinishedDir)) }

// reports are the results of a scan. Collections come last, because their
// presence says that all are there.
var reports = []string{app.NamesFile, app.RelationsFile, app.CombinedFileIn, app.CollectionsFile}

// clear removes the reports of an earlier attempt, and nothing else.
func (w Workspace) clear() error {
	entries, err := os.ReadDir(w.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if slices.Contains(reports, e.Name()) {
			if err := os.Remove(w.File(e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// settle moves the reports of a finished scan to their places.
func (w Workspace) settle() error {
	from := w.unfinished()
	// Without them the workspace counts as not scanned while it is mixed.
	if err := os.Remove(w.File(app.CollectionsFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, name := range reports {
		if err := utils.CheckPath(w.File(name)); err != nil {
			return err
		}
		if err := os.Rename(from.File(name), w.File(name)); err != nil {
			return err
		}
	}
	_ = os.Remove(from.Dir) // stays if it holds something else
	return nil
}

// Apart makes sure that a later scan does not analyse the reports.
func (w Workspace) Apart(roots []string) error {
	d, err := filepath.Abs(w.Dir)
	if err != nil {
		return err
	}
	for _, r := range roots {
		if rel, err := filepath.Rel(r, d); err == nil && filepath.IsLocal(rel) || within(d, r) {
			return SettingError{"workspace", fmt.Sprintf("%q is inside the files to analyse; choose another folder", w.Dir)}
		}
	}
	return nil
}

// within also finds a folder that has two paths, such as one on a drive letter
// that stands for a folder.
func within(dir, root string) bool {
	top, err := os.Lstat(root)
	if err != nil {
		return false
	}
	for {
		if st, err := os.Lstat(dir); err == nil && os.SameFile(st, top) {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// Abandon removes the folder if nothing is in it.
func (w Workspace) Abandon() { _ = os.Remove(w.Dir) }

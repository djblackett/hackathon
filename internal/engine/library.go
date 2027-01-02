package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Library is the folder in which a program keeps workspaces that nobody gave
// another place, and a list of those used last. The list holds paths and times
// only. What a workspace is about is read from the workspace.
type Library struct{ Dir string }

const (
	analysesDir  = "Analyses"
	recentFile   = "recent.json"
	recentLock   = "recent.lock"
	recentSchema = "recent-1"
	recentNote   = "Folders with results that were used last. Private, because it holds paths. Removing an entry deletes nothing else."
	mostRecent   = 30
)

// Visit is a workspace that was used.
type Visit struct {
	Dir  string    `json:"dir"`
	Used time.Time `json:"used"`
}

type recent struct {
	Schema string  `json:"schema"`
	Note   string  `json:"note"`
	Visits []Visit `json:"visits"`
}

// Analyses is the usual place for new workspaces.
func (l Library) Analyses() string { return filepath.Join(l.Dir, analysesDir) }

// Title names a scan after its folders and the day.
func Title(roots []string, now time.Time) string {
	name := "files"
	if len(roots) > 0 {
		root := filepath.Clean(roots[0])
		name = filepath.Base(root)
		if v := filepath.VolumeName(root); filepath.Dir(root) == root {
			name = "drive " + strings.Trim(v, `:\/`)
		}
	}
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, name)
	if letters := []rune(name); len(letters) > 40 {
		name = string(letters[:40])
	}
	if len(roots) > 1 {
		name += fmt.Sprintf(" and %d more", len(roots)-1)
	}
	return now.Format("2006-01-02") + " " + strings.TrimRight(name, ". ")
}

// Reserve makes a new, empty folder for a scan under parent. Two programs never
// get the same one. An existing folder is never used.
func Reserve(parent string, roots []string, now time.Time) (Workspace, error) {
	if err := utils.CheckPath(parent); err != nil {
		return Workspace{}, err
	}
	title := Title(roots, now)
	if err := At(filepath.Join(parent, title)).Apart(roots); err != nil {
		return Workspace{}, err // before anything is made among the files
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return Workspace{}, err
	}
	for n := 1; n < 1000; n++ {
		name := title
		if n > 1 {
			name = fmt.Sprintf("%s (%d)", title, n)
		}
		w := At(filepath.Join(parent, name))
		err := os.Mkdir(w.Dir, 0o700)
		if err == nil {
			return w, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return Workspace{}, err
		}
	}
	return Workspace{}, ErrExists
}

// Recent lists workspaces, the one used last first. A list that can't be read
// counts as empty, as nothing depends on it.
func (l Library) Recent() []Visit {
	r, _ := l.read()
	return r.Visits
}

func (l Library) read() (recent, error) {
	r := recent{}
	b, err := os.ReadFile(filepath.Join(l.Dir, recentFile))
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if json.Unmarshal(b, &r) != nil {
		return recent{}, nil // damaged, and replaced by the next visit
	}
	if r.Schema != recentSchema {
		return recent{}, fmt.Errorf("%s has the unknown form %q", recentFile, r.Schema)
	}
	r.Visits = slices.DeleteFunc(r.Visits, func(v Visit) bool { return !filepath.IsAbs(v.Dir) })
	return r, nil
}

// Remember puts a workspace at the head of the list.
func (l Library) Remember(w Workspace, now time.Time) error {
	dir, err := filepath.Abs(w.Dir)
	if err != nil {
		return err
	}
	return l.change(func(all []Visit) []Visit {
		all = append([]Visit{{dir, now}}, slices.DeleteFunc(all, func(v Visit) bool { return v.Dir == dir })...)
		return all[:min(len(all), mostRecent)]
	})
}

// Forget takes a workspace off the list. The folder stays as it is.
func (l Library) Forget(dir string) error {
	return l.change(func(all []Visit) []Visit { return slices.DeleteFunc(all, func(v Visit) bool { return v.Dir == dir }) })
}

func (l Library) change(how func([]Visit) []Visit) error {
	if err := utils.CheckPath(l.Dir); err != nil {
		return err
	}
	if err := os.MkdirAll(l.Dir, 0o700); err != nil {
		return err
	}
	release, err := At(l.Dir).patiently(recentLock)
	if err != nil {
		return err
	}
	defer release()
	r, err := l.read()
	if err != nil {
		return err // a later version keeps more there
	}
	r.Schema, r.Note, r.Visits = recentSchema, recentNote, how(r.Visits)
	return utils.PrivateJSON(filepath.Join(l.Dir, recentFile), r, true)
}

// Glance is what a workspace says about itself, without its reports.
type Glance struct {
	State  State     `json:"state,omitempty"` // empty without a record of a scan
	Roots  []string  `json:"roots,omitempty"`
	Found  int       `json:"found,omitempty"` // files, if that was counted
	Began  time.Time `json:"began,omitzero"`
	Ended  time.Time `json:"ended,omitzero"`
	Error  string    `json:"error,omitempty"`
	Result bool      `json:"result"` // reports of a finished scan
	Part   bool      `json:"part"`   // the analysis of a scan that did not finish
	// Problem is why the folder can't be used. Then the rest is empty.
	Problem string `json:"problem,omitempty"`
}

// Glance reads only the record and writes nothing, not even a lock.
func (w Workspace) Glance() Glance {
	if st, err := os.Lstat(w.Dir); err != nil || !st.IsDir() {
		return Glance{Problem: "The folder is not there any more, or its drive is not connected."}
	}
	if utils.CheckPath(w.Dir) != nil {
		return Glance{Problem: "A link leads to this folder, which is not followed."}
	}
	there := func(path string) bool {
		st, err := os.Lstat(path)
		return err == nil && st.Mode().IsRegular()
	}
	g := Glance{Result: there(w.File(app.NamesFile)), Part: there(w.unfinished().File(app.NamesFile))}
	r, err := w.stored()
	switch {
	case errors.Is(err, ErrNotFound):
		if !g.Result {
			return Glance{Problem: "There are no results in this folder."}
		}
		return g
	case err != nil:
		return Glance{Problem: "The record of this analysis is damaged, or a later version wrote it."}
	}
	g.State, g.Roots, g.Found, g.Began, g.Ended, g.Error = r.Status.State, r.Roots, r.Status.Counts.Found, r.Status.Began, r.Status.Ended, r.Status.Error
	// A scan publishes several files. Only the last marks a complete set.
	if r.Status.Kind == "scan" && g.Result {
		g.Result = there(w.File(app.CollectionsFile))
	}
	if !g.State.Final() && !w.held() {
		g.State = Interrupted
	}
	return g
}

// Resumption is what going on with a scan would mean.
type Resumption struct {
	Roots  []string `json:"roots"`
	Config Config   `json:"config"`
	// Problem is why it can't go on. A new scan may still be possible.
	Problem string `json:"problem,omitempty"`
	// Lost are parts that the scan had when it began and that are gone now.
	Lost []app.Part `json:"lost,omitempty"`
	// Far are folders on other computers. They were not looked at, as a record
	// that somebody else wrote could name any computer, and asking for a folder
	// there tells it who asks.
	Far []string `json:"far,omitempty"`
	// Replaces means that reports of an earlier scan are here. They stay until
	// the new ones are complete.
	Replaces bool `json:"replaces"`
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// Steps of a scan.
const (
	StepAnalyze = "analyze"
	StepRelate  = "relate"
	StepCombine = "combine"
	StepCollect = "collect"
)

// Request is a scan of files into a workspace.
type Request struct {
	Workspace Workspace
	Roots     []string // files and folders
	Config    Config
	// Replace allows the reports of an earlier scan to be replaced. Decisions
	// stay as far as they still fit, and a plan is never touched.
	Replace bool
}

// Check opens the files and says at most how much work a scan has, and which
// parts it can use. It writes nothing.
func (e *Engine) Check(ctx context.Context, roots []string, c Config) (Task[app.Analysis], error) {
	s, err := e.Analysis(c)
	if err != nil {
		return Task[app.Analysis]{}, err
	}
	if roots, err = selected(roots); err != nil {
		return Task[app.Analysis]{}, err
	}
	s.Plan = true
	return start(ctx, e, "check", []string{StepAnalyze}, app.StageOpen, func(ctx context.Context, j *Job) (out app.Analysis, err error) {
		s.Tell = j.progress
		err = j.step(StepAnalyze, func() error { out, err = app.Analyze(ctx, roots, s); return err })
		return out, err
	}), nil
}

// selected makes the chosen files independent of the present folder, so that
// the review can go on from another one.
func selected(roots []string) ([]string, error) {
	if len(roots) == 0 {
		return nil, SettingError{"files", "are needed: a file or a folder"}
	}
	var out []string
	for _, r := range roots {
		if _, err := os.Lstat(r); err != nil {
			return nil, err
		}
		a, err := filepath.Abs(r)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out, nil
}

// Scan analyses, relates and groups files. Everything it writes stays in the
// workspace. After a cancellation or an accident the journal holds the work of
// models and signatures, so the same request goes on from there; the reports of
// finished steps are in UnfinishedDir.
func (e *Engine) Scan(ctx context.Context, q Request) (Task[collect.Report], error) {
	none, w := Task[collect.Report]{}, q.Workspace
	s, err := e.Analysis(q.Config)
	if err != nil {
		return none, err
	}
	next := w.unfinished()
	r, err := q.Config.relations(next.File(app.NamesFile))
	if err != nil {
		return none, err
	}
	roots, err := selected(q.Roots)
	if err != nil {
		return none, err
	}
	if err := w.Apart(roots); err != nil {
		return none, err
	}
	if w.Scanned() && !q.Replace {
		return none, fmt.Errorf("a scan in %q: %w", w.Dir, ErrExists)
	}
	if err := w.Make(); err != nil {
		return none, err
	}
	// Who asks for the record of an interrupted job holds the lock for a moment.
	release, err := w.patiently(jobLock)
	if err != nil {
		return none, err
	}
	record := &Record{Roots: roots, Config: q.Config}
	t := start(ctx, e, "scan", []string{StepAnalyze, StepRelate, StepCombine, StepCollect}, app.StageVerify, func(ctx context.Context, j *Job) (out collect.Report, err error) {
		if err := next.Make(); err != nil {
			return out, err
		}
		if err := next.clear(); err != nil {
			return out, err
		}
		journal, err := vlm.OpenJournal(w.File(JournalFile))
		if err != nil {
			return out, fmt.Errorf("%w: %w", ErrJournal, err)
		}
		defer journal.Close()
		j.update(false, func(s *Status) { s.Kept = journal.Kept() + journal.Answers() })
		s.Journal, s.Tell, s.Count, s.Reuse = journal, j.progress, j.count, true
		s.Ready = func(parts []app.Part) { j.update(true, func(*Status) { record.Parts = parts }) }
		r.Journal, r.Tell = journal, j.progress
		if err := j.analyze(ctx, next, roots, s); err != nil {
			return out, err
		}
		if err := j.relate(ctx, next, r); err != nil {
			return out, err
		}
		if err := j.combine(ctx, next, s); err != nil {
			return out, err
		}
		err = j.step(StepCollect, func() error {
			out, err = app.Collect(ctx, app.CollectScan{Analyses: []string{next.File(app.NamesFile)}, Relations: next.File(app.RelationsFile), Combined: next.File(app.CombinedFileIn),
				Verify: app.VerifySize, Workers: s.Workers, Options: q.Config.collections(), Tell: j.progress})
			if err != nil {
				return err
			}
			if err := next.Write(app.CollectionsFile, out, true); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err // a cancelled scan replaces nothing
			}
			if err := present(roots); err != nil {
				return err
			}
			return w.settle()
		})
		if err != nil {
			return out, err
		}
		j.finished(app.CollectionsFile)
		j.warn(out.Incomplete...)
		return out, nil
	})
	t.remember(w, record)
	t.holds(release)
	return t, nil
}

// Resumption says whether and how the last scan of a workspace can go on. It
// always goes on with the folders and settings it was started with, as results
// of other settings do not belong together. It writes nothing.
func (e *Engine) Resumption(ctx context.Context, w Workspace) (Resumption, error) {
	r, err := w.stored()
	if err != nil {
		return Resumption{}, err
	}
	out := Resumption{Roots: r.Roots, Config: r.Config, Replaces: w.Scanned()}
	if !r.Status.State.Final() && w.held() {
		out.Problem = "It is still running, perhaps in another window."
		return out, nil
	}
	if r.Status.State == Completed {
		out.Problem = "It is complete. Start a new analysis to read the files again."
		return out, nil
	}
	s, err := e.Analysis(r.Config)
	if err != nil {
		out.Problem = "Its settings do not fit this version of the program."
		return out, nil
	}
	if len(r.Roots) == 0 || r.Status.Kind != "scan" {
		out.Problem = "It does not say which folders it was about."
		return out, nil
	}
	for _, root := range r.Roots {
		if utils.VolumeOf(root) == utils.VolumeNetwork {
			out.Far = append(out.Far, root)
			continue
		}
		if _, err := os.Lstat(root); err != nil {
			out.Problem = "A folder it was about cannot be reached. Connect its drive, or start a new analysis."
			return out, nil
		}
	}
	ready := readyParts(s.Inspect(ctx))
	for _, p := range r.Parts {
		if !slices.Contains(ready, p) {
			out.Lost = append(out.Lost, p)
		}
	}
	return out, nil
}

// present makes sure that the files were there to the end. Otherwise a drive
// that was pulled out would look like a folder of unreadable files.
func present(roots []string) error {
	for _, r := range roots {
		if _, err := os.Lstat(r); err != nil {
			return ErrSourceGone
		}
	}
	return nil
}

func readyParts(all []app.Component) (out []app.Part) {
	for _, c := range all {
		if c.State == "ready" {
			out = append(out, c.Part)
		}
	}
	return out
}

// remember keeps important changes of the job in the workspace.
func (j *Job) remember(w Workspace, r *Record) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.changed = func(s Status) {
		r.Status = s
		// A full disk also fails the reports, which say so.
		_ = w.keep(*r)
	}
	j.changed(j.status.clone())
}

func (j *Job) analyze(ctx context.Context, w Workspace, roots []string, s app.AnalyzeScan) error {
	return j.step(StepAnalyze, func() error {
		a, err := app.Analyze(ctx, roots, s)
		if a.Schema == "" {
			return err
		}
		if err != nil {
			j.update(true, func(s *Status) { s.Saving = true })
		} else {
			err = present(roots)
		}
		for _, x := range a.Components {
			if x.State != "ready" {
				j.limit(fmt.Sprintf("the part %s is %s: %s", x.Part, x.State, x.Detail))
			}
		}
		for cause, n := range a.Summary.LimitedFor {
			j.limit(fmt.Sprintf("%s: %d files", cause, n))
		}
		if a.PausedMS > 0 {
			j.limit(fmt.Sprintf("models waited %.0f s for free memory", float64(a.PausedMS)/1000))
		}
		// What a cancelled run has finished can be looked at as well.
		if werr := w.Write(app.NamesFile, a, true); werr != nil {
			return errors.Join(err, werr)
		}
		j.finished(app.NamesFile)
		return err
	})
}

func (j *Job) relate(ctx context.Context, w Workspace, s app.RelateScan) error {
	return j.step(StepRelate, func() error {
		// The limit covers signatures and indexes. This makes the runtime collect
		// garbage sooner instead of growing past it.
		defer debug.SetMemoryLimit(debug.SetMemoryLimit(int64(s.Memory+256) << 20))
		r, err := app.Relate(ctx, nil, s)
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return err
		}
		if m := r.Memory; m != nil && m.Asked > 0 {
			j.limit(fmt.Sprintf("%d of %d MB were used to compare files, because little memory was free", m.MB, m.Asked))
		}
		if err := w.Write(app.RelationsFile, r, true); err != nil {
			return err
		}
		j.finished(app.RelationsFile)
		return nil
	})
}

func (j *Job) combine(ctx context.Context, w Workspace, s app.AnalyzeScan) error {
	return j.step(StepCombine, func() error {
		c, err := app.Combine(ctx, app.CombineScan{Analyses: []string{w.File(app.NamesFile)}, Relations: w.File(app.RelationsFile), Limit: s.Limit, ASCII: s.ASCII, Verify: app.VerifySize, Workers: s.Workers, Tell: j.progress})
		if err != nil {
			return err
		}
		if err := w.Write(app.CombinedFileIn, c.Compact(), true); err != nil {
			return err
		}
		j.finished(app.CombinedFileIn)
		return nil
	})
}

// Rebuild groups files from finished reports. Empty fields mean the reports of
// the workspace.
type Rebuild struct {
	Workspace   Workspace
	Analyses    []string
	Relations   string
	Combined    string
	Verify      app.Verify
	Workers     int
	ASCII       bool
	Experiments Experiments
}

// Group makes the collections of a workspace again. They follow from the
// reports alone, so they are replaced.
func (e *Engine) Group(ctx context.Context, b Rebuild) (Task[collect.Report], error) {
	w := b.Workspace
	s := app.CollectScan{Analyses: b.Analyses, Relations: b.Relations, Combined: b.Combined, Verify: b.Verify, Workers: b.Workers,
		Options: collect.Options{Transactions: b.Experiments.Transactions, Identifying: b.Experiments.Identifying, ASCII: b.ASCII}}
	if len(s.Analyses) == 0 {
		s.Analyses = []string{w.File(app.NamesFile)}
	}
	if s.Relations == "" {
		s.Relations = w.File(app.RelationsFile)
	}
	if s.Combined == "" && len(b.Analyses) == 0 {
		if _, err := os.Lstat(w.File(app.CombinedFileIn)); err == nil {
			s.Combined = w.File(app.CombinedFileIn)
		}
	}
	return start(ctx, e, "group", []string{StepCollect}, app.StageVerify, func(ctx context.Context, j *Job) (out collect.Report, err error) {
		s.Tell = j.progress
		err = j.step(StepCollect, func() error {
			if out, err = app.Collect(ctx, s); err != nil {
				return err
			}
			if err := w.Make(); err != nil {
				return err
			}
			release, err := w.patiently(jobLock)
			if err != nil {
				return err
			}
			defer release()
			return w.Write(app.CollectionsFile, out, true)
		})
		if err != nil {
			return out, err
		}
		j.finished(app.CollectionsFile)
		j.warn(out.Incomplete...)
		return out, nil
	}), nil
}

// Discard removes the reports of a scan that did not finish. The journal and
// everything else stay.
func (w Workspace) Discard() error {
	release, err := w.patiently(jobLock)
	if err != nil {
		return err
	}
	defer release()
	next := w.unfinished()
	if err := next.clear(); err != nil {
		return err
	}
	if err := os.Remove(next.Dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return utils.CheckPath(w.Dir)
}

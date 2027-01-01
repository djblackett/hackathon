package bridge

//lint:file-ignore ST1005 a person reads these errors in the window

import (
	"errors"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
)

// Progress is what the engine says about a job at one moment. The page asks for
// it, a few times a second at most, so nothing can flood the page, and an
// answer always names its job.
type Progress struct {
	Job   int
	State engine.State
	Over  bool
	Steps []engine.Step

	Stage app.Stage
	Done  int
	Total int // 0 while it is unknown
	More  bool

	Counts app.Counts
	Kept   int  // results that an earlier run had finished
	Saving bool // a stopped job writes down what it finished

	Seconds      int // since the start
	StageSeconds int
	LeftSeconds  int // of the present stage, at its pace; -1 if unknown
	StopSeconds  int // since stopping was asked for, or how long it took

	Roots    []string
	Place    string
	Workers  int
	Warnings []string
	Limits   []string
	Problem  string // why it failed, without private details

	Results bool // of this job, complete
	Part    bool // its unfinished part can be looked at
	GoOn    bool // it can go on
	Known   int  // its number in the list of earlier ones

	Closing bool // the person wants to close the window while it runs
}

const mostWarnings = 20

// Progress returns the state of a job that this window started.
func (d *Desk) Progress(id int) (Progress, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	j := d.job
	if j == nil || j.id != id {
		return Progress{}, errNoJob
	}
	now := d.now()
	d.polled = now
	s := j.task.Status()
	p := Progress{Job: id, State: s.State, Over: s.State.Final(), Steps: s.Steps, Stage: s.Stage, Done: s.Done, Total: s.Total, More: s.MoreToCome, Counts: s.Counts, Kept: s.Kept, Saving: s.Saving, LeftSeconds: -1,
		Roots: j.roots, Place: j.w.Dir, Workers: j.conf.Preferences.Workers, Warnings: s.Warnings[:min(len(s.Warnings), mostWarnings)], Limits: s.Limits[:min(len(s.Limits), mostWarnings)], Known: d.number(j.w.Dir), Closing: !d.closing.IsZero()}
	end := now
	if p.Over {
		end = s.Ended
	}
	seconds := func(from, to time.Time) int {
		if from.IsZero() {
			return 0
		}
		return int(max(0, to.Sub(from)) / time.Second)
	}
	p.Seconds, p.StageSeconds, p.StopSeconds = seconds(s.Began, end), seconds(s.StageSince, end), seconds(s.CancelRequested, end)
	// Comparing pictures finds its work as it goes, so its pace says nothing.
	if left, ok := s.Left(now); ok && s.Stage != app.StageLooks {
		p.LeftSeconds = int(left / time.Second)
	}
	if p.Over {
		g := j.w.Glance()
		p.Results = s.State == engine.Completed || s.State == engine.Warned
		p.Part, p.GoOn = !p.Results && g.Part, !p.Results
		err := j.task.Err()
		switch {
		case err == nil || errors.Is(err, engine.ErrCancelled):
		case errors.Is(err, engine.ErrSourceGone):
			p.Problem = "A folder went away while it was read. Connect its drive again and go on."
		case errors.Is(err, engine.ErrJournal):
			p.Problem, p.GoOn = "The record of finished work is damaged or in use, so this analysis can't go on. Start a new one; nothing here was changed.", false
		default:
			p.Problem = "It stopped because of an error, perhaps a full or missing drive. What the program noted is in job.json in the folder of the results."
		}
	}
	return p, nil
}

// Doing lists what a job does and can't do, as it was found at its start.
func (d *Desk) Doing(id int) ([]engine.Ability, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.job == nil || d.job.id != id {
		return nil, errNoJob
	}
	return d.job.can, nil
}

// Stop asks a job to end. It returns at once, and Progress says when it has.
func (d *Desk) Stop(id int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.job == nil || d.job.id != id {
		return errNoJob
	}
	d.job.task.Cancel()
	return nil
}

// Results closes what is open and shows what a job has made.
func (d *Desk) Results(id int) (*Summary, error) {
	p, err := d.Progress(id)
	if err != nil {
		return nil, err
	}
	if !p.Results && !p.Part {
		return nil, errors.New("There are no results to show.")
	}
	return d.review.turnTo(p.Place, !p.Results)
}

// ---- the end of the program

// unanswered is how long the page has to show its question. Without it a page
// that hangs would keep the window open for ever.
const unanswered = 3 * time.Second

// MayClose is asked when a person closes the window. While an analysis runs the
// answer is no, and the page asks what to do. It is not bound.
func MayClose(d *Desk) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.starting && !d.job.active() {
		return true
	}
	now := d.now()
	if !d.closing.IsZero() && !d.polled.After(d.closing) && now.Sub(d.closing) > unanswered {
		return true // the job is stopped by ServiceShutdown
	}
	if d.closing.IsZero() {
		d.closing = now
	}
	return false
}

// AnswerClosing goes on working, or stops the job, waits for its end and then
// closes the program.
func (d *Desk) AnswerClosing(stop bool) {
	d.mu.Lock()
	j := d.job
	d.closing = time.Time{}
	d.mu.Unlock()
	if !stop {
		return
	}
	if j != nil {
		j.task.Cancel()
		select {
		case <-j.task.Done():
		case <-time.After(shutdownTime):
		}
	}
	if d.ask.Quit != nil {
		d.ask.Quit()
	}
}

// shutdownTime is how long the end of the program waits for a job. The system
// ends the workers with this process in any case.
const shutdownTime = 10 * time.Second

// ServiceShutdown is called when the program ends.
func (d *Desk) ServiceShutdown() error {
	d.stopCounting(0)
	d.mu.Lock()
	j := d.job
	d.mu.Unlock()
	if j != nil {
		j.task.Cancel()
		select {
		case <-j.task.Done():
		case <-time.After(shutdownTime):
		}
	}
	return nil
}

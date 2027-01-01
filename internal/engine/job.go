package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
)

// State of a job. There is no pause: a job that was cancelled is started again
// and takes finished work from the journal.
type State string

const (
	Pending     State = "pending"    // waits for its turn
	Preparing   State = "preparing"  // checks settings and opens the workspace
	Running     State = "running"    // reads files or writes results
	Cancelling  State = "cancelling" // finishes what cannot be cut off
	Completed   State = "completed"
	Warned      State = "completed-with-warnings" // valid, and something was left out
	Failed      State = "failed"
	Cancelled   State = "cancelled"
	Interrupted State = "interrupted" // its program ended before it did
)

// Final says that a job does nothing any more.
func (s State) Final() bool {
	return slices.Contains([]State{Completed, Warned, Failed, Cancelled, Interrupted}, s)
}

// Step is one part of a job, in the order of its work.
type Step struct {
	Name   string `json:"name"`
	State  string `json:"state"` // waiting, running, done or stopped
	Millis int64  `json:"millis,omitempty"`
}

// Status is what a job can tell at any moment.
type Status struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	State State  `json:"state"`
	Steps []Step `json:"steps"`

	// Stage is the work of the moment. Done and Total count its files, and are
	// exact. MoreToCome means that later stages decide only then how much they
	// have to do, so no share of the whole job can be given.
	Stage app.Stage `json:"stage,omitempty"`
	Done  int       `json:"done"`
	Total int       `json:"total"`
	// Total may still grow within a stage that finds its work as it goes.
	MoreToCome bool      `json:"moreToCome"`
	StageSince time.Time `json:"stageSince,omitzero"`

	// Counts is about opening the files, the first work of a scan.
	Counts app.Counts `json:"counts,omitzero"`
	// Kept is how many results of an earlier run the journal held at the start.
	// Those of files that are still the same are not made again.
	Kept int `json:"kept,omitempty"`
	// Saving means that a cancelled job has no workers any more and writes down
	// what was finished.
	Saving bool `json:"saving,omitempty"`

	// Finished names results that can be read, also after a failure.
	Finished []string `json:"finished,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	Error    string   `json:"error,omitempty"`
	// Limits says what was decided because of time, memory or missing parts.
	Limits []string `json:"limits,omitempty"`

	Began           time.Time `json:"began"`
	Ended           time.Time `json:"ended,omitzero"`
	CancelRequested time.Time `json:"cancelRequested,omitzero"`
}

// Left estimates the rest of the present stage from its pace. It is false when
// that is not known yet.
func (s Status) Left(now time.Time) (time.Duration, bool) {
	spent := now.Sub(s.StageSince)
	if s.State != Running || s.Done == 0 || s.Done >= s.Total || spent < 3*time.Second {
		return 0, false
	}
	return spent / time.Duration(s.Done) * time.Duration(s.Total-s.Done), true
}

func (s Status) clone() Status {
	s.Steps, s.Finished, s.Warnings, s.Limits = slices.Clone(s.Steps), slices.Clone(s.Finished), slices.Clone(s.Warnings), slices.Clone(s.Limits)
	return s
}

// Job is work that goes on in the background.
type Job struct {
	cancel context.CancelFunc
	done   chan struct{}

	mu       sync.Mutex
	status   Status
	err      error
	watchers map[chan Status]bool
	changed  func(Status) // keeps important changes, may be nil
	release  func()       // gives the folder free, may be nil
	last     app.Stage    // of the last step
}

// Task is a job with a result.
type Task[T any] struct {
	*Job
	result *T
}

// Result waits for the end. A cancelled or failed job can have a partial
// result beside its error.
func (t Task[T]) Result() (T, error) {
	<-t.done
	return *t.result, t.Err()
}

// ErrCancelled is the error of a job that was cancelled.
var ErrCancelled = errors.New("cancelled; finished work was kept where a journal allows it")

func start[T any](ctx context.Context, e *Engine, kind string, steps []string, last app.Stage, work func(context.Context, *Job) (T, error)) Task[T] {
	ctx, cancel := context.WithCancel(ctx)
	j := &Job{cancel: cancel, last: last, done: make(chan struct{}), watchers: map[chan Status]bool{},
		status: Status{ID: rand.Text()[:12], Kind: kind, State: Pending, Began: time.Now(), Steps: make([]Step, len(steps)), MoreToCome: true}}
	for i, s := range steps {
		j.status.Steps[i] = Step{Name: s, State: "waiting"}
	}
	t := Task[T]{j, new(T)}
	go func() {
		defer cancel()
		select {
		case e.turn <- struct{}{}:
		case <-ctx.Done():
			j.finish(ctx.Err())
			return
		}
		err := func() (err error) {
			defer func() {
				// A defect in one job must not end a program with other work.
				if r := recover(); r != nil {
					err = fmt.Errorf("internal error: %v", r)
				}
			}()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			j.update(true, func(s *Status) { s.State = Preparing })
			*t.result, err = work(ctx, j)
			return err
		}()
		<-e.turn
		j.finish(err)
	}()
	return t
}

// Cancel asks the job to stop and returns at once. Nothing is published
// because of it.
func (j *Job) Cancel() {
	j.update(true, func(s *Status) {
		if !s.State.Final() && s.State != Cancelling {
			s.CancelRequested = time.Now()
			if s.State != Pending {
				s.State = Cancelling
			}
		}
	})
	j.cancel()
}

// Done is closed when the job has ended.
func (j *Job) Done() <-chan struct{} { return j.done }

// Err is nil for a job that goes on or completed, with or without warnings.
func (j *Job) Err() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.err
}

// Wait returns the last status.
func (j *Job) Wait() Status {
	<-j.done
	return j.Status()
}

// Status returns the present state.
func (j *Job) Status() Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status.clone()
}

// Watch sends the status whenever it changes, and closes the channel after the
// last one. A slow reader misses what is in between and never slows the job.
// Call stop to end it earlier.
func (j *Job) Watch() (changes <-chan Status, stop func()) {
	c := make(chan Status, 1)
	j.mu.Lock()
	defer j.mu.Unlock()
	c <- j.status.clone()
	if j.status.State.Final() {
		close(c)
		return c, func() {}
	}
	j.watchers[c] = true
	return c, func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.watchers[c] {
			delete(j.watchers, c)
			close(c)
		}
	}
}

// update changes the status. Important changes are also kept.
func (j *Job) update(important bool, change func(*Status)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.State.Final() {
		return
	}
	change(&j.status)
	j.tell(important)
}

func (j *Job) tell(important bool) {
	s := j.status.clone()
	for c := range j.watchers {
		select { // the newest replaces one that nobody read
		case <-c:
		default:
		}
		c <- s
	}
	if important && j.changed != nil {
		j.changed(s)
	}
}

func (j *Job) finish(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := &j.status
	s.Ended, s.MoreToCome, s.Saving = time.Now(), false, false
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		s.State, j.err = Cancelled, ErrCancelled
	case err != nil:
		s.State, s.Error, j.err = Failed, err.Error(), err
	case len(s.Warnings) > 0:
		s.State = Warned
	default:
		s.State = Completed
	}
	for i := range s.Steps {
		if s.Steps[i].State == "running" {
			s.Steps[i].State = "stopped"
		}
	}
	// First the record, then the lock, and only then everybody who waits. Who
	// hears of the end may begin the next job in the same folder at once.
	if j.changed != nil {
		j.changed(j.status.clone())
	}
	if j.release != nil {
		j.release()
	}
	j.tell(false)
	for c := range j.watchers {
		close(c)
	}
	j.watchers = nil
	close(j.done)
}

// holds gives the job a lock, which it releases before it says that it is done.
// The lock is held until the record tells how the job ended.
func (j *Job) holds(release func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.State.Final() {
		release()
		return
	}
	j.release = release
}

// step runs one step.
func (j *Job) step(name string, do func() error) error {
	begin := time.Now()
	mark := func(state string, took time.Duration) {
		j.update(true, func(s *Status) {
			if s.State == Preparing {
				s.State = Running
			}
			for i := range s.Steps {
				if s.Steps[i].Name == name {
					s.Steps[i].State, s.Steps[i].Millis = state, took.Milliseconds()
				}
			}
		})
	}
	mark("running", 0)
	if err := do(); err != nil {
		mark("stopped", time.Since(begin))
		return err
	}
	mark("done", time.Since(begin))
	return nil
}

// progress is given to the pipelines, whose workers finish out of order.
func (j *Job) progress(stage app.Stage, done, total int) {
	j.update(false, func(s *Status) {
		if stage != s.Stage {
			s.Stage, s.Done, s.StageSince = stage, 0, time.Now()
		}
		s.Done, s.Total = max(s.Done, done), total
		s.MoreToCome = stage != j.last || s.Steps[len(s.Steps)-1].State != "running"
	})
}

func (j *Job) count(c app.Counts) {
	j.update(false, func(s *Status) { s.Counts = c })
}

func (j *Job) warn(why ...string) {
	if len(why) > 0 {
		j.update(false, func(s *Status) { s.Warnings = append(s.Warnings, why...) })
	}
}

func (j *Job) limit(what string) {
	j.update(false, func(s *Status) { s.Limits = append(s.Limits, what) })
}

func (j *Job) finished(what string) {
	j.update(true, func(s *Status) { s.Finished = append(s.Finished, what) })
}

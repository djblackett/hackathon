package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
)

func run(t *testing.T, e *Engine, steps []string, work func(context.Context, *Job) (int, error)) Task[int] {
	t.Helper()
	return start(t.Context(), e, "test", steps, app.StageRead, work)
}

func TestAJobTellsHowItEnded(t *testing.T) {
	e := New(Models{})
	for name, c := range map[string]struct {
		work func(context.Context, *Job) (int, error)
		want State
	}{
		"completed": {func(_ context.Context, j *Job) (int, error) {
			return 1, j.step("a", func() error { return j.step("b", func() error { return nil }) })
		}, Completed},
		"warned": {func(_ context.Context, j *Job) (int, error) { j.warn("one file was left out"); return 1, nil }, Warned},
		"failed": {func(_ context.Context, j *Job) (int, error) {
			return 1, j.step("a", func() error { return errors.New("full") })
		}, Failed},
		"defect":    {func(context.Context, *Job) (int, error) { panic("oh") }, Failed},
		"cancelled": {func(context.Context, *Job) (int, error) { return 1, context.Canceled }, Cancelled},
	} {
		x := run(t, e, []string{"a", "b"}, c.work)
		n, err := x.Result()
		s := x.Status()
		if s.State != c.want || (err == nil) != (c.want == Completed || c.want == Warned) || s.Ended.IsZero() || s.MoreToCome || !s.State.Final() {
			t.Errorf("%s: %+v, %v", name, s, err)
		}
		if name != "defect" && n != 1 {
			t.Errorf("%s: a partial result was lost", name)
		}
		if name == "failed" && (s.Steps[0].State != "stopped" || s.Steps[1].State != "waiting" || s.Error != "full") {
			t.Errorf("%+v", s)
		}
		if name == "completed" && (s.Steps[0].State != "done" || s.Steps[1].State != "done") {
			t.Errorf("%+v", s)
		}
	}
}

func TestJobsTakeTurns(t *testing.T) {
	e := New(Models{})
	begun, end := make(chan bool), make(chan bool)
	first := run(t, e, []string{"a"}, func(context.Context, *Job) (int, error) { begun <- true; <-end; return 1, nil })
	<-begun
	second := run(t, e, []string{"a"}, func(context.Context, *Job) (int, error) { return 2, nil })
	third := run(t, e, []string{"a"}, func(context.Context, *Job) (int, error) { return 3, nil })
	third.Cancel()
	if s := third.Wait(); s.State != Cancelled || s.CancelRequested.IsZero() {
		t.Errorf("a waiting job was not cancelled: %+v", s)
	}
	if s := second.Status(); s.State != Pending {
		t.Errorf("%+v", s)
	}
	close(end)
	if n, err := second.Result(); n != 2 || err != nil {
		t.Error(n, err)
	}
	if first.Status().State != Completed {
		t.Error("the first job was disturbed")
	}
}

func TestCancellingIsVisibleAndLasts(t *testing.T) {
	e := New(Models{})
	begun := make(chan bool)
	x := run(t, e, []string{"a"}, func(ctx context.Context, j *Job) (int, error) {
		return 0, j.step("a", func() error {
			begun <- true
			<-ctx.Done()
			if s := j.Status(); s.State != Cancelling {
				t.Errorf("%+v", s)
			}
			j.progress(app.StageRead, 1, 2) // a late worker
			return ctx.Err()
		})
	})
	<-begun
	x.Cancel()
	x.Cancel()
	if _, err := x.Result(); !errors.Is(err, ErrCancelled) || x.Status().State != Cancelled {
		t.Errorf("%v %+v", err, x.Status())
	}
	x.Cancel()
	if x.Status().State != Cancelled {
		t.Error("a finished job changed")
	}
}

func TestProgressIsExactPerStageOnly(t *testing.T) {
	e := New(Models{})
	x := run(t, e, []string{"a", "b"}, func(_ context.Context, j *Job) (int, error) {
		look := func(stage app.Stage, done, total, want int, more bool) {
			t.Helper()
			j.progress(stage, done, total)
			if s := j.Status(); s.Done != want || s.Total != total || s.MoreToCome != more || s.State != Running {
				t.Errorf("%+v", s)
			}
		}
		_ = j.step("a", func() error {
			look(app.StageOpen, 3, 9, 3, true)
			look(app.StageOpen, 2, 9, 3, true) // out of order
			look(app.StageRead, 1, 2, 1, true) // the last stage, but not yet of the last step
			return nil
		})
		return 0, j.step("b", func() error { look(app.StageRead, 2, 2, 2, false); return nil })
	})
	x.Wait()
}

func TestASlowWatcherSeesTheEnd(t *testing.T) {
	e := New(Models{})
	go1 := make(chan bool)
	x := run(t, e, []string{"a"}, func(_ context.Context, j *Job) (int, error) {
		<-go1
		return 0, j.step("a", func() error {
			for i := range 5000 {
				j.progress(app.StageRead, i, 5000)
			}
			return nil
		})
	})
	slow, stop := x.Watch()
	defer stop()
	gone, leave := x.Watch()
	leave()
	leave()
	for range gone { // is closed
	}
	close(go1)
	x.Wait()
	var last Status
	n := 0
	for s := range slow {
		last = s
		n++
	}
	if n > 2 || last.State != Completed {
		t.Errorf("%d changes, the last was %+v", n, last)
	}
	late, stop := x.Watch()
	defer stop()
	if s := <-late; s.State != Completed {
		t.Errorf("%+v", s)
	}
	if _, open := <-late; open {
		t.Error("the channel of a finished job stays open")
	}
}

func TestTheRestIsEstimatedOnlyWhenKnown(t *testing.T) {
	at := time.Unix(1000, 0)
	s := Status{State: Running, Done: 10, Total: 30, StageSince: at}
	if left, ok := s.Left(at.Add(10 * time.Second)); !ok || left != 20*time.Second {
		t.Error(left, ok)
	}
	for _, x := range []Status{{State: Running, Total: 30, StageSince: at}, {State: Cancelling, Done: 10, Total: 30, StageSince: at}, {State: Running, Done: 30, Total: 30, StageSince: at}} {
		if _, ok := x.Left(at.Add(10 * time.Second)); ok {
			t.Errorf("%+v", x)
		}
	}
	if _, ok := s.Left(at.Add(time.Second)); ok {
		t.Error("an estimate from one second")
	}
}

// Who waits for a scan may begin the next one at once. The lock of the folder
// was given up by another goroutine after the end was told, and a start in
// between failed as if another program were at work.
func TestTheFolderIsFreeWhenAJobHasEnded(t *testing.T) {
	e := New(Models{})
	w := At(t.TempDir())
	for range 2000 {
		release, err := w.hold(jobLock)
		if err != nil {
			t.Fatal("the folder is still locked after the end: ", err)
		}
		j := start(t.Context(), e, "test", nil, "", func(context.Context, *Job) (int, error) { return 0, nil })
		j.holds(release)
		<-j.Done()
	}
}

// Asking how an interrupted job stands must not keep the next one from starting.
func TestAskingForTheRecordStopsNoScan(t *testing.T) {
	e, p := without(t), recovered(t)
	scanned(t, e, p, nil)
	if err := p.w.keep(Record{Status: Status{State: Running}}); err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_, _ = p.w.Record()
			}
		}
	}()
	scanned(t, e, p, func(q *Request) { q.Replace = true })
	close(stop)
	<-done
}

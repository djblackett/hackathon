package app

import (
	"context"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/resources"
)

// Cause is why optional work was not started. None of these is a failure of a
// file: the same command can do the work later.
type Cause string

const (
	CauseNone      Cause = ""
	CauseTime      Cause = "time"      // the time for the whole run is used up
	CauseFileTime  Cause = "file-time" // the time for this file is used up
	CausePictures  Cause = "pictures"  // the number of pictures to describe is used up
	CauseMemory    Cause = "memory"    // the computer has too little left
	CauseSize      Cause = "size"      // the file is larger than local extraction reads
	CauseCancelled Cause = "cancelled"
)

func (c Cause) String() string {
	return map[Cause]string{
		CauseTime:      "the time limit for the run was reached",
		CauseFileTime:  "the time limit for one file was reached",
		CausePictures:  "the limit of pictures to describe was reached",
		CauseMemory:    "too little memory or disk space was free",
		CauseSize:      "the file is larger than local extraction reads",
		CauseCancelled: "the run was cancelled",
	}[c]
}

const (
	memoryEvery = 20 * time.Second // asking Windows takes half a second
	patience    = time.Minute
)

// gate decides whether another piece of work may start. A nil gate only
// watches for cancellation. Work that has started is left to its own limits.
type gate struct {
	until time.Time      // zero for no limit
	floor resources.Free // zero fields are not checked
	free  func(context.Context) resources.Free
	wait  time.Duration // how long to hope for memory

	mu      sync.Mutex
	checked time.Time
	shut    Cause
	short   string // what was missing
	Paused  time.Duration
}

// enter returns why nothing more may start. heavy work also needs memory. It
// waits a little for memory to come free, and stops for good after that.
func (g *gate) enter(ctx context.Context, heavy bool) Cause {
	if ctx.Err() != nil {
		return CauseCancelled
	}
	if g == nil {
		return CauseNone
	}
	if g.late() {
		return CauseTime
	}
	if !heavy {
		return CauseNone
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.shut != CauseNone || time.Since(g.checked) < memoryEvery {
		return g.shut
	}
	for begin := time.Now(); ; {
		g.short = g.free(ctx).Short(g.floor)
		g.checked = time.Now()
		waited := time.Since(begin)
		if g.short == "" {
			g.Paused += waited
			return CauseNone
		}
		if waited >= g.wait {
			g.Paused += waited
			g.shut = CauseMemory
			return g.shut
		}
		select {
		case <-ctx.Done():
			return CauseCancelled
		case <-time.After(min(5*time.Second, g.wait/4+time.Millisecond)):
		}
		if g.late() {
			return CauseTime
		}
	}
}

func (g *gate) late() bool { return g != nil && !g.until.IsZero() && !time.Now().Before(g.until) }

// left is the time that remains, or zero when there is no limit.
func (g *gate) left() time.Duration {
	if g == nil || g.until.IsZero() {
		return 0
	}
	return max(time.Nanosecond, time.Until(g.until))
}

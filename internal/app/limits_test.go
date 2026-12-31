package app

import (
	"context"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
)

func TestGate(t *testing.T) {
	ctx := t.Context()
	var none *gate
	if c := none.enter(ctx, true); c != CauseNone {
		t.Errorf("no limits: %q", c)
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if c := none.enter(done, false); c != CauseCancelled {
		t.Errorf("cancelled: %q", c)
	}
	late := &gate{until: time.Now().Add(-time.Second)}
	if c := late.enter(ctx, false); c != CauseTime || late.left() <= 0 {
		t.Errorf("late: %q, %v left", c, late.left())
	}
	if (&gate{}).left() != 0 {
		t.Error("no limit must stay no limit")
	}

	// Memory comes back while waiting, and is not measured for every file.
	measured := 0
	g := &gate{floor: resources.Free{Memory: 10}, wait: time.Second, free: func(context.Context) resources.Free {
		measured++
		return resources.Free{Memory: 5 * measured, Commit: resources.Unknown, Disk: resources.Unknown, GPU: resources.Unknown}
	}}
	if c := g.enter(ctx, false); c != CauseNone || measured != 0 {
		t.Errorf("light work needs no memory: %q", c)
	}
	for range 5 {
		if c := g.enter(ctx, true); c != CauseNone {
			t.Errorf("memory came back: %q", c)
		}
	}
	if measured != 2 || g.Paused <= 0 {
		t.Errorf("measured %d times, paused %v", measured, g.Paused)
	}

	// It does not come back. The gate stays shut without waiting again.
	g = &gate{floor: resources.Free{Memory: 10}, wait: 5 * time.Millisecond, free: func(context.Context) resources.Free { return resources.Free{Memory: 1} }}
	if c := g.enter(ctx, true); c != CauseMemory {
		t.Errorf("%q", c)
	}
	g.wait = time.Hour
	if c := g.enter(ctx, true); c != CauseMemory {
		t.Errorf("%q", c)
	}
	// The end of the run counts while waiting too.
	g = &gate{floor: resources.Free{Memory: 10}, wait: time.Hour, until: time.Now().Add(20 * time.Millisecond), free: func(context.Context) resources.Free {
		time.Sleep(30 * time.Millisecond)
		return resources.Free{Memory: 1}
	}}
	begin := time.Now()
	g.wait = 100 * time.Millisecond
	if c := g.enter(ctx, true); c != CauseTime || time.Since(begin) > 10*time.Second {
		t.Errorf("%q after %v", c, time.Since(begin))
	}
	for _, c := range []Cause{CauseTime, CauseFileTime, CausePictures, CauseMemory, CauseCancelled} {
		if c.String() == "" {
			t.Errorf("%q has no explanation", string(c))
		}
	}
}

func TestALimitIsNoDamage(t *testing.T) {
	for status, want := range map[evidence.ImageStatus][2]bool{ // damaged, not read
		evidence.ImageDecoded: {}, evidence.ImagePartial: {true, false}, evidence.ImageDamaged: {true, false}, evidence.ImageLimited: {false, true}, evidence.ImageUnsupported: {false, true},
	} {
		u := &unit{picture: &evidence.ImageAnalysis{Status: status}}
		if d, n := damage(u), notRead(u); (d != "") != want[0] || (n != "") != want[1] {
			t.Errorf("%s: damage %q, not read %q", status, d, n)
		}
	}
	var u unit
	u.Observations = &evidence.Observations{Limit: "the inner files are too large"}
	if d, n := damage(&u), notRead(&u); d != "" || n == "" {
		t.Errorf("damage %q, not read %q", d, n)
	}
}

package engine

import (
	"context"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest/corpus"
	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
)

// TestMeasureContained compares ordinary and contained previews of the same
// made-up files, by turns, so that a busy moment meets both. It only reports.
// Run it alone: MEASURE_CONTAINED=1 go test -run TestMeasureContained -v
func TestMeasureContained(t *testing.T) {
	if os.Getenv("MEASURE_CONTAINED") == "" {
		t.Skip("set MEASURE_CONTAINED=1")
	}
	t.Setenv("FILE_REVIEW_CONTAINED", "1")
	if r := Containment(t.Context()); !r.Ready {
		t.Skip(r.Why)
	}
	c, _, id := shown(t, map[string][]byte{"small.png": corpus.PNG(320, 200), "large.jpg": corpus.JPEG(6000, 4000), "letter.docx": partstest.Docx("The harbour office writes again."), "paper.pdf": corpus.PDF("0 0 300 200", "", 3)})
	picture := func(name string) func(context.Context) error {
		key := id(name)
		return func(ctx context.Context) error { _, err := c.Picture(ctx, key, 800); return err }
	}
	text := func(name string) func(context.Context) error {
		key := id(name)
		return func(ctx context.Context) error { _, err := c.Text(ctx, key); return err }
	}
	paper := id("paper.pdf")
	cases := []struct {
		name string
		n    int
		do   func(context.Context) error
	}{
		{"small picture", 25, picture("small.png")}, {"large picture", 7, picture("large.jpg")},
		{"text of a docx", 25, text("letter.docx")}, {"text of a pdf", 25, text("paper.pdf")},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases, struct {
			name string
			n    int
			do   func(context.Context) error
		}{"page", 15, func(ctx context.Context) error { _, err := c.Page(ctx, paper, 1, 800); return err }})
	}
	sum := func(d []time.Duration) (middle, worst time.Duration) {
		if len(d) == 0 {
			return 0, 0
		}
		slices.Sort(d)
		return d[len(d)/2].Round(100 * time.Microsecond), d[len(d)-1].Round(100 * time.Microsecond)
	}
	for _, x := range cases {
		took, failed := map[string][]time.Duration{}, map[string]int{}
		for range x.n {
			for _, mode := range []string{"0", "1"} {
				t.Setenv("FILE_REVIEW_CONTAINED", mode)
				start := time.Now()
				if err := x.do(t.Context()); err != nil {
					failed[mode]++ // the computer can be too busy, which is a result too
					continue
				}
				took[mode] = append(took[mode], time.Since(start))
			}
		}
		a, aw := sum(took["0"])
		b, bw := sum(took["1"])
		if len(failed) > 0 {
			t.Logf("%s failed: %v", x.name, failed)
		}
		t.Logf("%-16s ordinary %v (most %v), contained %v (most %v), %d each", x.name, a, aw, b, bw, x.n)
	}
	t.Setenv("FILE_REVIEW_CONTAINED", "1")
	var d []time.Duration
	for range 20 {
		start := time.Now()
		if r := Containment(t.Context()); !r.Ready {
			t.Error(r.Why)
		}
		d = append(d, time.Since(start))
	}
	a, b := sum(d)
	t.Logf("start and end without a file: %v (most %v)", a, b)
	d = nil
	for range 7 { // stopped at work, until the worker is gone and the call returns
		ctx, cancel := context.WithCancel(t.Context())
		at := make(chan time.Time, 1)
		time.AfterFunc(80*time.Millisecond, func() { at <- time.Now(); cancel() })
		if err := cases[1].do(ctx); err == nil {
			t.Log("the picture was finished before it was cancelled")
		}
		d = append(d, time.Since(<-at))
	}
	a, b = sum(d)
	t.Logf("cancelling the large picture: %v (most %v)", a, b)
	for _, mode := range []string{"0", "1"} {
		t.Setenv("FILE_REVIEW_CONTAINED", mode)
		start := time.Now()
		var all sync.WaitGroup
		for range 8 {
			all.Go(func() {
				for range 5 {
					if err := cases[0].do(t.Context()); err != nil {
						t.Error(err)
					}
				}
			})
		}
		all.Wait()
		t.Logf("40 small pictures, 8 callers, contained %s: %v", mode, time.Since(start).Round(time.Millisecond))
	}
}

package bridge

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest/corpus"
	"github.com/djblackett/bootdev-hackathon/internal/preview"
)

var numbers atomic.Int64

func next() int { return int(numbers.Add(1)) }

// real opens a review of files that exist.
func real(t *testing.T, files map[string][]byte) (r *Review, session int, ids map[string]string, sources, reports string) {
	t.Helper()
	dir := t.TempDir()
	sources, reports = filepath.Join(dir, "sources"), filepath.Join(dir, "review")
	if err := os.Mkdir(sources, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(sources, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	job, err := engine.New(engine.Models{}).Scan(t.Context(), engine.Request{Workspace: engine.At(reports), Roots: []string{sources}, Config: engine.Defaults()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := job.Result(); err != nil {
		t.Fatal(err)
	}
	r = New(func() (string, error) { return reports, nil })
	s, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.Files(s.Session, engine.FileQuery{Window: engine.Window{Limit: 100}})
	if err != nil {
		t.Fatal(err)
	}
	ids = map[string]string{}
	for _, f := range p.Items {
		ids[filepath.Base(f.Path)] = f.ID
	}
	return r, s.Session, ids, sources, reports
}

// Every preview of every file, good and hostile, leaves the files and the
// reports as they were.
func TestPreviewsChangeNothing(t *testing.T) {
	crash(t, func() string { return "previews" })
	files := corpus.Hostile()
	for name, b := range corpus.Ordinary() {
		files[name] = b
	}
	r, session, ids, sources, reports := real(t, files)
	w := watch(t, sources, reports)
	shown := map[string]int{}
	for name, id := range ids {
		x, err := r.Inspect(session, id)
		if err != nil {
			t.Fatal(name, err)
		}
		for _, kind := range x.Previews {
			begin := time.Now()
			var status, why string
			switch kind {
			case engine.ShowPicture:
				if small, err := r.Thumbnail(session, next(), id); err == nil && max(small.Width, small.Height) > thumbnailSide {
					t.Error("a thumbnail of", small.Width, small.Height)
				}
				x, err := r.Picture(session, next(), id)
				if err != nil {
					t.Error(name, err)
				}
				if x.Status != preview.None {
					if c, err := jpeg.DecodeConfig(bytes.NewReader(x.JPEG)); err != nil || max(c.Width, c.Height) > previewSide {
						t.Error(name, err, c.Width, c.Height)
					}
				}
				status, why = string(x.Status), x.Why
			case engine.ShowPage:
				x, err := r.Page(session, next(), id, 1)
				if err != nil {
					t.Error(name, err)
				}
				status, why = string(x.Status), x.Why
			case engine.ShowText:
				x, err := r.Text(session, next(), id)
				if err != nil {
					t.Error(name, err)
				}
				status, why = x.Status, x.Why
			}
			if status == "" || status == "none" && why == "" || strings.Contains(why, sources) {
				t.Errorf("%s: %s: %q %q", name, kind, status, why)
			}
			if took := time.Since(begin); took > 10*time.Second {
				t.Errorf("%s: %s took %s", name, kind, took)
			}
			shown[kind+" "+status]++
		}
	}
	t.Log(shown)
	unchanged(t, w, "after all previews")
	r.Close()
	unchanged(t, w, "after closing")
}

// slow replaces the work of a preview, which then lasts until it is stopped.
func slow(r *Review, session, number int, id string, started chan<- string) (string, error) {
	return look(r, session, number, id, func(ctx context.Context, _ *engine.Catalog) (string, error) {
		started <- id
		<-ctx.Done()
		return "", ctx.Err()
	}, func(why string) string { return why })
}

func TestPreviewsAreStopped(t *testing.T) {
	r, session, ids, _, _ := real(t, map[string][]byte{"a.txt": []byte("The harbour was quiet."), "b.txt": []byte("Nobody came at all.")})
	a, b := ids["a.txt"], ids["b.txt"]
	started, ended := make(chan string, 100), make(chan error, 100)
	begin := func(id string) (number int) {
		number = next()
		go func() { _, err := slow(r, session, number, id, started); ended <- err }()
		return number
	}
	stopped := func(when string) {
		t.Helper()
		select {
		case err := <-ended:
			if err == nil {
				t.Errorf("%s: a stopped preview was shown", when)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: nothing stopped it", when)
		}
	}

	begin(a)
	<-started
	// Other questions are answered meanwhile.
	if _, err := r.Overview(session); err != nil {
		t.Error(err)
	}
	// The next one ends it and is made.
	if x, err := r.Text(session, next(), b); err != nil || x.Text != "Nobody came at all." {
		t.Errorf("%v %+v", err, x)
	}
	stopped("by the next one")

	late := next()
	n := begin(a)
	<-started
	r.StopPreview(late) // calls can overtake each other
	if _, err := r.Text(session, late, a); err != errStopped {
		t.Errorf("an older question: %v", err)
	}
	select {
	case <-ended:
		t.Error("the wrong preview was stopped")
	case <-time.After(50 * time.Millisecond):
	}
	r.StopPreview(n)
	stopped("by leaving the file")
	n = next()
	r.StopPreview(n)
	if _, err := r.Text(session, n, a); err != errStopped {
		t.Errorf("stopped before it came: %v", err)
	}

	begin(a)
	<-started
	r.Close()
	stopped("by closing the review")
	if _, err := r.Text(session, next(), a); err != errStale {
		t.Errorf("after closing: %v", err)
	}

	s, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	session = s.Session
	begin(a)
	<-started
	if err := r.ServiceShutdown(); err != nil {
		t.Error(err)
	}
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Error("the program would have ended before its worker")
	}
}

// A person who clicks quickly causes many questions at once. One worker runs at
// a time, and the last question is answered.
func TestManyPreviewsAtOnce(t *testing.T) {
	r, session, ids, _, _ := real(t, map[string][]byte{"a.png": corpus.PNG(900, 700), "b.txt": []byte("Nobody came at all.")})
	var running, most, made atomic.Int32
	var all sync.WaitGroup
	for range 200 {
		all.Go(func() {
			_, _ = look(r, session, next(), ids["a.png"], func(ctx context.Context, c *engine.Catalog) (engine.Image, error) {
				made.Add(1)
				most.Store(max(most.Load(), running.Add(1)))
				defer running.Add(-1)
				return c.Picture(ctx, ids["a.png"], previewSide)
			}, noImage)
		})
	}
	all.Wait()
	if most.Load() != 1 {
		t.Errorf("%d workers at once", most.Load())
	}
	t.Logf("%d of 200 began", made.Load())
	if x, err := r.Text(session, next(), ids["b.txt"]); err != nil || x.Status != engine.ShowText {
		t.Errorf("%v %+v", err, x)
	}
	// Closing while many are asked for.
	for range 50 {
		all.Go(func() { _, _ = r.Picture(session, next(), ids["a.png"]) })
	}
	r.Close()
	all.Wait()
	if _, err := r.Picture(session, next(), ids["a.png"]); err != errStale {
		t.Error(err)
	}
}

func TestPreviewsTakeOnlyIDs(t *testing.T) {
	r, session, ids, sources, _ := real(t, map[string][]byte{"a.txt": []byte("The harbour was quiet.")})
	for _, id := range []string{"", "a.txt", filepath.Join(sources, "a.txt"), "../a.txt", `\\server\share`, strings.Repeat("a", 1<<20)} {
		if x, err := r.Text(session, next(), id); err == nil || strings.Contains(err.Error(), "a.txt") {
			t.Errorf("%.40q: %v %+v", id, err, x)
		}
		if x, err := r.Picture(session, next(), id); err == nil {
			t.Errorf("%.40q: %+v", id, x)
		}
	}
	for _, page := range []int{-1, 0, 1, 1 << 40} {
		if x, err := r.Page(session, next(), ids["a.txt"], page); err != nil || x.Status != preview.None {
			t.Errorf("page %d: %v %+v", page, err, x)
		}
	}
	if _, err := r.Text(session+1, next(), ids["a.txt"]); err != errStale {
		t.Error(err)
	}
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
)

// timed analyses a folder without a window, with the settings that the window
// begins with, and prints how long each part took. It is what the window is
// compared with. Poll asks for the progress as often as the page does.
func timed(dir, out string, poll time.Duration) error {
	e := engine.New(engine.Models{})
	c := engine.Defaults()
	c.Job.Careful = true
	c.Preferences.Without = []app.Part{app.PartOCR, app.PartPages, app.PartLabels, app.PartDescribe}
	ms := func(from time.Time) float64 { return float64(time.Since(from).Microseconds()) / 1000 }
	said := map[string]any{}

	begin := time.Now()
	n, err := e.Survey(context.Background(), []string{dir})
	if err != nil {
		return err
	}
	found, err := n.Result()
	if err != nil {
		return err
	}
	said["files"], said["countMs"] = found.Files, ms(begin)

	run := func(name, stop string) error {
		w := engine.At(filepath.Join(out, name))
		begin := time.Now()
		x, err := e.Scan(context.Background(), engine.Request{Workspace: w, Roots: []string{dir}, Config: c})
		if err != nil {
			return err
		}
		asked, slowest := 0, 0.0
		for s := x.Status(); !s.State.Final(); s = x.Status() {
			if stop != "" && string(s.Stage) == stop && (s.Total == 0 || s.Done*2 > s.Total) {
				x.Cancel()
				break
			}
			every := poll
			if stop != "" {
				every = 5 * time.Millisecond
			}
			if every == 0 {
				break
			}
			at := time.Now()
			x.Status()
			asked, slowest = asked+1, max(slowest, ms(at))
			select {
			case <-x.Done():
			case <-time.After(every):
			}
		}
		s := x.Wait()
		r := map[string]any{"state": s.State, "ms": ms(begin), "kept": s.Kept}
		if stop == "" {
			r["steps"] = s.Steps
			var bytes int64
			_ = filepath.Walk(w.Dir, func(_ string, st os.FileInfo, err error) error {
				if err == nil && st.Mode().IsRegular() {
					bytes += st.Size()
				}
				return nil
			})
			r["resultKBPerFile"] = bytes >> 10 / int64(max(found.Files, 1))
			at := time.Now()
			if _, err := w.OpenCatalog(); err != nil {
				return err
			}
			r["openMs"] = ms(at)
		} else {
			r["stopMs"] = float64(s.Ended.Sub(s.CancelRequested).Microseconds()) / 1000
		}
		if poll > 0 {
			r["asked"], r["slowestAnswerMs"] = asked, slowest
		}
		if old, ok := said[name]; ok {
			said[name] = []any{old, r}
		} else {
			said[name] = r
		}
		return nil
	}
	if err := run("whole", ""); err != nil {
		return err
	}
	if poll == 0 { // stopped half way through a stage, and then to the end
		for _, stage := range []string{"open", "texts"} {
			if err := run("stopped-"+stage, stage); err != nil {
				return err
			}
			if err := run("stopped-"+stage, ""); err != nil {
				return err
			}
		}
	}
	b, err := json.Marshal(said)
	fmt.Println(string(b))
	return err
}

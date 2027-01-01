//go:build measure && !server

// This build measures the window from the inside. It opens the folders in
// REVIEW_MEASURE_DIRS instead of asking, drives the real page with ui/measure.ts
// and writes numbers to REVIEW_MEASURE_OUT. Names, paths and texts of a review
// never reach that file. Use made-up reviews only.
package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/desktop/bridge"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed out/measure.js
var measured embed.FS

func init() {
	p := &Probe{dirs: filepath.SplitList(os.Getenv("REVIEW_MEASURE_DIRS")), start: clock()}
	script = func() (fs.FS, string) { return measured, "out/measure.js" }
	pick = p.next
	bridge.Observe = func() func() {
		begin := clock()
		return func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.query = &[2]float64{begin, clock()}
		}
	}
	options = func(a *application.Options, w *application.WebviewWindowOptions) {
		a.Services = append(a.Services, application.NewService(p))
		a.Assets.Middleware = p.watch
	}
}

// Probe is the second service of this build.
type Probe struct {
	mu    sync.Mutex
	dirs  []string
	n     int
	start float64
	query *[2]float64
	calls []Call
}

// Call is one query as Go sees it, in milliseconds of the system clock.
type Call struct{ Arrived, Began, Ended, Written float64 }

func (p *Probe) next() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.dirs) == 0 {
		return "", errors.New("no folders")
	}
	p.n++
	return p.dirs[(p.n-1)%len(p.dirs)], nil
}

// watch stamps the requests that carry a query.
func (p *Probe) watch(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived := clock()
		next.ServeHTTP(w, r)
		written := clock()
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.query != nil && r.URL.Path == "/wails/runtime" && p.query[0] >= arrived {
			p.calls = append(p.calls, Call{arrived, p.query[0], p.query[1], written})
			p.query = nil
		}
	})
}

// Now does nothing else, so that its round trip is the cost of a call.
func (p *Probe) Now() float64 { return clock() }

func (p *Probe) Started() float64 { return p.start }

func (p *Probe) Nap(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

// Mode is memory, cycles, many (cycles), or anything else for times.
func (p *Probe) Mode() string { return os.Getenv("REVIEW_MEASURE_MODE") }

// Word finds the file with the most relations. It is a made-up name.
func (p *Probe) Word() string { return os.Getenv("REVIEW_MEASURE_WORD") }

func (p *Probe) Folders() int { return len(p.dirs) }

// Calls returns the queries since the last time.
func (p *Probe) Calls() []Call {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.calls
	p.calls = nil
	return out
}

// Memory of the Go heap and of each process, in MB. With settle it first gives
// back what Go holds but doesn't use, to tell that from what is still in use.
func (p *Probe) Memory(settle bool) map[string]any {
	if settle {
		debug.FreeOSMemory()
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	mb := func(n uint64) float64 { return float64(n) / (1 << 20) }
	return map[string]any{"heapInUse": mb(m.HeapAlloc), "heapIdle": mb(m.HeapIdle - m.HeapReleased), "goRuntime": mb(m.Sys - m.HeapReleased), "goroutines": runtime.NumGoroutine(), "processes": processes()}
}

// Finish writes the result and ends the program. Only numbers and the words of
// ui/measure.ts are in it.
func (p *Probe) Finish(result json.RawMessage) error {
	err := os.WriteFile(os.Getenv("REVIEW_MEASURE_OUT"), result, 0o600)
	go func() {
		time.Sleep(200 * time.Millisecond)
		application.Get().Quit()
	}()
	return err
}

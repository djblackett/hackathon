package imaging

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/walk"
)

const workerFlag = "--internal-image"

type request struct{ Path string }

// WorkerMain turns the process into an image parser when asked to. Call it
// first in main. The parent can kill it without losing the batch.
func WorkerMain() {
	if len(os.Args) != 2 || os.Args[1] != workerFlag {
		return
	}
	tools.WatchParserMemory()
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var r request
		if in.Decode(&r) != nil {
			os.Exit(0)
		}
		a, err := AnalyzeFile(context.Background(), r.Path, Defaults)
		if err != nil {
			a = failed("file could not be read")
		}
		if out.Encode(a) != nil {
			os.Exit(2)
		}
	}
}

// Analyst analyses one picture at a time in a process of its own. Give each
// goroutine its own.
type Analyst struct{ parser tools.Parser }

func NewAnalyst() *Analyst { return &Analyst{tools.Parser{Flag: workerFlag}} }

func (a *Analyst) Close() { a.parser.Close() }

// Analyze returns a status for every file, also when the parser had to be
// stopped. Only cancellation is an error.
func (a *Analyst) Analyze(ctx context.Context, path string, timeout time.Duration) (evidence.ImageAnalysis, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return failed("path cannot be resolved"), nil
	}
	var out evidence.ImageAnalysis
	if err := a.parser.Call(ctx, timeout, request{path}, &out); err != nil {
		return failed("parser stopped: " + err.Error()), ctx.Err()
	}
	return out, nil
}

func failed(problem string) evidence.ImageAnalysis {
	return evidence.ImageAnalysis{Version: Version, Status: evidence.ImageDamaged, Problem: problem, Next: "inspect"}
}

type Options struct {
	Workers int
	Timeout time.Duration // per file
}

type Entry struct {
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256,omitempty"`
	Extension string `json:"extension,omitempty"` // usual suffix for the detected format
	// ExtensionMismatch means that the file has another suffix, or none.
	ExtensionMismatch bool                   `json:"extensionMismatch,omitempty"`
	Analysis          evidence.ImageAnalysis `json:"analysis"`
}

type Summary struct {
	Files  int            `json:"files"`
	Status map[string]int `json:"status"`
	Format map[string]int `json:"format"`
	Next   map[string]int `json:"next"`
}

// Report lists groups by path. Near groups hold one path per distinct content.
type Report struct {
	Version string     `json:"version"`
	Summary Summary    `json:"summary"`
	Files   []Entry    `json:"files"`
	Exact   [][]string `json:"exactDuplicates"`
	Near    [][]string `json:"nearDuplicates"`
}

// Scan analyses files in disposable worker processes. It only reads.
func Scan(ctx context.Context, roots []string, o Options) (Report, error) {
	if o.Workers < 1 || o.Workers > 32 || o.Timeout <= 0 {
		return Report{}, errors.New("workers must be 1-32 and the timeout positive")
	}
	var paths []string
	for _, root := range roots {
		found, err := walk.Files(root)
		if err != nil {
			return Report{}, err
		}
		paths = append(paths, found...)
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	r := Report{Version: Version, Files: make([]Entry, len(paths)), Exact: [][]string{}, Near: [][]string{}}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(o.Workers, max(1, len(paths))) {
		wg.Go(func() {
			parser := tools.Parser{Flag: workerFlag}
			defer parser.Close()
			for i := range jobs {
				r.Files[i] = one(ctx, &parser, paths[i], o.Timeout)
			}
		})
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	r.group()
	return r, ctx.Err()
}

func one(ctx context.Context, parser *tools.Parser, path string, timeout time.Duration) Entry {
	e := Entry{Path: path}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || utils.CheckPath(path) != nil {
		e.Analysis = failed("unreadable or non-regular input")
		return e
	}
	e.Bytes = st.Size()
	absolute, err := filepath.Abs(path)
	if err == nil {
		e.SHA256, err = utils.Digest(ctx, path)
	}
	if err != nil {
		e.Analysis = failed("file could not be read")
		return e
	}
	if err := parser.Call(ctx, timeout, request{absolute}, &e.Analysis); err != nil {
		e.Analysis = failed("parser stopped: " + err.Error())
		return e
	}
	if e.Extension = Extension(e.Analysis.Format); e.Extension != "" {
		suffix := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
		switch suffix {
		case "jpeg", "jpe", "jfif":
			suffix = "jpg"
		case "tif":
			suffix = "tiff"
		case "heif":
			suffix = "heic"
		}
		e.ExtensionMismatch = suffix != e.Extension
	}
	return e
}

func (r *Report) group() {
	r.Summary = Summary{Files: len(r.Files), Status: map[string]int{}, Format: map[string]int{}, Next: map[string]int{}}
	same := map[string][]string{}
	pictures := make([]*evidence.ImageAnalysis, len(r.Files))
	for i, e := range r.Files {
		r.Summary.Status[string(e.Analysis.Status)]++
		r.Summary.Next[e.Analysis.Next]++
		if e.Analysis.Format == "" {
			continue
		}
		r.Summary.Format[e.Analysis.Format]++
		same[e.SHA256] = append(same[e.SHA256], e.Path)
		if len(same[e.SHA256]) > 1 {
			continue
		}
		pictures[i] = &r.Files[i].Analysis
	}
	for _, e := range r.Files {
		if g := same[e.SHA256]; len(g) > 1 && g[0] == e.Path {
			r.Exact = append(r.Exact, g)
		}
	}
	for _, group := range Alike(pictures) {
		var paths []string
		for _, i := range group {
			paths = append(paths, r.Files[i].Path)
		}
		r.Near = append(r.Near, paths)
	}
}

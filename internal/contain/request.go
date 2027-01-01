// Package contain gives one verified input to one disposable process that the
// operating system keeps from everything else.
//
// The broker opens the source once, copies its bytes into sealed memory, checks
// them there and hands over that memory. So what was checked is what is parsed,
// no copy reaches a disk, and the worker never learns a path. If a restriction
// can't be set up, the request fails. Nothing is read in another way instead.
package contain

import (
	"context"
	"errors"
	"fmt"
	"github.com/djblackett/bootdev-hackathon/internal/source"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Capability uint8

const (
	Image Capability = iota + 1
	Document
	PDF
)

type Request struct {
	Capability            Capability
	Source, SHA256        string
	Page, Side, TextLimit int
}

// Enabled selects contained catalog previews. Historical CLI parsers are separate.
func Enabled() bool {
	mode := os.Getenv("FILE_REVIEW_CONTAINED")
	return mode != "" && mode != "0"
}

var (
	// ErrUnsupported means that there is no restricted worker for this here.
	ErrUnsupported = errors.New("contained preview unavailable for this operation")
	// ErrStart means that a worker could not be started with all its
	// restrictions. No worker has seen the file.
	ErrStart = errors.New("the restricted reader could not be started")
	// ErrPage means that the renderer ended by itself and drew nothing, as it
	// does for a broken, locked or oversized document.
	ErrPage = errors.New("the renderer could not draw this page")
)

const (
	// atOnce bounds the workers of this program, and with them the sealed memory.
	atOnce = 4

	// inputEnv tells a worker where its input is: a handle or descriptor, the
	// size and a name that only says how the file ends.
	inputEnv     = "REVIEW_INPUT"
	workerPrefix = "--internal-"
	checkFlag    = workerPrefix + "contained-check"
)

// A policy is what one kind of worker may use. What it lists is all there is:
// none has a network, a child process, a path to the source, or a place to
// write to. See docs/m8e2.md for the measurements behind each value.
type policy struct {
	name   string
	flag   string // a worker of this program
	beside string // or a program in the same folder
	answer int64  // bytes
	memory uint64 // of the process, where the system can limit it
	time   time.Duration
	// strict also takes away the window system, code made at run time and fonts
	// from elsewhere. The Windows renderer can't do without them.
	strict bool
	// needs are capabilities of Windows, by name. None of them is a network.
	needs []string
	// usual is for tests only: the weaker container of M8e.1.
	usual bool //lint:ignore U1000 only Windows has it
}

var policies = map[Capability]policy{
	Image:    {name: "picture", flag: workerPrefix + "preview", answer: 16 << 20, memory: 1 << 30, time: 30 * time.Second, strict: true},
	Document: {name: "text", flag: workerPrefix + "native", answer: 4 << 20, memory: 1 << 30, time: 30 * time.Second, strict: true},
	PDF: {name: "page", beside: "ReviewPdf.exe", answer: 20<<20 + 4, memory: 768 << 20, time: 20 * time.Second,
		needs: []string{"lpacCom", "registryRead"}},
}

// reader is a program in the same folder that reads pictures and text, instead
// of this one.
//
//lint:ignore U1000 builds without restricted readers only set it
var reader string

// ReadWith names that program. One with windows needs it: its toolkit asks for
// the window system before any code of ours runs, which a reader may not have.
// Call it before the first preview. Without the program there are no contained
// previews, as nothing takes its place.
func ReadWith(program string) { reader = program }

// Inside says whether this process is a contained reader that holds its input.
func Inside() bool { return source.Held() }

var slots = make(chan struct{}, atOnce)

// Read answers one request with what the worker wrote, which is not to be trusted.
func Read(ctx context.Context, r Request) ([]byte, error) {
	p, ok := policies[r.Capability]
	if !ok || supported(r.Capability) != "" {
		return nil, ErrUnsupported
	}
	// Waiting for a place counts for the caller, not for the reader.
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	out, err := read(ctx, r, p)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, ErrStart) {
		note(err)
	}
	return out, err
}

func read(ctx context.Context, r Request, p policy) ([]byte, error) {
	name := "input" + suffix(r.Source)
	var message any
	var args []string
	side := r.Side >= 16 && r.Side <= 2048
	switch {
	case r.Capability == Image && side:
		message = map[string]any{"path": name, "side": r.Side}
	case r.Capability == Document && r.TextLimit >= 1 && r.TextLimit <= 1<<20:
		message = map[string]any{"Path": name, "Limit": r.TextLimit}
	case r.Capability == PDF && side && r.Page >= 1 && r.Page <= 100_000:
		args = []string{strconv.Itoa(r.Page), strconv.Itoa(r.Side)}
	default:
		return nil, ErrUnsupported
	}
	reading, cancel := context.WithTimeout(ctx, p.time)
	defer cancel()
	in, err := load(reading, r, name)
	if err != nil {
		return nil, err
	}
	defer in.close()
	b, err := open()
	if err != nil {
		return nil, start(err)
	}
	defer b.close()
	if r.Capability != PDF {
		return b.timed(ctx, p, args, message, in)
	}
	drawn, err := b.timed(ctx, p, args, nil, in)
	if err != nil {
		return nil, err
	}
	// What the renderer drew is as untrusted as the document. A second worker
	// decodes it and encodes the pixels anew.
	pixels, err := seal(drawn, "page")
	if err != nil {
		return nil, start(err)
	}
	defer pixels.close()
	return b.timed(ctx, policies[Image], nil, map[string]any{"path": "page", "page": r.Page, "side": r.Side, "drawn": true}, pixels)
}

// timed gives each worker its own time, so that a slow one leaves the next
// with all of it.
func (b *box) timed(ctx context.Context, p policy, args []string, message any, in *input) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, p.time)
	defer cancel()
	out, err := b.run(ctx, p, args, message, in)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

func start(err error) error { return fmt.Errorf("%w: %w", ErrStart, err) }

// suffix is the harmless part of a name, which some parsers use as a hint.
func suffix(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if len(ext) > 12 || strings.Trim(ext, ".abcdefghijklmnopqrstuvwxyz0123456789") != "" {
		return ".bin"
	}
	return ext
}

// Worker says whether one kind of reading can be restricted here.
type Worker struct {
	Name      string `json:"name"`
	Contained bool   `json:"contained"`
	Why       string `json:"why,omitempty"` // it can't
}

// Status is what can be said about the restrictions without reading a file.
type Status struct {
	// Requested is the setting. Nothing but previews of the catalog follows it.
	Requested bool `json:"requested"`
	// Ready means that a worker without a file started with every restriction.
	Ready   bool     `json:"ready"`
	Why     string   `json:"why,omitempty"` // it is not ready
	Workers []Worker `json:"workers"`
	// Failed counts later starts that failed. Each was refused.
	Failed int `json:"failed"`
	// Left counts containers that an ended program left and that could not be
	// removed yet. They hold no part of a document.
	Left int `json:"left"`
}

var state struct {
	sync.Mutex
	failed, left int
}

func note(error) {
	state.Lock()
	state.failed++
	state.Unlock()
}

// Check starts a worker without a file and reports what works.
func Check(ctx context.Context) Status {
	s := Status{Requested: Enabled()}
	for _, c := range []Capability{Image, Document, PDF} {
		why := supported(c)
		s.Workers = append(s.Workers, Worker{policies[c].name, why == "", why})
	}
	s.Workers = append(s.Workers, Worker{"fragments", false, "damaged files are searched without restrictions, so contained mode leaves this out"})
	if s.Requested {
		if err := trial(ctx); err != nil {
			s.Why = err.Error()
		} else {
			s.Ready = true
		}
	}
	state.Lock()
	s.Failed, s.Left = state.failed, state.left
	state.Unlock()
	return s
}

const ready = "restricted"

func trial(ctx context.Context) error {
	if why := supported(Image); why != "" {
		return errors.New(why)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	in, err := seal([]byte(ready), "check")
	if err != nil {
		return start(err)
	}
	defer in.close()
	b, err := open()
	if err != nil {
		return start(err)
	}
	defer b.close()
	p := policy{name: "check", flag: checkFlag, answer: 1 << 10, memory: 256 << 20, strict: true}
	out, err := b.run(ctx, p, nil, nil, in)
	if err == nil && string(out) != ready {
		err = errors.New("the restricted reader gave no answer")
	}
	return err
}

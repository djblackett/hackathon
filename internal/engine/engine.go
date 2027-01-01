// Package engine is what a program for people calls: the command line today and
// a desktop program later. It runs the pipelines of internal/app as jobs, keeps
// their results in a private folder, answers questions about them page by page,
// records decisions and prepares plans.
//
// It parses no flags, prints nothing and asks nothing. It renames, moves and
// deletes no file that a person owns, it cannot apply a plan, and it uses no
// network. See docs/application-architecture.md.
package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/contain"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
)

// Errors that a program may want to tell apart.
var (
	ErrExists   = errors.New("it exists already")
	ErrNotFound = errors.New("not found")
	ErrBusy     = errors.New("another program is working in this folder")
	ErrChanged  = errors.New("the reports changed on disk; open them again")
	// ErrJournal means that finished work can't be read back. The folder can't
	// be used to go on, and nothing in it was changed.
	ErrJournal = errors.New("the journal of finished work cannot be used")
	// ErrSourceGone means that a chosen folder went away while it was read, such
	// as a drive that was pulled out. Earlier reports stay.
	ErrSourceGone = errors.New("the files to analyse are no longer there")
)

// WorkerMain turns the process into one of the parsers that read untrusted
// files. Every program that uses this package has to call it first in main.
func WorkerMain() { app.WorkerMain() }

// ReadWith names a program beside this one that makes contained previews, see
// contain.ReadWith. Its main is ReaderMain.
func ReadWith(program string) { contain.ReadWith(program) }

// ReaderMain is such a program. It does nothing unless it was started as a
// contained reader.
func ReaderMain() { app.ReaderMain() }

// Engine runs one job at a time. Others wait as pending. Models share memory,
// so running two scans at once would make both slower or stop them.
type Engine struct {
	models Models
	turn   chan struct{}
}

func New(m Models) *Engine {
	return &Engine{models: m, turn: make(chan struct{}, 1)}
}

// Device is what this computer offers at the moment.
type Device struct {
	Processors int            `json:"processors"`
	Free       resources.Free `json:"free"` // unknown values are -1
	WSL        bool           `json:"wsl"`  // memory limits of Windows count as well
}

func (e *Engine) Device(ctx context.Context) Device {
	free := e.models.free
	if free == nil {
		free = func(ctx context.Context) resources.Free { return resources.Read(ctx, "").WithGPU(ctx) }
	}
	return Device{Processors: runtime.NumCPU(), Free: free(ctx), WSL: resources.WSL()}
}

// Parts tells which optional parts a configuration would use and whether they
// are installed. Nothing is ever downloaded.
func (e *Engine) Parts(ctx context.Context, c Config) ([]app.Component, error) {
	s, err := e.Analysis(c)
	if err != nil {
		return nil, err
	}
	return s.Inspect(ctx), nil
}

// Action is something the program can do, by what it touches.
type Action struct {
	Name string `json:"name"`
	// Touches says what is read or written.
	Touches string `json:"touches"`
	// Needs says what allows it. It is empty for what does not exist.
	Needs string `json:"needs,omitempty"`
}

// Actions lists all kinds of actions, the last ones to say that they are not
// there. None leads to another by itself.
func Actions() []Action {
	return []Action{
		{"analyse", "reads the chosen files", "a chosen folder"},
		{"write reports", "the workspace", "starting a scan"},
		{"update the journal", "the workspace", "starting a scan"},
		{"record decisions", "decisions.json in the workspace", "a decision of a person"},
		{"export recovered parts", "a new folder outside the sources", "an approval that names every part and the folder"},
		{"prepare a plan", "plan.json in the workspace", "a request of a person"},
		{"apply a plan", "nothing: it does not exist", ""},
		{"rename or change sources", "nothing: it does not exist", ""},
	}
}

// Room is the free memory, and the free space on the drive of a folder, which
// need not exist yet.
func Room(ctx context.Context, dir string) resources.Free {
	for {
		if _, err := os.Lstat(dir); err == nil || filepath.Dir(dir) == dir {
			return resources.Read(ctx, dir)
		}
		dir = filepath.Dir(dir)
	}
}

package parts

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

func place(line int) string { return "line " + strconv.Itoa(line+1) }

const workerFlag = "--internal-parts"

type request struct {
	Path   string
	Limits Limits
	Shape  bool // check the structure only
}

// WorkerMain turns the process into a parser when asked to. Call it first in
// main.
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
		var answer any
		if r.Shape {
			answer = Shape(r.Path)
		} else {
			answer = Inspect(context.Background(), r.Path, r.Limits)
		}
		if out.Encode(answer) != nil {
			os.Exit(2)
		}
	}
}

// Reader looks into one file at a time in a process of its own. Give each
// goroutine its own.
type Reader struct{ parser tools.Parser }

func NewReader() *Reader { return &Reader{tools.Parser{Flag: workerFlag}} }

func (r *Reader) Close() { r.parser.Close() }

// Read returns an outcome for every file, also when the parser had to be
// stopped. Only cancellation is an error.
func (r *Reader) Read(ctx context.Context, path string, l Limits) (relate.Inside, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return failed("the path cannot be resolved"), nil
	}
	var out relate.Inside
	// The parser stops by itself at the limit and keeps what it has.
	if err := r.parser.Call(ctx, l.Time+5*time.Second, request{Path: path, Limits: l}, &out); err != nil {
		return failed("the parser had to be stopped"), ctx.Err()
	}
	return out, nil
}

// Shape checks the structure of a file in the parser process. Only
// cancellation is an error.
func (r *Reader) Shape(ctx context.Context, path string) (relate.End, error) {
	unchecked := relate.End{State: relate.EndUnchecked, Header: -1, Why: "the structural check did not finish"}
	path, err := filepath.Abs(path)
	if err != nil {
		return unchecked, nil
	}
	var out relate.End
	if err := r.parser.Call(ctx, time.Minute, request{Path: path, Shape: true}, &out); err != nil {
		return unchecked, ctx.Err()
	}
	return out, nil
}

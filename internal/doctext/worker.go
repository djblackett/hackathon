package doctext

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/docfacts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

const workerFlag = "--internal-doctext"

type request struct {
	Path   string
	Limits Limits
	Key    []byte
	Facts  []byte // key for facts, empty when they are not wanted
}

type answer struct {
	Text  relate.Text
	Facts *relate.Facts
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
		r.Limits.Stored = len(r.Facts) > 0
		d := Read(context.Background(), r.Path, r.Limits)
		a := answer{Text: textprint.Sign(d, r.Key)}
		if r.Limits.Stored && len(d.Blocks) > 0 && a.Text.Outcome != relate.Garbled {
			f := docfacts.Read(d, r.Facts)
			a.Facts = &f
		}
		if out.Encode(a) != nil {
			os.Exit(2)
		}
	}
}

// Reader signs one file at a time in a process of its own, so the text never
// reaches the calling process. Give each goroutine its own.
type Reader struct{ parser tools.Parser }

func NewReader() *Reader { return &Reader{tools.Parser{Flag: workerFlag}} }

func (r *Reader) Close() { r.parser.Close() }

// Sign returns a signature for every file, also when the parser had to be
// stopped. Only cancellation is an error.
func (r *Reader) Sign(ctx context.Context, path string, l Limits, key []byte) (relate.Text, error) {
	t, _, err := r.Read(ctx, path, l, key, nil)
	return t, err
}

// Read is Sign and, with a key for them, also returns the facts that the
// document states. They are nil for a file without readable text.
func (r *Reader) Read(ctx context.Context, path string, l Limits, key, facts []byte) (relate.Text, *relate.Facts, error) {
	stopped := relate.Text{Scheme: textprint.Scheme, Key: textprint.KeyID(key), Outcome: relate.Failed, Why: "the parser had to be stopped"}
	path, err := filepath.Abs(path)
	if err != nil {
		return stopped, nil, nil
	}
	var out answer
	if err := r.parser.Call(ctx, l.Time+5*time.Second, request{path, l, key, facts}, &out); err != nil {
		return stopped, nil, ctx.Err()
	}
	return out.Text, out.Facts, nil
}

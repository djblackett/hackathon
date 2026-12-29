package doctext

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

const workerFlag = "--internal-doctext"

type request struct {
	Path   string
	Limits Limits
	Key    []byte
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
		if out.Encode(textprint.Sign(Read(context.Background(), r.Path, r.Limits), r.Key)) != nil {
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
	stopped := relate.Text{Scheme: textprint.Scheme, Key: textprint.KeyID(key), Outcome: relate.Failed, Why: "the parser had to be stopped"}
	path, err := filepath.Abs(path)
	if err != nil {
		return stopped, nil
	}
	var out relate.Text
	if err := r.parser.Call(ctx, l.Time+5*time.Second, request{path, l, key}, &out); err != nil {
		return stopped, ctx.Err()
	}
	return out, nil
}

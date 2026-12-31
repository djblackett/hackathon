// Package salvage reads what is still intact in files whose own structure is
// damaged: the objects of a PDF without its cross-reference table, and the
// entries of a ZIP, Office or OpenDocument file without its directory.
//
// It reports only bytes that are in the file and how they were read. Nothing
// is completed, repaired, written or executed. Letters whose code table is lost
// are left out unless the usual codes give real words, and are then marked.
//
// Damaged files break the promises that ordinary parsers rely on, so every
// length, count and nesting is checked against fixed limits. Programs should
// use a Reader, which works in a disposable process.
package salvage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Version changes whenever the same file would give another result.
const Version = "salvage-5"

// Limits bound the work for one file.
type Limits struct {
	Read   int64         // bytes of the file, which has to fit into memory
	Part   int64         // bytes of one part after unpacking
	Total  int64         // bytes of all parts after unpacking
	Ratio  int64         // expansion of one part, checked after ratioFrom bytes
	Parts  int           // objects or entries looked at
	Listed int           // parts in the report
	Text   int           // bytes of text in the report
	Pixels int64         // decoded to check pictures, all together. 0 decodes none
	Time   time.Duration // the Reader kills the parser a little later
}

var Defaults = Limits{Read: 64 << 20, Part: 32 << 20, Total: 256 << 20, Ratio: 300, Parts: 200_000, Listed: 1000, Text: 1 << 20, Time: 20 * time.Second}

const ratioFrom = 4 << 20

// find searches bytes that an ordinary parser could not use.
func find(ctx context.Context, b []byte, l Limits) evidence.Recovered {
	ctx, cancel := context.WithTimeout(ctx, l.Time)
	defer cancel()
	r, _ := search(ctx, b, l)
	return r
}

// search also returns how to open each part. The parts share limits, and ctx
// has to last until they were opened.
func search(ctx context.Context, b []byte, l Limits) (evidence.Recovered, []func() ([]byte, error)) {
	w := &work{ctx: ctx, limit: l}
	var r evidence.Recovered
	switch sniff(b) {
	case "pdf":
		r = readPDF(w, b)
	case "zip":
		r = readZIP(w, b)
	default:
		return evidence.Recovered{Version: Version, Outcome: evidence.RecoveredNone, Why: "no parts of a PDF or ZIP-based file were found"}, nil
	}
	if r.Outcome == evidence.RecoveredNone {
		return evidence.Recovered{Version: Version, Outcome: r.Outcome, Why: r.Why}, nil
	}
	r.Version = Version
	r.Count = len(r.Parts)
	r.Parts = r.Parts[:min(len(r.Parts), l.Listed)]
	if w.stop != "" && r.Outcome != evidence.RecoveredLocked {
		r.Limits = append(r.Limits, "the search ended early: "+w.stop)
		if r.Outcome == evidence.RecoveredNothing {
			r.Outcome, r.Why = evidence.RecoveredLimited, w.stop
		}
	}
	// What was read so far doesn't count when parts are opened again.
	w.total, w.stop = 0, ""
	return r, w.open
}

// sniff decides by the start of a file, and by marks inside only where the
// start is unknown.
func sniff(b []byte) string {
	if bytes.HasPrefix(b, []byte(entryMark)) {
		return "zip" // it may well hold PDF files
	}
	if bytes.Contains(b[:min(len(b), 1024)], []byte("%PDF-")) {
		return "pdf"
	}
	if n := bytes.Count(b, []byte("endobj")); n >= 3 && bytes.Contains(b, []byte(" obj")) {
		return "pdf"
	}
	if bytes.Contains(b, []byte(entryMark)) {
		return "zip"
	}
	return ""
}

// work holds the limits that all parts of a file share.
type work struct {
	ctx    context.Context
	limit  Limits
	total  int64
	pixels int64
	stop   string                   // why the search ended early
	open   []func() ([]byte, error) // the content of each part, in the order of the report
}

// over reports that nothing more may be done.
func (w *work) over() bool {
	if w.stop == "" && w.ctx.Err() != nil {
		w.stop = "the time for one file was used up"
	}
	return w.stop != ""
}

// drain reads a packed stream within the limits and hands on what it holds.
func (w *work) drain(r io.Reader, stored int64, do func([]byte)) error {
	size := int64(0)
	chunk := make([]byte, 32<<10)
	for {
		if w.over() {
			return errLimit
		}
		n, err := r.Read(chunk)
		w.total += int64(n)
		size += int64(n)
		if w.total > w.limit.Total {
			w.stop = fmt.Sprintf("its parts unpack to more than %d MB", w.limit.Total>>20)
			return errLimit
		}
		if size > w.limit.Part || size > ratioFrom && size > w.limit.Ratio*max(1, stored) {
			return errLimit
		}
		do(chunk[:n])
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// unpack keeps what drain reads. It returns what could be read also when the
// stream breaks off, but nothing of a part that is larger than allowed.
func (w *work) unpack(r io.Reader, stored int64) ([]byte, error) {
	var b bytes.Buffer
	err := w.drain(r, stored, func(p []byte) { b.Write(p) })
	if err == errLimit && w.stop == "" {
		return nil, err
	}
	return b.Bytes(), err
}

type limitError struct{}

func (limitError) Error() string { return "a limit was reached" }

var errLimit = limitError{}

// Read looks for surviving parts of a file. It always returns an outcome.
func Read(ctx context.Context, path string, l Limits) evidence.Recovered {
	b, why := load(ctx, path, l)
	if why != "" {
		return failed(why)
	}
	return find(ctx, b, l)
}

func failed(why string) evidence.Recovered {
	return evidence.Recovered{Version: Version, Outcome: evidence.RecoveredFailed, Why: why}
}

func load(ctx context.Context, path string, l Limits) (b []byte, why string) {
	st, err := os.Lstat(path)
	switch {
	case err != nil || !st.Mode().IsRegular():
		return nil, "not a readable regular file"
	case st.Size() > l.Read:
		return nil, fmt.Sprintf("it is larger than %d MB", l.Read>>20)
	}
	err = utils.ReadUnchanged(ctx, path, func(r io.Reader) error {
		b = make([]byte, 0, st.Size()+1)
		buf := bytes.NewBuffer(b)
		_, err := io.Copy(buf, io.LimitReader(r, l.Read+1))
		b = buf.Bytes()
		return err
	})
	if err != nil || int64(len(b)) > l.Read {
		return nil, "it could not be read completely"
	}
	return b, ""
}

const workerFlag = "--internal-salvage"

type request struct {
	Path   string
	Limits Limits
	Digest string // the parts are to be written if there is one
	Dir    string
	Want   []Want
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
		if r.Digest == "" {
			answer = Read(context.Background(), r.Path, r.Limits)
		} else {
			parts, err := Extract(context.Background(), r.Path, r.Digest, r.Dir, r.Limits, r.Want)
			said := map[string]any{"Parts": parts}
			if err != nil {
				said["Err"] = err.Error()
			}
			answer = said
		}
		if out.Encode(answer) != nil {
			os.Exit(2)
		}
	}
}

// Reader reads one file at a time in a process of its own. Give each goroutine
// its own.
type Reader struct{ parser tools.Parser }

func NewReader() *Reader { return &Reader{tools.Parser{Flag: workerFlag}} }

func (r *Reader) Close() { r.parser.Close() }

// Read returns an outcome for every file, also when the parser had to be
// stopped. Only cancellation is an error.
func (r *Reader) Read(ctx context.Context, path string, l Limits) (evidence.Recovered, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return failed("the path cannot be resolved"), nil
	}
	var out evidence.Recovered
	if err := r.parser.Call(ctx, l.Time+5*time.Second, request{Path: path, Limits: l}, &out); err != nil {
		return failed("the parser had to be stopped"), ctx.Err()
	}
	return out, nil
}

func addOnce(to []string, s string) []string {
	if slices.Contains(to, s) {
		return to
	}
	return append(to, s)
}

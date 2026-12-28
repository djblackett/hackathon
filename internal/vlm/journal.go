package vlm

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
)

// Journal keeps finished answers in a file, so that a run that was cut short
// can go on where it stopped. It holds what a model wrote about private files.
//
// Every line carries a checksum and reaches the disk before the next request
// starts. A machine that dies leaves at most one unfinished request and a
// damaged last line, and both are recognised. In M5a the crash left a block of
// zero bytes in the middle of the results instead.
type Journal struct {
	mu      sync.Mutex
	f       *os.File
	entries map[string]Entry
	begun   map[string]int // requests without an outcome, and how often they were begun
	last    string         // the run that ended last without anything after it
	Damaged int            // unreadable lines that were ignored
}

// State says how far a request got.
type State string

const (
	Begun  State = "begun"
	Done   State = "done"
	Failed State = "failed" // no usable answer, and asking again would not help
	Ended  State = "ended"  // the whole run finished

	withdrawn State = "withdrawn" // stopped in good order, as if never begun
)

// Entry is one line.
type Entry struct {
	Key     string    `json:"key"`
	State   State     `json:"state"`
	Reply   *ai.Reply `json:"reply,omitempty"`
	Problem string    `json:"problem,omitempty"`
	Count   int       `json:"count,omitempty"` // files in a run that ended
}

type line struct {
	Entry json.RawMessage `json:"entry"`
	Sum   uint32          `json:"sum"`
}

const maxLine = 1 << 20

// Key identifies a request by everything that decides its answer: the model
// and settings, the question, and the picture as the model sees it. Copies of
// a picture share a key. Any change of model, prompt or setting makes a new one.
func Key(settings string, p ai.Prompt) string {
	h := sha256.New()
	part := func(b []byte) { fmt.Fprintf(h, "%d:", len(b)); h.Write(b) }
	part([]byte(settings))
	part([]byte(p.System))
	part([]byte(p.User))
	part(p.Schema)
	part(fmt.Append(nil, p.MaxTokens, p.Context))
	for _, i := range p.Images {
		part(i)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// OpenJournal reads an existing journal or starts one. Only one run may use
// it. Without a path, answers are only remembered while the program runs, which
// still spares copies of a picture.
func OpenJournal(path string) (*Journal, error) {
	if path == "" {
		return &Journal{entries: map[string]Entry{}, begun: map[string]int{}}, nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lock(f); err != nil {
		f.Close()
		return nil, errors.New("another run is using this journal")
	}
	j := &Journal{f: f, entries: map[string]Entry{}, begun: map[string]int{}}
	in := bufio.NewScanner(f)
	in.Buffer(nil, maxLine)
	some, whole := false, true
	for in.Scan() {
		some = true
		var l line
		var e Entry
		whole = json.Unmarshal(in.Bytes(), &l) == nil && crc32.ChecksumIEEE(l.Entry) == l.Sum && json.Unmarshal(l.Entry, &e) == nil
		if !whole {
			if len(in.Bytes()) > 0 {
				j.Damaged++
				j.last = ""
			}
			continue
		}
		j.note(e)
	}
	if err := in.Err(); err != nil {
		f.Close()
		return nil, errors.New("this is not a journal of this program")
	}
	if j.Damaged > 0 && len(j.entries)+len(j.begun) == 0 {
		f.Close()
		return nil, errors.New("this is not a journal of this program")
	}
	if some && !whole { // never continue a torn line
		if _, err := f.WriteString("\n"); err != nil {
			f.Close()
			return nil, err
		}
	}
	return j, nil
}

func (j *Journal) note(e Entry) {
	j.last = ""
	switch e.State {
	case Begun:
		j.begun[e.Key]++
	case withdrawn:
		delete(j.begun, e.Key)
	case Done, Failed:
		delete(j.begun, e.Key)
		j.entries[e.Key] = e
	case Ended:
		j.last = e.Key
	}
}

func (j *Journal) write(e Entry) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.f == nil {
		j.note(e)
		return nil
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	b, err := json.Marshal(line{raw, crc32.ChecksumIEEE(raw)})
	if err != nil {
		return err
	}
	if len(b) >= maxLine {
		return errors.New("the answer is too long to keep")
	}
	if _, err := j.f.Write(append(b, '\n')); err != nil {
		return err
	}
	j.note(e)
	return j.f.Sync()
}

// Find returns a finished request.
func (j *Journal) Find(key string) (Entry, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e, ok := j.entries[key]
	return e, ok
}

// Interrupted counts how often a request was begun and never finished.
func (j *Journal) Interrupted(key string) int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.begun[key]
}

// Pending counts all requests that were begun and never finished.
func (j *Journal) Pending() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.begun)
}

// Finished reports that a run with this key ended and nothing followed.
func (j *Journal) Finished(run string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.last == run
}

// Answers counts finished requests.
func (j *Journal) Answers() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.entries)
}

func (j *Journal) End(run string, count int) error {
	return j.write(Entry{Key: run, State: Ended, Count: count})
}

func (j *Journal) Close() error {
	if j.f == nil {
		return nil
	}
	return j.f.Close()
}

// Asker is a model. Server and ai.Local implement it.
type Asker interface {
	Ask(context.Context, ai.Prompt) (ai.Reply, error)
}

// Remembering answers from the journal where it can.
type Remembering struct {
	Model    Asker
	Journal  *Journal
	Settings string // identifies the model and its settings

	Reused int // answers that came from the journal
}

const stuckAfter = 2

// Ask looks for a finished answer first. A request that was cut off twice is
// not tried a third time, since it may be what brings the machine down.
func (r *Remembering) Ask(ctx context.Context, p ai.Prompt) (ai.Reply, error) {
	key := Key(r.Settings, p)
	if e, ok := r.Journal.Find(key); ok {
		r.Reused++
		if e.State == Failed {
			return ai.Reply{}, Lasting(e.Problem)
		}
		return *e.Reply, nil
	}
	if r.Journal.Interrupted(key) >= stuckAfter {
		err := Lasting("two earlier runs stopped during this request")
		return ai.Reply{}, errors.Join(err, r.Journal.write(Entry{Key: key, State: Failed, Problem: string(err)}))
	}
	if err := r.Journal.write(Entry{Key: key, State: Begun}); err != nil {
		return ai.Reply{}, fmt.Errorf("the journal could not be written: %w", err)
	}
	reply, err := r.Model.Ask(ctx, p)
	var lasting Lasting
	switch {
	case err == nil:
		err = r.Journal.write(Entry{Key: key, State: Done, Reply: &reply})
	case errors.As(err, &lasting):
		err = errors.Join(err, r.Journal.write(Entry{Key: key, State: Failed, Problem: string(lasting)}))
	default:
		// Cancelled or short of memory. That says nothing about the request.
		r.Journal.forget(key)
	}
	return reply, err
}

// forget makes an orderly stop look different from a crash.
func (j *Journal) forget(key string) { _ = j.write(Entry{Key: key, State: withdrawn}) }

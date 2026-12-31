package vlm

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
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
	kept    map[string]span
	loose   map[string][]byte // kept without a file
	size    int64
	Damaged int // unreadable lines that were ignored
}

// State says how far a request got.
type State string

const (
	Begun  State = "begun"
	Done   State = "done"
	Failed State = "failed" // no usable answer, and asking again would not help
	Ended  State = "ended"  // the whole run finished

	erased    State = "erased"    // see Forget
	kept      State = "kept"      // work of another kind, see Keep
	withdrawn State = "withdrawn" // stopped in good order, as if never begun
)

// Entry is one line.
type Entry struct {
	Key     string          `json:"key"`
	State   State           `json:"state"`
	Reply   *ai.Reply       `json:"reply,omitempty"`
	Problem string          `json:"problem,omitempty"`
	Count   int             `json:"count,omitempty"` // files in a run that ended
	Data    json.RawMessage `json:"data,omitempty"`
}

type line struct {
	Entry json.RawMessage `json:"entry"`
	Sum   uint32          `json:"sum"`
}

// span is where a line starts and how long it is. Kept work can be large, so
// only its place is remembered.
type span struct {
	at int64
	n  int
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
		return newJournal(nil), nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if err := utils.Lock(f); err != nil {
		f.Close()
		return nil, errors.New("another run is using this journal")
	}
	j := newJournal(f)
	in := bufio.NewScanner(f)
	in.Buffer(nil, maxLine)
	some, whole := false, true
	for in.Scan() {
		some = true
		at := j.size
		j.size += int64(len(in.Bytes())) + 1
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
		j.note(e, span{at, len(in.Bytes())})
	}
	if err := in.Err(); err != nil {
		f.Close()
		return nil, errors.New("this is not a journal of this program")
	}
	if j.Damaged > 0 && len(j.entries)+len(j.begun)+len(j.kept) == 0 {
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

func newJournal(f *os.File) *Journal {
	return &Journal{f: f, entries: map[string]Entry{}, begun: map[string]int{}, kept: map[string]span{}, loose: map[string][]byte{}}
}

func (j *Journal) note(e Entry, s span) {
	j.last = ""
	switch e.State {
	case kept:
		if j.f == nil {
			j.loose[e.Key] = e.Data
		} else {
			j.kept[e.Key] = s
		}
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
		j.note(e, span{})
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
	st, err := j.f.Stat() // a torn line may have been closed when the file was opened
	if err != nil {
		return err
	}
	j.note(e, span{st.Size() - int64(len(b)) - 1, len(b)})
	return j.f.Sync()
}

// Keep stores finished work of any kind under a key that covers everything
// the result depends on. Work too large for one line is not kept, which only
// means that a later run repeats it.
func (j *Journal) Keep(key string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) >= maxLine-1024 {
		return nil
	}
	return j.write(Entry{Key: key, State: kept, Data: data})
}

// Recall reads kept work back. Anything unreadable counts as not kept.
func (j *Journal) Recall(key string, v any) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	data, ok := j.loose[key]
	if s, stored := j.kept[key]; stored {
		b := make([]byte, s.n)
		var l line
		var e Entry
		if _, err := j.f.ReadAt(b, s.at); err != nil || json.Unmarshal(b, &l) != nil || crc32.ChecksumIEEE(l.Entry) != l.Sum || json.Unmarshal(l.Entry, &e) != nil || e.Key != key {
			return false
		}
		data, ok = e.Data, true
	}
	return ok && json.Unmarshal(data, v) == nil
}

// Stored lists the keys of kept work that begin like this, in the order in
// which they were last written.
func (j *Journal) Stored(prefix string) []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []string
	for k := range j.kept {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Compare(j.kept[a].at, j.kept[b].at) })
	for _, k := range slices.Sorted(maps.Keys(j.loose)) {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out
}

// Forget removes kept work with keys that begin like this, and reports how much.
// Each line is overwritten where it stands, earlier versions of it included, so
// nothing else moves and a crash loses nothing else. Copies that a file system
// or a drive made of the old content are out of reach.
func (j *Journal) Forget(prefix string) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	keys := map[string]bool{}
	for k := range j.loose {
		if strings.HasPrefix(k, prefix) {
			keys[k] = true
			delete(j.loose, k)
		}
	}
	if j.f == nil {
		return len(keys), nil
	}
	raw, err := json.Marshal(Entry{State: erased})
	if err != nil {
		return 0, err
	}
	blank, err := json.Marshal(line{raw, crc32.ChecksumIEEE(raw)})
	if err != nil {
		return 0, err
	}
	out, err := os.OpenFile(j.f.Name(), os.O_WRONLY, 0) // the journal itself can only append
	if err != nil {
		return 0, err
	}
	defer out.Close()
	in := bufio.NewScanner(io.NewSectionReader(j.f, 0, 1<<62))
	in.Buffer(nil, maxLine)
	for at := int64(0); in.Scan(); at += int64(len(in.Bytes())) + 1 {
		var l line
		var e Entry
		if json.Unmarshal(in.Bytes(), &l) != nil || json.Unmarshal(l.Entry, &e) != nil || e.State != kept || !strings.HasPrefix(e.Key, prefix) {
			continue
		}
		b := bytes.Repeat([]byte{' '}, len(in.Bytes()))
		if copy(b, blank) < len(blank) {
			return len(keys), errors.New("a line is too short to be overwritten")
		}
		if _, err := out.WriteAt(b, at); err != nil {
			return len(keys), err
		}
		keys[e.Key] = true
		delete(j.kept, e.Key)
	}
	if err := in.Err(); err != nil {
		return len(keys), err
	}
	return len(keys), out.Sync()
}

// Kept counts stored work other than answers.
func (j *Journal) Kept() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.kept) + len(j.loose)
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
	utils.Unlock(j.f)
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

// Knows tells whether Ask will answer without the model.
func (r *Remembering) Knows(p ai.Prompt) bool {
	key := Key(r.Settings, p)
	_, ok := r.Journal.Find(key)
	return ok || r.Journal.Interrupted(key) >= stuckAfter
}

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

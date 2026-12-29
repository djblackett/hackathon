package app

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/docfacts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// FactScan says where statements of documents came from and which were kept.
type FactScan struct {
	Read       int `json:"read"`   // documents read in this run
	Reused     int `json:"reused"` // records from the journal
	Recognised int `json:"recognised,omitempty"`
	Kept       int `json:"kept"` // records written to the journal
	// Withheld counts documents with something that may be about a person or an
	// account. Their records are never kept, so they are read again each time.
	Withheld int `json:"withheld"`
	// OtherRules counts records in the journal of another key or other rules.
	OtherRules int `json:"otherRules,omitempty"`
}

const factsPrefix = "facts|"

// leastFacts is room for a record with a few ids.
const leastFacts = 1024

// statements collects facts while texts are read.
type statements struct {
	s      *relater
	key    []byte // nil when nobody asked for facts
	prefix string // of records in the journal
	budget int64
	most   int64 // for one record
	mu     sync.Mutex
	out    *FactScan
}

// IDKey reads the key for kept ids, or makes one. It is a file of its own, so
// that a journal alone gives away nothing.
func IDKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		key := make([]byte, 32)
		_, _ = rand.Read(key) // never fails
		return key, utils.PrivateWrite(path, []byte(hex.EncodeToString(key)+"\n"), false)
	}
	if err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(string(bytes.TrimSpace(b)))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("%q is not a key of this program", filepath.Base(path))
	}
	if st, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("others can read the key %q; allow only yourself to", filepath.Base(path))
	}
	return key, nil
}

// ForgetIDs removes all kept statements of documents from a journal.
func ForgetIDs(j *vlm.Journal) (int, error) { return j.Forget(factsPrefix) }

func (s *relater) startFacts(key []byte) *statements {
	c := &statements{s: s}
	if !s.Versions && !s.References {
		return c
	}
	c.out = &FactScan{}
	s.out.FactScan = c.out
	s.out.Versions["facts"] = docfacts.Scheme + "|" + relate.VersionsVersion + "|" + relate.ReferencesVersion
	if c.key = s.IDKey; c.key == nil {
		// These hashes are not kept.
		own := sha256.Sum256(append([]byte("facts|"), key...))
		c.key = own[:]
	}
	if s.Journal != nil {
		c.prefix = factsPrefix + docfacts.Scheme + "|" + s.TextLimits.Identity() + "|" + textprint.KeyID(c.key) + "|"
		for _, k := range s.Journal.Stored(factsPrefix) {
			if !strings.HasPrefix(k, c.prefix) {
				c.out.OtherRules++
			}
		}
	}
	return c
}

func (c *statements) keeps() bool { return len(c.s.IDKey) > 0 && c.s.Journal != nil }

// leave takes a quarter of the memory limit and returns the rest.
func (c *statements) leave(limit int64) int64 {
	if c.out == nil {
		return limit
	}
	c.budget = limit / 4
	return limit - c.budget
}

// room is how many documents fit at the least size.
func (c *statements) room() int {
	if c.out == nil {
		return math.MaxInt
	}
	return int(c.budget / leastFacts)
}

func (c *statements) divide(files int) {
	c.most = max(leastFacts, c.budget/int64(max(1, files)))
}

// recall reports that nothing has to be read again for a document.
func (c *statements) recall(u *relatedUnit) bool {
	if c.out == nil || u.Text.Words == 0 {
		return true
	}
	var f relate.Facts
	if !c.keeps() || !c.s.Journal.Recall(c.prefix+u.Content, &f) || f.Scheme != docfacts.Scheme || f.Key != textprint.KeyID(c.key) {
		return false
	}
	c.out.Reused++
	f.Thin(c.most)
	u.Facts = &f
	return true
}

// take accepts what was read. Several workers call it.
func (c *statements) take(u *relatedUnit, f *relate.Facts, outcome relate.Outcome) {
	if c.out == nil || f == nil {
		return
	}
	kept := false
	if c.keeps() && !f.Withheld && (outcome == relate.Whole || outcome == relate.Partly) {
		// A journal that cannot be written only costs a later run some time.
		kept = c.s.Journal.Keep(c.prefix+u.Content, f) == nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.out.Read++
	if kept {
		c.out.Kept++
	}
	if f.Withheld {
		c.out.Withheld++
	}
	f.Thin(c.most)
	u.Facts = f
}

func (c *statements) recognised(u *relatedUnit, d textprint.Document) {
	if c.out == nil {
		return
	}
	f := docfacts.Read(d, c.key)
	f.Thin(c.most)
	u.Facts = &f
	c.out.Recognised++
}

func (s *relater) unsupportedFacts() {
	s.out.Unsupported = slices.Clone(s.out.Unsupported)
	s.out.Unsupported[2] = "an order of versions that no document or file states, and which file is the original"
	s.out.Unsupported = append(s.out.Unsupported, "ids without a label, ids with labels in other languages than English and French, and tracked changes")
	if !s.Versions {
		s.out.NotLooked = append(s.out.NotLooked, "versions and their order, and pages and pictures of documents; add --versions")
	}
	if !s.References {
		s.out.NotLooked = append(s.out.NotLooked, "ids that documents share or refer to; add --references")
	}
}

func (s *relater) incompleteFacts() {
	r := &s.out
	say := func(what string, n int, of string) {
		if n > 0 {
			r.Incomplete = append(r.Incomplete, fmt.Sprintf("%s: %d %s", what, n, of))
		}
	}
	if v := r.Summary.Versions; v != nil {
		say("versions, too many in one family to look for an order", v.Large, "families")
	}
	if v := r.Summary.References; v != nil {
		say("ids, limit for one document or for memory", v.Dropped, "ids left out")
		say("references, limit on relations in a report", v.Unlisted, "not listed")
	}
}

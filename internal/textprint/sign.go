package textprint

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Scheme names everything that decides a signature. Signatures of different
// schemes share nothing.
const Scheme = "text-1 strict-1 words-1 4-words/2048 details-1/256"

const (
	// Together is how many words make one fingerprint.
	Together = 4
	// MostPrints and MostDetails bound a signature to about 25 KB.
	MostPrints  = 2048
	MostDetails = 256
	mostRunning = 16
)

type signer struct {
	key []byte
	buf []byte
}

// sum hashes parts so that no two lists of parts look alike. The key comes
// first and only part of the result is kept, so SHA-256 serves as a keyed hash.
func (s *signer) sum(kind byte, parts ...string) (out [32]byte) {
	b := append(append(s.buf[:0], s.key...), kind)
	for _, p := range parts {
		b = binary.AppendUvarint(b, uint64(len(p)))
		b = append(b, p...)
	}
	s.buf = b
	return sha256.Sum256(b)
}

func (s *signer) short(kind byte, parts ...string) uint64 {
	h := s.sum(kind, parts...)
	return binary.LittleEndian.Uint64(h[:])
}

func (s *signer) long(kind byte, parts ...string) string {
	h := s.sum(kind, parts...)
	return hex.EncodeToString(h[:16])
}

// Hash is a keyed hash of a list of values, for other records of documents. The
// kind keeps hashes of different things apart; signatures use small letters.
func Hash(key []byte, kind byte, parts ...string) uint64 {
	return (&signer{key: key}).short(kind, parts...)
}

// KeyID tells keys apart without giving them away.
func KeyID(key []byte) string { return (&signer{key: key}).long('k')[:16] }

// Sign makes the signature of a document. The key must have 32 random bytes.
func Sign(d Document, key []byte) relate.Text {
	s := &signer{key: key}
	t := relate.Text{Scheme: Scheme, Key: KeyID(key), Format: d.Format, Class: d.Class, Outcome: d.Outcome, Why: d.Why, Recognised: d.Recognised, Pages: d.Pages}
	if t.Outcome == "" {
		t.Outcome = relate.Whole
	}
	strict := Strict(d)
	if strict == "" {
		if t.Outcome == relate.Whole {
			t.Outcome, t.Why = relate.Plain, "no stored text"
		}
		return t
	}
	words := tokens(d)
	why, some := garbled(strict, words)
	if some && t.Outcome == relate.Whole {
		t.Outcome, t.Why = relate.Partly, "some characters cannot be read"
	}
	if why != "" {
		t.Outcome, t.Why = relate.Garbled, why
		return t
	}
	for _, b := range d.Blocks {
		if strings.TrimSpace(b.Text) == "" {
			continue
		}
		t.Blocks++
		if b.Heading {
			t.Headings++
		}
	}
	t.Words, t.Characters = len(words), len([]rune(strict))
	t.Strict = s.long('s', strict)
	all := make([]string, len(words))
	for i, w := range words {
		all[i] = w.text
	}
	t.Same = s.long('w', all...)
	t.Prints, t.At, t.Level = s.prints(all)
	t.Details, t.DetailLevel = s.details(words)
	seen := map[uint64]bool{}
	for _, line := range d.Running {
		if h := s.short('r', Words(Document{Blocks: []Block{{Text: line}}})...); !seen[h] && len(seen) < mostRunning {
			seen[h] = true
			t.Running = append(t.Running, h)
		}
	}
	slices.Sort(t.Running)
	return t
}

// Prints returns the hashes of all runs of n words, for comparing methods.
func Prints(words []string, n int, key []byte) []uint64 {
	s := &signer{key: key}
	out := make([]uint64, 0, len(words))
	for i := 0; i+n <= len(words); i++ {
		out = append(out, s.short('p', words[i:i+n]...))
	}
	return out
}

// level is the least level at which no more than most values stay. A value
// stays when it is small enough, so what stays at one level is part of what
// stays at any lower one.
func level(ascending []uint64, most int) uint8 {
	if len(ascending) <= most {
		return 0
	}
	for l := uint8(1); l < 64; l++ {
		n, _ := slices.BinarySearch(ascending, uint64(math.MaxUint64)>>l+1)
		if n <= most {
			return l
		}
	}
	return 64
}

func (s *signer) prints(words []string) ([]uint64, []uint16, uint8) {
	type found struct {
		h  uint64
		at uint16
	}
	var all []found
	for i := 0; i+Together <= len(words); i++ {
		all = append(all, found{s.short('p', words[i:i+Together]...), uint16(i * (1 << 16) / len(words))})
	}
	slices.SortFunc(all, func(a, b found) int { return cmp.Or(cmp.Compare(a.h, b.h), cmp.Compare(a.at, b.at)) })
	all = slices.CompactFunc(all, func(a, b found) bool { return a.h == b.h })
	hashes := make([]uint64, len(all))
	for i, x := range all {
		hashes[i] = x.h
	}
	l := level(hashes, MostPrints)
	n := len(hashes)
	if l > 0 {
		n, _ = slices.BinarySearch(hashes, uint64(math.MaxUint64)>>l+1)
	}
	at := make([]uint16, n)
	for i := range at {
		at[i] = all[i].at
	}
	return slices.Clone(hashes[:n]), at, l
}

// details finds values that make a document this one and not another of its
// kind. The place of a value is given by the two words before it, so the same
// form filled in twice has equal places with different values.
func (s *signer) details(words []word) ([]relate.Detail, uint8) {
	var out []relate.Detail
	one, two := "", "" // the last words that are no values
	since := 0
	add := func(kind byte, value ...string) {
		since++
		out = append(out, relate.Detail{Slot: s.short(kind, one, two, string(rune('0'+min(since, 9)))), Value: s.short('v', value...)})
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		if w.digit {
			add('d', w.text)
			continue
		}
		if w.upper && !w.first {
			name := []string{w.text}
			for i+1 < len(words) && words[i+1].upper && !words[i+1].first && !words[i+1].apart && len(name) < 6 {
				i++
				name = append(name, words[i].text)
			}
			add('n', name...)
			continue
		}
		if r := []rune(w.text)[0]; !unicode.IsLetter(r) {
			continue // a currency sign
		}
		one, two, since = two, w.text, 0
	}
	slices.SortFunc(out, func(a, b relate.Detail) int {
		return cmp.Or(cmp.Compare(a.Slot, b.Slot), cmp.Compare(a.Value, b.Value))
	})
	out = slices.Compact(out)
	slots := make([]uint64, len(out))
	for i, x := range out {
		slots[i] = x.Slot
	}
	l := level(slots, MostDetails)
	n := len(out)
	if l > 0 {
		n, _ = slices.BinarySearch(slots, uint64(math.MaxUint64)>>l+1)
	}
	return slices.Clip(out[:n]), l
}

// garbled recognises stored text that is no text, as in PDFs whose letters
// cannot be mapped back. some reports that a smaller part is unreadable, as
// formulas often are.
func garbled(strict string, words []word) (why string, some bool) {
	strange, all := 0, 0
	for _, r := range strict {
		if r == ' ' {
			continue
		}
		all++
		if r == unicode.ReplacementChar || unicode.Is(unicode.Co, r) {
			strange++
		}
	}
	if strange*5 > all {
		return "many characters cannot be read", false
	}
	some = strange*200 > all
	single, letters := 0, 0
	for _, w := range words {
		r := []rune(w.text)
		if w.digit || !unicode.IsLetter(r[0]) || unsegmented(r[0]) {
			continue
		}
		letters++
		if len(r) == 1 {
			single++
		}
	}
	if letters >= 30 && single*2 > letters {
		return "words are stored as single letters", false
	}
	return "", some
}

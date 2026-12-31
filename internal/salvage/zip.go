package salvage

import (
	"bytes"
	"compress/bzip2"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

const (
	entryMark = "PK\x03\x04"
	indexMark = "PK\x01\x02"
	endMark   = "PK\x05\x06"
	lateMark  = "PK\x07\x08"
	longest   = 4096 // bytes of a stored name
)

const (
	methodStored  = 0
	methodDeflate = 8
	methodBzip2   = 12
)

var methods = map[uint16]string{0: "stored", 1: "Shrink", 2: "Reduce", 3: "Reduce", 4: "Reduce", 5: "Reduce", 6: "Implode", 8: "Deflate", 9: "Deflate64", 10: "PKWARE Implode", 12: "BZip2", 14: "LZMA", 16: "CMPSC", 18: "Terse", 19: "LZ77", 20: "Zstandard", 93: "Zstandard", 94: "MP3", 95: "XZ", 96: "JPEG", 97: "WavPack", 98: "PPMd", 99: "AES"}

// entry is one member of an archive as its own header describes it.
type entry struct {
	name          string // as stored. It is shown and compared, and never used as a path
	id            string
	method        uint16
	locked        bool
	late          bool // size and checksum stand behind the data
	crc           uint32
	packed, bytes int64 // as stated
	from, at, end int64 // header, data, and the end of the data
	size          int64 // unpacked bytes that were read
	sum           uint32
	check         evidence.Check
	whole, cut    bool
	sure          bool // the sizes confirm where it ends
	old, inside   bool
	holder        string // the damaged entry it stands in
	rival         bool   // another entry has the same name and other content
	notes         []string
	head          []byte
	used          string                 // text or properties, if the document text came from it
	load          func() ([]byte, error) // reads an entry of a whole archive
}

func (e *entry) note(s string) { e.notes = addOnce(e.notes, s) }

// listed is a surviving record of the archive's directory.
type listed struct {
	name          string
	crc           uint32
	packed, bytes int64
}

type archive struct {
	*work
	b       []byte
	entries []*entry
	index   []listed
	limits  []string
}

func (a *archive) limitNote(s string) { a.limits = addOnce(a.limits, s) }

// readZIP finds the entries of an archive by their own headers.
func readZIP(w *work, b []byte) evidence.Recovered {
	a := &archive{work: w, b: b}
	a.scan()
	a.directory()
	a.compare()
	r := evidence.Recovered{Format: "zip", Outcome: evidence.RecoveredNothing, Why: "no entry of an archive was found"}
	if len(a.entries) == 0 {
		r.Outcome = evidence.RecoveredNone
		return r
	}
	r.Lost = a.lost()
	if len(r.Lost) == 0 && !slices.ContainsFunc(a.entries, func(e *entry) bool { return !e.whole && !e.locked }) {
		r.Outcome, r.Why = evidence.RecoveredNone, "the archive is complete, so nothing has to be recovered"
		return r
	}
	locked := 0
	for _, e := range a.entries {
		if e.locked {
			locked++
		}
	}
	if locked == len(a.entries) {
		r.Outcome, r.Why = evidence.RecoveredLocked, "its entries are encrypted"
	} else {
		r.Text = a.document(&r)
	}
	whole := 0
	for _, e := range a.entries {
		p := e.part()
		a.open = append(a.open, func() ([]byte, error) { return a.data(e) })
		if r.Parts = append(r.Parts, p); p.Whole {
			whole++
		}
	}
	if r.Outcome == evidence.RecoveredNothing && (whole > 0 || len(r.Text) > 0) {
		r.Outcome, r.Why = evidence.RecoveredSome, fmt.Sprintf("%d of %d entries are whole, and %d lines of text were read", whole, len(r.Parts), len(r.Text))
	} else if r.Outcome == evidence.RecoveredNothing {
		r.Why = "no entry is whole, and none holds readable text"
	}
	r.Limits = a.limits
	return r
}

func (a *archive) scan() {
	doubtful, holder := int64(0), "" // up to here, entries may belong to an archive in a damaged entry
	for i := int64(0); !a.over(); {
		n := bytes.Index(a.b[i:], []byte(entryMark))
		if n < 0 {
			return
		}
		from := i + int64(n)
		e := header(a.b, from)
		if e == nil {
			i = from + 4
			continue
		}
		if e.inside = e.from < doubtful; e.inside {
			e.holder = holder
		}
		stated := a.measure(e)
		if strings.HasSuffix(e.name, "/") && e.whole && e.size == 0 {
			i = e.end // a folder
			continue
		}
		if a.entries = append(a.entries, e); len(a.entries) >= a.limit.Parts {
			a.stop = fmt.Sprintf("only the first %d entries were read", len(a.entries))
		}
		switch {
		case e.whole || e.sure, stated > e.at && stated < int64(len(a.b)) && marked(a.b, stated):
			if !e.whole && !e.sure {
				e.end = stated
			}
			i = e.end
		default:
			i = e.at
			if e.cut {
				stated = int64(len(a.b))
			}
			if end := min(stated, int64(len(a.b))); end > doubtful {
				doubtful = end
				if !e.inside {
					holder = shown(e.name)
				}
			}
		}
	}
}

func marked(b []byte, at int64) bool {
	for _, m := range []string{entryMark, indexMark, lateMark, endMark} {
		if bytes.HasPrefix(b[min(at, int64(len(b))):], []byte(m)) {
			return true
		}
	}
	return false
}

// header reads the header of an entry, or returns nil if these bytes can't be
// one.
func header(b []byte, from int64) *entry {
	h := b[from:]
	if len(h) < 30 {
		return nil
	}
	u16 := func(i int) uint16 { return binary.LittleEndian.Uint16(h[i:]) }
	u32 := func(i int) uint32 { return binary.LittleEndian.Uint32(h[i:]) }
	flags, names, extras := u16(6), int(u16(26)), int(u16(28))
	e := &entry{method: u16(8), locked: flags&1 != 0, late: flags&8 != 0, crc: u32(14), packed: int64(u32(18)), bytes: int64(u32(22)), from: from, check: evidence.CheckNone}
	if _, known := methods[e.method]; !known || h[4] > 63 || names == 0 || names > longest || 30+names+extras > len(h) {
		return nil
	}
	e.name = storedName(h[30:30+names], flags&0x800 != 0)
	e.at = from + int64(30+names+extras)
	e.end = e.at
	for x := h[30+names : 30+names+extras]; len(x) >= 4; {
		kind, n := binary.LittleEndian.Uint16(x), int(binary.LittleEndian.Uint16(x[2:]))
		if n > len(x)-4 {
			break
		}
		if v := x[4 : 4+n]; kind == 1 { // the values that don't fit into 32 bits
			for _, to := range []*int64{&e.bytes, &e.packed} {
				if *to == 1<<32-1 && len(v) >= 8 {
					*to = int64(binary.LittleEndian.Uint64(v) & (1<<63 - 1))
					v = v[8:]
				}
			}
		}
		x = x[4+n:]
	}
	return e
}

func storedName(b []byte, isUTF8 bool) string {
	if isUTF8 || utf8.Valid(b) {
		return strings.ToValidUTF8(string(b), "\ufffd")
	}
	out, _ := charmap.CodePage437.NewDecoder().Bytes(b)
	return string(out)
}

// shown is a stored name without anything that could disturb a terminal or
// a report.
func shown(s string) string {
	return evidence.Clip(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '\ufffd'
	}, s), 500)
}

// measure finds where the data of an entry ends and whether it agrees with
// what the archive says about it. It returns the end that the header states.
func (a *archive) measure(e *entry) (stated int64) {
	size := int64(len(a.b))
	sized := !e.late || e.packed > 0
	stated = e.at
	if sized {
		if stated = size + 1; e.packed <= size {
			stated = e.at + e.packed
		}
	}
	fits := sized && stated <= size
	switch {
	case e.locked:
		if e.note("encrypted, so it stays closed"); fits {
			e.end = stated
		}
	case e.method == methodDeflate:
		a.inflate(e, sized)
	case e.method == methodStored && !sized:
		a.search(e)
	case e.method == methodStored && e.packed != e.bytes:
		e.note("its two stated sizes contradict each other")
	case e.method == methodStored && !fits:
		e.cut = true
		e.end = size
		e.note("it breaks off, or its stated size is wrong")
	case e.method == methodStored:
		e.end = stated
		a.judge(e, bytes.NewReader(a.b[e.at:e.end]))
	case !fits:
		e.note("its end is unknown")
	case e.method == methodBzip2:
		e.end = stated
		a.judge(e, bzip2.NewReader(bytes.NewReader(a.b[e.at:e.end])))
	default:
		e.end = stated
		e.note("its packing (" + methods[e.method] + ") is not supported")
	}
	return stated
}

// judge reads an entry of known extent and compares size and checksum.
func (a *archive) judge(e *entry, r io.Reader) {
	if err := a.sumUp(e, r); err != nil {
		e.note(why(err))
		return
	}
	a.agree(e, e.crc, e.bytes, 0)
}

// agree compares the content with the stated checksum and size.
func (a *archive) agree(e *entry, crc uint32, bytes, packed int64) {
	if e.sum == crc && e.size == bytes {
		e.check, e.whole = evidence.CheckSum, true
		if packed > 0 && packed != e.end-e.at {
			e.note("its stated packed size is wrong, but its content agrees with the checksum")
		}
		return
	}
	e.check = evidence.CheckFailed
	e.sure = packed == 0 || packed == e.end-e.at
	e.note("its content does not agree with the stored checksum and size")
}

func why(err error) string {
	if errors.Is(err, errLimit) {
		return "it is larger than the limits allow"
	}
	return "its packed data is damaged"
}

// sumUp unpacks without keeping more than the first bytes.
func (a *archive) sumUp(e *entry, r io.Reader) error {
	e.sum, e.size, e.head = 0, 0, nil
	return a.drain(r, max(1, int64(len(a.b))-e.at), func(b []byte) {
		if len(e.head) < 512 {
			e.head = append(e.head, b[:min(len(b), 512-len(e.head))]...)
		}
		e.sum = crc32.Update(e.sum, crc32.IEEETable, b)
		e.size += int64(len(b))
	})
}

// inflate relies on the end mark that packed data carries itself, so that
// sizes in the archive only have to confirm it.
func (a *archive) inflate(e *entry, sized bool) {
	in := bytes.NewReader(a.b[e.at:])
	z := flate.NewReader(in) // reads byte by byte, so it stops right behind the end
	err := a.sumUp(e, z)
	e.end = int64(len(a.b)) - int64(in.Len())
	switch {
	case err != nil && in.Len() == 0 && errors.Is(err, io.ErrUnexpectedEOF):
		e.cut = true
		e.note("it breaks off")
	case err != nil:
		if e.end = e.at; sized && e.packed <= int64(len(a.b))-e.at {
			e.end = e.at + e.packed
		}
		e.note(why(err))
	case !e.late:
		a.agree(e, e.crc, e.bytes, e.packed)
	default:
		a.late(e)
	}
}

// late compares with the values that stand behind the data. Their signature is
// optional, and their sizes have 32 or 64 bits.
func (a *archive) late(e *entry) {
	rest := a.b[e.end:]
	signed := bytes.HasPrefix(rest, []byte(lateMark))
	if signed {
		rest = rest[4:]
	}
	packed := e.end - e.at
	if len(rest) >= 12 {
		crc := binary.LittleEndian.Uint32(rest)
		short := int64(binary.LittleEndian.Uint32(rest[4:])) == packed && int64(binary.LittleEndian.Uint32(rest[8:])) == e.size
		wide := len(rest) >= 20 && binary.LittleEndian.Uint64(rest[4:]) == uint64(packed) && binary.LittleEndian.Uint64(rest[12:]) == uint64(e.size)
		switch {
		case (short || wide) && crc == e.sum:
			e.check, e.whole = evidence.CheckSum, true
			return
		case short || wide || signed:
			e.check, e.sure = evidence.CheckFailed, short || wide
			e.note("its content does not agree with the stored checksum and size")
			return
		}
	}
	e.note("the checksum that should follow it is missing")
}

// search looks for the end of an entry that is not packed and has no stated
// size. Only a record whose size and checksum both fit counts as the end.
func (a *archive) search(e *entry) {
	b := a.b[e.at:]
	var sum uint32
	done := 0
	for i, tries := 0, 0; tries < 10_000 && !a.over(); tries++ {
		n := bytes.Index(b[i:], []byte(lateMark))
		if n < 0 || i+n+16 > len(b) {
			break
		}
		at := i + n
		i = at + 4
		if int64(binary.LittleEndian.Uint32(b[at+8:])) != int64(at) || int64(binary.LittleEndian.Uint32(b[at+12:])) != int64(at) {
			continue
		}
		sum = crc32.Update(sum, crc32.IEEETable, b[done:at])
		if done = at; sum == binary.LittleEndian.Uint32(b[at+4:]) {
			e.end, e.size, e.sum = e.at+int64(at), int64(at), sum
			e.head = b[:min(at, 512)]
			e.check, e.whole = evidence.CheckSum, true
			return
		}
	}
	e.note("neither its size nor its end is known")
}

// directory reads the records of the archive's own list that survive. They
// stand behind all entries.
func (a *archive) directory() {
	i := int64(0)
	for _, e := range a.entries {
		if !e.inside && e.whole {
			i = max(i, e.end)
		}
	}
	for len(a.index) < a.limit.Parts && !a.over() {
		n := bytes.Index(a.b[i:], []byte(indexMark))
		if n < 0 {
			return
		}
		i += int64(n)
		h := a.b[i:]
		if len(h) < 46 {
			return
		}
		names, extras, remarks := int(binary.LittleEndian.Uint16(h[28:])), int(binary.LittleEndian.Uint16(h[30:])), int(binary.LittleEndian.Uint16(h[32:]))
		if _, known := methods[binary.LittleEndian.Uint16(h[10:])]; !known || names == 0 || names > longest || 46+names+extras+remarks > len(h) {
			i += 4
			continue
		}
		a.index = append(a.index, listed{name: storedName(h[46:46+names], h[9]&8 != 0), crc: binary.LittleEndian.Uint32(h[16:]), packed: int64(binary.LittleEndian.Uint32(h[20:])), bytes: int64(binary.LittleEndian.Uint32(h[24:]))})
		i += int64(46 + names + extras + remarks)
	}
}

// compare settles which entries count: by the directory where it survives, and
// not at all where two entries share a name and nothing decides between them.
func (a *archive) compare() {
	index := map[string]listed{}
	for _, l := range a.index {
		index[l.name] = l
	}
	same := map[string][]*entry{}
	taken := map[string]int{}
	for _, e := range a.entries {
		if l, ok := index[e.name]; ok && !e.inside && !e.locked && e.check == evidence.CheckNone && e.size > 0 && !e.cut && l.crc == e.sum && l.bytes == e.size && l.packed == e.end-e.at {
			e.check, e.whole = evidence.CheckSum, true // the directory still has the checksum
			e.notes = []string{"the checksum comes from the archive's directory"}
		}
		if !e.inside {
			same[e.name] = append(same[e.name], e)
		} else {
			e.note("it stands inside a damaged entry and may belong to an archive in there")
		}
		if e.id = shown(e.name); taken[e.id] > 0 {
			e.id = fmt.Sprintf("%s (%d)", e.id, taken[e.id]+1)
		}
		taken[shown(e.name)]++
	}
	for name, all := range same {
		if len(all) < 2 {
			continue
		}
		l, known := index[name]
		current := slices.ContainsFunc(all, func(e *entry) bool { return known && e.whole && e.sum == l.crc })
		for _, e := range all {
			switch {
			case current && (!e.whole || e.sum != l.crc):
				e.old = true
				e.note("the archive's directory points to another entry with this name")
			case !current && (!e.whole || e.sum != all[0].sum || !all[0].whole):
				for _, x := range all {
					x.rival = true
					x.note("another entry has the same name and other content. Which one counts is unknown")
				}
			}
		}
	}
}

func (a *archive) lost() (out []string) {
	if a.entries[0].from > 0 {
		out = append(out, "beginning")
	}
	have := map[string]bool{}
	for _, e := range a.entries {
		have[e.name] = true
	}
	gone := 0
	for _, l := range a.index {
		if !have[l.name] {
			gone++
		}
	}
	if gone > 0 {
		out = append(out, fmt.Sprintf("%d entries that the directory lists", gone))
	}
	if len(a.index) == 0 {
		out = append(out, "directory")
	}
	last := int64(0) // an archive inside has an end of its own
	for _, e := range a.entries {
		if e.whole && !e.inside {
			last = max(last, e.end)
		}
	}
	if !bytes.Contains(a.b[max(last, int64(len(a.b))-1<<16):], []byte(endMark)) {
		out = append(out, "end")
	}
	return out
}

func (e *entry) part() evidence.RecoveredPart {
	p := evidence.RecoveredPart{ID: e.id, Kind: "entry", From: e.at, To: e.end, Bytes: e.size, Method: methods[e.method], Check: e.check, Whole: e.whole, Old: e.old, Inside: e.holder, Notes: e.notes}
	p.Integrity = integrity(p)
	if e.check == evidence.CheckSum {
		p.Sum = fmt.Sprintf("crc32 %08x", e.sum)
	}
	if e.used != "" {
		p.Kind = e.used
	}
	if p.Format = contentFormat(e.head); slices.Contains([]string{"jpeg", "png", "gif", "webp", "tiff", "bmp"}, p.Format) {
		p.Kind = "picture"
	}
	return p
}

// contentFormat names a format by the first bytes of the content.
func contentFormat(b []byte) string {
	for _, m := range []struct{ mark, format string }{
		{"\xff\xd8\xff", "jpeg"}, {"\x89PNG\r\n\x1a\n", "png"}, {"GIF8", "gif"}, {"II*\x00", "tiff"}, {"MM\x00*", "tiff"}, {"BM", "bmp"},
		{"%PDF-", "pdf"}, {entryMark, "zip"}, {"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1", "ole"}, {"<?xml", "xml"}, {"\xef\xbb\xbf<?xml", "xml"},
	} {
		if bytes.HasPrefix(b, []byte(m.mark)) {
			return m.format
		}
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return "webp"
	}
	return ""
}

// content unpacks an entry again, to be read as text. Of an entry that breaks
// off it returns the part before the break.
func (a *archive) content(e *entry) []byte {
	if !e.whole && !e.cut || e.old || e.rival || e.inside {
		return nil
	}
	b, err := a.data(e)
	if err != nil && !e.cut {
		return nil
	}
	return b
}

// data unpacks an entry whose end is known.
func (a *archive) data(e *entry) ([]byte, error) {
	if e.load != nil {
		return e.load()
	}
	in := bytes.NewReader(a.b[e.at:e.end])
	var r io.Reader = in
	switch e.method {
	case methodDeflate:
		r = flate.NewReader(in)
	case methodBzip2:
		r = bzip2.NewReader(in)
	}
	return a.unpack(r, e.end-e.at)
}

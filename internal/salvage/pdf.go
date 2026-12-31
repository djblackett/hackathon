package salvage

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/ascii85"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"golang.org/x/image/tiff/lzw"
	"golang.org/x/text/encoding/charmap"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
)

// object is one object that parsed completely, whatever stands around it.
type object struct {
	num, gen int
	from, to int // its bytes in the file. Objects in an object stream have those of the stream
	value    any
	stream   bool
	at, end  int  // of the stream's data
	ended    bool // the end mark of the stream or object was found
	old      bool // a later object has the same number
	used     bool // a current page shows it
	page     int
}

func (o *object) id() string { return fmt.Sprintf("object %d %d", o.num, o.gen) }

func (o *object) dict() dict {
	d, _ := o.value.(dict)
	return d
}

type document struct {
	*work
	b        []byte
	nodes    int
	all      []*object
	now      map[int]*object // the last version of each number
	info     *object
	locked   bool
	saves    int // end-of-file marks, one for each time it was saved
	fonts    map[*object]*font
	direct   map[string]*font
	outdated bool
	torn     bool        // text that was read breaks off
	broken   []object    // marks of objects whose content can't be read
	unread   int         // letters without a known meaning
	clear    map[int]int // letters read on each page, less those that were not
	read     int
	limits   []string
	byName   map[name][]any // fonts by the names that pages use
	text     []piece
	written  int
}

// readPDF finds the objects of a PDF by their own marks.
func readPDF(w *work, b []byte) evidence.Recovered {
	d := openPDF(w, b)
	r := evidence.Recovered{Format: "pdf", Outcome: evidence.RecoveredNothing, Why: "no whole part with readable content was found"}
	if d.locked {
		r.Outcome, r.Why = evidence.RecoveredLocked, "its contents are encrypted"
		return r
	}
	r.Lost = d.lost()
	d.pages(&r)
	r.Text = append(d.properties(), d.lines()...)
	for page, n := range d.clear {
		if page > 0 && n < 0 {
			r.Unclear = append(r.Unclear, page)
		}
	}
	slices.Sort(r.Unclear)
	r.Parts = d.parts()
	if d.unread > 0 && d.read+d.unread > 0 {
		if share := 100 * d.unread / (d.read + d.unread); share > 0 {
			d.limit(fmt.Sprintf("%d %% of the letters can't be read, because their code tables are lost or were never there", share))
		}
	}
	r.Limits, r.Outdated = d.limits, d.outdated
	if len(r.Text)+len(r.Parts) > 0 {
		r.Outcome, r.Why = evidence.RecoveredSome, fmt.Sprintf("%d lines of text and %d parts were read from single objects", len(r.Text), len(r.Parts))
	}
	return r
}

func openPDF(w *work, b []byte) *document {
	d := &document{clear: map[int]int{}, work: w, b: b, nodes: maxNodes, now: map[int]*object{}, fonts: map[*object]*font{}, direct: map[string]*font{}}
	d.scan()
	d.trailers()
	d.unfold()
	d.versions()
	return d
}

// Leading reads the text of the first pages of an intact PDF, in the order in
// which they draw it. It is for documents whose letters or letter widths the
// ordinary parser doesn't know, and ok is false unless the document states its
// pages, none of these is mostly unreadable, and no limit was reached.
func Leading(ctx context.Context, b []byte, pages int, l Limits) (lines []evidence.RecoveredText, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, l.Time)
	defer cancel()
	d := openPDF(&work{ctx: ctx, limit: l}, b)
	if d.locked || d.outdated || d.over() {
		return nil, false
	}
	order, stated := d.order()
	if !stated {
		return nil, false
	}
	d.names()
	for _, p := range order {
		if p.number > 0 && p.number <= pages {
			d.page(p.object, p.number, false)
		}
	}
	for page := 1; page <= pages; page++ {
		if d.torn || d.clear[page] < 0 {
			return nil, false
		}
	}
	for _, t := range d.lines() {
		if t.Page > 0 { // and not outside the visible part of a page
			lines = append(lines, t)
		}
	}
	return lines, len(lines) > 0 && !d.over()
}

func (d *document) limit(s string) { d.limits = addOnce(d.limits, s) }

func (d *document) parser(b []byte, at int) *parser { return &parser{b: b, i: at, nodes: &d.nodes} }

var (
	objMark   = []byte(" obj")
	endStream = []byte("endstream")
	nextMark  = regexp.MustCompile(`[\r\n]\d{1,10} \d{1,5} obj\b`)
)

// heading reads the two numbers in front of an object mark, backwards.
func heading(b []byte, mark int) (num, gen, from int, ok bool) {
	back := func(i int) (n, start int, ok bool) {
		for i > 0 && space(b[i-1]) {
			i--
		}
		end := i
		for i > 0 && end-i < 11 && b[i-1] >= '0' && b[i-1] <= '9' {
			i--
		}
		if i == end || end-i > 10 {
			return 0, 0, false
		}
		for _, c := range b[i:end] {
			n = n*10 + int(c-'0')
		}
		return n, i, true
	}
	gen, at, ok := back(mark)
	if !ok || at == 0 || !space(b[at-1]) {
		return 0, 0, 0, false
	}
	num, from, ok = back(at)
	return num, gen, from, ok && num > 0 && num <= 1<<31 && gen <= 65535
}

// scan walks through the file once. The content of strings and streams is
// passed over, so marks inside them are not taken for objects.
func (d *document) scan() {
	b := d.b
	d.saves = bytes.Count(b, []byte("%%EOF"))
	for i := 0; !d.over(); {
		n := bytes.Index(b[i:], objMark)
		if n < 0 {
			return
		}
		mark := i + n
		i = mark + len(objMark)
		num, gen, from, ok := heading(b, mark)
		if !ok || i < len(b) && !space(b[i]) && !delimiter(b[i]) {
			continue
		}
		p := d.parser(b, i)
		v, ok := p.operand(0)
		if d.nodes < 0 {
			d.stop = "it holds too many values"
			return
		}
		if !ok {
			d.broken = append(d.broken, object{num: num, from: from})
			continue // go on right behind the mark
		}
		o := &object{num: num, gen: gen, from: from, value: v}
		p.blank()
		if _, isDict := v.(dict); isDict && bytes.HasPrefix(b[p.i:], []byte("stream")) {
			at := p.i + len("stream")
			switch {
			case bytes.HasPrefix(b[at:], []byte("\r\n")):
				at += 2
			case at < len(b) && (b[at] == '\n' || b[at] == '\r'):
				at++
			}
			o.stream, o.at = true, at
			d.measure(o)
			o.to = o.end
			if o.ended {
				o.to = min(len(b), o.end+bytes.Index(b[o.end:], endStream)+len(endStream))
			}
		} else {
			o.to = p.i
			o.ended = bytes.HasPrefix(b[p.i:], []byte("endobj"))
		}
		i = max(i, o.to)
		if d.all = append(d.all, o); len(d.all) >= d.work.limit.Parts {
			d.stop = fmt.Sprintf("only the first %d objects were read", len(d.all))
		}
	}
}

// measure finds the end of a stream: the stated length if the end mark
// follows there, and else the next end mark that belongs to this object.
func (d *document) measure(o *object) {
	b, at := d.b, o.at
	if n, ok := integer(o.dict()["Length"]); ok && n >= 0 && n <= len(b)-at {
		rest := b[at+n:]
		if bytes.HasPrefix(bytes.TrimLeft(rest[:min(len(rest), 16)], "\r\n \t"), endStream) {
			o.end, o.ended = at+n, true
			return
		}
	}
	end := bytes.Index(b[at:], endStream)
	o.ended = end >= 0
	if end = at + end; !o.ended {
		end = len(b)
	}
	// Without a true length, an object that begins in between shows that the
	// end mark of this one is lost.
	if m := nextMark.FindIndex(b[at:end]); m != nil {
		o.end, o.ended = at+m[0], false
		return
	}
	if o.ended {
		if end > at && b[end-1] == '\n' {
			end--
		}
		if end > at && b[end-1] == '\r' {
			end--
		}
	}
	o.end = end
}

// trailers reads what remains of the file's ends.
func (d *document) trailers() {
	for i := 0; ; {
		n := bytes.Index(d.b[i:], []byte("trailer"))
		if n < 0 {
			return
		}
		i += n + len("trailer")
		if v, ok := d.parser(d.b, i).next(0); ok {
			d.trailer(v)
		}
	}
}

func (d *document) trailer(v any) {
	t, _ := v.(dict)
	d.locked = d.locked || t["Encrypt"] != nil
	if r, ok := t["Info"].(ref); ok {
		d.info = &object{num: r.num}
	}
}

// unfold adds the objects inside object streams, at the place of the stream.
func (d *document) unfold() {
	var out []*object
	for _, o := range d.all {
		out = append(out, o)
		t := o.dict()
		if o.stream && t["Type"] == name("XRef") {
			d.trailer(t)
		}
		d.locked = d.locked || t["Filter"] == name("Standard") && t["O"] != nil && t["U"] != nil
		if !o.stream || t["Type"] != name("ObjStm") || d.over() {
			continue
		}
		n, _ := integer(t["N"])
		first, _ := integer(t["First"])
		data, _ := d.data(o)
		if n <= 0 || first <= 0 || first > len(data) {
			continue
		}
		head := d.parser(data[:first], 0)
		for range min(n, len(data)) {
			num, ok1 := head.digits()
			off, ok2 := head.digits()
			if !ok1 || !ok2 || len(out) >= d.work.limit.Parts {
				break
			}
			if off > len(data)-first {
				continue // behind the point where the stream breaks off
			}
			if v, ok := d.parser(data, first+off).operand(0); ok {
				out = append(out, &object{num: num, from: o.from, to: o.to, value: v, ended: true})
			}
		}
	}
	d.all = out
}

func (d *document) versions() {
	for _, o := range d.all {
		if last := d.now[o.num]; last != nil {
			last.old = true
			d.limit("some objects have earlier versions in the file. The last surviving one counts as current, although a later one may be lost")
		}
		d.now[o.num] = o
	}
	for _, o := range d.broken {
		if last := d.now[o.num]; last != nil && last.from < o.from {
			last.old = true
			delete(d.now, o.num)
			d.outdated = true
			d.limit("the last version of some objects is broken. Their earlier versions don't count as current")
		}
	}
	if d.info != nil {
		d.info = d.now[d.info.num]
	}
}

func (d *document) lost() (out []string) {
	if !bytes.Contains(d.b[:min(len(d.b), 1024)], []byte("%PDF-")) {
		out = append(out, "beginning")
	}
	if !bytes.Contains(d.b[max(0, len(d.b)-2048):], []byte("%%EOF")) {
		out = append(out, "end")
	}
	if !slices.ContainsFunc(d.all, func(o *object) bool { return o.dict()["Type"] == name("Catalog") }) {
		out = append(out, "document catalog")
	}
	return out
}

// get follows references to the current version of an object.
func (d *document) get(v any) any {
	for range 8 {
		r, ok := v.(ref)
		if !ok {
			return v
		}
		o := d.now[r.num]
		if o == nil {
			return nil
		}
		v = o.value
	}
	return nil
}

func (d *document) object(v any) *object {
	for range 8 {
		r, ok := v.(ref)
		if !ok {
			return nil
		}
		o := d.now[r.num]
		if o == nil {
			return nil
		}
		if _, more := o.value.(ref); !more {
			return o
		}
		v = o.value
	}
	return nil
}

func (d *document) dictOf(v any) dict { t, _ := d.get(v).(dict); return t }
func (d *document) listOf(v any) list { t, _ := d.get(v).(list); return t }

func (d *document) filters(t dict) (out []name) {
	switch f := d.get(t["Filter"]).(type) {
	case name:
		out = []name{f}
	case list:
		for _, x := range f[:min(len(f), 8)] {
			n, _ := d.get(x).(name)
			out = append(out, n)
		}
	}
	return out
}

var errMethod = errors.New("unsupported packing")

// data unpacks a stream. With an error it returns what came before the damage.
func (d *document) data(o *object) ([]byte, error) {
	return d.unfilter(o, d.filters(o.dict()))
}

func (d *document) unfilter(o *object, filters []name) ([]byte, error) {
	b := d.b[o.at:o.end]
	var bad error
	for i, f := range filters {
		var r io.Reader
		switch f {
		case "FlateDecode", "Fl":
			z, err := zlib.NewReader(bytes.NewReader(b))
			if err != nil {
				return nil, err
			}
			r = z
		case "LZWDecode", "LZW":
			r = lzw.NewReader(bytes.NewReader(b), lzw.MSB, 8)
		case "ASCII85Decode", "A85":
			if n := bytes.IndexByte(b, '~'); n >= 0 {
				b = b[:n]
			}
			r = ascii85.NewDecoder(bytes.NewReader(bytes.TrimPrefix(bytes.TrimSpace(b), []byte("<~"))))
		case "ASCIIHexDecode", "AHx":
			v, ok := d.parser(append([]byte("<"), b...), 0).hex()
			if t, _ := v.(text); ok {
				b = []byte(t)
				continue
			}
			return nil, errMethod
		default:
			return nil, errMethod
		}
		out, err := d.unpack(r, int64(len(b)))
		if b = out; err != nil {
			bad = err
		}
		if n, _ := integer(d.get(d.predictor(o.dict(), i)["Predictor"])); n > 1 {
			if b = d.unpredict(b, d.predictor(o.dict(), i)); b == nil {
				return nil, errMethod
			}
		}
	}
	return b, bad
}

func (d *document) predictor(t dict, i int) dict {
	switch p := d.get(t["DecodeParms"]).(type) {
	case dict:
		return p
	case list:
		if i < len(p) {
			return d.dictOf(p[i])
		}
	}
	return nil
}

// unpredict undoes the row filters of PNG, which some object streams use.
func (d *document) unpredict(b []byte, p dict) []byte {
	kind, _ := integer(d.get(p["Predictor"]))
	number := func(key name, usual int) int {
		if n, ok := integer(d.get(p[key])); ok {
			return n
		}
		return usual
	}
	columns, colors, bits := number("Columns", 1), number("Colors", 1), number("BitsPerComponent", 8)
	if kind < 10 || columns < 1 || columns > 1<<20 || colors < 1 || colors > 32 || bits < 1 || bits > 16 {
		return nil
	}
	row, step := (columns*colors*bits+7)/8, max(1, colors*bits/8)
	above, out := make([]byte, row), make([]byte, 0, len(b))
	for len(b) > 1 {
		how, line := b[0], bytes.Clone(b[1:min(len(b), row+1)])
		b = b[min(len(b), row+1):]
		for i := range line {
			var left, corner int
			if i >= step {
				left, corner = int(line[i-step]), int(above[i-step])
			}
			up := int(above[i])
			switch how {
			case 1:
				line[i] += byte(left)
			case 2:
				line[i] += byte(up)
			case 3:
				line[i] += byte((left + up) / 2)
			case 4:
				e := left + up - corner
				a, bb, c := distance(e, left), distance(e, up), distance(e, corner)
				switch {
				case a <= bb && a <= c:
					line[i] += byte(left)
				case bb <= c:
					line[i] += byte(up)
				default:
					line[i] += byte(corner)
				}
			}
		}
		copy(above, line)
		out = append(out, line...)
	}
	return out
}

func distance(a, b int) int { return max(a-b, b-a) }

// properties are the titles that the file states about itself.
func (d *document) properties() (out []evidence.RecoveredText) {
	add := func(o *object, s string) {
		if s = strings.Join(strings.Fields(s), " "); s != "" {
			out = append(out, evidence.RecoveredText{Text: evidence.Clip(s, 512), Part: o.id(), Role: evidence.RoleTitle, Letters: evidence.LettersStated, Old: o.old})
		}
	}
	var metadata []*object
	var catalog *object
	for _, o := range d.all {
		t := o.dict()
		switch {
		case t["Type"] == name("Metadata") && o.stream && !o.old:
			metadata = append(metadata, o)
		case t["Type"] == name("Catalog") && !o.old:
			catalog = o
		case o.stream || t["Type"] != nil || t["Title"] == nil || d.info != nil && d.info != o && !o.old:
		case t["Producer"] != nil || t["Creator"] != nil || t["CreationDate"] != nil || t["ModDate"] != nil || o == d.info:
			if s, ok := d.get(t["Title"]).(text); ok {
				add(o, stored(s))
			}
		}
	}
	// Pictures have such data too, so only that of the document counts.
	var mine *object
	if catalog != nil {
		mine = d.object(catalog.dict()["Metadata"])
	} else if len(metadata) == 1 {
		mine = metadata[0]
		for _, o := range d.all {
			if r, ok := o.dict()["Metadata"].(ref); ok && r.num == mine.num {
				mine = nil
				break
			}
		}
	}
	if mine != nil && mine.stream {
		if b, _ := d.data(mine); b != nil {
			if m := xmpTitle.FindSubmatch(b); m != nil {
				s := html.UnescapeString(strings.ToValidUTF8(string(m[1]), "\ufffd"))
				if !slices.ContainsFunc(out, func(x evidence.RecoveredText) bool { return x.Text == strings.Join(strings.Fields(s), " ") }) {
					add(mine, s)
				}
			}
		}
	}
	return out
}

var xmpTitle = regexp.MustCompile(`(?s)<dc:title>\s*<rdf:Alt>\s*<rdf:li[^>]*>([^<]{1,1000})</rdf:li>`)

// stored decodes a text string of the document itself.
func stored(s text) string {
	b := []byte(s)
	switch {
	case bytes.HasPrefix(b, []byte("\xfe\xff")):
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		}
		return string(utf16.Decode(u))
	case bytes.HasPrefix(b, []byte("\xef\xbb\xbf")):
		return strings.ToValidUTF8(string(b[3:]), "\ufffd")
	}
	out, _ := charmap.Windows1252.NewDecoder().Bytes(b)
	return string(out)
}

// parts lists pictures, attached files and the streams that text came from.
func (d *document) parts() (out []evidence.RecoveredPart) {
	from := map[*object]bool{}
	for _, t := range d.text {
		from[t.part] = true
	}
	for _, o := range d.all {
		if !o.stream {
			continue
		}
		t := o.dict()
		p := evidence.RecoveredPart{ID: o.id(), From: int64(o.at), To: int64(o.end), Check: evidence.CheckNone, Old: o.old}
		filters := d.filters(t)
		for i, f := range filters {
			if i > 0 {
				p.Method += "+"
			}
			p.Method += string(f)
		}
		switch {
		case t["Subtype"] == name("Image"):
			d.picture(o, &p, filters)
		case t["Type"] == name("EmbeddedFile"):
			p.Kind = "file"
			b, err := d.data(o)
			p.Bytes = int64(len(b))
			p.Whole = o.ended && err == nil
			if !p.Whole {
				p.Notes = append(p.Notes, broken(o, err))
			}
			if want, ok := d.get(d.dictOf(t["Params"])["CheckSum"]).(text); ok && len(want) == md5.Size && p.Whole {
				// The format prescribes MD5. It shows damage, not forgery.
				if p.Check = evidence.CheckFailed; md5.Sum(b) == [md5.Size]byte([]byte(want)) {
					p.Check, p.Sum = evidence.CheckSum, fmt.Sprintf("md5 %x", string(want))
				}
				p.Whole = p.Check == evidence.CheckSum
			} else if p.Whole && packedWithSum(filters) {
				p.Check, p.Sum = evidence.CheckSum, packedSum
			}
		case from[o]:
			p.Kind = "text"
			b, err := d.data(o)
			p.Bytes = int64(len(b))
			p.Whole = o.ended && err == nil
			switch {
			case !p.Whole:
				p.Notes = append(p.Notes, broken(o, err))
			case packedWithSum(filters):
				p.Check, p.Sum = evidence.CheckSum, packedSum
			default:
				p.Check = evidence.CheckStructure
			}
		default:
			continue
		}
		if p.Integrity == "" {
			p.Integrity = integrity(p)
		}
		out = append(out, p)
		d.open = append(d.open, func() ([]byte, error) {
			if p.Kind == "picture" && len(filters) > 0 {
				return d.unfilter(o, filters[:len(filters)-1]) // the last one is the picture's own packing
			}
			return d.data(o)
		})
	}
	return out
}

// gap is what lost sectors usually read as. An empty area of a picture can look
// the same, so it is no proof.
var gap = make([]byte, 256)

const packedSum = "adler32 at the end of the packed data"

// packedWithSum reports that unpacking compared a checksum: zlib data ends
// with an Adler-32 of its content.
func packedWithSum(filters []name) bool {
	return len(filters) > 0 && (filters[len(filters)-1] == "FlateDecode" || filters[len(filters)-1] == "Fl")
}

func broken(o *object, err error) string {
	switch {
	case !o.ended:
		return "it breaks off"
	case errors.Is(err, errMethod):
		return "its packing is not supported"
	case errors.Is(err, errLimit):
		return "it is larger than the limits allow"
	}
	return "its packed data is damaged"
}

func (d *document) picture(o *object, p *evidence.RecoveredPart, filters []name) {
	p.Kind = "picture"
	t := o.dict()
	if o.page > 0 {
		p.Notes = append(p.Notes, fmt.Sprintf("shown on page %d", o.page))
	}
	w, _ := integer(d.get(t["Width"]))
	h, _ := integer(d.get(t["Height"]))
	if w > 0 && h > 0 {
		p.Notes = append(p.Notes, fmt.Sprintf("%d x %d", w, h))
	}
	last := name("")
	if len(filters) > 0 {
		last = filters[len(filters)-1]
	}
	switch last {
	case "DCTDecode", "DCT":
		p.Format = "jpeg"
	case "JPXDecode":
		p.Format = "jp2"
	default:
		p.Whole, p.Bytes = o.ended, int64(o.end-o.at)
		p.Notes = append(p.Notes, "bare pixels, which are no picture file of their own")
		return
	}
	if t["SMask"] != nil || t["Mask"] != nil || t["Decode"] != nil {
		p.Notes = append(p.Notes, "the page changes its colours or cuts parts out")
	}
	b, err := d.unfilter(o, filters[:len(filters)-1])
	p.Bytes = int64(len(b))
	switch {
	case !o.ended || err != nil:
		p.Notes = append(p.Notes, broken(o, err))
	case p.Format == "jpeg":
		start, whole := parts.Picture(b)
		switch p.Whole = whole; {
		case whole && bytes.Contains(b[start:], gap):
			p.Notes = append(p.Notes, "its data holds a long run of zeros, which can be a gap")
		case whole:
			p.Check = evidence.CheckStructure
		default:
			p.Notes = append(p.Notes, "it has no end-of-image mark")
		}
		if good, tried := d.work.decodable(b); whole && tried {
			if p.Integrity = evidence.IntegrityDecoded; !good {
				p.Integrity = evidence.IntegrityPartly
				p.Notes = append(p.Notes, "its data can't be decoded to the end")
			}
		}
	default:
		p.Whole = true
		p.Notes = append(p.Notes, "its structure can't be checked here")
	}
}

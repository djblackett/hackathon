// Package parts looks inside files for what package relate compares: the
// checksums of embedded components, ids that a file states about itself, and
// statements about other files.
//
// Everything is read as a stream or into bounded memory. Nothing is written,
// extracted or executed, and stored names are only ever shown as text. Files
// are untrusted, so programs should use a Reader, which works in a process of
// its own.
package parts

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/filetype"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Version changes whenever the same file would give another signature.
const Version = "parts-1"

// Limits bound the work for one file, nested containers included.
type Limits struct {
	Entries int           // components
	Total   int64         // bytes after decompression
	Entry   int64         // bytes of one component
	Nested  int64         // bytes of a container inside a container, which has to fit into memory
	Read    int64         // bytes of a PDF or picture, which has to fit as well
	Ratio   int64         // expansion of one compressed stream, checked after ratioFrom bytes
	Time    time.Duration // the Reader kills the parser a little later
}

var Defaults = Limits{Entries: 4096, Total: 512 << 20, Entry: 256 << 20, Nested: 32 << 20, Read: 64 << 20, Ratio: 200, Time: 30 * time.Second}

const ratioFrom = 8 << 20

// Identity names the settings, so that signatures made under others are never
// reused.
func (l Limits) Identity() string {
	return fmt.Sprintf("%s|%d|%d|%d|%d|%d|%d", Version, l.Entries, l.Total, l.Entry, l.Nested, l.Read, l.Ratio)
}

// Why a component has no checksum.
const (
	skipLocked   = "encrypted"
	skipMethod   = "unsupported compression"
	skipDamaged  = "damaged"
	skipLarge    = "too large"
	skipRatio    = "expands too far for its size"
	skipDeep     = "a container two levels down was not opened"
	skipBigInner = "a nested container was too large to open"
	skipInner    = "a nested container could not be read"
)

// errStop ends the whole look.
type errStop struct{ why string }

func (e errStop) Error() string { return e.why }

// errSkip ends one component.
type errSkip struct{ why string }

func (e errSkip) Error() string { return e.why }

// Inspect looks inside a file. It always returns an outcome.
func Inspect(ctx context.Context, name string, l Limits) relate.Inside {
	f, err := os.Open(name)
	if err != nil {
		return failed("the file could not be opened")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return failed("not a regular file")
	}
	in := inspect(ctx, f, st.Size(), l)
	if in.Usual == "" && ctx.Err() == nil {
		in.Usual = filetype.DetectRecovered(name).CanonicalExtension
	}
	return in
}

func failed(why string) relate.Inside {
	return relate.Inside{Version: Version, Outcome: relate.Failed, Why: why}
}

type looker struct {
	ctx   context.Context
	limit Limits
	out   relate.Inside
	total int64
	bad   string // the first damage
	stop  string // the limit that ended everything
}

func inspect(ctx context.Context, r io.ReaderAt, size int64, l Limits) relate.Inside {
	ctx, cancel := context.WithTimeout(ctx, l.Time)
	defer cancel()
	x := &looker{ctx: ctx, limit: l, out: relate.Inside{Version: Version, Skipped: map[string]int{}}}
	head := make([]byte, 1024)
	n, _ := r.ReadAt(head, 0)
	head = head[:n]
	kind := container(head)
	switch {
	case kind != "":
		x.out.Kind = kind
		x.check(x.open(kind, r, size, 0, ""))
	case bytes.HasPrefix(head, []byte("%PDF-")):
		x.out.Kind, x.out.Usual = "pdf", "pdf"
		x.check(x.pdf(r, size, 0, ""))
	case imaging.Sniff(head) != "":
		x.out.Kind = imaging.Sniff(head)
		x.out.Usual = imaging.Extension(x.out.Kind)
		x.picture(r, size)
	default:
		if other := foreign(head); other != "" {
			x.out.Kind, x.out.Outcome, x.out.Why = other, relate.Unsupported, "containers of the kind "+other+" cannot be opened"
			x.out.Skipped = nil
			return x.out
		}
		x.text(r, size)
	}
	if ctx.Err() != nil && x.stop == "" {
		x.stop = "the time for one file was used up"
	}
	x.finish()
	return x.out
}

func (x *looker) finish() {
	in := &x.out
	some := len(in.Parts)+len(in.Claims) > 0 || in.Document+in.Instance != ""
	switch {
	case x.stop != "":
		in.Outcome, in.Why = relate.Limited, x.stop
	case in.Outcome != "":
	case x.bad != "":
		in.Outcome, in.Why = relate.Damaged, x.bad
	case len(in.Skipped) > 0 && in.Skipped[skipLocked] > 0 && len(in.Parts) == 0:
		in.Outcome, in.Why = relate.Encrypted, "its components need a password"
	case len(in.Skipped) > 0:
		in.Outcome, in.Why = relate.Partly, "some components could not be compared"
	case some:
		in.Outcome = relate.Whole
	default:
		in.Outcome = relate.Plain
	}
	if len(in.Skipped) == 0 {
		in.Skipped = nil
	}
}

// check sorts an error into a limit or a damage. Neither loses what was found.
func (x *looker) check(err error) {
	var stop errStop
	switch {
	case err == nil:
	case errors.As(err, &stop):
		x.stop = stop.why
	case x.ctx.Err() != nil:
	case x.bad == "":
		x.bad = "it cannot be read completely"
	}
}

func container(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")), bytes.HasPrefix(head, []byte("PK\x05\x06")):
		return "zip"
	case bytes.HasPrefix(head, []byte("\x1f\x8b\x08")):
		return "gz"
	case len(head) >= 262 && string(head[257:262]) == "ustar":
		return "tar"
	}
	return ""
}

// foreign recognises containers that nothing here can open.
func foreign(head []byte) string {
	for magic, kind := range map[string]string{"7z\xbc\xaf\x27\x1c": "7z", "Rar!\x1a\x07": "rar", "\xfd7zXZ\x00": "xz", "\x28\xb5\x2f\xfd": "zstd", "BZh": "bzip2", "MSCF\x00\x00\x00\x00": "cab", "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1": "ole"} {
		if bytes.HasPrefix(head, []byte(magic)) && (kind != "bzip2" || len(head) > 10 && string(head[4:10]) == "1AY&SY") {
			return kind
		}
	}
	return ""
}

// open walks a container. inside is the position of its own component, or 0.
func (x *looker) open(kind string, r io.ReaderAt, size int64, inside int, at string) error {
	switch kind {
	case "zip":
		return x.zip(r, size, inside, at)
	case "tar":
		return x.tar(io.NewSectionReader(r, 0, size), inside, at)
	case "gz":
		return x.gzip(r, size, inside, at)
	}
	return x.pdf(r, size, inside, at)
}

func (x *looker) skip(why string) { x.out.Skipped[why]++ }

func (x *looker) full() error {
	if len(x.out.Parts) >= x.limit.Entries {
		return errStop{fmt.Sprintf("only the first %d components were compared", x.limit.Entries)}
	}
	if x.ctx.Err() != nil {
		return errStop{"the time for one file was used up"}
	}
	return nil
}

func megabytes(n int64) string { return strconv.FormatInt(max(1, n>>20), 10) + " MB" }

// bounded reads one stream within all limits. Declared sizes are not trusted.
type bounded struct {
	x       *looker
	r       io.Reader
	n, most int64 // read, and allowed at most
	packed  func() int64
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.x.ctx.Err() != nil {
		return 0, errStop{"the time for one file was used up"}
	}
	n, err := b.r.Read(p)
	b.n += int64(n)
	b.x.total += int64(n)
	switch {
	case b.x.total > b.x.limit.Total:
		return n, errStop{"it expands to more than " + megabytes(b.x.limit.Total)}
	case b.n > b.most:
		return n, errSkip{skipLarge}
	case b.packed != nil && b.n > ratioFrom && b.n > b.x.limit.Ratio*max(1, b.packed()):
		return n, errSkip{skipRatio}
	}
	return n, err
}

// add takes the checksum of a component, and looks inside when it is a
// container itself and only one level down.
func (x *looker) add(r io.Reader, packed func() int64, inside int, at, name string) error {
	if err := x.full(); err != nil {
		return err
	}
	b := &bounded{x: x, r: r, most: x.limit.Entry, packed: packed}
	h := sha256.New()
	head := make([]byte, 512)
	n, err := io.ReadFull(b, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return x.lost(err)
	}
	head = head[:n]
	h.Write(head)
	kind := container(head)
	if kind == "" && bytes.HasPrefix(head, []byte("%PDF-")) {
		kind = "pdf"
	}
	keep := &capped{most: x.limit.Nested}
	var to io.Writer = h
	switch {
	case kind == "":
	case inside > 0:
		x.skip(skipDeep)
		kind = ""
	default:
		keep.Write(head)
		to = io.MultiWriter(h, keep)
	}
	if _, err := io.Copy(to, b); err != nil {
		return x.lost(err)
	}
	where := label(name)
	if at != "" {
		where = at + " › " + where
	}
	x.out.Parts = append(x.out.Parts, relate.Part{Content: sum(h), Bytes: b.n, At: where, Within: inside})
	switch {
	case kind == "":
	case keep.over:
		x.skip(skipBigInner)
	default:
		data := keep.b.Bytes()
		err := x.open(kind, bytes.NewReader(data), int64(len(data)), len(x.out.Parts), where)
		if errors.As(err, new(errStop)) {
			return err
		}
		if err != nil {
			x.skip(skipInner)
		}
	}
	return nil
}

func sum(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)) }

// lost records why a component has no checksum, and passes limits on.
func (x *looker) lost(err error) error {
	var skip errSkip
	switch {
	case errors.As(err, new(errStop)):
		return err
	case x.ctx.Err() != nil:
		return errStop{"the time for one file was used up"}
	case errors.As(err, &skip):
		x.skip(skip.why)
	default:
		x.skip(skipDamaged)
	}
	return nil
}

type capped struct {
	b    bytes.Buffer
	most int64
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if c.over = c.over || int64(c.b.Len()+len(p)) > c.most; c.over {
		c.b = bytes.Buffer{}
	} else {
		c.b.Write(p)
	}
	return len(p), nil
}

// label makes a stored name safe to show. It is never used as a path.
func label(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	if name = evidence.Clip(name, 100); strings.TrimSpace(name) == "" {
		return "a component without a name"
	}
	return name
}

func (x *looker) zip(r io.ReaderAt, size int64, inside int, at string) error {
	z, err := zip.NewReader(r, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return err
	}
	kind := zipKind(z.File)
	if inside == 0 {
		x.out.Kind = kind
		x.out.Usual = kind
	}
	for _, f := range z.File {
		if !f.Mode().IsRegular() || !wanted(kind, f.Name) {
			continue
		}
		if err := x.full(); err != nil {
			return err
		}
		if f.Flags&1 != 0 {
			x.skip(skipLocked)
			continue
		}
		rc, err := f.Open()
		if err != nil {
			if errors.Is(err, zip.ErrAlgorithm) {
				x.skip(skipMethod)
			} else {
				x.skip(skipDamaged)
			}
			continue
		}
		err = x.add(rc, func() int64 { return int64(f.CompressedSize64) }, inside, at, f.Name)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// zipKind tells documents from ordinary archives by the names they must have.
func zipKind(files []*zip.File) string {
	for _, f := range files[:min(len(files), 4096)] {
		switch strings.ToLower(f.Name) {
		case "word/document.xml":
			return "docx"
		case "xl/workbook.xml":
			return "xlsx"
		case "ppt/presentation.xml":
			return "pptx"
		case "mimetype":
			rc, err := f.Open()
			if err != nil {
				continue
			}
			b, _ := io.ReadAll(io.LimitReader(rc, 128))
			rc.Close()
			switch mime := strings.TrimSpace(string(b)); {
			case mime == "application/epub+zip":
				return "epub"
			case strings.HasPrefix(mime, "application/vnd.oasis.opendocument."):
				if k := map[string]string{"text": "odt", "spreadsheet": "ods", "presentation": "odp", "graphics": "odg"}[strings.TrimPrefix(mime, "application/vnd.oasis.opendocument.")]; k != "" {
					return k
				}
			}
		}
	}
	return "zip"
}

// wanted leaves out what the program that wrote a document put there itself.
// Styles and themes are the same in thousands of unrelated documents.
func wanted(kind, name string) bool {
	name = strings.ToLower(name)
	switch kind {
	case "docx", "xlsx", "pptx":
		return strings.Contains(name, "/media/") || strings.Contains(name, "/embeddings/") || strings.HasPrefix(name, "docprops/thumbnail.")
	case "odt", "ods", "odp", "odg":
		return strings.HasPrefix(name, "pictures/") || strings.HasPrefix(name, "media/") || strings.HasPrefix(name, "thumbnails/")
	case "epub":
		return name != "mimetype" && !strings.HasPrefix(name, "meta-inf/")
	}
	return true
}

func (x *looker) tar(r io.Reader, inside int, at string) error {
	t := tar.NewReader(r)
	for seen := 0; ; seen++ {
		if err := x.full(); err != nil {
			return err
		}
		h, err := t.Next()
		switch {
		case err == io.EOF:
			return nil
		case err != nil && !errors.Is(err, tar.ErrInsecurePath):
			return err
		case seen > 4*x.limit.Entries:
			return errStop{"it has too many entries"}
		case h.Typeflag != tar.TypeReg:
			continue // links, devices and folders have no content of their own
		case h.Size > x.limit.Entry:
			x.skip(skipLarge)
			continue
		}
		before := x.out.Skipped[skipDamaged]
		if err := x.add(t, nil, inside, at, h.Name); err != nil {
			return err
		}
		if x.out.Skipped[skipDamaged] > before { // nothing readable follows
			delete(x.out.Skipped, skipDamaged)
			return io.ErrUnexpectedEOF
		}
	}
}

type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) { n, err := c.r.Read(p); c.n += int64(n); return n, err }

func (x *looker) gzip(r io.ReaderAt, size int64, inside int, at string) error {
	packed := &counter{r: io.NewSectionReader(r, 0, size)}
	z, err := gzip.NewReader(packed)
	if err != nil {
		return err
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(z, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return err
	}
	whole := io.MultiReader(bytes.NewReader(head[:n]), z)
	if container(head[:n]) == "tar" {
		if inside == 0 {
			x.out.Kind, x.out.Usual = "tar.gz", "tar.gz"
		}
		// The archive is read past entries that are skipped, so the stream as a
		// whole needs limits as well.
		err := x.tar(&bounded{x: &looker{ctx: x.ctx, limit: x.limit}, r: whole, most: x.limit.Total, packed: func() int64 { return packed.n }}, inside, at)
		if errors.As(err, new(errSkip)) {
			return errStop{"it expands too far"}
		}
		return err
	}
	if inside == 0 {
		x.out.Usual = "gz"
	}
	before := x.out.Skipped[skipDamaged]
	if err := x.add(whole, func() int64 { return packed.n }, inside, at, "the compressed content"); err != nil {
		return err
	}
	if x.out.Skipped[skipDamaged] > before {
		delete(x.out.Skipped, skipDamaged)
		return io.ErrUnexpectedEOF
	}
	return nil
}

var (
	streamMark = []byte("stream")
	objectMark = regexp.MustCompile(`(\d{1,10})\s+\d{1,5}\s+obj\b`)
	filterMark = regexp.MustCompile(`/Filter\s*(\[[^\]]{0,200}\]|/\w+)`)
	lengthMark = regexp.MustCompile(`/Length\s+(\d{1,10})(\s+\d{1,5}\s+R)?`)
	imageMark  = regexp.MustCompile(`/Subtype\s*/Image\b`)
	filesMark  = regexp.MustCompile(`/Type\s*/EmbeddedFile\b`)
	lockMark   = regexp.MustCompile(`/Encrypt\s*(?:\d+\s+\d+\s+R|<<)`)
)

// pdf scans for streams instead of following the cross-reference table, so
// damaged documents work as well. JPEG and JPEG 2000 pictures are stored as
// complete files. Other pictures are bare pixels, which no separate file would
// equal, so they are left out.
func (x *looker) pdf(r io.ReaderAt, size int64, inside int, at string) error {
	if size > x.limit.Read {
		return errStop{"it is larger than " + megabytes(x.limit.Read)}
	}
	b := make([]byte, size)
	if n, err := r.ReadAt(b, 0); err != nil && err != io.EOF {
		b = b[:n]
	}
	tail := bytes.LastIndex(b, []byte("trailer"))
	if tail >= 0 && lockMark.Match(b[tail:]) || tail < 0 && lockMark.Match(b) {
		if inside > 0 {
			x.skip(skipLocked)
			return nil
		}
		x.out.Outcome, x.out.Why = relate.Encrypted, "its contents are encrypted"
		return nil
	}
	for i := 0; ; {
		if err := x.full(); err != nil {
			return err
		}
		n := bytes.Index(b[i:], streamMark)
		if n < 0 {
			return nil
		}
		mark := i + n
		i = mark + len(streamMark)
		if mark >= 3 && string(b[mark-3:mark]) == "end" {
			continue
		}
		start := i
		switch {
		case bytes.HasPrefix(b[start:], []byte("\r\n")):
			start += 2
		case bytes.HasPrefix(b[start:], []byte("\n")):
			start++
		default:
			continue
		}
		dict := b[max(0, mark-4096):mark]
		all := objectMark.FindAllSubmatchIndex(dict, -1)
		if len(all) == 0 {
			continue
		}
		last := all[len(all)-1]
		number, dict := string(dict[last[2]:last[3]]), dict[last[1]:]
		picture, file := imageMark.Match(dict), filesMark.Match(dict)
		end := streamEnd(b, start, dict)
		if end < 0 {
			if picture || file {
				x.skip(skipDamaged)
			}
			continue
		}
		i = end
		if !picture && !file {
			continue
		}
		filters := ""
		if m := filterMark.FindSubmatch(dict); m != nil {
			filters = strings.Join(strings.Fields(strings.Trim(string(m[1]), "[]")), "")
		}
		data := b[start:end]
		var from io.Reader = bytes.NewReader(data)
		var packed func() int64
		switch {
		case picture && (filters == "/DCTDecode" || filters == "/JPXDecode"), file && filters == "":
		case picture && filters == "/FlateDecode/DCTDecode", file && filters == "/FlateDecode":
			z, err := zlib.NewReader(from)
			if err != nil {
				x.skip(skipDamaged)
				continue
			}
			from, packed = z, func() int64 { return int64(len(data)) }
		case file:
			x.skip(skipMethod)
			continue
		default:
			continue
		}
		if err := x.add(from, packed, inside, at, "object "+number); err != nil {
			return err
		}
	}
}

// streamEnd uses the stated length if the end mark follows there, and else
// looks for that mark.
func streamEnd(b []byte, start int, dict []byte) int {
	mark := []byte("endstream")
	if m := lengthMark.FindSubmatch(dict); m != nil && len(m[2]) == 0 {
		if n, err := strconv.Atoi(string(m[1])); err == nil && n <= len(b)-start {
			if rest := b[start+n:]; bytes.HasPrefix(bytes.TrimLeft(rest[:min(len(rest), 16)], "\r\n "), mark) {
				return start + n
			}
		}
	}
	n := bytes.Index(b[start:], mark)
	if n < 0 {
		return -1
	}
	end := start + n
	if end > start && b[end-1] == '\n' {
		end--
	}
	if end > start && b[end-1] == '\r' {
		end--
	}
	return end
}

// picture reads stored ids, the EXIF thumbnail and the source that a cached
// thumbnail names.
func (x *looker) picture(r io.ReaderAt, size int64) {
	b := make([]byte, min(size, x.limit.Read))
	n, _ := r.ReadAt(b, 0)
	b = b[:n]
	xmp, thumbnail := imaging.Embedded(x.out.Kind, b)
	if thumbnail != nil {
		_ = x.add(bytes.NewReader(thumbnail), nil, 0, "", "EXIF thumbnail")
	}
	if xmp != nil {
		p := readXMP(xmp)
		x.out.Document, x.out.Instance = p.document, p.instance
		if p.fromDocument+p.fromInstance != "" {
			x.out.Claims = append(x.out.Claims, relate.Claim{Type: relate.DerivedFrom, At: "XMP", Document: p.fromDocument, Instance: p.fromInstance})
		}
	}
	if x.out.Kind == "png" {
		t := imaging.PNGText(b, "Thumb::URI", "Thumb::Size")
		if name := uriName(t["Thumb::URI"]); name != "" {
			bytes, _ := strconv.ParseInt(t["Thumb::Size"], 10, 64)
			x.out.Claims = append(x.out.Claims, relate.Claim{Type: relate.PreviewOf, At: "PNG text", Name: name, Bytes: max(0, bytes)})
		}
	}
}

// Seal replaces ids by keyed hashes. Ids can tie files to a person or a
// device, and unkeyed hashes of guessable values can be guessed. The key has
// to stay out of reports; without it the hashes compare with nothing.
func Seal(in *relate.Inside, key []byte) {
	seal := func(kind string, id *string) {
		if *id == "" {
			return
		}
		h := hmac.New(sha256.New, key)
		h.Write([]byte(kind + "\x00" + *id))
		*id = hex.EncodeToString(h.Sum(nil)[:16])
	}
	seal("document", &in.Document)
	seal("instance", &in.Instance)
	for i := range in.Claims {
		seal("document", &in.Claims[i].Document)
		seal("instance", &in.Claims[i].Instance)
	}
}

func baseName(s string) string {
	s = path.Base(filepath.ToSlash(strings.ReplaceAll(strings.TrimSpace(s), `\`, "/")))
	if s == "." || s == "/" || s == ".." {
		return ""
	}
	if s = label(s); s == label("") {
		return ""
	}
	return s
}

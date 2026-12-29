// Package doctext reads the whole text of a document, in the order in which it
// is stored, for comparing documents with each other. The readers in package
// extractors only look at the first part of a file, which is enough for a name.
//
// It reads and never writes. Files are hostile until shown otherwise, so callers
// use Reader, which works in a process of its own and hands back a signature
// and no text.
package doctext

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/filetype"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

// Version changes when a reader would give other text for the same file.
const Version = "read-1"

// Limits bound the work on one file.
type Limits struct {
	Text int64 // bytes of text, and of a file that is text
	Time time.Duration
	// Stored also keeps whole pages and what a file stores about its history.
	// The text is the same with and without it.
	Stored bool
}

var Defaults = Limits{Text: 8 << 20, Time: 30 * time.Second}

// Identity names what decides a result. The time does not: a result that ran
// out of time is not kept.
func (l Limits) Identity() string { return fmt.Sprintf("%s/%d", Version, l.Text) }

const (
	mostFile    = 128 << 20
	mostEntries = 4096
	mostXML     = 64 << 20 // expanded, for one document
	mostPages   = 5000
)

var (
	errFull = errors.New("the limit of text for one file was reached")
	errTime = errors.New("the time limit for one file was reached")
)

// page is a run of lines or paragraphs. Only formats with pages have several.
type sink struct {
	ctx  context.Context
	left int64
	doc  *textprint.Document
	n    int
	more bool // see Limits.Stored
}

func (s *sink) add(text string, heading bool) error {
	if s.n++; s.n%256 == 0 && s.ctx.Err() != nil {
		return errTime
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if s.left -= int64(len(text)); s.left < 0 {
		return errFull
	}
	s.doc.Blocks = append(s.doc.Blocks, textprint.Block{Text: text, Heading: heading, Page: s.doc.Pages})
	return nil
}

// running keeps a line that stands on every page, unless it only counts pages.
func (s *sink) running(text string) {
	letters := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || r == ' ' {
			return unicode.ToLower(r)
		}
		return ' '
	}, text)
	only := func(w string) bool { return w != "page" && w != "of" }
	if slices.ContainsFunc(strings.Fields(letters), only) && len(s.doc.Running) < 64 {
		s.doc.Running = append(s.doc.Running, strings.Join(strings.Fields(text), " "))
	}
}

// partial marks a document of which something is missing for another reason
// than damage.
func (s *sink) partial(why string) {
	if s.doc.Outcome == relate.Whole {
		s.doc.Outcome, s.doc.Why = relate.Partly, why
	}
}

func unsupported(format, why string) textprint.Document {
	return textprint.Document{Format: format, Outcome: relate.Unsupported, Why: why}
}

// Read returns the text of a file. Whatever goes wrong is in the outcome.
func Read(ctx context.Context, path string, l Limits) (d textprint.Document) {
	ctx, cancel := context.WithTimeout(ctx, l.Time)
	defer cancel()
	defer func() {
		if recover() != nil {
			d.Outcome, d.Why = relate.Damaged, "the document could not be parsed"
		}
	}()
	st, err := os.Stat(path)
	if err != nil {
		return textprint.Document{Outcome: relate.Failed, Why: "the file could not be read"}
	}
	kind := filetype.DetectRecovered(path)
	format := kind.Subtype
	if format == "" {
		format = kind.Type
	}
	if st.Size() > mostFile {
		return textprint.Document{Format: format, Outcome: relate.Limited, Why: "the file is too large"}
	}
	d = textprint.Document{Format: format, Class: textprint.Prose, Outcome: relate.Whole}
	s := &sink{ctx: ctx, left: l.Text, doc: &d, more: l.Stored}
	switch {
	case kind.Type == "pdf":
		err = s.pdf(path)
	case kind.Type == "office" && (format == "docx" || format == "xlsx" || format == "pptx"), kind.Type == "opendocument", kind.Type == "epub":
		err = s.container(path, format)
	case kind.Type == "rtf":
		err = s.file(path, l, s.rtf)
	case kind.Type == "html":
		err = s.file(path, l, s.html)
	case kind.Type == "markdown":
		d.Format = "md"
		err = s.file(path, l, s.markdown)
	case kind.Type == "csv":
		d.Class = textprint.Table
		err = s.file(path, l, s.csv)
	case kind.Type == "text", kind.Type == "yaml", kind.Type == "email":
		// Forms and short letters look like YAML or e-mail to the detection.
		d.Format = "txt"
		err = s.file(path, l, s.plain)
	case kind.Type == "office" || kind.Type == "ole":
		return unsupported(format, "older Office files are not read")
	case kind.Type == "json" || kind.Type == "xml" || kind.Type == "notebook":
		return unsupported(format, "stored data, not a text")
	default:
		return unsupported(format, "")
	}
	switch {
	case err == nil:
	case errors.Is(err, errFull), errors.Is(err, errTime):
		d.Outcome, d.Why = relate.Limited, err.Error()
	case errors.Is(err, errLocked):
		d.Outcome, d.Why = relate.Encrypted, "it needs a password"
	case errors.Is(err, errMIME):
		return unsupported("eml", "encoded e-mail is not read")
	default:
		d.Outcome, d.Why = relate.Damaged, "the document could not be read to its end"
	}
	return d
}

var errMIME = errors.New("encoded e-mail")

// file reads a text file of any supported encoding.
func (s *sink) file(path string, l Limits, parse func(string) error) error {
	limit := l.Text
	if s.doc.Format == "rtf" {
		limit = mostXML // pictures are stored as text and are not counted
	}
	text, _, cut, err := filetype.ReadText(path, int(limit))
	if err != nil {
		return err
	}
	if err := parse(text); err != nil {
		return err
	}
	if cut {
		return errFull
	}
	return nil
}

func (s *sink) plain(text string) error {
	if strings.Contains(text, "\nContent-Transfer-Encoding:") || strings.Contains(text, "\nMIME-Version:") {
		return errMIME
	}
	if c := separator(text); c != 0 {
		s.doc.Class, s.doc.Format = textprint.Table, "csv"
		return s.csv(text)
	}
	var pages [][]line
	for _, page := range strings.Split(text, "\f") {
		var lines []line
		for l := range strings.Lines(page) {
			lines = append(lines, line{text: strings.TrimRight(l, "\n")})
		}
		pages = append(pages, lines)
	}
	if len(pages) > 1 && len(pages[len(pages)-1]) == 0 {
		pages = pages[:len(pages)-1]
	}
	if len(pages) == 1 {
		for _, l := range pages[0] {
			if err := s.add(l.text, false); err != nil {
				return err
			}
		}
		return nil
	}
	return s.pages(pages)
}

// separator recognises tables whose cells are not separated by commas.
func separator(text string) rune {
	var counts []map[rune]int
	for l := range strings.Lines(text) {
		counts = append(counts, map[rune]int{';': strings.Count(l, ";"), '\t': strings.Count(l, "\t")})
		if len(counts) == 3 {
			break
		}
	}
	for _, c := range []rune{'\t', ';'} {
		if len(counts) == 3 && counts[0][c] > 0 && counts[0][c] == counts[1][c] && counts[0][c] == counts[2][c] {
			return c
		}
	}
	return 0
}

func (s *sink) csv(text string) error {
	first, _, _ := strings.Cut(text, "\n")
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord, r.LazyQuotes, r.ReuseRecord = -1, true, true
	for _, c := range []rune{'\t', ';'} {
		if strings.Count(first, string(c)) > strings.Count(first, string(r.Comma)) {
			r.Comma = c
		}
	}
	for {
		row, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.add(strings.Join(row, " "), false); err != nil {
			return err
		}
	}
}

// entries is a ZIP container with a limit on what may be expanded.
type entries struct {
	files map[string]*zip.File
	left  int64
}

func (s *sink) container(path, format string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) > mostEntries {
		return errFull
	}
	e := &entries{files: map[string]*zip.File{}, left: mostXML}
	for _, f := range z.File {
		if _, twice := e.files[f.Name]; !twice {
			e.files[f.Name] = f
		}
	}
	if s.more {
		// It has a limit of its own, so that the text is the same without it.
		s.stored(&entries{files: e.files, left: mostXML / 4})
	}
	switch format {
	case "docx":
		return s.docx(e)
	case "xlsx":
		s.doc.Class = textprint.Table
		return s.xlsx(e)
	case "pptx":
		s.doc.Class = textprint.Slides
		return s.pptx(e)
	case "ods":
		s.doc.Class = textprint.Table
	case "odp":
		s.doc.Class = textprint.Slides
	case "epub":
		return s.epub(e)
	}
	return s.opendocument(e)
}

var errAbsent = errors.New("a part of the document is missing")

// open returns an entry as a stream that fails past the limit.
func (e *entries) open(name string) (io.ReadCloser, error) {
	f := e.files[name]
	if f == nil {
		return nil, errAbsent
	}
	if f.Flags&1 != 0 {
		return nil, errLocked
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{&bounded{r, &e.left}, r}, nil
}

func (e *entries) read(name string) ([]byte, error) {
	r, err := e.open(name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var b bytes.Buffer
	_, err = io.Copy(&b, r)
	return b.Bytes(), err
}

type bounded struct {
	r    io.Reader
	left *int64
}

func (b *bounded) Read(p []byte) (int, error) {
	if *b.left <= 0 {
		return 0, errFull
	}
	n, err := b.r.Read(p[:min(int64(len(p)), *b.left)])
	*b.left -= int64(n)
	return n, err
}

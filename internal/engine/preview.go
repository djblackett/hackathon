package engine

import (
	"cmp"
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/contain"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/preview"
	"github.com/djblackett/bootdev-hackathon/internal/salvage"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Kinds of previews. All are made in a separate process from files that the
// catalog knows, and none holds anything that a browser could run: pictures are
// encoded anew, and text is only text.
const (
	ShowPicture = "picture"
	ShowText    = "text"
	ShowPage    = "page" // of a PDF, if a renderer is installed
)

const (
	pdfType = "application/pdf"

	mostExcerpt = 64 << 10
	// digestUpTo is how large a file may be to be compared by content before a
	// preview. Larger ones are compared by size.
	digestUpTo = 256 << 20
)

// Refusal is why there is no preview, in words for a person. It names no path.
type Refusal struct{ Why string }

func (r Refusal) Error() string { return r.Why }

// Compared says how a preview made sure that it shows the analysed file.
type Compared string

const (
	WholeFile Compared = "content" // every byte is as it was
	SizeOnly  Compared = "size"    // only the size, as the file is large
)

// Image is a picture of a file or of one of its pages.
type Image struct {
	preview.Picture
	Compared Compared `json:"compared"`
	// Contained means that the system kept the reader from everything else.
	Contained bool `json:"contained"`
}

// Restrictions is what the system keeps readers of previews from.
type Restrictions = contain.Status

// Containment says whether previews are made by restricted processes here, and
// which kinds can't be. It reads no file.
func Containment(ctx context.Context) Restrictions { return contain.Check(ctx) }

// Origin says where text comes from.
type Origin string

const (
	Stored    Origin = "stored"    // the file is text, or code such as HTML, and this is it
	Extracted Origin = "extracted" // stored in a document, without its appearance
	// TextLayer is the text in a PDF. An earlier recognition can have put it
	// there, and then it may differ from what the pages show.
	TextLayer Origin = "text-layer"
	// Fragments were found in a file that could not be read as a whole.
	Fragments Origin = "fragments"
)

// Text is the beginning of what can be read in a file. It is untrusted text and
// has to be shown as such, never as HTML.
type Text struct {
	Status   string   `json:"status"` // text or none
	Why      string   `json:"why,omitempty"`
	Format   string   `json:"format,omitempty"`
	Origin   Origin   `json:"origin,omitempty"`
	Compared Compared `json:"compared"`
	// Contained means that the system kept the reader from everything else.
	Contained bool   `json:"contained"`
	Text      string `json:"text,omitempty"`
	// Partial means that there is or may be more, and Limits say why.
	Partial bool     `json:"partial"`
	Limits  []string `json:"limits,omitempty"`
	// LeftOut counts characters that show nothing or change the direction of
	// others.
	LeftOut int `json:"leftOut,omitempty"`
	// Pieces are set for Fragments, instead of Text.
	Pieces []Piece `json:"pieces,omitempty"`
	// Recognised is what the scan recognised in pictures of text. It is only
	// there if the scan kept its evidence, and comes from the report.
	Recognised []Recognised `json:"recognised,omitempty"`
}

// Piece is text from one surviving part of a damaged file.
type Piece struct {
	Text    string `json:"text"`
	Page    int    `json:"page,omitempty"`    // if a surviving page shows it
	Cut     bool   `json:"cut,omitempty"`     // its part breaks off
	Old     bool   `json:"old,omitempty"`     // replaced later in the file
	Assumed bool   `json:"assumed,omitempty"` // the letters are a guess, as their table is lost
}

// Recognised is text that OCR read on one page or picture. Any of it can be wrong.
type Recognised struct {
	Page int    `json:"page,omitempty"`
	Text string `json:"text"`
}

// Previews lists the kinds that are worth asking for, the best one first. That
// one does not fail is no promise.
func (c *Catalog) Previews(id string) ([]string, error) {
	i, ok := c.at[id]
	if !ok {
		return nil, ErrNotFound
	}
	switch f := c.rows[i]; {
	case f.content == "":
		return nil, nil
	case f.Type == "images":
		return []string{ShowPicture, ShowText}, nil
	case f.Format == pdfType:
		return []string{ShowText, ShowPage}, nil
	case f.Type == "audio" || f.Type == "video" || f.Type == "archives":
		return nil, nil
	}
	return []string{ShowText}, nil
}

// source is a file that is being shown.
type source struct {
	*FileRow
	st       os.FileInfo
	compared Compared
}

// source makes sure that a preview shows the file that was analysed.
func (c *Catalog) source(ctx context.Context, id string) (source, error) {
	f, err := c.path(id)
	if err != nil {
		return source{}, err
	}
	s := source{FileRow: f, compared: WholeFile}
	if f.content == "" {
		return s, Refusal{"The file could not be read when it was analysed."}
	}
	if !onThisComputer(f.Path, runtime.GOOS == "windows") {
		return s, Refusal{"The report names a place that is not opened for previews, such as another computer."}
	}
	if contain.Enabled() {
		s.st, err = contain.Inspect(f.Path)
		if errors.Is(err, contain.ErrUnsupported) {
			return source{}, stopped(ctx, err)
		}
		if err != nil || s.st.Size() != f.Bytes || len(f.content) != 64 {
			return source{}, Refusal{"Contained preview needs a small local file with a full checksum."}
		}
		return s, nil
	}
	if !straight(f.Path) {
		return s, Refusal{"The way to the file leads through a link, which is not followed."}
	}
	// A missing file is told below, by Look.
	if s.st, err = os.Lstat(f.Path); err == nil && utils.InCloud(s.st) {
		return s, Refusal{"The file is not on this computer, only its name is. Showing it would fetch it from the cloud."}
	}
	how := app.VerifyChecksum
	if f.Bytes > digestUpTo {
		how, s.compared = app.VerifySize, SizeOnly
	}
	if why := how.Look(ctx, f.Path, f.Bytes, f.content); why != "" {
		if ctx.Err() != nil {
			return s, ctx.Err()
		}
		return s, Refusal{strings.ToUpper(why[:1]) + why[1:] + "."}
	}
	if s.st == nil { // it came back in between
		return s, errMoving
	}
	return s, nil
}

var errMoving = Refusal{"The file changed while it was read. Try again."}

// still makes sure that nobody exchanged the file while it was read. This and the
// comparison before leave no room for an ordinary change, but a program that
// wants to deceive and sets the time back can.
func (s source) still() error {
	var st os.FileInfo
	var err error
	if contain.Enabled() {
		st, err = contain.Inspect(s.Path)
	} else {
		st, err = os.Lstat(s.Path)
	}
	if err != nil || !os.SameFile(s.st, st) || st.Size() != s.st.Size() || !st.ModTime().Equal(s.st.ModTime()) {
		return errMoving
	}
	return nil
}

// Picture shows a picture, or what is left of a damaged one. Side is the
// longest side in pixels, so two pictures for a comparison side by side are
// asked for with the same one.
func (c *Catalog) Picture(ctx context.Context, id string, side int) (Image, error) {
	return c.draw(ctx, id, func(r *preview.Reader, path string) (preview.Picture, error) { return r.Picture(ctx, path, side) })
}

// Page shows one page of a PDF, counted from 1.
func (c *Catalog) Page(ctx context.Context, id string, page, side int) (Image, error) {
	if i, ok := c.at[id]; ok && c.rows[i].Format != pdfType {
		return Image{}, Refusal{"Only pages of PDF files can be shown."}
	}
	x, err := c.draw(ctx, id, func(r *preview.Reader, path string) (preview.Picture, error) { return r.Page(ctx, path, page, side) })
	if err == nil && x.Status == preview.Whole && c.rows[c.at[id]].Damage != "" {
		x.Status, x.Why = preview.Partial, "the file is damaged, and the renderer may have mended it without saying so"
	}
	return x, err
}

func (c *Catalog) draw(ctx context.Context, id string, by func(*preview.Reader, string) (preview.Picture, error)) (Image, error) {
	s, err := c.source(ctx, id)
	if err != nil {
		return Image{}, err
	}
	// A new process for every file, so that none can leave something behind for
	// the next.
	r := preview.NewReader()
	if contain.Enabled() {
		r.RequireContainer(s.content)
	}
	defer r.Close()
	p, err := by(r, s.Path)
	if err != nil {
		return Image{}, stopped(ctx, err)
	}
	return Image{p, s.compared, contain.Enabled()}, s.still()
}

// stopped tells of a reader that gave no answer.
func stopped(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, contain.ErrUnsupported):
		return Refusal{"Contained mode is on, and there is no restricted reader for this here. The file is not read in another way."}
	case errors.Is(err, contain.ErrStart):
		return Refusal{"The restricted reader could not be started. The file is not read in another way."}
	case errors.Is(err, context.DeadlineExceeded):
		return Refusal{"Reading the file took too long and was stopped."}
	}
	return Refusal{"The reader of this file failed and was stopped. Nothing else is affected."}
}

// Text shows the beginning of a document as plain text. Nothing is recognised
// for it.
func (c *Catalog) Text(ctx context.Context, id string) (Text, error) {
	s, err := c.source(ctx, id)
	if err != nil {
		return Text{}, err
	}
	var ev evidence.FileEvidence
	if contain.Enabled() {
		ev, err = app.ContainedExcerpt(ctx, s.Path, s.content, mostExcerpt)
	} else {
		ev, err = app.Excerpt(ctx, s.Path, mostExcerpt)
	}
	if err != nil {
		return Text{}, stopped(ctx, err)
	}
	if len(ev.TextPreview) > mostExcerpt+utf8.UTFMax || len(ev.DetectedMIME) > 200 { // no reader of ours answers that
		return Text{}, stopped(ctx, errors.New("the reader gave no valid answer"))
	}
	o := cmp.Or(ev.Observations, &evidence.Observations{})
	out := Text{Status: ShowText, Format: cmp.Or(ev.DetectedMIME, s.Format), Compared: s.compared, Contained: contain.Enabled(), Origin: Extracted}
	switch {
	case o.Format == "pdf":
		out.Origin = TextLayer
	case strings.HasPrefix(o.BodyParser, "native-") && !slices.Contains([]string{"office", "opendocument", "ole", "rtf"}, o.Format):
		out.Origin = Stored
	}
	out.Text, out.LeftOut = harmless(ev.TextPreview)
	broken := s.Damage != "" || o.Status == "damaged" || o.Status == "failed" || len(ev.Errors) > 0
	switch {
	case strings.TrimSpace(out.Text) != "":
		if len(ev.TextPreview) >= mostExcerpt-utf8.UTFMax || o.Truncated {
			out.Limits = append(out.Limits, "Only the beginning is shown.")
		}
		if o.Limit != "" {
			out.Limits = append(out.Limits, "A limit kept a part of the file unread.")
		}
		if broken {
			out.Limits = append(out.Limits, "The file is damaged, so text may be missing.")
		}
	case broken && contain.Enabled():
		out.Status, out.Origin, out.Why = "none", "", "Recovery of fragments is unavailable in contained mode."
	case broken:
		if err := out.survivors(ctx, s.Path); err != nil {
			return Text{}, err
		}
	default:
		out.Status, out.Origin, out.Text, out.Why = "none", "", "", "No text is stored in this file, or none that can be read."
	}
	out.Partial = len(out.Limits) > 0
	if err := s.still(); err != nil {
		return Text{}, err
	}
	err = c.recognised(id, &out)
	return out, err
}

// survivors looks for text in single parts of a file that can't be read as a whole.
func (t *Text) survivors(ctx context.Context, path string) error {
	r := salvage.NewReader()
	defer r.Close()
	found, err := r.Read(ctx, path, salvage.Defaults)
	if err != nil {
		return err
	}
	t.Text, t.Origin = "", Fragments
	left := mostExcerpt
	for _, x := range found.Text {
		text, out := harmless(x.Text)
		if strings.TrimSpace(text) == "" {
			continue
		}
		if left -= len(text); left < 0 || len(t.Pieces) == mostPieces {
			t.Limits = append(t.Limits, "Only the first fragments are shown.")
			break
		}
		t.LeftOut += out
		t.Pieces = append(t.Pieces, Piece{Text: text, Page: x.Page, Cut: x.Cut, Old: x.Old, Assumed: x.Letters == evidence.LettersAssumed})
	}
	if len(t.Pieces) == 0 {
		t.Status, t.Origin, t.Why, t.Limits = "none", "", "The file is damaged, and no readable text was found in what is left.", nil
		return nil
	}
	t.Limits = append(t.Limits, "These fragments were found in a damaged file. Their order can be wrong, and nobody knows how much is missing.")
	if found.Outdated {
		t.Limits = append(t.Limits, "A later version of some part is broken, so this can be older than the document was.")
	}
	return nil
}

const mostPieces = 500

// recognised adds what OCR read during the scan, if the report holds it.
func (c *Catalog) recognised(id string, t *Text) error {
	f, err := c.names.File(id)
	if err != nil {
		return changed(err)
	}
	if f.Evidence == nil || f.Evidence.Reading == nil {
		return nil
	}
	left := mostExcerpt
	for _, r := range f.Evidence.Reading.Regions {
		text, out := harmless(r.Text)
		if strings.TrimSpace(text) == "" {
			continue
		}
		if left -= len(text); left < 0 {
			break
		}
		t.LeftOut += out
		if n := len(t.Recognised); n > 0 && t.Recognised[n-1].Page == r.Page {
			t.Recognised[n-1].Text += "\n" + text
			continue
		}
		t.Recognised = append(t.Recognised, Recognised{r.Page, text})
	}
	return nil
}

// harmless keeps line breaks and tabs and drops other characters that show
// nothing or that make text look different from what it is. It counts those.
func harmless(s string) (string, int) {
	left := 0
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r == '\r' { // the line break of old systems
			return '\n'
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || slices.Contains([]rune{'\u2028', '\u2029'}, r) {
			left++
			return -1
		}
		return r
	}, s), left
}

// Surviving looks for parts in one damaged file. It writes nothing.
func (e *Engine) Surviving(ctx context.Context, c *Catalog, id string) (Task[app.Rescue], error) {
	f, err := c.path(id)
	if err != nil {
		return Task[app.Rescue]{}, err
	}
	if err := utils.CheckPath(f.Path); err != nil {
		return Task[app.Rescue]{}, err
	}
	return e.PreviewRecovery(ctx, PartsRequest{Roots: []string{f.Path}, Every: true, Workers: 1})
}

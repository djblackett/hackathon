package ocr

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

// Version changes whenever a decision or an extracted value changes meaning.
const Version = "ocr-1"

const (
	pageSide    = 2200 // rendered length of a page's longest side, about 190 dpi for A4
	coverPages  = 3    // a scanned page this early is read even beside native text
	renderPages = 12   // rendered at most, of which few are recognised
)

// Policy exists for evaluation. The zero value is the shipped behaviour.
type Policy struct {
	Always bool // recognise every decodable picture and skip no page
	Plain  bool // no preparation and no retries
	Alone  bool // use the engine program for everything
}

// Config opens a Reader from command line settings.
type Config struct {
	Languages string   // Tesseract language codes joined with +
	Command   []string // optional engine program for pictures Tesseract cannot read
	Pages     int      // recognised per document
	Tries     int      // attempts per picture or page at most, 0 for every preparation that exists
	Timeout   time.Duration
	Policy    Policy // for evaluation only
}

// SplitCommand splits a command line on spaces. Quoting is not supported, so a
// program or argument that contains a space needs a wrapper script.
func SplitCommand(s string) []string { return strings.Fields(s) }

// Open checks the settings and finds the engine.
func (c Config) Open(ctx context.Context) (*Reader, error) {
	if c.Timeout <= 0 || c.Timeout > time.Hour || c.Pages < 1 || c.Pages > renderPages || c.Tries < 0 {
		return nil, fmt.Errorf("pages must be 1-%d, tries not negative, and the timeout positive and at most an hour", renderPages)
	}
	o := Options{Timeout: c.Timeout, Pages: c.Pages, Tries: c.Tries, Policy: c.Policy}
	if len(c.Command) > 0 {
		w, err := NewWorker(c.Command)
		if err != nil {
			return nil, err
		}
		o.Scene = w
	}
	t, err := NewTesseract(ctx, c.Languages)
	switch {
	case err == nil && !(c.Policy.Alone && o.Scene != nil):
		o.Engine = t
	case o.Scene == nil:
		return nil, err
	default:
		o.Engine, o.Scene = o.Scene, nil
	}
	return NewReader(o), nil
}

type Options struct {
	Engine Engine
	// Scene is asked about pictures in which Engine cannot find reliable words.
	// It may be nil.
	Scene   Engine
	Timeout time.Duration // for one file, including every attempt
	Pages   int           // pages recognised per document, 3 when zero
	Tries   int           // see Config
	Policy  Policy
}

// Result is what one file yielded. Analysis is set for pictures only.
type Result struct {
	Reading  evidence.Reading
	Facts    []evidence.Fact
	Analysis *evidence.ImageAnalysis
}

// Reader processes one file at a time. Give each goroutine its own.
type Reader struct {
	o      Options
	parser tools.Parser
	render func(ctx context.Context, timeout time.Duration, path string, page int) ([]byte, error)
}

func NewReader(o Options) *Reader {
	if o.Timeout <= 0 {
		o.Timeout = time.Minute
	}
	if o.Pages <= 0 {
		o.Pages = 3
	}
	return &Reader{o: o, parser: tools.Parser{Flag: workerFlag}, render: renderPage}
}

// Identity names everything about this reader that can change what it returns
// for the same bytes. The command of a second engine stands for its version.
func (c Config) Identity(r *Reader) string {
	engine := "none"
	if r.o.Engine != nil {
		engine = r.o.Engine.Name()
	}
	return fmt.Sprintf("%s|%s|%q|%d|%d|%+v", Version, engine, c.Command, c.Pages, c.Tries, c.Policy)
}

func (r *Reader) Close() {
	r.parser.Close()
	for _, e := range []Engine{r.o.Engine, r.o.Scene} {
		if e != nil {
			e.Close()
		}
	}
}

// Read decides, recognises and reports. It returns false when the file is
// neither a picture nor a PDF. Failures are part of the result.
func (r *Reader) Read(ctx context.Context, path string) (res Result, relevant bool) {
	start := time.Now()
	defer func() { res.Reading.Millis = time.Since(start).Milliseconds() }()
	ctx, cancel := context.WithTimeout(ctx, r.o.Timeout)
	defer cancel()
	res.Reading = evidence.Reading{Version: Version, Outcome: evidence.ReadFailed}
	if r.o.Engine != nil {
		res.Reading.Engine = r.o.Engine.Name()
	}
	path, err := filepath.Abs(path)
	if err != nil {
		res.Reading.Reason = "path cannot be resolved"
		return res, true
	}
	a, err := r.prepare(ctx, r.o.Engine, job{Path: path})
	switch {
	case err != nil:
		res.Reading.Reason = "parser stopped: " + err.Error()
	case a.Kind == "" && a.Problem == "":
		return res, false
	case a.Kind == "pdf":
		r.document(ctx, path, a, &res)
	case a.Kind == "image":
		r.picture(ctx, path, a, &res)
	default:
		res.Reading.Reason = a.Problem
	}
	return res, true
}

func (r *Reader) prepare(ctx context.Context, e Engine, j job) (a answer, err error) {
	j.Scene = e != nil && e.Scene()
	j.Force, j.Plain = r.o.Policy.Always, r.o.Policy.Plain
	err = r.parser.Call(ctx, r.o.Timeout, j, &a)
	if err == nil && a.Kind == "image" && a.Skip == "" && !a.Raster.valid() {
		err = fmt.Errorf("unusable raster")
	}
	return a, err
}

func (r *Reader) picture(ctx context.Context, path string, a answer, res *Result) {
	out := (*reading)(&res.Reading)
	res.Analysis = a.Analysis
	partial := a.Analysis.Status == evidence.ImagePartial
	title := storedTitle(*a.Analysis) && !r.o.Policy.Always
	if title {
		a.Skip = "the picture stores a usable title"
	}
	engine, damaged := r.o.Engine, a.Analysis.Status != evidence.ImageDecoded && !partial
	again := job{Path: path}
	if r.o.Scene != nil && a.Skip != "" && !title && !damaged {
		// Too little for the first engine, but perhaps enough for the second.
		if b, err := r.prepare(ctx, r.o.Scene, again); err == nil && b.Skip == "" {
			a, engine = b, r.o.Scene
		}
	}
	if a.Skip != "" {
		out.skip(0, a.Skip)
		if damaged {
			out.Outcome = evidence.ReadFailed
		}
		return
	}
	lines, back := r.recognise(ctx, engine, 0, "letter-like shapes in rows", a, again, out)
	if _, sure := count(lines); r.o.Scene != nil && engine != r.o.Scene && sure < 3 && ctx.Err() == nil {
		if b, err := r.prepare(ctx, r.o.Scene, again); err == nil && b.Skip == "" {
			failure := out.Reason
			out.Reason = ""
			other, way := r.recognise(ctx, r.o.Scene, 0, "the first engine found too few reliable words", b, again, out)
			if _, more := count(other); more > sure {
				lines, back, engine = other, way, r.o.Scene
			} else {
				out.Reason = failure
			}
		}
	}
	out.Regions = regions(lines, 0, back, nil)
	out.settle(lines)
	if engine != nil {
		out.Engine = engine.Name() // a worker learns its name on first use
	}
	if out.Outcome == evidence.ReadText {
		res.Facts = facts(lines, out.Engine, 0, partial)
		out.Layout = layout(lines, out.Engine, 0, back, partial)
	}
}

// recognise runs the engine on the first preparation and, if the result looks
// wrong for the amount of text on the page, on the alternatives. It keeps the
// attempt with the most reliable words.
func (r *Reader) recognise(ctx context.Context, e Engine, page int, reason string, a answer, again job, out *reading) (best []line, back affine) {
	action, most := "read", -1
	for try := 0; ; {
		step := evidence.ReadingStep{Page: page, Action: action, Reason: reason, Prepare: a.Recipe}
		if e == nil {
			out.Steps = append(out.Steps, evidence.ReadingStep{Page: page, Action: "stop", Reason: "no recognition engine is available"})
			out.Outcome, out.Reason = evidence.ReadFailed, "no recognition engine is available"
			return nil, a.Back
		}
		start := time.Now()
		tokens, err := e.Read(ctx, r.o.Timeout, a.Raster)
		step.Millis, step.Engine = time.Since(start).Milliseconds(), e.Name()
		if err != nil {
			step.Action, step.Reason = "stop", "engine failed or timed out"
			out.Steps = append(out.Steps, step)
			if most < 0 {
				out.Outcome, out.Reason = evidence.ReadFailed, step.Reason
			}
			return best, back
		}
		lines := assemble(tokens)
		step.Words, step.Trusted = count(lines)
		out.Steps = append(out.Steps, step)
		if step.Trusted > most {
			best, back, most = lines, a.Back, step.Trusted
		}
		// Upright text of any quality gives more reliable words than this, and
		// upside-down text still gives plenty of unreliable ones.
		enough := most >= 3 && most*8 >= step.Words || step.Words < 5
		if try++; enough || try >= a.Tries || r.o.Tries > 0 && try >= r.o.Tries || r.o.Policy.Plain {
			return best, back
		}
		again.Try = try
		next, err := r.prepare(ctx, e, again)
		if err != nil || next.Skip != "" {
			return best, back
		}
		a, action, reason = next, "retry", fmt.Sprintf("only %d of %d words were reliable", step.Trusted, step.Words)
	}
}

func (r *Reader) document(ctx context.Context, path string, a answer, res *Result) {
	out := (*reading)(&res.Reading)
	var pages []extractors.PDFPage
	if a.Survey != nil {
		pages, out.Pages = a.Survey.Leading, a.Survey.Pages
	}
	native := 0
	for i, p := range pages {
		if readable(p.Text) {
			native = i + 1
			break
		}
	}
	out.TextFrom = native
	limit, budget := renderPages, r.o.Pages
	if out.Pages > 0 {
		limit = min(limit, out.Pages)
	}
	if native > 0 && !r.o.Policy.Always {
		limit, budget = min(limit, coverPages), 1
	}
	pictures, straight, rich := false, false, 0
	for _, p := range pages[:min(len(pages), limit)] {
		pictures = pictures || p.Picture
	}
	var titled, first []line
	var titledBack, firstBack affine
	titledPage, firstPage, renders := 0, 0, 0
	for n := 1; n <= limit && budget > 0 && ctx.Err() == nil; n++ {
		reason := "the page is a picture without stored text"
		if n <= len(pages) && !r.o.Policy.Always {
			switch p := pages[n-1]; {
			case readable(p.Text):
				out.log(n, "skip", "native text is sufficient")
				continue
			case strings.TrimSpace(p.Text) == "" && !p.Picture && (pictures || native > 0 || n > 2):
				out.log(n, "skip", "the page has no picture and no text")
				continue
			case len(strings.Fields(p.Text)) >= 12:
				reason = "the stored text layer is not readable"
				if (native == 0 || n < native) && !plausible(p.Text) {
					out.UnreadableText = true
				}
			case native > 0 && strings.TrimSpace(p.Text) != "":
				out.log(n, "skip", "native text is short but present")
				continue
			}
		} else if n > len(pages) && len(pages) > 0 && !r.o.Policy.Always {
			reason = "the page was not surveyed"
		} else if len(pages) == 0 {
			reason = "the document could not be surveyed"
		}
		image, err := r.render(ctx, r.o.Timeout, path, n)
		if err != nil {
			out.log(n, "stop", err.Error())
			if renders == 0 {
				out.Outcome, out.Reason = evidence.ReadFailed, err.Error()
				if native == 0 {
					return
				}
			}
			break
		}
		renders++
		again := job{Page: image, Once: straight}
		sheet, err := r.prepare(ctx, r.o.Engine, again)
		if err != nil || sheet.Problem != "" {
			out.log(n, "stop", "page picture could not be prepared")
			break
		}
		if sheet.Skip != "" {
			out.log(n, "skip", sheet.Skip)
			continue
		}
		budget--
		before := len(out.Steps)
		lines, back := r.recognise(ctx, r.o.Engine, n, reason, sheet, again, out)
		if out.Reason != "" && lines == nil {
			if first == nil {
				return // the engine is missing or broken
			}
			out.Reason = "" // keep what earlier pages gave
			break
		}
		out.Regions = regions(lines, n, back, out.Regions)
		words, sure := count(lines)
		// Later pages of a document lie the same way.
		straight = straight || sure >= 20 && len(out.Steps) == before+1
		out.Words, out.Trusted = out.Words+words, out.Trusted+sure
		if sure >= 2 && first == nil {
			first, firstPage, firstBack = lines, n, back
		}
		if h := headings(lines); len(h) > 0 && h[0].strong() && len(strings.Fields(h[0].text)) >= 2 {
			titled, titledPage, titledBack = lines, n, back
			out.log(n, "stop", "a prominent heading was found")
			break
		}
		if words >= 100 && sure*5 < words {
			out.log(n, "stop", "most words were unreliable; the text may need another language")
			break
		}
		if sure >= 60 {
			if rich++; rich == 2 {
				out.log(n, "stop", "two full pages had no prominent heading")
				break
			}
		}
	}
	var text strings.Builder
	for _, t := range out.Regions {
		text.WriteString(t.Text + "\n")
	}
	out.Language = language(text.String())
	engine := ""
	if r.o.Engine != nil {
		engine = r.o.Engine.Name()
		out.Engine = engine
	}
	switch {
	case titled != nil:
		out.Outcome, out.Reason = evidence.ReadText, "a prominent heading was recognised"
		res.Facts = facts(titled, engine, titledPage, false)
		out.Layout = layout(titled, engine, titledPage, titledBack, false)
	case first != nil:
		out.Outcome, out.Reason = evidence.ReadText, "text was recognised without a prominent heading"
		res.Facts = facts(first, engine, firstPage, false)
		out.Layout = layout(first, engine, firstPage, firstBack, false)
	case native > 0 && len(out.Regions) == 0:
		out.Outcome, out.Reason = evidence.ReadSkipped, "native text is sufficient"
	case len(out.Regions) > 0:
		out.Outcome, out.Reason = evidence.ReadAbandoned, "no reliable words were recognised"
	case ctx.Err() != nil:
		out.Outcome, out.Reason = evidence.ReadFailed, "time limit reached"
	default:
		out.Outcome, out.Reason = evidence.ReadSkipped, "no page showed text"
	}
	if native > 2 {
		// The ordinary reader stops earlier when the leading pages are empty.
		res.Facts = append(res.Facts, nativeFacts(pages[native-1].Text, native)...)
		if first == nil && titled == nil {
			out.Reason = "native text starts on page " + strconv.Itoa(native)
		}
	}
}

// renderPage draws one page. The size limit applies to the raster, so a page that
// claims to be enormous costs no more than any other.
func renderPage(ctx context.Context, timeout time.Duration, path string, page int) ([]byte, error) {
	if !tools.Available("pdftoppm") {
		return nil, fmt.Errorf("pdftoppm is not installed")
	}
	n := strconv.Itoa(page)
	result, err := tools.Command{Name: "pdftoppm", Args: []string{"-f", n, "-l", n, "-singlefile", "-gray", "-scale-to", strconv.Itoa(pageSide), path}, Limit: pageSide*pageSide + 64}.Run(ctx, timeout)
	if err != nil || len(result.Stdout) == 0 {
		return nil, fmt.Errorf("page could not be rendered")
	}
	return result.Stdout, nil
}

func nativeFacts(text string, page int) []evidence.Fact {
	var out []evidence.Fact
	for l := range strings.SplitSeq(text, "\n") {
		if l = clean(l); presentable(l) && evidence.Meaningful(l) {
			out = append(out, evidence.Fact{Producer: fmt.Sprintf("pdf-text page %d", page), Role: evidence.RoleLine, Origin: evidence.OriginExtracted, Text: l, Reliability: round(.9 - .1*float64(len(out)))})
		}
		if len(out) == 4 {
			break
		}
	}
	return out
}

func storedTitle(a evidence.ImageAnalysis) bool {
	for _, f := range imaging.Facts(a) {
		if f.Role == evidence.RoleTitle && len(strings.Fields(f.Text)) >= 3 && evidence.Meaningful(f.Text) {
			return true
		}
	}
	return false
}

// reading adds the bookkeeping that only this package needs.
type reading evidence.Reading

func (r *reading) log(page int, action, reason string) {
	r.Steps = append(r.Steps, evidence.ReadingStep{Page: page, Action: action, Reason: reason})
}

func (r *reading) skip(page int, reason string) {
	r.log(page, "skip", reason)
	r.Outcome, r.Reason = evidence.ReadSkipped, reason
}

// settle judges a picture's final attempt.
func (r *reading) settle(lines []line) {
	r.Words, r.Trusted = count(lines)
	var text strings.Builder
	for _, l := range lines {
		text.WriteString(l.text + "\n")
	}
	r.Language = language(text.String())
	switch {
	case r.Reason != "": // the engine failed
	case r.Trusted >= 1:
		r.Outcome, r.Reason = evidence.ReadText, "text was recognised"
	default:
		r.Outcome, r.Reason = evidence.ReadAbandoned, "no reliable words were recognised"
	}
}

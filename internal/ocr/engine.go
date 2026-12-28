// Package ocr reads text from pictures and scanned pages with a local engine.
//
// It decides whether recognition is worth running, prepares each picture to
// suit its defects, judges the result and turns it into naming evidence. All
// decoding happens in disposable worker processes. Engines run as separate
// programs that receive a bounded raster and never a path. Nothing here uses
// the network.
package ocr

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ocrstats"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

// Token is a piece of recognised text in raster pixels: one word, or a whole
// line from engines that do not separate words.
type Token struct {
	Text           string  `json:"text"`
	Confidence     float64 `json:"conf"` // 0-1
	X0, Y0, X1, Y1 float64 `json:"-"`
	Line           int     `json:"-"` // tokens of one line share a number
}

// Engine recognises text. Implementations are used by one goroutine at a time.
type Engine interface {
	Name() string
	// Scene reports whether the engine copes with short text in photographs.
	Scene() bool
	Read(ctx context.Context, timeout time.Duration, r Raster) ([]Token, error)
	Close()
}

// Tesseract runs the command line program once per picture.
type Tesseract struct{ Languages string }

const tesseractLanguages = "eng+fra"

// NewTesseract checks the program and its language files. Requested languages
// that are not installed are dropped, but at least one must remain.
func NewTesseract(ctx context.Context, languages string) (*Tesseract, error) {
	if !tools.Available("tesseract") {
		return nil, errors.New("tesseract is not installed")
	}
	if strings.TrimSpace(languages) == "" {
		languages = tesseractLanguages
	}
	r, err := tools.Command{Name: "tesseract", Args: []string{"--list-langs"}, Env: tesseractEnv()}.Run(ctx, 10*time.Second)
	if err != nil {
		return nil, errors.New("tesseract could not list its languages")
	}
	installed := strings.Fields(string(r.Stdout))
	var use []string
	for _, l := range strings.Split(languages, "+") {
		// Version 4.0 prints the list elsewhere. Trust the request in that case.
		if (len(installed) == 0 || slices.Contains(installed, l)) && !slices.Contains(use, l) {
			use = append(use, l)
		}
	}
	if len(use) == 0 {
		return nil, fmt.Errorf("tesseract has no language data for %q", languages)
	}
	return &Tesseract{Languages: strings.Join(use, "+")}, nil
}

func (t *Tesseract) Name() string { return "tesseract/" + t.Languages }
func (*Tesseract) Scene() bool    { return false }
func (*Tesseract) Close()         {}

// tesseractEnv keeps each process on one thread. Parallelism comes from the
// batch, which is both faster overall and predictable.
func tesseractEnv() []string {
	env := []string{"OMP_THREAD_LIMIT=1"}
	// On Windows, Leptonica copies standard input to a self-deleting temporary
	// file and fails without TEMP.
	for _, name := range []string{"TESSDATA_PREFIX", "TEMP", "TMP"} {
		if v := os.Getenv(name); v != "" {
			env = append(env, name+"="+v)
		}
	}
	return env
}

func (t *Tesseract) Read(ctx context.Context, timeout time.Duration, r Raster) ([]Token, error) {
	// The usual "tsv" argument names a file. When that file is missing, the
	// program prints nothing and still reports success. A variable cannot fail
	// that way.
	result, err := tools.Command{Name: "tesseract", Args: []string{"stdin", "stdout", "-l", t.Languages, "--dpi", "200", "-c", "tessedit_create_tsv=1"},
		Input: r.PGM(), Env: tesseractEnv()}.Run(ctx, timeout)
	if err != nil {
		return nil, err
	}
	words, ok := ocrstats.ParseTSV(result.Stdout)
	if !ok {
		return nil, errors.New("tesseract returned no table")
	}
	out := make([]Token, len(words))
	line, last := -1, ocrstats.Word{Block: -1}
	for i, w := range words {
		if w.Block != last.Block || w.Paragraph != last.Paragraph || w.Line != last.Line {
			line++
		}
		last = w
		out[i] = Token{Text: w.Text, Confidence: max(0, w.Confidence/100), X0: float64(w.Left), Y0: float64(w.Top), X1: float64(w.Left + w.Width), Y1: float64(w.Top + w.Height), Line: line}
	}
	return out, nil
}

// Worker talks to an optional engine in another program. It sends one JSON
// object per picture and expects one back:
//
//	{"width":1000,"height":800,"pixels":"<base64, one gray byte per pixel>"}
//	{"engine":"name","lines":[{"text":"...","conf":0.97,"box":[x0,y0,x1,y1]}]}
//
// The program is started once and killed on a timeout or a malformed answer.
type Worker struct {
	parser tools.Parser
	name   string
}

func NewWorker(command []string) (*Worker, error) {
	if len(command) == 0 || command[0] == "" {
		return nil, errors.New("the engine command is empty")
	}
	return &Worker{parser: tools.Parser{Command: command}, name: "worker"}, nil
}

func (w *Worker) Name() string { return w.name }
func (*Worker) Scene() bool    { return true }
func (w *Worker) Close()       { w.parser.Close() }

func (w *Worker) Read(ctx context.Context, timeout time.Duration, r Raster) ([]Token, error) {
	in := struct {
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Pixels []byte `json:"pixels"`
	}{r.W, r.H, r.Pix}
	var out struct {
		Engine string `json:"engine"`
		Error  string `json:"error"`
		Lines  []struct {
			Token
			Box [4]float64 `json:"box"`
		} `json:"lines"`
	}
	if err := w.parser.Call(ctx, timeout, in, &out); err != nil {
		return nil, err
	}
	if out.Error != "" {
		return nil, errors.New("engine reported a problem")
	}
	if name := strings.Join(strings.Fields(out.Engine), "-"); name != "" && len(name) <= 64 {
		w.name = name
	}
	var tokens []Token
	for i, l := range out.Lines[:min(len(out.Lines), 5000)] {
		t := l.Token
		t.X0, t.Y0, t.X1, t.Y1, t.Line = l.Box[0], l.Box[1], l.Box[2], l.Box[3], i
		if math.IsNaN(t.Confidence+t.X0+t.Y0+t.X1+t.Y1) || t.X1 < t.X0 || t.Y1 < t.Y0 || len(t.Text) > 4096 {
			continue
		}
		t.Confidence = min(1, max(0, t.Confidence))
		tokens = append(tokens, t)
	}
	return tokens, nil
}

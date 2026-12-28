package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

// Suggestion is one file with its fused name.
type Suggestion struct {
	evidence.FileEvidence
	Name       naming.Fused       `json:"name"`
	Unresolved *naming.Unresolved `json:"unresolved,omitempty"`
	// Steps lists the recognition that ran, in order.
	Steps  []naming.Step `json:"steps,omitempty"`
	Millis int64         `json:"millis"` // from first read to name, waiting included
}

// SuggestScan configures Suggest. Steps without a configuration never run.
type SuggestScan struct {
	Vision  *vision.Config
	OCR     *ocr.Config
	Goal    naming.Goal
	Always  bool // run every step that applies, whatever is known already
	Workers int
	Limit   int
	ASCII   bool
}

// SuggestReport holds one entry per input, in path order. Nothing in it
// depends on the number of workers except times.
type SuggestReport struct {
	Files   []Suggestion   `json:"files"`
	Goal    naming.Goal    `json:"goal"`
	Ran     map[string]int `json:"ran"` // files per step
	Runtime string         `json:"runtime,omitempty"`
	Device  string         `json:"device,omitempty"`
	Note    string         `json:"note,omitempty"`
	Batches int            `json:"batches,omitempty"`
	Millis  int64          `json:"millis"`
}

const (
	noVision = "picture recognition was not enabled for this run"
	noOCR    = "text recognition was not enabled for this run"
)

// Suggest names files from local evidence. It starts with what can be decoded
// and asks for recognition only while a better name seems possible, cheapest
// step first. It only reads.
func Suggest(ctx context.Context, roots []string, c SuggestScan) (SuggestReport, error) {
	start := time.Now()
	if c.Workers < 1 || c.Workers > 32 {
		return SuggestReport{}, errors.New("workers must be 1-32")
	}
	paths, err := inputs(roots)
	if err != nil {
		return SuggestReport{}, err
	}
	out := SuggestReport{Files: make([]Suggestion, len(paths)), Goal: c.Goal, Ran: map[string]int{}}
	workers := min(c.Workers, max(1, len(paths)))
	var model *vision.Model
	if c.Vision != nil {
		if model, err = c.Vision.Open(ctx); err != nil {
			return SuggestReport{}, err
		}
		defer model.Close()
	}
	readers := make([]*ocr.Reader, workers)
	if c.OCR != nil {
		for i := range readers {
			if readers[i], err = c.OCR.Open(ctx); err != nil {
				return SuggestReport{}, err
			}
			defer readers[i].Close()
		}
	}

	s := &suggester{SuggestScan: c, files: out.Files, model: model, toRead: make(chan int, len(paths)), began: make([]time.Time, len(paths))}
	jobs := make(chan int)
	// Pictures wait for the model without holding a decoder. This bounds them.
	batch := 16
	if c.Vision != nil {
		batch = max(batch, c.Vision.Batch)
	}
	s.pending = make(chan struct{}, 2*batch)
	var decoding, looking, reading sync.WaitGroup
	for range workers {
		decoding.Go(func() {
			native := tools.Parser{Flag: "--internal-native"}
			defer native.Close()
			var eyes *vision.Reader
			if model != nil {
				eyes = model.Reader()
				defer eyes.Close()
			}
			for i := range jobs {
				s.decode(ctx, i, paths[i], &native, eyes, &looking)
			}
		})
	}
	for _, r := range readers {
		reading.Go(func() {
			for i := range s.toRead {
				s.read(ctx, i, r)
			}
		})
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	decoding.Wait()
	looking.Wait()
	close(s.toRead)
	reading.Wait()

	named := map[string]int{}
	for _, f := range out.Files {
		if f.Name.Suggested != "" {
			named[f.Name.Suggested]++
		}
	}
	for i := range out.Files {
		f := &out.Files[i]
		f.Name.Shares = max(0, named[f.Name.Suggested]-1)
		for _, step := range f.Steps {
			out.Ran[string(step)]++
		}
	}
	if model != nil {
		out.Runtime, out.Device, out.Note = model.Engine().Status()
		out.Batches = model.Engine().Batches
	}
	out.Millis = time.Since(start).Milliseconds()
	return out, ctx.Err()
}

type suggester struct {
	SuggestScan
	files   []Suggestion
	began   []time.Time
	model   *vision.Model
	pending chan struct{}
	toRead  chan int // holds every file, so sending never blocks
}

// decode reads what the file states, then passes it to the step it needs.
func (s *suggester) decode(ctx context.Context, i int, path string, native *tools.Parser, eyes *vision.Reader, looking *sync.WaitGroup) {
	s.began[i] = time.Now()
	f := &s.files[i]
	var ok bool
	f.FileEvidence, ok = nativeEvidence(ctx, native, path)
	if !ok {
		s.finish(i)
		return
	}
	want := s.next(f)
	if want == naming.StepLook && s.model == nil {
		f.Visual = &evidence.Visual{Outcome: evidence.ReadSkipped, Reason: noVision}
		want = s.next(f)
	}
	if want != naming.StepLook {
		s.then(i, want)
		return
	}
	p, picture := eyes.Prepare(ctx, path)
	if !picture {
		f.Visual = &evidence.Visual{Outcome: evidence.ReadSkipped, Reason: "not a picture this program can decode"}
		s.then(i, s.next(f))
		return
	}
	s.pending <- struct{}{}
	looking.Go(func() {
		v := s.model.Recognise(ctx, p)
		<-s.pending
		f.Visual = &v
		f.Steps = append(f.Steps, naming.StepLook)
		if p.Analysis != nil {
			f.Facts = addFacts(f.Facts, imaging.Facts(*p.Analysis))
		}
		f.Facts = append(f.Facts, v.NamingFacts()...)
		s.then(i, s.next(f))
	})
}

func (s *suggester) then(i int, want naming.Step) {
	if want == naming.StepRead {
		s.toRead <- i
		return
	}
	s.finish(i)
}

func (s *suggester) read(ctx context.Context, i int, r *ocr.Reader) {
	f := &s.files[i]
	if r == nil {
		f.Reading = &evidence.Reading{Outcome: evidence.ReadSkipped, Reason: noOCR}
		s.finish(i)
		return
	}
	had := len(f.Facts)
	readText(ctx, r, &f.FileEvidence)
	f.Facts = addFacts(f.Facts[:had:had], f.Facts[had:])
	if f.Reading != nil {
		f.Steps = append(f.Steps, naming.StepRead)
	}
	s.finish(i)
}

// next is the step the current evidence calls for.
func (s *suggester) next(f *Suggestion) naming.Step {
	seen := naming.See(f.FileEvidence)
	if s.Always && seen.Picture {
		if f.Visual == nil {
			return naming.StepLook
		}
		return naming.StepRead
	}
	return s.fuse(seen).More.Step
}

func (s *suggester) fuse(seen naming.Seen) naming.Fused {
	return naming.Fuse(seen, naming.FuseOptions{Goal: s.Goal, Limit: s.Limit, ASCII: s.ASCII, Mentions: vision.Mentions})
}

func (s *suggester) finish(i int) {
	f := &s.files[i]
	seen := naming.See(f.FileEvidence)
	f.Name = s.fuse(seen)
	if f.Unresolved = naming.Escalate(seen, f.Name); f.Unresolved != nil {
		if v := f.Visual; v != nil && v.Reason == noVision {
			f.Unresolved.Missing = append(f.Unresolved.Missing, noVision)
		}
		if r := f.Reading; r != nil && r.Reason == noOCR {
			f.Unresolved.Missing = append(f.Unresolved.Missing, noOCR)
		}
	}
	f.Millis = time.Since(s.began[i]).Milliseconds()
}

// addFacts keeps the first of two equal facts. Two steps measure a picture.
func addFacts(have, more []evidence.Fact) []evidence.Fact {
	for _, x := range more {
		if !slices.Contains(have, x) {
			have = append(have, x)
		}
	}
	return have
}

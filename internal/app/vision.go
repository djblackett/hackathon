package app

import (
	"context"
	"errors"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

// readWords is how many reliable words make recognised text a better name
// source than recognised content. Fewer are usually a sign or a watermark.
const readWords = 5

// NamedWithoutVision reports whether other evidence already names a picture
// well enough, so that recognition would add nothing.
func NamedWithoutVision(in naming.Input, r *evidence.Reading) (string, bool) {
	pool := naming.Unify(in, 80, false).Pool
	if len(pool) == 0 || pool[0].Class != naming.Informative {
		return "", false
	}
	for _, f := range pool[0].Support {
		if f.Origin != evidence.OriginInferred {
			return "the file already states a name", true
		}
	}
	if r != nil && r.Outcome == evidence.ReadText && r.Trusted >= readWords {
		return "recognised text already suggests a name", true
	}
	return "", false
}

// look adds recognised content to a picture's evidence. Unless always is set,
// it does so only when nothing else names the picture. The returned function
// waits for the model and is nil when there is nothing to wait for.
func look(ctx context.Context, m *vision.Model, r *vision.Reader, ev *evidence.FileEvidence, always bool) func() {
	skip := func() bool {
		if always {
			return false
		}
		why, named := NamedWithoutVision(naming.FromRecovery(*ev), ev.Reading)
		if named {
			v := m.Skipped(why)
			ev.Visual = &v
		}
		return named
	}
	if picture(ev.DetectedMIME) && skip() {
		return nil
	}
	p, ok := r.Prepare(ctx, ev.Path)
	if !ok {
		return nil
	}
	if ev.Reading == nil && p.Analysis != nil {
		ev.Facts = append(ev.Facts, imaging.Facts(*p.Analysis)...)
		if skip() {
			return nil
		}
	}
	return func() {
		v := m.Recognise(ctx, p)
		ev.Facts = append(ev.Facts, v.NamingFacts()...)
		ev.Visual = &v
	}
}

func picture(mime string) bool { return len(mime) > 6 && mime[:6] == "image/" }

// VisionScan configures Look.
type VisionScan struct {
	Vision  vision.Config
	OCR     *ocr.Config // read text first, off when nil
	Always  bool        // look at pictures that already have a name
	Workers int
}

// VisionReport is what Look found, one entry per input in path order.
type VisionReport struct {
	Files   []evidence.FileEvidence `json:"files"`
	Runtime string                  `json:"runtime"`
	Device  string                  `json:"device"`
	Note    string                  `json:"note,omitempty"`
	Batches int                     `json:"batches"`
}

// Look gathers native evidence and recognised content. It only reads.
func Look(ctx context.Context, roots []string, c VisionScan) (VisionReport, error) {
	if c.Workers < 1 || c.Workers > 32 {
		return VisionReport{}, errors.New("workers must be 1-32")
	}
	paths, err := inputs(ctx, roots, nil)
	if err != nil {
		return VisionReport{}, err
	}
	model, err := c.Vision.Open(ctx)
	if err != nil {
		return VisionReport{}, err
	}
	defer model.Close()
	workers := min(c.Workers, max(1, len(paths)))
	readers := make([]*ocr.Reader, workers)
	if c.OCR != nil {
		for i := range readers {
			if readers[i], err = c.OCR.Open(ctx); err != nil {
				return VisionReport{}, err
			}
			defer readers[i].Close()
		}
	}
	out := VisionReport{Files: make([]evidence.FileEvidence, len(paths))}
	jobs := make(chan int)
	// Decoding continues while the model works. The limit bounds memory.
	pending := make(chan struct{}, 2*max(16, c.Vision.Batch))
	var decoding, recognising sync.WaitGroup
	for _, reader := range readers {
		decoding.Go(func() {
			native := tools.Parser{Flag: "--internal-native"}
			defer native.Close()
			eyes := model.Reader()
			defer eyes.Close()
			for i := range jobs {
				ev, ok := nativeEvidence(ctx, &native, paths[i])
				if ok && reader != nil {
					readText(ctx, reader, &ev)
				}
				out.Files[i] = ev
				if !ok {
					continue
				}
				if finish := look(ctx, model, eyes, &out.Files[i], c.Always); finish != nil {
					pending <- struct{}{}
					recognising.Go(func() {
						finish()
						<-pending
					})
				}
			}
		})
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	decoding.Wait()
	recognising.Wait()
	out.Runtime, out.Device, out.Note = model.Engine().Status()
	out.Batches = model.Engine().Batches
	return out, ctx.Err()
}

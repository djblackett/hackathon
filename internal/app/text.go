package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/walk"
)

// readText adds recognised evidence to a file. It changes nothing that the
// default naming reads.
func readText(ctx context.Context, r *ocr.Reader, ev *evidence.FileEvidence) {
	res, relevant := r.Read(ctx, ev.Path)
	if !relevant {
		return
	}
	if res.Analysis != nil {
		ev.Facts = append(ev.Facts, imaging.Facts(*res.Analysis)...)
	}
	ev.Facts = append(ev.Facts, res.Facts...)
	ev.Reading = &res.Reading
}

// ReadText runs native extraction and routed recognition over files and
// returns one entry per input, in path order. It only reads.
func ReadText(ctx context.Context, roots []string, c ocr.Config, workers int) ([]evidence.FileEvidence, error) {
	if workers < 1 || workers > 32 {
		return nil, errors.New("workers must be 1-32")
	}
	var paths []string
	for _, root := range roots {
		found, err := walk.Files(root)
		if err != nil {
			return nil, err
		}
		paths = append(paths, found...)
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	workers = min(workers, max(1, len(paths)))
	readers := make([]*ocr.Reader, workers)
	for i := range readers {
		r, err := c.Open(ctx)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		readers[i] = r
	}
	out := make([]evidence.FileEvidence, len(paths))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for _, reader := range readers {
		wg.Go(func() {
			native := tools.Parser{Flag: "--internal-native"}
			defer native.Close()
			for i := range jobs {
				out[i] = textEvidence(ctx, &native, reader, paths[i])
			}
		})
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return out, ctx.Err()
}

func textEvidence(ctx context.Context, native *tools.Parser, r *ocr.Reader, path string) evidence.FileEvidence {
	ev := baseEvidence(path)
	fail := func(message string) evidence.FileEvidence {
		ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceNativeMIME, Message: message})
		return ev
	}
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || utils.CheckPath(path) != nil {
		return fail("unreadable or unsafe input")
	}
	if ctx.Err() != nil {
		return fail("cancelled")
	}
	var partial evidence.PartialEvidence
	if err := native.Call(ctx, 30*time.Second, NativeRequest{path, 2000}, &partial); err != nil {
		fail("analysis failed or timed out")
	} else {
		ev = evidence.Merge(ev, partial)
	}
	readText(ctx, r, &ev)
	return ev
}

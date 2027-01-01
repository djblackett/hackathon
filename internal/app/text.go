package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/contain"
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
	// Listing goes on after a cancel, as the report names what was not read.
	paths, err := inputs(context.WithoutCancel(ctx), roots, nil)
	if err != nil {
		return nil, err
	}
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

// inputs lists every file once, in path order.
func inputs(ctx context.Context, roots []string, tell func(found int)) ([]string, error) {
	var paths []string
	for _, root := range roots {
		found, err := walk.List(ctx, root, func(n int) {
			if tell != nil {
				tell(len(paths) + n)
			}
		})
		if err != nil {
			return nil, err
		}
		paths = append(paths, found...)
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

func textEvidence(ctx context.Context, native *tools.Parser, r *ocr.Reader, path string) evidence.FileEvidence {
	ev, ok := nativeEvidence(ctx, native, path)
	if ok {
		readText(ctx, r, &ev)
	}
	return ev
}

// nativeEvidence returns false for files that must not be opened again.
func nativeEvidence(ctx context.Context, native *tools.Parser, path string) (evidence.FileEvidence, bool) {
	ev := baseEvidence(path)
	fail := func(message string) (evidence.FileEvidence, bool) {
		ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceNativeMIME, Message: message})
		return ev, false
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
	return ev, true
}

// Excerpt returns the beginning of what can be read in a file without
// recognition, as plain text.
func Excerpt(ctx context.Context, path string, limit int) (evidence.FileEvidence, error) {
	if limit < 1 || limit > 1<<20 {
		return evidence.FileEvidence{}, errors.New("an excerpt must have 1 byte to 1 megabyte")
	}
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || utils.CheckPath(path) != nil {
		return evidence.FileEvidence{}, errors.New("the file cannot be read safely")
	}
	p := tools.Parser{Flag: nativeFlag}
	defer p.Close()
	ev := baseEvidence(path)
	var some evidence.PartialEvidence
	if err := p.Call(ctx, 30*time.Second, NativeRequest{path, limit}, &some); err != nil {
		if ctx.Err() != nil {
			return ev, ctx.Err()
		}
		return ev, errors.New("the file could not be read")
	}
	return evidence.Merge(ev, some), nil
}

// ContainedExcerpt accepts only a checksum-bound snapshot and never launches
// an external extractor or a recovery worker.
func ContainedExcerpt(ctx context.Context, path, checksum string, limit int) (evidence.FileEvidence, error) {
	data, err := contain.Read(ctx, contain.Request{Capability: contain.Document, Source: path, SHA256: checksum, TextLimit: limit})
	var part evidence.PartialEvidence
	if err != nil {
		return evidence.FileEvidence{}, err
	}
	if err = json.Unmarshal(data, &part); err != nil {
		return evidence.FileEvidence{}, err
	}
	return evidence.Merge(evidence.FileEvidence{Path: path, Metadata: map[string]string{}}, part), nil
}

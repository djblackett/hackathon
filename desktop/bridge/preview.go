package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/preview"
)

// previewSide is the longest side of a picture for the window.
const previewSide = 1024

// looks makes one preview at a time. A new one ends the one before, as the
// person has moved on.
type looks struct {
	mu   sync.Mutex
	id   string
	stop context.CancelFunc
	turn chan struct{} // holds a value while a preview is made
}

func (l *looks) begin(id string) (context.Context, context.CancelFunc) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop != nil {
		l.stop()
	}
	ctx, stop := context.WithCancel(context.Background())
	l.id, l.stop = id, stop
	return ctx, stop
}

// end stops the preview of a file, or any if id is empty.
func (l *looks) end(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop != nil && (id == "" || id == l.id) {
		l.stop()
	}
}

// look makes one preview. It doesn't hold the lock of the review while it works,
// so a slow file delays nothing else, and closing a review ends it. What it
// refuses is told by no.
func look[T any](r *Review, session int, id string, make func(context.Context, *engine.Catalog) (T, error), no func(why string) T) (_ T, err error) {
	defer Observe()()
	defer caught(&err)
	var none T
	r.mu.RLock()
	if r.catalog == nil || session != r.generation {
		r.mu.RUnlock()
		return none, errStale
	}
	c, dir := r.catalog, r.dir
	ctx, stop := r.looks.begin(id) // before the lock is given up, so Close finds it
	r.mu.RUnlock()
	defer stop()
	select {
	case r.looks.turn <- struct{}{}:
		defer func() { <-r.looks.turn }()
	case <-ctx.Done():
		return none, errStopped
	}
	if ctx.Err() != nil {
		return none, errStopped
	}
	if len(id) > mostID || check(dir) != nil { // a part is read from the report only now
		return none, errStale
	}
	out, err := make(ctx, c)
	var refused engine.Refusal
	switch {
	case ctx.Err() != nil:
		return none, errStopped
	case errors.As(err, &refused):
		return no(refused.Why), nil
	case errors.Is(err, engine.ErrNotFound):
		return none, errors.New("Not in this review.")
	case errors.Is(err, engine.ErrChanged):
		return none, errStale
	case err != nil:
		return no("No preview could be made of this file."), nil
	}
	var n counter
	if json.NewEncoder(&n).Encode(out) != nil || n > mostSent {
		return none, errTooLarge
	}
	return out, nil
}

var errStopped = errors.New("Stopped.")

func noImage(why string) engine.Image {
	return engine.Image{Picture: preview.Picture{Status: preview.None, Why: why}}
}

// Picture opens a picture in a process of its own and returns a small new one.
func (r *Review) Picture(session int, id string) (engine.Image, error) {
	return look(r, session, id, func(ctx context.Context, c *engine.Catalog) (engine.Image, error) {
		return c.Picture(ctx, id, previewSide)
	}, noImage)
}

// Page returns a picture of one page of a PDF, counted from 1.
func (r *Review) Page(session int, id string, page int) (engine.Image, error) {
	return look(r, session, id, func(ctx context.Context, c *engine.Catalog) (engine.Image, error) {
		return c.Page(ctx, id, page, previewSide)
	}, noImage)
}

// Text returns the beginning of the text in a file.
func (r *Review) Text(session int, id string) (engine.Text, error) {
	return look(r, session, id, func(ctx context.Context, c *engine.Catalog) (engine.Text, error) { return c.Text(ctx, id) },
		func(why string) engine.Text { return engine.Text{Status: string(preview.None), Why: why} })
}

// StopPreview ends the preview of a file that is no longer looked at.
func (r *Review) StopPreview(id string) {
	if id != "" {
		r.looks.end(id)
	}
}

// ServiceShutdown is called when the program ends. It waits for a worker to be
// gone. The system would end it as well, with this process.
func (r *Review) ServiceShutdown() error {
	r.Close()
	select {
	case r.looks.turn <- struct{}{}: // none can begin any more
	case <-time.After(3 * time.Second):
	}
	return nil
}

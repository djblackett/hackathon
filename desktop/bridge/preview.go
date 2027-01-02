package bridge

//lint:file-ignore ST1005 a person reads these errors in the window

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/preview"
)

// The longest sides of a picture for the window, and of one among many.
const (
	previewSide   = 1024
	thumbnailSide = 192
)

// looks makes one preview at a time. A new one ends the one before, as the
// person has moved on. The page numbers its questions, because calls can
// overtake each other: an older one never ends a newer one.
type looks struct {
	mu   sync.Mutex
	last int // the highest number that was begun or stopped
	stop context.CancelFunc
	turn chan struct{} // holds a value while a preview is made
}

func (l *looks) begin(number int) (context.Context, context.CancelFunc, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if number <= l.last {
		return nil, nil, false
	}
	l.halt()
	ctx, stop := context.WithCancel(context.Background())
	l.last, l.stop = number, stop
	return ctx, stop, true
}

func (l *looks) halt() {
	if l.stop != nil {
		l.stop()
		l.stop = nil
	}
}

// end stops this preview, also if it has not begun yet.
func (l *looks) end(number int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if number >= l.last {
		l.last = number
		l.halt()
	}
}

// reset stops any. The next page or review counts from the start again.
func (l *looks) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last = 0
	l.halt()
}

// look makes one preview. It doesn't hold the lock of the review while it works,
// so a slow file delays nothing else, and closing a review ends it. What it
// refuses is told by no.
func look[T any](r *Review, session, number int, id string, make func(context.Context, *engine.Catalog) (T, error), no func(why string) T) (_ T, err error) {
	defer Observe()()
	defer caught(&err)
	var none T
	r.mu.RLock()
	if r.catalog == nil || session != r.generation {
		r.mu.RUnlock()
		return none, errStale
	}
	c, dir := r.catalog, r.dir
	ctx, stop, ok := r.looks.begin(number) // before the lock is given up, so Close finds it
	r.mu.RUnlock()
	if !ok {
		return none, errStopped
	}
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
// Number has to be higher than that of every preview before.
func (r *Review) Picture(session, number int, id string) (engine.Image, error) {
	return look(r, session, number, id, func(ctx context.Context, c *engine.Catalog) (engine.Image, error) {
		return c.Picture(ctx, id, previewSide)
	}, noImage)
}

// Thumbnail is Picture for a list of pictures. It takes the same way with the
// same refusals, and only one is made at a time. The page asks for the next one
// when it has an answer, and only after a person asked to see them.
func (r *Review) Thumbnail(session, number int, id string) (engine.Image, error) {
	return look(r, session, number, id, func(ctx context.Context, c *engine.Catalog) (engine.Image, error) {
		return c.Picture(ctx, id, thumbnailSide)
	}, noImage)
}

// Page returns a picture of one page of a PDF, counted from 1.
func (r *Review) Page(session, number int, id string, page int) (engine.Image, error) {
	return look(r, session, number, id, func(ctx context.Context, c *engine.Catalog) (engine.Image, error) {
		return c.Page(ctx, id, page, previewSide)
	}, noImage)
}

// Text returns the beginning of the text in a file.
func (r *Review) Text(session, number int, id string) (engine.Text, error) {
	return look(r, session, number, id, func(ctx context.Context, c *engine.Catalog) (engine.Text, error) { return c.Text(ctx, id) },
		func(why string) engine.Text { return engine.Text{Status: string(preview.None), Why: why} })
}

// Containment says whether the system restricts the process that a preview is
// made in. It starts one without a file, so a fault shows before any is opened.
func (r *Review) Containment() engine.Restrictions {
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	return engine.Containment(ctx)
}

// StopPreview ends the preview with this number, as nobody looks at it any more.
func (r *Review) StopPreview(number int) { r.looks.end(number) }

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

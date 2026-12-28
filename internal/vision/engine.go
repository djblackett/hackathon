package vision

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

// Engine owns the program that runs the model. Any number of goroutines may
// call Embed. Requests that arrive while a batch is running form the next one,
// so batches grow with the load and a lone picture never waits.
type Engine struct {
	parser  tools.Parser
	size    int // bytes of one raster
	batch   int
	load    time.Duration
	timeout time.Duration // for one batch

	ask  chan query
	stop chan struct{}
	done sync.WaitGroup

	mu      sync.Mutex
	runtime string
	device  string
	note    string
	Batches int // for reports
}

type query struct {
	ctx    context.Context
	pixels []byte
	back   chan reply
}

type reply struct {
	vector []float32
	err    error
}

// message and answer are the protocol of workers/vision.
type message struct {
	Pictures [][]byte `json:"pictures"`
}

type answer struct {
	Runtime string   `json:"runtime"`
	Device  string   `json:"device"`
	Note    string   `json:"note"`
	Error   string   `json:"error"`
	Vectors [][]byte `json:"vectors"`
	Millis  float64  `json:"millis"`
}

// startEngine loads the model, so that a broken installation is reported once
// and before any work.
func startEngine(ctx context.Context, command []string, size, batch int, load, timeout time.Duration) (*Engine, error) {
	e := &Engine{parser: tools.Parser{Command: command}, size: size, batch: batch, load: load, timeout: timeout, ask: make(chan query), stop: make(chan struct{})}
	if err := e.open(ctx); err != nil {
		e.parser.Close()
		return nil, err
	}
	e.done.Go(e.serve)
	return e, nil
}

func (e *Engine) open(ctx context.Context) error {
	var a answer
	if err := e.parser.Call(ctx, e.load, message{Pictures: [][]byte{}}, &a); err != nil {
		return fmt.Errorf("the vision worker did not start: %w", err)
	}
	if a.Error != "" {
		return fmt.Errorf("the vision worker cannot run the model: %s", tidy(a.Error))
	}
	e.learn(a)
	return nil
}

func (e *Engine) learn(a answer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.runtime, e.device, e.note = tidy(a.Runtime), tidy(a.Device), tidy(a.Note)
}

// Status reports the runtime version, the device in use and why it is not the
// requested one.
func (e *Engine) Status() (runtime, device, note string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runtime, e.device, e.note
}

// tidy bounds text from another program.
func tidy(s string) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	return s[:min(len(s), 300)]
}

func (e *Engine) Close() {
	close(e.stop)
	e.done.Wait()
	e.parser.Close()
}

// Embed waits for the vector of one raster.
func (e *Engine) Embed(ctx context.Context, pixels []byte) ([]float32, error) {
	if len(pixels) != e.size {
		return nil, errors.New("the raster has the wrong size")
	}
	q := query{ctx, pixels, make(chan reply, 1)}
	select {
	case e.ask <- q:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.stop:
		return nil, errors.New("the engine is closed")
	}
	select {
	case r := <-q.back:
		return r.vector, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (e *Engine) serve() {
	var broken error
	for {
		var waiting []query
		select {
		case <-e.stop:
			return
		case q := <-e.ask:
			waiting = append(waiting, q)
		}
	more:
		for len(waiting) < e.batch {
			select {
			case q := <-e.ask:
				waiting = append(waiting, q)
			default:
				break more
			}
		}
		var live []query
		for _, q := range waiting {
			if q.ctx.Err() == nil {
				live = append(live, q)
			}
		}
		if len(live) == 0 {
			continue
		}
		var vectors [][]float32
		if broken == nil {
			vectors, broken = e.run(live)
		}
		for i, q := range live {
			if broken != nil {
				q.back <- reply{err: broken}
			} else {
				q.back <- reply{vector: vectors[i]}
			}
		}
	}
}

// run restarts a crashed or stuck worker once. A second failure in a row ends
// recognition for this run, because every restart loads the model again.
func (e *Engine) run(live []query) ([][]float32, error) {
	var m message
	for _, q := range live {
		m.Pictures = append(m.Pictures, q.pixels)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-e.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	var err error
	for try := range 2 {
		if try > 0 {
			if err = e.open(ctx); err != nil {
				break
			}
		}
		var a answer
		if err = e.parser.Call(ctx, e.timeout, m, &a); err != nil {
			continue
		}
		if a.Error != "" {
			err = errors.New(tidy(a.Error))
			e.parser.Close()
			continue
		}
		e.learn(a)
		var out [][]float32
		if out, err = decodeVectors(a.Vectors, len(live)); err != nil {
			e.parser.Close()
			continue
		}
		e.mu.Lock()
		e.Batches++
		e.mu.Unlock()
		return out, nil
	}
	return nil, fmt.Errorf("the vision worker failed twice: %w", err)
}

func decodeVectors(raw [][]byte, want int) ([][]float32, error) {
	if len(raw) != want {
		return nil, errors.New("the worker returned the wrong number of vectors")
	}
	out := make([][]float32, want)
	for i, b := range raw {
		if len(b) == 0 || len(b)%4 != 0 {
			return nil, errors.New("the worker returned a malformed vector")
		}
		v := make([]float32, len(b)/4)
		for k := range v {
			v[k] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*k:]))
		}
		out[i] = v
	}
	return out, nil
}

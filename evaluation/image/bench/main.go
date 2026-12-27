// Benchmark entry points for the Go side of the M4a comparison. The Rust twin
// is evaluation/image/rust/src/main.rs. evaluation/image/bench.py drives both.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
	"golang.org/x/image/draw"
)

const side = 1024

var sink any // keeps results alive so that no work is optimised away

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func number(i int) int {
	n, err := strconv.Atoi(os.Args[i])
	check(err)
	return n
}

// median of n runs in nanoseconds, after one unmeasured run.
func median(n int, f func() any) int64 {
	sink = f()
	t := make([]int64, n)
	for i := range t {
		start := time.Now()
		sink = f()
		t[i] = time.Since(start).Nanoseconds()
	}
	slices.Sort(t)
	return t[n/2]
}

func analyse(b []byte) (*evidence.PixelMeasurements, error) {
	a := imaging.Analyze(context.Background(), b, imaging.Defaults)
	if a.Status != evidence.ImageDecoded {
		return nil, errors.New(string(a.Status) + " " + a.Problem)
	}
	return a.Observed.Pixels, nil
}

// pixels skips metadata, categories and recovery, as the Rust twin does.
func pixels(b []byte) (*evidence.PixelMeasurements, error) {
	m, err := imaging.Decode(b, imaging.Defaults)
	if err != nil {
		return nil, err
	}
	return imaging.Measure(m, side), nil
}

func readRaw(path string) *image.NRGBA {
	b, err := os.ReadFile(path)
	check(err)
	w, h := int(binary.LittleEndian.Uint32(b)), int(binary.LittleEndian.Uint32(b[4:]))
	return &image.NRGBA{Pix: b[8:], Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
}

func stages(n int, paths []string) {
	enc := json.NewEncoder(os.Stdout)
	for _, path := range paths {
		m := readRaw(path)
		r := pixel.Reduce(m, side)
		l := pixel.Luma(r.RGB)
		full := pixel.Reduce(m, 1<<30).RGB
		ns := map[string]int64{
			"resize_1024":      median(n, func() any { return pixel.Reduce(m, side) }),
			"thumbnail_256":    median(n, func() any { return pixel.Reduce(m, 256) }),
			"grayscale_full":   median(n, func() any { return pixel.Luma(full) }),
			"luma_histogram":   median(n, func() any { return pixel.Histogram(l) }),
			"colour_histogram": median(n, func() any { return pixel.Colours(r.RGB) }),
			"dominant_colours": median(n, func() any { return pixel.Dominant(pixel.Colours(r.RGB), 5) }),
			"phash":            median(n, func() any { return pixel.PHash(l, r.W, r.H) }),
			"edges":            median(n, func() any { return pixel.Edges(l, r.W, r.H) }),
			"blur":             median(n, func() any { return pixel.Sharpness(l, r.W, r.H) }),
			"text_tiles":       median(n, func() any { return pixel.Text(l, r.W, r.H) }),
			"combined":         median(n, func() any { return imaging.Measure(m, side) }),
		}
		check(enc.Encode(map[string]any{"path": path, "ns": ns, "result": imaging.Measure(m, side)}))
	}
}

func decoding(n int, paths []string) {
	enc := json.NewEncoder(os.Stdout)
	for _, path := range paths {
		b, err := os.ReadFile(path)
		check(err)
		m, err := imaging.Decode(b, imaging.Defaults)
		if err != nil {
			check(enc.Encode(map[string]any{"path": path, "error": true}))
			continue
		}
		// x/image/draw is the usual resizer. Its fastest scaler that still
		// averages, rather than skips, source pixels is BiLinear.
		s := pixel.Reduce(m, side)
		ns := map[string]int64{
			"decode":      median(n, func() any { m, _ := imaging.Decode(b, imaging.Defaults); return m }),
			"analyse":     median(n, func() any { p, _ := pixels(b); return p }),
			"full_report": median(n, func() any { p, _ := analyse(b); return p }),
			"resize_same": median(n, func() any { return pixel.Reduce(m, side) }),
			"resize_draw": median(n, func() any {
				dst := image.NewRGBA(image.Rect(0, 0, s.W, s.H))
				draw.BiLinear.Scale(dst, dst.Rect, m, m.Bounds(), draw.Src, nil)
				return dst
			}),
		}
		check(enc.Encode(map[string]any{"path": path, "ns": ns, "result": imaging.Measure(m, side)}))
	}
}

func batch(jobs, count int, memory, full bool) {
	runtime.GOMAXPROCS(jobs)
	var paths []string
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		paths = append(paths, in.Text())
	}
	var loaded [][]byte
	if memory {
		for _, p := range paths {
			b, _ := os.ReadFile(p)
			loaded = append(loaded, b)
		}
	}
	work := pixels
	if full {
		work = analyse
	}
	took := make([]float64, count)
	var next, failed atomic.Int64
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	var wg sync.WaitGroup
	for range jobs {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= count {
					return
				}
				t := time.Now()
				var b []byte
				if memory {
					b = loaded[i%len(paths)]
				} else {
					b, _ = os.ReadFile(paths[i%len(paths)])
				}
				if _, err := work(b); err != nil {
					failed.Add(1)
				}
				took[i] = float64(time.Since(t).Nanoseconds()) / 1e3
			}
		})
	}
	wg.Wait()
	wall := time.Since(start).Seconds()
	runtime.ReadMemStats(&after)
	first := took[0]
	slices.Sort(took)
	check(json.NewEncoder(os.Stdout).Encode(map[string]any{
		"images": count, "errors": failed.Load(), "wall_s": wall, "median_us": took[count/2], "p95_us": took[min(count*95/100, count-1)], "max_us": took[count-1],
		"allocs": after.Mallocs - before.Mallocs, "alloc_bytes": after.TotalAlloc - before.TotalAlloc, "gc_cycles": after.NumGC - before.NumGC, "first_us": first,
	}))
}

func answer(path string) any {
	b, err := os.ReadFile(path)
	if err == nil {
		var p *evidence.PixelMeasurements
		if p, err = pixels(b); err == nil {
			return map[string]any{"path": path, "pixels": p}
		}
	}
	return map[string]any{"path": path, "error": err.Error()}
}

func serve(jobs int) {
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var paths []string
		if in.Decode(&paths) != nil {
			return
		}
		results := make([]any, len(paths))
		var next atomic.Int64
		var wg sync.WaitGroup
		for range min(jobs, len(paths)) {
			wg.Go(func() {
				for i := int(next.Add(1)) - 1; i < len(paths); i = int(next.Add(1)) - 1 {
					results[i] = answer(paths[i])
				}
			})
		}
		wg.Wait()
		check(out.Encode(results))
	}
}

// raw writes decoded pixels so that both languages start from the same bytes.
func raw(in, out string) {
	b, err := os.ReadFile(in)
	check(err)
	m, err := imaging.Decode(b, imaging.Defaults)
	check(err)
	r := m.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(n, n.Rect, m, r.Min, draw.Src)
	var buf bytes.Buffer
	buf.Write(binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, uint32(r.Dx())), uint32(r.Dy())))
	buf.Write(n.Pix)
	check(os.WriteFile(out, buf.Bytes(), 0600))
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: bench noop|analyze|stages|decode|batch|serve|raw ...")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "noop":
	case "analyze":
		for _, p := range os.Args[2:] {
			check(json.NewEncoder(os.Stdout).Encode(answer(p)))
		}
	case "stages":
		stages(number(2), os.Args[3:])
	case "decode":
		decoding(number(2), os.Args[3:])
	case "batch": // JOBS COUNT disk|memory pixels|full, with paths on standard input
		batch(number(2), number(3), os.Args[4] == "memory", os.Args[5] == "full")
	case "serve":
		serve(number(2))
	case "raw":
		raw(os.Args[2], os.Args[3])
	default:
		check(errors.New("unknown mode"))
	}
}

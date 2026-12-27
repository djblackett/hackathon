// Measures what it costs a Go parent to reach a Rust analyser.
//
//	go run ./evaluation/image/interop RUST GO N FILE...
//
// RUST and GO are the two benchmark binaries. Build with -tags rustffi and
// cgo enabled to add the in-process library. Every path returns the same JSON.
package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"golang.org/x/image/draw"
)

type result struct {
	Path   string                      `json:"path"`
	Error  string                      `json:"error"`
	Pixels *evidence.PixelMeasurements `json:"pixels"`
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func timed(n int, f func()) map[string]float64 {
	t := make([]float64, n)
	for i := range t {
		start := time.Now()
		f()
		t[i] = float64(time.Since(start).Nanoseconds()) / 1e3
	}
	slices.Sort(t)
	return map[string]float64{"median_us": t[n/2], "p95_us": t[n*95/100]}
}

type worker struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	enc *json.Encoder
	dec *json.Decoder
	out *bufio.Reader
}

func start(args ...string) *worker {
	w := &worker{cmd: exec.Command(args[0], args[1:]...)}
	in, err := w.cmd.StdinPipe()
	check(err)
	out, err := w.cmd.StdoutPipe()
	check(err)
	check(w.cmd.Start())
	w.in, w.out = in, bufio.NewReader(out)
	w.enc, w.dec = json.NewEncoder(in), json.NewDecoder(w.out)
	return w
}

func (w *worker) call(paths []string) []result {
	var r []result
	check(w.enc.Encode(paths))
	check(w.dec.Decode(&r))
	if len(r) != len(paths) {
		check(fmt.Errorf("%d results for %d paths", len(r), len(paths)))
	}
	return r
}

func (w *worker) stop() {
	w.in.Close()
	check(w.cmd.Wait())
}

func inProcess(path string) *evidence.PixelMeasurements {
	b, err := os.ReadFile(path)
	check(err)
	m, err := imaging.Decode(b, imaging.Defaults)
	check(err)
	return imaging.Measure(m, 1024)
}

func main() {
	rust, golang := os.Args[1], os.Args[2]
	n, err := strconv.Atoi(os.Args[3])
	check(err)
	files := os.Args[4:]
	report := map[string]any{}

	report["process start and exit"] = map[string]any{
		"rust": timed(n, func() { check(exec.Command(rust, "noop").Run()) }),
		"go":   timed(n, func() { check(exec.Command(golang, "noop").Run()) }),
	}
	// An empty batch exercises serialisation, two pipe hops and scheduling.
	for name, bin := range map[string]string{"rust": rust, "go": golang} {
		w := start(bin, "serve", "1")
		w.call([]string{})
		report["empty round trip, "+name+" worker"] = timed(20*n, func() { w.call([]string{}) })
		w.stop()
	}
	one := map[string]any{}
	for _, path := range files {
		rows := map[string]any{}
		rows["go in process"] = timed(n, func() { inProcess(path) })
		rows["rust, new process per file"] = timed(n, func() {
			out, err := exec.Command(rust, "analyze", path).Output()
			check(err)
			var r result
			check(json.Unmarshal(out, &r))
		})
		for name, bin := range map[string]string{"rust": rust, "go": golang} {
			w := start(bin, "serve", "1")
			w.call([]string{path})
			rows[name+" persistent worker"] = timed(n, func() { w.call([]string{path}) })
			w.stop()
		}
		// Decode in Go, then copy the pixels to Rust.
		b, err := os.ReadFile(path)
		check(err)
		m, err := imaging.Decode(b, imaging.Defaults)
		check(err)
		pix := image.NewNRGBA(image.Rect(0, 0, m.Bounds().Dx(), m.Bounds().Dy()))
		draw.Draw(pix, pix.Rect, m, m.Bounds().Min, draw.Src)
		head := binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, uint32(pix.Rect.Dx())), uint32(pix.Rect.Dy()))
		w := start(rust, "serve-pixels")
		send := func() {
			_, err := w.in.Write(head)
			check(err)
			_, err = w.in.Write(pix.Pix)
			check(err)
			var p evidence.PixelMeasurements
			check(w.dec.Decode(&p))
		}
		send()
		rows["pixels only: copied to rust worker"] = timed(n, send)
		w.stop()
		rows["pixels only: go in process"] = timed(n, func() { imaging.Measure(pix, 1024) })
		native(rows, n, path, pix)
		one[path] = rows
	}
	report["single file"] = one

	batches := map[string]any{}
	for _, size := range []int{1, 10, 100} {
		paths := make([]string, size)
		for i := range paths {
			paths[i] = files[0]
		}
		w := start(rust, "serve", "1")
		w.call(paths)
		t := timed(max(3, n*2/size), func() { w.call(paths) })
		w.stop()
		batches[strconv.Itoa(size)] = t["median_us"] / float64(size)
	}
	report["per-file cost of first file by request size, us"] = batches
	nativeNoop(report, n)
	check(json.NewEncoder(os.Stdout).Encode(report))
}

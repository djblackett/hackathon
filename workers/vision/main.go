// Command vision-worker turns pictures into feature vectors with a local ONNX
// model. "recovername vision" starts it once and keeps it running.
//
// It reads one JSON object per line and answers with one:
//
//	{"pictures":["<base64, 3*side*side RGB bytes>", ...]}
//	{"runtime":"1.32.0","device":"cuda","vectors":["<base64 float32>", ...]}
//
// An empty list loads the model and reports the device. It never sees a file
// name, never parses a picture format, and opens no network connection.
package main

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"time"
)

const maxBatch = 256

type request struct {
	Pictures [][]byte `json:"pictures"`
}

type answer struct {
	Runtime string   `json:"runtime,omitempty"`
	Device  string   `json:"device,omitempty"`
	Note    string   `json:"note,omitempty"` // why the device is not the requested one
	Error   string   `json:"error,omitempty"`
	Vectors []string `json:"vectors,omitempty"`
	Millis  float64  `json:"millis"` // inside the model
}

type config struct {
	library, model, output, device, cuda string
	side, threads                        int
	mean, deviation                      float64
	memory                               int64
}

type worker struct {
	config
	o      *ort
	s      *session
	device string
	note   string
}

func (w *worker) load() (err error) {
	if w.s != nil {
		return nil
	}
	if w.o == nil {
		if w.cuda != "" && w.config.device != "cpu" {
			preload(w.cuda)
		}
		if w.o, err = openRuntime(w.library); err != nil {
			return err
		}
	}
	if w.config.device != "cpu" && w.note == "" {
		w.s, err = w.o.open(w.model, w.output, w.threads, true, w.memory)
		if err == nil {
			w.device = "cuda"
			return nil
		}
		if w.config.device == "cuda" {
			return fmt.Errorf("the GPU cannot be used: %w", err)
		}
		w.note = "the GPU cannot be used"
		fmt.Fprintln(os.Stderr, w.note+":", err)
	}
	w.device = "cpu"
	w.s, err = w.o.open(w.model, w.output, w.threads, false, 0)
	return err
}

// embed halves a batch that does not fit into video memory. If one picture
// does not fit either, it continues on the CPU, unless a GPU was demanded.
func (w *worker) embed(pictures [][]byte) ([][]float32, error) {
	area := w.side * w.side
	pixels := make([]float32, 3*area*len(pictures))
	for i, p := range pictures {
		for c := range 3 {
			plane := pixels[(3*i+c)*area:][:area]
			for j := range plane {
				plane[j] = float32((float64(p[3*j+c])/255 - w.mean) / w.deviation)
			}
		}
	}
	out, err := w.s.run(pixels, w.side)
	switch {
	case err == nil || w.device == "cpu":
		return out, err
	case len(pictures) > 1:
		half := len(pictures) / 2
		a, err := w.embed(pictures[:half])
		if err != nil {
			return nil, err
		}
		b, err := w.embed(pictures[half:])
		return append(a, b...), err
	case w.config.device == "cuda":
		return nil, err
	}
	fmt.Fprintln(os.Stderr, "falling back to the CPU:", err)
	w.s.close()
	w.s, w.note = nil, "the GPU failed or ran out of memory"
	if err := w.load(); err != nil {
		return nil, err
	}
	return w.s.run(pixels, w.side)
}

func (w *worker) answer(r request) (a answer) {
	fail := func(err error) answer {
		fmt.Fprintln(os.Stderr, err)
		return answer{Error: err.Error(), Device: w.device, Note: w.note}
	}
	if len(r.Pictures) > maxBatch {
		return fail(errors.New("too many pictures in one request"))
	}
	for _, p := range r.Pictures {
		if len(p) != 3*w.side*w.side {
			return fail(errors.New("a picture has the wrong size"))
		}
	}
	if err := w.load(); err != nil {
		return fail(err)
	}
	if len(r.Pictures) > 0 {
		start := time.Now()
		vectors, err := w.embed(r.Pictures)
		if err != nil {
			return fail(err)
		}
		a.Millis = float64(time.Since(start).Microseconds()) / 1000
		for _, v := range vectors {
			b := make([]byte, 0, 4*len(v))
			for _, x := range v {
				b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
			}
			a.Vectors = append(a.Vectors, base64.StdEncoding.EncodeToString(b))
		}
	}
	a.Runtime, a.Device, a.Note = w.o.version, w.device, w.note
	return a
}

func (w *worker) serve(in io.Reader, out io.Writer) error {
	dec, enc := json.NewDecoder(in), json.NewEncoder(out)
	for {
		var r request
		if err := dec.Decode(&r); err == io.EOF {
			return nil
		} else if err != nil {
			return errors.New("malformed request")
		}
		if err := enc.Encode(w.answer(r)); err != nil {
			return err
		}
	}
}

func main() {
	var c config
	flag.StringVar(&c.library, "library", "", "ONNX Runtime shared library")
	flag.StringVar(&c.model, "model", "", "image model in ONNX format")
	flag.StringVar(&c.output, "output", "pooler_output", "name of the output that holds one vector per picture")
	flag.StringVar(&c.device, "device", "cpu", "cpu, cuda, or auto to prefer the GPU and fall back")
	flag.StringVar(&c.cuda, "cuda-libraries", "", "folder with CUDA and cuDNN libraries, when the system does not provide them")
	flag.IntVar(&c.side, "side", 224, "width and height of every picture")
	flag.IntVar(&c.threads, "threads", 0, "CPU threads, 0 for one per core")
	flag.Float64Var(&c.mean, "mean", .5, "subtracted from pixels between 0 and 1")
	flag.Float64Var(&c.deviation, "deviation", .5, "divides the result")
	flag.Int64Var(&c.memory, "gpu-memory", 0, "video memory limit in bytes, 0 for none")
	flag.Parse()
	if c.library == "" || c.model == "" || c.side < 16 || c.side > 1024 || c.threads < 0 || c.deviation <= 0 || c.device != "cpu" && c.device != "cuda" && c.device != "auto" {
		flag.Usage()
		os.Exit(2)
	}
	if err := (&worker{config: c}).serve(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

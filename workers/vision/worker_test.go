package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

func ask(t *testing.T, w *worker, lines ...string) []answer {
	t.Helper()
	var out bytes.Buffer
	if err := w.serve(strings.NewReader(strings.Join(lines, "\n")), &out); err != nil {
		t.Fatal(err)
	}
	var got []answer
	for d := json.NewDecoder(&out); d.More(); {
		var a answer
		if err := d.Decode(&a); err != nil {
			t.Fatal(err)
		}
		got = append(got, a)
	}
	return got
}

func TestProblemsAreAnswers(t *testing.T) {
	w := &worker{config: config{library: "/nowhere/libonnxruntime.so", model: "none.onnx", device: "auto", side: 16, deviation: 1}}
	got := ask(t, w, `{"pictures":[]}`, `{"pictures":["AAAA"]}`, `{"pictures":["`+strings.Repeat(`AA==","`, maxBatch)+`AA=="]}`)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	for i, want := range []string{"cannot load the ONNX Runtime library", "wrong size", "too many"} {
		if !strings.Contains(got[i].Error, want) || got[i].Vectors != nil {
			t.Errorf("%d: %+v", i, got[i])
		}
	}
	if err := w.serve(strings.NewReader("{"), &bytes.Buffer{}); err == nil {
		t.Error("accepted a malformed request")
	}
}

func TestHalfPrecision(t *testing.T) {
	for _, f := range []float32{0, 1, -1, .5, 65504, -2.25, 6.103515625e-05} {
		if got := fromHalf(toHalf(f)); got != f {
			t.Errorf("%g became %g", f, got)
		}
	}
	for f := float32(-1); f <= 1; f += .0137 {
		if got := fromHalf(toHalf(f)); math.Abs(float64(got-f)) > .0005 {
			t.Errorf("%g became %g", f, got)
		}
	}
}

// TestRealModel needs WORKER_LIBRARY and WORKER_MODEL (256 pixels a side).
func TestRealModel(t *testing.T) {
	library, model := os.Getenv("WORKER_LIBRARY"), os.Getenv("WORKER_MODEL")
	if library == "" || model == "" {
		t.Skip("WORKER_LIBRARY and WORKER_MODEL are not set")
	}
	w := &worker{config: config{library: library, model: model, output: "pooler_output", device: "auto", side: 256, mean: .5, deviation: .5}}
	a, b := bytes.Repeat([]byte{200, 30, 30}, 256*256), bytes.Repeat([]byte{20, 30, 220}, 256*256)
	line := func(p ...[]byte) string {
		raw, _ := json.Marshal(request{p})
		return string(raw)
	}
	got := ask(t, w, line(a, b), line(a))
	if got[0].Error != "" || len(got[0].Vectors) != 2 || len(got[1].Vectors) != 1 || got[0].Vectors[0] == got[0].Vectors[1] {
		t.Fatalf("%.300v", got)
	}
	if raw, err := base64.StdEncoding.DecodeString(got[0].Vectors[0]); err != nil || len(raw) != 4*768 {
		t.Errorf("%d bytes, %v", len(raw), err)
	}
	t.Logf("%s on %s %s", got[0].Runtime, got[0].Device, got[0].Note)
	w.model, w.s = model+".missing", nil
	if got := ask(t, w, line()); got[0].Error == "" {
		t.Error("loaded a missing model")
	}
}

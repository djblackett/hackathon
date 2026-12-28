package vision

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
)

func TestMain(m *testing.M) {
	WorkerMain()
	if len(os.Args) == 4 && os.Args[1] == "--fake-vision" {
		fakeWorker(os.Args[2], os.Args[3])
	}
	os.Exit(m.Run())
}

type goldenCase struct {
	Like        map[string]float64
	Description string
	Grade       evidence.VisualGrade
	Scores      map[string]float64
	Vector      []byte
}

func goldens() (out []goldenCase, err error) {
	raw, err := os.ReadFile("testdata/golden.json")
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}

func floats(b []byte) []float32 {
	v := make([]float32, len(b))
	for i, x := range b {
		v[i] = float32(int8(x))
	}
	return v
}

// fakeWorker answers like workers/vision without a model. A picture's first
// byte picks the vector: a concept's own, or a golden one in that mode. The log
// counts starts and batches.
func fakeWorker(mode, log string) {
	note := func(s string) {
		f, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			os.Exit(9)
		}
		fmt.Fprintln(f, s)
		f.Close()
	}
	past, _ := os.ReadFile(log)
	first := len(past) == 0
	note("start")
	p, err := loadPack()
	if err != nil {
		os.Exit(9)
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var m message
		if in.Decode(&m) != nil {
			os.Exit(0)
		}
		if len(m.Pictures) == 0 {
			if mode == "refuse" {
				_ = out.Encode(map[string]string{"error": "no\n such  library"})
				continue
			}
			_ = out.Encode(map[string]string{"runtime": "9", "device": "cpu"})
			continue
		}
		note(fmt.Sprint("batch ", len(m.Pictures)))
		switch {
		case mode == "crash", mode == "crash once" && first:
			os.Exit(1)
		case mode == "hang":
			time.Sleep(time.Hour)
		case mode == "garbage":
			fmt.Println("not json")
			continue
		case mode == "short":
			_ = out.Encode(map[string]any{"vectors": []string{}})
			continue
		case mode == "slow":
			time.Sleep(20 * time.Millisecond)
		}
		var vectors []string
		for _, pixels := range m.Pictures {
			v := make([]byte, 0, 4*p.Dimension)
			from := p.unit[pixels[0]]
			if mode == "golden" {
				g, _ := goldens()
				from = floats(g[pixels[0]].Vector)
			}
			for _, x := range from {
				if mode == "nan" {
					x = float32(math.NaN())
				}
				v = binary.LittleEndian.AppendUint32(v, math.Float32bits(x))
			}
			vectors = append(vectors, base64.StdEncoding.EncodeToString(v))
		}
		_ = out.Encode(map[string]any{"runtime": "9", "device": "cpu", "vectors": vectors})
	}
}

func fake(t *testing.T, mode string) (Config, func() []string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "log")
	return Config{Command: []string{exe, "--fake-vision", mode, log}, Timeout: 10 * time.Second}, func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

func open(t *testing.T, c Config) *Model {
	t.Helper()
	m, err := c.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func at(t *testing.T, p *pack, id string) int {
	t.Helper()
	i := slices.IndexFunc(p.Concepts, func(c concept) bool { return c.ID == id })
	if i < 0 {
		t.Fatalf("no concept %q", id)
	}
	return i
}

func TestPackMatchesVocabulary(t *testing.T) {
	p, err := loadPack()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("vocabulary.json")
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != p.VocabularySHA {
		t.Fatal("vocabulary.json changed; rebuild pack.json with evaluation/vision/pack.py")
	}
	for i, c := range p.Concepts {
		if facetKind[c.Facet] == "" || c.Name != strings.Join(strings.Fields(c.Name), " ") || c.Name == "" {
			t.Errorf("%+v", c)
		}
		if c.above[0] != i || !slices.Contains(c.below, i) || slices.Contains(c.rival, i) {
			t.Errorf("%s: relations are wrong", c.ID)
		}
	}
	for _, f := range p.Files {
		if !strings.HasPrefix(f.URL, "https://") || strings.Contains(f.URL, "/main/") || len(f.SHA256) != 64 || f.Bytes < 1<<20 || filepath.Base(f.Name) != f.Name {
			t.Errorf("%+v", f)
		}
	}
	for _, broken := range []string{
		`{}`, `{"unknown":1}`, `{"side":8,"dimension":1,"vectors":"AQE=","background":[0,0],"concepts":[{"id":"a","facet":"scene"},{"id":"a","facet":"scene"}]}`,
		`{"side":8,"dimension":1,"vectors":"AQE=","background":[0,0],"concepts":[{"id":"a","facet":"scene","in":"b"},{"id":"b","facet":"scene","in":"a"}]}`,
		`{"side":8,"dimension":1,"vectors":"AA==","background":[0],"concepts":[{"id":"a","facet":"scene"}]}`,
	} {
		if _, err := parsePack([]byte(broken)); err == nil {
			t.Errorf("accepted %s", broken)
		}
	}
}

// The answers come from evaluation/vision/decide.py, on which every reported
// figure depends.
func TestDecisionsMatchTheEvaluatedOnes(t *testing.T) {
	p, _ := loadPack()
	golden, err := goldens()
	if err != nil || len(golden) < 5 {
		t.Fatal(err, len(golden))
	}
	for _, g := range golden {
		v := floats(g.Vector)
		scores, err := p.score(v)
		if err != nil {
			t.Fatal(err)
		}
		for id, want := range g.Scores {
			if got := scores[at(t, p, id)]; math.Abs(got-want) > .002 {
				t.Errorf("%v: %s scores %.4f, want %.4f", g.Like, id, got, want)
			}
		}
		var out evidence.Visual
		p.judge(scores, &out)
		if out.Description != g.Description || out.Grade != g.Grade {
			t.Errorf("%v: %q (%s), want %q (%s)", g.Like, out.Description, out.Grade, g.Description, g.Grade)
		}
	}
}

func TestBroaderConceptsNeverScoreLower(t *testing.T) {
	p, _ := loadPack()
	r := rand.New(rand.NewSource(1))
	for range 50 {
		v := make([]float32, p.Dimension)
		for i := range v {
			v[i] = float32(r.NormFloat64())
		}
		for k, x := range p.unit[r.Intn(len(p.unit))] {
			v[k] += 40 * x
		}
		scores, err := p.score(v)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range p.Concepts {
			for _, a := range c.above {
				if scores[a] < scores[i] {
					t.Fatalf("%s %.3f is below %s %.3f", p.Concepts[a].ID, scores[a], c.ID, scores[i])
				}
			}
		}
	}
	for name, v := range map[string][]float32{"short": make([]float32, 3), "zero": make([]float32, p.Dimension), "nan": slices.Repeat([]float32{float32(math.NaN())}, p.Dimension), "infinite": slices.Repeat([]float32{float32(math.Inf(1))}, p.Dimension)} {
		if _, err := p.score(v); err == nil {
			t.Errorf("%s vector was scored", name)
		}
	}
}

func TestDescriptions(t *testing.T) {
	p, _ := loadPack()
	for _, c := range []struct {
		name   string
		scores map[string]float64
		want   string
		grade  evidence.VisualGrade
	}{
		{"two kinds", map[string]float64{"photo": .9, "cat": .95, "library": .85}, "cat library", evidence.VisualDescriptive},
		{"nothing convincing", map[string]float64{"photo": .9, "cat": .79, "library": .7}, "", ""},
		{"falls back to the broader label", map[string]float64{"photo": .9, "tulip": .6, "flower": .85, "plant": .9}, "flower", evidence.VisualGeneric},
		{"charts show no places", map[string]float64{"chart": .95, "photo": .1, "skyline": .9}, "chart", evidence.VisualGeneric},
		{"a doubtful medium keeps the content", map[string]float64{"logo": .7, "photo": .65, "cat": .9}, "cat", evidence.VisualGeneric},
		{"no repeated words", map[string]float64{"photo": .9, "swimming": .9, "swimming-pool": .9}, "swimming pool", evidence.VisualGeneric},
		{"broad words only alone", map[string]float64{"photo": .9, "cat": .9, "indoor": .9}, "cat", evidence.VisualGeneric},
		{"broad word alone", map[string]float64{"photo": .9, "indoor": .9, "kitchen": .5}, "indoor scene", evidence.VisualGeneric},
		{"unhelpful words stay unsaid", map[string]float64{"photo": .99, "object": .9}, "", ""},
		{"artwork", map[string]float64{"painting": .9, "artwork": .95, "horse": .9}, "horse painting", evidence.VisualDescriptive},
	} {
		scores := make([]float64, len(p.Concepts))
		for id, s := range c.scores {
			scores[at(t, p, id)] = s
		}
		v := evidence.Visual{Producer: "test"}
		p.judge(scores, &v)
		if v.Description != c.want || v.Grade != c.grade || (v.Grade == "") != (v.Outcome == evidence.ReadAbandoned) {
			t.Errorf("%s: %+v", c.name, v)
		}
		for _, f := range v.NamingFacts() {
			if f.Origin != evidence.OriginInferred || f.Reliability > .5 {
				t.Errorf("%s: %+v", c.name, f)
			}
		}
	}
}

func TestSuggestionsStayBelowStatedNames(t *testing.T) {
	cat := evidence.Visual{Producer: Version, Description: "cat", Grade: evidence.VisualGeneric, Certainty: .99}
	both := evidence.Visual{Producer: Version, Description: "cat library", Grade: evidence.VisualDescriptive, Certainty: .99}
	title := evidence.Fact{Producer: "image:xmp:title", Role: evidence.RoleTitle, Origin: evidence.OriginEmbedded, Text: "Marmalade in the Archive", Reliability: 1}
	for _, c := range []struct {
		facts []evidence.Fact
		want  string
		class naming.NameClass
	}{
		{cat.NamingFacts(), "cat", naming.Generic},
		{both.NamingFacts(), "cat-library", naming.Informative},
		{append(both.NamingFacts(), title), "marmalade-in-the-archive", naming.Informative},
	} {
		r := naming.Unify(naming.FromRecovery(evidence.FileEvidence{DetectedMIME: "image/jpeg", Facts: c.facts}), 80, false)
		if len(r.Pool) == 0 || r.Pool[0].Base != c.want || r.Pool[0].Class != c.class || r.Action == "accept" {
			t.Errorf("%s: %+v", c.want, r)
		}
	}
	if f := (evidence.Visual{}).NamingFacts(); f != nil {
		t.Errorf("%+v", f)
	}
}

func TestConflictsWithMeasurements(t *testing.T) {
	measured := func(label string) evidence.ImageAnalysis {
		return evidence.ImageAnalysis{Inferred: []evidence.Inference{{Kind: evidence.InferCategory, Label: label}}}
	}
	seen := func(label string, basis ...string) []evidence.Inference {
		return []evidence.Inference{{Kind: evidence.InferCategory, Label: label, Basis: basis}}
	}
	if c := disagreements(measured("screenshot"), seen("photo")); len(c) != 1 {
		t.Error(c)
	}
	if c := disagreements(measured("photographic"), seen("invoice", "is document page")); len(c) != 1 {
		t.Error(c)
	}
	if c := append(disagreements(measured("photographic"), seen("photo")), disagreements(measured("screenshot"), nil)...); len(c) != 0 {
		t.Error(c)
	}
}

// picture paints a horizontal ramp with a red corner at the top left.
func picture(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{uint8(255 * x / w), uint8(255 * y / h), 128, 255}
			if x < w/4 && y < h/4 {
				c = color.RGBA{255, 0, 0, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

func save(t *testing.T, name string, b []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func pngOf(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRasterise(t *testing.T) {
	r := rasterise(job{save(t, "a.bin", pngOf(t, picture(400, 200))), 64})
	if r.Problem+r.Skip != "" || len(r.Pixels) != 3*64*64 {
		t.Fatalf("%q %q %d", r.Problem, r.Skip, len(r.Pixels))
	}
	at := func(x, y int) []byte { return r.Pixels[3*(y*64+x):][:3] }
	if c := at(3, 3); c[0] < 250 || c[1] > 5 {
		t.Errorf("corner %v", c)
	}
	if c := at(60, 32); math.Abs(float64(c[0])-241) > 4 || math.Abs(float64(c[1])-129) > 4 {
		t.Errorf("right side %v", c)
	}

	var whole bytes.Buffer
	noisy := picture(640, 640)
	random := rand.New(rand.NewSource(2))
	for i := range noisy.Pix {
		if i%4 != 3 {
			noisy.Pix[i] ^= uint8(random.Intn(32))
		}
	}
	if err := jpeg.Encode(&whole, noisy, nil); err != nil {
		t.Fatal(err)
	}
	cut := func(percent int) []byte { return whole.Bytes()[:whole.Len()*percent/100] }
	if r := rasterise(job{save(t, "cut.jpg", cut(15)), 64}); r.Skip == "" && r.Problem == "" {
		t.Error("described a picture from a sliver")
	}
	if r := rasterise(job{save(t, "cut.jpg", cut(75)), 64}); len(r.Pixels) == 0 || r.Analysis.Status != evidence.ImagePartial {
		t.Errorf("%q %q", r.Skip, r.Problem)
	}

	blank := image.NewGray(image.Rect(0, 0, 200, 200))
	for name, c := range map[string]struct {
		body         []byte
		skip, broken bool
	}{
		"icon.png":  {pngOf(t, picture(32, 32)), true, false},
		"blank.png": {pngOf(t, blank), true, false},
		"text.txt":  {[]byte("just words"), false, false},
		"bad.png":   {append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...), false, true},
		"empty":     {nil, false, false},
	} {
		r := rasterise(job{save(t, name, c.body), 64})
		if (r.Skip != "") != c.skip || (r.Problem != "") != c.broken || r.Pixels != nil {
			t.Errorf("%s: skip=%q problem=%q", name, r.Skip, r.Problem)
		}
	}
	if r := rasterise(job{filepath.Join(t.TempDir(), "missing"), 64}); r.Problem == "" {
		t.Error("a missing file was accepted")
	}
	if r := rasterise(job{"x", 1 << 20}); r.Problem == "" {
		t.Error("a huge raster was accepted")
	}
}

func TestOrientation(t *testing.T) {
	// The stored corner that holds the mark, and where viewers must show it.
	const n = 4
	for orientation, want := range map[int][2]int{1: {0, 0}, 2: {n - 1, 0}, 3: {n - 1, n - 1}, 4: {0, n - 1}, 5: {0, 0}, 6: {n - 1, 0}, 7: {n - 1, n - 1}, 8: {0, n - 1}} {
		rgb := make([]byte, 3*n*n)
		rgb[0] = 9 // first row, first column
		rgb[3] = 5 // its right-hand neighbour
		out := orient(rgb, n, orientation)
		if out[3*(want[1]*n+want[0])] != 9 {
			t.Errorf("orientation %d: %v", orientation, out)
		}
		x, y := want[0], want[1]
		if orientation >= 5 { // rows and columns trade places
			y += map[bool]int{true: 1, false: -1}[y == 0]
		} else {
			x += map[bool]int{true: 1, false: -1}[x == 0]
		}
		if out[3*(y*n+x)] != 5 {
			t.Errorf("orientation %d is mirrored: %v", orientation, out)
		}
	}
}

func pixels(p *pack, concept int) []byte {
	b := make([]byte, 3*p.Side*p.Side)
	b[0] = byte(concept)
	return b
}

func TestConcurrentCallersShareBatches(t *testing.T) {
	c, log := fake(t, "slow")
	c.Batch = 8
	m := open(t, c)
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Go(func() {
			v, err := m.engine.Embed(t.Context(), pixels(m.pack, i))
			if err != nil || !slices.Equal(v, m.pack.unit[i]) {
				t.Errorf("picture %d received another answer: %v", i, err)
			}
		})
	}
	wg.Wait()
	sizes, total := 0, 0
	for _, l := range log() {
		var n int
		if _, err := fmt.Sscanf(l, "batch %d", &n); err == nil {
			sizes, total = sizes+1, total+n
			if n > 8 {
				t.Errorf("batch of %d", n)
			}
		}
	}
	if total != 60 || sizes > 20 {
		t.Errorf("%d pictures in %d batches", total, sizes)
	}
	if _, err := m.engine.Embed(t.Context(), []byte{1}); err == nil {
		t.Error("accepted a raster of the wrong size")
	}
}

func TestWorkerFailures(t *testing.T) {
	c, log := fake(t, "crash once")
	m := open(t, c)
	if v, err := m.engine.Embed(t.Context(), pixels(m.pack, 3)); err != nil || !slices.Equal(v, m.pack.unit[3]) {
		t.Errorf("no recovery after a crash: %v", err)
	}
	if got := log(); !slices.Equal(got, []string{"start", "batch 1", "start", "batch 1"}) {
		t.Error(got)
	}

	for _, mode := range []string{"crash", "garbage", "short", "hang"} {
		c, log := fake(t, mode)
		if mode == "hang" {
			c.Timeout = 150 * time.Millisecond
		}
		m := open(t, c)
		for range 3 {
			if _, err := m.engine.Embed(t.Context(), pixels(m.pack, 1)); err == nil {
				t.Errorf("%s: no error", mode)
			}
		}
		// Later pictures fail at once instead of loading the model again.
		if starts := strings.Count(strings.Join(log(), "\n"), "start"); starts != 2 {
			t.Errorf("%s: %d starts", mode, starts)
		}
	}

	c, _ = fake(t, "refuse")
	if _, err := c.Open(t.Context()); err == nil || !strings.Contains(err.Error(), "no such library") {
		t.Error(err)
	}
	c, _ = fake(t, "nan")
	m = open(t, c)
	r := m.Reader()
	defer r.Close()
	if v, _, ok := r.Look(t.Context(), save(t, "a.png", pngOf(t, picture(200, 200)))); !ok || v.Outcome != evidence.ReadFailed || v.Description != "" {
		t.Errorf("%+v", v)
	}
}

func TestCancellation(t *testing.T) {
	c, _ := fake(t, "hang")
	m, err := c.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := m.engine.Embed(ctx, pixels(m.pack, 1)); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	closed := make(chan struct{})
	go func() { m.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("closing waits for a stuck worker")
	}
}

func TestLook(t *testing.T) {
	c, _ := fake(t, "golden")
	m := open(t, c)
	r := m.Reader()
	defer r.Close()
	red := image.NewRGBA(image.Rect(0, 0, 200, 200))
	golden, _ := goldens()
	i := slices.IndexFunc(golden, func(g goldenCase) bool { return g.Description == "cat" })
	for y := range 200 {
		for x := range 200 {
			red.SetRGBA(x, y, color.RGBA{uint8(i), uint8(x), uint8(y), 255})
		}
	}
	v, a, ok := r.Look(t.Context(), save(t, "IMG_1.png", pngOf(t, red)))
	if !ok || a == nil || v.Outcome != evidence.ReadText || v.Description != "cat" || v.Grade != evidence.VisualGeneric || v.Device != "cpu" || v.Model != "custom" || len(v.Embeddings) != 0 {
		t.Fatalf("%+v", v)
	}
	var b bytes.Buffer
	Describe(&b, v)
	if !strings.Contains(b.String(), `unverified generic description: "cat"`) {
		t.Error(b.String())
	}
	if _, _, ok := r.Look(t.Context(), save(t, "a.txt", []byte("words"))); ok {
		t.Error("looked at a text file")
	}
	if v, _, ok := r.Look(t.Context(), save(t, "i.png", pngOf(t, picture(20, 20)))); !ok || v.Outcome != evidence.ReadSkipped {
		t.Errorf("%+v", v)
	}
}

func TestInstallationChecks(t *testing.T) {
	dir := t.TempDir()
	if _, err := (Config{Dir: dir}).Open(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Error(err)
	}
	for _, name := range []string{workerName(), libraryName()} {
		if err := os.WriteFile(join(dir, name), []byte("x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Installed(dir); !errors.Is(err, ErrNotInstalled) {
		t.Error(err)
	}
	p, _ := loadPack()
	f := p.Files[0]
	if err := os.WriteFile(join(dir, f.Name), []byte("half a model"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Installed(dir); err == nil || errors.Is(err, ErrNotInstalled) || !strings.Contains(err.Error(), "incomplete") {
		t.Error(err)
	}
	// The right size with other contents must not reach the native library.
	if err := os.Truncate(join(dir, f.Name), f.Bytes); err != nil {
		t.Fatal(err)
	}
	if _, err := (Config{Dir: dir}).Open(t.Context()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Error(err)
	}
	for _, c := range []Config{{Device: "tpu"}, {Batch: 999}, {Threads: -1}, {Timeout: -1}, {Timeout: 2 * time.Hour}} {
		c.Dir = dir
		if _, err := c.Open(t.Context()); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	if _, err := (Config{Dir: dir, Model: "../other.onnx"}).Open(t.Context()); err == nil {
		t.Error("accepted a model outside the list")
	}
	if s := Setup(dir); !strings.Contains(s, f.URL) || !strings.Contains(s, f.SHA256) || !strings.Contains(s, workerName()) {
		t.Error(s)
	}
}

// TestInstalledModel runs the real worker when VISION_DIR names a complete
// installation.
func TestInstalledModel(t *testing.T) {
	dir := os.Getenv("VISION_DIR")
	if dir == "" {
		t.Skip("VISION_DIR is not set")
	}
	device := os.Getenv("VISION_DEVICE")
	m := open(t, Config{Dir: dir, Device: device})
	r := m.Reader()
	defer r.Close()
	path := os.Getenv("VISION_PICTURE")
	if path == "" {
		path = "../imaging/testdata/lossy.webp"
	}
	v, _, ok := r.Look(t.Context(), path)
	if !ok || v.Outcome == evidence.ReadFailed || len(v.Inferences) == 0 {
		t.Fatalf("%+v", v)
	}
	if want := os.Getenv("VISION_EXPECT"); want != "" && v.Description != want {
		t.Errorf("%q, want %q", v.Description, want)
	}
	runtime, used, note := m.engine.Status()
	t.Logf("runtime %s on %s %s: %q %v", runtime, used, note, v.Description, v.Inferences)
}

func TestMentions(t *testing.T) {
	for _, c := range []struct{ text, want, kind string }{
		{"Grandpa's old printers", "printer", evidence.InferObject},
		{"Tidal chart of 1998", "chart", evidence.InferCategory},
		{"visit to the castle", "castle", evidence.InferScene},
	} {
		found := false
		for _, m := range Mentions(c.text) {
			found = found || m.Label == c.want && m.Kind == c.kind
		}
		if !found {
			t.Errorf("%q does not mention %s: %+v", c.text, c.want, Mentions(c.text))
		}
	}
	for _, text := range []string{"", "quarterly budget", "castles-in-the-air" + "x"} {
		for _, m := range Mentions(text) {
			if m.Label != "castle" {
				t.Errorf("%q mentions %s", text, m.Label)
			}
		}
	}
}

func TestCompareRelatesPhrasesToLabels(t *testing.T) {
	v := evidence.Visual{Description: "dog on a beach", Inferences: []evidence.Inference{
		{Kind: evidence.InferObject, Label: "dog", Basis: []string{"is animal"}}, {Kind: evidence.InferObject, Label: "horse"}}}
	for phrase, want := range map[string]Match{"brown dog running": Agree, "red car": Differ, "nice afternoon": Unclear, "": Unclear} {
		if got := Compare(phrase, v); got != want {
			t.Errorf("%q: %d, want %d", phrase, got, want)
		}
	}
	if Compare("dog", evidence.Visual{}) != Unclear {
		t.Error("nothing was recognised, so nothing can be compared")
	}
}

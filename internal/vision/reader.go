package vision

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

// Version changes whenever a decision or a label changes meaning.
const Version = "vision-1"

// ErrNotInstalled means that a part of the optional setup is missing.
var ErrNotInstalled = errors.New("local image recognition is not installed")

// Config opens a Model from command line settings. The zero value uses the
// default folder and the processor.
type Config struct {
	Dir     string        // holds the worker, the ONNX Runtime library and the model
	Model   string        // file name in Dir, empty for the first accepted one present
	Device  string        // cpu, cuda or auto
	CUDA    string        // folder with CUDA libraries the system lacks, Dir/cuda when empty
	Threads int           // processor threads, 0 for the runtime's choice
	Batch   int           // pictures per model call at most, 16 when zero
	Timeout time.Duration // per picture for decoding and per batch for the model, a minute when zero
	Command []string      // replaces the worker program, for tests and benchmarks
}

func join(dir, name string) string { return filepath.Join(dir, name) }

func workerName() string {
	if runtime.GOOS == "windows" {
		return "vision-worker.exe"
	}
	return "vision-worker"
}

func libraryName() string {
	switch runtime.GOOS {
	case "windows":
		return "onnxruntime.dll"
	case "darwin":
		return "libonnxruntime.dylib"
	}
	return "libonnxruntime.so"
}

// DefaultDir is where the optional parts are looked for.
func DefaultDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return "vision"
	}
	return filepath.Join(base, "ai-file-renamer", "vision")
}

// Installed names the first accepted model file present in dir. It checks the
// size only. Open also checks the contents.
func Installed(dir string) (string, error) {
	p, err := loadPack()
	if err != nil {
		return "", err
	}
	if dir == "" {
		dir = DefaultDir()
	}
	f, err := p.locate(dir, "")
	return f.Name, err
}

func (p *pack) locate(dir, name string) (ModelFile, error) {
	for _, part := range []string{workerName(), libraryName()} {
		if st, err := os.Stat(join(dir, part)); err != nil || !st.Mode().IsRegular() {
			return ModelFile{}, fmt.Errorf("%w: %s is missing", ErrNotInstalled, join(dir, part))
		}
	}
	for _, f := range p.Files {
		if name != "" && f.Name != name {
			continue
		}
		st, err := os.Stat(join(dir, f.Name))
		if err != nil && name == "" {
			continue
		}
		if err != nil || !st.Mode().IsRegular() {
			return f, fmt.Errorf("%w: %s is missing", ErrNotInstalled, join(dir, f.Name))
		}
		if st.Size() != f.Bytes {
			return f, fmt.Errorf("%s has %d bytes instead of %d; the download may be incomplete", join(dir, f.Name), st.Size(), f.Bytes)
		}
		return f, nil
	}
	if name != "" {
		return ModelFile{}, fmt.Errorf("%q is not a model this version was calibrated for", name)
	}
	return ModelFile{}, fmt.Errorf("%w: no model file in %s", ErrNotInstalled, dir)
}

// verify hashes the model. A different file would give meaningless labels, and
// an altered one should never reach a native library.
func verify(ctx context.Context, path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		} else if err != nil {
			return err
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s does not match its expected SHA-256; download it again", path)
	}
	return nil
}

// Identity names what decides the labels of a picture: the model, the
// vocabulary and the device. It opens nothing.
func (c Config) Identity() string {
	p, err := loadPack()
	if err != nil {
		return Version
	}
	name := "custom"
	if len(c.Command) == 0 {
		dir := c.Dir
		if dir == "" {
			dir = DefaultDir()
		}
		if f, err := p.locate(dir, c.Model); err == nil {
			name = f.Name + "@" + f.SHA256[:12]
		}
	}
	return strings.Join([]string{Version, name, p.Vocabulary + "@" + p.VocabularySHA[:12], cmp.Or(c.Device, "cpu")}, "|")
}

// Model is a loaded model with its vocabulary. It is safe for concurrent use.
type Model struct {
	pack    *pack
	engine  *Engine
	name    string
	timeout time.Duration
}

// Open checks the settings, the files and the device, and loads the model.
func (c Config) Open(ctx context.Context) (*Model, error) {
	p, err := loadPack()
	if err != nil {
		return nil, err
	}
	if c.Dir == "" {
		c.Dir = DefaultDir()
	}
	if c.Device == "" {
		c.Device = "cpu"
	}
	if c.Batch == 0 {
		c.Batch = 16
	}
	if c.Timeout == 0 {
		c.Timeout = time.Minute
	}
	switch {
	case c.Device != "cpu" && c.Device != "cuda" && c.Device != "auto":
		return nil, errors.New("the vision device must be cpu, cuda or auto")
	case c.Batch < 1 || c.Batch > 256 || c.Threads < 0 || c.Threads > 256:
		return nil, errors.New("the vision batch must be 1-256 and threads 0-256")
	case c.Timeout < 0 || c.Timeout > time.Hour:
		return nil, errors.New("the vision timeout must be positive and at most an hour")
	}
	m := &Model{pack: p, name: "custom", timeout: c.Timeout}
	command := c.Command
	if len(command) == 0 {
		if c.Dir, err = filepath.Abs(c.Dir); err != nil {
			return nil, err
		}
		f, err := p.locate(c.Dir, c.Model)
		if err != nil {
			return nil, err
		}
		if err := verify(ctx, join(c.Dir, f.Name), f.SHA256); err != nil {
			return nil, err
		}
		m.name = strings.TrimSuffix(f.Name, ".onnx") + "@" + f.SHA256[:12]
		command = []string{join(c.Dir, workerName()), "-library", join(c.Dir, libraryName()), "-model", join(c.Dir, f.Name), "-output", p.Output,
			"-device", c.Device, "-side", strconv.Itoa(p.Side), "-threads", strconv.Itoa(c.Threads),
			"-mean", fmt.Sprint(p.Mean), "-deviation", fmt.Sprint(p.Deviation)}
		if c.CUDA == "" {
			c.CUDA = join(c.Dir, "cuda")
		}
		// The worker does not follow a link to the folder itself.
		if c.CUDA, err = filepath.EvalSymlinks(c.CUDA); err == nil {
			command = append(command, "-cuda-libraries", c.CUDA)
		}
	}
	m.engine, err = startEngine(ctx, command, 3*p.Side*p.Side, c.Batch, max(c.Timeout, 2*time.Minute), c.Timeout)
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Model) Close()          { m.engine.Close() }
func (m *Model) Engine() *Engine { return m.engine }

// Reader decodes one picture at a time. Give each goroutine its own.
type Reader struct {
	model  *Model
	parser tools.Parser
}

func (m *Model) Reader() *Reader {
	return &Reader{model: m, parser: tools.Parser{Flag: workerFlag}}
}

func (r *Reader) Close() { r.parser.Close() }

// Picture is a decoded picture that waits for recognition.
type Picture struct {
	Analysis *evidence.ImageAnalysis
	pixels   []byte
	visual   evidence.Visual
	start    time.Time
}

func (m *Model) blank() evidence.Visual {
	return evidence.Visual{Producer: Version + "/" + m.pack.Model, Outcome: evidence.ReadFailed, Model: m.name, Vocabulary: m.pack.Vocabulary + "@" + m.pack.VocabularySHA[:12]}
}

// Skipped records why a file was not looked at.
func (m *Model) Skipped(reason string) evidence.Visual {
	v := m.blank()
	v.Outcome, v.Reason = evidence.ReadSkipped, reason
	return v
}

// Prepare decodes a file in the reader's own process. It returns false when
// the file is not a picture.
func (r *Reader) Prepare(ctx context.Context, path string) (*Picture, bool) {
	p := &Picture{visual: r.model.blank(), start: time.Now()}
	path, err := filepath.Abs(path)
	if err != nil {
		p.visual.Reason = "path cannot be resolved"
		return p, true
	}
	var a raster
	if err := r.parser.Call(ctx, r.model.timeout, job{path, r.model.pack.Side}, &a); err != nil {
		p.visual.Reason = "decoder stopped: " + err.Error()
		return p, true
	}
	p.Analysis, p.pixels = a.Analysis, a.Pixels
	switch {
	case a.Problem != "":
		p.visual.Reason = a.Problem
	case a.Analysis == nil:
		return nil, false
	case a.Skip != "":
		p.visual.Outcome, p.visual.Reason = evidence.ReadSkipped, a.Skip
	}
	return p, true
}

// Recognise finishes a prepared picture. It keeps no vector.
func (m *Model) Recognise(ctx context.Context, p *Picture) (v evidence.Visual) {
	v = p.visual
	defer func() { v.Millis = time.Since(p.start).Milliseconds() }()
	if p.pixels == nil {
		return v
	}
	vector, err := m.engine.Embed(ctx, p.pixels)
	p.pixels = nil
	if err != nil {
		v.Reason = err.Error()
		return v
	}
	scores, err := m.pack.score(vector)
	if err != nil {
		v.Reason = err.Error()
		return v
	}
	_, v.Device, _ = m.engine.Status()
	m.pack.judge(scores, &v)
	if p.Analysis != nil {
		if p.Analysis.Status == evidence.ImagePartial {
			v.Notes = append(v.Notes, "only part of the picture could be read")
		}
		v.Conflicts = disagreements(*p.Analysis, v.Inferences)
	}
	return v
}

// Look does both steps for one file.
func (r *Reader) Look(ctx context.Context, path string) (evidence.Visual, *evidence.ImageAnalysis, bool) {
	p, ok := r.Prepare(ctx, path)
	if !ok {
		return evidence.Visual{}, nil, false
	}
	return r.model.Recognise(ctx, p), p.Analysis, true
}

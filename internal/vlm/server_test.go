package vlm

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/vlm/vlmtest"
)

func TestMain(m *testing.M) {
	vlmtest.Main()
	WorkerMain()
	os.Exit(m.Run())
}

var plenty = resources.Free{Memory: 1 << 20, Commit: 1 << 20, Disk: 1 << 20, GPU: resources.Unknown}

func config(t *testing.T, script string) (Config, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// Little is kept free, so that the tests also run on a small computer.
	return Config{Dir: dir, Command: vlmtest.Command(exe, dir, `{"name":"red kite"}`, script), Keep: 512, Patience: 40 * time.Millisecond}, dir
}

func open(t *testing.T, c Config) *Server {
	t.Helper()
	s, err := c.Open(t.Context())
	if errors.Is(err, ErrShort) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.free = func(context.Context) resources.Free { return plenty }
	return s
}

var question = ai.Prompt{System: "rules", User: "what is it?", Schema: json.RawMessage(`{"type":"object"}`), Images: [][]byte{{1, 2, 3}}}

func TestServerAnswersWithFixedLimits(t *testing.T) {
	c, dir := config(t, "")
	s := open(t, c)
	r, err := s.Ask(t.Context(), question)
	if err != nil || r.Text != `{"name":"red kite"}` || r.In != 300 || r.Out != 9 || r.Read == 0 {
		t.Fatalf("%+v, %v", r, err)
	}
	args := vlmtest.Arguments(dir)
	for _, want := range []string{"-np 1", "--cache-ram 0", "--ctx-checkpoints 0", "--offline", "--fit off", "-dev TEST0", "-c 2048"} {
		if !strings.Contains(args, want) {
			t.Errorf("%q is missing from %s", want, args)
		}
	}
	sent := vlmtest.Requests(dir)[0]
	for _, want := range []string{`"cache_prompt":false`, `"enable_thinking":false`, `data:image/jpeg;base64,AQID`, `"max_tokens":96`, `"json_schema"`} {
		if !strings.Contains(sent, want) {
			t.Errorf("%q is missing from the request", want)
		}
	}
	st := s.Stats()
	if st.Runtime != "1.2.3-test (build 7)" || st.Device != "Test Card" || st.Starts != 1 || st.Requests != 1 || runtime.GOOS == "linux" && st.PeakMB < 0 {
		t.Errorf("%+v", st)
	}
}

func TestServerRefusesToRunOnTheProcessorUnasked(t *testing.T) {
	c, dir := config(t, "nogpu")
	if _, err := c.Open(t.Context()); !errors.Is(err, ErrNoGPU) && !errors.Is(err, ErrShort) {
		t.Errorf("without a graphics card: %v", err)
	}
	c.Device = "cpu"
	s := open(t, c)
	if _, err := s.Ask(t.Context(), question); err != nil || s.Stats().Device != "processor" || !strings.Contains(vlmtest.Arguments(dir), "-dev none") {
		t.Errorf("%v %+v", err, s.Stats())
	}
}

func TestServerRecoversFromCrashes(t *testing.T) {
	c, _ := config(t, "ok crash ok memory memory ok")
	s := open(t, c)
	for i, want := range []error{nil, nil, OutOfGPU, nil} {
		if _, err := s.Ask(t.Context(), question); !errors.Is(err, want) {
			t.Errorf("request %d: %v, want %v", i, err, want)
		}
	}
	if st := s.Stats(); st.Crashes != 3 || st.Starts != 4 {
		t.Errorf("%+v", st)
	}
}

func TestServerGivesUpWhenItKeepsFailing(t *testing.T) {
	c, dir := config(t, strings.Repeat("crash ", 20))
	s := open(t, c)
	_, first := s.Ask(t.Context(), question)
	_, second := s.Ask(t.Context(), question)
	_, third := s.Ask(t.Context(), question)
	if !errors.Is(first, Crashed) || !errors.Is(second, ErrGone) || !errors.Is(third, ErrGone) {
		t.Errorf("%v, %v, %v", first, second, third)
	}
	if n := len(vlmtest.Requests(dir)); n != maxFailures {
		t.Errorf("asked %d times", n)
	}
}

func TestServerReplacesOneThatHangs(t *testing.T) {
	c, dir := config(t, "hang ok")
	c.Timeout = 300 * time.Millisecond
	s := open(t, c)
	if _, err := s.Ask(t.Context(), question); !errors.Is(err, TimedOut) {
		t.Errorf("%v", err)
	}
	if n := len(vlmtest.Requests(dir)); n != 1 {
		t.Errorf("a request that took too long was repeated: %d", n)
	}
	s.c.Timeout = time.Minute
	if _, err := s.Ask(t.Context(), question); err != nil {
		t.Error(err)
	}
}

func TestServerKeepsRunningAfterABadAnswer(t *testing.T) {
	c, _ := config(t, "cut long ok")
	s := open(t, c)
	for _, want := range []error{Unusable, TooLarge, nil} {
		if _, err := s.Ask(t.Context(), question); !errors.Is(err, want) {
			t.Errorf("%v, want %v", err, want)
		}
	}
	if st := s.Stats(); st.Starts != 1 || st.Crashes != 0 {
		t.Errorf("%+v", st)
	}
}

func TestServerIsReplacedAfterItsLimits(t *testing.T) {
	c, _ := config(t, "")
	c.Recycle = 2
	s := open(t, c)
	for range 5 {
		if _, err := s.Ask(t.Context(), question); err != nil {
			t.Fatal(err)
		}
	}
	if st := s.Stats(); st.Starts != 3 || st.Recycled != 2 || st.Crashes != 0 {
		t.Errorf("%+v", st)
	}
	if resources.Process(os.Getpid()) == resources.Unknown {
		return
	}
	s.c.Recycle, s.c.Memory = 500, 1 // any process holds more
	if _, err := s.Ask(t.Context(), question); err != nil || s.Stats().Recycled < 3 {
		t.Errorf("%v %+v", err, s.Stats())
	}
}

func TestServerGivesItsMemoryBackWhenTheComputerRunsShort(t *testing.T) {
	c, dir := config(t, "")
	s := open(t, c)
	low := plenty
	low.Commit = 100 // Linux still has memory, Windows has not
	s.free = func(context.Context) resources.Free { return low }
	s.checked = time.Time{}
	_, err := s.Ask(t.Context(), question)
	if !errors.Is(err, ErrShort) || !strings.Contains(err.Error(), "Windows virtual memory: 100 MB free") {
		t.Errorf("%v", err)
	}
	if s.daemon != nil || len(vlmtest.Requests(dir)) != 0 {
		t.Error("the server still runs")
	}
	// Memory that returns in time only costs a pause.
	n := 0
	s.free = func(context.Context) resources.Free {
		if n++; n == 1 {
			return low
		}
		return plenty
	}
	if _, err := s.Ask(t.Context(), question); err != nil {
		t.Error(err)
	}
	if st := s.Stats(); st.Pauses != 2 || st.Lowest.Commit != 100 || st.Starts != 2 {
		t.Errorf("%+v", st)
	}
}

func TestServerTakesOneRequestAtATimeAndLimitsTheQueue(t *testing.T) {
	c, _ := config(t, "hang")
	c.Queue = 2
	s := open(t, c)
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	for range 3 { // one runs, two wait
		wg.Go(func() {
			if _, err := s.Ask(ctx, question); !errors.Is(err, context.Canceled) {
				t.Errorf("%v", err)
			}
		})
	}
	for s.waiting.Load() < 3 {
		time.Sleep(time.Millisecond)
	}
	if _, err := s.Ask(ctx, question); !errors.Is(err, ErrBusy) {
		t.Errorf("%v", err)
	}
	cancel()
	wg.Wait()
	if s.Stats().Requests > 1 {
		t.Errorf("%+v", s.Stats())
	}
}

func TestCloseLeavesNothingBehind(t *testing.T) {
	c, _ := config(t, "")
	s := open(t, c)
	folder, done := s.folder, s.daemon.Done()
	if st, err := os.Stat(folder); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Errorf("%v %v", st, err)
	}
	s.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the server survived")
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Error("the socket folder survived")
	}
	if _, err := s.Ask(t.Context(), question); err == nil {
		t.Error("a closed server answered")
	}
}

func TestOpenRejectsBadSettingsAndMissingParts(t *testing.T) {
	for name, c := range map[string]Config{"device": {Device: "auto"}, "model": {Model: "other"}, "side": {Side: 5000}, "keep": {Keep: 1}, "layers": {Layers: -1}, "queue": {Queue: 1000}} {
		c.Dir = t.TempDir()
		if _, err := c.Open(t.Context()); err == nil || errors.Is(err, ErrNotInstalled) {
			t.Errorf("%s: %v", name, err)
		}
	}
	dir := t.TempDir()
	if _, err := (Config{Dir: dir}).Open(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("%v", err)
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "runtime"), 0o700))
	must(os.WriteFile(filepath.Join(dir, "runtime", program()), nil, 0o700))
	m := Models[0]
	must(os.MkdirAll(filepath.Join(dir, m.Name), 0o700))
	for _, f := range []File{m.Weights, m.Eyes} { // the right size, but not the model
		must(os.WriteFile(filepath.Join(dir, m.Name, f.Name), nil, 0o600))
	}
	if _, err := (Config{Dir: dir}).Open(t.Context()); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Errorf("%v", err)
	}
	path := filepath.Join(dir, "x")
	must(os.WriteFile(path, []byte("altered"), 0o600))
	if err := verify(t.Context(), path, m.Eyes.SHA256); err == nil {
		t.Error("an altered file was accepted")
	}
	if text := Setup(dir); !strings.Contains(text, m.Weights.SHA256) || !strings.Contains(text, dir) {
		t.Error("the setup text is incomplete")
	}
}

func TestRejectedModelsAreOnlyForTheEvaluation(t *testing.T) {
	if m, err := find("", false); err != nil || m.Unfit != "" {
		t.Errorf("the default model is %q, %v", m.Name, err)
	}
	for _, m := range Models {
		if _, err := find(m.Name, true); err != nil {
			t.Error(err)
		}
		_, err := find(m.Name, false)
		if (err != nil) != (m.Unfit != "") {
			t.Errorf("%s: %v", m.Name, err)
		}
		if strings.Contains(Setup("x"), m.Weights.Name) != (m.Unfit == "") {
			t.Errorf("setup and choice disagree about %s", m.Name)
		}
	}
}

func TestProbeLoadsNothing(t *testing.T) {
	c, dir := config(t, "")
	c.Device = "gpu"
	if model, device, err := c.Probe(t.Context()); err != nil || model != Models[0].Name || device != "Test Card" {
		t.Errorf("%q %q %v", model, device, err)
	}
	if vlmtest.Arguments(dir) != "" {
		t.Error("the server was started")
	}
	c, _ = config(t, "nogpu")
	c.Device = "gpu"
	if _, _, err := c.Probe(t.Context()); !errors.Is(err, ErrNoGPU) {
		t.Error(err)
	}
	c.Device = "cpu"
	if _, _, err := c.Probe(t.Context()); err != nil {
		t.Error(err)
	}
	if _, _, err := (Config{Dir: t.TempDir()}).Probe(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Error(err)
	}
}

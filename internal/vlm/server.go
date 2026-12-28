// Package vlm asks an optional vision-language model on this computer about
// pictures. It owns the model server: llama-server from llama.cpp, started
// with fixed limits, one request at a time, without a prompt cache and, where
// the system allows it, without any network.
package vlm

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

// Version changes whenever a request or a limit changes what a model answers.
const Version = "vlm-1"

// Config opens a Server. The zero value uses the default folder, the first
// model and the graphics card.
type Config struct {
	Dir     string // holds runtime/ and a folder per model
	Runtime string // folder with llama-server, Dir/runtime when empty
	Model   string // a name from Models, empty for the first
	// Device is gpu or cpu. There is no automatic choice: a model that quietly
	// moves to the processor takes about four times as long.
	Device  string
	Layers  int           // layers kept on the graphics card, 0 for all
	Side    int           // longest side of a picture, 0 for the model's own
	Tokens  int           // least number of tokens per picture, 0 for the model's own
	Timeout time.Duration // per request, a minute when zero and five on the processor
	Load    time.Duration // to start the server, three minutes when zero
	Threads int           // processor threads, 0 for the runtime's choice

	Keep    int // megabytes to leave for everything else, 4096 when zero
	Memory  int // megabytes the server may hold before it is replaced, 0 for a limit that fits the model
	KeepGPU int // megabytes of graphics memory to leave as well, none when zero
	Recycle int // requests before the server is replaced anyway, 500 when zero
	Queue   int // requests that may wait, 4 when zero
	// Patience is how long to wait for memory before giving up, a minute when zero.
	Patience time.Duration

	Command    []string                             // replaces the server program, for tests
	Free       func(context.Context) resources.Free // replaces the measurement, for tests
	Evaluation bool                                 // also accept models that were measured and rejected
}

const (
	contextTokens = 2048 // picture, question and answer; the largest measured request had 1,400
	answerTokens  = 96
	checkEvery    = 20 * time.Second // asking Windows takes half a second
	maxFailures   = 3                // in a row, before giving up on the server
	overhead      = 700              // megabytes of graphics memory for context and buffers
)

// Lasting is a failure that asking again would repeat. It never quotes a file
// or an answer.
type Lasting string

func (l Lasting) Error() string { return string(l) }

const (
	TimedOut  Lasting = "the model did not answer in time"
	Unusable  Lasting = "the model gave no complete answer"
	Crashed   Lasting = "the model server stopped twice during this request"
	OutOfGPU  Lasting = "the graphics card ran out of memory twice during this request"
	TooLarge  Lasting = "the request is too long for the model"
	noAnswers         = 64 << 10
)

var (
	// ErrShort means that the computer has too little memory or disk space left.
	ErrShort = errors.New("too little memory or disk space is free")
	// ErrBusy means that too many requests are waiting already.
	ErrBusy = errors.New("too many requests are waiting for the model")
	// ErrGone means that the server keeps failing and is not started again.
	ErrGone = errors.New("the model server keeps failing")
	// ErrNoGPU means that the runtime cannot use a graphics card.
	ErrNoGPU = errors.New("the model runtime found no usable graphics card; choose the processor explicitly if about four times the time is acceptable")
)

// Stats describes a run.
type Stats struct {
	Model    string `json:"model"`
	Runtime  string `json:"runtime,omitempty"`
	Device   string `json:"device,omitempty"`
	Offline  bool   `json:"offline"` // the server had no network at all
	Requests int    `json:"requests"`
	Starts   int    `json:"starts"`
	Recycled int    `json:"recycled,omitempty"`
	Crashes  int    `json:"crashes,omitempty"`
	Pauses   int    `json:"pauses,omitempty"`
	LoadMS   int64  `json:"loadMs"` // all starts together
	PausedMS int64  `json:"pausedMs,omitempty"`
	PeakMB   int    `json:"peakMb"` // memory of the server between requests
	// Lowest is the least that was free at any check.
	Lowest resources.Free `json:"lowest"`
}

// Server is a supervised model server. It is safe for concurrent use, but it
// answers one request at a time.
type Server struct {
	c       Config
	model   Model
	command []string
	env     []string
	weights string
	eyes    string
	free    func(context.Context) resources.Free

	turn    chan struct{}
	waiting atomic.Int32

	mu       sync.Mutex // guards stats
	stats    Stats
	daemon   *tools.Daemon
	client   *http.Client
	folder   string // holds the socket
	key      string
	served   int
	failed   int
	checked  time.Time
	broken   error
	verified bool // the files have the published checksums
}

// Open checks the settings, the files and the free memory, and loads the
// model, so that a broken installation is reported before any work.
func (c Config) Open(ctx context.Context) (*Server, error) {
	s, err := c.Prepare(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Ready(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Prepare checks the settings and finds the files, but loads nothing. The
// model is checked and loaded by Ready or by the first question, so a run whose
// answers are all known needs neither memory nor the graphics card.
func (c Config) Prepare(ctx context.Context) (*Server, error) {
	s, err := c.locate()
	if err != nil {
		return nil, err
	}
	s.stats.Runtime = s.version(ctx)
	return s, nil
}

// Ready loads the model unless it is loaded, and waits for free memory first.
func (s *Server) Ready(ctx context.Context) error {
	select {
	case s.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.turn }()
	if s.broken != nil {
		return s.broken
	}
	return s.ready(ctx)
}

// verify compares the files with the published checksums, once.
func (s *Server) verify(ctx context.Context) error {
	if s.verified {
		return nil
	}
	for path, f := range map[string]File{s.weights: s.model.Weights, s.eyes: s.model.Eyes} {
		if path == "" {
			continue // a test server has no files
		}
		if err := verify(ctx, path, f.SHA256); err != nil {
			return err
		}
	}
	s.verified = true
	return nil
}

// Probe checks the settings, the files by size and, for the graphics card,
// that the runtime finds one. It takes well under a second and loads nothing.
func (c Config) Probe(ctx context.Context) (model, device string, err error) {
	s, err := c.locate()
	if err != nil {
		return "", "", err
	}
	device = "processor"
	if s.c.Device == "gpu" {
		_, device, _, err = s.card(ctx)
	}
	return s.model.Name, device, err
}

// locate fills in the defaults and finds the files.
func (c Config) locate() (*Server, error) {
	m, err := find(c.Model, c.Evaluation)
	if err != nil {
		return nil, err
	}
	if c.Dir == "" {
		c.Dir = DefaultDir()
	}
	if c.Runtime == "" {
		c.Runtime = filepath.Join(c.Dir, "runtime")
	}
	if c.Device == "" {
		c.Device = "gpu"
	}
	or := func(v *int, d int) {
		if *v == 0 {
			*v = d
		}
	}
	or(&c.Side, m.Side)
	or(&c.Tokens, m.Tokens)
	or(&c.Keep, 4096)
	or(&c.Recycle, 500)
	or(&c.Queue, 4)
	if c.Timeout == 0 {
		c.Timeout = time.Minute
		if c.Device == "cpu" {
			c.Timeout *= 5
		}
	}
	if c.Load == 0 {
		c.Load = 3 * time.Minute
	}
	if c.Patience == 0 {
		c.Patience = time.Minute
	}
	switch {
	case c.Device != "gpu" && c.Device != "cpu":
		return nil, errors.New("the device must be gpu or cpu")
	case c.Side < 128 || c.Side > 1536:
		return nil, errors.New("the picture size must be 128-1536 pixels")
	case c.Tokens < 0 || c.Tokens > contextTokens/2:
		return nil, errors.New("the number of tokens per picture is out of range")
	case c.Keep < 512 || c.KeepGPU < 0 || c.Memory < 0 || c.Memory > 0 && c.Memory < 512:
		return nil, errors.New("memory limits must be at least 512 MB")
	case c.Recycle < 1 || c.Queue < 1 || c.Queue > 64 || c.Layers < 0 || c.Threads < 0 || c.Threads > 256 || c.Timeout < 0 || c.Load < 0 || c.Patience < 0:
		return nil, errors.New("a limit is out of range")
	}
	s := &Server{c: c, model: m, command: c.Command, turn: make(chan struct{}, 1)}
	s.stats = Stats{Model: m.Name, Lowest: resources.Free{Memory: resources.Unknown, Commit: resources.Unknown, Disk: resources.Unknown, GPU: resources.Unknown}}
	if s.free = c.Free; s.free == nil {
		s.free = func(ctx context.Context) resources.Free { return resources.Read(ctx, c.Dir) }
	}
	if len(s.command) == 0 {
		// A linked runtime folder is resolved, since the libraries are looked for
		// next to the real program.
		folder, err := filepath.EvalSymlinks(c.Runtime)
		if err != nil {
			return nil, fmt.Errorf("%w: %s is missing", ErrNotInstalled, c.Runtime)
		}
		if folder, err = filepath.Abs(folder); err != nil {
			return nil, err
		}
		s.command = []string{filepath.Join(folder, program())}
		if st, err := os.Stat(s.command[0]); err != nil || !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %s is missing", ErrNotInstalled, s.command[0])
		}
		if s.weights, s.eyes, err = m.locate(c.Dir); err != nil {
			return nil, err
		}
		s.env = environment(c.Dir, folder)
	}
	return s, nil
}

// Settings identifies everything about this server that can change an answer.
func (s *Server) Settings() string {
	side := strconv.Itoa(s.c.Side)
	if s.c.Tokens > 0 {
		side += "+" + strconv.Itoa(s.c.Tokens)
	}
	return strings.Join([]string{Version, s.model.Name, s.model.Weights.SHA256, s.model.Eyes.SHA256, s.stats.Runtime, s.c.Device, strconv.Itoa(s.c.Layers), side, strconv.Itoa(contextTokens)}, "|")
}

// Side is the longest side of a picture that the model should be shown.
func (s *Server) Side() int { return s.c.Side }

func (s *Server) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

func (s *Server) count(change func(*Stats)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.stats)
}

// Close stops the server and releases its memory.
func (s *Server) Close() {
	s.turn <- struct{}{}
	defer func() { <-s.turn }()
	s.stop()
	s.broken = errors.New("the model is closed")
}

func (s *Server) stop() {
	if s.daemon != nil {
		s.daemon.Stop()
		s.client.CloseIdleConnections()
		s.daemon = nil
	}
	if s.folder != "" {
		os.RemoveAll(s.folder) // made by start, holds only the socket
		s.folder = ""
	}
}

// Ask sends one request and waits for its turn. A server that dies is replaced
// and asked once more. One that hangs is replaced, but a request that took too
// long is not repeated.
func (s *Server) Ask(ctx context.Context, p ai.Prompt) (ai.Reply, error) {
	if int(s.waiting.Add(1)) > s.c.Queue+1 {
		s.waiting.Add(-1)
		return ai.Reply{}, ErrBusy
	}
	defer s.waiting.Add(-1)
	select {
	case s.turn <- struct{}{}:
	case <-ctx.Done():
		return ai.Reply{}, ctx.Err()
	}
	defer func() { <-s.turn }()
	var cause Lasting
	for range 2 {
		if s.broken != nil {
			return ai.Reply{}, s.broken
		}
		if err := s.ready(ctx); err != nil {
			return ai.Reply{}, err
		}
		s.served++
		s.count(func(t *Stats) { t.Requests++ })
		r, err := s.send(ctx, p)
		var lasting Lasting
		switch {
		case err == nil:
			s.failed = 0
			return r, nil
		case ctx.Err() != nil:
			return r, ctx.Err() // closing the connection makes the server drop the request
		case errors.As(err, &lasting) && lasting != TimedOut:
			return r, err // the server is well, the answer is not
		}
		log := ""
		if s.daemon != nil {
			// A server that is about to die may still be writing why.
			select {
			case <-s.daemon.Done():
			case <-time.After(time.Second):
			}
			log = s.daemon.Log()
		}
		s.stop()
		s.count(func(t *Stats) { t.Crashes++ })
		if s.failed++; s.failed >= maxFailures {
			s.broken = ErrGone
		}
		if errors.Is(err, TimedOut) {
			return ai.Reply{}, TimedOut
		}
		if cause = Crashed; graphicsMemory.MatchString(log) {
			cause = OutOfGPU
		}
	}
	return ai.Reply{}, cause
}

var graphicsMemory = regexp.MustCompile(`(?i)out of memory|failed to allocate (?:CUDA|Vulkan|Metal|compute)|ErrorOutOfDeviceMemory|cudaMalloc|unable to allocate \w*CUDA`)

// ready makes sure that a healthy server runs and that there is room for it.
func (s *Server) ready(ctx context.Context) error {
	if err := s.verify(ctx); err != nil {
		return err
	}
	if s.daemon != nil {
		select {
		case <-s.daemon.Done(): // died while idle
			s.stop()
			s.count(func(t *Stats) { t.Crashes++ })
		default:
		}
	}
	if s.daemon != nil {
		held := resources.Process(s.daemon.PID())
		s.count(func(t *Stats) { t.PeakMB = max(t.PeakMB, held) })
		if s.served >= s.c.Recycle || held > s.budget() {
			s.stop()
			s.count(func(t *Stats) { t.Recycled++ })
		}
	}
	if s.daemon == nil || time.Since(s.checked) > checkEvery {
		if err := s.room(ctx); err != nil {
			return err
		}
	}
	if s.daemon != nil {
		return nil
	}
	return s.start(ctx)
}

// budget is what the server may hold. It is a limit on growth, so it has to
// leave room for the ordinary peak while a request runs.
func (s *Server) budget() int {
	switch {
	case s.c.Memory > 0:
		return s.c.Memory
	case s.c.Device == "cpu":
		return 2*s.model.megabytes() + 2048
	}
	return s.model.megabytes() + 2048
}

// need is what must be free before the server starts, with what must be left.
// Windows counts graphics memory and the cached model file against its
// promise, so there the model is counted twice.
func (s *Server) need() resources.Free {
	size := s.model.megabytes()
	f := resources.Free{Memory: 2048 + s.c.Keep, Commit: 2*size + s.c.Keep, Disk: 1024}
	if s.c.Device == "cpu" {
		f.Memory = 2*size + s.c.Keep
	}
	return f
}

// room pauses while memory is short. The server is stopped first, because it
// is the one thing this program can give back.
func (s *Server) room(ctx context.Context) error {
	until := time.Now().Add(s.c.Patience)
	paused := time.Time{}
	defer func() {
		if !paused.IsZero() {
			s.count(func(t *Stats) { t.PausedMS += time.Since(paused).Milliseconds() })
		}
	}()
	for {
		f := s.free(ctx)
		s.checked = time.Now()
		s.count(func(t *Stats) { t.Lowest = lowest(t.Lowest, f) })
		floor := resources.Free{Memory: s.c.Keep / 2, Commit: s.c.Keep, Disk: 512}
		if s.daemon == nil {
			floor = s.need()
		}
		short := f.Short(floor)
		if short == "" {
			return nil
		}
		if s.daemon != nil {
			s.stop()
		}
		if paused.IsZero() {
			paused = time.Now()
			s.count(func(t *Stats) { t.Pauses++ })
		}
		if time.Now().After(until) {
			return fmt.Errorf("%w: %s", ErrShort, short)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(5*time.Second, s.c.Patience/4+time.Millisecond)):
		}
	}
}

func lowest(a, b resources.Free) resources.Free {
	low := func(a, b int) int {
		if a == resources.Unknown || b != resources.Unknown && b < a {
			return b
		}
		return a
	}
	return resources.Free{Memory: low(a.Memory, b.Memory), Commit: low(a.Commit, b.Commit), Disk: low(a.Disk, b.Disk), GPU: low(a.GPU, b.GPU)}
}

// tell runs the server program with one flag and returns what it prints.
func (s *Server) tell(ctx context.Context, flag string) (string, error) {
	d, err := tools.StartDaemon(true, s.env, s.command[0], append(s.command[1:len(s.command):len(s.command)], flag)...)
	if err != nil {
		return "", fmt.Errorf("the model runtime does not start: %w", err)
	}
	defer d.Stop()
	select {
	case <-d.Done():
		return d.Log(), nil
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(s.c.Load):
		return "", errors.New("the model runtime did not answer in time")
	}
}

func (s *Server) version(ctx context.Context) string {
	out, _ := s.tell(ctx, "--version")
	if m := versionLine.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return "unknown"
}

var (
	versionLine = regexp.MustCompile(`version: ([\w .,()-]{1,60})`)
	deviceLine  = regexp.MustCompile(`(?m)^\s*(\w+): (.{1,80}?) \((\d+) MiB, (\d+) MiB free\)`)
)

// card finds the graphics card the runtime would use. Without this check a
// missing library only shows as a warning, and the model runs on the
// processor.
func (s *Server) card(ctx context.Context) (id, name string, free int, err error) {
	out, err := s.tell(ctx, "--list-devices")
	if err != nil {
		return "", "", 0, err
	}
	m := deviceLine.FindStringSubmatch(out)
	if m == nil {
		return "", "", 0, ErrNoGPU
	}
	free, _ = strconv.Atoi(m[4])
	return m[1], m[2], free, nil
}

func (s *Server) start(ctx context.Context) error {
	begin := time.Now()
	args := append(s.command[1:len(s.command):len(s.command)],
		"-m", s.weights, "--mmproj", s.eyes, "-c", strconv.Itoa(contextTokens), "-np", "1",
		"--cache-ram", "0", "--ctx-checkpoints", "0", // else old prompts pile up in memory, up to 8 GB
		"-b", "512", "-ub", "512", "--offline", "--no-webui", "--jinja", "--fit", "off")
	device := "processor"
	if s.c.Device == "gpu" {
		id, name, free, err := s.card(ctx)
		if err != nil {
			return err
		}
		device = name
		s.count(func(t *Stats) {
			t.Lowest = lowest(t.Lowest, resources.Free{Memory: resources.Unknown, Commit: resources.Unknown, Disk: resources.Unknown, GPU: free})
		})
		layers := "999"
		if need := s.model.megabytes() + overhead + s.c.KeepGPU; s.c.Layers > 0 {
			layers = strconv.Itoa(s.c.Layers)
		} else if free < need {
			return fmt.Errorf("%w: graphics memory: %d MB free, %d MB needed", ErrShort, free, need)
		}
		args = append(args, "-dev", id, "-ngl", layers)
	} else {
		args = append(args, "-dev", "none", "-ngl", "0", "--no-mmproj-offload")
	}
	if s.c.Tokens > 0 {
		args = append(args, "--image-min-tokens", strconv.Itoa(s.c.Tokens))
	}
	if s.c.Threads > 0 {
		args = append(args, "-t", strconv.Itoa(s.c.Threads))
	}
	folder, err := os.MkdirTemp("", "look-")
	if err != nil {
		return err
	}
	s.folder = folder
	s.key = rand.Text()
	env := append(s.env[:len(s.env):len(s.env)], "LLAMA_API_KEY="+s.key)
	network, address, offline := "unix", filepath.Join(folder, "s.sock"), true
	if runtime.GOOS == "windows" {
		// No socket files there. Only this computer can connect, and only with the key.
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		network, address, offline = "tcp", l.Addr().String(), false
		l.Close()
		host, port, _ := net.SplitHostPort(address)
		args = append(args, "--host", host, "--port", port)
	} else {
		args = append(args, "--host", address)
	}
	// Every connection goes to the server, whatever the address says.
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if s.daemon, err = tools.StartDaemon(offline, env, s.command[0], args...); err != nil {
		s.stop()
		return fmt.Errorf("the model server does not start: %w", err)
	}
	s.served = 0
	ctx, cancel := context.WithTimeout(ctx, s.c.Load)
	defer cancel()
	for {
		if s.healthy(ctx) {
			break
		}
		select {
		case <-ctx.Done():
			s.stop()
			return errors.New("the model did not load in time")
		case <-s.daemon.Done():
			log := s.daemon.Log()
			s.stop()
			if graphicsMemory.MatchString(log) {
				return fmt.Errorf("%w: the model does not fit on the graphics card", ErrShort)
			}
			return errors.New("the model server stopped while loading the model")
		case <-time.After(50 * time.Millisecond):
		}
	}
	s.count(func(t *Stats) {
		t.Starts++
		t.LoadMS += time.Since(begin).Milliseconds()
		t.Device, t.Offline = device, s.daemon.Offline
	})
	return nil
}

func (s *Server) request(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://model"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("Content-Type", "application/json")
	return s.client.Do(req)
}

func (s *Server) healthy(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := s.request(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode == http.StatusOK
}

func (s *Server) send(ctx context.Context, p ai.Prompt) (ai.Reply, error) {
	type m = map[string]any
	var parts []m
	for _, i := range p.Images {
		parts = append(parts, m{"type": "image_url", "image_url": m{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(i)}})
	}
	parts = append(parts, m{"type": "text", "text": p.User})
	messages := []m{{"role": "user", "content": parts}}
	if p.System != "" {
		messages = append([]m{{"role": "system", "content": p.System}}, messages...)
	}
	limit := p.MaxTokens
	if limit == 0 {
		limit = answerTokens
	}
	body := m{"messages": messages, "max_tokens": limit, "temperature": 0, "seed": 1, "cache_prompt": false, "stream": false,
		"repeat_penalty": 1, "presence_penalty": 0, "frequency_penalty": 0}
	if s.model.Thinks {
		body["chat_template_kwargs"] = m{"enable_thinking": false}
	}
	if p.Schema != nil {
		body["response_format"] = m{"type": "json_schema", "json_schema": m{"name": "answer", "strict": true, "schema": p.Schema}}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return ai.Reply{}, err
	}
	begin := time.Now()
	limited, cancel := context.WithTimeout(ctx, s.c.Timeout)
	defer cancel()
	late := func(err error) error {
		if ctx.Err() == nil && limited.Err() != nil {
			return TimedOut
		}
		return err
	}
	resp, err := s.request(limited, http.MethodPost, "/v1/chat/completions", bytes.NewReader(data))
	if err != nil {
		return ai.Reply{}, late(errors.New("the model server broke the connection"))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, noAnswers+1))
	if err != nil {
		return ai.Reply{}, late(errors.New("the model server broke the connection"))
	}
	if resp.StatusCode == http.StatusBadRequest {
		return ai.Reply{}, TooLarge
	}
	if resp.StatusCode >= http.StatusInternalServerError {
		return ai.Reply{}, errors.New("the model server failed") // its state is unknown
	}
	var out struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   string
				ToolCalls json.RawMessage `json:"tool_calls"`
			}
		}
		Timings struct {
			In    int     `json:"prompt_n"`
			Read  float64 `json:"prompt_ms"`
			Out   int     `json:"predicted_n"`
			Write float64 `json:"predicted_ms"`
		}
	}
	if resp.StatusCode != http.StatusOK || len(raw) > noAnswers || json.Unmarshal(raw, &out) != nil || len(out.Choices) != 1 {
		return ai.Reply{}, Unusable
	}
	ms := func(f float64) time.Duration { return time.Duration(f * float64(time.Millisecond)) }
	r := ai.Reply{In: out.Timings.In, Out: out.Timings.Out, Read: ms(out.Timings.Read), Write: ms(out.Timings.Write), Total: time.Since(begin)}
	c := out.Choices[0]
	if c.Finish != "stop" || len(c.Message.ToolCalls) > 0 && string(c.Message.ToolCalls) != "null" && string(c.Message.ToolCalls) != "[]" {
		return r, Unusable
	}
	r.Text = c.Message.Content
	return r, nil
}

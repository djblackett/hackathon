package tools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime/metrics"
	"time"
)

// parserMemory is the limit that Windows enforces for a parser of this program.
// WatchParserMemory stops it much earlier, unless it allocates faster than that
// can look. Linux has no such limit for a Go program, see leash.
const parserMemory = 1 << 30

// Parser is a persistent child process that answers one JSON request at a
// time. By default it is this program, started with Flag. Command names
// another program instead, such as an optional recognition engine.
type Parser struct {
	Flag    string
	Command []string
	Env     []string // added to the restricted environment
	// Answer limits the bytes of one answer, as a parser that a file has taken
	// over could send without end. Zero sets no limit.
	Answer  int64
	cmd     *exec.Cmd
	leash   *leash // a new one for every child, so a late cancel can't end the next
	send    *json.Encoder
	receive *json.Decoder
	output  *io.LimitedReader
}

func (p *Parser) Close() {
	if p.cmd != nil {
		p.leash.end(p.cmd)
		_ = p.cmd.Wait()
		p.leash.drop()
		p.cmd = nil
	}
}

func (p *Parser) start() error {
	run := p.Command
	memory := uint64(0) // other programs may hold large models
	if len(run) == 0 {
		memory = parserMemory
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		run = []string{exe, p.Flag}
	}
	cmd := exec.Command(run[0], run[1:]...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "GORACE=atexit_sleep_ms=0", "GOMEMLIMIT=256MiB"}
	cmd.Env = append(cmd.Env, p.Env...)
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return err
	}
	isolate(cmd)
	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return err
	}
	l := &leash{}
	if err := l.adopt(cmd, memory); err != nil {
		l.end(cmd)
		_ = cmd.Wait()
		l.drop()
		return err
	}
	p.cmd, p.leash = cmd, l
	p.output = &io.LimitedReader{R: output}
	p.send = json.NewEncoder(input)
	p.receive = json.NewDecoder(p.output)
	return nil
}

// Call is serialized by the owning worker. Kill the parser on timeout and
// reap it synchronously before the next request can start another child.
func (p *Parser) Call(ctx context.Context, timeout time.Duration, in, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.cmd == nil {
		if err := p.start(); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	p.output.N = math.MaxInt64
	if p.Answer > 0 {
		p.output.N = p.Answer
	}
	cmd, l := p.cmd, p.leash
	stop := context.AfterFunc(ctx, func() { l.end(cmd) })
	err := p.send.Encode(in)
	if err == nil {
		err = p.receive.Decode(out)
	}
	if !stop() || err != nil {
		p.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("parser exited unexpectedly")
	}
	return nil
}

// WatchParserMemory provides a second line of defense for parsers whose
// libraries allocate before returning a page. Only call inside parser workers.
// This is a sampled Go memory watchdog, not a process or OS memory limit.
func WatchParserMemory() {
	go func() {
		samples := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			metrics.Read(samples)
			if samples[0].Value.Uint64()-samples[1].Value.Uint64() > 384<<20 {
				os.Exit(3)
			}
		}
	}()
}

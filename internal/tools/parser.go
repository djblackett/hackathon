package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime/metrics"
	"time"
)

// Parser is a persistent child process that answers one JSON request at a
// time. By default it is this program, started with Flag. Command names
// another program instead, such as an optional recognition engine.
type Parser struct {
	Flag    string
	Command []string
	Env     []string // added to the restricted environment
	cmd     *exec.Cmd
	send    *json.Encoder
	receive *json.Decoder
}

func (p *Parser) Close() {
	if p.cmd != nil {
		terminate(p.cmd)
		_ = p.cmd.Wait()
		p.cmd = nil
	}
}

func (p *Parser) start() error {
	run := p.Command
	if len(run) == 0 {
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
	p.cmd = cmd
	p.send = json.NewEncoder(input)
	p.receive = json.NewDecoder(output)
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
	cmd := p.cmd
	stop := context.AfterFunc(ctx, func() { terminate(cmd) })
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

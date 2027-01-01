package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

type boundedOutput struct {
	buf   bytes.Buffer
	limit int
}

func (b *boundedOutput) Write(data []byte) (int, error) {
	if b.buf.Len()+len(data) > b.limit {
		return 0, fmt.Errorf("tool output limit exceeded")
	}
	return b.buf.Write(data)
}

type CommandResult struct {
	Stdout []byte
	Stderr []byte
	// Warned means that the program wrote to its error output. What it wrote can
	// quote the file, so it isn't kept.
	Warned bool
}

func Run(ctx context.Context, timeout time.Duration, name string, args ...string) (CommandResult, error) {
	return Command{Name: name, Args: args}.Run(ctx, timeout)
}

// Command is a bounded external tool call. Input goes to standard input, which
// avoids writing private content to temporary files.
type Command struct {
	Name  string
	Args  []string
	Input []byte
	Env   []string // added to the restricted environment
	Limit int      // output bytes per stream, 8 MiB when zero
	// Memory limits what the program may allocate on Windows and Linux, in bytes.
	// Zero sets no limit.
	Memory uint64
}

func (c Command) Run(ctx context.Context, timeout time.Duration) (CommandResult, error) {
	name := c.Name
	if c.Limit <= 0 {
		c.Limit = 8 << 20
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, c.Args...)
	cmd.WaitDelay = time.Second
	isolate(cmd)
	var l leash
	cmd.Cancel = func() error { l.end(cmd); return nil }
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "LANG=C"}
	cmd.Env = append(cmd.Env, c.Env...)
	if c.Input != nil {
		cmd.Stdin = bytes.NewReader(c.Input)
	}
	stdout, stderr := boundedOutput{limit: c.Limit}, boundedOutput{limit: c.Limit}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Start()
	if err == nil {
		if err = l.adopt(cmd, c.Memory); err != nil {
			l.end(cmd)
			_ = cmd.Wait()
		} else {
			err = cmd.Wait()
		}
		l.drop()
	}
	if ctx.Err() == context.DeadlineExceeded {
		return CommandResult{Stdout: stdout.buf.Bytes(), Stderr: nil}, fmt.Errorf("%s timed out after %s", name, timeout)
	}
	if err != nil {
		return CommandResult{Stdout: stdout.buf.Bytes(), Stderr: nil}, err
	}
	return CommandResult{Stdout: stdout.buf.Bytes(), Stderr: nil, Warned: stderr.buf.Len() > 0}, nil
}

package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

type boundedOutput struct{ buf bytes.Buffer }

func (b *boundedOutput) Write(data []byte) (int, error) {
	if b.buf.Len()+len(data) > 8<<20 {
		return 0, fmt.Errorf("tool output limit exceeded")
	}
	return b.buf.Write(data)
}

type CommandResult struct {
	Stdout []byte
	Stderr []byte
}

func Run(ctx context.Context, timeout time.Duration, name string, args ...string) (CommandResult, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	isolate(cmd)
	cmd.Cancel = func() error { terminate(cmd); return nil }
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "LANG=C"}
	var stdout boundedOutput
	var stderr boundedOutput
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return CommandResult{Stdout: stdout.buf.Bytes(), Stderr: nil}, fmt.Errorf("%s timed out after %s", name, timeout)
	}
	if err != nil {
		return CommandResult{Stdout: stdout.buf.Bytes(), Stderr: nil}, err
	}
	return CommandResult{Stdout: stdout.buf.Bytes(), Stderr: nil}, nil
}

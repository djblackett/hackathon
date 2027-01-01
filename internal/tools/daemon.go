package tools

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Daemon is a long-running helper program, such as a model server. It never
// outlives this process on Linux and Windows, and Stop always reaps it.
type Daemon struct {
	// Offline reports that the program runs in a network namespace without any
	// device, so that it cannot reach another computer whatever it tries.
	Offline bool

	cmd   *exec.Cmd
	leash leash
	log   tail
	done  chan struct{}
}

// tail keeps the end of a program's output. It is only used to tell why the
// program stopped, and is never shown.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

const tailSize = 16 << 10

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if n := len(t.buf) - tailSize; n > 0 {
		t.buf = append(t.buf[:0], t.buf[n:]...)
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// StartDaemon starts a program with a restricted environment. With offline it
// is cut off from the network where the system allows that; see Offline.
func StartDaemon(offline bool, env []string, name string, args ...string) (*Daemon, error) {
	start := func(offline bool) (*Daemon, error) {
		d := &Daemon{Offline: offline, done: make(chan struct{})}
		d.cmd = exec.Command(name, args...)
		d.cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "LANG=C"}, env...)
		d.cmd.Stdout, d.cmd.Stderr = &d.log, &d.log
		d.cmd.WaitDelay = time.Second
		isolate(d.cmd)
		if offline && !cutOff(d.cmd) {
			return nil, errors.ErrUnsupported
		}
		if err := d.cmd.Start(); err != nil {
			return nil, err
		}
		if err := d.leash.adopt(d.cmd, 0); err != nil {
			d.leash.end(d.cmd)
			_ = d.cmd.Wait()
			d.leash.drop()
			return nil, err
		}
		go func() { _ = d.cmd.Wait(); d.leash.drop(); close(d.done) }()
		return d, nil
	}
	if offline {
		if d, err := start(true); err == nil {
			return d, nil
		}
	}
	return start(false)
}

func (d *Daemon) PID() int              { return d.cmd.Process.Pid }
func (d *Daemon) Done() <-chan struct{} { return d.done }

// Log returns the last output of the program. It may hold private text.
func (d *Daemon) Log() string { return d.log.String() }

// Stop kills the program and waits until it is gone.
func (d *Daemon) Stop() {
	select {
	case <-d.done:
	default:
		d.leash.end(d.cmd)
		<-d.done
	}
}

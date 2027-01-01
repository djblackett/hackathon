//go:build amd64 && !cgo

package contain

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const onWindows = false

func allowed(policy, string) bool { return false }

func links(t *testing.T, dir, secret string, a *attempts) {
	link := filepath.Join(dir, "link")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(link); err == nil {
		t.Error("followed a link")
	}
	through := filepath.Join(dir, "way")
	if err := os.Symlink(filepath.Dir(secret), through); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(filepath.Join(through, filepath.Base(secret))); err == nil {
		t.Error("followed a link on the way")
	}
	a.Read = append(a.Read, link, "/etc/passwd", "/proc/self/maps")
}

// trySystem uses system calls directly, as code in a parser could.
func (a attempts) trySystem(o outcome) {
	for name, n := range map[string][2]uintptr{
		"socket inet udp": {unix.AF_INET, unix.SOCK_DGRAM}, "socket inet6 udp": {unix.AF_INET6, unix.SOCK_DGRAM},
		"socket inet tcp": {unix.AF_INET, unix.SOCK_STREAM}, "socket unix": {unix.AF_UNIX, unix.SOCK_STREAM},
		"socket netlink": {unix.AF_NETLINK, unix.SOCK_RAW}, "socket vsock": {unix.AF_VSOCK, unix.SOCK_STREAM},
	} {
		fd, err := unix.Socket(int(n[0]), int(n[1]), 0)
		if err == nil {
			unix.Close(fd)
		}
		o.put("system "+name, err)
	}
	_, err := unix.MemfdCreate("x", 0)
	o.put("system memfd", err)
	o.put("system ptrace", unix.PtraceAttach(os.Getppid()))
	o.put("system kill", unix.Kill(os.Getppid(), 0))
	_, err = unix.FcntlInt(0, unix.F_SETOWN, os.Getppid())
	o.put("system owner of signals", err)
	_, err = unix.FcntlInt(0, unix.F_SETSIG, int(unix.SIGKILL))
	o.put("system kind of signal", err)
	_, _, e := unix.Syscall6(unix.SYS_PROCESS_VM_READV, uintptr(os.Getppid()), 0, 0, 0, 0, 0)
	o.put("system read memory of the broker", none(e))
	_, _, e = unix.Syscall(unix.SYS_IO_URING_SETUP, 1, 0, 0)
	o.put("system io_uring", none(e))
	// Every descriptor that is open, found without /proc.
	if a.Input != "" {
		open := []string{}
		for fd := range 64 {
			var st unix.Stat_t
			if unix.Fstat(fd, &st) == nil {
				open = append(open, fmt.Sprintf("%d:%#o", fd, st.Mode&unix.S_IFMT))
			}
		}
		o["descriptors"] = strings.Join(open, " ")
	}
}

func none(e unix.Errno) error {
	if e == 0 {
		return nil
	}
	return e
}

func contents(t *testing.T, in *input) string {
	b := make([]byte, in.size+1)
	n, _ := in.f.ReadAt(b, 0)
	if _, err := in.f.WriteAt([]byte("x"), 0); err == nil {
		t.Error("the sealed input can be changed")
	}
	if err := in.f.Truncate(0); err == nil {
		t.Error("the sealed input can be cut")
	}
	return string(b[:n])
}

func nothingLeft(t *testing.T) {
	list, err := os.ReadDir(os.TempDir())
	if err != nil || len(list) > 0 {
		t.Error("left", list, err)
	}
}

func fresh(t *testing.T) { t.Setenv("TMPDIR", t.TempDir()) }

// A descriptor that the program got from whoever started it stays with it.
func TestInheritedDescriptor(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	p := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(p, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(p, unix.O_RDONLY, 0) // without O_CLOEXEC
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	high, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD, 40)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(high)
	image := policies[Image]
	o := ask(t, &image, attempts{Input: "probe.txt"}, "held")
	t.Log(o["descriptors"])
	if strings.Contains(o["descriptors"], fmt.Sprintf("%#o", unix.S_IFREG)) {
		t.Error("the worker holds a file")
	}
}

// Ending the program in any way ends its worker, and its memory with it.
func TestBrokerEnds(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	fresh(t)
	exe, _ := os.Executable()
	for _, how := range []string{"kill", "crash"} {
		cmd := exec.Command(exe, "broker", how)
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, _ := bufio.NewReader(out).ReadString('\n')
		if line != "running\n" {
			t.Fatal(line)
		}
		var child int
		if how == "kill" {
			b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", cmd.Process.Pid, cmd.Process.Pid))
			list, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", cmd.Process.Pid))
			for _, p := range list {
				c, _ := os.ReadFile(p)
				b = append(b, c...)
			}
			if f := strings.Fields(string(b)); len(f) > 0 {
				child, _ = strconv.Atoi(f[0])
			}
			if child == 0 {
				t.Fatal("no worker")
			}
			cmd.Process.Kill()
		}
		cmd.Wait()
		for begin := time.Now(); child != 0 && unix.Kill(child, 0) == nil; time.Sleep(time.Millisecond) {
			if time.Since(begin) > 10*time.Second {
				t.Fatal("the worker stayed")
			}
		}
	}
	nothingLeft(t)
}

// A start without the restrictions has to be told as such.
func TestNoSilentStart(t *testing.T) {
	exe, _ := os.Executable()
	for _, where := range []string{"9:4:x", "0:-1:x", "3", "3:99999999999:x"} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		cmd := exec.CommandContext(ctx, exe, checkFlag)
		cmd.Env = []string{inputEnv + "=" + where}
		out, err := cmd.Output()
		cancel()
		var x *exec.ExitError
		if !errors.As(err, &x) || x.ExitCode() != badStart || len(out) > 0 {
			t.Errorf("%q: %v %q", where, err, out)
		}
	}
}

// fault ends the process as broken machine code does.
func fault() { unix.Kill(os.Getpid(), unix.SIGABRT) }

// Nothing of a document may be written when a worker crashes. A process that
// can't be dumped is the only thing that holds for every setting of the system.
func TestNoDump(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	exe, _ := os.Executable()
	in, err := seal([]byte("held"), "check")
	if err != nil {
		t.Fatal(err)
	}
	defer in.close()
	r, w, _ := os.Pipe()
	defer r.Close()
	cmd := exec.Command(exe, probeFlag)
	cmd.Env = []string{inputEnv + "=3:4:check"}
	cmd.ExtraFiles = []*os.File{in.f}
	cmd.Stdin = strings.NewReader(`{"say":"sleep"}`)
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	defer cmd.Wait()
	defer cmd.Process.Kill()
	if b := make([]byte, 5); true {
		if _, err := r.Read(b); err != nil || string(b) != "awake" {
			t.Fatal(string(b), err)
		}
	}
	// Linux gives the files of such a process to root.
	var st unix.Stat_t
	if err := unix.Stat(fmt.Sprintf("/proc/%d/mem", cmd.Process.Pid), &st); err != nil || os.Getuid() != 0 && st.Uid != 0 {
		t.Error("it can be dumped", err, st.Uid)
	}
}

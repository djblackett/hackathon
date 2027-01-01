//go:build linux && amd64 && !cgo

package contain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// landlockNeeded is the version that also covers connections, abstract sockets
// and signals. It came with Linux 6.12.
const landlockNeeded = 6

func landlock() (int, error) {
	abi, _, e := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if e != 0 {
		return 0, e
	}
	return int(abi), nil
}

func supported(c Capability) string {
	if c == PDF {
		return "the renderer for pages, Poppler, can't run under these restrictions"
	}
	if abi, err := landlock(); err != nil || abi < landlockNeeded {
		return fmt.Sprintf("this kernel has Landlock version %d, and %d is needed", abi, landlockNeeded)
	}
	return missing()
}

// Absolute, beneath /, with no symlink or mount transitions. O_NONBLOCK
// prevents a FIFO from holding the broker before fstat.
func openSource(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errRefused
	}
	root, err := unix.Open("/", unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer unix.Close(root)
	fd, err := unix.Openat2(root, strings.TrimPrefix(path, "/"), &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_NONBLOCK | unix.O_CLOEXEC | unix.O_NOCTTY,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 || st.Size > maxInput {
		unix.Close(fd)
		return nil, errRefused
	}
	return os.NewFile(uintptr(fd), path), nil
}

// input is a memory file without a name. The kernel frees it with the last
// process that holds it, however that ends.
type input struct {
	f    *os.File
	size int64
	name string
}

func (in *input) close() { in.f.Close() }

func fill(size int64, name string, write func([]byte) error) (_ *input, err error) {
	fd, err := unix.MemfdCreate("review-input", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING|unix.MFD_NOEXEC_SEAL)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "input")
	defer func() {
		if err != nil {
			f.Close()
		}
	}()
	if err := f.Truncate(size); err != nil {
		return nil, err
	}
	var b []byte
	if size > 0 {
		if b, err = unix.Mmap(fd, 0, int(size), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED); err != nil {
			return nil, err
		}
	}
	err = write(b)
	if size > 0 {
		err = errors.Join(err, unix.Munmap(b))
	}
	if err != nil {
		return nil, err
	}
	// From here on not even this process can change it.
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_ADD_SEALS, unix.F_SEAL_SEAL|unix.F_SEAL_SHRINK|unix.F_SEAL_GROW|unix.F_SEAL_WRITE); err != nil {
		return nil, err
	}
	return &input{f, size, name}, nil
}

func view(fd uintptr, size int) ([]byte, error) {
	defer unix.Close(int(fd))
	if size == 0 {
		return nil, nil
	}
	return unix.Mmap(int(fd), 0, size, unix.PROT_READ, unix.MAP_PRIVATE)
}

// box needs nothing on Linux, as a worker restricts itself before it reads.
type box struct{}

func open() (*box, error) { return &box{}, nil }

func (*box) close() {}

func (*box) run(ctx context.Context, p policy, args []string, message any, in *input) ([]byte, error) {
	if p.flag == "" {
		return nil, ErrUnsupported
	}
	input, err := encode(message)
	if err != nil {
		return nil, err
	}
	exe, err := program()
	if err != nil {
		return nil, start(err)
	}
	// Go closes its own files in a child, but not those that this program got
	// from whoever started it.
	if err := unix.CloseRange(3, math.MaxUint32, unix.CLOSE_RANGE_CLOEXEC); err != nil {
		return nil, start(err)
	}
	cmd := exec.CommandContext(ctx, exe, append([]string{p.flag}, args...)...)
	cmd.Dir = "/"
	// The second setting keeps the runtime of Go from holding a file of the
	// system open to watch the number of processors.
	cmd.Env = []string{fmt.Sprintf("%s=3:%d:%s", inputEnv, in.size, in.name), "GOMEMLIMIT=256MiB", "GODEBUG=containermaxprocs=0,updatemaxprocs=0"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.ExtraFiles = []*os.File{in.f}
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, start(err)
	}
	if err = cmd.Start(); err != nil {
		return nil, start(err)
	}
	data, err := io.ReadAll(io.LimitReader(out, p.answer+1))
	if err != nil || int64(len(data)) > p.answer {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, errors.New("invalid worker output")
	}
	if err = cmd.Wait(); cmd.ProcessState.ExitCode() == badStart {
		return nil, start(errors.New("the worker could not restrict itself"))
	}
	return data, err
}

// restrict runs in the worker, which already holds its input. So it grants no
// file at all. The static build is required because AllThreadsSyscall can't
// cover threads that libc has made.
func restrict() error {
	for what, most := range map[int]uint64{unix.RLIMIT_AS: 2 << 30, unix.RLIMIT_CORE: 0, unix.RLIMIT_FSIZE: 0, unix.RLIMIT_NOFILE: 64} {
		if err := unix.Setrlimit(what, &unix.Rlimit{Cur: most, Max: most}); err != nil {
			return err
		}
	}
	// A crash must not write memory with parts of the document anywhere. The
	// limit above doesn't stop a system that pipes dumps to a program.
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return err
	}
	if abi, err := landlock(); err != nil || abi < landlockNeeded {
		return ErrUnsupported
	}
	attr := unix.LandlockRulesetAttr{Handled_access_fs: 0xffff, Handled_access_net: 3, Scoped: unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET | unix.LANDLOCK_SCOPE_SIGNAL}
	fd, _, e := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), 24, 0)
	if e != 0 {
		return e
	}
	defer unix.Close(int(fd))
	if _, _, e = syscall.AllThreadsSyscall(unix.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0); e != 0 {
		return e
	}
	if _, _, e = syscall.AllThreadsSyscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); e != 0 {
		return e
	}
	return filter()
}

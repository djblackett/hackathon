package tools

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

// Linux limits addresses, and a Go program reserves far more than it uses, so
// a parser of this program only has WatchParserMemory.
const parserMemory = 0

func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

// leash ends a child together with its process group.
type leash struct {
	mu   sync.Mutex
	gone bool // the number of the process may belong to another one now
}

// adopt limits the address space of a child that has just started, and of what
// it starts later. That is for programs such as pdftoppm only: Go reserves far
// more addresses than it uses. 0 means no limit.
func (*leash) adopt(cmd *exec.Cmd, memory uint64) error {
	if memory == 0 {
		return nil
	}
	limit := syscall.Rlimit{Cur: memory, Max: memory}
	if _, _, err := syscall.RawSyscall6(syscall.SYS_PRLIMIT64, uintptr(cmd.Process.Pid), syscall.RLIMIT_AS, uintptr(unsafe.Pointer(&limit)), 0, 0, 0); err != 0 && err != syscall.ESRCH { // it may have ended already
		return err
	}
	return nil
}

func (l *leash) end(cmd *exec.Cmd) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.gone {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// drop is called after the child was waited for.
func (l *leash) drop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone = true
}

// cutOff puts the child into its own network namespace. That needs a user
// namespace, which some systems forbid; starting it then fails.
func cutOff(cmd *exec.Cmd) bool {
	cmd.SysProcAttr.Cloneflags |= syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET
	cmd.SysProcAttr.UidMappings = []syscall.SysProcIDMap{{ContainerID: os.Getuid(), HostID: os.Getuid(), Size: 1}}
	cmd.SysProcAttr.GidMappings = []syscall.SysProcIDMap{{ContainerID: os.Getgid(), HostID: os.Getgid(), Size: 1}}
	return true
}

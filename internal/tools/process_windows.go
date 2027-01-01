package tools

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32   = syscall.NewLazyDLL("kernel32.dll")
	createJob  = kernel32.NewProc("CreateJobObjectW")
	setJob     = kernel32.NewProc("SetInformationJobObject")
	assignJob  = kernel32.NewProc("AssignProcessToJobObject")
	createPort = kernel32.NewProc("CreateIoCompletionPort")
	postStatus = kernel32.NewProc("PostQueuedCompletionStatus")
	nextStatus = kernel32.NewProc("GetQueuedCompletionStatus")
	terminate  = kernel32.NewProc("TerminateJobObject")
)

const (
	createNoWindow = 0x08000000

	completionPort = 7 // JobObjectAssociateCompletionPortInformation
	extendedLimits = 9 // JobObjectExtendedLimitInformation
	limitJobMemory = 0x200
	limitKillAll   = 0x2000 // when the last handle of the job is closed

	memoryReached = 10 // JOB_OBJECT_MSG_JOB_MEMORY_LIMIT
	stopWatching  = 1 << 16

	processSetQuota = 0x100
)

// parserMemory is the limit that Windows enforces for a parser of this program.
// WatchParserMemory stops it much earlier, unless it allocates faster than that
// can look.
const parserMemory = 1 << 30

// limits is JOBOBJECT_EXTENDED_LIMIT_INFORMATION.
type limits struct {
	ProcessTime, JobTime int64
	Flags                uint32
	MinSet, MaxSet       uintptr
	Processes            uint32
	Affinity             uintptr
	Priority, Scheduling uint32
	IO                   [6]uint64
	ProcessMemory        uintptr
	JobMemory            uintptr
	PeakProcess, PeakJob uintptr
}

// isolate keeps a console program from opening a window of its own, which it
// would do if this program has none.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// leash ends a child together with everything that it started. Windows closes
// the handle when this process ends in any way, and that ends them as well.
type leash struct {
	mu      sync.Mutex
	job     syscall.Handle
	port    syscall.Handle
	watched chan struct{}
}

// adopt puts a child that has just started on the leash. Memory limits what it
// and its children may commit together, 0 means no limit. This comes a moment
// after the start, so a child must not start others before it is given work.
func (l *leash) adopt(cmd *exec.Cmd, memory uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	h, _, err := createJob.Call(0, 0)
	if h == 0 {
		return err
	}
	job := syscall.Handle(h)
	set := limits{Flags: limitKillAll}
	if memory > 0 {
		set.Flags |= limitJobMemory
		set.JobMemory = uintptr(memory)
	}
	if r, _, err := setJob.Call(h, extendedLimits, uintptr(unsafe.Pointer(&set)), unsafe.Sizeof(set)); r == 0 {
		syscall.CloseHandle(job)
		return err
	}
	// The number cannot belong to another process yet, as cmd holds a handle.
	child, err := syscall.OpenProcess(processSetQuota|syscall.PROCESS_TERMINATE|syscall.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		syscall.CloseHandle(job)
		return err
	}
	defer syscall.CloseHandle(child)
	if r, _, err := assignJob.Call(h, uintptr(child)); r == 0 {
		syscall.CloseHandle(job)
		if s, _ := syscall.WaitForSingleObject(child, 0); s == syscall.WAIT_OBJECT_0 || memory == 0 {
			return nil // it has ended already, or runs as it did before there were jobs
		}
		return err
	}
	l.job = job
	if memory > 0 {
		l.watch()
	}
	return nil
}

// watch ends the child when it reaches its memory limit. Windows only refuses
// it more memory, and a Go program may hang after that instead of ending.
// Without the watch, the time limit of the work still ends it.
func (l *leash) watch() {
	h, _, _ := createPort.Call(uintptr(syscall.InvalidHandle), 0, 0, 1)
	if h == 0 {
		return
	}
	port := syscall.Handle(h)
	join := struct{ key, port uintptr }{port: uintptr(port)}
	if r, _, _ := setJob.Call(uintptr(l.job), completionPort, uintptr(unsafe.Pointer(&join)), unsafe.Sizeof(join)); r == 0 {
		syscall.CloseHandle(port)
		return
	}
	job, done := l.job, make(chan struct{})
	l.port, l.watched = port, done
	go func() {
		defer close(done)
		for {
			var what uint32
			var key, process uintptr // the syscall package has a pointer for the last one, which it isn't here
			if r, _, _ := nextStatus.Call(uintptr(port), uintptr(unsafe.Pointer(&what)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&process)), syscall.INFINITE); r == 0 || what == stopWatching {
				return
			}
			if what == memoryReached {
				_, _, _ = terminate.Call(uintptr(job), 1)
			}
		}
	}()
}

// end kills the child and all its children.
func (l *leash) end(cmd *exec.Cmd) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.job != 0 {
		_, _, _ = terminate.Call(uintptr(l.job), 1)
	}
	_ = cmd.Process.Kill()
}

// drop is called after the child was waited for. Children that it left behind
// end now.
func (l *leash) drop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.watched != nil {
		if r, _, _ := postStatus.Call(uintptr(l.port), stopWatching, 0, 0); r == 0 {
			syscall.CloseHandle(l.port) // ends the wait as well
			l.port = 0
		}
		<-l.watched
		if l.port != 0 {
			syscall.CloseHandle(l.port)
		}
		l.port, l.watched = 0, nil
	}
	if l.job != 0 {
		syscall.CloseHandle(l.job)
		l.job = 0
	}
}

func cutOff(cmd *exec.Cmd) bool { return false }

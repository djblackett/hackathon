package resources

import (
	"context"
	"syscall"
	"unsafe"
)

var (
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	memoryStatus = kernel32.NewProc("GlobalMemoryStatusEx")
	diskFree     = kernel32.NewProc("GetDiskFreeSpaceExW")
	processInfo  = kernel32.NewProc("K32GetProcessMemoryInfo")
)

func WSL() bool { return false }

func (f *Free) system(_ context.Context, dir string) {
	m := struct {
		size, load                                                                          uint32
		totalPhys, freePhys, totalPage, freePage, totalVirtual, freeVirtual, freeExtVirtual uint64
	}{size: 64}
	if ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&m))); ok != 0 {
		f.Memory, f.Commit = int(m.freePhys>>20), int(m.freePage>>20)
	}
	if dir == "" {
		return
	}
	var free uint64
	if p, err := syscall.UTF16PtrFromString(dir); err == nil {
		if ok, _, _ := diskFree.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0); ok != 0 {
			f.Disk = int(free >> 20)
		}
	}
}

// Process returns the memory a process holds in RAM.
func Process(pid int) int {
	const query = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION
	h, err := syscall.OpenProcess(query, false, uint32(pid))
	if err != nil {
		return Unknown
	}
	defer syscall.CloseHandle(h)
	c := struct {
		size, faults uint32
		peak, now    uintptr
		rest         [6]uintptr
	}{}
	c.size = uint32(unsafe.Sizeof(c))
	if ok, _, _ := processInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.size)); ok == 0 {
		return Unknown
	}
	return int(c.now >> 20)
}

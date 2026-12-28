package resources

import (
	"context"
	"os"
	"strconv"
	"strings"
	"syscall"
)

const (
	powershell = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
	windowsC   = "/mnt/c"
)

// WSL reports whether Linux runs inside Windows.
func WSL() bool {
	b, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(b)), "microsoft")
}

func (f *Free) system(ctx context.Context, dir string) {
	f.Memory = field("/proc/meminfo", "MemAvailable:")
	if dir != "" {
		f.Disk = disk(dir)
	}
	if !WSL() {
		return
	}
	if dir != "" {
		// The virtual disk grows on a Windows drive, normally this one. The page
		// file does too, so a full drive also means less memory.
		f.Disk = least(f.Disk, disk(windowsC))
	}
	if n, err := ask(ctx, powershell, "-NoProfile", "-NonInteractive", "-Command", "[int64]((Get-CimInstance Win32_OperatingSystem).FreeVirtualMemory/1024)"); err == nil {
		f.Commit = n
	}
}

func disk(path string) int {
	var s syscall.Statfs_t
	if syscall.Statfs(path, &s) != nil {
		return Unknown
	}
	return int(s.Bavail * uint64(s.Bsize) >> 20)
}

// Process returns the memory a process holds in RAM.
func Process(pid int) int { return field("/proc/"+strconv.Itoa(pid)+"/status", "VmRSS:") }

// field reads a "Name: 123 kB" line as megabytes.
func field(path, name string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return Unknown
	}
	for l := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(l, name); ok {
			if kb, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB")); err == nil {
				return kb >> 10
			}
		}
	}
	return Unknown
}

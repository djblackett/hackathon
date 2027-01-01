package contain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func resourceProbe() {
	if os.Args[1] != "resources" {
		return
	}
	if os.Args[2] != "memory" {
		h, _ := strconv.ParseUint(os.Args[2], 10, 64)
		// A nonexistent handle may raise STATUS_INVALID_HANDLE here.
		windows.SetEvent(windows.Handle(h))
		return
	}
	size := uintptr(192 << 20)
	addr, err := windows.VirtualAlloc(0, size, windows.MEM_RESERVE|windows.MEM_COMMIT, windows.PAGE_READWRITE)
	if err == nil {
		windows.VirtualFree(addr, 0, windows.MEM_RELEASE)
	}
	fmt.Println("allocated", err == nil)
}

func resources(t *testing.T, sid *windows.SID, worker string) {
	sa := windows.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(sa))
	event, err := windows.CreateEvent(&sa, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(event)
	args := []string{"resources", strconv.FormatUint(uint64(event), 10)}
	_, err = execute(t.Context(), sid, worker, args, nil, 8192, 1<<30)
	if state, e := windows.WaitForSingleObject(event, 0); e != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("event inherited", state, e)
	}
	if err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("event probe: %v", err)
	}
	t.Log("inheritable event unavailable", err)
	args[1] = "memory"
	for _, memory := range []uintptr{512 << 20, 128 << 20} {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		b, e := execute(ctx, sid, worker, args, nil, 4096, memory)
		cancel()
		if e != nil || strings.TrimSpace(string(b)) != fmt.Sprint("allocated ", memory > 192<<20) {
			t.Fatal(e, string(b[:min(len(b), 300)]))
		}
		t.Log(memory, string(b))
	}
}

func TestBoundary(t *testing.T) {
	profile := "Review.Parser." + randomName()
	defer func() {
		if err := deleteProfile(profile); err != nil {
			t.Error(err)
		}
	}()
	sid, err := identity(profile)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := directory(sid)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	exe, _ := os.Executable()
	worker := filepath.Join(dir, "worker.exe")
	if err := install(exe, worker); err != nil {
		t.Fatal(err)
	}
	resources(t, sid, worker)
	boundary(t, dir, func(args []string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
		defer cancel()
		return execute(ctx, sid, worker, args, nil, 4096, 1<<30)
	})
	for _, duration := range []time.Duration{500 * time.Millisecond, 150 * time.Millisecond} {
		ctx, cancel := context.WithTimeout(t.Context(), duration)
		start := time.Now()
		_, err := execute(ctx, sid, worker, []string{"probe"}, nil, 4096, 1<<30)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > duration+2*time.Second {
			t.Fatal(err)
		}
		t.Log("stop and reap", time.Since(start)-duration)
	}
}

// Worker measures on Windows what it costs to have previews made by the desktop
// program itself, started a second time, and compares that with a program that
// holds nothing but the workers, which is this one. See docs/m8b2c.md.
//
//	worker.exe FileReview.exe picture.jpg [runs]
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"golang.org/x/sys/windows"
)

// counters is PROCESS_MEMORY_COUNTERS.
type counters struct {
	size, faults                     uint32
	peakSet, set                     uintptr
	peakPaged, paged, peakPool, pool uintptr
	committed, peakCommitted         uintptr
}

var memory = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

type run struct {
	first, next, end time.Duration
	set, committed   uintptr
	modules          uint32
}

func once(exe, picture string) (r run, err error) {
	cmd := exec.Command(exe, "--internal-preview")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "GOMEMLIMIT=256MiB"}
	in, err := cmd.StdinPipe()
	if err != nil {
		return r, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return r, err
	}
	begin := time.Now()
	if err := cmd.Start(); err != nil {
		return r, err
	}
	defer cmd.Process.Kill()
	send, receive := json.NewEncoder(in), json.NewDecoder(out)
	ask := func() error {
		var said struct{ Status string }
		if err := send.Encode(map[string]any{"path": picture, "side": 1024}); err != nil {
			return err
		}
		if err := receive.Decode(&said); err != nil || said.Status != "whole" {
			return fmt.Errorf("%q: %v", said.Status, err)
		}
		return nil
	}
	if err := ask(); err != nil {
		return r, err
	}
	r.first = time.Since(begin)
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(cmd.Process.Pid))
	if err != nil {
		return r, err
	}
	defer windows.CloseHandle(h)
	c := counters{size: uint32(unsafe.Sizeof(counters{}))}
	if ok, _, err := memory.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.size)); ok == 0 {
		return r, err
	}
	r.set, r.committed = c.peakSet, c.peakCommitted
	var all [512]windows.Handle
	if err := windows.EnumProcessModulesEx(h, &all[0], uint32(unsafe.Sizeof(all)), &r.modules, windows.LIST_MODULES_ALL); err != nil {
		return r, err
	}
	r.modules /= uint32(unsafe.Sizeof(all[0]))
	begin = time.Now()
	if err := ask(); err != nil {
		return r, err
	}
	r.next, begin = time.Since(begin), time.Now()
	in.Close()
	err = cmd.Wait()
	r.end = time.Since(begin)
	return r, err
}

func main() {
	engine.WorkerMain()
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "worker FileReview.exe picture [runs]")
		os.Exit(2)
	}
	runs := 20
	if len(os.Args) > 3 {
		runs, _ = strconv.Atoi(os.Args[3])
	}
	self, err := os.Executable()
	if err != nil {
		panic(err)
	}
	all := map[string][]run{}
	for range runs { // by turns, so that both meet the same load
		for name, exe := range map[string]string{"the program itself": os.Args[1], "a program of its own": self} {
			r, err := once(exe, os.Args[2])
			if err != nil {
				fmt.Fprintln(os.Stderr, name, err)
				os.Exit(1)
			}
			all[name] = append(all[name], r)
		}
	}
	for name, rs := range all {
		of := func(f func(run) float64) string {
			x := make([]float64, len(rs))
			for i, r := range rs {
				x[i] = f(r)
			}
			slices.Sort(x)
			return fmt.Sprintf("%6.1f (most %6.1f)", x[len(x)/2], x[len(x)-1])
		}
		ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
		fmt.Printf("%-21s start and first picture %s ms, next %s ms, end %s ms, peak memory %s MB, committed %s MB, %d modules\n", name,
			of(func(r run) float64 { return ms(r.first) }), of(func(r run) float64 { return ms(r.next) }), of(func(r run) float64 { return ms(r.end) }),
			of(func(r run) float64 { return float64(r.set) / (1 << 20) }), of(func(r run) float64 { return float64(r.committed) / (1 << 20) }), rs[0].modules)
	}
}

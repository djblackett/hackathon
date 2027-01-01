//go:build measure && !server

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// clock doesn't use time.Now, whose steps are too long here.
func clock() float64 {
	var t windows.Filetime
	windows.GetSystemTimePreciseAsFileTime(&t)
	return float64(t.Nanoseconds()) / 1e6
}

// counters is PROCESS_MEMORY_COUNTERS_EX2. Older systems refuse its size.
type counters struct {
	size, faults                                                                   uint32
	peakWorking, working, peakPaged, paged, peakNonPaged, nonPaged, pagefile, peak uintptr
	private, privateWorking                                                        uintptr
	shared                                                                         uint64
}

var memoryInfo = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

// processes lists this program and all below it. Private bytes are what a
// process asked for, whether or not it is in memory at the moment.
func processes() (out []map[string]any) {
	all, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(all)
	below := map[uint32][]windows.ProcessEntry32{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(all, &e); err == nil; err = windows.Process32Next(all, &e) {
		below[e.ParentProcessID] = append(below[e.ParentProcessID], e)
	}
	own := windows.ProcessEntry32{ProcessID: uint32(os.Getpid())}
	copy(own.ExeFile[:], windows.StringToUTF16("FileReview"))
	todo, seen := []windows.ProcessEntry32{own}, map[uint32]bool{}
	for len(todo) > 0 {
		p := todo[0]
		todo = todo[1:]
		if seen[p.ProcessID] {
			continue
		}
		seen[p.ProcessID] = true
		todo = append(todo, below[p.ProcessID]...)
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.ProcessID)
		if err != nil {
			continue
		}
		c := counters{size: uint32(unsafe.Sizeof(counters{}))}
		ok, _, _ := memoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.size))
		windows.CloseHandle(h)
		if ok == 0 {
			continue
		}
		mb := func(n uintptr) float64 { return float64(n) / (1 << 20) }
		out = append(out, map[string]any{"name": windows.UTF16ToString(p.ExeFile[:]), "private": mb(c.private), "working": mb(c.working), "privateWorking": mb(c.privateWorking)})
	}
	return out
}

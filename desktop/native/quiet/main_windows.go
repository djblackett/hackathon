// quiet runs a program on a Windows desktop of its own. That desktop is never
// shown, so the program can't appear on the screen or get the keyboard.
package main

import (
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func main() {
	u := windows.NewLazySystemDLL("user32.dll")
	name := fmt.Sprintf("file-review-%d", os.Getpid())
	h, _, err := u.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))), 0, 0, 0, 0x10000000, 0)
	if h == 0 {
		fmt.Println("no desktop:", err)
		os.Exit(1)
	}
	defer u.NewProc("CloseDesktop").Call(h)
	line := ""
	for i, a := range os.Args[1:] {
		if i > 0 {
			line += " "
		}
		line += syscall.EscapeArg(a)
	}
	si := windows.StartupInfo{Desktop: windows.StringToUTF16Ptr(name), Flags: windows.STARTF_USESTDHANDLES, StdOutput: windows.Handle(os.Stdout.Fd()), StdErr: windows.Handle(os.Stderr.Fd())}
	si.Cb = uint32(unsafe.Sizeof(si))
	windows.SetHandleInformation(si.StdOutput, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT)
	windows.SetHandleInformation(si.StdErr, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT)
	// What it starts ends with it.
	job, _ := windows.CreateJobObject(nil, nil)
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, windows.StringToUTF16Ptr(line), nil, nil, true, windows.CREATE_NO_WINDOW|windows.CREATE_SUSPENDED, nil, nil, &si, &pi); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	windows.AssignProcessToJobObject(job, pi.Process)
	windows.ResumeThread(pi.Thread)
	s, _ := windows.WaitForSingleObject(pi.Process, uint32(85*time.Second/time.Millisecond))
	var code uint32
	windows.GetExitCodeProcess(pi.Process, &code)
	if s != 0 {
		fmt.Println("stopped after 85 s")
		code = 9
	}
	windows.CloseHandle(job)
	os.Exit(int(code))
}

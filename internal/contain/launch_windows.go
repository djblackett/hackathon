package contain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// No loopback exemption or persistent file grant. A new package identity
// for every launch also separates concurrent requests.
func identity(profile string) (*windows.SID, error) {
	name := windows.StringToUTF16Ptr(profile)
	var sid *windows.SID
	derive := windows.NewLazySystemDLL("userenv.dll").NewProc("CreateAppContainerProfile")
	r, _, _ := derive.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	if r != 0 {
		return nil, fmt.Errorf("package SID: %x", r)
	}
	// profile lifetime managed by caller
	defer windows.FreeSid(sid)
	return sid.Copy()
}

func deleteProfile(profile string) error {
	name := windows.StringToUTF16Ptr(profile)
	code, _, _ := windows.NewLazySystemDLL("userenv.dll").NewProc("DeleteAppContainerProfile").Call(uintptr(unsafe.Pointer(name)))
	if code != 0 {
		return fmt.Errorf("delete temporary profile: %x", code)
	}
	return nil
}

func launch(ctx context.Context, job windows.Handle, sid *windows.SID, exe, desktop string, args []string, stdin, stdout windows.Handle) (windows.ProcessInformation, error) {
	var pi windows.ProcessInformation
	list, err := windows.NewProcThreadAttributeList(3)
	if err != nil {
		return pi, err
	}
	defer list.Delete()
	// Atomic assignment covers even the suspended interval if the broker exits.
	const jobList = 0x2000d
	if err = list.Update(jobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return pi, err
	}
	// SECURITY_CAPABILITIES has no capabilities.
	security := struct {
		Package         *windows.SID
		Capabilities    uintptr
		Count, Reserved uint32
	}{Package: sid}
	const securityCapabilities = 0x20009
	if err = list.Update(securityCapabilities, unsafe.Pointer(&security), unsafe.Sizeof(security)); err != nil {
		return pi, err
	}
	handles := [2]windows.Handle{stdin, stdout}
	if err = list.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(handles)); err != nil {
		return pi, err
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: list.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop = windows.StringToUTF16Ptr(desktop)
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = stdin, stdout, stdout
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		return pi, err
	}
	env := windows.StringToUTF16("SystemRoot=" + root)
	env = append(env, windows.StringToUTF16("GOMEMLIMIT=256MiB")...)
	for _, key := range []string{"USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP", "SystemDrive", "windir"} {
		env = append(env, windows.StringToUTF16(key+"="+os.Getenv(key))...)
	}
	env = append(env, 0)
	line := windows.ComposeCommandLine(append([]string{exe}, args...))
	if err := ctx.Err(); err != nil {
		return pi, err
	}
	err = windows.CreateProcess(windows.StringToUTF16Ptr(exe), windows.StringToUTF16Ptr(line), nil, nil, true,
		windows.CREATE_SUSPENDED|windows.CREATE_NO_WINDOW|windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT,
		&env[0], windows.StringToUTF16Ptr(filepath.Join(root, "System32")), &si.StartupInfo, &pi)
	runtime.KeepAlive(security)
	return pi, err
}

// Check the suspended process, before it can receive private work.
func checkToken(process windows.Handle, sid *windows.SID) error {
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	var n uint32
	var flag uint32
	const (
		tokenIsAppContainer  = 29
		tokenCapabilities    = 30
		tokenAppContainerSID = 31
	)
	if err := windows.GetTokenInformation(token, tokenIsAppContainer, (*byte)(unsafe.Pointer(&flag)), 4, &n); err != nil || flag != 1 {
		return errors.New("missing AppContainer token")
	}
	var buf [512]uintptr
	data := (*byte)(unsafe.Pointer(&buf[0]))
	if err := windows.GetTokenInformation(token, tokenCapabilities, data, uint32(unsafe.Sizeof(buf)), &n); err != nil || buf[0] != 0 {
		return fmt.Errorf("unexpected capabilities: %v", err)
	}
	if err := windows.GetTokenInformation(token, tokenAppContainerSID, data, uint32(unsafe.Sizeof(buf)), &n); err != nil || buf[0] == 0 || !sid.Equals(*(**windows.SID)(unsafe.Pointer(data))) {
		return errors.New("unexpected package SID")
	}
	return nil
}

func makeJob(memory uintptr) (windows.Handle, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS | windows.JOB_OBJECT_LIMIT_JOB_MEMORY
	limits.BasicLimitInformation.ActiveProcessLimit = 1
	limits.JobMemoryLimit = memory
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func execute(ctx context.Context, sid *windows.SID, exe string, args []string, input []byte, limit int64, memory uintptr) ([]byte, error) {
	job, err := makeJob(memory)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(job)
	in, send, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	defer send.Close()
	receive, out, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer receive.Close()
	defer out.Close()
	// Duplicate only the two pipe ends. Close the inheritable duplicates
	// immediately after CreateProcess.
	desktop := "review-" + randomName()
	sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;OW)(A;;GA;;;" + sid.String() + ")S:(ML;;NW;;;LW)")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	user := windows.NewLazySystemDLL("user32.dll")
	h, _, err := user.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(desktop))), 0, 0, 0, 0x10000000, uintptr(unsafe.Pointer(&sa)))
	if h == 0 {
		return nil, err
	}
	defer user.NewProc("CloseDesktop").Call(h)
	child, err := start(ctx, job, sid, exe, desktop, args, in, out)
	if err != nil {
		return nil, fmt.Errorf("start restricted process: %w", err)
	}
	defer windows.CloseHandle(child.Process)
	defer windows.CloseHandle(child.Thread)
	defer func() {
		windows.TerminateProcess(child.Process, 1)
		windows.WaitForSingleObject(child.Process, windows.INFINITE)
	}()
	out.Close()
	in.Close()
	if err = checkToken(child.Process, sid); err != nil {
		return nil, err
	}
	if _, err = windows.ResumeThread(child.Thread); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { windows.TerminateJobObject(job, 1); close(done) })
	defer func() {
		if !stop() {
			<-done
		}
	}()
	if _, err = send.Write(input); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	send.Close()
	b, err := io.ReadAll(io.LimitReader(receive, limit+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("invalid worker output")
	}
	if _, err = windows.WaitForSingleObject(child.Process, windows.INFINITE); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var code uint32
	if err = windows.GetExitCodeProcess(child.Process, &code); err != nil {
		return nil, err
	}
	if os.Getenv("REVIEW_JOB_STATS") == "1" {
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		if windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil) == nil {
			fmt.Fprintln(os.Stderr, "peak job bytes", info.PeakJobMemoryUsed)
		}
	}
	if code != 0 {
		return nil, fmt.Errorf("contained worker exited %#x", code)
	}
	return b, nil
}

func start(ctx context.Context, job windows.Handle, sid *windows.SID, exe, desktop string, args []string, in, out *os.File) (windows.ProcessInformation, error) {
	var handles [2]windows.Handle
	process := windows.CurrentProcess()
	for i, f := range []*os.File{in, out} {
		if err := windows.DuplicateHandle(process, windows.Handle(f.Fd()), process, &handles[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return windows.ProcessInformation{}, err
		}
		defer windows.CloseHandle(handles[i])
	}
	return launch(ctx, job, sid, exe, desktop, args, handles[0], handles[1])
}

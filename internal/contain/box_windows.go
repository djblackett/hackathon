package contain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel32      = windows.NewLazySystemDLL("kernel32.dll")
	user32        = windows.NewLazySystemDLL("user32.dll")
	advapi32      = windows.NewLazySystemDLL("advapi32.dll")
	userenv       = windows.NewLazySystemDLL("userenv.dll")
	createProfile = userenv.NewProc("CreateAppContainerProfile")
	deleteProfile = userenv.NewProc("DeleteAppContainerProfile")
)

func supported(c Capability) string {
	if c == PDF {
		if _, err := beside(policies[PDF].beside); err != nil {
			return "ReviewPdf.exe is missing beside the program"
		}
	}
	return missing()
}

// input is a piece of memory without a name. Windows frees it with the last
// process that holds it, however that ends.
type input struct {
	section windows.Handle
	size    int64
	name    string
}

func (in *input) close() {
	if in.section != 0 {
		windows.CloseHandle(in.section)
		in.section = 0
	}
}

func fill(size int64, name string, write func([]byte) error) (_ *input, err error) {
	in := &input{size: size, name: name}
	if size == 0 {
		return in, write(nil)
	}
	// With no descriptor of its own, anybody who gets a read-only handle of a
	// section could open it for writing.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;OW)")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	if in.section, err = windows.CreateFileMapping(windows.InvalidHandle, &sa, windows.PAGE_READWRITE, uint32(size>>32), uint32(size), nil); err != nil {
		return nil, err
	}
	at, err := windows.MapViewOfFile(in.section, windows.FILE_MAP_WRITE, 0, 0, uintptr(size))
	if err != nil {
		in.close()
		return nil, err
	}
	err = errors.Join(write(unsafe.Slice((*byte)(pointer(at)), size)), windows.UnmapViewOfFile(at))
	if err != nil {
		in.close()
		return nil, err
	}
	return in, nil
}

// pointer is for memory that Windows mapped, which the collector doesn't know.
func pointer(at uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&at)) }

func view(section uintptr, size int) ([]byte, error) {
	if size == 0 {
		return nil, nil
	}
	at, err := windows.MapViewOfFile(windows.Handle(section), windows.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		return nil, err
	}
	windows.CloseHandle(windows.Handle(section))
	return unsafe.Slice((*byte)(pointer(at)), size), nil
}

// restrict has nothing to do, as Windows restricts a process from its first
// instruction. The broker has checked that before it let it run.
func restrict() error { return nil }

// box is a container for one request. Its name is random, so workers of two
// requests are strangers to each other.
type box struct {
	name    string
	sid     *windows.SID
	desktop uintptr // of the renderer, as the program itself is on that of the user
}

func open() (*box, error) {
	id, err := session()
	if err != nil {
		return nil, err
	}
	b := &box{name: profilePrefix + id + "." + random()}
	name := windows.StringToUTF16Ptr(b.name)
	var sid *windows.SID
	code, _, _ := createProfile.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	if code != 0 {
		return nil, fmt.Errorf("create a container: %#x", code)
	}
	b.sid, err = sid.Copy()
	windows.FreeSid(sid)
	if err == nil {
		err = b.strip()
	}
	if err != nil {
		b.close()
		return nil, err
	}
	return b, nil
}

// strip takes away the folder and the registry key that Windows gives every
// container to write to. A worker needs neither, and so it can leave nothing.
func (b *box) strip() error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	dir, err := packages()
	if err != nil {
		return err
	}
	set := func(name string, kind windows.SE_OBJECT_TYPE, rights string) error {
		sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;" + rights + ";;;" + user.User.Sid.String() + ")")
		if err != nil {
			return err
		}
		list, _, err := sd.DACL()
		if err != nil {
			return err
		}
		return windows.SetNamedSecurityInfo(name, kind, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil)
	}
	// AC is the folder with a grant of its own, and everything else is in it.
	if err := set(filepath.Join(dir, b.name, "AC"), windows.SE_FILE_OBJECT, "FA"); err != nil {
		return fmt.Errorf("close the folder of a container: %w", err)
	}
	// Windows may make the key only later. Then it must not exist yet.
	key := storageKey + strings.ToLower(b.name)
	if k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE); err == nil {
		k.Close()
		if err := set(`CURRENT_USER\`+key, windows.SE_REGISTRY_KEY, "KA"); err != nil {
			return fmt.Errorf("close the registry key of a container: %w", err)
		}
	} else if !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// close removes the container. If Windows refuses, the next start of the
// program tries again. Nothing of a document can be in it.
func (b *box) close() {
	if b.desktop != 0 {
		user32.NewProc("CloseDesktop").Call(b.desktop)
	}
	if discard(b.name) != nil {
		state.Lock()
		state.left++
		state.Unlock()
	}
}

// Attributes and policies that x/sys doesn't name.
const (
	attrMitigation   = 0x20007
	attrSecurity     = 0x20009
	attrJobs         = 0x2000d
	attrChildren     = 0x2000e
	attrAllPackages  = 0x2000f
	policyWin32k     = 1 << 28
	policyExtensions = 1 << 32
	policyDynamic    = 1 << 36
	policyFonts      = 1 << 48
	policyRemote     = 1 << 52
	policyLowLabel   = 1 << 56
	policySystem32   = 1 << 60

	uiRestrictions = 0xff // handles, clipboard, settings, atoms, desktops, logoff
	dieOnCrash     = windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION
)

func makeJob(memory uint64) (windows.Handle, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var l windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	// Dying at once also keeps the crash reporter from writing a dump, which
	// would hold parts of the document.
	l.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS | windows.JOB_OBJECT_LIMIT_JOB_MEMORY | dieOnCrash
	l.BasicLimitInformation.ActiveProcessLimit = 1
	l.JobMemoryLimit = uintptr(memory)
	ui := uint32(uiRestrictions)
	_, err = windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&l)), uint32(unsafe.Sizeof(l)))
	if err == nil {
		_, err = windows.SetInformationJobObject(h, windows.JobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&ui)), 4)
	}
	if err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

// launch starts a worker that doesn't run yet.
func (b *box) launch(ctx context.Context, job windows.Handle, p policy, exe, desktop string, args, env []string, handles []windows.Handle) (pi windows.ProcessInformation, err error) {
	list, err := windows.NewProcThreadAttributeList(6)
	if err != nil {
		return pi, err
	}
	defer list.Delete()
	security := struct {
		Package         *windows.SID
		Capabilities    *windows.SIDAndAttributes
		Count, Reserved uint32
	}{Package: b.sid}
	var needs []windows.SIDAndAttributes
	for _, name := range p.needs {
		sid, err := capability(name)
		if err != nil {
			return pi, err
		}
		needs = append(needs, windows.SIDAndAttributes{Sid: sid, Attributes: windows.SE_GROUP_ENABLED})
	}
	if len(needs) > 0 {
		security.Capabilities, security.Count = &needs[0], uint32(len(needs))
	}
	on := uint32(1)
	mitigation := uint64(policyExtensions | policyRemote | policyLowLabel | policySystem32)
	if p.strict {
		mitigation |= policyWin32k | policyDynamic | policyFonts
	}
	type attribute struct {
		id   uintptr
		at   unsafe.Pointer
		size uintptr
	}
	all := []attribute{
		{attrJobs, unsafe.Pointer(&job), unsafe.Sizeof(job)}, // so it dies with us even before it runs
		{attrSecurity, unsafe.Pointer(&security), unsafe.Sizeof(security)},
		{windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles)) * unsafe.Sizeof(handles[0])},
		{attrChildren, unsafe.Pointer(&on), 4},
		{attrMitigation, unsafe.Pointer(&mitigation), 8},
	}
	if !p.usual {
		all = append(all, attribute{attrAllPackages, unsafe.Pointer(&on), 4}) // so what is open to every package stays closed
	}
	for _, a := range all {
		if err := list.Update(a.id, a.at, a.size); err != nil {
			return pi, err
		}
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: list.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	if desktop != "" {
		si.Desktop = windows.StringToUTF16Ptr(desktop)
	}
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput = handles[0], handles[1] // errors could hold parts of a document
	var block []uint16
	for _, v := range env {
		block = append(block, windows.StringToUTF16(v)...)
	}
	block = append(block, 0)
	root, err := windows.GetSystemDirectory()
	if err != nil {
		return pi, err
	}
	if err := ctx.Err(); err != nil {
		return pi, err
	}
	// Without a console there is no second process that serves one.
	err = windows.CreateProcess(windows.StringToUTF16Ptr(exe), windows.StringToUTF16Ptr(windows.ComposeCommandLine(append([]string{exe}, args...))), nil, nil, true,
		windows.CREATE_SUSPENDED|windows.DETACHED_PROCESS|windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT,
		&block[0], windows.StringToUTF16Ptr(root), &si.StartupInfo, &pi)
	runtime.KeepAlive(security)
	runtime.KeepAlive(needs)
	runtime.KeepAlive(handles)
	return pi, err
}

// capability finds the identity behind the name of a capability.
func capability(name string) (*windows.SID, error) {
	var groups, sids **windows.SID
	var g, n uint32
	r, _, err := windows.NewLazySystemDLL("kernelbase.dll").NewProc("DeriveCapabilitySidsFromName").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))),
		uintptr(unsafe.Pointer(&groups)), uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&sids)), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return nil, err
	}
	var out *windows.SID
	for _, l := range []struct {
		at   **windows.SID
		n    uint32
		keep bool
	}{{groups, g, false}, {sids, n, true}} {
		for _, sid := range unsafe.Slice(l.at, l.n) {
			if l.keep && out == nil {
				out, err = sid.Copy()
			}
			windows.LocalFree(windows.Handle(unsafe.Pointer(sid)))
		}
		windows.LocalFree(windows.Handle(unsafe.Pointer(l.at)))
	}
	if n != 1 || out == nil {
		return nil, errors.Join(errors.New("unknown capability "+name), err)
	}
	return out, nil
}

// verify asks Windows what the waiting process may do. Nothing is taken for
// granted because a call before it succeeded.
func (b *box) verify(process, job windows.Handle, p policy) error {
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, &token); err != nil {
		return err
	}
	defer token.Close()
	const (
		isContainer  = 29
		capabilities = 30
		containerSID = 31
	)
	var n, flag uint32
	if err := windows.GetTokenInformation(token, isContainer, (*byte)(unsafe.Pointer(&flag)), 4, &n); err != nil || flag != 1 {
		return errors.New("the worker is in no container")
	}
	var buf [512]uintptr
	data := (*byte)(unsafe.Pointer(&buf[0]))
	if err := windows.GetTokenInformation(token, capabilities, data, uint32(unsafe.Sizeof(buf)), &n); err != nil {
		return err
	}
	has := (*windows.Tokengroups)(unsafe.Pointer(data)).AllGroups()
	if len(has) != len(p.needs) {
		return errors.New("the worker has other capabilities than it needs")
	}
	for _, name := range p.needs {
		sid, err := capability(name)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(has, func(g windows.SIDAndAttributes) bool { return g.Sid.Equals(sid) }) {
			return errors.New("the worker has other capabilities than it needs")
		}
	}
	if err := windows.GetTokenInformation(token, containerSID, data, uint32(unsafe.Sizeof(buf)), &n); err != nil || buf[0] == 0 || !b.sid.Equals(*(**windows.SID)(unsafe.Pointer(data))) {
		return errors.New("the worker is in another container")
	}
	if open, err := openToPackages(token); err != nil || open != p.usual {
		return errors.Join(errors.New("the worker may use what is open to every package"), err)
	}
	var in uint32
	if r, _, _ := kernel32.NewProc("IsProcessInJob").Call(uintptr(process), uintptr(job), uintptr(unsafe.Pointer(&in))); r == 0 || in == 0 {
		return errors.New("the worker is outside its limits")
	}
	const win32kPolicy, childPolicy = 4, 13
	for class, needed := range map[uintptr]bool{win32kPolicy: p.strict, childPolicy: true} {
		flag = 0
		r, _, _ := kernel32.NewProc("GetProcessMitigationPolicy").Call(uintptr(process), class, uintptr(unsafe.Pointer(&flag)), 4)
		if needed && (r == 0 || flag&1 == 0) {
			return fmt.Errorf("the worker lacks restriction %d", class)
		}
	}
	return nil
}

// openToPackages asks Windows whether this token could open something that
// everybody and every ordinary package may open.
func openToPackages(token windows.Token) (bool, error) {
	var same windows.Token
	if err := windows.DuplicateTokenEx(token, windows.TOKEN_QUERY, nil, windows.SecurityIdentification, windows.TokenImpersonation, &same); err != nil {
		return false, err
	}
	defer same.Close()
	check := func(sddl string) (bool, error) {
		sd, err := windows.SecurityDescriptorFromString("O:WDG:WD" + sddl)
		if err != nil {
			return false, err
		}
		mapping := [4]uint32{1, 1, 1, 1}
		var set [64]uintptr
		size, granted, ok := uint32(unsafe.Sizeof(set)), uint32(0), uint32(0)
		r, _, err := advapi32.NewProc("AccessCheck").Call(uintptr(unsafe.Pointer(sd)), uintptr(same), 1, uintptr(unsafe.Pointer(&mapping)),
			uintptr(unsafe.Pointer(&set)), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&granted)), uintptr(unsafe.Pointer(&ok)))
		if r == 0 {
			return false, err
		}
		return ok != 0, nil
	}
	// This container may open what names every restricted package. If the question
	// itself doesn't work, that is found here.
	if ok, err := check("D:(A;;0x1;;;WD)(A;;0x1;;;S-1-15-2-2)"); err != nil || !ok {
		return false, errors.Join(errors.New("its rights can't be checked"), err)
	}
	return check("D:(A;;0x1;;;WD)(A;;0x1;;;AC)")
}

// ending is how long a killed process may take to be gone.
const ending = 10 * time.Second

// limited ends the job as soon as Windows refuses it memory. A program that
// has none left can hang while it ends, and would keep its place until its time
// is over. Windows does not promise this message, so the deadline stays.
func limited(job windows.Handle) (hungry *atomic.Bool, stop func(), err error) {
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		return nil, nil, err
	}
	const (
		fromJob, enough = 1, 2
		// JOB_OBJECT_MSG_PROCESS_MEMORY_LIMIT and JOB_OBJECT_MSG_JOB_MEMORY_LIMIT
		processLimit, jobLimit = 9, 10
	)
	to := struct {
		key  uintptr
		port windows.Handle
	}{fromJob, port}
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectAssociateCompletionPortInformation, uintptr(unsafe.Pointer(&to)), uint32(unsafe.Sizeof(to))); err != nil {
		windows.CloseHandle(port)
		return nil, nil, err
	}
	hungry = new(atomic.Bool)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var message uint32
			// The last is a process id here. Held as a pointer, as x/sys does, a
			// small one would stop the program when Go looks at its stack.
			var key, about uintptr
			if r, _, _ := kernel32.NewProc("GetQueuedCompletionStatus").Call(uintptr(port), uintptr(unsafe.Pointer(&message)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&about)), windows.INFINITE); r == 0 || key == enough {
				return
			}
			if message == processLimit || message == jobLimit {
				hungry.Store(true)
				windows.TerminateJobObject(job, 1)
			}
		}
	}()
	return hungry, func() {
		if windows.PostQueuedCompletionStatus(port, 0, enough, nil) == nil {
			<-done
		}
		windows.CloseHandle(port)
	}, nil
}

// mostRefusal is the last exit status with which ReviewPdf.exe says that it
// can't draw something. See render.cpp.
const mostRefusal = 8

// run starts one worker and returns what it wrote.
func (b *box) run(ctx context.Context, p policy, args []string, message any, in *input) (_ []byte, err error) {
	input, err := encode(message)
	if err != nil {
		return nil, err
	}
	exe, err := program()
	if p.beside != "" {
		exe, err = beside(p.beside)
	}
	if err != nil {
		return nil, start(err)
	}
	job, err := makeJob(p.memory)
	if err != nil {
		return nil, start(err)
	}
	defer windows.CloseHandle(job)
	hungry, unwatch, err := limited(job)
	if err != nil {
		return nil, start(err)
	}
	defer unwatch()
	child, send, receive, err := b.begin(ctx, job, p, exe, args, in)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, start(err)
	}
	defer receive.Close()
	defer send.Close()
	defer windows.CloseHandle(child.Process)
	defer windows.CloseHandle(child.Thread)
	defer func() {
		windows.TerminateJobObject(job, 1)
		if s, e := windows.WaitForSingleObject(child.Process, uint32(ending.Milliseconds())); e != nil || s != 0 {
			err = errors.Join(err, errors.New("a stopped worker is still there"))
		}
	}()
	if err = b.verify(child.Process, job, p); err != nil {
		return nil, start(err)
	}
	if _, err = windows.ResumeThread(child.Thread); err != nil {
		return nil, start(err)
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { windows.TerminateJobObject(job, 1); close(done) })
	defer func() {
		if !stop() {
			<-done // the handle must stay open for it
		}
	}()
	var code uint32
	status := func() error {
		if s, err := windows.WaitForSingleObject(child.Process, uint32(ending.Milliseconds())); err != nil || s != 0 {
			return errors.New("the worker did not end")
		}
		if err := windows.GetExitCodeProcess(child.Process, &code); err != nil {
			return err
		}
		if code == badStart {
			return start(errors.New("the worker could not restrict itself"))
		}
		if hungry.Load() {
			return errors.New("the worker needed more memory than it may have")
		}
		if p.beside != "" && code >= 2 && code <= mostRefusal {
			return ErrPage
		}
		if code != 0 {
			return fmt.Errorf("contained worker exited %#x", code)
		}
		return nil
	}
	if _, err = send.Write(input); err != nil {
		return nil, errors.Join(status(), err)
	}
	send.Close()
	out, err := io.ReadAll(io.LimitReader(receive, p.answer+1))
	if err != nil || int64(len(out)) > p.answer {
		return nil, errors.New("invalid worker output")
	}
	if err = status(); err != nil {
		return nil, err
	}
	if os.Getenv("REVIEW_JOB_STATS") == "1" {
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		if windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil) == nil {
			fmt.Fprintln(os.Stderr, "peak job bytes", p.name, info.PeakJobMemoryUsed)
		}
	}
	return out, nil
}

// begin makes what the worker inherits: two pipes and the input to read.
func (b *box) begin(ctx context.Context, job windows.Handle, p policy, exe string, args []string, in *input) (pi windows.ProcessInformation, send, receive *os.File, err error) {
	var stdin, stdout *os.File
	defer func() {
		for _, f := range []*os.File{stdin, stdout} {
			if f != nil {
				f.Close()
			}
		}
		if err != nil {
			for _, f := range []*os.File{send, receive} {
				if f != nil {
					f.Close()
				}
			}
		}
	}()
	if stdin, send, err = os.Pipe(); err != nil {
		return
	}
	if receive, stdout, err = os.Pipe(); err != nil {
		return
	}
	name := ""
	if !p.strict && b.desktop == 0 {
		// Away from the windows of the user. Strict workers have no window system.
		var sd *windows.SECURITY_DESCRIPTOR
		if sd, err = windows.SecurityDescriptorFromString("D:(A;;GA;;;OW)(A;;GA;;;" + b.sid.String() + ")S:(ML;;NW;;;LW)"); err != nil {
			return
		}
		sa := windows.SecurityAttributes{SecurityDescriptor: sd}
		sa.Length = uint32(unsafe.Sizeof(sa))
		name = "review-" + random()
		h, _, e := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))), 0, 0, 0, 0x10000000, uintptr(unsafe.Pointer(&sa)))
		if h == 0 {
			err = e
			return
		}
		b.desktop = h
	}
	// No other child may be started while handles can be inherited.
	syscall.ForkLock.Lock()
	defer syscall.ForkLock.Unlock()
	self := windows.CurrentProcess()
	var handles []windows.Handle
	defer func() {
		for _, h := range handles {
			windows.CloseHandle(h)
		}
	}()
	for _, f := range []*os.File{stdin, stdout} {
		var h windows.Handle
		if err = windows.DuplicateHandle(self, windows.Handle(f.Fd()), self, &h, 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return
		}
		handles = append(handles, h)
	}
	section := windows.Handle(0)
	if in.section != 0 {
		if err = windows.DuplicateHandle(self, in.section, self, &section, windows.FILE_MAP_READ, true, 0); err != nil {
			return
		}
		handles = append(handles, section)
	}
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		return
	}
	// Windows insists on LOCALAPPDATA and turns it into a folder of the
	// container. So it gets one that says nothing about the user.
	env := []string{"LOCALAPPDATA=" + root, "SystemRoot=" + root}
	if p.flag != "" {
		args = append([]string{p.flag}, args...)
		env = append(env, "GOMEMLIMIT=256MiB", fmt.Sprintf("%s=%d:%d:%s", inputEnv, section, in.size, in.name))
	} else {
		args = append([]string{fmt.Sprint(uint64(section)), fmt.Sprint(in.size)}, args...)
	}
	pi, err = b.launch(ctx, job, p, exe, name, args, env, handles)
	return
}

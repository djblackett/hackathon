// offline runs the measurement build where it has no network: in an AppContainer
// without capabilities, on a desktop that is never shown. It needs no
// administrator and changes no firewall rule. Test use only, and no sandbox for
// people: the window could not open their folders in there.
//
//	offline.exe C:\...\FileReview-measure.exe C:\...\test-folder full-10000
//
// The container gets access to the test folder, which must hold the program and
// the made-up reviews and nothing else. As File review checks every folder above
// a review, and the container may not look at C:\, the reviews get a drive
// letter while the program runs.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const container = "file-review-offline-test"

const tokenIsAppContainer = 29 // of TOKEN_INFORMATION_CLASS

var (
	user    = windows.NewLazySystemDLL("user32.dll")
	userenv = windows.NewLazySystemDLL("userenv.dll")
	define  = windows.NewLazySystemDLL("kernel32.dll").NewProc("DefineDosDeviceW")
)

func text(s string) uintptr { return uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(s))) }

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-probe" {
		probe()
		return
	}
	if len(os.Args) != 4 {
		fmt.Println("offline.exe PROGRAM FOLDER REVIEW")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Println("FAIL ", err)
		os.Exit(1)
	}
}

// probe says from inside the container that nothing can be reached.
func probe() {
	failed := 0
	for _, to := range []string{"example.com:443", "1.1.1.1:443", "[2606:4700:4700::1111]:443", "127.0.0.1:135"} {
		c, err := net.DialTimeout("tcp", to, 5*time.Second)
		if err == nil {
			c.Close()
			fmt.Println("reached", to)
			failed++
		}
	}
	os.Exit(failed)
}

func run(program, folder, review string) error {
	var sid *windows.SID
	r, _, _ := userenv.NewProc("CreateAppContainerProfile").Call(text(container), text(container), text("Test of File review without network"), 0, 0, uintptr(unsafe.Pointer(&sid)))
	if r != 0 {
		r, _, _ = userenv.NewProc("DeriveAppContainerSidFromAppContainerName").Call(text(container), uintptr(unsafe.Pointer(&sid)))
	}
	if r != 0 {
		return fmt.Errorf("no container: %x", r)
	}
	defer userenv.NewProc("DeleteAppContainerProfile").Call(text(container))
	who := "*" + sid.String()
	if out, err := exec.Command("icacls", folder, "/grant", who+":(OI)(CI)(M)", "/T", "/Q").CombinedOutput(); err != nil {
		return fmt.Errorf("access to the test folder: %w: %s", err, out)
	}
	defer exec.Command("icacls", folder, "/remove", who, "/T", "/Q").Run()

	sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;WD)(A;;GA;;;" + sid.String() + ")S:(ML;;NW;;;LW)")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	desktop := fmt.Sprintf("file-review-offline-%d", os.Getpid())
	h, _, err := user.NewProc("CreateDesktopW").Call(text(desktop), 0, 0, 0, 0x10000000, uintptr(unsafe.Pointer(&sa)))
	if h == 0 {
		return fmt.Errorf("no desktop: %w", err)
	}
	defer user.NewProc("CloseDesktop").Call(h)

	self, err := os.Executable()
	if err != nil {
		return err
	}
	inside := filepath.Join(folder, "offline-probe.exe")
	b, err := os.ReadFile(self)
	if err == nil {
		err = os.WriteFile(inside, b, 0o600)
	}
	if err != nil {
		return err
	}
	defer os.Remove(inside)
	if code, _, err := start(sid, desktop, windows.EscapeArg(inside)+" -probe"); err != nil || code != 0 {
		return fmt.Errorf("the container can reach %d addresses: %v", code, err)
	}
	fmt.Println("ok    no name, no address and no local port can be reached in the container")

	letter, err := drive(folder)
	if err != nil {
		return err
	}
	defer define.Call(8|2|4, text(letter), text(folder))
	result := filepath.Join(folder, "offline.json")
	os.Remove(result)
	os.Setenv("REVIEW_MEASURE_DIRS", letter+`\`+review)
	os.Setenv("REVIEW_MEASURE_OUT", result)
	code, all, err := start(sid, desktop, windows.EscapeArg(program))
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("the program ended with %d", code)
	}
	if all.outside > 0 {
		return fmt.Errorf("%d processes were outside of the container", all.outside)
	}
	fmt.Printf("ok    the program ended by itself, and all %d processes were in the container\n", all.inside)
	if _, err := os.Stat(result); err != nil {
		return err
	}
	fmt.Println("ok    results in", result)
	return nil
}

// drive gives a folder a free letter for this user, without telling anyone.
func drive(folder string) (string, error) {
	used, err := windows.GetLogicalDrives()
	if err != nil {
		return "", err
	}
	for i := 25; i > 3; i-- {
		if used&(1<<i) == 0 {
			letter := string(rune('A'+i)) + ":"
			if r, _, err := define.Call(8, text(letter), text(folder)); r == 0 {
				return "", err
			}
			return letter, nil
		}
	}
	return "", errors.New("no free drive letter")
}

type processes struct{ inside, outside int }

// start runs one program in the container and looks at each process that it
// starts. All of them end with the program.
func start(sid *windows.SID, desktop, line string) (code uint32, all processes, err error) {
	rights := struct {
		sid      *windows.SID
		list     uintptr
		count, _ uint32
	}{sid: sid} // none
	list, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, all, err
	}
	defer list.Delete()
	const securityCapabilities = 0x20009
	if err := list.Update(securityCapabilities, unsafe.Pointer(&rights), unsafe.Sizeof(rights)); err != nil {
		return 0, all, err
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: list.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop = windows.StringToUTF16Ptr(desktop)
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, all, err
	}
	defer windows.CloseHandle(job)
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return 0, all, err
	}
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, windows.StringToUTF16Ptr(line), nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_NO_WINDOW|windows.CREATE_SUSPENDED, nil, nil, &si.StartupInfo, &pi); err != nil {
		return 0, all, err
	}
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		return 0, all, err
	}
	windows.ResumeThread(pi.Thread)
	seen := map[uint32]bool{}
	for range 400 {
		if s, _ := windows.WaitForSingleObject(pi.Process, 200); s == 0 {
			err := windows.GetExitCodeProcess(pi.Process, &code)
			for _, in := range seen {
				if in {
					all.inside++
				} else {
					all.outside++
				}
			}
			return code, all, err
		}
		look(job, seen)
	}
	return 0, all, errors.New("stopped after 80 s")
}

// look notes for the processes of a job whether each is in a container.
func look(job windows.Handle, seen map[uint32]bool) {
	var ids struct {
		assigned, listed uint32
		id               [256]uintptr
	}
	if windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&ids)), uint32(unsafe.Sizeof(ids)), nil) != nil {
		return
	}
	for _, id := range ids.id[:min(ids.listed, 256)] {
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(id))
		if err != nil {
			continue
		}
		var token windows.Token
		if windows.OpenProcessToken(p, windows.TOKEN_QUERY, &token) == nil {
			var in, n uint32
			if windows.GetTokenInformation(token, tokenIsAppContainer, (*byte)(unsafe.Pointer(&in)), 4, &n) == nil {
				seen[uint32(id)] = in != 0
			}
			token.Close()
		}
		windows.CloseHandle(p)
	}
}

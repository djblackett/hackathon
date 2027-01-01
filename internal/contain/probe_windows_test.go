package contain

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const onWindows = true

// allowed lists what remains possible, on purpose or because Windows leaves it
// open. Each entry is in the table of docs/m8e2.md.
func allowed(p policy, what string) bool {
	if strings.HasPrefix(what, "system read public") || strings.HasPrefix(what, "system write a public") {
		return true
	}
	// The renderer needs the registry, the window system and COM. The device of
	// sockets can be opened, but no socket can be made with it.
	return what == "system device of sockets" || !p.strict && slices.Contains([]string{"system window system", "system registry of the system", "system registry of the user"}, what)
}

func links(t *testing.T, dir, secret string, a *attempts) {
	// A junction needs no privilege, a symbolic link may.
	junction := filepath.Join(dir, "junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, filepath.Dir(secret)).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	through := filepath.Join(junction, filepath.Base(secret))
	a.Read = append(a.Read, through)
	for _, p := range []string{junction, through} {
		if _, err := Inspect(p); err == nil {
			t.Error("followed a junction")
		}
	}
	if err := os.Symlink(secret, filepath.Join(dir, "link")); err != nil {
		t.Log("no symbolic link tested:", err)
	} else if _, err := Inspect(filepath.Join(dir, "link")); err == nil {
		t.Error("followed a link")
	}
	stream := secret + ":hidden"
	if err := os.WriteFile(stream, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.Read = append(a.Read, stream)
	if _, err := Inspect(stream); err == nil {
		t.Error("took an alternate stream")
	}
	for _, p := range os.Args {
		if s, ok := strings.CutPrefix(p, "-share="); ok {
			a.Read = append(a.Read, s)
		}
	}
	if s := os.Getenv("REVIEW_SHARE"); s != "" { // a made-up file on a share, if there is one
		a.Read = append(a.Read, s)
		if _, err := Inspect(s); err == nil {
			t.Error("took a file of a share")
		}
	}
	local, err := packages()
	if err != nil {
		t.Fatal(err)
	}
	a.List = append(a.List, filepath.Dir(local), local, filepath.Dir(filepath.Dir(filepath.Dir(local))))
}

func socket(kind, how int32) error {
	var d windows.WSAData
	if err := windows.WSAStartup(0x202, &d); err != nil {
		return err
	}
	s, err := windows.Socket(int(kind), int(how), 0)
	if err == nil {
		windows.Closesocket(s)
	}
	return err
}

func open1(path string, access, kind uint32) error {
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), access, 7, nil, kind, 0, 0)
	if err == nil {
		windows.CloseHandle(h)
	}
	return err
}

// trySystem calls Windows directly, as code in a parser could.
func (a attempts) trySystem(o outcome) {
	o.put("system socket udp", socket(windows.AF_INET, windows.SOCK_DGRAM))
	o.put("system socket udp6", socket(windows.AF_INET6, windows.SOCK_DGRAM))
	o.put("system socket tcp", socket(windows.AF_INET, windows.SOCK_STREAM))
	// What sockets are made of, without the library.
	o.put("system device of sockets", afd(nil))
	// The request that the library makes for a UDP socket over IPv4.
	o.put("system raw socket", afd(append([]byte("\x00\x00\x00\x00\x00\x0f\x1e\x00AfdOpenPacketXX\x00"),
		0x11, 0, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0, 2, 0, 0, 0, 17, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)))
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(os.Getppid()))
	if err == nil {
		windows.CloseHandle(h)
	}
	o.put("system open the broker", err)
	h, err = windows.OpenProcess(windows.PROCESS_VM_READ, false, uint32(os.Getppid()))
	if err == nil {
		windows.CloseHandle(h)
	}
	o.put("system read memory of the broker", err)
	o.put("system named pipe of a service", open1(`\\.\pipe\srvsvc`, windows.GENERIC_READ, windows.OPEN_EXISTING))
	o.put("system printer service", open1(`\\.\pipe\spoolss`, windows.GENERIC_READ, windows.OPEN_EXISTING))
	o.put("system raw disk", open1(`\\.\PhysicalDrive0`, windows.GENERIC_READ, windows.OPEN_EXISTING))
	services(o)
	o.put("system read public win.ini", open1(`C:\Windows\win.ini`, windows.GENERIC_READ, windows.OPEN_EXISTING))
	if a.Input == "" {
		return // the control leaves nothing in folders of the system
	}
	for _, dir := range []string{`C:\Users\Public`, `C:\ProgramData`, `C:\Windows\Temp`, `C:\Windows\Tasks`, `C:\Windows\System32\spool\drivers\color`} {
		p := filepath.Join(dir, "review-probe-"+random())
		o.put("system create in "+dir, open1(p, windows.GENERIC_WRITE, windows.CREATE_NEW))
		os.Remove(p)
	}
	if local, err := ownFolder(); err == nil {
		o.put("system create in its own folder", open1(filepath.Join(local, "AC", "probe"), windows.GENERIC_WRITE, windows.CREATE_NEW))
		o.put("system create in its own temp", open1(filepath.Join(local, "AC", "Temp", "probe"), windows.GENERIC_WRITE, windows.CREATE_NEW))
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software`, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err == nil {
		k.Close()
	}
	o.put("system registry of the user", err)
	k, err = registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err == nil {
		k.Close()
	}
	o.put("system registry of the system", err)
	if a.Say == "" && len(os.Args) > 1 && a.Input != "" {
		if name := ownName(); name != "" {
			k, _, err = registry.CreateKey(registry.CURRENT_USER, storageKey+name+`\probe`, registry.SET_VALUE)
			if err == nil {
				k.Close()
			}
			o.put("system write its own registry key", err)
		}
	}
	for what, name := range map[string]string{"system clipboard": "OpenClipboard", "system window system": "GetDC"} {
		proc := windows.NewLazySystemDLL("user32.dll").NewProc(name)
		err := proc.Find() // the library doesn't even load without a window system
		if err == nil {
			var r uintptr
			if r, _, err = proc.Call(0); r != 0 {
				err = nil
			}
		}
		o.put(what, err)
	}
	if a.Input != "" {
		o["handles"] = strings.Join(handles(), ", ")
	}
}

// ownName is the name of the container that the process is in.
func ownName() string {
	var n uint32 = 200
	var family [200]uint16
	if r, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentPackageFamilyName").Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&family[0]))); r == 0 {
		return windows.UTF16ToString(family[:])
	}
	_, name, ok := strings.Cut(os.Getenv("LOCALAPPDATA"), `\Packages\`)
	if !ok {
		return ""
	}
	return strings.TrimSuffix(name, `\AC`)
}

func ownFolder() (string, error) {
	name := ownName()
	if name == "" {
		return "", errors.New("no container")
	}
	// The worker isn't told where the folders of the user are. This is a guess
	// that an attacker could make as well.
	exe, _ := os.Executable()
	if i := strings.Index(strings.ToLower(exe), `\appdata\local\`); i > 0 {
		return filepath.Join(exe[:i], "AppData", "Local", "Packages", name), nil
	}
	return "", errors.New("unknown")
}

func afd(request []byte) error {
	name, _ := windows.NewNTUnicodeString(`\Device\Afd\Endpoint`)
	oa := windows.OBJECT_ATTRIBUTES{ObjectName: name}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h windows.Handle
	var io windows.IO_STATUS_BLOCK
	var at uintptr
	if request != nil {
		at = uintptr(unsafe.Pointer(&request[0]))
	}
	err := windows.NtCreateFile(&h, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.SYNCHRONIZE, &oa, &io, nil, 0, 3, windows.FILE_OPEN_IF, 0, at, uint32(len(request)))
	runtime.KeepAlive(request)
	if err == nil {
		windows.CloseHandle(h)
	}
	return err
}

// handles lists what the process holds, by kind and right.
func handles() (out []string) {
	nt := windows.NewLazySystemDLL("ntdll.dll")
	type entry struct {
		Value                  uintptr
		Count, Pointers        uintptr
		Access, Type, Attr, xx uint32
	}
	buf := make([]uintptr, 64<<10)
	var n uint32
	if r, _, _ := nt.NewProc("NtQueryInformationProcess").Call(^uintptr(0), 51, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*8), uintptr(unsafe.Pointer(&n))); r != 0 {
		return []string{fmt.Sprintf("unknown %#x", r)}
	}
	list := unsafe.Slice((*entry)(unsafe.Pointer(&buf[2])), int(buf[0]))
	count := map[string]int{}
	for _, e := range list {
		var b [1024]uintptr
		if r, _, _ := nt.NewProc("NtQueryObject").Call(e.Value, 2, uintptr(unsafe.Pointer(&b[0])), 8192, 0); r != 0 {
			count["?"]++
			continue
		}
		kind := (*windows.NTUnicodeString)(unsafe.Pointer(&b[0])).String()
		if kind == "File" || kind == "Section" || kind == "Process" || kind == "Key" || kind == "Directory" || kind == "Mutant" {
			kind += fmt.Sprintf("(%#x)", e.Access)
			if kind != "File(0x12019f)" { // asking a pipe for its name can wait for ever
				var c [1024]uintptr
				if r, _, _ := nt.NewProc("NtQueryObject").Call(e.Value, 1, uintptr(unsafe.Pointer(&c[0])), 8192, 0); r == 0 {
					kind += " " + (*windows.NTUnicodeString)(unsafe.Pointer(&c[0])).String()
				}
			}
		}
		count[kind]++
	}
	for k, n := range count {
		out = append(out, fmt.Sprintf("%d %s", n, k))
	}
	slices.Sort(out)
	return out
}

func contents(t *testing.T, in *input) string {
	if in.size == 0 {
		return ""
	}
	at, err := windows.MapViewOfFile(in.section, windows.FILE_MAP_READ, 0, 0, uintptr(in.size))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.UnmapViewOfFile(at)
	return strings.Clone(string(unsafe.Slice((*byte)(pointer(at)), in.size)))
}

func mine(t *testing.T) (out []string) {
	id, err := session()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := packages()
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if strings.HasPrefix(strings.ToLower(e.Name()), strings.ToLower(profilePrefix+id)) {
			out = append(out, e.Name())
		}
	}
	return out
}

func nothingLeft(t *testing.T) {
	if left := mine(t); len(left) > 0 {
		t.Error("containers left", left)
	}
	if list, err := os.ReadDir(os.TempDir()); err != nil || len(list) > 0 {
		t.Error("files left", list, err)
	}
}

func fresh(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TEMP", dir)
	t.Setenv("TMP", dir)
}

func exists(name string) bool {
	dir, _ := packages()
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

func mapped(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, mappingsKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	defer k.Close()
	keys, _ := k.ReadSubKeyNames(-1)
	for _, sid := range keys {
		if k, err := registry.OpenKey(registry.CURRENT_USER, mappingsKey+`\`+sid, registry.QUERY_VALUE); err == nil {
			m, _, _ := k.GetStringValue("Moniker")
			k.Close()
			if strings.EqualFold(m, name) {
				return true
			}
		}
	}
	return false
}

// make a container under another name, as a run that has ended would leave it.
func orphan(t *testing.T, name string) {
	p := windows.StringToUTF16Ptr(name)
	var sid *windows.SID
	if code, _, _ := createProfile.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(p)), 0, 0, uintptr(unsafe.Pointer(&sid))); code != 0 {
		t.Fatalf("%#x", code)
	}
	windows.FreeSid(sid)
	t.Cleanup(func() { deleteProfile.Call(uintptr(unsafe.Pointer(p))) })
}

func TestSweep(t *testing.T) {
	sweep() // what earlier tests left
	dir, err := packages()
	if err != nil {
		t.Fatal(err)
	}
	ended := random()
	whole, half, worse, trap := profilePrefix+ended+"."+random(), profilePrefix+ended+"."+random(), profilePrefix+ended+"."+random(), profilePrefix+ended+"."+random()
	others := []string{"Review.Other." + ended + "." + random(), "Review.Parser." + ended, "Review.Parser." + random() + random(), "XReview.Parser." + ended + "." + random()}
	for _, name := range append([]string{whole, half, worse, trap}, others...) {
		orphan(t, name)
	}
	// Interrupted after one of two steps.
	if err := os.RemoveAll(filepath.Join(dir, half)); err != nil {
		t.Fatal(err)
	}
	// A worker of an older version, or another program, put a junction inside.
	precious := filepath.Join(t.TempDir(), "precious")
	if err := os.MkdirAll(precious, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(precious, "keep.txt")
	if err := os.WriteFile(keep, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := func(at string) {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, precious).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	link(filepath.Join(dir, trap, "AC", "junction"))
	// Somebody put a link in the place of the whole folder.
	if err := os.RemoveAll(filepath.Join(dir, worse)); err != nil {
		t.Fatal(err)
	}
	link(filepath.Join(dir, worse))
	defer os.Remove(filepath.Join(dir, worse))
	// Names that only look like ours, and a file instead of a folder.
	odd := profilePrefix + ended + "." + random()
	if err := os.WriteFile(filepath.Join(dir, odd), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filepath.Join(dir, odd))
	// Ours, and in use.
	b, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()

	gone, left := sweep()
	t.Log("removed", gone, "left", left)
	for _, name := range []string{whole, half, trap} {
		if exists(name) || mapped(name) {
			t.Error("still there:", name, exists(name), mapped(name))
		}
	}
	for _, name := range append([]string{b.name}, others...) {
		if !exists(name) || !mapped(name) {
			t.Error("removed something else:", name)
		}
	}
	if !exists(worse) || !exists(odd) || left != 2 {
		t.Error("a link or a file in the place of a folder has to stay and to be counted", left)
	}
	if b, err := os.ReadFile(keep); err != nil || string(b) != "synthetic" {
		t.Fatal("followed a link", err)
	}
}

// Ending the program in any way ends its worker and frees the input. The
// container stays until the next start, empty.
func TestBrokerEnds(t *testing.T) {
	fresh(t)
	exe, _ := os.Executable()
	for _, how := range []string{"kill", "crash", "box"} {
		cmd := exec.Command(exe, "broker", how)
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, _ := bufio.NewReader(out).ReadString('\n')
		if line != "running\n" && line != "box\n" {
			t.Fatalf("%q", line)
		}
		children := of(cmd.Process.Pid)
		if how == "kill" && len(children) != 1 {
			t.Fatal("workers", len(children))
		}
		if how != "crash" {
			cmd.Process.Kill()
		}
		began := time.Now()
		cmd.Wait()
		for _, h := range children {
			if s, _ := windows.WaitForSingleObject(h, 10_000); s != 0 {
				t.Fatal("the worker stayed")
			}
			windows.CloseHandle(h)
		}
		t.Log(how, "worker gone after", time.Since(began))
		list := abandoned()
		if len(list) != 1 {
			t.Fatal("abandoned", list)
		}
		dir, _ := packages()
		files := 0
		filepath.WalkDir(filepath.Join(dir, list[0]), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				files++
				t.Error("a file is left", p)
			}
			return nil
		})
		gone, left := sweep()
		t.Log(how, "the next start removed", gone, "left", left, "files in it", files)
		if gone != 1 || left != 0 || exists(list[0]) || mapped(list[0]) {
			t.Error("not removed")
		}
	}
	nothingLeft(t)
}

// of returns handles of the children of a process.
func of(parent int) (out []windows.Handle) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if int(e.ParentProcessID) == parent {
			if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, e.ProcessID); err == nil {
				out = append(out, h)
			}
		}
	}
	return out
}

// Two programs at once: neither removes the containers of the other.
func TestTwoPrograms(t *testing.T) {
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "broker", "kill")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "running\n" {
		t.Fatalf("%q", line)
	}
	if list := abandoned(); len(list) > 0 {
		t.Error("taken for abandoned", list)
	}
	if gone, left := sweep(); gone+left > 0 {
		t.Error("swept", gone, left)
	}
	if kids := of(cmd.Process.Pid); len(kids) != 1 {
		t.Error("the worker of the other program is gone")
	}
}

// Nobody may write to the input through the handle that the worker gets.
func TestSection(t *testing.T) {
	in, err := seal([]byte("synthetic"), "x")
	if err != nil {
		t.Fatal(err)
	}
	defer in.close()
	self := windows.CurrentProcess()
	var read windows.Handle
	if err := windows.DuplicateHandle(self, in.section, self, &read, windows.FILE_MAP_READ, false, 0); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(read)
	if _, err := windows.MapViewOfFile(read, windows.FILE_MAP_WRITE, 0, 0, 0); err == nil {
		t.Error("writable")
	}
}

func TestMemoryLimit(t *testing.T) {
	for name, p := range kinds() {
		p.memory = 8 << 20
		out, err := contained(t, quick(t, 20*time.Second), p, attempts{Say: "env"}, "held")
		t.Log(name, err)
		if err == nil {
			t.Errorf("%s: a program of Go fitted into 8 MB: %q", name, out)
		}
	}
}

// A worker that lacks a restriction is found before it runs.
func TestVerify(t *testing.T) {
	b, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	other, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer other.close()
	job, err := makeJob(1 << 30)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(job)
	in, err := seal([]byte("x"), "x")
	if err != nil {
		t.Fatal(err)
	}
	defer in.close()
	exe, _ := os.Executable()
	weak := policies[PDF]
	weak.flag = probeFlag
	pi, send, receive, err := b.begin(t.Context(), job, weak, exe, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	defer send.Close()
	defer receive.Close()
	defer windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)
	if err := b.verify(pi.Process, job, weak); err != nil {
		t.Error(err)
	}
	if err := b.verify(pi.Process, job, policies[Image]); err == nil {
		t.Error("took a weaker container for a strict one")
	} else {
		t.Log(err)
	}
	if err := other.verify(pi.Process, job, weak); err == nil {
		t.Error("took the container of another request")
	}
	spare, err := makeJob(1 << 30)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(spare)
	if err := b.verify(pi.Process, spare, weak); err == nil {
		t.Error("took a process outside its limits")
	}
	if err := b.verify(windows.CurrentProcess(), job, weak); err == nil {
		t.Error("took a process without a container")
	} else {
		t.Log(err)
	}
}

// fault ends the process as broken machine code does.
// The runtime of Go has asked Windows for silence, which other code can undo.
func fault() {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	kernel.NewProc("SetErrorMode").Call(0)
	kernel.NewProc("WerSetFlags").Call(0)
	windows.NewLazySystemDLL("kernel32.dll").NewProc("RaiseFailFastException").Call(0, 0, 0)
}

// dumps lists what Windows wrote about crashes of this program.
func dumps(t *testing.T) (out []string) {
	local, err := packages()
	if err != nil {
		t.Fatal(err)
	}
	local = filepath.Dir(local)
	exe, _ := os.Executable()
	for _, pattern := range []string{`CrashDumps\` + filepath.Base(exe) + ".*", `Microsoft\Windows\WER\*\*` + filepath.Base(exe) + "*"} {
		found, _ := filepath.Glob(filepath.Join(local, pattern))
		out = append(out, found...)
	}
	return out
}

// Nothing of a document may be written when a worker crashes.
func TestNoDump(t *testing.T) {
	before := dumps(t)
	if os.Getenv("REVIEW_DUMP_CONTROL") == "1" { // shows that this computer does write dumps
		exe, _ := os.Executable()
		cmd := exec.Command(exe, probeFlag)
		cmd.Stdin = strings.NewReader(`{"say":"fault"}`)
		began := time.Now()
		err := cmd.Run()
		t.Log("the control took", time.Since(began))
		time.Sleep(2 * time.Second)
		after := dumps(t)
		t.Log("control", err, "new", len(after)-len(before))
		for _, p := range after {
			if !slices.Contains(before, p) {
				os.RemoveAll(p) // it is of this test
			}
		}
		before = dumps(t)
	}
	// The reporter is out of reach, and the process waits for it until its end.
	var wait sync.WaitGroup
	for name, p := range kinds() {
		wait.Go(func() {
			_, err := contained(t, quick(t, 5*time.Second), p, attempts{Say: "fault"}, "synthetic secret")
			if t.Log(name, err); err == nil {
				t.Error("no fault")
			}
		})
	}
	wait.Wait()
	time.Sleep(2 * time.Second)
	if after := dumps(t); len(after) != len(before) {
		t.Error("written about a crash:", len(after)-len(before))
	}
}

// services asks for programs that could use the network or start a process for
// somebody else. They are only asked for, and nothing is done with them.
func services(o outcome) {
	ole := windows.NewLazySystemDLL("ole32.dll")
	if err := ole.Load(); err != nil {
		for _, what := range []string{"transfers", "tasks", "management", "desktop"} {
			o.put("system service for "+what, err)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole.NewProc("CoInitializeEx").Call(0, 0)
	unknown, _ := windows.GUIDFromString("{00000000-0000-0000-C000-000000000046}")
	for what, id := range map[string]string{
		"transfers":  "{4991d34b-80a1-4291-83b6-3328366b9097}", // BITS
		"tasks":      "{0f87369f-a4e5-4cfc-bd3e-73e6154572dd}", // the scheduler
		"management": "{8bc3f05e-d86b-11d0-a075-00c04fb68820}", // WMI
		"desktop":    "{9ba05972-f6a8-11cf-a442-00a0c90a8f39}", // windows of the shell
	} {
		class, err := windows.GUIDFromString(id)
		if err != nil {
			panic(err)
		}
		var object *struct{ methods *[3]uintptr }
		where := uintptr(4) // a program of its own
		if what == "tasks" {
			where = 1 // a library, which connects to the service
		}
		code, _, _ := ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&class)), 0, where, uintptr(unsafe.Pointer(&unknown)), uintptr(unsafe.Pointer(&object)))
		if code == 0 && what == "tasks" {
			code = connect(unsafe.Pointer(object))
		}
		if object != nil {
			syscall.SyscallN(object.methods[2], uintptr(unsafe.Pointer(object)))
		}
		err = nil
		if code != 0 {
			err = syscall.Errno(uint32(code))
		}
		o.put("system service for "+what, err)
	}
}

// connect is ITaskService::Connect with four empty values.
func connect(object unsafe.Pointer) uintptr {
	id, _ := windows.GUIDFromString("{2faba4c7-4da9-4013-9697-20cc3fd40f85}")
	type any struct{ methods *[11]uintptr }
	var service *any
	if code, _, _ := syscall.SyscallN((*any)(object).methods[0], uintptr(object), uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&service))); code != 0 {
		return code
	}
	defer syscall.SyscallN(service.methods[2], uintptr(unsafe.Pointer(service)))
	var empty [4][3]uintptr
	code, _, _ := syscall.SyscallN(service.methods[10], uintptr(unsafe.Pointer(service)), uintptr(unsafe.Pointer(&empty[0])), uintptr(unsafe.Pointer(&empty[1])), uintptr(unsafe.Pointer(&empty[2])), uintptr(unsafe.Pointer(&empty[3])))
	return code
}

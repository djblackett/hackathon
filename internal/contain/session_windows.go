package contain

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// A container of Windows leaves a folder and registry entries, which only its
// owner removes. Its name says which run of this program owns it, and that run
// holds a mutex of the same name. Windows drops the mutex when the process ends,
// however that happens. So a container without one is abandoned. Nothing is
// written down about this, and no file can claim it.
const (
	profilePrefix = "Review.Parser."
	mutexPrefix   = `Global\Review.Parser.`
	// mostSwept bounds the work after a start. The next one goes on.
	mostSwept = 200

	mappingsKey = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppContainer\Mappings`
	storageKey  = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppContainer\Storage\`
)

// Names are compared without case, as Windows stores them in small letters.
var ours = regexp.MustCompile(`^(?i:review\.parser)\.([0-9a-f]{16})\.[0-9a-f]{16}$`)

func random() string {
	var b [8]byte
	rand.Read(b[:])
	return fmt.Sprintf("%x", b)
}

// session is the name of this run. The mutex exists before the first container
// does, so no other run can take one of ours for abandoned.
var session = sync.OnceValues(func() (string, error) {
	id := random()
	name, err := windows.UTF16PtrFromString(mutexPrefix + id)
	if err != nil {
		return "", err
	}
	// The handle stays open until the process ends. Another program gets an
	// answer of "exists" or "denied", and both mean that we are running.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;OW)")
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	if _, err := windows.CreateMutex(&sa, false, name); err != nil {
		return "", err
	}
	go func() {
		_, left := sweep()
		state.Lock()
		state.left += left
		state.Unlock()
	}()
	return id, nil
})

func running(id string) bool {
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, windows.StringToUTF16Ptr(mutexPrefix+id))
	if err == nil {
		windows.CloseHandle(h)
	}
	return !errors.Is(err, windows.ERROR_FILE_NOT_FOUND)
}

// packages is where Windows keeps the folders of containers.
func packages() (string, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	return filepath.Join(dir, "Packages"), err
}

// sweep removes containers of runs that have ended. It touches nothing with
// another name, and it asks Windows to remove what Windows made.
func sweep() (gone, left int) {
	for _, name := range abandoned() {
		if gone+left == mostSwept {
			break
		}
		if discard(name) != nil {
			left++
		} else {
			gone++
		}
	}
	return gone, left
}

func abandoned() (out []string) {
	var names []string
	// An interrupted removal can leave either of the two.
	if dir, err := packages(); err == nil {
		if list, err := os.ReadDir(dir); err == nil {
			for _, e := range list {
				names = append(names, e.Name())
			}
		}
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, mappingsKey, registry.ENUMERATE_SUB_KEYS); err == nil {
		keys, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, sid := range keys {
			if k, err := registry.OpenKey(registry.CURRENT_USER, mappingsKey+`\`+sid, registry.QUERY_VALUE); err == nil {
				name, _, _ := k.GetStringValue("Moniker")
				k.Close()
				names = append(names, name)
			}
		}
	}
	alive := map[string]bool{}
	for _, name := range names {
		name = strings.ToLower(name)
		m := ours.FindStringSubmatch(name)
		if m == nil || slices.Contains(out, name) {
			continue
		}
		if _, known := alive[m[1]]; !known {
			alive[m[1]] = running(m[1])
		}
		if !alive[m[1]] {
			out = append(out, name)
		}
	}
	return out
}

var errLink = errors.New("the folder of a container is a link")

// discard removes one container. The folder has to be a folder: a link in its
// place could lead Windows to files of somebody else.
func discard(name string) error {
	if !ours.MatchString(name) {
		return errRefused
	}
	dir, err := packages()
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, name)
	st, err := os.Lstat(dir)
	if err == nil && !st.Mode().IsDir() {
		return errLink
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil {
		// RemoveAll removes links and never follows them.
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	if code, _, _ := deleteProfile.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name)))); code != 0 {
		return fmt.Errorf("remove a container: %#x", code)
	}
	return nil
}

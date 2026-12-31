package utils

import (
	"os"
	"syscall"
	"unsafe"
)

var lockFile = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

func Lock(f *os.File) error {
	const exclusive, now = 2, 1
	at := syscall.Overlapped{OffsetHigh: 1 << 30} // far behind the text, which stays readable
	if ok, _, err := lockFile.Call(f.Fd(), exclusive|now, 0, 1, 0, uintptr(unsafe.Pointer(&at))); ok == 0 {
		return err
	}
	return nil
}

// Unlock does nothing: Windows releases the lock with the handle, which no
// child inherits.
func Unlock(*os.File) {}

package utils

import (
	"os"
	"syscall"
	"unsafe"
)

var lockFile = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

const lockNow, lockAlone = 1, 2

func Lock(f *os.File) error { return lock(f, lockNow|lockAlone) }

// LockShared fails only if somebody has the file to themselves. Any number may
// share it.
func LockShared(f *os.File) error { return lock(f, lockNow) }

func lock(f *os.File, how uintptr) error {
	at := syscall.Overlapped{OffsetHigh: 1 << 30} // far behind the text, which stays readable
	if ok, _, err := lockFile.Call(f.Fd(), how, 0, 1, 0, uintptr(unsafe.Pointer(&at))); ok == 0 {
		return err
	}
	return nil
}

// Unlock does nothing: Windows releases the lock with the handle, which no
// child inherits.
func Unlock(*os.File) {}

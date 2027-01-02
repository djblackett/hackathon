//go:build !windows

package utils

import (
	"os"
	"syscall"
)

func Lock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

// LockShared fails only if somebody has the file to themselves. Any number may
// share it.
func LockShared(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) }

// Unlock releases the lock at once. Closing alone would leave it to a child
// that was being started at that moment and still shares the open file.
func Unlock(f *os.File) { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// openLibrary needs a full path. Otherwise Windows looks in the folder of the
// program and then finds its own, older onnxruntime.dll in System32.
func openLibrary(path string) (uintptr, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	h, err := syscall.LoadLibrary(path)
	return uintptr(h), err
}

func symbol(handle uintptr, name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(handle), name)
}

// nativePath encodes a file name as the runtime expects it.
func nativePath(path string) (unsafe.Pointer, error) {
	p, err := syscall.UTF16PtrFromString(path)
	return unsafe.Pointer(p), err
}

// preload adds CUDA's folder to the places where libraries are looked up.
func preload(folder string) { os.Setenv("PATH", folder+";"+os.Getenv("PATH")) }

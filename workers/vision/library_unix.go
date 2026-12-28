//go:build !windows

package main

import (
	"io/fs"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

func openLibrary(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}

func symbol(handle uintptr, name string) (uintptr, error) { return purego.Dlsym(handle, name) }

// nativePath encodes a file name as the runtime expects it.
func nativePath(path string) (unsafe.Pointer, error) { return unsafe.Pointer(cstring(path)), nil }

// preload loads CUDA's libraries from a folder that the system does not
// search. They depend on each other, so it repeats while that makes progress.
func preload(folder string) {
	var left []string
	filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.HasPrefix(d.Name(), "lib") && strings.Contains(d.Name(), ".so") {
			left = append(left, path)
		}
		return nil
	})
	for before := -1; before != len(left); {
		before = len(left)
		var failed []string
		for _, path := range left {
			if _, err := openLibrary(path); err != nil {
				failed = append(failed, path)
			}
		}
		left = failed
	}
}

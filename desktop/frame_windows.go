//go:build !server

package main

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

func systemDark() bool { return w32.IsCurrentlyDarkMode() }

func frame(window unsafe.Pointer, dark bool) {
	if window != nil {
		w32.SetTitleBarDark(uintptr(window), dark)
	}
}

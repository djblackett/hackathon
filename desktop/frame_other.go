//go:build !server && !windows

package main

import "unsafe"

func systemDark() bool { return false }

func frame(unsafe.Pointer, bool) {}

//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

func receipt(path string) string {
	st, err := os.Lstat(path)
	if err != nil {
		return ""
	}
	id := st.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d:%d", id.Dev, id.Ino, st.ModTime().UnixNano())
}

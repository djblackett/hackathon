//go:build unix

package app

import (
	"fmt"
	"os"
	"syscall"
)

// storage identifies the file behind a path, or returns "" when unknown.
func storage(_ string, st os.FileInfo) string {
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok || s.Ino == 0 {
		return ""
	}
	return fmt.Sprintf("%d:%d", s.Dev, s.Ino)
}

package engine

import (
	"os"
	"syscall"
)

const (
	offline        = 0x1000
	recallOnOpen   = 0x40000
	recallOnAccess = 0x400000
)

// elsewhere says whether reading a file would fetch it from a cloud.
func elsewhere(st os.FileInfo) bool {
	d, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&(offline|recallOnOpen|recallOnAccess) != 0
}

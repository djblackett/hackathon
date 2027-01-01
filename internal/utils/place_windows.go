package utils

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	offline        = 0x1000
	recallOnOpen   = 0x40000
	recallOnAccess = 0x400000
)

// InCloud says whether reading a file would fetch it from a cloud.
func InCloud(st os.FileInfo) bool {
	d, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&(offline|recallOnOpen|recallOnAccess) != 0
}

var driveType = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")

// VolumeOf says what kind of place holds a path. Nothing is asked about a path
// on another computer.
func VolumeOf(path string) Volume {
	v := filepath.VolumeName(path)
	if strings.HasPrefix(v, `\\`) || strings.HasPrefix(v, "//") {
		return VolumeNetwork
	}
	if len(v) != 2 {
		return VolumeUnknown
	}
	root, err := syscall.UTF16PtrFromString(v + `\`)
	if err != nil {
		return VolumeUnknown
	}
	kind, _, _ := driveType.Call(uintptr(unsafe.Pointer(root)))
	switch kind {
	case 2:
		return VolumeRemovable
	case 3, 6:
		return VolumeLocal
	case 4:
		return VolumeNetwork
	case 5:
		return VolumeRemovable // a disc
	}
	return VolumeUnknown
}

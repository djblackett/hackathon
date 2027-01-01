package utils

import (
	"os"
	"syscall"
)

// InCloud says whether reading a file would fetch it from a cloud. Only Windows
// tells.
func InCloud(os.FileInfo) bool { return false }

// VolumeOf says what kind of place holds a path. Linux doesn't tell whether a
// drive can be removed.
func VolumeOf(path string) Volume {
	var s syscall.Statfs_t
	if syscall.Statfs(path, &s) != nil {
		return VolumeUnknown
	}
	switch uint32(s.Type) {
	case 0x6969, 0x517b, 0xff534d42, 0xfe534d42, 0x5346414f, 0x00c36400: // NFS, SMB, CIFS, SMB2, AFS, Ceph
		return VolumeNetwork
	case 0x65735546: // FUSE, which can be anything
		return VolumeUnknown
	}
	return VolumeLocal
}

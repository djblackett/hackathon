package contain

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Walk from a local volume, pinning each component without delete sharing.
// Only ordinary files with an analysis digest qualify. Never change a source ACL.
func openSource(path string) (*os.File, error) {
	if len(path) < 4 || strings.IndexByte(path, 0) >= 0 || !filepath.IsLocal(filepath.Base(path)) || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || filepath.Clean(path) != path || strings.Contains(path[2:], ":") {
		return nil, errRefused
	}
	root := path[:3]
	if windows.GetDriveType(windows.StringToUTF16Ptr(root)) != windows.DRIVE_FIXED {
		return nil, errRefused
	}
	current := root
	parts := strings.Split(path[3:], "\\")
	for i, name := range parts {
		if !filepath.IsLocal(name) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			return nil, errRefused
		}
		current = filepath.Join(current, name)
		access, share := uint32(windows.FILE_READ_ATTRIBUTES), uint32(windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
		last := i == len(parts)-1
		if last {
			access = windows.GENERIC_READ
			share = windows.FILE_SHARE_READ
		}
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(current), access, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			return nil, err
		}
		f := os.NewFile(uintptr(h), current)
		var info windows.ByHandleFileInformation
		err = windows.GetFileInformationByHandle(h, &info)
		const reject = windows.FILE_ATTRIBUTE_REPARSE_POINT | windows.FILE_ATTRIBUTE_OFFLINE | 0x40000 | 0x400000
		if err != nil || info.FileAttributes&reject != 0 || last != (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0) {
			f.Close()
			return nil, errRefused
		}
		if !last {
			defer f.Close()
			continue
		}
		if kind, e := windows.GetFileType(h); e != nil || kind != windows.FILE_TYPE_DISK {
			f.Close()
			return nil, errRefused
		}
		if info.NumberOfLinks != 1 || info.FileSizeHigh != 0 || info.FileSizeLow > maxInput {
			f.Close()
			return nil, errRefused
		}
		return f, nil
	}
	return nil, errRefused
}

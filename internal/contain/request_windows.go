package contain

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func randomName() string {
	var b [16]byte
	rand.Read(b[:])
	return fmt.Sprintf("%x", b)
}

// Grant read and execute on a fresh directory only. Protect its DACL at
// creation so that general app-package grants cannot leak in from TEMP.
func directory(sid *windows.SID) (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FRFX;;;" + sid.String() + ")")
	if err != nil {
		return "", err
	}
	base := os.TempDir()
	if !filepath.IsAbs(base) || len(filepath.VolumeName(base)) != 2 || windows.GetDriveType(windows.StringToUTF16Ptr(base[:3])) != windows.DRIVE_FIXED {
		return "", errRefused
	}
	path := filepath.Join(base, "review-"+randomName())
	err = windows.CreateDirectory(windows.StringToUTF16Ptr(path), &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd})
	return path, err
}

func install(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	closeErr := dst.Close()
	return errors.Join(err, closeErr)
}

func run(ctx context.Context, r Request) (answer []byte, err error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	profile := "Review.Parser." + randomName()
	sid, err := identity(profile)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, deleteProfile(profile)) }()
	dir, err := directory(sid)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	path, args, input, limit, memory, err := plan(r, dir)
	if err != nil {
		return nil, err
	}
	if r.Capability == PDF {
		exe = filepath.Join(filepath.Dir(exe), "ReviewPdf.exe")
	}
	if err = snapshot(ctx, r, path); err != nil {
		return nil, err
	}
	worker := filepath.Join(dir, "reader.exe")
	if err = install(exe, worker); err != nil {
		return nil, err
	}
	data, err := execute(ctx, sid, worker, args, input, limit, memory)
	if err != nil || r.Capability != PDF {
		return data, err
	}
	// Treat even the renderer's output as hostile. Decode its PNG and encode
	// the JPEG in a second single-process job under the same restrictions.
	bridge := filepath.Join(dir, "pixels.exe")
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if err = install(self, bridge); err != nil {
		return nil, err
	}
	input, err = json.Marshal(struct {
		Page, Side int
		Raster     []byte
	}{r.Page, r.Side, data})
	if err != nil {
		return nil, err
	}
	return execute(ctx, sid, bridge, []string{"--internal-preview"}, input, 16<<20, 1<<30)
}

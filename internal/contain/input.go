//go:build windows || (linux && amd64 && !cgo)

package contain

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const maxInput = 64 << 20

var errRefused = errors.New("a verified single local input is required")

// Inspect rejects unsupported paths before catalog comparison. The broker
// repeats the check on the handle used to deliver the input.
func Inspect(path string) (os.FileInfo, error) {
	f, err := openSource(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

// A private, read-only snapshot accommodates parsers which reopen by path.
// Check the bytes actually delivered, including after any earlier catalog check.
func snapshot(ctx context.Context, r Request, to string) error {
	if len(r.SHA256) != 64 {
		return errRefused
	}
	f, err := openSource(r.Source)
	if err != nil {
		return err
	}
	defer f.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	sum := sha256.New()
	buf := make([]byte, 64<<10)
	for copied := int64(0); ; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := f.Read(buf)
		copied += int64(n)
		if copied > maxInput {
			return errRefused
		}
		if n > 0 {
			if _, e := out.Write(buf[:n]); e != nil {
				return e
			}
			sum.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil || n == 0 {
			return errRefused
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	if fmt.Sprintf("%x", sum.Sum(nil)) != r.SHA256 {
		return errRefused
	}
	return nil
}

func plan(r Request, dir string) (path string, args []string, input []byte, limit int64, memory uintptr, err error) {
	ext := strings.ToLower(filepath.Ext(r.Source))
	if len(ext) > 12 || strings.Trim(ext, ".abcdefghijklmnopqrstuvwxyz0123456789") != "" {
		ext = ".bin"
	}
	path = filepath.Join(dir, "input"+ext)
	var message any
	limit = 16 << 20
	memory = uintptr(1 << 30)
	switch r.Capability {
	case Image:
		if r.Side < 16 || r.Side > 2048 {
			return "", nil, nil, 0, 0, ErrUnsupported
		}
		args = []string{"--internal-preview"}
		message = struct {
			Path string
			Side int
		}{path, r.Side}
	case Document:
		if r.TextLimit < 1 || r.TextLimit > 1<<20 {
			return "", nil, nil, 0, 0, ErrUnsupported
		}
		args = []string{"--internal-native"}
		message = struct {
			Path  string
			Limit int
		}{path, r.TextLimit}
		limit = 4 << 20
	case PDF:
		if r.Page < 1 || r.Page > 100000 || r.Side < 16 || r.Side > 2048 {
			return "", nil, nil, 0, 0, ErrUnsupported
		}
		args = []string{path, strconv.Itoa(r.Page), strconv.Itoa(r.Side)}
		limit = 20<<20 + 4
		memory = 768 << 20
	default:
		return "", nil, nil, 0, 0, ErrUnsupported
	}

	if message != nil {
		input, err = json.Marshal(message)
	}
	return
}

package utils

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

func RenameFile(baseDir, oldPath, newName string) error {
	return RenameFileWithExtension(baseDir, oldPath, newName, filepath.Ext(oldPath))
}

func RenameFileWithExtension(baseDir, oldPath, newName, ext string) error {
	if !ValidName(newName + ext) {
		return fmt.Errorf("invalid name")
	}
	dir := filepath.Dir(oldPath)
	newPath := filepath.Join(dir, newName+ext)
	_, err := Publish(context.Background(), oldPath, newPath, "", true)
	return err
}

func CopyFile(baseDir, srcPath, destDir, newName string, flatten bool) error {
	return CopyFileWithExtension(baseDir, srcPath, destDir, newName, filepath.Ext(srcPath), flatten)
}

func CopyFileWithExtension(baseDir, srcPath, destDir, newName, ext string, flatten bool) error {
	destPath, err := DestinationPath(baseDir, srcPath, destDir, newName, ext, flatten)
	if err != nil {
		return err
	}
	return CopyFileToPath(srcPath, destPath)
}

func DestinationPath(baseDir, srcPath, destDir, newName, ext string, flatten bool) (string, error) {
	ext = normalizeExt(ext)
	if !ValidName(newName + ext) {
		return "", fmt.Errorf("invalid name")
	}

	// If flattening, use the new name directly in the destination directory.
	if flatten {
		return filepath.Join(destDir, newName+ext), nil
	}

	// If not flattening, preserve the directory structure.
	relPath, err := filepath.Rel(baseDir, srcPath)
	if err != nil {
		return "", err
	}
	if !filepath.IsLocal(relPath) {
		return "", fmt.Errorf("outside input")
	}
	return filepath.Join(destDir, filepath.Dir(relPath), newName+ext), nil
}

func CopyFileToPath(src, dst string) error {
	_, err := Publish(context.Background(), src, dst, "", false)
	return err
}

var device = regexp.MustCompile("(?i)^(con|prn|aux|nul|clock[$]|conin[$]|conout[$]|(com|lpt)[0-9¹²³])$")

func ValidName(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	return len(name) <= 240 && strings.TrimSpace(base) != "" && !device.MatchString(strings.TrimSpace(base)) &&
		!strings.ContainsAny(name, "<>:\"/\\|?*") && strings.TrimRight(name, ". ") == name &&
		strings.IndexFunc(name, func(r rune) bool { return r < 32 || r == 127 }) < 0
}

// Check every existing component, including dangling links.
func CheckPath(path string) error {
	// Dot-dot following a link can mean something different to the OS and filepath.Clean.
	if filepath.Clean(path) != path && strings.Contains(path, "..") {
		return fmt.Errorf("ambiguous path")
	}

	p, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for {
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && (!info.Mode().IsRegular() && !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0) {
			return errors.New("unsafe path component")
		}

		parent := filepath.Dir(p)
		if parent == p {
			return nil
		}
		p = parent
	}
}

func Digest(ctx context.Context, path string) (string, error) {
	if err := CheckPath(path); err != nil {
		return "", err
	}
	before, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() {
		return "", fmt.Errorf("regular file required")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(before, actual) {
		return "", fmt.Errorf("file replaced on open")
	}
	h := sha256.New()
	n, err := io.Copy(h, reader{ctx, f})
	if err != nil {
		return "", err
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) || n != before.Size() || !before.ModTime().Equal(after.ModTime()) {
		return "", fmt.Errorf("source changed")
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

type reader struct {
	ctx context.Context
	r   io.Reader
}

func (r reader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

func CheckDestination(dst string) error {
	if !ValidName(filepath.Base(dst)) {
		return fmt.Errorf("invalid destination name")
	}
	if err := CheckPath(dst); err != nil {
		return err
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		return fmt.Errorf("destination exists or inaccessible")
	}
	return nil
}

// Publish with a no-replace hard link. Never fall back to truncation or replacing rename.
func Publish(ctx context.Context, src, dst, expected string, move bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := CheckDestination(dst); err != nil {
		return "", err
	}
	sum, err := Digest(ctx, src)
	if err != nil {
		return "", err
	}
	if expected != "" && !strings.EqualFold(sum, expected) {
		return "", fmt.Errorf("source changed since planning")
	}
	dir := filepath.Dir(dst)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if err = CheckPath(dir); err != nil {
		return "", err
	}
	original, err := os.Lstat(src)
	if err != nil {
		return "", err
	}
	staged := src
	if !move {
		in, err := os.Open(src)
		if err != nil {
			return "", err
		}
		defer in.Close()
		st, err := in.Stat()
		if err != nil || !os.SameFile(original, st) {
			return "", fmt.Errorf("source replaced")
		}
		out, err := os.CreateTemp(dir, ".partial-*")
		if err != nil {
			return "", err
		}
		staged = out.Name()
		defer os.Remove(staged)
		_, err = io.Copy(out, reader{ctx, in})
		if err == nil {
			err = out.Sync()
		}
		closeErr := out.Close()
		if err != nil {
			return "", err
		}
		if closeErr != nil {
			return "", closeErr
		}
		if got, err := Digest(ctx, staged); err != nil || got != sum {
			return "", fmt.Errorf("copy verification failed")
		}
	}
	if err = CheckDestination(dst); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = os.Link(staged, dst); err != nil {
		return "", err
	}
	// Once published, complete verification even on cancellation.
	if got, err := Digest(context.Background(), dst); err != nil || got != sum {
		return "", fmt.Errorf("published file changed; inspect destination")
	}
	if move {
		a, err := os.Lstat(src)
		b, e := os.Lstat(dst)
		if err != nil || e != nil || !os.SameFile(a, b) || !os.SameFile(original, b) {
			return "", fmt.Errorf("source replaced; inspect both names")
		}
		// Move the source name aside first. A concurrent replacement must
		// never be unlinked, even if it raced the identity check above.
		hold, err := os.MkdirTemp(filepath.Dir(src), ".moving-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(hold)
		held := filepath.Join(hold, "original")
		if err = os.Rename(src, held); err != nil {
			return "", err
		}
		old, err := os.Lstat(held)
		current, e := os.Lstat(dst)
		if err != nil || e != nil || !os.SameFile(old, original) || !os.SameFile(old, current) {
			if os.Link(held, src) == nil {
				_ = os.Remove(held)
			}
			return "", fmt.Errorf("concurrent replacement; inspect %s", hold)
		}
		if err = os.Remove(held); err != nil {
			return "", fmt.Errorf("both names retained: %w", err)
		}
	}
	return sum, nil
}

func PrivateWrite(path string, data []byte, update bool) error {
	if err := CheckPath(path); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".report-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if update {
		if err := CheckPath(path); err != nil {
			return err
		}
		return os.Rename(f.Name(), path)
	}
	return os.Link(f.Name(), path)
}

// NameKey is how a path is compared with others that are about to be created.
// Windows and macOS usually treat names that differ only in case as one.
func NameKey(path string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(path)
	}
	return path
}

// UniquePath reserves path, or the first free numbered variant of it. The
// result depends on the order of calls, so batches must call it in input order.
func UniquePath(path string, reserved map[string]struct{}) string {
	if _, ok := reserved[NameKey(path)]; !ok && !fileExists(path) {
		reserved[NameKey(path)] = struct{}{}
		return path
	}

	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		candidate := base + "-" + strconv.Itoa(i) + ext
		if _, ok := reserved[NameKey(candidate)]; ok {
			continue
		}
		if fileExists(candidate) {
			continue
		}
		reserved[NameKey(candidate)] = struct{}{}
		return candidate
	}
}

func UniquePlannedPath(path string, reserved map[string]struct{}) string {
	if _, ok := reserved[path]; !ok {
		reserved[path] = struct{}{}
		return path
	}

	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		candidate := base + "-" + strconv.Itoa(i) + ext
		if _, ok := reserved[candidate]; ok {
			continue
		}
		reserved[candidate] = struct{}{}
		return candidate
	}
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func normalizeExt(ext string) string {
	if ext == "" || strings.HasPrefix(ext, ".") {
		return ext
	}
	return "." + ext
}

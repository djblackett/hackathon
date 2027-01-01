package source

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func archive(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(w, "inside")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAPathIsOpenedAsUsual(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(p, archive(t), 0o600); err != nil {
		t.Fatal(err)
	}
	z, err := OpenZip(p)
	if err != nil || len(z.File) != 1 {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Error(err)
	}
	// An error comes without a file, not with one that holds nothing.
	if f, err := Open(p + ".none"); f != nil || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%v %v", f, err)
	}
	if _, err := Stat(p + ".none"); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
}

func TestOnlyTheHeldBytesCanBeOpened(t *testing.T) {
	defer func() { only = nil }()
	p := filepath.Join(t.TempDir(), "other.txt")
	if err := os.WriteFile(p, []byte("not for the parser"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := archive(t)
	Hold("input.zip", data)
	for _, path := range []string{p, "", ".", "./input.zip", "INPUT.ZIP", "input.zip/", os.DevNull} {
		if f, err := Open(path); f != nil || !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%q: %v %v", path, f, err)
		}
		if _, err := Stat(path); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%q: %v", path, err)
		}
		if _, err := OpenZip(path); err == nil {
			t.Errorf("%q: opened", path)
		}
	}
	st, err := Stat("input.zip")
	if err != nil || st.Size() != int64(len(data)) || !st.Mode().IsRegular() || st.Name() != "input.zip" {
		t.Errorf("%+v %v", st, err)
	}
	// Two that are open at once don't share a position.
	a, _ := Open("input.zip")
	b, _ := Open("input.zip")
	if _, err := a.Seek(10, io.SeekStart); err != nil {
		t.Error(err)
	}
	if got, err := io.ReadAll(b); err != nil || !bytes.Equal(got, data) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
	z, err := OpenZip("input.zip")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := fs.ReadFile(z, "a.txt"); err != nil || string(got) != "inside" {
		t.Errorf("%q %v", got, err)
	}
	if err := fstest.TestFS(z, "a.txt"); err != nil {
		t.Error(err)
	}
}

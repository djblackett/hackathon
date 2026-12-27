package utils

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestConcurrentPublish(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "input.txt")
	dst := filepath.Join(dir, "result.txt")
	if err := os.WriteFile(src, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var published atomic.Int32
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if CopyFileToPath(src, dst) == nil {
				published.Add(1)
			}
		}()
	}
	wg.Wait()
	if published.Load() != 1 {
		t.Fatal(published.Load())
	}
	if err := CopyFileToPath(src, src); err == nil {
		t.Fatal("self copy")
	}
	if _, err := Publish(context.Background(), src, dst, "", true); err == nil {
		t.Fatal("replaced existing destination")
	}
	b, err := os.ReadFile(src)
	if err != nil || string(b) != "data" {
		t.Fatal("lost source")
	}
	if err := os.Symlink(dst, filepath.Join(dir, "input-link")); err == nil {
		if err = CopyFileToPath(filepath.Join(dir, "input-link"), filepath.Join(dir, "new")); err == nil {
			t.Fatal("followed link")
		}
	}
}
func TestPortableNames(t *testing.T) {
	for _, s := range []string{"CON.md", "nul", "Lpt1.txt", "hidden.", " .txt", ".txt", "a:b", "AUX.png", "x ", "../escape", "bad\\path", "hidden\x01"} {
		if ValidName(s) {
			t.Errorf("accepted %q", s)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "Budget.txt")
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "budget.txt")
	if _, err := os.Stat(other); err == nil {
		if err = CopyFileToPath(path, other); err == nil {
			t.Fatal("case-insensitive alias accepted")
		}
	}
}

func TestInterruptedPublish(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	dest := filepath.Join(dir, "copy")
	if err := os.WriteFile(source, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Publish(ctx, source, dest, "", false); err == nil {
		t.Fatal("published after cancellation")
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("partial file")
	}
	if err := os.Symlink(dir, filepath.Join(dir, "link")); err == nil {
		if err := CopyFileToPath(source, filepath.Join(dir, "link", "escaped")); err == nil {
			t.Fatal("link parent")
		}
	}
}

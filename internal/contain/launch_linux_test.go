//go:build amd64 && !cgo

package contain

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestBoundary(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	boundary(t, dir, func(args []string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = []string{"REVIEW_LANDLOCK=" + filepath.Join(dir, "input")}
		return cmd.CombinedOutput()
	})
}

func resourceProbe() { os.Exit(1) }

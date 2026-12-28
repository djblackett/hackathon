package resources

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestShortNamesOnlyWhatIsMissing(t *testing.T) {
	have := Free{Memory: 500, Commit: 3000, Disk: Unknown, GPU: 100}
	got := have.Short(Free{Memory: 1000, Commit: 2000, Disk: 5000})
	if !strings.Contains(got, "memory: 500 MB free, 1000 MB needed") || strings.Contains(got, "Windows") || strings.Contains(got, "disk") || strings.Contains(got, "graphics") {
		t.Errorf("%q", got)
	}
	if got := have.Short(Free{}); got != "" {
		t.Errorf("no floor, but %q", got)
	}
}

func TestReadsThisComputer(t *testing.T) {
	f := Read(t.Context(), t.TempDir())
	t.Logf("%+v, this process %d MB", f, Process(os.Getpid()))
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("not measured here")
	}
	if f.Memory <= 0 || f.Disk <= 0 || Process(os.Getpid()) <= 0 {
		t.Errorf("%+v", f)
	}
	if (runtime.GOOS == "windows" || WSL()) && f.Commit <= 0 {
		t.Errorf("the memory Windows can promise is unknown: %+v", f)
	}
	if Process(-5) != Unknown {
		t.Error("a process that does not exist has memory")
	}
}

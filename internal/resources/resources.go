// Package resources reads how much memory, graphics memory and disk space is
// left, so that heavy optional work can refuse, pause or stop in time.
//
// Under WSL the figures of Linux are not enough. Windows gives the virtual
// machine its memory only when it is touched, and once Windows can promise no
// more, the whole machine stops while Linux still reports free memory. That
// happened during M5a. So the promise left on the Windows side is read too.
package resources

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Unknown marks a figure this system does not give. It never blocks work.
const Unknown = -1

// Free is what is left, in megabytes.
type Free struct {
	Memory int `json:"memoryMb"` // physical memory this system can still use
	Commit int `json:"commitMb"` // what Windows can still promise; Unknown elsewhere
	Disk   int `json:"diskMb"`   // on the drive of a folder, or on the Windows drive if that is fuller
	GPU    int `json:"gpuMb"`    // graphics memory; only NVIDIA cards are asked
}

// Read takes about a millisecond, or half a second under WSL. dir may be empty.
func Read(ctx context.Context, dir string) Free {
	f := Free{Memory: Unknown, Commit: Unknown, Disk: Unknown, GPU: Unknown}
	f.system(ctx, dir)
	return f
}

// WithGPU also asks the graphics driver.
func (f Free) WithGPU(ctx context.Context) Free {
	if n, err := ask(ctx, "nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits"); err == nil {
		f.GPU = n
	}
	return f
}

// Short names what is below a floor, or returns nothing. A floor of zero is
// not checked.
func (f Free) Short(floor Free) string {
	var out []string
	for _, x := range []struct {
		what       string
		have, want int
	}{{"memory", f.Memory, floor.Memory}, {"Windows virtual memory", f.Commit, floor.Commit}, {"disk space", f.Disk, floor.Disk}, {"graphics memory", f.GPU, floor.GPU}} {
		if x.have != Unknown && x.want > 0 && x.have < x.want {
			out = append(out, fmt.Sprintf("%s: %d MB free, %d MB needed", x.what, x.have, x.want))
		}
	}
	return strings.Join(out, "; ")
}

// ask runs a program that prints one number.
func ask(ctx context.Context, name string, args ...string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return 0, err
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strconv.Atoi(strings.TrimSpace(first))
}

func least(a, b int) int {
	if a == Unknown || b != Unknown && b < a {
		return b
	}
	return a
}

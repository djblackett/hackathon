// Command decoding compares the memory that is reserved for a picture with
// what decoding and describing it takes. Linux only.
//
//	go build -o decoding ./evaluation/relate/decoding
//	./decoding <pictures>...
//
// Each picture is read by a process of its own, set up like a worker of
// relate. It prints the format, the size, the estimate, and the most memory
// that the process had, without what an idle one has, in megabytes.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/picprint"
)

func most() float64 {
	b, _ := os.ReadFile("/proc/self/status")
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "VmHWM:" {
			n, _ := strconv.Atoi(f[1])
			return float64(n) / 1024
		}
	}
	return 0
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--one" {
		debug.SetMemoryLimit(256 << 20) // as the worker does
		idle := most()
		need := picprint.Need(os.Args[2])
		p := picprint.Read(context.Background(), os.Args[2], true).Picture
		fmt.Printf("%s %d %d %.1f %.1f %s\n", p.Format, p.Width, p.Height, float64(need)/(1<<20), most()-idle, p.Outcome)
		return
	}
	for _, path := range os.Args[1:] {
		c := exec.Command(os.Args[0], "--one", path)
		c.Stderr = os.Stderr
		b, err := c.Output()
		if err != nil {
			log.Print(path, ": ", err)
		}
		fmt.Print(string(b))
	}
}

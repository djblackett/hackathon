package app

import (
	"cmp"
	"context"

	"github.com/djblackett/bootdev-hackathon/internal/resources"
)

const (
	// DefaultMemory is what comparing files may hold, in megabytes.
	DefaultMemory = 512
	// memoryHeadroom stays free for the system and other programs. Under WSL it
	// also counts what Windows can still promise, which ran out during M5a.
	memoryHeadroom = 2048
	leastMemory    = 64
)

// Memory is the limit for signatures and indexes. The process needs more: the
// runtime, the list of files, and garbage that has not been collected yet.
type Memory struct {
	MB int `json:"mb"`
	// Asked is set when less was free than the limit asked for.
	Asked int `json:"askedMb,omitempty"`
}

// affordable lowers a limit so that enough stays free. An unknown amount of
// free memory lowers nothing.
func affordable(asked int, free resources.Free) int {
	for _, have := range []int{free.Memory, free.Commit} {
		if have != resources.Unknown {
			asked = min(asked, max(leastMemory, have-memoryHeadroom))
		}
	}
	return asked
}

// reserve settles the limit once for the run.
func (s *relater) reserve(ctx context.Context) {
	if s.out.Memory != nil {
		return
	}
	free := s.Free
	if free == nil {
		free = func(ctx context.Context) resources.Free { return resources.Read(ctx, "") }
	}
	asked := cmp.Or(s.Memory, DefaultMemory)
	s.out.Memory = &Memory{MB: affordable(asked, free(ctx))}
	if s.out.Memory.MB < asked {
		s.out.Memory.Asked = asked
	}
}

// shares is into how many parts the limit is divided.
func (s *relater) shares() int64 {
	n := int64(0)
	for _, yes := range []bool{s.Damaged, s.Text, s.Pictures} {
		if yes {
			n++
		}
	}
	return max(1, n)
}

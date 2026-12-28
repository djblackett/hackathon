//go:build !linux && !windows

package resources

import "context"

func WSL() bool { return false }

// system leaves everything unknown, so nothing is refused for lack of memory.
func (f *Free) system(context.Context, string) {}

func Process(int) int { return Unknown }

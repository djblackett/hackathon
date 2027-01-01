//go:build !linux && !windows

package tools

import "os/exec"

const parserMemory = 0 // there is no limit here

func isolate(cmd *exec.Cmd) {}

// leash has no means here to find what a child started, or to limit it.
type leash struct{}

func (*leash) adopt(cmd *exec.Cmd, memory uint64) error { return nil }
func (*leash) end(cmd *exec.Cmd)                        { _ = cmd.Process.Kill() }
func (*leash) drop()                                    {}

func cutOff(cmd *exec.Cmd) bool { return false }

//go:build !linux

package tools

import "os/exec"

func isolate(cmd *exec.Cmd)   {}
func terminate(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

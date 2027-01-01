//go:build !windows && !linux

package utils

import "os"

// InCloud says whether reading a file would fetch it from a cloud. Only Windows
// tells.
func InCloud(os.FileInfo) bool { return false }

// VolumeOf says what kind of place holds a path.
func VolumeOf(string) Volume { return VolumeUnknown }

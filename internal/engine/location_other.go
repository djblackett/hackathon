//go:build !windows

package engine

import "os"

// elsewhere says whether reading a file would fetch it from a cloud. Only
// Windows tells.
func elsewhere(os.FileInfo) bool { return false }

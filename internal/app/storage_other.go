//go:build !unix && !windows

package app

import "os"

func storage(string, os.FileInfo) string { return "" }

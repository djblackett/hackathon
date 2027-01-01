package preview

import (
	"runtime"
	"time"
)

// MostPage is the last page that can be asked for.
const MostPage = 100_000

const (
	pageTime = 20 * time.Second
)

// renderMemory is for the renderer alone. It is a program of its own that this
// process starts, and it ends with this process. Windows counts memory, and
// Linux addresses, of which a program with threads reserves gigabytes.
func renderMemory() uint64 {
	if runtime.GOOS == "windows" {
		return 768 << 20
	}
	return 4 << 30
}

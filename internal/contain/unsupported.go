//go:build !windows && (!linux || !amd64 || cgo)

package contain

import (
	"context"
	"os"
)

func run(context.Context, Request) ([]byte, error) { return nil, ErrUnsupported }

func Inspect(string) (os.FileInfo, error) { return nil, ErrUnsupported }

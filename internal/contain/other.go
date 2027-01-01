//go:build !windows && (!linux || !amd64 || cgo)

package contain

import (
	"context"
	"os"
)

func supported(Capability) string {
	return "this build has no restricted readers; on Linux it needs CGO_ENABLED=0 on amd64"
}

type input struct{}

func (*input) close() {}

type box struct{}

func (*box) close() {}

func (*box) run(context.Context, policy, []string, any, *input) ([]byte, error) {
	return nil, ErrUnsupported
}

func open() (*box, error) { return nil, ErrUnsupported }

func load(context.Context, Request, string) (*input, error) { return nil, ErrUnsupported }

func seal([]byte, string) (*input, error) { return nil, ErrUnsupported }

func Inspect(string) (os.FileInfo, error) { return nil, ErrUnsupported }

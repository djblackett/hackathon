// Package contain brokers one verified input to one disposable process.
// An unsupported capability or failed launch is terminal for the request.
package contain

import (
	"context"
	"errors"
	"os"
	"time"
)

type Capability uint8

const (
	Image Capability = iota + 1
	Document
	PDF
)

type Request struct {
	Capability            Capability
	Source, SHA256        string
	Page, Side, TextLimit int
}

// Enabled selects contained catalog previews. Historical CLI parsers are separate.
func Enabled() bool {
	mode := os.Getenv("FILE_REVIEW_CONTAINED")
	return mode != "" && mode != "0"
}

var ErrUnsupported = errors.New("contained preview unavailable for this operation")

func Read(ctx context.Context, r Request) ([]byte, error) {
	budget := 30 * time.Second
	if r.Capability == PDF {
		budget = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	return run(ctx, r)
}

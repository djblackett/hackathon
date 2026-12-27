// Single-input probe. Run from the evaluation driver with a deadline.
package main

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/analysis"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/native"
	"github.com/djblackett/bootdev-hackathon/internal/filetype"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
)

func main() {
	if len(os.Args) != 2 {
		panic("expected a single evaluation path")
	}
	path := os.Args[1]
	start := time.Now()
	d := filetype.Detect(path)
	detect := time.Since(start)
	info, err := extractors.ExtractInfoForPath(path)
	client := time.Since(start) - detect
	p, e := (native.Extractor{}).Extract(context.Background(), path)
	ev := p.Evidence
	native := time.Since(start) - client - detect
	clientName := analysis.GenerateFilename(info)
	recoveryName := naming.Generate(ev, 1)
	out := map[string]any{
		"family":    d.Type,
		"format":    d.CanonicalExtension,
		"detect_us": detect.Microseconds(),
		"client_us": client.Microseconds(),
		"native_us": native.Microseconds(),
		"parsed":    err == nil,
		"native_ok": e == nil && len(ev.Errors) == 0,
		"text":      info.RawContent,
		"preview":   ev.TextPreview,
		"metadata":  info.Metadata,
		"signals":   ev.TextSignals,
		"samples":   len(info.TextSamples),
		"warnings":  info.Warnings,
		"name":      clientName.Filename,
		"recovery":  recoveryName.Filename}
	// Remove this line to compile the adapter against M0.
	out["observations"] = ev.Observations

	out["confidence"] = clientName.Confidence
	out["recovery_score"] = recoveryName.Score
	json.NewEncoder(os.Stdout).Encode(out)
}

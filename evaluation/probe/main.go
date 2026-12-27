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
	// Replay already extracted image samples without invoking optional tools.
	if os.Getenv("M2_PROBE") == "1" {
		switch os.Getenv("M2_REPLAY") {
		case "OCR":
			info.RawContent = "Orchard Safety Rules"
			info.TextSamples = []extractors.TextSample{{Source: "ocr", Text: info.RawContent}}
			ev.TextPreview = info.RawContent
			ev.Metadata = map[string]string{"ocr": "true", "ocr_quality": "usable"}
		case "ImageDescription":
			info.TextSamples = []extractors.TextSample{{Source: "image-exif-imagedescription", Text: "Winter Beacon Ridge Trail"}}
			ev.Metadata = map[string]string{"description": "Winter Beacon Ridge Trail"}
		}
	}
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
	if os.Getenv("M2_PROBE") == "1" {
		out["extracted"] = info.RawContent != "" || len(info.TextSamples) > 0
		out["legacyCandidates"] = analysis.LocalNames(info)
		out["nativeCandidates"] = naming.LocalNames(ev)
		doc := naming.Client(info)
		doc.Failed = err != nil
		if os.Getenv("M2_REPLAY") != "" {
			doc.Format = "image"
			doc.Failed = false
			doc.Observations = nil
		}
		t := time.Now()
		raw := doc.Candidates(80, false)
		out["generate_ns"] = time.Since(t).Nanoseconds()
		t = time.Now()
		out["ranked"] = naming.Rank(doc, append([]naming.Candidate(nil), raw...))
		out["rank_ns"] = time.Since(t).Nanoseconds()
		out["raw"] = raw
		out["weights"] = naming.FeatureWeights()
		out["eligible"] = doc.Eligible()
		t = time.Now()
		in := naming.FromClient(info, doc.Failed)
		if os.Getenv("M2_REPLAY") != "" {
			in = naming.FromRecovery(ev)
		}
		out["unified"] = naming.Unify(in, 80, false)
		out["unify_ns"] = time.Since(t).Nanoseconds()
		out["unifiedRecovery"] = naming.Unify(naming.FromRecovery(ev), 80, false)
		out["policy"] = naming.Assess(doc, out["ranked"].([]naming.Candidate), doc.Eligible())
	}

	out["confidence"] = clientName.Confidence
	out["recovery_score"] = recoveryName.Score
	json.NewEncoder(os.Stdout).Encode(out)
}

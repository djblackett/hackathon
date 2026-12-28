// OCR probe. Reads paths from standard input and prints one JSON object per
// file, using the same code as "recovername ocr" with a chosen policy. With
// -plan it names the files of a saved plan instead, for comparison.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"os"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/native"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/plan"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

type name struct {
	Base  string          `json:"base"`
	Class string          `json:"class"`
	Rank  float64         `json:"rank"`
	Facts []evidence.Fact `json:"facts"`
}

func names(ev evidence.FileEvidence) (out []name, action string) {
	r := naming.Unify(naming.FromRecovery(ev), 80, false)
	for _, p := range r.Pool[:min(3, len(r.Pool))] {
		out = append(out, name{p.Base, string(p.Class), p.Rank, p.Support})
	}
	return out, r.Action
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--internal-native" {
		tools.WatchParserMemory()
		in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
		for {
			var r app.NativeRequest
			if in.Decode(&r) != nil {
				os.Exit(0)
			}
			e, err := (native.Extractor{MaxTextPreview: r.Limit}).Extract(context.Background(), r.Path)
			if err != nil || out.Encode(e) != nil {
				os.Exit(2)
			}
		}
	}
	ocr.WorkerMain()
	always := flag.Bool("always", false, "read everything")
	plain := flag.Bool("plain", false, "no preparation or retries")
	lang := flag.String("lang", "", "")
	alone := flag.Bool("alone", false, "use only -command")
	command := flag.String("command", "", "")
	workers := flag.Int("workers", 12, "")
	pages := flag.Int("pages", 3, "")
	timeout := flag.Duration("timeout", 2*time.Minute, "")
	saved := flag.String("plan", "", "")
	flag.Parse()
	enc := json.NewEncoder(os.Stdout)
	if *saved != "" {
		p, err := plan.Read(*saved)
		if err != nil {
			panic(err)
		}
		for _, item := range p.Items {
			with, action := names(item.Evidence)
			enc.Encode(map[string]any{"path": item.OldPath, "text": item.Evidence.TextPreview, "names": with, "action": action, "suggested": item.SuggestedPath,
				"ocr": item.Evidence.Metadata["ocr"] == "true", "errors": item.Evidence.Errors})
		}
		return
	}
	var paths []string
	for s := bufio.NewScanner(os.Stdin); s.Scan(); {
		paths = append(paths, s.Text())
	}
	files, err := app.ReadText(context.Background(), paths, ocr.Config{Languages: *lang, Command: ocr.SplitCommand(*command), Pages: *pages, Timeout: *timeout,
		Policy: ocr.Policy{Always: *always, Plain: *plain, Alone: *alone}}, *workers)
	if err != nil {
		panic(err)
	}
	for _, ev := range files {
		with, action := names(ev)
		bare := ev
		bare.Facts, bare.Reading = nil, nil
		without, _ := names(bare)
		enc.Encode(map[string]any{"path": ev.Path, "reading": ev.Reading, "facts": ev.Facts, "names": with, "before": without, "action": action, "errors": ev.Errors})
	}
}

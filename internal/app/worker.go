package app

import (
	"context"
	"encoding/json"
	"os"

	"github.com/djblackett/bootdev-hackathon/internal/contain"
	"github.com/djblackett/bootdev-hackathon/internal/doctext"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/native"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/picprint"
	"github.com/djblackett/bootdev-hackathon/internal/preview"
	"github.com/djblackett/bootdev-hackathon/internal/salvage"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

const nativeFlag = "--internal-native"

// WorkerMain turns the process into one of the disposable parsers when asked
// to. Call it first in main, in every program that uses this package.
func WorkerMain() {
	nativeWorker()
	imaging.WorkerMain()
	ocr.WorkerMain()
	vision.WorkerMain()
	vlm.WorkerMain()
	parts.WorkerMain()
	doctext.WorkerMain()
	picprint.WorkerMain()
	salvage.WorkerMain()
	preview.WorkerMain()
}

// ReaderMain is the main of a program that does nothing but read for contained
// previews. Started in any other way, it ends.
func ReaderMain() {
	if contain.Inside() {
		WorkerMain()
	}
	os.Exit(2)
}

func nativeWorker() {
	if len(os.Args) != 2 || os.Args[1] != nativeFlag {
		return
	}
	tools.WatchParserMemory()
	dec, enc := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var in NativeRequest
		if dec.Decode(&in) != nil {
			os.Exit(0)
		}
		out, err := (native.Extractor{MaxTextPreview: in.Limit}).Extract(context.Background(), in.Path)
		if err != nil || enc.Encode(out) != nil {
			os.Exit(2)
		}
	}
}
